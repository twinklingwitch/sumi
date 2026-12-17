package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/config"
	"github.com/twinklingwitch/sumi/internal/store"
)

const sidebarWidth = 24

type syncProgressMsg store.Progress

type syncDoneMsg struct {
	rep store.SyncReport
	err error
}

type tickMsg time.Time

type confirmMsg struct {
	title, body string
	yes         tea.Cmd
	danger      bool
}

type logoutMsg struct{}

type loggedInMsg struct{}

type toastEntry struct {
	toastMsg
	until time.Time
}

// App is the root Bubble Tea model.
type App struct {
	env   *Env
	w, h  int
	stack []Screen
	page  Page

	syncing    bool
	syncProg   store.Progress
	syncErr    error
	syncCancel context.CancelFunc
	spin       spinner.Model

	toasts  []toastEntry
	palette *palette

	// simple mode
	cmdline    *textinput.Model
	cmdHistory []string
	histIdx    int
	help       bool
	confirm    *confirmMsg
}

// NewApp builds the root model.
func NewApp(env *Env) *App {
	env.assets = newAssets(env.Paths.AssetDir(), env.Client)
	sp := spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(sAccent))
	a := &App{env: env, spin: sp}
	switch {
	case env.Client == nil || env.Client.Token == "":
		a.stack = []Screen{newLogin(env)}
	case !env.Store.HasData():
		a.stack = []Screen{newSetup(env)}
	default:
		a.stack = []Screen{newDashboard(env)}
	}
	return a
}

// Init implements tea.Model.
func (a *App) Init() tea.Cmd {
	cmds := []tea.Cmd{a.top().Init(), a.spin.Tick, tick(), tea.SetWindowTitle("Sumi · WaniKani")}
	if _, ok := a.top().(*setupScreen); ok {
		cmds = append(cmds, a.startSync(true))
	} else if a.env.Client != nil && a.env.Client.Token != "" && a.env.Settings.SyncOnStartup {
		cmds = append(cmds, a.startSync(false))
	}
	return tea.Batch(cmds...)
}

func tick() tea.Cmd {
	return tea.Tick(30*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (a *App) top() Screen { return a.stack[len(a.stack)-1] }

func (a *App) bodySize(s Screen) (int, int) {
	if plain {
		return a.w, max(1, a.h-3)
	}
	h := max(1, a.h-4)
	if s.FullScreen() || a.w < 100 {
		return a.w, h
	}
	return max(1, a.w-sidebarWidth-1), h
}

func (a *App) resize(s Screen) {
	w, h := a.bodySize(s)
	s.SetSize(w, h)
}

func (a *App) setRoot(s Screen) tea.Cmd {
	a.stack = []Screen{s}
	a.resize(s)
	return s.Init()
}

func (a *App) pushScreen(s Screen) tea.Cmd {
	a.stack = append(a.stack, s)
	a.resize(s)
	return s.Init()
}

func (a *App) screenFor(p Page) Screen {
	switch p {
	case PageLessons:
		return newQueue(a.env, queueLessons)
	case PageReviews:
		return newQueue(a.env, queueReviews)
	case PageLevels:
		return newLevels(a.env)
	case PageSearch:
		return newSearch(a.env)
	case PageStats:
		return newStats(a.env)
	case PageSettings:
		return newSettings(a.env)
	default:
		return newDashboard(a.env)
	}
}

// startSync launches a background sync, streaming progress messages.
func (a *App) startSync(full bool) tea.Cmd {
	if a.syncing || a.env.Client == nil {
		return nil
	}
	a.syncing = true
	a.syncProg = store.Progress{Stage: "Connecting"}
	ch := make(chan tea.Msg, 128)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	a.syncCancel = cancel
	go func() {
		defer cancel()
		rep, err := a.env.Store.Sync(ctx, a.env.Client, full, func(p store.Progress) {
			select {
			case ch <- syncProgressMsg(p):
			default:
			}
		})
		if err != nil {
			a.env.Log.Printf("sync failed: %v", err)
		} else {
			a.env.Log.Printf("sync ok: %+v", rep)
		}
		ch <- syncDoneMsg{rep: rep, err: err}
		close(ch)
	}()
	return waitSync(ch)
}

func waitSync(ch chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		m, ok := <-ch
		if !ok {
			return nil
		}
		if _, done := m.(syncDoneMsg); !done {
			return syncBatch{m: m, ch: ch}
		}
		return m
	}
}

// syncBatch carries a progress message plus the channel to keep reading.
type syncBatch struct {
	m  tea.Msg
	ch chan tea.Msg
}

// broadcast delivers msg to every screen on the stack.
func (a *App) broadcast(msg tea.Msg) tea.Cmd {
	var cmds []tea.Cmd
	for i, s := range a.stack {
		ns, cmd := s.Update(msg)
		a.stack[i] = ns
		cmds = append(cmds, cmd)
	}
	return tea.Batch(cmds...)
}

var globalKeys = struct {
	Quit, ForceQuit, Help, Palette, Sync, Next, Prev, Back  key.Binding
	Dash, Lessons, Reviews, Levels, Search, Stats, Settings key.Binding
}{
	Quit:      key.NewBinding(key.WithKeys("q"), key.WithHelp("q", "quit")),
	ForceQuit: key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit")),
	Help:      key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
	Palette:   key.NewBinding(key.WithKeys("ctrl+k", ":"), key.WithHelp("ctrl+k", "commands")),
	Sync:      key.NewBinding(key.WithKeys("ctrl+r"), key.WithHelp("ctrl+r", "sync now")),
	Next:      key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next page")),
	Prev:      key.NewBinding(key.WithKeys("shift+tab"), key.WithHelp("shift+tab", "previous page")),
	Back:      key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back")),
	Dash:      key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "dashboard")),
	Lessons:   key.NewBinding(key.WithKeys("l"), key.WithHelp("l", "lessons")),
	Reviews:   key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "reviews")),
	Levels:    key.NewBinding(key.WithKeys("v"), key.WithHelp("v", "levels")),
	Search:    key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "search")),
	Stats:     key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "statistics")),
	Settings:  key.NewBinding(key.WithKeys(","), key.WithHelp(",", "settings")),
}

var pageOrder = []Page{PageDashboard, PageLessons, PageReviews, PageLevels, PageSearch, PageStats, PageSettings}

func (a *App) loggedIn() bool { _, ok := a.stack[0].(*loginScreen); return !ok }

// Update implements tea.Model.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.w, a.h = msg.Width, msg.Height
		for _, s := range a.stack {
			a.resize(s)
		}
		if a.palette != nil {
			a.palette.width = min(64, a.w-4)
		}
		return a, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		a.spin, cmd = a.spin.Update(msg)
		return a, cmd

	case tickMsg:
		cmds := []tea.Cmd{tick(), a.broadcast(clockMsg{})}
		now := time.Now()
		kept := a.toasts[:0]
		for _, t := range a.toasts {
			if t.until.After(now) {
				kept = append(kept, t)
			}
		}
		a.toasts = kept
		if m := a.env.Settings.AutoSyncMinutes; m > 0 && a.loggedIn() && !a.syncing &&
			time.Since(a.env.Store.LastSync()) > time.Duration(m)*time.Minute {
			cmds = append(cmds, a.startSync(false))
		}
		return a, tea.Batch(cmds...)

	case toastExpireMsg:
		now := time.Now()
		kept := a.toasts[:0]
		for _, t := range a.toasts {
			if t.until.After(now) {
				kept = append(kept, t)
			}
		}
		a.toasts = kept
		return a, nil

	case toastMsg:
		d := 4 * time.Second
		if msg.kind == toastError {
			d = 7 * time.Second
		}
		a.toasts = append(a.toasts, toastEntry{toastMsg: msg, until: time.Now().Add(d)})
		if len(a.toasts) > 3 {
			a.toasts = a.toasts[len(a.toasts)-3:]
		}
		return a, tea.Tick(d+50*time.Millisecond, func(time.Time) tea.Msg { return toastExpireMsg{} })

	case syncBatch:
		if p, ok := msg.m.(syncProgressMsg); ok {
			a.syncProg = store.Progress(p)
		}
		ns, cmd := a.top().Update(msg.m)
		a.stack[len(a.stack)-1] = ns
		return a, tea.Batch(cmd, waitSync(msg.ch))

	case syncDoneMsg:
		a.syncing = false
		a.syncErr = msg.err
		cmds := []tea.Cmd{a.broadcast(msg), a.broadcast(dataChangedMsg{})}
		switch {
		case errors.Is(msg.err, api.ErrUnauthorized):
			cmds = append(cmds, toast("Your API token was rejected. Run `sumi login` or log in again.", toastError))
		case msg.err != nil:
			cmds = append(cmds, toast("Sync failed — working offline. "+shortErr(msg.err), toastWarn))
		case msg.rep.Flushed > 0:
			cmds = append(cmds, toast(fmt.Sprintf("Delivered %s queued while offline", plural(msg.rep.Flushed, "answer")), toastSuccess))
		}
		if _, ok := a.top().(*setupScreen); ok && msg.err == nil {
			cmds = append(cmds, a.setRoot(newDashboard(a.env)))
		}
		return a, tea.Batch(cmds...)

	case requestSyncMsg:
		if a.syncing {
			return a, toast("A sync is already running", toastInfo)
		}
		return a, a.startSync(msg.full)

	case navMsg:
		a.page = msg.page
		return a, a.setRoot(a.screenFor(msg.page))

	case openSubjectMsg:
		return a, a.pushScreen(newDetail(a.env, msg.id))

	case pushMsg:
		return a, a.pushScreen(msg.screen)

	case replaceMsg:
		a.stack[len(a.stack)-1] = msg.screen
		a.resize(msg.screen)
		return a, msg.screen.Init()

	case popMsg:
		if len(a.stack) > 1 {
			a.stack = a.stack[:len(a.stack)-1]
			a.resize(a.top())
			ns, cmd := a.top().Update(dataChangedMsg{})
			a.stack[len(a.stack)-1] = ns
			return a, cmd
		}
		if _, ok := a.top().(*dashboardScreen); !ok && a.loggedIn() {
			a.page = PageDashboard
			return a, a.setRoot(newDashboard(a.env))
		}
		return a, nil

	case confirmMsg:
		m := msg
		a.confirm = &m
		return a, nil

	case logoutMsg:
		if a.syncCancel != nil {
			a.syncCancel()
		}
		_ = config.DeleteToken(a.env.Paths)
		_ = a.env.Store.Clear()
		a.env.Client = nil
		a.page = PageDashboard
		return a, tea.Batch(a.setRoot(newLogin(a.env)), toast("Signed out and local cache cleared", toastInfo))

	case loggedInMsg:
		a.setRoot(newSetup(a.env))
		return a, tea.Batch(a.top().Init(), a.startSync(true))

	case quitMsg:
		return a, a.quit()

	case tea.KeyMsg:
		if plain {
			return a.simpleKey(msg)
		}
		return a.handleKey(msg)
	}

	ns, cmd := a.top().Update(msg)
	a.stack[len(a.stack)-1] = ns
	return a, cmd
}

type toastExpireMsg struct{}

type clockMsg struct{}

type quitMsg struct{}

func (a *App) quit() tea.Cmd {
	if a.syncCancel != nil {
		a.syncCancel()
	}
	// An answer held for undo is queued so it is sent on the next sync.
	for _, s := range a.stack {
		switch s := s.(type) {
		case *quizScreen:
			s.persistPending()
		case *lessonScreen:
			if s.quiz != nil {
				s.quiz.persistPending()
			}
		}
	}
	_ = a.env.Store.SaveProgress()
	return tea.Quit
}

func shortErr(err error) string {
	s := err.Error()
	if i := strings.LastIndex(s, ": "); i > 0 && len(s) > 80 {
		s = s[i+2:]
	}
	return truncate(s, 80)
}

func (a *App) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Matches(msg, globalKeys.ForceQuit) {
		return a, a.quit()
	}
	// Modal layers first.
	if a.confirm != nil {
		k := msg.String()
		if k == "y" || k == "Y" || (k == "enter" && !a.confirm.danger) {
			c := a.confirm.yes
			a.confirm = nil
			return a, c
		}
		switch k {
		case "n", "N", "esc", "q":
			a.confirm = nil
		}
		return a, nil
	}
	if a.help {
		a.help = false
		return a, nil
	}
	if a.palette != nil {
		cmd, done := a.palette.update(msg)
		if done {
			a.palette = nil
		}
		return a, cmd
	}

	s := a.top()
	if !s.Capturing() && a.loggedIn() {
		if _, setup := s.(*setupScreen); !setup {
			switch {
			case key.Matches(msg, globalKeys.Help):
				a.help = true
				return a, nil
			case key.Matches(msg, globalKeys.Palette):
				a.palette = newPalette(a, min(64, a.w-4))
				return a, nil
			case key.Matches(msg, globalKeys.Sync):
				return a, a.startSync(false)
			}
			if !s.FullScreen() {
				switch {
				case msg.String() == "esc" && len(a.stack) == 1:
					return a, pop
				case key.Matches(msg, globalKeys.Quit):
					return a, a.quit()
				case len(a.stack) == 1 && (key.Matches(msg, globalKeys.Next) || key.Matches(msg, globalKeys.Prev)):
					idx := 0
					for i, p := range pageOrder {
						if p == a.page {
							idx = i
						}
					}
					if key.Matches(msg, globalKeys.Next) {
						idx = (idx + 1) % len(pageOrder)
					} else {
						idx = (idx + len(pageOrder) - 1) % len(pageOrder)
					}
					return a, nav(pageOrder[idx])
				}
				pages := map[*key.Binding]Page{
					&globalKeys.Dash: PageDashboard, &globalKeys.Lessons: PageLessons, &globalKeys.Reviews: PageReviews,
					&globalKeys.Levels: PageLevels, &globalKeys.Search: PageSearch, &globalKeys.Stats: PageStats,
					&globalKeys.Settings: PageSettings,
				}
				for b, p := range pages {
					if key.Matches(msg, *b) {
						return a, nav(p)
					}
				}
			}
		}
	} else if key.Matches(msg, globalKeys.Palette) && msg.String() == "ctrl+k" && a.loggedIn() {
		a.palette = newPalette(a, min(64, a.w-4))
		return a, nil
	}
	ns, cmd := s.Update(msg)
	a.stack[len(a.stack)-1] = ns
	return a, cmd
}

// ── View ─────────────────────────────────────────────────────────────────

// View implements tea.Model.
func (a *App) View() string {
	if a.w == 0 || a.h == 0 {
		return ""
	}
	if plain {
		return a.simpleView()
	}
	if a.w < 60 || a.h < 18 {
		msg := sBold.Render("Sumi needs a larger window") + "\n" +
			sMuted.Render(fmt.Sprintf("Current %d×%d · minimum 60×18", a.w, a.h))
		return lipgloss.Place(a.w, a.h, lipgloss.Center, lipgloss.Center, msg)
	}
	s := a.top()
	bw, bh := a.bodySize(s)
	body := lipgloss.NewStyle().Width(bw).Height(bh).MaxHeight(bh).MaxWidth(bw).Render(s.View())
	if bw < a.w {
		sep := lipgloss.NewStyle().Foreground(cBorder).Render(strings.TrimSuffix(strings.Repeat("│\n", bh), "\n"))
		body = lipgloss.JoinHorizontal(lipgloss.Top, a.sidebar(bh), sep, body)
	}
	view := lipgloss.JoinVertical(lipgloss.Left, a.header(), body, a.footer())

	if len(a.toasts) > 0 {
		t := a.renderToasts()
		view = overlay(view, t, a.w-lipgloss.Width(t)-2, a.h-2-lipgloss.Height(t))
	}
	switch {
	case a.confirm != nil:
		hint := "\n\n" + hints(kbd("y", "confirm"), kbd("n", "cancel"))
		view = overlayCenter(dim(view), modal(a.confirm.title, a.confirm.body+hint, min(60, a.w-4)), a.w, a.h)
	case a.help:
		view = overlayCenter(dim(view), a.helpView(), a.w, a.h)
	case a.palette != nil:
		view = overlay(dim(view), a.palette.view(), max(0, (a.w-a.palette.width-2)/2), max(1, a.h/6))
	}
	return view
}

func (a *App) header() string {
	brand := lipgloss.NewStyle().Background(cAccentBg).Foreground(cOnColor).Bold(true).Padding(0, 1).Render("墨 SUMI")
	var crumbs []string
	for _, s := range a.stack {
		if t := s.Title(); t != "" {
			crumbs = append(crumbs, t)
		}
	}
	left := brand + "  " + sMuted.Render(strings.Join(crumbs[:max(0, len(crumbs)-1)], " › "))
	if len(crumbs) > 1 {
		left += sMuted.Render(" › ")
	}
	if len(crumbs) > 0 {
		left += sBold.Render(crumbs[len(crumbs)-1])
	}

	var right []string
	if a.env.Demo {
		right = append(right, badge("DEMO", cWarnB))
	}
	if u := a.env.Store.User(); u != nil && a.loggedIn() {
		right = append(right, sText.Render(u.Username), sMuted.Render("Level ")+sBold.Render(fmt.Sprint(u.Level)))
		if u.CurrentVacationStartedAt != nil {
			right = append(right, sWarn.Render("on vacation"))
		}
	}
	if a.loggedIn() {
		right = append(right, a.syncStatus())
	}
	r := strings.Join(right, sFaint.Render("  │  "))
	gap := a.w - lipgloss.Width(left) - lipgloss.Width(r) - 2
	line := " " + left + strings.Repeat(" ", max(1, gap)) + r + " "
	return truncateStyled(line, a.w) + "\n" + hrule(a.w)
}

func (a *App) syncStatus() string {
	switch {
	case a.syncing:
		p := a.syncProg
		label := p.Stage
		if p.Total > 0 {
			label = fmt.Sprintf("%s %d/%d", p.Stage, p.Done, p.Total)
		}
		return a.spin.View() + " " + sMuted.Render(label)
	case a.syncErr != nil:
		return sWarn.Render("● offline")
	default:
		last := a.env.Store.LastSync()
		if last.IsZero() {
			return sMuted.Render("never synced")
		}
		return sSuccess.Render("●") + " " + sMuted.Render("synced "+relTime(last, time.Now()))
	}
}

func (a *App) sidebar(h int) string {
	w := sidebarWidth
	now := time.Now()
	lessons := len(a.env.Store.AvailableLessons())
	reviews := len(a.env.Store.AvailableReviews(now))
	var b strings.Builder
	b.WriteString("\n " + sLabel.Render("NAVIGATE") + "\n")
	keys := map[Page]string{PageDashboard: "d", PageLessons: "l", PageReviews: "r", PageLevels: "v", PageSearch: "/", PageStats: "s", PageSettings: ","}
	counts := map[Page]int{PageLessons: lessons, PageReviews: reviews}
	for _, p := range pageOrder {
		name := pageNames[p]
		k := keys[p]
		count := ""
		if c, ok := counts[p]; ok && c > 0 {
			col := cKanji
			if p == PageReviews {
				col = cRadical
			}
			count = lipgloss.NewStyle().Foreground(col).Bold(true).Render(fmt.Sprint(c))
		}
		active := p == a.page && a.loggedIn()
		marker := "  "
		nameSt := sText
		if active {
			marker = sAccent.Render("▍") + " "
			nameSt = sBold
		}
		line := marker + nameSt.Render(name)
		right := count
		if right != "" {
			right += " "
		}
		right += sFaint.Render(k)
		gap := w - 1 - lipgloss.Width(line) - lipgloss.Width(right)
		b.WriteString(" " + line + strings.Repeat(" ", max(1, gap)) + right + "\n")
	}

	b.WriteString("\n " + sLabel.Render("NEXT UP") + "\n")
	if nr := a.env.Store.NextReviewAt(now); nr != nil && reviews == 0 {
		b.WriteString("  " + sMuted.Render("Reviews ") + sText.Render(relTime(*nr, now)) + "\n")
	} else if reviews > 0 {
		b.WriteString("  " + sText.Render(plural(reviews, "review")) + sMuted.Render(" ready") + "\n")
	} else {
		b.WriteString("  " + sMuted.Render("Nothing scheduled") + "\n")
	}
	if f := a.env.Store.Forecast(now, 24); len(f) > 0 {
		sum := 0
		for _, v := range f {
			sum += v
		}
		b.WriteString("  " + sMuted.Render("Next 24h ") + sText.Render(fmt.Sprint(sum)) + "\n")
	}
	if p := len(a.env.Store.Pending()); p > 0 {
		b.WriteString("  " + sWarn.Render(fmt.Sprintf("%d queued offline", p)) + "\n")
	}
	return lipgloss.NewStyle().Width(w).Height(h).MaxHeight(h).Render(b.String())
}

func (a *App) footer() string {
	s := a.top()
	var parts []string
	for _, k := range s.Keys() {
		if k.Enabled() {
			h := k.Help()
			parts = append(parts, kbd(h.Key, h.Desc))
		}
	}
	if a.loggedIn() {
		if _, setup := s.(*setupScreen); !setup {
			if !s.Capturing() {
				parts = append(parts, kbd("?", "help"))
			}
			parts = append(parts, kbd("ctrl+k", "commands"))
		}
	}
	right := sFaint.Render("v" + strings.TrimPrefix(a.env.Version, "v"))
	if p := len(a.env.Store.Pending()); p > 0 {
		right = sWarn.Render(fmt.Sprintf("%d pending", p)) + sFaint.Render("  ·  ") + right
	}
	// Drop trailing hints that don't fit rather than cutting mid-word.
	budget := a.w - lipgloss.Width(right) - 4
	left := hints(parts...)
	for len(parts) > 1 && lipgloss.Width(left) > budget {
		parts = parts[:len(parts)-1]
		left = hints(parts...)
	}
	gap := a.w - lipgloss.Width(left) - lipgloss.Width(right) - 2
	return hrule(a.w) + "\n " + left + strings.Repeat(" ", max(1, gap)) + right
}

func (a *App) renderToasts() string {
	var out []string
	for _, t := range a.toasts {
		col := cBorder
		icon := sAccent.Render("●")
		switch t.kind {
		case toastSuccess:
			col, icon = cSuccess, sSuccess.Render("✓")
		case toastWarn:
			col, icon = cWarn, sWarn.Render("!")
		case toastError:
			col, icon = cDanger, sDanger.Render("✕")
		}
		box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(col).Padding(0, 1).
			Width(min(56, a.w/2)).Render(icon + " " + sText.Render(t.text))
		out = append(out, box)
	}
	return lipgloss.JoinVertical(lipgloss.Right, out...)
}

func (a *App) helpView() string {
	col := func(title string, bs []key.Binding) string {
		lines := []string{sSection.Render(title), ""}
		for _, b := range bs {
			h := b.Help()
			if h.Key == "" {
				continue
			}
			lines = append(lines, sKey.Render(padRight(h.Key, 12))+sMuted.Render(h.Desc))
		}
		return strings.Join(lines, "\n")
	}
	g := globalKeys
	global := col("Global", []key.Binding{g.Palette, g.Help, g.Sync, g.Next, g.Prev, g.Back, g.Quit, g.ForceQuit})
	navs := col("Go to", []key.Binding{g.Dash, g.Lessons, g.Reviews, g.Levels, g.Search, g.Stats, g.Settings})
	screen := col(a.top().Title(), a.top().Keys())
	body := lipgloss.JoinHorizontal(lipgloss.Top, global, "     ", navs, "     ", screen)
	foot := "\n\n" + sFaint.Render("Press any key to close")
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cAccent).Padding(1, 3).
		Render(sTitle.Render("Keyboard shortcuts") + "\n\n" + body + foot)
}
