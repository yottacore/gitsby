<!-- markdownlint-disable MD007 -- Unordered list indentation -->
<!-- markdownlint-disable MD010 -- No hard tabs -->
<!-- markdownlint-disable MD033 -- No inline html -->
<!-- markdownlint-disable MD055 -- Table pipe style [Expected: leading_and_trailing; Actual: leading_only; Missing trailing pipe] -->
<!-- markdownlint-disable MD041 -- First line in a file should be a top-level heading -->
# Design

Design, requirements, and direction. The active bug and feature task list lives in [backlog.md](backlog.md).

This is a decision log, not a specification. Each entry says what was decided and - where it matters - what was rejected and why, so a later reader can tell a considered choice from an accident. Entries are revised in place when the thinking changes rather than appended to, so what is here is what is currently true.

## Table of contents

<!-- TOC -->

- [Table of contents](#table-of-contents)
- [Goals and non-goals](#goals-and-non-goals)
- [Assumptions](#assumptions)
- [Project structure](#project-structure)
	- [Folder structure](#folder-structure)
	- [Logical code structure](#logical-code-structure)
	- [Execution flow](#execution-flow)
- [Direction decisions](#direction-decisions)
	- [Old accounts file lines](#old-accounts-file-lines)
- [Branching model](#branching-model)
	- [How the common models compare](#how-the-common-models-compare)
	- [Which model this is](#which-model-this-is)
	- [Why not GitHub Flow](#why-not-github-flow)
	- [The GitFlow author's caveat](#the-gitflow-authors-caveat)
	- [Hotfix branches](#hotfix-branches)
	- [Enforcement](#enforcement)
	- [Repos that have no dev branch](#repos-that-have-no-dev-branch)
- [Architecture](#architecture)
	- [Software stack](#software-stack)
	- [UI](#ui)
		- [Output sweep](#output-sweep)
	- [Testing](#testing)
		- [Edits carried over the pipeline's pull](#edits-carried-over-the-pipelines-pull)
	- [Demo](#demo)
	- [Release policy](#release-policy)
	- [Automating a release](#automating-a-release)
- [Copyright and license](#copyright-and-license)

<!-- /TOC -->

## Goals and non-goals

The non-goals do more work than the goals. Most of what makes gitsby small is a decision not to do something, and those decisions were previously scattered across three sections and another document.

Goals, in priority order:

1. **Bulletproof.** No command may risk losing work - yours or anyone else's. Every one is idempotent, tolerant of a previous run having been interrupted, and safe to run at any time.
2. **Unsurprising.** Every mutating command shows the repo state, then the exact git it will run, then asks. Nothing happens that was not read first.
3. **Useful.** In that order: a useful command that can surprise you is not worth having.

Non-goals, each one deliberate:

- **Covering all of git.** Roughly 90% of git's complexity serves about 10% of the cases. Partial staging, rebase surgery, conflict resolution, multiple remotes: those belong to raw `git`, and gitsby stays out of the way for them rather than growing a worse version of each.
	- `--staged` doesn't go against this. Gitsby still stages nothing itself. With the flag it only stops `git add --all` from undoing a `git add` that was already made.

- **Being a git replacement.** Gitsby, `git`, `gh`, Lazygit and Tig are meant to be intermixed on the same repo, in any order. Anything that would make gitsby the only safe tool for a repo is off the table.

- **Keeping state.** No database, no metadata, no dotfile in the repo. Everything is asked of git and `gh` at the moment it is needed, so stopping mid-project leaves nothing to undo, and no state of ours can disagree with the repo.
	- There's one small exception, and only with the update check turned on. The time of the last check is written to a file in the user's cache folder. That file doesn't say anything about any repo, and deleting it only means that the next check comes sooner.

- **Policing another tool's configuration.** Gitsby names who you are about to act as; it does not validate `gh`'s setup, rewrite your `~/.ssh/config`, or refuse a command because another tool is configured unusually.

- **Guessing.** Where an answer cannot be established, the display says "unknown" and the command either proceeds or refuses by name. A name that is merely likely is worse than none, because it gets believed.

- **Requiring configuration.** A machine with nothing set up must behave exactly as it did before any of this existed. Every account feature degrades to silence.

- **Running anywhere but where the binary runs.** One static binary, no runtime, no interpreter, nothing installed alongside it - which is also why there is no plugin system and no scripting surface beyond `raw`.

## Assumptions

- Any repo gitsby touches may also be touched by raw `git`, `gh`, or an IDE - before, during, and after. Nothing gitsby does can be allowed to confuse those tools.

- Repo state is never assumed. Every command re-checks what it needs at the moment it needs it, because the last command may have been interrupted, or someone else may have moved the remote.

- The awkward cases (partial staging, multiple remotes, rebases, conflict surgery) belong to raw `git`. Gitsby covers the common path and stays out of the way for the rest.

## Project structure

### Folder structure

- `src-go/` - the implementation. Package `main`, one file per concern.

- `legacy/` - the Bash and PowerShell builds, frozen at v2.1.0, and the installers of that era. Reference only; a hotfix to 2.x branches from the tag, not from here.

- `cicd/` - the local pipeline, its config, and the test, fuzz and comparison suites. Everything the demo gif is built from lives together under `cicd/utility/demo/`.

- `project/` - this file, the backlog, and the UI and UX style guide.

- `assets/` - the logo and the demo shown at the top of the README.

- `reference/` - notes kept for lookup, not published as project docs.

- Root - the two installers, the license, and the public docs.

### Logical code structure

The command flow, in order:

1. Parse arguments, and collapse a noun and its verb (including the unpublished spellings) into one command name.

2. Refuse anything unworkable up front: unknown commands, bad branch names, a version that is already tagged, no terminal to confirm on.

3. Fetch, so everything displayed afterward is current.

4. Show the repo state, then the exact commands about to run, then ask.

5. Run them, each one state-checked at the moment it runs.

6. Show the state again.

The Bash and PowerShell files were ports of each other, and were kept in step for as long as they were the implementation. Both are frozen at v2.1.0; the Go build is the only one that moves - see "Direction decisions" below. The suites run against it alone, and the comparison suite is what keeps its answers matching the frozen ones.

### Execution flow

- Every mutating command is preview-then-confirm. `-q`/`-y` skips the prompt; nothing skips the state checks.

- The preview is a static recipe per command, with `*` marking steps that only happen if the repo state calls for them. It has to match what the command actually does, including where the command branches on state.

- An option a command doesn't read is refused, and the refusal names the commands that take it. Dropping it would make a typo look like it did what was meant. Decided 2026-11-10.
	- `-q`, `--no-fetch`, `--any-identity` and `--config` are taken by every command. Each means something everywhere, or asks for nothing a command could fail to do, like `--no-fetch` where nothing fetches. v2.1.0 took `-NoFetch` ahead of `raw`, and still does here.
	- Both parsers read one table of options, so the options ahead of `raw` can't drift from the rest.

- No command shells out through `eval`. Arguments are passed as arrays, so a message or branch name is never re-parsed.

- Every program gitsby runs, git included, is found by one lookup that passes over any PATH entry that is gitsby itself. A link named `gh` to gitsby would otherwise start gitsby with gh's arguments. With nothing else on PATH, the command refuses with "Not found in path" and names that entry. The program still sees its own name as argv[0]. On Windows it passes over a `.bat` or `.cmd` file the same way, and names it in that refusal too. Windows runs a batch file through cmd, which reads the arguments again by its own rules, so an `&` in a branch name would run what follows it, and no quoting is safe for every argument. A program named by its path is refused when it is a batch file, for the same reason.
	- Started under the name of a tool `raw` runs, gitsby refuses and points to `gitsby raw <name>`. Acting as that tool would be one more way in, and nothing needs it. Any other name still runs, since the release files are named like `gitsby-linux-amd64`.

- Any command named inside an error message, or in the built-in help, has to be one the parser still accepts. The help is the only documentation most people read, so it drifting is a defect, not a typo.
	- `--help` after a command, or `help` before one, prints only that command: its Syntax block, what it does, and the options it takes. It comes from the same table as the help screen's list and the Syntax refusals, so the 3 can't disagree. A noun alone gets the noun's block, and anything unknown the whole screen. Decided 2026-11-10.

- A recursive or forced removal may only target a path the running script itself created, and has to be able to prove it.
	- In practice that means the path came straight from `mktemp` and nothing else ever assigns it.
	- Where a path arrives from outside - an argument, an environment variable - proof means a marker the script wrote when it built the directory. Absent marker, absent removal.
	- Every such removal is written so an unset variable stops it rather than widening it, because the failure mode of getting this wrong is not recoverable.
	- The one product-side temp path is the throwaway git dir the publish preview uses. It is removed on the exit path, so an interrupt cannot strand it.

## Direction decisions

- The host decides the tool, and the tool is reached for only once the host is known to be one it serves.
	- Gitsby began as a GitHub program and reached for `gh` whenever it wanted anything from a remote. Most of what it does is Git, and Git does not care whose server it is - so among these options, it was decided that everything answerable with Git alone must work on any host with no host-specific client installed.
	- Where `origin` points is established first, from the remote URL, with any `ssh_config` alias resolved. `gh` serves `github.com` and whatever `GH_HOST` names, so Enterprise stays on the `gh` path; `glab` serves gitlab.com, any host named `gitlab.*`, and whatever `GITLAB_HOST` names. `tea` serves Gitea and Forgejo. A leading `ssh.` on the host is dropped when matching an account or choosing a tool. Some distributions install tea as `tea-cli`, and both spellings are looked for.
	- A remote whose host cannot be named - a local path, or a URL shape not parsed - is deliberately *not* a refusal. "We could not tell" and "it is definitely not GitHub" are different answers, and only one of them is gitsby's to assert; such a remote falls through to `gh` exactly as before. This follows the rule already standing for remote owners.
	- `repo create` and `repo connect owner/name` stay GitHub-only. They are about GitHub specifically rather than about whichever host a repository happens to use.

- The identity gate asks about the host in question, not about GitHub.
	- Two accounts disagreeing about who you are is the same outward-facing mistake wherever it happens, so a write through any host's CLI is compared against the key Git pushes with, and the message names the tool that would have acted rather than always saying `gh`.
	- The push-side check reads the account's login on the host being pushed to. `ghaccount` is a GitHub login and answers for GitHub alone; `user` answers anywhere. Keyed on `ghaccount` alone the gate silently stopped guarding every non-GitHub account.
	- An account naming no login on this host makes no claim, so there is nothing to compare - and that is deliberately not read as a match. Unknown stays unknown on both sides: a `tea` with no login configured, like an unreachable `gh`, has said nothing about who you are, and refusing on that would refuse every unconfigured machine.

- Every run says which build it came from.
	- A version alone does not identify a build: between two releases there are dozens, and the one someone is reporting on is usually not a tagged one. So each build carries a build number - minutes from the start of 2000, Crockford base32, five characters until 2063 - printed next to the version, as `gitsby v2.1.0 build dbrk8`.
	- Crockford's alphabet leaves out I, L, O and U, so a build number read aloud or retyped comes back as the one it was.
	- It is derived from the commit's own date, not from the clock at build time. A clock-derived number would change on every rebuild, which would mean nobody, including us, could rebuild a published binary to its published checksum - the same property `-buildvcs=false` exists to protect. As a consequence the release cross-builds twice: once in phase 1 as a compile gate, and again in phase 3 from the tagged commit, which is where the uploaded bytes come from.
	- A hand-run `go build` stamps nothing and reports no build number at all, rather than one invented from the clock. A number that moves every minute would say the opposite of what a build number means.
	- A build between releases also shows the commit's date, as `build dbrk8 (2026-10-23)`, since nobody can read a date off a build number. It's the local date of whoever runs it, worked out at run time from the same commit time, so rebuilds still match. A release is a version that is a tag's own. Anything git describe adds past a tag, a bare hash, and 0.0.0 aren't.
	- Output starts with the build line so a bug report carries it without being asked. Not under `-q`, the unattended mode, and never on `raw`, which exists to hand a tool's output back unchanged. `--version` and the help screen already printed a version line and gained the build number there instead of a second line saying the same thing.

- An account's credentials are only credentials where that account banks.
	- Accounts gained `host` (defaulting to `github.com`, which is what every config written before the key existed meant) and `user`. If an account's host is not the host `origin` is on, nothing is applied and the identity block names both hosts.
	- A run holds one token grant: a host and its token. None of it goes into gitsby's own environment, which every child inherits. Each child gets only its part: git, and the tools that run git, get gitsby's own variable, which only the helper gitsby sets reads. `gh`, `glab` and `tea` each get their own variable in their own environment. `gh` or `glab` variables in git's environment went on to any other host through the helpers `gh auth setup-git` and glab write.
	- A git that `gh`, `glab` or `tea` starts keeps the tool's variable, and gh 2.96 and glab 1.53 answer their helpers for any host with it. So that way the tool's environment also gets an empty `credential.helper` ahead of gitsby's own helper, which drops every helper from the config files and the caller's environment. git reads a caller's `-c` pairs, in `GIT_CONFIG_PARAMETERS`, after all of those, so both go there again when a git above gitsby passed any (2026120317325559). A helper the tool passes with `-c` is read after it, and gh's names its host on a clone. gh 2.96's fetch, pull and push pass its helper with no host, as `!"<GH_PATH>" auth git-credential`, read after that clear. So for gh's commands that start such a git, such as `repo sync` and `pr checkout`, `GH_PATH` names gitsby, which answers `auth git-credential get` only for https and the grant's host, as its own helper does. gh's own helper refuses all but https too (2026120419500452). gh also starts `GH_PATH` as `send-telemetry`, which gitsby hands on to gh. Not for `auth`, whose `setup-git` writes `GH_PATH` into the git config, nor an extension or a shell alias, which run it as gh (2026120317325583). So a fetch a shell alias or an extension starts gets gh's own helper, which answers any host with an Enterprise token (2026120718074579). `GH_PATH` goes in only while gh holds the grant's token. Pointed at another host, or under an account that isn't on GitHub, gh acts as its own login, and its helper answers as under plain gh (2026120718074366). gitsby finds gh's command words as cobra does in gh 2.96: a flag before one takes the next word as its value, so `pr -b x checkout` is `pr checkout` (2026120718074386). A gh alias for one of those commands, such as gh's default `co` for `pr checkout`, gets it too: when `raw gh`'s first command word isn't one of gh's own, gitsby reads `gh alias list` and expands the alias as gh does. An alias nested under any gh group gh takes one under is looked for, `repo autolink` and the like included, but only for a word that isn't one of that group's own, so a built-in command costs no extra start of gh (2026120419332699, 2026120915011246). glab and tea pass none. The cost: under `raw gh`, `raw glab` and `raw tea`, a submodule on a second host that needs a login asks for one. `repo clone` and `raw git clone` keep your helpers (2026120313540420).
	- A non-GitHub token never goes in `GH_TOKEN`: `gh` reads that one, and would try it on a host it isn't for.
	- A GitHub token goes where `gh` reads it for that host: `GH_TOKEN` for github.com and a `*.ghe.com` tenant, `GH_ENTERPRISE_TOKEN` for an Enterprise Server host that `GH_HOST` names, since `gh` never reads `GH_TOKEN` there. The credential helper reads gitsby's own variable on every host, so git gets the token even when `gh` doesn't.
	- `gh` and `glab` send their token to any host they're pointed at, so neither gets one while its command line or environment names another host. Every hand-over asks one host check, and the helper `account apply` writes makes the same check in sh, against the host its fragment names. The suite walks every path that hands out a token, pointed at another host. Both tools' command words are read as cobra reads them, past a flag and its value, so `glab --page 2 repo clone gitlab.com/a/b` names gitlab.com (2026120718074386, 2026120720544548). Whenever either gets the token, it's pinned to the account's host, gh with `GH_HOST` and glab with `GITLAB_API_HOST`, since with no `GH_HOST` gh takes the only host in its hosts.yml as its default. Both tools' `auth status` checks every host it knows, so it gets `--hostname` too, read through a gh alias as gh expands it. A gh shell alias whose text runs it gets no token, since `--hostname` can't go in there (2026120915011314, 2026120915011296, 2026120915174535). Short flags joined in one word are read as the tools' pflag reads them, so `-dR host/a/b` names that host, while `-tRevert docs/a/b` is a title, since gh's `-t` takes the rest of the word (2026120915392201). gh gets no token for a command that asks a host only gh's own files or the repo's remotes name, such as `extension upgrade`, `extension install --force` or `skill publish`, and no extension update check while it holds one, nor its own update check where the token is in `GH_TOKEN` for a host other than github.com (2026120915011280, 2026120916290111, 2026120916290743). glab gets no token for `release download`, which fetches each asset from the host its link names (2026121613311401). It gets none for `job artifact`, `ci artifact`, or an `api` path GitLab can redirect to another host either (2026121615153544).
	- The credential helper is written for the host actually being authenticated to. `user` exists because Gitea checks the username an HTTPS push presents where GitHub ignores it.
	- The helper also answers only when git asks about the host that comes with the token, in `GITSBY_TOKEN_HOST`. A gitsby run started under another one, from a git alias, hook or `submodule foreach`, inherits the outer run's helper line, and that line read the inner run's token (2026120313535864). git drops https's port 443 when it matches a helper's key, but keeps it in the host it asks about, so this check, the fragment's helper and gh's fetch helper take `host:443` and `host:` as the host. Any other port is another server, and gets no token. Nor does a plain http remote. The identity block says so in place of `git over https` (2026120718074406, 2026120721522000).
	- The token is in `GITSBY_GRANT_TOKEN`. Builds before that host check put it in `GITSBY_HOST_TOKEN` with no host beside it, so one nested in this build swapped the token under this run's host check, and one above it read this build's token. A change to what the helper reads or checks takes a new variable name, since a helper line from another build reads its own (2026120317325610).
	- Every host is read from the text through `net/url`, which ends it at the first `/`, `?` or `#`, as git does. Every `gh auth token` names `--hostname`, since with none `gh` answers for the host `GH_HOST` names. An account whose `host` was ignored names no host, so it gets no token anywhere.
	- Neither the token nor the username is interpolated into the helper - both are read from the environment when it runs. The helper is a string Git hands to a shell, and the login reaching it can come from `GITSBY_ACCOUNT`, from a git config key, or from the config file, none of which is a place to accept shell. Interpolating the login put whatever those said inside the command Git runs; the environment removes the class rather than filtering it.

The rule for every path that hands out a token. The token goes only to the host in the last column. A new path gets a row here and a case in the suite's walk.

| Path | Who sends it | Where it may go
| :-- | :-- | :--
| Plain git after `account apply` | the fragment's helper | the host the innermost fragment's `gitsby.host` names, read from your global config
| gitsby's own runs, `raw git`, `raw tig`, `raw lazygit` | git, through the helper gitsby sets | the host the run works with, `origin`'s or a clone's, and only when the account's `host` is that one
| `raw gh`, and gitsby's own `gh` calls | gh, from `GH_TOKEN` or `GH_ENTERPRISE_TOKEN` in its own environment | that same host, with `GH_HOST` pinned to it and `--hostname` added to `auth status`, and only while no `--hostname`, `-R`, URL, repo where gh takes one (the table below), `GH_HOST` or `GH_REPO` names another, and not for a command that asks a host from gh's own files (the second table below)
| `raw glab`, and `pr` on GitLab | glab, from `GITLAB_TOKEN` in its own environment | that same host, with `GITLAB_API_HOST` pinned to it and `API_PROTOCOL` pinned to https, which beats glab's own `api_protocol` setting, and only while nothing names another. A caller's `API_PROTOCOL` other than https counts as the host over plain http (2026121609434224). glab 1.53 looks up an alias only for a first word that isn't one of its commands, and expands it one level. A plain alias is read after it's expanded. A shell alias's text is read by the rule below, and a first word that's neither a command nor an alias gets no token, unless it's a flag, such as `--version` or `-R a/b mr list`, which glab runs with no alias and so keeps it (2026121520333401, 2026121610194684). `release download` gets no token, typed or through an alias, since glab 1.53 fetches each asset link with the token set, whatever host the link names, and keeps the token through a redirect. So checking the links first wouldn't keep the token on the account's host. The commands are listed in `glabReplyHosts` in githost.go (2026121613311401). `job artifact` and `ci artifact` get no token either, since GitLab redirects them to object storage when it keeps artifacts there. Neither does `api` with a word from `glabAPIRedirectRoutes` in its args, such as `downloads` for a release link's permanent URL, or `raw` with Git LFS asked for or on a web route. GitLab can redirect those to another host. Any word of the args counts, so a few other paths lose the token too. A package's own JSON paths keep it, with `packages` last in the path or before a package id, since GitLab serves package files only under a format word, such as `packages/npm` (2026121615153544)
| `raw tea` | tea, from `GITEA_TOKEN` in its own environment | the host `GITEA_INSTANCE_URL` names, which is that same host
| A `gh` or `glab` helper git starts, from `gh auth setup-git` or glab | nothing from gitsby, since no `gh` or `glab` variable is in git's environment | only what plain git would send
| A git that `raw gh`, `raw glab`, `raw tea` or gitsby's own `gh`, `glab` or `tea` call starts | gitsby's helper, and a helper the tool passes with `-c`. The empty `credential.helper` in the tool's environment drops every other one | the run's host. Any other host gets nothing, except from a fetch that a gh shell alias or extension starts, which gets no `GH_PATH`. gh's own helper on its fetch, pull and push names no host, so there `GH_PATH` makes it gitsby, which checks the scheme and host as its own helper does
| A helper line an outer gitsby run left in `GIT_CONFIG_*`, under a git alias, hook or `submodule foreach` | that helper, from whatever token the inner run holds | the host in `GITSBY_TOKEN_HOST`, which comes with the token, so the outer host gets nothing from an inner run on another host. The token is in `GITSBY_GRANT_TOKEN`, which builds without that check never set. Not covered: a build up to v3.0.0-beta.1 run inside this one under a `git -c` caller gets the outer run's token for the same host, since git reads the caller's pairs, and the outer helper with them, after its helper. Update the nested copy (2026120415311022, Won't fix)
| A helper a git above gitsby was given with `-c`, in `GIT_CONFIG_PARAMETERS` | that helper, asked last | nothing for the run's host, since gitsby clears it again after the caller's pairs, and under `gh`, `glab` and `tea` nothing for any host
| `gitsby.ghTokenFile` set by hand or by `account apply` | gitsby's own runs | the host `gitsby.host` names, or a GitHub host where it's unset

The rule for where `raw gh` reads a host, after gh's alias expansion. One row per gh 2.96 command and place, read from gh's source, kept as `ghRepoPlaces` in githost.go. A word there counts as a host as gh reads a repo: a URL, or the first of exactly 3 slash parts, with or without a dot. A URL anywhere counts, and `--hostname`, `-h` and `-R` count in every command. Short flags joined in one word read as gh's pflag reads them: `-dR host/a/b` is `-d -R host/a/b`, and a letter that takes a value takes the rest of the word, so `-tRevert docs/a/b` is a title. Which letters take a value is kept per command as `ghShortValues` in githost.go, from gh's own reference, and a Go test checks it against real gh. A command with no row, such as an extension, reads every letter but `-R` as a bool. Past a word's first letter `-h` is `--hostname` only in the `auth` commands, since elsewhere gh reads it as `--help`, or as `repo create`'s `--homepage` (2026120915392201). A new place gh takes a repo gets a row here and in `ghRepoPlaces`, and the Go walk runs it against real gh where gh's first request goes to that repo's host (2026120818224971).

| Command | Where it takes a repo | Not read
| :-- | :-- | :--
| `repo clone` | the first bare word, where a colon also makes it a URL, so `host:owner/repo` names a host, with an owner and a repo after the colon | the folder and git's flags after it
| `repo create`, `repo new` | the bare name, `--template`, `-p` | `--source` and the other values
| `repo sync` | the bare destination, `--source`, `-s` | `--branch`
| `repo fork`, `view`, `edit`, `set-default`, `archive`, `unarchive`, `delete`, `credits`, `garden` | the bare word | flag values
| `issue transfer` | the bare words, the target repo among them | -
| `issue develop` | `--branch-repo`, `--issue-repo`, `-i` | `--base`, `--name`
| `label clone` | the bare word | -
| `extension install` | the bare word | `--pin`
| `skill install`, `skill add`, `skill preview`, `skill show` | the first bare word | the skill's name after it, and every bare word with `--from-local`, which makes it a folder (2026120915011212)
| A command with no row that gh 2.96 doesn't have, such as an extension, and `repo`'s others | a bare word whose first of 3 parts has a dot | -
| gh 2.96's other commands | nothing but the URLs, flags and variables above | bare words
| A shell alias, or one gh won't expand | every word and every flag's value, as gh reads a repo, `host:owner/repo` included, and each piece of a word split on blanks, as an unquoted `$*` splits it (2026120918121559) | -

A URL names the server it reaches: an https URL with a port other than 443 names that port, and a plain http URL is never the account's host, since the token would go in cleartext. An ssh URL's port isn't the API's, so it names the host (2026120818224952).

The rule for gh 2.96 commands that ask a host gh reads from its own files or the repo's remotes, which `raw gh` never sees. gh sends the token to any host its rule covers, whatever `GH_HOST` says, so these run as gh's own login. One row per command, kept as `ghStateHosts` in githost.go, read after gh's alias expansion (2026120915011280).

| Command | Where gh finds the host | Token
| :-- | :-- | :--
| `extension upgrade`, by name or `--all` | each extension's `manifest.yml`, or its git `origin` | none
| `extension install` with `--force` | the `manifest.yml` of an installed extension of the same name, whatever owner the repo names, since gh upgrades it | none
| `skill update` | each installed skill's `SKILL.md`, or github.com | none under `GH_TOKEN`. Skills reach only github.com and `*.ghe.com`, so an Enterprise token is never sent
| `skill install`, `skill add`, with `--upstream`, or on a terminal where gh can ask | the upstream a published skill's `SKILL.md` names | none under `GH_TOKEN`, and none with `--from-local`
| `skill publish` | the first remote on github.com or a `*.ghe.com` host, in the order `upstream`, `github`, `origin`, then the rest | none under `GH_TOKEN` (2026120916290111)
| Running an extension, by name or through `extension exec` | whatever the extension runs, such as `auth status`, which `raw gh` can't read | none (2026121009154056)
| `copilot` | whatever the Copilot CLI runs or asks, since gh runs it with gh's whole environment, the same way it runs an extension | none (2026121520333402)
| Any command, on a gh built with its own update check, such as Homebrew's | api.github.com, for gh's latest release, on a terminal | kept, with `GH_NO_UPDATE_NOTIFIER=1` where the token is in `GH_TOKEN` for a host other than github.com, so there is no check (2026120916290743)
| A gh shell alias whose text runs one of these, or `auth status` without `--hostname` on the account's host, or names another host in a gh line's flags, `GH_HOST=` or `GH_REPO=`, or has any part the table below doesn't list | the alias's text, read as sh reads it, with its args in for `$@`, `$*` and `$1` to `$9` | none (2026120915174535, 2026120915392201)

The rule for a gh or glab shell alias's text, which `raw gh` and `raw glab` read in `shellLines` (githost.go). A shell alias keeps the token only when every part of its text is one of these. Anything else gets no token, and `raw gh` or `raw glab` names the part. The list stays short on purpose. The loose read before it let through whatever it didn't know, and each fix of one form was followed by a review that found another (2026120915392201).

| Part of the text | Read as
| :-- | :--
| `;`, `&`, `&&`, `\|\|`, `\|` and a newline between commands | every command counts as run
| A word, with `'...'`, `"..."`, `\` and a placeholder such as gh api's `{owner}` | as sh quotes it
| `$1` to `$9`, `$@` and `$*`, braced or not | the alias's args, split on blanks where sh splits them
| A redirect to a file or a descriptor, as `2>/dev/null` or `>&2`, but not under `/dev/tcp` or `/dev/udp` | nothing, since gh never sees it
| A `#` comment | nothing
| `GH_HOST=` or `GH_REPO=` ahead of a command, not empty, and for glab `GITLAB_HOST=` or `GITLAB_API_HOST=` | the host it names, which has to be the account's. glab's are read as a whole value, so one that starts with `http://` counts as another host
| `gh` as the command, by name or path, and `glab` in a glab alias | its line, read as `raw gh` or `raw glab` reads the tool's args, aliases followed 8 deep. A `gh alias` or `glab alias` other than `list` is refused, written out or through a plain alias that expands to one, since the lines after it would run aliases gitsby didn't read (2026121612194946)
| `cat`, `cut`, `echo`, `grep`, `head`, `jq`, `printf`, `tail`, `tr` or `wc` as the command | nothing, since none takes a host or starts gh
| Anything else, such as another command, `shift`, `set`, `unset`, `env`, `eval`, `exec`, `.`, a function, `$(...)`, a backquote, `$NAME`, a glob, a here-document, a redirect that bash opens as a socket, to `/dev/tcp/<host>/<port>` or `/dev/udp/...` (2026121520333404), an empty `GH_HOST=`, glab's `API_PROTOCOL=`, or a value `gh alias list` prints as a YAML block | no token

- There is no bare `commit`, and no bare `pull` that skips the commit. Both were escape hatches around the workflow the tool exists to enforce.
	- `commit` alone produces exactly the state gitsby was written to prevent: work committed locally that never reaches the remote, diverging quietly until the merge is painful.
	- `pull` alone was the only place gitsby let you take upstream changes without dealing with your own work first, which contradicts what it does everywhere else - `br switch`, `br merge`, and `pr create` park it; `br create` off `dev`/`main` carries it onto the new branch.
	- We decided the asymmetry settles it: dropping a command before release costs nothing, and adding one back later breaks nobody. Removing one after release would.
	- Removing `pull` exposed a real bug it had been masking - see the ordering decision below.
	- The word came back later as one of the spellings of `pullcom`, which does not reopen this: an alias onto the command that pulls *and* commits structurally cannot skip the commit.

- `pullcom` and `sync` pull *before* they commit.
	- Committing first mints a local commit, so a remote that has merely moved ahead is now diverged and a fast-forward-only pull must refuse. That is the everyday case, not an edge one, and it was failing.
	- Pulling first fast-forwards under `--autostash`, so the dirty tree rides over and the commit lands on top. History stays linear and fast-forward-only stays satisfiable, which is the whole reason the tool never merges behind your back.
	- Nothing is risked by pulling first: on a failed pull `--autostash` restores the tree as it found it, rather than stranding work in the stash. (A restore that conflicts is the one case git leaves the entry behind, and it says so.)
	- A restore that conflicts still exits 0, so every pull with `--autostash` is checked for conflicted files after it, and the command stops there and names the stash (2026-11-18). `pullcom` and `sync` stop before the commit, and `br create` and `br hotfix` off `main` or `dev` before they branch and push.
	- What counts as work to commit is what `git add --all` takes. A submodule's own edits and untracked files show in `git status`, but belong to the submodule, so they don't count as work, nor stop a command, nor make a push direct (2026-11-18). A submodule moved to another commit does count, unless it's checked out behind the commit the branch records, or lacks that commit. That is what a pull or switch leaves, since git moves the gitlink but not the checkout, so the commit leaves it out, warns, and names `git submodule update`, and the checks made before staging don't count it as work either (2026-11-21). A submodule moved back on purpose looks the same once a run has ended, so it's left out too, and the warning also names `git add <folder>` and then the same command with `--staged`, which commits it (2026-11-22). The folder of a submodule the branch doesn't have, which a pull or switch that drops it leaves, isn't work either. Its git dir is one git keeps for this repo's submodules and the index's `.gitmodules` doesn't list it, so the commit leaves it out, warns, and names `git submodule add`, and the checks made before staging skip it, and a folder holding nothing else, which `git status` lists in its place. Both hold from a subfolder too. A repo made in the tree by hand keeps its git dir elsewhere, and is still committed (2026-12-03). Untracked files count, and the plan lists them, even with `status.showUntrackedFiles=no`, which hides them from `git status` but not from `git add --all` (2026-11-19). A `git status` that fails counts as work, as a failed index read does. git 2.39 stops every status over `status.showUntrackedFiles=false`, a value it doesn't take (2026-12-02). The plan's Local changes block then says the status failed, with git's reason, rather than that the tree is clean, and `repo connect` with no commits takes it as work too (2026-12-02).
	- Diff settings don't change what gitsby sees either. Every `git diff` it reads passes `--no-relative`, `--no-textconv`, `--no-ext-diff` and `--ignore-submodules=none`, so from a subfolder under `diff.relative`, or with a textconv driver or `diff.ignoreSubmodules=all`, a conflict or a staged edit is still seen (2026-11-20). `TestDiffReadsUseDiffArgs` fails on any other `git diff` call. The commit itself runs with `-c diff.ignoreSubmodules=none`, since git 2.39's commit said there was nothing to commit when only a submodule move was staged under `all`. The plan and the step line still show plain `git commit` (2026-12-02).
	- git run on another repo, such as a submodule, a clone, or a `repo connect` target, goes through `otherGit`. It drops the variables that tie git to one repo, as `git rev-parse --local-env-vars` lists them, less the `-c` settings, the same as git does for a submodule. `-C` doesn't override an exported `GIT_DIR`, so under a hook the submodule checks read this repo, and a forward move read as behind (2026-12-04). Before git 2.40 the list also has `GIT_INTERNAL_SUPER_PREFIX`, and with it set git refuses most commands. git clears it for what it runs in a submodule, so it reaches gitsby only when the caller set it (2026-12-05). `TestOtherGitLeavesThisRepo` fails when git lists a variable gitsby doesn't drop.
	- git run with `-C` on this repo's top, for paths git gave from the top, goes through `topGit`. git reads a relative `GIT_DIR` or `GIT_WORK_TREE` from the folder `-C` takes it to, so from a subfolder they named no repo, and the unstage of a dropped submodule failed with it still staged. `topGit` passes them as git found them from the folder gitsby started in. git reads the other repo variables, such as `GIT_INDEX_FILE`, from the top either way (2026-12-07). `TestTopGitReadsRelativeGitDir` fails on a `-C` on the top that goes around it.

- Your git settings don't change what gitsby reads from git (2026-12-04). Each setting below changed what a read saw, and each was fixed at one site, until the reads were made one class.
	- A read uses a plumbing command where git has one, and flags where it doesn't. A read of commit or ref text also goes through `pinnedRead`, which sets each pinned setting below with `-c`, so a read added later gets them all. `TestPorcelainReadsPinned` fails on a `git log`, `show`, `tag` or `branch` read made outside it, and on a `rev-list` that prints commit text. `TestReadPinsHold` sets each pinned setting the way it bit, and fails when the read moves.
	- A list gitsby only shows you, such as `br list`'s `git branch -a -vv`, follows your settings.

| Setting | What it did | How gitsby reads past it
| :-- | :-- | :--
| `status.showUntrackedFiles` | hid untracked files that `git add --all` takes | every `git status` passes `--untracked-files`
| `diff.relative`, a textconv driver, an external diff, `diff.ignoreSubmodules` | hid a conflict or a staged edit | every `git diff` goes through `diffArgs`
| Your language | changed the words gitsby reads from `git add` and `git fetch` | those run under `LC_ALL=C`
| `log.showSignature` | put the signature check ahead of the subject `pr create` sends as the title | the subject comes from `rev-list`, and `pinnedRead` pins it to false
| `column.ui`, `column.tag` | put every tag on one line, which `release` took as one tag | tags come from `for-each-ref`, and `pinnedRead` pins `column.ui` to never
| `tag.sort` | changed the order of `git tag`'s list | tags come from `for-each-ref`, which sorts as asked
| `i18n.logOutputEncoding` | re-encoded the subject, so a title with accents went out garbled | `pinnedRead` pins it to UTF-8

- A command that commits, pulls, switches or merges refuses before its plan while git has an operation stopped partway: a merge, `git am`, cherry-pick, revert, rebase or bisect (2026-11-19). The refusal names the operation and its `--continue` and `--abort`, or `git bisect reset`. Finishing or dropping one is raw-git territory. Run over one, a commit took the half-done work under Gitsby's message, and a switch left the rest of a range for its `--continue` to apply onto the next branch.
	- `status`, `whoami` and `br list` still run, since they are how you see what to do. So do `repo clone`, `repo url` and the `account` commands, which never commit, pull or switch in this work tree. Any other mutating command refuses, a new one included. `repo create` and `repo connect` commit the tree before they push it, so they refuse too (2026-11-20).
	- A rebase or a merge it stopped on is named as the rebase, since that is what has to be finished. A range of picks or reverts still counts once its stopped commit was committed by hand, since git keeps the rest queued.

- The pull step asks origin nothing new (2026-10-03). The fetch at the start of the command already brought in origin's branches, so the step is a `git merge --ff-only` of the upstream, which merges what the plan's incoming list showed. `git pull` asked origin a second time.
	- The step names the upstream the way git shortens it, such as `origin/feature`, and the plan shows that same name (2026-10-04). Where a tag would also answer to the short name, git spells it out further, as `remotes/origin/feature`. A branch with no upstream has nothing to name, and its step is skipped.
	- A branch whose upstream is on another remote still pulls, since that fetch covers origin only. The plan reads each branch's upstream and shows which one runs.
	- `--no-fetch` and offline skip the step as before, rather than merging what an earlier fetch left. That would call the branch up to date against refs nobody checked.
	- `git merge` never reads `submodule.recurse`, so with it true the merge is followed by `git submodule update --recursive --checkout`, as `git pull` does, and the plan lists it (2026-11-22). Without the setting the submodules' checkouts are left alone, and a repo with no `.gitmodules` doesn't read the setting. A failed update warns and the run goes on, since the commit leaves out a submodule that is still behind.
	- It stays fast-forward only, as the pull was. A diverged branch still refuses, with the tree left as it was.

- The push step names the branch and where it goes (2026-11-10). A bare `git push` follows `push.default` and `remote.<name>.push`, so under `matching`, or a refspec for every branch, it sent branches the plan never named. On a mirror remote it deleted origin's branches that weren't here.
	- It goes where a bare push would send that branch alone: the push remote, as `pushRemote` or `remote.pushDefault` sets it, and the ref that remote's push refspecs map it to. Where git has no one answer, as under `push.default=nothing`, it goes to the upstream the pull reads.
	- A first push is still `git push -u origin HEAD`. On a mirror remote git refuses a named branch, so the push fails and nothing moves.
	- `push.default` decides only when the upstream, on the remote the push goes to, has another name than the branch, as for a branch made from `origin/main` (2026-11-19). `simple`, git's default, refuses that push, so Gitsby refuses before the plan, naming `git branch --unset-upstream`. `upstream` and `nothing` send it to the upstream, and `current` and `matching` to the branch's own name.
	- `--direct` is judged by where the push lands, not the branch's name. `sync` and `br switch` warn, and with `-q` refuse without it, as they do on `main` itself. `br create`, `br hotfix` and `br merge` never push a protected branch, so they refuse, naming `sync --direct`. `pr create` refuses too, since its pull request would propose that branch itself.
	- Every push of the branch a command stands on is listed in one place, which the refusals before the plan, the plan's push line and the step all read (2026-11-20). The refusals had been fixed one command list at a time, and `release` and `repo connect` were left out, so they committed the tree and then had git refuse the push. `release` from a branch whose push lands on `main` or `dev` refuses as `br create` does, naming `sync --direct`. The plan's line names the remote when it isn't origin.
	- The same list holds the pushes of a branch the command checks out later: `br merge`'s target, the back-merge into `dev` after a hotfix from `br merge` or `pr ok`, and `release`'s default branch and `dev` (2026-11-23). git refused one of those only at the step, after the merge or the tag. Now it's refused before the plan, naming `git branch --unset-upstream <branch>`, and the plan's line for each names where it goes. A branch the checkout has yet to make has no push settings to read, so its line follows git's rule: the branch's own push remote, then `remote.pushDefault`, then origin, with that remote's push refspecs. `br merge`'s single atomic push still names origin and the target's own name, since the merge has to reach origin before origin's copy of the branch is deleted.
	- `pr create` opens the pull request from the branch on origin its push goes to, which for a branch tracking another name isn't its own (2026-11-19). It named the current branch, so the PR came from an older branch of that name on origin, or one that wasn't there. Where the push goes to another remote, or to a ref that isn't a branch, it refuses before the plan, since the pull request opens on origin. That is asked whether or not anything is left to push. The base comes from that branch too, the way its name gives it (2026-11-21). The current branch's name gave a hotfix's pull request a base of `dev`, and `pr ok` then back-merged a `main` the fix never reached.
	- `br merge` deletes the branch on origin its push went to, for the same reason (2026-11-19). It named the current branch, so the branch it pushed to stayed on origin, and the leased delete of an older branch of that name failed with a warning that the branch had commits the merge didn't. It refuses before the plan where the push goes to another remote or to a ref that isn't a branch, as `pr create` does, and where it lands on `main`, `dev` or the default branch, since the delete would take that branch.
	- A push of the merge, the back-merge, the release or `repo connect`'s goes to origin, and is refused before the plan where the branch pushes to another remote (2026-12-03). `br merge` pushed `dev` to the other remote, then deleted the merged branch on origin, which never got the merge. `release` pushed `main` there and the tag to origin, and every run after said it was finishing the release. The way off it names is `git config branch.<branch>.pushRemote origin`, since a branch's own push remote wins over `remote.pushDefault` and the upstream's remote. The park push of `sync`, `br switch`, `br create`, `br hotfix` and `release` still goes to a fork, per the decision above.
	- Where the merge's push goes apart from the delete, `br merge` deletes the merged branch on origin only once origin's fetch URL shows the merge on the ref the push went to. Its atomic push sends both or neither. A `pushurl` or `url.<base>.pushInsteadOf` can send a push named for origin to another repo. Then it leaves the branch, and prints the leased delete to run later.
	- `pr create` refuses before the plan on GitHub and Gitea when the branch shares no commit with its base on origin, since both refuse that pull request only after the push has published the branch (2026-11-20). GitLab opens and merges one, so a GitLab repo goes on. So does a shallow clone, where the shared commit can be cut off here while the git host has it.

The rule for where each push may go. A remote other than origin is one that `branch.<name>.pushRemote`, `remote.pushDefault` or `branch.<name>.remote` picks. A new push, or a new way to point one elsewhere, gets a row here and a case in `TestPushElsewhere`.

| Push | Pushed by | To another remote
| :-- | :-- | :--
| Park | `sync`, `br switch`, `br create`, `br hotfix`, and `release` from a branch other than the default branch and `dev` | goes there, since it only saves the work
| Park | `br merge`, `pr create` | refused before the plan, since the delete and the pull request act on origin
| Merge | `br merge`'s target | refused before the plan
| Back-merge | `dev` after a hotfix, from `br merge` or `pr ok` | refused before the plan
| Release | `release`'s default branch, and `dev` when it has an upstream | refused before the plan
| Connect | `repo connect` onto an origin already set | refused before the plan when something would go
| First publish | any branch with no upstream | never: `git push -u origin HEAD`
| Any, through a `pushurl` or `pushInsteadOf` | any | goes there. `br merge` deletes the merged branch only once origin's fetch URL shows the merge

- A clone that fetches only some of origin's branches can't show whether origin has a `dev` (2026-11-19). `git clone --depth 1` and `--single-branch` make one, and there `br merge` went into `main`, passing over origin's `dev`.
	- `br create`, `br hotfix`, `br switch`, `br merge`, `br prune`, `pr create`, `pr ok` and `release` refuse before the plan when there's no `dev` here and the fetch refspecs don't bring origin's in. The fix they name is `git remote set-branches origin '*'`, then a fetch. `pullcom` and `sync` push only the branch they're on, and run as before.
	- A clone of `dev` alone has no `origin/HEAD`, so `dev` read as the default branch as well. Without `origin/HEAD`, a default branch not named `main`, `master` or `trunk` refuses the same way.
	- `br create`, `br hotfix` and `br switch` refuse a branch the fetch doesn't cover. Its first push makes a branch the fetch never updates, so it reads as gone from then on.
	- Fetching every branch anyway was the other choice. It overrides a narrowing that was likely meant, and the next plain `git fetch` leaves those refs stale.

- A branch checked out in another worktree is refused before the plan by every command that checks it out (2026-11-19). git refuses that checkout, and it comes after the commit and the park push, so the run stopped half done. `release` ended on `dev` with nothing tagged.
	- `br create`, `br hotfix`, `br switch`, `br merge`, `pr ok` and `release` ask, each for the branches it checks out. `br prune` already skipped a branch it couldn't delete.
	- A worktree whose folder was deleted by hand still holds its branch, so the refusal names `git worktree prune` there. `git worktree prune` passes over a locked worktree, so for a locked one the refusal names mounting the folder again, or `git worktree unlock` and then prune (2026-11-21).
	- A branch another worktree is rebasing or bisecting is held too, since git refuses to check it out the same way (2026-11-20). HEAD is detached there, so git's list of checked-out branches doesn't name it. gitsby reads that worktree's `rebase-merge`, `rebase-apply` and `BISECT_START` as git does, which costs no spawn.
	- Only a run that checks a branch out asks git which worktree has it, for those branches alone, and only once a linked worktree exists (2026-11-24). That query reads every worktree, which with 200 of them added about 8 ms to `status`, `whoami` and `sync`, none of which checks anything out.

- A name git can't keep beside a branch that exists, such as `dev/x` beside `dev`, is refused before the plan too (2026-12-23). git finds it only at the checkout or the push, after the park push. A switch that stopped there left the older files staged, and the next `sync` committed them over the parked work.
	- `br create` and `br hotfix` check the new name against the branches here and on origin. Every command that checks a branch out checks one it will make here from origin's.

- `br create` and `br hotfix` from `main` or `dev` take the edits along to the new branch, so those edits are checked against the other branch before the plan, even without `--staged` (2026-12-24). git's checkout drops a staged file where the other branch has a file named like its folder, and exits 0. A file staged the same as the other branch has it isn't in the way. The pull after the checkout stashes around the edits, so nothing is refused for that.

- With `submodule.recurse` on, a checkout that moves a submodule drops the edits to tracked files in it, writes over untracked files in its way, and exits 0. So it's refused before the plan, and the refusal names the submodule (2026-12-24, and 2026-12-26 for untracked files).
	- Every command that checks a branch out does this for every checkout it makes, including the back-merge, the end of a release, and a branch that the pull is about to move.
	- The checkout is refused when a submodule has edits to tracked files, and the other branch has another commit for that submodule or doesn't have it. A pull that moves a submodule isn't refused, since `git submodule update` keeps the edits.
	- An untracked file counts only when git would write over it. That happens when the other commit has a file or folder of that name. It also happens when the other branch has a file or symlink in place of the submodule or a folder above it, such as `libs` for `libs/sub`. A submodule inside the submodule is checked the same way. Any other untracked file is kept, except in a submodule's folder that an earlier pull or switch left behind with its `.git`, which isn't checked yet. An ignored file doesn't count, since git writes over those at the top level too.
	- Gitsby finds that out with a dry run of `git read-tree` in the submodule. Comparing lists of names would miss names that differ only in case on macOS and Windows.
	- Where git ignores case, a file `Libs` is in the way of the folder `libs` too. Another submodule in place of a folder above this one is always a reason to refuse. git may keep the files there, but that submodule may not be cloned yet, so there's no way to check ahead.
	- The checkout doesn't use `--no-recurse-submodules` instead, because the setting asks for submodules to follow the branch, and that option would leave them behind.
	- The same check is made again right before each checkout, and it stops the run there. A merge that conflicts sends the run back to where it started, and a merge on the git host can bring in a commit the plan couldn't read.
	- Backing a merge out runs `git merge --abort` with the setting off. Its reset drops the edits in every submodule, even one no branch moved, and the merge itself never touches a submodule's checkout. The `--abort` lines Gitsby prints for a merge, cherry-pick, or revert also turn the setting off when it's on (2026-12-26). A rebase and `git am` keep the edits without that.

- `--staged` commits the index only, and its pulls go without `--autostash` (2026-10-05).
	- It is a flag on `pullcom`, `sync`, `pr create`, `release`, and the branch commands that commit before they move. Any other command refuses it, since ignoring it would sweep in the edits it was typed to keep out. It is opt-in: a file staged long ago would otherwise make a commit quietly smaller.
	- Git reapplies its autostash without `--index`. Staged work comes back unstaged, and a file staged and then edited again loses its staged copy, so the commit after the pull would take nothing. Checked on git 2.51, and git's current source still applies it that way.
	- A plain fast-forward keeps the index as it is. Where it would change a file that has edits here, git refuses and changes nothing.
	- Committing the staged part before the pull was the other choice. It would leave a branch whose remote had moved ahead diverged, which is the case pulling first exists to avoid.
	- So the run reads ahead. A pull or checkout that git would refuse over the edits left in the tree is refused before the plan. The checkouts come after the commit and the push, and finding out there would leave the run half done.
	- git doesn't refuse every one that loses work. With `foo/x` staged and a file `foo` on the other branch, its merge and its checkout drop `foo/x` without a word. So a file where the other branch has a folder is refused before the plan too, and so is the other way around (2026-12-23).
	- A submodule's own edits don't stop a run, since git leaves them where they are. `submodule.recurse` changes that for a checkout, with or without `--staged`, as above. A submodule whose move is staged counts like any other staged file.
	- It's also refused when git can't say what is staged, or can't compare the tree with the branch being checked out.
	- A pull from a remote other than origin can't be read ahead, since the fetch covers origin only. Git refuses that one itself, with nothing changed.
	- On a checkout the edits left behind come along, the way plain git carries them. `br create` from `main` or `dev` commits nothing, so there the staged part comes along too, still staged.
	- `release` reads ahead every pull and checkout up to the default branch. A file that passes is the same on every branch read so far, so the merge, the move back to `dev` and the last checkout can't touch it either. Only the index counts as work to release, so a level repo with edits left out of it has nothing new.
	- `pr create` parks the way `sync` does. `gh`, `glab`, and `tea` are handed the branch by name, and neither looks at the tree then.

- `sync` warns before it pushes your own work straight to `main`, `dev` or the default branch, and `--direct` says it's meant (2026-10-05).
	- workflows.md had promised gitsby never does this, and `sync` always had. Refusing outright was out. Gitsby's own advice on a dirty `main` is to commit there with `pullcom`, and some repos commit on `main` every day.
	- Only commits made on the branch itself count, plus a tree about to become one. A merge doesn't. `br merge` offline, the hotfix back-merge and `release` each leave one for `sync` to publish, and gitsby names `sync` as the way to do it.
	- The warning goes to stderr, last before the prompt. Under `-q` it's a refusal, the rule for any warning nobody is there to read.
	- The way off the branch that both name fits what would go. A dirty tree alone gets `br create`, which takes it along. Commits get `git checkout -b <branch-name>`, then `git branch -f` back to the upstream, since `br create` leaves them behind. `pr create`'s refusal on `main` or `dev` does the same (2026-11-18).
	- `pullcom` stays quiet. It sends nothing, and the push is what the workflow is about.
	- The flag is for this one case, not a general `--no-warn`. Flags are permanent, and a general one would also hide whatever warning comes next.
	- `br switch` parks before it moves, and from `main` or `dev` its park push is the same push, so it gets the same warning, refusal and flag (2026-11-18). `br create` and `br hotfix` carry the tree off a protected branch rather than push it, `br merge` refuses to run from one, and `release` exists to push one.
	- `br merge` pushes the branch it merges into, and that push takes along any commits made on that branch itself, so it warns the same way and with `-q` refuses (2026-11-19). The hotfix merge back into `dev` counts too, from `br merge` and `pr ok`. `--direct` stays with `sync` and `br switch`, so the way to send them is `br switch dev`, then `sync --direct`. The way to keep them off is `git branch <branch-name> dev`, then `git branch -f dev origin/dev`, which needs no checkout.

- `sync`, `br switch`, `br create`, `br hotfix` and `release` warn before their push puts a branch back up that origin deleted, most often when its pull request merged on the git host (2026-11-19). Once the fetch prunes it, git reads the branch's upstream as none, so the push was a first publish that put the branch back.
	- The state line shows such a branch as `(origin/<branch> gone)`, and the pull step says it's gone rather than that there's no upstream.
	- The warning goes last before the prompt, and `-q` refuses, as for a push straight to `main`.
	- There is no flag for it. `git branch --unset-upstream` makes the next push an ordinary first publish, and `git switch` to the branch the command was headed for leaves it without pushing it, since the command itself would park it.
	- `br merge` pushes it back and deletes origin's copy again in the same run, and `pr create` needs it on origin, so neither asks.

- Being offline must never turn a good commit into a failed command, now that `pullcom` is the only way to commit.
	- A remote that can't be reached warns and skips the pull. A remote that *is* reachable but can't fast-forward is a real problem and still fails hard - the distinction is what the pre-command fetch already discovered.
	- `--no-fetch` declines the incoming round trip, so it skips the pull as well as the fetch. Skipping only the fetch and then pulling anyway would have saved nothing. It is not a way to say "I am offline" - see the offline rule below for why that distinction is deliberate.

- The one-word commands are the workflow steps: commit and share (`pullcom`, `sync`), look (`status`, `whoami`), and `release`. Everything else sits under the thing it acts on (`repo`, `br`, `pr`, `account`, `raw`).
	- Among the options considered, we decided the extra word is worth it for infrequent commands. It buys discoverability - three nouns to explore instead of a flat list to memorize - and it retires mashed-together abbreviations like `newbr`/`gobr`/`listbr`.
	- One verb per action across all three nouns: `create`, not `create` in one place and `new` in another. `new` and `go` still work as unpublished spellings, because they are what fingers reach for.
	- `repository` and `branch` are accepted in full. Only the short forms are published, so the help stays scannable.
	- Internally each noun/verb pair collapses to a single token, so the rest of the program still deals with one flat command name. Tokens carry a hyphen, which no typed command may, so they cannot be invoked directly.

- Getting connected is three commands, not one overloaded one: `repo clone` (get an existing repo), `repo create` (make the remote, then publish to it), and `repo connect` (publish to a remote that already exists). The mental models differ, and a single command inferring intent from directory and remote state could silently do the wrong thing in the wrong directory.
	- All three use the same preview-then-confirm flow as every other mutating command.
	- Creating a remote is the one irreversible, outward-facing thing here, so it was given its own verb rather than left as a side effect of connecting. `repo connect` now refuses a target that doesn't exist and names `repo create`; `repo create` refuses one that does and names `repo connect`.
	- `repo connect` refuses remotes that already have history rather than auto-merging: forgiving means not destroying either side. Reconciling unrelated histories stays raw-git territory.
	- Both refuse before the plan in a shallow clone, when the remote has none of the history yet, since git refuses a push of cut-off history there. That counts an origin with no branches, such as one a refused push left set. `repo connect` also refuses a local repo with a working tree whose checked-out branch is the one it would push, unless that repo's `receive.denyCurrentBranch` allows it (2026-11-21).
	- `owner/name` targets go through gh (honoring gh's git_protocol setting); plain URLs never touch gh, and can only be connected to, never created.

- Pull requests are subcommands of one noun (`pr`, `pr create`, `pr <number>`, `pr ok <number>`) rather than separate top-level verbs.
	- `pr list` is a bare `pr`, as `br list` and `account list` are for theirs (2026-11-10).
	- This puts everything about a PR in one place to look, and matches how `repo` and `br` group.
	- `pr ok` merges where the git host's base for the pull request says, not where its head's name points, since one opened on the git host's page can name any base (2026-11-22). It checks out that base after the merge, and merges the default branch back into `dev` only when the base is the default branch. A base this clone has no copy of is refused before the plan, since the checkout after the merge would fail with the merge done. The state block above the plan names the pull request's branch and that base, since the plan's merge line names neither (2026-11-23). It doesn't warn when the base isn't the one the branch's name gives, since a fix branch made with plain git and opened against `main` is an ordinary pull request.
	- `pr ok` deletes the merged branch here and on the git host through every tool. tea's clean takes both copies. glab's merge takes only the git host's, and so does gh's once `-R` names origin's repo, which every gh call does when origin's URL gives a host and path (2026-12-05). After those, `pr ok` deletes ours with `git branch -D`, and the plan names that step. A commit made on the branch since the plan keeps it, with a warning.
	- `pr ok` refuses a pull request whose head is `main`, `dev` or the default branch, before the plan, since every tool's merge deletes the head (2026-11-22). `pr create` never opens one, so it comes from the git host's page. Merging with the delete left off was passed over. `release` is the way `dev` goes into `main`, and it also tags the release and brings `dev` level with it. `pr create`, `br merge`, and `br prune` never take a protected branch either.
	- A pull request from a fork proposes the fork's branch, which shares at most a name with origin's or ours, so `pr ok` merges it with no branch delete, here or on the git host, and leaves out the protected-head refusal and the checks on a branch here of that name (2026-11-23). gh says so with `isCrossRepository`, glab with a `source_project_id` other than its `target_project_id`, and tea with the owner it puts before the branch. `pr ok` then stays on the branch it ran from, unless that branch has no upstream, since origin's branch of that name is still there.
		- `pr create`'s check for a pull request already open from this branch passes over a fork's of the same name the same way, since gh's `--head` and glab's `--source-branch` match the name on any repo, and tea lists every open one (2026-12-04).
	- Every gh call names origin with `-R`, as every glab call does (2026-12-05). Left to itself gh takes the repo `gh repo set-default` marked, or with none its first remote by name, `upstream` ahead of `origin`, so a fork's clone acted on the repo it was forked from while Gitsby pushed to and read origin. An origin with no host or path to name leaves gh to its own lookup.
	- Every tea call names origin with `--remote origin` (2026-12-06). Left to itself tea takes the remote `main` tracks, then `upstream`, then `origin`. The pull request's number goes after every flag, since tea 0.9.2 reads none after it.
	- `pr ok` reads a pull request on Gitea from tea's list, newest first, a page at a time (2026-12-07). tea's detail view ignores `--fields` and `--output` in every release, and from 0.12.0 it gives only JSON, without a fork's owner. tea before 0.12.0 drops `--page`, so a pull request past the git host's first page is refused, naming tea 0.12.0. Gitea lists by creation time and numbers in that order, so a number above the newest is refused at once as no pull request (2026120718074692).
	- `pr <number>` on Gitea shows tea's detail view, then the diff from git, since tea has no diff command (2026-12-07). Gitea keeps every pull request's head at `refs/pull/<number>/head` in the base repo, a fork's included, so git fetches that alone and diffs from the merge base Gitea stored, as gh and glab show it. That one comes with the head, and still gives the diff once the pull request is merged, when the base already holds its head or is gone. A Gitea that stores none, or a base rewritten since, leaves git to find the merge base, with the base from tea's list fetched by name. That fetch names no refspec, so it moves only a tracking ref the clone's own fetch maps, and a clone of one branch doesn't get a copy of the base that nothing updates (2026120718074445).
	- `pr create` defaults its title to the last commit subject. The alternative, requiring a title, was rejected as inconsistent with `pullcom`/`sync`, which never require a message. Without one they open git's editor, and under `-q` they make one up. The preview shows the resolved title before the prompt, so a bad default is visible rather than surprising.

- `br prune` deletes only what is provably already landed, and never takes a branch name.
	- `br merge` and `pr ok` delete the branch they merged, but nothing cleaned up after a PR merged from the web UI or another machine, after a superseded branch, or after one simply abandoned. Those accumulate, and a noisy `br list` works against the tool's own goal of keeping the repo easy to see at a glance.
	- The test is `merge-base --is-ancestor` against the merge target. That is exact here only because gitsby always lands with a real merge commit: a squash- or rebase-landed branch never looks contained, so it is kept rather than guessed at. Other tools' prune commands are unreliable for exactly that reason; the opinions are what make this one safe.
	- Unmerged branches are listed and left alone, and there is deliberately no `--force`. A bulk delete is the wrong place to offer an override, and the one branch the user cares about is the one an override would eat.
	- The remote copy goes only when origin's own copy of the merge target contains it. A landing that hasn't been pushed yet leaves origin holding the only ref to that work.
	- The current branch and `main`/`master`/`dev` are never candidates.
	- Deletion runs `git branch -D`, gated by our own containment check rather than git's. `git branch -d` asks whether the branch is contained in its *upstream*, or in *HEAD* when it has none - neither of which is the question prune asks. The first produces a warning about HEAD on every branch when you prune from anywhere but the target; the second silently refuses a genuinely-merged local-only branch, so the plan promises a deletion that never happens. Deferring to git here looked conservative and was actually wrong in both directions.
	- The containment check is re-run immediately before each delete rather than trusted from plan time, since the confirmation prompt can sit for a while.
		- The remote half is re-checked against origin itself, not the local copy of it. That copy is only as new as the last fetch, and `--no-fetch` or a long prompt leaves it older. Decided 2026-09-14.
			- Before anything is deleted, prune asks origin where each branch points. One that origin has moved is left alone, and its local branch stays too, so the next prune can look at it again. One origin has already deleted is reported as gone rather than sent.
			- Each delete is leased on the value that passed the containment check, so origin refuses a branch that moves after it was asked. It names the full ref, since origin matches a short name against its tags too.
			- Asking is part of the push, so `--no-fetch` still sends it. If origin does not answer, nothing is deleted there, the same as when the fetch finds origin unreachable. The local branches still go, and another prune could not find those copies, so prune prints the leased delete for each one. Decided 2026-09-15.
			- `br merge` deletes origin's copy of the branch it merged the same way, leased on the tip it merged. A copy with commits the merge doesn't have is left alone.
				- Where the target pushes to its own name on origin, the merge push and that delete are 1 atomic push, and origin isn't asked first. Both land or neither does, so the merge still reaches origin before the branch goes. A refused push falls back to pushing the merge alone, then asking. (2026-11-07)
				- Not for a hotfix, whose branch has to outlast the back-merge. Origin's copy goes before the local one, so a run stopped between the two leaves the branch to run it again from (2026-12-04).
	- It takes no arguments at all. Choosing branches by name is what raw git is for, and an argument slot would invite exactly the "delete this one specific thing" use that the ancestry gate cannot vouch for.

- The pre-2.0 command names were dropped outright rather than kept as hidden aliases. Version 2 is a deliberate break, the tool is invoked by a different name than it was, and not all of the old commands worked. Carrying dead spellings forward would have been the worst of both.

- A branch is displayed against the branch it is off of, as `base :: branch`.
	- Every line in the state block answered "where am I", and none answered "off what". Running `br hotfix` from `dev` showed `dev` on the current-branch line and `git checkout main` in the plan under it. Both true, and read together they look like a mistake.
	- The base shown is where the branch *lands*. Git records no fork point to read back, and for a branch gitsby made the two are the same by construction, so the land target is the honest answer and the only available one.
	- `main`, `master` and `dev` are shown bare. They are not off anything you would branch from, and `dev :: dev` is noise. `dev` does land on `main`, but only at release, and saying so on every line would imply otherwise.
	- Commands that create a branch state it outright, before the plan. That is pre-flight only: afterward the branch exists and the current-branch line already answers it.
	- The repo's default branch is its own line. It applies to the whole repo, not to the branch you are on, and parenthetical asides on one line do not scale to two facts.

- The pre-flight names gh's account, because it is not necessarily the one git pushes as.
	- gh authenticates to the API with its own token and never reads ssh config. So `pr create`, `pr ok`, and `repo create` act as gh's account, while `git push` in the same repo acts as whatever key the remote's host alias selects. With per-account aliases those are different people.
	- Showing it is not new policy - the identity block already exists to answer "who am I about to be on the remote", and for the gh-backed commands it was answering with the wrong identity.
	- We decided against validating gh's configuration more broadly. Policing another tool's setup is not gitsby's job, gh's config moves, and it would turn working commands into refusals. The failure that prompted this was a *hang*, and the fix for a hang is to never hang.

- A gh write acting as a different account than the ssh key is refused unattended, warned about interactively.
	- Every command that writes through gh compares identities: `pr create`, `pr ok`, `repo create`, and `repo connect` with an `owner/name`. The read-only `pr` forms never pay for the extra round trip.
	- `repo create` and `repo connect` have no origin to read, but they do not need one. gh never uses a host alias - it builds the canonical `git@github.com:owner/name.git` from its own protocol setting - so the identity that repo will live with afterward is knowable before anything is created, and is checked then.
	- There are three outcomes, not two: match, mismatch, and **unknown**. Unknown is common and harmless - no ssh agent (every CI runner), an https remote, a deploy key answering with a repo name instead of a login, gh logged out. It is reported and never blocks. Only a difference both sides confirm counts, or the check would break exactly the automated runs it cannot help.
	- Erroring under `-q` rather than warning follows the rule already set for a missing tty: when nobody is there to read a warning, refuse instead of guessing. Opening a pull request as the wrong account is public and awkward to undo, which is the same reasoning that gave `repo create` its own verb.
	- The warning prints immediately above the confirmation prompt, not with the rest of the state block, so it cannot scroll away behind the plan.
	- `--any-identity` says the difference is intended. It suppresses the error and the warning but not the identity line, so an override still leaves the mismatch visible on screen.
	- The remote these commands leave behind keeps gh's canonical URL. Gitsby will not guess which of your host aliases serves that account: it would have to infer your setup from `~/.ssh/config` and probe each candidate, and a wrong guess silently points a repo at the wrong key. Reporting the identity and leaving the URL alone is the honest version. Anyone who wants an alias can pass a full URL to `repo connect`, which never involves gh at all.

- The ssh identity is probed with the command git itself would run, not a bare `ssh`.
	- `core.sshCommand` is the usual way to keep two accounts apart on one machine: set per repo (often through `includeIf` on the path), it picks the key without any host alias, so every remote stays a plain `git@github.com` URL.
	- A bare probe cannot see that. It answers for ssh's default key while git pushes as somebody else, and the two wrong halves agree often enough to read as a clean bill of health - the check passed most confidently in exactly the setup it exists for.
	- `GIT_SSH_COMMAND` beats `core.sshCommand`, which is git's own precedence. The value is split, never re-shelled: config is not a place to run code, so a quoted path falls back to a plain probe instead of misparsing. Answering "unknown" is safe; answering with the wrong name is not.
	- The same command backs the fetch and the remote probe. Both used to force a bare `ssh` for the connect timeout, and because `GIT_SSH_COMMAND` outranks `core.sshCommand` that silently overrode the repo's key - a private repo only that key can read looked like being offline. A quoted command is the exception: gitsby can't add the timeout to it without re-shelling, so the fetch leaves it to git and goes without one.
	- A command only a shell can read goes the same way as a quoted one: a variable such as `$HOME`, a backtick, `~user`, a backslash, or a `;` or `|`. Split as typed, `$HOME/.ssh/key` reached ssh literally, and ssh offered its default keys. A leading `~/`, or a lone `~`, is still split, and goes to ssh with the home folder expanded, as git's shell hands it on. ssh expands `~` in `-i` but not in `-F`, so a `-F ~/...` passed as typed named no file.
	- `GIT_SSH` names one program, which git runs only when neither command is set. The probe runs it too. The fetch leaves it to git, since a `GIT_SSH_COMMAND` added for the timeout would outrank it.
	- PuTTY's `plink` takes no `-o`, so a command git knows as PuTTY's, by its name or by `GIT_SSH_VARIANT`, goes without the timeout. The probe leaves its account unknown rather than asking plain ssh, which may hold another key.
	- The timeout is three `-o` options after the command's own words. `ConnectTimeout=3` ends at the server's banner, so a server that sent its banner and then nothing held the fetch until it was killed. `ServerAliveInterval=10` with `ServerAliveCountMax=3` gives up on a server quiet for 30 s, the key exchange included, which is the same limit an http fetch has. sshd answers those keepalives itself while git packs, so a slow fetch doesn't trip it. ssh keeps the first value it reads, so an option the command sets itself wins, and one from `ssh_config` doesn't.
		- The identity probe also ends ssh itself, 5 s past those limits, for an ssh that ignores them.
		- Windows' own OpenSSH (9.5p2) never exits once it has written to a stderr that is a pipe, even after it gives up on the server (Win32-OpenSSH#1427). To NUL or a file it exits as it should. So on Windows the identity probe and the remote probe read what ssh and git said back from a temp file rather than a pipe. The fetch's stderr is NUL already. A command that writes to gitsby's own stderr, such as `br prune`'s ask of origin and every step, gets whatever the user gave gitsby, as git run by hand would.
	- An `ssh://` URL's port goes to the identity probe and the `ssh -G` read as `-p`, after the command's own words, the way git hands it to ssh for the fetch.
	- The `ssh -G` read takes the command's words only when its program is ssh. A wrapper such as `autossh -M 0` or `tsh ssh` has words of its own, and ssh read them as the host to look up.
	- The key named in the identity line comes from the same place, so the line cannot report the right account beside the wrong key file. Half-right is worse than either half alone: it invites you to trust whichever half happens to be wrong.

- Which account you act as is decided by the folder you are in.
	- People who have two accounts almost always have a folder per account already. That existing habit is the configuration; asking them to restate it per repo would be asking twice.
	- One account is resolved per run and applied to everything at once - gh, git's credentials, the ssh key, and the commit identity - because a run that pushes as one person and commits as another is the failure this exists to prevent.
	- Resolution order, most specific first: `GITSBY_ACCOUNT`, then `gitsby.ghAccount` in git config, then the config file's folder rules, then the owner of the remote. Finding none of them is the ordinary single-account case and changes nothing.
	- The folder that decides is the one the command is about, which for every command but `repo clone` is the one you are standing in. A clone's repo lands somewhere else, so it resolves against its destination instead. Decided 2026-08-19, after the earlier behavior turned out to read the current directory for it as well.
		- Only the config file's folder rules can answer for a destination. `gitsby.ghAccount` answers for the repo it is set in, and an `includeIf` keyed on gitdir cannot be asked about a repo that does not exist yet - so the surrounding repo's value is skipped rather than allowed to follow the clone out of its own tree.
		- The remote's owner is skipped too. That step reads "this repo is mine, so act as its owner", which holds for a repo you already have and for one you are about to create, and does not hold for a copy you are fetching of someone else's. Among the options - guess from the cloned URL, guess from the surrounding repo, or decline - we decided to decline: with nothing configured for the destination, gh stays on its own account, which is the no-configuration promise.
	- Zero configuration stays the default case, and it is why the remote's owner is consulted at all: that fact is already knowable, so a single-account setup never notices the feature exists.
	- Everything degrades to silence. Unset keys, a missing or unreadable or empty token file, no config file, no gh at all: each falls back to gh's own account rather than failing. A checkout that was never set up this way still has to work, and a pipeline must not break on a box that has not been prepared.
	- Only when the account can be named *and* its token is held. An org or a fork we have no account for is ordinary, and is left alone rather than refused: `owner != your login` is the normal case for contributing to anyone else's repo, so asserting on it would fire constantly and wrongly.
	- Reads get this as well as writes. A `pr` listing against a private repo the active account cannot see fails the same way a write does.
	- The choice is named in the identity block, not silent. Picking an account is still a change of who you act as, and this is a tool that shows its plan before acting. `--any-identity` turns it off along with the mismatch check.

- Gitsby does have a config file, and it is deliberately not a git config file.
	- The earlier decision was the opposite - `includeIf` on the repo path already selects the ssh key and the commit identity, so a second config system looked like a second thing to keep in step with reality.
	- What changed the answer is that folder rules are the point. `includeIf` can only say "when you are here, read this"; it cannot be listed, checked, or explained back to you, and writing one block per account per machine by hand is the chore the feature exists to remove.
	- So the file owns the mapping and `account apply` generates the `includeIf` blocks from it. There is still one source of truth, and plain `git` outside gitsby follows it.
	- The file is [SHCL](https://github.com/yottacore/shcl), read and written through its Go module: `key: value`, one block per account.
		- The flat `key = value` layout, hand parsed, was the right call while two script builds had to agree on every line of it. With one implementation, a real format buys blocks, comments that survive an edit, and a writer that cannot drift from the reader.
		- The flat layout is still read as it is. The first `account set` on such a file rewrites it whole in the current layout, comments kept. The frozen 2.x scripts cannot read the result; that is the cost of moving, and they are frozen.
			- Since 2026-11-07, a flat file is converted on the first run that reads it, the same way as an SHCL 2.x one, and kept as `config_backup_<date>-<time>_format-flat.shcl`. Only a file whose every line v2.1.0 could read: blank, a comment, or `key = value` with `protocol` or an `account.<name>.<key>` key, and no `Format` line or 2.x footer. Any other file is read as it is, and the first `account set` rewrites it.
			- Since 2026-12-03, it's converted only when every setting reads the same from the new file, per [Old accounts file lines](#old-accounts-file-lines). Otherwise it's kept flat and read as it is, the notice names the line, and `account set` refuses until it's fixed, since its rewrite would read the value wrong too.
		- A save goes through the module, which writes back every line the edit didn't touch as it was. A few edits can't keep the lines around them, such as a key added under a dotted line. Those save the whole file in the module's canonical shape, with tabs and lower-case keys, and the plan says so before the prompt. The keys are documented in lower case since that is how a new one is written.
		- A file created from nothing gets a header naming the keys and the footer `shcl init` writes, naming the format and where its syntax lives.
		- When a new SHCL major changes what some lines mean, a file from the old one is converted on the first run that reads it. The file as it was is renamed beside itself as `config_backup_<date>-<time>_format-v<N>.shcl`, and a new one is written in its place through the module's own migration, comments kept. The run says so on stderr, even under `-q`.
			- The old format is known by the footer's `Format` line, or for SHCL 2.x by its own footer. A file with neither was typed by hand to the current docs, and is read as current and left alone.
			- The module before v3.0.0-beta1 stamped the same Format 3 line but read a backslash in double quotes as an escape. Since 2026-11-07, a Format 3 file last written before the installed build moved (2026-11-06 19:37 PST, a constant in cfgformat.go) has those values re-spelled the same way, kept as `config_backup_<date>-<time>_format-v3old.shcl`. The time is read before anything writes the file. Nobody else ran a build from that module, so the time is a safe tell. Since 2026-11-18 the time also has to be no earlier than the first module gitsby pinned on that line (2026-09-24 12:49 PDT), so an older file, or one with no real time, as a Nix store gives, is read as it is. Each kept copy has the file's own time, so a copy moved back reads as the file did.
			- The module is asked first, so a later one that converts a file itself leaves nothing for gitsby to do.
			- In a 2.x value, a quote anywhere opened a run to the matching quote or the end of the line, so a `#` or `,` after it was text, as in `O"Brien#2`. The module ends such a value at the `#`, or splits it at the `,`. Since 2026-11-18, gitsby puts such a value in quotes before the module converts the file, and then checks each line's comment and list reading against 2.x's. A line that still differs keeps the file as it is, and the notice names the line.
			- 2.x read each byte of a value that isn't UTF-8 as U+FFFD, and the module keeps the byte. Since 2026-11-18, gitsby writes U+FFFD in its place before the module converts the file, so the value reads as 2.x read it. A comment keeps its bytes.
			- Since 2026-12-03, the whole converted file is read back and held to how 2.x read the old one, every value of every block, list items and line 1 included. Any value that reads differently keeps the file as it is. [Old accounts file lines](#old-accounts-file-lines) has each kind of line.
			- Where the file can't be replaced, it is read converted for that run, and `account set` refuses. An edit would mix the two formats in one file.
			- The tests use files the old format's own writer made. The last gitsby build on SHCL 2.x is compiled from its commit, writes a file, and the current build has to list every account the way it did. The 2.x module is in go.mod for the tests only and never reaches the binary.
	- `gitsby.ghAccount` in git config still works and still wins, for a single repo that wants to answer for itself.
		- What `account apply`'s fragments set is left out, for this key and for `gitsby.ghTokenFile`. A fragment copies the accounts file, which gitsby reads itself, so all it can add is a value `account set` has changed since. Only plain git reads the fragments, and `account set` says to run `account apply` again for it. Decided 2026-11-20.
	- `gitsby.ghTokenFile` in git config still works, but only as a fallback. The account's own `tokenfile` comes first, as it did in 2.1.0.
		- The accounts file is where an account is set up, and `account list` shows what it holds. A key left in a global git config from an older setup would otherwise override every account's token without showing up there.
		- `account apply` writes each account's `tokenfile` into that account's git config fragment under this key, so the two agree unless one was set by hand.
		- The key is read from global and system git config only, never a repo's own. A cloned repo could otherwise name any readable file and have it loaded as a token.
	- `gitsby.ghTokenFile` and the per-account `tokenfile` name a token for an account gh has never been logged in as, for a machine set up by copying files rather than by authenticating. gh's own store is consulted first, so a rotated login is never shadowed by a stale token on disk.
	- Paths are compared canonically, never as text. The Bash build sees `/c/x` where the PowerShell build sees `C:\x`, and a rule that matched in one build and not the other would be worse than no rule at all.
	- Paths are *displayed* the way the platform spells them, which on Windows is not the canonical form. Every path on screen goes out with backslashes and an upper-case drive letter there, so a folder rule and the directory it claims read as the same place instead of two. The canonical form stays internal, where the matching happens.
	- A `path` rule is absolute or it is ignored, and an ignored one is listed with the rest. A value starting with `~`, `${HOME}` or `%USERPROFILE%` counts, since it is expanded before anything is matched. Decided 2026-09-14.
		- A relative rule has nothing to be relative to once it is in a file. gitsby measured one from wherever a command ran. git measures `./` from the folder holding the git config, usually home, and matches any other relative folder as a run of names anywhere. So `path: .`, the natural thing to type in the folder you mean, bound every repo under home in plain git and matched nothing in gitsby.
		- `account set` reads a relative path the way any command-line path is read, from the folder it runs in, and writes the absolute result. The plan shows that value before the edit. The file keeps no record of where a value was typed, so the loader cannot do the same.
		- `~name` is ignored too. gitsby expands only a bare `~`, and git expands another user's home, so the two would disagree.
		- `tokenfile` and `sshkey` are held to the same test, and `account set` writes them absolute the same way. A relative token file was read from the folder a command ran in, and ssh read a relative key from each repo's own folder, so a file inside a cloned repo could pick either. A relative `gitsby.ghTokenFile` in git config reads no token. Decided 2026-09-15.
	- A folder rule is plain text, and `account apply` escapes `*`, `?`, `[` and `\` so git reads it that way too. git matches an includeIf as a pattern, so `path: ~/d*` bound `~/dev` in plain git and nothing in gitsby. Listing such a rule as ignored was the other option, and it would have dropped a rule for a real folder like `[archive]` that gitsby matched fine. Decided 2026-09-15.

- A token, not a key, is the way to hold two accounts - and gitsby says so without taking the choice away.
	- The conventional answer is a key per account plus `~/.ssh/config` host aliases, which then have to be baked into every remote URL. It works, and it spreads the account across three places that can disagree.
	- Over https, git can authenticate with the same token gh already stores. Gitsby supplies it through the environment for one command, so nothing is written and a killed run leaves nothing behind.
	- `repo url` converts an existing remote, because that is the only thing standing between an ssh repo and a token. Only the URL changes.
	- `repo url` goes by transport. A remote spelled with an ssh host alias already uses ssh, so `repo url ssh` leaves it alone. The alias may name its own key, and rebuilding the URL from the real host would trade that key for ssh's default.
	- Keys remain fully supported, and `IdentitiesOnly` is set with them: without it ssh offers every key the agent holds and the server takes the first that authenticates, which on a two-account machine is a coin toss.
	- Anything the user set themselves - `GIT_SSH_COMMAND`, `core.sshCommand` on the repo, a repo-local `user.email` - outranks a folder rule. A folder rule is a default, not an override.
	- The suggestion to convert is one line, shown only when it would actually help, and `protocol = ssh` retires it. Advice you cannot turn off is noise.

- `raw` is a noun, so the tools it fronts stay out of the command namespace.
	- `gitsby git ...` would have read better and cost more: `git` and `gh` would become reserved words in the command slot forever, and anything else needing verbatim passthrough later would have no home.
	- Everything after the tool name is the tool's, verbatim. Our own options have to come first, because past that point a `-q` is git's flag and not ours.
	- The PowerShell build cannot get those arguments from its own parameters: the binder claims `-m`, `-q` and friends wherever they appear, so `raw git commit -m "msg"` would arrive rearranged. It reads the process command line instead, and refuses rather than guessing when that is unavailable.
	- stdout belongs to the tool alone and the exit code is passed straight back, so a script can pipe it. The one line naming the account goes to stderr, and `-q` silences it.
	- The tools are a fixed list: git, gh, tea, glab, lazygit and tig. Each is a git host CLI that takes a token from the environment, or a front end that runs git underneath, so acting as the account means something for every one. An open slot would hand the token to any program typed there. A tool that reads neither, like gitui on libgit2, would look like it ran as the account and wouldn't.
	- Where gitsby can tell a tool will act as somebody else anyway, as with tea before 0.11, it warns. `-q` refuses instead, and `--any-identity` runs it with no account applied.
	- The account is the one of the repo the tool works in, which isn't always the folder `raw` started in. git's `-C`, `--git-dir`, `--work-tree` and `--bare`, tig's `-C` and lazygit's `-p`, `-w` and `-g` are read the way each tool reads them, and gitsby's own git calls for the account run there. With `GIT_DIR` set, the repo is where the git dir is, the same place the `includeIf` rules from `account apply` look. That goes for every command, not only `raw`.
	- glab takes a repo only from a remote on the host `GITLAB_HOST` names. When `origin` is on the account host's `ssh.` name, as on gitlab.gnome.org, `raw glab` sets `GITLAB_HOST` to that name and `GITLAB_API_HOST` to the account host, glab's own setting for a git host apart from its API. `pr` passes the repo with `-R` instead.
	- A tool on PATH that leads back to gitsby would start it again, with no end. So `raw` walks PATH itself and passes over any entry that is the running binary, by link or hardlink. A wrapper script can't be seen that way, so `raw` adds itself to `GITSBY_RAW_ACTIVE` for everything it starts: the tool's name and a short hash of its path, the folder and the arguments. A `raw` whose tool file is already on that chain with the same folder and arguments was started by that file, so the file is a wrapper. It passes over it and takes the next one on PATH, which is the tool the wrapper meant to run, and does no account work of its own, since the `raw` above already did. It refuses only when no other is left. While gitsby is only checking a tool before the handover, the chain ends in a probe mark, and a `raw` started under it passes over any tool file on the chain whatever its arguments, and hands over with no account work or probes, so probes can't multiply. Any other nesting runs as it would under plain git, such as a hook calling `gitsby raw` under `raw git commit`, or an alias or a lazygit command that runs `gitsby raw` again. A loop with new arguments each time stops at 16 levels deep, which no real hook stack reaches.

- Commands that hand a branch to someone else's deletion must park work first.
	- `pr ok` removes the branch local and remote. Anything not pushed is outside the pull request, so merging it would drop that work from the branch it lived on.
	- We decided `pr ok` refuses rather than auto-pushing. Pushing and immediately merging would land commits nobody reviewed, which defeats the point of proposing a change for review.
	- `pr create` is the opposite case and does park work automatically: publishing is the whole intent, and nothing is being deleted.

- Offline is split by what a command is for, not handled once for all of them.
	- A command that means something locally runs and reports what it skipped: `pullcom` commits, `br create` and `br hotfix` make the branch, `br switch` switches, `br merge` merges. Each one names `sync` as the way to publish afterward.
	- A command that exists to publish refuses before the plan is shown: `sync`, `pr create`, `pr ok`, `release`. Reporting success having sent nothing is worse than a hard failure, and failing halfway through on raw git output is worse than refusing up front.
	- Offline is the state the pre-command fetch discovers, not a flag you pass. `--no-fetch` declines the incoming round trip - a reasonable thing to want against a reachable remote - so it does not stop a push. The cost is that it also declines the check, so a push while genuinely offline fails with git's own message.
	- A fetch that reached origin and then failed on a submodule, under git's on-demand default for `fetch.recurseSubmodules`, isn't offline. git fetches submodules only after origin's fetch has worked, and names the ones that failed under a heading gitsby reads with `LC_ALL=C`. The run warns and goes on (2026-11-21).
	- `--offline` was accepted as an undocumented third spelling of `--no-fetch`, which made the word promise something the option never did. Among the options - leave it, make that one spelling refuse outgoing traffic too, or drop it - we decided to drop it and refuse it by name, pointing at `--no-fetch`. A flag that stops the pushes would only let someone simulate a state the fetch already discovers on its own, and nothing but the source ever documented the spelling.
	- Two places need more than a skipped push. `br merge` holds back the remote branch delete until the merge is published, because until then origin's copy is its only ref to that work. It keeps the local branch too, since `br prune` looks for what to clear among local branches. The hotfix back-merge normally merges `origin/<default>` (correct after `pr ok`, which lands server-side); offline that ref is the stale one, so it falls back to the local branch.

- The one command that publishes a directory shows what is in it first.
	- `repo create` and `repo connect` from a plain directory list the files before asking. Everything else in the tool previews what it touches; this is the step where a stray `.env` or private key becomes public.
	- The list has to be git's own answer, not a directory walk, or it would name files `git add --all` will skip and miss the exclusions that matter. A throwaway git dir outside the work tree asks git the real question and writes nothing into the user's directory - which is the point, since answering "n" must leave it untouched.
	- From a repo with no origin, they list the whole tree the first push sends, from the repo's own index: what was committed before, less what `git add --all` deletes, plus what it adds. The status block shows an untracked folder as one line, which hid a `.env` inside it.
	- With origin set, `repo connect` commits and pushes what's new, so its status block names each file in an untracked folder. What was pushed before isn't listed again.

- The Bash and PowerShell scripts are frozen. The Go build in `src-go/` is the implementation that moves.
	- Both scripts stay in the tree, read-only, as the behavioral reference the port is measured against. Only a production hotfix reopens them.
	- Among the options considered, we decided that keeping three implementations in step triples the cost of every change and leaves the newest one nothing to be checked against - a reference that moves is not a reference. Pinned at 2.1.0 behavior, the scripts give the port something byte-for-byte to compare against.
	- The Go build keeps the whole 2.1.0 command surface. Where a command is renamed the old name stays as an unpublished spelling, so nothing that works today stops working. It may add a command or two of its own.
	- Byte-identical output stays the test for everything that has not deliberately changed. A rename moves help and error text on purpose, and those cases are carved out explicitly rather than left to read as regressions.

- `update` became `pullcom`, and `br land` became `br merge`. The old spellings keep working, permanently.
	- `update` said nothing about direction, and read like it updated gitsby itself. `pullcom` names both halves in the order they run - the ordering decision above, made visible in the name.
	- `sync` kept its name. It was never unclear on its own; the pair was. Two words that read as synonyms, with no hint which one publishes, and renaming one end settles it.
	- `merge` is the word people reach for before they learn `land`. `land` stays as a spelling, and stays the vocabulary the rest of the tool uses for the act itself.
	- `pullcom` also answers to `update`, `pull`, `pullc`, `pullco`, `pullcomm` and `pullcommit`. This is the only prefix ladder in the tool, and it earns the inconsistency: the command you type all day, with a tail nobody recalls exactly. Nothing else is prefix-tolerant, and the fix for that is not to spread it.
	- `finish` was considered as a second name for `br merge` and rejected. It overclaims - merging to `dev` still owes a release - and under a permanent-alias promise every spelling is forever.
	- Go build only. The scripts keep the names they shipped with and stay the reference for everything the rename does not touch.

- `whoami` shows the identity block on its own. It also answers to `who` and to `identity`, the name it was built under.
	- `status` already answers "who does this act as", but buried under branch and working-tree state you did not ask about. `account list` answers a different question - what is configured, everywhere, rather than what applies here.
	- `whoami` over `identity`: the command is a question, and `identity` is a noun. Every shell already has a `whoami` meaning exactly this, so the name needs no explaining. `identity` is still the word for the block it prints, which is why the block keeps it.
	- The same lines `status` prints, from the same code, so the two cannot drift apart. That includes the rule that the Account line appears only for an account asked for or configured, never one merely inferred from the remote's owner.
	- It answers outside a repository too. Which account a folder belongs to is worth knowing before there is anything in it, which is exactly when you are about to clone or create.

- The CI/CD stack follows the implementation into Go, rather than becoming cross-platform PowerShell.
	- Among the options considered, PowerShell was rejected for the stack. A single pwsh engine would have retired the hand-synced Windows copy, but only the interpreter is portable - the stack still shells out to git, gh, shellcheck, markdownlint and the rest, so the glue changes syntax without changing what it depends on. It also adds an interpreter that has to be installed, where Bash is already present everywhere the project builds and Go needs nothing at all.
	- The test suite was the specific reason. It fakes `gh`, `git` and `uname` by writing shebang scripts onto PATH, which a process launched from .NET cannot execute on Windows - so a PowerShell port would have traded one platform trap for a new one.
	- What stays as it is: the demo gif generator, already portable and pinned byte for byte to a font stack and an optimizer, and the lint stage, genuinely better expressed as a shell pipeline than as compiled code.
	- Done as of 2026-08-18. `cicd-win.ps1` is deleted, one Bash engine runs every stage, and the Go toolchain is required rather than probed. The remaining Bash is the pipeline's own, not the product's.

- Pushes to `main` are gated by a pre-push hook that runs `cicd/cicd.bash --merge-gate` on the pushed commit, and `--gate` before 2026-10-25.
	- Among the options considered, gating the working tree was rejected, though it is the usual hook default. Uncommitted edits are routine here, and a push names commits, not a tree. Each pushed commit is checked out in a detached worktree at `.git/gitsby-gate` and checked there. That also gets a branch pushed from elsewhere right.
	- The hook is a file in the repo's hooks directory, written only by `--install-hook`. `core.hooksPath` was rejected: it replaces the whole hooks directory, which switches off any hooks already there, and it cannot be committed anyway. The install refuses to replace a hook it did not write, and refuses while `core.hooksPath` is set.
	- Only `main` is gated (2026-09-24). Other branches are work in progress and go out without it. A delete has nothing to check, and a tag points at a commit the push to `main` already gated. A commit whose `cicd/cicd.bash` has no `--gate`, such as the v2.1.0 tag and hotfixes cut from it, is pushed with a note rather than refused. One with `--gate` and no `--merge-gate` gets the `--gate` it had.
	- A push to `main` whose changes are all in the paths `MERGE_GATE_SKIP` in `cicd/config.bash` lists, docs and art no build reads, goes out without the gate, with a note. The list is read from the pushed commit, so a change to the list is itself gated. The diff is between the remote's `main` and the pushed commit. A new `main`, or a remote commit not here, is gated.
	- The gate is `--merge-gate` since 2026-10-25: every check of a plain run, the other boxes included, with nothing synced, dogfooded, published or rewritten. Before that it was `--backlog-run-quick`, which `--gate` names: stage 1, the unit tests, and the regression, fuzz and compatibility suites against a build of the commit, through the same functions the full run calls, so the two cannot drift apart. A lint tool that is not installed warns and is skipped, as it is in the full run. Making it fatal in the gate alone was rejected for that reason. Since 2026-10-25 it runs in the pinned image where docker works, like a full run.
	- git hands a hook the checkout it pushes from, through `GIT_DIR`, `GIT_WORK_TREE` and `GIT_PREFIX`. The hook drops them before anything else, or its git calls and the unit tests would act on that checkout instead of the gate worktree.
	- Accepted cost: The gate runs the pushed commit's own pipeline and unit tests, as running the pipeline on that commit would. A push to `main` takes as long as a full run, about 50 minutes. `git push --no-verify` is how to push to `main` without running it.

- A GitHub Actions workflow, `.github/workflows/macos.yml`, builds and tests on GitHub's hosted Macs, Intel and Apple silicon, on each push to `dev` and `main` and on each pull request.
	- It is an extra check, not a gate. Nothing waits on it, and nothing is published from it. `cicd/cicd.bash` stays the one pipeline, and its stage 7 still tests a real Mac over ssh.
	- Hosted runners otherwise stay out, so the project leans on any one git host as little as possible. This one was asked for on 2026-10-22, for macOS only. No Apple silicon Mac is on hand to test on, and the hosted one costs nothing for a public repo.
	- It runs what stage 7 runs on a Mac, `go test` and `cicd/test.bash` against the build, plus a smoke test of the binary. It uses nothing from `cicd/` but the suite, so it can't grow into a second pipeline.

- The frozen builds live in `legacy/`, holding the deliverables alone - both scripts and the four installers of that era. No copy of the pipeline went with them.
	- Among the options considered, copying `cicd/` into `legacy/cicd/` was rejected. The v2.1.0 tag is a better hotfix tree than any copy: it holds the scripts, the pipeline that built them and the installers all in their original places, wired to each other and unmodified. A copy would have needed its config edited - no dogfood, no publish, no demo, different lint globs - so the thing reached for during a hotfix would no longer have matched what shipped.
	- Rot argues the same way. In a few years the old suite may not run from either location, and a rotted copy at a tag is inert where a rotted copy in the working tree keeps surfacing in greps, lint globs and reviews.
	- So a hotfix starts at the tag, ships from its own branch with its own tag, and is never merged back to `main` - those paths do not exist there.
	- What keeps the six files in the tree at all is the port, not hotfixes: they are the reference this build is compared against. When that comparison retires, they can go, and the tag still holds them.

- `parity.bash` was kept and repointed rather than dropped. It used to compare the two scripts against each other; it now compares this build against the frozen v2.1.0 one.
	- That is the backwards-compatibility question, and it is the one still worth asking. The behavioral suite asks "is this correct?" of one build at a time, so it passes while two builds quietly disagree about the same input - which is what every port defect that reached users actually was.
	- The PowerShell build is not a third leg. The two scripts were proven identical to each other at v2.1.0, so agreeing with one is agreeing with both, and a third leg would only add an interpreter to find.
	- It also checks that `update` and `br land` still route where they always did, under both spellings. A permanent alias is a promise, and promises get checks.

- The installers stayed - one Bash, one PowerShell - and now install a binary rather than a script.
	- The PowerShell one was reconsidered, since what it installs needs no PowerShell. It was kept because PowerShell is the only shell every Windows machine already has: without it, installing on Windows would need Git Bash or WSL first, and nothing would put the install directory on PATH. It is the only piece of PowerShell that still ships, and PSScriptAnalyzer came back into the lint stage with it.
	- `--arch` became real. It was accepted and ignored while one script ran everywhere; it now picks which published binary to fetch.
	- `--ref` became `--tag`, because what it names is a published release rather than any git ref. Both old spellings still bind, like every other retired name.
	- `--release dev` takes the newest release, pre-releases included, and a full release ranks above pre-releases of its own version. It installed the tip of a branch while gitsby was a script, and was refused from the port until 2026-11-20. A branch has no build, and testers of a release candidate needed a one-liner, so it came back with the meaning the other installers give it. With `--tag` it's refused, since both pick the release.
	- `--release stable` is the default, the newest full release.
	- The PowerShell installer also takes the Bash one's long options, with the value joined by `=` or apart, so a flag copied from one works in the other.
	- A system install that can't write its folder is refused before the plan, not found out after the download. Elevating was rejected: the `iex` and script block forms have no file to start again as administrator.
	- Every route is a release asset, so every route is verified. The unverified branch of the plan no longer exists, and where the checksum can't be fetched or can't be computed the install stops. `SHA256SUMS` is fetched before the plan is printed, because it is what says whether this platform has a binary at all - and it names the ones that do when this one doesn't.
	- The contributor setup scripts were dropped rather than ported. A Go checkout needs only Go, and the three commands that do it are in the README.
	- Each installer's `--version` is the date of its newest History entry, and the suite checks that the two match. A version number bumped by hand would drift the way the scripted builds' `thisVersion` did (2026-11-20).

- FreeBSD is a published platform.
	- The installer had to answer for a platform with no asset either way. Adding one costs a line in the target list - the module is pure stdlib with no cgo, so every target cross-builds from one box - which is cheaper than documenting an exception.
	- OpenBSD and NetBSD are still that exception. They fall through to the build-from-source message, which names the platforms the release did publish.

- macOS is published as one universal binary, `gitsby-darwin-universal`, in place of one per CPU (2026-10-03).
	- Both installers take it on any Mac, so there is no CPU to detect. A shell under Rosetta reports Intel on Apple silicon, and can no longer pick the slower build. `--arch` there is noted and changes nothing.
	- lipo only exists on a Mac, so `cicd/utility/macho-universal.bash` writes the file, the same one dogfood uses. Each build goes in unchanged, at a fixed 16 KiB alignment, after a header that names only CPU, offset and size. The same two builds always make the same file, so the release still rebuilds to its published checksum.
	- The release proof runs only the binary for the box cutting it. From Linux, the Mac file is downloaded and checked against `SHA256SUMS`, and the joiner refuses a build that is not 64-bit Mach-O or repeats a CPU.

- The version lives in the tag and nowhere else.
	- The scripted builds each carried a `thisVersion` string by hand, and a release rewrote both. They had drifted before, which is why phase 1 compared them.
	- A Go build takes its version from `-ldflags` at build time, so there is nothing in the source that can disagree with the tag. Cutting a release edits two files, neither of them source: the changelog heading, and the Windows resource below.

- Releases are built by the pipeline's own scripts, not by goreleaser.
	- The build is already byte-identical from one set of flags, and a release can be rebuilt from its tag to its published checksums. goreleaser adds its own stamps and defaults, and each would have to be turned off to keep that.
	- Its real gain is packaging - `.deb`, `.rpm`, Homebrew and the like - and packaging is its own deferred decision. If a packager is ever adopted, it gets weighed then, for that job alone.

- Windows binaries carry an icon and version details.
	- A pure Go build links no resource, so Explorer showed the default blank icon and an empty Properties tab. Among the options - `goversioninfo` from a generated spec, or writing the COFF resource by hand to keep the zero-dependency character - we decided on the former: a malformed hand-written resource links cleanly and fails only on the machine that runs it, which is not something a Linux box can disprove.
	- The `.syso` files are committed rather than generated during the build. They are linked into binaries whose checksums we publish, so rebuilding a release from its tag must not depend on a tool being installed - the same reasoning that put `-buildvcs=false` in the build flags.
	- Which means they carry the last released version rather than the working tree's: a file that changed with every commit could not be a committed file. A release stamps them with the version being cut, in the same commit as the changelog heading, and the pipeline checks the committed ones against the newest tag.
	- The `.ico` is a committed asset too, not a build product. Image encoders differ between versions, so regenerating it is a hand step (`gen-winres.bash --icon`) run when the logo changes, and nothing gates on reproducing it byte for byte.

- A diagnostic explains itself in the reader's vocabulary, and offers its fix as a command.
	- The identity block's unapplied-account notes, read on a real Gitea repository, raised more questions than they answered: which token, applied to what, what the quoted string even was, and what a "forge" is. Among these options, it was decided that the block must answer all four without the reader knowing anything about how gitsby resolves accounts.
	- "Forge" is gone from the whole tool: what it prints, its docs, its code and its suites. It is a word for people who already know the answer. The status line is `Git host`, and the notes name the host outright wherever they can.
	- `From:` says what the name *is* and which of several possible sources produced it, rather than repeating the name already on the line above. That was the question the old wording could not answer.
	- Every note names only what is actually on screen. `Kept:` pointed at "the SSH and Author lines" whichever half of the account applied, which sent readers looking for an SSH line that was never printed - a second thing gone wrong, apparently.
	- Advice that can be a command is a command. `Fix:` names `gitsby account set <account> <key> <value>`, which makes the edit itself, rather than a config line to retype. It cannot be mistyped and cannot name a key the parser does not take, which the advice had already done once.

- `account set` writes the accounts file, but the diagnostic never writes it unasked.
	- The obvious next step from "gitsby knows the fix" is "gitsby applies the fix", and it was decided against. What gitsby knows is that the account block never named a host - not that the account belongs to the host this repository happens to be on. Applying its token on that inference is exactly the mistake the host field was added to prevent: one host's credential handed to another.
	- So the fix is offered, not taken. `account set` is an ordinary mutating command with a plan and a confirmation, and `status`/`whoami` stay read-only and script-safe.
	- It refuses a key the loader does not read, and a value the loader would drop. A line written past either check lands in the file and is ignored on every load, so the file says one thing and every command does another - the worst of the three possible outcomes.
	- Everything it does not change comes back byte for byte, byte-order mark and line endings included. This file is hand-written and hand-commented; a command that reformatted it in passing would cost more than it saved.
	- A key already present more than once is refused rather than guessed at. `path` and `pathcontains` are repeatable by design, and replacing the first of several would look like it worked and change nothing that is read.
	- It never replaces a file it could not read. Reads pass over a discovered file that can't be read, as if it were not there, since nobody asserted it was. `account set` is the one thing that would act on that absence, so it refuses to create a file while anything is at a place gitsby looks, and names it. Decided 2026-09-14.
		- An unreadable file had read as no file, and the create truncated it. With `XDG_CONFIG_HOME` set, the new file went in ahead of the old one instead and hid it from every later command.
		- The create opens exclusively, so a file that turns up while it runs, or a link to a file that isn't there, is refused rather than written over or through.
	- Two runs never save over each other. Each one reads the whole file and saves it whole, so the later save used to drop the earlier one's key. A run takes a `.lock` file beside the accounts file, reads the file again, and refuses if it changed since the plan read it. Decided 2026-09-15.
		- The lock goes beside the file, not on it, since the save renames a new file over the name. An exclusive create is the one lock every platform has.
		- It is held for milliseconds, so a run that finds one waits three seconds and then refuses, naming the lock. One left behind by a run that was stopped is removed by hand.

- The accounts file lives where the platform in hand keeps one, even where it used to be found somewhere else.
	- Gitsby searched `$XDG_CONFIG_HOME`, then `~/.config`, then `%APPDATA%`, on every platform. That is a Linux convention applied everywhere: a Windows user's file landed under a dot-directory in their profile, a macOS user's outside `Application Support`, and both only because nothing had been found first.
	- Among these options, it was decided that each platform is asked in its own terms and in nobody else's: `%APPDATA%` on Windows, `~/Library/Application Support` on macOS, `$XDG_CONFIG_HOME` on Linux and the BSDs.
	- A platform's variable is read on that platform alone. `XDG_CONFIG_HOME` is set by a desktop session rather than by the person running gitsby, so reading it under Windows let an MSYS shell's leftovers decide where a Windows run looked for credentials; `APPDATA` read under Linux did the same for anything that leaves it set, Wine and Samba included.
	- `~/.config` is itself a Linux spelling by the same measure, so Windows and macOS each have exactly one location and reach for it only where the native one cannot be worked out at all. It was considered and rejected that macOS keep it as a second place to look on the grounds that macOS is a Unix - the argument proves too much, since it would equally reinstate `XDG_CONFIG_HOME` there.
	- That costs a Windows or Mac user upgrading from a version that did search `~/.config` - the file stops being found, and "no accounts file" is a valid state rather than an error, so nothing says so. It was decided the platform's own convention is worth that, and the changelog carries the one-line move.
		- Reversed 2026-11-07: Windows and macOS read `~/.config/gitsby/config.shcl` after their own place, so a v2.1.0 file there is found and converted. A new file still goes in the platform's own place. `XDG_CONFIG_HOME` stays Linux and BSD only.
	- One ordered list answers both questions - where a run looks and where a new file is created - so the file `account set` writes is always the file the next command finds.

- The config file takes any spelling of a path that names the same place, on every platform. `~`, `${HOME}` and `%USERPROFILE%` mean the same thing wherever gitsby runs, and a rule may be written with either slash. One file can then be synced between a Windows box and a Linux one without rules that only half apply.
	- The variables are a closed set, expanded by gitsby itself. A config value ends up in a git credential helper, which a shell runs, so none of this is handed to a shell to expand.
	- A variable this machine does not set makes the rule ignored and listed, never an empty expansion. `path = ${NOPE}/dev` would otherwise become `/dev` and claim every repo on the disk.
	- A drive letter is not mapped across platforms. `C:\Users\pat\dev` read on Linux would name `/Users/pat/dev`, which exists often enough on macOS to match the wrong tree in silence. A rule absolute only on another platform stays ignored and listed, as decided 2026-09-14.
	- `account apply` still writes plain absolute paths into git's `includeIf` rules, since git knows none of these spellings. The synced file stays portable and the generated git rules stay per machine.

- `gitsby upgrade` replaces the installed program with a release, and only when asked (2026-12-24).
	- It downloads with `curl`, as the installers do. Go's own HTTP client was tried first, so that one program wiht nothing beside it would stay just that. But it brings in Go's crypto module, which was taken out in November for what it adds to every run, and it nearly doubled the binary. Windows and macOS come with `curl`, and it's rarely missing where git is. Where it is, the command says so.
	- `~/.curlrc` isn't read, since a setting in it such as `insecure` would apply to the download too.
	- The checksum is worked out in gitsby's own code, for the same reason. The tool that does it goes by another name on each platform. The tests compare it with Go's, and a mistake in it could only mean that a good file is refused.
	- No account is looked up, so a token can't be sent. The request names gitsby, but not its version.
	- Links are built from the release's tag, never taken from GitHub's reply, and a tag that isn't a plain version is dropped. A redirect that leaves https is refused.
	- The new file has to match the release's `SHA256SUMS` and then answer `--version` with the right version, from its place beside the old one. Only then does it replace the old one, by a rename. The installers check the hash too, and the version check is there for a build that can't run on this machine.
	- Windows won't replace a running program, so the old one is renamed aside, under the name `install.ps1` uses. The next upgrade or install deletes it.
	- With no version typed it takes minor and patch releases. A new major version, or a pre-release, is named in the output with the command that takes it. A candidate is upgraded to its own full release, which counts as a patch.
	- Going back to an older release is refused, since that isn't an upgrade. The installers take any release by its tag.
	- In a build from between releases, `upgrade` is refused. Its version can't be compared with a release, and it's usually newer than all of them.

- The check for a new release never installs anything, and it's off until it's turned on in the accounts file (2026-12-24).
	- Installing at startup and asking at startup were both considered, but naming the command to run was chosen. A program that replaces itself while it's doing something else is a surprise, and so is a question in the middle of a commit.
	- The settings go in the accounts file rather than a file of their own. It's the one file gitsby has, and an older build lists the block as ignored and carries on.
	- It runs beside the command and is given 3 seconds from the start. A command that takes longer than the check doesn't wait for it. Offline, one command can wait up to 3 seconds at its end, and then there isn't another try for an hour.
	- When several runs start together, only one makes the check. It takes a lock file beside the note of the last check, and writes down the try before it asks, so the others skip it. If the try can't be written down, there's no check, because otherwise every run would ask.
	- There's no check without a terminal, with the output piped, with `-q` or `--no-fetch`, or on `raw`. There's none under sudo either, since on macOS that would leave a file of root's in the user's cache folder, and no later check could write it.
	- A build from between releases never checks, whatever the file says. Only the version is used to tell, so a build made on a release's own tag counts as that release.
	- `gitsby upgrade` reads the same settings, so it installs the release that the line named. Under sudo it reads root's file, so the line includes the version whenever the defaults would pick another release.

### Old accounts file lines

This is the rule for converting an older accounts file, with one answer per kind of line. A later item in this class names the row it changes.

- A file is converted only when every value of every account reads back from the new file as the old reader read it. Otherwise the old file is kept, the notice names its first such line, and `account set` refuses. A value whose new spelling reads back the same is re-spelled, not refused.

- The check reads the whole converted file through the module, the way every run reads it, and compares it with a reading of the old one. For a flat file the old reader is the one gitsby still has, and a whole-file fuzz compares that reader, and a converted file, with v2.1.0's bash reader in `legacy/`, in the C locale. It leaves out a file with a stray CR, a NUL byte or a non-ASCII key, which v2.1.0's bash and PowerShell builds read differently. For 2.x it's a copy of the 2.x module's reader, since the module stays out of the binary. 2.x is frozen, so the copy can't drift, and a whole-file fuzz compares it with the real module.

- Where the copy can't follow a line, the file is kept. That is always safe, so a line kind no one has asked for doesn't need a converter.

- The notice's Fix is for the kind of line that kept the file, so doing it lets the next run convert, or name the next line to fix. A value the new format cuts gets quotes, a quoted name loses them, `* items` under a key read as one value become that value, and a line 2.x skipped gets a `#` in front. Where that line ended a block in 2.x, the `#` changes how a later line reads, and the Fix names that line. A line further down that the copy can't follow leaves the Fix as it is. `account set` refuses with the same Fix.

| Layout | Line                                                                          | How the old reader read it                     | Answer
| :---   | :---                                                                          | :---                                           | :---
| 2.x    | Blank, or a comment                                                           | Nothing                                        | Converted as it is.
| 2.x    | Only Unicode spaces, such as a no-break space or a form feed                  | A blank line                                   | Written blank, as 2.x read it, since the new format would read text there and end the block.
| 2.x    | A byte-order mark before line 1                                               | Taken off                                      | Line 1 gets what every other line gets, and the mark stays. Each reader takes off only one, so a second mark is line 1's own text, a line with no name.
| 2.x    | `key: value`, with bare names, dotted or not                                  | The value, trimmed of every Unicode space      | Re-spelled where that keeps the value, then converted when it reads the same; otherwise kept.
| 2.x    | A name with no colon, such as `name` alone, dotted or not                     | An empty value, the name trimmed of every Unicode space | Written without the spaces after the name, or with plain ones before a `#`, since the new format keeps a no-break space in the name. Then converted when it reads the same; otherwise kept.
| 2.x    | A comma under a key gitsby reads as one value, such as `name: Doe, Jane`      | One string, in the list's own spelling         | Written in quotes as that string, since the new format reads a list. Kept where no quote fits, such as a string with a backslash or both quotes.
| 2.x    | A comma under `path` or `pathcontains`                                        | A list                                         | Converted when every piece reads the same; otherwise kept.
| 2.x    | A `* item` under a key                                                        | One list item                                  | Re-spelled as a `key: value` value is, then converted when the whole list reads the same; otherwise kept. A byte that isn't UTF-8 is kept, as 2.x kept it.
| 2.x    | A `*` with no space after it, an empty item, or an item with a bare comma     | Nothing                                        | Converted when the new file reads nothing there too; otherwise kept.
| 2.x    | A line with no name, or an indent that matches no open block                  | Nothing                                        | Converted when the new file reads nothing there too; otherwise kept.
| 2.x    | A selector, as in `name[x]` or `key: [a, b]`, a quoted name, or a fence       | By rules the copy doesn't follow               | Kept.
| 2.x    | A name that starts with a digit, `-` or `_`, such as `0: x`                   | A name                                         | Kept, since the new format writes it in quotes and the copy reads no quoted name.
| 2.x    | A line the module drops, with no new spelling                                 | A value                                        | Kept.
| 2.x    | 2 blocks with the same name and value, made so by their `*` items             | One block                                      | Kept.
| Flat   | Blank, or a comment                                                           | Nothing                                        | Converted as it is.
| Flat   | `key = value` with `protocol` or an `account.<name>.<key>` key                | The value, quotes and comment taken off        | Converted when the load reads every setting the same; otherwise kept flat. A byte that isn't UTF-8 is kept.
| Flat   | A vertical tab or form feed around a key or a value, or before a `#`          | A space                                        | Read as a space, so it's trimmed there, and converted as above.
| Flat   | Any other line                                                                | Listed as ignored                              | The file is read as it is, with no notice, and the ignored list names the line.

## Branching model

Gitsby's own repo runs the model gitsby enforces, so the tool is its own first user.

### How the common models compare

| Model | Long-lived branches | Feature branches | Release | Path to the published branch between releases
| :-- | :-- | :-- | :-- | :--
| GitFlow | `master` + `develop` | off `develop`, back to `develop` | `release/*` off `develop`, merged to `master`, tagged | `hotfix/*` off `master`, merged to `master` and `develop`
| GitHub Flow | `main` | off `main`, back via pull request | tag on `main` | not needed - `main` is always current
| Trunk-based | `main` | very short-lived, sometimes direct commits | `release-X.Y` cut from `main` | cherry-pick onto the release branch
| GitLab Flow | `main` + environment or release branches | off `main` | promote downstream through one-way merges | fix on `main`, cherry-pick downstream
| Gitsby | `dev` + `main` | off `dev`, back to `dev` | `dev` merged to `main`, tagged | `hotfix/*` off `main`, merged to `main` and `dev`

### Which model this is

Gitsby follows GitFlow, with the stabilization branches left out.

- Two long-lived branches. Feature work lands on `dev`. `main` advances only through a release or a hotfix, so it always describes published state.

- No `release/*` branches. Those hold a version steady while it stabilizes and `develop` keeps moving, which matters when several versions are supported at once. Gitsby supports one. Cutting the release straight from `dev` costs nothing here and removes a branch type.

- `hotfix/*` branches come off `main`. `main` is what the world sees: GitHub renders the README from it, and the install one-liners are served from it. A correction to published material should not have to wait for a release, and should not have to cause one.

- Feature branches are short-lived and land with a real merge commit. That is also what makes `br prune`'s ancestry test exact.

### Why not GitHub Flow

- GitHub Flow keeps one long-lived branch, so what is on `main` is both the published state and the in-progress state. For software distributed by version those are different things: the README should describe the release people can install, while unreleased work has to live somewhere.

- Among the options considered, we decided the second branch earns its place. `dev` is where unreleased work accumulates, and `main` stays a truthful description of the current release.

### The GitFlow author's caveat

- Vincent Driessen added a note to the original 2010 post recommending simpler models, GitHub Flow among them, for teams doing continuous delivery of a single always-current version.

- That caveat is aimed at applications deployed from trunk. Gitsby is versioned released software with downloadable artifacts and an installer that resolves the latest release, which is the case GitFlow was written for.

- What does not apply is supporting several versions simultaneously. That is the part of GitFlow the stabilization branches serve, and the reason they are left out.

### Hotfix branches

- The `hotfix/` prefix marks a branch that targets `main` rather than `dev`. The prefix lives in the ref name, so it survives a clone and shows up in a branch listing. It is also the name the model already uses, so it reads correctly to anyone who knows GitFlow.

- Landing one merges to `main`, then merges `main` back into `dev`. The back-merge is not optional. Without it the next release either conflicts on the same file or quietly reinstates the superseded text.
	- The back-merge comes before the branch is deleted, so a run stopped part way is run again from the branch, and each step finds its work done (2026-12-04). From `main`, `br merge` names `git merge --no-ff origin/main` on `dev` when origin's `dev` lacks it. `pr ok` of a pull request into `main` that is already merged finishes the back-merge when origin's `dev` lacks it, and checks out only `dev` for it.
	- It makes a merge commit whatever `merge.ff` says. A merge git refuses before it starts is reported as that, not as a conflict. Every `git merge` Gitsby prints for doing a merge by hand says `--no-ff` too, since `merge.ff=only` refuses a plain one of branches that have split (Go `[dgb1b]`).
	- A back-merge that conflicts is backed out, leaving `dev` as it was, and the run warns and still deletes the branch. The run ends on `dev`, which lacks the hotfix, so `git branch -d` would refuse. The delete here uses `-D` when `main` has the merged tip and the branch still points there (2026-12-04).
	- A command of several steps, the hotfix merge and `release` so far, works out what is left from the refs when run again. Its check stops the run after each step that writes, runs it again, and compares the result with a run that wasn't stopped (test.bash `[dg5md]`, `[dg5me]`). `release` stopped before `dev` came up to the release pushes the tag again and moves `dev`, since only asking origin would say whether the tag went.

- A hotfix that changes only documentation needs no version bump, because nothing released changed. Documentation is not versioned with the binary - the README describes the release, and it is served from `main`, not from the tag.

- A hotfix that changes anything else leaves `main` carrying changes that no tag contains, so the latest release may stop matching it. That may warrant a patch release, and landing says so in a note rather than leaving it to be noticed later.
	- What counts as documentation is a guess from the file names: Markdown and text files, anything under a top-level `docs/` or `doc/`, and license files. A wrong guess costs one note too many or too few, never a refusal.
	- A repo that has never tagged a release gets no note. It has no release to fall out of step with.
	- When the comparison can't run, the note says it couldn't tell. Saying nothing would read as nothing changed.
	- Watching one named folder was rejected. The folder was this project's own `src-go/`, so in any other repo a code hotfix said nothing. Naming the folder in config was rejected too, since nothing else here needs configuring.

### Enforcement

- A GitHub ruleset covers `refs/heads/main` and `refs/heads/dev`: pull request required, deletion blocked, non-fast-forward blocked. A second ruleset blocks deletion of `v*` tags.

- Repository admins bypass the pull-request rule, which is what lets `release` push the release merge and the tag directly.

- Nothing in the model asks for that bypass to be widened. A hotfix reaches `main` through a pull request like every other change.

### Repos that have no dev branch

- Gitsby adapts to the repo it runs in. With no `dev`, the merge target falls back to the default branch, so feature branches come off `main` and land back on `main`.

- That is GitHub Flow, and it is the better default for a project with no release cadence. The model above is what a repo opts into by creating a `dev` branch.

See also the release policy under Architecture, which covers how releases are published once `main` has advanced.

## Architecture

### Software stack

- Go for the live build: one binary per platform, nothing to install alongside it.

- The frozen scripts need Bash 4.4+ (for *nix or WSL), and/or PowerShell 7+ (cross-platform).

- Nothing else at run time except `git`, plus the git host's own tool for the commands that need one. That is `gh` on GitHub, `glab` on GitLab, and `tea` on Gitea or Forgejo for every `pr` form, and `gh` for `repo create` and for `repo connect` given an `owner/name` rather than a URL. A host gitsby comes to serve later brings its own tool the same way.

- No state of its own. Everything gitsby knows about a repo, it asks `git` for, so there is nothing to get out of sync and nothing to migrate.

	- The one file it does read is the accounts config, and apart from `account set` it is read-only from gitsby's side: it maps folders to accounts and nothing else. Every value it yields is applied through the environment for the length of one command. See "Gitsby does have a config file" above for why that exception was made.

### UI

The rules these entries lead to are collected in [style-guide_ui-ux.md](style-guide_ui-ux.md). This section keeps the reasons.

- Terminal text, one screen at a time. Output opens and closes with a blank line, and sections are separated by blank lines rather than rules.

- Lists of files are one per line, truncated to the terminal width and capped, so a large working tree cannot scroll the prompt out of view.

- Before anything touches a remote, the display names who you would be acting as: the account the SSH key authenticates as, the connection behind it once host aliases are resolved, and the author that would be stamped on commits. Having more than one account configured is common, and pushing as the wrong one is easy and awkward to undo.

- The account is resolved by asking the host, not inferred from the key filename or the connection - a guess would get believed. When it cannot be resolved the display says so.

- Where the display cannot just state a fact - an account that resolved but did not take effect - it drops into a labeled block under the line rather than growing the line. It was decided that a diagnostic has four separate jobs (what happened, why, what did still take effect, what to type and where), and that a single trailing clause carrying all four is one nobody reads. Each gets its own `Why:` / `Kept:` / `Fix:` / `File:` label, indented under the line it belongs to.

	- Wrapped at a fixed width, not the terminal's. An explanation written to fit reads the same on screen, in a transcript and in a bug report, and a width that moves is one nothing can be written against.

	- Any config key an error or a fix names is spelled the way the file actually takes it, in full. Advice naming a key the parser then rejects is worse than no advice.

	- The path of the file to edit goes on its own labeled line. It is the one thing here that can be arbitrarily long, and folding it into a sentence is what wrecks the wrapping.

	- Where a value came from is named the same way, on its own line, and in terms that can be gone and looked at - the variable, the Git config key, or the account block and its file. "config" alone is ambiguous wherever a program reads more than one.

- A path is printed as it is, never re-spelled to save room. One gitsby worked out itself - the accounts file it found, the directory it is standing in - prints in full, and one that came from the config file prints the way the file writes it. Folding a leading home back to `~` was dropped on 2026-09-16: it shortened one line while the folder rules under it printed in full, and a screen that spells the same prefix two ways costs more than the width it saved. That reverses the display half of the Windows fix which had taught that fold to match either slash.

#### Output sweep

The first 4 of these output rules came back after 2 sweeps, each time at sites the sweep's grep didn't reach. A sweep of the output checks every row, with the search in its second column, not just the sites a review named.

| Rule                                           | What to search
| :---                                           | :---
| `(unknown - why)`, and `(none)`                | Every string literal holding `unknown` or `none found`, not only the quoted word.
| A path on its own labeled line, in full        | Every path, file, folder or origin passed to `usagef`, `usageSubf`, `errorf` or `status`, or joined into a string. Each goes through `nativePath`, or `cloneDirShown` for a clone's folder.
| A config key spelled the way the file takes it | Every `account set` literal in the Go source, which a Go test checks, and every key named in accounts.md, README.md and the changelog's vNEXT section.
| One word per thing                             | Every name for the same thing in output: labels, the accounts file, and the old config formats.
| One name per placeholder                       | The `usages` table in usage.go, which the help and every Syntax line read, and any placeholder written into another message. test.bash compares the README's Commands table with the help.
| A capital after a label's colon               | Every `WARNING:` and `NOTE:` literal and every help line, which 2 Go tests check, and every bold or plain label in the public docs.
| A paste line spelled for the shell it's for    | Every command line printed to be typed or pasted, a Fix line or one inside a sentence. Each is built by `pasteLine`, which spells every word through `typedArg`: PowerShell's quoting on Windows, sh's elsewhere. `shellQuote` is left to Fix lines never given on Windows. A Go test reads the syntax tree and fails on a line built any other way, since a grep missed a form 3 times (2026120313540462).

### Testing

- A regression suite, a fuzz suite and a comparison suite, all against throwaway repos built under a temp directory. None touches the network or a real repo. Alongside them, unit tests inside the module cover the parsing, the folder matching and the string handling, which need no repo at all and answer in milliseconds.

- The fuzz suite asserts three things: no internal crash, no shell or command injection, and that inputs which must be refused exit nonzero and leave the repo unchanged.

- The `gh` paths are covered by a stub on `PATH`, so the GitHub-facing branches are exercised without a network or an account.

- Stage 7 runs only the Go tests on the Windows box. test.bash runs there only when started by hand under Git Bash, and stage 7 runs it on the Mac and the other Unix boxes. Both shell suites have Git Bash handling for that. Path spelling is the recurring trap, and a handful of checks are gated on the platform for that reason rather than skipped.
	- Stubs are shebang scripts, which some Windows tooling locates on `PATH` but cannot start - silently, so a check passes or fails for the wrong reason. The regression suite gives each stub a `.cmd` sibling that hands the body back to bash.
	- The fuzz suite deliberately does not, and skips the affected checks with a printed reason. A `.cmd` goes through `cmd.exe`, which re-parses an unquoted `&` or `>` in an argument - so a vector this suite hands gitsby would partly run for real, and be reported as an injection that gitsby never had. Its glob vectors break the same way. A named skip is worth more than a green that means nothing.
	- Checks that reach a confirmation need it to refuse rather than wait, which `setsid` does where it exists. The Bash installer falls back to `/dev/tty`, so its checks additionally require that open to fail.
	- Every check that measures the *fix* for a defect is run against the build that preceded it before it is kept. A check that passes both ways is a regression guard, and is labeled as one rather than counted as coverage.

#### Edits carried over the pipeline's pull

The rule for putting uncommitted edits back after stage 0's merge from origin and the publisher's pull. Both go through one function, `fStashPopIndex` in `cicd/utility/include/stash-pop.bash`. A new case gets a row here and a check in test.bash.

| Edit | Answer
| :-- | :--
| Staged, in a file the pull didn't change | Back, still staged.
| Staged, away from the lines the pull changed, near or far | Merged back, still staged, on git 2.40 or later. An older git can only patch it in, which refuses within 3 lines of a change, so the run stops as for a clash.
| Staged, on the lines the pull changed | The run stops. Stage 0 backs its merge out and puts the edits back. The publisher keeps them in the stash. Nothing is committed.
| Unstaged, clashing with the pull | The run stops. Stage 0 backs its merge out, puts the edits back and names the files. The publisher leaves the conflicts in the tree and keeps the stash.
| Untracked, where the pull adds a file of that name | The publisher stops, naming the file, and keeps it in the stash.
| Staged, with an untracked file the pull adds in the way | The publisher stops, as above. On git 2.40 or later the tree comes back but the index doesn't, so the staged edit is in the tree unstaged, and only the kept stash still has it staged. An older git puts it back staged.

### Demo

- The demo in the README is drawn, not screen-recorded, and the commands in it really run. They act on a throwaway repo built offline for each render, so the output cannot drift from what the tool actually prints.

- Commit dates in that repo are pinned, and the build the demo runs is stamped with the newest release rather than with the commit it was built from. An unchanged demo therefore renders byte for byte identical from one commit to the next, which is what lets the pipeline replace the committed file only when the demo really changed. The version banner in it names the last release, not the build in progress.

- Among the options considered, keeping the version banner out of the demo was rejected. gitsby prints it above every command's output, so hiding it would take either a switch that only the demo uses or a filter on output this section says really runs.

- The demo is described twice on purpose. `script.txt` is the readable version - scenes, captions, typed lines, hold times - and is the one to edit; the scenario file beside it is the machine version. We decided the readable one is the source of truth, because the parameters that shape a demo are aesthetic judgments, and they are far easier to argue about in prose than in a table of numbers.

- Nothing parses `script.txt`. Keeping the two in step is a habit, not a mechanism - a parser would have to be maintained, and the file's value is that a person can change it without learning a format.

- The demo must not be handed the answer it is demonstrating. Its throwaway world deliberately withholds the environment variables that would supply an identity, so the commit author on screen is the one the folder rules chose and not one exported ahead of them. A demo that cannot fail to look right is showing nothing.

- Where a feature is about context - which folder, which account - the demo has to show that context. That is why the prompt carries the working directory: a scene proving the folder decides who you act as, above a prompt that never names a folder, asks to be taken on trust.

- The confirmation is answered on camera rather than described. The scenes that start and merge a branch run with a terminal on stdin, so the tool really does stop and ask, and the `y` on screen is what let it go on. Drawing a question that was never asked was rejected for the same reason the commands really run: the demo's worth is that nothing in it can be arranged to look right.

- Length is no target. The demo shows the main advertised features in use, and holds each screen long enough to read. A viewer who needs a second loop to get it is fine. The earlier targets, twenty to thirty seconds and then about fifty, each cost a scene or the time to read one. The feature loop runs start to finish, from `status` to `br merge`, before the account scenes. Captions appear whole rather than typed, since typing them was 12.9 seconds of a 67.4-second loop, more screen time than the commands they introduce.

- The scene with the longest output scrolls fast, at about a line per frame, as a terminal prints git's output. The file's size follows its scroll frames, so this kept the file at 6.9 MB, where the default rate made it 11.5. Its plan is read at the question instead, which holds for 3 seconds.

### Release policy

A version whose tag has a suffix - `v3.0.0-beta.1`, or `v3.0.0.rc1` after a dot - is published as a pre-release. A plain `vX.Y.Z` is published as a full release. The tag decides it, with no flag to pass and nothing to remember, because the tag is already the only place a version is written.

GitHub's `releases/latest` returns the newest release not flagged as a pre-release. A candidate sits beside the full release without displacing it.

With no tag, the installers take the newest full release that publishes a gitsby binary. While no full release does, they take the newest pre-release that does, and say so. A full release with a binary always wins by default, so once there is one, a later candidate is installed only with `--release dev`/`-Release dev`, or by naming it with `--tag`/`-Tag`.

- A binary is an asset named `gitsby-<os>-<arch>`, for any platform, not only the one installing. Every machine is then pointed at the same release, and one it leaves out is told what that release does publish. v2.1.0 and older publish the scripts that came before the binaries, so they don't count.

- Newest is the highest version, not the latest listed, so a backported fix doesn't displace a newer line. Two pre-releases of one version go by publish order. A tag's version is its first 3 numbers, so `v3.1.0.rc1` is a candidate of 3.1.0 like `v3.1.0-rc.1`, and `v3.0.0.1` one of 3.0.0. Only `--release dev` compares a full release with a pre-release, and it puts the full one above pre-releases of its own version, so the trap where `1.0.0-rc1` sorts above `1.0.0` can't arise.

- `releases/latest` is asked first, since it is a redirect with no API rate limit, and when its `SHA256SUMS` lists a binary that is the answer. Otherwise the installers read the release list once, which says what every release published. That costs one of the 60 unauthenticated API requests an hour, and an explicit tag needs neither.

This reverses an earlier decision to publish everything as a full release. That one was taken while both installers resolved through the `releases/latest` redirect, which would have left a flagged candidate uninstallable, so the suffix in the tag was the only signal available. The installers fall back to the list now, so the reason is gone.

The first Go publication is a beta, and it was first meant to stay off the install line in the README. But v2.1.0, the newest full release, publishes only the old scripts, so a line that skipped the beta had nothing it could install until 3.0.0. The beta is what it takes until then.

### Automating a release

`cicd/release.bash` does everything around `gitsby release`, which stays the git half: merge `dev` into `main`, tag, push, fast-forward `dev`. The script is a maintainer's pipeline task and wants `gh`, the checksum generator and the working tree - none of which the shipped tool should grow a dependency on.

Three phases, so a failure never leaves a half-cut release:

1. **Prepare and verify**, changing nothing outside the working tree. Resolve the version (argument, else the bump `release` would choose), refuse if the tag exists or the changelog has no `vNEXT` section, run the full pipeline, and cross-build every release target as a compile gate. Nothing here needs undoing, so a target that stopped compiling costs nothing to discover.
2. **Land.** Retitle the changelog's `vNEXT` heading and add a downloads table at the foot of that section, open a PR for it, merge it, then `gitsby release`. The only phase that pushes. The bump goes through a branch and a PR like everything else: committing it straight to the merge target would be the one place this project does to itself what the tool refuses to do for you.
3. **Publish and prove.** Rebuild the per-platform binaries from the tagged commit, create the GitHub release with that changelog section as the body, upload the binaries and their `SHA256SUMS`, then verify - download this platform's published binary, check it, run it, and confirm it reports the released version. Last, see which release the install line now takes.

Decisions inside that shape:

- **The assets are built twice.** Phase 1 compiles every target to prove none has stopped building, where the cost of a failure is nothing. Phase 3 builds them again once the tag exists, and those are the bytes that get uploaded - a build number taken from the commit can only be the tag's if the tag is already there. The second build is the price of "check out the tag, build, and get the published checksums back".

- **What the pipeline tests is what gets tagged.** `br create` and `gitsby release` each pull before they act. So phase 1 fetches, and refuses unless it is on the branch `gitsby release` cuts from, `dev` where the repo has one, level with origin's. It also refuses when origin's default branch has commits `dev` doesn't, since the release merge would take them in. After the pipeline it refuses a tree the run changed, such as a demo gif that came out different, since the version PR would take that in too. It refuses a branch origin moved during the run as well. Phase 2 checks that the version branch starts at the tested commit, and that the merged branch and the tag each hold the tested tree plus the bump. A stop at the tag publishes nothing, and `--publish` finishes the release once the tag has been checked by hand.

- **Both builds use the pipeline image's Go**, where docker works, since 2026-10-25. That is the toolchain the checks ran with, pinned by version, so the published bytes don't depend on what the releasing box has installed. The tag's export is mounted into the container at its own path. Without docker they build with the box's Go, and the run says so. The upload and the proof against the published files stay on the box, since they need its network and its `gh` login.

- **The release notes name the build number**, read out of the freshly built binary rather than computed a second time in the release script, so the notes and the download cannot disagree about it.

- **The downloads table lives in the changelog.** Phase 2 writes it into the section it retitles, from the files phase 1 built, so the release body stays a verbatim copy of the section. Rows are OSes and columns are CPUs, and each cell links that file on the release. The macOS file runs on both CPUs, so it is linked under both. Phase 1 refuses a `vNEXT` section that already has one, and phase 3 warns when the files it publishes and the table disagree.

- **The version lives in the tag and nowhere else.** The build injects it with `-ldflags`, so there is no source string to bump and nothing that can disagree with the tag. That replaced an earlier design in which two builds each carried their own version and were compared to each other before pushing - a guard that only existed because the duplication did.

- **The proof is the contract, not the installer.** Download, checksum, run. That is what an installer does at the end of its plan, and it is also what someone who skipped the installer does by hand, so the narrower check covers both. The installers' own behavior is covered by the suite, which reaches everything up to the network. The earlier version of this ran both installer one-liners side by side, which is what caught the PowerShell checksum bug that had silently skipped verification since the day it was added.

- **Which release the install line takes is checked live.** It depends on what GitHub holds, which the suite can't reach. Phase 3 runs the tag's `install.bash` into a throwaway home and reads the release from its plan. A full release has to be the one taken. A pre-release is taken while no full release has a binary, and passed over for one that does.

- **History footers are warned about, not gated.** The suites' own footers are checked for an entry newer than the last release tag. It is a warning because a release with a stale footer is untidy, not wrong, and a hard gate on a habit is a gate people learn to work around.

- **Assets are built before the tag is cut.** With version-control stamps switched off at build time, a phase-1 binary and one built from the tagged commit are byte-identical. Phase 2 changes two files: the changelog, which no binary contains, and the Windows resource - which phase 1 stamps with the same version before building and puts back afterwards, so both phases link identical bytes. The ordering therefore costs nothing, and the reproducibility it used to cost is what `-buildvcs=false` bought back.

## Copyright and license

> Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]<br>
> Licensed under Creative Commons Attribution 4.0 International (CC BY 4.0) <https://creativecommons.org/licenses/by/4.0/>.
