package store

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/twinklingwitch/sumi/internal/api"
)

// Kinds of queued writes.
const (
	OpReview   = "review"
	OpStart    = "start"
	OpMaterial = "material"
)

// Edits to notes and synonyms are queued as changes rather than as the whole
// record, so that delivering one late doesn't undo what was changed on
// another device in the meantime. Until an edit is delivered it is applied on
// top of the cached record whenever that is read.

// applyMaterial makes the changes in op to m.
func applyMaterial(op PendingOp, m *api.StudyMaterial) {
	if op.MeaningNote != nil {
		v := *op.MeaningNote
		m.MeaningNote = &v
	}
	if op.ReadingNote != nil {
		v := *op.ReadingNote
		m.ReadingNote = &v
	}
	m.MeaningSynonyms = union(minus(m.MeaningSynonyms, op.RemoveSynonyms), op.AddSynonyms)
}

// mergeMaterial combines two edits of one subject, the later one winning.
func mergeMaterial(old, op PendingOp) PendingOp {
	if op.MeaningNote == nil {
		op.MeaningNote = old.MeaningNote
	}
	if op.ReadingNote == nil {
		op.ReadingNote = old.ReadingNote
	}
	op.AddSynonyms, op.RemoveSynonyms =
		union(minus(old.AddSynonyms, op.RemoveSynonyms), op.AddSynonyms),
		union(minus(old.RemoveSynonyms, op.AddSynonyms), op.RemoveSynonyms)
	return op
}

func hasFold(list []string, v string) bool {
	return slices.ContainsFunc(list, func(s string) bool { return strings.EqualFold(s, v) })
}

func minus(a, b []string) []string {
	var out []string
	for _, v := range a {
		if !hasFold(b, v) {
			out = append(out, v)
		}
	}
	return out
}

func union(a, b []string) []string {
	out := slices.Clone(a)
	for _, v := range b {
		if !hasFold(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func note(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// deliverMaterial applies op to WaniKani's current version of the record.
func deliverMaterial(ctx context.Context, c *api.Client, op PendingOp) (*api.Resource[api.StudyMaterial], error) {
	cur, err := c.StudyMaterialFor(ctx, op.SubjectID)
	if err != nil {
		return nil, err
	}
	var before api.StudyMaterial
	if cur != nil {
		before = cur.Data
	}
	after := before
	applyMaterial(op, &after)
	in := api.StudyMaterialInput{MeaningSynonyms: after.MeaningSynonyms}
	if in.MeaningSynonyms == nil {
		in.MeaningSynonyms = []string{}
	}
	changed := !slices.Equal(before.MeaningSynonyms, after.MeaningSynonyms)
	if note(before.MeaningNote) != note(after.MeaningNote) {
		in.MeaningNote, changed = after.MeaningNote, true
	}
	if note(before.ReadingNote) != note(after.ReadingNote) {
		in.ReadingNote, changed = after.ReadingNote, true
	}
	switch {
	case !changed:
		return cur, nil // nil when there is nothing to record at all
	case cur != nil:
		return c.UpdateStudyMaterial(ctx, cur.ID, in)
	}
	in.SubjectID = op.SubjectID
	return c.CreateStudyMaterial(ctx, in)
}

// SaveMaterial records an edit to a subject's notes or synonyms and tries to
// deliver it. The edit is written to disk first, so it survives being
// offline: queued reports that it is still waiting, and err then says why.
// When queued is false and err isn't nil, WaniKani rejected the edit and it
// has been undone.
func (s *Store) SaveMaterial(ctx context.Context, c *api.Client, op PendingOp) (queued bool, err error) {
	gen := s.Generation()
	op.Kind, op.CreatedAt = OpMaterial, time.Now()
	s.Enqueue(op)

	// A sync may be busy delivering a long queue.
	for !s.flushMu.TryLock() {
		select {
		case <-ctx.Done():
			return true, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	defer s.flushMu.Unlock()
	s.mu.RLock()
	i := s.pendingMaterial(op.SubjectID)
	if i >= 0 {
		op = s.progress.Pending[i]
	}
	s.mu.RUnlock()
	if i < 0 {
		return false, nil // that sync delivered it
	}
	apply, err := deliver(ctx, c, op)
	if err != nil && !permanent(err) {
		return true, err
	}
	if uerr := s.update(gen, func() {
		if err == nil {
			apply(s)
		}
		s.takePending(op)
	}); uerr != nil {
		return false, uerr
	}
	_ = s.SaveProgress()
	return false, err
}

// pendingMaterial returns the queue index of a subject's edit, or -1. The
// queue holds at most one per subject. It requires mu.
func (s *Store) pendingMaterial(subjectID int) int {
	return slices.IndexFunc(s.progress.Pending, func(p PendingOp) bool {
		return p.Kind == OpMaterial && p.SubjectID == subjectID
	})
}
