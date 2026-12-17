//	Copyright (c) 2026 Bubbles
//	Licensed under The MIT License (MIT). Full text at:
//		https://mit-license.org/
//	SPDX-License-Identifier: MIT

// Package tty says whether a file is a terminal, and how wide it is.
//
// It asks the terminal itself, the way the shell's [[ -t 0 ]] does. A test for
// a character device passes for /dev/null too, and a program that then waits
// for someone to type reads nothing.
package tty
