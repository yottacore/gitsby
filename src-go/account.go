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
	// git config answers for the repo we stand in, so not for a clone's destination,
	// which has no config yet. The folder rules below are matched against any path.
	if dir == a.contextDir() {
		scope, fromGit := gitConfigOutsideFragments(a.cfg.includeDir(), "gitsby.ghAccount")
		if fromGit != "" {
			// Led by "the" so the sentence form doesn't capitalize the key.
			a.acct.ghWho, a.acct.source, a.acct.explicit = fromGit, "the gitsby.ghAccount key in "+gitScopeText(scope), true
			// Keep the config account when one claims this folder, so its key and
			// identity still apply. Dropped only when it names a different login.
			a.acct.name = a.cfg.accountForDir(dir)
			if acctWho := a.cfg.value(a.acct.name, "ghAccount"); acctWho != "" && acctWho != a.acct.ghWho {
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

// probeGhToken asks gh's own credential store - no network, no prompt - so it
// doubles as the "does gh have this account" test. Always for a host: with none, gh
// answers for GH_HOST's, so a github.com account got the token gh holds for the
// same login on an Enterprise host (2026112017135855).
func probeGhToken(host, who string) string {
	if who == "" || host == "" || !inPath("gh") {
		return ""
	}
	return runOut("gh", "auth", "token", "--user", who, "--hostname", host)
}

// accountHost is the git host the resolved account belongs to. Unstated means
// github.com: every account that existed before this key did was a GitHub one, and
// a config that never mentions a host has to keep behaving exactly as it always did.
func (a *app) accountHost() string {
	return a.cfg.hostOf(a.acct.name)
}

// accountServesHost: whether the account we resolved has credentials for this
// host. A token is a credential for the git host that ISSUED it and for nowhere else,
// so handing a GitHub token to a Gitea push authenticates nothing - and does it
// while looking thoroughly configured, which is the part that costs an afternoon.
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
	if tool == "gh" && ghStartsGit(args) {
		if self, err := os.Executable(); err == nil {
			env = append(env, "GH_PATH="+self)
		}
	}
	return append(env, runGrant.g.tools[tool]...)
}

// ghGitCommands are gh's commands that start a git clone, fetch, pull or push with gh's own helper, from the callers of Clone, Fetch, Pull, Push and AuthenticatedCommand in gh 2.96's source, with cobra's aliases for them.
// Why: gh passes '-c credential.helper= -c credential.helper=!"<GH_PATH>" auth git-credential' on a fetch, pull or push, with no host, after every clear gitsby can give, and that helper answers any host but github.com with GH_ENTERPRISE_TOKEN. With GH_PATH naming gitsby, ghCredential answers instead, for the grant's host only. Not 'auth', whose setup-git writes GH_PATH into the git config, nor an extension, codespace or alias, which run GH_PATH as gh. Backlog 2026120317325583.
var ghGitCommands = map[string][]string{
	"repo":       {"sync", "clone", "fork", "create", "new"},
	"pr":         {"checkout", "co", "create", "new", "merge"},
	"issue":      {"develop"},
	"gist":       {"clone"},
	"extension":  {"install", "upgrade"},
	"extensions": {"install", "upgrade"},
	"ext":        {"install", "upgrade"},
	"skill":      {"publish"},
	"skills":     {"publish"},
}

// ghStartsGit is whether gh args name one of ghGitCommands. Flags before the subcommand are skipped, -R and --repo with their value, as cobra finds the command.
func ghStartsGit(args []string) bool {
	var words []string
	for i := 0; i < len(args) && len(words) < 2; i++ {
		switch a := args[i]; {
		case a == "--":
			i = len(args)
		case a == "-R" || a == "--repo":
			i++
		case strings.HasPrefix(a, "-"):
		default:
			words = append(words, a)
		}
	}
	return len(words) == 2 && slices.Contains(ghGitCommands[words[0]], words[1])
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
			host = strings.ToLower(h)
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

// helperOnlyOurs is what a git that gh, glab or tea starts gets on top of this run's keys: an empty credential.helper, which empties git's list of every helper before it, then gitsby's own again, in place of this run's clear and helper, per layCountKeys. A helper the tool passes with -c is read after both, and gh's names its host on a clone. A helper left in the caller's GIT_CONFIG_PARAMETERS moves ahead of them, though selectAccount has already moved it for the run. Backlog 2026120313540420.
func helperOnlyOurs(host string) []string {
	// An unreadable count: selectAccount refuses the run over it.
	env, _ := layCountKeys(nil, [][2]string{{"credential.helper", ""}, {helperKey(host), grantHelper}})
	return env
}

// setConfigKeys puts this run's identity keys in its environment, and for a host, gitsby's helper for it after an empty one that clears every helper before it for that host, per layCountKeys. A helper the caller passed with -c moves ahead of both. The count goes last, so a key that can't be set leaves it as it was.
func setConfigKeys(identity [][2]string, host string) error {
	var helpers [][2]string
	if host != "" {
		helpers = [][2]string{{helperKey(host), ""}, {helperKey(host), grantHelper}}
	}
	env, err := layCountKeys(identity, helpers)
	if err != nil {
		return err
	}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		if err := setEnv(k, v); err != nil {
			return err
		}
	}
	return nil
}

// ownKeysVar names the GIT_CONFIG_COUNT keys a gitsby run of this build laid itself, as '<base>:<index>,...'. base is where the caller's own count keys end, and each index is one of the run's identity keys, its clear or its helper. A gitsby run of this build nested in that one lays its keys in their place, so its identity still goes ahead of the caller's -c pairs the outer run moved to the count keys rather than after them, where it won (2026120420452606).
const ownKeysVar = "GITSBY_OWN_CONFIG_KEYS"

// countKey is one GIT_CONFIG_KEY_n and its value, and whether a gitsby run laid it.
type countKey struct {
	key, value string
	own        bool
}

// layCountKeys is what to set, as KEY=VALUE pairs, so git reads the keys after the caller's own count keys in this order: identity keys, the caller's -c pairs an outer run moved, the -c pairs paramsWithoutHelpers moves, then helpers. An identity key takes the place of an outer run's for the same key, and helpers replace an outer run's, which stay when helpers is empty. Nothing when no run laid or lays a key.
// Why: git reads GIT_CONFIG_PARAMETERS, where a git above this run, such as one running an alias or a hook, left its -c pairs, after every count key. A helper there outlasted gitsby's clear and was asked to store the grant's token (2026120317325559). gitsby's own keys can't go there instead: a nested build up to v3.0.0-beta.1 adds its helper only by count, so it got this run's token for the same host (2026120415311022). So the caller's pairs move to the count keys, ahead of every clear, but after the identity keys, so they still win over those. They move only ahead of a clear, which is the only reason to.
func layCountKeys(identity, helpers [][2]string) ([]string, error) {
	n, err := configCount()
	if err != nil {
		return nil, err
	}
	base, keys := outerKeys(n)
	var ids, carried, held []countKey
	for _, k := range keys {
		switch {
		case !k.own:
			carried = append(carried, k)
		case isHelperKey(k.key):
			held = append(held, k)
		default:
			ids = append(ids, k)
		}
	}
	for _, kv := range identity {
		if i := slices.IndexFunc(ids, func(k countKey) bool { return k.key == kv[0] }); i >= 0 {
			ids[i].value = kv[1]
		} else {
			ids = append(ids, countKey{kv[0], kv[1], true})
		}
	}
	if helpers != nil {
		held = nil
		for _, kv := range helpers {
			held = append(held, countKey{kv[0], kv[1], true})
		}
	}
	if len(ids)+len(held) == 0 {
		return nil, nil
	}
	var tail []string
	if len(held) > 0 {
		if moved, rest := paramsWithoutHelpers(os.Getenv("GIT_CONFIG_PARAMETERS")); moved != nil {
			for _, kv := range moved {
				carried = append(carried, countKey{kv[0], kv[1], false})
			}
			tail = append(tail, "GIT_CONFIG_PARAMETERS="+rest)
		}
	}
	var env, own []string
	for i, k := range slices.Concat(ids, carried, held) {
		at := strconv.Itoa(base + i)
		env = append(env, "GIT_CONFIG_KEY_"+at+"="+k.key, "GIT_CONFIG_VALUE_"+at+"="+k.value)
		if k.own {
			own = append(own, at)
		}
	}
	env = append(env, "GIT_CONFIG_COUNT="+strconv.Itoa(base+len(ids)+len(carried)+len(held)))
	return append(append(env, tail...), ownKeysVar+"="+strconv.Itoa(base)+":"+strings.Join(own, ",")), nil
}

// outerKeys is where the caller's own count keys end, and the count keys from there on, as an outer gitsby run of this build laid them per ownKeysVar. n and none when there's no such run, or the keys it names aren't an identity key or a helper, as when something since rewrote them.
func outerKeys(n int) (int, []countKey) {
	b, list, ok := strings.Cut(os.Getenv(ownKeysVar), ":")
	base, err := strconv.Atoi(b)
	if !ok || err != nil || base < 0 || base > n {
		return n, nil
	}
	own := map[int]bool{}
	for _, f := range strings.Split(list, ",") {
		i, err := strconv.Atoi(f)
		if err != nil || i < base || i >= n {
			return n, nil
		}
		own[i] = true
	}
	var keys []countKey
	for i := base; i < n; i++ {
		key, hasKey := os.LookupEnv("GIT_CONFIG_KEY_" + strconv.Itoa(i))
		value, hasValue := os.LookupEnv("GIT_CONFIG_VALUE_" + strconv.Itoa(i))
		if !hasKey || !hasValue || (own[i] && key != "user.name" && key != "user.email" && !isHelperKey(key)) {
			return n, nil
		}
		keys = append(keys, countKey{key, value, own[i]})
	}
	return base, keys
}

// paramsWithoutHelpers is the pairs in params, which is GIT_CONFIG_PARAMETERS, up to the last that can bring in a credential helper, as key and value in order, and the rest of params with the other pairs' bytes as they were. Nil and params when there's none. Those are the helpers themselves and the includes, whose file is read where the pair sits (2026120419500469).
// The pairs before the last helper or include move with it, so git still reads the caller's pairs in their order, and a file's key doesn't lose to a pair given before the include (2026120420180277). The pairs after it stay put, read last as before, and none of them can bring in a helper.
// A pair with no value, git's implicit true, has no count form, so it moves as true, which is how git reads it as a boolean. Left in place, it was read after the moved pairs and won over one given after it (2026120420452589). A helper or include with no value stays, since git refuses it wherever it's read. A pair git couldn't read leaves params as it was, since git stops on it before asking any helper.
func paramsWithoutHelpers(params string) (moved [][2]string, rest string) {
	pairs, ok := splitConfigParams(params)
	if !ok {
		return nil, params
	}
	last := -1
	for i, p := range pairs {
		if p.hasValue && (isHelperKey(p.key) || isIncludeKey(p.key)) {
			last = i
		}
	}
	var kept []string
	for i, p := range pairs {
		switch {
		case i > last || (!p.hasValue && (isHelperKey(p.key) || isIncludeKey(p.key))):
			kept = append(kept, p.raw)
		case !p.hasValue:
			moved = append(moved, [2]string{p.key, "true"})
		default:
			moved = append(moved, [2]string{p.key, p.value})
		}
	}
	if moved == nil {
		return nil, params
	}
	return moved, strings.Join(kept, " ")
}

// isHelperKey is whether git reads key as credential.helper or credential.<url>.helper, whose section and name are in any case.
func isHelperKey(key string) bool {
	i, j := strings.Index(key, "."), strings.LastIndex(key, ".")
	return i > 0 && strings.EqualFold(key[:i], "credential") && strings.EqualFold(key[j+1:], "helper")
}

// isIncludeKey is whether git follows key as include.path or includeIf.<condition>.path, the only 2 it reads a file from, as git_config_include matches them.
func isIncludeKey(key string) bool {
	i, j := strings.Index(key, "."), strings.LastIndex(key, ".")
	if i <= 0 || !strings.EqualFold(key[j+1:], "path") {
		return false
	}
	return (i == j && strings.EqualFold(key[:i], "include")) || (j > i+1 && strings.EqualFold(key[:i], "includeif"))
}

// configParam is one -c pair from GIT_CONFIG_PARAMETERS, with the bytes it was written as.
type configParam struct {
	raw, key, value string
	hasValue        bool
}

// splitConfigParams reads GIT_CONFIG_PARAMETERS as git's parse_config_env_list does: pairs apart by spaces, each 'key=value', split at its first '=', or 'key'='value'. Each part is single-quoted, with a quote or '!' closed out of the quoting, as sq_dequote_step reads it. False for anything git would call bogus.
// The key of a 'key=value' pair is trimmed, as git_config_parse_parameter does, since a count key isn't and git refuses a padded one (2026120419500486). Spaces are git's own isspace set, which has no \v or \f.
func splitConfigParams(s string) ([]configParam, bool) {
	const gitSpaces = " \t\n\r"
	isSpace := func(c byte) bool { return strings.IndexByte(gitSpaces, c) >= 0 }
	// unquote reads one quoted part at s[i:], and gives it and where it ends.
	unquote := func(i int) (string, int, bool) {
		if i >= len(s) || s[i] != '\'' {
			return "", i, false
		}
		var b strings.Builder
		for i++; ; i++ {
			if i >= len(s) {
				return "", i, false
			}
			if s[i] != '\'' {
				b.WriteByte(s[i])
				continue
			}
			if i+3 < len(s) && s[i+1] == '\\' && (s[i+2] == '\'' || s[i+2] == '!') && s[i+3] == '\'' {
				b.WriteByte(s[i+2])
				i += 3
				continue
			}
			return b.String(), i + 1, true
		}
	}
	var out []configParam
	i := 0
	for i < len(s) && isSpace(s[i]) {
		i++
	}
	for i < len(s) {
		start := i
		first, end, ok := unquote(i)
		if !ok {
			return nil, false
		}
		p := configParam{}
		switch {
		case end == len(s) || isSpace(s[end]):
			p.key, p.value, p.hasValue = strings.Cut(first, "=")
			p.key = strings.Trim(p.key, gitSpaces)
		case s[end] == '=':
			p.key = first
			end++
			if end < len(s) && s[end] == '\'' {
				if p.value, end, ok = unquote(end); !ok || (end < len(s) && !isSpace(s[end])) {
					return nil, false
				}
				p.hasValue = true
			} else if end < len(s) && !isSpace(s[end]) {
				return nil, false
			}
		default:
			return nil, false
		}
		p.raw = s[start:end]
		out = append(out, p)
		for i = end; i < len(s) && isSpace(s[i]); i++ {
		}
	}
	return out, true
}

// helperKey is the config key gitsby's helper goes under, so git asks it about host alone.
func helperKey(host string) string { return "credential.https://" + host + ".helper" }

// grantHelper is the helper gitsby sets. It answers only when git asks about the host in grantHostVar, which comes with the token, so a helper line that a gitsby run above this one left in GIT_CONFIG_* gets nothing from this run's grant. Lower case, as the fragment's helper compares. Backlog 2026120313535864.
const grantHelper = `!f(){ test "$1" = get || return 0; h=; while IFS= read -r l && test -n "$l"; do case $l in host=*) h=${l#host=} ;; esac; done; case $h in *[[:upper:]]*) h=$(printf %s "$h" | tr '[:upper:]' '[:lower:]') ;; esac; test -n "$h" && test "$h" = "${` + grantHostVar + `}" || return 0; echo "username=${` + userEnvVar + `}"; echo "password=${` + hostTokenVar + `}"; }; f`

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

// configOwnScope reads a git config key from your own config only, never the repo's. For
// the token file: it names any file, whose contents go to every child, and a repo can
// come from a stranger.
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
	canonDir := ""
	if fragments != "" {
		canonDir = canonPath(fragments)
	}
	fields := strings.Split(runOut("git", "config", "--show-scope", "--show-origin", "--null", "--get-all", key), "\x00")
	for i := 0; i+2 < len(fields); i += 3 {
		s, origin := fields[i], fields[i+1]
		if len(scopes) > 0 && !slices.Contains(scopes, s) {
			continue
		}
		if file, isFile := strings.CutPrefix(origin, "file:"); isFile && canonDir != "" && pathUnder(canonPath(file), canonDir) {
			continue
		}
		scope, value = s, fields[i+2]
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

// configCount is the caller's GIT_CONFIG_COUNT, 0 when unset. A count that isn't a number stops the run.
func configCount() (int, error) {
	raw := os.Getenv("GIT_CONFIG_COUNT")
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, usagef("GIT_CONFIG_COUNT is '%s', which isn't a count - unset it, or set it to the number of GIT_CONFIG_KEY_n entries you meant.", raw)
	}
	return n, nil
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
	token, source, tokenFile, grantHelperHost := "", tokenNone, "", ""
	if a.accountServesHost(credHost) {
		token, source, tokenFile = a.accountToken(credHost)
	}
	a.acct.looseTokenFile = worldReadable(tokenFile)
	onGitHubHost := isGitHubHost(credHost)
	switch {
	case token != "":
		// gh gets the token in its own variable only while it's pointed nowhere else,
		// since gh hands that to every host its rule covers, whatever host the token
		// came from. Backlog 2026111910223233.
		if onGitHubHost {
			a.acct.ghElsewhere = a.tokenElsewhere(a.ghPointedAt())
			a.acct.ghToken = a.acct.ghElsewhere == ""
		}
		// Asked before the token is exported, or the API answers with that token's
		// login. Display only, so skipped when no block prints. '?' means gh held no
		// account.
		if a.acct.ghToken && !skipGhProbe {
			if active := a.ghActiveLogin(credHost); active != a.acct.ghWho && active != "?" {
				a.acct.switchedFrom = active
			}
		}
		// Granted whenever a token was found, not only when it replaces a different
		// active account: the helper below reads it when git runs it, and the
		// reset that precedes it has already evicted any credential manager.
		setGrant(credHost, token)
		if a.acct.ghToken {
			grantFor("gh", tokenEnvVar(credHost)+"="+token)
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
		// The token also lets git push over https, through the helper set at the end. The empty value clears other helpers first. Token and login go through the environment, since git hands this to a shell.
		if err := setEnv(userEnvVar, a.accountLogin()); err != nil {
			return err
		}
		grantHelperHost = credHost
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
	// Commit identity, unless the repo sets its own. Asked per key, since these reach
	// git as '-c' does, which outranks the repo's own.
	acctEmail := a.cfg.value(a.acct.name, "email")
	acctUser := a.cfg.value(a.acct.name, "name")
	var identity [][2]string
	if acctEmail != "" || acctUser != "" {
		pinned := localIdentityKeys()
		if acctUser != "" && !pinned["user.name"] {
			identity = append(identity, [2]string{"user.name", acctUser})
		}
		if acctEmail != "" && !pinned["user.email"] {
			identity = append(identity, [2]string{"user.email", acctEmail})
		}
		if len(identity) > 0 {
			a.acct.usedIdentity = true
		}
	}
	// In one go, so the caller's -c pairs moved to the count keys come after the identity keys and still win over them, as from GIT_CONFIG_PARAMETERS (2026120420180277).
	return setConfigKeys(identity, grantHelperHost)
}

// ghPointedAt is every host gh would be sent to other than through the repo's remotes,
// which GH_HOST already pins: the caller's GH_HOST and GH_REPO, and for raw gh, the
// hosts its command line names.
func (a *app) ghPointedAt() []string {
	hosts := slices.Clone(a.acct.toolHosts)
	if h := os.Getenv("GH_HOST"); h != "" {
		hosts = append(hosts, h)
	}
	if h := ghRepoHost(os.Getenv("GH_REPO")); h != "" {
		hosts = append(hosts, h)
	}
	return hosts
}

// localIdentityKeys names which of the two identity keys THIS repo sets for
// itself, ignoring the global and system files an account rule is entitled to
// fill in. Both in one call: asking twice would cost a second git for an answer
// that arrives in the same listing.
func localIdentityKeys() map[string]bool {
	pinned := map[string]bool{}
	for _, line := range runLines("git", "config", "--local", "--name-only", "--get-regexp", `^user\.(name|email)$`) {
		pinned[strings.ToLower(strings.TrimSpace(line))] = true
	}
	return pinned
}

// ghLogin names the account gh's token belongs to. gh talks to the API over https
// and never consults ssh config, so this is who every gh-backed command acts as -
// regardless of which key git pushes with. '?' when gh can't say.
func (a *app) ghLogin() string {
	return a.remote.login.get(func() string {
		if pending := a.remote.loginAhead; pending != nil {
			a.remote.loginAhead = nil
			return pending.wait()
		}
		return probeGhLogin(context.Background(), toolEnv("gh"))
	})
}

// askGhLoginAhead starts the ghLogin probe without waiting for it. The
// environment is taken now, on this goroutine: the token just granted is the one
// being asked about.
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

// ghActiveLogin names the account gh is logged in to a host as, from gh's own
// config: no network. A token in the environment outranks that login, and only
// the API can say whose it is.
func (a *app) ghActiveLogin(host string) string {
	for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"} {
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

// tokenFileWho is who a file-sourced token authenticates as, or nothing when this
// run did not ask.
func (a *app) tokenFileWho() string {
	if !a.acct.checkTokenWho {
		return ""
	}
	return a.ghLogin()
}
