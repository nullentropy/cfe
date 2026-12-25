//go:build unix

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestFIFO(t *testing.T) {
	dir := t.TempDir()
	pipe := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skip("cannot make a FIFO here:", err)
	}
	ents, err := readDir(dir)
	if err != nil || len(ents) != 1 {
		t.Fatalf("readDir: %v, %v", ents, err)
	}

	var viewErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		previewOf(dir, ents[0])
		_, _, viewErr = viewOf(dir, ents[0], false)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Error("previewing or opening a FIFO blocked")
		for i := 0; i < 100; i++ {
			select {
			case <-done:
				return
			case <-time.After(20 * time.Millisecond):
				if w, err := os.OpenFile(pipe, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
					w.Close()
				}
			}
		}
		return
	}
	if viewErr == nil {
		t.Error("the viewer opened a FIFO")
	}
}
