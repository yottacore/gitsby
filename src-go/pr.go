// pr's argument shape, the read-only views, and the two writers. What a PR merges
// into - and whether it is a hotfix - are properties of the PR, not of the branch
// you happen to be standing on, so 'pr ok' asks gh rather than reading HEAD.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// prRequest is which pull request this run is about, settled before any plan is
// shown.
type prRequest struct {
	sub        string // "create" or "ok"; empty for the bare list and the numeric view
	num        string
	title      string
	headBranch string   // the PR's branch: read from the host for ok, from the push for create
	baseBranch string   // what the PR merges into, as the git host has it: ok only
	fork       bool     // headBranch is on another repo, such as a fork, not origin: ok only
	backOnly   bool     // the PR is merged already, and only dev's back-merge is left: ok only
	tool       hostTool // which CLI answers for this repo's host
	cli        string   // that tool as this machine spells it
}

var prNumRE = regexp.MustCompile(`^[0-9]+$`)

// hashRE is a full commit id, SHA-1 or SHA-256, so a field read from tea goes to git as nothing but one.
var hashRE = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// sortPr validates pr's own arguments - before the repo gate, same as the
// scripts: a malformed pr call is wrong anywhere, in a repo or not.
func (a *app) sortPr() error {
	// Shape only. Which tool answers waits for the host, which isn't known until we're
	// in a repo with a remote.
	switch strings.ToLower(a.cmd.arg) {
	case "ok":
		a.pr.sub, a.pr.num = "ok", a.cmd.arg2
		if !prNumRE.MatchString(a.pr.num) {
			return usageOf("pr ok").refuse("")
		}
	case "create":
		a.pr.sub = "create"
		a.pr.title = a.opt.message // sortCommand refused -m beside a typed title
		if a.pr.title == "" {
			a.pr.title = a.cmd.arg2
		}
	case "":
	default: // a number, since collapseCommand refused anything else
		a.pr.num = a.cmd.arg
	}
	return nil
}

// settlePrTool works out which CLI can answer for this repo, and refuses with the
// real reason when none can. Ordered deliberately - host first, tool second: asked
// the other way round, a Gitea repo was told to install a GitHub client it would
// never use, and the answer never mentioned the host that decided it.
func (a *app) settlePrTool() error {
	if !a.hasOrigin() {
		return usagef("No 'origin' remote, so there is nowhere to open a pull request. Connect one first: %s repo connect <url>, or <owner/name> for a GitHub repo.", meName)
	}
	a.pr.tool, a.pr.cli = a.originTool()
	if a.pr.tool == toolGlab && !a.acct.bypassed {
		// The account's token and host, so glab needs no login of its own.
		a.glabTokenEnv(nil)
	}
	if a.pr.tool != toolNone {
		return nil
	}
	// A host we could name, and nothing here that speaks to it. When the tool's
	// name on PATH is only this binary, that is the thing to say, not "install it".
	if host := a.originHost(); host != "" {
		want := teaNames
		if isGitHubHost(host) {
			want = []string{"gh"}
		} else if isGitLabHost(host) {
			want = []string{"glab"}
		}
		if err := shadowed(want...); err != nil {
			return err
		}
		return usagef("Nothing installed here can talk to %s. %s", host, a.hostCLIHint())
	}
	// No host to name. Not a refusal, since a remote we don't understand never triggers
	// one. gh gets the last word, and explains itself if the remote isn't one it serves.
	if inPath("gh") {
		a.pr.tool, a.pr.cli = toolGh, "gh"
		return nil
	}
	if err := shadowed("gh"); err != nil {
		return err
	}
	return usagef("Can't tell which git host '%s' is, and no CLI for one is installed to ask. %s",
		maskURL(a.originURL()), a.hostCLIHint())
}

// The pull-request vocabulary, per tool. Every caller - the preview and the
// command alike - spells its operation through these, so the plan and the run
// cannot describe different things.

// glabArgs adds the repo, for the reason glabRepoArg gives.
func (a *app) glabArgs(args ...string) []string {
	return append(args, "-R", a.glabRepoArg())
}

// ghArgs adds origin as the repo. Left to itself gh picks the remote 'gh repo set-default' marked, or with none its first by name, upstream ahead of origin, so a fork's clone listed and opened pull requests on the repo it was forked from (2026120415311055). With no host or path to name, gh does its own lookup.
func (a *app) ghArgs(args ...string) []string {
	if repo := a.ghRepoArg(); repo != "" {
		return append(args, "-R", repo)
	}
	return args
}

// teaArgs is a tea command naming origin as the remote it reads its repo and login from. Left to itself tea takes main's remote, then upstream, then origin, so a fork's clone acted on the repo it was forked from (2026120519113980). Callers put the PR number after every flag, since tea 0.9.2 reads no flag after it.
func teaArgs(cmd ...string) []string {
	return append(cmd, "--remote", "origin")
}

// ghRepoArg is origin as ghArgs names it, or nothing when origin's URL has no host and path to give.
func (a *app) ghRepoArg() string {
	ref := a.originRef()
	if ref.host == "" || ref.owner == "" || ref.name == "" {
		return ""
	}
	return ref.host + "/" + ref.owner + "/" + ref.name
}

func (a *app) prListArgs() []string {
	if a.pr.tool == toolGlab {
		return a.glabArgs("mr", "list")
	}
	if a.pr.tool == toolTea {
		return teaArgs("pulls", "list")
	}
	return a.ghArgs("pr", "list")
}

// prViewArgs is a list of calls, not one: gh and glab view and then diff. tea has no diff in any release, and its detail view ignores --fields and --output, so it's the one call, and teaPrDiff gets the diff from git.
func (a *app) prViewArgs() [][]string {
	if a.pr.tool == toolGlab {
		return [][]string{a.glabArgs("mr", "view", a.pr.num), a.glabArgs("mr", "diff", a.pr.num)}
	}
	if a.pr.tool == toolTea {
		return [][]string{append(teaArgs("pulls"), a.pr.num)}
	}
	return [][]string{a.ghArgs("pr", "view", a.pr.num), a.ghArgs("pr", "diff", a.pr.num)}
}

func (a *app) prCreateArgs() []string {
	base := a.prTarget()
	if a.pr.tool == toolGlab {
		return a.glabArgs("mr", "create", a.prBaseFlag(), base, "--source-branch", a.pr.headBranch, "--title", a.pr.title, "--description", "", "--yes")
	}
	if a.pr.tool == toolTea {
		return append(teaArgs("pulls", "create"), a.prBaseFlag(), base, "--head", a.pr.headBranch, "--title", a.pr.title)
	}
	return a.ghArgs("pr", "create", a.prBaseFlag(), base, "--head", a.pr.headBranch, "--title", a.pr.title, "--body", "")
}

// prBaseFlag is how each tool names the branch a new PR goes into. The plan line
// reads it too, since glab has no --base.
func (a *app) prBaseFlag() string {
	if a.pr.tool == toolGlab {
		return "--target-branch"
	}
	return "--base"
}

func (a *app) prApproveArgs() []string {
	if a.pr.tool == toolGlab {
		return a.glabArgs("mr", "approve", a.pr.num)
	}
	if a.pr.tool == toolTea {
		return append(teaArgs("pulls", "approve"), a.pr.num)
	}
	return a.ghArgs("pr", "review", a.pr.num, "--approve")
}

// prMergeArgs deletes the PR's branch with the merge, except for a fork's: that
// branch isn't ours, and gh's --delete-branch would still take a local branch of
// the same name, such as main.
func (a *app) prMergeArgs() []string {
	if a.pr.tool == toolGlab {
		if a.pr.fork {
			return a.glabArgs("mr", "merge", a.pr.num, "--yes")
		}
		return a.glabArgs("mr", "merge", a.pr.num, "--remove-source-branch", "--yes")
	}
	if a.pr.tool == toolTea {
		return append(teaArgs("pulls", "merge"), "--style", "merge", a.pr.num)
	}
	if a.pr.fork {
		return a.ghArgs("pr", "merge", a.pr.num, "--merge")
	}
	return a.ghArgs("pr", "merge", a.pr.num, "--merge", "--delete-branch")
}

// prCleanArgs is the branch delete gh folds into its own merge and tea does not.
// Without it 'pr ok' merges and leaves both feature branches standing on a Gitea
// host - the same command tidying up on one git host and not the other. None for
// a fork's PR, as in prMergeArgs.
func (a *app) prCleanArgs() []string {
	if a.pr.tool == toolTea && !a.pr.fork {
		return append(teaArgs("pulls", "clean"), a.pr.num)
	}
	return nil
}

// prLocalCleanArgs is the local half of the branch delete, for a merge that takes only the git host's copy: glab's --remove-source-branch, and gh's --delete-branch once -R names the repo, since gh then skips its local delete (gh 2.96). tea's clean, and gh left to find the repo itself, take both. -D as gh does it, since the preflight refused a branch with commits origin's copy lacks, and the run asks again just before. Not while pr ok stays on that branch, which git won't delete, and not for a fork's PR, whose branch only shares a name with ours.
func (a *app) prLocalCleanArgs() []string {
	head := a.pr.headBranch
	hostOnly := a.pr.tool == toolGlab || (a.pr.tool == toolGh && a.ghRepoArg() != "")
	if !hostOnly || a.pr.fork || !a.branchExistsLocal(head) || (head == a.currentBranch() && !a.prOkMoves()) {
		return nil
	}
	return []string{"branch", "-D", head}
}

// gitDisp is a git call the way step announces it, for one run best-effort.
func gitDisp(args []string) string {
	words := make([]string, len(args))
	for i, arg := range args {
		words[i] = shellWord(arg, false)
	}
	return "git " + strings.Join(words, " ")
}

// glabMR is the part of glab's JSON for a merge request that we read. A small
// reader takes the 6 fields: encoding/json cost 344 KB of binary for them. The
// project IDs are numbers as written, and differ when the source is a fork.
type glabMR struct {
	IID           string
	State         string
	Source        string
	Target        string
	SourceProject string
	TargetProject string
}

// readGlabMR reads one merge request from glab's JSON: the object itself, or in a list the first one whose source is the project itself, since glab's --source-branch matches a fork's branch of that name too (2026120313540098). Only top-level members count, so the author's "state" never reads as the merge request's.
func readGlabMR(out string, list bool) (glabMR, bool) {
	j := &jsonScan{s: out}
	if !list {
		mr, read := j.glabMR()
		j.ws()
		if !read || j.i != len(j.s) {
			return glabMR{}, false
		}
		return mr, true
	}
	// The rest of a list goes unread once one is found.
	var own glabMR
	found := false
	if j.eat('[') {
		j.items(']', func() bool {
			mr, read := j.glabMR()
			if read && mr.SourceProject == mr.TargetProject {
				own, found = mr, true
				return false
			}
			return read
		})
	}
	return own, found
}

// glabMR reads one merge request object.
func (j *jsonScan) glabMR() (glabMR, bool) {
	var mr glabMR
	read := j.eat('{') && j.items('}', func() bool {
		key, ok := j.str()
		if !ok || !j.eat(':') {
			return false
		}
		switch key {
		case "iid":
			mr.IID, ok = j.wholeNumber()
		case "source_project_id":
			mr.SourceProject, ok = j.wholeNumber()
		case "target_project_id":
			mr.TargetProject, ok = j.wholeNumber()
		case "state":
			mr.State, ok = j.str()
		case "source_branch":
			mr.Source, ok = j.str()
		case "target_branch":
			mr.Target, ok = j.str()
		default:
			ok = j.skip(0)
		}
		return ok
	})
	return mr, read
}

// readGhOwnPr is the number of the first PR in gh's 'pr list --json number,isCrossRepository' whose branch is on origin itself, or "". gh's --head matches a fork's branch of that name too (2026120313540098).
func readGhOwnPr(out string) string {
	j := &jsonScan{s: out}
	own := ""
	if j.eat('[') {
		j.items(']', func() bool {
			num, cross := "", ""
			read := j.eat('{') && j.items('}', func() bool {
				key, ok := j.str()
				if !ok || !j.eat(':') {
					return false
				}
				switch key {
				case "number":
					num, ok = j.wholeNumber()
				case "isCrossRepository":
					cross = j.lit()
					ok = cross == "true" || cross == "false"
				default:
					ok = j.skip(0)
				}
				return ok
			})
			if read && cross == "false" && num != "" {
				own = num
				return false
			}
			return read
		})
	}
	return own
}

var jsonNumberRE = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][-+]?[0-9]+)?$`)

// jsonScan walks JSON text by hand, for readers that want a few fields.
type jsonScan struct {
	s string
	i int
}

func (j *jsonScan) ws() {
	for j.i < len(j.s) && strings.IndexByte(" \t\r\n", j.s[j.i]) >= 0 {
		j.i++
	}
}

// peek says whether c comes next, after any whitespace.
func (j *jsonScan) peek(c byte) bool {
	j.ws()
	return j.i < len(j.s) && j.s[j.i] == c
}

// eat steps over c if it comes next.
func (j *jsonScan) eat(c byte) bool {
	if !j.peek(c) {
		return false
	}
	j.i++
	return true
}

// items reads the members of an object or array whose opener was just read,
// one call of item each, with the commas between and the closer.
func (j *jsonScan) items(end byte, item func() bool) bool {
	if j.eat(end) {
		return true
	}
	for {
		if !item() {
			return false
		}
		if j.eat(end) {
			return true
		}
		if !j.eat(',') {
			return false
		}
	}
}

// wholeNumber is a JSON number with no sign, fraction or exponent, as written.
func (j *jsonScan) wholeNumber() (string, bool) {
	n := j.lit()
	return n, jsonNumberRE.MatchString(n) && strings.Trim(n, "0123456789") == ""
}

// lit is a number, true, false or null, as written.
func (j *jsonScan) lit() string {
	j.ws()
	start := j.i
	for j.i < len(j.s) && strings.IndexByte("+-.0123456789Eaeflnrstu", j.s[j.i]) >= 0 {
		j.i++
	}
	return j.s[start:j.i]
}

// str reads a string with its escapes decoded.
func (j *jsonScan) str() (string, bool) {
	if !j.eat('"') {
		return "", false
	}
	var b strings.Builder
	for j.i < len(j.s) {
		c := j.s[j.i]
		j.i++
		switch {
		case c == '"':
			return b.String(), true
		case c < 0x20:
			return "", false
		case c != '\\':
			b.WriteByte(c)
		case j.i < len(j.s) && strings.IndexByte(`"\/`, j.s[j.i]) >= 0:
			b.WriteByte(j.s[j.i])
			j.i++
		case j.i < len(j.s) && strings.IndexByte("bfnrt", j.s[j.i]) >= 0:
			b.WriteByte("\b\f\n\r\t"[strings.IndexByte("bfnrt", j.s[j.i])])
			j.i++
		default:
			r, ok := j.hex4()
			if !ok {
				return "", false
			}
			// A pair of escapes stands for one rune past U+FFFF.
			if utf16.IsSurrogate(r) && strings.HasPrefix(j.s[j.i:], `\u`) {
				back := j.i
				j.i++
				if low, ok := j.hex4(); ok && utf16.DecodeRune(r, low) != utf8.RuneError {
					r = utf16.DecodeRune(r, low)
				} else {
					j.i = back
				}
			}
			b.WriteRune(r)
		}
	}
	return "", false
}

// hex4 reads 'u' and 4 hex digits, the tail of a \u escape.
func (j *jsonScan) hex4() (rune, bool) {
	if j.i+5 > len(j.s) || j.s[j.i] != 'u' {
		return 0, false
	}
	n, err := strconv.ParseUint(j.s[j.i+1:j.i+5], 16, 16)
	if err != nil {
		return 0, false
	}
	j.i += 5
	return rune(n), true
}

// skip steps over one value of any kind. The depth bound keeps hostile nesting
// off the stack.
func (j *jsonScan) skip(depth int) bool {
	switch {
	case depth > 1000:
		return false
	case j.peek('"'):
		_, ok := j.str()
		return ok
	case j.peek('{'), j.peek('['):
		end := byte('}')
		if j.s[j.i] == '[' {
			end = ']'
		}
		j.i++
		return j.items(end, func() bool {
			if end == '}' {
				if _, ok := j.str(); !ok || !j.eat(':') {
					return false
				}
			}
			return j.skip(depth + 1)
		})
	}
	v := j.lit()
	return v == "true" || v == "false" || v == "null" || jsonNumberRE.MatchString(v)
}

// prDisp is one call written out the way the preview shows it.
func (a *app) prDisp(args []string) string { return a.pr.cli + " " + strings.Join(args, " ") }

// parseTeaTable reads tea's tabular output: a header line naming the fields, then a row
// per record. Anything else comes back empty, which callers read as "couldn't tell".
func parseTeaTable(out string) []map[string]string {
	lines := splitLines(out)
	if len(lines) < 2 {
		return nil
	}
	header := strings.Split(lines[0], "\t")
	records := make([]map[string]string, 0, len(lines)-1)
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "" {
			continue
		}
		cells := strings.Split(line, "\t")
		record := map[string]string{}
		for i, name := range header {
			if i < len(cells) {
				record[strings.ToLower(unquoteCell(name))] = unquoteCell(cells[i])
			}
		}
		records = append(records, record)
	}
	return records
}

// unquoteCell strips the double quotes tea's tsv writer puts around every field,
// header names included. Left on, every lookup misses and every value takes them
// into whatever it was compared against.
func unquoteCell(cell string) string {
	cell = strings.TrimSpace(cell)
	if len(cell) >= 2 && strings.HasPrefix(cell, `"`) && strings.HasSuffix(cell, `"`) {
		cell = cell[1 : len(cell)-1]
	}
	return strings.TrimSpace(cell)
}

// headBranchName drops the 'owner:' a git host puts in front of a head branch that
// lives on a fork. What we compare against, and later hand git, is the branch.
func headBranchName(head string) string {
	if colon := strings.LastIndex(head, ":"); colon >= 0 {
		return head[colon+1:]
	}
	return head
}

// prPreflight is everything the writers need settled before a plan is shown, so
// nothing can fail after it was confirmed.
func (a *app) prPreflight() error {
	prBranch := a.currentBranch()
	if prBranch == "" {
		return errDetached()
	}
	if a.pr.sub == "ok" {
		return a.prAcceptPreflight(prBranch)
	}
	if prBranch == a.mergeTarget() || prBranch == a.defaultBranch() {
		// br create would leave the commits here.
		if a.ownCommitsAhead() {
			return usagef("'%s' is what pull requests merge into; there is nothing to propose. Move its commits to a new branch first with %s.", prBranch, a.keepOffText(true))
		}
		return usagef("'%s' is what pull requests merge into; there is nothing to propose. Start a branch first: %s br create <name>", prBranch, meName)
	}
	head, err := a.prCreateHead(prBranch)
	if err != nil {
		return err
	}
	a.pr.headBranch = head
	// No title given: the last commit subject is what the work is called already.
	if a.pr.title == "" {
		a.pr.title = headSubject()
	}
	if a.pr.title == "" {
		return usagef("No commits on '%s' yet; nothing to propose.", prBranch)
	}
	if err := a.refuseUnrelatedPr(prBranch); err != nil {
		return err
	}
	// An open PR for this branch already is the answer to 'pr create' - say so
	// instead of letting the git host error.
	if existing := a.openPrForBranch(head); existing != "" {
		return usagef("PR #%s is already open for '%s'. View it: %s", existing, head, pasteLine(runtime.GOOS, meName+" pr", existing))
	}
	return nil
}

// headSubject is HEAD's commit subject, or "" before the first commit. git log put a signature check ahead of it under log.showSignature, and the pr went out titled with both (2026120313540034).
func headSubject() string {
	// rev-list puts a "commit <hash>" line ahead of the subject. --no-commit-header drops it, but only from git 2.33, and an older git refused the read, which said there were no commits.
	_, subject, _ := strings.Cut(runOut("git", pinnedRead("rev-list", "-1", "--format=%s", "HEAD")...), "\n")
	return subject
}

// refuseUnrelatedPr: GitHub and Gitea won't open a pull request from a branch that
// shares no commit with its base, and they say so only after the park push has
// published it. GitLab opens and merges one, so glab is left to it. The base is
// origin's, which is what the git host compares against. A shallow clone can't tell,
// and the git host has the whole history, so it's left to the git host too.
func (a *app) refuseUnrelatedPr(branch string) error {
	if a.pr.tool == toolGlab {
		return nil
	}
	base := a.prTarget()
	refs := a.branchRefs()
	baseRef := "refs/remotes/origin/" + base
	if refs.tip[baseRef] == "" {
		baseRef = "refs/heads/" + base
	}
	if refs.tip[baseRef] == "" || refs.tip["refs/heads/"+branch] == "" {
		return nil
	}
	if runOK("git", "merge-base", "refs/heads/"+branch, baseRef) || runOut("git", "rev-parse", "--is-shallow-repository") == "true" {
		return nil
	}
	return usagef("'%s' shares no history with '%s', so %s won't open a pull request for it. Nothing was done. Joining unrelated histories is raw-git territory: %s",
		branch, base, a.hostName(), pasteLine(runtime.GOOS, "git merge --no-ff --allow-unrelated-histories", strings.TrimPrefix(strings.TrimPrefix(baseRef, "refs/heads/"), "refs/remotes/")))
}

// prTarget is what the PR merges into. For create it's read off the branch the
// park push lands on, never the current branch's name, which opened a hotfix's PR
// on dev. For ok it's the base the git host has, since that's where the merge goes
// whatever the head is called: a hotfix opened against dev on the web page never
// reaches main, and a branch opened against main does.
func (a *app) prTarget() string {
	if a.pr.sub == "ok" {
		return a.pr.baseBranch
	}
	return a.branchTarget(a.pr.headBranch)
}

// prOkBackMerges is whether pr ok owes dev a merge afterward: the PR went into the
// default branch, and dev is a branch of its own. Read off the base, not the head's
// name, for the reason prTarget gives.
func (a *app) prOkBackMerges() bool {
	return a.pr.sub == "ok" && a.pr.baseBranch == a.defaultBranch() && a.mergeTarget() != a.pr.baseBranch
}

// prBackMergeLeft: a PR into the default branch whose merge origin's dev doesn't
// have. Read off origin's copies, as fetched, since the back-merge merges origin's.
func (a *app) prBackMergeLeft() bool {
	dev := a.mergeTarget()
	if !a.prOkBackMerges() || !a.branchExistsRemote(a.pr.baseBranch) || !a.branchExistsRemote(dev) {
		return false
	}
	return !a.isAncestor("refs/remotes/origin/"+a.pr.baseBranch, "refs/remotes/origin/"+dev)
}

// prCreateHead is the branch on origin the park push sends the work to, which the
// pull request has to name.
func (a *app) prCreateHead(branch string) (string, error) {
	return a.parkHead(branch)
}

// openPrForBranch is the number of the open PR proposing this branch from origin, or nothing - which covers both "there isn't one" and "we couldn't ask". Only a courtesy message hangs off it, so the two collapsing into one answer costs nothing.
func (a *app) openPrForBranch(prBranch string) string {
	var out string
	var ok bool
	switch a.pr.tool {
	case toolGlab:
		out, ok = runOutOK(a.pr.cli, a.glabArgs("mr", "list", "--source-branch", prBranch, "--output", "json")...)
	case toolTea:
		out, ok = runOutOK(a.pr.cli, append(teaArgs("pulls", "list"), "--state", "open", "--fields", "index,head", "--output", "tsv")...)
	default:
		out, ok = runOutOK("gh", a.ghArgs("pr", "list", "--head", prBranch, "--state", "open", "--json", "number,isCrossRepository")...)
	}
	if !ok {
		return ""
	}
	return ownOpenPr(a.pr.tool, out, prBranch)
}

// ownOpenPr picks the open PR from origin's own branch out of a tool's list. A fork's PR from a branch of the same name isn't this branch's, and each tool's list has those too.
func ownOpenPr(tool hostTool, out, prBranch string) string {
	switch tool {
	case toolGlab:
		mr, _ := readGlabMR(out, true)
		return mr.IID
	case toolTea:
		// tea lists every open PR, a fork's head as owner:branch, and a branch name can't hold a colon.
		for _, record := range parseTeaTable(out) {
			if record["head"] == prBranch {
				return record["index"]
			}
		}
		return ""
	}
	return readGhOwnPr(out)
}

// readPr asks the git host which branch a PR proposes, which one it goes into, whether it's still open, and whether the branch is on another repo, such as a fork. A fork's branch can share a name with one of origin's, main included, so the name alone doesn't say which. A nil error is "we got an answer"; the caller refuses with the error, before the plan.
func (a *app) readPr() (head, base, state string, fork bool, err error) {
	if a.pr.tool == toolGlab {
		out, ran := runOutOK(a.pr.cli, a.glabArgs("mr", "view", a.pr.num, "--output", "json")...)
		mr, read := readGlabMR(out, false)
		if !ran || !read || mr.Source == "" || mr.Target == "" {
			return "", "", "", false, a.errPrUnread()
		}
		// glab says 'opened' where gh and tea say open.
		state = strings.ToLower(mr.State)
		if state == "opened" {
			state = "open"
		}
		return mr.Source, mr.Target, state, mr.SourceProject != mr.TargetProject, nil
	}
	if a.pr.tool == toolTea {
		record, err := a.readTeaPr(teaPrFields)
		if err != nil {
			return "", "", "", false, err
		}
		// tea puts the fork's owner before the branch, and 'delete:' for a fork that's gone. A branch name can't hold a colon.
		head = record["head"]
		return headBranchName(head), record["base"], record["state"], strings.Contains(head, ":"), nil
	}
	info, ran := runOutOK("gh", a.ghArgs("pr", "view", a.pr.num, "--json", "headRefName,baseRefName,state,isCrossRepository", "--jq", ".headRefName, .baseRefName, .state, .isCrossRepository")...)
	fields := splitLines(info)
	if !ran || len(fields) != 4 || (fields[3] != "true" && fields[3] != "false") {
		return "", "", "", false, a.errPrUnread()
	}
	return fields[0], fields[1], fields[2], fields[3] == "true", nil
}

func (a *app) errPrUnread() error {
	return usagef("Can't read PR #%s; check the number, and that %s can see this repo.", a.pr.num, a.pr.cli)
}

// teaPrPage is the most a Gitea gives in one page unless its admin set MAX_RESPONSE_ITEMS higher. teaPrPages caps the walk at 5000 pull requests. teaPrFields is what readPr reads, and the diff adds base-commit, Gitea's stored merge base.
const (
	teaPrPage   = 50
	teaPrPages  = 100
	teaPrFields = "index,head,base,state"
)

// readTeaPr finds the PR in tea's list, newest first, a page at a time. tea's detail view, pulls <n>, ignores --fields and --output in every release up to 0.16.0, and 0.12.0 and later answer only json there, without the fork's owner. Before 0.12.0 tea drops --page and --limit and lists the Gitea's first page alone, so a second page that starts where the first did says so (2026120619033412).
func (a *app) readTeaPr(fields string) (map[string]string, error) {
	want := strings.TrimLeft(a.pr.num, "0")
	n, numErr := strconv.ParseUint(a.pr.num, 10, 64)
	numbered := numErr == nil
	first := ""
	for page := 1; page <= teaPrPages; page++ {
		out, ran := runOutOK(a.pr.cli, append(teaArgs("pulls", "list"), "--state", "all", "--fields", fields, "--output", "tsv", "--limit", strconv.Itoa(teaPrPage), "--page", strconv.Itoa(page))...)
		records := parseTeaTable(out)
		if !ran || len(records) == 0 {
			break
		}
		if page == 1 {
			first = records[0]["index"]
			// Gitea lists by creation time, newest first, and hands out numbers in that order, so nothing above the first can be a PR. Said at once, rather than after every page, or as tea before 0.12.0's refusal (2026120718074692).
			if newest, err := strconv.ParseUint(first, 10, 64); err == nil && numbered && n > newest {
				return nil, usagef("There's no PR #%s. The newest is #%s.", a.pr.num, first)
			}
		} else if records[0]["index"] == first {
			return nil, usagef("Can't find PR #%s in the newest pull requests %s lists, and tea before 0.12.0 lists no more than those. Check the number, or update tea to 0.12.0 or later.", a.pr.num, a.pr.cli)
		}
		for _, record := range records {
			if strings.TrimLeft(record["index"], "0") == want {
				return record, nil
			}
		}
		// Past where it would be, as with an issue's number, since issues share the count.
		if last, err := strconv.ParseUint(records[len(records)-1]["index"], 10, 64); err == nil && numbered && n > last {
			break
		}
	}
	return nil, a.errPrUnread()
}

// prAcceptPreflight is 'pr ok <n>', which runs from anywhere: ask gh which branch the PR proposes and whether it's still open, with no fallback to the current branch.
func (a *app) prAcceptPreflight(prBranch string) error {
	head, base, state, fork, err := a.readPr()
	if err != nil {
		return err
	}
	if head == "" || base == "" {
		return a.errPrUnread()
	}
	a.pr.headBranch, a.pr.baseBranch, a.pr.fork = head, base, fork
	// A merge that went through on the git host, in a run that stopped or failed after
	// it, still owes dev the back-merge, and a rerun finishes it.
	if strings.EqualFold(state, "merged") && a.prBackMergeLeft() {
		if a.treeDirty() {
			return usagef("PR #%s is merged, but '%s' doesn't have it yet, and this tree has changes the merge into '%s' would carry. Park them first: %s sync", a.pr.num, a.mergeTarget(), a.mergeTarget(), meName)
		}
		a.pr.backOnly = true
		a.out.status("PR #" + a.pr.num + " is merged, but '" + a.mergeTarget() + "' doesn't have it yet; merging it back.")
		return nil
	}
	// Case-insensitively: gh answers 'OPEN' and tea answers 'open', and comparing
	// against one spelling makes every PR on the other git host read as already closed.
	if !strings.EqualFold(state, "open") {
		return usagef("PR #%s is %s, not open; there is nothing to accept.", a.pr.num, strings.ToLower(state))
	}
	if err := refuseOptionShapedRefs(a.pr.headBranch, a.pr.baseBranch); err != nil {
		return err
	}
	if err := a.refuseProtectedPrHead(); err != nil {
		return err
	}
	// The base can be any branch the PR was opened against, and the checkout after
	// the merge would fail on one this clone has never fetched, with the merge done.
	if a.prOkMoves() && !a.branchExistsLocal(a.pr.baseBranch) && !a.branchExistsRemote(a.pr.baseBranch) {
		return usagef("PR #%s goes into '%s', which this clone has no copy of, so the checkout after the merge would fail. Fetch it first:\n  %s", a.pr.num, a.pr.baseBranch, pasteLine(runtime.GOOS, "git fetch origin", a.pr.baseBranch+":refs/remotes/origin/"+a.pr.baseBranch))
	}
	// The git host merges what origin already has, then the branch goes local and remote.
	// Work that never reached origin is outside the PR and outside the merge -
	// refuse, don't lose it.
	if a.treeDirty() || isAhead() {
		if prBranch == a.pr.headBranch && !a.pr.fork {
			return usagef("'%s' has changes that aren't on origin, so PR #%s can't include them. Run '%s sync' first.", prBranch, a.pr.num, meName)
		}
		return usagef("'%s' has changes that aren't on origin. Park them first: %s sync", prBranch, meName)
	}
	// Asked of the PR's own branch by name, wherever we are standing: gh deletes it
	// with 'branch -D' either way, and '@{u}' above answers nothing at all for a
	// branch that was pushed without -u - so standing on that one, the guard passed
	// and the commits went with the branch. A fork's PR deletes nothing, and a
	// branch here of the same name isn't its.
	if !a.pr.fork && a.branchExistsLocal(a.pr.headBranch) {
		if !a.branchExistsRemote(a.pr.headBranch) {
			return usagef("'%s' is here but not on origin, so PR #%s holds none of it - and it would be deleted. Push it first:\n  %s", a.pr.headBranch, a.pr.num, pasteLine(runtime.GOOS, "git push -u origin", a.pr.headBranch))
		}
		if branchHasUnpushed(a.pr.headBranch) {
			return usagef("'%s' has commits that never reached origin, so PR #%s can't include them - and it would be deleted. Push them first:\n  %s", a.pr.headBranch, a.pr.num, pasteLine(runtime.GOOS, "git push origin", a.pr.headBranch))
		}
	}
	return nil
}

// refuseProtectedPrHead: every tool's merge deletes the PR's branch, on the git
// host and here, so a PR from main or dev (opened on the git host's page, since
// pr create won't) would take that branch with it. Refused, as br merge refuses
// landing one, rather than merged with the delete left off, since release is how
// dev goes into main. A fork's main or dev isn't origin's, and its merge deletes
// nothing.
func (a *app) refuseProtectedPrHead() error {
	head := a.pr.headBranch
	if a.pr.fork || !a.isProtectedBranch(head) {
		return nil
	}
	release := ""
	if head == a.mergeTarget() && a.pr.baseBranch == a.defaultBranch() {
		release = " To merge " + head + " into " + a.pr.baseBranch + " as a release: " + meName + " release"
	}
	return usagef("PR #%s proposes '%s', a protected branch, and pr ok deletes the branch it merges, on %s and here. Nothing was done. Merge it on %s's page, keeping the branch.%s",
		a.pr.num, head, a.hostName(), a.hostName(), release)
}

// cmdPrView: bare lists open PRs; a number views one plus its diff.
func (a *app) cmdPrView() error {
	if a.pr.num == "" {
		return a.step(a.pr.cli, a.prListArgs()...)
	}
	for _, call := range a.prViewArgs() {
		if err := a.step(a.pr.cli, call...); err != nil {
			return err
		}
	}
	if a.pr.tool == toolTea {
		return a.teaPrDiff()
	}
	return nil
}

// teaPrDiff shows a Gitea PR's diff, since tea has no diff command in any release up to 0.16.0 (2026120716011645). Gitea keeps each PR's head at refs/pull/<n>/head in the base repo, a fork's PR included, so git fetches it and diffs from the merge base Gitea stored, as gh and glab show it. That one still holds once the PR is merged, when the base holds the head and a diff from today's merge base is empty.
func (a *app) teaPrDiff() error {
	record, err := a.readTeaPr(teaPrFields + ",base-commit")
	if err != nil {
		return err
	}
	base := record["base"]
	if base == "" {
		return a.errPrUnread()
	}
	// The head alone, which brings the stored merge base with it, so a base deleted since the merge doesn't matter (2026120718074445).
	if err := a.step("git", "fetch", "--quiet", "origin", "refs/pull/"+strings.TrimLeft(a.pr.num, "0")+"/head"); err != nil {
		return err
	}
	if from := record["base-commit"]; hashRE.MatchString(from) && runOK("git", "cat-file", "-e", from+"^{commit}") {
		return a.step("git", diffArgs(from, "FETCH_HEAD", "--")...)
	}
	// A Gitea that stores none, or a base rewritten since, leaves git to find the merge base. The head is held by its id, since the base's fetch takes FETCH_HEAD. No refspec, so no tracking ref is made for a base this clone doesn't track, which nothing would update or prune. One it does track moves, as any fetch of it would.
	head, ok := runOutOK("git", "rev-parse", "--verify", "--quiet", "FETCH_HEAD^{commit}")
	if !ok || !hashRE.MatchString(head) {
		return a.errPrUnread()
	}
	if err := a.step("git", "fetch", "--quiet", "origin", "refs/heads/"+base); err != nil {
		return err
	}
	return a.step("git", diffArgs("FETCH_HEAD..."+head, "--")...)
}

func (a *app) cmdPrCreate() error {
	// The git host can only diff what origin has, so park the work first - same as br merge
	// and release do.
	if err := a.cmdPush(); err != nil {
		return err
	}
	// Announced by hand rather than through step, like the approve below: step would
	// print --head and --body too, which the preview doesn't, so the two lines would
	// disagree.
	return a.stepAs(a.prCreateDisp(), a.pr.cli+" "+a.prCreateVerb(), a.pr.cli, a.prCreateArgs()...)
}

func (a *app) prCreateVerb() string {
	switch a.pr.tool {
	case toolTea:
		return "pulls create"
	case toolGlab:
		return "mr create"
	}
	return "pr create"
}

// prCreateDisp is the one line the preview and the run both show for a create -
// the title and the base, without the flags neither of them promised.
func (a *app) prCreateDisp() string {
	return a.pr.cli + " " + a.prCreateVerb() + " " + a.prBaseFlag() + " " + a.prTarget() + " --title " + shellWord(a.pr.title, true)
}

// prOkLine names the PR's branch and the base the git host merges it into, for the
// state block. Empty for pr create, whose base the plan line names.
func (a *app) prOkLine() string {
	if a.pr.sub != "ok" || a.pr.headBranch == "" || a.pr.baseBranch == "" {
		return ""
	}
	from := " from "
	if a.pr.fork {
		from = " from a fork's "
	}
	return "#" + a.pr.num + from + a.pr.headBranch + " into " + a.pr.baseBranch
}

// prOkMoves is whether pr ok ends on the PR's merge target rather than on the
// branch it started from. The merge deletes origin's copy of the PR's branch, so
// a branch tracking that one has nothing left to pull, and neither has a branch
// with no upstream. Any other branch stays, and its own upstream is pulled. The
// plan, the worktree check and the run all read this, and only before the merge,
// since the merge is what changes the answer. A fork's PR leaves origin's branch
// of the same name standing.
func (a *app) prOkMoves() bool {
	up := a.upstream().full
	return up == "" || (!a.pr.fork && up == "refs/remotes/origin/"+a.pr.headBranch)
}

func (a *app) cmdPrAccept() error {
	if a.pr.backOnly {
		return a.backMergeToDev()
	}
	// Resolve both before gh deletes the branch out from under us, and off the PR's
	// own head branch (resolved up front) rather than the current one - they need not
	// be the same.
	targetBranch := a.prTarget()
	backMerges := a.prOkBackMerges()
	moves := a.prOkMoves()
	localClean := a.prLocalCleanArgs()
	// What the git host merged, at least: origin's copy as fetched. Read before the
	// prune takes it.
	var headTip string
	if localClean != nil {
		headTip = runOut("git", "rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+a.pr.headBranch)
	}
	a.out.clean("")
	approve := a.prApproveArgs()
	a.out.status(a.prDisp(approve) + " ...")
	// Best-effort: both git hosts refuse to approve your own PR; merging is the part
	// that matters.
	if !a.inheritOK(a.pr.cli, approve...) {
		a.out.status("Could not approve (own PR?); merging anyway.")
	}
	a.out.resetBlank()
	if err := a.step(a.pr.cli, a.prMergeArgs()...); err != nil {
		return err
	}
	// The branch delete gh folds into its merge, for the tool that doesn't. Best
	// effort: the merge is what was asked for, and a branch somebody already removed
	// is not a failure worth ending the run on.
	if clean := a.prCleanArgs(); clean != nil {
		a.out.status(a.prDisp(clean) + " ...")
		if !a.inheritOK(a.pr.cli, clean...) {
			a.out.status("Could not delete the merged branch; it may already be gone.")
		}
		a.out.resetBlank()
	}
	// The merge removes the PR's branch on the remote but leaves our origin/* copy
	// behind, so an upstream still looks present. Prune first, so the pull below
	// reads what origin has now. Under --no-fetch origin isn't asked, and the pull
	// is skipped with it.
	if a.opt.fetch {
		a.out.status("git fetch --prune origin ...")
		a.fetchRemote()
	}
	// The plan's answer, settled before the merge. An upstream the prune took
	// anyway can only be one somebody else deleted since the first fetch, and
	// pulling it would fail after the merge went through.
	if moves || !a.hasUpstream() {
		if err := a.checkout(targetBranch); err != nil {
			return err
		}
	}
	if localClean != nil {
		a.out.clean("")
		// Asked again here, since the prompt can sit: a commit made on the branch
		// since then isn't in the PR.
		if headTip == "" || !a.isAncestor("refs/heads/"+a.pr.headBranch, headTip) {
			a.out.status("WARNING: '" + a.pr.headBranch + "' has commits PR #" + a.pr.num + " doesn't; left it alone.")
		} else {
			a.out.status(gitDisp(localClean) + " ...")
			if !a.inheritOK("git", localClean...) {
				a.out.status("WARNING: Couldn't delete '" + a.pr.headBranch + "' here; left it alone.")
			}
		}
		a.out.resetBlank()
	}
	if err := a.pullIfOnline(); err != nil {
		return err
	}
	// Same rule as br merge's hotfix: what reached the default branch still owes dev
	// a merge.
	if backMerges {
		return a.backMergeToDev()
	}
	return nil
}
