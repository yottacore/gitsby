//	Copyright (c) 2026 Bubbles
//	Licensed under The MIT License (MIT). Full text at:
//		https://mit-license.org/
//	SPDX-License-Identifier: MIT

//go:build !linux && !windows && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly

package tty

import "os"

// IsTerminal can only ask whether f is a character device here, since there's
// no terminal query. That's wrong for /dev/null.
func IsTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// Cols is always 0, since there's nothing here to ask.
func Cols(*os.File) int { return 0 }
