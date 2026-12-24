<!-- markdownlint-disable MD007 -- Unordered list indentation -->
<!-- markdownlint-disable MD010 -- No hard tabs -->
<!-- markdownlint-disable MD055 -- Table pipe style -->

# Multiple accounts

Most people with two GitHub accounts also have a folder for each: one tree for work, one for everything else. Gitsby takes that literally. Say which account owns which folder, once, and every command run anywhere under that folder acts as that account - `git` and `gh` alike.

Nothing here is required. With no configuration Gitsby uses whichever account `gh` is logged in as, exactly as it always did. A single-account machine never notices the feature exists.

- [Setting it up](#setting-it-up)
	- [One config file, several machines](#one-config-file-several-machines)
- [No SSH keys needed](#no-ssh-keys-needed)
- [Cloning](#cloning)
- [Teaching plain git the same rules](#teaching-plain-git-the-same-rules)
- [Scripts](#scripts)
- [The updates block](#the-updates-block)
- [Which account are you acting as?](#which-account-are-you-acting-as)

## Setting it up

One file, one block per account, `#` for comments:

~~~yaml
# ~/.config/gitsby/config.shcl

protocol: https                  # how new remotes are set up; https needs no ssh key

account: github.com_my-work-login
	path: ~/dev/work             # the folder tree this account owns
	ghaccount: my-work-login
	name: Ada Lovelace
	email: ada@work.example

account: github.com_my-personal-login
	path: ~/dev/personal
	ghaccount: my-personal-login
	email: ada@home.example
~~~

The format is [SHCL](https://github.com/yottacore/shcl): `key: value`, blocks by indentation, tabs or spaces. Key names are case-insensitive and settle on lower case. A value holding a `#` goes in quotes, and so does one with a comma or a colon followed by a space. A backslash is just a character, quoted or not, so a Windows path is typed as it is (`path: C:\dev\work`). Gitsby reads either slash.

A file written for the 2.x scripts - flat `account.work.path = ~/dev/work` lines - is converted to the layout above on the first run that reads it, comments included. The old file stays beside it as `config_backup_<date>-<time>_format-flat.shcl`, and the run says so on stderr. A file with a line the 2.x scripts couldn't read is read as it is instead, and the ignored list names that line. The first `account set` rewrites it. A file with a value that would read differently once converted, such as a name holding a byte that isn't UTF-8, is read as it is too. The run names the line, and `account set` refuses until the value is retyped.

Gitsby reads the first of these it can read, and `account set` creates the first one when none of them is there:

| Platform | Where it looks
| :--      | :--
| Linux, FreeBSD | `$XDG_CONFIG_HOME/gitsby/config.shcl`, then `~/.config/gitsby/config.shcl`
| macOS    | `~/Library/Application Support/gitsby/config.shcl`, then `~/.config/gitsby/config.shcl`
| Windows  | `%APPDATA%\gitsby\config.shcl`, then `~/.config/gitsby/config.shcl`

Each platform is asked in its own terms first. `XDG_CONFIG_HOME` is a Linux and BSD variable, set by a desktop session rather than by you, so it is read there alone; `%APPDATA%` likewise is read on Windows alone. `~/.config` comes last on every platform, since v2.1.0 looked there everywhere and a file it found has to keep being found. A new file on macOS or Windows goes in the platform's own place.

`--config FILE` (`-Config FILE`) overrides all of them, and so does the `GITSBY_CONFIG` environment variable.

If one of them is there but can't be read, other commands carry on without it. `account set` won't create a file in that case, since the new one would replace or hide it. It names the file and says what to do instead.

Per-account keys, all optional except a `path` to match on:

| Key             | What it does
| :--             | :--
| `path`          | A folder tree this account owns, as an absolute path or one starting at the home folder: `~`, `${HOME}` and `%USERPROFILE%` all mean it, on every platform, with either slash. No other variable is expanded, and a rule starting with one is listed as ignored. More than one: `path: [~/dev/work, ~/dev/other]`, one item per line under `path:`, each after a `-`, or repeat the key. The longest match wins, so a tree nested inside another account's tree belongs to the inner one. A relative path is listed as ignored, since a file cannot say what it was relative to; `account set` turns one into the folder it names from where you run it.
| `pathcontains`  | A run of folder names that appears anywhere in the path, so the same rule works on machines whose roots differ. Whole names only - `alice` never matches `alice-old`. Repeatable.
| `ghaccount`  | The GitHub login to act as.
| `tokenfile`  | A file holding that account's token, for a machine where `gh` was never logged in as it.
| `sshkey`     | A key to use instead of a token. See below.
| `name`       | Commit author name.
| `email`      | Commit author email.
| `protocol`   | `https` or `ssh`, for this account only. Anything else is listed as ignored.
| `host`       | The git host this account is on. Defaults to `github.com`, which is what every config written before this key existed meant.
| `user`       | The login on that host, when it isn't `ghaccount` - Gitea checks the username an HTTPS push presents, where GitHub ignores it.

One account can be written in more than one block, such as a second `account: work` further down that adds a key. Names differing only in case are one account too. Where a key other than `path` or `pathcontains` is given two different values, the last line is read, and each earlier one is listed as ignored with its line number. A 2.x flat file is read the same way.

Run `gitsby account` to see what it made of all that, and which account the folder you're standing in resolves to. It is the command to reach for when something went out as the wrong person. A `path` rule pointing at a directory that isn't there is marked as one that can never match, which is usually a typo. If an earlier `account apply` left a rule for a folder that isn't absolute in your global git config, it says so, and `account apply` removes it. Once any account names a `host`, the listing shows one for all of them, marked `(default)` where the file never said - an account meant for another host that never named one is the usual reason a repository there goes on using `gh`'s account.

The file is meant to be edited by hand, but you don't have to. `gitsby account set <account> <key> <value>` writes one key into that account's block - replacing it where the block has it, adding it where it doesn't, or creating the file if there isn't one yet. It shows the edit and asks before making it, refuses a key nothing reads rather than leaving a line that is silently dropped on every load, and keeps every other line of the file as it was. A few edits can't, such as a key added to an account written as `account.work.email:` lines. Then the whole file comes out in the format's own spacing, with tabs, lower-case keys and one blank line between blocks, and the plan says so first. That also drops a line that only repeats an earlier line's key and value, and the plan names each one. Where a key is given on more than one line with different values, such a rewrite can read another of them, so a save that would change what any key but the edited one reads is refused, naming the key and the line read now.

~~~console
$ gitsby account set gitea.com_my-work-login host gitea.com
    edit /home/pat/.config/gitsby/config.shcl, line 8
      was:     host: github.com
      becomes: host: gitea.com
~~~

`gitsby account unset <account> <key>` is the way back. It removes every line of that key from the account's block, a repeated `path` included, and shows each line before asking. The comment lines just above the key, and any lines indented under it, go with it and are shown too. A key on a dotted line, such as `account.work.email`, can leave `account:` and `work:` lines in its place, and the plan shows those as well. A key nothing reads can go too, where the block has one, which clears it from the listing's ignored keys. A key that isn't there is nothing to do, not an error.

Where an account isn't applying, the identity block names the `account set` line that fixes it. It won't make that edit for you: all it knows is that the file never said which host the account is for, which is not the same as knowing the account belongs to the host you happen to be pushing to - and guessing wrong means handing one host's token to another.

### One config file, several machines

`path` names a tree on the machine you're on, so a config using it can't be synced as-is: the roots differ. `pathcontains` names folder names instead, and matches wherever they appear:

~~~yaml
account: github.com_my-work-login
	pathcontains: github.com/my-work-login
	ghaccount: my-work-login

account: github.com_my-personal-login
	pathcontains: github.com/my-personal-login
	ghaccount: my-personal-login
~~~

That resolves under `C:/src/github.com/my-work-login/...` and `~/dev/github.com/my-work-login/...` alike, so the file syncs unchanged. A `path` under the home folder syncs too, since `~/dev/work` names the same folder on Windows as on Linux.

- Whole folder names only. `alice` never matches a directory called `alice-old`.

- More folder names is the more specific rule, so `github.com/alice` beats a bare `alice`.

- An absolute `path` beats a `pathcontains` when both match - naming this machine's own tree is the more specific claim. Mix them freely.

- `gitsby account apply` hands these to git as `includeIf.gitdir:**/github.com/alice/**`, which git globs natively - so plain `git` follows the same rule on every machine too.

## No SSH keys needed

The usual way to hold two GitHub accounts on one machine is a pair of SSH keys and a `~/.ssh/config` full of host aliases, which then have to be baked into every remote URL. Gitsby does not need any of that.

`user` is also what the identity check compares against on a non-GitHub host: if the account says one login and the key `git` pushes with authenticates as another, the command refuses before it sends anything, and `--any-identity` says the difference is intended. An account that names no login for the host makes no claim, so nothing is compared.

Neither the token nor the username is ever written into a config value: Git hands a credential helper to a shell, so both are read from the environment at the moment it runs. Nothing you put in this file becomes part of a command.

An account's token is a credential for the git host that issued it and for nowhere else, so Gitsby only applies one where it can be used: if `host` doesn't match the host `origin` is on, nothing is applied and the identity block says which two hosts disagreed. Each program Gitsby starts gets only its own part of the token. git gets it through Gitsby's own variable, which only Gitsby's credential helper reads, and `gh`, `glab` and `tea` each get theirs in their own environment. So the helper `gh auth setup-git` writes never sees the account's token when git asks it about another host, and a Gitea token never goes in `GH_TOKEN`, which `gh` reads. On a GitHub Enterprise host, the one `GH_HOST` names, the token goes in `GH_ENTERPRISE_TOKEN` instead, since that's the only variable `gh` reads for it. Wherever `gh` gets the token, it also gets `GH_HOST` set to the account's host, so it never picks some other host it's logged in to. Gitsby asks `gh` for a login's token on the account's own host. `gh` gets the token only when nothing points it at another host. A `raw gh` that names one with `--hostname`, `-R` or a URL, or a `GH_HOST` or `GH_REPO` on another host, runs as plain `gh` would, since `gh` would send the token there too. So do `raw gh extension upgrade` and `raw gh extension install --force`, which ask whatever host an installed extension came from, and for a github.com or `*.ghe.com` account, `raw gh skill update` and `raw gh skill install` with `--upstream` or on a terminal and without `--from-local`, which can ask a skill's own host, and `raw gh skill publish`, which asks the host of the repo's `upstream` remote ahead of `origin`. A gh extension and `raw gh copilot` run as plain `gh` too. `gh` hands an extension or the Copilot CLI its whole environment, and Gitsby can't see what either one runs. A gh shell alias whose text runs one of those, or `gh auth status`, which checks every host `gh` is logged in to, runs as plain `gh` too, and so does one whose text holds anything Gitsby doesn't read, such as `shift`, `unset`, `$(...)`, or a program other than `gh` and a few text tools like `grep`. On a `*.ghe.com` account, `gh` makes no check for a newer `gh`, which a Homebrew `gh` would make on api.github.com with the account's token. git still gets the token for the account's own host.

Over HTTPS, `git` authenticates with the account's own token - the one `gh` already stores, or the one `tokenfile` names. Gitsby supplies it for the length of a single command, through the environment, and nothing is written anywhere. So a second account costs one `gh auth login` and three lines of config.

- New remotes follow `protocol`, so `repo connect owner/name` sets up an HTTPS remote by default.

- An existing repo still on SSH is converted with `gitsby repo url https`. Only the remote URL changes - same repo, same history. Gitsby points this out on the identity line when it applies, and setting `protocol: ssh` says you meant it and stops the suggestion.

SSH keys keep working, and stay the answer when you can't use a token. Give an account an `sshkey` and Gitsby uses it (with `IdentitiesOnly`, so the agent can't offer the wrong one first). Anything you have already set yourself - `GIT_SSH_COMMAND`, or `core.sshCommand` on the repo - was chosen more deliberately than a folder rule, and wins.

## Cloning

`repo clone` is the one command whose folder is not the one you are standing in, so it uses the folder the clone lands in:

~~~bash
cd ~/dev/github.com/my-work-login/some-work-repo
gitsby repo clone my-personal-login/side-project ~/dev/github.com/my-personal-login/side-project
~~~

That clones as `my-personal-login`, because that is whose tree it lands in - not as the work account you happened to be standing in. Put the clone where it belongs and the right account fetches it.

With no rule covering the destination, gh stays on its own account. The owner of the repository you are cloning is not taken as a hint: cloning someone else's repository is ordinary, and it says nothing about who you are.

## Teaching plain git the same rules

`gitsby account apply` writes the same folder rules into your global git config, as ordinary `includeIf` blocks pointing at one small file per account. Each file is named for the host and the login, such as `accounts/gitea.com_ada.gitconfig`, so one login on two hosts gets two files. A file left from an account since renamed is named in the output, not deleted. After that a bare `git commit` or `git push` in one of those folders uses the right identity and the right key, with Gitsby nowhere in the picture.

Over https, each account's file also gets a credential helper. gh's own helper only answers for its active account, so this one asks gh for the folder's account by name, then tries its `tokenfile`. On a host gh doesn't serve it tries only the `tokenfile`. An account with neither gets no helper. Each file also names its account's host, and a helper answers only for that host, so in a folder inside another account's folder, the outer account's host never gets the inner account's token. No token is written to disk, and any credential manager already set up still gets asked first. `gh auth setup-git` clears the helpers listed ahead of its own, so run `gitsby account apply` again after it.

When one account's folder sits inside another's, git reads both files there, and git can't unset a key from the later one. So each key the inner account leaves unset that the outer one sets, such as its `name`, `tokenfile` or `sshkey`, goes into the inner account's file with the value your global git config gives it. Where that gives none, the key is empty, or plain `ssh` in place of an ssh key. Run `gitsby account apply` again after changing one of those in your global git config. An empty email doesn't stop git the way an empty name does, so an inner account with no email, under an outer one with an email, commits there with an empty address. `account apply` warns about it, and `whoami` flags it. Give the inner account an email, or set one in your global git config.

These files are for plain git. Gitsby reads the accounts file itself, so after `account set` it goes by the new value at once, while plain git keeps the old one until `gitsby account apply` runs again. `account set` says so when there are files to update.

It is safe to re-run: it replaces only the entries it wrote before, leaves any you wrote by hand alone, and drops rules for accounts you have since removed.

## Scripts

`gitsby raw git ...` and `gitsby raw gh ...` run the real tool as the folder's account and then get out of the way. `tea`, `glab`, `lazygit` and `tig` work the same way. Everything after the tool name is passed through exactly as typed, stdout is the tool's alone, and the exit code is the tool's too - so an existing script becomes account-correct by prefixing its commands rather than being rewritten.

~~~bash
gitsby raw git push origin HEAD
gitsby raw gh pr list --json number

## One line on stderr says who you are acting as, or that no token of the account's is used. -q silences it.
gitsby -q raw git rev-parse HEAD
~~~

`tea` and `glab` get the account's token for the repo's host in their own variables, `GITEA_TOKEN` and `GITLAB_TOKEN`, with the host beside it. A GitHub token is never handed to either one. glab sends its token to whatever host it's pointed at, so Gitsby pins its API to the account's host, over https, and a `raw glab` run that names some other host, with `--hostname`, `-R` or a URL, gets no token at all and runs as plain glab would. So does a run with `API_PROTOCOL` set to http. A glab alias that names another host gets no token either, and neither does a shell alias that points `GITLAB_API_HOST` at another host or has anything in it Gitsby can't follow. `raw glab release download` runs as plain glab would too, since glab fetches each asset from wherever its link points. So do `raw glab job artifact` and `raw glab ci artifact`, and `raw glab api` on a path GitLab can redirect to another host, such as a release asset's permanent link or a file it keeps in object storage. glab keeps the token through a redirect. `raw glab` says why. tea before 0.11 ignores those variables and uses the first login it has for the host. When that login is somebody else Gitsby warns, and with `-q` it refuses. Debian 13's `tea-cli` is 0.9.2, so it's one of those.

A git that `gh`, `glab` or `tea` starts, such as the one cloning a submodule, keeps the tool's token variable, and the helpers `gh` and `glab` write answer any host with it. So while Gitsby hands one of them a token, that git gets no credential helper but Gitsby's own and any the tool passes itself, even one a git above Gitsby was given with `-c`. gh's fetch, pull and push, as in `gh repo sync` and `gh pr checkout`, pass gh's helper for every host, so for those commands, and a gh alias for one such as `co`, Gitsby sets `GH_PATH` to itself and answers that helper only for the account's host, over https. That's only while gh has the account's token. Where gh is pointed at another host, or the account isn't on GitHub, gh's own login answers, as under plain gh. A gh shell alias or an extension gets no `GH_PATH`, since gh runs that as gh, so on Enterprise a fetch one starts can still hand the token to another host. Under `raw gh`, `raw glab` and `raw tea`, a submodule on a second host that needs a login asks for one there, or fails. `gitsby repo clone` and `raw git clone` keep your other helpers.

`lazygit` and `tig` run git underneath, so they get the account the same way `git` does. gitui isn't on the list because it doesn't go through git, and wouldn't see the account at all.

`GITSBY_ACCOUNT` overrides the folder for one run, or for a whole script's environment. It takes either an account name from the config file or a bare GitHub login.

## The updates block

The same file can hold one block that has nothing to do with accounts. `updates` turns on a check for new releases, and its settings are in the README, under [Upgrading](README.md#upgrading).

## Which account are you acting as?

`gh` talks to GitHub's API with its own token and never reads your SSH config, so the `pr` commands and `repo create` act as **gh's account** - not the account whose SSH key `git push` uses. With per-account host aliases in `~/.ssh/config` those can easily be different people, and a pull request opened as the wrong one is public and awkward to undo.

So the pre-flight names both, and the commands that *write* through gh compare them: `pr create`, `pr ok`, `repo create`, and `repo connect owner/name`.

The last two have no remote yet. The one they are about to set is knowable anyway - gh never uses a host alias, so it is always `git@github.com:owner/name.git` - so the identity that repo will live with afterward gets checked before anything is created.

- Interactively, a confirmed difference prints a warning immediately above the confirmation prompt.

- Unattended (`-q`/`-y`), a confirmed difference is an error and nothing runs.

- `--any-identity` says the difference is intended. No error and no warning; the identity block says plainly that no account was selected, and the mismatch still shows on it.

If either side can't be determined - no SSH agent, an HTTPS remote, a deploy key, gh logged out - that is reported as unknown and never blocks anything. Only a difference *both* sides confirm counts.

One consequence worth knowing if you use per-account host aliases. `repo create` and `repo connect owner/name` set `origin` to the canonical `git@github.com:...` URL, because that is what gh produces and gh does not read your SSH config.

Gitsby does not try to work out which of your aliases belongs to that account. That would be a guess about your setup, and a wrong guess is worse than none. Two ways to get the alias instead:

- Point `origin` at it afterward: `git remote set-url origin git@your-alias:owner/name.git`.

- Or skip gh and give `repo connect` the full URL: `gitsby repo connect git@your-alias:owner/name.git`.
