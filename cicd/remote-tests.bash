#!/usr/bin/env bash

#  shellcheck enable=require-variable-braces  ## Every expansion braced: "${var}", not "$var".

##	Purpose:
##		- Runs the tests on a Mac and a Windows box over ssh. cicd.bash stage 7 runs it on a
##		  full run, or run it alone.
##		- Mac: the Go tests, cross-built for it, then test.bash against the Mac build.
##		  Both run in a copy of this tree, git dir included, in the stage's own folder under
##		  the box's temp root, replaced each run. The suite reads the history and builds offline, so
##		  the box fetches the Go modules first.
##		- Other Unix boxes, such as FreeBSD and Linux arm64: the same as the Mac, as each box's
##		  test user, against the build given for its target. test.bash runs only where the box
##		  has the tools it needs, and the Go tests run either way.
##		- A Unix box named in REMOTE_UNIX_WINE also runs the Go tests built for that Windows
##		  target, under Wine, with a Wine folder kept beside the tree between runs. That adds to
##		  the Windows box's run; Wine is not Windows.
##		- Windows: the Go tests, cross-built, in a folder under %TEMP% made for the run and
##		  removed after it. There is no bash on those boxes to run the suite with.
##		- What it removes on a box goes through a copy of the guard sent with the command:
##		  include/safe-rm.sh on a Mac or Unix box, and include/safe-rm.ps1 on Windows.
##		- Each box is taken through the host lock for the length of its run, and only if it is
##		  free right now. A box that is off, unreachable or taken by someone else is skipped
##		  with SKIP, named again in the summary, and so is the whole stage when there is no lock
##		  script. Every Mac and Unix box in the list runs; of the Windows boxes, the first free
##		  one does.
##		- Every box goes through the VM state helper beside the lock, which wakes a VM that is
##		  paused or off for its run and puts it back after, and leaves the rest alone. Without
##		  the helper, the lock takes each box itself, and a VM that is asleep is skipped.
##		- The Windows box runs first, since vm925w can't start once another VM has its port.
##		- The Windows box runs its Go tests on half its cores, in the BelowNormal class.
##		- Each box's Go test run stops at REMOTE_GO_TEST_TIMEOUT, or REMOTE_GO_TEST_TIMEOUT_WINE under Wine, from config.bash, as a failure with every goroutine's stack, so a hung test can't hold the stage.
##		- The Go tests are built with the image's Go when cicd.bash runs this with the image, and with this box's otherwise.
##		- The boxes, the lock and the paths are in config.bash, under stage 7. --host runs only the boxes it names, so one skipped as held can be run again alone.
##	Syntax:
##		cicd/remote-tests.bash [--mac-bin FILE] [--bin GOOS/GOARCH FILE]... [--host NAME]...
##		  --mac-bin FILE  the Mac build test.bash runs against on each Mac: universal under --long, --slow, --backlog-run-full and --merge-gate, Intel only
##		                  otherwise. Without it the Macs run the Go tests only.
##		  --bin T FILE    the same for the Unix boxes whose target is T, such as freebsd/amd64.
##		  --host NAME     only the box of that name in config.bash, in any case, such as vmDebARM64.
##		                  Give it again for more. Of the Windows boxes named, the first free one runs.
##		  (--held is how the script calls itself under the lock, and is not for use by hand.)
##	Exit: 0 nothing failed, skipped boxes included; 1 a test failed, or a box could not be set
##	      up for one; 2 bad usage.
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
root="$(cd "${here}/.." && pwd)"
# shellcheck source=/dev/null
source "${here}/config.bash"
fLowPriority
# shellcheck source=/dev/null
source "${here}/utility/include/go-test-lines.bash"
# shellcheck source=/dev/null
source "${here}/utility/include/image-go.bash"
# shellcheck source=/dev/null
source "${here}/utility/include/safe-rm.bash"

fUsage(){ printf '%s\n' "$*" >&2; exit 2; }

macBin=""; held=(); hostsAsked=()
declare -A unixBin=()
while (($#)); do case "$1" in
	--mac-bin) [[ -n "${2:-}" ]] || fUsage "--mac-bin needs a file"; macBin="$2"; shift 2 ;;
	--bin)     [[ "${2:-}" == */* && -n "${3:-}" ]] || fUsage "--bin needs a target like freebsd/amd64, then a file"
	           [[ -f "$3" ]] || fUsage "--bin: no such file: $3"
	           unixBin["$2"]="$3"; shift 3 ;;
	--host)    [[ -n "${2:-}" ]] || fUsage "--host needs a box name, such as vmDebARM64"; hostsAsked+=("$2"); shift 2 ;;
	--held)    (($# >= 4)) || fUsage "--held needs a kind, a lock name and an ssh name"; held=("$2" "$3" "$4"); shift 4 ;;
	-h|--help) sed -n '/^##	Purpose:/,/^##	History:/p' "${BASH_SOURCE[0]}" | sed '$d; s/^##	\{0,1\}//'; exit 0 ;;
	*)         fUsage "unknown option: $1 (try --help)" ;;
esac; done
[[ -z "${macBin}" || -f "${macBin}" ]] || fUsage "--mac-bin: no such file: ${macBin}"
for spec in "${REMOTE_UNIX_HOSTS[@]}"; do
	[[ "${REMOTE_UNIX_TARGETS[${spec%%:*}]:-}" == */* ]] || fUsage "config.bash: REMOTE_UNIX_TARGETS has no target like freebsd/amd64 for ${spec%%:*}"
done
[[ "${REMOTE_GO_TEST_TIMEOUT:-}" =~ ^[1-9][0-9]*$ ]] || fUsage "config.bash: REMOTE_GO_TEST_TIMEOUT is not a whole number of seconds"
[[ "${REMOTE_GO_TEST_TIMEOUT_WINE:-}" =~ ^[1-9][0-9]*$ ]] || fUsage "config.bash: REMOTE_GO_TEST_TIMEOUT_WINE is not a whole number of seconds"
goTestFlags="-test.timeout=${REMOTE_GO_TEST_TIMEOUT}s -test.v"
## Wine runs the same tests about 3 times slower.
wineTestFlags="-test.timeout=${REMOTE_GO_TEST_TIMEOUT_WINE}s -test.v"
for name in "${!REMOTE_UNIX_WINE[@]}"; do
	[[ "${REMOTE_UNIX_WINE[${name}]}" == windows/* ]] || fUsage "config.bash: REMOTE_UNIX_WINE for ${name} is not a target like windows/arm64"
done
## The boxes --host names, spelled as config.bash spells them. The lock still gets every box.
declare -A hostOnly=()
hostNames=()
if ((${#hostsAsked[@]})); then
	allSpecs=("${REMOTE_MAC_HOSTS[@]}" "${REMOTE_UNIX_HOSTS[@]}" "${REMOTE_WINDOWS_HOSTS[@]}")
	for asked in "${hostsAsked[@]}"; do
		found=""
		for spec in "${allSpecs[@]}"; do
			name="${spec%%:*}"
			if [[ "${name,,}" == "${asked,,}" ]]; then found="${name}"; fi
		done
		[[ -n "${found}" ]] || fUsage "--host: no box named '${asked}' in config.bash. Boxes: ${allSpecs[*]%%:*}"
		if [[ -z "${hostOnly[${found}]:-}" ]]; then hostOnly["${found}"]=1; hostNames+=("${found}"); fi
	done
fi

fEcho_Clean(){ printf '%s\n' "$*"; }

## No prompt can be answered here, a dead box must not hang the run, and a box that drops
## mid-run must not either.
sshOpts=(-o BatchMode=yes -o ConnectTimeout=8 -o LogLevel=ERROR -o ServerAliveInterval=15 -o ServerAliveCountMax=4)
## The first line each remote command prints. The Mac's shell startup file prints on every ssh
## command, which no ssh option turns off, and it breaks rsync and scp the same way.
mark="@@gitsby-remote-tests@@"
## The core budget on a Mac or Unix box, from its own cores and load, by config.bash's rule:
## half, or a quarter when the 1-minute load is over half the cores, never under 1. The Go tests
## take it through GOMAXPROCS, which their -test.parallel follows. '$lo' runs a command at low
## priority. POSIX sh, for whatever shell the box's ssh starts.
# shellcheck disable=SC2016  ## expands on the box, not here.
budgetSh='n=$(getconf _NPROCESSORS_ONLN 2>/dev/null || sysctl -n hw.ncpu 2>/dev/null || echo 2)
	l=$({ cat /proc/loadavg || sysctl -n vm.loadavg; } 2>/dev/null | tr -d "{}" | awk "{print \$1}")
	GOMAXPROCS=$(awk -v n="$n" -v l="${l:-0}" "BEGIN { j = int(n / 2); if (l > n / 2) j = int(n / 4); if (j < 1) j = 1; print j }")
	export GOMAXPROCS
	lo="nice -n 19"; if ionice -c 3 true 2>/dev/null; then lo="${lo} ionice -c 3"; fi'
## Proves the folder on the Mac is this stage's before anything in it is removed.
ownMark=".gitsby-remote-tests"
## The guards the boxes remove through, sent with the commands that use them, less comments.
safeRmSh="$(grep -v '^[[:space:]]*#' "${here}/utility/include/safe-rm.sh")"
safeRmPs="$(grep -v '^[[:space:]]*#' "${here}/utility/include/safe-rm.ps1")"
## A PowerShell script the way -EncodedCommand takes it: UTF-16LE, then base64.
fPsEncode(){ printf '%s' "$1" | iconv -f UTF-8 -t UTF-16LE | base64 | tr -d '\n' ;}

## Runs the command $2 on $1, printing only what follows the marker it must echo first. The
## rest of the arguments go to ssh before the host. Returns ssh's status, which is the
## command's own, or 255 when the connection failed.
fRemote(){
	local host="$1" cmd="$2"
	shift 2
	# shellcheck disable=SC2029  ## built here on purpose; the remote parts are escaped.
	if ssh "${sshOpts[@]}" "$@" "${host}" "${cmd}" | tr -d '\r' | sed -u "0,/^${mark}[[:space:]]*\$/d"; then return 0; fi
	return "${PIPESTATUS[0]}"
}

## The lock name of a host entry, and its ssh names, comma separated.
fLockName(){ echo "${1%%:*}" ;}
fSshNames(){ if [[ "$1" == *:* ]]; then echo "${1#*:}"; else echo "$1"; fi ;}

## The first ssh name of the entry $1 that answers, or nothing.
fReachable(){
	local name
	local -a names
	IFS=, read -ra names <<< "$(fSshNames "$1")"
	for name in "${names[@]}"; do
		if ssh "${sshOpts[@]}" -n "${name}" exit 0 >/dev/null 2>&1; then echo "${name}"; return 0; fi
	done
	return 0
}

## The Go tests built for $1/$2 into the file $3.
fBuildTests(){
	fImageGo "${root}/${GO_MODULE_DIR}" "${3%/*}" CGO_ENABLED=0 GOAMD64=v1 GOOS="$1" GOARCH="$2" GOMAXPROCS="${BUILD_JOBS}" test -c -p "${BUILD_JOBS}" -o "$3" .
}

## NUL-separated paths in, the ones that exist out. A tracked file deleted in the tree is still
## listed by git, and tar would stop on it.
fExisting(){
	local f
	while IFS= read -r -d '' f; do
		if [[ -e "${root}/${f}" || -L "${root}/${f}" ]]; then printf '%s\0' "${f}"; fi
	done
}

## Prints "test result" lines for a run that failed: what go test printed, less the passes.
fGoTestFailures(){ grep -vE '^ *(=== (RUN|PAUSE|CONT|NAME)|--- (PASS|SKIP))' "$1" || true ;}

fResult(){ echo "$2" > "${work}/result-$1" ;}

## A target's name in file names: freebsd/amd64 -> freebsd-amd64.
fTag(){ echo "${1/\//-}" ;}

## Remote shell that sets d to this stage's folder $1 under the box's temp root. macOS's TMPDIR
## ends in a slash.
# shellcheck disable=SC2016  ## expanded on the box, not here.
fDirSh(){ printf 't="${HOST_TEMP:-${TMPDIR:-/tmp}}"; d="${t%%/}/%s"' "$1" ;}

## Under the lock: the Mac or other Unix box $2, reached as the first of the ssh names $3 that
## answers, by the kind $1. Both get a copy of the tree in the stage's folder under the box's
## temp root, run the Go tests built for them there, then test.bash against the build given
## for them.
fRunPosix(){
	local kind="$1" lockName="$2" sshName="" rc=0 failed=0 dir dirSh log="${work}/gotest-$2.log" bashDir macBash
	local target tarFile hasBin binName suiteCmd suitePath="" missing="" fetch="" needsPre="" needs=()
	sshName="$(fReachable "${lockName}:$3")"
	if [[ -z "${sshName}" ]]; then fEcho_Clean "  SKIP: ${lockName}, not reachable over ssh (tried $3)"; fResult "${lockName}" lost; return 0; fi
	if [[ "${kind}" == mac ]]; then
		target="darwin/${REMOTE_MAC_GOARCH}" tarFile="${work}/mac.tar" hasBin="${work}/mac-has-bin" binName="the Mac build"
		printf -v dir '%q' "${REMOTE_MAC_DIR}"
		## Homebrew's bash first, so the scripts the suite starts by their shebang get it too.
		printf -v bashDir '%q' "$(dirname "${REMOTE_MAC_BASH}")"
		printf -v macBash '%q' "${REMOTE_MAC_BASH}"
		suitePath="PATH=${bashDir}:\"\$PATH\""
		suiteCmd="${suitePath} \$lo ${REMOTE_MAC_BASH} cicd/test.bash"
		needsPre="${suitePath}; [ -x ${macBash} ] || printf '%s ' ${macBash}; " needs=("${REMOTE_MAC_NEEDS[@]}")
	else
		target="${REMOTE_UNIX_TARGETS[${lockName}]}"
		tarFile="${work}/unix-$(fTag "${target}").tar" hasBin="${work}/has-bin-$(fTag "${target}")" binName="the ${target} build"
		printf -v dir '%q' "${REMOTE_UNIX_DIR}"
		suiteCmd="\$lo bash cicd/test.bash" needs=("${REMOTE_UNIX_NEEDS[@]}")
	fi
	dirSh="$(fDirSh "${dir}")"
	## Only the suite needs these, so a box without them still runs the Go tests. A Mac without
	## the command line tools has a git that only offers to install them, so each runs.
	missing="$(fRemote "${sshName}" "echo ${mark}; ${needsPre}for t in ${needs[*]}; do case \"\$t\" in git) git --version ;; go) go version ;; *) command -v \"\$t\" ;; esac >/dev/null 2>&1 || printf '%s ' \"\$t\"; done" -n)" || rc=$?
	if ((rc)); then fEcho_Clean "  SKIP: ${lockName}, lost the connection while looking for its tools"; fResult "${lockName}" lost; return 0; fi
	read -r missing <<< "${missing}"
	## Only for the suite, so on its PATH, which is the one the tools were looked for on. A Mac's
	## go is often Homebrew's, off the PATH an ssh command gets.
	fetch="${suitePath:+${suitePath}; }go mod download"
	if [[ -n "${missing}" || ! -f "${hasBin}" ]]; then fetch=":"; fi
	fEcho_Clean "  ${lockName}: copying the tree to ${dir}/tree under its temp root"
	## The marker is checked again right before the removal, and a folder without it is not
	## this stage's to touch. The old tree is moved aside first: a Finder window open on it
	## rewrites .DS_Store mid-rm, which failed the whole copy. Leftovers get another go next run.
	## The guard takes the temp root resolved, since macOS's sits behind the /var link.
	fRemote "${sshName}" "echo ${mark}
		set -e
		${safeRmSh}
		${dirSh}
		if [ -e \"\$d\" ] && [ ! -f \"\$d/${ownMark}\" ]; then printf '%s\n' \"\$d is not this stage's folder, so it was left alone\" >&2; exit 3; fi
		mkdir -p \"\$d\"
		HOST_TEMP=\"\$(cd -P -- \"\$t\" && pwd -P)\" APP_NAME=${dir}
		: > \"\$d/${ownMark}\"
		if [ -f \"\$d/${ownMark}\" ]; then
			if [ -e \"\$d/tree\" ]; then mv \"\$d/tree\" \"\$d/old.\$\$\"; fi
			for o in \"\${HOST_TEMP%/}/\${APP_NAME}\"/old.*; do
				if [ -e \"\$o\" ] || [ -L \"\$o\" ]; then fSafeRm \"\$o\" >/dev/null || printf '%s\n' \"note: \$o would not go\" >&2; fi
			done
		fi
		tar -xf - -C \"\$d\"
		cd \"\$d/tree/${GO_MODULE_DIR}\"
		${fetch}" < "${tarFile}" || rc=$?
	if ((rc == 255)); then fEcho_Clean "  SKIP: ${lockName}, lost the connection while copying the tree"; fResult "${lockName}" lost; return 0; fi
	if ((rc)); then fEcho_Clean "  FAIL: ${lockName}, could not copy the tree or fetch the Go modules (exit ${rc})"; fResult "${lockName}" fail; return 0; fi

	fEcho_Clean "  ${lockName}: go test (${target})"
	rc=0
	fRemote "${sshName}" "echo ${mark}; ${budgetSh}; ${dirSh}; cd \"\$d/tree/${GO_MODULE_DIR}\" && \$lo ./${EXE_NAME}-test ${goTestFlags}" -n >"${log}" 2>&1 || rc=$?
	if ((rc == 255)); then fEcho_Clean "  SKIP: ${lockName}, lost the connection during go test"; fResult "${lockName}" lost; return 0; fi
	fGoTestLines "${log}" "${root}/${GO_MODULE_DIR}"
	if ((rc)); then fGoTestFailures "${log}"; fEcho_Clean "  FAIL: ${lockName} go test"; failed=1; fi

	local wineTarget="" wineLog="${work}/gotest-wine-$2.log" hasWine=""
	if [[ "${kind}" == unix ]]; then wineTarget="${REMOTE_UNIX_WINE[${lockName}]:-}"; fi
	if [[ -n "${wineTarget}" ]]; then
		rc=0
		hasWine="$(fRemote "${sshName}" "echo ${mark}; if command -v wine >/dev/null 2>&1; then echo yes; fi" -n)" || rc=$?
		if ((rc)); then fEcho_Clean "  SKIP: ${lockName}, lost the connection while looking for wine"; fResult "${lockName}" lost; return 0; fi
		if [[ "${hasWine}" != yes ]]; then
			fEcho_Clean "  SKIP: ${wineTarget} go test on ${lockName}, which lacks wine"
		else
			fEcho_Clean "  ${lockName}: go test (${wineTarget} under Wine)"
			## No display, and none of Wine's first-run extras. Wine spun forever here once, so it
			## gets a limit, and wineserver -k takes down what timeout leaves. The limit is above the
			## test's own, so a hung test prints its stacks before timeout ends Wine.
			rc=0
			fRemote "${sshName}" "echo ${mark}; ${budgetSh}; ${dirSh}; cd \"\$d/tree/${GO_MODULE_DIR}\" || exit 1
				unset DISPLAY WAYLAND_DISPLAY
				export WINEPREFIX=\"\$d/wine\" WINEDEBUG=-all WINEDLLOVERRIDES='mscoree,mshtml,winemenubuilder.exe=d'
				timeout $((REMOTE_GO_TEST_TIMEOUT_WINE + 300)) \$lo wine ./${EXE_NAME}-test-$(fTag "${wineTarget}").exe ${wineTestFlags}; r=\$?
				wineserver -k 2>/dev/null
				exit \$r" -n >"${wineLog}" 2>&1 || rc=$?
			if ((rc == 255)); then fEcho_Clean "  SKIP: ${lockName}, lost the connection during the Wine go test"; fResult "${lockName}" lost; return 0; fi
			fGoTestLines "${wineLog}" "${root}/${GO_MODULE_DIR}"
			if ((rc == 124)); then fEcho_Clean "  FAIL: ${lockName} go test (${wineTarget} under Wine) ran out of time"; failed=1
			elif ((rc)); then fGoTestFailures "${wineLog}"; fEcho_Clean "  FAIL: ${lockName} go test (${wineTarget} under Wine)"; failed=1; fi
		fi
	fi

	if [[ ! -f "${hasBin}" ]]; then
		if [[ "${kind}" == mac ]]; then fEcho_Clean "  SKIP: test.bash on ${lockName}, since no Mac build was given (--mac-bin)"
		else fEcho_Clean "  SKIP: test.bash on ${lockName}, since no ${target} build was given (--bin)"; fi
	elif [[ -n "${missing}" ]]; then
		fEcho_Clean "  SKIP: test.bash on ${lockName}, which lacks: ${missing}"
	else
		fEcho_Clean "  ${lockName}: test.bash against ${binName}"
		rc=0
		fRemote "${sshName}" "echo ${mark}; ${budgetSh}; ${dirSh}; cd \"\$d/tree\" && ${suiteCmd}" -n || rc=$?
		if ((rc == 255)); then fEcho_Clean "  SKIP: ${lockName}, lost the connection during test.bash"; fResult "${lockName}" lost; return 0; fi
		if ((rc)); then fEcho_Clean "  FAIL: ${lockName} test.bash"; failed=1; fi
	fi
	if ((failed)); then fResult "${lockName}" fail; else fResult "${lockName}" pass; fi
}

## Under the lock: the Windows box $1, reached as the first of the ssh names $2 that answers.
## The commands are cmd's, which is what ssh starts there.
fRunWindows(){
	local lockName="$1" sshName="" rc=0 log="${work}/gotest-$1.log" setupLog="${work}/setup-$1.log" cleanLog="${work}/cleanup-$1.log" dir leaf
	sshName="$(fReachable "${lockName}:$2")"
	if [[ -z "${sshName}" ]]; then fEcho_Clean "  SKIP: ${lockName}, not reachable over ssh (tried $2)"; fResult "${lockName}" lost; return 0; fi
	leaf="test_gitsby_$(date +%Y%m%d-%H%M%S%2N)" dir="%TEMP%\\${leaf}"
	fEcho_Clean "  ${lockName}: copying the Go tests to ${dir}"
	## "made" says mkdir made the folder, so it is this run's to remove whatever fails after.
	fRemote "${sshName}" "echo ${mark}& mkdir \"${dir}\" && echo made&& %SystemRoot%\\System32\\tar.exe -xf - -C \"${dir}\"" < "${work}/win.tar" >"${setupLog}" 2>&1 || rc=$?
	if ((rc == 0)); then
		fEcho_Clean "  ${lockName}: go test (windows/amd64)"
		## Half the cores, never under 1, in the BelowNormal class. Windows has no load average, so
		## no busy rule. set /a echoes its answer, hence ahead of the marker. start leaves the test's
		## code in ERRORLEVEL but cmd exits 0, so call exit passes it on. The caret keeps the line's
		## own expansion off it, so call reads it after start is done.
		fRemote "${sshName}" "set /a GOMAXPROCS=%NUMBER_OF_PROCESSORS%/2 >nul& (if %NUMBER_OF_PROCESSORS% LSS 2 set GOMAXPROCS=1)& echo ${mark}& cd /d \"${dir}\\${GO_MODULE_DIR}\" && start \"\" /belownormal /b /wait ${EXE_NAME}-test.exe ${goTestFlags}& call exit %^ERRORLEVEL%" -n >"${log}" 2>&1 || rc=$?
	fi
	## Through the guard, and only a folder this run made. The guard reads %TEMP% itself.
	if grep -qx made "${setupLog}"; then
		if ! fRemote "${sshName}" "echo ${mark}& cd /d \"%TEMP%\" && powershell -NoProfile -NonInteractive -EncodedCommand $(fPsEncode "${safeRmPs}
if (-not (fSafeRm (Join-Path \$env:TEMP '${leaf}'))) { exit 1 }")" -n >"${cleanLog}" 2>&1; then
			fEcho_Clean "  note: ${lockName} kept ${dir}"; grep '^safe-rm: ' "${cleanLog}" || true
		fi
	fi
	if ((rc == 255)); then fEcho_Clean "  SKIP: ${lockName}, lost the connection"; fResult "${lockName}" lost; return 0; fi
	if [[ ! -s "${log}" ]]; then
		grep -vx made "${setupLog}" || true
		fEcho_Clean "  FAIL: ${lockName}, could not copy the Go tests (exit ${rc})"; fResult "${lockName}" fail; return 0
	fi
	fGoTestLines "${log}" "${root}/${GO_MODULE_DIR}"
	## In case the test's exit code is ever lost on the way back anyway.
	if ((rc == 0)) && grep -q '^--- FAIL' "${log}"; then fEcho_Clean "  WARNING: ${lockName}'s go test failed a test and still exited 0"; rc=1; fi
	if ((rc)); then
		fGoTestFailures "${log}"
		fEcho_Clean "  FAIL: ${lockName} go test (exit ${rc})"
		fResult "${lockName}" fail
	else
		fResult "${lockName}" pass
	fi
}

## The second half of a run: this script again, started by the lock's wrap once it has the box.
if ((${#held[@]})); then
	work="${REMOTE_TESTS_WORK:?--held runs only under the lock, started by this script}"
	if [[ -n "${REMOTE_TESTS_ERR_FD:-}" ]]; then exec 2>&"${REMOTE_TESTS_ERR_FD}"; fi
	: > "${work}/started-${held[1]}"
	case "${held[0]}" in
		mac|unix) fRunPosix "${held[0]}" "${held[1]}" "${held[2]}" ;;
		windows)  fRunWindows "${held[1]}" "${held[2]}" ;;
		*)        fUsage "--held: unknown kind '${held[0]}'" ;;
	esac
	exit 0
fi

lock=""
mapfile -t lockFound < <(compgen -G "${REMOTE_LOCK_GLOB}" || true)
for f in "${lockFound[@]}"; do
	if [[ -x "${f}" ]]; then lock="${f}"; break; fi
done
if [[ -z "${lock}" ]]; then
	fEcho_Clean "  SKIP: Every box, since there is no host lock script (${REMOTE_LOCK_GLOB})"
	exit 0
fi
## The lock reads settings from variables named after its file, and hands out only its Windows
## list for 'any' and 'all', so the Mac and Unix boxes go in a second list. Asked as a plain
## process, not a session, so a miss doesn't hold its place in line.
lockPrefix="${lock##*/}"; lockPrefix="${lockPrefix%%_*}"; lockVar="${lockPrefix^^}"
declare -a winNames=()
for spec in "${REMOTE_WINDOWS_HOSTS[@]}"; do winNames+=("$(fLockName "${spec}")"); done
lockWin="${winNames[*]}"
lockOther=" $(env "${lockVar}_WINDOWS_HOSTS=${lockWin}" "${lock}" hosts 2>/dev/null || true) "
for name in "${winNames[@]}"; do lockOther="${lockOther// ${name} / }"; done
for spec in "${REMOTE_MAC_HOSTS[@]}" "${REMOTE_UNIX_HOSTS[@]}"; do
	name="$(fLockName "${spec}")"
	[[ "${lockOther}" == *" ${name} "* ]] || lockOther+="${name} "
done
read -r lockOther <<< "${lockOther}"
## The lock, or the VM state helper, run with the lock's settings and as a plain process.
fLockEnv(){ env -u "${lockVar}_CODE_SESSION_ID" -u "${lockVar}_PID" "${lockVar}_WINDOWS_HOSTS=${lockWin}" "${lockVar}_OTHER_HOSTS=${lockOther}" "$@" ;}

fSafeRm_Init || exit 1; safeTmp="$(fSafeRm_Tmp)" || exit 1
work="$(mktemp -d "${safeTmp}/gitsby-remote.XXXXXX")"
trap 'fSafeRm "${work:?}" >/dev/null' EXIT

## The helper's state for each box that is a VM here, which it wakes under the lock and puts back
## after. A box missing from this is not a VM, or is one in a state the helper won't touch.
vmState="${lock%/*}/${lockPrefix}_vm-state.bash"
declare -A vmGuest=()
if [[ -x "${vmState}" ]]; then
	declare -a allNames=()
	for spec in "${REMOTE_MAC_HOSTS[@]}" "${REMOTE_UNIX_HOSTS[@]}" "${REMOTE_WINDOWS_HOSTS[@]}"; do allNames+=("$(fLockName "${spec}")"); done
	while read -r name _ st _; do
		case "${st}" in running|paused|off|saved) vmGuest["${name}"]="${st}" ;; esac
	done < <(fLockEnv "${vmState}" status "${allNames[@]}" 2>/dev/null || true)
else
	fEcho_Clean "  note: no VM state helper (${vmState}), so a VM that is off or paused is skipped"
	vmState=""
fi

## Sets candidate to the lock name of the entry $1 and the ssh names to try under the lock, or
## to nothing once the box is skipped. A VM may be asleep, so only a box that isn't one is
## looked for now.
fCandidate(){
	local lockName="" name=""
	lockName="$(fLockName "$1")"; candidate=""
	if [[ -n "${vmGuest[${lockName}]:-}" ]]; then candidate="${lockName} $(fSshNames "$1")"; return 0; fi
	name="$(fReachable "$1")"
	if [[ -n "${name}" ]]; then candidate="${lockName} ${name}"; return 0; fi
	fEcho_Clean "  SKIP: ${lockName}, not reachable over ssh (tried $(fSshNames "$1"))"
	fResult "${lockName}" skip
}
## True for a box --host named, or for every box without it.
fAsked(){ ((${#hostOnly[@]} == 0)) || [[ -n "${hostOnly[$1]:-}" ]] ;}
if ((${#hostNames[@]})); then fEcho_Clean "  note: only the boxes --host names: ${hostNames[*]}"; fi
declare -a macRun=() unixRun=() winRun=()
declare -A unixTargets=()
candidate=""
for spec in "${REMOTE_MAC_HOSTS[@]}"; do
	fAsked "$(fLockName "${spec}")" || continue
	fCandidate "${spec}"; [[ -z "${candidate}" ]] || macRun+=("${candidate}")
done
for spec in "${REMOTE_UNIX_HOSTS[@]}"; do
	fAsked "$(fLockName "${spec}")" || continue
	fCandidate "${spec}"; [[ -n "${candidate}" ]] || continue
	unixRun+=("${candidate}")
	unixTargets["${REMOTE_UNIX_TARGETS[$(fLockName "${spec}")]}"]=1
done
for spec in "${REMOTE_WINDOWS_HOSTS[@]}"; do
	fAsked "$(fLockName "${spec}")" || continue
	fCandidate "${spec}"; [[ -z "${candidate}" ]] || winRun+=("${candidate}")
done

## Built before any box is taken, so none is held while this compiles.
if ((${#macRun[@]})); then
	mkdir -p "${work}/mac/tree/${GO_MODULE_DIR}"
	fBuildTests darwin "${REMOTE_MAC_GOARCH}" "${work}/mac/tree/${GO_MODULE_DIR}/${EXE_NAME}-test" \
		|| { fEcho_Clean "  FAIL: The Go tests do not build for darwin/${REMOTE_MAC_GOARCH}"; exit 1; }
	if [[ -n "${macBin}" ]]; then
		cp -f -- "${macBin}" "${work}/mac/tree/${GO_MODULE_DIR}/${EXE_NAME}"
		chmod +x "${work}/mac/tree/${GO_MODULE_DIR}/${EXE_NAME}"
		: > "${work}/mac-has-bin"
	fi
fi
for target in "${!unixTargets[@]}"; do
	tag="$(fTag "${target}")"
	mkdir -p "${work}/unix-${tag}/tree/${GO_MODULE_DIR}"
	fBuildTests "${target%%/*}" "${target##*/}" "${work}/unix-${tag}/tree/${GO_MODULE_DIR}/${EXE_NAME}-test" \
		|| { fEcho_Clean "  FAIL: The Go tests do not build for ${target}"; exit 1; }
	if [[ -n "${unixBin[${target}]:-}" ]]; then
		cp -f -- "${unixBin[${target}]}" "${work}/unix-${tag}/tree/${GO_MODULE_DIR}/${EXE_NAME}"
		chmod +x "${work}/unix-${tag}/tree/${GO_MODULE_DIR}/${EXE_NAME}"
		: > "${work}/has-bin-${tag}"
	fi
done
if ((${#macRun[@]} + ${#unixRun[@]})); then
	## The tree as it stands, tracked files and new ones not ignored, which is what the
	## pipeline tests here. Then the git dir. In a linked worktree that is the main one's, with
	## this worktree's HEAD and index laid over it. The pre-push gate's snapshot is a whole
	## second tree, and nothing on the boxes uses it. Each box's builds go on a copy of that.
	(cd "${root}" && git ls-files -z -co --exclude-standard) | fExisting > "${work}/tree.files"
	tar -cf "${work}/tree.tar" -C "${root}" --null -T "${work}/tree.files" --transform 's,^,tree/,S'
	gitDir="$(cd "${root}" && cd "$(git rev-parse --git-dir)" && pwd -P)"
	gitCommon="$(cd "${root}" && cd "$(git rev-parse --git-common-dir)" && pwd -P)"
	tar -rf "${work}/tree.tar" -C "${gitCommon}" --exclude='./gitsby-gate*' --exclude=./worktrees --transform 's,^\.,tree/.git,S' .
	if [[ "${gitDir}" != "${gitCommon}" ]]; then
		mkdir -p "${work}/linked/tree/.git"
		cp -f -- "${gitDir}/HEAD" "${gitDir}/index" "${work}/linked/tree/.git/"
		tar -rf "${work}/tree.tar" -C "${work}/linked" tree/.git
	fi
	if ((${#macRun[@]})); then
		cp -f -- "${work}/tree.tar" "${work}/mac.tar"
		tar -rf "${work}/mac.tar" -C "${work}/mac" "tree/${GO_MODULE_DIR}"
	fi
	for target in "${!unixTargets[@]}"; do
		tag="$(fTag "${target}")"
		cp -f -- "${work}/tree.tar" "${work}/unix-${tag}.tar"
		tar -rf "${work}/unix-${tag}.tar" -C "${work}/unix-${tag}" "tree/${GO_MODULE_DIR}"
	done
	rm -f -- "${work:?}/tree.tar"
	## The Windows tests a Unix box runs under Wine go in the copy of the tree it gets.
	declare -A wineIn=()
	for entry in "${unixRun[@]}"; do
		wineTarget="${REMOTE_UNIX_WINE[${entry% *}]:-}"
		if [[ -z "${wineTarget}" ]]; then continue; fi
		wineExe="${EXE_NAME}-test-$(fTag "${wineTarget}").exe"
		if [[ ! -f "${work}/wine/tree/${GO_MODULE_DIR}/${wineExe}" ]]; then
			mkdir -p "${work}/wine/tree/${GO_MODULE_DIR}"
			fBuildTests windows "${wineTarget##*/}" "${work}/wine/tree/${GO_MODULE_DIR}/${wineExe}" \
				|| { fEcho_Clean "  FAIL: The Go tests do not build for ${wineTarget}"; exit 1; }
		fi
		tag="$(fTag "${REMOTE_UNIX_TARGETS[${entry% *}]}")"
		if [[ -z "${wineIn[${tag} ${wineExe}]:-}" ]]; then
			tar -rf "${work}/unix-${tag}.tar" -C "${work}/wine" "tree/${GO_MODULE_DIR}/${wineExe}"
			wineIn["${tag} ${wineExe}"]=1
		fi
	done
fi
if ((${#winRun[@]})); then
	mkdir -p "${work}/win/${GO_MODULE_DIR}"
	fBuildTests windows amd64 "${work}/win/${GO_MODULE_DIR}/${EXE_NAME}-test.exe" \
		|| { fEcho_Clean "  FAIL: The Go tests do not build for windows/amd64"; exit 1; }
	## Some tests read the module's own source and testdata from where they run.
	(cd "${root}" && git ls-files -z -co --exclude-standard -- "${GO_MODULE_DIR}") | fExisting > "${work}/win.files"
	tar -cf "${work}/win.tar" -C "${root}" --null -T "${work}/win.files"
	tar -rf "${work}/win.tar" -C "${work}/win" "${GO_MODULE_DIR}/${EXE_NAME}-test.exe"
fi

## Runs the kind $1 on the box $2, reached by one of the ssh names $3, under the lock, and prints
## why when the lock would not have it. True when the box ran, whatever the result. Every box goes
## through the VM state helper's wrap where there is one, which takes the lock the same way and
## leaves a box that isn't a VM alone.
exec {errFd}>&2
fUnderLock(){
	local kind="$1" lockName="$2" rc=0 errFile="${work}/lock-$2.err" why="" vm="${vmGuest[$2]:-}"
	local -a heldCmd=("${here}/${BASH_SOURCE[0]##*/}" --held "${kind}" "${lockName}" "$3")
	REMOTE_TESTS_WORK="${work}" REMOTE_TESTS_ERR_FD="${errFd}" \
		fLockEnv "${vmState:-${lock}}" wrap "${lockName}" --wait 0 --why "gitsby: ${kind} tests" -- "${heldCmd[@]}" 2>"${errFile}" || rc=$?
	if [[ -e "${work}/started-${lockName}" ]]; then
		[[ -e "${work}/result-${lockName}" ]] || { fEcho_Clean "  FAIL: ${lockName}, the run ended early (exit ${rc})"; fResult "${lockName}" fail; }
		## The run's own result stands. A VM that would not go back is the helper's to retry.
		if ((rc)) && [[ -n "${vm}" ]]; then fEcho_Clean "  WARNING: ${lockName} was ${vm}, and may not be put back (exit ${rc}): $(tail -n 1 "${errFile}")"; fi
		[[ "$(< "${work}/result-${lockName}")" != lost ]]
		return
	fi
	case "${rc}" in
		3)  why="$(sed -n 's/^still queued: .* is held by /held by /p' "${errFile}" | sed -n 1p)"
		    fEcho_Clean "  SKIP: ${lockName}, ${why:-taken by another session}" ;;
		75) fEcho_Clean "  SKIP: ${lockName}, the lock's state is busy" ;;
		*)  if [[ -n "${vm}" ]]; then fEcho_Clean "  SKIP: ${lockName}, the VM was ${vm} and did not come up (exit ${rc}): $(tail -n 1 "${errFile}")"
		    else fEcho_Clean "  SKIP: ${lockName}, the lock would not take it (exit ${rc}): $(head -n 1 "${errFile}")"; fi ;;
	esac
	fResult "${lockName}" skip
	return 1
}

## Windows first: vm925w's SPICE port is fixed at 5999, and a VM started ahead of it may hold that.
for entry in "${winRun[@]}"; do
	if fUnderLock windows "${entry% *}" "${entry#* }"; then break; fi
done
for entry in "${macRun[@]}"; do fUnderLock mac "${entry% *}" "${entry#* }" || true; done
for entry in "${unixRun[@]}"; do fUnderLock unix "${entry% *}" "${entry#* }" || true; done
exec {errFd}>&-

shopt -s nullglob
failed=(); passed=(); skipped=()
for f in "${work}"/result-*; do
	case "$(< "${f}")" in
		pass)      passed+=("${f##*/result-}") ;;
		fail)      failed+=("${f##*/result-}") ;;
		skip|lost) skipped+=("${f##*/result-}") ;;
	esac
done
shopt -u nullglob
summary="  passed on: ${passed[*]:-none}"
if ((${#failed[@]})); then summary+="; failed on: ${failed[*]}"; fi
if ((${#skipped[@]})); then summary+="; SKIP: ${skipped[*]}"; fi
fEcho_Clean "${summary}"
if ((${#failed[@]})); then exit 1; fi


##	History:
##		- 2026-10-04 JC: Created. The Go tests on a Mac and a Windows box, and test.bash on the Mac against the universal build, each box taken through the host lock and skipped when it is off or taken.
##		- 2026-10-04 JC: The same run as the Mac's on other Unix boxes, FreeBSD amd64 and Linux arm64 to start, each as its test user. test.bash there only where the box has the tools for it.
##		- 2026-10-04 JC: Every expansion braced, and shellcheck enforces it.
##		- 2026-10-05 JC: A Unix box can also run the Go tests for a Windows target under Wine. The Linux arm64 box runs the windows/arm64 ones.
##		- 2026-10-19 JC: The test builds pin GOAMD64=v1, like the release.
##		- 2026-10-25 JC: The test builds use the image's Go when cicd.bash hands it the image.
##		- 2026-10-25 JC: A VM goes through the VM state helper, so one that is paused or off runs and is put back after. Each Mac and Unix box keeps its copy of the tree under its temp root, a Mac checks for the tools the suite needs too, and a skipped box says SKIP and is named in the summary.
##		- 2026-10-25 JC: Each Mac and Unix box runs its Go tests and test.bash on its own core budget, at low priority, and so does this script.
##		- 2026-10-25 JC: Every box goes through the VM state helper's wrap where there is one. The Windows box runs first, on half its cores and at BelowNormal, and a failed test that exits 0 still fails it.
##		- 2026-10-26 JC: The Windows box hands back its Go tests' exit code, which start dropped there.
##		- 2026-11-06 JC: The lock's queue note takes its first line through sed, not head.
##		- 2026-11-06 JC: Its own scratch folder goes through fSafeRm. The commands on the boxes are unchanged.
##		- 2026-11-06 JC: The old trees on the Mac and Unix boxes, and the Windows box's folder, go through a copy of the guard on the box: safe-rm.sh and safe-rm.ps1, sent with the command. The marker and made checks stay.
##		- 2026-11-07 JC: Errors go through fUsage, and the Windows note has vm925w's port as it is now.
##		- 2026-11-24 JC: Every Go test run takes -test.timeout from REMOTE_GO_TEST_TIMEOUT, and the Wine limit is 300 s above it.
##		- 2026-11-24 JC: The run under Wine takes its own limit, REMOTE_GO_TEST_TIMEOUT_WINE.
##		- 2026-11-24 JC: SKIP and FAIL lines start with a capital after their label.
##		- 2026-12-05 JC: --host runs only the boxes it names, so a box skipped as held can be run again alone.
