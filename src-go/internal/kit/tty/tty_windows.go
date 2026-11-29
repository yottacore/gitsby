//	Copyright (c) 2026 Bubbles
//	Licensed under The MIT License (MIT). Full text at:
//		https://mit-license.org/
//	SPDX-License-Identifier: MIT

//go:build windows

package tty

import (
	"os"
	"syscall"
	"unsafe"
)

// IsTerminal says whether f is a console. Files, pipes, and NUL all refuse the
// console-mode query.
func IsTerminal(f *os.File) bool {
	ok := false
	withHandle(f, func(h syscall.Handle) {
		var mode uint32
		ok = syscall.GetConsoleMode(h, &mode) == nil
	})
	return ok
}

// Cols is the console window's width, or 0 when f isn't a console. It's the
// window and not the buffer, since a buffer can be wider than what shows.
func Cols(f *os.File) int {
	var info struct {
		size, cursor             struct{ x, y int16 }
		attributes               uint16
		left, top, right, bottom int16
		maxSize                  struct{ x, y int16 }
	}
	// Looked up here and not in a package var, so a program that never asks
	// does no work at start.
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetConsoleScreenBufferInfo")
	ok := false
	withHandle(f, func(h syscall.Handle) {
		r, _, _ := proc.Call(uintptr(h), uintptr(unsafe.Pointer(&info))) // #nosec G103 -- a struct for the console to fill, used only during the call
		ok = r != 0
	})
	if !ok {
		return 0
	}
	return int(info.right) - int(info.left) + 1
}

// withHandle runs fn on f's handle, or not at all when f is closed or nil.
func withHandle(f *os.File, fn func(h syscall.Handle)) {
	rc, err := f.SyscallConn()
	if err != nil {
		return
	}
	_ = rc.Control(func(fd uintptr) { fn(syscall.Handle(fd)) }) // an error means fn never ran, which callers take as no
}
