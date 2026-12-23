package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/twinklingwitch/sumi/internal/answer"
	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/kana"
	"github.com/twinklingwitch/sumi/internal/session"
	"github.com/twinklingwitch/sumi/internal/store"
)

type quizMode int

const (
	modeReview quizMode = iota
	modeLessonQuiz
	modePractice
)

func (m quizMode) label() string {
	switch m {
	case modeLessonQuiz:
		return "Lesson quiz"
	case modePractice:
		return "Practice"
	default:
		return "Reviews"
	}
}

type quizState int

const (
	stateAsking quizState = iota
	stateAnswered
	stateSynonym
)

// outcome records what happened to an item for the session summary.
type outcome struct {
	item      *session.Item
	fromStage int
	toStage   int
	queued    bool
	failed    string
}

type submitResultMsg struct {
	item    *session.Item
	toStage int
	queued  bool
	err     error
}

// quizFinishMsg asks the quiz to end (sent when an exit is confirmed).
type quizFinishMsg struct{}

// materialSavedMsg reports an edit to an item's notes or synonyms.
type materialSavedMsg struct {
	done   string // what to say when it worked
	queued bool   // kept on this computer for now
	err    error
}

// toast tells the user how the edit went.
func (m materialSavedMsg) toast() tea.Cmd {
	switch {
	case m.queued && lacksAccess(m.err):
		return toast("Saved on this computer only: your API token isn't allowed to edit notes and synonyms", toastWarn)
	case m.queued:
		return toast("Offline — "+m.done+", will sync later", toastWarn)
	case m.err != nil:
		return toast("WaniKani didn't accept that: "+shortErr(m.err), toastError)
	}
	return toast(strings.ToUpper(m.done[:1])+m.done[1:], toastSuccess)
}

type quizScreen struct {
	env   *Env
	w, h  int
	mode  quizMode
	title string
	sess  *session.Session

	item  *session.Item
	q     session.Question
	state quizState

	input    textinput.Model
	synInput textinput.Model
	answer   string
	result   answer.Result
	notice   string

	showInfo   bool
	infoScroll int

	outcomes map[*session.Item]*outcome
	order    []*session.Item
	started  time.Time
	inFlight int
	// pending is an item completed by the current answer. It is sent to
	// WaniKani only when the learner moves on, so the answer can be undone.
	pending *session.Item
	// sending holds items whose submission hasn't returned yet.
	sending   map[*session.Item]bool
	finishing bool

	// next builds a follow-up screen offered on the summary (lessons).
	next func() Screen
}

var quizKeys = struct {
	Submit, Next, Info, Audio, Synonym, WrapUp, Exit, Open, ScrollUp, ScrollDown, Undo key.Binding
}{
	Submit:     key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "submit")),
	Next:       key.NewBinding(key.WithKeys("enter", " "), key.WithHelp("enter", "next")),
	Info:       key.NewBinding(key.WithKeys("i", "f"), key.WithHelp("i", "item info")),
	Audio:      key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "play audio")),
	Synonym:    key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "add synonym")),
	WrapUp:     key.NewBinding(key.WithKeys("ctrl+t"), key.WithHelp("ctrl+t", "wrap up")),
	Exit:       key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "end session")),
	Open:       key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "open on web")),
	ScrollUp:   key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/↓", "scroll info")),
	ScrollDown: key.NewBinding(key.WithKeys("down", "j")),
	Undo:       key.NewBinding(key.WithKeys("u", "backspace", "ctrl+z"), key.WithHelp("u", "undo")),
}

func newQuiz(env *Env, mode quizMode, items []*session.Item, title string) *quizScreen {
	ti := textinput.New()
	ti.Prompt = ""
	ti.CharLimit = 80
	ti.Focus()
	syn := textinput.New()
	syn.Prompt = "+ "
	syn.PromptStyle = sAccent
	syn.Placeholder = "new synonym"
	syn.CharLimit = 64
	activeSize := env.Settings.ActiveQueueSize
	if mode == modeLessonQuiz {
		activeSize = len(items)
	}
	q := &quizScreen{
		env: env, mode: mode, title: title, input: ti, synInput: syn,
		sess: session.New(items, session.Options{
			ActiveSize:    activeSize,
			QuestionOrder: env.Settings.QuestionOrder,
			BackToBack:    env.Settings.BackToBack,
		}),
		outcomes: map[*session.Item]*outcome{},
		sending:  map[*session.Item]bool{},
		started:  time.Now(),
	}
	q.advance()
	return q
}

// newReviewSession builds a review session from currently due items.
func newReviewSession(env *Env) Screen {
	due := env.Store.AvailableReviews(time.Now())
	if len(due) == 0 {
		return nil
	}
	items := make([]*session.Item, 0, len(due))
	byID := map[int]*store.Assignment{}
	for i := range due {
		a := &due[i]
		sub := env.Store.Subject(a.SubjectID)
		if sub == nil {
			continue
		}
		byID[a.ID] = a
		items = append(items, session.NewItem(sub, a.ID, a.SRSStage))
	}
	session.OrderItems(items, env.Settings.ReviewOrder, byID, uint64(time.Now().UnixNano()))
	return newQuiz(env, modeReview, items, "Reviews")
}

func (q *quizScreen) Init() tea.Cmd    { return tea.Batch(textinput.Blink, q.prefetch()) }
func (q *quizScreen) SetSize(w, h int) { q.w, q.h = w, h }
func (q *quizScreen) Title() string    { return q.title }
func (q *quizScreen) FullScreen() bool { return true }
func (q *quizScreen) Capturing() bool  { return q.state != stateAnswered }

func (q *quizScreen) Keys() []key.Binding {
	switch q.state {
	case stateAsking:
		wk := quizKeys.WrapUp
		if q.sess.WrappingUp() {
			wk = key.NewBinding(key.WithKeys("ctrl+t"), key.WithHelp("ctrl+t", "resume"))
		}
		ks := []key.Binding{quizKeys.Submit}
		if q.mode != modeLessonQuiz {
			ks = append(ks, wk)
		}
		return append(ks, quizKeys.Exit)
	case stateSynonym:
		return []key.Binding{
			key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "save synonym")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		}
	}
	ks := []key.Binding{quizKeys.Next}
	if q.canUndo() {
		ks = append(ks, quizKeys.Undo)
	}
	ks = append(ks, quizKeys.Info)
	if q.item != nil && len(q.item.Subject.PronunciationAudios) > 0 {
		ks = append(ks, quizKeys.Audio)
	}
	if q.q == session.Meaning {
		ks = append(ks, quizKeys.Synonym)
	}
	if q.showInfo {
		ks = append(ks, quizKeys.ScrollUp)
	}
	return append(ks, quizKeys.Exit)
}

// prefetch warms the image cache for image-only radicals in the session.
func (q *quizScreen) prefetch() tea.Cmd {
	if q.env.assets == nil || !q.env.Settings.RenderRadicalArt {
		return nil
	}
	var cmds []tea.Cmd
	for _, it := range q.sess.Active() {
		if it.Subject.Characters == nil {
			if ci, ok := pickImage(it.Subject.CharacterImages); ok {
				cmds = append(cmds, q.env.assets.Load(ci))
			}
		}
	}
	return tea.Batch(cmds...)
}

func (q *quizScreen) advance() {
	it, qt, ok := q.sess.Next()
	if !ok {
		q.item = nil
		return
	}
	q.item, q.q = it, qt
	q.state = stateAsking
	q.answer, q.notice = "", ""
	q.result = answer.Result{}
	q.showInfo = false
	q.infoScroll = 0
	q.input.SetValue("")
	q.input.Placeholder = "Your answer"
	if qt == session.Reading {
		q.input.Placeholder = "答え"
	}
	q.input.Focus()
}

func (q *quizScreen) Update(msg tea.Msg) (Screen, tea.Cmd) {
	switch msg := msg.(type) {
	case submitResultMsg:
		q.inFlight--
		delete(q.sending, msg.item)
		if o := q.outcomes[msg.item]; o != nil {
			o.toStage, o.queued = msg.toStage, msg.queued
			if msg.err != nil && !msg.queued {
				o.failed = shortErr(msg.err)
			}
		}
		var cmds []tea.Cmd
		if msg.queued && lacksAccess(msg.err) {
			cmds = append(cmds, toast("Your API token isn't allowed to submit answers. This one is kept in the queue.", toastError))
		} else if msg.queued {
			cmds = append(cmds, toast("Offline — answer saved and will sync later", toastWarn))
		} else if msg.err != nil {
			cmds = append(cmds, toast("WaniKani rejected an answer: "+shortErr(msg.err), toastError))
		}
		if q.finishing && q.inFlight == 0 {
			cmds = append(cmds, q.finish())
		}
		return q, tea.Batch(cmds...)
	case quizFinishMsg:
		return q, q.finish()
	case materialSavedMsg:
		return q, msg.toast()
	case audioDoneMsg:
		if msg.err != nil {
			return q, toast(msg.err.Error(), toastWarn)
		}
		return q, nil
	case assetLoadedMsg:
		return q, nil
	case tea.KeyMsg:
		return q.handleKey(msg)
	}
	if q.state == stateAsking {
		var cmd tea.Cmd
		q.input, cmd = q.input.Update(msg)
		return q, cmd
	}
	return q, nil
}

func (q *quizScreen) handleKey(msg tea.KeyMsg) (Screen, tea.Cmd) {
	if q.item == nil {
		if msg.String() == "enter" || msg.String() == "esc" {
			return q, q.finish()
		}
		return q, nil
	}
	switch q.state {
	case stateSynonym:
		switch msg.String() {
		case "esc":
			q.state = stateAnswered
			return q, nil
		case "enter":
			syn := strings.TrimSpace(q.synInput.Value())
			q.state = stateAnswered
			if syn == "" {
				return q, nil
			}
			return q, addSynonym(q.env, q.item.Subject.ID, syn)
		}
		var cmd tea.Cmd
		q.synInput, cmd = q.synInput.Update(msg)
		return q, cmd

	case stateAsking:
		switch {
		case key.Matches(msg, quizKeys.Exit):
			return q, q.confirmExit()
		case key.Matches(msg, quizKeys.WrapUp) && q.mode != modeLessonQuiz:
			if q.sess.WrappingUp() {
				q.sess.Unwrap()
				return q, toast("Wrap-up cancelled", toastInfo)
			}
			q.sess.WrapUp()
			return q, toast(fmt.Sprintf("Wrapping up — %s left", plural(q.sess.Remaining(), "item")), toastInfo)
		case key.Matches(msg, quizKeys.Submit):
			return q, q.submit()
		}
		var cmd tea.Cmd
		q.input, cmd = q.input.Update(msg)
		if q.q == session.Reading {
			// Convert up to the cursor only, so that fixing a letter in the
			// middle doesn't throw the cursor to the end.
			v := []rune(q.input.Value())
			at := min(q.input.Position(), len(v))
			head := string(v[:at])
			if conv := kana.ToHiragana(head, false); conv != head {
				q.input.SetValue(conv + string(v[at:]))
				q.input.SetCursor(len([]rune(conv)))
			}
		}
		if q.notice != "" && q.result.Verdict == answer.Retry {
			q.notice = ""
		}
		return q, cmd

	case stateAnswered:
		switch {
		case key.Matches(msg, quizKeys.Next):
			send := q.flush()
			q.advance()
			if q.item == nil {
				return q, tea.Batch(send, q.finish())
			}
			return q, tea.Batch(send, q.prefetch())
		case key.Matches(msg, quizKeys.Undo):
			return q, q.undo()
		case key.Matches(msg, quizKeys.Info):
			q.showInfo = !q.showInfo
			q.infoScroll = 0
		case key.Matches(msg, quizKeys.ScrollDown):
			q.infoScroll++
		case key.Matches(msg, quizKeys.ScrollUp):
			q.infoScroll = max(0, q.infoScroll-1)
		case key.Matches(msg, quizKeys.Audio):
			return q, q.playAudio()
		case key.Matches(msg, quizKeys.Synonym) && q.q == session.Meaning:
			q.state = stateSynonym
			q.synInput.SetValue("")
			if !q.result.Passed() {
				q.synInput.SetValue(strings.TrimSpace(q.answer))
			}
			q.synInput.Focus()
			return q, textinput.Blink
		case key.Matches(msg, quizKeys.Open):
			if u := q.item.Subject.DocumentURL; u != "" {
				return q, openURL(u)
			}
		case key.Matches(msg, quizKeys.Exit):
			return q, q.confirmExit()
		case msg.String() == "ctrl+t" && q.mode != modeLessonQuiz:
			if q.sess.WrappingUp() {
				q.sess.Unwrap()
			} else {
				q.sess.WrapUp()
			}
		}
	}
	return q, nil
}

func (q *quizScreen) playAudio() tea.Cmd {
	if q.item == nil || q.env.assets == nil {
		return nil
	}
	au, ok := pickAudio(q.item.Subject, q.env.Settings.VoicePreference)
	if !ok {
		return toast("No audio for this item", toastInfo)
	}
	return q.env.assets.playAudio(au, q.env.Settings.AudioPlayer)
}

func (q *quizScreen) submit() tea.Cmd {
	raw := q.input.Value()
	sub := q.item.Subject
	var res answer.Result
	if q.q == session.Reading {
		raw = kana.ToHiragana(raw, true)
		q.input.SetValue(raw)
		res = answer.CheckReading(&sub.Subject, raw)
	} else {
		res = answer.CheckMeaning(&sub.Subject, q.env.Store.Synonyms(sub.ID), raw)
	}
	q.result = res
	if res.Verdict == answer.Retry {
		q.notice = res.Message
		return nil
	}
	q.answer = raw
	q.state = stateAnswered
	q.input.Blur()
	q.notice = res.Message
	if !res.Passed() && q.env.Settings.AutoExpandInfo {
		q.showInfo = true
	}
	it, finished := q.sess.Answer(res.Passed())
	if _, ok := q.outcomes[it]; !ok {
		q.outcomes[it] = &outcome{item: it, fromStage: it.SRSStage, toStage: it.SRSStage}
		q.order = append(q.order, it)
	}
	var cmds []tea.Cmd
	if q.q == session.Reading && res.Passed() && q.env.Settings.AutoplayAudio && len(sub.PronunciationAudios) > 0 {
		cmds = append(cmds, q.playAudio())
	}
	if finished {
		// Held until the learner moves on, so a typo can still be undone.
		q.pending = it
		q.outcomes[it].toStage = q.expectedStage(it)
	}
	return tea.Batch(cmds...)
}

func (q *quizScreen) canUndo() bool {
	return q.state == stateAnswered && q.env.Settings.AllowUndo && q.sess.CanUndo()
}

// undo takes back the last answer and puts it back in the field for editing.
func (q *quizScreen) undo() tea.Cmd {
	if !q.env.Settings.AllowUndo {
		return toast("Undo is turned off (allow_undo in settings)", toastInfo)
	}
	it := q.item
	if q.state != stateAnswered || it == nil || !q.sess.Undo() {
		return nil
	}
	if q.pending == it {
		q.pending = nil
	}
	if it.AnsweredQuestion == 0 {
		delete(q.outcomes, it)
		for i, o := range q.order {
			if o == it {
				q.order = append(q.order[:i], q.order[i+1:]...)
				break
			}
		}
	} else if o := q.outcomes[it]; o != nil {
		o.toStage = o.fromStage
	}
	q.state = stateAsking
	q.result = answer.Result{}
	q.notice = ""
	q.showInfo = false
	q.infoScroll = 0
	q.input.SetValue(q.answer)
	q.input.CursorEnd()
	q.input.Focus()
	return textinput.Blink
}

// flush sends the held item, if any.
func (q *quizScreen) flush() tea.Cmd {
	if q.pending == nil {
		return nil
	}
	it := q.pending
	q.pending = nil
	return q.complete(it)
}

// persistPending queues the held item for the next sync. It is used when
// the program exits before the item could be sent.
func (q *quizScreen) persistPending() {
	items := make([]*session.Item, 0, len(q.sending)+1)
	if q.pending != nil {
		items = append(items, q.pending)
		q.pending = nil
	}
	// A submission still in flight may or may not reach WaniKani; queue it
	// anyway. If it did arrive, the queued copy is declined and dropped.
	for it := range q.sending {
		items = append(items, it)
	}
	q.sending = map[*session.Item]bool{}
	for _, it := range items {
		q.queue(it)
	}
}

func (q *quizScreen) queue(it *session.Item) {
	if q.mode != modePractice {
		q.env.Store.Enqueue(q.pendingOp(it, time.Now()))
	}
}

// pendingOp describes the write that records it.
func (q *quizScreen) pendingOp(it *session.Item, at time.Time) store.PendingOp {
	op := store.PendingOp{Kind: store.OpStart, AssignmentID: it.AssignmentID, SubjectID: it.Subject.ID, CreatedAt: at}
	if q.mode == modeReview {
		op.Kind = store.OpReview
		op.IncorrectMeaning, op.IncorrectReading = it.MeaningWrong, it.ReadingWrong
	}
	return op
}

// expectedStage is where it should land, before WaniKani confirms.
func (q *quizScreen) expectedStage(it *session.Item) int {
	switch q.mode {
	case modeReview:
		return session.ProjectedStage(it.SRSStage, it.MeaningWrong, it.ReadingWrong)
	case modeLessonQuiz:
		return 1
	}
	return it.SRSStage
}

// complete sends a finished item to WaniKani, or queues it when that isn't
// possible right now. Practice has nothing to send.
func (q *quizScreen) complete(it *session.Item) tea.Cmd {
	if q.mode == modePractice {
		return nil
	}
	proj := q.expectedStage(it)
	q.outcomes[it].toStage = proj
	q.inFlight++
	q.sending[it] = true
	env, client, gen := q.env, q.env.Client, q.env.Store.Generation()
	op := q.pendingOp(it, time.Now())
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var stage int
		var apply func()
		var err error
		if op.Kind == store.OpReview {
			var res *api.ReviewResult
			res, err = client.CreateReview(ctx, api.ReviewInput{
				AssignmentID:            op.AssignmentID,
				IncorrectMeaningAnswers: op.IncorrectMeaning,
				IncorrectReadingAnswers: op.IncorrectReading,
				CreatedAt:               &op.CreatedAt,
			})
			if err == nil {
				stage, apply = res.Data.EndingSRSStage, func() { env.Store.ApplyReviewResult(res) }
			}
		} else {
			var res *api.Resource[api.Assignment]
			res, err = client.StartAssignment(ctx, op.AssignmentID, &op.CreatedAt)
			if err == nil {
				stage, apply = res.Data.SRSStage, func() { env.Store.PutAssignment(*res) }
			}
		}
		if err != nil {
			env.Log.Printf("submitting %s for assignment %d: %v", op.Kind, op.AssignmentID, err)
		}
		switch {
		case env.Store.Generation() != gen:
			// Signed out meanwhile: the result belongs to another account.
			return submitResultMsg{item: it, toStage: proj}
		case err == nil:
			apply()
			_ = env.Store.SaveProgress()
			return submitResultMsg{item: it, toStage: stage}
		case isTransient(err) || lacksAccess(err):
			env.Store.Enqueue(op)
			return submitResultMsg{item: it, toStage: proj, queued: true, err: err}
		}
		return submitResultMsg{item: it, toStage: it.SRSStage, err: err}
	}
}

// lacksAccess reports whether the token, not the answer, was refused. The
// answer is still good once the token is replaced.
func lacksAccess(err error) bool {
	return errors.Is(err, api.ErrForbidden) || errors.Is(err, api.ErrUnauthorized)
}

func isTransient(err error) bool {
	var apiErr *api.Error
	if errors.As(err, &apiErr) {
		return apiErr.Temporary()
	}
	return !errors.Is(err, api.ErrNotFound) && !errors.Is(err, api.ErrForbidden) && !errors.Is(err, api.ErrUnauthorized)
}

func (q *quizScreen) confirmExit() tea.Cmd {
	done := len(q.sess.Completed())
	if !q.env.Settings.ConfirmQuit || len(q.order) == 0 {
		return q.finish()
	}
	body := fmt.Sprintf("%s completed and saved.", plural(done, "item"))
	half := 0
	for _, it := range q.order {
		if !it.Done() {
			half++
		}
	}
	if half > 0 {
		body += fmt.Sprintf(" %s half-answered will return to the queue.", plural(half, "item"))
	}
	if q.mode == modeLessonQuiz {
		body += " Lessons only count once their quiz is passed."
	}
	return func() tea.Msg {
		return confirmMsg{title: "End " + strings.ToLower(q.mode.label()) + "?", body: body, yes: func() tea.Msg { return quizFinishMsg{} }}
	}
}

func (q *quizScreen) finish() tea.Cmd {
	send := q.flush()
	if q.inFlight > 0 {
		q.finishing = true
		q.item = nil // shows "Saving your answers…"
		return send
	}
	var outs []*outcome
	for _, it := range q.order {
		if it.Done() {
			outs = append(outs, q.outcomes[it])
		}
	}
	if len(outs) == 0 {
		return tea.Batch(pop, changed)
	}
	sum := newSummary(q.env, q.mode, outs, time.Since(q.started), q.next)
	return func() tea.Msg { return replaceMsg{screen: sum, from: q} }
}

// saveMaterial records an edit to an item's notes or synonyms.
func saveMaterial(env *Env, op store.PendingOp, done string) tea.Cmd {
	client, gen := env.Client, env.Store.Generation()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		queued, err := env.Store.SaveMaterial(ctx, client, op)
		if err != nil {
			env.Log.Printf("saving notes or synonyms for subject %d: %v", op.SubjectID, err)
		}
		if env.Store.Generation() != gen {
			return nil // signed out meanwhile
		}
		return materialSavedMsg{done: done, queued: queued, err: err}
	}
}

func addSynonym(env *Env, subjectID int, syn string) tea.Cmd {
	return saveMaterial(env, store.PendingOp{SubjectID: subjectID, AddSynonyms: []string{syn}}, fmt.Sprintf("added “%s” as a synonym", syn))
}

// ── View ─────────────────────────────────────────────────────────────────

func (q *quizScreen) View() string {
	if plain {
		return q.plainView()
	}
	if q.item == nil {
		msg := sTitle.Render("Session complete") + "\n" + sMuted.Render("Saving your answers…")
		return lipgloss.Place(q.w, q.h, lipgloss.Center, lipgloss.Center, msg)
	}
	w := q.w
	sub := q.item.Subject

	// Status bar.
	stats := q.sess.Stats()
	done := len(q.sess.Completed())
	total := done + q.sess.Remaining()
	acc := "—"
	if stats.QuestionsAsked > 0 {
		acc = pct(float64(stats.QuestionsAsked-stats.QuestionsWrong) / float64(stats.QuestionsAsked))
	}
	left := sBold.Render(q.mode.label()) + sMuted.Render(fmt.Sprintf("   %d / %d", done, total))
	right := sMuted.Render("accuracy ") + sText.Render(acc) + sMuted.Render("   remaining ") + sText.Render(fmt.Sprint(q.sess.Remaining()))
	if q.sess.WrappingUp() {
		right = badge("WRAP-UP", cWarnB) + "  " + right
	}
	if q.mode == modePractice {
		right = sFaint.Render("no SRS effect") + "   " + right
	}
	gap := w - 4 - lipgloss.Width(left) - lipgloss.Width(right)
	status := "  " + left + strings.Repeat(" ", max(1, gap)) + right
	frac := 0.0
	if total > 0 {
		frac = float64(done) / float64(total)
	}
	bar := "  " + progressBar(w-4, frac, cAccent)

	// Subject block.
	cardH := max(7, min(13, (q.h-18)/2))
	if q.showInfo {
		cardH = 5
	}
	block := q.env.bigGlyph(sub, w-4, cardH, false)
	if q.env.Settings.ShowSRSIndicator && q.mode == modeReview {
		tag := lipgloss.NewStyle().Foreground(cOnColor).Background(typeColor(sub.Object)).Render(stageName(q.item.SRSStage) + " ")
		block = overlay(block, tag, w-4-lipgloss.Width(tag), 0)
	}
	lvl := lipgloss.NewStyle().Foreground(cOnColor).Background(typeColor(sub.Object)).Render(fmt.Sprintf(" Lv %d", sub.Level))
	block = overlay(block, lvl, 0, 0)
	block = lipgloss.NewStyle().PaddingLeft(2).Render(block)

	// Prompt bar.
	qLabel := typeName(sub.Object) + " " + strings.ToLower(q.q.String())
	var promptStyle lipgloss.Style
	if q.q == session.Reading {
		promptStyle = lipgloss.NewStyle().Background(lipgloss.Color("#2B2622")).Foreground(lipgloss.Color("#F5F1EA"))
	} else {
		promptStyle = lipgloss.NewStyle().Background(lipgloss.Color("#E9E4DB")).Foreground(lipgloss.Color("#24201C"))
	}
	prompt := "  " + promptStyle.Bold(true).Width(w-4).Align(lipgloss.Center).Render(qLabel)

	// Answer field.
	fieldW := min(56, w-8)
	var field string
	switch q.state {
	case stateAsking, stateSynonym:
		border := cBorder
		if q.result.Verdict == answer.Retry && q.notice != "" {
			border = cWarn
		} else if q.state == stateAsking {
			border = cAccent
		}
		q.input.Width = fieldW - 4
		inner := q.input.View()
		if q.state == stateSynonym {
			inner = sMuted.Render(q.answer)
		}
		field = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(border).Padding(0, 1).Width(fieldW).Render(inner)
	case stateAnswered:
		bg := cSuccessB
		icon := "✓"
		if q.result.Verdict == answer.Close {
			bg = cSuccessB
			icon = "≈"
		}
		if !q.result.Passed() {
			bg, icon = cDangerB, "✕"
		}
		txt := q.answer
		if strings.TrimSpace(txt) == "" {
			txt = "—"
		}
		field = lipgloss.NewStyle().Background(bg).Foreground(cOnColor).Bold(true).Padding(1, 2).Width(fieldW + 2).Align(lipgloss.Center).
			Render(icon + "  " + txt)
	}
	field = lipgloss.PlaceHorizontal(w, lipgloss.Center, field)

	// Notice line.
	var notice string
	switch {
	case q.state == stateAsking && q.notice != "":
		notice = sWarn.Render("⚠ " + q.notice)
	case q.state == stateAnswered && !q.result.Passed():
		notice = sDanger.Render("Incorrect") + sMuted.Render("  ·  expected ") + sBold.Render(q.result.Expected)
	case q.state == stateAnswered && q.result.Verdict == answer.Close:
		notice = sWarn.Render(q.notice)
	case q.state == stateAnswered:
		notice = sSuccess.Render("Correct")
		if q.item.Done() && q.mode == modeReview {
			o := q.outcomes[q.item]
			notice += sMuted.Render("  ·  ") + srsChange(o.fromStage, o.toStage)
		}
	case q.state == stateSynonym:
		notice = q.synInput.View()
	}
	notice = lipgloss.PlaceHorizontal(w, lipgloss.Center, notice)

	parts := []string{"", status, bar, "", block, prompt, "", field, notice}
	used := lipgloss.Height(strings.Join(parts, "\n"))
	if q.showInfo && q.state != stateAsking {
		infoH := max(3, q.h-used-1)
		parts = append(parts, q.infoPanel(w-4, infoH))
	} else if q.state == stateAnswered {
		parts = append(parts, "", lipgloss.PlaceHorizontal(w, lipgloss.Center, sFaint.Render("press i for item details")))
	}
	return strings.Join(parts, "\n")
}

// srsChange renders "Apprentice II → Apprentice III".
func srsChange(from, to int) string {
	arrow := sSuccess.Render(" ▲ ")
	if to < from {
		arrow = sDanger.Render(" ▼ ")
	}
	fs := lipgloss.NewStyle().Foreground(stageColor(from)).Render(stageName(from))
	ts := lipgloss.NewStyle().Foreground(stageColor(to)).Bold(true).Render(stageName(to))
	return fs + arrow + ts
}

// infoPanel renders item details relevant to the current question.
func (q *quizScreen) infoPanel(w, h int) string {
	content := subjectInfo(q.env, q.item.Subject, q.q, w-4)
	lines := strings.Split(content, "\n")
	maxScroll := max(0, len(lines)-(h-2))
	q.infoScroll = min(q.infoScroll, maxScroll)
	view := lines[q.infoScroll:min(len(lines), q.infoScroll+h-2)]
	more := ""
	if q.infoScroll < maxScroll {
		more = sFaint.Render(" ↓ more")
	}
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cBorder).Padding(0, 1).Width(w).
		Render(strings.Join(view, "\n") + more)
	return lipgloss.NewStyle().PaddingLeft(2).Render(box)
}

// subjectInfo renders meanings, readings and mnemonics, emphasising the
// section for the question type.
func subjectInfo(env *Env, sub *store.Subject, focus session.Question, w int) string {
	var b []string
	meaningSec := []string{sSection.Render("Meaning")}
	var alts []string
	for _, m := range sub.Meanings {
		if !m.Primary && m.AcceptedAnswer {
			alts = append(alts, m.Meaning)
		}
	}
	for _, a := range sub.AuxiliaryMeanings {
		if a.Type == "whitelist" {
			alts = append(alts, a.Meaning)
		}
	}
	meaningSec = append(meaningSec, kv("Primary", sBold.Render(sub.PrimaryMeaning()), 14))
	if len(alts) > 0 {
		meaningSec = append(meaningSec, kv("Alternatives", sText.Render(strings.Join(alts, ", ")), 14))
	}
	if syn := env.Store.Synonyms(sub.ID); len(syn) > 0 {
		meaningSec = append(meaningSec, kv("Your synonyms", sAccent.Render(strings.Join(syn, ", ")), 14))
	}
	if sub.Object == api.ObjectRadical {
		meaningSec[0] = sSection.Render("Name")
	}
	meaningSec = append(meaningSec, "", renderMarkup(sub.MeaningMnemonic, w))
	if sub.MeaningHint != "" {
		meaningSec = append(meaningSec, "", sLabel.Render("HINT  ")+renderMarkup(sub.MeaningHint, w-6))
	}
	if m := env.Store.StudyMaterial(sub.ID); m != nil && m.MeaningNote != nil && *m.MeaningNote != "" {
		meaningSec = append(meaningSec, "", sLabel.Render("NOTE  ")+sText.Render(*m.MeaningNote))
	}

	var readingSec []string
	if len(sub.Readings) > 0 {
		readingSec = append(readingSec, sSection.Render("Reading"))
		readingSec = append(readingSec, readingsLine(sub, w)...)
		if sub.ReadingMnemonic != "" {
			readingSec = append(readingSec, "", renderMarkup(sub.ReadingMnemonic, w))
		}
		if sub.ReadingHint != "" {
			readingSec = append(readingSec, "", sLabel.Render("HINT  ")+renderMarkup(sub.ReadingHint, w-6))
		}
		if m := env.Store.StudyMaterial(sub.ID); m != nil && m.ReadingNote != nil && *m.ReadingNote != "" {
			readingSec = append(readingSec, "", sLabel.Render("NOTE  ")+sText.Render(*m.ReadingNote))
		}
		if len(sub.PronunciationAudios) > 0 {
			readingSec = append(readingSec, "", sFaint.Render("♪ press p to hear the pronunciation"))
		}
	}
	if focus == session.Reading && len(readingSec) > 0 {
		b = append(b, readingSec...)
		b = append(b, "", hrule(w), "")
		b = append(b, meaningSec...)
	} else {
		b = append(b, meaningSec...)
		if len(readingSec) > 0 {
			b = append(b, "", hrule(w), "")
			b = append(b, readingSec...)
		}
	}
	if comps := env.Store.Subjects(sub.ComponentSubjectIDs); len(comps) > 0 {
		var chips []string
		for _, c := range comps {
			chips = append(chips, chip(c, false)+" "+sMuted.Render(c.PrimaryMeaning()))
		}
		b = append(b, "", sLabel.Render("COMPONENTS"), joinWrapped(chips, w, "   "))
	}
	return strings.Join(b, "\n")
}

// readingsLine renders kanji readings grouped by type, or vocab readings.
func readingsLine(sub *store.Subject, w int) []string {
	if sub.Object != api.ObjectKanji {
		var rs []string
		for _, r := range sub.Readings {
			st := sMuted
			if r.AcceptedAnswer {
				st = sBold
			}
			rs = append(rs, st.Render(r.Reading))
		}
		return []string{kv("Reading", strings.Join(rs, sMuted.Render(", ")), 14)}
	}
	groups := []struct{ typ, label string }{{"onyomi", "On'yomi"}, {"kunyomi", "Kun'yomi"}, {"nanori", "Nanori"}}
	var out []string
	for _, g := range groups {
		var rs []string
		for _, r := range sub.Readings {
			if r.Type != g.typ {
				continue
			}
			st := sMuted
			if r.AcceptedAnswer {
				st = sBold
			}
			rs = append(rs, st.Render(r.Reading))
		}
		if len(rs) == 0 {
			continue
		}
		label := g.label
		out = append(out, kv(label, strings.Join(rs, sMuted.Render("、")), 14))
	}
	return out
}
