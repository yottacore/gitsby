// Which host a remote lives on, and which tool speaks to it. Everything that
// used to assume github.com asks here instead: git does the work wherever it can,
// and a host-specific CLI is reached for only once the host has been identified as
// one that CLI serves.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"net"
	neturl "net/url"
	"os"
	"path"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/yottacore/gitsby/internal/kit/tty"
)

// remoteRef is a remote URL taken apart: where it lives and what it is called.
// Every field empty is the ordinary answer for a local path - a directory is a
// perfectly good remote, it has no host to ask anything about.
type remoteRef struct {
	host  string // canonical hostname, after any ssh_config alias is resolved
	owner string
	name  string
}

// target is 'owner/name', or nothing when the URL had only a host.
func (r remoteRef) target() string {
	if r.owner == "" || r.name == "" {
		return ""
	}
	return r.owner + "/" + r.name
}

// parseRemote splits a remote URL into host, owner and name, for every caller. An ssh_config alias is resolved for the ssh spellings only, through the ssh command sshCmd gives, asked only then. A nil sshCmd asks plain ssh.
func parseRemote(url string, sshCmd func() []string) remoteRef {
	ref, viaSSH := parseRemoteText(url)
	// A host gh already serves is a real hostname, not an alias, so asking ssh about
	// it spends a process to be told what we started with. That skip is why the
	// ordinary 'git@github.com:owner/name' remote costs no ssh call at all - dropping
	// it put one into the spawn count of every command on every GitHub repo.
	if viaSSH && !isGitHubHost(ref.host) {
		var cmd []string
		if sshCmd != nil {
			cmd = sshCmd()
		}
		ref.host = resolveSSHHost(ref.host, cmd, sshDest(url))
	}
	return ref
}

// parseRemoteText is parseRemote with the host as written, for callers that want
// only the owner and name. It resolves no alias, so it starts no process.
func parseRemoteText(url string) (ref remoteRef, viaSSH bool) {
	host, path, viaSSH := splitRemoteURL(url)
	if host == "" {
		return remoteRef{}, false
	}
	ref.host = host
	path = strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git")
	// Everything before the last segment is the owner: a Gitea instance served
	// under a subpath, and GitHub's own 'owner/name', both come out right here.
	if slash := strings.LastIndex(path, "/"); slash > 0 {
		ref.owner, ref.name = path[:slash], path[slash+1:]
		// Only the segment immediately above the repo names the owner; anything
		// deeper is instance routing that says nothing about who owns this.
		if deeper := strings.LastIndex(ref.owner, "/"); deeper >= 0 {
			ref.owner = ref.owner[deeper+1:]
		}
	}
	return ref, viaSSH
}

// splitRemoteURL is the pure text half: the host as written, the path after it,
// and whether the spelling was one ssh would resolve an alias for. Kept apart from
// parseRemote so the alias lookup - the only part that costs a process - has one
// place it can be skipped.
func splitRemoteURL(url string) (host, path string, viaSSH bool) {
	switch {
	case isSSHURL(url):
		hostPort, rest := sshURLParts(url)
		_, host, _ = splitSSHHostPort(hostPort)
		return hostOrNothing(host, strings.TrimPrefix(rest, "/"), true)
	case isDrivePath(url):
		return "", "", false // a Windows drive path, not 'host:path'
	case len(url) > 0 && isLetter(url[0]) && strings.Contains(url, "://"):
		host, path = splitURLForm(url)
		return hostOrNothing(host, path, false)
	default:
		// scp-like '[user@]host:path', where the path starts after a bracketed host's ']', as git reads it. A colon at position zero is not a host.
		colon := sshHostEnd(url, ':')
		if colon < 1 {
			return "", "", false
		}
		_, host, _ = splitSSHHostPort(url[:colon])
		return hostOrNothing(host, strings.TrimPrefix(url[colon+1:], "/"), true)
	}
}

// splitURLForm is splitRemoteURL for a '<scheme>://' URL that isn't ssh, whose host git's connect.c reads instead. The host is net/url's, which ends it at the first '/', '?' or '#', as git's http side and curl do, so a '?@' or '#@' can't put another host where the host check reads it (2026112017135807). The path is the text after the host up to any query, as written. One net/url won't parse, such as a port that isn't a number, gets its host cut at the same places.
func splitURLForm(url string) (host, path string) {
	rest := url[strings.Index(url, "://")+3:]
	authority := rest
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		authority, path = rest[:end], rest[end:]
	}
	if end := strings.IndexAny(path, "?#"); end >= 0 {
		path = path[:end]
	}
	if u, err := neturl.Parse(url); err == nil && u.Host == authority[strings.LastIndex(authority, "@")+1:] {
		host = u.Hostname()
	} else {
		host = authority[strings.LastIndex(authority, "@")+1:]
		if colon := strings.LastIndex(host, ":"); colon >= 0 && !strings.HasSuffix(host, "]") { // a port is not part of the name
			host = host[:colon]
		}
		host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	}
	return host, strings.TrimPrefix(path, "/")
}

// hostOrNothing refuses a "host" no host could be: whitespace means some other
// colon-bearing string ended up in the split, and "couldn't tell" (empty) is the
// true answer rather than a name for rules to match against.
func hostOrNothing(host, path string, viaSSH bool) (string, string, bool) {
	if strings.ContainsFunc(host, unicode.IsSpace) {
		return "", "", false
	}
	return host, path, viaSSH
}

// isGitHubHost says whether gh is the right tool for host. GH_HOST is how gh itself
// is pointed at an Enterprise instance, so a remote on that host is gh territory
// just as much as github.com is - and reading it here is what keeps Enterprise
// users out of the "not GitHub, so no pull requests" path they don't belong in.
func isGitHubHost(host string) bool {
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "github.com") {
		return true
	}
	enterprise := os.Getenv("GH_HOST")
	return enterprise != "" && strings.EqualFold(host, enterprise)
}

// originRef is origin taken apart, asked once. The parse is cheap but the alias
// resolution behind it is a process, and half a dozen callers want the answer.
func (a *app) originRef() remoteRef {
	return a.git.originRef.get(func() remoteRef { return parseRemote(a.originURL(), a.sshArgv) })
}

// originHost is where origin lives, or nothing for a local path or no remote at all.
func (a *app) originHost() string { return a.originRef().host }

// onGitHub: this repo's origin is one gh serves. The single question every gh call
// site now asks - a gh that is installed and logged in still has no business being
// run against somebody else's git host, where at best it errors in its own vocabulary
// about a repo it was never looking at.
func (a *app) onGitHub() bool { return isGitHubHost(a.originHost()) }

// hostName is how a host is referred to in a message. 'origin' when there is no
// host to name, so a sentence about it still reads.
func (a *app) hostName() string {
	if host := a.originHost(); host != "" {
		return host
	}
	return "origin"
}

// teaNames: upstream installs Gitea's CLI as 'tea', and Debian packages the same
// program as 'tea-cli' because the name was already taken there. Looking for one
// spelling finds it on the machines that happen to use that one.
var teaNames = []string{"tea", "tea-cli"}

// teaCommand is Gitea's CLI as this machine spells it, or nothing when it isn't
// installed. Asked once: two LookPath calls per pr command, for an answer that
// cannot change mid-run.
func (a *app) teaCommand() string {
	return a.host.tea.get(func() string {
		for _, name := range teaNames {
			if inPath(name) {
				return name
			}
		}
		return ""
	})
}

// hostTokenEnv grants the run's token to a git host CLI other than gh, in the
// variables that CLI reads, with the host beside it, in that CLI's environment
// alone. tea keeps the token on that host; glab doesn't, so it goes through
// glabTokenEnv. A GitHub token is never handed over: that one is gh's, which
// selectAccount grants gh when gh is pointed nowhere else. Says whether there was a
// token to give.
func hostTokenEnv(tool, tokenVar, hostVar string) bool {
	host, token := granted()
	if token == "" || isGitHubHost(host) {
		return false
	}
	grantFor(tool, tokenVar+"="+token, hostVar+"=https://"+host)
	return true
}

// glabTokenEnv is hostTokenEnv for glab, which sends GITLAB_TOKEN to every host it
// talks to. GITLAB_API_HOST wins over any host glab is told, so pinning it keeps the
// token on the account's host, and API_PROTOCOL keeps it on https. A run pointed at some other host gets nothing and
// runs as plain glab would; that host comes back so the caller can say so. A run
// through an alias that names another host, or one gitsby can't read, gets nothing
// either, and so does a glabReplyHosts command or a glab api path that GitLab can redirect. a.acct.glabWhy says why.
func (a *app) glabTokenEnv(args []string) (gave bool, elsewhere string) {
	host, token := granted()
	if token == "" || isGitHubHost(host) {
		return false, ""
	}
	named := glabNamedHosts(args)
	if api := os.Getenv("GITLAB_API_HOST"); api != "" {
		named = append(named, api)
	}
	// glab 1.53 takes its API scheme from API_PROTOCOL, over its api_protocol setting, so anything but https there is the host over http (2026121609434224).
	if p := os.Getenv("API_PROTOCOL"); p != "" && !strings.EqualFold(p, "https") {
		named = append(named, "http://"+host)
	}
	if x := a.tokenElsewhere(named); x != "" {
		return false, x
	}
	// Only a first word that isn't a glab command can be an alias, so a built-in doesn't start glab.
	if len(args) > 0 && !slices.Contains(glabBuiltins, args[0]) && a.acct.glabAliases == nil {
		out, ok := runOutOK("glab", "alias", "list")
		if a.acct.glabAliases, ok = parseGlabAliases(out, ok); !ok {
			a.acct.glabWhy = "gitsby can't read glab's aliases"
			return false, ""
		}
	}
	if a.acct.glabWhy = glabRunWhy(args, a.acct.glabAliases, a.acct.credHost, 0); a.acct.glabWhy != "" {
		return false, ""
	}
	if !hostTokenEnv("glab", "GITLAB_TOKEN", "GITLAB_HOST") {
		return false, ""
	}
	// The pinned scheme beats a per-host api_protocol of http in glab's config.
	grantFor("glab", "GITLAB_API_HOST="+host, "API_PROTOCOL=https")
	return true, ""
}

// glabBuiltins are glab 1.53's top-level commands and their other names, cobra's hidden completion ones included. glab looks up an alias only for a first word it doesn't find here, and [dgpzg] checks the list against real glab.
var glabBuiltins = []string{"alias", "api", "auth", "changelog", "check-update", "update", "ci", "pipe", "pipeline", "cluster", "completion", "config", "conf", "duo", "help", "incident", "issue", "job", "label", "mr", "release", "repo", "project", "schedule", "sched", "skd", "snippet", "ssh-key", "stack", "stacks", "token", "user", "variable", "var", "version", "v", "__complete", "__completeNoDesc"}

// glabGroupNames are cobra's other names for the glabBuiltins groups whose own name is looked up here.
var glabGroupNames = map[string]string{"project": "repo", "pipe": "ci", "pipeline": "ci"}

// glabGroup is the name glab 1.53 gives the group a command word names, or the word itself.
func glabGroup(word string) string {
	if group, ok := glabGroupNames[word]; ok {
		return group
	}
	return word
}

// glabAliasUnread is the value parseGlabAliases stores for an alias whose value spreads over more than one line, or for a name listed twice with 2 values. glabRunWhy refuses the token for it.
const glabAliasUnread = "!"

// parseGlabAliases reads the output of 'glab alias list', one 'name<TAB>value' a line. A line that starts with a blank continues the value above it, as in a YAML block. False when the list failed or has a line it can't read, and then no alias gets the token.
func parseGlabAliases(out string, listed bool) (map[string]string, bool) {
	if !listed {
		return nil, false
	}
	aliases := map[string]string{}
	last := ""
	for line := range strings.Lines(out) {
		line = strings.TrimRight(line, "\r\n")
		switch name, value, ok := strings.Cut(line, "\t"); {
		case line == "":
		case line[0] == ' ' || line[0] == '\t':
			if last == "" {
				return nil, false
			}
			aliases[last] = glabAliasUnread
		case !ok:
			return nil, false
		default:
			if had, twice := aliases[name]; twice && had != value {
				value = glabAliasUnread
			}
			aliases[name], last = value, name
		}
	}
	return aliases, true
}

// glabRunWhy returns why glab mustn't get the token for args, or "" when it may. Args are refused when they name another host or run a glabReplyHosts command, start with an alias that does as glab 1.53 expands it, or start with a word glab has no command or alias for, which only makes glab fail. glab expands only the first word, one level. A shell alias runs its text through sh, so the text goes through shellLines as a gh one's does. Each glab line there is read the same way, up to 8 deep, since that glab expands its own first word again (2026121520333401).
func glabRunWhy(args []string, aliases map[string]string, host string, depth int) string {
	if why := glabLineWhy(args, host, depth); why != "" {
		return why
	}
	if len(args) == 0 || slices.Contains(glabBuiltins, args[0]) {
		return ""
	}
	name := args[0]
	text, ok := aliases[name]
	switch {
	case !ok && strings.HasPrefix(name, "-"):
		return ""
	case !ok:
		return "glab has no command " + printable(name)
	case text == glabAliasUnread:
		return "gitsby can't read the glab alias " + printable(name)
	case !strings.HasPrefix(text, "!"):
		run := expandAliasOnce(text, args[1:])
		if run == nil {
			return "gitsby can't read the glab alias " + printable(name)
		}
		if why := glabLineWhy(run, host, depth); why != "" {
			return why + ", through the glab alias " + printable(name)
		}
		return ""
	case depth == 8:
		return "a glab shell alias runs too many others to read"
	}
	through := ", through the glab shell alias " + printable(name)
	lines, envHosts, odd := shellLines(text[1:], args[1:], glabShell)
	if odd != "" {
		return "gitsby can't follow " + odd + " in the glab shell alias " + printable(name)
	}
	if x := hostElsewhere(envHosts, host); x != "" {
		return "glab is pointed at " + printable(x) + through
	}
	for _, line := range lines {
		if why := glabRunWhy(line, aliases, host, depth+1); why != "" {
			return why + through
		}
	}
	return ""
}

// glabLineWhy returns why glab mustn't get the token for one glab line, after any alias is expanded: the line names another host, changes glab's aliases inside a shell alias, runs a glabReplyHosts command, or asks glab api for a path GitLab can redirect to another host.
func glabLineWhy(args []string, host string, depth int) string {
	if x := hostElsewhere(glabNamedHosts(args), host); x != "" {
		return "glab is pointed at " + printable(x)
	}
	if why := glabAliasChangeWhy(args, depth); why != "" {
		return why
	}
	at := glabCommandWords(args)
	if len(at) == 2 {
		if why := glabReplyHosts[glabGroup(args[at[0]])+" "+args[at[1]]]; why != "" {
			return why
		}
	}
	if len(at) > 0 && args[at[0]] == "api" {
		return glabAPIRedirectWhy(args[at[0]+1:])
	}
	return ""
}

// glabReplyHosts lists glab 1.53's commands that fetch a URL named in the host's reply, or follow the host's redirect to another host, with the token set whatever host that is. Go keeps glab's Private-Token header on a redirect, so a link on the account's own host can still pass the token on to another host, and checking the links first doesn't help. glab gets no token for these, as gh doesn't for ghStateHosts (2026121613311401). GitLab redirects an artifact download to object storage when it keeps artifacts there. Keyed by the group's own name. 'push' is artifact's other name (2026121615153544).
var glabReplyHosts = map[string]string{
	"release download": "glab release download fetches each asset from the host its link names",
	"ci artifact":      glabArtifactWhy,
	"ci push":          glabArtifactWhy,
	"job artifact":     glabArtifactWhy,
	"job push":         glabArtifactWhy,
}

const glabArtifactWhy = "glab's artifact download keeps the token through GitLab's redirect to where it stores artifacts"

// glabAPIRedirectRoutes are the path words of GitLab's routes that can answer with a redirect to another host: a release link's permanent URL, which goes where the link points, and files GitLab may keep in object storage. Any word of glab api's args counts, flags and fields too, so too many means no token, except a package's own JSON paths (2026121615153544).
var glabAPIRedirectRoutes = []string{"artifacts", "avatar", "download", "downloads", "gitlab-lfs", "packages", "uploads"}

// glabAPIRedirectWhy is why glab api mustn't get the token for rest, the words after api, since it keeps the token through a redirect: a path word in glabAPIRedirectRoutes, or 'raw' with lfs asked for or on a web route ('/-/'), where GitLab sends a Git LFS file from object storage.
func glabAPIRedirectWhy(rest []string) string {
	raw, mayLFS := false, false
	for _, x := range rest {
		low := strings.ReplaceAll(strings.ToLower(x), "%2f", "/")
		mayLFS = mayLFS || strings.Contains(low, "lfs")
		path, query := low, ""
		if i := strings.IndexAny(low, "?#"); i >= 0 {
			path, query = low[:i], low[i:]
		}
		segs := strings.FieldsFunc(path, func(r rune) bool { return r == '/' })
		words := slices.Concat(segs, strings.FieldsFunc(query, func(r rune) bool { return r == '?' || r == '#' || r == '&' }))
		for i, w := range words {
			// 'packages' last in the path or before a package id is JSON. Package files are only under a format word, such as packages/npm.
			if w == "packages" && i < len(segs) && (i+1 == len(segs) || strings.Trim(segs[i+1], "0123456789") == "") {
				continue
			}
			if slices.Contains(glabAPIRedirectRoutes, w) {
				return "glab api keeps the token through a redirect, and GitLab can redirect its '" + w + "' paths to another host"
			}
			raw = raw || w == "raw"
			mayLFS = mayLFS || w == "-"
		}
	}
	if raw && mayLFS {
		return "glab api keeps the token through a redirect, and GitLab can redirect its 'raw' paths for a Git LFS file to another host"
	}
	return ""
}

// glabAliasChangeWhy is why a glab line in a shell alias, depth above 0, can't be followed when it changes glab's aliases, since the lines after it would run ones gitsby didn't read. Asked of a line as written and after a plain alias's expansion (2026121612194946).
func glabAliasChangeWhy(args []string, depth int) string {
	if at := glabCommandWords(args); depth > 0 && len(at) == 2 && args[at[0]] == "alias" && args[at[1]] != "list" {
		return "gitsby can't follow 'glab alias " + printable(args[at[1]]) + "'"
	}
	return ""
}

// tokenElsewhere is the first of hosts that isn't the one this run's token is for, or nothing. A plain http URL's host, which glabURLHost marks, never is. Every hand-over to a tool that sends its token wherever it's pointed asks this first.
func (a *app) tokenElsewhere(hosts []string) string { return hostElsewhere(hosts, a.acct.credHost) }

// hostElsewhere is tokenElsewhere for a token for tokenHost.
func hostElsewhere(hosts []string, tokenHost string) string {
	for _, x := range hosts {
		if strings.HasPrefix(x, "http://") || !sameService(x, tokenHost) {
			return x
		}
	}
	return ""
}

// sameService is the one host check for tokens: a token goes only to the host that
// issued it. A URL, a trailing slash, 'www.' and the ssh. endpoint all count as the
// host itself. The helper account apply writes does the same in sh, since git runs
// it without us.
func sameService(host, tokenHost string) bool {
	return host != "" && glabHostName(host) == glabHostName(tokenHost)
}

// glabNamedHosts is every host a glab command line names: --hostname, a -R that starts with a host, a URL anywhere (api takes one as the endpoint, issue view takes one as the issue), and a repo command's 'host/group/name'. glab reads a dotted first part as a host only when it knows that host, which we can't see, so it always counts here. Too many means no token, never a token sent astray.
func glabNamedHosts(args []string) []string {
	group := ""
	if at := glabCommandWords(args); len(at) > 0 {
		group = glabGroup(args[at[0]])
	}
	var hosts []string
	for i := 0; i < len(args); i++ {
		x := args[i]
		name, val, hasVal := x, x, false
		if strings.HasPrefix(x, "--") {
			if n, v, ok := strings.Cut(x, "="); ok {
				name, val, hasVal = n, v, true
			}
		} else if len(x) > 2 && (strings.HasPrefix(x, "-R") || strings.HasPrefix(x, "-h")) {
			name, val, hasVal = x[:2], strings.TrimPrefix(x[2:], "="), true
		} else if len(x) > 2 && x[0] == '-' {
			// glab's pflag reads '-dR x' as -d and '-R x' too, and '-sh x' as -s and '-h x' in the auth commands, where -h isn't --help (2026120915392201).
			for _, f := range shortFlags(x, func(n string) bool { return n == "-R" || n == "-h" && group == "auth" }) {
				if f.name == "-R" || f.name == "-h" {
					name, val, hasVal = f.name, f.val, f.hasVal
				}
			}
		}
		hostFlag := name == "--hostname" || name == "-h"
		repoFlag := name == "--repo" || name == "-R"
		if (hostFlag || repoFlag) && !hasVal {
			if i+1 == len(args) {
				break
			}
			i++
			val = args[i]
		}
		h := ""
		switch {
		case hostFlag:
			h = val
		case repoFlag:
			h = glabRepoHost(val)
		case group == "repo" && !strings.HasPrefix(x, "-"):
			h = glabRepoHost(val)
		default:
			h = glabURLHost(val)
		}
		// An empty one would read as no other host, and hide the ones after it.
		if h != "" {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

// glabCommandWords is where the first 2 command words sit in glab args, past any flag before them, as glab 1.53's cobra finds them: its top level's bools are --help, --version and -v (2026120720544548).
func glabCommandWords(args []string) []int {
	return cobraCommandWords(args, "--help", "--version", "-v")
}

// ghNamedHosts is every host a gh command line names, as gh 2.96 reads one: --hostname, and -h in the auth commands; a 3-part -R '[HOST/]OWNER/REPO', whose first part is a host whatever it looks like; a URL anywhere; and a word where ghRepoPlaces says the command takes a repo, read as gh reads one there, dotted or not. A command with no row keeps the older rule: a bare word counts with a dot in its first of 3 parts, under 'repo' and in a command gh 2.96 doesn't have, such as an extension, and not in gh's other commands, which take no repo there. The command words are where gh finds them, past any flag before them (2026120718074386). args are the ones gh runs, an alias expanded (2026120818224971).
func ghNamedHosts(args []string) []string {
	at := ghCommandWords(args)
	var words []string
	for _, i := range at {
		words = append(words, args[i])
	}
	place, hasRow := ghRepoPlaces[ghCommandKey(words)]
	bare := ghRepoHost
	switch {
	case hasRow && place.colon:
		bare = ghCloneHost
	case hasRow:
	case !ghBuiltin(words) || firstOr(words) == "repo":
		bare = glabRepoHost
	default:
		bare = nil
	}
	// The second word is a subcommand only under a group gh has. Elsewhere it's the command's first argument, such as api's endpoint or an extension's first word.
	if _, isGroup := ghBuiltins[ghGroup(firstOr(words))]; len(at) == 2 && !hasRow && (!isGroup || !ghBuiltin(words)) {
		at = at[:1]
	}
	// A word gh takes as a folder, as with skill install's --from-local, isn't read as a repo (2026120915011212).
	if place.localFlag != "" {
		if local, odd := ghFlagOn(args, at, place.localFlag, place.valueFlags); local && !odd {
			bare = nil
		}
	}
	var hosts []string
	add := func(h string) {
		if h != "" && !slices.Contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	hostFlag := func(name string) bool { return name == "--hostname" || name == "-h" }
	repoFlag := func(name string) bool {
		return name == "--repo" || name == "-R" || slices.Contains(place.repoFlags, name)
	}
	takesValue := func(name string) bool {
		return hostFlag(name) || repoFlag(name) || slices.Contains(place.valueFlags, name)
	}
	// Past a group's first letter, a letter takes a value as the command's ghShortValues row says, so '-tRevert docs/a/b' is a title. An h is --hostname only in the auth commands. Elsewhere it's --help, or repo create's --homepage, so a word such as '-lpriority:high' doesn't name host 'igh'.
	auth := ghGroup(firstOr(words)) == "auth"
	shorts, known := ghShortValues[ghCommandKey(words[:len(at)])]
	groupTakes := func(name string) bool {
		if known {
			return name == "-R" || strings.Contains(shorts, name[1:])
		}
		return takesValue(name) && (name != "-h" || auth)
	}
	dash, pos := false, 0
	for i := 0; i < len(args); i++ {
		x := args[i]
		if slices.Contains(at, i) {
			continue
		}
		if !dash && x == "--" {
			dash = true
			continue
		}
		if dash || !strings.HasPrefix(x, "-") || x == "-" {
			// An empty word isn't counted, so it can't move a repo after it out of the first place.
			if x != "" {
				pos++
			}
			h := glabURLHost(x)
			if h == "" && bare != nil && (!place.firstOnly || pos == 1) {
				h = bare(x)
			}
			add(h)
			continue
		}
		var flags []ghFlag
		switch {
		case strings.HasPrefix(x, "--"):
			name, val, hasVal := cutFlag(x)
			flags = []ghFlag{{name, val, hasVal}}
		case len(x) == 2:
			flags = []ghFlag{{name: x}}
		default:
			// The first letter takes the rest as its value, as before, since a flag gh has that isn't in the row may, and then the group as pflag reads it.
			flags = append([]ghFlag{{x[:2], strings.TrimPrefix(x[2:], "="), true}}, shortFlags(x, groupTakes)...)
		}
		takes, joined := takesValue, len(x) > 2 && !strings.HasPrefix(x, "--")
		if joined {
			takes = groupTakes
		}
		for k, f := range flags {
			if !f.hasVal && takes(f.name) {
				if i+1 == len(args) {
					break
				}
				i++
				f.val, f.hasVal = args[i], true
				// With no ghShortValues row, the letters before it might take a value gh has, so the next word might be a bare one.
				if joined && !known && bare != nil && !place.firstOnly {
					add(bare(f.val))
				}
			}
			switch {
			case !f.hasVal:
			case hostFlag(f.name) && (k == 0 || !joined || f.name != "-h" || auth):
				add(f.val)
			case repoFlag(f.name):
				add(ghRepoHost(f.val))
			default:
				add(glabURLHost(f.val))
			}
		}
	}
	return hosts
}

// ghFlag is one flag a gh or glab word gives, with its value when it has one.
type ghFlag struct {
	name, val string
	hasVal    bool
}

// shortFlags is the flags a word starting with one dash gives, as pflag 1.0 reads a group of them for gh and glab: each letter is a flag, a bool unless takesValue says it takes a value, and that one takes the rest of the word, or the next word when nothing's left, which comes back with no value. A letter with '=' and more after it takes what follows the '=', bool or not. So '-dR x' is -d and '-R x', and '-sh x' is -s and '-h x' (2026120915392201).
func shortFlags(x string, takesValue func(name string) bool) []ghFlag {
	var flags []ghFlag
	for i := 1; i < len(x); i++ {
		name, rest := "-"+x[i:i+1], x[i+1:]
		switch {
		case len(rest) > 1 && rest[0] == '=':
			return append(flags, ghFlag{name, rest[1:], true})
		case !takesValue(name):
			flags = append(flags, ghFlag{name: name})
		case rest != "":
			return append(flags, ghFlag{name, rest, true})
		default:
			return append(flags, ghFlag{name: name})
		}
	}
	return flags
}

// ghFlagOn is whether bool flag name is on in args, as pflag reads it: the last one given wins, and '--x=false' is off. The command words at are skipped, a value flag's next word is its value, and nothing past a '--' is read. odd is whether the last value given isn't a bool, which gh refuses.
func ghFlagOn(args []string, at []int, name string, valueFlags []string) (on, odd bool) {
	for i := 0; i < len(args); i++ {
		x := args[i]
		if x == "--" {
			break
		}
		if slices.Contains(at, i) {
			continue
		}
		n, val, hasVal := cutFlag(x)
		switch {
		case n == name && hasVal:
			b, err := strconv.ParseBool(val)
			on, odd = b, err != nil
		case n == name:
			on, odd = true, false
		case !hasVal && slices.Contains(valueFlags, n):
			i++
		}
	}
	return on, odd
}

// ghShellAliasHosts is every host raw gh's args name where gh can't expand them, as for a shell alias: each word, and each flag's value in '--x=value', '-xvalue' and '-x=value', read as gh reads a repo, both as repo clone does and as its other commands do, since what the alias runs may take any of them as one (2026120818224971, 2026120915011263). With no flag table, a joined short flag group such as '-cpHOST/a/b' reads with its letters on the front of the host, so it's refused. Then whatever ghNamedHosts reads, such as --hostname.
func ghShellAliasHosts(args []string) []string {
	hosts := ghShellWordHosts(args)
	// An unquoted $* or $1 in the alias splits a word again on blanks, so 'x intranet:a/b' runs as 2 words (2026120918121559).
	var split []string
	for _, x := range args {
		split = append(split, strings.FieldsFunc(x, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' })...)
	}
	if !slices.Equal(split, args) {
		hosts = append(hosts, ghShellWordHosts(split)...)
	}
	return hosts
}

// ghShellWordHosts does what ghShellAliasHosts does for the words as given, different than the split ones.
func ghShellWordHosts(args []string) []string {
	var hosts []string
	dash := false
	for _, x := range args {
		val := ""
		switch {
		case !dash && x == "--":
			dash = true
			continue
		case dash || !strings.HasPrefix(x, "-") || x == "-":
			val = x
		case strings.HasPrefix(x, "--"):
			_, val, _ = cutFlag(x)
		case len(x) > 2:
			val = strings.TrimPrefix(x[2:], "=")
		}
		// Both reads: repo clone's net/url one, and every other command's split on '/', which takes 'host:8443/a/b' with its port and 'host/a/b%zz:x' as host/owner/repo (2026120915011263).
		for _, h := range []string{ghCloneHost(val), ghRepoHost(val)} {
			if h != "" {
				hosts = append(hosts, h)
			}
		}
	}
	return append(hosts, ghNamedHosts(args)...)
}

// cutFlag splits '--name=value'.
func cutFlag(x string) (name, val string, hasVal bool) {
	if n, v, ok := strings.Cut(x, "="); ok {
		return n, v, true
	}
	return x, "", false
}

// firstOr is the first of words, or nothing.
func firstOr(words []string) string {
	if len(words) == 0 {
		return ""
	}
	return words[0]
}

// ghCommandKey is command words as the gh tables key them: the group under its own name, then the subcommand.
func ghCommandKey(words []string) string {
	if len(words) == 0 {
		return ""
	}
	return strings.Join(append([]string{ghGroup(words[0])}, words[1:]...), " ")
}

// ghBuiltin is whether gh 2.96 has the command words name, as ghBuiltins lists them. A group ghBuiltins gives no subcommands for counts whatever follows it.
func ghBuiltin(words []string) bool {
	if len(words) == 0 || !slices.Contains(ghBuiltins[""], words[0]) {
		return false
	}
	subs, isGroup := ghBuiltins[ghGroup(words[0])]
	return !isGroup || len(words) < 2 || slices.Contains(subs, words[1])
}

// ghRepoPlace is where one of gh 2.96's commands takes a repo, read from gh's source: its callers of ghrepo.FromFullName, FromURL and git.ParseURL on what was typed. A word gh takes as a folder or a file isn't read. design.md's table of where raw gh reads a host has a row for each, and [dgc86] runs each against real gh where gh asks that host first.
type ghRepoPlace struct {
	firstOnly  bool     // only the first bare word is a repo: after it come repo clone's folder and git's flags, or a skill's name
	colon      bool     // a word with a colon is a URL, so 'host:owner/repo' names a host, as repo clone reads it
	repoFlags  []string // flags whose value gh takes as a repo
	valueFlags []string // the command's other flags that take a value, so the value isn't counted as a bare word
	localFlag  string   // a bool flag that makes gh take the bare words as folders, so none is read
}

// ghRepoPlaces are gh 2.96's commands that take a repo in a bare word or a flag of their own, keyed by group and subcommand, with cobra's other names for them. -R, --repo and --hostname count in every command. Only the rows with firstOnly need every flag that takes a value, since one left out there moves the repo past the first place; elsewhere it costs no more than a value read as a repo.
var ghRepoPlaces = map[string]ghRepoPlace{
	"repo clone":        {firstOnly: true, colon: true, valueFlags: []string{"-u", "--upstream-remote-name"}},
	"repo create":       ghRepoCreate,
	"repo new":          ghRepoCreate,
	"repo fork":         {valueFlags: []string{"--remote-name", "--org", "--fork-name"}},
	"repo sync":         {repoFlags: []string{"-s", "--source"}, valueFlags: []string{"-b", "--branch"}},
	"repo view":         {valueFlags: []string{"-b", "--branch", "--json", "-q", "--jq", "-t", "--template"}},
	"repo edit":         {valueFlags: []string{"-d", "--description", "--homepage", "--default-branch", "--visibility", "--squash-merge-commit-message", "--add-topic", "--remove-topic"}},
	"repo set-default":  {},
	"repo archive":      {},
	"repo unarchive":    {},
	"repo delete":       {},
	"repo credits":      {},
	"repo garden":       {},
	"issue transfer":    {},
	"issue develop":     {repoFlags: []string{"--branch-repo", "-i", "--issue-repo"}, valueFlags: []string{"-b", "--base", "-n", "--name"}},
	"label clone":       {},
	"extension install": {valueFlags: []string{"--pin"}},
	"skill install":     ghSkillInstall,
	"skill add":         ghSkillInstall,
	"skill preview":     {firstOnly: true},
	"skill show":        {firstOnly: true},
}

var (
	ghRepoCreate   = ghRepoPlace{repoFlags: []string{"-p", "--template"}, valueFlags: []string{"-d", "--description", "--homepage", "-t", "--team", "-g", "--gitignore", "-l", "--license", "-s", "--source", "-r", "--remote"}}
	ghSkillInstall = ghRepoPlace{firstOnly: true, valueFlags: []string{"--agent", "--scope", "--pin", "--dir"}, localFlag: "--from-local"}
)

// ghStateRow is one of gh 2.96's commands that asks a host it reads from its own files rather than from the command line, so raw gh can't tell where the token would go.
type ghStateRow struct {
	why         string   // what raw gh says in its "not acting as the account" line
	ghTokenOnly bool     // only when the token goes in GH_TOKEN: skills reach only github.com and *.ghe.com, where gh never reads GH_ENTERPRISE_TOKEN
	onFlag      string   // a bool flag the row needs on, or nothing for always
	mayFollow   bool     // a skill install: onFlag, or a terminal gh can ask on, and no --from-local
	valueFlags  []string // the command's flags that take a value, so their next word isn't read as a flag
}

// ghStateHosts are gh 2.96's commands that ask a host from gh's own files or the repo's remotes: an extension's manifest.yml or git origin, an installed skill's SKILL.md, a published skill's upstream, or the remote skill publish picks. gh sends the env token to any host its rule covers, whatever GH_HOST says, so gh gets no token for them (2026120915011280). design.md's second table under the credentials table has a row for each.
var ghStateHosts = map[string]ghStateRow{
	"extension upgrade": {why: "gh extension upgrade asks the host each extension came from"},
	// With --force, gh upgrades an installed extension of the same name, whatever owner the repo names, from the host in that extension's manifest.
	"extension install": {why: "gh extension install --force upgrades an installed extension from the host it came from", onFlag: "--force", valueFlags: []string{"--pin"}},
	"skill update":      {why: "gh skill update asks the host each skill came from", ghTokenOnly: true},
	"skill install":     ghSkillFollow,
	"skill add":         ghSkillFollow,
	// gh takes the first remote on github.com or a *.ghe.com host, upstream first, so GH_HOST's remote rule never sees it (2026120916290111).
	"skill publish": {why: "gh skill publish asks the host of the repo's first GitHub remote", ghTokenOnly: true},
}

var ghSkillFollow = ghStateRow{why: "gh skill install may follow a skill to the host it was first published on", ghTokenOnly: true, onFlag: "--upstream", mayFollow: true, valueFlags: ghSkillInstall.valueFlags}

// ghStateHost is why gh mustn't hold the token for args, from ghExtensionWhy or ghStateHosts, or nothing. args are the ones gh runs, an alias expanded. ghToken is whether the token goes in GH_TOKEN. canPrompt is whether gh can ask on a terminal, read only for a row that needs it.
func ghStateHost(args []string, ghToken bool, canPrompt func() bool) string {
	at := ghCommandWords(args)
	if why := ghExtensionWhy(args, at); why != "" {
		return why
	}
	if len(at) < 2 {
		return ""
	}
	row, ok := ghStateHosts[ghGroup(args[at[0]])+" "+args[at[1]]]
	if !ok || row.ghTokenOnly && !ghToken {
		return ""
	}
	if row.onFlag == "" {
		return row.why
	}
	// A value gh can't read as a bool counts as on for the row's flag, and as off for --from-local, on the side of no token.
	on, odd := ghFlagOn(args, at, row.onFlag, row.valueFlags)
	on = on || odd
	local := false
	if row.mayFollow {
		l, lodd := ghFlagOn(args, at, "--from-local", row.valueFlags)
		local = l && !lodd
	}
	if local || !on && (!row.mayFollow || !canPrompt()) {
		return ""
	}
	return row.why
}

// ghExtensionWhy is raw gh's reason when args run a gh extension, by a first command word gh 2.96 doesn't have or through extension exec, or the Copilot CLI through gh copilot, and "" otherwise. gh hands an extension its whole environment, the token included, and gitsby can't read what it runs, such as auth status (2026121009154056). A word that names no extension only makes gh fail, so it costs nothing.
func ghExtensionWhy(args []string, at []int) string {
	name := ""
	switch {
	case len(at) == 0:
		return ""
	case args[at[0]] == "copilot":
		// gh 2.96 runs the Copilot CLI, found on PATH or downloaded, with gh's whole environment, as it runs an extension (2026121520333402).
		return ghCopilotWhy
	case !slices.Contains(ghBuiltins[""], args[at[0]]):
		name = args[at[0]]
	case len(at) == 2 && ghGroup(args[at[0]]) == "extension" && args[at[1]] == "exec":
		if i := cobraNextWord(args, at, "--help"); i >= 0 {
			name = args[i]
		}
	default:
		return ""
	}
	if name == "" {
		return "gitsby can't read what a gh extension runs"
	}
	return "gitsby can't read what the gh extension " + printable(name) + " runs"
}

const ghCopilotWhy = "gh copilot hands its token to the Copilot CLI, which gitsby can't read"

// ghAuthWalkWhy is raw gh's reason when a gh it can't scope runs auth status, which checks every host in hosts.yml with the token it holds.
const ghAuthWalkWhy = "gh auth status checks every host gh is logged in to"

// ghShellStateHost is why gh mustn't hold the token for raw gh args that start with a shell alias, or nothing: what the alias runs includes a gh command that asks a host its command line doesn't name, auth status without --hostname on the account's host, or a ghStateHosts row (2026120915174535), or its text has a part ghShellLines can't follow, or parseGhAliases couldn't read it (2026120915392201). gitsby can't run the shell, so the alias's text is read by ghShellLines, and a gh alias one of its lines starts with is read the same way, 8 deep.
func ghShellStateHost(args []string, aliases map[string]string, host string, ghToken bool, canPrompt func() bool) string {
	return ghShellStateHostAt(args, aliases, host, ghToken, canPrompt, 0)
}

func ghShellStateHostAt(args []string, aliases map[string]string, host string, ghToken bool, canPrompt func() bool, depth int) string {
	if run := ghExpandAliases(args, aliases); run != nil {
		// A line's own command is known, so its flags read as that command's, as '-sh x' for auth token.
		if x := hostElsewhere(ghNamedHosts(run), host); x != "" {
			return "gh is pointed at " + printable(x)
		}
		if why := ghStateHost(run, ghToken, canPrompt); why != "" {
			return why
		}
		if !slices.Equal(ghScopeAuth(run, nil, host), run) {
			return ghAuthWalkWhy
		}
		return ""
	}
	if depth == 8 {
		return "a gh shell alias runs too many others to read"
	}
	isAlias := func(name string) bool { _, ok := aliases[name]; return ok }
	// Through the plain aliases in front of it, as gh expands them, to the shell one.
	for range 8 {
		name, rest, ok := ghAliasAt(args, isAlias)
		if !ok {
			return ""
		}
		text := aliases[name]
		if text == ghAliasUnread {
			return "gitsby can't read the gh shell alias " + name
		}
		if strings.HasPrefix(text, "!") {
			lines, envHosts, odd := ghShellLines(text[1:], rest)
			if odd != "" {
				return "gitsby can't follow " + odd + " in the gh shell alias " + name
			}
			if x := hostElsewhere(envHosts, host); x != "" {
				return "gh is pointed at " + printable(x) + ", through the gh shell alias " + name
			}
			for _, line := range lines {
				// A line that changes gh's aliases leaves the ones read for the lines after it stale. Read after gh's expansion, since a plain alias can run alias set too (2026121612194946).
				run := line
				if x := ghExpandAliases(line, aliases); x != nil {
					run = x
				}
				if at := ghCommandWords(run); len(at) == 2 && run[at[0]] == "alias" && run[at[1]] != "list" && run[at[1]] != "ls" {
					return "gitsby can't follow 'gh alias " + printable(run[at[1]]) + "' in the gh shell alias " + name
				}
				if why := ghShellStateHostAt(line, aliases, host, ghToken, canPrompt, depth+1); why != "" {
					return why + ", through the gh shell alias " + name
				}
			}
			return ""
		}
		if args = ghExpandAliases(args, map[string]string{name: text}); args == nil {
			return ""
		}
	}
	return "a gh alias runs too many others to read"
}

// ghShellCommands are the commands other than the tool itself that a gh or glab shell alias's text may run and keep the token: each takes no host, starts no gh or glab, and leaves nothing a later line reads. Kept small on purpose, since anything else gets no token (2026120915392201).
var ghShellCommands = []string{"cat", "cut", "echo", "grep", "head", "jq", "printf", "tail", "tr", "wc"}

// shellAssignRE is a NAME= that sh reads as an assignment ahead of a command.
var shellAssignRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// ghShellLines is each gh command line a shell alias's text runs, for ghShellStateHost, the hosts a GH_HOST= or GH_REPO= ahead of a command names, and the first part of the text it can't follow, or nothing. gh runs the text with sh, the alias's args after it, so $@, $* and $1 to $9 are those args, split and quoted as sh does. It reads only a few forms, and anything else is odd, so the alias gets no token: commands joined by ; & && || | and newlines, words with quotes, backslashes and those args, a redirect to a file, a # comment, a non-empty GH_HOST= or GH_REPO= ahead of a command, and as a command gh, by name or path, or one of ghShellCommands. Every line counts as run (2026120915392201).
func ghShellLines(text string, args []string) (lines [][]string, envHosts []string, odd string) {
	return shellLines(text, args, ghShell)
}

// shellTool tells shellLines whose shell alias it reads: the tool's name, and the assignments allowed ahead of a command, each with a func that returns the host its value names, or "" for none.
type shellTool struct {
	name    string
	assigns map[string]func(string) string
}

var ghShell = shellTool{"gh", map[string]func(string) string{"GH_HOST=": func(v string) string { return v }, "GH_REPO=": ghRepoHost}}

// glabShell takes the whole value of GITLAB_HOST= and GITLAB_API_HOST= as the host, so an http:// one counts as another host. glab 1.53's API_PROTOCOL=, or any other assignment, is odd (2026121520333401).
var glabShell = shellTool{"glab", map[string]func(string) string{"GITLAB_HOST=": func(v string) string { return v }, "GITLAB_API_HOST=": func(v string) string { return v }}}

// shellLines does what ghShellLines does, for tool's shell alias, gh's or glab's. Both tools run the text as 'sh -c <text> -- <args>'.
func shellLines(text string, args []string, tool shellTool) (lines [][]string, envHosts []string, odd string) {
	r := &shellRead{s: text, args: args}
	var cmd []string
	named := false
	endCmd := func() string {
		name := firstOr(cmd)
		run := cmd
		cmd, named = nil, false
		lower := strings.ToLower(name)
		switch {
		case len(run) == 0:
		case name == tool.name || strings.HasSuffix(name, "/"+tool.name) || lower == tool.name+".exe" || strings.HasSuffix(lower, "/"+tool.name+".exe"):
			lines = append(lines, run[1:])
		case !slices.Contains(ghShellCommands, name):
			return name
		}
		return ""
	}
	quote := func(x string) string { return "'" + printable(x) + "'" }
	for r.i < len(r.s) {
		c := r.s[r.i]
		switch {
		case c == ' ' || c == '\t':
			r.i++
		case strings.HasPrefix(r.s[r.i:], "\\\n"):
			r.i += 2
		case strings.IndexByte("\n;&|", c) >= 0:
			r.i++
			if x := endCmd(); x != "" {
				return nil, nil, quote(x)
			}
		case c == '#':
			for r.i < len(r.s) && r.s[r.i] != '\n' {
				r.i++
			}
		case c == '<' || c == '>':
			if x := r.redirect(); x != "" {
				return nil, nil, x
			}
		case !named && shellAssignRE.MatchString(r.s[r.i:]):
			name := shellAssignRE.FindString(r.s[r.i:])
			r.i += len(name)
			r.fields = nil
			if x := r.word(true); x != "" {
				return nil, nil, x
			}
			val := strings.Join(r.fields, "")
			hostOf, ok := tool.assigns[name]
			if val == "" || !ok {
				return nil, nil, quote(name)
			}
			if h := hostOf(val); h != "" {
				envHosts = append(envHosts, h)
			}
		default:
			start := r.i
			r.fields = nil
			if x := r.word(false); x != "" {
				return nil, nil, x
			}
			// Digits right ahead of < or > are the descriptor it opens.
			if r.i < len(r.s) && (r.s[r.i] == '<' || r.s[r.i] == '>') && strings.Trim(r.s[start:r.i], "0123456789") == "" {
				continue
			}
			named = true
			cmd = append(cmd, r.fields...)
		}
	}
	if x := endCmd(); x != "" {
		return nil, nil, quote(x)
	}
	return lines, envHosts, ""
}

// shellRead reads a gh or glab shell alias's text for shellLines, a word at a time.
type shellRead struct {
	s      string
	i      int
	args   []string
	fields []string        // the word's fields so far
	cur    strings.Builder // the field being read
	has    bool            // cur is a field, an empty one too, as after ""
}

func (r *shellRead) lit(x string) {
	r.cur.WriteString(x)
	r.has = true
}

func (r *shellRead) end() {
	if r.has {
		r.fields = append(r.fields, r.cur.String())
		r.cur.Reset()
		r.has = false
	}
}

func (r *shellRead) arg(n byte) string {
	if i := int(n - '1'); i < len(r.args) {
		return r.args[i]
	}
	return ""
}

// split adds what an unquoted $ gives, which sh splits on blanks. Globs in it aren't expanded, per 2026120918121559.
func (r *shellRead) split(x string) {
	blank := func(c rune) bool { return c == ' ' || c == '\t' || c == '\n' }
	if x == "" {
		return
	}
	if blank(rune(x[0])) {
		r.end()
	}
	for k, piece := range strings.FieldsFunc(x, blank) {
		if k > 0 {
			r.end()
		}
		r.lit(piece)
	}
	if blank(rune(x[len(x)-1])) {
		r.end()
	}
}

// param reads the $ at r.i: $1 to $9, $@ or $*, braced or not. Anything else, such as $HOME, $0, $# or $(, is odd.
func (r *shellRead) param() (kind byte, odd string) {
	rest := r.s[r.i+1:]
	switch {
	case rest != "" && strings.IndexByte("123456789@*", rest[0]) >= 0:
		r.i += 2
		return rest[0], ""
	case len(rest) >= 3 && rest[0] == '{' && rest[2] == '}' && strings.IndexByte("123456789@*", rest[1]) >= 0:
		r.i += 4
		return rest[1], ""
	}
	n := 1
	for n < len(rest) && n < 32 && (rest[n] == '_' || unicode.IsLetter(rune(rest[n])) || unicode.IsDigit(rune(rest[n]))) && (rest[0] == '_' || unicode.IsLetter(rune(rest[0]))) {
		n++
	}
	return 0, "'$" + printable(rest[:min(n, len(rest))]) + "'"
}

// word reads one word at r.i into r.fields, up to a blank or an operator. An assignment's value isn't split, as in sh.
func (r *shellRead) word(assign bool) (odd string) {
	for r.i < len(r.s) {
		c := r.s[r.i]
		switch {
		case strings.IndexByte(" \t\n;&|<>", c) >= 0:
			r.end()
			return ""
		case c == '\'':
			j := strings.IndexByte(r.s[r.i+1:], '\'')
			if j < 0 {
				return "an open quote"
			}
			r.lit(r.s[r.i+1 : r.i+1+j])
			r.i += j + 2
		case c == '"':
			if x := r.quoted(assign); x != "" {
				return x
			}
		case c == '\\':
			if r.i+1 == len(r.s) {
				return "a backslash at the end"
			}
			if r.s[r.i+1] != '\n' {
				r.lit(r.s[r.i+1 : r.i+2])
			}
			r.i += 2
		case c == '$':
			kind, x := r.param()
			switch {
			case x != "":
				return x
			case kind == '@' || kind == '*':
				if assign {
					r.lit(strings.Join(r.args, " "))
				} else {
					r.split(strings.Join(r.args, " "))
				}
			case assign:
				r.lit(r.arg(kind))
			default:
				r.split(r.arg(kind))
			}
		case c == '{' && shellPlaceholderRE.MatchString(r.s[r.i:]):
			// gh api's {owner} and the like, which neither dash nor bash expands, with no comma or .. inside.
			m := shellPlaceholderRE.FindString(r.s[r.i:])
			r.lit(m)
			r.i += len(m)
		case strings.IndexByte("`()*?[]{}~!", c) >= 0:
			return "'" + string(c) + "'"
		default:
			r.lit(r.s[r.i : r.i+1])
			r.i++
		}
	}
	r.end()
	return ""
}

// shellPlaceholderRE is a {name} in a word, which sh leaves as it is.
var shellPlaceholderRE = regexp.MustCompile(`^\{[A-Za-z_]+\}`)

// quoted reads the double-quoted part at r.i, where $ is still read and a backquote is odd. "$@" gives each arg as a field of its own, and nothing at all with no args.
func (r *shellRead) quoted(assign bool) (odd string) {
	r.i++
	onlyAt, sawAt := true, false
	for r.i < len(r.s) {
		c := r.s[r.i]
		switch {
		case c == '"':
			r.i++
			if !onlyAt || !sawAt {
				r.has = true
			}
			return ""
		case c == '\\' && r.i+1 < len(r.s) && strings.IndexByte("$`\"\\\n", r.s[r.i+1]) >= 0:
			if r.s[r.i+1] != '\n' {
				r.lit(r.s[r.i+1 : r.i+2])
			}
			onlyAt = false
			r.i += 2
		case c == '`':
			return "'`'"
		case c == '$':
			kind, x := r.param()
			switch {
			case x != "":
				return x
			case kind == '@' && !assign:
				sawAt = true
				for k, a := range r.args {
					if k > 0 {
						r.fields = append(r.fields, r.cur.String())
						r.cur.Reset()
					}
					r.lit(a)
				}
			case kind == '@' || kind == '*':
				onlyAt = false
				r.lit(strings.Join(r.args, " "))
			default:
				onlyAt = false
				r.lit(r.arg(kind))
			}
		default:
			onlyAt = false
			r.lit(r.s[r.i : r.i+1])
			r.i++
		}
	}
	return "an open quote"
}

// redirect reads the redirect at r.i, < > >> <> >| <& or >&, and the file or descriptor after it, which gh never reads. A here-document is odd, and so is a file under /dev/tcp or /dev/udp, which bash opens as a socket to the host it names (2026121520333404).
func (r *shellRead) redirect() (odd string) {
	if strings.HasPrefix(r.s[r.i:], "<<") {
		return "'<<'"
	}
	r.i++
	if r.i < len(r.s) && strings.IndexByte("<>&|", r.s[r.i]) >= 0 {
		r.i++
	}
	for r.i < len(r.s) && (r.s[r.i] == ' ' || r.s[r.i] == '\t') {
		r.i++
	}
	r.fields = nil
	if x := r.word(false); x != "" {
		return x
	}
	for _, f := range append(r.fields, strings.Join(r.fields, "")) {
		// bash matches the name as written. It's checked cleaned and lowercased too, since a refusal costs little.
		if p := strings.ToLower(path.Clean(f)); p == "/dev/tcp" || p == "/dev/udp" || strings.HasPrefix(p, "/dev/tcp/") || strings.HasPrefix(p, "/dev/udp/") {
			return "'" + printable(f) + "'"
		}
	}
	return ""
}

// ghCanPrompt is whether gh 2.96 can ask on a terminal, as its IOStreams.CanPrompt reads it: stdin and stdout are terminals, GH_FORCE_TTY counting for stdout, and GH_PROMPT_DISABLED isn't set. gh's 'prompt: disabled' setting isn't read, which costs only a refusal gh didn't need.
func ghCanPrompt() bool {
	return tty.IsTerminal(os.Stdin) && (tty.IsTerminal(os.Stdout) || os.Getenv("GH_FORCE_TTY") != "") && os.Getenv("GH_PROMPT_DISABLED") == ""
}

// ghRepoHost is the host in a repo as gh's ghrepo.FromFullName takes it: a URL, or the first of exactly 3 parts, dotted or not. Nothing for 'owner/repo'.
func ghRepoHost(repo string) string {
	if h := glabURLHost(repo); h != "" {
		return h
	}
	if parts := strings.Split(repo, "/"); len(parts) == 3 && parts[0] != "" {
		return parts[0]
	}
	return ""
}

// ghCloneHost is the host in repo clone's repository. gh reads a word with a colon there as its git.ParseURL does, 'ssh://' and the word with its first colon made a slash, and asks that host only when an owner and a repo follow, dotted or not: 'host:owner/repo', and the drive in 'C:/x/y' too, but not 'fix: thing' or 'priority:high' (checked with gh 2.96, 2026120915011263). gh leaves a word starting with a scheme alone, so 'https:acme/proj' names host 'https' here, a refusal gh didn't need. Else as ghRepoHost.
func ghCloneHost(repo string) string {
	if h := glabURLHost(repo); h != "" {
		return h
	}
	if !strings.Contains(repo, ":") || strings.Contains(repo, `\`) {
		return ghRepoHost(repo)
	}
	u, err := neturl.Parse("ssh://" + strings.Replace(repo, ":", "/", 1))
	if err != nil || u.Hostname() == "" {
		return ""
	}
	if parts := strings.SplitN(strings.Trim(u.Path, "/"), "/", 3); len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return ""
	}
	return u.Hostname()
}

// glabRepoHost is the host in a repo as glab takes it: a URL, or 'host/group/name'.
func glabRepoHost(repo string) string {
	if h := glabURLHost(repo); h != "" {
		return h
	}
	parts := strings.Split(repo, "/")
	if first := parts[0]; len(parts) >= 3 && strings.Contains(first, ".") && strings.Trim(first, ".") == first {
		return first
	}
	return ""
}

// glabURLRE: an argument that is a URL or 'user@host:path' from its first byte. Not a
// bare 'a:b', which a label such as 'priority:high' would be, nor an api field
// such as 'url=https://...', which is a value for the host to store.
var glabURLRE = regexp.MustCompile(`^(?:[A-Za-z][A-Za-z0-9+.-]*://|[A-Za-z0-9._-]+@[^:/\s]+:)`)

// glabURLHost is the server a URL names, for gh's and glab's host lists: the host, with the port where an https URL names one other than 443, since that can be another server, and with 'http://' ahead of it for plain http, which the token never goes over (2026120818224952).
func glabURLHost(s string) string {
	if !glabURLRE.MatchString(s) {
		return ""
	}
	host, _, _ := splitRemoteURL(s)
	scheme, rest, isURL := strings.Cut(s, "://")
	if host == "" || !isURL {
		return host
	}
	port := urlPort(rest)
	switch strings.ToLower(scheme) {
	case "https", "git+https":
		if port != "" && port != "443" {
			return net.JoinHostPort(host, port)
		}
	case "http":
		if port != "" {
			host = net.JoinHostPort(host, port)
		}
		return "http://" + host
	}
	return host
}

// urlPort is the port in what follows a URL's '://', cut where splitURLForm cuts the host, or nothing.
func urlPort(rest string) string {
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		rest = rest[:end]
	}
	rest = rest[strings.LastIndex(rest, "@")+1:]
	if bracket := strings.LastIndex(rest, "]"); bracket >= 0 {
		rest = rest[bracket+1:]
	}
	_, port, _ := strings.Cut(rest, ":")
	return port
}

// glabHostName is a host as glab compares them, so a URL, a trailing slash, 'www.'
// and the ssh. endpoint all match the account's host.
func glabHostName(host string) string {
	if strings.Contains(host, "://") {
		host, _, _ = splitRemoteURL(host)
	}
	return serviceHost(strings.TrimPrefix(noHTTPSPort(strings.ToLower(strings.TrimSuffix(host, "/"))), "www."))
}

// noHTTPSPort is host without the https port, ':443' or a bare ':', which git drops when it matches a helper's key but still sends in the host it asks about (2026120718074406). helperHost does the same in sh.
func noHTTPSPort(host string) string {
	if h, ok := strings.CutSuffix(host, ":443"); ok {
		return h
	}
	return strings.TrimSuffix(host, ":")
}

// glabScopeAuth pins 'glab auth status' to the account's host. Left alone it
// checks every host glab knows, gitlab.com included, with the one token we set.
// The command words are where glab finds them, so a flag before them doesn't hide the command, and a host flag may sit before them too.
func glabScopeAuth(args []string, host string) []string {
	at := glabCommandWords(args)
	if len(at) < 2 || args[at[0]] != "auth" || args[at[1]] != "status" {
		return args
	}
	for i, x := range args {
		if !slices.Contains(at, i) && (x == "-h" || x == "--hostname" || strings.HasPrefix(x, "--hostname=")) {
			return args
		}
	}
	return append(append([]string{}, args...), "--hostname", host)
}

// ghScopeAuth pins 'gh auth status' to the account's host, as glabScopeAuth does for glab. gh 2.96's auth status ignores GH_HOST and checks every host in hosts.yml with the token gh holds (2026120915011314). An alias is read through its expansion, and handed over expanded, which is what gh runs, so the host can't fill one of its $N. A shell alias that runs auth status gets no token instead (ghShellStateHost, 2026120915174535).
// The host goes before a '--', past which gh reads no flag, and otherwise last, so it wins over any host gh read before it.
func ghScopeAuth(args []string, aliases map[string]string, host string) []string {
	run := ghExpandAliases(args, aliases)
	at := ghCommandWords(run)
	if len(at) < 2 || run[at[0]] != "auth" || run[at[1]] != "status" {
		return args
	}
	// gh's pflag takes the last host flag, and an empty one as none, so it checks every host in hosts.yml then. A flag's value is the next word, '--' included.
	last, end := "", len(run)
	for i := 0; i < end; i++ {
		x := run[i]
		switch {
		case slices.Contains(at, i):
		case x == "--":
			end = i
		case x == "--hostname" || x == "-h":
			last = ""
			if i++; i < end {
				last = run[i]
			}
		case strings.HasPrefix(x, "--hostname="):
			last = strings.TrimPrefix(x, "--hostname=")
		case x == "--jq" || x == "--json" || x == "--template":
			i++
		case strings.HasPrefix(x, "-") && !strings.HasPrefix(x, "--"):
			// -a and -t are bools here, so '-th ""' is '-t -h ""' (2026120915392201).
			for _, f := range shortFlags(x, func(name string) bool { return name == "-h" }) {
				if f.name != "-h" {
					continue
				}
				last = f.val
				if !f.hasVal {
					if last = ""; i+1 < end {
						i++
						last = run[i]
					}
				}
			}
		}
	}
	// ghNamedHosts read every non-empty one, so it names the account's host, or gh got no token.
	if sameService(last, host) {
		return args
	}
	return slices.Concat(run[:end], []string{"--hostname", host}, run[end:])
}

// glabRemoteHost points glab at origin when origin is on the account host's ssh
// name (ssh.gitlab.gnome.org). glab takes a repo only from a remote whose host is
// GITLAB_HOST, so GITLAB_HOST names origin's host and GITLAB_API_HOST sends the API
// calls to the account's. 'pr' needs none of this, since it passes -R.
func (a *app) glabRemoteHost() {
	remote, host := a.originHost(), a.acct.credHost
	if strings.EqualFold(remote, host) || !strings.EqualFold(serviceHost(remote), host) {
		return
	}
	grantFor("glab", "GITLAB_HOST=https://"+remote, "GITLAB_API_HOST="+host)
}

// teaVersionRE reads 'tea --version', once ansiRE has taken the bold off the number.
var (
	teaVersionRE = regexp.MustCompile(`^Version:\s*v?(\d+)\.(\d+)`)
	ansiRE       = regexp.MustCompile(`\x1b\[[0-9;]*m`)
)

// teaReadsEnv: tea 0.11 was the first to take its login from GITEA_TOKEN and
// GITEA_INSTANCE_URL. A build that says 'development' counts as older, since
// that is what Debian's 0.9.2 says.
func teaReadsEnv(cli string) bool { return teaVersionReadsEnv(runOut(cli, "--version")) }

func teaVersionReadsEnv(text string) bool {
	m := teaVersionRE.FindStringSubmatch(ansiRE.ReplaceAllString(text, ""))
	if m == nil {
		return false
	}
	// Digits only, from the pattern; Atoi clamps on overflow, which still compares right.
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	return major > 0 || minor >= 11
}

// teaAsAccount points 'raw tea' at the account. A tea too old for the env login
// uses the first login it has for the host, the same one 'logins list' puts
// first, so only that one being somebody else is a problem. -q can't warn, so it
// refuses. Couldn't tell is not somebody else. Says whether it warned.
func (a *app) teaAsAccount(cli string) (bool, error) {
	// The caller's own env login, since the grant never sets ours here.
	callerEnvLogin := os.Getenv("GITEA_INSTANCE_URL") != ""
	gave := hostTokenEnv("tea", "GITEA_TOKEN", "GITEA_INSTANCE_URL")
	want := a.accountWho(a.acct.credHost)
	if want == "" || !a.accountDecidedSomething() || (!gave && callerEnvLogin) || (gave && teaReadsEnv(cli)) {
		return false, nil
	}
	got, failure := a.hostLogin(cli, a.acct.credHost)
	if failure != "" || got == "" || sameLogin(got, want) {
		return false, nil
	}
	why := "This tea is older than 0.11 and ignores the account's token."
	fix := noteLines("Fix", "Update tea, or run it anyway with --any-identity.")
	if !gave {
		why = "The account has no token for " + a.acct.credHost + "."
		fix = noteLines("Fix", "Point the account at a file holding a "+a.acct.credHost+" token, or run it anyway with --any-identity:",
			"  "+pasteLine(runtime.GOOS, meName+" account set", a.acct.name)+" tokenfile <file>")
	}
	if a.opt.quiet {
		return false, refusalBlock("tea would act as '"+printable(got)+"', its own login for "+a.acct.credHost+", not as '"+printable(want)+"'.", [][]string{noteLines("Why", why), fix}, nil)
	}
	a.out.warn("WARNING: tea acts as '" + got + "', its own login for " + a.acct.credHost + ", not as '" + want + "'.")
	a.out.notes(append(noteLines("Why", why), fix...))
	return true, nil
}

// hostURL is the canonical URL for 'owner/name' on a host, in one of the two
// transports. The github.com-only version of this is what made 'repo url' - which
// only ever rewrites text - refuse to work on any other host.
func hostURL(host, target, proto string) string {
	if host == "" || target == "" {
		return ""
	}
	if proto == "ssh" {
		return "git@" + host + ":" + target + ".git"
	}
	return "https://" + host + "/" + target + ".git"
}

// githubURL: the canonical github.com URL, for the commands that are about GitHub
// specifically rather than about whatever host this repo happens to use.
func githubURL(target, proto string) string { return hostURL("github.com", target, proto) }

// hostTool is which CLI, if any, speaks the API of the host origin lives on.
// Having none is not a failure in itself - it only becomes one for a command that
// needed it, which is where the message explaining it belongs.
type hostTool int

const (
	toolNone hostTool = iota
	toolGh
	toolTea
	toolGlab
)

// isGitLabHost says whether glab is the right tool for host: gitlab.com, any name
// that starts with a 'gitlab' label (gitlab.gnome.org), or GITLAB_HOST, which is how
// glab itself is pointed at a self-hosted instance. A leading 'ssh.' is not part of
// the name.
func isGitLabHost(host string) bool {
	host = serviceHost(host)
	if host == "" {
		return false
	}
	if strings.HasPrefix(strings.ToLower(host), "gitlab.") {
		return true
	}
	env := os.Getenv("GITLAB_HOST")
	env = strings.TrimPrefix(strings.TrimPrefix(env, "https://"), "http://")
	return env != "" && strings.EqualFold(host, strings.TrimSuffix(env, "/"))
}

// glabRepoArg is the repo path glab is told with -R, taken from origin's URL. Its own
// lookup matches remote host names to GITLAB_HOST, which fails for a remote on
// ssh.<host>, and reads a nested group's path wrong.
func (a *app) glabRepoArg() string {
	_, path, _ := splitRemoteURL(a.originURL())
	return strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/"), ".git")
}

// hostToolFor picks the CLI for a host: gh for GitHub and nothing else, tea for any
// other host that has it installed.
func (a *app) hostToolFor(host string) (hostTool, string) {
	switch {
	case isGitHubHost(host):
		if inPath("gh") {
			return toolGh, "gh"
		}
	case isGitLabHost(host):
		if inPath("glab") {
			return toolGlab, "glab"
		}
	case host != "":
		if tea := a.teaCommand(); tea != "" {
			return toolTea, tea
		}
	}
	return toolNone, ""
}

// originTool is the same question about this repo, which is what every caller
// actually wants to know.
func (a *app) originTool() (hostTool, string) { return a.hostToolFor(a.originHost()) }

// hostCLIHint names the tool a host needs and how to get it pointed at one, for
// the refusal that has to explain itself. Kept beside the picker so the two cannot
// drift into recommending different things.
func (a *app) hostCLIHint() string {
	if isGitHubHost(a.originHost()) {
		return "Install gh (https://cli.github.com) and run 'gh auth login'."
	}
	if isGitLabHost(a.originHost()) {
		return "Install glab (https://gitlab.com/gitlab-org/cli) and run 'glab auth login'."
	}
	return "Install Gitea's CLI (https://gitea.com/gitea/tea) and run 'tea login add'." +
		" Some distributions install it as 'tea-cli'; either name is found."
}

// hostAnswer is what tea said about a host: the login it has, or why it could
// not be asked. Both empty means it was asked and has none there.
type hostAnswer struct {
	user    string
	failure string
}

// hostLogin names the account tea has for a host, or nothing, plus tea's reason when it
// failed. From the login list, since 'tea whoami' gives the default login and exits 0
// with none.
func (a *app) hostLogin(cli, host string) (user, failure string) {
	answer := a.host.login.get(func() hostAnswer {
		if cli == "" || host == "" {
			return hostAnswer{}
		}
		list := toolCmd(cli, "logins", "list", "--output", "tsv")
		var errText bytes.Buffer
		list.Stderr = &errText
		out, err := list.Output()
		if err != nil {
			for _, line := range splitLines(errText.String()) {
				if line = strings.TrimSpace(line); line != "" {
					return hostAnswer{failure: line}
				}
			}
			return hostAnswer{failure: err.Error()}
		}
		for _, record := range parseTeaTable(strings.TrimRight(string(out), "\r\n")) {
			if strings.EqualFold(parseRemote(record["url"], a.sshArgv).host, host) {
				return hostAnswer{user: record["user"]}
			}
		}
		return hostAnswer{}
	})
	return answer.user, answer.failure
}
