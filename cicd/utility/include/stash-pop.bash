#!/usr/bin/env bash

#  shellcheck enable=require-variable-braces  ## Every expansion braced: "${var}", not "$var".

## fStashPopIndex [-q]: 'git stash pop --index' for stash@{0} after a pull, that merges the staged part in rather than patching it.
## 'stash pop --index' applies the staged part as a patch, so it refused an edit within 3 lines of a pulled change, not just on the same line.
## Here the staged part is merged 3 ways from where the stash was made, and only when that's clean does a plain apply put the tree back, with the index then set to the merge, as --index sets it to the patched one.
## Returns nonzero with the stash kept: with nothing touched when the staged part clashes, or as git's own pop leaves it otherwise.
## git before 2.40 has no 'merge-tree --merge-base', so there it's git's own pop with --index.
##
## Stage 0 of cicd.bash and n8git_backup-and-publish both put their stash back with it.
##	History: At bottom of script.

##	Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
##	Licensed under The MIT License (MIT). Full text at:
##		https://mit-license.org/
##	SPDX-License-Identifier: MIT

## Through gitsby when it is installed, so the calls run as the account the folder belongs to. Plain git without it.
fStashPopGit(){ if command -v gitsby >/dev/null 2>&1; then gitsby -q raw git "$@"; else git "$@"; fi; }

fStashPopIndex(){
	local idx="" rc=0
	local -a quiet=()
	[[ "${1:-}" == -q ]] && quiet=(--quiet)
	## Nothing staged, so nothing for --index to patch.
	if [[ "$(fStashPopGit rev-parse 'stash@{0}^1^{tree}')" == "$(fStashPopGit rev-parse 'stash@{0}^2^{tree}')" ]]; then fStashPopGit stash pop "${quiet[@]}" --index; return; fi
	idx="$(fStashPopGit merge-tree --write-tree --merge-base='stash@{0}^1' HEAD 'stash@{0}^2' 2>/dev/null)" || rc=$?
	case "${rc}" in
		0) ;;
		1) return 1 ;;
		*) fStashPopGit stash pop "${quiet[@]}" --index; return ;;
	esac
	fStashPopGit stash apply "${quiet[@]}" || return 1
	## -m keeps each entry the merge didn't change, skip-worktree bit and all, so a sparse checkout's files outside it don't show as deleted. -i, since the tree holds the unstaged edits.
	fStashPopGit read-tree -m -i "${idx%%$'\n'*}" || return 1
	fStashPopGit update-index -q --refresh >/dev/null || true
	fStashPopGit stash drop "${quiet[@]}"
}


##	History:
##		- 2026-12-04 JC: Created, one stash restore for stage 0 and the publisher, so a staged edit near a pulled change comes back rather than stopping the run.
##		- 2026-12-05 JC: Index set with a one-tree merge, so a sparse checkout keeps its skip-worktree bits.
##		- 2026-12-15 JC: Every git call goes through fStashPopGit, which runs 'gitsby raw git' when gitsby is in PATH.
