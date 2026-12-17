#!/usr/bin/env bash

#  shellcheck disable=1091  ## 'source is valid here, but shellcheck doesn't know the path to it.'
#  shellcheck enable=require-variable-braces  ## Every expansion braced: "${var}", not "$var".

##	Purpose:
##		- Cuts a release end to end, so the steps that have been forgotten by hand
##		  cannot be. 'gitsby release' already does the git half well; this is
##		  everything around it.
##		- Three phases, so a failure never leaves a half-cut release:
##		   1. Prepare and verify. Runs the pipeline and cross-builds every release
##		      binary. Changes nothing outside the working tree, and nothing here
##		      needs undoing if it stops.
##		   2. Merge. Writes the version, merges it through a PR, and calls
##		      'gitsby release'. The only phase that pushes.
##		   3. Publish and prove. Creates the GitHub release, uploads the binaries
##		      built in phase 1 and their checksums, then fetches one back and runs
##		      it - the result as a user would meet it.
##	Syntax:
##		cicd/release.bash [VERSION] [options]
##		  VERSION          e.g. v2.1.0. Omitted, the changelog's vNEXT heading and
##		                   'gitsby release' decide between them.
##		  -n, --dry-run    Say what each phase would do, change nothing. Use this.
##		  -y, --yes        Don't ask before phase 2.
##		  -q, --quiet      -y, and the pipeline run in phase 1 runs quiet too.
##		  --publish        Phase 3 only, for a VERSION already tagged and pushed. For
##		                   when phase 2 got the tag out by hand after a stop.
##		  -h, --help       This.
##	Notes:
##		- Refuses unless the tree is clean, and you are on the branch 'gitsby release'
##		  cuts from - dev, where the repo has one - level with origin's, fetched first.
##		- What the pipeline tests is what gets tagged. The run stops before phase 2 if
##		  the pipeline left the tree changed or origin's branch moved meanwhile, and
##		  before each later step if that branch takes in anything but the version PR.
##		- The version lives in the tag and nowhere else. The binary has it
##		  because the release build injects it, so there is no in-source version
##		  to bump and nothing that can disagree with the tag.
##		- Guards that have caught real mistakes: the harnesses must have a
##		  history-footer entry newer than the last release tag, and the changelog
##		  must have a real vNEXT section rather than the decoy template heading.
##		- Both builds use the Go in the pipeline's image where docker works, and
##		  this box's Go, with a warning, where it doesn't.
##		- A version with a suffix - v3.0.0-beta.1 or v3.0.0.rc1 - publishes as a pre-release.
##		  The installers take one by default only while no full release publishes a
##		  gitsby binary; past that, a pre-release is asked for with --tag.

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
source "${here}/config.bash"      ## RELEASE_TARGETS, GO_MODULE_DIR, EXE_NAME
source "${here}/utility/include/image-go.bash"    ## fImageGo, fImageRecipe, fImageBuild: the builds in the pipeline's image
# shellcheck source=/dev/null
source "${here}/utility/include/safe-rm.bash"     ## fSafeRm, every recursive removal here
fSafeRm_Init || exit 1; safeTmp="$(fSafeRm_Tmp)" || exit 1
fLowPriority
cd "${root}"
## Set below once the image is there. One left in the caller's environment would say otherwise.
unset GITSBY_CICD_IMAGE GITSBY_CICD_RUN GITSBY_CICD_KEEP_TEMP
runName="release-$(date +%Y%m%d-%H%M%S)"; containerImage=""

fUsage(){ printf '%s\n' "$*" >&2; exit 2; }
version=""; dryRun=0; assumeYes=0; quiet=0; publishOnly=0
while (($#)); do case "$1" in
	-n|--dry-run) dryRun=1; shift ;;
	-y|--yes)     assumeYes=1; shift ;;
	-q|--quiet)   quiet=1; assumeYes=1; shift ;;
	--publish)    publishOnly=1; shift ;;
	-h|--help)    sed -n '/^##	Purpose:/,/^##	History:/p' "${BASH_SOURCE[0]}" | sed '$d; s/^##	\{0,1\}//'; exit 0 ;;
	-*)           fUsage "unknown option: $1 (try --help)" ;;
	*)            version="$1"; shift ;;
esac; done

fEcho_Clean(){ printf '%s\n' "$*"; }
fEcho(){       fEcho_Clean "[ $* ]"; }
fDie(){        fEcho_Clean "FAILED: $*" >&2; exit 1; }
fWould(){      ((dryRun)) && { fEcho_Clean "   would: $*"; return 0; }; return 1; }

## The release builds come from the pipeline's image where docker works, so the published bytes
## are built by the same Go as the checks, and anyone with docker can build them again. The upload
## and the proof against the published assets stay on this box. A dry run builds no image.
fpPickGo(){
	if [[ "${CICD_CONTAINER:-0}" != 1 ]]; then fEcho_Clean "the release builds use this box's Go, since CICD_CONTAINER is off"; return 0; fi
	fWould "build the release with the pipeline image's Go, where docker works" && return 0
	if ! docker info >/dev/null 2>&1; then fEcho_Clean "WARNING: docker isn't usable here, so the release builds use this box's Go"; return 0; fi
	fImageRecipe
	fImageBuild "${runName}"
	export GITSBY_CICD_IMAGE="${containerImage}" GITSBY_CICD_RUN="${runName}"
	fEcho_Clean "the release builds use the Go in ${containerImage}"
}

## The image's builds left running by a stop, found by the run's label.
fpImageDone(){
	local id
	[[ -n "${GITSBY_CICD_RUN:-}" ]] || return 0
	for id in $(docker ps -aq --filter "label=dev.run=${GITSBY_CICD_RUN}" 2>/dev/null || true); do
		docker stop "${id}" >/dev/null 2>&1 || true
		docker rm "${id}" >/dev/null 2>&1 || true
	done
}

## Cross-build every release target into ${assets} and checksum them: in phase 1 as a compile
## gate, and in phase 3 from the tag for the uploaded bytes, since the build number comes from the
## commit's date. <src> is the tree to build. darwin/universal joins amd64 then arm64, adding no
## stamp.
fpCrossBuild(){
	local epoch="$1" src="$2" t asset arch part
	local -a arches parts
	crossBuildFailed=""
	for t in "${RELEASE_TARGETS[@]}"; do
		asset="$(fpAssetName "${t%%/*}" "${t##*/}")"
		## Hashed under this name, and GitHub renames anything outside this set on upload.
		[[ "${asset}" =~ ^[A-Za-z0-9._-]+$ ]] || { crossBuildFailed="${t} (GitHub would rename ${asset})"; return 1 ;}
		arches=("${t##*/}"); [[ "${t}" == darwin/universal ]] && arches=(amd64 arm64)
		parts=()
		for arch in "${arches[@]}"; do
			part="${assets}/${asset}"; ((${#arches[@]} == 1)) || part="${assets}/${asset}-${arch}"
			fImageGo "${src}/${GO_MODULE_DIR}" "${assets}" CGO_ENABLED=0 GOAMD64=v1 GOTOOLCHAIN="${GO_RELEASE_TOOLCHAIN}" GOOS="${t%%/*}" GOARCH="${arch}" \
				build "${GO_BUILD_FLAGS[@]}" -p "${BUILD_JOBS}" \
				-ldflags "${GO_LDFLAGS_COMMON} -X main.version=${version#v} -X main.buildEpoch=${epoch}" \
				-o "${part}" . \
				|| { crossBuildFailed="${t%%/*}/${arch}"; return 1 ;}
			parts+=("${part}")
		done
		if ((${#parts[@]} > 1)); then
			"${here}/utility/macho-universal.bash" "${assets}/${asset}" "${parts[@]}" || { crossBuildFailed="${t}"; return 1 ;}
			## Executable like the go build output, or a cut on a Mac reads no build line from it.
			chmod +x "${assets}/${asset}"
			rm -f -- "${parts[@]}"
		fi
	done
	( cd "${assets}" && "${here}/utility/gen-checksums.bash" > SHA256SUMS )
}

## A candidate: a release version with anything past X.Y.Z, after a '-' or a '.', as nextVersion
## in src-go/release.go reads it. Testing for a dash alone published v3.0.0.rc1 as a full release.
## Leaves the three numbers in BASH_REMATCH 1 to 3.
fpIsCandidate(){ fIsReleaseVersion "$1" && [[ -n "${BASH_REMATCH[4]}" ]] ;}

## What a target is published as. The Mac build runs on both CPUs, so every Mac asks for it.
fpAssetName(){
	local goos="$1" goarch="$2"
	[[ "${goos}" == darwin ]] && goarch="universal"
	if [[ "${goos}" == windows ]]; then echo "${EXE_NAME}-${goos}-${goarch}.exe"; else echo "${EXE_NAME}-${goos}-${goarch}"; fi
}

## Phase 3's proof: one published asset fetched and checked against SHA256SUMS, and run with $2
## set. Reads ${base}. Retried, since GitHub serves the assets a little after the tag, as on
## v2.1.0. --version is read whole, since grep -q under pipefail fails the write.
fpProve(){
	local asset="$1" run="$2" attempt dir out ok=0
	for attempt in 1 2 3; do
		((attempt > 1)) && { fEcho_Clean "not downloadable yet; giving GitHub a moment to serve the assets (attempt ${attempt}) ..."; sleep 20; }
		dir="$(mktemp -d "${safeTmp}/gitsby-prove.XXXXXX")"
		if curl -fsSL -o "${dir}/${asset}" "${base}/${asset}" \
			&& curl -fsSL -o "${dir}/SHA256SUMS" "${base}/SHA256SUMS" \
			&& ( cd "${dir}" && grep -F " ${asset}" SHA256SUMS | sha256sum --check --status ) \
			&& { ((! run)) || { chmod +x "${dir}/${asset}" \
				&& out="$("${dir}/${asset}" --version 2>/dev/null)" \
				&& [[ "${out}" == *"v${version#v}"* ]] ;} ;}; then
			ok=1
		fi
		fSafeRm "${dir:?}" >/dev/null
		((ok)) && break
	done
	((ok))
}

## The build this release publishes, and the tool this script drives git and gh with. The
## pipeline in phase 1 rebuilds it; it has to exist before that, since phase 1 uses it too.
gitsby="${root}/${GO_MODULE_DIR}/${EXE_NAME}"; [[ -x "${gitsby}" ]] || gitsby="${gitsby}.exe"
changelog="${root}/changelog.md"
ghRepo="yottacore/gitsby"

## changelog.md opens with a commented-out template shaped like real headings, which caused 3
## bugs. Its heading is TEMPLATE_vNEXT, and reading starts past the '-->'.
fpChangelogStart(){
	## First line of the real changelog, right past the commented-out template.
	## awk rather than grep piped into head - a pipe would leave pipefail at the mercy of SIGPIPE.
	local -i end=0
	end="$(awk '/^-->/{print NR; exit}' "${changelog}")"
	echo $((end + 1))
:;}

fpChangelogVnext(){
	## Line the real '## vNEXT' heading sits on, or nothing at all.
	local -i start; start="$(fpChangelogStart)"
	awk -v start="${start}" 'NR>=start && /^## vNEXT/{print NR; exit}' "${changelog}"
:;}

## The branch 'gitsby release' tags, and the one it merges into it: dev where the repo has one,
## else the same branch. Found the way gitsby finds them.
fpDefaultBranch(){
	local name
	## The full ref, as branch.go's originHead reads it. --short gives remotes/origin/main once a tag
	## named origin/main is there too.
	name="$(git symbolic-ref -q refs/remotes/origin/HEAD 2>/dev/null || true)"
	if [[ "${name}" == refs/remotes/origin/?* ]]; then echo "${name#refs/remotes/origin/}"; return 0; fi
	for name in main master trunk; do
		if git show-ref -q --verify "refs/heads/${name}"; then echo "${name}"; return 0; fi
	done
	fpCurrentBranch
}
## rev-parse --abbrev-ref says heads/dev when a tag is named dev too. HEAD when detached.
fpCurrentBranch(){ local name; name="$(git branch --show-current)"; echo "${name:-HEAD}" ;}
fpReleaseSource(){
	if git show-ref -q --verify refs/heads/dev || git show-ref -q --verify refs/remotes/origin/dev; then echo dev; else fpDefaultBranch; fi
}

## Where HEAD stands against origin's ${relSource}, fetched now: level, behind, ahead, apart,
## gone, or unfetched.
fpOriginState(){
	local at there
	git fetch --quiet origin || { echo unfetched; return 0; }
	there="$(git rev-parse -q --verify "refs/remotes/origin/${relSource}^{commit}")" || { echo gone; return 0; }
	at="$(git rev-parse HEAD)"
	if [[ "${at}" == "${there}" ]]; then echo level
	elif git merge-base --is-ancestor "${at}" "${there}"; then echo behind
	elif git merge-base --is-ancestor "${there}" "${at}"; then echo ahead
	else echo apart; fi
}

## The downloads table for the release body, from the files in ${assets}: a row per OS, a column
## per CPU, each cell a link to that file on the release. The Mac file runs on either CPU, so it
## is linked under both. Checksums and the installers go on one line below it.
fpDownloadsTable(){
	local dl="https://github.com/${ghRepo}/releases/download/${version}" raw="https://raw.githubusercontent.com/${ghRepo}/${version}"
	local f name stem os cpu cell line extra=""
	local -A link=() osSeen=() cpuSeen=()
	local -a oses=() cpus=() cells=() width=()
	local -i i c cols
	for f in "${assets}"/*; do
		name="${f##*/}"; [[ "${name}" == "${EXE_NAME}"-*-* ]] || continue
		stem="${name#"${EXE_NAME}-"}"; stem="${stem%.exe}"; os="${stem%%-*}"; cpu="${stem#*-}"
		link["${os}/${cpu}"]="[${name}](${dl}/${name})"; osSeen["${os}"]=1
		[[ "${cpu}" == universal ]] || cpuSeen["${cpu}"]=1
	done
	for os in linux darwin windows freebsd; do [[ -z "${osSeen[${os}]:-}" ]] || { oses+=("${os}"); unset "osSeen[${os}]"; }; done
	for cpu in amd64 arm64; do [[ -z "${cpuSeen[${cpu}]:-}" ]] || { cpus+=("${cpu}"); unset "cpuSeen[${cpu}]"; }; done
	## Anything past the usual four OSes and two CPUs goes after them, sorted.
	if ((${#osSeen[@]}));  then mapfile -t -O "${#oses[@]}" oses < <(printf '%s\n' "${!osSeen[@]}"  | LC_ALL=C sort); fi
	if ((${#cpuSeen[@]})); then mapfile -t -O "${#cpus[@]}" cpus < <(printf '%s\n' "${!cpuSeen[@]}" | LC_ALL=C sort); fi
	((${#cpus[@]})) || cpus=(universal)
	((${#oses[@]})) || return 0

	## Every cell in reading order, header and rule row included, so one pass finds the widths.
	cols=$((${#cpus[@]} + 1))
	cells=("OS" "${cpus[@]}")
	for ((c = 0; c < cols; c++)); do cells+=(":---"); done
	for os in "${oses[@]}"; do
		case "${os}" in linux) cells+=("Linux") ;; darwin) cells+=("macOS") ;; windows) cells+=("Windows") ;; freebsd) cells+=("FreeBSD") ;; *) cells+=("${os}") ;; esac
		for cpu in "${cpus[@]}"; do cells+=("${link[${os}/${cpu}]:-${link[${os}/universal]:--}}"); done
	done
	for ((i = 0; i < ${#cells[@]}; i++)); do
		((${#cells[i]} <= ${width[i % cols]:-0})) || width[i % cols]=${#cells[i]}
	done
	echo "### Downloads"
	echo
	## A leading pipe and no trailing one, with every column but the last padded.
	for ((i = 0; i < ${#cells[@]}; i += cols)); do
		line=""
		for ((c = 0; c < cols - 1; c++)); do printf -v cell '| %-*s ' "${width[c]}" "${cells[i + c]}"; line+="${cell}"; done
		echo "${line}| ${cells[i + cols - 1]}"
	done
	[[ ! -f "${assets}/SHA256SUMS" ]] || extra="Checksums: [SHA256SUMS](${dl}/SHA256SUMS)."
	line=""
	for f in install.bash install.ps1; do [[ ! -f "${root}/${f}" ]] || line+="${line:+, }[${f}](${raw}/${f})"; done
	[[ -z "${line}" ]] || extra+="${extra:+ }Installers: ${line}."
	[[ -z "${extra}" ]] || printf '\n%s\n' "${extra}"
:;}

## The downloads table $2 goes at the foot of the section whose heading is on line $1, so the
## changelog in the tag and the release body stay the same text.
fpChangelogAddDownloads(){
	local updated
	updated="$(TABLE="$2" awk -v at="$1" '
		function put() { print ""; print ENVIRON["TABLE"]; done = 1 }
		NR <= at || done   { print; next }
		/^## /             { put(); print ""; print; next }
		/^[[:space:]]*$/   { blanks++; next }
		                   { for (; blanks > 0; blanks--) print ""; print }
		END                { if (!done) put() }' "${changelog}")" || return 1
	printf '%s\n' "${updated}" > "${changelog}"
}

##•••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••
## Phase 1: prepare and verify. Nothing here changes anything outside the working tree, so a
## failure costs nothing and needs no undoing.
##•••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••
echo
fEcho "Phase 1: prepare and verify"

[[ -x "${gitsby}" ]] || fDie "No build at ${GO_MODULE_DIR}/${EXE_NAME} - run cicd/cicd.bash, or 'go build' there."
command -v go >/dev/null 2>&1 || fDie "The go toolchain is needed to build the release assets."
command -v gh >/dev/null 2>&1 || fDie "gh is needed to publish the release."
## The Windows resource is regenerated for the version being cut, so the tool is required here
## rather than probe-gated the way the pipeline has it. Refusing now costs nothing; discovering
## it in phase 2 would leave a pushed bump behind a .exe still claiming the old version.
winres=("${here}/utility/gen-winres.bash"); winresStatus=0
"${winres[@]}" --check -q >/dev/null 2>&1 || winresStatus=$?
## 3 is "no goversioninfo". A stale resource is 1, which is fine here - phase 2 regenerates it.
((winresStatus != 3)) || fDie "goversioninfo is needed to stamp the Windows binaries (see ${winres[0]##*/} --help)."

## The last release, for the guards below. The version itself comes from the tag this cuts, not
## from anything in the tree - there is no longer a string in a source file that can disagree.
## Listed whole and then cut, since a 'head' downstream fails git's write once there are enough tags.
lastTags="$(fReleaseTags)" || fDie "Couldn't list the v* tags."
lastTag="${lastTags%%$'\n'*}"

## The changelog has to have something to release. 'vNEXT' is this project's convention for
## "merged but not cut", and releasing with no such section means the notes would be empty.
## Already retitled when only publishing.
((publishOnly)) || [[ -n "$(fpChangelogVnext)" ]] || fDie "Changelog has no '## vNEXT' section, so there is nothing to release."
## Phase 2 writes the downloads table from the files it built, so one already there is stale.
if ((! publishOnly)) && awk -v at="$(fpChangelogVnext)" 'NR > at && /^## /{exit} NR > at && /^### Downloads[[:space:]]*$/{found = 1; exit} END{exit !found}' "${changelog}"; then
	fDie "The changelog's vNEXT section already has a '### Downloads' heading. Take it out; the release writes that table itself."
fi

## Where the version comes from: the argument, else the same bump 'gitsby release' would choose.
((publishOnly)) && [[ -z "${version}" ]] && fDie "--publish needs the version to publish."
if [[ -z "${version}" ]]; then
	[[ -n "${lastTag}" ]] || fDie "No v* tag to bump from; pass a version explicitly."
	if fpIsCandidate "${lastTag}"; then
		## A candidate promotes to its own plain version rather than bumping past it.
		version="v${BASH_REMATCH[1]}.${BASH_REMATCH[2]}.${BASH_REMATCH[3]}"
	else
		## Only digits reach the arithmetic, and 10# keeps a leading zero from reading as octal.
		[[ "${lastTag}" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || fDie "Can't work out the version after ${lastTag}; pass one explicitly."
		IFS='.' read -r major minor patch <<< "${lastTag#v}"
		version="v${major}.${minor}.$((10#${patch} + 1))"
	fi
	fEcho_Clean "no version given; the next one after ${lastTag} is ${version}"
fi
## The shape 'gitsby release' takes, checked here, since past the pipeline it refuses only after
## the version PR is merged.
if [[ "${version}" != v* ]] || ! fIsReleaseVersion "${version}"; then fDie "'${version}' is not a vX.Y.Z version."; fi
if ((publishOnly)); then
	git rev-parse -q --verify "refs/tags/${version}" >/dev/null || fDie "--publish: there is no tag ${version} here."
	[[ -n "$(git ls-remote --tags origin "refs/tags/${version}" 2>/dev/null || true)" ]] || fDie "--publish: origin has no tag ${version}; push it first."
else
	git rev-parse -q --verify "refs/tags/${version}" >/dev/null && fDie "Tag ${version} already exists."
fi

## A suffixed version is a candidate, and GitHub is told so. The tag decides it, because the tag
## is already the only place a version is written. Once a full release publishes a gitsby binary,
## that flag is what keeps later candidates off the install line in the README.
prerelease=0; fpIsCandidate "${version}" && prerelease=1
if ((prerelease)); then
	fEcho_Clean "${version} has a suffix, so it publishes as a pre-release."
fi

## The history footers are maintained by hand and are missed most rounds, so check rather than
## trust. Every pipeline or installer script that keeps one and has changed since the last
## release; a footer's dates are written 20260819 or 2026-08-19, after ## or the .ps1 files'
## one #. A script with no footer at all is warned about too; a Dockerfile or data file isn't.
if [[ -n "${lastTag}" ]]; then
	tagDate="$(git -c log.showSignature=false log -1 --format=%cd --date=format:%Y%m%d "${lastTag}" 2>/dev/null || echo 0)"
	while IFS= read -r f; do
		[[ -f "${f}" ]] || continue
		newest="$(grep -oE '^#+[[:space:]]+- 20[0-9]{2}-?[0-9]{2}-?[0-9]{2}' "${f}" | grep -oE '20[0-9-]+' | tr -d - | sort | tail -n 1 || true)"
		if [[ -z "${newest}" ]]; then
			[[ "$(head -c 2 "${f}")" != '#!' && "${f}" != *.ps1 ]] || fEcho_Clean "WARNING: ${f} has no history footer; add one before releasing."
			continue
		fi
		[[ "${newest}" -ge "${tagDate}" ]] \
			|| fEcho_Clean "WARNING: ${f} has no history entry since ${lastTag} (${tagDate}); add one before releasing."
	done < <(git diff --name-only "${lastTag}" HEAD -- cicd install.bash install.ps1)
fi

## State: a clean tree, on the branch 'gitsby release' cuts from, level with origin's. Phase 2's
## 'br create' and 'gitsby release' pull that branch first, so a local copy that is behind, or
## another branch, would test one commit and tag another. --publish builds from the tag instead.
[[ -z "$(git status --porcelain)" ]] || fDie "Working tree isn't clean."
relSource="$(fpReleaseSource)"
if ((! publishOnly)); then
	branch="$(fpCurrentBranch)"
	[[ "${branch}" == "${relSource}" ]] || fDie "On '${branch}', and a release is cut from '${relSource}'. Switch to it, then run again."
	case "$(fpOriginState)" in
		level)     ;;
		unfetched) fDie "Couldn't fetch origin, which the release pushes to." ;;
		gone)      fDie "origin has no '${relSource}' branch." ;;
		behind)    fDie "Branch '${relSource}' is behind origin's. Pull it, then run again." ;;
		ahead)     fDie "Branch '${relSource}' has unpushed commits." ;;
		*)         fDie "Branch '${relSource}' and origin's have gone different ways. Settle them, then run again." ;;
	esac
	## The release merge takes in whatever the default branch has that this one doesn't, such as
	## a hotfix not merged back, and none of that is tested here.
	relMain="$(fpDefaultBranch)"
	if [[ "${relMain}" != "${relSource}" ]] && git show-ref -q --verify "refs/remotes/origin/${relMain}" \
		&& ! git merge-base --is-ancestor "refs/remotes/origin/${relMain}" HEAD; then
		fDie "origin's '${relMain}' has commits '${relSource}' doesn't, which the release merge would take in untested. Merge them into '${relSource}', then run again."
	fi
fi
## Tagged modules only. A pseudo-version is a commit on somebody's branch, picked by hand.
pinned="$(grep -oE '[^[:space:]]+ v[0-9]+\.[0-9]+\.[0-9]+-[0-9A-Za-z.]*[0-9]{14}-[0-9a-f]{12}' "${root}/${GO_MODULE_DIR}/go.mod" 2>/dev/null | paste -sd ' ' - || true)"
[[ -z "${pinned}" ]] || fDie "go.mod pins a module to a commit rather than a tag: ${pinned}"

## One pipeline, everywhere. It used to be two engines picked by platform; the Windows one was a
## port of this file rather than a wrapper around it, and it retired with the scripts it mirrored.
pipeline=("${here}/cicd.bash" --no-publish -y -m "pre-release check")
((quiet)) && pipeline=("${here}/cicd.bash" --no-publish -q -m "pre-release check")
pipelineName="cicd/cicd.bash --no-publish"

## The whole pipeline, against the tree as it stands. This is the gate.
if ((publishOnly)); then
	fEcho_Clean "--publish: the pipeline ran when ${version} was cut, so it is skipped."
elif ! fWould "run ${pipelineName}"; then
	fEcho_Clean "running the full pipeline before touching anything ..."
	"${pipeline[@]}" || fDie "The pipeline did not pass; nothing was changed."
fi

## Every release target, compiled here as a gate. A target that stopped building is a phase 1
## failure, which costs nothing; discovered in phase 3 it would leave a pushed tag with no
## release behind it. These are not the bytes that get published - phase 3 rebuilds them from
## the tagged commit, whose date the build number is taken from.
assets="$(mktemp -d "${safeTmp}/gitsby-assets.XXXXXX")"; tagTree=""; notes=""
trap 'fpImageDone; fSafeRm "${assets:?}" >/dev/null; [[ -z "${tagTree}" ]] || fSafeRm "${tagTree:?}" >/dev/null; [[ -z "${notes}" ]] || rm -f -- "${notes:?}"' EXIT
## So a stop still runs the exit trap. fImageGo waits on its build rather than running it in front.
trap 'exit 130' INT; trap 'exit 143' TERM
fpPickGo
if ((publishOnly)); then
	:
elif ! fWould "cross-build ${#RELEASE_TARGETS[@]} targets at ${version}"; then
	fEcho_Clean "cross-building ${#RELEASE_TARGETS[@]} targets with ${GO_RELEASE_TOOLCHAIN} ..."
	## The .exe files have to be stamped with ${version}, and the committed resource still says the last
	## one. Stamp it, build, then restore - phase 1 is the phase that changes nothing, and phase
	## 2 regenerates it for real, on the release branch, next to the changelog edit.
	"${winres[@]}" -q "${version}" || fDie "Couldn't stamp the Windows resource; nothing has been changed."
	built=0
	fpCrossBuild "$(git -C "${root}" -c log.showSignature=false log -1 --format=%ct)" "${root}" || built=$?
	## Put the stamp back whether that worked or not, so 'nothing has been changed' stays true
	## of the failure path as well.
	git -C "${root}" checkout -q -- "${GO_MODULE_DIR}"/*.syso || fDie "Couldn't restore the Windows resource; check 'git status'."
	((built == 0)) || fDie "Couldn't build or checksum ${crossBuildFailed:-the release assets}; nothing has been changed."
	fEcho_Clean "built: $(cd "${assets}" && echo *)"
fi

## Phase 2 takes the tree as it stands now. A file the run rewrote, such as a demo gif that came
## out different, would ride into the version PR, and a commit origin gained meanwhile would come
## in with the pull. The commit tested is HEAD now, since the pipeline's sync runs before its checks.
if ((! publishOnly)); then
	changed="$(git status --porcelain)"
	[[ -z "${changed}" ]] || fDie "The pipeline left the working tree changed, and the version PR would take that in: $(cut -c4- <<< "${changed}" | paste -sd ' ' -). Commit it through a PR, or put it back, then run again. Nothing is pushed."
	case "$(fpOriginState)" in
		level)     ;;
		unfetched) fDie "Couldn't fetch origin after the pipeline ran. Nothing is pushed." ;;
		*)         fDie "origin's '${relSource}' moved while the pipeline ran, so phase 2 would release commits it didn't test. Pull, then run again. Nothing is pushed." ;;
	esac
	tested="$(git rev-parse HEAD)"
fi

fEcho "Phase 1 OK: ${lastTag:-(no previous tag)} -> ${version}"

##•••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••
## Phase 2: merge. The only phase that pushes.
##•••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••
echo
fEcho "Phase 2: merge ${version}"
if ((publishOnly)); then
	fEcho "Phase 2 skipped: --publish, ${version} is already tagged and pushed"
else
	if ((! dryRun)) && ((! assumeYes)); then
		read -r -p "Cut ${version}? This pushes. [y/N] " answer < /dev/tty || answer=""
		[[ "${answer}" =~ ^([yY]|[yY][eE][sS])$ ]] || fDie "Aborted."
	fi

	today="$(date +%Y-%m-%d)"
	relBranch="rel-${version#v}"
	## The version bump goes in through a branch and a PR, like everything else. 'gitsby release'
	## below is the only push to the default branch.
	if ! fWould "branch ${relBranch}, retitle the changelog's vNEXT as '${version} - ${today}', add its downloads table, and merge it through a PR"; then
		"${gitsby}" -q br create "${relBranch}" || fDie "Couldn't create ${relBranch}."
		## 'br create' pulls first, so a commit origin gained since the check above starts the
		## branch past the one tested.
		[[ "$(git rev-parse HEAD)" == "${tested}" ]] \
			|| fDie "origin's '${relSource}' moved past the tested commit, and ${relBranch} starts from there. It's pushed, with no PR. Delete it, pull, then run again."
		## The changelog heading and the downloads table under it are the whole of it. Nothing in the
		## tree records the version any more - the build injects it from the tag - so this is the only
		## file a release edits.
		## By line number, so the substitution cannot wander to a heading somewhere else in the file.
		clLine="$(fpChangelogVnext)"
		[[ -n "${clLine}" ]] || fDie "The changelog's '## vNEXT' heading went missing after phase 1."
		sed -i.bak "${clLine}s/^## vNEXT.*$/## ${version} - ${today}/" "${changelog}" && rm -f "${changelog:?}.bak"
		## From the files phase 1 built. Phase 3 builds the same set again from the tag.
		dlTable="$(fpDownloadsTable)"
		if [[ -z "${dlTable}" ]]; then
			fEcho_Clean "WARNING: Phase 1 built no binaries to link, so the changelog gets no downloads table."
		else
			fpChangelogAddDownloads "${clLine}" "${dlTable}" || fDie "Couldn't add the downloads table to the changelog; ${relBranch} is pushed, with no PR. Delete it, then run again."
		fi
		## And the Windows resource, which is the other thing in the tree that names a version. It
		## goes in the same commit, so the tag it is reachable from is the one it claims.
		"${winres[@]}" -q "${version}" || fDie "Couldn't stamp the Windows resource; ${relBranch} is pushed, with no PR. Delete it, then run again."
		## gitsby's own 'pr create' rather than gh directly: it already knows this repo's merge target,
		## which is the one thing a hand-written --base can get wrong.
		prOut="$("${gitsby}" -q pr create "${version}" 2>&1)" || { printf '%s\n' "${prOut}" >&2; fDie "Couldn't open the version-bump PR."; }
		prNum="$(printf '%s\n' "${prOut}" | grep -oE 'https://github\.com/[^ ]+/pull/[0-9]+' | tail -n 1 || true)"
		prNum="${prNum##*/}"
		[[ "${prNum}" =~ ^[0-9]+$ ]] || { printf '%s\n' "${prOut}" >&2; fDie "Couldn't read a PR number out of 'pr create' output."; }
		fEcho_Clean "opened PR #${prNum} for the version bump"
		## The tested tree plus the bump, which is what the merge and the tag must hold.
		relTree="$(git rev-parse 'HEAD^{tree}')"
		"${gitsby}" -q pr ok "${prNum}" || fDie "Couldn't merge PR #${prNum}; the bump is pushed but nothing is tagged."
		[[ "$(git rev-parse "refs/heads/${relSource}^{tree}")" == "${relTree}" ]] \
			|| fDie "'${relSource}' holds more than PR #${prNum} on the tested commit, since origin's moved. The bump is merged, and nothing is tagged."
	fi
	if ! fWould "gitsby release ${version}"; then
		"${gitsby}" -q release "${version}" || fDie "'gitsby release' failed; the version commit is pushed and nothing is published. If it stopped at a push, ${version} may be tagged here only: 'gitsby release ${version}' finishes it, then 'cicd/release.bash ${version} --publish'."
		## 'gitsby release' pulls both branches before it merges, so the tag is checked as well.
		[[ "$(git rev-parse "refs/tags/${version}^{tree}")" == "${relTree}" ]] \
			|| fDie "The ${version} tag holds more than PR #${prNum} on the tested commit. It's pushed, and nothing is published. Check it, then run 'cicd/release.bash ${version} --publish'."
	fi
	if ((dryRun)); then fEcho "Phase 2 OK: dry run, ${version} not tagged"; else fEcho "Phase 2 OK: ${version} tagged and pushed"; fi
fi

##•••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••
## Phase 3: publish and prove. A failure here is recoverable by hand and corrupts nothing.
##•••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••
echo
fEcho "Phase 3: publish and prove"

## The bytes people download, rebuilt now that the tag exists - their build number is the tagged
## commit's date, so checking out ${version} and building reproduces them.
if ! fWould "rebuild ${#RELEASE_TARGETS[@]} targets from the ${version} commit"; then
	fEcho_Clean "rebuilding ${#RELEASE_TARGETS[@]} targets from ${version} ..."
	## From the tag's own files, not the working tree, which may have moved since phase 2.
	## Phase 2 checked that the tag holds the tested tree plus the bump.
	tagTree="$(mktemp -d "${safeTmp}/gitsby-tag.XXXXXX")"
	git -C "${root}" archive "${version}^{commit}" | tar -x -C "${tagTree}" \
		|| fDie "Couldn't export ${version} to build from; the tag is pushed but nothing is published."
	fpCrossBuild "$(git -C "${root}" -c log.showSignature=false log -1 --format=%ct "${version}^{commit}")" "${tagTree}" \
		|| fDie "Couldn't rebuild or checksum ${crossBuildFailed:-the release assets}; the tag is pushed but nothing is published."
	fEcho_Clean "built: $(cd "${assets}" && echo *)"
fi

## The release body is the changelog section, verbatim - the same words the repo already has,
## plus the line the binary itself prints, so the notes and the download cannot disagree.
notes="$(mktemp)"
awk -v ver="## ${version} " -v start="$(fpChangelogStart)" \
	'NR>=start && index($0, ver)==1 {f=1; next} f && /^## /{exit} f' "${changelog}" > "${notes}" || true
[[ -s "${notes}" ]] || fEcho_Clean "WARNING: No changelog section found for ${version}; the release body will be empty."
## The table was written from phase 1's build, and these are phase 3's files. Same targets, so
## they should match; say so where they don't.
if ((! dryRun)); then
	declare -A linked=()
	mapfile -t linkedList < <(DL="](https://github.com/${ghRepo}/releases/download/${version}/" awk '
		{ s = $0; while ((i = index(s, ENVIRON["DL"])) > 0) { s = substr(s, i + length(ENVIRON["DL"])); j = index(s, ")"); if (j) print substr(s, 1, j - 1) } }' "${notes}")
	for f in "${linkedList[@]}"; do
		linked["${f}"]=1
		[[ -f "${assets}/${f}" ]] || fEcho_Clean "WARNING: The release notes link ${f}, which isn't being published."
	done
	for f in "${assets}"/*; do
		[[ -n "${linked[${f##*/}]:-}" ]] || fEcho_Clean "WARNING: The release notes don't link ${f##*/}, which is being published."
	done
fi
nativeAsset="$(fpAssetName "$(go env GOOS)" "$(go env GOARCH)")"
buildLine=""
[[ -x "${assets}/${nativeAsset}" ]] && buildLine="$("${assets}/${nativeAsset}" --version 2>/dev/null | awk -v want="${EXE_NAME} v" 'index($0, want) == 1 && !seen {print; seen = 1}' || true)"
if [[ -n "${buildLine}" ]]; then
	printf '\n---\n\n%s\n' "${buildLine}" >> "${notes}"
else
	fEcho_Clean "WARNING: Couldn't read a build number out of ${nativeAsset}; the notes will not name one."
fi

preArgs=(); preSay=""
if ((prerelease)); then preArgs=(--prerelease); preSay=" as a pre-release"; fi
if ! fWould "gh release create ${version}${preSay} with ${#RELEASE_TARGETS[@]} binaries and SHA256SUMS"; then
	"${gitsby}" -q raw gh release create "${version}" --title "${version}" --notes-file "${notes}" \
		"${preArgs[@]}" "${assets}"/* \
		|| fDie "Publishing the release failed; the tag is pushed, so re-run 'gh release create ${version}${preSay:+ --prerelease}' by hand."
fi

## Prove it the way a user meets it, not by trusting the steps above: fetch the asset for THIS
## platform back off the published release, check it against the published SHA256SUMS, and run it.
## That is the whole contract - a download whose checksum matches and whose --version is right.
if ! fWould "verify releases/latest, download and run this platform's published binary, check the macOS one, and see which release the install line takes"; then
	latest="$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/${ghRepo}/releases/latest" 2>/dev/null | sed -n 's|.*/releases/tag/||p' || true)"
	## 'releases/latest' is the newest release NOT flagged as a pre-release, so a candidate must
	## not resolve there and a full release must. Asking it the same question both ways round
	## would warn on every good beta, which is the failure the 20260814 entry below is about.
	if ((prerelease)); then
		[[ "${latest}" != "${version}" ]] \
			|| fEcho_Clean "WARNING: releases/latest resolves to ${version}, which was meant to publish as a pre-release."
	else
		[[ "${latest}" == "${version}" ]] || fEcho_Clean "WARNING: releases/latest resolves to '${latest}', not ${version}."
	fi
	base="https://github.com/${ghRepo}/releases/download/${version}"
	## Whichever asset belongs to the machine running this.
	proveAsset="$(fpAssetName "$(go env GOOS)" "$(go env GOARCH)")"
	if fpProve "${proveAsset}" 1; then
		fEcho_Clean "${proveAsset}: downloaded, checksum verified, and reports ${version}"
	else
		fEcho_Clean "WARNING: ${proveAsset} did not download-verify-run as ${version} from the published release."
	fi
	## The Mac file is the one asset this script writes itself rather than go build, so it is
	## checked from any box. Running it needs a Mac.
	macAsset="$(fpAssetName darwin universal)"
	if [[ "${macAsset}" != "${proveAsset}" ]]; then
		if fpProve "${macAsset}" 0; then
			fEcho_Clean "${macAsset}: downloaded and checksum verified; not run, since this is not a Mac"
		else
			fEcho_Clean "WARNING: ${macAsset} did not download and verify from the published release."
		fi
	fi
	## Which release the README's install line now takes, from the tag's installer run into a
	## throwaway home. A full release must be it; a pre-release only while no full release has a
	## binary.
	if [[ -f "${tagTree}/install.bash" ]]; then
		lineHome="$(mktemp -d "${safeTmp}/gitsby-line.XXXXXX")"
		lineOut="$(HOME="${lineHome}" bash "${tagTree}/install.bash" -y 2>&1 </dev/null || true)"
		fSafeRm "${lineHome:?}" >/dev/null
		lineTag="$(printf '%s\n' "${lineOut}" | sed -n 's/^  - Download [^ ]* (\(.*\)) from .*/\1/p' | sed -n '1p')"
		if [[ -z "${lineTag}" ]]; then
			fEcho_Clean "WARNING: The install line stopped before naming a release: $(printf '%s\n' "${lineOut}" | sed -n 's/^Error: //p' | sed -n '1p')"
		elif [[ "${lineTag}" == "${version}" ]]; then
			fEcho_Clean "the install line takes ${version}"
		elif ((prerelease)) && ! fpIsCandidate "${lineTag}"; then
			fEcho_Clean "the install line stays on ${lineTag}, a full release with a binary; ${version} is taken by naming it"
		elif ((prerelease)); then
			fEcho_Clean "WARNING: The install line takes ${lineTag}, neither ${version} nor a full release."
		else
			fEcho_Clean "WARNING: The install line takes ${lineTag}, not ${version}."
		fi
	else
		fEcho_Clean "WARNING: ${version} has no install.bash, so which release the install line takes went unchecked."
	fi
fi

echo
if ((dryRun)); then fEcho "Dry run done: ${version} was not released"; else fEcho "Released ${version}"; fi
echo

##	History:
##		- 20260812 JC: Created, to the three-phase shape in project/design.md. The version bump, the
##		  changelog heading, the release body, the assets and the after-the-fact verification were
##		  all by hand, and each has been missed at least once. Both guards here exist because the
##		  thing they check has already gone wrong: the two builds' version strings drifting, and the
##		  in-script history footers going a whole release without an entry.
##		- 20260818 JC: The release binaries are built in phase 1, with the pipeline, rather than after the tag is pushed. A target that stops compiling now fails where nothing has been changed; found in phase 3 it would have left a pushed tag with no release behind it.
##		- 20260819 JC: The Windows resource is stamped with the version being cut - for the phase 1 build, then restored, and again in phase 2 where it lands in the bump commit. It is the only file left in the tree that names a version.
##		- 20260818 JC: Go. The version lives in the tag alone now - the build injects it - so phase 2 no longer bumps a string in two source files and phase 1 no longer has two of them to disagree. Phase 3 cross-builds the whole target matrix and publishes one binary per platform. The proof stopped being 'run both installers': there is one implementation, and what a user actually meets is a download, its checksum, and whether the thing runs.
##		- 20260813 JC: All three readings of the changelog start below the commented-out template.
##		  Each took the first match, so each found the template's decoy heading instead: the guard
##		  passed with nothing to release, the retitle rewrote the template and left the real section
##		  saying vNEXT, and the release body came out as the empty template plus a stray '-->' -
##		  non-empty, so the warning that exists for this never fired. The retitle is line-addressed
##		  now, and the template's heading is spelled TEMPLATE_vNEXT so either guard would do alone.
##		- 20260814 JC: Runs the pipeline engine that belongs to the platform. It always ran the Bash
##		  one, which knows nothing about Windows, so the gate a release most depends on would have
##		  been the wrong pipeline on half the machines this project supports.
##		- 20260814 JC: The installer proof retries. Cutting v2.1.0 warned that the release wasn't
##		  installable when it was - GitHub was still serving the tag without its assets, and the
##		  installer stops rather than skip verification. A warning that fires on a good release is
##		  worse than none, because the next one is read the same way.
##		- 20260821 JC: -q runs the release unattended, with the phase 1 pipeline quiet too.
##		- 20260826 JC: Phase 3 rebuilds the assets from the tagged commit, since the build number comes from that commit's date. The phase 1 build is only a compile gate now.
##		- 20260915 JC: The footer check covers every pipeline and installer script that keeps a history and changed since the last release, not only the two harnesses. Three pipeline files had gone a month without an entry. The notes' build line is the banner's first line, now that the copyright has a line of its own.
##		- 20260916 JC: A version with a semver suffix publishes as a pre-release. The tag decides it, since the tag is already the only thing that names a version. 'releases/latest' skips pre-releases by definition, so the phase 3 proof now checks that a candidate does NOT resolve there; the old check would have warned on every good one.
##		- 20260928 JC: A dry run no longer ends by saying the version was tagged, pushed and released. Committed executable, as its syntax line assumes.
##		- 20260928 JC: Phase 3 builds the published bytes from an export of the tag rather than the working tree. The temp folders go on any exit, not only after phase 3 starts.
##		- 20261001 JC: 'sed -i' in a form BSD sed also takes.
##		- 20261003 JC: A PR number, a releases/latest answer or a build line that can't be read no longer ends the run with nothing said. Under set -e each assignment took its command's failure, so the message written for it never ran.
##		- 20261003 JC: The tag list and the proof's --version are read whole before they are matched. A head or grep -q that quit early could fail the writer under pipefail: the proof now and then, and the tag lookup every time once there are a few thousand tags.
##		- 20261003 JC: macOS publishes one universal binary, both Mac builds joined by macho-universal.bash, in place of one per CPU. The proof checks it against SHA256SUMS from any box, since only a Mac can run it. An asset name GitHub would rewrite stops the build before it is hashed.
##		- 20261003 JC: The patch bump refuses a last tag that is not plain digits, and reads a leading zero as decimal.
##		- 20261003 JC: Phase 3 runs the tag's install.bash into a throwaway home and says which release the install line now takes. A full release has to be taken; a pre-release is taken while no full release has a gitsby binary, and passed over for one that does. The note that the pre-release flag alone keeps a beta off the install line is gone, since until 3.0.0 it doesn't.
##		- 20261004 JC: Phase 2 writes a downloads table at the foot of the changelog section it retitles, from the files phase 1 built: a row per OS, a column per CPU, the Mac file under both, and the checksums and installers on a line below. The release body is still that section verbatim. Phase 1 refuses a vNEXT that already has one, and phase 3 warns when what it publishes and the table disagree. The repo name is in one place.
##		- 20261004 JC: The output helpers print with printf, as cicd.bash does. Every expansion
##		  braced, and shellcheck enforces it.
##		- 20261019 JC: The release builds pin GOAMD64=v1, so a stray environment can't raise the CPU floor.
##		- 20261025 JC: Runs at low priority, as cicd.bash does.
##		- 20261025 JC: Both release builds come from the pipeline image's Go where docker works, and from this box's with a warning where it doesn't. A stop removes the image's builds still running.
##		- 20261025 JC: --help prints the header again. It looked for "- Purpose:", and the header says "Purpose:".
##		- 20261106 JC: Refuses a go.mod with a module pinned to a commit rather than a tag.
##		- 20261106 JC: Every recursive removal goes through fSafeRm, and the temp folders are made where the guard takes them.
##		- 20261107 JC: The footer check reads the .ps1 files' one-# entries, and warns about a changed script with no footer at all.
##		- 20261108 JC: --publish runs phase 3 alone, for a tag pushed by hand after phase 2 stopped. The v3.0.0-beta.1 cut stopped at the gated push to main.
##		- 20261110 JC: Fetches first, and refuses unless HEAD is the branch 'gitsby release' cuts from, level with origin's. It ran the pipeline on whatever was checked out, and phase 2's pulls then tagged origin's commit. Stops before phase 2 when the pipeline left the tree changed, which the version PR took in, or origin's branch moved during the run. Phase 2 checks the new branch, the merged branch and the tag each hold the tested tree.
##		- 20261110 JC: The version is checked against RELEASE_VERSION_RE, the shape 'gitsby release' takes. A version it refused, such as v3.0.0-, got the bump merged first. A stop after 'br create' says the branch is pushed, which it is.
##		- 20261119 JC: A suffix after a dot, as in v3.0.0.rc1, makes a pre-release and promotes to its plain version, as a dash does. Only a dash did, so that one published as a full release.
##		- 20261120 JC: The tag scan is fReleaseTags, so v3.0.0.rc1 no longer reads as newer than v3.0.0. The default branch is read from origin/HEAD's full ref; --short read a tag named origin/main as the branch, and the check on origin's main was skipped. The current branch comes from branch --show-current, since a tag named dev made it heads/dev and the run refused.
##		- 20261124 JC: Warnings start with a capital after their label.
##		- 20261205 JC: The last tag's date is read with log.showSignature off. Under the setting git log printed its signature check ahead of the date, so the compare failed and every changed script was named.
##		- 20261205 JC: The 2 build-epoch reads take log.showSignature off too. On a signed commit they read the signature check ahead of the epoch, and the cross-build failed on it.
