// With submodule.recurse on, git's checkout resets each submodule it moves. That drops the edits to tracked files in it, and writes over an untracked file where the other commit has one of that name. A run that would do that is refused.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// subEdit is a submodule with edits or untracked files in it, by its path from the top, and the commits HEAD and the index have for it, "" for none.
type subEdit struct {
	path, head, index  string
	tracked, untracked bool
}

// What submodulesAt gives instead of a commit. plainFile is a file or symlink in place of the submodule or a folder above it, and otherSubmodule is another submodule in place of a folder above it.
const (
	plainFile      = "file"
	otherSubmodule = "submodule"
)

// gitAt is git in the submodule at dir, or in this repo for "".
func gitAt(dir string, args ...string) (string, bool) {
	if dir == "" {
		return runOutOK("git", args...)
	}
	return otherOutOK(dir, args...)
}

// editedSubmodules are the submodules of the repo at dir, "" for this one, with something in them to lose. It overrides submodule.<name>.ignore and status.showUntrackedFiles, since the checkout doesn't read either. The flag alone doesn't override the second inside a submodule. False when git can't say.
func editedSubmodules(dir string) ([]subEdit, bool) {
	out, ok := gitAt(dir, "-c", "status.relativePaths=false", "-c", "status.showUntrackedFiles=normal", "status", "--porcelain=v2", "-z", "--no-renames", "--ignore-submodules=none", "--untracked-files=normal")
	var edited []subEdit
	for _, entry := range strings.Split(out, "\x00") {
		// "1 <XY> S<c><m><u> <mH> <mI> <mW> <hH> <hI> <path>", as in treeDirty. m is M for edits to tracked files, a moved submodule of its own included, and u is U for untracked ones.
		f := strings.SplitN(entry, " ", 9)
		if len(f) != 9 || f[0] != "1" || !strings.HasPrefix(f[2], "S") {
			continue
		}
		s := subEdit{path: f[8], head: realCommit(f[6]), index: realCommit(f[7]), tracked: strings.Contains(f[2], "M"), untracked: strings.Contains(f[2], "U")}
		if s.tracked || s.untracked {
			edited = append(edited, s)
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

// submodulesAt is the commit ref records for each of these submodules of the repo at dir, or what is there instead. A submodule isn't in the map when ref doesn't have anything there. The folders above each one are listed too, since ls-tree prints nothing for libs/sub when libs is a file, the same as when there's no libs.
func submodulesAt(dir, ref string, edited []subEdit) (map[string]string, bool) {
	at := map[string]string{}
	if len(edited) == 0 { // ls-tree with no path lists everything
		return at, true
	}
	args := []string{"--literal-pathspecs", "ls-tree", "-z", "--full-tree", ref, "--"}
	for _, s := range edited {
		for i, c := range s.path {
			if c == '/' {
				args = append(args, s.path[:i])
			}
		}
		args = append(args, s.path)
	}
	out, ok := gitAt(dir, args...)
	if !ok {
		return at, false
	}
	readSubmodules(at, out, edited, func(a, b string) bool { return a == b })
	if len(at) == len(edited) {
		return at, true
	}
	// On macOS and Windows, a file Libs replaces the folder libs. ls-tree can't ignore case, so this reads the whole tree. git config fails when the setting isn't there, which means false.
	if fold, _ := gitAt(dir, "config", "--type=bool", "core.ignorecase"); fold != "true" {
		return at, true
	}
	if out, ok = gitAt(dir, "ls-tree", "-r", "-z", "--full-tree", ref); ok {
		readSubmodules(at, out, edited, strings.EqualFold)
	}
	return at, ok
}

// readSubmodules reads an ls-tree listing into the map, for each submodule the map doesn't have yet.
func readSubmodules(at map[string]string, listing string, edited []subEdit, same func(a, b string) bool) {
	parts := make([][]string, len(edited)) // once, since the listing can be the whole tree
	for i, s := range edited {
		parts[i] = strings.Split(s.path, "/")
	}
	for _, entry := range strings.Split(listing, "\x00") {
		meta, path, _ := strings.Cut(entry, "\t")
		f := strings.Fields(meta)
		if len(f) != 3 || f[1] == "tree" {
			continue
		}
		depth := strings.Count(path, "/") + 1
		for i, s := range edited {
			if at[s.path] != "" || depth > len(parts[i]) || !same(path, strings.Join(parts[i][:depth], "/")) {
				continue
			}
			switch {
			case f[1] == "blob":
				at[s.path] = plainFile
			case depth < len(parts[i]):
				at[s.path] = otherSubmodule
			case path == s.path: // git keeps the files in one that only changed case
				at[s.path] = f[2]
			}
		}
	}
}

// untrackedLost is the the submodule whose untracked files git would write over to move s, a submodule of the repo at dir, to next: s itself or one inside it, by its path from dir, or "" for none. False when git can't say.
func untrackedLost(dir string, s subEdit, next string) (string, bool) {
	if !s.untracked || next == "" { // git leaves the folder of one the other branch lacks
		return "", true
	}
	if next == plainFile || next == otherSubmodule { // git may keep them under another submodule, but there's no way to check ahead
		return s.path, true
	}
	in := filepath.Join(dir, filepath.FromSlash(s.path))
	// A dry run of the move, without the --reset git uses, since that's what writes over the files.
	if _, ok := otherOutOK(in, "read-tree", "-n", "-m", "-u", "--no-recurse-submodules", "HEAD", next); !ok {
		if _, have := otherOutOK(in, "cat-file", "-e", next+"^{commit}"); !have { // git stops that checkout itself
			return "", true
		}
		return s.path, true
	}
	// The dry run skips the submodules inside this one.
	if !pathExists(filepath.Join(in, ".gitmodules")) {
		return "", true
	}
	nested, ok := editedSubmodules(in)
	if !ok {
		return "", false
	}
	at, ok := submodulesAt(in, next, nested)
	if !ok {
		return "", false
	}
	for _, n := range nested {
		if at[n.path] == n.head {
			continue
		}
		if lost, ok := untrackedLost(in, n, at[n.path]); lost != "" || !ok {
			return s.path + "/" + lost, ok
		}
	}
	return "", true
}

// dropsEdits is what a checkout that moves the submodule from one commit to the other would lose, as the refusal lists it, or "" for nothing. One coming back from a branch without it keeps its untracked files, unless a pull or an earlier switch left its .git behind, which isn't checked yet. False when git can't say.
func (a *app) dropsEdits(s subEdit, from, next string) (string, bool) {
	if s.tracked {
		return s.path, true
	}
	if from == "" {
		return "", true
	}
	lost, ok := untrackedLost(a.workTop, s, next)
	if lost != "" {
		lost += untrackedNote
	}
	return lost, ok
}

const untrackedNote = " (untracked files)"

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

// refuseSubmoduleReset follows the command's checkouts, and refuses at the first that moves a submodule and loses something in it. A pull in between that moves the submodule keeps its edits, so it only changes what the next checkout moves it from.
func (a *app) refuseSubmoduleReset() error {
	walk := a.checkoutsAhead()
	if len(walk) == 0 || !a.submoduleRecurse() {
		return nil
	}
	const nothing = "Nothing was done."
	edited, ok := editedSubmodules("")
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
			if next, ok = submodulesAt("", ref, edited); !ok {
				return a.submodulesUnread(branch, nothing)
			}
		}
		var hit []string
		for _, s := range edited {
			// Carried along, one staged at the commit the other branch has stays as it is.
			if next[s.path] == at[s.path] || (carries && next[s.path] == s.index) {
				continue
			}
			lost, ok := a.dropsEdits(s, at[s.path], next[s.path])
			if !ok {
				return a.submodulesUnread(branch, nothing)
			}
			if lost != "" {
				hit = append(hit, lost)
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
	was, ok := submodulesAt("", "refs/heads/"+branch, edited)
	now, okNow := submodulesAt("", up, edited)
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
	edited, ok := editedSubmodules("")
	if !ok {
		return a.submodulesUnread(branch, kept)
	}
	if len(edited) == 0 {
		return nil
	}
	next, ok := submodulesAt("", ref, edited)
	if !ok {
		return a.submodulesUnread(branch, kept)
	}
	var hit []string
	for _, s := range edited {
		now := next[s.path]
		if now == s.head || now == s.index {
			continue
		}
		lost, ok := a.dropsEdits(s, s.head, now)
		if !ok {
			return a.submodulesUnread(branch, kept)
		}
		if lost != "" {
			hit = append(hit, lost)
		}
	}
	if len(hit) == 0 {
		return nil
	}
	return a.submoduleRefusal(branch, hit, kept)
}

func (a *app) submoduleRefusal(branch string, paths []string, kept string) error {
	fix := "Commit or stash the edits inside each submodule, then run this again."
	if slices.ContainsFunc(paths, func(p string) bool { return strings.HasSuffix(p, untrackedNote) }) {
		fix = "Commit or stash the edits inside each submodule, with 'git stash -u' for untracked files, then run this again."
	}
	return editsRefusal(a.checkoutDisp(branch), "submodule.recurse is on, so git also checks out the commit '"+branch+"' has for each submodule. It drops the edits there, and writes over untracked files in its way. '"+branch+"' has another commit for these submodules, or doesn't have them:", paths, kept, fix)
}

func (a *app) submodulesUnread(branch, kept string) error {
	return refusalBlock("Couldn't tell whether '"+a.checkoutDisp(branch)+"' would overwrite edits inside a submodule.", [][]string{
		noteLines("Why", "submodule.recurse is on, and git couldn't read the submodules here, or the commits '"+branch+"' has for them."),
		noteLines("Kept", kept),
		noteLines("Fix", "Run 'git status' until it works, then run this again."),
	}, nil)
}
