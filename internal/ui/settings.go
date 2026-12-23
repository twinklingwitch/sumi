package ui

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/twinklingwitch/sumi/internal/config"
)

type setting struct {
	section string
	label   string
	desc    string
	value   func(s *config.Settings) string
	change  func(s *config.Settings, dir int) // dir = +1/-1
	action  func(env *Env) tea.Cmd
}

func cycle(cur string, opts []string, dir int) string {
	for i, o := range opts {
		if o == cur {
			return opts[(i+dir+len(opts))%len(opts)]
		}
	}
	return opts[0]
}

func human(s string) string {
	if s == "" {
		return "Any"
	}
	s = strings.ReplaceAll(s, "_", " ")
	return strings.ToUpper(s[:1]) + s[1:]
}

func boolSetting(section, label, desc string, get func(*config.Settings) *bool) setting {
	return setting{section: section, label: label, desc: desc,
		value:  func(s *config.Settings) string { return onOffLabel(*get(s)) },
		change: func(s *config.Settings, _ int) { b := get(s); *b = !*b }}
}

func onOffLabel(b bool) string {
	if b {
		return "On"
	}
	return "Off"
}

var settingsList = []setting{
	{section: "Study", label: "Lesson batch size", desc: "How many new items to learn before each lesson quiz.",
		value:  func(s *config.Settings) string { return fmt.Sprint(s.LessonBatchSize) },
		change: func(s *config.Settings, d int) { s.LessonBatchSize = max(1, min(20, s.LessonBatchSize+d)) }},
	{section: "Study", label: "Lesson order", desc: "Curriculum order follows WaniKani's sequence; shuffled options mix items up.",
		value: func(s *config.Settings) string { return human(s.LessonOrder) },
		change: func(s *config.Settings, d int) {
			s.LessonOrder = cycle(s.LessonOrder, []string{config.LessonOrderDefault, config.LessonOrderLevel, config.LessonOrderShuffle}, d)
		}},
	{section: "Study", label: "Review order", desc: "How the review queue is ordered before items enter the active window.",
		value: func(s *config.Settings) string { return human(s.ReviewOrder) },
		change: func(s *config.Settings, d int) {
			s.ReviewOrder = cycle(s.ReviewOrder, []string{config.OrderRandom, config.OrderLevelFirst, config.OrderSRSFirst, config.OrderTypeFirst, config.OrderOldestFirst}, d)
		}},
	{section: "Study", label: "Question order", desc: "Whether meaning or reading is asked first for each item.",
		value: func(s *config.Settings) string { return human(s.QuestionOrder) },
		change: func(s *config.Settings, d int) {
			s.QuestionOrder = cycle(s.QuestionOrder, []string{config.QuestionRandom, config.QuestionMeaning, config.QuestionReading}, d)
		}},
	boolSetting("Study", "Back-to-back", "Ask an item's meaning and reading consecutively.", func(s *config.Settings) *bool { return &s.BackToBack }),
	{section: "Study", label: "Active queue size", desc: "Number of items in rotation at once. Smaller windows repeat missed items sooner.",
		value: func(s *config.Settings) string { return fmt.Sprint(s.ActiveQueueSize) },
		change: func(s *config.Settings, d int) {
			step := 5
			if s.ActiveQueueSize < 10 || (s.ActiveQueueSize == 10 && d < 0) {
				step = 1
			}
			s.ActiveQueueSize = max(1, min(100, s.ActiveQueueSize+d*step))
		}},
	boolSetting("Study", "Show item info on mistakes", "Expand the item's details automatically after a wrong answer.", func(s *config.Settings) *bool { return &s.AutoExpandInfo }),
	boolSetting("Study", "Allow undo", "Take back an answer with u (or backspace) until you move to the next question, for typos.", func(s *config.Settings) *bool { return &s.AllowUndo }),
	boolSetting("Study", "SRS stage indicator", "Show the current SRS stage on the review card.", func(s *config.Settings) *bool { return &s.ShowSRSIndicator }),
	boolSetting("Audio", "Autoplay pronunciation", "Play vocabulary audio after a correct reading answer.", func(s *config.Settings) *bool { return &s.AutoplayAudio }),
	{section: "Audio", label: "Preferred voice", desc: "Choose which voice actor to prefer when several recordings exist.",
		value: func(s *config.Settings) string { return human(s.VoicePreference) },
		change: func(s *config.Settings, d int) {
			s.VoicePreference = cycle(s.VoicePreference, []string{"", "female", "male"}, d)
		}},
	{section: "Audio", label: "Audio player", desc: "Detected automatically (mpv, ffplay, mpg123, afplay or VLC). Override with \"audio_player\" in config.json.",
		value: func(s *config.Settings) string {
			if s.AudioPlayer != "" {
				return s.AudioPlayer
			}
			if argv, err := findPlayer(""); err == nil {
				return "Auto (" + argv[0] + ")"
			}
			return "None found"
		}},
	{section: "Display", label: "Theme", desc: "Auto follows your terminal background.",
		value: func(s *config.Settings) string { return human(s.Theme) },
		change: func(s *config.Settings, d int) {
			s.Theme = cycle(s.Theme, []string{config.ThemeAuto, config.ThemeDark, config.ThemeLight}, d)
			ApplyTheme(s.Theme)
		}},
	boolSetting("Display", "Render radical images", "Draw image-only radicals with block characters.", func(s *config.Settings) *bool { return &s.RenderRadicalArt }),
	boolSetting("Display", "Simple interface", "A plain, Unix-style interface (like mutt or newsboat). Takes effect the next time Sumi starts; --simple and --simple=false override it.", func(s *config.Settings) *bool { return &s.Simple }),
	boolSetting("Display", "Confirm before leaving sessions", "Ask before ending a review or lesson session early.", func(s *config.Settings) *bool { return &s.ConfirmQuit }),
	boolSetting("Sync", "Sync on startup", "Fetch changes from WaniKani when Sumi starts.", func(s *config.Settings) *bool { return &s.SyncOnStartup }),
	{section: "Sync", label: "Background sync", desc: "Refresh data periodically while Sumi is open.",
		value: func(s *config.Settings) string {
			if s.AutoSyncMinutes == 0 {
				return "Off"
			}
			return fmt.Sprintf("Every %d min", s.AutoSyncMinutes)
		},
		change: func(s *config.Settings, d int) {
			opts := []int{0, 5, 15, 30, 60}
			idx := 0
			for i, o := range opts {
				if o == s.AutoSyncMinutes {
					idx = i
				}
			}
			s.AutoSyncMinutes = opts[(idx+d+len(opts))%len(opts)]
		}},
	{section: "Account", label: "Sync now", desc: "Deliver queued changes and download changes.",
		action: func(*Env) tea.Cmd { return func() tea.Msg { return requestSyncMsg{} } }},
	{section: "Account", label: "Full resync", desc: "Discard sync cursors and re-download everything. Useful if data looks out of date.",
		action: func(*Env) tea.Cmd { return func() tea.Msg { return requestSyncMsg{full: true} } }},
	{section: "Account", label: "Sign out", desc: "Remove the stored API token and local cache from this machine.",
		action: confirmSignOut},
}

// confirmSignOut asks before signing out, saying what would be lost.
func confirmSignOut(env *Env) tea.Cmd {
	body := "Your API token and the local cache will be removed from this machine."
	if n := len(env.Store.Pending()); n > 0 {
		body += fmt.Sprintf(" %s not sent to WaniKani yet will be lost.", plural(n, "change"))
	}
	return func() tea.Msg {
		return confirmMsg{title: "Sign out?", body: body, yes: func() tea.Msg { return logoutMsg{} }, danger: true}
	}
}

// detectDark reports the terminal's own background, before any override.
var detectDark = sync.OnceValue(lipgloss.HasDarkBackground)

// ApplyTheme forces light/dark rendering or restores auto-detection.
func ApplyTheme(theme string) {
	dark := detectDark()
	switch theme {
	case config.ThemeDark:
		lipgloss.SetHasDarkBackground(true)
	case config.ThemeLight:
		lipgloss.SetHasDarkBackground(false)
	default:
		lipgloss.SetHasDarkBackground(dark)
	}
}

type settingsScreen struct {
	env    *Env
	w, h   int
	cursor int
	saved  time.Time
	err    error
}

func newSettings(env *Env) *settingsScreen { return &settingsScreen{env: env} }

func (s *settingsScreen) Init() tea.Cmd    { return nil }
func (s *settingsScreen) SetSize(w, h int) { s.w, s.h = w, h }
func (s *settingsScreen) Title() string    { return "Settings" }
func (s *settingsScreen) Capturing() bool  { return false }
func (s *settingsScreen) FullScreen() bool { return false }
func (s *settingsScreen) Keys() []key.Binding {
	return []key.Binding{
		key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑/↓", "select")),
		key.NewBinding(key.WithKeys("left", "right"), key.WithHelp("←/→", "change")),
		key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "toggle / run")),
	}
}

func (s *settingsScreen) Update(msg tea.Msg) (Screen, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	item := settingsList[s.cursor]
	dir := 0
	switch k.String() {
	case "up", "k":
		s.cursor = max(0, s.cursor-1)
	case "down", "j":
		s.cursor = min(len(settingsList)-1, s.cursor+1)
	case "g":
		s.cursor = 0
	case "G":
		s.cursor = len(settingsList) - 1
	case "right", "+", "=":
		dir = 1
	case "left", "-":
		dir = -1
	case "enter", " ":
		if item.action != nil {
			return s, item.action(s.env)
		}
		dir = 1
	}
	if dir != 0 && item.change != nil {
		item.change(s.env.Settings, dir)
		s.env.Settings.Validate()
		s.err = config.SaveSettings(s.env.Paths, *s.env.Settings)
		s.saved = time.Now()
	}
	return s, nil
}

func (s *settingsScreen) View() string {
	if plain {
		return s.plainView()
	}
	w := s.w - 4
	narrow := w < 90
	listW := min(64, w*3/5)
	if narrow {
		listW = min(64, w)
	}
	var rows []string
	curRow := 0
	section := ""
	for i, it := range settingsList {
		if it.section != section {
			if section != "" {
				rows = append(rows, "")
			}
			rows = append(rows, sectionTitle(it.section, listW))
			section = it.section
		}
		val := ""
		if it.value != nil {
			val = it.value(s.env.Settings)
		}
		if it.change != nil {
			val = "‹ " + val + " ›"
		} else if it.action != nil {
			val = "↵"
		}
		label := it.label
		if i == s.cursor {
			curRow = len(rows)
			line := padRight(" "+label, listW-lipgloss.Width(val)-2) + val + " "
			st := lipgloss.NewStyle().Background(cSurface).Foreground(cText).Bold(true)
			if it.section == "Account" && it.label == "Sign out" {
				st = st.Foreground(cDanger)
			}
			rows = append(rows, lipgloss.NewStyle().Foreground(cAccent).Render("▍")+st.Render(line))
		} else {
			lst := sText
			if it.section == "Account" && it.label == "Sign out" {
				lst = sDanger
			}
			rows = append(rows, "  "+lst.Render(padRight(label, listW-lipgloss.Width(val)-3))+sMuted.Render(val))
		}
	}

	// The list scrolls to keep the selected row on screen.
	visible := func(room int) string {
		room = max(1, room)
		view, _ := pScroll(rows, curRow-room+2, room)
		return strings.Join(view, "\n")
	}
	cur := settingsList[s.cursor]
	if narrow {
		foot := "\n" + sBold.Render(cur.label) + "\n" + wrapPlain(cur.desc, w, sMuted)
		if s.err != nil {
			foot += "\n" + sDanger.Render(truncate("Couldn't save: "+s.err.Error(), w))
		}
		return lipgloss.NewStyle().Padding(1, 2).Render(visible(s.h-2-lipgloss.Height(foot)) + "\n" + foot)
	}

	// Detail pane.
	paneW := w - listW - 4
	inner := paneW - 4
	detail := []string{sBold.Render(cur.label), wrapPlain(cur.desc, inner, sMuted), ""}
	if s.err != nil {
		detail = append(detail, sDanger.Render("Couldn't save: "+s.err.Error()))
	} else if !s.saved.IsZero() && time.Since(s.saved) < 3*time.Second {
		detail = append(detail, sSuccess.Render("✓ Saved"))
	}
	detail = append(detail, "", sectionTitle("Account", inner))
	env := s.env
	if u := env.Store.User(); u != nil {
		plan := u.Subscription.Type
		if plan == "" {
			plan = "free"
		}
		detail = append(detail,
			kv("User", sText.Render(u.Username), 14),
			kv("Level", sText.Render(fmt.Sprint(u.Level)), 14),
			kv("Plan", sText.Render(human(plan))+sMuted.Render(fmt.Sprintf(" · up to level %d", u.Subscription.MaxLevelGranted)), 14),
		)
	}
	src := string(env.TokenSrc)
	if env.Demo {
		src = "demo mode"
	}
	detail = append(detail, kv("Token", sText.Render(src), 14))
	detail = append(detail, "", sectionTitle("Local data", inner),
		kv("Subjects", sText.Render(fmt.Sprint(env.Store.SubjectCount())), 14),
		kv("Last sync", sText.Render(syncLabel(env.Store.LastSync())), 14),
		kv("Queued", sText.Render(fmt.Sprint(len(env.Store.Pending()))), 14),
		kv("Cache", sText.Render(ansi.Truncate(tildify(env.Paths.CacheDir), inner-15, "…")), 14),
		kv("Config", sText.Render(ansi.Truncate(tildify(env.Paths.SettingsFile()), inner-15, "…")), 14),
		kv("Log", sText.Render(ansi.Truncate(tildify(env.Paths.LogFile()), inner-15, "…")), 14),
	)
	if env.Client != nil {
		if rem, reset := env.Client.RateLimit(); rem >= 0 {
			detail = append(detail, kv("API budget", sText.Render(fmt.Sprintf("%d left", rem))+sMuted.Render(" · resets "+relTime(reset, time.Now())), 14))
		}
	}
	pane := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cBorder).Padding(0, 2).Width(paneW).Render(strings.Join(detail, "\n"))

	body := lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().Width(listW+2).Render(visible(s.h-2)), "  ", pane)
	return lipgloss.NewStyle().Padding(1, 2).Render(body)
}

func syncLabel(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	return relTime(t, time.Now()) + " · " + t.Local().Format("15:04")
}
