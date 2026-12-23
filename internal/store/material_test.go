package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/demo"
	"github.com/twinklingwitch/sumi/internal/store"
)

// demoStore returns a synced store, a client for it, and a switch that makes
// every request fail with a status while it isn't 0.
func demoStore(t *testing.T) (*store.Store, *api.Client, *int) {
	t.Helper()
	srv := demo.Start()
	t.Cleanup(srv.Close)
	fail := 0
	c := api.New(demo.Token, "sumi-test")
	c.BaseURL, c.MaxRetries = srv.URL(), 0
	c.HTTP = &http.Client{Transport: failing{&fail}}
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Sync(context.Background(), c, false, nil); err != nil {
		t.Fatal(err)
	}
	return st, c, &fail
}

type failing struct{ status *int }

func (f failing) RoundTrip(r *http.Request) (*http.Response, error) {
	if *f.status != 0 {
		return &http.Response{StatusCode: *f.status, Header: http.Header{}, Body: http.NoBody, Request: r}, nil
	}
	return http.DefaultTransport.RoundTrip(r)
}

func addSyn(syn ...string) store.PendingOp { return store.PendingOp{SubjectID: 104, AddSynonyms: syn} }

func remote(t *testing.T, c *api.Client) api.StudyMaterial {
	t.Helper()
	m, err := c.StudyMaterialFor(context.Background(), 104)
	if err != nil || m == nil {
		t.Fatalf("material = %v, %v", m, err)
	}
	return m.Data
}

// Notes and synonyms edited offline show at once, and are later merged with
// what another device changed instead of replacing it.
func TestOfflineMaterialEdits(t *testing.T) {
	ctx := context.Background()
	st, c, fail := demoStore(t)
	if _, err := st.SaveMaterial(ctx, c, addSyn("first")); err != nil {
		t.Fatal(err)
	}
	*fail = 503
	n := "my note"
	for _, op := range []store.PendingOp{
		addSyn("second"), addSyn("typo"),
		{SubjectID: 104, RemoveSynonyms: []string{"typo", "first"}},
		{SubjectID: 104, MeaningNote: &n},
	} {
		if queued, err := st.SaveMaterial(ctx, c, op); !queued || err == nil {
			t.Fatalf("queued=%v err=%v, want it to wait", queued, err)
		}
	}
	m := st.StudyMaterial(104)
	if !slices.Equal(m.MeaningSynonyms, []string{"second"}) || m.MeaningNote == nil || *m.MeaningNote != n {
		t.Fatalf("offline view = %+v", m)
	}
	if len(st.Pending()) != 1 {
		t.Fatalf("pending = %+v, want the edits combined", st.Pending())
	}

	*fail = 0
	cur, err := c.StudyMaterialFor(ctx, 104)
	if err != nil {
		t.Fatal(err)
	}
	other := "elsewhere"
	if _, err := c.UpdateStudyMaterial(ctx, cur.ID, api.StudyMaterialInput{MeaningSynonyms: []string{"first", "phone"}, ReadingNote: &other}); err != nil {
		t.Fatal(err)
	}
	if rep, err := st.Sync(ctx, c, false, nil); err != nil || rep.Flushed != 1 || len(st.Pending()) != 0 {
		t.Fatalf("report = %+v, %v", rep, err)
	}
	got := remote(t, c)
	if !slices.Equal(got.MeaningSynonyms, []string{"phone", "second"}) || *got.MeaningNote != n || *got.ReadingNote != other {
		t.Fatalf("remote = %+v", got)
	}
}

// Delivering an edit twice, as after a lost reply, must not repeat it.
func TestMaterialDeliveryIsIdempotent(t *testing.T) {
	st, c, _ := demoStore(t)
	for range 2 {
		if queued, err := st.SaveMaterial(context.Background(), c, addSyn("human")); queued || err != nil {
			t.Fatal(queued, err)
		}
	}
	if got := remote(t, c).MeaningSynonyms; !slices.Equal(got, []string{"human"}) {
		t.Fatalf("synonyms = %v", got)
	}
}

func TestRefusedMaterialEdits(t *testing.T) {
	st, c, fail := demoStore(t)
	*fail = 403
	if queued, err := st.SaveMaterial(context.Background(), c, addSyn("human")); !queued || err == nil {
		t.Fatal("an edit the token doesn't allow should be kept")
	}
	*fail = 422
	if queued, err := st.SaveMaterial(context.Background(), c, addSyn("x")); queued || err == nil {
		t.Fatal("a rejected edit should not stay queued")
	}
	if len(st.Pending()) != 0 || len(st.Synonyms(104)) != 0 {
		t.Fatal("a rejected edit should be undone")
	}
}

// fakeAPI serves a user and assignments that a test can change.
type fakeAPI struct {
	level, total int
	assignments  []api.Resource[api.Assignment]
}

func (f *fakeAPI) client(t *testing.T) *api.Client {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var v any = api.Collection[api.Assignment]{Data: []api.Resource[api.Assignment]{}}
		switch {
		case strings.HasSuffix(r.URL.Path, "/user"):
			v = api.Resource[api.User]{Data: api.User{ID: "u", Level: f.level}}
		case strings.HasSuffix(r.URL.Path, "/assignments") && r.URL.Query().Get("updated_after") == "":
			v = api.Collection[api.Assignment]{TotalCount: max(f.total, len(f.assignments)), Data: f.assignments}
		}
		_ = json.NewEncoder(w).Encode(v)
	}))
	t.Cleanup(srv.Close)
	c := api.New(demo.Token, "sumi-test")
	c.BaseURL, c.MaxRetries = srv.URL, 0
	return c
}

func assignment(id int) api.Resource[api.Assignment] {
	return api.Resource[api.Assignment]{ID: id, DataUpdatedAt: time.Now(), Data: api.Assignment{SubjectID: id, SRSStage: 1}}
}

func TestStaleRecordsAreRemoved(t *testing.T) {
	ctx := context.Background()
	f := &fakeAPI{level: 5, assignments: []api.Resource[api.Assignment]{assignment(1), assignment(2)}}
	c := f.client(t)
	st, _ := store.Open(t.TempDir())
	sync := func(full bool) store.SyncReport {
		t.Helper()
		rep, err := st.Sync(ctx, c, full, nil)
		if err != nil {
			t.Fatal(err)
		}
		return rep
	}
	sync(false)

	f.assignments = f.assignments[:1]
	if sync(false); st.Assignment(2) == nil {
		t.Fatal("an incremental sync can't tell what is gone")
	}
	f.total = 2
	if sync(true); st.Assignment(2) == nil {
		t.Fatal("an incomplete download must not remove anything")
	}
	f.total = 0
	if rep := sync(true); rep.Removed != 1 || st.Assignment(2) != nil || st.Assignment(1) == nil {
		t.Fatalf("report = %+v", rep)
	}
}

// Going back a few levels changes old records; all of them are fetched again.
func TestLevelResetDownloadsProgressAgain(t *testing.T) {
	ctx := context.Background()
	f := &fakeAPI{level: 5, assignments: []api.Resource[api.Assignment]{assignment(1), assignment(2)}}
	c := f.client(t)
	st, _ := store.Open(t.TempDir())
	if _, err := st.Sync(ctx, c, false, nil); err != nil {
		t.Fatal(err)
	}
	f.level, f.assignments = 1, f.assignments[:1]
	rep, err := st.Sync(ctx, c, false, nil)
	if err != nil || rep.Removed != 1 || st.Assignment(2) != nil {
		t.Fatalf("report = %+v, %v", rep, err)
	}
}

func TestVacation(t *testing.T) {
	ctx := context.Background()
	st, c, _ := demoStore(t)
	now := time.Now()
	u := *st.User()
	u.CurrentVacationStartedAt = &now
	st.SetUser(u)
	if !st.OnVacation() || st.NextReviewAt(now) != nil || len(st.AvailableReviews(now)) != 0 || len(st.AvailableLessons()) != 0 {
		t.Fatal("nothing should be due during vacation mode")
	}
	st.Enqueue(review(7))
	st.Enqueue(store.PendingOp{Kind: store.OpMaterial, SubjectID: 104, AddSynonyms: []string{"human"}})
	if rep, err := st.FlushPending(ctx, c); err != nil || rep.Flushed != 1 || len(st.Pending()) != 1 {
		t.Fatalf("report = %+v, %v; only the review should wait", rep, err)
	}
	// The next sync notices that vacation mode ended.
	if _, err := st.Sync(ctx, c, false, nil); err != nil {
		t.Fatal(err)
	}
	if len(st.Pending()) != 0 || len(st.AvailableReviews(now)) == 0 {
		t.Fatal("everything should resume when vacation mode ends")
	}
}

func TestLock(t *testing.T) {
	dir := t.TempDir()
	unlock, err := store.Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Lock(dir); !errors.Is(err, store.ErrLocked) {
		t.Fatalf("second lock: err = %v, want ErrLocked", err)
	}
	unlock()
	unlock, err = store.Lock(dir)
	if err != nil {
		t.Fatalf("lock after unlock: %v", err)
	}
	unlock()
}
