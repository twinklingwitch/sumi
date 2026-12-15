package ui

import (
	"html"
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var tagRe = regexp.MustCompile(`<(/?)(radical|kanji|vocabulary|reading|meaning|ja|b|strong|i|em)>`)

// renderMarkup converts WaniKani mnemonic markup into styled terminal text
// wrapped to width.
func renderMarkup(src string, width int) string {
	if src == "" {
		return ""
	}
	src = strings.ReplaceAll(src, "\r\n", "\n")
	styles := map[string]lipgloss.Style{
		"radical":    lipgloss.NewStyle().Background(cRadical).Foreground(cOnColor),
		"kanji":      lipgloss.NewStyle().Background(cKanji).Foreground(cOnColor),
		"vocabulary": lipgloss.NewStyle().Background(cVocab).Foreground(cOnColor),
		"reading":    lipgloss.NewStyle().Background(cHilite).Foreground(cText).Bold(true),
		"meaning":    lipgloss.NewStyle().Background(cHilite).Foreground(cText).Bold(true),
		"ja":         lipgloss.NewStyle().Foreground(cText),
		"b":          lipgloss.NewStyle().Foreground(cText).Bold(true),
		"strong":     lipgloss.NewStyle().Foreground(cText).Bold(true),
		"i":          lipgloss.NewStyle().Foreground(cText).Italic(true),
		"em":         lipgloss.NewStyle().Foreground(cText).Italic(true),
	}
	if plain {
		for k := range styles {
			styles[k] = lipgloss.NewStyle().Bold(true)
		}
		styles["radical"] = styles["radical"].Foreground(cRadical)
		styles["kanji"] = styles["kanji"].Foreground(cKanji)
		styles["vocabulary"] = styles["vocabulary"].Foreground(cVocab)
		styles["ja"] = lipgloss.NewStyle()
		styles["i"] = lipgloss.NewStyle().Italic(true)
		styles["em"] = styles["i"]
	}
	var out strings.Builder
	var stack []string
	last := 0
	emit := func(text string) {
		text = html.UnescapeString(text)
		if text == "" {
			return
		}
		st := sText
		if len(stack) > 0 {
			st = styles[stack[len(stack)-1]]
		}
		// Style word-by-word so wrapping can break between words while
		// keeping highlight backgrounds tight.
		parts := strings.Split(text, " ")
		for i, p := range parts {
			if i > 0 {
				out.WriteString(" ")
			}
			if p != "" {
				out.WriteString(st.Render(p))
			}
		}
	}
	for _, m := range tagRe.FindAllStringSubmatchIndex(src, -1) {
		emit(src[last:m[0]])
		closing := src[m[2]:m[3]] == "/"
		name := src[m[4]:m[5]]
		if closing {
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		} else {
			stack = append(stack, name)
		}
		last = m[1]
	}
	emit(src[last:])
	return wrap(out.String(), width)
}

// wrap word-wraps ANSI-styled text to width cells.
func wrap(s string, width int) string {
	if width <= 0 {
		return s
	}
	return ansi.Wrap(s, width, "")
}

// wrapPlain wraps and styles plain text.
func wrapPlain(s string, width int, st lipgloss.Style) string {
	var lines []string
	for _, para := range strings.Split(s, "\n") {
		lines = append(lines, st.Render(ansi.Wrap(para, width, "")))
	}
	return strings.Join(lines, "\n")
}
