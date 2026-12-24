// Remote URL parsing. Every shape here is one git accepts, and getting any of
// them wrong means naming the wrong account - or naming one where there is none
// to name, which is worse.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yottacore/gitsby/internal/kit/gittest"
)

func TestRemoteOwner(t *testing.T) { // [dbfrn]
	tests := []struct{ url, want string }{
		{"https://github.com/octocat/hello.git", "octocat"},
		{"https://github.com/octocat/hello", "octocat"},
		{"https://user:token@github.com/octocat/hello.git", "octocat"},
		{"git@github.com:octocat/hello.git", "octocat"},
		{"ssh://git@github.com/octocat/hello.git", "octocat"},
		{"ssh://git@github.com:22/octocat/hello.git", "octocat"},
		{"https://gitlab.com/octocat/hello.git", ""},
		{"/srv/local/repo.git", ""},
		{`C:\srv\repo`, ""},
		{"C:/srv/repo", ""},
		{"", ""},
		{"github.com", ""},
	}
	for _, tc := range tests {
		if got := remoteOwner(tc.url, nil); got != tc.want {
			t.Errorf("remoteOwner(%q) = %q, want %q", tc.url, got, tc.want)
		}
	}
}

// remoteTarget answers for ANY host - it feeds 'repo url', which rewrites text and
// never asks the host anything, so refusing everywhere but github.com was the
// parser's limit showing through as a rule. remoteOwner above is the one that
// stays GitHub-only, because what it feeds is a GitHub login.
func TestRemoteTarget(t *testing.T) { // [dbfrp]
	tests := []struct{ url, want string }{
		{"https://github.com/octocat/hello.git", "octocat/hello"},
		{"git@github.com:octocat/hello.git", "octocat/hello"},
		{"git@github.com:octocat/hello", "octocat/hello"},
		{"https://gitlab.com/octocat/hello.git", "octocat/hello"},
		{"https://git.example.com/octocat/hello.git", "octocat/hello"},
		{"git@git.example.com:octocat/hello.git", "octocat/hello"},
		// A Gitea instance served under a subpath: the segment above the repo is the
		// owner, and the routing above that is not.
		{"https://git.example.com/gitea/octocat/hello.git", "octocat/hello"},
		{"https://github.com/octocat", ""}, // a host and an owner is not a repo
		{"/srv/local/repo.git", ""},
		{"", ""},
	}
	for _, tc := range tests {
		if got := remoteTarget(tc.url); got != tc.want {
			t.Errorf("remoteTarget(%q) = %q, want %q", tc.url, got, tc.want)
		}
	}
}

func TestSSHTarget(t *testing.T) { // [dbfrq]
	tests := []struct{ url, want string }{
		{"git@github.com:octocat/hello.git", "github.com"},
		{"github_work:octocat/hello.git", "github_work"},
		{"ssh://git@github.com:22/octocat/hello.git", "github.com"},
		{"ssh://git@[::1]:2222/o/r.git", "::1"}, // [dfkyf] a bracketed IPv6 host
		{"ssh://[2001:db8::7]/o/r.git", "2001:db8::7"},
		{"https://github.com/octocat/hello.git", ""}, // no ssh identity involved
		{"/srv/local/repo", ""},
		{"C:/srv/repo", ""}, // a drive path is not 'host:path'
		{"", ""},
	}
	for _, tc := range tests {
		if got := sshTarget(tc.url); got != tc.want {
			t.Errorf("sshTarget(%q) = %q, want %q", tc.url, got, tc.want)
		}
	}
}

// sshTarget gives the alias to display; sshConnectTarget gives what to actually
// connect as, so an explicit user in the URL is honored.
func TestSSHConnectTarget(t *testing.T) { // [dbfrr]
	tests := []struct{ url, want string }{
		{"git@github.com:octocat/hello.git", "git@github.com"},
		{"github_work:octocat/hello.git", "github_work"},
		{"ssh://git@github.com/octocat/hello.git", "git@github.com"},
		{"ssh://host/team@x/r.git", "host"},
		{"ssh://git@host:2222/team@x/r.git", "git@host"},
		{"https://github.com/octocat/hello.git", ""},
	}
	for _, tc := range tests {
		if got := sshConnectTarget(tc.url); got != tc.want {
			t.Errorf("sshConnectTarget(%q) = %q, want %q", tc.url, got, tc.want)
		}
	}
}

// The port an ssh:// remote names goes to ssh as '-p', as git gives it, and only
// a port git could connect with.
func TestSSHDestCarriesThePort(t *testing.T) { // [dfkxt]
	tests := []struct {
		url  string
		want []string
	}{
		{"ssh://git@host:2222/o/r.git", []string{"-p", "2222", "--", "git@host"}},
		{"ssh://host:2222/team@x:1/r.git", []string{"-p", "2222", "--", "host"}},
		{"ssh://git@[::1]:2222/o/r.git", []string{"-p", "2222", "--", "git@::1"}}, // [dfkyf]
		{"ssh://[::1]/o/r.git", []string{"--", "::1"}},
		{"ssh://git@[::1]:/o/r.git", []string{"--", "git@::1"}},
		{"ssh://git@host/o/r.git", []string{"--", "git@host"}},
		{"ssh://git@host:/o/r.git", []string{"--", "git@host"}},
		{"ssh://git@host:22x/o/r.git", []string{"--", "git@host"}},
		{"git@host:2222/r.git", []string{"--", "git@host"}},
		{"https://host:8443/o/r.git", nil},
	}
	for _, tc := range tests {
		if got := sshDest(tc.url); !slices.Equal(got, tc.want) {
			t.Errorf("sshDest(%q) = %q, want %q", tc.url, got, tc.want)
		}
	}
}

// The login probe and the SSH line's ssh -G read asked port 22 about an ssh://
// origin on another port. Both go to the URL's port now, and the alias lookup
// still shares the one -G read.
func TestSSHCallsGoToTheURLsPort(t *testing.T) { // [dfkxv]
	sshLog := logCalls(t, "ssh", `case "$*" in
	-G*) printf 'user git\nhostname gitea.example.test\n' ;;
	*"-p 2222 -- git@gitea-work") echo "Hi bob!" >&2 ;;
esac
exit 1`)
	t.Setenv("GIT_SSH_COMMAND", "ssh")
	url := "ssh://git@gitea-work:2222/acme/proj.git"
	if got := parseRemote(url, nil).host; got != "gitea.example.test" {
		t.Errorf("parseRemote(%q).host = %q, want the alias resolved", url, got)
	}
	if got := readSSHConfig(sshConfigArgs(nil, sshDest(url))); got.host != "gitea.example.test" {
		t.Errorf("readSSHConfig = %+v, want gitea.example.test", got)
	}
	if n := callsTo(t, sshLog, "-G -p 2222 -- git@gitea-work"); n != 1 {
		t.Errorf("ssh -G was asked %d times with the URL's port, want 1", n)
	}
	if n := callsTo(t, sshLog, "-G"); n != 1 {
		t.Errorf("ssh -G was asked %d times, want 1", n)
	}
	if got := newApp(newPrinter()).sshLogin(url); got != "bob" {
		t.Errorf("sshLogin(%q) = %q, want bob, from the URL's port", url, got)
	}
}

// What a remote reach says is read back from a temp file where Windows' own ssh
// would hang on a pipe. The file path gives the same answers as the pipe, and
// leaves no file behind.
func TestErrSinkFileReadsLikeThePipe(t *testing.T) { // [dfkxw]
	// The login it answers says which its stderr was. FreeBSD without fdescfs stats /dev/stderr as a device whatever fd 2 is, so BSD stat reads fd 2 itself there.
	fakeTool(t, "ssh", `echo "Warning: Permanently added 'host' to the list of known hosts." >&2
if [ -f /dev/stderr ] || [ "$(stat -f %HT <&2 2> /dev/null)" = "Regular File" ]; then echo "Hi file!" >&2; else echo "Hi pipe!" >&2; fi
exit 1`)
	t.Setenv("GIT_SSH_COMMAND", "ssh")
	_, clone := gittest.Repo(t)
	t.Chdir(clone)
	missing := filepath.Join(t.TempDir(), "no-such-repo")
	saved := errToFile
	t.Cleanup(func() { errToFile = saved })
	for _, toFile := range []bool{false, true} {
		errToFile = toFile
		tmp := t.TempDir()
		t.Setenv("TMPDIR", tmp)
		want := map[bool]string{false: "pipe", true: "file"}[toFile]
		a := newApp(newPrinter())
		if got := a.sshLogin("git@host:o/r.git"); got != want {
			t.Errorf("sshLogin() with errToFile=%v = %q, want %s", toFile, got, want)
		}
		// Missing only from git's own words, so this reads them.
		if state, reason := a.probeRemote(missing); state != repoMissing {
			t.Errorf("probeRemote() with errToFile=%v = %v, %q, want missing", toFile, state, reason)
		}
		if left, _ := os.ReadDir(tmp); len(left) != 0 {
			t.Errorf("with errToFile=%v the temp folder kept %d files", toFile, len(left))
		}
	}
}

// Windows' own OpenSSH never exits once it has written to a stderr that is a pipe
// (Win32-OpenSSH#1427). Named as the ssh command, against a server that closes at
// once and one quiet after its banner, every reach still ends on ssh's own limits,
// the probes included.
func TestRemoteReachesEndWithWindowsOwnSSH(t *testing.T) { // [dfkxx]
	if runtime.GOOS != "windows" {
		t.Skip("Windows' own OpenSSH")
	}
	winSSH := filepath.ToSlash(filepath.Join(os.Getenv("SystemRoot"), "System32", "OpenSSH", "ssh.exe"))
	if !isReadableFile(winSSH) || !inPath("ssh") {
		t.Skip("no Windows OpenSSH at " + winSSH)
	}
	for _, name := range []string{"GIT_SSH", "GIT_SSH_COMMAND", "GIT_SSH_VARIANT"} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	_, clone := gittest.Repo(t)
	gittest.Git(t, clone, "config", "core.sshCommand", winSSH)
	saved := stallSeconds
	stallSeconds = 3
	t.Cleanup(func() { stallSeconds = saved })
	t.Chdir(clone)
	p, _, _ := testPrinter()
	for _, server := range []struct {
		name  string
		greet bool
	}{{"closes at once", false}, {"is quiet after its banner", true}} {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Skip("no loopback listener:", err)
		}
		var mu sync.Mutex
		var held []net.Conn
		go func() {
			for {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				if !server.greet {
					_ = conn.Close()
					continue
				}
				_, _ = conn.Write([]byte("SSH-2.0-OpenSSH_9.9\r\n")) // a failed write only ends that ssh sooner
				mu.Lock()
				held = append(held, conn)
				mu.Unlock()
			}
		}()
		release := func() {
			_ = listener.Close()
			mu.Lock()
			for _, conn := range held {
				_ = conn.Close()
			}
			mu.Unlock()
		}
		port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
		// An ssh that hung is ended by its port, or it holds the test's folders.
		endHung := func() {
			ps := "Get-CimInstance Win32_Process -Filter \"Name='ssh.exe'\" | Where-Object { $_.CommandLine -like '*-p " + port + " *' } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force }"
			_ = exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", ps).Run()
		}
		url := "ssh://git@127.0.0.1:" + port + "/x.git"
		gittest.Git(t, clone, "remote", "set-url", "origin", url)
		for _, reach := range []struct {
			name string
			run  func()
		}{
			{"fetch", func() { newApp(p).fetchRemote() }},
			{"probe", func() {
				if got, _ := newApp(p).probeRemote(url); got != repoUnknown {
					t.Errorf("probeRemote() = %v when the server %s, want unknown", got, server.name)
				}
			}},
			{"login probe", func() {
				if got := newApp(p).sshLogin(url); got != "?" {
					t.Errorf("sshLogin() = %q when the server %s, want ?", got, server.name)
				}
			}},
			{"login probe asked ahead", func() {
				b := newApp(p)
				defer b.endProbes()
				b.askSSHLoginAhead(url)
				if got := b.sshLogin(url); got != "?" {
					t.Errorf("sshLogin() asked ahead = %q when the server %s, want ?", got, server.name)
				}
			}},
		} {
			done := make(chan struct{})
			go func() {
				reach.run()
				close(done)
			}()
			// Under the login probe's own limit, so that limit can't be what ended it.
			limit := sshProbeWait() - 2*time.Second
			select {
			case <-done:
			case <-time.After(limit):
				t.Errorf("the %s was still waiting on Windows' own ssh after %v, when the server %s", reach.name, limit, server.name)
				endHung()
				<-done
			}
		}
		release()
	}
}

// The login answered for one remote was handed back for the next one asked about.
// An https remote has no ssh target, so nothing here runs ssh.
func TestSSHLoginIsPerRemote(t *testing.T) { // [dd5gd]
	t.Setenv("GIT_SSH_COMMAND", "ssh") // keeps the core.sshCommand lookup off this repo
	a := newApp(newPrinter())
	a.remote.sshLogins = map[string]string{"git@github.com:a/b.git": "alice"}
	if got := a.sshLogin("git@github.com:a/b.git"); got != "alice" {
		t.Errorf("sshLogin(seeded) = %q, want alice", got)
	}
	if got := a.sshLogin("https://github.com/c/d.git"); got != "?" {
		t.Errorf("sshLogin(https) = %q, want ?", got)
	}
	if got := a.sshLogin("git@github.com:a/b.git"); got != "alice" {
		t.Errorf("sshLogin(seeded) after another remote = %q, want alice", got)
	}
}

// A host answers with its own spelling of a login, and logins there aren't case-sensitive, so 'Acme-Dev' in the config and 'acme-dev' from the key are one account.
func TestIdentityGateFoldsLoginCase(t *testing.T) { // [dh15c]
	url := "git@github.com:acme/proj.git"
	for keyWho, refused := range map[string]bool{"acme-dev": false, "Acme-Dev": false, "other-dev": true} {
		a := newApp(newPrinter())
		a.cmd.name, a.cmd.mutating, a.opt.quiet = "sync", true, true
		a.acct.name, a.acct.ghWho, a.acct.explicit = "work", "Acme-Dev", true
		a.cfg.values = map[string]string{}
		a.git.originURL.set(url)
		a.git.originRef.set(remoteRef{host: "github.com", owner: "acme", name: "proj"})
		a.remote.sshLogins = map[string]string{url: keyWho}
		found, err := a.identityGate()
		if (err != nil) != refused || (found.text != "") != refused {
			t.Errorf("a key for %s: %q, %v, want refused %v", keyWho, found.text, err, refused)
		}
	}
	if got := identityMismatchText("gh", "Acme-Dev", "acme-dev"); got != "" {
		t.Errorf("identityMismatchText for one login in 2 cases = %q, want none", got)
	}
}

// Only a mismatch both sides KNOW about counts: '?' means we couldn't tell, which
// is not the same as being wrong.
func TestIdentityMismatchText(t *testing.T) { // [dbfrs]
	if identityMismatchText("gh", "a", "b") == "" {
		t.Error("a real mismatch went unreported")
	}
	for _, tc := range [][2]string{{"a", "a"}, {"?", "b"}, {"a", "?"}, {"", "b"}, {"a", ""}} {
		if got := identityMismatchText("gh", tc[0], tc[1]); got != "" {
			t.Errorf("identityMismatchText(%q, %q) = %q, want none", tc[0], tc[1], got)
		}
	}
	// The tool that acts is named, not assumed. A message about gh, printed for a run
	// that went through tea, sends you to check an account that was never involved.
	if got := identityMismatchText("tea", "a", "b"); !strings.HasPrefix(got, "tea acts as") {
		t.Errorf("identityMismatchText for tea = %q, want it to name tea", got)
	}
	// An unnamed tool still has to produce a sentence rather than start with a space.
	if got := identityMismatchText("", "a", "b"); got == "" || strings.HasPrefix(got, " ") {
		t.Errorf("identityMismatchText with no tool name = %q", got)
	}
}

// A credentialed origin would otherwise echo its token on every run.
func TestMaskURL(t *testing.T) { // [dbfrt]
	tests := []struct{ in, want string }{
		{"https://user:token@github.com/o/n.git", "https://***@github.com/o/n.git"},
		{"https://github.com/o/n.git", "https://github.com/o/n.git"},
		{"git@github.com:o/n.git", "git@github.com:o/n.git"},
		{"", ""},
		// A value read back from .git/config can hold a newline.
		{"https://user:token@github.com/o/n.git\nx", "https://***@github.com/o/n.git\nx"},
		{"https://user:to\nken@github.com/o/n.git", "https://***@github.com/o/n.git"},
		// A password can hold an '@'. One after the path is the path's.
		{"https://user:p@ss@github.com/o/n.git", "https://***@github.com/o/n.git"},
		{"https://github.com/o/n@x", "https://github.com/o/n@x"},
	}
	for _, tc := range tests {
		if got := maskURL(tc.in); got != tc.want {
			t.Errorf("maskURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestShellWord(t *testing.T) { // [ddj3f]
	tests := []struct {
		in     string
		always bool
		want   string
	}{
		{"origin/main", false, "origin/main"},
		{"wip", true, `"wip"`},
		{"two words; here", false, `"two words; here"`},
		{"it's $HOME", false, `'it'\''s $HOME'`},
		{"", false, `""`},
		{"=x", false, `"=x"`},
		{"a=b", false, "a=b"},
	}
	for _, tc := range tests {
		if got := shellWord(tc.in, tc.always); got != tc.want {
			t.Errorf("shellWord(%q, %v) = %q, want %q", tc.in, tc.always, got, tc.want)
		}
	}
	// What gets pasted is what ran: a shell reads each one back unchanged.
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	for _, in := range []string{"a b", "x;y&z|w", `say "hi"`, "it's", "$HOME `id` \\n", "*?[a]", "~/x", "a\tb", "-n", "!x"} {
		out, err := exec.Command(sh, "-c", "printf '%s' "+shellWord(in, false)).Output()
		if err != nil || string(out) != in {
			t.Errorf("sh read %q back as %q (%v)", in, out, err)
		}
	}
}

func TestGithubURL(t *testing.T) { // [dbfrv]
	if got := githubURL("o/n", "ssh"); got != "git@github.com:o/n.git" {
		t.Errorf("ssh = %q", got)
	}
	if got := githubURL("o/n", "https"); got != "https://github.com/o/n.git" {
		t.Errorf("https = %q", got)
	}
	if got := githubURL("", "https"); got != "" {
		t.Errorf("empty target = %q", got)
	}
}

func TestIsLocalPathAndSameRemote(t *testing.T) { // [dbfrw]
	tests := []struct {
		url   string
		local bool
	}{
		{"/srv/repo", true},
		{"C:/srv/repo", true},
		{`C:\srv\repo`, true},
		{"relative/dir", true},
		{"https://github.com/o/n.git", false},
		{"git@github.com:o/n.git", false},
		{"", false},
	}
	for _, tc := range tests {
		if got := isLocalPath(tc.url); got != tc.local {
			t.Errorf("isLocalPath(%q) = %v, want %v", tc.url, got, tc.local)
		}
	}
	if !sameRemote("/srv/repo/", "/srv/repo") {
		t.Error("the same local directory read as two")
	}
	if sameRemote("", "/srv/repo") {
		t.Error("an empty remote matched something")
	}
	if sameRemote("https://github.com/a/b.git", "git@github.com:a/b.git") {
		t.Error("two spellings of one repo are still two different remotes to git")
	}
}

// git reads a '/' ahead of the first ':' as a path on this machine, and gitsby took what came before the ':' for an ssh host.
func TestPathWithAColonIsLocal(t *testing.T) { // [dh1br]
	for _, url := range []string{"/srv/a:b/acme/proj.git", "./a:b/r.git", "../x/a:b", "/srv/git@h:o/r.git", "C:/srv/acme/proj.git", "C://srv/acme/proj.git"} {
		if host, _, viaSSH := splitRemoteURL(url); host != "" || viaSSH {
			t.Errorf("splitRemoteURL(%q) = host %q, viaSSH %v, want neither", url, host, viaSSH)
		}
		if sshTarget(url) != "" || sshDest(url) != nil || !isLocalPath(url) || urlTransport(url) != "" || remoteTarget(url) != "" {
			t.Errorf("%q read as ssh", url)
		}
	}
	for _, url := range []string{"a:b/r.git", "hh:/srv/r.git", "git@h:o/r.git", "[git@host:2222]:o/r.git", "[::1]:o/r.git"} {
		if sshTarget(url) == "" || isLocalPath(url) {
			t.Errorf("%q read as local", url)
		}
	}
}

func TestCloneDestDir(t *testing.T) { // [dbfrx]
	tests := []struct{ url, dir, want string }{
		{"https://github.com/o/hello.git", "", "hello"},
		{"https://github.com/o/hello", "", "hello"},
		{"https://github.com/o/hello/", "", "hello"},
		{"git@github.com:o/hello.git", "", "hello"},
		{"https://github.com/o/hello.git", "elsewhere", "elsewhere"},
	}
	for _, tc := range tests {
		if got := cloneDestDir(tc.url, tc.dir); got != tc.want {
			t.Errorf("cloneDestDir(%q, %q) = %q, want %q", tc.url, tc.dir, got, tc.want)
		}
	}
}

// What remoteEnv adds to an ssh command it may extend. Spelled out, not read from
// sshStallOptions, so a change to the limits shows here.
const sshStallWords = " -o ConnectTimeout=3 -o ServerAliveInterval=10 -o ServerAliveCountMax=3"

// The connect timeout used to be skipped whenever GIT_SSH_COMMAND was set at all -
// including when the account selector had just set it from a config sshKey. So the
// multi-account setups the timeout was written for were the ones that lost it, and
// an unreachable host hung every command for the full TCP wait.
func TestRemoteEnvKeepsTheConnectTimeoutOnOurOwnSSHCommand(t *testing.T) { // [dbfvz]
	t.Setenv("GIT_SSH_COMMAND", "ssh -i /keys/work -o IdentitiesOnly=yes")

	ours := &app{}
	want := "GIT_SSH_COMMAND=ssh -i /keys/work -o IdentitiesOnly=yes" + sshStallWords
	if !hasEnv(ours.remoteEnv(), want) {
		t.Errorf("remoteEnv() dropped the connect timeout from our own ssh command")
	}

	theirs := &app{userSSHCommand: true}
	for _, entry := range theirs.remoteEnv() {
		if strings.HasPrefix(entry, "GIT_SSH_COMMAND=") && strings.Contains(entry, "ConnectTimeout") {
			t.Errorf("remoteEnv() rewrote a caller's own GIT_SSH_COMMAND: %q", entry)
		}
	}
}

// An http remote that takes the connection and never answers held the fetch, and
// every command behind it, until stopped: remoteEnv gave ssh a connect timeout and
// http nothing. Each way the run reaches origin unseen has to give up on its own.
func TestRemoteReachesGiveUpOnAStalledHTTPRemote(t *testing.T) { // [dfhez]
	_, clone := gittest.Repo(t)
	for _, name := range []string{"GIT_HTTP_LOW_SPEED_LIMIT", "GIT_HTTP_LOW_SPEED_TIME", "http_proxy", "HTTP_PROXY", "all_proxy", "ALL_PROXY"} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback listener:", err)
	}
	var mu sync.Mutex
	var held []net.Conn
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			held = append(held, conn)
			mu.Unlock()
		}
	}()
	// Closing lets a git that never gave up see the end, so a failure ends too.
	release := func() {
		_ = listener.Close()
		mu.Lock()
		for _, conn := range held {
			_ = conn.Close()
		}
		mu.Unlock()
	}
	t.Cleanup(release)

	url := "http://" + listener.Addr().String() + "/stalled.git"
	gittest.Git(t, clone, "remote", "set-url", "origin", url)
	saved := stallSeconds
	stallSeconds = 2
	t.Cleanup(func() { stallSeconds = saved })
	t.Chdir(clone)
	p, _, _ := testPrinter()
	a := newApp(p)

	for _, reach := range []struct {
		name string
		run  func()
	}{
		{"fetch", func() {
			a.fetchRemote()
			if !a.isOffline() {
				t.Error("the fetch of a stalled remote didn't read as offline")
			}
		}},
		{"ls-remote --heads", func() {
			if _, asked := a.askOriginHeads(); asked {
				t.Error("askOriginHeads() answered from a stalled remote")
			}
		}},
		{"probe", func() {
			if got, _ := a.probeRemote(url); got != repoUnknown {
				t.Errorf("probeRemote() = %v on a stalled remote, want unknown", got)
			}
		}},
	} {
		done := make(chan struct{})
		go func() {
			reach.run()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Errorf("the %s was still waiting on a stalled remote after 30 s", reach.name)
			release()
			// A client that ignores the close too would hold the whole binary here.
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatalf("the %s was still waiting 10 s after the remote closed", reach.name)
			}
			return
		}
	}
}

// The low-speed limit rides every way out of remoteEnv, the ssh early returns
// included, and a limit the caller set is left exactly as it was.
func TestRemoteEnvHTTPStallLimit(t *testing.T) { // [dfhf0]
	for _, name := range []string{"GIT_HTTP_LOW_SPEED_LIMIT", "GIT_HTTP_LOW_SPEED_TIME"} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GIT_SSH_COMMAND", "ssh -i /keys/work")
	limit, wait := "GIT_HTTP_LOW_SPEED_LIMIT=1", "GIT_HTTP_LOW_SPEED_TIME=30"
	for _, a := range []*app{{}, {userSSHCommand: true}} {
		if env := a.remoteEnv(); !hasEnv(env, limit) || !hasEnv(env, wait) {
			t.Errorf("remoteEnv() with userSSHCommand=%v has no http low-speed limit", a.userSSHCommand)
		}
	}
	for _, name := range []string{"GIT_HTTP_LOW_SPEED_LIMIT", "GIT_HTTP_LOW_SPEED_TIME"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, "600")
			for _, entry := range (&app{}).remoteEnv() {
				if entry == limit || entry == wait {
					t.Errorf("remoteEnv() added %q over the caller's own %s", entry, name)
				}
			}
		})
	}
}

// An ssh server that sends its banner and then nothing held the fetch until killed:
// ConnectTimeout ends at the banner. Each way the run reaches an ssh origin unseen
// has to give up on its own, the login probe included.
func TestRemoteReachesGiveUpOnAStalledSSHRemote(t *testing.T) { // [dfk1m]
	if !inPath("ssh") {
		t.Skip("no ssh on PATH")
	}
	_, clone := gittest.Repo(t)
	for _, name := range []string{"GIT_SSH", "GIT_SSH_COMMAND", "GIT_SSH_VARIANT"} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback listener:", err)
	}
	var mu sync.Mutex
	var held []net.Conn
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_, _ = conn.Write([]byte("SSH-2.0-OpenSSH_9.9\r\n")) // a failed write only ends that ssh sooner
			mu.Lock()
			held = append(held, conn)
			mu.Unlock()
		}
	}()
	// Closing lets an ssh that never gave up see the end, so a failure ends too.
	// Windows' own ssh ignores that as well, so the wait after it is bounded.
	release := func() {
		_ = listener.Close()
		mu.Lock()
		for _, conn := range held {
			_ = conn.Close()
		}
		mu.Unlock()
	}
	t.Cleanup(release)

	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	url := "ssh://git@127.0.0.1:" + port + "/stalled.git"
	gittest.Git(t, clone, "remote", "set-url", "origin", url)
	saved := stallSeconds
	stallSeconds = 3
	t.Cleanup(func() { stallSeconds = saved })
	t.Chdir(clone)
	p, _, _ := testPrinter()
	a := newApp(p)

	for _, reach := range []struct {
		name string
		run  func()
	}{
		{"fetch", func() {
			a.fetchRemote()
			if !a.isOffline() {
				t.Error("the fetch of a stalled remote didn't read as offline")
			}
		}},
		{"ls-remote --heads", func() {
			if _, asked := a.askOriginHeads(); asked {
				t.Error("askOriginHeads() answered from a stalled remote")
			}
		}},
		{"probe", func() {
			if got, _ := a.probeRemote(url); got != repoUnknown {
				t.Errorf("probeRemote() = %v on a stalled remote, want unknown", got)
			}
		}},
		// An scp-like URL carries no port, so the port rides in the ssh command, as
		// 'ssh -p' would give it. Last, since that command stays set.
		{"login probe", func() {
			_ = os.Setenv("GIT_SSH_COMMAND", "ssh -p "+port) // t.Cleanup above puts the old value back
			if got := newApp(p).sshLogin("git@127.0.0.1:stalled.git"); got != "?" {
				t.Errorf("sshLogin() = %q on a stalled remote, want ?", got)
			}
		}},
		{"login probe asked ahead", func() {
			b := newApp(p)
			defer b.endProbes()
			b.askSSHLoginAhead("git@127.0.0.1:stalled.git")
			if got := b.sshLogin("git@127.0.0.1:stalled.git"); got != "?" {
				t.Errorf("sshLogin() asked ahead = %q on a stalled remote, want ?", got)
			}
		}},
	} {
		done := make(chan struct{})
		go func() {
			reach.run()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Errorf("the %s was still waiting on a stalled remote after 30 s", reach.name)
			release()
			// A client that ignores the close too would hold the whole binary here.
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatalf("the %s was still waiting 10 s after the remote closed", reach.name)
			}
			return
		}
	}
}

// Windows' own ssh gave up on a stalled server and never exited, so the login probe
// waited on it past every limit ssh was given. The probe ends an ssh like that
// itself, the look-ahead included, and a child the ssh left holding its output too.
func TestSSHLoginProbeEndsAnSSHThatIgnoresItsLimits(t *testing.T) { // [dfk3h]
	fakeTool(t, "ssh", "sleep 600") // a child, not exec, so the kill leaves the output held
	for _, name := range []string{"GIT_SSH", "GIT_SSH_COMMAND", "GIT_SSH_VARIANT"} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	saved := stallSeconds
	stallSeconds = 1
	t.Cleanup(func() { stallSeconds = saved })
	const url = "git@127.0.0.1:stalled.git"
	p, _, _ := testPrinter()
	b := newApp(p)
	defer b.endProbes()
	limit := sshProbeWait() + 10*time.Second
	done := make(chan [2]string, 1)
	start := time.Now()
	go func() {
		b.askSSHLoginAhead(url)
		direct := newApp(p).sshLogin(url)
		done <- [2]string{direct, b.sshLogin(url)}
	}()
	select {
	case got := <-done:
		if got != [2]string{"?", "?"} {
			t.Errorf("sshLogin() and sshLogin() asked ahead = %q against an ssh that never ends, want ?", got)
		}
		if took := time.Since(start); took > limit {
			t.Errorf("the login probes took %v, past %v", took, limit)
		}
	case <-time.After(limit):
		t.Fatalf("the login probe was still waiting on an ssh that never ends after %v", limit)
	}
}

// The limits reach ssh as ssh reads them, and a command's own value for one of
// them wins, since ssh keeps the first. Read back through ssh -G, so this follows
// ssh's own rule rather than a copy of it.
func TestSSHStallOptionsAsSSHReadsThem(t *testing.T) { // [dfk1n]
	if !inPath("ssh") {
		t.Skip("no ssh on PATH")
	}
	for _, name := range []string{"GIT_SSH", "GIT_SSH_COMMAND", "GIT_SSH_VARIANT"} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		core string
		want []string
	}{
		{"", []string{"connecttimeout 3", "serveraliveinterval 10", "serveralivecountmax 3"}},
		{"ssh -o ServerAliveInterval=60 -o ConnectTimeout=9", []string{"connecttimeout 9", "serveraliveinterval 60", "serveralivecountmax 3"}},
	} {
		a := &app{}
		a.git.coreSSHCommand.set(tc.core)
		var words []string
		for _, entry := range a.remoteEnv() {
			if cmd, ok := strings.CutPrefix(entry, "GIT_SSH_COMMAND="); ok {
				words = strings.Fields(cmd)
			}
		}
		if len(words) < 2 {
			t.Fatalf("remoteEnv() with core.sshCommand %q set no ssh command", tc.core)
		}
		out, err := toolCmd("ssh", slices.Concat(words[1:], []string{"-F", "/dev/null", "-G", "--", "stall.example.test"})...).Output()
		if err != nil {
			t.Fatalf("ssh -G on %q: %v", words, err)
		}
		lines := splitLines(string(out))
		for _, want := range tc.want {
			if !slices.Contains(lines, want) {
				t.Errorf("ssh reads remoteEnv's command for core.sshCommand %q without %q", tc.core, want)
			}
		}
	}
}

// A blank ssh command split into nothing, and the probe read its first word, which
// crashed every push compared against an account.
func TestGitSSHCommandBlank(t *testing.T) { // [dcnp4]
	for _, blank := range []string{" ", "\t", " \n "} {
		t.Setenv("GIT_SSH_COMMAND", blank)
		a := &app{}
		if got := a.gitSSHCommand(); got != "ssh" {
			t.Errorf("gitSSHCommand() with %q = %q, want ssh", blank, got)
		}
		if !hasEnv(a.remoteEnv(), "GIT_SSH_COMMAND=ssh"+sshStallWords) {
			t.Errorf("remoteEnv() with %q kept the blank command", blank)
		}
	}
}

// The probe reads a quoted command as plain ssh, and remoteEnv exported that, which
// outranks core.sshCommand. The fetch ran with no key and read as offline.
func TestRemoteEnvLeavesAQuotedSSHCommandToGit(t *testing.T) { // [dcnpy]
	t.Setenv("GIT_SSH_COMMAND", "")
	if err := os.Unsetenv("GIT_SSH_COMMAND"); err != nil {
		t.Fatal(err)
	}
	a := &app{}
	a.git.coreSSHCommand.set(`ssh -i "/k y/key"`)
	for _, entry := range a.remoteEnv() {
		if strings.HasPrefix(entry, "GIT_SSH_COMMAND=") {
			t.Errorf("remoteEnv() replaced a quoted core.sshCommand: %q", entry)
		}
	}
}

// The timeout goes onto the repo's own ssh command, not in place of it. The
// PowerShell build replaced it, so a repo that needed its own key fetched with the
// default one and read as unreachable.
func TestRemoteEnvAddsTheConnectTimeoutToTheRepoSSHCommand(t *testing.T) { // [deyth]
	t.Setenv("GIT_SSH_COMMAND", "")
	if err := os.Unsetenv("GIT_SSH_COMMAND"); err != nil {
		t.Fatal(err)
	}
	a := &app{}
	a.git.coreSSHCommand.set("ssh -i /keys/repo -o IdentitiesOnly=yes")
	if !hasEnv(a.remoteEnv(), "GIT_SSH_COMMAND=ssh -i /keys/repo -o IdentitiesOnly=yes"+sshStallWords) {
		t.Errorf("remoteEnv() dropped the repo's own ssh command from the fetch")
	}
}

// Split on blanks and run without a shell, '$HOME/key' reached ssh as typed, and
// ssh offered its default keys. Anything only a shell can read gets plain ssh, the
// way a quoted command already did, and the fetch leaves it to git.
func TestSSHCommandOnlyAShellCanRead(t *testing.T) { // [dfg25]
	t.Setenv("GIT_SSH", "")
	for _, cmd := range []string{
		"ssh -i $HOME/.ssh/work_key",
		"ssh -i ${HOME}/k",
		"ssh -i `echo k`",
		"ssh -i ~bob/k",
		`ssh -i "/k y/key"`,
		"ssh -i '/k y/key'",
		`ssh -i /k\ y/key`,
		"ssh -i k; true",
		"ssh -i k && true",
		"ssh -i k | true",
		"ssh -i k > /dev/null",
		"ssh -i k\ntrue",
		"ssh -i k # work",
	} {
		t.Setenv("GIT_SSH_COMMAND", "")
		if err := os.Unsetenv("GIT_SSH_COMMAND"); err != nil {
			t.Fatal(err)
		}
		a := &app{}
		a.git.coreSSHCommand.set(cmd)
		if got := a.gitSSHCommand(); got != "ssh" {
			t.Errorf("gitSSHCommand() with %q = %q, want ssh", cmd, got)
		}
		if got := a.sshArgv(); len(got) != 1 || got[0] != "ssh" {
			t.Errorf("sshArgv() with %q = %q, want [ssh]", cmd, got)
		}
		for _, entry := range a.remoteEnv() {
			if strings.HasPrefix(entry, "GIT_SSH_COMMAND=") {
				t.Errorf("remoteEnv() replaced %q, which only a shell can read: %q", cmd, entry)
			}
		}
	}
	// gitsby's own sshkey command is spelled with a leading '~/', which the shell expands, so it splits. It goes to ssh expanded, as the shell hands it on (2026120415311005).
	t.Setenv("HOME", "/home/test")
	a := &app{}
	a.git.coreSSHCommand.set("ssh -i ~/.ssh/work -o IdentitiesOnly=yes")
	if got := a.sshArgv(); len(got) != 5 || got[2] != "/home/test/.ssh/work" {
		t.Errorf("sshArgv() with a '~/' key = %q, want it split, with the home expanded", got)
	}
}

// GIT_SSH_COMMAND outranks GIT_SSH, so exporting one for the timeout ran PATH's ssh
// in place of the user's program. The fetch read as offline while the push worked.
func TestRemoteEnvLeavesGITSSHToGit(t *testing.T) { // [dfg26]
	t.Setenv("GIT_SSH_COMMAND", "")
	if err := os.Unsetenv("GIT_SSH_COMMAND"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_SSH", "/opt/putty/plink")
	a := &app{}
	a.git.coreSSHCommand.set("")
	for _, entry := range a.remoteEnv() {
		if strings.HasPrefix(entry, "GIT_SSH_COMMAND=") {
			t.Errorf("remoteEnv() outranked GIT_SSH: %q", entry)
		}
	}
	// git reads core.sshCommand ahead of GIT_SSH, so that one still gets the timeout.
	a = &app{}
	a.git.coreSSHCommand.set("ssh -i /keys/repo")
	if !hasEnv(a.remoteEnv(), "GIT_SSH_COMMAND=ssh -i /keys/repo"+sshStallWords) {
		t.Errorf("remoteEnv() dropped the timeout from a core.sshCommand that outranks GIT_SSH")
	}
}

// The probe asks as the program git runs. GIT_SSH is one path, never split, since
// 'C:/Program Files/...' is the usual place for it.
func TestSSHArgvRunsGITSSH(t *testing.T) { // [dfg27]
	t.Setenv("GIT_SSH_COMMAND", "")
	if err := os.Unsetenv("GIT_SSH_COMMAND"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_SSH", "/opt/My Tools/ssh")
	a := &app{}
	a.git.coreSSHCommand.set("")
	if got := a.sshArgv(); len(got) != 1 || got[0] != "/opt/My Tools/ssh" {
		t.Errorf("sshArgv() with GIT_SSH = %q, want the one path", got)
	}
	a = &app{}
	a.git.coreSSHCommand.set("ssh -i /keys/repo")
	if got := a.sshArgv(); len(got) != 3 || got[0] != "ssh" {
		t.Errorf("sshArgv() with core.sshCommand and GIT_SSH = %q, want core.sshCommand", got)
	}
}

// plink takes no '-o', so the timeout turned a working core.sshCommand into a
// failed fetch, read as offline.
func TestRemoteEnvLeavesPuTTYToGit(t *testing.T) { // [dfg28]
	t.Setenv("GIT_SSH_COMMAND", "")
	if err := os.Unsetenv("GIT_SSH_COMMAND"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_SSH", "")
	t.Setenv("GIT_SSH_VARIANT", "")
	for _, cmd := range []string{"plink -batch -i /keys/work.ppk", "PLINK.EXE -batch", "C:/PuTTY/plink.exe -batch", "/usr/bin/tortoiseplink"} {
		a := &app{}
		a.git.coreSSHCommand.set(cmd)
		for _, entry := range a.remoteEnv() {
			if strings.HasPrefix(entry, "GIT_SSH_COMMAND=") {
				t.Errorf("remoteEnv() gave PuTTY's %q OpenSSH options: %q", cmd, entry)
			}
		}
	}
	for program, want := range map[string]bool{
		`C:\Program Files\PuTTY\plink.exe`:    false,
		"tortoiseplink":                       false,
		"ssh":                                 true,
		"/usr/bin/ssh":                        true,
		`C:\Windows\System32\OpenSSH\ssh.exe`: true,
		"plinky":                              true,
	} {
		if got := sshTakesOptions(program); got != want {
			t.Errorf("sshTakesOptions(%q) = %v, want %v", program, got, want)
		}
	}
	// git's own override of the name, either way.
	for variant, want := range map[string]bool{"plink": false, "putty": false, "tortoiseplink": false, "simple": false, "ssh": true, "auto": true} {
		t.Setenv("GIT_SSH_VARIANT", variant)
		if got := sshTakesOptions("ssh"); got != want {
			t.Errorf("sshTakesOptions(ssh) under GIT_SSH_VARIANT=%s = %v, want %v", variant, got, want)
		}
	}
	t.Setenv("GIT_SSH_VARIANT", "ssh")
	if !sshTakesOptions("plink") {
		t.Errorf("sshTakesOptions(plink) under GIT_SSH_VARIANT=ssh = false, want true, as git reads it")
	}
}

// 'repo url ssh' compared origin with the URL rebuilt from the resolved host, so an
// ssh_config alias read as another spelling and was rewritten to the bare host.
func TestURLTransport(t *testing.T) { // [dfg2h]
	for url, want := range map[string]string{
		"git@gh-work:org/proj.git":            "ssh",
		"gh-work:org/proj.git":                "ssh",
		"ssh://git@gh-work/org/proj.git":      "ssh",
		"ssh://git@host:2222/org/proj.git":    "ssh",
		"git+ssh://git@host/org/proj.git":     "ssh",
		"ssh+git://git@host/org/proj.git":     "ssh",
		"SSH+GIT://git@host/org/proj.git":     "",
		"https://github.com/org/proj.git":     "https",
		"HTTPS://github.com/org/proj.git":     "https",
		"https://tok@github.com/org/proj.git": "https",
		"http://github.com/org/proj.git":      "",
		"git://github.com/org/proj.git":       "",
		"file:///srv/proj.git":                "",
		"/srv/proj.git":                       "",
		"C:/srv/proj.git":                     "",
		"https://":                            "",
	} {
		if got := urlTransport(url); got != want {
			t.Errorf("urlTransport(%q) = %q, want %q", url, got, want)
		}
	}
}

func hasEnv(env []string, want string) bool {
	for _, entry := range env {
		if entry == want {
			return true
		}
	}
	return false
}

// Where git's own ssh connects is the answer, read from what git hands a stand-in ssh, rather than a copy of git's rules: the port and the '[user@]host' sshDest gives every ssh gitsby runs about a remote. A bracketed scp-like host, or one with its port inside the brackets, went somewhere else (2026120313540184). So did an ssh:// URL with a '?@' or '#@', or a %XX escape, in its host part (2026120414055627). A git+ssh:// or ssh+git:// URL read as not ssh at all (2026120518363525).
func TestSSHDestGoesWhereGitGoes(t *testing.T) { // [dg6bb]
	gittest.Isolate(t)
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	dir := t.TempDir()
	logFile, stub := filepath.Join(dir, "ssh.log"), filepath.Join(dir, "ssh")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+logFile+"'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_SSH_COMMAND", stub)
	t.Setenv("GIT_SSH_VARIANT", "ssh")
	for _, url := range []string{
		"[git@host:2222]:o/r.git", "[host:2222]:o/r.git", "git@[host:2222]:o/r.git",
		"git@[::1]:o/r.git", "[::1]:o/r.git", "[git@host]:o/r.git", "git@[host]:o/r.git", "git@[1:2]:o/r.git",
		"[git@host:99999]:o/r.git", "[git@host:22x]:o/r.git", "a@b@[host:2222]:o/r.git",
		"ssh://[git@host:2222]/o/r.git", "ssh://git@[host:2222]/o/r.git", "ssh://[git@host:2222]:3333/o/r.git",
		"ssh://git@[::1]:2222/o/r.git", "ssh://[::1]/o/r.git", "ssh://git@[::1]:/o/r.git",
		"git@host:o/r.git", "host:o/r.git", "ssh://git@host:2222/o/r.git", "ssh://host/o/r.git",
		"ssh://git@host.test?@github.com/o/r.git", "ssh://git@host.test#@github.com/o/r.git", "ssh://host.test?x/o/r.git",
		"ssh://git@[::1]?@github.com/o/r.git", "git@host.test?@github.com:o/r.git",
		"ssh://git@host%2etest/o/r.git", "ssh://git%40x@github.com/o/r.git", "ssh://git@host.test%3F@github.com/o/r.git",
		"ssh://h%2F@github.com/o/r.git", "ssh://git@%5B::1%5D%3A2222/o/r.git", "ssh://git@host%00x/o/r.git", "ssh://git@host%2/o/r.git",
		"git+ssh://git@host.test:2222/o/r.git", "ssh+git://git@host.test:2222/o/r.git", "git+ssh://host/o/r.git", "ssh+git://[git@host:2222]/o/r.git",
		"git+ssh://git@host.test?@github.com/o/r.git", "ssh+git://git@host%2etest/o/r.git",
	} {
		if err := os.Remove(logFile); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		_ = exec.Command("git", "ls-remote", url).Run()
		data, err := os.ReadFile(logFile)
		if err != nil {
			t.Fatalf("%q: git ran no ssh: %v", url, err)
		}
		// git's words: '-o SendEnv=...', then '-p <port>' when it has one, the host, and the remote command last.
		words := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
		var want []string
		for i := 0; i < len(words)-1; i++ {
			switch words[i] {
			case "-o":
				i++
			case "-p":
				want = append(want, "-p", words[i+1])
				i++
			default:
				want = append(want, "--", words[i])
			}
		}
		if got := sshDest(url); !slices.Equal(got, want) {
			t.Errorf("sshDest(%q) = %q, git connects to %q", url, got, want)
			continue
		}
		host := want[len(want)-1]
		host = host[strings.LastIndexByte(host, '@')+1:]
		if got := sshTarget(url); got != host {
			t.Errorf("sshTarget(%q) = %q, git connects to %q", url, got, host)
		}
		if got, _, _ := splitRemoteURL(url); got != host {
			t.Errorf("splitRemoteURL(%q) host = %q, git connects to %q", url, got, host)
		}
		if got := remoteTarget(url); got != "o/r" {
			t.Errorf("remoteTarget(%q) = %q, want o/r", url, got)
		}
	}
}

// gitsby hands ssh the words git's shell hands it, a leading '~' expanded, read from what real git hands a stand-in ssh. ssh expands '~' in -i but not in -F, so a -F path read as typed named no file and an aliased remote read as the alias (2026120415311005).
func TestSSHCommandWordsAsGitsShellGivesThem(t *testing.T) { // [dg6kq]
	gittest.Isolate(t)
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	home := t.TempDir()
	bin, logFile := filepath.Join(home, "bin"), filepath.Join(home, "ssh.log")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	stub := `#!/bin/sh
printf '%s\n' "$0" "$@" > '` + logFile + `'
case "$*" in
*"-F ` + home + `/cfg/work -G -- git@gh-work") printf 'user git\nhostname github.com\n' ;;
*-G*) printf 'user git\nhostname gh-work\n' ;;
*) echo "Hi bob! You've successfully authenticated, but GitHub does not provide shell access." >&2 ;;
esac
exit 1
`
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GIT_SSH_VARIANT", "ssh")
	const url = "git@gh-work:acme/proj.git"
	for _, cmd := range []string{
		"~/bin/ssh -F ~/cfg/work",
		"ssh -F ~/cfg/work -i ~ -o User=git",
		"ssh -F~/cfg/work -oUserKnownHostsFile=~/kh",
		"ssh -i ~/.ssh/work -o IdentitiesOnly=yes",
	} {
		t.Setenv("GIT_SSH_COMMAND", cmd)
		_ = exec.Command("git", "ls-remote", url).Run()
		data, err := os.ReadFile(logFile)
		if err != nil {
			t.Fatalf("%q: git ran no ssh: %v", cmd, err)
		}
		// $0, then the command's own words, then git's: '-o SendEnv=...', the host and the remote command.
		gitWords := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
		a := &app{}
		argv := a.sshArgv()
		if len(gitWords) < len(argv) || !slices.Equal(gitWords[1:len(argv)], argv[1:]) {
			t.Errorf("%q: sshArgv() = %q, git's ssh got %q", cmd, argv, gitWords)
			continue
		}
		if strings.HasPrefix(argv[0], "/") && argv[0] != gitWords[0] {
			t.Errorf("%q: sshArgv() runs %q, git ran %q", cmd, argv[0], gitWords[0])
		}
	}
	// What the words were for: the -F the shell expanded names the config that maps the alias to github.com, and a program named from home runs.
	t.Setenv("GIT_SSH_COMMAND", "~/bin/ssh -F ~/cfg/work")
	a := &app{}
	if got := parseRemote(url, a.sshArgv).host; got != "github.com" {
		t.Errorf("parseRemote(%q).host = %q, want github.com through the command's -F", url, got)
	}
	if got := probeSSHLogin(context.Background(), os.Environ(), url, a.sshArgv(), nil, 10*time.Second); got != "bob" {
		t.Errorf("probeSSHLogin through '~/bin/ssh' = %q, want bob", got)
	}
}

// The ssh -G read takes the words of git's ssh command, so its -F and -o shape the answer as they shape git's connection. A -F naming a config that maps an alias to github.com read as the alias, a Gitea host (2026120313540184).
func TestSSHConfigReadTakesTheSSHCommand(t *testing.T) { // [dg6bc]
	sshLog := logCalls(t, "ssh", `case "$*" in
	"-F /cfg/work -o User=bob -G -- git@gh-work") printf 'user bob\nhostname github.com\n' ;;
	-G*) printf 'user git\nhostname gh-work\n' ;;
esac
exit 1`)
	_, clone := gittest.Repo(t)
	gittest.Git(t, clone, "remote", "set-url", "origin", "git@gh-work:acme/proj.git")
	gittest.Git(t, clone, "config", "core.sshCommand", "ssh -F /cfg/work -o User=bob")
	t.Chdir(clone)
	a := newApp(newPrinter())
	if got := a.originHost(); got != "github.com" {
		t.Errorf("originHost() = %q, want github.com through the command's -F", got)
	}
	if got := readSSHConfig(sshConfigArgs(a.sshArgv(), sshDest(a.originURL()))); got.user != "bob" || got.host != "github.com" {
		t.Errorf("readSSHConfig = %+v, want bob at github.com", got)
	}
	if n := callsTo(t, sshLog, "-G"); n != 1 {
		t.Errorf("ssh -G was asked %d times, want 1 shared by the alias lookup and the SSH line", n)
	}
	// PuTTY's plink reads no ssh_config and takes no -G, so plain ssh answers. A program by path, such as GIT_SSH's, may not answer -G, so PATH's ssh reads its words.
	if got := sshConfigArgs([]string{"plink", "-batch"}, []string{"--", "h"}); !slices.Equal(got, []string{"ssh", "-G", "--", "h"}) {
		t.Errorf("sshConfigArgs for plink = %q, want plain ssh", got)
	}
	if got := sshConfigArgs([]string{"/usr/bin/ssh", "-F", "c"}, []string{"--", "h"}); !slices.Equal(got, []string{"ssh", "-F", "c", "-G", "--", "h"}) {
		t.Errorf("sshConfigArgs for ssh by path = %q, want PATH's ssh with its words", got)
	}
	if got := sshConfigArgs([]string{"/opt/ssh-wrap", "-F", "c"}, []string{"--", "h"}); !slices.Equal(got, []string{"ssh", "-G", "--", "h"}) {
		t.Errorf("sshConfigArgs for a program not named ssh = %q, want plain ssh", got)
	}
}

// A wrapper's own words aren't ssh's. 'tsh ssh' read as host 'ssh', 'autossh -M 0' as 0.0.0.0, and 'sshpass -f <file> ssh' as nothing, while git hands each the remote's host (2026120718074308).
func TestSSHConfigReadSkipsAWrappersWords(t *testing.T) { // [dgb0d]
	sshPath, err := exec.LookPath("ssh")
	if err != nil {
		t.Skip("no ssh")
	}
	url, host := "git@gitea.walk.test:acme/proj.git", "gitea.walk.test"
	t.Setenv("GIT_SSH_VARIANT", "")
	t.Setenv("GIT_SSH", "")
	t.Chdir(t.TempDir())
	a := &app{}
	for _, cmd := range []string{"tsh ssh", "autossh -M 0", "sshpass -f ~/.pw ssh", "/opt/ssh-wrap -l bob"} {
		t.Setenv("GIT_SSH_COMMAND", cmd)
		if got := parseRemote(url, a.sshArgv).host; got != host {
			t.Errorf("%q: parseRemote host = %q, want %s", cmd, got, host)
		}
		if got := readSSHConfig(sshConfigArgs(a.sshArgv(), sshDest(url))); got.host != host || got.user != "git" {
			t.Errorf("%q: readSSHConfig = %+v, want git at %s", cmd, got, host)
		}
	}
	// ssh itself, by name or by path, still has its words read. git's sh eats an unquoted backslash, so a Windows path is written with forward slashes.
	for _, cmd := range []string{"ssh -o User=bob", filepath.ToSlash(sshPath) + " -o User=bob"} {
		t.Setenv("GIT_SSH_COMMAND", cmd)
		if got := readSSHConfig(sshConfigArgs(a.sshArgv(), sshDest(url))); got.host != host || got.user != "bob" {
			t.Errorf("%q: readSSHConfig = %+v, want bob at %s", cmd, got, host)
		}
	}
	// git hands the wrapper the remote's own host.
	wrapLog := logCalls(t, "autossh", "exit 1")
	_, clone := gittest.Repo(t)
	cmd := exec.Command("git", "ls-remote", url)
	cmd.Dir = clone
	cmd.Env = append(os.Environ(), "GIT_SSH_COMMAND=autossh -M 0", "GIT_TERMINAL_PROMPT=0")
	_ = cmd.Run()
	if n := callsTo(t, wrapLog, host); n == 0 {
		t.Errorf("git never handed autossh %s", host)
	}
}
