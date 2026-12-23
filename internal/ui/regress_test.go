package ui

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/charmbracelet/bubbles/spinner"

	"github.com/twinklingwitch/sumi/internal/session"
)

// Regression tests for bugs found in review.

func TestEmptyListsDoNotCrash(t *testing.T) {
	h, done := newHarness(t, 120, 40)
	defer done()
	h.key("/")
	typeLine(h, "zzzzqqqq")
	h.key("down", "enter", "esc", "j", "G", "enter") // no matches
	h.send(navMsg{PageLevels})
	l := h.app.top().(*levelsScreen)
	l.level = 40 // no cached subjects in the demo
	l.load()
	h.key("right", "down", "enter")
}

func TestIdleSpinnerDoesNotTick(t *testing.T) {
	h, done := newHarness(t, 120, 40)
	defer done()
	h.app.syncing = false
	_, cmd := h.app.Update(spinner.TickMsg{ID: h.app.spin.ID()})
	if cmd != nil {
		t.Fatal("the header spinner should stop ticking when no sync is running")
	}
}

// answerUntilHeld answers correctly until an item is complete and held.
func answerUntilHeld(h *harness, q *quizScreen) {
	for q.pending == nil && q.item != nil {
		q.input.SetValue(correctAnswer(q.item, q.q))
		h.key("enter")
		if q.pending == nil {
			h.key("enter")
		}
	}
}

func TestLeavingAQuizSendsTheHeldAnswer(t *testing.T) {
	h, done := newHarness(t, 120, 40)
	defer done()
	h.key("R")
	q := h.app.top().(*quizScreen)
	answerUntilHeld(h, q)
	it := q.pending
	st := h.app.env.Store
	h.key("ctrl+k")
	typeLine(h, "stat")
	h.key("enter")
	if _, ok := h.app.top().(*statsScreen); !ok {
		t.Fatalf("top = %T", h.app.top())
	}
	if !h.waitFor(func() bool { return st.Assignment(it.Subject.ID).SRSStage != it.SRSStage }, 3*time.Second) {
		t.Fatal("the completed answer was lost")
	}
}

func TestSecondReviewSessionIsRefused(t *testing.T) {
	h, done := newHarness(t, 120, 40)
	defer done()
	h.key("R", "ctrl+k")
	typeLine(h, "start rev")
	h.key("enter")
	n := 0
	for _, s := range h.app.stack {
		if _, ok := s.(*quizScreen); ok {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d review sessions open over the same items", n)
	}
}

func TestSettingsShowsSelectedRow(t *testing.T) {
	h, done := newHarness(t, 80, 24)
	defer done()
	h.key(",")
	for i, it := range settingsList {
		h.key("g")
		for j := 0; j < i; j++ {
			h.key("down")
		}
		if !strings.Contains(h.view(), it.label) {
			t.Errorf("%q is selected but not visible at 80x24", it.label)
		}
	}
}

func TestPlayerSettingOfSpaces(t *testing.T) { _, _ = findPlayer("  ") }
func TestOfflineAutoSyncBacksOff(t *testing.T) {
	h, done := newHarness(t, 120, 40)
	done() // server gone
	h.app.env.Client.MaxRetries = 0
	h.app.env.Settings.AutoSyncMinutes = 5
	h.app.env.Store.SetLastSync(time.Now().Add(-time.Hour))
	h.app.Update(tickMsg(time.Now()))
	if !h.app.syncing {
		t.Fatal("an overdue sync should start")
	}
	h.app.Update(syncDoneMsg{id: h.app.syncID, err: errors.New("offline")})
	h.app.Update(tickMsg(time.Now()))
	if h.app.syncing {
		t.Fatal("a failed sync should not be retried on the next tick")
	}
}

// refuse makes every request fail with a status.
type refuse int

func (r refuse) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: int(r), Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}"))}, nil
}

func TestReadOnlyTokenKeepsAnswers(t *testing.T) {
	h, done := newHarness(t, 120, 40)
	defer done()
	h.app.env.Client.HTTP = &http.Client{Transport: refuse(403)}
	h.key("R")
	q := h.app.top().(*quizScreen)
	answerUntilHeld(h, q)
	it := q.pending
	h.key("enter")
	if !h.waitFor(func() bool { return len(h.app.env.Store.Pending()) == 1 }, 3*time.Second) {
		t.Fatal("an answer refused for lack of permission should stay queued")
	}
	if q.outcomes[it].failed != "" {
		t.Error("a queued answer is shown as failed")
	}
}

func TestShutdownKeepsTheHeldAnswer(t *testing.T) {
	h, done := newHarness(t, 120, 40)
	defer done()
	h.key("R")
	answerUntilHeld(h, h.app.top().(*quizScreen))
	h.app.Shutdown()
	h.app.Shutdown()
	if n := len(h.app.env.Store.Pending()); n != 1 {
		t.Fatalf("%d answers queued, want 1", n)
	}
}

func TestAbandonedSyncIsIgnored(t *testing.T) {
	h, done := newHarness(t, 120, 40)
	defer done()
	h.app.startSync(false)
	old := h.app.syncID
	h.app.Update(logoutMsg{})
	if h.app.syncing {
		t.Fatal("still syncing after signing out")
	}
	h.app.Update(loggedInMsg{})
	h.app.env.Client = h.app.env.NewClient("")
	h.app.Update(syncDoneMsg{id: old, err: errors.New("cancelled")})
	if h.app.syncErr != nil {
		t.Fatal("the previous account's sync was taken for the new one's")
	}
}

func TestEditingTheMiddleOfAReading(t *testing.T) {
	h, done := newHarness(t, 120, 40)
	defer done()
	h.key("R")
	q := h.app.top().(*quizScreen)
	for i := 0; q.q != session.Reading && i < 200; i++ {
		q.input.SetValue(correctAnswer(q.item, q.q))
		h.key("enter")
		h.key("enter")
	}
	if q.q != session.Reading {
		t.Skip("no reading question")
	}
	q.input.SetValue("みり")
	q.input.SetCursor(1)
	h.key("d", "o")
	if v, at := q.input.Value(), q.input.Position(); v != "みどり" || at != 2 {
		t.Fatalf("value %q, cursor %d", v, at)
	}
}

func TestSyncKeepsTheSearchSelection(t *testing.T) {
	h, done := newHarness(t, 120, 40)
	defer done()
	h.key("/")
	typeLine(h, "type:kanji")
	s := h.app.top().(*searchScreen)
	if len(s.results) < 4 {
		t.Fatalf("only %d results", len(s.results))
	}
	s.cursor = 3
	id := s.results[3].Subject.ID
	h.send(dataChangedMsg{})
	if s.cursor != 3 || s.results[s.cursor].Subject.ID != id {
		t.Fatalf("selection moved to %d", s.cursor)
	}
}

func TestOfflineSynonymIsKept(t *testing.T) {
	h, done := newHarness(t, 120, 40)
	done() // server gone
	h.app.env.Client.MaxRetries = 0
	h.send(openSubjectMsg{id: 104})
	h.key("a", "h", "i", "enter")
	st := h.app.env.Store
	if !h.waitFor(func() bool { return strings.Contains(h.view(), "will sync later") }, 5*time.Second) {
		t.Error("the user isn't told that the synonym waits for a connection")
	}
	if syn := st.Synonyms(104); len(syn) != 1 || syn[0] != "hi" || len(st.Pending()) != 1 {
		t.Fatalf("synonyms = %v, pending = %v", syn, st.Pending())
	}
}

func TestVacationOffersNothing(t *testing.T) {
	h, done := newHarness(t, 120, 40)
	defer done()
	u := *h.app.env.Store.User()
	now := time.Now()
	u.CurrentVacationStartedAt = &now
	h.app.env.Store.SetUser(u)
	h.key("R")
	if _, ok := h.app.top().(*quizScreen); ok {
		t.Fatal("reviews started during vacation mode")
	}
	if !strings.Contains(h.view(), "Vacation mode is on") {
		t.Fatal("no explanation shown")
	}
}

// Over a slow connection several keys can arrive at once.
func TestKeysArrivingTogether(t *testing.T) {
	h, done := newHarness(t, 120, 40)
	defer done()
	h.key(":stat", "enter")
	if _, ok := h.app.top().(*statsScreen); !ok {
		t.Fatalf("top = %T, want statistics", h.app.top())
	}
	h.key("v")
	l := h.app.top().(*levelsScreen)
	h.key("j", "j")
	want := l.cursor
	h.key("k", "k")
	if h.key("jj"); want == 0 || l.cursor != want {
		t.Fatalf("cursor = %d, want %d", l.cursor, want)
	}
	h.send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("RR"), Paste: true})
	if _, ok := h.app.top().(*levelsScreen); !ok {
		t.Fatal("pasted text was taken for key presses")
	}
}
