// Package store is Sumi's local, offline-first copy of the user's WaniKani
// data. It persists to gzip-compressed JSON and is synchronised
// incrementally with the API.
package store

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/config"
	"github.com/twinklingwitch/sumi/internal/kana"
)

const schemaVersion = 1

// Subject is a cached subject with its identity.
type Subject struct {
	ID        int       `json:"id"`
	Object    string    `json:"object"`
	UpdatedAt time.Time `json:"updated_at"`
	api.Subject
}

// Assignment is a cached assignment with its identity.
type Assignment struct {
	ID        int       `json:"id"`
	UpdatedAt time.Time `json:"updated_at"`
	api.Assignment
}

// ReviewStatistic is a cached review statistic with its identity.
type ReviewStatistic struct {
	ID        int       `json:"id"`
	UpdatedAt time.Time `json:"updated_at"`
	api.ReviewStatistic
}

// StudyMaterial is a cached study material with its identity.
type StudyMaterial struct {
	ID        int       `json:"id"`
	UpdatedAt time.Time `json:"updated_at"`
	api.StudyMaterial
}

// LevelProgression is a cached level progression with its identity.
type LevelProgression struct {
	ID        int       `json:"id"`
	UpdatedAt time.Time `json:"updated_at"`
	api.LevelProgression
}

// PendingOp is a write that could not be delivered and awaits retry.
type PendingOp struct {
	Kind             string    `json:"kind"` // OpReview, OpStart or OpMaterial
	AssignmentID     int       `json:"assignment_id"`
	SubjectID        int       `json:"subject_id"`
	IncorrectMeaning int       `json:"incorrect_meaning"`
	IncorrectReading int       `json:"incorrect_reading"`
	CreatedAt        time.Time `json:"created_at"`
	Attempts         int       `json:"attempts"`
	LastError        string    `json:"last_error,omitempty"`

	// For OpMaterial: what to change, leaving everything else as it is.
	MeaningNote    *string  `json:"meaning_note,omitempty"`
	ReadingNote    *string  `json:"reading_note,omitempty"`
	AddSynonyms    []string `json:"add_synonyms,omitempty"`
	RemoveSynonyms []string `json:"remove_synonyms,omitempty"`
}

type subjectFile struct {
	Version  int              `json:"version"`
	Cursor   *time.Time       `json:"cursor"`
	Subjects map[int]*Subject `json:"subjects"`
}

type progressFile struct {
	Version           int                       `json:"version"`
	User              *api.User                 `json:"user"`
	Cursors           map[string]time.Time      `json:"cursors"`
	LastSync          time.Time                 `json:"last_sync"`
	Assignments       map[int]*Assignment       `json:"assignments"`
	ReviewStatistics  map[int]*ReviewStatistic  `json:"review_statistics"`
	StudyMaterials    map[int]*StudyMaterial    `json:"study_materials"`
	LevelProgressions map[int]*LevelProgression `json:"level_progressions"`
	Pending           []PendingOp               `json:"pending"`
}

// Store holds all cached data. All methods are safe for concurrent use.
type Store struct {
	dir string
	mu  sync.RWMutex

	// saveMu serialises writes to disk. It is taken before mu and lets the
	// slow part of a save (compression, fsync) run without blocking readers.
	saveMu sync.Mutex
	// flushMu keeps two syncs from delivering the same queued write twice.
	flushMu sync.Mutex

	subjects subjectFile
	progress progressFile
	// gen changes whenever the store is wiped, so that work begun for one
	// account cannot write its results into the next one's data.
	gen int
	// subjectsRev counts changes to subjects; subjectsSaved is the revision
	// on disk. The subject file is large and rarely changes.
	subjectsRev    int
	subjectsSaved  int
	recovered      string
	asgBySubject   map[int]*Assignment
	statBySubject  map[int]*ReviewStatistic
	studyBySubject map[int]*StudyMaterial
}

const (
	subjectsName = "subjects.json.gz"
	progressName = "progress.json.gz"
)

// Open loads the store from dir, creating an empty one if absent.
//
// A damaged subject cache is simply downloaded again. The progress file also
// holds answers that haven't been delivered yet, so if it is damaged it is
// moved aside rather than deleted; Recovered then says where to.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir}
	s.reset()

	err := readGz(filepath.Join(dir, subjectsName), &s.subjects)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case isIOError(err):
		return nil, fmt.Errorf("loading subject cache: %w", err)
	case err != nil, s.subjects.Version != schemaVersion:
		s.subjects = emptySubjects()
	default:
		s.subjectsSaved = s.subjectsRev
	}

	path := filepath.Join(dir, progressName)
	err = readGz(path, &s.progress)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case isIOError(err):
		return nil, fmt.Errorf("loading progress cache: %w", err)
	case err != nil:
		aside := fmt.Sprintf("%s.corrupt-%d", path, time.Now().Unix())
		if rerr := os.Rename(path, aside); rerr != nil {
			return nil, fmt.Errorf("loading progress cache: %w", errors.Join(err, rerr))
		}
		s.recovered = fmt.Sprintf("local progress was unreadable (%v) and will be downloaded again; the damaged file was kept as %s", err, aside)
		s.progress = emptyProgress()
	case s.progress.Version != schemaVersion:
		pending := s.progress.Pending
		s.progress = emptyProgress()
		s.progress.Pending = pending
	}
	s.fillMaps()
	s.reindex()
	return s, nil
}

// Recovered describes data that could not be loaded by Open, or is empty.
func (s *Store) Recovered() string { return s.recovered }

// isIOError tells a file that couldn't be read from one with bad contents.
func isIOError(err error) bool {
	var pe *os.PathError
	return errors.As(err, &pe)
}

func emptySubjects() subjectFile {
	return subjectFile{Version: schemaVersion, Subjects: map[int]*Subject{}}
}

func emptyProgress() progressFile {
	return progressFile{Version: schemaVersion, Cursors: map[string]time.Time{}}
}

func (s *Store) reset() {
	s.gen++
	s.subjectsRev++
	s.subjects = emptySubjects()
	s.progress = emptyProgress()
	s.fillMaps()
}

func (s *Store) fillMaps() {
	if s.subjects.Subjects == nil {
		s.subjects.Subjects = map[int]*Subject{}
	}
	p := &s.progress
	if p.Cursors == nil {
		p.Cursors = map[string]time.Time{}
	}
	if p.Assignments == nil {
		p.Assignments = map[int]*Assignment{}
	}
	if p.ReviewStatistics == nil {
		p.ReviewStatistics = map[int]*ReviewStatistic{}
	}
	if p.StudyMaterials == nil {
		p.StudyMaterials = map[int]*StudyMaterial{}
	}
	if p.LevelProgressions == nil {
		p.LevelProgressions = map[int]*LevelProgression{}
	}
}

func (s *Store) reindex() {
	s.asgBySubject = make(map[int]*Assignment, len(s.progress.Assignments))
	for _, a := range s.progress.Assignments {
		s.asgBySubject[a.SubjectID] = a
	}
	s.statBySubject = make(map[int]*ReviewStatistic, len(s.progress.ReviewStatistics))
	for _, r := range s.progress.ReviewStatistics {
		s.statBySubject[r.SubjectID] = r
	}
	s.studyBySubject = make(map[int]*StudyMaterial, len(s.progress.StudyMaterials))
	for _, m := range s.progress.StudyMaterials {
		s.studyBySubject[m.SubjectID] = m
	}
}

// Clear wipes every cached file (used on logout).
func (s *Store) Clear() error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reset()
	s.reindex()
	for _, f := range []string{subjectsName, progressName} {
		if err := os.Remove(filepath.Join(s.dir, f)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// errWiped aborts a sync whose store was cleared underneath it.
var errWiped = fmt.Errorf("local data was cleared during the sync: %w", context.Canceled)

// Generation identifies the current contents: it changes when the store is
// wiped or handed to another account.
func (s *Store) Generation() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.gen
}

// update runs fn with the store locked, unless it was wiped since gen.
func (s *Store) update(gen int, fn func()) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gen != gen {
		return errWiped
	}
	fn()
	return nil
}

// SetUser records the signed-in user. If the cached data belongs to someone
// else it is discarded first, along with any changes they had queued;
// discarded is how many. If the user went back to a lower level, their
// progress is downloaded afresh by the next sync.
func (s *Store) SetUser(u api.User) (discarded int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old := s.progress.User; old != nil {
		switch {
		case old.ID != "" && u.ID != "" && old.ID != u.ID:
			discarded = len(s.progress.Pending)
			s.reset()
			s.reindex()
		case u.Level < old.Level:
			s.progress.Cursors = map[string]time.Time{}
		}
	}
	s.progress.User = &u
	return discarded
}

// Save persists everything.
func (s *Store) Save() error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	path := filepath.Join(s.dir, subjectsName)
	_, statErr := os.Stat(path)
	s.mu.RLock()
	rev := s.subjectsRev
	var data []byte
	var err error
	stale := rev != s.subjectsSaved || statErr != nil
	if stale {
		data, err = encodeGz(&s.subjects)
	}
	s.mu.RUnlock()
	if err != nil {
		return err
	}
	if stale {
		if err := config.WriteFileAtomic(path, data, 0o600); err != nil {
			return err
		}
		s.mu.Lock()
		s.subjectsSaved = rev
		s.mu.Unlock()
	}
	return s.saveProgress()
}

// SaveProgress persists user progress only (fast path after reviews).
func (s *Store) SaveProgress() error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	return s.saveProgress()
}

// saveProgress requires saveMu.
func (s *Store) saveProgress() error {
	s.mu.RLock()
	data, err := encodeGz(&s.progress)
	s.mu.RUnlock()
	if err != nil {
		return err
	}
	return config.WriteFileAtomic(filepath.Join(s.dir, progressName), data, 0o600)
}

func readGz(path string, v any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer zr.Close()
	return json.NewDecoder(zr).Decode(v)
}

func encodeGz(v any) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	if err := json.NewEncoder(zw).Encode(v); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ── Accessors ────────────────────────────────────────────────────────────

// HasData reports whether an initial sync has completed.
func (s *Store) HasData() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.progress.User != nil && len(s.subjects.Subjects) > 0
}

// User returns a copy of the cached user, or nil.
func (s *Store) User() *api.User {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.progress.User == nil {
		return nil
	}
	u := *s.progress.User
	return &u
}

// LastSync returns when the last successful sync finished.
func (s *Store) LastSync() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.progress.LastSync
}

// Subject returns a cached subject by ID.
func (s *Store) Subject(id int) *Subject {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.subjects.Subjects[id]
}

// Subjects returns subjects for the given IDs, skipping unknown ones.
func (s *Store) Subjects(ids []int) []*Subject {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Subject, 0, len(ids))
	for _, id := range ids {
		if sub := s.subjects.Subjects[id]; sub != nil {
			out = append(out, sub)
		}
	}
	return out
}

// SubjectCount returns the number of cached subjects.
func (s *Store) SubjectCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.subjects.Subjects)
}

// Assignment returns the user's assignment for a subject, or nil.
func (s *Store) Assignment(subjectID int) *Assignment {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if a := s.asgBySubject[subjectID]; a != nil {
		c := *a
		return &c
	}
	return nil
}

// ReviewStatistic returns the statistic for a subject, or nil.
func (s *Store) ReviewStatistic(subjectID int) *ReviewStatistic {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if r := s.statBySubject[subjectID]; r != nil {
		c := *r
		return &c
	}
	return nil
}

// StudyMaterial returns the user's notes/synonyms for a subject, including
// edits not delivered yet, or nil.
func (s *Store) StudyMaterial(subjectID int) *StudyMaterial {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, i := s.studyBySubject[subjectID], s.pendingMaterial(subjectID)
	if m == nil && i < 0 {
		return nil
	}
	c := StudyMaterial{StudyMaterial: api.StudyMaterial{SubjectID: subjectID}}
	if m != nil {
		c = *m
		c.MeaningSynonyms = append([]string(nil), m.MeaningSynonyms...)
	}
	if i >= 0 {
		applyMaterial(s.progress.Pending[i], &c.StudyMaterial)
	}
	return &c
}

// Synonyms returns user synonyms for a subject.
func (s *Store) Synonyms(subjectID int) []string {
	if m := s.StudyMaterial(subjectID); m != nil && !m.Hidden {
		return m.MeaningSynonyms
	}
	return nil
}

// LevelProgressions returns progressions sorted by level.
func (s *Store) LevelProgressions() []LevelProgression {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]LevelProgression, 0, len(s.progress.LevelProgressions))
	for _, lp := range s.progress.LevelProgressions {
		out = append(out, *lp)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Level != out[j].Level {
			return out[i].Level < out[j].Level
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

// ── Mutations ────────────────────────────────────────────────────────────

// SetLastSync overrides when the data was last synced.
func (s *Store) SetLastSync(t time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.progress.LastSync = t
}

// PutAssignment inserts or replaces an assignment.
func (s *Store) PutAssignment(r api.Resource[api.Assignment]) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.putAssignment(r)
}

// The put helpers skip data older than what is stored: a page fetched just
// before a review was submitted can arrive after the review's result.

func (s *Store) putAssignment(r api.Resource[api.Assignment]) {
	if old := s.progress.Assignments[r.ID]; old != nil && old.UpdatedAt.After(r.DataUpdatedAt) {
		return
	}
	a := &Assignment{ID: r.ID, UpdatedAt: r.DataUpdatedAt, Assignment: r.Data}
	s.progress.Assignments[r.ID] = a
	s.asgBySubject[a.SubjectID] = a
}

// PutReviewStatistic inserts or replaces a review statistic.
func (s *Store) PutReviewStatistic(r api.Resource[api.ReviewStatistic]) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.putReviewStatistic(r)
}

func (s *Store) putReviewStatistic(r api.Resource[api.ReviewStatistic]) {
	if old := s.progress.ReviewStatistics[r.ID]; old != nil && old.UpdatedAt.After(r.DataUpdatedAt) {
		return
	}
	st := &ReviewStatistic{ID: r.ID, UpdatedAt: r.DataUpdatedAt, ReviewStatistic: r.Data}
	s.progress.ReviewStatistics[r.ID] = st
	s.statBySubject[st.SubjectID] = st
}

// PutStudyMaterial inserts or replaces a study material.
func (s *Store) PutStudyMaterial(r api.Resource[api.StudyMaterial]) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.putStudyMaterial(r)
}

func (s *Store) putStudyMaterial(r api.Resource[api.StudyMaterial]) {
	if old := s.progress.StudyMaterials[r.ID]; old != nil && old.UpdatedAt.After(r.DataUpdatedAt) {
		return
	}
	m := &StudyMaterial{ID: r.ID, UpdatedAt: r.DataUpdatedAt, StudyMaterial: r.Data}
	s.progress.StudyMaterials[r.ID] = m
	s.studyBySubject[m.SubjectID] = m
}

// ── Pending queue ────────────────────────────────────────────────────────

// Enqueue stores a write for later delivery.
func (s *Store) Enqueue(op PendingOp) {
	s.mu.Lock()
	if i := s.pendingMaterial(op.SubjectID); op.Kind == OpMaterial && i >= 0 {
		op = mergeMaterial(s.progress.Pending[i], op)
		s.progress.Pending = append(s.progress.Pending[:i:i], s.progress.Pending[i+1:]...)
	}
	s.progress.Pending = append(s.progress.Pending, op)
	s.mu.Unlock()
	_ = s.SaveProgress()
}

// Pending returns a copy of queued writes.
func (s *Store) Pending() []PendingOp {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]PendingOp(nil), s.progress.Pending...)
}

// takePending removes op from the queue. The queue may have grown since op
// was read, so it is matched by identity and nothing else is touched. It
// returns false if op isn't there, as when a newer edit replaced it.
func (s *Store) takePending(op PendingOp) bool {
	for i, p := range s.progress.Pending {
		if p.Kind == op.Kind && p.AssignmentID == op.AssignmentID && p.SubjectID == op.SubjectID && p.CreatedAt.Equal(op.CreatedAt) {
			s.progress.Pending = append(s.progress.Pending[:i:i], s.progress.Pending[i+1:]...)
			return true
		}
	}
	return false
}

func (s *Store) pendingSet(kind string) map[int]bool {
	m := map[int]bool{}
	for _, op := range s.progress.Pending {
		if op.Kind == kind {
			m[op.AssignmentID] = true
		}
	}
	return m
}

// ── Queries ──────────────────────────────────────────────────────────────

// OnVacation reports whether vacation mode is on. WaniKani then offers no
// lessons or reviews, and shifts every due date when it is turned off.
func (s *Store) OnVacation() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.onVacation()
}

func (s *Store) onVacation() bool {
	return s.progress.User != nil && s.progress.User.CurrentVacationStartedAt != nil
}

func (s *Store) usable(a *Assignment) bool {
	if a.Hidden {
		return false
	}
	sub := s.subjects.Subjects[a.SubjectID]
	if sub == nil || sub.HiddenAt != nil {
		return false
	}
	if u := s.progress.User; u != nil && u.Subscription.MaxLevelGranted > 0 && sub.Level > u.Subscription.MaxLevelGranted {
		return false
	}
	return true
}

// AvailableReviews returns assignments due for review at now.
func (s *Store) AvailableReviews(now time.Time) []Assignment {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.onVacation() {
		return nil
	}
	pending := s.pendingSet(OpReview)
	var out []Assignment
	for _, a := range s.progress.Assignments {
		if a.SRSStage < api.StageApprentice1 || a.SRSStage > api.StageEnlightened || a.AvailableAt == nil {
			continue
		}
		if a.AvailableAt.After(now) || pending[a.ID] || !s.usable(a) {
			continue
		}
		out = append(out, *a)
	}
	// Many reviews share a due time; break ties deterministically so the
	// order doesn't change between renders.
	subj := s.subjects.Subjects
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if !a.AvailableAt.Equal(*b.AvailableAt) {
			return a.AvailableAt.Before(*b.AvailableAt)
		}
		sa, sb := subj[a.SubjectID], subj[b.SubjectID]
		if sa.Level != sb.Level {
			return sa.Level < sb.Level
		}
		if ta, tb := TypeRank(sa.Object), TypeRank(sb.Object); ta != tb {
			return ta < tb
		}
		return a.SubjectID < b.SubjectID
	})
	return out
}

// AvailableLessons returns unlocked, unstarted assignments in curriculum order.
func (s *Store) AvailableLessons() []Assignment {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.onVacation() {
		return nil
	}
	pending := s.pendingSet(OpStart)
	var out []Assignment
	for _, a := range s.progress.Assignments {
		if a.SRSStage != api.StageLesson || a.UnlockedAt == nil || a.StartedAt != nil || pending[a.ID] || !s.usable(a) {
			continue
		}
		out = append(out, *a)
	}
	subj := s.subjects.Subjects
	sort.Slice(out, func(i, j int) bool {
		a, b := subj[out[i].SubjectID], subj[out[j].SubjectID]
		if a.Level != b.Level {
			return a.Level < b.Level
		}
		if ta, tb := TypeRank(a.Object), TypeRank(b.Object); ta != tb {
			return ta < tb
		}
		if a.LessonPosition != b.LessonPosition {
			return a.LessonPosition < b.LessonPosition
		}
		return a.ID < b.ID
	})
	return out
}

// TypeRank orders subject kinds radical → kanji → vocabulary.
func TypeRank(object string) int {
	switch object {
	case api.ObjectRadical:
		return 0
	case api.ObjectKanji:
		return 1
	case api.ObjectVocabulary:
		return 2
	default:
		return 3
	}
}

// Forecast returns the number of reviews becoming available in each of the
// next `hours` hourly buckets (bucket 0 = now through the end of this hour).
func (s *Store) Forecast(now time.Time, hours int) []int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]int, hours)
	if s.onVacation() {
		return out
	}
	start := HourStart(now)
	for _, a := range s.progress.Assignments {
		if a.SRSStage < 1 || a.SRSStage > 8 || a.AvailableAt == nil || !s.usable(a) {
			continue
		}
		if !a.AvailableAt.After(now) {
			continue
		}
		idx := int(a.AvailableAt.Sub(start) / time.Hour)
		if idx >= 0 && idx < hours {
			out[idx]++
		}
	}
	return out
}

// HourStart returns the start of t's hour in t's location. time.Truncate
// works in UTC, which is wrong for zones offset by a fraction of an hour.
func HourStart(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, t.Hour(), 0, 0, 0, t.Location())
}

// DailyForecast returns reviews due on each of the next `days` local days.
func (s *Store) DailyForecast(now time.Time, days int) []int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]int, days)
	if s.onVacation() {
		return out
	}
	y, m, d := now.Date()
	// Count calendar days in UTC, where every day has 24 hours.
	start := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	for _, a := range s.progress.Assignments {
		if a.SRSStage < 1 || a.SRSStage > 8 || a.AvailableAt == nil || !s.usable(a) || !a.AvailableAt.After(now) {
			continue
		}
		ay, am, ad := a.AvailableAt.In(now.Location()).Date()
		idx := int(time.Date(ay, am, ad, 0, 0, 0, 0, time.UTC).Sub(start) / (24 * time.Hour))
		if idx >= 0 && idx < days {
			out[idx]++
		}
	}
	return out
}

// NextReviewAt returns the earliest future review time, if any.
func (s *Store) NextReviewAt(now time.Time) *time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.onVacation() {
		return nil
	}
	var best *time.Time
	for _, a := range s.progress.Assignments {
		if a.SRSStage < 1 || a.SRSStage > 8 || a.AvailableAt == nil || !a.AvailableAt.After(now) || !s.usable(a) {
			continue
		}
		if best == nil || a.AvailableAt.Before(*best) {
			t := *a.AvailableAt
			best = &t
		}
	}
	return best
}

// SRSCounts returns the number of usable assignments at each SRS stage 0–9
// (stage 0 counts only unlocked lessons).
func (s *Store) SRSCounts() [10]int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var c [10]int
	for _, a := range s.progress.Assignments {
		if !s.usable(a) || a.SRSStage < 0 || a.SRSStage > 9 {
			continue
		}
		if a.SRSStage == 0 && (a.UnlockedAt == nil || a.StartedAt != nil) {
			continue
		}
		c[a.SRSStage]++
	}
	return c
}

// SRSCountsByType returns stage counts split by subject kind.
func (s *Store) SRSCountsByType() map[string][10]int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := map[string][10]int{}
	for _, a := range s.progress.Assignments {
		if !s.usable(a) || a.SRSStage < 0 || a.SRSStage > 9 {
			continue
		}
		obj := s.subjects.Subjects[a.SubjectID].Object
		if obj == api.ObjectKanaVocabulary {
			obj = api.ObjectVocabulary
		}
		c := out[obj]
		c[a.SRSStage]++
		out[obj] = c
	}
	return out
}

// LevelItem is a subject on a level with the user's progress.
type LevelItem struct {
	Subject    *Subject
	Assignment *Assignment
}

// LevelItems returns every subject on a level with its assignment.
func (s *Store) LevelItems(level int) []LevelItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []LevelItem
	for _, sub := range s.subjects.Subjects {
		if sub.Level != level || sub.HiddenAt != nil {
			continue
		}
		li := LevelItem{Subject: sub}
		if a := s.asgBySubject[sub.ID]; a != nil {
			c := *a
			li.Assignment = &c
		}
		out = append(out, li)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].Subject, out[j].Subject
		if ta, tb := TypeRank(a.Object), TypeRank(b.Object); ta != tb {
			return ta < tb
		}
		if a.LessonPosition != b.LessonPosition {
			return a.LessonPosition < b.LessonPosition
		}
		return a.ID < b.ID
	})
	return out
}

// Leech is a subject the user keeps getting wrong.
type Leech struct {
	Subject *Subject
	Stat    ReviewStatistic
	Stage   int
	Score   float64
}

// Leeches returns the worst-performing subjects among those still in
// Apprentice/Guru, scored by incorrect answers relative to the current streak.
func (s *Store) Leeches(n int) []Leech {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Leech
	for _, st := range s.progress.ReviewStatistics {
		if st.Hidden {
			continue
		}
		a := s.asgBySubject[st.SubjectID]
		if a == nil || a.SRSStage < 1 || a.SRSStage > 6 || !s.usable(a) {
			continue
		}
		mScore := float64(st.MeaningIncorrect) / float64(max(1, st.MeaningCurrentStreak)*max(1, st.MeaningCurrentStreak))
		rScore := float64(st.ReadingIncorrect) / float64(max(1, st.ReadingCurrentStreak)*max(1, st.ReadingCurrentStreak))
		score := max(mScore, rScore)
		if score < 1 {
			continue
		}
		out = append(out, Leech{Subject: s.subjects.Subjects[st.SubjectID], Stat: *st, Stage: a.SRSStage, Score: score})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Subject.ID < out[j].Subject.ID
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// Accuracy aggregates all review statistics.
type Accuracy struct {
	MeaningCorrect, MeaningIncorrect int
	ReadingCorrect, ReadingIncorrect int
	ByType                           map[string][2]int // correct, total
}

// Overall returns total accuracy as a 0–1 fraction.
func (a Accuracy) Overall() float64 {
	t := a.MeaningCorrect + a.MeaningIncorrect + a.ReadingCorrect + a.ReadingIncorrect
	if t == 0 {
		return 0
	}
	return float64(a.MeaningCorrect+a.ReadingCorrect) / float64(t)
}

// AccuracyStats returns lifetime answer accuracy.
func (s *Store) AccuracyStats() Accuracy {
	s.mu.RLock()
	defer s.mu.RUnlock()
	acc := Accuracy{ByType: map[string][2]int{}}
	for _, st := range s.progress.ReviewStatistics {
		if st.Hidden {
			continue
		}
		acc.MeaningCorrect += st.MeaningCorrect
		acc.MeaningIncorrect += st.MeaningIncorrect
		acc.ReadingCorrect += st.ReadingCorrect
		acc.ReadingIncorrect += st.ReadingIncorrect
		obj := st.SubjectType
		if obj == api.ObjectKanaVocabulary {
			obj = api.ObjectVocabulary
		}
		v := acc.ByType[obj]
		v[0] += st.MeaningCorrect + st.ReadingCorrect
		v[1] += st.MeaningCorrect + st.ReadingCorrect + st.MeaningIncorrect + st.ReadingIncorrect
		acc.ByType[obj] = v
	}
	return acc
}

// RecentMistakes returns subjects whose most recent answer was wrong
// (current streak broken), ordered by last update.
func (s *Store) RecentMistakes(since time.Time, n int) []*Subject {
	s.mu.RLock()
	defer s.mu.RUnlock()
	type pair struct {
		sub *Subject
		at  time.Time
	}
	var ps []pair
	for _, st := range s.progress.ReviewStatistics {
		if st.Hidden || st.UpdatedAt.Before(since) {
			continue
		}
		a := s.asgBySubject[st.SubjectID]
		if a == nil || !s.usable(a) {
			continue
		}
		broken := (st.MeaningIncorrect > 0 && st.MeaningCurrentStreak <= 1) || (st.ReadingIncorrect > 0 && st.ReadingCurrentStreak <= 1)
		if broken && a.SRSStage < api.StageBurned {
			ps = append(ps, pair{s.subjects.Subjects[st.SubjectID], st.UpdatedAt})
		}
	}
	sort.Slice(ps, func(i, j int) bool {
		if !ps[i].at.Equal(ps[j].at) {
			return ps[i].at.After(ps[j].at)
		}
		return ps[i].sub.ID < ps[j].sub.ID
	})
	var out []*Subject
	for i := 0; i < len(ps) && i < n; i++ {
		out = append(out, ps[i].sub)
	}
	return out
}

// StudiedSubjects returns started, unburned subjects (for self-study).
func (s *Store) StudiedSubjects(minStage, maxStage int) []*Subject {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*Subject
	for _, a := range s.progress.Assignments {
		if a.StartedAt == nil || a.SRSStage < minStage || a.SRSStage > maxStage || !s.usable(a) {
			continue
		}
		out = append(out, s.subjects.Subjects[a.SubjectID])
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// SearchFilter narrows search results.
type SearchFilter struct {
	Types    map[string]bool // empty = all
	MinLevel int
	MaxLevel int
	Limit    int
}

// SearchResult is a ranked match.
type SearchResult struct {
	Subject *Subject
	Score   int
}

// Search finds subjects by characters, meaning, reading or slug. Romaji
// queries are also matched against readings.
func (s *Store) Search(query string, f SearchFilter) []SearchResult {
	s.mu.RLock()
	defer s.mu.RUnlock()
	q := strings.ToLower(strings.TrimSpace(query))
	kanas := kana.FromRomaji(q)
	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}
	var out []SearchResult
	for _, sub := range s.subjects.Subjects {
		if sub.HiddenAt != nil {
			continue
		}
		if len(f.Types) > 0 {
			obj := sub.Object
			if obj == api.ObjectKanaVocabulary {
				obj = api.ObjectVocabulary
			}
			if !f.Types[obj] {
				continue
			}
		}
		if f.MinLevel > 0 && sub.Level < f.MinLevel || f.MaxLevel > 0 && sub.Level > f.MaxLevel {
			continue
		}
		score := 0
		if q == "" {
			score = 1
		} else {
			score = matchScore(sub, q, kanas)
		}
		if score > 0 {
			out = append(out, SearchResult{Subject: sub, Score: score})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if a.Subject.Level != b.Subject.Level {
			return a.Subject.Level < b.Subject.Level
		}
		if ta, tb := TypeRank(a.Subject.Object), TypeRank(b.Subject.Object); ta != tb {
			return ta < tb
		}
		return a.Subject.ID < b.Subject.ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// matchScore rates sub against q; kanas are the readings q could spell.
func matchScore(sub *Subject, q string, kanas []string) int {
	best := 0
	bump := func(v int) {
		if v > best {
			best = v
		}
	}
	if ch := sub.Glyph(); ch != "" {
		if ch == q {
			bump(1000)
		} else if strings.Contains(ch, q) {
			bump(400)
		}
	}
	for _, m := range sub.Meanings {
		lm := strings.ToLower(m.Meaning)
		switch {
		case lm == q:
			bump(900)
		case strings.HasPrefix(lm, q):
			bump(600)
		case strings.Contains(lm, q):
			bump(300)
		}
	}
	for _, a := range sub.AuxiliaryMeanings {
		if a.Type == "whitelist" && strings.ToLower(a.Meaning) == q {
			bump(500)
		}
	}
	readings := sub.Readings
	if sub.Object == api.ObjectKanaVocabulary && sub.Characters != nil {
		// Clipped: subjects are shared, and this must not write to one.
		readings = append(readings[:len(readings):len(readings)], api.Reading{Reading: *sub.Characters})
	}
	for _, r := range readings {
		rd := kana.KatakanaToHiragana(r.Reading)
		for _, qq := range kanas {
			bonus := 0
			if r.AcceptedAnswer {
				bonus = 25
			}
			switch {
			case rd == qq:
				bump(850 + bonus)
			case strings.HasPrefix(rd, qq):
				bump(450 + bonus)
			}
		}
	}
	if strings.Contains(sub.Slug, q) {
		bump(200)
	}
	return best
}
