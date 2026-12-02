// The state display's lists, as laid out before printing.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/yottacore/gitsby/internal/kit/gittest"
)

// The Incoming list's columns come from git's tabs, and no tab is left for
// printable to escape.
func TestNameStatusColumns(t *testing.T) { // [dfhhz]
	out := "M\tfileB.txt\nR087\told name.txt\tnew name.txt\nA\t\"tab\\there.txt\"\nC100\ta\tb\n"
	want := []string{
		"M     fileB.txt",
		"R087  old name.txt -> new name.txt",
		"A     \"tab\\there.txt\"",
		"C100  a -> b",
	}
	got := nameStatusColumns(out)
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	for _, line := range got {
		if strings.Contains(printable(line), "◉") {
			t.Errorf("escape left in %q", printable(line))
		}
	}
}

// A git status that fails listed nothing, so the plan said the tree was clean (2026120215101442).
func TestShowChangesStatusFails(t *testing.T) { // [dg3kj]
	_, clone := gittest.Repo(t)
	t.Chdir(clone)
	show := func() string {
		var out bytes.Buffer
		a := newApp(&printer{out: &out, err: &out})
		a.showChanges()
		return out.String()
	}
	if got := show(); !strings.Contains(got, "(working tree clean)") {
		t.Fatalf("clean clone: got %q, want the clean line", got)
	}
	gittest.Git(t, clone, "config", "status.showUntrackedFiles", "bogus")
	got := show()
	if strings.Contains(got, "(working tree clean)") || !strings.Contains(got, "(unknown - git status failed: ") || !strings.Contains(got, "bogus") {
		t.Errorf("with git status failing: got %q, want the unknown line with git's reason", got)
	}
}
