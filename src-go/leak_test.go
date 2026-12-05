// A goroutine still running once every test has finished fails the run, whoever
// started it. Per-test checks can't sit beside t.Parallel, so it's the whole run.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"testing"

	"github.com/yottacore/gitsby/internal/kit/leakcheck"
)

// Suppressions go here by function name only, with the backlog ID beside each.
func TestMain(m *testing.M) { // [de545]
	// A test runs this binary as gitsby itself, from a git alias, as a user's git runs gitsby.
	if os.Getenv(testMainVar) == "1" {
		main()
		os.Exit(0)
	}
	// A git a test starts may run this binary as gh's helper, through the GH_PATH grantEnv gives, as a real run's git runs gitsby.
	if ghCredential(os.Args[1:], os.Stdin, os.Stdout) {
		os.Exit(0)
	}
	leakcheck.Main(m)
}
