//	Copyright (c) 2026 Bubbles
//	Licensed under The MIT License (MIT). Full text at:
//		https://mit-license.org/
//	SPDX-License-Identifier: MIT

//go:build linux

package tty

import (
	"os"
	"syscall"
	"unsafe"
)

// IsTerminal says whether f is a terminal, by asking for its settings, which
// only a terminal has.
func IsTerminal(f *os.File) bool {
	var t syscall.Termios
	return ioctl(f, syscall.TCGETS, unsafe.Pointer(&t)) // #nosec G103 -- a struct for the kernel to fill, used only during the call
}
