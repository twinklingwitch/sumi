package ui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/store"
)

type searchScreen struct {
	env     *Env
	w, h    int
	input   textinput.Model
	results []store.SearchResult
	cursor  int
	offset  int
	filter  string // human-readable active filters
}

func newSearch(env *Env) *searchScreen {
	ti := textinput.New()
	ti.Prompt = "  "
	ti.Placeholder = "Search by kanji, meaning, reading or romaji   (try: lv:3  type:kanji  srs:apprentice)"
	ti.CharLimit = 120
	ti.Focus()
	s := &searchScreen{env: env, input: ti}
	s.run()
	return s
}

// setQuery replaces the query and reruns the search.
func (s *searchScreen) setQuery(q string) {
	s.input.SetValue(q)
	s.input.CursorEnd()
	s.run()
}

func (s *searchScreen) Init() tea.Cmd    { return textinput.Blink }
func (s *searchScreen) SetSize(w, h int) { s.w, s.h = w, h }
func (s *searchScreen) Title() string    { return "Search" }
func (s *searchScreen) Capturing() bool  { return s.input.Focused() }
func (s *searchScreen) FullScreen() bool { return false }
func (s *searchScreen) Keys() []key.Binding {
	if s.input.Focused() {
		return []key.Binding{
			key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑/↓", "select")),
			key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "unfocus")),
		}
	}
	return []key.Binding{
		key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑/↓", "select")),
		key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open")),
		key.NewBinding(key.WithKeys("i"), key.WithHelp("i", "edit query")),
	}
}

// parseQuery splits "lv:3-5 type:kanji srs:guru water" into filters + text.
func parseQuery(q string) (text string, f store.SearchFilter, srs string, desc []string) {
	var words []string
	for _, tok := range strings.Fields(q) {
		k, v, ok := strings.Cut(tok, ":")
		if !ok || v == "" {
			words = append(words, tok)
			continue
		}
		switch strings.ToLower(k) {
		case "lv", "level", "l":
			lo, hi, rng := strings.Cut(v, "-")
			a, err1 := strconv.Atoi(lo)
			b := a
			var err2 error
			if rng {
				b, err2 = strconv.Atoi(hi)
			}
			if err1 == nil && err2 == nil {
				f.MinLevel, f.MaxLevel = a, b
				desc = append(desc, "level "+v)
			}
		case "type", "t":
			if f.Types == nil {
				f.Types = map[string]bool{}
			}
			known := true
			for _, t := range strings.Split(v, ",") {
				switch strings.ToLower(t) {
				case "r", "rad", "radical", "radicals":
					f.Types[api.ObjectRadical] = true
				case "k", "kan", "kanji":
					f.Types[api.ObjectKanji] = true
				case "v", "voc", "vocab", "vocabulary":
					f.Types[api.ObjectVocabulary] = true
				default:
					known = false
				}
			}
			desc = append(desc, filterLabel("type", v, known))
		case "srs", "is":
			known := srsNames[strings.ToLower(v)]
			if known {
				srs = strings.ToLower(v)
			}
			desc = append(desc, filterLabel("srs", v, known))
		default:
			words = append(words, tok)
		}
	}
	return strings.Join(words, " "), f, srs, desc
}

// filterLabel describes a filter, or says that its value means nothing.
func filterLabel(kind, v string, known bool) string {
	if !known {
		return fmt.Sprintf("unknown %s “%s”", kind, v)
	}
	return kind + " " + v
}

// srsNames are the values srsMatches understands.
var srsNames = map[string]bool{
	"locked": true, "lesson": true, "lessons": true, "apprentice": true, "app": true, "guru": true, "master": true,
	"enlightened": true, "enl": true, "burned": true, "burn": true, "passed": true,
}

func srsMatches(want string, a *store.Assignment) bool {
	stage := -1
	if a != nil && a.UnlockedAt != nil {
		stage = a.SRSStage
	}
	switch want {
	case "locked":
		return stage < 0
	case "lesson", "lessons":
		return stage == 0
	case "apprentice", "app":
		return stage >= 1 && stage <= 4
	case "guru":
		return stage == 5 || stage == 6
	case "master":
		return stage == 7
	case "enlightened", "enl":
		return stage == 8
	case "burned", "burn":
		return stage == 9
	case "passed":
		return stage >= 5
	}
	return true
}

func (s *searchScreen) run() {
	text, f, srs, desc := parseQuery(s.input.Value())
	f.Limit = 500
	if srs != "" {
		f.Limit = 100000
	}
	res := s.env.Store.Search(text, f)
	if srs != "" {
		kept := res[:0]
		for _, r := range res {
			if srsMatches(srs, s.env.Store.Assignment(r.Subject.ID)) {
				kept = append(kept, r)
			}
		}
		res = kept
		if len(res) > 500 {
			res = res[:500]
		}
	}
	s.results = res
	s.filter = strings.Join(desc, " · ")
	s.cursor, s.offset = 0, 0
}

func (s *searchScreen) Update(msg tea.Msg) (Screen, tea.Cmd) {
	switch msg := msg.(type) {
	case dataChangedMsg:
		// A background sync mustn't move the selection.
		id, offset := 0, s.offset
		if s.cursor < len(s.results) {
			id = s.results[s.cursor].Subject.ID
		}
		s.run()
		for i, r := range s.results {
			if r.Subject.ID == id {
				s.cursor, s.offset = i, offset
				break
			}
		}
	case tea.KeyMsg:
		switch msg.String() {
		case "up", "ctrl+p":
			s.cursor = max(0, s.cursor-1)
			return s, nil
		case "down", "ctrl+n":
			s.cursor = max(0, min(len(s.results)-1, s.cursor+1))
			return s, nil
		case "pgdown":
			s.cursor = max(0, min(len(s.results)-1, s.cursor+10))
			return s, nil
		case "pgup":
			s.cursor = max(0, s.cursor-10)
			return s, nil
		case "enter":
			if s.cursor >= 0 && s.cursor < len(s.results) {
				return s, openSubject(s.results[s.cursor].Subject.ID)
			}
			return s, nil
		case "esc":
			if s.input.Focused() {
				s.input.Blur()
				return s, nil
			}
			return s, pop
		}
		if !s.input.Focused() {
			switch msg.String() {
			case "i", "/":
				return s, s.input.Focus()
			case "g":
				s.cursor = 0
			case "G":
				s.cursor = max(0, len(s.results)-1)
			case "ctrl+d":
				s.cursor = min(max(0, len(s.results)-1), s.cursor+s.h/2)
			case "ctrl+u":
				s.cursor = max(0, s.cursor-s.h/2)
			case "j":
				s.cursor = max(0, min(len(s.results)-1, s.cursor+1))
			case "k":
				s.cursor = max(0, s.cursor-1)
			}
			return s, nil
		}
		before := s.input.Value()
		var cmd tea.Cmd
		s.input, cmd = s.input.Update(msg)
		if s.input.Value() != before {
			s.run()
		}
		return s, cmd
	}
	return s, nil
}

func (s *searchScreen) View() string {
	if plain {
		return s.plainView()
	}
	w := s.w - 4
	border := cBorder
	if s.input.Focused() {
		border = cAccent
	}
	s.input.Width = w - 8
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(border).Width(w - 2).Render(sAccent.Render("⌕") + s.input.View())

	meta := sMuted.Render(plural(len(s.results), "result"))
	if len(s.results) >= 500 {
		meta = sMuted.Render("500+ results — refine your search")
	}
	if s.filter != "" {
		meta += sFaint.Render("  ·  ") + sAccent.Render(s.filter)
	}

	// Columns.
	cType, cChar, cRead, cLvl, cSrs := 6, 14, 18, 6, 15
	cMean := max(10, w-cType-cChar-cRead-cLvl-cSrs-4)
	head := sLabel.Render(padRight("TYPE", cType) + padRight("ITEM", cChar) + padRight("MEANING", cMean) + padRight("READING", cRead) + padRight("LV", cLvl) + "SRS")

	rows := max(1, s.h-8)
	if s.cursor < s.offset {
		s.offset = s.cursor
	}
	if s.cursor >= s.offset+rows {
		s.offset = s.cursor - rows + 1
	}
	var lines []string
	for i := s.offset; i < len(s.results) && i < s.offset+rows; i++ {
		sub := s.results[i].Subject
		a := s.env.Store.Assignment(sub.ID)
		stage := -1
		if a != nil && a.UnlockedAt != nil {
			stage = a.SRSStage
		}
		g := glyph(sub)
		sel := i == s.cursor
		typeCell := lipgloss.NewStyle().Foreground(typeColor(sub.Object)).Bold(true).Render(padRight(typeShort(sub.Object), cType))
		charCell := lipgloss.NewStyle().Foreground(cText).Bold(true).Render(padRight(g, cChar))
		meanCell := sText.Render(padRight(sub.PrimaryMeaning(), cMean))
		readCell := sMuted.Render(padRight(sub.PrimaryReading(), cRead))
		lvlCell := sMuted.Render(padRight(fmt.Sprint(sub.Level), cLvl))
		srsCell := lipgloss.NewStyle().Foreground(stageColor(stage)).Render(padRight(stageName(stage), cSrs))
		line := typeCell + charCell + meanCell + readCell + lvlCell + srsCell
		if sel {
			plain := padRight(typeShort(sub.Object), cType) + padRight(g, cChar) + padRight(sub.PrimaryMeaning(), cMean) +
				padRight(sub.PrimaryReading(), cRead) + padRight(fmt.Sprint(sub.Level), cLvl) + padRight(stageName(stage), cSrs)
			line = lipgloss.NewStyle().Background(cSurface).Foreground(cText).Bold(true).Render(plain)
			line = lipgloss.NewStyle().Foreground(cAccent).Render("▍") + line
		} else {
			line = " " + line
		}
		lines = append(lines, line)
	}
	if len(s.results) == 0 {
		lines = append(lines, "", sMuted.Render(" No matches. Try a meaning (“water”), kana (“みず”), romaji (“mizu”) or a kanji (“水”)."))
	}
	return lipgloss.NewStyle().Padding(1, 2, 0, 2).Render(box + "\n" + meta + "\n\n " + head + "\n" + strings.Join(lines, "\n"))
}
