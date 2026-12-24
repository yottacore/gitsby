// gitsby, compiled. Built out against cicd/test.bash from the first commit, and now
// has the whole command surface. Argument parsing, the gates every command passes
// through, and the state -> plan -> confirm -> run -> state frame the mutating ones share.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/yottacore/gitsby/internal/kit/tty"
)

const meName = "gitsby"

// For help text, before we know we're in a repo.
const mergeTargetLabel = "dev/main"

// Set at build time: -ldflags "-X main.version=x.y.z". The bare default marks a
// hand-run 'go build' apart from a pipeline build.
var version = "0.0.0-dev"

const (
	copyrightYear = "2014-2026"
	author        = "Jim Collier"
	homeURL       = "https://github.com/yottacore/gitsby"
	donateURL     = "https://github.com/sponsors/jim-collier"
	kofiURL       = "https://ko-fi.com/jimcollier"
)

func main() {
	// Before anything prints: git reads this one's stdout as a credential answer.
	if ghCredential(os.Args[1:], os.Stdin, os.Stdout) {
		return
	}
	if code, took := ghTelemetry(os.Args[1:], os.Stdin); took {
		os.Exit(code)
	}
	out := newPrinter()
	if err := borrowedName(os.Args[0]); err != nil {
		os.Exit(reportExit(out, err))
	}
	if err := run(out, os.Args[1:]); err != nil {
		os.Exit(reportExit(out, err))
	}
}

// borrowedName refuses to run as a link or copy named for a tool 'raw' fronts. As 'gh' it would answer every bare gh call with "Unknown command", and acting as the tool instead is one more way in, which nothing needs.
func borrowedName(argv0 string) error {
	base := filepath.Base(argv0)
	name := strings.TrimSuffix(strings.ToLower(base), ".exe")
	if isRawTool(name) {
		return usagef("Started as '%s', which is the name of a tool '%s' runs. Rename or remove that link or copy, and run %s by its own name.", base, pasteLine(runtime.GOOS, meName+" raw", name), meName)
	}
	return nil
}

// reportExit turns whatever came back into the framing and the status that go
// with it. Anything that does not know how it ends is a fault in here rather than
// a mistake out there, and reads as a plain refusal.
func reportExit(out *printer, err error) int {
	if errors.Is(err, errDone) {
		return 0
	}
	var reporter exitReporter
	if errors.As(err, &reporter) {
		return reporter.report(out)
	}
	return (&usageError{msg: printable(err.Error())}).report(out)
}

func run(out *printer, argv []string) error {
	a := newApp(out)
	defer a.endProbes()

	// Only the command slot counts for help and the version - scanning the whole argv would make a message like "add -v flag" silently short-circuit.
	if len(argv) == 0 {
		a.printHelp()
		// The scripts' exit trap adds one more blank on any nonzero path.
		out.forceClean("")
		return silentExit(1)
	}
	asked := ""
	switch strings.ToLower(argv[0]) {
	case "-h", "--help", "help":
		asked = "help"
	case "-v", "--ver", "--version", "version":
		asked = "version"
	case "--about", "about":
		asked = "about"
	case "--donate", "donate":
		asked = "donate"
	}
	if asked != "" {
		// 'help br create' asks about br create, as '-h' after it does.
		a.answerInfo(asked, argv[1:])
		return nil
	}

	// 'raw <tool>' hands everything after the tool to the real thing, verbatim, as the account this folder belongs to. Scanned ahead of the main parser and of the git PATH check - 'raw gh' must work without git installed.
	tool, ptArgs, err := scanPassthrough(argv, &a.opt)
	if err != nil {
		return err
	}
	if tool != "" {
		return a.cmdPassthrough(tool, ptArgs)
	}

	opt, cmd, info, badArgs := parseArgs(argv)
	// --version after a command is the same one line, so it answers ahead of the blank below.
	if badArgs == nil && info == "version" {
		a.answerInfo(info, argv)
		return nil
	}

	// Breathing room after the shell prompt (the matching trailing blank is at each exit path). After the passthrough, which owns its own output.
	out.clean("")

	if err := mustBeInPath("git"); err != nil {
		return err
	}
	if badArgs != nil {
		return badArgs
	}
	a.opt, a.cmd = opt, cmd
	if info != "" {
		a.answerInfo(info, argv)
		return nil
	}
	if err := a.settleCommand(); err != nil {
		return err
	}
	a.printBanner()
	// Ahead of everything about a repo or an account, since it has to do with neither.
	if a.cmd.name == "upgrade" {
		return a.cmdUpgrade()
	}
	if err := a.enterRepo(); err != nil {
		return err
	}
	if err := a.settleAccount(); err != nil {
		return err
	}
	a.startUpdateCheck()
	// Before the fetch, which a refused run doesn't need.
	if err := a.refusePendingOp(); err != nil {
		return err
	}
	a.freshenRemote()
	if err := a.settleBranchNames(); err != nil {
		return err
	}
	if err := a.preflight(); err != nil {
		return err
	}
	done, err := a.settleTarget()
	if err != nil || done {
		return err
	}
	if err := a.settleGh(); err != nil {
		return err
	}
	mismatch, err := a.identityGate()
	if err != nil {
		return err
	}
	if a.cmd.mutating {
		err = a.runMutating(mismatch)
	} else {
		err = a.runReadOnly()
	}
	if err == nil {
		a.tellUpdate()
	}
	return err
}

// answerInfo prints what info asks for: the version, about, donate, or help on the command words name, else the whole screen. The version gets no blank line around it, since scripts read it.
func (a *app) answerInfo(info string, words []string) {
	switch info {
	case "version":
		a.printVersion()
		return
	case "help":
		if block := helpFor(words); block != nil {
			a.printCmdHelp(block)
		} else {
			a.printHelp()
		}
	case "about":
		a.printAbout()
	case "donate":
		a.printDonate()
	}
	a.out.clean("")
}

// settleCommand settles which command the parsed arguments give: the flat name, its arguments, and whether it mutates anything.
func (a *app) settleCommand() error {
	var err error
	// Both visibilities given is a contradiction, not a precedence question - and
	// silently picking one would publish a repo the caller believes is the other.
	if a.opt.sawPublic && a.opt.sawPrivate {
		return usagef("--public and --private are mutually exclusive; pick one.")
	}
	// Options and no command asks the same thing no arguments at all asks.
	if a.cmd.name == "" {
		a.printHelp()
		a.out.forceClean("")
		return silentExit(1)
	}
	if a.cmd, err = collapseCommand(a.cmd); err != nil {
		return err
	}
	if a.cmd, err = sortCommand(a.cmd, &a.opt); err != nil {
		return err
	}
	if err := checkOptionsUsed(typedName(a.cmd), a.opt); err != nil {
		return err
	}
	// Whether -q was typed, captured before the rule below writes the same field -
	// otherwise every piped run looks like it asked for quiet.
	a.opt.sawQuiet = a.opt.quiet
	// No tty = nobody to answer a prompt. Read-only commands just go quiet;
	// mutating ones fail closed (require an explicit -q) so piped/cron input can't
	// silently auto-confirm.
	// A terminal, not just a character device, since /dev/null is one and has to fail closed too.
	if !tty.IsTerminal(os.Stdin) {
		if a.cmd.mutating && !a.opt.quiet {
			return usagef("No terminal to confirm on; re-run with -q to proceed without prompts.")
		}
		a.opt.quiet = true
	}
	// pr's own shape, ahead of the repo gate like the scripts: a malformed pr call
	// is wrong anywhere, in a repo or not.
	if a.cmd.name == "pr" {
		return a.sortPr()
	}
	return nil
}

// enterRepo settles whether we are inside a work tree, and refuses the commands that
// need one. clone, create, connect and whoami don't.
func (a *app) enterRepo() error {
	// One call, 4 answers, read from the text, since rev-parse exits 0 in a bare repo or
	// .git too, and nonzero outside a work tree after printing the first 3. Bare goes
	// first. In a work tree the same call also locates what a stopped operation leaves
	// behind, which saves pendingOp a spawn.
	args := []string{"rev-parse", "--is-inside-work-tree", "--is-inside-git-dir", "--is-bare-repository", "--show-toplevel"}
	for _, name := range opFiles {
		args = append(args, "--git-path", name)
	}
	// git reads its sparse patterns from here, so without the file add refuses and
	// skips nothing, and refuseSparseAdd needs no spawn to say so.
	args = append(args, "--git-path", "info/sparse-checkout")
	// Where a submodule's git dir lives, so goneSubmodules can tell one from a repo made by hand.
	args = append(args, "--git-path", "modules")
	// Last, and shared by every worktree: where each linked one keeps its git dir.
	args = append(args, "--git-path", "worktrees")
	out, _ := toolCmd("git", args...).Output()
	var answers []string
	for _, line := range splitLines(string(out)) {
		if line != "" {
			answers = append(answers, line)
		}
	}
	top := ""
	if n := len(opFiles); len(answers) == 7+n && answers[0] == "true" {
		top, a.opPaths, a.sparseFile, a.modulesDir, a.worktreesDir, answers = answers[3], answers[4:4+n], answers[4+n], answers[5+n], answers[6+n], answers[:3]
	}
	a.workTop = top
	a.git.contextDir.set(contextOf(top))
	if len(answers) == 3 {
		if answers[2] == "true" {
			return usagef("This is a bare repository: no working tree, so there is nothing here to commit, switch or push. Work in a clone of it instead.")
		}
		if answers[1] == "true" {
			return usagef("This is the '.git' directory itself, not the work tree. Change up out of it first.")
		}
	}
	a.inRepo = len(answers) == 3 && answers[0] == "true"
	if a.inRepo || a.cmd.name == "whoami" ||
		strings.HasPrefix(a.cmd.name, "repo-") || strings.HasPrefix(a.cmd.name, "account-") {
		return nil
	}
	return usagef("Not inside a git repository. Change to a git project directory first.")
}

// settleAccount points this run at the folder's account before anything reaches the
// network. It also checks --config and GITSBY_CONFIG, so it stays ahead of every other
// refusal.
func (a *app) settleAccount() error {
	acctDir, acctURL := a.contextDir(), a.originURL()
	switch {
	case a.cmd.name == "repo-clone":
		// A clone's account comes from its destination's rules. The owner of the repo
		// being cloned is no evidence it's ours, so unresolved leaves gh on its own
		// account.
		acctDir, acctURL = absDir(a.cloneDestDir()), ""
	case acctURL == "" && (a.cmd.name == "repo-create" || a.cmd.name == "repo-connect") && a.cmd.arg != "":
		// These have no origin to read an owner from, but the repo they are about to
		// publish to is on the command line - and it is that repo's owner whose account
		// should do the publishing. Resolved here rather than after their own
		// validation, because the validation itself talks to gh.
		if ownerNameRE.MatchString(a.cmd.arg) && !pathExists(a.cmd.arg) {
			acctURL = githubURL(a.cmd.arg, "https")
		} else {
			acctURL = a.cmd.arg
		}
	}
	if err := a.resolveAccount(acctDir, acctURL); err != nil {
		return err
	}
	// The probe inside it only feeds the identity block, so a run that prints none
	// skips a live round trip.
	return a.selectAccount(!a.identityWillPrint())
}

// freshenRemote updates remote refs so status/ahead-behind info is current. Never
// fatal - offline still works locally. clone skips it: cwd may sit inside some
// unrelated repo, and the clone doesn't care about it.
func (a *app) freshenRemote() {
	if !a.opt.fetch || a.cmd.name == "repo-clone" || strings.HasPrefix(a.cmd.name, "account-") || !a.hasOrigin() {
		return
	}
	a.out.status("git fetch ...")
	a.fetchRemote()
}

// settleBranchNames resolves the 2 branch names once, after the fetch. status, whoami and br list say "unknown" with no default branch, since they're how you see what's wrong.
func (a *app) settleBranchNames() error {
	if !a.inRepo {
		return nil
	}
	dflt, target := a.defaultBranch(), a.mergeTarget()
	if !a.needsConfirmableBranch() || !a.headHasCommit() {
		return nil
	}
	// These are the names every command downstream hands git in a leading argument position.
	if err := refuseOptionShapedRefs(a.currentBranch(), dflt, target); err != nil {
		return err
	}
	if dflt == "" {
		return usagef("Can't tell this repo's default branch. Set it with 'git remote set-head origin --auto', or create a main/master.")
	}
	if !a.branchExistsLocal(dflt) && !a.branchExistsRemote(dflt) {
		return usagef("This repo's default branch resolves to '%s', which exists neither here nor on origin. Fix it with 'git remote set-head origin --auto'.", dflt)
	}
	return nil
}

// needsConfirmableBranch: every branch command checks the default branch out,
// protects it, or merges into it, so a name we can't confirm has to stop things
// before a preview promises it. The three read-only state commands are exempt for
// the reason above.
func (a *app) needsConfirmableBranch() bool {
	switch a.cmd.name {
	case "status", "whoami", "br-list":
		return false
	}
	return !strings.HasPrefix(a.cmd.name, "repo-") && !strings.HasPrefix(a.cmd.name, "account-")
}

// preflight is every refusal that has to come before a plan is shown: the
// commands that exist to publish and can't, the ones whose argument is wrong, and
// the ones whose work is decided up front.
func (a *app) preflight() error {
	// Which git host this repo lives on, and which CLI can speak to it - settled before
	// any pr refusal, so the reason a pr command can't run is the real one rather
	// than whichever tool happened to be missing.
	if a.cmd.name == "pr" {
		if err := a.settlePrTool(); err != nil {
			return err
		}
	}
	// Commands that exist to publish, refused here rather than halfway through on
	// raw git text - and far better than "succeeding" having sent nothing. The rest
	// degrade instead: they mean something locally, so they run and say what they
	// skipped.
	switch a.cmd.name {
	case "sync":
		if err := a.requireOnline("sync", "Offline, '"+meName+" pullcom' skips the pull and just commits; run '"+meName+" sync' when you are back online."); err != nil {
			return err
		}
		if err := a.refuseDirectPush(); err != nil {
			return err
		}
	case "release":
		// With no remote at all the check below never trips - there is nothing to find
		// unreachable - and the tag would be cut, pushed nowhere, and reported as done.
		if !a.hasOrigin() {
			return usagef("No 'origin' remote, and a release nobody can fetch isn't one. Connect one first: %s repo connect <url>, or <owner/name> for a GitHub repo.", meName)
		}
		if err := a.requireOnline("release", "A release nobody can fetch isn't one."); err != nil {
			return err
		}
	case "pr":
		if a.pr.sub != "" {
			if err := a.requireOnline("pr "+a.pr.sub, "The pull request lives on the git host; there is no local half to do first."); err != nil {
				return err
			}
		}
	}
	// Ahead of release's and pr's own checks, which read origin's branches.
	if err := a.refuseNarrowFetch(); err != nil {
		return err
	}
	// The release version resolves up front so the preview and the command agree,
	// and so bad input dies early.
	if a.cmd.name == "release" {
		if err := a.resolveRelease(); err != nil {
			return err
		}
		if err := a.releasePreflight(); err != nil {
			return err
		}
	}
	// The mutating pr subcommands check here too, so nothing can fail after the plan
	// was confirmed.
	if a.pr.sub != "" {
		if err := a.prPreflight(); err != nil {
			return err
		}
	}
	if a.cmd.name == "account-set" {
		t, err := a.accountSetPlan()
		if err != nil {
			return err
		}
		a.set = &t
	}
	if err := a.preflightBranch(); err != nil {
		return err
	}
	if err := a.refuseHeldBranch(); err != nil {
		return err
	}
	if err := a.refusePlannedPushes(); err != nil {
		return err
	}
	if err := a.refuseGoneBranch(); err != nil {
		return err
	}
	if err := a.refuseMergePushesOwn(); err != nil {
		return err
	}
	if err := a.refuseSparseAdd(); err != nil {
		return err
	}
	if err := a.refuseSubmoduleReset(); err != nil {
		return err
	}
	return a.stagedPreflight()
}

// preflightBranch validates branch arguments up front, so a bad name can't
// survive to a nonsense preview.
func (a *app) preflightBranch() error {
	switch a.cmd.name {
	case "br-create":
		if a.cmd.arg == "" {
			return usageOf("br create").refuse("No branch name given.")
		}
		if err := a.checkNewBranchName(a.cmd.arg); err != nil {
			return err
		}
		return a.refuseUnbornBase(a.mergeTarget())
	case "br-hotfix":
		if a.cmd.arg == "" {
			return usageOf("br hotfix").refuse("No name given.")
		}
		// The prefix is the marker, so put it on ourselves - and accept it if the user
		// typed it.
		a.cmd.arg = "hotfix/" + strings.TrimPrefix(a.cmd.arg, "hotfix/")
		if err := a.checkNewBranchName(a.cmd.arg); err != nil {
			return err
		}
		return a.refuseUnbornBase(a.defaultBranch())
	case "br-merge":
		// Merging ends in 'git branch -d', so a leftover main/master must be refused
		// here for the same reason br prune never lists one - and up front, not after a
		// destructive plan was shown.
		if a.isProtectedBranch("") {
			// On the default branch, with origin's dev lacking it, as after a hotfix run that stopped short of its back-merge, the merge the other way is what's owed.
			if cur, dev := a.currentBranch(), a.mergeTarget(); cur == a.defaultBranch() && cur != dev && a.branchExistsRemote(cur) && a.branchExistsRemote(dev) && !a.isAncestor("refs/remotes/origin/"+cur, "refs/remotes/origin/"+dev) {
				return usagef("'%s' is a protected branch; landing it would delete it. But '%s' doesn't have all of it, as after a hotfix that never merged back. Merge it there:\n  %s\n  %s", cur, dev, pasteLine(runtime.GOOS, "git checkout", dev), pasteLine(runtime.GOOS, "git merge --no-ff", "origin/"+cur))
			}
			return usagef("'%s' is a protected branch; landing it would delete it. Run this from a work branch instead.", a.currentBranch())
		}
		if err := a.refuseUnrelatedMerge(); err != nil {
			return err
		}
		// Its delete names the branch the park push goes to. Ahead of refusePlannedPushes,
		// since after its 'sync --direct' the delete would still name dev.
		if a.hasOrigin() {
			if _, err := a.parkHead(a.currentBranch()); err != nil {
				return err
			}
		}
	case "br-switch":
		if a.cmd.arg != "" && !a.branchExistsLocal(a.cmd.arg) && !a.branchExistsRemote(a.cmd.arg) {
			if a.hasOrigin() && !a.fetchSees(a.cmd.arg) {
				return narrowFetchRefusal("whether origin has a '" + a.cmd.arg + "'")
			}
			if strings.HasPrefix(a.cmd.arg, "-") {
				return usagef("No branch '%s' locally or on origin, and a branch name can't start with a dash.", a.cmd.arg)
			}
			return usagef("No branch '%s' locally or on origin. To create it: %s", a.cmd.arg, pasteLine(runtime.GOOS, meName+" br create", a.cmd.arg))
		}
		// After '--' the target can start with a dash, and checkout would read it as an
		// option. One made by raw git or a clone exists, so it gets past the check above.
		if err := refuseOptionShapedRefs(a.cmd.arg); err != nil {
			return err
		}
		// Refusing a dirty protected branch belongs here too, before the plan is shown
		// and confirmed.
		if a.currentBranch() != a.switchTarget() && a.isProtectedBranch("") && a.treeDirty() {
			return usagef("Working tree has changes on '%s'; won't auto-commit to a protected branch. Carry them to a new branch (%s br create <name>), or commit them here deliberately (%s pullcom) first.", a.currentBranch(), meName, meName)
		}
		// A clean one can still be ahead, and the park push would send that.
		return a.refuseDirectPush()
	}
	return nil
}

// refuseUnbornBase: br create and br hotfix start the new branch at the base's
// commit. When the run stands on the base and it has no commit yet, 'checkout -b'
// only renames the unborn branch, and the push of HEAD then fails. Origin having
// one doesn't help, since standing on the base skips the checkout.
func (a *app) refuseUnbornBase(base string) error {
	if base == "" || a.branchExistsLocal(base) {
		return nil
	}
	if base != a.currentBranch() {
		if a.branchExistsRemote(base) {
			return nil
		}
		return usagef("No branch '%s' locally or on origin, so there is nothing to start '%s' from.", base, a.cmd.arg)
	}
	switch {
	case a.branchExistsRemote(base):
		return usagef("'%s' has no commits here yet, so there is nothing to start '%s' from. Origin has one; bringing it here is raw-git territory.", base, a.cmd.arg)
	case a.hasOrigin():
		return usagef("'%s' has no commits yet, so there is nothing to start '%s' from. Publish the first commit with: %s repo connect", base, a.cmd.arg, meName)
	}
	return usagef("'%s' has no commits yet, so there is nothing to start '%s' from. Make the first commit with: %s pullcom", base, a.cmd.arg, meName)
}

// refuseUnrelatedMerge: git won't merge a branch that shares no commit with its
// target, and it says so only after the park push and the checkout, which leaves
// the run on the target. An unborn branch's first commit starts a history of its
// own. The target is read where the merge will find it: the local branch, else
// origin's, which the checkout tracks. With neither, the checkout's own error says so.
func (a *app) refuseUnrelatedMerge() error {
	branch := a.currentBranch()
	if branch == "" { // detached, refused once the state is shown
		return nil
	}
	target := a.branchTarget(branch)
	refs := a.branchRefs()
	targetRef := "refs/heads/" + target
	if refs.tip[targetRef] == "" {
		targetRef = "refs/remotes/origin/" + target
	}
	if refs.tip[targetRef] == "" {
		return nil
	}
	if refs.tip["refs/heads/"+branch] == "" {
		return usagef("'%s' has no commits yet, so its first would share no history with '%s', and git won't merge that. Nothing was done. To start it from '%s' with the work so far: %s, then %s",
			branch, target, target, pasteLine(runtime.GOOS, "git switch", target), pasteLine(runtime.GOOS, meName+" br create", branch))
	}
	if runOK("git", "merge-base", "refs/heads/"+branch, targetRef) {
		return nil
	}
	// A shallow clone can cut off the commit they share, and git refuses the same way.
	if runOut("git", "rev-parse", "--is-shallow-repository") == "true" {
		return usagef("'%s' shares no history with '%s' in this shallow clone, so git won't merge it. Nothing was done. Fetch the rest first: git fetch --unshallow", branch, target)
	}
	return usagef("'%s' shares no history with '%s', so git won't merge it. Nothing was done. Joining unrelated histories is raw-git territory: git merge --no-ff --allow-unrelated-histories",
		branch, target)
}

// settleTarget resolves what each remaining command is about to act on, before
// anything is shown. True means the answer was "nothing to do" and the run is over.
func (a *app) settleTarget() (bool, error) {
	switch a.cmd.name {
	case "account-unset":
		// Here rather than in preflight with 'account set', since finding nothing to
		// take out ends the run.
		t, done, err := a.accountUnsetPlan()
		if err != nil || done {
			return done, err
		}
		a.set = &t
	case "repo-url":
		// Everything it needs to know settles here, so a bad argument or an
		// unconvertible remote is refused before a plan promises anything.
		return a.settleRepoURL()
	case "br-prune":
		// Work out what goes before anything is shown, so the plan names every branch
		// by name. An empty plan is a plain read-only answer.
		if a.currentBranch() == "" {
			return false, errDetached()
		}
		if err := a.resolvePrune(); err != nil {
			return false, err
		}
		if a.prune.empty() {
			a.pruneNothingToDo()
			a.out.clean("")
			return true, nil
		}
	case "repo-clone":
		// Derive the target dir, and make re-runs a no-op instead of an error.
		return a.settleRepoClone()
	case "repo-create", "repo-connect":
		// Resolve what we're publishing to before the preview, so the plan is real.
		if err := a.settleRepoConnect(); err != nil {
			return false, err
		}
		// Its push onto an origin already set is known only now. It commits first.
		return false, a.refusePlannedPushes()
	}
	return false, nil
}

// settleGh works out which commands go through gh, which of those write through it, and
// which url to read the ssh identity from. repo create and connect build the one gh will
// set.
func (a *app) settleGh() error {
	switch a.cmd.name {
	case "whoami":
		// Reads the git host, writes nothing: the whole point of the command is to name
		// every account involved. gh answers for a GitHub remote and for no remote at
		// all - with nothing to take a host from, its account is still the only one
		// that can be asked. Any other host is the Git host line's business.
		if a.onGitHub() || !a.hasOrigin() {
			a.remote.tool, a.remote.cli, a.remote.isCommand = toolGh, "gh", true
		} else {
			a.remote.tool, a.remote.cli = a.originTool()
			a.remote.isCommand = a.remote.tool != toolNone
		}
	case "pr":
		a.remote.tool, a.remote.cli = a.pr.tool, a.pr.cli
		a.remote.isCommand = a.pr.tool != toolNone
		// A write is a write whichever CLI makes it: 'pr create' and 'pr ok' act as
		// the git host account while git pushes as the key, and those two disagreeing is
		// the same wrong-account mistake on any host.
		if a.pr.sub != "" && a.remote.isCommand {
			a.remote.isWrite = true
			a.remote.probeURL = a.originURL()
		}
	case "repo-create":
		a.remote.isCommand, a.remote.isWrite = true, true
		a.remote.tool, a.remote.cli = toolGh, "gh"
		// 'repo create' is a GitHub command by definition - gh is what creates the
		// repo - so the host it asks about is github.com, not whatever origin the
		// directory we happen to be standing in points at.
		if a.ghProtocol("github.com") == "ssh" {
			a.remote.probeURL = "git@github.com:" + a.tgt.ghTarget + ".git"
		}
	case "repo-connect":
		if a.tgt.ghTarget != "" {
			a.remote.isCommand, a.remote.isWrite = true, true
			a.remote.tool, a.remote.cli = toolGh, "gh"
			// connectURL is the url we resolved ourselves, so probe that rather than
			// guess.
			if at := strings.Index(a.tgt.connectURL, "@"); at >= 0 && strings.Contains(a.tgt.connectURL[at:], ":") {
				a.remote.probeURL = a.tgt.connectURL
			}
		}
	}
	// Start the round trips at once, and read each where it's used. Only where read: the
	// identity block names gh's account, and a write compares against it.
	if a.remote.isCommand && (a.remote.isWrite || a.identityWillPrint()) {
		if a.remote.tool == toolGh {
			a.askGhLoginAhead()
		} else {
			_ = a.hostCLIWho()
		}
	}
	if a.remote.isWrite {
		a.askSSHLoginAhead(a.remote.probeURL)
	}
	if a.identityWillPrint() {
		if url := a.identityURL(); a.sshLineAsks(url) {
			a.askSSHLoginAhead(url)
		}
	}
	return nil
}

// identityMismatch is what the two identity gates found, and which of them found
// it. Empty text means they agree, or that one side couldn't say.
type identityMismatch struct {
	text  string
	viaGh bool
}

// hostCLIWho names the account the CLI this run goes through acts as, or '?' when
// it cannot be told. Unknown is deliberately not a mismatch: a tea with no login for
// this host, or a gh that is offline, has said nothing about who you are, and
// refusing on that would refuse every unconfigured machine.
func (a *app) hostCLIWho() string {
	switch a.remote.tool {
	case toolGh:
		return a.ghLogin()
	case toolTea:
		if who, _ := a.hostLogin(a.remote.cli, a.originHost()); who != "" {
			return who
		}
	}
	return "?"
}

// identityGate: a write through a host's CLI, acting as another account than the key git pushes with is a wrong-account mistake waiting to happen, and it is outward-facing. Refuse it unattended (nobody is there to read a warning); warn interactively, right before the prompt. --any-identity means the difference is intended.
func (a *app) identityGate() (identityMismatch, error) {
	var found identityMismatch
	if a.remote.isWrite && !a.opt.anyIdentity {
		found.text = identityMismatchText(a.remote.cli, a.hostCLIWho(), a.sshLogin(a.remote.probeURL))
		// Only gh has a GitHub side to name; tea and glab were already named in the text.
		found.viaGh = found.text != "" && a.remote.tool == toolGh
		// Up front, like every other refusal: don't show a plan we won't run.
		if found.text != "" && a.opt.quiet {
			return found, usagef("%s Nothing was done. Re-run with --any-identity if that is intended.", found.text)
		}
	}
	// The same check for commands that push with git, sync above all. Asked of the login on this host, and only for a configured or asked-for account, not one taken from the owner.
	acctWho := a.accountWho(a.originHost())
	if !a.pushesToRemote() || a.opt.anyIdentity || found.text != "" ||
		acctWho == "" || (!a.acct.explicit && a.acct.name == "") {
		return found, nil
	}
	pushLogin := a.sshLogin(a.originURL())
	if pushLogin == "" || pushLogin == "?" || sameLogin(pushLogin, acctWho) {
		return found, nil
	}
	found.text = "This folder's account is '" + acctWho + "', but origin's key authenticates as '" + pushLogin + "'."
	if a.opt.quiet {
		return found, usagef("%s Nothing was done. Re-run with --any-identity if that is intended.", found.text)
	}
	return found, nil
}

func (a *app) runReadOnly() error {
	var err error
	switch a.cmd.name {
	case "status":
		a.showStatus(true)
	case "whoami":
		a.cmdWhoami()
	case "account-list":
		a.cmdAccountList()
	case "repo-url":
		a.cmdRepoURLShow()
	case "br-list":
		a.cmdBrList()
	case "pr":
		err = a.cmdPrView()
	}
	if err != nil {
		return err
	}
	a.out.clean("")
	return nil
}

// runMutating is the frame every mutating command shares: show state and plan,
// confirm, execute, show state again.
func (a *app) runMutating(mismatch identityMismatch) error {
	if err := a.showBeforeState(); err != nil {
		return err
	}
	a.out.clean("")
	a.out.clean("Going to do (steps marked * only if needed, based on repo state):")
	a.preview(a.cmd.name)
	// Said once here, where you can still say no, and again by each step as it
	// skips. repo-* has no park push to skip - it probes its own remote and fails
	// on its own terms.
	if !strings.HasPrefix(a.cmd.name, "repo-") && a.isOffline() {
		a.out.clean("")
		a.out.clean("WARNING: Remote unreachable - nothing will be pushed; the work stays local.")
	}
	// Last thing before the prompt, so it can't scroll away above the plan.
	if mismatch.text != "" {
		a.out.clean("")
		a.out.status("*** WRONG ACCOUNT? ***")
		a.out.clean("  " + mismatch.text)
		// Only where gh is the one acting: the other gate is about the key git pushes
		// with, on commands gh has nothing to do with - and it can reach here with no
		// gh at all to name.
		if mismatch.viaGh {
			a.out.clean("  gh does the GitHub side of this, so it happens as '" + a.ghLogin() + "'.")
		}
		a.out.clean("  Continue only if that is what you mean. (--any-identity silences this.)")
	}
	if !a.opt.quiet {
		if push, committed := a.directPush(); push {
			a.out.clean("")
			a.out.warn("WARNING: " + a.directPushText())
			a.out.warn("  To keep it off '" + a.directTarget() + "', answer n and run " + a.keepOffText(committed) + ". (The '--direct' flag silences this warning.)")
		}
		if target := a.mergePushesOwn(); target != "" {
			a.out.clean("")
			a.out.warn("WARNING: " + a.ownPushText(target))
			a.out.warn("  To keep them off '" + target + "', answer n and run " + a.ownPushOff(target) + ". To push them as they are first, run " + a.ownPushOn(target) + ".")
		}
		if gone := a.pushesGoneBranch(); gone != "" {
			a.out.clean("")
			a.out.warn("WARNING: " + a.goneBranchText(gone))
			a.out.warn("  To leave it gone, answer n and run " + a.goneBranchLeave() + ". ('git branch --unset-upstream' first publishes it as new, without this warning.)")
		}
		a.out.clean("")
		if !a.out.confirm("Continue? (y|n): ") {
			a.out.status("User aborted.")
			a.out.clean("")
			return silentExit(1)
		}
	}
	if err := a.dispatch(); err != nil {
		return err
	}
	a.out.clean("")
	switch {
	case a.writesAccounts():
		// every file it wrote was named as it was written; a repo status would add
		// nothing
	case a.cmd.name == "repo-clone":
		// the after-status would show the wrong (current) directory
		a.out.statusNotes("Cloned.", noteLines("File", a.cloneDirShown()))
	default:
		a.showStatus(false)
	}
	a.out.status("")
	a.out.status("Done.")
	a.out.clean("")
	return nil
}

// showBeforeState leads the plan with what the repo looks like now. clone, and
// create/connect from a plain dir, have no repo state to show; a smaller header
// stands in. create/connect list what they publish either way.
func (a *app) showBeforeState() error {
	switch {
	case a.writesAccounts():
		// Nothing about a repo is involved: these write config files, and showing
		// branch state here would suggest they do something to the repo you happen
		// to be standing in.
		a.cmdAccountList()
	case a.cmd.name == "repo-clone":
		a.showDirRemote(maskURL(a.tgt.cloneURL))
		a.showIdentity(a.tgt.cloneURL)
		a.out.clean("Clone into ...: " + a.cloneDirShown())
	case !a.inRepo:
		remoteDisp := a.tgt.connectURL
		if remoteDisp != "" {
			remoteDisp = maskURL(remoteDisp)
		} else {
			remoteDisp = "github.com/" + a.tgt.ghTarget + " (to be created)"
		}
		a.showDirRemote(remoteDisp)
		a.showIdentity(a.tgt.connectURL)
		a.out.clean("Current branch: (not a git repository yet)")
		a.showFilesToPublish()
	default:
		if a.currentBranch() == "" {
			return errDetached()
		}
		a.showStatus(true)
		if a.tgt.connectMode == "create" || a.tgt.connectMode == "add" {
			a.showTreeToPublish()
		}
	}
	return nil
}

func (a *app) dispatch() error {
	switch a.cmd.name {
	case "pullcom":
		return a.cmdCommitPull()
	case "sync":
		return a.cmdPush()
	case "br-create":
		return a.cmdNewBranch(a.cmd.arg, a.mergeTarget())
	case "br-hotfix":
		return a.cmdNewBranch(a.cmd.arg, a.defaultBranch())
	case "br-switch":
		return a.cmdGoBranch()
	case "br-merge":
		return a.cmdMerge()
	case "br-prune":
		return a.cmdPrune()
	case "pr":
		if a.pr.sub == "create" {
			return a.cmdPrCreate()
		}
		return a.cmdPrAccept()
	case "release":
		return a.cmdRelease()
	case "repo-clone":
		return a.cmdClone()
	case "repo-create", "repo-connect":
		return a.cmdConnect()
	case "repo-url":
		return a.cmdRepoURL()
	case "account-apply":
		return a.cmdAccountApply()
	case "account-set", "account-unset":
		return a.cmdAccountSet()
	}
	return nil
}

// cmdPassthrough runs the real tool as the account this folder belongs to, then gets out of its way entirely. No preview, no confirmation, no fetch: this is somebody else's command run under the right identity, and a script piping its output must get that output and nothing else.
func (a *app) cmdPassthrough(tool string, args []string) error {
	name, path, passed, err := a.pickRawTool(tool, args)
	if err != nil {
		return err
	}
	chain, err := rawNest(a.rawActive, name, rawEntry(name, path, args))
	if err != nil {
		return err
	}
	if rawProbed(chain) || len(passed) > 0 {
		// The raw above did the account work, for these arguments in this folder, or is only checking a tool. Its environment is the one to keep.
		if err := setEnv(rawActiveVar, chain); err != nil {
			return err
		}
		return a.handover(name, path, args)
	}
	// Before any probe below runs the tool, since a wrapper would start us again.
	if err := setEnv(rawActiveVar, chain+" "+rawProbing); err != nil {
		return err
	}
	// Read first, since a --config typed relative means the folder raw started in.
	if err := a.cfg.load(a.opt); err != nil {
		return err
	}
	if args, err = a.actForTool(tool, name, path, args); err != nil {
		return err
	}
	// For the arguments handed over, which glab's may not be, so a wrapper's raw finds its run on the chain.
	if chain, err = rawNest(a.rawActive, name, rawEntry(name, path, args)); err != nil {
		return err
	}
	if err := setEnv(rawActiveVar, chain); err != nil {
		return err
	}
	return a.handover(name, path, args)
}

// pickRawTool is the tool file to run and the name it goes by. passed is the files it went past: one whose run is already on the chain is a wrapper that started us, so the next on PATH is the tool it wraps. findTool doesn't know that.
func (a *app) pickRawTool(tool string, args []string) (name, path string, passed []string, err error) {
	names := []string{tool}
	if tool == "tea" || tool == "tea-cli" {
		// Either spelling runs whichever one is installed, the typed one first.
		names = []string{tool, teaNames[0]}
		if tool == teaNames[0] {
			names[1] = teaNames[1]
		}
	}
	var ours, batch []string
	for _, try := range names {
		hit := walkTool(try, func(cand string) bool {
			if rawOnChain(a.rawActive, rawEntry(try, cand, args)) {
				passed = append(passed, cand)
				return false
			}
			return true
		})
		if hit.path != "" {
			return try, hit.path, passed, nil
		}
		ours = append(ours, hit.ours...)
		batch = append(batch, hit.batch...)
	}
	if len(passed) > 0 {
		return "", "", nil, usagef("Looping: '%s' is already running under a 'raw %s' above this one, and there's no other %s after it on PATH. A %s on PATH that calls '%s' does that.", strings.Join(passed, "', '"), tool, tool, tool, pasteLine(runtime.GOOS, meName+" raw", tool))
	}
	return "", "", nil, notInPath(tool, ours, batch)
}

// actForTool points the tool at the account of the repo it works in, which its -C or --git-dir can put somewhere else, and gives back the args to run it with. Every git call the account work makes runs there, and the tool itself starts in the folder raw did, which the chain entry and its own relative paths are measured from.
func (a *app) actForTool(tool, name, path string, args []string) ([]string, error) {
	leave := enterToolRepo(toolRepoOf(name, args))
	defer leave()
	if err := a.resolveAccount(a.contextDir(), a.originURL()); err != nil {
		return nil, err
	}
	if name == "gh" {
		a.acct.ghArgs = args
	}
	if err := a.selectAccount(true); err != nil {
		return nil, err
	}
	warned := false
	if !a.acct.bypassed {
		switch tool {
		case "gh":
			if a.acct.ghElsewhere != "" {
				warned = a.notActing("gh is pointed at " + printable(a.acct.ghElsewhere))
			}
			if a.notActing(a.acct.ghStateHost) {
				warned = true
			}
			if a.acct.ghToken {
				args = ghScopeAuth(args, a.acct.ghAliases, strings.ToLower(a.acct.credHost))
			}
		case "tea", "tea-cli":
			var err error
			if warned, err = a.teaAsAccount(path); err != nil {
				return nil, err
			}
		case "glab":
			gave, elsewhere := a.glabTokenEnv(args)
			if elsewhere != "" {
				warned = a.notActing("glab is pointed at " + printable(elsewhere))
			}
			if a.notActing(a.acct.glabWhy) {
				warned = true
			}
			if gave {
				args = glabScopeAuth(args, a.acct.credHost)
				a.glabRemoteHost()
			}
		}
	}
	// One line on stderr, so stdout holds only the tool. Not for a name taken from the remote's owner, the same test the identity block uses.
	who := a.acct.ghWho
	if who == "" {
		who = a.accountWho(a.acct.credHost)
	}
	switch {
	case a.opt.quiet || a.acct.bypassed || warned:
	case a.acct.otherHost || a.acct.noToken:
		// No token went anywhere, so the line says what the identity block's Account line says, not who it would have been (2026120313540119).
		a.out.errorf("not acting as %s: %s (from %s)", a.accountSubject(), a.rawUnappliedText(), a.acct.source)
	case who != "" && a.accountDecidedSomething():
		a.out.errorf("acting as %s (from %s)", who, a.acct.source)
	}
	return args, nil
}

// notActing says why the tool goes without the account's token, and whether it said so. Nothing under -q, or with no why.
func (a *app) notActing(why string) bool {
	if why == "" || a.opt.quiet {
		return false
	}
	a.out.errorf("not acting as the account: %s, and the account's token is for %s", why, a.acct.credHost)
	return true
}

// toolRepo is where a raw tool's own options say it works: the folder its -C
// options lead to, and a git dir and work tree given as options. Empty where they
// say nothing.
type toolRepo struct{ dir, gitDir, workTree string }

// gitArgOpts are git's options before the command that take the next word as their
// value when no '=' joins it.
var gitArgOpts = map[string]bool{"-C": true, "-c": true, "--git-dir": true, "--work-tree": true, "--namespace": true, "--config-env": true, "--super-prefix": true, "--attr-source": true}

// toolRepoOf reads those options the way the tool does. git takes them up to its
// command, each -C from where the last one left it, and a relative git dir or work
// tree from the last -C. tig takes -C only first. lazygit takes its own anywhere,
// relative to where it started.
func toolRepoOf(tool string, args []string) toolRepo {
	var r toolRepo
	switch tool {
	case "git":
		for i := 0; i < len(args) && strings.HasPrefix(args[i], "-") && args[i] != "--"; i++ {
			name, value, joined := args[i], "", false
			if strings.HasPrefix(name, "--") {
				name, value, joined = strings.Cut(name, "=")
			}
			if gitArgOpts[name] && !joined {
				if i+1 >= len(args) {
					break
				}
				i++
				value = args[i]
			}
			switch name {
			case "-C":
				// git skips an empty one.
				if value != "" {
					r.dir = joinDir(r.dir, value)
				}
			case "--git-dir":
				r.gitDir = value
			case "--work-tree":
				r.workTree = value
			case "--bare":
				// The folder git is in at that point, unless a git dir is already given.
				if r.gitDir == "" && os.Getenv("GIT_DIR") == "" {
					r.gitDir, _ = filepath.Abs(joinDir(r.dir, ".")) // empty when no folder can be named, as git would fail too
				}
			}
		}
	case "tig":
		for i := 0; i+1 < len(args) && args[i] == "-C"; i += 2 {
			r.dir = joinDir(r.dir, args[i+1])
		}
	case "lazygit":
		for i := 0; i < len(args) && args[i] != "--"; i++ {
			name, value, joined := strings.Cut(args[i], "=")
			switch name {
			case "-p", "--path", "-w", "--work-tree", "-g", "--git-dir":
			default:
				continue
			}
			if !joined {
				if i+1 >= len(args) {
					break
				}
				i++
				value = args[i]
			}
			abs, err := filepath.Abs(value)
			if err != nil {
				continue
			}
			switch name {
			case "-p", "--path":
				r.dir, r.workTree, r.gitDir = abs, abs, filepath.Join(abs, ".git")
			case "-w", "--work-tree":
				r.dir, r.workTree = abs, abs
			default:
				r.gitDir = abs
			}
		}
	}
	return r
}

// joinDir is where a chdir to next ends up from dir, as git's -C does it.
func joinDir(dir, next string) string {
	if dir == "" || filepath.IsAbs(next) {
		return next
	}
	// Windows only: C:foo is from that drive's folder, and \foo from the root of the
	// drive git is on by then. Neither is under dir.
	vol := filepath.VolumeName(next)
	if vol == "" && (next == "" || !os.IsPathSeparator(next[0])) {
		return filepath.Join(dir, next)
	}
	base, err := filepath.Abs(dir)
	if err != nil {
		return next
	}
	switch baseVol := filepath.VolumeName(base); {
	case vol == "":
		return baseVol + next
	case strings.EqualFold(vol, baseVol):
		return filepath.Join(base, next[len(vol):])
	}
	// Another drive's: the move takes it from that drive's current folder, as git
	// does unless an earlier -C was on that drive.
	return next
}

// enterToolRepo moves this run to r for the account work, and gives back what undoes it. A folder it can't enter stays put, and the tool says why when it gets there.
func enterToolRepo(r toolRepo) (leave func()) {
	if r == (toolRepo{}) {
		return func() {}
	}
	start, err := os.Getwd()
	if err != nil {
		return func() {}
	}
	moved := r.dir != "" && os.Chdir(r.dir) == nil
	var undo []func()
	for _, kv := range [][2]string{{"GIT_DIR", r.gitDir}, {"GIT_WORK_TREE", r.workTree}} {
		if kv[1] == "" {
			continue
		}
		old, had := os.LookupEnv(kv[0])
		if os.Setenv(kv[0], kv[1]) != nil {
			continue
		}
		undo = append(undo, func() {
			if had {
				_ = os.Setenv(kv[0], old) // put back what was there a moment ago
			} else {
				_ = os.Unsetenv(kv[0])
			}
		})
	}
	return func() {
		for _, f := range undo {
			f()
		}
		if moved {
			_ = os.Chdir(start) // the folder raw started in, entered a moment ago
		}
	}
}

func (a *app) cmdBrList() {
	a.out.clean("")
	a.out.clean("Default branch: " + a.defaultBranchDisp())
	a.out.status("git branch -a -vv")
	a.inherit("git", "branch", "-a", "-vv")
	a.out.resetBlank()
}

// stampNow is the serial a quiet commit falls back to when it has no message and
// no editor.
func stampNow() string { return time.Now().Format("20060102-150405") }
