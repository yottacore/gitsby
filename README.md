<!-- markdownlint-disable MD007 -- Unordered list indentation -->
<!-- markdownlint-disable MD010 -- No hard tabs -->
<!-- markdownlint-disable MD033 -- No inline html -->
<!-- markdownlint-disable MD055 -- Table pipe style [Expected: leading_and_trailing; Actual: leading_only; Missing trailing pipe] -->
<!-- markdownlint-disable MD041 -- First line in a file should be a top-level heading -->
<div align="center">

[![Go](https://img.shields.io/github/go-mod/go-version/yottacore/gitsby?filename=src-go%2Fgo.mod&logo=go&logoColor=white&label=Go&color=00ADD8)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)
[![Latest release](https://img.shields.io/github/v/release/yottacore/gitsby?include_prereleases&label=release)](https://github.com/yottacore/gitsby/releases/latest)
[![Last commit](https://img.shields.io/github/last-commit/yottacore/gitsby?label=last%20commit)](https://github.com/yottacore/gitsby/commits)
[![Sponsor](https://img.shields.io/badge/Sponsor-%E2%9D%A4-ff69b4)](https://github.com/sponsors/jim-collier)
[![Ko-fi](https://img.shields.io/badge/Ko--fi-%E2%98%95-ff5e5b)](https://ko-fi.com/jimcollier)

<!-- TOC ignore:true -->
# Gitsby

</div>

<table style="border: none; border-collapse: collapse;">
	<tr style="border: none; border-collapse: collapse;">
		<td style="border: none; border-collapse: collapse;"><img src="assets/logo.png" alt="Logo" width="512"/></td>
		<td style="border: none;">A simple, safe, opinionated Git wrapper for everyday work: eleven commands instead of eighty-odd, and a workflow the tool enforces rather than a convention you're asked to remember.<br /><br />Every command that changes anything shows you the exact Git it will run, and asks first.<br /><br />It also knows which of your GitHub accounts owns which folder, so work and personal repos stay separate.</td>
	</tr>
</table>

<!-- Pin to the gif's native 960px. GitHub's max-width:100% still shrinks it on narrow columns; a % width would blow it up past native on wide ones. -->
<img src="assets/demo.gif" width="960" alt="Demo: a branch started, pushed, and merged back, with the Git shown and confirmed before it runs, then the same command in two folders acting as two different GitHub accounts."/><br />
<sub><i>Like the smooth-scrolling terminal output and cursor? Take a look at <a href="https://github.com/jim-collier/silkterm">SilkTerm</a>!</i></sub>

<!--
	Demo video: https://www.youtube.com/watch?v=REPLACE_WITH_VIDEO_ID
	<img src="assets/demo.gif" width="960" alt="Demo: a branch started, pushed, and merged back, with the Git shown and confirmed before it runs, then the same command in two folders acting as two different GitHub accounts."/>
-->

<!-- TOC ignore:true -->
## Table of contents

<!-- TOC -->

- [What it is](#what-it-is)
- [Commands](#commands)
- [Multiple accounts](#multiple-accounts)
- [Compatibility](#compatibility)
- [A typical day](#a-typical-day)
- [Install](#install)
	- [Is it in my package manager?](#is-it-in-my-package-manager)
	- [The one-liners](#the-one-liners)
	- [Where it goes](#where-it-goes)
	- [Upgrading](#upgrading)
	- [Without the installer](#without-the-installer)
	- [Or check it yourself](#or-check-it-yourself)
	- [Coming from 2.x](#coming-from-2x)
- [How to develop](#how-to-develop)
- [Contributing](#contributing)
- [Support Gitsby](#support-gitsby)
- [Legal stuff](#legal-stuff)

<!-- /TOC -->

## What it is

Git has more than eighty porcelain commands, because it supports every workflow, every team size, and every hard edge-case of conflict resolution. That flexibility is the whole reason it's complex.

Gitsby has eleven - about two dozen counting subcommands. It gets there three ways:

- By applying one opinionated workflow and ignoring the myriad other ways of doing the same thing.

- By accepting that arguably 90% of Git's complexity covers about 10% of use-cases, and purposely leaving those alone. Not pretending they never happen - just not trying to be the tool that solves them when they do.

- By orienting commands around *goals* ("what do I want to happen with these changes?") rather than around administrative tasks. So Gitsby commands don't map 1:1 onto Git commands; they line up with what you were actually trying to do, which is usually several Git commands and a decision or two in between.

Gitsby does nothing a skilled Git user can't do directly - just with far fewer chances to make one of the expensive mistakes.

Every command aims to be safe (never risk losing work, yours or anyone's), idempotent, tolerant of a previous command having been half-finished, and forgiving - run any of them at any time, and if it doesn't make sense it won't damage anything.

Three things it holds to everywhere:

- **It shows its work.** Every command that changes anything prints the repo state, then the exact Git commands it is about to run, then asks. Nothing happens that you didn't read first.

- **It keeps no state of its own.** No database, no metadata, no dotfile in your repo. Everything it knows, it asks Git and `gh` for, every run. Stop using it mid-project and there is nothing to undo.

- **It is one file.** A static binary: no runtime, no interpreter, nothing installed alongside it. Uninstalling is deleting it, plus the PATH entry the Windows installer adds.

The full list of opinions, and how the workflow lines up against GitFlow, GitHub Flow, GitLab Flow, and trunk-based development, is in [workflows.md](workflows.md).

## Commands

What you reach for daily is a one-word command. Everything else is grouped under a noun, so the whole set is discoverable from a handful of starting points. `repository` and `branch` spell out if you prefer them.

| Command         | Args                      | What it does
| :--             | :--                       | :--
| `pullcom`       | `[message]`               | Pull updates, then commit all local changes. Do frequently!
| `sync`          | `[message]`               | Pull, commit, and push. Do infrequently.
| `status`        |                           | Fetch and show current status.
| `whoami`        |                           | Show who commands in this folder act as: account, ssh key, commit author, git host login.
| `release`       | `[version]`               | Cut a release: Merge `dev` into `main`, tag, push. No version: The next one after the latest tag.
| `br`            | `[list]`                  | Fetch and list branches.
| `br create`     | `<branch>`                | Create a new branch off `dev`/`main`. Uncommitted work on `dev`/`main` comes along; on another branch it is parked there first.
| `br hotfix`     | `<name>`                  | Branch off the default branch as `hotfix/<name>`, to correct what's already published. Landing it carries the change back to `dev`.
| `br switch`     | `[branch]`                | Switch to a branch (parks current work first). No arg: Back to `dev`/`main`.
| `br merge`      | `[message]`               | Merge the current branch into `dev`/`main` (`--no-ff`), push, delete it local + remote.
| `br prune`      |                           | Delete branches already merged into `dev`/`main`, local + remote. Unmerged ones, and the branch you're on, are kept.
| `repo clone`    | `<url> [directory]`       | Clone a repo you don't have yet (checks out `dev` if it has one). Re-run is a no-op.
| `repo create`   | `<owner/name>`            | `git init` if needed, commit, then create the GitHub repo via [gh](https://github.com/cli/cli) and push to it (`--public`/`--private`; private by default).
| `repo connect`  | `[<url> \| <owner/name>]` | Publish local work to a remote that already exists and is empty: `git init` if needed, commit, push. Takes a URL or `owner/name`.
| `repo url`      | `[https\|ssh]`            | Show how `origin` authenticates, or switch it between the two. Nothing else about the repo changes.
| `pr`            | `[list]`                  | Lists PRs, via [gh](https://github.com/cli/cli) on GitHub, [glab](https://gitlab.com/gitlab-org/cli) on GitLab, or [tea](https://gitea.com/gitea/tea) on Gitea.
| `pr`            | `<number>`                | View a PR plus its diff.
| `pr create`     | `[title]`                 | Push the current branch and open a PR against `dev`/`main` (no title: the last commit subject).
| `pr ok`         | `<number>`                | Approve and merge a PR.
| `account`       | `[list]`                  | Show your configured accounts, and which one this folder uses.
| `account set`   | `<account> <key> <value>` | Set one key of one account in the accounts file, e.g. `account set github.com_my-work-login path ~/dev/work`. Run it bare for the keys it takes.
| `account unset` | `<account> <key>`         | Remove one key from one account, every line of it, e.g. `account unset github.com_my-work-login host`.
| `account apply` |                           | Teach plain `git` the same folder rules, so `git` outside Gitsby behaves identically.
| `upgrade`       | `[version]`               | Replace Gitsby itself with a newer release, checked against its published `SHA256SUMS`. See [Upgrading](#upgrading).
| `raw`           | `<tool> <arguments ...>`  | Run `git`, `gh`, `tea`, `glab`, `lazygit` or `tig` as the account this folder belongs to. Everything after the tool's name is the tool's, verbatim.

`pullcom` was once called `update`, and `br merge` was `br land`. The old spellings still work and always will, so nothing you have typed or scripted stops working. `pullcom` also answers to `pull`, and to anything between it and the full word.

There is deliberately no bare `commit`, and no bare `pull` that skips the commit. Committing without sharing is how work quietly diverges, and pulling without committing is the one thing the rest of the tool never does - which is why `pull` is a spelling of `pullcom` rather than a command of its own.

`br create`, `br switch`, `br merge`, and `pr create` all deal with your work first. `pullcom` is the one command for both, and it pulls *before* it commits so your work lands on top of everyone else's and history stays linear.

`br prune` deletes a branch only when its tip is provably an ancestor of the merge target, re-checked at the moment of each delete - not `git branch -d`'s upstream-containment test, which answers a different question and gets it wrong in both directions. That exactness is what the workflow buys: every branch lands with a real merge commit, so "merged" is a fact, not a guess. Unmerged work always survives it, and there is deliberately no `--force`.

Options: `-m MSG` (commit/merge message, or give it positionally), `-q`/`-y` (assume yes; no prompts), `--public`/`--private` (visibility for `repo create`; private by default), `--no-fetch` (skip the fetch and the pull), `--direct` (let `sync` or `br switch` push your own work straight to `main` or `dev`), `--staged` (commit only what is staged, see below), `--any-identity`, `--config FILE` (read accounts from somewhere other than the usual place), `--` (end of options, so a message can start with a dash), `-h` (after a command, just that command's syntax and options), `-v`, `--about`, `--donate`.

**`--staged` commits what you staged and nothing else.** It is for a tree that holds edits which aren't part of the change. `pullcom`, `sync`, `pr create`, `release`, and the `br` commands that commit before they move take it. The plan lists which files get committed and which stay behind, and unstaged edits and untracked files stay where they are. On a branch switch they come along, the way plain `git` carries them. Where git would refuse a pull or a checkout over them, gitsby refuses before it starts, with nothing done. Without the flag nothing changes: every command commits the whole tree.

**Offline is a state, not a flag.** Every command finds out by trying, and then behaves:

- The ones that mean something locally still work. `pullcom` commits; `br create`, `br switch` and `br merge` do their branch work. Each says what it skipped, and that `sync` will publish it later.

- The ones that exist to publish - `sync`, `pr create`, `pr ok`, `release` - refuse up front and say what to do instead. None of them fails halfway through, and none reports success having sent nothing.

**Publishing a directory shows you the directory first.** `repo create` and `repo connect` list every file they are about to publish, before asking. The list is what `git add --all` will actually add, `.gitignore` and all - so a stray `.env` is visible while you can still say no.

**In a script**, `-q` answers yes and asks nothing, and `raw` hands stdout to its tool alone. The rest of the output is for people. What a script reads is the exit status:

| Exit status | When
| :---        | :---
| 0           | Success, and "nothing to do"
| 1           | A refusal, a failed step, or a "no" at the prompt
| The tool's  | `raw` hands back whatever the tool exited with

## Multiple accounts

Most people with two GitHub accounts also have a folder for each: one tree for work, one for everything else. Gitsby takes that literally. Say which account owns which folder, once, and every command run anywhere under that folder acts as that account - `git` and `gh` alike.

~~~yaml
# ~/.config/gitsby/config.shcl

account: github.com_my-work-login
	path: ~/dev/work
	ghaccount: my-work-login
	email: ada@work.example

# Or name folders instead of a root, and the same file works on every machine
account: github.com_my-personal-login
	pathcontains: github.com/my-personal-login
	ghaccount: my-personal-login
	email: ada@home.example
~~~

Over HTTPS each account authenticates with its own token - the one `gh` already stores. A second account costs one `gh auth login` and three lines of config: no SSH keys, no `~/.ssh/config` host aliases baked into remote URLs.

Two things follow from that, and they are the reason to bother:

- `gitsby account apply` writes the same folder rules into your global Git config, as ordinary `includeIf` blocks. Plain `git` then agrees with Gitsby even when Gitsby isn't involved.

- `gitsby raw git ...` runs any Git command as the folder's account, and so does `raw gh`, `raw tea` or `raw glab` for the host's own CLI. Existing scripts become account-correct by prefixing them, not by rewriting them.

Nothing here is required. With no configuration Gitsby uses whichever account `gh` is logged in as, exactly as it always did. A single-account machine never notices the feature exists.

Full detail, including where the file lives on each platform, SSH keys, token files, and how Gitsby checks that `gh` and `git` agree about who you are: [accounts.md](accounts.md).

## Compatibility

- Gitsby, [Git](https://git-scm.com/), [gh](https://github.com/cli/cli), [Lazygit](https://github.com/jesseduffield/lazygit), and [Tig](https://github.com/jonas/tig) are all compatible, interchangeable, and can be intermixed on the same project at any time without interference. That makes trying Gitsby cheap - you don't need to commit to anything. (No pun intended.)

	> Note: [GitButler](https://gitbutler.com/) is *not* interchangeable with these. While a great tool and a cool idea, it manages its own metadata - that inherently doesn't mix well with other git-based tools that move `HEAD` or rewrite history. It's worth a look, but give it a dedicated trial on a small personal repo rather than mixing it in.

- Gitsby works with any Git remote. Nearly everything it does is Git, and Git does not care whose server it is - branching, committing, pulling, pushing, merging, pruning and releasing need no account with anybody.

- Gitsby looks at where `origin` actually points before reaching for anything else, so a host-specific tool is only ever run against the host it serves. On GitHub that is [gh](https://github.com/cli/cli); on GitLab it is [glab](https://gitlab.com/gitlab-org/cli); on Gitea and Forgejo it is [tea](https://gitea.com/gitea/tea) (some distributions install it as `tea-cli` - either name is found). Neither installed is fine until you ask for something that needs one, and then it says which one and why.

- Still GitHub-only, because they are about GitHub specifically: `repo create`, and `repo connect` when you give it an `owner/name` instead of a full URL.

- What you need: Git, and nothing else.

	- Published for Linux, macOS, Windows and FreeBSD, on x86-64 and ARM64. Every one of those is a plain download - there is no build step and no dependency to satisfy first.

	- Anything else Go targets builds from source in one command; see [How to develop](#how-to-develop). The installer says so, and names the platforms that release did publish, rather than just failing to find one.

- Your default branch can be called anything. Gitsby asks the remote what it is, and falls back to `main`, `master`, or `trunk` locally - or to your only branch, in a repo that has just one. If it genuinely can't tell, it says so and stops instead of guessing, and `git remote set-head origin --auto` is usually the one-line fix.

## A typical day

~~~bash
## Day zero: get the repo
gitsby repo clone git@github.com:my-github-user/my-project.git

## Or to publish work that only exists locally
gitsby repo create my-github-user/my-project

## Branch off dev (or main), publish it
gitsby br create Feature1

## ...Do work...

## Commit + pull; do this all day long
gitsby pullcom "wip"

## Also push, when ready to share to the upstream branch
gitsby sync

## Merge into dev (--no-ff), push, delete the branch
gitsby br merge "Add Feature1"
~~~

Every mutating command fetches first, shows you the repo state and the exact git commands it is about to run, and asks before touching anything.

## Install

### Is it in my package manager?

Not yet - nothing on apt, dnf, Homebrew or winget. The two one-liners below are the supported route, and a plain download is the other one.

### The one-liners

~~~bash
curl -fsSL https://raw.githubusercontent.com/yottacore/gitsby/main/install.bash | bash
~~~

~~~pwsh
irm https://raw.githubusercontent.com/yottacore/gitsby/main/install.ps1 | iex
~~~

The first on Linux, macOS or FreeBSD; the second on Windows. PowerShell is what runs the second one, not what runs Gitsby - Windows PowerShell 5.1, which every Windows box already has, is enough. (It runs fine under `pwsh` on any platform too, if PowerShell is what you have handy.)

`iex` can't pass options along. To hand the installer a flag - `-Target system`, `-Tag`, `-Help` - give the same download to a script block instead:

~~~pwsh
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/yottacore/gitsby/main/install.ps1))) -Help
~~~

The Bash one takes its flags after `bash -s --`:

~~~bash
curl -fsSL https://raw.githubusercontent.com/yottacore/gitsby/main/install.bash | bash -s -- --help
~~~

Either one works out which binary this machine needs, takes it from the latest release, and checks it against that release's published `SHA256SUMS` before installing it. There is no unverified route: where the checksum can't be fetched or can't be computed, the install stops instead of carrying on. And either one shows you its plan and asks before touching anything.

### Where it goes

It installs for you alone unless told otherwise:

| Platform              | You (the default)                | Everyone
| :--                   | :--                              | :--
| Linux, macOS, FreeBSD | `~/.local/bin`                   | `/usr/local/bin`
| Windows               | `%LOCALAPPDATA%\Programs\gitsby` | `%ProgramFiles%\gitsby`

On Windows the PowerShell installer also puts that directory on your PATH, since nothing else there will, and says so in the plan. Open a new shell afterwards to pick it up.

For anything else - installing for everyone, taking an older release, or naming the architecture yourself - download the installer and run it with `--help`.

Either installer takes the newest full release that has a binary in it. Until there is one, that means the newest pre-release, and the installer says so. After that, a pre-release is installed with `--release dev`, which takes the newest release of either kind, or by naming its tag with `--tag`.

### Upgrading

~~~bash
gitsby upgrade
~~~

It finds the newest release, shows the installed program and the version that would replace it, and asks first. The download has to match the release's `SHA256SUMS` and run on your machine before it takes the old one's place, so a failed upgrade leaves you with what you had. For a copy installed for everyone, run `sudo gitsby upgrade`, or on Windows run it from a terminal opened as administrator.

Without a version, it stays on your major version and skips pre-releases. When a newer major version or a pre-release is out, the output names it and the command that installs it, such as `gitsby upgrade 4.0.0`. It never goes back to an older release, but the installers can, with `--tag`. It downloads with `curl`, which Windows and macOS come with.

Gitsby can also tell you when a release is out. That's off until you turn it on, in the same file your [accounts](accounts.md) go in, at the top level:

~~~yaml
updates:
	check: on
	frequency: monthly
	major: off
	minor: on
	patch: on
	prerelease: off
~~~

Only `check: on` is needed. The rest are the defaults.

- `frequency` takes `hourly`, `daily`, `weekly`, `monthly`, `quarterly`, or `yearly`. Hourly is for people running a pre-release, and on a full release it means daily.

- `major`, `minor`, `patch`, and `prerelease` set which releases you hear about, and which ones `gitsby upgrade` installs when you don't type a version.

- When a check is due, the next command you run at a terminal also asks GitHub for the release list. If a newer release is out, the last lines name it and the command that installs it. The check never installs anything, and you don't see a message when it fails.

- There's no check with `-q`, `--no-fetch`, or `raw`, or when the output goes to a pipe or a file. A build from between releases doesn't check either.

The time of the last check is saved in `gitsby/update-check` in your cache folder. You can delete that file whenever you like.

### Without the installer

Every release publishes one binary per platform alongside a `SHA256SUMS`. Download the one you want, check it, and drop it somewhere on your PATH - that is the whole of what the installers do. Uninstalling is deleting the file, and on Windows the PATH entry too, if the installer added one.

### Or check it yourself

The published binaries are reproducible. Build a release tag with the Go toolchain that cut it - named as `GO_RELEASE_TOOLCHAIN` in `cicd/config.bash` - and you get the same bytes, and so the same checksum, on any machine:

~~~bash
git clone --branch v3.0.0-rc.1 https://github.com/yottacore/gitsby
cd gitsby/src-go
CGO_ENABLED=0 GOAMD64=v1 go build -trimpath -buildvcs=false -ldflags "-s -w -buildid= -X main.version=3.0.0-rc.1 -X main.buildEpoch=$(git -c log.showSignature=false log -1 --format=%ct)" -o gitsby .
sha256sum gitsby
~~~

Substitute the release you are checking - the tag carries the leading `v` and the version stamped into the binary does not. The build number comes from the tagged commit's time, which is what the `git log` part reads. Set `GOOS` and `GOARCH` for a platform other than this one. Nobody has to take our word for what is in a download, including us.

The macOS download is one universal file that runs on Intel and Apple silicon alike. Build it twice with `GOOS=darwin`, as `gitsby-amd64` with `GOARCH=amd64` and as `gitsby-arm64` with `GOARCH=arm64`, then join the two, amd64 first. The join adds nothing of its own, so the same two builds always give the same file:

~~~bash
../cicd/utility/macho-universal.bash gitsby gitsby-amd64 gitsby-arm64
~~~

Every command prints that version and build number above its output, so a bug report can name the build it came from. Two builds of one commit carry the same number, because it comes from the commit's time and not from the clock.

### Coming from 2.x

Back then Gitsby was a Bash script and a PowerShell one: install over the top and delete the old `gitsby` or `gitsby.ps1` by hand. Every 2.x command still works, and `update` and `br land` are still accepted alongside their current names, `pullcom` and `br merge`. The scripts themselves are retired - the v2.1.0 tag is where they live. Your accounts file is converted on the first run that reads it, and the old one stays beside it under a dated name. See [accounts.md](accounts.md).

## How to develop

Clone it and build it. Go is the only requirement, and the binary it produces is the whole product.

~~~bash
git clone https://github.com/yottacore/gitsby.git
cd gitsby/src-go && go build -o gitsby .
~~~

`cicd/cicd.bash` is the local pipeline and the one command to know. Run it before opening a PR. Eight stages, numbered as the run prints them, behind a stage 0 that brings in origin's new commits so everything after it tests the tree that is actually going out:

1. Lints (gofmt, vet, staticcheck, golangci-lint, shellcheck, and ruff on the Python helpers).
2. Builds, runs the unit tests under the race detector, and runs the regression suite of over 1000 checks against the binary it just built. A goroutine still running when the unit tests end fails them.
3. Runs about 300 fuzz vectors and the native Go fuzz targets, checks the standard library and the Go and Python libraries it uses for known problems, and counts the processes each command spawns. Then the leak checks: a soak test, the everyday commands in a loop that fails if the heap or the goroutine count keeps growing, and CodeQL over the Go code, the pipeline's Python, and the libraries both use.
4. Compares the build against the frozen v2.1.0 one across a few dozen checks, for backwards compatibility.
5. Cross-builds every target and installs each to its own tool directory. A plain run builds no arm64, so its Mac build is Intel only. `--long`, `--slow`, `--backlog-run-full`, and `--merge-gate` build the universal one.
6. Rebuilds the demo gif, if it changed.
7. Runs the Go tests on two Macs, a Windows box, a FreeBSD box and a Linux arm64 box over ssh, and the regression suite on all but Windows. The Linux arm64 box also runs the windows/arm64 Go tests under Wine. A plain run leaves that box out, and `--long`, `--slow`, `--backlog-run-full` and `--merge-gate` include it.
8. **Commits and pushes.** It ends by publishing - worth knowing before you run it on a fork. It commits only the tracked files the run itself changed, which is the demo gif, so other edits in the tree stay as they are.

Stages 1-4 and the demo gif run in a Debian image built from `cicd/container/Dockerfile`, as does `--backlog-run-quick`, so every box lints, tests and renders with the same tool versions. The builds stage 5 installs and stage 7 tests are made with the image's Go too, then copied and sent from the box, and so are the ones `cicd/release.bash` publishes. Without a working docker they run on the box itself, with a warning. Any stage whose tooling isn't installed reports itself absent and is skipped, so a missing `gifsicle` won't stop the rest. Stage 5's destinations are one machine's paths, set in `cicd/config.bash`; on anyone else's box that stage finds nothing writable and says so, which is harmless. Stage 7's boxes are that machine's too, and a box that is off or busy is skipped the same way.

~~~bash
cicd/cicd.bash --quick          # about 10 minutes: skips govulncheck, pip-audit, CodeQL, the demo gif and the remote tests; what you want while iterating
cicd/cicd.bash --no-leakcheck   # everything but the soak test and CodeQL, the slowest part of stage 3; --leakcheck adds CodeQL back to --quick
cicd/cicd.bash                  # everything but arm64, and it prompts once for a commit message; --long adds arm64
cicd/cicd.bash -y -m "message"  # unattended
cicd/cicd.bash --no-container   # stages 1-4, the demo gif and the builds on this box, not in the pinned image
cicd/cicd.bash --backlog-run-quick   # lint, the unit tests and the suites, in a few minutes; name areas to run fewer, and --gate is another name
cicd/cicd.bash --merge-gate     # every check a --long run does, arm64 included, changing nothing: no sync, dogfood, publish or new gif; --ci is another name
cicd/cicd.bash --list           # the steps and test IDs a run with the other options would have, running nothing
cicd/cicd.bash --keep-temp      # keep the run's temp folder and containers, and say where they are
cicd/cicd.bash --install-hook   # run --merge-gate on the pushed commit before every push to main, unless it changes only docs
~~~

With the hook installed, `git push --no-verify` skips the gate for one push.

Full prerequisites and process: [contributing.md](contributing.md). Coding style: [style-guide.md](style-guide.md). Output, prompts and errors: [project/style-guide_ui-ux.md](project/style-guide_ui-ux.md). There's also "[Git notes and one-liners](git_notes_and_oneliners.md)", covering simplified versions of what Gitsby does - useful when you want the raw commands.

## Contributing

Given that you may be using this for mission-critical work (as I do), Gitsby aims to be bulletproof, unsurprising, and useful, in that order. It is currently simple enough that the first two are attainable, and they're believed met now - through manual QA, an automated suite of more than thirteen hundred checks against every build, and near-daily use.

Given how it's written, even if a feature fails its design, it should in theory still never compromise your work.

But if you find something that doesn't work as advertised, or behaves in a way you find surprising even if as-designed, please file an issue. Contributions are welcome too - start with [contributing.md](contributing.md).

## Support Gitsby

Gitsby is free, and built and maintained in spare time. If it helps but code and bug reports aren't your thing, a star or a mention still helps other people find it - and if it is saving you real time, sponsorship through [GitHub](https://github.com/sponsors/jim-collier) or [Ko-fi](https://ko-fi.com/jimcollier) is welcome, and never expected.

`gitsby --donate` prints both links.

## Legal stuff

> Copyright © 2014-2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]<br />
> Licensed under the [MIT License](https://mit-license.org/)<br />
> SPDX-License-Identifier: `MIT`.<br />
> No warranty.<br />
> Gitsby™ is a [trademark](trademark.md) of Jim Collier.
