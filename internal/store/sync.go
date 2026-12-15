package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/twinklingwitch/sumi/internal/api"
)

// Progress is reported during a sync.
type Progress struct {
	Stage string
	Done  int
	Total int
}

// SyncReport summarises a completed sync.
type SyncReport struct {
	Subjects, Assignments, Statistics, Materials, Levels int
	Flushed, Dropped                                     int
	Full                                                 bool
	Duration                                             time.Duration
}

// Collections synced besides subjects, in order.
var collections = []string{"assignments", "review_statistics", "study_materials", "level_progressions"}

// Sync flushes queued writes and pulls everything changed since the last
// sync. When full is true, all cursors are discarded first.
func (s *Store) Sync(ctx context.Context, c *api.Client, full bool, report func(Progress)) (SyncReport, error) {
	if report == nil {
		report = func(Progress) {}
	}
	started := time.Now()
	var rep SyncReport

	report(Progress{Stage: "Delivering queued answers"})
	flushed, dropped, err := s.FlushPending(ctx, c)
	rep.Flushed, rep.Dropped = flushed, dropped
	if err != nil {
		return rep, err
	}

	if full {
		s.mu.Lock()
		s.subjects.Cursor = nil
		s.progress.Cursors = map[string]time.Time{}
		s.mu.Unlock()
	}
	s.mu.RLock()
	rep.Full = s.subjects.Cursor == nil
	s.mu.RUnlock()

	report(Progress{Stage: "Account"})
	user, err := c.User(ctx)
	if err != nil {
		return rep, err
	}
	s.mu.Lock()
	s.progress.User = &user.Data
	s.mu.Unlock()

	// Subjects.
	s.mu.RLock()
	cursor := s.subjects.Cursor
	s.mu.RUnlock()
	newest := cursor
	got := 0
	_, err = api.ListAll(ctx, c, "subjects", api.Query{UpdatedAfter: cursor}, func(page []api.Resource[api.Subject], total int) error {
		s.mu.Lock()
		for _, r := range page {
			s.subjects.Subjects[r.ID] = &Subject{ID: r.ID, Object: r.Object, UpdatedAt: r.DataUpdatedAt, Subject: r.Data}
			if newest == nil || r.DataUpdatedAt.After(*newest) {
				t := r.DataUpdatedAt
				newest = &t
			}
		}
		s.mu.Unlock()
		got += len(page)
		report(Progress{Stage: "Subjects", Done: got, Total: total})
		return nil
	})
	if err != nil {
		return rep, fmt.Errorf("subjects: %w", err)
	}
	rep.Subjects = got
	s.mu.Lock()
	s.subjects.Cursor = newest
	s.mu.Unlock()

	for _, name := range collections {
		n, err := s.syncCollection(ctx, c, name, report)
		if err != nil {
			return rep, fmt.Errorf("%s: %w", name, err)
		}
		switch name {
		case "assignments":
			rep.Assignments = n
		case "review_statistics":
			rep.Statistics = n
		case "study_materials":
			rep.Materials = n
		case "level_progressions":
			rep.Levels = n
		}
	}

	s.mu.Lock()
	s.progress.LastSync = time.Now()
	s.mu.Unlock()
	report(Progress{Stage: "Saving"})
	if err := s.Save(); err != nil {
		return rep, fmt.Errorf("saving cache: %w", err)
	}
	rep.Duration = time.Since(started)
	return rep, nil
}

func (s *Store) syncCollection(ctx context.Context, c *api.Client, name string, report func(Progress)) (int, error) {
	s.mu.RLock()
	var cursor *time.Time
	if t, ok := s.progress.Cursors[name]; ok {
		cursor = &t
	}
	s.mu.RUnlock()
	newest := cursor
	track := func(t time.Time) {
		if newest == nil || t.After(*newest) {
			tt := t
			newest = &tt
		}
	}
	stage := map[string]string{
		"assignments":        "Assignments",
		"review_statistics":  "Review statistics",
		"study_materials":    "Study materials",
		"level_progressions": "Level history",
	}[name]
	got := 0
	q := api.Query{UpdatedAfter: cursor}
	var err error
	switch name {
	case "assignments":
		_, err = api.ListAll(ctx, c, name, q, func(page []api.Resource[api.Assignment], total int) error {
			s.mu.Lock()
			for _, r := range page {
				s.putAssignment(r)
				track(r.DataUpdatedAt)
			}
			s.mu.Unlock()
			got += len(page)
			report(Progress{Stage: stage, Done: got, Total: total})
			return nil
		})
	case "review_statistics":
		_, err = api.ListAll(ctx, c, name, q, func(page []api.Resource[api.ReviewStatistic], total int) error {
			s.mu.Lock()
			for _, r := range page {
				s.putReviewStatistic(r)
				track(r.DataUpdatedAt)
			}
			s.mu.Unlock()
			got += len(page)
			report(Progress{Stage: stage, Done: got, Total: total})
			return nil
		})
	case "study_materials":
		_, err = api.ListAll(ctx, c, name, q, func(page []api.Resource[api.StudyMaterial], total int) error {
			s.mu.Lock()
			for _, r := range page {
				s.putStudyMaterial(r)
				track(r.DataUpdatedAt)
			}
			s.mu.Unlock()
			got += len(page)
			report(Progress{Stage: stage, Done: got, Total: total})
			return nil
		})
	case "level_progressions":
		_, err = api.ListAll(ctx, c, name, q, func(page []api.Resource[api.LevelProgression], total int) error {
			s.mu.Lock()
			for _, r := range page {
				s.progress.LevelProgressions[r.ID] = &LevelProgression{ID: r.ID, UpdatedAt: r.DataUpdatedAt, LevelProgression: r.Data}
				track(r.DataUpdatedAt)
			}
			s.mu.Unlock()
			got += len(page)
			report(Progress{Stage: stage, Done: got, Total: total})
			return nil
		})
	}
	if err != nil {
		return got, err
	}
	if newest != nil {
		s.mu.Lock()
		s.progress.Cursors[name] = *newest
		s.mu.Unlock()
	}
	return got, nil
}

// permanent reports whether err will never succeed on retry.
func permanent(err error) bool {
	var apiErr *api.Error
	if errors.As(err, &apiErr) {
		return !apiErr.Temporary()
	}
	return errors.Is(err, api.ErrNotFound) || errors.Is(err, api.ErrForbidden)
}

// FlushPending delivers queued writes. Writes rejected permanently by the
// server (e.g. an assignment that is no longer reviewable) are dropped.
// It stops at the first transient failure, keeping the remainder queued.
func (s *Store) FlushPending(ctx context.Context, c *api.Client) (flushed, dropped int, err error) {
	ops := s.Pending()
	if len(ops) == 0 {
		return 0, 0, nil
	}
	remaining := make([]PendingOp, 0, len(ops))
	for i, op := range ops {
		var opErr error
		switch op.Kind {
		case "review":
			created := op.CreatedAt
			res, e := c.CreateReview(ctx, api.ReviewInput{
				AssignmentID:            op.AssignmentID,
				IncorrectMeaningAnswers: op.IncorrectMeaning,
				IncorrectReadingAnswers: op.IncorrectReading,
				CreatedAt:               &created,
			})
			opErr = e
			if e == nil {
				s.ApplyReviewResult(res)
			}
		case "start":
			started := op.CreatedAt
			res, e := c.StartAssignment(ctx, op.AssignmentID, &started)
			opErr = e
			if e == nil {
				s.PutAssignment(*res)
			}
		}
		switch {
		case opErr == nil:
			flushed++
		case errors.Is(opErr, api.ErrUnauthorized):
			remaining = append(remaining, ops[i:]...)
			s.setPending(remaining)
			_ = s.SaveProgress()
			return flushed, dropped, opErr
		case permanent(opErr):
			dropped++
		default:
			op.Attempts++
			op.LastError = opErr.Error()
			remaining = append(remaining, op)
			remaining = append(remaining, ops[i+1:]...)
			s.setPending(remaining)
			_ = s.SaveProgress()
			return flushed, dropped, nil // offline: keep going without failing sync
		}
	}
	s.setPending(remaining)
	_ = s.SaveProgress()
	return flushed, dropped, nil
}

// ApplyReviewResult merges the resources updated by a review submission.
func (s *Store) ApplyReviewResult(res *api.ReviewResult) {
	if res == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if a := res.ResourcesUpdated.Assignment; a != nil {
		s.putAssignment(*a)
	}
	if st := res.ResourcesUpdated.ReviewStatistic; st != nil {
		s.putReviewStatistic(*st)
	}
}
