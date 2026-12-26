// --staged on its own: the flag's reach, and reading the tree into what is
// committed and what stays.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yottacore/gitsby/internal/kit/gittest"
)

func TestParseArgsStaged(t *testing.T) { // [ddht8]
	for _, spelling := range []string{"--staged", "-staged", "--STAGED"} {
		opt, cmd, _, err := parseArgs([]string{"pullcom", spelling})
		if err != nil || !opt.staged || cmd.name != "pullcom" {
			t.Errorf("%s: staged=%v cmd=%q err=%v", spelling, opt.staged, cmd.name, err)
		}
	}
	opt, _, _, err := parseArgs([]string{"pullcom"})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if opt.staged {
		t.Error("staged is on without the flag")
	}
}

// Every command that would commit the whole tree anyway refuses it, rather than sweeping in the edits it was typed to keep out. pr create and release refused it until 2026-10-05, and take it since.
func TestStagedRefusedElsewhere(t *testing.T) { // [ddht9]
	staged := options{staged: true, typed: map[string]bool{"--staged": true}}
	for _, cmd := range []command{{name: "pullcom"}, {name: "sync"}, {name: "br-create"}, {name: "br-hotfix"}, {name: "br-switch"}, {name: "br-merge"},
		{name: "release"}, {name: "pr", arg: "create"}} {
		if err := checkOptionsUsed(typedName(cmd), staged); err != nil {
			t.Errorf("%s %s refused: %v", cmd.name, cmd.arg, err)
		}
	}
	for _, sub := range []string{"new", "Create"} {
		if err := settleChecked("pr", sub, "--staged"); err != nil {
			t.Errorf("pr %s refused: %v", sub, err)
		}
	}
	for _, cmd := range []command{{name: "pr"}, {name: "pr", arg: "ok", arg2: "7"}, {name: "pr", arg: "7"}, {name: "repo-create"}, {name: "repo-connect"},
		{name: "status"}, {name: "br-prune"}, {name: "account-set"}} {
		if err := checkOptionsUsed(typedName(cmd), staged); err == nil {
			t.Errorf("%s %s took --staged", cmd.name, cmd.arg)
		}
		if err := checkOptionsUsed(typedName(cmd), options{}); err != nil {
			t.Errorf("%s %s refused with no --staged: %v", cmd.name, cmd.arg, err)
		}
	}
}

func TestParseStatusZ(t *testing.T) { // [ddhta]
	out := "M  staged.go\x00 M edited.go\x00MM both.go\x00A  added.go\x00AM added-then-edited.go\x00" +
		"D  gone.go\x00 D deleted-here.go\x00?? new dir/file name.txt\x00!! ignored.o\x00UU conflict.go\x00"
	split := parseStatusZ(out)
	wantStaged := []string{"staged.go", "both.go", "added.go", "added-then-edited.go", "gone.go", "conflict.go"}
	wantLeft := []string{"edited.go", "both.go", "added-then-edited.go", "deleted-here.go", "new dir/file name.txt", "conflict.go"}
	if !slices.Equal(split.staged, wantStaged) {
		t.Errorf("staged = %q, want %q", split.staged, wantStaged)
	}
	if !slices.Equal(split.left, wantLeft) {
		t.Errorf("left = %q, want %q", split.left, wantLeft)
	}
	if empty := parseStatusZ(""); len(empty.staged)+len(empty.left) != 0 {
		t.Errorf("a clean tree read as %+v", empty)
	}
}

// stagedRepo is a clone standing on dev, with feat behind it by whatever change makes, and feat checked out.
func stagedRepo(t *testing.T, change func(clone string)) string {
	t.Helper()
	_, clone := gittest.Repo(t)
	unsetEnv(t, "GITSBY_CONFIG", "GH_TOKEN", "GITEA_TOKEN")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	putFile(t, clone, "a.txt", "a\n")
	gittest.Git(t, clone, "add", "a.txt")
	gittest.Git(t, clone, "commit", "-q", "-m", "a")
	gittest.Git(t, clone, "branch", "-q", "feat")
	gittest.Git(t, clone, "switch", "-q", "-c", "dev")
	change(clone)
	gittest.Git(t, clone, "commit", "-q", "-m", "dev's")
	gittest.Git(t, clone, "push", "-q", "-u", "origin", "main", "dev", "feat")
	gittest.Git(t, clone, "switch", "-q", "feat")
	t.Chdir(clone)
	return clone
}

func putFile(t *testing.T, clone, name, body string) {
	t.Helper()
	file := filepath.Join(clone, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A file where the target has a folder, or in a folder where it has a file, stops a checkout after the commit and the push. git's own merge and checkout drop a staged one without a word.
func TestStagedRefusesFileInTheWay(t *testing.T) { // [dh1kk]
	for _, tc := range []struct{ name, theirs, ours, words string }{
		{"left where dev has a file", "foo", "foo/x", "br switch dev"},
		{"left where dev has a folder", "foo/y", "foo", "br switch dev"},
		{"staged where dev has a file", "foo", "foo/x", "pullcom"},
	} {
		clone := stagedRepo(t, func(clone string) {
			putFile(t, clone, tc.theirs, "theirs\n")
			gittest.Git(t, clone, "add", tc.theirs)
		})
		putFile(t, clone, tc.ours, "ours\n")
		if tc.words == "pullcom" {
			gittest.Git(t, clone, "add", tc.ours)
			gittest.Git(t, clone, "branch", "-q", "--set-upstream-to", "origin/dev")
		} else {
			putFile(t, clone, "s.txt", "s\n")
			gittest.Git(t, clone, "add", "s.txt")
		}
		head := gittest.Git(t, clone, "rev-parse", "HEAD")
		p, _, _ := testPrinter()
		err := run(p, append(strings.Fields(tc.words), "--staged", "-q", "-m", "m"))
		if err == nil || !strings.Contains(err.Error(), "would overwrite edits here") || !strings.Contains(err.Error(), tc.ours) {
			t.Errorf("%s: err = %v, want a refusal naming %s", tc.name, err, tc.ours)
		}
		if now := gittest.Git(t, clone, "rev-parse", "HEAD"); now != head {
			t.Errorf("%s: HEAD moved", tc.name)
		}
		if body, err := os.ReadFile(filepath.Join(clone, filepath.FromSlash(tc.ours))); err != nil || string(body) != "ours\n" {
			t.Errorf("%s: %s = %q, %v", tc.name, tc.ours, body, err)
		}
	}
}

// git carries a submodule's own edits over a checkout, so they're no reason to refuse. With submodule.recurse on it keeps an untracked file the other commit doesn't have, and TestSubmoduleEditsStopCheckout and TestSubmoduleUntrackedStopsCheckout have what it doesn't keep.
func TestStagedCarriesSubmoduleEdits(t *testing.T) { // [dh1km]
	sub, _ := gittest.Repo(t)
	clone := stagedRepo(t, func(clone string) {
		gittest.Git(t, clone, "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "sub")
		gittest.Git(t, clone, "commit", "-q", "-m", "sub")
		gittest.Git(t, clone, "branch", "-q", "-f", "feat")
		gittest.Git(t, clone, "-C", "sub", "commit", "-q", "--allow-empty", "-m", "bump")
		gittest.Git(t, clone, "add", "sub")
	})
	gittest.Git(t, clone, "submodule", "-q", "update")
	putFile(t, clone, "sub/new.txt", "mine\n")
	a := newApp(newPrinter())
	a.workTop = clone
	split, failure := readTreeSplit()
	if failure != "" || !slices.Equal(split.left, []string{"sub"}) {
		t.Fatalf("left = %q, %q, want sub", split.left, failure)
	}
	a.split = &split
	if err := a.stagedCheckoutCheck("dev", split.left, true); err != nil {
		t.Errorf("refused over a submodule's own edits: %v", err)
	}
	gittest.Git(t, clone, "config", "submodule.recurse", "true")
	a = newApp(newPrinter())
	a.workTop = clone
	a.split = &split
	if err := a.stagedCheckoutCheck("dev", split.left, true); err != nil {
		t.Errorf("refused over an untracked file with submodule.recurse on: %v", err)
	}
}

// Without --staged, br create and br hotfix off a protected branch still carry the tree, and git's checkout drops a staged file with a file in its folder's place.
func TestCarriedFileInTheWay(t *testing.T) { // [dh27q]
	theirs := func(name, body string) func(string) {
		return func(clone string) {
			putFile(t, clone, name, body)
			gittest.Git(t, clone, "add", name)
		}
	}
	for _, tc := range []struct {
		name, words, ours, body string
		change, setup           func(clone string)
		refused                 bool
	}{
		{"br create, a file where the folder is", "br create zed", "foo/x", "ours\n", theirs("foo", "theirs\n"), nil, true},
		{"br create, a folder where the file is", "br create zed", "foo", "ours\n", theirs("foo/y", "theirs\n"), nil, true},
		{"br create, the file gone from dev", "br create zed", "a.txt/x", "ours\n", func(clone string) { gittest.Git(t, clone, "rm", "-q", "a.txt") }, func(clone string) { gittest.Git(t, clone, "rm", "-q", "a.txt") }, true},
		{"br create, the same file", "br create zed", "foo", "theirs\n", theirs("foo", "theirs\n"), nil, false},
		{"br create, the same file where HEAD has a folder", "br create zed", "a.txt", "theirs\n", func(clone string) {
			theirs("a.txt", "theirs\n")(clone)
			gittest.Git(t, clone, "commit", "-q", "-m", "a file")
			gittest.Git(t, clone, "switch", "-q", "main")
			gittest.Git(t, clone, "rm", "-q", "a.txt")
			theirs("a.txt/y", "y\n")(clone)
			gittest.Git(t, clone, "commit", "-q", "-m", "a folder")
			gittest.Git(t, clone, "switch", "-q", "dev")
			theirs("b.txt", "b\n")(clone)
		}, func(clone string) { gittest.Git(t, clone, "rm", "-q", "a.txt/y") }, true},
		{"br create, the same folder where HEAD has a file", "br create zed", "a.txt/x", "theirs\n", func(clone string) {
			gittest.Git(t, clone, "rm", "-q", "a.txt")
			theirs("a.txt/x", "theirs\n")(clone)
		}, func(clone string) { gittest.Git(t, clone, "rm", "-q", "a.txt") }, false},
		{"br create, another file", "br create zed", "bar/x", "ours\n", theirs("foo", "theirs\n"), nil, false},
		{"br hotfix, a file where the folder is", "br hotfix zed", "foo/x", "ours\n", theirs("b.txt", "b\n"), func(clone string) {
			gittest.Git(t, clone, "switch", "-q", "main")
			theirs("foo", "theirs\n")(clone)
			gittest.Git(t, clone, "commit", "-q", "-m", "main's")
			gittest.Git(t, clone, "switch", "-q", "dev")
		}, true},
	} {
		clone := stagedRepo(t, tc.change)
		from := "main"
		if strings.HasPrefix(tc.words, "br hotfix") {
			from = "dev"
		}
		gittest.Git(t, clone, "switch", "-q", from)
		if tc.setup != nil {
			tc.setup(clone)
		}
		putFile(t, clone, tc.ours, tc.body)
		gittest.Git(t, clone, "add", tc.ours)
		p, _, _ := testPrinter()
		err := run(p, append(strings.Fields(tc.words), "-q"))
		on := strings.TrimSpace(gittest.Git(t, clone, "branch", "--show-current"))
		if tc.refused && (err == nil || !strings.Contains(err.Error(), "would overwrite edits here.") || !strings.Contains(err.Error(), tc.ours) || strings.Contains(err.Error(), "--staged") || on != from) {
			t.Errorf("%s: on %s, err = %v, want a refusal naming %s", tc.name, on, err, tc.ours)
		}
		if !tc.refused && (err != nil || on == from) {
			t.Errorf("%s: on %s, err = %v, want the new branch", tc.name, on, err)
		}
		if body, err := os.ReadFile(filepath.Join(clone, filepath.FromSlash(tc.ours))); err != nil || string(body) != tc.body {
			t.Errorf("%s: %s = %q, %v", tc.name, tc.ours, body, err)
		}
	}
}

// git does stop on a plain file where the submodule goes, and on a staged move of a submodule the pull moves too.
func TestStagedRefusesOverSubmodule(t *testing.T) { // [dh1kp]
	sub, _ := gittest.Repo(t)
	add := func(clone string) {
		gittest.Git(t, clone, "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "sub")
	}
	try := func(name, clone string, words ...string) {
		t.Helper()
		head := gittest.Git(t, clone, "rev-parse", "HEAD")
		p, _, _ := testPrinter()
		if err := run(p, append(words, "--staged", "-q", "-m", "m")); err == nil || !strings.Contains(err.Error(), "would overwrite edits here") {
			t.Errorf("%s: err = %v, want a refusal", name, err)
		}
		if now := gittest.Git(t, clone, "rev-parse", "HEAD"); now != head {
			t.Errorf("%s: HEAD moved", name)
		}
	}

	clone := stagedRepo(t, add)
	if err := os.Rename(filepath.Join(clone, "sub"), filepath.Join(t.TempDir(), "sub")); err != nil {
		t.Fatal(err)
	}
	putFile(t, clone, "sub", "mine\n")
	putFile(t, clone, "s.txt", "s\n")
	gittest.Git(t, clone, "add", "s.txt")
	try("a file where dev has the submodule", clone, "br", "switch", "dev")

	clone = stagedRepo(t, func(clone string) {
		add(clone)
		gittest.Git(t, clone, "commit", "-q", "-m", "sub")
		gittest.Git(t, clone, "branch", "-q", "-f", "feat")
		gittest.Git(t, clone, "-C", "sub", "commit", "-q", "--allow-empty", "-m", "theirs")
		gittest.Git(t, clone, "add", "sub")
	})
	gittest.Git(t, clone, "submodule", "-q", "update")
	gittest.Git(t, clone, "-C", "sub", "commit", "-q", "--allow-empty", "-m", "ours")
	gittest.Git(t, clone, "add", "sub")
	gittest.Git(t, clone, "branch", "-q", "--set-upstream-to", "origin/dev")
	try("a staged move of the submodule", clone, "pullcom")
}

func TestStagedRefusesWhenGitCannotSay(t *testing.T) { // [dh1kn]
	clone := stagedRepo(t, func(clone string) {
		putFile(t, clone, "a.txt", "b\n")
		gittest.Git(t, clone, "add", "a.txt")
	})
	putFile(t, clone, "a.txt", "mine\n")
	putFile(t, clone, "s.txt", "s\n")
	gittest.Git(t, clone, "add", "s.txt")
	gittest.Git(t, clone, "config", "status.showStash", "bogus")
	try := func(want string) {
		t.Helper()
		p, _, _ := testPrinter()
		if err := run(p, []string{"br", "switch", "dev", "--staged", "-q", "-m", "m"}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
	}
	try("Couldn't tell what is staged")
	gittest.Git(t, clone, "config", "--unset", "status.showStash")
	tree := strings.TrimSpace(gittest.Git(t, clone, "rev-parse", "dev^{tree}"))
	if err := os.Remove(filepath.Join(clone, ".git", "objects", tree[:2], tree[2:])); err != nil {
		t.Fatal(err)
	}
	try("Couldn't tell whether 'git checkout dev' would overwrite edits here")
}

// On a branch with no commit yet there's no HEAD to compare, but git still checks dev out and brings the staged file along.
func TestStagedCreateFromUnbornBranch(t *testing.T) { // [dh1m3]
	clone := stagedRepo(t, func(clone string) {
		putFile(t, clone, "b.txt", "theirs\n")
		gittest.Git(t, clone, "add", "b.txt")
	})
	gittest.Git(t, clone, "branch", "-q", "-D", "main")
	gittest.Git(t, clone, "switch", "-q", "--orphan", "main")
	putFile(t, clone, "n.txt", "ours\n")
	gittest.Git(t, clone, "add", "n.txt")
	p, _, _ := testPrinter()
	if err := run(p, []string{"br", "create", "zed", "--staged", "-q"}); err != nil {
		t.Fatalf("br create --staged: %v", err)
	}
	if got := strings.TrimSpace(gittest.Git(t, clone, "status", "--porcelain")); got != "A  n.txt" {
		t.Errorf("status = %q, want n.txt still staged", got)
	}
	if got := strings.TrimSpace(gittest.Git(t, clone, "branch", "--show-current")); got != "zed" {
		t.Errorf("on %q, want zed", got)
	}
}

// git writes out all of dev there, so a file in the way is still refused, staged or not. One staged the same as dev's isn't in the way.
func TestStagedUnbornBranchInTheWay(t *testing.T) { // [dh1ma]
	for _, tc := range []struct {
		name, theirs, ours, body string
		stage, refused           bool
	}{
		{"staged where dev has a file", "foo", "foo/x", "ours\n", true, true},
		{"staged where dev has a folder", "foo/y", "foo", "ours\n", true, true},
		{"staged, not the same as dev's", "foo", "foo", "ours\n", true, true},
		{"untracked, and dev has one", "foo", "foo", "ours\n", false, true},
		{"staged, the same as dev's", "foo", "foo", "theirs\n", true, false},
	} {
		clone := stagedRepo(t, func(clone string) {
			putFile(t, clone, tc.theirs, "theirs\n")
			gittest.Git(t, clone, "add", tc.theirs)
		})
		gittest.Git(t, clone, "branch", "-q", "-D", "main")
		gittest.Git(t, clone, "switch", "-q", "--orphan", "main")
		putFile(t, clone, tc.ours, tc.body)
		if tc.stage {
			gittest.Git(t, clone, "add", tc.ours)
		}
		p, _, _ := testPrinter()
		err := run(p, []string{"br", "create", "zed", "--staged", "-q"})
		on := strings.TrimSpace(gittest.Git(t, clone, "branch", "--show-current"))
		if tc.refused && (err == nil || !strings.Contains(err.Error(), "'git checkout dev' would overwrite edits here.") || on != "main") {
			t.Errorf("%s: on %s, err = %v, want a refusal", tc.name, on, err)
		}
		if !tc.refused && (err != nil || on != "zed") {
			t.Errorf("%s: on %s, err = %v, want zed", tc.name, on, err)
		}
		if body, err := os.ReadFile(filepath.Join(clone, filepath.FromSlash(tc.ours))); err != nil || string(body) != tc.body {
			t.Errorf("%s: %s = %q, %v", tc.name, tc.ours, body, err)
		}
	}
}

func TestStagedHotfixFromUnbornBranch(t *testing.T) { // [dh1mb]
	clone := stagedRepo(t, func(clone string) {
		putFile(t, clone, "b.txt", "theirs\n")
		gittest.Git(t, clone, "add", "b.txt")
	})
	gittest.Git(t, clone, "branch", "-q", "-D", "dev")
	gittest.Git(t, clone, "switch", "-q", "--orphan", "dev")
	putFile(t, clone, "n.txt", "ours\n")
	gittest.Git(t, clone, "add", "n.txt")
	p, _, _ := testPrinter()
	if err := run(p, []string{"br", "hotfix", "zed", "--staged", "-q"}); err != nil {
		t.Fatalf("br hotfix --staged: %v", err)
	}
	if got := strings.TrimSpace(gittest.Git(t, clone, "status", "--porcelain")); got != "A  n.txt" {
		t.Errorf("status = %q, want n.txt still staged", got)
	}
}
