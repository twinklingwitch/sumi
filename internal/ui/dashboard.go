package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/store"
)

var bigDigits = map[rune][3]string{
	'0': {"█▀█", "█ █", "▀▀▀"},
	'1': {"▀█ ", " █ ", "▀▀▀"},
	'2': {"▀▀█", "█▀▀", "▀▀▀"},
	'3': {"▀▀█", " ▀█", "▀▀▀"},
	'4': {"█ █", "▀▀█", "  ▀"},
	'5': {"█▀▀", "▀▀█", "▀▀▀"},
	'6': {"█▀▀", "█▀█", "▀▀▀"},
	'7': {"▀▀█", "  █", "  ▀"},
	'8': {"█▀█", "█▀█", "▀▀▀"},
	'9': {"█▀█", "▀▀█", "▀▀▀"},
}

// bigNumber renders n in a three-row block font.
func bigNumber(n int, color lipgloss.TerminalColor) string {
	s := fmt.Sprint(n)
	var rows [3]strings.Builder
	for i, r := range s {
		g := bigDigits[r]
		for j := 0; j < 3; j++ {
			if i > 0 {
				rows[j].WriteString(" ")
			}
			rows[j].WriteString(g[j])
		}
	}
	st := lipgloss.NewStyle().Foreground(color)
	return st.Render(rows[0].String()) + "\n" + st.Render(rows[1].String()) + "\n" + st.Render(rows[2].String())
}

type dashboardScreen struct {
	env    *Env
	w, h   int
	scroll int
}

func newDashboard(env *Env) *dashboardScreen { return &dashboardScreen{env: env} }

var dashKeys = struct{ Reviews, Lessons, Practice, Open key.Binding }{
	Reviews:  key.NewBinding(key.WithKeys("R", "enter"), key.WithHelp("R", "start reviews")),
	Lessons:  key.NewBinding(key.WithKeys("L"), key.WithHelp("L", "start lessons")),
	Practice: key.NewBinding(key.WithKeys("P"), key.WithHelp("P", "practice mistakes")),
}

func (d *dashboardScreen) Init() tea.Cmd    { return nil }
func (d *dashboardScreen) SetSize(w, h int) { d.w, d.h = w, h }
func (d *dashboardScreen) Title() string    { return "Dashboard" }
func (d *dashboardScreen) Capturing() bool  { return false }
func (d *dashboardScreen) FullScreen() bool { return false }
func (d *dashboardScreen) Keys() []key.Binding {
	if plain {
		return []key.Binding{
			key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "reviews")),
			key.NewBinding(key.WithKeys("l"), key.WithHelp("l", "lessons")),
			key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "practice")),
			key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "search")),
			key.NewBinding(key.WithKeys("v"), key.WithHelp("v", "levels")),
			key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "stats")),
			key.NewBinding(key.WithKeys(","), key.WithHelp(",", "settings")),
		}
	}
	return []key.Binding{dashKeys.Reviews, dashKeys.Lessons, dashKeys.Practice}
}

func (d *dashboardScreen) Update(msg tea.Msg) (Screen, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok {
		if plain {
			if ks := k.String(); ks == "g" || ks == "G" || ks == "ctrl+d" || ks == "ctrl+u" {
				d.scroll = pagerKey(ks, d.scroll, 1000, d.h)
				return d, nil
			}
		}
		switch k.String() {
		case "down", "j":
			d.scroll++
			return d, nil
		case "up", "k":
			d.scroll = max(0, d.scroll-1)
			return d, nil
		}
		switch {
		case key.Matches(k, dashKeys.Reviews):
			if s := newReviewSession(d.env); s != nil {
				return d, push(s)
			}
			if k.String() == "enter" {
				if s := newLessonSession(d.env); s != nil {
					return d, push(s)
				}
			}
			return d, toast("No reviews available right now", toastInfo)
		case key.Matches(k, dashKeys.Lessons):
			if s := newLessonSession(d.env); s != nil {
				return d, push(s)
			}
			return d, toast("No lessons available right now", toastInfo)
		case key.Matches(k, dashKeys.Practice):
			return d, startPractice(d.env, practiceMistakes)
		}
	}
	return d, nil
}

func greeting(t time.Time) string {
	switch h := t.Hour(); {
	case h < 5:
		return "Burning the midnight oil"
	case h < 12:
		return "Good morning"
	case h < 18:
		return "Good afternoon"
	default:
		return "Good evening"
	}
}

func card(title, body string, w int, accent lipgloss.TerminalColor) string {
	head := lipgloss.NewStyle().Foreground(accent).Bold(true).Render(strings.ToUpper(title))
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cBorder).
		Padding(0, 2).Width(w - 2).Render(head + "\n" + body)
}

// levelStatus summarises progress toward the next level.
type levelStatus struct {
	level                   int
	radPassed, radTotal     int
	kanjiPassed, kanjiTotal int
	kanjiNeeded             int
	vocabPassed, vocabTotal int
}

func computeLevelStatus(st *store.Store, level int) levelStatus {
	ls := levelStatus{level: level}
	for _, it := range st.LevelItems(level) {
		passed := it.Assignment != nil && (it.Assignment.PassedAt != nil || it.Assignment.SRSStage >= api.StageGuru1)
		switch it.Subject.Object {
		case api.ObjectRadical:
			ls.radTotal++
			if passed {
				ls.radPassed++
			}
		case api.ObjectKanji:
			ls.kanjiTotal++
			if passed {
				ls.kanjiPassed++
			}
		default:
			ls.vocabTotal++
			if passed {
				ls.vocabPassed++
			}
		}
	}
	ls.kanjiNeeded = int(math.Ceil(float64(ls.kanjiTotal) * 0.9))
	return ls
}

func (d *dashboardScreen) View() string {
	if plain {
		return d.plainView()
	}
	st := d.env.Store
	now := time.Now()
	u := st.User()
	w := d.w - 4
	if u == nil {
		return lipgloss.Place(d.w, d.h, lipgloss.Center, lipgloss.Center, sMuted.Render("No data yet — press ctrl+r to sync."))
	}
	lessons := st.AvailableLessons()
	reviews := st.AvailableReviews(now)
	next := st.NextReviewAt(now)

	head := sTitle.Render(greeting(now)+", "+u.Username) + "\n" +
		sMuted.Render(now.Format("Monday, 2 January")+" · day "+fmt.Sprint(int(now.Sub(u.StartedAt).Hours()/24)+1)+" of your journey")

	// ── Top cards ──
	cols := 3
	if w < 90 {
		cols = 2
	}
	cw := w / cols
	lessonBody := bigNumber(len(lessons), cKanji) + "\n"
	if len(lessons) > 0 {
		lessonBody += sMuted.Render("ready to learn  ") + kbd("L", "start")
	} else {
		lessonBody += sMuted.Render("all caught up")
	}
	reviewBody := bigNumber(len(reviews), cRadical) + "\n"
	switch {
	case len(reviews) > 0:
		reviewBody += sMuted.Render("due now  ") + kbd("R", "start")
	case next != nil:
		reviewBody += sMuted.Render("next " + relTime(*next, now))
	default:
		reviewBody += sMuted.Render("nothing scheduled")
	}
	ls := computeLevelStatus(st, u.Level)
	levelBody := bigNumber(u.Level, cAccent) + "\n"
	levelBody += sMuted.Render(fmt.Sprintf("kanji %d/%d to level up", ls.kanjiPassed, ls.kanjiNeeded))
	cards := []string{card("Lessons", lessonBody, cw, cKanji), card("Reviews", reviewBody, cw, cRadical)}
	if cols == 3 {
		cards = append(cards, card("Level", levelBody, cw, cAccent))
	}
	top := lipgloss.JoinHorizontal(lipgloss.Top, cards...)

	// ── Forecast & SRS ──
	leftW := w * 3 / 5
	if w < 90 {
		leftW = w
	}
	forecast := st.Forecast(now, 24)
	barW := max(1, (leftW-2)/24-1)
	labels := make([]string, 24)
	for i := range labels {
		labels[i] = store.HourStart(now).Add(time.Duration(i) * time.Hour).Format("15h")
	}
	labels[0] = "now"
	total24 := 0
	for _, v := range forecast {
		total24 += v
	}
	fc := sectionTitle(fmt.Sprintf("Forecast · next 24h · %d reviews", total24), leftW) + "\n" +
		barChart(forecast, 5, barW, 1, cRadical, labels)

	srs := st.SRSCounts()
	groups := []struct {
		name  string
		count int
		color ac
	}{
		{"Apprentice", srs[1] + srs[2] + srs[3] + srs[4], cApprentice},
		{"Guru", srs[5] + srs[6], cGuru},
		{"Master", srs[7], cMaster},
		{"Enlightened", srs[8], cEnlight},
		{"Burned", srs[9], cBurned},
	}
	rightW := w - leftW - 3
	var srsLines []string
	vals := make([]int, len(groups))
	colors := make([]ac, len(groups))
	for i, g := range groups {
		vals[i], colors[i] = g.count, g.color
		dot := lipgloss.NewStyle().Foreground(g.color).Render("■")
		srsLines = append(srsLines, dot+" "+sText.Render(padRight(g.name, 13))+padLeft(sBold.Render(fmt.Sprint(g.count)), 6))
	}
	srsBlock := sectionTitle("SRS stages", rightW) + "\n" + stackedBar(rightW, vals, colors) + "\n\n" + strings.Join(srsLines, "\n")

	var mid string
	if w < 90 {
		mid = fc + "\n\n" + lipgloss.NewStyle().Width(w).Render(sectionTitle("SRS stages", w)+"\n"+stackedBar(w, vals, colors)+"\n"+strings.Join(srsLines, "\n"))
	} else {
		mid = lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().Width(leftW).Render(fc), "   ", lipgloss.NewStyle().Width(rightW).Render(srsBlock))
	}

	// ── Level progress & critical items ──
	halfW := (w - 3) / 2
	lvl := sectionTitle(fmt.Sprintf("Level %d progress", u.Level), halfW) + "\n"
	row := func(name string, done, total int, color ac) string {
		label := sText.Render(padRight(name, 12))
		count := sMuted.Render(padLeft(fmt.Sprintf("%d/%d", done, total), 7))
		bw := max(4, halfW-12-8)
		frac := 0.0
		if total > 0 {
			frac = float64(done) / float64(total)
		}
		return label + progressBar(bw, frac, color) + " " + count
	}
	lvl += row("Radicals", ls.radPassed, ls.radTotal, cRadical) + "\n"
	lvl += row("Kanji", ls.kanjiPassed, ls.kanjiTotal, cKanji) + "\n"
	lvl += row("Vocabulary", ls.vocabPassed, ls.vocabTotal, cVocab) + "\n"
	remaining := max(0, ls.kanjiNeeded-ls.kanjiPassed)
	if remaining == 0 && ls.kanjiTotal > 0 {
		lvl += sSuccess.Render("✓ Level-up requirement met")
	} else if u.Level >= 60 {
		lvl += sMuted.Render(fmt.Sprintf("Guru %s more to finish the last level", plural(remaining, "kanji")))
	} else {
		lvl += sMuted.Render(fmt.Sprintf("Guru %s more to reach level %d", plural(remaining, "kanji"), u.Level+1))
	}

	leeches := st.Leeches(6)
	crit := sectionTitle("Critical items", halfW) + "\n"
	if len(leeches) == 0 {
		crit += sMuted.Render("No struggling items. Nice work.")
	}
	for _, l := range leeches {
		acc := l.Stat.PercentageCorrect
		line := subjectLine(l.Subject, halfW-6)
		crit += padRight(line, halfW-5) + sDanger.Render(padLeft(fmt.Sprintf("%d%%", acc), 5)) + "\n"
	}
	var bottom string
	if w < 90 {
		bottom = lvl + "\n\n" + crit
	} else {
		bottom = lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().Width(halfW).Render(lvl), "   ", lipgloss.NewStyle().Width(halfW).Render(crit))
	}

	content := strings.Join([]string{head, "", top, "", mid, "", bottom}, "\n")

	// ── Week ahead & recent mistakes (when there's room) ──
	daily := st.DailyForecast(now, 7)
	maxD := 1
	for _, v := range daily {
		maxD = max(maxD, v)
	}
	week := sectionTitle("Week ahead", halfW) + "\n"
	for i, v := range daily {
		day := now.AddDate(0, 0, i).Format("Mon 2")
		if i == 0 {
			day = "Today"
		}
		bw := max(4, halfW-18)
		week += sText.Render(padRight(day, 8)) + progressBar(bw, float64(v)/float64(maxD), cRadical) + " " + sMuted.Render(padLeft(fmt.Sprint(v), 4)) + "\n"
	}
	mistakes := st.RecentMistakes(now.Add(-72*time.Hour), 24)
	recent := sectionTitle("Recent mistakes", halfW) + "\n"
	if len(mistakes) == 0 {
		recent += sMuted.Render("No mistakes in the last three days.")
	} else {
		var chips []string
		for _, m := range mistakes {
			chips = append(chips, chip(m, false))
		}
		recent += joinWrapped(chips, halfW, " ") + "\n\n" + kbd("P", "practice these") + sMuted.Render("  ·  no effect on your SRS")
	}
	var extra string
	if w < 90 {
		extra = week + "\n" + recent
	} else {
		extra = lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().Width(halfW).Render(week), "   ", lipgloss.NewStyle().Width(halfW).Render(recent))
	}
	if lipgloss.Height(content)+lipgloss.Height(extra)+3 <= d.h {
		content += "\n\n" + extra
	}
	if u.CurrentVacationStartedAt != nil {
		content = sWarn.Render("Vacation mode is on — reviews are paused on WaniKani.") + "\n\n" + content
	}
	lines := strings.Split(lipgloss.NewStyle().Padding(1, 2, 0, 2).Render(content), "\n")
	maxScroll := max(0, len(lines)-d.h)
	d.scroll = min(d.scroll, maxScroll)
	out := strings.Join(lines[d.scroll:min(len(lines), d.scroll+d.h)], "\n")
	if maxScroll > 0 && d.scroll < maxScroll {
		out = overlay(out, sFaint.Render(" ↓ more "), max(0, d.w-10), d.h-1)
	}
	return out
}
