//	Copyright (c) 2026 Bubbles
//	Licensed under The MIT License (MIT). Full text at:
//		https://mit-license.org/
//	SPDX-License-Identifier: MIT

//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package tty

import (
	"os"
	"syscall"
	"unsafe"
)

// Cols is the terminal's width in columns, or 0 when f isn't a terminal. A pty
// nobody has sized says 0 as well.
func Cols(f *os.File) int {
	var size struct{ rows, cols, xpixel, ypixel uint16 }
	if !ioctl(f, syscall.TIOCGWINSZ, unsafe.Pointer(&size)) { // #nosec G103 -- a struct for the kernel to fill, used only during the call
		return 0
	}
	return int(size.cols)
}

// ioctl makes one request of f and says whether it worked. It goes through
// SyscallConn, since f.Fd would switch f to blocking mode for good.
func ioctl(f *os.File, req uintptr, arg unsafe.Pointer) bool {
	rc, err := f.SyscallConn()
	if err != nil {
		return false
	}
	var errno syscall.Errno
	if err := rc.Control(func(fd uintptr) {
		_, _, errno = syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg))
	}); err != nil {
		return false
	}
	return errno == 0
}
