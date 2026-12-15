package store_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/demo"
	"github.com/twinklingwitch/sumi/internal/store"
)

func TestSyncAgainstDemoServer(t *testing.T) {
	srv := demo.Start()
	defer srv.Close()
	c := api.New(demo.Token, "sumi-test")
	c.BaseURL = srv.URL()

	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	rep, err := st.Sync(ctx, c, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Full || rep.Subjects < 70 || rep.Assignments == 0 {
		t.Fatalf("unexpected report %+v", rep)
	}
	if u := st.User(); u == nil || u.Level != 3 {
		t.Fatalf("user not synced: %+v", u)
	}
	reviews := st.AvailableReviews(time.Now())
	lessons := st.AvailableLessons()
	if len(reviews) == 0 || len(lessons) == 0 {
		t.Fatalf("reviews=%d lessons=%d", len(reviews), len(lessons))
	}

	// Submit a review and confirm the local store reflects the new stage.
	a := reviews[0]
	res, err := c.CreateReview(ctx, api.ReviewInput{AssignmentID: a.ID})
	if err != nil {
		t.Fatal(err)
	}
	st.ApplyReviewResult(res)
	if got := st.Assignment(a.SubjectID); got.SRSStage != a.SRSStage+1 {
		t.Fatalf("stage = %d, want %d", got.SRSStage, a.SRSStage+1)
	}
	if len(st.AvailableReviews(time.Now())) != len(reviews)-1 {
		t.Fatal("reviewed item should leave the queue")
	}

	// Queue a lesson start offline-style and flush it via sync.
	l := lessons[0]
	st.Enqueue(store.PendingOp{Kind: "start", AssignmentID: l.ID, SubjectID: l.SubjectID, CreatedAt: time.Now()})
	if len(st.AvailableLessons()) != len(lessons)-1 {
		t.Fatal("queued lesson should be hidden from the lesson queue")
	}
	rep, err = st.Sync(ctx, c, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Full || rep.Flushed != 1 || len(st.Pending()) != 0 {
		t.Fatalf("incremental sync report %+v pending=%d", rep, len(st.Pending()))
	}
	if got := st.Assignment(l.SubjectID); got.SRSStage != 1 || got.StartedAt == nil {
		t.Fatalf("lesson not started: %+v", got)
	}

	// Reload from disk.
	st2, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st2.SubjectCount() != st.SubjectCount() || !st2.HasData() {
		t.Fatal("cache did not round-trip")
	}
	if res := st2.Search("population", store.SearchFilter{}); len(res) == 0 || res[0].Subject.Glyph() != "人口" {
		t.Fatalf("search failed: %+v", res)
	}
	if res := st2.Search("jinkou", store.SearchFilter{}); len(res) == 0 || res[0].Subject.Glyph() != "人口" {
		t.Fatal("romaji reading search failed")
	}
}

func TestUnauthorized(t *testing.T) {
	srv := demo.Start()
	defer srv.Close()
	c := api.New("bad", "sumi-test")
	c.BaseURL = srv.URL()
	if _, err := c.User(context.Background()); err != api.ErrUnauthorized {
		t.Fatalf("err = %v", err)
	}
}

// Queries are drawn from maps; their order must not change between calls,
// or lists in the UI reshuffle on every redraw.
func TestQueryOrderIsStable(t *testing.T) {
	srv := demo.Start()
	defer srv.Close()
	c := api.New(demo.Token, "sumi-test")
	c.BaseURL = srv.URL()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Sync(context.Background(), c, false, nil); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ids := func() string {
		var b strings.Builder
		for _, a := range st.AvailableReviews(now) {
			fmt.Fprint(&b, a.SubjectID, ",")
		}
		b.WriteString("|")
		for _, s := range st.RecentMistakes(now.Add(-72*time.Hour), 50) {
			fmt.Fprint(&b, s.ID, ",")
		}
		return b.String()
	}
	first := ids()
	for i := 0; i < 50; i++ {
		if got := ids(); got != first {
			t.Fatalf("order changed between calls:\n%s\n%s", first, got)
		}
	}
}
