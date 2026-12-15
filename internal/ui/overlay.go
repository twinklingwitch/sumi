package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// overlay composites fg on top of bg with its top-left corner at (x, y).
// Both are multi-line, ANSI-styled strings.
func overlay(bg, fg string, x, y int) string {
	bgLines := strings.Split(bg, "\n")
	fgLines := strings.Split(fg, "\n")
	for i, fl := range fgLines {
		row := y + i
		if row < 0 || row >= len(bgLines) {
			continue
		}
		bl := bgLines[row]
		bw := ansi.StringWidth(bl)
		if bw < x {
			bl += strings.Repeat(" ", x-bw)
			bw = x
		}
		fw := ansi.StringWidth(fl)
		left := ansi.Truncate(bl, x, "")
		right := ""
		if x+fw < bw {
			right = ansi.TruncateLeft(bl, x+fw, "")
		}
		bgLines[row] = left + "\x1b[0m" + fl + "\x1b[0m" + right
	}
	return strings.Join(bgLines, "\n")
}

// overlayCenter composites fg centered over bg of the given size.
func overlayCenter(bg, fg string, w, h int) string {
	fw, fh := lipgloss.Width(fg), lipgloss.Height(fg)
	return overlay(bg, fg, max(0, (w-fw)/2), max(0, (h-fh)/2))
}

// dim renders bg in faint text by stripping its styling.
func dim(bg string) string {
	lines := strings.Split(ansi.Strip(bg), "\n")
	for i, l := range lines {
		lines[i] = sFaint.Render(l)
	}
	return strings.Join(lines, "\n")
}

// modal renders a bordered dialog box.
func modal(title, body string, width int) string {
	inner := lipgloss.NewStyle().Width(width - 6)
	content := sTitle.Render(title) + "\n\n" + inner.Render(body)
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(cAccent).
		Padding(1, 2).
		Width(width).
		Render(content)
}
