package demo

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/twinklingwitch/sumi/internal/api"
)

// Token is the API token accepted by the demo server.
const Token = "00000000-0000-4000-8000-000000000000"

// srsIntervals approximates WaniKani's standard SRS timings per stage.
var srsIntervals = map[int]time.Duration{
	1: 4 * time.Hour, 2: 8 * time.Hour, 3: 23 * time.Hour, 4: 47 * time.Hour,
	5: 167 * time.Hour, 6: 335 * time.Hour, 7: 719 * time.Hour, 8: 2879 * time.Hour,
}

// Server is a stateful fake of the WaniKani API.
type Server struct {
	mu       sync.Mutex
	base     string
	pageSize int

	user        api.Resource[api.User]
	subjects    []api.Resource[api.Subject]
	assignments map[int]*api.Resource[api.Assignment]
	stats       map[int]*api.Resource[api.ReviewStatistic] // by subject
	materials   map[int]*api.Resource[api.StudyMaterial]
	levels      []api.Resource[api.LevelProgression]
	nextID      int

	http *httptest.Server
}

// Start launches the demo API on a loopback port.
func Start() *Server {
	s := &Server{pageSize: 25, nextID: 900000}
	s.http = httptest.NewServer(http.HandlerFunc(s.serve))
	s.base = s.http.URL + "/v2"
	s.seed(time.Now())
	return s
}

// URL returns the API base URL (…/v2).
func (s *Server) URL() string { return s.base }

// Close stops the server.
func (s *Server) Close() { s.http.Close() }

func ptr[T any](v T) *T { return &v }

func (s *Server) seed(now time.Time) {
	r := rand.New(rand.NewPCG(7, 11))
	day := 24 * time.Hour
	started := now.Add(-34 * day)

	s.user = api.Resource[api.User]{
		ID: 1, Object: "user", DataUpdatedAt: now,
		Data: api.User{
			ID: "demo-0000", Username: "demo", Level: 3, ProfileURL: "https://www.wanikani.com/users/demo",
			StartedAt:    started,
			Subscription: api.Subscription{Active: true, Type: "lifetime", MaxLevelGranted: 60},
			Preferences: api.UserPreferences{
				LessonsBatchSize: 5, LessonsPresentationOrder: "ascending_level_then_subject",
				ReviewsPresentationOrder: "shuffled", ReviewsDisplaySRSIndicator: true,
			},
		},
	}

	// Subjects, with amalgamations derived from components.
	amalg := map[int][]int{}
	for _, f := range fixtures {
		for _, c := range f.comps {
			amalg[c] = append(amalg[c], f.id)
		}
	}
	pos := map[int]int{}
	for _, f := range fixtures {
		pos[f.level]++
		sub := api.Subject{
			CreatedAt: started.Add(-365 * day), Level: f.level, LessonPosition: pos[f.level],
			Slug: f.slug, SpacedRepetitionSystemID: 1,
			DocumentURL:            "https://www.wanikani.com/" + f.obj,
			ComponentSubjectIDs:    f.comps,
			AmalgamationSubjectIDs: amalg[f.id],
			VisuallySimilarIDs:     f.similar,
			PartsOfSpeech:          f.pos,
			MeaningHint:            f.mh,
			ReadingHint:            f.rh,
		}
		if f.chars != "" {
			sub.Characters = ptr(f.chars)
			if sub.Slug == "" {
				sub.Slug = f.chars
			}
		}
		if f.image {
			sub.CharacterImages = []api.CharacterImage{{
				URL: s.http.URL + "/assets/" + f.slug + ".svg", ContentType: "image/svg+xml",
				Metadata: json.RawMessage(`{"inline_styles":false}`),
			}}
		}
		for i, m := range f.meanings {
			sub.Meanings = append(sub.Meanings, api.Meaning{Meaning: m, Primary: i == 0, AcceptedAnswer: true})
		}
		for _, a := range f.aux {
			sub.AuxiliaryMeanings = append(sub.AuxiliaryMeanings, api.AuxiliaryMeaning{Meaning: a, Type: "whitelist"})
		}
		primarySet := false
		for _, rr := range f.readings {
			accepted := f.obj != kj || rr.typ == f.emph
			primary := accepted && !primarySet
			if primary {
				primarySet = true
			}
			sub.Readings = append(sub.Readings, api.Reading{Reading: rr.r, Type: rr.typ, AcceptedAnswer: accepted, Primary: primary})
		}
		for _, c := range f.ctx {
			sub.ContextSentences = append(sub.ContextSentences, api.ContextSentence{JA: c[0], EN: c[1]})
		}
		sub.MeaningMnemonic, sub.ReadingMnemonic = f.mm, f.rm
		if f.obj == vc || f.obj == kana {
			s.fillVocabMnemonics(&sub, f)
		}
		obj := f.obj
		s.subjects = append(s.subjects, api.Resource[api.Subject]{
			ID: f.id, Object: obj, URL: fmt.Sprintf("%s/subjects/%d", s.base, f.id),
			DataUpdatedAt: started.Add(-30 * day), Data: sub,
		})
	}
	sort.Slice(s.subjects, func(i, j int) bool { return s.subjects[i].ID < s.subjects[j].ID })

	// Assignments: a learner a few weeks into level 3.
	s.assignments = map[int]*api.Resource[api.Assignment]{}
	s.stats = map[int]*api.Resource[api.ReviewStatistic]{}
	s.materials = map[int]*api.Resource[api.StudyMaterial]{}
	due := 0
	for i, sub := range s.subjects {
		f := fixtures[indexOf(sub.ID)]
		stage, ok := s.pickStage(r, f)
		if !ok {
			continue
		}
		unlocked := started.Add(time.Duration(f.level-1) * 11 * day)
		a := api.Assignment{
			CreatedAt: unlocked, SubjectID: sub.ID, SubjectType: sub.Object,
			SRSStage: stage, UnlockedAt: ptr(unlocked),
		}
		if stage > 0 {
			st := unlocked.Add(time.Duration(r.IntN(20)+1) * time.Hour)
			a.StartedAt = ptr(st)
			if stage >= 5 {
				a.PassedAt = ptr(st.Add(4 * day))
			}
			if stage == 9 {
				a.BurnedAt = ptr(now.Add(-2 * day))
			} else {
				// Spread availability: a handful due now, the rest over the week.
				var avail time.Time
				if due < 22 && (stage < 7 || r.IntN(3) == 0) && r.IntN(5) < 3 {
					avail = now.Add(-time.Duration(r.IntN(300)+1) * time.Minute)
					due++
				} else {
					avail = now.Add(time.Duration(r.IntN(int(min(srsIntervals[stage], 7*day)/time.Minute))+20) * time.Minute)
				}
				a.AvailableAt = ptr(avail.Truncate(time.Hour))
			}
			// Statistics
			mc := stage + r.IntN(3)
			mi := r.IntN(2)
			rc, ri := 0, 0
			if sub.Object == kj || sub.Object == vc {
				rc = stage + r.IntN(2)
				ri = r.IntN(3)
			}
			ms, rs := min(stage, mc), min(stage, rc)
			if i%9 == 4 && stage <= 4 { // leeches
				mi, ri, ms, rs = 5+r.IntN(3), 4, 1, 1
			}
			pct := 100
			if tot := mc + mi + rc + ri; tot > 0 {
				pct = (mc + rc) * 100 / tot
			}
			s.stats[sub.ID] = &api.Resource[api.ReviewStatistic]{
				ID: 50000 + sub.ID, Object: "review_statistic", DataUpdatedAt: now.Add(-time.Duration(r.IntN(72)) * time.Hour),
				Data: api.ReviewStatistic{
					CreatedAt: st, SubjectID: sub.ID, SubjectType: sub.Object,
					MeaningCorrect: mc, MeaningIncorrect: mi, MeaningCurrentStreak: ms, MeaningMaxStreak: max(ms, mc/2),
					ReadingCorrect: rc, ReadingIncorrect: ri, ReadingCurrentStreak: rs, ReadingMaxStreak: max(rs, rc/2),
					PercentageCorrect: pct,
				},
			}
		}
		id := 20000 + sub.ID
		s.assignments[id] = &api.Resource[api.Assignment]{ID: id, Object: "assignment", DataUpdatedAt: now.Add(-time.Hour), Data: a}
	}

	// A study material with a synonym, to show the feature.
	s.materials[70001] = &api.Resource[api.StudyMaterial]{
		ID: 70001, Object: "study_material", DataUpdatedAt: now.Add(-48 * time.Hour),
		Data: api.StudyMaterial{CreatedAt: now.Add(-48 * time.Hour), SubjectID: 1012, SubjectType: vc,
			MeaningSynonyms: []string{"grown-up"}, MeaningNote: ptr("Irregular reading: not だいじん!")},
	}

	lv := func(level int, unlock, start, pass time.Time, done bool) api.Resource[api.LevelProgression] {
		lp := api.LevelProgression{CreatedAt: unlock, Level: level, UnlockedAt: ptr(unlock), StartedAt: ptr(start)}
		if done {
			lp.PassedAt = ptr(pass)
		}
		return api.Resource[api.LevelProgression]{ID: 80000 + level, Object: "level_progression", DataUpdatedAt: now, Data: lp}
	}
	s.levels = []api.Resource[api.LevelProgression]{
		lv(1, started, started.Add(2*time.Hour), started.Add(10*day+5*time.Hour), true),
		lv(2, started.Add(10*day+5*time.Hour), started.Add(10*day+9*time.Hour), started.Add(19*day+3*time.Hour), true),
		lv(3, started.Add(19*day+3*time.Hour), started.Add(19*day+6*time.Hour), time.Time{}, false),
	}
}

func indexOf(id int) int {
	for i, f := range fixtures {
		if f.id == id {
			return i
		}
	}
	return -1
}

// pickStage chooses a plausible SRS stage; ok=false means still locked.
func (s *Server) pickStage(r *rand.Rand, f fx) (int, bool) {
	switch f.level {
	case 1:
		switch f.obj {
		case rad:
			return []int{7, 8, 8, 9}[r.IntN(4)], true
		case kj:
			return 5 + r.IntN(4), true
		default:
			return 4 + r.IntN(4), true
		}
	case 2:
		switch f.obj {
		case rad:
			return 5 + r.IntN(2), true
		case kj:
			return 2 + r.IntN(4), true
		default:
			return 1 + r.IntN(4), true
		}
	default:
		switch f.obj {
		case rad:
			if f.id%3 == 0 {
				return 1 + r.IntN(2), true
			}
			return 0, true
		case kana:
			return 0, true
		case kj:
			if f.id == 115 || f.id == 116 {
				return 0, true
			}
			return 0, false
		default:
			return 0, false
		}
	}
}

func (s *Server) fillVocabMnemonics(sub *api.Subject, f fx) {
	var parts []string
	for _, c := range f.comps {
		if cf := indexOf(c); cf >= 0 {
			parts = append(parts, fmt.Sprintf("<kanji>%s</kanji> (%s)", fixtures[cf].chars, strings.ToLower(fixtures[cf].meanings[0])))
		}
	}
	if sub.MeaningMnemonic == "" {
		if len(parts) > 0 {
			sub.MeaningMnemonic = fmt.Sprintf("Built from %s, this word means <vocabulary>%s</vocabulary>.",
				strings.Join(parts, " and "), strings.ToLower(f.meanings[0]))
		} else {
			sub.MeaningMnemonic = fmt.Sprintf("This word means <vocabulary>%s</vocabulary>.", strings.ToLower(f.meanings[0]))
		}
	}
	if sub.ReadingMnemonic == "" && len(f.readings) > 0 {
		sub.ReadingMnemonic = fmt.Sprintf("This word is read <reading>%s</reading>. If you know the kanji's readings, it follows the pattern you'd expect.",
			f.readings[0].r)
	}
}

// ── HTTP ─────────────────────────────────────────────────────────────────

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/assets/") {
		if r.URL.Path == "/assets/barb.svg" {
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = w.Write([]byte(barbSVG))
			return
		}
		http.NotFound(w, r)
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+Token {
		writeErr(w, http.StatusUnauthorized, "Unauthorized. Nice try.")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("RateLimit-Limit", "60")
	w.Header().Set("RateLimit-Remaining", "59")
	w.Header().Set("RateLimit-Reset", strconv.FormatInt(time.Now().Add(time.Minute).Unix(), 10))
	path := strings.TrimPrefix(r.URL.Path, "/v2/")
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && path == "user":
		writeJSON(w, s.user)
	case r.Method == http.MethodGet && path == "subjects":
		list(s, w, r, s.subjects)
	case r.Method == http.MethodGet && path == "assignments":
		list(s, w, r, values(s.assignments))
	case r.Method == http.MethodGet && path == "review_statistics":
		list(s, w, r, values(s.stats))
	case r.Method == http.MethodGet && path == "study_materials":
		all := values(s.materials)
		if want := r.URL.Query().Get("subject_ids"); want != "" {
			ids := strings.Split(want, ",")
			all = slices.DeleteFunc(all, func(m api.Resource[api.StudyMaterial]) bool {
				return !slices.Contains(ids, strconv.Itoa(m.Data.SubjectID))
			})
		}
		list(s, w, r, all)
	case r.Method == http.MethodGet && path == "level_progressions":
		list(s, w, r, s.levels)
	case r.Method == http.MethodPost && path == "reviews":
		s.createReview(w, r)
	case r.Method == http.MethodPut && strings.HasPrefix(path, "assignments/") && strings.HasSuffix(path, "/start"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(path, "assignments/"), "/start"))
		s.startAssignment(w, r, id)
	case r.Method == http.MethodPost && path == "study_materials":
		s.saveStudyMaterial(w, r, 0)
	case r.Method == http.MethodPut && strings.HasPrefix(path, "study_materials/"):
		id, _ := strconv.Atoi(strings.TrimPrefix(path, "study_materials/"))
		s.saveStudyMaterial(w, r, id)
	default:
		writeErr(w, http.StatusNotFound, "Not found")
	}
}

func values[T any](m map[int]*api.Resource[T]) []api.Resource[T] {
	out := make([]api.Resource[T], 0, len(m))
	for _, v := range m {
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func list[T any](s *Server, w http.ResponseWriter, r *http.Request, all []api.Resource[T]) {
	q := r.URL.Query()
	var since time.Time
	if ua := q.Get("updated_after"); ua != "" {
		since, _ = time.Parse(time.RFC3339Nano, ua)
	}
	after, _ := strconv.Atoi(q.Get("page_after_id"))
	var filtered []api.Resource[T]
	for _, res := range all {
		if !since.IsZero() && !res.DataUpdatedAt.After(since) {
			continue
		}
		filtered = append(filtered, res)
	}
	total := len(filtered)
	start := 0
	for start < len(filtered) && filtered[start].ID <= after {
		start++
	}
	end := min(start+s.pageSize, len(filtered))
	page := filtered[start:end]
	col := api.Collection[T]{Object: "collection", URL: r.URL.String(), TotalCount: total, Data: page}
	col.Pages.PerPage = s.pageSize
	if end < len(filtered) {
		nq := r.URL.Query()
		nq.Set("page_after_id", strconv.Itoa(page[len(page)-1].ID))
		col.Pages.NextURL = s.http.URL + r.URL.Path + "?" + nq.Encode()
	}
	now := time.Now()
	col.DataUpdatedAt = &now
	if col.Data == nil {
		col.Data = []api.Resource[T]{}
	}
	writeJSON(w, col)
}

func (s *Server) createReview(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Review api.ReviewInput `json:"review"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, "invalid body")
		return
	}
	in := body.Review
	asg := s.assignments[in.AssignmentID]
	if asg == nil && in.SubjectID != 0 {
		for _, a := range s.assignments {
			if a.Data.SubjectID == in.SubjectID {
				asg = a
			}
		}
	}
	now := time.Now()
	if asg == nil || asg.Data.SRSStage < 1 || asg.Data.SRSStage > 8 || asg.Data.AvailableAt == nil || asg.Data.AvailableAt.After(now) {
		writeErr(w, http.StatusUnprocessableEntity, "Assignment is not available for review")
		return
	}
	startStage := asg.Data.SRSStage
	incorrect := in.IncorrectMeaningAnswers + in.IncorrectReadingAnswers
	end := startStage + 1
	if incorrect > 0 {
		penalty := 1
		if startStage >= 5 {
			penalty = 2
		}
		end = max(1, startStage-((incorrect+1)/2)*penalty)
	}
	end = min(end, 9)
	a := &asg.Data
	a.SRSStage = end
	if end == 9 {
		a.BurnedAt, a.AvailableAt = ptr(now), nil
	} else {
		a.AvailableAt = ptr(now.Add(srsIntervals[end]).Truncate(time.Hour))
	}
	if end >= 5 && a.PassedAt == nil {
		a.PassedAt = ptr(now)
	}
	asg.DataUpdatedAt = now

	st := s.stats[a.SubjectID]
	if st == nil {
		st = &api.Resource[api.ReviewStatistic]{ID: s.newID(), Object: "review_statistic",
			Data: api.ReviewStatistic{CreatedAt: now, SubjectID: a.SubjectID, SubjectType: a.SubjectType}}
		s.stats[a.SubjectID] = st
	}
	d := &st.Data
	bump := func(wrong int, correct, inc, streak, maxStreak *int, applies bool) {
		if !applies {
			return
		}
		*inc += wrong
		*correct++
		if wrong > 0 {
			*streak = 1
		} else {
			*streak++
		}
		*maxStreak = max(*maxStreak, *streak)
	}
	bump(in.IncorrectMeaningAnswers, &d.MeaningCorrect, &d.MeaningIncorrect, &d.MeaningCurrentStreak, &d.MeaningMaxStreak, true)
	hasReading := a.SubjectType == kj || a.SubjectType == vc
	bump(in.IncorrectReadingAnswers, &d.ReadingCorrect, &d.ReadingIncorrect, &d.ReadingCurrentStreak, &d.ReadingMaxStreak, hasReading)
	if tot := d.MeaningCorrect + d.MeaningIncorrect + d.ReadingCorrect + d.ReadingIncorrect; tot > 0 {
		d.PercentageCorrect = (d.MeaningCorrect + d.ReadingCorrect) * 100 / tot
	}
	st.DataUpdatedAt = now

	var res api.ReviewResult
	res.ID = s.newID()
	res.Object = "review"
	res.DataUpdatedAt = now
	res.Data = api.Review{AssignmentID: asg.ID, CreatedAt: now, StartingSRSStage: startStage, EndingSRSStage: end,
		IncorrectMeaningAnswers: in.IncorrectMeaningAnswers, IncorrectReadingAnswers: in.IncorrectReadingAnswers,
		SubjectID: a.SubjectID, SpacedRepetitionSystemID: 1}
	ac, sc := *asg, *st
	res.ResourcesUpdated.Assignment = &ac
	res.ResourcesUpdated.ReviewStatistic = &sc
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, res)
}

func (s *Server) startAssignment(w http.ResponseWriter, _ *http.Request, id int) {
	asg := s.assignments[id]
	if asg == nil {
		writeErr(w, http.StatusNotFound, "Not found")
		return
	}
	if asg.Data.StartedAt != nil || asg.Data.UnlockedAt == nil {
		writeErr(w, http.StatusUnprocessableEntity, "Assignment cannot be started")
		return
	}
	now := time.Now()
	asg.Data.StartedAt = ptr(now)
	asg.Data.SRSStage = 1
	asg.Data.AvailableAt = ptr(now.Add(srsIntervals[1]).Truncate(time.Hour))
	asg.DataUpdatedAt = now
	writeJSON(w, asg)
}

func (s *Server) saveStudyMaterial(w http.ResponseWriter, r *http.Request, id int) {
	var body struct {
		StudyMaterial api.StudyMaterialInput `json:"study_material"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, "invalid body")
		return
	}
	in := body.StudyMaterial
	now := time.Now()
	var m *api.Resource[api.StudyMaterial]
	if id == 0 {
		for _, existing := range s.materials {
			if existing.Data.SubjectID == in.SubjectID {
				writeErr(w, http.StatusUnprocessableEntity, "Study material already exists")
				return
			}
		}
		obj := ""
		for _, sub := range s.subjects {
			if sub.ID == in.SubjectID {
				obj = sub.Object
			}
		}
		m = &api.Resource[api.StudyMaterial]{ID: s.newID(), Object: "study_material",
			Data: api.StudyMaterial{CreatedAt: now, SubjectID: in.SubjectID, SubjectType: obj}}
		s.materials[m.ID] = m
	} else if m = s.materials[id]; m == nil {
		writeErr(w, http.StatusNotFound, "Not found")
		return
	}
	if in.MeaningNote != nil {
		m.Data.MeaningNote = in.MeaningNote
	}
	if in.ReadingNote != nil {
		m.Data.ReadingNote = in.ReadingNote
	}
	if in.MeaningSynonyms != nil {
		m.Data.MeaningSynonyms = in.MeaningSynonyms
	}
	m.DataUpdatedAt = now
	if id == 0 {
		w.WriteHeader(http.StatusCreated)
	}
	writeJSON(w, m)
}

func (s *Server) newID() int {
	s.nextID++
	return s.nextID
}

func writeJSON(w http.ResponseWriter, v any) {
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	}
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": msg, "code": status})
}
