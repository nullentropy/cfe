package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeTree(t *testing.T, dir string, files ...string) {
	t.Helper()
	for _, f := range files {
		full := filepath.Join(dir, f)
		if strings.HasSuffix(f, "/") {
			if err := os.MkdirAll(full, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skip("cannot make a symlink here:", err)
	}
}

func entryNamed(t *testing.T, dir, name string) entry {
	t.Helper()
	ents, err := readDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if e.name == name {
			return e
		}
	}
	t.Fatalf("%s is not in %s", name, dir)
	return entry{}
}

func TestSubfolders(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, "real/", ".hidden/", "notes.txt")
	symlink(t, "real", filepath.Join(dir, "link"))
	symlink(t, "notes.txt", filepath.Join(dir, "filelink"))

	got, err := subfolders(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"link", "real"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestSymlinkPreview(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, "real/a.txt", "real/sub/")
	symlink(t, "real", filepath.Join(dir, "link"))

	p := previewOf(dir, entryNamed(t, dir, "link"))
	if !strings.Contains(p.body, "a.txt") || !strings.Contains(p.body, "sub/") {
		t.Fatalf("preview does not list the folder behind the link:\n%s", p.body)
	}
}
