// Which pull step a branch gets. The fetch at the start of a command covers
// origin only, so only an upstream there, or a local one, can skip the second
// round trip.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"cmp"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/yottacore/gitsby/internal/kit/gittest"
)

func TestPullArgsFor(t *testing.T) { // [ddf65]
	tests := []struct {
		upstream upstreamRef
		extra    []string
		want     []string
	}{
		{upstreamRef{"refs/remotes/origin/main", "origin/main"}, nil, []string{"merge", "--ff-only", "origin/main"}},
		{upstreamRef{"refs/remotes/origin/feat/x", "origin/feat/x"}, []string{"--autostash"}, []string{"merge", "--ff-only", "--autostash", "origin/feat/x"}},
		{upstreamRef{"refs/remotes/origin/main", "remotes/origin/main"}, nil, []string{"merge", "--ff-only", "remotes/origin/main"}},
		{upstreamRef{"refs/heads/main", "main"}, nil, []string{"merge", "--ff-only", "main"}},
		{upstreamRef{"refs/heads/-x", "-x"}, nil, []string{"merge", "--ff-only", "refs/heads/-x"}},
		{upstreamRef{}, []string{"--autostash"}, []string{"merge", "--ff-only", "--autostash", "@{u}"}},
		{upstreamRef{"refs/remotes/up/main", "up/main"}, nil, []string{"pull", "--ff-only"}},
		{upstreamRef{"refs/remotes/origin2/main", "origin2/main"}, []string{"--autostash"}, []string{"pull", "--ff-only", "--autostash"}},
	}
	for _, tc := range tests {
		if got := pullArgsFor(tc.upstream, tc.extra...); !slices.Equal(got, tc.want) {
			t.Errorf("pullArgsFor(%v, %q) = %q, want %q", tc.upstream, tc.extra, got, tc.want)
		}
	}
}

// pushArgs is the step's push as git's arguments.
func (a *app) pushArgs() ([]string, error) {
	p, err := a.stepPush()
	if err != nil {
		return nil, err
	}
	return p.args(), nil
}

// The push names the branch and where it goes, read the way a bare push would
// read it, so no push.default or push refspec can add another branch to it. A nil
// want is a push git would refuse.
func TestPushArgs(t *testing.T) { // [df52f]
	origin, clone := gittest.Repo(t)
	gittest.Git(t, clone, "checkout", "-q", "-b", "feat")
	gittest.Git(t, clone, "push", "-q", "-u", "origin", "feat")
	gittest.Git(t, clone, "push", "-q", "origin", "feat:up")
	gittest.Git(t, clone, "remote", "add", "fork", origin)
	gittest.Git(t, clone, "remote", "add", "--", "--all", origin)
	gittest.Git(t, clone, "branch", "-q", "lone")
	t.Chdir(clone)
	tests := []struct {
		name   string
		config [][2]string
		branch string
		want   []string
	}{
		{"plain", nil, "feat", []string{"push", "origin", "HEAD:refs/heads/feat"}},
		{"matching", [][2]string{{"push.default", "matching"}}, "feat", []string{"push", "origin", "HEAD:refs/heads/feat"}},
		{"nothing", [][2]string{{"push.default", "nothing"}}, "feat", []string{"push", "origin", "HEAD:refs/heads/feat"}},
		{"refspec for every branch", [][2]string{{"remote.origin.push", "+refs/*:refs/*"}}, "feat", []string{"push", "origin", "HEAD:refs/heads/feat"}},
		{"refspec that renames", [][2]string{{"remote.origin.push", "refs/heads/feat:refs/heads/other"}}, "feat", []string{"push", "origin", "HEAD:refs/heads/other"}},
		{"refspec for another branch", [][2]string{{"remote.origin.push", "refs/heads/main:refs/heads/main"}}, "feat", []string{"push", "origin", "HEAD:refs/heads/feat"}},
		// A branch made from origin/main tracks it. simple, git's default, refuses
		// that push rather than send it to the upstream.
		{"upstream by another name", [][2]string{{"branch.feat.merge", "refs/heads/up"}}, "feat", nil},
		{"upstream by another name, simple", [][2]string{{"branch.feat.merge", "refs/heads/up"}, {"push.default", "simple"}}, "feat", nil},
		{"upstream by another name, upstream", [][2]string{{"branch.feat.merge", "refs/heads/up"}, {"push.default", "upstream"}}, "feat", []string{"push", "origin", "HEAD:refs/heads/up"}},
		{"upstream by another name, tracking", [][2]string{{"branch.feat.merge", "refs/heads/up"}, {"push.default", "tracking"}}, "feat", []string{"push", "origin", "HEAD:refs/heads/up"}},
		{"upstream by another name, nothing", [][2]string{{"branch.feat.merge", "refs/heads/up"}, {"push.default", "nothing"}}, "feat", []string{"push", "origin", "HEAD:refs/heads/up"}},
		{"upstream by another name, current", [][2]string{{"branch.feat.merge", "refs/heads/up"}, {"push.default", "current"}}, "feat", []string{"push", "origin", "HEAD:refs/heads/feat"}},
		{"upstream by another name, matching", [][2]string{{"branch.feat.merge", "refs/heads/up"}, {"push.default", "matching"}}, "feat", []string{"push", "origin", "HEAD:refs/heads/feat"}},
		{"upstream by another name, push remote", [][2]string{{"branch.feat.merge", "refs/heads/up"}, {"branch.feat.pushRemote", "fork"}}, "feat", []string{"push", "fork", "HEAD:refs/heads/feat"}},
		{"upstream by another name, refspec", [][2]string{{"branch.feat.merge", "refs/heads/up"}, {"remote.origin.push", "refs/heads/feat:refs/heads/other"}}, "feat", []string{"push", "origin", "HEAD:refs/heads/other"}},
		{"push remote", [][2]string{{"branch.feat.pushRemote", "fork"}}, "feat", []string{"push", "fork", "HEAD:refs/heads/feat"}},
		{"push remote that reads as an option", [][2]string{{"remote.pushDefault", "--all"}}, "feat", []string{"push", "--", "--all", "HEAD:refs/heads/feat"}},
		{"no upstream", nil, "lone", []string{"push", "-u", "origin", "HEAD"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gittest.Git(t, clone, "checkout", "-q", tc.branch)
			for _, kv := range tc.config {
				gittest.Git(t, clone, "config", kv[0], kv[1])
			}
			a := newApp(newPrinter())
			got, err := a.pushArgs()
			for _, kv := range tc.config {
				gittest.Git(t, clone, "config", "--unset", kv[0])
			}
			gittest.Git(t, clone, "config", "branch.feat.merge", "refs/heads/feat")
			if !slices.Equal(got, tc.want) || (err != nil) != (tc.want == nil) {
				t.Errorf("pushArgs() = %q, %v, want %q", got, err, tc.want)
			}
		})
	}
}

// Each guard before the plan, the plan and the prompt build the pushes again, and on a branch tracking one of another name each build asked for push.default. Counted from git's own trace. The last one set wins, as it does for git.
func TestPushDefaultAskedOnce(t *testing.T) { // [dh192]
	_, clone := gittest.Repo(t)
	gittest.Git(t, clone, "checkout", "-q", "-b", "feat")
	gittest.Git(t, clone, "push", "-q", "origin", "feat:up")
	gittest.Git(t, clone, "branch", "-q", "--set-upstream-to", "origin/up")
	gittest.Git(t, clone, "config", "push.default", "simple")
	gittest.Git(t, clone, "config", "--add", "push.default", "upstream")
	trace := filepath.Join(t.TempDir(), "trace")
	t.Chdir(clone)
	a := newApp(newPrinter())
	a.cmd.name = "sync"
	t.Setenv("GIT_TRACE", trace)
	pushes := a.plannedPushes()
	a.directPush()
	line := a.pushLine("park", "feat")
	t.Setenv("GIT_TRACE", "0")
	if len(pushes) != 1 || line != "git push (branch 'feat', to 'up') *" {
		t.Errorf("plannedPushes() = %+v, pushLine() = %q, want one push to 'up'", pushes, line)
	}
	calls, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	asked := 0
	for _, call := range strings.Split(string(calls), "\n") {
		if strings.Contains(strings.ReplaceAll(call, "\\", ""), "push.default") {
			asked++
		}
	}
	if asked != 1 {
		t.Errorf("push.default asked %d times, want 1:\n%s", asked, calls)
	}
}

// After a step dropped branchRefs, the push step reads the local branches' push
// fields alone, and gets what branchRefs has for them, so the push is the same
// either way. The whole query isn't run for it.
func TestPushStepRefs(t *testing.T) { // [dfr1g]
	origin, clone := gittest.Repo(t)
	gittest.Git(t, clone, "checkout", "-q", "-b", "feat")
	gittest.Git(t, clone, "push", "-q", "-u", "origin", "feat")
	gittest.Git(t, clone, "push", "-q", "origin", "feat:up")
	gittest.Git(t, clone, "remote", "add", "fork", origin)
	gittest.Git(t, clone, "fetch", "-q", "fork")
	gittest.Git(t, clone, "branch", "-q", "lone")
	gittest.Git(t, clone, "branch", "-q", "--track", "other", "origin/up")
	t.Chdir(clone)
	tests := []struct {
		name   string
		config [][2]string
		branch string
	}{
		{"plain", nil, "feat"},
		{"no upstream", nil, "lone"},
		{"detached", nil, "--detach"},
		{"push remote", [][2]string{{"branch.feat.pushRemote", "fork"}}, "feat"},
		{"push default remote", [][2]string{{"remote.pushDefault", "fork"}}, "feat"},
		{"upstream on another remote", [][2]string{{"branch.feat.remote", "fork"}}, "feat"},
		{"upstream by another name, upstream", [][2]string{{"push.default", "upstream"}}, "other"},
		{"upstream by another name, simple", nil, "other"},
		{"refspec that renames", [][2]string{{"remote.origin.push", "refs/heads/feat:refs/heads/renamed"}}, "feat"},
		{"refspec to a ref that isn't a branch", [][2]string{{"remote.origin.push", "refs/heads/feat:refs/for/main"}}, "feat"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gittest.Git(t, clone, "checkout", "-q", tc.branch)
			for _, kv := range tc.config {
				gittest.Git(t, clone, "config", kv[0], kv[1])
			}
			step := newApp(newPrinter())
			refs := step.stepPushRefs()
			stepArgs, stepErr := step.pushArgs()
			stepRan := step.git.branches.known
			plan := newApp(newPrinter())
			whole := plan.branchRefs()
			planArgs, planErr := plan.pushArgs()
			for _, kv := range tc.config {
				gittest.Git(t, clone, "config", "--unset", kv[0])
			}
			gittest.Git(t, clone, "config", "branch.feat.remote", "origin")
			if stepRan {
				t.Errorf("the push step ran the whole branchRefs query")
			}
			if refs.head != whole.head || len(refs.push) != len(whole.push) {
				t.Errorf("stepPushRefs() head %q with %d branches, branchRefs() head %q with %d", refs.head, len(refs.push), whole.head, len(whole.push))
			}
			for branch, p := range whole.push {
				if refs.push[branch] != p {
					t.Errorf("stepPushRefs() has %q as %+v, branchRefs() as %+v", branch, refs.push[branch], p)
				}
			}
			if !slices.Equal(stepArgs, planArgs) || (stepErr == nil) != (planErr == nil) {
				t.Errorf("pushArgs() after a step = %q, %v, with branchRefs read = %q, %v", stepArgs, stepErr, planArgs, planErr)
			}
		})
	}
}

// The plan's push line names where the step sends it: the remote when it isn't
// origin, and the branch when it isn't the current one's name. Checked against the
// step's own arguments, so the two can't drift. An empty want is a push git would
// refuse, which names only the branch, since nothing goes.
func TestPlannedPushDisp(t *testing.T) { // [dfk0y]
	origin, clone := gittest.Repo(t)
	gittest.Git(t, clone, "checkout", "-q", "-b", "feat")
	gittest.Git(t, clone, "push", "-q", "-u", "origin", "feat")
	gittest.Git(t, clone, "push", "-q", "origin", "feat:up")
	gittest.Git(t, clone, "remote", "add", "fork", origin)
	gittest.Git(t, clone, "fetch", "-q", "fork")
	gittest.Git(t, clone, "branch", "-q", "lone")
	t.Chdir(clone)
	tests := []struct {
		name   string
		config [][2]string
		branch string
		want   string
	}{
		{"plain", nil, "feat", "git push (branch 'feat') *"},
		{"no upstream", nil, "lone", "git push (branch 'lone') *"},
		{"no upstream, push remote", [][2]string{{"remote.pushDefault", "fork"}}, "lone", "git push (branch 'lone') *"},
		{"push remote", [][2]string{{"branch.feat.pushRemote", "fork"}}, "feat", "git push (branch 'feat', to 'feat' on 'fork') *"},
		{"upstream on another remote", [][2]string{{"branch.feat.remote", "fork"}}, "feat", "git push (branch 'feat', to 'feat' on 'fork') *"},
		{"upstream by another name, upstream", [][2]string{{"branch.feat.merge", "refs/heads/up"}, {"push.default", "upstream"}}, "feat", "git push (branch 'feat', to 'up') *"},
		{"upstream by another name, simple", [][2]string{{"branch.feat.merge", "refs/heads/up"}}, "feat", ""},
		{"refspec that renames", [][2]string{{"remote.origin.push", "refs/heads/feat:refs/heads/other"}}, "feat", "git push (branch 'feat', to 'other') *"},
		{"refspec to a ref that isn't a branch", [][2]string{{"remote.origin.push", "refs/heads/feat:refs/for/main"}}, "feat", "git push (branch 'feat', to 'refs/for/main') *"},
		{"push remote and a renaming refspec", [][2]string{{"branch.feat.pushRemote", "fork"}, {"remote.fork.push", "refs/heads/feat:refs/heads/other"}}, "feat", "git push (branch 'feat', to 'other' on 'fork') *"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gittest.Git(t, clone, "checkout", "-q", tc.branch)
			for _, kv := range tc.config {
				gittest.Git(t, clone, "config", kv[0], kv[1])
			}
			a := newApp(newPrinter())
			p := a.currentPush("park")
			args, err := a.pushArgs()
			for _, kv := range tc.config {
				gittest.Git(t, clone, "config", "--unset", kv[0])
			}
			gittest.Git(t, clone, "config", "branch.feat.remote", "origin")
			gittest.Git(t, clone, "config", "branch.feat.merge", "refs/heads/feat")
			if tc.want == "" {
				// preflight refused what it could, so the step's refusal comes after a
				// commit, a merge or a tag.
				if err == nil || strings.Contains(err.Error(), "Nothing was done") || p.disp() != "git push (branch 'feat') *" {
					t.Errorf("disp() = %q, pushArgs() = %q, %v, want a refusal that doesn't say nothing was done", p.disp(), args, err)
				}
				return
			}
			if got := p.disp(); got != tc.want || err != nil {
				t.Errorf("disp() = %q, %v, want %q", got, err, tc.want)
			}
			// What the step sends, read off its arguments.
			remote, target := "origin", tc.branch
			if !slices.Contains(args, "-u") {
				remote, target = args[len(args)-2], strings.TrimPrefix(strings.TrimPrefix(args[len(args)-1], "HEAD:"), "refs/heads/")
			}
			named := ""
			switch {
			case remote != "origin":
				named = ", to '" + target + "' on '" + remote + "'"
			case target != tc.branch:
				named = ", to '" + target + "'"
			}
			if p.disp() != "git push (branch '"+tc.branch+"'"+named+") *" {
				t.Errorf("disp() = %q, but the step is git %q", p.disp(), args)
			}
		})
	}
}

// Every mutating command that pushes lists its pushes in plannedPushes, which the
// guards before the plan read. One left out commits and then has git refuse the
// push, as release and repo connect did. noPush is the rest, so a new command
// fails here until it's put on one side. pr ok pushes only dev's back-merge, which
// TestOtherBranchPushes covers.
func TestPlannedPushesEveryCommand(t *testing.T) { // [dfk0z]
	_, clone := gittest.Repo(t)
	gittest.Git(t, clone, "checkout", "-q", "-b", "feat")
	gittest.Git(t, clone, "push", "-q", "-u", "origin", "feat")
	t.Chdir(clone)
	want := map[string][]string{"sync": {"park"}, "br-switch": {"park"}, "br-create": {"park"}, "br-hotfix": {"park"}, "br-merge": {"park", "merge"}, "pr create": {"park"}, "release": {"park", "release"}, "repo-create": {"connect"}, "repo-connect": {"connect"}}
	noPush := map[string]bool{"pullcom": true, "br-prune": true, "pr ok": true, "repo-clone": true, "repo-url": true, "account-apply": true, "account-set": true, "account-unset": true}
	seen := map[string]bool{}
	for _, u := range usages {
		if u.cmd == "raw" {
			continue
		}
		var cmd command
		settled := false
		for _, tail := range [][]string{nil, {"ssh"}, {"x", "y"}, {"x", "y", "z"}} {
			opt, got, _, err := parseArgs(append(strings.Fields(u.cmd), tail...))
			if err == nil {
				if got, err = collapseCommand(got); err == nil {
					got, err = sortCommand(got, &opt)
				}
			}
			if err == nil && (!settled || got.mutating) {
				cmd, settled = got, true
			}
			if settled && cmd.mutating {
				break
			}
		}
		if !settled || !cmd.mutating {
			continue
		}
		key := cmd.name
		a := newApp(newPrinter())
		a.cmd = cmd
		if cmd.name == "pr" {
			a.pr.sub = strings.Fields(u.cmd)[1]
			key += " " + a.pr.sub
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		if err := a.enterRepo(); err != nil {
			t.Fatal(err)
		}
		// repo create and connect settle this after preflight. An origin already set
		// is the push case.
		a.tgt.connectMode = "push"
		var kinds []string
		for _, p := range a.plannedPushes() {
			kinds = append(kinds, p.kind)
		}
		switch {
		case want[key] != nil && !slices.Equal(kinds, want[key]):
			t.Errorf("%s: plannedPushes kinds = %q, want %q", key, kinds, want[key])
		case want[key] == nil && !noPush[key]:
			t.Errorf("%s: a mutating command in neither list; say whether it pushes", key)
		case want[key] == nil && len(kinds) > 0:
			t.Errorf("%s: plannedPushes kinds = %q, want none", key, kinds)
		}
	}
	for key := range want {
		if !seen[key] {
			t.Errorf("%s: no longer settles from usages", key)
		}
	}
}

// A push of a branch the command checks out later is on the list too: br merge's
// target, the back-merge into dev, and release's default branch and dev. Its plan
// line names where it lands, checked against the push the step builds once the
// branch is checked out, and one git would refuse is refused before the plan. A
// target not here yet goes where git's rule sends it once the checkout makes it.
func TestOtherBranchPushes(t *testing.T) { // [dfq6b]
	origin, clone := gittest.Repo(t)
	gittest.Git(t, clone, "push", "-q", "origin", "main:dev", "main:up")
	gittest.Git(t, clone, "remote", "add", "fork", origin)
	gittest.Git(t, clone, "fetch", "-q", "--all")
	gittest.Git(t, clone, "checkout", "-q", "-b", "feat")
	gittest.Git(t, clone, "push", "-q", "-u", "origin", "feat")
	gittest.Git(t, clone, "checkout", "-q", "-b", "hotfix/x", "main")
	gittest.Git(t, clone, "push", "-q", "-u", "origin", "hotfix/x")
	t.Chdir(clone)
	type push struct{ kind, branch, disp string }
	tests := []struct {
		name, from, cmd, sub string
		localDev             bool
		config               [][2]string
		want                 []push
		refused              string
	}{
		{"merge, dev here", "feat", "br-merge", "", true, nil,
			[]push{{"park", "feat", "git push (branch 'feat') *"}, {"merge", "dev", "git push (branch 'dev') *"}}, ""},
		{"merge, dev not here", "feat", "br-merge", "", false, nil,
			[]push{{"park", "feat", "git push (branch 'feat') *"}, {"merge", "dev", "git push (branch 'dev') *"}}, ""},
		{"merge, dev not here, push remote", "feat", "br-merge", "", false, [][2]string{{"remote.pushDefault", "fork"}},
			[]push{{"park", "feat", "git push (branch 'feat', to 'feat' on 'fork') *"}, {"merge", "dev", "git push (branch 'dev', to 'dev' on 'fork') *"}}, "branch.dev.pushRemote origin"},
		{"merge, dev not here, its own push remote", "feat", "br-merge", "", false, [][2]string{{"branch.dev.pushRemote", "fork"}},
			[]push{{"park", "feat", "git push (branch 'feat') *"}, {"merge", "dev", "git push (branch 'dev', to 'dev' on 'fork') *"}}, "branch.dev.pushRemote origin"},
		{"merge, dev not here, renaming refspec", "feat", "br-merge", "", false, [][2]string{{"remote.origin.push", "refs/heads/dev:refs/heads/other"}},
			[]push{{"park", "feat", "git push (branch 'feat') *"}, {"merge", "dev", "git push (branch 'dev', to 'other') *"}}, ""},
		{"merge, dev tracks another name, upstream", "feat", "br-merge", "", true, [][2]string{{"branch.dev.merge", "refs/heads/up"}, {"push.default", "upstream"}},
			[]push{{"park", "feat", "git push (branch 'feat') *"}, {"merge", "dev", "git push (branch 'dev', to 'up') *"}}, ""},
		{"merge, dev tracks another name, simple", "feat", "br-merge", "", true, [][2]string{{"branch.dev.merge", "refs/heads/up"}},
			[]push{{"park", "feat", "git push (branch 'feat') *"}, {"merge", "dev", "git push (branch 'dev') *"}}, "'git branch --unset-upstream dev'"},
		{"hotfix merge and back-merge", "hotfix/x", "br-merge", "", true, nil,
			[]push{{"park", "hotfix/x", "git push (branch 'hotfix/x') *"}, {"merge", "main", "git push (branch 'main') *"}, {"back-merge", "dev", "git push (branch 'dev') *"}}, ""},
		{"pr ok back-merge", "feat", "pr", "ok", true, [][2]string{{"branch.dev.merge", "refs/heads/up"}, {"push.default", "upstream"}},
			[]push{{"back-merge", "dev", "git push (branch 'dev', to 'up') *"}}, ""},
		{"pr ok back-merge, simple", "feat", "pr", "ok", true, [][2]string{{"branch.dev.merge", "refs/heads/up"}},
			[]push{{"back-merge", "dev", "git push (branch 'dev') *"}}, "'git branch --unset-upstream dev'"},
		{"release", "feat", "release", "", true, nil,
			[]push{{"park", "feat", "git push (branch 'feat') *"}, {"release", "main", "git push (branch 'main') *"}, {"release", "dev", "git push (branch 'dev') *"}}, ""},
		{"release, main tracks another name", "feat", "release", "", true, [][2]string{{"branch.main.merge", "refs/heads/up"}},
			[]push{{"park", "feat", "git push (branch 'feat') *"}, {"release", "main", "git push (branch 'main') *"}, {"release", "dev", "git push (branch 'dev') *"}}, "'git branch --unset-upstream main'"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.localDev {
				gittest.Git(t, clone, "branch", "-q", "--track", "dev", "origin/dev")
			}
			gittest.Git(t, clone, "checkout", "-q", tc.from)
			for _, kv := range tc.config {
				gittest.Git(t, clone, "config", kv[0], kv[1])
			}
			t.Cleanup(func() {
				gittest.Git(t, clone, "checkout", "-q", "feat")
				for _, kv := range tc.config {
					gittest.Git(t, clone, "config", "--unset", kv[0])
				}
				gittest.Git(t, clone, "config", "branch.main.merge", "refs/heads/main")
				gittest.Git(t, clone, "branch", "-q", "-D", "dev")
			})
			a := newApp(newPrinter())
			a.cmd.name, a.pr.sub = tc.cmd, tc.sub
			if tc.sub == "ok" {
				a.pr.headBranch, a.pr.baseBranch = "hotfix/x", "main"
			}
			var got []push
			for _, p := range a.plannedPushes() {
				got = append(got, push{p.kind, p.branch, p.disp()})
				if p.kind != "park" && a.pushLine(p.kind, p.branch) != p.disp() {
					t.Errorf("pushLine(%q, %q) = %q, want %q", p.kind, p.branch, a.pushLine(p.kind, p.branch), p.disp())
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("plannedPushes = %q, want %q", got, tc.want)
			}
			err := a.refusePlannedPushes()
			switch {
			case tc.refused == "" && err != nil:
				t.Errorf("refusePlannedPushes() = %v, want none", err)
			case tc.refused != "" && (err == nil || !strings.Contains(err.Error(), tc.refused) || !strings.Contains(err.Error(), "Nothing was done")):
				t.Errorf("refusePlannedPushes() = %v, want a refusal naming %s", err, tc.refused)
			}
			// The step pushes it from the branch, once the checkout made it.
			for _, p := range tc.want {
				if p.kind == "park" {
					continue
				}
				gittest.Git(t, clone, a.checkoutArgs(p.branch)...)
				b := newApp(newPrinter())
				if step := b.currentPush(p.kind).disp(); step != p.disp {
					t.Errorf("%s: the step's push is %q, the plan's %q", p.branch, step, p.disp)
				}
				gittest.Git(t, clone, "checkout", "-q", tc.from)
				a.git.forget()
			}
		})
	}
}

// Every push on the list, pointed at another remote each way git allows, is refused before the plan, but for the park push of a command that only saves the work there, which a fork keeps (the table of where each push may go in design.md). Each case points one branch elsewhere and checks that the list sees it there, so a way the list stops reading fails here too.
func TestPushElsewhere(t *testing.T) { // [dg50m]
	origin, clone := gittest.Repo(t)
	gittest.Git(t, clone, "push", "-q", "origin", "main:dev")
	gittest.Git(t, clone, "checkout", "-q", "-b", "feat")
	gittest.Git(t, clone, "push", "-q", "-u", "origin", "feat")
	gittest.Git(t, clone, "commit", "-q", "--allow-empty", "-m", "ahead")
	gittest.Git(t, clone, "checkout", "-q", "-b", "hotfix/x", "main")
	gittest.Git(t, clone, "push", "-q", "-u", "origin", "hotfix/x")
	gittest.Git(t, clone, "commit", "-q", "--allow-empty", "-m", "fix")
	gittest.Git(t, clone, "remote", "add", "fork", origin)
	gittest.Git(t, clone, "fetch", "-q", "--all")
	t.Chdir(clone)
	// The park push of these saves the work wherever the branch pushes.
	mayLeave := map[string]bool{"sync": true, "br-switch": true, "br-create": true, "br-hotfix": true, "release": true}
	ways := []struct {
		name   string
		config func(branch string) [][2]string
		local  bool // only for a branch that's here
	}{
		{"push remote", func(b string) [][2]string { return [][2]string{{"branch." + b + ".pushRemote", "fork"}} }, false},
		{"push default", func(string) [][2]string { return [][2]string{{"remote.pushDefault", "fork"}} }, false},
		{"upstream on another remote", func(b string) [][2]string { return [][2]string{{"branch." + b + ".remote", "fork"}} }, true},
	}
	scenarios := []struct {
		name, from, cmd, sub, arg string
		devHere                   bool
	}{
		{"br merge", "feat", "br-merge", "", "", true},
		{"br merge, dev not here", "feat", "br-merge", "", "", false},
		{"br merge of a hotfix", "hotfix/x", "br-merge", "", "", true},
		{"pr ok of a hotfix", "feat", "pr", "ok", "", true},
		{"pr create", "feat", "pr", "create", "", true},
		{"release", "feat", "release", "", "", true},
		{"release from main", "main", "release", "", "", true},
		{"repo connect", "feat", "repo-connect", "", "", true},
		{"sync", "feat", "sync", "", "", true},
		{"br switch", "feat", "br-switch", "", "dev", true},
		{"br create", "feat", "br-create", "", "new", true},
		{"br hotfix", "feat", "br-hotfix", "", "hotfix/new", true},
	}
	newRun := func(from, cmd, sub, arg string) *app {
		gittest.Git(t, clone, "checkout", "-q", from)
		a := newApp(newPrinter())
		a.cmd.name, a.cmd.arg, a.pr.sub = cmd, arg, sub
		a.tgt.connectMode = "push"
		if sub == "ok" {
			a.pr.headBranch, a.pr.baseBranch = "hotfix/x", "main"
		}
		return a
	}
	// What preflight runs about where the pushes go, in its order.
	refusal := func(a *app) error {
		if a.cmd.name == "br-merge" || a.pr.sub == "create" {
			if _, err := a.parkHead(a.currentBranch()); err != nil {
				return err
			}
		}
		return a.refusePlannedPushes()
	}
	kinds := map[string]bool{}
	for _, sc := range scenarios {
		if sc.devHere {
			gittest.Git(t, clone, "branch", "-q", "--track", "dev", "origin/dev")
		}
		base := newRun(sc.from, sc.cmd, sc.sub, sc.arg).plannedPushes()
		if len(base) == 0 {
			t.Errorf("%s: no pushes planned", sc.name)
		}
		if err := refusal(newRun(sc.from, sc.cmd, sc.sub, sc.arg)); err != nil {
			t.Errorf("%s: refused with every push on origin: %v", sc.name, err)
		}
		for _, p := range base {
			for _, way := range ways {
				if way.local && !slices.Contains(strings.Fields(gittest.Git(t, clone, "branch", "--format=%(refname:short)")), p.branch) {
					continue
				}
				t.Run(sc.name+", "+p.kind+" of "+p.branch+", "+way.name, func(t *testing.T) {
					config := way.config(p.branch)
					for _, kv := range config {
						gittest.Git(t, clone, "config", kv[0], kv[1])
					}
					a := newRun(sc.from, sc.cmd, sc.sub, sc.arg)
					pushes := a.plannedPushes()
					err := refusal(a)
					gittest.Git(t, clone, "checkout", "-q", "feat")
					for _, kv := range config {
						if strings.HasSuffix(kv[0], ".remote") {
							gittest.Git(t, clone, "config", kv[0], "origin")
						} else {
							gittest.Git(t, clone, "config", "--unset", kv[0])
						}
					}
					leaves, pointed := false, false
					for _, q := range pushes {
						elsewhere := q.remote != "origin" && !q.first
						if q.kind == p.kind && q.branch == p.branch {
							pointed = elsewhere
						}
						if elsewhere && (q.kind != "park" || !mayLeave[sc.cmd]) {
							leaves = true
						}
					}
					if !pointed {
						t.Fatalf("the push didn't go to 'fork': %+v", pushes)
					}
					kinds[p.kind] = true
					switch {
					case leaves && (err == nil || !strings.Contains(err.Error(), "'fork'") || !strings.Contains(err.Error(), "Nothing was done")):
						t.Errorf("refusal = %v, want one naming 'fork'", err)
					case !leaves && err != nil:
						t.Errorf("refusal = %v, want none, since the park push may go to a fork", err)
					}
				})
			}
		}
		gittest.Git(t, clone, "checkout", "-q", "feat")
		if sc.devHere {
			gittest.Git(t, clone, "branch", "-q", "-D", "dev")
		}
	}
	for _, kind := range []string{"park", "connect", "merge", "back-merge", "release"} {
		if !kinds[kind] {
			t.Errorf("no case pointed a %q push elsewhere", kind)
		}
	}
}

// br merge deletes origin's copy of the merged branch only once origin is read to have the merge where the push sent it. A push that went somewhere else, as a pushurl or a pushInsteadOf can send one, leaves it alone.
func TestMergeDeleteNeedsMerge(t *testing.T) { // [dg50n]
	_, clone := gittest.Repo(t)
	gittest.Git(t, clone, "push", "-q", "origin", "main:dev")
	gittest.Git(t, clone, "checkout", "-q", "-b", "feat")
	gittest.Git(t, clone, "commit", "-q", "--allow-empty", "-m", "work")
	gittest.Git(t, clone, "push", "-q", "-u", "origin", "feat")
	tip := strings.TrimSpace(gittest.Git(t, clone, "rev-parse", "HEAD"))
	gittest.Git(t, clone, "checkout", "-q", "-b", "dev", "origin/dev")
	gittest.Git(t, clone, "merge", "-q", "--no-ff", "feat", "-m", "Merge feat")
	merge := strings.TrimSpace(gittest.Git(t, clone, "rev-parse", "HEAD"))
	t.Chdir(clone)
	onOrigin := func() bool { return runOK("git", "ls-remote", "--exit-code", "--heads", "origin", "refs/heads/feat") }
	a := newApp(newPrinter())
	a.mergeDeleteRemote("feat", tip, "refs/heads/dev", merge)
	if !onOrigin() {
		t.Fatalf("deleted origin's feat while origin's dev doesn't have the merge")
	}
	gittest.Git(t, clone, "push", "-q", "origin", "HEAD:refs/heads/elsewhere")
	a.mergeDeleteRemote("feat", tip, "refs/heads/dev", merge)
	if !onOrigin() {
		t.Fatalf("deleted origin's feat with the merge on another branch than the push's")
	}
	gittest.Git(t, clone, "push", "-q", "origin", "HEAD:refs/heads/dev")
	a.mergeDeleteRemote("feat", tip, "refs/heads/dev", merge)
	if onOrigin() {
		t.Errorf("left origin's feat once origin's dev has the merge")
	}
}

// pr create names the branch on origin its park push sends the work to, and refuses
// where that isn't one, since the PR opens on origin. An empty want is a refusal.
func TestPrCreateHead(t *testing.T) { // [dfh76]
	origin, clone := gittest.Repo(t)
	gittest.Git(t, clone, "checkout", "-q", "-b", "feat")
	gittest.Git(t, clone, "push", "-q", "-u", "origin", "feat")
	gittest.Git(t, clone, "push", "-q", "origin", "feat:up")
	gittest.Git(t, clone, "remote", "add", "second", origin)
	gittest.Git(t, clone, "fetch", "-q", "second")
	gittest.Git(t, clone, "branch", "-q", "lone")
	t.Chdir(clone)
	tests := []struct {
		name   string
		config [][2]string
		branch string
		want   string
	}{
		{"plain", nil, "feat", "feat"},
		{"no upstream", nil, "lone", "lone"},
		{"upstream by another name", [][2]string{{"branch.feat.merge", "refs/heads/up"}}, "feat", ""},
		{"upstream by another name, upstream", [][2]string{{"branch.feat.merge", "refs/heads/up"}, {"push.default", "upstream"}}, "feat", "up"},
		{"upstream by another name, current", [][2]string{{"branch.feat.merge", "refs/heads/up"}, {"push.default", "current"}}, "feat", "feat"},
		{"refspec that renames", [][2]string{{"remote.origin.push", "refs/heads/feat:refs/heads/other"}}, "feat", "other"},
		{"refspec to a ref that isn't a branch", [][2]string{{"remote.origin.push", "refs/heads/feat:refs/for/main"}}, "feat", ""},
		{"tracks main, upstream", [][2]string{{"branch.feat.merge", "refs/heads/main"}, {"push.default", "upstream"}}, "feat", ""},
		{"upstream on another remote", [][2]string{{"branch.feat.remote", "second"}}, "feat", ""},
		{"push remote", [][2]string{{"branch.feat.pushRemote", "second"}}, "feat", ""},
		{"push default", [][2]string{{"remote.pushDefault", "second"}}, "feat", ""},
		{"push remote, no upstream", [][2]string{{"remote.pushDefault", "second"}}, "lone", "lone"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gittest.Git(t, clone, "checkout", "-q", tc.branch)
			for _, kv := range tc.config {
				gittest.Git(t, clone, "config", kv[0], kv[1])
			}
			a := newApp(newPrinter())
			got, err := a.prCreateHead(tc.branch)
			for _, kv := range tc.config {
				gittest.Git(t, clone, "config", "--unset", kv[0])
			}
			gittest.Git(t, clone, "config", "branch.feat.remote", "origin")
			gittest.Git(t, clone, "config", "branch.feat.merge", "refs/heads/feat")
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Errorf("prCreateHead() = %q, %v, want %q", got, err, tc.want)
			}
		})
	}
}

// pr create's base comes off the branch its push lands on, which pr ok later reads
// back as the PR's head, rather than off the current branch's name. Otherwise a
// hotfix's PR opens on dev and pr ok back-merges a main the fix never reached.
func TestPrTarget(t *testing.T) { // [dfm0t]
	_, clone := gittest.Repo(t)
	gittest.Git(t, clone, "push", "-q", "origin", "main:dev", "main:hotfix/x", "main:plain")
	gittest.Git(t, clone, "fetch", "-q")
	gittest.Git(t, clone, "config", "push.default", "upstream")
	gittest.Git(t, clone, "branch", "-q", "--track", "fix", "origin/hotfix/x")
	gittest.Git(t, clone, "branch", "-q", "--track", "hotfix/y", "origin/plain")
	gittest.Git(t, clone, "branch", "-q", "--no-track", "feat", "main")
	gittest.Git(t, clone, "branch", "-q", "--no-track", "hotfix/z", "main")
	t.Chdir(clone)
	tests := []struct{ branch, head, want string }{
		{"fix", "hotfix/x", "main"},
		{"hotfix/y", "plain", "dev"},
		{"feat", "feat", "dev"},
		{"hotfix/z", "hotfix/z", "main"},
	}
	for _, tc := range tests {
		t.Run(tc.branch, func(t *testing.T) {
			gittest.Git(t, clone, "checkout", "-q", tc.branch)
			a := newApp(newPrinter())
			head, err := a.prCreateHead(tc.branch)
			if err != nil || head != tc.head {
				t.Fatalf("prCreateHead() = %q, %v, want %q", head, err, tc.head)
			}
			a.pr.sub, a.pr.headBranch, a.pr.title = "create", head, "T"
			for _, tool := range []hostTool{toolGh, toolTea, toolGlab} {
				a.pr.tool, a.pr.cli = tool, "cli"
				args := strings.Join(a.prCreateArgs(), " ")
				if !strings.Contains(args, " "+tc.want+" ") || strings.Contains(args, " "+map[string]string{"main": "dev", "dev": "main"}[tc.want]+" ") {
					t.Errorf("tool %d: prCreateArgs() = %q, want base %q", tool, args, tc.want)
				}
				if disp := a.prCreateDisp(); !strings.Contains(disp, " "+tc.want+" ") {
					t.Errorf("tool %d: prCreateDisp() = %q, want base %q", tool, disp, tc.want)
				}
			}
			// pr ok, standing anywhere, goes where the git host's base says, whatever
			// the head is called: a PR opened by hand can name either one.
			gittest.Git(t, clone, "checkout", "-q", "main")
			for _, base := range []string{"main", "dev"} {
				ok := newApp(newPrinter())
				ok.pr.sub, ok.pr.headBranch, ok.pr.baseBranch = "ok", head, base
				if got := ok.prTarget(); got != base {
					t.Errorf("pr ok of %q into %q: prTarget() = %q", head, base, got)
				}
				if got := ok.prOkBackMerges(); got != (base == "main") {
					t.Errorf("pr ok of %q into %q: prOkBackMerges() = %v", head, base, got)
				}
			}
		})
	}
	// The unrelated-history refusal names the same base.
	gittest.Git(t, clone, "checkout", "-q", "--orphan", "loose")
	gittest.Git(t, clone, "commit", "-q", "--allow-empty", "-m", "own")
	a := newApp(newPrinter())
	a.pr.sub, a.pr.headBranch, a.pr.tool = "create", "hotfix/loose", toolGh
	if err := a.refuseUnrelatedPr("loose"); err == nil || !strings.Contains(err.Error(), "with 'main'") {
		t.Errorf("refuseUnrelatedPr() = %v, want a refusal naming 'main'", err)
	}
}

// br merge deletes origin's copy of what it merged, which is where the park push
// went. A head on dev would have it delete dev.
func TestMergeHead(t *testing.T) { // [dfhg7]
	origin, clone := gittest.Repo(t)
	gittest.Git(t, clone, "checkout", "-q", "-b", "feat")
	gittest.Git(t, clone, "push", "-q", "-u", "origin", "feat")
	gittest.Git(t, clone, "push", "-q", "origin", "feat:up", "feat:dev")
	gittest.Git(t, clone, "remote", "add", "second", origin)
	gittest.Git(t, clone, "fetch", "-q", "second")
	t.Chdir(clone)
	tests := []struct {
		name    string
		config  [][2]string
		want    string
		refusal string
	}{
		{"plain", nil, "feat", ""},
		{"upstream by another name", [][2]string{{"branch.feat.merge", "refs/heads/up"}}, "", "push.default=simple"},
		{"upstream by another name, upstream", [][2]string{{"branch.feat.merge", "refs/heads/up"}, {"push.default", "upstream"}}, "up", ""},
		{"refspec that renames", [][2]string{{"remote.origin.push", "refs/heads/feat:refs/heads/other"}}, "other", ""},
		{"refspec to a ref that isn't a branch", [][2]string{{"remote.origin.push", "refs/heads/feat:refs/for/main"}}, "", "br merge can delete"},
		{"tracks dev, upstream", [][2]string{{"branch.feat.merge", "refs/heads/dev"}, {"push.default", "upstream"}}, "", "delete origin's 'dev'"},
		{"upstream on another remote", [][2]string{{"branch.feat.remote", "second"}}, "", "remote 'second'"},
		{"push remote", [][2]string{{"branch.feat.pushRemote", "second"}}, "", "remote 'second'"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for _, kv := range tc.config {
				gittest.Git(t, clone, "config", kv[0], kv[1])
			}
			a := newApp(newPrinter())
			a.cmd.name = "br-merge"
			got, err := a.parkHead("feat")
			head := a.mergeHead()
			for _, kv := range tc.config {
				gittest.Git(t, clone, "config", "--unset", kv[0])
			}
			gittest.Git(t, clone, "config", "branch.feat.remote", "origin")
			gittest.Git(t, clone, "config", "branch.feat.merge", "refs/heads/feat")
			if got != tc.want || (err != nil) != (tc.refusal != "") || (err != nil && !strings.Contains(err.Error(), tc.refusal)) {
				t.Errorf("parkHead() = %q, %v, want %q, %q", got, err, tc.want, tc.refusal)
			}
			if want := cmp.Or(tc.want, "feat"); head != want {
				t.Errorf("mergeHead() = %q, want %q", head, want)
			}
		})
	}
}

// Commits made on the branch br merge pushes, the target or the hotfix back-merge's
// dev, are what sync there asks --direct for. A merge isn't one, and neither is a
// target with no upstream, which goes up as a first publish.
func TestMergePushesOwn(t *testing.T) { // [dfhg8]
	_, clone := gittest.Repo(t)
	gittest.Git(t, clone, "checkout", "-q", "-b", "dev")
	gittest.Git(t, clone, "push", "-q", "-u", "origin", "dev")
	gittest.Git(t, clone, "checkout", "-q", "-b", "feat")
	gittest.Git(t, clone, "checkout", "-q", "-b", "hotfix/x", "main")
	t.Chdir(clone)
	onDev := func(args ...string) {
		gittest.Git(t, clone, "checkout", "-q", "dev")
		gittest.Git(t, clone, args...)
		gittest.Git(t, clone, "checkout", "-q", "feat")
	}
	check := func(name, branch, cmd, sub, head, want string) {
		t.Run(name, func(t *testing.T) {
			gittest.Git(t, clone, "checkout", "-q", branch)
			a := newApp(newPrinter())
			a.cmd.name = cmd
			a.pr.sub, a.pr.headBranch = sub, head
			// The PR's base as the git host gives it, written into the case's head
			// as "head>base" where it isn't the one the head's name gives.
			if h, base, found := strings.Cut(head, ">"); found {
				a.pr.headBranch, a.pr.baseBranch = h, base
			} else if sub == "ok" {
				a.pr.baseBranch = a.branchTarget(head)
			}
			if got := a.mergePushesOwn(); got != want {
				t.Errorf("mergePushesOwn() = %q, want %q", got, want)
			}
		})
	}
	check("level", "feat", "br-merge", "", "", "")
	check("level, pr ok of a hotfix", "feat", "pr", "ok", "hotfix/x", "")
	onDev("commit", "-q", "--allow-empty", "-m", "direct")
	check("own commit", "feat", "br-merge", "", "", "dev")
	check("own commit, back-merge", "hotfix/x", "br-merge", "", "", "dev")
	check("own commit, pr ok of a hotfix", "feat", "pr", "ok", "hotfix/x", "dev")
	check("own commit, pr ok of a feature", "feat", "pr", "ok", "feat", "")
	check("own commit, pr ok of a hotfix opened against dev", "feat", "pr", "ok", "hotfix/x>dev", "")
	check("own commit, pr ok of a feature opened against main", "feat", "pr", "ok", "feat>main", "dev")
	check("own commit, sync", "feat", "sync", "", "", "")
	onDev("reset", "-q", "--hard", "origin/dev")
	gittest.Git(t, clone, "checkout", "-q", "-b", "side", "dev")
	gittest.Git(t, clone, "commit", "-q", "--allow-empty", "-m", "side")
	onDev("merge", "-q", "--no-ff", "side", "-m", "merge side")
	check("merge only", "feat", "br-merge", "", "", "")
	onDev("branch", "-q", "--unset-upstream")
	onDev("commit", "-q", "--allow-empty", "-m", "unpublished")
	check("no upstream", "feat", "br-merge", "", "", "")
}

// A branch origin deleted, once a fetch prunes its ref, still has its upstream set,
// and git reads that as none. A park push would publish it again under the old
// name, so it has to be seen as gone rather than as never pushed.
func TestGoneUpstream(t *testing.T) { // [dfgxm]
	origin, clone := gittest.Repo(t)
	gittest.Git(t, clone, "checkout", "-q", "-b", "feat")
	gittest.Git(t, clone, "push", "-q", "-u", "origin", "feat")
	gittest.Git(t, clone, "branch", "-q", "lone")
	gittest.Git(t, clone, "branch", "-q", "--track", "local", "lone")
	t.Chdir(clone)
	tests := []struct {
		name, branch, cmd, wantGone, wantPush string
	}{
		{"upstream still there", "feat", "sync", "", ""},
		{"never pushed", "lone", "sync", "", ""},
		{"local upstream", "local", "sync", "", ""},
	}
	check := func(tc struct{ name, branch, cmd, wantGone, wantPush string }) {
		t.Run(tc.name, func(t *testing.T) {
			gittest.Git(t, clone, "checkout", "-q", tc.branch)
			a := newApp(newPrinter())
			a.cmd.name = tc.cmd
			if got := a.goneUpstream(); got != tc.wantGone {
				t.Errorf("goneUpstream() = %q, want %q", got, tc.wantGone)
			}
			if got := a.pushesGoneBranch(); got != tc.wantPush {
				t.Errorf("pushesGoneBranch() = %q, want %q", got, tc.wantPush)
			}
		})
	}
	for _, tc := range tests {
		check(tc)
	}
	gittest.Git(t, origin, "branch", "-q", "-D", "feat")
	gittest.Git(t, clone, "fetch", "-q", "--prune", "origin")
	gittest.Git(t, clone, "branch", "-q", "-D", "lone")
	for _, tc := range []struct{ name, branch, cmd, wantGone, wantPush string }{
		{"deleted on origin", "feat", "sync", "origin/feat", "origin/feat"},
		{"deleted on origin, br switch parks it", "feat", "br-switch", "origin/feat", "origin/feat"},
		{"deleted on origin, pr create needs it there", "feat", "pr", "origin/feat", ""},
		{"deleted on origin, br create parks it", "feat", "br-create", "origin/feat", "origin/feat"},
		{"deleted on origin, br hotfix parks it", "feat", "br-hotfix", "origin/feat", "origin/feat"},
		{"deleted on origin, release parks it", "feat", "release", "origin/feat", "origin/feat"},
		{"deleted on origin, br merge deletes it again", "feat", "br-merge", "origin/feat", ""},
		{"local upstream deleted", "local", "sync", "", ""},
	} {
		check(tc)
	}
}

// status.showUntrackedFiles=no hides untracked files from status, but not from
// 'git add --all', so a check that read status let them be committed and pushed.
// git 2.39 refuses the value false outright, so there the failed status is what reads as work.
func TestTreeDirtyUntrackedHidden(t *testing.T) { // [dfh4g]
	_, clone := gittest.Repo(t)
	t.Chdir(clone)
	if err := os.WriteFile(filepath.Join(clone, "new.txt"), []byte("n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"no", "false", "normal", "all"} {
		gittest.Git(t, clone, "config", "status.showUntrackedFiles", value)
		a := newApp(newPrinter())
		if !a.treeDirty() || !a.commitPending() {
			t.Errorf("status.showUntrackedFiles=%s: treeDirty() = %v, commitPending() = %v, want both true", value, a.treeDirty(), a.commitPending())
		}
	}
}

// A git status that fails gave no output, which read as a clean tree, so every check before the commit let it through (2026120118561838).
func TestTreeDirtyStatusFails(t *testing.T) { // [dg3k4]
	_, clone := gittest.Repo(t)
	t.Chdir(clone)
	a := newApp(newPrinter())
	if a.treeDirty() {
		t.Fatal("treeDirty() = true on a clean clone, want false")
	}
	gittest.Git(t, clone, "config", "status.showUntrackedFiles", "bogus")
	if out, err := exec.Command("git", "status", "--porcelain", "--untracked-files=normal").CombinedOutput(); err == nil {
		t.Fatalf("git status took status.showUntrackedFiles=bogus, so nothing here fails: %s", out)
	}
	a = newApp(newPrinter())
	if !a.treeDirty() || !a.commitPending() {
		t.Errorf("with git status failing: treeDirty() = %v, commitPending() = %v, want both true", a.treeDirty(), a.commitPending())
	}
}

// A git diff that fails gave no output either, which read as no conflicts, so add staged the markers and marked the file resolved.
func TestConflictCheckFails(t *testing.T) { // [dh191]
	_, clone := gittest.Repo(t)
	file := filepath.Join(clone, "f.txt")
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("base\n")
	gittest.Git(t, clone, "add", "f.txt")
	gittest.Git(t, clone, "commit", "-q", "-m", "base")
	t.Chdir(clone)
	a := newApp(newPrinter())
	a.cmd.name, a.opt.message = "sync", "m"
	if err := a.cmdCommit(); err != nil {
		t.Errorf("cmdCommit() on a clean tree = %v, want no refusal", err)
	}

	write("mine\n")
	gittest.Git(t, clone, "stash", "-q")
	write("theirs\n")
	gittest.Git(t, clone, "commit", "-q", "-m", "theirs", "f.txt")
	pop := exec.Command("git", "stash", "pop", "-q")
	pop.Dir = clone
	if pop.Run() == nil {
		t.Fatal("the stash pop didn't conflict")
	}
	gittest.Git(t, clone, "config", "diff.orderFile", filepath.Join(clone, "missing"))
	if err := a.cmdCommit(); err == nil || !strings.Contains(err.Error(), "Couldn't check for unresolved conflicts") || !strings.Contains(err.Error(), "'gitsby sync'") {
		t.Errorf("cmdCommit() with git diff failing = %v, want a refusal that names the check and the command", err)
	}
	if gittest.Git(t, clone, "ls-files", "--unmerged") == "" {
		t.Error("cmdCommit staged the conflicted file")
	}
}

// gitSite is one git call or argument list in src-go: where it is, and the words
// after the subcommand, with "" for any that isn't a string literal.
type gitSite struct {
	at   string
	args []string
	in   string
}

// gitSites finds every argument list in src-go that runs git's sub, by parsing rather than by line, so global options ahead of it, -c and -C with their values, and a call split over lines all count. A list that starts with sub, or with global options and then sub, counts too, such as the ones diffArgs and releaseTags build. A list made at runtime isn't seen. in names the function a call hands the list to.
func gitSites(t *testing.T, sub string) []gitSite {
	t.Helper()
	lit := func(e ast.Expr) (string, bool) {
		b, ok := e.(*ast.BasicLit)
		if !ok || b.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(b.Value)
		return s, err == nil
	}
	// git's global options that take their value as the next word.
	valued := map[string]bool{"-C": true, "-c": true, "--git-dir": true, "--work-tree": true, "--namespace": true, "--config-env": true, "--super-prefix": true}
	fset := token.NewFileSet()
	var sites []gitSite
	for _, file := range binarySources(t) {
		f, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			var list []ast.Expr
			in := ""
			switch n := n.(type) {
			case *ast.CallExpr:
				list = n.Args
				switch fn := n.Fun.(type) {
				case *ast.Ident:
					in = fn.Name
				case *ast.SelectorExpr:
					in = fn.Sel.Name
				}
			case *ast.CompositeLit:
				list = n.Elts
			default:
				return true
			}
			if len(list) == 0 {
				return true
			}
			i := 0
			if first, _ := lit(list[0]); first == "git" {
				i = 1
			}
			for ; i < len(list); i++ {
				word, ok := lit(list[i])
				if !ok || !strings.HasPrefix(word, "-") {
					break
				}
				if valued[word] {
					i++
				}
			}
			if i >= len(list) {
				return true
			}
			if word, _ := lit(list[i]); word != sub {
				return true
			}
			site := gitSite{at: fset.Position(list[i].Pos()).String(), in: in}
			for _, e := range list[i+1:] {
				word, _ := lit(e)
				site.args = append(site.args, word)
			}
			sites = append(sites, site)
			return true
		})
	}
	return sites
}

// Every git status a check or the plan reads says which untracked files it wants,
// so the user's status.showUntrackedFiles can't hide one that add will take. "no"
// would hide them as the setting did.
func TestStatusNamesUntracked(t *testing.T) { // [dfh4h]
	sites := gitSites(t, "status")
	for _, site := range sites {
		if !slices.Contains(site.args, "--untracked-files=normal") && !slices.Contains(site.args, "--untracked-files=all") {
			t.Errorf("%s runs git status without --untracked-files=normal or all: %q", site.at, site.args)
		}
	}
	if len(sites) < 4 {
		t.Errorf("found %d git status calls, want at least 4; the search no longer finds them", len(sites))
	}
}

// diff.relative cut every git diff to the folder gitsby ran from, and a textconv
// driver whose output didn't change hid a staged edit from --quiet. So from sub/ an
// autostash conflict outside it went unseen and its markers were committed, and an
// edit staged outside it was "Nothing to commit".
func TestDiffReadsIgnoreDiffConfig(t *testing.T) { // [dfjwf]
	_, clone := gittest.Repo(t)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(clone, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(clone, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	write("f.txt", "base\n")
	write("sub/s.txt", "s\n")
	gittest.Git(t, clone, "add", "f.txt", "sub/s.txt")
	gittest.Git(t, clone, "commit", "-q", "-m", "base")
	gittest.Git(t, clone, "config", "diff.relative", "true")
	gittest.Git(t, clone, "config", "diff.same.textconv", "echo same <")
	write(".git/info/attributes", "f.txt diff=same\n")
	t.Chdir(filepath.Join(clone, "sub"))

	write("f.txt", "staged\n")
	gittest.Git(t, clone, "add", "f.txt")
	a := newApp(newPrinter())
	a.opt.staged = true
	if !indexDiffers() || !a.commitPending() {
		t.Errorf("an edit staged outside sub/: indexDiffers() = %v, commitPending() = %v, want both true", indexDiffers(), a.commitPending())
	}
	if got := changedPaths("--cached", "HEAD"); !slices.Contains(got, "f.txt") {
		t.Errorf("changedPaths(--cached HEAD) = %q, want f.txt in it", got)
	}
	if got := changedPaths("HEAD"); !slices.Contains(got, "f.txt") {
		t.Errorf("changedPaths(HEAD) = %q, want f.txt in it", got)
	}

	// A real conflict on f.txt, outside the folder this runs from.
	gittest.Git(t, clone, "commit", "-q", "-m", "ours")
	gittest.Git(t, clone, "checkout", "-q", "-b", "other", "HEAD~1")
	write("f.txt", "theirs\n")
	gittest.Git(t, clone, "commit", "-q", "-am", "theirs")
	gittest.Git(t, clone, "checkout", "-q", "main")
	merge := exec.Command("git", "merge", "-q", "other")
	merge.Dir = clone
	if merge.Run() == nil {
		t.Fatal("the merge didn't conflict")
	}
	a = newApp(newPrinter())
	if err := a.refuseConflicts("nothing was committed", "gitsby sync"); err == nil {
		t.Error("refuseConflicts saw no conflict outside sub/")
	}
}

// diff.ignoreSubmodules=all hid a submodule moved to another commit from git diff,
// though 'git add --all' stages it and git commit takes it, so the commit step said
// "Nothing to commit." and left it staged.
func TestDiffReadsSeeSubmoduleMove(t *testing.T) { // [dfjwh]
	origin, clone := gittest.Repo(t)
	child := filepath.Join(filepath.Dir(origin), "child")
	gittest.Git(t, filepath.Dir(origin), "init", "-q", "-b", "main", child)
	gittest.Git(t, child, "commit", "-q", "--allow-empty", "-m", "c1")
	gittest.Git(t, clone, "-c", "protocol.file.allow=always", "submodule", "-q", "add", child, "child")
	gittest.Git(t, clone, "commit", "-q", "-m", "add child")
	gittest.Git(t, filepath.Join(clone, "child"), "commit", "-q", "--allow-empty", "-m", "c2")
	gittest.Git(t, clone, "config", "diff.ignoreSubmodules", "all")
	gittest.Git(t, clone, "add", "child")
	t.Chdir(clone)
	if !indexDiffers() {
		t.Error("indexDiffers() = false with the submodule's move staged")
	}
	if got := changedPaths("--cached", "HEAD"); !slices.Contains(got, "child") {
		t.Errorf("changedPaths(--cached HEAD) = %q, want child in it", got)
	}
	// The sparse check's own --ignore-submodules=dirty still wins over the helper's.
	if err := os.WriteFile(filepath.Join(clone, "child", "dirt.txt"), []byte("d\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gittest.Git(t, clone, "reset", "-q")
	gittest.Git(t, filepath.Join(clone, "child"), "reset", "-q", "--hard", "HEAD~1")
	if got := changedPaths("--ignore-submodules=dirty"); len(got) != 0 {
		t.Errorf("changedPaths(--ignore-submodules=dirty) = %q with only untracked files in the submodule, want none", got)
	}
}

// A checkout that drops a submodule leaves its folder, in a linked worktree too, where git keeps the submodule's git dir under that worktree's own git dir. A repo made in the tree by hand, its git dir in the folder or apart, is the user's (2026120313535821).
func TestGoneSubmodules(t *testing.T) { // [dg51y]
	origin, clone := gittest.Repo(t)
	child := filepath.Join(filepath.Dir(origin), "child")
	gittest.Git(t, filepath.Dir(origin), "init", "-q", "-b", "main", child)
	gittest.Git(t, child, "commit", "-q", "--allow-empty", "-m", "c1")
	gittest.Git(t, clone, "branch", "nosub")
	gittest.Git(t, clone, "-c", "protocol.file.allow=always", "submodule", "-q", "add", child, "sub")
	gittest.Git(t, clone, "commit", "-q", "-m", "add sub")
	wt := filepath.Join(filepath.Dir(origin), "wt")
	gittest.Git(t, clone, "worktree", "add", "-q", "--detach", wt, "HEAD")
	gittest.Git(t, wt, "-c", "protocol.file.allow=always", "submodule", "-q", "update", "--init")
	gittest.Git(t, filepath.Dir(origin), "init", "-q", filepath.Join(clone, "nested"))
	gittest.Git(t, filepath.Dir(origin), "init", "-q", "--separate-git-dir", filepath.Join(filepath.Dir(origin), "apart.git"), filepath.Join(clone, "apart"))
	for _, dir := range []string{clone, wt} {
		if dir == clone {
			gittest.Git(t, dir, "checkout", "-q", "nosub")
		} else {
			gittest.Git(t, dir, "checkout", "-q", "--detach", "nosub")
		}
		t.Chdir(dir)
		a := newApp(newPrinter())
		if err := a.enterRepo(); err != nil || a.modulesDir == "" {
			t.Fatalf("enterRepo in %s: modulesDir %q, %v", dir, a.modulesDir, err)
		}
		if got := a.goneSubmodules([]string{"sub", "nested", "apart", "missing"}); !slices.Equal(got, []string{"sub"}) {
			t.Errorf("in %s: goneSubmodules = %q, want [sub]", dir, got)
		}
	}
	// Listed in the index's .gitmodules, as 'git submodule add' leaves it, it's the user's again.
	t.Chdir(clone)
	gittest.Git(t, clone, "-c", "protocol.file.allow=always", "submodule", "-q", "add", child, "sub")
	a := newApp(newPrinter())
	if err := a.enterRepo(); err != nil {
		t.Fatal(err)
	}
	if got := a.goneSubmodules([]string{"sub"}); len(got) != 0 {
		t.Errorf("with sub in .gitmodules: goneSubmodules = %q, want none", got)
	}
}

// A dropped submodule that was all its folder held shows in status as that folder, libs/ for libs/sub, and is no more work than the submodule's own folder, read from a subfolder too. Anything else in the folder is work (2026120313535821).
func TestGoneFolder(t *testing.T) { // [dg557]
	origin, clone := gittest.Repo(t)
	child := filepath.Join(filepath.Dir(origin), "child")
	gittest.Git(t, filepath.Dir(origin), "init", "-q", "-b", "main", child)
	gittest.Git(t, child, "commit", "-q", "--allow-empty", "-m", "c1")
	if err := os.MkdirAll(filepath.Join(clone, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(clone, "d", "f"), []byte("f\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gittest.Git(t, clone, "add", "d/f")
	gittest.Git(t, clone, "commit", "-q", "-m", "d")
	gittest.Git(t, clone, "branch", "nosub")
	gittest.Git(t, clone, "-c", "protocol.file.allow=always", "submodule", "-q", "add", child, "libs/sub")
	gittest.Git(t, clone, "commit", "-q", "-m", "add libs/sub")
	gittest.Git(t, clone, "checkout", "-q", "nosub")
	dirty := func(where string) bool {
		t.Helper()
		t.Chdir(filepath.Join(clone, where))
		a := newApp(newPrinter())
		if err := a.enterRepo(); err != nil {
			t.Fatal(err)
		}
		return a.treeDirty()
	}
	for _, where := range []string{".", "d"} {
		if dirty(where) {
			t.Errorf("from %q: treeDirty with only the dropped libs/sub in libs/, want clean", where)
		}
	}
	note := filepath.Join(clone, "libs", "note")
	if err := os.WriteFile(note, []byte("n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !dirty("d") {
		t.Error("treeDirty with a file beside the dropped libs/sub, want dirty")
	}
	if err := os.Remove(note); err != nil {
		t.Fatal(err)
	}
	gittest.Git(t, clone, "init", "-q", filepath.Join(clone, "libs", "hand"))
	if !dirty(".") {
		t.Error("treeDirty with a repo made by hand beside the dropped libs/sub, want dirty")
	}
}

// Every git diff read in src-go goes through diffArgs, so no new one can come back
// blind to the conflict or the edit [dfjwf] makes.
func TestDiffReadsUseDiffArgs(t *testing.T) { // [dfjwg]
	want := []string{"--no-relative", "--no-textconv", "--no-ext-diff", "--ignore-submodules=none"}
	helper := 0
	for _, site := range gitSites(t, "diff") {
		if slices.Equal(site.args, want) {
			helper++
			continue
		}
		t.Errorf("%s runs git diff without diffArgs: %q", site.at, site.args)
	}
	if helper != 1 {
		t.Errorf("found %d diffArgs bodies, want 1", helper)
	}
	found := 0
	for _, file := range binarySources(t) {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		found += strings.Count(string(src), "diffArgs(") - strings.Count(string(src), "func diffArgs(")
	}
	if found < 5 {
		t.Errorf("found %d diffArgs calls, want at least 5; the pattern no longer matches the source", found)
	}
}

// log.showSignature and column.ui changed what git's log and tag print, and gitsby took the change as its answer: a signature check as a pull request title, every tag as one. A read of commit or ref text goes through pinnedRead. Only a write, or a list shown to the user as git prints it, runs these bare. rev-list counts only where it prints commit text.
func TestPorcelainReadsPinned(t *testing.T) { // [dg5kp]
	writes := map[string][]string{
		"tag":    {"-a", "-s", "-u", "-d", "-f", "-m", "-F", "--annotate", "--sign", "--delete", "--force"},
		"branch": {"-d", "-D", "-m", "-M", "-c", "-C", "-f", "-u", "--delete", "--move", "--copy", "--force", "--set-upstream-to", "--unset-upstream", "--edit-description"},
	}
	formats := func(arg string) bool {
		return arg == "--oneline" || strings.HasPrefix(arg, "--format") || strings.HasPrefix(arg, "--pretty")
	}
	pinned := 0
	for _, sub := range []string{"log", "show", "whatchanged", "shortlog", "reflog", "tag", "branch", "rev-list"} {
		for _, site := range gitSites(t, sub) {
			switch {
			case site.in == "pinnedRead":
				pinned++
				continue
			case site.in == "inherit", len(site.args) > 0 && slices.Contains(writes[sub], site.args[0]):
				continue
			case sub == "rev-list" && !slices.ContainsFunc(site.args, formats):
				continue
			}
			t.Errorf("%s reads git %s without pinnedRead: %q", site.at, sub, site.args)
		}
	}
	if pinned < 1 {
		t.Errorf("found %d pinnedRead calls, want at least 1; the search no longer finds them", pinned)
	}
}

// Each of readPins is set the way it bit, in the global config. The read through pinnedRead comes back as it does without it, and the same read run bare doesn't, so a pin git stops honoring fails here. Then gitsby's own reads of the subject, the tags and the branch, under all of them at once. A pin with no case fails too.
func TestReadPinsHold(t *testing.T) { // [dg5kq]
	_, clone := gittest.Repo(t)
	t.Chdir(clone)
	gittest.Git(t, clone, "tag", "v1.0.0")
	gittest.Git(t, clone, "tag", "v1.4.0")
	// A gpgsig header git can't check still prints "No signature" ahead of the subject.
	tree := strings.TrimSpace(gittest.Git(t, clone, "rev-parse", "HEAD^{tree}"))
	parent := strings.TrimSpace(gittest.Git(t, clone, "rev-parse", "HEAD"))
	body := "tree " + tree + "\nparent " + parent + "\nauthor Ada <ada@example.test> 1764800000 +0000\ncommitter Ada <ada@example.test> 1764800000 +0000\ngpgsig -----BEGIN SSH SIGNATURE-----\n U1NIU0lH\n -----END SSH SIGNATURE-----\n\nCaf\u00e9 sign\u00e9\n"
	object := filepath.Join(t.TempDir(), "commit")
	if err := os.WriteFile(object, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	gittest.Git(t, clone, "update-ref", "HEAD", strings.TrimSpace(gittest.Git(t, clone, "hash-object", "-t", "commit", "-w", object)))
	hostile := map[string]struct {
		value string
		probe []string
	}{
		"log.showSignature":      {"true", []string{"log", "-1", "--format=%s"}},
		"column.ui":              {"always", []string{"tag", "--list"}},
		"i18n.logOutputEncoding": {"ISO-8859-1", []string{"rev-list", "-1", "--format=%s", "HEAD"}},
	}
	for _, pin := range readPins {
		if key, _, _ := strings.Cut(pin, "="); hostile[key].probe == nil {
			t.Errorf("readPins has %s, with no case here", key)
		}
	}
	global := filepath.Join(t.TempDir(), "gitconfig")
	all := ""
	for _, key := range slices.Sorted(maps.Keys(hostile)) {
		c := hostile[key]
		section, name, _ := strings.Cut(key, ".")
		line := "[" + section + "]\n\t" + name + " = " + c.value + "\n"
		all += line
		t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
		want := gittest.Git(t, clone, c.probe...)
		if err := os.WriteFile(global, []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("GIT_CONFIG_GLOBAL", global)
		if bare := gittest.Git(t, clone, c.probe...); bare == want {
			t.Errorf("%s=%s didn't change git %q, so the case no longer shows the pin doing anything", key, c.value, c.probe)
		}
		if got := gittest.Git(t, clone, pinnedRead(c.probe...)...); got != want {
			t.Errorf("under %s=%s, git %q through pinnedRead gave %q, want %q", key, c.value, c.probe, got, want)
		}
	}
	// tag.sort and column.tag reach git tag's list too.
	all += "[tag]\n\tsort = refname\n[column]\n\ttag = always\n"
	if err := os.WriteFile(global, []byte(all), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	if got := headSubject(); got != "Caf\u00e9 sign\u00e9" {
		t.Errorf("headSubject() = %q", got)
	}
	if got := releaseTags(); !slices.Equal(got, []string{"v1.4.0", "v1.0.0"}) {
		t.Errorf("releaseTags() = %q", got)
	}
	if got := newApp(newPrinter()).currentBranch(); got != "main" {
		t.Errorf("currentBranch() = %q", got)
	}
}

// git before 2.33 refuses rev-list's --no-commit-header, and pr create read the failed read as no commits. A stand-in git refuses it the way 2.32 does.
func TestHeadSubjectOldGit(t *testing.T) { // [dg5qs]
	_, clone := gittest.Repo(t)
	t.Chdir(clone)
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	want := strings.TrimSpace(gittest.Git(t, clone, "log", "-1", "--format=%s"))
	logCalls(t, "git", `for a in "$@"; do [ "$a" = --no-commit-header ] && { echo "fatal: unrecognized argument: --no-commit-header" >&2; exit 128; }; done; exec '`+gitPath+`' "$@"`)
	if got := headSubject(); got != want || want == "" {
		t.Errorf("headSubject() = %q, want %q", got, want)
	}
}

// A stopped am, pick, revert, merge, rebase or bisect was finished under gitsby's
// message, or left for its --continue to apply onto the branch gitsby switched to.
// Each state is made by real git, and named before anything else runs.
func TestPendingOpNamed(t *testing.T) { // [dfh53]
	write := func(dir, name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// src holds 2 commits, the first clashing with work's.
	stopped := func() string {
		_, clone := gittest.Repo(t)
		write(clone, "f.txt", "base\n")
		gittest.Git(t, clone, "add", "f.txt")
		gittest.Git(t, clone, "commit", "-q", "-m", "base")
		gittest.Git(t, clone, "checkout", "-q", "-b", "src")
		write(clone, "f.txt", "src\n")
		gittest.Git(t, clone, "commit", "-q", "-am", "c1")
		write(clone, "g.txt", "g\n")
		gittest.Git(t, clone, "add", "g.txt")
		gittest.Git(t, clone, "commit", "-q", "-m", "c2")
		gittest.Git(t, clone, "checkout", "-q", "-b", "work", "src~2")
		write(clone, "f.txt", "work\n")
		gittest.Git(t, clone, "commit", "-q", "-am", "w")
		return clone
	}
	mayFail := func(dir string, args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		_ = cmd.Run() // the stop is the point
	}
	resolve := func(dir string) {
		write(dir, "f.txt", "x\n")
		gittest.Git(t, dir, "add", "f.txt")
	}
	cases := []struct {
		state, want string
		setup       func(dir string)
	}{
		{"nothing stopped", "", func(string) {}},
		{"resolved merge", "merge", func(d string) { mayFail(d, "merge", "src"); resolve(d) }},
		{"stopped am", "am", func(d string) {
			gittest.Git(t, d, "format-patch", "-q", "-o", "../p", "src~2..src")
			mayFail(d, "am", "../p/0001-c1.patch", "../p/0002-c2.patch")
		}},
		{"resolved am -3", "am", func(d string) {
			gittest.Git(t, d, "format-patch", "-q", "-o", "../p", "src~2..src")
			mayFail(d, "am", "-3", "../p/0001-c1.patch", "../p/0002-c2.patch")
			resolve(d)
		}},
		{"resolved range pick", "cherry-pick", func(d string) { mayFail(d, "cherry-pick", "src~2..src"); resolve(d) }},
		{"range pick, pick 1 committed by hand", "cherry-pick", func(d string) {
			mayFail(d, "cherry-pick", "src~2..src")
			resolve(d)
			gittest.Git(t, d, "commit", "-q", "-m", "pick1")
		}},
		{"range revert, revert 1 committed by hand", "revert", func(d string) {
			gittest.Git(t, d, "checkout", "-q", "-b", "rv", "src")
			write(d, "f.txt", "y\n")
			gittest.Git(t, d, "commit", "-q", "-am", "y")
			mayFail(d, "revert", "--no-edit", "src~1", "src")
			resolve(d)
			gittest.Git(t, d, "commit", "-q", "-m", "rv1")
		}},
		{"rebase", "rebase", func(d string) { mayFail(d, "rebase", "src") }},
		{"apply rebase", "rebase", func(d string) { mayFail(d, "rebase", "--apply", "src") }},
		{"bisect without checkout", "bisect", func(d string) { gittest.Git(t, d, "bisect", "start", "--no-checkout", "work", "src~2") }},
	}
	for _, tc := range cases {
		dir := stopped()
		tc.setup(dir)
		// From a subfolder, where rev-parse answers with relative paths.
		sub := filepath.Join(dir, "sub")
		if err := os.MkdirAll(sub, 0o700); err != nil {
			t.Fatal(err)
		}
		t.Chdir(sub)
		a := newApp(newPrinter())
		a.cmd = command{name: "pullcom", mutating: true}
		if err := a.enterRepo(); err != nil || !a.inRepo || len(a.opPaths) != len(opFiles) {
			t.Fatalf("%s: enterRepo: inRepo %v, %d op paths, %v", tc.state, a.inRepo, len(a.opPaths), err)
		}
		op, found := pendingOp(a.opPaths)
		if op.name != tc.want || found != (tc.want != "") {
			t.Errorf("%s: pendingOp = %q, %v, want %q", tc.state, op.name, found, tc.want)
		}
		err := a.refusePendingOp()
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s: refused: %v", tc.state, err)
		case tc.want != "" && (err == nil || !strings.Contains(err.Error(), "A 'git "+tc.want+"' is in progress here.")):
			t.Errorf("%s: refusePendingOp = %v, want it to name git %s", tc.state, err, tc.want)
		}
		// Reading the state is how you see what to do about it.
		a.cmd = command{name: "status"}
		if err := a.refusePendingOp(); err != nil {
			t.Errorf("%s: status refused: %v", tc.state, err)
		}
	}
}

// Every mutating command refuses over a stopped operation, but for the few named
// as never committing, pulling, switching or merging here. repo create and connect
// commit the tree first, and finished a resolved merge or am under gitsby's message.
func TestPendingOpEveryCommitter(t *testing.T) { // [dfjzg]
	_, clone := gittest.Repo(t)
	gittest.Git(t, clone, "checkout", "-q", "-b", "side")
	if err := os.WriteFile(filepath.Join(clone, "f.txt"), []byte("side\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gittest.Git(t, clone, "add", "f.txt")
	gittest.Git(t, clone, "commit", "-q", "-m", "side")
	gittest.Git(t, clone, "checkout", "-q", "main")
	gittest.Git(t, clone, "merge", "-q", "--no-ff", "--no-commit", "side")
	t.Chdir(clone)
	seen := map[string]bool{}
	for _, u := range usages {
		if u.cmd == "raw" {
			continue // handed to the tool before any of this runs
		}
		// The fewest words each takes, and with a transport repo url mutates.
		var cmd command
		settled := false
		for _, tail := range [][]string{nil, {"ssh"}, {"x", "y"}, {"x", "y", "z"}} {
			opt, got, _, err := parseArgs(append(strings.Fields(u.cmd), tail...))
			if err == nil {
				if got, err = collapseCommand(got); err == nil {
					got, err = sortCommand(got, &opt)
				}
			}
			if err == nil && (!settled || got.mutating) {
				cmd, settled = got, true
			}
			if settled && cmd.mutating {
				break
			}
		}
		if !settled {
			t.Fatalf("%s: no argument list settles", u.cmd)
		}
		if !cmd.mutating || seen[cmd.name+" "+cmd.arg] {
			continue
		}
		seen[cmd.name+" "+cmd.arg] = true
		a := newApp(newPrinter())
		a.cmd = cmd
		if err := a.enterRepo(); err != nil {
			t.Fatal(err)
		}
		err := a.refusePendingOp()
		switch {
		case pendingOpFree(cmd.name) && err != nil:
			t.Errorf("%s: refused: %v", u.cmd, err)
		case !pendingOpFree(cmd.name) && (err == nil || !strings.Contains(err.Error(), "A 'git merge' is in progress here.")):
			t.Errorf("%s: refusePendingOp = %v, want the merge named", u.cmd, err)
		}
	}
	for _, name := range []string{"repo-create", "repo-connect", "pullcom", "br-switch", "release"} {
		if pendingOpFree(name) {
			t.Errorf("%s passes over a stopped operation", name)
		}
	}
	if len(seen) < 15 {
		t.Errorf("checked %d mutating commands, want at least 15; usages no longer settles them", len(seen))
	}
}

// A stop's advice names the command that ran, and reads back as that command, for
// every one that commits or pulls. --staged stays, since a rerun without it commits
// the whole tree. cmdCommit used to name pullcom for all of them,
// which commits but doesn't push, switch or open the PR.
func TestRerunNamesTheCommand(t *testing.T) { // [dfhh2]
	settle := func(argv ...string) (command, options) {
		t.Helper()
		opt, cmd, _, err := parseArgs(argv)
		if err == nil {
			cmd, err = collapseCommand(cmd)
		}
		if err == nil {
			cmd, err = sortCommand(cmd, &opt)
		}
		if err != nil {
			t.Fatalf("%v: %v", argv, err)
		}
		return cmd, opt
	}
	for _, tc := range []struct {
		argv []string
		want string
	}{
		{[]string{"pullcom", "msg1"}, "pullcom"},
		{[]string{"update", "-m", "msg1"}, "pullcom"},
		{[]string{"sync", "msg1"}, "sync"},
		{[]string{"sync", "--staged"}, "sync --staged"},
		{[]string{"pullcom", "--staged", "-m", "msg1"}, "pullcom --staged"},
		{[]string{"br", "switch", "feat1", "--staged"}, "br switch feat1 --staged"},
		{[]string{"pr", "create", "--staged", "title1"}, "pr create --staged"},
		{[]string{"release", "--staged", "v1.2.3"}, "release v1.2.3 --staged"},
		{[]string{"br", "create", "feat1"}, "br create feat1"},
		{[]string{"branch", "new", "feat1"}, "br create feat1"},
		{[]string{"br", "hotfix", "hotfix/fix1"}, "br hotfix hotfix/fix1"},
		{[]string{"br", "switch", "feat1"}, "br switch feat1"},
		{[]string{"br", "go"}, "br switch"},
		{[]string{"br", "merge", "msg1"}, "br merge"},
		{[]string{"br", "land", "-m", "msg1"}, "br merge"},
		{[]string{"pr", "create", "title1"}, "pr create"},
		{[]string{"pr", "new", "-m", "title1"}, "pr create"},
		{[]string{"release", "v1.2.3"}, "release v1.2.3"},
		{[]string{"release"}, "release"},
		{[]string{"repo", "connect", "o/n"}, "repo connect o/n"},
		{[]string{"repo", "create", "o/n"}, "repo create o/n"},
	} {
		cmd, opt := settle(tc.argv...)
		got := (&app{cmd: cmd, opt: opt}).rerunText()
		if got != meName+" "+tc.want {
			t.Errorf("%v: rerun is %q, want %q", tc.argv, got, meName+" "+tc.want)
			continue
		}
		back, backOpt := settle(strings.Fields(got)[1:]...)
		if back.name != cmd.name || backOpt.staged != opt.staged || (cmd.name != "pullcom" && cmd.name != "sync" && cmd.name != "br-merge" && back.arg != cmd.arg) {
			t.Errorf("%v: %q reads back as %+v, not %+v", tc.argv, got, back, cmd)
		}
		if strings.Contains(got, "msg1") || strings.Contains(got, "title1") {
			t.Errorf("%v: %q carries the message", tc.argv, got)
		}
	}
}

// git's lead, as git 2.51 writes it under LC_ALL=C, with the advice on and off.
func TestSparseAddPaths(t *testing.T) { // [dfhkc]
	lead := "The following paths and/or pathspecs matched paths that exist\noutside of your sparse-checkout definition, so will not be\nupdated in the index:\n"
	cases := []struct {
		stderr string
		want   []string
	}{
		{lead + "out/new.txt\nout/sub dir/b.txt\nhint: If you intend to update such entries, try one of the following:\nhint: * Use the --sparse option.\n", []string{"out/new.txt", "out/sub dir/b.txt"}},
		{lead + "out/new.txt\n", []string{"out/new.txt"}},
		{"warning: adding embedded git repository: sub\n" + lead + "out/a.txt\r\n", []string{"out/a.txt"}},
		{"fatal: Unable to create '/r/.git/index.lock': File exists.\n", nil},
		{"", nil},
	}
	for _, c := range cases {
		if got := sparseAddPaths(c.stderr); !slices.Equal(got, c.want) {
			t.Errorf("sparseAddPaths(%q) = %q, want %q", c.stderr, got, c.want)
		}
	}
}

// A dry run's add and remove lines are what it takes, quotes and spaces in a path
// included. Anything else 'git diff' had is left out.
func TestSkippedEdits(t *testing.T) { // [dfhkn]
	dry := "add 'in/a.txt'\nremove 'in/gone.txt'\r\nadd 'in/it's here.txt'\n"
	got := skippedEdits([]string{"in/a.txt", "in/gone.txt", "in/it's here.txt", "out/o.txt"}, dry)
	if want := []string{"out/o.txt"}; !slices.Equal(got, want) {
		t.Errorf("skippedEdits = %q, want %q", got, want)
	}
	if got := skippedEdits(nil, dry); got != nil {
		t.Errorf("skippedEdits with no edits = %q, want none", got)
	}
}

// The advice for a submodule the commit left out names the way to commit the older
// commit on purpose: stage it, then the same command with --staged, which has to
// parse. repo create and repo connect don't take --staged, so theirs is a commit by
// hand.
func TestBehindFixNamesStaged(t *testing.T) { // [dfnav]
	for _, argv := range [][]string{
		{"pullcom", "msg1"}, {"sync"}, {"br", "switch", "feat1"}, {"br", "create", "feat1"}, {"br", "hotfix", "hotfix/fix1"},
		{"br", "merge"}, {"pr", "create", "title1"}, {"release", "v1.2.3"}, {"repo", "connect", "o/n"}, {"repo", "create", "o/n"},
	} {
		opt, cmd, _, err := parseArgs(argv)
		if err == nil {
			cmd, err = collapseCommand(cmd)
		}
		if err == nil {
			cmd, err = sortCommand(cmd, &opt)
		}
		if err != nil {
			t.Fatalf("%v: %v", argv, err)
		}
		fix := (&app{cmd: cmd, opt: opt}).behindFix([]string{"/w/a b/child"})
		if !slices.Contains(fix, "  git add '/w/a b/child'") || !slices.Contains(fix, "  git submodule update") {
			t.Errorf("%v: %q lacks the add or the update", argv, fix)
			continue
		}
		last := strings.TrimSpace(fix[len(fix)-1])
		if cmd.name == "repo-create" || cmd.name == "repo-connect" {
			if !slices.Contains(fix, "  git commit") || strings.Contains(strings.Join(fix, "\n"), "--staged") {
				t.Errorf("%v: %q should commit by hand", argv, fix)
			}
			continue
		}
		words := strings.Fields(last)
		if len(words) < 2 || words[0] != meName {
			t.Errorf("%v: last line %q isn't a %s command", argv, last, meName)
			continue
		}
		backOpt, back, _, err := parseArgs(words[1:])
		if err == nil {
			back, err = collapseCommand(back)
		}
		if err == nil {
			back, err = sortCommand(back, &backOpt)
		}
		if err == nil {
			err = checkOptionsUsed(typedName(back), backOpt)
		}
		if err != nil || !backOpt.staged || back.name != cmd.name {
			t.Errorf("%v: %q reads back as %+v staged=%v (%v)", argv, last, back, backOpt.staged, err)
		}
	}
}
