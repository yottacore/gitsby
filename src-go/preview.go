// The plan display. A static per-command recipe; the command functions do the
// real state checks at run time, which is what the '*' marks. 'commit' and 'pull'
// are not commands of their own - they stay here as the fragments the real ones
// compose their plans from.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"strconv"
	"strings"
)

// planPad indents each step of a plan under its heading.
const planPad = "    "

func (a *app) preview(what string) {
	switch what {
	case "commit":
		msgDisp := "git commit"
		if a.opt.message != "" {
			msgDisp = "git commit -m " + shellWord(a.opt.message, true)
		}
		if a.opt.staged {
			a.out.clean(planPad + msgDisp + " *")
			a.previewSplit()
			return
		}
		a.out.clean(planPad + "git add --all")
		a.out.clean(planPad + msgDisp + " *")
	case "pull":
		a.planPull(a.currentBranch(), a.autostash()...)
	case "pullcom":
		a.preview("pull")
		a.preview("commit")
	case "sync":
		a.preview("pullcom")
		// A branch made from origin/main can push there, under push.default=upstream,
		// and one can push to another remote. Offline there's no park push, but the
		// line still says where it would go.
		p, ok := a.parkPush()
		if !ok {
			p = a.currentPush("park")
		}
		a.out.clean(planPad + p.disp())
	case "br-create":
		// From main/dev the dirty tree rides along to the new branch, so there's no
		// commit here.
		a.previewNewBranch(a.mergeTarget())
	case "br-hotfix":
		// Off the default branch, not dev: this corrects what is already published.
		a.previewNewBranch(a.defaultBranch())
	case "br-switch":
		// Already on the target: nothing is parked and no checkout happens, so the plan
		// must not promise an add/commit/push it will not do.
		target := a.switchTarget()
		if a.currentBranch() != target {
			a.preview("sync")
			a.out.clean(planPad + a.checkoutDisp(target))
		}
		a.planPull(target)
	case "br-merge":
		a.preview("sync")
		a.out.clean(planPad + a.checkoutDisp(a.branchTarget("")))
		a.planPull(a.branchTarget(""))
		a.out.clean(planPad + "git merge --no-ff " + a.currentBranch())
		// A hotfix owes dev the same change, or the next release undoes it, and its
		// branch stays until dev has it, as cmdMerge does.
		hotfix := a.isHotfixBranch("")
		if !hotfix && a.atomicMergeFits(a.branchTarget("")) {
			a.out.clean(planPad + "git push --atomic (the merge, and the leased delete of origin's '" + a.mergeHead() + "') *")
			a.out.clean(planPad + "git branch -d " + a.currentBranch() + " *")
		} else {
			a.out.clean(planPad + a.pushLine("merge", a.branchTarget("")))
			if hotfix && a.mergeTarget() != a.defaultBranch() {
				a.previewBackMerge()
			}
			a.out.clean(planPad + "git push --force-with-lease origin --delete " + a.mergeHead() + " *")
			a.out.clean(planPad + "git branch -d " + a.currentBranch() + " *")
		}
		if !hotfix || a.mergeTarget() == a.defaultBranch() {
			a.planPull(a.branchTarget(""))
		}
	case "br-prune":
		a.prunePreview()
	case "pr":
		a.previewPr()
	case "release":
		a.previewRelease()
	case "repo-clone":
		a.out.clean(planPad + "git clone -- " + maskURL(a.tgt.cloneURL) + " " + a.tgt.cloneDir)
		a.out.clean(planPad + "git " + strings.Join(append([]string{"-C", a.tgt.cloneDir}, cloneDevArgs...), " ") + " *")
	case "repo-url":
		a.out.clean(planPad + "git remote set-url origin " + a.respelledURL(a.cmd.arg))
	case "account-set", "account-unset":
		// Names the file and both versions of the line, because this is the one
		// command that edits the accounts file for you - and a config file you did
		// not type yourself is only trustworthy if it showed you the edit first.
		// Settled before the plan, so a refusal never prints as one.
		t := a.set
		if t.unset {
			a.previewUnset()
			return
		}
		switch {
		case t.creates:
			a.out.clean(planPad + "create " + nativePath(t.file))
		case t.converts:
			// The whole file changes shape, so no line number: the one it has now
			// is not the one the key ends up on.
			a.out.clean(planPad + "rewrite " + nativePath(t.file) + " in the current layout - it is in the old flat one")
		case t.lineNum > 0:
			a.out.clean(planPad + "edit " + nativePath(t.file) + ", line " + strconv.Itoa(t.lineNum))
		default:
			a.out.clean(planPad + "edit " + nativePath(t.file))
		}
		if t.exists {
			was, becomes := t.oldLine, t.newLine
			if was == "" {
				was = t.field + ": " + t.old
			}
			if becomes == "" {
				becomes = t.field + ": " + shclValue(t.value)
			}
			a.out.clean(planPad + "  was:     " + was)
			a.out.clean(planPad + "  becomes: " + becomes)
		} else {
			a.out.clean(planPad + "  add:     " + t.disp + "." + t.field + ": " + shclValue(t.value))
		}
		for _, g := range t.folded {
			if t.converts {
				a.out.clean(planPad + "  remove:  " + g.text)
			} else {
				a.out.clean(planPad + "  remove:  line " + strconv.Itoa(g.num) + ", " + g.text)
			}
		}
		if t.reshapes {
			a.out.clean(planPad + "  also:    the rest of the file comes out in the layout every save writes (tabs, lower-case keys)")
		}
	case "account-apply":
		// Names every file and every condition, because this is the one command
		// that writes outside the repo you are standing in - into your own global
		// git config.
		applyDir := a.cfg.includeDir()
		files := a.cfg.fragmentNames()
		for _, name := range a.cfg.accountNames() {
			a.out.clean(planPad + "write " + applyDir + "/" + files[name])
		}
		// In the order apply makes them: the file git writes, then the other global
		// file git reads, named since --global would mean the first.
		writeTo := globalWriteFile(globalGitConfigs(), pathExists)
		managed := a.cfg.accountManagedIncludes()
		for _, m := range managed {
			if sameFile(m.file, writeTo) {
				a.out.clean(planPad + "git config --global --unset-all " + printable(m.key))
			}
		}
		for _, rule := range a.cfg.accountApplyPlan() {
			a.out.clean(planPad + "git config --global --add " + printable(rule.cond) + " " + rule.target)
		}
		for _, m := range managed {
			if !sameFile(m.file, writeTo) {
				a.out.clean(planPad + "git config --file " + shellQuote(nativePath(m.file)) + " --unset-all " + printable(m.key))
			}
		}
	case "repo-create", "repo-connect":
		if !a.inRepo {
			a.out.clean(planPad + "git init -b main")
		}
		a.preview("commit")
		switch a.tgt.connectMode {
		case "create":
			a.out.clean(planPad + "gh repo create " + a.tgt.ghTarget + " --" + a.opt.visibility + " --source . --push --remote origin")
		case "add":
			a.out.clean(planPad + "git remote add -- origin " + maskURL(a.tgt.connectURL))
			a.out.clean(planPad + "git push -u origin HEAD")
		case "push":
			if p, ok := a.pushOf("connect"); ok && !p.first {
				a.out.clean(planPad + p.disp())
			} else {
				a.out.clean(planPad + "git push -u origin HEAD *")
			}
		}
	}
}

// previewUnset lists every line 'account unset' takes out, its comments and the
// lines under it included. One line puts its number in the header, the way a set
// does; several number each their own. A rewrite has no numbers to give. Lines
// the save puts in come last, unnumbered, since their numbers are the new file's.
func (a *app) previewUnset() {
	t := a.set
	numbered := !t.converts && len(t.gone) > 0 && t.gone[0].num > 0 && (len(t.gone) > 1 || len(t.added) > 0)
	switch {
	case t.converts:
		a.out.clean(planPad + "rewrite " + nativePath(t.file) + " in the current layout - it is in the old flat one")
	case len(t.gone) == 1 && len(t.added) == 0 && t.gone[0].num > 0:
		a.out.clean(planPad + "edit " + nativePath(t.file) + ", line " + strconv.Itoa(t.gone[0].num))
	default:
		a.out.clean(planPad + "edit " + nativePath(t.file))
	}
	for _, g := range t.gone {
		if numbered {
			a.out.clean(planPad + "  remove:  line " + strconv.Itoa(g.num) + ", " + g.text)
		} else {
			a.out.clean(planPad + "  remove:  " + g.text)
		}
	}
	for _, g := range t.added {
		a.out.clean(planPad + "  add:     " + g.text)
	}
	if t.unlisted {
		a.out.clean(planPad + "  also:    the save may change other lines too; too much differs to list them")
	}
	if t.reshapes {
		a.out.clean(planPad + "  also:    the rest of the file comes out in the layout every save writes (tabs, lower-case keys)")
	}
}

// previewNewBranch is br create and br hotfix - the same recipe off a different
// base.
func (a *app) previewNewBranch(baseBranch string) {
	if a.isProtectedBranch("") {
		a.out.clean(planPad + a.checkoutDisp(baseBranch) + " *")
		a.planPull(baseBranch, a.autostash()...)
	} else {
		a.preview("sync")
		a.out.clean(planPad + a.checkoutDisp(baseBranch) + " *")
		a.planPull(baseBranch)
	}
	a.out.clean(planPad + "git checkout -b " + a.cmd.arg)
	a.out.clean(planPad + "git push -u origin HEAD *")
}

// planPull is the plan's pull for a branch, said the way the step will run it
// there: pullArgs, read from that branch's upstream rather than the current one's,
// and the submodule update that follows a merge under submodule.recurse.
func (a *app) planPull(branch string, extra ...string) {
	args := pullArgsFor(a.upstreamOf(branch), extra...)
	a.out.clean(planPad + "git " + strings.Join(args, " ") + " *")
	if args[0] == "merge" && a.submoduleRecurse() {
		a.out.clean(planPad + "git " + strings.Join(submoduleUpdateArgs, " ") + " *")
	}
}

// previewBackMerge is the tail every hotfix path shares: dev has to receive what
// was merged into the default branch.
func (a *app) previewBackMerge() {
	a.out.clean(planPad + a.checkoutDisp(a.mergeTarget()))
	a.out.clean(planPad + backMergeDisp(a.backMergeRef()))
	a.out.clean(planPad + a.pushLine("back-merge", a.mergeTarget()))
}

// previewPr reads the same spellings the commands run, so a plan on a Gitea host
// names tea's vocabulary rather than promising gh commands that were never going
// to be the ones issued.
func (a *app) previewPr() {
	if a.pr.sub == "create" {
		a.preview("sync")
		a.out.clean(planPad + a.prCreateDisp())
		return
	}
	if a.pr.backOnly {
		a.previewBackMerge()
		return
	}
	a.out.clean(planPad + stepDisp(a.pr.cli, a.prApproveArgs()...) + " *")
	a.out.clean(planPad + stepDisp(a.pr.cli, a.prMergeArgs()...))
	if clean := a.prCleanArgs(); clean != nil {
		a.out.clean(planPad + stepDisp(a.pr.cli, clean...) + " *")
	}
	if a.opt.fetch {
		a.out.clean(planPad + "git fetch --prune origin")
	}
	pullFrom := a.currentBranch()
	if a.prOkMoves() {
		pullFrom = a.prTarget()
		a.out.clean(planPad + a.checkoutDisp(pullFrom))
	}
	if clean := a.prLocalCleanArgs(); clean != nil {
		a.out.clean(planPad + stepDisp("git", clean...) + " *")
	}
	a.planPull(pullFrom)
	if a.prOkBackMerges() {
		a.previewBackMerge()
	}
}

func (a *app) previewRelease() {
	a.preview("sync")
	hasDev := a.mergeTarget() == "dev"
	if hasDev && !a.rel.resume {
		a.out.clean(planPad + a.checkoutDisp("dev") + " *")
		a.planPull("dev")
	}
	a.out.clean(planPad + a.checkoutDisp(a.defaultBranch()) + " *")
	if !a.rel.resume {
		a.planPull(a.defaultBranch())
		if hasDev {
			a.out.clean(planPad + "git merge --no-ff dev")
		}
		a.out.clean(planPad + "git tag -a " + a.rel.tag)
	}
	a.out.clean(planPad + a.pushLine("release", a.defaultBranch()))
	a.out.clean(planPad + "git push origin tag " + a.rel.tag + " *")
	if hasDev {
		a.out.clean(planPad + a.checkoutDisp("dev") + " *")
		a.out.clean(planPad + "git merge --ff-only " + a.defaultBranch() + " *")
		// cmdRelease pushes dev only when it has an upstream.
		if a.upstreamOf("dev").full != "" {
			a.out.clean(planPad + a.pushLine("release", "dev"))
		}
	}
	// cmdRelease goes back only to a branch that isn't main or dev, so a run started
	// on either ends on the last branch shown above.
	if start := a.currentBranch(); start != a.defaultBranch() && (!hasDev || start != "dev") {
		a.out.clean(planPad + a.checkoutDisp(start) + " *")
	}
}
