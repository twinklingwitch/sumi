package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/session"
	"github.com/twinklingwitch/sumi/internal/store"
)

type editMode int

const (
	editNone editMode = iota
	editSynonym
	editMeaningNote
	editReadingNote
	editRemoveSynonym
)

type noteSavedMsg struct{ err error }

type detailScreen struct {
	env     *Env
	w, h    int
	id      int
	scroll  int
	related []int
	relIdx  int
	edit    editMode
	input   textinput.Model
}

var detailKeys = struct {
	Scroll, Related, Open, Synonym, Remove, Note, RNote, Audio, Web key.Binding
}{
	Scroll:  key.NewBinding(key.WithKeys("up", "down", "k", "j", "pgup", "pgdown"), key.WithHelp("↑/↓", "scroll")),
	Related: key.NewBinding(key.WithKeys("tab", "shift+tab"), key.WithHelp("tab", "select related")),
	Open:    key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open related")),
	Synonym: key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "add synonym")),
	Remove:  key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "remove synonym")),
	Note:    key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "meaning note")),
	RNote:   key.NewBinding(key.WithKeys("N"), key.WithHelp("N", "reading note")),
	Audio:   key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "audio")),
	Web:     key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "open on web")),
}

func newDetail(env *Env, id int) *detailScreen {
	ti := textinput.New()
	ti.CharLimit = 500
	d := &detailScreen{env: env, id: id, input: ti, relIdx: -1}
	d.computeRelated()
	return d
}

func (d *detailScreen) sub() *store.Subject { return d.env.Store.Subject(d.id) }

func (d *detailScreen) computeRelated() {
	s := d.sub()
	if s == nil {
		return
	}
	d.related = nil
	for _, ids := range [][]int{s.ComponentSubjectIDs, s.AmalgamationSubjectIDs, s.VisuallySimilarIDs} {
		for _, rs := range d.env.Store.Subjects(ids) {
			d.related = append(d.related, rs.ID)
		}
	}
}

func (d *detailScreen) Init() tea.Cmd {
	if s := d.sub(); s != nil && s.Characters == nil && d.env.assets != nil {
		if ci, ok := pickImage(s.CharacterImages); ok {
			return d.env.assets.Load(ci)
		}
	}
	return nil
}
func (d *detailScreen) SetSize(w, h int) { d.w, d.h = w, h }
func (d *detailScreen) Capturing() bool  { return d.edit != editNone }
func (d *detailScreen) FullScreen() bool { return false }
func (d *detailScreen) Title() string {
	if s := d.sub(); s != nil {
		return glyph(s)
	}
	return "Item"
}

func (d *detailScreen) Keys() []key.Binding {
	if d.edit != editNone {
		return []key.Binding{
			key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "save")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		}
	}
	ks := []key.Binding{detailKeys.Scroll}
	if len(d.related) > 0 {
		ks = append(ks, detailKeys.Related, detailKeys.Open)
	}
	ks = append(ks, detailKeys.Synonym, detailKeys.Remove, detailKeys.Note)
	if s := d.sub(); s != nil && len(s.Readings) > 0 {
		ks = append(ks, detailKeys.RNote)
	}
	if s := d.sub(); s != nil && len(s.PronunciationAudios) > 0 {
		ks = append(ks, detailKeys.Audio)
	}
	return append(ks, detailKeys.Web, globalKeys.Back)
}

func (d *detailScreen) beginEdit(m editMode, value, placeholder string) tea.Cmd {
	d.edit = m
	d.input.SetValue(value)
	d.input.Placeholder = placeholder
	d.input.CursorEnd()
	return d.input.Focus()
}

func (d *detailScreen) saveNote(meaning bool, text string) tea.Cmd {
	env, client, id := d.env, d.env.Client, d.id
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		in := api.StudyMaterialInput{}
		t := text
		if meaning {
			in.MeaningNote = &t
		} else {
			in.ReadingNote = &t
		}
		var res *api.Resource[api.StudyMaterial]
		var err error
		if m := env.Store.StudyMaterial(id); m != nil {
			in.MeaningSynonyms = m.MeaningSynonyms
			if in.MeaningSynonyms == nil {
				in.MeaningSynonyms = []string{}
			}
			res, err = client.UpdateStudyMaterial(ctx, m.ID, in)
		} else {
			in.SubjectID = id
			in.MeaningSynonyms = []string{}
			res, err = client.CreateStudyMaterial(ctx, in)
		}
		if err == nil {
			env.Store.PutStudyMaterial(*res)
			_ = env.Store.SaveProgress()
		}
		return noteSavedMsg{err}
	}
}

func (d *detailScreen) Update(msg tea.Msg) (Screen, tea.Cmd) {
	switch msg := msg.(type) {
	case synonymSavedMsg:
		if msg.err != nil {
			return d, toast("Couldn't update synonyms: "+shortErr(msg.err), toastError)
		}
		if msg.synonym == "" {
			return d, toast("Synonym removed", toastSuccess)
		}
		return d, toast(fmt.Sprintf("Added “%s” as a synonym", msg.synonym), toastSuccess)
	case noteSavedMsg:
		if msg.err != nil {
			return d, toast("Couldn't save note: "+shortErr(msg.err), toastError)
		}
		return d, toast("Note saved", toastSuccess)
	case audioDoneMsg:
		if msg.err != nil {
			return d, toast(msg.err.Error(), toastWarn)
		}
	case tea.KeyMsg:
		if d.edit != editNone {
			return d.updateEdit(msg)
		}
		s := d.sub()
		if s == nil {
			return d, nil
		}
		switch msg.String() {
		case "down", "j":
			d.scroll++
		case "up", "k":
			d.scroll = max(0, d.scroll-1)
		case "pgdown", " ":
			d.scroll += d.h / 2
		case "pgup":
			d.scroll = max(0, d.scroll-d.h/2)
		case "tab":
			if len(d.related) > 0 {
				d.relIdx = (d.relIdx + 1) % len(d.related)
			}
		case "shift+tab":
			if len(d.related) > 0 {
				d.relIdx = (d.relIdx - 1 + len(d.related)) % len(d.related)
			}
		case "enter":
			if d.relIdx >= 0 && d.relIdx < len(d.related) {
				return d, openSubject(d.related[d.relIdx])
			}
		case "a":
			return d, d.beginEdit(editSynonym, "", "add a synonym, e.g. “grown-up”")
		case "x":
			if len(d.env.Store.Synonyms(d.id)) == 0 {
				return d, toast("This item has no synonyms", toastInfo)
			}
			d.edit = editRemoveSynonym
		case "n":
			v := ""
			if m := d.env.Store.StudyMaterial(d.id); m != nil && m.MeaningNote != nil {
				v = *m.MeaningNote
			}
			return d, d.beginEdit(editMeaningNote, v, "meaning note")
		case "N":
			if len(s.Readings) == 0 {
				return d, nil
			}
			v := ""
			if m := d.env.Store.StudyMaterial(d.id); m != nil && m.ReadingNote != nil {
				v = *m.ReadingNote
			}
			return d, d.beginEdit(editReadingNote, v, "reading note")
		case "p":
			if au, ok := pickAudio(s, d.env.Settings.VoicePreference); ok && d.env.assets != nil {
				return d, d.env.assets.playAudio(au, d.env.Settings.AudioPlayer)
			}
			return d, toast("No audio for this item", toastInfo)
		case "o":
			if s.DocumentURL != "" {
				return d, openURL(s.DocumentURL)
			}
		case "esc":
			return d, pop
		}
	}
	return d, nil
}

func (d *detailScreen) updateEdit(msg tea.KeyMsg) (Screen, tea.Cmd) {
	if d.edit == editRemoveSynonym {
		syns := d.env.Store.Synonyms(d.id)
		k := msg.String()
		d.edit = editNone
		if len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
			i := int(k[0] - '1')
			if i < len(syns) {
				rest := append(append([]string{}, syns[:i]...), syns[i+1:]...)
				return d, saveSynonyms(d.env, d.id, rest, "")
			}
		}
		return d, nil
	}
	switch msg.String() {
	case "esc":
		d.edit = editNone
		d.input.Blur()
		return d, nil
	case "enter":
		v := strings.TrimSpace(d.input.Value())
		m := d.edit
		d.edit = editNone
		d.input.Blur()
		switch m {
		case editSynonym:
			if v == "" {
				return d, nil
			}
			return d, saveSynonyms(d.env, d.id, append(d.env.Store.Synonyms(d.id), v), v)
		case editMeaningNote:
			return d, d.saveNote(true, v)
		case editReadingNote:
			return d, d.saveNote(false, v)
		}
		return d, nil
	}
	var cmd tea.Cmd
	d.input, cmd = d.input.Update(msg)
	return d, cmd
}

func (d *detailScreen) View() string {
	if plain {
		return d.plainView()
	}
	s := d.sub()
	if s == nil {
		return lipgloss.Place(d.w, d.h, lipgloss.Center, lipgloss.Center, sMuted.Render("This item isn't in the local cache. Try syncing."))
	}
	w := d.w - 4
	cw := min(w, 110)

	// Header block.
	glyphW := 18
	if lipgloss.Width(s.Glyph()) > 8 {
		glyphW = min(w/2, lipgloss.Width(s.Glyph())*2+8)
	}
	block := d.env.bigGlyph(s, glyphW, 5, true)
	info := []string{
		lipgloss.NewStyle().Foreground(cText).Bold(true).Render(s.PrimaryMeaning()),
	}
	if r := s.PrimaryReading(); r != "" {
		info = append(info, sText.Render(r))
	}
	info = append(info, "", typeBadge(s.Object)+" "+badge(fmt.Sprintf("LEVEL %d", s.Level), cBurned))
	a := d.env.Store.Assignment(s.ID)
	stage := -1
	if a != nil {
		stage = a.SRSStage
		if stage == 0 && a.UnlockedAt == nil {
			stage = -1
		}
	}
	info[len(info)-1] += " " + badge(strings.ToUpper(stageName(stage)), stageColor(stage))
	header := lipgloss.JoinHorizontal(lipgloss.Top, block, "   ", strings.Join(info, "\n"))

	// Body sections.
	var b []string
	b = append(b, d.progressSection(s, a, cw)...)
	b = append(b, "", sectionTitle("Meaning", cw))
	b = append(b, subjectInfoMeaning(d.env, s, cw)...)
	if len(s.Readings) > 0 {
		b = append(b, "", sectionTitle("Reading", cw))
		b = append(b, subjectSection(d.env, s, session.Reading, cw))
		if m := d.env.Store.StudyMaterial(s.ID); m != nil && m.ReadingNote != nil && *m.ReadingNote != "" {
			b = append(b, "", sLabel.Render("YOUR NOTE"), wrapPlain(*m.ReadingNote, cw, sText))
		}
	}
	if len(s.ContextSentences) > 0 {
		b = append(b, "", sectionTitle("Context", cw), contextSection(s, cw))
	}
	relIdx := 0
	relBlock := func(title string, ids []int) {
		subs := d.env.Store.Subjects(ids)
		if len(subs) == 0 {
			return
		}
		var chips []string
		for _, rs := range subs {
			selected := relIdx == d.relIdx
			c := chip(rs, selected) + " " + sText.Render(rs.PrimaryMeaning())
			if ra := d.env.Store.Assignment(rs.ID); ra != nil && ra.StartedAt != nil {
				c += " " + lipgloss.NewStyle().Foreground(stageColor(ra.SRSStage)).Render("●")
			}
			chips = append(chips, c)
			relIdx++
		}
		b = append(b, "", sectionTitle(title, cw), joinWrapped(chips, cw, "    "))
	}
	compTitle := "Components"
	if s.Object == api.ObjectKanji {
		compTitle = "Radicals"
	} else if s.Object == api.ObjectVocabulary {
		compTitle = "Kanji"
	}
	relBlock(compTitle, s.ComponentSubjectIDs)
	foundTitle := "Found in kanji"
	if s.Object == api.ObjectKanji {
		foundTitle = "Found in vocabulary"
	}
	relBlock(foundTitle, s.AmalgamationSubjectIDs)
	relBlock("Visually similar", s.VisuallySimilarIDs)

	lines := strings.Split(strings.Join(b, "\n"), "\n")
	headerH := lipgloss.Height(header) + 2
	editH := 0
	if d.edit != editNone {
		editH = 3
	}
	avail := max(3, d.h-headerH-editH-1)
	maxScroll := max(0, len(lines)-avail)
	d.scroll = min(d.scroll, maxScroll)
	view := lines[d.scroll:min(len(lines), d.scroll+avail)]
	body := strings.Join(view, "\n")
	scrollInfo := ""
	if maxScroll > 0 {
		scrollInfo = sFaint.Render(fmt.Sprintf("  %d%%", d.scroll*100/maxScroll))
	}

	out := lipgloss.NewStyle().Padding(1, 2, 0, 2).Render(header+scrollInfo) + "\n\n" + lipgloss.NewStyle().PaddingLeft(2).Render(body)
	if d.edit != editNone {
		out = lipgloss.NewStyle().Height(d.h - editH).MaxHeight(d.h - editH).Render(out)
		out += "\n" + d.editView(w)
	}
	return out
}

func (d *detailScreen) editView(w int) string {
	label := map[editMode]string{editSynonym: "Add synonym", editMeaningNote: "Meaning note", editReadingNote: "Reading note", editRemoveSynonym: "Remove synonym"}[d.edit]
	var inner string
	if d.edit == editRemoveSynonym {
		var opts []string
		for i, s := range d.env.Store.Synonyms(d.id) {
			opts = append(opts, sKey.Render(fmt.Sprint(i+1))+" "+sText.Render(s))
		}
		inner = sMuted.Render("Press a number: ") + strings.Join(opts, "   ")
	} else {
		d.input.Width = w - lipgloss.Width(label) - 10
		inner = d.input.View()
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cAccent).Padding(0, 1).Width(w).
		Render(sAccent.Render(label) + "  " + inner)
}

func (d *detailScreen) progressSection(s *store.Subject, a *store.Assignment, w int) []string {
	out := []string{sectionTitle("Your progress", w)}
	now := time.Now()
	if a == nil || a.UnlockedAt == nil {
		return append(out, sMuted.Render("Locked — this item unlocks as you progress through its level."))
	}
	date := func(t *time.Time) string {
		if t == nil {
			return sFaint.Render("—")
		}
		return sText.Render(t.Local().Format("2 Jan 2006"))
	}
	stage := lipgloss.NewStyle().Foreground(stageColor(a.SRSStage)).Bold(true).Render(stageName(a.SRSStage))
	next := sFaint.Render("—")
	switch {
	case a.SRSStage == 0:
		next = sMuted.Render("waiting in your lessons")
	case a.SRSStage == 9:
		next = sMuted.Render("burned — never reviewed again")
	case a.AvailableAt != nil:
		next = sText.Render(relTime(*a.AvailableAt, now)) + sMuted.Render("  ("+a.AvailableAt.Local().Format("Mon 2 Jan 15:04")+")")
	}
	left := []string{
		kv("Stage", stage, 14),
		kv("Next review", next, 14),
		kv("Unlocked", date(a.UnlockedAt), 14),
		kv("Started", date(a.StartedAt), 14),
		kv("Passed", date(a.PassedAt), 14),
	}
	if a.BurnedAt != nil {
		left = append(left, kv("Burned", date(a.BurnedAt), 14))
	}
	var right []string
	if st := d.env.Store.ReviewStatistic(s.ID); st != nil {
		accuracy := func(c, i int) string {
			if c+i == 0 {
				return sFaint.Render("—")
			}
			return sText.Render(fmt.Sprintf("%d%%", c*100/(c+i))) + sMuted.Render(fmt.Sprintf("  (%d/%d)", c, c+i))
		}
		right = append(right,
			kv("Overall", sBold.Render(fmt.Sprintf("%d%%", st.PercentageCorrect)), 12),
			kv("Meaning", accuracy(st.MeaningCorrect, st.MeaningIncorrect), 12),
			kv("  streak", sText.Render(fmt.Sprintf("%d", st.MeaningCurrentStreak))+sMuted.Render(fmt.Sprintf(" · best %d", st.MeaningMaxStreak)), 12),
		)
		if s.Object == api.ObjectKanji || s.Object == api.ObjectVocabulary {
			right = append(right,
				kv("Reading", accuracy(st.ReadingCorrect, st.ReadingIncorrect), 12),
				kv("  streak", sText.Render(fmt.Sprintf("%d", st.ReadingCurrentStreak))+sMuted.Render(fmt.Sprintf(" · best %d", st.ReadingMaxStreak)), 12),
			)
		}
	}
	if w < 80 || len(right) == 0 {
		out = append(out, left...)
		return append(out, right...)
	}
	return append(out, lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().Width(w/2).Render(strings.Join(left, "\n")), strings.Join(right, "\n")))
}

func subjectInfoMeaning(env *Env, s *store.Subject, w int) []string {
	out := []string{subjectSection(env, s, session.Meaning, w)}
	if syn := env.Store.Synonyms(s.ID); len(syn) > 0 {
		var tags []string
		for _, x := range syn {
			tags = append(tags, lipgloss.NewStyle().Foreground(cAccent).Render("◆ "+x))
		}
		out = append(out, "", sLabel.Render("YOUR SYNONYMS")+"   "+strings.Join(tags, "  "))
	}
	if m := env.Store.StudyMaterial(s.ID); m != nil && m.MeaningNote != nil && *m.MeaningNote != "" {
		out = append(out, "", sLabel.Render("YOUR NOTE"), wrapPlain(*m.MeaningNote, w, sText))
	}
	return out
}
