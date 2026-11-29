//	Copyright (c) 2026 Bubbles
//	Licensed under The MIT License (MIT). Full text at:
//		https://mit-license.org/
//	SPDX-License-Identifier: MIT

// Package leakcheck fails a package's tests when they leave a goroutine
// running. A package turns it on with a TestMain of one line:
//
//	func TestMain(m *testing.M) { leakcheck.Main(m) }
package leakcheck

import (
	"os"
	"testing"

	"go.uber.org/goleak"
)

// Env turns the check off when set to anything at all, "0" included, for a
// run under a debugger or a soak that keeps workers on purpose.
const Env = "CICD_NO_LEAKCHECK"

// Main runs the tests, checks for leaks, and exits with the result.
func Main(m *testing.M, opts ...goleak.Option) {
	os.Exit(Run(m, opts...))
}

// Run is Main without the exit, for a TestMain that has cleanup to do first.
// A leak turns a passing run's 0 into 1. A failing run keeps its own code, and
// isn't checked, since its goroutines are often stuck on the failure.
func Run(m *testing.M, opts ...goleak.Option) int {
	if os.Getenv(Env) != "" {
		return m.Run()
	}
	code := 0
	opts = append(opts[:len(opts):len(opts)], goleak.Cleanup(func(c int) { code = c }))
	goleak.VerifyTestMain(m, opts...)
	return code
}
