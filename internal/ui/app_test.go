package ui

import (
	"context"
	"io"
	"log"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/config"
	"github.com/twinklingwitch/sumi/internal/demo"
	"github.com/twinklingwitch/sumi/internal/session"
	"github.com/twinklingwitch/sumi/internal/store"
)

// harness drives the root model synchronously, running commands that
// complete promptly and dropping timers.
type harness struct {
	t   *testing.T
	app *App
}

func newHarness(t *testing.T, w, ht int) (*harness, func()) {
	t.Helper()
	srv := demo.Start()
	dir := t.TempDir()
	paths := config.Paths{ConfigDir: dir + "/c", CacheDir: dir + "/k", StateDir: dir + "/s"}
	if err := paths.Ensure(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(paths.DataDir())
	if err != nil {
		t.Fatal(err)
	}
	client := api.New(demo.Token, "sumi-test")
	client.BaseURL = srv.URL()
	if _, err := st.Sync(context.Background(), client, true, nil); err != nil {
		t.Fatal(err)
	}
	settings := config.Defaults()
	settings.SyncOnStartup = false
	settings.ConfirmQuit = false
	settings.AutoSyncMinutes = 0
	env := &Env{Store: st, Client: client, Paths: paths, Settings: &settings, Log: log.New(io.Discard, "", 0),
		Version: "test", Demo: true, NewClient: func(string) *api.Client { return client }}
	h := &harness{t: t, app: NewApp(env)}
	h.size(w, ht)
	return h, srv.Close
}

func (h *harness) size(w, ht int) { h.send(tea.WindowSizeMsg{Width: w, Height: ht}) }

func (h *harness) send(msg tea.Msg) {
	h.t.Helper()
	queue := []tea.Msg{msg}
	for steps := 0; len(queue) > 0 && steps < 200; steps++ {
		m := queue[0]
		queue = queue[1:]
		if b, ok := m.(tea.BatchMsg); ok {
			for _, c := range b {
				queue = append(queue, run(c)...)
			}
			continue
		}
		if _, ok := m.(tea.QuitMsg); ok {
			continue
		}
		_, cmd := h.app.Update(m)
		queue = append(queue, run(cmd)...)
		_ = h.app.View()
	}
}

// run executes a command if it finishes promptly (skipping timers).
func run(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	select {
	case m := <-ch:
		if m == nil {
			return nil
		}
		return []tea.Msg{m}
	case <-time.After(150 * time.Millisecond):
		return nil
	}
}

func (h *harness) key(keys ...string) {
	special := map[string]tea.KeyType{
		"enter": tea.KeyEnter, "esc": tea.KeyEsc, "up": tea.KeyUp, "down": tea.KeyDown,
		"left": tea.KeyLeft, "right": tea.KeyRight, "tab": tea.KeyTab, "ctrl+k": tea.KeyCtrlK,
	}
	for _, k := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		if t, ok := special[k]; ok {
			msg = tea.KeyMsg{Type: t}
		}
		h.send(msg)
	}
}

func (h *harness) view() string { return h.app.View() }

func correctAnswer(it *session.Item, q session.Question) string {
	if q == session.Reading {
		for _, r := range it.Subject.Readings {
			if r.AcceptedAnswer {
				return r.Reading
			}
		}
	}
	return it.Subject.PrimaryMeaning()
}

func TestEveryScreenRendersAtCommonSizes(t *testing.T) {
	h, done := newHarness(t, 120, 40)
	defer done()
	for _, sz := range [][2]int{{60, 18}, {80, 24}, {100, 30}, {140, 44}, {220, 60}} {
		h.size(sz[0], sz[1])
		for _, k := range []string{"d", "l", "r", "v", "s", ",", "/", "R", "L"} {
			h.key("d")
			h.key(k)
			v := h.view()
			if v == "" {
				t.Fatalf("empty view for %q at %v", k, sz)
			}
			lines := strings.Split(v, "\n")
			if len(lines) > sz[1] {
				t.Errorf("view for %q at %v has %d lines, exceeds height %d", k, sz, len(lines), sz[1])
			}
			for i, l := range lines {
				if lw := lipgloss.Width(l); lw > sz[0] {
					t.Errorf("view for %q at %v: line %d is %d cells wide", k, sz, i, lw)
					break
				}
			}
			h.key("esc", "y", "esc")
		}
	}
}

func TestReviewSessionToSummary(t *testing.T) {
	h, done := newHarness(t, 120, 40)
	defer done()
	before := len(h.app.env.Store.AvailableReviews(time.Now()))
	h.key("R")
	q, ok := h.app.top().(*quizScreen)
	if !ok {
		t.Fatalf("expected quiz screen, got %T", h.app.top())
	}
	first := true
	for i := 0; i < 400 && q.item != nil; i++ {
		ans := correctAnswer(q.item, q.q)
		if first {
			ans, first = "definitely wrong", false
			if q.q == session.Reading {
				ans = "ぬぬぬ"
			}
		}
		q.input.SetValue(ans)
		h.key("enter")
		if q.state != stateAnswered {
			t.Fatalf("answer %q was bounced: %s", ans, q.notice)
		}
		h.key("i", "enter")
	}
	if _, ok := h.app.top().(*summaryScreen); !ok {
		t.Fatalf("expected summary, got %T", h.app.top())
	}
	v := h.view()
	if !strings.Contains(v, "Review session complete") || !strings.Contains(v, "ANSWERED INCORRECTLY") {
		t.Fatal("summary missing expected sections")
	}
	if after := len(h.app.env.Store.AvailableReviews(time.Now())); after != 0 || before == 0 {
		t.Fatalf("reviews before=%d after=%d", before, after)
	}
	h.key("enter")
	if _, ok := h.app.top().(*dashboardScreen); !ok {
		t.Fatalf("expected dashboard after summary, got %T", h.app.top())
	}
}

func TestLessonFlowStartsAssignments(t *testing.T) {
	h, done := newHarness(t, 120, 40)
	defer done()
	before := len(h.app.env.Store.AvailableLessons())
	h.key("L")
	ls, ok := h.app.top().(*lessonScreen)
	if !ok {
		t.Fatalf("expected lesson screen, got %T", h.app.top())
	}
	batch := len(ls.items)
	for i := 0; i < 50 && !ls.ready; i++ {
		h.key("right")
	}
	h.key("enter")
	for i := 0; i < 100 && ls.quiz != nil && ls.quiz.item != nil; i++ {
		ls.quiz.input.SetValue(correctAnswer(ls.quiz.item, ls.quiz.q))
		h.key("enter", "enter")
		if _, still := h.app.top().(*lessonScreen); !still {
			break
		}
	}
	if _, ok := h.app.top().(*summaryScreen); !ok {
		t.Fatalf("expected summary, got %T", h.app.top())
	}
	if after := len(h.app.env.Store.AvailableLessons()); after != before-batch {
		t.Fatalf("lessons before=%d after=%d batch=%d", before, after, batch)
	}
}

func TestPaletteAndHelp(t *testing.T) {
	h, done := newHarness(t, 120, 40)
	defer done()
	h.key("ctrl+k")
	if h.app.palette == nil {
		t.Fatal("palette should open")
	}
	h.key("s", "t", "a", "t", "enter")
	if _, ok := h.app.top().(*statsScreen); !ok {
		t.Fatalf("palette should navigate to statistics, got %T", h.app.top())
	}
	h.key("?")
	if !strings.Contains(h.view(), "Keyboard shortcuts") {
		t.Fatal("help overlay missing")
	}
}

func TestSynonymFromDetail(t *testing.T) {
	h, done := newHarness(t, 120, 40)
	defer done()
	h.send(openSubjectMsg{id: 104})
	h.key("a")
	for _, r := range "human" {
		h.key(string(r))
	}
	h.key("enter")
	syn := h.app.env.Store.Synonyms(104)
	h.key("tab")
	if d, ok := h.app.top().(*detailScreen); !ok || d.relIdx != 0 {
		t.Fatalf("tab should select a related item on the detail page, top=%T", h.app.top())
	}
	if len(syn) != 1 || syn[0] != "human" {
		t.Fatalf("synonyms = %v", syn)
	}
}
