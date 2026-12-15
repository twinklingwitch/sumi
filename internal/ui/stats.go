package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/twinklingwitch/sumi/internal/api"
)

type statsScreen struct {
	env    *Env
	w, h   int
	scroll int
}

func newStats(env *Env) *statsScreen { return &statsScreen{env: env} }

func (s *statsScreen) Init() tea.Cmd    { return nil }
func (s *statsScreen) SetSize(w, h int) { s.w, s.h = w, h }
func (s *statsScreen) Title() string    { return "Statistics" }
func (s *statsScreen) Capturing() bool  { return false }
func (s *statsScreen) FullScreen() bool { return false }
func (s *statsScreen) Keys() []key.Binding {
	return []key.Binding{key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑/↓", "scroll"))}
}

func (s *statsScreen) Update(msg tea.Msg) (Screen, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok {
		if plain {
			s.scroll = pagerKey(k.String(), s.scroll, 1000, s.h)
			return s, nil
		}
		switch k.String() {
		case "down", "j":
			s.scroll++
		case "up", "k":
			s.scroll = max(0, s.scroll-1)
		case "pgdown", " ":
			s.scroll += s.h / 2
		case "pgup":
			s.scroll = max(0, s.scroll-s.h/2)
		case "home", "g":
			s.scroll = 0
		}
	}
	return s, nil
}

func (s *statsScreen) View() string {
	if plain {
		return s.plainView()
	}
	st := s.env.Store
	u := st.User()
	if u == nil {
		return sMuted.Render("No data yet.")
	}
	w := min(s.w-4, 120)
	now := time.Now()
	srs := st.SRSCounts()
	acc := st.AccuracyStats()

	// ── KPI tiles ──
	learned := 0
	for i := 1; i <= 9; i++ {
		learned += srs[i]
	}
	tile := func(label, value, sub string, color lipgloss.TerminalColor) string {
		return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cBorder).Padding(0, 2).Width(w/4 - 2).
			Render(sLabel.Render(strings.ToUpper(label)) + "\n" + lipgloss.NewStyle().Foreground(color).Bold(true).Render(value) + "\n" + sFaint.Render(sub))
	}
	days := int(now.Sub(u.StartedAt).Hours()/24) + 1
	tiles := lipgloss.JoinHorizontal(lipgloss.Top,
		tile("Level", fmt.Sprint(u.Level), fmt.Sprintf("day %d", days), cAccent),
		tile("Items learned", fmt.Sprint(learned), fmt.Sprintf("%d burned", srs[9]), cText),
		tile("Accuracy", pct(acc.Overall()), "lifetime, all answers", cSuccess),
		tile("Avg. level time", s.avgLevel(), "completed levels", cText),
	)

	// ── SRS by type ──
	byType := st.SRSCountsByType()
	groups := []struct {
		name   string
		lo, hi int
		color  ac
	}{{"Apprentice", 1, 4, cApprentice}, {"Guru", 5, 6, cGuru}, {"Master", 7, 7, cMaster}, {"Enlightened", 8, 8, cEnlight}, {"Burned", 9, 9, cBurned}}
	colW := 12
	tbl := []string{sLabel.Render(padRight("", 13) + padLeft("RADICALS", colW) + padLeft("KANJI", colW) + padLeft("VOCAB", colW) + padLeft("TOTAL", colW))}
	for _, g := range groups {
		row := lipgloss.NewStyle().Foreground(g.color).Render("■ ") + sText.Render(padRight(g.name, 11))
		total := 0
		for _, t := range []string{api.ObjectRadical, api.ObjectKanji, api.ObjectVocabulary} {
			c := 0
			for i := g.lo; i <= g.hi; i++ {
				c += byType[t][i]
			}
			total += c
			row += sText.Render(padLeft(fmt.Sprint(c), colW))
		}
		row += sBold.Render(padLeft(fmt.Sprint(total), colW))
		tbl = append(tbl, row)
	}
	vals := []int{srs[1] + srs[2] + srs[3] + srs[4], srs[5] + srs[6], srs[7], srs[8], srs[9]}
	cols := []ac{cApprentice, cGuru, cMaster, cEnlight, cBurned}
	srsSec := sectionTitle("SRS distribution", w) + "\n" + stackedBar(w, vals, cols) + "\n\n" + strings.Join(tbl, "\n")

	// ── Forecast ──
	daily := st.DailyForecast(now, 7)
	labels := make([]string, 7)
	for i := range labels {
		labels[i] = now.AddDate(0, 0, i).Format("Mon")
	}
	labels[0] = "Today"
	barW := max(3, min(10, (w/2-8)/7))
	fc := sectionTitle("Upcoming reviews · 7 days", w/2-2) + "\n" + barChart(daily, 6, barW, 1, cRadical, labels)

	// ── Accuracy ──
	accLine := func(label string, c, total int, color ac) string {
		f := 0.0
		if total > 0 {
			f = float64(c) / float64(total)
		}
		return sText.Render(padRight(label, 12)) + progressBar(max(6, w/2-30), f, color) + " " + sBold.Render(padLeft(pct(f), 5)) +
			sFaint.Render(fmt.Sprintf(" %d/%d", c, total))
	}
	mt := acc.MeaningCorrect + acc.MeaningIncorrect
	rt := acc.ReadingCorrect + acc.ReadingIncorrect
	accSec := []string{sectionTitle("Answer accuracy", w/2-2),
		accLine("Meaning", acc.MeaningCorrect, mt, cAccent),
		accLine("Reading", acc.ReadingCorrect, rt, cAccent), ""}
	for _, t := range []string{api.ObjectRadical, api.ObjectKanji, api.ObjectVocabulary} {
		v := acc.ByType[t]
		accSec = append(accSec, accLine(typeName(t), v[0], v[1], typeColor(t)))
	}
	pair := lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().Width(w/2).Render(fc), lipgloss.NewStyle().Width(w/2).Render(strings.Join(accSec, "\n")))
	if w < 90 {
		pair = fc + "\n\n" + strings.Join(accSec, "\n")
	}

	// ── Level history ──
	hist := []string{sectionTitle("Level history", w), sLabel.Render(padRight("LEVEL", 8) + padRight("STARTED", 16) + padRight("PASSED", 16) + padRight("DURATION", 12) + "PACE")}
	lps := st.LevelProgressions()
	var longest time.Duration
	for _, lp := range lps {
		if lp.StartedAt != nil {
			end := now
			if lp.PassedAt != nil {
				end = *lp.PassedAt
			}
			longest = max(longest, end.Sub(*lp.StartedAt))
		}
	}
	for _, lp := range lps {
		started, passed, dur := "—", "—", "—"
		var d time.Duration
		if lp.StartedAt != nil {
			started = lp.StartedAt.Local().Format("2 Jan 2006")
			end := now
			if lp.PassedAt != nil {
				end = *lp.PassedAt
				passed = lp.PassedAt.Local().Format("2 Jan 2006")
			} else if lp.AbandonedAt != nil {
				passed = "reset"
			} else {
				passed = sAccent.Render("in progress")
			}
			d = end.Sub(*lp.StartedAt)
			dur = humanDuration(d)
		}
		bar := ""
		if longest > 0 {
			bar = progressBar(max(4, w-8-16-16-12-4), float64(d)/float64(longest), cAccent)
		}
		hist = append(hist, sText.Render(padRight(fmt.Sprint(lp.Level), 8))+sMuted.Render(padRight(started, 16))+padRight(passed, 16)+sText.Render(padRight(dur, 12))+bar)
	}
	if len(lps) == 0 {
		hist = append(hist, sMuted.Render("No level history yet."))
	}

	// ── Leeches ──
	leech := []string{sectionTitle("Leeches · most-missed active items", w)}
	ls := st.Leeches(12)
	sort.SliceStable(ls, func(i, j int) bool { return ls[i].Score > ls[j].Score })
	for _, l := range ls {
		wrong := l.Stat.MeaningIncorrect + l.Stat.ReadingIncorrect
		leech = append(leech, padRight(subjectLine(l.Subject, w/2), w/2+2)+
			lipgloss.NewStyle().Foreground(stageColor(l.Stage)).Render(padRight(stageName(l.Stage), 16))+
			sDanger.Render(fmt.Sprintf("%d wrong", wrong))+sMuted.Render(fmt.Sprintf(" · %d%% correct", l.Stat.PercentageCorrect)))
	}
	if len(ls) == 0 {
		leech = append(leech, sMuted.Render("None — everything's sticking."))
	}

	content := strings.Join([]string{tiles, "", srsSec, "", pair, "", strings.Join(hist, "\n"), "", strings.Join(leech, "\n")}, "\n")
	lines := strings.Split(content, "\n")
	avail := s.h - 2
	maxScroll := max(0, len(lines)-avail)
	s.scroll = min(s.scroll, maxScroll)
	return lipgloss.NewStyle().Padding(1, 2, 0, 2).Render(strings.Join(lines[s.scroll:min(len(lines), s.scroll+avail)], "\n"))
}

func (s *statsScreen) avgLevel() string {
	var total time.Duration
	n := 0
	for _, lp := range s.env.Store.LevelProgressions() {
		if lp.StartedAt != nil && lp.PassedAt != nil {
			total += lp.PassedAt.Sub(*lp.StartedAt)
			n++
		}
	}
	if n == 0 {
		return "—"
	}
	return humanDuration(total / time.Duration(n))
}
