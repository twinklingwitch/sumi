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
	FlushReport
	Full     bool
	Duration time.Duration
}

// FlushReport counts what happened to queued writes.
type FlushReport struct {
	Flushed int // delivered
	Dropped int // rejected for good, or belonging to another account
	Blocked int // still queued: the token isn't allowed to write
	// Reasons holds one line per write that wasn't delivered, for the log.
	Reasons []string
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

	// Check whose token this is before delivering anything with it.
	report(Progress{Stage: "Account"})
	gen := s.Generation()
	user, err := c.User(ctx)
	if err != nil {
		return rep, err
	}
	if s.Generation() != gen {
		return rep, errWiped
	}
	discarded := s.SetUser(user.Data)
	gen = s.Generation()

	report(Progress{Stage: "Delivering queued answers"})
	rep.FlushReport, err = s.FlushPending(ctx, c)
	if discarded > 0 {
		rep.Dropped += discarded
		rep.Reasons = append(rep.Reasons, fmt.Sprintf("%d answers queued by another account discarded", discarded))
	}
	if err != nil {
		return rep, err
	}

	if full {
		if err := s.update(gen, func() {
			s.subjects.Cursor = nil
			s.progress.Cursors = map[string]time.Time{}
		}); err != nil {
			return rep, err
		}
	}
	s.mu.RLock()
	rep.Full = s.subjects.Cursor == nil
	s.mu.RUnlock()

	// Subjects.
	s.mu.RLock()
	cursor := s.subjects.Cursor
	s.mu.RUnlock()
	newest := cursor
	got := 0
	_, err = api.ListAll(ctx, c, "subjects", api.Query{UpdatedAfter: cursor}, func(page []api.Resource[api.Subject], total int) error {
		if err := s.update(gen, func() {
			for _, r := range page {
				s.subjects.Subjects[r.ID] = &Subject{ID: r.ID, Object: r.Object, UpdatedAt: r.DataUpdatedAt, Subject: r.Data}
				s.subjectsRev++
				if newest == nil || r.DataUpdatedAt.After(*newest) {
					t := r.DataUpdatedAt
					newest = &t
				}
			}
		}); err != nil {
			return err
		}
		got += len(page)
		report(Progress{Stage: "Subjects", Done: got, Total: total})
		return nil
	})
	if err != nil {
		return rep, fmt.Errorf("subjects: %w", err)
	}
	rep.Subjects = got
	if err := s.update(gen, func() {
		if newest != nil && (s.subjects.Cursor == nil || !newest.Equal(*s.subjects.Cursor)) {
			s.subjectsRev++
		}
		s.subjects.Cursor = newest
	}); err != nil {
		return rep, err
	}

	for _, name := range collections {
		n, err := s.syncCollection(ctx, c, gen, name, report)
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

	if err := s.update(gen, func() { s.progress.LastSync = time.Now() }); err != nil {
		return rep, err
	}
	report(Progress{Stage: "Saving"})
	if err := s.Save(); err != nil {
		return rep, fmt.Errorf("saving cache: %w", err)
	}
	rep.Duration = time.Since(started)
	return rep, nil
}

func (s *Store) syncCollection(ctx context.Context, c *api.Client, gen int, name string, report func(Progress)) (int, error) {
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
			if err := s.update(gen, func() {
				for _, r := range page {
					s.putAssignment(r)
					track(r.DataUpdatedAt)
				}
			}); err != nil {
				return err
			}
			got += len(page)
			report(Progress{Stage: stage, Done: got, Total: total})
			return nil
		})
	case "review_statistics":
		_, err = api.ListAll(ctx, c, name, q, func(page []api.Resource[api.ReviewStatistic], total int) error {
			if err := s.update(gen, func() {
				for _, r := range page {
					s.putReviewStatistic(r)
					track(r.DataUpdatedAt)
				}
			}); err != nil {
				return err
			}
			got += len(page)
			report(Progress{Stage: stage, Done: got, Total: total})
			return nil
		})
	case "study_materials":
		_, err = api.ListAll(ctx, c, name, q, func(page []api.Resource[api.StudyMaterial], total int) error {
			if err := s.update(gen, func() {
				for _, r := range page {
					s.putStudyMaterial(r)
					track(r.DataUpdatedAt)
				}
			}); err != nil {
				return err
			}
			got += len(page)
			report(Progress{Stage: stage, Done: got, Total: total})
			return nil
		})
	case "level_progressions":
		_, err = api.ListAll(ctx, c, name, q, func(page []api.Resource[api.LevelProgression], total int) error {
			if err := s.update(gen, func() {
				for _, r := range page {
					s.progress.LevelProgressions[r.ID] = &LevelProgression{ID: r.ID, UpdatedAt: r.DataUpdatedAt, LevelProgression: r.Data}
					track(r.DataUpdatedAt)
				}
			}); err != nil {
				return err
			}
			got += len(page)
			report(Progress{Stage: stage, Done: got, Total: total})
			return nil
		})
	}
	if err != nil {
		return got, err
	}
	if newest != nil {
		if err := s.update(gen, func() { s.progress.Cursors[name] = *newest }); err != nil {
			return got, err
		}
	}
	return got, nil
}

// permanent reports whether err will never succeed on retry.
func permanent(err error) bool {
	var apiErr *api.Error
	if errors.As(err, &apiErr) {
		return !apiErr.Temporary()
	}
	return errors.Is(err, api.ErrNotFound)
}

// maxForbidden is how many writes of one kind may be refused in a row before
// a flush stops trying that kind.
const maxForbidden = 3

// FlushPending delivers queued writes.
//
// Writes the server rejects for good (an assignment that is no longer
// reviewable, say) are dropped. Writes the token isn't permitted to make stay
// queued, since the user can grant the permission. The first transient
// failure ends the flush without an error; the rest stay queued.
func (s *Store) FlushPending(ctx context.Context, c *api.Client) (rep FlushReport, err error) {
	s.flushMu.Lock()
	defer s.flushMu.Unlock()
	s.mu.RLock()
	gen := s.gen
	ops := append([]PendingOp(nil), s.progress.Pending...)
	s.mu.RUnlock()
	if len(ops) == 0 {
		return rep, nil
	}
	defer func() {
		if s.Generation() == gen {
			_ = s.SaveProgress()
		}
	}()
	// Undelivered writes go to the back of the queue, so one that keeps
	// failing can't hold up the others.
	requeue := func(op PendingOp, cause error) error {
		op.Attempts++
		op.LastError = cause.Error()
		return s.update(gen, func() {
			s.takePending(op)
			s.progress.Pending = append(s.progress.Pending, op)
		})
	}
	note := func(what string, op PendingOp, cause error) {
		rep.Reasons = append(rep.Reasons, fmt.Sprintf("%s: %s for subject %d: %v", what, op.Kind, op.SubjectID, cause))
	}
	forbidden := map[string]int{}
	for _, op := range ops {
		if forbidden[op.Kind] >= maxForbidden {
			rep.Blocked++
			continue
		}
		apply, opErr := deliver(ctx, c, op)
		if ctx.Err() != nil && opErr != nil {
			return rep, ctx.Err()
		}
		switch {
		case opErr == nil:
			rep.Flushed++
			forbidden[op.Kind] = 0
			err = s.update(gen, func() {
				apply(s)
				s.takePending(op)
			})
		case errors.Is(opErr, api.ErrUnauthorized):
			return rep, opErr
		case errors.Is(opErr, api.ErrForbidden):
			forbidden[op.Kind]++
			rep.Blocked++
			note("not permitted", op, opErr)
			err = requeue(op, opErr)
		case permanent(opErr):
			rep.Dropped++
			note("dropped", op, opErr)
			err = s.update(gen, func() { s.takePending(op) })
		default:
			note("will retry", op, opErr)
			return rep, requeue(op, opErr)
		}
		if err != nil {
			return rep, err
		}
	}
	return rep, nil
}

// deliver sends one queued write. apply merges the response into the store
// and must be called with it locked.
func deliver(ctx context.Context, c *api.Client, op PendingOp) (apply func(*Store), err error) {
	at := op.CreatedAt
	switch op.Kind {
	case "review":
		res, err := c.CreateReview(ctx, api.ReviewInput{
			AssignmentID:            op.AssignmentID,
			IncorrectMeaningAnswers: op.IncorrectMeaning,
			IncorrectReadingAnswers: op.IncorrectReading,
			CreatedAt:               &at,
		})
		return func(s *Store) { s.applyReviewResult(res) }, err
	case "start":
		res, err := c.StartAssignment(ctx, op.AssignmentID, &at)
		return func(s *Store) { s.putAssignment(*res) }, err
	default:
		return nil, &api.Error{Status: 400, Message: "unknown queued write " + op.Kind}
	}
}

// ApplyReviewResult merges the resources updated by a review submission.
func (s *Store) ApplyReviewResult(res *api.ReviewResult) {
	if res == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.applyReviewResult(res)
}

func (s *Store) applyReviewResult(res *api.ReviewResult) {
	if a := res.ResourcesUpdated.Assignment; a != nil {
		s.putAssignment(*a)
	}
	if st := res.ResourcesUpdated.ReviewStatistic; st != nil {
		s.putReviewStatistic(*st)
	}
}
