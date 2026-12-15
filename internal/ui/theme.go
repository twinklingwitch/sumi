package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/twinklingwitch/sumi/internal/api"
)

type ac = lipgloss.AdaptiveColor

// Palette. Neutrals are warm "ink on paper"; the accent is vermilion (朱).
var (
	cAccent   = ac{Light: "#C23B22", Dark: "#F0603F"}
	cAccentBg = ac{Light: "#C23B22", Dark: "#D9482B"}
	cText     = ac{Light: "#24201C", Dark: "#ECE6DC"}
	cMuted    = ac{Light: "#6D665D", Dark: "#9A9288"}
	cFaint    = ac{Light: "#A39C92", Dark: "#5E5850"}
	cBorder   = ac{Light: "#D6CFC4", Dark: "#3A3530"}
	cSurface  = ac{Light: "#EFEAE2", Dark: "#2A2622"}
	cHilite   = ac{Light: "#E2DBCF", Dark: "#4A443D"}
	cOnColor  = lipgloss.Color("#FFFFFF")
	cSuccess  = ac{Light: "#1A7F37", Dark: "#4CC468"}
	cSuccessB = ac{Light: "#1A7F37", Dark: "#2E9E4F"}
	cDanger   = ac{Light: "#CF222E", Dark: "#F2575D"}
	cDangerB  = ac{Light: "#CF222E", Dark: "#D93A40"}
	cWarn     = ac{Light: "#9A6700", Dark: "#E3B341"}
	cWarnB    = ac{Light: "#9A6700", Dark: "#B88A1E"}

	cRadical    = ac{Light: "#0093DD", Dark: "#1AA6EE"}
	cKanji      = ac{Light: "#DD0093", Dark: "#EE2AA6"}
	cVocab      = ac{Light: "#8F2BC2", Dark: "#A54FD6"}
	cApprentice = ac{Light: "#DD0093", Dark: "#E3359E"}
	cGuru       = ac{Light: "#882D9E", Dark: "#9C46B3"}
	cMaster     = ac{Light: "#294DDB", Dark: "#4767E8"}
	cEnlight    = ac{Light: "#0093DD", Dark: "#1AA6EE"}
	cBurned     = ac{Light: "#57534E", Dark: "#7A746C"}
	cLocked     = ac{Light: "#C9C2B8", Dark: "#3F3A35"}
	cLesson     = ac{Light: "#A39C92", Dark: "#6B655D"}
)

// Styles.
var (
	sText    = lipgloss.NewStyle().Foreground(cText)
	sMuted   = lipgloss.NewStyle().Foreground(cMuted)
	sFaint   = lipgloss.NewStyle().Foreground(cFaint)
	sAccent  = lipgloss.NewStyle().Foreground(cAccent)
	sBold    = lipgloss.NewStyle().Foreground(cText).Bold(true)
	sSuccess = lipgloss.NewStyle().Foreground(cSuccess)
	sDanger  = lipgloss.NewStyle().Foreground(cDanger)
	sWarn    = lipgloss.NewStyle().Foreground(cWarn)
	sLabel   = lipgloss.NewStyle().Foreground(cMuted).Bold(true)
	sKey     = lipgloss.NewStyle().Foreground(cText).Bold(true)
	sTitle   = lipgloss.NewStyle().Foreground(cText).Bold(true)
	sSection = lipgloss.NewStyle().Foreground(cAccent).Bold(true)

	sPanel = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(cBorder).
		Padding(0, 2)
)

// typeColor returns the color associated with a subject kind.
func typeColor(object string) ac {
	switch object {
	case api.ObjectRadical:
		return cRadical
	case api.ObjectKanji:
		return cKanji
	default:
		return cVocab
	}
}

// typeName returns a human label for a subject kind.
func typeName(object string) string {
	switch object {
	case api.ObjectRadical:
		return "Radical"
	case api.ObjectKanji:
		return "Kanji"
	case api.ObjectKanaVocabulary:
		return "Kana Vocabulary"
	default:
		return "Vocabulary"
	}
}

// typePlural returns a plural heading for a subject kind.
func typePlural(object string) string {
	switch object {
	case api.ObjectRadical:
		return "Radicals"
	case api.ObjectKanji:
		return "Kanji"
	default:
		return "Vocabulary"
	}
}

func typeShort(object string) string {
	switch object {
	case api.ObjectRadical:
		return "RAD"
	case api.ObjectKanji:
		return "KAN"
	default:
		return "VOC"
	}
}

// stageName returns the SRS stage label.
func stageName(stage int) string {
	switch stage {
	case 0:
		return "Lesson"
	case 1, 2, 3, 4:
		return "Apprentice " + roman(stage)
	case 5, 6:
		return "Guru " + roman(stage-4)
	case 7:
		return "Master"
	case 8:
		return "Enlightened"
	case 9:
		return "Burned"
	}
	return "Locked"
}

// stageGroup returns the coarse SRS group label.
func stageGroup(stage int) string {
	switch {
	case stage < 0:
		return "Locked"
	case stage == 0:
		return "Lesson"
	case stage <= 4:
		return "Apprentice"
	case stage <= 6:
		return "Guru"
	case stage == 7:
		return "Master"
	case stage == 8:
		return "Enlightened"
	default:
		return "Burned"
	}
}

func stageColor(stage int) ac {
	switch {
	case stage < 0:
		return cLocked
	case stage == 0:
		return cLesson
	case stage <= 4:
		return cApprentice
	case stage <= 6:
		return cGuru
	case stage == 7:
		return cMaster
	case stage == 8:
		return cEnlight
	default:
		return cBurned
	}
}

func roman(n int) string {
	return []string{"", "I", "II", "III", "IV", "V"}[n]
}

// badge renders a compact colored label.
func badge(text string, bg lipgloss.TerminalColor) string {
	if plain {
		return sBold.Render("[" + text + "]")
	}
	return lipgloss.NewStyle().Background(bg).Foreground(cOnColor).Bold(true).Padding(0, 1).Render(text)
}

// typeBadge renders a subject-kind label.
func typeBadge(object string) string { return badge(typeShort(object), typeColor(object)) }

// kbd renders a key hint like "enter open".
func kbd(key, desc string) string {
	return sKey.Render(key) + " " + sMuted.Render(desc)
}

// hints joins key hints with separators.
func hints(items ...string) string {
	return strings.Join(items, sFaint.Render("  ·  "))
}

// progressBar renders a fixed-width bar.
func progressBar(width int, frac float64, fg lipgloss.TerminalColor) string {
	if plain {
		return pBar(width, frac)
	}
	if width < 1 {
		return ""
	}
	frac = math.Max(0, math.Min(1, frac))
	full := int(math.Round(frac * float64(width)))
	return lipgloss.NewStyle().Foreground(fg).Render(strings.Repeat("━", full)) +
		lipgloss.NewStyle().Foreground(cBorder).Render(strings.Repeat("━", width-full))
}

// stackedBar renders proportional colored segments.
func stackedBar(width int, values []int, colors []ac) string {
	total := 0
	for _, v := range values {
		total += v
	}
	if total == 0 || width < 1 {
		return lipgloss.NewStyle().Foreground(cBorder).Render(strings.Repeat("█", max(width, 0)))
	}
	var b strings.Builder
	used := 0
	acc := 0.0
	for i, v := range values {
		acc += float64(v) / float64(total) * float64(width)
		n := int(math.Round(acc)) - used
		if i == len(values)-1 {
			n = width - used
		}
		if n <= 0 {
			continue
		}
		used += n
		b.WriteString(lipgloss.NewStyle().Foreground(colors[i]).Render(strings.Repeat("█", n)))
	}
	return b.String()
}

var sparkRunes = []rune(" ▁▂▃▄▅▆▇█")

// barChart renders vertical bars of the given height with labels beneath.
func barChart(values []int, height, barWidth, gap int, color lipgloss.TerminalColor, labels []string) string {
	maxV := 0
	for _, v := range values {
		maxV = max(maxV, v)
	}
	rows := make([]string, 0, height+2)
	bar := lipgloss.NewStyle().Foreground(color)
	empty := lipgloss.NewStyle().Foreground(cBorder)
	// count row
	var cr strings.Builder
	for i, v := range values {
		label := ""
		if v > 0 {
			label = fmt.Sprint(v)
		}
		cr.WriteString(sMuted.Render(center(label, barWidth)))
		if i < len(values)-1 {
			cr.WriteString(strings.Repeat(" ", gap))
		}
	}
	rows = append(rows, cr.String())
	for row := height - 1; row >= 0; row-- {
		var b strings.Builder
		for i, v := range values {
			level := 0.0
			if maxV > 0 {
				level = float64(v) / float64(maxV) * float64(height)
			}
			cell := level - float64(row)
			switch {
			case cell >= 1:
				b.WriteString(bar.Render(strings.Repeat("█", barWidth)))
			case cell > 0:
				idx := int(math.Round(cell * 8))
				idx = max(1, min(idx, 8))
				b.WriteString(bar.Render(strings.Repeat(string(sparkRunes[idx]), barWidth)))
			case row == 0:
				b.WriteString(empty.Render(strings.Repeat("▁", barWidth)))
			default:
				b.WriteString(strings.Repeat(" ", barWidth))
			}
			if i < len(values)-1 {
				b.WriteString(strings.Repeat(" ", gap))
			}
		}
		rows = append(rows, b.String())
	}
	if labels != nil {
		total := len(values)*(barWidth+gap) - gap
		line := []rune(strings.Repeat(" ", total))
		next := 0
		for i := range values {
			if i >= len(labels) || labels[i] == "" {
				continue
			}
			x := i * (barWidth + gap)
			lr := []rune(labels[i])
			if x < next || x+len(lr) > total {
				continue
			}
			copy(line[x:], lr)
			next = x + len(lr) + 1
		}
		rows = append(rows, sFaint.Render(string(line)))
	}
	return strings.Join(rows, "\n")
}

func center(s string, w int) string {
	sw := lipgloss.Width(s)
	if sw >= w {
		return truncate(s, w)
	}
	left := (w - sw) / 2
	return strings.Repeat(" ", left) + s + strings.Repeat(" ", w-sw-left)
}

func padRight(s string, w int) string {
	sw := lipgloss.Width(s)
	if sw >= w {
		return truncate(s, w)
	}
	return s + strings.Repeat(" ", w-sw)
}

func padLeft(s string, w int) string {
	sw := lipgloss.Width(s)
	if sw >= w {
		return s
	}
	return strings.Repeat(" ", w-sw) + s
}

// truncate shortens plain text to w cells with an ellipsis.
func truncate(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	var b strings.Builder
	cur := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if cur+rw > w-1 {
			break
		}
		b.WriteRune(r)
		cur += rw
	}
	return b.String() + "…"
}

// humanDuration formats a duration compactly ("3d 4h", "12m").
func humanDuration(d time.Duration) string {
	if d < 0 {
		d = -d
	}
	switch {
	case d < time.Minute:
		return "<1m"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		h := int(d.Hours())
		m := int(d.Minutes()) % 60
		if m == 0 {
			return fmt.Sprintf("%dh", h)
		}
		return fmt.Sprintf("%dh %dm", h, m)
	default:
		days := int(d.Hours()) / 24
		h := int(d.Hours()) % 24
		if h == 0 || days >= 10 {
			return fmt.Sprintf("%dd", days)
		}
		return fmt.Sprintf("%dd %dh", days, h)
	}
}

// relTime formats t relative to now ("in 3h", "5m ago", "now").
func relTime(t, now time.Time) string {
	d := t.Sub(now)
	if d > -time.Minute && d < time.Minute {
		return "now"
	}
	if d > 0 {
		return "in " + humanDuration(d)
	}
	return humanDuration(d) + " ago"
}

func plural(n int, word string) string {
	if n == 1 || word == "kanji" {
		return fmt.Sprintf("%d %s", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func pct(f float64) string { return fmt.Sprintf("%.0f%%", f*100) }

// hrule renders a horizontal divider.
func hrule(w int) string {
	return lipgloss.NewStyle().Foreground(cBorder).Render(strings.Repeat("─", max(w, 0)))
}

// sectionTitle renders an uppercase section heading with a rule.
func sectionTitle(title string, w int) string {
	if plain {
		return pHeading(title)
	}
	t := sLabel.Render(strings.ToUpper(title))
	rest := w - lipgloss.Width(t) - 1
	if rest < 1 {
		return t
	}
	return t + " " + hrule(rest)
}

// kv renders a label/value pair with a fixed label width.
func kv(label string, value string, lw int) string {
	return sMuted.Render(padRight(label, lw)) + value
}
