// Package session implements the quiz engine shared by reviews, lesson
// quizzes and self-study: an active window of items, each with a meaning
// and (usually) a reading question, re-asked until answered correctly.
package session

import (
	"math/rand/v2"
	"sort"

	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/config"
	"github.com/twinklingwitch/sumi/internal/store"
)

// Question is the kind of prompt.
type Question int

const (
	Meaning Question = iota
	Reading
)

func (q Question) String() string {
	if q == Reading {
		return "Reading"
	}
	return "Meaning"
}

// Item is one subject in a session.
type Item struct {
	Subject      *store.Subject
	AssignmentID int
	SRSStage     int

	NeedsReading     bool
	MeaningDone      bool
	ReadingDone      bool
	MeaningWrong     int
	ReadingWrong     int
	AnsweredQuestion int // number of answers given (for ordering)
}

// Done reports whether every question for the item is answered correctly.
func (it *Item) Done() bool { return it.MeaningDone && (!it.NeedsReading || it.ReadingDone) }

// Started reports whether any question has been answered.
func (it *Item) Started() bool {
	return it.MeaningDone || it.ReadingDone || it.MeaningWrong > 0 || it.ReadingWrong > 0
}

// Wrong reports whether the item was answered incorrectly at least once.
func (it *Item) Wrong() bool { return it.MeaningWrong+it.ReadingWrong > 0 }

func (it *Item) pending() []Question {
	var q []Question
	if !it.MeaningDone {
		q = append(q, Meaning)
	}
	if it.NeedsReading && !it.ReadingDone {
		q = append(q, Reading)
	}
	return q
}

// Options configure a session.
type Options struct {
	ActiveSize    int
	QuestionOrder string
	BackToBack    bool
	Seed          uint64
}

// Session is a quiz over a set of items.
type Session struct {
	opts    Options
	rng     *rand.Rand
	backlog []*Item
	active  []*Item
	done    []*Item
	wrapUp  bool

	cur  *Item
	curQ Question
	// last item asked, so we avoid immediately repeating it.
	last *Item
	// undo holds the state before the most recent answer, until Next.
	undo *undoState

	Total int
}

// NeedsReading reports whether a subject has a reading question.
func NeedsReading(s *store.Subject) bool {
	return s.Object == api.ObjectKanji || s.Object == api.ObjectVocabulary
}

// NewItem builds an item for a subject.
func NewItem(s *store.Subject, assignmentID, stage int) *Item {
	return &Item{Subject: s, AssignmentID: assignmentID, SRSStage: stage, NeedsReading: NeedsReading(s)}
}

// New creates a session. Items are consumed in the given order.
func New(items []*Item, opts Options) *Session {
	if opts.ActiveSize <= 0 {
		opts.ActiveSize = 10
	}
	seed := opts.Seed
	if seed == 0 {
		seed = rand.Uint64()
	}
	s := &Session{
		opts:    opts,
		rng:     rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)),
		backlog: append([]*Item(nil), items...),
		Total:   len(items),
	}
	s.fill()
	return s
}

// OrderItems sorts items in place according to a review-order setting.
func OrderItems(items []*Item, order string, assignments map[int]*store.Assignment, seed uint64) {
	r := rand.New(rand.NewPCG(seed, seed+1))
	r.Shuffle(len(items), func(i, j int) { items[i], items[j] = items[j], items[i] })
	switch order {
	case config.OrderLevelFirst:
		sort.SliceStable(items, func(i, j int) bool { return items[i].Subject.Level < items[j].Subject.Level })
	case config.OrderSRSFirst:
		sort.SliceStable(items, func(i, j int) bool { return items[i].SRSStage < items[j].SRSStage })
	case config.OrderTypeFirst:
		sort.SliceStable(items, func(i, j int) bool {
			return store.TypeRank(items[i].Subject.Object) < store.TypeRank(items[j].Subject.Object)
		})
	case config.OrderOldestFirst:
		sort.SliceStable(items, func(i, j int) bool {
			a, b := assignments[items[i].AssignmentID], assignments[items[j].AssignmentID]
			if a == nil || b == nil || a.AvailableAt == nil || b.AvailableAt == nil {
				return false
			}
			return a.AvailableAt.Before(*b.AvailableAt)
		})
	}
}

func (s *Session) fill() {
	for !s.wrapUp && len(s.active) < s.opts.ActiveSize && len(s.backlog) > 0 {
		s.active = append(s.active, s.backlog[0])
		s.backlog = s.backlog[1:]
	}
}

// WrapUp stops pulling new items; the session ends once active items finish.
func (s *Session) WrapUp() {
	s.wrapUp = true
}

// Unwrap resumes pulling items after WrapUp.
func (s *Session) Unwrap() {
	s.wrapUp = false
	s.fill()
}

// WrappingUp reports whether wrap-up mode is on.
func (s *Session) WrappingUp() bool { return s.wrapUp }

// Remaining is the number of items not yet completed (active + backlog,
// or active only while wrapping up).
func (s *Session) Remaining() int {
	if s.wrapUp {
		return len(s.active)
	}
	return len(s.active) + len(s.backlog)
}

// Completed returns finished items in completion order.
func (s *Session) Completed() []*Item { return s.done }

// Active returns the items currently in rotation.
func (s *Session) Active() []*Item { return s.active }

// Current returns the question being asked.
func (s *Session) Current() (*Item, Question, bool) {
	if s.cur == nil {
		return nil, Meaning, false
	}
	return s.cur, s.curQ, true
}

type undoState struct {
	item      *Item
	prev      Item
	last      *Item
	removedAt int // index in active the item was removed from, or -1
}

// CanUndo reports whether the last answer can still be taken back, which
// is possible until the next question is asked.
func (s *Session) CanUndo() bool { return s.undo != nil }

// Undo takes back the last answer, restoring the item (and returning it to
// the active window if that answer completed it). The same question becomes
// current again.
func (s *Session) Undo() bool {
	u := s.undo
	if u == nil {
		return false
	}
	*u.item = u.prev
	s.last = u.last
	if u.removedAt >= 0 {
		s.done = s.done[:len(s.done)-1]
		i := min(u.removedAt, len(s.active))
		s.active = append(s.active[:i], append([]*Item{u.item}, s.active[i:]...)...)
	}
	s.cur = u.item
	s.undo = nil
	return true
}

// Next selects the next question. It returns false when the session is over.
func (s *Session) Next() (*Item, Question, bool) {
	s.undo = nil
	s.fill()
	if len(s.active) == 0 {
		s.cur = nil
		return nil, Meaning, false
	}
	// Back-to-back: finish the other half of the current item first.
	if s.opts.BackToBack && s.cur != nil && !s.cur.Done() {
		for _, q := range s.cur.pending() {
			if q != s.curQ {
				s.curQ = q
				return s.cur, s.curQ, true
			}
		}
	}
	candidates := s.active
	if len(candidates) > 1 && s.last != nil {
		filtered := make([]*Item, 0, len(candidates))
		for _, it := range candidates {
			if it != s.last {
				filtered = append(filtered, it)
			}
		}
		candidates = filtered
	}
	it := candidates[s.rng.IntN(len(candidates))]
	p := it.pending()
	q := p[0]
	if len(p) > 1 {
		switch s.opts.QuestionOrder {
		case config.QuestionMeaning:
			q = Meaning
		case config.QuestionReading:
			q = Reading
		default:
			q = p[s.rng.IntN(len(p))]
		}
	}
	s.cur, s.curQ = it, q
	return it, q, true
}

// Answer records the result for the current question. It returns the item
// and whether the item is now complete (and should be submitted).
func (s *Session) Answer(correct bool) (*Item, bool) {
	it := s.cur
	if it == nil {
		return nil, false
	}
	s.undo = &undoState{item: it, prev: *it, last: s.last, removedAt: -1}
	it.AnsweredQuestion++
	if correct {
		if s.curQ == Meaning {
			it.MeaningDone = true
		} else {
			it.ReadingDone = true
		}
	} else {
		if s.curQ == Meaning {
			it.MeaningWrong++
		} else {
			it.ReadingWrong++
		}
	}
	s.last = it
	if it.Done() {
		for i, a := range s.active {
			if a == it {
				s.active = append(s.active[:i], s.active[i+1:]...)
				s.undo.removedAt = i
				break
			}
		}
		s.done = append(s.done, it)
		return it, true
	}
	return it, false
}

// Stats summarises the session so far.
type Stats struct {
	Completed, Correct, Incorrect int
	QuestionsAsked                int
	QuestionsWrong                int
}

// Accuracy returns the per-item accuracy 0–1 (items with no mistakes).
func (st Stats) Accuracy() float64 {
	if st.Completed == 0 {
		return 1
	}
	return float64(st.Correct) / float64(st.Completed)
}

// Stats computes session statistics.
func (s *Session) Stats() Stats {
	var st Stats
	for _, it := range s.done {
		st.Completed++
		if it.Wrong() {
			st.Incorrect++
		} else {
			st.Correct++
		}
	}
	for _, it := range append(append([]*Item{}, s.done...), s.active...) {
		st.QuestionsAsked += it.AnsweredQuestion
		st.QuestionsWrong += it.MeaningWrong + it.ReadingWrong
	}
	return st
}

// ProjectedStage computes the SRS stage after a review, following
// WaniKani's published algorithm.
func ProjectedStage(current, incorrectMeaning, incorrectReading int) int {
	incorrect := incorrectMeaning + incorrectReading
	if incorrect == 0 {
		return min(current+1, api.StageBurned)
	}
	adjust := (incorrect + 1) / 2
	penalty := 1
	if current >= api.StageGuru1 {
		penalty = 2
	}
	return max(api.StageApprentice1, current-adjust*penalty)
}
