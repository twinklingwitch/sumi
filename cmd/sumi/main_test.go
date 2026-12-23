package main

import (
	"testing"
	"time"

	"github.com/twinklingwitch/sumi/internal/config"
	"github.com/twinklingwitch/sumi/internal/store"
)

func TestBadFlagIsAnError(t *testing.T) {
	for _, cmd := range []string{"status", "sync", "login", "logout", "doctor"} {
		if err := run([]string{cmd, "--no-such-flag"}); err == nil {
			t.Errorf("sumi %s --no-such-flag should fail", cmd)
		}
	}
	if err := run([]string{"status", "-h"}); err != nil {
		t.Errorf("-h should not be an error: %v", err)
	}
}

func TestShortVersion(t *testing.T) {
	for in, want := range map[string]string{
		"v1.2.0":                                   "v1.2.0",
		"v0.0.0-20261217005050-6708aee6f0e1":       "dev+6708aee",
		"v0.0.0-20261217005050-6708aee6f0e1+dirty": "dev+6708aee",
	} {
		if got := shortVersion(in); got != want {
			t.Errorf("shortVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

// Commands that would change the data stay away while the app is open.
func TestRunningAppIsLeftAlone(t *testing.T) {
	defer func(d time.Duration) { lockWait = d }(lockWait)
	lockWait = 0
	t.Setenv("SUMI_HOME", t.TempDir())
	t.Setenv("SUMI_API_URL", "http://127.0.0.1:1")
	t.Setenv("WANIKANI_API_TOKEN", "00000000-0000-4000-8000-000000000000")
	paths, err := config.DefaultPaths()
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := store.Lock(paths.DataDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"sync", "--quiet"}); err != nil {
		t.Errorf("sync should leave it to the running app: %v", err)
	}
	if err := run([]string{"logout"}); err == nil {
		t.Error("logout should be refused")
	}
	unlock()
	if err := run([]string{"logout"}); err != nil {
		t.Errorf("logout after the app quit: %v", err)
	}
}
