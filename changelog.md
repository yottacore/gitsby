<!-- markdownlint-disable MD007 -- Unordered list indentation -->
<!-- markdownlint-disable MD010 -- No hard tabs -->
<!-- markdownlint-disable MD033 -- No inline html -->
<!-- markdownlint-disable MD041 -- First line in a file should be a top-level heading -->

# Changelog

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

<!--
## TEMPLATE_vNEXT - DATE

### Notes

### Added

### Changed

### Removed

### Other work

-->

## vNEXT

### Added

- `gitsby upgrade` replaces Gitsby with a newer release. It shows the plan and asks, and the download has to match the release's `SHA256SUMS` before anything is replaced. Without a version, it stays on the same major version. Type the number to go to another major version or a pre-release.

- Gitsby can tell you when a newer release is out, and which command installs it. It's off by default. `check: on` under `updates:` in the accounts file turns it on, and the same block says how often to look and which releases count.

### Changed

- Several commands start fewer git processes: `status` starts 9 where it started 11, and a bare `release` with nothing new starts 14 where it started 19.

- With tea, `pr <number>` stops at the page where the pull request would be. For an issue's number it used to read up to 100 pages first. With tea before 0.12.0, a number missing from inside its page now gets "Can't read PR" where it used to say to update tea.

### Fixed

- `--staged` refuses a pull or a checkout that would drop a staged file. With `foo/x` staged and a file `foo` on the other branch, git drops `foo/x` without a word, so `pullcom --staged` and `br create --staged` lost it. It also refuses before anything is committed when an untracked file is in the way, and no longer refuses over a submodule's own edits, which git brings along.

- `br create` and `br hotfix` from `main` or `dev` refuse a checkout that would drop a staged file. With `foo/x` staged and a file `foo` on the other branch, they finished without an error, and `foo/x` was gone.

- With `submodule.recurse` on, a command that checks out a branch refuses when that would throw away edits inside a submodule. `br switch`, `br create`, `br hotfix`, `br merge`, `pr ok`, and `release` lost them without a word. Backing out of a merge that conflicts keeps them now too.

- With `submodule.recurse` on, those commands also refuse a checkout that would lose an untracked file inside a submodule of the current branch. The file was gone without a word where the other branch had a file of that name in the submodule, or a plain file in place of the submodule or a folder above it. A pull isn't checked for this.

- With `submodule.recurse` on, the `--abort` line Gitsby prints for a stopped merge, cherry-pick, or revert turns that setting off, so the edits inside submodules are kept. The old line threw them away when pasted.

- `sync` and `pullcom` stop when git can't check for conflicts. A failed check read as no conflicts, so a conflicted file was staged with its markers, and a later run could commit and push them.

- A branch name git can't keep beside another, such as `zed/x` beside `zed`, is refused before anything runs. `br switch` used to commit and push the work, fail at the checkout, and leave older files staged for the next `sync`.

- `br prune` and the other commands that take no arguments refuse a word after an empty one. `br prune "" keepme`, which a script with an unset variable can run, dropped the word and pruned.

- A tag that isn't a version no longer stops a bare `release`. With a tag such as `demo` on the default branch's tip, it said there was nothing new since `demo`.

- `release v` is refused. It read as no version, so with `-q` it tagged and pushed the next patch.

- Ctrl+C in git's editor or pager, or in a tool run by `raw`, no longer ends Gitsby and leaves that program on the terminal. On Linux, macOS, and FreeBSD, `raw` gives the tool's own exit status when a signal ended it.

- A name or email the repo sets through an included file, or through the worktree's own config, is kept. The account's used to replace it.

- An account's login is compared without its letter case. `sync -q` was refused for `Acme-Dev` when the key answered as `acme-dev`.

- An origin that is a local path with a colon in it, such as `/srv/a:b/acme/proj.git`, is read as a path. It was taken for an ssh host, and `repo url https` rewrote it to a URL that went nowhere.

- The header of `repo clone` describes the repo being cloned. It described the one it was run from, and outside a repo its fix would have set the account's host to `origin`.

- `repo connect` says a repo doesn't exist whatever language git speaks. In another language it said it couldn't get an answer.

- When git can't list the files to publish, `repo connect` and `repo create` say why. The list was missing, or the folder was called empty.

- `raw glab` reads `project` as `repo`, so it says when `project view` names another host. An empty `--hostname` no longer hides a host after it.

- A `pathContains` rule with a doubled slash matches. In a flat accounts file, a line with nothing ahead of its `=` is listed with the ignored ones.

- `br hotfix`'s note on whether to release reads every file name. A name with an accent in it counted as code, and a script renamed to `.md` counted as documentation.

- `pr ok` counts a branch git can't check as unpushed, so it isn't deleted.

- `raw` works in any letter case, and `raw help` gets the refusal for an unknown tool.

## v3.0.0-rc.1 - 2026-12-17

### Added

- `account apply` adds a credential helper for each account. With two accounts logged in to gh, plain `git push` over https in the folder of the one that isn't active used to fail, because gh's own helper only answers for the active account. The helper asks gh for that account's token when git needs it, then tries its `tokenfile`. On other hosts it tries only the `tokenfile`. No token is written to disk, and a credential manager already set up is still asked first. Re-run `gitsby account apply` to get it.

- `gitsby <command> --help`, `gitsby help <command>` and `gitsby -h <command>` print just that command: its syntax, what each placeholder means, what it does, and the options it takes. They used to print the whole help screen.

- `pr list` lists the open pull requests, the same as a bare `pr`.

- `pr <number>` on Gitea shows the pull request's diff after tea's view of it, as on GitHub and GitLab. tea has no diff command, so Gitsby fetches the pull request from origin and git shows it.

- `--` ends Gitsby's options, so a commit message can start with a dash: `gitsby pullcom -- '-v bump'`.

- The README lists the exit statuses, for scripts that call Gitsby.

- Both installers take `--version` (`-Version` in PowerShell), which prints the installer's own version, the date it last changed.

- `--release dev` (`-Release dev`) installs the newest release, pre-releases included. A full release still wins over a pre-release of the same version. It used to be refused, since it once installed a branch tip.

### Changed

- The SSH line in `status` and `whoami` names the key file on a `File:` line under it, not inside its parentheses, where a long path wrapped the line. `repo clone` ends with `[ Cloned. ]`, with the folder on a `File:` line. `account apply` and `account set` do the same for each file they write, and for a fragment `account apply` no longer uses.

- An option a command doesn't read is refused, with the commands it works with: `gitsby status --direct` says `--direct works with sync and br switch.` It used to be ignored. `-q`, `--no-fetch`, `--any-identity` and `--config` still work with every command. Options typed before `raw` follow the same rule. An option left without its value is named as it was typed: `-m needs a value.`

- Each placeholder has one name in the help screen, every syntax error, and the README: `[message]`, `[version]`, `[directory]`, `<owner/name>`. A `pr` word Gitsby doesn't know is named in the error, with the ones it takes.

- The help screen opens by saying what Gitsby does differently: a command that changes anything shows the repo state and the exact git it will run, then asks first.

- `pr ok` names the pull request's branch and the branch it goes into above the plan, as `Pull request .: #8 from hotfix/x into dev`, and says when the branch is a fork's. The plan's merge line names neither, and a pull request opened on the git host's page can go into any branch.

### Removed

- `cicd/utility/include/gh-account.bash`. Nothing sourced it, and `gitsby raw gh` does what it did.

### Fixed

- `account set` and `account unset` refuse a save that would change what any key but the edited one reads, and name the key and the line read now. Where a key was given on more than one line with different values, a save that rewrote the file could read another of them: with `account.w.email` given `a@x`, `b@x`, then `a@x`, adding a key to `w` read `b@x` after.

- A fenced value whose body sits at its key's indent is read as one value. Where the key was given again around it, a body line such as `name: B` was read as the key, and the plan of `account set` named such a line as one the save drops.

- The plans of `account set` and `account unset` name each line that only repeats an earlier line's key and value, when the save rewrites the file and drops it. The save took it out without a word: for `email: a@x`, `email: b@x`, `email: a@x`, unset showed 2 lines and removed 3.

- On Windows, file lists are cut to the console's width. They were cut at 100 columns whatever the width, so in a narrower console each long line wrapped.

- After the PowerShell installer adds gitsby to PATH on Windows, a new PowerShell or Command Prompt opened from the Start menu or taskbar finds it. It used to need a sign-out first, since the installer changed PATH without telling Windows.

- When the PowerShell installer can't put the new `gitsby.exe` in place over an old one, it puts the old one back. It used to delete the old copy first, so a failed upgrade left no gitsby at all. If the old copy can't be put back either, the error says where it is.

- The PowerShell installer no longer adds gitsby's folder to PATH a second time when PATH already names it as `%LOCALAPPDATA%\Programs\gitsby` or with a trailing backslash. It used to add it again and say Added. Now it says the folder is already on PATH, and the plan and the result both call it the account or system PATH. A `%LOCALAPPDATA%` entry counts only where Windows expands it, in a PATH stored as an expandable string (REG_EXPAND_SZ).

- The PowerShell installer picks the same release as the Bash one when a tag has a suffix after a dot or a fourth number, as in `v3.1.0.rc1` or `v3.0.0.1`. It used to pass over `v3.1.0.rc1`, and take `v3.0.0.1` over `v3.0.0`.

- The PowerShell installer picks the same release as the Bash one when two releases share a version, as `v3.0.0-rc.2` and `v3.0.0-rc.1` do. Both take the one listed first, which is the newer. Once more than 16 releases were listed, the PowerShell one could take the older.

- The Bash installer no longer says its folder isn't on PATH when PATH names it with a trailing slash.

- `raw glab` and `pr` no longer send the account's GitLab token to some other host. glab sends its token to whatever host it's pointed at, so `raw glab api --hostname gitlab.com user` in a gitlab.gnome.org folder sent the GNOME token to gitlab.com. A run that names another host, with `--hostname`, `-R` or a URL, now gets no token and runs as plain glab would, and says so. So does a URL on the account's own host that names another port, or plain http, since a URL takes glab past the pinned host, and `API_PROTOCOL` set to anything but https. While glab has the token, its API calls go over https even where glab's own `api_protocol` setting says http.

- On a GitHub Enterprise host, `gh` acts as the folder's account. Its token went into `GH_TOKEN`, which `gh` reads only for github.com, so `pr`, `repo create` and `raw gh` acted as `gh`'s own login there while git pushed as the account. The token now goes into `GH_ENTERPRISE_TOKEN` for a host `GH_HOST` names.

- After `account apply`, a folder inside another account's folder no longer hands its token to the outer account's host. With a gitea.com account's folder inside a github.com one's, plain git and `raw git` there answered github.com with the gitea.com token. Each fragment now names its account's host, and the helper answers only for that host. Run `account apply` again to rewrite the fragments.

- `gh` and `glab` no longer get the account's token through git. Gitsby put it in their variables for the whole run, so git had them too, and the helper `gh auth setup-git` writes handed an Enterprise token to any other Enterprise host git asked it about, a submodule's included. Now only `gh`, `glab` and `tea` get their own variable, and git gets Gitsby's own.

- A git that `raw gh`, `raw glab` or `raw tea` starts no longer hands the account's token to another host. It kept the tool's variable, and the helpers `gh` and `glab` write answer any host with it, so a submodule on a second host got the token through them. That git now gets no credential helper but Gitsby's own and one the tool passes itself, so such a submodule asks for a login. `gitsby repo clone` and `raw git clone` keep your other helpers.

- A Gitsby run started inside another one, from a git alias, a hook or `submodule foreach`, no longer gives its token to the outer run's host. The helper the outer run set read the inner run's token. Gitsby's helper now answers only for the host its token is for.

- A credential helper given to a git above Gitsby with `-c`, such as `git -c credential.helper=store` running an alias that runs Gitsby, no longer gets the account's token. git reads those after the helpers Gitsby clears, so a git that `raw gh`, `raw glab` or `raw tea` starts still asked it about any host, and git asked it to store the token. Gitsby now clears them again after yours.

- A git that `raw gh repo sync`, `raw gh pr checkout` or another gh command, or a gh alias for one such as `raw gh co`, starts to fetch, pull or push no longer hands an Enterprise token to another host. gh passes its own credential helper for every host there, and it answered with the token, a submodule's host included. For those commands Gitsby now sets `GH_PATH` to itself, so that helper is Gitsby, which answers only for the account's host, over https. That's only while gh has the account's token, so gh's own login still answers where gh is pointed at another host or the account isn't on GitHub. A gh shell alias or an extension doesn't get it.

- A v3.0.0-beta.1 run started inside a run of this version, or around one, no longer gives its token to the other run's host. Both builds read the token from the same variable. Gitsby's helper now reads it from one older builds don't set.

- A github.com account no longer takes the token gh holds for the same login on an Enterprise host. Gitsby and the helper `account apply` writes asked gh for the login's token without naming a host, so gh answered for the host `GH_HOST` names. Run `account apply` again to rewrite the helper.

- An account whose `host` was ignored, such as `https://gitea.example` or `gitea.example:3000`, no longer counts as a github.com one. Its token went to github.com, and `account apply` wrote a github.com helper with its token file. It now gets no token anywhere, and the identity block says why.

- A URL with a `?` or `#` before an `@`, such as `http://127.0.0.1:8080?@ghe.example/x`, is read as git reads it, with the host ending at the `?` or `#`. `raw gh api` and `raw glab api` took the host after the `@` as the account's own and sent it the token.

- An `ssh://` remote with a `?` or `#` before an `@`, or a `%XX` escape before its path, is read as the host git's ssh connects to. For `ssh://git@host.test?@github.com/o/r.git` that is github.com, where the status and the account checks named host.test.

- A `git+ssh://` or `ssh+git://` remote, old spellings git still reaches over ssh, is read as an `ssh://` one. Status showed no ssh line or port for it, and the ssh checks and host alias lookup skipped it.

- `raw tea` in a GitHub account's folder no longer gets the GitHub token in `GH_TOKEN`. tea 0.11 and later use that one when `GITEA_INSTANCE_URL` is set and `GITEA_TOKEN` isn't.

- `raw gh` and `pr` no longer hand the account's token to some other host. gh reads `GH_ENTERPRISE_TOKEN` for every Enterprise host and `GH_TOKEN` for github.com and every `*.ghe.com` host, so `raw gh auth token --hostname evil.example` printed the Enterprise token. A run that names another host, with `--hostname`, `-R`, a URL, `GH_HOST` or `GH_REPO`, now gets no token in gh's variables, and `raw gh` says so. git still gets the token for the account's own host. A repo counts wherever gh takes one, with or without a dot, as in `raw gh repo view intranet/acme/proj`, `raw gh label clone evil.example/a/b`, `raw gh repo clone evil.example:acme/proj` or `--template=`, and so does the command a gh alias stands for, under any gh group, as for an alias `label lc`, a host after short flags joined in one word, as in `raw gh pr list -dR evil.example/a/b`, or each word, piece of a word, and flag value given a gh shell alias. `raw gh skill install --from-local <folder>` no longer reads the folder as a host. A URL on the account's own host counts as another host when it names another port, or plain http.

- `raw gh` and `whoami` no longer send a github.com account's token to a GitHub Enterprise Cloud host (`*.ghe.com`) when that's the only host gh is logged in to. gh took it as its default host. And `raw gh auth status` no longer checks every host gh is logged in to with the account's token, which went to each of them. Whenever gh gets the token, Gitsby now sets `GH_HOST` to the account's host, and gives `auth status` `--hostname` with it, as it does for glab. A gh shell alias that runs `auth status`, where that can't be added, gets no token, and neither does one whose text holds anything Gitsby doesn't read, such as `shift`, `unset`, `$(...)`, or a program other than `gh` and a few text tools like `grep`. A redirect to `/dev/tcp` or `/dev/udp` gets no token either, since bash opens one as a connection to the host in its path. `raw gh` says which part.

- `raw gh extension upgrade` and `raw gh extension install --force` no longer send the account's token to the host an extension came from, which gh reads from the extension's own files. On a github.com or `*.ghe.com` account, `raw gh skill update`, and `raw gh skill install` with `--upstream` or on a terminal and without `--from-local`, no longer send it to a skill's host either. These run as gh's own login now. An extension run under `raw gh`, by name or through `gh extension exec`, gets no token either, since Gitsby can't see what it runs, such as a `gh auth status` that checks every host gh is logged in to. It runs as gh's own login, and `raw gh` says so. `raw gh copilot` gets no token either, since gh runs the Copilot CLI with gh's whole environment, the same way it runs an extension.

- A glab shell alias that points `GITLAB_API_HOST` at another host, such as `!GITLAB_API_HOST=other.example glab api user`, no longer gets the account's token under `raw glab`. The alias's value beat Gitsby's pin, so the token went to that host. Gitsby now reads glab's aliases the way glab expands them, and reads a shell alias's text by the same rule as a gh one's. An alias that names another host, sets anything else such as `API_PROTOCOL`, or has a part Gitsby can't follow runs as glab's own login, and `raw glab` says why.

- `raw glab release download` no longer sends the account's token to the host of each asset link. glab fetches every link with the token set, and the link is picked by anyone who can make a release on the project. So a link to another host got the token, and so did a link on the GitLab host that redirects there. It now runs with glab's own login.

- `raw glab job artifact` and `raw glab ci artifact` no longer send the account's token on to where GitLab stores artifacts, and `raw glab api` no longer sends it on through a release asset's permanent link or a stored file's download path. GitLab answers these with a redirect to another host, and glab keeps the token through it. They now run with glab's own login, and `raw glab` says why.

- `raw gh skill publish` no longer sends a github.com or `*.ghe.com` account's token to the host of the repo's `upstream` remote, which gh picks ahead of `origin`. It runs as gh's own login now.

- On a `*.ghe.com` account, a gh built with its own update check, such as Homebrew's, no longer sends the account's token to api.github.com when it looks for a newer gh. gh makes no update check there under Gitsby.

- `raw git -C <folder>` acts as the account of the repo git works in. It acted as the account of the folder it was started in, so a commit or push into another account's repo went out with the wrong name, email and token. The same goes for `--git-dir` and `GIT_DIR`, `raw tig -C`, and `raw lazygit -p`, `-w` and `-g`. With `GIT_DIR` set, every other command now takes its account from that repo too. `whoami`, `status` and the rest went by the folder they were run in.

- After `account apply`, a folder inside another account's folder no longer takes the outer account's settings that its own account leaves unset. Plain git and `raw git` there answered with the inner account's username and the outer one's token, commits took the outer one's name, and ssh its key. Each such key now gets the value your global git config gives it. Where an inner account has no email and your global git config gives none, git there commits with an empty address, since git takes an empty email as given. `account apply` warns about it, and `whoami` flags it.

- A failed `account apply` no longer empties an account's fragment that your global git config already includes. Each fragment is written to a new file beside it, which replaces it only once every key is in. A full disk or a permissions error leaves the old one as it was, and a lock file git left beside it no longer stops the run.

- A failed `account apply` no longer leaves your global git config with only some of its folder rules, and 2 run at once no longer leave a rule in twice. The rules go into a copy of the file that replaces it once all of them are in, and each apply waits its turn on git's lock. The error says the file was left as it was. `account apply` also replaces its rules in `~/.config/git/config` once `~/.gitconfig` exists, since git reads both, and `account list` warns about an old rule in either.

- `account apply` refuses a `~/.gitconfig` that is a link to something that isn't there, such as a file on a volume that isn't mounted, and leaves the link alone. It used to put a plain file in the link's place, so the real file stopped applying once it was back.

- A Fix line that names a path with an apostrophe in it gives a command that pastes. The `chmod 600` for a loose token file gave one the shell couldn't read, and the others gave none. When `br merge` or `release` stops on a conflict, each command to settle it is on a line of its own, with the branch names quoted where a shell needs it.

- `release` refuses a version git can't tag, such as `1.2.3.lock` or `1.2.3-a..b`, before it changes anything. It used to make the release merge on the default branch, then stop when `git tag` failed.

- After a `release` whose push of the default branch was refused, as by a hook or branch protection, running `release` again finishes it: it pushes the branch and that release's tag, then fast-forwards `dev`. It used to tag the same commit with the next version and push only that, so the first tag never left the machine. Typing the same version again finishes it too.

- A bare `release` on a feature branch no longer counts that branch's unpushed commits or edits as something new. The release merges only `dev`, so they never reach it, and it tagged the commit already released and pushed that tag. It now says there is nothing new, as it does with a clean tree. A `dev` with commits origin's lacks still counts, from any branch.

- After a `release` whose push of `dev` was refused, running `release` again pushes `dev`. It used to tag the same commit with the next version.

- Finishing a `release` whose push was refused, from the default branch with uncommitted changes, now refuses before it starts, and says to set them aside with `git stash`. It used to commit them onto the default branch past the release's tag, push that, and move `dev` onto it. From `dev` with uncommitted changes it refuses the same way. It used to commit them onto `dev` and push them, which left `dev` behind the release.

- The plan for `release` started on `main` no longer ends with `git checkout main`. The run ends on `dev`, as it always has, and the plan's last step now says so.

- `release` with no version counts on from a release, not from its candidate, when the candidate's suffix follows a dot, as in `v3.0.0.rc1`. git sorts that tag above `v3.0.0`, so the next version came out as `v3.0.0` again and the run stopped on a tag that exists. Finishing a refused push takes the release's tag over its candidate's the same way.

- `sync`, and every command that pushes the branch it's on, pushes only that branch. Under `push.default=matching`, or a push refspec for every branch, they pushed other branches with it, so a commit on `main` reached origin without `--direct`. On a mirror remote they deleted origin's branches that aren't here. git now refuses that push, and nothing moves.

- A branch made from `origin/main`, as `git switch -c feat origin/main` makes it, tracks `main`. Its push from `sync`, `br switch`, `br create`, `br hotfix`, `br merge` or `pr create` went to origin's `main` and exited 0, though the plan said it pushed `feat`. Under git's default `push.default=simple`, where git refuses that push, Gitsby now refuses before the plan, and `git branch --unset-upstream` lets it publish the branch under its own name. Under `push.default=upstream` the push goes to `main` as git sends it: the plan says so, `sync` and `br switch` ask for `--direct`, and the other commands refuse.

- `pr create` on a branch that tracks one of another name, as `push.default=upstream` pushes it, opens the pull request from the branch it pushed to. It named the current branch, so the pull request came from an older branch of that name on origin, at exit 0. A branch that pushes to a remote other than origin is refused before the plan, since the pull request opens on origin, and `git branch --unset-upstream` lets it publish there under its own name.

- `pr create` takes the pull request's base from the branch it pushes to, which `pr ok` later reads back, rather than from the current branch's name. A branch tracking `hotfix/x` under `push.default=upstream` opened its pull request against `dev`, and `pr ok` then merged `main` back into `dev`, though the fix never reached `main`.

- `pr ok` merges into the base the pull request has on the git host, and checks out that base after, rather than going by the head's name. A pull request from `hotfix/x` opened against `dev` on the git host's page went into `dev`, then `pr ok` pulled `main` and merged it back into `dev` at exit 0, though the fix never reached `main`. One from a plain branch opened against `main` went into `main`, and `dev` never got it back. The merge back into `dev` now follows the base: it runs when the pull request went into the default branch, whatever its head is called. A base this clone has no copy of is refused before anything runs.

- `pr ok` on GitLab deletes the merged branch here too, as it does on GitHub and Gitea. glab deleted only GitLab's copy.

- `pr ok` refuses a pull request from `main`, `dev` or the default branch, before anything runs, and says to merge it on the git host's page. Its merge deletes the branch it merged, so one from `dev` into `main`, opened on the git host's page, deleted `dev` on origin where the git host allowed it, and here. For `dev` into `main` it names `release`.

- `pr ok` merges a pull request from a fork with no branch delete, here or on the git host, and doesn't refuse one from the fork's `main` or `dev`. It read the fork's branch as origin's branch of that name. One from a fork's `main` was refused as a protected branch, one from a branch named like a branch only here was told to push that branch, and through gh the merge would have deleted the branch here of that name.

- `pr create` passes over a fork's open pull request from a branch of the same name when it checks for one already open. It refused as if this branch had one.

- The `pr` commands on GitHub act on origin's repo in a clone that also has an `upstream` remote, or another repo set with `gh repo set-default`. gh picked that repo, so a fork's clone listed, opened and merged pull requests on the repo it was forked from, and `pr create` missed the branch's own open pull request there.

- `pr ok` on Gitea reads the pull request through tea 0.9.2, the version Debian packages. tea's detail view ignores the fields it was asked for, so `pr ok` refused every pull request with "Can't read PR". It now finds it in tea's list. With tea before 0.12.0, one older than the git host's first page is refused, naming the tea version it needs. A number above the newest pull request is refused at once.

- The `pr` commands on Gitea act on origin's repo in a clone that also has an `upstream` remote, or whose `main` tracks another remote. tea picked that remote, so a fork's clone listed, opened and merged pull requests on the repo it was forked from.

- The plan for `pr create` on GitLab names `--target-branch`, the flag glab runs with. It said `--base`, which glab doesn't have.

- `br merge` on a branch that tracks one of another name deletes that branch from origin once it's merged. It named the current branch, so the branch it pushed to stayed on origin, and the leased delete of an older branch of that name warned that it had commits the merge didn't, which wasn't so. Where its push goes to another remote, to a ref that isn't a branch, or to `main` or `dev`, it's refused before the plan.

- `release` and `repo connect` on a branch that git won't push, such as one tracking a branch of another name under `push.default=simple`, refuse before the plan, as `sync` does. They committed the tree first, then stopped at the push with a message saying nothing was done. `release` from a branch whose push lands on `main` or `dev` refuses too, naming `sync --direct`. The plan's push line names the remote when it isn't origin, and `repo connect`'s line names the push that runs.

- `br merge`, `pr ok` and `release` refuse before the plan when git won't push a branch they push after checking it out, such as `dev` tracking a branch of another name under `push.default=simple`. That covers `br merge`'s target, the merge back into `dev` after a hotfix, and `release`'s default branch and `dev`. They merged or tagged first, then stopped at the push. Each push's line in the plan names where it goes when that isn't origin's branch of the same name.

- `br merge`, `pr ok`, `release` and `repo connect` refuse before the plan when a branch they push would go to a remote other than origin, through `pushRemote`, `remote.pushDefault` or an upstream on that remote. `br merge` pushed `dev` there, then deleted the merged branch on origin, which never got the merge. `release` pushed `main` there and the tag to origin, and every run after said it was finishing the release. The refusal names `git config branch.<branch>.pushRemote origin`. `sync` and the other commands that only save your work still push it to a fork.

- `br merge` deletes the merged branch on origin only once origin shows the merge, so a `pushurl` that sends the push to another repo leaves the branch where it is.

- `br merge` warns before its push of `dev` sends commits made on `dev` itself, the way `sync` there does, and with `-q` it refuses. So does a hotfix's merge back into `dev`, from `br merge` and `pr ok`. They used to go to origin's `dev` with the merge, at exit 0.

- `sync`, `br switch`, `br create`, `br hotfix` and `release` warn before they push a branch back up that origin deleted, most often when its pull request merged, and with `-q` they refuse. Their push put it back on origin as a new branch. `git branch --unset-upstream` first says the push is meant.

- `br switch` from `main` or `dev` with commits origin doesn't have yet warns before it pushes them, the way `sync` does, and with `-q` it refuses unless given `--direct`. It used to push them straight to origin's `main` or `dev` and exit 0.

- `br create` and `br hotfix` off `main` or `dev` stop when the pull's restore of your edits conflicts, list the files, and point at the stash git kept, as `pullcom` does. They used to make the branch and push it over the conflict markers, and say Done.

- When the pull's restore of your edits conflicts, `sync`, `br switch`, `br create`, `br hotfix`, `br merge`, `pr create` and `release` say to run themselves again once it's resolved, with `--staged` when it was given. They said to run `pullcom`, which commits but doesn't push, switch branches or open the pull request.

- A submodule with its own edits or untracked files no longer stops `pullcom`, `sync`, `br switch`, `br merge`, `br create`, `pr ok` or `release`. They tried to commit it, found nothing to commit, and failed. `br switch` off `main` no longer refuses over it, `sync` on `main` no longer calls it a direct push, and `release` no longer counts it as something new.

- With `status.showUntrackedFiles=no` set, untracked files count as work. The plan said the tree was clean, then `sync` on `dev` committed them and pushed them straight to origin at exit 0, past the direct-push refusal. `br switch` off `main` or `dev`, `pr ok`, `release` and `repo connect` read them the same way now.

- With `diff.ignoreSubmodules=all` set, a submodule moved to another commit is committed, as it is without the setting, on git 2.39 too. It used to be left out of the commit. A `git status` that fails, as git 2.39's does over `status.showUntrackedFiles=false`, no longer reads as a clean tree. The plan says the status failed and gives git's reason, and `repo connect` with no commits goes on to the commit, which shows git's error, rather than saying there's nothing to publish.

- With `log.showSignature` set, `pr create` with no title names the pull request after the last commit's subject. It used to send the signature check ahead of the subject, as one title. With `column.ui=always` set, a bare `release` counts on from the newest tag. It used to read every tag as one, and refuse with "Tag already exists". With `i18n.logOutputEncoding` set to another encoding, a title with accents is sent as UTF-8.

- `pullcom`, `sync`, `br switch`, `br merge`, `br create`, `br hotfix`, `br prune`, `pr create`, `pr ok`, `release`, `repo create` and `repo connect` refuse while a merge, `git am`, cherry-pick, revert, rebase or bisect is stopped partway, and name the commands that finish it and drop it. They used to commit the half-done work under their own message, or switch branches and leave the rest of a cherry-pick range or patch series to apply onto the next branch. A stopped rebase was refused only as a detached HEAD.

- In a sparse checkout, a command that commits the whole tree refuses before its plan when a new or edited file sits outside the checkout, and names the file. `git add --all` used to stage the rest and then fail over a new file, after the pull, with the index left half staged. An edited one was left out without a word, and the command said Done.

- A syntax error from `release` or `raw` that quotes what was typed shows a control character by name, as every other error does, so an escape typed by mistake no longer changes the terminal's colors.

- With commits on `main` or `dev` that origin doesn't have, `sync` and `br switch` name a way to move them to a new branch that works: `git checkout -b <branch-name>`, then `git branch -f main origin/main`. They named `br create`, which takes a dirty tree along but leaves commits on `main`, so the next `sync` refused again. A dirty tree alone still gets `br create`. `pr create` from `main` or `dev` with commits on it names the same way off.

- A token typed in a URL no longer shows in an error. `gitsby repo create https://user:TOKEN@example.com/o/n.git` printed it twice, and so did any refusal that quotes back what was typed, such as `br switch` and an unknown `repo` word. An origin URL with a newline in it, or a password with an `@` in it, also showed its token in `status` and `repo url`. Each shows `***` in its place now.

- `br create` refuses `@{-1}` and other names git reads as another branch, before anything runs. It used to commit, push and check out `dev` first, then fail.

- `br create` and `br hotfix` refuse before anything runs when the branch they start from has no commits yet, and name the command that makes the first one. They renamed the empty branch to the new name, then failed to push it.

- `br merge` refuses before anything runs when the branch shares no commit with the one it merges into, as a branch with no commits yet or one made with `git checkout --orphan` does. It used to commit, push and check out `dev`, then stop there when git refused to merge unrelated histories. In a shallow clone that cuts off the shared commit, it names `git fetch --unshallow`.

- `pr create` refuses before anything runs on GitHub and Gitea when the branch shares no commit with the one the pull request goes into. It used to push the branch, then the git host refused the pull request. GitLab opens one, so a GitLab repo goes on as before.

- The plan for `br merge` in a clone with no local `dev` yet shows the 1 atomic push the run makes. It listed a push and a separate delete.

- An accounts file stamped with a newer SHCL format than this build reads says so, and `account set` and `account unset` refuse before their plan. It used to be read with no word, and `account set` showed its plan, then failed to save.

- Converting an SHCL 2.x accounts file keeps a value where a quote comes before a `#` or a `,`, such as `name: O"Brien#2`. It used to cut the value at the `#` and say the lines were re-spelled to keep their values. A line that can't be kept that way leaves the file as it is, and the notice names the line.

- Converting an SHCL 2.x accounts file keeps a value holding a byte that isn't UTF-8 the way 2.x read it, as the replacement character U+FFFD. It used to keep the byte, so the value read differently after the conversion, with no word about it.

- Converting an SHCL 2.x accounts file keeps what 2.x read from a name, email or key file with a comma, such as `name: Doe, Jane`, from a `* item` with a quote before a `#` or a `,`, from a line holding only a no-break space or a form feed, and from a first line after a byte-order mark. It used to read the name as a list, cut the item at the `#`, end the account's block at the blank line, and cut line 1's value at a `#` after a quote.

- A v2.1.0 accounts file reads, and converts, as v2.1.0 read it when a value starts with `#` and has a comment after it, such as `name = # #`, or when a form feed or vertical tab sits around a key or a value, or before a `#` comment. The first read `#` as the name, where v2.1.0 read it empty. The second kept the form feed in the value, and the comment with it, and a line starting with one was listed as ignored.

- In a clone that fetches only some of origin's branches, as `git clone --depth 1` and `--single-branch` make, `br create`, `br hotfix`, `br switch`, `br merge`, `br prune`, `pr create`, `pr ok` and `release` refuse while origin's `dev` can't be seen, and name `git remote set-branches origin '*'`. `br merge` used to go into `main` there and push it, passing over origin's `dev`. `br create`, `br hotfix` and `br switch` also refuse a branch the fetch doesn't bring in. `pullcom` and `sync` work as before.

- `br create`, `br hotfix`, `br switch`, `br merge`, `pr ok` and `release` refuse before anything runs when a branch they check out is checked out in another worktree, or being rebased or bisected there, and name it. They used to commit and push first, then stop at the checkout. A worktree folder deleted by hand still holds its branch, and the refusal names `git worktree prune` for it.

- `pr ok` run from a branch other than the PR's, with an upstream of its own, says in its plan that it pulls that branch and stays on it, which is what it does. The plan said it would check out and pull the branch the PR merges into.

- An accounts file last written before the first SHCL 3 module Gitsby used, or with no real time, as a Nix store gives, is read as it is rather than re-spelled as that module's. The copy a conversion keeps has the file's own time, so moving it back reads as the file did. Where the folder can't be written, the notice says so rather than blaming a lock.

- `repo clone` ends on the `dev` branch, tracking origin's, when origin also has a tag named `dev`. It used to leave the clone detached at the tag and say Done, and the next command refused.

- A message typed as a word beside `-m`, as in `gitsby pullcom 'first message' -m second`, is refused. It used to commit with the `-m` one and drop the other without a word. A `pr create` title typed beside `-m` is refused the same way.

- `-m` given twice, as in `gitsby pullcom -m first -m second`, is refused. It used to commit with the last one and drop the rest without a word. A `pr create` title given twice is refused the same way.

- The Incoming list in `status` and the plans shows the change and the file name in columns, and a rename as `old -> new`. It used to show an escape for the tab between them.

- The Incoming list shows only what the upstream's commits change. On a branch both ahead and behind, it used to list your own unpushed commits too, a new file as deleted.

- `account apply` gives each account its own fragment. Two accounts with the same login add their names to it, and that could be a third account's own name, such as `work` beside `jim_work`, so both wrote one file and a repo in one folder took the other account's email. The one named for its own login keeps the name, and the other gets a number on the end, such as `github.com_jim_work_2.gitconfig`. Re-run `gitsby account apply` to get it.

- The `was:` and `becomes:` lines in `account set`'s plan show the line as the file has it, key, quotes and comment included. They used to rebuild it from the key and value, so the plan could show `email: c@d.e` where the file got `Email: "c@d.e"   # work mail`.

- `account unset` on a key written on a dotted line, such as `account.work.email`, shows the `account:` and `work:` lines the save writes in its place. Its plan named only the key's line, and showed it as `email: a@x`.

- The fetch before a command, and the other checks that reach origin, give up on an http or https remote that takes the connection and then sends nothing for 30 seconds. They used to wait until stopped. One that never finishes its TLS handshake still takes curl's 5 minutes. A push, pull or clone is left to git, as is a limit set in `GIT_HTTP_LOW_SPEED_LIMIT` or `GIT_HTTP_LOW_SPEED_TIME`.

- On Windows, Gitsby no longer runs a `git.bat` or `git.cmd` that comes ahead of `git.exe` on PATH, nor any other batch file for a tool it runs. Windows hands a batch file to cmd, which reads the arguments again by its own rules, so `br switch` to a branch named `x&ver` ran `ver`, and a `%NAME%` in an argument was replaced. Gitsby now passes over a batch file and takes the next one on PATH, and when there is no other, the "Not found in path" error names the batch file.

- After `account set` changed an account's login, email or token file, Gitsby went on acting as the old login, with the old email and token, until `account apply` ran again. It read the copy `account apply` had written for plain git. It now goes by the accounts file, and `account set` says when plain git needs `account apply` again.

- When origin answers but the fetch of a submodule fails, as when the submodule's own remote has moved, Gitsby says so and goes on with the pull. It used to take the failure as being offline, so `pullcom` skipped the pull and said Done with the branch still behind.

- After a pull that moved a submodule to a newer commit, `pullcom` and the other commands that commit no longer commit the submodule back to its old one. git moves the recorded commit but not the submodule's own checkout, so `git add --all` took the old commit, and the next push undid origin's move. Gitsby now leaves out a submodule checked out behind the commit the branch records, warns, and names `git submodule update`. For a move back made on purpose, the warning names `git add <folder>` and then the same command with `--staged`. `br switch` off `dev` no longer refuses over it, and `sync` on `dev` no longer calls it a direct push.

- With `submodule.recurse` set, the pull updates the submodules again, as `git pull` and v2.1.0 do. The pull became a `git merge`, which never reads that setting, so the submodule stayed on its old commit and every run warned about it. Gitsby now runs `git submodule update --recursive --checkout` after the merge, and the plan lists it.

- After a pull or switch that drops a submodule, `pullcom`, `sync`, `br switch` and the other commands that commit no longer commit its folder back, nor push it. git leaves the folder, since it holds a repository, and `git add --all` took it as a new submodule with no `.gitmodules` entry. Gitsby now leaves out a folder that holds a submodule the branch doesn't have, warns, and names `git submodule add` for keeping it. A repo you made in the tree yourself is still committed.

- For a branch held by a locked worktree whose folder is gone, the refusal names mounting the folder again, or `git worktree unlock` and then `git worktree prune`. It used to name prune alone, which passes over a locked worktree, so the next run refused the same way.

- On Windows, the `git worktree unlock` line for a locked worktree, and the `git add` line for a submodule left out of a commit, quote the folder the way PowerShell reads it. They quoted it for sh, so a folder with an apostrophe in its name gave a line PowerShell couldn't read. Elsewhere a folder with nothing a shell reads in it is no longer quoted, as in the other lines Gitsby gives to paste.

- `repo connect` and `repo create` refuse before anything runs in a shallow clone, naming `git fetch --unshallow`, since git refuses to push its cut-off history to a new repo. `repo connect` also refuses a local repo with a working tree that has the branch it would push checked out. Both used to commit and add the remote, and then the push failed, on every rerun too.

- A hotfix's `br merge` merges `main` back into `dev` before it deletes the branch, so a run stopped part way can be run again from the branch, and finishes. It used to delete the branch first, and a run stopped after that left `dev` without the hotfix. From `main`, `br merge` names `git merge --no-ff origin/main` on `dev` when `dev` lacks it.

- `pr ok` of a pull request into `main` that is already merged finishes the merge back into `dev` when `dev` doesn't have it, as after a run whose `gh pr merge` failed after merging. It used to say only that the pull request was merged.

- `release` run again after it stopped between its push of `main` and bringing `dev` up to the release, finishes it: it pushes the tag and moves `dev`. It used to say there was nothing new to release, and `dev` stayed behind `main`. Run from `dev` with uncommitted changes, it refuses before it starts and says to set them aside with `git stash`, as from the default branch.

- The merge back into `dev` after a hotfix makes a merge commit under `merge.ff=only`. It used to be refused, and the run said `dev` was still mid-merge when no merge had started.

- The `git merge` lines Gitsby prints for a merge by hand say `--no-ff`: after a conflict in `br merge`, `release` or a hotfix's merge back into `dev`, and for joining unrelated histories. Under `merge.ff=only` git refused them as printed.

- `br create` and `br hotfix` of a branch that's here but not on origin yet, as after a run stopped before its push, say so and name `gitsby sync` to publish it. They said to switch to it, which doesn't publish it. A branch that tracks `dev`, as `branch.autoSetupMerge=always` or `inherit` sets up, gets the same answer, with `git branch --unset-upstream` first.

- `raw` says it isn't acting as the folder's account when no token of the account's was used, because the account is for another host than the repo's or has no token, and names what of the account still applied. It used to say it was acting as that account.

- With `GIT_DIR` exported, as a git hook does, `pullcom` and the other commands that commit now treat submodules the same as without it. A submodule moved forward read as behind and was left out of the commit, and the folder of a submodule origin dropped was committed back. `repo connect` refused an empty bare repo as checked out, and `repo clone` didn't check out dev. Gitsby's git calls on another repo read this one, since `-C` doesn't override `GIT_DIR`.

- With a relative `GIT_DIR` and `GIT_WORK_TREE` exported from a subfolder, `sync` and the other commands that commit leave the folder of a submodule origin dropped out of the commit, as they do with an absolute `GIT_DIR`. The run stopped at exit 1 with the folder still staged, so a later `git commit` took it back, and `br switch` refused to leave dev over a folder holding only that submodule.

- `whoami` and `status` say when git gets no token from the account here: on an https origin that names a port other than 443, which can be another server, or on a plain http origin. They said `git over https` beside the account, and git asked for a username.

### Downloads

| OS      | amd64                                                                                                                  | arm64
| :---    | :---                                                                                                                   | :---
| Linux   | [gitsby-linux-amd64](https://github.com/yottacore/gitsby/releases/download/v3.0.0-rc.1/gitsby-linux-amd64)             | [gitsby-linux-arm64](https://github.com/yottacore/gitsby/releases/download/v3.0.0-rc.1/gitsby-linux-arm64)
| macOS   | [gitsby-darwin-universal](https://github.com/yottacore/gitsby/releases/download/v3.0.0-rc.1/gitsby-darwin-universal)   | [gitsby-darwin-universal](https://github.com/yottacore/gitsby/releases/download/v3.0.0-rc.1/gitsby-darwin-universal)
| Windows | [gitsby-windows-amd64.exe](https://github.com/yottacore/gitsby/releases/download/v3.0.0-rc.1/gitsby-windows-amd64.exe) | [gitsby-windows-arm64.exe](https://github.com/yottacore/gitsby/releases/download/v3.0.0-rc.1/gitsby-windows-arm64.exe)
| FreeBSD | [gitsby-freebsd-amd64](https://github.com/yottacore/gitsby/releases/download/v3.0.0-rc.1/gitsby-freebsd-amd64)         | [gitsby-freebsd-arm64](https://github.com/yottacore/gitsby/releases/download/v3.0.0-rc.1/gitsby-freebsd-arm64)

Checksums: [SHA256SUMS](https://github.com/yottacore/gitsby/releases/download/v3.0.0-rc.1/SHA256SUMS). Installers: [install.bash](https://raw.githubusercontent.com/yottacore/gitsby/v3.0.0-rc.1/install.bash), [install.ps1](https://raw.githubusercontent.com/yottacore/gitsby/v3.0.0-rc.1/install.ps1).

## v3.0.0-beta.1 - 2026-11-08

### Notes

- This release was stalled for a while waiting on [SHCL](https://github.com/yottacore/shcl) v3, the format the accounts file is now written in. SHCL v3.0.0-beta1 is finally out, so this release could go out with it.

- The Bash and PowerShell builds are frozen at v2.1.0 and will not gain features. Development continues in a single Go build, which keeps every command that works today - where a command is renamed, the old name keeps working. The two scripts stay in the repository as a reference, and would be reopened only for a production fix.

### Added

- The installers install the binary this machine needs, chosen by platform and architecture, and check it against the release's published `SHA256SUMS` before it lands. There is no unverified route left: where the checksum can't be fetched or can't be computed, the install stops instead of carrying on. Where a release publishes nothing for a platform, it says which ones it did publish and how to build the rest.

- FreeBSD joins the published platforms, amd64 and arm64 both, alongside Linux, Windows and macOS.

- `--staged` commits only what is already staged, on `pullcom`, `sync`, `br create`, `br hotfix`, `br switch`, `br merge`, `pr create` and `release`. Unstaged edits and untracked files stay where they are, and come along on a branch switch the way plain `git` carries them. The plan lists which files get committed and which stay behind. Where git would refuse a pull or a checkout over the edits left behind, the run stops before its plan, with nothing done.

- macOS gets one universal binary that runs on Intel and Apple silicon alike, in place of one per CPU. Both installers take it on any Mac.

- `whoami` shows who commands in this folder act as - the account, the ssh key and who it authenticates as, the commit author, and the git host login - without the branch and working-tree state `status` prints around it. It answers outside a repository too, which is where the question comes up before a `repo clone` or `repo create`. `who` and `identity` are accepted spellings of it.

- Other Git hosts are first-class. Gitsby looks at where `origin` actually points and picks the tool that serves it: `gh` on GitHub, `tea` on Gitea and Forgejo (found under `tea-cli` too, which is how some distributions ship it). Everything that is only Git - branching, committing, pulling, pushing, merging, pruning, releasing, and re-spelling a remote between HTTPS and SSH - now works on any host with no host-specific client installed at all.

- Accounts can say which git host they are on, with `host` and `user`. An account's token is only applied where it can be used, so a GitHub token is never handed to a push at somebody else's host, and the identity block says which two hosts disagreed. A non-GitHub token is exported under its own variable rather than as `GH_TOKEN`, which `gh` would otherwise pick up. `account list` shows the host each account is on, marked as the default where the file never said, and both it and the identity block name the account's own login instead of looking only for a GitHub one.

- The credential helper reads both the token and the username from the environment, so nothing from your config file or `GITSBY_ACCOUNT` is ever part of a command Git runs.

- The identity gate covers every host, not just GitHub's. A pull request opened through `tea` while `git` pushes as a different key is refused the same way the `gh` version always was, and the refusal names the tool that would have acted. The check on commands that push with plain Git - `sync` above all - now reads the account's login on the host in question, so an account identified by `user` rather than `ghAccount` is compared instead of skipped.

- The identity block has a `Git host` line for hosts `gh` does not serve, naming the host and who its CLI holds a login for. Previously it simply printed nothing there.

- `account set <account> <key> <value>` writes one key into an account's block of the accounts file, so the fixes the identity block suggests can be typed as a command rather than made by hand. It shows the edit before making it, refuses a key nothing reads instead of leaving a line that is silently dropped, and keeps every other line of the file as it was, spacing and comments included. It creates the file if there isn't one yet, with a header naming the keys.

- `account unset <account> <key>` removes a key from an account's block, every line of it, and shows each line before asking. It takes out a key nothing reads as well, where the block has one. A key already gone is nothing to do.

- The Windows binaries carry an icon and version details. Explorer shows the gitsby logo instead of the blank default, and Properties reads a version, description, copyright and file name off the file itself.

- Every build carries a build number alongside the version: `gitsby v2.1.0 build dbrk8`. It is the number of minutes from the start of 2000 to the commit the build was made from, in Crockford base32 - five characters, and none of the letters that get misread when somebody reads one back over the phone. Taken from the commit rather than the clock, so the same source always gives the same build number and a published binary can still be rebuilt to the checksum it was published with. `--version`, the help screen and the release notes all name it.

- A build between releases adds its commit's date after the build number, as `gitsby v3.0.0-beta.1-4-ga12019f build dbsh4 (2026-10-23)`. A release build shows no date.

- Commands say which build produced their output, on a line of their own above it, so a report of something going wrong carries the version and build number without anyone having to ask for them. `-q` leaves the line out, and `raw git` and `raw gh` still hand their tool's output straight back with nothing added.

- `raw` also runs `tea`, `glab`, `lazygit` and `tig` as the folder's account. tea and glab get the account's token for the repo's host, never a GitHub one. A tea older than 0.11 can't take it, so when its own login for the host is somebody else Gitsby warns, and `-q` refuses. `--any-identity` before `raw` works now too, and runs the tool with no account applied.

- Gitsby won't run under the name of a tool `raw` runs, such as a link to it named `gh`. It used to read gh's arguments as its own and answer "Unknown command". Now it says to run it as `gitsby raw gh` instead.

- `--about` prints what Gitsby is, who wrote it, the license it is under, and where it lives. `--donate` prints the sponsorship link. Both work outside a repository, and both are spelled as bare words too.

- The accounts file takes `~`, `${HOME}` and `%USERPROFILE%` as the home folder on every platform, with either slash, so one file synced between Windows and Linux applies on both. No other variable is expanded, and a rule that starts with one is listed as ignored.

- The release notes list the downloads in a table, one row per OS and one column per CPU, with each cell linking its file. macOS has one file for both CPUs, so it sits under both. The checksums and the two installers are on a line below the table.

### Changed

- `status`, `whoami` and every command's identity block ask gh and ssh who you are at the same time, not one after the other, and read gh's active account from gh's own config instead of asking GitHub. In an account folder on a slow network that waits about a third as long. `account list` asks gh about every account at once.

- `account apply` names each account's git config file for its host and login, such as `accounts/gitea.com_ada.gitconfig`, so the same login on two hosts no longer looks like one account. Two accounts that share both also carry their own names. A file left from an older name is listed in the output and kept.

- `--version`, `--about` and `--donate` work after a command, as `--help` always has. `-v` still counts only as the first word, so it can't turn a command into a silent no-op.

- `--version` prints its one version line and nothing else, with no blank lines. The copyright and license lines stay in `--help` and `--about`.

- `repo clone` names the folder it clones into in full, in the plan and after. The git command it runs keeps the folder as typed.

- The accounts file is in [SHCL](https://github.com/yottacore/shcl) now - `key: value`, one indented block per account - read and written through that format's own module rather than a parser of Gitsby's own. Several folders for one account are a list: `path: [~/dev/work, ~/dev/other]`. Key names settle on lower case (`ghaccount`, `tokenfile`, `sshkey`, `pathcontains`); the file takes any casing. A file in the old flat `key = value` layout is converted on the first run that reads it, with its comments kept, and the old file stays beside it under a dated name. A file `account set` creates ends with a footer naming the format and where its syntax is written down. A backslash is plain text, quoted or not, so a Windows path is typed as it is: `path: C:\dev\work`.

- The accounts file lives where each platform keeps one, and each platform is asked in its own terms. Windows reads `%APPDATA%\gitsby\config.shcl`; macOS reads `~/Library/Application Support/gitsby/config.shcl`; Linux and FreeBSD read `$XDG_CONFIG_HOME/gitsby/config.shcl`, then `~/.config/gitsby/config.shcl`. The first of those is also where `account set` creates a file when there is none, and where the identity block points you when it has advice about one.

- `XDG_CONFIG_HOME` is read on Linux and FreeBSD only, and `APPDATA` on Windows only. Each is one platform's variable and means nothing on the others: reading `APPDATA` under Linux put a name that a Wine or Samba install can leave set on the list of places Gitsby looks for credentials, and reading `XDG_CONFIG_HOME` under Windows let an MSYS shell's session answer for a Windows one. `~/.config` is still read last on Windows and macOS, where earlier versions left their file.

- `update` is now `pullcom`, which names both halves in the order they run rather than reading like it updates gitsby itself. It also answers to `update`, `pull`, and every partial spelling from `pullc` through `pullcommit`. `sync` is unchanged; the pair was the unclear part, not either word alone.

- `br land` is now `br merge`, the word most people reach for first. `br land` still works.

- On Windows, every path Gitsby works out itself is spelled the Windows way - backslashes and an upper-case drive letter. `account list` prints each rule the way the config file writes it. It was showing folder rules in the internal form paths are matched in, lower case with links resolved, so the folder on screen was one nobody had typed.

- One word per thing, across every screen. The current directory is `Current dir` everywhere; `status` and `whoami` called it `Directory` and `account list` called it `Here`. `account list`'s `Resolves to` is now `Account`, which is what `status` already called the same answer - the old label named no actor, so the first question it raised was who was doing the resolving. A folder with nothing configured gets `(nothing configured)` and nothing further; it used to go on to name `gh`, which is wrong on every host `gh` does not serve and answers a question about Git's own fallback that nobody asked. An account that resolves but names no login no longer assumes `gh` either - it names whichever tool serves that account's own host, and names none where there is none.

- The identity display now says where the account it is using came from, and which file that is, on their own lines: `From: An account block named 'acme', because its folder rule covers this directory.` and `File: /home/pat/.config/gitsby/config.shcl`. The old `(from config 'acme')` named neither, and "config" is ambiguous here - `gitsby.ghAccount` is a Git config key and the account blocks are not.

- Where an account resolves but cannot be applied, that block goes on to explain it rather than trailing one long clause off the end of the line. It says which half of the account did still apply - an SSH key and a commit identity go in whether or not a token does - why the rest didn't, and the `account set` command that fixes it.

- The identity block says `Git host` rather than `Forge`, there and everywhere else it appears. "Forge" is a word for people who already knew the answer, and this block exists for the people who don't.

- `pr` no longer requires `gh` to be installed before it will look at your arguments. It establishes the host first, so a repository on another host is told which tool it needs rather than told to install a GitHub client it would never use. `pr` on a repository with no remote at all now says so outright instead of failing further in.

- `repo url` re-spells a remote between HTTPS and SSH on any host. It only ever rewrote text - it asks the host nothing - and refusing everywhere but github.com was a limitation of the URL parser rather than a rule.

- The ssh identity probe understands Gitea's greeting as well as GitHub's, so the SSH line names the account on a Gitea remote instead of reporting it unknown.

- The old spellings are permanent, not a deprecation period. Nothing that works today stops working, and no script needs editing.

- `repo clone` takes `owner/name` as well as a full URL, the way `repo create` and `repo connect` already did - and takes it before showing you the plan, rather than failing on it afterwards.

- `release` with nothing new to release now exits 0 and says so. Every other command treats nothing-to-do as success, and re-running one is meant to be safe.

- `yes` at a confirmation prompt is a yes. Only a bare `y` counted before, so the word most people type aborted the command.

- Options with no command - `gitsby -q`, `gitsby -q --help` - print the command list. The first reported an unknown empty command; the second printed nothing, because `-q` was silencing help somebody had explicitly asked for.

- Trailing arguments are refused everywhere now. `pr <number> extra` was the one place an extra word was silently dropped, and `pr create` with an unquoted title now gives the same quote-your-message hint the other commands give.

- An option typed between `raw` and the tool says where gitsby's own options go, instead of calling it a subcommand nobody has heard of.

- The installers' `--arch` (`-Arch`) picks the binary now. It was accepted and ignored while the product was one script that ran everywhere. `--ref` became `--tag` (`-Ref` became `-Tag`), because what it names is a published release rather than any git ref; both old spellings still bind.

- Installing on Windows through the Bash installer now points at the PowerShell one, which is the one that also puts the install directory on PATH.

### Fixed

- A path with a space in it is printed on one line, however long. On macOS the accounts file is under `~/Library/Application Support/`, and a long path was broken at that space, so it couldn't be copied.

- A doubled slash in a folder rule is folded even when the folder doesn't exist yet, such as a clone target. Only a folder already on disk had it folded.

- A key given two different values for one account, such as two blocks with the same name, is listed as ignored with its line number. The last value was read and the rest dropped without a word, so a GitHub block and a Gitea block under one name mixed their host and email. `account set` now edits the key in whichever block holds it; it always edited the first block, which could leave a later block's value as the one read. A repeated top-level `protocol` is listed the same way, and so is a repeat in a 2.x flat file.

- `account set` no longer replaces an accounts file it can't read. It names the file, says why and what to do, and writes nothing. It also refuses when a file turns up while it runs, or when a link where the file goes points at nothing.

- `br prune` no longer deletes a branch on origin that has moved since your last fetch. It asks origin just before deleting, leaves a moved branch alone, and reports one already deleted there instead of abandoning the rest. This happened with `--no-fetch`, or when someone pushed while the prompt waited. With `--no-fetch` and origin unreachable, it now says so instead of guessing the branches were already gone.

- A folder rule has to be absolute or start at the home folder. A relative one is listed as ignored and `account apply` no longer writes it, since git read `path: .` as the whole home folder, in 2.1.0 as well. `account set` turns a relative path into the folder it names from where you run it, and `account list` warns about a relative rule an earlier `account apply` left in your global git config.

- `repo clone` picks its account from the folder the clone lands in, not the folder you launched it from. Cloning into your personal tree while standing in a work repository used the work account - the one case where the folder that decides is not the one you are in. A `gitsby.ghAccount` set on the surrounding repository no longer follows the clone out of it either, and the owner of a repository being cloned is not taken as evidence that it is yours: with no rule for the destination, gh stays on its own account.

- A folder rule written through a symlink now claims the folder. A path that goes through a link - a synced folder, a stable name pointing at a dated one, a home directory that is itself a link - was compared against the folder's real name and matched nothing, so the account silently never applied. `account list` looked right while this was happening; it now marks the account in force either way.

- A repository that sets its own commit name or email keeps it. An account naming both used to replace whichever one the repository had set, if the repository had left the other alone. The account still fills in the half that isn't set.

- The note that a hotfix changes shipped code appears wherever you run `br merge` from. It only appeared from the top of the repository, and was silently missing from any subdirectory.

- `GITSBY_ACCOUNT` naming a configured account applies that account. Where the account named no GitHub login of its own - a commit identity and an ssh key and nothing else - the name was read as a bare login instead: none of the account applied, the key fell back to whichever one ssh picked, and the account's own name was reported as the GitHub login the run was acting as. A folder rule had always applied such an account, so asking for one by name got you less than not asking. The same account is also kept now when a repository sets `gitsby.ghAccount` itself; an account that names no login disagrees with nothing.

- A config file saved with a byte-order mark keeps its first line. The mark landed on the first key, which was then read as one gitsby doesn't understand and dropped - and the line that reports those printed the mark along with the name, so the only warning named a key that looks exactly right. Windows editors write a mark by default.

- A tag no longer breaks a checkout or a push that shares its name. Checking out a branch only origin has failed beside a tag named `origin/<branch>`, and a new branch or a release tag failed to push beside a ref of the same name. The plan now shows `--track refs/remotes/origin/<branch>`, `git push -u origin HEAD` and `git push origin tag <tag>`.

- `gitsby.ghTokenFile` is read from your global or system git config only, never from a repository's own. A cloned repository could name any file you can read and have it loaded as a token. `gitsby.ghAccount` is still read from a repository, since it only picks among your own accounts.

- `status` names the git config a `gitsby.ghAccount` key came from. It always said "this repo's git config", even for the key `account apply` sets through your global config, and it spelled the key with a capital G.

- `account apply` tells plain git which login to use on the account's own host. It always named github.com and the `ghAccount` login, so an account on another host got nothing, and one setting both `user` and `ghAccount` named a different login than gitsby itself uses.

- A folder rule of `/`, or a bare drive on Windows, covers every folder. It covered none, and `account apply` gave git a rule that matched nothing either.

- The installers find out before the plan, not after the download, when they can't write the folder they install to. The Bash one also checks that `sudo` exists before promising it. The PowerShell one installs the binary as 755 whatever the umask, as the Bash one does, and its plan says when it creates the folder or clears copies an earlier install left behind.

- The installers check a release tag read from GitHub's redirect for `..` the same way they check a typed `--tag`. The Bash installer also says "Aborted." when the prompt gets end of input, instead of exiting with no word.

### Removed

- The installers no longer take `--release dev` (`-Release dev`). It installed the tip of a branch, which was possible while the product was a script in the tree; a branch has no published build behind it now. Typing it says so and names the two routes that exist - a release by tag, or a one-command build from source. The contributor setup scripts went with it: a Go checkout needs only Go, and the three commands are in the README.

- `--offline` is no longer accepted as a spelling of `--no-fetch`. It was undocumented, and it never did what the word says - pushes went out regardless. Typing it now says so and names `--no-fetch`, which skips the pre-command fetch. Being offline is still handled on its own: gitsby finds out by trying, and each command degrades or refuses accordingly.

### Other work

- `cicd/release.bash` builds the published binaries from an export of the tag rather than the working tree. The pipeline also records the versions of the six tools outside Go that can change a result, and warns when one differs. It compared the Go tools only, and missed one installed under `GOPATH` and not on `PATH`.

- The README's badges read what they show from the repo, the Go version included, and `.gitignore` covers what an OS or an editor leaves beside the files.

- `cicd/release.bash` is committed executable, as its usage line assumes, and a dry run no longer ends by saying it tagged and released the version.

- The demo gif runs about forty-seven seconds instead of just over two minutes, and is less than half the size. Five scenes rather than nine, and one of them stops on its confirmation and is answered on camera - the tool showing its Git and asking first is the first thing the README claims, and the demo had never shown it happening. Captions now appear whole instead of arriving a letter at a time, which had been taking more screen time than the commands they introduce.

- The installers' fallback release lookup - the path taken when the newest publication is a pre-release - now takes the highest-versioned release rather than the newest-published one, so a fix backported to an older line can never install over a newer release. The lookup also stopped depending on how GitHub formats the list, and `Get-Help` on `install.ps1` shows the real help instead of an auto-generated stub.

- `br prune` re-checks its delete candidates in one git call instead of one per branch, so pruning many branches costs the same handful of processes as pruning one.

- The remote-URL and accounts-file parsers refuse a little more nonsense: a "host" containing whitespace is treated as unparseable rather than matched against account rules, and `account.<name>.` with no key after the final dot is an ignored line rather than a half-parsed account. Both were found by the module's new native fuzz targets, which the pipeline now runs briefly every full pass.

- PSScriptAnalyzer is back in the lint stage. The Windows installer is the one piece of PowerShell that still ships, and it had been going out unlinted since the scripted build was frozen.

- `cicd/release.bash` retries the installer it runs against the freshly published release before reporting that the release isn't installable. Cutting v2.1.0 warned that it wasn't when it was: GitHub serves the tag a little ahead of its assets, and the installer stops rather than quietly skip checksum verification. A warning that fires on a good release is worse than no warning at all.

- The Bash and PowerShell builds and their installers moved to `legacy/`, and the pipeline became Go-specific: one engine instead of two, seven stages, and the Go toolchain required rather than probed. `cicd/parity.bash` was kept and repointed - it compares this build against the frozen v2.1.0 one, which is the backwards-compatibility question, and checks that `update` and `br land` still route where they always did.

- A release is now one binary per platform - linux, windows and FreeBSD, amd64 and arm64 each, and one universal macOS binary - with a single `SHA256SUMS` over the set. They are built before the tag is cut, so a target that stops compiling fails while nothing has been changed. The version comes from the tag alone; no file in the tree records it.

- `cicd/test.bash`, `cicd/parity.bash`, `cicd/release.bash` and the Go unit tests run on macOS. They assumed GNU `sed -i`, `stat -c`, `grep -P` and `date +%N`, and `~/.config` as the accounts folder. The parity check also put raw paths into a sed pattern, and `cicd/utility/test-id.bash` mints IDs without GNU date.

### Downloads

| OS      | amd64                                                                                                                    | arm64
| :---    | :---                                                                                                                     | :---
| Linux   | [gitsby-linux-amd64](https://github.com/yottacore/gitsby/releases/download/v3.0.0-beta.1/gitsby-linux-amd64)             | [gitsby-linux-arm64](https://github.com/yottacore/gitsby/releases/download/v3.0.0-beta.1/gitsby-linux-arm64)
| macOS   | [gitsby-darwin-universal](https://github.com/yottacore/gitsby/releases/download/v3.0.0-beta.1/gitsby-darwin-universal)   | [gitsby-darwin-universal](https://github.com/yottacore/gitsby/releases/download/v3.0.0-beta.1/gitsby-darwin-universal)
| Windows | [gitsby-windows-amd64.exe](https://github.com/yottacore/gitsby/releases/download/v3.0.0-beta.1/gitsby-windows-amd64.exe) | [gitsby-windows-arm64.exe](https://github.com/yottacore/gitsby/releases/download/v3.0.0-beta.1/gitsby-windows-arm64.exe)
| FreeBSD | [gitsby-freebsd-amd64](https://github.com/yottacore/gitsby/releases/download/v3.0.0-beta.1/gitsby-freebsd-amd64)         | [gitsby-freebsd-arm64](https://github.com/yottacore/gitsby/releases/download/v3.0.0-beta.1/gitsby-freebsd-arm64)

Checksums: [SHA256SUMS](https://github.com/yottacore/gitsby/releases/download/v3.0.0-beta.1/SHA256SUMS). Installers: [install.bash](https://raw.githubusercontent.com/yottacore/gitsby/v3.0.0-beta.1/install.bash), [install.ps1](https://raw.githubusercontent.com/yottacore/gitsby/v3.0.0-beta.1/install.ps1).

## v2.1.0 - 2026-08-14

### Added

- Commands that go through gh now act as the account that belongs to where you are, chosen per run rather than by switching gh's active account. The account is named in the identity block, and `--any-identity` (`-AnyIdentity`) turns it off. A remote whose owner gh has no account for - an org, or anyone else's repo - is left alone.

- Multiple GitHub accounts, chosen by which folder you are in. A config file maps a folder tree to an account, and every command run anywhere under it acts as that account - gh, git's credentials, the ssh key, and the commit identity. Read from `~/.config/gitsby/config.shcl` (or `$XDG_CONFIG_HOME`, or `%APPDATA%` on Windows), overridable with `--config FILE` (`-Config FILE`) or `GITSBY_CONFIG`. With no config file at all nothing changes.

- Git itself can now authenticate as the folder's account over https, using the token gh already holds or one named by `tokenFile` - so a second account needs no ssh key, no host alias, and no rewritten remote URLs. The token is supplied through the environment for the length of one command and written nowhere.

- `repo url [https|ssh]` shows how `origin` authenticates, or switches it between the two. Only the remote URL changes. The identity line suggests it where a repo is still on ssh but its account holds a token; `protocol = ssh` in the config says you meant it and stops the suggestion.

- `account` lists the configured accounts and says which one the current folder resolves to, and from where. `account apply` writes the same folder rules into your global git config as `includeIf` blocks, so plain `git` outside gitsby behaves identically. Re-running it refreshes only the entries it wrote, leaves hand-written ones alone, and drops rules for accounts you removed.

- `raw git <args>` and `raw gh <args>` run the real tool as the folder's account and pass everything after the tool name through verbatim, with the tool's own stdout and exit code. An existing script becomes account-correct by prefixing its commands rather than being rewritten. `GITSBY_ACCOUNT` overrides the folder for one run.

- Two optional git config keys remain, for a repo that wants to answer for itself. `gitsby.ghAccount` names the account to act as, and `gitsby.ghTokenFile` names a file holding its token. Both are read through `git config`, so an `includeIf` on the repo path selects them, and both outrank the config file's folder rules.

- `cicd/utility/include/gh-account.bash`, a sourceable version of the same selection for pipelines that call `gh` directly rather than through gitsby.

- `account.<name>.pathContains` matches a run of folder names appearing anywhere in a path, rather than a tree on this machine - so one config file can be synced between machines whose roots differ. Whole folder names only, so `alice` never matches `alice-old`. More folder names is the more specific rule, and an absolute `path` still wins when both match. `account apply` hands it to git as `includeIf.gitdir:**/github.com/alice/**`, which git globs natively, so plain `git` follows the same rule on every machine too.

### Changed

- Healing `origin/HEAD` after a fetch only runs when there is nothing to read locally, instead of on every command. It queries the remote a second time, and git 2.47 and newer write one at clone.

- The passthrough no longer asks gh which account is active. That answer named only the account being replaced, on the identity line that `raw` does not print.

### Fixed

- Git over https was handed an empty password whenever the folder's account was the one gh was already active as. The token is now supplied whenever one is found, rather than only when it replaces a different account. Because the helper sets aside any credential manager configured ahead of it, the effect was worst on the setup that needs no configuration at all: a single account, logged in to gh, pushing over https.

- A `#` after whitespace starts a comment anywhere in the config file, not just at the start of a line. A trailing comment used to become part of the value, so a folder rule could never match any directory - and a rule that never matches reads exactly like no rule at all, leaving the run to act as gh's own account with nothing said. Quote a value to keep a literal `#` in it.

- An account name is held to letters, digits, dot, dash and underscore, and anything else is reported as an unread key. The name becomes a file under the include directory, so a name with a path in it sent `account apply` to write its fragment somewhere else entirely.

- The identity line now names an account that was asked for by name, including the bare GitHub login `GITSBY_ACCOUNT` accepts. It used to appear only when some configured value had been used, so a bare login - which `raw` reports on stderr, and which selects the token a push authenticates with - printed no line at all in `status`, the command that exists to answer who a push goes out as. An account merely inferred from the remote's owner is still not shown, so a single-account machine sees nothing new.

- PowerShell: the fetch and the remote probe add their connect timeout to git's own ssh command instead of replacing it. A repo carrying `core.sshCommand` - the usual way to hold two accounts on one machine - was read with the default key, so a private repo only the account's key can reach reported as unreachable and the publishing commands refused to run.

- The identity probe asks as the key git would actually push with, following `GIT_SSH_COMMAND` and then `core.sshCommand`. It used to run a bare `ssh`, so a repo that selects its key through config - the usual way to hold two accounts on one machine - was reported as the default key's account while git pushed as somebody else. Where gh's account happened to match the default key, the mismatch check passed while both halves were wrong.

- The identity line names the key from the same source, so it can no longer report the right account beside the wrong key file.

- `fetch` and the remote probe no longer override a repo's configured ssh key. Both set `GIT_SSH_COMMAND` for the connect timeout, which outranks `core.sshCommand`, so a private repo reachable only through the repo's own key reported as offline.

- On Windows, a local-path remote on a drive letter was read as an ssh host named after the drive, so every command probed a machine called `C` for an account. `repo clone` re-run against a directory it had already cloned refused itself, and `repo connect` refused a URL matching the origin it already had - git stores a local path in the platform's own spelling, and both compared it as text against the spelling you typed.

- PowerShell: `-Config=FILE` written as one word is refused by name, instead of failing in a way that looked like nothing had happened. PowerShell can't bind a joined option through `-File`: ahead of a command it took the next word as the option's value, so `br list` arrived as `list`; after one it overflowed the positional slots. The first of those printed the whole help and exited, which `-q` then silenced completely. Use `-Config FILE` or `-Config:FILE`. The Bash build takes the joined form as it always has, and `raw` still takes it too, since it reads the real command line.

- `--config` with an empty file name is refused instead of falling back to the default config. A script expanding a variable that turned out to be empty was indistinguishable from never passing the option, so the run silently acted as whichever account the default file named - the wrong identity, on a push, with nothing said. An empty `GITSBY_CONFIG` still falls through, as an unset environment variable and an empty one are the same thing.

- Windows: a folder rule spelled the way Git Bash spells paths now resolves in both builds. The PowerShell build folded the drive letter only after asking the filesystem, and .NET reads `/c/...` against the current drive - so nothing resolved, short names were left as written, and the same rule matched in one build and not the other. An MSYS mount path such as `/tmp/...` still cannot work in the native build, and `account` now marks any folder rule that resolves to no directory rather than letting it look like no rule at all.

- The identity line says when an account was resolved but could not be applied. With no token available gh goes on using its own account, and the block that exists to answer who a push goes out as was naming the other one.

- `sync` compares identities before it pushes. The commands that push with git rather than writing through gh now ask whether the folder's account is the one origin will authenticate as: a warning interactively, a refusal unattended, and `--any-identity` (`-AnyIdentity`) says it was intended.

- `account apply` also writes `credential.https://github.com.username`, so plain `git` over https asks for the folder's account instead of whichever credential the helper happened to hold first. It wrote the ssh half and left that gap open.

- PowerShell: an unknown option is named. It landed in the remaining-arguments slot, left the command empty, and got answered with the whole help text - or under `-q` with nothing at all but an exit code.

- `br prune` asks git once per target ref instead of twice per branch. The re-check immediately before each delete stays: that one is the safety net, not the survey.

- `account apply` writes its `includeIf` rules shortest path first. git applies includes in file order and the last match wins, while gitsby takes the longest matching folder - so a tree nested inside another account's tree got whichever account was declared later, and plain `git` then disagreed with gitsby about that one directory, which is the single thing `apply` exists to prevent.

- `--config` (`-Config`) requires a readable regular file in both builds. Bash took a directory, loaded no accounts and exited 0; PowerShell passed silently over an unreadable file. Either way the run went on to act as an account nobody chose. A config found in one of the default locations is still skipped rather than refused - nobody asserted that one was there.

- An account name is matched whatever case you type it in. Bash's loader lowercases the key on the way in but its lookup did not, so it could miss the entry it had just stored.

- Gitsby's own options all work before `raw` now. Only a handful were taken, and anything else produced "Unknown command 'raw'" - naming the one token that was not the problem. The ones with nothing to act on in a passthrough are accepted and inert; `-h` and `-v` still mean help and version.

- PowerShell: `raw` can pass git's `--` pathspec separator, spelled `` `-- ``. A bare `--` is taken by PowerShell's parameter binder before the script starts, so it can never reach the tool at all. The Bash build takes a plain `--`.

- `account apply` reports an unusable include directory in gitsby's own words, instead of a raw shell or .NET error that differed between the two builds.

- Both installers say in the plan, before you agree to it, whether the download will be checked against the release's `SHA256SUMS`. That was reported only afterwards, and on the `--release dev` path not at all - so the one route that installs an unverified file was also the quiet one. Where the plan promises verification and it then can't happen, the install stops rather than noting it in passing; `--ref TAG` (`-Ref TAG`) takes it unverified as an explicit choice.

- The PowerShell installer adds the install directory to your PATH on Windows, and says so in the plan. Nothing else on Windows does, so an install used to finish with a program that couldn't be run by name.

### Other work

- The demo now shows folder-based accounts. It ends with the same command run in two repos under different roots, resolving to a different account each time with nothing configured per repo and no flags given - and the six scenes before it, which were already acting as the work account, now say so on their identity line. The throwaway world it is built from grew a second tree and a gitsby config file to match.

- The demo's prompt shows the folder the command runs in, rather than always `~`. A demo whose point is which folder you are standing in cannot hide it. Steps that do not say get `~`, and the renderer now warns by name when a caption or command would run off the edge of the screen instead of silently cutting it off.

- Everything the demo gif is built from now sits together in `cicd/utility/demo/`, alongside a plain-language `script.txt` describing what the demo shows, scene by scene, in a form meant to be edited by hand. The renderer's own scenario file stays as the machine version of the same thing.

- Both suites now run their PowerShell leg on Windows rather than only on Linux. Test stubs get a `.cmd` sibling, since PowerShell finds a shebang script on PATH but starts nothing and reads the silence as no output; and the checks that need a confirmation to refuse no longer depend on `setsid`, which Windows has no equivalent of.

- The fuzz suite deliberately does not get that `.cmd` sibling, and skips four checks on the Windows PowerShell leg instead. Its arguments are hostile by design, and `cmd.exe` re-parses an unquoted `&` or `>` - which would run part of a vector for real and report an injection gitsby never had.

- The fuzz suite also skips its glob-shaped clone directories on Windows, so it can pass there at all. Win32 forbids `*` and `?` in a path, so native git cannot create such a work tree in the first place and the check could never be satisfied. The same vectors still run everywhere else, where they pass.

- The PowerShell build is verified on Linux, not just assumed to work there. Both suites run green on Debian, the same as on Windows.

- Refusals that only checked an exit code now check the reason as well. A build predating a command also exits nonzero when handed it, so the exit code alone could not tell a working refusal from an unknown command.

- A parity suite, `cicd/parity.bash`, runs in the test stage of both engines. It asks whether the two builds *answer the same* for one input, where the regression suite asks whether each behaves correctly - a check written per implementation passes on both while they quietly disagree, which is what every port defect that reached users actually was. It found two real divergences while being written.

- `cicd/utility/demo/demo-repo.bash` no longer removes the directory it is pointed at without checking whose it is. It took a path as its first argument and wiped it before doing anything else, so a mistyped or inherited argument took whatever lived there and still reported success. It now stamps the directories it builds and refuses to remove one it did not, along with a relative path, the filesystem root, and anything containing `..`.

- Every other recursive or forced removal in the tree names a path the script itself just created, and each one is now written so that an unset variable stops it instead of widening it. The suite checks this, and checks that no new one slips in.

- The publish preview's throwaway git directory is removed even if the run is interrupted while the preview is still on screen. The Bash build removed it only on the way out of the function, so a Ctrl-C mid-preview left an empty directory in temp; the PowerShell build already covered this.

- All three harnesses now drop the two settings that reach them from an ordinary working terminal and outrank everything they pin: `GIT_CONFIG_COUNT` and its numbered keys, which beat every config file including a repo-local one, and an inherited `GH_TOKEN`. A run carrying either still reported a count and a list of names - the checks were simply no longer about what they said.

- `cicd/release.bash` cuts a release end to end, in three phases so a failure never leaves a half-cut one: verify and change nothing, land, then publish and prove by running the documented installer against the published release. `--dry-run` says what it would do. It guards the two things that have been forgotten by hand - the two builds agreeing on the version, and the history footers carrying an entry since the last tag. The gate it runs is the pipeline engine belonging to the platform it is on, rather than always the Bash one.

- The pipeline fast-forwards from origin before it builds anything, in both engines. Its only pull used to be in the publish stage, which runs after lint, tests and fuzz have all passed - so a change merged upstream meanwhile was pushed having been validated against the older tree. It stops on a real divergence, warns and carries on when offline or with no upstream, and `--no-sync` (`-NoSync`) skips it.

- The test suite no longer reads whatever accounts the person running it has configured. It already isolated git config and the commit identity; the accounts config decides which account a command acts as, and a single line in a real one failed three checks per implementation.

- The README is a landing page again: what it is, the commands, a worked example, and the install, with the depth moved to `accounts.md` and `workflows.md`. It also now says up front that gitsby picks a GitHub account by folder, which was the one thing in this release it never mentioned.

- `cicd/release.bash` reads the changelog from below the commented-out template at the top of the file. All three of its readings took the first heading that matched and so found the template's, which would have retitled the template instead of the section being released, left that section saying vNEXT, and published the empty template as the release notes - non-empty text, so the warning that exists for exactly this never fired. The template's heading is spelled `TEMPLATE_vNEXT` as well, so either guard is enough alone.

## v2.0.2 - 2026-07-31

### Added

- The pre-flight display for `br create` and `br hotfix` now names the branch it is about to make, and the branch it will come off: `New branch ...: main :: hotfix/readme`. The current-branch line reports where you are standing, which for a hotfix started from `dev` is not where the new branch begins - so nothing on screen connected the two.

- `br list` now says what the repo's default branch is before listing.

### Changed

- Branch names in the status and pre-flight display are shown against the branch they land on, as `dev :: feature/retries`. `main`, `master` and `dev` are shown bare, since they are not branched off anything you would work from.

- The repo's default branch has its own line rather than being appended to the current-branch line in parentheses.

- The status block labels the branch you are on `Current branch:` rather than `Branch:`, so it reads against the `Default branch:` and `New branch:` lines beside it.

### Fixed

- The PowerShell installer verifies the download again. It read the release's `SHA256SUMS` as text, but GitHub serves that file as binary and PowerShell returns the body as raw bytes for anything it doesn't consider text - so no checksum was ever found, the default install went unverified, and it said the release had no `SHA256SUMS` when it did. The Bash installer was never affected.

- `br list` no longer refuses to run in a repo whose default branch can't be told. It is a read-only command - like `status`, it now reports `Default branch: unknown` and lists the branches, which is exactly what you need to see to fix the situation.

## v2.0.1 - 2026-07-30

### Fixed

- The SSH line in the status and pre-flight display named the local login rather than the account being acted as. It asked `ssh -G` about the bare host, and with no user in the target ssh answers with the OS login name, so a push as one GitHub account displayed as another name entirely.

- The offline messages now tell the truth. A parking push with nothing to send says "Nothing to push." instead of claiming committed work awaits; the skipped-push warning names the branch it means, since the command may move off it next; and an offline hotfix land names the two commands that actually publish the default branch - a bare `sync` runs from `dev` after the back-merge and would have left the hotfix unshipped.

### Changed

- The SSH line now leads with the account the key authenticates as, resolved by asking the host, with the connection and key after it. The connect user is the same for every GitHub account and the key shown is only the first candidate ssh would offer, so neither one answered the question the line exists for. Offline it says `unknown` instead of guessing.

## v2.0.0 - 2026-07-28

### Notes

- First release since 2022, and a rewrite rather than an update.

- Commands were reorganized, and the pre-2.0 names are gone. The tool is also invoked by a new name, so nothing that worked before was silently changed underneath you.

- Gitsby now comes in two languages, Bash (for *nix, Darwin, and WSL) and PowerShell (for any platform that PowerShell v7 runs on including Linux, macOS, and Windows); with the same commands and the same behavior in each.

- Running it needs Git, plus either bash 4.4+ or PowerShell 7+. macOS ships bash 3.2 and never replaces it, and the BSDs ship none, so on those either install a current bash (ahead of `/bin/bash` on your `PATH`) or use the PowerShell build. Gitsby and its installer both say which applies rather than failing with a shell error.

### Added

- PowerShell version, `bin/gitsby.ps1`, for Windows and anywhere else PowerShell 7 runs.

- Installers for both versions, `install.bash` and `install.ps1`, run straight from a shell one-liner. Each shows its plan and asks first, installs for you or system-wide, and checks the download against the release checksums. A branch or tag given by name has to look like one, so it can't redirect the install somewhere else; and with no terminal to ask on, they stop rather than assume yes.

- Setup scripts for contributors, `install-dev.bash` and `install-dev.ps1`: clone the repo, switch to `dev`, and check the tooling.

- `repo clone` command: get a repo you don't have yet. Derives the directory from the URL, checks out `dev` when the repo has one, and re-running it is a no-op.

- `repo create` command: make the GitHub repo and publish to it in one step. Takes an `owner/name` target, creates it via `gh` (`--public`/`--private`; private by default), then initializes, commits, and pushes.

- `repo connect` command: publish local-only work to a remote that already exists and is empty, by URL or `owner/name`. Initializes the repo if needed, commits, and pushes. Refuses remotes that already have history, remotes that don't exist yet (that's `repo create`), and won't change an existing origin.

- `pr` command: open a pull request (`pr create`), list open ones, view one with its diff, or accept one (approve + merge + branch delete), via `gh`. `pr create` pushes the current branch first, targets `dev` when the repo has one, and titles the PR from the last commit subject unless you give a title.

- `release` command: merge dev into main `--no-ff` (when the repo has a dev branch), tag, and push. With no version given, bumps the patch of the latest `v*` tag.

- `br hotfix` command: branch off the default branch as `hotfix/<name>`, to correct what is already published without waiting for a release. Landing it merges to the default branch and then carries the change back into `dev`, so the next release can't undo it. Warns if the branch touched `bin/`, since shipped code on the default branch no longer matches the latest release.

- `br prune` command: delete every branch already merged into `dev`/`main`, local copy and remote copy both. Branches that aren't merged yet are listed and left alone, and there is no flag to override that. `br land` and `pr ok` clean up after themselves, but nothing cleaned up after a PR merged from the web UI, or after a branch you walked away from.

- GitHub account shown in the pre-flight for every `gh`-backed command, since `gh` acts as its own token's account rather than the one your SSH key authenticates as. Commands that write through `gh` compare the two: a confirmed mismatch warns interactively and is refused unattended, and `--any-identity`/`-AnyIdentity` proceeds anyway.

- `repo create` and `repo connect` list the files they are about to publish, before asking. It is the one command that hands a whole directory over for the first time, possibly publicly, and the list is what `git add --all` will really add - `.gitignore` and `core.excludesFile` honored - so a stray `.env` or key is visible while you can still say no.

- Pre-flight display, before the confirmation prompt on every mutating command (and on `status`): the SSH identity a push or fetch will present (host aliases resolved to the real host, user, and key), the author that will be stamped on commits, ahead/behind counts, and the files a pull would bring in.

- `--no-fetch` to skip the fetch that every command starts with, for working offline.

- `-y`/`--yes` as an alias for `-q`, and `help`/`version` as bare words.

- A PowerShell section in `git_notes_and_oneliners.md`, mirroring the Bash one task for task.

### Changed

- The PowerShell files no longer carry a byte-order mark. It stopped both installer one-liners from running at all, and stopped `gitsby.ps1` from being executable directly on Linux and macOS.

- Commands you reach for daily stay one word: `update`, `sync`, `status`, `release`. The rest are grouped under a noun - `repo clone` / `repo create` / `repo connect`, `br` / `br create` / `br switch` / `br land`, and `pr` / `pr create` / `pr <n>` / `pr ok <n>`. `repository` and `branch` spell out if you prefer.

- The pre-2.0 command names (`scompul`, `spush`, `scommit`, `spull`, `mkbranch`, `chbranch`, `list`, `mtm`) were removed rather than aliased. Not all of them worked, and 2.0 is a clean break under a new tool name.

- `br create`, `br switch`, and `br land` branch off / land on `dev` when the repo has one, else the default branch. `br land` refuses to run from the default branch.

- Pulling no longer risks stranding your work. A pull that can't fast-forward leaves the working tree exactly as it found it.

- `br create` carries uncommitted work onto the new branch instead of committing it to `main`/`dev` first. `br switch` refuses and says what to do instead.

- `br land` publishes an unpushed target branch before deleting the branch it merged, so the work always reaches the remote first.

- `release` now fast-forwards dev to main afterward, so dev includes the release merge and tag. If dev gained commits mid-release, the fast-forward is skipped with a warning instead of discarding anything.

- `pr ok` refuses when there are uncommitted changes, or commits that never reached the remote - on the current branch or on the pull request's own branch, whichever you are standing on. Merging deletes that branch, and anything only local would be outside both the pull request and the merge.

- `update` and `sync` now pull *before* they commit. Committing first created a local commit, so any remote that had moved ahead was diverged and the fast-forward-only pull refused - the everyday case. Pulling first fast-forwards and your work lands on top, keeping history linear.

- An unreachable remote now degrades pushes as well as pulls. The commands that mean something locally still run and say what they skipped - `br create` and `br hotfix` make the branch, `br switch` switches, `br land` merges, all of it publishable later with `sync`. `br land` leaves the remote copy of the branch alone until the merge has been pushed, since until then that copy is the remote's only ref to the work.

- `sync`, `pr create`, `pr ok` and `release` refuse up front when the remote is out of reach, and name what to do instead. They exist to publish, so failing halfway through on raw git output - or worse, reporting success having sent nothing - was the wrong answer.

- `--no-fetch` skips the pull as well as the pre-command fetch, in every command that pulls. It does not stop a push: it declines the incoming round trip, which is the ordinary reason to pass it.

- Mutating commands refuse to run without a terminal unless you pass `-q`/`-y`, so a piped or scheduled run can't silently confirm itself.

- A conflicted working tree is never committed. A pull whose stashed work conflicts on the way back in still reports success, so the conflict markers used to be staged, committed, and pushed. The conflicted files are named instead, and your original work is left where git kept it.

- The default branch can be called anything. It is read from the remote, then `main`, `master`, `trunk`, or your only branch. When it genuinely can't be told, commands stop and say so rather than assuming `main` - which used to mean work committed to a branch that was never checked, and a merge into the wrong one.

- `release` refuses a version it invented when there is nothing new to release, and names the tag to push if a previous run's tag never left the machine. A version you give it, and promoting a candidate, still work on an already-released commit.

- `--help` works after a command in both builds (`gitsby br create --help`). `-v` after a command is refused rather than quietly printing the version and doing nothing.

- A commit message can start with a dash: `-m '-Wall added to CFLAGS'`.

- `--public` and `--private` together are refused instead of resolving differently in each build.

- Credentialed remote URLs are masked wherever they are printed, not only in the plan.

- Remote URLs with an embedded password or token print masked.

- Status now shows a compact one-line-per-file change list instead of `git status`'s long form, truncated to the terminal width and capped so a large working tree can't scroll the prompt out of view.

- Output starts and ends with a blank line, for breathing room between shell prompts.

- Errors read as plain one-line messages instead of a script dump.

### Removed

- Every pre-2.0 command name. See the reorganization note above.

- The bare `commit` and `pull` commands. Both were ways around the workflow the tool exists to enforce: `commit` alone leaves work committed but unshared, and `pull` alone was the only place gitsby let you take upstream changes without parking your own. `update` does both, in the right order.

### Other work

- Both versions carry a regression suite and a fuzz suite.

- The demo at the top of the README is a real session, so it shows what the tool actually does rather than an idealized version of it.
