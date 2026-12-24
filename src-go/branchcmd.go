// The branch writers: create, hotfix, switch and merge. Every one of them parks
// whatever is in the tree before it moves, so changing where you stand can't
// strand work - and merge carries a hotfix on to dev, because the next release
// would otherwise undo it.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// checkNewBranchName vets the name given to br create/hotfix. Git owns the rules for what a ref may be called, so ask git rather than keep a second copy of them. It prints the name it vetted, which for @{-1} and the like is another branch's, already taken. So a name that comes back changed is refused here, before the park.
func (a *app) checkNewBranchName(name string) error {
	if runOut("git", "check-ref-format", "--branch", name) != name {
		return usagef("'%s' is not a valid branch name.", name)
	}
	if a.branchExistsLocal(name) {
		// A br create or br hotfix stopped after its checkout -b leaves the branch here and unpublished, and br switch doesn't publish it.
		// One that tracks another branch, as branch.autoSetupMerge=always or inherit sets up from dev, was never published either, and sync won't publish it until that upstream is unset.
		if up := a.branchRefs().push[name]; a.hasOrigin() && !a.branchExistsRemote(name) && !tracksOwnName(up, name) {
			args := []any{name}
			if up.upRef != "" {
				args = append(args, pasteLine(runtime.GOOS, "git branch --unset-upstream", name))
			}
			if name != a.currentBranch() {
				args = append(args, pasteLine(runtime.GOOS, meName+" br switch", name))
			}
			args = append(args, pasteLine(runtime.GOOS, meName+" sync"))
			// usagef escapes a newline in an argument, so each line gets its own %s.
			return usagef("Branch '%s' already exists here, but origin doesn't have it yet. To publish it:"+strings.Repeat("\n  %s", len(args)-1), args...)
		}
		return usagef("Branch '%s' already exists; use: %s", name, pasteLine(runtime.GOOS, meName+" br switch", name))
	}
	if a.branchExistsRemote(name) {
		return usagef("Branch '%s' already exists on origin; use: %s", name, pasteLine(runtime.GOOS, meName+" br switch", name))
	}
	// git finds this only at the checkout -b or the push, after the park push.
	if have := nameClash(name, a.branchRefs().local); have != "" {
		return usagef("Can't make a branch '%s', since there is a branch '%s' here and git can't keep both names. Pick another name, or rename that one first.", name, have)
	}
	if have := nameClash(name, a.branchRefs().origin); have != "" {
		return usagef("Can't make a branch '%s', since origin has a branch '%s' and git can't keep both names. Pick another name, or rename that one first.", name, have)
	}
	// Origin may have it unfetched, and if not, its first push makes a branch the fetch never updates, which reads as gone from then on.
	if a.hasOrigin() && !a.fetchSees(name) {
		return narrowFetchRefusal("whether origin has a '" + name + "'")
	}
	return nil
}

// tracksOwnName: whether the branch's upstream is its own name on a remote, so it was published there, though origin may not have it now. A local upstream, remote ".", is another branch here.
func tracksOwnName(up pushRefs, name string) bool {
	return up.upRef == "refs/heads/"+name && up.upRemote != "" && up.upRemote != "."
}

// checkoutsAhead is every branch this command checks out after the one it's on,
// as the commands below and cmdRelease and cmdPrAccept do it. A new checkout in
// one of them goes here too.
func (a *app) checkoutsAhead() []string {
	var out []string
	add := func(branch string) {
		if branch != "" && branch != a.currentBranch() && !slices.Contains(out, branch) {
			out = append(out, branch)
		}
	}
	switch a.cmd.name {
	case "br-create":
		add(a.mergeTarget())
	case "br-hotfix":
		add(a.defaultBranch())
	case "br-switch":
		add(a.switchTarget())
	case "br-merge":
		add(a.branchTarget(""))
		if a.isHotfixBranch("") {
			add(a.mergeTarget()) // the back-merge
		}
	case "release":
		add(a.mergeTarget())
		add(a.defaultBranch())
	case "pr":
		if a.pr.sub != "ok" {
			break
		}
		// A merged PR's rerun only merges back, which checks out dev alone.
		if a.pr.backOnly {
			add(a.mergeTarget())
			break
		}
		if a.prOkMoves() {
			add(a.prTarget())
		}
		if a.prOkBackMerges() {
			add(a.mergeTarget())
		}
	}
	return out
}

// refuseHeldBranch: git won't check out a branch another worktree has, or is rebasing or bisecting, and finds that only at the checkout, after the park push. The same goes for one of origin's whose name can't sit beside a branch here.
func (a *app) refuseHeldBranch() error {
	ahead := a.checkoutsAhead()
	if len(ahead) == 0 {
		return nil
	}
	held := a.heldElsewhere(ahead)
	for _, branch := range ahead {
		// That checkout changes the files before it fails on the name, so the next commit would undo the park.
		if have := nameClash(branch, a.branchRefs().local); have != "" && !a.branchExistsLocal(branch) {
			return usagef("Can't check out '%s' from origin, since there is a branch '%s' here and git can't keep both names. Nothing was done. Rename that one first:\n  %s <new-name>", branch, have, pasteLine(runtime.GOOS, "git branch -m", have))
		}
		where, ok := held[branch]
		what, fix := "checked out", "Switch that worktree to another branch, then run this again."
		if !ok {
			var op string
			if where, op = a.busyElsewhere(branch); where == "" {
				continue
			}
			what, fix = "being rebased", "Finish the rebase there with 'git rebase --continue', or drop it with 'git rebase --abort'. Then run this again."
			if op == "bisect" {
				what, fix = "being bisected", "End the bisect there with 'git bisect reset', then run this again."
			}
		}
		fixes := []string{fix}
		if !pathExists(where) {
			// git keeps the branch for a worktree whose folder was deleted by hand, and prune passes over a locked one, such as one on a drive that's out.
			fixes = []string{"That folder is gone, so 'git worktree prune' frees the branch. Then run this again."}
			if a.worktreeLocked(where) {
				fixes = lockedWorktreeFix(runtime.GOOS, nativePath(where))
			}
		}
		return refusalBlock("'"+branch+"' is "+what+" in another worktree, and this run has to check it out here. Nothing was done.", [][]string{
			noteLines("File", nativePath(where)),
			noteLines("Fix", fixes...),
		}, nil)
	}
	return nil
}

// heldElsewhere maps each of branches that another worktree has checked out to
// that worktree's folder. %(worktreepath) makes for-each-ref read every worktree,
// which at a few hundred costs more than the rest of the run's own query, so it's
// asked only here, for these branches alone. With no linked worktree nothing else
// can hold a branch, and that needs no spawn to tell.
func (a *app) heldElsewhere(branches []string) map[string]string {
	held := map[string]string{}
	if a.worktreesDir != "" && !hasLinkedWorktree(a.worktreesDir) {
		return held
	}
	args := []string{"for-each-ref", "--format=%(refname)%00%(HEAD)%00%(worktreepath)"}
	for _, branch := range branches {
		args = append(args, "refs/heads/"+branch)
	}
	for _, line := range runLines("git", args...) {
		fields := strings.Split(line, "\x00")
		if len(fields) != 3 || fields[1] == "*" || fields[2] == "" {
			continue
		}
		// A pattern also matches the refs under it, such as dev/x under dev.
		if name, ok := strings.CutPrefix(fields[0], "refs/heads/"); ok && slices.Contains(branches, name) {
			held[name] = fields[2]
		}
	}
	return held
}

// hasLinkedWorktree: whether git keeps a linked worktree's git dir in dir, as git
// worktree add makes one.
func hasLinkedWorktree(dir string) bool {
	entries, _ := os.ReadDir(dir) // none until a worktree is added
	return slices.ContainsFunc(entries, fs.DirEntry.IsDir)
}

// busyElsewhere: the folder of another worktree that is rebasing or bisecting
// branch, and which of the 2. HEAD is detached there, so %(worktreepath) doesn't
// name it, but git still won't check the branch out anywhere else. Read from the
// same files git reads, so it costs no spawn.
func (a *app) busyElsewhere(branch string) (where, op string) {
	if a.worktreesDir == "" || len(a.opPaths) == 0 {
		return "", ""
	}
	here := filepath.Dir(a.opPaths[0]) // every opFiles entry sits in this worktree's own git dir
	common := filepath.Dir(a.worktreesDir)
	gitDirs := []string{common}
	entries, _ := os.ReadDir(a.worktreesDir) // none until a worktree is added
	for _, e := range entries {
		if e.IsDir() {
			gitDirs = append(gitDirs, filepath.Join(a.worktreesDir, e.Name()))
		}
	}
	for _, dir := range gitDirs {
		if filepath.Clean(dir) == filepath.Clean(here) {
			continue
		}
		if op = worktreeBusyWith(dir, branch); op != "" {
			return worktreeFolder(dir, dir == common), op
		}
	}
	return "", ""
}

// worktreeBusyWith: "rebase" or "bisect" when the worktree whose git dir this is
// started one from branch, as git's is_worktree_being_rebased and _bisected read
// it. A rebase-apply with 'applying' in it is an am, which holds no branch.
func worktreeBusyWith(gitDir, branch string) string {
	dir := os.DirFS(gitDir)
	has := func(name string) bool { _, err := fs.Stat(dir, name); return err == nil }
	from := func(name string) string {
		b, err := fs.ReadFile(dir, name)
		if err != nil {
			return ""
		}
		return strings.TrimPrefix(strings.TrimSpace(string(b)), "refs/heads/")
	}
	switch {
	case has("rebase-apply"):
		if !has("rebase-apply/applying") && from("rebase-apply/head-name") == branch {
			return "rebase"
		}
	case has("rebase-merge"):
		if from("rebase-merge/head-name") == branch {
			return "rebase"
		}
	}
	if from("BISECT_START") == branch {
		return "bisect"
	}
	return ""
}

// lockedWorktreeFix takes the platform, so the Windows line is testable from either.
func lockedWorktreeFix(goos, folder string) []string {
	return []string{"That folder is gone, but its worktree is locked, so 'git worktree prune' keeps the branch. Mount or put back the folder, or unlock the worktree and prune it, then run this again:", "  " + pasteLine(goos, "git worktree unlock", folder), "  git worktree prune"}
}

// worktreeLocked: whether the linked worktree at folder is locked, from the 'locked' file git keeps in its git dir. Only asked once its folder is gone, so the gitdir files are read only on the way to a refusal.
func (a *app) worktreeLocked(folder string) bool {
	if a.worktreesDir == "" {
		return false
	}
	entries, _ := os.ReadDir(a.worktreesDir) // none until a worktree is added
	for _, e := range entries {
		gitDir := filepath.Join(a.worktreesDir, e.Name())
		if !e.IsDir() || filepath.Clean(worktreeFolder(gitDir, false)) != filepath.Clean(folder) {
			continue
		}
		_, err := os.Lstat(filepath.Join(gitDir, "locked"))
		return err == nil
	}
	return false
}

// worktreeFolder: the work tree a git dir belongs to. The main one's git dir is
// usually its '.git'. A linked one's names it in its gitdir file, relative to
// itself under worktree.useRelativePaths.
func worktreeFolder(gitDir string, main bool) string {
	dotGit := gitDir
	if !main {
		b, err := fs.ReadFile(os.DirFS(gitDir), "gitdir")
		if err != nil {
			return gitDir
		}
		if dotGit = strings.TrimSpace(string(b)); !filepath.IsAbs(dotGit) {
			dotGit = filepath.Join(gitDir, dotGit)
		}
	}
	if abs, err := filepath.Abs(dotGit); err == nil {
		dotGit = abs
	}
	if filepath.Base(dotGit) == ".git" {
		return filepath.Dir(dotGit)
	}
	return dotGit
}

// cmdNewBranch is both 'br create' and 'br hotfix' - one recipe, different base.
// A hotfix comes off the default branch because it corrects what is already
// published; feature work still goes through dev. Branch-name validation already
// happened up front in main.
func (a *app) cmdNewBranch(newBranch, baseBranch string) error {
	if a.isProtectedBranch("") {
		// Don't commit WIP to main/dev; a dirty tree survives checkout -b, so carry it
		// to the new branch.
		if a.currentBranch() != baseBranch {
			if err := a.checkout(baseBranch); err != nil {
				return err
			}
		}
		if err := a.pullIfOnline(a.autostash()...); err != nil {
			return err
		}
	} else {
		if err := a.cmdPush(); err != nil { // park current work safely first
			return err
		}
		if err := a.checkout(baseBranch); err != nil {
			return err
		}
		if err := a.pullIfOnline(); err != nil {
			return err
		}
	}
	if err := a.step("git", "checkout", "-b", newBranch); err != nil {
		return err
	}
	return a.publishBranch(newBranch)
}

func (a *app) cmdGoBranch() error {
	targetBranch := a.switchTarget()
	if a.currentBranch() == targetBranch {
		a.out.status("Already on '" + targetBranch + "'.")
		return a.pullIfOnline()
	}
	// The dirty-protected-branch refusal happens up front in main, before the plan
	// is shown.
	if err := a.cmdPush(); err != nil { // park current work safely first
		return err
	}
	if err := a.checkout(targetBranch); err != nil {
		return err
	}
	return a.pullIfOnline()
}

// cmdMerge merges the current branch into dev (or main/master) - backwards from
// 'git merge', but it saves a step.
func (a *app) cmdMerge() error {
	workBranch := a.currentBranch()
	targetBranch := a.branchTarget(workBranch)
	if workBranch == targetBranch {
		return usagef("Already on '%s'. Run this from the branch to merge in: %s br switch <branch>, then %s br merge", targetBranch, meName, meName)
	}
	if workBranch == a.defaultBranch() {
		return usagef("'%s' is the default branch; merging it into '%s' is backwards. To cut a release: %s release", workBranch, targetBranch, meName)
	}
	mergeMessage := a.opt.message
	if mergeMessage == "" {
		mergeMessage = "Merge " + workBranch
	}
	wasHotfix := a.isHotfixBranch(workBranch)
	// Origin's copy is where the park push goes, which for a branch tracking another
	// name isn't its own. Read before the commit drops the cached refs.
	remoteBranch := a.mergeHead()
	if err := a.cmdPush(); err != nil {
		return err
	}
	// After the push, not before: the warning reads the branch tip, and uncommitted
	// work only becomes part of it here. Checking first missed a hotfix whose
	// released-code edit was still in the working tree - the ordinary way of doing one.
	if wasHotfix {
		a.warnHotfixTouchedCode(workBranch, targetBranch)
	}
	if err := a.checkout(targetBranch); err != nil {
		return err
	}
	if err := a.pullIfOnline(); err != nil {
		return err
	}
	// By full ref: git merge reads a tag of the same name ahead of the branch, and the
	// remote delete below is leased on the branch's tip.
	if err := a.step("git", "merge", "--no-ff", "refs/heads/"+workBranch, "-m", mergeMessage); err != nil {
		return a.backOutMerge(err, workBranch, targetBranch, workBranch,
			[]string{pasteLine(runtime.GOOS, "git merge --no-ff", targetBranch)}, meName+" br merge")
	}
	// Read before the push and the local delete: whether origin has a copy, and the tip that was
	// merged, which is all origin's copy may hold when it goes.
	mergedTip, merge, tracked := "", "", false
	for _, line := range runLines("git", "for-each-ref", "--format=%(objectname) %(refname)", "refs/heads/"+workBranch, "refs/heads/"+targetBranch, "refs/remotes/origin/"+remoteBranch) {
		object, ref, _ := strings.Cut(line, " ")
		switch ref {
		case "refs/heads/" + workBranch:
			mergedTip = object
		case "refs/heads/" + targetBranch:
			merge = object
		case "refs/remotes/origin/" + remoteBranch:
			tracked = true
		}
	}
	// The merge must reach origin before the remote work branch goes away, or origin
	// loses its only ref to those commits. Publish an upstream-less target first.
	mergePublished, remoteGone, landed := false, false, ""
	switch {
	case !a.hasOrigin():
	case a.isOffline():
		// A hotfix ends on dev after the back-merge, so a bare 'sync' from there would
		// publish dev and leave the default branch - the branch the hotfix exists to fix
		// - stale on origin. The switch's park push publishes dev on the way, so two
		// commands cover both.
		if wasHotfix {
			a.out.status("WARNING: Remote unreachable; the merge to '" + targetBranch + "' is local only - once online, '" + pasteLine(runtime.GOOS, meName+" br switch", targetBranch) + "' then '" + meName + " sync' publishes it.")
		} else {
			a.out.status("WARNING: Remote unreachable; the merge to '" + targetBranch + "' is local only - '" + meName + " sync' publishes it.")
		}
	default:
		// Where origin has the branch and the target pushes to its own name, one atomic
		// push sends the merge and the leased delete: both go through or neither does.
		// Not for a hotfix, whose branch has to outlast the back-merge.
		if tracked && !wasHotfix && a.atomicMergeFits(targetBranch) {
			remoteGone = a.atomicMergePush(targetBranch, remoteBranch, mergedTip)
		}
		if !remoteGone {
			// The delete reads back from origin that this ref has the merge.
			var err error
			if landed, err = a.pushCurrentRef(); err != nil {
				return err
			}
		}
		mergePublished = true
	}
	// The hotfix now has to reach dev too, or the next release undoes it. Before the
	// branch goes, so a run stopped short of the back-merge can be run again from the
	// branch: the merge and the pushes it repeats find their work done.
	if wasHotfix {
		if err := a.backMergeToDev(); err != nil {
			return err
		}
	}
	if tracked && !mergePublished {
		// The same rule as above, from the other side: with the merge still
		// unpublished, origin's copy of the branch is its only ref to those commits.
		// The branch stays here too, since br prune looks for what to clear among
		// local branches.
		a.out.status("Leaving origin's '" + remoteBranch + "' alone until the merge is pushed, and the branch here with it; '" + meName + " br prune' deletes both after that.")
	} else {
		// Origin's copy first, as the atomic push does it: a run stopped between the
		// two leaves the branch here to run it again from.
		if tracked && !remoteGone {
			a.mergeDeleteRemote(remoteBranch, mergedTip, landed, merge)
		}
		if err := a.deleteMergedHere(workBranch, targetBranch, mergedTip, wasHotfix); err != nil {
			return err
		}
	}
	// The back-merge pulled dev, where a hotfix ends.
	if wasHotfix && a.currentBranch() != targetBranch {
		return nil
	}
	return a.pullIfOnline()
}

// deleteMergedHere deletes the merged branch here. 'git branch -d' asks the branch's upstream, and once origin's copy is gone, HEAD. A hotfix whose back-merge conflicted ends on dev, which lacks it, so there the merge into the target is what says it's safe, and -D deletes it. Only while the branch still points where it was merged. Only a hotfix can end off the target, so any other merge asks git nothing more (2026120718074598).
func (a *app) deleteMergedHere(branch, target, mergedTip string, wasHotfix bool) error {
	if wasHotfix && mergedTip != "" && !runOK("git", "merge-base", "--is-ancestor", mergedTip, "HEAD") && runOK("git", "merge-base", "--is-ancestor", mergedTip, "refs/heads/"+target) && runOut("git", "rev-parse", "-q", "--verify", "refs/heads/"+branch) == mergedTip {
		return a.step("git", "branch", "-D", branch)
	}
	return a.step("git", "branch", "-d", branch)
}

// atomicMergeFits: whether br merge's push can be named in full, the target to
// its own name on origin. Only then do the merge and the delete go as 1 push.
// The plan asks before the checkout has made a local target, so upstreamOf, which
// knows what that checkout will track.
func (a *app) atomicMergeFits(target string) bool {
	return a.upstreamOf(target).full == "refs/remotes/origin/"+target
}

// atomicMergePush pushes the merged target and deletes origin's copy of the
// branch in 1 connection, the delete leased on the merged tip. A refusal sends
// nothing, and the caller falls back to 2 pushes, where the ask before the delete
// names why.
func (a *app) atomicMergePush(target, branch, mergedTip string) bool {
	args := []string{"push", "--atomic", leaseArg(branch, mergedTip), "origin", "refs/heads/" + target + ":refs/heads/" + target, ":refs/heads/" + branch}
	if a.stepAs("git "+strings.Join(args, " "), "", "git", args...) == nil {
		return true
	}
	a.out.status("Origin refused that push as a whole; pushing the merge alone.")
	return false
}

// mergeDeleteRemote deletes origin's copy of the branch br merge just merged, the way br prune does. With --no-fetch the pull before the merge is skipped, and anyone can push while the prompt waits, so origin may hold commits the merge doesn't have. It is asked first, and the delete is leased on the merged tip. landed is the ref the merge's push went to, and merge the commit it sent.
func (a *app) mergeDeleteRemote(branch, mergedTip, landed, merge string) {
	tested := map[string]string{branch: mergedTip}
	onOrigin, asked := a.askOriginHeads()
	if !asked {
		a.out.status("WARNING: Couldn't ask origin about its '" + branch + "'; left it alone.")
		a.out.clean("  Once origin can be reached, this deletes it. It stops if that branch has moved:")
		a.out.clean(planPad + leaseDeleteLine(branch, mergedTip, runtime.GOOS))
		return
	}
	// The push can go somewhere other than origin's fetch URL, as a pushurl or pushInsteadOf sends it, or be undone before the ask. Then origin's copy of the branch may be its only ref to the work.
	if now := onOrigin[landed]; now == "" || (now != merge && !runOK("git", "merge-base", "--is-ancestor", merge, now)) {
		a.out.status("WARNING: origin's '" + strings.TrimPrefix(landed, "refs/heads/") + "' doesn't have the merge; left origin's '" + branch + "' alone.")
		a.out.clean("  Once it has, this deletes it. It stops if that branch has moved:")
		a.out.clean(planPad + leaseDeleteLine(branch, mergedTip, runtime.GOOS))
		return
	}
	send, changed, gone := sortRemoteDeletes([]string{branch}, tested, onOrigin)
	switch {
	case len(gone) > 0:
		a.out.status("Already gone from origin: " + branch + ".")
	case len(changed) > 0:
		fetch := ""
		if !a.opt.fetch {
			fetch = " without --no-fetch"
		}
		a.out.status("WARNING: origin's '" + branch + "' has commits this merge doesn't; left it alone - '" + pasteLine(runtime.GOOS, meName+" br switch", branch) + "'" + fetch + ", then '" + meName + " br merge', brings them in.")
	case len(send) > 0:
		a.out.clean("")
		a.out.status("git push --force-with-lease origin --delete " + branch + " ...")
		// Non-fatal: the lease can still refuse, if the branch moved after the ask.
		if !a.inheritOK("git", leaseDeleteBatches(send, tested, leasePushBudget)[0].args...) {
			a.out.status("WARNING: Couldn't delete origin's '" + branch + "'; left it alone.")
		}
		a.out.resetBlank()
	}
}

// backOutMerge answers a failed merge step. Conflicts are aborted and the run goes back
// where it started, naming the settle and rerun commands. Other failures pass through.
func (a *app) backOutMerge(stepErr error, from, into, returnTo string, settle []string, rerun string) error {
	if !runOK("git", "rev-parse", "-q", "--verify", "MERGE_HEAD") {
		return stepErr
	}
	// Not quietly: when it fails, git's own reason is the one that says what to fix.
	if !a.inheritOK("git", "merge", "--abort") {
		a.out.resetBlank()
		fix := []string{"Drop the merge:", "  git merge --abort"}
		if returnTo != "" && returnTo != into {
			fix = []string{"Drop the merge, then go back to '" + returnTo + "':", "  git merge --abort", "  " + pasteLine(runtime.GOOS, "git checkout", returnTo)}
		}
		fix = append(fix, "Then merge the other way, and settle the conflict by hand:")
		fix = append(fix, literalLines(settle...)...)
		fix = append(fix, "Commit that, and run it again:", "  "+rerun)
		return refusalBlock("'"+from+"' would not merge cleanly into '"+into+"', and backing the merge out failed.", [][]string{
			noteLines("Why", "'git merge --abort' failed, so '"+into+"' is still mid-merge."),
			noteLines("Kept", "Nothing was committed to '"+into+"'."),
			noteLines("Fix", fix...),
		}, stepErr)
	}
	a.out.resetBlank()
	a.out.status("Backed out: '" + from + "' would not merge cleanly into '" + into + "', which is as it was.")
	if returnTo != "" && returnTo != a.currentBranch() {
		if err := a.checkout(returnTo); err != nil {
			return err
		}
	}
	fix := append([]string{"Merge the other way, and settle the conflict by hand:"}, literalLines(settle...)...)
	return refusalBlock("Stopped with nothing merged.", [][]string{
		noteLines("Fix", append(fix, "Commit that, and run it again:", "  "+rerun)...),
	}, nil)
}

// literalLines indents commands as literal lines of a note: never wrapped.
func literalLines(cmds ...string) []string {
	out := make([]string, len(cmds))
	for i, c := range cmds {
		out[i] = "  " + c
	}
	return out
}

// backMergeRef is what the back-merge merges: origin's copy, since 'pr ok' merges on the
// server, or the local branch with no remote or offline, when origin's is stale.
func (a *app) backMergeRef() string {
	mainBranch := a.defaultBranch()
	if !a.isOffline() && a.branchExistsRemote(mainBranch) {
		return "origin/" + mainBranch
	}
	return mainBranch
}

// backMergeToDev: after a hotfix merges into the default branch, dev has to receive
// it. Skipping this is how the next release conflicts on the same file, or quietly
// reinstates the text the hotfix replaced. A conflict here is raw-git territory:
// abort so the tree is left clean, and say so plainly.
func (a *app) backMergeToDev() error {
	mainBranch := a.defaultBranch()
	devBranch := a.mergeTarget()
	if devBranch == mainBranch { // no dev in this repo: nothing to carry back
		return nil
	}
	if !a.branchExistsLocal(devBranch) && !a.branchExistsRemote(devBranch) {
		return nil
	}
	mergeRef := a.backMergeRef()
	a.out.clean("")
	if err := a.checkout(devBranch); err != nil {
		return err
	}
	if err := a.pullIfOnline(); err != nil {
		return err
	}
	a.out.status(backMergeDisp(mergeRef) + " ...")
	// By full ref, so a tag of the same name isn't merged in its place.
	fullRef := "refs/heads/" + mergeRef
	if remote, ok := strings.CutPrefix(mergeRef, "origin/"); ok {
		fullRef = "refs/remotes/origin/" + remote
	}
	// --no-ff, since merge.ff=only would refuse the merge, and the forward merge makes one too.
	if a.inheritOK("git", "merge", "--no-ff", fullRef, "-m", "Merge "+mainBranch) {
		a.out.resetBlank()
		return a.pushIfOnline()
	}
	// No merge started, so nothing to abort: git refused it up front, and said why.
	if !runOK("git", "rev-parse", "-q", "--verify", "MERGE_HEAD") {
		a.out.resetBlank()
		return refusalBlock("'"+mainBranch+"' didn't merge into '"+devBranch+"'.", [][]string{
			noteLines("Kept", "The hotfix is in '"+mainBranch+"' - that part is done. Nothing was committed to '"+devBranch+"'."),
			noteLines("Fix", "Clear what git named, then merge it on '"+devBranch+"':", "  "+pasteLine(runtime.GOOS, "git merge --no-ff", mergeRef)),
		}, nil)
	}
	// A failed abort leaves the tree mid-merge, which no later command should
	// stumble on unwarned, so the run fails even though the hotfix itself is done.
	if !a.inheritOK("git", "merge", "--abort") {
		a.out.resetBlank()
		return refusalBlock("'"+mainBranch+"' would not merge cleanly into '"+devBranch+"', and backing the merge out failed.", [][]string{
			noteLines("Why", "'git merge --abort' failed, so '"+devBranch+"' is still mid-merge."),
			noteLines("Kept", "The hotfix is in '"+mainBranch+"' - that part is done. Nothing was committed to '"+devBranch+"'."),
			noteLines("Fix", "Settle the conflict by hand and commit it, which brings the hotfix over. Or drop the merge for now:", "  git merge --abort",
				"Then merge it by hand later:", "  "+pasteLine(runtime.GOOS, "git merge --no-ff", mergeRef)),
		}, nil)
	}
	a.out.resetBlank()
	a.out.status("WARNING: '" + mainBranch + "' would not merge cleanly into '" + devBranch + "'; left '" + devBranch + "' untouched.")
	a.out.clean("  The hotfix is in '" + mainBranch + "' - that part is done.")
	a.out.clean("  Merge it by hand:")
	a.out.clean("    " + pasteLine(runtime.GOOS, "git checkout", devBranch))
	a.out.clean("    " + pasteLine(runtime.GOOS, "git merge --no-ff", mergeRef))
	return nil
}

// backMergeDisp is the back-merge as the plan and the step both name it.
func backMergeDisp(ref string) string { return "git merge --no-ff " + ref }

// warnHotfixTouchedCode: a hotfix that changes more than documentation leaves the
// default branch with something no tag contains, so the latest release may
// stop matching it. Documentation is read from the branch and needs no release.
// It used to watch this project's own source folder, which no other repo has.
func (a *app) warnHotfixTouchedCode(workBranch, targetBranch string) {
	// A repo that never tagged a release has none to fall out of step with.
	if newestReleaseTag(releaseTags()) == "" {
		return
	}
	// Full refs, since a tag of the same name wins over the branch.
	base := "refs/heads/" + targetBranch
	if !a.branchExistsLocal(targetBranch) {
		base = "refs/remotes/origin/" + targetBranch
	}
	// Paths come back from the top of the tree, wherever this runs from.
	out, ok := runOutOK("git", diffArgs("--name-only", base+"...refs/heads/"+workBranch)...)
	switch {
	case !ok:
		a.out.clean("")
		a.out.status("NOTE: Couldn't tell whether this hotfix changes more than documentation.")
		a.out.clean("  If it does, '" + targetBranch + "' will have changes that no tag contains.")
		a.out.clean("  Cut a patch release when you're ready: " + meName + " release")
	case !docsOnly(splitLines(out)):
		a.out.clean("")
		a.out.status("NOTE: This hotfix changes more than documentation.")
		a.out.clean("  '" + targetBranch + "' will have changes that no tag contains, so the latest release's")
		a.out.clean("  downloads may no longer match it. Cut a patch release when you're ready: " + meName + " release")
	}
}

// docsOnly guesses from the names alone whether every changed file is
// documentation. A wrong guess costs one note too many or too few.
func docsOnly(files []string) bool {
	for _, file := range files {
		lower := strings.ToLower(file)
		if lower == "" || strings.HasPrefix(lower, "docs/") || strings.HasPrefix(lower, "doc/") {
			continue
		}
		switch path.Ext(lower) {
		case ".md", ".markdown", ".txt", ".rst", ".adoc":
			continue
		}
		switch path.Base(lower) {
		case "license", "copying", "notice":
			continue
		}
		return false
	}
	return true
}
