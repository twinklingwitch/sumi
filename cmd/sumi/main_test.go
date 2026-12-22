package main

import "testing"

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
