package ui

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/session"
	"github.com/twinklingwitch/sumi/internal/store"
)

type practiceKind int

const (
	practiceMistakes practiceKind = iota
	practiceRecent
	practiceLeeches
)

func practiceSubjects(env *Env, kind practiceKind) []*store.Subject {
	st := env.Store
	switch kind {
	case practiceMistakes:
		return st.RecentMistakes(time.Now().Add(-72*time.Hour), 50)
	case practiceRecent:
		var out []*store.Subject
		cut := time.Now().Add(-72 * time.Hour)
		for _, s := range st.StudiedSubjects(1, 4) {
			if a := st.Assignment(s.ID); a != nil && a.StartedAt != nil && a.StartedAt.After(cut) {
				out = append(out, s)
			}
		}
		return out
	default:
		var out []*store.Subject
		for _, l := range st.Leeches(30) {
			out = append(out, l.Subject)
		}
		return out
	}
}

// startPractice opens a self-study session that never touches the SRS.
func startPractice(env *Env, kind practiceKind) tea.Cmd {
	subs := practiceSubjects(env, kind)
	if len(subs) == 0 {
		return toast("Nothing to practice in that category yet", toastInfo)
	}
	items := make([]*session.Item, len(subs))
	for i, s := range subs {
		stage := 0
		if a := env.Store.Assignment(s.ID); a != nil {
			stage = a.SRSStage
		}
		items[i] = session.NewItem(s, 0, stage)
	}
	rand.Shuffle(len(items), func(i, j int) { items[i], items[j] = items[j], items[i] })
	return push(newQuiz(env, modePractice, items, "Practice"))
}

type queueKind int

const (
	queueLessons queueKind = iota
	queueReviews
)

type queueAction struct {
	label, detail string
	count         int
	run           func() tea.Cmd
}

type queueScreen struct {
	env    *Env
	kind   queueKind
	w, h   int
	cursor int
}

func newQueue(env *Env, kind queueKind) *queueScreen { return &queueScreen{env: env, kind: kind} }

func (q *queueScreen) Init() tea.Cmd    { return nil }
func (q *queueScreen) SetSize(w, h int) { q.w, q.h = w, h }
func (q *queueScreen) Capturing() bool  { return false }
func (q *queueScreen) FullScreen() bool { return false }
func (q *queueScreen) Title() string {
	if q.kind == queueLessons {
		return "Lessons"
	}
	return "Reviews"
}
func (q *queueScreen) Keys() []key.Binding {
	return []key.Binding{
		key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑/↓", "select")),
		key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "start")),
	}
}

func (q *queueScreen) actions() []queueAction {
	env := q.env
	if q.kind == queueLessons {
		n := len(env.Store.AvailableLessons())
		return []queueAction{
			{fmt.Sprintf("Start lessons · batch of %d", min(env.Settings.LessonBatchSize, n)), "Learn new items, then take a short quiz", n, func() tea.Cmd {
				if s := newLessonSession(env); s != nil {
					return push(s)
				}
				return noneDue(env, "lessons")
			}},
			{"Practice recent lessons", "Self-study items learned in the last 3 days", len(practiceSubjects(env, practiceRecent)), func() tea.Cmd { return startPractice(env, practiceRecent) }},
		}
	}
	n := len(env.Store.AvailableReviews(time.Now()))
	return []queueAction{
		{"Start review session", "Answers update your SRS progress", n, func() tea.Cmd {
			if s := newReviewSession(env); s != nil {
				return push(s)
			}
			return noneDue(env, "reviews")
		}},
		{"Practice recent mistakes", "Items you missed in the last 72 hours", len(practiceSubjects(env, practiceMistakes)), func() tea.Cmd { return startPractice(env, practiceMistakes) }},
		{"Practice leeches", "Items with a history of wrong answers", len(practiceSubjects(env, practiceLeeches)), func() tea.Cmd { return startPractice(env, practiceLeeches) }},
		{"Practice recent lessons", "Items learned in the last 3 days", len(practiceSubjects(env, practiceRecent)), func() tea.Cmd { return startPractice(env, practiceRecent) }},
	}
}

func (q *queueScreen) Update(msg tea.Msg) (Screen, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok {
		acts := q.actions()
		switch k.String() {
		case "up", "k":
			q.cursor = max(0, q.cursor-1)
		case "down", "j":
			q.cursor = min(len(acts)-1, q.cursor+1)
		case "enter":
			return q, acts[q.cursor].run()
		}
	}
	return q, nil
}

func (q *queueScreen) View() string {
	env := q.env
	w := q.w - 4
	now := time.Now()
	var subs []*store.Subject
	var stages []int
	if q.kind == queueLessons {
		for _, a := range env.Store.AvailableLessons() {
			if s := env.Store.Subject(a.SubjectID); s != nil {
				subs = append(subs, s)
				stages = append(stages, 0)
			}
		}
	} else {
		for _, a := range env.Store.AvailableReviews(now) {
			if s := env.Store.Subject(a.SubjectID); s != nil {
				subs = append(subs, s)
				stages = append(stages, a.SRSStage)
			}
		}
	}
	color := cKanji
	noun := "lesson"
	if q.kind == queueReviews {
		color, noun = cRadical, "review"
	}
	headline := bigNumber(len(subs), color)
	sub := sTitle.Render(plural(len(subs), noun) + " available")
	if env.Store.OnVacation() {
		sub += "\n" + sWarn.Render("Vacation mode is on.")
	} else if len(subs) == 0 {
		if nr := env.Store.NextReviewAt(now); q.kind == queueReviews && nr != nil {
			sub += "\n" + sMuted.Render("Next reviews "+relTime(*nr, now)+" · "+nr.Local().Format("Mon 15:04"))
		} else {
			sub += "\n" + sMuted.Render("You're all caught up.")
		}
	} else if q.kind == queueReviews {
		sub += "\n" + sMuted.Render(fmt.Sprintf("Order: %s · active queue %d · back-to-back %s",
			strings.ReplaceAll(env.Settings.ReviewOrder, "_", " "), env.Settings.ActiveQueueSize, onOff(env.Settings.BackToBack)))
	} else {
		sub += "\n" + sMuted.Render(fmt.Sprintf("Batch size %d · order %s", env.Settings.LessonBatchSize, strings.ReplaceAll(env.Settings.LessonOrder, "_", " ")))
	}
	head := lipgloss.JoinHorizontal(lipgloss.Center, headline, "    ", sub)

	// Breakdown.
	counts := map[string]int{}
	var groups [10]int
	for i, s := range subs {
		obj := s.Object
		if obj == api.ObjectKanaVocabulary {
			obj = api.ObjectVocabulary
		}
		counts[obj]++
		groups[stages[i]]++
	}
	bw := min(w/2-4, 50)
	breakdown := sectionTitle("By type", bw) + "\n"
	for _, t := range []string{api.ObjectRadical, api.ObjectKanji, api.ObjectVocabulary} {
		frac := 0.0
		if len(subs) > 0 {
			frac = float64(counts[t]) / float64(len(subs))
		}
		breakdown += sText.Render(padRight(typeName(t), 12)) + progressBar(bw-18, frac, typeColor(t)) + " " + sMuted.Render(padLeft(fmt.Sprint(counts[t]), 5)) + "\n"
	}
	var right string
	if q.kind == queueReviews {
		right = sectionTitle("By stage", bw) + "\n"
		for _, g := range []struct {
			name   string
			lo, hi int
		}{{"Apprentice", 1, 4}, {"Guru", 5, 6}, {"Master", 7, 7}, {"Enlightened", 8, 8}} {
			c := 0
			for i := g.lo; i <= g.hi; i++ {
				c += groups[i]
			}
			frac := 0.0
			if len(subs) > 0 {
				frac = float64(c) / float64(len(subs))
			}
			right += sText.Render(padRight(g.name, 12)) + progressBar(bw-18, frac, stageColor(g.lo)) + " " + sMuted.Render(padLeft(fmt.Sprint(c), 5)) + "\n"
		}
	} else {
		right = sectionTitle("Next batch", bw) + "\n"
		for i, s := range subs {
			if i >= env.Settings.LessonBatchSize {
				break
			}
			right += subjectLine(s, bw) + "\n"
		}
	}
	mid := lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().Width(w/2).Render(breakdown), lipgloss.NewStyle().Width(w/2).Render(right))
	if w < 90 {
		mid = breakdown + "\n" + right
	}

	// Actions.
	acts := q.actions()
	q.cursor = min(q.cursor, len(acts)-1)
	var rows []string
	lw := max(24, w/2-6)
	dw := max(10, w-lw-10)
	for i, a := range acts {
		cnt := padLeft(fmt.Sprint(a.count), 6)
		if i == q.cursor {
			line := padRight(" ▸ "+a.label, lw) + padRight(a.detail, dw) + cnt + " "
			rows = append(rows, lipgloss.NewStyle().Background(cSurface).Foreground(cText).Bold(true).Render(line))
		} else {
			rows = append(rows, sText.Render(padRight("   "+a.label, lw))+sMuted.Render(padRight(a.detail, dw))+sMuted.Render(cnt))
		}
	}

	// Upcoming items preview.
	var chips []string
	for i, s := range subs {
		if i >= 60 {
			chips = append(chips, sMuted.Render(fmt.Sprintf("+%d more", len(subs)-60)))
			break
		}
		chips = append(chips, chip(s, false))
	}
	preview := ""
	if len(chips) > 0 {
		preview = sectionTitle("In the queue", w) + "\n" + joinWrapped(chips, w, " ")
	}

	parts := []string{head, "", sectionTitle("Start", w), strings.Join(rows, "\n"), "", mid}
	if preview != "" {
		parts = append(parts, preview)
	}
	return lipgloss.NewStyle().Padding(1, 2).Render(strings.Join(parts, "\n"))
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// noneDue explains why there is no session to start.
func noneDue(env *Env, what string) tea.Cmd {
	if env.Store.OnVacation() {
		return toast("Vacation mode is on. Turn it off on wanikani.com, then sync.", toastInfo)
	}
	return toast("No "+what+" available right now", toastInfo)
}
