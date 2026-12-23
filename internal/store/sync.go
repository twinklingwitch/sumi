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
	Removed  int // cached records WaniKani no longer has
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

// Sync flushes queued writes and pulls everything changed since the last
// sync. When full is true everything is downloaded again, and records that
// WaniKani no longer has are removed.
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

	report(Progress{Stage: "Delivering queued changes"})
	rep.FlushReport, err = s.FlushPending(ctx, c)
	if discarded > 0 {
		rep.Dropped += discarded
		rep.Reasons = append(rep.Reasons, fmt.Sprintf("%d changes queued by another account discarded", discarded))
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

	for _, col := range []struct {
		name string
		n    *int
	}{
		{"subjects", &rep.Subjects},
		{"assignments", &rep.Assignments},
		{"review_statistics", &rep.Statistics},
		{"study_materials", &rep.Materials},
		{"level_progressions", &rep.Levels},
	} {
		p := puller{ctx: ctx, s: s, c: c, gen: gen, name: col.name, report: report}
		if err := p.run(); err != nil {
			return rep, fmt.Errorf("%s: %w", col.name, err)
		}
		*col.n = p.got
		rep.Removed += p.removed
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

// puller downloads one collection into the store.
type puller struct {
	ctx    context.Context
	s      *Store
	c      *api.Client
	gen    int
	name   string
	report func(Progress)

	got, removed int
}

func (p *puller) run() error {
	s := p.s
	switch p.name {
	case "subjects":
		s.mu.RLock()
		cursor := s.subjects.Cursor
		s.mu.RUnlock()
		return pull(p, "Subjects", cursor, func() map[int]*Subject { return s.subjects.Subjects },
			func(r api.Resource[api.Subject]) {
				s.subjects.Subjects[r.ID] = &Subject{ID: r.ID, Object: r.Object, UpdatedAt: r.DataUpdatedAt, Subject: r.Data}
				s.subjectsRev++
			},
			func(newest time.Time) {
				if s.subjects.Cursor == nil || !newest.Equal(*s.subjects.Cursor) || p.removed > 0 {
					s.subjectsRev++
				}
				s.subjects.Cursor = &newest
			})
	case "assignments":
		return pull(p, "Assignments", s.cursor(p.name), func() map[int]*Assignment { return s.progress.Assignments }, s.putAssignment, s.setCursor(p.name))
	case "review_statistics":
		return pull(p, "Review statistics", s.cursor(p.name), func() map[int]*ReviewStatistic { return s.progress.ReviewStatistics }, s.putReviewStatistic, s.setCursor(p.name))
	case "study_materials":
		return pull(p, "Study materials", s.cursor(p.name), func() map[int]*StudyMaterial { return s.progress.StudyMaterials }, s.putStudyMaterial, s.setCursor(p.name))
	case "level_progressions":
		return pull(p, "Level history", s.cursor(p.name), func() map[int]*LevelProgression { return s.progress.LevelProgressions },
			func(r api.Resource[api.LevelProgression]) {
				s.progress.LevelProgressions[r.ID] = &LevelProgression{ID: r.ID, UpdatedAt: r.DataUpdatedAt, LevelProgression: r.Data}
			}, s.setCursor(p.name))
	}
	return errors.New("unknown collection")
}

func (s *Store) cursor(name string) *time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if t, ok := s.progress.Cursors[name]; ok {
		return &t
	}
	return nil
}

func (s *Store) setCursor(name string) func(time.Time) {
	return func(t time.Time) { s.progress.Cursors[name] = t }
}

// pull fetches what changed since cursor, or everything if it is nil, and
// hands each record to put. After a complete download, cached records that
// weren't in it are removed. All the callbacks run with the store locked.
func pull[T, C any](p *puller, stage string, cursor *time.Time, cached func() map[int]*C, put func(api.Resource[T]), setCursor func(time.Time)) error {
	newest := cursor
	// Only records from before the download can be stale; one created while
	// it runs, by a review say, may rightly be missing from it.
	stale := map[int]bool{}
	if cursor == nil {
		if err := p.s.update(p.gen, func() {
			for id := range cached() {
				stale[id] = true
			}
		}); err != nil {
			return err
		}
	}
	expect := 0
	_, err := api.ListAll(p.ctx, p.c, p.name, api.Query{UpdatedAfter: cursor}, func(page []api.Resource[T], total int) error {
		if err := p.s.update(p.gen, func() {
			for _, r := range page {
				put(r)
				delete(stale, r.ID)
				if newest == nil || r.DataUpdatedAt.After(*newest) {
					t := r.DataUpdatedAt
					newest = &t
				}
			}
		}); err != nil {
			return err
		}
		p.got += len(page)
		expect = max(expect, total)
		p.report(Progress{Stage: stage, Done: p.got, Total: total})
		return nil
	})
	if err != nil {
		return err
	}
	return p.s.update(p.gen, func() {
		// Don't trust a short or empty answer to be complete.
		if len(stale) > 0 && p.got > 0 && p.got >= expect {
			for id := range stale {
				delete(cached(), id)
			}
			p.removed = len(stale)
			p.s.reindex()
		}
		if newest != nil {
			setCursor(*newest)
		}
	})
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
// queued, since the user can grant the permission. So do lessons and reviews
// during vacation mode, when WaniKani takes none. The first transient failure
// ends the flush without an error; the rest stay queued.
func (s *Store) FlushPending(ctx context.Context, c *api.Client) (rep FlushReport, err error) {
	s.flushMu.Lock()
	defer s.flushMu.Unlock()
	s.mu.RLock()
	gen := s.gen
	var ops []PendingOp
	for _, op := range s.progress.Pending {
		if op.Kind == OpMaterial || !s.onVacation() {
			ops = append(ops, op)
		}
	}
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
			if s.takePending(op) {
				s.progress.Pending = append(s.progress.Pending, op)
			}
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
	case OpReview:
		res, err := c.CreateReview(ctx, api.ReviewInput{
			AssignmentID:            op.AssignmentID,
			IncorrectMeaningAnswers: op.IncorrectMeaning,
			IncorrectReadingAnswers: op.IncorrectReading,
			CreatedAt:               &at,
		})
		return func(s *Store) { s.applyReviewResult(res) }, err
	case OpStart:
		res, err := c.StartAssignment(ctx, op.AssignmentID, &at)
		return func(s *Store) { s.putAssignment(*res) }, err
	case OpMaterial:
		res, err := deliverMaterial(ctx, c, op)
		return func(s *Store) {
			if res != nil {
				s.putStudyMaterial(*res)
			}
		}, err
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
