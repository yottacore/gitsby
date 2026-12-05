// Host detection and the host CLIs' vocabulary. What these cover is the seam
// where a GitHub-only program learned there are other hosts: getting it wrong
// means running a GitHub client against somebody else's git host, or refusing work
// that never needed a host-specific client at all.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/yottacore/gitsby/internal/kit/gittest"
)

// Only spellings that need no ssh_config lookup: an alias would send this to a
// real ssh, and what the box outside answers is not this test's business.
func TestParseRemote(t *testing.T) { // [dbg5z]
	tests := []struct {
		url, host, owner, name string
	}{
		{"https://github.com/octocat/hello.git", "github.com", "octocat", "hello"},
		{"https://github.com/octocat/hello", "github.com", "octocat", "hello"},
		{"https://user:token@github.com/octocat/hello.git", "github.com", "octocat", "hello"},
		{"git@github.com:octocat/hello.git", "github.com", "octocat", "hello"},
		{"https://git.example.com/octocat/hello.git", "git.example.com", "octocat", "hello"},
		{"https://git.example.com:3000/octocat/hello.git", "git.example.com", "octocat", "hello"},
		// A Gitea served under a subpath: the owner is the segment above the repo,
		// and the instance routing above that says nothing about who owns it.
		{"https://git.example.com/gitea/octocat/hello.git", "git.example.com", "octocat", "hello"},
		// A host with no repo under it still names the host - which is what decides
		// whether a git host CLI is the right tool, independently of the repo.
		{"https://git.example.com/octocat", "git.example.com", "", ""},
		{"/srv/local/repo.git", "", "", ""},
		{`C:\srv\repo`, "", "", ""},
		{"C:/srv/repo", "", "", ""},
		{"", "", "", ""},
	}
	for _, tc := range tests {
		got := parseRemote(tc.url, nil)
		if got.host != tc.host || got.owner != tc.owner || got.name != tc.name {
			t.Errorf("parseRemote(%q) = {%q %q %q}, want {%q %q %q}",
				tc.url, got.host, got.owner, got.name, tc.host, tc.owner, tc.name)
		}
	}
}

// GH_HOST is how gh itself is pointed at an Enterprise instance. Reading it here
// is what keeps an Enterprise user out of the "not GitHub, so no pull requests"
// path they don't belong in.
func TestIsGitHubHost(t *testing.T) { // [dbg60]
	tests := []struct {
		host, ghHost string
		want         bool
	}{
		{"github.com", "", true},
		{"GitHub.com", "", true}, // hostnames don't care about case
		{"git.example.com", "", false},
		{"", "", false},
		{"github.example.com", "github.example.com", true},
		{"github.com", "github.example.com", true}, // GH_HOST adds a host, never removes one
		{"git.example.com", "github.example.com", false},
	}
	for _, tc := range tests {
		t.Setenv("GH_HOST", tc.ghHost)
		if got := isGitHubHost(tc.host); got != tc.want {
			t.Errorf("isGitHubHost(%q) with GH_HOST=%q = %v, want %v", tc.host, tc.ghHost, got, tc.want)
		}
	}
}

func TestHostURL(t *testing.T) { // [dcpv1]
	tests := []struct{ host, target, proto, want string }{
		{"github.com", "octocat/hello", "https", "https://github.com/octocat/hello.git"},
		{"github.com", "octocat/hello", "ssh", "git@github.com:octocat/hello.git"},
		{"git.example.com", "octocat/hello", "https", "https://git.example.com/octocat/hello.git"},
		{"git.example.com", "octocat/hello", "ssh", "git@git.example.com:octocat/hello.git"},
		{"", "octocat/hello", "https", ""},
		{"github.com", "", "https", ""},
	}
	for _, tc := range tests {
		if got := hostURL(tc.host, tc.target, tc.proto); got != tc.want {
			t.Errorf("hostURL(%q, %q, %q) = %q, want %q", tc.host, tc.target, tc.proto, got, tc.want)
		}
	}
}

// tea's tsv writer quotes every cell, header names included. Left quoted, every
// lookup misses and every value takes the quotes into whatever it is compared
// against - which reads as "no such pull request" rather than as a parse problem.
func TestParseTeaTable(t *testing.T) { // [dcpv2]
	out := "\"index\"\t\"head\"\t\"state\"\n\"7\"\t\"feature-x\"\t\"open\"\n\"9\"\t\"acct:forked\"\t\"closed\"\n"
	records := parseTeaTable(out)
	if len(records) != 2 {
		t.Fatalf("parseTeaTable gave %d records, want 2", len(records))
	}
	if records[0]["index"] != "7" || records[0]["head"] != "feature-x" || records[0]["state"] != "open" {
		t.Errorf("first record = %v", records[0])
	}
	if records[1]["state"] != "closed" {
		t.Errorf("second record state = %q, want \"closed\"", records[1]["state"])
	}
	// A header with no rows under it is not a record, and neither is nothing at all.
	// Both have to read as "couldn't tell" rather than as "no such thing".
	for _, empty := range []string{"", "\"index\"\t\"head\"\n", "\n"} {
		if got := parseTeaTable(empty); len(got) != 0 {
			t.Errorf("parseTeaTable(%q) = %v, want none", empty, got)
		}
	}
}

// A head branch on a fork is spelled 'owner:branch'. What we compare against, and
// later hand to git, is the branch on its own.
func TestHeadBranchName(t *testing.T) { // [dbg61]
	tests := []struct{ head, want string }{
		{"feature-x", "feature-x"},
		{"acct:feature-x", "feature-x"},
		{"acct:feature/x", "feature/x"},
		{"", ""},
	}
	for _, tc := range tests {
		if got := headBranchName(tc.head); got != tc.want {
			t.Errorf("headBranchName(%q) = %q, want %q", tc.head, got, tc.want)
		}
	}
}

// An account's credentials are only credentials where that account banks. A config
// that never mentions a host means github.com, because that is all there was when
// every such config was written.
func TestAccountServesHost(t *testing.T) { // [dbg62]
	tests := []struct {
		name, configured, host string
		want                   bool
	}{
		{"unstated host is github.com", "", "github.com", true},
		{"unstated host is not somebody else's", "", "git.example.com", false},
		{"stated host matches", "git.example.com", "git.example.com", true},
		{"stated host is not github.com", "git.example.com", "github.com", false},
		{"hostnames don't care about case", "Git.Example.com", "git.example.com", true},
		{"no host at all serves nothing", "", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a := newApp(newPrinter())
			a.acct.name = "work"
			a.cfg.values = map[string]string{}
			if tc.configured != "" {
				a.cfg.values["account.work.host"] = tc.configured
			}
			if got := a.accountServesHost(tc.host); got != tc.want {
				t.Errorf("accountServesHost(%q) with host=%q = %v, want %v",
					tc.host, tc.configured, got, tc.want)
			}
		})
	}
}

// The variable a token is exported under. A Gitea token must never end up in
// GH_TOKEN: gh reads that one, and every child process would inherit a credential
// for a host gh will happily try to use it on.
func TestTokenEnvVar(t *testing.T) { // [dbg63]
	if got := tokenEnvVar("github.com"); got != "GH_TOKEN" {
		t.Errorf("tokenEnvVar(github.com) = %q, want GH_TOKEN", got)
	}
	if got := tokenEnvVar("git.example.com"); got == "GH_TOKEN" {
		t.Errorf("tokenEnvVar(git.example.com) = %q, which gh would pick up", got)
	}
}

// gh reads only GH_ENTERPRISE_TOKEN for an Enterprise Server host, and only GH_TOKEN
// for github.com and a *.ghe.com tenant, so the token has to go where gh looks for
// the host it's pointed at. Reproduced against gh 2.96 with GH_HOST set to each.
func TestTokenEnvVarFollowsGhHost(t *testing.T) { // [dfgvm]
	for _, tc := range []struct{ ghHost, host, want string }{
		{"", "github.com", "GH_TOKEN"},
		{"ghe.example.test", "github.com", "GH_TOKEN"},
		{"ghe.example.test", "ghe.example.test", "GH_ENTERPRISE_TOKEN"},
		{"GHE.Example.Test", "ghe.example.test", "GH_ENTERPRISE_TOKEN"},
		{"acme.ghe.com", "acme.ghe.com", "GH_TOKEN"},
		{"github.localhost", "github.localhost", "GH_TOKEN"},
		{"ghe.example.test", "git.example.test", "GITSBY_GRANT_TOKEN"},
		{"", "ghe.example.test", "GITSBY_GRANT_TOKEN"},
	} {
		t.Setenv("GH_HOST", tc.ghHost)
		if got := tokenEnvVar(tc.host); got != tc.want {
			t.Errorf("GH_HOST=%q: tokenEnvVar(%q) = %q, want %q", tc.ghHost, tc.host, got, tc.want)
		}
	}
}

// The pull-request vocabulary per tool. These are what both the preview and the
// command read, so a disagreement here is a plan promising something else.
func TestPrArgsPerTool(t *testing.T) { // [dbg64]
	for _, tc := range []struct {
		tool  hostTool
		first string
	}{
		{toolGh, "pr"},
		{toolTea, "pulls"},
	} {
		a := newApp(newPrinter())
		a.pr.tool, a.pr.num = tc.tool, "7"
		for label, args := range map[string][]string{
			"list":    a.prListArgs(),
			"approve": a.prApproveArgs(),
			"merge":   a.prMergeArgs(),
		} {
			if len(args) == 0 || args[0] != tc.first {
				t.Errorf("%v %s args = %v, want first word %q", tc.tool, label, args, tc.first)
			}
		}
	}
	// gh deletes the merged branch as part of its own merge; tea does not, so the
	// sweep is a separate call there and must not be invented for gh.
	gh := newApp(newPrinter())
	gh.pr.tool, gh.pr.num = toolGh, "7"
	if got := gh.prCleanArgs(); got != nil {
		t.Errorf("gh prCleanArgs = %v, want none - its merge already deletes the branch", got)
	}
	tea := newApp(newPrinter())
	tea.pr.tool, tea.pr.num = toolTea, "7"
	if got := tea.prCleanArgs(); len(got) == 0 {
		t.Error("tea prCleanArgs is empty, so 'pr ok' would merge and leave the branch standing")
	}
}

// The plan's create line is the run's call with some flags left out, never with
// a flag of its own: every option it names is in the call, with the same value
// after it. glab's base is --target-branch, which a shared --base hid.
func TestPrCreateDispFlags(t *testing.T) { // [dfnbg]
	t.Chdir(t.TempDir()) // glab's -R reads origin, and this repo's isn't the test's
	for _, tool := range []hostTool{toolGh, toolTea, toolGlab} {
		a := newApp(newPrinter())
		a.pr.tool, a.pr.cli, a.pr.sub, a.pr.headBranch, a.pr.title = tool, "cli", "create", "feat", "My title"
		a.git.mergeTarget.set("dev")
		args := a.prCreateArgs()
		// The title is last, and quoted, so it's split off whole.
		front, title, _ := strings.Cut(strings.TrimPrefix(a.prCreateDisp(), "cli "), " --title ")
		disp := append(strings.Fields(front), "--title", title)
		if verb := strings.Fields(a.prCreateVerb()); !slices.Equal(args[:len(verb)], verb) || !slices.Equal(disp[:len(verb)], verb) {
			t.Errorf("tool %d: verb %q, args %q, plan %q", tool, verb, args, disp)
		}
		named := 0
		for i, word := range disp {
			if !strings.HasPrefix(word, "--") || i+1 >= len(disp) {
				continue
			}
			named++
			at := slices.Index(args, word)
			if at < 0 || at+1 >= len(args) || shellWord(args[at+1], word == "--title") != disp[i+1] {
				t.Errorf("tool %d: the plan names %s %s, the call is %q", tool, word, disp[i+1], args)
			}
		}
		if named != 2 {
			t.Errorf("tool %d: plan %q names %d options, want the base and the title", tool, disp, named)
		}
	}
}

// glab's merge deletes only the git host's copy of the branch, so pr ok deletes
// ours after it. gh's merge and tea's clean already take both.
func TestPrLocalCleanArgs(t *testing.T) { // [dfnbh]
	_, clone := gittest.Repo(t)
	gittest.Git(t, clone, "checkout", "-q", "-b", "feat")
	gittest.Git(t, clone, "push", "-q", "-u", "origin", "feat")
	gittest.Git(t, clone, "push", "-q", "origin", "feat:other")
	t.Chdir(clone)
	try := func(name string, tool hostTool, head string, want []string) {
		t.Run(name, func(t *testing.T) {
			a := newApp(newPrinter())
			a.pr.tool, a.pr.sub, a.pr.headBranch, a.pr.baseBranch = tool, "ok", head, "main"
			if got := a.prLocalCleanArgs(); !slices.Equal(got, want) {
				t.Errorf("prLocalCleanArgs() = %q, want %q", got, want)
			}
		})
	}
	try("glab, standing on it", toolGlab, "feat", []string{"branch", "-D", "feat"})
	try("gh", toolGh, "feat", nil)
	try("tea", toolTea, "feat", nil)
	try("glab, no local copy", toolGlab, "gone", nil)
	gittest.Git(t, clone, "checkout", "-q", "main")
	try("glab, from elsewhere", toolGlab, "feat", []string{"branch", "-D", "feat"})
	// Standing on it while it tracks another branch, pr ok stays and pulls, so
	// git couldn't delete it.
	gittest.Git(t, clone, "checkout", "-q", "feat")
	gittest.Git(t, clone, "branch", "-q", "--set-upstream-to", "origin/other")
	try("glab, staying on it", toolGlab, "feat", nil)
}

// A fork's PR proposes the fork's branch, which shares at most a name with ours,
// so no tool's merge or clean deletes a branch for it. gh's --delete-branch would
// still take ours. Origin's own branch still goes.
func TestPrForkDeletesNothing(t *testing.T) { // [dfq0v]
	_, clone := gittest.Repo(t)
	gittest.Git(t, clone, "branch", "-q", "feat")
	t.Chdir(clone)
	deletes := map[string]bool{"--delete-branch": true, "--remove-source-branch": true}
	for _, tool := range []hostTool{toolGh, toolTea, toolGlab} {
		for _, fork := range []bool{false, true} {
			a := newApp(newPrinter())
			a.pr.tool, a.pr.num, a.pr.sub, a.pr.headBranch, a.pr.baseBranch, a.pr.fork = tool, "7", "ok", "feat", "main", fork
			merge := a.prMergeArgs()
			deleted := slices.ContainsFunc(merge, func(arg string) bool { return deletes[arg] }) || a.prCleanArgs() != nil || a.prLocalCleanArgs() != nil
			if deleted == fork {
				t.Errorf("tool %d, fork %v: merge %q, clean %q, local clean %q", tool, fork, merge, a.prCleanArgs(), a.prLocalCleanArgs())
			}
			if len(merge) < 3 || merge[2] != "7" {
				t.Errorf("tool %d, fork %v: merge %q doesn't name the PR", tool, fork, merge)
			}
		}
	}
}

// pr create's open-PR check reads each tool's list, which has a fork's PR from a branch of the same name too, and that one isn't this branch's.
func TestOwnOpenPr(t *testing.T) { // [dg689]
	for _, c := range []struct {
		tool hostTool
		out  string
		want string
	}{
		{toolGh, `[{"isCrossRepository":false,"number":12}]`, "12"},
		{toolGh, `[{"isCrossRepository":true,"number":11}]`, ""},
		{toolGh, `[{"number":11,"isCrossRepository":true},{"title":"x","number":12,"isCrossRepository":false}]`, "12"},
		{toolGh, "[\n  {\n    \"isCrossRepository\": false,\n    \"number\": 4\n  }\n]\n", "4"},
		{toolGh, `[]`, ""},
		{toolGh, `[{"number":12}]`, ""},
		{toolGh, `12`, ""},
		{toolGh, ``, ""},
		{toolGlab, `[{"iid":3,"source_project_id":7,"target_project_id":7}]`, "3"},
		{toolGlab, `[{"iid":3,"source_project_id":41,"target_project_id":7}]`, ""},
		{toolGlab, `[{"iid":3,"source_project_id":41,"target_project_id":7},{"iid":4,"source_project_id":7,"target_project_id":7}]`, "4"},
		{toolGlab, `[]`, ""},
		{toolTea, "\"index\"\t\"head\"\n\"5\"\t\"feat\"\n", "5"},
		{toolTea, "\"index\"\t\"head\"\n\"5\"\t\"someone:feat\"\n", ""},
		{toolTea, "\"index\"\t\"head\"\n\"5\"\t\"delete:feat\"\n\"6\"\t\"feat\"\n", "6"},
		{toolTea, "\"index\"\t\"head\"\n\"5\"\t\"other\"\n", ""},
	} {
		if got := ownOpenPr(c.tool, c.out, "feat"); got != c.want {
			t.Errorf("tool %d, %q: ownOpenPr() = %q, want %q", c.tool, c.out, got, c.want)
		}
	}
}

// The state block names the PR's branch and its base, since the merge line
// names neither. pr create's plan line names its base already.
func TestPrOkLine(t *testing.T) { // [dfq5d]
	for _, tc := range []struct {
		sub, head, base string
		fork            bool
		want            string
	}{
		{"ok", "hotfix/x", "dev", false, "#7 from hotfix/x into dev"},
		{"ok", "feat", "main", false, "#7 from feat into main"},
		{"ok", "main", "dev", true, "#7 from a fork's main into dev"},
		{"ok", "feat", "", false, ""},
		{"create", "feat", "dev", false, ""},
	} {
		a := newApp(newPrinter())
		a.pr.num, a.pr.sub, a.pr.headBranch, a.pr.baseBranch, a.pr.fork = "7", tc.sub, tc.head, tc.base, tc.fork
		if got := a.prOkLine(); got != tc.want {
			t.Errorf("%s %s into %q, fork %v: prOkLine() = %q, want %q", tc.sub, tc.head, tc.base, tc.fork, got, tc.want)
		}
	}
}

// 'pr <n>' is the PR and its diff. gh takes a call for each; tea's detail view
// has the diff in one.
func TestPrViewArgsPerTool(t *testing.T) { // [dd5ga]
	for _, tc := range []struct {
		name string
		tool hostTool
		want [][]string
	}{
		{"gh", toolGh, [][]string{{"pr", "view", "7"}, {"pr", "diff", "7"}}},
		{"tea", toolTea, [][]string{{"pulls", "7", "--fields", teaDetailFields}}},
	} {
		a := newApp(newPrinter())
		a.pr.tool, a.pr.num = tc.tool, "7"
		if got := a.prViewArgs(); !slices.EqualFunc(got, tc.want, slices.Equal) {
			t.Errorf("%s prViewArgs = %q, want %q", tc.name, got, tc.want)
		}
	}
	if !strings.Contains(teaDetailFields, "diff") {
		t.Errorf("tea's detail fields %q leave out the diff", teaDetailFields)
	}
}

// And the command runs every call, not just the first.
func TestCmdPrViewRunsEachCall(t *testing.T) { // [dd5gb]
	if !inPath("true") {
		t.Skip("no 'true' to stand in for gh")
	}
	p, out, _ := testPrinter()
	a := newApp(p)
	a.pr.tool, a.pr.num, a.pr.cli = toolGh, "7", "true"
	if err := a.cmdPrView(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"true pr view 7 ...", "true pr diff 7 ..."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("%q never ran %q", out, want)
		}
	}
}

// Which login the identity gate compares against. 'ghAccount' is a GitHub login and
// says nothing about who you are anywhere else, so keying the gate on it alone left
// every non-GitHub account uncompared - which is a gate that quietly stopped
// guarding rather than one that said it could not.
func TestAccountWho(t *testing.T) { // [dbg6d]
	tests := []struct {
		name, ghAccount, user, host, want string
	}{
		{"ghAccount answers for GitHub", "alice", "", "github.com", "alice"},
		{"and for nowhere else", "alice", "", "git.example.test", ""},
		{"user answers for any host", "", "gitfriend", "git.example.test", "gitfriend"},
		{"user wins where both are given", "alice", "gitfriend", "github.com", "gitfriend"},
		{"nothing named is no claim to check", "", "", "git.example.test", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a := newApp(newPrinter())
			a.acct.name, a.acct.ghWho = "work", tc.ghAccount
			a.cfg.values = map[string]string{}
			if tc.user != "" {
				a.cfg.values["account.work.user"] = tc.user
			}
			if got := a.accountWho(tc.host); got != tc.want {
				t.Errorf("accountWho(%q) = %q, want %q", tc.host, got, tc.want)
			}
		})
	}
}

// The write gate reads whichever CLI this run goes through. Unknown must stay
// unknown: a tea with no login for the host has said nothing about who you are, and
// refusing on that would refuse every machine that never configured one.
func TestHostCLIWho(t *testing.T) { // [dcpv3]
	none := newApp(newPrinter())
	none.remote.tool = toolNone
	if got := none.hostCLIWho(); got != "?" {
		t.Errorf("hostCLIWho with no tool = %q, want ?", got)
	}
	// A tea that answers nothing is '?', not the empty string - the mismatch test
	// reads '?' as "couldn't tell" and an empty name would too, but only one of them
	// survives being concatenated into a message.
	tea := newApp(newPrinter())
	tea.remote.tool, tea.remote.cli = toolTea, "tea"
	tea.host.login.set(hostAnswer{})
	if got := tea.hostCLIWho(); got != "?" {
		t.Errorf("hostCLIWho with no tea login = %q, want ?", got)
	}
	tea.host.login.set(hostAnswer{failure: "tea config is unreadable"})
	if got := tea.hostCLIWho(); got != "?" {
		t.Errorf("hostCLIWho when tea failed = %q, want ?", got)
	}
	tea.host.login.set(hostAnswer{user: "gitfriend"})
	if got := tea.hostCLIWho(); got != "gitfriend" {
		t.Errorf("hostCLIWho = %q, want gitfriend", got)
	}
}

// A tea that failed is not a tea with no login, and only a login tea named is
// compared with the ssh key's account. "No login" is not a login called that.
// Every unknown is "(unknown - why)", the SSH line's form.
func TestShowHostLine(t *testing.T) { // [dcpv4]
	tests := []struct {
		name    string
		answer  hostAnswer
		offline bool
		has     string
		lacks   []string
	}{
		{"a login", hostAnswer{user: "gitfriend"}, false, "(tea): gitfriend  <-- NOT the ssh key's account ('alice')", nil},
		{"no login", hostAnswer{}, false, "(tea): (unknown - 'tea login add' has no login for this host)\n", []string{"NOT the ssh key"}},
		{"tea failed", hostAnswer{failure: "tea config is unreadable"}, false, "(tea): (unknown - couldn't ask tea: tea config is unreadable)\n", []string{"login add", "NOT the ssh key"}},
		{"offline", hostAnswer{user: "gitfriend"}, true, "(tea): (unknown - offline, so tea wasn't asked)\n", []string{"gitfriend"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, out, _ := testPrinter()
			a := newApp(p)
			a.git.originRef.set(remoteRef{host: "git.example.test", owner: "acme", name: "proj"})
			a.host.tea.set("tea")
			a.host.login.set(tc.answer)
			a.remote.isWrite, a.remote.probeURL = true, "git@git.example.test:acme/proj.git"
			a.remote.sshLogins = map[string]string{a.remote.probeURL: "alice"}
			a.remote.offline = tc.offline
			a.showHostLine()
			if !strings.Contains(out.String(), tc.has) {
				t.Errorf("%q does not say %q", out, tc.has)
			}
			for _, s := range tc.lacks {
				if strings.Contains(out.String(), s) {
					t.Errorf("%q says %q", out, s)
				}
			}
		})
	}
}

// tea bolds the number, and a build with no version stamped says 'development',
// which is also what Debian's 0.9.2 says.
func TestTeaVersionReadsEnv(t *testing.T) { // [ddk62]
	tests := []struct {
		text string
		want bool
	}{
		{"Version: \x1b[1m0.11.0\x1b[0m\tgolang: 1.24.4", true},
		{"Version: \x1b[1mv0.16.0\x1b[0m\tgolang: 1.26.1", true},
		{"Version: 1.0.0\tgolang: 1.26.1", true},
		{"Version: \x1b[1m0.10.1\x1b[0m\tgolang: 1.23.0", false},
		{"Version: \x1b[1mdevelopment\x1b[0m\tgolang: 1.24.4", false},
		{"", false},
	}
	for _, tc := range tests {
		if got := teaVersionReadsEnv(tc.text); got != tc.want {
			t.Errorf("teaVersionReadsEnv(%q) = %v, want %v", tc.text, got, tc.want)
		}
	}
}

// tea falls back to GH_TOKEN and glab sends its token to whatever host it is
// told, so a GitHub token handed on would go to somebody else's server.
func TestHostTokenEnvKeepsGitHubTokens(t *testing.T) { // [ddk63]
	testGrant(t, "github.com", "tok_gh")
	if gave := hostTokenEnv("tea", "GITEA_TOKEN", "GITEA_INSTANCE_URL"); gave || grantVar("tea", "GITEA_TOKEN") != "" {
		t.Fatalf("a GitHub token was handed on: gave=%v", gave)
	}
	testGrant(t, "git.example.test", "tok_gitea")
	if gave := hostTokenEnv("tea", "GITEA_TOKEN", "GITEA_INSTANCE_URL"); !gave {
		t.Fatal("a Gitea token was not handed on")
	}
	if grantVar("tea", "GITEA_TOKEN") != "tok_gitea" || grantVar("tea", "GITEA_INSTANCE_URL") != "https://git.example.test" {
		t.Errorf("got GITEA_TOKEN=%q GITEA_INSTANCE_URL=%q", grantVar("tea", "GITEA_TOKEN"), grantVar("tea", "GITEA_INSTANCE_URL"))
	}
}

// testGrant gives this test a grant, and takes it back after.
func testGrant(t *testing.T, host, token string) {
	t.Helper()
	setGrant(host, token)
	t.Cleanup(func() { setGrant("", "") })
}

// grantVar is the value tool gets for key from the grant, the last one given.
func grantVar(tool, key string) string {
	value := ""
	for _, kv := range grantEnv(tool) {
		if k, v, _ := strings.Cut(kv, "="); k == key {
			value = v
		}
	}
	return value
}

// 'glab auth status' with no host walks every host glab knows, and gitlab.com
// would see a token that belongs to another server.
func TestGlabScopeAuth(t *testing.T) { // [de9ja]
	h := "gitlab.example.test"
	for _, c := range []struct{ in, want string }{
		{"auth status", "auth status --hostname gitlab.example.test"},
		{"auth status --hostname other.test", "auth status --hostname other.test"},
		{"auth status -h other.test", "auth status -h other.test"},
		{"auth status --hostname=other.test", "auth status --hostname=other.test"},
		{"mr list", "mr list"},
		{"auth", "auth"},
	} {
		if got := strings.Join(glabScopeAuth(strings.Fields(c.in), h), " "); got != c.want {
			t.Errorf("%q -> %q, want %q", c.in, got, c.want)
		}
	}
}

// Each spelling glab takes a host in, checked against glab 1.53.
func TestGlabNamedHosts(t *testing.T) { // [df4w4]
	for _, c := range []struct{ in, want string }{
		{"api --hostname gitlab.com user", "gitlab.com"},
		{"api user --hostname=gitlab.com", "gitlab.com"},
		{"auth status -h gitlab.com", "gitlab.com"},
		{"mr list -R gitlab.com/someone/else", "gitlab.com"},
		{"mr list -Rgitlab.com/a/b", "gitlab.com"},
		{"mr list -R=gitlab.com/a/b", "gitlab.com"},
		{"mr list --repo https://gitlab.com/a/b", "gitlab.com"},
		{"mr list --repo=git@gitlab.com:a/b.git", "gitlab.com"},
		{"issue view https://gitlab.com/a/b/-/issues/1", "gitlab.com"},
		{"api https://gitlab.com/api/v4/user", "gitlab.com"},
		{"repo clone gitlab.com/a/b", "gitlab.com"},
		{"repo clone git@ssh.gitlab.gnome.org:a/b.git ./my.dir/x/y", "ssh.gitlab.gnome.org"},
		{"mr list -R a.b/c/d", "a.b"},
		{"mr list -R grp/sub/proj", ""},
		{"mr list -R someone/else", ""},
		{"mr list", ""},
		{"mr list -R", ""},
		{"mr create --label priority:high --title a.b/c/d", ""},
		{"release upload v1 out.d/x/y.tgz", ""},
		{"api projects/:id/merge_requests", ""},
		{"api projects/:id/hooks -f url=https://ci.other.test/hook", ""},
		{"mr create --description https://other.test/x", "other.test"},
		{"mr note 1 -m see:https://other.test", ""},
	} {
		if got := strings.Join(glabNamedHosts(strings.Fields(c.in)), " "); got != c.want {
			t.Errorf("%q -> %q, want %q", c.in, got, c.want)
		}
	}
}

// glab sends GITLAB_TOKEN to whatever host it's pointed at, so the token goes only
// with the API pinned to the account's host, and not at all when pointed elsewhere.
func TestGlabTokenEnvStaysHome(t *testing.T) { // [df4w5]
	host := "gitlab.example.test"
	for _, c := range []struct {
		args, callerAPI string
		gave            bool
		elsewhere       string
	}{
		{"api user", "", true, ""},
		{"mr list -R gitlab.example.test/a/b", "", true, ""},
		{"mr list -R https://www.GitLab.example.test/a/b", "", true, ""},
		{"repo clone git@ssh.gitlab.example.test:a/b.git", "", true, ""},
		{"api user", "https://gitlab.example.test/", true, ""},
		{"api --hostname gitlab.com user", "", false, "gitlab.com"},
		{"mr list -R gitlab.com/someone/else", "", false, "gitlab.com"},
		{"repo clone https://other.test/a/b", "", false, "other.test"},
		{"api user", "gitlab.com", false, "gitlab.com"},
	} {
		t.Setenv("GITLAB_API_HOST", c.callerAPI)
		testGrant(t, host, "tok_gl")
		a := newApp(newPrinter())
		a.acct.credHost = host
		gave, elsewhere := a.glabTokenEnv(strings.Fields(c.args))
		if gave != c.gave || elsewhere != c.elsewhere {
			t.Errorf("%q api=%q: gave=%v elsewhere=%q, want %v %q", c.args, c.callerAPI, gave, elsewhere, c.gave, c.elsewhere)
			continue
		}
		tok, gl, api := grantVar("glab", "GITLAB_TOKEN"), grantVar("glab", "GITLAB_HOST"), grantVar("glab", "GITLAB_API_HOST")
		if gave && (tok != "tok_gl" || gl != "https://"+host || api != host) {
			t.Errorf("%q: GITLAB_TOKEN=%q GITLAB_HOST=%q GITLAB_API_HOST=%q", c.args, tok, gl, api)
		}
		if !gave && (tok != "" || gl != "" || api != "") {
			t.Errorf("%q: glab granted variables with no token given: %q %q %q", c.args, tok, gl, api)
		}
		if os.Getenv("GITLAB_TOKEN") == "tok_gl" {
			t.Errorf("%q: GITLAB_TOKEN went into the process's own environment", c.args)
		}
	}
}

// gh takes a host the ways glab does, but reads any 3-part -R as one, and a bare
// argument only where it's a repo. Checked against gh 2.96.
func TestGhNamedHosts(t *testing.T) { // [dfh5v]
	for _, c := range []struct{ in, want string }{
		{"auth token --hostname evil.example", "evil.example"},
		{"auth token -h evil.example", "evil.example"},
		{"api --hostname=evil.example user", "evil.example"},
		{"pr list -R evil.example/a/b", "evil.example"},
		{"pr list -R ghe/a/b", "ghe"},
		{"pr list --repo https://evil.example/a/b", "evil.example"},
		{"pr view https://evil.example/a/b/pull/1", "evil.example"},
		{"repo clone evil.example/a/b", "evil.example"},
		{"repo clone git@evil.example:a/b.git", "evil.example"},
		{"issue transfer 1 evil.example/a/b", "evil.example"},
		{"repo clone a/b ./x/y", ""},
		{"repo clone a/b some/deep/dir", ""},
		{"pr list -R a/b", ""},
		{"pr list", ""},
		{"release upload v1 out.d/x/y.tgz", ""},
		{"api repos/a/b/hooks -f url=https://ci.other.test/hook", ""},
	} {
		if got := strings.Join(ghNamedHosts(strings.Fields(c.in)), " "); got != c.want {
			t.Errorf("%q -> %q, want %q", c.in, got, c.want)
		}
	}
}

// gh hands GH_TOKEN or GH_ENTERPRISE_TOKEN to any host its rule covers, so gh gets the
// token only while every host it's pointed at is the one the token is for.
func TestGhTokenStaysHome(t *testing.T) { // [dfh5w]
	for _, c := range []struct{ cred, args, ghHost, ghRepo, elsewhere string }{
		{"ghe.example.test", "auth token", "ghe.example.test", "", ""},
		{"ghe.example.test", "auth token --hostname evil.example", "ghe.example.test", "", "evil.example"},
		{"ghe.example.test", "pr list -R evil.example/a/b", "ghe.example.test", "", "evil.example"},
		{"ghe.example.test", "pr list -R GHE.example.test/a/b", "ghe.example.test", "", ""},
		{"ghe.example.test", "pr list", "ghe.example.test", "evil.example/a/b", "evil.example"},
		{"ghe.example.test", "pr list", "ghe.example.test", "a/b", ""},
		{"github.com", "api user", "", "", ""},
		{"github.com", "auth token --hostname acme.ghe.com", "", "", "acme.ghe.com"},
		{"github.com", "auth token --hostname github.localhost", "", "", "github.localhost"},
		{"github.com", "api user", "acme.ghe.com", "", "acme.ghe.com"},
	} {
		t.Setenv("GH_HOST", c.ghHost)
		t.Setenv("GH_REPO", c.ghRepo)
		a := newApp(newPrinter())
		a.acct.credHost, a.acct.toolHosts = c.cred, ghNamedHosts(strings.Fields(c.args))
		if got := a.tokenElsewhere(a.ghPointedAt()); got != c.elsewhere {
			t.Errorf("%s: %q GH_HOST=%q GH_REPO=%q -> %q, want %q", c.cred, c.args, c.ghHost, c.ghRepo, got, c.elsewhere)
		}
	}
}

// The helper account apply writes checks the host in sh, since git runs it without
// us. It has to agree with sameService on every host as git hands it over.
func TestFragmentHelperHostCheck(t *testing.T) { // [dfh5x]
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	fakeTool(t, "git", `case "$*" in
"config --global --includes --get gitsby.host") echo "$FAKE_TOKEN_HOST" ;;
"config --global --includes --get gitsby.ghTokenFile") echo "$FAKE_TOKEN_FILE" ;;
esac`)
	file := filepath.ToSlash(filepath.Join(t.TempDir(), "tok"))
	if err := os.WriteFile(file, []byte("tok_helper\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_TOKEN_FILE", file)
	helper := strings.TrimPrefix(fragmentHelper(false), "!")
	for _, c := range []struct{ asked, tokenHost string }{
		{"gitea.example.test", "gitea.example.test"},
		{"Gitea.Example.TEST", "gitea.example.test"},
		{"github.com", "gitea.example.test"},
		{"gitea.example.test", "github.com"},
		{"git.example.test:3000", "git.example.test:3000"},
		{"git.example.test:3000", "git.example.test"},
		{"git.example.test", ""},
		{"", "git.example.test"},
	} {
		t.Setenv("FAKE_TOKEN_HOST", c.tokenHost)
		cmd := exec.Command(sh, "-c", helper+` "$@"`, "helper", "get")
		cmd.Stdin = strings.NewReader("protocol=https\nhost=" + c.asked + "\n\n")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%q: %v", c.asked, err)
		}
		gave, want := strings.Contains(string(out), "password=tok_helper"), sameService(c.asked, c.tokenHost)
		if gave != want {
			t.Errorf("asked for %q with gitsby.host %q: gave a token %v, sameService says %v", c.asked, c.tokenHost, gave, want)
		}
	}
}

func TestServiceHost(t *testing.T) { // [de9k6]
	for in, want := range map[string]string{
		"ssh.gitlab.gnome.org": "gitlab.gnome.org",
		"ssh.github.com":       "github.com",
		"gitlab.gnome.org":     "gitlab.gnome.org",
		"ssh.local":            "ssh.local",
		"ssh":                  "ssh",
		"":                     "",
	} {
		if got := serviceHost(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

// glab finds the repo only through a remote on GITLAB_HOST, so a remote on the
// account host's ssh name gets that name there, and the API keeps the account host.
func TestGlabRemoteHost(t *testing.T) { // [dea3n]
	for _, c := range []struct{ remote, host, wantHost, wantAPI string }{
		{"ssh.gitlab.example.test", "gitlab.example.test", "https://ssh.gitlab.example.test", "gitlab.example.test"},
		{"gitlab.example.test", "gitlab.example.test", "", ""},
		{"GitLab.example.test", "gitlab.example.test", "", ""},
		{"ssh.other.test", "gitlab.example.test", "", ""},
		{"", "gitlab.example.test", "", ""},
	} {
		testGrant(t, c.host, "tok_gl")
		a := newApp(newPrinter())
		a.acct.credHost = c.host
		a.git.originRef.set(remoteRef{host: c.remote, owner: "grp", name: "proj"})
		a.glabRemoteHost()
		if got, api := grantVar("glab", "GITLAB_HOST"), grantVar("glab", "GITLAB_API_HOST"); got != c.wantHost || api != c.wantAPI {
			t.Errorf("%q: GITLAB_HOST=%q GITLAB_API_HOST=%q, want %q %q", c.remote, got, api, c.wantHost, c.wantAPI)
		}
	}
}

func TestIsGitLabHost(t *testing.T) { // [dea1b]
	t.Setenv("GITLAB_HOST", "https://code.example.test/")
	for host, want := range map[string]bool{
		"gitlab.com":           true,
		"gitlab.gnome.org":     true,
		"ssh.gitlab.gnome.org": true,
		"GitLab.example.test":  true,
		"code.example.test":    true,
		"github.com":           false,
		"git.example.test":     false,
		"mygitlab.test":        false,
		"":                     false,
	} {
		if got := isGitLabHost(host); got != want {
			t.Errorf("%q: got %v, want %v", host, got, want)
		}
	}
}

// glab's JSON is read by hand, so key order, spacing, escapes and nesting are
// all the reader's to get right. A nested "state" is the author's, not the MR's.
func TestReadGlabMR(t *testing.T) { // [df04m]
	for _, c := range []struct {
		in   string
		list bool
		ok   bool
		want glabMR
	}{
		{`{"iid":7,"state":"opened","source_branch":"feat"}`, false, true, glabMR{"7", "opened", "feat", "", "", ""}},
		{"\n {\n\t\"source_branch\" : \"feat\" ,\r\n \"state\":\"merged\", \"iid\" : 12 }\n", false, true, glabMR{"12", "merged", "feat", "", "", ""}},
		{`{"author":{"state":"active","id":3},"labels":["a","b"],"state":"opened","source_branch":"feat"}`, false, true, glabMR{"", "opened", "feat", "", "", ""}},
		{`{"title":"a \"quoted\", title}","source_branch":"x\"y,z","state":"opened"}`, false, true, glabMR{"", "opened", `x"y,z`, "", "", ""}},
		{`{"source_branch":"café\/\\ 😀","state":"opened"}`, false, true, glabMR{"", "opened", "café/\\ \U0001F600", "", "", ""}},
		{`{"draft":false,"merged_at":null,"x":-1.5e3,"state":"closed","source_branch":"b"}`, false, true, glabMR{"", "closed", "b", "", "", ""}},
		{`[{"iid":3,"source_branch":"a"},{"iid":4}]`, true, true, glabMR{"3", "", "a", "", "", ""}},
		{`{"source_branch":"hotfix/x","author":{"target_branch":"no"},"target_branch":"dev","state":"opened"}`, false, true, glabMR{"", "opened", "hotfix/x", "dev", "", ""}},
		{`{"target_branch":null}`, false, false, glabMR{}},
		{`[]`, true, false, glabMR{}},
		{` [ ] `, true, false, glabMR{}},
		{`{}`, false, true, glabMR{}},
		{``, false, false, glabMR{}},
		{`[{"iid":3}]`, false, false, glabMR{}},
		{`{"iid":3}`, true, false, glabMR{}},
		{`{"iid":3,}`, false, false, glabMR{}},
		{`{"iid":3}x`, false, false, glabMR{}},
		{`{"iid":"3"}`, false, false, glabMR{}},
		{`{"iid":3.5}`, false, false, glabMR{}},
		{`{"state":null}`, false, false, glabMR{}},
		{`{"x":tru,"state":"opened"}`, false, false, glabMR{}},
		{`{"x":[1,],"state":"opened"}`, false, false, glabMR{}},
		{`{"source_branch":"a` + "\n" + `b"}`, false, false, glabMR{}},
		{`{"source_branch":"a\qb"}`, false, false, glabMR{}},
		{`{"source_branch":"a\u00"}`, false, false, glabMR{}},
		{`{"source_branch":"a`, false, false, glabMR{}},
		{`{"x":` + strings.Repeat("[", 2000) + strings.Repeat("]", 2000) + `}`, false, false, glabMR{}},
		{`{"iid":9,"source_project_id":41,"target_project_id":7,"author":{"source_project_id":7},"source_branch":"main","target_branch":"dev"}`, false, true, glabMR{"9", "", "main", "dev", "41", "7"}},
		{`{"source_project_id":7,"target_project_id":7}`, false, true, glabMR{"", "", "", "", "7", "7"}},
		{`{"source_project_id":"41"}`, false, false, glabMR{}},
		{`{"source_project_id":-4}`, false, false, glabMR{}},
		{`{"target_project_id":null}`, false, false, glabMR{}},
		{`[{"iid":3,"source_project_id":41,"target_project_id":7},{"iid":4,"source_project_id":7,"target_project_id":7}]`, true, true, glabMR{"4", "", "", "", "7", "7"}},
		{`[{"iid":3,"source_project_id":41,"target_project_id":7}]`, true, false, glabMR{}},
	} {
		got, ok := readGlabMR(c.in, c.list)
		if ok != c.ok || got != c.want {
			t.Errorf("readGlabMR(%q, %v) = %+v, %v; want %+v, %v", c.in, c.list, got, ok, c.want, c.ok)
		}
	}
}

// A Fix that names an account key spells it the way 'account set' and the file take it. tokenFile came back in 3 notes after the key went lower case. The second form is pasteLine's, which these lines go through since 2026120313540462.
func TestFixKeysAreSetFields(t *testing.T) { // [df366]
	keyRE := regexp.MustCompile(`account set "\s*\+[^+]+\+\s*" (\w+)|account set", [^,()]+(?:\)\s*\+\s*" |, ")(\w+)`)
	seen := 0
	for _, f := range binarySources(t) {
		body, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range keyRE.FindAllStringSubmatch(string(body), -1) {
			seen++
			key := m[1] + m[2]
			if !slices.Contains(accountSetFields, key) {
				t.Errorf("%s: 'account set <name> %s' isn't a key 'account set' takes", f, key)
			}
		}
	}
	if seen == 0 {
		t.Fatal("no 'account set <name> <key>' literal found; the pattern no longer matches the source")
	}
}

// One grant per run: each host CLI gets its own variable in its own environment,
// the tools that run git get the helper's, and nothing goes into the process's own.
// gh's variable in git's environment went on to any Enterprise host through the
// helper 'gh auth setup-git' writes (2026112017135870).
func TestGrantGoesOnlyToItsTool(t *testing.T) { // [dfjxb]
	testGrant(t, "ghe.example.test", "tok_grant")
	grantFor("gh", "GH_ENTERPRISE_TOKEN=tok_grant")
	grantFor("glab", "GITLAB_TOKEN=tok_grant")
	grantFor("tea", "GITEA_TOKEN=tok_grant")
	own := map[string]string{"gh": "GH_ENTERPRISE_TOKEN", "glab": "GITLAB_TOKEN", "tea": "GITEA_TOKEN"}
	for _, tool := range []string{"git", "tig", "lazygit", "gh", "glab", "tea", "tea-cli", "/usr/bin/git", `C:\Git\cmd\GIT.EXE`, "ssh", "sh", "tput"} {
		key := toolKey(tool)
		for _, v := range []string{"GH_TOKEN", "GH_ENTERPRISE_TOKEN", "GITLAB_TOKEN", "GITEA_TOKEN", hostTokenVar} {
			want := own[key] == v || (v == hostTokenVar && gitRunners[key])
			if got := grantVar(tool, v) == "tok_grant"; got != want {
				t.Errorf("%s gets %s: %v, want %v", tool, v, got, want)
			}
		}
	}
	for _, kv := range os.Environ() {
		if strings.Contains(kv, "tok_grant") {
			t.Errorf("the grant is in the process's own environment: %s", kv)
		}
	}
}

// The spawn sites, run: git gets the helper's variable and none of gh's or glab's,
// also under remoteEnv, and gh gets its own.
func TestGrantReachesChildren(t *testing.T) { // [dfjxc]
	show := `echo "ghe=${GH_ENTERPRISE_TOKEN:-} gl=${GITLAB_TOKEN:-} host=${GITSBY_GRANT_TOKEN:-}"`
	fakeTool(t, "git", show)
	fakeTool(t, "gh", show)
	testGrant(t, "ghe.example.test", "tok_grant")
	grantFor("gh", "GH_ENTERPRISE_TOKEN=tok_grant")
	grantFor("glab", "GITLAB_TOKEN=tok_grant")
	if got := runOut("git"); got != "ghe= gl= host=tok_grant" {
		t.Errorf("git got %q", got)
	}
	cmd := toolCmd("git")
	cmd.Env = newApp(newPrinter()).remoteEnv()
	if out, _ := cmd.Output(); strings.TrimSpace(string(out)) != "ghe= gl= host=tok_grant" {
		t.Errorf("git under remoteEnv got %q", out)
	}
	if got := runOut("gh"); got != "ghe=tok_grant gl= host=tok_grant" {
		t.Errorf("gh got %q", got)
	}
	if got := probeGhLogin(context.Background(), toolEnv("gh")); got != "ghe=tok_grant gl= host=tok_grant" {
		t.Errorf("the gh login probe got %q", got)
	}
}

// credFill runs real git credential fill for host in env, with any -c pairs first, and returns the password line or nothing.
func credFill(t *testing.T, env []string, host string, cfg ...string) string {
	t.Helper()
	return credFillAs(t, env, "https", host, cfg...)
}

// credFillAs is credFill for a remote on protocol, as git asks for an http:// one.
func credFillAs(t *testing.T, env []string, protocol, host string, cfg ...string) string {
	t.Helper()
	var args []string
	for _, c := range cfg {
		args = append(args, "-c", c)
	}
	cmd := toolCmd("git", append(args, "credential", "fill")...)
	cmd.Env = append(env, "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "SSH_ASKPASS=")
	cmd.Stdin = strings.NewReader("protocol=" + protocol + "\nhost=" + host + "\n\n")
	out, err := cmd.Output()
	// No helper answering is a plain exit 128. A git that never started would read as that and pass every "gets nothing" case.
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatalf("git credential fill didn't run: %v", err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "password=") {
			return strings.TrimSpace(line)
		}
	}
	return ""
}

// credFixture sets up what a run with a grant for ghe.example.test leaves: a helper for another host in the global config and one in the caller's GIT_CONFIG_*, then gitsby's own pair, numbered on.
func credFixture(t *testing.T) {
	t.Helper()
	if _, err := toolPath("git"); err != nil {
		t.Skip("no git")
	}
	global := filepath.Join(t.TempDir(), "global")
	if err := os.WriteFile(global, []byte("[credential \"https://other.example.test\"]\n\thelper = \"!f(){ echo username=u; echo password=tok_global; }; f\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for k, v := range map[string]string{
		"GIT_CONFIG_KEY_0": helperKey("caller.example.test"), "GIT_CONFIG_VALUE_0": "!f(){ echo username=u; echo password=tok_caller; }; f",
		"GIT_CONFIG_KEY_1": helperKey("ghe.example.test"), "GIT_CONFIG_VALUE_1": "",
		"GIT_CONFIG_KEY_2": helperKey("ghe.example.test"), "GIT_CONFIG_VALUE_2": grantHelper,
		"GIT_CONFIG_COUNT": "3", userEnvVar: "acct",
	} {
		t.Setenv(k, v)
	}
	testGrant(t, "ghe.example.test", "tok_grant")
}

// A git that gh, glab or tea starts gets no helper but gitsby's, since gh's and glab's helpers answer any host with the tool's own variable, which that git keeps (2026120313535843). gh's own -c helper is read after the clear, so it still answers for its host. Any other git keeps every helper.
func TestHostCLIGitGetsOnlyOurHelper(t *testing.T) { // [dg4zs]
	credFixture(t)
	ghOwn := []string{helperKey("ghe.example.test") + "=", helperKey("ghe.example.test") + "=!f(){ echo username=u; echo password=tok_ghown; }; f"}
	for _, tool := range []string{"gh", "glab", "tea", "tea-cli"} {
		env := toolEnv(tool)
		for _, host := range []string{"other.example.test", "caller.example.test", "OTHER.example.test"} {
			if got := credFill(t, env, host); got != "" {
				t.Errorf("a git %s starts, asked for %s: %s", tool, host, got)
			}
		}
		if got := credFill(t, env, "ghe.example.test"); got != "password=tok_grant" {
			t.Errorf("a git %s starts, asked for the grant's host: %q, want gitsby's helper", tool, got)
		}
		if got := credFill(t, env, "ghe.example.test", ghOwn...); got != "password=tok_ghown" {
			t.Errorf("a git %s starts with its own -c helper: %q, want that helper's", tool, got)
		}
	}
	for _, tool := range []string{"git", "tig", "lazygit"} {
		env := toolEnv(tool)
		if got := credFill(t, env, "other.example.test"); got != "password=tok_global" {
			t.Errorf("%s asked for another host: %q, want the global helper's", tool, got)
		}
		if got := credFill(t, env, "caller.example.test"); got != "password=tok_caller" {
			t.Errorf("%s asked for the caller's host: %q, want the caller's helper", tool, got)
		}
		if got := credFill(t, env, "ghe.example.test"); got != "password=tok_grant" {
			t.Errorf("%s asked for the grant's host: %q", tool, got)
		}
	}
}

// envValue is the last value env gives key, as exec reads a repeated key.
func envValue(env []string, key string) string {
	value := ""
	for _, kv := range env {
		if k, v, _ := strings.Cut(kv, "="); k == key {
			value = v
		}
	}
	return value
}

// gh gets GH_PATH naming gitsby only for its commands that start a git with gh's helper, and only while the run holds a grant. Elsewhere gh runs GH_PATH as gh itself: auth setup-git writes it into the git config, and extensions and codespace run it (2026120317325583).
func TestGhPathOnlyForGitCommands(t *testing.T) { // [dg6n6]
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GH_PATH", "")
	testGrant(t, "ghe.example.test", "tok_grant")
	takes := [][]string{
		{"repo", "sync"}, {"repo", "clone", "o/r", "--", "--recurse-submodules"}, {"repo", "fork", "--clone"}, {"repo", "create", "x", "--source", ".", "--push"}, {"repo", "new"},
		{"pr", "checkout", "1"}, {"pr", "co", "1"}, {"pr", "create"}, {"pr", "new"}, {"pr", "merge", "1"}, {"pr", "-R", "o/r", "checkout", "1"}, {"pr", "--repo=o/r", "checkout", "1"},
		{"issue", "develop", "1", "--checkout"}, {"gist", "clone", "abc"}, {"extension", "install", "o/gh-x"}, {"ext", "upgrade", "--all"}, {"extensions", "upgrade", "x"}, {"skill", "publish"}, {"skills", "publish"},
	}
	for _, args := range takes {
		if got := envValue(toolEnv("gh", args...), "GH_PATH"); got != self {
			t.Errorf("gh %v: GH_PATH %q, want %q", args, got, self)
		}
	}
	leaves := [][]string{
		nil, {"auth", "setup-git"}, {"auth", "login"}, {"auth", "git-credential", "get"}, {"api", "user"}, {"repo", "view"}, {"pr", "list"}, {"co", "1"}, {"x", "repo", "sync"},
		{"extension", "exec", "x"}, {"codespace", "ssh"}, {"skill", "install", "o/r"}, {"repo", "--", "sync"}, {"-R", "repo", "sync"},
	}
	for _, args := range leaves {
		if got := envValue(toolEnv("gh", args...), "GH_PATH"); got != "" {
			t.Errorf("gh %v: GH_PATH %q, want none", args, got)
		}
	}
	for _, tool := range []string{"git", "glab", "tea"} {
		if got := envValue(toolEnv(tool, "repo", "clone", "o/r"), "GH_PATH"); got != "" {
			t.Errorf("%s repo clone: GH_PATH %q, want none", tool, got)
		}
	}
	// Every spawn but the handover goes through named, which reads the command's own args.
	if got := envValue(toolCmd("gh", "repo", "sync").Env, "GH_PATH"); got != self {
		t.Errorf("toolCmd gh repo sync: GH_PATH %q, want %q", got, self)
	}
	setGrant("", "")
	if got := envValue(toolEnv("gh", "repo", "sync"), "GH_PATH"); got != "" {
		t.Errorf("with no grant, gh repo sync: GH_PATH %q, want none, so gh's own helper answers as under plain gh", got)
	}
}

// gh 2.96's fetch, pull and push pass its helper with no host, read after every clear gitsby gives, and gh answers it for any host with GH_ENTERPRISE_TOKEN (2026120317325583). With the GH_PATH gitsby gives, that helper is gitsby, which answers only the grant's host. The pairs are the ones gh's AuthenticatedCommand builds, run through real git.
func TestGhFetchHelperAnswersOnlyTheGrantHost(t *testing.T) { // [dg6n7]
	credFixture(t)
	t.Setenv("GH_PATH", "")
	env := toolEnv("gh", "repo", "sync")
	ghPath := envValue(env, "GH_PATH")
	if ghPath == "" {
		t.Fatal("gh repo sync got no GH_PATH")
	}
	ghPairs := []string{"credential.helper=", fmt.Sprintf("credential.helper=!%q auth git-credential", ghPath)}
	for _, host := range []string{"other.example.test", "OTHER.example.test", "caller.example.test", "ghe.example.test.evil.test"} {
		if got := credFill(t, env, host, ghPairs...); got != "" {
			t.Errorf("gh's fetch helper, asked for %s: %s", host, got)
		}
	}
	for _, host := range []string{"ghe.example.test", "GHE.example.test"} {
		if got := credFill(t, env, host, ghPairs...); got != "password=tok_grant" {
			t.Errorf("gh's fetch helper, asked for the grant's host %s: %q, want the grant's token", host, got)
		}
	}
}

// ghCredential takes only gh's helper call, and only when GH_PATH names this binary, which a gitsby run sets for gh alone. gitsby has no auth command, so the call can't be one of its own.
func TestGhCredentialTakesOnlyItsCall(t *testing.T) { // [dg6n8]
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(grantHostVar, "ghe.example.test")
	t.Setenv(hostTokenVar, "tok_grant")
	t.Setenv(userEnvVar, "acct")
	ask := func(argv ...string) (bool, string) {
		var out strings.Builder
		took := ghCredential(argv, strings.NewReader("protocol=https\nhost=GHE.example.test\nusername=acct\npassword=tok_grant\n\n"), &out)
		return took, out.String()
	}
	t.Setenv("GH_PATH", self)
	if took, out := ask("auth", "git-credential", "get"); !took || out != "username=acct\npassword=tok_grant\n" {
		t.Errorf("get for the grant's host: %v %q", took, out)
	}
	for _, op := range []string{"store", "erase", "bogus"} {
		if took, out := ask("auth", "git-credential", op); !took || out != "" {
			t.Errorf("%s: %v %q, want taken and nothing written", op, took, out)
		}
	}
	for _, argv := range [][]string{{"auth", "git-credential"}, {"auth", "token"}, {"auth", "git-credential", "get", "x"}, {"git-credential", "get"}} {
		if took, _ := ask(argv...); took {
			t.Errorf("%v taken", argv)
		}
	}
	other := filepath.Join(t.TempDir(), "gh")
	if err := os.WriteFile(other, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, ghPath := range []string{"", other, "gh"} {
		t.Setenv("GH_PATH", ghPath)
		if took, _ := ask("auth", "git-credential", "get"); took {
			t.Errorf("taken with GH_PATH %q", ghPath)
		}
	}
}

// gh's fetch helper has no host or scheme in its key, so git asks it for an http:// remote too, and the grant's token went out in cleartext. gh's own helper answers only https, as gitsby's own helper does through its key (2026120419500452).
func TestGhCredentialOnlyHTTPS(t *testing.T) { // [dg6p9]
	credFixture(t)
	t.Setenv("GH_PATH", "")
	env := toolEnv("gh", "repo", "sync")
	ghPairs := []string{"credential.helper=", fmt.Sprintf("credential.helper=!%q auth git-credential", envValue(env, "GH_PATH"))}
	for _, protocol := range []string{"http", "HTTPS", "ssh", "https "} {
		if got := credFillAs(t, env, protocol, "ghe.example.test", ghPairs...); got != "" {
			t.Errorf("gh's fetch helper, asked for the grant's host over %q: %s", protocol, got)
		}
	}
	if got := credFillAs(t, env, "https", "ghe.example.test", ghPairs...); got != "password=tok_grant" {
		t.Errorf("gh's fetch helper, asked for the grant's host over https: %q, want the grant's token", got)
	}
	// git always sends a protocol. One that's missing, or comes after the host, is read the same way gh reads it.
	t.Setenv("GH_PATH", envValue(env, "GH_PATH"))
	t.Setenv(grantHostVar, "ghe.example.test")
	t.Setenv(hostTokenVar, "tok_grant")
	for _, req := range []string{"host=ghe.example.test\n\n", "protocol=http\nhost=ghe.example.test\n\n", "host=ghe.example.test\nprotocol=http\n\n", "protocol=https\nprotocol=http\nhost=ghe.example.test\n\n"} {
		var out strings.Builder
		if took := ghCredential([]string{"auth", "git-credential", "get"}, strings.NewReader(req), &out); !took || out.String() != "" {
			t.Errorf("%q: %v %q, want taken and nothing written", req, took, out.String())
		}
	}
	var out strings.Builder
	if ghCredential([]string{"auth", "git-credential", "get"}, strings.NewReader("host=ghe.example.test\nprotocol=https\n\n"), &out); out.String() == "" {
		t.Error("https after the host: nothing written")
	}
}

// gh 2.96 starts GH_PATH as 'send-telemetry' at exit, payload on stdin, while telemetry is on. Under the GH_PATH gitsby gives, it goes on to the real gh, as under plain gh (2026120317325583).
func TestGhTelemetryGoesToGh(t *testing.T) { // [dg6n9]
	if runtime.GOOS == "windows" {
		t.Skip("the fake gh is a shell script")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	got := filepath.Join(dir, "got")
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\n{ echo \"$*\"; /bin/cat; } > '"+got+"'\nexit 3\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("GH_PATH", "")
	if _, took := ghTelemetry([]string{"send-telemetry"}, strings.NewReader("{}")); took {
		t.Error("taken with no GH_PATH")
	}
	t.Setenv("GH_PATH", self)
	if _, took := ghTelemetry([]string{"send-telemetry", "x"}, strings.NewReader("{}")); took {
		t.Error("send-telemetry x taken")
	}
	code, took := ghTelemetry([]string{"send-telemetry"}, strings.NewReader(`{"events":[]}`))
	if !took || code != 3 {
		t.Errorf("send-telemetry: took %v, exit %d, want gh's 3", took, code)
	}
	if b, _ := os.ReadFile(got); string(b) != "send-telemetry\n{\"events\":[]}" {
		t.Errorf("gh got %q", b)
	}
}

// A gitsby run started under another one inherits the outer run's helper line and token, and its own grant for another host gave the outer host its token (2026120313535864). The helper answers only for the host that comes with the token.
func TestNestedRunHelperKeepsItsHost(t *testing.T) { // [dg4zt]
	credFixture(t)
	t.Setenv("GIT_CONFIG_KEY_3", helperKey("outer.example.test"))
	t.Setenv("GIT_CONFIG_VALUE_3", grantHelper)
	t.Setenv("GIT_CONFIG_COUNT", "4")
	t.Setenv(hostTokenVar, "tok_outer")
	t.Setenv(grantHostVar, "outer.example.test")
	for _, tool := range []string{"git", "gh", "glab"} {
		if got := credFill(t, toolEnv(tool), "outer.example.test"); got != "" {
			t.Errorf("%s in the inner run, asked for the outer run's host: %s", tool, got)
		}
		if got := credFill(t, toolEnv(tool), "GHE.example.test"); got != "password=tok_grant" {
			t.Errorf("%s in the inner run, asked for its own host: %q", tool, got)
		}
	}
	setGrant("", "")
	if got := credFill(t, os.Environ(), "outer.example.test"); got != "password=tok_outer" {
		t.Errorf("with no grant of its own, the outer run's helper gave %q, want the outer token", got)
	}
}

// paramsFromGit is GIT_CONFIG_PARAMETERS as real git writes it for these -c pairs, or a --config-env given whole, as a git alias or hook above gitsby would leave it.
func paramsFromGit(t *testing.T, pairs ...string) string {
	t.Helper()
	args := []string{"-c", "alias.penv=!printenv GIT_CONFIG_PARAMETERS"}
	for _, p := range pairs {
		if strings.HasPrefix(p, "--") {
			args = append(args, p)
		} else {
			args = append(args, "-c", p)
		}
	}
	out, err := toolCmd("git", append(args, "penv")...).Output()
	if err != nil {
		t.Fatalf("git alias didn't run: %v", err)
	}
	return strings.TrimSuffix(string(out), "\n")
}

// credApprove runs real git credential approve for host in env, as git does after a login works, so every helper in the list is asked to store it.
func credApprove(t *testing.T, env []string, host, password string) {
	t.Helper()
	cmd := toolCmd("git", "credential", "approve")
	cmd.Env = append(env, "GIT_TERMINAL_PROMPT=0")
	cmd.Stdin = strings.NewReader("protocol=https\nhost=" + host + "\nusername=acct\npassword=" + password + "\n\n")
	if err := cmd.Run(); err != nil {
		t.Fatalf("git credential approve: %v", err)
	}
}

// A git above gitsby that was given -c credential.helper, such as one running an alias or a hook, leaves it in GIT_CONFIG_PARAMETERS. git reads that after every GIT_CONFIG_COUNT key, so the helper outlasted both clears: it answered any host for a git gh, glab or tea starts, and was asked to store the grant's token (2026120317325559).
func TestCallerParamsHelperCleared(t *testing.T) { // [dg69z]
	credFixture(t)
	stored := filepath.Join(t.TempDir(), "stored")
	// A quote and a '!' in the value, which git closes out of the quoting.
	// A key with no value, which git writes with no '=', ahead of the helper.
	// Changed for 2026120420180277: the pairs given before the helper, paramsFromGit's alias and core.abbrev, move with it to keep the pairs' order, so only the pair with no value is left. It was paramsFromGit(t, "advice.detachedHead", "core.abbrev=12").
	// Changed for 2026120420452589: a pair with no value given before the helper moves too, as true, so nothing is left. It was the pair as written, paramsFromGit(t, "advice.detachedHead") from its last space.
	want := ""
	params := paramsFromGit(t, "advice.detachedHead", "core.abbrev=12", `credential.helper=!f(){ case $1 in get) echo username=u; echo password=tok_params ;; store) cat >> "`+stored+`" ;; esac; echo "'" > /dev/null; }; f`)
	t.Setenv("GIT_CONFIG_PARAMETERS", params)
	for _, k := range []string{"GIT_CONFIG_KEY_3", "GIT_CONFIG_VALUE_3", "GIT_CONFIG_KEY_4", "GIT_CONFIG_VALUE_4"} {
		t.Setenv(k, "")
	}
	// helperOnlyOurs moves the caller's helper itself, so a git gh starts doesn't lean on setConfigKeys having run.
	if got := credFill(t, toolEnv("gh"), "third.example.test"); got != "" {
		t.Errorf("a git gh starts, before setConfigKeys, asked for another host: %s", got)
	}
	if err := setConfigKeys(nil, "ghe.example.test"); err != nil {
		t.Fatal(err)
	}
	// Rewritten for 2026120415311022: the caller's helper moves to the count keys and gitsby adds nothing to GIT_CONFIG_PARAMETERS, so a nested older build can still put its own helper last. It checked that the caller's pairs came first there, then gitsby's:
	// if !strings.HasPrefix(os.Getenv("GIT_CONFIG_PARAMETERS"), params+" ") {
	if os.Getenv("GIT_CONFIG_PARAMETERS") != want {
		t.Errorf("left in the -c pairs: %q, want %q", os.Getenv("GIT_CONFIG_PARAMETERS"), want)
	}
	ghOwn := []string{helperKey("ghe.example.test") + "=", helperKey("ghe.example.test") + "=!f(){ echo username=u; echo password=tok_ghown; }; f"}
	for _, tool := range []string{"gh", "glab", "tea"} {
		env := toolEnv(tool)
		if got := credFill(t, env, "third.example.test"); got != "" {
			t.Errorf("a git %s starts, asked for another host: %s", tool, got)
		}
		if got := credFill(t, env, "ghe.example.test"); got != "password=tok_grant" {
			t.Errorf("a git %s starts, asked for the grant's host: %q", tool, got)
		}
		if got := credFill(t, env, "ghe.example.test", ghOwn...); got != "password=tok_ghown" {
			t.Errorf("a git %s starts with its own -c helper: %q, want that helper's", tool, got)
		}
		credApprove(t, env, "ghe.example.test", "tok_grant")
	}
	for _, tool := range []string{"git", "tig", "lazygit"} {
		env := toolEnv(tool)
		if got := credFill(t, env, "third.example.test"); got != "password=tok_params" {
			t.Errorf("%s asked for another host: %q, want the caller's -c helper", tool, got)
		}
		if got := credFill(t, env, "ghe.example.test"); got != "password=tok_grant" {
			t.Errorf("%s asked for the grant's host: %q", tool, got)
		}
		credApprove(t, env, "ghe.example.test", "tok_grant")
	}
	if b, err := os.ReadFile(stored); err == nil {
		t.Errorf("the caller's -c helper was asked to store the grant's token: %q", b)
	}
	// Commented out for 2026120415311022: gitsby no longer writes GIT_CONFIG_PARAMETERS, only takes pairs out of it, and TestCallerParamsHelpersMoved reads both forms back through real git.
	// // Both quoting forms read back through real git: a key holding '=' takes the newer one.
	// odd := "credential.https://a=b.example.test.helper"
	// t.Setenv("GIT_CONFIG_PARAMETERS", configParamsAfter(odd, `x'!y`, "core.abbrev", `9'!`))
	// for key, want := range map[string]string{odd: `x'!y`, "core.abbrev": `9'!`} {
	// 	if got, err := toolCmd("git", "config", "--get", key).Output(); err != nil || strings.TrimSpace(string(got)) != want {
	// 		t.Errorf("git read %s back as %q (%v), want %q", key, got, err, want)
	// 	}
	// }
}

// The caller's helpers move from GIT_CONFIG_PARAMETERS to the count keys and the rest keep their bytes, read back through real git in both quoting forms: the older 'key=value' and 'key'='value', which git writes for a key holding '=' (2026120415311022).
func TestCallerParamsHelpersMoved(t *testing.T) { // [dg6m3]
	credFixture(t)
	odd := "credential.https://a=b.example.test.helper"
	t.Setenv("ODD_VALUE", `x'!y`)
	newer := paramsFromGit(t, "core.abbrev=12", "--config-env="+odd+"=ODD_VALUE", "Credential.Helper=one", "advice.detachedHead", "credential.https://c.example.test.HELPER=two'!", `user.name=a'b`)
	older := `'credential.helper=one' 'core.abbrev=9'\''!' ` + "\t" + `'credential.https://c.example.test.helper=two'`
	// Changed for 2026120420180277: the pairs before the last helper move with it, in order, so paramsFromGit's alias and core.abbrev move too, and core.abbrev is no longer kept. They were moved {"x'!y", "one", "two'!"}, kept {"core.abbrev=12", ...}, and moved {"one", "two"}, kept {"core.abbrev=9'!"}.
	for _, c := range []struct {
		params               string
		moved, helpers, kept []string
	}{
		// Changed for 2026120420452589: advice.detachedHead, given no value before the last helper, moves as true. It was kept, and not among the moved values.
		{newer, []string{"!printenv GIT_CONFIG_PARAMETERS", "12", "x'!y", "one", "true", "two'!"}, []string{"x'!y", "one", "two'!"}, []string{"user.name=a'b"}},
		{older, []string{"one", "9'!", "two"}, []string{"one", "two"}, nil},
		{`'credential.helper=one'`, []string{"one"}, []string{"one"}, nil},
	} {
		t.Setenv("GIT_CONFIG_PARAMETERS", c.params)
		t.Setenv("GIT_CONFIG_COUNT", "3")
		if err := setConfigKeys(nil, "ghe.example.test"); err != nil {
			t.Fatal(err)
		}
		var got []string
		for i := 3; i < 3+len(c.moved); i++ {
			got = append(got, os.Getenv("GIT_CONFIG_VALUE_"+strconv.Itoa(i)))
		}
		if !slices.Equal(got, c.moved) || os.Getenv("GIT_CONFIG_COUNT") != strconv.Itoa(3+len(c.moved)+2) {
			t.Errorf("%q: moved %q, count %s, want %q", c.params, got, os.Getenv("GIT_CONFIG_COUNT"), c.moved)
		}
		// Both read as "command", so the -c pairs alone are read with the count keys taken out.
		var left, helpers []string
		for _, count := range []bool{false, true} {
			cmd := toolCmd("git", "config", "--list", "--show-scope", "-z")
			if !count {
				cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "GIT_CONFIG_COUNT=") })
			}
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("%q: git couldn't read what's left: %v (%q)", c.params, err, os.Getenv("GIT_CONFIG_PARAMETERS"))
			}
			// scope NUL key LF value NUL, with no LF for a key given no value, so a key may hold '='.
			f := strings.Split(string(out), "\x00")
			for i := 0; i+1 < len(f); i += 2 {
				if f[i] != "command" {
					continue
				}
				k, v, hasValue := strings.Cut(f[i+1], "\n")
				switch {
				case !count && hasValue:
					left = append(left, k+"="+v)
				case !count:
					left = append(left, k)
				case isHelperKey(k):
					helpers = append(helpers, v)
				}
			}
		}
		for _, k := range c.kept {
			if !slices.Contains(left, k) {
				t.Errorf("%q: git lost %q from the -c pairs: %q", c.params, k, left)
			}
		}
		for _, l := range left {
			if strings.HasPrefix(strings.ToLower(l), "credential.") {
				t.Errorf("%q: a helper is left in the -c pairs: %q", c.params, l)
			}
		}
		// Then gitsby's clear and its own.
		if want := append(slices.Clone(c.helpers), "", grantHelper); len(helpers) < len(want) || !slices.Equal(helpers[len(helpers)-len(want):], want) {
			t.Errorf("%q: git's helper list ends %q, want %q", c.params, helpers, want)
		}
	}
	// A pair git can't read, or a helper with no value, which git refuses, leaves the pairs alone.
	for _, bad := range []string{`'credential.helper=x`, `'credential.helper=x'y`, `'credential.helper'`, `'credential.helper'=`} {
		if moved, rest := paramsWithoutHelpers(bad); moved != nil || rest != bad {
			t.Errorf("%q: moved %q, left %q", bad, moved, rest)
		}
	}
}

// A caller's -c include.path or includeIf.<cond>.path brings in a file's helper where the pair sits, and git reads GIT_CONFIG_PARAMETERS after every clear gitsby adds by count. So that helper was asked to store the grant's token (2026120419500469). Those pairs move ahead of the clear with the helpers.
func TestCallerParamsIncludeMoved(t *testing.T) { // [dg6pa]
	dir := t.TempDir()
	stored := filepath.ToSlash(filepath.Join(dir, "stored"))
	inc := filepath.ToSlash(filepath.Join(dir, "inc.cfg"))
	helper := `!f(){ case $1 in get) echo username=u; echo password=tok_inc ;; store) cat >> '` + stored + `' ;; esac; }; f`
	if err := os.WriteFile(inc, []byte("[credential]\n\thelper = \""+strings.ReplaceAll(helper, `"`, `\"`)+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	remote := "remote.x.url=https://a.example.test/r"
	for _, pairs := range [][]string{
		{"core.abbrev=12", "include.path=" + inc},
		{"core.abbrev=12", "Include.PATH=" + inc},
		{remote, "includeIf.hasconfig:remote.*.url:https://a.example.test/**.path=" + inc},
		{"INCLUDEIF.hasconfig:remote.*.url:https://a.example.test/**.Path=" + inc, remote},
	} {
		credFixture(t)
		_ = os.Remove(stored)
		t.Setenv("GIT_CONFIG_PARAMETERS", "")
		t.Setenv("GIT_CONFIG_PARAMETERS", paramsFromGit(t, pairs...))
		if got := credFill(t, toolEnv("gh"), "third.example.test"); got != "" {
			t.Errorf("%q: a git gh starts, before setConfigKeys, asked for another host: %s", pairs, got)
		}
		if err := setConfigKeys(nil, "ghe.example.test"); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.ToLower(os.Getenv("GIT_CONFIG_PARAMETERS")), "include") {
			t.Errorf("%q: the include is left in the -c pairs: %q", pairs, os.Getenv("GIT_CONFIG_PARAMETERS"))
		}
		for _, tool := range []string{"git", "gh", "glab"} {
			env := toolEnv(tool)
			if got := credFill(t, env, "ghe.example.test"); got != "password=tok_grant" {
				t.Errorf("%q: %s asked for the grant's host: %q", pairs, tool, got)
			}
			credApprove(t, env, "ghe.example.test", "tok_grant")
		}
		// Moved, not dropped: under raw git it still answers another host, as a caller's helper does.
		if got := credFill(t, toolEnv("git"), "third.example.test"); got != "password=tok_inc" {
			t.Errorf("%q: git asked for another host: %q, want the included helper's", pairs, got)
		}
		if got := credFill(t, toolEnv("gh"), "third.example.test"); got != "" {
			t.Errorf("%q: a git gh starts, asked for another host: %s", pairs, got)
		}
		if b, err := os.ReadFile(stored); err == nil {
			t.Errorf("%q: the included helper was asked to store the grant's token: %q", pairs, b)
		}
	}
	// git follows only include.path and includeIf.<cond>.path, so the rest keep their place.
	for _, kept := range []string{"'include.x.path=/y'", "'includeIf.path=/y'", "'include.path'", "'core.include=/y'"} {
		if moved, rest := paramsWithoutHelpers(kept); moved != nil || rest != kept {
			t.Errorf("%q: moved %q, left %q", kept, moved, rest)
		}
	}
}

// A key in the older 'key=value' form is trimmed as git reads it, but a count key isn't, so a padded helper key moved as written failed every git with "invalid key" (2026120419500486).
func TestCallerParamsOlderFormKeyTrimmed(t *testing.T) { // [dg6pb]
	credFixture(t)
	stored := filepath.ToSlash(filepath.Join(t.TempDir(), "stored"))
	t.Setenv("GIT_CONFIG_PARAMETERS", "'credential.helper =!f(){ case $1 in get) echo username=u; echo password=tok_params ;; store) cat >> "+stored+" ;; esac; }; f' '\tcredential.https://c.example.test.helper\r=two' ' core.abbrev = 12'")
	if err := setConfigKeys(nil, "ghe.example.test"); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("GIT_CONFIG_PARAMETERS"); got != "' core.abbrev = 12'" {
		t.Errorf("left in the -c pairs: %q, want the padded helpers moved", got)
	}
	cmd := toolCmd("git", "config", "--get", "core.abbrev")
	if out, err := cmd.CombinedOutput(); err != nil || string(out) != " 12\n" {
		t.Fatalf("git with the moved keys: %v %q", err, out)
	}
	if got := credFill(t, toolEnv("git"), "ghe.example.test"); got != "password=tok_grant" {
		t.Errorf("git asked for the grant's host: %q", got)
	}
	if got := credFill(t, toolEnv("git"), "third.example.test"); got != "password=tok_params" {
		t.Errorf("git asked for another host: %q, want the caller's helper", got)
	}
	credApprove(t, toolEnv("git"), "ghe.example.test", "tok_grant")
	if b, err := os.ReadFile(stored); err == nil {
		t.Errorf("the caller's padded helper was asked to store the grant's token: %q", b)
	}
	// git's spaces are these 4 alone, so a vertical tab is neither trimmed nor a gap between pairs, and git refuses it.
	for _, bad := range []string{"'credential.helper\v=x'", "'core.abbrev=12'\v'credential.helper=x'"} {
		if moved, rest := paramsWithoutHelpers(bad); moved != nil || rest != bad {
			t.Errorf("%q: moved %q, left %q", bad, moved, rest)
		}
	}
}

// A build from before 2026120313535864 sets GITSBY_HOST_TOKEN with no host beside it. Nested under this run, it left this run's host check standing and swapped the token under it. Above this run, its helper line read this run's token (2026120317325610).
func TestOlderBuildNestedKeepsTokens(t *testing.T) { // [dg6a0]
	credFixture(t)
	// v3.0.0-beta.1's helper, as it put it under its host's key.
	older := `!f(){ test "$1" = get && { echo "username=${GITSBY_HOST_USER}"; echo "password=${GITSBY_HOST_TOKEN}"; }; }; f`
	inner := append(toolEnv("git"), "GITSBY_HOST_TOKEN=tok_older",
		"GIT_CONFIG_KEY_3="+helperKey("older.example.test"), "GIT_CONFIG_VALUE_3=",
		"GIT_CONFIG_KEY_4="+helperKey("older.example.test"), "GIT_CONFIG_VALUE_4="+older, "GIT_CONFIG_COUNT=5")
	if got := credFill(t, inner, "ghe.example.test"); got != "password=tok_grant" {
		t.Errorf("an older build nested in this run, asked for this run's host: %q, want this run's token", got)
	}
	if got := credFill(t, inner, "older.example.test"); got != "password=tok_older" {
		t.Errorf("an older build nested in this run, asked for its own host: %q", got)
	}
	t.Setenv("GITSBY_HOST_TOKEN", "tok_outer")
	t.Setenv("GIT_CONFIG_KEY_0", helperKey("outer.example.test"))
	t.Setenv("GIT_CONFIG_VALUE_0", older)
	// gh's and glab's gits get no helper but gitsby's, so nothing there.
	for _, tool := range []string{"git", "gh", "glab"} {
		if got := credFill(t, toolEnv(tool), "outer.example.test"); got == "password=tok_grant" || (tool == "git" && got != "password=tok_outer") {
			t.Errorf("%s under an older build's run, asked for that run's host: %q, want its own token", tool, got)
		}
	}
}

// Under a git given -c pairs, this run put its clear and helper in GIT_CONFIG_PARAMETERS, which git reads after every GIT_CONFIG_COUNT key. A build up to v3.0.0-beta.1, nested in this run for the same host, adds its own only by count, so git asked this run's helper and the inner run got the outer account's token (2026120415311022).
func TestOlderBuildNestedUnderCallerParams(t *testing.T) { // [dg6m2]
	beta1 := `!f(){ test "$1" = get && { echo "username=${GITSBY_HOST_USER}"; echo "password=${GITSBY_HOST_TOKEN}"; }; }; f`
	// The build before 2026120317325610: the host check, the token under the older name.
	hostChecked := strings.Replace(grantHelper, "${"+hostTokenVar+"}", "${GITSBY_HOST_TOKEN}", 1)
	callerHelper := `credential.helper=!f(){ test "$1" = get && { echo username=u; echo password=tok_params; }; }; f`
	for _, pairs := range [][]string{{"core.abbrev=12"}, {"core.abbrev=12", callerHelper}} {
		credFixture(t)
		t.Setenv("GIT_CONFIG_PARAMETERS", paramsFromGit(t, pairs...))
		if err := setConfigKeys(nil, "ghe.example.test"); err != nil {
			t.Fatal(err)
		}
		n, _ := strconv.Atoi(os.Getenv("GIT_CONFIG_COUNT"))
		for _, older := range []string{beta1, hostChecked} {
			i, j := strconv.Itoa(n), strconv.Itoa(n+1)
			inner := append(toolEnv("git"), "GITSBY_HOST_TOKEN=tok_inner",
				"GIT_CONFIG_KEY_"+i+"="+helperKey("ghe.example.test"), "GIT_CONFIG_VALUE_"+i+"=",
				"GIT_CONFIG_KEY_"+j+"="+helperKey("ghe.example.test"), "GIT_CONFIG_VALUE_"+j+"="+older, "GIT_CONFIG_COUNT="+strconv.Itoa(n+2))
			if got := credFill(t, inner, "ghe.example.test"); got != "password=tok_inner" {
				t.Errorf("-c %q: an older build nested for the same host got %q, want its own token", pairs, got)
			}
		}
		if got := credFill(t, toolEnv("git"), "ghe.example.test"); got != "password=tok_grant" {
			t.Errorf("-c %q: this run's git asked for its host: %q", pairs, got)
		}
	}
}

// Moving only the caller's helpers and includes to the count keys had git read an included file ahead of the caller's other -c pairs, and ahead of gitsby's user.name and user.email, so a pair given before the include won over the file's key (2026120420180277). Every key reads the same before and after the move, gitsby's identity keys by count ahead of it, for random lists of -c pairs.
func TestCallerParamsKeepTheirOrder(t *testing.T) { // [dg6q7]
	dir := t.TempDir()
	inc := filepath.ToSlash(filepath.Join(dir, "inc.cfg"))
	inc2 := filepath.ToSlash(filepath.Join(dir, "inc2.cfg"))
	for f, body := range map[string]string{inc: "[core]\n\tabbrev = 12\n[user]\n\temail = inc@example.test\n", inc2: "[core]\n\tabbrev = 14\n[credential]\n\thelper = inc2\n"} {
		if err := os.WriteFile(f, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pool := []string{"core.abbrev=7", "core.abbrev=9", "include.path=" + inc, "include.path=" + inc2, "user.email=c@example.test", "user.name=Caller", "credential.helper=one", "advice.detachedHead"}
	// The 2 from the item first, then random lists from the pool.
	lists := [][]string{{"core.abbrev=7", "include.path=" + inc}, {"include.path=" + inc}}
	r := rand.New(rand.NewPCG(2026120420180277, 1))
	for range 30 {
		l := slices.Clone(pool)
		r.Shuffle(len(l), func(i, j int) { l[i], l[j] = l[j], l[i] })
		lists = append(lists, l[:2+r.IntN(len(l)-1)])
	}
	keys := []string{"core.abbrev", "user.email", "user.name", "advice.detachedhead"}
	read := func(key string) string {
		args := []string{"config", "--get-all", key}
		// Changed for 2026120420452589: a pair with no value moves as true, which reads the same only as a boolean. It was read as text, with no --type.
		if key == "advice.detachedhead" {
			args = append(args, "--type=bool")
		}
		out, err := toolCmd("git", args...).Output()
		if err != nil && len(out) != 0 {
			t.Fatalf("git config --get-all %s: %v", key, err)
		}
		return string(out)
	}
	movedSome := 0
	for _, pairs := range lists {
		credFixture(t)
		// git -c adds to what it inherits.
		t.Setenv("GIT_CONFIG_PARAMETERS", "")
		t.Setenv("GIT_CONFIG_PARAMETERS", paramsFromGit(t, pairs...))
		// As selectAccount lays them, ahead of the moved pairs. Changed for 2026120420452589 from gitConfigEnv, which setConfigKeys replaced.
		if err := setConfigKeys([][2]string{{"user.name", "Acct"}, {"user.email", "acct@example.test"}}, ""); err != nil {
			t.Fatal(err)
		}
		var before []string
		for _, k := range keys {
			before = append(before, read(k))
		}
		params := os.Getenv("GIT_CONFIG_PARAMETERS")
		if err := setConfigKeys(nil, "ghe.example.test"); err != nil {
			t.Fatal(err)
		}
		if os.Getenv("GIT_CONFIG_PARAMETERS") != params {
			movedSome++
		}
		for i, k := range keys {
			if got := read(k); got != before[i] {
				t.Errorf("-c %q: git reads %s as %q, want %q as before the move", pairs, k, got, before[i])
			}
		}
		if got := credFill(t, toolEnv("git"), "ghe.example.test"); got != "password=tok_grant" {
			t.Errorf("-c %q: git asked for the grant's host: %q", pairs, got)
		}
	}
	// The random lists still hold a helper or include, or nothing moves and nothing is checked.
	if movedSome < len(lists)/2 {
		t.Errorf("only %d of %d lists moved a pair", movedSome, len(lists))
	}
}

// testMainVar has TestMain run gitsby's main rather than the tests.
const testMainVar = "GITSBY_TEST_MAIN"

// Every key a git under gitsby reads has the value plain git gives for the caller's -c pairs, under 1 run and under 2 nested runs for 2 accounts on one host, with random -c lists at both gits above them: pairs with no value, both forms of one key, helpers and includes anywhere, and the caller's own count keys. Only each run's identity, clear and helper come on top, and a pair with no value may read as true. The caller's pairs win over every run's identity, and only the innermost run's helper sees a grant. A pair with no value left in GIT_CONFIG_PARAMETERS was read after the moved ones (2026120420452589), and a nested run added its identity after the outer run's moved pairs (2026120420452606).
func TestNestedRunsReadCallerPairsAsGit(t *testing.T) { // [dg6r8]
	if runtime.GOOS == "windows" {
		t.Skip("the alias scripts are sh")
	}
	if _, err := toolPath("git"); err != nil {
		t.Skip("no git")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r := t.TempDir()
	for _, d := range []string{"home", "bin", "a/proj", "b/proj", "c/proj", "out"} {
		if err := os.MkdirAll(filepath.Join(r, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	stored := filepath.Join(r, "out", "stored")
	store := `!f(){ test "$1" = store && cat >> '` + stored + `'; true; }; f`
	inc0, inc1, inc2 := filepath.Join(r, "inc0.cfg"), filepath.Join(r, "inc1.cfg"), filepath.Join(r, "inc2.cfg")
	files := map[string]string{
		filepath.Join(r, "home", ".gitconfig"): "",
		filepath.Join(r, "home", "a.tok"):      "tok_a\n",
		filepath.Join(r, "home", "b.tok"):      "tok_b\n",
		inc0:                                   "",
		inc1:                                   "[core]\n\tabbrev = 12\n[user]\n\temail = inc@inc.test\n",
		inc2:                                   "[core]\n\tquotepath = false\n[credential]\n\thelper = \"" + strings.ReplaceAll(store, `"`, `\"`) + "\"\n",
		filepath.Join(r, "cfg.shcl"): fmt.Sprintf("account: na\n\tpath: %s\n\thost: gitea.nest.test\n\tuser: ua\n\ttokenfile: %s\n\temail: a@acct.test\n\tname: Acct A\n\naccount: nb\n\tpath: %s\n\thost: gitea.nest.test\n\tuser: ub\n\ttokenfile: %s\n\temail: b@acct.test\n\tname: Acct B\n\naccount: nc\n\tpath: %s\n\thost: gitea.nest.test\n\tuser: uc\n\temail: c@acct.test\n\tname: Acct C\n",
			filepath.Join(r, "a"), filepath.Join(r, "home", "a.tok"), filepath.Join(r, "b"), filepath.Join(r, "home", "b.tok"), filepath.Join(r, "c")),
		// Plain git runs the same chain with each gitsby taken out.
		filepath.Join(r, "run.sh"):   "#!/bin/sh\ntest \"$PLAIN\" = 1 && exec git \"$@\"\nexec \"$GITSBY_BIN\" -q --no-fetch --config '" + filepath.Join(r, "cfg.shcl") + "' raw git \"$@\"\n",
		filepath.Join(r, "nest.sh"):  "#!/bin/sh\ncd \"$NEST_DIR\" || exit 1\nexec '" + filepath.Join(r, "run.sh") + "' \"$@\"\n",
		filepath.Join(r, "probe.sh"): "#!/bin/sh\ngit config --list --show-scope -z > \"$PROBE_OUT/list\" || exit 1\ntest \"$PLAIN\" = 1 && exit 0\nprintf 'protocol=https\\nhost=gitea.nest.test\\n\\n' | git credential fill > \"$PROBE_OUT/fill\" && git credential approve < \"$PROBE_OUT/fill\"\n",
	}
	for _, tool := range []string{"gh", "glab", "tea"} {
		files[filepath.Join(r, "bin", tool)] = "#!/bin/sh\nexit 1\n"
	}
	for f, body := range files {
		if err := os.WriteFile(f, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if !strings.HasPrefix(k, "GIT_") && !strings.HasPrefix(k, "GITSBY_") && !strings.HasPrefix(k, "GH_") && !strings.HasPrefix(k, "GITLAB_") && !strings.HasPrefix(k, "GITEA_") && k != "XDG_RUNTIME_DIR" && k != "PATH" && k != "HOME" {
			env = append(env, kv)
		}
	}
	env = append(env, "HOME="+filepath.Join(r, "home"), "GIT_CONFIG_GLOBAL="+filepath.Join(r, "home", ".gitconfig"), "GIT_CONFIG_NOSYSTEM=1", "GITSBY_CONFIG=", "XDG_CONFIG_HOME=", "APPDATA=",
		"GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "SSH_ASKPASS=", "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent", "PATH="+filepath.Join(r, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GITSBY_BIN="+self, testMainVar+"=1", "PROBE_OUT="+filepath.Join(r, "out"))
	for _, d := range []string{"a", "b", "c"} {
		dir := filepath.Join(r, d, "proj")
		for _, args := range [][]string{{"init", "-q", dir}, {"-C", dir, "remote", "add", "origin", "https://gitea.nest.test/acme/" + d + ".git"}} {
			cmd := toolCmd("git", args...)
			cmd.Env = env
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %q: %v %s", args, err, out)
			}
		}
	}
	type entry struct{ key, value string }
	// probe runs the chain from account a's folder, nested in inner's at depth 2, and gives the command-scope keys git reads at its end, in order, with a key given no value as true, and that git's credential fill.
	probe := func(plain bool, depth int, inner, count string, p, q []string) ([]entry, string) {
		var args []string
		for _, pair := range p {
			args = append(args, "-c", pair)
		}
		args = append(args, "-c", "alias.o=!"+filepath.Join(r, "run.sh"), "o")
		if depth == 2 {
			for _, pair := range q {
				args = append(args, "-c", pair)
			}
			args = append(args, "-c", "alias.n=!"+filepath.Join(r, "nest.sh"), "n")
		}
		args = append(args, "-c", "alias.probe=!"+filepath.Join(r, "probe.sh"), "probe")
		for _, f := range []string{"list", "fill", "stored"} {
			_ = os.Remove(filepath.Join(r, "out", f))
		}
		cmd := toolCmd("git", args...)
		cmd.Dir = filepath.Join(r, "a", "proj")
		cmd.Env = append(slices.Clone(env), "PLAIN="+map[bool]string{true: "1", false: "0"}[plain], "NEST_DIR="+filepath.Join(r, inner, "proj"))
		if count != "" {
			cmd.Env = append(cmd.Env, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0="+strings.SplitN(count, "=", 2)[0], "GIT_CONFIG_VALUE_0="+strings.SplitN(count, "=", 2)[1])
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("plain %v, depth %d, -c %q then %q: %v %s", plain, depth, p, q, err, out)
		}
		b, err := os.ReadFile(filepath.Join(r, "out", "list"))
		if err != nil {
			t.Fatal(err)
		}
		var list []entry
		f := strings.Split(string(b), "\x00")
		for i := 0; i+1 < len(f); i += 2 {
			if f[i] == "command" {
				k, v, hasValue := strings.Cut(f[i+1], "\n")
				if !hasValue {
					v = "true"
				}
				list = append(list, entry{k, v})
			}
		}
		fill, _ := os.ReadFile(filepath.Join(r, "out", "fill"))
		if s, err := os.ReadFile(stored); err == nil && strings.Contains(string(s), "tok_") {
			t.Errorf("depth %d, -c %q then %q: a caller's helper stored the grant: %q", depth, p, q, s)
		}
		return list, string(fill)
	}
	pool := []string{
		"core.abbrev=7", "core.abbrev=9", "core.quotepath", "core.quotepath=true", "core.quotepath=false", "advice.detachedHead", "advice.detachedHead=false",
		"user.email=c1@caller.test", "user.email=c2@caller.test", "user.name=Caller",
		"credential.helper=" + store, "credential.https://gitea.nest.test.helper=" + store,
		"include.path=" + inc0, "include.path=" + inc1, "include.path=" + inc2, "includeIf.hasconfig:remote.*.url:https://gitea.nest.test/**.path=" + inc1,
	}
	pick := func(rnd *rand.Rand, most int) []string {
		var l []string
		for range rnd.IntN(most + 1) {
			l = append(l, pool[rnd.IntN(len(pool))])
		}
		return l
	}
	type listCase struct {
		count string
		p, q  []string
	}
	// The 2 items' own shapes first.
	cases := []listCase{
		{p: []string{"core.quotepath", "core.quotepath=false", "credential.helper=x"}},
		{p: []string{"user.email=caller@x.test", "include.path=" + inc0}},
		{q: []string{"user.email=caller@x.test", "include.path=" + inc0}},
	}
	rnd := rand.New(rand.NewPCG(2026120420452589, 2026120420452606))
	for range 16 {
		c := listCase{p: pick(rnd, 6), q: pick(rnd, 4)}
		if rnd.IntN(3) == 0 {
			c.count = []string{"core.abbrev=5", "credential.helper=" + store, "user.email=count@caller.test"}[rnd.IntN(3)]
		}
		cases = append(cases, c)
	}
	idents := map[string]bool{"Acct A": true, "a@acct.test": true, "Acct B": true, "b@acct.test": true, "Acct C": true, "c@acct.test": true}
	ourKey := helperKey("gitea.nest.test")
	for _, c := range cases {
		// Account c has no token, so the outer run's helper still answers under it, and still mustn't follow a caller's helper.
		for _, level := range []struct {
			depth                   int
			inner, name, email, tok string
		}{{1, "a", "Acct A", "a@acct.test", "tok_a"}, {2, "b", "Acct B", "b@acct.test", "tok_b"}, {2, "c", "Acct C", "c@acct.test", "tok_a"}} {
			depth, name, email, tok := level.depth, level.name, level.email, level.tok
			want, _ := probe(true, depth, level.inner, c.count, c.p, c.q)
			got, fill := probe(false, depth, level.inner, c.count, c.p, c.q)
			what := fmt.Sprintf("depth %d in %s, count %q, -c %q then %q", depth, level.inner, c.count, c.p, c.q)
			// The caller's own count keys come ahead of every run's identity, as before.
			var callers []entry
			lastHelper, ourClear := -1, -1
			for i, e := range got {
				switch {
				case (e.key == "user.name" || e.key == "user.email") && idents[e.value]:
				case e.key == ourKey && (e.value == "" || e.value == grantHelper):
					if e.value == "" {
						ourClear = i
					}
				default:
					callers = append(callers, e)
					if isHelperKey(e.key) {
						lastHelper = i
					}
				}
			}
			if !slices.Equal(callers, want) {
				t.Errorf("%s: git under gitsby reads the caller's keys as\n%q\nwant plain git's\n%q", what, callers, want)
			}
			for key, own := range map[string]string{"user.name": name, "user.email": email} {
				last := own
				for _, e := range want {
					if e.key == key && (c.count == "" || e.value != "count@caller.test") {
						last = e.value
					}
				}
				eff := ""
				for _, e := range got {
					if e.key == key {
						eff = e.value
					}
				}
				if eff != last {
					t.Errorf("%s: git under gitsby reads %s as %q, want %q", what, key, eff, last)
				}
			}
			if ourClear < lastHelper {
				t.Errorf("%s: a caller's helper is read after the innermost run's clear: %q", what, got)
			}
			if !strings.Contains(fill, "password="+tok+"\n") {
				t.Errorf("%s: git's credential fill gave %q, want %s", what, fill, tok)
			}
		}
	}
}

// The host ends at the first '/', '?' or '#', as net/url and git read it, so a '?@'
// or '#@' can't put the account's host where the token check reads it
// (2026112017135807).
func TestSplitRemoteURLHostEnds(t *testing.T) { // [dfjxd]
	for _, c := range []struct{ in, host, path string }{
		{"http://127.0.0.1:8080?@ghe.example.test/x", "127.0.0.1", ""},
		{"http://127.0.0.1:8080#@ghe.example.test/x", "127.0.0.1", ""},
		{"https://evil.test?@github.com/acme/proj.git", "evil.test", ""},
		{"https://evil.test/?@github.com/acme/proj.git", "evil.test", ""},
		{"https://user@github.com/acme/proj.git", "github.com", "acme/proj.git"},
		{"https://a@b@github.com/acme/proj", "github.com", "acme/proj"},
		{"https://github.com/acme/proj.git?x=1#y", "github.com", "acme/proj.git"},
		{"ssh://git@[::1]:22/acme/proj.git", "::1", "acme/proj.git"},
		{"ssh://git@host.test:owner/proj.git", "host.test", "proj.git"},
		{"ssh://git@host.test?@github.com/acme/proj.git", "host.test", ""},
		{"git@github.com:acme/proj.git", "github.com", "acme/proj.git"},
	} {
		if host, path, _ := splitRemoteURL(c.in); host != c.host || path != c.path {
			t.Errorf("%q -> %q %q, want %q %q", c.in, host, path, c.host, c.path)
		}
	}
	a := newApp(newPrinter())
	a.acct.credHost = "ghe.example.test"
	for _, arg := range []string{"http://127.0.0.1:9?@ghe.example.test/x", "http://127.0.0.1:9#@ghe.example.test/x"} {
		if x := a.tokenElsewhere(ghNamedHosts([]string{"api", arg})); x != "127.0.0.1" {
			t.Errorf("gh api %q: elsewhere %q, want 127.0.0.1", arg, x)
		}
		if x := a.tokenElsewhere(glabNamedHosts([]string{"api", arg})); x != "127.0.0.1" {
			t.Errorf("glab api %q: elsewhere %q, want 127.0.0.1", arg, x)
		}
	}
}

// An account whose host was ignored names no host its token is for, so it gets no
// token and no helper anywhere, rather than github.com's (2026112017135838).
func TestIgnoredHostBanksNowhere(t *testing.T) { // [dfjxe]
	file := filepath.ToSlash(filepath.Join(t.TempDir(), "gt.tok"))
	for _, host := range []string{"https://gitea.example.test", "gitea.example.test:3000"} {
		a := newApp(newPrinter())
		a.cfg = writeConfig(t, "account: bad\n\thost: "+host+"\n\tuser: gtuser\n\ttokenfile: "+file+"\n\naccount: good\n\ttokenfile: "+file+"\n")
		if got := a.cfg.hostOf("bad"); got != "" {
			t.Errorf("%s: hostOf = %q, want nothing", host, got)
		}
		if got := a.cfg.hostOf("good"); got != "github.com" {
			t.Errorf("%s: an account with no host is %q, want github.com", host, got)
		}
		a.acct.name = "bad"
		if a.accountServesHost("github.com") {
			t.Errorf("%s: the account serves github.com", host)
		}
		for _, k := range a.fragmentKeys("bad") {
			if k.value != "" && (strings.HasPrefix(k.key, "credential.") || strings.HasPrefix(k.key, "gitsby.")) {
				t.Errorf("%s: the fragment sets %s = %q", host, k.key, k.value)
			}
		}
	}
}

// gh answers 'auth token --user' for GH_HOST's host when none is named, so a
// github.com account took the token gh holds for the same login on Enterprise
// (2026112017135855).
func TestGhTokenAskedForItsHost(t *testing.T) { // [dfjxf]
	fakeTool(t, "gh", `echo "$*"`)
	if got := probeGhToken("github.com", "jim"); got != "auth token --user jim --hostname github.com" {
		t.Errorf("asked %q", got)
	}
	if got := probeGhToken("", "jim"); got != "" {
		t.Errorf("asked with no host: %q", got)
	}
	if !strings.Contains(fragmentHelper(true), `gh auth token --user "$u" --hostname "$h"`) {
		t.Error("the fragment helper asks gh with no host")
	}
}
