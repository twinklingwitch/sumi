package ui

import (
	"fmt"
	"math/rand/v2"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/config"
	"github.com/twinklingwitch/sumi/internal/session"
	"github.com/twinklingwitch/sumi/internal/store"
)

type lessonPage struct {
	name   string
	render func(w int) string
}

type lessonScreen struct {
	env    *Env
	w, h   int
	items  []*session.Item
	idx    int
	page   int
	ready  bool // on the "start quiz" interstitial
	quiz   *quizScreen
	scroll int
}

var lessonKeys = struct{ Next, Prev, Quiz, Audio, Exit, Jump, Scroll key.Binding }{
	Next:   key.NewBinding(key.WithKeys("right", "l", "enter"), key.WithHelp("→/enter", "next")),
	Prev:   key.NewBinding(key.WithKeys("left", "h", "backspace"), key.WithHelp("←", "back")),
	Quiz:   key.NewBinding(key.WithKeys("Q"), key.WithHelp("Q", "skip to quiz")),
	Audio:  key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "play audio")),
	Exit:   key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "leave")),
	Jump:   key.NewBinding(key.WithKeys("1", "2", "3", "4", "5", "6", "7", "8", "9"), key.WithHelp("1-9", "jump to item")),
	Scroll: key.NewBinding(key.WithKeys("up", "down", "k", "j"), key.WithHelp("↑/↓", "scroll")),
}

// pickLessonBatch selects the next batch of lessons honouring settings.
func pickLessonBatch(env *Env) []*session.Item {
	avail := env.Store.AvailableLessons()
	if len(avail) == 0 {
		return nil
	}
	items := make([]*session.Item, 0, len(avail))
	for _, a := range avail {
		if sub := env.Store.Subject(a.SubjectID); sub != nil {
			items = append(items, session.NewItem(sub, a.ID, 0))
		}
	}
	switch env.Settings.LessonOrder {
	case config.LessonOrderShuffle:
		rand.Shuffle(len(items), func(i, j int) { items[i], items[j] = items[j], items[i] })
	case config.LessonOrderLevel:
		rand.Shuffle(len(items), func(i, j int) { items[i], items[j] = items[j], items[i] })
		sort.SliceStable(items, func(i, j int) bool { return items[i].Subject.Level < items[j].Subject.Level })
	}
	n := min(env.Settings.LessonBatchSize, len(items))
	batch := items[:n]
	// Present radicals, then kanji, then vocabulary within the batch.
	sort.SliceStable(batch, func(i, j int) bool {
		return store.TypeRank(batch[i].Subject.Object) < store.TypeRank(batch[j].Subject.Object)
	})
	return batch
}

func newLessonSession(env *Env) Screen {
	batch := pickLessonBatch(env)
	if len(batch) == 0 {
		return nil
	}
	return &lessonScreen{env: env, items: batch}
}

func (l *lessonScreen) Init() tea.Cmd { return l.loadImage() }
func (l *lessonScreen) SetSize(w, h int) {
	l.w, l.h = w, h
	if l.quiz != nil {
		l.quiz.SetSize(w, h)
	}
}
func (l *lessonScreen) Title() string    { return "Lessons" }
func (l *lessonScreen) FullScreen() bool { return true }
func (l *lessonScreen) Capturing() bool {
	if l.quiz != nil {
		return l.quiz.Capturing()
	}
	return false
}

func (l *lessonScreen) Keys() []key.Binding {
	if l.quiz != nil {
		return l.quiz.Keys()
	}
	if l.ready {
		return []key.Binding{
			key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "start quiz")),
			lessonKeys.Prev, lessonKeys.Exit,
		}
	}
	ks := []key.Binding{lessonKeys.Next, lessonKeys.Prev, lessonKeys.Jump}
	if len(l.cur().Subject.PronunciationAudios) > 0 {
		ks = append(ks, lessonKeys.Audio)
	}
	return append(ks, lessonKeys.Scroll, lessonKeys.Quiz, lessonKeys.Exit)
}

func (l *lessonScreen) cur() *session.Item { return l.items[l.idx] }

func (l *lessonScreen) loadImage() tea.Cmd {
	sub := l.cur().Subject
	if sub.Characters == nil && l.env.assets != nil {
		if ci, ok := pickImage(sub.CharacterImages); ok {
			return l.env.assets.Load(ci)
		}
	}
	return nil
}

func (l *lessonScreen) startQuiz() tea.Cmd {
	items := make([]*session.Item, len(l.items))
	for i, it := range l.items {
		items[i] = session.NewItem(it.Subject, it.AssignmentID, 0)
	}
	env := l.env
	q := newQuiz(env, modeLessonQuiz, items, "Lessons")
	q.next = func() Screen { return newLessonSession(env) }
	q.SetSize(l.w, l.h)
	l.quiz = q
	return q.Init()
}

func (l *lessonScreen) Update(msg tea.Msg) (Screen, tea.Cmd) {
	if l.quiz != nil {
		ns, cmd := l.quiz.Update(msg)
		if qs, ok := ns.(*quizScreen); ok {
			l.quiz = qs
		}
		return l, cmd
	}
	switch msg := msg.(type) {
	case audioDoneMsg:
		if msg.err != nil {
			return l, toast(msg.err.Error(), toastWarn)
		}
	case tea.KeyMsg:
		if plain && msg.String() == "q" {
			return l, l.confirmLeave()
		}
		if l.ready {
			switch {
			case msg.String() == "enter":
				return l, l.startQuiz()
			case key.Matches(msg, lessonKeys.Prev):
				l.ready = false
				return l, nil
			case key.Matches(msg, lessonKeys.Exit):
				return l, l.confirmLeave()
			}
			return l, nil
		}
		pages := l.pages()
		switch {
		case key.Matches(msg, lessonKeys.Next):
			l.scroll = 0
			if l.page < len(pages)-1 {
				l.page++
			} else if l.idx < len(l.items)-1 {
				l.idx++
				l.page = 0
				return l, l.loadImage()
			} else {
				l.ready = true
			}
		case key.Matches(msg, lessonKeys.Prev):
			l.scroll = 0
			if l.page > 0 {
				l.page--
			} else if l.idx > 0 {
				l.idx--
				l.page = len(l.pages()) - 1
				return l, l.loadImage()
			}
		case key.Matches(msg, lessonKeys.Jump):
			n := int(msg.String()[0] - '1')
			if n < len(l.items) {
				l.idx, l.page, l.scroll = n, 0, 0
				return l, l.loadImage()
			}
		case msg.String() == "up" || msg.String() == "k":
			l.scroll = max(0, l.scroll-1)
		case msg.String() == "down" || msg.String() == "j":
			l.scroll++
		case key.Matches(msg, lessonKeys.Audio):
			if au, ok := pickAudio(l.cur().Subject, l.env.Settings.VoicePreference); ok && l.env.assets != nil {
				return l, l.env.assets.playAudio(au, l.env.Settings.AudioPlayer)
			}
		case key.Matches(msg, lessonKeys.Quiz):
			l.ready = true
		case key.Matches(msg, lessonKeys.Exit):
			return l, l.confirmLeave()
		}
	}
	return l, nil
}

func (l *lessonScreen) confirmLeave() tea.Cmd {
	return func() tea.Msg {
		return confirmMsg{title: "Leave lessons?", body: "Nothing in this batch is saved until you pass its quiz. You can pick up these lessons again any time.", yes: pop}
	}
}

func (l *lessonScreen) pages() []lessonPage {
	sub := l.cur().Subject
	env := l.env
	comps := func(title string, ids []int) lessonPage {
		return lessonPage{title, func(w int) string {
			subs := env.Store.Subjects(ids)
			if len(subs) == 0 {
				return sMuted.Render("No components.")
			}
			var rows []string
			for _, c := range subs {
				rows = append(rows, chip(c, false)+"  "+sBold.Render(c.PrimaryMeaning())+"  "+sMuted.Render(c.PrimaryReading()))
			}
			return strings.Join(rows, "\n\n")
		}}
	}
	meaning := lessonPage{"Meaning", func(w int) string {
		return subjectSection(env, sub, session.Meaning, w)
	}}
	reading := lessonPage{"Reading", func(w int) string {
		return subjectSection(env, sub, session.Reading, w)
	}}
	switch sub.Object {
	case api.ObjectRadical:
		return []lessonPage{
			{"Name", func(w int) string { return subjectSection(env, sub, session.Meaning, w) }},
			{"Examples", func(w int) string { return foundIn(env, sub, w) }},
		}
	case api.ObjectKanji:
		return []lessonPage{comps("Radicals", sub.ComponentSubjectIDs), meaning, reading,
			{"Vocabulary", func(w int) string { return foundIn(env, sub, w) }}}
	case api.ObjectKanaVocabulary:
		return []lessonPage{meaning, {"Context", func(w int) string { return contextSection(sub, w) }}}
	default:
		return []lessonPage{comps("Kanji", sub.ComponentSubjectIDs), meaning, reading,
			{"Context", func(w int) string { return contextSection(sub, w) }}}
	}
}

// subjectSection renders the meaning or reading lesson page.
func subjectSection(env *Env, sub *store.Subject, which session.Question, w int) string {
	var b []string
	if which == session.Meaning {
		var alts []string
		for _, m := range sub.Meanings {
			if !m.Primary {
				alts = append(alts, m.Meaning)
			}
		}
		b = append(b, sLabel.Render("PRIMARY")+"   "+lipgloss.NewStyle().Foreground(cText).Bold(true).Render(sub.PrimaryMeaning()))
		if len(alts) > 0 {
			b = append(b, sLabel.Render("ALTERNATIVES")+"   "+sText.Render(strings.Join(alts, ", ")))
		}
		if len(sub.PartsOfSpeech) > 0 {
			b = append(b, sLabel.Render("WORD TYPE")+"   "+sText.Render(strings.Join(sub.PartsOfSpeech, ", ")))
		}
		b = append(b, "", sLabel.Render("MNEMONIC"), renderMarkup(sub.MeaningMnemonic, w))
		if sub.MeaningHint != "" {
			b = append(b, "", sLabel.Render("HINT"), renderMarkup(sub.MeaningHint, w))
		}
		return strings.Join(b, "\n")
	}
	b = append(b, readingsLine(sub, w)...)
	if len(sub.PronunciationAudios) > 0 {
		b = append(b, sFaint.Render("♪ p to play"))
	}
	b = append(b, "", sLabel.Render("MNEMONIC"), renderMarkup(sub.ReadingMnemonic, w))
	if sub.ReadingHint != "" {
		b = append(b, "", sLabel.Render("HINT"), renderMarkup(sub.ReadingHint, w))
	}
	return strings.Join(b, "\n")
}

func foundIn(env *Env, sub *store.Subject, w int) string {
	subs := env.Store.Subjects(sub.AmalgamationSubjectIDs)
	if len(subs) == 0 {
		return sMuted.Render("Not used in any other items yet.")
	}
	var chips []string
	for _, s := range subs {
		chips = append(chips, chip(s, false)+" "+sText.Render(s.PrimaryMeaning())+" "+sMuted.Render(s.PrimaryReading()))
	}
	return sMuted.Render("You'll find this in:") + "\n\n" + joinWrapped(chips, w, "    ")
}

func contextSection(sub *store.Subject, w int) string {
	if len(sub.ContextSentences) == 0 {
		return sMuted.Render("No example sentences.")
	}
	var b []string
	for i, c := range sub.ContextSentences {
		if i > 0 {
			b = append(b, "")
		}
		ja := c.JA
		if g := sub.Glyph(); g != "" {
			ja = strings.ReplaceAll(ja, g, lipgloss.NewStyle().Foreground(typeColor(sub.Object)).Bold(true).Render(g))
		}
		b = append(b, wrap(sText.Render(ja), w), wrapPlain(c.EN, w, sMuted))
	}
	return strings.Join(b, "\n")
}

func (l *lessonScreen) View() string {
	if plain && l.quiz == nil {
		return l.plainView()
	}
	if l.quiz != nil {
		return l.quiz.View()
	}
	w := l.w
	// Batch strip.
	var chips []string
	for i, it := range l.items {
		chips = append(chips, chip(it.Subject, i == l.idx && !l.ready))
	}
	strip := "  " + sBold.Render("Lessons") + sMuted.Render(fmt.Sprintf("   %d of %d   ", min(l.idx+1, len(l.items)), len(l.items))) + strings.Join(chips, " ")

	if l.ready {
		body := sTitle.Render("Ready for the quiz?") + "\n\n" +
			sMuted.Render(fmt.Sprintf("You've seen all %s in this batch. Answer each one correctly to move them into your reviews.", plural(len(l.items), "item"))) +
			"\n\n" + hints(kbd("enter", "start quiz"), kbd("←", "review again"))
		card := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cAccent).Padding(1, 3).Width(min(64, w-8)).Render(body)
		return "\n" + strip + "\n\n" + lipgloss.Place(w, l.h-4, lipgloss.Center, lipgloss.Center, card)
	}

	sub := l.cur().Subject
	block, _ := l.env.bigGlyph(sub, w-4, 7, true)
	meaningLine := lipgloss.NewStyle().Foreground(cOnColor).Background(typeColor(sub.Object)).Bold(true).Width(w - 4).Align(lipgloss.Center).
		Render(sub.PrimaryMeaning() + "  ·  " + typeName(sub.Object) + fmt.Sprintf("  ·  Level %d", sub.Level))
	block = lipgloss.NewStyle().PaddingLeft(2).Render(block + "\n" + meaningLine)

	pages := l.pages()
	var tabs []string
	for i, p := range pages {
		if i == l.page {
			tabs = append(tabs, lipgloss.NewStyle().Foreground(cAccent).Bold(true).Underline(true).Render(p.name))
		} else {
			tabs = append(tabs, sMuted.Render(p.name))
		}
	}
	tabBar := "  " + strings.Join(tabs, sFaint.Render("   ·   "))

	cw := min(100, w-8)
	content := pages[l.page].render(cw)
	lines := strings.Split(content, "\n")
	avail := max(3, l.h-lipgloss.Height(block)-8)
	maxScroll := max(0, len(lines)-avail)
	l.scroll = min(l.scroll, maxScroll)
	lines = lines[l.scroll:min(len(lines), l.scroll+avail)]
	if l.scroll < maxScroll {
		lines = append(lines, sFaint.Render("↓ more"))
	}
	body := lipgloss.NewStyle().PaddingLeft(4).Render(strings.Join(lines, "\n"))

	return strings.Join([]string{"", strip, "", block, "", tabBar, "  " + hrule(w-4), body}, "\n")
}
