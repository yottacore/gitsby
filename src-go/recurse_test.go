// Edits inside a submodule, with submodule.recurse on: refused where a checkout would drop them, and kept everywhere else.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yottacore/gitsby/internal/kit/gittest"
)

// recurseRepo is a clone with main, dev, feat and hotfix/x, all level with origin, and a submodule at its commit 'one'. It also has a commit 'two', which records sets on a branch. feat is checked out.
func recurseRepo(t *testing.T) string {
	t.Helper()
	sub, subClone := gittest.Repo(t)
	putFile(t, subClone, "f.txt", "f\n")
	gittest.Git(t, subClone, "add", "f.txt")
	gittest.Git(t, subClone, "commit", "-q", "-m", "one")
	gittest.Git(t, subClone, "tag", "one")
	gittest.Git(t, subClone, "commit", "-q", "--allow-empty", "-m", "two")
	gittest.Git(t, subClone, "tag", "two")
	gittest.Git(t, subClone, "push", "-q", "--tags", "origin", "main")
	_, clone := gittest.Repo(t)
	unsetEnv(t, "GITSBY_CONFIG", "GH_TOKEN", "GITEA_TOKEN")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	gittest.Git(t, clone, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", sub, "sub")
	gittest.Git(t, clone, "-C", "sub", "checkout", "-q", "one")
	putFile(t, clone, "a.txt", "a\n")
	gittest.Git(t, clone, "add", "a.txt", "sub")
	gittest.Git(t, clone, "commit", "-q", "-m", "a")
	for _, branch := range []string{"dev", "feat", "hotfix/x"} {
		gittest.Git(t, clone, "branch", "-q", branch)
	}
	gittest.Git(t, clone, "push", "-q", "-u", "origin", "main", "dev", "feat", "hotfix/x")
	gittest.Git(t, clone, "switch", "-q", "feat")
	t.Chdir(clone)
	return clone
}

// records commits, on the branch, the submodule at that commit of its own.
func records(t *testing.T, clone, branch, commit string) {
	t.Helper()
	from := strings.TrimSpace(gittest.Git(t, clone, "branch", "--show-current"))
	gittest.Git(t, clone, "switch", "-q", branch)
	gittest.Git(t, clone, "update-index", "--cacheinfo", "160000,"+strings.TrimSpace(gittest.Git(t, clone, "-C", "sub", "rev-parse", commit+"^{commit}"))+",sub")
	gittest.Git(t, clone, "commit", "-q", "-m", "sub at "+commit)
	gittest.Git(t, clone, "switch", "-q", from)
}

// recordsOnOrigin is records with only origin's copy of the branch moved.
func recordsOnOrigin(t *testing.T, clone, branch, commit string) {
	t.Helper()
	was := strings.TrimSpace(gittest.Git(t, clone, "rev-parse", branch))
	records(t, clone, branch, commit)
	gittest.Git(t, clone, "push", "-q", "origin", branch)
	gittest.Git(t, clone, "update-ref", "refs/heads/"+branch, was)
}

func commitFile(t *testing.T, clone, branch, name, body string) {
	t.Helper()
	from := strings.TrimSpace(gittest.Git(t, clone, "branch", "--show-current"))
	gittest.Git(t, clone, "switch", "-q", branch)
	putFile(t, clone, name, body)
	gittest.Git(t, clone, "add", name)
	gittest.Git(t, clone, "commit", "-q", "-m", name)
	gittest.Git(t, clone, "switch", "-q", from)
}

// wantKept: the file in the submodule still has the edit.
func wantKept(t *testing.T, name, clone, file string) {
	t.Helper()
	if body, err := os.ReadFile(filepath.Join(clone, "sub", file)); err != nil || string(body) != "mine\n" {
		t.Errorf("%s: sub/%s = %q, %v, want the edit", name, file, body, err)
	}
}

func TestSubmoduleEditsStopCheckout(t *testing.T) { // [dh27k]
	for _, tc := range []struct {
		name, from, words, at string // at is the branch whose checkout is refused
		setup                 func(clone string)
	}{
		{"br switch", "feat", "br switch dev", "dev", func(c string) { records(t, c, "dev", "two") }},
		{"br switch --staged", "feat", "br switch dev --staged", "dev", func(c string) { records(t, c, "dev", "two") }},
		{"br switch from main", "main", "br switch dev", "dev", func(c string) { records(t, c, "dev", "two") }},
		{"br create from main", "main", "br create new1", "dev", func(c string) { records(t, c, "dev", "two") }},
		{"br create from feat", "feat", "br create new1", "dev", func(c string) { records(t, c, "dev", "two") }},
		{"br hotfix from dev", "dev", "br hotfix new1", "main", func(c string) { records(t, c, "main", "two") }},
		{"br merge", "feat", "br merge", "dev", func(c string) { records(t, c, "dev", "two"); gittest.Git(t, c, "push", "-q", "origin", "dev") }},
		{"br merge, at the back-merge", "hotfix/x", "br merge", "dev", func(c string) { records(t, c, "dev", "two"); gittest.Git(t, c, "push", "-q", "origin", "dev") }},
		{"release", "feat", "release v1.0.0", "main", func(c string) { records(t, c, "main", "two") }},
		{"release, past a pull that moves it", "feat", "release v1.0.0", "main", func(c string) { recordsOnOrigin(t, c, "dev", "two") }},
		{"release, going back", "feat", "release v1.0.0", "dev", func(c string) { records(t, c, "feat", "two") }},
		{"release with no dev, going back past a pull that moves it", "feat", "release v1.0.0", "feat", func(c string) {
			gittest.Git(t, c, "push", "-q", "origin", "--delete", "dev")
			gittest.Git(t, c, "branch", "-q", "-D", "dev")
			recordsOnOrigin(t, c, "main", "two")
		}},
		{"a branch without it", "feat", "br switch bare", "bare", func(c string) {
			gittest.Git(t, c, "branch", "-q", "bare", "main~1")
		}},
		{"submodule.sub.ignore=all", "feat", "br switch dev", "dev", func(c string) {
			records(t, c, "dev", "two")
			gittest.Git(t, c, "config", "submodule.sub.ignore", "all")
		}},
		{"moved, and the pull puts it back", "feat", "br switch dev", "dev", func(c string) {
			records(t, c, "dev", "two")
			gittest.Git(t, c, "-C", "sub", "checkout", "-q", "two")
		}},
		{"moved, so its commit moves too", "feat", "br switch dev --no-fetch", "dev", func(c string) { gittest.Git(t, c, "-C", "sub", "checkout", "-q", "two") }},
	} {
		clone := recurseRepo(t)
		tc.setup(clone)
		gittest.Git(t, clone, "switch", "-q", tc.from)
		putFile(t, clone, "sub/f.txt", "mine\n")
		gittest.Git(t, clone, "config", "submodule.recurse", "true")
		head := gittest.Git(t, clone, "rev-parse", "HEAD")
		p, _, _ := testPrinter()
		err := run(p, append(strings.Fields(tc.words), "-q"))
		if err == nil || !strings.Contains(err.Error(), "'git checkout "+tc.at+"' would overwrite edits here.") || !strings.Contains(err.Error(), "  sub") || !strings.Contains(err.Error(), "Nothing was done.") {
			t.Errorf("%s: err = %v, want a refusal of the checkout of %s", tc.name, err, tc.at)
		}
		if on := strings.TrimSpace(gittest.Git(t, clone, "branch", "--show-current")); on != tc.from || gittest.Git(t, clone, "rev-parse", "HEAD") != head {
			t.Errorf("%s: moved, on %s", tc.name, on)
		}
		wantKept(t, tc.name, clone, "f.txt")
	}
}

func TestSubmoduleEditsRideAlong(t *testing.T) { // [dh27m]
	for _, tc := range []struct {
		name, from, words, file, recurse string
		setup                            func(clone string)
	}{
		{"the same commit", "feat", "br switch dev", "f.txt", "true", func(string) {}},
		{"the same commit, all the way through a release", "feat", "release v1.0.0", "f.txt", "true", func(c string) { commitFile(t, c, "dev", "b.txt", "b\n") }},
		{"an untracked file", "feat", "br switch dev", "new.txt", "true", func(c string) { records(t, c, "dev", "two") }},
		{"submodule.recurse off", "feat", "br switch dev", "f.txt", "false", func(c string) { records(t, c, "dev", "two") }},
		{"only the pull moves it", "feat", "br switch dev", "f.txt", "true", func(c string) { recordsOnOrigin(t, c, "dev", "two") }},
		{"moved to the commit dev has", "feat", "br switch dev --no-fetch", "f.txt", "true", func(c string) {
			records(t, c, "dev", "two")
			gittest.Git(t, c, "-C", "sub", "checkout", "-q", "two")
		}},
		{"staged at the commit dev has", "feat", "br switch dev", "f.txt", "true", func(c string) {
			records(t, c, "dev", "two")
			gittest.Git(t, c, "-C", "sub", "checkout", "-q", "two")
			gittest.Git(t, c, "add", "sub")
		}},
		{"behind, so left out of the commit", "feat", "br switch dev", "f.txt", "true", func(c string) {
			records(t, c, "dev", "two")
			records(t, c, "feat", "two")
		}},
		{"behind, so left out of the commit, with no pull", "feat", "br switch dev --no-fetch", "f.txt", "true", func(c string) {
			records(t, c, "dev", "two")
			records(t, c, "feat", "two")
		}},
		{"moved and not staged, which --staged leaves be", "feat", "br switch dev --staged --no-fetch", "f.txt", "true", func(c string) { gittest.Git(t, c, "-C", "sub", "checkout", "-q", "two") }},
		{"staged at the commit dev has, and carried", "main", "br create new1", "f.txt", "true", func(c string) {
			records(t, c, "dev", "two")
			gittest.Git(t, c, "switch", "-q", "main")
			gittest.Git(t, c, "-C", "sub", "checkout", "-q", "two")
			gittest.Git(t, c, "add", "sub")
		}},
	} {
		clone := recurseRepo(t)
		tc.setup(clone)
		gittest.Git(t, clone, "switch", "-q", tc.from)
		gittest.Git(t, clone, "config", "submodule.recurse", tc.recurse)
		putFile(t, clone, "sub/"+tc.file, "mine\n")
		p, _, _ := testPrinter()
		if err := run(p, append(strings.Fields(tc.words), "-q")); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		wantKept(t, tc.name, clone, tc.file)
	}
}

// The abort of a merge that conflicts resets submodules too, even ones no branch moved. And the way back can move one the pull moved, which only the checkout itself can catch.
func TestSubmoduleEditsKeptWhenMergeBacksOut(t *testing.T) { // [dh27n]
	for _, tc := range []struct {
		name, from, want, on string
		setup                func(clone string)
	}{
		{"nothing moves it", "feat", "Stopped with nothing merged.", "feat", func(string) {}},
		{"the pull moved it", "feat", "The run stopped before that checkout", "dev", func(c string) { recordsOnOrigin(t, c, "dev", "two") }},
		{"the back-merge", "hotfix/x", "", "dev", func(string) {}},
	} {
		clone := recurseRepo(t)
		commitFile(t, clone, "dev", "a.txt", "dev's\n")
		gittest.Git(t, clone, "push", "-q", "origin", "dev")
		commitFile(t, clone, tc.from, "a.txt", "ours\n")
		tc.setup(clone)
		gittest.Git(t, clone, "switch", "-q", tc.from)
		putFile(t, clone, "sub/f.txt", "mine\n")
		gittest.Git(t, clone, "config", "submodule.recurse", "true")
		p, _, _ := testPrinter()
		err := run(p, []string{"br", "merge", "-q"})
		if (tc.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
		if on := strings.TrimSpace(gittest.Git(t, clone, "branch", "--show-current")); on != tc.on {
			t.Errorf("%s: on %s, want %s", tc.name, on, tc.on)
		}
		wantKept(t, tc.name, clone, "f.txt")
	}
}

// pr ok, whose git host tool can check a branch out too. The plan's own walk, since a real one needs a git host.
func TestSubmoduleEditsStopPrOk(t *testing.T) { // [dh27p]
	for _, tc := range []struct {
		name, base, moved, at string
		backOnly              bool
	}{
		{"into dev", "dev", "dev", "dev", false},
		{"into main, at the back-merge", "main", "dev", "dev", false},
		{"only the back-merge left", "main", "dev", "dev", true},
		{"into dev, and only main moved", "dev", "main", "", false},
	} {
		clone := recurseRepo(t)
		records(t, clone, tc.moved, "two")
		putFile(t, clone, "sub/f.txt", "mine\n")
		gittest.Git(t, clone, "config", "submodule.recurse", "true")
		a := newApp(newPrinter())
		a.workTop = clone
		a.cmd = command{name: "pr", arg: "ok", arg2: "1"}
		a.pr.sub, a.pr.num, a.pr.headBranch, a.pr.baseBranch, a.pr.backOnly = "ok", "1", "feat", tc.base, tc.backOnly
		err := a.refuseSubmoduleReset()
		if (tc.at == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), "'git checkout "+tc.at+"' would overwrite")) {
			t.Errorf("%s: err = %v, want a refusal at %q", tc.name, err, tc.at)
		}
	}
}
