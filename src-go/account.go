// Account resolution and selection. Resolved once per run, applied through the
// environment only (GIT_CONFIG_COUNT and friends) - nothing is written to a file,
// so a killed run leaves no trace.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// resolveAccount works out who 'dir' says to act as: GITSBY_ACCOUNT, then
// 'gitsby.ghAccount' in git config, the folder rules, then the owner of 'url'. None
// leaves gh's own account. An empty 'url' skips the last.
func (a *app) resolveAccount(dir, url string) error {
	if err := a.cfg.load(a.opt); err != nil {
		return err
	}
	a.reportMigration()
	a.acct.name, a.acct.ghWho, a.acct.source, a.acct.explicit, a.acct.fromFile = "", "", "", false, false
	a.acct.pickedBy = ""
	if who := os.Getenv("GITSBY_ACCOUNT"); who != "" {
		// A configured account's name or a bare login. Which one turns on whether the
		// file defines the name, not whether it names a GitHub login, or an ssh-only
		// account reads as a login.
		if a.cfg.knowsAccount(who) {
			a.acct.name, a.acct.ghWho = strings.ToLower(who), a.cfg.value(who, "ghAccount")
			a.acct.pickedBy = "it names an account block called '" + a.acct.name + "'"
		} else {
			a.acct.ghWho = who
			a.acct.pickedBy = "it names the login directly - no account block matched it"
		}
		a.acct.source, a.acct.explicit = "the GITSBY_ACCOUNT environment variable", true
		return nil
	}
	// git config answers for the repo we stand in, so not for a clone's destination, which has no config yet. The folder rules below are matched against any path.
	if dir == a.contextDir() {
		// core.sshCommand comes on the same read, since the ssh -G read of an ssh remote's host needs it next, and a call of its own cost every such run a spawn (2026120718074598). The identity keys too, for selectAccount.
		entries := gitConfigEntries("gitsby.ghAccount", "core.sshCommand", "user.name", "user.email")
		a.git.coreSSHCommand.set(lastConfigValue(entries, "core.sshCommand"))
		a.git.ownIdentity.set(repoIdentityKeys(entries))
		scope, fromGit := entriesOutsideFragments(entries, a.cfg.includeDir(), "gitsby.ghAccount")
		if fromGit != "" {
			// Led by "the" so the sentence form doesn't capitalize the key.
			a.acct.ghWho, a.acct.source, a.acct.explicit = fromGit, "the gitsby.ghAccount key in "+gitScopeText(scope), true
			// Keep the config account when one claims this folder, so its key and
			// identity still apply. Dropped only when it names a different login.
			a.acct.name = a.cfg.accountForDir(dir)
			if acctWho := a.cfg.value(a.acct.name, "ghAccount"); acctWho != "" && !sameLogin(acctWho, a.acct.ghWho) {
				a.acct.name = ""
			}
			return nil
		}
	}
	a.acct.name = a.cfg.accountForDir(dir)
	if a.acct.name != "" {
		// A folder rule with no account named still has a key and a commit
		// identity, worth applying on their own - it says nothing about gh.
		a.acct.ghWho = a.cfg.value(a.acct.name, "ghAccount")
		// Named as what it IS, not just what it is called: "account 'work'" read
		// back as a bare repeat of the name already on the line above, so the one
		// question a first-time reader asks - what is that string, and where did
		// gitsby get it - had no answer anywhere on screen.
		a.acct.source, a.acct.fromFile = "an account block named '"+a.acct.name+"'", true
		a.acct.pickedBy = "its folder rule covers this directory"
		return nil
	}
	if fromRemote := remoteOwner(url, a.sshArgv); fromRemote != "" {
		a.acct.ghWho, a.acct.source = fromRemote, "the owner of this repo's remote"
	}
	return nil
}

// gitScopeText names the config a 'git config --show-scope' scope stands for. An
// includeIf fragment reports the scope of the file that included it, which is where
// somebody would go looking for the rule that pulled it in.
func gitScopeText(scope string) string {
	switch scope {
	case "local":
		return "this repo's git config"
	case "worktree":
		return "this worktree's git config"
	case "global":
		return "your global git config"
	case "system":
		return "the system git config"
	case "command":
		return "git config set on the command line or in the environment"
	}
	return "git config"
}

// remoteOwner names the GitHub account a remote belongs to, or nothing. Only on a host
// gh serves. Empty is "no opinion", so a remote we can't parse never refuses a run.
func remoteOwner(url string, sshCmd func() []string) string {
	ref := parseRemote(url, sshCmd)
	if !isGitHubHost(ref.host) || ref.name == "" {
		return ""
	}
	return ref.owner
}

func isLetter(b byte) bool { return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') }

func isDrivePath(p string) bool {
	return len(p) >= 3 && isLetter(p[0]) && p[1] == ':' && (p[2] == '/' || p[2] == '\\')
}

// resolveSSHHost finds the real hostname behind an ssh_config alias ('github_work' -> 'github.com'), so an aliased remote can still be recognized as GitHub. The alias itself when ssh can't say. It asks about the connect target and port through git's ssh command, as the SSH line does, so both take the one 'ssh -G' read.
func resolveSSHHost(alias string, sshCmd, dest []string) string {
	if alias == "" || !inPath("ssh") {
		return alias
	}
	if len(dest) == 0 {
		dest = []string{"--", alias}
	}
	for _, line := range splitLines(sshConfigText(sshConfigArgs(sshCmd, dest))) {
		key, value, found := strings.Cut(line, " ")
		if found && key == "hostname" && value != "" {
			return value
		}
	}
	return alias
}

// ghUser is a login gh may hold, on the host it's for.
type ghUser struct{ host, who string }

// ghTokenFor reads the stored token for an account gh already has on host, or nothing.
// Asked once per login: gh answers about one account at a time, so the listing
// spent a process on every account it printed, twice over for 'account set'.
func (a *app) ghTokenFor(host, who string) string {
	key := ghUser{host, who}
	if token, asked := a.remote.tokens[key]; asked {
		return token
	}
	token := probeGhToken(host, who)
	if a.remote.tokens == nil {
		a.remote.tokens = map[ghUser]string{}
	}
	a.remote.tokens[key] = token
	return token
}

// askGhTokens asks gh for every login at once, ahead of a listing that prints
// them in turn. A handful at a time: one gh each, and a long accounts file should
// not start them all together. One login is left to ghTokenFor - nothing to
// overlap it with.
func (a *app) askGhTokens(logins []ghUser) {
	var asking []ghUser
	for _, l := range logins {
		if _, asked := a.remote.tokens[l]; !asked && l.who != "" && l.host != "" && !slices.Contains(asking, l) {
			asking = append(asking, l)
		}
	}
	if len(asking) < 2 {
		return
	}
	answers := make([]string, len(asking))
	slots := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, l := range asking {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			answers[i] = probeGhToken(l.host, l.who)
		})
	}
	wg.Wait()
	if a.remote.tokens == nil {
		a.remote.tokens = map[ghUser]string{}
	}
	for i, l := range asking {
		a.remote.tokens[l] = answers[i]
	}
}

// probeGhToken asks gh's own credential store - no network, no prompt - so it doubles as the "does gh have this account" test. Always for a host: with none, gh answers for GH_HOST's, so a github.com account got the token gh holds for the same login on an Enterprise host (2026112017135855).
func probeGhToken(host, who string) string {
	if who == "" || host == "" || !inPath("gh") {
		return ""
	}
	return runOut("gh", "auth", "token", "--user", who, "--hostname", host)
}

// accountHost is the git host the resolved account belongs to. Unstated means github.com: every account that existed before this key did was a GitHub one, and a config that never mentions a host has to keep behaving exactly as it always did.
func (a *app) accountHost() string {
	return a.cfg.hostOf(a.acct.name)
}

// accountServesHost: whether the account we resolved has credentials for this host. A token is a credential for the git host that ISSUED it and for nowhere else, so handing a GitHub token to a Gitea push authenticates nothing - and does it while looking thoroughly configured, which is the part that costs an afternoon.
func (a *app) accountServesHost(host string) bool {
	return sameService(host, a.accountHost())
}

// accountWho is the login this run's account has on a host, or nothing. 'user' wins
// where given; 'ghAccount' answers for GitHub alone. Nothing is "no claim", never a
// match.
func (a *app) accountWho(host string) string {
	if user := a.cfg.value(a.acct.name, "user"); user != "" {
		return user
	}
	if isGitHubHost(host) {
		return a.acct.ghWho
	}
	return ""
}

// accountLogin is the username the credential helper offers. GitHub ignores it
// entirely when the password is a token, which is why a literal 'x' served here for
// as long as this was a GitHub-only program; Gitea checks it, so an account on one
// has to be able to say who it is.
func (a *app) accountLogin() string {
	if who := a.accountWho(a.acct.credHost); who != "" {
		return who
	}
	return "x"
}

// serviceHost drops a leading 'ssh.', the name some hosts give their ssh
// endpoint (ssh.gitlab.gnome.org, ssh.github.com). Tokens and the credential
// helper belong to the web host.
func serviceHost(host string) string {
	if rest, ok := strings.CutPrefix(host, "ssh."); ok && strings.Contains(rest, ".") {
		return rest
	}
	return host
}

// authHost is the git host this run authenticates to. A clone takes it from its URL,
// since the folder we stand in isn't what the command is about.
func (a *app) authHost() string {
	if a.cmd.name == "repo-clone" {
		if host := parseRemote(a.cmd.arg, a.sshArgv).host; host != "" {
			return serviceHost(host)
		}
		// 'owner/name' shorthand has no host in it, and only ever meant github.com.
		if ownerNameRE.MatchString(a.cmd.arg) && !pathExists(a.cmd.arg) {
			return "github.com"
		}
		return a.accountHost()
	}
	if host := a.originHost(); host != "" {
		return serviceHost(host)
	}
	// No remote yet - 'repo create' and 'repo connect' are about to make one, and
	// the account's own host is the only evidence available about where.
	return a.accountHost()
}

// authURL is the URL authHost reads its host from: a clone's own argument, or origin. "" when that has no host, such as 'owner/name' or no remote.
func (a *app) authURL() string {
	if a.cmd.name == "repo-clone" {
		if parseRemote(a.cmd.arg, a.sshArgv).host != "" {
			return a.cmd.arg
		}
		return ""
	}
	return a.originURL()
}

// hostTokenVar is where the credential helper reads the token, on every host. Ours,
// so git gets the token whether or not gh may have it.
// Never GITSBY_HOST_TOKEN again: builds before 2026120313535864 set that one without grantHostVar, so nested under this run they swapped the token but not the host. A helper line from another build reads its own names, so a change to what the helper checks takes a new name here. Backlog 2026120317325610.
const hostTokenVar = "GITSBY_GRANT_TOKEN"

// grantHostVar is the host the token in hostTokenVar is for, the grant's. The helper checks it.
const grantHostVar = "GITSBY_TOKEN_HOST"

// tokenGrant is this run's one token hand-over: the host it's for, the token, and the variables each host CLI gets on top. None of it goes into this process's own environment, which every child inherits: gh's variable there reached git, and the helper 'gh auth setup-git' writes sent it on to any other Enterprise host. Package state, since every spawn goes through toolCmd. Backlog 2026112017135196.
type tokenGrant struct {
	host, token string
	tools       map[string][]string
	ghAliases   map[string]string
}

var runGrant struct {
	sync.Mutex
	g tokenGrant
}

// setGrant starts this run's grant over, for one host.
func setGrant(host, token string) {
	runGrant.Lock()
	defer runGrant.Unlock()
	runGrant.g = tokenGrant{host: host, token: token}
}

// grantFor gives tool these KEY=VALUE pairs on top of the helper's variables. A later pair for the same key wins, as exec does with a repeated one.
func grantFor(tool string, kv ...string) {
	runGrant.Lock()
	defer runGrant.Unlock()
	if runGrant.g.tools == nil {
		runGrant.g.tools = map[string][]string{}
	}
	tool = toolKey(tool)
	runGrant.g.tools[tool] = append(runGrant.g.tools[tool], kv...)
}

// ghHolds is whether gh got the grant's token, which is when gh gets GH_PATH. Without it gh acts as its own login, as when it's pointed at another host, and its own helper answers as under plain gh (2026120718074366).
func (g tokenGrant) ghHolds() bool {
	return g.token != "" && slices.ContainsFunc(g.tools["gh"], func(kv string) bool { _, v, _ := strings.Cut(kv, "="); return v == g.token })
}

// granted is the grant's host and token, both empty when this run holds none.
func granted() (host, token string) {
	runGrant.Lock()
	defer runGrant.Unlock()
	return runGrant.g.host, runGrant.g.token
}

// gitRunners are the tools that run git underneath, so they get the variables the helper gitsby sets reads. Nothing else reads them, and the helper answers only for the grant's host. gh, glab and tea clone with git too.
var gitRunners = map[string]bool{"git": true, "tig": true, "lazygit": true, "gh": true, "glab": true, "tea": true}

// hostCLIs get their own token variable, and a git they start keeps it. gh's and glab's helpers answer any host with it, so that git gets no helper but gitsby's.
var hostCLIs = map[string]bool{"gh": true, "glab": true, "tea": true}

// grantEnv is what tool gets of this run's grant, as KEY=VALUE pairs. args are the tool's own, which say whether gh gets GH_PATH.
func grantEnv(tool string, args ...string) []string {
	runGrant.Lock()
	defer runGrant.Unlock()
	if runGrant.g.token == "" {
		return nil
	}
	tool = toolKey(tool)
	var env []string
	if gitRunners[tool] {
		env = append(env, hostTokenVar+"="+runGrant.g.token, grantHostVar+"="+strings.ToLower(runGrant.g.host))
	}
	if hostCLIs[tool] {
		env = append(env, helperOnlyOurs(runGrant.g.host)...)
	}
	if tool == "gh" && runGrant.g.ghHolds() && ghStartsGit(ghExpandAliases(args, runGrant.g.ghAliases)) {
		if self, err := os.Executable(); err == nil {
			env = append(env, "GH_PATH="+self)
		}
	}
	return append(env, runGrant.g.tools[tool]...)
}

// ghGitCommands are gh's commands that start a git clone, fetch, pull or push with gh's own helper, from the callers of Clone, Fetch, Pull, Push and AuthenticatedCommand in gh 2.96's source, with cobra's aliases for them.
// Why: gh passes '-c credential.helper= -c credential.helper=!"<GH_PATH>" auth git-credential' on a fetch, pull or push, with no host, after every clear gitsby can give, and that helper answers any host but github.com with GH_ENTERPRISE_TOKEN. With GH_PATH naming gitsby, ghCredential answers instead, for the grant's host only. Not 'auth', whose setup-git writes GH_PATH into the git config, nor an extension, codespace or alias, which run GH_PATH as gh. Backlog 2026120317325583.
var ghGitCommands = map[string][]string{
	"repo":      {"sync", "clone", "fork", "create", "new"},
	"pr":        {"checkout", "co", "create", "new", "merge"},
	"issue":     {"develop"},
	"gist":      {"clone"},
	"extension": {"install", "upgrade"},
	"skill":     {"publish"},
}

// ghStartsGit is whether gh args name one of ghGitCommands.
func ghStartsGit(args []string) bool {
	at := ghCommandWords(args)
	return len(at) == 2 && slices.Contains(ghGitCommands[ghGroup(args[at[0]])], args[at[1]])
}

// ghGroupNames are cobra's other names for a group in ghGitCommands or ghBuiltins, which list each group under the name gh 2.96 gives it. gh files a nested alias under the group itself, so 'ext zz' runs for 'gh ext zz', 'gh extension zz' and 'gh extensions zz' alike.
var ghGroupNames = map[string]string{"ext": "extension", "extensions": "extension", "skills": "skill", "cs": "codespace", "rs": "ruleset", "at": "attestation"}

// ghGroup is the name gh gives the group a command word names, or the word itself.
func ghGroup(word string) string {
	if group, ok := ghGroupNames[word]; ok {
		return group
	}
	return word
}

// ghCommandWords is where the first 2 command words sit in gh args, as cobra 1.10's Find reads them for gh 2.96, whose top level's bools are --help and --version.
func ghCommandWords(args []string) []int { return cobraCommandWords(args, "--help", "--version") }

// cobraCommandWords is where the first 2 command words sit in args, as cobra 1.10's Find reads them, with topBools the top level's bools. The second is looked for in args without the first, from the start again, as Find does one level down, where gh's and glab's groups have only --help.
func cobraCommandWords(args []string, topBools ...string) []int {
	first := cobraNextWord(args, nil, topBools...)
	if first < 0 {
		return nil
	}
	if second := cobraNextWord(args, []int{first}, "--help"); second >= 0 {
		return []int{first, second}
	}
	return []int{first}
}

// cobraNextWord is the index of the first command word in args, leaving out the indexes in gone, as cobra's stripFlags finds it for gh and glab: a '--name' or '-x' with no '=' takes the next word as its value, unless it's one of bools, spelled as typed, so a flag cobra doesn't know takes one too. 'pr -b xx checkout' is checkout with -b xx, and an empty word is none. -1 for none. Backlog 2026120718074386, 2026120720544548.
func cobraNextWord(args []string, gone []int, bools ...string) int {
	for i := 0; i < len(args); i++ {
		if slices.Contains(gone, i) {
			continue
		}
		switch a := args[i]; {
		case a == "--":
			return -1
		case a == "":
		case !strings.HasPrefix(a, "-"):
			return i
		case strings.Contains(a, "="):
		case slices.Contains(bools, a):
		case strings.HasPrefix(a, "--") || len(a) == 2:
			for i++; slices.Contains(gone, i); i++ {
			}
		}
	}
	return -1
}

// ghBuiltins are gh 2.96's own command words with cobra's aliases for them: the top level under "", and the subcommands of every group gh takes a nested alias under, each under the name ghGroup gives it, from 'gh reference', each command's ALIASES, and the hidden ones gh refuses an alias for. 'repo autolink' and the like are groups one level down. agent-task and 'codespace ports' run by themselves, so gh takes no alias under them. gh refuses an alias that a built-in has the name of, so a word here is never one, and raw gh reads gh's aliases only for a word that isn't here. A command gh adds later costs that one read, and runs with no token, as an extension does (2026121009154056). [dgeg4] checks the lists against gh's own.
var ghBuiltins = map[string][]string{
	"":                {"accessibility", "actions", "agent", "agent-task", "agent-tasks", "agents", "alias", "api", "at", "attestation", "auth", "browse", "cache", "codespace", "completion", "config", "copilot", "cs", "discussion", "environment", "exit-codes", "ext", "extension", "extensions", "formatting", "gist", "gpg-key", "help", "issue", "label", "licenses", "mintty", "org", "pr", "preview", "project", "reference", "release", "repo", "rs", "ruleset", "run", "search", "secret", "skill", "skills", "ssh-key", "status", "telemetry", "variable", "version", "workflow"},
	"alias":           {"delete", "import", "list", "ls", "set"},
	"attestation":     {"download", "trusted-root", "verify"},
	"auth":            {"git-credential", "login", "logout", "refresh", "setup-git", "status", "switch", "token"},
	"cache":           {"delete", "list", "ls"},
	"codespace":       {"code", "cp", "create", "delete", "edit", "jupyter", "list", "logs", "ls", "ports", "rebuild", "select", "ssh", "stop", "view"},
	"config":          {"clear-cache", "get", "list", "ls", "set"},
	"discussion":      {"comment", "create", "edit", "list", "ls", "view"},
	"extension":       {"browse", "create", "exec", "install", "list", "ls", "remove", "search", "uninstall", "upgrade"},
	"gist":            {"clone", "create", "delete", "edit", "list", "ls", "new", "rename", "view"},
	"gpg-key":         {"add", "delete", "list", "ls"},
	"issue":           {"close", "comment", "create", "delete", "develop", "edit", "list", "lock", "ls", "new", "pin", "reopen", "status", "transfer", "unlock", "unpin", "view"},
	"label":           {"clone", "create", "delete", "edit", "list", "ls"},
	"org":             {"list", "ls"},
	"pr":              {"checkout", "checks", "close", "co", "comment", "create", "diff", "edit", "list", "lock", "ls", "merge", "new", "ready", "reopen", "revert", "review", "status", "unlock", "update-branch", "view"},
	"preview":         {"prompter"},
	"project":         {"close", "copy", "create", "delete", "edit", "field-create", "field-delete", "field-list", "item-add", "item-archive", "item-create", "item-delete", "item-edit", "item-list", "link", "list", "ls", "mark-template", "unlink", "view"},
	"release":         {"create", "delete", "delete-asset", "download", "edit", "list", "ls", "new", "upload", "verify", "verify-asset", "view"},
	"repo":            {"archive", "autolink", "clone", "create", "credits", "delete", "deploy-key", "edit", "fork", "garden", "gitignore", "license", "list", "ls", "new", "read-dir", "read-file", "rename", "set-default", "sync", "unarchive", "view"},
	"repo autolink":   {"create", "delete", "list", "ls", "new", "view"},
	"repo deploy-key": {"add", "delete", "list", "ls"},
	"repo gitignore":  {"list", "ls", "view"},
	"repo license":    {"list", "ls", "view"},
	"ruleset":         {"check", "list", "ls", "view"},
	"run":             {"cancel", "delete", "download", "list", "ls", "rerun", "view", "watch"},
	"search":          {"code", "commits", "issues", "prs", "repos"},
	"secret":          {"delete", "list", "ls", "remove", "set"},
	"skill":           {"add", "install", "list", "ls", "preview", "publish", "search", "show", "update"},
	"ssh-key":         {"add", "delete", "list", "ls"},
	"variable":        {"delete", "get", "list", "ls", "remove", "set"},
	"workflow":        {"disable", "enable", "list", "ls", "run", "view"},
}

// ghAliasAt is the alias gh args start with, as isAlias names them, adn the args without its words, as gh hands them to it: a top-level one, or one under a group of ghBuiltins, such as 'pr c' or 'repo autolink c'. A nested one is named by the group's own name, as parseGhAliases keys it. A name that a built-in has is no alias, as gh doesn't take it as one.
func ghAliasAt(args []string, isAlias func(name string) bool) (name string, rest []string, ok bool) {
	at := ghCommandWords(args)
	if len(at) == 0 {
		return "", nil, false
	}
	first := args[at[0]]
	if slices.Contains(ghBuiltins[""], first) {
		group := ghGroup(first)
		subs, isGroup := ghBuiltins[group]
		if !isGroup || len(at) < 2 {
			return "", nil, false
		}
		// One level down, as for 'repo autolink': cobra looks for the third word in args without the first 2.
		if inner, nested := ghBuiltins[group+" "+args[at[1]]]; nested {
			third := cobraNextWord(args, at, "--help")
			if third < 0 || slices.Contains(inner, args[third]) {
				return "", nil, false
			}
			group, at = group+" "+args[at[1]], append(at, third)
		} else if slices.Contains(subs, args[at[1]]) {
			return "", nil, false
		}
		name = group + " " + args[at[len(at)-1]]
	} else {
		name, at = first, at[:1]
	}
	if !isAlias(name) {
		return "", nil, false
	}
	for i, a := range args {
		if !slices.Contains(at, i) {
			rest = append(rest, a)
		}
	}
	return name, rest, true
}

// ghMayBeAlias is whether gh args may start with an alias, so raw gh reads gh's aliases for them. Only the groups ghBuiltins lists are looked under, since a word under any other group would cost that read on every run of it.
func ghMayBeAlias(args []string) bool {
	_, _, ok := ghAliasAt(args, func(string) bool { return true })
	return ok
}

// ghExpandAliases is gh args with the aliases they start with expanded as gh 2.96 does, so ghStartsGit reads the command that runs: gh's default 'co' is 'pr checkout'. Nil for a shell alias, one gh would refuse, or a chain past 8, none of which gets GH_PATH, since what a shell alias starts may run GH_PATH as gh.
func ghExpandAliases(args []string, aliases map[string]string) []string {
	isAlias := func(name string) bool { _, ok := aliases[name]; return ok }
	for range 8 {
		name, rest, ok := ghAliasAt(args, isAlias)
		if !ok {
			return args
		}
		expansion := aliases[name]
		if strings.HasPrefix(expansion, "!") {
			return nil
		}
		if args = expandAliasOnce(expansion, rest); args == nil {
			return nil
		}
	}
	return nil
}

// expandAliasOnce expands a plain alias with rest, the words given after it, as gh 2.96's and glab 1.53's expandAlias do. While a $ is left, each word replaces its $N, and the words after those go on the end. Nil where gh and glab refuse it, with a $N left over or words shlex can't split.
func expandAliasOnce(expansion string, rest []string) []string {
	var extra []string
	for i, a := range rest {
		if !strings.Contains(expansion, "$") {
			extra = append(extra, a)
		} else {
			expansion = strings.ReplaceAll(expansion, "$"+strconv.Itoa(i+1), a)
		}
	}
	for i := 0; i+1 < len(expansion); i++ {
		if expansion[i] == '$' && expansion[i+1] >= '0' && expansion[i+1] <= '9' {
			return nil
		}
	}
	words, ok := ghSplitWords(expansion)
	if !ok || len(words) == 0 {
		return nil
	}
	return append(words, extra...)
}

// ghSplitWords splits an alias the way gh's shlex does: blanks part words, single quotes keep anything, double quotes keep anything a backslash doesn't escape, a backslash outside them escapes the next character, and a # that starts a word starts a comment to the end of the line. False on an open quote or a trailing backslash, which gh refuses.
func ghSplitWords(s string) ([]string, bool) {
	var words []string
	var word strings.Builder
	inWord, quote, escaped, comment := false, rune(0), false, false
	for _, r := range s {
		switch {
		case comment:
			comment = r != '\n'
		case escaped:
			word.WriteRune(r)
			escaped = false
		case quote == '\'':
			if r == '\'' {
				quote = 0
			} else {
				word.WriteRune(r)
			}
		case quote == '"':
			switch r {
			case '"':
				quote = 0
			case '\\':
				escaped = true
			default:
				word.WriteRune(r)
			}
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if inWord {
				words = append(words, word.String())
				word.Reset()
				inWord = false
			}
		case r == '#' && !inWord:
			comment = true
		default:
			inWord = true
			switch r {
			case '\'', '"':
				quote = r
			case '\\':
				escaped = true
			default:
				word.WriteRune(r)
			}
		}
	}
	if quote != 0 || escaped {
		return nil, false
	}
	if inWord {
		words = append(words, word.String())
	}
	return words, true
}

// grantGhAliases keeps gh's aliases for this run's grant, which grantEnv expands before it looks for one of ghGitCommands.
func grantGhAliases(aliases map[string]string) {
	runGrant.Lock()
	defer runGrant.Unlock()
	runGrant.g.ghAliases = aliases
}

// ghAliasUnread is what parseGhAliases keeps for an alias whose value it can't read, such as a YAML block, and for 2 names of one alias that differ. It reads as a shell alias, so it gets no GH_PATH, and ghShellStateHost gives it no token (2026120915392201).
const ghAliasUnread = "!"

// parseGhAliases reads what 'gh alias list' prints, one 'name: expansion' line each, as gh 2.96 writes them through yaml.v3. A value in a form it doesn't read, such as a block, is kept as ghAliasUnread.
func parseGhAliases(out string) map[string]string {
	aliases := map[string]string{}
	for line := range strings.Lines(out) {
		line = strings.TrimRight(line, "\r\n")
		if line == "" || strings.ContainsRune(" \t#", rune(line[0])) {
			continue
		}
		key, rest, ok := yamlScalarAt(line, true)
		if !ok {
			continue
		}
		value, after, ok := yamlScalarAt(strings.TrimLeft(rest, " "), false)
		if !ok || after != "" {
			value = ghAliasUnread
		}
		// gh splits a name as it does an alias, so 'pr c' and 'pr  c' are one name, and files a nested one under its group, so 'ext c' and 'extension c' are too. Two such names run either one as gh picks, so they count as a shell alias unless both say the same.
		if words, ok := ghSplitWords(key); ok && len(words) > 0 {
			if len(words) > 1 {
				words[0] = ghGroup(words[0])
			}
			name := strings.Join(words, " ")
			if had, twice := aliases[name]; twice && had != value {
				value = ghAliasUnread
			}
			aliases[name] = value
		}
	}
	return aliases
}

// yamlScalarAt reads the YAML scalar line starts with, plain or quoted, and what follows it. A key ends at ': ' or a ':' that ends the line, and a value at the end of the line.
func yamlScalarAt(line string, key bool) (value, rest string, ok bool) {
	switch {
	case strings.HasPrefix(line, "'"):
		end := 1
		for {
			i := strings.IndexByte(line[end:], '\'')
			if i < 0 {
				return "", "", false
			}
			end += i + 1
			if !strings.HasPrefix(line[end:], "'") {
				break
			}
			end++
		}
		value, rest = strings.ReplaceAll(line[1:end-1], "''", "'"), line[end:]
	case strings.HasPrefix(line, "\""):
		end := 1
		for end < len(line) && line[end] != '"' {
			if line[end] == '\\' {
				end++
			}
			end++
		}
		if end >= len(line) {
			return "", "", false
		}
		if value, ok = yamlUnescape(line[1:end]); !ok {
			return "", "", false
		}
		rest = line[end+1:]
	case !key && (strings.HasPrefix(line, "|") || strings.HasPrefix(line, ">")):
		return "", "", false
	case key:
		i := strings.Index(line, ": ")
		if i < 0 && strings.HasSuffix(line, ":") {
			i = len(line) - 1
		}
		if i <= 0 {
			return "", "", false
		}
		return line[:i], line[i+1:], true
	default:
		return strings.TrimRight(line, " "), "", true
	}
	if !key {
		return value, strings.TrimRight(rest, " "), true
	}
	if rest != ":" && !strings.HasPrefix(rest, ": ") {
		return "", "", false
	}
	return value, rest[1:], true
}

// yamlEscapes are the one-letter escapes of a YAML double-quoted scalar, as yaml.v3 reads them. yaml.v3 writes \e for ESC and \N, \_, \L and \P for U+0085, U+00A0, U+2028 and U+2029, which Go's unquoting refuses.
var yamlEscapes = map[byte]string{'0': "\x00", 'a': "\a", 'b': "\b", 't': "\t", '\t': "\t", 'n': "\n", 'v': "\v", 'f': "\f", 'r': "\r", 'e': "\x1b", ' ': " ", '"': "\"", '/': "/", '\\': "\\", 'N': "\u0085", '_': "\u00a0", 'L': "\u2028", 'P': "\u2029"}

// yamlUnescape reads the inside of a one-line YAML double-quoted scalar as yaml.v3 does. \x, \u and \U give a code point, so \x80 is U+0080 rather than a byte. False on an escape YAML doesn't have.
func yamlUnescape(s string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		if i++; i == len(s) {
			return "", false
		}
		if out, ok := yamlEscapes[s[i]]; ok {
			b.WriteString(out)
			continue
		}
		digits := map[byte]int{'x': 2, 'u': 4, 'U': 8}[s[i]]
		if digits == 0 || i+digits >= len(s) {
			return "", false
		}
		code, err := strconv.ParseUint(s[i+1:i+1+digits], 16, 32)
		if err != nil || code > unicode.MaxRune || !utf8.ValidRune(rune(code)) {
			return "", false
		}
		b.WriteRune(rune(code))
		i += digits
	}
	return b.String(), true
}

// ghCredential answers gh's 'auth git-credential <op>' when GH_PATH names this binary, which only grantEnv sets, so a git that gh started on a fetch, pull or push asks gitsby rather than gh. It answers get as grantHelper does: only for https and the host in grantHostVar. Anything else gets nothing. False when argv isn't that call.
// Why https: gh's helper has no scheme in its key, so git asks it for an http:// remote too, and the token would go out in cleartext. gh's own helper refuses all but https, and grantHelper's key names it (2026120419500452).
func ghCredential(argv []string, stdin io.Reader, stdout io.Writer) bool {
	if len(argv) != 3 || argv[0] != "auth" || argv[1] != "git-credential" || !ghPathIsUs() {
		return false
	}
	host, protocol := "", ""
	sc := bufio.NewScanner(stdin)
	// A key sent twice takes its last value, as git and gh read it.
	for sc.Scan() && sc.Text() != "" {
		if h, ok := strings.CutPrefix(sc.Text(), "host="); ok {
			host = noHTTPSPort(strings.ToLower(h))
		} else if p, ok := strings.CutPrefix(sc.Text(), "protocol="); ok {
			protocol = p
		}
	}
	// git writes the whole request to a store or erase too, and a helper gone before it's read can fail the write.
	_, _ = io.Copy(io.Discard, stdin)
	if argv[2] != "get" || protocol != "https" || host == "" || host != os.Getenv(grantHostVar) {
		return true
	}
	// A write that fails leaves git with no answer, which it reads as none.
	_, _ = fmt.Fprintf(stdout, "username=%s\npassword=%s\n", os.Getenv(userEnvVar), os.Getenv(hostTokenVar))
	return true
}

// ghTelemetry hands gh's 'send-telemetry' on to the real gh, with its stdin, when GH_PATH names this binary. gh 2.96 starts GH_PATH for it at exit while telemetry is on, its default for github.com, so without this a gh command that ghGitCommands lists would drop what plain gh sends. False when argv isn't that call.
func ghTelemetry(argv []string, stdin io.Reader) (exitCode int, took bool) {
	if len(argv) != 1 || argv[0] != "send-telemetry" || !ghPathIsUs() {
		return 0, false
	}
	cmd := toolCmd("gh", argv...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode(), true
		}
		return 1, true
	}
	return 0, true
}

// ghPathIsUs is whether GH_PATH is this binary's path. By text, since grantEnv set it from os.Executable and git starts it by that same text.
func ghPathIsUs() bool {
	ghPath := os.Getenv("GH_PATH")
	exe, err := os.Executable()
	return ghPath != "" && err == nil && filepath.Clean(ghPath) == filepath.Clean(exe)
}

// helperOnlyOurs numbers 2 more config keys on from this process's GIT_CONFIG_COUNT: an empty credential.helper, which empties git's list of every helper before it, then gitsby's own again, and the same 2 after the caller's -c pairs (configParamsAfter). A helper the tool passes with -c is read after all of them, and gh's names its host on a clone. Backlog 2026120313540420.
func helperOnlyOurs(host string) []string {
	n, err := strconv.Atoi(os.Getenv("GIT_CONFIG_COUNT"))
	if err != nil || n < 0 {
		// selectAccount refuses the run over it.
		n = 0
	}
	i, j := strconv.Itoa(n), strconv.Itoa(n+1)
	env := []string{
		"GIT_CONFIG_KEY_" + i + "=credential.helper", "GIT_CONFIG_VALUE_" + i + "=",
		"GIT_CONFIG_KEY_" + j + "=" + helperKey(host), "GIT_CONFIG_VALUE_" + j + "=" + grantHelper,
		"GIT_CONFIG_COUNT=" + strconv.Itoa(n+2),
	}
	if p := configParamsAfter("credential.helper", "", helperKey(host), grantHelper); p != "" {
		env = append(env, "GIT_CONFIG_PARAMETERS="+p)
	}
	return env
}

// setGrantHelper puts gitsby's helper for host in this run's environment, after an empty one that clears every helper before it for that host. Again after the caller's -c pairs when it passed any, as selectAccount's twin of helperOnlyOurs.
func setGrantHelper(host string) error {
	if err := gitConfigEnv(helperKey(host), ""); err != nil {
		return err
	}
	if err := gitConfigEnv(helperKey(host), grantHelper); err != nil {
		return err
	}
	if p := configParamsAfter(helperKey(host), "", helperKey(host), grantHelper); p != "" {
		return setEnv("GIT_CONFIG_PARAMETERS", p)
	}
	return nil
}

// configParamsAfter is the caller's GIT_CONFIG_PARAMETERS with these key, value pairs on the end, or "" when it has none. That's where a git above this run, such as one running an alias or a hook, left its -c pairs, and git reads it after every GIT_CONFIG_COUNT key, so a helper in it outlasted the empty one there. Only when it's set, since its format is git's own: each pair in single quotes, a quote or '!' closed out as git's sq_quote_buf does. The 'key=value' form every git reads, since a git before 2.31 dies on the 'key'='value' one later gits write; that one only for a key holding '=', which the older form would split there. Backlog 2026120317325559.
func configParamsAfter(kv ...string) string {
	params := os.Getenv("GIT_CONFIG_PARAMETERS")
	if strings.TrimSpace(params) == "" {
		return ""
	}
	quote := strings.NewReplacer("'", `'\''`, "!", `'\!'`)
	sq := func(s string) string {
		return "'" + quote.Replace(s) + "'"
	}
	var b strings.Builder
	b.WriteString(params)
	for i := 0; i+1 < len(kv); i += 2 {
		b.WriteByte(' ')
		if strings.Contains(kv[i], "=") {
			b.WriteString(sq(kv[i]) + "=" + sq(kv[i+1]))
		} else {
			b.WriteString(sq(kv[i] + "=" + kv[i+1]))
		}
	}
	return b.String()
}

// helperKey is the config key gitsby's helper goes under, so git asks it about host alone.
func helperKey(host string) string { return "credential.https://" + host + ".helper" }

// helperHost is the sh both helpers read the host git asks about with, into h: lower case, and without the https port, as noHTTPSPort. An https remote that names port 443 matches a key with no port, and git sends the port in the host (2026120718074406).
const helperHost = `case $h in *[[:upper:]]*) h=$(printf %s "$h" | tr '[:upper:]' '[:lower:]') ;; esac; case $h in *:443|*:) h=${h%:*} ;; esac`

// grantHelper is the helper gitsby sets. It answers only when git asks about the host in grantHostVar, which comes with the token, so a helper line that a gitsby run above this one left in GIT_CONFIG_* gets nothing from this run's grant. Lower case, as the fragment's helper compares. Backlog 2026120313535864.
const grantHelper = `!f(){ test "$1" = get || return 0; h=; while IFS= read -r l && test -n "$l"; do case $l in host=*) h=${l#host=} ;; esac; done; ` + helperHost + `; test -n "$h" && test "$h" = "${` + grantHostVar + `}" || return 0; echo "username=${` + userEnvVar + `}"; echo "password=${` + hostTokenVar + `}"; }; f`

// toolEnv is the environment tool runs with, given args: this process's own, plus its part of the grant.
func toolEnv(tool string, args ...string) []string {
	return append(os.Environ(), grantEnv(tool, args...)...)
}

// toolKey is the tool a program name or path is, for the grant: Debian's tea-cli is
// tea, and Windows' .exe and case don't count.
func toolKey(name string) string {
	name = strings.TrimSuffix(strings.ToLower(filepath.Base(strings.ReplaceAll(name, `\`, "/"))), ".exe")
	if name == "tea-cli" {
		return "tea"
	}
	return name
}

// tokenEnvVar is the variable gh reads a token from for a host it serves: GH_TOKEN for
// github.com, GH_ENTERPRISE_TOKEN for an Enterprise Server host, where gh never looks
// at GH_TOKEN. Anything else gets our own name, so a Gitea token is never exported
// into every child process under a variable gh will pick up and act on.
func tokenEnvVar(host string) string {
	if !isGitHubHost(host) {
		return hostTokenVar
	}
	if ghEnterpriseHost(host) {
		return "GH_ENTERPRISE_TOKEN"
	}
	return "GH_TOKEN"
}

// grantGh gives gh the token for host, and pins GH_HOST to host with it, in gh's environment alone. With no GH_HOST, gh 2.96 takes the only host in its hosts.yml as its default, which can be a ghe.com tenant that reads GH_TOKEN too (2026120915011296). Never called when the caller's GH_HOST names another host, since gh holds no token then.
// No extension update check either: run on a terminal, gh 2.96 asks the host in the extension's manifest with the env token (2026120915011280).
// Nor gh's own, off github.com: a Homebrew gh asks api.github.com for its latest release on a terminal, with the GH_TOKEN a *.ghe.com tenant's token is in. GH_ENTERPRISE_TOKEN never goes there (2026120916290743).
func grantGh(host, token string) {
	kv := []string{tokenEnvVar(host) + "=" + token, "GH_HOST=" + strings.ToLower(host), "GH_NO_EXTENSION_UPDATE_NOTIFIER=1"}
	if tokenEnvVar(host) == "GH_TOKEN" && !strings.EqualFold(host, "github.com") {
		kv = append(kv, "GH_NO_UPDATE_NOTIFIER=1")
	}
	grantFor("gh", kv...)
}

// ghEnterpriseHost: gh reads GH_ENTERPRISE_TOKEN for this host rather than GH_TOKEN.
// gh's own rule (go-gh auth.IsEnterprise): anything but github.com, github.localhost,
// their subdomains, and a *.ghe.com tenant. Checked against gh 2.96.
func ghEnterpriseHost(host string) bool {
	h := strings.ToLower(host)
	for _, gh := range []string{"github.com", "github.localhost"} {
		if h == gh || strings.HasSuffix(h, "."+gh) {
			return false
		}
	}
	return !strings.HasSuffix(h, ".ghe.com")
}

// userEnvVar is where the credential helper reads the username from. Ours alone -
// nothing else reads it, and no caller sets it - so unlike the token variable it
// needs no per-host spelling.
const userEnvVar = "GITSBY_HOST_USER"

// readTokenFile pulls a token out of a file. Unset, missing, unreadable, empty or
// relative are all "no token", so a machine not set up this way falls back to gh.
func readTokenFile(file string) string {
	if file == "" || folderRuleProblem(file) != "" {
		return ""
	}
	file = expandHome(file)
	data, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, string(data))
}

// tokenSource is where a token came from, which decides whether we already know
// whose it is. gh's own store answered for an account by name; a file did not.
type tokenSource int

const (
	tokenNone tokenSource = iota
	tokenFromGh
	tokenFromFile
)

// accountToken finds a token for the account we resolved, and says where it came
// from. gh's own store first - it is the one that stays current, so a rotated
// login is never shadowed by a stale copy on disk - then the file the config
// names, then the older git-config key. Nothing found is not an error anywhere.
func (a *app) accountToken(host string) (string, tokenSource, string) {
	// A named GitHub login is one way to have an account, not the definition of
	// having one: a Gitea account names a host and a token file and no ghAccount at
	// all, and testing the GitHub field to decide the record exists gave it nothing.
	if a.acct.ghWho == "" && a.acct.name == "" {
		return "", tokenNone, ""
	}
	// gh's own store, only for a host gh serves. Asking it about a Gitea account is
	// asking after a login that was never going to be there.
	if isGitHubHost(host) {
		if token := a.ghTokenFor(a.accountHost(), a.acct.ghWho); token != "" {
			return token, tokenFromGh, ""
		}
	}
	if file := a.cfg.value(a.acct.name, "tokenFile"); file != "" {
		if token := readTokenFile(file); token != "" {
			return token, tokenFromFile, file
		}
	}
	// The older git config key is GitHub's, so it answers only for a run that named a
	// GitHub login, and only once the account's own file gave nothing.
	if a.acct.ghWho != "" {
		file := a.git.ownTokenFile.get(func() string { return configOwnScope(a.cfg.includeDir(), "gitsby.ghTokenFile") })
		if token := readTokenFile(file); token != "" && ownTokenFileServes(a.cfg.includeDir(), host) {
			return token, tokenFromFile, file
		}
	}
	return "", tokenNone, ""
}

// ownTokenFileServes: whether the gitsby.ghTokenFile key is for this host. account apply
// writes it for an account on any host, with gitsby.host beside it, so a run naming a
// GitHub login in a Gitea account's folder read the Gitea token. Unset is a key set by
// hand, which only ever meant GitHub. Backlog 2026111910223247.
func ownTokenFileServes(fragments, host string) bool {
	if tokenHost := configOwnScope(fragments, "gitsby.host"); tokenHost != "" {
		return sameService(host, tokenHost)
	}
	return isGitHubHost(host)
}

// worldReadable names a token file other users on this machine can read, or
// nothing. ssh and gh both refuse or complain about one; loading it without a word
// is how a token ends up shared with everyone who has an account here. Windows
// has no mode bits worth reading, so it is left out of this.
func worldReadable(file string) string {
	if file == "" || isWindows() {
		return ""
	}
	file = expandHome(file)
	fi, err := os.Stat(file)
	if err != nil || fi.Mode().Perm()&0o077 == 0 {
		return ""
	}
	return file
}

// configOwnScope reads a git config key from your own config only, never the repo's. For the token file: it names any file, whose contents go to every child, and a repo can come from a stranger.
func configOwnScope(fragments, key string) string {
	_, value := gitConfigOutsideFragments(fragments, key, "global", "system")
	return value
}

// gitConfigOutsideFragments is git's answer for a key, last one winning as git settles
// a scalar, from the scopes given or any, and its scope. Whatever account apply's
// fragments in 'fragments' set is left out. They copy the accounts file, which gitsby
// reads itself, so all they can add is a stale value: after 'account set' changed a
// login, the fragment's old one won until the next apply (2026112017135793). So an
// apply changes nothing gitsby resolves, and a key set by hand still counts.
func gitConfigOutsideFragments(fragments, key string, scopes ...string) (scope, value string) {
	return entriesOutsideFragments(gitConfigEntries(key), fragments, key, scopes...)
}

// gitConfigEntry is one value git config holds, with where it came from. The key is as git prints it, the section and name in lower case.
type gitConfigEntry struct{ scope, origin, key, value string }

// gitConfigEntries is every value git config holds for the keys named, in the order git reads them, from 1 git call. The keys are plain section.name ones, with no subsection, since git matches the pattern against its lower-case spelling. A single key is asked for by name, as before there was a second.
func gitConfigEntries(keys ...string) []gitConfigEntry {
	args := []string{"config", "--show-scope", "--show-origin", "--null"}
	if len(keys) == 1 {
		return parseConfigEntries(runOut("git", append(args, "--get-all", keys[0])...), strings.ToLower(keys[0]))
	}
	names := make([]string, len(keys))
	for i, key := range keys {
		names[i] = strings.ReplaceAll(strings.ToLower(key), ".", `\.`)
	}
	return parseConfigEntries(runOut("git", append(args, "--get-regexp", "^("+strings.Join(names, "|")+")$")...), "")
}

// allConfigEntries is every value git config holds, read from dir. The keys are all lower case, a subsection's too, as entriesOutsideFragments compares them, so a host matches in any case, as it does in git.
func allConfigEntries(dir string) []gitConfigEntry {
	entries := parseConfigEntries(runOut("git", "-C", dir, "config", "--show-scope", "--show-origin", "--null", "--list"), "")
	for i := range entries {
		entries[i].key = strings.ToLower(entries[i].key)
	}
	return entries
}

// parseConfigEntries reads what 'git config --show-scope --show-origin --null' prints. only is the key, for output that has none, as with --get-all, or "".
func parseConfigEntries(out, only string) []gitConfigEntry {
	fields := strings.Split(out, "\x00")
	entries := make([]gitConfigEntry, 0, len(fields)/3)
	for i := 0; i+2 < len(fields); i += 3 {
		key, value := only, fields[i+2]
		if only == "" {
			// A key set with no '=' has no newline and no value.
			key, value, _ = strings.Cut(value, "\n")
		}
		entries = append(entries, gitConfigEntry{scope: fields[i], origin: fields[i+1], key: key, value: value})
	}
	return entries
}

// lastConfigValue is the value git settles on for a scalar key among entries: the last one, as 'git config --get' gives it.
func lastConfigValue(entries []gitConfigEntry, key string) string {
	value, key := "", strings.ToLower(key)
	for _, e := range entries {
		if e.key == key {
			value = e.value
		}
	}
	return value
}

// entriesOutsideFragments is gitConfigOutsideFragments over entries already read.
func entriesOutsideFragments(entries []gitConfigEntry, fragments, key string, scopes ...string) (scope, value string) {
	canonDir, key := "", strings.ToLower(key)
	if fragments != "" {
		canonDir = canonPath(fragments)
	}
	for _, e := range entries {
		if e.key != key || len(scopes) > 0 && !slices.Contains(scopes, e.scope) {
			continue
		}
		if file, isFile := strings.CutPrefix(e.origin, "file:"); isFile && canonDir != "" && pathUnder(canonPath(file), canonDir) {
			continue
		}
		scope, value = e.scope, e.value
	}
	return scope, value
}

// setEnv fails only on a name no process can hold, so a failure here means
// something is wrong in this program rather than out there. It still has to stop
// the run: every variable set through here decides which account the commands
// after it act as, and half an account applied is how you push as the wrong one.
func setEnv(key, value string) error {
	if err := os.Setenv(key, value); err != nil {
		return usageWrapf(err, "Couldn't set %s for this run", key)
	}
	return nil
}

// gitConfigEnv adds one config key to the environment git reads, numbered on from the
// caller's GIT_CONFIG_COUNT. A count that isn't a number stops the run.
func gitConfigEnv(key, value string) error {
	n := 0
	if raw := os.Getenv("GIT_CONFIG_COUNT"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			return usagef("GIT_CONFIG_COUNT is '%s', which isn't a count - unset it, or set it to the number of GIT_CONFIG_KEY_n entries you meant.", raw)
		}
		n = parsed
	}
	if err := setEnv("GIT_CONFIG_KEY_"+strconv.Itoa(n), key); err != nil {
		return err
	}
	if err := setEnv("GIT_CONFIG_VALUE_"+strconv.Itoa(n), value); err != nil {
		return err
	}
	return setEnv("GIT_CONFIG_COUNT", strconv.Itoa(n+1))
}

// selectAccount points this run and its children at this folder's account. The token
// in gh's own variable scopes gh to this run, where 'gh auth switch' is global. skipGhProbe: no identity
// block prints.
func (a *app) selectAccount(skipGhProbe bool) error {
	if a.opt.anyIdentity {
		// Nothing is selected at all - not the token, not the key, not the commit
		// identity. Recorded so the block below says that, rather than naming the
		// account we resolved as though it had been applied.
		a.acct.bypassed = true
		return nil
	}
	// Applying twice would number a second set of GIT_CONFIG_* entries on top of
	// the first.
	if a.acct.applied {
		return nil
	}
	a.acct.applied = true
	// Where this run is about to authenticate, which is what decides whether the
	// account's token is any use at all and which host the helper gets written for.
	credHost := a.authHost()
	a.acct.credHost = credHost
	token, source, tokenFile := "", tokenNone, ""
	if a.accountServesHost(credHost) {
		token, source, tokenFile = a.accountToken(credHost)
	}
	a.acct.looseTokenFile = worldReadable(tokenFile)
	onGitHubHost := isGitHubHost(credHost)
	switch {
	case token != "":
		// gh gets the token in its own variable only while it's pointed nowhere else, since gh hands that to every host its rule covers, whatever host the token came from. Backlog 2026111910223233. grantGh pins gh to the host with it.
		if onGitHubHost {
			a.ghMayHold(credHost)
		}
		// Asked before the token is exported, or the API answers with that token's login. Display only, so skipped when no block prints. '?' means gh held no account.
		if a.acct.ghToken && !skipGhProbe {
			if active := a.ghActiveLogin(credHost); !sameLogin(active, a.acct.ghWho) && active != "?" {
				a.acct.switchedFrom = active
			}
		}
		// Granted whenever a token was found, not only when it replaces a different active account: the helper below reads it when git runs it, and the reset that precedes it has already evicted any credential manager.
		setGrant(credHost, token)
		if a.acct.ghToken {
			grantGh(credHost, token)
			if a.acct.ghAliases != nil {
				grantGhAliases(a.acct.ghAliases)
			}
		}
		switch {
		case !a.acct.ghToken:
			// gh acts as whoever it would have, so there is nothing to ask about.
		case source == tokenFromGh:
			// gh's own store was asked for this account by name, so there is nothing
			// left to ask.
			a.remote.login.set(a.acct.ghWho)
		default:
			// A token file says nothing about whose token is in it, so ask GitHub with
			// it. Only when a block prints it, and started now so it runs beside the
			// fetch.
			a.remote.login.forget()
			if !skipGhProbe {
				a.askGhLoginAhead()
				a.acct.checkTokenWho = true
			}
		}
		// The token also lets git push over https. The empty value clears other helpers
		// first. Token and login go through the environment, since git hands this to a
		// shell.
		if err := setEnv(userEnvVar, a.accountLogin()); err != nil {
			return err
		}
		if err := setGrantHelper(credHost); err != nil {
			return err
		}
		a.acct.usedHTTPSAuth = true
	case (a.acct.explicit || a.acct.name != "") && !a.accountServesHost(credHost):
		// The account we resolved banks somewhere else, so none of its credentials
		// apply here. Said plainly rather than reported as a missing token: the fix is
		// a host key or a different account, not hunting for a token that would be the
		// wrong one anyway.
		a.acct.otherHost = true
	case a.accountWho(a.accountHost()) != "" && (a.acct.explicit || a.acct.name != ""):
		// An account we resolved but can't act as, so the identity block mustn't call it
		// applied. Only for a configured or asked-for one, and asked of its own host,
		// not 'ghAccount'.
		a.acct.noToken = true
	}
	// The ssh key stays supported as the way that needs no token at all. Only when
	// nothing already says which key to use: an explicit GIT_SSH_COMMAND, or one
	// set on the repo, was chosen more deliberately than a folder rule was.
	if sshKey := a.cfg.value(a.acct.name, "sshKey"); sshKey != "" &&
		os.Getenv("GIT_SSH_COMMAND") == "" && a.coreSSHCommand() == "" {
		if err := setEnv("GIT_SSH_COMMAND", sshKeyCommand(sshKey)); err != nil {
			return err
		}
		a.acct.usedSSHKey = sshKey
	}
	// Commit identity, unless the repo sets its own. Asked per key, since these reach git as '-c' does, which outranks the repo's own.
	for _, id := range []struct{ key, value string }{
		{"user.name", a.cfg.value(a.acct.name, "name")},
		{"user.email", a.cfg.value(a.acct.name, "email")},
	} {
		if id.value == "" || a.ownIdentity()[id.key] {
			continue
		}
		if err := gitConfigEnv(id.key, id.value); err != nil {
			return err
		}
		a.acct.usedIdentity = true
	}
	return nil
}

// ghMayHold settles whether gh gets the token for credHost: not while it's pointed at another host, nor for a command that asks a host only gh's own files name (2026120915011280), nor for a gh extension, whose text gitsby can't read (2026121009154056), nor for a shell alias whose text runs one of these, or runs auth status, which ghScopeAuth can't reach there (2026120915174535).
func (a *app) ghMayHold(credHost string) {
	a.acct.ghElsewhere = a.tokenElsewhere(a.ghPointedAt())
	a.acct.ghStateHost = ""
	ghToken := tokenEnvVar(credHost) == "GH_TOKEN"
	switch run, ok := a.ghRunArgs(); {
	case a.acct.ghElsewhere != "":
	case ok:
		a.acct.ghStateHost = ghStateHost(run, ghToken, ghCanPrompt)
	default:
		a.acct.ghStateHost = ghShellStateHost(a.acct.ghArgs, a.acct.ghAliases, strings.ToLower(credHost), ghToken, ghCanPrompt)
	}
	a.acct.ghToken = a.acct.ghElsewhere == "" && a.acct.ghStateHost == ""
}

// ghPointedAt is every host gh would be sent to other than through the repo's remotes,
// which GH_HOST already pins: the caller's GH_HOST and GH_REPO, and for raw gh, the
// hosts its command line names.
func (a *app) ghPointedAt() []string {
	hosts := a.ghArgHosts()
	if h := os.Getenv("GH_HOST"); h != "" {
		hosts = append(hosts, h)
	}
	if h := ghRepoHost(os.Getenv("GH_REPO")); h != "" {
		hosts = append(hosts, h)
	}
	return hosts
}

// ghArgHosts is every host raw gh's args name, read after gh's alias expansion, as gh runs them (2026120818224971). gh's aliases are read once, and only when a command word isn't one of gh's own, so a built-in command costs no extra start of gh. A shell alias, or one gh won't expand, has each of its words and each flag's value read as gh reads a repo, 'host:owner/repo' included, dotted or not, since what it runs may take any of them as one (ghShellAliasHosts).
func (a *app) ghArgHosts() []string {
	if run, ok := a.ghRunArgs(); ok {
		return ghNamedHosts(run)
	}
	return ghShellAliasHosts(a.acct.ghArgs)
}

// ghRunArgs is raw gh's args with gh's aliases expanded, as gh runs them, and false for a shell alias or one gh won't expand. gh's aliases are read once, and only when a command word isn't one of gh's own.
func (a *app) ghRunArgs() ([]string, bool) {
	args := a.acct.ghArgs
	if !ghMayBeAlias(args) {
		return args, true
	}
	if a.acct.ghAliases == nil {
		a.acct.ghAliases = map[string]string{}
		if out, ok := runOutOK("gh", "alias", "list"); ok {
			a.acct.ghAliases = parseGhAliases(out)
		}
	}
	run := ghExpandAliases(args, a.acct.ghAliases)
	return run, run != nil
}

// ownIdentity is repoIdentityKeys for this repo. resolveAccount has it already, unless GITSBY_ACCOUNT or a clone kept it from reading git config.
func (a *app) ownIdentity() map[string]bool {
	return a.git.ownIdentity.get(func() map[string]bool { return repoIdentityKeys(gitConfigEntries("user.name", "user.email")) })
}

// repoIdentityKeys is which of user.name and user.email the repo or its worktree sets, whose value an account mustn't replace. By scope, since git gives a file .git/config includes the scope 'local', and 'git config --local' reads neither that file nor config.worktree.
func repoIdentityKeys(entries []gitConfigEntry) map[string]bool {
	own := map[string]bool{}
	for _, e := range entries {
		if (e.key == "user.name" || e.key == "user.email") && (e.scope == "local" || e.scope == "worktree") {
			own[e.key] = true
		}
	}
	return own
}

// ghLogin names the account gh's token belongs to. gh talks to the API over https and never consults ssh config, so this is who every gh-backed command acts as - regardless of which key git pushes with. '?' when gh can't say.
func (a *app) ghLogin() string {
	return a.remote.login.get(func() string {
		if pending := a.remote.loginAhead; pending != nil {
			a.remote.loginAhead = nil
			return pending.wait()
		}
		return probeGhLogin(context.Background(), toolEnv("gh"))
	})
}

// askGhLoginAhead starts the ghLogin probe without waiting for it. The environment is taken now, on this goroutine: the token just granted is the one being asked about.
func (a *app) askGhLoginAhead() {
	if a.remote.login.known || a.remote.loginAhead != nil {
		return
	}
	ctx, env := a.probeContext(), toolEnv("gh")
	a.remote.loginAhead = startAhead(func() string { return probeGhLogin(ctx, env) })
}

func probeGhLogin(ctx context.Context, env []string) string {
	if !inPath("gh") {
		return "?"
	}
	cmd := toolCmdContext(ctx, "gh", "api", "user", "--jq", ".login")
	cmd.Env = append(env, "GH_PROMPT_DISABLED=1")
	out, err := cmd.Output()
	if err != nil {
		return "?"
	}
	if login := strings.TrimRight(string(out), "\r\n"); login != "" {
		return login
	}
	return "?"
}

// ghActiveLogin names the account gh is logged in to a host as, from gh's own config: no network. A token in a variable gh reads for that host outranks that login, and only the API can say whose it is.
func (a *app) ghActiveLogin(host string) string {
	names := []string{"GH_TOKEN", "GITHUB_TOKEN"}
	if ghEnterpriseHost(host) {
		names = []string{"GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"}
	}
	for _, name := range names {
		if os.Getenv(name) != "" {
			return a.ghLogin()
		}
	}
	if !inPath("gh") {
		return "?"
	}
	if who := runOut("gh", "config", "get", "-h", host, "user"); who != "" {
		return who
	}
	return "?"
}

// tokenFileWho is who a file-sourced token authenticates as, or nothing when this run did not ask.
func (a *app) tokenFileWho() string {
	if !a.acct.checkTokenWho {
		return ""
	}
	return a.ghLogin()
}
