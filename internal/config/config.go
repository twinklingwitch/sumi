// Package config manages Sumi's settings, credentials and on-disk layout.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Review ordering strategies.
const (
	OrderRandom        = "random"
	OrderLevelFirst    = "lower_levels_first"
	OrderSRSFirst      = "lowest_srs_first"
	OrderTypeFirst     = "radicals_first"
	OrderOldestFirst   = "oldest_first"
	QuestionRandom     = "random"
	QuestionMeaning    = "meaning_first"
	QuestionReading    = "reading_first"
	LessonOrderDefault = "ascending_level_then_subject"
	LessonOrderShuffle = "shuffled"
	LessonOrderLevel   = "ascending_level_then_shuffled"
	ThemeAuto          = "auto"
	ThemeDark          = "dark"
	ThemeLight         = "light"
)

// Settings are user-tunable preferences persisted to config.json.
type Settings struct {
	LessonBatchSize  int    `json:"lesson_batch_size"`
	LessonOrder      string `json:"lesson_order"`
	ReviewOrder      string `json:"review_order"`
	QuestionOrder    string `json:"question_order"`
	BackToBack       bool   `json:"back_to_back"`
	ActiveQueueSize  int    `json:"active_queue_size"`
	AutoplayAudio    bool   `json:"autoplay_audio"`
	AudioPlayer      string `json:"audio_player"`
	VoicePreference  string `json:"voice_preference"` // "", "male", "female"
	ShowSRSIndicator bool   `json:"show_srs_indicator"`
	AutoExpandInfo   bool   `json:"auto_expand_info_on_wrong"`
	RenderRadicalArt bool   `json:"render_radical_images"`
	SyncOnStartup    bool   `json:"sync_on_startup"`
	AutoSyncMinutes  int    `json:"auto_sync_minutes"`
	Theme            string `json:"theme"`
	ConfirmQuit      bool   `json:"confirm_quit_in_session"`
	Simple           bool   `json:"simple"`
	AllowUndo        bool   `json:"allow_undo"`
}

// Defaults returns the factory settings.
func Defaults() Settings {
	return Settings{
		LessonBatchSize:  5,
		LessonOrder:      LessonOrderDefault,
		ReviewOrder:      OrderRandom,
		QuestionOrder:    QuestionRandom,
		BackToBack:       false,
		ActiveQueueSize:  10,
		AutoplayAudio:    false,
		ShowSRSIndicator: true,
		AutoExpandInfo:   true,
		RenderRadicalArt: true,
		SyncOnStartup:    true,
		AutoSyncMinutes:  15,
		Theme:            ThemeAuto,
		ConfirmQuit:      true,
		AllowUndo:        true,
	}
}

// Validate clamps settings into supported ranges.
func (s *Settings) Validate() {
	d := Defaults()
	if s.LessonBatchSize < 1 || s.LessonBatchSize > 20 {
		s.LessonBatchSize = d.LessonBatchSize
	}
	if s.ActiveQueueSize < 1 || s.ActiveQueueSize > 100 {
		s.ActiveQueueSize = d.ActiveQueueSize
	}
	if s.AutoSyncMinutes < 0 || s.AutoSyncMinutes > 240 {
		s.AutoSyncMinutes = d.AutoSyncMinutes
	}
	oneOf := func(v *string, def string, opts ...string) {
		for _, o := range opts {
			if *v == o {
				return
			}
		}
		*v = def
	}
	oneOf(&s.LessonOrder, d.LessonOrder, LessonOrderDefault, LessonOrderLevel, LessonOrderShuffle)
	oneOf(&s.ReviewOrder, d.ReviewOrder, OrderRandom, OrderLevelFirst, OrderSRSFirst, OrderTypeFirst, OrderOldestFirst)
	oneOf(&s.QuestionOrder, d.QuestionOrder, QuestionRandom, QuestionMeaning, QuestionReading)
	oneOf(&s.Theme, d.Theme, ThemeAuto, ThemeDark, ThemeLight)
	oneOf(&s.VoicePreference, "", "", "male", "female")
}

// Paths describes where Sumi keeps its files.
type Paths struct {
	ConfigDir string
	CacheDir  string
	StateDir  string
}

// DefaultPaths resolves XDG-style directories, honouring SUMI_HOME.
func DefaultPaths() (Paths, error) {
	if home := os.Getenv("SUMI_HOME"); home != "" {
		return Paths{
			ConfigDir: filepath.Join(home, "config"),
			CacheDir:  filepath.Join(home, "cache"),
			StateDir:  filepath.Join(home, "state"),
		}, nil
	}
	cfg, err := os.UserConfigDir()
	if err != nil {
		return Paths{}, err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return Paths{}, err
	}
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return Paths{}, err
		}
		state = filepath.Join(home, ".local", "state")
	}
	return Paths{
		ConfigDir: filepath.Join(cfg, "sumi"),
		CacheDir:  filepath.Join(cache, "sumi"),
		StateDir:  filepath.Join(state, "sumi"),
	}, nil
}

// Ensure creates all directories.
func (p Paths) Ensure() error {
	for _, d := range []string{p.ConfigDir, p.CacheDir, p.StateDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	return nil
}

func (p Paths) settingsFile() string   { return filepath.Join(p.ConfigDir, "config.json") }
func (p Paths) credentialFile() string { return filepath.Join(p.ConfigDir, "credentials") }
func (p Paths) LogFile() string        { return filepath.Join(p.StateDir, "sumi.log") }
func (p Paths) DataDir() string        { return filepath.Join(p.CacheDir, "data") }
func (p Paths) AssetDir() string       { return filepath.Join(p.CacheDir, "assets") }
func (p Paths) SettingsFile() string   { return p.settingsFile() }
func (p Paths) CredentialFile() string { return p.credentialFile() }

// LoadSettings reads settings, falling back to defaults for missing keys.
func LoadSettings(p Paths) (Settings, error) {
	s := Defaults()
	data, err := os.ReadFile(p.settingsFile())
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return Defaults(), fmt.Errorf("%s: %w", p.settingsFile(), err)
	}
	s.Validate()
	return s, nil
}

// SaveSettings writes settings atomically.
func SaveSettings(p Paths, s Settings) error {
	s.Validate()
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	// A file with a typo in it was ignored on load. Keep it rather than
	// replacing hand-written settings with defaults.
	if old, err := os.ReadFile(p.settingsFile()); err == nil {
		var prev Settings
		if json.Unmarshal(old, &prev) != nil {
			if err := WriteFileAtomic(p.settingsFile()+".bak", old, 0o600); err != nil {
				return err
			}
		}
	}
	return WriteFileAtomic(p.settingsFile(), append(data, '\n'), 0o600)
}

// TokenSource names where the active token came from.
type TokenSource string

const (
	TokenFromFile TokenSource = "credentials file"
	TokenNone     TokenSource = "none"
)

var tokenEnvs = []string{"WANIKANI_API_TOKEN", "SUMI_TOKEN"}

func envSource(name string) TokenSource { return TokenSource("environment (" + name + ")") }

// EnvVar names the environment variable the token came from, if any.
func (t TokenSource) EnvVar() string {
	for _, name := range tokenEnvs {
		if t == envSource(name) {
			return name
		}
	}
	return ""
}

// LoadToken returns the API token from the environment or credentials file.
func LoadToken(p Paths) (string, TokenSource, error) {
	for _, env := range tokenEnvs {
		if t := strings.TrimSpace(os.Getenv(env)); t != "" {
			return t, envSource(env), nil
		}
	}
	data, err := os.ReadFile(p.credentialFile())
	if errors.Is(err, os.ErrNotExist) {
		return "", TokenNone, nil
	}
	if err != nil {
		return "", TokenNone, err
	}
	return strings.TrimSpace(string(data)), TokenFromFile, nil
}

// SaveToken stores the token with owner-only permissions.
func SaveToken(p Paths, token string) error {
	if err := os.MkdirAll(p.ConfigDir, 0o700); err != nil {
		return err
	}
	return WriteFileAtomic(p.credentialFile(), []byte(strings.TrimSpace(token)+"\n"), 0o600)
}

// DeleteToken removes stored credentials.
func DeleteToken(p Paths) error {
	err := os.Remove(p.credentialFile())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// ValidTokenShape performs a cheap local sanity check on a personal access
// token (WaniKani v2 tokens are UUIDs).
func ValidTokenShape(t string) bool {
	t = strings.TrimSpace(t)
	if len(t) != 36 {
		return false
	}
	for i, r := range t {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
				return false
			}
		}
	}
	return true
}

// WriteFileAtomic writes data to a temp file and renames it into place.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(perm); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
