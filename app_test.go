package main

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func testApp(t *testing.T) (*app, chan func()) {
	t.Helper()
	a := newApp(t.TempDir(), defaultPrefs())
	queue := make(chan func(), 64)
	a.post = func(fn func()) { queue <- fn }
	return a, queue
}

func settle(t *testing.T, queue chan func(), done func() bool) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for !done() {
		select {
		case fn := <-queue:
			fn()
		case <-deadline:
			t.Fatal("the app never got there")
		}
	}
}

func TestSlowFolder(t *testing.T) {
	a, queue := testApp(t)
	release := make(chan struct{})
	a.list = func(string) ([]entry, error) {
		<-release
		return []entry{named("a.txt")}, nil
	}

	returned := make(chan struct{})
	go func() {
		a.visit("/slow")
		close(returned)
	}()
	select {
	case <-returned:
	case <-time.After(time.Second):
		close(release)
		<-returned
		t.Fatal("opening a folder waited for its listing")
	}
	close(release)
	settle(t, queue, func() bool { return a.x.cur == "/slow" })
	if _, ok := a.x.entry("a.txt"); !ok {
		t.Fatal("the listing was not shown once it landed")
	}
}

func TestStaleListing(t *testing.T) {
	a, queue := testApp(t)
	release := make(chan struct{})
	a.list = func(path string) ([]entry, error) {
		if path == "/slow" {
			<-release
		}
		return nil, nil
	}

	var slowEnded bool
	var slowErr error
	a.open("/slow", newVisit, func(err error) { slowEnded, slowErr = true, err })
	a.visit("/fast")
	settle(t, queue, func() bool { return a.x.cur == "/fast" })
	close(release)
	settle(t, queue, func() bool { return slowEnded })

	if a.x.cur != "/fast" {
		t.Fatalf("the older listing replaced the newer one: showing %s", a.x.cur)
	}
	if !errors.Is(slowErr, errSuperseded) {
		t.Fatalf("the dropped open reported %v", slowErr)
	}
}

func TestHistory(t *testing.T) {
	a, queue := testApp(t)
	a.list = func(string) ([]entry, error) { return nil, nil }
	at := func(path string) func() bool { return func() bool { return a.x.cur == path } }

	for _, p := range []string{"/a", "/b", "/c"} {
		a.visit(p)
		settle(t, queue, at(p))
	}
	a.back()
	a.back()
	settle(t, queue, at("/a"))
	a.forward()
	settle(t, queue, at("/b"))

	a.visit("/d")
	settle(t, queue, at("/d"))
	a.forward()
	a.back()
	settle(t, queue, at("/b"))
	if got := a.x.history; len(got) != 3 || got[2] != "/d" {
		t.Fatalf("history is %v, want [/a /b /d]", got)
	}
}

func TestSymlinkOpen(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, "real/inside.txt")
	symlink(t, "real", filepath.Join(dir, "link"))
	a, queue := testApp(t)

	a.visit(dir)
	settle(t, queue, func() bool { return a.x.cur == dir })
	if got := rowCells(entryNamed(t, dir, "link"))[6]; got != "Open" {
		t.Errorf("the row's action is %q, want Open", got)
	}
	a.activate("link")
	settle(t, queue, func() bool { return a.x.cur == filepath.Join(dir, "link") })
	if _, ok := a.x.entry("inside.txt"); !ok {
		t.Fatal("the folder behind the link was not listed")
	}
}
