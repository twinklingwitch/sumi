package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/config"
	"github.com/twinklingwitch/sumi/internal/store"
)

const tokenURL = "https://www.wanikani.com/settings/personal_access_tokens"

// logo renders the wordmark.
func logo() string {
	mark := lipgloss.NewStyle().Background(cAccentBg).Foreground(cOnColor).Bold(true).Padding(1, 3).Render("墨")
	name := sTitle.Render("S U M I") + "\n" + sMuted.Render("WaniKani, in your terminal")
	return lipgloss.JoinHorizontal(lipgloss.Center, mark, "   ", name)
}

// ── Login ────────────────────────────────────────────────────────────────

type loginScreen struct {
	env     *Env
	w, h    int
	input   textinput.Model
	spin    spinner.Model
	busy    bool
	err     string
	welcome string
}

type loginResultMsg struct {
	user  *api.User
	token string
	err   error
}

func newLogin(env *Env) *loginScreen {
	ti := textinput.New()
	ti.Placeholder = "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
	ti.EchoMode = textinput.EchoPassword
	ti.EchoCharacter = '•'
	ti.CharLimit = 64
	ti.Width = 40
	ti.Prompt = ""
	ti.Focus()
	return &loginScreen{env: env, input: ti, spin: spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(sAccent))}
}

func (l *loginScreen) Init() tea.Cmd    { return textinput.Blink }
func (l *loginScreen) SetSize(w, h int) { l.w, l.h = w, h }
func (l *loginScreen) Title() string    { return "Sign in" }
func (l *loginScreen) Capturing() bool  { return true }
func (l *loginScreen) FullScreen() bool { return true }
func (l *loginScreen) Keys() []key.Binding {
	return []key.Binding{
		key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "connect")),
		key.NewBinding(key.WithKeys("ctrl+o"), key.WithHelp("ctrl+o", "open token page")),
		key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit")),
	}
}

func (l *loginScreen) Update(msg tea.Msg) (Screen, tea.Cmd) {
	switch msg := msg.(type) {
	case spinner.TickMsg:
		if !l.busy {
			return l, nil
		}
		var cmd tea.Cmd
		l.spin, cmd = l.spin.Update(msg)
		return l, cmd
	case loginResultMsg:
		l.busy = false
		if msg.err != nil {
			switch {
			case errors.Is(msg.err, api.ErrUnauthorized):
				l.err = "WaniKani rejected this token. Check that you copied all of it."
			default:
				l.err = "Couldn't reach WaniKani: " + shortErr(msg.err)
			}
			return l, nil
		}
		if !l.env.Demo {
			if err := config.SaveToken(l.env.Paths, msg.token); err != nil {
				l.err = "Couldn't save credentials: " + err.Error()
				return l, nil
			}
		}
		l.env.TokenSrc = config.TokenFromFile
		return l, func() tea.Msg { return loggedInMsg{} }
	case tea.KeyMsg:
		if l.busy {
			return l, nil
		}
		switch msg.String() {
		case "ctrl+o":
			return l, openURL(tokenURL)
		case "enter":
			tok := strings.TrimSpace(l.input.Value())
			if tok == "" {
				l.err = "Paste your personal access token first."
				return l, nil
			}
			if !config.ValidTokenShape(tok) {
				l.err = "That doesn't look like a WaniKani v2 token (expected a 36-character UUID)."
				return l, nil
			}
			l.err = ""
			l.busy = true
			client := l.env.NewClient(tok)
			l.env.Client = client
			l.env.assetsClient(client)
			return l, tea.Batch(l.spin.Tick, func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				u, err := client.User(ctx)
				if err != nil {
					return loginResultMsg{err: err}
				}
				return loginResultMsg{user: &u.Data, token: tok}
			})
		}
	}
	var cmd tea.Cmd
	l.input, cmd = l.input.Update(msg)
	return l, cmd
}

func (l *loginScreen) View() string {
	if plain {
		return l.plainView()
	}
	w := min(72, l.w-4)
	step := func(n, text string) string {
		return sAccent.Render(n) + "  " + text
	}
	indent := lipgloss.NewStyle().PaddingLeft(3).Width(w)
	perms := indent.Render(sMuted.Render("reviews:create · assignments:start · study_materials:create · study_materials:update"))
	link := indent.Render(sAccent.Underline(true).Render(tokenURL))
	field := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cAccent).Padding(0, 1).Width(w - 6).Render(l.input.View())
	status := ""
	switch {
	case l.busy:
		status = l.spin.View() + " " + sMuted.Render("Verifying token with WaniKani…")
	case l.err != "":
		status = sDanger.Render("✕ " + l.err)
	}
	body := strings.Join([]string{
		logo(),
		"",
		sTitle.Render("Connect your WaniKani account"),
		"",
		step("1", sText.Render("Open your API token page")+sFaint.Render("  ctrl+o opens it")),
		link,
		step("2", sText.Render("Generate a token. For full functionality, grant:")),
		perms,
		step("3", sText.Render("Paste it below and press enter")),
		"",
		field,
		status,
		"",
		sFaint.Render(fmt.Sprintf("Stored with owner-only permissions in %s", tildify(l.env.Paths.CredentialFile()))),
		sFaint.Render("Unofficial client · not affiliated with Tofugu LLC or WaniKani"),
	}, "\n")
	card := lipgloss.NewStyle().Width(w).Render(body)
	return lipgloss.Place(l.w, l.h, lipgloss.Center, lipgloss.Center, card)
}

// ── Setup (first sync) ───────────────────────────────────────────────────

type setupScreen struct {
	env    *Env
	w, h   int
	spin   spinner.Model
	bar    progress.Model
	stage  string
	done   map[string]bool
	counts map[string][2]int
	err    error
}

var setupStages = []string{"Account", "Subjects", "Assignments", "Review statistics", "Study materials", "Level history", "Saving"}

func newSetup(env *Env) *setupScreen {
	return &setupScreen{
		env:    env,
		spin:   spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(sAccent)),
		bar:    progress.New(progress.WithSolidFill(string(lipgloss.Color("#D9482B"))), progress.WithoutPercentage()),
		done:   map[string]bool{},
		counts: map[string][2]int{},
		stage:  "Connecting",
	}
}

func (s *setupScreen) Init() tea.Cmd    { return s.spin.Tick }
func (s *setupScreen) SetSize(w, h int) { s.w, s.h = w, h }
func (s *setupScreen) Title() string    { return "Setting up" }
func (s *setupScreen) Capturing() bool  { return true }
func (s *setupScreen) FullScreen() bool { return true }
func (s *setupScreen) Keys() []key.Binding {
	if s.err != nil {
		return []key.Binding{
			key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "retry")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "sign out")),
			key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit")),
		}
	}
	return []key.Binding{key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit"))}
}

func (s *setupScreen) Update(msg tea.Msg) (Screen, tea.Cmd) {
	switch msg := msg.(type) {
	case spinner.TickMsg:
		var cmd tea.Cmd
		s.spin, cmd = s.spin.Update(msg)
		return s, cmd
	case syncProgressMsg:
		p := store.Progress(msg)
		if p.Stage != s.stage {
			for _, st := range setupStages {
				if st == p.Stage {
					break
				}
				s.done[st] = true
			}
		}
		s.stage = p.Stage
		if p.Total > 0 {
			s.counts[p.Stage] = [2]int{p.Done, p.Total}
		}
	case syncDoneMsg:
		s.err = msg.err
	case tea.KeyMsg:
		if s.err != nil {
			switch msg.String() {
			case "enter":
				s.err = nil
				s.done = map[string]bool{}
				return s, func() tea.Msg { return requestSyncMsg{full: true} }
			case "esc":
				return s, func() tea.Msg { return logoutMsg{} }
			}
		}
	}
	return s, nil
}

func (s *setupScreen) View() string {
	if plain {
		return s.plainView()
	}
	w := min(60, s.w-4)
	var rows []string
	for _, st := range setupStages {
		icon := sFaint.Render("○")
		label := sMuted.Render(st)
		extra := ""
		switch {
		case s.done[st]:
			icon, label = sSuccess.Render("✓"), sText.Render(st)
		case st == s.stage && s.err == nil:
			icon, label = s.spin.View(), sBold.Render(st)
		case st == s.stage && s.err != nil:
			icon, label = sDanger.Render("✕"), sDanger.Render(st)
		}
		if c, ok := s.counts[st]; ok {
			extra = sMuted.Render(fmt.Sprintf("%d / %d", c[0], c[1]))
		}
		gap := w - 4 - lipgloss.Width(label) - lipgloss.Width(extra)
		rows = append(rows, icon+"  "+label+strings.Repeat(" ", max(1, gap))+extra)
	}
	frac := 0.0
	for _, st := range setupStages {
		if s.done[st] {
			frac += 1.0 / float64(len(setupStages))
		}
	}
	if c, ok := s.counts[s.stage]; ok && c[1] > 0 {
		frac += float64(c[0]) / float64(c[1]) / float64(len(setupStages))
	}
	s.bar.Width = w
	body := []string{
		logo(), "",
		sTitle.Render("Building your local library"),
		sMuted.Render("First sync downloads the full curriculum so Sumi stays fast and works offline."),
		"",
		strings.Join(rows, "\n"),
		"",
		s.bar.ViewAs(frac),
	}
	if s.err != nil {
		body = append(body, "", sDanger.Render(wrap("Sync failed: "+s.err.Error(), w)))
	}
	return lipgloss.Place(s.w, s.h, lipgloss.Center, lipgloss.Center, lipgloss.NewStyle().Width(w).Render(strings.Join(body, "\n")))
}
