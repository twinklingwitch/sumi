package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/twinklingwitch/sumi/internal/answer"
	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/session"
	"github.com/twinklingwitch/sumi/internal/store"
)

// Plain renderers for each screen. Each screen's View() delegates here when
// the simple interface is active.

const manIndent = 7

func pCenter(s string, w int) string { return lipgloss.PlaceHorizontal(w, lipgloss.Center, s) }

// pBigGlyph renders the subject for a quiz or lesson, drawing image-only
// radicals in block characters. reveal=false never shows a radical's name.
func (e *Env) pBigGlyph(s *store.Subject, reveal bool) string {
	st := lipgloss.NewStyle().Foreground(typeColor(s.Object)).Bold(true)
	if g := s.Glyph(); g != "" {
		if lipgloss.Width(g) <= 12 {
			g = strings.Join(strings.Split(g, ""), " ")
		}
		return st.Render(g)
	}
	if ci, ok := pickImage(s.CharacterImages); ok && e.Settings.RenderRadicalArt && e.assets != nil {
		if img, ok := e.assets.Image(ci.URL); ok {
			return renderImage(img, 12, 6, typeColor(s.Object), lipgloss.NoColor{})
		}
		if !e.assets.Failed(ci.URL) {
			return sFaint.Render("(loading image)")
		}
	}
	if reveal {
		return st.Render("(" + s.Slug + ")")
	}
	return sFaint.Render("(image unavailable)")
}

// ── Dashboard ────────────────────────────────────────────────────────────

func (d *dashboardScreen) plainView() string {
	st := d.env.Store
	u := st.User()
	if u == nil {
		return "No data yet. Press ctrl+r to sync."
	}
	now := time.Now()
	w := d.w - 2
	reviews := len(st.AvailableReviews(now))
	lessons := len(st.AvailableLessons())
	fc := st.Forecast(now, 24)
	in24 := 0
	for _, v := range fc {
		in24 += v
	}
	lab := func(s string) string { return sBold.Render(padRight(s, 14)) }
	var b []string
	rv := fmt.Sprintf("%d available now", reviews)
	if in24 > 0 {
		rv += fmt.Sprintf(", %d more in the next 24 hours", in24)
	}
	b = append(b, lab("Reviews")+rv)
	b = append(b, lab("Lessons")+fmt.Sprintf("%d available", lessons))
	if nr := st.NextReviewAt(now); nr != nil && reviews == 0 {
		b = append(b, lab("Next review")+relTime(*nr, now)+sMuted.Render(" ("+nr.Local().Format("Mon 15:04")+")"))
	}
	ls := computeLevelStatus(st, u.Level)
	b = append(b, lab(fmt.Sprintf("Level %d", u.Level))+fmt.Sprintf("radicals %d/%d, kanji %d/%d (need %d), vocabulary %d/%d passed",
		ls.radPassed, ls.radTotal, ls.kanjiPassed, ls.kanjiTotal, ls.kanjiNeeded, ls.vocabPassed, ls.vocabTotal))
	srs := st.SRSCounts()
	b = append(b, lab("SRS")+fmt.Sprintf("%s %d, %s %d, %s %d, %s %d, %s %d",
		lipgloss.NewStyle().Foreground(cApprentice).Render("apprentice"), srs[1]+srs[2]+srs[3]+srs[4],
		lipgloss.NewStyle().Foreground(cGuru).Render("guru"), srs[5]+srs[6],
		lipgloss.NewStyle().Foreground(cMaster).Render("master"), srs[7],
		lipgloss.NewStyle().Foreground(cEnlight).Render("enlightened"), srs[8],
		lipgloss.NewStyle().Foreground(cBurned).Render("burned"), srs[9]))
	if u.CurrentVacationStartedAt != nil {
		b = append(b, lab("Vacation")+sWarn.Render("on (no lessons or reviews until it is turned off on wanikani.com)"))
	}

	// Forecast as a histogram of the hours that have reviews.
	b = append(b, "", pHeading("Forecast (next 24 hours)"))
	maxV := 1
	for _, v := range fc {
		maxV = max(maxV, v)
	}
	shown := 0
	start := store.HourStart(now)
	for i, v := range fc {
		if v == 0 {
			continue
		}
		bar := strings.Repeat("#", max(1, v*min(40, w-20)/maxV))
		b = append(b, "    "+sMuted.Render(start.Add(time.Duration(i)*time.Hour).Format("Mon 15:04"))+"  "+padLeft(fmt.Sprint(v), 4)+"  "+lipgloss.NewStyle().Foreground(cRadical).Render(bar))
		shown++
	}
	if shown == 0 {
		b = append(b, "    "+sMuted.Render("nothing due"))
	}

	if leeches := st.Leeches(8); len(leeches) > 0 {
		b = append(b, "", pHeading("Critical items"))
		for _, l := range leeches {
			b = append(b, "    "+padRight(pGlyph(l.Subject), 10)+padRight(l.Subject.PrimaryMeaning(), 22)+
				padRight(l.Subject.PrimaryReading(), 14)+sDanger.Render(fmt.Sprintf("%3d%%", l.Stat.PercentageCorrect)))
		}
	}
	if m := st.RecentMistakes(now.Add(-72*time.Hour), 40); len(m) > 0 {
		var g []string
		for _, s := range m {
			g = append(g, pGlyph(s))
		}
		b = append(b, "", pHeading("Recent mistakes")+sMuted.Render("  (p to practice)"), pIndent(joinWrapped(g, w-4, " "), 4))
	}
	lines := strings.Split(strings.Join(b, "\n"), "\n")
	view, off := pScroll(lines, d.scroll, d.h)
	d.scroll = off
	return pIndent(strings.Join(view, "\n"), 1)
}

// ── Quiz ─────────────────────────────────────────────────────────────────

func (q *quizScreen) plainView() string {
	w := q.w
	if q.item == nil {
		return "\n  Session complete. Saving answers..."
	}
	sub := q.item.Subject
	stats := q.sess.Stats()
	done := len(q.sess.Completed())
	total := done + q.sess.Remaining()
	status := fmt.Sprintf(" %s: %d/%d done", strings.ToLower(q.mode.label()), done, total)
	if stats.QuestionsAsked > 0 {
		status += fmt.Sprintf(", %d wrong (%s)", stats.QuestionsWrong,
			pct(float64(stats.QuestionsAsked-stats.QuestionsWrong)/float64(stats.QuestionsAsked)))
	}
	if q.sess.WrappingUp() {
		status += ", wrapping up"
	}
	if q.mode == modePractice {
		status += ", practice (no SRS effect)"
	}
	right := fmt.Sprintf("level %d ", sub.Level)
	if q.env.Settings.ShowSRSIndicator && q.mode == modeReview {
		right = stageName(q.item.SRSStage) + ", " + right
	}
	lines := []string{sMuted.Render(fill(status, right, w)), "", ""}

	g := q.env.pBigGlyph(sub, false)
	for _, l := range strings.Split(g, "\n") {
		lines = append(lines, pCenter(l, w))
	}
	kind := strings.ToLower(typeName(sub.Object))
	qword := "meaning"
	qst := sBold
	if q.q == session.Reading {
		qword = "reading"
		qst = sBold.Underline(true)
	}
	lines = append(lines, "", pCenter(sMuted.Render(kind+" ")+qst.Render(qword), w), "")

	label := qword + ": "
	var field, note string
	switch q.state {
	case stateAsking, stateSynonym:
		q.input.Width = 30
		q.input.Prompt = ""
		q.input.Placeholder = ""
		field = sBold.Render(label) + q.input.View()
		if q.state == stateSynonym {
			field = sBold.Render(label) + q.answer
			note = q.synInput.View()
		} else if q.result.Verdict == answer.Retry && q.notice != "" {
			note = sWarn.Render(q.notice)
		}
	case stateAnswered:
		mark, st := "correct", sSuccess
		switch {
		case !q.result.Passed():
			mark, st = "wrong", sDanger
		case q.result.Verdict == answer.Close:
			mark, st = "close enough", sWarn
		}
		ans := q.answer
		if strings.TrimSpace(ans) == "" {
			ans = "(blank)"
		}
		field = sBold.Render(label) + ans + "  " + st.Bold(true).Render(mark)
		switch {
		case !q.result.Passed():
			note = "expected: " + sBold.Render(q.result.Expected)
		case q.result.Verdict == answer.Close:
			note = "spelled: " + sBold.Render(q.result.Expected)
		case q.item.Done() && q.mode == modeReview:
			o := q.outcomes[q.item]
			note = sMuted.Render(stageName(o.fromStage)+" -> ") + pStage(o.toStage)
		}
	}
	// Left-align the answer under a centred column so typing doesn't jitter.
	col := max(0, (w-40)/2)
	lines = append(lines, strings.Repeat(" ", col)+field)
	if note != "" {
		lines = append(lines, strings.Repeat(" ", col)+note)
	}
	if q.showInfo && q.state != stateAsking {
		lines = append(lines, "", "")
		info := subjectInfo(q.env, sub, q.q, min(w-6, 90))
		il := strings.Split(pIndent(info, 3), "\n")
		room := max(3, q.h-len(lines))
		view, off := pScroll(il, q.infoScroll, room)
		q.infoScroll = off
		lines = append(lines, view...)
	}
	return strings.Join(lines, "\n")
}

// ── Lessons ──────────────────────────────────────────────────────────────

func (l *lessonScreen) plainView() string {
	w := l.w
	var items []string
	for i, it := range l.items {
		items = append(items, chip(it.Subject, i == l.idx && !l.ready))
	}
	if l.ready {
		return strings.Join([]string{
			" lesson batch: " + strings.Join(items, " "), "", "",
			"   You've seen all " + plural(len(l.items), "item") + " in this batch.",
			"   The quiz moves them into your reviews once you answer each correctly.", "",
			"   " + sBold.Render("enter") + " start the quiz   " + sBold.Render("h") + " go back   " + sBold.Render("esc") + " leave",
		}, "\n")
	}
	sub := l.cur().Subject
	head := fmt.Sprintf(" lesson %d/%d: ", l.idx+1, len(l.items)) + pGlyph(sub) + " " +
		strings.ToLower(typeName(sub.Object)) + ", level " + fmt.Sprint(sub.Level) + " - " + sBold.Render(sub.PrimaryMeaning())
	if r := sub.PrimaryReading(); r != "" {
		head += " - " + r
	}
	var tabs []string
	pages := l.pages()
	for i, p := range pages {
		name := strings.ToLower(p.name)
		if i == l.page {
			tabs = append(tabs, pSel.Render(" "+name+" "))
		} else {
			tabs = append(tabs, " "+sMuted.Render(name)+" ")
		}
	}
	top := []string{head, " batch: " + strings.Join(items, " "), ""}
	g := l.env.pBigGlyph(sub, true)
	for _, gl := range strings.Split(g, "\n") {
		top = append(top, pCenter(gl, w))
	}
	top = append(top, "", " "+strings.Join(tabs, " "), "")
	body := strings.Split(pIndent(pages[l.page].render(min(w-8, 90)), 4), "\n")
	room := max(3, l.h-len(top))
	view, off := pScroll(body, l.scroll, room)
	l.scroll = off
	return strings.Join(append(top, view...), "\n")
}

// ── Summary ──────────────────────────────────────────────────────────────

func (s *summaryScreen) plainView() string {
	var right, wrong int
	up, down, queued := 0, 0, 0
	for _, o := range s.outcomes {
		if o.item.Wrong() {
			wrong++
		} else {
			right++
		}
		if o.toStage > o.fromStage {
			up++
		} else if o.toStage < o.fromStage {
			down++
		}
		if o.queued {
			queued++
		}
	}
	total := len(s.outcomes)
	what := map[quizMode]string{modeReview: "Review session", modeLessonQuiz: "Lesson quiz", modePractice: "Practice"}[s.mode]
	lines := []string{"", fmt.Sprintf("  %s finished: %s in %s, %d right first time (%s).",
		what, plural(total, "item"), humanDuration(s.elapsed), right, pct(float64(right)/float64(max(1, total))))}
	switch s.mode {
	case modeReview:
		lines = append(lines, fmt.Sprintf("  SRS: %d up, %d down.", up, down))
	case modeLessonQuiz:
		lines = append(lines, fmt.Sprintf("  These items are now in your reviews. %s left.", plural(len(s.env.Store.AvailableLessons()), "lesson")))
	}
	if queued > 0 {
		lines = append(lines, sWarn.Render(fmt.Sprintf("  %s saved offline; they'll be sent on the next sync.", plural(queued, "answer"))))
	}
	lines = append(lines, "")
	for i, o := range s.outcomes {
		if i == 0 && o.item.Wrong() {
			lines = append(lines, "  "+pHeading("wrong"))
		}
		if !o.item.Wrong() && (i == 0 || s.outcomes[i-1].item.Wrong()) {
			lines = append(lines, "  "+pHeading("right"))
		}
		sub := o.item.Subject
		row := "    " + padRight(pGlyph(sub), 10) + padRight(sub.PrimaryMeaning(), 24) + padRight(sub.PrimaryReading(), 14)
		if s.mode == modeReview {
			row += padRight(stageName(o.fromStage)+" -> "+stageName(o.toStage), 34)
		}
		if o.item.Wrong() {
			row += sMuted.Render(fmt.Sprintf("meaning x%d, reading x%d", o.item.MeaningWrong, o.item.ReadingWrong))
		}
		if i == s.cursor {
			row = pSel.Render(lipgloss.NewStyle().Render(padRight(stripANSI(row), s.w-1)))
		}
		lines = append(lines, row)
	}
	next := "enter/q: done   o: open item"
	if s.next != nil && len(s.env.Store.AvailableLessons()) > 0 || s.mode == modeReview && len(s.env.Store.AvailableReviews(time.Now())) > 0 {
		next += "   n: continue"
	}
	lines = append(lines, "", "  "+sMuted.Render(next))
	view, _ := pScroll(lines, s.cursor-(s.h-12), s.h)
	return strings.Join(view, "\n")
}

// ── Search ───────────────────────────────────────────────────────────────

func (s *searchScreen) plainView() string {
	w := s.w
	s.input.Prompt = "/"
	s.input.Placeholder = "kanji, kana, romaji or meaning  (filters: lv:3 type:kanji srs:guru)"
	s.input.Width = w - 3
	head := " " + s.input.View()
	noun := "matches"
	if len(s.results) == 1 {
		noun = "match"
	}
	meta := sMuted.Render(fmt.Sprintf(" %d %s", len(s.results), noun))
	if s.filter != "" {
		meta += sMuted.Render(" - " + s.filter)
	}
	lines := []string{head, meta, ""}
	rows := max(1, s.h-len(lines))
	if s.cursor < s.offset {
		s.offset = s.cursor
	}
	if s.cursor >= s.offset+rows {
		s.offset = s.cursor - rows + 1
	}
	cMean := max(10, w-1-5-5-12-16-4-16)
	for i := s.offset; i < len(s.results) && i < s.offset+rows; i++ {
		sub := s.results[i].Subject
		stage := -1
		if a := s.env.Store.Assignment(sub.ID); a != nil && a.UnlockedAt != nil {
			stage = a.SRSStage
		}
		cols := []string{
			fmt.Sprintf("%4d ", i+1),
			padRight(strings.ToLower(typeShort(sub.Object)), 5),
			padRight(glyph(sub), 12),
			padRight(sub.PrimaryMeaning(), cMean),
			padRight(sub.PrimaryReading(), 16),
			padLeft(fmt.Sprint(sub.Level), 3) + " ",
			padRight(stageName(stage), 16),
		}
		if i == s.cursor {
			lines = append(lines, pSel.Render(padRight(strings.Join(cols, ""), w-1)))
			continue
		}
		cols[0] = sMuted.Render(cols[0])
		cols[1] = lipgloss.NewStyle().Foreground(typeColor(sub.Object)).Render(cols[1])
		cols[2] = lipgloss.NewStyle().Foreground(typeColor(sub.Object)).Bold(true).Render(cols[2])
		cols[6] = lipgloss.NewStyle().Foreground(stageColor(stage)).Render(cols[6])
		lines = append(lines, strings.Join(cols, ""))
	}
	if len(s.results) == 0 && s.input.Value() != "" {
		lines = append(lines, sMuted.Render("     no matches"))
	}
	return strings.Join(lines, "\n")
}

// ── Item page (man-page style) ───────────────────────────────────────────

func (d *detailScreen) plainView() string {
	s := d.sub()
	if s == nil {
		return "\n  Item not in the local cache. Try :sync."
	}
	w := min(d.w-manIndent-2, 92)
	ind := func(t string) string { return pIndent(t, manIndent) }
	var b []string
	title := pGlyph(s) + " - " + sBold.Render(s.PrimaryMeaning())
	if r := s.PrimaryReading(); r != "" {
		title += " - " + r
	}
	b = append(b, fill(title, strings.ToUpper(typeName(s.Object))+", LEVEL "+fmt.Sprint(s.Level), d.w-1), "")

	b = append(b, pHeading("Progress"))
	a := d.env.Store.Assignment(s.ID)
	if a == nil || a.UnlockedAt == nil {
		b = append(b, ind("Locked."))
	} else {
		now := time.Now()
		line := pStage(a.SRSStage)
		switch {
		case a.SRSStage == 0:
			line += ", waiting in your lessons"
		case a.SRSStage == 9:
			line += ", never reviewed again"
		case a.AvailableAt != nil:
			what := ", next review "
			if !a.AvailableAt.After(now) {
				what = ", review due "
			}
			line += what + relTime(*a.AvailableAt, now) + " (" + a.AvailableAt.Local().Format("Mon 2 Jan 15:04") + ")"
		}
		b = append(b, ind(line))
		date := func(t *time.Time) string {
			if t == nil {
				return "-"
			}
			return t.Local().Format("2 Jan 2006")
		}
		dates := "unlocked " + date(a.UnlockedAt) + ", started " + date(a.StartedAt)
		if a.PassedAt != nil {
			dates += ", passed " + date(a.PassedAt)
		}
		if a.BurnedAt != nil {
			dates += ", burned " + date(a.BurnedAt)
		}
		b = append(b, ind(sMuted.Render(dates)))
		if st := d.env.Store.ReviewStatistic(s.ID); st != nil {
			acc := func(name string, c, i, streak, best int) string {
				if c+i == 0 {
					return ""
				}
				return fmt.Sprintf("%s %d%% (%d/%d, streak %d, best %d)", name, c*100/(c+i), c, c+i, streak, best)
			}
			parts := []string{acc("meaning", st.MeaningCorrect, st.MeaningIncorrect, st.MeaningCurrentStreak, st.MeaningMaxStreak)}
			if s.Object == api.ObjectKanji || s.Object == api.ObjectVocabulary {
				parts = append(parts, acc("reading", st.ReadingCorrect, st.ReadingIncorrect, st.ReadingCurrentStreak, st.ReadingMaxStreak))
			}
			b = append(b, ind(strings.Join(parts, "; ")))
		}
	}

	b = append(b, "", pHeading("Meaning"), ind(subjectSection(d.env, s, session.Meaning, w)))
	if syn := d.env.Store.Synonyms(s.ID); len(syn) > 0 {
		b = append(b, "", ind(sBold.Render("YOUR SYNONYMS")+"  "+strings.Join(syn, ", ")))
	}
	if m := d.env.Store.StudyMaterial(s.ID); m != nil && m.MeaningNote != nil && *m.MeaningNote != "" {
		b = append(b, "", ind(sBold.Render("YOUR NOTE")), ind(wrapPlain(*m.MeaningNote, w, sText)))
	}
	if len(s.Readings) > 0 {
		b = append(b, "", pHeading("Reading"), ind(subjectSection(d.env, s, session.Reading, w)))
		if m := d.env.Store.StudyMaterial(s.ID); m != nil && m.ReadingNote != nil && *m.ReadingNote != "" {
			b = append(b, "", ind(sBold.Render("YOUR NOTE")), ind(wrapPlain(*m.ReadingNote, w, sText)))
		}
	}
	if len(s.ContextSentences) > 0 {
		b = append(b, "", pHeading("Context"), ind(contextSection(s, w)))
	}
	relIdx := 0
	rel := func(title string, ids []int) {
		subs := d.env.Store.Subjects(ids)
		if len(subs) == 0 {
			return
		}
		var items []string
		for _, rs := range subs {
			item := chip(rs, relIdx == d.relIdx) + " " + rs.PrimaryMeaning()
			items = append(items, item)
			relIdx++
		}
		b = append(b, "", pHeading(title), ind(joinWrapped(items, w, "    ")))
	}
	switch s.Object {
	case api.ObjectKanji:
		rel("Radicals", s.ComponentSubjectIDs)
		rel("Found in vocabulary", s.AmalgamationSubjectIDs)
	case api.ObjectRadical:
		rel("Components", s.ComponentSubjectIDs)
		rel("Found in kanji", s.AmalgamationSubjectIDs)
	default:
		rel("Kanji", s.ComponentSubjectIDs)
		rel("Found in", s.AmalgamationSubjectIDs)
	}
	rel("Visually similar", s.VisuallySimilarIDs)

	lines := strings.Split(strings.Join(b, "\n"), "\n")
	height := d.h - 1
	var prompt string
	if d.edit != editNone {
		label := map[editMode]string{editSynonym: "Add synonym: ", editMeaningNote: "Meaning note: ", editReadingNote: "Reading note: "}[d.edit]
		if d.edit == editRemoveSynonym {
			var opts []string
			for i, x := range d.env.Store.Synonyms(d.id) {
				opts = append(opts, fmt.Sprintf("%d) %s", i+1, x))
			}
			prompt = "Remove which synonym? " + strings.Join(opts, "  ")
		} else {
			d.input.Prompt = label
			d.input.Width = d.w - len(label) - 2
			prompt = d.input.View()
		}
		height--
	}
	view, off := pScroll(lines, d.scroll, height)
	d.scroll = off
	for len(view) < height {
		view = append(view, "")
	}
	out := strings.Join(view, "\n") + "\n" + sMuted.Render(fill("", pPercent(off, len(lines), height)+" ", d.w-1))
	if prompt != "" {
		out += "\n" + prompt
	}
	return out
}

// ── Statistics ───────────────────────────────────────────────────────────

func (s *statsScreen) plainView() string {
	st := s.env.Store
	u := st.User()
	if u == nil {
		return "No data yet."
	}
	now := time.Now()
	ind := func(t string) string { return pIndent(t, 4) }
	srs := st.SRSCounts()
	acc := st.AccuracyStats()
	learned := 0
	for i := 1; i <= 9; i++ {
		learned += srs[i]
	}
	var b []string
	b = append(b, pHeading("Summary"), ind(fmt.Sprintf("Level %d, day %d. %d items learned, %d burned. %s of answers correct. Average level: %s.",
		u.Level, int(now.Sub(u.StartedAt).Hours()/24)+1, learned, srs[9], pct(acc.Overall()), s.avgLevel())))

	b = append(b, "", pHeading("SRS stages"), ind(sBold.Render(fmt.Sprintf("%-14s%10s%10s%10s%10s", "", "radicals", "kanji", "vocab", "total"))))
	byType := st.SRSCountsByType()
	for _, g := range []struct {
		name   string
		lo, hi int
	}{{"apprentice", 1, 4}, {"guru", 5, 6}, {"master", 7, 7}, {"enlightened", 8, 8}, {"burned", 9, 9}} {
		row := lipgloss.NewStyle().Foreground(stageColor(g.lo)).Render(padRight(g.name, 14))
		tot := 0
		for _, t := range []string{api.ObjectRadical, api.ObjectKanji, api.ObjectVocabulary} {
			c := 0
			for i := g.lo; i <= g.hi; i++ {
				c += byType[t][i]
			}
			tot += c
			row += fmt.Sprintf("%10d", c)
		}
		b = append(b, ind(row+fmt.Sprintf("%10d", tot)))
	}

	b = append(b, "", pHeading("Accuracy"))
	line := func(name string, c, t int) string {
		f := 0.0
		if t > 0 {
			f = float64(c) / float64(t)
		}
		return ind(fmt.Sprintf("%-14s%5s  %-12s", name, pct(f), fmt.Sprintf("%d/%d", c, t)) + pBar(32, f))
	}
	b = append(b, line("meaning", acc.MeaningCorrect, acc.MeaningCorrect+acc.MeaningIncorrect),
		line("reading", acc.ReadingCorrect, acc.ReadingCorrect+acc.ReadingIncorrect))
	for _, t := range []string{api.ObjectRadical, api.ObjectKanji, api.ObjectVocabulary} {
		v := acc.ByType[t]
		b = append(b, line(strings.ToLower(typeName(t)), v[0], v[1]))
	}

	b = append(b, "", pHeading("Upcoming reviews"))
	daily := st.DailyForecast(now, 7)
	maxD := 1
	for _, v := range daily {
		maxD = max(maxD, v)
	}
	for i, v := range daily {
		day := now.AddDate(0, 0, i).Format("Mon 2 Jan")
		if i == 0 {
			day = "today"
		}
		b = append(b, ind(fmt.Sprintf("%-14s%5d  ", day, v)+lipgloss.NewStyle().Foreground(cRadical).Render(strings.Repeat("#", v*40/maxD))))
	}

	b = append(b, "", pHeading("Levels"), ind(sBold.Render(fmt.Sprintf("%-8s%-16s%-16s%s", "level", "started", "passed", "took"))))
	for _, lp := range st.LevelProgressions() {
		started, passed, took := "-", "-", "-"
		if lp.StartedAt != nil {
			started = lp.StartedAt.Local().Format("2 Jan 2006")
			end := now
			switch {
			case lp.PassedAt != nil:
				end = *lp.PassedAt
				passed = lp.PassedAt.Local().Format("2 Jan 2006")
			case lp.AbandonedAt != nil:
				passed = "reset"
			default:
				passed = "in progress"
			}
			took = humanDuration(end.Sub(*lp.StartedAt))
		}
		b = append(b, ind(fmt.Sprintf("%-8d%-16s%-16s%s", lp.Level, started, passed, took)))
	}

	if ls := st.Leeches(15); len(ls) > 0 {
		b = append(b, "", pHeading("Leeches"))
		for _, l := range ls {
			b = append(b, ind(padRight(pGlyph(l.Subject), 10)+padRight(l.Subject.PrimaryMeaning(), 22)+padRight(stageName(l.Stage), 16)+
				sDanger.Render(fmt.Sprintf("%d wrong", l.Stat.MeaningIncorrect+l.Stat.ReadingIncorrect))+
				sMuted.Render(fmt.Sprintf(", %d%% correct", l.Stat.PercentageCorrect))))
		}
	}
	lines := strings.Split(strings.Join(b, "\n"), "\n")
	view, off := pScroll(lines, s.scroll, s.h-1)
	s.scroll = off
	for len(view) < s.h-1 {
		view = append(view, "")
	}
	return pIndent(strings.Join(view, "\n"), 1) + "\n" + sMuted.Render(fill("", pPercent(off, len(lines), s.h-1)+" ", s.w-1))
}

// ── Levels ───────────────────────────────────────────────────────────────

func (l *levelsScreen) plainView() string {
	w := l.w - 2
	ls := computeLevelStatus(l.env.Store, l.level)
	state := ""
	if u := l.env.Store.User(); u != nil {
		switch {
		case l.level < u.Level:
			state = " (completed)"
		case l.level == u.Level:
			state = " (current)"
		default:
			state = " (locked)"
		}
	}
	head := []string{
		" " + sBold.Render(fmt.Sprintf("Level %d", l.level)) + state + sMuted.Render("   [ and ] change level, c current"),
		" " + fmt.Sprintf("radicals %d/%d, kanji %d/%d (need %d), vocabulary %d/%d passed",
			ls.radPassed, ls.radTotal, ls.kanjiPassed, ls.kanjiTotal, ls.kanjiNeeded, ls.vocabPassed, ls.vocabTotal),
	}
	if len(l.items) == 0 {
		return strings.Join(append(head, "", " No subjects cached for this level."), "\n")
	}
	pos := l.layout(w)
	grid := make([]strings.Builder, pos[len(pos)-1].row+1)
	widths := make([]int, len(grid))
	last := ""
	for i, it := range l.items {
		p := pos[i]
		t := it.Subject.Object
		if t == api.ObjectKanaVocabulary {
			t = api.ObjectVocabulary
		}
		if t != last {
			grid[p.row-2].WriteString(pHeading(typePlural(t)))
			last = t
		}
		stage := -1
		if it.Assignment != nil && it.Assignment.UnlockedAt != nil {
			stage = it.Assignment.SRSStage
		}
		st := lipgloss.NewStyle().Foreground(stageColor(stage))
		if stage >= 1 {
			st = st.Bold(true)
		}
		if i == l.cursor {
			st = pSel
		}
		if gap := p.x - widths[p.row]; gap > 0 {
			grid[p.row].WriteString(strings.Repeat(" ", gap))
			widths[p.row] += gap
		}
		grid[p.row].WriteString(st.Render(tileText(it.Subject)))
		widths[p.row] += p.w
	}
	lines := make([]string, len(grid))
	for i := range grid {
		lines[i] = " " + grid[i].String()
	}
	room := max(3, l.h-len(head)-3)
	cur := pos[l.cursor].row
	if cur < l.scroll {
		l.scroll = max(0, cur-2)
	}
	if cur >= l.scroll+room {
		l.scroll = cur - room + 1
	}
	view, off := pScroll(lines, l.scroll, room)
	l.scroll = off
	for len(view) < room {
		view = append(view, "")
	}
	it := l.items[l.cursor]
	stage := -1
	if it.Assignment != nil && it.Assignment.UnlockedAt != nil {
		stage = it.Assignment.SRSStage
	}
	sel := " " + pGlyph(it.Subject) + "  " + it.Subject.PrimaryMeaning() + "  " + it.Subject.PrimaryReading() + "  " + pStage(stage)
	legend := " " + sMuted.Render("colours: ") + pStage(-1) + " " + pStage(0) + " " +
		lipgloss.NewStyle().Foreground(cApprentice).Render("apprentice") + " " + lipgloss.NewStyle().Foreground(cGuru).Render("guru") + " " +
		lipgloss.NewStyle().Foreground(cMaster).Render("master") + " " + lipgloss.NewStyle().Foreground(cEnlight).Render("enlightened") + " " + pStage(9)
	return strings.Join(append(append(head, ""), append(view, "", sel, legend)...), "\n")
}

// ── Settings ─────────────────────────────────────────────────────────────

func (s *settingsScreen) plainView() string {
	w := s.w
	var lines []string
	section := ""
	curLine := 0
	for i, it := range settingsList {
		if it.section != section {
			if section != "" {
				lines = append(lines, "")
			}
			lines = append(lines, " "+pHeading(it.section))
			section = it.section
		}
		val := ""
		if it.value != nil {
			val = it.value(s.env.Settings)
		}
		row := "    " + padRight(strings.ToLower(it.label), 36) + val
		if i == s.cursor {
			curLine = len(lines)
			row = pSel.Render(padRight(row, w-1))
		}
		lines = append(lines, row)
	}
	cur := settingsList[s.cursor]
	foot := []string{"", " " + sMuted.Render(cur.desc)}
	if s.err != nil {
		foot = append(foot, " "+sDanger.Render("couldn't save: "+s.err.Error()))
	} else {
		foot = append(foot, " "+sMuted.Render("left/right or enter to change; saved to "+tildify(s.env.Paths.SettingsFile())))
	}
	room := max(3, s.h-len(foot))
	off := max(0, curLine-room+2)
	view, _ := pScroll(lines, off, room)
	for len(view) < room {
		view = append(view, "")
	}
	return strings.Join(append(view, foot...), "\n")
}

// ── Sign-in and first sync ───────────────────────────────────────────────

func (l *loginScreen) plainView() string {
	l.input.Prompt = "API token: "
	l.input.Placeholder = ""
	l.input.Width = 40
	lines := []string{
		"", " sumi: not signed in.", "",
		" Create a personal access token at",
		"     " + tokenURL + "   (ctrl+o opens it)",
		" and give it reviews:create, assignments:start, study_materials:create",
		" and study_materials:update for full functionality.", "",
		" " + l.input.View(),
	}
	switch {
	case l.busy:
		lines = append(lines, " checking token...")
	case l.err != "":
		lines = append(lines, " "+sDanger.Render(l.err))
	}
	lines = append(lines, "", sMuted.Render(" The token is stored in "+tildify(l.env.Paths.CredentialFile())+" (mode 0600)."))
	return strings.Join(lines, "\n")
}

func (s *setupScreen) plainView() string {
	lines := []string{"", " sumi: downloading your WaniKani data for offline use.", ""}
	for _, st := range setupStages {
		mark := "   "
		switch {
		case s.done[st]:
			mark = sSuccess.Render("ok ")
		case st == s.stage && s.err != nil:
			mark = sDanger.Render("!! ")
		case st == s.stage:
			mark = "-> "
		}
		row := " " + mark + padRight(strings.ToLower(st), 22)
		if c, ok := s.counts[st]; ok {
			row += fmt.Sprintf("%d/%d", c[0], c[1])
		}
		lines = append(lines, row)
	}
	if s.err != nil {
		lines = append(lines, "", " "+sDanger.Render("sync failed: "+s.err.Error()), " enter retries, esc signs out.")
	}
	return strings.Join(lines, "\n")
}

// stripANSI removes styling so a row can be re-rendered as a selection.
func stripANSI(s string) string { return ansi.Strip(s) }
