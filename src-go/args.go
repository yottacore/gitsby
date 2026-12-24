// Argument parsing. Options are lowercased first, then the dashes stripped, so no 2
// entry points take different spellings. Nothing here touches the repo.

// Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
// Licensed under The MIT License (MIT). Full text at:
//	https://mit-license.org/
// SPDX-License-Identifier: MIT

package main

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

func defaultOptions() options {
	return options{fetch: true, visibility: "private"}
}

// optSpec is one of gitsby's own options. parseArgs and scanPassthrough both read
// optSpecs, so they can't take different ones. An option with cmds is refused on any
// other command rather than dropped. Without cmds it means something everywhere, or
// asks for nothing a command could fail to do, like --no-fetch where nothing fetches.
type optSpec struct {
	shown     string   // as messages print it
	spellings []string // lowercased, dashes stripped
	value     bool     // takes a value, joined by '=' or as the next argument
	cmds      []string // the commands that read it, as typed
	set       func(o *options, v string)
}

// stagedCmds commit before they move, so --staged has something to narrow.
var stagedCmds = []string{"pullcom", "sync", "br create", "br hotfix", "br switch", "br merge", "pr create", "release"}

var optSpecs = []optSpec{
	{shown: "-q", spellings: []string{"q", "quiet", "y", "yes"}, set: func(o *options, _ string) { o.quiet = true }},
	{shown: "--no-fetch", spellings: []string{"no-fetch", "nofetch"}, set: func(o *options, _ string) { o.fetch = false }},
	{shown: "--any-identity", spellings: []string{"any-identity", "anyidentity"}, set: func(o *options, _ string) { o.anyIdentity = true }},
	{shown: "--config", spellings: []string{"config"}, value: true, set: func(o *options, v string) { o.configFile, o.configGiven = v, true }},
	{shown: "--public", spellings: []string{"public"}, cmds: []string{"repo create"}, set: func(o *options, _ string) { o.visibility, o.sawPublic = "public", true }},
	{shown: "--private", spellings: []string{"private"}, cmds: []string{"repo create"}, set: func(o *options, _ string) { o.visibility, o.sawPrivate = "private", true }},
	{shown: "--direct", spellings: []string{"direct"}, cmds: []string{"sync", "br switch"}, set: func(o *options, _ string) { o.direct = true }},
	{shown: "--staged", spellings: []string{"staged"}, cmds: stagedCmds, set: func(o *options, _ string) { o.staged = true }},
	// The commands that commit, which is the --staged list plus the 2 that publish a
	// directory.
	{shown: "-m", spellings: []string{"m", "message", "msg"}, value: true, cmds: append(slices.Clone(stagedCmds), "repo create", "repo connect"),
		set: func(o *options, v string) { o.message, o.messages = v, append(o.messages, v) }},
}

// lookupOption finds the option a lowercased, dash-stripped argument names, and
// whether its value was joined on with '='.
func lookupOption(t string) (spec *optSpec, joined bool) {
	for i := range optSpecs {
		for _, s := range optSpecs[i].spellings {
			if t == s {
				return &optSpecs[i], false
			}
			if optSpecs[i].value && strings.HasPrefix(t, s+"=") {
				return &optSpecs[i], true
			}
		}
	}
	return nil, false
}

func (o *options) apply(spec *optSpec, v string) {
	spec.set(o, v)
	if o.typed == nil {
		o.typed = map[string]bool{}
	}
	o.typed[spec.shown] = true
}

// checkOptionsUsed refuses an option typed for a command that doesn't read it.
// Dropping it would make a typo look like it did what was meant, and for --staged it
// would sweep in the edits it was typed to keep out. 'cmd' is as typed, such as
// "br create" or "raw".
func checkOptionsUsed(cmd string, opt options) error {
	for _, spec := range optSpecs {
		if spec.cmds == nil || !opt.typed[spec.shown] || slices.Contains(spec.cmds, cmd) {
			continue
		}
		return usagef("%s works with %s.", spec.shown, andList(spec.cmds))
	}
	// Checked after the loop, so -m on a command that takes none gets that answer.
	// git joins repeated -m as paragraphs, but here each one is a whole message or
	// title, so all but the last would be dropped.
	if n := len(opt.messages); n > 1 {
		what := "commit message"
		if cmd == "pr create" {
			what = "title"
		}
		quoted := make([]string, n)
		for i, m := range opt.messages {
			quoted[i] = "'" + m + "'"
		}
		return usagef("-m given %d times: %s. Give one %s.", n, andList(quoted), what)
	}
	return nil
}

// andList joins words as a sentence does: "a, b and c".
func andList(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

// typedName is the command as a person types it, for messages and the option check.
func typedName(cmd command) string {
	if cmd.name == "pr" && (cmd.arg == "create" || cmd.arg == "ok") {
		return "pr " + cmd.arg
	}
	return strings.Replace(cmd.name, "-", " ", 1)
}

var switchRegex = regexp.MustCompile(`^--?[^ -]`)

func optName(arg string) string { return strings.TrimLeft(strings.ToLower(arg), "-") }

// afterEq is the value of a joined option, from the argument as typed - the normalized copy is for matching only, a file name or message keeps its case.
func afterEq(arg string) string { return arg[strings.Index(arg, "=")+1:] }

type argKind int

const (
	argWord    argKind = iota // a command or one of its arguments
	argTaken                  // an option, with its value where it takes one
	argPart                   // an option still waiting for its value, or the '--' that ends them
	argUnknown                // an option that isn't in the table
)

// argReader reads the command line a word at a time, for each of the walks over it.
type argReader struct {
	pending *optSpec
	typed   string // the last option as typed
	endOpts bool
}

// read says what arg is. A value already waited for wins over the option test: '-m -Wall added' is a commit message.
func (r *argReader) read(arg string) (kind argKind, spec *optSpec, value string) {
	switch {
	case r.pending != nil:
		spec, r.pending = r.pending, nil
		return argTaken, spec, arg
	case arg == "--" && !r.endOpts:
		r.endOpts = true
		return argPart, nil, ""
	case r.endOpts || !switchRegex.MatchString(arg):
		return argWord, nil, ""
	}
	r.typed = arg
	spec, joined := lookupOption(optName(arg))
	switch {
	case spec == nil:
		return argUnknown, nil, ""
	case spec.value && !joined:
		r.pending = spec
		return argPart, nil, ""
	}
	return argTaken, spec, afterEq(arg)
}

// parseArgs fills the option and positional state. 'info' is help, version, about or donate, from any position. -v is no option here, so it can't make a mutating command a no-op.
func parseArgs(argv []string) (opt options, cmd command, info string, err error) {
	opt = defaultOptions()
	cmd = command{mutating: true}
	slots := []*string{&cmd.name, &cmd.arg, &cmd.arg2, &cmd.arg3, &cmd.arg4}
	positional := 0
	var r argReader
	for _, arg := range argv {
		kind, spec, value := r.read(arg)
		switch kind {
		case argTaken:
			opt.apply(spec, value)
		case argUnknown:
			switch t := optName(arg); t {
			case "h", "help":
				return opt, cmd, "help", nil
			case "version", "ver":
				return opt, cmd, "version", nil
			case "about", "donate":
				return opt, cmd, t, nil
			case "offline":
				// Old spelling of --no-fetch, and a lie: it never stopped a push.
				return opt, cmd, "", usagef("There is no --offline option. Offline is a state gitsby finds by trying, not one you declare; use --no-fetch to skip the pre-command fetch (pushes still go out).")
			}
			return opt, cmd, "", usagef("Unexpected option in this context: '%s'.", arg)
		case argWord:
			positional++
			if positional > len(slots) {
				return opt, cmd, "", usagef("Too many positional arguments: %d, for max of %d. If that was a message or title, quote it.", positional, len(slots))
			}
			*slots[positional-1] = arg
		}
	}
	if r.pending != nil {
		return opt, cmd, "", usagef("%s needs a value.", r.typed)
	}
	return opt, cmd, "", nil
}

// twoMessages refuses a typed message beside -m, since one of the 2 would be dropped.
func twoMessages(what, typed, flag string) error {
	return usagef("Two %ss given: '%s', and -m '%s'. Give one.", what, typed, flag)
}

// nounOf is the noun a word names, by its own name or its other spelling, or "" for any other word.
func nounOf(word string) string {
	switch word = strings.ToLower(word); word {
	case "repository":
		return "repo"
	case "branch":
		return "br"
	case "acct":
		return "account"
	case "repo", "br", "account", "pr":
		return word
	}
	return ""
}

// collapseCommand folds '<noun> <verb>' to one internal token and shifts the positionals down, so everything downstream deals with a single flat name. No real command has a hyphen, so rejecting one keeps the tokens untypeable.
func collapseCommand(cmd command) (command, error) {
	cmd.name = strings.ToLower(cmd.name)
	if strings.Contains(cmd.name, "-") {
		return cmd, usagef("Unknown command '%s'. Run '%s' with no arguments for a list.", cmd.name, meName)
	}
	// The one prefix ladder in the tool, since this is the command typed all day. Don't spread it. 'update' is the 2.1.0 name; 'pull' is safe, since the bare pull is gone.
	switch cmd.name {
	case "update", "pull", "pullc", "pullco", "pullcom", "pullcomm", "pullcommi", "pullcommit":
		cmd.name = "pullcom"
	// 'identity' is the name this command was born with, and 'who' is the question shortened. Both permanent: a spelling that ever worked has to keep working.
	case "who", "identity":
		cmd.name = "whoami"
	}
	shift := true
	switch nounOf(cmd.name) {
	case "repo":
		switch strings.ToLower(cmd.arg) {
		case "clone":
			cmd.name = "repo-clone"
		case "create", "new":
			cmd.name = "repo-create"
		case "connect":
			cmd.name = "repo-connect"
		case "url":
			cmd.name = "repo-url"
		case "":
			return cmd, nounRefusal("repo")
		default:
			return cmd, usagef("Unknown 'repo' subcommand '%s'. One of: clone, create, connect, url.", cmd.arg)
		}
	case "pr":
		// The flat name stays 'pr', since the rest reads the verb from pr.sub. Only the word is settled here, so nothing after this has to read its other spellings, and an unknown one is refused the way the other nouns' are.
		shift = false
		switch sub := strings.ToLower(cmd.arg); {
		case sub == "" || sub == "list":
			cmd.arg = ""
		case sub == "create" || sub == "new":
			cmd.arg = "create"
		case sub == "ok":
			cmd.arg = "ok"
		case prNumRE.MatchString(sub):
		default:
			return cmd, usagef("Unknown 'pr' subcommand '%s'. One of: list, create, ok, or a pull request number.", cmd.arg)
		}
	case "account":
		switch strings.ToLower(cmd.arg) {
		case "", "list", "show":
			cmd.name = "account-list"
		case "apply":
			cmd.name = "account-apply"
		case "set":
			cmd.name = "account-set"
		case "unset":
			cmd.name = "account-unset"
		default:
			return cmd, usagef("Unknown 'account' subcommand '%s'. One of: list, set, unset, apply.", cmd.arg)
		}
	case "br":
		switch strings.ToLower(cmd.arg) {
		case "", "list":
			cmd.name = "br-list"
		case "create", "new":
			cmd.name = "br-create"
		case "hotfix":
			cmd.name = "br-hotfix"
		case "switch", "go":
			cmd.name = "br-switch"
		case "merge", "land":
			cmd.name = "br-merge"
		case "prune", "clean":
			cmd.name = "br-prune"
		default:
			return cmd, usagef("Unknown 'br' subcommand '%s'. One of: list, create, hotfix, switch, merge, prune.", cmd.arg)
		}
	default:
		shift = false
	}
	if shift {
		cmd.arg, cmd.arg2, cmd.arg3, cmd.arg4 = cmd.arg2, cmd.arg3, cmd.arg4, ""
	}
	return cmd, nil
}

// sortCommand validates each command's argument shape and settles whether it mutates. Trailing arguments are rejected everywhere, so silently ignoring one anywhere would make a typo look like it did what you meant.
func sortCommand(cmd command, opt *options) (command, error) {
	switch cmd.name {
	case "status", "whoami", "br-list", "account-list", "account-apply", "br-prune":
		cmd.mutating = cmd.name == "account-apply" || cmd.name == "br-prune"
		// The first that isn't empty, or an unset variable ahead of a typo hides it.
		if extra := cmp.Or(cmd.arg, cmd.arg2, cmd.arg3, cmd.arg4); extra != "" {
			why := ""
			if cmd.name == "br-prune" {
				why = "; it prunes every branch already merged"
			}
			return cmd, usagef("'%s %s' takes no arguments (got '%s')%s.", meName, typedName(cmd), extra, why)
		}
	case "account-set":
		// Three words exactly. A missing value would otherwise read as a request to set the key empty, which is a different thing from what anybody typed.
		if cmd.arg == "" || cmd.arg2 == "" || cmd.arg3 == "" {
			return cmd, accountSetUsage()
		}
		// Returns here rather than falling through: this is the one command whose third positional is a value it wants, and the tail below rejects one.
		return cmd, nil
	case "account-unset":
		if cmd.arg == "" || cmd.arg2 == "" {
			return cmd, accountUnsetUsage()
		}
		// A value typed after the key reads like a request to remove only that one,
		// and this removes them all, so it is refused rather than dropped.
		if cmd.arg3 != "" {
			return cmd, usagef("'%s account unset' takes an account and a key, and removes every '%s' line in that block (got '%s' too).", meName, cmd.arg2, cmd.arg3)
		}
		return cmd, nil
	case "pr":
		switch cmd.arg {
		case "create":
			if cmd.arg3 != "" {
				return cmd, usagef("Unexpected extra argument '%s'; quote your title.", cmd.arg3)
			}
			if opt.message != "" && cmd.arg2 != "" {
				return cmd, twoMessages("title", cmd.arg2, opt.message)
			}
		case "ok":
		default:
			// A number, or nothing. Either way there is no third word.
			cmd.mutating = false
			if cmd.arg2 != "" {
				return cmd, usagef("Unexpected extra argument '%s'.", cmd.arg2)
			}
		}
	case "pullcom", "sync", "br-merge":
		if opt.message != "" && cmd.arg != "" {
			return cmd, twoMessages("commit message", cmd.arg, opt.message)
		}
		if opt.message == "" {
			opt.message = cmd.arg
		}
		if cmd.arg2 != "" {
			return cmd, usagef("Unexpected extra argument '%s'; quote your commit message.", cmd.arg2)
		}
	case "repo-clone": // the only one with a second argument of its own (the target directory)
	case "br-create", "br-hotfix", "br-switch", "release", "repo-create", "repo-connect", "upgrade":
		if cmd.arg2 != "" {
			return cmd, usagef("Unexpected extra argument '%s'.", cmd.arg2)
		}
		// After '--' the target can start with a dash. The account lookup and the probe
		// both hand it to git or gh, which would take it as an option, so it goes here,
		// ahead of all of them.
		switch {
		case !strings.HasPrefix(cmd.arg, "-"):
		case cmd.name == "repo-create":
			return cmd, usagef("'%s' starts with a dash, and a GitHub 'owner/name' can't, so gh would read it as an option.", cmd.arg)
		case cmd.name == "repo-connect":
			return cmd, usagef("'%s' starts with a dash, so git would read it as an option rather than a remote. A folder by that name can be given as ./%s.", cmd.arg, cmd.arg)
		}
	case "repo-url":
		// Bare is the read-only "what is it now"; naming a transport is what makes
		// it mutate.
		if cmd.arg2 != "" {
			return cmd, usagef("Unexpected extra argument '%s'.", cmd.arg2)
		}
		if cmd.arg == "" {
			cmd.mutating = false
		}
	default:
		return cmd, usagef("Unknown command '%s'. Run '%s' with no arguments for a list.", cmd.name, meName)
	}
	if cmd.arg4 != "" {
		return cmd, usagef("Unexpected extra argument '%s'.", cmd.arg4)
	}
	if cmd.arg3 != "" {
		return cmd, usagef("Unexpected extra argument '%s'.", cmd.arg3)
	}
	return cmd, nil
}

// scanPassthrough spots 'raw <tool>' ahead of the main parser, since past the tool name the arguments are the tool's. -h and -v fall through to the main parser.
func scanPassthrough(argv []string, opt *options) (string, []string, error) {
	var r argReader
	for i, arg := range argv {
		kind, spec, value := r.read(arg)
		switch {
		case kind == argTaken:
			opt.apply(spec, value)
		case kind == argPart:
		case kind == argWord && strings.EqualFold(arg, "raw"):
			return rawCall(argv[i+1:], *opt)
		default:
			return "", nil, nil
		}
	}
	return "", nil, nil
}

// rawCall splits what follows 'raw' into the tool and its arguments. No tool and no error leaves 'raw --help' to the main parser.
func rawCall(words []string, opt options) (string, []string, error) {
	if len(words) == 0 {
		return "", nil, usageOf("raw").refuse("")
	}
	tool := words[0]
	if strings.HasPrefix(tool, "-") {
		if t := optName(tool); t == "h" || t == "help" {
			return "", nil, nil
		}
		// Past the tool name every option is the tool's, so one typed here is ours arriving too late - not a subcommand nobody has heard of.
		return "", nil, usageOf("raw").refuse("'" + tool + "' is an option, and " + meName + "'s own options come before 'raw'.")
	}
	if !isRawTool(tool) {
		return "", nil, usagef("Unknown 'raw' subcommand '%s'. One of: %s.", tool, strings.Join(rawTools, ", "))
	}
	if err := checkOptionsUsed("raw", opt); err != nil {
		return "", nil, err
	}
	return tool, words[1:], nil
}

// rawTools are what 'raw' fronts: git, the git host CLIs, and the front ends that run git underneath. gitui is missing on purpose - it goes through libgit2, which never reads the GIT_CONFIG_* the account is applied through.
var rawTools = []string{"git", "gh", "tea", "glab", "lazygit", "tig"}

// Debian names tea 'tea-cli'.
func isRawTool(name string) bool { return slices.Contains(rawTools, name) || name == "tea-cli" }
