#!/usr/bin/env bash

#  shellcheck enable=require-variable-braces  ## Every expansion braced: "${var}", not "$var".

##	Purpose:
##		- Reads the run of HOSTED_WORKFLOW, the macOS workflow, that GitHub made for HEAD's commit,
##		  and fails unless every job in it ended in success. cicd.bash runs it after stage 7 under
##		  --backlog-run-full and --merge-gate, and --no-remote skips it.
##		- Cancelled, skipped, timed out, failed, never given a runner, and no run at all all fail,
##		  naming the job and the reason GitHub gave for it, such as "not acquired by Runner".
##		- With no run for HEAD's commit, it starts one by workflow_dispatch on the branch, when
##		  origin's head of that branch is HEAD. Otherwise it fails and says to push first.
##		- A run that hasn't ended is waited for, up to the workflow's own timeout-minutes plus
##		  HOSTED_QUEUE_MINUTES, looking every HOSTED_POLL_SECONDS.
##		- GitHub is asked through HOSTED_GH, which is gitsby raw gh, so the folder's account answers.
##	Syntax:
##		cicd/utility/hosted-run.bash [--poll SECONDS] [--wait SECONDS]
##		  --poll S  seconds between looks at a run that hasn't ended, in place of HOSTED_POLL_SECONDS
##		  --wait S  seconds to wait for it in all, in place of the workflow's timeout plus the queue time
##	Exit: 0 every job passed; 1 one didn't, there was no run and none could start, or it didn't
##	      end in time; 2 bad usage.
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

fEcho_Clean(){ printf '%s\n' "$*"; }
fDie(){ printf '%s\n' "FAILED: $*" >&2; exit 1; }
fUsage(){ printf '%s\n' "$*" >&2; exit 2; }

poll="${HOSTED_POLL_SECONDS}"; waitFor=""
while (($#)); do case "$1" in
	--poll) [[ "${2:-}" =~ ^[0-9]+(\.[0-9]+)?$ ]] || fUsage "--poll needs a number of seconds"; poll="$2"; shift 2 ;;
	--wait) [[ "${2:-}" =~ ^[0-9]+$ ]] || fUsage "--wait needs a whole number of seconds"; waitFor="$2"; shift 2 ;;
	-h|--help) sed -n '/^##	Purpose:/,/^##	History:/p' "${BASH_SOURCE[0]}" | sed '$d; s/^##	\{0,1\}//'; exit 0 ;;
	*) fUsage "Unknown option: ${1} (try --help)" ;;
esac; done

cd "${root}"
wf="${HOSTED_WORKFLOW##*/}"
[[ -f "${HOSTED_WORKFLOW}" ]] || fDie "No workflow at ${HOSTED_WORKFLOW}"
command -v "${HOSTED_GH[0]}" >/dev/null || fDie "No ${HOSTED_GH[0]} on PATH, so the run of ${wf} can't be read"
command -v python3 >/dev/null || fDie "No python3 on PATH, so GitHub's answers can't be read"
## The longest job limit the workflow sets, or GitHub's default of 6 hours, plus the queue.
if [[ -z "${waitFor}" ]]; then
	limit="$(sed -nE 's/^[[:space:]]*timeout-minutes:[[:space:]]*([0-9]+).*/\1/p' "${HOSTED_WORKFLOW}" | sort -n | tail -n 1)"
	waitFor=$(( (${limit:-360} + HOSTED_QUEUE_MINUTES) * 60 ))
fi
sha="$(git rev-parse HEAD)"; short="${sha:0:9}"

## gh's JSON, as lines of fields split by \x1f, since a tab is whitespace to read and two in a row lose the empty field between them. pick: the newest run. run: the run, then one line per job. notes: an annotation list's messages on one line.
fJson(){ python3 -I -c '
import json, sys
mode, d = sys.argv[1], json.load(sys.stdin)
def one(s): return " ".join(str(s or "").split())
def row(*f): print("\x1f".join(one(x) for x in f))
if mode == "pick" and d:
    r = sorted(d, key=lambda r: r.get("createdAt") or "")[-1]
    row(r.get("databaseId"), r.get("status"), r.get("conclusion"), r.get("url"))
elif mode == "run":
    row(d.get("status"), d.get("conclusion"), d.get("url"))
    for j in d.get("jobs") or []: row(j.get("databaseId"), j.get("status"), j.get("conclusion"), j.get("name"))
elif mode == "notes":
    print("; ".join(m for m in (one(a.get("message")) for a in d) if m))
' "$1" ;}
fGh(){ "${HOSTED_GH[@]}" "$@" ;}
## The newest run for HEAD's commit, as id, status, conclusion and url, or nothing.
fFindRun(){ local out=""
	out="$(fGh run list --workflow "${wf}" --commit "${sha}" --limit 20 --json databaseId,status,conclusion,createdAt,url)" || fDie "Couldn't ask GitHub for the runs of ${wf}"
	fJson pick <<< "${out}" || fDie "Couldn't read GitHub's list of the runs of ${wf}"
}
## The branch to start a run on: origin's branch of this name when its head is HEAD, else any of origin's branches at HEAD, which is how a detached HEAD, such as the pre-push hook's, finds one.
fPushedBranch(){ local heads="" here=""
	heads="$(git ls-remote --heads origin)" || fDie "Couldn't read origin's branches"
	here="$(git symbolic-ref --short -q HEAD || true)"
	if [[ -n "${here}" ]] && grep -qxF -- "${sha}	refs/heads/${here}" <<< "${heads}"; then echo "${here}"; return 0; fi
	awk -v s="${sha}" '$1 == s { sub(/^refs\/heads\//, "", $2); print $2; exit }' <<< "${heads}"
}

run="$(fFindRun)"
if [[ -z "${run}" ]]; then
	branch="$(fPushedBranch)"
	[[ -n "${branch}" ]] || fDie "No run of ${wf} for HEAD (${short}), and no branch on origin is at it, so none can start. Push HEAD first."
	fGh workflow run "${wf}" --ref "${branch}" >/dev/null || fDie "Couldn't start ${wf} on ${branch}"
	fEcho_Clean "Started ${wf} on ${branch} for ${short}"
	## It takes GitHub a few seconds to list it.
	until="$((SECONDS + 120))"
	while :; do
		run="$(fFindRun)"
		[[ -z "${run}" ]] || break
		((SECONDS < until)) || fDie "Started ${wf} on ${branch}, but GitHub listed no run for ${short} within 2 minutes"
		sleep "${poll}"
	done
fi
IFS=$'\x1f' read -r id status conclusion url <<< "${run}"

## Until it ends. A run for the same commit made after it, such as a push landing beside a dispatch, cancels it through the workflow's concurrency group, so the newest one is followed.
deadline="$((SECONDS + waitFor))"; said=""
while :; do
	view="$(fGh run view "${id}" --json status,conclusion,url,jobs)" || fDie "Couldn't read run ${id} of ${wf}"
	out="$(fJson run <<< "${view}")" || fDie "Couldn't read GitHub's answer for run ${id} of ${wf}"
	mapfile -t lines <<< "${out}"
	IFS=$'\x1f' read -r status conclusion url <<< "${lines[0]}"
	if [[ "${status}" == completed ]]; then
		newest="$(fFindRun)"
		[[ -n "${newest}" && "${newest%%$'\x1f'*}" != "${id}" ]] || break
		id="${newest%%$'\x1f'*}"; said=""
		fEcho_Clean "Run ${url} ended ${conclusion:-with no conclusion}, and a newer one for ${short} follows it"
		continue
	fi
	((SECONDS < deadline)) || fDie "Run ${url} of ${wf} is still ${status:-in an unknown state} after $((waitFor / 60)) minutes"
	[[ -n "${said}" ]] || { fEcho_Clean "Waiting for ${url} (${status:-unknown})"; said=1; }
	sleep "${poll}"
done

fEcho_Clean "Run ${url} of ${wf} for ${short}: ${conclusion:-no conclusion}"
bad=""; nBad=0; jobs=0
for line in "${lines[@]:1}"; do
	[[ -n "${line}" ]] || continue
	IFS=$'\x1f' read -r jid jstatus jconc jname <<< "${line}"
	jobs=$((jobs + 1)); state="${jconc:-${jstatus:-unknown}}"
	if [[ "${state}" == success ]]; then fEcho_Clean "  ${jname}: success"; continue; fi
	why="$(fGh api "repos/{owner}/{repo}/check-runs/${jid}/annotations" 2>/dev/null | fJson notes 2>/dev/null || true)"
	fEcho_Clean "  ${jname}: ${state}${why:+ (${why})}"
	nBad=$((nBad + 1)); bad+="${bad:+; }${jname} ${state}${why:+ (${why})}"
done
((jobs)) || fDie "Run ${url} of ${wf} ended ${conclusion:-with no conclusion} and has no jobs"
((nBad)) || [[ "${conclusion}" != success ]] || exit 0
((nBad)) || fDie "Run ${url} of ${wf} ended ${conclusion:-with no conclusion}, though its jobs passed"
fDie "${nBad} of ${jobs} job(s) of ${wf} didn't pass for ${short}: ${bad}. ${url}"

##	History:
##		- 2026-11-30 JC: Created. The full run and the merge gate read the hosted macOS run for HEAD's commit and fail unless every job passed, starting one when HEAD is pushed and none exists.
