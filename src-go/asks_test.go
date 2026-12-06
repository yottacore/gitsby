// An answer the run already has, or can't use, is not asked for again. Each
// check puts a stand-in for the tool first on PATH and counts its calls.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yottacore/gitsby/internal/kit/gittest"
)

// logCalls puts a shell stand-in for tool first on PATH. It logs each call, then
// runs body, which can hand the call on to the real tool. It returns the log.
func logCalls(t *testing.T, tool, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-ins are shell scripts")
	}
	dir := t.TempDir()
	logFile := filepath.Join(dir, tool+".log")
	script := "#!/bin/sh\necho \"$*\" >> '" + logFile + "'\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, tool), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return logFile
}

// logGit is logCalls for git, handing every call on to the real one.
func logGit(t *testing.T) string {
	t.Helper()
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	return logCalls(t, "git", `exec '`+gitPath+`' "$@"`)
}

// callsTo counts the logged calls that contain what.
func callsTo(t *testing.T, logFile, what string) int {
	t.Helper()
	data, err := os.ReadFile(logFile)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	n := 0
	for _, line := range strings.Split(string(data), "\n") {
		if line != "" && strings.Contains(line, what) {
			n++
		}
	}
	return n
}

func TestConvertibleAsksGhOnlyForSSH(t *testing.T) { // [ddgbm]
	_, clone := gittest.Repo(t)
	t.Chdir(clone)
	ghLog := logCalls(t, "gh", "exit 1")
	gittest.Git(t, clone, "remote", "set-url", "origin", "https://github.com/acme/proj.git")
	a := newApp(newPrinter())
	a.acct.name = "acme"
	if a.convertibleToHTTPS() {
		t.Error("an https origin was offered the move to https")
	}
	if n := callsTo(t, ghLog, ""); n != 0 {
		t.Errorf("gh was asked %d times about an https origin", n)
	}
	// The stand-in does answer, where the question means something.
	gittest.Git(t, clone, "remote", "set-url", "origin", "git@github.com:acme/proj.git")
	a = newApp(newPrinter())
	a.acct.name = "acme"
	a.convertibleToHTTPS()
	if n := callsTo(t, ghLog, "git_protocol"); n != 1 {
		t.Errorf("gh was asked %d times for its protocol on an ssh origin, want 1", n)
	}
}

func TestEnterRepoSettlesTopLevel(t *testing.T) { // [ddgbn]
	origin, clone := gittest.Repo(t)
	gitLog := logGit(t)
	top, err := filepath.EvalSymlinks(clone)
	if err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(clone, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	a := newApp(newPrinter())
	a.cmd.name = "status"
	if err := a.enterRepo(); err != nil || !a.inRepo {
		t.Fatalf("enterRepo in a work tree: inRepo %v, %v", a.inRepo, err)
	}
	if got := a.contextDir(); got != top {
		t.Errorf("contextDir() = %q, want %q", got, top)
	}
	if n := callsTo(t, gitLog, "rev-parse"); n != 1 {
		t.Errorf("rev-parse ran %d times, want 1", n)
	}
	for _, tc := range []struct{ dir, want string }{
		{origin, "bare repository"},
		{filepath.Join(clone, ".git"), "'.git' directory"},
	} {
		t.Chdir(tc.dir)
		a := newApp(newPrinter())
		a.cmd.name = "status"
		if err := a.enterRepo(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("enterRepo in %s: %v, want %q", tc.dir, err, tc.want)
		}
	}
	// Outside a repo the folder is the context, and git is asked once there too.
	outside := t.TempDir()
	t.Chdir(outside)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(gitLog, 0); err != nil {
		t.Fatal(err)
	}
	a = newApp(newPrinter())
	a.cmd.name = "whoami"
	if err := a.enterRepo(); err != nil || a.inRepo {
		t.Fatalf("enterRepo outside a repo: inRepo %v, %v", a.inRepo, err)
	}
	if got := a.contextDir(); got != wd {
		t.Errorf("outside a repo, contextDir() = %q, want %q", got, wd)
	}
	if n := callsTo(t, gitLog, "rev-parse"); n != 1 {
		t.Errorf("outside a repo, rev-parse ran %d times, want 1", n)
	}
}

func TestAccountTokenAsksGitConfigOnlyWhenNeeded(t *testing.T) { // [ddgbp]
	_, clone := gittest.Repo(t)
	t.Chdir(clone)
	gitLog := logGit(t)
	tokenFile := filepath.Join(t.TempDir(), "acme.token")
	if err := os.WriteFile(tokenFile, []byte("tok_acme\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Not a GitHub host, so gh's own store is left out and the files are all there is.
	const host = "git.example.com"
	a := newApp(newPrinter())
	a.acct.name, a.acct.ghWho = "acme", "acme"
	a.cfg.values["account.acme.tokenfile"] = tokenFile
	for range 2 {
		if token, src, file := a.accountToken(host); token != "tok_acme" || src != tokenFromFile || file != tokenFile {
			t.Fatalf("accountToken = %q, %v, %q", token, src, file)
		}
	}
	if n := callsTo(t, gitLog, "gitsby.ghTokenFile"); n != 0 {
		t.Errorf("git config was asked %d times with the account's own file answering", n)
	}
	// With no file of its own, the account falls through to git config, once a run.
	a = newApp(newPrinter())
	a.acct.name, a.acct.ghWho = "acme", "acme"
	for range 2 {
		if token, _, _ := a.accountToken(host); token != "" {
			t.Fatalf("accountToken = %q with no token anywhere", token)
		}
	}
	if n := callsTo(t, gitLog, "gitsby.ghTokenFile"); n != 1 {
		t.Errorf("git config was asked %d times, want 1", n)
	}
}

func TestFetchReadsOriginHeadOnce(t *testing.T) { // [ddgbq]
	_, clone := gittest.Repo(t)
	gittest.Git(t, clone, "remote", "set-head", "origin", "main")
	t.Chdir(clone)
	gitLog := logGit(t)
	a := newApp(newPrinter())
	a.fetchRemote()
	if got := a.defaultBranch(); got != "main" {
		t.Errorf("defaultBranch() = %q, want main", got)
	}
	if n := callsTo(t, gitLog, "symbolic-ref"); n != 1 {
		t.Errorf("origin/HEAD was read %d times, want 1", n)
	}
}

// An account's sshKey sets GIT_SSH_COMMAND after the alias lookup that picks the account, so the SSH line's read carried '-i' and '-o IdentitiesOnly=yes' and asked ssh -G again (2026120415311038).
func TestSSHConfigAskedOnceWithAccountKey(t *testing.T) { // [dg83w]
	sshLog := logCalls(t, "ssh", `[ "$1" = -G ] && printf 'user git\nhostname github.com\nidentityfile /etc/hostname\n'`)
	t.Setenv("GIT_SSH_COMMAND", "")
	t.Chdir(t.TempDir())
	url := "git@gh-work:acme/proj.git"
	a := &app{}
	if got := parseRemote(url, a.sshArgv).host; got != "github.com" {
		t.Errorf("parseRemote(%q).host = %q, want the alias resolved", url, got)
	}
	t.Setenv("GIT_SSH_COMMAND", sshKeyCommand("/keys/work"))
	if got := readSSHConfig(sshConfigArgs(a.sshArgv(), sshDest(url))); got.user != "git" || got.host != "github.com" {
		t.Errorf("readSSHConfig = %+v, want git at github.com", got)
	}
	if n := callsTo(t, sshLog, "-G"); n != 1 {
		t.Errorf("ssh -G was asked %d times, want 1 shared by the alias lookup and the SSH line", n)
	}
	// Other words still reach the read, an option's argument is never taken for '-i', and '-o' keeps any other option.
	for _, tc := range []struct{ in, want []string }{
		{[]string{"ssh", "-F", "/c", "-i", "/k", "-o", "identitiesonly=no", "-oIdentitiesOnly=yes"}, []string{"ssh", "-F", "/c", "-G", "--", "h"}},
		{[]string{"ssh", "-l", "-i", "-o", "User=bob", "-v"}, []string{"ssh", "-l", "-i", "-o", "User=bob", "-v", "-G", "--", "h"}},
		{[]string{"ssh", "-i"}, []string{"ssh", "-i", "-G", "--", "h"}},
	} {
		if got := sshConfigArgs(tc.in, []string{"--", "h"}); !slices.Equal(got, tc.want) {
			t.Errorf("sshConfigArgs(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// Owner and name are text work, and the alias lookup and the SSH line ask ssh -G
// about the same target, so a non-GitHub ssh remote costs 1 read.
func TestSSHConfigAskedOnce(t *testing.T) { // [df053]
	sshLog := logCalls(t, "ssh", `[ "$1" = -G ] && printf 'user git\nhostname gitea.example.test\n'`)
	url := "git@gitea-work:acme/proj.git"
	if got := remoteTarget(url); got != "acme/proj" {
		t.Errorf("remoteTarget(%q) = %q, want acme/proj", url, got)
	}
	if n := callsTo(t, sshLog, "-G"); n != 0 {
		t.Errorf("remoteTarget asked ssh -G %d times", n)
	}
	if got := parseRemote(url, nil).host; got != "gitea.example.test" {
		t.Errorf("parseRemote(%q).host = %q, want the alias resolved", url, got)
	}
	if got := readSSHConfig(sshConfigArgs(nil, sshDest(url))); got.user != "git" || got.host != "gitea.example.test" {
		t.Errorf("readSSHConfig = %+v, want git at gitea.example.test", got)
	}
	parseRemote(url, nil)
	if n := callsTo(t, sshLog, "-G"); n != 1 {
		t.Errorf("ssh -G was asked %d times, want 1", n)
	}
}
