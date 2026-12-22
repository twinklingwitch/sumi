package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The simple-mode tests switch the package palette, so they live in a file
// that sorts after the default-interface tests.

func typeLine(h *harness, s string) {
	for _, r := range s {
		h.key(string(r))
	}
}

func TestSimpleMode(t *testing.T) {
	SetPlain()

	t.Run("screens fit", func(t *testing.T) {
		h, done := newHarness(t, 120, 40)
		defer done()
		for _, sz := range [][2]int{{40, 10}, {80, 24}, {120, 40}, {200, 60}} {
			h.size(sz[0], sz[1])
			for _, k := range []string{"d", "v", "s", ",", "/", "?", "r", "l"} {
				h.key("d")
				h.key(k)
				v := h.view()
				lines := strings.Split(v, "\n")
				if len(lines) > sz[1] {
					t.Errorf("%q at %v: %d lines > %d", k, sz, len(lines), sz[1])
				}
				for i, l := range lines {
					if lw := lipgloss.Width(l); lw > sz[0] {
						t.Errorf("%q at %v: line %d is %d wide", k, sz, i, lw)
						break
					}
				}
				if strings.ContainsAny(v, "╭╮╰╯") {
					t.Errorf("%q at %v: simple mode should not draw boxes", k, sz)
				}
				h.key("esc", "y", "esc", "q")
			}
		}
	})

	t.Run("review session", func(t *testing.T) {
		h, done := newHarness(t, 100, 30)
		defer done()
		h.key("r")
		q, ok := h.app.top().(*quizScreen)
		if !ok {
			t.Fatalf("r should start reviews, got %T", h.app.top())
		}
		for i := 0; i < 400 && q.item != nil; i++ {
			q.input.SetValue(correctAnswer(q.item, q.q))
			h.key("enter", "enter")
		}
		h.waitFor(h.topIs(&summaryScreen{}), 10*time.Second)
		if _, ok := h.app.top().(*summaryScreen); !ok {
			t.Fatalf("expected summary, got %T", h.app.top())
		}
		if !strings.Contains(h.view(), "Review session finished") {
			t.Fatal("plain summary missing")
		}
		h.key("q")
		if _, ok := h.app.top().(*dashboardScreen); !ok {
			t.Fatalf("q on the summary should return to the dashboard, got %T", h.app.top())
		}
	})

	t.Run("command line", func(t *testing.T) {
		h, done := newHarness(t, 100, 30)
		defer done()
		h.key(":")
		typeLine(h, "it")
		h.key("tab")
		if got := h.app.cmdline.Value(); got != "item " {
			t.Fatalf("tab completion = %q", got)
		}
		typeLine(h, "jinkou")
		h.key("enter")
		d, ok := h.app.top().(*detailScreen)
		if !ok || d.sub().Glyph() != "人口" {
			t.Fatalf(":item jinkou should open 人口, got %T", h.app.top())
		}
		h.key("q")
		if _, ok := h.app.top().(*dashboardScreen); !ok {
			t.Fatalf("q should go back, got %T", h.app.top())
		}

		before := h.app.env.Settings.BackToBack
		h.key(":")
		typeLine(h, "set back_to_back")
		h.key("enter")
		if h.app.env.Settings.BackToBack == before {
			t.Fatal(":set should toggle a boolean option")
		}
		h.key(":")
		typeLine(h, "set active_queue_size=7")
		h.key("enter")
		if h.app.env.Settings.ActiveQueueSize != 7 {
			t.Fatalf("active_queue_size = %d", h.app.env.Settings.ActiveQueueSize)
		}
		h.key(":")
		typeLine(h, "lev 2")
		h.key("enter")
		if l, ok := h.app.top().(*levelsScreen); !ok || l.level != 2 {
			t.Fatalf(":lev 2 should open level 2, got %T", h.app.top())
		}
		h.key(":")
		typeLine(h, "nonsense")
		h.key("enter")
		if !strings.Contains(h.app.messageLine(), "Not a command") {
			t.Fatalf("message line = %q", h.app.messageLine())
		}
	})

	t.Run("q quits from the dashboard", func(t *testing.T) {
		h, done := newHarness(t, 100, 30)
		defer done()
		_, cmd := h.app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
		if cmd == nil {
			t.Fatal("expected a quit command")
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatal("q on the dashboard should quit")
		}
	})

	t.Run("Q in a lesson goes to the quiz", func(t *testing.T) {
		h, done := newHarness(t, 100, 30)
		defer done()
		h.key("l")
		l, ok := h.app.top().(*lessonScreen)
		if !ok {
			t.Fatalf("top = %T", h.app.top())
		}
		h.key("Q")
		if !l.ready {
			t.Fatal("Q should skip to the quiz, as the hint bar says")
		}
	})

	t.Run("p on an item plays audio", func(t *testing.T) {
		h, done := newHarness(t, 100, 30)
		defer done()
		h.send(openSubjectMsg{id: 104})
		h.key("p")
		if _, ok := h.app.top().(*detailScreen); !ok {
			t.Fatalf("p should stay on the item page, got %T", h.app.top())
		}
	})

	t.Run("completion after a space", func(t *testing.T) {
		h, done := newHarness(t, 100, 30)
		defer done()
		h.key(":", " ", "tab")
	})
}
