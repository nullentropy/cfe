package main

import (
	"os"
	"path/filepath"
	"testing"
)

func withPrefsFile(t *testing.T, body string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	if body == "" {
		return
	}
	path := prefsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFreshInstallOpensInGraphiteWithTheTubeOff(t *testing.T) {
	withPrefsFile(t, "")
	p := loadPrefs()
	if p.Identity != "graphite" || p.CRT {
		t.Fatalf("got theme %q crt %v, want graphite with crt off", p.Identity, p.CRT)
	}
}

func TestSavedThemeAndTubeWinOverDefaults(t *testing.T) {
	cases := map[string]string{
		`{"identity":"KERNEL","crt":true}`: "KERNEL",
		`{"identity":"ghost","crt":true}`:  "GHOST",
		`{"identity":"Atrium","crt":true}`: "atrium",
	}
	for body, want := range cases {
		withPrefsFile(t, body)
		p := loadPrefs()
		if p.Identity != want || !p.CRT {
			t.Errorf("%s: got theme %q crt %v, want %q with crt on", body, p.Identity, p.CRT, want)
		}
	}
}

func TestUnknownSavedThemeFallsBackToTheDefault(t *testing.T) {
	withPrefsFile(t, `{"identity":"ACID BURN"}`)
	if got := loadPrefs().Identity; got != defaultTheme {
		t.Fatalf("got %q, want %q", got, defaultTheme)
	}
}

func TestEveryThemeDefinesTheTokensTheChromeReads(t *testing.T) {
	for _, th := range themes {
		for _, tok := range []string{"bg", "ink", "inkDim", "inkFaint", "panel", "panelInset",
			"edge", "edgeSoft", "titlebar", "control", "controlEdge", "accent", "crit"} {
			if th.Tokens[tok] == "" {
				t.Errorf("theme %s has no %s", th.Name, tok)
			}
		}
	}
}
