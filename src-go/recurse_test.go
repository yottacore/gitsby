// Edits inside a submodule, with submodule.recurse on: refused where a checkout would drop them, and kept everywhere else.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

// subCommit tags a commit of the submodule, on top of from, with what change does to its files.
func subCommit(t *testing.T, clone, from, tag string, change func(sub string)) {
	t.Helper()
	sub := filepath.Join(clone, "sub")
	gittest.Git(t, sub, "checkout", "-q", from)
	change(sub)
	gittest.Git(t, sub, "add", "--all")
	gittest.Git(t, sub, "commit", "-q", "-m", tag)
	gittest.Git(t, sub, "tag", tag)
	gittest.Git(t, sub, "push", "-q", "origin", "HEAD:refs/heads/"+tag) // git push stops on a submodule commit its origin lacks
	gittest.Git(t, sub, "checkout", "-q", "one")
}

// withN is a commit of the submodule that has a file n.
func withN(t *testing.T, clone string) {
	t.Helper()
	subCommit(t, clone, "one", "n", func(sub string) { putFile(t, sub, "n", "theirs\n") })
}

// nestIn puts a submodule in the submodule, which every branch then has. Its commit 'a' is checked out, and 'b' has a file n.
func nestIn(t *testing.T, clone string) {
	t.Helper()
	src, srcClone := gittest.Repo(t)
	gittest.Git(t, srcClone, "tag", "a")
	putFile(t, srcClone, "n", "theirs\n")
	gittest.Git(t, srcClone, "add", "n")
	gittest.Git(t, srcClone, "commit", "-q", "-m", "b")
	gittest.Git(t, srcClone, "tag", "b")
	gittest.Git(t, srcClone, "push", "-q", "--tags", "origin", "main")
	subCommit(t, clone, "one", "nested", func(sub string) {
		gittest.Git(t, sub, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", src, "nest")
		gittest.Git(t, sub, "-C", "nest", "checkout", "-q", "a")
	})
	for _, branch := range []string{"main", "dev", "feat"} {
		records(t, clone, branch, "nested")
	}
	gittest.Git(t, clone, "submodule", "-q", "update", "--recursive")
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

// An untracked file is lost when the other commit has something in its place, or when there's a plain file in place of the submodule.
func TestSubmoduleUntrackedStopsCheckout(t *testing.T) { // [dh52x]
	onDev := func(c string) { withN(t, c); records(t, c, "dev", "n") }
	onDevAs := func(c, file string) {
		subCommit(t, c, "one", "n", func(sub string) { putFile(t, sub, file, "theirs\n") })
		records(t, c, "dev", "n")
	}
	for _, tc := range []struct {
		name, from, words, file, lists string
		setup                          func(clone string)
	}{
		{"a file where dev has one", "feat", "br switch dev", "n", "sub", onDev},
		{"a file where dev has a folder", "feat", "br switch dev", "n", "sub", func(c string) { onDevAs(c, "n/x") }},
		{"a folder where dev has a file", "feat", "br switch dev", "n/x", "sub", func(c string) { onDevAs(c, "n") }},
		{"in a nested submodule", "feat", "br switch dev", "nest/n", "sub/nest", func(c string) {
			nestIn(t, c)
			subCommit(t, c, "nested", "n", func(sub string) {
				gittest.Git(t, sub, "submodule", "-q", "update", "--init")
				gittest.Git(t, sub, "-C", "nest", "checkout", "-q", "b")
			})
			records(t, c, "dev", "n")
			gittest.Git(t, c, "submodule", "-q", "update", "--recursive")
		}},
		{"in a nested submodule dev has a file for", "feat", "br switch dev", "nest/new.txt", "sub/nest", func(c string) {
			nestIn(t, c)
			subCommit(t, c, "nested", "n", func(sub string) {
				gittest.Git(t, sub, "rm", "-q", "-f", "nest")
				putFile(t, sub, "nest", "theirs\n")
			})
			records(t, c, "dev", "n")
			gittest.Git(t, c, "submodule", "-q", "update", "--recursive")
		}},
		{"dev has a file for the submodule", "feat", "br switch dev", "new.txt", "sub", func(c string) {
			gittest.Git(t, c, "switch", "-q", "dev")
			gittest.Git(t, c, "rm", "-q", "-f", "sub")
			putFile(t, c, "sub", "theirs\n")
			gittest.Git(t, c, "add", "sub")
			gittest.Git(t, c, "commit", "-q", "-m", "plain sub")
			gittest.Git(t, c, "switch", "-q", "feat")
			gittest.Git(t, c, "submodule", "-q", "update", "--force")
		}},
		{"status.showUntrackedFiles=no", "feat", "br switch dev", "n", "sub", func(c string) {
			onDev(c)
			gittest.Git(t, c, "config", "status.showUntrackedFiles", "no")
			gittest.Git(t, c, "-C", "sub", "config", "status.showUntrackedFiles", "no")
		}},
		{"br create from main", "main", "br create new1", "n", "sub", onDev},
		{"br merge --staged", "feat", "br merge --staged", "n", "sub", func(c string) { onDev(c); gittest.Git(t, c, "push", "-q", "origin", "dev") }},
	} {
		clone := recurseRepo(t)
		tc.setup(clone)
		gittest.Git(t, clone, "switch", "-q", tc.from)
		putFile(t, clone, "sub/"+tc.file, "mine\n")
		gittest.Git(t, clone, "config", "submodule.recurse", "true")
		head := gittest.Git(t, clone, "rev-parse", "HEAD")
		p, _, _ := testPrinter()
		err := run(p, append(strings.Fields(tc.words), "-q"))
		if err == nil || !strings.Contains(err.Error(), "'git checkout dev' would overwrite edits here.") || !strings.Contains(err.Error(), "  "+tc.lists+" (untracked files)\n") || !strings.Contains(err.Error(), "Nothing was done.") {
			t.Errorf("%s: err = %v, want a refusal that names %s", tc.name, err, tc.lists)
		}
		if on := strings.TrimSpace(gittest.Git(t, clone, "branch", "--show-current")); on != tc.from || gittest.Git(t, clone, "rev-parse", "HEAD") != head {
			t.Errorf("%s: moved, on %s", tc.name, on)
		}
		wantKept(t, tc.name, clone, tc.file)
	}

	// The first pull records a commit with an n, and git can't check it out over this one. The checkout back from a merge that conflicts would write over it, and only the check right before that checkout can catch it.
	clone := recurseRepo(t)
	commitFile(t, clone, "dev", "a.txt", "dev's\n")
	commitFile(t, clone, "feat", "a.txt", "ours\n")
	gittest.Git(t, clone, "push", "-q", "origin", "dev", "feat")
	withN(t, clone)
	recordsOnOrigin(t, clone, "feat", "n")
	gittest.Git(t, clone, "reset", "-q", "--hard")
	putFile(t, clone, "sub/n", "mine\n")
	gittest.Git(t, clone, "config", "submodule.recurse", "true")
	p, _, _ := testPrinter()
	err := run(p, []string{"br", "merge", "-q"})
	if err == nil || !strings.Contains(err.Error(), "'git checkout feat' would overwrite edits here.") || !strings.Contains(err.Error(), "The run stopped before that checkout") {
		t.Errorf("the way back: err = %v, want a refusal of the checkout of feat", err)
	}
	wantKept(t, "the way back", clone, "n")
}

// A plain file in place of a folder above the submodule replaces the submodule's folder too, the same as one in place of the submodule.
func TestSubmoduleUntrackedUnderAFileStopsCheckout(t *testing.T) { // [dh53x]
	// moveDown puts a submodule of the repo at dir a folder down, and fileThere puts a plain file in that folder's place.
	moveDown := func(dir, name string) {
		if err := os.Mkdir(filepath.Join(dir, "libs"), 0o755); err != nil {
			t.Fatal(err)
		}
		gittest.Git(t, dir, "mv", name, "libs/"+name)
	}
	fileThere := func(dir, name string) {
		gittest.Git(t, dir, "rm", "-q", "-f", "libs/"+name)
		if err := os.RemoveAll(filepath.Join(dir, "libs")); err != nil {
			t.Fatal(err)
		}
		putFile(t, dir, "libs", "theirs\n")
	}
	for _, tc := range []struct {
		name, file, lists string
		setup             func(clone string)
	}{
		{"above the submodule", "libs/sub/new.txt", "libs/sub", func(c string) {
			moveDown(c, "sub")
			gittest.Git(t, c, "commit", "-q", "-m", "libs")
			gittest.Git(t, c, "switch", "-q", "-C", "dev")
			fileThere(c, "sub")
			gittest.Git(t, c, "add", "libs")
			gittest.Git(t, c, "commit", "-q", "-m", "plain libs")
			gittest.Git(t, c, "switch", "-q", "feat")
			gittest.Git(t, c, "submodule", "-q", "update", "--force")
		}},
		{"above a nested submodule", "sub/libs/nest/new.txt", "sub/libs/nest", func(c string) {
			nestIn(t, c)
			subCommit(t, c, "nested", "down", func(sub string) {
				gittest.Git(t, sub, "submodule", "-q", "update", "--init")
				moveDown(sub, "nest")
			})
			records(t, c, "feat", "down")
			subCommit(t, c, "down", "n", func(sub string) { fileThere(sub, "nest") })
			records(t, c, "dev", "n")
			gittest.Git(t, c, "submodule", "-q", "update", "--recursive", "--force")
		}},
	} {
		clone := recurseRepo(t)
		tc.setup(clone)
		putFile(t, clone, tc.file, "mine\n")
		gittest.Git(t, clone, "config", "submodule.recurse", "true")
		p, _, _ := testPrinter()
		err := run(p, []string{"br", "switch", "dev", "--no-fetch", "-q"})
		if err == nil || !strings.Contains(err.Error(), "  "+tc.lists+" (untracked files)\n") || !strings.Contains(err.Error(), "Nothing was done.") {
			t.Errorf("%s: err = %v, want a refusal that names %s", tc.name, err, tc.lists)
		}
		if body, err := os.ReadFile(filepath.Join(clone, tc.file)); err != nil || string(body) != "mine\n" {
			t.Errorf("%s: %s = %q, %v, want the edit", tc.name, tc.file, body, err)
		}
	}
}

// indexAs has a branch put one thing in the index in place of the submodule, by mode and object, so it works on a disk without symlinks, or one that ignores case.
func indexAs(t *testing.T, clone, branch, was, mode, object, path string) {
	t.Helper()
	from := strings.TrimSpace(gittest.Git(t, clone, "branch", "--show-current"))
	gittest.Git(t, clone, "switch", "-q", branch)
	gittest.Git(t, clone, "rm", "-q", "--cached", was)
	gittest.Git(t, clone, "update-index", "--add", "--cacheinfo", mode+","+strings.TrimSpace(gittest.Git(t, clone, "rev-parse", object))+","+path)
	gittest.Git(t, clone, "commit", "-q", "-m", path)
	gittest.Git(t, clone, "switch", "-q", "-f", from)
	gittest.Git(t, clone, "submodule", "-q", "update", "--force")
}

// libsRepo is recurseRepo with the submodule at libs/sub on dev and feat.
func libsRepo(t *testing.T) string {
	t.Helper()
	clone := recurseRepo(t)
	if err := os.Mkdir(filepath.Join(clone, "libs"), 0o750); err != nil {
		t.Fatal(err)
	}
	gittest.Git(t, clone, "mv", "sub", "libs/sub")
	gittest.Git(t, clone, "commit", "-q", "-m", "libs")
	gittest.Git(t, clone, "branch", "-q", "-f", "dev")
	return clone
}

func TestSubmoduleUntrackedUnderOtherThings(t *testing.T) { // [dh54h]
	for _, tc := range []struct {
		name, mode, object, path string
		stops                    bool
	}{
		{"a symlink", "120000", "HEAD:a.txt", "libs", true},
		{"another submodule", "160000", "HEAD", "libs", true},
		{"a folder without it", "100644", "HEAD:a.txt", "libs/a.txt", false},
		{"a file whose name only starts the same", "100644", "HEAD:a.txt", "lib", false},
	} {
		clone := libsRepo(t)
		indexAs(t, clone, "dev", "libs/sub", tc.mode, tc.object, tc.path)
		putFile(t, clone, "libs/sub/new.txt", "mine\n")
		gittest.Git(t, clone, "config", "submodule.recurse", "true")
		p, _, _ := testPrinter()
		err := run(p, []string{"br", "switch", "dev", "--no-fetch", "-q"})
		if stopped := err != nil && strings.Contains(err.Error(), "  libs/sub (untracked files)\n") && strings.Contains(err.Error(), "Nothing was done."); stopped != tc.stops || (err != nil && !stopped) {
			t.Errorf("%s: err = %v, want a refusal %v", tc.name, err, tc.stops)
		}
		if body, err := os.ReadFile(filepath.Join(clone, "libs/sub/new.txt")); err != nil || string(body) != "mine\n" {
			t.Errorf("%s: libs/sub/new.txt = %q, %v, want the edit", tc.name, body, err)
		}
	}
}

// Where the disk ignores case, a file Libs is in the way of libs/sub too.
func TestSubmodulesAtIgnoresCase(t *testing.T) { // [dh54j]
	for _, tc := range []struct{ mode, object, path, ignores, want string }{
		{"100644", "HEAD:a.txt", "Libs", "true", plainFile},
		{"100644", "HEAD:a.txt", "Libs", "false", ""},
		{"100644", "HEAD:a.txt", "libs/Sub", "true", plainFile},
		{"160000", "HEAD", "Libs", "true", otherSubmodule},
		{"160000", "HEAD", "Libs/sub", "true", ""}, // git keeps the files there
		{"100644", "HEAD:a.txt", "Libs/sub/x", "true", ""},
	} {
		clone := libsRepo(t)
		gittest.Git(t, clone, "config", "core.ignorecase", "false") // so git takes the names as given
		indexAs(t, clone, "dev", "libs/sub", tc.mode, tc.object, tc.path)
		gittest.Git(t, clone, "config", "core.ignorecase", tc.ignores)
		if at, ok := submodulesAt("", "dev", []subEdit{{path: "libs/sub"}}); !ok || at["libs/sub"] != tc.want {
			t.Errorf("%s %s with ignorecase %s: %v, %v, want %q", tc.mode, tc.path, tc.ignores, at, ok, tc.want)
		}
	}
}

// Each submodule gets its own result, whatever the others in the same folder have.
func TestSubmodulesAtSeveral(t *testing.T) { // [dh551]
	clone := libsRepo(t)
	one := strings.TrimSpace(gittest.Git(t, clone, "rev-parse", "HEAD"))
	gittest.Git(t, clone, "update-index", "--add", "--cacheinfo", "160000,"+one+",libs/deep/sub2")
	gittest.Git(t, clone, "update-index", "--add", "--cacheinfo", "100644,"+strings.TrimSpace(gittest.Git(t, clone, "rev-parse", "HEAD:a.txt"))+",plain")
	gittest.Git(t, clone, "commit", "-q", "-m", "more")
	want := map[string]string{"libs/deep/sub2": one, "libs/sub": strings.TrimSpace(gittest.Git(t, clone, "rev-parse", "HEAD:libs/sub")), "plain/x/sub": plainFile}
	for _, ignores := range []string{"false", "true"} {
		gittest.Git(t, clone, "config", "core.ignorecase", ignores)
		at, ok := submodulesAt("", "HEAD", []subEdit{{path: "gone/sub"}, {path: "libs/deep/sub2"}, {path: "libs/sub"}, {path: "plain/x/sub"}})
		if !ok || !maps.Equal(at, want) {
			t.Errorf("ignorecase %s: %v, %v, want %v", ignores, at, ok, want)
		}
	}
}

func TestSubmoduleUntrackedUnderAnotherCaseStopsCheckout(t *testing.T) { // [dh54k]
	probe := t.TempDir()
	putFile(t, probe, "Probe", "")
	if !pathExists(filepath.Join(probe, "pROBE")) {
		t.Skip("the disk tells case apart")
	}
	for _, path := range []string{"Libs", "libs/Sub"} {
		clone := libsRepo(t)
		indexAs(t, clone, "dev", "libs/sub", "100644", "HEAD:a.txt", path)
		putFile(t, clone, "libs/sub/new.txt", "mine\n")
		gittest.Git(t, clone, "config", "submodule.recurse", "true")
		p, _, _ := testPrinter()
		err := run(p, []string{"br", "switch", "dev", "--no-fetch", "-q"})
		if err == nil || !strings.Contains(err.Error(), "  libs/sub (untracked files)\n") || !strings.Contains(err.Error(), "Nothing was done.") {
			t.Errorf("%s: err = %v, want a refusal that names libs/sub", path, err)
		}
		if body, err := os.ReadFile(filepath.Join(clone, "libs/sub/new.txt")); err != nil || string(body) != "mine\n" {
			t.Errorf("%s: libs/sub/new.txt = %q, %v, want the edit", path, body, err)
		}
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
		{"an untracked file beside the one dev adds", "feat", "br switch dev", "new.txt", "true", func(c string) { withN(t, c); records(t, c, "dev", "n") }},
		{"an untracked file, and a tracked one dev changes was touched", "feat", "br switch dev", "new.txt", "true", func(c string) {
			subCommit(t, c, "one", "f2", func(sub string) { putFile(t, sub, "f.txt", "f2\n") })
			records(t, c, "dev", "f2")
			old := time.Now().Add(-time.Hour)
			if err := os.Chtimes(filepath.Join(c, "sub", "f.txt"), old, old); err != nil {
				t.Fatal(err)
			}
		}},
		{"an untracked file, to a branch without the submodule", "feat", "br switch bare", "new.txt", "true", func(c string) { gittest.Git(t, c, "branch", "-q", "bare", "main~1") }},
		{"an untracked file in dev's way, submodule.recurse off", "feat", "br switch dev", "n", "false", func(c string) { withN(t, c); records(t, c, "dev", "n") }},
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

// git writes over an ignored file at the top level too, so one in a submodule is no reason to refuse.
func TestSubmoduleIgnoredFileDoesntStop(t *testing.T) { // [dh52y]
	clone := recurseRepo(t)
	withN(t, clone)
	records(t, clone, "dev", "n")
	exclude := strings.TrimSpace(gittest.Git(t, clone, "-C", "sub", "rev-parse", "--path-format=absolute", "--git-path", "info/exclude"))
	if err := os.WriteFile(exclude, []byte("n\nkeep/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	putFile(t, clone, "sub/n", "mine\n")
	putFile(t, clone, "sub/keep/new.txt", "mine\n")
	putFile(t, clone, "sub/new.txt", "mine\n") // so the submodule is checked at all
	gittest.Git(t, clone, "config", "submodule.recurse", "true")
	p, _, _ := testPrinter()
	if err := run(p, []string{"br", "switch", "dev", "-q"}); err != nil {
		t.Error(err)
	}
	wantKept(t, "ignored", clone, "keep/new.txt")
	wantKept(t, "ignored", clone, "new.txt")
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

// The line that drops a stopped operation, run as printed.
func TestAbortLineKeepsSubmoduleEdits(t *testing.T) { // [dh52z]
	for _, op := range []string{"merge", "cherry-pick", "revert"} {
		for _, recurse := range []string{"true", "false"} {
			clone := recurseRepo(t)
			commitFile(t, clone, "dev", "a.txt", "dev's\n")
			commitFile(t, clone, "feat", "a.txt", "ours\n")
			commitFile(t, clone, "feat", "a.txt", "ours again\n")
			from := "dev"
			if op == "revert" {
				from = "feat~1"
			}
			stop := exec.Command("git", op, from)
			if err := stop.Run(); err == nil {
				t.Fatalf("git %s %s didn't stop", op, from)
			}
			putFile(t, clone, "sub/f.txt", "mine\n")
			gittest.Git(t, clone, "config", "submodule.recurse", recurse)
			p, _, _ := testPrinter()
			err := run(p, []string{"br", "switch", "dev", "-q"})
			if err == nil {
				t.Fatalf("%s: not refused", op)
			}
			want := "git " + op + " --abort"
			if recurse == "true" {
				want = "git -c submodule.recurse=false " + op + " --abort"
			}
			line := ""
			for _, l := range strings.Split(err.Error(), "\n") {
				if strings.HasSuffix(l, "--abort") {
					line = strings.TrimSpace(l)
				}
			}
			if line != want {
				t.Errorf("%s, submodule.recurse=%s: printed %q, want %q", op, recurse, line, want)
			}
			if line != "" {
				gittest.Git(t, clone, strings.Fields(line)[1:]...)
			}
			if gittest.Git(t, clone, "status", "--porcelain", "--untracked-files=no", "--ignore-submodules=all") != "" {
				t.Errorf("%s: still stopped after %q", op, line)
			}
			wantKept(t, op+", submodule.recurse="+recurse, clone, "f.txt")
		}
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
