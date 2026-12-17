package session

import (
	"testing"

	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/store"
)

func mk(id int, obj string) *Item {
	return NewItem(&store.Subject{ID: id, Object: obj}, id*10, 1)
}

func TestSessionCompletesAllItems(t *testing.T) {
	items := []*Item{mk(1, api.ObjectRadical), mk(2, api.ObjectKanji), mk(3, api.ObjectVocabulary), mk(4, api.ObjectKanaVocabulary)}
	s := New(items, Options{ActiveSize: 2, Seed: 42})
	done, wrongOnce := 0, false
	for i := 0; i < 100; i++ {
		_, _, ok := s.Next()
		if !ok {
			break
		}
		correct := true
		if !wrongOnce {
			correct, wrongOnce = false, true
		}
		if _, fin := s.Answer(correct); fin {
			done++
		}
	}
	if done != 4 || s.Remaining() != 0 {
		t.Fatalf("done=%d remaining=%d", done, s.Remaining())
	}
	st := s.Stats()
	if st.Incorrect != 1 || st.Correct != 3 {
		t.Fatalf("stats = %+v", st)
	}
	// radical (1) + kanji (2) + vocab (2) + kana vocab (1) + one retry
	if st.QuestionsAsked != 7 {
		t.Fatalf("questions asked = %d", st.QuestionsAsked)
	}
}

func TestBackToBack(t *testing.T) {
	items := []*Item{mk(1, api.ObjectKanji), mk(2, api.ObjectKanji), mk(3, api.ObjectKanji)}
	s := New(items, Options{ActiveSize: 3, BackToBack: true, Seed: 7})
	for i := 0; i < 3; i++ {
		a, _, _ := s.Next()
		s.Answer(true)
		b, _, _ := s.Next()
		if a != b {
			t.Fatal("back-to-back should ask the paired question next")
		}
		if _, fin := s.Answer(true); !fin {
			t.Fatal("item should be finished")
		}
	}
}

func TestWrapUp(t *testing.T) {
	var items []*Item
	for i := 1; i <= 20; i++ {
		items = append(items, mk(i, api.ObjectRadical))
	}
	s := New(items, Options{ActiveSize: 5, Seed: 1})
	s.WrapUp()
	n := 0
	for {
		if _, _, ok := s.Next(); !ok {
			break
		}
		s.Answer(true)
		n++
	}
	if n != 5 {
		t.Fatalf("wrap-up should finish only the active window, finished %d", n)
	}
}

func TestProjectedStage(t *testing.T) {
	cases := [][4]int{{1, 0, 0, 2}, {4, 1, 0, 3}, {6, 1, 0, 4}, {8, 2, 1, 4}, {2, 3, 3, 1}, {8, 0, 0, 9}}
	for _, c := range cases {
		if got := ProjectedStage(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("ProjectedStage(%d,%d,%d)=%d want %d", c[0], c[1], c[2], got, c[3])
		}
	}
}

func TestUndo(t *testing.T) {
	items := []*Item{mk(1, api.ObjectKanji), mk(2, api.ObjectRadical)}
	s := New(items, Options{ActiveSize: 2, QuestionOrder: "meaning_first", Seed: 3})

	// Undo a wrong answer: the item is as if it was never answered.
	it, q, _ := s.Next()
	s.Answer(false)
	if !s.CanUndo() || !s.Undo() {
		t.Fatal("undo should be possible right after answering")
	}
	if it.Wrong() || it.AnsweredQuestion != 0 {
		t.Fatalf("item not restored: %+v", it)
	}
	if cur, cq, _ := s.Current(); cur != it || cq != q {
		t.Fatal("the same question should be current again")
	}
	if s.CanUndo() {
		t.Fatal("only one level of undo")
	}

	// Undo an answer that completed an item: it returns to the active window.
	r := New([]*Item{mk(9, api.ObjectRadical)}, Options{ActiveSize: 1, Seed: 1})
	rad, _, _ := r.Next()
	if _, fin := r.Answer(true); !fin || len(r.Completed()) != 1 {
		t.Fatal("a radical completes with one correct answer")
	}
	r.Undo()
	if rad.Done() || len(r.Completed()) != 0 || len(r.Active()) != 1 {
		t.Fatalf("undo of a completing answer failed: done=%v completed=%d active=%d", rad.Done(), len(r.Completed()), len(r.Active()))
	}

	// After Next, the answer is final.
	s.Answer(true)
	s.Next()
	if s.CanUndo() {
		t.Fatal("undo must not survive Next")
	}
}
