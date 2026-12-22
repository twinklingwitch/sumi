package store_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/demo"
	"github.com/twinklingwitch/sumi/internal/store"
)

func TestHourStartHalfHourZone(t *testing.T) {
	ist := time.FixedZone("IST", 5*3600+30*60)
	got := store.HourStart(time.Date(2026, 12, 22, 14, 47, 0, 0, ist))
	if want := time.Date(2026, 12, 22, 14, 0, 0, 0, ist); !got.Equal(want) {
		t.Fatalf("HourStart = %v, want %v", got, want)
	}
}

func TestIncrementalSyncKeepsSubjectCache(t *testing.T) {
	srv := demo.Start()
	defer srv.Close()
	c := api.New(demo.Token, "sumi-test")
	c.BaseURL = srv.URL()
	dir := t.TempDir()
	st, _ := store.Open(dir)
	if _, err := st.Sync(context.Background(), c, false, nil); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "subjects.json.gz")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Sync(context.Background(), c, false, nil); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(path); fi.ModTime().After(old.Add(time.Minute)) {
		t.Fatal("an incremental sync with no subject changes rewrote the subject cache")
	}
}
