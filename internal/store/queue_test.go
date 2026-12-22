package store_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/demo"
	"github.com/twinklingwitch/sumi/internal/store"
)

// writeServer answers every write with status and body, calling onWrite first.
func writeServer(t *testing.T, status int, onWrite func()) *api.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if onWrite != nil {
			onWrite()
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{}`)
	}))
	t.Cleanup(srv.Close)
	c := api.New(demo.Token, "sumi-test")
	c.BaseURL = srv.URL
	c.MaxRetries = 0
	return c
}

func review(id int) store.PendingOp {
	return store.PendingOp{Kind: "review", AssignmentID: id, SubjectID: id, CreatedAt: time.Now()}
}

// An answer queued while the queue is being delivered must not be lost.
func TestEnqueueDuringFlush(t *testing.T) {
	st, _ := store.Open(t.TempDir())
	c := writeServer(t, http.StatusOK, func() { st.Enqueue(review(2)) })
	st.Enqueue(review(1))
	if _, err := st.FlushPending(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	if ps := st.Pending(); len(ps) != 1 || ps[0].AssignmentID != 2 {
		t.Fatalf("pending = %+v, want only assignment 2", ps)
	}
}

// A token without write permission must not cost the user their answers:
// they can grant it and sync again.
func TestForbiddenKeepsQueue(t *testing.T) {
	st, _ := store.Open(t.TempDir())
	st.Enqueue(review(1))
	c := writeServer(t, http.StatusForbidden, nil)
	rep, _ := st.FlushPending(context.Background(), c)
	if rep.Blocked != 1 || rep.Dropped != 0 || len(st.Pending()) != 1 {
		t.Fatalf("report=%+v pending=%d, want 0 and 1", rep, len(st.Pending()))
	}
}

func TestRejectedIsDropped(t *testing.T) {
	st, _ := store.Open(t.TempDir())
	st.Enqueue(review(1))
	c := writeServer(t, http.StatusUnprocessableEntity, nil)
	rep, _ := st.FlushPending(context.Background(), c)
	if rep.Dropped != 1 || len(st.Pending()) != 0 {
		t.Fatalf("report=%+v pending=%d, want 1 and 0", rep, len(st.Pending()))
	}
}

// A damaged subject cache can be downloaded again; the queue can't.
func TestDamagedSubjectCacheKeepsQueue(t *testing.T) {
	dir := t.TempDir()
	st, _ := store.Open(dir)
	st.Enqueue(review(1))
	if err := os.WriteFile(filepath.Join(dir, "subjects.json.gz"), []byte("junk"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Pending()) != 1 {
		t.Fatal("queued answer lost")
	}
}

// One item that can't be delivered must not block those behind it forever.
func TestFailingWriteDoesNotBlockQueue(t *testing.T) {
	st, _ := store.Open(t.TempDir())
	st.Enqueue(review(1))
	st.Enqueue(review(2))
	c := writeServer(t, http.StatusInternalServerError, nil)
	_, _ = st.FlushPending(context.Background(), c)
	if ps := st.Pending(); len(ps) != 2 || ps[0].AssignmentID != 2 {
		t.Fatalf("pending = %+v, want 2 then 1", ps)
	}
}

// The queue inside a damaged progress file might be salvageable: keep it.
func TestDamagedProgressIsKeptAside(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "progress.json.gz"), []byte("junk"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	kept, _ := filepath.Glob(filepath.Join(dir, "progress.json.gz.corrupt-*"))
	if len(kept) != 1 || st.Recovered() == "" {
		t.Fatalf("kept=%v recovered=%q", kept, st.Recovered())
	}
}

func TestSwitchingAccountDiscardsOldData(t *testing.T) {
	st, _ := store.Open(t.TempDir())
	st.SetUser(api.User{ID: "a"})
	st.Enqueue(review(1))
	if n := st.SetUser(api.User{ID: "a"}); n != 0 || len(st.Pending()) != 1 {
		t.Fatal("same account must keep its queue")
	}
	if n := st.SetUser(api.User{ID: "b"}); n != 1 || len(st.Pending()) != 0 {
		t.Fatalf("discarded %d, want 1", n)
	}
}

// A page fetched before a review was submitted must not undo its result.
func TestStaleAssignmentIsIgnored(t *testing.T) {
	st, _ := store.Open(t.TempDir())
	now := time.Now()
	put := func(stage int, at time.Time) {
		st.PutAssignment(api.Resource[api.Assignment]{ID: 1, DataUpdatedAt: at, Data: api.Assignment{SubjectID: 1, SRSStage: stage}})
	}
	put(5, now)
	put(4, now.Add(-time.Minute))
	if got := st.Assignment(1).SRSStage; got != 5 {
		t.Fatalf("stage = %d, want 5", got)
	}
}

// Signing out during a sync must leave the store empty.
func TestClearDuringSync(t *testing.T) {
	srv := demo.Start()
	defer srv.Close()
	c := api.New(demo.Token, "sumi-test")
	c.BaseURL = srv.URL()
	st, _ := store.Open(t.TempDir())
	cleared := false
	_, _ = st.Sync(context.Background(), c, false, func(p store.Progress) {
		if p.Stage == "Subjects" && !cleared {
			cleared = true
			_ = st.Clear()
		}
	})
	if st.SubjectCount() != 0 || st.User() != nil {
		t.Fatal("the sync wrote data back after sign-out")
	}
}
