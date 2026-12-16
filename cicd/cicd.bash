#!/usr/bin/env bash

#  shellcheck disable=1091  ## 'source is valid here, but shellcheck doesn't know the path to it.'
#  shellcheck disable=2001  ## 'See if you can use ${variable//search/replace} instead.' Complains about good uses of sed.
#  shellcheck disable=2016  ## 'Expressions don't expand in single quotes, use double quotes for that.' I know, and I often want an explicit '$'.
#  shellcheck disable=2034  ## 'variable appears unused.' Complains about valid use of variable indirection (e.g. later use of local -n var=$1)
#  shellcheck disable=2046  ## 'Quote to prevent word-splitting.' (OK for integers.)
#  shellcheck disable=2086  ## 'Double quote to prevent globbing and word splitting.' (OK for integers.)
#  shellcheck disable=2119  ## 'Use foo "$@" if function's $1 should mean script's $1.' Confusing and inapplicable.
#  shellcheck disable=2120  ## 'Foo references arguments, but none are ever passed.' Valid function argument overloading.
#  shellcheck disable=2128  ## 'Expanding an array without an index only gives the element in the index 0.' False hits on associative arrays.
#  shellcheck disable=2153  ## 'Possible misspelling.' False hits on vars assigned in the sourced config.bash.
#  shellcheck disable=2154  ## 'referenced but not assigned.' False hit on trap strings that assign the var they use (rc=$?).
#  shellcheck disable=2155  ## 'Declare and assign separately to avoid masking return values.' Cumbersome and unnecessary. For integers it's sometimes required to even come into existence for counters.
#  shellcheck disable=2162  ## 'read without -r will mangle backslashes.'
#  shellcheck disable=2178  ## 'Variable was used as an array but is now assigned a string.' False hits on associative arrays with e.g. 'local -n assocArray=$1'.
#  shellcheck disable=2181  ## 'Check exit code directly, not indirectly with $?.'
#  shellcheck disable=2317  ## 'Can't reach.' (I.e. an 'exit' is used for debugging - and makes an unusable visual mess.)
#  shellcheck enable=require-variable-braces  ## Every expansion braced: "${var}", not "$var".

##	- Purpose: Local CI/CD pipeline. Generic engine for a Go project;
##	  per-project settings live in config.bash.
##	- Stages (fail-fast, any error aborts before the next stage):
##	   0. remote sync (fast-forward from origin before anything is built or tested, or merge it
##	      when diverged, stopping if it doesn't merge clean)
##	   1. lint (gofmt + go vet + staticcheck + golangci-lint, shellcheck over the pipeline's own scripts, and ruff over the Python files: its leak rules, then ruff.toml's)
##	   2. build + unit tests (go test -race, failing on a goroutine left running) + regression tests (cicd/test.bash against the compiled binary)
##	   3. fuzz + security (cicd/fuzz.bash) + native fuzz targets + govulncheck + pip-audit + spawn counts + leak checks (a soak test and CodeQL); --quick skips both audits and CodeQL
##	   4. backwards compatibility (cicd/parity.bash: this build vs the frozen v2.1.0 one)
##	   5. dogfood (cross-build every target and install each to its first existing dir; the Mac one is amd64 only, not universal, without --long)
##	   6. demo gif (fake-terminal render; skipped under --quick)
##	   7. Remote tests (cicd/remote-tests.bash, over ssh on the Mac, the Unix boxes and whichever Windows box is free; --quick only cross-builds the Unix boxes' targets)
##	   8. backup + publish to git (runs from repo root), committing only the tracked files in
##	      PUBLISH_PATHS that the run changed and that matched HEAD when it started
##	- Each step that runs opens with "[ <local time>: Step N of M; Starting <step> ]" and closes
##	  with the same line saying PASS or FAIL. M counts only the steps that run, and the plan
##	  at the top names the flag or reason for each one that doesn't.
##	- Syntax:
##	  cicd/cicd.bash [options]
##	  Options:
##	   -q, --quiet         quiet + unattended (no prompt); the publish step runs quiet too
##	   -y, --yes           unattended (no prompt) but not quiet
##	   -m, --message MSG   the publish step's commit message, so the run doesn't ask for one
##	       --msg MSG       alias for --message
##	   --no-sync           skip the remote sync stage
##	   --no-lint           skip the lint stage
##	   --no-test           skip the regression test stage
##	   --no-fuzz           skip the fuzz + security stage
##	   --no-parity         skip the backwards-compatibility comparison
##	   --no-dogfood        skip installing the build(s) locally
##	   --no-demogif        skip regenerating the demo gif
##	   --no-remote         skip the remote tests
##	   --remote-host NAME  run the remote tests on that box only, named as in config.bash, such as
##	                       vmDebARM64; give it again for more
##	   --no-publish        skip the git backup + publish stage
##	   --quick             what fits in about 10 minutes, and no host but origin: skips govulncheck, pip-audit, CodeQL, the demo gif and the remote tests
##	   --leakcheck         run every leak check even under --quick or --no-fuzz: a soak test of the everyday commands, and CodeQL over the Go code and its vendored dependencies for each release OS and over the pipeline's Python and the libraries it imports, with the heap profiles and CodeQL's reports kept in cicd/artifacts/leakcheck/
##	   --no-leakcheck      skip the leak checks
##	   --long              everything, with the arm64 builds: the universal Mac dogfood, and stage 7 on the arm64 box with its cross-builds.
##	                       A plain or --quick run builds no arm64, except a plain run whose --remote-host names that box.
##	                       --backlog-run-full and --merge-gate build them too
##	       --slow          alias for --long
##	   --container         run stages 1-4 and the demo gif, or the quick run, in the pinned image from cicd/container/Dockerfile, and build dogfood and stage 7 with its Go (the default)
##	   --no-container      run them on this box instead
##	   --backlog-run-quick [AREA...]
##	                       what a backlog worker runs before it commits, in a few minutes, in the image:
##	                       every area below, or only those named. No sync, prompt or log
##	                         lint    every lint and format check
##	                         unit    the Go unit tests
##	                         suite   the build, then the regression suite
##	                         fuzz    the build, then fuzz.bash and the spawn counts
##	                         parity  the build, then the comparison with v2.1.0
##	   --gate [AREA...]    alias for --backlog-run-quick
##	   --backlog-run-full  what a backlog round runs once at its end: every check of a plain run, the other hosts included
##	   --merge-gate        the same checks, before a merge to main
##	       --ci            alias for --merge-gate
##	                       None of those three dogfoods, publishes, commits, pushes, installs, syncs,
##	                       prompts, or rewrites a tracked file. A demo gif that differs is left as committed.
##	   --keep-temp         keep the run's temp folder and containers, and say where they are at the end
##	   --list              print the steps and the test IDs the other options given would run, and run nothing
##	   --install-hook      install the git pre-push hook that runs --merge-gate on each commit pushed to main,
##	                       unless it changes only the paths MERGE_GATE_SKIP in config.bash lists
##	   -h, --help          show this help
##	- Memory: every container a run starts is capped with no swap, and so is the run itself, in a
##	  user scope where systemd-run --user works. CICD_MEM_CAP sets the cap, a size with its unit,
##	  k, m or g, such as 24g, and 1g at least, or none. The default is a third of the RAM, 4g to
##	  32g. A step over it exits 137.
##	- If neither -q/-y nor -m is given, the run prompts once for a commit message
##	  (blank = automatic message; Ctrl+C aborts the whole run), then finishes unattended.
##	- Reuse: copy the cicd/ directory into another project and edit config.bash.

##	History: At bottom of script.

##	Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
##	Licensed under The MIT License (MIT). Full text at:
##		https://mit-license.org/
##	SPDX-License-Identifier: MIT


if (( BASH_VERSINFO[0] * 100 + BASH_VERSINFO[1] < 404 )); then
	printf '%s\n' "${0##*/}: Needs bash 4.4 or newer, and this is bash ${BASH_VERSION}. On macOS, install one with 'brew install bash' and put it first on PATH." >&2; exit 1
fi
set -Eeuo pipefail

## Find the repo root and load project config.
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "${here}/.." && pwd)"   ## the git repo root (cicd/..)
export PATH="${HOME}/.local/bin:${PATH}"   ## user-prefix npm tools (markdownlint) win
source "${here}/config.bash"
## No VCS stamps on anything go builds here, the lint and test builds too, not only the -o ones.
## Go takes only a .git folder for a repo, so from the hook's worktree under .git it walks up to
## the main checkout and stamps that, and in the image git won't read it and the build fails.
export GOFLAGS="${GOFLAGS:+${GOFLAGS} }-buildvcs=false"
source "${here}/utility/include/gfs-rotate.bash"       ## gfs_rotate() for the artifact dirs
source "${here}/utility/include/go-test-lines.bash"    ## fGoTestLines(), shared with remote-tests.bash
source "${here}/utility/include/image-go.bash"         ## fImageGo(), fImageRecipe() and fImageBuild(), shared with remote-tests.bash and release.bash
source "${here}/utility/include/safe-rm.bash"          ## fSafeRm(), the guard every recursive removal goes through
source "${here}/utility/include/stash-pop.bash"        ## fStashPopIndex(), shared with the publisher
fLowPriority
cd "${root}"
## UTC, since the image runs in UTC and its records share folders with the box's.
stamp="$(date -u +%Y%m%d-%H%M%S)"

## Output helpers: fEcho / fEcho_Clean, blank-collapsing.
## fEcho "msg" -> "[ msg ]" status line; fEcho_Clean "msg" -> plain line, and a
## bare call collapses repeated blanks. fSection draws the leading-blank + rule
## letterbox before a major stage header; fDie prints a fatal line and exits, and
## fUsage refuses the command line.
## printf, not 'echo -e': a commit message the user typed passes through here, and echo -e
## would animate any backslash escape or ANSI sequence in it. bin/gitsby does the same.
declare -i __wasLastEchoBlank=0
fEcho_ResetBlankCounter(){ __wasLastEchoBlank=0; }
fEcho_Clean(){
	if [[ -n "${1:-}" ]]; then printf '%s\n' "$*"; __wasLastEchoBlank=0
	elif ((! __wasLastEchoBlank)); then echo; __wasLastEchoBlank=1; fi
}
fEcho(){       if [[ -n "$*"     ]]; then fEcho_Clean "[ $* ]"; else fEcho_Clean ""; fi; }
fEcho_Force(){ fEcho_ResetBlankCounter; fEcho "$*"; }
__letterbox="•••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••"
fSection(){ fCpuBudget; fEcho_Clean; fEcho_Clean "${__letterbox}"; fEcho "$*"; [[ "${stagePause:-0}" == 0 ]] || sleep "${stagePause}"; }
## Steps. stepList has the ones this run takes, in order, by key, and stepTitle their names. Off
## steps aren't in it, so they aren't counted. The run in the container numbers its own steps from
## where the run out here left off (stepBase), out of the whole run's total.
declare -A stepTitle=([sync]="Remote sync" [lint]="Lint" [test]="Build + regression tests" [fuzz]="Fuzz + security"
	[parity]="Backwards compatibility" [dogfood]="Dogfood" [demogif]="Demo gif" [remote]="Remote tests" [publish]="Backup + publish")
stepList=(); stepBase=0; stepTotal=0; stepName=""; stepWhere=""; stepTz=""
## Local time to the hundredth, with no fork where bash has EPOCHREALTIME. The image runs in UTC,
## so the run in there is handed this box's offset (stepTz) for these lines alone.
fStepTime(){
	[[ -z "${stepTz}" ]] || local -x TZ="${stepTz}"
	if [[ "${EPOCHREALTIME:-}" =~ ^([0-9]+)[.,]([0-9]{2}) ]]; then printf '%(%Y%m%d-%H%M%S)T.%s' "${BASH_REMATCH[1]}" "${BASH_REMATCH[2]}"
	else printf '%(%Y%m%d-%H%M%S)T.00' -1; fi
}
fStepOf(){ local i; for i in "${!stepList[@]}"; do [[ "${stepList[i]}" != "$1" ]] || { printf 'Step %s of %s' "$((stepBase + i + 1))" "${stepTotal}"; return 0; }; done ;}
fStep(){ stepName="${stepTitle[$1]:-$1}"; stepWhere="$(fStepOf "$1")"; fSection "$(fStepTime): ${stepWhere}; Starting ${stepName}" ;}
## PASS, or FAIL from the exit trap for a step a failure left open.
fStepEnd(){ [[ -n "${stepName}" ]] || return 0; fEcho "$(fStepTime): ${stepWhere}; ${1:-PASS} ${stepName}"; stepName="" ;}
fDie(){ { fEcho_Force "FAILED: $*"; } >&2; exit 1; }
fUsage(){ fEcho_Clean "$*" >&2; exit 2; }

## Parse options. cliArgs keeps them for the move into the memory scope.
cliArgs=("$@")
assumeYes=0; quiet=0; quick=0; leakcheck=0; leakOpt=""; doSync=1; doLint=1; doTest=1; doFuzz=1; doParity=1; doRemote=1; noRemote=0; cliMessage=""; remoteHosts=(); remoteHostGiven=0
gate=0; installHook=0; stageOpts=(); containerOpt=""; gateAreas=(); handsOff=""; aliasNote=""; keepTemp=0; listOnly=0
while (($#)); do case "$1" in
	-q|--quiet)               quiet=1; assumeYes=1; shift ;;   ## quiet + unattended; publish runs quiet too
	-y|--yes)                 assumeYes=1; shift ;;
	--no-sync)                doSync=0; stageOpts+=("$1"); shift ;;
	--no-lint)                doLint=0; stageOpts+=("$1"); shift ;;
	--no-test)                doTest=0; stageOpts+=("$1"); shift ;;
	--no-fuzz)                doFuzz=0; stageOpts+=("$1"); shift ;;
	--no-parity)              doParity=0; stageOpts+=("$1"); shift ;;
	--no-dogfood)             DOGFOOD_TARGETS=(); stageOpts+=("$1"); shift ;;
	--no-demogif)             DO_DEMOGIF=0; stageOpts+=("$1"); shift ;;
	--no-remote)              doRemote=0; noRemote=1; stageOpts+=("$1"); shift ;;
	--remote-host)            [[ -n "${2:-}" && "$2" != -* ]] || fUsage "--remote-host needs a box name, such as vmDebARM64"
	                          remoteHosts+=("$2"); remoteHostGiven=1; stageOpts+=("$1"); shift 2 ;;
	--no-publish)             GIT_PUBLISH=(); stageOpts+=("$1"); shift ;;
	## What fits in about 10 minutes, and reaches no host but origin. Every cross-build is a few
	## seconds, so they all stay. Sync and publish stay too, since origin is the repo's own host.
	## The rest of what it skips is read off ${quick} below.
	--quick)                  quick=1; DO_DEMOGIF=0; doRemote=0; stageOpts+=("$1"); shift ;;
	## Either one wins over the default below, --quick included, since it was asked for by name.
	--leakcheck|--no-leakcheck)
		[[ -z "${leakOpt}" || "${leakOpt}" == "$1" ]] || fUsage "--leakcheck and --no-leakcheck are opposites; give one."
		leakOpt="$1"; stageOpts+=("$1"); shift ;;
	--message=*|--msg=*|-m=*) cliMessage="${1#*=}"; stageOpts+=("${1%%=*}"); shift ;;
	-m|--message|--msg)       cliMessage="${2-}"; stageOpts+=("$1"); shift; (($#)) && shift ;;
	--long|--slow)            stageOpts+=("$1"); shift ;;
	## pre-push.bash looks for '--gate)' to tell a commit that has a gate from one cut before
	## it existed, so keep the spelling.
	--backlog-run-quick|--gate)
		[[ "$1" == --gate ]] && aliasNote="--gate is another name for --backlog-run-quick"
		gate=1; assumeYes=1; shift
		while (($#)) && [[ "$1" != -* ]]; do gateAreas+=("$1"); shift; done ;;
	## pre-push.bash runs --merge-gate on a commit whose cicd.bash has this arm, and --gate on an
	## older one, so keep the spelling here too.
	--backlog-run-full|--merge-gate|--ci)
		[[ -z "${handsOff}" || "${handsOff}" == "${1/#--ci/--merge-gate}" ]] || fUsage "--backlog-run-full and --merge-gate are separate runs; give one."
		[[ "$1" == --ci ]] && aliasNote="--ci is another name for --merge-gate"
		handsOff="${1/#--ci/--merge-gate}"; assumeYes=1; shift ;;
	--install-hook)           installHook=1; shift ;;
	--keep-temp)              keepTemp=1; shift ;;
	--list)                   listOnly=1; shift ;;
	--container|--no-container)
		[[ -z "${containerOpt}" || "${containerOpt}" == "$1" ]] || fUsage "--container and --no-container are opposites; give one."
		containerOpt="$1"; shift ;;
	-h|--help)                sed -n '/^##	- Purpose:/,/^##	History:/p' "${BASH_SOURCE[0]}" | sed '$d; s/^##	\{0,1\}//'; exit 0 ;;
	*) fUsage "unknown option: ${1} (try --help)" ;;
esac; done

## On for a full run, the soak test alone for --quick, since CodeQL takes minutes, and off for
## --no-fuzz, which asks for less of stage 3.
soakOnly=0
if   [[ "${leakOpt}" == --leakcheck ]]; then leakcheck=1
elif [[ -z "${leakOpt}" ]] && ((doFuzz)); then leakcheck=1; soakOnly="${quick}"
fi

## Both run a fixed thing, so a stage option beside either would read as taking effect when it
## cannot. Refused rather than ignored.
gateName="--backlog-run-quick"; [[ "${aliasNote}" == --gate* ]] && gateName="--gate"
if ((gate && installHook)); then fUsage "${gateName} and --install-hook are separate runs; give one."; fi
if [[ -n "${handsOff}" ]] && ((gate || installHook)); then
	other="--install-hook"; ((gate)) && other="${gateName}"
	fUsage "${handsOff} and ${other} are separate runs; give one."
fi
gateAreasAll=(lint unit suite fuzz parity)
for a in "${gateAreas[@]:-}"; do
	[[ -z "${a}" || " ${gateAreasAll[*]} " == *" ${a} "* ]] || fUsage "${gateName}: no area '${a}'. Areas: ${gateAreasAll[*]}"
done
for a in "${stageOpts[@]:-}"; do
	case "${a}" in
		--quick)      [[ " ${stageOpts[*]} " != *" --long "* && " ${stageOpts[*]} " != *" --slow "* ]] || fUsage "--quick and --long are opposites; give one."
		              [[ -z "${handsOff}" ]] || fUsage "${handsOff} runs every check of a plain run, so it takes no --quick." ;;
		-m|--message|--msg) [[ -z "${handsOff}" ]] || fUsage "${handsOff} never publishes, so it takes no ${a}." ;;
	esac
done
if ((${#stageOpts[@]})); then
	if ((gate)); then
		fUsage "${gateName} runs a fixed set of checks and takes no stage options (got: ${stageOpts[*]})"
	elif ((installHook)); then
		fUsage "--install-hook installs the hook and takes no stage options (got: ${stageOpts[*]})"
	fi
fi
## --remote-host names a box stage 7 knows, spelled here as config.bash spells it, and needs a
## run that has stage 7.
if ((${#remoteHosts[@]})); then
	((! noRemote)) || fUsage "--no-remote skips the remote tests, so it takes no --remote-host."
	((! quick))    || fUsage "--quick runs no remote tests, so it takes no --remote-host."
	remoteBoxes=(); for spec in "${REMOTE_MAC_HOSTS[@]}" "${REMOTE_UNIX_HOSTS[@]}" "${REMOTE_WINDOWS_HOSTS[@]}"; do remoteBoxes+=("${spec%%:*}"); done
	for i in "${!remoteHosts[@]}"; do
		found=""
		for name in "${remoteBoxes[@]}"; do if [[ "${name,,}" == "${remoteHosts[i],,}" ]]; then found="${name}"; fi; done
		[[ -n "${found}" ]] || fUsage "--remote-host: no box named '${remoteHosts[i]}' in config.bash. Boxes: ${remoteBoxes[*]}"
		remoteHosts[i]="${found}"
	done
fi
## arm64 builds only on a long run, one of the hands-off full runs, or for a box --remote-host
## names. They are slow to test, under TCG on the arm64 box, so a plain run leaves them out.
arm64=0
if [[ -n "${handsOff}" || " ${stageOpts[*]:-} " == *" --long "* || " ${stageOpts[*]:-} " == *" --slow "* ]]; then arm64=1; fi
## A Unix box with an arm64 target, its own or the one it runs under Wine.
fArmBox(){ [[ "${REMOTE_UNIX_TARGETS[$1]:-}" == */arm64 || "${REMOTE_UNIX_WINE[$1]:-}" == */arm64 ]] ;}
## Without arm64, every box but the arm64 ones, unless --remote-host chose already.
armSkipped=()
if ((! arm64 && ! ${#remoteHosts[@]})); then
	for spec in "${REMOTE_UNIX_HOSTS[@]}"; do if fArmBox "${spec%%:*}"; then armSkipped+=("${spec%%:*}"); fi; done
	if ((${#armSkipped[@]})); then
		for spec in "${REMOTE_MAC_HOSTS[@]}" "${REMOTE_UNIX_HOSTS[@]}" "${REMOTE_WINDOWS_HOSTS[@]}"; do
			fArmBox "${spec%%:*}" || remoteHosts+=("${spec%%:*}")
		done
	fi
fi
## True for a box --remote-host named, or for every box without it.
fRemoteAsked(){ ((${#remoteHosts[@]} == 0)) || [[ " ${remoteHosts[*]} " == *" $1 "* ]] ;}
if [[ -n "${containerOpt}" ]] && ((installHook)); then fUsage "${containerOpt} goes with a run, not --install-hook."; fi
if ((installHook && (keepTemp || listOnly))); then
	other="--keep-temp"; ((listOnly)) && other="--list"
	fUsage "${other} goes with a run, not --install-hook."
fi
if ((keepTemp && listOnly)); then fUsage "--list runs nothing, so --keep-temp has nothing to keep; give one."; fi
if [[ "${containerOpt}" == --container && -n "${GITSBY_CICD_IN_CONTAINER:-}" ]]; then fUsage "already in the container; --container would start another."; fi
## Asked for, it has to work. By default, a box with no usable docker runs everything here, and says so.
container=0; containerNote=""
inImage="stages 1-4, the demo and the builds run"; ((gate)) && inImage="the quick run runs"
if [[ -n "${GITSBY_CICD_IN_CONTAINER:-}" || "${containerOpt}" == --no-container ]] || ((installHook)); then :
elif [[ "${containerOpt}" == --container ]]; then container=1
elif [[ "${CICD_CONTAINER:-0}" == 1 ]]; then
	if docker info >/dev/null 2>&1; then container=1
	else containerNote="WARNING: docker isn't usable here, so ${inImage} on this box, with its own tool versions"; fi
fi
if ((installHook)); then exec "${here}/utility/pre-push.bash" --install; fi
## The memory cap, from config.bash's fMemCap: memArgs on every docker run, and the whole run in a
## user scope with the same cap where systemd-run --user works. OOMPolicy continue, so the cleanup
## still runs. A step killed at the cap exits 137.
memCap=""; memArgs=()
fMemCap || exit 1
memScope=(systemd-run --user --scope --quiet -p "MemoryMax=${memCap^^}" -p MemorySwapMax=0 -p OOMPolicy=continue)
if [[ -n "${memCap}" && -z "${GITSBY_CICD_MEM_SCOPE:-}" && -z "${GITSBY_CICD_IN_CONTAINER:-}" ]] && ((! listOnly)) \
	&& command -v choom >/dev/null 2>&1 && "${memScope[@]}" true >/dev/null 2>&1; then
	export GITSBY_CICD_MEM_SCOPE="${memCap}"
	exec "${memScope[@]}" choom -n 1000 -- bash "${here}/${BASH_SOURCE[0]##*/}" ${cliArgs[@]+"${cliArgs[@]}"}
fi
## Set once the image is there. One left in the caller's environment would say otherwise.
## Where the run outside left off, as "<steps before this run's>/<total>".
## And its UTC offset, as a POSIX zone, which needs no zone files: "<-0700>+07:00".
stepsOutside=""
if [[ -n "${GITSBY_CICD_IN_CONTAINER:-}" ]]; then
	stepsOutside="${GITSBY_CICD_STEPS:-}"
	tzRe='^<[-+][0-9]{4}>[-+][0-9]{2}:[0-9]{2}$'
	[[ ! "${GITSBY_CICD_TZ:-}" =~ ${tzRe} ]] || stepTz="${GITSBY_CICD_TZ}"
fi
unset GITSBY_CICD_IMAGE GITSBY_CICD_RUN GITSBY_CICD_KEEP_TEMP GITSBY_CICD_STEPS GITSBY_CICD_TZ
## fImageGo leaves its containers for --keep-temp too, here and in stage 7's harness.
((! keepTemp)) || export GITSBY_CICD_KEEP_TEMP=1
## Checks only: the tree, the box and origin are as they were found. Stage 6 still renders the
## gif, and leaves a changed one as committed.
if [[ -n "${handsOff}" ]]; then doSync=0; DOGFOOD_TARGETS=(); GIT_PUBLISH=(); fi
[[ -z "${aliasNote}" ]] || { fEcho_Clean; fEcho_Clean "${aliasNote}"; }

## One folder for the run's temp files, ${HOST_TEMP}/<app>/<start time>_<NNN>, with TMPDIR, TEMP
## and TMP pointed in. Its run.pid marks it as a run's. --keep-temp keeps it; --list makes none.
runTmp=""; runName=""; runRe='^[0-9]{8}-[0-9]{6}_[0-9]{3}$'
## What the run removed, for the one line at its end, and about how many bytes that freed.
tidyGone=(); declare -i tidyFreed=0
## Apparent size: what ZFS reports on disk is compressed, and lags fresh writes.
fDirBytes(){ local out=""; out="$(du -sbx -- "$1" 2>/dev/null)" || out=0; echo "${out%%[[:space:]]*}" ;}
## The project's own run folders over 2 days old, whose run is gone. A folder with no run.pid
## wasn't made by a run, so it stays.
fSweepRuns(){
	local d pid size
	local -i nStale=0
	while IFS= read -r d; do
		[[ "${d##*/}" =~ ${runRe} && "${d}" != "${runTmp}" && -f "${d}/run.pid" && ! -L "${d}" ]] || continue
		pid=""; read -r pid < "${d}/run.pid" || true
		if [[ "${pid}" =~ ^[0-9]+$ ]] && kill -0 "${pid}" 2>/dev/null; then continue; fi
		size="$(fDirBytes "${d}")"
		if fSafeRm "${d}" >/dev/null; then nStale+=1; tidyFreed+=size; fi
	done < <(find "${runRoot}" -mindepth 1 -maxdepth 1 -type d -mtime +1 2>/dev/null || true)
	((nStale == 0)) || tidyGone+=("${nStale} stale run folder(s)")
}
## docker system df's sizes, summed in bytes. Its units are powers of 1000.
fDockerBytes(){
	awk '{ v = $NF; u = v; sub(/^[0-9.]+/, "", u); v += 0; m = 1
		if (u == "kB" || u == "KB") m = 1e3; else if (u == "MB") m = 1e6; else if (u == "GB") m = 1e9; else if (u == "TB") m = 1e12
		s += v * m } END { printf "%.0f\n", s }'
}
fDockerUsed(){ { docker system df --format '{{.Size}}' 2>/dev/null || true; } | fDockerBytes ;}
## The volume's module cache, cut to what this go.sum names. Every worktree's runs share the
## volume, and another branch's go.sum may name other versions, so not while any run's container
## is up. Only out here can see that. GOMODCACHE is under the image's HOME. Uses fDockerTidy's gone.
fModCachePrune(){
	local up n
	up="$(docker ps -q --filter "label=dev.project=${APP_NAME}" 2>/dev/null)" || return 0
	[[ -z "${up}" ]] || return 0
	n="$(docker run --rm --init --name "${APP_NAME}-${runName}-modprune" --label "dev.project=${APP_NAME}" --label "dev.run=${runName}" \
		--network none --cpus 1 --cpu-shares 256 ${memArgs[@]+"${memArgs[@]}"} --user "$(id -u):$(id -g)" -v "${APP_NAME}-cicd-cache:/cache" -v "${root}:${root}:ro" \
		"${containerImage}" nice -n 19 bash "${root}/cicd/utility/go-modcache-prune.bash" /cache/home/go/pkg/mod \
		"${root}/src-go/go.mod" "${root}/src-go/go.sum" 2>/dev/null)" || return 0
	[[ ! "${n}" =~ ^[1-9][0-9]*$ ]] || gone+=("${n} Go module version(s)")
}
## At the end of a run that used the image: its containers, the project's dangling images and
## older tags, and the Go cache volume when over 2 GB or on a pass its unused module versions.
## Only what has the project's label. The shared build cache is left to the daemon's builder.gc.
fDockerTidy(){
	local passed="$1" before after ids id ref seen=0 vol="${APP_NAME}-cicd-cache" size
	local -a gone=()
	local -i nCont=0 nImg=0
	before="$(fDockerUsed)"
	if ((! keepTemp)); then
		ids="$(docker ps -aq --filter "label=dev.project=${APP_NAME}" --filter "label=dev.run=${runName}" 2>/dev/null || true)"
		for id in ${ids}; do
			docker stop "${id}" >/dev/null 2>&1 || true
			docker rm "${id}" >/dev/null 2>&1 || true   ## one run with --rm is already gone
			nCont+=1
		done
	fi
	ids="$(docker image ls -q --filter dangling=true --filter "label=dev.project=${APP_NAME}" 2>/dev/null || true)"
	for id in ${ids}; do docker rmi "${id}" >/dev/null 2>&1 && nImg+=1; done
	## Newest first. Tags newer than this one are another branch's, so they stay.
	if ((passed)) && [[ -n "${containerImage:-}" ]]; then
		while IFS= read -r ref; do
			if ((seen == 2)); then docker rmi "${ref}" >/dev/null 2>&1 && nImg+=1
			elif ((seen == 1)) || [[ "${ref}" == "${containerImage}" ]]; then seen=$((seen + 1)); fi
		done < <(docker image ls "${containerImage%%:*}" --filter "label=dev.project=${APP_NAME}" --format '{{.Repository}}:{{.Tag}}' 2>/dev/null || true)
	fi
	if [[ -n "$(docker volume ls -q --filter "label=dev.project=${APP_NAME}" --filter "name=${vol}" 2>/dev/null || true)" ]]; then
		size="$({ docker system df -v --format '{{range .Volumes}}{{.Name}} {{.Size}}{{println}}{{end}}' 2>/dev/null || true; } | awk -v n="${vol}" '$1 == n' | fDockerBytes)"
		if ((size > 2000000000)) && docker volume rm "${vol}" >/dev/null 2>&1; then gone+=("the ${vol} volume")
		elif ((passed)) && [[ -n "${containerImage:-}" && -f "${root}/src-go/go.sum" ]]; then fModCachePrune; fi
	fi
	((nImg == 0)) || gone=("${nImg} image(s)" ${gone[@]+"${gone[@]}"})
	((nCont == 0)) || gone=("${nCont} container(s)" ${gone[@]+"${gone[@]}"})
	((${#gone[@]})) || return 0
	after="$(fDockerUsed)"
	((after < before)) || after="${before}"
	tidyGone+=("${gone[@]}"); tidyFreed+=$((before - after))
}
fRunTmpDone(){
	local rc="${1:-0}" kept="" size="" list=""
	((rc == 0)) || fStepEnd FAIL
	[[ -n "${runTmp}" ]] || return 0
	if ((keepTemp)); then
		fEcho_Clean; fEcho_Clean "Kept the temp folder: ${runTmp}"
		if ((container)); then
			kept="$(docker ps -a --filter "label=dev.run=${runName}" --format '{{.Names}}' 2>/dev/null | tr '\n' ' ' || true)"
			[[ -z "${kept// /}" ]] || fEcho_Clean "Kept the containers: ${kept% }. Remove them with: docker rm ${kept% }"
		fi
		fEcho_Clean
	fi
	## Containers first, since one still running may write to the folder.
	if ((container)); then fDockerTidy "$((rc == 0))"; fi
	if ((! keepTemp)) && [[ "${runName}" =~ ${runRe} && -f "${runTmp}/run.pid" ]]; then
		size="$(fDirBytes "${runTmp}")"
		if fSafeRm "${runTmp}" >/dev/null; then tidyGone+=("the run folder"); tidyFreed+=size; fi
	fi
	if ((! ${#tidyGone[@]})); then fEcho_Clean "Cleanup: nothing to remove"; fEcho_Clean; return 0; fi
	printf -v list '%s, ' "${tidyGone[@]}"
	## The steps remove their own files as they finish, and the run in the image keeps its folder
	## on the container's tmpfs, so the run folder is mostly its run.pid by now. A size under
	## a megabyte, or one docker didn't give, says nothing about the disk.
	if ((tidyFreed < 1000000)); then fEcho_Clean "Cleanup: removed ${list%, }"; fEcho_Clean; return 0; fi
	fEcho_Clean "Cleanup: removed ${list%, }; freed about $(numfmt --to=si --suffix=B "${tidyFreed}" 2>/dev/null || echo "${tidyFreed} bytes")"
	fEcho_Clean
}
## A file a step made in the run's folder, once the step is done with it.
fTmpDone(){ ((keepTemp)) || rm -f -- "$@" ;}
if ((! listOnly)); then
	## Once, so every path under it is spelled the same: macOS's temp folder sits behind a link.
	HOST_TEMP="$(realpath -e -- "${HOST_TEMP:-${TMPDIR:-/tmp}}")" || fDie "No temp folder at ${HOST_TEMP:-${TMPDIR:-/tmp}}"
	export HOST_TEMP
	runRoot="${HOST_TEMP}/${APP_NAME}"
	mkdir -p -- "${runRoot}" || fDie "Can't make ${runRoot}"
	## A plain mkdir, so a name another run took fails and the counter goes on.
	for ((runSeq = 1; runSeq < 1000; runSeq++)); do
		printf -v runTmp '%s/%s_%03d' "${runRoot}" "${stamp}" "${runSeq}"
		mkdir -- "${runTmp}" 2>/dev/null && break
		runTmp=""
	done
	[[ -n "${runTmp}" ]] || fDie "Can't make a run folder in ${runRoot}"
	runName="${runTmp##*/}"
	echo "$$" > "${runTmp}/run.pid"
	trap 'fRunTmpDone "$?"' EXIT
	## So a stop still runs the exit trap, the container's tidy-up included.
	trap 'exit 130' INT; trap 'exit 143' TERM
	export TMPDIR="${runTmp}" TEMP="${runTmp}" TMP="${runTmp}"
	fSweepRuns
	## The container runs as the caller's uid, which the image has no passwd entry for, and ssh
	## won't start without one. nss_wrapper gives it one, for this run's processes only.
	nssWrapper=(/usr/lib/*/libnss_wrapper.so)
	if [[ -n "${GITSBY_CICD_IN_CONTAINER:-}" && -f "${nssWrapper[0]}" ]] && ! getent passwd "$(id -u)" >/dev/null 2>&1; then
		{ cat /etc/passwd; printf '%s:x:%s:%s::%s:/bin/sh\n' "${APP_NAME}" "$(id -u)" "$(id -g)" "${HOME}"; } > "${runTmp}/passwd"
		{ cat /etc/group; getent group "$(id -g)" >/dev/null 2>&1 || printf '%s:x:%s:\n' "${APP_NAME}" "$(id -g)"; } > "${runTmp}/group"
		export LD_PRELOAD="${nssWrapper[0]}" NSS_WRAPPER_PASSWD="${runTmp}/passwd" NSS_WRAPPER_GROUP="${runTmp}/group"
	fi
fi

## Brief beat after each stage header so the cheap fast stages stay readable.
## Off for unattended runs (-q/-y) where nobody is watching.
stagePause=0.4; ((assumeYes)) && stagePause=0

## The same reasoning, passed on to the demo generator. Keyed on -q, not on unattended: -y is
## documented as unattended-but-not-quiet. The suites, parity and spawn counts never get it. One
## line per check is how a failure's neighbors get read, and -q runs are the usual ones.
declare -a harnessQuiet=(); ((quiet)) && harnessQuiet=("-q")

## What the plan and the stage lines say about a stage that --quick skipped.
skipNote="(skipped)"; ((! quick)) || skipNote="(skipped --quick)"

## Publish commit message: -m wins, then config, then a default when unattended.
## Empty -> the publisher writes one, since it runs with --quiet; when interactive
## we offer to capture a message at the preflight prompt below.
publishMsg=""
if   [[ -n "${cliMessage}" ]];              then publishMsg="${cliMessage}"
elif [[ -n "${PUBLISH_AUTO_MESSAGE:-}" ]]; then publishMsg="${PUBLISH_AUTO_MESSAGE}"
elif ((assumeYes));                       then publishMsg="${APP_NAME} CI/CD ${stamp}"
fi

trap 'rc=$?; printf "\n[ CICD ABORTED (exit %s) at line %s: %s ]\n" "${rc}" "${LINENO}" "${BASH_COMMAND}" >&2; exit "${rc}"' ERR

## Expand the configured shell-file globs once (nullglob, restored after).
shellFiles=(); shellWarnFiles=()
hadNullglob=0; shopt -q nullglob && hadNullglob=1; shopt -s nullglob
for g in "${SHELL_LINT_GLOBS[@]}"; do for f in ${g}; do [[ -f "${f}" ]] && shellFiles+=("${f}"); done; done
for g in "${SHELL_LINT_WARN_GLOBS[@]:-}"; do for f in ${g}; do [[ -f "${f}" ]] && shellWarnFiles+=("${f}"); done; done
((hadNullglob)) || shopt -u nullglob

## Stage 1's body and stage 2's unit tests, as functions so that --gate runs the same code a
## full run does. Two copies would drift, and the hook would pass what the pipeline stops.
## Where 'go install' puts a tool, in the order go resolves them. gen-winres looks the same way,
## so a tool one of them finds is not skipped by the other.
fGoToolPath(){ local found="" dir="" goPath=""
	found="$( command -v "$1" 2>/dev/null || true )"
	goPath="$(go env GOPATH 2>/dev/null || true)"
	for dir in "$(go env GOBIN 2>/dev/null || true)" "${goPath:+${goPath%%:*}/bin}"; do
		if [[ -z "${found}" && -n "${dir}" && -x "${dir}/$1" ]]; then found="${dir}/$1"; fi
	done
	echo "${found}"
}
## The version of each tool in TOOL_VERSIONS, however it spells it. Nothing when it is missing.
fToolVersion(){
	case "$1" in
		shellcheck)       shellcheck --version 2>/dev/null | awk '$1=="version:"{print $2}' ;;
		markdownlint)     markdownlint --version 2>/dev/null || npx --no-install markdownlint --version 2>/dev/null ;;
		## Stage 1's lint already asked, so pwsh need not start again.
		PSScriptAnalyzer) if [[ -n "${psaAsked:-}" ]]; then echo "${psaVersion}"; else pwsh -NoProfile -Command '$m = Get-Module -ListAvailable PSScriptAnalyzer | Sort-Object Version -Descending | Select-Object -First 1; if ($m) { $m.Version.ToString() }' 2>/dev/null; fi ;;
		gifsicle)         gifsicle --version 2>/dev/null | awk 'NR==1{print $NF}' ;;
		Pillow)           python3 -c 'import PIL; print(PIL.__version__)' 2>/dev/null ;;
		strace)           strace -V 2>/dev/null | awk 'NR==1{print $NF}' ;;
		git)              git --version 2>/dev/null | awk '{print $3}' ;;
		ruff)             ruff --version 2>/dev/null | awk '{print $2}' ;;
		pip-audit)        pip-audit --version 2>/dev/null | awk '{print $2}' ;;
		codeql)           codeql version --format=terse 2>/dev/null ;;
		gh)               fToolSealed gh --version 2>/dev/null | awk 'NR==1{print $3}' ;;
		glab)             fToolSealed glab --version 2>/dev/null | awk 'NR==1{print $NF}' ;;
	esac
}
## A throwaway HOME, a dead proxy and no D-Bus, since glab's version check calls gitlab.com and rewrites the user's glab config, and gh writes a device-id.
fToolSealed(){ local d="${TMPDIR:-/tmp}/tool-home"
	mkdir -p "${d}" && env -u XDG_RUNTIME_DIR HOME="${d}" XDG_CONFIG_HOME="${d}" XDG_STATE_HOME="${d}" XDG_CACHE_HOME="${d}" XDG_DATA_HOME="${d}" GH_CONFIG_DIR="${d}" GLAB_CONFIG_DIR="${d}" GLAB_CHECK_UPDATE=false GH_NO_UPDATE_NOTIFIER=1 HTTPS_PROXY=http://127.0.0.1:1 HTTP_PROXY=http://127.0.0.1:1 NO_PROXY= DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent "$@"
}
## "name have (recorded want)" for each tool named that isn't at its version in TOOL_VERSIONS. A
## missing one isn't listed, since the step that needs it says so.
fToolDrift(){ local toolName="" toolSpec="" toolHave=""
	for toolName in "$@"; do
		for toolSpec in "${TOOL_VERSIONS[@]}"; do
			[[ "${toolSpec%%=*}" == "${toolName}" ]] || continue
			toolHave="$(fToolVersion "${toolName}" || true)"
			[[ -z "${toolHave}" || "${toolHave}" == "${toolSpec#*=}" ]] || printf '%s\n' "${toolName} ${toolHave} (recorded ${toolSpec#*=})"
		done
	done
}

fStageLint(){
	local f g hadNullglob n mdFiles psFiles psList psScript psRc psOut q pyCache toolDrift toolSpec toolName toolWant toolPath toolHave unformatted winresStatus
	((${#shellFiles[@]})) || fDie "No shell files matched SHELL_LINT_GLOBS"
	for f in "${shellFiles[@]}"; do
		bash -n "${f}" || fDie "Syntax error: ${f}"
	done
	fEcho "OK: bash -n (${#shellFiles[@]} file(s))"
	shellcheck --version >/dev/null 2>&1 || fDie "shellcheck not installed"
	shellcheck "${shellFiles[@]}"
	fEcho "OK: shellcheck clean"
	## Legacy files: report findings without gating (the refactor retires this list).
	if ((${#shellWarnFiles[@]})); then
		for f in "${shellWarnFiles[@]}"; do
			bash -n "${f}" || fDie "Syntax error: ${f}"
			n="$(shellcheck "${f}" 2>/dev/null | grep -c "^In " || true)"
			if ((n)); then fEcho "WARNING: ${n} shellcheck finding(s) in legacy ${f} (report-only until the refactor)"
			else fEcho "OK: legacy ${f} clean"; fi
		done
	fi
	if ((${#MD_LINT_GLOBS[@]})); then
		mdFiles=()
		hadNullglob=0; shopt -q nullglob && hadNullglob=1; shopt -s nullglob
		for g in "${MD_LINT_GLOBS[@]}"; do for f in ${g}; do [[ -f "${f}" ]] && mdFiles+=("${f}"); done; done
		((hadNullglob)) || shopt -u nullglob
		if command -v markdownlint >/dev/null 2>&1; then
			markdownlint "${mdFiles[@]}"
			fEcho "OK: markdownlint clean (${#mdFiles[@]} file(s))"
		elif npx --no-install markdownlint --version >/dev/null 2>&1; then
			npx --no-install markdownlint "${mdFiles[@]}"
			fEcho "OK: markdownlint clean (${#mdFiles[@]} file(s))"
		else
			fEcho "WARNING: markdownlint skipped (not installed: npm install -g markdownlint-cli)"
		fi
	fi
	if [[ -n "${PY_LINT_FILES+x}" ]] && ((${#PY_LINT_FILES[@]})); then
		## At the head of an && list a failure neither stopped the run nor fired the trap. The
		## cache goes to a folder of our own, since py_compile writes one beside each file.
		pyCache="$(mktemp -d "${runTmp}/pycache.XXXXXX")"
		if ! PYTHONPYCACHEPREFIX="${pyCache}" python3 -m py_compile "${PY_LINT_FILES[@]}"; then
			((keepTemp)) || fSafeRm "${pyCache}" >/dev/null
			fDie "py_compile"
		fi
		((keepTemp)) || fSafeRm "${pyCache}" >/dev/null
		fEcho "OK: py_compile (${#PY_LINT_FILES[@]} file(s))"
		## Only the rules for references held too long, or never let go. --isolated, so a
		## stray ruff config can't widen or narrow them.
		if [[ -z "${PY_LINT_RULES+x}" ]] || ((! ${#PY_LINT_RULES[@]})); then
			:
		elif command -v ruff >/dev/null 2>&1; then
			ruff check --isolated --no-cache --quiet --select "$(IFS=,; echo "${PY_LINT_RULES[*]}")" "${PY_LINT_FILES[@]}" || fDie "ruff findings"
			fEcho "OK: ruff ${PY_LINT_RULES[*]} clean (${#PY_LINT_FILES[@]} file(s))"
			## Then the project's own rules, where it has a ruff config.
			if [[ -f ruff.toml ]]; then
				ruff check --no-cache --quiet "${PY_LINT_FILES[@]}" || fDie "ruff findings (ruff.toml)"
				fEcho "OK: ruff ruff.toml rules clean (${#PY_LINT_FILES[@]} file(s))"
			fi
		else
			fEcho "WARNING: ruff skipped (not installed: pipx install ruff)"
		fi
	fi
	if [[ -n "${PS_LINT_GLOBS+x}" ]] && ((${#PS_LINT_GLOBS[@]})); then
		psFiles=()
		hadNullglob=0; shopt -q nullglob && hadNullglob=1; shopt -s nullglob
		for g in "${PS_LINT_GLOBS[@]}"; do for f in ${g}; do [[ -f "${f}" ]] && psFiles+=("${f}"); done; done
		((hadNullglob)) || shopt -u nullglob
		if ((${#psFiles[@]})); then
			## One pwsh for every file, the module probe and its version: each start costs about a
			## second. A file that fails to parse is reported from ParseFile and not analyzed, so
			## a Severity filter in the settings can't hide it. Exit 3 is a missing module.
			psList=""; q="'"
			for f in "${psFiles[@]}"; do psList+="${psList:+,}${q}${f//${q}/${q}${q}}${q}"; done
			psScript="\$ErrorActionPreference = 'Stop'; \$m = Get-Module -ListAvailable PSScriptAnalyzer | Sort-Object Version -Descending | Select-Object -First 1; if (-not \$m) { exit 3 }; 'PSScriptAnalyzer-version ' + \$m.Version; \$bad = 0"
			psScript+="; foreach (\$f in @(${psList})) { \$parseErrors = \$null; [void][System.Management.Automation.Language.Parser]::ParseFile((Join-Path \$PWD \$f), [ref]\$null, [ref]\$parseErrors)"
			psScript+="; if (\$parseErrors) { \$bad++; \$parseErrors | Select-Object @{Name='ScriptName'; Expression={\$f}}, @{Name='Line'; Expression={\$_.Extent.StartLineNumber}}, ErrorId, Message | Format-Table -AutoSize | Out-String -Width 200 | Write-Host; continue }"
			psScript+="; \$r = Invoke-ScriptAnalyzer -Path \$f -Settings ${q}${PS_LINT_SETTINGS//${q}/${q}${q}}${q}; if (\$r) { \$bad++; \$r | Format-Table -AutoSize | Out-String -Width 200 | Write-Host } }; exit [int](\$bad -gt 0)"
			psRc=0
			if ! command -v pwsh >/dev/null 2>&1; then psRc=3
			else
				[[ -f "${PS_LINT_SETTINGS}" ]] || fDie "PSScriptAnalyzer settings not found: ${PS_LINT_SETTINGS}"
				psOut="$(pwsh -NoProfile -NonInteractive -Command "${psScript}" </dev/null)" || psRc=$?
				psaVersion="$(sed -n 's/^PSScriptAnalyzer-version //p' <<< "${psOut}")"; psaAsked=1
				[[ -z "${psOut}" ]] || sed '/^PSScriptAnalyzer-version /d' <<< "${psOut}"
			fi
			case "${psRc}" in
				0) fEcho "OK: PSScriptAnalyzer clean, 5.1-compatible (${#psFiles[@]} file(s))" ;;
				3) fEcho "WARNING: PSScriptAnalyzer skipped (pwsh + PSScriptAnalyzer module not both installed)" ;;
				*) fDie "PSScriptAnalyzer findings, listed above" ;;
			esac
		fi
	fi
	## gofmt is the arbiter of format, vet gates, staticcheck gates when installed.
	## Keyed off the module, not a glob - the tools walk it themselves. A missing
	## toolchain is fatal now rather than a warning: it is what builds the product.
	command -v go >/dev/null 2>&1 || fDie "go toolchain not installed - nothing in this pipeline can run without it"
	## Which version of each tool gates this run, since a tool that moved is the usual reason a
	## finding comes or goes on an untouched tree. Warned only.
	toolDrift=()
	for toolSpec in "${GO_TOOL_VERSIONS[@]}"; do
		toolName="${toolSpec%%=*}"; toolWant="${toolSpec#*=}"
		toolPath="$(fGoToolPath "${toolName}")"
		[[ -n "${toolPath}" ]] || continue
		toolHave="$( go version -m "${toolPath}" 2>/dev/null | awk '$1=="mod"{print $3; exit}' || true )"
		[[ "${toolHave}" == "${toolWant}" ]] || toolDrift+=( "${toolName} ${toolHave:-unknown} (recorded ${toolWant})" )
	done
	mapfile -t -O "${#toolDrift[@]}" toolDrift < <(fToolDrift "${TOOL_VERSIONS[@]%%=*}")
	((${#toolDrift[@]} == 0)) || fEcho "WARNING: Tool versions differ from the recorded set: ${toolDrift[*]}"
	unformatted="$(cd "${root}/${GO_MODULE_DIR}" && gofmt -l .)"
	[[ -z "${unformatted}" ]] || fDie "gofmt wants to reformat: ${unformatted}"
	## Same core budget as the builds: BUILD_JOBS caps the go tool's workers, and
	## GOMAXPROCS caps the analysis threads inside each one.
	(cd "${root}/${GO_MODULE_DIR}" && GOMAXPROCS="${BUILD_JOBS}" go vet -p "${BUILD_JOBS}" ./...) || fDie "go vet findings"
	fEcho "OK: gofmt + go vet clean"
	if command -v staticcheck >/dev/null 2>&1; then
		(cd "${root}/${GO_MODULE_DIR}" && GOMAXPROCS="${BUILD_JOBS}" staticcheck ./...) || fDie "staticcheck findings"
		## The run above counts a test as a caller, so code only the tests call passes it.
		(cd "${root}/${GO_MODULE_DIR}" && GOMAXPROCS="${BUILD_JOBS}" staticcheck -tests=false -checks U1000 ./...) || fDie "staticcheck: code only the tests call"
		fEcho "OK: staticcheck clean"
	else
		fEcho "WARNING: staticcheck skipped (not installed: go install honnef.co/go/tools/cmd/staticcheck@latest)"
	fi
	## The rest of the set - dropped errors, shadowed builtins, naming - configured in
	## src-go/.golangci.yml. Gates when installed, like staticcheck above.
	if command -v golangci-lint >/dev/null 2>&1; then
		(cd "${root}/${GO_MODULE_DIR}" && golangci-lint run --concurrency "${BUILD_JOBS}" ./...) || fDie "golangci-lint findings"
		fEcho "OK: golangci-lint clean"
	else
		fEcho "WARNING: golangci-lint skipped (not installed: go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest)"
	fi
	## The committed Windows resource, against what the newest tag would generate. It is linked
	## into published bytes, so an edited icon or description that nobody regenerated would go out
	## silently. Probe-gated like the two above.
	winresStatus=0
	"${WINRES_CMD[@]}" --check -q || winresStatus=$?
	case "${winresStatus}" in
		0) fEcho "OK: windows resource current" ;;
		3) fEcho "WARNING: Windows resource check skipped (not installed: go install github.com/josephspurrier/goversioninfo/cmd/goversioninfo@v1.5.0)" ;;
		*) fDie "Windows resource is stale" ;;
	esac
	## Two backlog rules the review rounds kept leaking through: every open review item
	## names where it came from, and a suite check removed on this branch is named in the
	## backlog. Both were broken by hand before, and neither showed anywhere.
	"${BACKLOG_CHECK_CMD[@]}" -q || fDie "Backlog check failed (see above)"
	fEcho "OK: backlog check"
}
fUnitTests(){
	local log="" rc=0
	log="$(mktemp "${runTmp}/gotest.XXXXXX")"
	## TestMain fails the run on a goroutine still going at the end. -count=1, since a cached pass
	## would skip both. -v is for the line per test below; the rest of what it prints is shown
	## only when something failed. -race is one of the hard steps.
	(cd "${root}/${GO_MODULE_DIR}" && GOMAXPROCS="${HEAVY_JOBS}" go test -race -p "${HEAVY_JOBS}" -count=1 -v ./...) >"${log}" 2>&1 || rc=$?
	fGoTestLines "${log}" "${root}/${GO_MODULE_DIR}"
	if ((rc)); then
		grep -vE '^ *(=== (RUN|PAUSE|CONT|NAME)|--- (PASS|SKIP))' "${log}" || true
		fTmpDone "${log:?}"
		fDie "go test failures"
	fi
	fTmpDone "${log:?}"
	fEcho "OK: go test"
}
## The version and build number stamped into this run's builds.
fGoVersion(){ git describe --tags --always --dirty --match 'v*' 2>/dev/null || echo 0.0.0 ;}
## Build number, as minutes since 2000 in Crockford base32 - the binary does the encoding,
## this only hands it the seconds. Taken from the commit rather than the clock so the same
## source builds to the same bytes; a wall-clock stamp would mean nobody, including us,
## could ever rebuild a published asset to its published checksum.
fGoBuildEpoch(){ git -c log.showSignature=false log -1 --format=%ct 2>/dev/null || echo 0 ;}
## The native build, which the suites run against. They take whatever sits at that path, so
## each step that runs one builds first, unless an earlier step in this run already did.
nativeBuilt=0
fNativeBuild(){
	(cd "${root}/${GO_MODULE_DIR}" && CGO_ENABLED=0 GOAMD64=v1 \
		go build "${GO_BUILD_FLAGS[@]}" -p "${BUILD_JOBS}" -ldflags "${GO_LDFLAGS_COMMON} -X main.version=${goVersion#v} -X main.buildEpoch=${goBuildEpoch}" -o "${EXE_NAME}" .) \
		|| fDie "go build failed"
	fEcho "OK: go build (v${goVersion#v})"
	nativeBuilt=1
}
## --leakcheck: the checks too slow for every run. The soak test loops the everyday commands
## in one process and compares the heap and goroutine count at round N and 2N. Not under
## -race, which would swamp the heap it measures. Each run keeps its heap profiles in a
## folder of its own; the newest 20 stay.
fLeakCheck(){
	local leakDir="${root}/${LEAKCHECK_DIR}" soakDir="" log="" rc=0 old=""
	soakDir="${leakDir}/soak_${stamp}"
	mkdir -p "${soakDir}" || fDie "Can't make ${soakDir}"
	log="$(mktemp "${runTmp}/soak.XXXXXX")"
	(cd "${root}/${GO_MODULE_DIR}" && GITSBY_SOAK_ROUNDS="${LEAKCHECK_SOAK_ROUNDS}" GITSBY_SOAK_OUT="${soakDir}" GOMAXPROCS="${HEAVY_JOBS}" \
		go test -count=1 -run '^TestSoak$' -v .) >"${log}" 2>&1 || rc=$?
	fGoTestLines "${log}" "${root}/${GO_MODULE_DIR}"
	if ((rc)) || ! grep -q '^--- PASS: TestSoak' "${log}"; then
		grep -vE '^ *(=== (RUN|PAUSE|CONT|NAME)|--- (PASS|SKIP))' "${log}" || true
		fTmpDone "${log:?}"
		fDie "Soak test failed; heap profiles in ${soakDir}"
	fi
	fTmpDone "${log:?}"
	sed 's/^/  /' "${soakDir}/soak.txt"
	fEcho "OK: soak test"
	## Only ever the files the test writes, so no recursive delete.
	while IFS= read -r old; do
		rm -f -- "${old:?}"/heap-round-*.pprof "${old:?}/soak.txt"
		rmdir -- "${old}" 2>/dev/null || fEcho "WARNING: Kept ${old}, which has more in it than the soak test wrote"
	done < <(find "${leakDir}" -mindepth 1 -maxdepth 1 -type d -name 'soak_[0-9]*-[0-9]*' | sort -r | tail -n +21)
	if ((soakOnly)); then fEcho_Clean "CodeQL skipped (--quick), add with --leakcheck"; return 0; fi
	fCodeQL
}
## Python's half of the scratch copy: the pipeline's own files at their paths in the tree, and
## under vendor/ the installed source of the libraries they import. That's a wheel's own file
## list, or, for a Debian build, which has none, dpkg's list for the package that installed it.
fCodeQLPySource(){
	(cd "${root}" && tar -cf - -- "${PY_LINT_FILES[@]}") | tar -C "$1" -xf - || return 1
	python3 -c '
import importlib.metadata as md, pathlib, re, shutil, subprocess, sys
dest = pathlib.Path(sys.argv[1])
norm = lambda name: re.sub(r"[-_.]+", "_", name).lower()
for name in sys.argv[2:]:
    dist = md.distribution(name)
    site = pathlib.Path(dist.locate_file("")).resolve()
    if dist.files is not None:
        files = [pathlib.Path(dist.locate_file(f)).resolve() for f in dist.files]
    else:
        meta = next(p for p in site.glob("*-info") if norm(p.name.split("-")[0]) == norm(name))
        pkg = subprocess.run(["dpkg-query", "-S", str(meta)], capture_output=True, text=True, check=True).stdout.split(":")[0]
        files = [pathlib.Path(f) for f in subprocess.run(["dpkg-query", "-L", pkg], capture_output=True, text=True, check=True).stdout.splitlines()]
    files = [f for f in files if f.suffix == ".py" and f.is_relative_to(site)]
    if not files:
        sys.exit(f"found no installed source for {name}")
    for f in files:
        (dest / f.relative_to(site)).parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(f, dest / f.relative_to(site))
' "$1/vendor" "${PY_AUDIT_DISTS[@]}"
}
## CodeQL reports only on source under the database's root, so it runs over a scratch copy with
## the dependencies vendored, once per release OS, plus one for Python. Reports kept beside the
## soak runs, newest 20.
fCodeQL(){
	local leakDir="${root}/${LEAKCHECK_DIR}" cqDir="" cqWork="" log="" rc=0 goos="" old=""
	local -a cqFiles=() cqOses=() sarifs=() cqIgnore=()
	## Asked for, it has to work. As part of a plain run it's probe-gated like govulncheck.
	if ! command -v codeql >/dev/null 2>&1; then
		[[ "${leakOpt}" == --leakcheck ]] && fDie "CodeQL isn't installed here. It comes with the container image, so run without --no-container"
		fEcho "WARNING: CodeQL skipped (not installed here; the container image has it)"
		return 0
	fi
	mapfile -t cqOses < <(printf '%s\n' "${RELEASE_TARGETS[@]%%/*}" | sort -u)
	cqDir="${leakDir}/codeql_${stamp}"
	mkdir -p "${cqDir}" || fDie "Can't make ${cqDir}"
	cqWork="$(mktemp -d "${runTmp}/gitsby-codeql.XXXXXX")" || fDie "Can't make a scratch folder for CodeQL"
	log="${cqWork}/codeql.log"; : > "${log}"
	## The source alone, not the builds beside it.
	mapfile -t cqFiles < <(cd "${root}" && find "${GO_MODULE_DIR}" -type f \( -name '*.go' -o -name go.mod -o -name go.sum \))
	((${#cqFiles[@]})) || fDie "Found no files under ${GO_MODULE_DIR} for CodeQL"
	(cd "${root}" && tar -cf - -- "${cqFiles[@]}") | tar -C "${cqWork}" -xf - || rc=1
	((rc)) || (cd "${cqWork}/${GO_MODULE_DIR}" && go mod vendor) >"${log}" 2>&1 || rc=1
	for goos in "${cqOses[@]}"; do
		((rc)) && break
		GOOS="${goos}" codeql database create "${cqWork}/db-${goos}" --language=go --source-root="${cqWork}/${GO_MODULE_DIR}" --threads="${HEAVY_JOBS}" \
			-O go.extract_tests=true -O go.extract_vendor_dirs=true >>"${log}" 2>&1 || rc=1
		((rc)) || codeql database analyze "${cqWork}/db-${goos}" "${CODEQL_SUITE}" --format=sarif-latest \
			--output="${cqDir}/${goos}.sarif" --threads="${HEAVY_JOBS}" >>"${log}" 2>&1 || rc=1
		sarifs+=("${cqDir}/${goos}.sarif")
	done
	if ((! rc)); then
		mkdir -p "${cqWork}/py/vendor"
		fCodeQLPySource "${cqWork}/py" >>"${log}" 2>&1 || rc=1
	fi
	((rc)) || codeql database create "${cqWork}/db-python" --language=python --source-root="${cqWork}/py" --threads="${HEAVY_JOBS}" >>"${log}" 2>&1 || rc=1
	((rc)) || codeql database analyze "${cqWork}/db-python" "${CODEQL_PY_SUITE}" --format=sarif-latest \
		--output="${cqDir}/python.sarif" --threads="${HEAVY_JOBS}" >>"${log}" 2>&1 || rc=1
	sarifs+=("${cqDir}/python.sarif")
	((rc)) && tail -n 30 "${log}"
	## Made by mktemp above, and checked again here, since this one is recursive.
	if ((! keepTemp)) && [[ "${cqWork##*/}" == gitsby-codeql.* && -f "${log}" ]]; then fSafeRm "${cqWork}" >/dev/null; fi
	((rc == 0)) || fDie "CodeQL didn't finish (above)"
	for old in ${CODEQL_IGNORE[@]+"${CODEQL_IGNORE[@]}"}; do cqIgnore+=(--ignore "${old}"); done
	python3 "${here}/utility/codeql-findings.py" "${cqIgnore[@]}" "${sarifs[@]}" || rc=$?
	((rc == 0)) || fDie "CodeQL findings; the reports are in ${cqDir}"
	fEcho "OK: CodeQL clean (${CODEQL_SUITE##*/} on ${cqOses[*]}, and ${CODEQL_PY_SUITE##*/}, ${#CODEQL_IGNORE[@]} set aside)"
	## Only ever the reports, so no recursive delete.
	while IFS= read -r old; do
		rm -f -- "${old:?}"/*.sarif
		rmdir -- "${old}" 2>/dev/null || fEcho "WARNING: Kept ${old}, which has more in it than CodeQL's reports"
	done < <(find "${leakDir}" -mindepth 1 -maxdepth 1 -type d -name 'codeql_[0-9]*-[0-9]*' | sort -r | tail -n +21)
}

## Dogfood destinations, resolved once. Per target, the first configured dir that exists and
## is writable; empty means the stage will skip that target with a warning. The dest array is
## found by name (DOGFOOD_DESTS_<GOOS>_<GOARCH>, upper-cased), so adding a target is a config
## edit and nothing here.
case "${OSTYPE:-}" in
	linux*)          hostGoos="linux"   ;;
	darwin*)         hostGoos="darwin"  ;;
	msys*|cygwin*)   hostGoos="windows" ;;
	freebsd*)        hostGoos="freebsd" ;;
	*)               hostGoos=""        ;;
esac
declare -A dogfoodDest=() dogfoodAll=()
for t in "${DOGFOOD_TARGETS[@]:-}"; do
	[[ -n "${t}" ]] || continue
	destVar="DOGFOOD_DESTS_${t^^}"; destVar="${destVar//\//_}"
	declare -n _dests="${destVar}"
	destCands=("${_dests[@]:-}")
	## The fallback belongs to whichever target this box could actually run.
	if [[ -n "${DOGFOOD_FALLBACK_DIR:-}" && "${t%%/*}" == "${hostGoos}" ]]; then destCands+=("${DOGFOOD_FALLBACK_DIR}"); fi
	foundDest=""; for cand in "${destCands[@]:-}"; do [[ -d "${cand}" && -w "${cand}" ]] && { foundDest="${cand}"; break; }; done
	dogfoodDest["${t}"]="${foundDest}"
	dogfoodAll["${t}"]="${destCands[*]:-}"
	unset -n _dests
done

## Display helpers for the plan block: 'linux/amd64' -> 'linux', and the dotted leader that
## lines every value up on the same column as the fixed labels below.
fPlanOS(){ case "${1%%/*}" in darwin) echo macos ;; *) echo "${1%%/*}" ;; esac ;}
fPlanLine(){ local -r dots="........................"; local -i n=$(( 20 - ${#1} )); ((n < 0)) && n=0; fEcho_Clean "${1} ${dots:0:n}: ${2}" ;}

## --container: the image's tag, from its recipe and the versions config.bash pins.
if ((container)); then
	docker info >/dev/null 2>&1 || fDie "--container needs a working docker"
	fImageRecipe
fi

fCpuPlan(){ fEcho_Clean "Cores ...............: ${BUILD_JOBS} of ${cpuCores}, ${HEAVY_JOBS} for the hard steps (load ${cpuLoad:-unknown}), at low priority" ;}

## --list: $1 the step, then what test-id.bash --list takes. One line per test, "<id> <label>".
fListTests(){
	local title="$1" lines=""
	shift
	lines="$("${here}/utility/test-id.bash" --list --root "${root}" "$@")" || fDie "Can't list the tests in $*"
	fEcho_Clean
	fEcho_Clean "${title}: $(grep -c . <<< "${lines}" || true) test(s)"
	[[ -z "${lines}" ]] || sed 's/^/  /' <<< "${lines}"
}

## Runs cicd.bash in the image with the args given, against this same tree. It is mounted at the
## same path, so paths in the output and a worktree's .git file still resolve. The Go caches live
## in a named volume, or every run would download and build from nothing. The demo's fonts are in
## the image, so its gif matches no matter what this box has installed.
fContainerRun(){
	local gitCommon containerName step="checks" tzOff="" tzSign="-"
	local -a containerMounts innerArgs=("$@") rmOpt=(--rm)
	((gate)) && step="quick"
	fSection "Container"
	fImageBuild "${runName}"
	containerMounts=(-v "${root}:${root}" -v "${APP_NAME}-cicd-cache:/cache" --tmpfs "/tmp:rw,exec,mode=1777")
	gitCommon="$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null || true)"
	if [[ -n "${gitCommon}" && "${gitCommon}" != "${root}/"* ]]; then containerMounts+=(-v "${gitCommon}:${gitCommon}"); fi
	## The gif's out-of-tree archive, at the path the config spells, through any symlink on the way.
	## A run that leaves the gif as committed never writes there.
	if ((DO_DEMOGIF && ! gate)) && [[ -z "${handsOff}" ]]; then
		mkdir -p "${DEMOGIF_ARCHIVE_DIR}" || fDie "Can't make ${DEMOGIF_ARCHIVE_DIR}"
		containerMounts+=(-v "$(realpath -m -- "${DEMOGIF_ARCHIVE_DIR}"):$(realpath -s -m -- "${DEMOGIF_ARCHIVE_DIR}")")
	fi
	## Named for the run's folder, so it can be found and stopped among other projects' containers.
	## The folder's counter keeps two runs started in the same second apart.
	containerName="${APP_NAME}-${runName}-${step}"
	## The run in there puts its own temp folder inside this one, so both are kept on the box.
	if ((keepTemp)); then
		rmOpt=(); innerArgs+=(--keep-temp)
		containerMounts+=(-v "${runTmp}:${runTmp}" -e "TMPDIR=${runTmp}")
	fi
	## POSIX counts west of UTC as plus.
	printf -v tzOff '%(%z)T' -1; [[ "${tzOff}" != -* ]] || tzSign="+"
	fEcho_Clean "runs cicd.bash ${innerArgs[*]}"
	fEcho_Clean "as container ${containerName}"
	## nice on the client doesn't reach in there, so the quota and the weight do, and the run
	## in there renices itself. It works out its counts from this box's cores and load.
	docker run ${rmOpt[@]+"${rmOpt[@]}"} --init --name "${containerName}" --label "dev.project=${APP_NAME}" --label "dev.run=${runName}" \
		--cpus "${BUILD_JOBS}" --cpu-shares 256 -e "GITSBY_CICD_CPUS=${cpuCores}" -e "GITSBY_CICD_STEPS=${stepsBeforeBox}/${stepTotal}" \
		-e "GITSBY_CICD_TZ=<${tzOff}>${tzSign}${tzOff:1:2}:${tzOff:3:2}" ${memArgs[@]+"${memArgs[@]}"} \
		--user "$(id -u):$(id -g)" "${containerMounts[@]}" -w "${root}" \
		"${containerImage}" bash "${root}/cicd/cicd.bash" "${innerArgs[@]}" &
	## Waited on, not run in front: bash defers a trap until a command in front ends, and docker
	## passes Ctrl+C on into the container rather than ending.
	wait "$!" || fDie "The run in the container failed (above)"
	fEcho "OK: the container run"
}

## --backlog-run-quick: what a worker runs before it commits. It leaves out the slow stages, and
## the ones that change something: a fetch, an install, a push. Areas run in this order, whatever
## order they were named in, so lint still fails first.
if ((gate)); then
	stepTitle=([lint]="Lint" [unit]="Unit tests" [suite]="Regression tests" [fuzz]="Fuzz + spawn counts" [parity]="Backwards compatibility")
	gateOff=()
	for a in "${gateAreasAll[@]}"; do
		if ((! ${#gateAreas[@]})) || [[ " ${gateAreas[*]} " == *" ${a} "* ]]; then stepList+=("${a}"); else gateOff+=("${a}"); fi
	done
	stepTotal="${#stepList[@]}"; stepsBeforeBox=0
	if [[ "${stepsOutside}" =~ ^([0-9]+)/([0-9]+)$ ]]; then stepBase="${BASH_REMATCH[1]}"; stepTotal="${BASH_REMATCH[2]}"; fi
	fEcho_Clean
	fEcho_Clean "${APP_NAME} backlog quick run: ${stepList[*]}"
	fEcho_Clean "Repo root ...........: ${root}"
	fCpuPlan
	if ((container)); then
		fEcho_Clean "Container ...........: the quick run in ${containerImage}"
	fi
	((! ${#gateOff[@]})) || fEcho_Clean "Left out ............: ${gateOff[*]} (not named)"
	if ((listOnly)); then
		[[ -z "${containerNote}" ]] || fEcho "${containerNote}"
		for a in "${stepList[@]}"; do
			case "${a}" in
				lint)   fEcho_Clean; fEcho_Clean "$(fStepOf "${a}")  ${stepTitle[${a}]}: no test IDs" ;;
				unit)   fListTests "$(fStepOf "${a}")  ${stepTitle[${a}]}" go ;;
				suite)  fListTests "$(fStepOf "${a}")  ${stepTitle[${a}]}" "${TEST_CMD[0]}" ;;
				fuzz)   fListTests "$(fStepOf "${a}")  ${stepTitle[${a}]}" "${FUZZ_CMD[0]}" "${SPAWN_COUNT_CMD[0]}" ;;
				parity) fListTests "$(fStepOf "${a}")  ${stepTitle[${a}]}" "${PARITY_CMD[0]}" ;;
			esac
		done
		fEcho_Clean
		exit 0
	fi
	if ((container)); then
		## By its own name, so the alias line isn't said twice. The areas stay as given.
		gateInner=(--backlog-run-quick ${gateAreas[@]+"${gateAreas[@]}"}); ((quiet)) && gateInner=(-q "${gateInner[@]}")
		fContainerRun "${gateInner[@]}"
		fSection "${APP_NAME} backlog quick run: passed."
		fEcho_Clean
		exit 0
	fi
	[[ -z "${containerNote}" ]] || fEcho "${containerNote}"
	for a in "${stepList[@]}"; do
		fStep "${a}"
		if [[ "${a}" == suite || "${a}" == fuzz || "${a}" == parity ]] && ((! nativeBuilt)); then
			goVersion="$(fGoVersion)"; goBuildEpoch="$(fGoBuildEpoch)"; fNativeBuild
		fi
		case "${a}" in
			lint)   fStageLint ;;
			unit)   fUnitTests ;;
			suite)  "${TEST_CMD[@]}" ;;
			fuzz)   "${FUZZ_CMD[@]}"
			        "${SPAWN_COUNT_CMD[@]}" || fDie "Spawn counts regressed"; fEcho "OK: spawn counts" ;;
			parity) "${PARITY_CMD[@]}" ;;
		esac
		fStepEnd
	done
	fSection "${APP_NAME} backlog quick run: passed."
	fEcho_Clean
	exit 0
fi

if ((container)); then
	## The same stages as here, minus everything that needs this box.
	containerRun=(-y --no-sync --no-dogfood --no-remote --no-publish)
	((quiet))    && containerRun[0]=-q
	## So the gif in there is left as committed too.
	[[ -z "${handsOff}" ]] || containerRun+=(--backlog-run-full)
	((quick))    && containerRun+=(--quick)
	## As given. The run in there gets --quick and --no-fuzz too, so works out the same default.
	[[ -z "${leakOpt}" ]] || containerRun+=("${leakOpt}")
	((doLint))   || containerRun+=(--no-lint)
	((doTest))   || containerRun+=(--no-test)
	((doFuzz))   || containerRun+=(--no-fuzz)
	((doParity)) || containerRun+=(--no-parity)
	((DO_DEMOGIF)) || containerRun+=(--no-demogif)
fi

## The Unix boxes' targets, once each. Stage 7 builds them, under --quick too, less arm64 there.
## A full stage 7 builds only what its boxes use, which leaves arm64 out already.
mapfile -t remoteTargets < <(printf '%s\n' "${REMOTE_UNIX_TARGETS[@]}" | sort -u)
if ((quick && ! arm64)); then
	quickTargets=(); for t in "${remoteTargets[@]}"; do [[ "${t}" == */arm64 ]] || quickTargets+=("${t}"); done
	remoteTargets=(${quickTargets[@]+"${quickTargets[@]}"})
fi

## The steps, in the order they run. In the container, lint through the demo gif run in there,
## before dogfood. --quick keeps only the cross-builds of the remote tests.
boxSteps=()
((! doSync))   || stepList+=(sync)
((! doLint))   || boxSteps+=(lint)
((! doTest))   || boxSteps+=(test)
## The leak checks are part of it, and --leakcheck runs them under --no-fuzz too.
((! doFuzz && ! leakcheck)) || boxSteps+=(fuzz)
((! doParity)) || boxSteps+=(parity)
stepsBeforeBox="${#stepList[@]}"
if ((container)); then
	((! DO_DEMOGIF)) || boxSteps+=(demogif)
	stepList+=(${boxSteps[@]+"${boxSteps[@]}"})
	((! ${#DOGFOOD_TARGETS[@]})) || stepList+=(dogfood)
else
	stepList+=(${boxSteps[@]+"${boxSteps[@]}"})
	((! ${#DOGFOOD_TARGETS[@]})) || stepList+=(dogfood)
	((! DO_DEMOGIF)) || stepList+=(demogif)
fi
((doRemote)) || stepTitle[remote]="Cross-builds"
((! doRemote && (! quick || noRemote))) || stepList+=(remote)
((! ${#GIT_PUBLISH[@]})) || stepList+=(publish)
stepTotal="${#stepList[@]}"
if [[ "${stepsOutside}" =~ ^([0-9]+)/([0-9]+)$ ]]; then stepBase="${BASH_REMATCH[1]}"; stepTotal="${BASH_REMATCH[2]}"; fi
## Why a step is off, for the plan: the flag that turned it off, or what did.
fOffWhy(){
	if [[ -n "${GITSBY_CICD_IN_CONTAINER:-}" && " sync dogfood remote publish " == *" $1 "* ]]; then echo "(done by the run outside the container)"
	elif [[ " ${stageOpts[*]:-} " == *" --no-$1 "* ]]; then echo "(skipped --no-$1)"
	elif [[ -n "${handsOff}" && " sync dogfood publish " == *" $1 "* ]]; then echo "(skipped ${handsOff})"
	elif ((quick)) && [[ " demogif remote " == *" $1 "* ]]; then echo "(skipped --quick)"
	else echo "(disabled)"; fi
}

## Preflight: show the plan with resolved paths, then confirm.

fEcho_Clean
if [[ -n "${handsOff}" ]]; then
	fEcho_Clean "${APP_NAME} ${handsOff#--}: every check of a plain run; nothing is synced, dogfooded, published or rewritten"
else
	fEcho_Clean "${APP_NAME} local CI/CD"
fi
fEcho_Clean
fEcho_Clean "Repo root ...........: ${root}"
fCpuPlan
if ((container)); then
	fEcho_Clean "Container ...........: lint, tests, fuzz, compatibility and the demo gif in ${containerImage}, and the builds for dogfood and the remote tests with its Go"
elif [[ -n "${containerNote}" ]]; then
	fEcho "${containerNote}"
fi
if ((doSync)); then
	fEcho_Clean "Remote sync .........: fast-forward from origin first, or merge it when diverged"
else
	fEcho_Clean "Remote sync .........: $(fOffWhy sync)"
fi
if ((doLint)); then
	fEcho_Clean "Lint ................: gofmt + go vet + staticcheck, shellcheck on ${#shellFiles[@]} shell file(s)  (+ golangci-lint, markdownlint, py_compile, ruff, PSScriptAnalyzer, windows resource if available)"
else
	fEcho_Clean "Lint ................: $(fOffWhy lint)"
fi
if ((doTest)) && [[ -f "${TEST_CMD[0]:-}" ]]; then
	fEcho_Clean "Tests ...............: ${TEST_CMD[*]}"
elif ((doTest)); then
	fEcho_Clean "Tests ...............: (no harness yet: ${TEST_CMD[0]:-cicd/test.bash})"
else
	fEcho_Clean "Tests ...............: $(fOffWhy test)"
fi
if ((doTest || doFuzz || doParity)); then
	fEcho_Clean "Go build ............: ${GO_MODULE_DIR} -> ${GO_MODULE_DIR}/${EXE_NAME} (the suites' subject)"
fi
if ((doFuzz && quick)) && [[ -f "${FUZZ_CMD[0]:-}" ]]; then
	fEcho_Clean "Fuzz + security .....: ${FUZZ_CMD[*]}, native fuzzing and spawn counts; govulncheck and pip-audit ${skipNote}"
elif ((doFuzz)) && [[ -f "${FUZZ_CMD[0]:-}" ]]; then
	fEcho_Clean "Fuzz + security .....: ${FUZZ_CMD[*]}"
elif ((doFuzz)); then
	fEcho_Clean "Fuzz + security .....: (no harness yet: ${FUZZ_CMD[0]:-cicd/fuzz.bash})"
else
	fEcho_Clean "Fuzz + security .....: $(fOffWhy fuzz)"
fi
if ((soakOnly)); then
	fEcho_Clean "Leak checks .........: soak test, ${LEAKCHECK_SOAK_ROUNDS} rounds against ${LEAKCHECK_SOAK_ROUNDS} more -> ${LEAKCHECK_DIR}/; CodeQL ${skipNote}, add with --leakcheck"
elif ((leakcheck)); then
	fEcho_Clean "Leak checks .........: soak test, ${LEAKCHECK_SOAK_ROUNDS} rounds against ${LEAKCHECK_SOAK_ROUNDS} more, CodeQL's ${CODEQL_SUITE##*/} for each release OS, and its ${CODEQL_PY_SUITE##*/} -> ${LEAKCHECK_DIR}/"
elif [[ "${leakOpt}" == --no-leakcheck ]]; then
	fEcho_Clean "Leak checks .........: (skipped)"
else
	fEcho_Clean "Leak checks .........: ${skipNote}, add with --leakcheck"
fi
if ((! doParity)); then
	fEcho_Clean "Compatibility .......: $(fOffWhy parity)"
elif [[ -f "${PARITY_CMD[0]:-}" ]]; then
	fEcho_Clean "Compatibility .......: ${PARITY_CMD[*]} (this build vs legacy/bin)"
else
	fEcho_Clean "Compatibility .......: (no comparison harness: ${PARITY_CMD[0]:-cicd/parity.bash})"
fi
if ((${#DOGFOOD_TARGETS[@]})); then
	for t in "${DOGFOOD_TARGETS[@]}"; do
		exe="${EXE_NAME}"; [[ "${t}" == windows/* ]] && exe="${EXE_NAME}.exe"
		built="${t}"; [[ "${t}" != darwin/universal ]] || ((arm64)) || built="darwin/amd64 (universal only with --long)"
		if [[ -n "${dogfoodDest[${t}]}" ]]; then fPlanLine "Dogfood ($(fPlanOS "${t}"))" "build ${built} -> ${dogfoodDest[${t}]}/${exe}"
		else fPlanLine "Dogfood ($(fPlanOS "${t}"))" "<none of: ${dogfoodAll[${t}]} exists - will skip>"; fi
	done
else
	fEcho_Clean "Dogfood .............: $(fOffWhy dogfood)"
fi
if ((DO_DEMOGIF)) && [[ -f "${DEMOGIF_SCENARIO}" ]]; then
	if [[ -n "${handsOff}" ]]; then fEcho_Clean "Demo gif ............: ${DEMOGIF_CMD[*]}, compared with ${DEMOGIF_OUT} and left as committed"
	else fEcho_Clean "Demo gif ............: ${DEMOGIF_CMD[*]} -> ${DEMOGIF_OUT}"; fi
elif ((DO_DEMOGIF)); then
	fEcho_Clean "Demo gif ............: (no scenario yet: ${DEMOGIF_SCENARIO})"
else
	fEcho_Clean "Demo gif ............: $(fOffWhy demogif)"
fi
## The harness runs every Mac and Unix box it's given, but only the first free Windows box of those.
fRemotePlanBoxes(){
	local name winList=" ${REMOTE_WINDOWS_HOSTS[*]%%:*} " others=() wins=()
	for name in "${remoteHosts[@]}"; do if [[ "${winList}" == *" ${name} "* ]]; then wins+=("${name}"); else others+=("${name}"); fi; done
	if ((${#wins[@]} < 2)); then echo "${remoteHosts[*]}"
	elif ((${#others[@]})); then echo "${others[*]}; first free of ${wins[*]}"
	else echo "first free of ${wins[*]}"; fi
}
if ((doRemote)) && [[ -f "${REMOTE_TEST_CMD[0]:-}" ]] && ((${#armSkipped[@]})); then
	fEcho_Clean "Remote tests ........: ${REMOTE_TEST_CMD[*]} ($(fRemotePlanBoxes); not ${armSkipped[*]}, which runs with --long or --remote-host)"
elif ((doRemote)) && [[ -f "${REMOTE_TEST_CMD[0]:-}" ]] && ((${#remoteHosts[@]})); then
	fEcho_Clean "Remote tests ........: ${REMOTE_TEST_CMD[*]} (only $(fRemotePlanBoxes), from --remote-host)"
elif ((doRemote)) && [[ -f "${REMOTE_TEST_CMD[0]:-}" ]]; then
	fEcho_Clean "Remote tests ........: ${REMOTE_TEST_CMD[*]} (${REMOTE_MAC_HOSTS[*]%%:*} ${REMOTE_UNIX_HOSTS[*]%%:*}; first free of ${REMOTE_WINDOWS_HOSTS[*]%%:*})"
elif ((doRemote)); then
	fEcho_Clean "Remote tests ........: (no harness yet: ${REMOTE_TEST_CMD[0]:-cicd/remote-tests.bash})"
elif ((quick && ! noRemote)); then
	fEcho_Clean "Remote tests ........: ${skipNote}, cross-builds only: ${remoteTargets[*]}"
else
	fEcho_Clean "Remote tests ........: $(fOffWhy remote)"
fi
if ((${#GIT_PUBLISH[@]} == 0)); then
	fEcho_Clean "Publish (last) ......: $(fOffWhy publish)"
elif [[ -n "${publishMsg}" ]]; then
	fEcho_Clean "Publish (last) ......: ${GIT_PUBLISH[*]} (hands-off: \"${publishMsg}\")"
else
	fEcho_Clean "Publish (last) ......: ${GIT_PUBLISH[*]} (will prompt for message; blank = automatic message)"
fi
fEcho_Clean
fEcho_Clean "Fail-fast: any error aborts before the next step."
fEcho_Clean

## The plan above is the steps. What follows is the test IDs in each one that runs.
if ((listOnly)); then
	if ((doTest)); then
		fListTests "$(fStepOf test)  Go unit tests" go
		[[ ! -f "${TEST_CMD[0]:-}" ]] || fListTests "$(fStepOf test)  Regression tests" "${TEST_CMD[0]}"
	fi
	if ((doFuzz)); then
		[[ ! -f "${FUZZ_CMD[0]:-}" ]] || fListTests "$(fStepOf fuzz)  Fuzz + security" "${FUZZ_CMD[0]}"
		fListTests "$(fStepOf fuzz)  Native fuzz targets" gofuzz
		[[ ! -f "${SPAWN_COUNT_CMD[0]:-}" ]] || fListTests "$(fStepOf fuzz)  Spawn counts" "${SPAWN_COUNT_CMD[0]}"
	fi
	((! doParity)) || [[ ! -f "${PARITY_CMD[0]:-}" ]] || fListTests "$(fStepOf parity)  Backwards compatibility" "${PARITY_CMD[0]}"
	if ((doRemote)) && [[ -f "${REMOTE_TEST_CMD[0]:-}" ]]; then
		fEcho_Clean
		## Same boxes as the plan line, with 'only' just for a --remote-host run.
		remoteListNote="the Go unit tests above, and the regression tests where the box runs them,"
		if ((remoteHostGiven)); then fEcho_Clean "$(fStepOf remote)  Remote tests: ${remoteListNote} on $(fRemotePlanBoxes) only"
		elif ((${#remoteHosts[@]})); then fEcho_Clean "$(fStepOf remote)  Remote tests: ${remoteListNote} on $(fRemotePlanBoxes)"
		else fEcho_Clean "$(fStepOf remote)  Remote tests: ${remoteListNote} on ${REMOTE_MAC_HOSTS[*]%%:*} ${REMOTE_UNIX_HOSTS[*]%%:*}; first free of ${REMOTE_WINDOWS_HOSTS[*]%%:*}"; fi
	fi
	fEcho_Clean
	exit 0
fi

if ((! assumeYes)); then
	## Capture the commit message up front so the run can finish unattended. This
	## is the natural place to bail on the common (publish) path - Ctrl+C here
	## aborts; there is no separate "Proceed? [y/N]" (removed to cut friction).
	if ((${#GIT_PUBLISH[@]})) && [[ -z "${publishMsg}" ]]; then
		read -r -p "Publish commit message (blank = automatic message; Ctrl+C aborts): " typedMessage
		fEcho_ResetBlankCounter
		[[ -n "${typedMessage}" ]] && publishMsg="${typedMessage}"
	fi
fi

## Tee the rest of the run (all stages) to a gitignored log so warnings from any
## stage can be reviewed after the fact. Rotate the prior (closed) logs first.
## Inside the container the outer run's log already has all of it.
if [[ -n "${LINT_LOG_DIR:-}" && -z "${GITSBY_CICD_IN_CONTAINER:-}" ]] && mkdir -p "${root}/${LINT_LOG_DIR}" 2>/dev/null; then
	TZ=UTC0 gfs_rotate "${root}/${LINT_LOG_DIR}" run log >/dev/null 2>&1 || true
	## tee ignores INT and TERM: Ctrl+C reaches the whole group, and with tee gone the exit
	## trap's first line would take SIGPIPE before any cleanup ran.
	exec > >(trap '' INT TERM; exec tee "${root}/${LINT_LOG_DIR}/run_${stamp}.log") 2>&1
	## Wait for tee to drain on exit, else the shell prompt returns mid-flush and
	## the last output prints after it (looks like the prompt "came back").
	teePid=$!
	trap 'fRunTmpDone "$?"; exec 1>&- 2>&-; wait "${teePid}" 2>/dev/null' EXIT
fi

## Stage 0's merge of '@{u}', with the merge options in $@. Returns 1 when git's merge fails, with
## the tree and the edits as they were. The edits are stashed by hand rather than with --autostash,
## which git puts back without --index, so staged edits came back unstaged. fStashPopIndex says
## when it can't put them back, which --autostash doesn't. Then back out to where it started,
## where the stash applies clean, and stop.
fSyncMerge(){
	local pre="" stashWas="" stashed=0 clash=""
	pre="$(git rev-parse HEAD)"; stashWas="$(git rev-parse -q --verify refs/stash || true)"
	git stash push --quiet || fDie "Couldn't stash the uncommitted edits to merge from origin. Commit or reconcile them before building."
	## Only a new entry is ours. With nothing to stash there is none, and an older one is the user's.
	[[ "$(git rev-parse -q --verify refs/stash || true)" == "${stashWas}" ]] || stashed=1
	if ! git merge "$@" '@{u}'; then
		git rev-parse -q --verify MERGE_HEAD >/dev/null && git merge --abort
		((stashed)) || return 1
		{ git reset --quiet --hard "${pre}" && git stash pop --quiet --index; } && return 1
		fDie "The merge from origin failed, and putting the uncommitted edits back failed too. They're in stash@{0}."
	fi
	((stashed)) || return 0
	fStashPopIndex -q >/dev/null 2>&1 && return 0
	## A clash in the tree leaves unmerged files. One in the index puts nothing back, so name the
	## files both the stash and the merge changed.
	clash="$(git diff --no-relative --name-only --diff-filter=U | paste -sd ' ' -)"
	[[ -n "${clash}" ]] || clash="$(comm -12 <(git diff --no-relative --name-only "${pre}" HEAD | sort) <(git diff --no-relative --name-only 'stash@{0}^1' 'stash@{0}' | sort) | paste -sd ' ' -)"
	if ! { git reset --quiet --hard "${pre}" && git stash pop --quiet --index; }; then
		fDie "Uncommitted edits clash with origin, and putting them back failed. They're in stash@{0}."
	fi
	fDie "Uncommitted edits clash with origin in ${clash:-the tree}, so the merge was backed out and the edits put back. Commit or reconcile them before building."
}

## Stage 0: remote sync. The publish stage pulls too, but that is after everything
## has been built and tested - so a change merged upstream meanwhile would be pushed
## having been validated by nothing. Refreshing first means the rest of the run tests
## the tree that is actually going out. Publish keeps its own pull as the late guard.
if ((doSync)); then
	fStep sync
	if ! git rev-parse --abbrev-ref '@{u}' >/dev/null 2>&1; then
		## No upstream is an ordinary state for a brand-new branch, not a reason to stop.
		fEcho_Clean "no upstream for this branch - nothing to sync"
	elif ! git fetch --quiet 2>/dev/null; then
		## Offline is the other ordinary state. Warn and build what is here.
		fEcho_Clean "WARNING: Can't reach origin - building without refreshing"
	else
		## Left is behind, right is ahead: what origin has that we don't, and the reverse.
		counts="$(git rev-list --left-right --count '@{u}...HEAD' 2>/dev/null || echo "0	0")"
		behind="${counts%%[[:space:]]*}"; ahead="${counts##*[[:space:]]}"
		if   ((behind == 0)); then fEcho_Clean "up to date with origin (${ahead} to publish)"
		elif ((ahead > 0)); then
			## Diverged. A merge that goes in clean is tested with the rest. One that doesn't is
			## backed out, the stash put back with it, and the run stops before building anything.
			fEcho_Clean "merging ${behind} commit(s) from origin into ${ahead} local"
			if ! fSyncMerge --no-ff --no-edit; then
				fDie "Diverged from origin: ${ahead} local, ${behind} remote, and they don't merge clean. Reconcile before building."
			fi
		else
			## Only behind, so this can only be a fast-forward. fSyncMerge carries a dirty tree
			## over it rather than refusing, and puts it back afterward.
			fEcho_Clean "fast-forwarding ${behind} commit(s) from origin"
			fSyncMerge --ff-only || fDie "Fast-forward from origin failed"
		fi
	fi
	fStepEnd
fi

## The files publish may take, less those already edited, which may be another session's work.
publishWas=()
((! ${#GIT_PUBLISH[@]})) || mapfile -d '' publishWas < <(git diff -z --name-only HEAD -- "${PUBLISH_PATHS[@]}" 2>/dev/null)
## Stage 6 leaves a demo gif edited before the run as it is, as publish leaves it uncommitted.
demogifWasEdited=0
((! DO_DEMOGIF)) || [[ -z "$(git diff --no-relative --name-only HEAD -- "${DEMOGIF_OUT}" 2>/dev/null)" ]] || demogifWasEdited=1

## Version stamped into every build this run. Dev builds have what describe says; a
## release injects the clean one. Read after the sync, which can move HEAD. -dirty
## because a run that publishes builds source whose commit stage 8 hasn't made yet.
goVersion="$(fGoVersion)"; goBuildEpoch="$(fGoBuildEpoch)"

## --container: stages 1-4 and the demo run in the pinned image, and stages 5 and 7 build with its Go.
if ((container)); then
	fContainerRun "${containerRun[@]}"
	export GITSBY_CICD_IMAGE="${containerImage}" GITSBY_CICD_RUN="${runName}"
	doLint=0; doTest=0; doFuzz=0; leakcheck=0; doParity=0; DO_DEMOGIF=0
fi

## Stage 1: lint. gofmt/vet/staticcheck over the module, then bash -n and shellcheck
## over the pipeline's own scripts and the installer (gating - never an auto-formatter:
## those are hand-formatted on purpose). markdownlint, py_compile and PSScriptAnalyzer
## are probe-gated extras.
if ((doLint)); then
	fStep lint
	fStageLint
	fStepEnd
fi

## Stage 2: build, then the regression suite against what was built. The build is
## the native one; the cross-builds happen at dogfood, where they have somewhere to go.
## Dev builds have the describe version; release builds inject the clean one.
if ((doTest)); then
	fStep test
	fNativeBuild
	## The unit tests come before the suite below: they answer in milliseconds and
	## cover the parsing and matching the suite can only reach through a built binary.
	fUnitTests
	if [[ -f "${TEST_CMD[0]:-}" ]]; then
		"${TEST_CMD[@]}"
	else
		fEcho_Clean "no test harness (${TEST_CMD[0]:-cicd/test.bash})"
	fi
	fStepEnd
fi

## Stage 3: fuzz + security (adversarial input against our parsing, plus checks
## of what we shell out to). govulncheck and pip-audit ask a server, so --quick leaves them out.
## The leak checks come last, and --leakcheck runs them under --no-fuzz too. Same comes-later
## policy as the tests.
if ((doFuzz || leakcheck)); then fStep fuzz; fi
## fuzz.bash and the spawn counts run the build, which --no-test left unmade.
((! doFuzz || nativeBuilt)) || fNativeBuild
if ((doFuzz)) && [[ -f "${FUZZ_CMD[0]:-}" ]]; then
	"${FUZZ_CMD[@]}"
elif ((doFuzz)); then
	fEcho_Clean "no fuzz harness (${FUZZ_CMD[0]:-cicd/fuzz.bash})"
fi
## Coverage-guided fuzzing of the pure parsers, briefly. Their seed corpus already ran
## with 'go test' in stage 2; this hunts a little past it each run. One target per
## invocation is go's rule, and a crasher goes in src-go/testdata/fuzz/ as evidence.
## A list that failed or came back empty would fuzz nothing and still pass.
if ((doFuzz)); then
	fuzzList="$(cd "${root}/${GO_MODULE_DIR}" && GOMAXPROCS="${HEAVY_JOBS}" go test -p "${HEAVY_JOBS}" -list 'Fuzz.*' . 2>&1)" \
		|| { fEcho_Clean "$(tail -n 40 <<< "${fuzzList}")"; fDie "go test -list failed, so no fuzz target could run"; }
	mapfile -t fuzzTargets < <(grep '^Fuzz' <<< "${fuzzList}" || true)
	((${#fuzzTargets[@]})) || fDie "go test -list found no fuzz targets in ${GO_MODULE_DIR}"
	for fuzzTarget in "${fuzzTargets[@]}"; do
		## The test ID sits at the end of the func line, as '// [<id>]'.
		fuzzId="$(sed -n "s|^func ${fuzzTarget}(.*// \[\([0-9A-Za-z]*\)\][[:space:]]*\$|\1 |p" "${root}/${GO_MODULE_DIR}"/*_test.go 2>/dev/null || true)"
		## Under load go can stop a slow worker at -fuzztime and fail with "context deadline
		## exceeded", saving nothing. Only a saved input is a crasher. Anything else gets one more try.
		for fuzzTry in 1 2; do
			fuzzRc=0
			## Kept so a failure shows what go said: a crasher's input, or a worker that died under load.
			fuzzOut="$(cd "${root}/${GO_MODULE_DIR}" && GOMAXPROCS="${HEAVY_JOBS}" go test -run '^$' -fuzz "^${fuzzTarget}\$" -fuzztime 5s -parallel "${HEAVY_JOBS}" . 2>&1)" || fuzzRc=$?
			((fuzzRc)) || break
			fEcho_Clean "$(tail -n 40 <<< "${fuzzOut}")"
			if grep -qF 'Failing input written to' <<< "${fuzzOut}"; then
				fEcho_Clean "  FAIL ${fuzzId}${fuzzTarget}"; fDie "Fuzzing found a crasher in ${fuzzTarget} (reproducer under ${GO_MODULE_DIR}/testdata/fuzz/)"
			fi
			((fuzzTry == 1)) || { fEcho_Clean "  FAIL ${fuzzId}${fuzzTarget}"; fDie "Fuzzing ${fuzzTarget} failed twice and saved no failing input (go's output is above)"; }
			fEcho_Clean "  ${fuzzTarget} failed and saved no failing input, so running it once more"
		done
		fEcho_Clean "  PASS ${fuzzId}${fuzzTarget}"
	done
	fEcho "OK: native fuzz targets"
fi
## The standard library and every module in go.mod, the test-only ones too (-test). The
## library code is linked into every binary we publish. Probe-gated liek staticcheck.
if ((! doFuzz)); then
	:
elif ((quick)); then
	fEcho_Clean "govulncheck skipped (--quick: it reaches vuln.go.dev)"
elif command -v govulncheck >/dev/null 2>&1; then
	(cd "${root}/${GO_MODULE_DIR}" && govulncheck -test ./...) || fDie "govulncheck findings"
	fEcho "OK: govulncheck clean"
else
	fEcho "WARNING: govulncheck skipped (not installed: go install golang.org/x/vuln/cmd/govulncheck@latest)"
fi
## The demo's Python libraries at the versions installed here, mostly from Debian, so pip-audit
## gets pins. PIP_AUDIT_IGNORE in config.bash lists holes Debian patched without a version bump.
if [[ -z "${PY_AUDIT_DISTS+x}" ]] || ((! doFuzz || ! ${#PY_AUDIT_DISTS[@]})); then
	:
elif ((quick)); then
	fEcho_Clean "pip-audit skipped (--quick: it reaches pypi.org)"
elif ! command -v pip-audit >/dev/null 2>&1; then
	fEcho "WARNING: pip-audit skipped (not installed: pipx install pip-audit)"
elif ! pyPins="$(python3 -c 'import importlib.metadata as m, sys; [print(f"{d}=={m.version(d)}") for d in sys.argv[1:]]' "${PY_AUDIT_DISTS[@]}" 2>/dev/null)"; then
	fEcho "WARNING: pip-audit skipped (the demo's libraries aren't all installed here: ${PY_AUDIT_DISTS[*]})"
else
	pyAuditArgs=(); for f in ${PIP_AUDIT_IGNORE[@]+"${PIP_AUDIT_IGNORE[@]}"}; do pyAuditArgs+=(--ignore-vuln "${f}"); done
	pyReq="$(mktemp "${runTmp}/pyreq.XXXXXX")"
	printf '%s\n' "${pyPins}" >"${pyReq}"
	pyRc=0
	## Its advice to hash the pins is for a pip install, which this isn't.
	pip-audit -r "${pyReq}" --no-deps --disable-pip --progress-spinner off "${pyAuditArgs[@]}" 2>&1 \
		| { grep -v '^WARNING:pip_audit._cli:' || true; } || pyRc=$?
	fTmpDone "${pyReq:?}"
	if ((pyRc)); then
		[[ -n "${GITSBY_CICD_IN_CONTAINER:-}" ]] && fDie "pip-audit findings"
		fDie "pip-audit findings in this box's libraries; the container pins its own in cicd/container/requirements.txt"
	fi
	fEcho "OK: pip-audit clean (${pyPins//$'\n'/, })"
fi
## The profiling half, and deliberately not a sampling profile: this program is blocked on
## git for effectively all of its wall clock, so a flamegraph has no leaders in it. What
## costs anything is how often we fork git, and that is what regresses silently.
if ((doFuzz)) && [[ -f "${SPAWN_COUNT_CMD[0]:-}" ]]; then
	"${SPAWN_COUNT_CMD[@]}" || fDie "Spawn counts regressed"
	fEcho "OK: spawn counts"
fi
if ((leakcheck)); then
	fLeakCheck
fi
fStepEnd

## Stage 4: backwards compatibility. The behavioral suite asks "is this correct?" of one
## build at a time, so it passes while this build and the frozen one quietly disagree about
## the same input - which is what every port defect that reached users actually was. This
## asks the other question: do they ANSWER the same? Self-skips once legacy/ is gone.
if ((doParity)); then
	fStep parity
	((nativeBuilt)) || fNativeBuild
	if [[ -f "${PARITY_CMD[0]:-}" ]]; then
		"${PARITY_CMD[@]}"
	else
		fEcho_Clean "no comparison harness (${PARITY_CMD[0]:-cicd/parity.bash})"
	fi
	fStepEnd
fi

## Stage 5: dogfood. Cross-build each target and copy it to the first writable dir in its list. No
## sudo fallback: an unwritable dest is a warning. A cross-build failure is fatal. fCrossBuild
## builds target $1 to file $2, with the image's Go when the run uses it.
fCrossBuild(){
	local target="$1" out="$2" arch part
	local -a arches parts=()
	## darwin/universal is both Mac CPUs, built apart and joined. Without arm64, the Intel one alone.
	arches=("${target##*/}")
	if [[ "${target}" == darwin/universal ]]; then arches=(amd64); ((! arm64)) || arches+=(arm64); fi
	for arch in "${arches[@]}"; do
		part="${out}"; ((${#arches[@]} == 1)) || part="${out}-${arch}"
		fImageGo "${root}/${GO_MODULE_DIR}" "${part%/*}" CGO_ENABLED=0 GOAMD64=v1 GOOS="${target%%/*}" GOARCH="${arch}" \
			build "${GO_BUILD_FLAGS[@]}" -p "${BUILD_JOBS}" -ldflags "${GO_LDFLAGS_COMMON} -X main.version=${goVersion#v} -X main.buildEpoch=${goBuildEpoch}" -o "${part}" . \
			|| fDie "go build failed for ${target%%/*}/${arch}"
		parts+=("${part}")
	done
	if ((${#parts[@]} > 1)); then
		"${root}/cicd/utility/macho-universal.bash" "${out}" "${parts[@]}" || fDie "Could not join the ${target} builds"
		rm -f -- "${parts[@]}"
	fi
}
dogfoodDone=0
if ((${#DOGFOOD_TARGETS[@]})); then
	fStep dogfood
	for t in "${DOGFOOD_TARGETS[@]}"; do
		exe="${EXE_NAME}"; [[ "${t}" == windows/* ]] && exe="${EXE_NAME}.exe"
		if [[ -z "${dogfoodDest[${t}]}" ]]; then
			fEcho "WARNING: No ${t} dogfood dest exists/writable (${dogfoodAll[${t}]}); skipping"
			continue
		fi
		## Built into the module dir under the target's own name, so the native binary the
		## suite ran against is not overwritten by a build that cannot run here.
		out="${root}/${GO_MODULE_DIR}/${EXE_NAME}-${t//\//-}"
		fCrossBuild "${t}" "${out}"
		cp -f "${out}" "${dogfoodDest[${t}]}/${exe}"
		chmod +x "${dogfoodDest[${t}]}/${exe}"
		rm -f -- "${out:?}"
		fEcho "OK: installed (${t}) -> ${dogfoodDest[${t}]}/${exe}"
		dogfoodDone=1
	done
	((dogfoodDone)) || fEcho_Clean "dogfood: nothing installed"
	fStepEnd
fi

## Stage 6: demo gif, against a build stamped with the newest release. A failure is a warning. A
## changed render keeps a timestamped original out of tree (GFS-pruned), then moves in.
((! DO_DEMOGIF)) || fStep demogif
if ((! DO_DEMOGIF)); then
	:
elif [[ ! -f "${DEMOGIF_SCENARIO}" ]]; then
	fEcho_Clean "no demo scenario (${DEMOGIF_SCENARIO})"
else
	demogifOut="${root}/${DEMOGIF_OUT}"
	demogifTmp="${demogifOut}.new"
	mkdir -p "$(dirname "${demogifOut}")"
	## Every command prints a banner naming its build, and a build stamped with the commit put a
	## new one on camera at every commit, so the whole gif was replaced on every run. The demo's
	## own build has the newest release instead - the version and build number that release's
	## published binary prints - so the gif changes only when what it shows does.
	demoVersion="0.0.0"; demoBuildEpoch=""
	demoTags="$(fReleaseTags 2>/dev/null || true)"
	demoTag="${demoTags%%$'\n'*}"
	if fIsReleaseVersion "${demoTag}"; then
		demoVersion="${demoTag#v}"
		demoBuildEpoch="$(git -c log.showSignature=false log -1 --format=%ct "${demoTag}^{commit}" 2>/dev/null || true)"
	elif [[ -n "${demoTag}" ]]; then
		fEcho "WARNING: The newest v* tag '${demoTag}' is not a version, so the demo build is stamped 0.0.0"
	fi
	demogifBin="${root}/${GO_MODULE_DIR}/${EXE_NAME}-demo"
	if ! (cd "${root}/${GO_MODULE_DIR}" && CGO_ENABLED=0 GOAMD64=v1 \
		go build "${GO_BUILD_FLAGS[@]}" -p "${BUILD_JOBS}" -ldflags "${GO_LDFLAGS_COMMON} -X main.version=${demoVersion} -X main.buildEpoch=${demoBuildEpoch}" -o "${demogifBin}" .); then
		fEcho "WARNING: Demo build failed, so no demo gif was rendered (continuing)"
	elif (cd "${root}" && python3 "${DEMOGIF_CMD[@]}" ${harnessQuiet[@]+"${harnessQuiet[@]}"} --out "${demogifTmp}" --bin "${demogifBin}"); then
		if [[ -n "${DEMOGIF_OPT_CMD[*]:-}" ]] && command -v "${DEMOGIF_OPT_CMD[0]}" >/dev/null 2>&1; then
			demogifWas=$(stat -c%s "${demogifTmp}")
			if "${DEMOGIF_OPT_CMD[@]}" "${demogifTmp}" -o "${demogifTmp}.opt" 2>/dev/null; then
				mv -f "${demogifTmp}.opt" "${demogifTmp}"
				fEcho_Clean "optimized: $((demogifWas / 1024)) -> $(( $(stat -c%s "${demogifTmp}") / 1024 )) KiB"
			else
				rm -f -- "${demogifTmp:?}.opt"
				fEcho_Clean "${DEMOGIF_OPT_CMD[0]}: failed, keeping the raw render"
			fi
		fi
		demoDrift=()
		if [[ -f "${demogifOut}" ]] && ! cmp -s "${demogifTmp}" "${demogifOut}"; then
			mapfile -t demoDrift < <(fToolDrift ${DEMOGIF_TOOLS[@]+"${DEMOGIF_TOOLS[@]}"})
		fi
		if [[ -f "${demogifOut}" ]] && cmp -s "${demogifTmp}" "${demogifOut}"; then
			rm -f -- "${demogifTmp:?}"
			fEcho "OK: demo gif unchanged"
		elif ((${#demoDrift[@]})); then
			## Drawn with another version of a tool that shapes its bytes, as on a box running
			## --no-container, so the difference may be the tool's. A warning, as a tool version
			## is everywhere else.
			rm -f -- "${demogifTmp:?}"
			fEcho "WARNING: Demo gif differs, but this box has ${demoDrift[*]}, so the committed one stays"
		elif [[ -n "${handsOff}" ]]; then
			rm -f -- "${demogifTmp:?}"
			fEcho "WARNING: Demo gif differs; ${handsOff} rewrites no tracked file, so the committed one stays"
		elif ((demogifWasEdited)); then
			rm -f -- "${demogifTmp:?}"
			fEcho "WARNING: Demo gif differs, but ${DEMOGIF_OUT} was already edited when the run started, so it stays as it is"
		else
			## Keep the new original out of tree (GFS-pruned), then move it into the repo.
			mkdir -p "${DEMOGIF_ARCHIVE_DIR}"
			cp -f "${demogifTmp}" "${DEMOGIF_ARCHIVE_DIR}/demo_${stamp}.gif"
			TZ=UTC0 gfs_rotate "${DEMOGIF_ARCHIVE_DIR}" demo gif >/dev/null 2>&1 || true
			mv -f "${demogifTmp}" "${demogifOut}"
			fEcho "OK: demo gif regenerated"
		fi
	else
		rm -f -- "${demogifTmp:?}"
		fEcho "WARNING: Demo gif generation failed (continuing)"
	fi
	rm -f -- "${demogifBin:?}"
	## The scenario builds its world at a fixed path, since the path is on camera.
	bash "${root}/cicd/utility/demo/demo-repo.bash" --remove || fEcho "WARNING: Left the demo's repos in place"
fi
fStepEnd

## Stage 7: the Go tests on a Mac, Windows and the other Unix boxes, and the regression suite on
## the Mac and Unix ones. A box that's off or taken is skipped with a note. --quick only builds
## the Unix targets; --no-remote and the container run skip it.
if ((doRemote || (quick && ! noRemote))); then fStep remote; fi
if ((! doRemote)); then
	if ((quick && ! noRemote)); then
		quickBuilt=()
		for t in "${remoteTargets[@]}"; do
			[[ -n "${t}" ]] || continue
			out="${root}/${GO_MODULE_DIR}/${EXE_NAME}-${t/\//-}"
			fCrossBuild "${t}" "${out}"
			rm -f -- "${out:?}"
			quickBuilt+=("${t}")
		done
		((${#quickBuilt[@]} == 0)) || fEcho "OK: cross-built ${quickBuilt[*]}"
	fi
elif [[ ! -f "${REMOTE_TEST_CMD[0]:-}" ]]; then
	fEcho_Clean "no remote test harness (${REMOTE_TEST_CMD[0]:-cicd/remote-tests.bash})"
else
	## Only the builds the boxes --remote-host names will use.
	remoteArgs=(); remoteBins=(); macAsked=0; unixAsked=" "
	for spec in "${REMOTE_MAC_HOSTS[@]}"; do if fRemoteAsked "${spec%%:*}"; then macAsked=1; fi; done
	for spec in "${REMOTE_UNIX_HOSTS[@]}"; do if fRemoteAsked "${spec%%:*}"; then unixAsked+="${REMOTE_UNIX_TARGETS[${spec%%:*}]:-} "; fi; done
	if ((macAsked)); then
		remoteBin="${root}/${GO_MODULE_DIR}/${EXE_NAME}-darwin-universal"
		fCrossBuild darwin/universal "${remoteBin}"
		remoteArgs=(--mac-bin "${remoteBin}"); remoteBins=("${remoteBin}")
	fi
	for t in "${remoteTargets[@]}"; do
		[[ -n "${t}" && "${unixAsked}" == *" ${t} "* ]] || continue
		remoteBins+=("${root}/${GO_MODULE_DIR}/${EXE_NAME}-${t/\//-}")
		fCrossBuild "${t}" "${remoteBins[-1]}"
		remoteArgs+=(--bin "${t}" "${remoteBins[-1]}")
	done
	for name in "${remoteHosts[@]}"; do remoteArgs+=(--host "${name}"); done
	remoteRc=0
	"${REMOTE_TEST_CMD[@]}" ${remoteArgs[@]+"${remoteArgs[@]}"} || remoteRc=$?
	((${#remoteBins[@]} == 0)) || rm -f -- "${remoteBins[@]}"
	((remoteRc == 0)) || fDie "Remote tests failed (see above)"
fi
fStepEnd

## Stage 8: backup + publish.
## Always run the publisher quiet: cicd already gave the initial prompt, so skip
## its redundant continue-prompt. With no -m it writes the message itself.
pubFlags=(--quiet)
## What the run changed of PUBLISH_PATHS, one per line. The publisher commits only those.
fPublishPaths(){
	local -A was=(); local f=""; local -a now=()
	for f in ${publishWas[@]+"${publishWas[@]}"}; do was["${f}"]=1; done
	mapfile -d '' now < <(git diff -z --name-only HEAD -- "${PUBLISH_PATHS[@]}" 2>/dev/null)
	for f in ${now[@]+"${now[@]}"}; do
		[[ -n "${was["${f}"]:-}" || "${f}" == *$'\n'* ]] || printf '%s\n' "${f}"
	done
}
if ((${#GIT_PUBLISH[@]} == 0)); then
	:
else
	fStep publish
	pubPaths="$(fPublishPaths)"
	fEcho_Clean "the run changed $(grep -c . <<< "${pubPaths}") tracked file(s)${pubPaths:+: ${pubPaths//$'\n'/, }}"
	[[ -z "${publishMsg}" ]] || { fEcho_Clean "hands-off publish (commit message: \"${publishMsg}\")"; pubFlags+=(-m "${publishMsg}"); }
	GIT_BACKUP_AND_PUBLISH_PATHS="${pubPaths}" "${GIT_PUBLISH[@]}" "${pubFlags[@]}"
	fStepEnd
fi

fSection "${APP_NAME} CI/CD: done."
fEcho_Clean


##	History:
##		- 2026-07-22 JC: Created. Generic engine + config.bash for a Bash-script project, adapted from the sister pipeline; lint/tests/fuzz/dogfood/demo-gif/publish stages, -q/-m/--quick flags, tee'd run log.
##		- 2026-08-17 JC: Stage 2 builds the go port before the tests, so the suite's go leg runs against this tree; dev builds carry the git-describe version via -ldflags. A missing toolchain warns and lets the leg skip itself.
##		- 2026-08-17 JC: Stage 1 lints the go tree: gofmt (list mode, gating) and go vet, plus staticcheck when installed. Keyed off src-go existing rather than globs, so there is nothing to mirror in the Windows settings yet.
##		- 2026-08-18 JC: Go-specific, seven stages. The go toolchain is required rather than probed, the build gates, and the PowerShell lint block is gone with the scripts. Backwards compatibility became its own stage instead of a tail on the tests, and dogfood cross-builds every configured target rather than copying one script.
##		- 2026-08-19 JC: PSScriptAnalyzer is back in stage 1, probe-gated as before. The installer for Windows is the one piece of PowerShell that still ships, and it was going out unlinted.
##		- 2026-08-19 JC: golangci-lint joins stage 1 and go test joins stage 2, both alongside what was already there. The unit tests cover the parsing and matching that previously needed a built binary and a throwaway repo to reach.
##		- 2026-08-19 JC: PSScriptAnalyzer also checks the installer against Windows PowerShell 5.1 syntax. The installer supports 5.1 now, and nothing gated that.
##		- 2026-08-19 JC: Stage 1 checks the committed Windows resource against the newest tag. The .exe carries an icon and version details now, and the resource that gives it them is a checked-in file that nothing else would notice going stale.
##		- 2026-08-19 JC: --quick narrows dogfood to the native target, which is the slow part it was supposed to be skipping. Every build site shares one set of flags (-buildvcs=false above all, without which the published assets can never be rebuilt to their published checksums) and half the cores. Stage 3 gained govulncheck and the spawn counts; the three harnesses take -q from the engine.
##		- 2026-08-21 JC: The harnesses get -q only when the run is quiet, since -y is unattended but not quiet. go vet, staticcheck and golangci-lint keep to the build's core budget, go test runs with -race, and stage 3 fuzzes the pure parsers for a few seconds each.
##		- 2026-08-26 JC: Every build carries a build number taken from the commit date. Dogfood falls back to ~/.local/bin, for the target this box can run, when no shared dir exists.
##		- 2026-09-10 JC: Stage 1 runs backlog-check.bash: open review items carry an Origin line, and a suite check removed on the branch has to be named in the backlog. Two decisions had been reversed by deleting the check that encoded them, with nothing written down.
##		- 2026-09-14 JC: --gate runs every lint check and the unit tests and nothing else, for the pre-push hook that --install-hook puts in place. Stage 1 and the unit tests became functions, so the gate and a full run share one copy of each.
##		- 2026-09-14 JC: The demo gif renders from a build of its own, stamped with the newest release rather than the commit, and -q reaches its generator. The banner every command prints had put a new version on camera at every commit, so the gif was replaced on nearly every run.
##		- 2026-09-15 JC: A failed py_compile stops the run. At the head of an && list it neither stopped the run nor fired the trap.
##		- 2026-09-15 JC: The build version is read after the remote sync, and says -dirty for uncommitted source. Read at startup, it could name the commit before a fast-forward, and a publishing run's builds named the commit before the one holding their source.
##		- 2026-09-26 JC: The regression and fuzz suites print a line per check under -q too, and each native fuzz target gets one.
##		- 2026-09-26 JC: Parity and spawn counts print a line per check under -q too.
##		- 2026-09-27 JC: Each native fuzz target's line carries its test ID.
##		- 2026-09-27 JC: The Go unit tests print a line per test, with its test ID. Their full output shows only on a failure.
##		- 2026-09-28 JC: The tool version check covers six tools outside Go, and finds a Go tool where go install put it when that is not on PATH.
##		- 2026-10-03 JC: macOS dogfood is a universal binary, both Mac CPUs built and joined, so Intel Macs can run it too.
##		- 2026-10-03 JC: PowerShell lint is one pwsh for every file, with its rules in PSScriptAnalyzerSettings.psd1. A file that fails to parse fails the lint on its own.
##		- 2026-10-04 JC: Stage 7 runs the Go tests on a Mac and a Windows box, and the regression suite on the Mac against the universal build, through cicd/remote-tests.bash. A box that is off or taken is skipped, not waited for. Full runs only. Publish is stage 8.
##		- 2026-10-04 JC: Stage 7 also builds for each Unix box's target in config.bash, FreeBSD amd64 and Linux arm64 to start, and hands those builds to the harness.
##		- 2026-10-04 JC: Variables are camelCase, and the output helpers keep their state in two-underscore globals. The helpers come before the option loop, so a bad option goes through fUsage too. Every expansion braced, and shellcheck enforces it.
##		- 2026-10-10 JC: --container runs stages 1-4 in an image built from cicd/container/Dockerfile, with the versions config.bash pins. A pinned tool the recipe doesn't take stops the run. The tool version check knows git.
##		- 2026-10-10 JC: --container renders the demo gif in the image too, with its font pinned there.
##		- 2026-10-10 JC: The container is the default, set by CICD_CONTAINER in config.bash. --no-container runs on this box, and so does a box without docker, with a warning.
##		- 2026-10-18 JC: --quick leaves out each step over about half a minute and anything that reaches a host other than origin: the regression suite, the native fuzz targets, govulncheck, the demo gif and the remote tests. It now runs fuzz.bash and the spawn counts, dogfoods every target, and cross-builds the Unix boxes' targets without testing them.
##		- 2026-10-19 JC: --leakcheck adds a soak test of the everyday commands to stage 3, run in the container like the rest, with each run's heap profiles kept under cicd/artifacts/leakcheck/. go test runs -count=1, and its TestMain fails on a goroutine left running. Stage 1 runs ruff's leak rules over the demo script, and stage 3 runs pip-audit over its libraries. govulncheck takes in the test-only modules. The image tag covers the Python tools' lock.
##		- 2026-10-19 JC: --leakcheck runs CodeQL as well, in the image, over a scratch copy of the module with its dependencies vendored in, once for each release OS. Any finding fails, except style findings in vendored code and those config.bash sets aside, and the reports are kept with the soak runs.
##		- 2026-10-19 JC: Every build pins GOAMD64=v1, so a stray environment can't raise the CPU floor.
##		- 2026-10-19 JC: --leakcheck's CodeQL also runs Python's suite, over the pipeline's Python files and the installed source of the libraries they import. A demo gif that differs, drawn where Pillow or gifsicle isn't at its recorded version, is a warning and the committed one stays.
##		- 2026-10-19 JC: The leak checks run on every full run, and not under --quick or --no-fuzz. --leakcheck adds them back and --no-leakcheck leaves them out. A plain run with no CodeQL warns and goes on. The run's temp files sit in one folder that goes when it exits, and stage 6 removes the demo's repos once the gif is drawn.
##		- 2026-10-21 JC: --no-fuzz skips govulncheck adn pip-audit too, as its help says. They sat outside it from when govulncheck still ran under --quick, which stopped on 2026-10-18.
##		- 2026-10-23 JC: The container run gets a name and labels carrying the run's start time and tree, so it can be found and stopped among other projects' containers.
##		- 2026-10-25 JC: --backlog-run-quick takes over from --gate, which stays as another name for it, and runs the suites against a build of their own, or only the areas named. --merge-gate, with --ci as another name, and --backlog-run-full run every check of a plain run and change nothing: no sync, dogfood or publish, no prompt, and the demo gif stays as committed. --long and --slow are a plain run.
##		- 2026-10-25 JC: --backlog-run-quick runs in the image as well, where docker works, and --no-container keeps it here. --container goes with it now too.
##		- 2026-10-25 JC: Dogfood's builds, stage 7's, and the cross-builds --quick does there come from the image's Go when the run uses the image. Copying them into place and the tests on the other boxes stay here.
##		- 2026-10-25 JC: Half the cores, rounded down, or a quarter on a busy box, worked out again before each stage, and a quarter for go test -race, the native fuzzing, the soak test and CodeQL. The run lowers its own priority, the container gets the count as its quota at a low weight, and the plan says what it got.
##		- 2026-10-25 JC: --list prints the plan and the test IDs in each step that runs, and runs nothing. --keep-temp keeps the run's temp folder, the files its steps leave there and its containers, and says where they are at the end. The run in the image puts its folder inside this one. The pre-push hook runs --merge-gate.
##		- 2026-10-25 JC: The run's folder is ${HOST_TEMP}/gitsby/<start time>_<NNN>, with TMPDIR, TEMP and TMP pointed at it, and a run.pid. Run folders over 2 days old whose run is gone are removed, and every recursive removal here goes through fSafeRm. Containers, the image and the cache volume are labeled dev.project and dev.run, and named for the run's folder. The end of a run removes its containers, the project's dangling images and older tags, week-old build cache and a cache volume over 2 GB, and says what that freed.
##		- 2026-10-25 JC: --quick is what fits in about 10 minutes rather than each step under half a minute. The regression suite, the native fuzz targets and the soak test are back in it. CodeQL stays out unless --leakcheck, and govulncheck and pip-audit, which ask a server, stay out. The image's tag and build moved to image-go.bash, which release.bash uses too.
##		- 2026-10-25 JC: GOFLAGS carries -buildvcs=false for every go call, so the lint tools pass in the hook's worktree under .git, in the image too.
##		- 2026-10-26 JC: Each step opens with "[ <time>: Step N of M; Starting <step> ]" and closes with PASS or FAIL, in place of the N/8 headers and the OK line that only repeated the verdict. M counts the steps that run, the plan says why each other one doesn't, and the run in the image numbers its steps in the same count, in this box's time. The rule is 79 wide.
##		- 2026-10-26 JC: One line at the end of a run says what it removed, its own folder and the stale run folders as well as docker's, and about what that freed.
##		- 2026-10-26 JC: The native fuzz targets and the Go tests print PASS, FAIL or SKIP, then the test ID and name, and a target that finds a crasher prints FAIL before the run stops.
##		- 2026-11-06 JC: The end of a run no longer prunes docker's build cache, which every project's builds share. The daemon's builder.gc trims it. The end line leaves out a size under a megabyte, since by then the run folder holds little more than its run.pid.
##		- 2026-11-06 JC: A run that passed in the image cuts the cache volume's Go module cache to what go.sum names, when no other run's container is up.
##		- 2026-11-07 JC: Lint runs ruff with the project's ruff.toml too, after the leak rules.
##		- 2026-11-09 JC: A memory cap with no swap, CICD_MEM_CAP, on every container a run starts, first in line for the OOM killer, and on the run itself in a user scope.
##		- 2026-11-09 JC: The run log's tee ignores INT and TERM, so Ctrl+C still runs the exit trap's cleanup.
##		- 2026-11-09 JC: Under --no-test the fuzz and parity steps build first, rather than run whatever build was on disk. The native fuzzing fails when go test -list fails or lists no target.
##		- 2026-11-09 JC: The memory scope's probe passes the same properties as the run, so a systemd that doesn't know one runs as before.
##		- 2026-11-09 JC: The run's stamp, which names its log, temp folder, soak and CodeQL folders and archived demo gif, is in UTC, and the rotations read it so. The image named them in UTC and the box in its own time.
##		- 2026-11-10 JC: The demo build takes the newest tag's version only in the shape 'gitsby release' takes, through fIsReleaseVersion.
##		- 2026-11-20 JC: The demo's tag scan is fReleaseTags, so a candidate suffixed after a dot no longer stamps the demo over its own release.
##		- 2026-11-20 JC: Stage 0 merges a diverged origin with --no-ff when it merges clean, and backs the merge out and stops when it doesn't. Publish commits only the tracked files the run changed, so another session's edits stay out of its commit.
##		- 2026-11-20 JC: Stage 0 also stops when the edits it carried over clash with what came in, which git reports at exit 0. The merge or fast-forward is backed out and the edits put back.
##		- 2026-11-21 JC: The message prompt, the plan and --help say a blank answer gets an automatic message, which the publisher writes under --quiet. They said it opened the editor.
##		- 2026-11-21 JC: Stage 0 stashes the edits itself and puts them back with --index, so staged edits stay staged across a merge or fast-forward that goes in clean. Stage 6 leaves a demo gif that was edited before the run as it is.
##		- 2026-11-23 JC: Lint also runs staticcheck's unused check without the tests, so code only a test calls fails the gate.
##		- 2026-11-23 JC: In the container, the run's uid gets a passwd entry through nss_wrapper, so ssh starts there.
##		- 2026-11-24 JC: Warnings start with a capital after their label.
##		- 2026-12-04 JC: Stage 0 puts its stash back through fStashPopIndex, shared with the publisher, so a staged edit near a change from origin no longer stops the run as a clash.
##		- 2026-12-05 JC: The commit-time reads (build epoch, demo epoch) turn log.showSignature off, since its check printed ahead of the value.
##		- 2026-12-05 JC: --remote-host runs stage 7 on the boxes it names only, with only the builds they use.
##		- 2026-12-08 JC: arm64 builds only with --long, --slow, --backlog-run-full, --merge-gate, or a --remote-host naming the arm64 box. A plain or --quick run dogfoods an amd64 Mac build and leaves that box out.
##		- 2026-12-08 JC: The plan says only the first free Windows box runs, and --help no longer offers --remote-host to --quick.
##		- 2026-12-16 JC: Stage 1 asks gh's and glab's versions too, with a throwaway HOME and a dead proxy.
