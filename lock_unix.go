//go:build linux || darwin

package main

import (
	"fmt"
	"os"
	"syscall"
)

func lock(path string) (*os.File, error) {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	l := syscall.Flock_t{Type: syscall.F_WRLCK, Whence: 0, Start: 0, Len: 0}
	if e = syscall.FcntlFlock(f.Fd(), syscall.F_SETLK, &l); e != nil {
		f.Close()
		return nil, fmt.Errorf("cannot lock %s: %w", path, e)
	}
	return f, nil
}
