#!/usr/bin/env bash

#  shellcheck enable=require-variable-braces  ## Every expansion braced: "${var}", not "$var".

##	Purpose:
##		- Keeps timestamped copies of the built binary, and runs one of them, so a
##		  behavior change can be bisected against a build that predates it.
##		- Worth less here than in the projects this comes from: gitsby exits
##		  immediately, so nothing is ever held open and there is nothing to run
##		  "alongside" in the usual sense. What it is actually for is having last
##		  week's binary to hand when something answers differently than it used to.
##		- Archived copies are GFS-rotated, so the set stays bounded on its own.
##	Syntax:
##		cicd/utility/keep-build.bash                     Archive the current build.
##		cicd/utility/keep-build.bash --list              What is kept, newest last.
##		cicd/utility/keep-build.bash --run N [args ...]  Run kept build N (1 = newest).
##		cicd/utility/keep-build.bash --diff N [args ...] Run N and the current build on
##		                                                 the same arguments, and diff.
##	History: At bottom of script.

##	Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
##	Licensed under The MIT License (MIT). Full text at:
##		https://mit-license.org/
##	SPDX-License-Identifier: MIT


if (( BASH_VERSINFO[0] * 100 + BASH_VERSINFO[1] < 404 )); then
	printf '%s\n' "${0##*/}: Needs bash 4.4 or newer, and this is bash ${BASH_VERSION}. On macOS, install one with 'brew install bash' and put it first on PATH." >&2; exit 1
fi
set -Eeuo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "${here}/../.." && pwd)"
# shellcheck source=/dev/null
source "${root}/cicd/config.bash"
# shellcheck source=/dev/null
source "${here}/include/gfs-rotate.bash"
# shellcheck source=/dev/null
source "${here}/include/safe-rm.bash"

keepDir="${root}/${KEEP_BUILD_DIR}"
exe="${root}/${GO_MODULE_DIR}/${EXE_NAME}"

fDie(){ printf '%s\n' "keep-build: $*" >&2; exit 1; }

## Newest last, which is what the GFS naming already sorts to.
fKept(){ ls -1 "${keepDir}"/build_*."${EXE_NAME}" 2>/dev/null || true; }

fNth(){
	## An integer variable evaluates what it's given, so the argument is checked first.
	[[ "$1" =~ ^[0-9]+$ ]] || fDie "'$1' isn't a build number (see --list)."
	local -i want="10#$1"
	local -a kept=()
	mapfile -t kept < <(fKept)
	((${#kept[@]})) || fDie "Nothing kept yet in ${KEEP_BUILD_DIR}; run this with no arguments first."
	(( want >= 1 && want <= ${#kept[@]} )) || fDie "No kept build ${want}; there are ${#kept[@]} (1 is the newest)."
	## 1 is the NEWEST, which is the end of a chronological listing.
	printf '%s' "${kept[$(( ${#kept[@]} - want ))]}"
}

case "${1:-}" in
	--list)
		mapfile -t kept < <(fKept)
		((${#kept[@]})) || { echo "nothing kept yet."; exit 0; }
		for (( i = ${#kept[@]} - 1, n = 1; i >= 0; i--, n++ )); do
			printf '%2d  %s  %s\n' "${n}" "$(basename "${kept[i]}")" "$("${kept[i]}" --version 2>/dev/null | awk 'NF && !seen {print; seen = 1}' || true)"
		done
		;;
	--run)
		[[ $# -ge 2 ]] || fDie "--run needs a number (see --list)."
		which="$(fNth "$2")"; shift 2
		exec "${which}" "$@"
		;;
	--diff)
		[[ $# -ge 2 ]] || fDie "--diff needs a number (see --list)."
		which="$(fNth "$2")"; shift 2
		[[ -x "${exe}" ]] || fDie "No current build at ${GO_MODULE_DIR}/${EXE_NAME}."
		fSafeRm_Init || exit 1; safeTmp="$(fSafeRm_Tmp)" || exit 1
		tmp="$(mktemp -d "${safeTmp}/gitsby-keep.XXXXXX")"
		trap 'fSafeRm "${tmp:?}" >/dev/null' EXIT
		"${which}" "$@" > "${tmp}/old" 2>&1 || true
		"${exe}"   "$@" > "${tmp}/new" 2>&1 || true
		## diff exits 1 on a difference, and this script runs under -e - so the status is
		## taken deliberately rather than allowed to end the run at the first finding.
		if diff -u --label "$(basename "${which}")" "${tmp}/old" --label "current" "${tmp}/new"; then
			echo "identical"
		fi
		;;
	""|--keep)
		[[ -x "${exe}" ]] || fDie "No build at ${GO_MODULE_DIR}/${EXE_NAME} - run cicd.bash, or 'go build' there."
		mkdir -p "${keepDir}"
		cp -f "${exe}" "${keepDir}/build_$(date +%Y%m%d-%H%M%S).${EXE_NAME}"
		gfs_rotate "${keepDir}" build "${EXE_NAME}" >/dev/null 2>&1 || true
		echo "kept $(fKept | tail -n 1 | xargs -r basename)"
		;;
	-h|--help)
		sed -n '/^##	Purpose:/,/^##	History:/p' "${BASH_SOURCE[0]}" | sed '$d; s/^##	\{0,1\}//'
		;;
	*)
		fDie "Unknown option: $1 (try --help)."
		;;
esac


##	History:
##		- 20260819 JC: Created. The bisecting half of the profiling directive: gitsby exits
##		  immediately, so there is nothing to run alongside anything - what is actually
##		  wanted is last week's binary, and a diff of the two on the same arguments.
##		- 20261003 JC: A build number that is not digits is refused before arithmetic sees it.
##		- 20261004 JC: fDie prints with printf. Every expansion braced, and shellcheck enforces it.
##		- 20261106 JC: Its scratch folder goes through fSafeRm.
##		- 20261107 JC: --list shows the first line of --version that isn't blank. It took the second, which went blank once --version was one line.
##		- 20261124 JC: Errors start with a capital.
