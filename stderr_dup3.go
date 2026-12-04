//go:build linux && !amd64

package main

import (
	"os"

	"golang.org/x/sys/unix"
)

func redirectStderr(f *os.File) {
	_ = unix.Dup3(int(f.Fd()), 2, 0)
}
