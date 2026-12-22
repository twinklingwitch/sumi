package config

import (
	"os"
	"testing"
)

func testPaths(t *testing.T) Paths {
	t.Helper()
	d := t.TempDir()
	p := Paths{ConfigDir: d + "/c", CacheDir: d + "/k", StateDir: d + "/s"}
	if err := p.Ensure(); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSavingKeepsAnUnreadableConfig(t *testing.T) {
	p := testPaths(t)
	broken := `{"theme": "dark",}`
	if err := os.WriteFile(p.SettingsFile(), []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSettings(p); err == nil {
		t.Fatal("a broken config should be reported")
	}
	if err := SaveSettings(p, Defaults()); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p.SettingsFile() + ".bak"); string(b) != broken {
		t.Fatalf("backup = %q", b)
	}
	if _, err := LoadSettings(p); err != nil {
		t.Fatal(err)
	}
}

func TestTokenSourceEnvVar(t *testing.T) {
	if v := envSource(tokenEnvs[0]).EnvVar(); v != tokenEnvs[0] {
		t.Errorf("got %q", v)
	}
	if v := TokenFromFile.EnvVar(); v != "" {
		t.Errorf("file source names variable %q", v)
	}
}
