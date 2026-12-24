// Which hotfix changes want a release. The names are all there is to go on, so
// this table is the rule.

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

func TestDocsOnly(t *testing.T) { // [dcnqz]
	tests := []struct {
		files []string
		want  bool
	}{
		{nil, true},
		{[]string{""}, true},
		{[]string{"README.md", "docs/setup.png", "LICENSE", "Doc/guide.html", "notes.TXT"}, true},
		{[]string{"README.md", "src-go/main.go"}, false},
		{[]string{"lib/tool.py"}, false},
		{[]string{"install.bash"}, false},
		{[]string{"sub/docs/shot.png"}, false}, // only a docs folder at the top
	}
	for _, tc := range tests {
		if got := docsOnly(tc.files); got != tc.want {
			t.Errorf("docsOnly(%q) = %v, want %v", tc.files, got, tc.want)
		}
	}
}

// git quotes a name with a letter outside ASCII, and lists only the new name of a moved file. Read that way, a docs change got the note and a tool moved into docs didn't.
func TestHotfixNoteReadsNamesWhole(t *testing.T) { // [dh1a4]
	_, clone := gittest.Repo(t)
	t.Chdir(clone)
	write := func(name, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		gittest.Git(t, clone, "add", name)
	}
	write("tool.py", strings.Repeat("print('a tool')\n", 20))
	gittest.Git(t, clone, "commit", "-q", "-m", "tool")
	gittest.Git(t, clone, "tag", "v1.0.0")
	gittest.Git(t, clone, "checkout", "-q", "-b", "hotfix/docs")
	write("docs/é.png", "a picture")
	write("Übersicht.md", "words")
	gittest.Git(t, clone, "commit", "-q", "-m", "docs")
	gittest.Git(t, clone, "checkout", "-q", "-b", "hotfix/move", "main")
	if err := os.MkdirAll("docs", 0o700); err != nil {
		t.Fatal(err)
	}
	gittest.Git(t, clone, "mv", "tool.py", "docs/tool.md")
	gittest.Git(t, clone, "commit", "-q", "-m", "move")
	for branch, want := range map[string]bool{"hotfix/docs": false, "hotfix/move": true} {
		p, out, _ := testPrinter()
		newApp(p).warnHotfixTouchedCode(branch, "main")
		if got := strings.Contains(out.String(), "changes more than documentation"); got != want {
			t.Errorf("%s: noted %v, want %v: %q", branch, got, want, out.String())
		}
	}
}

// A repo started with 'git init -b <name>' and never cloned has no origin/HEAD and
// none of the usual names, and guessing "main" there named a branch that did not
// exist. A lone branch is the default by elimination, and an unborn one by the
// name HEAD already has.
func TestResolveDefaultBranchWithoutOrigin(t *testing.T) { // [dd5g8]
	// Was inline here. The kit has it.
	gittest.Isolate(t)
	git := func(args ...string) {
		t.Helper()
		gittest.Git(t, "", args...)
	}
	tests := []struct {
		branch string
		commit bool
	}{
		{"mainline", true},
		{"trunkish", false},
	}
	for _, tc := range tests {
		t.Chdir(t.TempDir())
		git("init", "-q", "-b", tc.branch)
		if tc.commit {
			git("commit", "-q", "--allow-empty", "-m", "first")
		}
		if got := (&app{}).resolveDefaultBranch(); got != tc.branch {
			t.Errorf("resolveDefaultBranch() with commit=%v = %q, want %q", tc.commit, got, tc.branch)
		}
	}
}

// git can't keep zed beside zed/x, and says so only at the checkout or the push, after the work is parked. Run whole, since what matters is that nothing moved.
func TestNameClashRefusedFirst(t *testing.T) { // [dh1a3]
	origin, clone := gittest.Repo(t)
	t.Setenv("HOME", t.TempDir())
	for _, name := range []string{"GITSBY_CONFIG", "XDG_CONFIG_HOME", "APPDATA", "GH_TOKEN"} {
		t.Setenv(name, "")
	}
	fakeTool(t, "gh", "exit 1")
	notes := filepath.Join(clone, "notes.txt")
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(notes, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gittest.Git(t, clone, "push", "-q", "origin", "HEAD:refs/heads/dev", "HEAD:refs/heads/zed/x", "HEAD:refs/heads/far", "HEAD:refs/heads/tall/x")
	gittest.Git(t, clone, "fetch", "-q")
	gittest.Git(t, clone, "branch", "-q", "dev", "origin/dev")
	for _, name := range []string{"zed", "side/y", "hotfix"} {
		gittest.Git(t, clone, "branch", "-q", name)
	}
	gittest.Git(t, clone, "checkout", "-q", "-b", "work")
	write("one\n")
	gittest.Git(t, clone, "add", "notes.txt")
	gittest.Git(t, clone, "commit", "-q", "-m", "one")
	gittest.Git(t, clone, "push", "-q", "-u", "origin", "work")
	write("two\n")
	// The other way around: dev only on origin, and a branch under it here.
	under := filepath.Join(filepath.Dir(clone), "under")
	gittest.Git(t, filepath.Dir(clone), "clone", "-q", origin, under)
	gittest.Git(t, under, "checkout", "-q", "-b", "dev/foo")

	state := func(dir string) string {
		return gittest.Git(t, dir, "symbolic-ref", "HEAD") + gittest.Git(t, dir, "status", "--porcelain") + gittest.Git(t, dir, "for-each-ref") + gittest.Git(t, origin, "for-each-ref")
	}
	for _, tc := range []struct {
		dir, words string
		want       []string
	}{
		{clone, "br switch zed/x", []string{"Can't check out 'zed/x' from origin, since there is a branch 'zed' here", "git branch -m zed <new-name>"}},
		{clone, "br create dev/x", []string{"Can't make a branch 'dev/x', since there is a branch 'dev' here"}},
		{clone, "br create side", []string{"Can't make a branch 'side', since there is a branch 'side/y' here"}},
		{clone, "br hotfix h1", []string{"Can't make a branch 'hotfix/h1', since there is a branch 'hotfix' here"}},
		{clone, "br create far/x", []string{"Can't make a branch 'far/x', since origin has a branch 'far'"}},
		{clone, "br create tall", []string{"Can't make a branch 'tall', since origin has a branch 'tall/x'"}},
		{under, "br create next", []string{"Can't check out 'dev' from origin, since there is a branch 'dev/foo' here", "git branch -m dev/foo <new-name>"}},
	} {
		t.Run(tc.words, func(t *testing.T) {
			t.Chdir(tc.dir)
			before := state(tc.dir)
			p, _, _ := testPrinter()
			err := run(p, append(strings.Fields(tc.words), "-q"))
			for _, want := range tc.want {
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("got %v, want %q", err, want)
				}
			}
			if after := state(tc.dir); after != before {
				t.Errorf("it moved something\nbefore:\n%safter:\n%s", before, after)
			}
		})
	}
	// A shared start isn't a folder, and a branch already here is only switched to.
	t.Chdir(clone)
	a := newApp(newPrinter())
	for _, name := range []string{"zedx", "side/z", "farx", "tall-x", "hotfixes"} {
		if err := a.checkNewBranchName(name); err != nil {
			t.Errorf("checkNewBranchName(%q) = %v, want it allowed", name, err)
		}
	}
	for _, name := range []string{"zed", "far"} {
		a.cmd.name, a.cmd.arg = "br-switch", name
		if err := a.refuseHeldBranch(); err != nil {
			t.Errorf("br switch %s: refused: %v", name, err)
		}
	}
}
