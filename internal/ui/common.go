package ui

import (
	"log"
	"os"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/config"
	"github.com/twinklingwitch/sumi/internal/store"
)

// Env is shared application context.
type Env struct {
	Store    *store.Store
	Client   *api.Client
	Paths    config.Paths
	Settings *config.Settings
	Log      *log.Logger
	Version  string
	Demo     bool
	TokenSrc config.TokenSource
	// NewClient builds an API client for a token (used by sign-in).
	NewClient func(token string) *api.Client

	assets *assets
}

func (e *Env) assetsClient(c *api.Client) {
	if e.assets != nil {
		e.assets.mu.Lock()
		e.assets.client = c
		e.assets.mu.Unlock()
	}
}

// tildify shortens paths under the home directory.
func tildify(p string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(p, home) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}

// Screen is a page of the application.
type Screen interface {
	Init() tea.Cmd
	Update(msg tea.Msg) (Screen, tea.Cmd)
	View() string
	SetSize(w, h int)
	Title() string
	Keys() []key.Binding
	// Capturing reports whether the screen is consuming text input, which
	// disables single-key global shortcuts.
	Capturing() bool
	// FullScreen hides the sidebar (used for study sessions).
	FullScreen() bool
}

// Page identifies top-level destinations.
type Page int

const (
	PageDashboard Page = iota
	PageLessons
	PageReviews
	PageLevels
	PageSearch
	PageStats
	PageSettings
)

var pageNames = map[Page]string{
	PageDashboard: "Dashboard",
	PageLessons:   "Lessons",
	PageReviews:   "Reviews",
	PageLevels:    "Levels",
	PageSearch:    "Search",
	PageStats:     "Statistics",
	PageSettings:  "Settings",
}

// ── Messages ─────────────────────────────────────────────────────────────

type navMsg struct{ page Page }

type openSubjectMsg struct{ id int }

type pushMsg struct{ screen Screen }

type popMsg struct{}

// replaceMsg swaps the top screen, or the one running the quiz from.
type replaceMsg struct {
	screen Screen
	from   *quizScreen
}

type dataChangedMsg struct{}

type requestSyncMsg struct{ full bool }

type toastKind int

const (
	toastInfo toastKind = iota
	toastSuccess
	toastWarn
	toastError
)

type toastMsg struct {
	text string
	kind toastKind
}

func toast(text string, kind toastKind) tea.Cmd {
	return func() tea.Msg { return toastMsg{text: text, kind: kind} }
}

func nav(p Page) tea.Cmd { return func() tea.Msg { return navMsg{p} } }

func push(s Screen) tea.Cmd { return func() tea.Msg { return pushMsg{s} } }

func pop() tea.Msg { return popMsg{} }

func openSubject(id int) tea.Cmd { return func() tea.Msg { return openSubjectMsg{id} } }

func changed() tea.Msg { return dataChangedMsg{} }

// ── Shared rendering ─────────────────────────────────────────────────────

// glyph renders a subject's characters for inline use. Image-only radicals
// fall back to their slug in brackets.
func glyph(s *store.Subject) string {
	if g := s.Glyph(); g != "" {
		return g
	}
	return "〔" + s.Slug + "〕"
}

// chip renders a subject as a compact colored tile.
func chip(s *store.Subject, selected bool) string {
	if plain {
		st := lipgloss.NewStyle().Foreground(typeColor(s.Object)).Bold(true)
		if selected {
			st = st.Reverse(true)
		}
		return st.Render(glyph(s))
	}
	st := lipgloss.NewStyle().Background(typeColor(s.Object)).Foreground(cOnColor).Padding(0, 1)
	if selected {
		st = st.Underline(true).Bold(true).Background(cAccentBg)
	}
	return st.Render(glyph(s))
}

// subjectLine renders "chip meaning reading" for lists.
func subjectLine(s *store.Subject, width int) string {
	left := chip(s, false) + " " + sText.Render(s.PrimaryMeaning())
	if r := s.PrimaryReading(); r != "" {
		left += " " + sMuted.Render(r)
	}
	return truncateStyled(left, width)
}

// truncateStyled cuts an ANSI-styled single line to width.
func truncateStyled(s string, width int) string {
	if lipgloss.Width(s) <= width {
		return s
	}
	return lipgloss.NewStyle().MaxWidth(width).Render(s)
}

// joinWrapped lays out pre-rendered chips across lines of the given width.
func joinWrapped(items []string, width int, sep string) string {
	var lines []string
	var cur strings.Builder
	cw := 0
	sw := lipgloss.Width(sep)
	for _, it := range items {
		iw := lipgloss.Width(it)
		if cw > 0 && cw+sw+iw > width {
			lines = append(lines, cur.String())
			cur.Reset()
			cw = 0
		}
		if cw > 0 {
			cur.WriteString(sep)
			cw += sw
		}
		cur.WriteString(it)
		cw += iw
	}
	if cw > 0 {
		lines = append(lines, cur.String())
	}
	return strings.Join(lines, "\n")
}

// bigGlyph renders the main subject block for reviews and lessons. When
// reveal is false an image-only radical never falls back to its name. Images
// are loaded by the screens' commands, not here: drawing must not start work.
func (e *Env) bigGlyph(s *store.Subject, width, height int, reveal bool) string {
	bg := typeColor(s.Object)
	box := lipgloss.NewStyle().Background(bg).Foreground(cOnColor).Width(width).Height(height).
		Align(lipgloss.Center, lipgloss.Center).Bold(true)
	if g := s.Glyph(); g != "" {
		// Letter-spacing makes short CJK words read larger.
		spaced := g
		if lipgloss.Width(g) <= 12 {
			spaced = strings.Join(strings.Split(g, ""), " ")
		}
		return box.Render(spaced)
	}
	// Image-only radical.
	if ci, ok := pickImage(s.CharacterImages); ok && e.Settings.RenderRadicalArt && e.assets != nil {
		if img, ok := e.assets.Image(ci.URL); ok {
			rows := max(4, min(height-1, 10))
			cols := rows * 2
			art := renderImage(img, cols, rows, cOnColor, bg)
			return box.Render(art)
		}
		if !e.assets.Failed(ci.URL) {
			return box.Render(sFaint.Background(bg).Render("loading…"))
		}
	}
	if !reveal {
		return box.Render("〔 image unavailable 〕")
	}
	return box.Render("〔 " + s.Slug + " 〕")
}
