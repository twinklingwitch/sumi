package ui

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"

	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/config"
	"github.com/twinklingwitch/sumi/internal/store"
)

// imageRetry is how long a failed image is left alone.
const imageRetry = time.Minute

// assets downloads and caches radical images and pronunciation audio.
type assets struct {
	dir    string
	client *api.Client

	mu      sync.Mutex
	images  map[string]image.Image
	failed  map[string]time.Time
	loading map[string]bool
}

func newAssets(dir string, c *api.Client) *assets {
	return &assets{dir: dir, client: c, images: map[string]image.Image{}, failed: map[string]time.Time{}, loading: map[string]bool{}}
}

type assetLoadedMsg struct{ url string }

func cacheName(url, ext string) string {
	h := sha1.Sum([]byte(url))
	return hex.EncodeToString(h[:10]) + ext
}

func (a *assets) fetch(ctx context.Context, url, ext string) (string, error) {
	path := filepath.Join(a.dir, cacheName(url, ext))
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	a.mu.Lock()
	client := a.client
	a.mu.Unlock()
	data, err := client.Download(ctx, url)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(a.dir, 0o700); err != nil {
		return "", err
	}
	// Atomically, or an interrupted download is taken for a cached file.
	if err := config.WriteFileAtomic(path, data, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// pickImage chooses the best renderable character image.
func pickImage(imgs []api.CharacterImage) (api.CharacterImage, bool) {
	var best api.CharacterImage
	bestScore := -1
	for _, im := range imgs {
		score := -1
		switch im.ContentType {
		case "image/svg+xml":
			var meta struct {
				InlineStyles bool `json:"inline_styles"`
			}
			_ = json.Unmarshal(im.Metadata, &meta)
			score = 10
			if meta.InlineStyles {
				score = 20
			}
		case "image/png":
			var meta struct {
				Dimensions string `json:"dimensions"`
			}
			_ = json.Unmarshal(im.Metadata, &meta)
			score = 5
			if strings.HasPrefix(meta.Dimensions, "256") || strings.HasPrefix(meta.Dimensions, "128") {
				score = 15
			}
		}
		if score > bestScore {
			best, bestScore = im, score
		}
	}
	return best, bestScore >= 0
}

// Image returns a decoded image if it is cached in memory.
func (a *assets) Image(url string) (image.Image, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	img, ok := a.images[url]
	return img, ok
}

// Failed reports whether loading url failed.
func (a *assets) Failed(url string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, ok := a.failed[url]
	return ok
}

// Load returns a command that fetches and decodes an image, or nil if it
// is already available or in flight.
func (a *assets) Load(ci api.CharacterImage) tea.Cmd {
	a.mu.Lock()
	if _, ok := a.images[ci.URL]; ok || a.loading[ci.URL] || time.Since(a.failed[ci.URL]) < imageRetry {
		a.mu.Unlock()
		return nil
	}
	a.loading[ci.URL] = true
	a.mu.Unlock()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		img, err := a.decode(ctx, ci)
		a.mu.Lock()
		delete(a.loading, ci.URL)
		if err != nil {
			a.failed[ci.URL] = time.Now()
		} else {
			delete(a.failed, ci.URL)
			a.images[ci.URL] = img
		}
		a.mu.Unlock()
		return assetLoadedMsg{url: ci.URL}
	}
}

func (a *assets) decode(ctx context.Context, ci api.CharacterImage) (image.Image, error) {
	ext := ".png"
	if ci.ContentType == "image/svg+xml" {
		ext = ".svg"
	}
	path, err := a.fetch(ctx, ci.URL, ext)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if ext == ".png" {
		img, _, err := image.Decode(bytes.NewReader(data))
		return img, err
	}
	icon, err := oksvg.ReadIconStream(bytes.NewReader(data), oksvg.IgnoreErrorMode)
	if err != nil {
		return nil, err
	}
	const size = 256
	icon.SetTarget(0, 0, size, size)
	rgba := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(rgba, rgba.Bounds(), image.Transparent, image.Point{}, draw.Src)
	scanner := rasterx.NewScannerGV(size, size, rgba, rgba.Bounds())
	icon.Draw(rasterx.NewDasher(size, size, scanner), 1)
	return rgba, nil
}

// renderImage draws an image with half-block characters, cols×rows cells.
func renderImage(img image.Image, cols, rows int, fg, bg lipgloss.TerminalColor) string {
	b := img.Bounds()
	// ink coverage for a pixel rectangle
	cover := func(x0, y0, x1, y1 int) float64 {
		total, ink := 0.0, 0.0
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				r, g, bl, al := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
				alpha := float64(al) / 0xffff
				lum := (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(bl)) / 0xffff
				if alpha > 0 {
					lum /= alpha
				}
				ink += alpha * (1 - min(lum, 1))
				total++
			}
		}
		if total == 0 {
			return 0
		}
		return ink / total
	}
	w, h := b.Dx(), b.Dy()
	px := func(cx, cy int) bool { // cy in half-rows
		x0, x1 := cx*w/cols, (cx+1)*w/cols
		y0, y1 := cy*h/(rows*2), (cy+1)*h/(rows*2)
		if x1 <= x0 {
			x1 = x0 + 1
		}
		if y1 <= y0 {
			y1 = y0 + 1
		}
		return cover(x0, y0, x1, y1) > 0.28
	}
	on := lipgloss.NewStyle().Foreground(fg).Background(bg)
	var out strings.Builder
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			top, bot := px(c, r*2), px(c, r*2+1)
			switch {
			case top && bot:
				out.WriteString(on.Render("█"))
			case top:
				out.WriteString(on.Render("▀"))
			case bot:
				out.WriteString(on.Render("▄"))
			default:
				out.WriteString(on.Render(" "))
			}
		}
		if r < rows-1 {
			out.WriteByte('\n')
		}
	}
	return out.String()
}

// ── Audio ────────────────────────────────────────────────────────────────

type audioDoneMsg struct{ err error }

// pickAudio chooses a pronunciation recording honouring voice preference.
func pickAudio(sub *store.Subject, voice string) (api.PronunciationAudio, bool) {
	var best api.PronunciationAudio
	bestScore := -1
	for _, a := range sub.PronunciationAudios {
		score := 0
		if a.ContentType == "audio/mpeg" {
			score += 2
		}
		if voice != "" && a.Metadata.Gender == voice {
			score += 4
		}
		if a.Metadata.Pronunciation == sub.PrimaryReading() {
			score++
		}
		if score > bestScore {
			best, bestScore = a, score
		}
	}
	return best, bestScore >= 0
}

var errNoPlayer = errors.New("no audio player found (install mpv, ffplay or mpg123)")

func findPlayer(preferred string) ([]string, error) {
	candidates := [][]string{
		{"mpv", "--no-video", "--really-quiet"},
		{"ffplay", "-nodisp", "-autoexit", "-loglevel", "quiet"},
		{"mpg123", "-q"},
		{"afplay"},
		{"cvlc", "--play-and-exit", "--quiet"},
	}
	if parts := strings.Fields(preferred); len(parts) > 0 {
		if _, err := exec.LookPath(parts[0]); err == nil {
			return parts, nil
		}
		return nil, fmt.Errorf("audio player %q not found", parts[0])
	}
	for _, c := range candidates {
		if _, err := exec.LookPath(c[0]); err == nil {
			return c, nil
		}
	}
	return nil, errNoPlayer
}

// playAudio downloads (with caching) and plays a recording.
func (a *assets) playAudio(au api.PronunciationAudio, player string) tea.Cmd {
	return func() tea.Msg {
		argv, err := findPlayer(player)
		if err != nil {
			return audioDoneMsg{err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		ext := ".mp3"
		if strings.Contains(au.ContentType, "ogg") {
			ext = ".ogg"
		}
		path, err := a.fetch(ctx, au.URL, ext)
		if err != nil {
			return audioDoneMsg{err}
		}
		cmd := exec.CommandContext(ctx, argv[0], append(argv[1:], path)...)
		cmd.Stdout, cmd.Stderr, cmd.Stdin = nil, nil, nil
		return audioDoneMsg{cmd.Run()}
	}
}

// openURL opens a link in the system browser.
func openURL(url string) tea.Cmd {
	return func() tea.Msg {
		var cmd *exec.Cmd
		switch runtime.GOOS {
		case "darwin":
			cmd = exec.Command("open", url)
		case "windows":
			cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
		default:
			cmd = exec.Command("xdg-open", url)
		}
		if err := cmd.Start(); err != nil {
			return toastMsg{text: "Couldn't open browser: " + url, kind: toastError}
		}
		go func() { _ = cmd.Wait() }()
		return toastMsg{text: "Opened in browser", kind: toastInfo}
	}
}
