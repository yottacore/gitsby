// The writing half: the commit/pull/push core that pullcom, sync and the branch
// commands compose their own recipes from, plus prune's executor. Every step
// re-asks the repo what state it is in, so a plan that sat at a prompt still
// skips whatever no longer applies.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"cmp"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

func (a *app) cmdCommit() error {
	// Never stage a conflicted tree. 'git add --all' marks a conflicted file resolved, so the markers themselves would be committed, and then pushed by sync. Ordinary use reaches this: a pull whose autostash reapply conflicts still exits 0, so nothing upstream of here notices.
	if err := a.refuseConflicts("nothing was committed", a.rerunText()); err != nil {
		return err
	}
	if a.opt.staged {
		if !indexDiffers() {
			a.out.status("Nothing staged, so nothing was committed.")
			return nil
		}
	} else {
		if err := a.step("git", "add", "--all"); err != nil {
			return err
		}
		// The index, not status: a submodule with its own edits or untracked files shows in status, but add stages nothing for it, and the commit would fail.
		staged, differs := stagedRaw()
		left, err := a.leaveOutSubmodules(stagedGitlinks(staged))
		if err != nil {
			return err
		}
		if left {
			differs = indexDiffers()
		}
		if !differs {
			a.out.status("Nothing to commit.")
			return nil
		}
	}
	switch {
	case a.opt.message != "":
		return a.commitStep("-m", a.opt.message)
	case a.opt.quiet:
		return a.commitStep("-m", meName+" "+a.stamp) // quiet mode can't open an editor
	default:
		return a.commitStep()
	}
}

// commitStep runs git commit, shown as the plan shows it. With diff.ignoreSubmodules=all and only a submodule move staged, git 2.39's commit said there was nothing to commit and exited 1, though 2.51's takes it and the decision above reads the index with --ignore-submodules=none (2026120118561853).
func (a *app) commitStep(args ...string) error {
	if len(args) == 0 {
		defer holdInterrupts()() // no message, so git opens the editor
	}
	disp := stepDisp("git", append([]string{"commit"}, args...)...)
	return a.stepAs(disp, disp, "git", append([]string{"-c", "diff.ignoreSubmodules=none", "commit"}, args...)...)
}

func (a *app) cmdPull() error {
	// --autostash, so a failed pull leaves the tree as it was, not work in the stash.
	// Offline skips the pull, since pullcom is the only way to commit; --no-fetch skips
	// it too.
	switch {
	case !a.opt.fetch:
		a.out.status("Skipping the pull (--no-fetch).")
	case a.isOffline():
		a.out.status("WARNING: Remote unreachable; skipping the pull. Local changes still get committed.")
	case a.hasUpstream():
		return a.pullStep(a.autostash()...)
	case a.goneUpstream() != "":
		a.out.status("'" + a.goneUpstream() + "' is gone; nothing to pull.")
	default:
		a.out.status("No upstream configured for this branch; nothing to pull.")
	}
	return nil
}

// opFiles are what git keeps in the git dir while an operation is stopped partway,
// in the order pendingOp checks them. The rebase goes first, so a merge or pick it
// stopped on is named as the rebase, which is what has to be finished or dropped.
// The sequencer outlives CHERRY_PICK_HEAD once a pick in a range is committed by
// hand, and its todo says which command it belongs to.
var opFiles = []string{"rebase-merge", "rebase-apply", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "sequencer", "BISECT_LOG"}

// stoppedOp is a git operation stopped partway: the command that started it, and the arguments that finish it and that drop it. A bisect has nothing to finish.
type stoppedOp struct {
	name, finish, drop string
}

// pendingOp names the operation git has stopped partway here, if any. paths line up with opFiles.
func pendingOp(paths []string) (stoppedOp, bool) {
	exists := func(p string) bool { _, err := os.Lstat(p); return err == nil }
	for i, p := range paths {
		if i >= len(opFiles) || !exists(p) {
			continue
		}
		switch opFiles[i] {
		case "rebase-apply":
			if exists(filepath.Join(p, "applying")) {
				return stoppedOp{"am", "--continue", "--abort"}, true
			}
			return stoppedOp{"rebase", "--continue", "--abort"}, true
		case "rebase-merge":
			return stoppedOp{"rebase", "--continue", "--abort"}, true
		case "MERGE_HEAD":
			return stoppedOp{"merge", "--continue", "--abort"}, true
		case "CHERRY_PICK_HEAD":
			return stoppedOp{"cherry-pick", "--continue", "--abort"}, true
		case "REVERT_HEAD":
			return stoppedOp{"revert", "--continue", "--abort"}, true
		case "sequencer":
			// No todo to read: take it as a cherry-pick, the usual one.
			todo, _ := os.ReadFile(filepath.Join(p, "todo"))
			if word, _, _ := strings.Cut(strings.TrimSpace(string(todo)), " "); word == "revert" {
				return stoppedOp{"revert", "--continue", "--abort"}, true
			}
			return stoppedOp{"cherry-pick", "--continue", "--abort"}, true
		case "BISECT_LOG":
			return stoppedOp{"bisect", "", "reset"}, true
		}
	}
	return stoppedOp{}, false
}

// pendingOpFree: the mutating commands that never commit, pull, switch or merge in this work tree, so a stopped operation is none of their business. Named by exception, so a new mutating command is refused. repo create and connect aren't here: both commit the tree before they push it.
func pendingOpFree(name string) bool {
	switch name {
	case "repo-clone", "repo-url", "account-apply", "account-set", "account-unset":
		return true
	}
	return false
}

// abortLine is the command that drops a stopped merge, cherry-pick or revert, for pasting. With submodule.recurse on, the abort's reset drops the edits in every submodule, so the line turns it off as mergeAbortArgs does.
func (a *app) abortLine(op string) string {
	if a.recurseSet() {
		return pasteLine(runtime.GOOS, "git", "-c", "submodule.recurse=false", op, "--abort")
	}
	return pasteLine(runtime.GOOS, "git", op, "--abort")
}

// refusePendingOp stops a command that commits, pulls, switches or merges while git has an operation stopped partway. Run over one, a commit takes the half-done work under gitsby's message, and a switch leaves the rest of a range for --continue to apply onto the next branch.
func (a *app) refusePendingOp() error {
	if !a.inRepo || !a.cmd.mutating || pendingOpFree(a.cmd.name) {
		return nil
	}
	op, found := pendingOp(a.opPaths)
	if !found {
		return nil
	}
	why := "git stopped partway through it. A commit, pull or switch now would take in its half-done work, or leave the rest to land on another branch."
	drop := pasteLine(runtime.GOOS, "git", op.name, op.drop)
	if slices.Contains([]string{"merge", "cherry-pick", "revert"}, op.name) { // rebase and am keep the edits by themselves
		drop = a.abortLine(op.name)
	}
	fix := []string{"Finish it:", "  " + pasteLine(runtime.GOOS, "git", op.name, op.finish), "Or drop it:", "  " + drop}
	if op.finish == "" {
		why = "A switch or commit now moves HEAD off what it is testing, and 'git bisect reset' moves it back."
		fix = []string{"End it:", "  " + drop}
	}
	return refusalBlock("A '"+pasteLine(runtime.GOOS, "git", op.name)+"' is in progress here.", [][]string{
		noteLines("Why", why),
		noteLines("Fix", append(fix, "Then run this again.")...),
	}, nil)
}

// refuseConflicts stops on any unmerged path, and names the stash git kept. stopped says what didn't happen, and rerun is the command to run once they're settled. A diff that failed isn't a clean one, or add would stage the markers.
func (a *app) refuseConflicts(stopped, rerun string) error {
	out, ok := runOutOK("git", diffArgs("--name-only", "--diff-filter=U")...)
	if !ok {
		return usagef("Couldn't check for unresolved conflicts, since 'git diff' failed; %s. Run it to see why, then run '%s' again.", stopped, rerun)
	}
	if out == "" {
		return nil
	}
	a.out.clean("")
	a.out.status("Unresolved conflicts; " + stopped + ":")
	a.showLines(splitLines(out))
	if a.opt.staged { // nothing was stashed
		return usagef("Resolve those, then run '%s' again.", rerun)
	}
	return usagef("Resolve those, then run '%s' again. Git also kept your pre-pull tree - see 'git stash list'.", rerun)
}

// behindFix is how to go on from the submodules the commit left out: check out the
// commits the branch records, or commit the older ones by staging them and running
// the command again with --staged, which commits the index as it is. repo create and
// repo connect don't take --staged, so there the commit is by hand.
func (a *app) behindFix(paths []string) []string {
	fix := []string{"To check out the recorded commit:", "  git submodule update", "To commit the older one on purpose:", "  " + submoduleAddLine(runtime.GOOS, paths)}
	if !slices.Contains(stagedCmds, typedName(a.cmd)) {
		return append(fix, "  git commit", "Then run this again.")
	}
	return append(fix, "  "+a.rerunText()+" --staged")
}

// submoduleAddLine takes the platform, so the Windows line is testable from either.
func submoduleAddLine(goos string, paths []string) string {
	return pasteLine(goos, "git add", paths...)
}

// goneFix: submodule add writes the .gitmodules entry, after which the next run's add takes the folder as a submodule.
func (a *app) goneFix() []string {
	return []string{"To keep it as a submodule:", "  git submodule add <url> <folder>", "Then run this again."}
}

// submoduleUpdateArgs is the update git pull runs after its merge when submodule.recurse is set.
var submoduleUpdateArgs = []string{"submodule", "update", "--recursive", "--checkout"}

// pullStep is the pull for a branch with an upstream. git merge never reads submodule.recurse, so a merge standing in for git pull is followed by the update git pull runs with it set (2026112118463121). A failed update only warns, as the commit already leaves out a submodule that is still behind.
func (a *app) pullStep(extra ...string) error {
	args := a.pullArgs(extra...)
	if err := a.step("git", args...); err != nil {
		return err
	}
	if args[0] != "merge" || !a.submoduleRecurse() {
		return nil
	}
	if err := a.step("git", submoduleUpdateArgs...); err != nil {
		a.out.status("WARNING: " + err.Error() + ", so a submodule may be checked out behind the commit this branch records for it. A commit leaves such a submodule out. 'git submodule update' tries again.")
	}
	return nil
}

// submoduleRecurse: submodule.recurse is set, so a pull or a checkout moves the submodules too. Asked only where there is a .gitmodules, so a repo without submodules spends no spawn on it.
func (a *app) submoduleRecurse() bool {
	if a.workTop == "" || !pathExists(filepath.Join(a.workTop, ".gitmodules")) {
		return false
	}
	return a.recurseSet()
}

// recurseSet is the setting alone, for a tree whose .gitmodules a stopped merge may have taken away.
func (a *app) recurseSet() bool {
	return a.git.submoduleRecurse.get(func() bool {
		return runOut("git", "config", "--type=bool", "submodule.recurse") == "true"
	})
}

// pullIfOnline is the pull inside a multi-step command. Same offline rule as
// cmdPull, quietly: --no-fetch and an unreachable remote both mean skip. Extra
// arguments go through to git.
func (a *app) pullIfOnline(extra ...string) error {
	if !a.opt.fetch || a.isOffline() || !a.hasUpstream() {
		return nil
	}
	if err := a.pullStep(extra...); err != nil {
		return err
	}
	// An autostash reapply that conflicts still exits 0. With no commit after it to
	// catch that, br create went on to branch and push over the markers.
	if slices.Contains(extra, "--autostash") {
		return a.refuseConflicts("stopped after the pull", a.rerunText())
	}
	return nil
}

// rerunText is the command to run again once a stop is cleared: the one that was
// typed, with the branch, version or remote it was given, since without that it
// would do something else. --staged stays too, since a rerun without it commits
// the whole tree, edits left out on purpose included. A commit message, a PR title
// and the other options are left off. Every command that parks reaches cmdCommit's
// check, so naming pullcom there sent sync and the rest to a command that doesn't
// push or move.
func (a *app) rerunText() string {
	var words []string
	switch a.cmd.name {
	case "br-create", "br-hotfix", "br-switch", "release", "repo-create", "repo-connect":
		if a.cmd.arg != "" {
			words = append(words, a.cmd.arg)
		}
	}
	if a.opt.staged {
		words = append(words, "--staged")
	}
	return pasteLine(runtime.GOOS, meName+" "+typedName(a.cmd), words...)
}

// pullArgs is the pull for a branch with an upstream. It merges what the command's fetch
// left, which the plan showed. An upstream on another remote still pulls.
func (a *app) pullArgs(extra ...string) []string {
	return pullArgsFor(a.upstream(), extra...)
}

// pullArgsFor names the upstream the way git shortens it, so the plan and the merge say
// the same branch. A local one starting with a dash goes by its full ref.
func pullArgsFor(upstream upstreamRef, extra ...string) []string {
	if upstream.full != "" && !strings.HasPrefix(upstream.full, "refs/remotes/origin/") && !strings.HasPrefix(upstream.full, "refs/heads/") {
		return append([]string{"pull", "--ff-only"}, extra...)
	}
	name := upstream.short
	switch {
	case upstream.full == "":
		name = "@{u}"
	case name == "" || strings.HasPrefix(name, "-"):
		name = upstream.full
	}
	args := append([]string{"merge", "--ff-only"}, extra...)
	return append(args, name)
}

// pushIfOnline is the park push, for a command that still means something without it.
// Offline gets a note naming the branch, since the command may move off it next.
func (a *app) pushIfOnline() error {
	if !a.hasOrigin() {
		a.out.status("No 'origin' remote; nothing to push.")
		return nil
	}
	switch {
	case a.hasUpstream() && !isAhead():
		// True offline too: nothing local is ahead of the last-known origin.
		a.out.status("Nothing to push.")
	case a.isOffline():
		a.out.status("WARNING: Remote unreachable; skipping the push. The work stays local on '" + a.currentBranch() + "' - '" + meName + " sync' from it publishes it.")
	default:
		return a.pushCurrent()
	}
	return nil
}

// directPush: sync, or br switch's park push, is about to send your own commits
// straight to main, dev or the default branch. A merge left for sync doesn't count.
// design.md "--direct". br create and br hotfix carry the tree off a protected branch
// instead of pushing it, br merge refuses one, and release exists to push one.
// committed says commits are part of what goes, which need another way off the
// branch than a dirty tree does.
func (a *app) directPush() (push, committed bool) {
	if (a.cmd.name != "sync" && a.cmd.name != "br-switch") || a.opt.direct {
		return false, false
	}
	// br switch parks only when it moves, and offline its push is skipped.
	p, ok := a.parkPush()
	if !ok {
		return false, false
	}
	// Judged by where the push lands, not the branch's name: a branch made from
	// origin/main can push there.
	if target, ok := p.target(); !ok || !a.isProtectedBranch(target) {
		return false, false
	}
	if a.ownCommitsAhead() {
		return true, true
	}
	// br switch refused a dirty protected tree in preflight, so asking status again
	// would only repeat that answer. One that isn't protected but pushes to one
	// wasn't asked.
	if a.cmd.name == "br-switch" && a.isProtectedBranch("") {
		return false, false
	}
	return a.commitPending(), false
}

// ownCommitsAhead: commits made on this branch that its upstream doesn't have. A
// merge isn't one.
func (a *app) ownCommitsAhead() bool {
	return a.hasUpstream() && runOut("git", "rev-list", "--first-parent", "--no-merges", "-n", "1", "@{u}..HEAD") != ""
}

// treeDirty: whether the commit has anything to take. A submodule's own edits and untracked files show in status but aren't this repo's to commit, so they don't count. A submodule moved to another commit still does, unless the commit would leave it out as behind (leaveOutSubmodules), which costs a spawn only when one has moved. Neither does the folder of a submodule this branch doesn't have, or a folder holding only such (goneFolder), which costs a spawn only when a repo that has had a submodule has an untracked folder. Untracked files are asked for by name, since status.showUntrackedFiles=no hides them from status but not from add.
func (a *app) treeDirty() bool {
	// v2 paths follow status.relativePaths, unlike v1's, and gitlinkBehind wants them
	// from the top.
	out, ok := runOutOK("git", "-c", "status.relativePaths=false", "status", "--porcelain=v2", "-z", "--ignore-submodules=dirty", "--untracked-files=normal")
	if !ok {
		// A status git refused, such as git 2.39's over status.showUntrackedFiles=false, isn't a clean tree, as a failed index read isn't (stagedRaw).
		return true
	}
	for _, entry := range strings.Split(out, "\x00") {
		if entry == "" {
			continue
		}
		// "1 <XY> <sub> <mH> <mI> <mW> <hH> <hI> <path>": a submodule whose checkout
		// moved and nothing staged. Any other entry is work, and stops the loop before
		// a rename's second path could be read as an entry.
		f := strings.SplitN(entry, " ", 9)
		if len(f) == 9 && f[0] == "1" && f[1] == ".M" && strings.HasPrefix(f[2], "SC") && f[5] == "160000" && a.gitlinkBehind(f[8], "HEAD", f[7]) {
			continue
		}
		// "? <path>/": an untracked folder, which the commit leaves out when it holds only submodules this branch doesn't have.
		if path, ok := strings.CutPrefix(entry, "? "); ok && strings.HasSuffix(path, "/") && a.goneFolder(strings.TrimSuffix(path, "/")) {
			continue
		}
		return true
	}
	return false
}

// goneFolder: the untracked folder at path, from the top, is a submodule this branch doesn't have, or holds nothing else (goneSubmodules). Status shows libs/ when the dropped libs/sub was all it held, so the folders in it are asked for, which costs a spawn only in a repo that has had a submodule.
func (a *app) goneFolder(path string) bool {
	if len(a.goneSubmodules([]string{path})) == 1 {
		return true
	}
	if _, err := os.Stat(a.modulesDir); err != nil {
		return false
	}
	// -C, since path is from the top. --untracked-files=all still shows a nested repo as one folder.
	out, ok := a.topOutOK("--literal-pathspecs", "status", "--porcelain=v2", "-z", "--untracked-files=all", "--", path)
	if !ok {
		return false
	}
	var folders []string
	for _, entry := range strings.Split(out, "\x00") {
		if entry == "" {
			continue
		}
		folder, ok := strings.CutPrefix(entry, "? ")
		if !ok || !strings.HasSuffix(folder, "/") {
			return false
		}
		folders = append(folders, strings.TrimSuffix(folder, "/"))
	}
	return len(folders) > 0 && len(a.goneSubmodules(folders)) == len(folders)
}

// gitlinkBehind: the submodule at path, from the top, is checked out on an ancestor of recorded, or doesn't have recorded at all. See leaveOutSubmodules.
func (a *app) gitlinkBehind(path, checkedOut, recorded string) bool {
	dir := filepath.Join(a.workTop, path)
	rc := exitCode(otherGit(dir, "merge-base", "--is-ancestor", checkedOut, recorded).Run())
	return rc == 0 || (rc == 128 && otherGit(dir, "cat-file", "-e", recorded+"^{commit}").Run() != nil)
}

// diffArgs is 'git diff' over args, read the same whatever the user's diff config.
// diff.relative cut it to the folder gitsby ran from, a textconv driver whose
// output didn't change hid an edit from --quiet, and diff.ignoreSubmodules=all hid
// a submodule that add stages, so a conflict or a staged edit went unseen. Every
// git diff gitsby reads goes through here. A caller's own --ignore-submodules
// comes later, so it wins.
func diffArgs(args ...string) []string {
	return append([]string{"diff", "--no-relative", "--no-textconv", "--no-ext-diff", "--ignore-submodules=none"}, args...)
}

// readPins are user settings that changed what gitsby read out of git's log, tag and branch text: a signature check ahead of the subject pr create sent as the title, every tag on one line, a subject in another encoding. design.md has the table, and TestReadPinsHold [dg5kq] a case for each.
var readPins = []string{"log.showSignature=false", "column.ui=never", "i18n.logOutputEncoding=UTF-8"}

// pinnedRead is git's args with readPins set ahead of them. Every read of commit or ref text goes through here, on top of plumbing where git has it, since rev-list still re-encodes a subject. TestPorcelainReadsPinned [dg5kp] fails on a log, show, tag or branch read, or a rev-list that prints commit text, made without it.
func pinnedRead(args ...string) []string {
	pinned := make([]string, 0, 2*len(readPins)+len(args))
	for _, pin := range readPins {
		pinned = append(pinned, "-c", pin)
	}
	return append(pinned, args...)
}

// stagedRaw is what the index holds that HEAD doesn't, as 'git diff --cached --raw
// -z' gives it, and whether there is any. It costs the same one spawn as
// indexDiffers, which a commit asks right after its add anyway. A failed read
// counts as differing, as indexDiffers does.
func stagedRaw() (string, bool) {
	out, ok := runOutOK("git", diffArgs("--cached", "--raw", "-z", "--no-abbrev", "--no-renames")...)
	return out, !ok || out != ""
}

// gitlinkMove is one submodule entry the index changes: its path from the top, and the commits HEAD and the index have for it. added is one HEAD doesn't have.
type gitlinkMove struct {
	path, from, to string
	added          bool
}

// stagedGitlinks are the submodules in stagedRaw's text that the index moves or adds.
func stagedGitlinks(raw string) []gitlinkMove {
	fields := strings.Split(raw, "\x00")
	var moves []gitlinkMove
	for i := 0; i+1 < len(fields); i += 2 {
		// ":<old mode> <new mode> <old sha> <new sha> <status>", then the path.
		meta := strings.Fields(fields[i])
		if len(meta) != 5 || meta[1] != "160000" || (meta[0] != ":160000" && meta[0] != ":000000") {
			continue
		}
		moves = append(moves, gitlinkMove{path: fields[i+1], from: meta[2], to: meta[3], added: meta[0] == ":000000"})
	}
	return moves
}

// leaveOutSubmodules unstages the submodules the commit shouldn't take, and says whether there were any. One is a move that goes back: the submodule is checked out on an ancestor of the commit HEAD records for it. A pull or switch moves the gitlink but not the submodule's checkout, so add --all stages the old commit, and the commit undid origin's bump (2026112112175066). A submodule that doesn't have the recorded commit counts too: work built on that commit would contain it, so this is a bump whose submodule fetch failed. A move forward or sideways is the user's, and is staged as before. The other is an added one this branch doesn't have (goneSubmodules).
func (a *app) leaveOutSubmodules(moves []gitlinkMove) (bool, error) {
	var behind, added []string
	for _, m := range moves {
		if m.added {
			added = append(added, m.path)
		} else if a.gitlinkBehind(m.path, m.to, m.from) {
			behind = append(behind, m.path)
		}
	}
	gone := a.goneSubmodules(added)
	if len(behind)+len(gone) == 0 {
		return false, nil
	}
	// Shown as a step, though the plan can't list it, since it changes the index. The paths are from the top, and a pathspec is read from the folder git runs in, so from a subfolder it matched nothing and the commit took them (2026120313535821). -C rather than :(top), which GIT_LITERAL_PATHSPECS turns off.
	if err := a.stepTop(append(append([]string{"--literal-pathspecs", "reset", "-q", "--"}, behind...), gone...)...); err != nil {
		return false, err
	}
	if len(behind) > 0 {
		files := a.topPaths(behind)
		a.out.statusNotes("WARNING: A submodule is checked out behind the commit this branch records for it, so it was left out of the commit. A pull or switch leaves a submodule that way, and committing it would take the branch back to the older commit.", append(noteLines("File", files...), noteLines("Fix", a.behindFix(files)...)...))
	}
	if len(gone) > 0 {
		a.out.statusNotes("WARNING: A folder holds a submodule this branch doesn't have, so it was left out of the commit. A pull or switch that drops a submodule leaves its folder, and committing it would put the submodule back with no .gitmodules entry.", append(noteLines("File", a.topPaths(gone)...), noteLines("Fix", a.goneFix()...)...))
	}
	return true, nil
}

// goneSubmodules are the folders among paths, from the top, that hold a submodule
// this branch doesn't have: git keeps the folder's git dir among this repo's
// submodules, and the .gitmodules in the index lists nothing there. A pull or switch
// that drops a submodule leaves its folder, since git won't delete a repository,
// and add --all staged it as an embedded repo, so the commit put back what origin
// removed (2026120313535821). A repo made in the tree by hand keeps its git dir in
// the folder, and stays the user's to commit. Costs a spawn per folder with a .git
// file, and one more for .gitmodules when any qualifies.
func (a *app) goneSubmodules(paths []string) []string {
	modules, err := os.Stat(a.modulesDir)
	if len(paths) == 0 || err != nil {
		return nil
	}
	var gone []string
	for _, path := range paths {
		dir := filepath.Join(a.workTop, path)
		if fi, err := os.Lstat(filepath.Join(dir, ".git")); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		if gitDir, ok := otherOutOK(dir, "rev-parse", "--absolute-git-dir"); ok && dirWithin(gitDir, modules) {
			gone = append(gone, path)
		}
	}
	if len(gone) == 0 {
		return nil
	}
	// ':.gitmodules' is the index's, from the top. Without one git exits 1 or 128 and lists nothing.
	out, _ := runOutOK("git", "config", "-z", "--blob", ":.gitmodules", "--get-regexp", `^submodule\..*\.path$`)
	for _, entry := range strings.Split(out, "\x00") {
		if _, listed, found := strings.Cut(entry, "\n"); found {
			gone = slices.DeleteFunc(gone, func(path string) bool { return path == listed })
		}
	}
	return gone
}

// dirWithin: dir is inside the folder parent stats as, or is it. Compared by file
// identity, so a symlink, a short name or a letter's case doesn't hide it.
func dirWithin(dir string, parent os.FileInfo) bool {
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		if fi, err := os.Stat(d); err == nil && os.SameFile(fi, parent) {
			return true
		}
		if filepath.Dir(d) == d {
			return false
		}
	}
}

// topPaths are paths from the top as the platform spells them in full.
func (a *app) topPaths(paths []string) []string {
	files := make([]string, 0, len(paths))
	for _, path := range paths {
		files = append(files, nativePath(a.workTop+"/"+path))
	}
	return files
}

// indexDiffers: whether the index has anything a commit would take.
func indexDiffers() bool {
	return !runOK("git", diffArgs("--cached", "--quiet")...)
}

// stagesTree: this run's commit step stages the whole tree with 'git add --all', the way dispatch reaches cmdCommit. br create and br hotfix off a protected branch carry the tree along instead, and --staged never stages.
func (a *app) stagesTree() bool {
	if !a.inRepo || a.opt.staged {
		return false
	}
	switch a.cmd.name {
	case "pullcom", "sync", "br-merge", "release", "repo-create", "repo-connect":
		return true
	case "br-switch":
		return a.currentBranch() != a.switchTarget()
	case "br-create", "br-hotfix":
		return !a.carriesTree()
	case "pr":
		return a.pr.sub == "create"
	}
	return false
}

// carriesTree: br create or br hotfix off a protected branch, which commits nothing and takes the tree along, the staged part too.
func (a *app) carriesTree() bool {
	return (a.cmd.name == "br-create" || a.cmd.name == "br-hotfix") && a.isProtectedBranch("")
}

// refuseSparseAdd: in a sparse checkout, 'git add --all' leaves out files outside
// it. A new one makes it exit 1 after staging the rest, so the run would stop after
// its pull with the index half staged. An edited tracked one is skipped without a
// word, so the run said Done with the edit left out. A dry run of the same add asks
// git itself, before the plan: the new files are in its error, and the skipped
// edits are what 'git diff' has that it doesn't list. git lists the new files
// whatever advice.updateSparsePath says, and LC_ALL=C keeps its words readable.
// Any other failure is left to the real add, since the dry run also fails when
// another git holds the index lock, and then lists nothing.
// Outside a sparse checkout add takes every edit and refuses no path, skip-worktree
// bits set by hand included, so the dry run, which costs about what a status does,
// is skipped there. So is the config read, where git has no patterns to read.
func (a *app) refuseSparseAdd() error {
	if !a.stagesTree() || !pathExists(a.sparseFile) || runOut("git", "config", "--type=bool", "core.sparseCheckout") != "true" {
		return nil
	}
	cmd := toolCmd("git", "add", "--all", "--dry-run")
	cmd.Env = append(cmd.Environ(), "LC_ALL=C")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	var paths []string
	if cmd.Run() != nil {
		if paths = sparseAddPaths(stderr.String()); len(paths) == 0 {
			return nil
		}
	}
	paths = append(paths, skippedEdits(changedPaths("--ignore-submodules=dirty"), stdout.String())...)
	if len(paths) == 0 {
		return nil
	}
	slices.Sort(paths)
	return refusalBlock("'git add --all' would leave out files outside the sparse checkout, or stop partway on them. Nothing was done.", [][]string{
		noteLines("File", slices.Compact(paths)...),
		noteLines("Fix", "Take their folders into the checkout with 'git sparse-checkout add <folder>', or move, delete or restore the files. Then run this again.", "Or stage what to commit yourself, and run this with --staged."),
	}, nil)
}

// skippedEdits: the edited tracked paths that a dry run of 'git add --all' doesn't
// list, from its "add 'path'" and "remove 'path'" lines under LC_ALL=C. Both name
// paths from the top of the repo.
func skippedEdits(edited []string, dryRun string) []string {
	taken := map[string]bool{}
	for _, line := range splitLines(dryRun) {
		for _, verb := range []string{"add '", "remove '"} {
			if path, ok := strings.CutPrefix(line, verb); ok && strings.HasSuffix(path, "'") {
				taken[strings.TrimSuffix(path, "'")] = true
			}
		}
	}
	var skipped []string
	for _, path := range edited {
		if !taken[path] {
			skipped = append(skipped, path)
		}
	}
	return skipped
}

// sparseAddPaths reads the paths out of what 'git add' says under LC_ALL=C: a lead
// that ends "updated in the index:", one path per line, then the hints if advice is on.
func sparseAddPaths(stderr string) []string {
	var paths []string
	in := false
	for _, line := range splitLines(stderr) {
		switch {
		case strings.HasSuffix(line, "updated in the index:"):
			in = true
		case !in:
		case line == "" || strings.HasPrefix(line, "hint:") || strings.HasPrefix(line, "warning:") || strings.HasPrefix(line, "error:") || strings.HasPrefix(line, "fatal:"):
			return paths
		default:
			paths = append(paths, line)
		}
	}
	return paths
}

// refuseDirectPush: nobody is there to read the warning, so -q refuses instead.
func (a *app) refuseDirectPush() error {
	if !a.opt.quiet {
		return nil
	}
	if push, committed := a.directPush(); push {
		if !a.isProtectedBranch("") {
			return usagef("%s Nothing was done. Re-run with --direct if that is intended, or publish it under its own name with %s first.", a.directPushText(), a.keepOffText(committed))
		}
		return usagef("%s Nothing was done. Re-run with --direct if that is intended, or move the work to a branch with %s.", a.directPushText(), a.keepOffText(committed))
	}
	return nil
}

// keepOffText is the way to move the work off the protected branch instead. br
// create takes a dirty tree along, but leaves commits behind on the branch, and
// the next push from there is refused again. So commits go with the tree to a new
// branch in git's own step, and the branch goes back to its upstream's tip. A
// branch that isn't protected itself, but tracks one, only has to stop tracking it.
func (a *app) keepOffText(committed bool) string {
	if !a.isProtectedBranch("") {
		return "'git branch --unset-upstream'"
	}
	if !committed {
		return "'" + meName + " br create <branch-name>'"
	}
	return "'git checkout -b <branch-name>', then '" + pasteLine(runtime.GOOS, "git branch -f", a.currentBranch(), a.upstream().short) + "'"
}

// directPushText names where the push lands, which for a branch tracking another
// one isn't the branch's own name.
func (a *app) directPushText() string {
	return "This pushes your work straight to '" + a.directTarget() + "'. But the recommended workflow is to push to a branch and merge one level higher through a pull request."
}

func (a *app) directTarget() string {
	p, _ := a.parkPush()
	target, _ := p.target()
	return target
}

// pushesGoneBranch is the gone upstream that a park push is about to put back,
// most often a branch deleted when its pull request merged. Empty when there's
// none. br merge deletes origin's copy again in the same run, and pr create needs
// the branch on origin, so neither asks.
func (a *app) pushesGoneBranch() string {
	switch a.cmd.name {
	case "br-merge", "pr":
		return ""
	}
	if _, ok := a.parkPush(); !ok {
		return ""
	}
	return a.goneUpstream()
}

func (a *app) goneBranchText(gone string) string {
	return "'" + gone + "' is gone, most often because its pull request merged and the branch was deleted. This pushes '" + a.currentBranch() + "' back up."
}

// goneBranchLeave is the way off that leaves it gone: plain git to the branch the
// command was headed for, since the command itself would push it. Without its
// upstream setting, the push is an ordinary first publish, which asks nothing.
func (a *app) goneBranchLeave() string {
	target := a.branchTarget("")
	switch a.cmd.name {
	case "br-switch":
		target = a.switchTarget()
	case "br-create":
		target = a.mergeTarget()
	case "br-hotfix":
		target = a.defaultBranch()
	}
	return "'" + pasteLine(runtime.GOOS, "git switch", target) + "'"
}

// refuseGoneBranch: the -q side of the warning above the prompt.
func (a *app) refuseGoneBranch() error {
	if !a.opt.quiet {
		return nil
	}
	if gone := a.pushesGoneBranch(); gone != "" {
		return usagef("%s Nothing was done. To leave it gone, run %s. To publish it again, run 'git branch --unset-upstream' first.", a.goneBranchText(gone), a.goneBranchLeave())
	}
	return nil
}

// stepPush is the step's push of the current branch and nothing else, named in full, since a bare push follows push.default and remote.<name>.push and can send every matching branch, or mirror. A push git would refuse is refused here too. preflight already refused the ones in plannedPushes, so one reaching here comes after a commit, a merge or a tag.
func (a *app) stepPush() (plannedPush, error) {
	p := a.pushIn(a.stepPushRefs(), "", "")
	if p.refused != "" {
		return p, usagef("%s To publish it under its own name, run 'git branch --unset-upstream' and push it again.", p.refused)
	}
	return p, nil
}

// stepPushRefs is what the push step reads to build its push: branchRefs while the
// run still has it, else the push fields of the local branches alone. The commit or
// checkout before the step dropped branchRefs, and the push drops it again, so the
// whole query would run for this one read. Its short names and origin's branches
// make it over 10 times heavier at thousands of branches.
func (a *app) stepPushRefs() branchRefs {
	if a.git.branches.known {
		return a.git.branches.value
	}
	refs := branchRefs{push: map[string]pushRefs{}}
	for _, line := range runLines("git", "for-each-ref", "--format=%(refname)%00%(push:remotename)%00%(push:remoteref)%00%(upstream:remotename)%00%(upstream:remoteref)%00%(HEAD)", "refs/heads/") {
		fields := strings.Split(line, "\x00")
		name, ok := strings.CutPrefix(fields[0], "refs/heads/")
		if len(fields) != 6 || !ok {
			continue
		}
		refs.push[name] = pushRefs{pushRemote: fields[1], pushRef: fields[2], upRemote: fields[3], upRef: fields[4]}
		if fields[5] == "*" {
			refs.head = name
		}
	}
	return refs
}

// plannedPush is a push and where it lands. The guards before the plan and the plan's
// push lines read it from plannedPushes, and the step builds it the same way, so
// none of them can name a push the others don't. kind is why it goes: "park" sends
// the current branch's work before the command moves on, and "connect" is repo
// connect's push onto an origin already set. The rest push a branch the command
// checks out later: "merge" is br merge's target, "back-merge" is dev after a
// hotfix, and "release" is the default branch and dev.
type plannedPush struct {
	kind string
	pushDest
	first bool // no upstream yet
}

// currentPush is the push of the branch HEAD is on now. With no upstream it's a
// first publish: up to origin under its own name, tracking origin's copy from then
// on.
func (a *app) currentPush(kind string) plannedPush {
	return a.branchPush(kind, "")
}

// branchPush is currentPush for any branch, empty meaning the current one. The step
// pushes it once it's checked out, through the same pushIn, so the two agree.
func (a *app) branchPush(kind, branch string) plannedPush {
	return a.pushIn(a.branchRefs(), kind, branch)
}

// pushIn is branchPush read from refs.
func (a *app) pushIn(refs branchRefs, kind, branch string) plannedPush {
	d := a.pushDestIn(refs, branch)
	// upstream for the current branch, since upstreamOf would ask its name again
	// after the commit step dropped it.
	up := a.upstream()
	if branch != "" {
		up = a.upstreamOf(branch)
	}
	if up.full == "" {
		return plannedPush{kind: kind, pushDest: pushDest{branch: d.branch, remote: "origin", ref: "refs/heads/" + d.branch}, first: true}
	}
	return plannedPush{kind: kind, pushDest: d}
}

// plannedPushes is every push this command makes: none with no origin, and only
// repo connect's offline. br create and br hotfix carry a protected branch's tree off
// rather than push it, and br switch to where it stands doesn't move. A new command
// that pushes belongs here, or its push reaches git unguarded and the plan can name
// it wrong.
func (a *app) plannedPushes() []plannedPush {
	if !a.hasOrigin() {
		return nil
	}
	var pushes []plannedPush
	if kind := a.ownPushKind(); kind == "connect" || (kind == "park" && !a.isOffline()) {
		pushes = append(pushes, a.currentPush(kind))
	}
	if a.isOffline() {
		return pushes
	}
	switch a.cmd.name {
	case "br-merge":
		pushes = append(pushes, a.branchPush("merge", a.branchTarget("")))
		if a.isHotfixBranch("") && a.mergeTarget() != a.defaultBranch() {
			pushes = append(pushes, a.branchPush("back-merge", a.mergeTarget()))
		}
	case "pr":
		if a.prOkBackMerges() {
			pushes = append(pushes, a.branchPush("back-merge", a.mergeTarget()))
		}
	case "release":
		pushes = append(pushes, a.branchPush("release", a.defaultBranch()))
		// cmdRelease pushes dev only when it has an upstream.
		if a.mergeTarget() == "dev" && a.upstreamOf("dev").full != "" {
			pushes = append(pushes, a.branchPush("release", "dev"))
		}
	}
	return pushes
}

// ownPushKind is the kind of this command's push of the branch it stands on, empty
// when it makes none.
func (a *app) ownPushKind() string {
	switch a.cmd.name {
	case "sync", "br-merge", "release":
	case "br-switch":
		if a.currentBranch() == a.switchTarget() {
			return ""
		}
	case "br-create", "br-hotfix":
		if a.isProtectedBranch("") {
			return ""
		}
	case "pr":
		if a.pr.sub != "create" {
			return ""
		}
	case "repo-create", "repo-connect":
		// Settled after preflight, so settleTarget asks again. A new origin gets a
		// first publish, and gh's create pushes for itself.
		if a.tgt.connectMode != "push" {
			return ""
		}
		return "connect"
	default:
		return ""
	}
	return "park"
}

// pushLine is the plan's line for the push of branch that plannedPushes lists, or
// where it would go when the list has none, as offline.
func (a *app) pushLine(kind, branch string) string {
	for _, p := range a.plannedPushes() {
		if p.kind == kind && p.branch == branch {
			return p.disp()
		}
	}
	return a.branchPush(kind, branch).disp()
}

// parkPush is the command's park push, if it makes one.
func (a *app) parkPush() (plannedPush, bool) {
	return a.pushOf("park")
}

func (a *app) pushOf(kind string) (plannedPush, bool) {
	for _, p := range a.plannedPushes() {
		if p.kind == kind {
			return p, true
		}
	}
	return plannedPush{}, false
}

// target is the branch the push lands on, and false where git would refuse it. A
// ref outside refs/heads stays whole.
func (p plannedPush) target() (string, bool) {
	if p.refused != "" {
		return "", false
	}
	return strings.TrimPrefix(p.ref, "refs/heads/"), true
}

func (p plannedPush) args() []string {
	switch {
	case p.first:
		return []string{"push", "-u", "origin", "HEAD"}
	case strings.HasPrefix(p.remote, "-"):
		// git takes '--all' as a remote name.
		return []string{"push", "--", p.remote, "HEAD:" + p.ref}
	}
	return []string{"push", p.remote, "HEAD:" + p.ref}
}

// disp is the plan's line for it, naming where it lands when that isn't origin's
// branch of the same name. One git would refuse was refused before the plan, unless
// nothing goes, and then only the branch is named.
func (p plannedPush) disp() string {
	line := "git push (branch '" + p.branch + "'"
	target, ok := p.target()
	switch {
	case !ok:
	case p.remote != "origin":
		line += ", to '" + target + "' on '" + p.remote + "'"
	case target != p.branch:
		line += ", to '" + target + "'"
	}
	return line + ") *"
}

// pushCurrent is the push of the branch HEAD is on.
func (a *app) pushCurrent() error {
	_, err := a.pushCurrentRef()
	return err
}

// pushCurrentRef is pushCurrent, and the ref the push went to.
func (a *app) pushCurrentRef() (string, error) {
	p, err := a.stepPush()
	if err != nil {
		return "", err
	}
	return p.ref, a.step("git", p.args()...)
}

// pushDest is where a bare push would send the current branch: the push remote, which pushRemote or remote.pushDefault can set apart from the upstream's, and the ref that remote's push refspecs map it to. Past those, push.default decides only when the upstream on that same remote has another name, as for a branch made from origin/main. There simple, git's default, refuses rather than pick one, and refused says so. Where git has no one answer, as under push.default=nothing, it's the upstream, as for the pull.
type pushDest struct{ branch, remote, ref, refused string }

func (a *app) pushDest() pushDest { return a.pushDestIn(a.branchRefs(), "") }

// pushDestIn is pushDest for any branch, empty meaning the current one, read from refs, of which it needs push and head, and origin for a branch that isn't here.
func (a *app) pushDestIn(refs branchRefs, branch string) pushDest {
	if branch == "" {
		branch = refs.head
		if branch == "" {
			branch = a.currentBranch()
		}
	}
	p, local := refs.push[branch]
	if _, onOrigin := refs.origin[branch]; !local && onOrigin && branch != a.currentBranch() {
		p = a.newBranchPush(branch)
	}
	d := pushDest{branch: branch, remote: cmp.Or(p.pushRemote, p.upRemote, "origin")}
	own := "refs/heads/" + branch
	switch {
	case p.pushRef != "":
		d.ref = p.pushRef
	case d.remote != p.upRemote || p.upRef == "" || p.upRef == own:
		// Another remote than the upstream's gets the branch under its own name, as
		// git does it.
		d.ref = own
	default:
		switch a.pushDefault() {
		case "current", "matching":
			d.ref = own
		case "upstream", "tracking", "nothing":
			d.ref = p.upRef
		default:
			d.refused = "'" + branch + "' tracks '" + a.upstreamOf(branch).short + "', a branch of another name, so under push.default=simple git won't push it."
		}
	}
	return d
}

// newBranchPush is pushRefs for a branch the run's checkout makes, tracking origin's copy, which has no push fields to read until then. So git's rule: the push remote is the branch's own setting, then remote.pushDefault, then origin, and that remote's push refspecs map the name, as for-each-ref does for a branch that's here. One that maps nothing goes under its own name.
func (a *app) newBranchPush(branch string) pushRefs {
	p := pushRefs{upRemote: "origin", upRef: "refs/heads/" + branch}
	var pushDefault string
	specs := map[string][]string{}
	for _, line := range a.pushConfig() {
		key, value, _ := strings.Cut(line, " ")
		switch {
		case key == "remote.pushdefault":
			pushDefault = value
		case key == "branch."+branch+".pushremote":
			p.pushRemote = value
		case strings.HasPrefix(key, "remote.") && strings.HasSuffix(key, ".push"):
			remote := strings.TrimSuffix(strings.TrimPrefix(key, "remote."), ".push")
			specs[remote] = append(specs[remote], value)
		}
	}
	p.pushRemote = cmp.Or(p.pushRemote, pushDefault, "origin")
	for _, spec := range specs[p.pushRemote] {
		spec = strings.TrimPrefix(spec, "+")
		if strings.HasPrefix(spec, "^") {
			continue
		}
		src, dst, ok := strings.Cut(spec, ":")
		if !ok {
			dst = src
		}
		if to, ok := refspecMap(src, dst, "refs/heads/"+branch); ok {
			p.pushRef = to
			break
		}
	}
	return p
}

// pushConfig is every setting pushDefault and newBranchPush read, in one call, as 'key value' lines with the section and key in lower case.
func (a *app) pushConfig() []string {
	return a.git.pushConfig.get(func() []string {
		return runLines("git", "config", "--get-regexp", `^(push\.default|remote\.pushdefault|branch\..*\.pushremote|remote\..*\.push)$`)
	})
}

// pushDefault is push.default, the last one set, as git takes it. "" when none is.
func (a *app) pushDefault() string {
	last := ""
	for _, line := range a.pushConfig() {
		if key, value, _ := strings.Cut(line, " "); key == "push.default" {
			last = value
		}
	}
	return last
}

// parkHead is the branch on origin the park push sends the current branch to. pr create opens its pull request from it, and br merge deletes it once merged. A branch can track one of another name, or push to another remote, so the current branch's name could be an older branch on origin, or none. Asked whether or not anything is left to push, since both need it either way.
func (a *app) parkHead(branch string) (string, error) {
	d := a.pushDest()
	if d.refused == "" && d.remote == "origin" && d.ref == "refs/heads/"+branch {
		return branch, nil
	}
	// Without an upstream the push is a first publish, to origin under its own name.
	if !a.hasUpstream() {
		return branch, nil
	}
	if err := d.refusal(); err != nil {
		return "", err
	}
	unset := "To publish it to origin under its own name, run 'git branch --unset-upstream' first."
	merge := a.cmd.name == "br-merge"
	head, isBranch := strings.CutPrefix(d.ref, "refs/heads/")
	switch {
	case d.remote != "origin" && merge:
		return "", usagef("'%s' pushes to the remote '%s', but br merge deletes the merged branch from origin, which wouldn't have the work. Nothing was done. %s", branch, d.remote, unset)
	case d.remote != "origin":
		return "", usagef("'%s' pushes to the remote '%s', but its pull request opens on origin, which wouldn't have the work. Nothing was done. %s", branch, d.remote, unset)
	case !isBranch && merge:
		return "", usagef("'%s' pushes to '%s' on origin, which isn't a branch br merge can delete once it's merged. Nothing was done.", branch, d.ref)
	case !isBranch:
		return "", usagef("'%s' pushes to '%s' on origin, which isn't a branch a pull request can name. Nothing was done.", branch, d.ref)
	case a.isProtectedBranch(head) && merge:
		return "", usagef("'%s' pushes to '%s', so br merge would delete origin's '%s' once it's merged. Nothing was done. %s", branch, head, head, unset)
	case a.isProtectedBranch(head):
		return "", usagef("'%s' pushes to '%s', so its pull request would propose '%s' itself. Nothing was done. %s", branch, head, head, unset)
	}
	return head, nil
}

// mergeHead is origin's copy of the branch br merge merges, the one its delete
// names. preflight refused where parkHead can't say.
func (a *app) mergeHead() string {
	if !a.hasOrigin() {
		return a.currentBranch()
	}
	head, err := a.parkHead(a.currentBranch())
	if err != nil {
		return a.currentBranch()
	}
	return head
}

// mergePushesOwn is the branch br merge, or pr ok's hotfix back-merge, is about to
// push with commits made on it directly, which sync there would ask about with
// --direct. The merge itself isn't one. Empty when there's none.
func (a *app) mergePushesOwn() string {
	for _, p := range a.plannedPushes() {
		if (p.kind == "merge" || p.kind == "back-merge") && a.ownCommitsOn(p.branch) {
			return p.branch
		}
	}
	return ""
}

// ownCommitsOn is ownCommitsAhead for a branch HEAD isn't on. One without an
// upstream is a first publish, which sync doesn't ask about either. The tips come
// from branchRefs, so a branch level with origin's costs no call.
func (a *app) ownCommitsOn(branch string) bool {
	refs := a.branchRefs()
	up := refs.local[branch].full
	if up == "" {
		return false
	}
	if tip := refs.tip["refs/heads/"+branch]; tip != "" && tip == refs.tip[up] {
		return false
	}
	return runOut("git", "rev-list", "--first-parent", "--no-merges", "-n", "1", up+"..refs/heads/"+branch) != ""
}

func (a *app) ownPushText(target string) string {
	return "'" + target + "' has commits of its own that origin doesn't, and this pushes them straight to origin's '" + target + "' with the merge. But the recommended workflow is to push to a branch and merge one level higher through a pull request."
}

// ownPushOff keeps the commits as a branch of their own and puts the target back
// on its upstream, from where the run stands, since the target isn't checked out.
func (a *app) ownPushOff(target string) string {
	return "'" + pasteLine(runtime.GOOS, "git branch <branch-name>", target) + "', then '" + pasteLine(runtime.GOOS, "git branch -f", target, a.upstreamOf(target).short) + "'"
}

// ownPushOn is the way to send them as meant. --direct stays sync's and br
// switch's, per 2026111910223293.
func (a *app) ownPushOn(target string) string {
	return "'" + pasteLine(runtime.GOOS, meName+" br switch", target) + "', then '" + meName + " sync --direct'"
}

// refuseMergePushesOwn: the -q side of the warning above the prompt.
func (a *app) refuseMergePushesOwn() error {
	if !a.opt.quiet {
		return nil
	}
	if target := a.mergePushesOwn(); target != "" {
		return usagef("%s Nothing was done. To keep them off '%s', move them to a branch with %s. To push them as they are first, run %s.", a.ownPushText(target), target, a.ownPushOff(target), a.ownPushOn(target))
	}
	return nil
}

// refusal: git would refuse the push, so say why before the plan, ahead of
// anything else that fails on it.
func (d pushDest) refusal() error {
	if d.refused != "" {
		return usagef("%s Nothing was done. To publish it under its own name, run 'git branch --unset-upstream' first.", d.refused)
	}
	return nil
}

// refusePlannedPushes: a push in plannedPushes would be refused by git, or a park push would land on a protected branch from one that isn't, which only br switch and sync may do, with --direct. release from main or dev pushes that branch itself, which is what it's for. A push of the current branch is asked about only when something would go, since a branch made from origin/main and never touched has nothing to push. A push of another branch always has the merge to send. Before the plan, under -q or not, since neither can be answered at the prompt, and git would refuse the push only after the commit, the merge or the tag.
func (a *app) refusePlannedPushes() error {
	for _, p := range a.plannedPushes() {
		target, ok := p.target()
		toProtected := ok && p.kind == "park" && a.cmd.name != "sync" && a.cmd.name != "br-switch" &&
			a.isProtectedBranch(target) && (a.cmd.name != "release" || !a.isProtectedBranch(""))
		elsewhere := p.remote != "origin" && !a.mayPushElsewhere(p.kind)
		if ok && !toProtected && !elsewhere {
			continue
		}
		// A first publish goes up under its own name.
		own := p.kind == "park" || p.kind == "connect"
		if p.first || (own && !isAhead() && !a.commitPending()) {
			continue
		}
		if elsewhere {
			return usagef("'%s' pushes to the remote '%s', but %s. Nothing was done. To push it to origin, run '%s' first.", p.branch, p.remote, a.originWhy(p), pasteLine(runtime.GOOS, "git config", "branch."+p.branch+".pushRemote", "origin"))
		}
		if !ok && p.branch != a.currentBranch() {
			return usagef("%s Nothing was done. To publish it under its own name, run '%s' first.", p.refused, pasteLine(runtime.GOOS, "git branch --unset-upstream", p.branch))
		}
		if !ok {
			return p.refusal()
		}
		return usagef("This pushes '%s' straight to '%s', the branch it tracks. Nothing was done. To publish it under its own name, run 'git branch --unset-upstream' first. To push it to '%s', run '%s sync --direct' first.", p.branch, target, target, meName)
	}
	return nil
}

// mayPushElsewhere: whether a push of this kind may go to a remote other than origin. Only a park push that just saves the work may, so a fork keeps getting it. The rest put a merge, a release or a published branch where the next command reads it, which is origin. br merge and pr create refuse their park push in parkHead, ahead of this. The table of where each push may go in design.md has a row for each.
func (a *app) mayPushElsewhere(kind string) bool {
	if kind != "park" {
		return false
	}
	switch a.cmd.name {
	case "br-merge", "pr":
		return false
	}
	return true
}

// originWhy is why p has to go to origin.
func (a *app) originWhy(p plannedPush) string {
	switch p.kind {
	case "merge":
		return "br merge puts the merge on origin, then deletes the merged branch there"
	case "back-merge":
		return "the hotfix has to reach origin's '" + p.branch + "' too, or the next release there undoes it"
	case "release":
		return "the release goes to origin, beside its tag"
	case "connect":
		return "repo connect publishes it to origin"
	}
	return "this command works on origin's copy"
}

// commitPending: whether the command's commit step has anything to take.
func (a *app) commitPending() bool {
	if a.opt.staged {
		return indexDiffers()
	}
	return a.treeDirty()
}

// pushesToRemote: whether this command sends anything to origin, since the identity
// check costs an ssh probe. Named by exception, so a new mutating command is covered.
func (a *app) pushesToRemote() bool {
	switch a.cmd.name {
	case "pullcom", "repo-clone", "repo-url", "account-apply", "account-set", "account-unset":
		return false
	}
	return a.cmd.mutating
}

// requireOnline: cmd as typed, and what to do instead.
func (a *app) requireOnline(cmd, instead string) error {
	if a.isOffline() {
		return usagef("Can't reach origin, and '%s' has nothing left to do without it. %s", cmd, instead)
	}
	return nil
}

// publishBranch is a new branch's own first push, which is separate from the park
// push above it. It runs right after the checkout, so HEAD is the branch, and a tag
// with the branch's name can't make the push ambiguous the way the name would.
func (a *app) publishBranch(branch string) error {
	if !a.hasOrigin() {
		return nil
	}
	if a.isOffline() {
		a.out.status("WARNING: Remote unreachable; '" + branch + "' is local only for now - '" + meName + " sync' publishes it.")
		return nil
	}
	return a.step("git", "push", "-u", "origin", "HEAD")
}

// cmdCommitPull pulls before committing, so a remote that moved ahead fast-forwards and
// the commit goes on top. Committing first would leave it diverged for --ff-only.
func (a *app) cmdCommitPull() error {
	if err := a.cmdPull(); err != nil {
		return err
	}
	return a.cmdCommit()
}

func (a *app) cmdPush() error {
	if err := a.cmdCommitPull(); err != nil {
		return err
	}
	return a.pushIfOnline()
}

// cmdPrune deletes exactly what the plan listed - resolvePrune did all the
// deciding, up front.
func (a *app) cmdPrune() error {
	doneLocal := 0
	heldBack := map[string]bool{}
	// -D with our own gate, since -d asks about the upstream or HEAD. Re-checked now, as
	// the prompt may have sat, by one 'for-each-ref --merged' per target. A branch gone
	// since reads as not merged.
	stillMerged := map[string]bool{}
	unconfirmed := func() bool {
		for _, branch := range a.prune.local {
			if !stillMerged[branch] {
				return true
			}
		}
		return false
	}
	for _, ref := range a.prune.targetRefs {
		// Later refs are asked only while a candidate is still unconfirmed, so the
		// common case - everything merged through the first ref - costs one call.
		if !unconfirmed() {
			break
		}
		for _, branch := range runLines("git", "for-each-ref", "--format=%(refname:lstrip=2)", "--merged", ref, "refs/heads/") {
			stillMerged[branch] = true
		}
	}
	for _, branch := range a.prune.local {
		if !stillMerged[branch] {
			a.out.status("'" + branch + "' is no longer contained in " + a.mergeTarget() + "; leaving it alone.")
			heldBack[branch] = true
		}
	}
	// "Leaving it alone" has to mean the remote copy too, or the message is a lie.
	remoteLeft := func() []string {
		var branches []string
		for _, branch := range a.prune.remote {
			if !heldBack[branch] {
				branches = append(branches, branch)
			}
		}
		return branches
	}
	// Origin is asked before anything is deleted here, so a copy origin has moved
	// keeps its local branch too. Prune finds its candidates among local branches,
	// and a second run can't look again at one that is already gone.
	var onOrigin map[string]string
	asked := false
	if remote := remoteLeft(); len(remote) > 0 && !a.isOffline() {
		onOrigin, asked = a.askOriginHeads()
		if asked {
			_, changed, _ := sortRemoteDeletes(remote, a.prune.remoteTip, onOrigin)
			for _, branch := range changed {
				heldBack[branch] = true
			}
			if len(changed) > 0 {
				again := "again"
				if !a.opt.fetch {
					again = "without --no-fetch"
				}
				a.out.status("WARNING: origin's copies of " + strings.Join(changed, ", ") + " have changed since this clone last fetched; kept them here and on origin - '" + meName + " br prune' " + again + " takes a fresh look.")
			}
		}
	}
	var deleteLocal []string
	for _, branch := range a.prune.local {
		if !heldBack[branch] {
			deleteLocal = append(deleteLocal, branch)
		}
	}
	// One call, not one per branch. Each fork of git costs a process and takes its own
	// helpers with it, and this is the command most likely to be handed eight branches at
	// once - which was two thirds of everything it spawned.
	if len(deleteLocal) > 0 {
		a.out.clean("")
		a.out.status("git branch -D " + strings.Join(deleteLocal, " ") + " ...")
		// Non-fatal, the same way the remote half below is. git deletes the branches it
		// can and exits nonzero for the rest - one checked out in another worktree, most
		// often - and returning that ended the run with those deletions already done,
		// origin untouched, and no count printed at all.
		if a.inheritOK("git", append([]string{"branch", "-D"}, deleteLocal...)...) {
			doneLocal = len(deleteLocal)
		} else {
			var stillHere []string
			for _, branch := range deleteLocal {
				if a.branchExistsLocal(branch) {
					stillHere = append(stillHere, branch)
					// Its remote copy stays too: deleting that would leave a branch here
					// with nothing on origin behind it.
					heldBack[branch] = true
				} else {
					doneLocal++
				}
			}
			if len(stillHere) > 0 {
				a.out.status("WARNING: Couldn't delete " + strings.Join(stillHere, ", ") + " here (checked out in another worktree?); continuing.")
			}
		}
		a.out.resetBlank()
	}
	doneRemote := a.pruneRemote(remoteLeft(), onOrigin, asked)
	// Close with the count, so a wall of git output still ends in a plain answer.
	a.out.clean("")
	a.out.status("Pruned " + strconv.Itoa(doneLocal) + " local, " + strconv.Itoa(doneRemote) + " on origin.")
	if a.prune.currentMerged != "" {
		a.out.status("Kept '" + a.prune.currentMerged + "' - merged, but it's the current branch.")
	}
	if len(a.prune.keep) > 0 {
		a.out.status("Kept " + strings.Join(a.prune.keep, ", ") + " - not merged into " + a.mergeTarget() + " yet.")
	}
	return nil
}

// pruneRemote deletes br prune's remote half and says how many went. Each delete is
// leased on the value cmdPrune got from origin. asked false: origin couldn't be asked.
func (a *app) pruneRemote(branches []string, onOrigin map[string]string, asked bool) int {
	if len(branches) == 0 {
		return 0
	}
	// Same rule br merge keeps: nothing goes out while origin is unreachable, or the
	// count at the end reads as if it had finished.
	if !asked {
		a.pruneHeldOffline(branches)
		return 0
	}
	// A copy origin moved was held back with its local branch, so none is left here.
	send, _, gone := sortRemoteDeletes(branches, a.prune.remoteTip, onOrigin)
	// Not a warning: gone is what was asked for. Left out of the push, since one delete of a
	// missing ref makes git send none of them.
	if len(gone) > 0 {
		a.out.status("Already gone from origin: " + strings.Join(gone, ", ") + ".")
	}
	done := 0
	var stillThere []string
	for _, batch := range leaseDeleteBatches(send, a.prune.remoteTip, leasePushBudget) {
		a.out.clean("")
		a.out.status("git push --force-with-lease origin --delete " + strings.Join(batch.branches, " ") + " ...")
		if a.inheritOK("git", batch.args...) {
			done += len(batch.branches)
		} else {
			// Non-fatal, same as br merge. A leased delete is decided per ref, so count what
			// went rather than writing the batch off: a delete that went through takes the
			// remote-tracking ref with it, which is a local lookup.
			for _, branch := range batch.branches {
				if a.branchExistsRemote(branch) {
					stillThere = append(stillThere, branch)
				} else {
					done++
				}
			}
		}
		a.out.resetBlank()
	}
	if len(stillThere) > 0 {
		a.out.status("WARNING: Couldn't delete " + strings.Join(stillThere, ", ") + " on origin; continuing.")
	}
	return done
}

// pruneHeldOffline is the one wording for origin's copies held back because origin
// can't be reached, whether the fetch found that or the delete-time ask did. The
// local branches are gone by then, so another prune would find nothing to look at.
// It names the deletes themselves instead, leased on what was checked.
func (a *app) pruneHeldOffline(branches []string) {
	a.out.status("WARNING: Remote unreachable; left origin's copies of " + strings.Join(branches, ", ") + " alone.")
	a.out.clean("  Once origin can be reached, these delete them. Each one stops if that branch has moved:")
	for _, branch := range branches {
		a.out.clean(planPad + leaseDeleteLine(branch, a.prune.remoteTip[branch], runtime.GOOS))
	}
}
