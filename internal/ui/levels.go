package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/store"
)

type levelsScreen struct {
	env    *Env
	w, h   int
	level  int
	cursor int
	scroll int
	items  []store.LevelItem
}

type tilePos struct{ row, x, w int }

func newLevels(env *Env) *levelsScreen {
	lvl := 1
	if u := env.Store.User(); u != nil {
		lvl = u.Level
	}
	s := &levelsScreen{env: env, level: lvl}
	s.load()
	return s
}

func (l *levelsScreen) load() {
	l.items = l.env.Store.LevelItems(l.level)
	l.cursor = min(l.cursor, max(0, len(l.items)-1))
}

func (l *levelsScreen) maxLevel() int {
	m := 60
	if u := l.env.Store.User(); u != nil && u.Subscription.MaxLevelGranted > 0 {
		m = u.Subscription.MaxLevelGranted
	}
	return m
}

func (l *levelsScreen) Init() tea.Cmd    { return nil }
func (l *levelsScreen) SetSize(w, h int) { l.w, l.h = w, h }
func (l *levelsScreen) Title() string    { return fmt.Sprintf("Level %d", l.level) }
func (l *levelsScreen) Capturing() bool  { return false }
func (l *levelsScreen) FullScreen() bool { return false }
func (l *levelsScreen) Keys() []key.Binding {
	return []key.Binding{
		key.NewBinding(key.WithKeys("[", "]"), key.WithHelp("[ ]", "change level")),
		key.NewBinding(key.WithKeys("up", "down", "left", "right"), key.WithHelp("←↑↓→", "move")),
		key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "details")),
		key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "current level")),
	}
}

func tileText(s *store.Subject) string { return " " + glyph(s) + " " }

// layout positions tiles for the given width, grouped by type sections.
// Each section adds two header rows and a trailing blank row.
func (l *levelsScreen) layout(width int) []tilePos {
	pos := make([]tilePos, len(l.items))
	row, x := 0, 0
	lastType := ""
	for i, it := range l.items {
		t := it.Subject.Object
		if t == api.ObjectKanaVocabulary {
			t = api.ObjectVocabulary
		}
		if t != lastType {
			if lastType != "" {
				row += 2
			}
			row += 2
			x = 0
			lastType = t
		}
		tw := lipgloss.Width(tileText(it.Subject))
		if x > 0 && x+tw > width {
			row++
			x = 0
		}
		pos[i] = tilePos{row: row, x: x, w: tw}
		x += tw + 1
	}
	return pos
}

func (l *levelsScreen) Update(msg tea.Msg) (Screen, tea.Cmd) {
	switch msg := msg.(type) {
	case dataChangedMsg:
		l.load()
	case tea.KeyMsg:
		pos := l.layout(l.w - 4)
		switch msg.String() {
		case "]", "pgdown":
			if l.level < l.maxLevel() {
				l.level++
				l.cursor, l.scroll = 0, 0
				l.load()
			}
		case "[", "pgup":
			if l.level > 1 {
				l.level--
				l.cursor, l.scroll = 0, 0
				l.load()
			}
		case "c":
			if u := l.env.Store.User(); u != nil {
				l.level, l.cursor, l.scroll = u.Level, 0, 0
				l.load()
			}
		case "right":
			l.cursor = max(0, min(len(l.items)-1, l.cursor+1))
		case "left":
			l.cursor = max(0, l.cursor-1)
		case "down", "j", "up", "k":
			if len(pos) == 0 {
				break
			}
			cur := pos[l.cursor]
			dir := 1
			if msg.String() == "up" || msg.String() == "k" {
				dir = -1
			}
			best, bestRow, bestDx := -1, -1, math.MaxInt
			for i, p := range pos {
				if (dir > 0 && p.row <= cur.row) || (dir < 0 && p.row >= cur.row) {
					continue
				}
				if bestRow != -1 && p.row != bestRow {
					if (dir > 0 && p.row > bestRow) || (dir < 0 && p.row < bestRow) {
						continue
					}
				}
				dx := abs((p.x + p.w/2) - (cur.x + cur.w/2))
				if p.row != bestRow {
					best, bestRow, bestDx = i, p.row, dx
				} else if dx < bestDx {
					best, bestDx = i, dx
				}
			}
			if best >= 0 {
				l.cursor = best
			}
		case "enter":
			if l.cursor >= 0 && l.cursor < len(l.items) {
				return l, openSubject(l.items[l.cursor].Subject.ID)
			}
		}
	}
	return l, nil
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func (l *levelsScreen) View() string {
	if plain {
		return l.plainView()
	}
	w := l.w - 4
	ls := computeLevelStatus(l.env.Store, l.level)
	user := l.env.Store.User()

	nav := sMuted.Render("‹ [") + "  " + sTitle.Render(fmt.Sprintf("Level %d", l.level)) + "  " + sMuted.Render("] ›")
	status := ""
	switch {
	case user != nil && l.level < user.Level:
		status = sSuccess.Render("✓ Completed")
	case user != nil && l.level == user.Level:
		status = sAccent.Render("● Current level")
	case user != nil && l.level > user.Level:
		status = sMuted.Render("Locked")
	}
	head := nav + "    " + status
	summary := sMuted.Render(fmt.Sprintf("Radicals %d/%d  ·  Kanji %d/%d (need %d)  ·  Vocabulary %d/%d passed",
		ls.radPassed, ls.radTotal, ls.kanjiPassed, ls.kanjiTotal, ls.kanjiNeeded, ls.vocabPassed, ls.vocabTotal))

	// Legend.
	var legend []string
	for _, st := range []int{-1, 0, 1, 5, 7, 8, 9} {
		legend = append(legend, lipgloss.NewStyle().Foreground(stageColor(st)).Render("■")+" "+sMuted.Render(stageGroup(st)))
	}

	if len(l.items) == 0 {
		return lipgloss.NewStyle().Padding(1, 2).Render(head + "\n\n" + sMuted.Render("No subjects cached for this level."))
	}

	pos := l.layout(w)
	maxRow := pos[len(pos)-1].row
	grid := make([]strings.Builder, maxRow+1)
	widths := make([]int, maxRow+1)
	lastType := ""
	counts := map[string][2]int{}
	for _, it := range l.items {
		t := it.Subject.Object
		if t == api.ObjectKanaVocabulary {
			t = api.ObjectVocabulary
		}
		c := counts[t]
		c[1]++
		if it.Assignment != nil && it.Assignment.SRSStage >= 5 {
			c[0]++
		}
		counts[t] = c
	}
	for i, it := range l.items {
		p := pos[i]
		t := it.Subject.Object
		if t == api.ObjectKanaVocabulary {
			t = api.ObjectVocabulary
		}
		if t != lastType {
			hr := p.row - 2
			c := counts[t]
			title := lipgloss.NewStyle().Foreground(typeColor(t)).Bold(true).Render(strings.ToUpper(typePlural(t))) +
				sMuted.Render(fmt.Sprintf("  %d/%d passed", c[0], c[1]))
			grid[hr].WriteString(title)
			lastType = t
		}
		stage := -1
		if it.Assignment != nil && it.Assignment.UnlockedAt != nil {
			stage = it.Assignment.SRSStage
		}
		st := lipgloss.NewStyle().Background(stageColor(stage)).Foreground(cOnColor)
		if stage < 0 {
			st = st.Foreground(cMuted)
		}
		if i == l.cursor {
			st = st.Background(cAccentBg).Foreground(cOnColor).Bold(true).Underline(true)
		}
		if gap := p.x - widths[p.row]; gap > 0 {
			grid[p.row].WriteString(strings.Repeat(" ", gap))
			widths[p.row] += gap
		}
		grid[p.row].WriteString(st.Render(tileText(it.Subject)))
		widths[p.row] += p.w
	}
	lines := make([]string, len(grid))
	for i := range grid {
		lines[i] = grid[i].String()
	}

	// Selected item footer.
	sel := ""
	if l.cursor < len(l.items) {
		it := l.items[l.cursor]
		stage := -1
		if it.Assignment != nil && it.Assignment.UnlockedAt != nil {
			stage = it.Assignment.SRSStage
		}
		sel = chip(it.Subject, false) + "  " + sBold.Render(it.Subject.PrimaryMeaning()) + "  " + sText.Render(it.Subject.PrimaryReading()) +
			"   " + lipgloss.NewStyle().Foreground(stageColor(stage)).Render(stageName(stage))
	}

	avail := max(3, l.h-9)
	curRow := pos[l.cursor].row
	if curRow < l.scroll {
		l.scroll = max(0, curRow-2)
	}
	if curRow >= l.scroll+avail {
		l.scroll = curRow - avail + 1
	}
	l.scroll = min(l.scroll, max(0, len(lines)-avail))
	view := lines[l.scroll:min(len(lines), l.scroll+avail)]

	out := []string{head, summary, strings.Join(legend, "   "), "", strings.Join(view, "\n")}
	body := lipgloss.NewStyle().Padding(1, 2, 0, 2).Height(l.h - 2).MaxHeight(l.h - 2).Render(strings.Join(out, "\n"))
	return body + "\n" + lipgloss.NewStyle().PaddingLeft(2).Render(hrule(w)+"\n"+sel)
}
