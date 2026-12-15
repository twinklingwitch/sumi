package ui

import (
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type command struct {
	name, hint string
	run        func() tea.Cmd
}

type palette struct {
	app      *App
	input    textinput.Model
	all      []command
	filtered []command
	cursor   int
	width    int
}

func newPalette(a *App, width int) *palette {
	ti := textinput.New()
	ti.Prompt = "› "
	ti.PromptStyle = sAccent
	ti.Placeholder = "Type a command…"
	ti.Focus()
	p := &palette{app: a, input: ti, width: width}
	env := a.env
	startReviews := func() tea.Cmd {
		if s := newReviewSession(env); s != nil {
			return push(s)
		}
		return toast("No reviews available right now", toastInfo)
	}
	startLessons := func() tea.Cmd {
		if s := newLessonSession(env); s != nil {
			return push(s)
		}
		return toast("No lessons available right now", toastInfo)
	}
	p.all = []command{
		{"Start reviews", "Begin a review session", startReviews},
		{"Start lessons", "Learn the next batch", startLessons},
		{"Practice recent mistakes", "Extra study · no SRS effect", func() tea.Cmd { return startPractice(env, practiceMistakes) }},
		{"Practice recent lessons", "Extra study · no SRS effect", func() tea.Cmd { return startPractice(env, practiceRecent) }},
		{"Practice leeches", "Extra study · no SRS effect", func() tea.Cmd { return startPractice(env, practiceLeeches) }},
		{"Go to dashboard", "d", func() tea.Cmd { return nav(PageDashboard) }},
		{"Go to lessons", "l", func() tea.Cmd { return nav(PageLessons) }},
		{"Go to reviews", "r", func() tea.Cmd { return nav(PageReviews) }},
		{"Go to levels", "v", func() tea.Cmd { return nav(PageLevels) }},
		{"Search subjects", "/", func() tea.Cmd { return nav(PageSearch) }},
		{"Statistics", "s", func() tea.Cmd { return nav(PageStats) }},
		{"Settings", ",", func() tea.Cmd { return nav(PageSettings) }},
		{"Sync now", "ctrl+r", func() tea.Cmd { return func() tea.Msg { return requestSyncMsg{} } }},
		{"Full resync", "Re-download everything", func() tea.Cmd { return func() tea.Msg { return requestSyncMsg{full: true} } }},
		{"Keyboard shortcuts", "?", func() tea.Cmd { a.help = true; return nil }},
		{"Sign out", "Remove token and local cache", func() tea.Cmd {
			return func() tea.Msg {
				return confirmMsg{title: "Sign out?", body: "Your API token and the local cache will be removed from this machine.", yes: func() tea.Msg { return logoutMsg{} }, danger: true}
			}
		}},
		{"Quit", "q", func() tea.Cmd { return func() tea.Msg { return quitMsg{} } }},
	}
	p.filter()
	return p
}

func fuzzyMatch(s, q string) bool {
	s, q = strings.ToLower(s), strings.ToLower(q)
	i := 0
	for _, r := range s {
		if i < len(q) && r == rune(q[i]) {
			i++
		}
	}
	return i == len(q)
}

// matchRank scores a command name against a query: prefix > word prefix >
// substring > fuzzy subsequence; -1 means no match.
func matchRank(name, q string) int {
	n, q := strings.ToLower(name), strings.ToLower(q)
	switch {
	case q == "":
		return 0
	case strings.HasPrefix(n, q):
		return 3
	case strings.Contains(" "+n, " "+q):
		return 2
	case strings.Contains(n, q):
		return 1
	case fuzzyMatch(n, q):
		return 0
	}
	return -1
}

func (p *palette) filter() {
	q := strings.TrimSpace(p.input.Value())
	p.filtered = p.filtered[:0]
	for _, c := range p.all {
		if matchRank(c.name, q) >= 0 {
			p.filtered = append(p.filtered, c)
		}
	}
	sort.SliceStable(p.filtered, func(i, j int) bool {
		return matchRank(p.filtered[i].name, q) > matchRank(p.filtered[j].name, q)
	})
	p.cursor = 0
}

// update handles a key; done reports that the palette should close.
func (p *palette) update(msg tea.KeyMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "esc", "ctrl+k":
		return nil, true
	case "up", "ctrl+p":
		if p.cursor > 0 {
			p.cursor--
		}
		return nil, false
	case "down", "ctrl+n":
		if p.cursor < len(p.filtered)-1 {
			p.cursor++
		}
		return nil, false
	case "enter":
		if len(p.filtered) == 0 {
			return nil, true
		}
		return p.filtered[p.cursor].run(), true
	}
	var cmd tea.Cmd
	p.input, cmd = p.input.Update(msg)
	p.filter()
	return cmd, false
}

func (p *palette) view() string {
	inner := p.width - 4
	p.input.Width = inner - 4
	lines := []string{p.input.View(), hrule(inner)}
	maxRows := 10
	start := max(0, p.cursor-maxRows+1)
	for i := start; i < len(p.filtered) && i < start+maxRows; i++ {
		c := p.filtered[i]
		name, hint := c.name, c.hint
		gap := inner - lipgloss.Width(name) - lipgloss.Width(hint) - 2
		row := " " + name + strings.Repeat(" ", max(1, gap)) + hint + " "
		if i == p.cursor {
			row = lipgloss.NewStyle().Background(cAccentBg).Foreground(cOnColor).Bold(true).Render(row)
		} else {
			row = sText.Render(" "+name) + strings.Repeat(" ", max(1, gap)) + sFaint.Render(hint) + " "
		}
		lines = append(lines, row)
	}
	if len(p.filtered) == 0 {
		lines = append(lines, sMuted.Render(" No matching commands"))
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cAccent).Padding(0, 1).
		Width(p.width).Render(strings.Join(lines, "\n"))
}
