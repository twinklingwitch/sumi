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
	id  int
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
	// syncID tells the current sync's messages from those of one that was
	// abandoned by signing out.
	syncID      int
	syncManual  bool // asked for by the user, so failures are always shown
	blocked     int  // queued changes the token may not send, as last reported
	lastSyncTry time.Time
	spin        spinner.Model

	// left holds sessions navigated away from while answers were in flight.
	left []*quizScreen

	toasts  []toastEntry
	palette *palette

	// simple mode
	cmdline    *textinput.Model
	cmdHint    string // completion candidates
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
	cmds := []tea.Cmd{a.top().Init(), tick(), tea.SetWindowTitle("Sumi · WaniKani")}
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

// setRoot replaces the whole stack. Answers held for undo by a session that
// is being left are sent first.
func (a *App) setRoot(s Screen) tea.Cmd {
	var cmds []tea.Cmd
	if a.env.Client != nil {
		for _, q := range a.quizzes() {
			cmds = append(cmds, q.flush())
			if len(q.sending) > 0 {
				a.left = append(a.left, q)
			}
		}
	}
	a.stack = []Screen{s}
	a.resize(s)
	return tea.Batch(append(cmds, s.Init())...)
}

// quizOf returns the quiz a screen is running, or nil.
func quizOf(s Screen) *quizScreen {
	switch s := s.(type) {
	case *quizScreen:
		return s
	case *lessonScreen:
		return s.quiz
	}
	return nil
}

// quizzes lists the quizzes on the stack.
func (a *App) quizzes() []*quizScreen {
	var out []*quizScreen
	for _, s := range a.stack {
		if q := quizOf(s); q != nil {
			out = append(out, q)
		}
	}
	return out
}

func isSession(s Screen) bool {
	switch s.(type) {
	case *quizScreen, *lessonScreen:
		return true
	}
	return false
}

// submitted hands a submission's result to the quiz that made it, which may
// be covered by another screen or already left.
func (a *App) submitted(msg submitResultMsg) tea.Cmd {
	var cmd tea.Cmd
	for _, q := range append(a.quizzes(), a.left...) {
		if q.sending[msg.item] {
			_, cmd = q.Update(msg)
			break
		}
	}
	kept := a.left[:0]
	for _, q := range a.left {
		if len(q.sending) > 0 {
			kept = append(kept, q)
		}
	}
	a.left = kept
	return tea.Batch(cmd, a.broadcast(dataChangedMsg{}))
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
	a.lastSyncTry = time.Now()
	a.syncID++
	id, client := a.syncID, a.env.Client
	ch := make(chan tea.Msg, 128)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	a.syncCancel = cancel
	go func() {
		defer cancel()
		rep, err := a.env.Store.Sync(ctx, client, full, func(p store.Progress) {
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
		for _, r := range rep.Reasons {
			a.env.Log.Print("queued change ", r)
		}
		ch <- syncDoneMsg{id: id, rep: rep, err: err}
		close(ch)
	}()
	return tea.Batch(waitSync(ch, id), a.spin.Tick)
}

func waitSync(ch chan tea.Msg, id int) tea.Cmd {
	return func() tea.Msg {
		m, ok := <-ch
		if !ok {
			return nil
		}
		if _, done := m.(syncDoneMsg); !done {
			return syncBatch{id: id, m: m, ch: ch}
		}
		return m
	}
}

// syncBatch carries a progress message plus the channel to keep reading.
type syncBatch struct {
	id int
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
		// The header spinner animates only while syncing, so an idle app
		// isn't redrawn a dozen times a second. Other spinners' ticks
		// (sign-in, first sync) belong to the screen.
		if msg.ID != a.spin.ID() {
			break
		}
		if !a.syncing {
			return a, nil
		}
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
			time.Since(a.env.Store.LastSync()) > time.Duration(m)*time.Minute &&
			time.Since(a.lastSyncTry) > time.Duration(m)*time.Minute {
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
		if msg.id != a.syncID {
			return a, waitSync(msg.ch, msg.id)
		}
		if p, ok := msg.m.(syncProgressMsg); ok {
			a.syncProg = store.Progress(p)
		}
		ns, cmd := a.top().Update(msg.m)
		a.stack[len(a.stack)-1] = ns
		return a, tea.Batch(cmd, waitSync(msg.ch, msg.id))

	case syncDoneMsg:
		if msg.id != a.syncID {
			return a, nil
		}
		// Repeating the same warning every few minutes while offline is
		// noise; the header already says so.
		manual := a.syncManual
		announce := manual || a.syncErr == nil
		a.syncing, a.syncManual = false, false
		a.syncErr = msg.err
		cmds := []tea.Cmd{a.broadcast(msg), a.broadcast(dataChangedMsg{})}
		switch {
		case msg.err != nil && !announce:
		case errors.Is(msg.err, api.ErrUnauthorized):
			cmds = append(cmds, toast("Your API token was rejected. Run `sumi login` or log in again.", toastError))
		case msg.err != nil:
			cmds = append(cmds, toast("Sync failed — working offline. "+shortErr(msg.err), toastWarn))
		case msg.rep.Flushed > 0:
			cmds = append(cmds, toast(fmt.Sprintf("Delivered %s queued while offline", plural(msg.rep.Flushed, "change")), toastSuccess))
		}
		if msg.rep.Dropped > 0 {
			cmds = append(cmds, toast(fmt.Sprintf("WaniKani declined %s queued earlier (already reviewed, or no longer due); see the log", plural(msg.rep.Dropped, "change")), toastWarn))
		}
		// Say this once, not on every automatic sync.
		if n := msg.rep.Blocked; n > 0 && (manual || n != a.blocked) {
			cmds = append(cmds, toast(fmt.Sprintf("%s can't be sent: this API token lacks a permission; see the log", plural(n, "queued change")), toastWarn))
		}
		a.blocked = msg.rep.Blocked
		if _, ok := a.top().(*setupScreen); ok && msg.err == nil {
			cmds = append(cmds, a.setRoot(newDashboard(a.env)))
		}
		return a, tea.Batch(cmds...)

	case requestSyncMsg:
		if a.syncing {
			return a, toast("A sync is already running", toastInfo)
		}
		cmd := a.startSync(msg.full)
		a.syncManual = a.syncing
		return a, cmd

	case submitResultMsg:
		return a, a.submitted(msg)

	case navMsg:
		a.page = msg.page
		return a, a.setRoot(a.screenFor(msg.page))

	case openSubjectMsg:
		return a, a.pushScreen(newDetail(a.env, msg.id))

	case pushMsg:
		if isSession(msg.screen) {
			for _, s := range a.stack {
				if isSession(s) {
					return a, toast("Finish or end the current session first", toastInfo)
				}
			}
		}
		return a, a.pushScreen(msg.screen)

	case replaceMsg:
		i := len(a.stack) - 1
		if msg.from != nil {
			for i >= 0 && quizOf(a.stack[i]) != msg.from {
				i--
			}
			if i < 0 {
				return a, nil // the session was left
			}
		}
		a.stack[i] = msg.screen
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
		a.syncing, a.syncManual, a.syncErr = false, false, nil
		a.syncID++
		a.env.Client = nil
		a.left = nil
		a.page = PageDashboard
		done := toast("Signed out and local cache cleared", toastInfo)
		if err := errors.Join(config.DeleteToken(a.env.Paths), a.env.Store.Clear()); err != nil {
			a.env.Log.Printf("sign out: %v", err)
			done = toast("Signed out, but some local data couldn't be removed: "+shortErr(err), toastError)
		}
		return a, tea.Batch(a.setRoot(newLogin(a.env)), done)

	case loggedInMsg:
		return a, tea.Batch(a.setRoot(newSetup(a.env)), a.startSync(true))

	case quitMsg:
		return a, a.quit()

	case tea.KeyMsg:
		return a, a.keys(msg)
	}

	ns, cmd := a.top().Update(msg)
	a.stack[len(a.stack)-1] = ns
	return a, cmd
}

type toastExpireMsg struct{}

type clockMsg struct{}

type quitMsg struct{}

func (a *App) quit() tea.Cmd {
	a.Shutdown()
	return tea.Quit
}

// Shutdown saves everything still in memory. It also has to run when the
// program ends without a quit command, for example on SIGTERM; calling it
// twice is harmless.
func (a *App) Shutdown() {
	if a.syncCancel != nil {
		a.syncCancel()
	}
	// An answer held for undo is queued so it is sent on the next sync.
	for _, q := range append(a.quizzes(), a.left...) {
		q.persistPending()
	}
	if err := a.env.Store.SaveProgress(); err != nil {
		a.env.Log.Printf("saving on exit: %v", err)
	}
}

// displayVersion renders "1.2.0" as "v1.2.0" and leaves "dev+abc1234" alone.
func displayVersion(v string) string {
	v = strings.TrimPrefix(v, "v")
	if v != "" && v[0] >= '0' && v[0] <= '9' {
		return "v" + v
	}
	return v
}

func shortErr(err error) string {
	s := err.Error()
	if i := strings.LastIndex(s, ": "); i > 0 && len(s) > 80 {
		s = s[i+2:]
	}
	return truncate(s, 80)
}

// keys handles a key press. Keys that arrive together, as over a slow SSH
// connection, come as one message. A text field takes that as it is, but
// anything else needs them one by one.
func (a *App) keys(msg tea.KeyMsg) tea.Cmd {
	for !msg.Paste && len(msg.Runes) > 1 && !a.takesText() {
		first := msg
		first.Runes = msg.Runes[:1]
		cmd := a.key(first)
		if cmd != nil && !a.takesText() {
			// The key opened something; the rest might mean anything there.
			return cmd
		}
		msg.Runes = msg.Runes[1:]
		if cmd != nil {
			return tea.Batch(cmd, a.key(msg))
		}
	}
	return a.key(msg)
}

func (a *App) key(msg tea.KeyMsg) (cmd tea.Cmd) {
	if plain {
		_, cmd = a.simpleKey(msg)
	} else {
		_, cmd = a.handleKey(msg)
	}
	return cmd
}

// takesText reports whether typing goes into a text field.
func (a *App) takesText() bool {
	if a.palette != nil || a.cmdline != nil {
		return true
	}
	return a.confirm == nil && !a.help && a.top().Capturing()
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
				return a, func() tea.Msg { return requestSyncMsg{} }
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
	} else if msg.String() == "ctrl+k" && a.loggedIn() {
		// Navigating away from the first sync would leave an empty library.
		if _, setup := s.(*setupScreen); !setup {
			a.palette = newPalette(a, min(64, a.w-4))
			return a, nil
		}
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
	} else if a.env.Store.OnVacation() {
		b.WriteString("  " + sWarn.Render("On vacation") + "\n")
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
	right := sFaint.Render(displayVersion(a.env.Version))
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
