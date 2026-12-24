// The state display's lists, as laid out before printing.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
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

// whoami's Account line said git went over https with the account's token on an origin whose port gets none, with no hint why (2026120721522000).
func TestAccountLineSaysWhyGitGetsNoToken(t *testing.T) { // [dgc1z]
	t.Chdir(t.TempDir())
	show := func(url string) string {
		var out bytes.Buffer
		a := newApp(&printer{out: &out, err: &out})
		a.git.originURL.set(url)
		a.acct.ghWho, a.acct.source, a.acct.usedHTTPSAuth = "alice", "an account block named 'w'", true
		a.showAccountLine()
		return strings.Join(strings.Fields(out.String()), " ")
	}
	for _, url := range []string{"https://gitea.example.test:3000/acme/proj.git", "http://gitea.example.test/acme/proj.git"} {
		got := show(url)
		if strings.Contains(got, "git over https") || !strings.Contains(got, "Note: Git gets no token from it here.") {
			t.Errorf("%s: got %q, want the note and no 'git over https'", url, got)
		}
	}
	if got := show("https://gitea.example.test:443/acme/proj.git"); !strings.Contains(got, "git over https") || strings.Contains(got, "no token") {
		t.Errorf("port 443: got %q, want 'git over https' and no note", got)
	}
}

// A clone's header read the host from the repo it was run from, and with none it offered 'origin' as the host to set.
func TestCloneHeaderNamesTheClonesHost(t *testing.T) { // [dh1bs]
	t.Chdir(t.TempDir())
	show := func(cmd, origin, key, value string) string {
		var out bytes.Buffer
		a := newApp(&printer{out: &out, err: &out})
		a.git.originURL.set(origin)
		a.cmd.name, a.cmd.arg = cmd, "https://gitea.example.test/o/r.git"
		a.acct.name, a.acct.source, a.acct.otherHost = "work", "an account block named 'work'", true
		a.cfg.values, a.cfg.badHost = map[string]string{}, map[string]bool{"work": key == "badhost"}
		if key != "badhost" {
			a.cfg.values["account.work."+key] = value
		}
		a.remote.offline = true
		a.showIdentity(a.cmd.arg)
		return strings.Join(strings.Fields(strings.ReplaceAll(out.String(), acctCont, " ")), " ")
	}
	for _, account := range [][2]string{{"ghaccount", "alice"}, {"host", "ghe.example.test"}, {"badhost", ""}} {
		for _, origin := range []string{"", "git@github.com:acme/proj.git", "https://codeberg.example.test/acme/proj.git"} {
			got := show("repo-clone", origin, account[0], account[1])
			if !strings.Contains(got, "no access token used for gitea.example.test") || !strings.Contains(got, "account set work host gitea.example.test") {
				t.Errorf("%v, origin %q: got %q, want the clone's host", account, origin, got)
			}
			for _, not := range []string{"origin", "this repo", "This repo", "Git host", "codeberg"} {
				if strings.Contains(got, not) {
					t.Errorf("%v, origin %q: got %q, want no %q", account, origin, got, not)
				}
			}
		}
	}
	// Any other command is still about origin.
	got := show("sync", "https://codeberg.example.test/acme/proj.git", "host", "ghe.example.test")
	if !strings.Contains(got, "declared for ghe.example.test, and this repo's origin is at codeberg.example.test. A token") || !strings.Contains(got, "Git host .....: codeberg.example.test") {
		t.Errorf("sync: got %q, want origin's host", got)
	}
}

// Inside a repo on ssh, a clone's header offered to switch that repo to https.
func TestCloneHeaderLeavesTheSSHHintOut(t *testing.T) { // [dh1bv]
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte("tok_x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newApp(newPrinter())
	a.git.originURL.set("git@gitea.example.test:acme/proj.git")
	a.acct.name = "work"
	a.cfg.values = map[string]string{"account.work.host": "gitea.example.test", "account.work.tokenfile": file}
	if !a.convertibleToHTTPS() {
		t.Fatal("sync in a repo on ssh isn't told of https")
	}
	a.cmd.name = "repo-clone"
	if a.convertibleToHTTPS() {
		t.Error("a clone is told about the repo it's run from")
	}
}

// The gh line and the host line end the same way: nothing for a read, and for a write how the CLI's login sits with the ssh key's.
func TestCLILinesCompareTheKey(t *testing.T) { // [dh1bz]
	fakeTool(t, "tea", "exit 1")
	const url = "git@gitea.example.test:acme/proj.git"
	for _, c := range []struct {
		write        bool
		keyWho, note string
	}{
		{true, "bob", "  <-- NOT the ssh key's account ('bob')"},
		{true, "?", " (no ssh identity to compare)"},
		{true, "Alice", ""},
		{false, "bob", ""},
	} {
		var out bytes.Buffer
		a := newApp(&printer{out: &out, err: &out})
		a.git.originRef.set(remoteRef{host: "gitea.example.test", owner: "acme", name: "proj"})
		a.remote.isCommand, a.remote.isWrite, a.remote.tool, a.remote.probeURL = true, c.write, toolGh, url
		a.remote.sshLogins = map[string]string{url: c.keyWho}
		a.remote.login.set("alice")
		a.host.login.set(hostAnswer{user: "alice"})
		a.showGhLine()
		a.showHostLine()
		want := "GitHub (gh) ..: alice" + c.note + "\nGit host .....: gitea.example.test (tea): alice" + c.note + "\n"
		if out.String() != want {
			t.Errorf("write %v, key %q: got %q, want %q", c.write, c.keyWho, out.String(), want)
		}
	}
}

// With no origin, status and whoami say so rather than leave the line blank.
func TestNoRemoteSaysNone(t *testing.T) { // [dh1c0]
	gittest.Isolate(t)
	dir := t.TempDir()
	gittest.Git(t, dir, "init", "--quiet")
	t.Chdir(dir)
	for name, show := range map[string]func(a *app){"whoami": (*app).cmdWhoami, "status": func(a *app) { a.showStatus(false) }} {
		var out bytes.Buffer
		show(newApp(&printer{out: &out, err: &out}))
		if !strings.Contains(out.String(), "\n"+remoteLabel+"(none)\n") {
			t.Errorf("%s: got %q, want the remote as (none)", name, out.String())
		}
	}
}

// A block whose host was ignored gets a Fix to paste. With no host to name, as with no origin or a local one, it still has to be a command gitsby takes.
func TestIgnoredHostFixHasAValue(t *testing.T) { // [dh1cg]
	t.Chdir(t.TempDir())
	for _, c := range [][3]string{{"whoami", "", ""}, {"whoami", "", "/srv/proj.git"}, {"repo-clone", "/srv/proj.git", ""}} {
		var out bytes.Buffer
		a := newApp(&printer{out: &out, err: &out})
		a.cmd.name, a.cmd.arg = c[0], c[1]
		a.git.originURL.set(c[2])
		a.acct.name, a.acct.source, a.acct.otherHost = "work", "an account block named 'work'", true
		a.cfg.badHost = map[string]bool{"work": true}
		a.showAccountUnapplied()
		if got := out.String(); strings.Contains(got, pasteLine(runtime.GOOS, meName+" account set work host", "")) {
			t.Errorf("%q: got %q, want no command with an empty value", c, got)
		}
	}
}
