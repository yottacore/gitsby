// br prune's survey and plan. All read-only: the survey decides, the plan shows
// every branch by name, and the deleting half sits with the other writers.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import "strings"

// prunePlan is what the survey decided, settled before anything is shown so the
// plan can name every branch.
type prunePlan struct {
	targetRefs    []string
	local         []string
	remote        []string
	remoteTip     map[string]string
	keep          []string
	currentMerged string
}

func (p prunePlan) empty() bool { return len(p.local) == 0 && len(p.remote) == 0 }

// resolvePrune sorts local branches into what's already merged and what isn't. Ancestry is an exact test here only because gitsby always merges with a real merge commit - a squash- or rebase-merged branch never looks contained, and is kept rather than guessed at.
func (a *app) resolvePrune() error {
	target := a.mergeTarget()
	targetRemoteRef := "refs/remotes/origin/" + target
	mergedLocal, mergedRemote := map[string]bool{}, map[string]string{}
	// Ask once per target ref, not once per branch: 'for-each-ref --merged' answers "which branches are contained in this ref" for all of them in a single call. cmdPrune surveys again the same way at delete time, since the confirmation prompt can sit a while; that one is the safety net, this one the plan.
	survey := func(ref string, under ...string) {
		a.prune.targetRefs = append(a.prune.targetRefs, ref)
		lines := runLines("git", append([]string{"for-each-ref", "--format=%(objectname) %(refname)", "--merged", ref}, under...)...)
		for name := range tipsUnder("refs/heads/", lines) {
			mergedLocal[name] = true
		}
		if ref == targetRemoteRef {
			mergedRemote = tipsUnder("refs/remotes/origin/", lines)
		}
	}
	tip := a.branchRefs().tip
	haveTargetRemote := a.branchExistsRemote(target)
	// With both copies at one commit, origin's answers for the two.
	if localRef := "refs/heads/" + target; a.branchExistsLocal(target) && (!haveTargetRemote || tip[localRef] != tip[targetRemoteRef]) {
		survey(localRef, "refs/heads/")
	}
	if haveTargetRemote {
		survey(targetRemoteRef, "refs/heads/", "refs/remotes/origin/")
	}
	current := a.currentBranch()
	// Names cut from the full ref, never :short, which prints 'heads/<name>' for a
	// branch that shares its name with a tag.
	for _, branch := range a.localBranchNames() {
		// The branch we're standing on can't be deleted, and protected ones never are.
		// But if it WOULD have qualified, say so - otherwise it vanishes from
		// every list.
		if branch == current {
			if !a.isProtectedBranch(branch) && mergedLocal[branch] {
				a.prune.currentMerged = branch
			}
			continue
		}
		if a.isProtectedBranch(branch) {
			continue
		}
		if !mergedLocal[branch] {
			a.prune.keep = append(a.prune.keep, branch)
			continue
		}
		// 'git branch -D' would read a dash-led name as options. Only the ones we are
		// about to hand git: a kept branch is printed and nothing more.
		if err := refuseOptionShapedRefs(branch); err != nil {
			return err
		}
		a.prune.local = append(a.prune.local, branch)
		// The remote copy goes only when origin has the merge too. The tested value is
		// kept, since origin must still hold it when the delete goes out.
		if tip, ok := mergedRemote[branch]; ok {
			if a.prune.remoteTip == nil {
				a.prune.remoteTip = map[string]string{}
			}
			a.prune.remote = append(a.prune.remote, branch)
			a.prune.remoteTip[branch] = tip
		}
	}
	return nil
}

// tipsUnder reads the survey's '<object> <ref>' lines into the name under prefix -> the object that was tested. Full ref names rather than :short, which git qualifies differently when a name is ambiguous. A ref name cannot hold a space.
func tipsUnder(prefix string, lines []string) map[string]string {
	tips := make(map[string]string, len(lines))
	for _, line := range lines {
		object, ref, ok := strings.Cut(line, " ")
		if !ok || object == "" {
			continue
		}
		if name, found := strings.CutPrefix(ref, prefix); found && name != "" {
			tips[name] = object
		}
	}
	return tips
}

// parseOriginHeads reads 'git ls-remote' output into full ref name -> object,
// branches only. Callers look up the exact name: a pattern answer can be any ref
// that merely ends in the one asked for.
func parseOriginHeads(out string) map[string]string {
	heads := map[string]string{}
	for _, line := range splitLines(out) {
		object, ref, ok := strings.Cut(line, "\t")
		if !ok || object == "" || !strings.HasPrefix(ref, "refs/heads/") {
			continue
		}
		heads[ref] = object
	}
	return heads
}

// sortRemoteDeletes splits the remote candidates by what origin said just now:
// still at the value the survey tested, moved since, or no longer there. One with
// no tested value counts as moved, which leaves it alone.
func sortRemoteDeletes(branches []string, tested, onOrigin map[string]string) (send, changed, gone []string) {
	for _, branch := range branches {
		now, there := onOrigin["refs/heads/"+branch]
		was, known := tested[branch]
		switch {
		case !there:
			gone = append(gone, branch)
		case !known || now != was:
			changed = append(changed, branch)
		default:
			send = append(send, branch)
		}
	}
	return send, changed, gone
}

// Half of Windows' 32767-character command line. A delete push too long to start
// would come after the local deletes, and prune never lists those branches again.
const leasePushBudget = 16384

// leaseDeleteBatches builds each delete push's arguments, leased on the tested value and
// by full ref, since a bare lease refuses a delete once the local branch is gone.
// Batches split at budget.
func leaseDeleteBatches(branches []string, tested map[string]string, budget int) []leaseBatch {
	const fixedLen = len("push") + len("origin") + len("--delete") + 3
	var batches []leaseBatch
	var group []string
	size := fixedLen
	flush := func() {
		if len(group) == 0 {
			return
		}
		args := make([]string, 0, 2*len(group)+3)
		args = append(args, "push")
		for _, branch := range group {
			args = append(args, leaseArg(branch, tested[branch]))
		}
		args = append(args, "origin", "--delete")
		for _, branch := range group {
			args = append(args, "refs/heads/"+branch)
		}
		batches = append(batches, leaseBatch{branches: group, args: args})
		group, size = nil, fixedLen
	}
	for _, branch := range branches {
		cost := len(leaseArg(branch, tested[branch])) + 1 + len("refs/heads/"+branch) + 1
		if len(group) > 0 && size+cost > budget {
			flush()
		}
		group = append(group, branch)
		size += cost
	}
	flush()
	return batches
}

// leaseBatch is one delete push: the branches it deletes, and git's arguments.
type leaseBatch struct {
	branches []string
	args     []string
}

// leaseArg: a ref name cannot hold ':', so git splits this one correctly.
func leaseArg(branch, object string) string {
	return "--force-with-lease=refs/heads/" + branch + ":" + object
}

// leaseDeleteLine is one branch's leased delete as a line to type later, once
// origin can be reached.
func leaseDeleteLine(branch, object, goos string) string {
	return pasteLine(goos, "git push", leaseArg(branch, object), "origin", "--delete", "refs/heads/"+branch)
}

// psQuotes: PowerShell takes any of these 5 as a single quote, and inside single
// quotes reads 2 in a row as one. Doubling only the ASCII one let a curly one close
// the quote early.
var psQuotes = strings.NewReplacer("'", "''", "\u2018", "\u2018\u2018", "\u2019", "\u2019\u2019", "\u201a", "\u201a\u201a", "\u201b", "\u201b\u201b")

// legacyQuotes spells a word for Windows PowerShell 5.1, and for pwsh in its Legacy
// argument passing. Both hand a double quote inside an argument to the program bare,
// and the program reads it as a quote, so each one gets a backslash, and the
// backslashes right before it are doubled.
func legacyQuotes(word string) string {
	var b strings.Builder
	slashes := 0
	for _, r := range word {
		switch r {
		case '\\':
			slashes++
		case '"':
			b.WriteString(strings.Repeat(`\`, slashes+1))
			slashes = 0
		default:
			slashes = 0
		}
		b.WriteRune(r)
	}
	return b.String()
}

// typedArg spells a word for a line someone will paste. A branch name can hold ;
// or $, and it came from whoever pushed it, so anything a shell reads gets single
// quotes, in the form this platform's shell takes them. Off Windows a word that
// starts with = does too, since zsh expands it to a command's path. PowerShell also splits an
// unquoted dash-led word at a dot, and reads one that starts with @ as splatting.
// A word with a double quote gets both PowerShell spellings, and the line picks one
// when it runs. The Legacy one leaves out the quotes 5.1 adds around a word with a
// space, since no ref name holds one.
func typedArg(word, goos string) string {
	shellReads := func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && !strings.ContainsRune("-_./:=@+", r)
	}
	plain := word != "" && !strings.ContainsFunc(word, shellReads)
	if goos == "windows" {
		if plain && !strings.HasPrefix(word, "@") && (!strings.HasPrefix(word, "-") || !strings.Contains(word, ".")) {
			return word
		}
		quoted := "'" + psQuotes.Replace(word) + "'"
		if !strings.Contains(word, `"`) {
			return quoted
		}
		return "$(if ($PSNativeCommandArgumentPassing -in 'Standard','Windows') {" + quoted + "} else {'" + psQuotes.Replace(legacyQuotes(word)) + "'})"
	}
	if plain && !strings.HasPrefix(word, "=") {
		return word
	}
	return shellQuote(word)
}

// pasteLine builds every command line someone will paste, so none can skip typedArg. cmd is gitsby's own text; each word goes through typedArg. Hand-built lines missed that 4 times (2026120313540462), and TestPasteLinesOneBuilder fails on one. Masked per word, since usagef masks a URL only when it's the whole argument.
func pasteLine(goos, cmd string, words ...string) string {
	var b strings.Builder
	b.WriteString(cmd)
	for _, word := range words {
		b.WriteByte(' ')
		b.WriteString(typedArg(maskURL(word), goos))
	}
	return b.String()
}

// pruneNothingToDo says WHY the plan is empty - "no branch is merged" would be a
// lie when the merged one is the branch we're standing on.
func (a *app) pruneNothingToDo() {
	if a.prune.currentMerged != "" {
		a.out.status("Nothing to prune from here.")
		a.out.clean("  Current branch '" + a.prune.currentMerged + "' is merged, but you're on it; switch off it to prune it.")
	} else {
		a.out.status("Nothing to prune; no branch is fully merged into '" + a.mergeTarget() + "' yet.")
	}
	if len(a.prune.keep) > 0 {
		a.out.clean("  Keeping (not merged yet): " + strings.Join(a.prune.keep, ", "))
	}
	a.out.clean("")
}

// prunePreview is br prune's slice of the plan display.
func (a *app) prunePreview() {
	// -D is what runs, so -D is what the plan says. The line above it is the reason
	// that's safe: gitsby checks containment itself, against the branch that matters.
	a.out.clean(planPad + "(each verified contained in " + a.mergeTarget() + ", and re-checked at delete time)")
	// One line per call, and there is one call - which is what the command runs.
	// The lease values are left out, and so is a split of a push too long for one
	// command line: neither changes what happens.
	if len(a.prune.local) > 0 {
		a.out.clean(planPad + "git branch -D " + strings.Join(a.prune.local, " "))
	}
	if len(a.prune.remote) > 0 {
		a.out.clean(planPad + "git push --force-with-lease origin --delete " + strings.Join(a.prune.remote, " "))
	}
	if a.prune.currentMerged != "" {
		a.out.clean(planPad + "Keeping '" + a.prune.currentMerged + "' - merged, but it's the current branch.")
	}
	if len(a.prune.keep) > 0 {
		a.out.clean(planPad + "Keeping (not merged yet): " + strings.Join(a.prune.keep, ", "))
	}
}
