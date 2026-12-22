package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type summaryScreen struct {
	env      *Env
	w, h     int
	mode     quizMode
	outcomes []*outcome
	elapsed  time.Duration
	next     func() Screen
	cursor   int
}

func newSummary(env *Env, mode quizMode, outs []*outcome, elapsed time.Duration, next func() Screen) *summaryScreen {
	var wrong, right []*outcome
	for _, o := range outs {
		if o.item.Wrong() {
			wrong = append(wrong, o)
		} else {
			right = append(right, o)
		}
	}
	ordered := append(wrong, right...)
	return &summaryScreen{env: env, mode: mode, outcomes: ordered, elapsed: elapsed, next: next}
}

func (s *summaryScreen) Init() tea.Cmd    { return changed }
func (s *summaryScreen) SetSize(w, h int) { s.w, s.h = w, h }
func (s *summaryScreen) Title() string    { return "Summary" }
func (s *summaryScreen) Capturing() bool  { return false }
func (s *summaryScreen) FullScreen() bool { return true }

func (s *summaryScreen) Keys() []key.Binding {
	ks := []key.Binding{key.NewBinding(key.WithKeys("enter", "esc"), key.WithHelp("enter", "done"))}
	if s.next != nil && len(s.env.Store.AvailableLessons()) > 0 {
		ks = append(ks, key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "next batch")))
	}
	if s.mode == modeReview && len(s.env.Store.AvailableReviews(time.Now())) > 0 {
		ks = append(ks, key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "keep reviewing")))
	}
	return append(ks,
		key.NewBinding(key.WithKeys("left", "right"), key.WithHelp("←/→", "select item")),
		key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "open item")))
}

func (s *summaryScreen) Update(msg tea.Msg) (Screen, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok {
		switch k.String() {
		case "enter", "esc", "q":
			return s, tea.Batch(pop, changed)
		case "n":
			if s.next != nil {
				if ns := s.next(); ns != nil {
					return s, func() tea.Msg { return replaceMsg{screen: ns} }
				}
			}
			if s.mode == modeReview {
				if ns := newReviewSession(s.env); ns != nil {
					return s, func() tea.Msg { return replaceMsg{screen: ns} }
				}
			}
		case "right", "l", "tab", "j", "down":
			s.cursor = max(0, min(s.cursor+1, len(s.outcomes)-1))
		case "left", "h", "shift+tab", "k", "up":
			s.cursor = max(s.cursor-1, 0)
		case "o":
			if s.cursor < len(s.outcomes) {
				return s, openSubject(s.outcomes[s.cursor].item.Subject.ID)
			}
		}
	}
	return s, nil
}

func (s *summaryScreen) View() string {
	if plain {
		return s.plainView()
	}
	w := min(110, s.w-6)
	var correct, wrong []*outcome
	queued := 0
	for _, o := range s.outcomes {
		if o.item.Wrong() {
			wrong = append(wrong, o)
		} else {
			correct = append(correct, o)
		}
		if o.queued {
			queued++
		}
	}
	total := len(s.outcomes)
	acc := 0.0
	if total > 0 {
		acc = float64(len(correct)) / float64(total)
	}

	title := map[quizMode]string{modeReview: "Review session complete", modeLessonQuiz: "Lessons complete", modePractice: "Practice complete"}[s.mode]
	head := sTitle.Render(title) + "\n" + sMuted.Render(fmt.Sprintf("%s in %s", plural(total, "item"), humanDuration(s.elapsed)))

	stat := func(label, value string, color lipgloss.TerminalColor) string {
		return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cBorder).Padding(0, 2).Width(w/4 - 2).
			Render(sLabel.Render(strings.ToUpper(label)) + "\n" + lipgloss.NewStyle().Foreground(color).Bold(true).Render(value))
	}
	var tiles []string
	switch s.mode {
	case modeLessonQuiz:
		tiles = []string{
			stat("Learned", fmt.Sprint(total), cKanji),
			stat("First try", pct(acc), cSuccess),
			stat("Next review", "in ~4h", cRadical),
			stat("Lessons left", fmt.Sprint(len(s.env.Store.AvailableLessons())), cText),
		}
	default:
		up, down := 0, 0
		for _, o := range s.outcomes {
			if o.toStage > o.fromStage {
				up++
			} else if o.toStage < o.fromStage {
				down++
			}
		}
		tiles = []string{
			stat("Accuracy", pct(acc), cSuccess),
			stat("Correct", fmt.Sprint(len(correct)), cText),
			stat("Incorrect", fmt.Sprint(len(wrong)), cDanger),
		}
		if s.mode == modeReview {
			tiles = append(tiles, stat("SRS ▲ / ▼", fmt.Sprintf("%d / %d", up, down), cAccent))
		} else {
			tiles = append(tiles, stat("SRS", "unchanged", cMuted))
		}
	}
	row := lipgloss.JoinHorizontal(lipgloss.Top, tiles...)

	idx := 0
	section := func(title string, outs []*outcome, color lipgloss.TerminalColor) string {
		if len(outs) == 0 {
			return ""
		}
		var chips []string
		for _, o := range outs {
			sel := false
			for i, oo := range s.outcomes {
				if oo == o && i == s.cursor {
					sel = true
				}
			}
			c := chip(o.item.Subject, sel)
			if s.mode == modeReview && o.toStage != o.fromStage {
				arrow := sSuccess.Render("▲")
				if o.toStage < o.fromStage {
					arrow = sDanger.Render("▼")
				}
				c += arrow
			}
			chips = append(chips, c)
			idx++
		}
		h := lipgloss.NewStyle().Foreground(color).Bold(true).Render(fmt.Sprintf("%s  %d", strings.ToUpper(title), len(outs)))
		return h + "\n" + joinWrapped(chips, w, "  ")
	}
	parts := []string{head, "", row, ""}
	if sec := section("Answered incorrectly", wrong, cDanger); sec != "" {
		parts = append(parts, sec, "")
	}
	if sec := section("Answered correctly", correct, cSuccess); sec != "" {
		parts = append(parts, sec, "")
	}
	if s.cursor < len(s.outcomes) {
		o := s.outcomes[s.cursor]
		sub := o.item.Subject
		detail := chip(sub, false) + "  " + sBold.Render(sub.PrimaryMeaning())
		if r := sub.PrimaryReading(); r != "" {
			detail += "  " + sText.Render(r)
		}
		if s.mode == modeReview {
			detail += "   " + srsChange(o.fromStage, o.toStage)
		}
		if o.item.Wrong() {
			detail += sMuted.Render(fmt.Sprintf("   meaning ✕%d · reading ✕%d", o.item.MeaningWrong, o.item.ReadingWrong))
		}
		parts = append(parts, sectionTitle("Selected", w), detail, "")
	}
	if queued > 0 {
		parts = append(parts, sWarn.Render(fmt.Sprintf("● %s saved offline — they'll be delivered on the next sync.", plural(queued, "answer"))))
	}
	content := lipgloss.NewStyle().Width(w).Render(strings.Join(parts, "\n"))
	return lipgloss.Place(s.w, s.h, lipgloss.Center, lipgloss.Center, content)
}
