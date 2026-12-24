// The state display: the status block, the identity block, and the capped lists
// under them. What these print is what the user reads before saying yes, so every
// line either states something verified or says "unknown" - never a guess.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/yottacore/gitsby/internal/kit/tty"
)

// showList indents and prints a command's output, truncated to the terminal so
// nothing wraps and capped so a huge working tree can't scroll the prompt
// off-screen - the 'less -FX' idea without a pager.
// A tool that fails or is missing lists nothing and gives back why, its first line
// on stderr, so the caller doesn't read an empty list as "none".
func (a *app) showList(name string, args ...string) (failure string) {
	cmd := toolCmd(name, args...)
	var errText bytes.Buffer
	cmd.Stderr = &errText
	out, err := cmd.Output()
	if err != nil {
		a.lastListCount = 0
		for _, line := range splitLines(errText.String()) {
			if line = strings.TrimSpace(line); line != "" {
				return line
			}
		}
		return err.Error()
	}
	var outLines []string
	if len(out) > 0 {
		outLines = strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	}
	a.showLines(outLines)
	return ""
}

// terminalWidth: asked once. Every capped list was spawning its own tput, and
// measuring twice in one run would only let the plan and the after-shot wrap
// differently. The kernel is asked first, where the platform has the call, and
// tput only when that gives nothing.
func (a *app) terminalWidth() int {
	return a.termWidth.get(func() int {
		const fallback = 100
		if !tty.IsTerminal(os.Stdout) {
			return fallback
		}
		w := tty.Cols(os.Stdout)
		if w == 0 && inPath("tput") {
			// An answer that isn't a number leaves 0, which takes the fallback.
			w, _ = strconv.Atoi(runOut("tput", "cols"))
		}
		if w >= 40 {
			return w
		}
		return fallback
	})
}

// showLines is the same treatment for lines we already hold.
func (a *app) showLines(outLines []string) { a.showLinesAt("    ", outLines) }

// showLinesAt is showLines under a deeper indent, for a list inside the plan.
func (a *app) showLinesAt(indent string, outLines []string) {
	const maxLines = 25
	termWidth := a.terminalWidth()
	shown := 0
	for _, line := range outLines {
		if shown >= maxLines {
			break
		}
		if r := []rune(line); len(r) > termWidth-len(indent) {
			line = string(r[:termWidth-len(indent)-3]) + "..."
		}
		a.out.clean(indent + line)
		shown++
	}
	if len(outLines) > shown {
		a.out.cleanf("%s... and %d more", indent, len(outLines)-shown)
	}
	a.lastListCount = len(outLines)
}

// showChanges: short form on purpose - git status's long form buries the file
// list under paragraphs of hints.
func (a *app) showChanges() {
	a.out.clean("Local changes:")
	// connect with origin set commits everything and pushes it, so each file a
	// folder holds gets its own line. With no origin the plan lists them after.
	// Otherwise named too, or status.showUntrackedFiles=no leaves out what add takes.
	var failure string
	if a.tgt.connectMode == "push" {
		failure = a.showList("git", "status", "--short", "--untracked-files=all")
	} else {
		failure = a.showList("git", "status", "--short", "--untracked-files=normal")
	}
	// A status git refused, such as git 2.39's over status.showUntrackedFiles=false, isn't a clean tree (2026120215101442).
	if failure != "" {
		a.out.clean("    (unknown - git status failed: " + failure + ")")
	} else if a.lastListCount == 0 {
		a.out.clean("    (working tree clean)")
	}
}

// showIncoming is the other half of "what's going to change": what a pull would
// bring down on top of your work.
func (a *app) showIncoming() {
	if !a.hasUpstream() {
		return
	}
	_, behind := a.aheadBehind()
	if behind == 0 {
		return
	}
	a.out.clean("")
	a.out.cleanf("Incoming (%d commit(s) to pull):", behind)
	var lines []string
	// Three dots diff from the merge base, so commits of our own that the upstream lacks don't show up reversed, as if the pull would undo them. A diff that fails lists nothing.
	if out, _ := toolCmd("git", diffArgs("--name-status", "HEAD...@{u}")...).Output(); len(out) > 0 {
		lines = nameStatusColumns(string(out))
	}
	a.showLines(lines)
}

// nameStatusColumns lays out git diff --name-status, whose fields are split by
// tabs, which printable would show as escapes. The status is padded to the widest
// one, and a rename or copy reads 'old -> new' as git status --short has it. git
// quotes a name with a tab in it, so splitting on tabs can't cut one.
func nameStatusColumns(out string) []string {
	split := strings.Split(strings.TrimRight(out, "\n"), "\n")
	rows := make([][]string, 0, len(split))
	width := 0
	for _, line := range split {
		f := strings.Split(line, "\t")
		rows = append(rows, f)
		width = max(width, len(f[0]))
	}
	lines := make([]string, len(rows))
	for i, f := range rows {
		switch len(f) {
		case 1:
			lines[i] = f[0]
		case 2:
			lines[i] = fmt.Sprintf("%-*s  %s", width, f[0], f[1])
		default:
			lines[i] = fmt.Sprintf("%-*s  %s -> %s", width, f[0], f[1], strings.Join(f[2:], " "))
		}
	}
	return lines
}

// writesAccounts: account apply, set and unset write config files and touch no
// repo, so they show neither the repo state nor the identity block.
func (a *app) writesAccounts() bool {
	switch a.cmd.name {
	case "account-apply", "account-set", "account-unset":
		return true
	}
	return false
}

// identityWillPrint: whether this run reaches showIdentity. It gates only the live
// probes that feed the block, so over-broad costs a round trip, never an answer.
func (a *app) identityWillPrint() bool {
	if a.writesAccounts() {
		return false
	}
	if a.cmd.mutating {
		return true
	}
	return a.cmd.name == "status" || a.cmd.name == "whoami"
}

// showIdentity: who a remote-touching command will act as. Host aliases in
// ~/.ssh/config hide this, and with more than one account configured it is easy
// to push as the wrong person.
func (a *app) showIdentity(remoteURL string) {
	a.showAccountLine()
	// A key nothing reads is how you end up acting as the wrong account while
	// believing you configured it, so say so - once, here, rather than failing or
	// staying quiet.
	if len(a.cfg.unknown) > 0 {
		a.out.clean("Config file ..: " + nativePath(a.cfg.file))
		a.out.clean("Ignored keys .: " + strings.Join(a.cfg.unknown, ", "))
	}
	a.showSSHLine(remoteURL)
	author := commitIdentity()
	// git refuses an empty name but takes an empty email, so this is the one sign of it.
	if strings.HasSuffix(author, " <>") {
		author += "  (no email - commits get an empty address)"
	}
	a.out.clean("Author .......: " + author)
	a.showGhLine()
	a.showHostLine()
}

// showHostLine is the gh line's counterpart for every host gh does not serve. Without it a Gitea repo had no answer at all to the question this whole block exists for - the identity display quietly stopped covering the case rather than saying it couldn't, which is the one thing it is not allowed to do.
func (a *app) showHostLine() {
	host := a.originHost()
	// A clone goes through no host's CLI, and origin is the repo it's run from, not the one it clones.
	if host == "" || isGitHubHost(host) || a.cmd.name == "repo-clone" {
		return
	}
	tool, cli := a.originTool()
	line := host
	switch {
	case tool == toolNone:
		line += " - no CLI installed for it here, so git works and pull requests don't"
	case tool == toolGlab:
		// glab runs on the account's token, so it has no login of its own to name.
		line += " (" + cli + ")"
	case a.isOffline():
		line += " (" + cli + "): (unknown - offline, so " + cli + " wasn't asked)"
	default:
		who, failure := a.hostLogin(cli, host)
		switch {
		case failure != "":
			line += " (" + cli + "): (unknown - couldn't ask " + cli + ": " + failure + ")"
		case who == "":
			line += " (" + cli + "): (unknown - '" + cli + " login add' has no login for this host)"
		default:
			line += " (" + cli + "): " + who
		}
		// Only a write can act as the wrong account, so only a write gets the
		// comparison - the same rule the gh line above follows, and the reason this
		// block exists at all rather than only naming the host.
		if a.remote.isWrite {
			keyWho := a.sshLogin(a.remote.probeURL)
			if identityMismatchText(cli, who, keyWho) != "" {
				line += "  <-- NOT the ssh key's account ('" + keyWho + "')"
			} else if keyWho == "?" {
				line += " (no ssh identity to compare)"
			}
		}
	}
	a.out.clean("Git host .....: " + line)
}

// accountDecidedSomething: whether the account resolution actually changed how
// this run behaves - asked for or configured, not merely inferred. A single-account
// machine must never learn the feature exists.
func (a *app) accountDecidedSomething() bool {
	return a.acct.explicit || a.acct.name != "" || a.acct.switchedFrom != "" ||
		a.acct.usedHTTPSAuth || a.acct.usedSSHKey != "" || a.acct.usedIdentity
}

// acctLabel and acctCont are the Account block's first-line and continuation
// prefixes. Same width, so an explanation lines up in a column under the answer
// instead of wrapping wherever the terminal happens to end.
const (
	acctLabel = "Account ......: "
	acctCont  = "              : "
)

// dirLabel and remoteLabel lead the current-directory and remote lines, shared by
// every command that prints them so the tool cannot end up calling the same thing
// two names on two screens.
const (
	dirLabel    = "Current dir ..: "
	remoteLabel = "Remote .......: "
)

// noteWidth is the body width of a labeled note and of a usage line's meaning: 78
// columns with the label.
const noteWidth = 56

// showDirRemote leads a header with the current directory and the remote. A cwd
// nothing can name prints as empty; not worth stopping a display over.
func (a *app) showDirRemote(remoteDisp string) {
	wd, _ := os.Getwd()
	a.out.clean("")
	a.out.clean(dirLabel + wd)
	a.out.clean(remoteLabel + remoteDisp)
}

// accountFile names the accounts file, for advice that tells somebody to edit it.
// The discovered path where there is one, the default location where there isn't:
// "add a line to your config" is not advice until it says which file.
func (a *app) accountFile() string {
	if a.cfg.file != "" {
		return nativePath(a.cfg.file)
	}
	if d := defaultConfigFile(); d != "" {
		return nativePath(d)
	}
	return "~/.config/gitsby/config.shcl"
}

// accountFileRef points a fix at the accounts file in whichever way costs the
// reader least: the line above where the From block has already named it, the line
// below where showAccountFix is about to.
func (a *app) accountFileRef() string {
	if a.acct.fromFile {
		return "the file above"
	}
	return "the file below"
}

// accountSubject names the account a note is about, in whatever terms the config
// actually gave it: the login where one is known, otherwise the account's own name,
// which is the thing the reader has to go and edit. The old "(no login named)"
// named neither.
func (a *app) accountSubject() string {
	if who := a.accountWho(a.accountHost()); who != "" {
		return who
	}
	if a.acct.name != "" {
		return "'" + a.acct.name + "'"
	}
	return "the account asked for"
}

// showAccountFrom names where the account came from, and which file, on their own lines
// under the one they explain, since a path makes a line wrap.
func (a *app) showAccountFrom() {
	if a.acct.source == "" {
		return
	}
	from := upperFirst(a.acct.source)
	if a.acct.pickedBy != "" {
		from += ", because " + a.acct.pickedBy
	}
	a.showAccountNote("From", from+".")
	if a.acct.fromFile {
		a.showAccountNote("File", a.accountFile())
	}
}

// upperFirst capitalizes a sentence built from a fragment, so every note under the
// Account line starts like a sentence whichever fragment it was assembled from.
// Left alone where the first character is not a letter: '--any-identity' and a
// config key are spelled the way you type them.
func upperFirst(text string) string {
	if text == "" || text[0] < 'a' || text[0] > 'z' {
		return text
	}
	return string(text[0]-32) + text[1:]
}

// showAccountNote prints one labeled explanation under an identity line, wrapped at
// a fixed column rather than at whatever the terminal happens to be. A line given
// with a leading indent is a literal - a config line to type - and is printed as it
// stands, since wrapping one would make it wrong.
func (a *app) showAccountNote(label string, lines ...string) {
	for _, l := range noteLines(label, lines...) {
		a.out.clean(acctCont + l)
	}
}

// noteLines lays out one labeled note, so a refusal can use the same layout as
// the identity block without printing through it. A line that is one absolute path
// goes out whole: a path can hold a space, and macOS's own config folder does.
func noteLines(label string, lines ...string) []string {
	const labelWidth = 4 // 'Kept', the longest label
	head := label + ":" + strings.Repeat(" ", labelWidth-len(label)) + " "
	indent := strings.Repeat(" ", len(head))
	prefix := head
	var out []string
	for _, line := range lines {
		line = printable(line)
		if strings.HasPrefix(line, " ") {
			out = append(out, indent+line)
			continue
		}
		if filepath.IsAbs(line) || strings.HasPrefix(line, "/") {
			out = append(out, prefix+line)
			prefix = indent
			continue
		}
		for _, wrapped := range wrapWords(line, noteWidth) {
			out = append(out, prefix+wrapped)
			prefix = indent
		}
	}
	return out
}

// showAccountFix prints the edit that repairs the account. The file to make it in
// goes on its own line, because a path is the one thing here that can be
// arbitrarily long - unless the From line above already named it, which it does
// whenever the account came out of that same file.
func (a *app) showAccountFix(lines ...string) {
	a.showAccountNote("Fix", lines...)
	if !a.acct.fromFile {
		a.showAccountNote("File", a.accountFile())
	}
}

// showAccountKept says which parts of the account took effect anyway. The ssh key
// and the commit identity are applied outside the credential decision, so a flat
// "NOT applied" contradicted the SSH and Author lines printed directly under it -
// the exact confusion this block exists to prevent.
func (a *app) showAccountKept() {
	var parts, lines []string
	if a.acct.usedSSHKey != "" {
		parts, lines = append(parts, "SSH key"), append(lines, "SSH")
	}
	if a.acct.usedIdentity {
		parts, lines = append(parts, "commit identity"), append(lines, "Author")
	}
	if len(parts) == 0 {
		return
	}
	// Named one at a time. Pointing at "the SSH and Author lines" when only the
	// identity applied sent the reader looking for an SSH line that is not printed
	// at all, which reads as a second thing gone wrong.
	tail := " line below comes from."
	if len(lines) > 1 {
		tail = " lines below come from."
	}
	a.showAccountNote("Kept", "Its "+strings.Join(parts, " and ")+
		" still applied - that is where the "+strings.Join(lines, " and ")+tail)
}

// showAccountUnapplied covers an account that didn't authenticate this run, with what
// happened, why and the fix, and reports whether it printed.
func (a *app) showAccountUnapplied() bool {
	switch {
	case a.acct.bypassed:
		a.out.clean(acctLabel + "nothing applied - " + meName + " was run with --any-identity")
		a.showAccountNote("Why", "--any-identity leaves the token, the SSH key and the commit author exactly as they already were.")
	case a.acct.otherHost:
		a.out.clean(acctLabel + a.accountSubject() + a.noTokenText())
		a.showAccountFrom()
		a.showAccountOtherHost()
	case a.acct.noToken:
		a.out.clean(acctLabel + a.accountSubject() + a.noTokenText())
		a.showAccountFrom()
		a.showAccountNoToken()
	default:
		return false
	}
	return true
}

// blockHost is the host the identity block is about: the one a clone's URL names, or origin's. Nothing where neither names one.
func (a *app) blockHost() string {
	if a.cmd.name == "repo-clone" {
		return parseRemote(a.authURL(), a.sshArgv).host
	}
	return a.originHost()
}

// noTokenText says what did not happen, in terms that answer WHICH token and applied to WHAT. Naming the host is most of that answer - but a remote whose host cannot be named still reaches here, and hostName() stands in "origin" for it, which reads as a host called origin. Say less rather than something untrue.
func (a *app) noTokenText() string {
	if host := a.blockHost(); host != "" {
		return " - no access token used for " + host
	}
	return " - no access token used"
}

// rawUnappliedText is raw's one-line form of an account that didn't authenticate: noTokenText, and what of the account applied anyway, as showAccountKept says it.
func (a *app) rawUnappliedText() string {
	text := strings.TrimPrefix(a.noTokenText(), " - ")
	var kept []string
	if a.acct.usedSSHKey != "" {
		kept = append(kept, "SSH key")
	}
	if a.acct.usedIdentity {
		kept = append(kept, "commit identity")
	}
	if len(kept) > 0 {
		text += ", though its " + strings.Join(kept, " and ") + " still applied"
	}
	return text
}

// showAccountOtherHost explains an account whose credentials bank somewhere other than where this remote lives. Three different mistakes end up here and they have three different fixes, so they get three different notes - said in one wording, they sent people hunting through the config for a line that was never there.
func (a *app) showAccountOtherHost() {
	host := a.blockHost()
	this, isAt, whose := "This", " repo's origin is at ", "this repo's"
	if a.cmd.name == "repo-clone" {
		this, isAt, whose = "The", " repo to clone is at ", "the clone's"
	}
	switch {
	case a.acct.name == "":
		a.showAccountNote("Why", "Nothing says which git host the login '"+a.acct.ghWho+
			"' belongs to, and a login with no host named is taken to be a github.com one. "+this+isAt+
			host+", and a token issued by one host is no use at another.")
		a.showAccountKept()
		a.showAccountFix("Declare an account for "+host+" in "+a.accountFileRef()+
			", then name that one here. To start one:",
			"  "+pasteLine(runtime.GOOS, meName+" account set <name> host", host))
	case a.cfg.hostIgnored(a.acct.name):
		a.showAccountNote("Why", "That block's host isn't a plain host name, so it was ignored. A block with no host gets no token anywhere.")
		a.showAccountKept()
		a.showAccountFix("Set its host to a plain host name, such as "+whose+":",
			"  "+pasteLine(runtime.GOOS, meName+" account set", a.acct.name, "host", host))
	case a.cfg.value(a.acct.name, "host") == "":
		// An account that never named a host is TAKEN to be a github.com one, for the
		// configs written before the key existed. Said in the same words as a host
		// somebody actually typed, it sends them looking for a line that isn't there.
		a.showAccountNote("Why", "That block doesn't say which git host it is for, and a block that doesn't say is taken to be a github.com one. "+this+isAt+
			host+", and a token issued by one host is no use at another.")
		a.showAccountKept()
		a.showAccountFix("Run this:",
			"  "+pasteLine(runtime.GOOS, meName+" account set", a.acct.name, "host", host))
	default:
		a.showAccountNote("Why", "That block is declared for "+a.accountHost()+
			", and "+strings.ToLower(this)+isAt+host+". A token issued by one host is no use at another.")
		a.showAccountKept()
		a.showAccountFix("Name an account declared for "+host+" here, or move this one to that host:",
			"  "+pasteLine(runtime.GOOS, meName+" account set", a.acct.name, "host", host))
	}
}

// showAccountNoToken explains the account gitsby resolved but has no credential
// for. gh is what goes on acting as itself where gh is the tool; anywhere else there
// is no second identity to fall back to, and git pushes with whatever it already had.
func (a *app) showAccountNoToken() {
	who := a.accountSubject()
	if isGitHubHost(a.accountHost()) {
		a.showAccountNote("Why", "An account is applied by handing git and gh its access token, and "+meName+
			" holds none here for "+who+". gh goes on acting as whichever account it is logged in as.")
		a.showAccountKept()
		if a.acct.name == "" {
			a.showAccountNote("Fix", "Run 'gh auth login' as "+who+".")
			return
		}
		a.showAccountFix("Run 'gh auth login' as "+who+", or point this block at a file holding its token:",
			"  "+pasteLine(runtime.GOOS, meName+" account set", a.acct.name)+" tokenfile <file>")
		return
	}
	a.showAccountNote("Why", "An account is applied by handing git its access token, and "+meName+
		" holds none here for "+who+". Git authenticates however it already would, usually with an SSH key.")
	a.showAccountKept()
	if a.acct.name == "" {
		return
	}
	a.showAccountFix("Point this block at a file holding a "+a.accountHost()+" token for it:",
		"  "+pasteLine(runtime.GOOS, meName+" account set", a.acct.name)+" tokenfile <file>")
}

// showAccountLine leads the block, because it explains the lines under it: the key
// on the SSH line and the name on the Author line can both be its doing.
func (a *app) showAccountLine() {
	if !a.accountDecidedSomething() {
		return
	}
	if !a.showAccountUnapplied() {
		a.showAccountApplied()
	}
	if a.acct.looseTokenFile != "" {
		a.out.clean(acctCont + "WARNING: The token file is readable by other users on this machine.")
		a.showAccountNote("File", nativePath(a.acct.looseTokenFile))
		a.showAccountFix("Keep it to yourself:", "  chmod 600 "+shellQuote(a.acct.looseTokenFile))
	}
	// This repo could authenticate with the account's token instead of a key, and
	// doesn't. Worth one line, because it is the whole point of configuring accounts
	// this way - and setting 'protocol = ssh' answers the question, so nobody hears
	// it twice.
	if a.convertibleToHTTPS() {
		a.out.clean(acctCont + "origin still uses ssh; '" + meName + " repo url https' switches it to this account's token.")
	}
}

// accountFallbackNote says what happens instead when an account names no login:
// whichever git host CLI serves the account's own host goes on using its own. Named
// only where there is one to name - asserting gh on a Gitea host is the same
// mistake as assuming every account is a GitHub one.
func (a *app) accountFallbackNote() string {
	if _, tool := a.hostToolFor(a.accountHost()); tool != "" {
		return ", so " + tool + " keeps its own account"
	}
	return ""
}

// showAccountApplied names who this run acts as, for the ordinary case where the account did take effect.
func (a *app) showAccountApplied() {
	// The login the account claims on its OWN host, not 'ghAccount' alone. Reading only the GitHub field reported every Gitea account as "(no GitHub account named)" - true, and no answer at all to the question this line asks.
	line := a.accountSubject()
	if a.accountWho(a.accountHost()) == "" {
		// It applied its key and its commit identity and simply names no login of its own - which is a whole way of holding a second account, not a broken one.
		line += " - it names no login" + a.accountFallbackNote()
	}
	// The one thing the lines below can't show: an https push authenticating with the token rather than with a key, which is what makes a second account work with no ssh setup. Unless origin is one git asks the helper nothing about, which the note says.
	gap := ""
	if a.acct.usedHTTPSAuth {
		gap = gitTokenGap(a.authURL())
	}
	if a.acct.usedHTTPSAuth && gap == "" {
		line += ", git over https"
	}
	a.out.clean(acctLabel + line)
	a.showAccountFrom()
	if gap != "" {
		a.showAccountNote("Note", "Git gets no token from it here. "+gap)
	}
	switch tokenWho := a.tokenFileWho(); {
	case tokenWho == "?":
		a.showAccountNote("Note", "gh is unreachable or not installed here, so the token could not be checked against the account it claims.")
	case tokenWho != "" && !sameLogin(tokenWho, a.acct.ghWho):
		a.showAccountNote("Warn", "its token file authenticates as '"+tokenWho+"', so that is who anything pushed from here goes out as.")
	}
}

// gitTokenGap is why git gets none of the run's token on url, as a sentence, or "" when it may. The helpers' keys name https and no port, so git asks them nothing for plain http, or for a port other than https's own, which can be another server on that host (2026111910223247, 2026120721522000). A ':0443' gets nothing too, since the helpers fold only ':443' and a bare ':'.
func gitTokenGap(url string) string {
	rest, ok := strings.CutPrefix(url, "https://")
	switch {
	case strings.HasPrefix(url, "http://"):
		return "origin is plain http, and the token goes only over https."
	case !ok:
		return ""
	}
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		rest = rest[:end]
	}
	rest = rest[strings.LastIndex(rest, "@")+1:]
	if end := strings.LastIndex(rest, "]"); end >= 0 {
		rest = rest[end+1:]
	}
	_, port, _ := strings.Cut(rest, ":")
	if port == "" || port == "443" {
		return ""
	}
	return "origin names port " + port + ", and the token goes only to https on the host's own port, since another port can be another server."
}

// sshConfig is what 'ssh -G' says about a target: who it would connect as, where,
// and with which key.
type sshConfig struct {
	user, host, keyFile string
}

// readSSHConfig probes the connect target, not the bare host. Without a user,
// 'ssh -G' answers with the local login name - neither who we connect as nor the
// account we act as, and on a personal box it looks plausible enough to be
// believed. '--': an option-shaped host must not parse as an option.
func readSSHConfig(args []string) sshConfig {
	var cfg sshConfig
	for _, line := range splitLines(sshConfigText(args)) {
		key, value, found := strings.Cut(line, " ")
		if !found || value == "" {
			continue
		}
		switch key {
		case "user":
			if cfg.user == "" {
				cfg.user = value
			}
		case "hostname":
			if cfg.host == "" {
				cfg.host = value
			}
		case "identityfile":
			if cfg.keyFile == "" {
				if isReadableFile(expandHome(value)) {
					cfg.keyFile = value
				}
			}
		}
	}
	return cfg
}

// sshConfigCache keeps 'ssh -G' answers by the whole command line. PATH is in the key, since a test may change it in one process. Locked, since look-ahead goroutines read remotes too.
var sshConfigCache = struct {
	sync.Mutex
	text map[[2]string]string
}{text: map[[2]string]string{}}

// sshConfigText is what an 'ssh -G' command line from sshConfigArgs says, asked once per run. No ssh, or a target it refuses, reads as no config, so every field stays unknown. '--': an option-shaped host must not parse as an option.
func sshConfigText(args []string) string {
	if len(args) == 0 {
		return ""
	}
	key := [2]string{strings.Join(args, "\x00"), os.Getenv("PATH")}
	sshConfigCache.Lock()
	defer sshConfigCache.Unlock()
	text, asked := sshConfigCache.text[key]
	if !asked {
		out, _ := toolCmd(args[0], args[1:]...).Output()
		text = string(out)
		sshConfigCache.text[key] = text
	}
	return text
}

// sshLineAsks: whether the SSH line will ask the host who the key is, so the
// probe can start before the lines ahead of it print. The same tests showSSHLine
// makes, less the 'ssh -G' read, which names a host for any target it can parse.
func (a *app) sshLineAsks(remoteURL string) bool {
	return sshTarget(remoteURL) != "" && inPath("ssh") && !a.isOffline()
}

// identityURL is the remote showIdentity is handed, worked out before
// showBeforeState gets there: a clone shows the url it clones, a create or connect
// outside a repo the one it is about to set, and everything else origin.
func (a *app) identityURL() string {
	switch {
	case a.cmd.name == "repo-clone":
		return a.tgt.cloneURL
	case a.cmd.mutating && !a.inRepo:
		return a.tgt.connectURL
	}
	return a.originURL()
}

func (a *app) showSSHLine(remoteURL string) {
	hostAlias := sshTarget(remoteURL)
	if hostAlias == "" || !inPath("ssh") {
		return
	}
	ssh := readSSHConfig(sshConfigArgs(a.sshArgv(), sshDest(remoteURL)))
	// An '-i' in git's own ssh command outranks ssh -G's pick, since with IdentitiesOnly ssh_config's candidates never get a look in. Shown as typed, '~/' and all, as ssh -G shows its own.
	fields, _ := sshWords(a.gitSSHCommand())
	for i, arg := range fields {
		if arg == "-i" && i+1 < len(fields) {
			ssh.keyFile = fields[i+1]
		}
	}
	if ssh.host == "" {
		return
	}
	if ssh.user == "" {
		ssh.user = "?"
	}
	line := ssh.user + "@" + ssh.host
	if hostAlias != ssh.host {
		line += " via alias '" + hostAlias + "'"
	}
	// Neither the connect user nor the key answers the question this line exists
	// for: the user is 'git' for every GitHub account, and the key is only ssh's
	// first readable candidate, not necessarily the one that authenticates. So ask
	// the host who we actually are. Offline it stays unknown - the fetch already said why.
	account := "(unknown - offline, so " + ssh.host + " wasn't asked)"
	if !a.isOffline() {
		account = "(unknown - " + ssh.host + " didn't answer with a login)"
		if resolved := a.sshLogin(remoteURL); resolved != "?" {
			account = resolved
		}
	}
	a.out.clean("SSH ..........: " + account + " (" + line + ")")
	// The key's path goes under the line rather than in the parentheses, where a
	// long one wrapped it.
	if ssh.keyFile != "" {
		a.showAccountNote("File", nativePath(ssh.keyFile))
	}
}

// showGhLine: gh-backed commands act as gh's account, not the ssh key's - so name
// it where it applies.
func (a *app) showGhLine() {
	if !a.remote.isCommand || a.remote.tool != toolGh {
		return
	}
	ghWho := a.ghLogin()
	line := ghWho
	if ghWho == "?" {
		line = "(unknown - gh not logged in, or offline)"
	}
	// An account we picked for this remote is still a change of who you act as.
	// Say it here, in the block you read before confirming, rather than let it look
	// like it was already active.
	if a.acct.switchedFrom != "" {
		line += " (selected here; gh's active account is '" + a.acct.switchedFrom + "')"
	}
	// Only a write can act as the wrong account, so only a write gets the
	// comparison. The round trip behind it is the one the SSH line above already
	// made.
	if a.remote.isWrite {
		keyWho := a.sshLogin(a.remote.probeURL)
		if identityMismatchText("gh", ghWho, keyWho) != "" {
			line += "  <-- NOT the ssh key's account ('" + keyWho + "')"
		} else if keyWho == "?" {
			line += " (no ssh identity to compare)"
		}
	}
	a.out.clean("GitHub (gh) ..: " + line)
}

// cmdWhoami is the identity block on its own - the same lines 'status' prints,
// without the branch and working-tree state, for when the only question is who
// the next command acts as. Directory and remote lead it because they are what
// decides the answer.
func (a *app) cmdWhoami() {
	remoteURL := a.originURL()
	remoteDisp := maskURL(remoteURL)
	if remoteDisp == "" {
		remoteDisp = "(none)"
	}
	a.showDirRemote(remoteDisp)
	a.showIdentity(remoteURL)
	a.out.resetBlank()
}

// showStatus prints the state block. withIdentity: also show who we'll be on the
// remote - pre-flight and 'status', but not the after-shot.
func (a *app) showStatus(withIdentity bool) {
	remoteURL := a.originURL()
	remoteDisp := maskURL(remoteURL)
	if remoteDisp == "" {
		remoteDisp = "(none)"
	}
	a.showDirRemote(remoteDisp)
	if withIdentity {
		a.showIdentity(remoteURL)
	}
	// Say "unknown" rather than assert a name we couldn't resolve - this is the one
	// command that still runs when the default branch can't be told, so it must not
	// fabricate one.
	a.out.clean("Default branch: " + a.defaultBranchDisp())
	a.out.clean("Current branch: " + strings.TrimRight(a.branchDisp("")+" "+a.branchSync(), " "))
	// Pre-flight only, and only for the commands that make or merge a branch: the
	// line above is where you ARE, which is exactly what misled here - it says 'dev'
	// while the plan checks out main. pr ok's merge goes wherever the git host's
	// base says, which its plan line doesn't name.
	if withIdentity {
		switch a.cmd.name {
		case "br-create":
			a.out.clean("New branch ...: " + a.mergeTarget() + " :: " + a.cmd.arg)
		case "br-hotfix":
			a.out.clean("New branch ...: " + a.defaultBranch() + " :: " + a.cmd.arg)
		case "pr":
			if line := a.prOkLine(); line != "" {
				a.out.clean("Pull request .: " + line)
			}
		}
	}
	a.out.clean("")
	a.showChanges()
	if withIdentity {
		a.showIncoming()
	}
	a.out.resetBlank()
}
