package ui

// Simple mode: a classic Unix face for Sumi, in the spirit of mutt,
// newsboat and vim. One reverse-video title bar, a key-hint bar and a
// message/command line; plain text and lists in the terminal's own 16
// colours; `q` to go back, `:` for commands. It shares every screen's
// logic with the default interface and only swaps the rendering and a few
// keys.

import (
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/twinklingwitch/sumi/internal/config"
	"github.com/twinklingwitch/sumi/internal/store"
)

// plain is true when the simple interface is active.
var plain bool

func ansiC(n string) ac { return ac{Light: n, Dark: n} }

// SetPlain switches the package to the simple interface and the terminal's
// ANSI palette. Call it before building the app.
func SetPlain() {
	plain = true
	none := ac{}
	cAccent, cAccentBg, cText = none, none, none
	cMuted, cFaint, cBorder = ansiC("8"), ansiC("8"), ansiC("8")
	cSurface, cHilite = none, none
	cSuccess, cSuccessB = ansiC("2"), ansiC("2")
	cDanger, cDangerB = ansiC("1"), ansiC("1")
	cWarn, cWarnB = ansiC("3"), ansiC("3")
	cRadical, cKanji, cVocab = ansiC("6"), ansiC("5"), ansiC("4")
	cApprentice, cGuru, cMaster, cEnlight = ansiC("5"), ansiC("13"), ansiC("4"), ansiC("6")
	cBurned, cLocked, cLesson = ansiC("8"), ansiC("8"), ansiC("8")

	sText = lipgloss.NewStyle()
	sMuted = lipgloss.NewStyle().Foreground(cMuted)
	sFaint = lipgloss.NewStyle().Foreground(cFaint)
	sAccent = lipgloss.NewStyle().Bold(true)
	sBold = lipgloss.NewStyle().Bold(true)
	sSuccess = lipgloss.NewStyle().Foreground(cSuccess)
	sDanger = lipgloss.NewStyle().Foreground(cDanger)
	sWarn = lipgloss.NewStyle().Foreground(cWarn)
	sLabel = lipgloss.NewStyle().Bold(true)
	sKey = lipgloss.NewStyle().Bold(true)
	sTitle = lipgloss.NewStyle().Bold(true)
	sSection = lipgloss.NewStyle().Bold(true)
}

var (
	pRev = lipgloss.NewStyle().Reverse(true)
	pSel = lipgloss.NewStyle().Reverse(true)
)

// pGlyph renders a subject's characters in its type colour.
func pGlyph(s *store.Subject) string {
	return lipgloss.NewStyle().Foreground(typeColor(s.Object)).Bold(true).Render(glyph(s))
}

// pStage renders an SRS stage name in its colour.
func pStage(stage int) string {
	return lipgloss.NewStyle().Foreground(stageColor(stage)).Render(stageName(stage))
}

// pBar renders an ASCII bar: [#####.....].
func pBar(width int, frac float64) string {
	if width < 3 {
		return ""
	}
	inner := width - 2
	n := int(frac*float64(inner) + 0.5)
	n = max(0, min(inner, n))
	return "[" + strings.Repeat("#", n) + sFaint.Render(strings.Repeat(".", inner-n)) + "]"
}

// pHeading renders a man-page style section heading.
func pHeading(s string) string { return sBold.Render(strings.ToUpper(s)) }

// pIndent indents every line of s.
func pIndent(s string, n int) string {
	pad := strings.Repeat(" ", n)
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if l != "" {
			lines[i] = pad + l
		}
	}
	return strings.Join(lines, "\n")
}

// pScroll returns the visible window of lines and the clamped offset.
func pScroll(lines []string, offset, height int) ([]string, int) {
	maxOff := max(0, len(lines)-height)
	offset = max(0, min(offset, maxOff))
	return lines[offset:min(len(lines), offset+height)], offset
}

// pPercent renders the "-- 42% --" indicator pagers show.
func pPercent(offset, total, height int) string {
	switch {
	case total <= height:
		return "All"
	case offset == 0:
		return "Top"
	case offset+height >= total:
		return "Bot"
	default:
		return fmt.Sprintf("%d%%", offset*100/max(1, total-height))
	}
}

// ── Chrome ───────────────────────────────────────────────────────────────

func (a *App) simpleView() string {
	if a.w < 40 || a.h < 10 {
		return "sumi: window too small"
	}
	s := a.top()
	bw, bh := a.bodySize(s)
	body := lipgloss.NewStyle().Width(bw).Height(bh).MaxHeight(bh).MaxWidth(bw).Render(s.View())
	return a.simpleTitle() + "\n" + body + "\n" + a.simpleHints() + "\n" + a.messageLine()
}

func fill(left, right string, w int) string {
	// On narrow terminals the right side gives way first, then the left.
	if lipgloss.Width(right) > w/2 && lipgloss.Width(left)+lipgloss.Width(right)+1 > w {
		right = truncate(ansi.Strip(right), max(0, w/2))
	}
	gap := w - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		left = truncate(left, max(1, w-lipgloss.Width(right)-1))
		gap = max(1, w-lipgloss.Width(left)-lipgloss.Width(right))
	}
	return left + strings.Repeat(" ", gap) + right
}

func (a *App) simpleTitle() string {
	var crumbs []string
	for _, s := range a.stack {
		if t := s.Title(); t != "" {
			crumbs = append(crumbs, t)
		}
	}
	left := "sumi " + strings.TrimPrefix(a.env.Version, "v") + " - " + strings.Join(crumbs, " > ")
	var right []string
	if a.env.Demo {
		right = append(right, "demo mode")
	}
	if u := a.env.Store.User(); u != nil && a.loggedIn() {
		now := time.Now()
		right = append(right, fmt.Sprintf("%s, level %d (%d reviews, %d lessons)", u.Username, u.Level,
			len(a.env.Store.AvailableReviews(now)), len(a.env.Store.AvailableLessons())))
	}
	if a.loggedIn() {
		switch {
		case a.syncing:
			p := a.syncProg
			st := strings.ToLower(p.Stage)
			if p.Total > 0 {
				st = fmt.Sprintf("%s %d/%d", st, p.Done, p.Total)
			}
			right = append(right, "syncing: "+st)
		case a.syncErr != nil:
			right = append(right, "offline")
		case !a.env.Store.LastSync().IsZero():
			right = append(right, "synced "+relTime(a.env.Store.LastSync(), time.Now()))
		}
		if p := len(a.env.Store.Pending()); p > 0 {
			right = append(right, fmt.Sprintf("%d queued", p))
		}
	}
	return pBar2(" "+fill(left, strings.Join(right, " - ")+" ", a.w-1), a.w)
}

// pBar2 renders a full-width reverse-video bar. Trailing padding uses
// no-break spaces, which survive renderers that trim plain trailing spaces.
func pBar2(s string, w int) string {
	if pad := w - lipgloss.Width(s); pad > 0 {
		s += strings.Repeat("\u00a0", pad)
	}
	return pRev.Render(s)
}

func hintLabel(desc string) string {
	if desc == "" {
		return ""
	}
	return strings.ToUpper(desc[:1]) + desc[1:]
}

func (a *App) simpleHints() string {
	if a.cmdline != nil && a.cmdHint != "" {
		return pBar2(" "+truncate(a.cmdHint, a.w-2), a.w)
	}
	s := a.top()
	var parts []string
	if !s.FullScreen() && a.loggedIn() {
		if len(a.stack) > 1 {
			parts = append(parts, "q:Back")
		} else if _, dash := s.(*dashboardScreen); dash {
			parts = append(parts, "q:Quit")
		} else {
			parts = append(parts, "q:Dashboard")
		}
	}
	for _, k := range s.Keys() {
		if !k.Enabled() {
			continue
		}
		h := k.Help()
		if h.Key == "" || h.Key == "esc" && h.Desc == "back" {
			continue
		}
		parts = append(parts, h.Key+":"+hintLabel(h.Desc))
	}
	if a.loggedIn() && !s.Capturing() {
		parts = append(parts, ":Command", "?:Help")
	}
	line := ""
	for _, p := range parts {
		next := line
		if next != "" {
			next += "  "
		}
		next += p
		if lipgloss.Width(next) > a.w-2 {
			break
		}
		line = next
	}
	return pBar2(" "+line, a.w)
}

func (a *App) messageLine() string {
	switch {
	case a.cmdline != nil:
		a.cmdline.Width = a.w - 3
		return a.cmdline.View()
	case a.confirm != nil:
		return truncateStyled(sBold.Render(a.confirm.title)+" "+a.confirm.body+" "+sBold.Render("[y/n]"), a.w)
	case len(a.toasts) > 0:
		t := a.toasts[len(a.toasts)-1]
		st := sText
		switch t.kind {
		case toastError:
			st = sDanger
		case toastWarn:
			st = sWarn
		}
		return truncateStyled(st.Render(t.text), a.w)
	}
	return ""
}

// ── Keys ─────────────────────────────────────────────────────────────────

func (a *App) simpleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "ctrl+c" {
		return a, a.quit()
	}
	if a.cmdline != nil {
		return a, a.cmdKey(msg)
	}
	if a.confirm != nil {
		if k == "y" || k == "Y" {
			c := a.confirm.yes
			a.confirm = nil
			return a, c
		}
		a.confirm = nil
		return a, nil
	}
	s := a.top()
	_, setup := s.(*setupScreen)
	if a.loggedIn() && !setup {
		if k == "ctrl+k" || (k == ":" && !s.Capturing()) {
			a.openCmdline("")
			return a, textinput.Blink
		}
	}
	if !s.Capturing() && a.loggedIn() && !setup {
		switch k {
		case "?":
			if _, ok := s.(*helpScreen); !ok {
				return a, a.pushScreen(newHelp(a))
			}
			return a, pop
		case "ctrl+r":
			return a, func() tea.Msg { return requestSyncMsg{} }
		case "Q":
			// In a lesson, Q skips to the quiz.
			if l, ok := s.(*lessonScreen); !ok || l.quiz != nil {
				return a, a.quit()
			}
		case "ctrl+l":
			return a, tea.ClearScreen
		}
		if !s.FullScreen() {
			_, onSearch := s.(*searchScreen)
			_, onItem := s.(*detailScreen)
			switch {
			case k == "q" || k == "esc" && len(a.stack) > 1:
				if len(a.stack) > 1 {
					return a, pop
				}
				if _, dash := s.(*dashboardScreen); dash {
					return a, a.quit()
				}
				return a, nav(PageDashboard)
			case k == "d":
				return a, nav(PageDashboard)
			case k == "r":
				return a, startReviews(a.env)
			case k == "l":
				return a, startLessons(a.env)
			case k == "p" && !onItem:
				return a, startPractice(a.env, practiceMistakes)
			case k == "v":
				return a, nav(PageLevels)
			case k == "/" && !onSearch:
				return a, nav(PageSearch)
			case k == "s":
				return a, nav(PageStats)
			case k == ",":
				return a, nav(PageSettings)
			}
		}
	}
	ns, cmd := s.Update(msg)
	a.stack[len(a.stack)-1] = ns
	return a, cmd
}

func startReviews(env *Env) tea.Cmd {
	if s := newReviewSession(env); s != nil {
		return push(s)
	}
	if nr := env.Store.NextReviewAt(time.Now()); nr != nil {
		return toast("No reviews available; next "+relTime(*nr, time.Now()), toastInfo)
	}
	return toast("No reviews available", toastInfo)
}

func startLessons(env *Env) tea.Cmd {
	if s := newLessonSession(env); s != nil {
		return push(s)
	}
	return toast("No lessons available", toastInfo)
}

// ── Command line ─────────────────────────────────────────────────────────

var commandNames = []string{
	"dashboard", "help", "item", "lessons", "level", "levels", "logout", "practice",
	"quit", "reviews", "search", "set", "settings", "stats", "sync", "version",
}

func (a *App) openCmdline(initial string) {
	ti := textinput.New()
	ti.Prompt = ":"
	ti.SetValue(initial)
	ti.CursorEnd()
	ti.Focus()
	a.cmdline = &ti
	a.histIdx = len(a.cmdHistory)
}

func (a *App) cmdKey(msg tea.KeyMsg) tea.Cmd {
	a.cmdHint = ""
	switch msg.String() {
	case "esc", "ctrl+c":
		a.cmdline = nil
		return nil
	case "backspace":
		if a.cmdline.Value() == "" {
			a.cmdline = nil
			return nil
		}
	case "enter":
		line := strings.TrimSpace(a.cmdline.Value())
		a.cmdline = nil
		if line == "" {
			return nil
		}
		if len(a.cmdHistory) == 0 || a.cmdHistory[len(a.cmdHistory)-1] != line {
			a.cmdHistory = append(a.cmdHistory, line)
		}
		return a.runCommand(line)
	case "up", "ctrl+p":
		if a.histIdx > 0 {
			a.histIdx--
			a.cmdline.SetValue(a.cmdHistory[a.histIdx])
			a.cmdline.CursorEnd()
		}
		return nil
	case "down", "ctrl+n":
		if a.histIdx < len(a.cmdHistory)-1 {
			a.histIdx++
			a.cmdline.SetValue(a.cmdHistory[a.histIdx])
		} else {
			a.histIdx = len(a.cmdHistory)
			a.cmdline.SetValue("")
		}
		a.cmdline.CursorEnd()
		return nil
	case "tab":
		a.complete()
		return nil
	}
	var cmd tea.Cmd
	*a.cmdline, cmd = a.cmdline.Update(msg)
	return cmd
}

// complete expands the command name, or a setting name after "set".
func (a *App) complete() {
	v := a.cmdline.Value()
	fields := strings.Fields(v)
	var cands []string
	prefix := ""
	switch {
	case len(fields) <= 1 && !strings.HasSuffix(v, " "):
		if len(fields) == 1 {
			prefix = fields[0]
		}
		for _, c := range commandNames {
			if strings.HasPrefix(c, prefix) {
				cands = append(cands, c)
			}
		}
		if len(cands) == 1 {
			a.cmdline.SetValue(cands[0] + " ")
		}
	case len(fields) > 0 && (fields[0] == "set" || fields[0] == "practice"):
		if len(fields) == 2 && !strings.HasSuffix(v, " ") {
			prefix = fields[1]
		}
		opts := settingKeys()
		if fields[0] == "practice" {
			opts = []string{"leeches", "mistakes", "recent"}
		}
		for _, k := range opts {
			if strings.HasPrefix(k, prefix) {
				cands = append(cands, k)
			}
		}
		if len(cands) == 1 {
			a.cmdline.SetValue(fields[0] + " " + cands[0])
		}
	}
	if len(cands) > 1 {
		common := cands[0]
		for _, c := range cands[1:] {
			for !strings.HasPrefix(c, common) {
				common = common[:len(common)-1]
			}
		}
		if len(common) > len(prefix) {
			base := strings.TrimSuffix(v, prefix)
			a.cmdline.SetValue(base + common)
		}
		a.cmdHint = strings.Join(cands, "  ")
	}
	a.cmdline.CursorEnd()
}

func (a *App) runCommand(line string) tea.Cmd {
	fields := strings.Fields(line)
	name, args := fields[0], strings.TrimSpace(strings.TrimPrefix(line, fields[0]))
	// Allow unambiguous abbreviations, like vim.
	if !contains(commandNames, name) {
		var m []string
		for _, c := range commandNames {
			if strings.HasPrefix(c, name) {
				m = append(m, c)
			}
		}
		switch {
		case name == "q" || name == "q!" || name == "wq" || name == "x":
			name = "quit"
		case len(m) == 1:
			name = m[0]
		case len(m) > 1 && sharedPrefix(m):
			name = m[0] // "lev" → level, not levels
		case len(m) > 1:
			return toast(fmt.Sprintf("Ambiguous command %q: %s", name, strings.Join(m, ", ")), toastError)
		default:
			return toast(fmt.Sprintf("Not a command: %s", name), toastError)
		}
	}
	env := a.env
	switch name {
	case "quit":
		return a.quit()
	case "dashboard":
		return nav(PageDashboard)
	case "reviews":
		return startReviews(env)
	case "lessons":
		return startLessons(env)
	case "practice":
		switch args {
		case "", "mistakes":
			return startPractice(env, practiceMistakes)
		case "recent":
			return startPractice(env, practiceRecent)
		case "leeches":
			return startPractice(env, practiceLeeches)
		}
		return toast("Usage: practice [mistakes|recent|leeches]", toastError)
	case "sync":
		return func() tea.Msg { return requestSyncMsg{full: args == "full" || args == "!"} }
	case "search":
		s := newSearch(env)
		s.setQuery(args)
		a.page = PageSearch
		return a.setRoot(s)
	case "item":
		if args == "" {
			return toast("Usage: item <kanji, kana, romaji or meaning>", toastError)
		}
		res := env.Store.Search(args, store.SearchFilter{Limit: 1})
		if len(res) == 0 {
			return toast("No item matches "+args, toastError)
		}
		return openSubject(res[0].Subject.ID)
	case "level", "levels":
		l := newLevels(env)
		if args != "" {
			n, err := strconv.Atoi(args)
			if err != nil || n < 1 || n > l.maxLevel() {
				return toast("Usage: level [1-60]", toastError)
			}
			l.level = n
			l.load()
		}
		a.page = PageLevels
		return a.setRoot(l)
	case "stats":
		return nav(PageStats)
	case "settings":
		return nav(PageSettings)
	case "set":
		return a.setCommand(args)
	case "help":
		return a.pushScreen(newHelp(a))
	case "version":
		return toast("sumi "+strings.TrimPrefix(env.Version, "v"), toastInfo)
	case "logout":
		return confirmSignOut(env)
	}
	return nil
}

// sharedPrefix reports whether the first (sorted, shortest) candidate is a
// prefix of all the others.
func sharedPrefix(m []string) bool {
	for _, c := range m[1:] {
		if !strings.HasPrefix(c, m[0]) {
			return false
		}
	}
	return true
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// settingKeys lists config.json keys.
func settingKeys() []string {
	t := reflect.TypeOf(config.Settings{})
	var out []string
	for i := 0; i < t.NumField(); i++ {
		out = append(out, strings.Split(t.Field(i).Tag.Get("json"), ",")[0])
	}
	sort.Strings(out)
	return out
}

// setCommand implements vim-style :set — "set" lists all, "set key" shows
// or toggles a boolean, "set key=value" assigns, "set nokey" clears.
func (a *App) setCommand(args string) tea.Cmd {
	st := a.env.Settings
	v := reflect.ValueOf(st).Elem()
	t := v.Type()
	find := func(name string) (reflect.Value, bool) {
		for i := 0; i < t.NumField(); i++ {
			if strings.Split(t.Field(i).Tag.Get("json"), ",")[0] == name {
				return v.Field(i), true
			}
		}
		return reflect.Value{}, false
	}
	show := func(name string, f reflect.Value) string { return fmt.Sprintf("%s=%v", name, f.Interface()) }
	if args == "" || args == "all" {
		return nav(PageSettings)
	}
	name, val, hasVal := strings.Cut(args, "=")
	name, val = strings.TrimSpace(name), strings.TrimSpace(val)
	query := strings.HasSuffix(name, "?")
	name = strings.TrimSuffix(name, "?")
	f, ok := find(name)
	if !ok && strings.HasPrefix(name, "no") {
		if g, ok2 := find(name[2:]); ok2 && g.Kind() == reflect.Bool {
			g.SetBool(false)
			return a.saveSettings(show(name[2:], g))
		}
	}
	if !ok {
		return toast("Unknown option: "+name, toastError)
	}
	if query || (!hasVal && f.Kind() != reflect.Bool) {
		return toast(show(name, f), toastInfo)
	}
	switch f.Kind() {
	case reflect.Bool:
		if !hasVal {
			f.SetBool(!f.Bool())
		} else {
			b, err := strconv.ParseBool(val)
			if err != nil {
				return toast("Expected true or false", toastError)
			}
			f.SetBool(b)
		}
	case reflect.Int:
		n, err := strconv.Atoi(val)
		if err != nil {
			return toast("Expected a number", toastError)
		}
		f.SetInt(int64(n))
	case reflect.String:
		f.SetString(val)
	}
	return a.saveSettings(show(name, f))
}

func (a *App) saveSettings(msg string) tea.Cmd {
	before := *a.env.Settings
	a.env.Settings.Validate()
	if before != *a.env.Settings {
		msg += " (invalid value, reset to default)"
	}
	ApplyTheme(a.env.Settings.Theme)
	if err := config.SaveSettings(a.env.Paths, *a.env.Settings); err != nil {
		return toast("Couldn't save settings: "+err.Error(), toastError)
	}
	return toast(msg, toastInfo)
}

// ── Help pager ───────────────────────────────────────────────────────────

type helpScreen struct {
	w, h   int
	scroll int
	lines  []string
}

func newHelp(a *App) *helpScreen {
	row := func(k, d string) string { return "    " + sBold.Render(padRight(k, 18)) + d }
	var l []string
	add := func(s ...string) { l = append(l, s...) }
	add(pHeading("Global"),
		row("q", "back; quit from the dashboard"),
		row("Q, ctrl+c", "quit"),
		row(":", "command line (tab completes, up/down for history)"),
		row("?", "this help"),
		row("ctrl+r", "sync now"),
		row("ctrl+l", "redraw"),
		"",
		pHeading("Go to"),
		row("d", "dashboard"),
		row("r", "start reviews"),
		row("l", "start lessons"),
		row("p", "practice recent mistakes"),
		row("v", "levels"),
		row("/", "search"),
		row("s", "statistics"),
		row(",", "settings"),
		"",
		pHeading("Lists and pagers"),
		row("j, k, up, down", "move / scroll"),
		row("g, G", "top / bottom"),
		row("ctrl+d, ctrl+u", "half page down / up"),
		row("enter", "open"),
		"",
		pHeading("Reviews and lessons"),
		row("enter", "submit answer, then next"),
		row("u, backspace", "undo the answer (before moving on)"),
		row("i", "item info after answering"),
		row("p", "play pronunciation"),
		row("a", "add a synonym"),
		row("ctrl+t", "wrap up the session"),
		row("esc", "end the session"),
		row("h, l / left, right", "lesson pages"),
		row("Q", "lessons: go to the quiz"),
		"",
		pHeading("Item page"),
		row("tab, shift+tab", "select a related item; enter opens it"),
		row("a / x", "add / remove a synonym"),
		row("n / N", "edit meaning / reading note"),
		row("o", "open on wanikani.com"),
		"",
		pHeading("Commands"),
		row(":reviews  :lessons", "start a session"),
		row(":practice [kind]", "mistakes, recent or leeches; no SRS effect"),
		row(":search [query]", "search; filters lv:3 type:kanji srs:guru"),
		row(":item <query>", "open the best match"),
		row(":level [n]", "level browser"),
		row(":sync [full]", "sync, or re-download everything"),
		row(":set", "list options"),
		row(":set opt=value", "set an option (saved to config.json)"),
		row(":set opt  :set noopt", "toggle / turn off a boolean option"),
		row(":stats  :settings", "open a page"),
		row(":logout  :version", ""),
		row(":q", "quit"),
	)
	return &helpScreen{lines: l}
}

func (h *helpScreen) Init() tea.Cmd     { return nil }
func (h *helpScreen) SetSize(w, ht int) { h.w, h.h = w, ht }
func (h *helpScreen) Title() string     { return "Help" }
func (h *helpScreen) Capturing() bool   { return false }
func (h *helpScreen) FullScreen() bool  { return false }
func (h *helpScreen) Keys() []key.Binding {
	return []key.Binding{key.NewBinding(key.WithKeys("j", "k"), key.WithHelp("j/k", "scroll"))}
}

func (h *helpScreen) Update(msg tea.Msg) (Screen, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok {
		h.scroll = pagerKey(k.String(), h.scroll, len(h.lines), h.h)
	}
	return h, nil
}

func (h *helpScreen) View() string {
	view, off := pScroll(h.lines, h.scroll, h.h)
	h.scroll = off
	return strings.Join(view, "\n")
}

// pagerKey applies less/vim-style scrolling keys to an offset.
func pagerKey(k string, off, total, height int) int {
	switch k {
	case "j", "down", "enter":
		off++
	case "k", "up":
		off--
	case "ctrl+d":
		off += height / 2
	case "ctrl+u":
		off -= height / 2
	case " ", "pgdown", "ctrl+f":
		off += height - 1
	case "b", "pgup", "ctrl+b":
		off -= height - 1
	case "g", "home":
		off = 0
	case "G", "end":
		off = total
	}
	return max(0, min(off, max(0, total-height)))
}
