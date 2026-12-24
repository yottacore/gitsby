// --staged: commit what is staged and leave the rest where it is. Where git would refuse
// a step over the edits left, the run is refused before its plan. design.md, "--staged".

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// treeSplit is the working tree as --staged sees it, with paths from the top of
// the repo. A file staged and then edited again is in both lists.
type treeSplit struct {
	staged []string // goes into the commit
	left   []string // stays in the tree: unstaged edits and untracked files
}

// parseStatusZ reads 'git status --porcelain -z --no-renames'. Without renames
// every record is two status letters, a space and one path.
func parseStatusZ(out string) treeSplit {
	var split treeSplit
	for _, rec := range strings.Split(out, "\x00") {
		if len(rec) < 4 || rec[2] != ' ' {
			continue
		}
		x, y, name := rec[0], rec[1], rec[3:]
		switch x {
		case '?':
			split.left = append(split.left, name)
		case '!':
		default:
			if x != ' ' {
				split.staged = append(split.staged, name)
			}
			if y != ' ' {
				split.left = append(split.left, name)
			}
		}
	}
	return split
}

// readTreeSplit reads the tree, or gives why git couldn't. Every untracked file, not just its folder: a checkout or pull is refused over one file, and the plan lists them the same way.
func readTreeSplit() (split treeSplit, failure string) {
	out, failure := outputOf(toolCmd("git", "status", "--porcelain", "-z", "--no-renames", "--untracked-files=all"))
	return parseStatusZ(out), failure
}

// changedPaths is 'git diff --name-only' over args, with paths from the top.
func changedPaths(args ...string) []string {
	paths, _ := changedPathsOK(args...) // a list git can't give reads as empty
	return paths
}

// changedPathsOK is changedPaths that also says whether git could tell.
func changedPathsOK(args ...string) ([]string, bool) {
	out, ok := runOutOK("git", diffArgs(append([]string{"--name-only", "-z", "--no-renames"}, args...)...)...)
	var paths []string
	for _, name := range strings.Split(out, "\x00") {
		if name != "" {
			paths = append(paths, name)
		}
	}
	return paths, ok
}

// pathsInTheWay are the edited paths a step that changes these files runs into: the file itself, a file where the step needs a folder, or a file in a folder where it needs a file.
func pathsInTheWay(changed, edited []string) []string {
	files, folders := make(map[string]bool, len(changed)), map[string]bool{}
	for _, name := range changed {
		files[name] = true
		for folder := path.Dir(name); folder != "." && !folders[folder]; folder = path.Dir(folder) {
			folders[folder] = true
		}
	}
	var hit []string
	for _, name := range edited {
		blocked := files[name] || folders[name]
		for folder := path.Dir(name); folder != "." && !blocked; folder = path.Dir(folder) {
			blocked = files[folder]
		}
		if blocked {
			hit = append(hit, name)
		}
	}
	return hit
}

// editsInTheWay are the edits git would write over to make the changes 'git diff' has for args, and whether git could say. git leaves a submodule's own files alone, so one with edits inside isn't counted, and refuseSubmoduleReset handles the case where it doesn't. It does stop on one whose move is staged, and on a plain file where a submodule goes.
func (a *app) editsInTheWay(edited []string, args ...string) ([]string, bool) {
	changed, ok := changedPathsOK(args...)
	hit := pathsInTheWay(changed, edited)
	if len(hit) == 0 {
		return hit, ok
	}
	files, ok := changedPathsOK(append([]string{"--ignore-submodules=all"}, args...)...)
	blocked := pathsInTheWay(files, hit)
	return slices.DeleteFunc(hit, func(name string) bool {
		return a.isFolder(name) && !slices.Contains(blocked, name) && !slices.Contains(a.split.staged, name)
	}), ok
}

func (a *app) isFolder(name string) bool {
	fi, err := os.Lstat(filepath.Join(a.workTop, name)) // #nosec G703 -- only asks if it is a folder
	return err == nil && fi.IsDir()
}

// autostash is the pull's stash flag. Under --staged there is none: git reapplies its autostash without --index, so whatever was staged would come back unstaged and the commit after the pull would take nothing.
func (a *app) autostash() []string {
	if a.opt.staged {
		return nil
	}
	return []string{"--autostash"}
}

// stagedPreflight walks the steps of the command, in order, and refuses where git would stop on the edits --staged leaves in the tree. Up front, because the checkouts come after the commit and the push. Without --staged only a tree carried to another branch has edits left at a checkout, and git drops some of those without a word.
func (a *app) stagedPreflight() error {
	if !a.opt.staged && (!a.carriesTree() || len(a.checkoutsAhead()) == 0) {
		return nil
	}
	split, failure := readTreeSplit()
	if failure != "" {
		return refusalBlock("Couldn't tell what is staged, so nothing was done.", [][]string{
			noteLines("Why", "git status failed: "+failure),
			noteLines("Fix", "Run 'git status' until it works, then run this again."),
		}, nil)
	}
	a.split = &split
	left := split.left
	all := slices.Concat(split.staged, left)
	slices.Sort(all)
	all = slices.Compact(all) // one staged and then edited again is in both
	current := a.currentBranch()
	switch a.cmd.name {
	case "pullcom", "sync", "pr":
		// pr create parks like sync. The host call after it names its branch, so
		// neither gh nor tea looks at the tree.
		return a.stagedPullCheck(current, all)
	case "release":
		return a.stagedReleaseCheck(current, all, left)
	case "br-create", "br-hotfix":
		base := a.mergeTarget()
		if a.cmd.name == "br-hotfix" {
			base = a.defaultBranch()
		}
		if !a.carriesTree() {
			return a.stagedMoveCheck(base, all, left)
		}
		// Nothing is committed here, so all of it rides along, the staged part too.
		if current != base {
			if err := a.stagedCheckoutCheck(base, all, false); err != nil {
				return err
			}
		}
		if !a.opt.staged { // the pull stashes around it
			return nil
		}
		return a.stagedPullCheck(base, all)
	case "br-switch":
		target := a.switchTarget()
		if current == target {
			return nil
		}
		return a.stagedMoveCheck(target, all, left)
	case "br-merge":
		if err := a.stagedMoveCheck(a.branchTarget(current), all, left); err != nil {
			return err
		}
		// The back-merge checks dev out too. What main has by then is read as the index, which is right unless the merge itself touches one of these.
		dev := a.mergeTarget()
		if a.isHotfixBranch("") && dev != a.defaultBranch() && (a.branchExistsLocal(dev) || a.branchExistsRemote(dev)) {
			if err := a.stagedCheckoutCheck(dev, left, true); err != nil {
				return err
			}
			return a.stagedPullCheck(dev, left)
		}
	}
	return nil
}

// stagedMoveCheck is the park and move every branch command shares: pull, commit the staged part, check the target out, and pull it.
func (a *app) stagedMoveCheck(target string, all, left []string) error {
	if err := a.stagedPullCheck(a.currentBranch(), all); err != nil {
		return err
	}
	if err := a.stagedCheckoutCheck(target, left, true); err != nil {
		return err
	}
	return a.stagedPullCheck(target, left)
}

// stagedReleaseCheck follows cmdRelease's checkouts, with the index standing in for the branch being left. A file that passes is the same on every branch read so far. A resumed release goes straight to the default branch.
func (a *app) stagedReleaseCheck(current string, all, left []string) error {
	here := current
	if a.mergeTarget() == "dev" && here != "dev" && !a.rel.resume {
		if err := a.stagedMoveCheck("dev", all, left); err != nil {
			return err
		}
		here = "dev"
	} else if err := a.stagedPullCheck(current, all); err != nil {
		return err
	}
	mainBranch := a.defaultBranch()
	if here != mainBranch {
		if err := a.stagedCheckoutCheck(mainBranch, left, true); err != nil {
			return err
		}
	}
	return a.stagedPullCheck(mainBranch, left)
}

// stagedPullCheck: a fast-forward with no stash is refused when it would change a file that has edits here. Only the merge of a fetched upstream can be read ahead; a pull from another remote is git's to refuse.
func (a *app) stagedPullCheck(branch string, edited []string) error {
	if len(edited) == 0 || !a.opt.fetch || a.isOffline() {
		return nil
	}
	up := a.upstreamOf(branch)
	if !strings.HasPrefix(up.full, "refs/remotes/origin/") && !strings.HasPrefix(up.full, "refs/heads/") {
		return nil
	}
	from := "HEAD"
	if branch != a.currentBranch() {
		// One with no local copy yet is checked out at origin's tip, so it has nothing to pull.
		if !a.branchExistsLocal(branch) {
			return nil
		}
		from = "refs/heads/" + branch
	}
	hit, _ := a.editsInTheWay(edited, from+"..."+up.full) // with no answer, the pull says why
	if len(hit) == 0 {
		return nil
	}
	pull := "git " + strings.Join(pullArgsFor(up), " ")
	return editsRefusal(pull, "Those files changed on '"+up.short+"', or are in the way of a file there, and they have edits here. With --staged nothing is stashed around the pull, since git's stash puts staged work back unstaged:", hit, "Nothing was done.", "Commit or stash those files with raw git, then run this again.")
}

// stagedCheckoutCheck: git refuses a checkout that would overwrite a file with edits. fromIndex reads the branch being left as the commit of the index, which is what it is once the staged part is committed. Otherwise it is HEAD, and the staged part rides along, as br create from main or dev carries it.
func (a *app) stagedCheckoutCheck(target string, edited []string, fromIndex bool) error {
	if len(edited) == 0 {
		return nil
	}
	ref := "refs/heads/" + target
	if !a.branchExistsLocal(target) {
		if !a.branchExistsRemote(target) {
			return nil
		}
		ref = "refs/remotes/origin/" + target
	}
	args, fix := []string{"HEAD", ref}, "Commit or stash those files with raw git, then run this again."
	if fromIndex {
		args, fix = []string{"--cached", ref}, "Stage them too, so they are committed, or commit or stash them with raw git. Then run this again."
	} else if !a.headHasCommit() {
		// No HEAD to compare, and no stash either. git writes all the target has, less what the index has the same.
		args, fix = []string{"--cached", "--diff-filter=a", ref}, "Commit those files with raw git, or move them away, then run this again."
	}
	hit, ok := a.editsInTheWay(edited, args...)
	if !ok {
		return refusalBlock("Couldn't tell whether '"+a.checkoutDisp(target)+"' would overwrite edits here, so nothing was done.", [][]string{
			noteLines("Why", "git couldn't compare the files here with '"+target+"'."),
			noteLines("Fix", "'git diff --stat "+strings.Join(args, " ")+"' says what is wrong. Run this again once that works."),
		}, nil)
	}
	if len(hit) > 0 && !fromIndex {
		// git takes one staged the same as the target has it, a submodule with edits inside included, but not a file where HEAD has a folder.
		if differs, ok := changedPathsOK("--cached", ref); ok {
			hit = slices.DeleteFunc(hit, func(name string) bool {
				wasFolder := !a.isFolder(name) && slices.ContainsFunc(a.split.staged, func(gone string) bool { return strings.HasPrefix(gone, name+"/") })
				return slices.Contains(a.split.staged, name) && !wasFolder && !slices.Contains(differs, name) && (!slices.Contains(a.split.left, name) || a.isFolder(name))
			})
		}
	}
	if len(hit) == 0 {
		return nil
	}
	edits := "they have edits here"
	if a.opt.staged {
		edits = "they have edits that --staged leaves in the tree"
	}
	return editsRefusal(a.checkoutDisp(target), "Those files are different on '"+target+"', or in the way of a file there, and "+edits+":", hit, "Nothing was done.", fix)
}

// editsRefusal is the refusal of a step that would write over edits.
func editsRefusal(step, why string, files []string, kept, fix string) error {
	const most = 10
	whyLines := []string{why}
	for i, path := range files {
		if i == most {
			whyLines = append(whyLines, "  ... and "+strconv.Itoa(len(files)-most)+" more")
			break
		}
		whyLines = append(whyLines, "  "+path)
	}
	return refusalBlock("'"+step+"' would overwrite edits here.", [][]string{
		noteLines("Why", whyLines...),
		noteLines("Kept", kept),
		noteLines("Fix", fix),
	}, nil)
}

// previewSplit lists, under the commit step, what goes in and what stays.
func (a *app) previewSplit() {
	if len(a.split.staged) == 0 {
		a.out.clean(planPad + "  nothing is staged, so nothing is committed")
	} else {
		a.out.clean(planPad + "  Changes to commit:")
		a.showLinesAt(planPad+"    ", a.split.staged)
	}
	if len(a.split.left) > 0 {
		a.out.clean(planPad + "  Changes to leave alone:")
		a.showLinesAt(planPad+"    ", a.split.left)
	}
}
