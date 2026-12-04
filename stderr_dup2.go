//go:build !windows && (!linux || amd64)

package main

import (
	"os"
	"syscall"
)

func redirectStderr(f *os.File) {
	_ = syscall.Dup2(int(f.Fd()), 2)
}
