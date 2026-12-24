// With submodule.recurse on, git's checkout resets each submodule it moves, and the edits to tracked files in it are gone. A run that would do that is refused.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"maps"
	"path/filepath"
	"strings"
)

// subEdit is a submodule with edits to tracked files in it, by its path from the top, and the commits HEAD and the index have for it, "" for none.
type subEdit struct {
	path, head, index string
}

// editedSubmodules asks past submodule.<name>.ignore, since the checkout doesn't read it. False when git can't say.
func editedSubmodules() ([]subEdit, bool) {
	out, ok := runOutOK("git", "-c", "status.relativePaths=false", "status", "--porcelain=v2", "-z", "--no-renames", "--ignore-submodules=none", "--untracked-files=normal")
	var edited []subEdit
	for _, entry := range strings.Split(out, "\x00") {
		// "1 <XY> S<c><m><u> <mH> <mI> <mW> <hH> <hI> <path>", as in treeDirty. m is M for edits to tracked files, a moved submodule of its own included.
		f := strings.SplitN(entry, " ", 9)
		if len(f) == 9 && f[0] == "1" && strings.HasPrefix(f[2], "S") && strings.Contains(f[2], "M") {
			edited = append(edited, subEdit{path: f[8], head: realCommit(f[6]), index: realCommit(f[7])})
		}
	}
	return edited, ok
}

// realCommit is the hash, or "" for the all-zero one git gives where there's none.
func realCommit(hash string) string {
	if strings.Trim(hash, "0") == "" {
		return ""
	}
	return hash
}

// parkedCommit is what the branch being left has for the submodule once this run's commit is in. Without --staged, add --all takes the commit it's checked out on, unless leaveOutSubmodules would leave it out. The pull before that puts it back on the index's.
func (a *app) parkedCommit(s subEdit) string {
	if a.opt.staged {
		return s.index
	}
	out, ok := s.index, true
	if !a.opt.fetch || a.isOffline() || !a.hasUpstream() {
		out, ok = otherOutOK(filepath.Join(a.workTop, s.path), "rev-parse", "HEAD")
	}
	if !ok || out == s.head || (s.head != "" && a.gitlinkBehind(s.path, out, s.head)) {
		return s.head
	}
	return out
}

// submodulesAt is the commit ref records for each of these submodules. One it doesn't have isn't in the map.
func submodulesAt(ref string, edited []subEdit) (map[string]string, bool) {
	args := []string{"--literal-pathspecs", "ls-tree", "-z", "--full-tree", ref, "--"}
	for _, s := range edited {
		args = append(args, s.path)
	}
	out, ok := runOutOK("git", args...)
	at := map[string]string{}
	for _, entry := range strings.Split(out, "\x00") {
		meta, path, _ := strings.Cut(entry, "\t")
		if f := strings.Fields(meta); len(f) == 3 && f[1] == "commit" {
			at[path] = f[2]
		}
	}
	return at, ok
}

// tipRef is the ref a checkout of the branch goes to: the one here, else origin's, else "".
func (a *app) tipRef(branch string) string {
	switch {
	case a.branchExistsLocal(branch):
		return "refs/heads/" + branch
	case a.branchExistsRemote(branch):
		return "refs/remotes/origin/" + branch
	}
	return ""
}

// refuseSubmoduleReset follows the command's checkouts, and refuses at the first that moves a submodule with edits. A pull in between updates the submodule and keeps its edits, so it only changes what the next checkout moves it from.
func (a *app) refuseSubmoduleReset() error {
	walk := a.checkoutsAhead()
	if len(walk) == 0 || !a.submoduleRecurse() {
		return nil
	}
	const nothing = "Nothing was done."
	edited, ok := editedSubmodules()
	if !ok {
		return a.submodulesUnread(walk[0], nothing)
	}
	if len(edited) == 0 {
		return nil
	}
	start, carries := a.currentBranch(), a.carriesTree()
	at := map[string]string{}
	for _, s := range edited {
		at[s.path] = s.head
		if !carries && a.cmd.name != "pr" {
			at[s.path] = a.parkedCommit(s)
		}
	}
	if !carries && (a.cmd.name != "pr" || !a.prOkMoves()) {
		a.pullSubmodules(at, start, edited)
	}
	seen := map[string]map[string]string{start: maps.Clone(at)}
	if a.cmd.name == "release" { // it ends on dev, then goes back to where it started
		if a.mergeTarget() == "dev" {
			walk = append(walk, "dev")
		}
		walk = append(walk, start)
	}
	here := start
	for _, branch := range walk {
		ref := a.tipRef(branch)
		if branch == here || ref == "" {
			continue
		}
		next, been := seen[branch]
		if !been {
			if next, ok = submodulesAt(ref, edited); !ok {
				return a.submodulesUnread(branch, nothing)
			}
		}
		var hit []string
		for _, s := range edited {
			// Carried along, one staged at the commit the other branch has stays as it is.
			if next[s.path] != at[s.path] && (!carries || next[s.path] != s.index) {
				hit = append(hit, s.path)
			}
		}
		if len(hit) > 0 {
			return a.submoduleRefusal(branch, hit, nothing)
		}
		at, here = maps.Clone(next), branch
		if !been {
			a.pullSubmodules(at, branch, edited)
			seen[branch] = maps.Clone(at)
		}
	}
	return nil
}

// pullSubmodules updates at with what a pull of the branch brings in. A pull from another remote can't be read ahead, so guardSubmodules has to catch what follows it.
func (a *app) pullSubmodules(at map[string]string, branch string, edited []subEdit) {
	up := a.upstreamOf(branch).full
	if !a.opt.fetch || a.isOffline() || !a.branchExistsLocal(branch) || (!strings.HasPrefix(up, "refs/remotes/origin/") && !strings.HasPrefix(up, "refs/heads/")) || !a.isAncestor("refs/heads/"+branch, up) {
		return
	}
	was, ok := submodulesAt("refs/heads/"+branch, edited)
	now, okNow := submodulesAt(up, edited)
	if !ok || !okNow {
		return
	}
	for _, s := range edited {
		if now[s.path] != was[s.path] {
			at[s.path] = now[s.path]
		}
	}
}

// guardSubmodules asks again right before each checkout, for what the plan couldn't know: a conflict that sends the run back, a merge made on the git host, or an edit made while the prompt sat.
func (a *app) guardSubmodules(branch string) error {
	ref := a.tipRef(branch)
	if ref == "" || !a.submoduleRecurse() {
		return nil
	}
	const kept = "The run stopped before that checkout, and the edits weren't touched."
	edited, ok := editedSubmodules()
	if !ok {
		return a.submodulesUnread(branch, kept)
	}
	if len(edited) == 0 {
		return nil
	}
	next, ok := submodulesAt(ref, edited)
	if !ok {
		return a.submodulesUnread(branch, kept)
	}
	var hit []string
	for _, s := range edited {
		if now := next[s.path]; now != s.head && now != s.index {
			hit = append(hit, s.path)
		}
	}
	if len(hit) == 0 {
		return nil
	}
	return a.submoduleRefusal(branch, hit, kept)
}

func (a *app) submoduleRefusal(branch string, paths []string, kept string) error {
	return editsRefusal(a.checkoutDisp(branch), "submodule.recurse is on, so git also checks out the commit '"+branch+"' has for each submodule, and drops the edits there. These submodules have edits, and '"+branch+"' has another commit for them, or doesn't have them:", paths, kept, "Commit or stash the edits inside each submodule, then run this again.")
}

func (a *app) submodulesUnread(branch, kept string) error {
	return refusalBlock("Couldn't tell whether '"+a.checkoutDisp(branch)+"' would overwrite edits inside a submodule.", [][]string{
		noteLines("Why", "submodule.recurse is on, and git couldn't read the submodules here, or the commits '"+branch+"' has for them."),
		noteLines("Kept", kept),
		noteLines("Fix", "Run 'git status' until it works, then run this again."),
	}, nil)
}
