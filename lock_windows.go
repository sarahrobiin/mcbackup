package main

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

var lockFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")

func lock(path string) (*os.File, error) {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	var ov syscall.Overlapped
	r, _, e := lockFileEx.Call(f.Fd(), 3, 0, 0xffffffff, 0x7fffffff, uintptr(unsafe.Pointer(&ov)))
	if r == 0 {
		f.Close()
		return nil, fmt.Errorf("cannot lock %s: %w", path, e)
	}
	return f, nil
}
