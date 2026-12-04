#!/usr/bin/env bash

#  shellcheck disable=2317  ## 'Can't reach.' False hits on functions invoked indirectly.
#  shellcheck enable=require-variable-braces  ## Every expansion braced: "${var}", not "$var".

##	Purpose:
##		- Regression tests for the compiled build in src-go/.
##		- Run by cicd.bash stage 2, which builds the binary first, or standalone
##		  after a 'go build' by hand.
##		- Has a second set of checks that are not about the implementation at
##		  all: the installers, the frozen v2.1.0 scripts' own platform gates, and
##		  source pins on this pipeline's files. They used to ride the Bash leg
##		  because that was the leg that always ran; they were never about Bash.
##		- Builds throwaway repos (a bare 'origin' + two clones) under mktemp;
##		  never touches the real repo or network.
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
## Resolved, since the build reports folders with links resolved, and macOS mktemp answers under
## /var. mktemp on its own line, so a failure can't leave the trap removing the folder the suite
## started in.
# shellcheck source=/dev/null
source "${here}/utility/include/safe-rm.bash"
# shellcheck source=/dev/null
APP_NAME="$(source "${here}/config.bash" && printf '%s' "${APP_NAME}")"
fSafeRm_Init || exit 1; safeTmp="$(fSafeRm_Tmp)" || exit 1
workMade="$(mktemp -d "${safeTmp}/gitsby-test.XXXXXX")" || exit 1
work="$(cd -- "${workMade:?}" && pwd -P)" || exit 1
workMark="${work}/.gitsby-test-scratch"
if [[ "${work##*/}" != gitsby-test.* || ! "${work}" -ef "${workMade}" || -n "$(ls -A -- "${work}")" ]]; then
	printf '%s\n' "${0##*/}: '${work}' is not a fresh scratch folder from mktemp, so the run stops here and removes nothing." >&2; exit 1
fi
: > "${workMark}"
## Checked again at exit, so only the folder made above is ever removed. An if, not &&: a false
## test as the trap's last command would become the suite's exit status.
fRemoveWork(){ if [[ "${work##*/}" == gitsby-test.* && -f "${workMark}" ]]; then fSafeRm "${work:?}" >/dev/null || true; fi ;}
trap fRemoveWork EXIT

## Keep test commits hermetic (no reliance on the user's git config).
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null
export GIT_AUTHOR_NAME=test GIT_AUTHOR_EMAIL=test@test
export GIT_COMMITTER_NAME=test GIT_COMMITTER_EMAIL=test@test

## Same reasoning, for gitsby's own config: whoever runs this may have accounts configured, and
## that file decides which account a command acts as. A single 'protocol = ssh' line in it is
## enough to make the repo commands build a different remote URL than the check expects. The
## account block below sets its own HOME and opts back out of this with an empty value.
export GITSBY_CONFIG="${work}/no-accounts.shcl"; : > "${GITSBY_CONFIG}"

## The config discovery blocks fake HOME instead of the pin above, so XDG_CONFIG_HOME and APPDATA
## are emptied, or they answer for the real user.
acNoDiscovery="GITSBY_CONFIG= XDG_CONFIG_HOME= APPDATA="
## So every run behaves like one on a machine with accounts configured: a block that drops the
## pin and forgets the line above finds an account covering every folder the suite makes, under
## a login no check expects, instead of passing on a clean box and failing on a real one.
poisonRoot="${work}"
case "$(uname -s)" in MINGW*|MSYS*|CYGWIN*) poisonRoot="$(cygpath -m "${work}")" ;; esac
mkdir -p "${work}/poison-config/gitsby"
printf 'account: poison\n\tpath: %s\n\tghaccount: poisonacct\n' "${poisonRoot}" > "${work}/poison-config/gitsby/config.shcl"
export XDG_CONFIG_HOME="${work}/poison-config" APPDATA="${work}/poison-config"

## Nothing here may reach the network. A check that did passed until a few runs in an hour used up
## GitHub's anonymous API limit, then failed for reasons that had nothing to do with the code. A
## proxy on a closed port makes curl, git over https, gh and pwsh's web cmdlets fail on every run.
export HTTPS_PROXY=http://127.0.0.1:9 https_proxy=http://127.0.0.1:9 HTTP_PROXY=http://127.0.0.1:9 http_proxy=http://127.0.0.1:9 ALL_PROXY=http://127.0.0.1:9 all_proxy=http://127.0.0.1:9
unset NO_PROXY no_proxy

## GIT_CONFIG_COUNT/KEY_n/VALUE_n outrank every config file, and an inherited GH_TOKEN is what the
## fake gh reports, so either makes checks lie. By name, since arithmetic on an inherited count
## can run a command.
fUnsetInheritedGitConfig(){ unset GIT_CONFIG_COUNT "${!GIT_CONFIG_KEY_@}" "${!GIT_CONFIG_VALUE_@}"; }
fUnsetInheritedGitConfig
unset GH_TOKEN GITHUB_TOKEN GH_ENTERPRISE_TOKEN GITHUB_ENTERPRISE_TOKEN GH_HOST GH_CONFIG_DIR GITSBY_ACCOUNT GITSBY_RAW_ACTIVE
## git asks an askpass before it checks GIT_TERMINAL_PROMPT. Git for Windows' login shell sets
## SSH_ASKPASS, and over ssh its dialog waits forever for a password nobody can type.
unset GIT_ASKPASS SSH_ASKPASS
## An inherited ssh command or program decides what every fetch and identity probe runs.
unset GIT_SSH GIT_SSH_COMMAND GIT_SSH_VARIANT

## Output helpers, the same family as cicd.bash's: fEcho_Clean prints a line as given and
## collapses repeated blanks, and fUsage refuses the command line.
declare -i __wasLastEchoBlank=0
fEcho_Clean(){
	if [[ -n "${1:-}" ]]; then printf '%s\n' "$*"; __wasLastEchoBlank=0
	elif ((! __wasLastEchoBlank)); then echo; __wasLastEchoBlank=1; fi
}
fUsage(){ fEcho_Clean "$*" >&2; exit 2; }

## -q silences the per-check line and leaves the header, the failures and the total. The
## pipeline doesn't pass it, even on its own -q runs.
declare -i quiet=0
while [[ $# -gt 0 ]]; do
	case "$1" in
		-q|--quiet) quiet=1; shift ;;
		-h|--help)  fEcho_Clean "Usage: $(basename "${BASH_SOURCE[0]}") [-q|--quiet]"; exit 0 ;;
		*)          fUsage "unknown option: ${1} (try --help)" ;;
	esac
done

declare -i pass=0 fail=0 skips=0
## One line per test, "PASS <id> <label>", from a label written "[<id>] <label>". fuzz.bash and
## parity.bash have the same three lines.
fTestLine(){ local re='^\[([0-9A-Za-z]+)\] (.*)$' d="$2"; [[ ! "${d}" =~ ${re} ]] || d="${BASH_REMATCH[1]} ${BASH_REMATCH[2]}"; fEcho_Clean "  $1 ${d}" ;}
fOk(){   pass=$((pass+1)); ((quiet)) || fTestLine PASS "$*"; }
fFail(){ fail=$((fail+1)); fTestLine FAIL "$*"; }
fSkip(){ skips=$((skips+1)); fTestLine SKIP "$*"; }
## The ID of each test in the if block around line $2 of file $1, once each, in order. The block
## is the nearest if above and fi below, one tab less indented than that line.
fBlockIds(){ awk -v at="$2" '
	{ line[NR] = $0; match($0, /^\t*/); tabs[NR] = RLENGTH }
	END {
		k = tabs[at] - 1
		for (s = at; s > 0; s--) if (tabs[s] == k && substr(line[s], k + 1) ~ /^if /) break
		for (e = at; e <= NR; e++) if (tabs[e] == k && substr(line[e], k + 1) ~ /^fi([[:space:];]|$)/) break
		for (i = s; i <= e; i++) {
			t = line[i]
			if (t ~ /^[[:space:]]*#/) continue
			while (match(t, /f[A-Za-z]+[[:space:]]+"\[[0-9A-Za-z]+\] /)) {
				id = substr(t, RSTART, RLENGTH); sub(/^[^[]*\[/, "", id); sub(/\] $/, "", id)
				t = substr(t, RSTART + RLENGTH)
				if (!seen[id]++) print id
			}
		}
	}' "$1" ;}
## SKIP for each test in the if block around the call, which this box can't run.
fSkipBlock(){ local id=""; while read -r id; do fSkip "[${id}] $1"; done < <(fBlockIds "${BASH_SOURCE[0]}" "${BASH_LINENO[0]}") ;}
## Assert the command succeeds / fails (output discarded; -q keeps gitsby promptless).
fAssert(){     local desc="$1"; shift; if   "$@" >/dev/null 2>&1; then fOk "${desc}"; else fFail "${desc}"; fi; }
fAssertFail(){ local desc="$1"; shift; if ! "$@" >/dev/null 2>&1; then fOk "${desc}"; else fFail "${desc}"; fi; }
## Assert the command's output matches an extended regex (for the pre-flight display).
## Capture rather than pipe: 'grep -q' would close the pipe early and pipefail would call that a failure.
fAssertOut(){  local desc="$1"; local pat="$2"; shift 2; local out=""; out="$("$@" 2>&1 || true)"
	if grep -qE -- "${pat}" <<< "${out}"; then fOk "${desc}"; else fFail "${desc}"; fi; }
fAssertNotOut(){ local desc="$1"; local pat="$2"; shift 2; local out=""; out="$("$@" 2>&1 || true)"
	if ! grep -qE -- "${pat}" <<< "${out}"; then fOk "${desc}"; else fFail "${desc}"; fi; }
## Matches against the PLAN only, not the whole run. Every "plans X" assertion against full
## output is also satisfied by the execution echo of the same command, so it cannot tell a
## preview that lists a step from one that silently stopped listing it. Plan lines are indented
## under "Going to do"; the first execution line starts at column 0 with '[', in both ports.
fPlanOf(){ awk '/Going to do/{p=1;next} p&&/^\[/{exit} p' ;}
## Windows can't start a shebang script by name, and the PowerShell build looks its commands up
## the Windows way - so every stub gets a .cmd sibling that hands the body straight back to bash.
## Without it the pwsh leg finds the stub, runs nothing, and reads the silence as empty output.
isWindows=0
case "$(uname -s)" in MINGW*|MSYS*|CYGWIN*) isWindows=1 ;; esac
## The config folder under a home, which is the one place each platform looks. macOS reads its
## own and nothing else, '~/.config' included. confRe is the same for a regex.
isMac=0; confRel=".config/gitsby"
[[ "$(uname -s)" == Darwin ]] && { isMac=1; confRel="Library/Application Support/gitsby"; }
confRe="${confRel//./\\.}"
fStubShim(){ ((isWindows)) && printf '@echo off\r\nbash "%s" %%*\r\n' "$1" > "$1.cmd"; return 0 ;}
## Write a stub from stdin, runnable by both builds.
fStub(){ cat > "$1"; chmod +x "$1"; fStubShim "$1" ;}

## The gh of every check that brings none of its own: logged in nowhere, and it notes each call.
## The box's gh reads the real ~/.config/gh and keyring, prints a stored token for a login it
## holds, and writes its device id there. A check's own gh goes ahead of it on PATH.
ghSealLog="${work}/sealed-gh.log"
mkdir -p "${work}/sealed-bin"
fStub "${work}/sealed-bin/gh" <<-EOF
	#!/usr/bin/env bash
	printf '%s\n' "\$*" >> '${ghSealLog}'
	printf '%s\n' 'gh: not logged in to any host' >&2
	exit 1
EOF
export PATH="${work}/sealed-bin:${PATH}"
## PowerShell and .NET have no MSYS mount table, so '/tmp/x' and '/c/x' resolve against the root
## of the current drive - 'C:\tmp\x', 'C:\c\x'. Any path interpolated into a pwsh command line
## needs the platform's own spelling, or the statement fails and the check reports on nothing.
fWinPath(){ if ((isWindows)); then cygpath -m "$1"; else printf '%s' "$1"; fi ;}

## Checks that reach a confirmation need it to refuse, not wait: stdin at EOF and no tty, by
## setsid. PowerShell reads only redirected stdin, so the redirect is enough on Windows.
## install.bash falls back to /dev/tty.
declare -a noTty=()
canNoTty=0 shNoTty=0
if command -v setsid >/dev/null 2>&1; then noTty=(setsid); canNoTty=1; shNoTty=1
elif ((isWindows));                     then canNoTty=1; { : </dev/tty; } 2>/dev/null || shNoTty=1
fi
## A pty for the two checks that have to ANSWER the prompt rather than have it refuse: the plan
## is only printed to someone who could say yes, and the word accepted there is the point of one
## of them. No 'script' (Windows) means those two are skipped; the no-tty gate covers the rest.
hasPty=0
if command -v script >/dev/null 2>&1 && script -qec true /dev/null >/dev/null 2>&1; then hasPty=1; fi
fAnswerPrompt(){ local answer="$1"; shift; printf '%s\n' "${answer}" | script -qec "$*" /dev/null 2>&1 || true ;}
## A file's permission bits and inode number, from GNU stat or BSD stat. Exported, since most
## checks that need them run inside 'bash -c'.
fMode(){  stat -c %a "$1" 2>/dev/null || stat -f %Lp "$1" ;}
fInode(){ stat -c %i "$1" 2>/dev/null || stat -f %i "$1" ;}
export -f fMode fInode

## Runs PowerShell source TEXT the way the documented one-liners do (iex / scriptblock), with
## stdin at EOF so a confirmation prompt refuses instead of blocking.
fPwshText(){ "${noTty[@]}" pwsh -NoProfile -Command "$1" </dev/null 2>&1 ;}
## install.ps1 as a script file, with the web cmdlets replaced by <dir>/stubs.ps1. <shape> is how
## releases/latest answers: 7, 5.1, nofull (a 404) or pre. URLs asked go to <dir>/calls. Telemetry
## off, or pwsh 7.6.9 on macOS leaves a .dotnet folder in TMPDIR.
fPsInstall(){ local dir="$1" home="$2" shape="$3" inst="$4"; shift 4; : > "${dir}/calls"; mkdir -p "${home}"
	env HOME="${home}" FAKE_DIR="${dir}" FAKE_SHAPE="${shape}" POWERSHELL_TELEMETRY_OPTOUT=1 "${noTty[@]}" pwsh -NoProfile -Command ". '${dir}/stubs.ps1'; & '${inst}' $*" </dev/null 2>&1 ;}
## Succeeds when a help text for install.ps1 names every parameter and alias of the function that
## does the work. <which> is -Help for the installer's own, or get-help for its comment help.
# shellcheck disable=SC2016  ## pwsh's own variables; pwsh does the expanding.
fPsHelpNamesAll(){ local inst="$1" which="$2" help="" opts="" opt=""
	opts="$(PS_FILE="${inst}" pwsh -NoProfile -Command '$fn = [Management.Automation.Language.Parser]::ParseFile($env:PS_FILE, [ref]$null, [ref]$null).Find({ param($n) $n -is [Management.Automation.Language.FunctionDefinitionAst] -and $n.Name -eq "Install-Gitsby" }, $true)
		foreach ($p in $fn.Body.ParamBlock.Parameters) { $p.Name.VariablePath.UserPath; foreach ($a in $p.Attributes) { if ($a.TypeName.Name -eq "Alias") { $a.PositionalArguments.Value } } }')"
	if [[ "${which}" == get-help ]]; then help="$(PS_FILE="${inst}" pwsh -NoProfile -Command 'Get-Help $env:PS_FILE -Full | Out-String -Width 300')"
	else help="$(pwsh -NoProfile -File "${inst}" -Help 2>&1)"; fi
	[[ -n "${opts}" ]] || return 1
	while IFS= read -r opt; do
		grep -qE -- "(^|[^A-Za-z])-${opt}([^A-Za-z]|\$)" <<< "${help}" || { echo "not in ${which}: ${opt}"; return 1; }
	done <<< "${opts}"
}
## Defines install.ps1's Send-EnvironmentChange from the file and calls it. Off Windows the call
## gets into the compiled P/Invoke stub and fails loading user32.dll, which proves the Add-Type
## definition compiles and the call binds to it. Prints REACHED when it got there, or sent on Windows.
# shellcheck disable=SC2016  ## pwsh's own variables; pwsh does the expanding.
fPsSettingChange(){ PS_FILE="$1" POWERSHELL_TELEMETRY_OPTOUT=1 pwsh -NoProfile -Command '$ErrorActionPreference = "Stop"
	$fn = [Management.Automation.Language.Parser]::ParseFile($env:PS_FILE, [ref]$null, [ref]$null).Find({ param($n) $n -is [Management.Automation.Language.FunctionDefinitionAst] -and $n.Name -eq "Send-EnvironmentChange" }, $true)
	if (-not $fn) { "no Send-EnvironmentChange"; exit 1 }
	. ([scriptblock]::Create($fn.Extent.Text))
	try { Send-EnvironmentChange; "REACHED (sent)" } catch { $m = $_.Exception.ToString(); if ($m -match "at GitsbyInstall\.Win32\.SendMessageTimeout\(") { "REACHED (no user32 here)" } else { "FAILED: $m" } }' </dev/null 2>&1 ;}
## Succeeds when install.ps1 tells Windows about the PATH it wrote: Send-EnvironmentChange is
## called after the registry write, outside the try whose catch reports PATH as not updated.
# shellcheck disable=SC2016  ## pwsh's own variables; pwsh does the expanding.
fPsPathTold(){ PS_FILE="$1" pwsh -NoProfile -Command '$ast = [Management.Automation.Language.Parser]::ParseFile($env:PS_FILE, [ref]$null, [ref]$null)
	$cmds = $ast.FindAll({ param($n) $n -is [Management.Automation.Language.CommandAst] }, $true)
	$write = @($cmds | Where-Object { $_.GetCommandName() -eq "Set-ItemProperty" -and $_.Extent.Text -match "-Name .PATH." })
	$tell = @($cmds | Where-Object { $_.GetCommandName() -eq "Send-EnvironmentChange" })
	if ($write.Count -ne 1 -or $tell.Count -lt 1) { "writes: $($write.Count), tells: $($tell.Count)"; exit 1 }
	$innerTry = { param($node) $ast.FindAll({ param($n) $n -is [Management.Automation.Language.TryStatementAst] -and $n.Body.Extent.StartOffset -le $node.Extent.StartOffset -and $n.Body.Extent.EndOffset -ge $node.Extent.EndOffset }, $true) |
		Sort-Object { $_.Body.Extent.EndOffset - $_.Body.Extent.StartOffset } | Select-Object -First 1 }
	## A write in a function with no try of its own around it happens, and fails, where that
	## function is called.
	$at = $write[0]; $inner = & $innerTry $at; $fn = $at.Parent
	while ($fn -and $fn -isnot [Management.Automation.Language.FunctionDefinitionAst]) { $fn = $fn.Parent }
	if ($fn -and (-not $inner -or $inner.Extent.StartOffset -lt $fn.Extent.StartOffset)) {
		$calls = @($cmds | Where-Object { $_.GetCommandName() -eq $fn.Name })
		if ($calls.Count -ne 1) { "calls of $($fn.Name): $($calls.Count)"; exit 1 }
		$at = $calls[0]; $inner = & $innerTry $at
	}
	foreach ($t in $tell) {
		if ($t.Extent.StartOffset -le $at.Extent.EndOffset) { "told before the write"; exit 1 }
		if ($inner -and $t.Extent.StartOffset -lt $inner.Extent.EndOffset) { "told inside the write'"'"'s try"; exit 1 }
	}' </dev/null 2>&1 ;}
## Defines install.ps1's Test-OnPath from the file and asks it about each PATH in <set>, Windows
## ones with LOCALAPPDATA set. spellings expands %VAR%, as for a stored REG_EXPAND_SZ value;
## expand gives each case its own say. Prints one y or n per case, in order.
# shellcheck disable=SC2016  ## pwsh's own variables; pwsh does the expanding.
fPsOnPath(){ PS_FILE="$1" PS_SET="$2" POWERSHELL_TELEMETRY_OPTOUT=1 pwsh -NoProfile -Command '$ErrorActionPreference = "Stop"
	$fn = [Management.Automation.Language.Parser]::ParseFile($env:PS_FILE, [ref]$null, [ref]$null).Find({ param($n) $n -is [Management.Automation.Language.FunctionDefinitionAst] -and $n.Name -eq "Test-OnPath" }, $true)
	if (-not $fn) { "no Test-OnPath"; exit 1 }
	. ([scriptblock]::Create($fn.Extent.Text))
	$env:LOCALAPPDATA = "C:\Users\u\AppData\Local"
	$dir = "C:\Users\u\AppData\Local\Programs/gitsby"
	$cases = if ($env:PS_SET -eq "expand") { @(
		@("C:\Windows;%LOCALAPPDATA%\Programs\gitsby", $dir, $true, $false),
		@("C:\Users\u\AppData\Local\Programs\gitsby;C:\Windows", $dir, $true, $false),
		@("%LOCALAPPDATA%\Programs\gitsby\", $dir, $true, $true))
	} else { @(
		@("C:\Windows;%LOCALAPPDATA%\Programs\gitsby", $dir, $true),
		@("C:\Users\u\AppData\Local\Programs\gitsby\;C:\Windows", $dir, $true),
		@("c:\users\U\appdata\local\programs\GITSBY", $dir, $true),
		@("C:\Windows; `"C:\Users\u\AppData\Local\Programs\gitsby`" ", $dir, $true),
		@("C:\Windows;;C:\Users\u\AppData\Local\Programs\gitsby2", $dir, $false),
		@("", $dir, $false),
		@("/usr/bin:/home/u/.local/bin/", "/home/u/.local/bin", $false),
		@("/usr/bin:/home/U/.local/bin", "/home/u/.local/bin", $false))
	}
	-join @($cases | ForEach-Object { $expand = if ($_.Count -gt 3) { $_[3] } else { $true }; if (Test-OnPath $_[0] $_[1] $_[2] $expand) { "y" } else { "n" } })' </dev/null 2>&1 ;}
## Defines install.ps1's Test-OnPath and Add-StoredPath from the file and runs the stored PATH
## update over a stand-in registry key. Prints k for a PATH kept, with the already-on line, a for
## one added to, with the Added line and the joined value, and x for anything else, per case.
# shellcheck disable=SC2016  ## pwsh's own variables; pwsh does the expanding.
fPsStoredPath(){ PS_FILE="$1" POWERSHELL_TELEMETRY_OPTOUT=1 pwsh -NoProfile -Command '$ErrorActionPreference = "Stop"
	$ast = [Management.Automation.Language.Parser]::ParseFile($env:PS_FILE, [ref]$null, [ref]$null)
	foreach ($name in "Test-OnPath", "Add-StoredPath") {
		$fn = $ast.Find({ param($n) $n -is [Management.Automation.Language.FunctionDefinitionAst] -and $n.Name -eq $name }, $true)
		if (-not $fn) { "no ${name}"; exit 1 }
		. ([scriptblock]::Create($fn.Extent.Text))
	}
	$env:LOCALAPPDATA = "C:\Users\u\AppData\Local"
	$dir = "C:\Users\u\AppData\Local\Programs\gitsby"
	$script:key = $null; $script:wrote = $null
	function Get-Item([string]$LiteralPath) { $script:key }
	function Set-ItemProperty([string]$LiteralPath, [string]$Name, $Value, $Type) { $script:wrote = "${Name}=${Value}=${Type}" }
	$cases = @(
		@("C:\Windows;%LOCALAPPDATA%\Programs\gitsby", "ExpandString", ""),
		@("C:\Windows;C:\Users\u\AppData\Local\Programs\gitsby\", "String", ""),
		@("C:\Windows;", "String", "PATH=C:\Windows;${dir}=String"),
		@("", "String", "PATH=${dir}=String"))
	-join @($cases | ForEach-Object {
		$c = $_; $script:wrote = $null
		$script:key = [pscustomobject]@{ Value = $c[0]; Kind = $c[1] }
		$script:key | Add-Member ScriptMethod GetValue { param($n, $d, $o) $this.Value }
		$script:key | Add-Member ScriptMethod GetValueKind { param($n) [Microsoft.Win32.RegistryValueKind]$this.Kind }
		$what = Add-StoredPath -keyPath "HKCU:\Environment" -destDir $dir -pathScope account
		if (-not $c[2] -and $what -ceq "${dir} is already on your account PATH." -and $null -eq $script:wrote) { "k" }
		elseif ($c[2] -and $what -ceq "Added ${dir} to your account PATH." -and $script:wrote -ceq $c[2]) { "a" }
		else { "x" }
	})' </dev/null 2>&1 ;}
## Defines install.ps1's Install-Binary from the file and runs its Windows branch over an old
## gitsby.exe in <dir>. <mode> ok lets every move through, fail refuses the move of the staged
## file, and fail2 also refuses moving the old copy back. Prints what's left in <dir>.
# shellcheck disable=SC2016  ## pwsh's own variables; pwsh does the expanding.
fPsReplace(){ mkdir -p "$2"; PS_FILE="$1" PS_DIR="$2" PS_MODE="$3" POWERSHELL_TELEMETRY_OPTOUT=1 pwsh -NoProfile -Command '$ErrorActionPreference = "Stop"
	$fn = [Management.Automation.Language.Parser]::ParseFile($env:PS_FILE, [ref]$null, [ref]$null).Find({ param($n) $n -is [Management.Automation.Language.FunctionDefinitionAst] -and $n.Name -eq "Install-Binary" }, $true)
	if (-not $fn) { "no Install-Binary"; exit 1 }
	. ([scriptblock]::Create($fn.Extent.Text))
	$dest = Join-Path $env:PS_DIR "gitsby.exe"; $src = Join-Path $env:PS_DIR "new.bin"
	Set-Content -LiteralPath $dest -Value old -NoNewline; Set-Content -LiteralPath $src -Value new -NoNewline
	function Move-Item([string]$LiteralPath, [string]$Destination, [switch]$Force) {
		if ($env:PS_MODE -ne "ok" -and ($LiteralPath -match "\.gitsby\.install\." -or ($env:PS_MODE -eq "fail2" -and $LiteralPath -match "\.replaced-"))) { throw "move refused" }
		Microsoft.PowerShell.Management\Move-Item -LiteralPath $LiteralPath -Destination $Destination -Force:$Force
	}
	$err = ""
	try { Install-Binary -source $src -destPath $dest -onWindows $true } catch { $err = $_.Exception.Message }
	$have = if (Test-Path -LiteralPath $dest) { Get-Content -LiteralPath $dest -Raw } else { "none" }
	"dest=$have left=$(@(Get-ChildItem -LiteralPath $env:PS_DIR -Force -Name | Where-Object { $_ -ne "new.bin" }) -join ",") err=$err"' </dev/null 2>&1 ;}
## Succeeds when an installer's version answer, from the command given, is "gitsby installer <date>"
## with the date of the newest entry in the installer's History.
fInstallerDated(){ local inst="$1" newest="" out=""; shift
	newest="$(sed -n 's/^[#[:space:]]*- \([0-9]\{8\}\) JC:.*/\1/p' "${inst}" | sort | tail -n 1)"
	[[ -n "${newest}" ]] || return 1
	out="$("$@")" || return 1
	[[ "${out}" == "gitsby installer ${newest:0:4}-${newest:4:2}-${newest:6:2}" ]] || { echo "got '${out}', History says ${newest}"; return 1; }
}
## Succeeds when every tracked PowerShell file outside legacy/ is plain ASCII. 5.1 reads a file
## with no BOM in the ANSI code page, and a BOM breaks the shebang and survives irm into iex.
fPsAllAscii(){ local f="" n=0
	while IFS= read -r f; do
		n=$((n + 1))
		[[ -z "$(LC_ALL=C tr -d '\000-\177' < "${root}/${f}")" ]] || { echo "not ASCII: ${f}"; return 1; }
	done < <(cd "${root}" && git ls-files -- '*.ps1' '*.psm1' '*.psd1' ':!legacy/')
	((n > 0))
}
## Succeeds when the text after a WARNING, NOTE, Note, Error, SKIP or FAIL label in the pipeline
## scripts and installers starts with a capital. A tool's name or a path after the label stays as
## it is spelled. test.bash is left out, since its fixtures copy other tools' output.
fLabelsCapitalized(){ local f="" line="" word="" n=0 bad=0
	local -a asIs=(docker markdownlint ruff staticcheck golangci-lint govulncheck pip-audit git gh)
	while IFS= read -r f; do
		while IFS= read -r line; do
			[[ "${line}" =~ ^[[:space:]]*# ]] && continue
			[[ "${line}" =~ (WARNING|NOTE|Note|Error|SKIP|FAIL):\ +([^ ]+) ]] || continue
			n=$((n + 1)); word="${BASH_REMATCH[2]}"
			[[ "${word}" =~ ^[a-z] && ! "${word}" =~ [/.] && " ${asIs[*]} " != *" ${word} "* ]] || continue
			echo "lower case after its label: ${f}: ${line#"${line%%[![:space:]]*}"}"; bad=1
		done < "${root}/${f}"
	done < <(cd "${root}" && git ls-files -- 'cicd/*.bash' 'cicd/*.ps1' install.bash install.ps1 ':!cicd/test.bash')
	((n > 0 && bad == 0))
}
## Succeeds when every fDie message in the pipeline scripts, and every error a utility script
## prints after its own name, starts with a capital. fDie adds its label inside, so this reads
## the callers. Skip and fail helpers in the utilities count too. A tool's, script's or option's
## name, or a path, stays as it is spelled. test.bash and the shared n8git script are left out.
fFailedCapitalized(){ local f="" line="" word="" names="" n=0 bad=0; local -a more=()
	local -a asIs=(docker markdownlint ruff staticcheck golangci-lint govulncheck pip-audit git gh go gofmt
		shellcheck goversioninfo icotool origin "origin's" py_compile)
	names="$(cd "${root}" && git ls-files -- 'cicd/utility/*' | sed 's|.*/||; s|\.[a-z0-9]*$||' | sort -u | paste -sd '|' -)"
	## An empty list leaves an empty alternative below, which macOS can't compile, so nothing after a name gets read.
	[[ -n "${names}" ]] || { echo "read no utility names"; return 1; }
	IFS='|' read -ra more <<< "${names}"; asIs+=("${more[@]}")
	while IFS= read -r f; do
		while IFS= read -r line; do
			[[ "${line}" =~ ^[[:space:]]*# ]] && continue
			if [[ "${line}" =~ fDie\ +[\"\']([^\ \"\']+) ]] \
				|| [[ "${line}" =~ (^|[\"\' ])(${names}|\$\{0##\*/\}):\ +([^\ \"\']+) ]] \
				|| [[ "${f}" == cicd/utility/* && "${line}" =~ (fSkip|fail)\ *\(?f?[\"\']([^\ \"\']+) ]]; then
				word="${BASH_REMATCH[-1]}"
			else continue; fi
			n=$((n + 1)); word="${word%%[:,;.]}"
			[[ "${word}" =~ ^[a-z] && ! "${word}" =~ [/.] && " ${asIs[*]} " != *" ${word} "* ]] || continue
			echo "lower case after its label: ${f}: ${line#"${line%%[![:space:]]*}"}"; bad=1
		done < "${root}/${f}"
	done < <(cd "${root}" && git ls-files -- 'cicd/*.bash' 'cicd/*.sh' 'cicd/*.ps1' 'cicd/*.py' ':!cicd/test.bash' ':!cicd/utility/n8git_*')
	((n > 0 && bad == 0))
}
## Succeeds when every paste in the scripts names its input. BSD paste has no stdin default, and with no file it prints its usage and nothing else.
fPasteNamesInput(){ local hits="" re=$'pas[t]e[[:space:]]+-s(d[[:space:]]*(\'[^\']*\'|[^[:space:]\')]+))?[[:space:]]*([)|;"\\\\]|$)'
	grep -qE -- "${re}" <<< "x=\"\$(sort | pas""te -sd ' ')\"" || { echo "the pattern misses a known bad line"; return 1; }
	hits="$(cd "${root}" && git grep -nE -- "${re}" -- '*.bash' '*.sh' ':!legacy/')" || true
	[[ -z "${hits}" ]] || { echo "${hits}"; return 1; }
}
## Runs a command with a paste first on PATH that refuses to read stdin unless given '-', as BSD paste does.
fWithBsdPaste(){ local PATH="${work}/bsd-paste:${PATH}"; "$@" ;}
## Succeeds when install.bash's --help names every option its argument loop takes.
fBashHelpNamesAll(){ local inst="$1" help="" opts="" opt=""
	help="$(bash "${inst}" --help)"
	opts="$(sed -n '/^[[:space:]]*while \[\[ \$# -gt 0 \]\]; do/,/^[[:space:]]*done/p' "${inst}" | sed -n 's/^[[:space:]]*\(-[^)]*\)).*/\1/p' | tr '|' '\n' | sed 's/=\*$//')"
	[[ -n "${opts}" ]] || return 1
	while IFS= read -r opt; do
		grep -qE -- "(^|[ ,])${opt}([ ,=]|\$)" <<< "${help}" || { echo "not in --help: ${opt}"; return 1; }
	done <<< "${opts}"
}
## Succeeds when no line-boundary cut of install.bash short of its last line, piped to bash as the
## one-liner does, asks for anything or installs anything. <dir> has the stub curl, sums and asset.
fBashCutRunsNothing(){ local inst="$1" dir="$2" cut="$2/cut" lines=0 n=0
	lines="$(wc -l < "${inst}")"; mkdir -p "${cut}"
	((lines > 10)) || return 1
	for ((n = 1; n < lines; n++)); do
		: > "${cut}/calls"
		head -n "${n}" "${inst}" | env HOME="${cut}/home" PATH="${dir}/bin:${PATH}" FAKE_CALLS="${cut}/calls" \
			FAKE_SUMS="${dir}/SHA256SUMS" FAKE_ASSET="${dir}/asset" bash -s -- -y >/dev/null 2>&1 || true
		if [[ -s "${cut}/calls" || -e "${cut}/home" ]]; then echo "cut after line ${n} ran"; return 1; fi
	done
}
## A release list the way GitHub's API sends one, newest first: an author block ahead of the tag,
## then the pre-release flag, then each asset with an uploader block and its download URL. The
## braces and commas in the URLs are GitHub's too. Each argument is TAG:PRERELEASE:ASSET,ASSET,...
fReleaseList(){ local spec="" relTag="" relPre="" relAssets="" relAsset="" firstRel=1 firstAsset=1
	printf '[\n'
	for spec in "$@"; do
		relTag="${spec%%:*}"; relPre="${spec#*:}"; relAssets="${relPre#*:}"; relPre="${relPre%%:*}"
		((firstRel)) || printf '  },\n'; firstRel=0
		printf '  {\n    "upload_url": "https://uploads.github.com/repos/yottacore/gitsby/releases/1/assets{?name,label}",\n    "author": {\n      "login": "someone",\n      "following_url": "https://api.github.com/users/someone/following{/other_user}"\n    },\n'
		printf '    "tag_name": "%s",\n    "name": "%s",\n    "prerelease": %s,\n    "assets": [\n' "${relTag}" "${relTag}" "${relPre}"
		firstAsset=1
		for relAsset in ${relAssets//,/ }; do
			((firstAsset)) || printf '      },\n'; firstAsset=0
			printf '      {\n        "name": "%s",\n        "uploader": {\n          "login": "someone"\n        },\n' "${relAsset}"
			printf '        "browser_download_url": "https://github.com/yottacore/gitsby/releases/download/%s/%s"\n' "${relTag}" "${relAsset}"
		done
		((firstAsset)) || printf '      }\n'
		printf '    ]\n'
	done
	((firstRel)) || printf '  }\n'
	printf ']\n'
}
## Succeeds when the command's output, both streams, starts and ends on a blank line.
fFramed(){ local out=""; out="$("$@" 2>&1; printf x)"; out="${out%x}"; [[ "${out}" == $'\n'* && "${out}" == *$'\n\n' ]] ;}
## Succeeds when the first output line matching <pattern> has a blank line either side of it.
fBlankAround(){ local pat="$1"; shift; { "$@" 2>&1 || true; } | tr -d '\r' | PAT="${pat}" awk '
	seen && !found { found = 1; ok = ok && $0 == "" }
	$0 ~ ENVIRON["PAT"] && !seen { seen = 1; ok = NR > 1 && prev == "" }
	{ prev = $0 }
	END { exit !(found && ok) }' ;}
## Succeeds when the first output line matching <pattern> has a blank line after it.
fBlankAfter(){ local pat="$1"; shift; { "$@" 2>&1 || true; } | tr -d '\r' | PAT="${pat}" awk '
	seen && !found { found = 1; ok = $0 == "" }
	$0 ~ ENVIRON["PAT"] { seen = 1 }
	END { exit !(found && ok) }' ;}
## Looks for a UTF-16 string in a binary by dropping the NULs. 0 found, 1 read to the end and
## not found, 2 not read. The C locale on both: under UTF-8, macOS tr and grep stop at the first
## byte that isn't text, and a check expecting no match then passes having read nothing.
fBinHas(){ local -a st; LC_ALL=C tr -d '\000' < "$1" | LC_ALL=C grep -aqF -- "$2"; st=("${PIPESTATUS[@]}")
	if [[ "${st[1]}" == 0 ]]; then return 0; fi
	if [[ "${st[0]}" == 0 && "${st[1]}" == 1 ]]; then return 1; fi
	return 2 ;}
fBinLacks(){ local rc=0; fBinHas "$@" || rc=$?; [[ "${rc}" == 1 ]] ;}
## Probes ran together when every one of them, <count> in all, started before any ended. Reads
## the log the fake-meet stub writes.
fAllMet(){ local word="" ended="" total=0 before=0
	while read -r word _; do
		if [[ "${word}" == end ]]; then ended=1
		elif [[ "${word}" == start ]]; then total=$((total + 1)); [[ -n "${ended}" ]] || before=$((before + 1)); fi
	done < "$1"
	[[ "${total}" == "$2" && "${before}" == "$2" ]] ;}
fAssertPlan(){    local desc="$1"; local pat="$2"; shift 2; local out=""; out="$("$@" 2>&1 || true)"
	if     grep -qE -- "${pat}" <<< "$(fPlanOf <<< "${out}")"; then fOk "${desc}"; else fFail "${desc}"; fi; }
fAssertNotPlan(){ local desc="$1"; local pat="$2"; shift 2; local out=""; out="$("$@" 2>&1 || true)"
	if ! grep -qE -- "${pat}" <<< "$(fPlanOf <<< "${out}")"; then fOk "${desc}"; else fFail "${desc}"; fi; }
## Succeeds when the plan line matching <pattern> is the step that ran: the same text, announced.
fPlanRan(){ local pat="$1"; shift; local out="" line=""; out="$("$@" 2>&1 || true)"
	line="$(grep -m1 -E -- "${pat}" <<< "$(fPlanOf <<< "${out}")" || true)"; line="${line#"${line%%[! ]*}"}"; line="${line% \*}"
	[[ -n "${line}" ]] && grep -qxF -- "[ ${line} ... ]" <<< "${out}" ;}
## Succeeds when the command passes in <dir> and the last checkout its plan shows names the
## branch the run ended on.
fPlanEnds(){ local dir="$1"; shift; local out="" line="" want="" w=""; local -a words=()
	out="$("$@" 2>&1)" || return 1
	line="$(fPlanOf <<< "${out}" | awk '/^ +git checkout /{l=$0} END{print l}')"; line="${line% \*}"
	read -ra words <<< "${line}"; [[ ${#words[@]} -gt 2 ]] || return 1
	want="${words[-1]}"
	for w in "${!words[@]}"; do [[ "${words[w]}" != -b ]] || want="${words[w+1]}"; done
	[[ "$(git -C "${dir}" branch --show-current)" == "${want}" ]] ;}

## Fixture: bare origin with an initial commit on main, plus two clones.
fMakeFixture(){
	local -r fixDir="$1"
	mkdir -p "${fixDir}"
	origin="${fixDir}/origin.git"; cloneA="${fixDir}/a"; cloneB="${fixDir}/b"
	git init --quiet --bare -b main "${origin}"
	git clone --quiet "${origin}" "${cloneA}" 2>/dev/null
	(
		cd "${cloneA}"
		echo one > file1.txt
		git add --all; git commit --quiet -m "initial"
		git push --quiet -u origin main
	)
	git clone --quiet "${origin}" "${cloneB}"
}

## The pre-push gate's fixture: the real pipeline engine and its config, with every tool and
## harness it calls replaced by a stub that logs its own command line and fails when a marker
## file of its name exists. The checks then see which steps a mode runs, and where it stops.
## $1 the stub, $2 its marker name, $3 a line run before the verdict.
fGateStub(){
	fStub "$1" <<-EOF
		#!/usr/bin/env bash
		printf '%s\n' "\$(basename "\$0") \$*" >> '${gateCalls}'
		${3:-}
		[[ ! -e "${gateFail}/$2" ]]
	EOF
}
fMakeGateFixture(){
	local s
	mkdir -p "${gateDir}/cicd/utility/include" "${gateDir}/cicd/utility/demo" "${gateDir}/cicd/container/markdownlint" "${gateDir}/bin" "${gateDir}/home" "${gateDir}/src-go" "${gateFail}"
	cp "${root}/cicd/cicd.bash" "${root}/cicd/config.bash" "${gateDir}/cicd/"
	cp "${root}/cicd/container/Dockerfile" "${root}/cicd/container/requirements.txt" "${gateDir}/cicd/container/"
	cp "${root}/cicd/container/markdownlint/package.json" "${root}/cicd/container/markdownlint/package-lock.json" "${gateDir}/cicd/container/markdownlint/"
	cp "${root}/cicd/utility/include/gfs-rotate.bash" "${root}/cicd/utility/include/go-test-lines.bash" "${root}/cicd/utility/include/image-go.bash" "${root}/cicd/utility/include/safe-rm.bash" "${root}/cicd/utility/include/safe-rm.sh" "${gateDir}/cicd/utility/include/"
	## Empty, so the lint globs and PY_LINT_FILES resolve, and stage 6 finds a scenario.
	: > "${gateDir}/install.bash"; : > "${gateDir}/install.ps1"; : > "${gateDir}/cicd/utility/demo/gen-demo-gif.py"
	: > "${gateDir}/cicd/utility/codeql-findings.py"; : > "${gateDir}/src-go/go.mod"; : > "${gateDir}/src-go/main.go"
	: > "${gateDir}/cicd/utility/run-latest.ps1"
	## --list reads the suites through it.
	cp "${root}/cicd/utility/test-id.bash" "${gateDir}/cicd/utility/"
	cp "${root}/PSScriptAnalyzerSettings.psd1" "${root}/ruff.toml" "${gateDir}/"
	: > "${gateDir}/cicd/utility/demo/demo-scenario.toml"
	echo "# Fixture" > "${gateDir}/README.md"
	for s in test fuzz parity; do fGateStub "${gateDir}/cicd/${s}.bash" "${s}"; done
	## Says which image it was handed, if any.
	fGateStub "${gateDir}/cicd/remote-tests.bash" remote-tests "[[ -z \"\${GITSBY_CICD_IMAGE:-}\" ]] || printf 'image=%s run=%s\\n' \"\${GITSBY_CICD_IMAGE}\" \"\${GITSBY_CICD_RUN:-}\" >> '${gateCalls}'"
	for s in gen-winres backlog-check spawn-count; do fGateStub "${gateDir}/cicd/utility/${s}.bash" "${s}"; done
	fGateStub "${gateDir}/cicd/utility/demo/demo-repo.bash" demo-repo
	## Writes the joined file, so stage 7 has a build to remove.
	fGateStub "${gateDir}/cicd/utility/macho-universal.bash" macho-universal ": > \"\${1:-/dev/null}\""
	## Says which files it was told to commit, when it was told.
	fGateStub "${gateDir}/cicd/utility/n8git_backup-and-publish" n8git_backup-and-publish "[[ ! -v GIT_BACKUP_AND_PUBLISH_PATHS ]] || printf 'paths=[%s]\\n' \"\${GIT_BACKUP_AND_PUBLISH_PATHS}\" >> '${gateCalls}'"
	for s in markdownlint golangci-lint govulncheck ruff pip-audit; do fGateStub "${gateDir}/bin/${s}" "${s}"; done
	## Says what GOFLAGS it was handed.
	## 'staticcheck-tests' fails only the run without the tests.
	fGateStub "${gateDir}/bin/staticcheck" staticcheck "printf 'staticcheck GOFLAGS=%s\\n' \"\${GOFLAGS:-}\" >> '${gateCalls}'
		[[ \"\${1:-}\" != -tests=false || ! -e '${gateFail}/staticcheck-tests' ]] || exit 1"
	## A build leaves its -o file. 'docker-run' fails a run, 'docker-hang' stalls one. 'images',
	## 'vols' and 'running' are what it lists, 'modprune' what the prune prints; 'docker-noimage'
	## and 'docker-novol' say none.
	fGateStub "${gateDir}/bin/docker" docker "if [[ ! -e '${gateFail}/docker' ]]; then o=''; for a in \"\$@\"; do [[ \"\${o}\" != 1 ]] || : > \"\${a}\"; o=''; [[ \"\${a}\" != -o ]] || o=1; done; fi
		[[ \"\${1:-} \${2:-} \${3:-}\" != 'image ls gitsby-cicd' ]] || cat '${gateFail}/images' 2>/dev/null || true
		[[ \"\${1:-}\" != run || ! -e '${gateFail}/docker-hang' ]] || { : > '${gateFail}/hung'; sleep 5; }
		[[ \"\${1:-}\" != run || ! -e '${gateFail}/docker-run' ]] || exit 1
		[[ \"\${1:-} \${2:-}\" != 'image inspect' || ! -e '${gateFail}/docker-noimage' ]] || exit 1
		[[ \"\${1:-} \${2:-}\" != 'volume inspect' || ! -e '${gateFail}/docker-novol' ]] || exit 1
		[[ \"\${1:-} \${2:-}\" != 'volume ls' ]] || cut -d' ' -f1 '${gateFail}/vols' 2>/dev/null || true
		[[ \"\${1:-} \${2:-} \${3:-}\" != 'system df -v' ]] || cat '${gateFail}/vols' 2>/dev/null || true
		[[ \"\${1:-} \${2:-}\" != 'ps -q' ]] || cat '${gateFail}/running' 2>/dev/null || true
		[[ \"\${1:-}\" != run || \" \$* \" != *-modprune\ * ]] || cat '${gateFail}/modprune' 2>/dev/null || true"
	## The demo generator writes a gif header to its --out, and 'gifsicle -O3 IN -o OUT' copies.
	## Pillow's version is the 'pillow' marker's. Copying the demo's libraries for CodeQL leaves
	## one file.
	fGateStub "${gateDir}/bin/python3" python3 "o=''; for a in \"\$@\"; do [[ \"\${o}\" != 1 ]] || printf GIF89a > \"\${a}\"; o=''; [[ \"\${a}\" != --out ]] || o=1; done
		[[ \"\${1:-}\" != -c || \"\${2:-}\" != *PIL.__version__* ]] || cat '${gateFail}/pillow' 2>/dev/null || true
		[[ \"\${1:-}\" != -c || \"\${2:-}\" != *dpkg-query* ]] || { mkdir -p \"\${3}/PIL\" && : > \"\${3}/PIL/Image.py\"; }
		[[ \"\${1:-}\" != */codeql-findings.py || ! -e '${gateFail}/codeql-findings' ]] || exit 1"
	## CodeQL writes its report to --output=, and says nothing when asked its version. A database
	## names the OS it was made for on a line of its own, and each .py file under its root on one more.
	fGateStub "${gateDir}/bin/codeql" codeql "[[ \"\${1:-}\" != version ]] || exit 0; [[ \"\${2:-}\" != create ]] || printf 'GOOS=%s\\n' \"\${GOOS:-}\" >> '${gateCalls}'; for a in \"\$@\"; do [[ \"\${a}\" != --output=* ]] || printf '{}' > \"\${a#--output=}\"; done
		for a in \"\$@\"; do [[ \"\${a}\" != --source-root=* ]] || (cd \"\${a#--source-root=}\" && find . -name '*.py' | sort | sed 's/^/py: /') >> '${gateCalls}'; done"
	fGateStub "${gateDir}/bin/gifsicle" gifsicle "cp -f -- \"\${2:-}\" \"\${4:-}\""
	## The memory scope runs what follows its options, and choom what follows --. 'systemd-run'
	## fails it, as on a box without a user systemd, and 'systemd-run-props' fails any call with a
	## property, as an older systemd does with one it doesn't know.
	fGateStub "${gateDir}/bin/systemd-run" systemd-run "[[ ! -e '${gateFail}/systemd-run' ]] || exit 1
		[[ ! -e '${gateFail}/systemd-run-props' || \" \$* \" != *' -p '* ]] || { echo 'Unknown assignment: OOMPolicy=continue' >&2; exit 1; }
		while ((\$#)); do case \"\$1\" in -p) shift 2 ;; -*) shift ;; *) break ;; esac; done; exec \"\$@\""
	fGateStub "${gateDir}/bin/choom" choom "while ((\$#)); do case \"\$1\" in -n) shift 2 ;; --) shift; break ;; *) break ;; esac; done; exec \"\$@\""
	## The probe answers yes whatever the marker says, so a failure is the tool's finding and
	## not "not installed". pwsh probes for its module in the same call as the lint, and exits 3
	## when it has none.
	fGateStub "${gateDir}/bin/shellcheck" shellcheck "[[ \"\${1:-}\" != --version ]] || exit 0"
	fGateStub "${gateDir}/bin/pwsh" pwsh "[[ ! -e '${gateFail}/pwsh-nomodule' ]] || exit 3"
	## gofmt reports by listing files, exiting 0 either way; the engine reads the list.
	fGateStub "${gateDir}/bin/gofmt" gofmt "if [[ -e '${gateFail}/gofmt' ]]; then echo main.go; fi; exit 0"
	## go fails by subcommand (go-vet, go-test, go-build); 'version -m' names no module; a build
	## leaves its -o file. The soak needs its rounds ('soak' fails, 'soak-skip' skips). 'hang'
	## stalls go vet. 'test ... -list' names one fuzz target.
	fGateStub "${gateDir}/bin/go" "go-\${1:-}" "[[ \"\${1:-}\" != version ]] || exit 0
		[[ \"\${1:-}\" != test || \" \$*\" != *' -list '* ]] || echo FuzzA
		[[ \"\${1:-}\" != vet || ! -e '${gateFail}/hang' ]] || { : > '${gateFail}/hung'; sleep 5; }
		if [[ ! -e \"${gateFail}/go-\${1:-}\" ]]; then o=''; for a in \"\$@\"; do [[ \"\${o}\" != 1 ]] || : > \"\${a}\"; o=''; [[ \"\${a}\" != -o ]] || o=1; done; fi
		if [[ -n \"\${GITSBY_SOAK_ROUNDS:-}\" ]]; then
			if [[ -e '${gateFail}/soak-skip' ]]; then echo '--- SKIP: TestSoak (0.00s)'; exit 0; fi
			if [[ -e '${gateFail}/soak' ]]; then echo '--- FAIL: TestSoak (0.00s)'; exit 1; fi
			echo '--- PASS: TestSoak (0.00s)'; echo 'heap in use: 1 -> 1' > \"\${GITSBY_SOAK_OUT}/soak.txt\"
		fi"
}
## The fixture's engine with the stubs first on PATH. HOME is the fixture's as well: the engine
## puts ~/.local/bin ahead of PATH, and a real markdownlint there would answer for the stub.
## The suite may itself run in the container, so the engine's marker for that is set only when
## a check asks for it. So is the memory scope, which the box's CICD_MEM_CAP doesn't reach.
fGateRun(){ (
	if [[ -n "${gateNested:-}" ]]; then export GITSBY_CICD_IN_CONTAINER=1; else unset GITSBY_CICD_IN_CONTAINER; fi
	if [[ -n "${gateScope:-}" ]]; then unset GITSBY_CICD_MEM_SCOPE; else export GITSBY_CICD_MEM_SCOPE=fixture; fi
	if [[ -n "${gateMemCap:-}" ]]; then export CICD_MEM_CAP="${gateMemCap}"; else unset CICD_MEM_CAP; fi
	## A run's folder follows TMPDIR then, as each check sets it, and never the box's own.
	if [[ -n "${gateHostTemp:-}" ]]; then export HOST_TEMP="${gateHostTemp}"; else unset HOST_TEMP; fi
	cd "${gateDir}" && HOME="${gateDir}/home" PATH="${gateDir}/bin:${PATH}" ./cicd/cicd.bash "$@"
) ;}
## True when the run exits with exactly $1. An unknown option exits 2, so a plain nonzero test
## would pass a build that never heard of the option. Output goes to ${gateOut}, and the calls
## log starts empty.
fGateStatus(){
	local want="$1" rc=0
	shift
	: > "${gateCalls}"
	fGateRun "$@" </dev/null >"${gateOut}" 2>&1 || rc=$?
	[[ "${rc}" == "${want}" ]]
}
## As above, and the output matches the extended regex $2.
fGateSays(){ local want="$1" pat="$2"; shift 2; fGateStatus "${want}" "$@" && grep -qE -- "${pat}" "${gateOut}" ;}
## fGateSays on --gate, for the fixture with the real pwsh. The module dir is the caller's.
fGatePwshSays(){ PSModulePath="${gatePsModules}" fGateSays "$1" "$2" --no-container --gate ;}
## True when every extended regex given matches a line of the calls log.
fGateCalled(){ local p; for p in "$@"; do grep -qE -- "${p}" "${gateCalls}" || return 1; done; return 0 ;}
fGateNested(){ gateNested=1 fGateSays 2 'already in the container' -y --container ;}
## The image does stages 1-4, so none of them may run a second time out here.
fGateContainerRun(){
	fGateSays 0 'OK: the container run' -y --no-fuzz --no-demogif --no-remote --no-sync --no-publish --no-dogfood \
		&& fGateCalled '^docker run .* -y --no-sync --no-dogfood --no-remote --no-publish --no-fuzz --no-demogif$' \
		&& ! fGateCalled '^go (vet|build|test)' && ! fGateCalled '^(test|parity|fuzz|spawn-count)\.bash' \
		&& grep -qF 'Container ...........: lint, tests, fuzz, compatibility and the demo gif in ' "${gateOut}" \
		&& ! grep -qE 'Starting (Lint|Build|Fuzz|Backwards)' "${gateOut}"
}
## The container has the run's folder in its name and a label, and the output names it, so
## one run can be found and stopped among other projects' containers.
fGateContainerName(){
	local name=""
	fGateSays 0 'OK: the container run' -y --no-fuzz --no-demogif --no-remote --no-sync --no-publish --no-dogfood || return 1
	name="$(sed -n 's/^as container \(gitsby-[0-9]\{8\}-[0-9]\{6\}_[0-9]\{3\}-checks\)$/\1/p' "${gateOut}")"
	[[ -n "${name}" ]] && grep -qF -- "--name ${name} --label dev.project=gitsby --label dev.run=${name:7:19} " "${gateCalls}"
}
## nice stops at the docker client, so the run in there gets the core budget as its quota and a
## low weight, and the box's core count to work its own budget out from.
fGateContainerQuota(){
	fGateSays 0 'OK: the container run' -y --no-fuzz --no-demogif --no-remote --no-sync --no-publish --no-dogfood \
		&& fGateCalled '^docker run --rm --init --name gitsby-[^ ]+ --label [^ ]+ --label [^ ]+ --cpus [1-9][0-9]* --cpu-shares 256 -e GITSBY_CICD_CPUS=[1-9][0-9]* ' \
		&& grep -qE '^Cores \.+: [1-9][0-9]* of [1-9][0-9]*, [1-9][0-9]* for the hard steps' "${gateOut}"
}
## Every container a run starts gets the memory cap with no swap, first in line for the OOM
## killer: a third of the RAM, 4g to 32g, or CICD_MEM_CAP. none drops it. Anything else stops the
## run before it starts one, and what the value has in it never runs. $1 the cap the calls pass, or
## none.
fGateMemCapCalls(){
	local runs=""
	runs="$(grep '^docker run ' "${gateCalls}")" || return 1
	[[ "$(grep -c . <<< "${runs}")" -ge 3 ]] || return 1
	if [[ "$1" == none ]]; then grep -qE -- ' --(memory|memory-swap|oom-score-adj) ' <<< "${runs}" && return 1
	else grep -vqF -- " --memory $1 --memory-swap $1 --oom-score-adj 1000 --user " <<< "${runs}" && return 1; fi
	return 0
}
fGateMemCap(){
	local rc=0 kb="" def=0 bad="" args=(-y --no-fuzz --no-demogif --no-sync --no-publish)
	kb="$(awk '/^MemTotal:/ { print $2 }' /proc/meminfo)"
	def=$(( kb / 3 / 1048576 )); (( def <= 32 )) || def=32; (( def >= 4 )) || def=4
	mkdir -p "${gateDir}/home/.local/bin"
	fGateSays 0 'PASS Remote tests \]$' "${args[@]}" && fGateMemCapCalls "${def}g" || rc=1
	gateMemCap=7G fGateSays 0 'PASS Remote tests \]$' "${args[@]}" && fGateMemCapCalls 7g || rc=1
	gateMemCap=none fGateSays 0 'PASS Remote tests \]$' "${args[@]}" && fGateMemCapCalls none || rc=1
	for bad in 24gb -1g 0 "1[\$(: > ${gateFail}/memcap-ran)]"; do
		gateMemCap="${bad}" fGateSays 1 "^\[ FAILED: CICD_MEM_CAP '.+' isn't a size like 24g, or none \]\$" "${args[@]}" \
			&& ! fGateCalled '^docker run ' '^(systemd-run|choom) ' && [[ ! -e "${gateFail}/memcap-ran" ]] || rc=1
	done
	((rc == 0))
}
## The run goes in a user scope with the same cap, once, where systemd-run --user works, and runs
## as before where it doesn't, with none, in the image, or for --list.
fGateMemScope(){
	local rc=0 q=(--no-container --backlog-run-quick lint)
	local want="^systemd-run --user --scope --quiet -p MemoryMax=7G -p MemorySwapMax=0 -p OOMPolicy=continue choom -n 1000 -- bash ${gateDir}/cicd/cicd\.bash --no-container --backlog-run-quick lint\$"
	local probe='^systemd-run --user --scope --quiet -p MemoryMax=7G -p MemorySwapMax=0 -p OOMPolicy=continue true$'
	gateScope=1 gateMemCap=7g fGateSays 0 'backlog quick run: passed\.' "${q[@]}" \
		&& fGateCalled "${probe}" "${want}" '^choom -n 1000 -- bash ' \
		&& [[ "$(grep -c '^systemd-run .*MemoryMax=.* choom ' "${gateCalls}")" == 1 ]] || rc=1
	: > "${gateFail}/systemd-run"
	gateScope=1 gateMemCap=7g fGateSays 0 'backlog quick run: passed\.' "${q[@]}" \
		&& fGateCalled "${probe}" && ! fGateCalled '^choom ' || rc=1
	rm -f -- "${gateFail:?}/systemd-run"
	gateScope=1 gateMemCap=none fGateSays 0 'backlog quick run: passed\.' "${q[@]}" && ! fGateCalled '^(systemd-run|choom) ' || rc=1
	gateScope=1 gateNested=1 fGateSays 0 'backlog quick run: passed\.' --backlog-run-quick lint && ! fGateCalled '^(systemd-run|choom) ' || rc=1
	gateScope=1 fGateStatus 0 --list && ! fGateCalled '^(systemd-run|choom) ' || rc=1
	((rc == 0))
}
## The probe passes the run's properties, so a systemd that refuses one runs as before, uncapped,
## rather than failing at the re-exec.
fGateMemScopeProbe(){
	local rc=0 q=(--no-container --backlog-run-quick lint)
	: > "${gateFail}/systemd-run-props"
	gateScope=1 gateMemCap=7g fGateSays 0 'backlog quick run: passed\.' "${q[@]}" \
		&& fGateCalled '^systemd-run .* -p OOMPolicy=continue true$' && ! fGateCalled '^choom ' || rc=1
	rm -f -- "${gateFail:?}/systemd-run-props"
	((rc == 0))
}
## A size with no unit is bytes to docker and MemoryMax, and one under 1g can't hold a build, so
## both stop the run before it starts anything. The floor is the same in each unit.
fGateMemCapUnit(){
	local rc=0 bad="" args=(-y --no-fuzz --no-demogif --no-sync --no-publish)
	mkdir -p "${gateDir}/home/.local/bin"
	gateMemCap=512 fGateSays 1 "^\[ FAILED: CICD_MEM_CAP '512' isn't a size like 24g, or none \]\$" "${args[@]}" \
		&& ! fGateCalled '^docker run ' '^(systemd-run|choom) ' || rc=1
	for bad in 1023m 1048575k 512M; do
		gateMemCap="${bad}" fGateSays 1 "^\[ FAILED: CICD_MEM_CAP '${bad}' is under 1g, too little for a run \]\$" "${args[@]}" \
			&& ! fGateCalled '^docker run ' '^(systemd-run|choom) ' || rc=1
	done
	gateMemCap=1024M fGateSays 0 'PASS Remote tests \]$' "${args[@]}" && fGateMemCapCalls 1024m || rc=1
	gateMemCap=1048576k fGateSays 0 'PASS Remote tests \]$' "${args[@]}" && fGateMemCapCalls 1048576k || rc=1
	((rc == 0))
}
## --quick is handed to the run in there, which is where it skips the suite.
fGateContainerQuick(){
	fGateSays 0 'OK: the container run' -y --quick --no-sync --no-publish --no-dogfood \
		&& fGateCalled '^docker run .* -y --no-sync --no-dogfood --no-remote --no-publish --quick --no-demogif$' \
		&& ! fGateCalled '^(test|parity|fuzz|spawn-count)\.bash'
}
## The demo renders in there too, with the gif's archive mounted, and never out here.
fGateContainerDemo(){
	fGateSays 0 '^Container \.+: .*the demo gif in ' -y --no-sync --no-publish --no-dogfood --no-remote --no-fuzz \
		&& ! grep -qF 'Starting Demo gif' "${gateOut}" \
		&& fGateCalled '^docker run .*/private/demo/gif:.* -y --no-sync --no-dogfood --no-remote --no-publish --no-fuzz$' \
		&& ! fGateCalled '^(python3 .*gen-demo-gif|gifsicle)'
}
## Dogfood's builds and stage 7's come from the image's Go, and the harness is handed the image
## for its own. Copying into place stays here. The dest is the fixture home's fallback dir.
fGateContainerBuilds(){
	local rc=0 img='gitsby-cicd:[0-9a-f]{12}' src="${gateDir}/src-go"
	mkdir -p "${gateDir}/home/.local/bin"
	fGateSays 0 'Step [0-9]+ of [0-9]+; PASS Remote tests \]$' -y --no-fuzz --no-demogif --no-sync --no-publish \
		&& fGateCalled "^docker run --rm --init --name gitsby-[0-9]{8}-[0-9]{6}_[0-9]{3}-go-build-[0-9]+ --label dev\.project=gitsby --label dev\.run=[0-9]{8}-[0-9]{6}_[0-9]{3} --cpus [1-9][0-9]* --cpu-shares 256 .* -e CGO_ENABLED=0 -e GOAMD64=v1 -e GOOS=linux -e GOARCH=amd64 -w ${src} ${img} nice -n 19 go build .* -o ${src}/gitsby-linux-amd64 \.\$" \
			"^docker run .* -e GOOS=darwin -e GOARCH=amd64 -w ${src} ${img} nice -n 19 go build " "^docker run .* -e GOOS=darwin -e GOARCH=arm64 -w ${src} ${img} nice -n 19 go build " \
			"^docker run .* -e GOOS=freebsd -e GOARCH=amd64 -w ${src} ${img} nice -n 19 go build " "^image=${img} run=[0-9]{8}-[0-9]{6}_[0-9]{3}\$" \
		&& ! fGateCalled '^go build' && [[ -f "${gateDir}/home/.local/bin/gitsby" ]] \
		&& grep -qF 'OK: installed (linux/amd64) -> '"${gateDir}/home/.local/bin/gitsby" "${gateOut}" || rc=1
	rm -f -- "${gateDir:?}/home/.local/bin/gitsby"; rmdir "${gateDir}/home/.local/bin" "${gateDir}/home/.local" 2>/dev/null || true
	return "${rc}"
}
## --quick's cross-builds of the Unix boxes' targets as well.
fGateContainerQuickBuilds(){
	fGateSays 0 'OK: cross-built ' -y --quick --no-sync --no-publish --no-dogfood \
		&& fGateCalled '^docker run .* -e GOOS=freebsd -e GOARCH=amd64 .* gitsby-cicd:[0-9a-f]{12} nice -n 19 go build ' '^docker run .* -e GOOS=linux -e GOARCH=arm64 .* go build ' \
		&& ! fGateCalled '^go build'
}
## --no-container builds them here, an image left in the caller's environment included, and
## hands the harness none.
fGateHereBuilds(){
	GITSBY_CICD_IMAGE=stale fGateSays 0 'Step [0-9]+ of [0-9]+; PASS Remote tests \]$' -y --no-container --no-fuzz --no-demogif --no-sync --no-publish --no-dogfood \
		&& fGateCalled '^go build .* -o .*/src-go/gitsby-darwin-universal-amd64 \.$' '^go build .* -o .*/src-go/gitsby-freebsd-amd64 \.$' \
		&& ! fGateCalled '^docker ' && ! fGateCalled '^image='
}
fGateFullRun(){
	fGateSays 0 'CI/CD: done\.' -y --no-container --no-fuzz --no-demogif --no-remote --no-sync --no-publish --no-dogfood \
		&& fGateCalled '^go vet' '^go build' '^go test -race' '^test\.bash' '^parity\.bash' && ! fGateCalled '^docker '
}
## --quick keeps what fits in about 10 minutes, the suite and the native fuzzing included, and drops
## the gif, CodeQL and what reaches a host other than origin.
fGateQuickRun(){
	fGateSays 0 'CI/CD: done\.' -y --no-container --quick --no-sync --no-publish --no-dogfood \
		&& fGateCalled '^go vet' '^go build' '^go test -race' '^test\.bash' '^fuzz\.bash' '^go test -p [0-9]+ -list Fuzz' '^spawn-count\.bash' '^parity\.bash' \
		&& ! grep -qE '^remote-tests\.bash|^govulncheck|^codeql database|^python3 cicd/utility/demo/gen-demo-gif' "${gateCalls}" \
		&& grep -qxF 'govulncheck skipped (--quick: it reaches vuln.go.dev)' "${gateOut}"
}
## --backlog-run-quick with no area runs them all, the suites against a build of their own, and
## nothing that syncs, publishes, draws the demo or reaches another host.
fGateBacklogQuick(){
	fGateSays 0 'backlog quick run: passed\.' --no-container --backlog-run-quick \
		&& fGateCalled '^shellcheck [^-]' '^gofmt -l' '^go test -race' '^go build' '^test\.bash' '^fuzz\.bash' '^spawn-count\.bash' '^parity\.bash' \
		&& ! grep -qE '^(n8git_backup-and-publish|remote-tests\.bash|govulncheck|docker|pip-audit -r|codeql database|python3 cicd/utility/demo/gen-demo-gif)|-fuzz ' "${gateCalls}" \
		&& ! grep -qE 'Remote sync|another name' "${gateOut}" && [[ ! -e "${gateDir}/cicd/artifacts/lint" ]]
}
## Areas named run alone, in the engine's order, and only a suite brings in the build.
fGateBacklogAreas(){
	fGateSays 0 'backlog quick run: lint unit$' --no-container --backlog-run-quick unit lint \
		&& fGateCalled '^gofmt -l' '^go test -race' && ! grep -qE '^go build|^(test|fuzz|parity|spawn-count)\.bash' "${gateCalls}" \
		&& fGateSays 0 'backlog quick run: parity$' --no-container --backlog-run-quick parity \
		&& fGateCalled '^go build' '^parity\.bash' && ! grep -qE '^gofmt|^go test|^(test|fuzz)\.bash' "${gateCalls}"
}
## --merge-gate, or --backlog-run-full as $1, runs what a plain run checks, the other hosts
## included, and changes nothing: no sync, dogfood or publish, and a demo gif that differs stays.
fGateHandsOff(){
	local rc=0 gif="${gateDir}/assets/demo.gif"
	mkdir -p "${gif%/*}"; [[ ! -f "${gif}" ]] || cp -f -- "${gif}" "${gif}.keep"
	printf old > "${gif}"
	fGateSays 0 'CI/CD: done\.' "$1" --no-container \
		&& grep -qF "gitsby ${1#--}: every check of a plain run" "${gateOut}" \
		&& fGateCalled '^go vet' '^go build' '^go test -race' '^test\.bash' '^fuzz\.bash' '^spawn-count\.bash' '^parity\.bash' '^remote-tests\.bash' '^python3 cicd/utility/demo/gen-demo-gif' '^govulncheck' \
		&& ! grep -qE '^n8git_backup-and-publish' "${gateCalls}" \
		&& grep -qxF "Remote sync .........: (skipped ${1})" "${gateOut}" && grep -qxF "Dogfood .............: (skipped ${1})" "${gateOut}" \
		&& grep -qxF "Publish (last) ......: (skipped ${1})" "${gateOut}" && ! grep -qE 'Starting (Remote sync|Dogfood|Backup)' "${gateOut}" \
		&& grep -qF "[ WARNING: Demo gif differs; ${1} rewrites no tracked file, so the committed one stays ]" "${gateOut}" \
		&& [[ "$(cat "${gif}")" == old && ! -e "${gif}.new" ]] || rc=1
	if [[ -f "${gif}.keep" ]]; then mv -f -- "${gif}.keep" "${gif}"; else rm -f -- "${gif:?}"; fi
	return "${rc}"
}
## The run in the image is told too, so the gif in there stays as committed.
fGateHandsOffContainer(){
	fGateSays 0 'OK: the container run' --merge-gate --no-remote \
		&& fGateCalled '^docker run .* -y --no-sync --no-dogfood --no-remote --no-publish --backlog-run-full$'
}
fGateHelpFlags(){
	local out="" f
	out="$("${gateDir}/cicd/cicd.bash" --help)" || return 1
	for f in --long --slow --backlog-run-quick --backlog-run-full --merge-gate --ci lint unit suite fuzz parity; do
		grep -qE -- "^ +${f}( |\$)" <<< "${out}" || return 1
	done
}
## The run passes with the line $1 in its output once, and no other alias line.
fGateAliasSays(){
	local line="$1"; shift
	fGateStatus 0 "$@" && grep -qxF -- "${line}" "${gateOut}" && [[ "$(grep -c 'is another name for' "${gateOut}")" == 1 ]]
}
fGateHandsOffRefuses(){
	fGateSays 2 'never publishes, so it takes no -m' --merge-gate -m hi && fGateSays 2 'takes no --quick' --ci --quick \
		&& fGateSays 2 'separate runs' --merge-gate --backlog-run-full && fGateSays 2 'separate runs' --gate --merge-gate
}
fGateLong(){
	local s
	for s in --long --slow; do
		fGateSays 0 'CI/CD: done' -y "${s}" --no-container --no-fuzz --no-demogif --no-remote --no-sync --no-publish --no-dogfood \
			&& fGateCalled '^test\.bash' '^parity\.bash' || return 1
	done
	fGateSays 2 'opposites' --quick --long && fGateSays 2 'takes no stage options \(got: --slow\)' --backlog-run-quick --slow
}
## --leakcheck adds the soak test, under --quick too, and keeps what it wrote in a folder of the run's own.
fGateLeakRun(){
	fGateSays 0 'OK: soak test' -y --no-container --quick --leakcheck --no-sync --no-publish --no-dogfood \
		&& fGateCalled '^go test -count=1 -run \^TestSoak\$ -v \.$' \
		&& grep -qE '^Leak checks \.+: soak test, [0-9]+ rounds' "${gateOut}" \
		&& compgen -G "${gateDir}/cicd/artifacts/leakcheck/soak_*-*/soak.txt" >/dev/null
}
## And --quick without it runs the soak test alone, and says how to add CodeQL.
fGateNoLeakRun(){
	fGateSays 0 'CI/CD: done\.' -y --no-container --quick --no-sync --no-publish --no-dogfood \
		&& fGateCalled 'TestSoak' && ! fGateCalled '^codeql database' && grep -qxF 'CodeQL skipped (--quick), add with --leakcheck' "${gateOut}" \
		&& grep -qE '^Leak checks \.+: soak test, .*; CodeQL \(skipped --quick\), add with --leakcheck$' "${gateOut}"
}
## A full run does the leak checks with no flag at all.
fGateLeakDefault(){
	fGateSays 0 'OK: CodeQL clean' -y --no-container --no-demogif --no-remote --no-sync --no-publish --no-dogfood \
		&& fGateCalled '^go test -count=1 -run \^TestSoak\$ -v \.$' '^codeql database create ' \
		&& grep -qE '^Leak checks \.+: soak test, [0-9]+ rounds' "${gateOut}"
}
## $1 the option that turns them off on a full run, $2 the plan line it leaves.
fGateLeakOff(){
	fGateSays 0 'CI/CD: done\.' -y --no-container "$1" --no-demogif --no-remote --no-sync --no-publish --no-dogfood \
		&& ! fGateCalled 'TestSoak' '^codeql ' && grep -qxF "Leak checks .........: $2" "${gateOut}"
}
## --no-leakcheck reaches the run in the container as given, and a plain run passes neither.
fGateContainerNoLeak(){
	fGateSays 0 'OK: the container run' -y --no-leakcheck --no-sync --no-publish --no-dogfood --no-remote \
		&& fGateCalled '^docker run .* -y --no-sync --no-dogfood --no-remote --no-publish --no-leakcheck$'
}
## A plain run off the container, on a box without CodeQL, says so and goes on. Asked for by
## name, it stops instead: [de55h].
fGateNoCodeQLDefault(){
	local d="" keep="" rc=0
	local -a dirs=()
	mv "${gateDir}/bin/codeql" "${gateDir}/bin/codeql.away"
	IFS=: read -ra dirs <<< "${PATH}"
	for d in "${dirs[@]}"; do [[ -x "${d}/codeql" ]] || keep+="${keep:+:}${d}"; done
	PATH="${keep}" fGateSays 0 'WARNING: CodeQL skipped \(not installed here' -y --no-container --no-demogif --no-remote --no-sync --no-publish --no-dogfood || rc=1
	mv "${gateDir}/bin/codeql.away" "${gateDir}/bin/codeql"
	((rc == 0)) && grep -q 'CI/CD: done\.' "${gateOut}" && grep -q 'OK: soak test' "${gateOut}"
}
## The run's temp files sit in one folder of its own, gone once the run ends: after a pass, after
## a stop, and after a TERM partway through.
fGateRunTmp(){
	local t="${gateDir}/tmp-run" pid="" i=0 rc=0
	fSafeRm_IfThere "${t:?}"; mkdir -p "${t}"
	TMPDIR="${t}" fGateStatus 0 -y --no-container --quick --no-sync --no-publish --no-dogfood || return 1
	[[ -z "$(ls -A "${t}/gitsby")" ]] || return 1
	: > "${gateFail}/go-test"
	TMPDIR="${t}" fGateStatus 1 -y --no-container --quick --no-sync --no-publish --no-dogfood || rc=1
	rm -f -- "${gateFail:?}/go-test"
	((rc == 0)) && [[ -z "$(ls -A "${t}/gitsby")" ]] || return 1
	: > "${gateFail}/hang"; rm -f -- "${gateFail:?}/hung"
	( cd "${gateDir}" && HOME="${gateDir}/home" PATH="${gateDir}/bin:${PATH}" TMPDIR="${t}" HOST_TEMP="" GITSBY_CICD_MEM_SCOPE=fixture CICD_MEM_CAP="" exec ./cicd/cicd.bash -y --no-container --quick --no-sync --no-publish --no-dogfood ) </dev/null >"${gateOut}" 2>&1 &
	pid=$!
	for ((i = 0; i < 100; i++)); do [[ -e "${gateFail}/hung" ]] && break; sleep 0.05; done
	[[ -n "$(compgen -G "${t}/gitsby/[0-9]*_[0-9][0-9][0-9]")" ]] || { rm -f -- "${gateFail:?}/hang"; kill "${pid}" 2>/dev/null; wait "${pid}" 2>/dev/null; return 1; }
	kill -TERM "${pid}"; wait "${pid}" 2>/dev/null || true
	rm -f -- "${gateFail:?}/hang"
	[[ -z "$(ls -A "${t}/gitsby")" ]]
}
## Ctrl+C reaches the whole foreground group, the run log's tee with it. The run still closes its
## step with FAIL, says what it removed, exits 130 and leaves no folder. Job control gives the run
## a group of its own, and keeps INT live, which a background job otherwise starts out ignoring.
## A suite started with INT ignored, as by '&' from a script, passes that down, and bash can't
## trap a signal ignored on entry, so env puts it back to default before the run starts.
fGateCtrlC(){
	local t="${gateDir}/tmp-ctrlc" pid="" i=0 rc=0
	fSafeRm_IfThere "${t:?}"; mkdir -p "${t}"
	: > "${gateFail}/hang"; rm -f -- "${gateFail:?}/hung"
	set -m
	( cd "${gateDir}" && HOME="${gateDir}/home" PATH="${gateDir}/bin:${PATH}" TMPDIR="${t}" HOST_TEMP="" GITSBY_CICD_MEM_SCOPE=fixture CICD_MEM_CAP="" exec env --default-signal=INT ./cicd/cicd.bash -y --no-container --quick --no-sync --no-publish --no-dogfood ) </dev/null >"${gateOut}" 2>&1 &
	pid=$!
	set +m
	for ((i = 0; i < 100; i++)); do [[ -e "${gateFail}/hung" ]] && break; sleep 0.05; done
	kill -INT -- "-${pid}"; wait "${pid}" 2>/dev/null || rc=$?
	rm -f -- "${gateFail:?}/hang"
	[[ "${rc}" == 130 && -z "$(ls -A "${t}/gitsby")" ]] && grep -qE '; FAIL ' "${gateOut}" && grep -qx 'Cleanup: removed the run folder' "${gateOut}"
}
fGateCtrlCIgnored(){ ( trap '' INT; fGateCtrlC ) ;}
## --list prints the plan and the IDs in each step that runs, from the suites and the Go tests,
## and runs nothing: no tool but docker's probe, and no temp folder. The suite's check and the Go
## test are written so this file doesn't hold them as tests of its own.
fGateList(){
	local t="${gateDir}/tmp-list" rc=0
	fSafeRm_IfThere "${t:?}"; mkdir -p "${t}"
	printf ': %s "[%s] %s"\n' fAssert aaaac 'a listed check' >> "${gateDir}/cicd/test.bash"
	printf 'package main\n\nfunc TestListed(t *testing.T) { // [%s]\n}\n' aaaad > "${gateDir}/src-go/listed_test.go"
	TMPDIR="${t}" fGateSays 0 '^Step 3 of 9  Regression tests: 1 test\(s\)$' --list \
		&& grep -qxF '  aaaac a listed check' "${gateOut}" && grep -qxF 'Step 3 of 9  Go unit tests: 1 test(s)' "${gateOut}" \
		&& grep -qxF '  aaaad TestListed' "${gateOut}" && grep -qF 'Remote tests ........: ' "${gateOut}" \
		&& ! grep -qv '^docker info' "${gateCalls}" && [[ -z "$(ls -A "${t}")" ]] || rc=1
	fGateSays 0 '^Step 5 of 8  Backwards compatibility: 0 test\(s\)$' --quick --list && grep -qxF 'Step 3 of 8  Regression tests: 1 test(s)' "${gateOut}" || rc=1
	fGateSays 0 '^Step 1 of 1  Regression tests: 1 test\(s\)$' --backlog-run-quick suite --list \
		&& grep -qxF '  aaaac a listed check' "${gateOut}" && ! grep -qv '^docker info' "${gateCalls}" || rc=1
	rm -f -- "${gateDir:?}/src-go/listed_test.go"; fSafeRm_IfThere "${t:?}"
	fGateStub "${gateDir}/cicd/test.bash" test
	((rc == 0))
}
## --keep-temp keeps the run's folder and the step's files in it, passed or failed, and says where.
fGateKeepTemp(){
	local t="${gateDir}/tmp-keep" kept="" rc=0
	fSafeRm_IfThere "${t:?}"; mkdir -p "${t}"
	TMPDIR="${t}" fGateSays 0 '^Kept the temp folder: ' --no-container --backlog-run-quick unit --keep-temp || rc=1
	kept="$(sed -n 's/^Kept the temp folder: //p' "${gateOut}")"
	[[ "${kept}" =~ ^${t}/gitsby/[0-9]{8}-[0-9]{6}_[0-9]{3}$ && -d "${kept}" && -n "$(compgen -G "${kept}/gotest.*")" ]] || rc=1
	: > "${gateFail}/go-test"
	TMPDIR="${t}" fGateSays 1 '^Kept the temp folder: ' --no-container --backlog-run-quick unit --keep-temp || rc=1
	rm -f -- "${gateFail:?}/go-test"
	[[ "$(compgen -G "${t}/gitsby/[0-9]*_[0-9][0-9][0-9]" | wc -l | tr -d ' ')" == 2 ]] || rc=1
	fSafeRm_IfThere "${t:?}"
	((rc == 0))
}
## In the image it keeps the container, puts the inner run's folder inside its own, and asks
## docker what it kept. The image's builds keep theirs too. Without it, all go as before.
fGateKeepTempImage(){
	local t="${gateDir}/tmp-keep" rc=0
	fSafeRm_IfThere "${t:?}"; mkdir -p "${t}"
	TMPDIR="${t}" fGateSays 0 '^Kept the temp folder: ' --backlog-run-quick --keep-temp \
		&& fGateCalled "^docker run --init --name gitsby-[^ ]+ .* -v ${t}/gitsby/[0-9_-]+:${t}/gitsby/[0-9_-]+ -e TMPDIR=${t}/gitsby/[0-9_-]+ .* --backlog-run-quick --keep-temp\$" \
		&& fGateCalled '^docker ps -a --filter label=dev\.run=[0-9]{8}-[0-9]{6}_[0-9]{3} ' && ! fGateCalled '^docker (stop|rm) ' || rc=1
	TMPDIR="${t}" fGateSays 0 'CI/CD: done\.' -y --quick --no-sync --no-publish --no-dogfood --keep-temp \
		&& fGateCalled '^docker run --init --name [^ ]+ --label dev\.project=gitsby --label dev\.run=[0-9]{8}-[0-9]{6}_[0-9]{3} .* go build ' && ! fGateCalled '^docker run --rm' || rc=1
	fSafeRm_IfThere "${t:?}"; mkdir -p "${t}"
	TMPDIR="${t}" fGateSays 0 'backlog quick run: passed\.' --backlog-run-quick && fGateCalled '^docker run --rm --init --name ' \
		&& ! fGateCalled 'keep-temp' && ! fGateCalled '^docker ps -a --filter' && ! grep -q '^Kept the' "${gateOut}" && [[ -z "$(ls -A "${t}/gitsby")" ]] || rc=1
	fSafeRm_IfThere "${t:?}"
	((rc == 0))
}
## The run's folder is <start time>_<NNN> under ${HOST_TEMP}/gitsby, or under TMPDIR without it, made with the first free counter. TMPDIR, TEMP and TMP point into it, and it has the run's pid. A name another run took is passed over, for the next 2 minutes' start times. Those are in UTC, as cicd.bash names them, or the names never clash on a box off UTC.
fGateRunFolder(){
	local t="${gateDir}/tmp-folder" rc=0 i now="" line="" dir=""
	fSafeRm_IfThere "${t:?}"; mkdir -p "${t}/host/gitsby" "${t}/other"
	## Every second for 2 minutes, since a loaded box can take several to start the run. All from one read of the clock: a read per name skips the second the clock ticks over in, and a run that starts in it takes _001.
	now="$(date -u +%s)"
	for ((i = 0; i < 120; i++)); do mkdir -p "${t}/host/gitsby/$(date -u -d "@$((now + i))" +%Y%m%d-%H%M%S)_001"; done
	fGateStub "${gateDir}/cicd/test.bash" test "printf 'tmp=%s %s %s pid=%s\\n' \"\${TMPDIR:-}\" \"\${TEMP:-}\" \"\${TMP:-}\" \"\$(cat \"\${TMPDIR:-}/run.pid\" 2>/dev/null)\" >> '${gateCalls}'"
	gateHostTemp="${t}/host" TMPDIR="${t}/other" fGateStatus 0 --no-container --backlog-run-quick suite || rc=1
	line="$(sed -n 's/^tmp=//p' "${gateCalls}")"
	dir="${line%% *}"
	[[ "${dir}" =~ ^${t}/host/gitsby/[0-9]{8}-[0-9]{6}_002$ && "${line}" =~ ^${dir}\ ${dir}\ ${dir}\ pid=[0-9]+$ ]] || rc=1
	## Gone once the run ended, and nothing went to TMPDIR. The names taken are left alone.
	[[ ! -e "${dir}" && -z "$(ls -A "${t}/other")" && "$(compgen -G "${t}/host/gitsby/*_001" | wc -l | tr -d ' ')" == 120 ]] || rc=1
	fGateStub "${gateDir}/cicd/test.bash" test
	fSafeRm_IfThere "${t:?}"
	((rc == 0))
}
## A run removes the project's run folders over 2 days old whose run is gone. A live run's stays,
## and so does a newer one, one with no run.pid, and one not named like a run's.
fGateStaleRuns(){
	local t="${gateDir}/tmp-stale" r="" d dead="" rc=0
	fSafeRm_IfThere "${t:?}"; r="${t}/gitsby"; mkdir -p "${r}"
	sleep 0 & dead=$!; wait "${dead}"
	mkdir "${r}/20200101-000000_001" "${r}/20200101-000000_002" "${r}/20200101-000000_003" "${r}/20200101-000000_004" "${r}/not-a-run"
	echo "${dead}" > "${r}/20200101-000000_001/run.pid"; echo "$$" > "${r}/20200101-000000_002/run.pid"
	echo "${dead}" > "${r}/20200101-000000_004/run.pid"; echo "${dead}" > "${r}/not-a-run/run.pid"
	for d in 20200101-000000_001 20200101-000000_002 20200101-000000_003 not-a-run; do touch -d '3 days ago' "${r}/${d}"; done
	TMPDIR="${t}" fGateSays 0 '^Cleanup: removed 1 stale run folder\(s\), the run folder$' --no-container --backlog-run-quick lint || rc=1
	[[ ! -e "${r}/20200101-000000_001" && -d "${r}/20200101-000000_002" && -d "${r}/20200101-000000_003" && -d "${r}/20200101-000000_004" && -d "${r}/not-a-run" ]] || rc=1
	[[ "$(grep -c '^Cleanup: ' "${gateOut}")" == 1 ]] || rc=1
	fSafeRm_IfThere "${t:?}"
	((rc == 0))
}
## One line at the end of a run says what it removed, files as well as docker, and about what that
## freed. A 2 MB stale run folder counts. With --keep-temp nothing goes, and it says so.
fGateTidyLine(){
	local t="${gateDir}/tmp-tidyline" r="" dead="" rc=0
	fSafeRm_IfThere "${t:?}"; r="${t}/gitsby"; mkdir -p "${r}/20200101-000000_001"
	sleep 0 & dead=$!; wait "${dead}"
	echo "${dead}" > "${r}/20200101-000000_001/run.pid"
	head -c 2000000 /dev/urandom > "${r}/20200101-000000_001/blob"
	touch -d '3 days ago' "${r}/20200101-000000_001"
	TMPDIR="${t}" fGateSays 0 '^Cleanup: removed 1 stale run folder\(s\), the run folder; freed about 2(\.[0-9])?MB$' --no-container --backlog-run-quick lint || rc=1
	[[ "$(grep -c '^Cleanup: ' "${gateOut}")" == 1 && "$(tail -n 2 "${gateOut}" | sed -n 1p)" == Cleanup:* && -z "$(tail -n 1 "${gateOut}")" ]] || rc=1
	TMPDIR="${t}" fGateSays 0 '^Cleanup: nothing to remove$' --no-container --backlog-run-quick lint --keep-temp || rc=1
	fSafeRm_IfThere "${t:?}"
	((rc == 0))
}
## A run folder that has only its run.pid by the end frees a few bytes, which the line leaves out
## rather than saying "freed about 8B".
fGateTidySmall(){
	local t="${gateDir}/tmp-tidysmall" rc=0
	fSafeRm_IfThere "${t:?}"; mkdir -p "${t}"
	TMPDIR="${t}" fGateSays 0 '^Cleanup: removed the run folder$' --no-container --backlog-run-quick lint && ! grep -q 'freed about' "${gateOut}" || rc=1
	fSafeRm_IfThere "${t:?}"
	((rc == 0))
}
## A run in the image labels what it makes, and at its end removes its containers by the run's
## label and the project's dangling images, passed, failed or stopped. Only a pass removes the
## image's older tags, keeping the one before it. The build cache is every project's, so it's
## left to the daemon's builder.gc. One line says what went.
fGateDockerTidy(){
	local t="${gateDir}/tmp-tidy" run="" img="" pid="" i=0 rc=0
	fSafeRm_IfThere "${t:?}"; mkdir -p "${t}"
	: > "${gateFail}/docker-noimage"; : > "${gateFail}/docker-novol"
	TMPDIR="${t}" fGateSays 0 '^Cleanup: removed the run folder$' --backlog-run-quick lint || rc=1
	rm -f -- "${gateFail:?}/docker-noimage" "${gateFail:?}/docker-novol"
	run="$(sed -n 's/^as container gitsby-\(.*\)-quick$/\1/p' "${gateOut}")"
	img="$(sed -n 's/^building \(gitsby-cicd:[0-9a-f]*\)$/\1/p' "${gateOut}")"
	[[ "${run}" =~ ^[0-9]{8}-[0-9]{6}_[0-9]{3}$ && -n "${img}" ]] || return 1
	fGateCalled "^docker build -q -t ${img} .* --label dev\\.project=gitsby --label dev\\.run=${run} " \
		"^docker volume create --label dev\\.project=gitsby --label dev\\.run=${run} gitsby-cicd-cache\$" \
		"^docker ps -aq --filter label=dev\\.project=gitsby --filter label=dev\\.run=${run}\$" \
		'^docker image ls -q --filter dangling=true --filter label=dev\.project=gitsby$' && ! fGateCalled '^docker builder ' || rc=1
	## Newest first: one from another branch, this one, the one before it, and 2 older ones.
	printf '%s\n' gitsby-cicd:aaaaaaaaaaaa "${img}" gitsby-cicd:bbbbbbbbbbbb gitsby-cicd:cccccccccccc gitsby-cicd:dddddddddddd > "${gateFail}/images"
	TMPDIR="${t}" fGateSays 0 '^Cleanup: removed 2 image\(s\), the run folder$' --backlog-run-quick lint \
		&& fGateCalled '^docker rmi gitsby-cicd:cccccccccccc$' '^docker rmi gitsby-cicd:dddddddddddd$' \
		&& ! fGateCalled '^docker rmi gitsby-cicd:(aaaaaaaaaaaa|bbbbbbbbbbbb)$' && ! fGateCalled "^docker rmi ${img}\$" || rc=1
	## A cache volume over 2 GB goes, and one under it stays.
	echo 'gitsby-cicd-cache 2.5GB' > "${gateFail}/vols"
	TMPDIR="${t}" fGateSays 0 '^Cleanup: removed .*the gitsby-cicd-cache volume' --backlog-run-quick lint && fGateCalled '^docker volume rm gitsby-cicd-cache$' || rc=1
	echo 'gitsby-cicd-cache 1.9GB' > "${gateFail}/vols"
	TMPDIR="${t}" fGateStatus 0 --backlog-run-quick lint && ! fGateCalled '^docker volume rm' || rc=1
	rm -f -- "${gateFail:?}/vols"
	: > "${gateFail}/docker-run"
	TMPDIR="${t}" fGateSays 1 '^Cleanup: ' --backlog-run-quick lint && fGateCalled '^docker ps -aq --filter label=dev\.project=gitsby --filter label=dev\.run=' \
		&& ! fGateCalled '^docker rmi gitsby-cicd:' || rc=1
	rm -f -- "${gateFail:?}/docker-run"
	## Stopped partway, with its container still running.
	: > "${gateFail}/docker-hang"; rm -f -- "${gateFail:?}/hung"; : > "${gateCalls}"
	## Not the suite's own marker, when it runs in the image, or the run would take itself for inside.
	( unset GITSBY_CICD_IN_CONTAINER; cd "${gateDir}" && HOME="${gateDir}/home" PATH="${gateDir}/bin:${PATH}" TMPDIR="${t}" HOST_TEMP="" GITSBY_CICD_MEM_SCOPE=fixture CICD_MEM_CAP="" exec ./cicd/cicd.bash --backlog-run-quick lint ) </dev/null >"${gateOut}" 2>&1 &
	pid=$!
	for ((i = 0; i < 100; i++)); do [[ -e "${gateFail}/hung" ]] && break; sleep 0.05; done
	kill -TERM "${pid}"; wait "${pid}" 2>/dev/null || true
	rm -f -- "${gateFail:?}/docker-hang" "${gateFail:?}/images"
	fGateCalled '^docker ps -aq --filter label=dev\.project=gitsby --filter label=dev\.run=' && ! fGateCalled '^docker builder ' && [[ -z "$(ls -A "${t}/gitsby")" ]] || rc=1
	fSafeRm_IfThere "${t:?}"
	((rc == 0))
}
## A run that passed in the image cuts the cache volume's module cache to what go.sum names, in a
## container of its own with no network, and the end line counts what went. Not while any run's
## container is up, since every worktree's runs share the volume, and not after a failed run.
fGateModPrune(){
	local t="${gateDir}/tmp-modprune" rc=0
	fSafeRm_IfThere "${t:?}"; mkdir -p "${t}"
	: > "${gateDir}/src-go/go.sum"; echo 3 > "${gateFail}/modprune"; echo 'gitsby-cicd-cache 1.0GB' > "${gateFail}/vols"
	TMPDIR="${t}" fGateSays 0 '^Cleanup: removed 3 Go module version\(s\), the run folder$' --backlog-run-quick lint \
		&& fGateCalled "^docker run --rm --init --name gitsby-[0-9]{8}-[0-9]{6}_[0-9]{3}-modprune --label dev\\.project=gitsby --label dev\\.run=[0-9_-]+ --network none .*-v gitsby-cicd-cache:/cache -v ${gateDir}:${gateDir}:ro gitsby-cicd:[0-9a-f]+ nice -n 19 bash ${gateDir}/cicd/utility/go-modcache-prune\\.bash /cache/home/go/pkg/mod ${gateDir}/src-go/go\\.mod ${gateDir}/src-go/go\\.sum\$" || rc=1
	echo 0 > "${gateFail}/modprune"
	TMPDIR="${t}" fGateSays 0 '^Cleanup: removed the run folder$' --backlog-run-quick lint && fGateCalled '/go-modcache-prune\.bash ' || rc=1
	echo 3 > "${gateFail}/modprune"; echo 0123abcd > "${gateFail}/running"
	TMPDIR="${t}" fGateSays 0 '^Cleanup: removed the run folder$' --backlog-run-quick lint && fGateCalled '^docker ps -q --filter label=dev\.project=gitsby$' \
		&& ! fGateCalled 'modprune' || rc=1
	rm -f -- "${gateFail:?}/running"; : > "${gateFail}/docker-run"
	TMPDIR="${t}" fGateStatus 1 --backlog-run-quick lint && ! fGateCalled 'modprune' || rc=1
	rm -f -- "${gateFail:?}/docker-run" "${gateFail:?}/modprune" "${gateFail:?}/vols" "${gateDir:?}/src-go/go.sum"
	fSafeRm_IfThere "${t:?}"
	((rc == 0))
}
## The prune itself, on a module cache laid out as go leaves it, extracted trees read-only.
## Kept: what go.sum names, capitals spelled "!" and lower case, and the toolchain go.mod's go
## line names. The rest goes, download files and trees both, and the folders it leaves empty.
## A link in the cache stops it.
fModPruneOnCache(){
	local t="${gateDir}/tmp-modcache" m="" rc=0 out="" v e d
	fSafeRm_IfThere "${t:?}"; m="${t}/mod"
	for v in 'github.com/!burnt!sushi/toml@v1.4.0' 'github.com/!burnt!sushi/toml@v1.3.0' 'example.com/a/b@v0.1.0' 'golang.org/toolchain@v0.0.1-go1.26.2.linux-amd64' 'golang.org/toolchain@v0.0.1-go1.25.0.linux-amd64'; do
		d="${m}/${v}"; mkdir -p "${d}/sub"; : > "${d}/sub/x.go"
		mkdir -p "${m}/cache/download/${v%@*}/@v"; for e in info mod zip ziphash lock; do : > "${m}/cache/download/${v%@*}/@v/${v#*@}.${e}"; done
		echo "${v#*@}" >> "${m}/cache/download/${v%@*}/@v/list"
	done
	: > "${m}/example.com/a/b@v0.2.0.partial"; mkdir -p "${m}/cache/download/sumdb/sum.golang.org/lookup/example.com/a"; : > "${m}/cache/download/sumdb/sum.golang.org/lookup/example.com/a/b@v0.1.0"
	chmod -R a-w "${m}/github.com/!burnt!sushi/toml@v1.4.0" "${m}/github.com/!burnt!sushi/toml@v1.3.0" "${m}/example.com/a/b@v0.1.0" "${m}/golang.org/toolchain@"*
	printf 'module x\n\ngo 1.26.2\n' > "${t}/go.mod"
	printf 'github.com/BurntSushi/toml v1.4.0 h1:x=\ngithub.com/BurntSushi/toml v1.4.0/go.mod h1:y=\nexample.com/c v1.0.0/go.mod h1:z=\n' > "${t}/go.sum"
	out="$(bash "${root}/cicd/utility/go-modcache-prune.bash" "${m}" "${t}/go.mod" "${t}/go.sum" 2>&1)" || rc=1
	[[ "${out}" == 4 ]] || rc=1
	[[ -d "${m}/github.com/!burnt!sushi/toml@v1.4.0/sub" && -f "${m}/cache/download/github.com/!burnt!sushi/toml/@v/v1.4.0.zip" && -f "${m}/cache/download/github.com/!burnt!sushi/toml/@v/list" ]] || rc=1
	[[ -d "${m}/golang.org/toolchain@v0.0.1-go1.26.2.linux-amd64" && -f "${m}/cache/download/golang.org/toolchain/@v/v0.0.1-go1.26.2.linux-amd64.zip" ]] || rc=1
	[[ ! -e "${m}/github.com/!burnt!sushi/toml@v1.3.0" && -z "$(compgen -G "${m}/cache/download/github.com/!burnt!sushi/toml/@v/v1.3.0.*")" ]] || rc=1
	[[ ! -e "${m}/golang.org/toolchain@v0.0.1-go1.25.0.linux-amd64" && -z "$(compgen -G "${m}/cache/download/golang.org/toolchain/@v/v0.0.1-go1.25.0.*")" ]] || rc=1
	[[ ! -e "${m}/example.com" && ! -e "${m}/cache/download/example.com" && -f "${m}/cache/download/sumdb/sum.golang.org/lookup/example.com/a/b@v0.1.0" ]] || rc=1
	[[ "$(bash "${root}/cicd/utility/go-modcache-prune.bash" "${m}" "${t}/go.mod" "${t}/go.sum" 2>&1)" == 0 ]] || rc=1
	## go never leaves a link there, so one stops the prune whole, and what it points at stays.
	mkdir -p "${t}/outside/sub" "${m}/example.org" "${m}/github.com/!burnt!sushi/toml@v1.2.0"; : > "${t}/outside/sub/x.go"; ln -s "${t}/outside" "${m}/example.org/l@v1.0.0"
	! bash "${root}/cicd/utility/go-modcache-prune.bash" "${m}" "${t}/go.mod" "${t}/go.sum" >/dev/null 2>&1 \
		&& [[ -f "${t}/outside/sub/x.go" && -d "${m}/github.com/!burnt!sushi/toml@v1.2.0" ]] || rc=1
	chmod -R u+w "${m}"; fSafeRm_IfThere "${t:?}"
	((rc == 0))
}
## Neither goes with --install-hook, and --list keeps nothing. --help names both.
fGateKeepListRefuse(){
	fGateSays 2 'nothing to keep' --list --keep-temp && fGateSays 2 '--keep-temp goes with a run, not --install-hook' --install-hook --keep-temp \
		&& fGateSays 2 '--list goes with a run, not --install-hook' --list --install-hook \
		&& fGateSays 0 '^ +--keep-temp ' --help && grep -qE -- '^ +--list ' "${gateOut}"
}
## Stage 6 takes the scenario's world away once the gif is drawn, through the script that built it.
fGateDemoRemoved(){
	fGateSays 0 'CI/CD: done\.' -y --no-container --no-lint --no-test --no-fuzz --no-parity --no-remote --no-sync --no-publish --no-dogfood \
		&& fGateCalled '^demo-repo\.bash --remove$'
}
fGateContainerLeak(){
	fGateSays 0 'OK: the container run' -y --quick --leakcheck --no-sync --no-publish --no-dogfood \
		&& fGateCalled '^docker run .* -y --no-sync --no-dogfood --no-remote --no-publish --quick --leakcheck --no-demogif$' \
		&& ! fGateCalled 'TestSoak'
}
## $1 the marker that spoils the soak test. The run has to stop either way: a soak test that
## skipped measured nothing.
fGateLeakStops(){
	: > "${gateFail}/$1"
	local rc=0
	fGateSays 1 'Soak test failed' -y --no-container --leakcheck --no-lint --no-test --no-fuzz --no-parity --no-demogif --no-remote --no-sync --no-publish --no-dogfood --quick || rc=1
	rm -f -- "${gateFail:?}/$1"
	return "${rc}"
}
## 22 older runs, one of them holding a file the test never writes. After one more run the newest
## 20 are left, plus that one, which is kept and named.
fGateLeakPrune(){
	local leakDir="${gateDir}/cicd/artifacts/leakcheck" i d
	## Earlier checks' runs, possibly from this same second, would shift the count.
	fSafeRm_IfThere "${leakDir:?}"
	for i in $(seq 10 31); do
		d="${leakDir}/soak_20200101-0000${i}"; mkdir -p "${d}"; : > "${d}/soak.txt"; : > "${d}/heap-round-030.pprof"
	done
	: > "${leakDir}/soak_20200101-000010/notes.txt"
	fGateSays 0 'WARNING: Kept .*/soak_20200101-000010, which has more in it' -y --no-container --quick --leakcheck --no-sync --no-publish --no-dogfood \
		&& [[ "$(find "${leakDir}" -mindepth 1 -maxdepth 1 -type d -name 'soak_*' | wc -l | tr -d ' ')" == 21 ]] \
		&& [[ -f "${leakDir}/soak_20200101-000010/notes.txt" && ! -e "${leakDir}/soak_20200101-000011" && -d "${leakDir}/soak_20200101-000013" ]]
}
## A run west of UTC names its soak folder in UTC, as the image does.
fGateStampUtc(){
	local leakDir="${gateDir}/cicd/artifacts/leakcheck" before="" after="" d=""
	fSafeRm_IfThere "${leakDir:?}"
	before="$(date -u +%Y%m%d-%H%M%S)"
	TZ='<-08>8' fGateSays 0 'OK: soak test' -y --no-container --quick --leakcheck --no-lint --no-test --no-fuzz --no-parity --no-demogif --no-remote --no-sync --no-publish --no-dogfood || return 1
	after="$(date -u +%Y%m%d-%H%M%S)"
	d="$(find "${leakDir}" -mindepth 1 -maxdepth 1 -type d -name 'soak_*')"; d="${d##*/soak_}"
	[[ -n "${d}" && ! "${d}" < "${before}" && ! "${d}" > "${after}" ]]
}
## CodeQL runs over a scratch copy of the module with its dependencies vendored in, tests and
## vendor/ extracted, once for each OS a release is built for, and the reports are kept. The tree
## never gets a vendor/, and the copy is gone.
fGateCodeQL(){
	local scratch="" goos=""
	fGateSays 0 'OK: CodeQL clean \(go-security-and-quality\.qls on darwin freebsd linux windows, and python-security-and-quality\.qls, [0-9]+ set aside\)' -y --no-container --quick --leakcheck --no-sync --no-publish --no-dogfood \
		&& fGateCalled '^go mod vendor$' \
			'^codeql database create [^ ]+/gitsby-codeql\.[^ /]+/db-linux --language=go --source-root=[^ ]+/gitsby-codeql\.[^ /]+/src-go --threads=[0-9]+ -O go\.extract_tests=true -O go\.extract_vendor_dirs=true$' \
			'^codeql database analyze [^ ]+/db-linux codeql/go-queries:codeql-suites/go-security-and-quality\.qls --format=sarif-latest --output=[^ ]+/cicd/artifacts/leakcheck/codeql_[0-9]+-[0-9]+/linux\.sarif --threads=[0-9]+$' \
			'^python3 [^ ]+/cicd/utility/codeql-findings\.py --ignore go/incorrect-integer-conversion vendor/.* [^ ]+/codeql_[0-9]+-[0-9]+/darwin\.sarif [^ ]+/freebsd\.sarif [^ ]+/linux\.sarif [^ ]+/windows\.sarif [^ ]+/python\.sarif$' \
		&& for goos in darwin freebsd linux windows; do fGateCalled "^GOOS=${goos}\$" "^codeql database create [^ ]+/db-${goos} " || return 1; done \
		&& [[ ! -e "${gateDir}/src-go/vendor" ]] \
		&& compgen -G "${gateDir}/cicd/artifacts/leakcheck/codeql_*-*/linux.sarif" >/dev/null \
		&& scratch="$(grep -oE -- '--source-root=[^ ]+/src-go' "${gateCalls}" | sed -n 1p)" && scratch="${scratch#--source-root=}" \
		&& [[ -n "${scratch}" && ! -e "${scratch%/src-go}" ]]
}
## Python's run is one database over a scratch copy of its own: the pipeline's Python files at their
## paths, and the libraries' installed source under vendor/. Its report goes to the findings with
## Go's, with the fontTools finding set aside.
fGateCodeQLPython(){
	fGateSays 0 'OK: CodeQL clean \(.*, and python-security-and-quality\.qls, [0-9]+ set aside\)' -y --no-container --quick --leakcheck --no-sync --no-publish --no-dogfood \
		&& fGateCalled '^ [^ ]+/gitsby-codeql\.[^ /]+/py/vendor Pillow fonttools pycairo PyGObject$' \
			'^codeql database create [^ ]+/gitsby-codeql\.[^ /]+/db-python --language=python --source-root=[^ ]+/gitsby-codeql\.[^ /]+/py --threads=[0-9]+$' \
			'^py: \./cicd/utility/demo/gen-demo-gif\.py$' '^py: \./cicd/utility/codeql-findings\.py$' '^py: \./vendor/PIL/Image\.py$' \
			'^codeql database analyze [^ ]+/db-python codeql/python-queries:codeql-suites/python-security-and-quality\.qls --format=sarif-latest --output=[^ ]+/cicd/artifacts/leakcheck/codeql_[0-9]+-[0-9]+/python\.sarif --threads=[0-9]+$' \
			'^python3 [^ ]+/cicd/utility/codeql-findings\.py .*--ignore py/overly-large-range vendor/fontTools/misc/etree\.py [^ ]+/darwin\.sarif .*[^ ]+/windows\.sarif [^ ]+/python\.sarif$'
}
## $1 the marker that spoils a CodeQL step, $2 what the run has to say as it stops.
fGateCodeQLStops(){
	: > "${gateFail}/$1"
	local rc=0
	fGateSays 1 "$2" -y --no-container --leakcheck --no-lint --no-test --no-fuzz --no-parity --no-demogif --no-remote --no-sync --no-publish --no-dogfood --quick || rc=1
	rm -f -- "${gateFail:?}/$1"
	return "${rc}"
}
## With no CodeQL on PATH, --leakcheck stops rather than skipping it. The image's own copy is
## taken off PATH too, since the suite may run in there.
fGateNoCodeQL(){
	local d="" keep="" rc=0
	local -a dirs=()
	mv "${gateDir}/bin/codeql" "${gateDir}/bin/codeql.away"
	IFS=: read -ra dirs <<< "${PATH}"
	for d in "${dirs[@]}"; do [[ -x "${d}/codeql" ]] || keep+="${keep:+:}${d}"; done
	PATH="${keep}" fGateSays 1 "CodeQL isn't installed here" -y --no-container --leakcheck --no-lint --no-test --no-fuzz --no-parity --no-demogif --no-remote --no-sync --no-publish --no-dogfood --quick || rc=1
	mv "${gateDir}/bin/codeql.away" "${gateDir}/bin/codeql"
	return "${rc}"
}
## 22 older runs' reports, one of them beside a file CodeQL never writes. After one more run the
## newest 20 are left, plus that one, which is kept and named.
fGateCodeQLPrune(){
	local leakDir="${gateDir}/cicd/artifacts/leakcheck" i d
	fSafeRm_IfThere "${leakDir:?}"
	for i in $(seq 10 31); do d="${leakDir}/codeql_20200101-0000${i}"; mkdir -p "${d}"; : > "${d}/linux.sarif"; : > "${d}/windows.sarif"; done
	: > "${leakDir}/codeql_20200101-000010/notes.txt"
	fGateSays 0 'WARNING: Kept .*/codeql_20200101-000010, which has more in it' -y --no-container --quick --leakcheck --no-sync --no-publish --no-dogfood \
		&& [[ "$(find "${leakDir}" -mindepth 1 -maxdepth 1 -type d -name 'codeql_*' | wc -l | tr -d ' ')" == 21 ]] \
		&& [[ -f "${leakDir}/codeql_20200101-000010/notes.txt" && ! -e "${leakDir}/codeql_20200101-000011" && -d "${leakDir}/codeql_20200101-000013" ]]
}
## The image's tag follows CodeQL's sum, which reaches the recipe as a build arg. $1 names the sum,
## Go's by default.
fGateCodeQLSumInTag(){
	local before="" after="" rc=0
	fGateSays 0 'OK: the container run' -y --quick --no-sync --no-publish --no-dogfood || return 1
	before="$(grep -oE 'gitsby-cicd:[0-9a-f]+' "${gateOut}" | sed -n 1p)"
	printf '%s="%s"\n' "${1:-CODEQL_SHA256}" 0000 >> "${gateDir}/cicd/config.bash"
	fGateSays 0 'OK: the container run' -y --quick --no-sync --no-publish --no-dogfood || rc=1
	after="$(grep -oE 'gitsby-cicd:[0-9a-f]+' "${gateOut}" | sed -n 1p)"
	cp "${root}/cicd/config.bash" "${gateDir}/cicd/config.bash"
	[[ "${rc}" == 0 && -n "${before}" && -n "${after}" && "${before}" != "${after}" ]]
}
## pip-audit gets the demo's libraries as pins, with the known advisories set aside, and
## govulncheck takes in the test-only modules.
fGatePipAudit(){
	fGateSays 0 'OK: pip-audit clean' -y --no-container --no-leakcheck --no-demogif --no-remote --no-sync --no-publish --no-dogfood \
		&& fGateCalled '^python3 -c import importlib\.metadata.* Pillow fonttools pycairo PyGObject$' \
			'^pip-audit -r [^ ]+ --no-deps --disable-pip --progress-spinner off (--ignore-vuln [^ ]+ )*--ignore-vuln CVE-2025-66034$' \
			'^govulncheck -test \./\.\.\.$'
}
fGatePipAuditFinds(){
	: > "${gateFail}/pip-audit"
	local rc=0
	fGateSays 1 'pip-audit findings in this box.s libraries; the container pins its own in cicd/container/requirements\.txt' \
		-y --no-container --no-leakcheck --no-demogif --no-remote --no-sync --no-publish --no-dogfood || rc=1
	rm -f -- "${gateFail:?}/pip-audit"
	return "${rc}"
}
## --no-fuzz skips all of stage 3, as its help says, the two audits included.
fGateNoFuzz(){
	fGateSays 0 'CI/CD: done\.' -y --no-container --no-fuzz --no-demogif --no-remote --no-sync --no-publish --no-dogfood \
		&& ! grep -qE '^(govulncheck -test|pip-audit -r|fuzz\.bash|spawn-count\.bash)( |$)|^go test .*-fuzz ' "${gateCalls}" \
		&& grep -qxF 'Fuzz + security .....: (skipped --no-fuzz)' "${gateOut}" && ! grep -qF 'Starting Fuzz' "${gateOut}"
}
## The image's tag follows the file $1, under cicd/, that the recipe copies in, as well as the recipe.
fGateFileInTag(){
	local before="" after="" rc=0
	fGateSays 0 'OK: the container run' -y --quick --no-sync --no-publish --no-dogfood || return 1
	before="$(grep -oE 'gitsby-cicd:[0-9a-f]+' "${gateOut}" | sed -n 1p)"
	echo "# changed" >> "${gateDir}/cicd/$1"
	fGateSays 0 'OK: the container run' -y --quick --no-sync --no-publish --no-dogfood || rc=1
	after="$(grep -oE 'gitsby-cicd:[0-9a-f]+' "${gateOut}" | sed -n 1p)"
	cp "${root}/cicd/$1" "${gateDir}/cicd/$1"
	[[ "${rc}" == 0 && -n "${before}" && -n "${after}" && "${before}" != "${after}" ]]
}
## The quick run goes to the image by its own name, with the areas as given and -q, and none of
## it runs out here. The gif's archive isn't mounted, since it draws no gif.
fGateQuickInImage(){
	fGateSays 0 'backlog quick run: passed\.' --gate \
		&& fGateCalled '^docker run .* --backlog-run-quick$' && ! fGateCalled '/private/demo/gif:' \
		&& ! fGateCalled '^(go|gofmt|shellcheck|ruff) ' '^(test|parity|fuzz|spawn-count)\.bash' \
		&& grep -qF 'Container ...........: the quick run in gitsby-cicd:' "${gateOut}" \
		&& [[ "$(grep -c 'is another name for' "${gateOut}")" == 1 ]] \
		&& fGateSays 0 'OK: the container run' -q --backlog-run-quick unit lint \
		&& fGateCalled '^docker run .* -q --backlog-run-quick unit lint$' && ! fGateCalled '^go '
}
## --no-container keeps it here, and --container goes with it too.
fGateQuickHere(){
	fGateSays 0 'backlog quick run: passed\.' --no-container --backlog-run-quick lint \
		&& fGateCalled '^gofmt -l' && ! fGateCalled '^docker ' \
		&& fGateSays 0 'OK: the container run' --container --backlog-run-quick lint && ! fGateCalled '^gofmt '
}
## A box whose docker doesn't answer runs it here, says so, and --container there stops.
fGateQuickNoDocker(){
	: > "${gateFail}/docker"
	local rc=0
	fGateSays 0 "docker isn't usable here, so the quick run runs on this box" --backlog-run-quick lint && fGateCalled '^gofmt -l' || rc=1
	fGateSays 1 'needs a working docker' --container --backlog-run-quick lint || rc=1
	rm -f -- "${gateFail:?}/docker"
	return "${rc}"
}
## The lint tools build with no VCS stamps, keeping any GOFLAGS the caller set. From a worktree
## under .git, go takes the main checkout for the repo, and in the image can't read it.
fGateNoVcsStamps(){
	GOFLAGS='' fGateSays 0 'backlog quick run: passed\.' --no-container --backlog-run-quick lint \
		&& fGateCalled '^staticcheck GOFLAGS=-buildvcs=false$' \
		&& GOFLAGS='-mod=readonly' fGateSays 0 'backlog quick run: passed\.' --no-container --backlog-run-quick lint \
		&& fGateCalled '^staticcheck GOFLAGS=-mod=readonly -buildvcs=false$'
}
## Inside the container the quick run is the inner one, so it starts no other.
fGateQuickInner(){ gateNested=1 fGateSays 0 'backlog quick run: passed\.' --backlog-run-quick lint && ! fGateCalled '^docker ' && fGateCalled '^gofmt -l' ;}
## A box whose docker doesn't answer runs everything here, and says why.
fGateNoDocker(){
	: > "${gateFail}/docker"
	local rc=0
	fGateSays 0 "docker isn't usable here" -y --no-fuzz --no-demogif --no-remote --no-sync --no-publish --no-dogfood && fGateCalled '^go build' '^test\.bash' || rc=1
	rm -f -- "${gateFail:?}/docker"
	return "${rc}"
}
## Asked for by name, the container is not quietly dropped.
fGateNoDockerAsked(){
	: > "${gateFail}/docker"
	local rc=0
	fGateSays 1 'needs a working docker' -y --container --quick --no-sync --no-publish --no-dogfood || rc=1
	rm -f -- "${gateFail:?}/docker"
	return "${rc}"
}
## Inside the container a plain run is the inner one, so it starts no other.
fGateInnerPlain(){ gateNested=1 fGateSays 0 'CI/CD: done\.' -y --quick --no-sync --no-publish --no-dogfood && ! fGateCalled '^docker ' && fGateCalled '^go build' ;}
fGateQuietSuites(){
	fGateSays 0 'CI/CD: done\.' -q --no-container --no-sync --no-publish --no-dogfood --no-demogif \
		&& fGateCalled '^test\.bash $' '^fuzz\.bash $' '^parity\.bash $' '^spawn-count\.bash $'
}
## --install-hook hands over to the installer: the hook is in place, and no stage or gate header
## was printed on the way.
fGateInstallHook(){
	fGateSays 0 '^pre-push: Installed ' --install-hook \
		&& grep -qxF '## gitsby pre-push gate - installed by cicd/cicd.bash --install-hook' "${gateDir}/.git/hooks/pre-push" \
		&& ! grep -qE '[0-9]/[0-9]  ' "${gateOut}"
}
## Stage 6 on its own against the fixture, run with $1 (-y or -q). True when it exits 0.
fGateDemoRun(){ fGateStatus 0 "$1" --no-container --no-sync --no-lint --no-test --no-fuzz --no-parity --no-dogfood --no-remote --no-publish ;}
## The last run's calls-log line for the demo's build, and for its generator. Empty when absent.
fGateDemoBuild(){ grep -E -- "^go build .* -o ${gateDir}/src-go/gitsby-demo( |\$)" "${gateCalls}" || true ;}
fGateDemoGen(){ grep -E -- '^python3 cicd/utility/demo/gen-demo-gif\.py ' "${gateCalls}" || true ;}
## A commit in the demo fixture dated $1, changing one file.
fGateDemoCommit(){
	echo "$1" >> "${gateDir}/commits.txt"
	git -C "${gateDir}" add commits.txt
	GIT_AUTHOR_DATE="$1" GIT_COMMITTER_DATE="$1" git -C "${gateDir}" commit --quiet -m "$1"
}
## Stage 6 with -y: the demo build line has the text $1, the generator line the text $2, and
## the output matches the extended regex $3. $2 and $3 may be left out.
fGateDemoStamp(){
	fGateDemoRun -y && [[ "$(fGateDemoBuild)" == *"$1"* && "$(fGateDemoGen)" == *"${2:-}"* ]] \
		&& { [[ -z "${3:-}" ]] || grep -qE -- "$3" "${gateOut}" ;}
}
## Stage 6 with -y: the demo build line is exactly $1, which is not empty, and the gif was left alone.
fGateDemoSame(){ fGateDemoRun -y && [[ -n "$1" && "$(fGateDemoBuild)" == "$1" ]] && grep -qF 'OK: demo gif unchanged' "${gateOut}" ;}
## Stage 6 run with $1: the generator ran, and $2 of its lines (1 or 0) have -q.
fGateDemoQuiet(){ local gen=""; fGateDemoRun "$1" && gen="$(fGateDemoGen)" && [[ -n "${gen}" && "$(grep -cE -- ' -q( |$)' <<< "${gen}")" == "$2" ]] ;}
## Stage 6 with -y while the build fails: the run warns, and the generator never runs.
fGateDemoBuildFails(){ fGateDemoRun -y && grep -qF 'WARNING: Demo build failed' "${gateOut}" && [[ -z "$(fGateDemoGen)" ]] ;}
## A render that differs from the committed gif, made where Pillow isn't at its recorded version,
## leaves the committed one alone and says why. At the recorded version it replaces it. Every
## render here is "GIF89a", and the committed one starts out as "old".
fGateDemoDrift(){
	local want="" rc=0
	# shellcheck source=/dev/null
	want="$(cd "${gateDir}" && source cicd/config.bash && printf '%s\n' "${TOOL_VERSIONS[@]}" | sed -n 's/^Pillow=//p')"
	[[ -n "${want}" ]] || return 1
	printf old > "${gateDir}/assets/demo.gif"
	echo 0.0.1 > "${gateFail}/pillow"
	fGateDemoRun -y && grep -qE "^\\[ WARNING: Demo gif differs, but this box has Pillow 0\.0\.1 \(recorded ${want//./\\.}\), so the committed one stays" "${gateOut}" \
		&& [[ "$(cat "${gateDir}/assets/demo.gif")" == old && ! -e "${gateDir}/assets/demo.gif.new" ]] || rc=1
	echo "${want}" > "${gateFail}/pillow"
	((rc)) || { fGateDemoRun -y && grep -qF 'OK: demo gif regenerated' "${gateOut}" && [[ "$(cat "${gateDir}/assets/demo.gif")" == GIF89a ]] ;} || rc=1
	rm -f -- "${gateFail:?}/pillow"
	return "${rc}"
}
## The step lines in the order printed, without their time: "Step N of M; <verdict> <name>".
fGateStepLines(){ sed -n 's/^\[ [0-9]\{8\}-[0-9]\{6\}\.[0-9]\{2\}: \(Step [0-9]* of [0-9]*; .*\) \]$/\1/p' "${gateOut}" ;}
## Each step that runs opens and closes with a line that has the time, numbered out of only the
## steps that run, under a rule 79 wide.
fGateSteps(){
	local rule="" want="Step 1 of 3; Starting Lint
Step 1 of 3; PASS Lint
Step 2 of 3; Starting Build + regression tests
Step 2 of 3; PASS Build + regression tests
Step 3 of 3; Starting Backwards compatibility
Step 3 of 3; PASS Backwards compatibility"
	printf -v rule '%.0s•' {1..79}
	fGateSays 0 'CI/CD: done\.' -y --no-container --no-fuzz --no-demogif --no-remote --no-sync --no-publish --no-dogfood \
		&& [[ "$(fGateStepLines)" == "${want}" && "$(grep -cxF "${rule}" "${gateOut}")" == 4 ]] \
		&& ! grep -qvxF "${rule}" <<< "$(grep -F '••' "${gateOut}")"
}
## A step that fails closes with FAIL, and none after it starts.
fGateStepFail(){
	local rc=0
	: > "${gateFail}/go-test"
	fGateSays 1 'go test failures' -y --no-container --no-fuzz --no-demogif --no-remote --no-sync --no-publish --no-dogfood \
		&& [[ "$(fGateStepLines | tail -n 2)" == "Step 2 of 3; Starting Build + regression tests"$'\n'"Step 2 of 3; FAIL Build + regression tests" ]] || rc=1
	rm -f -- "${gateFail:?}/go-test"
	return "${rc}"
}
## The plan names the flag that turned each step off, and --quick for the gif.
fGateStepsOff(){
	local line
	fGateSays 0 'CI/CD: done\.' -y --no-container --no-sync --no-test --no-fuzz --no-parity --no-dogfood --no-demogif --no-remote --no-publish || return 1
	[[ "$(fGateStepLines)" == "Step 1 of 1; Starting Lint"$'\n'"Step 1 of 1; PASS Lint" ]] || return 1
	for line in "Remote sync .........: (skipped --no-sync)" "Tests ...............: (skipped --no-test)" "Fuzz + security .....: (skipped --no-fuzz)" \
		"Compatibility .......: (skipped --no-parity)" "Dogfood .............: (skipped --no-dogfood)" "Demo gif ............: (skipped --no-demogif)" \
		"Remote tests ........: (skipped --no-remote)" "Publish (last) ......: (skipped --no-publish)"; do
		grep -qxF "${line}" "${gateOut}" || return 1
	done
	fGateSays 0 'CI/CD: done\.' -y --no-container --quick --no-sync --no-publish --no-dogfood && grep -qxF 'Demo gif ............: (skipped --quick)' "${gateOut}"
}
## The run in the image is told where its steps start and how many the run has, numbers its own
## from there, and the steps out here come after them.
fGateStepsBox(){
	fGateSays 0 'Step 7 of 7; PASS Remote tests \]$' -y --no-sync --no-publish \
		&& fGateCalled '^docker run .* -e GITSBY_CICD_STEPS=0/7 .* -y --no-sync --no-dogfood --no-remote --no-publish$' \
		&& grep -qE 'Step 6 of 7; Starting Dogfood \]$' "${gateOut}" \
		&& GITSBY_CICD_STEPS=1/9 gateNested=1 fGateSays 0 'CI/CD: done\.' -y --no-sync --no-dogfood --no-remote --no-publish --no-fuzz \
		&& [[ "$(fGateStepLines | sed -n 1p)" == "Step 2 of 9; Starting Lint" && "$(fGateStepLines | tail -n 1)" == "Step 5 of 9; PASS Demo gif" ]] \
		&& grep -qxF 'Dogfood .............: (done by the run outside the container)' "${gateOut}"
}
## The image runs in UTC, so the run in there is handed this box's offset, and its step lines
## follow it. +14:00 puts them on another day from UTC's for most of it.
fGateStepsTz(){
	local before="" after="" got="" off="" tz='<+1400>-14:00'
	printf -v off '%(%z)T' -1
	fGateSays 0 'OK: the container run' --backlog-run-quick unit && fGateCalled "^docker run .* -e GITSBY_CICD_TZ=<[${off:0:1}]${off:1:4}>[-+]${off:1:2}:${off:3:2} " || return 1
	before="$(TZ="${tz}" date +%Y%m%d-%H%M)"
	TZ=UTC GITSBY_CICD_TZ="${tz}" gateNested=1 fGateSays 0 'quick run: passed' --backlog-run-quick unit || return 1
	after="$(TZ="${tz}" date +%Y%m%d-%H%M)"
	got="$(sed -n 's/^\[ \([0-9]\{8\}-[0-9]\{4\}\)[0-9][0-9]\.[0-9][0-9]: Step 1 of 1; Starting Unit tests \]$/\1/p' "${gateOut}")"
	[[ -n "${got}" && ( "${got}" == "${before}" || "${got}" == "${after}" ) ]]
}
## The quick run's steps are the areas it runs, and the plan lists the ones left out.
fGateStepsGate(){
	fGateSays 0 'backlog quick run: passed\.' --no-container --backlog-run-quick parity lint \
		&& [[ "$(fGateStepLines)" == "Step 1 of 2; Starting Lint"$'\n'"Step 1 of 2; PASS Lint"$'\n'"Step 2 of 2; Starting Backwards compatibility"$'\n'"Step 2 of 2; PASS Backwards compatibility" ]] \
		&& grep -qxF 'Left out ............: unit suite fuzz (not named)' "${gateOut}" \
		&& fGateSays 0 'OK: the container run' --backlog-run-quick unit && fGateCalled '^docker run .* -e GITSBY_CICD_STEPS=0/1 .* --backlog-run-quick unit$'
}
## The gate passes, and says nothing about lint tool versions.
## Go tools only: the fixture pins those, and the rest are whatever this box has.
fGateNoDrift(){ fGateStatus 0 --no-container --gate && ! grep -qE 'Tool versions differ.* (staticcheck|golangci-lint|govulncheck|goversioninfo) ' "${gateOut}" ;}
## One -y run with every stage skipped but those named in $1 (sync lint test fuzz parity dogfood
## demogif publish), the rest passed on. Its exit status goes to ${gateRc}, output in ${gateOut},
## and the calls log starts empty.
fGateOnly(){
	local -a skip=()
	mapfile -t skip < <(fGateSkips "$1")
	shift
	: > "${gateCalls}"; gateRc=0
	fGateRun -y --no-container "${skip[@]}" "$@" </dev/null >"${gateOut}" 2>&1 || gateRc=$?
}
## fGateOnly without -y, so the run asks for the publish message, answered with the line in $1.
fGateOnlyAnswering(){
	local answer="$1"
	local -a skip=()
	mapfile -t skip < <(fGateSkips "$2")
	shift 2
	: > "${gateCalls}"; gateRc=0
	fGateRun --no-container "${skip[@]}" "$@" <<< "${answer}" >"${gateOut}" 2>&1 || gateRc=$?
}
## The --no-<stage> options for every stage not named in $1.
fGateSkips(){
	local keep=" $1 " s
	for s in sync lint test fuzz parity dogfood demogif remote publish; do [[ "${keep}" == *" ${s} "* ]] || printf '%s\n' "--no-${s}"; done
}
## After fGateOnly: the run exited $1, and every extended regex after it matches the calls log.
fGateRanCalling(){ local want="$1"; shift; [[ "${gateRc}" == "${want}" ]] && fGateCalled "$@" ;}
## After fGateOnly: the run exited $1, and its output matches the extended regex $2.
fGateRanSaying(){ [[ "${gateRc}" == "$1" ]] && grep -qE -- "$2" "${gateOut}" ;}
## The real publisher in ${pubDir}/repo, its backup off and the stubs first on PATH, with the
## options in $@. GIT_BACKUP_AND_PUBLISH_PATHS goes on the call. Status in ${pubRc}, output in
## ${pubDir}/out.
fPubRun(){
	pubRc=0
	( cd "${pubDir}/repo" || exit 1; GIT_BACKUP_AND_PUBLISH_NOBACKUP=1 PATH="${pubDir}/bin:${PATH}" \
		bash "${root}/cicd/utility/n8git_backup-and-publish" "$@" ) </dev/null >"${pubDir}/out" 2>&1 || pubRc=$?
}
## A commit pushed to the pipeline fixture's origin from a second clone, adding the line $1 to the
## file $2, upstream.txt when left out.
fGateUpstream(){
	local file="${2:-upstream.txt}"
	echo "$1" >> "${gateOther}/${file}"
	git -C "${gateOther}" add "${file}"
	git -C "${gateOther}" commit --quiet -m "$1"
	git -C "${gateOther}" push --quiet 2>/dev/null
}
## remote-tests.bash in its fixture, with the stubs first on PATH, and a session id set that the
## lock must not be handed. Output goes to ${rtOut}, the status in ${rtRc}, and the calls log
## starts empty.
fRemoteRun(){
	: > "${rtLog}"; rtRc=0
	(cd "${rt}" && HOME="${rtHome}" PATH="${rtBin}:${PATH}" X_CODE_SESSION_ID=s X_PID=$$ ./cicd/remote-tests.bash "$@") </dev/null >"${rtOut}" 2>&1 || rtRc=$?
}
## The boxes and settings the stage 7 checks expect, put back at the end of config.bash $1, so a
## tree narrowed to one box for stage 7 still passes. Wine is left off, since no check runs it.
fRemoteBoxes(){
	cat >> "$1" <<-'EOF'
		REMOTE_MAC_HOSTS=("b26")
		REMOTE_WINDOWS_HOSTS=("b29w" "vm925w:vm925wa,vm925w")
		REMOTE_MAC_GOARCH="amd64"
		REMOTE_MAC_BASH="/usr/local/bin/bash"
		REMOTE_MAC_NEEDS=(git go)
		REMOTE_MAC_DIR="gitsby-remote-tests"
		REMOTE_UNIX_DIR="gitsby-remote-tests"
		REMOTE_UNIX_HOSTS=("vmFreeBSD:bsdtest@vmFreeBSD" "vmDebARM64:tester@vmDebARM64")
		declare -gA REMOTE_UNIX_TARGETS=([vmFreeBSD]="freebsd/amd64" [vmDebARM64]="linux/arm64")
		REMOTE_UNIX_NEEDS=(bash git go)
		declare -gA REMOTE_UNIX_WINE=()
	EOF
}
## The tree's config.bash in the harness fixture, with those boxes.
fRemoteConfig(){ cp "${root}/cicd/config.bash" "${rt}/cicd/"; fRemoteBoxes "${rt}/cicd/config.bash" ;}
## The core budget a Mac or Unix box works out, with the cores $1, and the load $2 as Linux gives
## it, or as macOS and BSD do with $3 set. Prints the count, then the low-priority prefix.
fRemoteBudget(){
	local budget="" stubs="${rt}/budget-bin"
	budget="$(sed -n "/^budgetSh='/,/ionice -c 3\"; fi'\$/p" "${root}/cicd/remote-tests.bash" | sed "1s/^budgetSh='//; \$s/'\$//")"
	mkdir -p "${stubs}"
	printf '#!/bin/sh\necho %s\n' "$1" > "${stubs}/getconf"
	if [[ -n "${3:-}" ]]; then printf '#!/bin/sh\nexit 1\n' > "${stubs}/cat"; printf '#!/bin/sh\necho "{ %s 0.10 0.10 }"\n' "$2" > "${stubs}/sysctl"
	else printf '#!/bin/sh\necho "%s 0.10 0.10 1/100 1"\n' "$2" > "${stubs}/cat"; rm -f -- "${stubs:?}/sysctl"; fi
	chmod +x "${stubs}"/*
	PATH="${stubs}:${PATH}" sh -c "${budget}"'; echo "${GOMAXPROCS}"; echo "${lo}"'
}
## After a run: b26's Go tests and test.bash ran on the budget, and it comes out right.
fRemoteBudgetUsed(){
	grep -qE '^ssh b26 .*export GOMAXPROCS .* [$]lo [.]/gitsby-test -test[.]timeout=[0-9]+s -test[.]v$' "${rtLog}" \
		&& grep -qE '^ssh b26 .*export GOMAXPROCS .* [$]lo [^ ]+/bash cicd/test[.]bash$' "${rtLog}" \
		&& [[ "$(fRemoteBudget 8 3.00)" == $'4\nnice -n 19'* && "$(fRemoteBudget 8 4.50)" == $'2\n'* && "$(fRemoteBudget 1 0.00)" == $'1\n'* \
			&& "$(fRemoteBudget 16 9.00 mac)" == $'4\nnice -n 19'* && "$(fRemoteBudget 16 7.00 mac)" == $'8\n'* ]]
}
## The Go test limit $1 in the fixture's config.bash, in seconds, REMOTE_GO_TEST_TIMEOUT when left out.
fRemoteGoLimit(){ sed -n "s/^${1:-REMOTE_GO_TEST_TIMEOUT}=//p" "${rt}/cicd/config.bash" | tail -n 1 ;}
## After a run: it ran the Go tests on $1 boxes, and each native run passed the native limit to the
## test binary, and each run under Wine the Wine one.
fRemoteGoLimited(){
	local v="" vw="" n="" t="" w=""
	v="$(fRemoteGoLimit)" vw="$(fRemoteGoLimit REMOTE_GO_TEST_TIMEOUT_WINE)"
	n="$(grep -cE '^ssh .*-test[.]v([;& ]|$)' "${rtLog}" || true)"
	t="$(grep -vE '[[:space:]]wine ' "${rtLog}" | grep -cE "^ssh .* -test[.]timeout=${v}s -test[.]v([;& ]|\$)" || true)"
	w="$(grep -cE "^ssh .*[[:space:]]wine [^ ]+[.]exe -test[.]timeout=${vw}s -test[.]v; " "${rtLog}" || true)"
	[[ -n "${v}" && -n "${vw}" && "${v}" != "${vw}" && "${n}" == "$1" && "$((t + w))" == "${n}" ]]
}
## After a run with vmDebARM64's Wine on: it passed, Wine ran the Go tests with its own limit, under
## an outer one 300 s longer, and the 4 boxes with theirs.
fRemoteWineLimited(){
	local vw=""
	vw="$(fRemoteGoLimit REMOTE_GO_TEST_TIMEOUT_WINE)"
	[[ "${rtRc}" == 0 && -n "${vw}" ]] && fRemoteGoLimited 5 \
		&& grep -qE "^ssh tester@vmDebARM64 .*[[:space:]]timeout $((vw + 300)) [\$]lo wine [.]/gitsby-test-windows-arm64[.]exe -test[.]timeout=${vw}s -test[.]v; r=" "${rtLog}" \
		&& grep -qxF '  vmDebARM64: go test (windows/arm64 under Wine)' "${rtOut}"
}
## True when a run with the limit $1 set to 10m in config.bash stopped with usage, naming it, and
## reached no box. config.bash is put back after.
fRemoteLimitRefused(){
	echo "$1='10m'" >> "${rt}/cicd/config.bash"
	fRemoteRun --mac-bin "${rtMacBin}"
	fRemoteConfig
	[[ "${rtRc}" == 2 ]] && grep -qxF "config.bash: $1 is not a whole number of seconds" "${rtOut}" && ! grep -q '^ssh ' "${rtLog}"
}
## True when the last run made a folder under %TEMP% on the Windows box $1, and removed that one
## through the guard.
fRemoteWinCleaned(){
	local d="" leaf=""
	d="$(sed -n "s/^ssh $1 .*mkdir \"\\(%TEMP%[^\"]*\\)\".*/\\1/p" "${rtLog}")"
	d="${d%%$'\n'*}" leaf="${d##*\\}"
	[[ "${d}" == '%TEMP%\test_gitsby_'* ]] && grep -qxF "if (-not (fSafeRm (Join-Path \$env:TEMP '${leaf}'))) { exit 1 }" <<< "$(fRemoteWinGuard "$1")"
}
## The script the last run sent the Windows box $1 to remove its folder with, decoded.
fRemoteWinGuard(){
	local b=""
	b="$(sed -n "s/^ssh $1 .*powershell -NoProfile -NonInteractive -EncodedCommand \\([A-Za-z0-9+\/=]*\\)\$/\\1/p" "${rtLog}")"
	base64 -d <<< "${b%%$'\n'*}" | iconv -f UTF-16LE -t UTF-8
}
## True when the remote shell for the stage's folder a/b puts it under HOST_TEMP, then under TMPDIR
## less its last slash, then under /tmp.
fRemoteDirSh(){
	local sh="" got=""
	eval "$(grep '^fDirSh()' "${root}/cicd/remote-tests.bash")"
	sh="$(fDirSh a/b)"
	got="$(env HOST_TEMP=/h TMPDIR=/t/ sh -c "${sh}; echo \"\$d\"") $(env -u HOST_TEMP TMPDIR=/t/ sh -c "${sh}; echo \"\$d\"") $(env -u HOST_TEMP -u TMPDIR sh -c "${sh}; echo \"\$d\"")"
	[[ "${got}" == '/h/a/b /t/a/b /tmp/a/b' ]]
}
## A push from $1, the rest being its arguments. Output goes to ${hookOut}; the gate log starts empty.
fHookPush(){ local dir="$1"; shift; : > "${hookLog}"; git -C "${dir}" push "$@" >"${hookOut}" 2>&1 ;}
## One digest of every file under $1, names and contents, to show a directory was left as it was.
fTreeDigest(){ (cd "$1" && find . -type f -exec sha256sum {} + | LC_ALL=C sort | sha256sum) ;}
## The release fixture's HEAD, tags, what its origin has and whether its tree is clean, as one string.
fRelState(){ { git -C "${relRepo}" rev-parse HEAD; git -C "${relRepo}" tag; git -C "${relRepo}" ls-remote origin; git -C "${relRepo}" status --porcelain; } 2>&1 ;}
## The release fixture's changelog section for version $1, and its downloads table one row per
## line with the padding taken out, then 'aligned' when every row's pipes sit in the same columns.
fRelSection(){ awk -v ver="## $1 - " 'index($0, ver) == 1 {f = 1; next} f && /^## /{exit} f' "${relRepo}/changelog.md" ;}
fRelTable(){ fRelSection "$1" | awk '
	/^\| / { pos = ""; for (i = 1; i < length($0); i++) if (substr($0, i, 2) == "| ") pos = pos i ","
		if (cols == "") cols = pos; else if (pos != cols) bad = 1
		row = $0; gsub(/ *\| */, "|", row); print substr(row, 2) }
	END { if (cols != "" && !bad) print "aligned" }' ;}
## release.bash in that fixture with the stubs first on PATH. Output goes to ${relOut}, its exit
## status in ${relRc}, and the calls log starts empty.
fRelRun(){ : > "${relCalls}"; relRc=0; (cd "${relRepo}" && PATH="${rel}/bin:${PATH}" bash cicd/release.bash "$@") </dev/null >"${relOut}" 2>&1 || relRc=$? ;}
## config.bash's glob array $1 expanded the way the engine does it, from the repo root: the files,
## sorted, one per line. With $2 set to 'empty', the globs that match no file instead.
fLintGlobs(){
	(
		cd "${root}" || exit 1
		# shellcheck source=/dev/null
		source cicd/config.bash
		local -n lgGlobs="$1"
		local g f n
		shopt -s nullglob
		for g in "${lgGlobs[@]}"; do
			n=0
			for f in ${g}; do
				if [[ -f "${f}" ]]; then n=$((n + 1)); [[ "${2:-}" == empty ]] || printf '%s\n' "${f}"; fi
			done
			if [[ "${2:-}" == empty ]] && ((n == 0)); then printf '%s\n' "${g}"; fi
		done
	) | LC_ALL=C sort -u
}
## The files named on stdin that the glob array $1 leaves out, or with $2 set to 'both', also the
## files it names that are not on stdin. Empty stdin answers with a line, so a lookup that found
## nothing cannot read as full coverage.
fLintUncovered(){
	local listed=""
	listed="$(LC_ALL=C sort -u)"
	if [[ -z "${listed}" ]]; then echo "(nothing listed)"; return 0; fi
	if [[ "${2:-}" == both ]]; then LC_ALL=C comm -3 <(printf '%s\n' "${listed}") <(fLintGlobs "$1")
	else LC_ALL=C comm -23 <(printf '%s\n' "${listed}") <(fLintGlobs "$1"); fi
}
## Tracked files outside legacy/ that are bash by name or by shebang, so a script without the
## extension is not missed.
fTrackedBash(){
	local f first
	(cd "${root}" && git ls-files ':!legacy') | while IFS= read -r f; do
		first=""
		if [[ -f "${root}/${f}" ]]; then IFS= read -r first < "${root}/${f}" || true; fi
		if [[ "${f}" == *.bash || "${first}" =~ ^#!.*[/[:space:]]bash([[:space:]]|$) ]]; then printf '%s\n' "${f}"; fi
	done
}
## Pipes into a reader that quits early, as file:line, in tracked bash outside legacy/. Under
## pipefail the writer's SIGPIPE fails the line, and BSD grep writes a line at a time, so a
## check passed on Linux and failed on FreeBSD. A bash -c string runs without pipefail, and
## '|| true' takes the code. The brackets keep this file from matching itself.
fEarlyClose(){
	local f="" n=0
	while IFS= read -r f; do
		((++n))
		awk -v f="${f}" '
			/^[ \t]*#/ { next }
			{ if (!len) start = FNR; line = line $0; len++ }
			/\\$/ { next }
			{ if (line !~ /bash -c/ && line !~ /\|\| *true/ && line ~ /(^|[^|])[|][ \t]*(h[e]ad([ \t]|$)|g[r]ep[ \t]+-[A-Za-z]*q|a[w]k[^|]*exit)/) print f ":" start
			  line = ""; len = 0 }' "${root}/${f}"
	done < <(fTrackedBash)
	((n)) || echo "(no files)"
}
## Functions defined in the pipeline's bash whose name shows up nowhere else in it, as file: name.
## Any other mention counts as a call, so a name only a comment keeps is missed, not flagged.
fUnusedFunctions(){
	local f="" n=""
	local -a files=()
	while IFS= read -r f; do files+=("${root}/${f}"); done < <(cd "${root}" && git ls-files 'cicd/*.bash')
	((${#files[@]})) || { echo "(no files)"; return 0; }
	for f in "${files[@]}"; do
		while IFS= read -r n; do
			(($(cat -- "${files[@]}" | grep -cwF -- "${n}") > 1)) || printf '%s: %s\n' "${f#"${root}"/}" "${n}"
		done < <(sed -nE 's/^[[:space:]]*(function[[:space:]]+)?([A-Za-z_][A-Za-z0-9_]*)[[:space:]]*\(\)[[:space:]]*\{.*/\2/p' "${f}" | sort -u)
	done
}
## Tracked scripts and Go files, legacy/ too, that name a terminal multiplexer or a kill by process
## name. A file with no extension counts when it starts with #!.
fKillByName(){
	local f="" first=""
	local -a files=()
	while IFS= read -r f; do
		[[ -f "${root}/${f}" ]] || continue
		case "${f##*/}" in
			*.bash|*.sh|*.go|*.py|*.ps1|*.psm1) files+=("${root}/${f}") ;;
			*.*) ;;
			*) first=""; IFS= read -r first < "${root}/${f}" || true; [[ "${first}" != '#!'* ]] || files+=("${root}/${f}") ;;
		esac
	done < <(cd "${root}" && git ls-files)
	((${#files[@]})) || { echo "(no files)"; return 0; }
	grep -lwE 'tm[u]x|pk[i]ll|kil[l]all' -- "${files[@]}" || true
}
## A CodeQL report for codeql-findings.py: $1 the file, $2 the files it extracted, space separated,
## then one "rule path" per finding. Its language is Python when the first file is a .py one, and
## Go otherwise. go/style and py/style are tagged maintainability only, go/bug correctness, py/bug
## correctness and reliability, and py/hole security.
fSarif(){
	local out="$1" scanned="$2" f="" sep="" arts="" res="" lang="go"
	shift 2
	[[ "${scanned%% *}" != *.py ]] || lang="py"
	for f in ${scanned}; do arts+="${sep}{\"physicalLocation\":{\"artifactLocation\":{\"uri\":\"${f}\"}}}"; sep=","; done
	sep=""
	for f in "$@"; do
		res+="${sep}{\"ruleId\":\"${f%% *}\",\"message\":{\"text\":\"found\"},\"locations\":[{\"physicalLocation\":{\"artifactLocation\":{\"uri\":\"${f#* }\"},\"region\":{\"startLine\":3}}}]}"; sep=","
	done
	printf '{"runs":[{"tool":{"driver":{"rules":[{"id":"go/style","properties":{"tags":["quality","maintainability"]}},{"id":"go/bug","properties":{"tags":["quality","correctness"]}},{"id":"py/style","properties":{"tags":["quality","maintainability"]}},{"id":"py/bug","properties":{"tags":["quality","correctness","reliability"]}},{"id":"py/hole","properties":{"tags":["security","external/cwe/cwe-020"]}}]}},"invocations":[{"toolExecutionNotifications":[{"descriptor":{"id":"%s/diagnostics/successfully-extracted-files"},"locations":[%s]}]}],"results":[%s]}]}\n' "${lang}" "${arts}" "${res}" > "${out}"
}
## True when codeql-findings.py, given the rest of the args, exits with exactly $1.
fFindings(){ local want="$1" rc=0; shift; python3 "${root}/cicd/utility/codeql-findings.py" "$@" >/dev/null 2>&1 || rc=$?; [[ "${rc}" == "${want}" ]] ;}
## Whether the lock line for $1 is pinned by hash and goes to the system python: the image's own
## patterns, run over the lock, send it to the file installed there and keep it out of the venv's.
fSysPyFromLock(){
	local dockerfile="${root}/cicd/container/Dockerfile" lock="${root}/cicd/container/requirements.txt" sysPat="" venvPat=""
	sysPat="$(sed -n "s|.*grep -E '\([^']*\)' /tmp/pytools.txt > /tmp/sys.txt.*|\1|p" "${dockerfile}")"
	venvPat="$(sed -n "s|.*grep -vE '\([^']*\)' /tmp/pytools.txt > /tmp/venv.txt.*|\1|p" "${dockerfile}")"
	[[ -n "${sysPat}" && -n "${venvPat}" ]] && grep -qE "^$1==[^ ]+ --hash=sha256:[0-9a-f]{64}\$" "${lock}" \
		&& grep -q "^$1==" <<< "$(grep -E -- "${sysPat}" "${lock}")" && grep -q "^$1==" <<< "$(grep -E -- "${venvPat}" "${lock}")" \
		&& grep -qF -- "--python /usr/bin/python3 install" "${dockerfile}" && grep -qF -- "-r /tmp/sys.txt" "${dockerfile}"
}
## The lock's Pillow line is the version TOOL_VERSIONS records, pinned by hash. The image installs
## it on the system python, and no Debian Pillow beside it.
fPillowFromLock(){
	local want="" dockerfile="${root}/cicd/container/Dockerfile"
	# shellcheck source=/dev/null
	want="$(cd "${root}" && source cicd/config.bash && printf '%s\n' "${TOOL_VERSIONS[@]}" | sed -n 's/^Pillow=//p')"
	[[ -n "${want}" ]] && grep -qE "^pillow==${want//./\\.} --hash=sha256:[0-9a-f]{64}\$" "${root}/cicd/container/requirements.txt" \
		&& fSysPyFromLock pillow && ! grep -qwE 'python3-pil' "${dockerfile}"
}
## PyYAML the same way, and the build fails where test.bash's own probe would.
fPyYamlFromLock(){
	local dockerfile="${root}/cicd/container/Dockerfile"
	fSysPyFromLock pyyaml && grep -qF "python3 -I -c 'import yaml'" "${dockerfile}" && ! grep -qwE 'python3-yaml' "${dockerfile}"
}
## markdownlint-cli comes from its lock, at the version TOOL_VERSIONS records, with every package
## in the lock pinned by sha512 to the npm registry. The image installs it with npm ci and runs no
## package's scripts. $1 the recipe and $2 the lock's folder, the repo's own by default.
# shellcheck disable=SC2016  ## The recipe's ${PATH} is matched as written.
fMarkdownlintFromLock(){
	local dockerfile="${1:-${root}/cicd/container/Dockerfile}" dir="${2:-${root}/cicd/container/markdownlint}" want=""
	# shellcheck source=/dev/null
	want="$(cd "${root}" && source cicd/config.bash && printf '%s\n' "${TOOL_VERSIONS[@]}" | sed -n 's/^markdownlint=//p')"
	[[ -n "${want}" ]] && grep -qxF 'COPY container/markdownlint/package.json container/markdownlint/package-lock.json /opt/markdownlint/' "${dockerfile}" \
		&& grep -qF '(cd /opt/markdownlint && PATH="/opt/node/bin:${PATH}" npm ci --ignore-scripts ' "${dockerfile}" \
		&& ! grep -qE 'npm (install|i) |npx ' "${dockerfile}" \
		&& python3 -I -c '
import json, re, sys
want, d = sys.argv[1], sys.argv[2]
pkg = json.load(open(d + "/package.json"))
lock = json.load(open(d + "/package-lock.json"))
pk = lock["packages"]
deps = {"markdownlint-cli": want}
others = [v for k, v in pk.items() if k]
ok = pkg.get("dependencies") == deps and pk[""].get("dependencies") == deps and lock.get("lockfileVersion") == 3 \
	and pk.get("node_modules/markdownlint-cli", {}).get("version") == want and others \
	and all(re.fullmatch(r"sha512-[A-Za-z0-9+/]{86}==", v.get("integrity", "")) and v.get("resolved", "").startswith("https://registry.npmjs.org/") for v in others)
sys.exit(0 if ok else 1)' "${want}" "${dir}"
}
## Each tool version check in the image's recipe, run as the build runs it, under sh with only
## the check's version set: it passes on that version, and fails on another and on a tool that
## isn't there. Prints each one that doesn't, and nothing when all do. $1 the recipe, the
## repo's own by default.
fImageVersionChecks(){
	local dockerfile="${1:-${root}/cicd/container/Dockerfile}" dir="${work}/version-checks" line="" tool="" var="" want="9.8.7" rc=0
	local -i n=0
	mkdir -p "${dir}/bin" && ln -sf "$(command -v awk)" "${dir}/bin/awk" || return 1
	while IFS= read -r line; do
		n+=1
		line="${line#*&& }"; line="${line% \\}"
		var="$(sed -n 's/.*want="\${\([A-Za-z_]*\)}".*/\1/p' <<< "${line}")"
		tool="${line#PATH=\"* }"; tool="${tool%% *}"
		[[ -n "${var}" && "${tool}" =~ ^[a-z][a-z-]*$ ]] || { echo "can't read: ${line}"; continue; }
		# shellcheck disable=SC2016  ## The stub's own variable.
		printf '#!/bin/sh\nprintf "%%s\\n" "${STUB}"\n' > "${dir}/bin/${tool}" && chmod +x "${dir}/bin/${tool}"
		rc=0; env -i PATH="${dir}/bin" "${var}=${want}" STUB="${want} ${want} ${want}" /bin/sh -c "${line}" >/dev/null 2>&1 || rc=$?
		((rc == 0)) || echo "${tool}: fails on its own version"
		rc=0; env -i PATH="${dir}/bin" "${var}=${want}" STUB="0.0 0.0 0.0" /bin/sh -c "${line}" >/dev/null 2>&1 || rc=$?
		((rc != 0)) || echo "${tool}: passes on another version"
		rm -f -- "${dir:?}/bin/${tool:?}"
		rc=0; env -i PATH="${dir}/bin" "${var}=${want}" /bin/sh -c "${line}" >/dev/null 2>&1 || rc=$?
		((rc != 0)) || echo "${tool}: passes when it isn't there"
	done < <(grep -E '\| awk -v want=' "${dockerfile}")
	((n >= 5)) || echo "found ${n} version checks, not 5"
}
## Whether the script $1 refuses a bash below its floor before running anything: a copy with the
## floor raised past any real bash, named as the original, has to exit 1 with the one line. A
## copy the raise didn't change has no floor and is not run, since some of these do real work.
fBashFloorRefuses(){
	local dir="${work}/bash-floor/${1//\//_}" out="" rc=0
	mkdir -p "${dir}"
	sed 's/< 404 ))/< 9999 ))/' "${root}/$1" > "${dir}/${1##*/}"
	if cmp -s "${root}/$1" "${dir}/${1##*/}"; then return 1; fi
	out="$(cd "${dir}" && bash "./${1##*/}" </dev/null 2>&1)" || rc=$?
	[[ "${rc}" == 1 && "${out}" == "${1##*/}: Needs bash 4.4 or newer, and this is bash ${BASH_VERSION}."* && "${out}" != *$'\n'* ]]
}

## Whether shellcheck's brace rule is on for the whole of script $1. The directive has to come
## before the first command, or it covers only the command after it.
fBraceRuleOn(){ awk '/^[[:space:]]*#[[:space:]]*shellcheck[[:space:]].*enable=require-variable-braces/ { on = 1; exit }
	/^[[:space:]]*($|#)/ { next } { exit } END { exit !on }' "${root}/$1" ;}

## The whole suite, against whatever ${gitsby} points at.
## The two lists a --staged plan shows under its commit, as "committed|left", each name followed
## by a space.
fStagedListsAre(){ [[ "$(fPlanOf < "$1" | awk '
	/Changes to commit:/ { s = 1; next }
	/Changes to leave alone:/ { s = 2; next }
	/^    [^ ]/ { s = 0 }
	s == 1 && NF { c = c $1 " " }
	s == 2 && NF { l = l $1 " " }
	END { printf "%s|%s", c, l }')" == "$2" ]] ;}

## --staged commits the index and leaves the rest of the tree where it is. Its pulls go without
## --autostash, since git reapplies that without --index and staged work comes back unstaged, so
## the commit after the pull would take nothing. Where git would then refuse a step over the edits
## left in the tree, the run is refused before its plan. Own origin, with main, dev and feat.
fStagedChecks(){
	local stO="${work}/$1-staged.git" stA="${work}/$1-stageda" stB="${work}/$1-stagedb" stOut="${work}/$1-staged.out" stHead=""
	git init --quiet --bare -b main "${stO}"
	git clone --quiet "${stO}" "${stA}" 2>/dev/null
	( cd "${stA}" && echo a > f1 && echo b > f2 && echo z > far && git add f1 f2 far && git commit --quiet -m init && git push --quiet -u origin main
	  git checkout --quiet -b dev && git push --quiet -u origin dev && git checkout --quiet -b feat && git push --quiet -u origin feat )
	git clone --quiet "${stO}" "${stB}"
	( cd "${stB}" && git checkout --quiet feat && echo x > far && git add far && git commit --quiet -m "from B" && git push --quiet )
	( cd "${stA}" && echo a2 > f1 && git add f1 && echo b2 > f2 && echo u > untracked
	  "${gitsby}" -q pullcom --staged 'only f1' > "${stOut}" 2>&1 ) || true
	fAssertNotPlan "[ddhtb] pullcom --staged plans no 'git add'"  'git add'  cat "${stOut}"
	fAssertPlan    "[ddhtc] and pulls with no --autostash"        '^ +git merge --ff-only origin/feat \*$'  cat "${stOut}"
	fAssert        "[ddhtd] the plan lists what is committed and what stays"  fStagedListsAre "${stOut}" "f1 |f2 untracked "
	fAssert        "[ddhte] the commit takes the staged file alone, on top of origin's commit" \
		bash -c "cd '${stA}' && [[ \"\$(git show --name-only --format= HEAD)\" == f1 && \"\$(git log -1 --format=%s HEAD~1)\" == 'from B' ]]"
	fAssert        "[ddhtf] and the unstaged edit and new file stay as they were" \
		bash -c "cd '${stA}' && [[ \"\$(git status --porcelain | tr '\n' ,)\" == ' M f2,?? untracked,' ]] && grep -qx b2 f2"
	fAssert        "[ddhtg] nothing staged says so and commits nothing" \
		bash -c "cd '${stA}' && head=\"\$(git rev-parse HEAD)\" && out=\"\$('${gitsby}' -q pullcom --staged 2>&1)\" && grep -q 'Nothing staged, so nothing was committed' <<< \"\${out}\" && [[ \"\$(git rev-parse HEAD)\" == \"\${head}\" ]]"
	( cd "${stA}" && git push --quiet )
	## Ignoring the flag on a command that commits everything would sweep in what it kept out.
	## Off since 2026-10-05: release takes --staged now, so it is no longer refused. ddhvb below
	## asks the same of repo connect, which still commits the whole tree.
	# fAssertOut     "[ddhth] --staged is refused where the whole tree would be committed"  'staged works with pullcom, sync'  bash -c "cd '${stA}' && '${gitsby}' -q release --staged 2>&1"
	fAssertOut     "[ddhvb] --staged is refused where the whole tree would be committed"  'staged works with pullcom, sync, .*, pr create and release\.'  bash -c "cd '${stA}' && '${gitsby}' -q repo connect '${work}/$1-staged-nowhere.git' --staged 2>&1"
	fAssertOut     "[ddhtj] help lists --staged"  '^  --staged \.+: Commit only what is staged'  "${gitsby}" --help
	fAssertNotOut  "[df02a] help names the git host CLI for --any-identity, not gh"  "gh's active account"  "${gitsby}" --help

	## origin changes the file with an unstaged edit here: no stash, so git would refuse the pull.
	( cd "${stB}" && git pull --quiet --ff-only && echo x2 > f2 && git add f2 && git commit --quiet -m "f2 from B" && git push --quiet )
	( cd "${stA}" && echo a3 > f1 && git add f1 )
	stHead="$(git -C "${stA}" rev-parse HEAD)"
	fAssertOut     "[ddhtk] a pull that would overwrite an unstaged edit is refused"  "'git merge --ff-only origin/feat' would overwrite edits here"  bash -c "cd '${stA}' && '${gitsby}' -q pullcom --staged 2>&1"
	fAssertNotOut  "[ddhtm] before the plan"  'Going to do'  bash -c "cd '${stA}' && '${gitsby}' -q pullcom --staged 2>&1"
	fAssert        "[ddhtn] with the tree and branch as they were" \
		bash -c "cd '${stA}' && [[ \"\$(git status --porcelain | tr '\n' ,)\" == 'M  f1, M f2,?? untracked,' && \"\$(git rev-parse HEAD)\" == '${stHead}' ]]"
	( cd "${stA}" && git checkout --quiet -- f2 && git merge --quiet --ff-only origin/feat )

	## br switch commits the staged file on the branch it leaves, and carries the rest over.
	fAssert        "[ddhtp] br switch --staged commits the staged file and carries the rest" \
		bash -c "cd '${stA}' && '${gitsby}' -q br switch dev --staged && [[ \"\$(git branch --show-current)\" == dev && \"\$(git status --porcelain | tr '\n' ,)\" == '?? untracked,' && \"\$(git show origin/feat:f1)\" == a3 ]]"
	## A checkout that would overwrite an edit left behind is refused before anything runs.
	( cd "${stB}" && git checkout --quiet dev && echo dv > l1 && git add l1 && git commit --quiet -m l1 && git push --quiet
	  git checkout --quiet feat && git pull --quiet --ff-only && echo s > s1 && git add s1 && echo mine > l1 )
	fAssertOut     "[ddhtq] a checkout that would overwrite a file left behind is refused"  "'git checkout dev' would overwrite edits here"  bash -c "cd '${stB}' && '${gitsby}' -q br switch dev --staged 2>&1"
	fAssert        "[ddhtr] with nothing committed or pushed" \
		bash -c "cd '${stB}' && [[ \"\$(git branch --show-current)\" == feat && \"\$(git rev-parse HEAD)\" == \"\$(git rev-parse origin/feat)\" && \"\$(git status --porcelain | tr '\n' ,)\" == 'A  s1,?? l1,' ]]"

	## br create from dev commits nothing and carries the tree, and the pull on the way keeps what
	## is staged. dev moves on origin so that pull has something to bring in.
	( cd "${stB}" && git stash --quiet --include-untracked && git checkout --quiet dev && git merge --quiet --ff-only origin/dev && echo f9 > far2 && git add far2 && git commit --quiet -m far2 && git push --quiet )
	( cd "${stA}" && echo b9 > f2 && git add f2
	  "${gitsby}" -q br create feat4 --staged > "${stOut}" 2>&1 ) || true
	fAssertNotPlan "[ddhts] br create from dev --staged pulls with no --autostash"  'autostash'  cat "${stOut}"
	fAssert        "[ddhtt] and the staged edit is still staged on the new branch" \
		bash -c "cd '${stA}' && [[ \"\$(git branch --show-current)\" == feat4 && \"\$(git status --porcelain | tr '\n' ,)\" == 'M  f2,?? untracked,' && -f far2 ]]"

	## br merge commits the staged part, merges it, and carries the rest to dev.
	fAssert        "[ddhtv] br merge --staged merges the staged edit and carries the rest" \
		bash -c "cd '${stA}' && '${gitsby}' -q br merge --staged 'merge feat4' && [[ \"\$(git branch --show-current)\" == dev && \"\$(git show dev:f2)\" == b9 && \"\$(git log -1 --format=%s)\" == 'merge feat4' && \"\$(git status --porcelain | tr '\n' ,)\" == '?? untracked,' ]]"
	fAssert        "[ddhtw] and publishes dev" \
		bash -c "cd '${stA}' && [[ \"\$(git rev-parse dev)\" == \"\$(git rev-parse origin/dev)\" ]]"

	## release parks the staged part only, and every step after it, the merge, the tag, the move
	## back to dev, runs with the rest still in the tree. main is brought level with dev first, so
	## f2 is the same on both and its edit can ride along.
	( cd "${stA}" && git branch --quiet -f main dev && git push --quiet origin main && echo r1 > f1 && git add f1 && echo r2 > f2
	  "${gitsby}" -q release --staged > "${stOut}" 2>&1 ) || true
	fAssertNotPlan "[ddhvc] release --staged plans no 'git add'"  'git add'  cat "${stOut}"
	fAssert        "[ddhvd] and lists what is committed and what stays"  fStagedListsAre "${stOut}" "f1 |f2 untracked "
	fAssert        "[ddhve] the release takes the staged edit alone, tagged on origin" \
		bash -c "cd '${stA}' && [[ \"\$(git show origin/main:f1)\" == r1 && \"\$(git show origin/main:f2)\" == b9 ]] && git ls-remote --tags origin | grep -q 'refs/tags/v0\.1\.0$'"
	fAssert        "[ddhvf] and ends back on dev with the rest of the tree as it was" \
		bash -c "cd '${stA}' && [[ \"\$(git branch --show-current)\" == dev && \"\$(git status --porcelain | tr '\n' ,)\" == ' M f2,?? untracked,' ]] && grep -qx r2 f2"
	## Only the index is parked, so a level repo with edits left out of it has nothing new.
	fAssertOut     "[ddhvg] with nothing staged and nothing new, release --staged says so"  'Nothing new to release since v0\.1\.0'  bash -c "cd '${stA}' && '${gitsby}' -q release --staged 2>&1"
	fAssert        "[ddhvh] and cuts no tag" \
		bash -c "cd '${stA}' && [[ \"\$(git tag | tr '\n' ,)\" == 'v0.1.0,' ]]"
	## main gains a fix to far, which has an edit here: the checkout of main would be refused.
	( cd "${stB}" && git checkout --quiet main && git pull --quiet --ff-only && echo hot > far && git add far && git commit --quiet -m hot && git push --quiet )
	( cd "${stA}" && git fetch --quiet && git branch --quiet -f main origin/main && echo mine > far && echo r3 > f1 && git add f1 )
	stHead="$(git -C "${stA}" rev-parse HEAD)"
	fAssertOut     "[ddhvj] a release whose checkout would overwrite a file left behind is refused"  "'git checkout main' would overwrite edits here"  bash -c "cd '${stA}' && '${gitsby}' -q release --staged 2>&1"
	fAssert        "[ddhvk] before the plan, with nothing committed or tagged" \
		bash -c "cd '${stA}' && out=\"\$('${gitsby}' -q release --staged 2>&1)\"; ! grep -q 'Going to do' <<< \"\${out}\" && [[ \"\$(git rev-parse HEAD)\" == '${stHead}' && \"\$(git rev-parse origin/dev)\" == '${stHead}' && \"\$(git status --porcelain | tr '\n' ,)\" == 'M  f1, M f2, M far,?? untracked,' && \"\$(git tag | tr '\n' ,)\" == 'v0.1.0,' ]]"
}

## README says "Gitsby has ten". The help's command groups start at "Common commands:".
# shellcheck disable=SC2016  ## The recipe's $(git log ...) is matched as written, and the config is read in a child.
fReadmeRecipeMatches(){ local line="" both="" flags="" ld=""
	both="$(cd "${root}" && bash -c 'source cicd/config.bash && printf "%s|%s" "${GO_BUILD_FLAGS[*]}" "${GO_LDFLAGS_COMMON}"')" || return 1
	flags="${both%%|*}"; ld="${both#*|}"
	line="$(grep -m1 '^CGO_ENABLED=0 GOAMD64=v1 go build ' "${root}/README.md")" || return 1
	[[ -n "${flags}" && -n "${ld}" && "${line}" == *" build ${flags} -ldflags \"${ld} -X main.version="* && "${line}" == *' -X main.buildEpoch=$(git log -1 --format=%ct)" '* ]] ;}
fHelpCountsTen(){ local help="" n=""; help="$("${gitsby}" --help)"
	n="$(awk '/^Options:/{exit} /^Common commands:/{f=1} f && /^  [a-z]/{print $1}' <<< "${help}" | sort -u | wc -l)"
	[[ "${n// /}" == "10" ]] && grep -qF 'Gitsby has ten' "${here}/../README.md" ;}
## Each command and its placeholders, 1 per line, from the help and from the README's
## Commands table. A help line too long for its column starts its text with them.
fHelpSyntaxes(){ local help=""; help="$("${gitsby}" --help)" || return 1
	awk '/^Options:/{exit} /^Common commands:/{f=1} f && /^  [a-z]/' <<< "${help}" \
	| sed -E 's/^  //; s/^([^:]*[^ .:]) *\.*: /\1\t/' \
	| awk -F'\t' '{ if ($1 !~ /[<[]/ && $2 ~ /^[<[]/) { sub(/\. .*/, "", $2); print $1 " " $2 } else print $1 }' | sort ;}
fReadmeSyntaxes(){ awk '/^\| Command /{f=1; next} f && !/^\|/{exit} f && /^\| `/' "${root}/README.md" | sed 's/\\|/\x01/g' \
	| awk -F'|' '{ c=$2; a=$3; gsub(/[` ]+$|^[` ]+/, "", c); gsub(/[` ]+$|^[` ]+/, "", a); gsub(/\x01/, "|", a); print (a == "" ? c : c " " a) }' | sort ;}
## The exit status table, as one file and then the other has it.
fExitTable(){ awk '/^\| Exit status/{f=1} f && !/^\|/{exit} f' "$1" ;}
fExitTablesMatch(){ local readme="" guide=""
	readme="$(fExitTable "${root}/README.md")"; guide="$(fExitTable "${root}/project/style-guide_ui-ux.md")"
	[[ -n "${readme}" && "${readme}" == "${guide}" ]] ;}
## Every Go compile in the pipeline scripts, one per line with its continuations joined: a
## bare 'go build' or 'go test -c' as a command, or an fImageGo call. Messages that name
## 'go build' don't start a command, so they stay out.
fBuildSites(){
	local f
	for f in cicd/cicd.bash cicd/release.bash cicd/remote-tests.bash; do
		awk '/^[[:space:]]*#/{next} { if (sub(/\\$/, "")) { j = j $0 " "; next } print j $0; j = "" }' "${root}/${f}"
	done | grep -E '^[[:space:]]*fImageGo[[:space:]]|(^|&&|\(|;)[[:space:]]*([A-Z_][A-Z0-9_]*=[^[:space:]]*[[:space:]]+)*go (build|test -c)[[:space:]]'
}
## Five sites at least, so a pattern that stops matching can't pass on none.
fBuildSitesCapped(){ local sites=""; sites="$(fBuildSites)" || return 1
	[[ $(grep -c . <<< "${sites}") -ge 5 ]] && ! grep -qvE -- '-p "\$\{(BUILD|HEAVY)_JOBS\}"' <<< "${sites}" ;}
## The sparse checkout cases: a run's exit, output and folder, and its GIT_TRACE file. An empty
## trace means gitsby ran no git, so it can't say the dry run was skipped.
fSparseRefused(){ [[ "${1}" == 1 && "${2}" == *"File: out/o.txt"* && "${2}" != *"Going to do"* ]] && grep -qF -- "add --all --dry-run" "${3}/trace" && git -C "${3}/w" diff --cached --quiet; }
fNoSparseReads(){ [[ -s "${1}" ]] && ! grep -qE -- "add --all --dry-run|core\.sparseCheckout" "${1}"; }

fRunSuite(){
	fEcho_Clean "suite: ${1} (${gitsby})"

	## Help + bad input surface
	fAssert     "[da8kx] help exits 0"                 "${gitsby}" --help
	fAssert     "[da8ky] version exits 0"              "${gitsby}" -v
	fAssert     "[dab74] bare 'help' word works"       "${gitsby}" help
	fAssert     "[dab75] bare 'version' word works"    "${gitsby}" version
	fAssertOut  "[dae0j] help keeps the pull-then-commit order" 'sync .*: Pull, commit, and push' "${gitsby}" --help
	fAssertOut  "[dae1g] help doesn't promise a bare patch bump" 'release .*: .*Next after latest tag' "${gitsby}" --help
	fAssertOut  "[dae1h] help doesn't overpromise br create"    'br create .*: .*carried or parked'   "${gitsby}" --help
	fAssertOut  "[ddj3h] help lists --yes"                      '^  -q, -y, --quiet, --yes: Assume yes' "${gitsby}" --help
	fAssertOut  "[ddk4f] help says repo connect takes owner/name"  '^  repo connect .*owner/name' "${gitsby}" --help
	fAssertOut  "[ddk4g] help gives account set its args"       '^  account set \.*: <account> <key> <value>\. ' "${gitsby}" --help
	fAssertOut  "[ddk4h] help gives account unset its args"     '^  account unset \.*: <account> <key>\. ' "${gitsby}" --help
	fAssert     "[ddj3j] README's command count matches the help" fHelpCountsTen
	fAssert     "[df4ee] README's Commands table and the help name the same commands and placeholders" diff <(fHelpSyntaxes) <(fReadmeSyntaxes)
	fAssert     "[df4f7] README's exit status table is the UI style guide's" fExitTablesMatch
	## A pasted step line has to run as shown, so it quotes what the plan quotes.
	fAssert     "[ddj3g] a step line quotes the message the way the plan does" \
		fPlanRan 'git commit -m' bash -c "d='${work}/$1-quoted' && git init --quiet \"\${d}\" && cd \"\${d}\" && echo q > f && '${gitsby}' -q pullcom -m 'two words; here'"
	## Asking for help after a command is the reflex every git user has, and both builds must
	## answer it the same way. -v is the opposite case: alongside a command it used to make the
	## PowerShell build print the version and exit 0, doing none of the work it was asked for.
	fAssert     "[dafqy] --help works after a command"     "${gitsby}" update --help
	fAssert     "[dafqz] --help works after noun and verb" "${gitsby}" br create --help
	fAssert     "[dafr0] -h works after a command"         "${gitsby}" update -h
	fAssertOut  "[df4f6] help opens on showing the git and asking first"  '^shows the repo state and the exact git it will run, then asks first\.'  "${gitsby}" --help
	## A command's --help is its own Syntax block, not the whole screen.
	fAssertOut  "[df4f2] br create --help prints its own syntax"  '^Syntax: gitsby br create <branch>$'  "${gitsby}" br create --help
	fAssertNotOut "[df4f3] and not the whole screen"             '^Common commands:'                   "${gitsby}" br create --help
	fAssert     "[df4f4] raw --help is gitsby's, not an option after raw" \
		bash -c "out=\"\$('${gitsby}' raw --help 2>/dev/null)\" && grep -q '^Syntax: gitsby raw <tool>' <<< \"\${out}\""
	fAssertOut  "[df4f5] help before a command asks about it"    '^Syntax: gitsby pr ok <number>$'    "${gitsby}" help pr ok
	fAssertFail "[dafr1] -v after a command is refused"    bash -c "cd '${cloneA}' && '${gitsby}' -q update -v"
	fAssertOut  "[dafr2] and says which option"            'Unexpected option'  bash -c "cd '${cloneA}' && '${gitsby}' -q update -v 2>&1"
	fAssert     "[dab76] -y alias accepted"            bash -c "cd '${cloneA}' && '${gitsby}' -y status"
	## Every run says which build produced it, so a bug report has that without being asked.
	## Not on the two paths that already print a version line, not under -q, and never on 'raw',
	## which hands its tool's stdout straight back to whatever is reading it.
	fAssertOut    "[dbshm] output names the build it came from"  '^gitsby v[0-9]' \
		bash -c "cd '${cloneA}' && '${gitsby}' -NoFetch status"
	fAssertNotOut "[dbshn] -q leaves it out"                     '^gitsby v[0-9]' \
		bash -c "cd '${cloneA}' && '${gitsby}' -q -NoFetch status"
	fAssertNotOut "[dbshp] 'raw' adds nothing to its tool's output"  '^gitsby v[0-9]' \
		bash -c "cd '${cloneA}' && '${gitsby}' raw git rev-parse --abbrev-ref HEAD 2>/dev/null"
	## Said once on the paths that were already saying it, rather than a banner above a copyright
	## line that repeats it.
	fAssert "[dbshq] --version names the build once"  \
		bash -c "[[ \"\$(cd '${cloneA}' && '${gitsby}' --version | grep -cE '^gitsby v[0-9]')\" == 1 ]]"
	## Scripts and installers read it back, so it is the version line and nothing else.
	fAssert "[df05h] --version is exactly 1 line"  \
		bash -c "[[ \"\$(cd '${cloneA}' && '${gitsby}' --version | wc -l | tr -d ' ')\" == 1 ]]"
	fAssert "[df05j] and -v, --ver and version give the same line"  \
		bash -c "cd '${cloneA}' && want=\"\$('${gitsby}' --version; echo .)\" && for w in -v --ver version; do [[ \"\$('${gitsby}' \"\${w}\"; echo .)\" == \"\${want}\" ]] || exit 1; done"
	fAssert "[dbshr] --help names the build once"     \
		bash -c "[[ \"\$(cd '${cloneA}' && '${gitsby}' --help | grep -cE '^gitsby v[0-9]')\" == 1 ]]"
	## --about and --donate are the two informational flags. Both answer outside a repo, and each
	## exists to hand over links, so the links are what get asserted.
	fAssertOut  "[dbsjp] --about names the project page"   'github\.com/yottacore/gitsby' \
		bash -c "cd '${work}' && '${gitsby}' --about"
	fAssertOut  "[dbsjq] --donate names the sponsor page"  'github\.com/sponsors/jim-collier' \
		bash -c "cd '${work}' && '${gitsby}' --donate"
	fAssertOut  "[ddc7n] --donate names the Ko-fi page"    'ko-fi\.com/jimcollier' \
		bash -c "cd '${work}' && '${gitsby}' --donate"
	fAssertOut  "[dbsjr] --donate names the build"         '^gitsby v[0-9]' \
		bash -c "cd '${work}' && '${gitsby}' --donate"
	fAssert     "[dbsjs] bare 'about' word works"          bash -c "cd '${work}' && '${gitsby}' about"
	fAssert     "[dbsjt] bare 'donate' word works"         bash -c "cd '${work}' && '${gitsby}' donate"
	fAssertOut  "[dbsjv] help lists both of them"          '--about.*--donate'  "${gitsby}" --help
	## Help lists all four on one line, and only --help worked past the first word.
	fAssertOut  "[dd80x] --version works after a command, as --help does"  '^gitsby v[0-9]' \
		bash -c "cd '${cloneA}' && '${gitsby}' br create infoflag --version"
	fAssert     "[df05k] and is the same 1 line there"  \
		bash -c "cd '${cloneA}' && [[ \"\$('${gitsby}' status --version; echo .)\" == \"\$('${gitsby}' --version; echo .)\" ]] && [[ \"\$('${gitsby}' status --version | wc -l | tr -d ' ')\" == 1 ]]"
	fAssert     "[dd80y] and the command does nothing"  bash -c "cd '${cloneA}' && ! git rev-parse --verify -q refs/heads/infoflag"
	fAssertOut  "[dd80z] and --about"   'github\.com/yottacore/gitsby'      bash -c "cd '${cloneA}' && '${gitsby}' status --about"
	fAssertOut  "[dd810] and --donate"  'github\.com/sponsors/jim-collier'  bash -c "cd '${cloneA}' && '${gitsby}' sync --donate"
	fAssertFail "[da8kz] no args exits nonzero"        "${gitsby}"
	fAssertFail "[da8m0] unknown command rejected"     bash -c "cd '${cloneA}' && '${gitsby}' -q frobnicate"
	fAssertFail "[da8m1] unknown option rejected"      bash -c "cd '${cloneA}' && '${gitsby}' -q status --bogus"
	fAssertOut  "[dafrh] --public with --private refused"  'mutually exclusive'  bash -c "cd '${cloneA}' && '${gitsby}' -q --public --private repo create me/x 2>&1"
	fAssertFail "[da8m2] outside a repo rejected"      bash -c "cd '${work}' && '${gitsby}' -q status"
	## Read-only commands used to ignore trailing arguments while everything else rejected them,
	## which makes a typo look like it did what you meant.
	fAssertFail "[dafv7] status with a trailing argument rejected"   bash -c "cd '${cloneA}' && '${gitsby}' -q status extra"
	fAssertFail "[dafv8] br list with a trailing argument rejected"  bash -c "cd '${cloneA}' && '${gitsby}' -q br list extra"
	fAssertOut  "[dafv9] and says what takes no arguments"  'takes no arguments'  bash -c "cd '${cloneA}' && '${gitsby}' -q status extra 2>&1"
	## An option or positional typo is a usage error, not a crash - no internal stack dump.
	fAssertNotOut "[dafva] option typo prints no call stack"  'panic:|goroutine [0-9]+ \['  bash -c "cd '${cloneA}' && '${gitsby}' -q status --bogus 2>&1"

	## Grouped-noun grammar: spelled-out nouns, hidden verb aliases, and refusals
	fAssert     "[dadv9] 'branch' spells out 'br'"        bash -c "cd '${cloneA}' && '${gitsby}' -q branch list"
	fAssert     "[dadva] 'br new' aliases 'br create'"    bash -c "cd '${cloneA}' && '${gitsby}' -q br new grammar1 && git -C '${cloneA}' branch --show-current | grep -qx grammar1"
	fAssert     "[dadvb] 'br go' aliases 'br switch'"     bash -c "cd '${cloneA}' && '${gitsby}' -q br go main && git -C '${cloneA}' branch --show-current | grep -qx main"
	## Both stay off the help, so it teaches one verb per noun.
	fAssert     "[deyw6] and the help names neither"       bash -c "cd '${cloneA}' && out=\"\$('${gitsby}' --help 2>&1)\" && grep -qF 'br create' <<< \"\${out}\" && ! grep -qE 'br (new|go)( |\$)' <<< \"\${out}\""
	fAssertFail "[dadvc] unknown br subcommand rejected"   bash -c "cd '${cloneA}' && '${gitsby}' -q br frobnicate"
	fAssertFail "[dadvd] unknown repo subcommand rejected" bash -c "cd '${cloneA}' && '${gitsby}' -q repo frobnicate"
	fAssertFail "[dadve] bare 'repo' rejected"             bash -c "cd '${cloneA}' && '${gitsby}' -q repo"
	fAssertFail "[dadvf] internal token not typeable"      bash -c "cd '${cloneA}' && '${gitsby}' -q br-create nope"
	fAssertFail "[dadvg] extra positional rejected"        bash -c "cd '${cloneA}' && '${gitsby}' -q br switch main extra"
	( cd "${cloneA}" && git branch -D grammar1 >/dev/null 2>&1; git push --quiet origin --delete grammar1 2>/dev/null || true )

	## Read-only commands
	fAssert "[da8m3] status runs"  bash -c "cd '${cloneA}' && '${gitsby}' -q status"
	fAssert "[da8m4] br list runs"  bash -c "cd '${cloneA}' && '${gitsby}' -q br list"
	fAssertFail "[dadvh] dropped v1 alias 'list' rejected"  bash -c "cd '${cloneA}' && '${gitsby}' -q list"

	## Pre-flight display: who we act as, and a compact list of what changes
	fAssertOut "[da9tz] status names the commit author"  'Author \.+:'            bash -c "cd '${cloneA}' && '${gitsby}' -q status"
	## One label for one thing: status called the current directory "Directory" while 'account
	## list' called it "Here", and both print it from the same tool a few lines apart.
	fAssertOut "[dbjhm] status names the current directory"  '^Current dir \.+: '  bash -c "cd '${cloneA}' && '${gitsby}' -q status"
	fAssertOut "[dbjhn] and whoami uses the same label"      '^Current dir \.+: '  bash -c "cd '${cloneA}' && '${gitsby}' -q -NoFetch whoami"
	fAssertOut "[da9v0] clean worktree says so"          '\(working tree clean\)' bash -c "cd '${cloneA}' && '${gitsby}' -q status"
	( cd "${cloneA}" && echo probe > probe.txt )
	fAssertOut "[da9v1] changed file listed"             '\?\? probe\.txt'        bash -c "cd '${cloneA}' && '${gitsby}' -q status"
	## A long change list is capped rather than scrolling the rest of the display away.
	local many="${work}/$1-manyfiles" manyN
	git init --quiet -b main "${many}"
	for ((manyN = 1; manyN <= 30; manyN++)); do echo "${manyN}" > "${many}/f${manyN}.txt"; done
	fAssertOut "[dd5bw] a long change list ends in a count of the rest"  '^    \.\.\. and 5 more$'  bash -c "cd '${many}' && '${gitsby}' -q status"
	fAssert    "[dd5bx] and shows no more than 25 of them" \
		bash -c "cd '${many}' && [[ \"\$('${gitsby}' -q status 2>&1 | grep -cE '^    \?\? f[0-9]+\.txt$')\" == 25 ]]"
	fAssertOut "[da9v2] mutating command previews first" 'Going to do'            bash -c "cd '${cloneA}' && '${gitsby}' -q update 'probe'"
	( cd "${cloneA}" && git reset --quiet --hard HEAD~1 )

	## update: commits everything and pulls; idempotent when clean. There is no bare
	## 'commit' or 'pull' any more - both would leave you in a state gitsby exists to avoid.
	( cd "${cloneA}" && echo two > file2.txt )
	fAssert "[da8m5] update commits new file"         bash -c "cd '${cloneA}' && '${gitsby}' -q update 'add file2'"
	fAssert "[da9vs] worktree clean after update"     bash -c "cd '${cloneA}' && [[ -z \"\$(git status --porcelain)\" ]]"
	fAssert "[da8m6] update message recorded"         bash -c "cd '${cloneA}' && git log -1 --format=%s | grep -qx 'add file2'"
	fAssert "[da8m7] update again (nothing to do) ok" bash -c "cd '${cloneA}' && '${gitsby}' -q update 'noop'"
	## sync takes its message positionally like update, and nothing checked that it gets through - the
	## message could quietly be replaced by the auto-generated timestamp with the suite still green.
	( cd "${cloneA}" && echo s > s.txt )
	fAssert "[dafrt] sync records the message it was given"  bash -c "cd '${cloneA}' && '${gitsby}' -q --direct sync 'synced by name' && git log -1 --format=%s | grep -qx 'synced by name'"
	fAssertFail "[dadvv] dropped 'commit' command rejected"  bash -c "cd '${cloneA}' && '${gitsby}' -q commit 'no such command'"
	## 'pull' went away in v2 because it let you skip the commit. The compiled build takes the
	## word again as a spelling of the command that pulls AND commits, which structurally can't.
	( cd "${cloneA}" && echo alias > alias.txt )
	fAssertFail "[da8sy] dropped v1 alias 'scommit' rejected"  bash -c "cd '${cloneA}' && '${gitsby}' -q scommit 'via alias'"
	( cd "${cloneA}" && echo upd > upd.txt )
	fAssert "[da9vt] update sweeps in leftover work"  bash -c "cd '${cloneA}' && '${gitsby}' -q update 'add upd'"
	fAssertFail "[dadvj] dropped v1 alias 'saveup' rejected"  bash -c "cd '${cloneA}' && '${gitsby}' -q saveup"
	local v1Alias
	for v1Alias in scompul spull spush mkbranch chbranch mtm newbr gobr listbr; do
		fAssert "[dd5by] dropped alias '${v1Alias}' rejected as an unknown command" \
			bash -c "cd '${cloneA}' && out=\"\$('${gitsby}' -q ${v1Alias} 2>&1)\"; [[ \$? != 0 ]] && grep -qF \"Unknown command '${v1Alias}'\" <<< \"\${out}\""
	done

	## sync on main is your own work going straight to it. Warned, refused under -q, and
	## --direct says it's meant.
	fAssert     "[ddj6q] sync -q on main refuses, naming --direct" \
		bash -c "cd '${cloneA}' && out=\"\$('${gitsby}' -q sync 'push file2' 2>&1)\"; [[ \$? != 0 ]] && grep -qF 'Re-run with --direct' <<< \"\${out}\""
	fAssert     "[ddj6r] and pushed nothing"  bash -c "cd '${cloneA}' && [[ \"\$(git ls-remote origin refs/heads/main | cut -f1)\" != \"\$(git rev-parse main)\" ]]"
	if ((hasPty)); then
		fAssertOut  "[ddj6s] asked in person, it warns above the prompt" "WARNING: This pushes your work straight to 'main'\\. But the recommended workflow" \
			fAnswerPrompt n "cd '${cloneA}' && '${gitsby}' sync 'push file2'"
	else
		fSkipBlock "the warning above the prompt (no pty)"
	fi
	fAssertOut  "[ddj6t] help lists --direct"  '^  --direct \.+: Let sync or br switch push straight to' "${gitsby}" --help
	## sync: publishes; remote matches local
	fAssert "[da8m8] sync runs"            bash -c "cd '${cloneA}' && '${gitsby}' -q --direct sync 'push file2'"
	fAssert "[da8m9] remote main matches"  bash -c "cd '${cloneA}' && [[ \"\$(git rev-parse main)\" == \"\$(git rev-parse origin/main)\" ]]"
	fAssert "[ddj6v] with nothing left to send, sync on main runs without --direct" bash -c "cd '${cloneA}' && '${gitsby}' -q sync 'noop'"
	## br switch parks before it moves, and from main that park push is the same push sync
	## makes, so it gets the same warning and the same -q refusal. A merge doesn't count.
	local directO="${work}/$1-directo.git" directA="${work}/$1-directa"
	git init --quiet --bare -b main "${directO}"
	git clone --quiet "${directO}" "${directA}" 2>/dev/null
	( cd "${directA}" && echo one > f.txt && git add --all && git commit --quiet -m "initial" && git push --quiet -u origin main && git branch --quiet side && echo two > g.txt && git add --all && git commit --quiet -m "on main" )
	fAssert "[dffyd] br switch -q from main with a commit to send refuses, naming --direct" \
		bash -c "cd '${directA}' && out=\"\$('${gitsby}' -q br switch side 2>&1)\"; [[ \$? != 0 ]] && grep -qF 'Re-run with --direct' <<< \"\${out}\""
	fAssert "[dffye] and pushed nothing, and stayed on main" \
		bash -c "cd '${directA}' && [[ \"\$(git -C '${directO}' rev-parse main)\" != \"\$(git rev-parse main)\" ]] && [[ \"\$(git branch --show-current)\" == main ]]"
	if ((hasPty)); then
		fAssertOut "[dffyf] asked in person, br switch warns above the prompt" "WARNING: This pushes your work straight to 'main'\\." \
			fAnswerPrompt n "cd '${directA}' && '${gitsby}' br switch side"
	else
		fSkipBlock "the br switch warning above the prompt (no pty)"
	fi
	fAssert "[dffyg] --direct br switch sends it and moves" \
		bash -c "cd '${directA}' && '${gitsby}' -q --direct br switch side && [[ \"\$(git -C '${directO}' rev-parse main)\" == \"\$(git rev-parse main)\" ]] && [[ \"\$(git branch --show-current)\" == side ]]"
	( cd "${directA}" && echo three > h.txt && git add --all && git commit --quiet -m "on side" && git checkout --quiet main && git merge --quiet --no-ff side -m "merge side" )
	fAssert "[dffyh] a merge on main needs no --direct for br switch to send it" \
		bash -c "cd '${directA}' && '${gitsby}' -q br switch side && [[ \"\$(git -C '${directO}' rev-parse main)\" == \"\$(git rev-parse main)\" ]]"
	## The dirty refusal already asked status about main's tree, so the direct-push check
	## doesn't ask again.
	( cd "${directA}" && git checkout --quiet main )
	fAssert "[dfr3z] br switch off a clean main reads the tree's status once" \
		bash -c "cd '${directA}' && GIT_TRACE='${work}/$1-direct.trace' '${gitsby}' -q --no-fetch br switch side && [[ \"\$(git branch --show-current)\" == side ]] && [[ \"\$(grep -c ' status --porcelain=v2' '${work}/$1-direct.trace')\" == 1 ]]"
	## A branch deleted on origin after its pull request merged still has its upstream set, and
	## git reads that as none once the fetch prunes it. sync and br switch's park push would put
	## it back as a first publish, so they warn above the prompt, and -q refuses.
	local goneO="${work}/$1-goneo.git" goneA="${work}/$1-gonea"
	git init --quiet --bare -b main "${goneO}"
	git clone --quiet "${goneO}" "${goneA}" 2>/dev/null
	( cd "${goneA}" && echo one > f.txt && git add --all && git commit --quiet -m "initial" && git push --quiet -u origin main && git checkout --quiet -b feat && echo two > g.txt && git add --all && git commit --quiet -m "on feat" && git push --quiet -u origin feat && git -C "${goneO}" branch --quiet -D feat && echo three > h.txt )
	fAssert "[dfgxn] sync -q on a branch deleted on origin refuses, naming the way to publish it again" \
		bash -c "cd '${goneA}' && out=\"\$('${gitsby}' -q sync 'more' 2>&1)\"; [[ \$? != 0 ]] && grep -qF \"'origin/feat' is gone\" <<< \"\${out}\" && grep -qF \"'git switch main'\" <<< \"\${out}\" && grep -qF 'git branch --unset-upstream' <<< \"\${out}\""
	fAssert "[dfgxp] and br switch -q too, staying put, with nothing pushed or committed" \
		bash -c "cd '${goneA}' && ! '${gitsby}' -q br switch main >/dev/null 2>&1 && [[ \"\$(git branch --show-current)\" == feat ]] && [[ -z \"\$(git ls-remote '${goneO}' refs/heads/feat)\" ]] && [[ -n \"\$(git status --porcelain)\" ]]"
	## Every other park push but br merge's and pr create's puts it back the same way.
	fGoneKept(){ ( cd "${goneA}" || exit 1; [[ "$(git branch --show-current)" == feat && -z "$(git ls-remote "${goneO}" refs/heads/feat)" && -n "$(git status --porcelain)" && -z "$(git tag --list)" ]] ) ;}
	fGoneRefused(){ local out=""; out="$(cd "${goneA}" && "${gitsby}" -q "$@" 2>&1)" && return 1; grep -qF "'origin/feat' is gone" <<< "${out}" && grep -qF "'git switch main'" <<< "${out}" && grep -qF 'git branch --unset-upstream' <<< "${out}" && fGoneKept ;}
	fAssert "[dfh6x] br create -q refuses it too, naming the switch to main, with nothing pushed"  fGoneRefused br create next
	fAssert "[dfh6y] and so does br hotfix -q"  fGoneRefused br hotfix fix1
	fAssert "[dfh6z] and release -q"  fGoneRefused release 9.9.9
	if ((hasPty)); then
		fAssertOut "[dfgxq] asked in person, sync warns above the prompt" "WARNING: 'origin/feat' is gone, most often because its pull request merged" \
			fAnswerPrompt n "cd '${goneA}' && '${gitsby}' sync 'more'"
		fAssertOut "[dfh70] and so does br create" "WARNING: 'origin/feat' is gone, most often because its pull request merged" \
			fAnswerPrompt n "cd '${goneA}' && '${gitsby}' br create next"
	else
		fSkipBlock "the gone-branch warning above the prompt (no pty)"
	fi
	fAssertOut "[dfgxr] status names the gone upstream" "^Current branch: main :: feat \\(origin/feat gone\\)" \
		bash -c "cd '${goneA}' && '${gitsby}' status"
	fAssertOut "[dfgxs] pullcom says it's gone rather than never pushed" "'origin/feat' is gone; nothing to pull\\." \
		bash -c "cd '${goneA}' && '${gitsby}' -q pullcom 'more'"
	fAssert "[dfgxt] after 'git branch --unset-upstream', sync -q publishes it as new" \
		bash -c "cd '${goneA}' && git branch --unset-upstream && '${gitsby}' -q sync >/dev/null 2>&1 && [[ \"\$(git ls-remote '${goneO}' refs/heads/feat | cut -f1)\" == \"\$(git rev-parse feat)\" ]]"
	## The way off main that the refusal names has to work for what is there. br create takes a
	## dirty tree along but leaves commits on main, where the next sync refuses again.
	local offO="${work}/$1-wayoffo.git" offA="${work}/$1-wayoffa" offFix=""
	git init --quiet --bare -b main "${offO}"
	git clone --quiet "${offO}" "${offA}" 2>/dev/null
	( cd "${offA}" && echo one > f.txt && git add --all && git commit --quiet -m "initial" && git push --quiet -u origin main && git push --quiet origin main:dev && echo two > g.txt && git add --all && git commit --quiet -m "on main" )
	( cd "${offA}" && "${gitsby}" -q sync ) > "${work}/$1-wayoff1.out" 2>&1 || true
	fAssert "[dfg2y] sync -q on main with a commit names a way off that takes commits" \
		bash -c "grep -qF \"'git checkout -b <branch-name>', then 'git branch -f main origin/main'\" '${work}/$1-wayoff1.out' && ! grep -qF 'br create' '${work}/$1-wayoff1.out'"
	fAssert "[dfg2z] and so does br switch -q" \
		bash -c "cd '${offA}' && out=\"\$('${gitsby}' -q br switch dev 2>&1)\"; [[ \$? != 0 ]] && grep -qF \"then 'git branch -f main origin/main'\" <<< \"\${out}\""
	## Run as the refusal gives it, with a name put in, and main is level with origin after.
	offFix="$(grep -oE "'git checkout -b <branch-name>', then 'git branch -f [^']+'" "${work}/$1-wayoff1.out" | sed -e "s/<branch-name>/moved/" -e "s/', then '/ \&\& /" -e "s/^'//" -e "s/'\$//")" || true
	fAssert "[dfg30] following it moves the commit off main, and sync from main then runs" \
		bash -c "cd '${offA}' && [[ -n \"${offFix}\" ]] && eval \"${offFix}\" && [[ \"\$(git rev-parse main)\" == \"\$(git rev-parse origin/main)\" ]] && git log -1 --format=%s moved | grep -qx 'on main' && '${gitsby}' -q br switch main && '${gitsby}' -q sync && [[ \"\$(git -C '${offO}' rev-parse main)\" != \"\$(git rev-parse moved)\" ]] && [[ \"\$(git -C '${offO}' rev-parse moved)\" == \"\$(git rev-parse moved)\" ]]"
	( cd "${offA}" && echo three > h.txt )
	fAssert "[dfg31] a dirty tree alone on main still gets br create, which takes it along" \
		bash -c "cd '${offA}' && out=\"\$('${gitsby}' -q sync 2>&1)\"; [[ \$? != 0 ]] && grep -qF \"move the work to a branch with '${APP_NAME} br create <branch-name>'.\" <<< \"\${out}\" && '${gitsby}' -q br create carried && [[ -f h.txt ]] && [[ \"\$(git branch --show-current)\" == carried ]] && [[ \"\$(git rev-parse main)\" == \"\$(git rev-parse origin/main)\" ]]"
	if ((hasPty)); then
		( cd "${offA}" && git checkout --quiet main && echo four > i.txt && git add --all && git commit --quiet -m "on main again" )
		fAssertOut "[dfg32] asked in person, the warning names the same way off for a commit" "answer n and run 'git checkout -b <branch-name>', then 'git branch -f main origin/main'\\." \
			fAnswerPrompt n "cd '${offA}' && '${gitsby}' sync"
	else
		fSkipBlock "the way off in the warning above the prompt (no pty)"
	fi
	## br create's name is vetted before anything runs. check-ref-format --branch takes @{-1} as
	## the previous branch and answers with its name, which is taken.
	local prevO="${work}/$1-prevo.git" prevA="${work}/$1-preva"
	git init --quiet --bare -b main "${prevO}"
	git clone --quiet "${prevO}" "${prevA}" 2>/dev/null
	( cd "${prevA}" && echo one > f.txt && git add --all && git commit --quiet -m "initial" && git push --quiet -u origin main && git push --quiet origin main:dev && git checkout --quiet -b one && git checkout --quiet -b two && echo wip > w.txt )
	fAssert "[dfg35] br create '@{-1}' is refused as a branch name" \
		bash -c "cd '${prevA}' && out=\"\$('${gitsby}' -q br create '@{-1}' 2>&1)\"; [[ \$? != 0 ]] && grep -qF \"'@{-1}' is not a valid branch name.\" <<< \"\${out}\""
	fAssert "[dfg36] before anything ran" \
		bash -c "cd '${prevA}' && [[ \"\$(git branch --show-current)\" == two ]] && [[ \"\$(git status --porcelain)\" == '?? w.txt' ]] && ! git -C '${prevO}' show-ref --verify --quiet refs/heads/two"
	fAssert "[dfg37] and so is a name that only starts with it" \
		bash -c "cd '${prevA}' && out=\"\$('${gitsby}' -q br create '@{-1}/x' 2>&1)\"; [[ \$? != 0 ]] && grep -qF 'is not a valid branch name.' <<< \"\${out}\" && [[ \"\$(git branch --show-current)\" == two ]] && ! git -C '${prevO}' show-ref --verify --quiet refs/heads/two"

	## remote moved ahead + local dirty -> update commits the local work, then fast-forwards
	(
		cd "${cloneB}"
		git pull --quiet --ff-only
		echo bee > fileB.txt
		git add --all; git commit --quiet -m "from B"
		git push --quiet
	)
	( cd "${cloneA}" && echo dirty >> file1.txt )
	fAssertOut "[da9v3] behind count on the branch line"  'behind 1'   bash -c "cd '${cloneA}' && '${gitsby}' -q status"
	fAssertOut "[da9v4] incoming changes previewed"       'Incoming'   bash -c "cd '${cloneA}' && '${gitsby}' -q status"
	fAssertOut "[da9v5] incoming file named"              'fileB\.txt' bash -c "cd '${cloneA}' && '${gitsby}' -q status"
	## git's name-status fields are split by tabs, which printed as an escape between status and name.
	fAssertOut "[dfhj0] incoming line is the status, spaces, then the name" '^ +[AM] +fileB\.txt$' bash -c "cd '${cloneA}' && '${gitsby}' -q status"
	fAssertNotOut "[dfhj1] and no tab escape in it"        'TAB'        bash -c "cd '${cloneA}' && '${gitsby}' -q status"
	local renO="${work}/$1-reno.git" renA="${work}/$1-rena" renB="${work}/$1-renb"
	git init --quiet --bare -b main "${renO}"
	git clone --quiet "${renO}" "${renA}" 2>/dev/null
	( cd "${renA}" && printf 'one\ntwo\nthree\n' > 'old name.txt' && git add --all && git commit --quiet -m "initial" && git push --quiet -u origin main )
	git clone --quiet "${renO}" "${renB}" 2>/dev/null
	( cd "${renB}" && git mv 'old name.txt' 'new name.txt' && git commit --quiet -m "rename" && git push --quiet )
	( cd "${renA}" && git fetch --quiet )
	fAssertOut "[dfhj2] an incoming rename reads old -> new" '^ +R100 +old name\.txt -> new name\.txt$' bash -c "cd '${renA}' && '${gitsby}' -q --no-fetch status"
	## The list diffed HEAD against the upstream's tree, so a commit of our own showed as a delete.
	( cd "${renA}" && echo mine > mine.txt && git add mine.txt && git commit --quiet -m "mine" )
	fAssert "[dfhj9] ahead and behind, Incoming lists only the upstream's changes" \
		bash -c "cd '${renA}' && out=\"\$('${gitsby}' -q --no-fetch status 2>&1)\"; grep -qF 'ahead 1, behind 1' <<< \"\${out}\" && grep -qE '^ +R100 +old name\\.txt -> new name\\.txt\$' <<< \"\${out}\" && ! grep -qF 'mine.txt' <<< \"\${out}\""
	fAssert "[da8ma] update with dirty tree + remote ahead"  bash -c "cd '${cloneA}' && '${gitsby}' -q update 'local edit'"
	fAssert "[da8mb] remote commit arrived"                  bash -c "cd '${cloneA}' && [[ -f fileB.txt ]]"
	fAssert "[da8mc] local edit survived, committed"         bash -c "cd '${cloneA}' && grep -q dirty file1.txt && [[ -z \"\$(git status --porcelain)\" ]]"
	fAssert "[dadvw] and it sits on top of the remote work"  bash -c "cd '${cloneA}' && git merge-base --is-ancestor origin/main HEAD"
	fAssert "[da8md] nothing stranded in the stash"          bash -c "cd '${cloneA}' && [[ -z \"\$(git stash list)\" ]]"

	## br create: branches off default, publishes with upstream; dirty work on the
	## protected base is carried to the new branch, never committed to the base
	## update now commits, so main sits ahead of origin here; pin its sha instead of
	## comparing to origin, and assert the WIP never reached it.
	( cd "${cloneA}" && echo dirty2 >> file1.txt && git rev-parse main > "${work}/$1-mainsha" )
	fAssert "[da8me] br create feat"             bash -c "cd '${cloneA}' && '${gitsby}' -q br create feat"
	fAssert "[da8mf] now on feat"            bash -c "cd '${cloneA}' && [[ \"\$(git branch --show-current)\" == feat ]]"
	fAssert "[da8mg] feat has upstream"      bash -c "cd '${cloneA}' && git rev-parse --abbrev-ref 'feat@{u}' >/dev/null"
	fAssert "[da8mh] dirty edit carried uncommitted"  bash -c "cd '${cloneA}' && grep -q dirty2 file1.txt && ! git diff --quiet"
	fAssert "[dab64] no WIP commit on main"  bash -c "cd '${cloneA}' && [[ \"\$(git rev-parse main)\" == \"\$(cat '${work}/$1-mainsha')\" ]] && ! git show main:file1.txt | grep -q dirty2"
	( cd "${cloneA}" && git add --all && git commit --quiet -m "carried" )
	fAssertFail "[da8mj] br create existing name rejected"  bash -c "cd '${cloneA}' && '${gitsby}' -q br create feat"
	fAssertFail "[da8mk] br create bad name rejected"       bash -c "cd '${cloneA}' && '${gitsby}' -q br create 'bad name'"
	fAssertFail "[da8mm] br create no name rejected"        bash -c "cd '${cloneA}' && '${gitsby}' -q br create"
	fAssertNotOut "[dab77] bad branch arg dies before the preview"  'Going to do'  bash -c "cd '${cloneA}' && '${gitsby}' -q br create 'bad name'"

	## gobr: switch back and forth; bogus target rejected
	fAssert "[da8mn] br switch (default: main)"  bash -c "cd '${cloneA}' && '${gitsby}' -q br switch"
	fAssert "[da8mp] now on main"           bash -c "cd '${cloneA}' && [[ \"\$(git branch --show-current)\" == main ]]"
	## main still holds update's 'local edit', which the switch's park push sends, so it says
	## that's meant.
	fAssert "[da8mq] br switch feat"             bash -c "cd '${cloneA}' && '${gitsby}' -q --direct br switch feat"
	fAssert "[da8mr] back on feat"          bash -c "cd '${cloneA}' && [[ \"\$(git branch --show-current)\" == feat ]]"
	fAssertFail "[da8ms] br switch nonexistent rejected"  bash -c "cd '${cloneA}' && '${gitsby}' -q br switch nosuch"

	## gobr refuses to auto-commit WIP sitting on a protected branch, before showing a plan
	( cd "${cloneA}" && git checkout --quiet main && echo wip >> file2.txt )
	fAssertFail   "[dab65] br switch from dirty main refuses"           bash -c "cd '${cloneA}' && '${gitsby}' -q br switch feat"
	fAssertNotOut "[dacva] and dies before the preview"  'Going to do'  bash -c "cd '${cloneA}' && '${gitsby}' -q br switch feat"
	## The way out it offers has to be a command that still exists (it named the dropped 'commit')
	fAssertOut    "[dadwf] and points at a real command"  'deliberately \(.*(update|pullcom)\) first'  bash -c "cd '${cloneA}' && '${gitsby}' -q br switch feat"
	fAssert "[dab66] wip left uncommitted on main"      bash -c "cd '${cloneA}' && ! git diff --quiet && [[ \"\$(git rev-parse main)\" == \"\$(git rev-parse origin/main)\" ]]"
	## newbr carries that same tree instead, so its plan must not promise a commit on main
	fAssertNotPlan "[dacvb] br create from main previews no commit"  'git add --all'  bash -c "cd '${cloneA}' && '${gitsby}' -q br create wipcarry"
	fAssert "[dacvc] wip carried to the new branch"  bash -c "cd '${cloneA}' && [[ \"\$(git branch --show-current)\" == wipcarry ]] && ! git diff --quiet"
	( cd "${cloneA}" && git checkout --quiet -- file2.txt && git checkout --quiet feat
	  git branch --quiet -D wipcarry && git push --quiet origin --delete wipcarry )

	## land: merge feat into main --no-ff, then delete it local + remote
	( cd "${cloneA}" && echo feat > feat.txt )
	fAssert "[da8mt] br land merges feat into main"  bash -c "cd '${cloneA}' && '${gitsby}' -q br land 'merge feat work'"
	fAssert "[da8mv] now on main after land"      bash -c "cd '${cloneA}' && [[ \"\$(git branch --show-current)\" == main ]]"
	fAssert "[da8mw] merge commit is --no-ff"     bash -c "cd '${cloneA}' && git log -1 --merges --format=%s | grep -qx 'merge feat work'"
	fAssert "[da8mx] feat deleted locally"        bash -c "cd '${cloneA}' && ! git show-ref --verify --quiet refs/heads/feat"
	fAssert "[da8my] feat deleted on origin"      bash -c "cd '${origin}' && ! git show-ref --verify --quiet refs/heads/feat"
	fAssert "[da8mz] main pushed after land"      bash -c "cd '${cloneA}' && [[ \"\$(git rev-parse main)\" == \"\$(git rev-parse origin/main)\" ]]"
	fAssertFail "[da8n0] br land from main rejected" bash -c "cd '${cloneA}' && '${gitsby}' -q br land"

	## dev-aware targeting: with a dev branch, newbr bases off dev and land merges to dev
	( cd "${cloneA}" && git checkout --quiet -b dev && git push --quiet -u origin dev )
	fAssert "[da8sz] br create feat2 bases off dev"   bash -c "cd '${cloneA}' && '${gitsby}' -q br create feat2 && [[ \"\$(git merge-base feat2 dev)\" == \"\$(git rev-parse dev)\" ]]"
	( cd "${cloneA}" && echo feat2 > feat2.txt )
	fAssert "[da8t0] br land merges feat2 into dev"  bash -c "cd '${cloneA}' && '${gitsby}' -q br land 'merge feat2 work'"
	fAssert "[da8t1] now on dev after land"       bash -c "cd '${cloneA}' && [[ \"\$(git branch --show-current)\" == dev ]]"
	fAssert "[da8n1] feat2 merged into dev not main"  bash -c "cd '${cloneA}' && [[ -f feat2.txt ]] && ! git ls-tree --name-only main | grep -qx feat2.txt"
	fAssert "[da8t2] br switch with no arg goes to dev"  bash -c "cd '${cloneA}' && '${gitsby}' -q br switch main && '${gitsby}' -q br switch && [[ \"\$(git branch --show-current)\" == dev ]]"
	fAssertFail "[da8t3] br land from dev rejected"    bash -c "cd '${cloneA}' && '${gitsby}' -q br land"
	fAssertFail "[da8t4] br land from main rejected (dev repo)"  bash -c "cd '${cloneA}' && '${gitsby}' -q br switch main && '${gitsby}' -q br land; rc=\$?; git checkout --quiet dev; exit \$rc"
	## br land ends in a branch delete, so a protected branch must be refused before the plan is
	## shown - not after the user has confirmed 'git branch -d main'.
	fAssertNotOut "[dafrj] and refuses before showing a plan that deletes it"  'Going to do'  bash -c "cd '${cloneA}' && '${gitsby}' -q br switch main >/dev/null && '${gitsby}' -q br land 2>&1; git checkout --quiet dev"

	## release: merge dev into main, tag, push; then auto-bump patch on the next one
	fAssert "[da8t5] release 1.2.3 runs"        bash -c "cd '${cloneA}' && '${gitsby}' -q release v1.2.3"
	fAssert "[da8t6] tag v1.2.3 on main"        bash -c "cd '${cloneA}' && [[ \"\$(git rev-parse v1.2.3^{commit})\" == \"\$(git rev-parse main)\" ]]"
	fAssert "[da8t7] release merged dev to main"  bash -c "cd '${cloneA}' && git ls-tree --name-only main | grep -qx feat2.txt"
	fAssert "[da8t8] main pushed with tag"      bash -c "cd '${cloneA}' && [[ \"\$(git rev-parse main)\" == \"\$(git rev-parse origin/main)\" ]] && git ls-remote --tags origin | grep -q 'refs/tags/v1.2.3'"
	fAssert "[da8t9] back on dev after release"  bash -c "cd '${cloneA}' && [[ \"\$(git branch --show-current)\" == dev ]]"
	fAssert "[da9vv] dev fast-forwarded to the release"  bash -c "cd '${cloneA}' && [[ \"\$(git rev-parse dev)\" == \"\$(git rev-parse main)\" ]]"
	fAssert "[da9vw] dev pushed after release"           bash -c "cd '${cloneA}' && [[ \"\$(git rev-parse dev)\" == \"\$(git rev-parse origin/dev)\" ]]"
	fAssertFail   "[da8ta] release same version rejected"  bash -c "cd '${cloneA}' && '${gitsby}' -q release 1.2.3"
	fAssertNotOut "[dacvd] duplicate tag dies before the preview"  'Going to do'  bash -c "cd '${cloneA}' && '${gitsby}' -q release 1.2.3"
	fAssertFail "[da8tb] release bad version rejected"   bash -c "cd '${cloneA}' && '${gitsby}' -q release bogus"
	( cd "${cloneA}" && echo more > more.txt )
	fAssert "[da8tc] release with no version bumps patch"  bash -c "cd '${cloneA}' && '${gitsby}' -q release && git rev-parse -q --verify refs/tags/v1.2.4 >/dev/null"

	## A candidate's own version is what comes next, and once it's cut the bump resumes from it
	( cd "${cloneA}" && git tag -a v1.3.0-rc1 -m rc1 && echo cand > cand.txt )
	fAssert "[dacyk] release after a candidate takes the candidate's version"  bash -c "cd '${cloneA}' && '${gitsby}' -q release && git rev-parse -q --verify refs/tags/v1.3.0 >/dev/null"
	fAssert "[dacym] it did not skip past to a later patch"                    bash -c "cd '${cloneA}' && ! git rev-parse -q --verify refs/tags/v1.3.1 >/dev/null"
	( cd "${cloneA}" && echo post > post.txt )
	fAssert "[dacyn] the next release bumps off the full version, not the candidate"  bash -c "cd '${cloneA}' && '${gitsby}' -q release && git rev-parse -q --verify refs/tags/v1.3.1 >/dev/null"

	## An invented version with nothing to release is a tag for no release, and re-running after
	## a failed push would cut a second one on the same commit, stranding the first forever.
	fAssert     "[dafrk] bare release stands down when there is nothing new"  bash -c "cd '${cloneA}' && '${gitsby}' -q release"
	fAssertOut  "[dafrm] and says so"  'Nothing new to release since v1\.3\.1'  bash -c "cd '${cloneA}' && '${gitsby}' -q release 2>&1"
	fAssertOut  "[dafrn] and names the tag to push if it never reached origin"  '^    git push origin tag v1\.3\.1$'  bash -c "cd '${cloneA}' && '${gitsby}' -q release 2>&1"
	fAssert     "[dafrp] and cut no tag doing so"  bash -c "cd '${cloneA}' && ! git rev-parse -q --verify refs/tags/v1.3.2 >/dev/null"
	## A version you typed is deliberate, so it still works on an already-released commit.
	fAssert     "[dafrq] an explicit version still releases the same commit"  bash -c "cd '${cloneA}' && '${gitsby}' -q release v1.4.0 && git rev-parse -q --verify refs/tags/v1.4.0 >/dev/null"

	## A refused push of main leaves the release merged and tagged here only. The next run
	## finishes it, rather than tagging the same commit again and pushing only the new tag.
	cat > "${origin}/hooks/pre-receive.off" <<-'EOF'
		#!/bin/sh
		while read -r old new ref; do
			[ "${ref}" = refs/heads/main ] && { echo "main is protected" >&2; exit 1; }
		done
		exit 0
	EOF
	chmod +x "${origin}/hooks/pre-receive.off"
	( cd "${cloneA}" && echo hooked > hooked.txt && mv "${origin}/hooks/pre-receive.off" "${origin}/hooks/pre-receive" )
	fAssertFail "[df519] a release whose push of main is refused fails"  bash -c "cd '${cloneA}' && '${gitsby}' -q release"
	mv "${origin}/hooks/pre-receive" "${origin}/hooks/pre-receive.off"
	fAssert     "[df51a] the next bare release pushes main and that release's tag"  bash -c "cd '${cloneA}' && '${gitsby}' -q release && [[ \"\$(git rev-parse main)\" == \"\$(git rev-parse origin/main)\" ]] && git ls-remote --exit-code --tags origin refs/tags/v1.4.1 >/dev/null"
	fAssert     "[df51b] and cuts no second tag on the same commit"  bash -c "cd '${cloneA}' && ! git rev-parse -q --verify refs/tags/v1.4.2 >/dev/null && ! git ls-remote --exit-code --tags origin refs/tags/v1.4.2 >/dev/null"
	fAssert     "[df51c] and fast-forwards dev and pushes it"  bash -c "cd '${cloneA}' && [[ \"\$(git rev-parse dev)\" == \"\$(git rev-parse main)\" && \"\$(git rev-parse dev)\" == \"\$(git rev-parse origin/dev)\" ]]"
	( cd "${cloneA}" && git checkout --quiet dev && echo hooked2 > hooked2.txt && mv "${origin}/hooks/pre-receive.off" "${origin}/hooks/pre-receive" )
	fAssertFail "[df51d] the same with a version typed"  bash -c "cd '${cloneA}' && '${gitsby}' -q release v1.5.0"
	mv "${origin}/hooks/pre-receive" "${origin}/hooks/pre-receive.off"
	fAssert     "[df51e] typing that version again finishes it"  bash -c "cd '${cloneA}' && '${gitsby}' -q release v1.5.0 && [[ \"\$(git rev-parse main)\" == \"\$(git rev-parse origin/main)\" ]] && git ls-remote --exit-code --tags origin refs/tags/v1.5.0 >/dev/null"
	## A bare release after a candidate isn't a bump, and still finishes the candidate rather than
	## promoting it on the same commit.
	( cd "${cloneA}" && git checkout --quiet dev && echo hooked3 > hooked3.txt && mv "${origin}/hooks/pre-receive.off" "${origin}/hooks/pre-receive" )
	fAssertFail "[df51f] the same with a candidate"  bash -c "cd '${cloneA}' && '${gitsby}' -q release v1.6.0-rc1"
	mv "${origin}/hooks/pre-receive" "${origin}/hooks/pre-receive.off"
	fAssert     "[df51g] a bare release then pushes the candidate, and promotes nothing"  bash -c "cd '${cloneA}' && '${gitsby}' -q release && git ls-remote --exit-code --tags origin refs/tags/v1.6.0-rc1 >/dev/null && ! git rev-parse -q --verify refs/tags/v1.6.0 >/dev/null"
	( cd "${cloneA}" && git checkout --quiet dev )

	## The plan ends where the run does. Started on main it ends on dev, and the plan's last line
	## used to promise a checkout of main.
	( cd "${cloneA}" || exit 1; echo end1 > end1.txt && git add end1.txt && git commit --quiet -m end1 && git push --quiet && git checkout --quiet main )
	fAssert     "[dfgwy] a release from main: the plan's last checkout is where it ends"  fPlanEnds "${cloneA}"  bash -c "cd '${cloneA}' && '${gitsby}' -q release v1.7.0"
	fAssert     "[dfgwz] and that is dev"  bash -c "cd '${cloneA}' && [[ \"\$(git branch --show-current)\" == dev ]]"
	( cd "${cloneA}" || exit 1; echo end2 > end2.txt && git add end2.txt && git commit --quiet -m end2 && git push --quiet && git checkout --quiet main && mv "${origin}/hooks/pre-receive.off" "${origin}/hooks/pre-receive" )
	fAssertFail "[dfgx0] a release from main whose push is refused fails"  bash -c "cd '${cloneA}' && '${gitsby}' -q release v1.7.1"
	mv "${origin}/hooks/pre-receive" "${origin}/hooks/pre-receive.off"
	fAssert     "[dfgx1] finishing it from main: the plan's last checkout is where it ends"  fPlanEnds "${cloneA}"  bash -c "cd '${cloneA}' && [[ \"\$(git branch --show-current)\" == main ]] && '${gitsby}' -q release v1.7.1"
	( cd "${cloneA}" || exit 1; echo end3 > end3.txt && git add end3.txt && git commit --quiet -m end3 && git push --quiet )
	fAssert     "[dfgx2] the same from dev"  fPlanEnds "${cloneA}"  bash -c "cd '${cloneA}' && '${gitsby}' -q release v1.7.2"
	( cd "${cloneA}" || exit 1; git checkout --quiet -b relend && echo end4 > end4.txt )
	fAssert     "[dfgx3] the same from a feature branch"  fPlanEnds "${cloneA}"  bash -c "cd '${cloneA}' && '${gitsby}' -q release v1.7.3 && [[ \"\$(git branch --show-current)\" == relend ]]"
	( cd "${cloneA}" || exit 1; git checkout --quiet dev && git branch --quiet -D relend && git push --quiet origin --delete relend )

	## The failed run leaves you on main. Finishing it parked an edit made there, so it
	## committed past the tag, pushed main and moved dev onto it.
	( cd "${cloneA}" || exit 1; echo end5 > end5.txt && git add end5.txt && git commit --quiet -m end5 && git push --quiet && git checkout --quiet main && mv "${origin}/hooks/pre-receive.off" "${origin}/hooks/pre-receive" )
	fAssert     "[dfndg] a release from main whose push of main is refused fails, and stays on main"  bash -c "cd '${cloneA}' && ! '${gitsby}' -q release v1.8.0 && [[ \"\$(git branch --show-current)\" == main ]]"
	( cd "${cloneA}" || exit 1; mv "${origin}/hooks/pre-receive" "${origin}/hooks/pre-receive.off"; echo edit >> end5.txt )
	fAssertFail "[dfndh] then a bare release there with an edit is refused"  bash -c "cd '${cloneA}' && '${gitsby}' -q release"
	fAssertOut  "[dfndj] and says the edit is why"  "^gitsby: Release v1\.8\.0 is tagged here but never reached origin, and 'main' has uncommitted changes\. Nothing was done\.$"  bash -c "cd '${cloneA}' && '${gitsby}' -q release"
	fAssert     "[dfndk] and commits and pushes nothing, and leaves the edit"  bash -c "cd '${cloneA}' && [[ \"\$(git rev-parse main)\" == \"\$(git rev-parse v1.8.0^{commit})\" && \"\$(git rev-parse dev)\" != \"\$(git rev-parse main)\" ]] && ! git ls-remote --exit-code origin refs/tags/v1.8.0 >/dev/null && ! git diff --quiet -- end5.txt"
	( cd "${cloneA}" || exit 1; git checkout --quiet -- end5.txt )
	fAssert     "[dfndm] with the edit gone, it finishes that release"  bash -c "cd '${cloneA}' && '${gitsby}' -q release && [[ \"\$(git rev-parse main)\" == \"\$(git rev-parse origin/main)\" && \"\$(git rev-parse main)\" == \"\$(git rev-parse v1.8.0^{commit})\" && \"\$(git branch --show-current)\" == dev ]] && git ls-remote --exit-code origin refs/tags/v1.8.0 >/dev/null"

	## Work parked on a feature branch never reaches the release, which merges only dev, yet a
	## commit or an edit there counted as something new, so a bare release tagged the commit
	## already released. So did dev's lead after a release whose dev push failed.
	local rf="${work}/$1-relfeat"
	git init --quiet --bare -b main "${rf}/origin.git"
	git clone --quiet "${rf}/origin.git" "${rf}/c" 2>/dev/null
	( cd "${rf}/c" || exit 1; echo a > a.txt && git add a.txt && git commit --quiet -m init && git push --quiet -u origin main
	  git checkout --quiet -b dev && git push --quiet -u origin dev && echo b > b.txt && git add b.txt && git commit --quiet -m b && git push --quiet
	  "${gitsby}" -q release v1.0.0 >/dev/null 2>&1; git checkout --quiet -b feat && git push --quiet -u origin feat
	  echo c > c.txt && git add c.txt && git commit --quiet -m c )
	fAssertOut  "[dfjy3] a bare release from a feature branch with an unpushed commit has nothing new"  'Nothing new to release since v1\.0\.0'  bash -c "cd '${rf}/c' && '${gitsby}' -q release 2>&1"
	( cd "${rf}/c" || exit 1; git push --quiet; echo d >> a.txt )
	fAssertOut  "[dfjy4] the same with an edit in the tree"  'Nothing new to release since v1\.0\.0'  bash -c "cd '${rf}/c' && '${gitsby}' -q release 2>&1"
	( cd "${rf}/c" || exit 1; echo s > s.txt && git add s.txt )
	fAssertOut  "[dfjy5] the same under --staged with a staged edit"  'Nothing new to release since v1\.0\.0'  bash -c "cd '${rf}/c' && '${gitsby}' -q release --staged 2>&1"
	fAssert     "[dfjy6] and none of them cut a tag"  bash -c "cd '${rf}/c' && [[ \"\$(git tag)\" == v1.0.0 ]] && ! git ls-remote --exit-code --tags origin refs/tags/v1.0.1 >/dev/null"
	## A local dev ahead of origin's is merged by the release, so from elsewhere it still counts.
	( cd "${rf}/c" || exit 1; git reset --quiet --hard; git checkout --quiet dev && echo e > e.txt && git add e.txt && git commit --quiet -m e && git checkout --quiet feat )
	fAssert     "[dfjy7] from a feature branch, a local dev commit is still released"  bash -c "cd '${rf}/c' && '${gitsby}' -q release && git ls-tree --name-only v1.0.1 | grep -qx e.txt && [[ \"\$(git branch --show-current)\" == feat ]]"
	( cd "${rf}/c" || exit 1; git checkout --quiet dev && echo f > f.txt && git add f.txt && git commit --quiet -m f && git push --quiet )
	cat > "${rf}/origin.git/hooks/pre-receive" <<-'EOF'
		#!/bin/sh
		while read -r old new ref; do
			[ "${ref}" = refs/heads/dev ] && { echo "dev is protected" >&2; exit 1; }
		done
		exit 0
	EOF
	chmod +x "${rf}/origin.git/hooks/pre-receive"
	fAssertFail "[dfjy8] a release whose push of dev is refused fails"  bash -c "cd '${rf}/c' && '${gitsby}' -q release v1.1.0"
	mv "${rf}/origin.git/hooks/pre-receive" "${rf}/pre-receive.off"
	fAssertOut  "[dfjy9] the next bare release from dev says it finishes that release"  "Release v1\.1\.0 is out, but 'dev' never reached origin; finishing it\."  bash -c "cd '${rf}/c' && '${gitsby}' -q release 2>&1"
	fAssert     "[dfjya] and pushed dev and cut no second tag"  bash -c "cd '${rf}/c' && [[ \"\$(git tag --points-at v1.1.0^{commit})\" == v1.1.0 && \"\$(git rev-parse dev)\" == \"\$(git rev-parse origin/dev)\" ]] && ! git ls-remote --exit-code --tags origin refs/tags/v1.1.1 >/dev/null"
	## The same from a feature branch, which also finishes it rather than saying nothing is new.
	( cd "${rf}/c" || exit 1; echo g > g.txt && git add g.txt && git commit --quiet -m g && git push --quiet && mv "${rf}/pre-receive.off" "${rf}/origin.git/hooks/pre-receive" )
	fAssertFail "[dfjyb] a second refused push of dev"  bash -c "cd '${rf}/c' && '${gitsby}' -q release v1.2.0"
	( cd "${rf}/c" || exit 1; mv "${rf}/origin.git/hooks/pre-receive" "${rf}/pre-receive.off"; git checkout --quiet main && echo i > i.txt )
	fAssertOut  "[dfndn] on main with a new file, a bare release refuses to finish the dev push"  "^gitsby: Release v1\.2\.0 is out, but 'dev' never reached origin, and 'main' has uncommitted changes\. Nothing was done\.$"  bash -c "cd '${rf}/c' && '${gitsby}' -q release"
	fAssert     "[dfndp] and commits and pushes nothing"  bash -c "cd '${rf}/c' && [[ \"\$(git rev-parse main)\" == \"\$(git rev-parse v1.2.0^{commit})\" && \"\$(git rev-parse dev)\" == \"\$(git rev-parse main)\" && \"\$(git rev-parse origin/dev)\" != \"\$(git rev-parse dev)\" && -f i.txt ]] && [[ -z \"\$(git log --oneline origin/main..main)\" ]]"
	( cd "${rf}/c" || exit 1; mv i.txt "${rf}/i.txt"; git checkout --quiet feat )
	fAssert     "[dfjyc] a bare release from a feature branch then pushes dev, cuts no tag and ends there"  bash -c "cd '${rf}/c' && '${gitsby}' -q release && [[ \"\$(git rev-parse dev)\" == \"\$(git rev-parse origin/dev)\" && \"\$(git tag --points-at v1.2.0^{commit})\" == v1.2.0 && \"\$(git branch --show-current)\" == feat ]] && ! git rev-parse -q --verify refs/tags/v1.2.1 >/dev/null"
	## A dev that gained a commit since the refused push is new work, not that release's push.
	( cd "${rf}/c" || exit 1; git checkout --quiet dev && mv "${rf}/pre-receive.off" "${rf}/origin.git/hooks/pre-receive"; "${gitsby}" -q release v1.3.0 >/dev/null 2>&1; mv "${rf}/origin.git/hooks/pre-receive" "${rf}/pre-receive.off"; echo h > h.txt && git add h.txt && git commit --quiet -m h )
	fAssert     "[dfjyd] so a bare release from dev then cuts the next version with it"  bash -c "cd '${rf}/c' && '${gitsby}' -q release && git ls-tree --name-only v1.3.1 | grep -qx h.txt && [[ \"\$(git rev-parse dev)\" == \"\$(git rev-parse origin/dev)\" ]]"

	## Tags with no 'v' were invisible to the scan, so release started over at 0.1.0 and pushed it.
	local bt="${work}/$1-baretag"
	git init --quiet --bare -b main "${bt}/origin.git"
	git clone --quiet "${bt}/origin.git" "${bt}/c" 2>/dev/null
	( cd "${bt}/c" || exit 1; echo a > a.txt && git add --all && git commit --quiet -m init && git tag -a 1.4.2 -m 1.4.2 && git push --quiet -u origin main --tags && echo b > b.txt )
	fAssert     "[dcnq7] release counts on from a tag with no v"  bash -c "cd '${bt}/c' && '${gitsby}' -q -NoFetch release && git rev-parse -q --verify refs/tags/1.4.3 >/dev/null && ! git rev-parse -q --verify refs/tags/v0.1.0 >/dev/null"
	## A branch spelled like the new tag made 'git push origin <tag>' match two refs and send neither.
	( cd "${bt}/c" && git branch 1.4.4 && echo c > c.txt )
	fAssert     "[ddgf6] release pushes its tag beside a branch of the same name" \
		bash -c "cd '${bt}/c' && '${gitsby}' -q -NoFetch release >/dev/null 2>&1 && git -C '${bt}/origin.git' rev-parse -q --verify refs/tags/1.4.4 >/dev/null"
	## Every new tag used to gain a 'v', so a repo tagged that way went on with mixed spellings.
	fAssert     "[dcnqm] and spells the new tag without one too"  bash -c "cd '${bt}/c' && ! git rev-parse -q --verify refs/tags/v1.4.3 >/dev/null"
	fAssertFail "[dcnq8] a typed version already tagged with no v is refused"  bash -c "cd '${bt}/c' && '${gitsby}' -q -NoFetch release 1.4.2"
	fAssertOut  "[dcnq9] and names that tag"  "Tag '1\.4\.2' already exists"  bash -c "cd '${bt}/c' && '${gitsby}' -q -NoFetch release 1.4.2 2>&1"
	fAssert     "[dcnqn] a typed version is tagged as typed"  bash -c "cd '${bt}/c' && '${gitsby}' -q -NoFetch release 2.0.0 && git rev-parse -q --verify refs/tags/2.0.0 >/dev/null && ! git rev-parse -q --verify refs/tags/v2.0.0 >/dev/null"
	( cd "${bt}/c" && echo e > e.txt )
	fAssert     "[dfgx4] with no dev, a release from main: the plan's last checkout is where it ends"  fPlanEnds "${bt}/c"  bash -c "cd '${bt}/c' && '${gitsby}' -q -NoFetch release 2.0.1 && [[ \"\$(git branch --show-current)\" == main ]]"
	## git's tag sort put v3.0.0.rc1 above v3.0.0, so the next version came out as v3.0.0 again and
	## the run stopped on a tag that exists. A failed push was finished on the candidate's tag.
	local dt="${work}/$1-dottag"
	git init --quiet --bare -b main "${dt}/origin.git"
	git clone --quiet "${dt}/origin.git" "${dt}/c" 2>/dev/null
	( cd "${dt}/c" || exit 1; echo a > a.txt && git add --all && git commit --quiet -m init && git tag -a v3.0.0.rc1 -m rc1 && echo b > b.txt && git add --all && git commit --quiet -m rel && git tag -a v3.0.0 -m rel && git push --quiet -u origin main --tags && echo c > c.txt )
	fAssert     "[dfj8h] release after a candidate suffixed after a dot bumps past its release"  bash -c "cd '${dt}/c' && '${gitsby}' -q -NoFetch release && git rev-parse -q --verify refs/tags/v3.0.1 >/dev/null"
	( cd "${dt}/c" || exit 1; echo d > d.txt && git add --all && git commit --quiet -m next && git tag -a v3.1.0.rc1 -m rc1 && git tag -a v3.1.0 -m rel )
	fAssert     "[dfj8j] finishing a release whose commit also holds its candidate pushes the release's tag"  bash -c "cd '${dt}/c' && '${gitsby}' -q -NoFetch release && git -C '${dt}/origin.git' rev-parse -q --verify refs/tags/v3.1.0 >/dev/null && ! git -C '${dt}/origin.git' rev-parse -q --verify refs/tags/v3.1.0.rc1 >/dev/null"
	## git merge reads a tag ahead of a branch with the same name, so a tag called 'dev' on an
	## older commit would be released in dev's place.
	local rtag="${work}/$1-reltag"
	git init --quiet --bare -b main "${rtag}/origin.git"
	git clone --quiet "${rtag}/origin.git" "${rtag}/c" 2>/dev/null
	(
		cd "${rtag}/c" || exit 1
		echo a > a.txt && git add --all && git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev
		echo rel > rel.txt && git add --all && git commit --quiet -m rel && git push --quiet -u origin dev
		git tag dev HEAD~1
	)
	fAssert     "[dd5bz] release merges the dev branch, not a tag with its name" \
		bash -c "cd '${rtag}/c' && '${gitsby}' -q release v1.0.0 >/dev/null 2>&1; git -C '${rtag}/origin.git' ls-tree --name-only main | grep -qx rel.txt"

	## release started from a feature branch returns there; slash branch names work
	fAssert "[dab6f] br create relfeat"  bash -c "cd '${cloneA}' && '${gitsby}' -q br create relfeat"
	( cd "${cloneA}" && echo rel > rel.txt )
	fAssert "[dab6g] release from a feature branch runs"  bash -c "cd '${cloneA}' && '${gitsby}' -q release"
	fAssert "[dab6h] returns to the feature branch"       bash -c "cd '${cloneA}' && [[ \"\$(git branch --show-current)\" == relfeat ]]"
	fAssert "[dab6j] br create with a slash name"  bash -c "cd '${cloneA}' && '${gitsby}' -q br create feat/x && [[ \"\$(git branch --show-current)\" == feat/x ]]"
	fAssert "[dab6k] br switch back to dev"         bash -c "cd '${cloneA}' && '${gitsby}' -q br switch && [[ \"\$(git branch --show-current)\" == dev ]]"
	## Already on the target: no checkout and no park happen, so the plan must not list them.
	( cd "${cloneA}" && echo swp > swp.txt )
	fAssertNotPlan "[dafrr] br switch onto the current branch plans no commit"  'git commit'  bash -c "cd '${cloneA}' && '${gitsby}' -q br switch dev"
	fAssertPlan   "[dafrs] and still plans the pull"  'git merge --ff-only origin/dev \*$'    bash -c "cd '${cloneA}' && '${gitsby}' -q br switch dev"

	## Detached HEAD guard
	fAssertFail "[da8n2] mutating command on detached HEAD rejected"  bash -c "cd '${cloneA}' && git checkout --quiet HEAD~0 --detach && '${gitsby}' -q update x"
	( cd "${cloneA}" && git checkout --quiet dev )

	## Messages with quotes pass through unmangled (no eval, no curly-quote games)
	( cd "${cloneA}" && echo q > q.txt )
	fAssert "[da8n3] message with quotes survives"  bash -c "cd '${cloneA}' && '${gitsby}' -q update \"don't \\\"quote\\\" me\" && git log -1 --format=%s | grep -qx \"don't \\\"quote\\\" me\""

	## Message handling: -m and -m= forms; option-like words stay words; extra bare word rejected
	( cd "${cloneA}" && echo m1 > m1.txt )
	fAssert "[dab6m] update -m flag form"     bash -c "cd '${cloneA}' && '${gitsby}' -q update -m 'via -m flag' && git log -1 --format=%s | grep -qx 'via -m flag'"
	( cd "${cloneA}" && echo m2 > m2.txt )
	fAssert "[dab6n] update -m= joined form"  bash -c "cd '${cloneA}' && '${gitsby}' -q update -m='via -m= flag' && git log -1 --format=%s | grep -qx 'via -m= flag'"
	( cd "${cloneA}" && echo m3 > m3.txt )
	fAssert "[dab6p] message containing -v commits"           bash -c "cd '${cloneA}' && '${gitsby}' -q update 'add -v flag' && git log -1 --format=%s | grep -qx 'add -v flag'"
	## A message that STARTS with a dash: '-m' is waiting for a value, so the next token is that
	## value whatever it looks like. There is no other way to write one, and the ports disagreed.
	( cd "${cloneA}" && echo m4 > m4.txt )
	fAssert "[dafr3] message starting with a dash commits"    bash -c "cd '${cloneA}' && '${gitsby}' -q update -m '-Wall added to CFLAGS' && git log -1 --format=%s | grep -qx -- '-Wall added to CFLAGS'"
	fAssertFail "[dab6q] unquoted two-word message rejected"  bash -c "cd '${cloneA}' && '${gitsby}' -q update Fixed bug"
	## A typed message beside -m used to be dropped for the -m one, at exit 0.
	( cd "${cloneA}" && echo m5 > m5.txt )
	fAssert "[dfgw0] a typed message beside -m is refused, and nothing is committed" \
		bash -c "cd '${cloneA}' && h=\"\$(git rev-parse HEAD)\"; out=\"\$('${gitsby}' -q pullcom 'first message' -m second 2>&1)\"; [[ \$? == 1 ]] && grep -qF \"Two commit messages given: 'first message', and -m 'second'.\" <<< \"\${out}\" && [[ \"\$(git rev-parse HEAD)\" == \"\${h}\" ]]"
	rm -f "${cloneA:?}/m5.txt"
	## A second -m was taken over the first, at exit 0.
	( cd "${cloneA}" && echo m6 > m6.txt )
	fAssert "[dfhj3] -m given twice is refused, and nothing is committed" \
		bash -c "cd '${cloneA}' && h=\"\$(git rev-parse HEAD)\"; out=\"\$('${gitsby}' -q pullcom -m first -m second 2>&1)\"; [[ \$? == 1 ]] && grep -qF -- \"-m given 2 times: 'first' and 'second'. Give one commit message.\" <<< \"\${out}\" && [[ \"\$(git rev-parse HEAD)\" == \"\${h}\" ]]"
	rm -f "${cloneA:?}/m6.txt"

	## Non-tty: mutating commands fail closed without -q; read-only ones go quiet
	( cd "${cloneA}" && echo nt > nt.txt )
	fAssertFail "[dab6r] mutating without -q and no tty refuses"  bash -c "cd '${cloneA}' && '${gitsby}' update ntmsg < /dev/null"
	fAssert "[dab6s] file left uncommitted"                       bash -c "cd '${cloneA}' && git status --porcelain | grep -q nt.txt"
	fAssert "[dab6t] read-only without -q still runs non-tty"     bash -c "cd '${cloneA}' && '${gitsby}' status < /dev/null"
	( cd "${cloneA}" && "${gitsby}" -q update "nt cleanup" >/dev/null 2>&1 )

	## Credentialed remote URLs display masked (-NoFetch keeps it off the network; also lowercases to bash --nofetch)
	( cd "${cloneA}" && git remote set-url origin 'https://user:sekrit@127.0.0.1:1/x.git' )
	fAssertNotOut "[dab6v] no-fetch skips the fetch"           '\[ git fetch' bash -c "cd '${cloneA}' && '${gitsby}' -q -NoFetch status"
	fAssertOut    "[dab6w] remote URL masks credentials"       '\*\*\*@127\.0\.0\.1' bash -c "cd '${cloneA}' && '${gitsby}' -q -NoFetch status"
	fAssertNotOut "[dab6x] credential itself never shown"      'sekrit' bash -c "cd '${cloneA}' && '${gitsby}' -q -NoFetch status"
	( cd "${cloneA}" && git remote set-url origin "${origin}" )

	## pr needs gh; syntax errors surface without it doing anything
	fAssertFail "[da8td] pr with bad number rejected"  bash -c "cd '${cloneA}' && '${gitsby}' -q pr bogus"
	fAssertFail "[da8te] pr ok with no number rejected"  bash -c "cd '${cloneA}' && '${gitsby}' -q pr ok"

	## land with an upstream-less target: the merge must reach origin before the remote work branch dies
	local fx2="${work}/$1-land2"
	local o2="${fx2}/origin.git"; local c2="${fx2}/a"; local c3="${fx2}/b"
	mkdir -p "${fx2}"
	git init --quiet --bare -b main "${o2}"
	git clone --quiet "${o2}" "${c2}" 2>/dev/null
	(
		cd "${c2}"
		echo one > f.txt; git add --all; git commit --quiet -m "initial"; git push --quiet -u origin main
		git checkout --quiet -b dev  ## local-only dev: no upstream
		git checkout --quiet -b feat9; git push --quiet -u origin feat9
		echo work > w.txt; git add --all; git commit --quiet -m "work"; git push --quiet
	)
	fAssert "[dab67] br land with upstream-less dev runs"      bash -c "cd '${c2}' && '${gitsby}' -q br land 'merge feat9'"
	fAssert "[dab68] merge reached origin (dev published)"  bash -c "cd '${o2}' && git show-ref --verify --quiet refs/heads/dev && git ls-tree --name-only dev | grep -qx w.txt"
	fAssert "[dab69] feat9 deleted on origin after publish" bash -c "cd '${o2}' && ! git show-ref --verify --quiet refs/heads/feat9"

	## release with an upstream-less main: the branch must reach origin, not only the tag
	local fx3="${work}/$1-rel2"
	local o5="${fx3}/origin.git"; local c5="${fx3}/a"
	mkdir -p "${fx3}"
	git init --quiet --bare -b main "${o5}"
	git clone --quiet "${o5}" "${c5}" 2>/dev/null
	(
		cd "${c5}"
		echo one > f.txt; git add --all; git commit --quiet -m "initial"; git push --quiet -u origin main
		git checkout --quiet -b dev; git push --quiet -u origin dev
		echo d > d.txt; git add --all; git commit --quiet -m "dev work"; git push --quiet
		git branch --unset-upstream main  ## however it got lost, main now tracks nothing
	)
	fAssert "[dacve] release with an upstream-less main runs"  bash -c "cd '${c5}' && '${gitsby}' -q release v9.0.0"
	fAssert "[dacvf] origin main advanced, not only the tag"   bash -c "cd '${o5}' && git ls-tree --name-only main | grep -qx d.txt"
	fAssert "[dacvg] tag reached origin too"                   bash -c "cd '${c5}' && git ls-remote --tags origin | grep -q 'refs/tags/v9.0.0'"

	## diverged pull with a dirty tree: fails, but work stays in the tree and out of the stash
	git clone --quiet "${o2}" "${c3}"
	( cd "${c3}" && git checkout --quiet dev && echo remote >> f.txt && git add --all && git commit --quiet -m "remote side" && git push --quiet )
	( cd "${c2}" && echo localc > localc.txt && git add --all && git commit --quiet -m "local side" && echo precious >> w.txt )
	fAssertFail "[dab6a] diverged update fails"      bash -c "cd '${c2}' && '${gitsby}' -q update 'local work'"
	fAssert "[dab6b] the work is still there"        bash -c "cd '${c2}' && grep -q precious w.txt"
	fAssert "[dab6c] nothing stranded in the stash"  bash -c "cd '${c2}' && [[ -z \"\$(git stash list)\" ]]"
	fAssertOut    "[dab6y] pull failure reads plainly"   'failed \(exit' bash -c "cd '${c2}' && '${gitsby}' -q update"
	fAssertNotOut "[dab6z] no trap dump on git failure"  'Signal \.'     bash -c "cd '${c2}' && '${gitsby}' -q update"

	## An unreachable remote must not turn a good commit into a failed command - update is the
	## only way to commit now. A bogus local path fails instantly, so this needs no network.
	local off="${work}/$1-offline"
	git clone --quiet "${origin}" "${off}" 2>/dev/null
	( cd "${off}" && git remote set-url origin "${work}/nosuch-remote.git" && echo offline > off.txt )
	fAssert    "[dadvx] update succeeds with an unreachable remote"  bash -c "cd '${off}' && '${gitsby}' -q update 'offline work'"
	fAssert    "[dadvy] the work was committed anyway"               bash -c "cd '${off}' && git log -1 --format=%s | grep -qx 'offline work'"
	fAssertOut "[dadvz] and it says why it skipped the pull"  'Remote unreachable' bash -c "cd '${off}' && echo more > more.txt && '${gitsby}' -q update 'more offline work'"
	## --no-fetch means offline on purpose: commit, and don't reach for the network at all
	## -NoFetch, not --no-fetch: pwsh has no such parameter and would fail, and the old pattern
	## matched its complaint about the flag - green for the wrong reason. Bash takes either.
	fAssertOut "[dadw0] no-fetch skips the pull too"  'Skipping the pull' bash -c "cd '${off}' && echo nf > nf.txt && '${gitsby}' -q -NoFetch update 'no-fetch work'"

	## The fetch at the start of the command already brought origin's branches in, so the pull
	## step merges what it left rather than asking origin a second time. Origin answers through
	## an upload-pack that logs each time it is asked.
	local onceO="${work}/$1-onceo.git" onceA="${work}/$1-oncea" onceB="${work}/$1-onceb" onceLog="${work}/$1-once.log"
	git init --quiet --bare -b main "${onceO}"
	git clone --quiet "${onceO}" "${onceA}" 2>/dev/null
	( cd "${onceA}" && echo one > f.txt && git add --all && git commit --quiet -m "initial" && git push --quiet -u origin main )
	git clone --quiet "${onceO}" "${onceB}"
	( cd "${onceB}" && echo two > g.txt && git add --all && git commit --quiet -m "from B" && git push --quiet )
	## onceA was cloned before origin had a commit, so it has no origin/HEAD. git before 2.47
	## never writes one on fetch, and the fetch's repair of it asks origin again. That repair is
	## not the pull's ask, so the clone gets the ref, and acts like old git on any version.
	( cd "${onceA}" && git config remote.origin.followRemoteHEAD never && git remote set-head origin main >/dev/null )
	( cd "${onceA}" && git config remote.origin.uploadpack "echo asked >> '${onceLog}'; git upload-pack" )
	fAssertPlan "[ddf5v] pullcom plans a merge of the upstream"  '^ +git merge --ff-only --autostash origin/main \*$'  bash -c "cd '${onceA}' && '${gitsby}' -q -NoFetch pullcom"
	( cd "${onceA}" && echo dirty >> f.txt )
	: > "${onceLog}"
	fAssert "[ddf5w] pullcom brings in what origin has"  bash -c "cd '${onceA}' && '${gitsby}' -q pullcom 'once' && [[ -f g.txt ]] && git merge-base --is-ancestor origin/main HEAD && grep -q dirty f.txt"
	fAssert "[ddf5x] and asks origin once"               bash -c "[[ \"\$(grep -c asked '${onceLog}')\" == 1 ]]"
	( cd "${onceA}" && git push --quiet )
	( cd "${onceB}" && git pull --quiet --ff-only && echo three > h.txt && git add --all && git commit --quiet -m "B again" && git push --quiet )
	( cd "${onceA}" && echo dirty2 >> f.txt )
	: > "${onceLog}"
	fAssert "[ddf5y] sync brings it in and publishes"   bash -c "cd '${onceA}' && '${gitsby}' -q --direct sync 'once more' && [[ -f h.txt ]] && [[ \"\$(git rev-parse HEAD)\" == \"\$(git -C '${onceO}' rev-parse main)\" ]]"
	fAssert "[ddf5z] and asks origin once too"          bash -c "[[ \"\$(grep -c asked '${onceLog}')\" == 1 ]]"
	## --no-fetch keeps its meaning: skip the pull, not merge whatever an earlier fetch left,
	## which would call the branch up to date against refs nobody checked.
	( cd "${onceB}" && git pull --quiet --ff-only && echo four > i.txt && git add --all && git commit --quiet -m "B thrice" && git push --quiet )
	( cd "${onceA}" && git fetch --quiet && echo nf >> f.txt )
	: > "${onceLog}"
	fAssertOut "[ddf60] --no-fetch still skips the pull"          'Skipping the pull' bash -c "cd '${onceA}' && '${gitsby}' -q -NoFetch pullcom 'nf'"
	fAssert    "[ddf61] and leaves the fetched commit unmerged"  bash -c "cd '${onceA}' && [[ ! -f i.txt ]] && [[ ! -s '${onceLog}' ]]"
	## An upstream on another remote was not part of that fetch, so it still pulls from there.
	( cd "${onceA}" && git remote add up "${onceO}" && git fetch --quiet up && git branch --quiet -u up/main && git reset --quiet --hard up/main )
	( cd "${onceB}" && echo five > j.txt && git add --all && git commit --quiet -m "B four" && git push --quiet )
	fAssertPlan "[ddf62] an upstream on another remote plans a pull"  '^ +git pull --ff-only --autostash \*$'  bash -c "cd '${onceA}' && '${gitsby}' -q -NoFetch pullcom"
	fAssert     "[ddf63] and pulls from it"                           bash -c "cd '${onceA}' && '${gitsby}' -q pullcom && [[ -f j.txt ]]"
	## The plan reads the same thing for a branch it has not checked out yet.
	( cd "${onceA}" && git checkout --quiet -b side )
	fAssertPlan "[ddf64] so does the plan for a branch checked out later"  '^ +git pull --ff-only \*$'  bash -c "cd '${onceA}' && '${gitsby}' -q -NoFetch br switch main"
	## The pull line names the upstream, and the step runs that same name. It is git's short
	## form, spelled out further where a tag would also answer to the short one.
	local nameO="${work}/$1-nameo.git" nameA="${work}/$1-namea" nameB="${work}/$1-nameb"
	git init --quiet --bare -b main "${nameO}"
	git clone --quiet "${nameO}" "${nameA}" 2>/dev/null
	( cd "${nameA}" && echo one > f.txt && git add --all && git commit --quiet -m "initial" && git push --quiet -u origin main && git push --quiet origin main:refs/heads/far )
	fAssertPlan "[ddgbf] the pull line names the upstream"  '^ +git merge --ff-only --autostash origin/main \*$'  bash -c "cd '${nameA}' && '${gitsby}' -q -NoFetch pullcom"
	fAssertPlan "[ddgbg] and origin's copy, for a branch checked out from it later"  '^ +git merge --ff-only origin/far \*$'  bash -c "cd '${nameA}' && '${gitsby}' -q -NoFetch br switch far"
	git clone --quiet "${nameO}" "${nameB}" 2>/dev/null
	( cd "${nameB}" && git checkout --quiet far && echo two > g.txt && git add --all && git commit --quiet -m "from B" && git push --quiet )
	( cd "${nameA}" && git tag origin/far )
	fAssertPlan "[ddgbh] a name a tag also answers to is spelled out further"  '^ +git merge --ff-only --autostash remotes/origin/far \*$'  bash -c "cd '${nameA}' && '${gitsby}' -q -NoFetch pullcom"
	fAssert     "[ddgbj] and the step that runs is the line the plan showed"  fPlanRan '^ +git merge --ff-only'  bash -c "cd '${nameA}' && '${gitsby}' -q pullcom"
	fAssert     "[ddgbk] and it brings in origin's commit"  bash -c "cd '${nameA}' && [[ -f g.txt ]]"
	## The push names the branch, so push.default and origin's own push refspecs can't send
	## another branch with it, or mirror. main is a commit ahead of origin's here.
	local pdO="${work}/$1-pdo.git" pdA="${work}/$1-pda"
	git init --quiet --bare -b main "${pdO}"
	git clone --quiet "${pdO}" "${pdA}" 2>/dev/null
	(
		cd "${pdA}" && echo one > f.txt && git add --all && git commit --quiet -m "initial" && git push --quiet -u origin main && git push --quiet origin main:refs/heads/keep
		git checkout --quiet -b feat && git push --quiet -u origin feat
		git checkout --quiet main && echo two > g.txt && git add --all && git commit --quiet -m "main only" && git checkout --quiet feat
	)
	fSyncPushesOnlyFeat(){
		( cd "${pdA}" && echo "$1" > "$1.txt" && "${gitsby}" -q sync "$1" ) || return 1
		[[ "$(git -C "${pdO}" rev-parse feat)" == "$(git -C "${pdA}" rev-parse feat)" && "$(git -C "${pdO}" rev-parse main)" != "$(git -C "${pdA}" rev-parse main)" ]]
	}
	git -C "${pdA}" config push.default matching
	fAssert "[df52c] sync under push.default=matching pushes the branch and not main"  fSyncPushesOnlyFeat f1
	git -C "${pdA}" config --unset push.default
	git -C "${pdA}" config remote.origin.push '+refs/heads/*:refs/heads/*'
	fAssert "[df52d] and so does one with a push refspec for every branch"  fSyncPushesOnlyFeat f2
	git -C "${pdA}" config --unset remote.origin.push
	git -C "${pdA}" config remote.origin.mirror true
	## git refuses a named branch on a mirror remote, so the sync fails, but nothing moves.
	( cd "${pdA}" && echo f3 > h3.txt && "${gitsby}" -q sync 'feat 3' ) >/dev/null 2>&1 || true
	fAssert "[df52e] and a mirror remote keeps a branch only origin has"  bash -c "git -C '${pdO}' show-ref --verify --quiet refs/heads/keep && [[ \"\$(git -C '${pdO}' rev-parse main)\" != \"\$(git -C '${pdA}' rev-parse main)\" ]]"
	git -C "${pdA}" config --unset remote.origin.mirror
	## A branch made from origin/main tracks it. Under push.default=simple git refuses to push
	## it there, so the park push is refused before the plan rather than sent to main. Under
	## upstream it does go to main, which takes --direct, judged by where it lands.
	local tmO="${work}/$1-tmo.git" tmA="${work}/$1-tma"
	git init --quiet --bare -b main "${tmO}"
	git clone --quiet "${tmO}" "${tmA}" 2>/dev/null
	( cd "${tmA}" && echo one > f.txt && git add --all && git commit --quiet -m "initial" && git push --quiet -u origin main && git switch --quiet -c feat origin/main && echo two > g.txt && git add --all && git commit --quiet -m "on feat" )
	fTmMainKept(){ [[ "$(git -C "${tmO}" rev-parse main)" != "$(git -C "${tmA}" rev-parse feat)" ]] && ! git -C "${tmO}" show-ref --verify --quiet refs/heads/next ;}
	## The push step refuses with the same text on its own, so the tree is dirty here, and nothing
	## committed is what shows the refusal came before the plan (2026112017135297).
	local tmTip; tmTip="$(git -C "${tmA}" rev-parse HEAD)"; echo dirty >> "${tmA}/g.txt"
	fTmUntouched(){ [[ "$(git -C "${tmA}" rev-parse HEAD)" == "${tmTip}" && "$(git -C "${tmA}" status --porcelain)" == ' M g.txt' ]] ;}
	fAssert "[dfh3s] sync -q on a branch tracking origin/main refuses before the plan, naming --unset-upstream" \
		bash -c "cd '${tmA}' && out=\"\$('${gitsby}' -q sync 'dirty' 2>&1)\"; [[ \$? != 0 ]] && grep -qF 'git branch --unset-upstream' <<< \"\${out}\" && grep -qF 'Nothing was done.' <<< \"\${out}\""
	fAssert "[dfktt] and commits nothing"  fTmUntouched
	fAssert "[dfh3t] br switch -q and br create -q refuse it too, and stay on the branch" \
		bash -c "cd '${tmA}' && ! '${gitsby}' -q br switch main >/dev/null 2>&1 && ! '${gitsby}' -q br create next >/dev/null 2>&1 && [[ \"\$(git branch --show-current)\" == feat ]]"
	fAssert "[dfktv] and commit nothing either"  fTmUntouched
	fAssert "[dfh3v] and origin's main never got the branch"  fTmMainKept
	printf 'two\n' > "${tmA}/g.txt"
	git -C "${tmA}" config push.default upstream
	fAssert "[dfh3w] under push.default=upstream, sync -q refuses without --direct, naming main" \
		bash -c "cd '${tmA}' && out=\"\$('${gitsby}' -q sync 2>&1)\"; [[ \$? != 0 ]] && grep -qF \"straight to 'main'\" <<< \"\${out}\" && grep -qF 'Re-run with --direct' <<< \"\${out}\""
	fTmCreateRefused(){ local out=""; out="$(cd "${tmA}" && "${gitsby}" -q br create next 2>&1)" && return 1; grep -qF 'sync --direct' <<< "${out}" && fTmMainKept ;}
	fAssert "[dfh3x] and br create -q refuses, naming sync --direct, with main kept"  fTmCreateRefused
	if ((hasPty)); then
		fAssertOut "[dfh3y] asked in person, sync warns that it goes to main" "To keep it off 'main', answer n and run 'git branch --unset-upstream'" \
			fAnswerPrompt n "cd '${tmA}' && '${gitsby}' sync"
	else
		fSkipBlock "the warning above the prompt for a branch tracking main (no pty)"
	fi
	fAssert "[dfh3z] --direct sync sends it to main" \
		bash -c "cd '${tmA}' && '${gitsby}' -q --direct sync && [[ \"\$(git -C '${tmO}' rev-parse main)\" == \"\$(git rev-parse feat)\" ]]"
	git -C "${tmA}" config --unset push.default
	( cd "${tmA}" && git branch --quiet --unset-upstream && echo three > h.txt )
	fAssert "[dfh40] after --unset-upstream, sync publishes it under its own name" \
		bash -c "cd '${tmA}' && '${gitsby}' -q sync 'three' && [[ \"\$(git -C '${tmO}' rev-parse feat)\" == \"\$(git rev-parse feat)\" && \"\$(git -C '${tmO}' rev-parse main)\" != \"\$(git rev-parse feat)\" ]]"
	## Every push of the current branch a command makes is refused before the plan where git
	## would refuse it, so nothing is committed first. Under simple, a branch tracking one of
	## another name is one. release and repo connect committed, then had the push refused
	## (2026112017135749).
	local ppO="${work}/$1-ppo.git" ppA="${work}/$1-ppa"
	git init --quiet --bare -b main "${ppO}"
	git clone --quiet "${ppO}" "${ppA}" 2>/dev/null
	( cd "${ppA}" && echo one > f.txt && git add --all && git commit --quiet -m "initial" && git push --quiet -u origin main && git push --quiet origin main:refs/heads/feature-x && git fetch --quiet && git checkout --quiet -B feat origin/feature-x )
	## Refused with nothing done: no commit, the edit still in the tree, no tag, and origin as it
	## was. $1 is -q, or empty to run it in a pty and answer n at any prompt.
	fPpRefused(){
		local quiet="$1" head="" out="" rc=0; shift
		head="$(git -C "${ppA}" rev-parse HEAD)"
		echo "$*" >> "${ppA}/f.txt"
		if [[ -n "${quiet}" ]]; then
			out="$(cd "${ppA}" && "${gitsby}" "${quiet}" "$@" 2>&1)" && rc=1
		else
			out="$(fAnswerPrompt n "cd '${ppA}' && '${gitsby}' $*")"
		fi
		[[ "$(git -C "${ppA}" rev-parse HEAD)" == "${head}" && "$(git -C "${ppA}" branch --show-current)" == feat ]] || rc=1
		git -C "${ppA}" diff --quiet && rc=1
		[[ -z "$(git -C "${ppA}" tag)" && -z "$(git -C "${ppO}" tag)" ]] || rc=1
		[[ "$(git -C "${ppO}" rev-parse feature-x)" == "$(git -C "${ppO}" rev-parse main)" ]] || rc=1
		grep -qF 'Nothing was done' <<< "${out}" || rc=1
		grep -qF 'Continue?' <<< "${out}" && rc=1
		git -C "${ppA}" checkout --quiet -- f.txt
		return "${rc}"
	}
	fAssert "[dfk10] sync -q refuses it before committing"       fPpRefused -q sync
	fAssert "[dfk11] br switch -q too"                           fPpRefused -q br switch main
	fAssert "[dfk12] br create -q too"                           fPpRefused -q br create next
	fAssert "[dfk13] br hotfix -q too"                           fPpRefused -q br hotfix fx
	fAssert "[dfk14] br merge -q too"                            fPpRefused -q br merge
	fAssert "[dfk15] release -q too, with nothing tagged"        fPpRefused -q release v1.0.0
	fAssert "[dfk16] repo connect -q too"                        fPpRefused -q repo connect "${ppO}"
	if ((hasPty)); then
		fAssert "[dfk17] release asked in person refuses before the plan"  fPpRefused "" release v1.0.0
	else
		fSkipBlock "release's refusal in person (no pty)"
	fi
	## Where git takes the push, repo connect's plan line names where it goes, which isn't
	## always 'git push -u origin HEAD'.
	git -C "${ppA}" config push.default upstream
	echo two > "${ppA}/g.txt"
	fAssertPlan "[dfk1a] repo connect's plan names the push that runs"  "^ +git push \(branch 'feat', to 'feature-x'\) \*$"  bash -c "cd '${ppA}' && '${gitsby}' -q repo connect '${ppO}'"
	fAssert     "[dfk1b] and the run lands there"  bash -c "[[ \"\$(git -C '${ppO}' rev-parse feature-x)\" == \"\$(git -C '${ppA}' rev-parse feat)\" ]] && ! git -C '${ppO}' show-ref --verify --quiet refs/heads/feat"
	## release from a branch whose push lands on main refuses as br create does, since --direct
	## isn't release's, and the pull of main would put the work in the release unasked.
	git -C "${ppA}" config branch.feat.merge refs/heads/main
	fPpReleaseToMain(){ local out=""
		echo three >> "${ppA}/g.txt"
		out="$(cd "${ppA}" && "${gitsby}" -q release v1.0.0 2>&1)" && return 1
		grep -qF 'sync --direct' <<< "${out}" && [[ -z "$(git -C "${ppA}" tag)" ]] && ! git -C "${ppA}" diff --quiet && [[ "$(git -C "${ppO}" rev-parse main)" != "$(git -C "${ppA}" rev-parse feat)" ]] ;}
	fAssert     "[dfk1c] release -q from a branch whose push lands on main refuses, naming sync --direct"  fPpReleaseToMain
	## The park push's plan line names a remote other than origin (2026112017135225).
	local p2O="${work}/$1-p2o.git" p2U="${work}/$1-p2u.git" p2A="${work}/$1-p2a"
	git init --quiet --bare -b main "${p2O}"
	git init --quiet --bare -b main "${p2U}"
	git clone --quiet "${p2O}" "${p2A}" 2>/dev/null
	( cd "${p2A}" && echo one > f.txt && git add --all && git commit --quiet -m "initial" && git push --quiet -u origin main && git remote add up "${p2U}" && git checkout --quiet -b feat && git push --quiet -u up feat && echo two > g.txt )
	fAssertPlan "[dfk18] the park push's plan line names a remote other than origin"  "^ +git push \(branch 'feat', to 'feat' on 'up'\) \*$"  bash -c "cd '${p2A}' && '${gitsby}' -q sync two"
	fAssert     "[dfk19] and the run pushes there"  bash -c "[[ \"\$(git -C '${p2U}' rev-parse feat)\" == \"\$(git -C '${p2A}' rev-parse feat)\" ]] && ! git -C '${p2O}' show-ref --verify --quiet refs/heads/feat"
	## A push of a branch the command checks out later is on the same list: br merge's target,
	## the back-merge, and release's default branch and dev. Under simple, one tracking a branch of
	## another name was refused only at the step, after the merge or the tag (2026112020293534).
	local obO="${work}/$1-obo.git" obA="${work}/$1-oba"
	git init --quiet --bare -b main "${obO}"
	git clone --quiet "${obO}" "${obA}" 2>/dev/null
	( cd "${obA}" && echo one > f.txt && git add --all && git commit --quiet -m "initial" && git push --quiet -u origin main && git push --quiet origin main:dev main:up && git fetch --quiet && git branch --quiet --track dev origin/up && git checkout --quiet -b feat && echo two > g.txt && git add --all && git commit --quiet -m "on feat" && git push --quiet -u origin feat )
	## $1 is the branch the refusal names.
	fObRefused(){ local branch="$1" out="" head=""; shift; head="$(git -C "${obA}" rev-parse dev)"
		out="$(cd "${obA}" && "${gitsby}" -q "$@" 2>&1)" && return 1
		grep -qF "'git branch --unset-upstream ${branch}'" <<< "${out}" && grep -qF 'Nothing was done.' <<< "${out}" &&
			[[ "$(git -C "${obA}" branch --show-current)" == feat && "$(git -C "${obA}" rev-parse dev)" == "${head}" && -z "$(git -C "${obA}" tag)" ]] ;}
	fAssert "[dfq6c] br merge -q refuses before the plan when its target's push would be refused, naming it"  fObRefused dev br merge
	git -C "${obA}" config branch.main.merge refs/heads/up
	git -C "${obA}" config branch.dev.merge refs/heads/dev
	fAssert "[dfq6d] release -q refuses before the plan when the default branch's push would be, with nothing tagged"  fObRefused main release v1.0.0
	git -C "${obA}" config branch.main.merge refs/heads/main
	git -C "${obA}" config branch.dev.merge refs/heads/up
	git -C "${obA}" config push.default upstream
	fAssertPlan "[dfq6e] where git takes it, br merge's plan line names where the target's push lands"  "^ +git push \(branch 'dev', to 'up'\) \*$"  bash -c "cd '${obA}' && '${gitsby}' -q br merge"
	fAssert     "[dfq6f] and the run lands there"  bash -c "[[ \"\$(git -C '${obO}' rev-parse up)\" == \"\$(git -C '${obA}' rev-parse dev)\" && \"\$(git -C '${obO}' rev-parse dev)\" != \"\$(git -C '${obA}' rev-parse dev)\" ]]"
	## br merge's target and release's pushes go to origin, whatever remote the branch pushes to.
	## br merge pushed dev to the other remote, then deleted the merged branch on origin, and
	## release pushed main there and the tag to origin (2026120313535800).
	local erO="${work}/$1-ero.git" erU="${work}/$1-eru.git" erA="${work}/$1-era"
	git init --quiet --bare -b main "${erO}"
	git init --quiet --bare -b main "${erU}"
	git clone --quiet "${erO}" "${erA}" 2>/dev/null
	( cd "${erA}" && echo one > f.txt && git add --all && git commit --quiet -m "initial" && git push --quiet -u origin main && git push --quiet origin main:dev && git remote add up "${erU}" && git push --quiet up main:dev && git fetch --quiet --all && git branch --quiet --track dev up/dev && git checkout --quiet -b feat && echo two > g.txt && git add --all && git commit --quiet -m "on feat" && git push --quiet -u origin feat )
	## $1 is the branch the refusal names, the rest the command.
	fErRefused(){ local branch="$1" out="" head=""; shift; head="$(git -C "${erA}" rev-parse dev)"
		out="$(cd "${erA}" && "${gitsby}" -q "$@" 2>&1)" && return 1
		grep -qF "'${branch}' pushes to the remote 'up'" <<< "${out}" && grep -qF "'git config branch.${branch}.pushRemote origin'" <<< "${out}" && grep -qF 'Nothing was done.' <<< "${out}" &&
			[[ "$(git -C "${erA}" branch --show-current)" == feat && "$(git -C "${erA}" rev-parse dev)" == "${head}" && -z "$(git -C "${erA}" tag)" ]] &&
			git -C "${erO}" show-ref --verify --quiet refs/heads/feat && [[ "$(git -C "${erU}" rev-parse dev)" == "$(git -C "${erO}" rev-parse main)" ]] ;}
	fAssert "[dg50p] br merge -q refuses before the plan when its target pushes to another remote, and origin keeps the branch"  fErRefused dev br merge
	git -C "${erA}" config branch.dev.remote origin
	git -C "${erA}" config branch.main.pushRemote up
	fAssert "[dg50q] release -q refuses before the plan when the default branch pushes to another remote, with nothing tagged"  fErRefused main release v1.0.0
	git -C "${erA}" config --unset branch.main.pushRemote
	git -C "${erA}" config branch.dev.remote up
	git -C "${erA}" config branch.dev.pushRemote origin
	fErMerged(){ (cd "${erA}" && "${gitsby}" -q br merge > /dev/null 2>&1) || return 1
		[[ "$(git -C "${erO}" rev-parse dev)" == "$(git -C "${erA}" rev-parse dev)" ]] && ! git -C "${erO}" show-ref --verify --quiet refs/heads/feat ;}
	fAssert "[dg50r] with the push pointed at origin as the refusal says, br merge puts the merge on origin's dev, then deletes the branch"  fErMerged

	## A shallow clone fetches only main, so origin's dev never shows, and br merge went into
	## main. The branch commands refuse until the fetch is widened. A single-branch clone of dev
	## has no origin/HEAD, and dev, its only branch, read as the default.
	local nfO="${work}/$1-nrwo.git" nfS="${work}/$1-nrws" nfA="${work}/$1-nrwa" nfD="${work}/$1-nrwd"
	git init --quiet --bare -b main "${nfO}"
	git clone --quiet "${nfO}" "${nfS}" 2>/dev/null
	( cd "${nfS}" && echo one > f.txt && git add --all && git commit --quiet -m "initial" && git push --quiet -u origin main && git checkout --quiet -b dev && echo two > g.txt && git add --all && git commit --quiet -m "on dev" && git push --quiet -u origin dev )
	git clone --quiet --depth 1 "file://${nfO}" "${nfA}" 2>/dev/null
	git clone --quiet --single-branch -b dev "${nfO}" "${nfD}" 2>/dev/null
	fNfMainKept(){ [[ "$(git -C "${nfO}" rev-list --count main)" == 1 ]] && ! git -C "${nfO}" show-ref --verify --quiet refs/heads/feat ;}
	fAssert "[dfh8c] in a shallow clone, br create -q refuses, naming set-branches, and stays on main" \
		bash -c "cd '${nfA}' && out=\"\$('${gitsby}' -q br create feat 2>&1)\"; [[ \$? != 0 ]] && grep -qF \"can't tell whether origin has a 'dev'\" <<< \"\${out}\" && grep -qF 'git remote set-branches origin' <<< \"\${out}\" && [[ \"\$(git branch --show-current)\" == main ]]"
	## -B, so a build that made feat above still gets to the checks below.
	( cd "${nfA}" && git checkout --quiet -B feat && echo three > h.txt )
	fAssert "[dfh8d] and br merge -q refuses, with the work left uncommitted and origin's main kept" \
		bash -c "cd '${nfA}' && ! '${gitsby}' -q br merge >/dev/null 2>&1 && grep -qF 'h.txt' <<< \"\$(git status --porcelain)\""
	fAssert "[dfh8e] and release -q refuses, with no tag cut"  bash -c "cd '${nfA}' && ! '${gitsby}' -q release v9.9.8 >/dev/null 2>&1 && ! git rev-parse -q --verify refs/tags/v9.9.8 >/dev/null"
	fAssert "[dfh8f] and origin's main never got anything"  fNfMainKept
	fAssertOut "[dfh8g] a single-branch clone of dev refuses, naming the default branch"  "can't tell which branch is origin's default" \
		bash -c "cd '${nfD}' && '${gitsby}' -q br create feat2 2>&1"
	( cd "${nfA}" && git remote set-branches origin '*' && git fetch --quiet origin )
	fAssert "[dfh8h] once widened, br merge goes into dev" \
		bash -c "cd '${nfA}' && '${gitsby}' -q br merge && [[ \"\$(git branch --show-current)\" == dev ]] && [[ \"\$(git -C '${nfO}' log -1 --format=%s dev)\" == 'Merge feat' && \"\$(git -C '${nfO}' rev-list --count main)\" == 1 ]]"

	## git won't check out a branch another worktree has, and found that only after the park
	## push. Every command that checks one out refuses before the plan instead.
	local wtO="${work}/$1-wtro.git" wtM="${work}/$1-wtrm" wtW="${work}/$1-wtrw"
	git init --quiet --bare -b main "${wtO}"
	git clone --quiet "${wtO}" "${wtM}" 2>/dev/null
	( cd "${wtM}" && echo one > f.txt && git add --all && git commit --quiet -m "initial" && git push --quiet -u origin main && git checkout --quiet -b dev && git push --quiet -u origin dev && git worktree add --quiet -b w "${wtW}" dev )
	( cd "${wtW}" && git push --quiet -u origin w && echo dirty > d.txt )
	fWtKept(){ [[ "$(git -C "${wtO}" rev-parse w)" == "$(git -C "${wtO}" rev-parse dev)" ]] && grep -qF 'd.txt' <<< "$(git -C "${wtW}" status --porcelain)" && [[ "$(git -C "${wtW}" branch --show-current)" == w ]] ;}
	fAssert "[dfh8j] from a linked worktree, br merge -q refuses while dev is checked out elsewhere, naming it" \
		bash -c "cd '${wtW}' && out=\"\$('${gitsby}' -q br merge 2>&1)\"; [[ \$? != 0 ]] && grep -qF \"'dev' is checked out in another worktree\" <<< \"\${out}\""
	fAssert "[dfh8k] and br switch -q, br create -q and release -q refuse too" \
		bash -c "cd '${wtW}' && ! '${gitsby}' -q br switch >/dev/null 2>&1 && ! '${gitsby}' -q br create next >/dev/null 2>&1 && ! '${gitsby}' -q release v9.9.7 >/dev/null 2>&1 && ! git rev-parse -q --verify refs/tags/v9.9.7 >/dev/null"
	fAssert "[dfh8m] with nothing committed or pushed, and still on w"  fWtKept
	git -C "${wtM}" checkout --quiet main
	fAssert "[dfh8n] once the other worktree moves off dev, br merge goes through" \
		bash -c "cd '${wtW}' && '${gitsby}' -q br merge && [[ \"\$(git branch --show-current)\" == dev ]] && git -C '${wtO}' show-ref --verify --quiet refs/heads/dev && ! git -C '${wtO}' show-ref --verify --quiet refs/heads/w"

	## A branch another worktree is rebasing or bisecting is held too, though HEAD is detached
	## there and %(worktreepath) names only a checked-out one. br switch committed and pushed
	## feat, then failed at the checkout.
	local wbO="${work}/$1-wtbo.git" wbM="${work}/$1-wtbm" wbW="${work}/$1-wtbw"
	git init --quiet --bare -b main "${wbO}"
	git clone --quiet "${wbO}" "${wbM}" 2>/dev/null
	(
		cd "${wbM}" || exit 1
		echo one > f.txt && git add f.txt && git commit --quiet -m initial && git push --quiet -u origin main
		git checkout --quiet -b side && echo side > f.txt && git add f.txt && git commit --quiet -m side
		git checkout --quiet -b dev main && echo d1 > f.txt && git add f.txt && git commit --quiet -m d1
		echo d2 > g.txt && git add g.txt && git commit --quiet -m d2 && git push --quiet -u origin dev
		git checkout --quiet -b feat dev && git push --quiet -u origin feat && echo edit > h.txt
		git worktree add --quiet "${wbW}" dev
		cd "${wbW}" || exit 1
		git rebase side || :
	) >/dev/null 2>&1
	fWbKept(){ [[ "$(git -C "${wbO}" rev-parse feat)" == "$(git -C "${wbO}" rev-parse dev)" && "$(git -C "${wbM}" branch --show-current)" == feat ]] && grep -qF 'h.txt' <<< "$(git -C "${wbM}" status --porcelain)" ;}
	fAssert "[dfjzp] br switch -q dev refuses while another worktree is rebasing dev, naming that folder" \
		bash -c "cd '${wbM}' && out=\"\$('${gitsby}' -q br switch dev 2>&1)\"; [[ \$? != 0 ]] && grep -qF \"'dev' is being rebased in another worktree\" <<< \"\${out}\" && grep -qF '${wbW}' <<< \"\${out}\""
	fAssert "[dfjzq] with nothing committed or pushed, and still on feat"  fWbKept
	( cd "${wbW}" && git rebase --abort && git bisect start dev main ) >/dev/null 2>&1
	fAssert "[dfjzr] and while it bisects dev, naming 'git bisect reset'" \
		bash -c "cd '${wbM}' && out=\"\$('${gitsby}' -q br switch dev 2>&1)\"; [[ \$? != 0 ]] && grep -qF \"'dev' is being bisected in another worktree\" <<< \"\${out}\" && grep -qF \"'git bisect reset'\" <<< \"\${out}\""
	fAssert "[dfjzs] with nothing committed or pushed then either"  fWbKept
	( cd "${wbW}" && git bisect reset && git checkout --quiet --detach ) >/dev/null 2>&1
	fAssert "[dfjzt] once that worktree is done with dev, br switch dev goes through and parks the edit" \
		bash -c "cd '${wbM}' && '${gitsby}' -q br switch dev >/dev/null 2>&1 && [[ \"\$(git branch --show-current)\" == dev ]] && git -C '${wbO}' cat-file -e feat:h.txt"

	## prune passes over a locked worktree, so one whose folder is gone keeps its branch after it.
	## The refusal named prune alone, and the next run refused the same way.
	local wlO="${work}/$1-wtlo.git" wlM="${work}/$1-wtlm" wlW="${work}/$1-wtl w"
	git init --quiet --bare -b main "${wlO}"
	git clone --quiet "${wlO}" "${wlM}" 2>/dev/null
	(
		cd "${wlM}" || exit 1
		echo one > f.txt && git add f.txt && git commit --quiet -m initial && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev && git checkout --quiet main
		git worktree add --quiet "${wlW}" dev && git worktree lock "${wlW}" && mv "${wlW}" "${wlW}-moved"
	) >/dev/null 2>&1
	fAssert "[dfkyq] br switch -q dev refuses for a locked worktree whose folder is gone, naming unlock then prune" \
		bash -c "cd '${wlM}' && out=\"\$('${gitsby}' -q br switch dev 2>&1)\"; [[ \$? != 0 ]] && grep -qF \"git worktree unlock '${wlW}'\" <<< \"\${out}\" && grep -qE '^ +git worktree prune\$' <<< \"\${out}\" && [[ \"\$(git branch --show-current)\" == main ]]"
	fAssert "[dfkyr] and once those 2 run, br switch dev goes through" \
		bash -c "cd '${wlM}' && git worktree unlock '${wlW}' && git worktree prune && '${gitsby}' -q br switch dev >/dev/null 2>&1 && [[ \"\$(git branch --show-current)\" == dev ]]"
	fStagedChecks "$1"

	## A command that still means something locally runs offline and says what it skipped; one
	## that exists to publish refuses before the plan. Its own throwaway origin, so the target is
	## main. 'offland' is published before the set-url, so it has an origin copy.
	local offOrigin="${work}/$1-offo.git"; local offb="${work}/$1-offlinebr"
	git init --quiet --bare -b main "${offOrigin}"
	git clone --quiet "${offOrigin}" "${offb}" 2>/dev/null
	(
		cd "${offb}"
		echo one > f.txt && git add --all && git commit --quiet -m "initial" && git push --quiet -u origin main
		git checkout --quiet -b offland && echo ol > ol.txt && git add --all && git commit --quiet -m "off work" && git push --quiet -u origin offland
		git checkout --quiet main && git remote set-url origin "${work}/nosuch-remote.git"
	)
	fAssert    "[dagg8] br create succeeds with an unreachable remote"  bash -c "cd '${offb}' && '${gitsby}' -q br create offfeat && [[ \"\$(git branch --show-current)\" == offfeat ]]"
	fAssertOut "[dagg9] and says the branch is local only"  "'offfeat2' is local only"  bash -c "cd '${offb}' && '${gitsby}' -q br create offfeat2 2>&1"
	fAssertOut "[dagga] and warns once, above the prompt"   'nothing will be pushed'   bash -c "cd '${offb}' && '${gitsby}' -q br switch offfeat 2>&1"
	fAssert    "[daggb] br switch succeeds with an unreachable remote"  bash -c "cd '${offb}' && '${gitsby}' -q br switch main && [[ \"\$(git branch --show-current)\" == main ]]"
	## The publishing commands refuse instead, and name what to do about it. Checked before the
	## land below, since that one leaves the tree clean and 'sync' needs something to refuse over.
	fAssertFail "[daggc] sync refuses with an unreachable remote"   bash -c "cd '${offb}' && echo s > s.txt && '${gitsby}' -q sync 'nope'"
	## Named per implementation: the scripts say 'update', the compiled build says 'pullcom' and
	## adds what offline changes about it - the pull is skipped, so only the commit half runs.
	fAssertOut  "[dbefv] and points at the command that commits"  "'[^']*(update|pullcom)'"   bash -c "cd '${offb}' && '${gitsby}' -q sync 'nope' 2>&1"
	fAssert     "[daggd] and it refused before committing anything"  bash -c "cd '${offb}' && git status --porcelain | grep -q 's.txt' && rm -f '${offb}/s.txt'"
	fAssertFail "[dagge] release refuses with an unreachable remote"  bash -c "cd '${offb}' && '${gitsby}' -q release v9.9.9"
	fAssertOut  "[daggf] and says so before cutting a tag"  "'release' has nothing left to do"  bash -c "cd '${offb}' && '${gitsby}' -q release v9.9.9 2>&1"
	fAssert     "[daggg] and no tag was cut"  bash -c "cd '${offb}' && ! git rev-parse -q --verify refs/tags/v9.9.9 >/dev/null"
	## A stub gh, because these two are about the offline refusal and nothing else. Without one they
	## depend on the box having gh installed: where it is missing, 'Not found in path: gh' comes
	## first, so the exit-code check passed for a reason that had nothing to do with being offline
	## and the message check failed. The stub never runs - the refusal is reached before it.
	local offBin="${work}/$1-offbin"; mkdir -p "${offBin}"
	fStub "${offBin}/gh" <<-'EOF'
		#!/usr/bin/env bash
		exit 0
	EOF
	fAssertFail "[daggh] pr create refuses with an unreachable remote"  bash -c "cd '${offb}' && PATH='${offBin}:${PATH}' '${gitsby}' -q br switch offfeat >/dev/null 2>&1; PATH='${offBin}:${PATH}' '${gitsby}' -q pr create 'T'"
	fAssertOut  "[daggj] and says which command needs origin"  "'pr create' has nothing left to do"  bash -c "cd '${offb}' && PATH='${offBin}:${PATH}' '${gitsby}' -q pr create 'T' 2>&1"
	## land offline: the merge is made locally, and origin's copy of the branch has to survive -
	## with the merge unpushed it is the only ref origin has to that work.
	fAssertOut "[daggk] br land leaves origin's copy of the branch alone"  "Leaving origin's 'offland' alone"  bash -c "cd '${offb}' && '${gitsby}' -q br switch offland >/dev/null 2>&1; '${gitsby}' -q br land 'Off land' 2>&1"
	fAssert    "[daggm] and the merge was made locally"     bash -c "cd '${offb}' && git log -1 --format=%s main | grep -q 'Off land'"
	fAssert    "[daggn] and the remote-tracking ref survived"  bash -c "cd '${offb}' && git show-ref --verify --quiet refs/remotes/origin/offland"

	## Offline messages have to be true: no claim of committed work with nothing to push, the
	## branch named, and a hotfix merge naming the recovery for the default branch.
	local om="${work}/$1-offmsg.git"; local omw="${work}/$1-offmsgw"
	git init --quiet --bare -b main "${om}"
	git clone --quiet "${om}" "${omw}" 2>/dev/null
	(
		cd "${omw}"
		echo one > f.txt && git add --all && git commit --quiet -m "initial" && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git checkout --quiet -b b1 && git push --quiet -u origin b1
		git remote set-url origin "${work}/nosuch-remote.git"
	)
	fAssertOut    "[daktt] an in-sync branch parks offline with nothing to push"  'Nothing to push'    bash -c "cd '${omw}' && '${gitsby}' -q br switch dev 2>&1"
	fAssertNotOut "[daktv] and no warning claims work awaits publishing"         'skipping the push'  bash -c "cd '${omw}' && git checkout --quiet b1 && '${gitsby}' -q br switch dev 2>&1"
	fAssertOut    "[daktw] an ahead branch's park warning names the branch"      "stays local on 'b1'"  bash -c "cd '${omw}' && git checkout --quiet b1 && echo w >> f.txt && '${gitsby}' -q br switch dev 2>&1"
	fAssert    "[daktx] br hotfix works offline"  bash -c "cd '${omw}' && git checkout --quiet main && '${gitsby}' -q br hotfix hx1 && [[ \"\$(git branch --show-current)\" == hotfix/hx1 ]]"
	fAssertOut "[dakty] an offline hotfix land names the branch its merge is stuck on"  "the merge to 'main' is local only - once online"  bash -c "cd '${omw}' && echo h >> f.txt && '${gitsby}' -q br land 'Hot fix' 2>&1"
	fAssert    "[daktz] and the back-merge still brought it to dev"  bash -c "cd '${omw}' && [[ \"\$(git branch --show-current)\" == dev ]] && git merge-base --is-ancestor main dev"

	## A paste line that names a branch, a path or a URL quotes it for the shell. Each is cut
	## from what gitsby printed and run through sh, where a bare ';' would end the command.
	local plO="${work}/$1-paste;o.git"; local plW="${work}/$1-pastew"; local plN="${work}/$1-pasten"
	git init --quiet --bare -b 'm;x' "${plO}"
	git clone --quiet "${plO}" "${plW}" 2>/dev/null
	(
		cd "${plW}" || exit 1
		echo one > f.txt && git add f.txt && git commit --quiet -m "initial" && git push --quiet -u origin 'm;x'
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git checkout --quiet -b 'o;b' && git push --quiet -u origin 'o;b' && git checkout --quiet dev && git branch --quiet -D 'o;b'
		git branch 'l;b'
	)
	git init --quiet -b main "${plN}"
	( cd "${plN}" || exit 1; echo n > n.txt && git add n.txt && git commit --quiet -m "initial" )
	## <folder> <sed script that prints the paste line> <pattern for the words sh hands gitsby> <gitsby args>...
	# shellcheck disable=SC2053  ## the want is a pattern
	fPasteReads(){ local dir="$1" pick="$2" want="$3" out="" line=""; shift 3
		out="$(cd "${dir}" && "${gitsby}" -q "$@" 2>&1)"
		line="$(sed -n "${pick}" <<< "${out}")"
		[[ -n "${line}" ]] && [[ "$(sh -c "${APP_NAME}() { printf '<%s>' \"\$@\"; }; ${line}")" == ${want} ]] ;}
	fAssert "[dfnew] br create of a branch here names its switch as one word"       fPasteReads "${plW}" 's/.* already exists; use: //p'             '<br><switch><l;b>'  br create 'l;b'
	fAssert "[dfnex] and of a branch on origin"                                    fPasteReads "${plW}" 's/.* already exists on origin; use: //p'   '<br><switch><o;b>'  br create 'o;b'
	fAssert "[dfney] br switch to no such branch names its create as one word"    fPasteReads "${plW}" 's/.* To create it: //p'                    '<br><create><n;b>'  br switch 'n;b'
	fAssert "[dfnez] repo connect to a repo with history names its clone"         fPasteReads "${plN}" "s/.*(\(${APP_NAME} repo clone .*\)), or reconcile.*/\1/p"  '<repo><clone><*paste;o.git>'  repo connect "${plO}"
	fAssert "[dfnf0] repo create of no owner/name names its connect as one word"  fPasteReads "${plN}" 's/.* For a remote that already exists: //p'  '<repo><connect><p;q>'  repo create 'p;q'
	( cd "${plW}" || exit 1; git checkout --quiet 'm;x' && "${gitsby}" -q br hotfix hz >/dev/null 2>&1 && echo h >> f.txt && git remote set-url origin "${work}/nosuch-remote.git" )
	fAssert "[dfnf1] an offline hotfix land names the switch to its target as one word"  fPasteReads "${plW}" "s/.* once online, '\(.*\)' then '${APP_NAME} sync'.*/\1/p"  '<br><switch><m;x>'  br land 'Hot fix'

	## ... and offline has to mean the same thing inside a compound command, or the flag saves
	## nothing there. Own throwaway origin, so the shared one keeps its history for later checks.
	local nfOrigin="${work}/$1-nfo.git"; local nfPeer="${work}/$1-nfa"; local nfWork="${work}/$1-nfb"
	git init --quiet --bare -b main "${nfOrigin}"
	git clone --quiet "${nfOrigin}" "${nfPeer}" 2>/dev/null
	( cd "${nfPeer}" && echo one > f.txt && git add --all && git commit --quiet -m "initial" && git push --quiet -u origin main )
	git clone --quiet "${nfOrigin}" "${nfWork}" 2>/dev/null
	( cd "${nfPeer}" && echo two >> f.txt && git commit --quiet -a -m "peer work" && git push --quiet )
	( cd "${nfWork}" && git rev-parse main > "${work}/$1-nfsha" )
	fAssert "[dadwg] br switch -NoFetch skips its pull"    bash -c "cd '${nfWork}' && '${gitsby}' -q -NoFetch br switch main && [[ \"\$(git rev-parse main)\" == \"\$(cat '${work}/$1-nfsha')\" ]]"
	fAssert "[dadwh] the same switch pulls when online"    bash -c "cd '${nfWork}' && '${gitsby}' -q br switch main && [[ \"\$(git rev-parse main)\" != \"\$(cat '${work}/$1-nfsha')\" ]]"

	## br prune: drops what's already merged, keeps everything else. Own throwaway origin, since
	## it deletes branches wholesale and the shared fixture still needs its history.
	local prOrigin="${work}/$1-pro.git"; local prWork="${work}/$1-prw"
	git init --quiet --bare -b main "${prOrigin}"
	git clone --quiet "${prOrigin}" "${prWork}" 2>/dev/null
	(
		cd "${prWork}"
		echo one > f.txt; git add --all; git commit --quiet -m "initial"; git push --quiet -u origin main
		git checkout --quiet -b dev; git push --quiet -u origin dev
		for b in landed abandoned; do
			git checkout --quiet -b "${b}" dev; echo "${b}" > "${b}.txt"; git add --all
			git commit --quiet -m "${b}"; git push --quiet -u origin "${b}"
		done
		git checkout --quiet -b wip dev; echo wip > wip.txt; git add --all
		git commit --quiet -m wip; git push --quiet -u origin wip
		git checkout --quiet dev
		git merge --quiet --no-ff landed    -m "merge landed"
		git merge --quiet --no-ff abandoned -m "merge abandoned"
		git push --quiet
	)
	## One call, not one per branch: eight branches were two thirds of everything this command
	## spawned. The plan has to say what the command runs, so both are one line - which is what
	## this asserts, since a per-branch plan would put 'landed' on a line of its own.
	fAssertPlan "[dadxn] br prune plans the merged branches, batched"  'git branch -D abandoned landed'  bash -c "cd '${prWork}' && '${gitsby}' -q br prune"
	fAssert     "[dadxp] merged branch gone locally"       bash -c "cd '${prWork}' && ! git show-ref --verify --quiet refs/heads/landed"
	fAssert     "[dadxq] the other merged one too"         bash -c "cd '${prWork}' && ! git show-ref --verify --quiet refs/heads/abandoned"
	fAssert     "[dadxr] merged branch gone on origin"     bash -c "cd '${prOrigin}' && ! git show-ref --verify --quiet refs/heads/landed"
	fAssert     "[dadxs] unmerged branch kept locally"     bash -c "cd '${prWork}' && git show-ref --verify --quiet refs/heads/wip"
	fAssert     "[dadxt] unmerged branch kept on origin"   bash -c "cd '${prOrigin}' && git show-ref --verify --quiet refs/heads/wip"
	fAssert     "[dadxv] protected branches kept"          bash -c "cd '${prWork}' && git show-ref --verify --quiet refs/heads/dev && git show-ref --verify --quiet refs/heads/main"
	fAssertOut  "[dadxw] and it says what it kept"  'Keeping \(not merged yet\): wip'  bash -c "cd '${prWork}' && '${gitsby}' -q br prune"
	fAssertOut  "[dadxx] nothing left to prune is a no-op"  'Nothing to prune'  bash -c "cd '${prWork}' && '${gitsby}' -q br prune"
	## The remote delete is batched too, and its own fixture: the run above pruned the one
	## before it, and a plan check has to actually run the command to see a plan.
	local prOrigin2="${work}/$1-pro2.git"; local prWork2="${work}/$1-prw2"
	git init --quiet --bare -b main "${prOrigin2}"
	git clone --quiet "${prOrigin2}" "${prWork2}" 2>/dev/null
	(
		cd "${prWork2}"
		echo one > f.txt; git add --all; git commit --quiet -m "initial"; git push --quiet -u origin main
		git checkout --quiet -b dev; git push --quiet -u origin dev
		for b in alpha beta; do
			git checkout --quiet -b "${b}" dev; echo "${b}" > "${b}.txt"; git add --all
			git commit --quiet -m "${b}"; git push --quiet -u origin "${b}"
		done
		git checkout --quiet dev
		git merge --quiet --no-ff alpha -m "merge alpha"
		git merge --quiet --no-ff beta  -m "merge beta"
		git push --quiet
	)
	fAssertPlan "[dbftp] and the remote delete is one call too"  'git push --force-with-lease origin --delete alpha beta'  bash -c "cd '${prWork2}' && '${gitsby}' -q br prune"
	fAssert     "[dbftq] both went from origin"  bash -c "cd '${prOrigin2}' && ! git show-ref --verify --quiet refs/heads/alpha && ! git show-ref --verify --quiet refs/heads/beta"
	## Batched all the way through, the survey and the delete-time re-check included: the same
	## prune over two merged branches and over six starts git the same number of times.
	local pcBin="${work}/$1-pcbin" pcDir="" pcN=0 pcI=0
	mkdir -p "${pcBin}"
	## git starts git for its own helpers, with this directory still first on PATH; count only
	## what gitsby starts.
	fStub "${pcBin}/git" <<-EOF
		#!/usr/bin/env bash
		[[ -n "\${PC_INNER:-}" ]] || echo "\$*" >> "\${PC_LOG}"
		PC_INNER=1 exec "$(command -v git)" "\$@"
	EOF
	for pcN in 2 6; do
		pcDir="${work}/$1-pc${pcN}"
		git init --quiet --bare -b main "${pcDir}/origin.git"
		git clone --quiet "${pcDir}/origin.git" "${pcDir}/c" 2>/dev/null
		(
			cd "${pcDir}/c" || exit 1
			echo one > f.txt; git add --all; git commit --quiet -m "initial"; git push --quiet -u origin main
			git checkout --quiet -b dev; git push --quiet -u origin dev
			for ((pcI = 1; pcI <= pcN; pcI++)); do
				git checkout --quiet -b "b${pcI}" dev; echo "${pcI}" > "b${pcI}.txt"; git add --all
				git commit --quiet -m "b${pcI}"; git push --quiet -u origin "b${pcI}"
				git checkout --quiet dev; git merge --quiet --no-ff "b${pcI}" -m "merge b${pcI}"
			done
			git push --quiet
		)
		( cd "${pcDir}/c" && PC_LOG="${pcDir}/git.log" PATH="${pcBin}:${PATH}" "${gitsby}" -q br prune ) > "${pcDir}/out" 2>&1 || true
	done
	fAssert     "[dd5c0] br prune starts git as often for six merged branches as for two" \
		bash -c "grep -q 'Pruned 6 local, 6 on origin' '${work}/$1-pc6/out' && [[ \"\$(wc -l < '${work}/$1-pc2/git.log')\" == \"\$(wc -l < '${work}/$1-pc6/git.log')\" ]]"
	fAssert     "[dadxy] br clean aliases br prune"        bash -c "cd '${prWork}' && '${gitsby}' -q br clean"
	fAssertFail "[dadxz] br prune with an argument rejected"  bash -c "cd '${prWork}' && '${gitsby}' -q br prune wip"
	fAssertFail "[dady0] the internal br-prune token rejected"  bash -c "cd '${prWork}' && '${gitsby}' -q br-prune"
	## The branch you're standing on can't be deleted out from under you, merged or not.
	( cd "${prWork}" && git checkout --quiet -b standing dev && git push --quiet -u origin standing )
	fAssert     "[dady1] current branch survives its own prune"  bash -c "cd '${prWork}' && '${gitsby}' -q br prune; git -C '${prWork}' show-ref --verify --quiet refs/heads/standing"
	## And it must say WHY nothing happened - "no branch is merged" would be false here.
	fAssertOut  "[dadyv] and the output says why"  "switch off it to prune it"  bash -c "cd '${prWork}' && '${gitsby}' -q br prune"
	## A merge that hasn't reached origin means origin still has the only ref to that work:
	## the local branch may go, the remote copy may not.
	(
		cd "${prWork}"
		git checkout --quiet dev
		git checkout --quiet -b unpushed dev; echo u > u.txt; git add --all
		git commit --quiet -m unpushed; git push --quiet -u origin unpushed
		git checkout --quiet dev; git merge --quiet --no-ff unpushed -m "merge unpushed"
	)
	fAssert "[dady2] local branch pruned on an unpushed merge"  bash -c "cd '${prWork}' && '${gitsby}' -q -NoFetch br prune && ! git show-ref --verify --quiet refs/heads/unpushed"
	fAssert "[dady3] but origin keeps its copy"                bash -c "cd '${prOrigin}' && git show-ref --verify --quiet refs/heads/unpushed"
	## A branch that was never pushed has no upstream, so 'git branch -d' checks it against HEAD
	## and refuses from anywhere else, however merged it is. Standing off the target on purpose.
	(
		cd "${prWork}"
		git checkout --quiet dev
		git checkout --quiet -b localonly dev; echo lo > lo.txt; git add --all; git commit --quiet -m localonly
		git checkout --quiet dev; git merge --quiet --no-ff localonly -m "merge localonly"; git push --quiet
		git checkout --quiet wip
	)
	fAssertOut "[dadyd] merged local-only branch pruned, and counted"  'Pruned 1 local, 0 on origin'  bash -c "cd '${prWork}' && '${gitsby}' -q br prune"
	fAssert    "[dadye] the local-only branch is gone"          bash -c "cd '${prWork}' && ! git show-ref --verify --quiet refs/heads/localonly"
	fAssert    "[dadyf] pruned from a branch that doesn't contain it"  bash -c "cd '${prWork}' && [[ \"\$(git branch --show-current)\" == wip ]]"
	## The deletes go in one call, and git deletes what it can and still exits nonzero for the rest -
	## a branch checked out in another worktree, most often. Returning that ended the run with some
	## branches already deleted, origin untouched, and no count printed at all.
	(
		cd "${prWork}"
		git checkout --quiet dev
		for prHeld in held goes; do
			git checkout --quiet -b "${prHeld}" dev; echo "${prHeld}" > "${prHeld}.txt"
			git add --all; git commit --quiet -m "${prHeld}"; git push --quiet -u origin "${prHeld}"
		done
		git checkout --quiet dev
		git merge --quiet --no-ff held -m "merge held"; git merge --quiet --no-ff goes -m "merge goes"
		git push --quiet
		git checkout --quiet wip
		git worktree add --quiet "${work}/$1-prune-held" held
	)
	fAssertOut "[dbfvq] a branch git can't delete doesn't stop the prune"  'Pruned 1 local, 1 on origin' \
		bash -c "cd '${prWork}' && '${gitsby}' -q br prune 2>&1"
	fAssertOut "[dbfvr] and it names the one it couldn't"  "Couldn't delete held here"  bash -c "cd '${prWork}' && '${gitsby}' -q br prune 2>&1"
	fAssert    "[dbfvs] the deletable one still went"      bash -c "cd '${prWork}' && ! git show-ref --verify --quiet refs/heads/goes"
	fAssert    "[dbfvt] and origin keeps the held branch"  bash -c "cd '${prOrigin}' && git show-ref --verify --quiet refs/heads/held"
	( cd "${prWork}" && git worktree remove --force "${work}/$1-prune-held" >/dev/null 2>&1 || true )
	## The remote half is decided from the local copy of origin, which is only as new as the last
	## fetch. So origin is asked right before the push, and each delete is leased on the value the
	## plan tested. A second clone moves things behind the first one's back. Each run's output is
	## kept in a file, since running prune again would find nothing left to prune.
	local pnOrigin="${work}/$1-pno.git"; local pnA="${work}/$1-pna"; local pnB="${work}/$1-pnb"
	local pnBranch="" pnWait=0
	git init --quiet --bare -b main "${pnOrigin}"
	git clone --quiet "${pnOrigin}" "${pnA}" 2>/dev/null
	(
		cd "${pnA}"
		echo one > f.txt; git add --all; git commit --quiet -m "initial"; git push --quiet -u origin main
		git checkout --quiet -b dev; git push --quiet -u origin dev
	)
	git clone --quiet "${pnOrigin}" "${pnB}" 2>/dev/null
	## Someone pushes to one of two merged branches after this clone's last fetch.
	(
		cd "${pnA}"
		for pnBranch in moved plain; do
			git checkout --quiet -b "${pnBranch}" dev; echo "${pnBranch}" > "${pnBranch}.txt"; git add --all
			git commit --quiet -m "${pnBranch}"; git push --quiet -u origin "${pnBranch}"
		done
		git checkout --quiet dev
		git merge --quiet --no-ff moved -m "merge moved"; git merge --quiet --no-ff plain -m "merge plain"
		git push --quiet
	)
	(
		cd "${pnB}"
		git fetch --quiet; git checkout --quiet moved; echo more >> moved.txt
		git commit --quiet -am "more"; git push --quiet; git rev-parse moved > "${work}/$1-pn1moved"
	)
	git -C "${pnA}" rev-parse refs/remotes/origin/plain > "${work}/$1-pn1plain"
	( cd "${pnA}" && GIT_TRACE="${work}/$1-pn1.trace" "${gitsby}" -q -NoFetch br prune ) > "${work}/$1-pn1.out" 2>&1 || true
	fAssert    "[dcmh8] br prune --no-fetch keeps a branch origin has moved past" \
		bash -c "[[ \"\$(git -C '${pnOrigin}' rev-parse refs/heads/moved)\" == \"\$(cat '${work}/$1-pn1moved')\" ]]"
	fAssert    "[dcmh9] and still deletes the one origin hasn't moved"  bash -c "! git -C '${pnOrigin}' show-ref --verify --quiet refs/heads/plain"
	fAssertOut "[dcmha] and says origin's copy changed"  'have changed since this clone last fetched'  cat "${work}/$1-pn1.out"
	fAssertOut "[dcmhb] and counts only what it deleted there"  'Pruned 1 local, 1 on origin'  cat "${work}/$1-pn1.out"
	fAssert    "[dcmhc] the delete is leased on the value that was checked" \
		bash -c "grep -qF -- \"--force-with-lease=refs/heads/plain:\$(cat '${work}/$1-pn1plain')\" '${work}/$1-pn1.trace'"
	fAssert    "[dcnm7] and keeps the moved branch here too"  bash -c "git -C '${pnA}' show-ref --verify --quiet refs/heads/moved"
	## The warning says a second run takes a fresh look. Once the new commit is merged on origin,
	## that run has to find the branch and clear both copies.
	(
		cd "${pnB}"
		git checkout --quiet dev; git pull --quiet --ff-only
		git merge --quiet --no-ff moved -m "merge moved again"; git push --quiet
	)
	( cd "${pnA}" && "${gitsby}" -q br prune ) > "${work}/$1-pn1b.out" 2>&1 || true
	fAssert    "[dcnm8] and a second run, as the warning says, clears it once merged" \
		bash -c "! git -C '${pnA}' show-ref --verify --quiet refs/heads/moved && ! git -C '${pnOrigin}' show-ref --verify --quiet refs/heads/moved"
	git -C "${pnA}" pull --quiet --ff-only
	## Someone already deleted one of them on origin. A batched delete with one missing ref sends
	## none of them.
	(
		cd "${pnA}"
		for pnBranch in gone stays; do
			git checkout --quiet -b "${pnBranch}" dev; echo "${pnBranch}" > "${pnBranch}.txt"; git add --all
			git commit --quiet -m "${pnBranch}"; git push --quiet -u origin "${pnBranch}"
		done
		git checkout --quiet dev
		git merge --quiet --no-ff gone -m "merge gone"; git merge --quiet --no-ff stays -m "merge stays"
		git push --quiet
	)
	git -C "${pnB}" push --quiet origin --delete gone
	( cd "${pnA}" && "${gitsby}" -q -NoFetch br prune ) > "${work}/$1-pn2.out" 2>&1 || true
	fAssert    "[dcmhd] a branch already gone from origin doesn't stop the other deletes"  bash -c "! git -C '${pnOrigin}' show-ref --verify --quiet refs/heads/stays"
	fAssertOut "[dcmhe] and it says which one was already gone"  'Already gone from origin: gone'  cat "${work}/$1-pn2.out"
	fAssertOut "[dcmhf] and leaves it out of the count"  'Pruned 2 local, 1 on origin'  cat "${work}/$1-pn2.out"
	## Merged and never pushed, so nothing goes to origin and origin is not asked.
	(
		cd "${pnA}"
		git checkout --quiet -b solo dev; echo solo > solo.txt; git add --all; git commit --quiet -m solo
		git checkout --quiet dev; git merge --quiet --no-ff solo -m "merge solo"; git push --quiet
	)
	( cd "${pnA}" && GIT_TRACE="${work}/$1-pn3.trace" "${gitsby}" -q -NoFetch br prune ) > "${work}/$1-pn3.out" 2>&1 || true
	fAssert    "[dcmhg] origin isn't asked when nothing goes there" \
		bash -c "! git -C '${pnA}' show-ref --verify --quiet refs/heads/solo && [[ -s '${work}/$1-pn3.trace' ]] && ! grep -qF 'ls-remote' '${work}/$1-pn3.trace'"
	## A tag with a branch's name, here and on origin. Origin matches a short name against its tags
	## too, and git shortens the branch here to 'heads/amb'.
	(
		cd "${pnA}"
		for pnBranch in amb other; do
			git checkout --quiet -b "${pnBranch}" dev; echo "${pnBranch}" > "${pnBranch}.txt"; git add --all
			git commit --quiet -m "${pnBranch}"; git push --quiet -u origin "${pnBranch}"
		done
		git checkout --quiet dev
		git merge --quiet --no-ff amb -m "merge amb"; git merge --quiet --no-ff other -m "merge other"
		git push --quiet; git tag amb dev; git push --quiet origin refs/tags/amb
	)
	( cd "${pnA}" && "${gitsby}" -q -NoFetch br prune ) > "${work}/$1-pn6.out" 2>&1 || true
	fAssert    "[dcnm9] a tag with a branch's name doesn't stop br prune's deletes" \
		bash -c "! git -C '${pnOrigin}' show-ref --verify --quiet refs/heads/amb && ! git -C '${pnOrigin}' show-ref --verify --quiet refs/heads/other"
	fAssert    "[dcnma] and leaves the tag"  bash -c "git -C '${pnOrigin}' show-ref --verify --quiet refs/tags/amb"
	fAssertOut "[dcnmb] and deletes both here too"  'Pruned 2 local, 2 on origin'  cat "${work}/$1-pn6.out"
	## git merge reads a tag ahead of a branch with the same name. Merging the tag leaves the
	## branch's commit out, and the delete after it takes origin's only copy.
	(
		cd "${pnA}"
		git checkout --quiet -b tagged dev; echo tagged > tagged.txt; git add --all
		git commit --quiet -m tagged; git push --quiet -u origin tagged; git tag tagged dev
		git rev-parse refs/heads/tagged > "${work}/$1-pn7tip"
	)
	( cd "${pnA}" && GIT_TRACE="${work}/$1-pn7.trace" "${gitsby}" -q -NoFetch br merge "merge tagged" ) > "${work}/$1-pn7.out" 2>&1 || true
	fAssert    "[dcnmc] br merge merges the branch, not a tag with its name" \
		bash -c "git -C '${pnOrigin}' merge-base --is-ancestor \"\$(cat '${work}/$1-pn7tip')\" refs/heads/dev"
	fAssert    "[dcnmd] and deletes origin's copy, leased on the tip it merged" \
		bash -c "! git -C '${pnOrigin}' show-ref --verify --quiet refs/heads/tagged && grep -qF -- \"--force-with-lease=refs/heads/tagged:\$(cat '${work}/$1-pn7tip')\" '${work}/$1-pn7.trace'"
	## The merge push and origin's delete go as 1 atomic push, leased on the merged tip, and origin
	## isn't asked first.
	(
		cd "${pnA}"
		git checkout --quiet -b atom dev; echo atom > atom.txt; git add --all
		git commit --quiet -m atom; git push --quiet -u origin atom
		git rev-parse refs/heads/atom > "${work}/$1-pn11tip"
	)
	( cd "${pnA}" && GIT_TRACE="${work}/$1-pn11.trace" "${gitsby}" -q br merge "merge atom" ) > "${work}/$1-pn11.out" 2>&1 || true
	fAssert    "[df06m] br merge pushes the merge and deletes origin's copy in 1 atomic push" \
		bash -c "! git -C '${pnOrigin}' show-ref --verify --quiet refs/heads/atom && git -C '${pnOrigin}' log -1 --format=%s refs/heads/dev | grep -qx 'merge atom' && [[ \$(grep -c 'built-in: git push' '${work}/$1-pn11.trace') == 1 ]] && grep -qF -- \"push --atomic --force-with-lease=refs/heads/atom:\$(cat '${work}/$1-pn11tip')\" '${work}/$1-pn11.trace'"
	fAssert    "[df06n] and doesn't ask origin about the branch first"  bash -c "[[ -s '${work}/$1-pn11.trace' ]] && ! grep -qF 'ls-remote' '${work}/$1-pn11.trace'"
	fAssertOut "[df06p] and its plan names the 1 push"  "^ +git push --atomic \\(the merge, and the leased delete of origin's 'atom'\\) \\*\$"  cat "${work}/$1-pn11.out"
	## A clone with no local dev yet: the checkout makes it, tracking origin's, so the plan says
	## the same 1 push the run makes.
	local pnC="${work}/$1-pnc"
	git clone --quiet "${pnOrigin}" "${pnC}" 2>/dev/null
	( cd "${pnC}" && git checkout --quiet --no-track -b atom2 origin/dev && echo atom2 > atom2.txt && git add --all && git commit --quiet -m atom2 && git push --quiet -u origin atom2 )
	( cd "${pnC}" && ! git show-ref --verify --quiet refs/heads/dev && GIT_TRACE="${work}/$1-pn12.trace" "${gitsby}" -q br merge "merge atom2" ) > "${work}/$1-pn12.out" 2>&1 || true
	fAssertOut "[dfg33] br merge with no local target yet plans the 1 atomic push"  "^ +git push --atomic \\(the merge, and the leased delete of origin's 'atom2'\\) \\*\$"  cat "${work}/$1-pn12.out"
	fAssert    "[dfg34] and makes just that push, with no second delete in the plan" \
		bash -c "[[ \$(grep -c 'built-in: git push' '${work}/$1-pn12.trace') == 1 ]] && ! grep -qF -- '--force-with-lease origin --delete atom2' '${work}/$1-pn12.out' && ! git -C '${pnOrigin}' show-ref --verify --quiet refs/heads/atom2"
	git -C "${pnA}" pull --quiet --ff-only
	## Someone else pushes to the branch, and br merge --no-fetch never pulls it in. Origin's copy
	## is then the only ref to that commit.
	(
		cd "${pnA}"
		git checkout --quiet -b shared dev; echo shared > shared.txt; git add --all
		git commit --quiet -m shared; git push --quiet -u origin shared
	)
	(
		cd "${pnB}"
		git fetch --quiet; git checkout --quiet shared; echo more >> shared.txt
		git commit --quiet -am "more"; git push --quiet; git rev-parse shared > "${work}/$1-pn8shared"
	)
	( cd "${pnA}" && "${gitsby}" -q -NoFetch br merge "merge shared" ) > "${work}/$1-pn8.out" 2>&1 || true
	fAssert    "[dcnme] br merge --no-fetch keeps its branch on origin after someone else pushed to it" \
		bash -c "[[ \"\$(git -C '${pnOrigin}' rev-parse refs/heads/shared)\" == \"\$(cat '${work}/$1-pn8shared')\" ]]"
	fAssert    "[dcnmf] and still merges and pushes what it had"  bash -c "git -C '${pnOrigin}' log -1 --format=%s refs/heads/dev | grep -q 'merge shared'"
	fAssertOut "[dcnmg] and names what brings the commit in"  "has commits this merge doesn't; left it alone - '[^']*br switch shared' without --no-fetch, then '[^']*br merge'"  cat "${work}/$1-pn8.out"
	( cd "${pnA}" && "${gitsby}" -q br switch shared && "${gitsby}" -q br merge "merge shared again" ) > "${work}/$1-pn8b.out" 2>&1 || true
	fAssert    "[dcnmh] and that advice, followed, brings it in and clears origin's copy" \
		bash -c "git -C '${pnOrigin}' merge-base --is-ancestor \"\$(cat '${work}/$1-pn8shared')\" refs/heads/dev && ! git -C '${pnOrigin}' show-ref --verify --quiet refs/heads/shared"
	## Someone else already deleted the branch on origin, and --no-fetch still has its copy here.
	## There is nothing left to delete, which is not a failure.
	local pnRc=0
	(
		cd "${pnA}"
		git checkout --quiet -b vanish dev; echo vanish > vanish.txt; git add --all
		git commit --quiet -m vanish; git push --quiet -u origin vanish
	)
	git -C "${pnB}" push --quiet origin --delete vanish
	( cd "${pnA}" && "${gitsby}" -q -NoFetch br merge "merge vanish" ) > "${work}/$1-pn10.out" 2>&1 || pnRc=$?
	fAssert    "[dd5c1] br merge carries on when its branch is already gone from origin"  test "${pnRc}" = 0
	fAssertOut "[dd5c2] and says so"  'Already gone from origin: vanish'  cat "${work}/$1-pn10.out"
	fAssert    "[dd5c3] and the merge reached origin"  bash -c "git -C '${pnOrigin}' log -1 --format=%s refs/heads/dev | grep -qx 'merge vanish'"
	## br merge deletes the branch its park push went to. A branch can track one of another name
	## while origin still has an older one of its own name, and the delete used to name that one.
	local mfO="${work}/$1-mfo.git" mfS="${work}/$1-mfs.git" mfA="${work}/$1-mfa"
	git init --quiet --bare -b main "${mfO}"
	git init --quiet --bare -b main "${mfS}"
	git clone --quiet "${mfO}" "${mfA}" 2>/dev/null
	(
		cd "${mfA}" || exit 1
		echo one > f.txt && git add --all && git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git push --quiet origin dev:refs/heads/far dev:refs/heads/far-up dev:refs/heads/far2-up
		git fetch --quiet && git rev-parse origin/far > "${work}/$1-mffar"
		git switch --quiet -c far --track origin/far-up && git config push.default upstream
		echo far > far.txt && git add far.txt && git commit --quiet -m "far work"
	)
	( cd "${mfA}" && "${gitsby}" -q br merge "merge far" ) > "${work}/$1-mf1.out" 2>&1 || true
	fAssert    "[dfhfw] br merge on a branch tracking one of another name deletes that one from origin, once the merge is there" \
		bash -c "! git -C '${mfO}' show-ref --verify --quiet refs/heads/far-up && git -C '${mfO}' log -1 --format=%s refs/heads/dev | grep -qx 'merge far'"
	fAssert    "[dfhfx] and leaves origin's older branch of its own name as it was, with no warning about it" \
		bash -c "[[ \"\$(git -C '${mfO}' rev-parse refs/heads/far)\" == \"\$(cat '${work}/$1-mffar')\" ]] && ! grep -qF \"has commits this merge doesn't\" '${work}/$1-mf1.out'"
	fAssertOut "[dfhfy] and its plan names the delete of that one"  "^ +git push --atomic \\(the merge, and the leased delete of origin's 'far-up'\\) \\*\$"  cat "${work}/$1-mf1.out"
	( cd "${mfA}" && git rev-parse origin/dev > "${work}/$1-mfdev" && git switch --quiet -c fard --track origin/dev )
	fAssert    "[dfhfz] one whose push lands on dev refuses before the plan, with nothing to push, and origin's dev stays" \
		bash -c "cd '${mfA}' && out=\"\$('${gitsby}' -q br merge 2>&1)\"; [[ \$? != 0 ]] && grep -qF \"would delete origin's 'dev'\" <<< \"\${out}\" && [[ \"\$(git -C '${mfO}' rev-parse refs/heads/dev)\" == \"\$(cat '${work}/$1-mfdev')\" && \"\$(git branch --show-current)\" == fard ]]"
	( cd "${mfA}" && git config --unset push.default && git switch --quiet -c far2 --track origin/far2-up )
	fAssert    "[dfhg0] under push.default=simple one refuses, with nothing to push, naming the way to publish it under its own name" \
		bash -c "cd '${mfA}' && out=\"\$('${gitsby}' -q br merge 2>&1)\"; [[ \$? != 0 ]] && grep -qF 'git branch --unset-upstream' <<< \"\${out}\" && git -C '${mfO}' show-ref --verify --quiet refs/heads/far2-up && [[ \"\$(git branch --show-current)\" == far2 ]]"
	(
		cd "${mfA}" || exit 1
		git checkout --quiet dev && git remote add second "${mfS}" && git switch --quiet -c farsec dev && git push --quiet -u second farsec
		echo s > s.txt && git add s.txt && git commit --quiet -m "second work"
	)
	fAssert    "[dfhg1] an upstream on another remote refuses, with nothing pushed" \
		bash -c "cd '${mfA}' && out=\"\$('${gitsby}' -q br merge 2>&1)\"; [[ \$? != 0 ]] && grep -qF \"pushes to the remote 'second'\" <<< \"\${out}\" && [[ \"\$(git -C '${mfS}' rev-parse farsec)\" != \"\$(git rev-parse farsec)\" && \"\$(git -C '${mfO}' rev-parse refs/heads/dev)\" == \"\$(cat '${work}/$1-mfdev')\" ]]"
	## Commits made on dev itself go out with br merge's push of dev. sync there asks for --direct,
	## so br merge warns above the prompt, and -q refuses. A merge left on dev doesn't count.
	(
		cd "${mfA}" || exit 1
		git checkout --quiet dev && echo direct > direct.txt && git add direct.txt && git commit --quiet -m "direct on dev"
		git switch --quiet --no-track -c ownf origin/dev && echo own > own.txt && git add own.txt && git commit --quiet -m own && git push --quiet -u origin ownf
	)
	fAssert    "[dfhg2] br merge -q refuses while dev has a commit of its own to push, naming both ways off" \
		bash -c "cd '${mfA}' && out=\"\$('${gitsby}' -q br merge 2>&1)\"; [[ \$? != 0 ]] && grep -qF \"'dev' has commits of its own\" <<< \"\${out}\" && grep -qF \"'git branch <branch-name> dev', then 'git branch -f dev origin/dev'\" <<< \"\${out}\" && grep -qF \"br switch dev', then '\" <<< \"\${out}\" && grep -qF \"sync --direct'\" <<< \"\${out}\" && [[ \"\$(git -C '${mfO}' rev-parse refs/heads/dev)\" == \"\$(cat '${work}/$1-mfdev')\" && \"\$(git branch --show-current)\" == ownf ]]"
	if ((hasPty)); then
		fAssertOut "[dfhg3] asked in person, br merge warns above the prompt"  "WARNING: 'dev' has commits of its own that origin doesn't" \
			fAnswerPrompt n "cd '${mfA}' && '${gitsby}' br merge"
	else
		fSkipBlock "the br merge warning above the prompt (no pty)"
	fi
	fAssert    "[dfhg4] the way off it names keeps the commit on a branch, and br merge then goes through without it" \
		bash -c "cd '${mfA}' && git branch ownmoved dev && git branch -f dev origin/dev && '${gitsby}' -q br merge 'merge ownf' && git -C '${mfO}' log -1 --format=%s refs/heads/dev | grep -qx 'merge ownf' && ! git -C '${mfO}' merge-base --is-ancestor \"\$(git rev-parse ownmoved)\" refs/heads/dev && git log -1 --format=%s ownmoved | grep -qx 'direct on dev'"
	(
		cd "${mfA}" || exit 1
		git checkout --quiet dev && git switch --quiet -c side && echo side > side.txt && git add side.txt && git commit --quiet -m side
		git checkout --quiet dev && git merge --quiet --no-ff side -m "merge side"
		git switch --quiet -c ownf2 && echo own2 > own2.txt && git add own2.txt && git commit --quiet -m own2
	)
	fAssert    "[dfhg5] a merge left on dev needs no ask, and goes out with br merge -q" \
		bash -c "cd '${mfA}' && '${gitsby}' -q br merge 'merge ownf2' && git -C '${mfO}' log --format=%s refs/heads/dev | grep -qx 'merge side'"
	(
		cd "${mfA}" || exit 1
		git checkout --quiet dev && echo again > again.txt && git add again.txt && git commit --quiet -m "direct again"
		git switch --quiet -c hotfix/mfix main && echo fix > fix.txt && git add fix.txt && git commit --quiet -m fix
		git rev-parse origin/main > "${work}/$1-mfmain"
	)
	fAssert    "[dfhg6] a hotfix's br merge -q refuses too when its back-merge would push dev's own commit, with main kept" \
		bash -c "cd '${mfA}' && out=\"\$('${gitsby}' -q br merge 2>&1)\"; [[ \$? != 0 ]] && grep -qF \"'dev' has commits of its own\" <<< \"\${out}\" && [[ \"\$(git -C '${mfO}' rev-parse refs/heads/main)\" == \"\$(cat '${work}/$1-mfmain')\" && \"\$(git branch --show-current)\" == hotfix/mfix ]]"
	## Moved while the prompt waits, off anything in dev: the delete-time re-check keeps it, and
	## keeping it has to hold for origin's copy too.
	if ((hasPty)); then
		(
			cd "${pnA}"
			git checkout --quiet -b stray dev; echo stray > stray.txt; git add --all
			git commit --quiet -m stray; git push --quiet -u origin stray
			git checkout --quiet dev; git merge --quiet --no-ff stray -m "merge stray"; git push --quiet
			git commit-tree -p dev -m "off dev" "dev^{tree}" > "${work}/$1-pn11off"
		)
		: > "${work}/$1-pn11.out"
		# shellcheck disable=SC2094  ## the poll reads the file script is writing, on purpose.
		{
			for ((pnWait = 0; pnWait < 100; pnWait++)); do
				grep -qF 'Continue?' "${work}/$1-pn11.out" && break
				sleep 0.1
			done
			git -C "${pnA}" update-ref refs/heads/stray "$(cat "${work}/$1-pn11off")" >/dev/null 2>&1
			echo y
		} | script -qec "cd '${pnA}' && '${gitsby}' br prune" /dev/null > "${work}/$1-pn11.out" 2>&1 || true
		fAssertOut "[dd5c4] a branch moved off dev during the prompt is kept"  "'stray' is no longer contained"  cat "${work}/$1-pn11.out"
		fAssert    "[dd5c5] and kept here"  bash -c "[[ \"\$(git -C '${pnA}' rev-parse refs/heads/stray)\" == \"\$(cat '${work}/$1-pn11off')\" ]]"
		fAssert    "[dd5c6] and on origin"  bash -c "git -C '${pnOrigin}' show-ref --verify --quiet refs/heads/stray"
	else
		fSkipBlock "br prune with a branch moved during the prompt (no pty)"
	fi
	## With the fetch on, someone pushes while the prompt waits. The second clone's output is kept
	## off the pipe, since everything on it is typed at the prompt.
	if ((hasPty)); then
		(
			cd "${pnA}"
			git checkout --quiet -b late dev; echo late > late.txt; git add --all
			git commit --quiet -m late; git push --quiet -u origin late
			git checkout --quiet dev; git merge --quiet --no-ff late -m "merge late"; git push --quiet
		)
		: > "${work}/$1-pn4.out"
		# shellcheck disable=SC2094  ## the poll reads the file script is writing, on purpose.
		{
			for ((pnWait = 0; pnWait < 100; pnWait++)); do
				grep -qF 'Continue?' "${work}/$1-pn4.out" && break
				sleep 0.1
			done
			(
				cd "${pnB}"
				git fetch --quiet; git checkout --quiet late; echo more >> late.txt
				git commit --quiet -am "more"; git push --quiet; git rev-parse late > "${work}/$1-pn4late"
			) >/dev/null 2>&1
			echo y
		} | script -qec "cd '${pnA}' && '${gitsby}' br prune" /dev/null > "${work}/$1-pn4.out" 2>&1 || true
		fAssert "[dcmhh] a branch moved on origin during the prompt is kept" \
			bash -c "[[ \"\$(git -C '${pnOrigin}' rev-parse refs/heads/late)\" == \"\$(cat '${work}/$1-pn4late')\" ]]"
	else
		fSkipBlock "br prune with origin moved during the prompt (no pty)"
	fi
	## Last, since origin goes away for it: renamed rather than removed, and put back after.
	(
		cd "${pnA}"
		git checkout --quiet -b far dev; echo far > far.txt; git add --all
		git commit --quiet -m far; git push --quiet -u origin far
		git checkout --quiet dev; git merge --quiet --no-ff far -m "merge far"; git push --quiet
	)
	mv "${pnOrigin}" "${pnOrigin}.away"
	( cd "${pnA}" && "${gitsby}" -q -NoFetch br prune ) > "${work}/$1-pn5.out" 2>&1 || true
	mv "${pnOrigin}.away" "${pnOrigin}"
	## 'late' is still here when there is a pty, since a copy moved on origin keeps its local branch.
	fAssertOut    "[dcmhj] br prune --no-fetch puts off origin's deletes when it can't reach origin"  "left origin's copies of ([^ ]+, )*far(, [^ ]+)* alone"  cat "${work}/$1-pn5.out"
	fAssertNotOut "[dcmhk] and doesn't blame the branch"  'already gone'  cat "${work}/$1-pn5.out"
	fAssert       "[dcmhm] and still deletes the local branch without origin"  bash -c "! git -C '${pnA}' show-ref --verify --quiet refs/heads/far"
	fAssert       "[dcnmj] and the delete it names, typed as shown once origin is back, clears origin's copy" \
		bash -c "cd '${pnA}' && line=\"\$(grep -E '^ +git push .*refs/heads/far\$' '${work}/$1-pn5.out')\" && [[ -n \"\${line}\" ]] && bash -c \"\${line}\" >/dev/null 2>&1 && ! git -C '${pnOrigin}' show-ref --verify --quiet refs/heads/far"
	## br merge with origin unreachable says br prune clears origin's copy later. Prune looks for
	## what to clear among local branches, so the branch has to stay here too.
	(
		cd "${pnA}"
		git checkout --quiet -b later dev; echo later > later.txt; git add --all
		git commit --quiet -m later; git push --quiet -u origin later
	)
	mv "${pnOrigin}" "${pnOrigin}.away"
	( cd "${pnA}" && "${gitsby}" -q br merge "merge later" ) > "${work}/$1-pn9.out" 2>&1 || true
	mv "${pnOrigin}.away" "${pnOrigin}"
	fAssertOut "[dcnmk] br merge offline names br prune for origin's copy"  "Leaving origin's 'later' alone.*br prune' deletes both"  cat "${work}/$1-pn9.out"
	( cd "${pnA}" && "${gitsby}" -q sync "publish later" && "${gitsby}" -q br prune ) > "${work}/$1-pn9b.out" 2>&1 || true
	fAssertNotOut "[ddj6w] publishing that merge from dev needs no --direct"  'straight to'  cat "${work}/$1-pn9b.out"
	fAssert    "[dcnmm] and once online, sync then br prune clears both" \
		bash -c "! git -C '${pnA}' show-ref --verify --quiet refs/heads/later && ! git -C '${pnOrigin}' show-ref --verify --quiet refs/heads/later"

	## clone: derives the dir, checks out dev when the repo has one, no-op re-run, collision guards
	local cl="${work}/$1-clone"
	mkdir -p "${cl}"
	fAssert "[dab8a] repo clone runs"                bash -c "cd '${cl}' && '${gitsby}' -q repo clone '${origin}' cl1"
	fAssert "[dab8b] repo clone checked out dev"     bash -c "cd '${cl}/cl1' && [[ \"\$(git branch --show-current)\" == dev ]]"
	fAssert "[dab8c] repo clone again (already cloned) ok"  bash -c "cd '${cl}' && '${gitsby}' -q repo clone '${origin}' cl1"
	fAssertOut "[df362] and names the folder in full on its own line"  "^  File: ${cl//./\\.}/cl1$" \
		bash -c "cd '${cl}' && '${gitsby}' -q repo clone '${origin}' cl1"
	fAssert "[dab8d] repo clone derives dir from url"       bash -c "cd '${cl}' && '${gitsby}' -q repo clone '${origin}' && [[ -d origin/.git ]]"
	fAssertFail "[dab8e] repo clone into non-empty dir rejected"  bash -c "cd '${cl}' && mkdir -p other && touch other/x && '${gitsby}' -q repo clone '${origin}' other"
	fAssertFail "[dab8f] repo clone with no url rejected"         bash -c "cd '${cl}' && '${gitsby}' -q repo clone"
	## a repo without dev stays on the default branch; a pre-existing empty dir is fine; a clone of a different url is refused
	local o3="${cl}/nodev.git"
	git init --quiet --bare -b main "${o3}"
	git clone --quiet "${o3}" "${cl}/nodev-seed" 2>/dev/null
	( cd "${cl}/nodev-seed" && echo n > n.txt && git add --all && git commit --quiet -m init && git push --quiet -u origin main )
	fAssert "[dab8w] repo clone of a no-dev repo stays on default"  bash -c "cd '${cl}' && '${gitsby}' -q repo clone '${o3}' nd && [[ \"\$(cd nd && git branch --show-current)\" == main ]]"
	## A tag named dev beside origin's dev branch: a plain 'checkout dev' took the tag and left
	## HEAD detached, and the clone still said Cloned, at exit 0.
	local o4="${cl}/tagdev.git"
	git init --quiet --bare -b main "${o4}"
	git clone --quiet "${o4}" "${cl}/tagdev-seed" 2>/dev/null
	( cd "${cl}/tagdev-seed" && echo t > t.txt && git add --all && git commit --quiet -m init && git push --quiet -u origin main \
		&& git tag dev && git push --quiet origin refs/tags/dev && git checkout --quiet -b work && echo d > d.txt && git add --all \
		&& git commit --quiet -m dev && git push --quiet origin refs/heads/work:refs/heads/dev )
	fAssert "[dfgw1] repo clone ends on the dev branch beside a tag named dev, tracking origin's" \
		bash -c "cd '${cl}' && '${gitsby}' -q repo clone '${o4}' td >/dev/null 2>&1 && cd td && [[ \"\$(git symbolic-ref --quiet HEAD)\" == refs/heads/dev && \"\$(git for-each-ref --format='%(upstream)' refs/heads/dev)\" == refs/remotes/origin/dev && \"\$(git rev-parse HEAD)\" == \"\$(git rev-parse refs/remotes/origin/dev)\" ]]"
	fAssert "[dab8x] repo clone into a pre-existing empty dir"      bash -c "cd '${cl}' && mkdir -p pre && '${gitsby}' -q repo clone '${origin}' pre && [[ -d pre/.git ]]"
	## A folder given relative was shown the way it was typed, which leaves the reader to work out
	## where it ends up. The git command keeps the typed form.
	## Windows prints its own spelling of the path, which this fixture does not build.
	if ! ((isWindows)); then
		fAssertOut "[dd81f] repo clone names the folder in full"  "^Clone into \.+: ${cl//./\\.}/sub/named$" \
			bash -c "cd '${cl}' && '${gitsby}' -q repo clone '${origin}' sub/named"
		fAssertOut "[dd81g] and says where it cloned in full as well"  "^  File: ${cl//./\\.}/sub/named2$" \
			bash -c "cd '${cl}' && '${gitsby}' -q repo clone '${origin}' sub/named2"
		## The folder goes on that File line, not inside the status sentence.
		fAssertOut "[df36e] and the status line has no path"  '^\[ Cloned\. \]$' \
			bash -c "cd '${cl}' && '${gitsby}' -q repo clone '${origin}' sub/named3"
	else
		fSkipBlock "repo clone's folder in full (not on Windows)"
	fi
	fAssertFail "[dab8y] repo clone over a different-url clone refused"  bash -c "cd '${cl}' && '${gitsby}' -q repo clone '${o3}' cl1"
	fAssertOut "[df363] and names the folder in full on its own line"  "^  File: ${cl//./\\.}/cl1$" \
		bash -c "cd '${cl}' && '${gitsby}' -q repo clone '${o3}' cl1 2>&1"

	## connect: publish a local-only repo to a fresh empty remote; idempotent; guards
	local cn="${work}/$1-connect"
	mkdir -p "${cn}"
	git init --quiet --bare -b main "${cn}/remote.git"
	git init --quiet -b main "${cn}/proj"
	( cd "${cn}/proj" && echo hi > hi.txt && git add --all && git commit --quiet -m "init" )
	fAssert "[dab8g] repo connect pushes to an empty remote"  bash -c "cd '${cn}/proj' && '${gitsby}' -q repo connect '${cn}/remote.git'"
	fAssert "[dab8h] remote got the commit"              bash -c "cd '${cn}/remote.git' && git ls-tree --name-only main | grep -qx hi.txt"
	fAssert "[dab8j] repo connect set the upstream"           bash -c "cd '${cn}/proj' && git rev-parse --abbrev-ref '@{u}' >/dev/null"
	fAssert "[dab8k] repo connect again (nothing to do) ok"   bash -c "cd '${cn}/proj' && '${gitsby}' -q repo connect"
	fAssert "[dab8m] repo connect commits then pushes new work"  bash -c "cd '${cn}/proj' && echo more > more.txt && '${gitsby}' -q repo connect && cd '${cn}/remote.git' && git ls-tree --name-only main | grep -qx more.txt"
	fAssertFail "[dab8n] repo connect different url rejected"    bash -c "cd '${cn}/proj' && '${gitsby}' -q repo connect '${cn}/other.git'"

	## connect from a plain directory: init + commit + push in one
	git init --quiet --bare -b main "${cn}/remote2.git"
	mkdir -p "${cn}/plain"; echo data > "${cn}/plain/data.txt"
	fAssert "[dab8p] repo connect from a non-repo dir"  bash -c "cd '${cn}/plain' && '${gitsby}' -q repo connect '${cn}/remote2.git'"
	fAssert "[dab8q] plain dir now a pushed repo"  bash -c "cd '${cn}/plain' && [[ \"\$(git rev-parse main)\" == \"\$(git rev-parse origin/main)\" ]]"

	## The one command that hands a whole directory over has to say what is in it first, and the
	## list has to be git's answer, not a directory walk - anything else names files 'git add --all'
	## will skip. Own TMPDIR so the throwaway git dir it asks through can be shown to be cleaned up
	## (both builds honor TMPDIR for their temp path).
	git init --quiet --bare -b main "${cn}/remote3.git"
	local pubDir="${cn}/publish"; local pubTmp="${cn}/publish-tmp"
	mkdir -p "${pubDir}/sub" "${pubDir}/skipdir" "${pubTmp}"
	echo keep    > "${pubDir}/keep.txt"
	echo TOKEN=x > "${pubDir}/.env"
	echo nested  > "${pubDir}/sub/nested.txt"
	echo noise   > "${pubDir}/skipme.log"
	echo noise   > "${pubDir}/skipdir/thing.js"
	printf '*.log\nskipdir/\n' > "${pubDir}/.gitignore"
	fAssertOut    "[daggp] repo connect lists the files it will publish"  'Files to publish:'  bash -c "cd '${pubDir}' && TMPDIR='${pubTmp}' '${gitsby}' -q repo connect '${cn}/remote3.git' 2>&1"
	fAssert       "[daggq] the listing probe cleaned up after itself"     bash -c "[[ -z \"\$(ls -A '${pubTmp}')\" ]]"
	fAssert       "[daggr] and the dotfile went up, as the listing said"  bash -c "cd '${cn}/remote3.git' && git ls-tree -r --name-only main | grep -qx '\.env'"
	fAssert       "[daggs] and the ignored file did not"                  bash -c "cd '${cn}/remote3.git' && ! git ls-tree -r --name-only main | grep -q 'skipme.log'"
	## The list itself, line by line, on a fresh copy of the same tree: the stray dotfile is the
	## point of the feature, and an ignored file appearing would make the whole list untrustworthy.
	local pub2="${cn}/publish2"
	mkdir -p "${pub2}"; cp -r "${pubDir}/." "${pub2}/"; fSafeRm "${pub2:?}/.git" >/dev/null
	git init --quiet --bare -b main "${cn}/remote4.git"
	fAssertOut    "[daggt] the listing names a stray dotfile"  '^    \.env$'  bash -c "cd '${pub2}' && '${gitsby}' -q repo connect '${cn}/remote4.git' 2>&1"
	local pub3="${cn}/publish3"
	mkdir -p "${pub3}"; cp -r "${pubDir}/." "${pub3}/"; fSafeRm "${pub3:?}/.git" >/dev/null
	git init --quiet --bare -b main "${cn}/remote5.git"
	fAssertNotOut "[daggv] the listing honors .gitignore"  'skipme\.log|skipdir'  bash -c "cd '${pub3}' && '${gitsby}' -q repo connect '${cn}/remote5.git' 2>&1"
	## From a repo with no origin the first push sends the whole tree, and status shows an
	## untracked folder as one line. Run from a subfolder, since 'git add --all' takes the whole
	## tree from there too.
	local pubRepo="${cn}/publish-repo"
	git init --quiet --bare -b main "${cn}/remote6.git"
	git init --quiet -b main "${pubRepo}"
	(
		cd "${pubRepo}" || exit 1
		echo a > a.txt; git add a.txt; git commit --quiet -m a
		mkdir -p secret sub; echo TOKEN=x > secret/.env; echo key > secret/id_rsa; echo n > sub/n.txt
		echo '*.log' > .gitignore; echo noise > noise.log
	)
	( cd "${pubRepo}/sub" && "${gitsby}" -q repo connect "${cn}/remote6.git" ) > "${work}/$1-pubrepo.out" 2>&1 || true
	fAssertOut    "[dfg0x] repo connect in a repo names each file of an untracked folder"  '^    \.\./secret/id_rsa$'  cat "${work}/$1-pubrepo.out"
	fAssertOut    "[dfg0y] and the files committed before"                                  '^    \.\./a\.txt$'          cat "${work}/$1-pubrepo.out"
	fAssertNotOut "[dfg0z] and not an ignored one"                                          'noise\.log'               cat "${work}/$1-pubrepo.out"
	fAssert       "[dfg10] and the folder's files went up, as listed"  bash -c "git -C '${cn}/remote6.git' ls-tree -r --name-only main | grep -qx 'secret/\.env'"
	## With origin set it commits and pushes a new folder too, so each of its files is named.
	mkdir -p "${pubRepo}/more"; echo m > "${pubRepo}/more/m1.txt"; echo m > "${pubRepo}/more/m2.txt"
	fAssertOut    "[dfg11] repo connect with origin set names each file of a new folder"  '^    \?\? more/m2\.txt$' \
		bash -c "cd '${pubRepo}' && '${gitsby}' -q repo connect 2>&1"

	## A target after '--' can start with a dash. git read it as an option in the probe, and
	## ran the command it named. The branch tracks another remote, so the probe has one to ask.
	local cnDash="${cn}/dash"
	git init --quiet --bare -b main "${cnDash}-other.git"
	git init --quiet -b main "${cnDash}"
	( cd "${cnDash}" && echo d > d.txt && git add --all && git commit --quiet -m d && git remote add other "${cnDash}-other.git" && git push --quiet -u other main ) >/dev/null 2>&1
	local cnDashRun="cd '${cnDash}' && '${gitsby}' -q repo connect -- '--upload-pack=touch PWNED;git-upload-pack' 2>&1"
	fAssertFail   "[dfg12] repo connect refuses a target that starts with a dash"  bash -c "${cnDashRun}"
	fAssert       "[dfg13] and git never ran what it named"                         bash -c "${cnDashRun}; [[ ! -e '${cnDash}/PWNED' ]] && [[ -z \"\$(git -C '${cnDash}' remote get-url origin 2>/dev/null)\" ]]"
	mkdir -p "${cnDash}-bin"
	fStub "${cnDash}-bin/gh" <<-EOF
		#!/usr/bin/env bash
		touch '${cnDash}-gh-ran'
		exit 1
	EOF
	fAssertOut    "[dfg14] repo create refuses one too"  'starts with a dash' \
		bash -c "cd '${cnDash}' && PATH='${cnDash}-bin':\"\${PATH}\" '${gitsby}' -q repo create -- --x/y 2>&1"
	fAssert       "[dfg15] before asking gh"             bash -c "[[ ! -e '${cnDash}-gh-ran' ]]"

	## connect refuses remotes with history, unreachable remotes, and empty dirs
	git init --quiet -b main "${cn}/proj2"
	( cd "${cn}/proj2" && echo x > x.txt && git add --all && git commit --quiet -m "x" )
	fAssertFail "[dab8r] repo connect to nonempty remote rejected"  bash -c "cd '${cn}/proj2' && '${gitsby}' -q repo connect '${cn}/remote2.git'"
	fAssertFail "[dab8s] repo connect to missing remote rejected"   bash -c "cd '${cn}/proj2' && '${gitsby}' -q repo connect '${cn}/nosuch.git'"
	## A remote that can't be reached is not a remote that isn't there. A stub ssh stands in for a
	## network that is down: a GIT_SSH_COMMAND the caller set is left alone, so git runs it. Run
	## from a plain folder of its own, so a build that wrongly connects touches nothing else.
	local cnOff="${cn}/offline"
	mkdir -p "${cnOff}/plain"; echo data > "${cnOff}/plain/data.txt"
	fStub "${cnOff}/ssh" <<-'EOF'
		#!/usr/bin/env bash
		echo "ssh: connect to host offline.example.test port 22: Network is unreachable" >&2
		exit 255
	EOF
	local cnOffRun="cd '${cnOff}/plain' && GIT_SSH_COMMAND='${cnOff}/ssh' '${gitsby}' -q repo connect ssh://git@offline.example.test/me/proj.git"
	fAssertFail   "[dcmn6] repo connect refuses a remote it can't reach"      bash -c "${cnOffRun}"
	fAssertOut    "[dcmn7] and says that, not that the remote is missing"    'no telling whether it exists'  bash -c "${cnOffRun}"
	fAssertOut    "[dcmn8] and repeats what ssh said"                        'Network is unreachable'        bash -c "${cnOffRun}"
	fAssertNotOut "[dcmn9] and does not send you off to repo create"         'repo create'                   bash -c "${cnOffRun}"
	fAssert       "[dcmna] and nothing was set up"                           bash -c "[[ ! -e '${cnOff}/plain/.git' ]]"
	fAssertOut    "[dcmnb] a remote that isn't there still says so"          "doesn.t exist, or you have no access"  bash -c "cd '${cn}/proj2' && '${gitsby}' -q repo connect '${cn}/nosuch.git'"
	## A shallow clone's push to a new repo is refused ('shallow update not allowed'), and a push
	## into the branch a repo with a working tree has checked out is too. Both were found only after
	## the commit and the remote add, and the rerun, with origin set, failed the same way.
	local cnSh="${cn}/shallow"
	mkdir -p "${cnSh}"
	git init --quiet --bare -b main "${cnSh}/src.git"
	git clone --quiet "${cnSh}/src.git" "${cnSh}/srcw" 2>/dev/null
	( cd "${cnSh}/srcw" && for i in 1 2; do echo "${i}" > "f${i}.txt" && git add --all && git commit --quiet -m "c${i}"; done && git push --quiet origin main )
	git clone --quiet --depth 1 "file://${cnSh}/src.git" "${cnSh}/cut" 2>/dev/null
	git clone --quiet --depth 1 "file://${cnSh}/src.git" "${cnSh}/kept" 2>/dev/null
	git clone --quiet "${cnSh}/src.git" "${cnSh}/full" 2>/dev/null
	git clone --quiet "${cnSh}/src.git" "${cnSh}/full2" 2>/dev/null
	git init --quiet --bare -b main "${cnSh}/new.git"
	git init --quiet -b main "${cnSh}/worktree"
	git init --quiet -b main "${cnSh}/instead"
	git -C "${cnSh}/instead" config receive.denyCurrentBranch updateInstead
	mkdir -p "${cnSh}/bin"
	fStub "${cnSh}/bin/gh" <<-EOF
		#!/usr/bin/env bash
		echo "\$1" >> '${cnSh}/gh-ran'; exit 1
	EOF
	( cd "${cnSh}/cut" && git remote remove origin && echo new > new.txt )
	( cd "${cnSh}/full" && git remote remove origin && echo new > new.txt )
	( cd "${cnSh}/full2" && git remote remove origin && echo new > new.txt )
	## Refused, with the new file left uncommitted, no origin added and nothing in the new repo.
	fCnShRefused(){
		local out="" rc=0
		out="$(cd "${cnSh}/$1" && "${gitsby}" -q repo connect "$2" 2>&1)" || rc=$?
		((rc != 0)) || return 1
		grep -qF "$3" <<< "${out}" || return 1
		! grep -qF 'Going to do' <<< "${out}" || return 1
		[[ "$(git -C "${cnSh}/$1" rev-list --count HEAD)" == "$4" && -z "$(git -C "${cnSh}/new.git" for-each-ref)" ]] || return 1
		grep -qF 'new.txt' <<< "$(git -C "${cnSh}/$1" status --porcelain)" && ! git -C "${cnSh}/$1" remote get-url origin >/dev/null 2>&1
	}
	fAssert "[dfkys] repo connect -q from a shallow clone refuses before the plan, naming --unshallow, with nothing committed or added" \
		fCnShRefused cut "${cnSh}/new.git" 'git fetch --unshallow' 1
	fAssertOut "[dfkyt] and so does a rerun whose origin a refused push left set"  'git fetch --unshallow' \
		bash -c "cd '${cnSh}/cut' && git remote add origin '${cnSh}/new.git' && '${gitsby}' -q repo connect 2>&1; git remote remove origin"
	fAssert "[dfkyv] a shallow clone that keeps its origin still pushes new work through repo connect" \
		bash -c "cd '${cnSh}/kept' && git checkout --quiet -b more && echo k > k.txt && '${gitsby}' -q repo connect >/dev/null 2>&1 && git -C '${cnSh}/src.git' cat-file -e more:k.txt"
	fAssert "[dfkyw] repo connect -q to a repo with its branch checked out refuses before the plan, with nothing committed or added" \
		fCnShRefused full "${cnSh}/worktree" 'git init --bare' 2
	fAssertOut "[dfkz9] and so does a rerun whose origin a refused push left set"  'git init --bare' \
		bash -c "cd '${cnSh}/full' && git remote add origin '${cnSh}/worktree' && '${gitsby}' -q repo connect 2>&1; git remote remove origin"
	fAssert "[dfkza] repo create from a shallow clone refuses the same way, before asking gh about the repo" \
		bash -c "cd '${cnSh}/cut' && out=\"\$(PATH='${cnSh}/bin':\"\${PATH}\" '${gitsby}' -q repo create me/proj 2>&1)\"; grep -qF 'git fetch --unshallow' <<< \"\${out}\" && ! grep -qx repo '${cnSh}/gh-ran' 2>/dev/null"
	fAssert "[dfkyx] and goes through where receive.denyCurrentBranch is updateInstead" \
		bash -c "cd '${cnSh}/full2' && '${gitsby}' -q repo connect '${cnSh}/instead' >/dev/null 2>&1 && [[ -f '${cnSh}/instead/new.txt' ]]"
	## 127.0.0.1 port 1 is refused on this machine, not sent anywhere; the proxies are unset so it stays that way.
	fAssertNotOut "[dcmnc] a credential in an unreachable url is not printed"  'tok_s3cret' \
		bash -c "cd '${cnOff}/plain' && env -u https_proxy -u HTTPS_PROXY -u ALL_PROXY -u all_proxy '${gitsby}' -q repo connect 'https://me:tok_s3cret@127.0.0.1:1/me/proj.git'"
	## The same url handed to a step: the echo and the failure line name the command, not the token.
	mkdir -p "${cnOff}/clone"
	local cnCred="cd '${cnOff}/clone' && env -u https_proxy -u HTTPS_PROXY -u ALL_PROXY -u all_proxy '${gitsby}' -q repo clone 'https://me:tok_s3cret@127.0.0.1:1/x.git' credc 2>&1"
	fAssertOut    "[dd5c7] a credential in a step's url is masked in its echo"  '^\[ git clone .*https://\*\*\*@127\.0\.0\.1:1/x\.git'  bash -c "${cnCred}"
	fAssertNotOut "[dd5c8] and is printed nowhere in the run"                   'tok_s3cret'                                         bash -c "${cnCred}"
	## Empty remotes of their own, so the only thing left to refuse is the empty folder.
	git init --quiet --bare -b main "${cn}/remote-e1.git"
	git init --quiet --bare -b main "${cn}/remote-e2.git"
	fAssertFail "[dab8t] repo connect in an empty dir rejected"     bash -c "mkdir -p '${cn}/empty' && cd '${cn}/empty' && '${gitsby}' -q repo connect '${cn}/remote-e1.git'"
	fAssertOut  "[df4z3] and says there is nothing to publish"      'Nothing to publish here: no commits and no files' \
		bash -c "cd '${cn}/empty' && '${gitsby}' -q repo connect '${cn}/remote-e1.git' 2>&1"
	## an inited repo with no commit and no files is nothing to connect; a matching explicit url re-connects fine (push mode)
	git init --quiet -b main "${cn}/bare-repo"
	fAssertFail "[dab8z] repo connect an empty inited repo rejected"  bash -c "cd '${cn}/bare-repo' && '${gitsby}' -q repo connect '${cn}/remote-e2.git'"
	fAssertOut  "[df4z4] and says there is nothing to publish"        'Nothing to publish here: no commits and no files' \
		bash -c "cd '${cn}/bare-repo' && '${gitsby}' -q repo connect '${cn}/remote-e2.git' 2>&1"
	fAssert "[dab90] repo connect accepts a matching explicit url"    bash -c "cd '${cn}/proj' && '${gitsby}' -q repo connect '${cn}/remote.git'"

	## The SSH identity line, through a fake ssh with an scp-like origin: -G defaults 'user' to
	## the OS login, -T greets as the key's account, anything else fails so the fetch reads
	## offline.
	local sid="${work}/$1-sshid"
	mkdir -p "${sid}/bin"
	fStub "${sid}/bin/ssh" <<-'EOF'
		#!/usr/bin/env bash
		[[ -n "${FAKE_SSH_LOG:-}" ]] && echo "$*" >> "${FAKE_SSH_LOG}"
		target="${*: -1}"
		case "$1" in
			-G) if [[ "${target}" == *@* ]]; then printf 'user %s\n' "${target%%@*}"; else printf 'user %s\n' "osuser"; fi
			    printf 'hostname %s\n' "${FAKE_SSH_HOSTNAME:-github.com}"
			    printf 'identityfile %s\n' "${FAKE_SSH_KEY:-/etc/hostname}"
			    exit 0 ;;
			-T) echo "Hi ${FAKE_SSH_LOGIN:-acmedev}! You've successfully authenticated, but GitHub does not provide shell access." >&2; exit 1 ;;
		esac
		exit 255
	EOF
	local sidp="${sid}/bin:${PATH}"
	## Only a key file that exists gets named, so the stub has to nominate a real one - in a form
	## both builds can stat, which on Windows means a drive path, not a POSIX one.
	: > "${sid}/keyfile"
	local sidKey="${sid}/keyfile"
	((isWindows)) && sidKey="$(cygpath -m "${sid}/keyfile")"
	git init --quiet -b main "${sid}/proj"
	( cd "${sid}/proj" && echo s > s.txt && git add --all && git commit --quiet -m init && git remote add origin git@github.com:acme/api.git )
	local sidRun="cd '${sid}/proj' && PATH='${sidp}' FAKE_SSH_KEY='${sidKey}'"
	## The account the key authenticates as is the question this line exists to answer, so it
	## leads. The old line answered with the OS login, which is neither that nor the connect user.
	fAssertOut    "[dakp5] ssh line names the account the key authenticates as"  "SSH \.+: acmedev \("  bash -c "${sidRun} '${gitsby}' -q -NoFetch status"
	## No gh of its own here, so whatever gh status asks goes to the suite's, never the box's.
	fAssert       "[dfq34] a check with no gh of its own reaches the suite's sealed one" \
		bash -c ": > '${ghSealLog}'; ${sidRun} '${gitsby}' -q -NoFetch status >/dev/null 2>&1; grep -q '^auth token --user ' '${ghSealLog}'"
	## Anchored to the SSH line: a bare 'git@github.com' also matches the Remote line right above
	## it, so the loose form was satisfied by the broken output too.
	fAssertOut    "[dakp6] ssh line names the user git actually connects as"     "SSH \.+: .*\(git@github\.com\)$"  bash -c "${sidRun} '${gitsby}' -q -NoFetch status"
	fAssertNotOut "[dakp7] ssh line never reports the OS login"                  'osuser'               bash -c "${sidRun} '${gitsby}' -q -NoFetch status"
	fAssertOut    "[dakp8] the key is still reported"                            "^ +: File: ${sidKey}$"  bash -c "${sidRun} '${gitsby}' -q -NoFetch status"
	## A long key path wrapped the SSH line when it sat in the parentheses.
	fAssertNotOut "[df36f] and not inside the SSH line"                          "^SSH .*key"           bash -c "${sidRun} '${gitsby}' -q -NoFetch status"
	fAssertOut    "[dakp9] a mutating pre-flight names the account too"          "SSH \.+: acmedev \("  bash -c "${sidRun} '${gitsby}' -q -NoFetch update 'ssh id probe' 2>&1"
	## The target comes from origin, which is anybody's to write: without '--' a host spelled like
	## an option is read as one.
	: > "${sid}/dd.log"
	fAssert "[dd5c9] the ssh config lookup ends options before the target" \
		bash -c "${sidRun} FAKE_SSH_LOG='${sid}/dd.log' '${gitsby}' -q -NoFetch status >/dev/null 2>&1; grep -qx -- '-G -- git@github\.com' '${sid}/dd.log'"
	fAssert "[dd5ca] and so does the identity probe" \
		bash -c "grep -qE -- '^-T .* -- git@github\.com$' '${sid}/dd.log'"
	## A host alias is the case the line was added for: ~/.ssh/config hides the real host and key.
	git -C "${sid}/proj" remote set-url origin git@gh-acme:acme/api.git
	fAssertOut "[dakpa] an ssh config alias is named alongside the real host"  "via alias 'gh-acme'"  bash -c "${sidRun} '${gitsby}' -q -NoFetch status"
	: > "${sid}/dd.log"
	## Off since 20261107: the alias lookup asks about the connect target now, git@gh-acme, so the
	## SSH line's read answers it too. [df054] checks the one read and its '--'.
	# fAssert "[dd5cb] and the alias lookup ends options before it too" \
	# 	bash -c "${sidRun} FAKE_SSH_LOG='${sid}/dd.log' '${gitsby}' -q -NoFetch status >/dev/null 2>&1; grep -qx -- '-G -- gh-acme' '${sid}/dd.log'"
	fAssert "[df054] and an aliased remote asks ssh -G once, options ended before the target" \
		bash -c "${sidRun} FAKE_SSH_LOG='${sid}/dd.log' '${gitsby}' -q -NoFetch status >/dev/null 2>&1; [[ \"\$(grep -c -- '^-G ' '${sid}/dd.log')\" == 1 ]] && grep -qx -- '-G -- git@gh-acme' '${sid}/dd.log'"
	## repo url goes by transport. Compared with the URL rebuilt from the real host, the alias read
	## as another spelling and became the bare host, which swaps the alias's key for ssh's default.
	fAssertOut "[dfg29] repo url ssh says an aliased origin already uses ssh"  'already uses ssh'  bash -c "${sidRun} '${gitsby}' -q -NoFetch repo url ssh 2>&1"
	fAssert    "[dfg2a] and leaves the alias in place"  bash -c "[[ \"\$(git -C '${sid}/proj' remote get-url origin)\" == 'git@gh-acme:acme/api.git' ]]"
	fAssertOut "[dfg2b] repo url shows the alias as its ssh spelling"  'as ssh \.+: git@gh-acme:acme/api\.git$'  bash -c "${sidRun} '${gitsby}' -q -NoFetch repo url 2>&1"
	fAssertPlan "[dfg2c] and its https spelling still names the real host"  'git remote set-url origin https://github\.com/acme/api\.git' \
		bash -c "${sidRun} '${gitsby}' -q -NoFetch repo url https 2>&1"
	git -C "${sid}/proj" remote set-url origin git@github.com:acme/api.git
	## Offline (the fetch failed): say we don't know rather than guess, and don't spend the
	## round trip finding out. Asserting the log is what proves the probe was actually skipped.
	fAssertOut "[dakpb] an unreachable remote leaves the account unknown"  "SSH \.+: \(unknown - offline, so .* wasn't asked\) \(git@github\.com"  bash -c "${sidRun} '${gitsby}' -q status"
	fAssert    "[dakpc] and no identity round trip was attempted"  bash -c "${sidRun} FAKE_SSH_LOG='${sid}/log' '${gitsby}' -q status >/dev/null 2>&1; ! grep -q -- '-T' '${sid}/log'"
	## Split without a shell, '$HOME/...' reached ssh as typed and ssh offered its default keys. A
	## command only a shell can read is probed as plain ssh, as a quoted one already was.
	: > "${sid}/hm.log"
	local hmRun="${sidRun} GIT_SSH_COMMAND='ssh -i \$HOME/.ssh/work_key' FAKE_SSH_LOG='${sid}/hm.log'"
	fAssert "[dfg2f] an ssh command that needs a shell for \$HOME is probed as plain ssh" \
		bash -c "${hmRun} '${gitsby}' -q -NoFetch status >/dev/null 2>&1; grep -qE -- '^-T .* -- git@github\.com$' '${sid}/hm.log' && ! grep -qF -- '\$HOME' '${sid}/hm.log'"
	fAssertNotOut "[dfg2g] and the key line doesn't name the path as typed"  'work_key'  bash -c "${hmRun} '${gitsby}' -q -NoFetch status"
	## GIT_SSH is the user's own ssh program, as PuTTY and TortoiseGit users set it. git runs it only
	## when no ssh command is set, so the GIT_SSH_COMMAND exported for the connect timeout ran PATH's
	## ssh in its place, and the fetch read as offline. The stub serves the fetch from a bare copy.
	if ! ((isWindows)); then
		git clone --quiet --bare "${sid}/proj" "${sid}/remote/acme/api.git"
		fStub "${sid}/gitssh" <<-'EOF'
			#!/usr/bin/env bash
			[[ -n "${FAKE_SSH_LOG:-}" ]] && echo "gitssh $*" >> "${FAKE_SSH_LOG}"
			case "$1" in
				-G) exit 1 ;;
				-T) echo "Hi gitsshdev! You've successfully authenticated, but GitHub does not provide shell access." >&2; exit 1 ;;
			esac
			cd "${FAKE_REMOTE_ROOT:?}" || exit 1
			last="${*: -1}"
			eval "git ${last#git-}"
		EOF
		: > "${sid}/gs.log"
		local gsRun="${sidRun} GIT_SSH='${sid}/gitssh' FAKE_REMOTE_ROOT='${sid}/remote' FAKE_SSH_LOG='${sid}/gs.log'"
		fAssertNotOut "[dfg2d] with GIT_SSH set, the fetch isn't read as offline"  'git fetch failed'  bash -c "${gsRun} '${gitsby}' -q status"
		fAssert       "[dfg2e] it fetched through that program"  bash -c "grep -q '^gitssh .*upload-pack' '${sid}/gs.log'"
		fAssertOut    "[dfg2j] and the identity probe asks that program too"  "SSH \.+: gitsshdev \("  bash -c "${gsRun} '${gitsby}' -q -NoFetch status"
		## plink takes none of the probe's OpenSSH options, so it isn't asked at all, and the
		## account stays unknown rather than plain ssh's answer.
		mkdir -p "${sid}/putty"
		fStub "${sid}/putty/plink" <<-'EOF'
			#!/usr/bin/env bash
			echo "plink $*" >> "${FAKE_SSH_LOG:?}"
			exit 1
		EOF
		: > "${sid}/pl.log"
		fAssert "[dfg2k] a PuTTY GIT_SSH is never handed the probe's OpenSSH options" \
			bash -c "${sidRun} GIT_SSH='${sid}/putty/plink' FAKE_SSH_LOG='${sid}/pl.log' '${gitsby}' -q -NoFetch status >/dev/null 2>&1; ! grep -q -- '^plink .*-T' '${sid}/pl.log'"
		fAssertNotOut "[dfg2m] and the account isn't plain ssh's answer"  "SSH \.+: acmedev "  bash -c "${sidRun} GIT_SSH='${sid}/putty/plink' '${gitsby}' -q -NoFetch status"
	else
		fSkipBlock "a bash script can't be GIT_SSH for the native build"
	fi

	## The pre-command fetch must never sit and ask for credentials: it runs before any of our
	## own checks, so an https remote you can't authenticate to would block every command.
	## A git shim records the env the fetch actually got - the only way to see this without a tty.
	local tp="${work}/$1-tprompt"
	mkdir -p "${tp}/bin"
	fStub "${tp}/bin/git" <<-EOF
		#!/usr/bin/env bash
		[[ "\$1" == "fetch" ]] && echo "\${GIT_TERMINAL_PROMPT-UNSET}" >> "\${TPROMPT_LOG}"
		exec "$(command -v git)" "\$@"
	EOF
	git init --quiet -b main "${tp}/proj"
	## Origin is a dead local path, not an https URL: the assert reads the env the fetch got,
	## so it needs no real server, and the suite stays off the network.
	( cd "${tp}/proj" && echo t > t.txt && git add --all && git commit --quiet -m init && git remote add origin "${tp}/nosuch.git" )
	fAssert "[dae4e] the pre-command fetch disables credential prompts"  bash -c "cd '${tp}/proj' && TPROMPT_LOG='${tp}/log' PATH='${tp}/bin:${PATH}' '${gitsby}' -q status >/dev/null 2>&1; grep -qx 0 '${tp}/log'"

	## A clone with no origin/HEAD - older git never wrote one - gets it back from the fetch, so
	## the default branch is origin's. Newer git writes it on fetch by itself, which the config
	## line turns off to stand in for the old one. Two local branches, neither of them a
	## conventional name, leave nothing else to go on.
	local oh="${work}/$1-originhead"
	git init --quiet --bare -b trunk2 "${oh}/origin.git"
	git clone --quiet "${oh}/origin.git" "${oh}/seed" 2>/dev/null
	( cd "${oh}/seed" && echo t > t.txt && git add --all && git commit --quiet -m init && git push --quiet -u origin trunk2 )
	git clone --quiet "${oh}/origin.git" "${oh}/c" 2>/dev/null
	( cd "${oh}/c" && git branch other && git config remote.origin.followRemoteHEAD never && git remote set-head origin -d )
	fAssertOut "[dd5cc] the fetch restores a missing origin/HEAD"  '^Default branch: trunk2$'  bash -c "cd '${oh}/c' && '${gitsby}' -q status"
	fAssert    "[dd5cd] and leaves the ref in place"  bash -c "git -C '${oh}/c' symbolic-ref --quiet refs/remotes/origin/HEAD >/dev/null"
	## Healing asks origin a second time, so a clone that already has the ref is left alone.
	fAssert    "[dd5ce] and a clone that has one isn't asked again" \
		bash -c "cd '${oh}/c' && GIT_TRACE='${oh}/trace' '${gitsby}' -q status >/dev/null 2>&1; [[ -s '${oh}/trace' ]] && ! grep -qF 'remote set-head' '${oh}/trace'"
	## A branch deleted on origin leaves its origin/ ref behind unless the fetch prunes, and the
	## checks for whether a branch is on origin read that ref.
	( cd "${oh}/seed" && git push --quiet origin trunk2:refs/heads/gone && git -C "${oh}/c" fetch --quiet origin && git push --quiet origin --delete gone )
	fAssert    "[deyva] the pre-command fetch drops a ref origin no longer has" \
		bash -c "cd '${oh}/c' && { git show-ref --verify --quiet refs/remotes/origin/gone || exit 1; }; '${gitsby}' -q status >/dev/null 2>&1; ! git show-ref --verify --quiet refs/remotes/origin/gone"
	## A tag named like origin's default made git spell it 'remotes/origin/trunk2', and branch
	## commands then refused, saying that branch was nowhere.
	git clone --quiet "${oh}/origin.git" "${oh}/t" 2>/dev/null
	( cd "${oh}/t" && git tag origin/trunk2 )
	fAssertOut "[ddgby] a tag named like origin's default leaves the default branch alone"  '^Default branch: trunk2$'  bash -c "cd '${oh}/t' && '${gitsby}' -q status"
	fAssert    "[ddgbz] and br create still works there"  bash -c "cd '${oh}/t' && '${gitsby}' -q br create tagside >/dev/null 2>&1 && [[ \"\$(git branch --show-current)\" == tagside ]]"
	## A tag named 'origin/<branch>' made the short name ambiguous, so checking out a branch
	## only origin has failed. A tag named like a new branch did the same to its first push.
	( cd "${oh}/t" && git push --quiet origin HEAD:refs/heads/remonly && git tag origin/remonly && git tag tagtwin )
	fAssert    "[ddgf3] a branch only origin has checks out beside a tag named like origin's copy" \
		bash -c "cd '${oh}/t' && '${gitsby}' -q -NoFetch br switch remonly >/dev/null 2>&1 && [[ \"\$(git branch --show-current)\" == remonly ]] && [[ \"\$(git rev-parse --abbrev-ref --symbolic-full-name '@{u}')\" == *origin/remonly ]]"
	fAssertPlan "[ddgf4] and the plan shows the full ref it checks out"  '^ +git checkout -b remonly2 --track refs/remotes/origin/remonly2$' \
		bash -c "cd '${oh}/t' && git push --quiet origin HEAD:refs/heads/remonly2 && '${gitsby}' -q -NoFetch br switch remonly2"
	fAssert    "[ddgf5] br create publishes a branch a tag already has the name of" \
		bash -c "cd '${oh}/t' && '${gitsby}' -q -NoFetch br create tagtwin >/dev/null 2>&1 && git -C '${oh}/origin.git' rev-parse -q --verify refs/heads/tagtwin >/dev/null && [[ \"\$(git rev-parse --symbolic-full-name '@{u}')\" == refs/remotes/origin/tagtwin ]]"

	## owner/name targets: the gh path, driven by a deterministic fake gh (no network). Covers
	## 'repo create' (repo absent), 'repo connect' remote-add (present but empty, https + ssh),
	## the refuse-nonempty guard, and the create/connect division of labour. Add-mode github URLs are rewritten onto a local bare via insteadOf so
	## the push works offline; create-mode wiring is done inside the stub.
	local gh="${work}/$1-gh"
	mkdir -p "${gh}/bin"
	fStub "${gh}/bin/gh" <<'GHEOF'
#!/usr/bin/env bash
## Test stub: deterministic gh, no network. Behavior driven by FAKE_GH_* env.
## GH_TOKEN is logged too: that is how a check sees which account the run picked for the remote.
[[ -n "${FAKE_GH_LOG:-}" ]] && echo "$* [GH_TOKEN=${GH_TOKEN:-}]" >> "${FAKE_GH_LOG}"
case "$1 $2" in
	"api user")    ## Whose token gh is holding - the exported one when there is one, like the real
	               ## thing. A probe run after the switch can then only ever answer with the account
	               ## it switched to, which is what the pre-switch probe exists to avoid.
	               if [[ "${FAKE_MEET:-}" == net ]]; then fake-meet "gh api user"; fi
	               if [[ -n "${GH_TOKEN:-}" ]]; then echo "${GH_TOKEN#tok_}"; else echo "${FAKE_GH_LOGIN:-ghuser}"; fi ;;
	"auth token")  ## accounts gh has, space separated; exit 1 for anyone else, like the real thing
	               if [[ "${FAKE_MEET:-}" == token ]]; then fake-meet "gh auth token $4"; fi
	               case " ${FAKE_GH_ACCOUNTS:-} " in *" $4 "*) echo "tok_$4" ;; *) exit 1 ;; esac ;;
	"repo view")   ## Real gh distinguishes these on stderr, and gitsby now reads it: a name that
	               ## resolves to nothing is not the same answer as an API it couldn't reach.
	               case "${FAKE_GH_VIEW:-}" in
	                 notfound) echo "GraphQL: Could not resolve to a Repository with the name '$3'. (repository)" >&2; exit 1 ;;
	                 offline)  echo "error connecting to api.github.com" >&2; exit 1 ;;
	                 empty)    echo true ;;
	                 nonempty) echo false ;;
	               esac ;;
	"config get")  ## The host's 'user' is gh's active login, read from its config with no token involved.
	               if [[ " $* " == *" user "* ]]; then echo "${FAKE_GH_LOGIN:-ghuser}"; else echo "${FAKE_GH_PROTO:-https}"; fi ;;
	"pr list")     echo "${FAKE_GH_EXISTING:-}" ;;  ## an already-open PR number for this branch, or nothing
	"pr create")   echo "https://github.com/me/proj/pull/${FAKE_GH_NEWPR:-1}" ;;
	"pr review")   : ;;  ## gitsby treats approval as best-effort; nothing to fake
	"pr view")     ## A number gh can't resolve fails, like the real thing - it does not answer with
	               ## nothing and exit 0.
	               [[ "${FAKE_GH_PRVIEW:-}" == fail ]] && { echo "GraphQL: Could not resolve to a PullRequest" >&2; exit 1 ;}
	               echo "${FAKE_GH_HEAD:-$(git branch --show-current)}"     ## the PR's own head branch
	               echo "${FAKE_GH_BASE:-dev}"                               ## ... the one it goes into, where pr merge puts it
	               echo "${FAKE_GH_STATE:-OPEN}"                             ## ... whether it is still open
	               ## ... and whether it is on a fork, when asked, since gh prints only the fields asked for.
	               if [[ "$*" == *isCrossRepository* ]]; then if [[ -n "${FAKE_GH_FORK:-}" ]]; then echo true; else echo false; fi; fi ;;
	"pr diff")     echo "diff --git a/work.txt b/work.txt" ;;
	"pr merge")    ## Merge the branch into the base, then drop it from the remote. Real gh does the delete
	               ## over the API, so the caller's origin/* copy survives it - restore the ref to match.
	               ## FAKE_GH_HEAD lets a check merge a PR whose branch isn't the one we're standing on.
	               ## It merges what ORIGIN has, not the local branch - the whole point of the
	               ## unpushed-commit guard - and deletes the local copy too, with -D, like gh does.
	               prBranch="${FAKE_GH_HEAD:-$(git branch --show-current)}"
	               ## A fork's PR is merged from the refs/pull/<n>/head GitHub keeps on origin. gh skips
	               ## the git host's delete for it, and with --delete-branch still takes ours of that name.
	               if [[ -n "${FAKE_GH_FORK:-}" ]]; then
	                 prKeep="$(git ls-remote origin "refs/pull/$3/head")"
	                 git push --quiet origin "${prKeep%%[[:space:]]*}:refs/heads/${FAKE_GH_BASE:-dev}"
	                 [[ " $* " == *" --delete-branch "* && "${prBranch}" != "$(git branch --show-current)" ]] && git branch -D "${prBranch}" >/dev/null
	                 exit 0
	               fi
	               prKeep="$(git rev-parse "refs/remotes/origin/${prBranch}")"
	               git push --quiet origin "${prKeep}:refs/heads/${FAKE_GH_BASE:-dev}"
	               git push --quiet origin --delete "${prBranch}"
	               git update-ref "refs/remotes/origin/${prBranch}" "${prKeep}"
	               [[ "${prBranch}" != "$(git branch --show-current)" ]] && git branch -D "${prBranch}" >/dev/null
	               : ;;
	"repo create") git init --quiet --bare -b main "${FAKE_GH_REMOTE}"
	               git remote add origin "${FAKE_GH_REMOTE}"
	               git push --quiet -u origin HEAD ;;
	*) echo "fake gh: unhandled: $*" >&2; exit 2 ;;
esac
GHEOF
	## An ssh-protocol connect now probes the identity of the url it is about to set, so this dir
	## needs an ssh too - otherwise the suite would ask the real github.com who we are. Answers with
	## the same login the fake gh reports, so these checks see a match and carry on.
	fStub "${gh}/bin/ssh" <<-'EOF'
		#!/usr/bin/env bash
		## Scan rather than index $1: the probe now prefixes git's own core.sshCommand arguments,
		## so -T is not necessarily first. A keyed probe answers as that key's owner, which is how
		## a check proves the configured key was the one used.
		mode=""; key=""
		while [[ $# -gt 0 ]]; do
			case "$1" in
				-G) mode=G ;;
				-T) mode=T ;;
				-i) key="$2"; shift ;;
			esac
			shift
		done
		[[ "${mode}" == "G" ]] && { printf 'user git\nhostname github.com\n'; exit 0; }
		if [[ "${mode}" == "T" ]]; then
			if [[ "${FAKE_MEET:-}" == net ]]; then fake-meet "ssh -T"; fi
			login="${FAKE_SSH_LOGIN:-${FAKE_GH_LOGIN:-ghuser}}"
			[[ -n "${key}" ]] && login="$(basename "${key}")"
			echo "Hi ${login}! You've successfully authenticated, but GitHub does not provide shell access."
			exit 1
		fi
		exit 0
	EOF
	## A round trip for the probe checks that ends only once FAKE_MEET_COUNT probes have started.
	## Probes asked together then always overlap and probes asked in turn never do, on a box of any
	## speed, where a time limit failed on a slow one. The first of a run in turn gives up waiting
	## after about 15 s.
	fStub "${gh}/bin/fake-meet" <<-'EOF'
		#!/usr/bin/env bash
		echo "start $1" >> "${FAKE_MEET_LOG}"
		tries=0
		while ((tries < 300)); do
			seen=0
			while read -r word _; do
				if [[ "${word}" == start ]]; then seen=$((seen + 1)); fi
			done < "${FAKE_MEET_LOG}"
			if ((seen >= FAKE_MEET_COUNT)); then break; fi
			sleep 0.05
			tries=$((tries + 1))
		done
		echo "end $1" >> "${FAKE_MEET_LOG}"
	EOF
	local ghp="${gh}/bin:${PATH}"

	## create: repo doesn't exist yet -> gitsby inits + commits, the stub creates and pushes
	mkdir -p "${gh}/create"; echo c > "${gh}/create/c.txt"
	fAssert "[dab91] repo create makes a missing repo"  bash -c "cd '${gh}/create' && PATH='${ghp}' FAKE_GH_VIEW=notfound FAKE_GH_REMOTE='${gh}/created.git' FAKE_GH_LOG='${gh}/create.log' '${gitsby}' -q repo create me/proj"
	fAssert "[dab92] created repo got the commit"                bash -c "cd '${gh}/created.git' && git ls-tree --name-only main | grep -qx c.txt"
	fAssert "[dab93] create defaulted to a private repo"         bash -c "grep -q -- '--private' '${gh}/create.log'"
	mkdir -p "${gh}/pub"; echo p > "${gh}/pub/p.txt"
	fAssert "[dab94] repo create --public makes a public repo"  bash -c "cd '${gh}/pub' && PATH='${ghp}' FAKE_GH_VIEW=notfound FAKE_GH_REMOTE='${gh}/pub.git' FAKE_GH_LOG='${gh}/pub.log' '${gitsby}' -q --public repo create me/proj && grep -q -- '--public' '${gh}/pub.log'"

	## add: repo exists but is empty -> gitsby builds the URL from git_protocol and pushes to it
	git init --quiet --bare -b main "${gh}/backing-https.git"
	printf '[url "%s"]\n\tinsteadOf = https://github.com/me/proj.git\n' "${gh}/backing-https.git" > "${gh}/gc-https"
	mkdir -p "${gh}/add-https"; ( cd "${gh}/add-https" && git init --quiet -b main && echo h > h.txt && git add --all && git commit --quiet -m init )
	fAssert "[dab95] repo connect owner/name adds an https remote to an empty repo"  bash -c "cd '${gh}/add-https' && PATH='${ghp}' FAKE_GH_VIEW=empty FAKE_GH_PROTO=https GIT_CONFIG_GLOBAL='${gh}/gc-https' '${gitsby}' -q repo connect me/proj"
	fAssert "[dab96] https url recorded as origin"  bash -c "cd '${gh}/add-https' && [[ \"\$(git remote get-url origin)\" == 'https://github.com/me/proj.git' ]]"
	fAssert "[dab97] empty repo received the push"  bash -c "cd '${gh}/backing-https.git' && git ls-tree --name-only main | grep -qx h.txt"
	git init --quiet --bare -b main "${gh}/backing-ssh.git"
	printf '[url "%s"]\n\tinsteadOf = git@github.com:me/proj.git\n' "${gh}/backing-ssh.git" > "${gh}/gc-ssh"
	mkdir -p "${gh}/add-ssh"; ( cd "${gh}/add-ssh" && git init --quiet -b main && echo s > s.txt && git add --all && git commit --quiet -m init )
	fAssert "[dab98] ssh protocol builds an scp-style origin url"  bash -c "cd '${gh}/add-ssh' && PATH='${ghp}' FAKE_GH_VIEW=empty FAKE_GH_PROTO=ssh GIT_CONFIG_GLOBAL='${gh}/gc-ssh' '${gitsby}' -q repo connect me/proj && [[ \"\$(git remote get-url origin)\" == 'git@github.com:me/proj.git' ]]"

	## reject: repo already has commits
	mkdir -p "${gh}/reject"; ( cd "${gh}/reject" && git init --quiet -b main && echo r > r.txt && git add --all && git commit --quiet -m init )
	fAssertFail "[dab99] repo connect owner/name refuses a nonempty repo"  bash -c "cd '${gh}/reject' && PATH='${ghp}' FAKE_GH_VIEW=nonempty '${gitsby}' -q repo connect me/proj"
	fAssertFail "[dadvk] repo create refuses a nonempty repo"              bash -c "cd '${gh}/reject' && PATH='${ghp}' FAKE_GH_VIEW=nonempty '${gitsby}' -q repo create me/proj"

	## the division of labour: connect never creates, create never adopts something that already exists
	mkdir -p "${gh}/split"; ( cd "${gh}/split" && git init --quiet -b main && echo x > x.txt && git add --all && git commit --quiet -m init )
	fAssertFail "[dadvm] repo connect refuses a target that doesn't exist yet"  bash -c "cd '${gh}/split' && PATH='${ghp}' FAKE_GH_VIEW=notfound '${gitsby}' -q repo connect me/proj"
	fAssertOut  "[dadvn] and points at repo create"  'repo create me/proj'      bash -c "cd '${gh}/split' && PATH='${ghp}' FAKE_GH_VIEW=notfound '${gitsby}' -q repo connect me/proj 2>&1 || true"
	fAssertFail "[dadvp] repo create refuses an existing empty repo"            bash -c "cd '${gh}/split' && PATH='${ghp}' FAKE_GH_VIEW=empty '${gitsby}' -q repo create me/proj"
	fAssertOut  "[dadvq] and points at repo connect"  'repo connect me/proj'    bash -c "cd '${gh}/split' && PATH='${ghp}' FAKE_GH_VIEW=empty '${gitsby}' -q repo create me/proj 2>&1 || true"
	## gh exits nonzero alike for no repo and no network, and these 2 skip the fetch, so offline
	## shows up here. Its own folder, since a build that doesn't refuse would connect it.
	mkdir -p "${gh}/offl"; echo x > "${gh}/offl/x.txt"
	fAssertFail "[dbfgb] repo create refuses when it can't reach GitHub"   bash -c "cd '${gh}/offl' && PATH='${ghp}' FAKE_GH_VIEW=offline '${gitsby}' -q repo create me/proj"
	fAssertOut  "[dbfgc] and says that, not that the repo is missing"  'no telling whether it exists' \
		bash -c "cd '${gh}/offl' && PATH='${ghp}' FAKE_GH_VIEW=offline '${gitsby}' -q repo create me/proj 2>&1"
	fAssertOut  "[dbfgd] and repeats what gh said"  'error connecting to api.github.com' \
		bash -c "cd '${gh}/offl' && PATH='${ghp}' FAKE_GH_VIEW=offline '${gitsby}' -q repo create me/proj 2>&1"
	fAssertFail "[dbfge] repo connect refuses when it can't reach GitHub"  bash -c "cd '${gh}/offl' && PATH='${ghp}' FAKE_GH_VIEW=offline '${gitsby}' -q repo connect me/proj"
	fAssertNotOut "[dbfgf] and does not point at repo create"  'repo create me/proj' \
		bash -c "cd '${gh}/offl' && PATH='${ghp}' FAKE_GH_VIEW=offline '${gitsby}' -q repo connect me/proj 2>&1"
	fAssertFail "[dadvr] repo create refuses a plain url"                       bash -c "cd '${gh}/split' && PATH='${ghp}' '${gitsby}' -q repo create '${gh}/backing-https.git'"
	## A token typed in a URL, or kept in an origin that holds a newline, prints masked.
	fAssertOut    "[dfg4y] repo create's refusal masks a token typed in the URL"  "'https://\*\*\*@example\.com/o/n\.git' isn't a GitHub" \
		bash -c "cd '${gh}/split' && PATH='${ghp}' '${gitsby}' -q repo create https://user:SECRET@example.com/o/n.git 2>&1"
	fAssertNotOut "[dfg4z] and doesn't print the token"  'SECRET' \
		bash -c "cd '${gh}/split' && PATH='${ghp}' '${gitsby}' -q repo create https://user:SECRET@example.com/o/n.git 2>&1"
	mkdir -p "${gh}/nl-origin"; ( cd "${gh}/nl-origin" && git init --quiet -b main && git commit --quiet --allow-empty -m init && git config remote.origin.url "$(printf 'https://user:SECRET@example.invalid/o/n.git\nx')" )
	fAssertOut    "[dfg50] status masks the token in an origin with a newline in it"  'https://\*\*\*@example\.invalid/o/n\.git◉NEWLINE◉x' \
		bash -c "cd '${gh}/nl-origin' && PATH='${ghp}' '${gitsby}' --no-fetch status 2>&1"
	fAssertNotOut "[dfg51] and doesn't print the token"  'SECRET' \
		bash -c "cd '${gh}/nl-origin' && PATH='${ghp}' '${gitsby}' --no-fetch status 2>&1"
	## Keep the insteadOf rewrite: origin is a real github.com URL, and the fetch runs before the
	## refusal. These 2 have no origin yet, so the account comes from the owner on the command
	## line.
	mkdir -p "${gh}/rc-acct"; echo x > "${gh}/rc-acct/x.txt"
	fAssert "[dbfgg] repo create publishes as the account that owns the target" \
		bash -c "cd '${gh}/rc-acct' && PATH='${ghp}' FAKE_GH_VIEW=notfound FAKE_GH_PROTO=https FAKE_GH_LOGIN=other FAKE_GH_ACCOUNTS='other acme' FAKE_GH_LOG='${gh}/rc-acct.log' FAKE_GH_REMOTE='${gh}/rc-acct.git' '${gitsby}' -q repo create acme/proj && grep -q 'repo create.*GH_TOKEN=tok_acme' '${gh}/rc-acct.log'"
	git init --quiet --bare -b main "${gh}/backing-acme.git"
	printf '[url "%s"]\n\tinsteadOf = https://github.com/acme/proj.git\n' "${gh}/backing-acme.git" > "${gh}/gc-acme"
	mkdir -p "${gh}/rn-acct"; ( cd "${gh}/rn-acct" && git init --quiet -b main && echo x > x.txt && git add --all && git commit --quiet -m init )
	fAssert "[dd5cf] repo connect does the same" \
		bash -c "cd '${gh}/rn-acct' && PATH='${ghp}' FAKE_GH_VIEW=empty FAKE_GH_PROTO=https FAKE_GH_LOGIN=other FAKE_GH_ACCOUNTS='other acme' FAKE_GH_LOG='${gh}/rn-acct.log' GIT_CONFIG_GLOBAL='${gh}/gc-acme' '${gitsby}' -q repo connect acme/proj && grep -q 'repo view.*GH_TOKEN=tok_acme' '${gh}/rn-acct.log'"
	fAssertFail "[dadvs] repo create refuses when origin is already set"        bash -c "cd '${gh}/add-https' && PATH='${ghp}' GIT_CONFIG_GLOBAL='${gh}/gc-https' '${gitsby}' -q repo create me/proj"
	fAssertFail "[dadvt] repo create with no target rejected"                   bash -c "cd '${gh}/split' && PATH='${ghp}' '${gitsby}' -q repo create"

	## pr ok run from the PR's own branch: gh deletes the branch on the remote but leaves our
	## origin/* copy, so the upstream still looks alive and pulling it can only fail.
	mkdir -p "${gh}/prok"
	git init --quiet --bare -b main "${gh}/prok/origin.git"
	local prc="${gh}/prok/c"
	git clone --quiet "${gh}/prok/origin.git" "${prc}" 2>/dev/null
	(
		cd "${prc}" || exit 1
		echo base > base.txt && git add --all && git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git checkout --quiet -b prfeat && echo work > work.txt && git add --all && git commit --quiet -m work
		git push --quiet -u origin prfeat
	)
	fAssertPlan "[dacyp] pr ok plans the branch switch"  'git checkout dev'  bash -c "cd '${prc}' && PATH='${ghp}' FAKE_GH_BASE=dev '${gitsby}' -q pr ok 7"
	fAssert    "[dacyq] pr ok ended on the merge target"  bash -c "cd '${prc}' && [[ \"\$(git branch --show-current)\" == dev ]]"
	fAssert    "[dacyr] pr ok pulled the merged work"      bash -c "cd '${prc}' && git ls-tree --name-only dev | grep -qx work.txt"
	fAssert    "[dacys] the merged branch is gone from origin"  bash -c "cd '${prc}' && ! git ls-remote --heads origin prfeat | grep -q prfeat"
	## Under --no-fetch nothing is pruned, so the branch's upstream still looks alive. The run
	## moves to the merge target all the same, as its plan says.
	local prcNf="${gh}/prok/nf"
	git clone --quiet -b dev "${gh}/prok/origin.git" "${prcNf}" 2>/dev/null
	( cd "${prcNf}" || exit 1; git checkout --quiet -b prnf && echo nf > nf.txt && git add --all && git commit --quiet -m nf && git push --quiet -u origin prnf )
	fAssertPlan "[dfngj] pr ok --no-fetch on the PR's own branch plans the switch"  '^ +git checkout dev'  bash -c "cd '${prcNf}' && PATH='${ghp}' FAKE_GH_BASE=dev '${gitsby}' -q --no-fetch pr ok 8"
	fAssert     "[dfngk] and ends on the merge target"  bash -c "cd '${prcNf}' && [[ \"\$(git branch --show-current)\" == dev ]]"

	## pr ok from a third branch, whose upstream moved on: the run pulls that branch and stays
	## there, so the plan has to say so, not promise a checkout and pull of the merge target.
	mkdir -p "${gh}/proks"
	git init --quiet --bare -b main "${gh}/proks/origin.git"
	local pks="${gh}/proks/c"
	git clone --quiet "${gh}/proks/origin.git" "${pks}" 2>/dev/null
	(
		cd "${pks}" || exit 1
		echo base > base.txt && git add --all && git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git checkout --quiet -b prfeat && echo work > work.txt && git add --all && git commit --quiet -m work
		git push --quiet -u origin prfeat
		git checkout --quiet -b side dev && git push --quiet -u origin side
	)
	git clone --quiet -b side "${gh}/proks/origin.git" "${gh}/proks/other" 2>/dev/null
	( cd "${gh}/proks/other" || exit 1; echo moved > side.txt && git add --all && git commit --quiet -m moved && git push --quiet origin side )
	fAssert        "[dfhgf] pr ok from another branch runs"  bash -c "cd '${pks}' && PATH='${ghp}' FAKE_GH_BASE=dev FAKE_GH_HEAD=prfeat '${gitsby}' -q pr ok 7 > '${gh}/proks.log' 2>&1"
	fAssertPlan    "[dfhgg] its plan pulls the branch it's on"  '^ +git merge --ff-only origin/side'  cat "${gh}/proks.log"
	fAssertNotPlan "[dfhgh] and checks nothing out"  'git checkout'  cat "${gh}/proks.log"
	fAssert        "[dfhgj] the pull it planned is the one that ran"  fPlanRan 'git merge --ff-only'  cat "${gh}/proks.log"
	fAssert        "[dfhgk] and it ended there, with what origin had"  bash -c "cd '${pks}' && [[ \"\$(git branch --show-current)\" == side ]] && [[ \"\$(git log -1 --pretty=%s)\" == moved ]]"

	## 'pr ok <n>' from dev is the routine case, and gh deletes the PR's branch with 'branch -D'
	## either way - so unpushed commits on it have to be caught even when we aren't standing there.
	mkdir -p "${gh}/prx"
	git init --quiet --bare -b main "${gh}/prx/origin.git"
	local prx="${gh}/prx/c"
	git clone --quiet "${gh}/prx/origin.git" "${prx}" 2>/dev/null
	(
		cd "${prx}" || exit 1
		echo base > base.txt && git add --all && git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git checkout --quiet -b xfeat && echo work > work.txt && git add --all && git commit --quiet -m work
		git push --quiet -u origin xfeat
		echo more >> work.txt && git add --all && git commit --quiet -m "never pushed"
		git checkout --quiet dev
		## Local-only branch, no origin copy at all: the PR can hold none of it.
		git checkout --quiet -b xlocal && echo solo > solo.txt && git add --all && git commit --quiet -m solo
		git checkout --quiet dev
	)
	local prxEnv="PATH='${ghp}' FAKE_GH_BASE=dev FAKE_GH_HEAD=xfeat"
	fAssertFail "[dafqd] pr ok refuses unpushed commits on the PR's branch"  bash -c "cd '${prx}' && ${prxEnv} '${gitsby}' -q pr ok 7"
	## Assert the reason: the plan prints the branch name either way, so matching 'xfeat' alone
	## would pass against a build with no guard at all.
	fAssertOut  "[dafqe] and names that branch, not the current one"  "'xfeat' has commits that never reached origin"  bash -c "cd '${prx}' && ${prxEnv} '${gitsby}' -q pr ok 7 2>&1 || true"
	fAssert     "[dafqf] and leaves the branch alone"  bash -c "cd '${prx}' && git show-ref --verify --quiet refs/heads/xfeat"
	fAssert     "[dafqg] and keeps the unpushed commit reachable"  bash -c "cd '${prx}' && git log -1 --pretty=%s xfeat | grep -qx 'never pushed'"
	fAssertFail "[dafqh] pr ok refuses a branch origin has never seen"  bash -c "cd '${prx}' && PATH='${ghp}' FAKE_GH_BASE=dev FAKE_GH_HEAD=xlocal '${gitsby}' -q pr ok 8"
	## Same fixture, once the work is pushed: the guard must not stand in the way of the real thing.
	fAssert "[dafqj] pr ok accepts a fully pushed branch from dev"  bash -c "cd '${prx}' && git push --quiet origin xfeat && ${prxEnv} '${gitsby}' -q pr ok 7"
	fAssert "[dafqk] and merged what origin held"  bash -c "cd '${prx}' && git ls-tree --name-only dev | grep -qx work.txt"
	## A number gh can't resolve used to fall back to the current branch, so the plan was
	## confidently about the wrong thing and the run died after it had been confirmed - the exact
	## shape preflight exists to prevent.
	fAssertFail "[dbfgh] pr ok refuses a PR gh can't read"  bash -c "cd '${prx}' && PATH='${ghp}' FAKE_GH_PRVIEW=fail '${gitsby}' -q pr ok 99"
	fAssertOut  "[dbfgj] and names the number rather than acting on the current branch"  "Can't read PR #99" \
		bash -c "cd '${prx}' && PATH='${ghp}' FAKE_GH_PRVIEW=fail '${gitsby}' -q pr ok 99 2>&1"
	fAssertFail "[dbfgk] pr ok refuses a PR that is no longer open"  bash -c "cd '${prx}' && ${prxEnv} FAKE_GH_STATE=MERGED '${gitsby}' -q pr ok 7"
	fAssertOut  "[dbfgm] and says which state it is in"  'is merged, not open' \
		bash -c "cd '${prx}' && ${prxEnv} FAKE_GH_STATE=MERGED '${gitsby}' -q pr ok 7 2>&1"
	fAssert     "[dd5cg] pr <n> shows the PR and then its diff" \
		bash -c "cd '${prx}' && ${prxEnv} FAKE_GH_LOG='${gh}/prview.log' '${gitsby}' -q -NoFetch pr 7 >/dev/null 2>&1 && awk '/^pr view 7 \[/ { v = NR } /^pr diff 7 \[/ { d = NR } END { exit !(v && d > v) }' '${gh}/prview.log'"

	## Standing on the PR's own branch, pushed once WITHOUT -u: '@{u}' answers nothing at all, so
	## the ahead check passed and gh's '--delete-branch' took the unpushed commits with it. That is
	## the one arrangement where the guard has to ask about origin's copy by name.
	mkdir -p "${gh}/prnou"
	git init --quiet --bare -b main "${gh}/prnou/origin.git"
	local pnu="${gh}/prnou/c"
	git clone --quiet "${gh}/prnou/origin.git" "${pnu}" 2>/dev/null
	(
		cd "${pnu}" || exit 1
		echo base > base.txt && git add --all && git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git checkout --quiet -b nofeat && echo work > work.txt && git add --all && git commit --quiet -m work
		git push --quiet origin nofeat   ## no -u: on origin, but nothing here tracks it
		echo more >> work.txt && git add --all && git commit --quiet -m "never pushed"
	)
	local pnuEnv="PATH='${ghp}' FAKE_GH_BASE=dev FAKE_GH_HEAD=nofeat"
	fAssert     "[dbfgn] the fixture branch really has no upstream"  bash -c "cd '${pnu}' && ! git rev-parse --abbrev-ref '@{u}' >/dev/null 2>&1"
	fAssertFail "[dbfgp] pr ok refuses unpushed commits with no upstream to notice them"  bash -c "cd '${pnu}' && ${pnuEnv} '${gitsby}' -q pr ok 7"
	fAssertOut  "[dbfgq] and names the branch"  "'nofeat' has commits that never reached origin" \
		bash -c "cd '${pnu}' && ${pnuEnv} '${gitsby}' -q pr ok 7 2>&1"
	fAssertOut  "[df35t] and gives the push on a line of its own"  '^  git push origin nofeat$' \
		bash -c "cd '${pnu}' && ${pnuEnv} '${gitsby}' -q pr ok 7 2>&1"
	fAssert     "[dbfgr] and the commit is still reachable"  bash -c "cd '${pnu}' && git log -1 --pretty=%s nofeat | grep -qx 'never pushed'"

	## pr create: parks the work, then opens the PR against the merge target. Same fake gh.
	mkdir -p "${gh}/prnew"
	git init --quiet --bare -b main "${gh}/prnew/origin.git"
	local pnc="${gh}/prnew/c"
	git clone --quiet "${gh}/prnew/origin.git" "${pnc}" 2>/dev/null
	(
		cd "${pnc}" || exit 1
		echo base > base.txt && git add --all && git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git checkout --quiet -b pnfeat && echo work > work.txt && git add --all && git commit --quiet -m "Teach it to retry"
	)
	fAssertFail "[dadsq] pr create refuses from the merge target"  bash -c "cd '${pnc}' && git checkout --quiet dev && PATH='${ghp}' '${gitsby}' -q pr create 'nope'"
	( cd "${pnc}" && git checkout --quiet dev && echo direct > direct.txt && git add --all && git commit --quiet -m "on dev" )
	fAssert     "[dfg38] and with a commit on it, names a way off that takes the commit, which then works" \
		bash -c "cd '${pnc}' && out=\"\$(PATH='${ghp}' '${gitsby}' -q pr create 'nope' 2>&1)\"; [[ \$? != 0 ]] && grep -qF \"with 'git checkout -b <branch-name>', then 'git branch -f dev origin/dev'.\" <<< \"\${out}\" && git checkout --quiet -b prmoved && git branch -f dev origin/dev && [[ \"\$(git rev-parse dev)\" == \"\$(git rev-parse origin/dev)\" ]] && git log -1 --format=%s prmoved | grep -qx 'on dev'"
	( cd "${pnc}" && git checkout --quiet pnfeat && git branch -f dev origin/dev && { git branch --quiet -D prmoved 2>/dev/null || true; } )
	fAssertFail "[dadsr] pr create refuses an already-open PR"     bash -c "cd '${pnc}' && git checkout --quiet pnfeat && PATH='${ghp}' FAKE_GH_EXISTING=99 '${gitsby}' -q pr create"
	fAssert     "[dadss] pr create opens the PR"                   bash -c "cd '${pnc}' && PATH='${ghp}' FAKE_GH_LOG='${gh}/prnew.log' '${gitsby}' -q pr create"
	fAssert     "[dadst] pr create pushed the branch first"        bash -c "cd '${pnc}' && git ls-remote --heads origin pnfeat | grep -q pnfeat"
	fAssert     "[dadsv] pr create based the PR on the merge target"  bash -c "grep -q -- '--base dev' '${gh}/prnew.log'"
	fAssert     "[dadsw] pr create titled it from the last commit" bash -c "grep -q -- '--title Teach it to retry' '${gh}/prnew.log'"
	## An explicit title wins over the commit subject.
	(
		cd "${pnc}" || exit 1
		git checkout --quiet -b pnfeat2 && echo more > more.txt && git add --all && git commit --quiet -m "Commit subject"
	)
	fAssert "[dadsx] pr create takes an explicit title"  bash -c "cd '${pnc}' && PATH='${ghp}' FAKE_GH_LOG='${gh}/prnew2.log' '${gitsby}' -q pr create 'Explicit title' && grep -q -- '--title Explicit title' '${gh}/prnew2.log'"
	## A hotfix merges into the default branch, so its PR is based there, not on dev.
	( cd "${pnc}" && git checkout --quiet -b hotfix/prfix main && echo fix > fix.txt && git add --all && git commit --quiet -m "Fix it" )
	fAssert "[dd5ch] pr create from a hotfix bases the PR on the default branch" \
		bash -c "cd '${pnc}' && PATH='${ghp}' FAKE_GH_LOG='${gh}/prhf.log' '${gitsby}' -q pr create && grep -q -- '--base main ' '${gh}/prhf.log'"
	## pr create --staged pushes the staged edit alone, and the rest stays in the tree.
	( cd "${pnc}" && git checkout --quiet -b pnstaged dev && echo s > s.txt && echo t > t.txt && git add s.txt t.txt && git commit --quiet -m "Stage some"
	  echo s2 > s.txt && git add s.txt && echo t2 > t.txt && echo u > u.txt )
	fAssert "[ddhvm] pr create --staged opens the PR with the staged edit alone pushed" \
		bash -c "cd '${pnc}' && PATH='${ghp}' FAKE_GH_LOG='${gh}/prst.log' '${gitsby}' -q pr create --staged 'Staged only' && grep -q -- '--head pnstaged --title Staged only' '${gh}/prst.log' && [[ \"\$(git show origin/pnstaged:s.txt)\" == s2 && \"\$(git show origin/pnstaged:t.txt)\" == t ]]"
	fAssert "[ddhvn] and leaves the rest of the tree as it was" \
		bash -c "cd '${pnc}' && [[ \"\$(git status --porcelain | tr '\n' ,)\" == ' M t.txt,?? u.txt,' ]] && grep -qx t2 t.txt"
	fAssertOut "[ddhvp] pr ok still refuses --staged"  'staged works with pullcom, sync'  bash -c "cd '${pnc}' && PATH='${ghp}' '${gitsby}' -q pr ok 7 --staged 2>&1"
	## The PR names the branch the park push went to. A branch can track one of another name
	## while origin still has an older one of its own name, or push to another remote, and the
	## PR used to open from that older branch.
	local pnf="${gh}/prnew/far"
	git clone --quiet "${gh}/prnew/origin.git" "${pnf}" 2>/dev/null
	git init --quiet --bare -b main "${gh}/prnew/second.git"
	(
		cd "${pnf}" || exit 1
		git push --quiet origin origin/dev:refs/heads/pnx origin/dev:refs/heads/pnx-far origin/dev:refs/heads/pny
		git fetch --quiet && git switch --quiet -c pnx --track origin/pnx-far
	)
	fAssert "[dfh71] pr create on a branch tracking one of another name refuses under push.default=simple, with nothing to push" \
		bash -c "cd '${pnf}' && out=\"\$(PATH='${ghp}' FAKE_GH_LOG='${gh}/prfar1.log' '${gitsby}' -q pr create 'Far' 2>&1)\"; [[ \$? != 0 ]] && grep -qF 'git branch --unset-upstream' <<< \"\${out}\" && { [[ ! -f '${gh}/prfar1.log' ]] || ! grep -q '^pr create' '${gh}/prfar1.log'; }"
	( cd "${pnf}" && git config push.default upstream && echo far > far.txt && git add far.txt && git commit --quiet -m "Far work" )
	fAssert "[dfh72] under push.default=upstream it opens the PR from the branch the push went to" \
		bash -c "cd '${pnf}' && PATH='${ghp}' FAKE_GH_LOG='${gh}/prfar2.log' '${gitsby}' -q pr create 'Far' && grep -q -- '^pr create .*--head pnx-far --title Far' '${gh}/prfar2.log'"
	fAssert "[dfngf] and asks gh for an open PR from that branch, not the local one" \
		bash -c "grep -q -- '^pr list --head pnx-far ' '${gh}/prfar2.log' && ! grep -q -- '^pr list --head pnx ' '${gh}/prfar2.log'"
	fAssert "[dfh73] and origin's older branch of the same name is left as it was" \
		bash -c "cd '${pnf}' && [[ \"\$(git ls-remote origin refs/heads/pnx-far | cut -f1)\" == \"\$(git rev-parse pnx)\" && \"\$(git ls-remote origin refs/heads/pnx | cut -f1)\" == \"\$(git rev-parse origin/dev)\" ]]"
	( cd "${pnf}" && git switch --quiet -c pnd --track origin/dev )
	fAssert "[dfh75] one whose push lands on dev refuses, with nothing to push" \
		bash -c "cd '${pnf}' && out=\"\$(PATH='${ghp}' FAKE_GH_LOG='${gh}/prfar3.log' '${gitsby}' -q pr create 'Dev' 2>&1)\"; [[ \$? != 0 ]] && grep -qF \"would propose 'dev' itself\" <<< \"\${out}\" && { [[ ! -f '${gh}/prfar3.log' ]] || ! grep -q '^pr create' '${gh}/prfar3.log'; }"
	(
		cd "${pnf}" || exit 1
		git config --unset push.default
		git remote add second "${gh}/prnew/second.git" && git switch --quiet -c pny origin/dev && git push --quiet -u second pny
		echo y > y.txt && git add y.txt && git commit --quiet -m "Second work"
	)
	fAssert "[dfh74] an upstream on another remote refuses, with nothing pushed and no PR" \
		bash -c "cd '${pnf}' && out=\"\$(PATH='${ghp}' FAKE_GH_LOG='${gh}/prfar4.log' '${gitsby}' -q pr create 'Second' 2>&1)\"; [[ \$? != 0 ]] && grep -qF \"pushes to the remote 'second'\" <<< \"\${out}\" && { [[ ! -f '${gh}/prfar4.log' ]] || ! grep -q '^pr create' '${gh}/prfar4.log'; } && [[ \"\$(git -C '${gh}/prnew/second.git' rev-parse pny)\" != \"\$(git rev-parse pny)\" && \"\$(git ls-remote origin refs/heads/pny | cut -f1)\" == \"\$(git rev-parse origin/dev)\" ]]"
	## The base follows the branch the push lands on, which pr ok later reads back as the PR's
	## head and takes its target and back-merge from. It used to follow the current branch's name.
	(
		cd "${pnf}" || exit 1
		git config push.default upstream
		git push --quiet origin origin/main:refs/heads/hotfix/pnh origin/dev:refs/heads/pnplain
		git fetch --quiet && git switch --quiet -c pnhf --track origin/hotfix/pnh
		echo h > h.txt && git add h.txt && git commit --quiet -m "Hot work"
		git switch --quiet -c hotfix/pnr --track origin/pnplain
		echo r > r.txt && git add r.txt && git commit --quiet -m "Plain work"
	)
	fAssert "[dfm0q] pr create from a branch whose push lands on a hotfix branch bases the PR on the default branch" \
		bash -c "cd '${pnf}' && git switch --quiet pnhf && PATH='${ghp}' FAKE_GH_LOG='${gh}/prbase1.log' '${gitsby}' -q pr create 'Hot' && grep -q -- '^pr create --base main --head hotfix/pnh ' '${gh}/prbase1.log'"
	fAssert "[dfm0r] and the plan shows that base, on the line the run announces" \
		fPlanRan '^ +gh pr create --base main ' bash -c "cd '${pnf}' && git switch --quiet pnhf && PATH='${ghp}' '${gitsby}' -q pr create 'Hot'"
	fAssert "[dfm0s] a hotfix branch whose push lands on another branch bases it on dev" \
		bash -c "cd '${pnf}' && git switch --quiet hotfix/pnr && PATH='${ghp}' FAKE_GH_LOG='${gh}/prbase2.log' '${gitsby}' -q pr create 'Plain' && grep -q -- '^pr create --base dev --head pnplain ' '${gh}/prbase2.log'"
	( cd "${pnf}" && git switch --quiet pnhf && git config --unset push.default )

	## GitHub won't open a pull request from a branch that shares no commit with its base, and
	## said so only after the park push had published the branch.
	local pno="${gh}/prnew/orph"
	git clone --quiet "${gh}/prnew/origin.git" "${pno}" 2>/dev/null
	( cd "${pno}" || exit 1; git switch --quiet --orphan pnorph; echo o > o.txt; git add o.txt; git commit --quiet -m "Own history" )
	fAssertOut "[dfjg8] pr create on a branch whose history is its own refuses up front"  "^gitsby: 'pnorph' shares no history with 'dev', so origin won't open a pull request for it\\. Nothing was done\\. Joining unrelated histories is raw-git territory: git merge --allow-unrelated-histories origin/dev$" \
		bash -c "cd '${pno}' && PATH='${ghp}' FAKE_GH_LOG='${gh}/prorph.log' '${gitsby}' -q pr create 'Orphan' 2>&1"
	fAssert    "[dfjg9] and exits 1, with nothing pushed and no PR"  bash -c "cd '${pno}' && { PATH='${ghp}' FAKE_GH_LOG='${gh}/prorph.log' '${gitsby}' -q pr create 'Orphan' >/dev/null 2>&1; [[ \$? == 1 ]]; } && [[ -z \"\$(git ls-remote --heads origin pnorph)\" ]] && { [[ ! -f '${gh}/prorph.log' ]] || ! grep -q '^pr create' '${gh}/prorph.log'; }"
	## A shallow clone can cut off the shared commit, and the git host has the whole history.
	git clone --quiet --depth 1 --no-single-branch "file://${gh}/prnew/origin.git" "${gh}/prnew/shallow"
	( cd "${gh}/prnew/shallow" || exit 1; git switch --quiet pnfeat )
	fAssertOut "[dfjga] in a shallow clone that cuts off the shared commit, it is left to the git host"  'PR #99 is already open' \
		bash -c "cd '${gh}/prnew/shallow' && PATH='${ghp}' FAKE_GH_EXISTING=99 '${gitsby}' -q --no-fetch pr create 2>&1 || true"

	## A branch whose name starts with a dash comes from a clone or raw git, or is typed after '--',
	## and git reads it as options: 'git checkout -evil' answers "unknown switch". There is no
	## separator that rescues it in that position, so it is refused once, up front.
	local dsh="${work}/$1-dash"
	mkdir -p "${dsh}"
	git init --quiet --bare -b main "${dsh}/origin.git"
	git init --quiet -b main "${dsh}/seed"
	(
		cd "${dsh}/seed" || exit 1
		echo d > d.txt && git add --all && git commit --quiet -m init
		git push --quiet "${dsh}/origin.git" 'HEAD:refs/heads/-evil'
	)
	( cd "${dsh}/origin.git" && git symbolic-ref HEAD refs/heads/-evil )
	git clone --quiet "${dsh}/origin.git" "${dsh}/c" 2>/dev/null
	fAssert     "[dbfgs] the fixture really checked out a dash-led branch"  bash -c "[[ \"\$(git -C '${dsh}/c' branch --show-current)\" == -evil ]]"
	fAssertFail "[dbfgt] a dash-led branch name is refused before it reaches git"  bash -c "cd '${dsh}/c' && '${gitsby}' -q pullcom 'x'"
	fAssertOut  "[dbfgv] and says why"  'reads it as an option'  bash -c "cd '${dsh}/c' && '${gitsby}' -q pullcom 'x' 2>&1"
	fAssert     "[dbfgw] but status still reports the repo it is wrong about"  bash -c "cd '${dsh}/c' && '${gitsby}' -q status >/dev/null"
	## A br switch target after '--' is one too. 'checkout -f' committed the staged file and then
	## threw away the unstaged edit, at exit 0.
	git init --quiet -b main "${dsh}/sw"
	(
		cd "${dsh}/sw" || exit 1
		echo a > a.txt && echo b > b.txt && git add --all && git commit --quiet -m init
		git update-ref refs/heads/-f HEAD && git checkout --quiet -b work
		echo a2 > a.txt && git add a.txt && echo b2 > b.txt
	)
	fAssertOut  "[df521] br switch -- <dash-led branch> is refused before it reaches git"  'reads it as an option' \
		bash -c "cd '${dsh}/sw' && '${gitsby}' -q --staged br switch -- -f 2>&1"
	fAssert     "[df522] and nothing ran: no commit, and both edits still there"  bash -c "cd '${dsh}/sw' && [[ \"\$(git rev-list --count HEAD)\" == 1 && \"\$(git branch --show-current)\" == work && \"\$(git status --porcelain | tr '\n' ,)\" == 'M  a.txt, M b.txt,' ]]"

	## Identity: which account a remote-touching command acts as. A real github.com origin, since
	## the owner is parsed after insteadOf. --no-fetch and a stub gh keep it off the network.
	local idn="${gh}/ident"
	mkdir -p "${idn}"
	git init --quiet --bare -b main "${idn}/backing.git"
	git clone --quiet "${idn}/backing.git" "${idn}/c" 2>/dev/null
	(
		cd "${idn}/c" || exit 1
		echo i > i.txt && git add --all && git commit --quiet -m init && git push --quiet -u origin main
		git remote set-url origin git@github.com:acme/proj.git
	)
	local idEnv="PATH='${ghp}' FAKE_GH_LOGIN=someoneelse"
	fAssert "[daxht] gh acts as the remote's owner when it has that account" \
		bash -c "cd '${idn}/c' && ${idEnv} FAKE_GH_ACCOUNTS='someoneelse acme' FAKE_GH_LOG='${idn}/held.log' '${gitsby}' -q -NoFetch pr && grep -q 'GH_TOKEN=tok_acme' '${idn}/held.log'"
	## A fork or an org we have no account for is ordinary - it must not be touched, and must not refuse.
	fAssert "[daxhv] gh is left alone when it has no account for the owner" \
		bash -c "cd '${idn}/c' && ${idEnv} FAKE_GH_ACCOUNTS='someoneelse' FAKE_GH_LOG='${idn}/unheld.log' '${gitsby}' -q -NoFetch pr && grep -q 'GH_TOKEN=\]' '${idn}/unheld.log'"
	## -NoFetch is spelled the same to both ports (bash normalizes it), so these need no branch.
	fAssert "[daxhw] --any-identity leaves gh's active account alone" \
		bash -c "cd '${idn}/c' && ${idEnv} FAKE_GH_ACCOUNTS='someoneelse acme' FAKE_GH_LOG='${idn}/any.log' '${gitsby}' -q -NoFetch --any-identity pr && grep -q 'GH_TOKEN=\]' '${idn}/any.log'"
	## An account configured for the path wins over the remote's owner, and is the only one of the
	## two that can answer before a remote exists. Set locally here; in practice an includeIf on the
	## repo path supplies it, the same way the ssh key and commit identity already arrive.
	git clone --quiet "${idn}/backing.git" "${idn}/cfg" 2>/dev/null
	(
		cd "${idn}/cfg" || exit 1
		git remote set-url origin git@github.com:acme/proj.git
		git config gitsby.ghAccount configured
	)
	fAssert "[dayqr] a configured account wins over the remote's owner" \
		bash -c "cd '${idn}/cfg' && ${idEnv} FAKE_GH_ACCOUNTS='someoneelse acme configured' FAKE_GH_LOG='${idn}/cfg.log' '${gitsby}' -q -NoFetch pr && grep -q 'GH_TOKEN=tok_configured' '${idn}/cfg.log'"
	## No origin, so only the configured account can answer. Asked through 'raw gh', since pr
	## refuses with no remote and whoami probes before the token is set.
	mkdir -p "${idn}/noremote"
	(
		cd "${idn}/noremote" || exit 1
		git init --quiet -b main . && git commit --quiet --allow-empty -m init
		git config gitsby.ghAccount configured
	)
	fAssert "[dayqs] a configured account applies with no remote at all" \
		bash -c "cd '${idn}/noremote' && ${idEnv} FAKE_GH_ACCOUNTS='someoneelse configured' FAKE_GH_LOG='${idn}/nore.log' '${gitsby}' -q -NoFetch raw gh api user && grep -q 'GH_TOKEN=tok_configured' '${idn}/nore.log'"
	## And the refusal itself, which is what makes the line above the right shape.
	fAssertOut "[dbg5d] pr refuses outright with no remote to propose to"  'No .origin. remote' \
		bash -c "cd '${idn}/noremote' && ${idEnv} '${gitsby}' -q -NoFetch pr 2>&1"
	## The token file: absent, unreadable and empty fall back to gh's own account. In the global
	## config, the only scope gitsby reads it from.
	local idnGlobal="${idn}/gcfg"; : > "${idnGlobal}"
	local idTok="GIT_CONFIG_GLOBAL='${idnGlobal}'"
	printf 'tok_fromfile\n' > "${idn}/token.txt"
	fAssert "[dayqt] the token file is used when gh has no such account" \
		bash -c "cd '${idn}/cfg' && ${idTok} git config --global gitsby.ghTokenFile '${idn}/token.txt' && ${idTok} ${idEnv} FAKE_GH_ACCOUNTS='someoneelse' FAKE_GH_LOG='${idn}/file.log' '${gitsby}' -q -NoFetch pr && grep -q 'GH_TOKEN=tok_fromfile' '${idn}/file.log'"
	## The same key set by the repo itself is ignored: it is the one config value that turns into a
	## file read plus an environment variable handed to gh and git.
	fAssert "[dbfgx] a repo-local token file is not honored" \
		bash -c "cd '${idn}/cfg' && git config gitsby.ghTokenFile '${idn}/token.txt' && ${idEnv} FAKE_GH_ACCOUNTS='someoneelse' FAKE_GH_LOG='${idn}/localtok.log' '${gitsby}' -q -NoFetch pr && grep -q 'GH_TOKEN=\]' '${idn}/localtok.log'"
	fAssert "[dayqv] a missing token file falls back instead of failing" \
		bash -c "cd '${idn}/cfg' && ${idTok} git config --global gitsby.ghTokenFile '${idn}/absent.txt' && ${idTok} ${idEnv} FAKE_GH_ACCOUNTS='someoneelse' FAKE_GH_LOG='${idn}/miss.log' '${gitsby}' -q -NoFetch pr && grep -q 'GH_TOKEN=\]' '${idn}/miss.log'"
	: > "${idn}/blank.txt"
	fAssert "[dayqw] an empty token file falls back instead of failing" \
		bash -c "cd '${idn}/cfg' && ${idTok} git config --global gitsby.ghTokenFile '${idn}/blank.txt' && ${idTok} ${idEnv} FAKE_GH_ACCOUNTS='someoneelse' FAKE_GH_LOG='${idn}/blank.log' '${gitsby}' -q -NoFetch pr && grep -q 'GH_TOKEN=\]' '${idn}/blank.log'"
	## gh's own store outranks the file, so a rotated login is not shadowed by a stale token on disk.
	fAssert "[dayqx] gh's own account outranks the token file" \
		bash -c "cd '${idn}/cfg' && ${idTok} git config --global gitsby.ghTokenFile '${idn}/token.txt' && ${idTok} ${idEnv} FAKE_GH_ACCOUNTS='someoneelse configured' FAKE_GH_LOG='${idn}/pref.log' '${gitsby}' -q -NoFetch pr && grep -q 'GH_TOKEN=tok_configured' '${idn}/pref.log'"
	( cd "${idn}/cfg" && git config --unset gitsby.ghTokenFile )
	## Naming the account this run replaced has to be asked BEFORE the token is set, or the probe
	## answers as the token exported and the line can only ever say what it already knows.
	fAssertOut "[dbfgy] the identity block names the account gh was on before the switch"  "gh's active account is 'someoneelse'" \
		bash -c "cd '${idn}/cfg' && ${idEnv} FAKE_GH_ACCOUNTS='someoneelse configured' '${gitsby}' -q -NoFetch identity 2>&1"
	## gh's config names its own login, but a token already in the environment outranks it, and
	## only the API can say whose that is. A regression guard: the build that asked the API every
	## time passes it too.
	fAssertOut "[ddg74] a token already in the environment is named by the API, not by gh's config"  "gh's active account is 'inherited'" \
		bash -c "cd '${idn}/cfg' && ${idEnv} GH_TOKEN=tok_inherited FAKE_GH_ACCOUNTS='someoneelse configured' '${gitsby}' -q -NoFetch identity 2>&1"

	## The token-file check and the ssh probe are both round trips, and in turn the identity block
	## waited on the sum of them. Each fake round trip waits for the other to start, so asked
	## together they overlap and asked in turn they can't. The lines are checked too, so a run that
	## skipped a probe can't pass.
	local idPar="${idn}/par.gitconfig" idParFrom="" idParMet=""
	git config --file "${idPar}" gitsby.ghTokenFile "${idn}/token.txt"
	for idParFrom in status whoami; do
		: > "${idn}/meet-${idParFrom}.log"
		( cd "${idn}/cfg" && env PATH="${ghp}" FAKE_GH_LOGIN=someoneelse FAKE_GH_ACCOUNTS=someoneelse FAKE_MEET=net FAKE_MEET_LOG="${idn}/meet-${idParFrom}.log" FAKE_MEET_COUNT=2 GIT_CONFIG_GLOBAL="${idPar}" "${gitsby}" -q -NoFetch "${idParFrom}" > "${idn}/par-${idParFrom}.out" 2>&1 ) || true
		idParMet=no; if fAllMet "${idn}/meet-${idParFrom}.log" 2; then idParMet=yes; fi
		case "${idParFrom}" in
			status) fAssert "[ddg72] status in a token-file folder asks gh and ssh together" \
				bash -c "grep -q \"authenticates as 'fromfile'\" '${idn}/par-status.out' && grep -q '^SSH \.*: someoneelse ' '${idn}/par-status.out' && [[ ${idParMet} == yes ]]" ;;
			whoami) fAssert "[ddg75] whoami there does too" \
				bash -c "grep -q \"authenticates as 'fromfile'\" '${idn}/par-whoami.out' && grep -q '^SSH \.*: someoneelse ' '${idn}/par-whoami.out' && [[ ${idParMet} == yes ]]" ;;
		esac
	done

	## The listing asks gh's store about every login, and in turn it waited on each. All three have
	## to be asked before any answers. Run where no account applies, so only the listing asks.
	mkdir -p "${idn}/plain"
	cat > "${idn}/three.shcl" <<-EOF
		account.one.ghAccount   = one
		account.two.ghAccount   = two
		account.three.ghAccount = three
	EOF
	: > "${idn}/meet-list.log"
	( cd "${idn}/plain" && env PATH="${ghp}" FAKE_GH_ACCOUNTS=two FAKE_MEET=token FAKE_MEET_LOG="${idn}/meet-list.log" FAKE_MEET_COUNT=3 "${gitsby}" -q --config "${idn}/three.shcl" account list > "${idn}/par-list.out" 2>&1 ) || true
	idParMet=no; if fAllMet "${idn}/meet-list.log" 3; then idParMet=yes; fi
	fAssert "[ddg73] account list asks gh about every login together" \
		bash -c "[[ \"\$(grep -c 'token \.*: ' '${idn}/par-list.out')\" == 3 ]] && grep -q \"token \.*: gh's own store\" '${idn}/par-list.out' && [[ ${idParMet} == yes ]]"

	## The remote's owner is the step that needs no configuration at all, and it is the one step a
	## clone cannot use. The repo being cloned is as likely a stranger's as ours, and the repo we are
	## standing in is not the one being cloned - so asked either way it names an account that has
	## nothing to do with the clone, and quietly authenticates as it.
	: > "${idn}/clone.log"
	fAssert "[dbfj9] a clone asks for no token on the strength of the surrounding repo's owner" \
		bash -c "cd '${idn}/c' && ${idEnv} FAKE_GH_ACCOUNTS='someoneelse acme' FAKE_GH_LOG='${idn}/clone.log' '${gitsby}' -q repo clone '${idn}/backing.git' '${idn}/cloned' >/dev/null && ! grep -q -- '--user acme' '${idn}/clone.log'"

	## A remote we can't name an owner for gets no opinion at all.
	git clone --quiet "${idn}/backing.git" "${idn}/local" 2>/dev/null
	fAssert "[daxhx] a non-GitHub remote picks no account" \
		bash -c "cd '${idn}/local' && ${idEnv} FAKE_GH_ACCOUNTS='someoneelse acme' FAKE_GH_LOG='${idn}/plain.log' '${gitsby}' -q -NoFetch pr && grep -q 'GH_TOKEN=\]' '${idn}/plain.log'"
	## The probe must ask as the key git would push with, not as ssh's default: a per-repo
	## core.sshCommand is exactly how two accounts are kept apart on one machine, and a probe that
	## ignores it reports the wrong account confidently. The fake ssh answers as the key's basename.
	git clone --quiet "${idn}/backing.git" "${idn}/keyed" 2>/dev/null
	(
		cd "${idn}/keyed" || exit 1
		git remote set-url origin git@github.com:acme/proj.git
		git config core.sshCommand 'ssh -i /keys/keyowner -o IdentitiesOnly=yes'
	)
	fAssertOut "[daxhy] the ssh probe asks as the key git pushes with" 'SSH \.+: keyowner' \
		bash -c "cd '${idn}/keyed' && ${idEnv} '${gitsby}' -NoFetch status"
	fAssertOut "[daxhz] and the key it names is that one, not ssh's default" '^ +: File: /keys/keyowner$' \
		bash -c "cd '${idn}/keyed' && ${idEnv} '${gitsby}' -NoFetch status"

	## Hotfix branches target the default branch instead of dev, because they correct what is
	## already published. A br land on one must also merge it back to dev, or the next release undoes it.
	local hf="${work}/$1-hotfix"
	git init --quiet --bare -b main "${hf}/origin.git"
	git clone --quiet "${hf}/origin.git" "${hf}/c" 2>/dev/null
	local hfc="${hf}/c"
	(
		cd "${hfc}" || exit 1
		echo "readme v1" > README.md && mkdir -p src-go && echo shipped > src-go/main.go
		git add --all && git commit --quiet -m init && git push --quiet -u origin main
		git tag -a v1.0.0 -m v1.0.0 && git push --quiet origin v1.0.0
		git checkout --quiet -b dev && git push --quiet -u origin dev
	)
	fAssert    "[daen8] br hotfix creates the branch"  bash -c "cd '${hfc}' && '${gitsby}' -q -NoFetch br hotfix wording"
	fAssert    "[daen9] and prefixes it"               bash -c "cd '${hfc}' && [[ \"\$(git branch --show-current)\" == 'hotfix/wording' ]]"
	fAssert    "[daena] off the default branch, not dev"  bash -c "cd '${hfc}' && git merge-base --is-ancestor origin/main HEAD"
	## -q still prints the plan, it only skips the prompt - so one run proves both.
	## (Non-quiet can't be used here: with no tty gitsby fails closed before printing anything.)
	fAssertPlan "[daenb] br land plans and merges it into the default branch"  'git checkout main' \
		bash -c "cd '${hfc}' && echo 'readme v2' > README.md && '${gitsby}' -q -NoFetch update wip >/dev/null 2>&1; '${gitsby}' -q -NoFetch br land 'Reword' 2>&1"
	fAssert    "[daenc] it reached the default branch" bash -c "cd '${hfc}' && [[ \"\$(git show origin/main:README.md)\" == 'readme v2' ]]"
	fAssert    "[daend] and was merged back to dev"   bash -c "cd '${hfc}' && [[ \"\$(git show origin/dev:README.md)\" == 'readme v2' ]]"
	fAssert    "[daene] the branch is gone both sides" bash -c "cd '${hfc}' && [[ -z \"\$(git branch --list 'hotfix/*')\" ]] && [[ -z \"\$(git ls-remote --heads origin 'hotfix/*')\" ]]"
	## The back-merge takes origin's copy of the default branch by name, and a tag spelled the
	## same, on an older commit, is what git merge would read first.
	local hft="${work}/$1-hotfix-tag"
	git init --quiet --bare -b main "${hft}/origin.git"
	git clone --quiet "${hft}/origin.git" "${hft}/c" 2>/dev/null
	(
		cd "${hft}/c" || exit 1
		echo "readme v1" > README.md && git add --all && git commit --quiet -m init && git push --quiet -u origin main
		git tag origin/main
		git checkout --quiet -b dev && git push --quiet -u origin dev
	)
	fAssert    "[dd5cj] the back-merge brings the hotfix, not a tag named like origin's branch" \
		bash -c "cd '${hft}/c' && '${gitsby}' -q -NoFetch br hotfix tagged >/dev/null 2>&1 && echo 'readme v2' > README.md && '${gitsby}' -q -NoFetch br land 'Tagged' >/dev/null 2>&1; [[ \"\$(git -C '${hft}/origin.git' show refs/heads/main:README.md)\" == 'readme v2' ]] && git -C '${hft}/origin.git' merge-base --is-ancestor refs/heads/main refs/heads/dev"
	## A hotfix that changes released code leaves main ahead of every tag - say so.
	fAssertOut "[daenf] a hotfix touching the released source warns about the release"  'changes more than documentation' \
		bash -c "cd '${hfc}' && '${gitsby}' -q -NoFetch br hotfix code >/dev/null 2>&1; echo v2 > '${hfc}/src-go/main.go'; '${gitsby}' -q -NoFetch update wip >/dev/null 2>&1; '${gitsby}' -q -NoFetch br land 'Fix' 2>&1"
	## The warning reads the branch tip, and 'br land' is what commits the working tree - so an
	## uncommitted edit to it (the ordinary way of making one) has to be checked for after that.
	fAssertOut "[daepj] a hotfix warns about released code even when the edit is uncommitted"  'changes more than documentation' \
		bash -c "cd '${hfc}' && '${gitsby}' -q -NoFetch br hotfix uncommitted >/dev/null 2>&1; echo v3 > '${hfc}/src-go/main.go'; '${gitsby}' -q -NoFetch br land 'Fix uncommitted' 2>&1"
	## Every other check here runs from the top of the tree. A pathspec is read relative to the
	## current directory, so from anywhere else it matched nothing, git exited 0 with no output,
	## and the warning went missing on exactly the commands you run from wherever you are working.
	mkdir -p "${hfc}/docs"
	fAssertOut "[dbfwx] the released-code warning survives being run from a subdirectory"  'changes more than documentation' \
		bash -c "cd '${hfc}/docs' && '${gitsby}' -q -NoFetch br hotfix subdir >/dev/null 2>&1; echo v4 > '${hfc}/src-go/main.go'; '${gitsby}' -q -NoFetch br land 'Fix from below' 2>&1"
	fAssert    "[daeng] a docs-only hotfix says nothing about releases"  \
		bash -c "cd '${hfc}' && '${gitsby}' -q -NoFetch br hotfix docs >/dev/null 2>&1; echo 'readme v3' > README.md; '${gitsby}' -q -NoFetch update wip >/dev/null 2>&1; out=\"\$('${gitsby}' -q -NoFetch br land 'Docs' 2>&1)\"; ! grep -q 'changes more than documentation' <<< \"\${out}\""
	## It watched this project's own src-go/, so in any other repo a code hotfix said nothing.
	fAssertOut "[dcnqw] a hotfix to code in any other folder warns too"  'changes more than documentation' \
		bash -c "cd '${hfc}' && '${gitsby}' -q -NoFetch br hotfix lib >/dev/null 2>&1; mkdir -p lib && echo x > lib/tool.py; '${gitsby}' -q -NoFetch br land 'Fix lib' 2>&1"
	## A repo that never tagged a release has none to fall out of step with.
	local hn="${work}/$1-hotfix-notag"
	git init --quiet --bare -b main "${hn}/origin.git"
	git clone --quiet "${hn}/origin.git" "${hn}/c" 2>/dev/null
	(
		cd "${hn}/c" || exit 1
		echo a > a.txt && mkdir -p src-go && echo code > src-go/main.go
		git add --all && git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
	)
	fAssertNotOut "[dcnqx] a code hotfix in a repo with no release tags says nothing"  'NOTE: This hotfix' \
		bash -c "cd '${hn}/c' && '${gitsby}' -q -NoFetch br hotfix code >/dev/null 2>&1; echo v2 > src-go/main.go; '${gitsby}' -q -NoFetch br land 'Fix' 2>&1"
	## An empty answer read as nothing changed, when the comparison couldn't run at all.
	( cd "${hn}/c" || exit 1; git checkout --quiet main && git tag -a v1.0.0 -m v1.0.0 && git checkout --quiet --orphan hotfix/stray && git rm -rfq . && echo x > stray.go && git add stray.go && git commit --quiet -m stray )
	fAssertOut "[dcnqy] a hotfix that shares no history with main is refused, not read as unchanged"  "'hotfix/stray' shares no history with 'main'" \
		bash -c "cd '${hn}/c' && '${gitsby}' -q -NoFetch br land 'Stray' 2>&1"
	## The refusal above comes before the comparison, so only a diff that fails on its own reaches
	## the note now. A git that refuses just that diff stands in for one.
	local cmpShim="${work}/$1-cmpshim"
	mkdir -p "${cmpShim}"
	fStub "${cmpShim}/git" <<-EOF
		#!/usr/bin/env bash
		for a in "\$@"; do
			if [[ "\${a}" == *'...refs/heads/hotfix/nocompare' ]]; then echo "fatal: diff refused for this check" >&2; exit 128; fi
		done
		exec '$(command -v git)' "\$@"
	EOF
	fAssertOut "[dfq48] a hotfix whose comparison fails says it couldn't tell"  "NOTE: Couldn't tell whether this hotfix changes more than documentation\." \
		bash -c "cd '${hfc}' && '${gitsby}' -q -NoFetch br hotfix nocompare >/dev/null 2>&1; echo v5 > src-go/main.go; env PATH='${cmpShim}':\"\${PATH}\" '${gitsby}' -q -NoFetch br land 'No compare' 2>&1"
	## A back-merge conflict must leave dev untouched and the tree clean, not half-merged.
	fAssert    "[daenh] a conflicting back-merge leaves dev alone"  \
		bash -c "cd '${hfc}' && git checkout --quiet dev && echo devtext > README.md && git commit --quiet -am devtext && git push --quiet && '${gitsby}' -q -NoFetch br hotfix clash >/dev/null 2>&1 && echo hftext > README.md && '${gitsby}' -q -NoFetch update wip >/dev/null 2>&1 && '${gitsby}' -q -NoFetch br land Clash >/dev/null 2>&1; [[ \"\$(git show origin/main:README.md)\" == hftext && \"\$(git show origin/dev:README.md)\" == devtext ]]"
	fAssert    "[daenj] and the tree is not left mid-merge"  bash -c "cd '${hfc}' && [[ ! -e .git/MERGE_HEAD ]] && [[ -z \"\$(git status --porcelain)\" ]]"
	## The abort's own result was never read, so a failed one left the tree mid-merge while the run
	## said it had backed out. A git that refuses only the abort stands in for whatever stops it.
	local abortShim="${work}/$1-abortshim"
	mkdir -p "${abortShim}"
	fStub "${abortShim}/git" <<-EOF
		#!/usr/bin/env bash
		if [[ "\${1:-} \${2:-}" == "merge --abort" ]]; then echo "fatal: abort refused for this check" >&2; exit 128; fi
		exec '$(command -v git)' "\$@"
	EOF
	fAssertOut "[ddf4b] a back-merge whose abort fails says dev is still mid-merge"  "^  Why:  'git merge --abort' failed, so 'dev' is still mid-merge\.$" \
		bash -c "cd '${hfc}' && '${gitsby}' -q -NoFetch br hotfix clash2 >/dev/null 2>&1 && echo hf2text > README.md && '${gitsby}' -q -NoFetch update wip >/dev/null 2>&1 && env PATH='${abortShim}':\"\${PATH}\" '${gitsby}' -q -NoFetch br land Clash2 > '${abortShim}/back.out' 2>&1; echo \"rc=\$?\" >> '${abortShim}/back.out'; cat '${abortShim}/back.out'"
	fAssertOut "[ddf4c] and fails rather than ending in Done"  '^rc=1$'  cat "${abortShim}/back.out"
	fAssertOut "[ddf81] but says the hotfix itself is in"  "^  Kept: The hotfix is in 'main' - that part is done\." cat "${abortShim}/back.out"
	( cd "${hfc}" || exit 1; git merge --abort 2>/dev/null || true )
	## The forward merge left the tree in conflict and the merge open, on a bare step failure.
	local fm="${work}/$1-mergeclash"
	git init --quiet --bare -b main "${fm}/origin.git"
	git clone --quiet "${fm}/origin.git" "${fm}/c" 2>/dev/null
	(
		cd "${fm}/c" || exit 1
		echo base > f.txt && git add --all && git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git checkout --quiet -b clash && echo mine > f.txt && git commit --quiet -am mine && git push --quiet -u origin clash
		git checkout --quiet dev && echo theirs > f.txt && git commit --quiet -am theirs && git push --quiet
		git checkout --quiet clash
	)
	fAssertFail "[dcnqa] a conflicting br merge refuses"  bash -c "cd '${fm}/c' && '${gitsby}' -q -NoFetch br merge Clash"
	fAssert     "[dcnqb] and backs the merge out"         bash -c "cd '${fm}/c' && [[ ! -e .git/MERGE_HEAD ]] && [[ -z \"\$(git status --porcelain)\" ]]"
	fAssert     "[dcnqc] and leaves dev as it was"        bash -c "cd '${fm}/c' && [[ \"\$(git show dev:f.txt)\" == theirs && \"\$(git show origin/dev:f.txt)\" == theirs ]]"
	fAssert     "[dcnqd] and goes back to the branch"     bash -c "cd '${fm}/c' && [[ \"\$(git branch --show-current)\" == clash ]]"
	fAssertOut  "[dcnqe] and names the commands to settle it"  '^          git merge dev$'  bash -c "cd '${fm}/c' && '${gitsby}' -q -NoFetch br merge Clash 2>&1"
	## Each command on a line of its own, so a paste runs it. It was "git merge dev, then 'gitsby br merge'".
	fAssertOut  "[df35r] and the one to run after, on its own line"  '^          gitsby br merge$'  bash -c "cd '${fm}/c' && '${gitsby}' -q -NoFetch br merge Clash 2>&1"
	fAssertOut    "[ddf4d] a br merge whose abort fails says dev is still mid-merge"  "^  Why:  'git merge --abort' failed, so 'dev' is still mid-merge\.$" \
		bash -c "cd '${fm}/c' && env PATH='${abortShim}':\"\${PATH}\" '${gitsby}' -q -NoFetch br merge Clash > '${abortShim}/merge.out' 2>&1; cat '${abortShim}/merge.out'"
	fAssertNotOut "[ddf4e] and never says dev is as it was"  'as it was'  cat "${abortShim}/merge.out"
	fAssertOut    "[ddf4f] and names the commands to drop it and go back"  "^          git merge --abort\$"  cat "${abortShim}/merge.out"
	fAssertOut    "[ddf4g] including the way back to the branch"  "^          git checkout clash\$"  cat "${abortShim}/merge.out"
	## release merges dev into main the same way.
	( cd "${fm}/c" || exit 1; git merge --abort 2>/dev/null || true; git checkout --quiet main && echo mainside > f.txt && git commit --quiet -am mainside && git push --quiet && git checkout --quiet clash )
	fAssertFail "[dcnqf] a release whose dev won't merge into main refuses"  bash -c "cd '${fm}/c' && '${gitsby}' -q -NoFetch release v1.0.0"
	fAssert     "[dcnqg] and backs it out, cuts no tag, and goes back"  bash -c "cd '${fm}/c' && [[ ! -e .git/MERGE_HEAD ]] && ! git rev-parse -q --verify refs/tags/v1.0.0 >/dev/null && [[ \"\$(git branch --show-current)\" == clash ]]"
	fAssertOut  "[df35s] and names the commands to settle it, each on its own line"  '^          git merge main$'  bash -c "cd '${fm}/c' && '${gitsby}' -q -NoFetch release v1.0.0 2>&1"
	fAssertOut  "[df35v] and the release to run after, with the version typed"  '^          gitsby release v1\.0\.0$'  bash -c "cd '${fm}/c' && '${gitsby}' -q -NoFetch release v1.0.0 2>&1"
	## Feature branches must be untouched by all of this.
	fAssert    "[daenk] br create still branches off dev"  \
		bash -c "cd '${hfc}' && git checkout --quiet dev && git checkout --quiet -- . 2>/dev/null; '${gitsby}' -q -NoFetch br create feat1 && git merge-base --is-ancestor origin/dev HEAD"
	fAssertOut "[daenm] and br land still targets dev for them"  'git checkout dev' \
		bash -c "cd '${hfc}' && echo feat > feat.txt && '${gitsby}' -q -NoFetch update wip >/dev/null 2>&1; '${gitsby}' -q -NoFetch br land 'Feat' 2>&1"
	fAssertFail "[daenn] br hotfix with no name rejected"  bash -c "cd '${hfc}' && '${gitsby}' -q -NoFetch br hotfix"
	fAssertFail "[daenp] the internal token stays untypeable"  bash -c "cd '${hfc}' && '${gitsby}' -q -NoFetch br-hotfix x"
	fAssert    "[dd5ck] a name typed with the prefix doesn't get it twice" \
		bash -c "cd '${hfc}' && '${gitsby}' -q -NoFetch br hotfix hotfix/typed && [[ \"\$(git branch --show-current)\" == hotfix/typed ]]"

	## The current-branch line says where you ARE, and nothing used to connect that to where the new
	## branch comes off: it read 'dev' while the plan below it checked out main.
	## -q still prints the whole block; it only skips the prompt.
	fAssertOut "[dams0] br hotfix names the branch it will make, and its base"  '^New branch \.+: main :: hotfix/base1$' \
		bash -c "cd '${hfc}' && git checkout --quiet dev && '${gitsby}' -q -NoFetch br hotfix base1 2>&1"
	fAssertOut "[dams1] and still reports the branch you're standing on"  '^Current branch: dev' \
		bash -c "cd '${hfc}' && git checkout --quiet dev && '${gitsby}' -q -NoFetch br hotfix base2 2>&1"
	fAssertOut "[dams2] br create names dev as the base"  '^New branch \.+: dev :: base3$' \
		bash -c "cd '${hfc}' && git checkout --quiet dev && '${gitsby}' -q -NoFetch br create base3 2>&1"
	## Said once, in the pre-flight. The after-shot would be claiming a branch that already exists.
	fAssert "[dams3] and says it once, not again after the run"  \
		bash -c "cd '${hfc}' && git checkout --quiet dev && [[ \"\$('${gitsby}' -q -NoFetch br create base4 2>&1 | grep -c 'New branch')\" == 1 ]]"
	fAssertNotOut "[dams4] status claims no new branch at all"  'New branch' \
		bash -c "cd '${hfc}' && '${gitsby}' -q status 2>&1"

	## A work branch is shown against what it merges into; main/master/dev are off nothing, so they
	## stay bare - "dev :: dev" would be noise, and "main :: dev" is only true at release time.
	fAssertOut "[dams5] a feature branch shows the base it merges into"  '^Current branch: dev :: base3' \
		bash -c "cd '${hfc}' && git checkout --quiet base3 && '${gitsby}' -q status 2>&1"
	fAssertOut "[dams6] a hotfix branch shows the default branch instead"  '^Current branch: main :: hotfix/base1' \
		bash -c "cd '${hfc}' && git checkout --quiet hotfix/base1 && '${gitsby}' -q status 2>&1"
	fAssertNotOut "[dams7] dev is shown bare"  '^Current branch: [^ ]+ :: dev' \
		bash -c "cd '${hfc}' && git checkout --quiet dev && '${gitsby}' -q status 2>&1"

	## The default branch is its own line now, not a parenthetical tacked onto the branch line.
	fAssertOut "[dams8] the default branch gets its own line"  '^Default branch: main$' \
		bash -c "cd '${hfc}' && '${gitsby}' -q status 2>&1"
	fAssertNotOut "[dams9] and is no longer tacked onto the branch line"  'repo default:' \
		bash -c "cd '${hfc}' && '${gitsby}' -q status 2>&1"
	## br list never said what the default was, which is half of what a listing is for.
	fAssertOut "[damsa] br list says what the default branch is"  '^Default branch: main$' \
		bash -c "cd '${hfc}' && '${gitsby}' -q br list 2>&1"
	## No origin and no conventional name: a lone branch is the default, and so is the branch
	## an empty repo will be born on.
	local lone="${work}/$1-lonebranch"
	git init --quiet -b mainline "${lone}/one"
	( cd "${lone}/one" && echo l > l.txt && git add --all && git commit --quiet -m init )
	git init --quiet -b trunkish "${lone}/unborn"
	fAssertOut "[dd5cm] a lone local branch is the default branch"  '^Default branch: mainline$'  bash -c "cd '${lone}/one' && '${gitsby}' -q status 2>&1"
	fAssert    "[dd5cn] and br create works off it"  bash -c "cd '${lone}/one' && '${gitsby}' -q br create lonefeat && [[ \"\$(git branch --show-current)\" == lonefeat ]]"
	fAssertOut "[dd5cp] an unborn branch is the default branch"  '^Default branch: trunkish$'  bash -c "cd '${lone}/unborn' && '${gitsby}' -q status 2>&1"
	## Before the first commit, br create only renamed the unborn branch, then failed to push HEAD.
	git init --quiet -b main "${lone}/fresh"; git init --quiet --bare -b main "${lone}/fresh.git"
	( cd "${lone}/fresh" || exit 1; git remote add origin "${lone}/fresh.git"; echo f > f.txt; git add f.txt )
	fAssertOut "[dfhjx] br create before the first commit refuses up front"  "^gitsby: 'main' has no commits yet, so there is nothing to start 'nb' from\\. Publish the first commit with: gitsby repo connect$" \
		bash -c "cd '${lone}/fresh' && '${gitsby}' -q br create nb 2>&1"
	fAssert    "[dfhjy] and exits 1, still on main, with nothing pushed"  bash -c "cd '${lone}/fresh' && { '${gitsby}' -q br create nb >/dev/null 2>&1; [[ \$? == 1 ]]; } && [[ \"\$(git symbolic-ref --short HEAD)\" == main && -z \"\$(git -C '${lone}/fresh.git' for-each-ref)\" ]]"
	## br merge from a branch that shares no commit with dev parked it, checked dev out, then git
	## refused to merge unrelated histories, leaving the run on dev.
	git init --quiet --bare -b main "${lone}/rel.git"
	( cd "${lone}/fresh" || exit 1; git commit --quiet -m init; git branch dev; git switch --quiet -c long
		for n in 1 2; do echo "${n}" > "l${n}.txt"; git add "l${n}.txt"; git commit --quiet -m "l${n}"; done
		git switch --quiet dev; echo d > d.txt; git add d.txt; git commit --quiet -m d
		git push --quiet "${lone}/rel.git" main dev long )
	git init --quiet -b feat "${lone}/unrel"; git init --quiet -b solo "${lone}/own"
	( cd "${lone}/unrel" || exit 1; git remote add origin "${lone}/rel.git"; git fetch --quiet origin; echo u > u.txt; git add u.txt )
	( cd "${lone}/own" || exit 1; git remote add origin "${lone}/rel.git"; git fetch --quiet origin; echo o > o.txt; git add o.txt; git commit --quiet -m o )
	fAssertOut "[dfj98] br merge on a branch with no commits yet refuses up front"  "^gitsby: 'feat' has no commits yet, so its first would share no history with 'dev', and git won't merge that\\. Nothing was done\\. To start it from 'dev' with the work so far: git switch dev, then gitsby br create feat$" \
		bash -c "cd '${lone}/unrel' && '${gitsby}' -q br merge 2>&1"
	fAssert    "[dfj99] and exits 1, still on feat with the file staged, with nothing pushed"  bash -c "cd '${lone}/unrel' && { '${gitsby}' -q br merge >/dev/null 2>&1; [[ \$? == 1 ]]; } && [[ \"\$(git symbolic-ref --short HEAD)\" == feat && \"\$(git diff --cached --name-only)\" == u.txt && -z \"\$(git -C '${lone}/rel.git' for-each-ref refs/heads/feat)\" ]]"
	fAssertOut "[dfj9a] br merge on a branch whose history is its own refuses up front"  "^gitsby: 'solo' shares no history with 'dev', so git won't merge it\\. Nothing was done\\. Joining unrelated histories is raw-git territory: git merge --allow-unrelated-histories$" \
		bash -c "cd '${lone}/own' && '${gitsby}' -q br merge 2>&1"
	fAssert    "[dfj9b] and exits 1, still on solo, with nothing pushed"  bash -c "cd '${lone}/own' && { '${gitsby}' -q br merge >/dev/null 2>&1; [[ \$? == 1 ]]; } && [[ \"\$(git symbolic-ref --short HEAD)\" == solo && -z \"\$(git -C '${lone}/rel.git' for-each-ref refs/heads/solo)\" ]]"
	git clone --quiet --depth 1 --no-single-branch "file://${lone}/rel.git" "${lone}/shallow"
	( cd "${lone}/shallow" || exit 1; git switch --quiet long )
	fAssertOut "[dfj9c] in a shallow clone that cuts off the shared commit, it names the unshallow"  "^gitsby: 'long' shares no history with 'dev' in this shallow clone, so git won't merge it\\. Nothing was done\\. Fetch the rest first: git fetch --unshallow$" \
		bash -c "cd '${lone}/shallow' && '${gitsby}' -q br merge 2>&1"

	## gh writes act as gh's own account, not the ssh key git pushes with. A difference BOTH sides
	## know about is refused unattended; unknown (no agent, https remote, deploy key) never blocks,
	## or every CI runner breaks. A fake ssh answers the greeting GitHub really sends.
	local id="${work}/$1-ident"
	mkdir -p "${id}/bin"
	cp "${gh}/bin/gh" "${id}/bin/gh"; fStubShim "${id}/bin/gh"
	## insteadOf is no good here: 'git remote get-url' returns the REWRITTEN url, so there would be
	## no ssh url left to probe. Instead the stub doubles as the transport, so origin stays an
	## scp-style url while every push and fetch goes to a local bare.
	fStub "${id}/bin/ssh" <<-'EOF'
		#!/usr/bin/env bash
		[[ -n "${FAKE_SSH_LOG:-}" ]] && echo "$*" >> "${FAKE_SSH_LOG}"
		[[ "$1" == "-G" ]] && { printf 'user git\nhostname github.com\n'; exit 0; }
		if [[ "$1" == "-T" ]]; then
			## No FAKE_SSH_LOGIN = no usable key, which is the 'unknown' case.
			[[ -n "${FAKE_SSH_LOGIN:-}" ]] || { echo "git@github.com: Permission denied (publickey)." >&2; exit 255; }
			## Real ssh often writes a line or two of its own before the greeting; we capture stderr too.
			[[ -n "${FAKE_SSH_NOISE:-}" ]] && echo "Warning: Permanently added 'github.com' (ED25519) to the list of known hosts." >&2
			echo "Hi ${FAKE_SSH_LOGIN}! You've successfully authenticated, but GitHub does not provide shell access."
			exit 1   ## GitHub always exits 1 here; the greeting is the answer, not the status
		fi
		## Otherwise git is driving us as its transport: point the pack program at the local bare.
		for arg in "$@"; do
			case "${arg}" in
				git-upload-pack*|git-receive-pack*|git-upload-archive*)
					exec "${arg%% *}" "${FAKE_SSH_REPO}" ;;
			esac
		done
		exit 0
	EOF
	local -r idp="${id}/bin:${PATH}"
	git init --quiet --bare -b main "${id}/origin.git"
	local idc="${id}/c"
	git clone --quiet "${id}/origin.git" "${idc}" 2>/dev/null
	(
		cd "${idc}" || exit 1
		echo base > base.txt && git add --all && git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git checkout --quiet -b idfeat && echo w > w.txt && git add --all && git commit --quiet -m "Work"
		git remote set-url origin git@github_test:x/y.git
	)
	local idEnv="PATH='${idp}' FAKE_SSH_REPO='${id}/origin.git'"
	fAssertFail "[dae5e] gh/ssh identity mismatch refused unattended" \
		bash -c "cd '${idc}' && ${idEnv} FAKE_GH_LOGIN=alice FAKE_SSH_LOGIN=bob '${gitsby}' -q -NoFetch pr create 'T'"
	fAssertOut  "[dae5f] and the refusal names both accounts"  "acts as 'alice'.*authenticates as 'bob'" \
		bash -c "cd '${idc}' && ${idEnv} FAKE_GH_LOGIN=alice FAKE_SSH_LOGIN=bob '${gitsby}' -q -NoFetch pr create 'T' 2>&1 || true"
	fAssertFail "[dae5g] the mismatch refusal happens before anything runs" \
		bash -c "cd '${idc}' && ${idEnv} FAKE_GH_LOGIN=alice FAKE_SSH_LOGIN=bob '${gitsby}' -q -NoFetch pr create 'T'; git -C '${idc}' ls-remote --heads origin idfeat | grep -q idfeat"
	fAssert     "[dae5h] unknown ssh identity does not block"  \
		bash -c "cd '${idc}' && ${idEnv} FAKE_GH_LOGIN=alice '${gitsby}' -q -NoFetch pr create 'T'"
	fAssertOut  "[dae5j] and says there was nothing to compare"  'no ssh identity to compare' \
		bash -c "cd '${idc}' && ${idEnv} FAKE_GH_LOGIN=alice '${gitsby}' -q -NoFetch pr create 'T' 2>&1"
	fAssert     "[dae5k] matching identities proceed"  \
		bash -c "cd '${idc}' && ${idEnv} FAKE_GH_LOGIN=same FAKE_SSH_LOGIN=same '${gitsby}' -q -NoFetch pr create 'T'"
	fAssertOut  "[dae5m] the identity block names the gh account"  'GitHub \(gh\) [.]*: same' \
		bash -c "cd '${idc}' && ${idEnv} FAKE_GH_LOGIN=same FAKE_SSH_LOGIN=same '${gitsby}' -q -NoFetch pr create 'T' 2>&1"
	local anyIdFlag="--any-identity"
	fAssert     "[dae5n] the override flag proceeds through a mismatch"  \
		bash -c "cd '${idc}' && ${idEnv} FAKE_GH_LOGIN=alice FAKE_SSH_LOGIN=bob '${gitsby}' -q -NoFetch ${anyIdFlag} pr create 'T'"
	fAssertOut  "[dae5p] and the mismatch is still on the identity line"  "NOT the ssh key's account" \
		bash -c "cd '${idc}' && ${idEnv} FAKE_GH_LOGIN=alice FAKE_SSH_LOGIN=bob '${gitsby}' -q -NoFetch ${anyIdFlag} pr create 'T' 2>&1"
	## The identity line, the gh line and the push gate each ask who the key is. One round trip
	## answers all three, on a link that may be slow or dead.
	: > "${id}/probe.log"
	fAssert     "[deytz] a write asks the ssh identity once"  \
		bash -c "cd '${idc}' && ${idEnv} FAKE_SSH_LOG='${id}/probe.log' FAKE_GH_LOGIN=alice FAKE_SSH_LOGIN=bob '${gitsby}' -q -NoFetch ${anyIdFlag} pr create 'T' >/dev/null 2>&1; [[ \"\$(grep -c -- '^-T ' '${id}/probe.log')\" == 1 ]]"
	## Read-only pr never pays for the ssh probe, so a mismatch can't block looking.
	fAssert     "[dae5q] a mismatch does not block read-only pr"  \
		bash -c "cd '${idc}' && ${idEnv} FAKE_GH_LOGIN=alice FAKE_SSH_LOGIN=bob '${gitsby}' -q -NoFetch pr"
	## ssh writes host-key and missing-identity warnings ahead of the greeting, and we read both
	## streams - so the greeting is not reliably the first line. Anchoring to the whole output
	## answered 'unknown' for exactly the multi-key setups this check exists for.
	fAssertFail "[daepk] a warning line before the greeting still resolves the ssh identity" \
		bash -c "cd '${idc}' && ${idEnv} FAKE_SSH_NOISE=1 FAKE_GH_LOGIN=alice FAKE_SSH_LOGIN=bob '${gitsby}' -q -NoFetch pr create 'T'"
	fAssertOut  "[daepm] and it still names both accounts"  "acts as 'alice'.*authenticates as 'bob'" \
		bash -c "cd '${idc}' && ${idEnv} FAKE_SSH_NOISE=1 FAKE_GH_LOGIN=alice FAKE_SSH_LOGIN=bob '${gitsby}' -q -NoFetch pr create 'T' 2>&1 || true"

	## repo create has no origin yet, but gh's is knowable: 'git@github.com:owner/name.git'. Run
	## from a plain folder, so a stale exit status can't stand in for the login. ssh protocol, or
	## there'd be no ssh identity.
	local rcEnv="PATH='${idp}' FAKE_GH_VIEW=notfound FAKE_GH_PROTO=ssh"
	mkdir -p "${id}/rc-bad"; echo x > "${id}/rc-bad/x.txt"
	fAssertFail "[dae9d] repo create refuses a mismatched identity before creating anything" \
		bash -c "cd '${id}/rc-bad' && ${rcEnv} FAKE_GH_LOGIN=alice FAKE_SSH_LOGIN=bob FAKE_GH_REMOTE='${id}/rc-bad.git' '${gitsby}' -q repo create me/proj"
	fAssert     "[dae9e] and it neither created the remote nor inited the directory" \
		bash -c "[[ ! -e '${id}/rc-bad.git' && ! -e '${id}/rc-bad/.git' ]]"
	mkdir -p "${id}/rc-ok"; echo x > "${id}/rc-ok/x.txt"
	fAssertOut  "[dae9f] repo create resolves gh's account from a plain directory"  'GitHub \(gh\) [.]*: same' \
		bash -c "cd '${id}/rc-ok' && ${rcEnv} FAKE_GH_LOGIN=same FAKE_SSH_LOGIN=same FAKE_GH_REMOTE='${id}/rc-ok.git' '${gitsby}' -q repo create me/proj 2>&1"
	mkdir -p "${id}/rc-https"; echo x > "${id}/rc-https/x.txt"
	fAssert     "[dae9g] an https protocol leaves nothing to compare, so it proceeds" \
		bash -c "cd '${id}/rc-https' && ${rcEnv} FAKE_GH_PROTO=https FAKE_GH_LOGIN=alice FAKE_SSH_LOGIN=bob FAKE_GH_REMOTE='${id}/rc-https.git' '${gitsby}' -q repo create me/proj"
	## connect sets the same kind of origin, onto a repo that already exists.
	mkdir -p "${id}/rn-bad"; ( cd "${id}/rn-bad" && git init --quiet -b main && echo x > x.txt && git add --all && git commit --quiet -m init )
	local rnEnv="PATH='${idp}' FAKE_GH_VIEW=empty FAKE_GH_PROTO=ssh FAKE_GH_LOGIN=alice FAKE_SSH_LOGIN=bob"
	fAssertOut  "[dd5cq] repo connect owner/name refuses a mismatched identity"  "acts as 'alice'.*authenticates as 'bob'" \
		bash -c "cd '${id}/rn-bad' && ${rnEnv} '${gitsby}' -q repo connect me/proj 2>&1"
	fAssert     "[dd5cr] and adds no origin" \
		bash -c "! git -C '${id}/rn-bad' remote get-url origin >/dev/null 2>&1"

	## 'sync' pushes with git rather than writing through gh, so the comparison above never covered
	## it: the command that sends your work to a remote compared nothing at all. This asks the other
	## half of the same question - is the account this folder resolved to the one origin will
	## actually authenticate as? Last in this block because a passing sync really does push.
	local idCanon="${idc}"; ((isWindows)) && idCanon="$( cd "${idc}" && pwd -W )"
	cat > "${id}/mine.shcl" <<-EOF
		account.mine.path      = ${idCanon}
		account.mine.ghAccount = alice
	EOF
	cat > "${id}/theirs.shcl" <<-EOF
		account.mine.path      = ${idCanon}
		account.mine.ghAccount = bob
	EOF
	local idSync="cd '${idc}' && ${idEnv} GITSBY_CONFIG= FAKE_SSH_LOGIN=bob"
	fAssertFail   "[db605] sync refuses when the folder's account is not the key's" \
		bash -c "${idSync} '${gitsby}' -q -NoFetch --config '${id}/mine.shcl' sync 'W'"
	fAssertOut    "[db606] and the refusal names both"  "account is 'alice'.*authenticates as 'bob'" \
		bash -c "${idSync} '${gitsby}' -q -NoFetch --config '${id}/mine.shcl' sync 'W' 2>&1 || true"
	fAssert       "[db607] the refusal happens before the push" \
		bash -c "${idSync} '${gitsby}' -q -NoFetch --config '${id}/mine.shcl' sync 'W'; ! git -C '${idc}' ls-remote --heads origin idfeat 2>/dev/null | grep -q idfeat"
	fAssertNotOut "[db608] --any-identity says the difference is intended"  "authenticates as 'bob'" \
		bash -c "${idSync} '${gitsby}' -q -NoFetch --any-identity --config '${id}/mine.shcl' sync 'W' 2>&1 || true"
	## A blank ssh command split into nothing, and reading its first word crashed the run.
	fAssertOut    "[dcnp2] a blank GIT_SSH_COMMAND is read as plain ssh in the comparison"  "account is 'alice'.*authenticates as 'bob'" \
		bash -c "${idSync} GIT_SSH_COMMAND=' ' '${gitsby}' -q -NoFetch --config '${id}/mine.shcl' sync 'W' 2>&1 || true"
	git -C "${idc}" config core.sshCommand ' '
	fAssertOut    "[dcnp3] and so is a blank core.sshCommand"  "account is 'alice'.*authenticates as 'bob'" \
		bash -c "${idSync} '${gitsby}' -q -NoFetch --config '${id}/mine.shcl' sync 'W' 2>&1 || true"
	git -C "${idc}" config --unset core.sshCommand
	## No configured account at all: the owner of the remote is a guess about a repo, not a claim
	## about who you are, so comparing it would fire for every single-account user.
	fAssertNotOut "[db609] an unconfigured account is never compared"  'authenticates as' \
		bash -c "${idSync} '${gitsby}' -q -NoFetch --config /dev/null sync 'W' 2>&1 || true"
	fAssertNotOut "[db60a] and a matching account does not fire"  'authenticates as' \
		bash -c "${idSync} '${gitsby}' -q -NoFetch --config '${id}/theirs.shcl' sync 'W' 2>&1 || true"
	## The interactive warning says gh acts only where gh is the one acting. sync pushes with git
	## alone, so naming gh's account there points at the wrong tool.
	if ((hasPty)); then
		fAssertOut    "[dd5cs] an interactive sync warns about the account"  'WRONG ACCOUNT' \
			fAnswerPrompt n "${idSync} '${gitsby}' -NoFetch --config '${id}/mine.shcl' sync 'W'"
		fAssertNotOut "[dd5ct] and does not say gh does the GitHub side"  'gh does the GitHub side' \
			fAnswerPrompt n "${idSync} '${gitsby}' -NoFetch --config '${id}/mine.shcl' sync 'W'"
		fAssertOut    "[dd5cv] an interactive pr create does say it"  'gh does the GitHub side of this, so it happens as .alice.' \
			fAnswerPrompt n "cd '${idc}' && ${idEnv} FAKE_GH_LOGIN=alice FAKE_SSH_LOGIN=bob '${gitsby}' -NoFetch pr create 'T'"
	else
		fSkipBlock "the interactive sync warning (no pty)"
	fi
	## Keyed on pushing, not on mutating: 'pullcom' commits locally and sends nothing, so the key
	## origin would push with is nothing to refuse over - and the refusal paid a live ssh probe for
	## a command that never reaches the network.
	fAssert       "[dbfgz] pullcom is not refused over the key origin would push with" \
		bash -c "${idSync} '${gitsby}' -q -NoFetch --config '${id}/mine.shcl' pullcom 'Local only'"

	## pr ok refuses to merge while work is still only local: gh merges what origin has, then
	## deletes the branch, so anything unpushed would be outside both the PR and the merge.
	mkdir -p "${gh}/prguard"
	git init --quiet --bare -b main "${gh}/prguard/origin.git"
	local pgc="${gh}/prguard/c"
	git clone --quiet "${gh}/prguard/origin.git" "${pgc}" 2>/dev/null
	(
		cd "${pgc}" || exit 1
		echo base > base.txt && git add --all && git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git checkout --quiet -b pgfeat && echo w > w.txt && git add --all && git commit --quiet -m work
		git push --quiet -u origin pgfeat
	)
	fAssertFail "[dadsy] pr ok refuses a dirty tree"  bash -c "cd '${pgc}' && echo dirt > dirt.txt && PATH='${ghp}' '${gitsby}' -q pr ok 7"
	fAssert     "[dadsz] pr ok left the dirty work alone"  bash -c "cd '${pgc}' && [[ -f dirt.txt ]] && [[ \"\$(git branch --show-current)\" == pgfeat ]]"
	fAssertFail "[dadt0] pr ok refuses unpushed commits"  bash -c "cd '${pgc}' && rm -f dirt.txt && echo u > u.txt && git add --all && git commit --quiet -m unpushed && PATH='${ghp}' '${gitsby}' -q pr ok 7"
	fAssert     "[dadt1] pr ok kept the unpushed commit"  bash -c "cd '${pgc}' && git log -1 --pretty=%s | grep -qx unpushed"
	fAssert     "[dadt2] pr ok proceeds once synced"  bash -c "cd '${pgc}' && git push --quiet && PATH='${ghp}' FAKE_GH_BASE=dev '${gitsby}' -q pr ok 7"
	## A submodule's own untracked files aren't work this repo could push, so they don't stop it.
	mkdir -p "${gh}/prsub"
	git init --quiet -b main "${gh}/prsub/child"
	( cd "${gh}/prsub/child" && echo c > c.txt && git add --all && git commit --quiet -m child )
	git init --quiet --bare -b main "${gh}/prsub/origin.git"
	local psc="${gh}/prsub/c"
	git clone --quiet "${gh}/prsub/origin.git" "${psc}" 2>/dev/null
	(
		cd "${psc}" || exit 1
		echo base > base.txt && git add --all
		git -c protocol.file.allow=always submodule --quiet add "${gh}/prsub/child" child
		git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git checkout --quiet -b psfeat && echo w > w.txt && git add --all && git commit --quiet -m work && git push --quiet -u origin psfeat
		echo u > child/untracked.txt
	)
	fAssert     "[dfg1v] pr ok isn't stopped by a submodule's own untracked files"  bash -c "cd '${psc}' && PATH='${ghp}' FAKE_GH_BASE=dev '${gitsby}' -q pr ok 7 && git ls-tree --name-only dev | grep -qx w.txt"

	## Which branch a PR merges into, and whether it's a hotfix, belong to the PR - not to wherever
	## you happen to be standing. 'pr ok <n>' is routinely run from dev, on someone else's branch.
	local pk="${gh}/prhead"
	git init --quiet --bare -b main "${pk}/origin.git"
	local pkc="${pk}/c"
	git clone --quiet "${pk}/origin.git" "${pkc}" 2>/dev/null
	(
		cd "${pkc}" || exit 1
		echo base > base.txt && echo "readme v1" > README.md
		git add --all && git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git checkout --quiet main && git checkout --quiet -b hotfix/api
		echo "readme v2" > README.md && git commit --quiet -am "Fix wording" && git push --quiet -u origin hotfix/api
		git checkout --quiet dev
	)
	fAssertPlan "[daepn] pr ok plans the back-merge for a hotfix PR accepted from dev"  'git merge origin/main' \
		bash -c "cd '${pkc}' && PATH='${ghp}' FAKE_GH_HEAD=hotfix/api FAKE_GH_BASE=main '${gitsby}' -q pr ok 7 2>&1"
	fAssert    "[daepp] and the hotfix reached the default branch"  bash -c "cd '${pkc}' && [[ \"\$(git show origin/main:README.md)\" == 'readme v2' ]]"
	fAssert    "[daepq] and was merged back to dev"               bash -c "cd '${pkc}' && [[ \"\$(git show origin/dev:README.md)\" == 'readme v2' ]]"
	## The converse: standing on a hotfix branch must not make someone else's feature PR one.
	(
		cd "${pkc}" || exit 1
		git checkout --quiet dev && git checkout --quiet -b pkfeat && echo f > f.txt
		git add --all && git commit --quiet -m feat && git push --quiet -u origin pkfeat
		git checkout --quiet -b hotfix/standing && git push --quiet -u origin hotfix/standing
	)
	fAssertNotPlan "[daepr] a feature PR accepted from a hotfix branch plans no back-merge"  'git merge origin/main' \
		bash -c "cd '${pkc}' && PATH='${ghp}' FAKE_GH_HEAD=pkfeat FAKE_GH_BASE=dev '${gitsby}' -q pr ok 8 2>&1"
	## The prune fetch after the merge is a round trip like any other: in the plan, announced when
	## it runs, and declined by --no-fetch along with the pull it feeds.
	fAssert        "[df027] pr ok plans the prune fetch after the merge, and runs it as planned" \
		fPlanRan 'git fetch --prune origin' bash -c "cd '${pkc}' && PATH='${ghp}' FAKE_GH_HEAD=pkfeat FAKE_GH_BASE=dev '${gitsby}' -q pr ok 8 2>&1"
	fAssertNotPlan "[df028] and --no-fetch leaves it out"  'git fetch' \
		bash -c "cd '${pkc}' && PATH='${ghp}' FAKE_GH_HEAD=pkfeat FAKE_GH_BASE=dev '${gitsby}' -q -NoFetch pr ok 8 2>&1"

	## A PR opened on the git host's page can go into another base than its head's name gives, and
	## the git host merges it there. pr ok checks out that base, and owes dev a back-merge only when
	## the base is main.
	mkdir -p "${gh}/prbase"
	git init --quiet --bare -b main "${gh}/prbase/origin.git"
	local pbc="${gh}/prbase/c"
	git clone --quiet "${gh}/prbase/origin.git" "${pbc}" 2>/dev/null
	(
		cd "${pbc}" || exit 1
		echo base > base.txt && git add --all && git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git checkout --quiet -b pbplain dev && echo plain > plain.txt && git add --all && git commit --quiet -m plain && git push --quiet -u origin pbplain
		git checkout --quiet -b hotfix/pbx main && echo fix > fix.txt && git add --all && git commit --quiet -m fix && git push --quiet -u origin hotfix/pbx
	)
	fAssert        "[dfnbj] pr ok of a hotfix PR opened against dev runs"  bash -c "cd '${pbc}' && PATH='${ghp}' FAKE_GH_HEAD=hotfix/pbx FAKE_GH_BASE=dev '${gitsby}' -q pr ok 7 > '${gh}/prbase1.log' 2>&1"
	fAssertNotPlan "[dfnbk] and checks out dev, where it went, not main"  'git checkout main'  cat "${gh}/prbase1.log"
	fAssert        "[dfq5b] and names the PR's branch and its base above the plan"  bash -c "grep -qE '^Pull request \\.+: #7 from hotfix/pbx into dev\$' <<< \"\$(awk '/Going to do/{exit} 1' '${gh}/prbase1.log')\""
	fAssertNotPlan "[dfnbm] and plans no back-merge, since main never got it"  'git merge origin/main'  cat "${gh}/prbase1.log"
	fAssert        "[dfnbn] and ends on dev, with the fix in dev and not in main"  bash -c "cd '${pbc}' && [[ \"\$(git branch --show-current)\" == dev ]] && git cat-file -e origin/dev:fix.txt && ! git cat-file -e origin/main:fix.txt 2>/dev/null"
	fAssertPlan    "[dfnbp] pr ok of a plain PR opened against main plans the back-merge"  'git merge origin/main' \
		bash -c "cd '${pbc}' && git checkout --quiet pbplain && PATH='${ghp}' FAKE_GH_HEAD=pbplain FAKE_GH_BASE=main '${gitsby}' -q pr ok 8 2>&1"
	fAssert        "[dfnbq] and dev gets the work through it"  bash -c "cd '${pbc}' && git cat-file -e origin/main:plain.txt && git cat-file -e origin/dev:plain.txt"
	(
		cd "${pbc}" || exit 1
		git checkout --quiet -b pbnext dev && echo next > next.txt && git add --all && git commit --quiet -m next && git push --quiet -u origin pbnext
		git checkout --quiet dev
	)
	fAssertOut     "[dfnbr] pr ok refuses a base shaped like an option, read from gh"  "Branch '-pb' starts with a dash" \
		bash -c "cd '${pbc}' && PATH='${ghp}' FAKE_GH_HEAD=pbnext FAKE_GH_BASE=-pb '${gitsby}' -q pr ok 9 2>&1 || true"
	fAssertOut     "[dfnbs] and a base this clone has no copy of, naming the fetch"  "git fetch origin pbgone:refs/remotes/origin/pbgone" \
		bash -c "cd '${pbc}' && git checkout --quiet pbnext && PATH='${ghp}' FAKE_GH_HEAD=pbnext FAKE_GH_BASE=pbgone '${gitsby}' -q pr ok 9 2>&1 || true"
	fAssert        "[dfnbt] before anything merged"  bash -c "cd '${pbc}' && PATH='${ghp}' FAKE_GH_LOG='${gh}/prbase3.log' FAKE_GH_HEAD=pbnext FAKE_GH_BASE=pbgone '${gitsby}' -q pr ok 9 >/dev/null 2>&1; [[ \$? == 1 ]] && ! grep -q '^pr merge' '${gh}/prbase3.log' && git ls-remote --exit-code --heads origin pbnext >/dev/null"
	## Every tool's merge deletes the PR's branch, so a PR from dev or main, opened on the git host's
	## page, is refused before the plan rather than taking that branch with it.
	fAssertOut     "[dfncq] pr ok refuses a PR from dev into main, naming release"  "PR #9 proposes 'dev', a protected branch.*as a release:" \
		bash -c "cd '${pbc}' && PATH='${ghp}' FAKE_GH_HEAD=dev FAKE_GH_BASE=main '${gitsby}' -q pr ok 9 2>&1 || true"
	fAssert        "[dfncr] before anything merged, with dev kept on origin and here"  bash -c "cd '${pbc}' && PATH='${ghp}' FAKE_GH_LOG='${gh}/prbase4.log' FAKE_GH_HEAD=dev FAKE_GH_BASE=main '${gitsby}' -q pr ok 9 >/dev/null 2>&1; [[ \$? == 1 ]] && ! grep -q '^pr merge' '${gh}/prbase4.log' && git ls-remote --exit-code --heads origin dev >/dev/null && git rev-parse --verify --quiet refs/heads/dev >/dev/null"
	fAssertOut     "[dfncs] and a PR from main into dev"  "PR #9 proposes 'main', a protected branch" \
		bash -c "cd '${pbc}' && PATH='${ghp}' FAKE_GH_HEAD=main FAKE_GH_BASE=dev '${gitsby}' -q pr ok 9 2>&1 || true"
	fAssertNotOut  "[dfnct] without the release hint, which is only for dev into main"  "as a release" \
		bash -c "cd '${pbc}' && PATH='${ghp}' FAKE_GH_HEAD=main FAKE_GH_BASE=dev '${gitsby}' -q pr ok 9 2>&1 || true"
	## A fork's pull request proposes the fork's branch, whatever it's called, and its merge takes
	## nothing of origin's or ours. So one from a fork's main merges, and a branch here that only
	## shares the name of a fork's isn't asked about or deleted. GitHub keeps the fork's commits on
	## origin as refs/pull/<n>/head.
	(
		cd "${pbc}" || exit 1
		git fetch --quiet origin && git checkout --quiet main
		git checkout --quiet -b pbfork origin/dev && echo fork > fork.txt && git add --all && git commit --quiet -m fork
		git push --quiet origin pbfork:refs/pull/10/head && git checkout --quiet main && git branch --quiet -D pbfork
		git checkout --quiet -b pblocal main && echo mine > mine.txt && git add --all && git commit --quiet -m mine && git checkout --quiet main
	)
	local pbFork="PATH='${ghp}' FAKE_GH_FORK=1 FAKE_GH_BASE=dev"
	fAssert        "[dfq0w] pr ok of a fork's PR from its main into dev runs"  bash -c "cd '${pbc}' && ${pbFork} FAKE_GH_HEAD=main FAKE_GH_LOG='${gh}/prfork.log' '${gitsby}' -q pr ok 10 > '${gh}/prfork1.log' 2>&1"
	fAssertOut     "[dfq5c] and names it as a fork's branch"  "^Pull request \\.+: #10 from a fork's main into dev\$"  cat "${gh}/prfork1.log"
	fAssert        "[dfq0x] and gh merges it with no branch delete"  bash -c "grep -q '^pr merge 10 --merge \[' '${gh}/prfork.log'"
	fAssert        "[dfq0y] and main is kept here and on origin, with the fork's work in dev"  bash -c "cd '${pbc}' && git rev-parse --verify --quiet refs/heads/main >/dev/null && git ls-remote --exit-code --heads origin main >/dev/null && git cat-file -e origin/dev:fork.txt"
	fAssert        "[dfq0z] and stays on main, which it pulls, since origin's main is still there"  bash -c "cd '${pbc}' && [[ \"\$(git branch --show-current)\" == main ]] && ! grep -q 'git checkout' '${gh}/prfork1.log'"
	(
		cd "${pbc}" || exit 1
		git checkout --quiet -b pbfork2 origin/dev && echo fork2 > fork2.txt && git add --all && git commit --quiet -m fork2
		git push --quiet origin pbfork2:refs/pull/11/head && git checkout --quiet main && git branch --quiet -D pbfork2
	)
	fAssert        "[dfq10] a fork's PR from a branch named like one only here runs, with no push asked for"  bash -c "cd '${pbc}' && ${pbFork} FAKE_GH_HEAD=pblocal '${gitsby}' -q pr ok 11 >/dev/null 2>&1"
	fAssert        "[dfq11] and that branch is kept here, with its own commit"  bash -c "cd '${pbc}' && [[ \"\$(git log -1 --pretty=%s pblocal)\" == mine ]] && git cat-file -e origin/dev:fork2.txt"

	## The bash version gate. Bash build only - the PowerShell one needs no bash at all.
	local vg="${work}/vgate"
	mkdir -p "${vg}/bin"
	## Raise the floor past any real bash so the gate fires on this one. Everything below the
	## gate is 4.x syntax, so a clean refusal also proves nothing below it was reached.
	sed 's/-lt 4 \]\]/-lt 99 ]]/' "${root}/legacy/bin/gitsby" > "${vg}/gitsby"
	chmod +x "${vg}/gitsby"
	local vgRun="PATH='${vg}/bin:${PATH}' '${vg}/gitsby' status"
	printf '#!/usr/bin/env bash\necho Linux\n' > "${vg}/bin/uname"; chmod +x "${vg}/bin/uname"
	fAssertFail   "[daeps] too old a bash is refused"                 bash -c "${vgRun}"
	fAssertOut    "[daept] and the refusal names the requirement"     'needs bash 4.4 or newer'  bash -c "${vgRun}"
	fAssertNotOut "[daepv] and raises no shell error of its own"      'bad substitution|invalid shell option|syntax error'  bash -c "${vgRun}"
	## A fake uname picks the platform arm, so all three can be checked from one box.
	local spec="" plat="" pat=""
	for spec in "Darwin:brew install bash" "FreeBSD:pkg install bash" "Linux:package manager"; do
		plat="${spec%%:*}"; pat="${spec#*:}"
		printf '#!/usr/bin/env bash\necho %s\n' "${plat}" > "${vg}/bin/uname"; chmod +x "${vg}/bin/uname"
		fAssertOut "[daepw] and tells ${plat} users what to install"  "${pat}"  bash -c "${vgRun}"
	done
	## macOS pins /bin/bash at 3.2 forever, so installing a newer one only helps via PATH.
	fAssert "[daepx] gitsby resolves bash through PATH, not /bin/bash"  bash -c "head -1 '${root}/legacy/bin/gitsby' | grep -qx '#!/usr/bin/env bash'"
	## A hotfix starts from the v2.1.0 tag, so anything else added here would never be released.
	fAssert "[deyvs] legacy/ has the six frozen deliverables and its README, and nothing else" \
		test "$(cd "${root}" && git ls-files legacy | tr '\n' ' ')" = 'legacy/README.md legacy/bin/gitsby legacy/bin/gitsby.ps1 legacy/install-dev.bash legacy/install-dev.ps1 legacy/install.bash legacy/install.ps1 '

	## Installer options. These run once, not per implementation, and never reach the network:
	## every check either exits during argument parsing, or uses --release (which names the ref
	## outright, so no latest-release lookup) and stops at the confirmation.
	local inst="${root}/legacy/install.bash"
	fAssert     "[daf78] installer --help works"                    bash -c "bash '${inst}' --help"
	fAssertOut  "[daf79] and documents --release"                   '--release dev[|]stable'    bash -c "bash '${inst}' --help"
	fAssertOut  "[daf7a] and documents --target"                    '--target user[|]system'    bash -c "bash '${inst}' --help"
	fAssertOut  "[daf7b] and documents --arch"                      '--arch x64[|]amd64[|]arm64' bash -c "bash '${inst}' --help"
	## Assert the reason, not only the failure: an installer that never heard of --target also
	## exits nonzero here, so a bare exit-code check would pass with the option missing entirely.
	fAssertFail "[daf7c] installer exits nonzero on a bad --target"  bash -c "bash '${inst}' --target bogus"
	fAssertOut  "[daf7d] installer refuses a bad --target"           "--target takes"            bash -c "bash '${inst}' --target bogus"
	fAssertOut  "[daf7e] installer refuses a bad --arch"             "--arch takes"              bash -c "bash '${inst}' --arch sparc"
	fAssertOut  "[daf7f] installer refuses a bad --release"          "--release takes"           bash -c "bash '${inst}' --release beta"
	fAssertOut  "[daf7g] installer refuses --release with --ref"     'Use --release or --ref'    bash -c "bash '${inst}' --release dev --ref main"
	fAssertOut  "[daf7h] installer refuses a valueless --target"     "--target needs a value"    bash -c "bash '${inst}' --target"
	## A ref is interpolated into a download URL, so a path-shaped one installs a script from
	## some other repo while the printed plan still names this one.
	fAssertOut  "[dafr4] installer refuses a path-shaped --ref"      'not a path'                bash -c "bash '${inst}' -y --ref '../../evil/repo/main'"
	fAssertOut  "[dafr5] installer refuses an absolute --ref"        'not a path'                bash -c "bash '${inst}' -y --ref '/etc/passwd'"
	fAssertOut  "[dafr6] installer refuses a shell-shaped --ref"     "aren't valid in a git ref" bash -c "bash '${inst}' -y --ref 'a b;id'"
	## Reading the printed plan needs the confirmation to refuse rather than block. install.bash
	## falls back to /dev/tty when stdin is not one, so this needs setsid - or, failing that, a
	## shell that has no /dev/tty to fall back to. Neither, and there is no safe way to ask.
	if ((shNoTty)); then
		local iHome="${work}/insthome"; mkdir -p "${iHome}"
		local iRun="${noTty[*]} env HOME='${iHome}' bash '${inst}' --release dev"
		fAssertOut "[daf7j] --target user installs under HOME"      "insthome/\.local/bin/gitsby"  bash -c "${iRun} --target user </dev/null"
		fAssertOut "[daf7k] --target system installs system-wide"   '/usr/local/bin/gitsby'        bash -c "${iRun} --target system </dev/null"
		fAssertOut "[daf7m] -s still means --target system"         '/usr/local/bin/gitsby'        bash -c "${iRun} -s </dev/null"
		fAssertOut "[daf7n] --arch is taken but reported inert"     'Ignore --arch arm64'          bash -c "${iRun} --arch arm64 </dev/null"
		## Whether the download will be checked belongs in the plan, where it can still be
		## declined. It used to be reported only afterwards, and on the dev path not at all -
		## so the one route that installs an unverified file was the quiet one.
		fAssertOut "[db5xj] the dev plan says it will not verify"   'NOT verify the download'      bash -c "${iRun} --target user </dev/null"
	else
		fSkipBlock "installer --target runs (no setsid, and a /dev/tty to fall back to)"
	fi
	## The PowerShell installer's ValidateSet does the same job as the case arms above.
	if command -v pwsh >/dev/null 2>&1; then
		local instPs="${root}/legacy/install.ps1"
		fAssertFail "[daf7p] ps installer refuses a bad -Target"      pwsh -NoProfile -File "${instPs}" -Target bogus
		fAssertFail "[daf7q] ps installer refuses a bad -Arch"        pwsh -NoProfile -File "${instPs}" -Arch sparc
		fAssertFail "[daf7r] ps installer refuses a bad -Release"     pwsh -NoProfile -File "${instPs}" -Release beta
		fAssertFail "[daf7s] ps installer refuses -Release with -Ref" pwsh -NoProfile -File "${instPs}" -Release dev -Ref main
		fAssertOut  "[dafr7] ps installer refuses a path-shaped -Ref"  'not a path'  pwsh -NoProfile -File "${instPs}" -Yes -Ref '../../evil/repo/main'
		## Same as the Bash plan above: state up front whether the download gets checked, and
		## - on Windows - that PATH is about to be changed, since nothing else there puts the
		## install directory on it and the install would otherwise finish uncallable by name.
		fAssertOut  "[db5xk] ps dev plan says it will not verify"  'NOT verify the download' \
			bash -c "pwsh -NoProfile -File '${instPs}' -Release dev </dev/null 2>&1"
		if [[ "${OSTYPE:-}" == msys* || "${OSTYPE:-}" == cygwin* ]]; then
			fAssertOut "[db5xm] ps plan announces the PATH change"  'to your account PATH' \
				bash -c "pwsh -NoProfile -File '${instPs}' -Release dev </dev/null 2>&1"
		else
			fSkipBlock "the ps plan's PATH change (Windows only)"
		fi
		## Git Bash rewrites a unix-absolute argument into a Windows path before the native
		## pwsh sees it, so '/etc/passwd' would arrive as 'C:/Program Files/Git/etc/passwd'
		## and be refused for the space rather than for being a path. Excluding that one
		## prefix keeps the -File path converting as normal. Ignored off Windows.
		fAssertOut  "[dafr8] ps installer refuses an absolute -Ref"    'not a path' \
			env MSYS2_ARG_CONV_EXCL='/etc' pwsh -NoProfile -File "${instPs}" -Yes -Ref '/etc/passwd'
		## The documented one-liners, 'iex' and a scriptblock, aren't script files. Both must
		## bind, refuse without a tty and leave the session alive. setsid where there is one; on
		## Windows the redirect is enough.
		if ((canNoTty)); then
			local instDev="${root}/legacy/install-dev.ps1"
			## These paths are read by .NET, not by the shell, so they need native spelling.
			local instPsNative="" instDevNative=""
			instPsNative="$(  fWinPath "${instPs}"  )"
			instDevNative="$( fWinPath "${instDev}" )"
			## The system install location is the platform's own, so the plan line that proves
			## -Target bound differs: /usr/local/bin, or Program Files on Windows. Verified it
			## still discriminates - a user-target plan names AppData\Local\Programs instead.
			local sysBinPat='/usr/local/bin'
			((isWindows)) && sysBinPat='Program Files'
			## Decode the bytes, since Get-Content drops a BOM and irm doesn't. With no -Ref the
			## installer looks up the latest release; the stubs answer the redirect with a tag.
			local readInst="function Invoke-WebRequest { [pscustomobject]@{ Headers = @{ Location = 'https://github.com/jim-collier/gitsby/releases/tag/v2.1.0' } } }; function Invoke-RestMethod { throw 'no network in the suite' }; \$t = [Text.Encoding]::UTF8.GetString([IO.File]::ReadAllBytes('${instPsNative}'))"
			fAssertOut "[dafr9] iex form reaches the plan"          'gitsby installer'  fPwshText "${readInst}; try { \$t | Invoke-Expression } catch { \"CAUGHT: \$(\$_.Exception.Message)\" }; 'HOST ALIVE'"
			fAssertOut "[dafra] and refuses without a tty"          'CAUGHT: Aborted'   fPwshText "${readInst}; try { \$t | Invoke-Expression } catch { \"CAUGHT: \$(\$_.Exception.Message)\" }; 'HOST ALIVE'"
			fAssertOut "[dafrb] and leaves the session alive"       'HOST ALIVE'        fPwshText "${readInst}; try { \$t | Invoke-Expression } catch { \"CAUGHT: \$(\$_.Exception.Message)\" }; 'HOST ALIVE'"
			fAssertOut "[dafrc] scriptblock form binds its options" "${sysBinPat}"      fPwshText "${readInst}; try { & ([scriptblock]::Create(\$t)) -Ref main -Target system } catch { \"CAUGHT: \$(\$_.Exception.Message)\" }; 'HOST ALIVE'"
			fAssertOut "[dafrd] and leaves the session alive too"   'HOST ALIVE'        fPwshText "${readInst}; try { & ([scriptblock]::Create(\$t)) -Ref main -Target system } catch { \"CAUGHT: \$(\$_.Exception.Message)\" }; 'HOST ALIVE'"
			fAssertOut "[dafre] installer leaks no StrictMode"      'strict stayed off' fPwshText "${readInst}; try { \$t | Invoke-Expression } catch { }; try { \$q = \$neverSet; 'strict stayed off' } catch { 'STRICT LEAKED' }"
			fAssertOut "[dafrf] installer leaks no ErrorAction"     'EAP=Continue'      fPwshText "${readInst}; try { \$t | Invoke-Expression } catch { }; \"EAP=\$ErrorActionPreference\""
			fAssertOut "[dafrg] dev setup's iex form asks first"    'CAUGHT: Aborted'   fPwshText "\$t = [Text.Encoding]::UTF8.GetString([IO.File]::ReadAllBytes('${instDevNative}')); try { \$t | Invoke-Expression } catch { \"CAUGHT: \$(\$_.Exception.Message)\" }"
		else
			fSkipBlock "the iex form without a tty (no setsid)"
		fi
		## Byte 0 must be the shebang: a BOM ahead of it means the kernel won't run the
		## file directly either, which the one-liner checks above can't see.
		local psFile=""
		for psFile in "${root}"/legacy/bin/gitsby.ps1 "${root}"/legacy/install.ps1 "${root}"/legacy/install-dev.ps1; do
			fAssert "[dah4x] $(basename "${psFile}") starts with a shebang, no BOM" \
				bash -c "[[ \"\$(head -c2 '${psFile}')\" == '#!' ]]"
		done
		## GitHub serves SHA256SUMS as octet-stream, and Invoke-WebRequest hands back bytes
		## for that, so reading the body as text found no checksum and skipped verification
		## while reporting there was none. Reaching the real asset needs the network, so this
		## pins the decode in the source rather than exercising it.
		fAssert "[dan3s] install.ps1 decodes the SHA256SUMS body from bytes" \
			bash -c "grep -q 'byte\[\]' '${instPs}'"
	else
		fSkipBlock "the PowerShell installer checks (no pwsh)"
	fi

	## The published installers. Past the argument parse they need the network, so these stop
	## short: parsing, refusals and pins. release.bash phase 3 proves the download against a real
	## release.
	local goInst="${root}/install.bash"
	fAssert     "[dbfk5] go installer --help works"                   bash -c "bash '${goInst}' --help"
	fAssertOut  "[dbfk6] and documents --target"                      '--target user[|]system'   bash -c "bash '${goInst}' --help"
	fAssertOut  "[dbfk7] and documents --arch"                        '--arch amd64[|]arm64'     bash -c "bash '${goInst}' --help"
	fAssertOut  "[dbfk8] and documents --tag"                         '--tag TAG'                 bash -c "bash '${goInst}' --help"
	## The header says --help lists every option the parser takes, and --ref was left out.
	fAssert     "[dcntn] and names every option the parser takes"     fBashHelpNamesAll "${goInst}"
	fAssert     "[dfjqe] go installer --version is dated by its newest History entry" \
		fInstallerDated "${goInst}" bash "${goInst}" --version
	fAssert     "[dfjqf] every PowerShell file outside legacy/ is plain ASCII"  fPsAllAscii
	fAssert     "[dfr2g] pipeline and installer text starts with a capital after its label"  fLabelsCapitalized
	fAssert     "[dfr2v] every FAILED line and utility error starts with a capital after its label"  fFailedCapitalized
	mkdir -p "${work}/bsd-paste"
	fStub "${work}/bsd-paste/paste" <<-EOF
		#!/usr/bin/env bash
		while getopts sd: o; do [[ "\${o}" != '?' ]] || exit 1; done
		((OPTIND <= \$#)) || { echo 'usage: paste [-s] [-d delimiters] file ...' >&2; exit 1; }
		exec '$(command -v paste)' "\$@"
	EOF
	fAssert     "[dg0m1] and works where paste needs a file operand"  fWithBsdPaste fFailedCapitalized
	fAssert     "[dg0m0] every paste in the scripts names its input"  fPasteNamesInput
	fAssertOut  "[dbfk9] go installer refuses a bad --target"         "--target takes"            bash -c "bash '${goInst}' --target bogus"
	fAssertOut  "[dbfka] go installer refuses a valueless --target"   "--target needs a value"    bash -c "bash '${goInst}' --target"
	## --arch names the asset now rather than being accepted and ignored, so the two spellings
	## the release publishes are the two it takes.
	fAssertOut  "[dbfkb] go installer refuses a bad --arch"           "--arch takes"              bash -c "bash '${goInst}' --arch sparc"
	## The joined spellings are case arms of their own, so the checks above say nothing about them.
	fAssertOut  "[dd5cw] go installer refuses a bad --target=VALUE"   "--target takes 'user' or 'system' \(got 'bogus'\)"  bash -c "bash '${goInst}' --target=bogus"
	fAssertOut  "[dd5cx] and reads --release=dev"                     'both pick the release'        bash -c "bash '${goInst}' --release=dev --tag v1"
	fAssertOut  "[dd5cy] and refuses a bad --arch=VALUE"              "--arch takes 'amd64' or 'arm64' \(got 'sparc'\)"  bash -c "bash '${goInst}' --arch=sparc"
	fAssertOut  "[dd5cz] and a path-shaped --tag=VALUE"               'not a path'                   bash -c "HOME='${work}/joinhome' bash '${goInst}' -y --tag=../x"
	## '--release dev' installed the tip of a branch while the product was a script, and was then
	## refused. It takes pre-releases now, so naming a tag as well is two answers to one question.
	fAssertOut  "[dbfkc] go installer refuses --release dev with --tag" 'both pick the release'   bash -c "bash '${goInst}' --release dev --tag v1"
	fAssertOut  "[dbfkd] and documents --release stable|dev"           '--release stable[|]dev'  bash -c "bash '${goInst}' --help"
	fAssertOut  "[dbfke] go installer refuses any other --release"     "takes 'stable' or 'dev'"     bash -c "bash '${goInst}' --release beta"
	fAssertNotOut "[dcntp] and --help doesn't say it takes neither"    'takes neither'               bash -c "bash '${goInst}' --help"
	## A tag is interpolated into a download URL, so a path-shaped one installs a binary from
	## some other repo while the printed plan still names this one.
	fAssertOut  "[dbfkf] go installer refuses a path-shaped --tag"     'not a path'                  bash -c "bash '${goInst}' -y --tag '../../evil/repo/main'"
	fAssertOut  "[dbfkg] go installer refuses an absolute --tag"       'not a path'                  bash -c "bash '${goInst}' -y --tag '/etc/passwd'"
	fAssertOut  "[dbfkh] go installer refuses a shell-shaped --tag"    "aren't valid in a git tag"   bash -c "bash '${goInst}' -y --tag 'a b;id'"
	## --ref was this option's name for two releases. Every published spelling is permanent.
	fAssertOut  "[dbfkj] --ref still binds as --tag"                   'not a path'                  bash -c "bash '${goInst}' -y --ref '../x'"
	## Under Git Bash the destination is a Windows one and nothing there puts it on PATH, so the
	## Bash installer hands Windows to the one that finishes the job. A fake uname reaches the
	## arm from any box; it fires during detection, so no network either.
	local wg="${work}/wininst"; mkdir -p "${wg}/bin"
	printf '#!/usr/bin/env bash\necho MINGW64_NT-10.0-22631\n' > "${wg}/bin/uname"; chmod +x "${wg}/bin/uname"
	fAssertOut  "[dbfkk] go installer sends Windows to install.ps1"    'use the PowerShell installer' \
		bash -c "PATH='${wg}/bin:${PATH}' bash '${goInst}' -y"
	## The release lookup, with the network stood in for. Under 'set -e' an assignment takes on
	## its command's status, so both of these used to end the run silently at the lookup - no
	## message, no fallback, and an exit code straight from curl or wget.
	local lk="${work}/lookup"; mkdir -p "${lk}/bin"
	printf '#!/usr/bin/env bash\nexit 6\n' > "${lk}/bin/curl"; chmod +x "${lk}/bin/curl"
	fAssertOut  "[dbfmn] go installer survives a failing curl"        'work out the latest release' \
		bash -c "PATH='${lk}/bin:${PATH}' bash '${goInst}' -y"
	fAssertOut  "[dcntq] go installer still takes --release stable"   'work out the latest release' \
		bash -c "PATH='${lk}/bin:${PATH}' bash '${goInst}' --release stable -y"
	## Rate limiting is one cause of a failed lookup, not the cause. The way past any of them
	## is a named release.
	fAssertOut  "[deyt2] and names rate limiting as one possible cause, pointing at --tag" 'GitHub may be unreachable, or rate-limiting.*A specific release always works: --tag TAG' \
		bash -c "PATH='${lk}/bin:${PATH}' bash '${goInst}' -y"
	## wget-only box: wget answers a declined redirect with exit 8 even though the header it was
	## sent for is right there, so success looked like failure. curl has to be genuinely absent
	## to reach that arm, hence a PATH of only the tools the installer gets that far on.
	local farm="${work}/nocurl"; mkdir -p "${farm}"
	local farmTool="" farmPath=""
	for farmTool in bash uname tr sed head cut cat mktemp rm paste sha256sum shasum openssl; do
		farmPath="$( command -v "${farmTool}" 2>/dev/null || true )"
		if [[ -n "${farmPath}" ]]; then ln -sf "${farmPath}" "${farm}/${farmTool}"; fi
	done
	# shellcheck disable=SC2016  ## the stub's own text; the inner shell does the expanding.
	printf '#!/usr/bin/env bash\nfor a in "$@"; do case "$a" in */releases/latest) echo "  Location: https://github.com/yottacore/gitsby/releases/tag/v9.9.9" >&2; exit 8 ;; esac; done\nexit 1\n' > "${farm}/wget"
	chmod +x "${farm}/wget"
	fAssertOut  "[dbfmp] go installer reads a tag out of wget's exit 8" 'v9\.9\.9' \
		bash -c "PATH='${farm}' '${farm}/bash' '${goInst}' -y"
	## Pins on what a live run reaches. Every route is a release asset now, so every route is
	## verified - there is no unverified branch of the plan left to promise around.
	fAssert     "[dbfkm] go installer installs to the documented dirs" \
		bash -c "grep -q 'HOME}/.local/bin' '${goInst}' && grep -q '/usr/local/bin' '${goInst}'"
	fAssert     "[dbfkn] go installer fetches the per-platform asset"  \
		bash -c "grep -q 'asset=\"gitsby-' '${goInst}'"
	fAssert     "[dbfkp] go installer promises no unverified route"   bash -c "! grep -q 'NOT verify' '${goInst}'"

	## 'releases/latest' is the newest release that is NOT a pre-release, so a repo whose newest
	## publication is one has nothing there - and the fallback asked the same endpoint again.
	## A stub curl answers the list endpoint and nothing else, which is exactly that repo.
	local prl="${work}/prerel"; mkdir -p "${prl}/bin"
	fStub "${prl}/bin/curl" <<-'CURLEOF'
		#!/usr/bin/env bash
		url=""
		for a in "$@"; do case "$a" in https://*) url="$a" ;; esac; done
		case "${url}" in
			*/repos/*/releases) printf '[\n  {\n    "tag_name": "v9.9.9-rc1",\n    "prerelease": true,\n    "assets": [\n      {\n        "browser_download_url": "https://github.com/yottacore/gitsby/releases/download/v9.9.9-rc1/gitsby-linux-amd64"\n      }\n    ]\n  }\n]\n'; exit 0 ;;
		esac
		exit 22
	CURLEOF
	fAssertOut "[dbfsk] go installer falls back to a pre-release when that is all there is"  'v9\.9\.9-rc1' \
		bash -c "PATH='${prl}/bin:${PATH}' bash '${goInst}' -y 2>&1"
	fAssertOut "[dbfsm] and says that is what it did"  'No full release has a gitsby binary yet' \
		bash -c "PATH='${prl}/bin:${PATH}' bash '${goInst}' -y 2>&1"
	fAssert    "[dcntr] and sets that notice off with blank lines"  fBlankAround 'No full release has a gitsby binary yet' \
		env PATH="${prl}/bin:${PATH}" bash "${goInst}" -y

	## The list endpoint is ordered by publish date, so a backported fix cut after a newer
	## release lists first: the fallback has to version-sort rather than take the head. The
	## payload here is also packed on one line, which is the other half of the same check -
	## the scrape must not depend on GitHub pretty-printing the JSON.
	local vsort="${work}/vsort"; mkdir -p "${vsort}/bin"
	fStub "${vsort}/bin/curl" <<-'CURLEOF'
		#!/usr/bin/env bash
		url=""
		for a in "$@"; do case "$a" in https://*) url="$a" ;; esac; done
		case "${url}" in
			*/repos/*/releases) printf '[{"tag_name":"v2.1.1","prerelease":false,"assets":[{"browser_download_url":"https://github.com/yottacore/gitsby/releases/download/v2.1.1/gitsby-linux-amd64"}]},{"tag_name":"v3.0.0","prerelease":false,"assets":[{"browser_download_url":"https://github.com/yottacore/gitsby/releases/download/v3.0.0/gitsby-linux-amd64"}]}]'; exit 0 ;;
		esac
		exit 22
	CURLEOF
	fAssertOut "[dbjwq] go installer takes the highest version from the fallback, not the newest-listed" 'v3\.0\.0' \
		bash -c "PATH='${vsort}/bin:${PATH}' bash '${goInst}' -y 2>&1"
	## The pre-release pick is a second pass over the same list.
	local vpre="${work}/vsortpre"; mkdir -p "${vpre}/bin"
	fStub "${vpre}/bin/curl" <<-'CURLEOF'
		#!/usr/bin/env bash
		url=""
		for a in "$@"; do case "$a" in https://*) url="$a" ;; esac; done
		## FAKE_LIST names the pre-releases, newest first, each publishing a binary.
		fPre(){ printf '{"tag_name":"%s","prerelease":true,"assets":[{"browser_download_url":"https://github.com/yottacore/gitsby/releases/download/%s/gitsby-linux-amd64"}]}' "$1" "$1" ;}
		case "${url}" in
			*/repos/*/releases) list=""; for t in ${FAKE_LIST:-v2.9.0-rc1 v3.0.0-rc1}; do list="${list:+${list},}$(fPre "${t}")"; done; printf '[%s]' "${list}"; exit 0 ;;
		esac
		exit 22
	CURLEOF
	fAssertOut "[dd5d0] and from the pre-releases when there is no full release" 'newest pre-release, v3\.0\.0-rc1' \
		bash -c "PATH='${vpre}/bin:${PATH}' bash '${goInst}' -y 2>&1"
	## Two pre-releases of one version tie on the numbers, and the newer-listed one wins.
	fAssertOut "[dd816] and the newer of two pre-releases of one version" 'newest pre-release, v3\.0\.0-beta\.2' \
		bash -c "PATH='${vpre}/bin:${PATH}' FAKE_LIST='v3.0.0-beta.2 v3.0.0-beta.1' bash '${goInst}' -y 2>&1"

	## A whole install, with the network stood in for: resolve, verify, place, run. What this
	## proves is that the staged-and-renamed path works end to end; the pin below it is what
	## discriminates, since writing in place would pass this too.
	local ei="${work}/instend"; mkdir -p "${ei}/bin" "${ei}/home" "${ei}/assets"
	printf '#!/usr/bin/env bash\necho "gitsby v1.2.3 (stand-in)"\n' > "${ei}/asset"
	## SHA256SUMS comes from the generator the release uses, run where a SHA256SUMS already sits,
	## so the names the installers look up are the ones it writes.
	local eiOs="" eiArch=""
	for eiOs in linux freebsd; do
		for eiArch in amd64 arm64; do cp "${ei}/asset" "${ei}/assets/gitsby-${eiOs}-${eiArch}"; done
	done
	cp "${ei}/asset" "${ei}/assets/gitsby-darwin-universal"
	cp "${ei}/asset" "${ei}/assets/gitsby-windows-amd64.exe"
	echo stale > "${ei}/assets/SHA256SUMS"
	( cd "${ei}/assets" && bash "${root}/cicd/utility/gen-checksums.bash" SHA256SUMS >/dev/null ) || true
	cp "${ei}/assets/SHA256SUMS" "${ei}/SHA256SUMS"
	fAssert    "[dd5d1] gen-checksums writes sums that sha256sum -c accepts"  bash -c "cd '${ei}/assets' && sha256sum -c --quiet SHA256SUMS"
	fAssert    "[dd5d2] and leaves SHA256SUMS out of its own listing"  bash -c "grep -q ' gitsby-windows-amd64\.exe\$' '${ei}/SHA256SUMS' && ! grep -q 'SHA256SUMS' '${ei}/SHA256SUMS'"
	fStub "${ei}/bin/curl" <<-'CURLEOF'
		#!/usr/bin/env bash
		url=""
		for a in "$@"; do case "$a" in https://*) url="$a" ;; esac; done
		[[ -z "${FAKE_CALLS:-}" ]] || echo "${url}" >> "${FAKE_CALLS}"
		case "${url}" in
			*/releases/latest)            printf '%s' "${FAKE_LATEST:-https://github.com/yottacore/gitsby/releases/tag/v1.2.3}"; exit 0 ;;
			*/download/v1.2.3/SHA256SUMS) [[ -e "${FAKE_SUMS}" ]] || exit 22; cat "${FAKE_SUMS}"; exit 0 ;;
			*/download/v1.2.3/gitsby-*)   cat "${FAKE_ASSET}"; exit 0 ;;
		esac
		exit 22
	CURLEOF
	local eiEnv="HOME='${ei}/home' PATH='${ei}/bin:${PATH}' FAKE_SUMS='${ei}/SHA256SUMS' FAKE_ASSET='${ei}/asset'"
	fAssertOut "[dbfsn] go installer installs, verifies and runs the binary"  'gitsby v1\.2\.3 \(stand-in\)' \
		bash -c "env ${eiEnv} bash '${goInst}' -y 2>&1"
	fAssert    "[dbfsp] and a re-install replaces it cleanly" \
		bash -c "env ${eiEnv} bash '${goInst}' -y >/dev/null 2>&1 && '${ei}/home/.local/bin/gitsby' --version | grep -q 'stand-in'"
	fAssert    "[dbfsq] and leaves no staging file behind" \
		bash -c "! compgen -G '${ei}/home/.local/bin/.gitsby.install.*' >/dev/null"
	## A PATH entry with a trailing slash names the same folder, and got the not-on-PATH note.
	fAssertNotOut "[dfjah] go installer sees its folder on a PATH entry with a trailing slash" "isn't on your PATH" \
		bash -c "env ${eiEnv} PATH='${ei}/home/.local/bin/:${ei}/bin:${PATH}' bash '${goInst}' -y 2>&1"
	fAssertOut "[dfjaj] and still notes it when PATH lacks it"  "isn't on your PATH" \
		bash -c "env ${eiEnv} bash '${goInst}' -y 2>&1"
	## curl | bash runs each line as it arrives, so a download cut short ran whatever part of the
	## installer got through. One cut said Checksum verified and exited 0 with nothing installed.
	fAssert    "[dfgxx] go installer cut short at any line runs nothing"  fBashCutRunsNothing "${goInst}" "${ei}"
	fAssert    "[dfgxy] and the whole of it, piped the same way, installs" \
		bash -c "env ${eiEnv} HOME='${ei}/pipehome' bash -s -- -y < '${goInst}' >/dev/null 2>&1 && '${ei}/pipehome/.local/bin/gitsby' --version | grep -q 'stand-in'"
	## A Mac release is one universal binary, so every Mac CPU asks for the same file. A fake
	## uname reports Darwin and the CPU named in FAKE_CPU.
	local em="${work}/instmac"; mkdir -p "${em}/bin"
	fStub "${em}/bin/uname" <<-'EOF'
		#!/usr/bin/env bash
		case "${1:-}" in -m) echo "${FAKE_CPU:-arm64}" ;; *) echo Darwin ;; esac
	EOF
	local emEnv="PATH='${em}/bin:${ei}/bin:${PATH}' FAKE_SUMS='${ei}/SHA256SUMS' FAKE_ASSET='${ei}/asset'"
	fAssert    "[ddf6f] go installer on an Apple silicon Mac installs gitsby-darwin-universal" \
		bash -c "out=\$(env ${emEnv} HOME='${em}/h1' FAKE_CALLS='${em}/calls1' bash '${goInst}' -y 2>&1); grep -q 'gitsby v1\.2\.3 (stand-in)' <<< \"\${out}\" && grep -q '/download/v1\.2\.3/gitsby-darwin-universal\$' '${em}/calls1'"
	fAssert    "[ddf6g] and on an Intel one" \
		bash -c "out=\$(env ${emEnv} HOME='${em}/h2' FAKE_CALLS='${em}/calls2' FAKE_CPU=x86_64 bash '${goInst}' -y 2>&1); grep -q 'gitsby v1\.2\.3 (stand-in)' <<< \"\${out}\" && grep -q '/download/v1\.2\.3/gitsby-darwin-universal\$' '${em}/calls2'"
	fAssert    "[ddf6h] and says --arch changes nothing there" \
		bash -c "out=\$(env ${emEnv} HOME='${em}/h3' FAKE_CALLS='${em}/calls3' bash '${goInst}' --arch amd64 -y 2>&1); grep -qF 'The macOS binary runs on both CPUs, so --arch amd64 changes nothing here.' <<< \"\${out}\" && grep -q '/gitsby-darwin-universal\$' '${em}/calls3'"
	## Written straight to the final path, an interrupt mid-copy leaves a truncated executable
	## where the real one should be, and a write over a copy that is running fails outright.
	## Reproducing either needs a signal or a live process, so the staging is pinned here.
	fAssert    "[dbfsr] go installer stages beside the target rather than writing in place" \
		bash -c "grep -q 'staged=\"\${destDir}/' '${goInst}' && grep -qE 'mv -f \"\\\$\{staged\}\"' '${goInst}'"
	## The plan named the install path whether or not a copy was already there.
	fAssertOut "[dcnts] go installer's plan says it replaces the one already there"  'replacing the one already there' \
		bash -c "env ${eiEnv} bash '${goInst}' -y 2>&1"
	local eu="${work}/instcase"; mkdir -p "${eu}"
	fAssertNotOut "[dcntt] and says nothing of replacing on a first install"  'replacing' \
		bash -c "env HOME='${eu}/fresh' PATH='${ei}/bin:${PATH}' FAKE_SUMS='${ei}/SHA256SUMS' FAKE_ASSET='${ei}/asset' bash '${goInst}' -y 2>&1"
	## A folder that isn't there yet is created on the way, and the plan says so first.
	fAssert    "[deyv0] go installer's plan says it creates a missing folder, and installs into it" \
		bash -c "out=\$(env HOME='${eu}/nobin' PATH='${ei}/bin:${PATH}' FAKE_SUMS='${ei}/SHA256SUMS' FAKE_ASSET='${ei}/asset' bash '${goInst}' -y 2>&1); grep -q 'Create .*/nobin/\.local/bin (it doesn.t exist yet)' <<< \"\${out}\" && [[ -x '${eu}/nobin/.local/bin/gitsby' ]]"
	## An upper-case hash read as no binary for this platform, and then named none that was
	## published. sha256sum -c and the PowerShell installer both take one, and CRLF too.
	awk '{ print toupper($1) "  " $2 }' "${ei}/SHA256SUMS" > "${eu}/upper"
	awk '{ printf "%s\r\n", $0 }' "${ei}/SHA256SUMS" > "${eu}/crlf"
	printf '%s  gitsby-plan9-mips\n' "$( head -c 64 "${eu}/upper" )" > "${eu}/other"
	fAssertOut "[dcntv] go installer takes an upper-case hash"  'gitsby v1\.2\.3 \(stand-in\)' \
		bash -c "env HOME='${eu}/h1' PATH='${ei}/bin:${PATH}' FAKE_SUMS='${eu}/upper' FAKE_ASSET='${ei}/asset' bash '${goInst}' -y 2>&1"
	fAssertOut "[dcntw] and CRLF line ends"                     'gitsby v1\.2\.3 \(stand-in\)' \
		bash -c "env HOME='${eu}/h2' PATH='${ei}/bin:${PATH}' FAKE_SUMS='${eu}/crlf' FAKE_ASSET='${ei}/asset' bash '${goInst}' -y 2>&1"
	fAssertOut "[dcntx] and names an upper-case platform it doesn't take"  'It publishes: plan9-mips' \
		bash -c "env HOME='${eu}/h3' PATH='${ei}/bin:${PATH}' FAKE_SUMS='${eu}/other' FAKE_ASSET='${ei}/asset' bash '${goInst}' -y 2>&1"
	## A head reading the hash lookup quit at the first line, and sed died writing the rest once
	## there was more than a pipe buffers.
	awk '{ for (i = 0; i < 2000; i++) print }' "${ei}/SHA256SUMS" > "${eu}/repeated"
	fAssertOut "[ddf3w] and reads a long SHA256SUMS to the end"  'gitsby v1\.2\.3 \(stand-in\)' \
		bash -c "env HOME='${eu}/h7' PATH='${ei}/bin:${PATH}' FAKE_SUMS='${eu}/repeated' FAKE_ASSET='${ei}/asset' bash '${goInst}' -y 2>&1"
	## Every exit starts and ends on a blank line, the way fErr's do.
	fAssert    "[dcnty] go installer frames the no-binary refusal with blank lines" \
		fFramed env HOME="${eu}/h3" PATH="${ei}/bin:${PATH}" FAKE_SUMS="${eu}/other" FAKE_ASSET="${ei}/asset" bash "${goInst}" -y
	fAssert    "[dd5d3] and a successful install" \
		fFramed env HOME="${eu}/h5" PATH="${ei}/bin:${PATH}" FAKE_SUMS="${ei}/SHA256SUMS" FAKE_ASSET="${ei}/asset" bash "${goInst}" -y
	## A piped answer's Enter is never echoed, so the line above is the prompt. Aborted. on a line
	## of its own is then the blank line a terminal shows.
	if ((hasPty)); then
		fAssert    "[dcntz] and a declined prompt"  fBlankAfter '^Aborted\.$' \
			fAnswerPrompt n "env HOME='${eu}/h4' PATH='${ei}/bin:${PATH}' FAKE_SUMS='${ei}/SHA256SUMS' FAKE_ASSET='${ei}/asset' bash '${goInst}'"
	else
		fSkipBlock "the installer's declined prompt (no pty)"
	fi
	## Ctrl-D at the prompt is a no, the same as a closed stdin.
	if ((hasPty)); then
		script -qec "env HOME='${eu}/h6' PATH='${ei}/bin:${PATH}' FAKE_CALLS='${eu}/calls6' FAKE_SUMS='${ei}/SHA256SUMS' FAKE_ASSET='${ei}/asset' bash '${goInst}'" /dev/null </dev/null >"${eu}/out6" 2>&1 || true
		fAssert    "[dd5d4] go installer takes end of input at the prompt as a no" \
			bash -c "grep -q '/SHA256SUMS\$' '${eu}/calls6' && ! grep -q '/gitsby-' '${eu}/calls6' && [[ ! -e '${eu}/h6/.local/bin/gitsby' ]]"
		## The failed read used to end the script before the answer was looked at, with no word said.
		fAssert    "[dd80m] and says so, with the blank line after"  fBlankAfter '^Aborted\.$' cat "${eu}/out6"
	else
		fSkipBlock "the installer's end of input at the prompt (no pty)"
	fi
	## Each of these refusals has to leave nothing behind. Turned into a warning, any one of them
	## puts an unverified binary on PATH and the run still looks like a success.
	local ev="${work}/instverify"; mkdir -p "${ev}"
	printf '#!/usr/bin/env bash\necho "gitsby v6.6.6 (tampered)"\n' > "${ev}/tampered"
	fAssertOut  "[dd5d5] go installer refuses a download that fails its checksum"  'Checksum mismatch for gitsby-' \
		bash -c "env HOME='${ev}/h1' PATH='${ei}/bin:${PATH}' FAKE_SUMS='${ei}/SHA256SUMS' FAKE_ASSET='${ev}/tampered' bash '${goInst}' -y 2>&1"
	fAssertFail "[dd5d6] and exits nonzero" \
		env HOME="${ev}/h1" PATH="${ei}/bin:${PATH}" FAKE_SUMS="${ei}/SHA256SUMS" FAKE_ASSET="${ev}/tampered" bash "${goInst}" -y
	fAssert     "[dd5d7] and installs nothing"  bash -c "[[ ! -e '${ev}/h1/.local/bin/gitsby' ]]"
	fAssertOut  "[dd5d8] go installer refuses a release with no SHA256SUMS"  'publishes no SHA256SUMS' \
		bash -c "env HOME='${ev}/h2' PATH='${ei}/bin:${PATH}' FAKE_SUMS='${ev}/none' FAKE_ASSET='${ei}/asset' FAKE_CALLS='${ev}/calls2' bash '${goInst}' -y 2>&1"
	fAssert     "[dd5d9] and never fetches the binary"  bash -c "grep -q '/SHA256SUMS\$' '${ev}/calls2' && ! grep -q '/gitsby-' '${ev}/calls2'"
	fAssert     "[dd5da] and installs nothing"  bash -c "[[ ! -e '${ev}/h2/.local/bin/gitsby' ]]"
	## Everything the installer needs to finish except a hash tool, so a fallback to installing
	## unverified would get all the way through.
	local nsf="${work}/nosha"; mkdir -p "${nsf}"
	for farmTool in bash uname tr sed head cut cat mktemp rm paste mkdir install mv; do
		farmPath="$( command -v "${farmTool}" 2>/dev/null || true )"
		if [[ -n "${farmPath}" ]]; then ln -sf "${farmPath}" "${nsf}/${farmTool}"; fi
	done
	cp "${ei}/bin/curl" "${nsf}/curl"
	fAssertOut  "[dd5db] go installer refuses to install with no sha256 tool"  'No sha256 tool here' \
		bash -c "HOME='${ev}/h3' PATH='${nsf}' FAKE_SUMS='${ei}/SHA256SUMS' FAKE_ASSET='${ei}/asset' '${nsf}/bash' '${goInst}' -y 2>&1"
	fAssert     "[dd5dc] and installs nothing"  bash -c "[[ ! -e '${ev}/h3/.local/bin/gitsby' ]]"
	## A portal page listed in SHA256SUMS, so the first-byte check is the only thing that can refuse it.
	printf '<html>portal</html>\n' > "${ev}/portal"
	local evHash=""; evHash="$( sha256sum "${ev}/portal" | cut -d' ' -f1 )"
	for eiOs in linux freebsd; do
		for eiArch in amd64 arm64; do echo "${evHash}  gitsby-${eiOs}-${eiArch}"; done
	done > "${ev}/portalsums"
	echo "${evHash}  gitsby-darwin-universal" >> "${ev}/portalsums"
	fAssertOut  "[dd5dd] go installer refuses a web page served as the binary"  'came back as a web page' \
		bash -c "env HOME='${ev}/h4' PATH='${ei}/bin:${PATH}' FAKE_SUMS='${ev}/portalsums' FAKE_ASSET='${ev}/portal' bash '${goInst}' -y 2>&1"
	fAssert     "[dd5de] and installs nothing"  bash -c "[[ ! -e '${ev}/h4/.local/bin/gitsby' ]]"
	## The redirect's tag reaches the download URLs the same way a typed one does.
	fAssertOut  "[dd5df] go installer refuses a redirect to a tag that isn't one"  "isn't a plain git tag" \
		bash -c "env HOME='${ev}/h5' PATH='${ei}/bin:${PATH}' FAKE_LATEST='https://github.com/yottacore/gitsby/releases/tag/v1;id' FAKE_SUMS='${ei}/SHA256SUMS' FAKE_ASSET='${ei}/asset' FAKE_CALLS='${ev}/calls5' bash '${goInst}' -y 2>&1"
	fAssert     "[dd5dg] and fetches nothing with it"  bash -c "grep -q '/releases/latest\$' '${ev}/calls5' && ! grep -q 'SHA256SUMS' '${ev}/calls5'"
	## A '..' segment passed the character test, which was the only one the redirect's tag got.
	## The stub never collapses dot segments, so this is the case a curl that didn't would give.
	fAssertOut  "[dd80n] and one that climbs out with '..'"  "isn't a plain git tag" \
		bash -c "env HOME='${ev}/h6' PATH='${ei}/bin:${PATH}' FAKE_LATEST='https://github.com/yottacore/gitsby/releases/tag/../x' FAKE_SUMS='${ei}/SHA256SUMS' FAKE_ASSET='${ei}/asset' FAKE_CALLS='${ev}/calls6' bash '${goInst}' -y 2>&1"
	fAssert     "[dd80p] and fetches nothing with it"  bash -c "grep -q '/releases/latest\$' '${ev}/calls6' && ! grep -q 'SHA256SUMS' '${ev}/calls6'"
	## 'install' into a directory that isn't there fails, and a fresh macOS has no /usr/local/bin.
	## The sudo stub only logs, so nothing reaches the real directory.
	if [[ ! -w /usr/local/bin ]]; then
		local es="${work}/instsys"; mkdir -p "${es}/bin"
		fStub "${es}/bin/sudo" <<-'SUDOEOF'
			#!/usr/bin/env bash
			echo "$*" >> "${FAKE_SUDO_LOG}"
		SUDOEOF
		fAssert    "[dd5dh] go installer creates the system dir before installing into it" \
			bash -c "env HOME='${es}/home' PATH='${es}/bin:${ei}/bin:${PATH}' FAKE_SUDO_LOG='${es}/log' FAKE_SUMS='${ei}/SHA256SUMS' FAKE_ASSET='${ei}/asset' bash '${goInst}' --target system -y >/dev/null 2>&1; \
				[[ \"\$(head -n 1 '${es}/log')\" == 'mkdir -p /usr/local/bin' ]] && [[ \"\$(sed -n 2p '${es}/log')\" == 'install -m 755 '* ]]"
	else
		fSkipBlock "go installer system dir checks (/usr/local/bin is writable here)"
	fi
	## Both of these were found at the copy, after the download, or promised in the plan and then
	## failed as a missing command.
	local eno="${work}/instnosudo"; mkdir -p "${eno}/bin"
	for farmTool in bash uname tr sed head cut cat mktemp rm paste sha256sum; do
		farmPath="$( command -v "${farmTool}" 2>/dev/null || true )"
		if [[ -n "${farmPath}" ]]; then ln -sf "${farmPath}" "${eno}/bin/${farmTool}"; fi
	done
	cp "${ei}/bin/curl" "${eno}/bin/"
	if [[ ! -w /usr/local/bin ]]; then
		fAssertOut "[dd817] go installer refuses a system install with no sudo, before the plan"  'there is no sudo here' \
			bash -c "env HOME='${eno}/home' PATH='${eno}/bin' FAKE_SUMS='${ei}/SHA256SUMS' FAKE_ASSET='${ei}/asset' '${eno}/bin/bash' '${goInst}' --target system -y 2>&1"
	else
		fSkipBlock "go installer write checks (/usr/local/bin is writable here)"
	fi
	mkdir -p "${eno}/rohome/.local"; chmod 555 "${eno}/rohome/.local"
	fAssertOut "[dd818] go installer refuses a user folder it can't write, before the plan"  "\.local isn't writable by you" \
		bash -c "env HOME='${eno}/rohome' PATH='${ei}/bin:${PATH}' FAKE_CALLS='${eno}/calls' FAKE_SUMS='${ei}/SHA256SUMS' FAKE_ASSET='${ei}/asset' bash '${goInst}' -y 2>&1"
	fAssert    "[dd819] and downloads nothing"  bash -c "grep -q '/SHA256SUMS\$' '${eno}/calls' && ! grep -q '/gitsby-' '${eno}/calls'"
	chmod 755 "${eno}/rohome/.local"
	## A binary that ran and failed ended the run on its own exit code, with nothing said.
	local eb="${work}/instbad"; mkdir -p "${eb}"
	printf '#!/usr/bin/env bash\nexit 3\n' > "${eb}/asset"
	local ebHash=""; ebHash="$( sha256sum "${eb}/asset" | cut -d' ' -f1 )"
	for eiOs in linux freebsd; do
		for eiArch in amd64 arm64; do echo "${ebHash}  gitsby-${eiOs}-${eiArch}"; done
	done > "${eb}/SHA256SUMS"
	echo "${ebHash}  gitsby-darwin-universal" >> "${eb}/SHA256SUMS"
	fAssertOut "[dcnv0] go installer says when the installed binary won't run"  'but it would not run \(exit 3\)' \
		bash -c "env HOME='${eb}/home' PATH='${ei}/bin:${PATH}' FAKE_SUMS='${eb}/SHA256SUMS' FAKE_ASSET='${eb}/asset' bash '${goInst}' -y 2>&1"
	## The install line with no --tag, against release lists shaped like GitHub's. v2.1.0 is the
	## newest full release and publishes only the old scripts, so until 3.0.0 the line found
	## nothing it could install. Each tag's SHA256SUMS is served from a folder, and a tag with
	## none there 404s. The redirect and the list each answer only when given a value.
	local rl="${work}/rellist" rlTag=""; mkdir -p "${rl}/bin" "${rl}/sums"
	local rlGo="SHA256SUMS,gitsby-linux-amd64,gitsby-linux-arm64,gitsby-freebsd-amd64,gitsby-freebsd-arm64,gitsby-darwin-universal,gitsby-windows-amd64.exe"
	local rlOld="gitsby,gitsby.ps1,SHA256SUMS"
	printf '%s *gitsby\n%s *gitsby.ps1\n' "$(printf '%064d' 1)" "$(printf '%064d' 2)" > "${rl}/sums/v2.1.0"
	for rlTag in v3.0.0 v3.0.0-beta.1 v3.0.0-rc.1 v3.1.0-beta.1 v3.1.0.rc1 v3.0.0.1; do cp "${ei}/SHA256SUMS" "${rl}/sums/${rlTag}"; done
	fReleaseList "v3.0.0-beta.1:true:${rlGo}" "v2.1.0:false:${rlOld}" "v2.0.2:false:${rlOld}" > "${rl}/beta.json"
	fReleaseList "v3.1.0-beta.1:true:${rlGo}" "v3.0.0:false:${rlGo}" "v3.0.0-beta.1:true:${rlGo}" "v2.1.0:false:${rlOld}" > "${rl}/full.json"
	fReleaseList "v2.1.1-rc.1:true:${rlOld}" "v2.1.0:false:${rlOld}" "v2.0.2:false:${rlOld}" > "${rl}/none.json"
	## A candidate listed above its own release, as a late re-tag would put it.
	fReleaseList "v3.0.0-rc.1:true:${rlGo}" "v3.0.0:false:${rlGo}" "v3.0.0-beta.1:true:${rlGo}" > "${rl}/rc.json"
	## A suffix after a dot is a candidate too, as release.bash publishes it: v3.1.0.rc1 is one of
	## 3.1.0, and v3.0.0.1 one of 3.0.0, so it stays below v3.0.0.
	fReleaseList "v3.1.0.rc1:true:${rlGo}" "v3.0.0:false:${rlGo}" "v3.0.0-rc.1:true:${rlGo}" > "${rl}/dot.json"
	fReleaseList "v3.0.0.1:true:${rlGo}" "v3.0.0:false:${rlGo}" > "${rl}/four.json"
	fReleaseList "v3.1.0.rc1:true:${rlGo}" "v3.0.0-beta.1:true:${rlGo}" "v2.1.0:false:${rlOld}" > "${rl}/dotpre.json"
	fStub "${rl}/bin/curl" <<-'CURLEOF'
		#!/usr/bin/env bash
		url=""
		for a in "$@"; do case "$a" in https://*) url="$a" ;; esac; done
		echo "${url}" >> "${FAKE_CALLS}"
		case "${url}" in
			*/releases/latest)       [[ -n "${FAKE_LATEST}" ]] || exit 22; printf '%s' "https://github.com/yottacore/gitsby/releases/tag/${FAKE_LATEST}"; exit 0 ;;
			*/repos/*/releases)      [[ -n "${FAKE_LIST}" ]] || exit 22; cat "${FAKE_LIST}"; exit 0 ;;
			*/download/*/SHA256SUMS) tag="${url%/SHA256SUMS}"; tag="${tag##*/download/}"; [[ -f "${FAKE_SUMS_DIR}/${tag}" ]] || exit 22; cat "${FAKE_SUMS_DIR}/${tag}"; exit 0 ;;
			*/download/*/gitsby-*)   cat "${FAKE_ASSET}"; exit 0 ;;
		esac
		exit 22
	CURLEOF
	## install.bash with the stubs above: <case> names its home and calls log, <latest> is the
	## tag the redirect names, <list> the list file, either one empty to have it fail.
	fRlInstall(){ local rlCase="$1" rlLatest="$2" rlList="$3"; shift 3; : > "${rl}/calls-${rlCase}"
		env HOME="${rl}/h-${rlCase}" PATH="${rl}/bin:${PATH}" FAKE_CALLS="${rl}/calls-${rlCase}" FAKE_LATEST="${rlLatest}" FAKE_LIST="${rlList}" \
			FAKE_SUMS_DIR="${rl}/sums" FAKE_ASSET="${ei}/asset" bash "${goInst}" "$@" 2>&1 ;}
	fAssertOut "[ddf98] go installer takes a pre-release with a binary when the latest full release has none"  'newest pre-release, v3\.0\.0-beta\.1' \
		fRlInstall beta v2.1.0 "${rl}/beta.json" -y
	fAssert    "[ddf99] and installs it from that pre-release" \
		bash -c "grep -q '/download/v3\.0\.0-beta\.1/gitsby-' '${rl}/calls-beta' && '${rl}/h-beta/.local/bin/gitsby' --version | grep -q 'stand-in'"
	## A full release with a binary always wins, so a later beta stays off the line.
	fAssertOut "[ddf9a] go installer takes a full release with a binary over a newer pre-release"  '\(v3\.0\.0\) from' \
		fRlInstall full "" "${rl}/full.json" -y
	fAssert    "[ddf9b] and asks no list when the latest full release has a binary" \
		bash -c "out=\$(env HOME='${rl}/h-fast' PATH='${rl}/bin:${PATH}' FAKE_CALLS='${rl}/calls-fast' FAKE_LATEST=v3.0.0 FAKE_LIST='${rl}/full.json' FAKE_SUMS_DIR='${rl}/sums' FAKE_ASSET='${ei}/asset' bash '${goInst}' -y 2>&1); grep -qF '(v3.0.0) from' <<< \"\${out}\" && ! grep -q '/repos/' '${rl}/calls-fast'"
	fAssertOut "[ddf9c] go installer says when no release publishes a binary"  'No release of yottacore/gitsby publishes a gitsby binary yet' \
		fRlInstall none v2.1.0 "${rl}/none.json" -y
	fAssert    "[ddf9d] and exits nonzero having downloaded nothing" \
		bash -c "! env HOME='${rl}/h-none2' PATH='${rl}/bin:${PATH}' FAKE_CALLS='${rl}/calls-none2' FAKE_LATEST=v2.1.0 FAKE_LIST='${rl}/none.json' FAKE_SUMS_DIR='${rl}/sums' FAKE_ASSET='${ei}/asset' bash '${goInst}' -y >/dev/null 2>&1 \
			&& grep -q '/repos/' '${rl}/calls-none2' && ! grep -q '/gitsby-' '${rl}/calls-none2'"
	fAssertOut "[ddf9e] go installer names the full release with no binary when the list can't be read"  'v2\.1\.0, the latest full release, has no gitsby binary.*rate-limiting' \
		fRlInstall nolist v2.1.0 "" -y
	## --release dev is the highest version of either kind, with a release above its own candidates.
	fAssertOut "[dfjr3] go installer --release dev takes the highest release, pre-releases included"  '\(v3\.1\.0-beta\.1\) from' \
		fRlInstall devfull v3.0.0 "${rl}/full.json" --release dev -y
	fAssert    "[dfjr4] and asks the list, not releases/latest, which never names a pre-release" \
		bash -c "grep -q '/repos/' '${rl}/calls-devfull' && ! grep -q 'releases/latest' '${rl}/calls-devfull'"
	fAssertOut "[dfjr5] and puts a full release above pre-releases of its own version"  '\(v3\.0\.0\) from' \
		fRlInstall devrc "" "${rl}/rc.json" --release dev -y
	fAssertOut "[dfjr6] and says when no release publishes a binary"  'No release of yottacore/gitsby publishes a gitsby binary yet' \
		fRlInstall devnone "" "${rl}/none.json" --release dev -y
	fAssertOut "[dfne4] go installer --release dev ranks a dot-suffixed candidate by its own version"  '\(v3\.1\.0\.rc1\) from' \
		fRlInstall devdot "" "${rl}/dot.json" --release dev -y
	fAssertOut "[dfne5] and puts a full release above a 4-number tag of its own version"  '\(v3\.0\.0\) from' \
		fRlInstall devfour "" "${rl}/four.json" --release dev -y
	fAssertOut "[dfne6] go installer ranks a dot-suffixed pre-release by its own version while no full release has a binary"  'newest pre-release, v3\.1\.0\.rc1' \
		fRlInstall dotpre v2.1.0 "${rl}/dotpre.json" -y
	## An explicit tag asks neither the redirect nor the list, and is refused or installed as before.
	fAssertOut "[ddf9f] go installer still refuses a --tag release with no binary for this platform"  'Release v2\.1\.0 publishes no gitsby binary for' \
		fRlInstall tag21 v3.0.0 "${rl}/full.json" --tag v2.1.0 -y
	fAssert    "[ddf9g] and installs a --tag pre-release without looking anything up" \
		bash -c "out=\$(env HOME='${rl}/h-tagb' PATH='${rl}/bin:${PATH}' FAKE_CALLS='${rl}/calls-tagb' FAKE_LATEST=v3.0.0 FAKE_LIST='${rl}/full.json' FAKE_SUMS_DIR='${rl}/sums' FAKE_ASSET='${ei}/asset' bash '${goInst}' --tag v3.0.0-beta.1 -y 2>&1); grep -q 'stand-in' <<< \"\${out}\" \
			&& grep -q '/download/v3\.0\.0-beta\.1/gitsby-' '${rl}/calls-tagb' && ! grep -qE 'releases/latest|/repos/' '${rl}/calls-tagb'"
	if command -v pwsh >/dev/null 2>&1; then
		local goInstPs="${root}/install.ps1"
		fAssertFail "[dbfkq] go ps installer refuses a bad -Target"    pwsh -NoProfile -File "${goInstPs}" -Target bogus
		fAssertFail "[dbfkr] go ps installer refuses a bad -Arch"      pwsh -NoProfile -File "${goInstPs}" -Arch sparc
		fAssertOut  "[dbfks] go ps installer refuses -Release dev with -Tag" 'both pick the release' \
			bash -c "pwsh -NoProfile -File '${goInstPs}' -Release dev -Tag v1 2>&1"
		fAssertOut  "[dbfkt] go ps installer refuses a path-shaped -Tag" 'not a path' \
			pwsh -NoProfile -File "${goInstPs}" -Yes -Tag '../../evil/repo/main'
		## -Ref named this parameter for two releases, so it stays bound as an alias.
		fAssertOut  "[dbfkv] -Ref still binds as -Tag"                  'not a path' \
			pwsh -NoProfile -File "${goInstPs}" -Yes -Ref '../../evil/repo/main'
		## Byte 0 must be the shebang: a BOM ahead of it means the kernel won't run the file
		## directly either, and irm passes it into iex where it stops the first line being a comment.
		fAssert "[dbfkw] install.ps1 starts with a shebang, no BOM" \
			bash -c "[[ \"\$(head -c2 '${goInstPs}')\" == '#!' ]]"
		## GitHub serves SHA256SUMS as octet-stream and Invoke-WebRequest hands back bytes for
		## that, so reading the body as text finds no checksum. Reaching the real asset needs the
		## network, so this pins the decode in the source rather than exercising it.
		fAssert "[dbfkx] go install.ps1 decodes the SHA256SUMS body from bytes" \
			bash -c "grep -q 'byte\[\]' '${goInstPs}'"
		## Assigning to a parameter re-runs its own ValidateSet/ValidatePattern, so detected
		## values that the set doesn't list - x86, a scraped tag - died in the binder instead of
		## reaching the message written for them. Reproducing that needs the hardware or the
		## network, so it is pinned in the source.
		fAssert "[dbfmq] go install.ps1 keeps detection out of its validated parameters" \
			bash -c "! grep -qE '^[[:space:]]*\\\$(Arch|Tag)[[:space:]]*=' '${goInstPs}'"
		## [Environment]::GetEnvironmentVariable hands back an EXPANDED PATH; writing that back
		## bakes %USERPROFILE%-style entries in as literals for good.
		fAssert "[dbfmr] go install.ps1 reads PATH raw before rewriting it" \
			bash -c "grep -q 'DoNotExpandEnvironmentNames' '${goInstPs}'"
		## Writing PATH in the registry tells nobody, so a shell opened from the Start menu
		## didn't find gitsby until sign-out. The broadcast itself needs a Windows desktop.
		fAssertOut "[dfgxc] go install.ps1's PATH broadcast compiles and calls user32" 'REACHED' \
			fPsSettingChange "${goInstPs}"
		fAssert    "[dfgxd] and is sent after the PATH write, outside its try" \
			fPsPathTold "${goInstPs}"
		## A PATH holding the folder as %LOCALAPPDATA%\... or with a trailing slash was read as
		## lacking it, so a second entry went in and the result said Added.
		fAssertOut "[dfjab] go install.ps1 finds its folder on PATH however the entry is written" '^yyyynnyn$' \
			fPsOnPath "${goInstPs}" spellings
		fAssert    "[dfjac] and every PATH check in it goes through that" \
			bash -c "! grep -nE 'contains[[:space:]]+\\\$destDir' '${goInstPs}' && [[ \$(grep -c 'Test-OnPath ' '${goInstPs}') -ge 3 ]]"
		## Windows expands %VAR% only in a REG_EXPAND_SZ value. In a REG_SZ one, and in the session
		## PATH, which has had its expanding, a %VAR% entry names no folder.
		fAssertOut "[dfnea] go install.ps1 counts a %VAR% PATH entry only where it's told Windows expands it" '^nyy$' \
			fPsOnPath "${goInstPs}" expand
		## The result line comes from the stored PATH, which only Windows has, so the update runs here
		## over a stand-in key.
		fAssertOut "[dfngz] go install.ps1 keeps a stored PATH that has its folder, and says it's already on it" '^kkaa$' \
			fPsStoredPath "${goInstPs}"
		fAssert    "[dfneb] and is told so only for the stored PATH, by its registry kind" \
			bash -c "[[ \$(grep -cF 'Test-OnPath -list \$env:PATH -dir \$destDir -onWindows \$onWindows -expand \$false)' '${goInstPs}') == 2 && \$(grep -c 'Test-OnPath -list' '${goInstPs}') == 3 ]] \
				&& grep -qF 'Test-OnPath -list \$stored -dir \$destDir -onWindows \$true -expand (\$storedKind -eq [Microsoft.Win32.RegistryValueKind]::ExpandString)' '${goInstPs}'"
		## The old copy was moved aside and deleted before the new one went in, so a failed last
		## move left no gitsby.exe at all. The Windows branch is only renames, so it runs here.
		fAssertOut "[dfha2] go install.ps1 replaces an old gitsby.exe and leaves nothing beside it" '^dest=new left=gitsby\.exe err=$' \
			fPsReplace "${goInstPs}" "${work}/psrep-ok" ok
		fAssertOut "[dfha3] and puts the old one back when the new one can't move in" '^dest=old left=gitsby\.exe err=move refused$' \
			fPsReplace "${goInstPs}" "${work}/psrep-fail" fail
		fAssertOut "[dfha4] and says where the old one is when that fails too" "^dest=none left=gitsby\.exe\.replaced-[^,]+ err=move refused The old copy couldn't be put back either: rename .*/gitsby\.exe\.replaced-[^ ]+ to .*/gitsby\.exe\.$" \
			fPsReplace "${goInstPs}" "${work}/psrep-fail2" fail2
		## The portal check looks at one byte, and once read the whole download for it.
		fAssert "[deysn] go install.ps1 reads one byte of the download for the portal check" \
			bash -c "n=\$(grep -cE 'Get-Content -LiteralPath \\\$tmpFile ' '${goInstPs}'); [[ \${n} -ge 1 && \$(grep -cE 'Get-Content -LiteralPath \\\$tmpFile .*-TotalCount 1( |\$)' '${goInstPs}') == \"\${n}\" ]] && ! grep -q 'ReadAllBytes' '${goInstPs}'"
		## The README documents --help for both installers, and this one had no such parameter -
		## PowerShell's binder could only report it as one nobody had heard of.
		fAssertOut "[dbfss] go ps installer answers --help"  'Usage: install\.ps1' \
			bash -c "pwsh -NoProfile -File '${goInstPs}' --help 2>&1"
		fAssertOut "[dbfst] and -Help too"                   'Usage: install\.ps1' \
			bash -c "pwsh -NoProfile -File '${goInstPs}' -Help 2>&1"
		fAssert    "[dcnv1] and -Help names every option"    fPsHelpNamesAll "${goInstPs}" -Help
		fAssert    "[dfjqg] go ps installer -Version is dated by its newest History entry" \
			fInstallerDated "${goInstPs}" pwsh -NoProfile -File "${goInstPs}" -Version
		fAssert    "[dfjqh] and --version gives the same answer" \
			fInstallerDated "${goInstPs}" pwsh -NoProfile -File "${goInstPs}" --version
		fAssertOut "[dcnv2] go ps installer refuses any other -Release"  "takes 'stable' or 'dev'" \
			bash -c "pwsh -NoProfile -File '${goInstPs}' -Release beta 2>&1"
		fAssert    "[dcnv3] and frames the refusal with blank lines"  fFramed pwsh -NoProfile -File "${goInstPs}" -Release beta
		## A native command's nonzero exit does not trip $ErrorActionPreference, and nothing read
		## $LASTEXITCODE - so a binary that would not run at all was reported as installed.
		## Reaching it needs a real install, so it is pinned in the source.
		fAssert "[dbfsv] go install.ps1 reads the verification's exit code" \
			bash -c "grep -q 'LASTEXITCODE' '${goInstPs}'"
		## Move-Item from the system temp is only atomic within one filesystem, and the temp dir
		## and the install dir usually are not the same one.
		fAssert "[dbfsw] go install.ps1 stages in the destination directory" \
			bash -c "grep -qF '.gitsby.install.' '${goInstPs}' && grep -q 'ChildPath (.\.gitsby' '${goInstPs}'"
		## 5.1 is what a fresh Windows install has, and the documented one-liner has to work on it.
		fAssert "[dbfsx] go install.ps1 does not turn Windows PowerShell 5.1 away" \
			bash -c "! grep -q 'needs PowerShell 7' '${goInstPs}'"
		fAssert "[dbfsy] and switches TLS 1.2 on for it"  bash -c "grep -q 'Tls12' '${goInstPs}'"
		fAssert "[dbfsz] and asks for basic parsing"      bash -c "grep -q 'UseBasicParsing' '${goInstPs}'"
		## The documented one-liners are 'iex' and a scriptblock, neither of which is a script
		## file - so -File coverage alone says nothing about them. Both must bind their
		## parameters, refuse by throwing rather than exiting, and leave the calling session
		## alive and unaltered. -Release dev with -Tag is a refusal that comes before any network call.
		if ((canNoTty)); then
			local goInstPsNative=""; goInstPsNative="$( fWinPath "${goInstPs}" )"
			## Decode the bytes ourselves rather than Get-Content, which quietly drops a BOM.
			local goReadInst="\$t = [Text.Encoding]::UTF8.GetString([IO.File]::ReadAllBytes('${goInstPsNative}'))"
			fAssertOut "[dbfky] go iex form binds and refuses"     'CAUGHT:'           fPwshText "${goReadInst}; try { \$t | Invoke-Expression } catch { \"CAUGHT: \$(\$_.Exception.Message)\" }; 'HOST ALIVE'"
			fAssertOut "[dbfkz] and leaves the session alive"      'HOST ALIVE'        fPwshText "${goReadInst}; try { \$t | Invoke-Expression } catch { \"CAUGHT: \$(\$_.Exception.Message)\" }; 'HOST ALIVE'"
			fAssertOut "[dbfm0] go scriptblock form binds options" 'both pick the release' fPwshText "${goReadInst}; try { & ([scriptblock]::Create(\$t)) -Release dev -Tag v1 -Target system } catch { \"CAUGHT: \$(\$_.Exception.Message)\" }; 'HOST ALIVE'"
			fAssertOut "[dbfm1] and leaves the session alive too"  'HOST ALIVE'        fPwshText "${goReadInst}; try { & ([scriptblock]::Create(\$t)) -Release dev -Tag v1 -Target system } catch { \"CAUGHT: \$(\$_.Exception.Message)\" }; 'HOST ALIVE'"
			fAssertOut "[dbfm2] go installer leaks no StrictMode"  'strict stayed off' fPwshText "${goReadInst}; try { \$t | Invoke-Expression } catch { }; try { \$q = \$neverSet; 'strict stayed off' } catch { 'STRICT LEAKED' }"
			fAssertOut "[dbfm3] go installer leaks no ErrorAction" 'EAP=Continue'      fPwshText "${goReadInst}; try { \$t | Invoke-Expression } catch { }; \"EAP=\$ErrorActionPreference\""
		else
			fSkipBlock "the go iex form without a tty (no setsid)"
		fi
		## Whole installs through install.ps1, with the network stood in for by fPsInstall's
		## stubs. The asset is the Bash one's stand-in, so these need a box that runs it.
		if ! ((isWindows)); then
			local psi="${work}/psinst"; mkdir -p "${psi}"
			cp "${ei}/asset" "${ei}/SHA256SUMS" "${psi}/"
			cat > "${psi}/stubs.ps1" <<-'PSEOF'
				function Invoke-WebRequest {
					param($Uri, $MaximumRedirection, [switch]$UseBasicParsing, $ErrorAction, $OutFile)
					Add-Content -LiteralPath "$env:FAKE_DIR/calls" -Value $Uri
					if ($Uri -like '*/releases/latest') {
						$to = 'https://github.com/yottacore/gitsby/releases/tag/v1.2.3'
						$carryOn = "$ErrorAction" -eq 'SilentlyContinue'
						if ($env:FAKE_SHAPE -eq '7') {
							$failure = [Exception]::new('Response status code does not indicate success: 302 (Found).')
							$headers = [pscustomobject]@{ Location = [uri]$to }
						} elseif ($env:FAKE_SHAPE -eq '51') {
							if ($carryOn) { $found = [Collections.Generic.Dictionary[string, string]]::new(); $found['Location'] = $to; return [pscustomobject]@{ StatusCode = 302; Headers = $found } }
							throw [InvalidOperationException]::new('Operation is not valid due to the current state of the object.')
						} else {
							if ($carryOn) { return }
							$failure = [Exception]::new('The remote server returned an error: (404) Not Found.')
							$headers = [Net.WebHeaderCollection]::new(); $headers.Add('Server', 'stub')
						}
						$failure | Add-Member -NotePropertyName Response -NotePropertyValue ([pscustomobject]@{ Headers = $headers })
						throw $failure
					}
					if ($Uri -like '*/SHA256SUMS') { return [pscustomobject]@{ Content = [IO.File]::ReadAllBytes("$env:FAKE_DIR/SHA256SUMS") } }
					if ($Uri -like '*/gitsby-*') { Copy-Item -LiteralPath "$env:FAKE_DIR/asset" -Destination $OutFile; return }
					throw "no stub for $Uri"
				}
				function Invoke-RestMethod {
					param($Uri, [switch]$UseBasicParsing)
					Add-Content -LiteralPath "$env:FAKE_DIR/calls" -Value $Uri
					if ($env:FAKE_SHAPE -eq 'nolist') { throw 'no network in the suite' }
					# The whole array as one object, the way 5.1 sends it.
					$pre = $env:FAKE_SHAPE -eq 'pre'
					$assets = @([pscustomobject]@{ name = 'gitsby-linux-amd64' })
					Write-Output -NoEnumerate @([pscustomobject]@{ tag_name = 'v1.2.2'; prerelease = $pre; assets = $assets }, [pscustomobject]@{ tag_name = 'v1.2.3'; prerelease = $pre; assets = $assets })
				}
			PSEOF
			## On 5.1 the redirect was never read, and the list it fell back to came back as one
			## item, which gave a tag made of every tag name. With no full release, 5.1's 404
			## has a WebHeaderCollection, where reading Location as a property is an error under
			## strict mode, and that error ended the run inside the catch.
			fAssertOut "[dcnsy] go ps installer reads the redirect on 5.1"  'gitsby v1\.2\.3 \(stand-in\)' \
				fPsInstall "${psi}" "${psi}/h51" 51 "${goInstPs}" -Yes
			fAssert    "[dcnsz] and needs no list lookup for it"  bash -c "! grep -q '/repos/' '${psi}/calls'"
			fAssertOut "[dcnt0] go ps installer takes the list on 5.1 when there's no full release"  'gitsby v1\.2\.3 \(stand-in\)' \
				fPsInstall "${psi}" "${psi}/hnofull" nofull "${goInstPs}" -Yes
			## The stub lists v1.2.2 ahead of v1.2.3, the order a backported fix publishes in, and
			## serves the stand-in for either tag.
			fAssert    "[dd5dj] and takes the highest version, not the first listed" \
				bash -c "grep -q '/download/v1\.2\.3/' '${psi}/calls' && ! grep -q '/download/v1\.2\.2/' '${psi}/calls'"
			fAssertOut "[dcnt1] go ps installer still reads 7's redirect"  'gitsby v1\.2\.3 \(stand-in\)' \
				fPsInstall "${psi}" "${psi}/h7" 7 "${goInstPs}" -Yes
			## The same lookup failure as [deyt2], with neither the redirect nor the list answering.
			fAssertOut "[deyt3] go ps installer names rate limiting as one possible cause of a failed lookup, pointing at -Tag" \
				'GitHub may be unreachable, or rate-limiting.*A specific release always works: -Tag TAG' \
				fPsInstall "${psi}" "${psi}/hnolist" nolist "${goInstPs}" -Yes
			## A system install promised write access, checked nothing, and failed at the copy
			## after the download with PowerShell's own error.
			if [[ ! -w /usr/local/bin ]]; then
				fAssertOut "[dcnt2] go ps installer refuses a system install it can't write, before the plan"  "which this shell doesn't have" \
					fPsInstall "${psi}" "${psi}/hsys" 7 "${goInstPs}" -Target system -Yes
				fAssert    "[dcnt3] and downloads nothing first"  bash -c "! grep -q '/gitsby-' '${psi}/calls'"
			else
				fSkipBlock "go ps installer system write checks (/usr/local/bin is writable here)"
			fi
			## The options belong to the function inside, so Get-Help on the file listed none.
			fAssert    "[dcnt4] go install.ps1's comment help names every option"  fPsHelpNamesAll "${goInstPs}" get-help
			## The Bash installer's long spellings were refused by the binder.
			fAssertOut "[dcnt5] go ps installer takes --tag=TAG and --yes"  'gitsby v1\.2\.3 \(stand-in\)' \
				fPsInstall "${psi}" "${psi}/hgnu" 7 "${goInstPs}" --tag=v1.2.3 --yes
			fAssert    "[dcnt6] and looks up no latest release"  bash -c "! grep -q 'releases/latest' '${psi}/calls'"
			fAssertOut "[dcnt7] go ps installer takes --target and --arch with the value apart"  'gitsby v1\.2\.3 \(stand-in\)' \
				fPsInstall "${psi}" "${psi}/hgnu2" 7 "${goInstPs}" --target user --arch amd64 -Yes
			fAssertOut "[dcnt8] go ps installer says a --tag needs a value"  '--tag needs a value' \
				fPsInstall "${psi}" "${psi}/hgnu3" 7 "${goInstPs}" -Yes --tag
			## The compare passed only because -ne ignores case.
			fAssert    "[dcnt9] go install.ps1 compares checksums with case spelled out"  bash -c "grep -q 'ToLowerInvariant() -cne' '${goInstPs}'"
			## $IsMacOS is a constant pwsh won't let a stub replace, so off a Mac this is a pin.
			# shellcheck disable=SC2016  ## pwsh's variable, matched as text.
			fAssert    "[ddf6j] go install.ps1 asks a Mac for gitsby-darwin-universal" \
				bash -c 'sed -n "/^    if (\\\$onMac) {\$/,/^    }\$/p" "$1" | grep -qF -- "$2"' _ "${goInstPs}" "\$goArch = 'universal'"
			## A binary that can't start throws, so the message for one that won't run was reached
			## only by one that started and failed.
			local psb="${work}/psbad"; mkdir -p "${psb}"
			cp "${psi}/stubs.ps1" "${psb}/"
			printf '\177ELF not a binary' > "${psb}/asset"
			local psbHash=""; psbHash="$( sha256sum "${psb}/asset" | cut -d' ' -f1 )"
			for eiOs in linux freebsd; do
				for eiArch in amd64 arm64; do echo "${psbHash}  gitsby-${eiOs}-${eiArch}"; done
			done > "${psb}/SHA256SUMS"
			echo "${psbHash}  gitsby-darwin-universal" >> "${psb}/SHA256SUMS"
			fAssertOut "[dcnta] go ps installer says when the installed binary can't start"  'but it would not run' \
				fPsInstall "${psb}" "${psb}/home" 7 "${goInstPs}" -Yes
			fAssertOut "[dcnv4] go ps installer's plan says it replaces the one already there"  'replacing the one already there' \
				fPsInstall "${psi}" "${psi}/h7" 7 "${goInstPs}" -Yes
			fAssert    "[dcnv5] go ps installer sets the pre-release notice off with blank lines"  fBlankAround 'No full release has a gitsby binary yet' \
				fPsInstall "${psi}" "${psi}/hpre" pre "${goInstPs}" -Yes
			fAssertOut "[dd5dk] and names the highest version in it"  'newest pre-release, v1\.2\.3' \
				fPsInstall "${psi}" "${psi}/hpre" pre "${goInstPs}" -Yes
			fAssert    "[dd5dm] go ps installer frames a successful install with blank lines" \
				fFramed fPsInstall "${psi}" "${psi}/h7" 7 "${goInstPs}" -Yes
			## Each refusal has to leave nothing installed; a warning in its place would not.
			local psv="${work}/psverify" psvDir=""
			for psvDir in sum nosums page exit3 badtag dottag eof; do mkdir -p "${psv}/${psvDir}"; cp "${psi}/stubs.ps1" "${psv}/${psvDir}/"; done
			cp "${ev}/tampered" "${psv}/sum/asset"; cp "${ei}/SHA256SUMS" "${psv}/sum/"
			cp "${ei}/asset" "${psv}/nosums/"
			cp "${ev}/portal" "${psv}/page/asset"; cp "${ev}/portalsums" "${psv}/page/SHA256SUMS"
			cp "${eb}/asset" "${eb}/SHA256SUMS" "${psv}/exit3/"
			cp "${ei}/asset" "${ei}/SHA256SUMS" "${psv}/badtag/"
			sed 's|/releases/tag/v1\.2\.3|/releases/tag/v1;id|' "${psi}/stubs.ps1" > "${psv}/badtag/stubs.ps1"
			cp "${ei}/asset" "${ei}/SHA256SUMS" "${psv}/dottag/"
			sed 's|/releases/tag/v1\.2\.3|/releases/tag/../x|' "${psi}/stubs.ps1" > "${psv}/dottag/stubs.ps1"
			cp "${ei}/asset" "${ei}/SHA256SUMS" "${psv}/eof/"
			fAssertOut "[dd5dn] go ps installer refuses a download that fails its checksum"  'Checksum mismatch for gitsby-' \
				fPsInstall "${psv}/sum" "${psv}/sum/home" 7 "${goInstPs}" -Yes
			fAssertFail "[dd5dp] and exits nonzero"  fPsInstall "${psv}/sum" "${psv}/sum/home" 7 "${goInstPs}" -Yes
			fAssert    "[dd5dq] and installs nothing"  bash -c "grep -q '/gitsby-' '${psv}/sum/calls' && [[ ! -e '${psv}/sum/home/.local/bin/gitsby' ]]"
			fAssertOut "[dd5dr] go ps installer refuses a release with no SHA256SUMS"  'publishes no SHA256SUMS' \
				fPsInstall "${psv}/nosums" "${psv}/nosums/home" 7 "${goInstPs}" -Yes
			fAssert    "[dd5ds] and never fetches the binary"  bash -c "grep -q '/SHA256SUMS\$' '${psv}/nosums/calls' && ! grep -q '/gitsby-' '${psv}/nosums/calls'"
			fAssert    "[dd5dt] and installs nothing"  bash -c "[[ ! -e '${psv}/nosums/home/.local/bin/gitsby' ]]"
			## The portal page is listed in SHA256SUMS, so only the first-byte check can refuse it.
			fAssertOut "[dd5dv] go ps installer refuses a web page served as the binary"  'came back as a web page' \
				fPsInstall "${psv}/page" "${psv}/page/home" 7 "${goInstPs}" -Yes
			fAssert    "[dd5dw] and installs nothing"  bash -c "[[ ! -e '${psv}/page/home/.local/bin/gitsby' ]]"
			## One byte is all the check needs, and ReadAllBytes loaded the whole binary to get it.
			fAssert    "[dd5dx] go install.ps1 reads only the first byte of the download" \
				bash -c "grep -q 'TotalCount 1' '${goInstPs}' && ! grep -qF 'ReadAllBytes(\$tmpFile)' '${goInstPs}'"
			## Started and failed, rather than failed to start: only $LASTEXITCODE says so.
			fAssertOut "[dd5dy] go ps installer says when the installed binary exits nonzero"  'but it would not run \(exit 3\)' \
				fPsInstall "${psv}/exit3" "${psv}/exit3/home" 7 "${goInstPs}" -Yes
			fAssertOut "[dd5dz] go ps installer refuses a redirect to a tag that isn't one"  "isn't a plain git tag" \
				fPsInstall "${psv}/badtag" "${psv}/badtag/home" 7 "${goInstPs}" -Yes
			fAssert    "[dd5e0] and fetches nothing with it"  bash -c "grep -q '/releases/latest\$' '${psv}/badtag/calls' && ! grep -q 'SHA256SUMS' '${psv}/badtag/calls'"
			## 7 hands the header back as a [uri], which collapses the '..' first. 5.1 hands back the text.
			fAssertOut "[dd80q] and one that climbs out with '..'"  "isn't a plain git tag" \
				fPsInstall "${psv}/dottag" "${psv}/dottag/home" 51 "${goInstPs}" -Yes
			fAssert    "[dd80r] and fetches nothing with it"  bash -c "grep -q '/releases/latest\$' '${psv}/dottag/calls' && ! grep -q 'SHA256SUMS' '${psv}/dottag/calls'"
			## Read-Host at end of input is AutomationNull, and -notmatch on that is falsy.
			fAssertOut "[dd5e1] go ps installer takes end of input at the prompt as a no"  'Aborted' \
				fPsInstall "${psv}/eof" "${psv}/eof/home" 7 "${goInstPs}"
			fAssert    "[dd5e2] and downloads and installs nothing"  bash -c "grep -q '/SHA256SUMS\$' '${psv}/eof/calls' && ! grep -q '/gitsby-' '${psv}/eof/calls' && [[ ! -e '${psv}/eof/home/.local/bin/gitsby' ]]"
			## The temp dir goes by -LiteralPath, so a bracket in TMPDIR is a character, not a wildcard.
			local pst="${work}/pstmp[1]"; mkdir -p "${pst}"
			TMPDIR="${pst}" fAssertOut "[dd5e3] go ps installer installs from a temp dir with brackets in its path"  'gitsby v1\.2\.3 \(stand-in\)' \
				fPsInstall "${psi}" "${psi}/htmp" 7 "${goInstPs}" -Yes
			fAssert    "[dd5e4] and removes its temp dir afterwards"  bash -c "[[ -z \"\$(ls -A '${pst}')\" ]]"
			## The plan named the file it would install and not the folder it would create first.
			local psUmask=""; psUmask="$(umask)"; umask 077
			fAssertOut "[dd81a] go ps installer's plan says it creates the folder"  "Create .*/\.local/bin \(it doesn't exist yet\)" \
				fPsInstall "${psi}" "${psi}/hfresh" 7 "${goInstPs}" -Yes
			umask "${psUmask}"
			## chmod +x kept the umask's other bits, so the two installers left different modes.
			fAssert    "[dd81b] and installs the binary 755 whatever the umask" \
				bash -c "[[ \"\$(fMode '${psi}/hfresh/.local/bin/gitsby')\" == 755 ]]"
			mkdir -p "${psi}/hro/.local"; chmod 555 "${psi}/hro/.local"
			fAssertOut "[dd81c] go ps installer refuses a user folder it can't write, before the plan"  "can't write there" \
				fPsInstall "${psi}" "${psi}/hro" 7 "${goInstPs}" -Yes
			fAssert    "[dd81d] and downloads nothing"  bash -c "! grep -q '/gitsby-' '${psi}/calls'"
			chmod 755 "${psi}/hro/.local"
			fAssert    "[dd5e5] go install.ps1 names its temp dir at random"  bash -c "grep -q 'tmpDir = Join-Path.*GetRandomFileName' '${goInstPs}'"
			local psTmp="${psi}/tmpdir"; mkdir -p "${psTmp}"
			TMPDIR="${psTmp}" fPsInstall "${psi}" "${psi}/htmp" 7 "${goInstPs}" -Yes >/dev/null 2>&1 || true
			# shellcheck disable=SC2016  ## the inner shell does the expanding.
			fAssert    "[deyx8] go install.ps1 installs and takes its temp folder away" \
				bash -c '[[ -x "$1/.local/bin/gitsby" && -z "$(ls -A -- "$2")" ]]' _ "${psi}/htmp" "${psTmp}"
			fAssert    "[deyx9] and removes it only as a real folder right under the temp folder" \
				bash -c "grep -q 'ReparsePoint) -and \$tmpItem.Parent.FullName' '${goInstPs}' && [[ \$(grep -c -- '-Recurse' '${goInstPs}') == 1 ]]"
			## With telemetry on, [dd5e4] failed on macOS from pwsh 7.6.9, on the runtime's .dotnet folder.
			# shellcheck disable=SC2016  ## pwsh does the expanding.
			printf '"telemetry opt-out: $env:POWERSHELL_TELEMETRY_OPTOUT"\n' > "${psi}/tele.ps1"
			fAssertOut "[dez8c] go ps installer checks run pwsh with telemetry off"  '^telemetry opt-out: 1$' \
				fPsInstall "${psi}" "${psi}/htele" 7 "${psi}/tele.ps1"
			## The install line with no -Tag, against the release lists the Bash installer's checks
			## use. FAKE_LATEST names the tag the redirect goes to, FAKE_LIST the list file, and
			## each tag's SHA256SUMS comes from FAKE_SUMS_DIR; an empty one fails.
			local rlp="${work}/rellistps"; mkdir -p "${rlp}"
			cp "${ei}/asset" "${rlp}/"
			cat > "${rlp}/stubs.ps1" <<-'PSEOF'
				function Invoke-WebRequest {
					param($Uri, $MaximumRedirection, [switch]$UseBasicParsing, $ErrorAction, $OutFile)
					Add-Content -LiteralPath "$env:FAKE_DIR/calls" -Value $Uri
					if ($Uri -like '*/releases/latest') {
						if (-not $env:FAKE_LATEST) { throw [Exception]::new('The remote server returned an error: (404) Not Found.') }
						$failure = [Exception]::new('Response status code does not indicate success: 302 (Found).')
						$failure | Add-Member -NotePropertyName Response -NotePropertyValue ([pscustomobject]@{ Headers = [pscustomobject]@{ Location = [uri]"https://github.com/yottacore/gitsby/releases/tag/$env:FAKE_LATEST" } })
						throw $failure
					}
					if ($Uri -match '/download/([^/]+)/SHA256SUMS$') {
						$sumsFile = Join-Path -Path $env:FAKE_SUMS_DIR -ChildPath $Matches[1]
						if (-not (Test-Path -LiteralPath $sumsFile)) { throw 'The remote server returned an error: (404) Not Found.' }
						return [pscustomobject]@{ Content = [IO.File]::ReadAllBytes($sumsFile) }
					}
					if ($Uri -like '*/gitsby-*') { Copy-Item -LiteralPath "$env:FAKE_DIR/asset" -Destination $OutFile; return }
					throw "no stub for $Uri"
				}
				function Invoke-RestMethod {
					param($Uri, [switch]$UseBasicParsing)
					Add-Content -LiteralPath "$env:FAKE_DIR/calls" -Value $Uri
					if (-not $env:FAKE_LIST) { throw 'Response status code does not indicate success: 403 (rate limit exceeded).' }
					$list = Get-Content -Raw -LiteralPath $env:FAKE_LIST | ConvertFrom-Json
					# The whole array as one object, the way 5.1 sends it.
					Write-Output -NoEnumerate @($list)
				}
			PSEOF
			## <case> names the home; <latest> and <list> as for fRlInstall. Calls go to ${rlp}/calls.
			fRlPsInstall(){ local rlCase="$1" rlLatest="$2" rlList="$3"; shift 3
				( export FAKE_LATEST="${rlLatest}" FAKE_LIST="${rlList}" FAKE_SUMS_DIR="${rl}/sums"; fPsInstall "${rlp}" "${rlp}/h-${rlCase}" 7 "${goInstPs}" "$@" ) ;}
			fAssertOut "[ddf9h] go ps installer takes a pre-release with a binary when the latest full release has none"  'newest pre-release, v3\.0\.0-beta\.1' \
				fRlPsInstall beta v2.1.0 "${rl}/beta.json" -Yes
			fAssert    "[ddf9j] and installs it from that pre-release" \
				bash -c "grep -q '/download/v3\.0\.0-beta\.1/gitsby-' '${rlp}/calls' && '${rlp}/h-beta/.local/bin/gitsby' --version | grep -q 'stand-in'"
			fAssertOut "[ddf9k] go ps installer takes a full release with a binary over a newer pre-release"  '\(v3\.0\.0\) from' \
				fRlPsInstall full "" "${rl}/full.json" -Yes
			fAssertOut "[dfjr7] go ps installer -Release dev takes the highest release, pre-releases included"  '\(v3\.1\.0-beta\.1\) from' \
				fRlPsInstall devfull v3.0.0 "${rl}/full.json" -Release dev -Yes
			fAssert    "[dfjr8] and asks the list, not releases/latest" \
				bash -c "grep -q '/repos/' '${rlp}/calls' && ! grep -q 'releases/latest' '${rlp}/calls'"
			fAssertOut "[dfjr9] and puts a full release above pre-releases of its own version"  '\(v3\.0\.0\) from' \
				fRlPsInstall devrc "" "${rl}/rc.json" -Release dev -Yes
			fAssertOut "[dfne7] go ps installer -Release dev ranks a dot-suffixed candidate by its own version"  '\(v3\.1\.0\.rc1\) from' \
				fRlPsInstall devdot "" "${rl}/dot.json" -Release dev -Yes
			fAssertOut "[dfne8] and puts a full release above a 4-number tag of its own version"  '\(v3\.0\.0\) from' \
				fRlPsInstall devfour "" "${rl}/four.json" -Release dev -Yes
			fAssertOut "[dfne9] go ps installer ranks a dot-suffixed pre-release by its own version while no full release has a binary"  'newest pre-release, v3\.1\.0\.rc1' \
				fRlPsInstall dotpre v2.1.0 "${rl}/dotpre.json" -Yes
			fAssertOut "[ddf9m] go ps installer says when no release publishes a binary"  'No release of yottacore/gitsby publishes a gitsby binary yet' \
				fRlPsInstall none v2.1.0 "${rl}/none.json" -Yes
			fAssert    "[ddf9n] and downloads nothing"  bash -c "grep -q '/repos/' '${rlp}/calls' && ! grep -q '/gitsby-' '${rlp}/calls'"
			fAssertOut "[ddf9p] go ps installer names the full release with no binary when the list can't be read"  'v2\.1\.0, the latest full release, has no gitsby binary.*rate-limiting' \
				fRlPsInstall nolist v2.1.0 "" -Yes
			fAssertOut "[ddf9q] go ps installer still refuses a -Tag release with no binary for this platform"  'Release v2\.1\.0 publishes no gitsby binary for' \
				fRlPsInstall tag21 v3.0.0 "${rl}/full.json" -Tag v2.1.0 -Yes
			fAssertOut "[ddf9r] and installs a -Tag pre-release"  'gitsby v1\.2\.3 \(stand-in\)' \
				fRlPsInstall tagb v3.0.0 "${rl}/full.json" -Tag v3.0.0-beta.1 -Yes
			fAssert    "[ddf9s] without looking anything up" \
				bash -c "grep -q '/download/v3\.0\.0-beta\.1/gitsby-' '${rlp}/calls' && ! grep -qE 'releases/latest|/repos/' '${rlp}/calls'"
		else
			fSkipBlock "whole installs through install.ps1 (not on Windows)"
		fi
	else
		fSkipBlock "the Go PowerShell installer checks (no pwsh)"
	fi

	## PowerShell only. Set-Location moves PowerShell's own location, not the process cwd, so a
	## script that starts git itself must pass the working directory or reads and writes end up in
	## different repos. Every other check cds in bash before starting pwsh, which hides it.

	## A pull whose autostash reapply conflicts still exits 0, so nothing downstream noticed and
	## 'git add --all' marked the conflict resolved - committing the markers and pushing them.
	## The everyday case: local edits to the same lines a teammate already pushed.
	local cf="${work}/$1-conflict"
	mkdir -p "${cf}"
	git init --quiet --bare -b main "${cf}/origin.git"
	git clone --quiet "${cf}/origin.git" "${cf}/mine" 2>/dev/null
	( cd "${cf}/mine" && printf 'line1\nline2\nline3\n' > shared.txt && git add --all && git commit --quiet -m "initial" && git push --quiet -u origin main )
	git clone --quiet "${cf}/origin.git" "${cf}/theirs"
	( cd "${cf}/theirs" && printf 'line1\nTHEIRS\nline3\n' > shared.txt && git add --all && git commit --quiet -m "their edit" && git push --quiet origin main )
	( cd "${cf}/mine" && printf 'line1\nMINE\nline3\n' > shared.txt )
	## The refusal's own list, from the first run: the status block names the file too, and a
	## second run's names it as UU, so a grep of all output passed with the list taken out.
	fAssertFail "[daf7w] update refuses a conflicted autostash reapply"  bash -c "cd '${cf}/mine' && '${gitsby}' -q update 'mine' > '${cf}/update.out' 2>&1"
	fAssert     "[daf7x] and names the conflicted file"  bash -c "grep -qx '    shared\.txt' <<< \"\$(grep -A1 -F 'Unresolved conflicts; nothing was committed:' '${cf}/update.out')\""
	fAssert     "[daf7y] and commits no conflict markers"  bash -c "cd '${cf}/mine' && ! git log -p | grep -q '<<<<<<<'"
	fAssert     "[daf7z] and leaves the merge unresolved for the user"  bash -c "cd '${cf}/mine' && [[ -n \"\$(git diff --name-only --diff-filter=U)\" ]]"

	## br create and br hotfix pull with --autostash off a protected branch and commit nothing
	## after it, so the commit's conflict check never ran: they branched and pushed over the markers.
	local cfb
	for cfb in create hotfix; do
		git clone --quiet "${cf}/origin.git" "${cf}/br-${cfb}" 2>/dev/null
		(
			cd "${cf}/br-${cfb}" || exit 1
			git reset --quiet --keep HEAD~1 && printf 'line1\nMINE\nline3\n' > shared.txt
			rc=0; "${gitsby}" -q br "${cfb}" "cf${cfb}" > "${cf}/br-${cfb}.out" 2>&1 || rc=$?
			echo "${rc}" > "${cf}/br-${cfb}.rc"
		)
	done
	fAssert     "[dfg1e] br create refuses a conflicted autostash reapply"  bash -c "[[ \"\$(cat '${cf}/br-create.rc')\" == 1 ]]"
	fAssert     "[dfg1f] and names the conflicted file and the stash"  bash -c "grep -qx '    shared\.txt' '${cf}/br-create.out' && grep -qF \"run 'gitsby br create cfcreate' again. Git also kept your pre-pull tree - see 'git stash list'\" '${cf}/br-create.out'"
	fAssert     "[dfg1g] and makes no branch, here or on origin"  bash -c "cd '${cf}/br-create' && [[ \"\$(git branch --show-current)\" == main ]] && ! git show-ref --quiet refs/heads/cfcreate && [[ -z \"\$(git ls-remote --heads origin cfcreate)\" ]]"
	fAssert     "[dfg1h] br hotfix refuses it too"  bash -c "[[ \"\$(cat '${cf}/br-hotfix.rc')\" == 1 ]]"
	fAssert     "[dfg1j] and makes no hotfix branch, leaving the conflict and the stash"  bash -c "cd '${cf}/br-hotfix' && ! git show-ref --quiet refs/heads/hotfix/cfhotfix && [[ -z \"\$(git ls-remote --heads origin hotfix/cfhotfix)\" ]] && [[ -n \"\$(git diff --name-only --diff-filter=U)\" ]] && [[ -n \"\$(git stash list)\" ]]"

	## Every command that parks pulls with --autostash and stops in the commit's conflict check.
	## The advice there named pullcom for all of them, which commits but doesn't push, switch or
	## open the PR. Each clone stands on a feature branch one commit behind origin's, with an edit
	## to the line that commit changed.
	( cd "${cf}/theirs" || exit 1
	  git checkout --quiet -b cffeat && git push --quiet -u origin cffeat
	  printf 'line1\nTHEIRS\nFEAT\n' > shared.txt && git commit --quiet -am "their feat edit" && git push --quiet origin cffeat )
	local cfp cfpRun
	for cfp in sync switch prcreate create merge; do
		case "${cfp}" in
			sync)     cfpRun=(sync) ;;
			switch)   cfpRun=(br switch main) ;;
			prcreate) cfpRun=(pr create) ;;
			create)   cfpRun=(br create cfnew) ;;
			merge)    cfpRun=(br merge) ;;
		esac
		git clone --quiet "${cf}/origin.git" "${cf}/park-${cfp}" 2>/dev/null
		(
			cd "${cf}/park-${cfp}" || exit 1
			git checkout --quiet cffeat && git reset --quiet --keep HEAD~1 && printf 'line1\nTHEIRS\nMINE\n' > shared.txt
			rc=0; PATH="${ghp}" "${gitsby}" -q "${cfpRun[@]}" > "${cf}/park-${cfp}.out" 2>&1 || rc=$?
			echo "${rc}" > "${cf}/park-${cfp}.rc"
		)
	done
	fAssert     "[dfhh3] sync, br switch, pr create, br create and br merge refuse a conflicted autostash reapply"  bash -c "for c in sync switch prcreate create merge; do [[ \"\$(cat '${cf}'/park-\${c}.rc)\" == 1 ]] || exit 1; done"
	fAssert     "[dfhh4] and each names itself to run again, not pullcom"  bash -c "cd '${cf}' && grep -qF \"run 'gitsby sync' again.\" park-sync.out && grep -qF \"run 'gitsby br switch main' again.\" park-switch.out && grep -qF \"run 'gitsby pr create' again.\" park-prcreate.out && grep -qF \"run 'gitsby br create cfnew' again.\" park-create.out && grep -qF \"run 'gitsby br merge' again.\" park-merge.out && ! grep -q 'pullcom' park-*.out"
	fAssert     "[dfhh5] and stays on the branch with the conflict and the stash, pushing nothing"  bash -c "for c in sync switch prcreate create merge; do cd '${cf}'/park-\${c} && [[ \"\$(git branch --show-current)\" == cffeat ]] && [[ -n \"\$(git diff --name-only --diff-filter=U)\" ]] && [[ -n \"\$(git stash list)\" ]] || exit 1; done; [[ -z \"\$(git -C '${cf}/origin.git' branch --list cfnew)\" ]] && [[ \"\$(git -C '${cf}/origin.git' rev-parse main)\" == \"\$(git -C '${cf}/theirs' rev-parse main)\" ]]"

	## A --staged run commits the index only, so advice that dropped the flag led to a rerun that
	## committed the whole tree. A stash pop left the conflict, and --no-fetch skips the pull,
	## which git refuses over unmerged files before the commit's check is reached.
	git clone --quiet "${cf}/origin.git" "${cf}/park-staged" 2>/dev/null
	(
		cd "${cf}/park-staged" || exit 1
		git checkout --quiet cffeat && printf 'line1\nTHEIRS\nSTASHED\n' > shared.txt && git stash --quiet
		printf 'line1\nTHEIRS\nCOMMITTED\n' > shared.txt && git add shared.txt && git commit --quiet -m "committed here"
		git stash pop --quiet >/dev/null 2>&1 || true  ## exits 1 on the conflict it leaves
		echo left > left.txt
		rc=0; "${gitsby}" -q --no-fetch sync --staged > "${cf}/park-staged.out" 2>&1 || rc=$?
		echo "${rc}" > "${cf}/park-staged.rc"
	)
	fAssert     "[dfhh6] a --staged sync stopped on a conflict names --staged to run again"  bash -c "cd '${cf}' && [[ \"\$(cat park-staged.rc)\" == 1 ]] && grep -qF \"run 'gitsby sync --staged' again.\" park-staged.out"

	## A submodule with its own edits or untracked files shows in status, but 'git add --all'
	## stages nothing for it. Deciding from status, the commit ran with nothing staged and failed,
	## and the protected-branch checks refused work that isn't this repo's to commit.
	local smd="${work}/$1-submodule"
	mkdir -p "${smd}"
	git init --quiet -b main "${smd}/child"
	( cd "${smd}/child" && echo c > c.txt && git add --all && git commit --quiet -m child )
	git init --quiet --bare -b main "${smd}/origin.git"
	git clone --quiet "${smd}/origin.git" "${smd}/top" 2>/dev/null
	(
		cd "${smd}/top" || exit 1
		echo a > a.txt && git add --all
		git -c protocol.file.allow=always submodule --quiet add "${smd}/child" child
		git commit --quiet -m init && git tag -a v0.1.0 -m v0.1.0 && git push --quiet -u origin main v0.1.0
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git checkout --quiet -b smfeat && git push --quiet -u origin smfeat
		echo u > child/untracked.txt && echo m >> child/c.txt
	)
	fAssert    "[dfg1k] pullcom with only a dirty submodule succeeds"  bash -c "cd '${smd}/top' && '${gitsby}' -q pullcom 'sub'"
	fAssert    "[dfg1m] and commits nothing"  bash -c "cd '${smd}/top' && [[ \"\$(git rev-list --count HEAD)\" == 1 ]]"
	fAssert    "[dfg1n] sync with only a dirty submodule succeeds"  bash -c "cd '${smd}/top' && '${gitsby}' -q sync 'sub'"
	fAssert    "[dfg1p] br switch off main with only a dirty submodule moves"  bash -c "cd '${smd}/top' && git checkout --quiet main && '${gitsby}' -q br switch smfeat && [[ \"\$(git branch --show-current)\" == smfeat ]]"
	fAssert    "[dfg1q] -q sync on main with only a dirty submodule isn't a direct push"  bash -c "cd '${smd}/top' && git checkout --quiet main && '${gitsby}' -q sync 'sub'; rc=\$?; git checkout --quiet dev; exit \${rc}"
	fAssertOut "[dfg1r] release with only a dirty submodule has nothing new"  'Nothing new to release since v0\.1\.0'  bash -c "cd '${smd}/top' && '${gitsby}' -q release 2>&1"
	fAssert    "[dfg1s] and cuts no tag"  bash -c "cd '${smd}/top' && ! git rev-parse -q --verify refs/tags/v0.1.1 >/dev/null"
	fAssert    "[dfg1t] a submodule moved to another commit is still committed"  bash -c "cd '${smd}/top' && git checkout --quiet smfeat && ( cd child && git add --all && git commit --quiet -m moved ) && '${gitsby}' -q pullcom 'bump' && [[ -z \"\$(git status --porcelain)\" ]] && git log -1 --pretty=%s | grep -qx bump"
	fAssert    "[dfjwp] and with diff.ignoreSubmodules=all too"  bash -c "cd '${smd}/top' && git config diff.ignoreSubmodules all && ( cd child && git commit --quiet --allow-empty -m again ) && '${gitsby}' -q pullcom 'bump2'; rc=\$?; git config --unset diff.ignoreSubmodules; [[ \${rc} == 0 && -z \"\$(git status --porcelain)\" ]] && git log -1 --pretty=%s | grep -qx bump2"

	## fetch.recurseSubmodules defaults to on-demand, so once origin's dev moves a submodule, the
	## fetch also fetches the submodule, and exits 1 when its remote is gone. Taken as offline,
	## that skipped the pull though origin had answered.
	local smg="${work}/$1-submodulegone"
	mkdir -p "${smg}"
	git init --quiet --bare -b main "${smg}/child.git"
	git clone --quiet "${smg}/child.git" "${smg}/childwork" 2>/dev/null
	git init --quiet --bare -b main "${smg}/origin.git"
	git clone --quiet "${smg}/origin.git" "${smg}/theirs" 2>/dev/null
	(
		cd "${smg}/childwork" || exit 1
		echo c > c.txt && git add --all && git commit --quiet -m child && git push --quiet origin main
		cd "${smg}/theirs" || exit 1
		echo a > a.txt && git add --all
		git -c protocol.file.allow=always submodule --quiet add "${smg}/child.git" child
		git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git -c protocol.file.allow=always clone --quiet --recurse-submodules -b dev "${smg}/origin.git" "${smg}/mine" 2>/dev/null
		cd "${smg}/mine" && git config protocol.file.allow always
		cd "${smg}/childwork" && echo d >> c.txt && git commit --quiet -am more && git push --quiet origin main
		cd "${smg}/theirs/child" && git pull --quiet origin main
		cd "${smg}/theirs" && git add child && git commit --quiet -m bump && git push --quiet origin dev
		mv "${smg}/child.git" "${smg}/child.moved"
		cd "${smg}/mine" || exit 1
		rc=0; "${gitsby}" -q pullcom 'gone' > "${smg}/pullcom.out" 2>&1 || rc=$?
		echo "${rc}" > "${smg}/pullcom.rc"
	)
	fAssert     "[dfkym] pullcom pulls when only a submodule's fetch fails"  bash -c "cd '${smg}/mine' && [[ \"\$(cat ../pullcom.rc)\" == 0 ]] && git merge-base --is-ancestor \"\$(git -C '${smg}/origin.git' rev-parse dev)\" HEAD"
	fAssert     "[dfkyn] and names the submodule fetch rather than offline"  bash -c "cd '${smg}' && grep -qF \"fetching a submodule failed\" pullcom.out && ! grep -qE 'offline|unreachable' pullcom.out"
	fAssert     "[dfm00] and keeps origin's submodule bump, though the submodule lacks that commit"  bash -c "cd '${smg}/mine' && [[ \"\$(git rev-parse HEAD:child)\" == \"\$(git -C '${smg}/origin.git' rev-parse dev:child)\" ]]"

	## A pull moves the gitlink but not the submodule's checkout, so 'git add --all' staged the
	## old commit, and pullcom committed it, undoing origin's bump for the next sync to push.
	local smb="${work}/$1-submodulebump"
	mkdir -p "${smb}"
	git init --quiet --bare -b main "${smb}/child.git"
	git clone --quiet "${smb}/child.git" "${smb}/childwork" 2>/dev/null
	git init --quiet --bare -b main "${smb}/origin.git"
	git clone --quiet "${smb}/origin.git" "${smb}/theirs" 2>/dev/null
	(
		cd "${smb}/childwork" || exit 1
		echo c > c.txt && git add --all && git commit --quiet -m child && git push --quiet origin main
		cd "${smb}/theirs" || exit 1
		echo a > a.txt && git add --all
		git -c protocol.file.allow=always submodule --quiet add "${smb}/child.git" child
		git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git -c protocol.file.allow=always clone --quiet --recurse-submodules -b dev "${smb}/origin.git" "${smb}/mine" 2>/dev/null
		cd "${smb}/mine" && git config protocol.file.allow always
		cd "${smb}/childwork" && echo d >> c.txt && git commit --quiet -am more && git push --quiet origin main
		cd "${smb}/theirs/child" && git pull --quiet origin main
		cd "${smb}/theirs" && git add child && git commit --quiet -m bump && git push --quiet origin dev
		cd "${smb}/mine" || exit 1
		echo m > m.txt
		"${gitsby}" -q pullcom 'mine' > "${smb}/pullcom.out" 2>&1
		echo "$?" > "${smb}/pullcom.rc"
		git rev-parse HEAD > "${smb}/head.1"
		"${gitsby}" -q pullcom 'again' > "${smb}/pullcom2.out" 2>&1
		echo "$?" > "${smb}/pullcom2.rc"
	)
	fAssert     "[dfkzx] pullcom after origin bumps a submodule keeps the bump and commits the rest"  bash -c "cd '${smb}/mine' && [[ \"\$(cat ../pullcom.rc)\" == 0 && \"\$(git rev-parse HEAD:child)\" == \"\$(git -C '${smb}/origin.git' rev-parse dev:child)\" ]] && git log -1 --pretty=%s | grep -qx mine && git cat-file -e HEAD:m.txt"
	fAssert     "[dfkzy] and says it left the submodule out, naming its path and git submodule update"  bash -c "cd '${smb}' && grep -qF 'WARNING: A submodule is checked out behind the commit this branch records for it, so it was left out of the commit' pullcom.out && grep -qF 'git submodule update' pullcom.out && grep -qE '^  File: .*/mine/child\$' pullcom.out"
	fAssert     "[dfkzz] a second pullcom with the submodule still behind commits nothing and keeps the bump"  bash -c "cd '${smb}/mine' && [[ \"\$(cat ../pullcom2.rc)\" == 0 && \"\$(git rev-parse HEAD)\" == \"\$(cat ../head.1)\" && \"\$(git rev-parse HEAD:child)\" == \"\$(git -C '${smb}/origin.git' rev-parse dev:child)\" ]] && grep -qF 'Nothing to commit.' ../pullcom2.out"
	fAssert     "[dfm01] once the submodule is updated, the tree is clean"  bash -c "cd '${smb}/mine' && git submodule --quiet update && [[ -z \"\$(git status --porcelain)\" ]]"
	## The checks made before anything is staged counted that submodule as work too, so br switch
	## refused to leave dev, naming pullcom, and sync on dev called it a direct push.
	fAssert     "[dfm09] br switch off dev with only a submodule behind its gitlink moves"  bash -c "cd '${smb}/mine' && git push --quiet origin dev && git -C child checkout --quiet HEAD~1 && git branch smbfeat && '${gitsby}' -q br switch smbfeat >/dev/null 2>&1 && [[ \"\$(git branch --show-current)\" == smbfeat ]]"
	fAssert     "[dfm0a] -q sync on dev with only that submodule isn't a direct push, and pushes no move back"  bash -c "cd '${smb}/mine' && git checkout --quiet dev && '${gitsby}' -q sync 'smb' >/dev/null 2>&1 && [[ \"\$(git -C '${smb}/origin.git' rev-parse dev:child)\" == \"\$(git rev-parse HEAD:child)\" && \"\$(git -C child rev-parse HEAD)\" != \"\$(git rev-parse HEAD:child)\" ]]"
	fAssert     "[dfm0b] a submodule moved sideways still counts as work on dev"  bash -c "cd '${smb}/mine' && ( cd child && git checkout --quiet -b side && git commit --quiet --allow-empty -m side ) && ! '${gitsby}' -q br switch smbfeat >/dev/null 2>&1; rc=\$?; git -C child checkout --quiet --detach HEAD~1; exit \${rc}"

	## A pull or switch that drops a submodule leaves its folder, since git won't delete a repository. 'git add --all' staged it as an embedded repo, so the commit put the submodule back with no .gitmodules entry and sync pushed it, and a move left origin with both folders. Every case asserts one thing: a tree with no edits commits nothing. Each has its own clone, so one doesn't start from what another committed.
	local smo="${work}/$1-submoduledropped"
	mkdir -p "${smo}"
	git init --quiet --bare -b main "${smo}/child.git"
	git clone --quiet "${smo}/child.git" "${smo}/childwork" 2>/dev/null
	git init --quiet --bare -b main "${smo}/origin.git"
	git clone --quiet "${smo}/origin.git" "${smo}/theirs" 2>/dev/null
	(
		cd "${smo}/childwork" || exit 1
		echo c > c.txt && git add --all && git commit --quiet -m child && git push --quiet origin main
		cd "${smo}/theirs" || exit 1
		echo a > a.txt && git add --all
		git -c protocol.file.allow=always submodule --quiet add "${smo}/child.git" sub
		git -c protocol.file.allow=always submodule --quiet add "${smo}/child.git" moved
		git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
		for clone in mine switch edit readd hand; do
			git -c protocol.file.allow=always clone --quiet --recurse-submodules -b dev "${smo}/origin.git" "${smo}/${clone}" 2>/dev/null
			git -C "${smo}/${clone}" config protocol.file.allow always
		done
		git rm --quiet sub && git mv moved moved2 && git commit --quiet -m drop && git push --quiet origin dev
		## The other clones pull with plain git, which leaves the folders untracked and commits nothing.
		for clone in switch edit readd hand; do
			git -C "${smo}/${clone}" pull --quiet 2>/dev/null
		done
		git -C "${smo}/switch" branch --quiet withsub HEAD~1
		git -C "${smo}/switch" checkout --quiet -b nosub
		git -C "${smo}/switch" push --quiet -u origin nosub
	)
	fAssert     "[dg51t] br switch off a branch without the submodule and back commits nothing on either"  bash -c "cd '${smo}/switch' && nosub=\$(git rev-parse nosub) && with=\$(git rev-parse withsub) && '${gitsby}' -q br switch withsub >/dev/null 2>&1 && [[ \"\$(git branch --show-current)\" == withsub ]] && '${gitsby}' -q br switch nosub >/dev/null 2>&1 && [[ \"\$(git branch --show-current)\" == nosub && \"\$(git rev-parse nosub)\" == \"\${nosub}\" && \"\$(git rev-parse origin/nosub)\" == \"\${nosub}\" && \"\$(git rev-parse withsub)\" == \"\${with}\" ]]"
	fAssert     "[dg51v] pullcom with an edit commits the edit and not the folders"  bash -c "cd '${smo}/edit' && echo m > m.txt && '${gitsby}' -q pullcom 'edit' >/dev/null 2>&1 && git cat-file -e HEAD:m.txt && [[ -z \"\$(git ls-tree HEAD sub moved)\" ]]"
	## Guards: the folder added back with git submodule add, as the warning says, and a repo made in the tree by hand, are the user's, and are committed.
	fAssert     "[dg51w] the folder added back with git submodule add is committed"  bash -c "cd '${smo}/readd' && git -c protocol.file.allow=always submodule --quiet add '${smo}/child.git' sub >/dev/null 2>&1 && git reset --quiet && '${gitsby}' -q pullcom 'back' >/dev/null 2>&1 && [[ \"\$(git ls-tree HEAD sub | cut -c1-6)\" == 160000 ]] && git config --blob HEAD:.gitmodules submodule.sub.path >/dev/null"
	fAssert     "[dg51x] a repo made in the tree by hand is committed, its git dir in the folder or apart"  bash -c "cd '${smo}/hand' && git init --quiet nested && git -C nested commit --quiet --allow-empty -m n && git init --quiet --separate-git-dir '${smo}/apart.git' apart && git -C apart commit --quiet --allow-empty -m n && '${gitsby}' -q pullcom 'nested' >/dev/null 2>&1 && [[ \"\$(git ls-tree HEAD nested apart | cut -c1-6 | sort -u)\" == 160000 && \"\$(git ls-tree HEAD nested apart | wc -l)\" == 2 ]]"
	## sync goes last, since a build with the bug pushes the folders to origin's dev, where the pulls above would take them.
	(
		cd "${smo}/mine" || exit 1
		rc=0; "${gitsby}" -q sync > "${smo}/sync.out" 2>&1 || rc=$?
		echo "${rc}" > "${smo}/sync.rc"
		rc=0; "${gitsby}" -q sync > "${smo}/sync2.out" 2>&1 || rc=$?
		echo "${rc}" > "${smo}/sync2.rc"
	)
	fAssert     "[dg51q] -q sync after origin drops one submodule and moves another commits and pushes nothing"  bash -c "cd '${smo}/mine' && [[ \"\$(cat ../sync.rc)\" == 0 && \"\$(git rev-parse HEAD)\" == \"\$(git -C '${smo}/theirs' rev-parse HEAD)\" && \"\$(git -C '${smo}/origin.git' rev-parse dev)\" == \"\$(git -C '${smo}/theirs' rev-parse HEAD)\" && -e sub/.git && -e moved/.git ]]"
	fAssert     "[dg51r] and says it left both folders out, naming each"  bash -c "cd '${smo}' && grep -qF \"WARNING: A folder holds a submodule this branch doesn't have, so it was left out of the commit\" sync.out && grep -qE '^ +(File: +)?/.*/mine/sub\$' sync.out && grep -qE '^ +(File: +)?/.*/mine/moved\$' sync.out"
	fAssert     "[dg51s] a second -q sync on dev commits nothing"  bash -c "cd '${smo}/mine' && [[ \"\$(cat ../sync2.rc)\" == 0 && \"\$(git rev-parse HEAD)\" == \"\$(git -C '${smo}/theirs' rev-parse HEAD)\" ]] && grep -qF 'Nothing to commit.' ../sync2.out"

	## git merge never reads submodule.recurse, so with it set the pull left the submodule's
	## checkout behind, where git pull updates it. And the warning for a submodule moved back on
	## purpose named only 'git submodule update', which undoes that move.
	local smr="${work}/$1-submodulerecurse"
	mkdir -p "${smr}"
	git init --quiet --bare -b main "${smr}/child.git"
	git clone --quiet "${smr}/child.git" "${smr}/childwork" 2>/dev/null
	git init --quiet --bare -b main "${smr}/origin.git"
	git clone --quiet "${smr}/origin.git" "${smr}/theirs" 2>/dev/null
	(
		cd "${smr}/childwork" || exit 1
		echo c > c.txt && git add --all && git commit --quiet -m child && git push --quiet origin main
		cd "${smr}/theirs" || exit 1
		echo a > a.txt && git add --all
		git -c protocol.file.allow=always submodule --quiet add "${smr}/child.git" child
		git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git -c protocol.file.allow=always clone --quiet --recurse-submodules -b dev "${smr}/origin.git" "${smr}/mine" 2>/dev/null
		cd "${smr}/mine" && git config protocol.file.allow always
		fBump(){ ( cd "${smr}/childwork" && echo d >> c.txt && git commit --quiet -am more && git push --quiet origin main; cd "${smr}/theirs/child" && git pull --quiet origin main; cd "${smr}/theirs" && git pull --quiet --ff-only origin dev && git add child && git commit --quiet -m bump && git push --quiet origin dev ) ;}
		fBump
		cd "${smr}/mine" || exit 1
		git config submodule.recurse true
		echo m > m.txt
		rc=0; "${gitsby}" -q pullcom 'r1' > "${smr}/r1.out" 2>&1 || rc=$?
		echo "${rc}" > "${smr}/r1.rc"
		git -C child rev-parse HEAD > "${smr}/child.1"
		git rev-parse HEAD:child > "${smr}/recorded.1"
		git log -1 --pretty=%s > "${smr}/subject.1"
		git push --quiet origin dev
		git config --unset submodule.recurse
		git -C child checkout --quiet HEAD~1
		git rev-parse HEAD > "${smr}/head.2"
		rc=0; "${gitsby}" -q pullcom 'r2' > "${smr}/r2.out" 2>&1 || rc=$?
		echo "${rc}" > "${smr}/r2.rc"
		git rev-parse HEAD > "${smr}/head.2after"
		## A bump the submodule can't fetch: the update fails, and the run goes on.
		git config submodule.recurse true
		fBump
		mv "${smr}/child.git" "${smr}/child.moved"
		echo x > x.txt
		rc=0; "${gitsby}" -q pullcom 'r3' > "${smr}/r3.out" 2>&1 || rc=$?
		echo "${rc}" > "${smr}/r3.rc"
		git rev-parse HEAD:child > "${smr}/recorded.3"
		git log -1 --pretty=%s > "${smr}/subject.3"
		git cat-file -e HEAD:x.txt && touch "${smr}/x.3"
		mv "${smr}/child.moved" "${smr}/child.git"
		git -c protocol.file.allow=always submodule --quiet update
		git -C child checkout --quiet HEAD~1
		git add child
		rc=0; "${gitsby}" -q pullcom --staged -m 'r4' > "${smr}/r4.out" 2>&1 || rc=$?
		echo "${rc}" > "${smr}/r4.rc"
	)
	fAssert     "[dfnaw] with submodule.recurse set, pullcom after a bump updates the submodule's checkout"  bash -c "cd '${smr}/mine' && [[ \"\$(cat ../r1.rc)\" == 0 && \"\$(cat ../child.1)\" == \"\$(cat ../recorded.1)\" && \"\$(cat ../subject.1)\" == r1 ]] && ! grep -qF WARNING ../r1.out"
	fAssert     "[dfnax] and its plan lists the update"  bash -c "cd '${smr}' && grep -qE '^    git submodule update --recursive --checkout \\*\$' r1.out"
	fAssert     "[dfnay] a submodule moved back on purpose is left out, and the warning names git add and --staged"  bash -c "cd '${smr}' && [[ \"\$(cat r2.rc)\" == 0 && \"\$(cat head.2after)\" == \"\$(cat head.2)\" ]] && grep -qF 'Nothing to commit.' r2.out && grep -qE \"^          git add '.*/mine/child'\\\$\" r2.out && grep -qE '^          gitsby pullcom --staged\$' r2.out && ! grep -qF 'that move' r2.out && ! grep -qF 'submodule update --recursive' r2.out"
	fAssert     "[dfnaz] a failed submodule update warns, and the run commits the rest and keeps the bump"  bash -c "cd '${smr}/mine' && [[ \"\$(cat ../r3.rc)\" == 0 && \"\$(cat ../recorded.3)\" == \"\$(git -C '${smr}/origin.git' rev-parse dev:child)\" && \"\$(cat ../subject.3)\" == r3 && -e ../x.3 ]] && grep -qF \"WARNING: 'git submodule update --recursive --checkout' failed (exit \" ../r3.out"
	fAssert     "[dfnb0] with it set, git add and --staged commit the move back, which the update keeps"  bash -c "cd '${smr}/mine' && [[ \"\$(cat ../r4.rc)\" == 0 && \"\$(git rev-parse HEAD:child)\" == \"\$(git -C child rev-parse HEAD)\" && \"\$(git rev-parse HEAD:child)\" != \"\$(git -C '${smr}/origin.git' rev-parse dev:child)\" ]] && git log -1 --pretty=%s | grep -qx r4 && grep -qF 'git submodule update --recursive --checkout ...' ../r4.out"

	## status.showUntrackedFiles=no hides untracked files from status, but 'git add --all' still
	## takes them. Read from status, the plan said clean and the guards let them through.
	local hu="${work}/$1-hideuntracked"
	mkdir -p "${hu}"
	git init --quiet --bare -b main "${hu}/origin.git"
	git clone --quiet "${hu}/origin.git" "${hu}/work" 2>/dev/null
	git init --quiet -b main "${hu}/fresh"
	git init --quiet --bare -b main "${hu}/fresh.git"
	(
		cd "${hu}/work" || exit 1
		echo a > a.txt && git add --all && git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git checkout --quiet -b hufeat && git push --quiet -u origin hufeat
		git checkout --quiet dev
		git config status.showUntrackedFiles no
		echo u > untracked.txt
		cd "${hu}/fresh" || exit 1
		git config status.showUntrackedFiles no
		echo f > f.txt
	)
	fAssertOut  "[dfh4j] -q sync on dev with untracked files hidden refuses the direct push"  'Nothing was done'  bash -c "cd '${hu}/work' && '${gitsby}' -q sync 'hu' 2>&1"
	fAssert     "[dfh4k] and commits and pushes nothing"  bash -c "cd '${hu}/work' && [[ \"\$(git rev-list --count HEAD)\" == 1 && \"\$(git rev-list --count origin/dev)\" == 1 ]]"
	fAssertOut  "[dfh4m] the plan lists the hidden untracked file"  '^    \?\? untracked\.txt$'  bash -c "cd '${hu}/work' && '${gitsby}' -q status 2>&1"
	fAssertOut  "[dfh4n] br switch off dev with only a hidden untracked file refuses"  "Working tree has changes on 'dev'"  bash -c "cd '${hu}/work' && '${gitsby}' -q br switch hufeat 2>&1"
	fAssert     "[dfh4p] repo connect with no commits and only hidden untracked files publishes them"  bash -c "cd '${hu}/fresh' && '${gitsby}' -q repo connect '${hu}/fresh.git' >/dev/null 2>&1 && git -C '${hu}/fresh.git' ls-tree -r --name-only main | grep -qx f\.txt"
	## A git status that fails, as git 2.39's does over status.showUntrackedFiles=false, listed
	## nothing: the plan said clean, and connect with no commits said there was nothing to publish.
	git init --quiet -b main "${hu}/badstatus"
	git init --quiet --bare -b main "${hu}/badstatus.git"
	( cd "${hu}/badstatus" || exit 1; git config status.showUntrackedFiles bogus; echo b > b.txt )
	fAssertOut    "[dg3kk] the plan says when git status fails"  '^    \(unknown - git status failed: '  bash -c "cd '${hu}/badstatus' && '${gitsby}' -q status 2>&1"
	fAssertNotOut "[dg3km] and doesn't call the tree clean"  'working tree clean'  bash -c "cd '${hu}/badstatus' && '${gitsby}' -q status 2>&1"
	fAssertOut    "[dg3kn] repo connect with no commits and a failing git status goes on to the commit"  'git commit -m'  bash -c "cd '${hu}/badstatus' && '${gitsby}' -q repo connect '${hu}/badstatus.git' 2>&1"

	## diff.relative cut gitsby's git diff reads to the folder it ran from, so from sub/ a
	## conflicted autostash reapply outside it went unseen, and the markers were committed and
	## pushed at exit 0. An edit outside it was "Nothing to commit.", and so was one a textconv
	## driver showed no change for.
	local dr="${work}/$1-diffconfig"
	mkdir -p "${dr}"
	git init --quiet --bare -b main "${dr}/origin.git"
	git clone --quiet "${dr}/origin.git" "${dr}/mine" 2>/dev/null
	(
		cd "${dr}/mine" || exit 1
		mkdir sub && printf 'line1\nline2\nline3\n' > shared.txt && echo s > sub/s.txt
		git add --all && git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b drfeat && git push --quiet -u origin drfeat
	)
	git clone --quiet -b drfeat "${dr}/origin.git" "${dr}/theirs" 2>/dev/null
	( cd "${dr}/theirs" && printf 'line1\nTHEIRS\nline3\n' > shared.txt && git commit --quiet -am theirs && git push --quiet )
	git clone --quiet -b drfeat "${dr}/origin.git" "${dr}/outside" 2>/dev/null
	(
		cd "${dr}/mine" || exit 1
		git config diff.relative true
		printf 'line1\nMINE\nline3\n' > shared.txt && echo s2 > sub/s.txt
		cd sub || exit 1
		rc=0; "${gitsby}" -q sync 'dr' > "${dr}/sync.out" 2>&1 || rc=$?
		echo "${rc}" > "${dr}/sync.rc"
		cd "${dr}/outside" || exit 1
		git config diff.relative true
		git config diff.same.textconv 'echo same <' && echo 'shared.txt diff=same' > .git/info/attributes
		echo edited > shared.txt
	)
	fAssert     "[dfjwj] -q sync from sub/ with diff.relative refuses a conflicted autostash reapply outside it"  bash -c "[[ \"\$(cat '${dr}/sync.rc')\" == 1 ]]"
	fAssert     "[dfjwk] and names the file in its refusal"  grep -qx '    shared\.txt' "${dr}/sync.out"
	fAssert     "[dfjwm] and commits and pushes no conflict markers"  bash -c "cd '${dr}/mine' && ! git log -p | grep -q '<<<<<<<' && ! git -C '${dr}/origin.git' log -p drfeat | grep -q '<<<<<<<' && [[ -n \"\$(git diff --name-only --diff-filter=U)\" ]]"
	fAssert     "[dfjwn] pullcom from sub/ commits an edit outside it, which a textconv driver shows no change for"  bash -c "cd '${dr}/outside/sub' && '${gitsby}' -q pullcom 'dr out' && [[ -z \"\$(git status --porcelain)\" ]] && git log -1 --pretty=%s | grep -qx 'dr out'"

	## In a sparse checkout, 'git add --all' stages what is inside it and then exits 1 over a
	## file outside it, so the run stopped after the plan and the pull with the index half staged.
	local sp="${work}/$1-sparse"
	mkdir -p "${sp}"
	git init --quiet --bare -b main "${sp}/origin.git"
	git clone --quiet "${sp}/origin.git" "${sp}/work" 2>/dev/null
	(
		cd "${sp}/work" || exit 1
		mkdir in out && echo a > in/a.txt && echo o > out/o.txt
		git add in out && git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git checkout --quiet -b spfeat && git push --quiet -u origin spfeat
		git sparse-checkout set --cone in
		git config advice.updateSparsePath false
		echo n > in/new.txt && mkdir -p out && echo x > out/new.txt
	) >/dev/null 2>&1
	fAssertOut  "[dfhk8] -q sync with a file outside the sparse checkout refuses before the plan, naming it"  'File: out/new\.txt'  bash -c "cd '${sp}/work' && '${gitsby}' -q sync 'sp' 2>&1"
	fAssert     "[dfhk9] and stages, commits and pushes nothing"  bash -c "cd '${sp}/work' && rc=0 && out=\"\$('${gitsby}' -q sync 'sp' 2>&1)\" || rc=\$?; [[ \${rc} == 1 ]] && [[ \"\${out}\" != *'Going to do'* ]] && git diff --cached --quiet && [[ \"\$(git rev-list --count HEAD)\" == 1 && \"\$(git rev-list --count origin/spfeat)\" == 1 ]]"
	fAssert     "[dfhka] sync --staged with the file outside still commits what is staged"  bash -c "cd '${sp}/work' && git add in/new.txt && '${gitsby}' -q sync --staged 'sp' >/dev/null 2>&1 && git -C '${sp}/origin.git' ls-tree -r --name-only spfeat | grep -qx in/new\.txt && [[ -n \"\$(git status --porcelain --untracked-files=normal -- out)\" ]]"
	fAssert     "[dfhkb] br create off a protected branch carries the file along"  bash -c "cd '${sp}/work' && git checkout --quiet dev && '${gitsby}' -q br create spnew >/dev/null 2>&1 && [[ \"\$(git branch --show-current)\" == spnew && -f out/new.txt ]]"

	## A tracked file outside the sparse checkout, written back and edited, is one 'git add --all'
	## skips without a word, so the run said Done at exit 0 with the edit left out.
	git clone --quiet -b spfeat "${sp}/origin.git" "${sp}/edit" 2>/dev/null
	git clone --quiet -b spfeat "${sp}/origin.git" "${sp}/inside" 2>/dev/null
	(
		cd "${sp}/edit" || exit 1
		git sparse-checkout set --cone in
		mkdir -p out && echo changed > out/o.txt && echo b >> in/a.txt
		cd "${sp}/inside" || exit 1
		echo c > in/c.txt && git add in/c.txt && git commit --quiet -m c && git push --quiet
		git sparse-checkout set --cone in
		echo b >> in/a.txt && rm in/c.txt
	) >/dev/null 2>&1
	fAssertOut  "[dfhkj] -q sync with an edited tracked file outside the sparse checkout refuses before the plan, naming it"  'File: out/o\.txt'  bash -c "cd '${sp}/edit/in' && '${gitsby}' -q sync 'sp' 2>&1"
	fAssert     "[dfhkk] and commits and pushes nothing"  bash -c "cd '${sp}/edit' && rc=0 && out=\"\$('${gitsby}' -q sync 'sp' 2>&1)\" || rc=\$?; [[ \${rc} == 1 ]] && [[ \"\${out}\" != *'Going to do'* ]] && [[ \"\$(git diff --name-only | tr '\\n' ' ')\" == 'in/a.txt out/o.txt ' ]] && git diff --cached --quiet"
	fAssert     "[dfhkm] an edit and a delete inside the sparse checkout still go out"  bash -c "cd '${sp}/inside' && '${gitsby}' -q sync 'sp' >/dev/null 2>&1 && [[ -z \"\$(git status --porcelain)\" ]] && ! git -C '${sp}/origin.git' ls-tree -r --name-only spfeat | grep -qx in/c\.txt"

	## Every command whose commit stages the whole tree, as stagesTree lists them, refuses that
	## edit in a sparse checkout. Only sync was run, so dropping any other from the list went
	## unseen. Outside a sparse checkout none runs the dry run, which costs about what a status
	## does, or the config read ahead of it. Each case gets its own origin, since the plain run goes through and pushes.
	## pr create asks for a host CLI first, and the image has none, so it gets the fake gh.
	local spCase="" spMode="" spD="" spOut="" spWhere="" spPath="" spRc=0 spI=0
	local -a spArgs=() spRun=()
	for spCase in 'spfeat pullcom sp' 'spfeat sync sp' 'spfeat br merge' 'spfeat br switch dev' 'spfeat br create spcr' 'spfeat br hotfix sphf' 'spfeat pr create' 'dev release' 'none repo create someone/sp' 'none repo connect @empty'; do
		read -ra spArgs <<< "${spCase}"; spWhere="${spArgs[0]}"; spI=$((spI + 1))
		spPath="${PATH}"; [[ "${spArgs[1]}" == pr ]] && spPath="${ghp}"
		for spMode in sparse plain; do
			spD="${sp}/all/${spI}-${spMode}"; mkdir -p "${spD}"
			spRun=("${spArgs[@]:1}"); spRun=("${spRun[@]/#@empty/${spD}/empty.git}")
			(
				if [[ "${spWhere}" == none ]]; then
					git init --quiet --bare -b main "${spD}/empty.git"
					git init --quiet -b main "${spD}/w" && cd "${spD}/w" || exit 1
					mkdir in out && echo a > in/a.txt && echo o > out/o.txt && git add in out && git commit --quiet -m init
				else
					git clone --quiet --bare "${sp}/origin.git" "${spD}/origin.git" && git clone --quiet -b "${spWhere}" "${spD}/origin.git" "${spD}/w" && cd "${spD}/w" || exit 1
				fi
				[[ "${spMode}" == plain ]] || git sparse-checkout set --cone in
				mkdir -p out && echo changed > out/o.txt
			) >/dev/null 2>&1
			spRc=0; spOut="$(cd "${spD}/w" && PATH="${spPath}" GIT_TRACE="${spD}/trace" "${gitsby}" -q --no-fetch "${spRun[@]}" 2>&1)" || spRc=$?
			if [[ "${spMode}" == sparse ]]; then
				fAssert "[dfksp] -q ${spArgs[*]:1} in a sparse checkout refuses an edited file outside it before the plan, and stages nothing"  fSparseRefused "${spRc}" "${spOut}" "${spD}"
			else
				fAssert "[dfksq] -q ${spArgs[*]:1} outside a sparse checkout runs no dry run of git add, and reads no sparse setting"  fNoSparseReads "${spD}/trace"
			fi
		done
	done

	## A stopped am, range pick, revert or merge was finished under gitsby's message, or left
	## for its --continue to apply onto the branch gitsby switched to. src's first commit
	## clashes with feat's, so each '|| :' is a stop that is the point.
	local po="${work}/$1-pendingop" c=""
	mkdir -p "${po}"
	git init --quiet --bare -b main "${po}/origin.git"
	git clone --quiet "${po}/origin.git" "${po}/seed" 2>/dev/null
	(
		cd "${po}/seed" || exit 1
		echo base > f.txt && git add f.txt && git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git checkout --quiet -b src main && echo src > f.txt && git commit --quiet -am c1
		echo g > g.txt && git add g.txt && git commit --quiet -m c2 && git push --quiet -u origin src
		git checkout --quiet -b feat dev && echo feat > f.txt && git commit --quiet -am feat1 && git push --quiet -u origin feat
		git format-patch --quiet -o "${po}/p" main..src
	) >/dev/null 2>&1
	for c in picked pick am am3 merge revert rebase bisect; do
		git clone --quiet -b feat "${po}/origin.git" "${po}/${c}" 2>/dev/null
	done
	(
		cd "${po}/picked" || exit 1
		git cherry-pick origin/main..origin/src || :; echo x > f.txt; git add f.txt; git commit --quiet -m pick1
		cd "${po}/pick" || exit 1
		git cherry-pick origin/main..origin/src || :; echo x > f.txt; git add f.txt
		cd "${po}/am" || exit 1
		git am "${po}/p/0001-c1.patch" "${po}/p/0002-c2.patch" || :
		cd "${po}/am3" || exit 1
		git am -3 "${po}/p/0001-c1.patch" "${po}/p/0002-c2.patch" || :; echo x > f.txt; git add f.txt
		cd "${po}/merge" || exit 1
		git merge origin/src || :; echo x > f.txt; git add f.txt
		cd "${po}/revert" || exit 1
		git checkout --quiet -b rv origin/src && echo y > f.txt && git commit --quiet -am y
		git revert --no-edit origin/src~1 origin/src || :; echo x > f.txt; git add f.txt; git commit --quiet -m rv1
		cd "${po}/rebase" || exit 1
		git rebase origin/src || :
		cd "${po}/bisect" || exit 1
		git bisect start --no-checkout HEAD origin/main
	) >/dev/null 2>&1
	fAssertOut  "[dfh54] a range pick with pick 1 committed by hand refuses br switch, naming the pick"  "A 'git cherry-pick' is in progress here"  bash -c "cd '${po}/picked' && '${gitsby}' -q --no-fetch br switch dev 2>&1"
	fAssert     "[dfh55] and stays on its branch with the rest of the range still queued"  bash -c "cd '${po}/picked' && [[ \"\$(git branch --show-current)\" == feat && \"\$(git log -1 --pretty=%s)\" == pick1 ]] && test -d \"\$(git rev-parse --git-path sequencer)\""
	fAssertOut  "[dfh56] a stopped am refuses br switch, naming its --abort"  '^ +git am --abort$'  bash -c "cd '${po}/am' && '${gitsby}' -q --no-fetch br switch dev 2>&1"
	fAssert     "[dfh57] a resolved range pick refuses sync, and commits and pushes nothing"  bash -c "cd '${po}/pick' && ! '${gitsby}' -q sync >/dev/null 2>&1 && [[ \"\$(git log -1 --pretty=%s)\" == feat1 && \"\$(git rev-parse origin/feat)\" == \"\$(git rev-parse HEAD)\" ]] && git rev-parse -q --verify CHERRY_PICK_HEAD"
	fAssert     "[dfh58] a resolved am -3 refuses pullcom, and commits nothing"  bash -c "cd '${po}/am3' && ! '${gitsby}' -q --no-fetch pullcom wip >/dev/null 2>&1 && [[ \"\$(git log -1 --pretty=%s)\" == feat1 ]] && test -d \"\$(git rev-parse --git-path rebase-apply)\""
	fAssert     "[dfh59] a resolved merge refuses br merge, and leaves the merge and feat as they were"  bash -c "cd '${po}/merge' && ! '${gitsby}' -q --no-fetch br merge >/dev/null 2>&1 && [[ \"\$(git branch --show-current)\" == feat && \"\$(git log -1 --pretty=%s)\" == feat1 ]] && git rev-parse -q --verify MERGE_HEAD"
	fAssertOut  "[dfh5a] a range revert with revert 1 committed by hand refuses br switch, naming the revert"  "A 'git revert' is in progress here"  bash -c "cd '${po}/revert' && '${gitsby}' -q --no-fetch br switch dev 2>&1"
	fAssertOut  "[dfh5b] a stopped rebase is named as one, not as a detached HEAD"  "A 'git rebase' is in progress here"  bash -c "cd '${po}/rebase' && '${gitsby}' -q --no-fetch br switch dev 2>&1"
	fAssertOut  "[dfh5c] a bisect without checkout refuses pullcom, naming 'git bisect reset'"  '^ +git bisect reset$'  bash -c "cd '${po}/bisect' && '${gitsby}' -q --no-fetch pullcom wip 2>&1"
	fAssert     "[dfh5d] status still answers during a stopped range pick"  bash -c "cd '${po}/picked' && '${gitsby}' --no-fetch status"

	## repo connect and repo create commit the tree before they push, and finished a resolved
	## merge or am -3 under gitsby's message and published it. Clones of feat with origin
	## dropped, so each would publish to an empty remote, and one with origin kept for push mode.
	for c in cnmerge cnam3 crmerge cnpush; do
		git clone --quiet -b feat "${po}/origin.git" "${po}/${c}" 2>/dev/null
	done
	git init --quiet --bare -b main "${po}/cn.git"
	(
		for c in cnmerge cnam3 crmerge; do
			cd "${po}/${c}" || exit 1
			git branch --quiet src origin/src && git remote remove origin
		done
		cd "${po}/cnmerge" || exit 1
		git merge src || :; echo x > f.txt; git add f.txt
		cd "${po}/cnam3" || exit 1
		git am -3 "${po}/p/0001-c1.patch" "${po}/p/0002-c2.patch" || :; echo x > f.txt; git add f.txt
		cd "${po}/crmerge" || exit 1
		git merge src || :; echo x > f.txt; git add f.txt
		cd "${po}/cnpush" || exit 1
		git merge origin/src || :; echo x > f.txt; git add f.txt
	) >/dev/null 2>&1
	fAssertOut  "[dfjzh] a resolved merge with no origin refuses repo connect, naming the merge"  "A 'git merge' is in progress here"  bash -c "cd '${po}/cnmerge' && '${gitsby}' -q repo connect '${po}/cn.git' 2>&1"
	fAssert     "[dfjzj] and commits nothing, adds no origin and leaves the remote empty"  bash -c "cd '${po}/cnmerge' && [[ \"\$(git log -1 --pretty=%s)\" == feat1 && -z \"\$(git remote)\" && -z \"\$(git -C '${po}/cn.git' for-each-ref)\" ]] && git rev-parse -q --verify MERGE_HEAD"
	fAssert     "[dfjzk] a resolved am -3 refuses repo connect, naming its --abort, with patch 1 still pending"  bash -c "cd '${po}/cnam3' && out=\"\$('${gitsby}' -q repo connect '${po}/cn.git' 2>&1)\"; [[ \$? != 0 ]] && grep -qE '^ +git am --abort\$' <<< \"\${out}\" && [[ \"\$(git log -1 --pretty=%s)\" == feat1 && -z \"\$(git -C '${po}/cn.git' for-each-ref)\" ]] && test -d \"\$(git rev-parse --git-path rebase-apply)\""
	fAssert     "[dfjzm] a resolved merge refuses repo create before gh makes the repo"  bash -c "cd '${po}/crmerge' && out=\"\$(PATH='${ghp}' FAKE_GH_VIEW=notfound FAKE_GH_REMOTE='${po}/created.git' FAKE_GH_LOG='${po}/create.log' '${gitsby}' -q repo create me/proj 2>&1)\"; [[ \$? != 0 ]] && grep -qF \"A 'git merge' is in progress here\" <<< \"\${out}\" && [[ ! -e '${po}/created.git' && \"\$(git log -1 --pretty=%s)\" == feat1 ]] && git rev-parse -q --verify MERGE_HEAD"
	fAssert     "[dfjzn] with origin set, a resolved merge refuses repo connect, and origin's feat is kept"  bash -c "cd '${po}/cnpush' && ! '${gitsby}' -q repo connect >/dev/null 2>&1 && [[ \"\$(git -C '${po}/origin.git' rev-parse feat)\" == \"\$(git rev-parse HEAD)\" && \"\$(git log -1 --pretty=%s)\" == feat1 ]] && git rev-parse -q --verify MERGE_HEAD"

	## no-remote repo: everything still works locally
	local nr="${work}/$1-noremote"
	git init --quiet -b main "${nr}"
	( cd "${nr}" && echo a > a.txt && git add --all && git commit --quiet -m "initial" )
	fAssert "[dab70] sync with no remote"   bash -c "cd '${nr}' && '${gitsby}' -q sync 'msg'"
	fAssert "[dab71] br create with no remote"  bash -c "cd '${nr}' && '${gitsby}' -q br create nb && [[ \"\$(git branch --show-current)\" == nb ]]"
	( cd "${nr}" && echo b > b.txt )
	fAssert "[dab72] br land with no remote"   bash -c "cd '${nr}' && '${gitsby}' -q br land 'merge nb'"
	fAssert "[dab73] merged into main"        bash -c "cd '${nr}' && [[ \"\$(git branch --show-current)\" == main ]] && [[ -f b.txt ]]"

	## A default branch that is neither main nor master. Nothing may fall back to the literal
	## 'main' here: that branch doesn't exist, so it would be checked out, protected and merged
	## into as a name - after the WIP commit the wrong protected-branch answer already made.
	local tk="${work}/$1-trunk"
	git init --quiet -b trunk "${tk}"
	( cd "${tk}" && echo a > a.txt && git add --all && git commit --quiet -m init && echo wip >> a.txt )
	fAssertOut "[dafqm] status names the real default branch"  'Default branch: trunk'  bash -c "cd '${tk}' && '${gitsby}' -q status"
	fAssert    "[dafqn] br create works on a trunk-default repo"  bash -c "cd '${tk}' && '${gitsby}' -q br create tfeat && [[ \"\$(git branch --show-current)\" == tfeat ]]"
	fAssert    "[dafqp] and left no WIP commit on trunk"  bash -c "cd '${tk}' && [[ \"\$(git rev-list --count trunk)\" == 1 ]]"
	fAssert    "[dafqq] and carried the dirty work over"  bash -c "cd '${tk}' && grep -qx wip a.txt"
	fAssert    "[dafqr] update works there too"  bash -c "cd '${tk}' && '${gitsby}' -q update 'tw'"
	fAssert    "[dafqs] br land targets trunk, not a fabricated main"  bash -c "cd '${tk}' && '${gitsby}' -q br land 'landed' && [[ \"\$(git branch --show-current)\" == trunk ]] && ! git show-ref --verify --quiet refs/heads/main"

	## Same shape, but nothing conventional to go on and no origin/HEAD to ask: refuse rather
	## than guess, and refuse before anything is committed.
	local tu="${work}/$1-trunkambig"
	git init --quiet -b mainline "${tu}"
	( cd "${tu}" && echo a > a.txt && git add --all && git commit --quiet -m init && git branch other && echo wip >> a.txt )
	fAssertFail "[dafqt] br create refuses when the default branch can't be told"  bash -c "cd '${tu}' && '${gitsby}' -q br create x"
	fAssertOut  "[dafqv] and says so"  "Can't tell this repo's default branch"     bash -c "cd '${tu}' && '${gitsby}' -q br create x 2>&1"
	fAssert     "[dafqw] and committed nothing"  bash -c "cd '${tu}' && [[ \"\$(git rev-list --count mainline)\" == 1 ]]"
	## status is the command you run to find out what is wrong, so it must still work - and must
	## not print a name it couldn't resolve.
	fAssertOut  "[dafqx] status still runs and admits it doesn't know, and why"  'Default branch: \(unknown - no origin/HEAD, no main, master, or trunk, and more than one local branch\)'  bash -c "cd '${tu}' && '${gitsby}' -q status"
	fAssert     "[damxt] br list still runs there too"  bash -c "cd '${tu}' && '${gitsby}' -q br list >/dev/null 2>&1"
	fAssertOut  "[damxv] and lists the branches with the same admission"  'Default branch: \(unknown - no origin/HEAD'  bash -c "cd '${tu}' && '${gitsby}' -q br list"
	fAssertOut  "[damxw] including the ambiguous ones"  '(^|[ /])other'  bash -c "cd '${tu}' && '${gitsby}' -q br list"

	## Folder accounts: one config file and 2 trees, a fake HOME, and a stub gh with a token for
	## one account. A "must NOT say" check passes on a build with no accounts, so each is paired
	## with a message check.
	local ac="${work}/$1-acct"
	mkdir -p "${ac}/home/${confRel}" "${ac}/bin" "${ac}/trees/work" "${ac}/trees/home"
	fStub "${ac}/bin/gh" <<-'EOF'
		#!/usr/bin/env bash
		[[ -n "${FAKE_GH_LOG:-}" ]] && echo "$*" >> "${FAKE_GH_LOG}"
		case "$1 $2" in
			"auth token") [[ "${3:-}" == "--user" && "${4:-}" == "workacct" ]] && { echo "gho_faketoken"; exit 0; }; exit 1 ;;
			"api user")   [[ -n "${FAKE_GH_PROMPT_LOG:-}" ]] && echo "${GH_PROMPT_DISABLED-UNSET}" >> "${FAKE_GH_PROMPT_LOG}"
			              echo "${FAKE_GH_ACTIVE:-otheracct}"; exit 0 ;;
			"config get") [[ " $* " == *" user "* ]] && { echo "${FAKE_GH_ACTIVE:-otheracct}"; exit 0; } ;;
		esac
		exit 1
	EOF
	## The rules are written the way a user here would, since '/tmp' on Windows is this shell's
	## mount and only the bash build could resolve it.
	local acCanon="${ac}"
	((isWindows)) && acCanon="$( cd "${ac}" && pwd -W )"
	cat > "${ac}/home/${confRel}/config.shcl" <<-EOF
		# folder accounts
		account.work.path      = ${acCanon}/trees/work
		account.work.ghAccount = workacct
		account.work.name      = Work Person
		account.work.email     = work@example.com
		account.home.path      = ${acCanon}/trees/home
		account.home.ghAccount = homeacct
		account.work.notAKey   = ignored
	EOF
	local acWork="${ac}/trees/work/proj"; local acHome="${ac}/trees/home/proj"
	local acAway="${ac}/trees/away/proj"
	local acRepo=""
	for acRepo in "${acWork}" "${acHome}" "${acAway}"; do
		git init --quiet -b main "${acRepo}"
		( cd "${acRepo}" && echo a > a.txt && git add --all && git commit --quiet -m init )
	done
	## Fake HOME and stub gh first, and GIT_CONFIG_GLOBAL a real file, since 'account apply'
	## writes it. PATH is expanded here, since the quotes would stop it in 'bash -c'.
	## acNoDiscovery, since discovery through HOME is under test.
	local acEnv="${acNoDiscovery} HOME='${ac}/home' GIT_CONFIG_GLOBAL='${ac}/home/.gitconfig' PATH='${ac}/bin:${PATH}'"
	## The two identity checks below need one more thing: this file exports GIT_AUTHOR_NAME/EMAIL
	## for hermeticity, and 'git var GIT_AUTHOR_IDENT' - what the Author line reads - takes those
	## over any config, whether it came from the account or from the repo. Left in place they pin
	## the answer to test <test@test> and neither check can ever see what it is asking about.
	local acEnvIdent="-u GIT_AUTHOR_NAME -u GIT_AUTHOR_EMAIL ${acEnv}"
	: > "${ac}/home/.gitconfig"
	fAssertOut "[db008] the account comes from the folder"        "Account \.+: workacct"       bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch status"
	## "account 'work'" was a bare repeat of the name on the line above it, so the one question a
	## first-time reader asks - what IS that string, and where did gitsby get it - had no answer
	## anywhere on screen. Say what kind of thing it is, and which of the several possible sources
	## produced it.
	fAssertOut "[dbhfs] and says what that name is"               "From: An account block named 'work'"  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch status"
	## Flattened first: the sentence wraps at a fixed column, so the clause under test straddles two
	## physical lines and no plain grep can see it whole.
	fAssertOut "[db009] and which rule chose it"                  'because its folder rule covers this directory' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch status | sed 's/^ *: *//' | tr '\\n' ' ' | tr -s ' '"
	## The account's source names the file, in full and never as '~', since the folder rules under
	## it print in full.
	fAssertOut "[dbhcb] and names the file that rule is written in"  "File: ${ac//./\\.}/home/${confRe}/config\\.shcl" \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch status"
	fAssertOut "[db00a] a sibling tree resolves to the other one" "Account \.+: homeacct"       bash -c "cd '${acHome}' && env ${acEnv} '${gitsby}' -q -NoFetch status"
	fAssertNotOut "[db00b] and not to the first"                  "workacct"                    bash -c "cd '${acHome}' && env ${acEnv} '${gitsby}' -q -NoFetch status"
	fAssertNotOut "[db00c] a folder no rule covers gets no account line"  "Account \.+:"        bash -c "cd '${acAway}' && env ${acEnv} '${gitsby}' -q -NoFetch status"
	fAssertOut "[db00d] the commit identity comes from the account too"  'Work Person <work@example\.com>'  bash -c "cd '${acWork}' && env ${acEnvIdent} '${gitsby}' -q -NoFetch status"
	## Off since 2026-11-07: a v2.1.0 flat file is converted on first read, so the key is named the way the converted file spells it.
	# fAssertOut "[db00e] a key nothing reads is reported, not ignored"    'account\.work\.notakey'           bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch status"
	fAssertOut "[df05t] a key nothing reads is reported, not ignored"    'account\[work\]\.notakey'        bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch status"
	## Holding the token is what lets git authenticate over https with no ssh key at all. Only the
	## work account has one in the stub, so only it says so.
	fAssertOut    "[db00f] the held token is what enables https auth"  'git over https'  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch status"
	fAssertNotOut "[db00g] and an account with no token claims nothing" 'git over https' bash -c "cd '${acHome}' && env ${acEnv} '${gitsby}' -q -NoFetch status"
	## Only the identity block reads who gh is logged in as. The token lookup still has to happen,
	## or the account is not applied at all. gh's config answers it with no round trip; the API is
	## asked only where a token in the environment outranks that login.
	: > "${ac}/probe-status.log"; : > "${ac}/probe-br.log"; : > "${ac}/probe-raw.log"
	fAssert "[dd5e6] status asks gh who is logged in, for the identity block" \
		bash -c "cd '${acWork}' && env ${acEnv} FAKE_GH_LOG='${ac}/probe-status.log' '${gitsby}' -q -NoFetch status >/dev/null && grep -q '^config get -h github.com user' '${ac}/probe-status.log' && ! grep -q '^api user' '${ac}/probe-status.log'"
	fAssert "[dd5e7] a command that prints no identity block does not" \
		bash -c "cd '${acWork}' && env ${acEnv} FAKE_GH_LOG='${ac}/probe-br.log' '${gitsby}' -q -NoFetch br list >/dev/null && grep -q '^auth token' '${ac}/probe-br.log' && ! grep -qE '^(api user|config get -h [^ ]+ user)' '${ac}/probe-br.log'"
	fAssert "[dd5e8] and neither does raw" \
		bash -c "cd '${acWork}' && env ${acEnv} FAKE_GH_LOG='${ac}/probe-raw.log' '${gitsby}' -q raw git status >/dev/null && grep -q '^auth token' '${ac}/probe-raw.log' && ! grep -qE '^(api user|config get -h [^ ]+ user)' '${ac}/probe-raw.log'"
	## gh can stop and ask to log in, and nobody is there to answer a probe. A token already in the
	## environment is what still sends the login question to the API.
	: > "${ac}/prompt.log"
	fAssert "[dd5e9] the gh login probe turns gh's prompts off" \
		bash -c "cd '${acWork}' && env -u GH_PROMPT_DISABLED ${acEnv} GH_TOKEN=gho_inherited FAKE_GH_PROMPT_LOG='${ac}/prompt.log' '${gitsby}' -q -NoFetch status >/dev/null && grep -q . '${ac}/prompt.log' && ! grep -qvx 1 '${ac}/prompt.log'"
	## A value typed for one repo specifically outranks a rule about a whole tree. A regression
	## guard, not a discriminating check: code with no accounts at all reads the same repo-local
	## value and passes it too. What it is here to catch is a future account that overrides one.
	( cd "${acWork}" && git config user.email repo@example.com && git config user.name 'Repo Local' )
	fAssertOut "[db00h] a repo-local identity still wins"  'Repo Local <repo@example\.com>'  bash -c "cd '${acWork}' && env ${acEnvIdent} '${gitsby}' -q -NoFetch status"
	( cd "${acWork}" && git config --unset user.email && git config --unset user.name )
	## Half of one is still a value typed for this repo. These entries reach git the way '-c' does,
	## which outranks the local config, so asking about user.email alone let the account's name
	## replace one the repo had pinned - the exact override the check above exists to forbid.
	( cd "${acWork}" && git config user.name 'Repo Local' )
	fAssertOut "[dbfwy] a repo-local name survives an account that names both"  'Repo Local <work@example\.com>' \
		bash -c "cd '${acWork}' && env ${acEnvIdent} '${gitsby}' -q -NoFetch status"
	( cd "${acWork}" && git config --unset user.name && git config user.email repo@example.com )
	fAssertOut "[dbfwz] and a repo-local email does the same"  'Work Person <repo@example\.com>' \
		bash -c "cd '${acWork}' && env ${acEnvIdent} '${gitsby}' -q -NoFetch status"
	( cd "${acWork}" && git config --unset user.email )
	## Where the file lives is per-platform now, so which candidate wins is worth pinning. Two more
	## config files, both claiming the same work tree under different account names, so whichever
	## one was read says so on the Account line. The Linux order is all a Linux run can check; the
	## Windows and macOS orders are pinned by TestConfigCandidatesFor in the Go tests.
	mkdir -p "${ac}/xdg/gitsby" "${ac}/appdata/gitsby"
	cat > "${ac}/xdg/gitsby/config.shcl" <<-EOF
		account.xdgacct.path      = ${acCanon}/trees/work
		account.xdgacct.ghAccount = xdgacct
	EOF
	cat > "${ac}/appdata/gitsby/config.shcl" <<-EOF
		account.appdata.path      = ${acCanon}/trees/work
		account.appdata.ghAccount = appdataacct
	EOF
	if ((isMac)); then
		fAssertOut "[ddc2k] on macOS, XDG_CONFIG_HOME is not a config location at all"  'Account \.+: workacct' \
			bash -c "cd '${acWork}' && env ${acEnv} XDG_CONFIG_HOME='${ac}/xdg' '${gitsby}' -q -NoFetch status"
	else
		fAssertOut "[dbjjh] XDG_CONFIG_HOME is the config location here, ahead of ~/.config"  'Account \.+: xdgacct' \
			bash -c "cd '${acWork}' && env ${acEnv} XDG_CONFIG_HOME='${ac}/xdg' '${gitsby}' -q -NoFetch status"
		fAssertOut "[dbjjj] and with none set, ~/.config is still found"  'Account \.+: workacct' \
			bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch status"
	fi
	## APPDATA only on Windows, XDG_CONFIG_HOME only off it. Asked with a home that has no config,
	## so the answer is APPDATA's file or nothing.
	mkdir -p "${ac}/nohome"
	: > "${ac}/nohome/.gitconfig"
	local acAppdataEnv="${acNoDiscovery} HOME='${ac}/nohome' GIT_CONFIG_GLOBAL='${ac}/nohome/.gitconfig'"
	acAppdataEnv+=" PATH='${ac}/bin:${PATH}' APPDATA='${ac}/appdata'"
	if ((isWindows)); then
		fAssertOut "[dbjjk] on Windows, %APPDATA% is where the file lives"  'Account \.+: appdataacct' \
			bash -c "cd '${acWork}' && env ${acAppdataEnv} '${gitsby}' -q -NoFetch status"
	else
		fAssertNotOut "[dbjjm] off Windows, APPDATA is not a config location at all"  'appdataacct' \
			bash -c "cd '${acWork}' && env ${acAppdataEnv} '${gitsby}' -q -NoFetch status"
	fi
	## A rule written through a symlink - a synced folder, a stable name pointing at a dated one,
	## a home that is itself a link. git answers with the tree's real path, so a rule spelled the
	## way it was typed was compared against the resolved one and matched nothing. Nor did anything
	## say so: the folder exists, so 'account list' printed it without its "can never match" note.
	if ln -s "${ac}/trees/work" "${ac}/linked" 2>/dev/null; then
		local acLinkCanon="${ac}/linked"
		((isWindows)) && acLinkCanon="$( cd "${ac}/linked" && pwd -W )"
		cat > "${ac}/home/${confRel}/linked.shcl" <<-EOF
			account.linked.path      = ${acLinkCanon}/proj
			account.linked.ghAccount = linkedacct
		EOF
		fAssertOut "[dbfx0] a folder rule spelled through a symlink still claims the folder"  'Account \.+: linkedacct' \
			bash -c "cd '${acWork}' && env ${acEnv} GITSBY_CONFIG='${ac}/home/${confRel}/linked.shcl' '${gitsby}' -q -NoFetch status"
		fAssertOut "[dbfx1] and 'account list' marks it as the one in force"  '^-> linked' \
			bash -c "cd '${acWork}' && env ${acEnv} GITSBY_CONFIG='${ac}/home/${confRel}/linked.shcl' '${gitsby}' account list"
	else
		fSkipBlock "folder rules through a symlink (no symlinks here)"
	fi
	## Overrides, both directions.
	fAssertOut "[db00j] GITSBY_ACCOUNT overrides the folder"  '^Account .*homeacct'  bash -c "cd '${acWork}' && env ${acEnv} GITSBY_ACCOUNT=home '${gitsby}' -q -NoFetch status"
	## A bare login is a documented spelling of GITSBY_ACCOUNT, and 'raw' already reports one on
	## stderr. The identity line asked instead whether some CONFIGURED value had been used, so a
	## bare login named no account, set no key, and printed nothing at all - silence from the one
	## command whose job is to say who a push will go out as.
	fAssertOut "[db5wf] a bare login still gets an identity line"  '^Account .*barelogin' \
		bash -c "cd '${acAway}' && env ${acEnv} GITSBY_ACCOUNT=barelogin '${gitsby}' -q -NoFetch status"
	## An account the file defines with no GitHub login, only an identity and an ssh key. Through
	## GITSBY_ACCOUNT it must apply as the folder rule does, not read as a bare login.
	cat > "${ac}/keysonly.shcl" <<-EOF
		account.keysonly.name  = Keys Only
		account.keysonly.email = keys@example.com
	EOF
	fAssertOut "[dbg1y] an account with no GitHub login still applies when named"  'Keys Only <keys@example\.com>' \
		bash -c "cd '${acAway}' && env ${acEnvIdent} GITSBY_ACCOUNT=keysonly '${gitsby}' -q -NoFetch --config '${ac}/keysonly.shcl' status"
	fAssertNotOut "[dbg1z] and its own name is not reported as a GitHub login"  'Account \.+: keysonly' \
		bash -c "cd '${acAway}' && env ${acEnv} GITSBY_ACCOUNT=keysonly '${gitsby}' -q -NoFetch --config '${ac}/keysonly.shcl' status"
	## The repo's own gitsby.ghAccount says who, not that the rest of the folder's account is off.
	## An account naming no login disagrees with nothing, so its identity still applies.
	cat > "${ac}/nologin.shcl" <<-EOF
		account.nl.path  = ${acCanon}/trees/work
		account.nl.name  = No Login
		account.nl.email = nologin@example.com
	EOF
	( cd "${acWork}" && git config gitsby.ghAccount somelogin )
	fAssertOut "[dd5ea] a repo-local login keeps the identity of a folder account that names none"  'No Login <nologin@example\.com>' \
		bash -c "cd '${acWork}' && env ${acEnvIdent} '${gitsby}' -q -NoFetch --config '${ac}/nologin.shcl' status"
	( cd "${acWork}" && git config --unset gitsby.ghAccount )
	## A byte-order mark is what a Windows editor writes by default. It ends up on the first key in
	## the file, which then reads as one nothing understands - and the line reporting those printed
	## the mark along with it, so the only diagnostic named a key that looks exactly right.
	printf '\xef\xbb\xbf' > "${ac}/bom.shcl"
	cat >> "${ac}/bom.shcl" <<-EOF
		account.bom.path      = ${acCanon}/trees/work
		account.bom.ghAccount = bomacct
	EOF
	fAssertOut    "[dbg20] a byte-order mark doesn't eat the config's first key"  'bomacct' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/bom.shcl' status"
	fAssertNotOut "[dbg21] nor get that key reported as one it couldn't read"  'account\.bom\.path' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/bom.shcl' status"
	## ...but only for an account ASKED for. The owner of the remote is a guess about a repo, and a
	## single-account machine must never learn the feature exists.
	( cd "${acAway}" && git remote add origin https://github.com/someone/repo.git )
	fAssertNotOut "[db5wg] the remote's owner alone prints no identity line"  'Account \.'  \
		bash -c "cd '${acAway}' && env ${acEnv} '${gitsby}' -q -NoFetch status"
	( cd "${acAway}" && git remote remove origin )
	## Which folder decides, for the one command whose folder is not the one you are standing in. A
	## clone goes somewhere else, and it is the rules for THERE that pick the account; reading the
	## current directory's answered for whatever repo you happened to be sitting inside.
	git init --quiet --bare -b main "${ac}/src.git"
	( cd "${acWork}" && git push --quiet "${ac}/src.git" HEAD:refs/heads/main )
	fAssertOut    "[dbfja] a clone takes the account of the folder it goes into"  "Account \.+: workacct" \
		bash -c "cd '${acHome}' && env ${acEnv} '${gitsby}' -q repo clone '${ac}/src.git' '${ac}/trees/work/c1'"
	fAssertNotOut "[dbfjb] and not the one it was launched from"  'homeacct' \
		bash -c "cd '${acHome}' && env ${acEnv} '${gitsby}' -q repo clone '${ac}/src.git' '${ac}/trees/work/c2'"
	fAssertOut    "[dbfjc] the other direction the same way"  "Account \.+: homeacct" \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q repo clone '${ac}/src.git' '${ac}/trees/home/c3'"
	## Climbing out of one tree into another is the case a rule sees wrong if the '..' survives.
	fAssertOut    "[dbfjd] a relative destination is resolved before the rules see it"  "Account \.+: homeacct" \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q repo clone '${ac}/src.git' ../../home/c4"
	## 'gitsby.ghAccount' answers for the repo it is set in. A clone's destination has no config of
	## its own yet, and an includeIf keyed on gitdir cannot be asked about a repo that does not exist
	## - so the value belonging to whatever repo we are standing in must not follow the clone out of it.
	( cd "${acAway}" && git config gitsby.ghAccount awayacct )
	fAssertNotOut "[dbfje] a repo-local account does not follow a clone out of its folder"  'Account \.' \
		bash -c "cd '${acAway}' && env ${acEnv} '${gitsby}' -q repo clone '${ac}/src.git' '${ac}/trees/away/c5'"
	fAssertOut    "[dbfjf] and the destination's rule answers in its place"  "Account \.+: workacct" \
		bash -c "cd '${acAway}' && env ${acEnv} '${gitsby}' -q repo clone '${ac}/src.git' '${ac}/trees/work/c6'"
	( cd "${acAway}" && git config --unset gitsby.ghAccount )
	cat > "${ac}/alt.shcl" <<-EOF
		account.alt.path      = ${acCanon}/trees/work
		account.alt.ghAccount = altacct
	EOF
	fAssertOut "[db00k] --config reads somewhere else"  'altacct'  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/alt.shcl' status"
	## The name is matched the way the file was stored - the loader lowercases the whole key, so
	## the lookup has to as well. Bash lowercased only half of it, so an account typed in another
	## case simply missed, silently, and the run went out as gh's own identity.
	fAssertOut "[db5y4] an account name matches whatever case you type"  'altacct' \
		bash -c "cd '${acWork}' && env ${acEnv} GITSBY_ACCOUNT=ALT '${gitsby}' -q -NoFetch --config '${ac}/alt.shcl' status"
	## A folder rule has to resolve to the same tree in either build, however spelled, but only in
	## spellings both can use; '/tmp/...' isn't one, and 'account' marks it. parity.bash covers
	## drive letters. 'pathContains' is a run of whole folder names, so 'jim-collier' never
	## matches 'jim-collier-old'.
	local acRoot=""
	for acRoot in mA mB; do
		mkdir -p "${ac}/${acRoot}/github.com/alice/proj"
		git init --quiet -b main "${ac}/${acRoot}/github.com/alice/proj"
	done
	mkdir -p "${ac}/mA/github.com/alice-old/proj"
	git init --quiet -b main "${ac}/mA/github.com/alice-old/proj"
	cat > "${ac}/seg.shcl" <<-EOF
		account.seg.pathContains = github.com/alice
		account.seg.ghAccount    = segacct
	EOF
	for acRoot in mA mB; do
		fAssertOut "[db62w] pathContains matches under root ${acRoot}"  'segacct' \
			bash -c "cd '${ac}/${acRoot}/github.com/alice/proj' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/seg.shcl' status"
	done
	fAssertNotOut "[db62x] and matches whole folder names only"  'segacct' \
		bash -c "cd '${ac}/mA/github.com/alice-old/proj' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/seg.shcl' status"
	## Precedence: naming this machine's own tree is the more specific claim, so an absolute 'path'
	## beats a 'pathContains'; among pathContains rules, more folder names beats fewer.
	cat > "${ac}/segprec.shcl" <<-EOF
		account.broad.pathContains  = alice
		account.broad.ghAccount     = broadacct
		account.narrow.pathContains = github.com/alice
		account.narrow.ghAccount    = narrowacct
	EOF
	fAssertOut "[db62y] more folder names is the more specific rule"  'narrowacct' \
		bash -c "cd '${ac}/mA/github.com/alice/proj' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/segprec.shcl' status"
	## Off since 2026-11-07: a v2.1.0 flat file is converted on first read, so the file is SHCL by now, and a flat line added to it reads as neither.
	# cat >> "${ac}/segprec.shcl" <<-EOF
	# 	account.exact.path      = ${acCanon}/mA/github.com/alice
	# 	account.exact.ghAccount = exactacct
	# EOF
	cat >> "${ac}/segprec.shcl" <<-EOF
		account.exact.path: ${acCanon}/mA/github.com/alice
		account.exact.ghaccount: exactacct
	EOF
	fAssertOut "[db62z] an absolute path beats a pathContains"  'exactacct' \
		bash -c "cd '${ac}/mA/github.com/alice/proj' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/segprec.shcl' status"
	## 'account apply' hands the same rule to git, which globs gitdir natively - so plain git agrees
	## under either root, which is the whole point of a config file you can sync.
	mkdir -p "${ac}/seghome"
	local acSegEnv="${acNoDiscovery} HOME='${ac}/seghome' GIT_CONFIG_GLOBAL='${ac}/seghome/.gitconfig' PATH='${ac}/bin:${PATH}'"
	cat > "${ac}/segapply.shcl" <<-EOF
		account.seg.pathContains = github.com/alice
		account.seg.ghAccount    = segacct
		account.seg.email        = alice@example.com
	EOF
	fAssert "[db630] account apply writes a gitdir glob for pathContains" \
		bash -c "cd '${ac}/mA/github.com/alice/proj' && env ${acSegEnv} '${gitsby}' -q -NoFetch --config '${ac}/segapply.shcl' account apply >/dev/null"
	for acRoot in mA mB; do
		fAssertOut "[db631] and plain git agrees under root ${acRoot}"  'alice@example\.com' \
			bash -c "cd '${ac}/${acRoot}/github.com/alice/proj' && env ${acSegEnv} git config user.email"
	done
	cat > "${ac}/spell.shcl" <<-EOF
		account.s.path      = ${acCanon}/trees/work/proj
		account.s.ghAccount = spellacct
	EOF
	fAssertOut "[db60b] a folder rule resolves in the canonical spelling"  'spellacct' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/spell.shcl' status"
	## The identity block used to name the account it RESOLVED, whether or not anything could act as
	## it. With no token found, gh goes on using its own account - so the one command whose job is
	## answering "who does this go out as" gave the wrong name. The stub gh has no token for this
	## one, so it is the not-applied case.
	cat > "${ac}/notoken.shcl" <<-EOF
		account.nt.path      = ${acCanon}/trees/work
		account.nt.ghAccount = notokenacct
	EOF
	fAssertOut "[db60c] an account with no token says it was not applied"  'no access token used' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/notoken.shcl' status"
	## These fixtures push to a local bare repo, so there is no host to name - and hostName() stands
	## in the word "origin" for one, which on this line reads as a host actually called origin.
	fAssertNotOut "[dbhft] and does not invent a host to blame"  'used for origin' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/notoken.shcl' status"
	fAssertNotOut "[db60d] and an account that WAS applied says no such thing"  'Why:' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch status"
	## A directory is readable, so it got past the check, loaded nothing, and exited 0 - after the
	## shell had printed its own complaint about reading a directory. Silently no accounts is the
	## answer that acts as the wrong identity.
	fAssertFail "[db5y5] --config naming a directory is refused"  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}' status"
	fAssertOut  "[db5y6] and says it isn't a file"  "isn't a file"  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}' status 2>&1"
	## 'account apply' writes one fragment per account into a directory beside the config file.
	## Blocked, that showed up as a raw shell or .NET error - a different one in each build - part
	## way through the run, which reads as a crash rather than as something to act on.
	mkdir -p "${ac}/blocked"
	cat > "${ac}/blocked/config.shcl" <<-EOF
		account.b.path      = ${acCanon}/trees/work
		account.b.ghAccount = bacct
	EOF
	: > "${ac}/blocked/accounts"
	## git takes the last include that matches and gitsby the longest folder, so 'outer' is
	## declared second on purpose. A real repo, since 'includeIf.gitdir' matches on where the .git
	## is.
	mkdir -p "${ac}/nesthome"
	git init --quiet -b main "${ac}/trees/work/nested"
	cat > "${ac}/nested.shcl" <<-EOF
		account.inner.path      = ${acCanon}/trees/work/nested
		account.inner.ghAccount = inneracct
		account.inner.email     = inner@example.com

		account.outer.path      = ${acCanon}/trees/work
		account.outer.ghAccount = outeracct
		account.outer.email     = outer@example.com
	EOF
	local acNestEnv="${acNoDiscovery} HOME='${ac}/nesthome' GIT_CONFIG_GLOBAL='${ac}/nesthome/.gitconfig' PATH='${ac}/bin:${PATH}'"
	fAssert "[db5y7] apply writes a nested rule after the tree that contains it" \
		bash -c "cd '${ac}/trees/work/nested' && env ${acNestEnv} '${gitsby}' -q -NoFetch --config '${ac}/nested.shcl' account apply >/dev/null"
	fAssertOut "[db5y8] and plain git then agrees with gitsby about the nested folder"  'inner@example\.com' \
		bash -c "cd '${ac}/trees/work/nested' && env ${acNestEnv} git config user.email"
	fAssertFail "[db5y9] account apply refuses a blocked include directory"  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/blocked/config.shcl' account apply"
	fAssertOut  "[db5ya] and names it rather than dumping an OS error"  "isn't a folder is where the account fragments go" \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/blocked/config.shcl' account apply 2>&1"
	## A config named with no folder put the fragments under the file itself, 'rel.shcl/accounts', and
	## apply refused. A relative include would be wrong anyway: git reads one from its own config's folder.
	mkdir -p "${ac}/rel" "${ac}/relhome"
	cat > "${ac}/rel/rel.shcl" <<-EOF
		account.rel.path      = ${acCanon}/trees/work
		account.rel.ghAccount = relacct
	EOF
	local acRelEnv="${acNoDiscovery} HOME='${ac}/relhome' GIT_CONFIG_GLOBAL='${ac}/relhome/.gitconfig' PATH='${ac}/bin:${PATH}'"
	fAssert "[dcnmt] account apply takes a --config named from the folder it runs in" \
		bash -c "cd '${ac}/rel' && env ${acRelEnv} '${gitsby}' -q -NoFetch --config rel.shcl account apply >/dev/null"
	fAssert "[dcnmv] and writes the fragments beside it, included by absolute path" \
		bash -c "[[ -f '${ac}/rel/accounts/github.com_relacct.gitconfig' ]] && env ${acRelEnv} git config --global --get-regexp '^includeif\.' | grep -qE ' /.+/rel/accounts/github\.com_relacct\.gitconfig$'"
	## '~', '${HOME}' and '%USERPROFILE%' are one folder on every platform, so a file synced from a
	## Windows box applies here too. git knows none of them, so apply hands it the folder itself, and
	## the ssh command gets the '~' its shell expands.
	mkdir -p "${ac}/varhome/trees"
	git init --quiet -b main "${ac}/varhome/trees/varproj"
	git init --quiet -b main "${ac}/varhome/trees/pctproj"
	cat > "${ac}/varhome/vars.shcl" <<-'EOF'
		account.dollar.path      = ${HOME}/trees/varproj
		account.dollar.ghAccount = dollaracct
		account.dollar.sshKey    = ${HOME}\.ssh\id_var
		account.pct.path         = %USERPROFILE%\trees\pctproj
		account.pct.ghAccount    = pctacct
	EOF
	local acVarEnv="${acNoDiscovery} HOME='${ac}/varhome' GIT_CONFIG_GLOBAL='${ac}/varhome/.gitconfig' PATH='${ac}/bin:${PATH}'"
	: > "${ac}/varhome/.gitconfig"
	fAssertOut "[dcq9q] a '\${HOME}' folder rule claims its folder"  "Account \.+: dollaracct" \
		bash -c "cd '${ac}/varhome/trees/varproj' && env ${acVarEnv} '${gitsby}' -q -NoFetch --config '${ac}/varhome/vars.shcl' status"
	fAssertOut "[dcq9r] and a '%USERPROFILE%' one with backslashes"  "Account \.+: pctacct" \
		bash -c "cd '${ac}/varhome/trees/pctproj' && env ${acVarEnv} '${gitsby}' -q -NoFetch --config '${ac}/varhome/vars.shcl' status"
	fAssertOut "[dcq9s] and account list prints each rule as the file writes it"  'folder \.\.: %USERPROFILE%\\trees\\pctproj' \
		bash -c "cd '${ac}/varhome' && env ${acVarEnv} '${gitsby}' -q -NoFetch --config '${ac}/varhome/vars.shcl' account list"
	fAssert "[dcq9t] account apply takes both" \
		bash -c "cd '${ac}/varhome/trees/varproj' && env ${acVarEnv} '${gitsby}' -q -NoFetch --config '${ac}/varhome/vars.shcl' account apply >/dev/null"
	fAssertOut "[dcq9v] and gives git the folder, not the variable"  "gitdir/i:${ac//./\\.}/varhome/trees/pctproj/\\.path" \
		bash -c "env ${acVarEnv} git config --global --get-regexp '^includeif\.'"
	fAssertOut "[dcq9w] and gives the ssh command a key its shell expands"  '^ssh -i ~/\.ssh/id_var -o IdentitiesOnly=yes$' \
		bash -c "cd '${ac}/varhome/trees/varproj' && env ${acVarEnv} git config core.sshCommand"
	## A trailing '# ...' is a comment, not part of the value. Ahead of 'account apply', since
	## that writes gitsby.ghAccount into the repo, which outranks any folder rule.
	cat > "${ac}/trailing.shcl" <<-EOF
		account.cmt.path      = ${acCanon}/trees/work   # the tree this one owns
		account.cmt.ghAccount = cmtacct                 # who to act as
	EOF
	fAssertOut "[db5wh] a trailing comment is not part of the value"  "Account \.+: cmtacct" \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/trailing.shcl' status"
	## A '#' that was quoted is a literal, and trailing space inside the quotes is kept.
	cat > "${ac}/quoted.shcl" <<-EOF
		account.q.path      = ${acCanon}/trees/work
		account.q.ghAccount = "a#b"                     # quoted, so the hash is part of it
	EOF
	fAssertOut "[db5wj] a quoted hash stays in the value"  "Account \.+: a#b" \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/quoted.shcl' status"
	## The current layout: one block per account. Read in every shape a hand-written file takes - a
	## block, the dotted spelling of the old lines, a folder list, a key in camel case - and what it
	## can't read is named by the path that reaches it, so the reader can find the line.
	## Spaces for the nesting: '<<-' strips every leading tab, structure included.
	cat > "${ac}/hier.shcl" <<-EOF
		# blocks
		protocol: https
		account: hw
		    path: [${acCanon}/trees/work, ${acCanon}/trees/away]
		    ghAccount: hieracct
		    nonsense: 1
		account.hh.path: ${acCanon}/trees/home
		account.hh.ghaccount: dottedacct
	EOF
	fAssertOut "[dbsrd] a block-layout config resolves the folder's account"  "Account \.+: hieracct" \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/hier.shcl' status"
	fAssertOut "[dbsre] and the second folder in the same list"  "Account \.+: hieracct" \
		bash -c "cd '${acAway}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/hier.shcl' status"
	fAssertOut "[dbsrf] and the dotted spelling of the old lines"  "Account \.+: dottedacct" \
		bash -c "cd '${acHome}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/hier.shcl' status"
	fAssertOut "[dbsrg] a key nothing reads is named by the path that reaches it"  'Ignored keys \.+:.*account\[hw\]\.nonsense' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/hier.shcl' account"
	## status used one line for the file and the keys, under a label of its own.
	fAssertOut "[df044] status names the file under the label account list uses"  '^Config file \.\.: .*hier\.shcl$' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/hier.shcl' status"
	fAssertOut "[df045] and the ignored keys on their own line"  '^Ignored keys \.: .*account\[hw\]\.nonsense' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/hier.shcl' status"
	## A bare backslash is itself, so '\trees' is not a tab and 'rees'. A rule reads either slash.
	cat > "${ac}/backslash.shcl" <<-EOF
		account: hb
		    path: ${acCanon}\trees\work
		    ghaccount: slashacct
	EOF
	fAssertOut "[dd2d8] a folder rule typed with backslashes keeps them"  "Account \.+: slashacct" \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/backslash.shcl' status"
	## A key indented under another key is that key's child, and nothing reads a key from there. It
	## is listed by the path that reaches it, and the key above it still applies. A stacked list
	## has its items as the key's value, so it lists nothing.
	cat > "${ac}/nested.shcl" <<-EOF
		protocol: https
		    sshkey: ~/.ssh/id_proto
		account: hn
		    path:
		        - ${acCanon}/trees/work
		    name: Nested Person
		    email: nested@example.com
		        sshkey: ~/.ssh/id_nested
		    nonsense: 1
		        tokenfile: /t
	EOF
	fAssertOut "[dcmmx] a key indented under another key is listed as ignored"  'account\[hn\]\.email\.sshkey \(indented under email\)' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/nested.shcl' account"
	fAssertOut "[dcmmy] and one under a key nothing reads"  'account\[hn\]\.nonsense\.tokenfile \(indented under nonsense\)' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/nested.shcl' account"
	fAssertOut "[dcmmz] and one under protocol"  'protocol\.sshkey \(indented under protocol\)' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/nested.shcl' account"
	fAssertOut "[dcmn0] and the identity block names the nested key"  'Ignored keys \.: .*account\[hn\]\.email\.sshkey' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/nested.shcl' status"
	fAssertOut "[dcmn1] the key it sits under still applies"  'commits .*<nested@example\.com>' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/nested.shcl' account"
	fAssertNotOut "[dcmn2] a stacked folder list is not listed as ignored"  'account\[hn\]\.path\.' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/nested.shcl' account"
	## 'account set' on a block-layout file edits the block and keeps the rest as it was, comments
	## included. A new key takes the indent of the lines around it.
	cp "${ac}/hier.shcl" "${ac}/hier-set.shcl"
	fAssertOut "[dbsrh] 'account set' names the block and the key it adds"  'add: +account\[hw\]\.host: gitea\.example' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/hier-set.shcl' account set hw host gitea.example 2>&1"
	fAssertOut "[dbsrj] and the block now has it"  '^ +host: gitea\.example$'  cat "${ac}/hier-set.shcl"
	fAssertOut "[dbsrk] with the comment above it kept"  '^# blocks$'  cat "${ac}/hier-set.shcl"
	fAssertOut "[dbsrm] and an existing key is shown before and after"  'was: +ghAccount: hieracct' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/hier-set.shcl' account set hw ghaccount other 2>&1"
	fAssertOut "[df36v] and says it wrote the file with no path in the status line"  '^\[ Wrote the accounts file\. \]$' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/hier-set.shcl' account set hw ghaccount other2 2>&1"
	fAssertOut "[df36w] and names it on a File line"  "^  File: ${ac//./\\.}/hier-set\\.shcl$" \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/hier-set.shcl' account set hw ghaccount other3 2>&1"
	## A file created from nothing has a header naming the keys and a footer naming the format,
	## and is readable by nobody else: it names accounts and points at token files.
	local acNew="${ac}/newhome"; mkdir -p "${acNew}"
	fAssertOut "[dbsrn] 'account set' creates the file where the next run looks"  "create ${acNew//./\\.}/${confRe}/config\\.shcl" \
		bash -c "cd '${acWork}' && env ${acNoDiscovery} HOME='${acNew}' PATH='${ac}/bin:${PATH}' '${gitsby}' -q -NoFetch account set fresh ghaccount freshacct 2>&1"
	fAssertOut "[dbsrp] and it names the format it is in"  'This config file format is SHCL'  cat "${acNew}/${confRel}/config.shcl"
	fAssertOut "[dbsrq] and the keys it takes"  '^#   pathcontains '  cat "${acNew}/${confRel}/config.shcl"
	fAssertOut "[dbsrr] and the next run reads it"  'github \.+: freshacct' \
		bash -c "cd '${acWork}' && env ${acNoDiscovery} HOME='${acNew}' PATH='${ac}/bin:${PATH}' '${gitsby}' -q -NoFetch account 2>&1"
	if ! ((isWindows)); then
		fAssert "[dbsrs] and nobody else can read it"  bash -c "[[ \"\$(fMode '${acNew}/${confRel}/config.shcl')\" == 600 ]]"
	else
		fSkipBlock "accounts file mode checks (not on Windows)"
	fi
	## Two edits at once each read the whole file and save it whole, and the later save dropped the
	## earlier one's key. Now the second waits on a lock beside the file and refuses if the file
	## changed under it, so a run that says it wrote keeps its key.
	local acPair="${ac}/pair"; mkdir -p "${acPair}"
	fTwoSets(){
		local try pidA pidB rcA rcB
		for ((try = 0; try < 10; try++)); do
			printf 'account: pair\n\tghaccount: pairacct\n' > "${acPair}/config.shcl"
			(cd "${acWork}" && env GITSBY_CONFIG= XDG_CONFIG_HOME= APPDATA= HOME="${ac}/home" PATH="${ac}/bin:${PATH}" "${gitsby}" -q -NoFetch -Config "${acPair}/config.shcl" account set pair email p@example.com) & pidA=$!
			(cd "${acWork}" && env GITSBY_CONFIG= XDG_CONFIG_HOME= APPDATA= HOME="${ac}/home" PATH="${ac}/bin:${PATH}" "${gitsby}" -q -NoFetch -Config "${acPair}/config.shcl" account set pair name PairPerson) & pidB=$!
			rcA=0; wait "${pidA}" || rcA=$?
			rcB=0; wait "${pidB}" || rcB=$?
			[[ "${rcA}" == 0 || "${rcB}" == 0 ]] || return 1
			[[ "${rcA}" != 0 ]] || grep -Fq 'email: p@example.com' "${acPair}/config.shcl" || return 1
			[[ "${rcB}" != 0 ]] || grep -Fq 'name: PairPerson' "${acPair}/config.shcl" || return 1
			[[ ! -e "${acPair}/config.shcl.lock" ]] || return 1
		done
	}
	fAssert "[dcnk6] two 'account set' runs at once keep every key they say they wrote"  fTwoSets
	: > "${acPair}/config.shcl.lock"
	fAssertOut "[dcnk7] 'account set' waits on a lock another run left, then refuses and names it"  'Lock: +[^ ]*pair/config\.shcl\.lock' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${acPair}/config.shcl' account set pair email q@example.com 2>&1"
	fAssert "[dcnk8] and leaves the file as it was"  bash -c "! grep -Fq 'q@example.com' '${acPair}/config.shcl'"
	rm -f -- "${acPair:?}/config.shcl.lock"
	## Reads pass over a discovered accounts file they can't read, and 'account set' won't create
	## a file while it is there: the new one would replace it, or go in ahead of it and hide it. A
	## dead link or a folder in its place is refused too. chmod can't take the read bit away under
	## MSYS, and root reads a 0200 file anyway.
	if ! ((isWindows)) && [[ "$(id -u)" != 0 ]]; then
		local acUnr="${ac}/unreadable"
		mkdir -p "${acUnr}/home/${confRel}" "${acUnr}/xdg" "${acUnr}/dot" "${acUnr}/linkhome/${confRel}" "${acUnr}/dirhome/${confRel}/config.shcl"
		printf 'account: kept\n\tghaccount: keptacct\n' > "${acUnr}/body.shcl"
		local acUnrFile="${acUnr}/home/${confRel}/config.shcl"
		cp "${acUnr}/body.shcl" "${acUnrFile}"; chmod 200 "${acUnrFile}"
		ln -s "${acUnr}/dot/config.shcl" "${acUnr}/linkhome/${confRel}/config.shcl"
		local acUnrEnv="${acNoDiscovery} HOME='${acUnr}/home' PATH='${ac}/bin:${PATH}'"
		local acUnrSet="'${gitsby}' -q -NoFetch account set kept email k@example.com"
		fAssertFail "[dcmk3] 'account set' refuses to create over an accounts file it can't read" \
			bash -c "cd '${acWork}' && env ${acUnrEnv} ${acUnrSet}"
		fAssertOut "[dcmk4] and names the file"  "File: +${acUnr//./\\.}/home/${confRe}/config\\.shcl" \
			bash -c "cd '${acWork}' && env ${acUnrEnv} ${acUnrSet} 2>&1"
		fAssertOut "[dcmk5] and says why it can't read it"  'permission denied' \
			bash -c "cd '${acWork}' && env ${acUnrEnv} ${acUnrSet} 2>&1"
		fAssertOut "[dcmk6] and gives the command that makes it readable"  "chmod u\\+r '${acUnrFile//./\\.}'" \
			bash -c "cd '${acWork}' && env ${acUnrEnv} ${acUnrSet} 2>&1"
		## Put back to 0200 whatever cmp says, so the checks after this one still see it unreadable.
		fAssert "[dcmk7] and leaves the file as it was" \
			bash -c "chmod 600 '${acUnrFile}'; cmp -s '${acUnrFile}' '${acUnr}/body.shcl'; rc=\$?; chmod 200 '${acUnrFile}'; exit \${rc}"
		fAssertOut "[dcmk8] reads still pass over a file they can't read"  'Config file \.+: \(none\)' \
			bash -c "cd '${acWork}' && env ${acUnrEnv} '${gitsby}' -q -NoFetch account 2>&1"
		fAssert "[dcmk9] and no file is created ahead of it in XDG_CONFIG_HOME" \
			bash -c "cd '${acWork}' && ! env ${acNoDiscovery} XDG_CONFIG_HOME='${acUnr}/xdg' HOME='${acUnr}/home' PATH='${ac}/bin:${PATH}' ${acUnrSet} >/dev/null 2>&1 && [[ ! -e '${acUnr}/xdg/gitsby/config.shcl' ]]"
		fAssertOut "[dcmka] a link to a file that isn't there is refused"  "is a link to something that isn't there" \
			bash -c "cd '${acWork}' && env ${acNoDiscovery} HOME='${acUnr}/linkhome' PATH='${ac}/bin:${PATH}' ${acUnrSet} 2>&1"
		fAssert "[dcmkb] and nothing is created where it points"  bash -c "[[ ! -e '${acUnr}/dot/config.shcl' ]]"
		fAssertOut "[dcmkc] something that isn't a file is named as that"  "isn't a file is where the accounts file goes" \
			bash -c "cd '${acWork}' && env ${acNoDiscovery} HOME='${acUnr}/dirhome' PATH='${ac}/bin:${PATH}' ${acUnrSet} 2>&1"
		## A folder reads look in that can't be searched may hold an accounts file, and a new one in
		## XDG_CONFIG_HOME would go in ahead of it and hide it.
		local acShutDir="${acUnr}/shuthome/${confRel}"
		mkdir -p "${acShutDir}" "${acUnr}/shutxdg"
		cp "${acUnr}/body.shcl" "${acShutDir}/config.shcl"; chmod 600 "${acShutDir}"
		local acShutEnv="${acNoDiscovery} XDG_CONFIG_HOME='${acUnr}/shutxdg' HOME='${acUnr}/shuthome' PATH='${ac}/bin:${PATH}'"
		fAssertFail "[dcmpe] 'account set' refuses to create while a folder it looks in can't be searched" \
			bash -c "cd '${acWork}' && env ${acShutEnv} ${acUnrSet}"
		fAssertOut "[dcmpf] and names the file it couldn't look for"  "File: +${acUnr//./\\.}/shuthome/${confRe}/config\\.shcl" \
			bash -c "cd '${acWork}' && env ${acShutEnv} ${acUnrSet} 2>&1"
		fAssertOut "[dcmpg] and gives the command that makes the folder searchable"  "chmod u\\+x '${acShutDir//./\\.}'" \
			bash -c "cd '${acWork}' && env ${acShutEnv} ${acUnrSet} 2>&1"
		fAssert "[dcmph] and no file is created ahead of it"  bash -c "[[ ! -e '${acUnr}/shutxdg/gitsby/config.shcl' ]]"
		chmod 700 "${acShutDir}"
		fAssertOut "[dcmpj] once the folder can be searched, reads find that file"  'keptacct' \
			bash -c "cd '${acWork}' && env ${acShutEnv} '${gitsby}' -q -NoFetch account 2>&1"
		## A file that opens and then fails to read, which /proc/self/mem is on Linux.
		if [[ -f /proc/self/mem ]]; then
			fAssertOut "[dcmpk] a named accounts file that fails to read is refused"  "GITSBY_CONFIG names a file that can't be read" \
				bash -c "cd '${acWork}' && env ${acNoDiscovery} GITSBY_CONFIG=/proc/self/mem HOME='${acUnr}/home' PATH='${ac}/bin:${PATH}' ${acUnrSet} 2>&1"
			fAssertOut "[df042] and names it on a File line"  "^  File: /proc/self/mem$" \
				bash -c "cd '${acWork}' && env ${acNoDiscovery} GITSBY_CONFIG=/proc/self/mem HOME='${acUnr}/home' PATH='${ac}/bin:${PATH}' ${acUnrSet} 2>&1"
			mkdir -p "${acUnr}/memhome/${confRel}"; ln -sf /proc/self/mem "${acUnr}/memhome/${confRel}/config.shcl"
			fAssertOut "[dcmpm] and a found one is refused by 'account set' as a file it can't read"  "is already there, and it can't be read" \
				bash -c "cd '${acWork}' && env ${acNoDiscovery} HOME='${acUnr}/memhome' PATH='${ac}/bin:${PATH}' ${acUnrSet} 2>&1"
		else
			fSkipBlock "a file that fails to read (no /proc/self/mem)"
		fi
		chmod 600 "${acUnrFile}"
	else
		fSkipBlock "unreadable accounts file checks (Windows, or root)"
	fi
	## A named file that isn't there is a typo, not a reason to fall back silently.
	fAssertFail "[db00m] a named config that isn't there is refused"        bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/nope.shcl' status"
	fAssertOut  "[db00n] and says which file"  'No readable config file'    bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/nope.shcl' status 2>&1"
	fAssertOut  "[df043] on a File line of its own"  '^  File: .*/nope\.shcl$'  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/nope.shcl' status 2>&1"
	## An empty value is a mistake too - a script expanding a variable that turned out empty. Falling
	## back to the default file would pick an account nobody asked for, so it is refused by name.
	fAssertFail "[db1sa] --config with an empty value is refused"     bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '' status"
	fAssertOut  "[db1sb] and says the name was empty"  'empty file name' bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '' status 2>&1"
	## The joined spelling splits the two builds, so each is pinned to what it actually does.
	fAssertOut "[db1sc] --config=FILE (joined) works here"  'altacct'  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config='${ac}/alt.shcl' status"

	## account list / apply.
	fAssertOut "[db00p] account list names the accounts"      'workacct'                 bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q account"
	fAssertOut "[db00q] and marks the one this folder uses"   '^-> work$'                bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q account"
	fAssertOut "[db00r] and says where a token would come from, not what it is"  "token \.+: gh's own store"  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q account"
	fAssertNotOut "[db00s] never printing the token itself"   'gho_faketoken'            bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q account"
	## A missing login and a missing token are the same kind of answer, so they print the same way.
	printf 'account.bare.path = %s/trees/work\n' "${acCanon}" > "${ac}/bare.shcl"
	fAssertOut "[dcq72] an account with no token source says (none), as its github line does"  'token \.+: \(none\)$' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/bare.shcl' account list"
	## gh answers about one account at a time, so the listing spent a process on every account that
	## named a login - and 'account set' prints the listing before its own edit, paying it twice.
	## Two accounts on one login is the case that says whether the answer is remembered at all.
	cat > "${ac}/twin.shcl" <<-EOF
		account.a.path      = ${acCanon}/trees/work
		account.a.ghAccount = workacct
		account.b.path      = ${acCanon}/trees/home
		account.b.ghAccount = workacct
	EOF
	: > "${ac}/twin-gh.log"
	fAssert "[dcpvb] account list asks gh once per login, not once per account" \
		bash -c "cd '${acWork}' && env ${acEnv} FAKE_GH_LOG='${ac}/twin-gh.log' '${gitsby}' -q -NoFetch --config '${ac}/twin.shcl' account list >/dev/null && [[ \"\$(grep -c '^auth token' '${ac}/twin-gh.log')\" == 1 ]]"
	fAssert "[db00t] account list works outside any repo"     bash -c "cd '${ac}' && env ${acEnv} '${gitsby}' -q account >/dev/null"
	## The header used to say "Here" for the directory status calls "Directory", and "Resolves to"
	## for the answer status labels "Account" - two words each for one thing, on the one screen
	## whose whole job is to line the rules up against where you are standing.
	fAssertOut "[dbjhe] account list names the current directory"  '^Current dir \.+: '  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q account"
	fAssertOut "[dbjhf] and labels the answer the way status does"  '^Account \.+: workacct'  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q account"
	## An unconfigured folder said "(nothing configured - gh's own account)", which named gh on
	## hosts gh does not serve and answered a question about git's fallback that nobody asked.
	: > "${ac}/none.shcl"
	fAssertOut "[dbjhg] an unconfigured folder says only that"  '^Account \.+: \(nothing configured\)$' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/none.shcl' account"
	fAssertNotOut "[dbjhh] naming no tool it cannot speak for"  "gh's own account" \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/none.shcl' account"
	fAssertOut "[dd5eb] account list with no accounts names the command that adds one"  "No accounts defined\. 'gitsby account set' adds one" \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/none.shcl' account list"
	## A rule pointing at nothing matches nothing, which reads exactly like no rule at all.
	cat > "${ac}/dead.shcl" <<-EOF
		account.live.path = ${acCanon}/trees/work
		account.dead.path = ${acCanon}/trees/nosuch
	EOF
	fAssertOut    "[dd5ec] account list marks a folder that isn't there"  'folder \.+: .*/trees/nosuch +\(no such directory - this rule can never match\)$' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/dead.shcl' account list"
	fAssertNotOut "[dd5ed] and only that one"  'folder \.+: .*/trees/work .*can never match' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/dead.shcl' account list"
	## Two blocks under one name are one account, each key read from the last line to give it. The
	## lines it overrode were dropped without a word, so a gitea block and a github block under one
	## name committed with one's email and authenticated with the other's host.
	printf 'account: tt\n\thost: gitea.com\n\temail: a@example.com\n\naccount: tt\n\thost: github.com\n\temail: b@example.com\n' > "${ac}/twice.shcl"
	fAssertOut "[ddav3] account list names a key an earlier block gave differently"  'account\[tt\]\.host: gitea\.com \(line 2; line 6 gives it again, and that one is read\)' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/twice.shcl' account list"
	## A value holding a newline printed across 2 lines, the second looking like a field of its own,
	## and an ESC in one reached the terminal as is.
	printf 'account: esc\n\tpath: %s/trees/work\n\tname: "n◉NEWLINE◉email ..: evil@x◉ESC◉[31m"\n\temail: e@example.com\n' "${acCanon}" > "${ac}/esc.shcl"
	fAssertOut "[ddjz4] account list shows a control character in a value escaped, on one line"  'commits \.+: n◉NEWLINE◉email \.\.: evil@x◉ESC◉\[31m <e@example\.com>$' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/esc.shcl' account list"
	fAssertNotOut "[ddjz5] and no line of it starts a field of its own, or has a raw ESC"  $'^email \\.\\.|\x1b' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch --config '${ac}/esc.shcl' account list"
	## git drops the newline from an ident itself, so the Author line has only the ESC to show.
	fAssertOut "[ddjz6] whoami's Author line shows the ESC escaped too"  '^Author \.+: [^ ]*email \.\.: evil@x◉ESC◉\[31m <e@example\.com>$' \
		bash -c "cd '${acWork}' && env ${acEnvIdent} '${gitsby}' -q -NoFetch --config '${ac}/esc.shcl' whoami"
	## An entry written by hand has to survive; ours have to refresh rather than accumulate.
	( cd "${acWork}" && env HOME="${ac}/home" GIT_CONFIG_GLOBAL="${ac}/home/.gitconfig" git config --global includeIf.gitdir:/hand/written/.path /keep/me.gitconfig )
	fAssert "[db00v] account apply runs"  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q account apply >/dev/null"
	fAssert "[db00w] and plain git now uses the account's identity"  bash -c "cd '${acWork}' && env ${acEnv} git config user.email | grep -qx work@example.com"
	## Without a username a credential manager answers with any entry it has for the host.
	fAssert "[dd5ee] and asks for the account's login over https"  bash -c "cd '${acWork}' && env ${acEnv} git config credential.https://github.com.username | grep -qx workacct"
	fAssert "[db00x] and the sibling tree gets the other one"        bash -c "cd '${acHome}' && env ${acEnv} git config gitsby.ghAccount | grep -qx homeacct"
	## The key reaches that repo only through the fragment the global config includes, so that is
	## the config to name, with the key spelled as git takes it.
	## Off since 2026-11-20: gitsby no longer reads the keys account apply's fragments set, since
	## they are a copy of the accounts file that goes stale after account set (2026112017135793).
	## The account block is named instead ([dfjyr]), and a key from a hand-written include in the
	## global config is still named as the global config's ([dfjys]).
	# fAssertOut "[dd80c] and status says it came from the global git config"  "From: The gitsby\.ghAccount key in your global git config\.$" \
	# 	bash -c "cd '${acHome}' && env ${acEnv} '${gitsby}' -q -NoFetch status"
	fAssertOut "[dfjyr] and status names the account block, not the key apply's fragment sets"  "From: An account block named 'home'" \
		bash -c "cd '${acHome}' && env ${acEnv} '${gitsby}' -q -NoFetch status"
	printf '[gitsby]\n\tghAccount = handacct\n' > "${ac}/hand-include.gitconfig"
	local acHandKey="includeIf.gitdir:${acCanon}/trees/home/.path"
	git config --file "${ac}/home/.gitconfig" "${acHandKey}" "${acCanon}/hand-include.gitconfig"
	fAssertOut "[dfjys] a gitsby.ghAccount key from an include written by hand is named as the global git config's"  "From: The gitsby\.ghAccount key in your global git config\.$" \
		bash -c "cd '${acHome}' && env ${acEnv} '${gitsby}' -q -NoFetch status"
	git config --file "${ac}/home/.gitconfig" --unset "${acHandKey}"
	fAssert "[db00y] re-applying does not duplicate the rules"  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q account apply >/dev/null && [[ \"\$(grep -c 'gitsby/accounts' '${ac}/home/.gitconfig')\" == 2 ]]"
	fAssert "[db00z] and leaves a hand-written includeIf alone"  bash -c "grep -q 'hand/written' '${ac}/home/.gitconfig'"
	## Removing an account from the config has to remove its rule, or it silently keeps applying.
	## Off since 2026-11-07: a v2.1.0 flat file is converted on first read, so the account to drop is a block by then.
	# fAssert "[db010] dropping an account drops its rule"  bash -c "cd '${acWork}' && sed -i.bak '/^account\.home\./d' '${ac}/home/${confRel}/config.shcl' && rm -f '${ac}/home/${confRel}/config.shcl.bak' && env ${acEnv} '${gitsby}' -q account apply >/dev/null && [[ \"\$(grep -c 'gitsby/accounts' '${ac}/home/.gitconfig')\" == 1 ]]"
	fAssert "[df05w] dropping an account drops its rule"  bash -c "cd '${acWork}' && sed -i.bak '/^account: home$/,/^$/d' '${ac}/home/${confRel}/config.shcl' && rm -f '${ac}/home/${confRel}/config.shcl.bak' && env ${acEnv} '${gitsby}' -q account apply >/dev/null && [[ \"\$(grep -c 'gitsby/accounts' '${ac}/home/.gitconfig')\" == 1 ]]"
	## Fragments are named by host and login, so a renamed account leaves its old file behind. It is
	## named, not deleted, since nothing proves gitsby wrote it.
	fAssertOut "[ddate] and names the fragment no rule uses any more"  '^  File: .*/accounts/github\.com_homeacct\.gitconfig$' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q account apply 2>&1"
	## Each path goes on a File line under its status, never inside the sentence.
	fAssertOut "[df36s] and its status line has no path"  '^\[ Not used any more, safe to remove\. \]$' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q account apply 2>&1"
	fAssertOut "[df36t] and so does the line for each fragment it wrote"  '^\[ Wrote an account fragment\. \]$' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q account apply 2>&1"
	fAssert "[ddatf] and leaves it there"  bash -c "[[ -f '${ac}/home/${confRel}/accounts/github.com_homeacct.gitconfig' ]]"

	## The helper has to have the token even when gh is already that account, the case needing no
	## config.
	fAssertOut "[db5wk] the credential helper has a token when gh is already that account"  'password=gho_faketoken' \
		bash -c "cd '${acWork}' && printf 'protocol=https\nhost=github.com\n\n' | env FAKE_GH_ACTIVE=workacct ${acEnv} '${gitsby}' -q raw git credential fill"

	## A folder path with a space in it. The managed-includes scan split each config line at the
	## first space, so such a key came back truncated and was never recognized as ours - every
	## re-run appended a duplicate, and a rule dropped from the config file kept applying forever.
	mkdir -p "${ac}/spacehome" "${ac}/my trees/work"
	: > "${ac}/spacehome/.gitconfig"
	local acSpaceCanon="${ac}/my trees/work"; ((isWindows)) && acSpaceCanon="$( cd "${ac}/my trees/work" && pwd -W )"
	cat > "${ac}/spaced.shcl" <<-EOF
		account.sp.path      = ${acSpaceCanon}
		account.sp.ghAccount = spacct
	EOF
	local acSpaceEnv="${acNoDiscovery} HOME='${ac}/spacehome' GIT_CONFIG_GLOBAL='${ac}/spacehome/.gitconfig' PATH='${ac}/bin:${PATH}'"
	fAssert "[dbfh0] account apply writes a rule for a folder whose path has a space" \
		bash -c "cd '${ac}/my trees/work' && env ${acSpaceEnv} '${gitsby}' -q -NoFetch --config '${ac}/spaced.shcl' account apply >/dev/null && [[ \"\$(grep -c 'spacct\.gitconfig' '${ac}/spacehome/.gitconfig')\" == 1 ]]"
	fAssert "[dbfh1] and re-applying refreshes it instead of duplicating it" \
		bash -c "cd '${ac}/my trees/work' && env ${acSpaceEnv} '${gitsby}' -q -NoFetch --config '${ac}/spaced.shcl' account apply >/dev/null && [[ \"\$(grep -c 'spacct\.gitconfig' '${ac}/spacehome/.gitconfig')\" == 1 ]]"
	## Off since 2026-11-07: a v2.1.0 flat file is converted on first read, so the account to drop is a block by then.
	# fAssert "[dbfh2] and dropping that account drops its rule" \
	# bash -c "cd '${ac}/my trees/work' && sed -i.bak '/^account\.sp\./d' '${ac}/spaced.shcl' && rm -f '${ac}/spaced.shcl.bak' && env ${acSpaceEnv} '${gitsby}' -q -NoFetch --config '${ac}/spaced.shcl' account apply >/dev/null && ! grep -q 'spacct\.gitconfig' '${ac}/spacehome/.gitconfig'"
	fAssert "[df05x] and dropping that account drops its rule" \
		bash -c "cd '${ac}/my trees/work' && sed -i.bak '/^account: sp$/,/^$/d' '${ac}/spaced.shcl' && rm -f '${ac}/spaced.shcl.bak' && env ${acSpaceEnv} '${gitsby}' -q -NoFetch --config '${ac}/spaced.shcl' account apply >/dev/null && ! grep -q 'spacct\.gitconfig' '${ac}/spacehome/.gitconfig'"
	## The username plain git asks with has to be for the account's own host, and the same login
	## gitsby's own runs give the helper. It was always github.com and always ghAccount, so an
	## account on another host got none, and one with both keys set named the other login.
	mkdir -p "${ac}/hosthome"
	: > "${ac}/hosthome/.gitconfig"
	cat > "${ac}/hosts.shcl" <<-EOF
		account.gt.path        = ${acCanon}/trees/work
		account.gt.host        = gitea.example.com
		account.gt.user        = gtuser
		account.gt.ghAccount   = gtgh
		account.both.path      = ${acCanon}/trees/home
		account.both.ghAccount = bothgh
		account.both.user      = bothuser
	EOF
	local acHostEnv="${acNoDiscovery} HOME='${ac}/hosthome' GIT_CONFIG_GLOBAL='${ac}/hosthome/.gitconfig' PATH='${ac}/bin:${PATH}'"
	fAssert "[dd80d] account apply names the login for an account's own host" \
		bash -c "cd '${acWork}' && env ${acHostEnv} '${gitsby}' -q -NoFetch --config '${ac}/hosts.shcl' account apply >/dev/null && env ${acHostEnv} git config credential.https://gitea.example.com.username | grep -qx gtuser"
	fAssertFail "[dd80e] and none for github.com, which that account doesn't use" \
		bash -c "cd '${acWork}' && env ${acHostEnv} git config credential.https://github.com.username"
	fAssert "[dd80f] and user wins over ghAccount, as it does for gitsby's own runs" \
		bash -c "cd '${acHome}' && env ${acHostEnv} git config credential.https://github.com.username | grep -qx bothuser"
	## gt names no token file, and gh is not asked about another host, so a helper would never answer.
	fAssertFail "[df1sa] and no credential helper for an account with no token to give" \
		bash -c "cd '${acWork}' && env ${acHostEnv} git config credential.https://gitea.example.com.helper"
	## Plain git over https after 'account apply'. gh's own helper only answers for its active
	## account, so a bare push in another account's folder had nothing to push with. The fake gh is
	## active as otheracct and has a token for workacct only.
	mkdir -p "${ac}/credhome"
	: > "${ac}/credhome/.gitconfig"
	git init --quiet "${ac}/trees/work/credproj"
	git init --quiet "${ac}/trees/away/credproj"
	printf 'tok_home_file\n' > "${ac}/credhome/home.tok"
	printf 'tok_gitea_file\n' > "${ac}/credhome/gitea.tok"
	printf 'tok_repo_local\n' > "${ac}/credhome/repo.tok"
	printf 'account: cw\n\tpath: %s/trees/work\n\tghaccount: workacct\n\naccount: ch\n\tpath: %s/trees/home\n\tghaccount: homeacct\n\ttokenfile: %s/credhome/home.tok\n\naccount: cg\n\tpath: %s/trees/away\n\thost: gitea.example.com\n\tghaccount: workacct\n\ttokenfile: %s/credhome/gitea.tok\n' \
		"${acCanon}" "${acCanon}" "${acCanon}" "${acCanon}" "${acCanon}" > "${ac}/cred.shcl"
	local acCredEnv="${acNoDiscovery} HOME='${ac}/credhome' GIT_CONFIG_GLOBAL='${ac}/credhome/.gitconfig' PATH='${ac}/bin:${PATH}' GIT_TERMINAL_PROMPT=0 FAKE_GH_LOG='${ac}/credhome/gh.log'"
	local acFillGh="printf 'protocol=https\nhost=github.com\n\n' | env ${acCredEnv} git credential fill"
	local acFillGt="printf 'protocol=https\nhost=gitea.example.com\n\n' | env ${acCredEnv} git credential fill"
	fAssertOut "[df1s0] after apply, plain git gets the folder account's token from gh"  '^password=gho_faketoken$' \
		bash -c "cd '${acWork}' && env ${acCredEnv} '${gitsby}' -q -NoFetch --config '${ac}/cred.shcl' account apply >/dev/null && ${acFillGh}"
	fAssertOut "[df1s1] as that account"  '^username=workacct$'  bash -c "cd '${acWork}' && ${acFillGh}"
	fAssertOut "[df1s2] and from its token file where gh has none for it"  '^password=tok_home_file$'  bash -c "cd '${acHome}' && ${acFillGh}"
	: > "${ac}/credhome/gh.log"
	fAssertOut "[df1s3] on another host, the token file"  '^password=tok_gitea_file$'  bash -c "cd '${ac}/trees/away/credproj' && ${acFillGt}"
	fAssertFail "[df1s4] and gh is not asked, though it has that account's ghAccount"  grep -q 'auth token' "${ac}/credhome/gh.log"
	fAssertOut "[df1s5] with a stand-in username where the account names none"  '^username=x$'  bash -c "cd '${ac}/trees/away/credproj' && ${acFillGt}"
	## A credential manager the global config already lists answers ahead of ours.
	{ printf '[credential]\n\thelper = "!f(){ echo password=mgrtok; }; f"\n'; cat "${ac}/credhome/.gitconfig"; } > "${ac}/credhome/mgr.gitconfig"
	fAssertOut "[df1s6] a credential manager set up before it is still asked first"  '^password=mgrtok$' \
		bash -c "cd '${acWork}' && printf 'protocol=https\nhost=github.com\n\n' | env ${acCredEnv} GIT_CONFIG_GLOBAL='${ac}/credhome/mgr.gitconfig' git credential fill"
	## The helper reads the login and the token file out of git config, so a repo's own config is
	## input: its token file is not read, and its login stays text.
	( cd "${ac}/trees/work/credproj" && git config --local gitsby.ghAccount "\$(touch '${ac}/credhome/CANARY')" && git config --local gitsby.ghTokenFile "${acCanon}/credhome/repo.tok" )
	fAssertNotOut "[df1s7] a repo's own token file is not read"  'tok_repo_local'  bash -c "cd '${ac}/trees/work/credproj' && ${acFillGh}"
	fAssertFail "[df1s8] and a login holding shell text runs nothing"  test -e "${ac}/credhome/CANARY"
	fAssertFail "[df31s] a fill no helper answers fails, with no askpass asked" \
		bash -c "printf 'protocol=https\nhost=nobody.example\n\n' | env ${acCredEnv} git credential fill"
	## account set changes the accounts file and not the fragments apply wrote from it, so gitsby went
	## on acting as the fragment's old login, with the old email and token, until apply ran again
	## (2026112017135793). gitsby reads the file itself and leaves out what a fragment sets.
	mkdir -p "${ac}/sethome" "${ac}/trees/setw"
	git init --quiet "${ac}/trees/setw/proj"
	: > "${ac}/sethome/.gitconfig"
	printf 'tok_set_old\n' > "${ac}/sethome/old.tok"; printf 'tok_set_new\n' > "${ac}/sethome/new.tok"; chmod 600 "${ac}/sethome/"*.tok
	printf 'account: sw\n\tpath: %s/trees/setw\n\tghaccount: workacct\n\tname: Set Person\n\temail: old@example.test\n\ttokenfile: %s/sethome/old.tok\n' "${acCanon}" "${acCanon}" > "${ac}/set.shcl"
	local acSetG="env -u GIT_AUTHOR_NAME -u GIT_AUTHOR_EMAIL ${acNoDiscovery} HOME='${ac}/sethome' GIT_CONFIG_GLOBAL='${ac}/sethome/.gitconfig' PATH='${ac}/bin:${PATH}' GIT_TERMINAL_PROMPT=0 '${gitsby}' -q -NoFetch --config '${ac}/set.shcl'"
	local acSetW="${ac}/trees/setw/proj"
	bash -c "cd '${acSetW}' && ${acSetG} whoami > '${ac}/set-before.txt' 2>&1; ${acSetG} account apply" >/dev/null 2>&1
	fAssert "[dfjyt] whoami reads the same after account apply as before it"  bash -c "cd '${acSetW}' && ${acSetG} whoami 2>&1 | diff '${ac}/set-before.txt' - >/dev/null"
	fAssertOut "[dfjyv] account set says plain git keeps the old values until account apply runs again"  "^\[ Plain git still uses what the last account apply wrote\. Run '.*account apply' to update it\. \]$" \
		bash -c "cd '${acSetW}' && ${acSetG} account set sw ghaccount newlogin 2>&1"
	bash -c "cd '${acSetW}' && ${acSetG} account set sw email new@example.test && ${acSetG} account set sw tokenfile '${acCanon}/sethome/new.tok'" >/dev/null 2>&1
	fAssertOut "[dfjyw] and whoami goes by the file, not the fragment: the new login"  '^Account \.+: newlogin' \
		bash -c "cd '${acSetW}' && ${acSetG} whoami 2>&1"
	fAssertOut "[dfjyy] the new email"  '^Author \.+: Set Person <new@example\.test>$'  bash -c "cd '${acSetW}' && ${acSetG} whoami 2>&1"
	fAssertOut "[dfjyz] and the new token"  '^password=tok_set_new$' \
		bash -c "cd '${acSetW}' && printf 'protocol=https\nhost=github.com\n\n' | ${acSetG} raw git credential fill"
	## The fragment still names the old token file under gitsby.ghTokenFile, the fallback gitsby
	## reads once the account's own file gives nothing.
	bash -c "cd '${acSetW}' && ${acSetG} account unset sw tokenfile" >/dev/null 2>&1
	fAssertOut "[dfjyx] and with its token file unset, no token from the one the fragment still names"  '^Account \.+: newlogin - no access token used$' \
		bash -c "cd '${acSetW}' && ${acSetG} whoami 2>&1"
	## An account nested in another's folder. git includes both fragments there, so each key only
	## the outer one set came from it: its token file, its name and its ssh key.
	mkdir -p "${ac}/nesthome" "${ac}/trees/outer/nested"
	git init --quiet "${ac}/trees/outer/proj"
	git init --quiet "${ac}/trees/outer/nested/proj"
	printf '[user]\n\tname = Base Name\n' > "${ac}/nesthome/.gitconfig"
	printf 'tok_outer_file\n' > "${ac}/nesthome/outer.tok"
	printf 'account: no\n\tpath: %s/trees/outer\n\tname: Outer Name\n\ttokenfile: %s/nesthome/outer.tok\n\tsshkey: %s/nesthome/outer_key\n\naccount: ni\n\tpath: %s/trees/outer/nested\n\tghaccount: nestacct\n\temail: ni@example.com\n' \
		"${acCanon}" "${acCanon}" "${acCanon}" "${acCanon}" > "${ac}/nest.shcl"
	local acNestEnv="${acNoDiscovery} HOME='${ac}/nesthome' GIT_CONFIG_GLOBAL='${ac}/nesthome/.gitconfig' PATH='${ac}/bin:${PATH}' GIT_TERMINAL_PROMPT=0"
	local acNested="${ac}/trees/outer/nested/proj"
	local acFillNest="printf 'protocol=https\nhost=github.com\n\n' | env ${acNestEnv}"
	fAssertNotOut "[df4ws] after apply, plain git in a nested account's folder gets no token from the outer one"  'tok_outer_file' \
		bash -c "cd '${acNested}' && env ${acNestEnv} '${gitsby}' -q -NoFetch --config '${ac}/nest.shcl' account apply >/dev/null && ${acFillNest} git credential fill"
	fAssertNotOut "[df4wt] and nor does gitsby raw git"  'tok_outer_file' \
		bash -c "cd '${acNested}' && ${acFillNest} '${gitsby}' -q -NoFetch --config '${ac}/nest.shcl' raw git credential fill"
	fAssertOut "[df4wv] and the name is the global config's, not the outer account's"  '^Author \.+: Base Name <ni@example\.com>$' \
		bash -c "cd '${acNested}' && env -u GIT_AUTHOR_NAME -u GIT_AUTHOR_EMAIL ${acNestEnv} '${gitsby}' -q -NoFetch --config '${ac}/nest.shcl' whoami"
	fAssertOut "[df4ww] and plain git uses no ssh key the nested account doesn't name"  '^ssh$' \
		bash -c "cd '${acNested}' && env ${acNestEnv} git config core.sshCommand"
	fAssertOut "[df4wx] and the outer folder still gets its own token"  '^password=tok_outer_file$' \
		bash -c "cd '${ac}/trees/outer/proj' && ${acFillNest} git credential fill"
	## A nested account with no email gets an empty one there, which git commits with rather than
	## refusing, as it does an empty name.
	mkdir -p "${ac}/nemhome" "${ac}/trees/eouter/enested"
	git init --quiet "${ac}/trees/eouter/enested/proj"
	: > "${ac}/nemhome/.gitconfig"
	printf 'account: eo\n\tpath: %s/trees/eouter\n\temail: eo@example.com\n\naccount: en\n\tpath: %s/trees/eouter/enested\n\tname: Inner Name\n' \
		"${acCanon}" "${acCanon}" > "${ac}/nem.shcl"
	local acNemEnv="${acNoDiscovery} HOME='${ac}/nemhome' GIT_CONFIG_GLOBAL='${ac}/nemhome/.gitconfig' PATH='${ac}/bin:${PATH}' GIT_TERMINAL_PROMPT=0"
	local acNemRun="cd '${ac}/trees/eouter/enested/proj' && env -u GIT_AUTHOR_NAME -u GIT_AUTHOR_EMAIL ${acNemEnv} '${gitsby}' -q -NoFetch --config '${ac}/nem.shcl'"
	fAssertOut "[dfh7n] account apply warns that a nested account with no email gets an empty one"  "WARNING: Account 'en' has no email" \
		bash -c "${acNemRun} account apply"
	fAssertNotOut "[dfh7p] and plain git there doesn't take the outer account's email"  'eo@example' \
		bash -c "cd '${ac}/trees/eouter/enested/proj' && env ${acNemEnv} git config user.email"
	fAssertOut "[dfh7q] whoami flags the empty address"  '^Author \.+: Inner Name <>  \(no email' \
		bash -c "${acNemRun} whoami"
	printf '[user]\n\temail = base@example.com\n' > "${ac}/nemhome/.gitconfig"
	fAssertNotOut "[dfh7r] no warning where the global config gives an email"  'has no email' \
		bash -c "${acNemRun} account apply"
	## raw acts as the account of the repo the tool works in, which -C, --git-dir or GIT_DIR can put
	## outside the folder raw started in.
	mkdir -p "${ac}/dirhome" "${ac}/dirbin" "${ac}/dtrees/work/proj/sub" "${ac}/dtrees/home"
	: > "${ac}/dirhome/.gitconfig"
	git init --quiet "${ac}/dtrees/work/proj"
	git init --quiet "${ac}/dtrees/home/proj"
	git init --quiet --bare "${ac}/dtrees/home/bare.git"
	printf 'tok_dir_work\n' > "${ac}/dirhome/work.tok"
	printf 'tok_dir_home\n' > "${ac}/dirhome/home.tok"
	printf 'account: dw\n\tpath: %s/dtrees/work\n\temail: dw@example.com\n\ttokenfile: %s/dirhome/work.tok\n\naccount: dh\n\tpath: %s/dtrees/home\n\temail: dh@example.com\n\ttokenfile: %s/dirhome/home.tok\n' \
		"${acCanon}" "${acCanon}" "${acCanon}" "${acCanon}" > "${ac}/dir.shcl"
	fStub "${ac}/dirbin/tig" <<'TIGEOF'
#!/usr/bin/env bash
[[ "${1:-}" == -C ]] && { cd "$2" || exit 1; }
git config --get user.email
TIGEOF
	fStub "${ac}/dirbin/lazygit" <<'LGEOF'
#!/usr/bin/env bash
[[ "${1:-}" == -p ]] && { cd "$2" || exit 1; }
git config --get user.email
LGEOF
	local acDirEnv="${acNoDiscovery} HOME='${ac}/dirhome' GIT_CONFIG_GLOBAL='${ac}/dirhome/.gitconfig' PATH='${ac}/dirbin:${PATH}' GIT_TERMINAL_PROMPT=0"
	local acDirRaw="env ${acDirEnv} '${gitsby}' -q -NoFetch --config '${ac}/dir.shcl' raw"
	local acDirWork="${ac}/dtrees/work/proj"
	local acDirHome="${ac}/dtrees/home/proj"
	fAssertOut "[dffyz] raw git -C another account's repo acts as that account"  '^dh@example\.com$' \
		bash -c "cd '${acDirWork}' && ${acDirRaw} git -C '${acDirHome}' config --get user.email"
	fAssertOut "[dffz0] and hands git that account's token"  '^password=tok_dir_home$' \
		bash -c "cd '${acDirWork}' && printf 'protocol=https\nhost=github.com\n\n' | ${acDirRaw} git -C '${acDirHome}' credential fill"
	fAssertOut "[dffz1] each relative -C from where the last one left off"  '^dh@example\.com$' \
		bash -c "cd '${acDirWork}' && ${acDirRaw} git -c x.y=1 -C ../.. -C home/proj config --get user.email"
	fAssertOut "[dffz2] raw git --git-dir acts as the account of that repo"  '^dh@example\.com$' \
		bash -c "cd '${acDirWork}' && ${acDirRaw} git --git-dir='${acDirHome}/.git' config --get user.email"
	fAssertOut "[dffz3] and so does GIT_DIR"  '^dh@example\.com$' \
		bash -c "cd '${acDirWork}' && GIT_DIR='${acDirHome}/.git' ${acDirRaw} git config --get user.email"
	fAssertOut "[dffz4] and -C into a bare repo"  '^dh@example\.com$' \
		bash -c "cd '${acDirWork}' && ${acDirRaw} git -C '${ac}/dtrees/home/bare.git' config --get user.email"
	fAssertOut "[dffz5] git still reads a relative -C from where raw started"  '/dtrees/work/proj$' \
		bash -c "cd '${acDirWork}/sub' && ${acDirRaw} git -C .. rev-parse --show-toplevel"
	fAssertOut "[dffz6] raw tig -C acts as the account of that repo"  '^dh@example\.com$' \
		bash -c "cd '${acDirWork}' && ${acDirRaw} tig -C '${acDirHome}'"
	fAssertOut "[dffz7] and raw lazygit -p"  '^dh@example\.com$' \
		bash -c "cd '${acDirWork}' && ${acDirRaw} lazygit -p '${acDirHome}'"
	## Every command, not only raw, takes the account from where GIT_DIR points.
	local acDirRun="env ${acDirEnv} GIT_DIR='${acDirHome}/.git' '${gitsby}' -q -NoFetch --config '${ac}/dir.shcl'"
	fAssertOut "[dfh7j] with GIT_DIR set, whoami names the account of that repo"  "^Account \.+: 'dh'" \
		bash -c "cd '${acDirWork}' && ${acDirRun} whoami"
	fAssertOut "[dfh7k] and so does status"  "^Account \.+: 'dh'" \
		bash -c "cd '${acDirWork}' && ${acDirRun} status"
	fAssertOut "[dfh7m] and account list marks it"  '^-> dh$' \
		bash -c "cd '${acDirWork}' && ${acDirRun} account list"
	## A rule for the root covers every folder. It looked for the rule plus a slash, '//', and
	## covered none, and the includeIf git got had the same extra slash.
	mkdir -p "${ac}/roothome"
	: > "${ac}/roothome/.gitconfig"
	printf 'account.all.path = %s\naccount.all.ghAccount = rootacct\n' "${acCanon%%/*}/" > "${ac}/root.shcl"
	local acRootEnv="${acNoDiscovery} HOME='${ac}/roothome' GIT_CONFIG_GLOBAL='${ac}/roothome/.gitconfig' PATH='${ac}/bin:${PATH}'"
	fAssertOut "[dd80j] a folder rule for the root covers every folder"  "Account \.+: rootacct" \
		bash -c "cd '${acAway}' && env ${acRootEnv} '${gitsby}' -q -NoFetch --config '${ac}/root.shcl' status"
	fAssert "[dd80k] and account apply gives plain git the same rule" \
		bash -c "cd '${acAway}' && env ${acRootEnv} '${gitsby}' -q -NoFetch --config '${ac}/root.shcl' account apply >/dev/null && env ${acRootEnv} git config gitsby.ghAccount | grep -qx rootacct"

	## A folder rule typed relative: git measures 'gitdir/i:./' from GIT_CONFIG_GLOBAL's folder,
	## so the leak shows in a repo under it. printf, since the blocks need tabs and <<- strips
	## them.
	local acRel="${ac}/rel"
	mkdir -p "${acRel}/home/other" "${acRel}/trees/work/proj" "${acRel}/cfg"
	git init --quiet -b main "${acRel}/home/other"
	git init --quiet -b main "${acRel}/trees/work/proj"
	: > "${acRel}/home/.gitconfig"
	: > "${acRel}/cfg/config.shcl"
	local acRelProj="${acRel}/trees/work/proj"; ((isWindows)) && acRelProj="$( cd "${acRel}/trees/work/proj" && pwd -W )"
	local acRelEnv="${acNoDiscovery} HOME='${acRel}/home' GIT_CONFIG_GLOBAL='${acRel}/home/.gitconfig' PATH='${ac}/bin:${PATH}'"
	local acRelRun="cd '${acRel}/trees/work/proj' && env ${acRelEnv} '${gitsby}' -q -NoFetch --config"
	fAssert "[dcmer] account set resolves a relative path against the folder it is run from" \
		bash -c "${acRelRun} '${acRel}/cfg/config.shcl' account set rel path . >/dev/null && grep -qF -e 'path: ${acRelProj}' -e 'path: \"${acRelProj}\"' '${acRel}/cfg/config.shcl'"
	fAssert "[dcmes] and plain git then applies that account inside the folder" \
		bash -c "${acRelRun} '${acRel}/cfg/config.shcl' account set rel email rel@example.com >/dev/null && ${acRelRun} '${acRel}/cfg/config.shcl' account apply >/dev/null && [[ \"\$(env ${acRelEnv} git -C '${acRel}/trees/work/proj' config user.email || true)\" == rel@example.com ]]"
	fAssert "[dcmet] and nowhere else under home" \
		bash -c "[[ -z \"\$(env ${acRelEnv} git -C '${acRel}/home/other' config user.email || true)\" ]]"
	printf 'account: hand\n\tpath: .\n\temail: hand@example.com\n' > "${acRel}/cfg/hand.shcl"
	printf 'account.flat.path = dev/work\n' > "${acRel}/cfg/flat.shcl"
	fAssertOut "[dcmev] a relative path in the file is listed as ignored"  'Ignored keys \.: account\[hand\]\.path \(not an absolute folder: \.\)' \
		bash -c "${acRelRun} '${acRel}/cfg/hand.shcl' account list"
	fAssertNotOut "[dcmew] and is not shown as a folder"  'folder \.\.: \.$' \
		bash -c "${acRelRun} '${acRel}/cfg/hand.shcl' account list"
	fAssertOut "[dcmex] and the identity block names it"  'Ignored keys \.: account\[hand\]\.path \(not an absolute folder: \.\)' \
		bash -c "${acRelRun} '${acRel}/cfg/hand.shcl' status"
	## Off since 2026-11-07: a v2.1.0 flat file is converted on first read, so the key is named the way the converted file spells it.
	# fAssertOut "[dcmey] a relative path in a 2.x flat file is ignored the same way"  'account\.flat\.path \(not an absolute folder: dev/work\)' \
	# bash -c "${acRelRun} '${acRel}/cfg/flat.shcl' account list"
	fAssertOut "[df05v] a relative path in a 2.x flat file is ignored the same way"  'account\[flat\]\.path \(not an absolute folder: dev/work\)' \
		bash -c "${acRelRun} '${acRel}/cfg/flat.shcl' account list"
	fAssert "[dcmez] account apply writes no rule for a relative path" \
		bash -c ": > '${acRel}/home/.gitconfig' && ${acRelRun} '${acRel}/cfg/hand.shcl' account apply >/dev/null && ! grep -qi includeif '${acRel}/home/.gitconfig'"
	## What an apply from before this left behind stays in force for plain git until the next one.
	git config --file "${acRel}/home/.gitconfig" --add 'includeIf.gitdir/i:./.path' "${acRel}/cfg/accounts/hand.gitconfig"
	fAssertOut "[dcmf0] account list warns about a relative rule an earlier apply left behind"  "WARNING: Your global git config still has the rule 'gitdir/i:\./'" \
		bash -c "${acRelRun} '${acRel}/cfg/hand.shcl' account list"
	fAssert "[dcmf1] and account apply removes it" \
		bash -c "${acRelRun} '${acRel}/cfg/hand.shcl' account apply >/dev/null && ! grep -qF 'gitdir/i:./' '${acRel}/home/.gitconfig'"
	fAssertNotOut "[dcmf2] and the warning is gone after"  'WARNING: Your global git config still has' \
		bash -c "${acRelRun} '${acRel}/cfg/hand.shcl' account list"
	fAssertFail "[dcmf3] account set refuses another user's '~'" \
		bash -c "${acRelRun} '${acRel}/cfg/config.shcl' account set rel path '~nobody/x'"
	fAssertOut "[dcmf4] and says why"  "another user's home folder" \
		bash -c "${acRelRun} '${acRel}/cfg/config.shcl' account set rel path '~nobody/x'"
	## A rule is plain text to gitsby and a pattern to git, so a '[' in one bound a different
	## folder in plain git. Each unbracketed twin is the folder the pattern would have taken.
	local acGlob
	for acGlob in 'lit[x]' litx 'ac[m]e' acme; do
		mkdir -p "${acRel}/trees/${acGlob}/proj" && git init --quiet -b main "${acRel}/trees/${acGlob}/proj"
	done
	local acGlobTrees="${acRel}/trees"; ((isWindows)) && acGlobTrees="$( cd "${acRel}/trees" && pwd -W )"
	printf 'account: glob\n\tpath: "%s/lit[x]"\n\tpathcontains: "ac[m]e"\n\temail: glob@example.com\n' "${acGlobTrees}" > "${acRel}/cfg/glob.shcl"
	fAssert "[dcnnq] plain git applies a folder rule holding '[' to that folder" \
		bash -c ": > '${acRel}/home/.gitconfig' && ${acRelRun} '${acRel}/cfg/glob.shcl' account apply >/dev/null && [[ \"\$(env ${acRelEnv} git -C '${acRel}/trees/lit[x]/proj' config user.email || true)\" == glob@example.com ]]"
	fAssert "[dcnnr] and not to the folder it would match as a pattern" \
		bash -c "[[ -z \"\$(env ${acRelEnv} git -C '${acRel}/trees/litx/proj' config user.email || true)\" ]]"
	fAssert "[dcnns] plain git applies a pathcontains rule holding '[' to that folder" \
		bash -c "[[ \"\$(env ${acRelEnv} git -C '${acRel}/trees/ac[m]e/proj' config user.email || true)\" == glob@example.com ]]"
	fAssert "[dcnnt] and not to the folder that pathcontains would match as a pattern" \
		bash -c "[[ -z \"\$(env ${acRelEnv} git -C '${acRel}/trees/acme/proj' config user.email || true)\" ]]"
	## A token file or key named relative was read from the folder a command ran in, so a file in a
	## cloned repo could pick the token, and ssh read the key from each repo's own folder.
	printf 'secret\n' > "${acRel}/trees/work/proj/tok.txt"
	printf 'account: rk\n\ttokenfile: tok.txt\n\tsshkey: id_work\n\temail: rk@example.com\n' > "${acRel}/cfg/relkey.shcl"
	fAssertOut "[dcnnv] a relative tokenfile in the file is listed as ignored"  'account\[rk\]\.tokenfile \(not an absolute path: tok\.txt\)' \
		bash -c "${acRelRun} '${acRel}/cfg/relkey.shcl' account list"
	fAssertNotOut "[dcnnw] and no token is read from the folder a command runs in"  'token \.\.\.: tok\.txt' \
		bash -c "${acRelRun} '${acRel}/cfg/relkey.shcl' account list"
	fAssert "[dcnnx] a relative sshkey goes into no git config fragment" \
		bash -c "${acRelRun} '${acRel}/cfg/relkey.shcl' account apply >/dev/null && grep -q rk@example.com '${acRel}/cfg/accounts/github.com_rk.gitconfig' && ! grep -qi sshcommand '${acRel}/cfg/accounts/github.com_rk.gitconfig'"
	## 2 accounts sharing a login add their names, and also work's came out as jim_work's own name.
	printf 'account: personal\n\tghaccount: jim\n\temail: p@example.com\naccount: work\n\tghaccount: jim\n\temail: w@example.com\naccount: jim_work\n\temail: jw@example.com\n' > "${acRel}/cfg/samefrag.shcl"
	fAssert "[dfgwf] account apply gives each account its own fragment when an added name is another's" \
		bash -c "${acRelRun} '${acRel}/cfg/samefrag.shcl' account apply >/dev/null && grep -q w@example.com '${acRel}/cfg/accounts/github.com_jim_work_2.gitconfig' && grep -q jw@example.com '${acRel}/cfg/accounts/github.com_jim_work.gitconfig' && grep -q p@example.com '${acRel}/cfg/accounts/github.com_jim_personal.gitconfig'"
	## The plan shows the line as the save writes it, key case, quotes and comment included.
	printf 'account: rk\n\tEmail: "a@b.c"   # work mail\n' > "${acRel}/cfg/planline.shcl"
	fAssertOut "[dfgwg] account set's plan shows the line it writes"  'becomes: Email: "c@d\.e"   # work mail$' \
		bash -c "${acRelRun} '${acRel}/cfg/planline.shcl' account set rk email c@d.e 2>&1"
	: > "${acRel}/cfg/keyset.shcl"
	fAssert "[dcnny] account set writes a relative tokenfile as the file it names from here" \
		bash -c "${acRelRun} '${acRel}/cfg/keyset.shcl' account set rk tokenfile tok.txt >/dev/null && grep -qF -e 'tokenfile: ${acRelProj}/tok.txt' -e 'tokenfile: \"${acRelProj}/tok.txt\"' '${acRel}/cfg/keyset.shcl'"
	fAssertFail "[dcnnz] account set refuses a relative sshkey typed in a folder whose path has a space" \
		bash -c "cd '${ac}/my trees/work' && env ${acRelEnv} '${gitsby}' -q -NoFetch --config '${acRel}/cfg/keyset.shcl' account set rk sshkey id_work"

	## 'apply' is the one command that writes outside the repo you are standing in, and it reported
	## success whatever happened: the truncate error was discarded and every 'git config' exit code
	## ignored. A directory where the fragment file belongs is the cheapest way to fail one write.
	mkdir -p "${ac}/frag/accounts/github.com_bacct.gitconfig" "${ac}/fraghome"
	: > "${ac}/fraghome/.gitconfig"
	cat > "${ac}/frag/config.shcl" <<-EOF
		account.b.path      = ${acCanon}/trees/work
		account.b.ghAccount = bacct
	EOF
	local acFragEnv="${acNoDiscovery} HOME='${ac}/fraghome' GIT_CONFIG_GLOBAL='${ac}/fraghome/.gitconfig' PATH='${ac}/bin:${PATH}'"
	fAssertFail   "[dbfh3] account apply fails when a fragment can't be written" \
		bash -c "cd '${acWork}' && env ${acFragEnv} '${gitsby}' -q -NoFetch --config '${ac}/frag/config.shcl' account apply"
	fAssertNotOut "[dbfh4] and never says it wrote one"  'Wrote ' \
		bash -c "cd '${acWork}' && env ${acFragEnv} '${gitsby}' -q -NoFetch --config '${ac}/frag/config.shcl' account apply 2>&1"
	## It said to check permissions whatever went wrong, and dropped the reason. Windows refuses a
	## write to a folder as access denied, so there the permissions fix is the right one.
	if ((! isWindows)); then
		fAssertOut    "[ddf43] and gives the reason it couldn't"  'Why:  Writing it failed with: is a directory\.' \
			bash -c "cd '${acWork}' && env ${acFragEnv} '${gitsby}' -q -NoFetch --config '${ac}/frag/config.shcl' account apply 2>&1"
		fAssertNotOut "[ddf44] and doesn't blame permissions for it"  'ermission|writable' \
			bash -c "cd '${acWork}' && env ${acFragEnv} '${gitsby}' -q -NoFetch --config '${ac}/frag/config.shcl' account apply 2>&1"
	else
		fSkipBlock "the reason a write failed (not on Windows)"
	fi
	fAssert       "[dbfh5] and wrote no includeIf rule either"  bash -c "! grep -q 'bacct\.gitconfig' '${ac}/fraghome/.gitconfig'"
	## The same for the global config itself: a path under a plain file can't be locked for writing.
	mkdir -p "${ac}/addfail"; : > "${ac}/notadir"
	cat > "${ac}/addfail/config.shcl" <<-EOF
		account.b.path      = ${acCanon}/trees/work
		account.b.ghAccount = bacct
	EOF
	local acAddEnv="${acNoDiscovery} HOME='${ac}/fraghome' GIT_CONFIG_GLOBAL='${ac}/notadir/.gitconfig' PATH='${ac}/bin:${PATH}'"
	fAssertFail   "[dd5ef] account apply fails when the global config can't take a rule" \
		bash -c "cd '${acWork}' && env ${acAddEnv} '${gitsby}' -q -NoFetch --config '${ac}/addfail/config.shcl' account apply"
	## Its lock fails now, ahead of any rule. A rule git refuses is checked further down (2026-11-18).
	fAssertOut    "[dd5eg] and says it couldn't lock the global config"  "Couldn't make the lock beside your global git config\." \
		bash -c "cd '${acWork}' && env ${acAddEnv} '${gitsby}' -q -NoFetch --config '${ac}/addfail/config.shcl' account apply 2>&1"
	fAssertNotOut "[dd5eh] and never says it is done"  'Done\.' \
		bash -c "cd '${acWork}' && env ${acAddEnv} '${gitsby}' -q -NoFetch --config '${ac}/addfail/config.shcl' account apply 2>&1"

	## The fragment names the account and points at the token file, so it is written 0600 - but
	## os.WriteFile only applies a mode when it CREATES the file, so one left readable by an
	## earlier run stayed that way through every re-apply.
	if ((! isWindows)); then
		fAssert "[dbfvv] account apply tightens a fragment left readable by an earlier run" \
			bash -c "chmod 644 '${ac}/home/${confRel}/accounts/github.com_workacct.gitconfig' && cd '${acWork}' && env ${acEnv} '${gitsby}' -q account apply >/dev/null && [[ \"\$(fMode '${ac}/home/${confRel}/accounts/github.com_workacct.gitconfig')\" == 600 ]]"
	else
		fSkipBlock "a fragment left readable (not on Windows)"
	fi

	## apply took its old rules out of the global config one 'git config' at a time, then added
	## the new ones, so a step that failed left too few, and 2 runs at once interleaved theirs. A
	## pathcontains rule goes in first, so one git won't take as a key failed the first add, after
	## every old rule was gone.
	local gl="${ac}/gl"
	local glCanon="${gl}"; mkdir -p "${gl}/home" "${gl}/xhome/.config/git"
	((isWindows)) && glCanon="$( cd "${gl}" && pwd -W )"
	: > "${gl}/home/.gitconfig"
	printf 'account: ga\n\tpath: %s/trees/work\n\temail: ga@example.com\n\naccount: gb\n\tpath: %s/trees/home\n\temail: gb@example.com\n' "${acCanon}" "${acCanon}" > "${gl}/good.shcl"
	cp "${gl}/good.shcl" "${gl}/config.shcl"
	local glEnv="${acNoDiscovery} HOME='${gl}/home' GIT_CONFIG_GLOBAL='${gl}/home/.gitconfig' PATH='${ac}/bin:${PATH}'"
	local glRun="cd '${acWork}' && env ${glEnv} '${gitsby}' -q -NoFetch --config '${gl}/config.shcl' account apply"
	bash -c "${glRun}" >/dev/null 2>&1; cp "${gl}/home/.gitconfig" "${gl}/before"
	printf '\naccount: gn\n\tpathcontains: "x◉NEWLINE◉y"\n\temail: gn@example.com\n' >> "${gl}/config.shcl"
	fAssertFail "[dffzh] account apply fails on a folder rule git won't take as a key"  bash -c "${glRun}"
	fAssert     "[dffzj] and leaves the global git config as it was"  cmp -s "${gl}/before" "${gl}/home/.gitconfig"
	fAssertOut  "[dffzk] and names the rule"  "Couldn't add 'includeIf\.gitdir/i:\*\*/x◉NEWLINE◉y/\*\*\.path'"  bash -c "${glRun}"
	fAssertOut  "[dffzm] and says the global config was kept"  'Kept: Your global git config is as it was\.'  bash -c "${glRun}"
	## git's own lock: apply waits it out, the way 2 applies take turns, then gives up.
	cp "${gl}/good.shcl" "${gl}/config.shcl"; : > "${gl}/home/.gitconfig.lock"
	fAssertFail "[dffzn] account apply refuses while the global git config is locked"  bash -c "${glRun} > '${gl}/locked.out' 2>&1"
	fAssert     "[dffzp] and leaves it as it was"  cmp -s "${gl}/before" "${gl}/home/.gitconfig"
	fAssert     "[dffzq] and names the lock"  grep -qE '^ +Lock: .*/gl/home/\.gitconfig\.lock$' "${gl}/locked.out"
	( cd "${gl}/home" && rm -f .gitconfig.lock )
	fAssert "[dffzr] 2 account applies at once both work, and leave each rule once"  bash -c "
		bad=0
		for i in 1 2 3 4 5 6 7 8 9 10; do
			( ${glRun} ) >/dev/null 2>&1 & p=\$!
			( ${glRun} ) >/dev/null 2>&1 || bad=1
			wait \$p || bad=1
			[[ \$(grep -c 'accounts/' '${gl}/home/.gitconfig') == 2 ]] || bad=1
		done
		((! bad))"
	## 'git config --global' reads only ~/.gitconfig once it's there, while git reads
	## ~/.config/git/config too, so a rule an earlier apply wrote there was never replaced.
	local glXEnv="-u GIT_CONFIG_GLOBAL ${acNoDiscovery} HOME='${gl}/xhome' XDG_CONFIG_HOME='${gl}/xhome/.config' PATH='${ac}/bin:${PATH}'"
	local glXRun="cd '${acWork}' && env ${glXEnv} '${gitsby}' -q -NoFetch --config '${gl}/x.shcl'"
	: > "${gl}/xhome/.config/git/config"
	printf 'account: xa\n\tpath: %s/trees/work\n\tname: Xa Person\n\temail: xa@example.com\n' "${acCanon}" > "${gl}/x.shcl"
	bash -c "${glXRun} account apply" >/dev/null 2>&1
	: > "${gl}/xhome/.gitconfig"
	printf 'account: xb\n\tpath: %s/trees/work\n\temail: xb@example.com\n' "${acCanon}" > "${gl}/x.shcl"
	fAssertPlan "[dffzs] account apply plans to take its old rule out of ~/.config/git/config"  'git config --file .*xhome/\.config/git/config.* --unset-all include[iI]f\.gitdir'  bash -c "${glXRun} account apply"
	fAssert     "[dffzt] and does"  bash -c "grep -q 'accounts/' '${gl}/xhome/.gitconfig' && ! grep -q 'accounts/' '${gl}/xhome/.config/git/config'"
	fAssert     "[dffzv] so the old account's name no longer reaches the folder"  bash -c "[[ -z \"\$(env ${glXEnv} git -C '${acWork}' config user.name || true)\" ]]"
	printf '[includeIf "gitdir/i:./"]\n\tpath = %s/accounts/xa.gitconfig\n' "${glCanon}" >> "${gl}/xhome/.config/git/config"
	fAssertOut  "[dffzw] account list warns about a relative rule left in ~/.config/git/config"  "WARNING: Your global git config still has the rule 'gitdir/i:\./'"  bash -c "${glXRun} account list"
	## The new file is renamed over the old, so a link has to be followed, as git does.
	if ((! isWindows)); then
		mv "${gl}/xhome/.gitconfig" "${gl}/real.gitconfig"; ln -s "${gl}/real.gitconfig" "${gl}/xhome/.gitconfig"; chmod 666 "${gl}/real.gitconfig"
		fAssert "[dffzx] account apply writes through a linked ~/.gitconfig, keeping the link and its mode" \
			bash -c "${glXRun} account apply >/dev/null && [[ -L '${gl}/xhome/.gitconfig' ]] && grep -q 'accounts/' '${gl}/real.gitconfig' && [[ \"\$(fMode '${gl}/real.gitconfig')\" == 666 ]]"
		## git reads a file twice when ~/.config/git/config links to it too, and the second pass
		## took out the rules the first had just written.
		ln -s "${gl}/real.gitconfig" "${gl}/xhome/.config/git/config.link"; mv "${gl}/xhome/.config/git/config.link" "${gl}/xhome/.config/git/config"
		fAssert "[dffzz] and keeps its rules when ~/.config/git/config is the same file" \
			bash -c "${glXRun} account apply >/dev/null && grep -q 'accounts/' '${gl}/real.gitconfig'"
	else
		fSkipBlock "a linked global git config (not on Windows)"
	fi

	## The sshKey value is concatenated into GIT_SSH_COMMAND and into core.sshCommand, and git hands
	## both to a shell - while the config file itself is redirectable by flag and by environment
	## variable. Dropped and reported, because quietly falling back to whatever key ssh picks is how
	## a push goes out as the wrong person.
	cat > "${ac}/badkey.shcl" <<-EOF
		account.bk.path      = ${acCanon}/trees/work
		account.bk.ghAccount = bkacct
		account.bk.sshKey    = /keys/k; touch ${ac}/pwned
	EOF
	fAssertOut    "[dbfh6] an sshKey with shell characters is refused"  'Ignored keys \.+:.*sshkey' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/badkey.shcl' account"
	fAssertNotOut "[dbfh7] and never becomes this folder's key"  '/keys/k' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/badkey.shcl' account"
	fAssert       "[dbfh8] and nothing it named ever ran"  bash -c "[[ ! -e '${ac}/pwned' ]]"

	## An account name becomes a file name under the include directory, so it must not be able to
	## climb out of it. 'account apply' wrote the fragment wherever the name pointed - a name with
	## a couple of '../' in it reached the real '~/.gitconfig' and truncated it.
	cat > "${ac}/traversal.shcl" <<-EOF
		account.ok.path              = ${acCanon}/trees/work
		account.ok.ghAccount         = okacct
		account.../../evil.path      = ${acCanon}/trees/work
		account.../../evil.ghAccount = evilacct
	EOF
	fAssertOut "[db5wm] an account name that climbs out of the include dir is refused"  'Ignored keys \.+:.*evil' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/traversal.shcl' account"
	fAssertNotOut "[db5wn] and never becomes an account"  'evilacct' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -NoFetch -Config '${ac}/traversal.shcl' account"

	## repo url. A local-path origin has no other spelling, so this needs a github.com one - which
	## is never contacted: every check reads or rewrites the URL and nothing else.
	local ru="${work}/$1-repourl"
	git init --quiet -b main "${ru}"
	( cd "${ru}" && echo a > a.txt && git add --all && git commit --quiet -m init && git remote add origin git@github.com:someone/thing.git )
	fAssertOut "[db011] repo url shows the current spelling"  'origin \.+: git@github\.com:someone/thing\.git'  bash -c "cd '${ru}' && '${gitsby}' -q -NoFetch repo url"
	fAssertOut "[db012] and both alternatives"  'as https \.+: https://github\.com/someone/thing\.git'          bash -c "cd '${ru}' && '${gitsby}' -q -NoFetch repo url"
	fAssertPlan "[db013] converting plans the set-url"  'git remote set-url origin https://github\.com/someone/thing\.git'  bash -c "cd '${ru}' && '${gitsby}' -q -NoFetch repo url https"
	fAssert "[db014] and does it"  bash -c "cd '${ru}' && '${gitsby}' -q -NoFetch repo url https >/dev/null && git -C '${ru}' remote get-url origin | grep -qx 'https://github.com/someone/thing.git'"
	fAssertOut "[db015] re-running says there is nothing to do"  'already uses https'  bash -c "cd '${ru}' && '${gitsby}' -q -NoFetch repo url https"
	fAssert "[db016] and back again"  bash -c "cd '${ru}' && '${gitsby}' -q -NoFetch repo url ssh >/dev/null && git -C '${ru}' remote get-url origin | grep -qx 'git@github.com:someone/thing.git'"
	## The bare exit code can't tell a refused transport from a build that never heard of 'repo url'
	## - both exit 1 - so the reason is what pins it.
	fAssertFail "[db017] a transport that isn't one is refused"  bash -c "cd '${ru}' && '${gitsby}' -q -NoFetch repo url ftp"
	## Each build names itself in its own syntax lines, so the pattern has to allow both spellings.
	fAssertOut  "[db32j] and names the two that are"  'Syntax: gitsby(\.ps1)? repo url'  bash -c "cd '${ru}' && '${gitsby}' -q -NoFetch repo url ftp 2>&1"
	## Whoever reads a Syntax: line typed the command wrong, so each placeholder is defined under it.
	fAssertOut  "[dcq73] and says what leaving it off does"  '^  \[https[|]ssh\]  +Switches origin .* Without it'  bash -c "cd '${ru}' && '${gitsby}' -q -NoFetch repo url ftp 2>&1"
	fAssertOut  "[dcq74] repo clone with no URL defines both of its placeholders"  '^  \[directory\]  +The folder'  bash -c "cd '${ru}' && '${gitsby}' -q -NoFetch repo clone 2>&1"
	fAssertOut  "[dcq75] br hotfix with no name says what the name becomes"  '^ +created as hotfix/<name>'  bash -c "cd '${ru}' && '${gitsby}' -q -NoFetch br hotfix 2>&1"
	## A remote with no second spelling must say so rather than invent one, and a repo with no
	## remote at all must say that instead of showing an empty one.
	git init --quiet --bare -b main "${ru}-local.git"
	( cd "${acAway}" && git remote add origin "${ru}-local.git" )
	fAssertOut  "[db018] a non-github origin has no other spelling"  'no other spelling'  bash -c "cd '${acAway}' && '${gitsby}' -q -NoFetch repo url"
	fAssertFail "[db01m] and converting it is refused"                                    bash -c "cd '${acAway}' && '${gitsby}' -q -NoFetch repo url https"
	fAssertOut  "[db32k] for that reason and not another"  'no other spelling'            bash -c "cd '${acAway}' && '${gitsby}' -q -NoFetch repo url https 2>&1"
	fAssertOut  "[df364] and names the origin folder on its own line"  "^  File: ${ru//./\\.}-local\\.git$" \
		bash -c "cd '${acAway}' && '${gitsby}' -q -NoFetch repo url https 2>&1"

	## The nudge to convert. It exists to be seen exactly once per situation that warrants it, so
	## what matters as much as showing it is the two cases where it must stay quiet. Needs a
	## github.com remote inside a matched folder - and a stub ssh, or the identity probe would go
	## to the real github.com. Nothing here contacts anything: every check reads or previews.
	fStub "${ac}/bin/ssh" <<-'EOF'
		#!/usr/bin/env bash
		[[ "$1" == "-G" ]] && { printf 'user git\nhostname github.com\n'; exit 0; }
		exit 255
	EOF
	local acSsh="${ac}/trees/work/sshproj"
	git init --quiet -b main "${acSsh}"
	( cd "${acSsh}" && echo a > a.txt && git add --all && git commit --quiet -m init \
		&& git remote add origin git@github.com:workacct/thing.git )
	fAssertOut "[db01n] an ssh remote whose account has a token is offered the conversion"  "repo url https' switches it"  bash -c "cd '${acSsh}' && env ${acEnv} '${gitsby}' -q -NoFetch status"
	## Was written as a check, but it only ran git - it could not fail and said nothing about gitsby.
	( cd "${acSsh}" && git remote set-url origin https://github.com/workacct/thing.git )
	fAssertNotOut "[db01p] converting it silences the offer"  "repo url https' switches it"  bash -c "cd '${acSsh}' && env ${acEnv} '${gitsby}' -q -NoFetch status"
	## Saying you want ssh is an answer, and answered advice must stop.
	( cd "${acSsh}" && git remote set-url origin git@github.com:workacct/thing.git )
	## Off since 2026-11-07: a v2.1.0 flat file is converted on first read, so the line added is in the SHCL spelling.
	# echo "account.work.protocol = ssh" >> "${ac}/home/${confRel}/config.shcl"
	echo "account.work.protocol: ssh" >> "${ac}/home/${confRel}/config.shcl"
	fAssertNotOut "[db01q] and 'protocol = ssh' silences it too"  "repo url https' switches it"  bash -c "cd '${acSsh}' && env ${acEnv} '${gitsby}' -q -NoFetch status"
	sed -i.bak '/^account\.work\.protocol/d' "${ac}/home/${confRel}/config.shcl" && rm -f "${ac:?}/home/${confRel}/config.shcl.bak"

	## raw passthrough. The promise is that everything after the tool name reaches it untouched,
	## that stdout is the tool's alone, and that the exit code is the tool's too.
	fAssertOut "[db019] raw git returns git's own output"  '^main$'  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' raw git rev-parse --abbrev-ref HEAD 2>/dev/null"
	fAssertNotOut "[db01a] and nothing of ours on stdout"  'Account' bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' raw git rev-parse --abbrev-ref HEAD 2>/dev/null"
	fAssertOut "[db01b] the identity note goes to stderr"  'acting as workacct'  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' raw git rev-parse HEAD 2>&1 >/dev/null"
	fAssertNotOut "[db01c] -q silences it"  'acting as'  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q raw git rev-parse HEAD 2>&1 >/dev/null"
	## --any-identity applies nothing, so there is nobody to be acting as.
	fAssertNotOut "[ddk6e] nor does --any-identity name anybody"  'acting as'  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' --any-identity raw git rev-parse HEAD 2>&1 >/dev/null"
	## The flag most likely to be stolen by our own parser, and the one git uses constantly.
	fAssertOut "[db01d] an option after the tool belongs to the tool"  'acting as'  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' raw git log -q --oneline -1 2>&1"
	## Nonzero alone proves nothing here - a build with no 'raw' at all also exits 1 - so what makes
	## these two mean anything is that the failure is git's own and the refusal is ours.
	fAssertFail "[db01e] the tool's own failure is our exit code"  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q raw git rev-parse --verify nosuchref"
	fAssertOut  "[db32m] and the message is git's, not ours"  'Needed a single revision'  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q raw git rev-parse --verify nosuchref 2>&1"
	fAssert     "[db01f] and its success is too"                   bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q raw git rev-parse --verify HEAD >/dev/null"
	fAssertOut  "[db01g] raw gh reaches gh"  'gho_faketoken'       bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q raw gh auth token --user workacct"
	## A raw under a raw that isn't a loop runs as plain git would: a hook during 'raw git commit',
	## and an alias whose command is 'raw' again. Both were refused once. Nothing of ours is added.
	local rh="${ac}/rawhook"
	git init --quiet -b main "${rh}" && echo a > "${rh}/a.txt" && git -C "${rh}" add a.txt
	printf '#!/bin/sh\n%q raw git symbolic-ref --short HEAD > %q 2>&1\n' "${goBin}" "${rh}.out" > "${rh}/.git/hooks/pre-commit"
	chmod +x "${rh}/.git/hooks/pre-commit"
	git -C "${rh}" config alias.nest "!${goBin} raw git symbolic-ref --short HEAD"
	fAssert    "[de8pg] a hook that runs raw git under raw git commit lets the commit through" \
		bash -c "cd '${rh}' && env ${acEnv} '${goBin}' raw git -c user.name=t -c user.email=t@example.com commit -q -m one"
	fAssert    "[de8ph] and its raw gets git's answer and nothing else"  bash -c "[[ \"\$(cat '${rh}.out')\" == main ]]"
	fAssertOut "[de8pj] an alias that runs raw git under raw git works too"  '^main$'  bash -c "cd '${rh}' && env ${acEnv} '${goBin}' raw git nest"
	## A tool on PATH that leads back to gitsby, by link or by a 'raw <tool>' wrapper, must reach
	## the next one, not loop. Each wrapper quits past 8 starts. With only the link on PATH the
	## build runs directly. No links on Windows.
	if (( ! isWindows )); then
		local rl="${ac}/rawloop" rlTool=""
		# shellcheck disable=SC2016  ## the wrapper expands these, not us
		local rlWrap='#!%s\nn=0; [[ -f %q ]] && read -r n < %q\nn=$(( n + 1 )); echo "${n}" > %q\n(( n > 8 )) && { echo "spawn limit" >&2; exit 99; }\nexec %q raw "${0##*/}" "$@"\n'
		mkdir -p "${rl}/link" "${rl}/wrap" "${rl}/real"
		for rlTool in gh tea glab lazygit tig; do
			ln -sf "${goBin}" "${rl}/link/${rlTool}"  ## the build itself; ${gitsby} is a shim
			if [[ "${rlTool}" != gh ]]; then  ## gh's is the fake in ${ac}/bin
				printf '#!/bin/sh\necho "real %s $*"\n' "${rlTool}" > "${rl}/real/${rlTool}" && chmod +x "${rl}/real/${rlTool}"
			fi
			# shellcheck disable=SC2059  ## one template, two targets
			printf "${rlWrap}" "$(command -v bash)" "${rl}/count" "${rl}/count" "${rl}/count" "${gitsby}" > "${rl}/wrap/${rlTool}"
			chmod +x "${rl}/wrap/${rlTool}"
		done
		## The same gh wrapper with nothing after it, and git: the build itself, since bash isn't on PATH.
		mkdir -p "${rl}/alone"
		ln -sf "$(command -v git)" "${rl}/alone/git"
		# shellcheck disable=SC2059  ## one template, two targets
		printf "${rlWrap}" "$(command -v bash)" "${rl}/count" "${rl}/count" "${rl}/count" "${goBin}" > "${rl}/alone/gh" && chmod +x "${rl}/alone/gh"
		fAssertOut    "[de897] a gh that is gitsby is skipped for the next one on PATH"  'gho_faketoken' \
			bash -c "cd '${acWork}' && env ${acEnv} PATH='${rl}/link:${ac}/bin:${PATH}' '${gitsby}' -q raw gh auth token --user workacct"
		fAssertOut    "[de898] and with no other gh, refused naming the entry"  "Not found in path: gh\\. '.*/rawloop/link/gh' is gitsby itself" \
			bash -c "cd '${acWork}' && env ${acEnv} PATH='${rl}/link' '${goBin}' -q raw gh auth token"
		## Started by a tool's name, it refuses rather than read that tool's arguments as its own.
		mkdir -p "${rl}/named"
		for rlTool in git gh tea tea-cli glab lazygit tig; do
			ln -sf "${goBin}" "${rl}/named/${rlTool}"
			fAssertOut "[debe7] a link to it named ${rlTool} refuses, naming 'raw ${rlTool}'"  "Started as '${rlTool}', which is the name of a tool 'gitsby raw ${rlTool}' runs" \
				bash -c "env ${acEnv} '${rl}/named/${rlTool}' auth status"
		done
		local rlWrapEnv="${acEnv} PATH='${rl}/wrap:${rl}/real:${ac}/bin:${PATH}'"
		fAssertOut    "[de899] a gh wrapper that runs raw gh again reaches the gh after it on PATH"  '^gho_faketoken$' \
			bash -c "cd '${acWork}' && : > '${rl}/count' && env ${rlWrapEnv} '${gitsby}' -q raw gh auth token --user workacct"
		fAssert       "[de89a] and starts the wrapper at most twice, its probe's start included" \
			bash -c "cd '${acWork}' && : > '${rl}/count' && env ${rlWrapEnv} '${gitsby}' -q raw gh auth token --user workacct && (( \$(cat '${rl}/count') <= 2 ))"
		fAssertOut    "[deatd] so does a bare gh, or a script calling one"  '^gho_faketoken$' \
			bash -c "cd '${acWork}' && : > '${rl}/count' && env ${rlWrapEnv} bash -c 'gh auth token --user workacct' 2>/dev/null"
		fAssertOut    "[deate] and with no gh after it, refused naming it"  "Looping: '.*/rawloop/alone/gh' is already running under a 'raw gh' above this one" \
			bash -c "cd '${acWork}' && : > '${rl}/count' && env ${acEnv} PATH='${rl}/alone' '${goBin}' -q raw gh auth token"
		## Unsetting it would bring the loop back.
		fAssertNotOut "[deatf] without saying to unset GITSBY_RAW_ACTIVE"  'Unset|GITSBY_RAW_ACTIVE|spawn limit' \
			bash -c "cd '${acWork}' && : > '${rl}/count' && env ${acEnv} PATH='${rl}/alone' '${goBin}' -q raw gh auth token"
		## gitsby's own gh calls run the wrapper too, and failed behind it as "not logged in".
		fAssert       "[deatg] whoami behind a gh wrapper says what it says without one" \
			bash -c "cd '${acWork}' && : > '${rl}/count' && diff <(env ${rlWrapEnv} '${gitsby}' -NoFetch whoami 2>/dev/null) <(env ${acEnv} '${gitsby}' -NoFetch whoami 2>/dev/null)"
		for rlTool in tea glab lazygit tig; do
			fAssertOut "[de89b] a ${rlTool} that is gitsby is refused too"  "Not found in path: ${rlTool}\\. '.*/rawloop/link/${rlTool}' is gitsby itself" \
				bash -c "cd '${acWork}' && env ${acEnv} PATH='${rl}/link' '${goBin}' -q raw ${rlTool} --version"
			fAssertOut "[de89c] and a ${rlTool} wrapper reaches the ${rlTool} after it"  "^real ${rlTool} --version$" \
				bash -c "cd '${acWork}' && : > '${rl}/count' && env ${rlWrapEnv} '${gitsby}' -q raw ${rlTool} --version"
		done
		## The same for the commands that run a host tool themselves: 'pr' ran the link as
		## 'gh pr list' and printed our own syntax help. git alone sits beside the links.
		mkdir -p "${rl}/git" "${rl}/ghrepo" "${rl}/gitea" "${rl}/create"
		echo c > "${rl}/create/c.txt"
		ln -sf "$(command -v git)" "${rl}/git/git"
		( cd "${rl}/ghrepo" && git init --quiet -b main && git remote add origin https://github.com/someone/repo.git )
		( cd "${rl}/gitea" && git init --quiet -b main && git remote add origin https://gitea.example.com/someone/repo.git )
		fAssertOut    "[death] pr behind a gh wrapper reaches gh's pr list"  '^pr list' \
			bash -c "cd '${rl}/ghrepo' && : > '${rl}/count' && : > '${rl}/ghlog' && env ${rlWrapEnv} FAKE_GH_LOG='${rl}/ghlog' '${gitsby}' -q -NoFetch pr >/dev/null 2>&1; cat '${rl}/ghlog'"
		fAssertOut "[de89w] pr with only a gh that is gitsby is refused naming the entry"  "Not found in path: gh\\. '.*/rawloop/link/gh' is gitsby itself" \
			bash -c "cd '${rl}/ghrepo' && env ${acEnv} PATH='${rl}/link:${rl}/git' '${goBin}' -q -NoFetch pr 2>&1"
		fAssertOut "[de89x] and so is repo create"  "Not found in path: gh\\. '.*/rawloop/link/gh' is gitsby itself" \
			bash -c "cd '${rl}/create' && env ${acEnv} PATH='${rl}/link:${rl}/git' '${goBin}' -q repo create me/proj 2>&1"
		fAssertOut "[de89y] and pr on another host, with only a tea that is gitsby"  "Not found in path: tea\\. '.*/rawloop/link/tea' is gitsby itself" \
			bash -c "cd '${rl}/gitea' && env ${acEnv} PATH='${rl}/link:${rl}/git' '${goBin}' -q -NoFetch pr 2>&1"
	else
		fSkipBlock "a gh on PATH that is gitsby (no links on Windows)"
	fi
	fAssertFail "[db01h] raw with no tool is refused"              bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q raw"
	fAssertOut  "[db32n] and says what it wanted"  'Syntax: gitsby(\.ps1)? raw'  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q raw 2>&1"
	fAssertOut  "[dcq76] and what its arguments are"  '^  <arguments \.\.\.>  +Handed to that tool unchanged'  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q raw 2>&1"
	fAssertFail "[db01j] raw with a tool we don't front is refused" bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q raw rm -rf /"
	fAssertOut  "[db01k] and names the ones it does"  'One of: git, gh, tea, glab, lazygit, tig'  bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q raw curl x 2>&1"
	## Only the passthrough's own scan runs before 'raw', so an option it didn't take left the main
	## parser looking at a command called 'raw' - and it reported "Unknown command 'raw'", naming
	## the one token that was not the problem. These are inert here; being taken is the point.
	local rawOpt=""
	## Off since 2026-11-10 for -Public: an option a command doesn't read is refused, raw included.
	## It is refused by its own name, not as an unknown 'raw', so the point above still holds. df4eh below.
	for rawOpt in "-NoFetch" "-AnyIdentity"; do
		fAssertOut "[db5yb] ${rawOpt} before raw is taken, not blamed"  '^main$' \
			bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q ${rawOpt} raw git rev-parse --abbrev-ref HEAD 2>/dev/null"
	done
	fAssertOut "[df4eh] -Public before raw is refused by its own name"  'public works with repo create\.' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q -Public raw git rev-parse --abbrev-ref HEAD 2>&1"
	## An option that really is unknown must still be refused - and by its own name.
	fAssertOut "[db5yc] an unknown option before raw names itself"  'bogus' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q --bogus raw git status 2>&1"
	## '--' is git's pathspec separator. PowerShell's binder dies on a bare '--', so there it's
	## '`--'. A path that doesn't exist, so only an empty result proves git got it.
	local sep="--"
	fAssertOut    "[db5yd] raw passes a pathspec separator through"  '^init$' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q raw git log --format=%s '${sep}' a.txt 2>/dev/null"
	fAssertNotOut "[db5ye] and it really separates - an absent path lists nothing"  'init' \
		bash -c "cd '${acWork}' && env ${acEnv} '${gitsby}' -q raw git log --format=%s '${sep}' nosuchfile.txt 2>/dev/null"

	## How release.bash reads the changelog, past its commented-out template. Pinned in the
	## source, since running it means cutting a release.
	local relBash="${root}/cicd/release.bash" clMd="${root}/changelog.md"
	fAssertFail "[db6y4] the changelog's template heading can't pass for a real one" \
		grep -qE '^## vNEXT - DATE' "${clMd}"
	## A release commit has the dated heading there instead, and the gate runs on that commit too.
	fAssert "[db6y5] and the real vNEXT section, or the newly cut release, is the first heading below the template" \
		awk '/^-->/{p=1; next} p && /^## /{n = /^## (vNEXT|v[0-9]+\.[0-9]+\.[0-9]+[-.0-9A-Za-z]* - [0-9]{4}-[0-9]{2}-[0-9]{2})$/; exit} END{exit !n}' "${clMd}"
	fAssert "[db6y6] release.bash reads the changelog from past the template" \
		grep -q 'fpChangelogStart' "${relBash}"
	fAssertFail "[db6y7] and retitles by line number, not by first match" \
		grep -qE '0,/\^## vNEXT' "${relBash}"
	## The gate is the one thing a release most depends on. There is one engine now, so what
	## has to hold is simply that the release runs it and stops on a failure.
	fAssert "[db6y8] release.bash runs the pipeline before touching anything" \
		grep -q 'cicd.bash --no-publish' "${relBash}"
	fAssert "[db6y9] and treats a failing pipeline as fatal" \
		grep -q 'The pipeline did not pass' "${relBash}"
	## -y alone is unattended but not quiet, and would print every check line of the phase 1 run.
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssert "[dd5ej] and release.bash -q runs it quiet" \
		grep -qF '((quiet)) && pipeline=("${here}/cicd.bash" --no-publish -q ' "${relBash}"
	## The footer check read two harnesses once, and three pipeline files went a month without an
	## entry. A footer date is written either way.
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssert "[dd5ek] release.bash checks the history footer of every pipeline and installer script" \
		grep -qF 'git diff --name-only "${lastTag}" HEAD -- cicd install.bash install.ps1)' "${relBash}"
	local relFootRe=""
	relFootRe="$(sed -n "s/^[[:space:]]*newest=\"\$(grep -oE '\([^']*\)'.*/\1/p" "${relBash}")"
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssert "[dd5em] and reads a footer date written 20260819 or 2026-08-19, after ## or a .ps1 file's one #" \
		bash -c '[[ -n "$1" ]] && grep -qE "$1" <<< "$2" && grep -qE "$1" <<< "$3" && grep -qE "$1" <<< "$4" && ! grep -qE "$1" <<< "$5"' _ "${relFootRe}" $'##\t- 20260819 JC: x' $'##\t- 2026-08-19 JC: x' '#   - 20260915 JC: x' '#   20260821 JC: x'
	## release.bash took v3.0.0- and v3.0.0rc1, which 'gitsby release' refuses only after the
	## version PR is merged. The two patterns have to take the same versions, with or without the 'v'.
	local goVerRe="" shVerRe=""
	# shellcheck disable=SC2016  ## the backticks are Go's raw string, read as text.
	goVerRe="$(sed -n 's/^[[:space:]]*releaseVerRE = regexp\.MustCompile(`\(.*\)`)$/\1/p' "${root}/src-go/release.go")"
	shVerRe="$(sed -n "s/^RELEASE_VERSION_RE='\(.*\)'\$/\1/p" "${root}/cicd/config.bash")"
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssert "[df4ym] RELEASE_VERSION_RE in config.bash takes the versions releaseVerRE in release.go does" \
		bash -c '[[ -n "$1" && -n "$2" ]] || exit 1; n=0
			for a in "" - . a 0 lock; do for b in "" - . a 0 lock; do for c in "" - . a 0 lock; do
				s="1.2.3${a}${b}${c}"; g=0; h=0; v=0
				[[ "${s}" =~ $1 ]] && g=1; [[ "${s}" =~ $2 ]] && h=1; [[ "v${s}" =~ $2 ]] && v=1
				[[ "${g}${h}${v}" == 000 || "${g}${h}${v}" == 111 ]] || exit 1; n=$((n + g))
			done; done; done; ((n >= 20))' _ "${goVerRe}" "${shVerRe}"
	if [[ "$(uname -s)" != Linux ]]; then
		fSkipBlock "release.bash --dry-run checks (Linux only)"
	else
		## --dry-run end to end, in a clone whose pipeline, build, gh and go are stubs that log. A dry
		## run that took one real step would push, tag or publish, so each step has to be announced in
		## order and none of them may reach a tool. Dated far ahead, so no real footer is newer.
		local rel="${work}/rel" relRc=0 relState="" relStub=""
		local relRepo="${work}/rel/repo" relCalls="${work}/rel/calls.log" relOut="${work}/rel/out.txt"
		mkdir -p "${rel}/bin"
		git init --quiet --bare -b main "${rel}/origin.git"
		git clone --quiet "${rel}/origin.git" "${relRepo}" 2>/dev/null
		mkdir -p "${relRepo}/cicd/utility/include" "${relRepo}/cicd/container/markdownlint" "${relRepo}/src-go"
		printf '%s\n' 'module x' '' 'require example.com/m v1.2.0' > "${relRepo}/src-go/go.mod"
		cp "${root}/cicd/release.bash" "${root}/cicd/config.bash" "${relRepo}/cicd/"
		cp "${root}/cicd/utility/include/image-go.bash" "${root}/cicd/utility/include/safe-rm.bash" "${root}/cicd/utility/include/safe-rm.sh" "${relRepo}/cicd/utility/include/"
		cp "${root}/cicd/container/Dockerfile" "${root}/cicd/container/requirements.txt" "${relRepo}/cicd/container/"
		cp "${root}/cicd/container/markdownlint/package.json" "${root}/cicd/container/markdownlint/package-lock.json" "${relRepo}/cicd/container/markdownlint/"
		fStub "${rel}/stub" <<-EOF
			#!/usr/bin/env bash
			printf '%s\n' "\$(basename "\$0") \$*" >> '${relCalls}'
			if [[ "\$(basename "\$0") \${1:-}" == "go env" ]]; then case "\${2:-}" in GOOS) echo linux ;; GOARCH) echo amd64 ;; esac; fi
			## What a pipeline run does to the tree or to origin, where a check sets one.
			[[ "\$(basename "\$0")" != cicd.bash || ! -x '${rel}/pipeline-hook' ]] || '${rel}/pipeline-hook'
			## A step that fails, where a check sets one.
			[[ ! -x '${rel}/stub-fail' ]] || '${rel}/stub-fail' "\$(basename "\$0")" "\$@" || exit 1
			exit 0
		EOF
		for relStub in cicd/cicd.bash cicd/utility/gen-winres.bash cicd/utility/gen-checksums.bash cicd/utility/macho-universal.bash src-go/gitsby; do cp "${rel}/stub" "${relRepo}/${relStub}"; done
		for relStub in gh go curl; do cp "${rel}/stub" "${rel}/bin/${relStub}"; done
		## Not usable unless docker-ok is there. Then a run starts the command after the image, with
		## the image's variables, in its -w folder.
		fStub "${rel}/bin/docker" <<-EOF
			#!/usr/bin/env bash
			printf '%s\n' "docker \$*" >> '${relCalls}'
			[[ -e '${rel}/docker-ok' ]] || exit 1
			[[ "\${1:-}" == run ]] || exit 0
			vars=(); dir=""
			while ((\$#)); do case "\$1" in -e) vars+=("\$2"); shift 2 ;; -w) dir="\$2"; shift 2 ;; gitsby-cicd:*) shift; break ;; *) shift ;; esac; done
			cd "\${dir}" && exec env "\${vars[@]}" "\$@"
		EOF
		printf '%s\n' '# Changelog' '' '<!--' '## TEMPLATE_vNEXT - DATE' '' '- template' '-->' '' '## vNEXT' '' '- a change' '' '## v1.2.3 - 2090-01-01' '' '- older' > "${relRepo}/changelog.md"
		git -C "${relRepo}" add --all
		GIT_COMMITTER_DATE=2090-01-01T12:00:00Z git -C "${relRepo}" commit --quiet -m init
		git -C "${relRepo}" tag v1.2.3
		git -C "${relRepo}" push --quiet -u origin main v1.2.3 2>/dev/null
		relState="$(fRelState)"
		fRelRun --dry-run
		fAssert "[dd5en] release.bash --dry-run passes on a clean, tagged, pushed clone" \
			bash -c "[[ '${relRc}' == 0 ]] && grep -qF 'Dry run done: v1.2.4 was not released' '${relOut}'"
		## It closed by saying the version was tagged, pushed and released, for steps it only announced.
		fAssert "[dd80t] and doesn't claim to have tagged or released anything" \
			bash -c "! grep -qE 'tagged and pushed|Released v1\.2\.4' '${relOut}'"
		fAssert "[dd5ep] and announces the pipeline, the cross-build at the next version, the tag and the release, in that order" \
			awk '/would: run cicd\/cicd\.bash --no-publish$/{a=NR} /would: cross-build [0-9]+ targets at v1\.2\.4$/{b=NR} /would: gitsby release v1\.2\.4$/{c=NR} /would: gh release create v1\.2\.4 with /{d=NR} END{exit !(a && a < b && b < c && c < d)}' "${relOut}"
		fAssert "[dd5eq] and none of those steps reached a tool" \
			bash -c "grep -qx 'gen-winres.bash --check -q' '${relCalls}' && ! grep -vxE 'gen-winres\.bash --check -q|go env GO(OS|ARCH)' '${relCalls}'"
		fAssert "[dd5er] and HEAD, the tags and origin are as they were"  test "${relState}" = "$(fRelState)"
		fRelRun --dry-run v1.3.0-beta.1
		fAssert "[dd5es] a suffixed version says it publishes as a pre-release" \
			bash -c "[[ '${relRc}' == 0 ]] && grep -qF 'v1.3.0-beta.1 has a suffix, so it publishes as a pre-release.' '${relOut}' && grep -qF 'would: gh release create v1.3.0-beta.1 as a pre-release with ' '${relOut}'"
		## The version check takes a suffix after a dot, and nextVersion reads one as a candidate, but
		## only a dash made a pre-release. v3.0.0.rc1 would have published as a full release.
		fRelRun --dry-run v1.3.0.rc1
		fAssert "[dfhm3] a version suffixed after a dot publishes as a pre-release too" \
			bash -c "[[ '${relRc}' == 0 ]] && grep -qF 'v1.3.0.rc1 has a suffix, so it publishes as a pre-release.' '${relOut}' && grep -qF 'would: gh release create v1.3.0.rc1 as a pre-release with ' '${relOut}'"
		git -C "${relRepo}" tag v1.3.0.rc1
		fRelRun --dry-run
		git -C "${relRepo}" tag -d v1.3.0.rc1 >/dev/null
		fAssert "[dfhm4] and with no version given, it promotes to its plain version as a full release" \
			bash -c "[[ '${relRc}' == 0 ]] && grep -qF 'the next one after v1.3.0.rc1 is v1.3.0' '${relOut}' && grep -qF 'would: gh release create v1.3.0 with ' '${relOut}'"
		## git's tag sort put v1.3.0.rc1 above v1.3.0, so the next version came out as v1.3.0 again.
		git -C "${relRepo}" tag v1.3.0.rc1
		git -C "${relRepo}" tag v1.3.0
		fRelRun --dry-run
		git -C "${relRepo}" tag -d v1.3.0.rc1 v1.3.0 >/dev/null
		fAssert "[dfj8k] and once that release is tagged, the next one bumps past it" \
			bash -c "[[ '${relRc}' == 0 ]] && grep -qF 'the next one after v1.3.0 is v1.3.1' '${relOut}'"
		## Each of these passed, and 'gitsby release' refused it after the pipeline and the merge, or
		## git refused the tag after the release merge.
		local relBad="" relBadOk=1
		for relBad in v1.3.0- v1.3.0. v1.3.0rc1 v1.3.0.lock v1.3.0-a..b; do
			fRelRun --dry-run "${relBad}"
			if [[ "${relRc}" != 1 ]] || ! grep -qF "'${relBad}' is not a vX.Y.Z version." "${relOut}" || grep -qF 'would: run cicd' "${relOut}"; then relBadOk=0; fi
		done
		fAssert "[df4yk] release.bash refuses a version 'gitsby release' or git would, before the pipeline" test "${relBadOk}" = 1
		## v3.0.0-beta.1 stopped at the gated push to main, with the bump already merged. --publish
		## picks up from a tag pushed by hand.
		fRelRun --dry-run --publish v1.2.3
		# shellcheck disable=SC2016  ## the inner shell does the expanding.
		fAssert "[df1mr] release.bash --publish runs on a tag already pushed, and changes nothing" \
			bash -c '[[ "$1" == 0 ]] && grep -qF "Dry run done: v1.2.3 was not released" "$2" && [[ "$3" == "$4" ]]' _ "${relRc}" "${relOut}" "${relState}" "$(fRelState)"
		fAssert "[df1ms] and goes straight to the rebuild and the publish, with no pipeline, cross-build or tag" \
			bash -c "grep -qF 'would: rebuild ' '${relOut}' && grep -qF 'would: gh release create v1.2.3 with ' '${relOut}' && ! grep -qE 'would: (run cicd|cross-build|branch rel-|gitsby release)' '${relOut}'"
		fAssert "[df1mt] and finds the tag's dated changelog section for the release body" \
			bash -c "grep -qF 'would: gh release create v1.2.3 with ' '${relOut}' && ! grep -qF 'No changelog section found' '${relOut}'"
		fRelRun --dry-run --publish v1.2.4
		fAssert "[df1mv] release.bash --publish refuses a version with no tag" \
			bash -c "[[ '${relRc}' != 0 ]] && grep -qF 'there is no tag v1.2.4 here' '${relOut}'"
		## Phase 2's pulls take origin's copy of the branch 'gitsby release' cuts from, so the
		## pipeline ran on one commit and the tag went on another. A pushed feature branch and a
		## main that origin moved past both passed.
		git -C "${relRepo}" checkout --quiet -b feature
		git -C "${relRepo}" push --quiet -u origin feature 2>/dev/null
		fRelRun --dry-run
		fAssert "[df4xt] release.bash refuses to cut from a branch 'gitsby release' doesn't cut from" \
			bash -c "[[ '${relRc}' == 1 ]] && grep -qF \"On 'feature', and a release is cut from 'main'.\" '${relOut}' && ! grep -qF 'Phase 1 OK' '${relOut}'"
		git -C "${relRepo}" checkout --quiet main
		git -C "${relRepo}" push --quiet origin --delete feature 2>/dev/null
		git -C "${relRepo}" branch --quiet -D feature
		git clone --quiet "${rel}/origin.git" "${rel}/other" 2>/dev/null
		echo ahead > "${rel}/other/ahead.txt"
		git -C "${rel}/other" add ahead.txt
		git -C "${rel}/other" commit --quiet -m ahead
		git -C "${rel}/other" push --quiet 2>/dev/null
		fRelRun --dry-run
		fAssert "[df4xv] and refuses when that branch is behind origin's, which it fetches first" \
			bash -c "[[ '${relRc}' == 1 ]] && grep -qF \"Branch 'main' is behind origin's. Pull it, then run again.\" '${relOut}' && ! grep -qF 'Phase 1 OK' '${relOut}'"
		git -C "${relRepo}" pull --quiet --ff-only 2>/dev/null
		## With a dev, the release merges dev into main, so a commit main has and dev doesn't goes
		## into the tag untested.
		git -C "${relRepo}" checkout --quiet -b dev
		git -C "${relRepo}" push --quiet -u origin dev 2>/dev/null
		fRelRun --dry-run
		fAssert "[df4y1] release.bash cuts from dev where the repo has one" \
			bash -c "[[ '${relRc}' == 0 ]] && grep -qF 'Dry run done: v1.2.4 was not released' '${relOut}'"
		## rev-parse --abbrev-ref HEAD said heads/dev beside a tag named dev, so the run refused to cut from dev.
		git -C "${relRepo}" tag dev
		fRelRun --dry-run
		git -C "${relRepo}" tag -d dev >/dev/null
		fAssert "[dfj8q] and the same with a tag named dev" \
			bash -c "[[ '${relRc}' == 0 ]] && grep -qF 'Dry run done: v1.2.4 was not released' '${relOut}'"
		git -C "${rel}/other" pull --quiet --ff-only 2>/dev/null
		echo hotfix > "${rel}/other/hotfix.txt"
		git -C "${rel}/other" add hotfix.txt
		git -C "${rel}/other" commit --quiet -m hotfix
		git -C "${rel}/other" push --quiet 2>/dev/null
		fRelRun --dry-run
		fAssert "[df4y2] and refuses when origin's main has commits dev doesn't" \
			bash -c "[[ '${relRc}' == 1 ]] && grep -qF \"origin's 'main' has commits 'dev' doesn't, which the release merge would take in untested.\" '${relOut}' && ! grep -qF 'Phase 1 OK' '${relOut}'"
		## symbolic-ref --short read origin/HEAD as remotes/origin/main beside a tag named origin/main,
		## so no branch was found and the check above was skipped.
		git -C "${relRepo}" symbolic-ref refs/remotes/origin/HEAD refs/remotes/origin/main
		git -C "${relRepo}" tag origin/main
		fRelRun --dry-run
		git -C "${relRepo}" tag -d origin/main >/dev/null
		git -C "${relRepo}" symbolic-ref --delete refs/remotes/origin/HEAD
		fAssert "[dfj8p] and the same with a tag named origin/main beside origin/HEAD" \
			bash -c "[[ '${relRc}' == 1 ]] && grep -qF \"origin's 'main' has commits 'dev' doesn't, which the release merge would take in untested.\" '${relOut}' && ! grep -qF 'Phase 1 OK' '${relOut}'"
		git -C "${relRepo}" checkout --quiet main
		git -C "${relRepo}" pull --quiet --ff-only 2>/dev/null
		git -C "${relRepo}" push --quiet origin --delete dev 2>/dev/null
		git -C "${relRepo}" branch --quiet -D dev
		## A pipeline file changed since the tag, first with its footer as it was, then with an entry
		## newer than the tag, written the dashed way.
		echo '## fixture' >> "${relRepo}/cicd/config.bash"
		git -C "${relRepo}" add cicd/config.bash
		git -C "${relRepo}" commit --quiet -m 'config edit'
		git -C "${relRepo}" push --quiet 2>/dev/null
		fRelRun --dry-run
		fAssert "[dd5et] a pipeline file changed since the last release with no footer entry is warned about" \
			bash -c "[[ '${relRc}' == 0 ]] && grep -qF 'WARNING: cicd/config.bash has no history entry since v1.2.3 (20900101)' '${relOut}' && ! grep -qF 'WARNING: cicd/release.bash' '${relOut}'"
		printf '##\t\t- 2090-01-02 JC: Fixture.\n' >> "${relRepo}/cicd/config.bash"
		git -C "${relRepo}" add cicd/config.bash
		git -C "${relRepo}" commit --quiet -m 'config footer'
		git -C "${relRepo}" push --quiet 2>/dev/null
		fRelRun --dry-run
		fAssert "[dd5ev] and a dashed footer date newer than the tag answers it" \
			bash -c "[[ '${relRc}' == 0 ]] && grep -qF 'Dry run done: v1.2.4 was not released' '${relOut}' && ! grep -qF 'has no history entry' '${relOut}'"
		## A changed script with no footer at all was passed over without a word. A data file still is.
		printf '#!/usr/bin/env bash\n' > "${relRepo}/cicd/utility/nofoot.bash"
		printf 'x\n' > "${relRepo}/cicd/container/nofoot.txt"
		git -C "${relRepo}" add cicd/utility/nofoot.bash cicd/container/nofoot.txt
		git -C "${relRepo}" commit --quiet -m 'no footer'
		git -C "${relRepo}" push --quiet 2>/dev/null
		fRelRun --dry-run
		fAssert "[df02z] a changed script with no history footer at all is warned about" \
			bash -c "[[ '${relRc}' == 0 ]] && grep -qF 'WARNING: cicd/utility/nofoot.bash has no history footer; add one before releasing.' '${relOut}'"
		fAssert "[df030] and a changed data file with none is passed over" \
			bash -c "! grep -qF 'nofoot.txt' '${relOut}'"
		git -C "${relRepo}" rm --quiet cicd/utility/nofoot.bash cicd/container/nofoot.txt
		git -C "${relRepo}" commit --quiet -m 'no footer gone'
		git -C "${relRepo}" push --quiet 2>/dev/null
		## Past the dry run. Phase 2 read the PR number through a grep that exits 1 on no match, and
		## under set -e that ended the run before the message written for it. The stub prints no URL.
		: > "${relRepo}/src-go/resource_windows_amd64.syso"
		fStub "${relRepo}/src-go/gitsby" <<-EOF
			#!/usr/bin/env bash
			## A pull that brings in a commit, where a check sets one.
			[[ ! -x '${rel}/gitsby-hook' ]] || '${rel}/gitsby-hook' "\$@"
			case "\${2:-}" in
				pr) [[ "\${3:-}" != create ]] || cat '${rel}/pr-url' 2>/dev/null ;;
				release) git tag "\${3:?}" ;;
				raw) mkdir -p '${rel}/published'; for a in "\$@"; do [[ ! -f "\${a}" ]] || cp "\${a}" '${rel}/published/'; done ;;
			esac
			exit 0
		EOF
		git -C "${relRepo}" add --all
		git -C "${relRepo}" commit --quiet -m 'syso and gitsby'
		git -C "${relRepo}" push --quiet 2>/dev/null
		fRelRun -y
		# shellcheck disable=SC2016  ## the inner shell does the expanding.
		fAssert "[ddf3q] release.bash says so when 'pr create' prints no pull URL" \
			bash -c '[[ "$1" == 1 ]] && grep -qF -- "$2" "$3"' _ "${relRc}" "Couldn't read a PR number out of 'pr create' output." "${relOut}"
		git -C "${relRepo}" checkout -q -- .
		## Phase 3, which no dry run reaches. releases/latest can't be reached, and the build's own
		## --version exits 3, and either one ended the run with nothing said. The published binary
		## prints its version and then more than a pipe buffers, which a grep -q reading it would
		## cut off, failing the proof under pipefail.
		echo 'https://github.com/yottacore/gitsby/pull/7' > "${rel}/pr-url"
		mkdir -p "${rel}/served"
		printf '#!/usr/bin/env bash\necho "gitsby v1.2.4 (stand-in)"\nprintf "%%0200000d\\n" 0\n' > "${rel}/served/gitsby-linux-amd64"
		printf 'mac stand-in\n' > "${rel}/served/gitsby-darwin-universal"
		(cd "${rel}/served" && sha256sum gitsby-linux-amd64 gitsby-darwin-universal > SHA256SUMS)
		## The real joiner from here on, fed a Mach-O header for each Mac CPU, the same fixture
		## the joiner's own checks use.
		cp "${root}/cicd/utility/macho-universal.bash" "${relRepo}/cicd/utility/"
		git -C "${relRepo}" add --all
		git -C "${relRepo}" commit --quiet -m 'joiner'
		git -C "${relRepo}" push --quiet 2>/dev/null
		fStub "${rel}/bin/go" <<-'EOF'
			#!/usr/bin/env bash
			case "${1:-}" in
				env) case "${2:-}" in GOOS) echo linux ;; GOARCH) echo amd64 ;; esac ;;
				build) while (($#)); do [[ "$1" != -o ]] || case "${GOOS:-}/${GOARCH:-}" in
					darwin/amd64) printf '%b' '\xcf\xfa\xed\xfe\x07\x00\x00\x01\x03\x00\x00\x00AMD' > "$2" ;;
					darwin/arm64) printf '%b' '\xcf\xfa\xed\xfe\x0c\x00\x00\x01\x00\x00\x00\x00ARM' > "$2" ;;
					*) printf '#!/usr/bin/env bash\necho "gitsby v1.2.4"\nexit 3\n' > "$2"; chmod +x "$2"
						## With REL_PHASE1_TREE set, phase 3's build, outside that tree, makes one file more and one fewer.
						if [[ -n "${REL_PHASE1_TREE:-}" && "${PWD}" != "${REL_PHASE1_TREE}"/* ]]; then
							: > "${2%/*}/gitsby-plan9-386"; [[ "$2" != */gitsby-freebsd-arm64 ]] || rm -f "$2"
						fi ;;
				esac; shift; done ;;
			esac
			exit 0
		EOF
		fStub "${rel}/bin/curl" <<-EOF
			#!/usr/bin/env bash
			out=""; url=""
			while ((\$#)); do case "\$1" in -o|-w) [[ "\$1" != -o ]] || out="\$2"; shift 2 ;; https://*) url="\$1"; shift ;; *) shift ;; esac; done
			[[ "\${out}" != /dev/null && -f '${rel}/served/'"\${url##*/}" ]] || exit 22
			if [[ -n "\${out}" ]]; then cp '${rel}/served/'"\${url##*/}" "\${out}"; else cat '${rel}/served/'"\${url##*/}"; fi
		EOF
		printf '#!/usr/bin/env bash\nexit 0\n' > "${rel}/bin/sleep"; chmod +x "${rel}/bin/sleep"
		fRelRun -y
		fAssert "[ddf3r] release.bash phase 3 runs to the end when releases/latest and the build line can't be read" \
			bash -c "[[ '${relRc}' == 0 ]] && grep -qF \"WARNING: releases/latest resolves to '', not v1.2.4.\" '${relOut}' && grep -qF 'Released v1.2.4' '${relOut}'"
		fAssert "[ddf3s] and its proof reads the whole --version output before matching it" \
			grep -qF 'gitsby-linux-amd64: downloaded, checksum verified, and reports v1.2.4' "${relOut}"
		fAssert "[dee7q] release.bash builds with this box's Go, and says so, where docker isn't usable" \
			bash -c "grep -qxF \"WARNING: docker isn't usable here, so the release builds use this box's Go\" '${relOut}' && grep -qx 'docker info' '${relCalls}' && ! grep -qv '^docker info' <(grep '^docker' '${relCalls}')"
		## macOS is one file for both CPUs, written by the joiner rather than go build.
		printf '%b' '\xcf\xfa\xed\xfe\x07\x00\x00\x01\x03\x00\x00\x00AMD' > "${rel}/mac-amd64"
		printf '%b' '\xcf\xfa\xed\xfe\x0c\x00\x00\x01\x00\x00\x00\x00ARM' > "${rel}/mac-arm64"
		fAssert "[ddf6a] release.bash publishes one executable macOS asset, both Mac builds joined, and none per CPU" \
			bash -c "[[ \"\$(od -An -tx1 -N8 '${rel}/published/gitsby-darwin-universal' | xargs)\" == 'ca fe ba be 00 00 00 02' ]] \
				&& tail -c +16385 '${rel}/published/gitsby-darwin-universal' | head -c 15 | cmp -s - '${rel}/mac-amd64' \
				&& tail -c +32769 '${rel}/published/gitsby-darwin-universal' | cmp -s - '${rel}/mac-arm64' \
				&& [[ -x '${rel}/published/gitsby-darwin-universal' ]] \
				&& ! compgen -G '${rel}/published/gitsby-darwin-[!u]*' >/dev/null && [[ -f '${rel}/published/gitsby-linux-arm64' ]]"
		fAssert "[ddf6b] and its proof checks the macOS asset against SHA256SUMS from a box that can't run it" \
			grep -qF 'gitsby-darwin-universal: downloaded and checksum verified; not run, since this is not a Mac' "${relOut}"
		## The release's changelog section ends with a downloads table, written in phase 2 from the files
		## phase 1 built, and the release body is that section as it stands, then the build line.
		local relDl="https://github.com/yottacore/gitsby/releases/download/v1.2.4" relWant=""
		relWant="$(printf '%s\n' 'OS|amd64|arm64' ':---|:---|:---' \
			"Linux|[gitsby-linux-amd64](${relDl}/gitsby-linux-amd64)|[gitsby-linux-arm64](${relDl}/gitsby-linux-arm64)" \
			"macOS|[gitsby-darwin-universal](${relDl}/gitsby-darwin-universal)|[gitsby-darwin-universal](${relDl}/gitsby-darwin-universal)" \
			"Windows|[gitsby-windows-amd64.exe](${relDl}/gitsby-windows-amd64.exe)|[gitsby-windows-arm64.exe](${relDl}/gitsby-windows-arm64.exe)" \
			"FreeBSD|[gitsby-freebsd-amd64](${relDl}/gitsby-freebsd-amd64)|[gitsby-freebsd-arm64](${relDl}/gitsby-freebsd-arm64)" aligned)"
		fAssert "[ddgk8] release.bash adds a downloads table to the released changelog section, a row per OS and a column per CPU" \
			test "${relWant}" = "$(fRelTable v1.2.4)"
		fAssert "[ddgk9] and puts it at the foot of the section, with the checksums on a line below it" \
			test "$(printf '%s\n' '- a change' '### Downloads' "Checksums: [SHA256SUMS](${relDl}/SHA256SUMS).")" = "$(fRelSection v1.2.4 | grep -v -e '^|' -e '^$')"
		# shellcheck disable=SC2016  ## the inner shell does the expanding.
		fAssert "[ddgka] and the release body is that section word for word, with every published file linked" \
			bash -c '[[ -n "$1" && "$1" == "$(sed "/^---\$/,\$d" "$2"/tmp.*)" ]] && ! grep -q "WARNING: the release notes" "$3"' _ "$(fRelSection v1.2.4)" "${rel}/published" "${relOut}"
		git -C "${relRepo}" checkout -q -- .
		git -C "${relRepo}" tag -d v1.2.4 >/dev/null
		## Where docker works, both builds come from the pipeline's image: phase 1's in the tree, and
		## the published one in the tag's export, mounted at its own path. The proof stays here.
		: > "${rel}/docker-ok"
		fRelRun -y
		rm -f -- "${rel:?}/docker-ok"
		fAssert "[dee7r] release.bash builds phase 1's assets and the published ones with the pipeline image's Go, where docker works" \
			bash -c "[[ '${relRc}' == 0 ]] && grep -qF 'Released v1.2.4' '${relOut}' && grep -qE '^the release builds use the Go in gitsby-cicd:[0-9a-f]{12}\$' '${relOut}' \
				&& awk -v tree='${relRepo}/src-go' '/^docker run / && / nice -n 19 go build / && / -e GOTOOLCHAIN=go[0-9]/ && / gitsby-cicd:[0-9a-f]+ nice / {
					match(\$0, / -w [^ ]+ gitsby-cicd:/); w = substr(\$0, RSTART + 4); sub(/ .*/, \"\", w)
					if (w == tree) p1++; else if (index(\$0, \" -v \" w \":\" w \" \")) p3++ }
					END { exit !(p1 > 0 && p1 == p3) }' '${relCalls}'"
		fAssert "[dee7s] and removes the image's builds a stop left, by the run's label" \
			grep -qE '^docker ps -aq --filter label=dev\.run=release-[0-9]{8}-[0-9]{6}$' "${relCalls}"
		git -C "${relRepo}" checkout -q -- .
		git -C "${relRepo}" tag -d v1.2.4 >/dev/null
		echo 'tampered' > "${rel}/served/gitsby-darwin-universal"
		fRelRun -y
		fAssert "[ddf6c] and warns when the published macOS asset fails its checksum" \
			bash -c "[[ '${relRc}' == 0 ]] && grep -qF 'WARNING: gitsby-darwin-universal did not download and verify from the published release.' '${relOut}'"
		git -C "${relRepo}" checkout -q -- .
		git -C "${relRepo}" tag -d v1.2.4 >/dev/null
		## The table comes from phase 1's files and the upload from phase 3's, so a file only one of
		## them made is named both ways round.
		REL_PHASE1_TREE="${relRepo}" fRelRun -y
		fAssert "[ddgkb] release.bash warns when what it publishes and the notes' downloads table disagree" \
			bash -c "[[ '${relRc}' == 0 ]] && grep -qF \"WARNING: The release notes don't link gitsby-plan9-386, which is being published.\" '${relOut}' && grep -qF \"WARNING: The release notes link gitsby-freebsd-arm64, which isn't being published.\" '${relOut}'"
		git -C "${relRepo}" checkout -q -- .
		git -C "${relRepo}" tag -d v1.2.4 >/dev/null
		## Phase 3 says which release the install line takes, by running the tag's install.bash
		## against the list the stub serves. A beta is taken while no full release has a binary,
		## and passed over for one that does. An older pre-release means a stale list.
		cp "${root}/install.bash" "${relRepo}/"
		git -C "${relRepo}" add install.bash
		git -C "${relRepo}" commit --quiet -m 'installer'
		git -C "${relRepo}" push --quiet 2>/dev/null
		fStub "${rel}/bin/uname" <<-'EOF'
			#!/usr/bin/env bash
			case "${1:-}" in -m) echo x86_64 ;; *) echo Linux ;; esac
		EOF
		printf '#!/usr/bin/env bash\necho "gitsby v1.3.0-beta.1 (stand-in)"\n' > "${rel}/served/gitsby-linux-amd64"
		(cd "${rel}/served" && sha256sum gitsby-linux-amd64 gitsby-darwin-universal > SHA256SUMS)
		local relGo="SHA256SUMS,gitsby-linux-amd64,gitsby-darwin-universal" relOld="gitsby,gitsby.ps1,SHA256SUMS"
		fReleaseList "v1.3.0-beta.1:true:${relGo}" "v1.2.3:false:${relOld}" > "${rel}/served/releases"
		fRelRun -y v1.3.0-beta.1
		fAssert "[ddf9t] release.bash says the install line takes a beta while no full release has a binary" \
			bash -c "[[ '${relRc}' == 0 ]] && grep -qxF 'the install line takes v1.3.0-beta.1' '${relOut}' && ! grep -q 'WARNING: The install line' '${relOut}'"
		git -C "${relRepo}" checkout -q -- .
		git -C "${relRepo}" tag -d v1.3.0-beta.1 >/dev/null
		fReleaseList "v1.3.0-beta.1:true:${relGo}" "v1.2.3:false:${relGo}" > "${rel}/served/releases"
		fRelRun -y v1.3.0-beta.1
		fAssert "[ddf9v] and that it stays on a full release that has one" \
			bash -c "[[ '${relRc}' == 0 ]] && grep -qF 'the install line stays on v1.2.3, a full release with a binary' '${relOut}' && ! grep -q 'WARNING: The install line' '${relOut}'"
		git -C "${relRepo}" checkout -q -- .
		git -C "${relRepo}" tag -d v1.3.0-beta.1 >/dev/null
		fReleaseList "v1.3.0-alpha.1:true:${relGo}" "v1.2.3:false:${relOld}" > "${rel}/served/releases"
		fRelRun -y v1.3.0-beta.1
		fAssert "[ddf9w] and warns when it takes an older pre-release instead" \
			bash -c "[[ '${relRc}' == 0 ]] && grep -qF 'WARNING: The install line takes v1.3.0-alpha.1, neither v1.3.0-beta.1 nor a full release.' '${relOut}'"
		git -C "${relRepo}" checkout -q -- .
		git -C "${relRepo}" tag -d v1.3.0-beta.1 >/dev/null
		## What phase 2 commits and tags has to be what the pipeline tested. A file the pipeline
		## rewrote went into the version PR, and a commit origin gained during the run, or between
		## phase 2's steps, came in with the next pull. Each hook below makes one of those happen.
		local relHead=""
		printf '#!/usr/bin/env bash\necho rewritten >> install.bash\n' > "${rel}/pipeline-hook"; chmod +x "${rel}/pipeline-hook"
		fRelRun -y
		fAssert "[df4xw] release.bash stops before phase 2 when the pipeline left the tree changed" \
			bash -c "[[ '${relRc}' == 1 ]] && grep -qF 'The pipeline left the working tree changed, and the version PR would take that in: install.bash.' '${relOut}' && ! grep -qF 'Phase 2: merge' '${relOut}'"
		git -C "${relRepo}" checkout -q -- .
		git -C "${relRepo}" tag -d v1.2.4 >/dev/null 2>&1 || true
		fStub "${rel}/pipeline-hook" <<-EOF
			#!/usr/bin/env bash
			cd '${rel}/other' && git pull --quiet --ff-only && echo moved >> moved.txt && git add moved.txt && git commit --quiet -m moved && git push --quiet
		EOF
		fRelRun -y
		fAssert "[df4xx] and when origin's branch moved while the pipeline ran" \
			bash -c "[[ '${relRc}' == 1 ]] && grep -qF \"origin's 'main' moved while the pipeline ran\" '${relOut}' && ! grep -qF 'Phase 2: merge' '${relOut}'"
		rm -f -- "${rel:?}/pipeline-hook"
		git -C "${relRepo}" checkout -q -- .
		git -C "${relRepo}" tag -d v1.2.4 >/dev/null 2>&1 || true
		git -C "${relRepo}" pull --quiet --ff-only 2>/dev/null
		relHead="$(git -C "${relRepo}" rev-parse HEAD)"
		## A commit on the branch, at the gitsby step named, as a pull there would bring in.
		fStub "${rel}/gitsby-hook" <<-'EOF'
			#!/usr/bin/env bash
			[[ "${2:-} ${3:-}" == "$(cat "${0%/*}/gitsby-hook-at")" ]] || exit 0
			echo moved >> moved.txt && git add moved.txt && git commit --quiet -m moved
		EOF
		echo 'br create' > "${rel}/gitsby-hook-at"
		fRelRun -y
		fAssert "[df4xy] and stops when 'br create' starts the version branch past the tested commit" \
			bash -c "[[ '${relRc}' == 1 ]] && grep -qF \"origin's 'main' moved past the tested commit, and rel-1.2.4 starts from there.\" '${relOut}' && ! grep -qF 'opened PR' '${relOut}'"
		git -C "${relRepo}" checkout -q -- .
		git -C "${relRepo}" reset --quiet --keep "${relHead}"
		git -C "${relRepo}" tag -d v1.2.4 >/dev/null 2>&1 || true
		echo 'pr ok' > "${rel}/gitsby-hook-at"
		fRelRun -y
		fAssert "[df4xz] and before tagging when the merged branch holds more than the version PR" \
			bash -c "[[ '${relRc}' == 1 ]] && grep -qF \"'main' holds more than PR #7 on the tested commit\" '${relOut}' && [[ -z \"\$(git -C '${relRepo}' tag -l v1.2.4)\" ]]"
		git -C "${relRepo}" checkout -q -- .
		git -C "${relRepo}" reset --quiet --keep "${relHead}"
		git -C "${relRepo}" tag -d v1.2.4 >/dev/null 2>&1 || true
		echo 'release v1.2.4' > "${rel}/gitsby-hook-at"
		fRelRun -y
		fAssert "[df4y0] and before publishing when the tag holds more than the version PR" \
			bash -c "[[ '${relRc}' == 1 ]] && grep -qF 'The v1.2.4 tag holds more than PR #7 on the tested commit.' '${relOut}' && ! grep -qF 'Phase 3: publish' '${relOut}'"
		rm -f -- "${rel:?}/gitsby-hook" "${rel:?}/gitsby-hook-at"
		git -C "${relRepo}" checkout -q -- .
		git -C "${relRepo}" reset --quiet --keep "${relHead}"
		git -C "${relRepo}" tag -d v1.2.4 >/dev/null 2>&1 || true
		## 'br create' pushes the branch as it makes it, and a stop after it said nothing was pushed.
		## Phase 1's stamp is the first, and phase 2's the second.
		fStub "${rel}/stub-fail" <<-EOF
			#!/usr/bin/env bash
			[[ "\${1:-} \${2:-}" == 'gen-winres.bash -q' ]] || exit 0
			(( \$(grep -c '^gen-winres\.bash -q v' '${relCalls}') < 2 ))
		EOF
		fRelRun -y
		rm -f -- "${rel:?}/stub-fail"
		fAssert "[df4yq] release.bash says the version branch is pushed when phase 2 stops after 'br create'" \
			bash -c "[[ '${relRc}' == 1 ]] && grep -qF \"Couldn't stamp the Windows resource; rel-1.2.4 is pushed, with no PR. Delete it, then run again.\" '${relOut}' && ! grep -qF 'opened PR' '${relOut}'"
		git -C "${relRepo}" checkout -q -- .
		git -C "${relRepo}" tag -d v1.2.4 >/dev/null 2>&1 || true
		## A Mac build that isn't Mach-O is refused by the joiner, and that stops phase 1.
		fStub "${rel}/bin/go" <<-'EOF'
			#!/usr/bin/env bash
			case "${1:-}" in
				env) case "${2:-}" in GOOS) echo linux ;; GOARCH) echo amd64 ;; esac ;;
				build) while (($#)); do [[ "$1" != -o ]] || printf 'ELF' > "$2"; shift; done ;;
			esac
			exit 0
		EOF
		relState="$(fRelState)"
		fRelRun -y
		fAssert "[ddf6d] release.bash stops before tagging when the Mac builds won't join" \
			bash -c "[[ '${relRc}' == 1 ]] && grep -qF 'Not a 64-bit Mach-O build' '${relOut}' && grep -qF \"Couldn't build or checksum darwin/universal; nothing has been changed.\" '${relOut}'"
		fAssert "[ddf6e] and leaves HEAD, the tags and origin as they were"  test "${relState}" = "$(fRelState)"
		git -C "${relRepo}" tag -d v1.2.4 >/dev/null 2>&1 || true
		## A head reading the tag list quit at the first line, and git died writing the rest once
		## the list outgrew a pipe. The same lookup sits in gen-winres.bash.
		seq 1 3000 | awk '{print "create refs/tags/v0.0.1-padpadpadpadpadpadpadpadpadpadpadpadpad." $1 " HEAD"}' | git -C "${relRepo}" update-ref --stdin
		fRelRun --dry-run
		fAssert "[ddf3t] release.bash finds the last release among thousands of tags" \
			bash -c "[[ '${relRc}' == 0 ]] && grep -qF 'Phase 1 OK: v1.2.3 -> v1.2.4' '${relOut}'"
		## The patch bump is arithmetic on part of a tag name, so only digits may reach it.
		git -C "${relRepo}" tag v1.3.08
		fRelRun --dry-run
		fAssert "[ddf84] release.bash bumps a patch with a leading zero as decimal" \
			bash -c "[[ '${relRc}' == 0 ]] && grep -qF 'Phase 1 OK: v1.3.08 -> v1.3.9' '${relOut}'"
		git -C "${relRepo}" tag -d v1.3.08 >/dev/null
		git -C "${relRepo}" tag v1.3.0rc1
		fRelRun --dry-run
		fAssert "[ddf85] and refuses to bump a tag whose patch isn't digits" \
			bash -c "[[ '${relRc}' == 1 ]] && grep -qF \"Can't work out the version after v1.3.0rc1\" '${relOut}'"
		git -C "${relRepo}" tag -d v1.3.0rc1 >/dev/null
		## The shcl move sat on a commit pin for weeks, waiting on its tag.
		printf '%s\n' 'module x' '' 'require (' '	example.com/m v1.2.0' '	example.com/n/v3 v3.0.0-20261001214152-b10c2009d36c' ')' > "${relRepo}/src-go/go.mod"
		git -C "${relRepo}" commit --quiet -am 'pin'
		git -C "${relRepo}" push --quiet 2>/dev/null
		fRelRun --dry-run
		fAssert "[deynj] release.bash refuses a go.mod with a module pinned to a commit" \
			bash -c "[[ '${relRc}' == 1 ]] && grep -qF 'pins a module to a commit rather than a tag: example.com/n/v3 v3.0.0-20261001214152-b10c2009d36c' '${relOut}'"
		printf '%s\n' 'module x' '' 'require example.com/m v1.2.0-beta1' > "${relRepo}/src-go/go.mod"
		git -C "${relRepo}" commit --quiet -am 'tag'
		git -C "${relRepo}" push --quiet 2>/dev/null
		fRelRun --dry-run
		fAssert "[deynk] and takes a pre-release tag" \
			bash -c "[[ '${relRc}' == 0 ]] && grep -qF 'Phase 1 OK: v1.2.3 -> v1.2.4' '${relOut}'"
		## Phase 2 writes the downloads table, so one already under vNEXT is stale.
		sed -i 's/^- a change$/- a change\n\n### Downloads\n\n- stale/' "${relRepo}/changelog.md"
		git -C "${relRepo}" commit --quiet -am 'stale table'
		git -C "${relRepo}" push --quiet 2>/dev/null
		relState="$(fRelState)"
		fRelRun --dry-run
		## Compared here: with the thousands of tags above, the state is too long to pass as one argument.
		local relSame=0; if [[ "${relState}" == "$(fRelState)" ]]; then relSame=1; fi
		# shellcheck disable=SC2016  ## the inner shell does the expanding.
		fAssert "[ddgkc] release.bash refuses a vNEXT section that already has a downloads table, and changes nothing" \
			bash -c '[[ "$1" == 1 && "$4" == 1 ]] && grep -qF -- "$2" "$3"' _ "${relRc}" "The changelog's vNEXT section already has a '### Downloads' heading" "${relOut}" "${relSame}"
		git clone --quiet "${relRepo}" "${rel}/winres" 2>/dev/null
		cp "${root}/cicd/utility/gen-winres.bash" "${rel}/winres/cicd/utility/"
		fAssertOut "[ddf3v] and so does gen-winres.bash" 'gen-winres: No icon at assets/gitsby\.ico' \
			bash "${rel}/winres/cicd/utility/gen-winres.bash" -q
		## v1.2.3rc1 made a patch number of 0rc1, and the resource failed to build after the pipeline.
		# shellcheck disable=SC2016  ## the inner shell does the expanding.
		fAssert "[df4yn] gen-winres.bash refuses a version 'gitsby release' or git would, and takes v1.2.3.4" \
			bash -c 'for v in v1.2.3rc1 v1.2.3.lock v1.2.3-; do o="$(bash "$1" -q "${v}" 2>&1)"; [[ "${o}" == *"'"'"'${v}'"'"' is not a vX.Y.Z version."* ]] || exit 1; done
				o="$(bash "$1" -q v1.2.3.4 2>&1)"; [[ "${o}" == *"No icon at assets/gitsby.ico"* ]]' _ "${rel}/winres/cicd/utility/gen-winres.bash"
		## A suffix after a dot went into the patch number: v1.2.3.beta gave "Patch": 3.beta.
		mkdir -p "${rel}/winres/assets" "${rel}/winbin"; : > "${rel}/winres/assets/gitsby.ico"
		printf '\tcopyrightYear = "2026"\n' > "${rel}/winres/src-go/main.go"
		fStub "${rel}/winbin/goversioninfo" <<-EOF
			#!/usr/bin/env bash
			while ((\$# > 1)); do [[ "\$1" != -o ]] || : > "\$2"; shift; done
			cp "\$1" '${rel}/winres.json'
		EOF
		PATH="${rel}/winbin:${PATH}" bash "${rel}/winres/cicd/utility/gen-winres.bash" -q v1.2.3.beta >/dev/null 2>&1 || true
		fAssert "[df4yp] and stamps v1.2.3.beta as 1.2.3, with the suffix only in the strings" \
			bash -c "grep -qF '\"FileVersion\":    { \"Major\": 1, \"Minor\": 2, \"Patch\": 3, \"Build\": 0 }' '${rel}/winres.json' && grep -qF '\"ProductVersion\": \"1.2.3.beta\"' '${rel}/winres.json'"
		## git's tag sort put v1.2.3.rc1 above v1.2.3, so the candidate stamped the resource.
		git -C "${rel}/winres" tag v1.2.3.rc1
		: > "${rel}/winres.json"
		PATH="${rel}/winbin:${PATH}" bash "${rel}/winres/cicd/utility/gen-winres.bash" -q >/dev/null 2>&1 || true
		git -C "${rel}/winres" tag -d v1.2.3.rc1 >/dev/null
		fAssert "[dfj8m] and with no version given, takes the release over its candidate suffixed after a dot" \
			grep -qF '"ProductVersion": "1.2.3"' "${rel}/winres.json"
	fi

	## Phase 3 is the build that gets published, and no dry run reaches it. It compiled the working
	## tree while its comment said the tag, which match only when nothing moved since phase 2.
	# shellcheck disable=SC2016  ## the pins are literal source text.
	local relPinExport='archive "${version}^{commit}" | tar -x -C "${tagTree}"' relPinBuild='"${version}^{commit}")" "${tagTree}"'
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssert "[dd815] release.bash builds the published bytes from an export of the tag" \
		bash -c 'grep -qF -- "$1" "$3" && grep -qF -- "$2" "$3"' _ "${relPinExport}" "${relPinBuild}" "${root}/cicd/release.bash"

	## Recursive removal. demo-repo.bash removes a path someone else named, so it gets real
	## checks; the rest remove only what mktemp gave, pinned in the source. The single quotes look
	## for literal source text.
	local demoRepo="${root}/cicd/utility/demo/demo-repo.bash" rmWork="${work}/rmsafe"
	mkdir -p "${rmWork}/notmine/keep"; echo keepme > "${rmWork}/notmine/keep/file.txt"
	## On the message, not only the exit code: a build that refuses for some unrelated reason
	## later on exits nonzero too, and two of these passed against the unguarded script on
	## that alone.
	fAssertFail "[db70t] demo-repo refuses a root it did not build" \
		bash "${demoRepo}" "${rmWork}/notmine"
	fAssertOut  "[db70v] and says whose directory it is" 'did not build it' \
		bash "${demoRepo}" "${rmWork}/notmine"
	fAssertOut  "[db70w] and leaves that directory untouched" '^keepme$' \
		cat "${rmWork}/notmine/keep/file.txt"
	fAssertOut  "[db70x] demo-repo refuses a relative root"      'plain absolute path' \
		bash "${demoRepo}" relative/path
	fAssertOut  "[db70y] demo-repo refuses a root containing .." 'plain absolute path' \
		bash "${demoRepo}" "${rmWork}/a/../b"
	## Deliberately NOT run: passing '/' to a build that lacks the guard is 'rm -rf /'. It is
	## one clause of the same test the two checks above exercise for real, so it is pinned.
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssert "[db70z] and the same test rejects the filesystem root" \
		grep -qF '"${root}" != "/"' "${demoRepo}"
	## The demo shows the folder rules supplying the commit identity, so one inherited from the
	## shell that renders it must not reach the scenario's steps.
	bash "${demoRepo}" "${rmWork}/demo" >/dev/null 2>&1 || true
	fAssert "[deyt4] the demo's env drops an inherited commit identity" \
		env GIT_AUTHOR_NAME=leak GIT_AUTHOR_EMAIL=leak@example.com GIT_COMMITTER_NAME=leak GIT_COMMITTER_EMAIL=leak@example.com \
		bash -c ". '${rmWork}/demo/demo.env' && [[ -z \"\${GIT_AUTHOR_NAME:-}\${GIT_AUTHOR_EMAIL:-}\${GIT_COMMITTER_NAME:-}\${GIT_COMMITTER_EMAIL:-}\" ]]"
	## Where HOST_TEMP is /tmp, as in the image, the guard won't remove a folder right under it,
	## so a world at /tmp/gitsby-demo was never removed there, and a box without HOST_TEMP stopped
	## at its own leftover one on the next render.
	## The folder is named tmp, as /tmp is, since on macOS the fixture sits under a folder that isn't.
	mkdir -p "${rmWork}/tmp"
	env HOST_TEMP="${rmWork}/tmp" bash "${demoRepo}" "${rmWork}/tmp/gitsby-demo/home" >/dev/null 2>&1 || true
	fAssert "[df4c4] demo-repo --remove takes its world and the folder it sat in" \
		bash -c "env HOST_TEMP='${rmWork}/tmp' bash '${demoRepo}' --remove '${rmWork}/tmp/gitsby-demo/home' && [[ ! -e '${rmWork}/tmp/gitsby-demo' ]]"
	local demoRoot=""
	demoRoot="$(sed -nE 's/^root="\$\{1:-([^}]+)\}"$/\1/p' "${demoRepo}")"
	fAssert "[df4c5] the demo's default world is one the guard removes where HOST_TEMP is /tmp" \
		bash -c "[[ -n '${demoRoot}' ]] && source '${root}/cicd/utility/include/safe-rm.bash' && HOST_TEMP=/tmp APP_NAME=gitsby fSafeRm_Takes '${demoRoot}'"
	fAssert "[df4c6] and every demo scene enters the world where it's built" \
		bash -c "[[ -n '${demoRoot}' ]] && f='${root}/cicd/utility/demo/demo-scenario.toml' && n=\$(grep -c 'demo\.env' \"\${f}\") && (( n > 0 )) && [[ \$(grep -cF '${demoRoot}/demo.env' \"\${f}\") == \"\${n}\" ]]"
	fAssert "[db710] the publish probe's dir is removed on the way out, not only in the happy path" \
		grep -q '_probeDir' "${root}/legacy/bin/gitsby"
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssert "[db711] and its pwsh counterpart tests the path before removing it" \
		grep -q 'if ($probeDir) { Remove-Item' "${root}/legacy/bin/gitsby.ps1"
	## By glob, so a script added later is covered without being listed. A glob that stopped
	## matching is left as written, and fails for not being a file.
	local rmScript
	local -a rmScripts=()
	for rmScript in "${root}"/install.bash "${root}"/cicd/*.bash "${root}"/cicd/utility/*.bash \
	                "${root}"/cicd/utility/include/*.bash "${root}"/cicd/utility/n8git_backup-and-publish "${root}"/cicd/utility/demo/*.bash \
	                "${root}"/legacy/bin/gitsby "${root}"/legacy/install.bash "${root}"/legacy/install-dev.bash; do
		rmScripts+=("${rmScript#"${root}/"}")
	done
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	for rmScript in "${rmScripts[@]}"; do
		fAssert "[db712] ${rmScript} never removes an unguarded variable path" \
			bash -c '[[ -f "$1" ]] && ! grep -qE "$2" "$1"' _ "${root}/${rmScript}" 'rm -[rf]+ +(-- )?"\$\{[a-zA-Z_][a-zA-Z_0-9]*\}'
		## A cd around a mktemp loses the failure and stays where it is, so the scratch path that
		## comes back is the current folder.
		fAssert "[ddgkm] ${rmScript} checks mktemp before changing into what it made" \
			bash -c '[[ -f "$1" ]] && ! grep -qE "$2" "$1"' _ "${root}/${rmScript}" 'cd( --)? +"?\$\(mktemp'
		## A backslash before a dash or a pipe is undefined in a regex. GNU grep 3.8 and up warns
		## about the dash, and BSD grep may read the pipe as alternation. Put '--' before a pattern
		## that starts with a dash, and write a literal pipe as [|].
		fAssert "[dea3d] ${rmScript} has no backslashed dash" \
			bash -c '[[ -f "$1" ]] && ! grep -qE "$2" "$1"' _ "${root}/${rmScript}" '[\]-'
		fAssert "[dea3e] ${rmScript} has no backslashed pipe in a check pattern" \
			bash -c '[[ -f "$1" ]] && ! grep -qE "$2" "$1"' _ "${root}/${rmScript}" '^[[:space:]]*(fAssert[A-Za-z]*|fPlanRan|fGateSays)[[:space:]].*[\][|]'
	done
	## A --help that prints the header from its Purpose line has to spell that line as the header
	## does, or it prints nothing and still exits 0.
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	for rmScript in "${rmScripts[@]}"; do
		grep -qE 'sed -n .?/\^##' "${root}/${rmScript}" 2>/dev/null || continue
		fAssert "[dee92] ${rmScript} --help prints its header from the Purpose line on" \
			bash -c 'out="$(bash "$1" --help </dev/null)" && [[ "${out%%$'"'"'\n'"'"'*}" == *Purpose:* && "${out}" == *Syntax:* ]]' _ "${root}/${rmScript}"
	done
	## This suite's own scratch folder, with mktemp failing for real: TMPDIR is a file. It runs from a
	## folder of its own, and the canary has to survive. The folder named like the suite's empty
	## config file makes a build without the guard fail on its next line and remove the folder at
	## once, rather than run every check in there first.
	local selfRun="${work}/selfrun" selfRc=0
	mkdir -p "${selfRun}/start/no-accounts.shcl"; echo keepme > "${selfRun}/start/canary.txt"; : > "${selfRun}/tmpdir-is-a-file"
	( cd "${selfRun}/start" || exit 97; TMPDIR="${selfRun}/tmpdir-is-a-file" bash "${here}/test.bash" -q ) >/dev/null 2>&1 </dev/null || selfRc=$?
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssert "[ddgkk] test.bash stops when mktemp fails, and leaves the folder it ran from" \
		bash -c '[[ "$1" == 1 && -f "$2/canary.txt" && -d "$2/no-accounts.shcl" ]]' _ "${selfRc}" "${selfRun}/start"
	## The guard on a box with no realpath, or none that takes -e, as on the Mac and BSD boxes.
	local srWork="${work}/saferm" srBin="${work}/saferm-bin" srBash
	srBash="$(command -v bash)"
	mkdir -p "${srWork}/gone/sub" "${srWork}/kept/sub" "${srBin}"; ln -s "$(command -v rm)" "${srBin}/rm"; ln -s "${srWork}/kept" "${srWork}/link"
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssert "[deywq] the guard removes a temp folder with no realpath on PATH, and refuses a link and a path through one" \
		env PATH="${srBin}" APP_NAME="${APP_NAME}" "${srBash}" -c 'source "$1" && fSafeRm "$2/gone" && [[ ! -e "$2/gone" ]] && ! fSafeRm "$2/link" && ! fSafeRm "$2/link/sub" && [[ -d "$2/kept/sub" ]]' _ "${root}/cicd/utility/include/safe-rm.bash" "${srWork}"
	## The copy on the boxes, in POSIX sh: it removes under the stage's folder, and refuses the
	## temp root, a folder right under it, a link, a path through one, and one outside.
	local srRoot="${work}/saferm-sh/root"
	mkdir -p "${srRoot}/stage/old.1/sub" "${srRoot}/stage/kept/sub" "${srRoot}/other"; ln -s "${srRoot}/stage/kept" "${srRoot}/stage/old.link"
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssert "[dez5f] the guard on a Mac or Unix box removes an old tree in the stage's folder, and refuses the rest" \
		env PATH="${srBin}" HOST_TEMP="${srRoot}" APP_NAME=stage "$(command -v sh)" -c '. "$1" && fSafeRm "$2/stage/old.1" && [ ! -e "$2/stage/old.1" ] && ! fSafeRm "$2/stage/old.link" && ! fSafeRm "$2/stage/old.link/sub" && ! fSafeRm "$2/stage" && ! fSafeRm "$2" && ! fSafeRm "$2/stage/../other" && ! fSafeRm /etc/x && ! HOST_TEMP= fSafeRm "$2/stage/kept" && [ -d "$2/stage/kept/sub" ] && [ -d "$2/other" ]' _ "${root}/cicd/utility/include/safe-rm.sh" "${srRoot}"
	## The Windows copy, run by pwsh here with a cmd.exe that removes nothing and writes a line.
	## That line joined the boolean, so remote-tests.bash read a folder still there as removed.
	if ! command -v pwsh >/dev/null 2>&1; then
		fSkipBlock "the Windows guard under pwsh (no pwsh)"
	else
		local srPs="${work}/saferm-ps" srPsOut=""
		mkdir -p "${srPs}/bin" "${srPs}/temp/test_gitsby_20261107-1"
		fStub "${srPs}/bin/cmd.exe" <<-'EOF'
			#!/usr/bin/env bash
			echo "rmdir says hi"
		EOF
		srPsOut="$(env PATH="${srPs}/bin:${PATH}" TEMP="${srPs}/temp" POWERSHELL_TELEMETRY_OPTOUT=1 "${noTty[@]}" pwsh -NoProfile -Command ". '${root}/cicd/utility/include/safe-rm.ps1'; if (-not (fSafeRm '${srPs}/temp/test_gitsby_20261107-1')) { 'left' } else { 'gone' }" </dev/null 2>&1 || true)"
		# shellcheck disable=SC2016  ## the inner shell does the expanding.
		fAssert "[df031] the Windows guard's caller reads a folder rmdir left as a failure, whatever rmdir wrote" \
			bash -c '[[ "$1" == *left* && "$1" == *"would not go"* && "$1" != *gone* ]]' _ "${srPsOut}"
	fi
	## The Bash rules the newer scripts missed: a reason on every disable, errors through the
	## script's helper, and a license line. The installers say the module has shcl to fetch.
	local -a liveScripts=() helperScripts=()
	for rmScript in "${rmScripts[@]}"; do
		[[ "${rmScript}" != legacy/* ]] || continue
		liveScripts+=("${rmScript}")
		case "${rmScript}" in install.bash|cicd/test.bash|cicd/utility/lint-report.bash|cicd/utility/spawn-report.bash|cicd/utility/n8git_backup-and-publish) continue ;; esac
		helperScripts+=("${rmScript}")
	done
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssert "[df033] every shellcheck disable in the linted scripts says why" \
		bash -c 'cd "$1" && [[ -z "$(grep -nE "^[[:space:]]*#[[:space:]]*shellcheck disable=[0-9A-Za-z,]+[[:space:]]*$" "${@:2}")" ]]' _ "${root}" "${liveScripts[@]}"
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssert "[df034] the pipeline scripts' errors go through fDie or fUsage, never a bare echo to stderr" \
		bash -c 'cd "$1" && [[ -z "$(grep -nE "echo .*>&2" "${@:2}")" ]]' _ "${root}" "${helperScripts[@]}"
	## Run on its own, config.bash says so on stderr, with nothing on stdout.
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssert "[df33s] config.bash run directly prints its error to stderr only, and exits 1" \
		bash -c 'rc=0; out="$(bash "$1" 2>"$2")" || rc=$?; [[ "${rc}" == 1 && -z "${out}" ]] && grep -q "meant to be sourced" "$2"' _ "${root}/cicd/config.bash" "${work}/config-direct.err"
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssert "[df3fd] gfs-rotate.bash run directly prints its error to stderr only" \
		bash -c 'rc=0; out="$(bash "$1" 2>"$2")" || rc=$?; [[ "${rc}" != 0 && -z "${out}" ]] && grep -q "meant to be sourced" "$2"' _ "${root}/cicd/utility/include/gfs-rotate.bash" "${work}/gfs-direct.err"
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssert "[df035] every pipeline script and installer has its license line" \
		bash -c 'cd "$1" && [[ -z "$(grep -L "SPDX-License-Identifier" install.bash install.ps1 $(find cicd -type f \( -name "*.bash" -o -name "*.sh" -o -name "*.ps1" -o -name "*.py" \)))" ]]' _ "${root}"
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssert "[df032] the installers no longer call the module dependency-free" \
		bash -c 'cd "$1" && [[ -z "$(grep -n "no dependencies" install.bash install.ps1)" ]]' _ "${root}"
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	for rmScript in "${rmScripts[@]}" cicd/container/Dockerfile; do
		[[ "${rmScript}" == legacy/* || "${rmScript}" == cicd/utility/include/safe-rm.bash ]] && continue
		fAssert "[deywr] ${rmScript} removes a folder only through the guard" \
			bash -c '[[ -f "$1" ]] && ! grep -vE "$3" "$1" | grep -qE "$2"' _ "${root}/${rmScript}" '(^|[^-[:alnum:]_])rm +(-[[:alpha:]]*[rR]|--recursive)' '^[[:space:]]*#|git rm|raw rm'
	done
	## ------------------------------------------------------------------------------------
	## The pipeline itself, after the directive review. Where a check would need a whole run
	## to exercise, it pins the thing in the source and says so.

	## Version-control stamps go into a Go binary by default, and the release builds its assets
	## before it cuts the tag - so the published binaries had the previous revision and
	## nobody, us included, could rebuild them to the checksums we publish.
	fAssert "[dbft0] the build flags keep version control out of the binary" \
		bash -c "grep -q 'buildvcs=false' '${root}/cicd/config.bash'"
	## Built here rather than read off the suite's own binary: that one may have come from a
	## hand-run 'go build', which legitimately has the stamps.
	fAssert "[dbft1] and a build with them has no revision stamp" \
		bash -c "cd '${root}/src-go' && go build -trimpath -buildvcs=false -o '${work}/vcsprobe' . && ! go version -m '${work}/vcsprobe' | grep -q 'vcs\.revision'"
	## Size and start time come first for the binary. One crypto import pulls in Go's FIPS module,
	## whose random generator alone is 32 MiB of BSS, and the data today is about 250 KB. nm counts
	## BSS as D, and reads the probe above, which keeps its symbols.
	fAssert "[df024] the build's data and bss stay under 2 MB" \
		bash -c "go tool nm -size '${work}/vcsprobe' | awk '\$3==\"D\"{s+=\$2} END{exit !(s>0 && s<2000000)}'"
	fAssert "[df025] nothing in the build pulls in Go's crypto module" \
		bash -c "cd '${root}/src-go' && ! grep -q '^crypto/' <<< \"\$(go list -deps .)\""
	## encoding/json was 344 KB of the binary for the 3 fields read from glab.
	fAssert "[df04r] nothing in the build imports encoding/json" \
		bash -c "cd '${root}/src-go' && ! grep -qx 'encoding/json' <<< \"\$(go list -deps .)\""
	## The build number is minutes since 2000, Crockford base32, lower case. Built here with a
	## fixed stamp: the suite's own binary has whatever the last build gave it.
	fAssertOut "[dbshs] a stamped build reports minutes since 2000 in Crockford base32"  '^gitsby v9\.9\.9 build dbd05$' \
		bash -c "cd '${root}/src-go' && go build -ldflags '-X main.version=9.9.9 -X main.buildEpoch=1787000000' -o '${work}/bnprobe' . && '${work}/bnprobe' --version"
	## A number invented from the clock would say the opposite of what a build number means, so
	## an unstamped build reports none rather than one that moves every minute.
	fAssertOut "[dbsht] an unstamped build reports no build number"  '^gitsby v9\.9\.9$' \
		bash -c "cd '${root}/src-go' && go build -ldflags '-X main.version=9.9.9' -o '${work}/bnprobe0' . && '${work}/bnprobe0' --version"
	## Between releases the build number alone doesn't say how old a build is. The date is local, so pin the zone.
	fAssertOut "[debe8] a build past a tag adds the commit's date after the build number"  '^gitsby v9\.9\.9-3-gabc1234-dirty build dbd05 \(2026-08-17\)$' \
		bash -c "cd '${root}/src-go' && go build -ldflags '-X main.version=9.9.9-3-gabc1234-dirty -X main.buildEpoch=1787000000' -o '${work}/bnprobe2' . && TZ=UTC '${work}/bnprobe2' --version"
	## Was the copyright on a line of its own after the build line. --version is that line alone now,
	## and the copyright stays in --help and --about.
	fAssert "[dcnw7] and the build line is all --version prints"  \
		bash -c "[[ \"\$('${work}/bnprobe0' --version; echo .)\" == 'gitsby v9.9.9'\$'\\n'. ]]"
	## release.bash reads the build line back out of the banner for the release notes, and used
	## to cut it at the comma that came before the copyright.
	fAssertFail "[dcnw8] and release.bash no longer cuts the build line at a comma" \
		grep -qF "v[^,]*" "${root}/cicd/release.bash"
	## Taken from the commit rather than the clock, or a published asset could never be rebuilt
	## to its published checksum - the same reason -buildvcs=false is above.
	fAssert "[dbshv] every build site stamps a build number" \
		bash -c "[[ \"\$(grep -c 'main.buildEpoch=' '${root}/cicd/cicd.bash' '${root}/cicd/release.bash' | awk -F: '{t+=\$2} END{print t}')\" == 4 ]]"
	fAssert "[dbshw] the build number comes from the commit, not the clock" \
		bash -c "grep -q 'log -1 --format=%ct' '${root}/cicd/cicd.bash' '${root}/cicd/release.bash'"
	## Phase 1 proves every target still compiles; phase 3 rebuilds them once the tag exists, and
	## those are the bytes that get uploaded. Without the second build the published build number
	## would belong to a commit the tag does not point at.
	fAssert "[dbshx] the release rebuilds its assets from the tagged commit" \
		bash -c "[[ \"\$(grep -c 'fpCrossBuild ' '${root}/cicd/release.bash')\" == 2 ]]"
	fAssert "[dbshy] and the release notes have the build number" \
		bash -c "grep -q 'buildLine' '${root}/cicd/release.bash'"
	fAssert "[dbft2] every build site shares one set of flags" \
		bash -c "[[ \"\$(grep -c 'GO_BUILD_FLAGS\[@\]' '${root}/cicd/cicd.bash' '${root}/cicd/release.bash' | awk -F: '{t+=\$2} END{print t}')\" == 4 ]]"
	## The compiler takes every core by default, in every build and in the eight-target
	## release loop, which makes the machine unusable for the duration.
	fAssert "[dbft3] no build step takes every core" \
		bash -c "cd '${root}' && GITSBY_CICD_CPUS=8 bash -c 'source cicd/config.bash && [[ \"\${cpuCores}\" == 8 && \"\${BUILD_JOBS}\" =~ ^[1-7]\$ ]]'"
	## Per 'Machine use': half the cores rounded down, a quarter on a busy box and for the hard
	## steps, never under 1. A stand-in core count is how the container gets the box's.
	fAssert "[dedq1] the core budget is half the cores, or a quarter when busy or for the hard steps, never under 1" \
		bash -c "cd '${root}' && source cicd/config.bash && for c in '32 0.50 0 16' '32 16.00 0 16' '32 16.01 0 8' '32 1 1 8' '7 3 0 3' '7 3.6 0 1' '3 0.00 0 1' '1 9.00 1 1' '9 x 0 4'; do set -- \${c}; fCpuJobs j \"\$1\" \"\$2\" \"\$3\"; [[ \"\${j}\" == \"\$4\" ]] || exit 1; done; [[ \"\$(GITSBY_CICD_CPUS=12 bash -c 'source cicd/config.bash && echo \"\${cpuCores}\"')\" == 12 ]]"
	fAssert "[dedq2] go test -race, the native fuzzing and its target list, the soak test and CodeQL take the quarter" \
		bash -c "hard=\$(grep -E 'go test -race|go test .*-list .Fuzz|-fuzz \"|GITSBY_SOAK_OUT=|--threads=' '${root}/cicd/cicd.bash' | grep -v '^[[:space:]]*#'); [[ \$(grep -c . <<< \"\${hard}\") -ge 7 ]] && ! grep -v HEAVY_JOBS <<< \"\${hard}\" | grep -q ."
	fAssert "[dedq4] cicd.bash, release.bash and remote-tests.bash run at low priority, and so does what they start" \
		bash -c "cd '${root}' && for f in cicd/cicd.bash cicd/release.bash cicd/remote-tests.bash; do [[ \$(grep -cx 'fLowPriority' \"\${f}\") == 1 ]] || exit 1; done; source cicd/config.bash && fLowPriority && if [[ -r /proc/\$\$/stat ]]; then read -ra n < /proc/\$\$/stat; n=\${n[18]}; else n=\$(ps -o nice= -p \$\$); fi && [[ \"\${n// /}\" == 19 ]] && { ! command -v ionice >/dev/null || ionice -p \$\$ | grep -q idle; }"
	fAssert "[dbft4] no go build call is missing -p"  fBuildSitesCapped
	## Same source, same bytes: the last input-derived stamp dropped, cgo off wherever those flags
	## link, and the release built by the compiler it names.
	fAssert "[dd5ew] the link flags drop the build id"  grep -qE '^GO_LDFLAGS_COMMON=.*-buildid=' "${root}/cicd/config.bash"
	fAssert "[dd5ex] and every build that links with them turns cgo off" \
		bash -c "cgo=\$(cat '${root}/cicd/cicd.bash' '${root}/cicd/release.bash' | grep -v '^[[:space:]]*#' | grep -c 'CGO_ENABLED=0'); ld=\$(cat '${root}/cicd/cicd.bash' '${root}/cicd/release.bash' | grep -v '^[[:space:]]*#' | grep -c 'GO_LDFLAGS_COMMON'); [[ \${ld} -gt 0 && \${cgo} == \${ld} ]]"
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssert "[dd5ey] and the release assets are built by the pinned toolchain" \
		grep -qF 'GOTOOLCHAIN="${GO_RELEASE_TOOLCHAIN}"' "${root}/cicd/release.bash"
	## The hosted Macs take their Go from go.mod, and so does a box's own Go. A pin moved alone would leave them testing on the old one.
	fAssert "[dg27m] and go.mod's go line names the same one" \
		bash -c "pin=\$(sed -n 's/^GO_RELEASE_TOOLCHAIN=\"go\([0-9.]*\)\"\$/\1/p' '${root}/cicd/config.bash'); [[ -n \${pin} ]] && grep -qxF \"go \${pin}\" '${root}/src-go/go.mod'"
	## Go builds for plain x86-64 unless a GOAMD64 in the environment says otherwise, and then
	## a Core 2 Duo or a Phenom II refuses to start it. Every build pins it, the README's too.
	fAssert "[de56v] every build pins plain x86-64, so a Core 2 Duo still runs it" \
		bash -c "sites=\$(cat '${root}/cicd/cicd.bash' '${root}/cicd/release.bash' '${root}/cicd/remote-tests.bash' | grep -v '^[[:space:]]*#' | grep 'CGO_ENABLED=0'); [[ \$(grep -c . <<< \"\${sites}\") -ge 5 ]] && ! grep -v 'GOAMD64=v1' <<< \"\${sites}\" | grep -q . && grep -q '^CGO_ENABLED=0 GOAMD64=v1 go build' '${root}/README.md'"
	## The README promises its recipe gives the published bytes. A flag or stamp it leaves out
	## gives other bytes, as the missing build number did until Code Review 20260909 item 18.
	fAssert "[defqn] and the README's recipe links with the release's flags and build number" fReadmeRecipeMatches
	## Every dogfood dest is a share path or a $HOME expansion. A literal home dir would name
	## an account, and would resolve to nothing on any other box.
	fAssertFail "[dbss7] no dogfood dest hardcodes a home directory" \
		bash -c "grep -qE '\"(/home/|/Users/|C:/Users/)' '${root}/cicd/config.bash'"
	## A .exe would match a Linux ~/.local/bin every run, so the fallback is per-box.
	fAssert "[dbss8] the dogfood fallback only applies to this box's own target" \
		bash -c "grep -q 'DOGFOOD_FALLBACK_DIR' '${root}/cicd/config.bash' && grep -q 'hostGoos' '${root}/cicd/cicd.bash'"
	## --quick skips the fuzz and the gif, which are not the slow part; three cross-builds are.
	## Off since 2026-10-18: each cross-build takes seconds, so --quick dogfoods every target.
	## de4bv below asks the opposite of the run itself.
	# fAssert "[dbft5] --quick narrows the cross-builds too" \
	# 	bash -c "grep -q 'quick).*DOGFOOD_TARGETS=' '${root}/cicd/cicd.bash'"
	## The standard library is linked into every binary, and so is shcl.
	fAssert "[dbft6] the pipeline checks the standard library for known problems" \
		bash -c "grep -q 'govulncheck' '${root}/cicd/cicd.bash'"
	## Every folder with Go tests in it, so a package added later can't go without.
	fAssert "[de54n] each Go package's tests fail on a goroutine left running, through a pinned goleak" \
		bash -c "grep -qE '^[[:space:]]*go\.uber\.org/goleak v[0-9]+\.[0-9]+\.[0-9]+\$' '${root}/src-go/go.mod' && n=0 && while IFS= read -r d; do grep -qE 'goleak\.VerifyTestMain\(m|leakcheck\.Main\(m' \"\${d}\"/*_test.go || exit 1; n=\$((n + 1)); done < <(find '${root}/src-go' -name '*_test.go' -not -path '*/testdata/*' | sed 's|/[^/]*\$||' | sort -u) && ((n > 0))"
	## The suite and the installer run on macOS too, whose find has no format option, so a check
	## built on it finds nothing there and fails, or passes having read nothing.
	fAssert "[dea6f] the suite and the installer ask find for no GNU-only output format" \
		bash -c "! grep -nE '^[^#]*(^|[^[:alnum:]_-])find[[:space:]][^#]*[[:space:]]-f?print[f]' '${root}/cicd/test.bash' '${root}/install.bash'"
	## The hosted Mac workflow (design.md, "Direction decisions"). A tag can be moved under it and
	## a commit can't, and the Go version keeps one home.
	fAssert "[dea4b] every GitHub workflow pins its actions by commit, and takes Go from go.mod" \
		bash -c "shopt -s nullglob; n=0; for f in '${root}'/.github/workflows/*.yml '${root}'/.github/workflows/*.yaml; do n=\$((n + 1)); ! grep -E '^[[:space:]-]*uses:' \"\${f}\" | grep -qvE 'uses:[[:space:]]*[^@[:space:]]+@[0-9a-f]{40}([[:space:]]|\$)' || exit 1; ! grep -qE '^[[:space:]]*go-version:' \"\${f}\" || exit 1; ! grep -q 'actions/setup-go@' \"\${f}\" || grep -qE '^[[:space:]]*go-version-file:[[:space:]]*src-go/go\.mod[[:space:]]*\$' \"\${f}\" || exit 1; done; ((n > 0))"
	if python3 -I -c 'import yaml' >/dev/null 2>&1; then
		fAssert "[dea4c] and each one parses, with triggers and jobs" \
			python3 -I -c 'import glob, sys, yaml; fs = glob.glob(sys.argv[1] + "/.github/workflows/*.y*ml"); ds = [yaml.safe_load(open(f)) for f in fs]; sys.exit(0 if fs and all(isinstance(d, dict) and ("on" in d or True in d) and isinstance(d.get("jobs"), dict) and d["jobs"] for d in ds) else 1)' "${root}"
	else
		fSkipBlock "workflow parse check (needs python3 with PyYAML)"
	fi
	## The backlog gate's count of open review items once read 0 whatever the file held, and
	## would have counted closed ones too. Two of the four here are open, one in each format.
	local blc="${work}/blc"
	mkdir -p "${blc}/cicd/utility"
	cp "${root}/cicd/utility/backlog-check.bash" "${blc}/cicd/utility/"
	git init -q "${blc}"
	printf '%s\n' '- Code Review 20260101 item 1: open' $'\t- Status: Queued' $'\t- Origin: x' \
		'- Code Review 20260101 item 2: closed' $'\t- Status: Closed' $'\t- Origin: x' $'\t- Acceptance signoff: Self-closed: x' $'\t- Closed: 20260101-120000' \
		'- ✅ Code review 20260102' $'\t- 🔘 Code Review 20260102 item 1: open' $'\t\t- Origin: x' \
		$'\t- ✅ Code Review 20260102 item 2: closed' $'\t\t- Origin: x' > "${blc}/backlog.md"
	fAssertOut "[defny] the backlog gate counts the open review items, and only those" '\(2 listed\)$' \
		bash "${blc}/cicd/utility/backlog-check.bash" --backlog "${blc}/backlog.md"
	## The profiling step. A sampling profile would be a flat wall here - this program is
	## blocked on git for all of its wall clock - so what gets measured is how often it forks.
	fAssert "[dbft7] a spawn-count step exists and gates" \
		bash -c "[[ -x '${root}/cicd/utility/spawn-count.bash' ]] && grep -q 'SPAWN_COUNT_CMD' '${root}/cicd/cicd.bash'"
	fAssert "[dbft8] and a kept-build script exists for bisecting against an older one" \
		bash -c "[[ -x '${root}/cicd/utility/keep-build.bash' ]]"
	## Its build number went into an integer variable, which evaluates what it's given.
	local kb="${work}/kb"
	mkdir -p "${kb}/cicd/utility/include" "${kb}/cicd/artifacts/builds"
	cp "${root}/cicd/config.bash" "${kb}/cicd/"
	cp "${root}/cicd/utility/keep-build.bash" "${kb}/cicd/utility/"
	cp "${root}/cicd/utility/include/gfs-rotate.bash" "${root}/cicd/utility/include/safe-rm.bash" "${kb}/cicd/utility/include/"
	fStub "${kb}/cicd/artifacts/builds/build_20260101-000000.gitsby" <<-'EOF'
		#!/bin/sh
		echo "kept build ran"
	EOF
	## --list showed the second line of --version, the build line while a blank came first.
	fStub "${kb}/cicd/artifacts/builds/build_20251231-000000.gitsby" <<-'EOF'
		#!/bin/sh
		echo "gitsby v1.2.3 build dbd05"
	EOF
	fAssertOut "[df05m] and its list names each kept build's version" '^ 2  build_20251231-000000\.gitsby  gitsby v1\.2\.3 build dbd05$' \
		bash "${kb}/cicd/utility/keep-build.bash" --list
	fAssertOut "[ddf86] and it runs a kept build by number" '^kept build ran$' bash "${kb}/cicd/utility/keep-build.bash" --run 1
	# shellcheck disable=SC2016  ## The substitution is the input, for the script to refuse.
	fAssert "[ddf87] and refuses one that isn't digits, without running it" \
		bash -c "out=\$(bash '${kb}/cicd/utility/keep-build.bash' --run 'BASH_VERSINFO[\$(touch ${kb}/ran)0]' 2>&1); [[ \$? == 1 ]] && grep -qF \"isn't a build number\" <<< \"\$out\" && [[ ! -e '${kb}/ran' ]]"
	fAssert "[dbjww] and a pooled-copy runner exists for driving the newest build" \
		bash -c "[[ -x '${root}/cicd/utility/run-latest.ps1' ]]"
	## The copy's name sorts by date, so a culture with another calendar named a 2026 build
	## 2569 and it ran ahead of every later one.
	if ! command -v pwsh >/dev/null 2>&1; then
		fSkipBlock "run-latest.ps1 runs (no pwsh)"
	else
		local rlTree="${work}/runlatest"
		mkdir -p "${rlTree}/cicd/utility" "${rlTree}/src-go" "${rlTree}/home"
		cp "${root}/cicd/utility/run-latest.ps1" "${rlTree}/cicd/utility/"
		fAssertOut "[df06h] and run-latest.ps1 exits 1 with no build to run" '^rc=1$' \
			bash -c "HOME='${rlTree}/home' pwsh -NoProfile -NonInteractive -File '${rlTree}/cicd/utility/run-latest.ps1' >/dev/null 2>&1; echo \"rc=\$?\""
		printf '#!/bin/sh\necho "pooled build ran $*"\n' > "${rlTree}/src-go/gitsby"
		chmod +x "${rlTree}/src-go/gitsby"
		touch -t 202601020304.05 "${rlTree}/src-go/gitsby"
		fAssertOut "[df06j] and it names its copy by the Gregorian date under th-TH" '^gitsby_20260102-030405$' \
			bash -c "[[ \$(HOME='${rlTree}/home' pwsh -NoProfile -NonInteractive -Command \"[cultureinfo]::CurrentCulture = 'th-TH'; & '${rlTree}/cicd/utility/run-latest.ps1' a b\") == 'pooled build ran a b' ]] && ls '${rlTree}/home/.cache/gitsby-runs'"
	fi
	fAssert "[dbjwx] and a spawn report exists for the startup look, marker-gated like lint's" \
		bash -c "[[ -x '${root}/cicd/utility/spawn-report.bash' ]] && grep -q 'spawn-seen' '${root}/cicd/utility/spawn-report.bash'"
	## A head reading the sorted list quit after two lines, and sort died writing the rest once
	## the list outgrew a pipe.
	mkdir -p "${work}/spawnmany"
	(cd "${work}/spawnmany" && touch spawn_20260101-{000001..001000}_padpadpadpadpadpadpadpadpadpadpadpad.tsv)
	fAssertOut "[ddf3x] and it reads a folder of many recordings"  '^COUNTS spawn_20260101-001000_' \
		bash "${root}/cicd/utility/spawn-report.bash" --dir "${work}/spawnmany"
	## A count is used in arithmetic, which runs a $(...) inside the subscript of any array that is
	## set. One folder has that in its newest recording and one in the recording before, and each
	## has to be refused.
	local srBad="${work}/spawnbad"
	mkdir -p "${srBad}/newest" "${srBad}/previous"
	printf 'status\t5\n' > "${srBad}/newest/spawn_20260101-000001.tsv"
	printf 'status\t5\n' > "${srBad}/previous/spawn_20260101-000002.tsv"
	# shellcheck disable=SC2016  ## The fixture's own substitution, left for the script to refuse.
	printf 'status\tBASH_VERSINFO[$(touch %s/ran)0]\n' "${srBad}/newest" > "${srBad}/newest/spawn_20260101-000002.tsv"
	# shellcheck disable=SC2016  ## the $(...) is the bad baseline's text, not for this shell.
	printf 'status\tBASH_VERSINFO[$(touch %s/ran)0]\n' "${srBad}/previous" > "${srBad}/previous/spawn_20260101-000001.tsv"
	fAssert "[ddf4m] and refuses a count that isn't a number, without running it" \
		bash -c "out=\$('${root}/cicd/utility/spawn-report.bash' --dir '${srBad}/newest' 2>&1); [[ \$? == 1 ]] && grep -qF \"spawn_20260101-000002.tsv has 'BASH_VERSINFO[\" <<< \"\$out\" && [[ ! -e '${srBad}/newest/ran' ]]"
	fAssert "[ddf4n] and in the recording it compares against" \
		bash -c "out=\$('${root}/cicd/utility/spawn-report.bash' --dir '${srBad}/previous' 2>&1); [[ \$? == 1 ]] && grep -qF \"spawn_20260101-000001.tsv has 'BASH_VERSINFO[\" <<< \"\$out\" && [[ ! -e '${srBad}/previous/ran' ]]"
	## One macOS dogfood folder serves Macs of both CPUs, so the build there is universal. The
	## fixtures are only a Mach-O header and a few bytes, which is all the joiner reads.
	local fatDir="${work}/macho" fatJoin="${root}/cicd/utility/macho-universal.bash"
	mkdir -p "${fatDir}"
	printf '%b' '\xcf\xfa\xed\xfe\x07\x00\x00\x01\x03\x00\x00\x00AMD' > "${fatDir}/amd64"
	printf '%b' '\xcf\xfa\xed\xfe\x0c\x00\x00\x01\x00\x00\x00\x00ARM' > "${fatDir}/arm64"
	printf 'ELF' > "${fatDir}/elf"
	fAssert "[ddf18] macho-universal.bash joins two Mac builds, each whole on its own 16 KiB boundary" \
		bash -c "'${fatJoin}' '${fatDir}/fat' '${fatDir}/amd64' '${fatDir}/arm64' \
			&& [[ \"\$(od -An -tx1 -N48 '${fatDir}/fat' | xargs)\" == 'ca fe ba be 00 00 00 02 01 00 00 07 00 00 00 03 00 00 40 00 00 00 00 0f 00 00 00 0e 01 00 00 0c 00 00 00 00 00 00 80 00 00 00 00 0f 00 00 00 0e' ]] \
			&& [[ \$(wc -c < '${fatDir}/fat') -eq 32783 ]] \
			&& tail -c +16385 '${fatDir}/fat' | head -c 15 | cmp -s - '${fatDir}/amd64' \
			&& tail -c +32769 '${fatDir}/fat' | cmp -s - '${fatDir}/arm64'"
	fAssertOut "[ddf19] and refuses a build that is not 64-bit Mach-O" 'Not a 64-bit Mach-O build' \
		"${fatJoin}" "${fatDir}/bad" "${fatDir}/amd64" "${fatDir}/elf"
	fAssertOut "[ddf1a] and two builds for one CPU" 'Two builds for one CPU' \
		"${fatJoin}" "${fatDir}/bad" "${fatDir}/arm64" "${fatDir}/arm64"
	fAssert "[ddf1b] dogfood builds macOS universal, and joins it with that script" \
		bash -c "cd '${root}' && source cicd/config.bash && [[ \" \${DOGFOOD_TARGETS[*]} \" == *' darwin/universal '* ]] && grep -q 'macho-universal\.bash' cicd/cicd.bash && [[ ! -e '${fatDir}/bad' ]]"
	## The mode a clone gets, not the one this tree happens to have: a local chmod hid release.bash
	## going out without its executable bit. Every script runs by path but the ones only sourced.
	fAssert "[dd80s] every script that runs by path is committed executable" \
		bash -c "cd '${root}' && git ls-files -s -- '*.bash' '*.ps1' ':!legacy/' ':!cicd/config.bash' ':!cicd/utility/include/' | awk '\$1 != \"100755\" { bad = 1; print \$4 } END { exit bad }'"
	## What a contributor's machine drops beside the files, and nothing the repo tracks.
	fAssert "[dd81e] .gitignore covers OS and editor leftovers, and no tracked file" \
		bash -c "cd '${root}' && git check-ignore -q --no-index .DS_Store && git check-ignore -q --no-index .vscode/x && git check-ignore -q --no-index src-go/x.swp && git check-ignore -q --no-index src-go/gitsby.test && [[ -z \"\$(git ls-files -ci --exclude-standard)\" ]]"
	## A badge the repo grants itself asserts nothing outside the README. Apart from the license
	## and the sponsor links, each one reads what it shows from the repo, the Go version included.
	fAssert "[dd812] the README's badges read what they show from the repo" \
		bash -c "grep -q 'shields\.io/github/go-mod/go-version/yottacore/gitsby?filename=src-go%2Fgo\.mod' '${root}/README.md' && ! grep 'img\.shields\.io/badge/' '${root}/README.md' | grep -vE 'badge/(License|Sponsor|Ko--fi)-'"
	## The step, against a build that starts 3 processes per command and a baseline of none. Needs
	## strace. The stub names its shell by path, since env's PATH walk would count. No strace: a
	## SKIP per command.
	mkdir -p "${work}/scn/cicd/utility/include"
	cp "${root}/cicd/config.bash" "${work}/scn/cicd/"
	cp "${root}/cicd/utility/include/gfs-rotate.bash" "${root}/cicd/utility/include/safe-rm.bash" "${work}/scn/cicd/utility/include/"
	sed 's/command -v strace /command -v no-such-strace /' "${root}/cicd/utility/spawn-count.bash" > "${work}/scn/cicd/utility/spawn-count.bash"
	chmod +x "${work}/scn/cicd/utility/spawn-count.bash"
	fAssert "[defq5] spawn-count.bash with no strace prints SKIP and the test ID for each command, and passes" \
		bash -c "out=\$('${work}/scn/cicd/utility/spawn-count.bash' 2>&1) && n=\$(grep -c '^fMeasure \"' '${root}/cicd/utility/spawn-count.bash') && [[ \$(grep -cE '^  SKIP [0-9a-z]{5} [a-z ]+ \(no strace\)\$' <<< \"\$out\") == \"\${n}\" && \$(grep -c . <<< \"\$out\") == \"\${n}\" ]]"
	if command -v strace >/dev/null 2>&1; then
		local sc="${work}/sc"
		mkdir -p "${sc}/cicd/utility/include" "${sc}/src-go" "${sc}/cicd/artifacts/spawn"
		cp "${root}/cicd/config.bash" "${sc}/cicd/"
		cp "${root}/cicd/utility/spawn-count.bash" "${sc}/cicd/utility/"
		cp "${root}/cicd/utility/include/gfs-rotate.bash" "${root}/cicd/utility/include/safe-rm.bash" "${sc}/cicd/utility/include/"
		fStub "${sc}/src-go/gitsby" <<-'EOF'
			#!/bin/sh
			/bin/sh -c :; /bin/sh -c :; /bin/sh -c :
		EOF
		sed -n 's/^fMeasure "\[[^]]*\] \([^"]*\)".*/\1\t0/p' "${root}/cicd/utility/spawn-count.bash" > "${sc}/cicd/artifacts/spawn/spawn_20260101-000000.tsv"
		fAssert "[dd5ez] spawn-count.bash fails on a command that starts more than its baseline, and records nothing" \
			bash -c "out=\$('${sc}/cicd/utility/spawn-count.bash' -q 2>&1); [[ \$? == 1 ]] && grep -qE '^  FAIL [0-9a-z]{5} status: 0 -> [0-9]+, regressed$' <<< \"\$out\" && [[ \$(ls '${sc}/cicd/artifacts/spawn' | grep -c '^spawn_.*\.tsv\$') == 1 ]]"
		cp -R "${sc}" "${work}/scr"
		fAssert "[dd5f0] and --record accepts the rise as the new baseline" \
			bash -c "'${sc}/cicd/utility/spawn-count.bash' -q --record && [[ \$(ls '${sc}/cicd/artifacts/spawn' | grep -c '^spawn_.*\.tsv\$') == 2 ]]"
		fAssert "[defq4] and says PASS for each rise it records, not FAIL" \
			bash -c "out=\$('${work}/scr/cicd/utility/spawn-count.bash' --record 2>&1) && grep -qE '^  PASS [0-9a-z]{5} status: 0 -> [0-9]+, regressed and recorded\$' <<< \"\$out\" && ! grep -q '^  FAIL ' <<< \"\$out\""
		fAssert "[dd5p5] and without -q prints a verdict and test ID for every command, unchanged ones too" \
			bash -c "out=\$('${sc}/cicd/utility/spawn-count.bash' 2>&1) && [[ \$(grep -cE '^  PASS [0-9a-z]{5} [a-z ]+: [0-9]+\$' <<< \"\$out\") == \$(grep -c '^fMeasure \"' '${root}/cicd/utility/spawn-count.bash') ]]"
		## A limit is the number in the source plus headroom, so --record can't lift it. A copy
		## expecting one, so its limit of three is under the stub's four processes.
		sed 's/^\(fMeasure "\[dbftf\] status" *\)[0-9][0-9]*/\11/' "${root}/cicd/utility/spawn-count.bash" > "${sc}/cicd/utility/spawn-count-low.bash"
		chmod +x "${sc}/cicd/utility/spawn-count-low.bash"
		fAssert "[ddf54] and fails a count over its limit, --record or not, and records nothing" \
			bash -c "was=\$(ls '${sc}/cicd/artifacts/spawn'); out=\$('${sc}/cicd/utility/spawn-count-low.bash' -q --record 2>&1); [[ \$? == 1 ]] && grep -qE '^  FAIL dbftf status: [0-9]+, over its limit of 3 \(expected 1\)\$' <<< \"\$out\" && ! grep -q 'FAIL dbjeq' <<< \"\$out\" && [[ \$(ls '${sc}/cicd/artifacts/spawn') == \"\$was\" ]]"
		## The headroom is the point: one helper more than expected must not fail the gate.
		sed 's/^\(fMeasure "\[dbftf\] status" *\)[0-9][0-9]*/\13/' "${root}/cicd/utility/spawn-count.bash" > "${sc}/cicd/utility/spawn-count-near.bash"
		chmod +x "${sc}/cicd/utility/spawn-count-near.bash"
		fAssert "[ddf82] and passes a count one over its expected one" \
			bash -c "out=\$('${sc}/cicd/utility/spawn-count-near.bash' 2>&1) && grep -qE '^  PASS dbftf status: 4\$' <<< \"\$out\""
		## But names it, and only it, or a rise in our own code sits in the headroom until the next one fails it.
		fAssert "[dfq1m] and names a count over its expected one that the headroom let pass" \
			bash -c "out=\$('${sc}/cicd/utility/spawn-count-near.bash' 2>&1) && grep -qE '^  1 over their expected count, inside the headroom \(dbftf\); ' <<< \"\$out\""
		## A command that stops early starts fewer processes, which would read as a gain.
		cp -R "${sc}" "${work}/scx"
		fStub "${work}/scx/src-go/gitsby" <<-'EOF'
			#!/bin/sh
			/bin/sh -c :; /bin/sh -c :; /bin/sh -c :
			case " $* " in *" whoami "*) exit 1 ;; esac
		EOF
		fAssert "[df4zg] and fails a command that exits nonzero, whatever its count, and records nothing" \
			bash -c "was=\$(ls '${work}/scx/cicd/artifacts/spawn'); out=\$('${work}/scx/cicd/utility/spawn-count.bash' -q 2>&1); [[ \$? == 1 ]] && grep -qE '^  FAIL dbjeq whoami: exited 1, so [0-9]+ is the count of a failed run\$' <<< \"\$out\" && ! grep -q 'FAIL dbftf' <<< \"\$out\" && [[ \$(ls '${work}/scx/cicd/artifacts/spawn') == \"\$was\" ]]"
		## A record from the image an hour ago, in UTC. A run on a box west of UTC is newer, so it's
		## the one left as latest, not named hours before the image's.
		cp -R "${sc}" "${work}/sctz"
		find "${work}/sctz/cicd/artifacts/spawn" -mindepth 1 -delete
		local tzImage; tzImage="$(date -u -d '-1 hour' +%Y%m%d-%H%M%S)"
		sed -n 's/^fMeasure "\[[^]]*\] \([^"]*\)".*/\1\t0/p' "${root}/cicd/utility/spawn-count.bash" > "${work}/sctz/cicd/artifacts/spawn/spawn_${tzImage}.tsv"
		fAssert "[df385] and names its record in UTC, so a run west of UTC is newer than the image's before it" \
			bash -c "TZ='<-08>8' '${work}/sctz/cicd/utility/spawn-count.bash' -q --record && last=\$(ls '${work}/sctz/cicd/artifacts/spawn' | tail -n 1) && [[ \"\${last}\" == spawn_*_latest.tsv && \"\${last}\" > 'spawn_${tzImage}' && \$(ls '${work}/sctz/cicd/artifacts/spawn' | wc -l | tr -d ' ') == 2 ]]"
		## The baseline's counts go into arithmetic, as the report's do.
		# shellcheck disable=SC2016  ## As above, for the script to refuse.
		printf 'status\tBASH_VERSINFO[$(touch %s/ran)0]\n' "${sc}" > "${sc}/cicd/artifacts/spawn/spawn_20991231-000000.tsv"
		fAssert "[ddf4p] and refuses a baseline count that isn't a number, without running it or recording" \
			bash -c "was=\$(ls '${sc}/cicd/artifacts/spawn'); out=\$('${sc}/cicd/utility/spawn-count.bash' -q 2>&1); [[ \$? == 1 ]] && grep -qF \"spawn_20991231-000000.tsv has 'BASH_VERSINFO[\" <<< \"\$out\" && [[ ! -e '${sc}/ran' ]] && [[ \$(ls '${sc}/cicd/artifacts/spawn') == \"\$was\" ]]"
	else
		fSkipBlock "spawn-count regression checks (no strace)"
	fi
	## -q reached the publisher and nothing else, so an unattended run still printed every one
	## of 900-odd check lines and buried every stage header.
	local qHarness=""
	for qHarness in test fuzz parity; do
		fAssert "[dbft9] cicd/${qHarness}.bash accepts -q"  bash -c "grep -q -- '-q|--quiet) quiet=1' '${root}/cicd/${qHarness}.bash'"
	done
	fAssert "[dbfta] and the engine hands it on"  bash -c "grep -q 'harnessQuiet' '${root}/cicd/cicd.bash'"
	## The lint summary matched the suites' own check labels - several of which contain the
	## words "warning" and "error", because that is what those checks are about.
	local lrLog="${work}/lint-report"; mkdir -p "${lrLog}"
	{
		echo "  PASS aaaaa and raises no shell error of its own"
		echo "  PASS aaaab the offline warning names its branch"
		echo "[ OK: gofmt + go vet clean ]"
		echo "passed: 649, failed: 0"
	} > "${lrLog}/run_20260819-000000.log"
	fAssertOut "[dbftb] the lint summary calls a clean run clean"  'CLEAN' \
		bash -c "'${root}/cicd/utility/lint-report.bash' --file '${lrLog}/run_20260819-000000.log'"
	fAssertOut "[dbftc] and still reports a real finding"  'warning line' \
		bash -c "printf 'file.sh:3:1: SC2086 warning: quote this\n' > '${lrLog}/run_20260819-000001.log'; '${root}/cicd/utility/lint-report.bash' --file '${lrLog}/run_20260819-000001.log'"
	## Then it matched the publish stage's archive listing, which names src-go/errors.go.
	fAssertOut "[dcnw9] and a file named errors in the archive listing is not a finding"  'CLEAN' \
		bash -c "printf 'Adding    .././github/src-go/errors.go     7%%  OK \nall errors reported\n' > '${lrLog}/run_20260819-000002.log'; '${root}/cicd/utility/lint-report.bash' --file '${lrLog}/run_20260819-000002.log'"
	## One line in each tool's format, so narrowing the match can't quietly drop a tool.
	{
		echo "[ WARNING: staticcheck skipped (not installed) ]"
		echo "  ^-- SC2086 (info): Double quote to prevent globbing and word splitting."
		echo "README.md:12:3 MD009/no-trailing-spaces Trailing spaces"
		echo "./main.go:12:3: printf format %d has arg of wrong type"
		echo "Vulnerability #1: GO-2025-3750"
		echo "PSAvoidUsingWriteHost  Warning   install.ps1  12  File uses Write-Host."
		echo '  File "cicd/utility/demo/gen-demo-gif.py", line 12'
	} > "${lrLog}/run_20260819-000003.log"
	fAssertOut "[dcnwa] and each tool's own format is reported"  '\(7 warning line' \
		bash -c "'${root}/cicd/utility/lint-report.bash' --file '${lrLog}/run_20260819-000003.log'"
	printf '%s\n' '  PASS aaaaa says WARNING: when it should' '  FAIL aaaab main.go:12:3: names a file' '  SKIP aaaac SC2086 (needs pwsh)' > "${lrLog}/run_20260819-000004.log"
	fAssertOut "[defq2] and a PASS, FAIL or SKIP line that quotes one is not a finding"  'CLEAN' \
		bash -c "'${root}/cicd/utility/lint-report.bash' --file '${lrLog}/run_20260819-000004.log'"

	## The suites' own line helpers, lifted out of each script and run on their own.
	fSuiteLines(){ local f="$1" bad="fFail"; [[ "${f}" != *parity.bash ]] || bad="fBad"
		bash -c "fEcho_Clean(){ printf '%s\n' \"\$*\"; }; declare -i quiet=0 pass=0 fail=0 skips=0
			$(grep -E '^(fTestLine|fOk|fFail|fBad|fSkip)\(\)' "${f}")
			fOk '[aaaaa] one two'; ${bad} '[aaaab] three: crashed (exit 2)'; fOk 'no id [aaaac] here'
			! declare -F fSkip >/dev/null || fSkip \"[aaaad] needs pwsh (Linux only)\"" ;}
	fSuiteLinesAre(){ local f="" want=""; want="$(printf '%s\n' '  PASS aaaaa one two' '  FAIL aaaab three: crashed (exit 2)' '  PASS no id [aaaac] here')"
		for f in test fuzz parity; do [[ "$(fSuiteLines "${root}/cicd/${f}.bash" | sed -n 1,3p)" == "${want}" ]] || return 1; done ;}
	fAssert "[defpy] test.bash, fuzz.bash and parity.bash print PASS or FAIL, the test's ID, then its label"  fSuiteLinesAre
	fSuiteSkips(){ local f=""; for f in test fuzz; do [[ "$(fSuiteLines "${root}/cicd/${f}.bash" | tail -n 1)" == '  SKIP aaaad needs pwsh (Linux only)' ]] || return 1; done ;}
	fAssert "[defpz] and test.bash and fuzz.bash print SKIP, the ID, then why"  fSuiteSkips
	## A block a box can't run names each test in it once, nested blocks too, and no test outside
	## it. The helpers run in a script of their own, so the block they read is that script's.
	local skipFix="${work}/skip-block.bash"
	# shellcheck disable=SC2016  ## the fixture's own expansions.
	{ printf '%s\n' 'fEcho_Clean(){ printf "%s\n" "$*"; }' 'declare -i skips=0'; declare -f fTestLine fSkip fBlockIds fSkipBlock
		printf '%s\n' 'fCheck(){ :; }' 'fCheckToo(){ :; }' 'fCheck "[aaaaa] before"' 'if true; then' '	fSkipBlock "why one"' 'else' '	fCheck "[aaaab] one"' '	if y; then' '		fCheckToo "[aaaac] two"' '	fi' '	fCheck "[aaaab] one again"' 'fi' \
			'if false; then' '	fCheck "[aaaad] three" x' 'else' '	fSkipBlock "why two"' 'fi' 'fCheck "[aaaae] after"' 'echo "${skips}"'; } > "${skipFix}"
	fSkipFixLines(){ [[ "$(bash "${skipFix}")" == "$(printf '%s\n' '  SKIP aaaab why one' '  SKIP aaaac why one' '  SKIP aaaad why two' 3)" ]] ;}
	fAssert "[defq0] a skipped block gives a SKIP for each test in it, whichever branch skips"  fSkipFixLines
	fEveryBlockSkips(){ local n=""; while IFS=: read -r n _; do [[ -n "$(fBlockIds "${root}/cicd/test.bash" "${n}")" ]] || return 1; done < <(grep -n '^[[:space:]]*fSkipBlock "' "${root}/cicd/test.bash") ;}
	fAssert "[defq1] and every one in this suite names at least one test"  fEveryBlockSkips
	## A block behind a probe of the box, with no else, dropped its tests from the count with no
	## SKIP where the probe failed. The line of each such block that skips nothing. An else arm
	## with tests of its own is that box's form of the check, so it counts.
	fUnskippedBlocks(){ awk -v probe='hasPty|command -v |isWindows|isMac|canNoTty|shNoTty|-w /usr/local/bin|ln -s |/proc/self/mem|date -u -d|OSTYPE|id -u' '
		{ line[NR] = $0; match($0, /^\t*/); tabs[NR] = RLENGTH }
		END {
			for (s = 1; s <= NR; s++) {
				k = tabs[s]; c = substr(line[s], k + 1)
				if (c !~ /^if .*; then/ || c !~ probe || c ~ /;[[:space:]]*fi([[:space:];]|$)/) continue
				tests = 0; covered = 0; inElse = 0
				for (e = s + 1; e <= NR; e++) {
					if (tabs[e] == k && substr(line[e], k + 1) ~ /^fi([[:space:];]|$)/) break
					if (tabs[e] == k && substr(line[e], k + 1) ~ /^(else|elif)/) inElse = 1
					if (tabs[e] == k + 1 && substr(line[e], k + 2) ~ /^fSkip(Block)? "/) covered = 1
					if (line[e] !~ /^[[:space:]]*#/ && line[e] ~ /f[A-Za-z]+[[:space:]]+"\[[0-9A-Za-z]+\] /) { tests = 1; if (inElse) covered = 1 }
				}
				if (tests && !covered) { print s; bad = 1 }
			}
			exit bad
		}' "$1" ;}
	printf '%s\n' 'if ((hasPty)); then' '	fCheck "[aaaaa] one"' 'fi' 'if command -v pwsh >/dev/null 2>&1; then' '	fCheck "[aaaab] two"' 'else' '	fSkipBlock "no pwsh"' 'fi' \
		'if ((isMac)); then' '	fCheck "[aaaac] three"' 'else' '	fCheck "[aaaad] four"' 'fi' 'if ((isWindows)); then x; fi' > "${work}/skip-probe.bash"
	fProbeFixFlags(){ [[ "$(fUnskippedBlocks "${work}/skip-probe.bash")" == 1 ]] ;}
	fAssert "[df4zv] a block behind a probe of the box with no SKIP is found, and one with a SKIP or an else of its own isn't"  fProbeFixFlags
	fAssert "[df4zw] and every such block in this suite skips its tests where the box can't run them"  fUnskippedBlocks "${root}/cicd/test.bash"
	## The Go test lines cicd.bash and remote-tests.bash print, from a log and the IDs in the source.
	mkdir -p "${work}/gtl"
	printf 'package x\n\nfunc TestA(t *testing.T) { // [aaaaa]\n}\nfunc TestB(t *testing.T) { // [aaaab]\n}\n' > "${work}/gtl/x_test.go"
	printf '%s\n' '=== RUN   TestA' '--- PASS: TestA (0.00s)' '    --- PASS: TestA/sub (0.00s)' '--- FAIL: TestB (0.01s)' '--- SKIP: TestC (0.00s)' > "${work}/gtl/go.log"
	fAssert "[defq3] Go test lines say PASS, FAIL or SKIP, then the ID, then the test, and nothing for a subtest" \
		bash -c "source '${root}/cicd/utility/include/go-test-lines.bash'; [[ \"\$(fGoTestLines '${work}/gtl/go.log' '${work}/gtl')\" == \"\$(printf '%s\n' '  PASS aaaaa TestA' '  FAIL aaaab TestB' '  SKIP TestC')\" ]]"
	## The backlog gate, the real script in a repo of its own with no integration branch, so only
	## the Origin rule runs. Its count read 0 whatever the backlog held: '\t' in a quoted -E
	## pattern is not a tab.
	local bl="${work}/bl"
	mkdir -p "${bl}/cicd/utility" "${bl}/project"
	cp "${root}/cicd/utility/backlog-check.bash" "${bl}/cicd/utility/"
	git init --quiet "${bl}"
	printf '# Backlog\n\n## Open\n\n\t- 🔘 Code Review 20260101 item 1: x\n\t\t- Origin: y\n\t- 🔘 Code Review 20260101 item 2: x\n\t\t- Origin: y\n\t- ✅ Code Review 20260101 item 3: x\n\t\t- Origin: y\n' > "${bl}/project/backlog.md"
	printf '# Backlog\n\n\t- 🔘 Code Review 20260101 item 1: x\n\t\t- Origin: y\n\t- 🔘 Code Review 20260101 item 4: x\n\t\t- Why: z\n' > "${bl}/project/no-origin.md"
	fAssertOut "[dd5f1] the backlog gate counts the open review items it read" 'Origin: present on every open review item \(2 listed\)' \
		"${bl}/cicd/utility/backlog-check.bash"
	fAssertOut "[dd5f2] and skips the removed-check rule with no integration branch" 'No integration branch found; removed-check test skipped' \
		"${bl}/cicd/utility/backlog-check.bash"
	fAssert "[dd5f3] and fails an open review item with no Origin line, by name" \
		bash -c "out=\$('${bl}/cicd/utility/backlog-check.bash' -q --backlog '${bl}/project/no-origin.md' 2>&1); [[ \$? == 1 ]] && grep -qxF '  Code Review 20260101 item 4' <<< \"\$out\" && ! grep -qF 'item 1' <<< \"\$out\""
	## The new item format: a top-level title with its rows a tab in, open by its Status row. The
	## gate read only the old one, so a round filed this way was never checked.
	printf '# Backlog\n\n## Issues\n\n- Code Review 20260102 item 1: x\n\t- Status: Waiting on signoff\n\t- Origin: y\n\n- Code Review 20260102 item 2: x\n\t- Status: Queued\n\t- Why: z\n\n- Code Review 20260102 enhancement 3: x\n\t- Status: Closed\n\t- Closed reason: Done\n\t- Acceptance signoff: Self-closed: x\n\t- Closed: 20260102-120000\n\n- Code Review 20260102 item 4: x\n\t- Status: Closed\n\t- Closed reason: Moot\n\t- Acceptance signoff: Self-closed: x\n\t- Closed: 20260102-120000\n\n- Code Review 20260102 item 5: x\n\t- Status: Canceled\n\n- Code Review 20260102 item 6: x\n\t- Status: Deferred\n\n- Another item\n\t- Status: Queued\n\n## Old format\n\n\t- 🔘 Code Review 20260101 item 1: x\n\t\t- Origin: y\n' > "${bl}/project/new-format.md"
	fAssertOut "[ddf4q] and counts open review items in the new format too" 'Origin: present on every open review item \(3 listed\)' \
		bash -c "sed '/item 2: x/,/Why: z/ s/Why: z/Origin: y/' '${bl}/project/new-format.md' > '${bl}/project/new-format-ok.md' && '${bl}/cicd/utility/backlog-check.bash' --backlog '${bl}/project/new-format-ok.md'"
	fAssert "[ddf4r] and fails an open one with no Origin row, by name, leaving the closed ones be" \
		bash -c "out=\$('${bl}/cicd/utility/backlog-check.bash' -q --backlog '${bl}/project/new-format.md' 2>&1); [[ \$? == 1 ]] && [[ \$(grep -c '^  ' <<< \"\$out\") == 1 ]] && grep -qxF '  Code Review 20260102 item 2' <<< \"\$out\""
	## A closed item with no Closed: date. 4 closed by hand went unseen, since no rule read the row.
	## Closed reason: isn't it, and old-format items, open ones and Canceled ones have none to give.
	printf '%s\n' '# Backlog' '' '## Issues' '' '- Bug one' $'\t- ID: 2026010100000001' $'\t- Status: Closed' $'\t- Closed reason: Done' $'\t- Acceptance signoff: Self-closed: x' '' \
		'- Bug two' $'\t- ID: 2026010100000002' $'\t- Status: Closed' $'\t- Closed reason: Done' $'\t- Acceptance signoff: Self-closed: x' $'\t- Closed: 20260101-120000' '' \
		'- Bug three' $'\t- Status: Queued' '' '- Bug four' $'\t- Status: Canceled' '' '- Bug five' $'\t- Status: Closed' $'\t- Acceptance signoff: Self-closed: x' '' \
		'## Old format' '' $'\t- ✅ Bug six' $'\t\t- Status: Closed' > "${bl}/project/no-closed.md"
	fAssert "[dfq27] and fails a closed item with no Closed row, by ID where it has one, leaving the rest be" \
		bash -c "out=\$('${bl}/cicd/utility/backlog-check.bash' -q --backlog '${bl}/project/no-closed.md' 2>&1); [[ \$? == 1 ]] && [[ \$(grep -c '^  ' <<< \"\$out\") == 2 ]] && grep -qxF '  2026010100000001 Bug one' <<< \"\$out\" && grep -qxF '  Bug five' <<< \"\$out\""
	fAssertOut "[dfq28] and passes once each has one, counting the closed items" 'Closed: present on every closed item \(3 listed\)' \
		bash -c "awk '{ print } /^\t- Status: Closed\$/ { print \"\t- Closed: 20260101-120000\" }' '${bl}/project/no-closed.md' > '${bl}/project/no-closed-ok.md' && '${bl}/cicd/utility/backlog-check.bash' --backlog '${bl}/project/no-closed-ok.md'"
	## A closed item with no Acceptance signoff row saying why it closed. 41 closed by hand had none.
	## An empty row says nothing, and a sub-bullet a level down isn't the item's row.
	printf '%s\n' '# Backlog' '' '## Issues' '' '- Bug one' $'\t- ID: 2026010100000001' $'\t- Status: Closed' $'\t- Closed: 20260101-120000' $'\t- Progress log:' $'\t\t- Acceptance signoff: x' '' \
		'- Bug two' $'\t- ID: 2026010100000002' $'\t- Status: Closed' $'\t- Acceptance signoff: Self-closed: x' $'\t- Closed: 20260101-120000' '' \
		'- Bug three' $'\t- Status: Closed' $'\t- Acceptance signoff: ' $'\t- Closed: 20260101-120000' '' \
		'- Bug four' $'\t- Status: Queued' '' '- Bug five' $'\t- Status: Canceled' '' \
		'## Old format' '' $'\t- ✅ Bug six' $'\t\t- Status: Closed' > "${bl}/project/no-signoff.md"
	fAssert "[dfq2k] and fails a closed item with no Acceptance signoff row, or an empty one, by ID where it has one, leaving the rest be" \
		bash -c "out=\$('${bl}/cicd/utility/backlog-check.bash' -q --backlog '${bl}/project/no-signoff.md' 2>&1); [[ \$? == 1 ]] && [[ \$(grep -c '^  ' <<< \"\$out\") == 2 ]] && grep -qxF '  2026010100000001 Bug one' <<< \"\$out\" && grep -qxF '  Bug three' <<< \"\$out\""
	fAssertOut "[dfq2m] and passes once each says why, counting the closed items" 'Acceptance signoff: present on every closed item \(3 listed\)' \
		bash -c "awk '/^\t- Acceptance signoff:/ { next } { print } /^\t- Status: Closed\$/ { print \"\t- Acceptance signoff: Self-closed: x\" }' '${bl}/project/no-signoff.md' > '${bl}/project/no-signoff-ok.md' && '${bl}/cicd/utility/backlog-check.bash' --backlog '${bl}/project/no-signoff-ok.md'"
	## A Commit: row naming a commit that isn't on the branch. A round's squash left 109 rows naming commits that never reached dev. One commit here is on a side branch, and one hash is in no repo.
	local bc="${work}/bl-commit" cA cB cC
	mkdir -p "${bc}/cicd/utility" "${bc}/project"
	cp "${root}/cicd/utility/backlog-check.bash" "${root}/cicd/utility/test-id.bash" "${bc}/cicd/utility/"
	git init --quiet -b dev "${bc}"
	( cd "${bc}" && git commit --quiet --allow-empty -m a && git checkout --quiet -b side && git commit --quiet --allow-empty -m b && git checkout --quiet dev && git commit --quiet --allow-empty -m c )
	cA="$(git -C "${bc}" rev-parse --short dev~1)"; cB="$(git -C "${bc}" rev-parse --short side)"; cC="$(git -C "${bc}" rev-parse --short dev)"
	printf '%s\n' '# Backlog' '' '## Issues' '' '- Bug one' $'\t- Commit: '"${cA}, ${cC}" '' '- Bug two' $'\t- Commit: '"${cB}" '' \
		'- Bug three' $'\t- Commit: '"${cA}"', for the gate that 2026010100000001 added' '' '## Old format' '' $'\t- ✅ Bug four' $'\t\t- Commit: 1234567abc' > "${bc}/project/backlog.md"
	fAssert "[dg4z8] and fails a Commit row naming a commit off the branch, or none, by line, leaving prose after the hashes be" \
		bash -c "out=\$('${bc}/cicd/utility/backlog-check.bash' -q 2>&1); [[ \$? == 1 ]] && [[ \$(grep -c '^  ' <<< \"\$out\") == 2 ]] && grep -qxF '  line 9: ${cB}' <<< \"\$out\" && grep -qxF '  line 17: 1234567abc' <<< \"\$out\""
	fAssertOut "[dg4z9] and passes once each names a commit on the branch, counting the hashes" 'Commit: rows all name commits on this branch \(5 hashes\)' \
		bash -c "sed -i.bak -e 's/${cB}/${cC}/' -e 's/1234567abc/${cA}/' '${bc}/project/backlog.md' && '${bc}/cicd/utility/backlog-check.bash'"
	## A test is known by its ID, so a new label on an old ID is an edit. The fixture lines spell
	## the check names through %s, or the ID gate below would read them as checks of this file.
	local bi="${work}/bl-ids" chk=fAssert ref=fRefuse mea=fMeasure
	mkdir -p "${bi}/cicd/utility" "${bi}/project"
	cp "${root}/cicd/utility/backlog-check.bash" "${root}/cicd/utility/test-id.bash" "${bi}/cicd/utility/"
	git init --quiet -b dev "${bi}"
	printf '%s "[aaaaa] one" true\n%s "[aaaab] two" true\n%s "[aaaac] three" true\nif true; then X=1 %s "[aaaad] four" x; fi\n' "${chk}" "${chk}" "${chk}" "${ref}" > "${bi}/cicd/test.bash"
	printf '%s "[aaaae] five" 1 x\n' "${mea}" > "${bi}/cicd/utility/spawn-count.bash"
	printf '# Backlog\n\n- Added with [aaaac].\n' > "${bi}/project/backlog.md"
	( cd "${bi}" && git add --all && git commit --quiet -m base && git checkout --quiet -b feat )
	sed -i.bak 's/\[aaaaa\] one/[aaaaa] one, reworded/' "${bi}/cicd/test.bash" && rm -f "${bi:?}/cicd/test.bash.bak"
	fAssertOut "[dd5kv] the backlog gate reads a relabeled check as edited, by its ID"  '\(0 removed since dev\)' \
		"${bi}/cicd/utility/backlog-check.bash"
	sed -i.bak '/aaaab/d' "${bi}/cicd/test.bash" && rm -f "${bi:?}/cicd/test.bash.bak"
	fAssertOut "[dd5kw] and still fails one that was removed"  '^  "\[aaaab\] two"$' \
		"${bi}/cicd/utility/backlog-check.bash"
	echo 'aaaab went with the command it tested.' >> "${bi}/project/backlog.md"
	fAssertOut "[dd5kx] and passes once the backlog names it by ID"  '\(1 removed since dev\)' \
		"${bi}/cicd/utility/backlog-check.bash"
	## A removed check counted as named when its ID was anywhere in the backlog, such as on the
	## row of the item that added it. And only fAssert, fSame and fOk at the start of a line were
	## checks, so the rest of fuzz.bash's helpers and spawn-count.bash's measures went unseen.
	sed -i.bak '/aaaac/d' "${bi}/cicd/test.bash" && rm -f "${bi:?}/cicd/test.bash.bak"
	fAssertOut "[df4xc] and fails one whose ID the backlog had before the branch"  '^  "\[aaaac\] three"$' \
		"${bi}/cicd/utility/backlog-check.bash"
	sed -i.bak '/aaaad/d' "${bi}/cicd/test.bash" && rm -f "${bi:?}/cicd/test.bash.bak"
	fAssertOut "[df4xd] and sees a check by any helper, after an env prefix or an if"  '^  "\[aaaad\] four"$' \
		"${bi}/cicd/utility/backlog-check.bash"
	rm -f "${bi:?}/cicd/utility/spawn-count.bash"
	fAssertOut "[df4xe] and sees spawn-count's measures go, its whole file included"  '^  "\[aaaae\] five"$' \
		"${bi}/cicd/utility/backlog-check.bash"
	echo '- aaaac, aaaad and aaaae went too.' >> "${bi}/project/backlog.md"
	fAssertOut "[df4xf] and passes once a line the branch adds names them"  '\(4 removed since dev\)' \
		"${bi}/cicd/utility/backlog-check.bash"
	## Every check and Go test has an ID, dated from when it was written, and no two share one.
	fAssert "[dd5kr] every suite check and Go test has its own ID"  "${root}/cicd/utility/test-id.bash" --check -q
	local ti="${work}/test-id" ok=fOk no=fFail
	mkdir -p "${ti}/cicd" "${ti}/src-go"
	printf '%s "[aaaaa] has one" true\n%s "no id" true\n%s "[aaaaa] the same one again" true\n' "${chk}" "${chk}" "${chk}" > "${ti}/cicd/test.bash"
	# shellcheck disable=SC2016  ## The fixture's own variable, left for it.
	printf 'if true; then %s "[aaaac] a pair"; else %s "[aaaac] a pair, failed"; fi\n%s "${desc}"\n' "${ok}" "${no}" "${ok}" >> "${ti}/cicd/test.bash"
	printf 'func TestNoID(t *testing.T) {\n}\nfunc TestHasID(t *testing.T) { // [aaaad]\n}\n' > "${ti}/src-go/x_test.go"
	fAssert "[dd5ks] and fails a tree where one is missing or shared, naming each" \
		bash -c "out=\$('${root}/cicd/utility/test-id.bash' --check -q --root '${ti}' 2>&1); [[ \$? == 1 ]] && grep -qxF '  cicd/test.bash:2' <<< \"\$out\" && grep -qxF '  src-go/x_test.go:1' <<< \"\$out\" && grep -qxF '  aaaaa: cicd/test.bash:1 cicd/test.bash:3' <<< \"\$out\" && ! grep -qE 'aaaac|test\.bash:5|x_test\.go:3' <<< \"\$out\""
	fAssertOut "[ddc2j] an ID minted for now is five characters of lowercase Crockford base 32"  '^[0-9abcdefghjkmnpqrstvwxyz]{5}$' \
		"${root}/cicd/utility/test-id.bash"
	printf '%s "[Er2NS9j] an old one" true\n' "${chk}" > "${ti}/cicd/test.bash"
	printf 'func TestOld(t *testing.T) { // [EtrL3Nz]\n}\n' > "${ti}/src-go/x_test.go"
	fAssert "[defpc] and the check fails an ID in the old base 62 form, suite or Go" \
		bash -c "out=\$('${root}/cicd/utility/test-id.bash' --check -q --root '${ti}' 2>&1); [[ \$? == 1 ]] && grep -qxF '  cicd/test.bash:1: [Er2NS9j]' <<< \"\$out\" && grep -qxF '  src-go/x_test.go:1: [EtrL3Nz]' <<< \"\$out\""
	## --at reads its date with GNU date, which BSD userlands don't have.
	if date -u -d @0 >/dev/null 2>&1; then
		fAssertOut "[dd5kt] a minted ID is whole minutes since 2000 in Crockford base 32"  '^10$' \
			"${root}/cicd/utility/test-id.bash" --at '2000-01-01 00:32:59 UTC'
		printf '%s "[decp8] taken" true\n%s "[decpa] taken too" true\n' "${chk}" "${chk}" > "${ti}/cicd/test.bash"
		fAssert "[defpd] a minute another test has goes to the next free one" \
			bash -c "[[ \$('${root}/cicd/utility/test-id.bash' --root '${ti}' --at '2026-10-24 22:00:30 UTC') == decp9 ]]"
		fAssert "[defpe] and -n mints that many, skipping the taken ones" \
			bash -c "[[ \$('${root}/cicd/utility/test-id.bash' --root '${ti}' --at '2026-10-24 22:00 UTC' -n 3 | paste -sd ' ' -) == 'decp9 decpb decpc' ]]"
		## A date before 1970 is a negative count, which bash arithmetic refused by skipping ahead
		## into --check and passing.
		fAssert "[dd5kz] and a date before 2000 is refused, not checked" \
			bash -c "out=\$('${root}/cicd/utility/test-id.bash' --at 1960-01-01 2>&1); [[ \$? == 2 ]] && grep -qx 'test-id: 1960-01-01 is before 2000' <<< \"\$out\""
	else
		fSkipBlock "test-id.bash --at (no GNU date)"
	fi
	fAssert "[dd5m0] the ID check fails a tree where it finds no tests" \
		bash -c "out=\$('${root}/cicd/utility/test-id.bash' --check --root '${work}/no-such-tree' 2>&1); [[ \$? == 1 ]] && grep -q '^test-id: Found no tests under ' <<< \"\$out\""
	## A file no glob names is linted by nothing, and a glob that names nothing is a file that moved.
	fAssert "[dd5f4] every tracked markdown file is in a markdown lint glob" \
		test -z "$(cd "${root}" && git ls-files '*.md' | fLintUncovered MD_LINT_GLOBS)"
	fAssert "[dd5f5] every tracked bash file outside legacy/ is in a shell lint glob" \
		test -z "$(fTrackedBash | fLintUncovered SHELL_LINT_GLOBS)"
	fAssert "[dd5f6] the PowerShell lint globs name exactly the first-party .ps1 files" \
		test -z "$(cd "${root}" && git ls-files '*.ps1' ':!legacy' | fLintUncovered PS_LINT_GLOBS both)"
	fAssert "[dd5f7] and every lint glob matches a file" \
		test -z "$(fLintGlobs MD_LINT_GLOBS empty; fLintGlobs SHELL_LINT_GLOBS empty; fLintGlobs PS_LINT_GLOBS empty)"
	## A terminal multiplexer or a kill by process name can take down sessions that aren't this
	## run's. A kill goes to a PID the script started. The brackets keep this file from matching itself.
	fAssert "[de55w] no tracked script or Go file runs a terminal multiplexer or kills by process name" \
		test -z "$(fKillByName)"
	fAssert "[deyrt] no tracked bash outside legacy/ pipes into head or grep -q where pipefail would see the writer's SIGPIPE" \
		test -z "$(fEarlyClose)"
	fAssert "[dfq49] every function the pipeline's bash defines is called somewhere in it" \
		test -z "$(fUnusedFunctions)"
	## CodeQL comes from the image, checked against the sum config.bash keeps beside its version.
	fAssert "[de55x] the image installs CodeQL's Go bundle and checks it against config.bash's sum" \
		bash -c "grep -qx 'ARG CODEQL_SHA256' '${root}/cicd/container/Dockerfile' && grep -q 'codeql-bundle-go-linux64\.tar\.zst' '${root}/cicd/container/Dockerfile' && grep -qF 'echo \"\${CODEQL_SHA256}  cq.tar.zst\" | sha256sum -c -' '${root}/cicd/container/Dockerfile' && grep -qE '^CODEQL_SHA256=\"[0-9a-f]{64}\"\$' '${root}/cicd/config.bash'"
	fAssert "[de5am] and puts the Python bundle over it, without its examples, checked against a sum of its own" \
		bash -c "grep -qx 'ARG CODEQL_PY_SHA256' '${root}/cicd/container/Dockerfile' && grep -q 'codeql-bundle-python-linux64\.tar\.zst' '${root}/cicd/container/Dockerfile' && grep -qF 'echo \"\${CODEQL_PY_SHA256}  cqpy.tar.zst\" | sha256sum -c -' '${root}/cicd/container/Dockerfile' && grep -qF 'tar -C /opt --zstd -xf cqpy.tar.zst --exclude=codeql/qlpacks/codeql/python-examples' '${root}/cicd/container/Dockerfile' && grep -qE '^CODEQL_PY_SHA256=\"[0-9a-f]{64}\"\$' '${root}/cicd/config.bash'"
	## The demo's Pillow is the upstream wheel, pinned in the lock, and the only one on the system python.
	fAssert "[de5av] the lock pins the Pillow config.bash records, the image puts it on the system python, and apt installs none"  fPillowFromLock
	## test.bash's own probe for [dea4c] runs the system python, so the image's PyYAML has to be there.
	fAssert "[deavy] the lock pins PyYAML, the image puts it on the system python and checks it imports, and apt installs none" \
		fPyYamlFromLock
	fAssert "[df50y] markdownlint-cli and its packages come from the lock, pinned by sha512, at the version config.bash records, and the image runs none of their scripts" \
		fMarkdownlintFromLock
	## awk with no input exits 0, and sh has no pipefail, so a check reading only in its main rule passed on nothing.
	fAssert "[dfq4k] each tool version check in the image's recipe fails on another version and on a missing tool" \
		test -z "$(fImageVersionChecks)"
	## The image's run has the caller's uid, which has no passwd entry there, and ssh won't start without one.
	## printenv, since fGateRun's subshells set the marker and shellcheck reads that as lost here.
	if [[ -n "$(printenv GITSBY_CICD_IN_CONTAINER)" ]]; then
		fAssert "[dfq4m] in the image, ssh starts for the run's uid"  ssh -F /dev/null -G stall.example.test
	else
		fSkip "[dfq4m] runs in the image"
	fi
	## What --leakcheck makes of CodeQL's report, on reports written here.
	if command -v python3 >/dev/null 2>&1; then
		local cqAll="main.go main_test.go vendor/x/y.go" cqMissing=""
		fSarif "${work}/cq-none.sarif" "${cqAll}"
		fSarif "${work}/cq-ours.sarif" "${cqAll}" "go/style main.go"
		fSarif "${work}/cq-vstyle.sarif" "${cqAll}" "go/style vendor/x/y.go"
		fSarif "${work}/cq-vbug.sarif" "${cqAll}" "go/bug vendor/x/y.go"
		fAssert "[de55m] codeql-findings.py passes a report with nothing in it"  fFindings 0 "${work}/cq-none.sarif"
		fAssert "[de55n] and fails a finding in our own code, a style one too"  fFindings 1 "${work}/cq-ours.sarif"
		fAssert "[de55p] and drops a style finding under vendor/"  fFindings 0 "${work}/cq-vstyle.sarif"
		fAssert "[de55q] but fails a correctness one there"  fFindings 1 "${work}/cq-vbug.sarif"
		fAssert "[de55r] a finding set aside by rule and file is let through"  fFindings 0 --ignore "go/bug vendor/x/y.go" "${work}/cq-vbug.sarif"
		fAssert "[de55s] and one set aside that is no longer reported fails"  fFindings 1 --ignore "go/bug vendor/x/y.go" "${work}/cq-none.sarif"
		## One report per OS. A finding in one of them is still reported, and still current.
		fAssert "[de562] a finding in only one OS's report still fails, and is still current when set aside" \
			bash -c "$(declare -f fFindings); root='${root}'; fFindings 1 '${work}/cq-none.sarif' '${work}/cq-vbug.sarif' && fFindings 0 --ignore 'go/bug vendor/x/y.go' '${work}/cq-none.sarif' '${work}/cq-vbug.sarif'"
		## Each list leaves out one of the three kinds of file the run has to have scanned.
		for cqMissing in "main.go main_test.go" "main.go vendor/x/y.go" "main_test.go vendor/x/y.go"; do
			fSarif "${work}/cq-short.sarif" "${cqMissing}"
			fAssert "[de55t] a report that extracted only ${cqMissing} fails"  fFindings 2 "${work}/cq-short.sarif"
		done
		fAssert "[de563] and so does a run where only one OS's report falls short"  fFindings 2 "${work}/cq-none.sarif" "${work}/cq-short.sarif"
		## Python's report: no tests to require, and in vendor/ only security findings count.
		local cqPyAll="cicd/x.py vendor/PIL/y.py"
		fSarif "${work}/cqpy-none.sarif" "${cqPyAll}"
		fSarif "${work}/cqpy-ours.sarif" "${cqPyAll}" "py/style cicd/x.py"
		fSarif "${work}/cqpy-vbug.sarif" "${cqPyAll}" "py/bug vendor/PIL/y.py"
		fSarif "${work}/cqpy-vhole.sarif" "${cqPyAll}" "py/hole vendor/PIL/y.py"
		fAssert "[de5aq] a Python report with nothing in it passes, and a style finding in our own Python fails" \
			bash -c "$(declare -f fFindings); root='${root}'; fFindings 0 '${work}/cqpy-none.sarif' && fFindings 1 '${work}/cqpy-ours.sarif'"
		fAssert "[de5ar] and a correctness or reliability finding in third-party Python is dropped"  fFindings 0 "${work}/cqpy-vbug.sarif"
		fAssert "[de5as] but a security one there fails, beside a Go report too" \
			bash -c "$(declare -f fFindings); root='${root}'; fFindings 1 '${work}/cqpy-vhole.sarif' && fFindings 1 '${work}/cq-none.sarif' '${work}/cqpy-vhole.sarif'"
		for cqMissing in "cicd/x.py" "vendor/PIL/y.py"; do
			fSarif "${work}/cqpy-short.sarif" "${cqMissing}"
			fAssert "[de5at] a Python report that extracted only ${cqMissing} fails"  fFindings 2 "${work}/cqpy-short.sarif"
		done
		printf '{"runs":[{"tool":{"driver":{"rules":[]}}}]}\n' > "${work}/cq-norules.sarif"
		fAssert "[de55v] and so does one where no query ran, or no report at all" \
			bash -c "$(declare -f fFindings); root='${root}'; fFindings 2 '${work}/cq-norules.sarif' && fFindings 2 '${work}/cq-no-such.sarif'"
	else
		fSkipBlock "CodeQL report checks (need python3)"
	fi
	## Bash 4.4 is the floor the style guide sets. install.bash runs on 3.2 on purpose, a file the
	## others source needs no check of its own, and the publish helper is shared and left as it is.
	local bfScript="" bfFound=0
	while IFS= read -r bfScript; do
		case "${bfScript}" in install.bash|cicd/config.bash|cicd/utility/include/*|cicd/utility/n8git_backup-and-publish) continue ;; esac
		bfFound=$((bfFound + 1))
		fAssert "[ddf4h] ${bfScript} refuses a bash older than 4.4, before anything else"  fBashFloorRefuses "${bfScript}"
	done < <(fTrackedBash)
	fAssertFail "[ddf4j] and that check found scripts to look at"  test "${bfFound}" = 0
	## The style guide says every expansion is braced, and shellcheck checks that only in a file
	## that turns the rule on. The publish helper is shared and left as it is.
	local brScript="" brMissing=""
	while IFS= read -r brScript; do
		[[ "${brScript}" == cicd/utility/n8git_backup-and-publish ]] && continue
		fBraceRuleOn "${brScript}" || brMissing+="${brScript} "
	done < <(fTrackedBash)
	fAssert "[ddgq3] every pipeline script turns on shellcheck's brace rule"  test -z "${brMissing}"
	## A commit message the user typed passes through the engine's output helpers.
	fAssertFail "[dd5f8] cicd.bash prints with printf, never echo -e"  grep -qE '^[^#]*echo -e' "${root}/cicd/cicd.bash"
	## The linter set is argued for line by line, and 'default: none' means a new golangci-lint
	## adds nothing on its own. The stub the gate runs cannot tell a linter dropped from the file.
	local lintYml="${root}/src-go/.golangci.yml" lintName=""
	fAssert "[dd5f9] golangci-lint runs only the linters it names"  grep -qE '^  default: none( |$)' "${lintYml}"
	for lintName in errcheck errorlint govet ineffassign predeclared revive staticcheck unconvert unused; do
		fAssert "[dd5fa] and ${lintName} is one of them"  grep -qE "^    - ${lintName}( |\$)" "${lintYml}"
	done
	for lintName in var-naming redefines-builtin-id indent-error-flow errorf error-return early-return unreachable-code; do
		fAssert "[dd5fb] and revive checks ${lintName}"  grep -qE "^        - name: ${lintName}( |\$)" "${lintYml}"
	done
	fAssert "[dd5fc] and gofmt is its formatter"  bash -c "grep -A2 '^formatters:' '${lintYml}' | grep -qE '^    - gofmt( |\$)'"
	## The Properties tab said 2026 while --about said 2014-2026.
	fAssert "[dcnwb] the Windows resource takes its copyright years from the program" \
		bash -c "grep -q 'copyrightYear' '${root}/cicd/utility/gen-winres.bash' && ! grep -qE 'LegalCopyright.*© [0-9]' '${root}/cicd/utility/gen-winres.bash'"
	## Explorer shows it on the Properties tab, so the identity marker stays out of it.
	fAssertFail "[dd5fd] and has no identity marker" \
		grep -qE 'LegalCopyright.*ID:' "${root}/cicd/utility/gen-winres.bash"
	## The demo scenario is what the gif is rendered from, so a command renamed in the product
	## and not there means the next render publishes the old name.
	fAssertFail "[dbftd] the demo scenario names no renamed command" \
		grep -qE '\{(prog|bin)\} (update|br land)' "${root}/cicd/utility/demo/demo-scenario.toml"
	fAssertFail "[dbfte] and the demo notes point at no deleted engine" \
		grep -q 'cicd-win' "${root}/cicd/utility/demo/script.txt"
	## "shows you the exact Git it will run, and asks first" is the README's opening claim, so
	## the demo has to show it being answered. Both halves: a scene that answers a prompt, and
	## the prompt it answers being the one the program actually writes.
	fAssert "[dcq6v] the demo shows a command being confirmed, with the prompt the program writes" \
		bash -c "grep -q 'ask .*= \"Continue? (y|n): \"' '${root}/cicd/utility/demo/demo-scenario.toml' && grep -q 'confirm(\"Continue? (y|n): \")' '${root}/src-go/main.go'"
	## Two things the demo started putting on camera once the binary grew the checks that
	## noticed them: a warning about its own fixture's file permissions, and - by way of the
	## real gh - the name of whoever is logged in on the machine doing the rendering.
	fAssert "[dbftr] the demo's fake tokens are not left world-readable" \
		grep -q 'chmod 600' "${root}/cicd/utility/demo/demo-repo.bash"
	fAssert "[dbfts] and the demo answers gh itself, so no real login reaches the frame" \
		bash -c "grep -q 'bin/gh' '${root}/cicd/utility/demo/demo-repo.bash' && grep -q \"export PATH='\\\${root}/bin'\" '${root}/cicd/utility/demo/demo-repo.bash'"
	## The renderer itself, on a scenario small enough to render in about a second. It needs
	## Pillow and a font lookup, which a box that never renders the demo may not have.
	if python3 -c 'import PIL' >/dev/null 2>&1 && command -v fc-match >/dev/null 2>&1; then
		cat > "${work}/tiny-demo.toml" <<'EOF'
title = "demo"
prog  = "demo"
end_hold  = 0
end_black = 0.1
[[step]]
show  = "echo hi"
pause = 0.2
EOF
		## -q is what the pipeline hands every child when it runs quiet.
		fAssert "[dcmd6] gen-demo-gif.py takes -q, and then prints nothing" \
			bash -c "cd '${work}' && out=\$(python3 '${root}/cicd/utility/demo/gen-demo-gif.py' -q --scenario '${work}/tiny-demo.toml' --out '${work}/tiny1.gif') && [[ -z \"\${out}\" && -s '${work}/tiny1.gif' ]]"
		## Regression guard. The pipeline's compare, and design.md's byte-for-byte sentence, rest on it.
		fAssert "[dcmd7] and renders one scenario to the same bytes twice" \
			bash -c "cd '${work}' && python3 '${root}/cicd/utility/demo/gen-demo-gif.py' --quiet --scenario '${work}/tiny-demo.toml' --out '${work}/tiny2.gif' && python3 '${root}/cicd/utility/demo/gen-demo-gif.py' --quiet --scenario '${work}/tiny-demo.toml' --out '${work}/tiny3.gif' && cmp -s '${work}/tiny2.gif' '${work}/tiny3.gif'"
		## A step that stops to be answered. The marker is written only if the typed answer
		## really reached the command's stdin, which is the whole point: a renderer that
		## ignored ask=/answer= would still produce a perfectly good gif of nothing happening.
		cat > "${work}/ask-demo.toml" <<'EOF'
title = "demo"
prog  = "demo"
end_hold  = 0
end_black = 0.1
[[step]]
show   = "demo go"
run    = "printf 'Q: '; read a; test x$a = xy && : > answered"
ask    = "Q: "
answer = "y"
pause  = 0.1
EOF
		rm -f -- "${work:?}/answered"
		fAssert "[dcq6w] the renderer answers a step that stops to ask" \
			bash -c "cd '${work}' && python3 '${root}/cicd/utility/demo/gen-demo-gif.py' --quiet --scenario '${work}/ask-demo.toml' --out '${work}/ask1.gif' && [[ -f '${work}/answered' ]]"
		## The opposite, because silence here would be a gif that quietly stopped showing the
		## confirmation. It has to stop rather than render what it could not ask for.
		cat > "${work}/ask-none.toml" <<'EOF'
title = "demo"
prog  = "demo"
end_hold  = 0
end_black = 0.1
[[step]]
show   = "demo quiet"
run    = "echo nothing to ask"
ask    = "Never: "
answer = "y"
pause  = 0.1
EOF
		fAssertFail "[dcq6x] and stops when a step that should ask never does" \
			bash -c "cd '${work}' && python3 '${root}/cicd/utility/demo/gen-demo-gif.py' --quiet --scenario '${work}/ask-none.toml' --out '${work}/ask2.gif'"
		## The directive asks for three seconds of black at the loop boundary, and the committed
		## file is the one a reader sees.
		fAssert "[dcmd8] the committed demo gif ends on three seconds of black" \
			python3 -c 'import sys; from PIL import Image; im = Image.open(sys.argv[1]); im.seek(im.n_frames - 1); sys.exit(0 if im.info.get("duration") == 3000 and im.convert("RGB").getextrema() == ((0, 0), (0, 0), (0, 0)) else 1)' "${root}/assets/demo.gif"
		## design.md sets no length, only that each scene can be read. It once ran past two
		## minutes, on scenes that showed nothing new.
		fAssert "[defp0] and loops in under two minutes" \
			python3 -c 'import sys; from PIL import Image; im = Image.open(sys.argv[1]); ms = 0
for i in range(im.n_frames): im.seek(i); ms += im.info.get("duration", 0)
sys.exit(0 if 0 < ms < 120000 else 1)' "${root}/assets/demo.gif"
	else
		fSkipBlock "demo renderer checks (need python3 with Pillow, and fc-match)"
	fi

	## The Windows resource. Built here rather than pinned in the source, because the failure
	## mode is the linker quietly ignoring a .syso whose name does not match the target: the
	## file is present, the build succeeds, and the .exe comes out bare.
	local winExe=""
	for winExe in amd64 arm64; do
		fAssert "[dbftt] windows/${winExe} builds with the resource beside it" \
			bash -c "cd '${root}/src-go' && CGO_ENABLED=0 GOOS=windows GOARCH=${winExe} go build -trimpath -buildvcs=false -o '${work}/winres-${winExe}.exe' ."
		fAssert "[dbftv] and the .exe has version details" \
			fBinHas "${work}/winres-${winExe}.exe" 'VS_VERSION_INFO'
		fAssert "[dbftw] and an icon" \
			bash -c "LC_ALL=C grep -aq \$'\x89PNG' '${work}/winres-${winExe}.exe'"
	done
	## The terminal test is per platform; a character-device test passes for /dev/null. Built
	## rather than pinned, since a wrong build constraint compiles 2 IsTerminal or none.
	local bsdTarget=""
	for bsdTarget in darwin/arm64 darwin/amd64 freebsd/amd64; do
		fAssert "[dbfvw] ${bsdTarget} builds with its own terminal test" \
			bash -c "cd '${root}/src-go' && CGO_ENABLED=0 GOOS='${bsdTarget%%/*}' GOARCH='${bsdTarget##*/}' go build -trimpath -buildvcs=false -o '${work}/tty-${bsdTarget//\//-}' ."
	done
	fAssert "[dbfvx] and the character-device fallback covers neither" \
		bash -c "grep -q '^//go:build !linux && !windows && !darwin' '${root}/src-go/internal/kit/tty/tty_other.go'"

	## '~' in a config value used to expand through HOME alone, which nothing sets on native
	## Windows - so every tilde path there resolved to nothing at all, silently. One helper
	## answers it now; a bare lookup anywhere else is the bug coming back.
	fAssert "[dbfvy] only one place resolves the home directory" \
		bash -c "[[ \"\$(find \"${root}/src-go\" -name '*.go' -exec cat {} + | grep -c 'os.Getenv(\"HOME\")')\" == 1 ]]"

	## vcsprobe above is this same tree built for the host. A resource named without the
	## GOOS_GOARCH suffix would link into every platform, which is a bigger mistake than
	## linking none at all.
	fAssert "[dbftx] nothing but windows picks the resource up" \
		fBinLacks "${work}/vcsprobe" 'VS_VERSION_INFO'
	fAssertFail "[ddg8y] a file that can't be read is not one without the string" \
		fBinLacks "${work}/no-such-binary" 'VS_VERSION_INFO'
	## Committed rather than generated at build time: it is linked into bytes we publish
	## checksums for, so rebuilding a release from its tag must not need a tool installed.
	local winArch=""
	for winArch in amd64 arm64; do
		fAssert "[dbfty] the ${winArch} resource is a file in the tree" \
			bash -c "[[ -s '${root}/src-go/resource_windows_${winArch}.syso' ]]"
		## The committed resource as well as the script that writes it. The strings are UTF-16, and
		## dropping the NULs reads them without grep -P, which not every grep has.
		fAssert "[dd5fe] and has a copyright string" \
			fBinHas "${root}/src-go/resource_windows_${winArch}.syso" 'Copyright '
		fAssert "[dd5ff] with no identity marker in it" \
			fBinLacks "${root}/src-go/resource_windows_${winArch}.syso" '[ID:'
	done
	fAssertFail "[dbftz] and the two are not one file copied twice" \
		cmp -s "${root}/src-go/resource_windows_amd64.syso" "${root}/src-go/resource_windows_arm64.syso"
	## Six sizes, 16 through 256. Windows synthesizes the rest, badly.
	fAssert "[dbfv0] the icon has the six sizes it is generated with" \
		bash -c "[[ \"\$(head -c 6 '${root}/assets/gitsby.ico' | od -An -tu1 | xargs)\" == '0 0 1 0 6 0' ]]"
	fAssert "[dbfv1] the pipeline checks the resource against the newest tag" \
		bash -c "grep -q 'WINRES_CMD' '${root}/cicd/cicd.bash' && grep -q 'WINRES_CMD' '${root}/cicd/config.bash'"
	## Phase 1 builds the assets, phase 2 commits the bump - so the stamp has to happen twice,
	## and phase 1 has to undo its half or it stops being the phase that changes nothing.
	fAssert "[dbfv2] a release stamps the resource with the version it cuts" \
		bash -c "[[ \"\$(grep -c 'winres\[@\]' '${root}/cicd/release.bash')\" == 3 ]]"
	fAssert "[dbfv3] and phase 1 puts it back afterwards" \
		bash -c "grep -q 'checkout -q -- \"\${GO_MODULE_DIR}\"/\*.syso' '${root}/cicd/release.bash'"

	## Hermeticity: an inherited GIT_CONFIG_COUNT/KEY_n or GH_TOKEN outranks what a harness sets.
	## The bracketed last letter keeps the pattern from matching this line.
	local hermScript
	for hermScript in cicd/test.bash cicd/fuzz.bash cicd/parity.bash; do
		fAssert "[db7gn] ${hermScript} drops env-injected git config" \
			grep -qE 'unset GIT_CONFIG_COUN[T]' "${root}/${hermScript}"
		fAssert "[db7gp] ${hermScript} drops an inherited gh token" \
			grep -qE 'unset GH_TOKE[N]' "${root}/${hermScript}"
		fAssert "[dd5fg] ${hermScript} pins its own accounts file" \
			grep -qE '^export GITSBY_CONFI[G]=' "${root}/${hermScript}"
	done
	## The lines that drop it, run against a count that hides a command in a subscript. Each
	## script's own lines, so a loop on the count coming back fails here.
	local hermLines="" hermRig=""
	for hermScript in cicd/test.bash cicd/fuzz.bash cicd/parity.bash cicd/utility/spawn-count.bash; do
		hermLines="$(grep -E '^[[:space:]]*(for|unset|fUnsetInheritedGitConfig)[[:space:](].*GIT_CONFIG_(COUNT|KEY_)' "${root}/${hermScript}" || true)"
		hermRig="${work}/herm_${hermScript##*/}"; mkdir -p "${hermRig}"
		# shellcheck disable=SC2016  ## the inner shell does the expanding.
		fAssert "[df34d] ${hermScript} drops env-injected git config without running its count" \
			env GIT_CONFIG_COUNT='GIT_CONFIG_KEY_0[$(: > canary)]' GIT_CONFIG_KEY_0=k GIT_CONFIG_VALUE_0=v GIT_CONFIG_KEY_3=k \
			bash -uc 'cd "$1" || exit 1; eval "$2"; ! declare -F fUnsetInheritedGitConfig >/dev/null || fUnsetInheritedGitConfig; [[ -n "$2" && ! -e canary && -z "${GIT_CONFIG_KEY_0:-}${GIT_CONFIG_VALUE_0:-}${GIT_CONFIG_KEY_3:-}${GIT_CONFIG_COUNT:-}" ]]' \
			_ "${hermRig}" "${hermLines}"
	done
	## Runtime companions to the pins above. Regression guards, not discriminating checks: on a
	## clean machine they pass as well against a harness that isolates nothing.
	# shellcheck disable=SC2016  ## the inner shell has to do the expanding, not this one.
	fAssert "[db7gq] this run has no env-injected git config"  bash -c '[[ -z "${GIT_CONFIG_COUNT:-}" ]]'
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssert "[db7gr] and no inherited gh token"                    bash -c '[[ -z "${GH_TOKEN:-}" ]]'

	## The pre-push gate: cicd.bash --gate against the stubbed engine above, then the hook in a
	## throwaway clone whose cicd.bash is a stub. Linux only, like the pipeline they belong to.
	if [[ "$(uname -s)" != Linux ]]; then
		fSkipBlock "pre-push gate checks (Linux only)"
	else
		local gateDir="${work}/gate" gateCalls="${work}/gate-calls.log" gateFail="${work}/gate-fail" gateOut="${work}/gate-out.txt"
		fMakeGateFixture
		fAssert "[dcmak] the gate passes a clean tree without asking anything"  fGateStatus 0 --no-container --gate
		## Only the leak-shaped rules, and go test never from its cache.
		fAssert "[de54d] and runs ruff's leak rules over the Python files" \
			fGateCalled '^ruff check --isolated --no-cache --quiet --select B019,SIM115,B006 cicd/utility/demo/gen-demo-gif\.py cicd/utility/codeql-findings\.py$'
		fAssert "[df06k] and then ruff under the project's ruff.toml" \
			fGateCalled '^ruff check --no-cache --quiet cicd/utility/demo/gen-demo-gif\.py cicd/utility/codeql-findings\.py$'
		fAssert "[de54m] and runs go test with -count=1"  fGateCalled '^go test -race -p [0-9]+ -count=1 '
		## go vet, golangci-lint and go test on the build's core budget.
		fAssert "[dcmam] and runs every lint check and the unit tests" \
			fGateCalled '^shellcheck [^-]' '^markdownlint ' '^python3 -m py_compile' 'Invoke-ScriptAnalyzer -Path' '^gofmt -l' \
				'^go vet -p [0-9]+ ' '^staticcheck ' '^golangci-lint run --concurrency [0-9]+ ' '^gen-winres\.bash --check -q' '^backlog-check\.bash -q' '^go test -race -p [0-9]+ '
		fAssert "[dfq3x] and staticcheck's unused check without the tests"  fGateCalled '^staticcheck -tests=false -checks U1000 \./\.\.\.$'
		: > "${gateFail}/staticcheck-tests"
		fAssert "[dfq3y] which fails the gate on code only a test calls"  fGateSays 1 'staticcheck: code only the tests call' --no-container --gate
		rm -f -- "${gateFail:?}/staticcheck-tests"
		## Each pwsh start costs about a second, and the version check used to start its own.
		fAssert "[ddf5g] and starts pwsh once, handing it every PowerShell file" \
			bash -c "[[ \$(grep -c '^pwsh ' '${gateCalls}') == 1 ]] && grep '^pwsh ' '${gateCalls}' | grep -qF \"'install.ps1','cicd/utility/run-latest.ps1'\""
		: > "${gateFail}/pwsh-nomodule"
		fAssert "[ddf5h] a box with no PSScriptAnalyzer module skips that lint with a warning" \
			fGateSays 0 'WARNING: PSScriptAnalyzer skipped' --no-container --gate
		rm -f -- "${gateFail:?}/pwsh-nomodule"
		mv "${gateDir}/PSScriptAnalyzerSettings.psd1" "${gateDir}/settings.psd1.away"
		fAssert "[ddf5j] and a missing settings file fails the gate, not the rules"  fGateSays 1 'settings not found' --no-container --gate
		mv "${gateDir}/settings.psd1.away" "${gateDir}/PSScriptAnalyzerSettings.psd1"
		## This fixture's go answers 'version -m' with nothing, so every tool reads as unknown.
		fAssert "[dd5fh] and warns when a lint tool's version is not the recorded one" \
			fGateSays 0 'WARNING: Tool versions differ from the recorded set: .*staticcheck unknown \(recorded v' --no-container --gate
		## The tools outside Go are compared too. strace stands in for them: nothing here runs it.
		fGateStub "${gateDir}/bin/strace" strace "echo 'strace -- version 0.1'"
		fAssert "[dd813] and when a tool outside Go is at another version" \
			fGateSays 0 'WARNING: Tool versions differ from the recorded set: .*strace 0\.1 \(recorded ' --no-container --gate
		rm -f -- "${gateDir:?}/bin/strace"
		## Tied to the gate having passed: a run that did nothing at all adds nothing either.
		fAssert "[dcman] and nothing the full run adds" \
			bash -c "grep -q 'quick run: passed' '${gateOut}' && ! grep -qE '^n8git_backup-and-publish|^govulncheck|-fuzz' '${gateCalls}' && ! grep -q 'Remote sync' '${gateOut}' && [[ ! -e '${gateDir}/cicd/artifacts/lint' ]]"
		fAssert "[ddg86] and not the remote tests" \
			bash -c "grep -q 'quick run: passed' '${gateOut}' && ! grep -qE '^(remote-tests|macho-universal)\.bash' '${gateCalls}' && ! grep -q 'Remote tests' '${gateOut}'"
		local gateTool
		for gateTool in shellcheck markdownlint python3 ruff pwsh gofmt go-vet staticcheck golangci-lint backlog-check go-test; do
			: > "${gateFail}/${gateTool}"
			fAssert "[dcmap] the gate fails when ${gateTool} finds something"  fGateStatus 1 --no-container --gate
			if [[ "${gateTool}" == gofmt ]]; then
				fAssert "[dcmaq] and a lint failure stops it before the unit tests" \
					bash -c "grep -q '^gofmt -l' '${gateCalls}' && ! grep -q '^go test' '${gateCalls}'"
			fi
			rm -f -- "${gateFail:?}/${gateTool}"
		done
		fAssert "[dcmar] --gate refuses a stage option"  fGateSays 2 'takes no stage options \(got: --no-lint\)' --gate --no-lint
		fAssert "[dcmas] --gate and --install-hook together are refused"  fGateSays 2 'separate runs' --gate --install-hook
		## pre-push.bash tells a commit that has the gate by this text in its cicd.bash.
		fAssert "[de4bw] the gate's option arm keeps the text the hook looks for"  grep -qF -- '--gate)' "${root}/cicd/cicd.bash"
		fAssert "[dee57] and so does --merge-gate's"  grep -qF -- '|--merge-gate|' "${root}/cicd/cicd.bash"
		fAssert "[dedkw] --backlog-run-quick runs every area, the suites included, and nothing that changes anything"  fGateBacklogQuick
		fAssert "[dedkx] and the areas named, alone and in the engine's order"  fGateBacklogAreas
		fAssert "[dedky] and refuses an area it doesn't have, naming the ones it does" \
			fGateSays 2 "no area 'lnt'\. Areas: lint unit suite fuzz parity" --backlog-run-quick lint lnt
		fAssert "[dedkz] --gate says in one line that it's another name for --backlog-run-quick" \
			fGateAliasSays '--gate is another name for --backlog-run-quick' --no-container --gate lint
		fAssert "[dedm0] --merge-gate runs every check of a plain run, and syncs, dogfoods, publishes and rewrites nothing"  fGateHandsOff --merge-gate
		fAssert "[dedm1] and so does --backlog-run-full"  fGateHandsOff --backlog-run-full
		fAssert "[dedm2] and the run in the image is told to leave the gif too"  fGateHandsOffContainer
		fAssert "[dedm3] --ci says in one line that it's another name for --merge-gate" \
			fGateAliasSays '--ci is another name for --merge-gate' --ci --no-container --no-remote --no-fuzz --no-demogif
		fAssert "[dedm4] --merge-gate refuses -m, --quick and another run"  fGateHandsOffRefuses
		fAssert "[dedm5] --long and --slow are a plain run, opposite --quick, and --backlog-run-quick refuses them"  fGateLong
		fAssert "[dcmat] the full run still lints, builds and runs the suites"  fGateFullRun
		fAssert "[dd5mm] a -q run still prints every regression, fuzz, parity and spawn check"  fGateQuietSuites
		fAssert "[dcmav] cicd.bash --help lists --gate and --install-hook" \
			bash -c "out=\$('${gateDir}/cicd/cicd.bash' --help) && grep -qE -- '^ +--gate ' <<< \"\$out\" && grep -qE -- '^ +--install-hook ' <<< \"\$out\""
		fAssert "[dedm6] and every run flag, --backlog-run-quick's areas, and the aliases"  fGateHelpFlags
		fAssert "[dcmaw] and contributing.md names --install-hook"  grep -qF -- '--install-hook' "${root}/contributing.md"
		fAssert "[de4by] --quick runs what fits in about 10 minutes, and nothing that reaches another host"  fGateQuickRun
		fAssert "[de54g] and leaves out pip-audit, which reaches pypi.org" \
			bash -c "! grep -q '^pip-audit -r' '${gateCalls}' && grep -qxF 'pip-audit skipped (--quick: it reaches pypi.org)' '${gateOut}'"
		fAssert "[de547] --leakcheck adds the soak test, with its rounds and a folder of its own"  fGateLeakRun
		fAssert "[de548] and --quick without it runs the soak test alone, and says how to add CodeQL"  fGateNoLeakRun
		fAssert "[de5m3] a full run does the leak checks with no flag"  fGateLeakDefault
		fAssert "[de5m4] --no-leakcheck leaves them out of a full run"  fGateLeakOff --no-leakcheck '(skipped)'
		fAssert "[de5m5] and so does --no-fuzz"  fGateLeakOff --no-fuzz '(skipped), add with --leakcheck'
		fAssert "[de5m6] --leakcheck and --no-leakcheck together are refused"  fGateSays 2 'opposites' -y --leakcheck --no-leakcheck
		fAssert "[de5m7] a plain run on a box without CodeQL warns and goes on"  fGateNoCodeQLDefault
		fAssert "[de54a] a soak test that fails stops the run"  fGateLeakStops soak
		fAssert "[de54h] and so does one that skipped, since it measured nothing"  fGateLeakStops soak-skip
		fAssert "[de54j] the newest 20 soak runs are kept, and a folder with anything else in it is left alone"  fGateLeakPrune
		fAssert "[df386] a run west of UTC names its soak folder in UTC"  fGateStampUtc
		fAssert "[de54b] --gate refuses --leakcheck"  fGateSays 2 'takes no stage options \(got: --leakcheck\)' --gate --leakcheck
		fAssert "[de54c] cicd.bash --help lists --leakcheck and --no-leakcheck" \
			bash -c "out=\$('${gateDir}/cicd/cicd.bash' --help) && grep -qE -- '^ +--leakcheck ' <<< \"\$out\" && grep -qE -- '^ +--no-leakcheck ' <<< \"\$out\""
		fAssert "[de5m8] a run's temp files are gone once it ends, stopped or not"  fGateRunTmp
		fAssert "[df33r] Ctrl+C, which stops the run log's tee too, still closes the step with FAIL and removes the run folder"  fGateCtrlC
		fAssert "[dfq33] and so it does when the suite started with INT ignored, as a second copy started with '&' does"  fGateCtrlCIgnored
		fAssert "[dee4y] --list prints the steps and each one's test IDs, and runs nothing"  fGateList
		fAssert "[defmr] each step opens and closes with its time, numbered out of the steps that run, under a rule 79 wide"  fGateSteps
		fAssert "[defms] a step that fails closes with FAIL"  fGateStepFail
		fAssert "[defmt] the plan names the flag that turned each step off"  fGateStepsOff
		fAssert "[defmv] the run in the image numbers its steps from where the run out here left off"  fGateStepsBox
		fAssert "[defmw] the quick run's steps are its areas, and the plan lists those left out"  fGateStepsGate
		fAssert "[defmx] and the run in the image gives its step times in this box's time"  fGateStepsTz
		fAssert "[dee4z] --keep-temp keeps the run's temp folder, passed or failed, and says where"  fGateKeepTemp
		fAssert "[dee50] and keeps the containers, with the inner run's folder inside its own"  fGateKeepTempImage
		fAssert "[dee51] --keep-temp and --list refuse --install-hook and each other"  fGateKeepListRefuse
		fAssert "[dee5h] a run's folder is <start time>_<NNN> under HOST_TEMP, with TMPDIR, TEMP and TMP pointed at it and its pid in it"  fGateRunFolder
		fAssert "[dee5j] a run removes the project's run folders over 2 days old whose run is gone, and no other"  fGateStaleRuns
		fAssert "[defng] one line at the end of a run says what it removed, files and docker, and about what that freed"  fGateTidyLine
		fAssert "[deysa] the end line leaves out a size under a megabyte"  fGateTidySmall
		fAssert "[dee5k] a run in the image labels what it makes, and its end removes the run's containers, dangling images and older tags, and leaves the build cache to docker"  fGateDockerTidy
		fAssert "[dez7d] a run that passed in the image cuts the cache volume's Go module cache to what go.sum names, unless another run's container is up"  fGateModPrune
		fAssert "[dez7e] the module cache prune keeps what go.sum names and the toolchain, and takes out the rest"  fModPruneOnCache
		fAssert "[dez7f] go.sum names every module the SHCL 2.x build needs, so the prune leaves [ddg6f] what it builds from" \
			bash -c "git -C '${root}' show 53a62316dd3440cffada0c938b4cd8ad7351c36b:src-go/go.sum | awk '{ print \$1, \$2 }' | sort -u > '${gateDir}/sum-2x' \
				&& [[ -s '${gateDir}/sum-2x' && -z \"\$(awk '{ print \$1, \$2 }' '${root}/src-go/go.sum' | sort -u | comm -23 '${gateDir}/sum-2x' -)\" ]]"
		fAssert "[de5m9] stage 6 removes the demo's repos once the gif is drawn"  fGateDemoRemoved
		fAssert "[de55e] --leakcheck runs CodeQL over a copy of the module with its dependencies vendored in, once per release OS, and keeps the reports"  fGateCodeQL
		fAssert "[de55f] a CodeQL finding stops the run"  fGateCodeQLStops codeql-findings 'CodeQL findings; the reports are in .*/codeql_[0-9]+-[0-9]+ \]'
		fAssert "[de55g] and so does a CodeQL run that didn't finish"  fGateCodeQLStops codeql "CodeQL didn't finish"
		fAssert "[de55h] and so does a box without CodeQL, rather than skip it"  fGateNoCodeQL
		fAssert "[de55j] the newest 20 runs' CodeQL reports are kept, and a folder with anything else in it is left alone"  fGateCodeQLPrune
		fAssert "[de55k] the image's tag changes with CodeQL's sum"  fGateCodeQLSumInTag
		fAssert "[de5an] and with the Python bundle's sum"  fGateCodeQLSumInTag CODEQL_PY_SHA256
		fAssert "[de5ap] --leakcheck runs CodeQL's Python suite over the pipeline's Python files and the installed source of the libraries they import"  fGateCodeQLPython
		fAssert "[de54e] a full run audits the demo's Python libraries, and govulncheck takes in the test-only modules"  fGatePipAudit
		fAssert "[de54k] and a pip-audit finding stops it, pointing off the box to the container's pins"  fGatePipAuditFinds
		fAssert "[de8q2] --no-fuzz leaves out govulncheck and pip-audit with the rest of stage 3"  fGateNoFuzz
		fAssert "[ddg87] cicd.bash --help lists --no-remote" \
			bash -c "out=\$('${gateDir}/cicd/cicd.bash' --help) && grep -qE -- '^ +--no-remote ' <<< \"\$out\""
		fAssert "[ddrp4] cicd.bash --help lists --container" \
			bash -c "out=\$('${gateDir}/cicd/cicd.bash' --help) && grep -qE -- '^ +--container ' <<< \"\$out\""
		## Off since 2026-10-25: the quick run goes in the image too (2026102507133273), so --container
		## goes with it. [dedms] checks that in its place.
		# fAssert "[ddrp5] --container with --gate is refused"  fGateSays 2 'goes with a full run' --container --gate
		fAssert "[dedmq] --container with --install-hook is refused"  fGateSays 2 'goes with a run, not --install-hook' --container --install-hook
		fAssert "[dedmr] --backlog-run-quick runs in the image by default, and none of it here"  fGateQuickInImage
		fAssert "[dedms] and --no-container keeps it here, while --container is taken too"  fGateQuickHere
		fAssert "[dedmt] and a box without a working docker runs it here, with a warning"  fGateQuickNoDocker
		fAssert "[dedmv] and inside the container it starts no other"  fGateQuickInner
		fAssert "[dee90] go's lint tools get -buildvcs=false through GOFLAGS, after any the caller set"  fGateNoVcsStamps
		fAssert "[ddrp6] --container inside the container is refused"  fGateNested
		fAssert "[ddrp7] a plain run hands stages 1-4 to the image and runs none of them here"  fGateContainerRun
		fAssert "[debj1] its container is named and labeled for the run, and the output names it"  fGateContainerName
		fAssert "[dedq3] and capped at the run's core budget, at a low weight"  fGateContainerQuota
		fAssert "[df2tk] every container a run starts is capped at a third of the RAM or CICD_MEM_CAP, with no swap, first in line for the OOM killer"  fGateMemCap
		fAssert "[df2tm] the run goes in a user scope with the same cap, once, where systemd-run --user works"  fGateMemScope
		fAssert "[df350] a CICD_MEM_CAP with no unit, or under 1g, stops the run before it starts anything"  fGateMemCapUnit
		fAssert "[df351] the scope's probe passes the run's properties, so a systemd that refuses one runs as before"  fGateMemScopeProbe
		fAssert "[de4bx] and --quick goes in with them"  fGateContainerQuick
		fAssert "[de549] and --leakcheck too, and the soak test runs only in there"  fGateContainerLeak
		fAssert "[de5ma] and --no-leakcheck"  fGateContainerNoLeak
		fAssert "[de54f] the image's tag changes with the Python tools' lock"  fGateFileInTag container/requirements.txt
		fAssert "[dez69] and with the guard it copies in"  fGateFileInTag utility/include/safe-rm.sh
		fAssert "[df50z] and with markdownlint's lock"  fGateFileInTag container/markdownlint/package-lock.json
		fAssert "[ddrrn] and the demo gif as well"  fGateContainerDemo
		fAssert "[dedn8] dogfood and stage 7 build with the image's Go and copy here, and the harness is handed the image"  fGateContainerBuilds
		fAssert "[dedn9] and so do --quick's cross-builds"  fGateContainerQuickBuilds
		fAssert "[dedna] --no-container builds them here, whatever image the environment names"  fGateHereBuilds
		fAssert "[ddrs1] a box without a working docker runs them here, with a warning"  fGateNoDocker
		fAssert "[ddrs2] but --container there stops"  fGateNoDockerAsked
		fAssert "[ddrs3] --container and --no-container together are refused"  fGateSays 2 'opposites' -y --container --no-container
		fAssert "[ddrs4] a plain run inside the container starts no other"  fGateInnerPlain
		## A tool config.bash pins that the image never installs would leave the image without it.
		printf 'TOOL_VERSIONS+=("zzz=1")\n' >> "${gateDir}/cicd/config.bash"
		fAssert "[ddrp8] --container stops on a pinned tool the recipe doesn't take"  fGateSays 1 'no ARG VER_zzz' -y --container --no-sync
		cp "${root}/cicd/config.bash" "${gateDir}/cicd/config.bash"
		## Last on this fixture, since it makes it a git repo. Every tool is still a stub, so an
		## --install-hook that fell through into a full run would reach nothing outside it.
		git init --quiet "${gateDir}"
		cp "${root}/cicd/utility/pre-push.bash" "${gateDir}/cicd/utility/" 2>/dev/null || true
		fAssert "[dcmbk] cicd.bash --install-hook installs the hook and runs no stage"  fGateInstallHook

		## The PowerShell lint with the real pwsh and the repo's settings file, on a fixture of its
		## own. The settings have the 5.1 rule, and a file that won't parse must fail whatever
		## severity they ask for. The fixture's HOME hides a module installed for the user, so the
		## runs are told where it is.
		local gatePsModules=""
		# shellcheck disable=SC2016  ## pwsh's own variables.
		gatePsModules="$(pwsh -NoProfile -NonInteractive -Command '$m = Get-Module -ListAvailable PSScriptAnalyzer | Select-Object -First 1; if ($m) { Split-Path (Split-Path $m.ModuleBase) }' </dev/null 2>/dev/null || true)"
		# shellcheck disable=SC2016  ## PowerShell source, written as it is.
		if [[ -n "${gatePsModules}" ]]; then
			gateDir="${work}/gate-pwsh"
			fMakeGateFixture
			rm -f -- "${gateDir:?}/bin/pwsh"
			printf 'Get-ChildItem | Out-Null\n' > "${gateDir}/install.ps1"
			fAssert "[ddf5k] the real PowerShell lint passes a clean file"  fGatePwshSays 0 'OK: PSScriptAnalyzer clean'
			printf '$x = $null ?? 1\nWrite-Output $x\n' > "${gateDir}/cicd/utility/run-latest.ps1"
			fAssert "[ddf5m] and fails one that Windows PowerShell 5.1 can't parse"  fGatePwshSays 1 'PSUseCompatibleSyntax'
			printf 'function Get-Broken { param($a\n' > "${gateDir}/cicd/utility/run-latest.ps1"
			fAssert "[ddf5n] and fails one that doesn't parse at all"  fGatePwshSays 1 'MissingEndParenthesisInFunctionParameterList'
			printf 'if ($true) {\n  Write-Output 1\n}\n' > "${gateDir}/cicd/utility/run-latest.ps1"
			fAssert "[ddf83] and fails one indented two spaces"  fGatePwshSays 1 'PSUseConsistentIndentation'
		else
			fSkipBlock "real PowerShell lint checks (pwsh or PSScriptAnalyzer not installed)"
		fi
		## The same rule as the .ps1 files: no BOM, nothing outside ASCII.
		fAssert "[ddf5p] PSScriptAnalyzerSettings.psd1 is plain ASCII" \
			bash -c "[[ -z \$(LC_ALL=C tr -d '\\000-\\177' < '${root}/PSScriptAnalyzerSettings.psd1') ]]"

		## The demo stage, on a fixture of its own that is a git repo with tags. Only stage 6 runs,
		## and its build, generator and optimizer are stubs, so what is checked is the stamp each
		## commit hands the demo build and what the stage does with the result.
		gateDir="${work}/gate-demo"
		fMakeGateFixture
		git init --quiet -b main "${gateDir}"
		local demoEpoch="" demoBuildLine=""
		fGateDemoCommit 2026-01-01T00:00:00Z
		fAssert "[dcmd9] with no release tag the demo is built as 0.0.0 with no build number" \
			fGateDemoStamp '-X main.version=0.0.0 -X main.buildEpoch= -o '
		git -C "${gateDir}" tag vnext
		fAssert "[dcmda] a v tag that is not a version stamps nothing into the demo, and says so" \
			fGateDemoStamp '-X main.version=0.0.0 -X main.buildEpoch= -o ' '' "WARNING: .*'vnext' is not a version"
		git -C "${gateDir}" tag -d vnext >/dev/null
		## A release candidate sorts below its release only through versionsort.suffix. Without it
		## the candidate would stamp the demo.
		git -C "${gateDir}" tag v9.8.7-rc.1
		fGateDemoCommit 2026-02-01T00:00:00Z
		git -C "${gateDir}" tag v9.8.7
		fGateDemoCommit 2026-03-01T00:00:00Z
		demoEpoch="$(git -C "${gateDir}" log -1 --format=%ct 'v9.8.7^{commit}')"
		fAssert "[dcmdb] the demo renders from its own build, stamped with the newest release" \
			fGateDemoStamp "-X main.version=9.8.7 -X main.buildEpoch=${demoEpoch} -o ${gateDir}/src-go/gitsby-demo" "--bin ${gateDir}/src-go/gitsby-demo"
		demoBuildLine="$(fGateDemoBuild)"
		fAssert "[dcmdc] and removes that build afterwards" \
			bash -c "[[ -n '${demoBuildLine}' && ! -e '${gateDir}/src-go/gitsby-demo' ]]"
		## git's tag sort put a candidate suffixed after a dot above its release, which stamped the demo.
		git -C "${gateDir}" tag v9.8.7.rc2 v9.8.7-rc.1
		fAssert "[dfj8n] and a candidate suffixed after a dot doesn't take its release's place" \
			fGateDemoStamp "-X main.version=9.8.7 -X main.buildEpoch=${demoEpoch} -o "
		git -C "${gateDir}" tag -d v9.8.7.rc2 >/dev/null
		fGateDemoCommit 2026-04-01T00:00:00Z
		fAssert "[dcmdd] a later commit builds the demo identically, so the gif is left alone"  fGateDemoSame "${demoBuildLine}"
		fAssert "[dcmde] -q reaches the demo generator"  fGateDemoQuiet -q 1
		## Regression guard: -y is unattended, not quiet.
		fAssert "[dcmdf] and -y alone does not quiet it"  fGateDemoQuiet -y 0
		: > "${gateFail}/go-build"
		fAssert "[dcmdg] a failed demo build warns, renders nothing and the run goes on"  fGateDemoBuildFails
		rm -f -- "${gateFail:?}/go-build"
		fAssert "[de5aw] a demo gif that differs, drawn with another Pillow than the recorded one, is left alone with a warning"  fGateDemoDrift
		## Publish takes only the PUBLISH_PATHS files the run changed, never another edit in the tree.
		# shellcheck source=/dev/null
		(cd "${gateDir}" && source cicd/config.bash && printf '%s\n' "${TOOL_VERSIONS[@]}" | sed -n 's/^Pillow=//p') > "${gateFail}/pillow"
		printf old > "${gateDir}/assets/demo.gif"
		git -C "${gateDir}" add assets/demo.gif README.md && git -C "${gateDir}" commit --quiet -m gif -- assets/demo.gif README.md
		echo edit >> "${gateDir}/README.md"
		fGateOnly "demogif publish" -m 'hands off'
		fAssert "[dfjme] publish hands the publisher only the tracked files the run changed" \
			bash -c "[[ '${gateRc}' == 0 ]] && grep -qxF 'paths=[assets/demo.gif]' '${gateCalls}' && grep -qF 'the run changed 1 tracked file(s): assets/demo.gif' '${gateOut}'"
		printf edited > "${gateDir}/assets/demo.gif"
		fGateOnly "demogif publish" -m 'hands off'
		fAssert "[dfjmf] and leaves out one that was already edited when the run started" \
			bash -c "[[ '${gateRc}' == 0 ]] && grep -qxF 'paths=[]' '${gateCalls}' && grep -qF 'the run changed 0 tracked file(s)' '${gateOut}'"
		fAssert "[dfkwr] and stage 6 leaves that gif as it is, rather than moving the new render over it" \
			bash -c "[[ \"\$(cat '${gateDir}/assets/demo.gif')\" == edited && ! -e '${gateDir}/assets/demo.gif.new' ]] && grep -qF 'WARNING: Demo gif differs, but assets/demo.gif was already edited when the run started, so it stays as it is' '${gateOut}'"
		rm -f -- "${gateFail:?}/pillow"
		## The real publisher, told to commit one of two edited files. Its gitsby runs git, and its
		## rar is never called with the backup off but has to be there.
		local pubDir="${work}/pubscope"
		mkdir -p "${pubDir}/bin"
		fStub "${pubDir}/bin/gitsby" <<-'EOF'
			#!/usr/bin/env bash
			[[ "${1:-} ${2:-}" != "raw git" ]] || shift 2
			exec git "$@"
		EOF
		fStub "${pubDir}/bin/rar" <<< $'#!/usr/bin/env bash\nexit 1'
		git init --quiet --bare -b main "${pubDir}/origin.git"
		git init --quiet -b main "${pubDir}/repo"
		printf 'a\n' > "${pubDir}/repo/a.txt"; printf 'b\n' > "${pubDir}/repo/b.txt"
		git -C "${pubDir}/repo" add a.txt b.txt && git -C "${pubDir}/repo" commit --quiet -m init
		git -C "${pubDir}/repo" remote add origin "${pubDir}/origin.git" && git -C "${pubDir}/repo" push --quiet -u origin main 2>/dev/null
		echo a2 >> "${pubDir}/repo/a.txt"; echo b2 >> "${pubDir}/repo/b.txt"
		( cd "${pubDir}/repo" || exit 1; GIT_BACKUP_AND_PUBLISH_NOBACKUP=1 GIT_BACKUP_AND_PUBLISH_PATHS=a.txt PATH="${pubDir}/bin:${PATH}" \
			bash "${root}/cicd/utility/n8git_backup-and-publish" -q -m pub ) </dev/null >/dev/null 2>&1 || true
		fAssert "[dfjmg] the publisher commits and pushes only the files it's told, and leaves the other edit in the tree" \
			bash -c "[[ \"\$(git -C '${pubDir}/repo' show --name-only --format= HEAD)\" == a.txt && \"\$(git -C '${pubDir}/repo' diff --name-only)\" == b.txt && \"\$(git -C '${pubDir}/repo' rev-parse HEAD)\" == \"\$(git -C '${pubDir}/origin.git' rev-parse main)\" && -z \"\$(git -C '${pubDir}/repo' stash list)\" ]]"
		## cicd.bash hands it an empty list on every run that changed none of PUBLISH_PATHS, which
		## [dfjmf] pins. Set and empty is nothing to commit, not unset's whole tree.
		local pubHead="" pubRc=0; pubHead="$(git -C "${pubDir}/repo" rev-parse HEAD)"
		echo a3 >> "${pubDir}/repo/a.txt"
		GIT_BACKUP_AND_PUBLISH_PATHS='' fPubRun -q -m pub
		fAssert "[dfkvy] and told an empty list, commits nothing, with both edits left in the tree" \
			bash -c "[[ '${pubRc}' == 0 && \"\$(git -C '${pubDir}/repo' rev-parse HEAD)\" == '${pubHead}' && \"\$(git -C '${pubDir}/origin.git' rev-parse main)\" == '${pubHead}' && \"\$(git -C '${pubDir}/repo' diff --name-only | paste -sd ' ' -)\" == 'a.txt b.txt' && -z \"\$(git -C '${pubDir}/repo' stash list)\" ]]"
		## Its stash has to come back with --index, or another staged edit comes back unstaged.
		git -C "${pubDir}/repo" add b.txt && echo b3 >> "${pubDir}/repo/b.txt"
		GIT_BACKUP_AND_PUBLISH_PATHS=a.txt fPubRun -q -m pub
		fAssert "[dfkvz] and leaves another staged edit staged, with a later edit of it in the tree" \
			bash -c "[[ '${pubRc}' == 0 && \"\$(git -C '${pubDir}/repo' show --name-only --format= HEAD)\" == a.txt && \"\$(git -C '${pubDir}/repo' show :b.txt)\" == \$'b\\nb2' && \"\$(tail -n 1 '${pubDir}/repo/b.txt')\" == b3 && \"\$(git -C '${pubDir}/repo' rev-parse HEAD)\" == \"\$(git -C '${pubDir}/origin.git' rev-parse main)\" && -z \"\$(git -C '${pubDir}/repo' stash list)\" ]]"
		## A pull that fails, since origin moved on under a local commit.
		git clone --quiet "${pubDir}/origin.git" "${pubDir}/other" 2>/dev/null
		printf 'c\n' > "${pubDir}/other/c.txt" && git -C "${pubDir}/other" add c.txt && git -C "${pubDir}/other" commit --quiet -m c && git -C "${pubDir}/other" push --quiet 2>/dev/null
		echo a4 >> "${pubDir}/repo/a.txt" && git -C "${pubDir}/repo" commit --quiet -m local -- a.txt
		GIT_BACKUP_AND_PUBLISH_PATHS=a.txt fPubRun -q -m pub
		fAssert "[dfkw0] and when its pull fails, puts the staged edit back staged" \
			bash -c "[[ '${pubRc}' != 0 && \"\$(git -C '${pubDir}/repo' show :b.txt)\" == \$'b\\nb2' && \"\$(tail -n 1 '${pubDir}/repo/b.txt')\" == b3 && -z \"\$(git -C '${pubDir}/repo' stash list)\" ]] && grep -qF 'git pull --ff-only failed. The working tree is as it was.' '${pubDir}/out'"
		## A staged edit that the pull changes in the same place. --index can't put it back, and a
		## plain pop would drop it, since the tree holds none of it.
		git -C "${pubDir}/repo" fetch --quiet && git -C "${pubDir}/repo" reset --quiet --hard origin/main
		printf 'c\nmine\n' > "${pubDir}/repo/c.txt" && git -C "${pubDir}/repo" add c.txt && printf 'c\n' > "${pubDir}/repo/c.txt"
		printf 'c\ntheirs\n' > "${pubDir}/other/c.txt" && git -C "${pubDir}/other" commit --quiet -m theirs -- c.txt && git -C "${pubDir}/other" push --quiet 2>/dev/null
		GIT_BACKUP_AND_PUBLISH_PATHS=a.txt fPubRun -q -m pub
		fAssert "[dfkw1] and when the pull clashes with a staged edit, stops with the stash kept and nothing committed" \
			bash -c "[[ '${pubRc}' != 0 && \"\$(git -C '${pubDir}/repo' rev-parse HEAD)\" == \"\$(git -C '${pubDir}/other' rev-parse HEAD)\" && \"\$(git -C '${pubDir}/repo' rev-parse HEAD)\" == \"\$(git -C '${pubDir}/origin.git' rev-parse main)\" && \"\$(git -C '${pubDir}/repo' show 'stash@{0}^2:c.txt')\" == \$'c\\nmine' && \"\$(git -C '${pubDir}/repo' stash list --format=%s)\" == 'On main: auto-stash' ]] && grep -qF 'staged edits clash with what the pull brought in' '${pubDir}/out'"
		git -C "${pubDir}/repo" stash drop --quiet
		## An untracked file in the way of a pulled one also fails the pop with the tracked files
		## untouched. With nothing staged, that's not the clash above.
		echo mine > "${pubDir}/repo/u.txt"
		echo theirs > "${pubDir}/other/u.txt" && git -C "${pubDir}/other" add u.txt && git -C "${pubDir}/other" commit --quiet -m u && git -C "${pubDir}/other" push --quiet 2>/dev/null
		GIT_BACKUP_AND_PUBLISH_PATHS=a.txt fPubRun -q -m pub
		fAssert "[dfkw5] and an untracked file in the way is named as that, not as a staged clash" \
			bash -c "[[ '${pubRc}' != 0 && \"\$(git -C '${pubDir}/repo' show 'stash@{0}^3:u.txt')\" == mine ]] && grep -qF \"these untracked files weren't put back\" '${pubDir}/out' && ! grep -qF 'staged edits clash' '${pubDir}/out'"
		git -C "${pubDir}/repo" stash drop --quiet
		## cicd.bash runs it with --quiet and, after a blank answer at its prompt, no -m. It writes
		## the message itself, and never opens the editor.
		echo a5 >> "${pubDir}/repo/a.txt"
		GIT_EDITOR=false GIT_AUTO_MESSAGE='' GIT_BACKUP_AND_PUBLISH_MESSAGE='' GIT_BACKUP_AND_PUBLISH_PATHS=a.txt fPubRun --quiet
		fAssert "[dfkw3] and with --quiet and no message, commits under one of its own rather than opening the editor" \
			bash -c "[[ '${pubRc}' == 0 && \"\$(git -C '${pubDir}/repo' show --name-only --format= HEAD)\" == a.txt && \"\$(git -C '${pubDir}/repo' rev-parse HEAD)\" == \"\$(git -C '${pubDir}/origin.git' rev-parse main)\" ]] && grep -qxE 'pubscope [0-9]{8}-[0-9]{6}' <<< \"\$(git -C '${pubDir}/repo' log -1 --format=%s)\""
		gateDir="${work}/gate"

		## The stages the gate leaves out, on a fixture of their own that becomes a git repo with a
		## release tag and then an origin. Its go answers 'version -m' with each tool's recorded
		## version and 'test -list' with one fuzz target, and fails fuzzing on a marker of its own.
		## Its python3 logs where py_compile was told to put the cache, and whether that existed.
		gateDir="${work}/gate-pipe"
		fMakeGateFixture
		local gateRc=0 gatePipeTools="" gatePyCache="" gateDest=""
		local gateOrigin="${work}/gate-pipe-origin.git" gateOther="${work}/gate-pipe-other"
		# shellcheck source=/dev/null
		gatePipeTools="$(cd "${root}" && source cicd/config.bash && echo "${GO_TOOL_VERSIONS[*]}")"
		fStub "${gateDir}/bin/go" <<-EOF
			#!/usr/bin/env bash
			printf '%s\n' "go \$*" >> '${gateCalls}'
			case "\${1:-} \${2:-}" in
				"version -m") for s in ${gatePipeTools}; do [[ "\${s%%=*}" != "\$(basename "\${3:-}")" ]] || printf 'mod\tx\t%s\th1:x\n' "\${s#*=}"; done; exit 0 ;;
				"env GOPATH") echo '${gateDir}/gopath'; exit 0 ;;
				"test -p") [[ ! -e '${gateFail}/go-testlist' ]] || { echo 'a_test.go:3:1: syntax error' >&2; exit 1; }
					[[ -e '${gateFail}/go-testlist-none' ]] || echo FuzzA; printf 'ok  \tgitsby\t0.01s\n'; exit 0 ;;
				"test -race") if [[ -e '${gateFail}/go-test' ]]; then printf -- '--- FAIL: TestA (0.00s)\n    a_test.go:4: boom\n'
					else printf -- '=== RUN   TestA\n--- PASS: TestA (0.00s)\n    --- PASS: TestA/sub (0.00s)\n--- PASS: TestC (0.00s)\n'; fi ;;
			esac
			[[ "\$*" != *" -fuzz "* || ! -e '${gateFail}/go-fuzz' ]] || { printf -- 'fuzz: crasher input: "x"\\n    Failing input written to testdata/fuzz/FuzzA/0123abcd\\n'; exit 1 ;}
			## What go prints when a worker stops at -fuzztime under load. The once form clears itself.
			[[ "\$*" != *" -fuzz "* || ! -e '${gateFail}/go-fuzz-noinput' ]] || { printf -- '--- FAIL: FuzzA (5.42s)\\n    context deadline exceeded\\n'; exit 1 ;}
			[[ "\$*" != *" -fuzz "* || ! -e '${gateFail}/go-fuzz-noinput-once' ]] || { mv '${gateFail}/go-fuzz-noinput-once' '${gateFail}/go-fuzz-noinput-used'; printf -- '--- FAIL: FuzzA (5.42s)\\n    context deadline exceeded\\n'; exit 1 ;}
			[[ ! -e "${gateFail}/go-\${1:-}" ]] || exit 1
			o=''; for a in "\$@"; do [[ "\${o}" != 1 ]] || : > "\${a}"; o=''; [[ "\${a}" != -o ]] || o=1; done
		EOF
		fGateStub "${gateDir}/bin/python3" python3 "printf 'pycache %s %s\n' \"\${PYTHONPYCACHEPREFIX:-unset}\" \"\$([[ -d \"\${PYTHONPYCACHEPREFIX:-}\" ]] && echo dir || echo nodir)\" >> '${gateCalls}'"
		## Where 'go install' puts it and not on PATH, which is how it sits on a box that never
		## added GOPATH/bin. The version check looked on PATH only, and skipped it without a word.
		mkdir -p "${gateDir}/gopath/bin"
		fGateStub "${gateDir}/gopath/bin/goversioninfo" goversioninfo
		fAssert "[dd5fj] the gate says nothing about lint tool versions that match the recorded set"  fGateNoDrift
		fAssert "[dd814] and finds a Go tool under GOPATH to ask" \
			bash -c "grep -q '^go version -m .*/goversioninfo\$' '${gateCalls}'"
		gatePyCache="$(sed -n 's/^pycache \(.*\) dir$/\1/p' "${gateCalls}")"
		fAssert "[dd5fk] py_compile writes its cache to a folder of its own, removed afterwards" \
			bash -c "[[ -n '${gatePyCache}' && ! -e '${gatePyCache}' ]]"
		git init --quiet -b main "${gateDir}"
		printf '%s\n' 1 2 3 4 5 6 7 8 > "${gateDir}/notes.txt"
		git -C "${gateDir}" add --all
		git -C "${gateDir}" commit --quiet -m init
		git -C "${gateDir}" tag v9.8.7
		echo two >> "${gateDir}/README.md"
		git -C "${gateDir}" commit --quiet -m two -- README.md
		echo edited >> "${gateDir}/README.md"
		printf 'package main\n\nfunc FuzzA(f *testing.F) { // [aaaaa]\n}\nfunc TestA(t *testing.T) { // [aaaab]\n}\n' > "${gateDir}/src-go/a_test.go"
		fGateOnly test
		fAssert "[dd6vy] the unit tests print a line per test with its ID, and none for a subtest" \
			bash -c "grep -qxF '  PASS aaaab TestA' '${gateOut}' && grep -qxF '  PASS TestC' '${gateOut}' && ! grep -qF -- '=== RUN' '${gateOut}' && ! grep -qF 'TestA/sub' '${gateOut}'"
		fAssert "[dd5fm] a build names the commit it was built from, and -dirty for uncommitted source" \
			fGateRanCalling 0 '^go build .* -X main\.version=9\.8\.7-1-g[0-9a-f]+-dirty -X main\.buildEpoch='
		fAssert "[dd5fn] and reads that after the remote sync, which can move HEAD" \
			awk '/^\tfStep sync$/{s=NR} /^goVersion=/{g=NR} END{exit !(s && g > s)}' "${root}/cicd/cicd.bash"
		: > "${gateFail}/go-test"
		fGateOnly test
		rm -f -- "${gateFail:?}/go-test"
		fAssert "[dd6vz] and a failing one stops the run, with its line and its output" \
			bash -c "[[ '${gateRc}' == 1 ]] && grep -qxF '  FAIL aaaab TestA' '${gateOut}' && grep -qF 'a_test.go:4: boom' '${gateOut}' && grep -qF 'go test failures' '${gateOut}'"
		git -C "${gateDir}" checkout --quiet -- README.md
		## Stage 3 without --quick. 'go test -list' failing is swallowed there, so a target list
		## that came back empty would pass having fuzzed nothing. The leak checks have checks of their own.
		fGateOnly fuzz --no-leakcheck
		fAssert "[dd5fp] stage 3 runs the fuzz harness, fuzzes each target the module lists, and counts spawns" \
			fGateRanCalling 0 '^fuzz\.bash' '^go test -run \^\$ -fuzz \^FuzzA\$ -fuzztime 5s -parallel [0-9]+ \.$' '^spawn-count\.bash'
		fAssert "[dd6g0] and prints each target on a line of its own, with its test ID"  fGateRanSaying 0 '^  PASS aaaaa FuzzA$'
		## With no test step, fuzz.bash and the spawn counts ran whatever build was on disk.
		fAssert "[df340] and builds first when the test step is off" \
			awk '/^go build /{b=NR} /^fuzz\.bash/{f=NR} /^spawn-count\.bash/{c=NR} END{exit !(b && f > b && c > b)}' "${gateCalls}"
		fGateOnly parity
		fAssert "[df341] the parity step builds first when the test step is off" \
			bash -c "[[ '${gateRc}' == 0 ]] && awk '/^go build /{b=NR} /^parity\\.bash/{p=NR} END{exit !(b && p > b)}' '${gateCalls}'"
		fGateOnly "test fuzz parity" --no-leakcheck
		fAssert "[df342] and a run with all three steps builds once" \
			bash -c "[[ '${gateRc}' == 0 && \"\$(grep -c '^go build ' '${gateCalls}')\" == 1 ]]"
		## Its failure and an empty list both went to a loop of no passes, which printed OK.
		: > "${gateFail}/go-testlist"
		fGateOnly fuzz --no-leakcheck
		rm -f -- "${gateFail:?}/go-testlist"
		fAssert "[df343] the native fuzzing fails when go test -list fails, with what go said" \
			bash -c "[[ '${gateRc}' == 1 ]] && grep -qF 'go test -list failed' '${gateOut}' && grep -qF 'a_test.go:3:1: syntax error' '${gateOut}' && ! grep -qF 'OK: native fuzz targets' '${gateOut}'"
		: > "${gateFail}/go-testlist-none"
		fGateOnly fuzz --no-leakcheck
		rm -f -- "${gateFail:?}/go-testlist-none"
		fAssert "[df344] and when it lists no target"  fGateRanSaying 1 'go test -list found no fuzz targets'
		## With no build to run, parity.bash said it was skipping, and passed.
		local parNo="${work}/parity-nobuild"
		mkdir -p "${parNo}/cicd/utility/include" "${parNo}/legacy/bin" "${parNo}/src-go"
		cp "${root}/cicd/parity.bash" "${root}/cicd/config.bash" "${parNo}/cicd/"
		cp "${root}/cicd/utility/include/safe-rm.bash" "${parNo}/cicd/utility/include/"
		: > "${parNo}/legacy/bin/gitsby"
		fAssert "[df345] parity.bash fails when there is no build to compare" \
			bash -c "out=\$('${parNo}/cicd/parity.bash' 2>&1); [[ \$? == 1 ]] && grep -qF 'parity: No build at src-go/gitsby' <<< \"\${out}\""
		: > "${gateFail}/go-fuzz"
		fGateOnly fuzz
		rm -f -- "${gateFail:?}/go-fuzz"
		fAssert "[dd5fq] and a crasher stops the run, naming the target"  fGateRanSaying 1 'Fuzzing found a crasher in FuzzA'
		fAssert "[deh0c] and prints what go said about it"  fGateRanSaying 1 '^fuzz: crasher input'
		fAssert "[df3gx] and stops at once, with no second try" \
			bash -c "[[ \"\$(grep -c -- ' -fuzz \\^FuzzA' '${gateCalls}')\" == 1 ]]"
		## A fuzz run that stopped on its deadline under load was reported as a crasher, with nothing saved.
		: > "${gateFail}/go-fuzz-noinput-once"
		fGateOnly fuzz --no-leakcheck
		rm -f -- "${gateFail:?}/go-fuzz-noinput-used"
		fAssert "[df3gy] a fuzz failure that saves no input runs the target once more, and passes when that one does" \
			bash -c "[[ '${gateRc}' == 0 && \"\$(grep -c -- ' -fuzz \\^FuzzA' '${gateCalls}')\" == 2 ]] && grep -qF 'FuzzA failed and saved no failing input, so running it once more' '${gateOut}' && grep -qxF '  PASS aaaaa FuzzA' '${gateOut}' && ! grep -qF crasher '${gateOut}'"
		: > "${gateFail}/go-fuzz-noinput"
		fGateOnly fuzz --no-leakcheck
		rm -f -- "${gateFail:?}/go-fuzz-noinput"
		fAssert "[df3gz] and fails without calling it a crasher when the second run saves none either" \
			bash -c "[[ '${gateRc}' == 1 ]] && grep -qF 'Fuzzing FuzzA failed twice and saved no failing input' '${gateOut}' && grep -qF 'context deadline exceeded' '${gateOut}' && ! grep -qF crasher '${gateOut}'"
		: > "${gateFail}/fuzz"
		fGateOnly fuzz
		rm -f -- "${gateFail:?}/fuzz"
		fAssert "[dd5fr] and so does a failing fuzz harness"  fGateRanCalling 1 '^fuzz\.bash'
		: > "${gateFail}/spawn-count"
		fGateOnly fuzz
		rm -f -- "${gateFail:?}/spawn-count"
		fAssert "[dd5fs] and a spawn count that rose"  fGateRanSaying 1 'Spawn counts regressed'
		fAssert "[dd5ft] the module has at least five fuzz targets for stage 3 to find" \
			bash -c "[[ \"\$(cd '${root}/src-go' && env -u XDG_CONFIG_HOME -u APPDATA go test -list 'Fuzz.*' . | grep -c '^Fuzz')\" -ge 5 ]]"
		## Stage 5 on a box with none of the shared dirs, then with the first one this box's target names.
		mkdir -p "${gateDir}/home/.local/bin"
		fGateOnly dogfood
		fAssert "[dd5fv] dogfood falls back to ~/.local/bin for the target this box runs, and only that one" \
			bash -c "[[ '${gateRc}' == 0 && -f '${gateDir}/home/.local/bin/gitsby' && ! -e '${gateDir}/home/.local/bin/gitsby.exe' ]]"
		fAssert "[dd5fw] and says the other targets have nowhere to go" \
			bash -c "grep -qF 'WARNING: No windows/amd64 dogfood dest exists/writable' '${gateOut}' && grep -qF 'WARNING: No darwin/universal dogfood dest exists/writable' '${gateOut}'"
		gateDest="$(cd "${gateDir}" && HOME="${gateDir}/home" bash -c 'source cicd/config.bash && echo "${DOGFOOD_DESTS_LINUX_AMD64[0]}"')"
		mkdir -p "${gateDest}"
		rm -f -- "${gateDir:?}/home/.local/bin/gitsby"
		fGateOnly dogfood
		fAssert "[dd5fx] a configured dest that exists wins over the fallback" \
			bash -c "[[ '${gateRc}' == 0 && -f '${gateDest}/gitsby' && ! -e '${gateDir}/home/.local/bin/gitsby' ]]"
		rm -f -- "${gateDest:?}/gitsby"
		fGateOnly dogfood --quick
		fAssert "[de4bv] --quick dogfoods every target, not only this box's" \
			bash -c "[[ '${gateRc}' == 0 && -f '${gateDest}/gitsby' ]] && grep -qF 'WARNING: No windows/amd64 dogfood dest exists/writable' '${gateOut}' && grep -qF 'WARNING: No darwin/universal dogfood dest exists/writable' '${gateOut}'"
		## Stage 7 hands its harness a universal Mac build joined the way dogfood joins one, and a
		## build for each Unix box's target.
		fRemoteBoxes "${gateDir}/cicd/config.bash"
		fGateOnly remote
		fAssert "[ddg83] stage 7 builds the universal Mac binary and the Unix ones, hands them to the remote harness and removes them" \
			bash -c "[[ '${gateRc}' == 0 && ! -e '${gateDir}/src-go/gitsby-darwin-universal' && ! -e '${gateDir}/src-go/gitsby-freebsd-amd64' && ! -e '${gateDir}/src-go/gitsby-linux-arm64' ]] && grep -qE '^\\[ [0-9]{8}-[0-9]{6}\\.[0-9]{2}: Step 1 of 1; Starting Remote tests \\]\$' '${gateOut}' && grep -qF 'macho-universal.bash ${gateDir}/src-go/gitsby-darwin-universal ' '${gateCalls}' && grep -qxF 'remote-tests.bash --mac-bin ${gateDir}/src-go/gitsby-darwin-universal --bin freebsd/amd64 ${gateDir}/src-go/gitsby-freebsd-amd64 --bin linux/arm64 ${gateDir}/src-go/gitsby-linux-arm64' '${gateCalls}'"
		fGateOnly remote --quick
		fAssert "[ddg84] and --quick leaves it out, saying so" \
			bash -c "[[ '${gateRc}' == 0 ]] && ! grep -qE '^(remote-tests|macho-universal)\.bash' '${gateCalls}' && grep -qF 'Remote tests ........: (skipped --quick), cross-builds only: ' '${gateOut}' && grep -qE 'Step 1 of 1; Starting Cross-builds \\]\$' '${gateOut}'"
		fAssert "[de4bt] but still cross-builds the Unix boxes' targets, and removes each build" \
			bash -c "[[ '${gateRc}' == 0 && ! -e '${gateDir}/src-go/gitsby-freebsd-amd64' && ! -e '${gateDir}/src-go/gitsby-linux-arm64' ]] && grep -qE '^go build .* -o ${gateDir}/src-go/gitsby-freebsd-amd64( |\$)' '${gateCalls}' && grep -qE '^go build .* -o ${gateDir}/src-go/gitsby-linux-arm64( |\$)' '${gateCalls}' && grep -qxF '[ OK: cross-built freebsd/amd64 linux/arm64 ]' '${gateOut}'"
		## The run in the container gets --no-remote, and the builds are done out here.
		fGateOnly remote --quick --no-remote
		fAssert "[de4c5] and with --no-remote as well, builds nothing there" \
			bash -c "[[ '${gateRc}' == 0 ]] && ! grep -qE '^go build ' '${gateCalls}' && grep -qxF 'Remote tests ........: (skipped --no-remote)' '${gateOut}' && ! grep -qF 'Starting Cross-builds' '${gateOut}'"
		: > "${gateFail}/remote-tests"
		fGateOnly remote
		rm -f -- "${gateFail:?}/remote-tests"
		fAssert "[ddg85] and a failure there stops the run, with the build still removed" \
			bash -c "[[ '${gateRc}' == 1 && ! -e '${gateDir}/src-go/gitsby-darwin-universal' ]] && grep -qF 'Remote tests failed' '${gateOut}'"
		fGateOnly publish -m 'hands off'
		fAssert "[dd5fy] -m hands its message to the publisher"  fGateRanCalling 0 '^n8git_backup-and-publish --quiet -m hands off$'
		fGateOnly publish --message='hands off'
		fAssert "[dd5fz] and so does --message="  fGateRanCalling 0 '^n8git_backup-and-publish --quiet -m hands off$'
		## A blank answer leaves the message to the publisher, which writes one under --quiet ([dfkw3]).
		fGateOnlyAnswering '' publish
		fAssert "[dfkw2] a blank answer at the message prompt is an automatic message, as the plan says" \
			bash -c "[[ '${gateRc}' == 0 ]] && grep -qxF 'n8git_backup-and-publish --quiet' '${gateCalls}' && grep -qxF 'Publish (last) ......: cicd/utility/n8git_backup-and-publish (will prompt for message; blank = automatic message)' '${gateOut}'"
		fAssert "[dfkw4] and --help says so, with no editor anywhere in it" \
			bash -c "out=\$('${gateDir}/cicd/cicd.bash' --help) && grep -qF '(blank = automatic message; Ctrl+C aborts the whole run)' <<< \"\$out\" && ! grep -qi editor <<< \"\$out\""
		## Stage 0 against a real origin: behind, behind with an edit in the tree, diverged, and gone.
		git init --quiet --bare -b main "${gateOrigin}"
		git -C "${gateDir}" remote add origin "${gateOrigin}"
		git -C "${gateDir}" push --quiet -u origin main 2>/dev/null
		git clone --quiet "${gateOrigin}" "${gateOther}" 2>/dev/null
		fGateUpstream one
		fGateOnly sync
		fAssert "[dd5g0] stage 0 fast-forwards a tree that is only behind" \
			bash -c "[[ '${gateRc}' == 0 && \"\$(git -C '${gateDir}' rev-parse HEAD)\" == \"\$(git -C '${gateOther}' rev-parse HEAD)\" ]] && grep -qF 'fast-forwarding 1 commit(s) from origin' '${gateOut}'"
		fAssert "[dd5g1] under its step line"  grep -qE '^\[ [0-9]{8}-[0-9]{6}\.[0-9]{2}: Step 1 of 1; Starting Remote sync \]$' "${gateOut}"
		## The same file on both sides, far enough apart to merge. Without --autostash git refuses.
		fGateUpstream two notes.txt
		sed -i.bak 's/^1$/edited/' "${gateDir}/notes.txt" && rm -f "${gateDir:?}/notes.txt.bak"
		fGateOnly sync
		fAssert "[dd5g2] and carries an uncommitted edit across the fast-forward" \
			bash -c "[[ '${gateRc}' == 0 && \"\$(git -C '${gateDir}' rev-parse HEAD)\" == \"\$(git -C '${gateOther}' rev-parse HEAD)\" && \"\$(head -n 1 '${gateDir}/notes.txt')\" == edited && \"\$(tail -n 1 '${gateDir}/notes.txt')\" == two ]]"
		git -C "${gateDir}" commit --quiet -m local -- notes.txt
		fGateUpstream three
		echo wip >> "${gateDir}/notes.txt"
		fGateOnly sync
		fAssert "[dfjmb] stage 0 merges a diverged origin that merges clean, with a merge commit" \
			bash -c "[[ '${gateRc}' == 0 && \"\$(git -C '${gateDir}' rev-parse HEAD^2)\" == \"\$(git -C '${gateOther}' rev-parse HEAD)\" ]] && grep -qF 'merging 1 commit(s) from origin into 1 local' '${gateOut}'"
		fAssert "[dfjmc] and carries an uncommitted edit across the merge" \
			bash -c "[[ \"\$(tail -n 1 '${gateDir}/notes.txt')\" == wip && -z \"\$(git -C '${gateDir}' stash list)\" ]]"
		## Both sides add a line at the end of one file, so these two don't merge.
		echo mine >> "${gateDir}/upstream.txt" && git -C "${gateDir}" commit --quiet -m mine -- upstream.txt
		fGateUpstream four
		local syncHead=""; syncHead="$(git -C "${gateDir}" rev-parse HEAD)"
		fGateOnly sync
		fAssert "[dd5g3] a tree that diverged from origin and doesn't merge clean stops the run"  fGateRanSaying 1 'Diverged from origin: 3 local, 1 remote, and they don.t merge clean'
		fAssert "[dfjmd] and is left as it was, its uncommitted edit included" \
			bash -c "[[ \"\$(git -C '${gateDir}' rev-parse HEAD)\" == '${syncHead}' && \"\$(git -C '${gateDir}' diff --name-only HEAD -- notes.txt upstream.txt)\" == notes.txt && \"\$(tail -n 1 '${gateDir}/notes.txt')\" == wip && -z \"\$(git -C '${gateDir}' stash list)\" ]] && ! git -C '${gateDir}' rev-parse -q --verify MERGE_HEAD"
		## Commits that merge clean, under an edit in the tree that clashes with origin's. git
		## makes the merge, can't put the edit back, and still exits 0.
		git -C "${gateDir}" reset --quiet --hard '@{u}'
		echo local > "${gateDir}/local.txt" && git -C "${gateDir}" add local.txt && git -C "${gateDir}" commit --quiet -m local -- local.txt
		fGateUpstream five notes.txt
		echo clash >> "${gateDir}/notes.txt"
		echo staged >> "${gateDir}/local.txt" && git -C "${gateDir}" add local.txt
		syncHead="$(git -C "${gateDir}" rev-parse HEAD)"
		fGateOnly sync
		fAssert "[dfk07] stage 0 stops when an uncommitted edit clashes with what it merged in"  fGateRanSaying 1 'Uncommitted edits clash with origin in notes.txt, so the merge was backed out'
		fAssert "[dfk08] and backs the merge out, with the edits put back and the staged one still staged" \
			bash -c "[[ \"\$(git -C '${gateDir}' rev-parse HEAD)\" == '${syncHead}' && \"\$(tail -n 1 '${gateDir}/notes.txt')\" == clash && \"\$(git -C '${gateDir}' diff --cached --name-only)\" == local.txt && \"\$(git -C '${gateDir}' diff --name-only)\" == notes.txt && -z \"\$(git -C '${gateDir}' stash list)\" && -z \"\$(git -C '${gateDir}' ls-files -u)\" ]]"
		## The same over a fast-forward, with a stash entry of the user's that has to stay.
		git -C "${gateDir}" reset --quiet --hard '@{u}'
		echo older >> "${gateDir}/upstream.txt" && git -C "${gateDir}" stash push --quiet -m older
		fGateUpstream six notes.txt
		echo clash >> "${gateDir}/notes.txt"
		syncHead="$(git -C "${gateDir}" rev-parse HEAD)"
		fGateOnly sync
		fAssert "[dfk09] and when one clashes with what it fast-forwarded over"  fGateRanSaying 1 'Uncommitted edits clash with origin in notes.txt, so the merge was backed out'
		fAssert "[dfk0a] and backs that out too, with the edit put back and the older stash entry left alone" \
			bash -c "[[ \"\$(git -C '${gateDir}' rev-parse HEAD)\" == '${syncHead}' && \"\$(tail -n 1 '${gateDir}/notes.txt')\" == clash && \"\$(git -C '${gateDir}' diff --name-only HEAD)\" == notes.txt && \"\$(git -C '${gateDir}' stash list --format=%s)\" == 'On main: older' && -z \"\$(git -C '${gateDir}' ls-files -u)\" ]]"
		## Staged edits stay staged over a fast-forward and a merge that go in clean: a file staged
		## and then edited again, and a new file that is only staged. git puts an autostash back
		## without --index, which unstaged both.
		git -C "${gateDir}" reset --quiet --hard '@{u}'
		fGateUpstream seven
		echo staged >> "${gateDir}/notes.txt" && git -C "${gateDir}" add notes.txt && echo later >> "${gateDir}/notes.txt"
		echo new > "${gateDir}/new.txt" && git -C "${gateDir}" add new.txt
		fGateOnly sync
		fAssert "[dfkwk] stage 0 keeps staged edits staged over a fast-forward, and the user's stash entry as it was" \
			bash -c "[[ '${gateRc}' == 0 && \"\$(git -C '${gateDir}' rev-parse HEAD)\" == \"\$(git -C '${gateOther}' rev-parse HEAD)\" && \"\$(git -C '${gateDir}' show :notes.txt | tail -n 1)\" == staged && \"\$(tail -n 1 '${gateDir}/notes.txt')\" == later && \"\$(git -C '${gateDir}' diff --cached --name-only | paste -sd ' ' -)\" == 'new.txt notes.txt' && \"\$(git -C '${gateDir}' stash list --format=%s)\" == 'On main: older' ]]"
		git -C "${gateDir}" reset --quiet --hard '@{u}'
		echo mine > "${gateDir}/mine.txt" && git -C "${gateDir}" add mine.txt && git -C "${gateDir}" commit --quiet -m mine -- mine.txt
		fGateUpstream eight
		echo staged >> "${gateDir}/notes.txt" && git -C "${gateDir}" add notes.txt && echo later >> "${gateDir}/notes.txt"
		echo new > "${gateDir}/new.txt" && git -C "${gateDir}" add new.txt
		fGateOnly sync
		fAssert "[dfkwm] and over a merge" \
			bash -c "[[ '${gateRc}' == 0 && \"\$(git -C '${gateDir}' rev-parse HEAD^2)\" == \"\$(git -C '${gateOther}' rev-parse HEAD)\" && \"\$(git -C '${gateDir}' show :notes.txt | tail -n 1)\" == staged && \"\$(tail -n 1 '${gateDir}/notes.txt')\" == later && \"\$(git -C '${gateDir}' diff --cached --name-only | paste -sd ' ' -)\" == 'new.txt notes.txt' && \"\$(git -C '${gateDir}' stash list --format=%s)\" == 'On main: older' ]]"
		fAssert "[dfkwq] and the plan says a diverged branch is merged"  grep -qxF 'Remote sync .........: fast-forward from origin first, or merge it when diverged' "${gateOut}"
		## Nothing to carry over makes no stash entry, so the one there is the user's and stays.
		git -C "${gateDir}" reset --quiet --hard '@{u}'
		fGateUpstream nine
		fGateOnly sync
		fAssert "[dfkwn] and with nothing to carry over, leaves the user's stash entry in the stash" \
			bash -c "[[ '${gateRc}' == 0 && \"\$(git -C '${gateDir}' rev-parse HEAD)\" == \"\$(git -C '${gateOther}' rev-parse HEAD)\" && -z \"\$(git -C '${gateDir}' status --porcelain --untracked-files=no)\" && \"\$(git -C '${gateDir}' stash list --format=%s)\" == 'On main: older' ]]"
		## A staged edit where origin changed the same lines: --index puts nothing back and leaves no
		## unmerged file to name.
		fGateUpstream ten notes.txt
		echo mine >> "${gateDir}/notes.txt" && git -C "${gateDir}" add notes.txt
		syncHead="$(git -C "${gateDir}" rev-parse HEAD)"
		fGateOnly sync
		fAssert "[dfkwp] a staged edit that clashes with what came in stops the run, named, with the edit still staged" \
			bash -c "[[ '${gateRc}' == 1 && \"\$(git -C '${gateDir}' rev-parse HEAD)\" == '${syncHead}' && \"\$(git -C '${gateDir}' show :notes.txt | tail -n 1)\" == mine && -z \"\$(git -C '${gateDir}' diff --name-only)\" && \"\$(git -C '${gateDir}' stash list --format=%s)\" == 'On main: older' && -z \"\$(git -C '${gateDir}' ls-files -u)\" ]] && grep -qF 'Uncommitted edits clash with origin in notes.txt, so the merge was backed out' '${gateOut}'"
		git -C "${gateDir}" remote set-url origin "${work}/gate-pipe-nowhere.git"
		fGateOnly sync
		fAssert "[dd5g4] an origin it can't reach is a warning, not a stop"  fGateRanSaying 0 "WARNING: Can't reach origin"
		fGateOnly ''
		fAssert "[dd5g5] --no-sync skips it, and says so"  fGateRanSaying 0 '^Remote sync \.+: \(skipped --no-sync\)$'
		gateDir="${work}/gate"

		## The hook. Its stub cicd.bash logs where it ran, what it was given, the marker file it saw
		## and two variables git sets for hooks, and fails when the marker reads "fail". Physical
		## paths, since git reports them that way.
		local hookDir; hookDir="$(cd "${work}" && pwd -P)/hook"
		local hookOrigin="${hookDir}/origin.git" hookRepo="${hookDir}/repo" hookLog="${hookDir}/gate.log" hookOut="${hookDir}/push.txt"
		local hookFile="${hookDir}/repo/.git/hooks/pre-push" hookSnap="${hookDir}/repo/.git/gitsby-gate" hookRc=0 hookSum="" hookShort="" hookRemote=""
		mkdir -p "${hookDir}"
		git init --quiet --bare -b main "${hookOrigin}"
		git clone --quiet "${hookOrigin}" "${hookRepo}" 2>/dev/null
		mkdir -p "${hookRepo}/cicd/utility" "${hookRepo}/sub"
		## Absent from a tree that predates the gate. Every check below then fails, not the suite.
		cp "${root}/cicd/utility/pre-push.bash" "${hookRepo}/cicd/utility/" 2>/dev/null || true
		echo keep > "${hookRepo}/sub/keep.txt"
		echo good > "${hookRepo}/marker.txt"
		fStub "${hookRepo}/cicd/cicd.bash" <<-EOF
			#!/usr/bin/env bash
			case "\${1:-}" in --gate) ;; esac
			printf '%s|%s|%s|GIT_PREFIX=%s|GIT_DIR=%s|status=%s\n' "\$(pwd -P)" "\$*" "\$(cat marker.txt)" "\${GIT_PREFIX-unset}" "\${GIT_DIR-unset}" "\$(git status --porcelain --untracked-files=all | wc -l)" >> '${hookLog}'
			[[ "\$(cat marker.txt)" != fail ]]
		EOF
		git -C "${hookRepo}" add --all
		git -C "${hookRepo}" commit --quiet -m init
		git -C "${hookRepo}" push --quiet -u origin main 2>/dev/null

		fAssert "[dcmax] install writes an executable pre-push hook" \
			bash -c "'${hookRepo}/cicd/utility/pre-push.bash' --install && grep -qxF '## gitsby pre-push gate - installed by cicd/cicd.bash --install-hook' '${hookFile}' && [[ \"\$(fMode '${hookFile}')\" == 755 ]]"
		hookSum="$(sha256sum "${hookFile}" 2>/dev/null || true) $(fInode "${hookFile}" 2>/dev/null || true)"
		fAssert "[dcmay] and a second install changes nothing" \
			bash -c "'${hookRepo}/cicd/utility/pre-push.bash' --install && [[ \"\$(sha256sum '${hookFile}') \$(fInode '${hookFile}')\" == '${hookSum}' ]]"
		## A hook from an earlier version of this script: the marker line, other text beneath it.
		# shellcheck disable=SC2016  ## written as text, for the hook to expand.
		printf '%s\n' '#!/usr/bin/env bash' '## gitsby pre-push gate - installed by cicd/cicd.bash --install-hook' \
			'exec "$(git rev-parse --show-toplevel)/cicd/utility/pre-push.bash" "$@"' > "${hookFile}"
		fAssert "[dcmbm] and an older hook of ours is replaced" \
			bash -c "out=\$('${hookRepo}/cicd/utility/pre-push.bash' --install) && grep -qxF 'pre-push: Updated ${hookFile}' <<< \"\$out\" && out=\$('${hookRepo}/cicd/utility/pre-push.bash' --install) && grep -qF 'Already installed' <<< \"\$out\""
		## Fresh clones for the refusals, so none of them depends on the install above.
		local hookRepo3="${hookDir}/repo3" hookRepo4="${hookDir}/repo4" hookRepo5="${hookDir}/repo5"
		local hookElsewhere="${hookDir}/hooks-elsewhere" hookUname="${hookDir}/uname-bin" hookForeign=""
		git clone --quiet "${hookOrigin}" "${hookRepo3}"
		mkdir -p "${hookRepo3}/.git/hooks"
		printf '#!/bin/sh\necho mine\n' > "${hookRepo3}/.git/hooks/pre-push"
		hookForeign="$(sha256sum < "${hookRepo3}/.git/hooks/pre-push")"
		fAssert "[dcmaz] install leaves a hook it did not write alone" \
			bash -c "out=\$('${hookRepo3}/cicd/utility/pre-push.bash' --install 2>&1); [[ \$? == 1 ]] && grep -qF '${hookRepo3}/.git/hooks/pre-push' <<< \"\$out\" && [[ \"\$(sha256sum < '${hookRepo3}/.git/hooks/pre-push')\" == '${hookForeign}' ]]"
		git clone --quiet "${hookOrigin}" "${hookRepo4}"
		mkdir -p "${hookElsewhere}"
		git -C "${hookRepo4}" config core.hooksPath "${hookElsewhere}"
		fAssert "[dcmb0] install refuses while core.hooksPath is set" \
			bash -c "out=\$('${hookRepo4}/cicd/utility/pre-push.bash' --install 2>&1); [[ \$? == 1 ]] && grep -qF core.hooksPath <<< \"\$out\" && [[ ! -e '${hookRepo4}/.git/hooks/pre-push' && ! -e '${hookElsewhere}/pre-push' ]]"
		git clone --quiet "${hookOrigin}" "${hookRepo5}"
		mkdir -p "${hookUname}"
		fStub "${hookUname}/uname" <<-'EOF'
			#!/usr/bin/env bash
			echo Darwin
		EOF
		fAssert "[dcmb1] install refuses off Linux" \
			bash -c "out=\$(PATH='${hookUname}':\"\$PATH\" '${hookRepo5}/cicd/utility/pre-push.bash' --install 2>&1); [[ \$? == 1 ]] && grep -qF 'Linux only' <<< \"\$out\" && [[ ! -e '${hookRepo5}/.git/hooks/pre-push' ]]"

		## Committed "good2", with "fail" sitting uncommitted in the working tree.
		echo good2 > "${hookRepo}/marker.txt"
		git -C "${hookRepo}" commit --quiet -m good2 -- marker.txt
		echo fail > "${hookRepo}/marker.txt"
		hookRc=0; fHookPush "${hookRepo}" origin main || hookRc=$?
		fAssert "[dcmb2] a push runs the gate on the commit being pushed" \
			bash -c "[[ '${hookRc}' == 0 ]] && grep -qF '${hookSnap}|--gate|good2|' '${hookLog}' && [[ \"\$(git -C '${hookRepo}' ls-remote origin refs/heads/main | cut -f1)\" == \"\$(git -C '${hookRepo}' rev-parse main)\" ]]"
		fAssert "[dcmb3] and leaves the working tree as it was" \
			bash -c "[[ -s '${hookLog}' && \"\$(cat '${hookRepo}/marker.txt')\" == fail && \"\$(git -C '${hookRepo}' status --porcelain)\" == ' M marker.txt' ]]"
		git -C "${hookRepo}" commit --quiet -m fail -- marker.txt
		hookShort="$(git -C "${hookRepo}" rev-parse --short HEAD)"
		hookRemote="$(git -C "${hookRepo}" ls-remote origin refs/heads/main)"
		hookRc=0; fHookPush "${hookRepo}" origin main || hookRc=$?
		fAssert "[dcmb4] a failing gate refuses the push" \
			bash -c "[[ '${hookRc}' != 0 ]] && grep -qF '${hookShort}' '${hookOut}' && grep -qF 'cicd/cicd.bash --gate' '${hookOut}' && grep -qF -- '--no-verify' '${hookOut}' && [[ \"\$(git -C '${hookRepo}' ls-remote origin refs/heads/main)\" == '${hookRemote}' ]]"
		## main stays on the failing commit from here on.
		git -C "${hookRepo}" checkout --quiet -b side main~1
		echo side > "${hookRepo}/marker.txt"
		git -C "${hookRepo}" commit --quiet -m side -- marker.txt
		git -C "${hookRepo}" checkout --quiet main
		hookRc=0; fHookPush "${hookRepo}" origin side || hookRc=$?
		fAssert "[dcmb5] a branch other than main is not gated" \
			bash -c "[[ '${hookRc}' == 0 && ! -s '${hookLog}' ]] && grep -qF 'Not gated: refs/heads/side' '${hookOut}' && [[ -n \"\$(git -C '${hookRepo}' ls-remote origin refs/heads/side)\" ]]"
		hookRc=0; fHookPush "${hookRepo}" origin +side:refs/heads/main || hookRc=$?
		fAssert "[dd25y] main pushed from another branch is gated at that commit" \
			bash -c "[[ '${hookRc}' == 0 ]] && grep -qF '|--gate|side|' '${hookLog}'"
		## A delete on its own leaves nothing to see, so one goes out beside a branch that is gated.
		hookRc=0; fHookPush "${hookRepo}" origin :side +main~1:refs/heads/main || hookRc=$?
		fAssert "[dcmb6] a branch delete runs no gate" \
			bash -c "[[ '${hookRc}' == 0 && \"\$(wc -l < '${hookLog}' | tr -d ' ')\" == 1 ]] && grep -qF '|--gate|good2|' '${hookLog}'"
		git -C "${hookRepo}" tag t1 main
		hookRc=0; fHookPush "${hookRepo}" origin t1 || hookRc=$?
		fAssert "[dcmb7] a tag push runs no gate" \
			bash -c "[[ '${hookRc}' == 0 && ! -s '${hookLog}' ]] && grep -qF 'Not gated: refs/tags/t1' '${hookOut}'"
		git -C "${hookRepo}" branch b1 side
		git -C "${hookRepo}" branch b2 side
		hookRc=0; fHookPush "${hookRepo}" origin +b1:refs/heads/main b2 || hookRc=$?
		fAssert "[dcmb8] main pushed beside another branch is gated once" \
			bash -c "[[ '${hookRc}' == 0 && \"\$(grep -c -- '|--gate|' '${hookLog}')\" == 1 ]]"
		## Its cicd.bash has no --gate) arm, and would fail if it were run.
		git -C "${hookRepo}" checkout --quiet -b old main~1
		printf '#!/usr/bin/env bash\nexit 1\n' > "${hookRepo}/cicd/cicd.bash"
		git -C "${hookRepo}" commit --quiet -m old -- cicd/cicd.bash
		git -C "${hookRepo}" checkout --quiet main
		hookRc=0; fHookPush "${hookRepo}" origin +old:refs/heads/main || hookRc=$?
		fAssert "[dcmb9] a commit from before the gate is pushed with a note" \
			bash -c "[[ '${hookRc}' == 0 && ! -s '${hookLog}' ]] && grep -qF 'predates the gate' '${hookOut}'"
		git -C "${hookRepo}" checkout --quiet -b noscript main~1
		git -C "${hookRepo}" rm --quiet --ignore-unmatch cicd/utility/pre-push.bash
		git -C "${hookRepo}" commit --quiet --allow-empty -m noscript
		hookRc=0; fHookPush "${hookRepo}" origin noscript || hookRc=$?
		git -C "${hookRepo}" checkout --quiet main
		fAssert "[dcmba] a checkout without the hook script pushes with a note" \
			bash -c "[[ '${hookRc}' == 0 ]] && grep -qF 'not gated' '${hookOut}'"
		hookRc=0; fHookPush "${hookRepo}/sub" origin +side:refs/heads/main || hookRc=$?
		fAssert "[dcmbb] the gate does not inherit GIT_PREFIX from a push run in a subdirectory" \
			bash -c "[[ '${hookRc}' == 0 ]] && grep -qF '|side|GIT_PREFIX=unset|' '${hookLog}'"
		## From a subdirectory git starts the hook at the top, but passes a relative --work-tree on as
		## typed. Read from the top, ".." is the directory above the checkout.
		hookRc=0; : > "${hookLog}"
		hookRemote="$(git -C "${hookRepo}" ls-remote origin refs/heads/main)"
		(cd "${hookRepo}/sub" && git --git-dir=../.git --work-tree=.. push origin +main:refs/heads/main) >"${hookOut}" 2>&1 || hookRc=$?
		fAssert "[dcmbj] a push from a subdirectory with a relative --work-tree is gated all the same" \
			bash -c "[[ '${hookRc}' != 0 ]] && grep -qF '${hookSnap}|--gate|fail|' '${hookLog}' && [[ \"\$(git -C '${hookRepo}' ls-remote origin refs/heads/main)\" == '${hookRemote}' ]]"
		## git hands a hook GIT_DIR from a linked worktree. Passed on, the gate worktree's checkout
		## would end up on this worktree instead, and detach it.
		local hookLinked="${hookDir}/linked"
		git -C "${hookRepo}" worktree add --quiet -b linkedb "${hookLinked}" main~1
		hookRc=0; fHookPush "${hookLinked}" origin +linkedb:refs/heads/main || hookRc=$?
		fAssert "[dcmbc] a push from a linked worktree hands the gate no GIT_DIR and leaves that worktree on its branch" \
			bash -c "[[ '${hookRc}' == 0 ]] && grep -qF '|good2|GIT_PREFIX=unset|GIT_DIR=unset' '${hookLog}' && [[ \"\$(git -C '${hookLinked}' symbolic-ref --short HEAD)\" == linkedb && -z \"\$(git -C '${hookLinked}' status --porcelain)\" ]]"
		## Moved aside rather than removed. Either way it is a registered worktree whose directory is gone.
		if [[ -d "${hookSnap}" ]]; then mv "${hookSnap}" "${hookDir}/gate-moved-aside"; fi
		git -C "${hookRepo}" checkout --quiet -b b16 main~1
		echo b16 > "${hookRepo}/marker.txt"
		git -C "${hookRepo}" commit --quiet -m b16 -- marker.txt
		git -C "${hookRepo}" checkout --quiet main
		hookRc=0; fHookPush "${hookRepo}" origin +b16:refs/heads/main || hookRc=$?
		fAssert "[dcmbd] a gate worktree that went missing is recreated" \
			bash -c "[[ '${hookRc}' == 0 ]] && grep -qF '${hookSnap}|--gate|b16|' '${hookLog}'"
		local hookLock="${hookDir}/repo/.git/gitsby-gate.lock" hookLockPid="" hookT0=0 hookT1=0 hookWait=0
		git -C "${hookRepo}" branch b17 main~1
		hookT0="$(date +%s%N)"
		flock "${hookLock}" sleep 2 &
		hookLockPid=$!
		## Until the background flock holds the lock, the push could take it first.
		while flock -n "${hookLock}" true && ((hookWait < 100)); do sleep 0.02; hookWait=$((hookWait + 1)); done
		hookRc=0; fHookPush "${hookRepo}" origin +b17:refs/heads/main || hookRc=$?
		hookT1="$(date +%s%N)"
		kill "${hookLockPid}" 2>/dev/null || true
		wait "${hookLockPid}" 2>/dev/null || true
		fAssert "[dcmbe] a second gate waits for the one running" \
			bash -c "[[ '${hookRc}' == 0 ]] && grep -qF 'waiting for it' '${hookOut}' && (( ${hookT1} - ${hookT0} >= 2000000000 ))"
		## Leftovers from an earlier gate, one tracked and one untracked. checkout --force alone
		## would keep the untracked one.
		if [[ -d "${hookSnap}" ]]; then echo fail > "${hookSnap}/marker.txt"; echo left > "${hookSnap}/leftover.txt"; fi
		hookRc=0; fHookPush "${hookRepo}" origin +b16:refs/heads/main || hookRc=$?
		fAssert "[dcmbn] a gate worktree left dirty is rebuilt before the gate runs" \
			bash -c "[[ '${hookRc}' == 0 ]] && grep -qF '${hookSnap}|--gate|b16|GIT_PREFIX=unset|GIT_DIR=unset|status=0' '${hookLog}'"
		hookRc=0; PATH="${hookUname}:${PATH}" fHookPush "${hookRepo}" origin +main~1:refs/heads/main || hookRc=$?
		fAssert "[dcmbp] a push off Linux goes out ungated with a note" \
			bash -c "[[ '${hookRc}' == 0 && ! -s '${hookLog}' ]] && grep -qF 'Linux only' '${hookOut}' && [[ \"\$(git -C '${hookRepo}' ls-remote origin refs/heads/main | cut -f1)\" == \"\$(git -C '${hookRepo}' rev-parse main~1)\" ]]"
		## Without its .git file the directory is still registered, but git inside it answers for the
		## main repo. Nothing there may be forced or removed.
		local hookSnapSum="" hookSnapAfter=""
		if [[ -f "${hookSnap}/.git" ]]; then mv "${hookSnap}/.git" "${hookDir}/gate-dotgit-aside"; fi
		hookSnapSum="$(fTreeDigest "${hookSnap}" || true)"
		hookRc=0; fHookPush "${hookRepo}" origin +b16:refs/heads/main || hookRc=$?
		hookSnapAfter="$(fTreeDigest "${hookSnap}" || true)"
		fAssert "[dcmbq] a gate worktree without its .git file is refused and left as it was" \
			bash -c "[[ '${hookRc}' != 0 && -n '${hookSnapSum}' && '${hookSnapSum}' == '${hookSnapAfter}' && ! -s '${hookLog}' ]] && grep -qE 'is not this repo.s gate worktree' '${hookOut}'"
		if [[ -f "${hookDir}/gate-dotgit-aside" && ! -e "${hookSnap}/.git" ]]; then mv "${hookDir}/gate-dotgit-aside" "${hookSnap}/.git"; fi

		## A commit whose cicd.bash has the --merge-gate arm gets it, and its config.bash lists
		## what a push may change and still skip it. Both are changes of their own, so gated.
		git -C "${hookRepo}" checkout --quiet -b mg b16
		mkdir -p "${hookRepo}/docs"
		sed -i 's/--gate) ;;/--gate) ;; --backlog-run-full|--merge-gate|--ci) ;;/' "${hookRepo}/cicd/cicd.bash"
		printf '%s\n' "MERGE_GATE_SKIP=('*.md' 'docs/')" > "${hookRepo}/cicd/config.bash"
		git -C "${hookRepo}" add cicd/cicd.bash cicd/config.bash
		git -C "${hookRepo}" commit --quiet -m mg
		git -C "${hookRepo}" checkout --quiet main
		hookRc=0; fHookPush "${hookRepo}" origin +mg:refs/heads/main || hookRc=$?
		fAssert "[dee52] a commit whose cicd.bash has --merge-gate is gated with it" \
			bash -c "[[ '${hookRc}' == 0 && \"\$(wc -l < '${hookLog}' | tr -d ' ')\" == 1 ]] && grep -qF '${hookSnap}|--merge-gate|b16|' '${hookLog}'"
		git -C "${hookRepo}" checkout --quiet mg
		echo docs > "${hookRepo}/README.md"; echo docs > "${hookRepo}/docs/notes.txt"; echo docs > "${hookRepo}/sub/notes.md"
		git -C "${hookRepo}" add README.md docs/notes.txt sub/notes.md
		git -C "${hookRepo}" commit --quiet -m docs
		hookRc=0; fHookPush "${hookRepo}" origin mg:refs/heads/main || hookRc=$?
		fAssert "[dee53] a push to main that changes only the paths its config.bash lists isn't gated, and says so" \
			bash -c "[[ '${hookRc}' == 0 && ! -s '${hookLog}' ]] && grep -qF 'changes only paths its cicd/config.bash lists in MERGE_GATE_SKIP' '${hookOut}' && [[ \"\$(git -C '${hookRepo}' ls-remote origin refs/heads/main | cut -f1)\" == \"\$(git -C '${hookRepo}' rev-parse mg)\" ]]"
		echo docs2 > "${hookRepo}/README.md"; echo mg2 > "${hookRepo}/marker.txt"
		git -C "${hookRepo}" commit --quiet -m mixed -- README.md marker.txt
		hookRc=0; fHookPush "${hookRepo}" origin mg:refs/heads/main || hookRc=$?
		fAssert "[dee54] and one that changes anything else too is gated" \
			bash -c "[[ '${hookRc}' == 0 ]] && grep -qF '${hookSnap}|--merge-gate|mg2|' '${hookLog}'"
		## The skip list in the working tree counts for nothing; the pushed commit's does.
		echo docs3 > "${hookRepo}/README.md"; echo mg3 > "${hookRepo}/marker.txt"
		git -C "${hookRepo}" commit --quiet -m mg3 -- README.md marker.txt
		printf '%s\n' "MERGE_GATE_SKIP=('*')" > "${hookRepo}/cicd/config.bash"
		hookRc=0; fHookPush "${hookRepo}" origin mg:refs/heads/main || hookRc=$?
		printf '%s\n' "MERGE_GATE_SKIP=('*.md' 'docs/')" > "${hookRepo}/cicd/config.bash"
		git -C "${hookRepo}" checkout --quiet main
		fAssert "[dee55] the skip list is read from the pushed commit, not the working tree" \
			bash -c "[[ '${hookRc}' == 0 ]] && grep -qF '${hookSnap}|--merge-gate|mg3|' '${hookLog}'"
		hookRc=0; fHookPush "${hookRepo}" origin +b16:refs/heads/main || hookRc=$?
		fAssert "[dee56] a commit from before --merge-gate keeps the --gate it had" \
			bash -c "[[ '${hookRc}' == 0 ]] && grep -qF '${hookSnap}|--gate|b16|' '${hookLog}' && ! grep -qF -- '--merge-gate' '${hookLog}'"

		## The Mac and Windows harness, against an ssh that answers per host, a lock that refuses
		## a box on a marker, and a go that writes what it builds. Each stub fails on a marker for
		## what it stands in for and the host. The Mac setup runs for real.
		local rt="${work}/remote" rtBin="${work}/remote-bin" rtHome="${work}/remote-home" rtMac="${work}/remote-mac"
		local rtLog="${work}/remote-calls.log" rtFail="${work}/remote-fail" rtOut="${work}/remote-out.txt" rtRc=0 rtMacBin="${work}/remote-macbin" rtHost=""
		local rtLock="${rtHome}/synced/0-0/common/exec/util/linux/bash/x_windows-host-lock.bash"
		## A Mac's bare PATH, with only what the copy needs, and a Homebrew folder with go in it.
		## Its /usr/local/bin is an empty one of ours, since a box with go there answered for the stub.
		local rtSys="${work}/remote-sys" rtBrew="${work}/remote-brew" rtUsrLocal="${work}/remote-usrlocal" rtTool=""
		mkdir -p "${rt}/cicd/utility/include" "${rt}/src-go" "${rtBin}" "${rtMac}" "${rtFail}" "${rtLock%/*}" "${rtSys}" "${rtBrew}" "${rtUsrLocal}"
		for rtTool in bash mkdir mv rm tar; do ln -s "$(command -v "${rtTool}")" "${rtSys}/${rtTool}"; done
		ln -s "${rtBin}/go" "${rtBrew}/go"
		cp "${root}/cicd/remote-tests.bash" "${rt}/cicd/"
		fRemoteConfig
		cp "${root}/cicd/utility/include/go-test-lines.bash" "${root}/cicd/utility/include/image-go.bash" "${root}/cicd/utility/include/safe-rm.bash" \
		   "${root}/cicd/utility/include/safe-rm.sh" "${root}/cicd/utility/include/safe-rm.ps1" "${rt}/cicd/utility/include/"
		## The Unix boxes have runs of their own further down, with the config put back.
		echo 'REMOTE_UNIX_HOSTS=()' >> "${rt}/cicd/config.bash"
		printf 'package main\n\nfunc TestA(t *testing.T) { // [aaaab]\n}\n' > "${rt}/src-go/a_test.go"
		git init --quiet -b main "${rt}"
		git -C "${rt}" add --all
		git -C "${rt}" commit --quiet -m init
		echo mac > "${rtMacBin}"
		fStub "${rtLock}" <<-EOF
			#!/usr/bin/env bash
			known=" \${X_WINDOWS_HOSTS:-vm925w b29w} "
			[[ -e '${rtFail}/oldlock' ]] || known+="\${X_OTHER_HOSTS-b26 vmFreeBSD} "
			if [[ "\${1:-}" == hosts ]]; then read -r known <<< "\${known}"; echo "\${known}"; exit 0; fi
			printf 'lock %s win=%s other=%s session=%s\n' "\$*" "\${X_WINDOWS_HOSTS:-}" "\${X_OTHER_HOSTS-unset}" "\${X_CODE_SESSION_ID:-unset}" >> '${rtLog}'
			[[ "\${known}" == *" \${2:-} "* ]] || { echo "x_windows-host-lock.bash: unknown host '\$2'" >&2; exit 2; }
			if [[ -e '${rtFail}/busy-'"\${2:-}" ]]; then
				echo "queued: position 1 for \$2 (all). \$2 is held by session abcd (pid 1, other/project), done about 10:00, lease to 10:20" >&2
				echo "still queued: position 1 for \$2 (all). \$2 is held by session abcd (pid 1, other/project), done about 10:00, lease to 10:20" >&2
				exit 3
			fi
			while [[ "\${1:-}" != -- ]]; do shift; done
			shift
			exec "\$@"
		EOF
		fStub "${rtBin}/ssh" <<-EOF
			#!/usr/bin/env bash
			while [[ "\${1:-}" == -* ]]; do if [[ "\$1" == -o ]]; then shift 2; else shift; fi; done
			host="\$1"; cmd="\$2"
			printf 'ssh %s %s\n' "\${host}" "\${cmd//\$'\n'/ }" >> '${rtLog}'
			[[ ! -e '${rtFail}/down-'"\${host}" && ! -e '${rtFail}/asleep-'"\${host}" ]] || exit 255
			[[ "\${cmd}" != 'exit 0' ]] || exit 0
			echo '[ ~/.bashrc ]'; echo
			case "\${cmd}" in
				*'/.gitsby-remote-tests'*)
					h='${rtMac}'; [[ "\${host}" == b26 ]] || h='${work}/remote-unix-'"\${host}"
					mkdir -p "\${h}/home"
					p='${rtBin}':"\${PATH}"; [[ ! -e '${rtFail}/brewgo-'"\${host}" ]] || p='${rtSys}'
					if [[ "\${host}" == b26 ]]; then exec env -u HOST_TEMP HOME="\${h}/home" TMPDIR="\${h}/" PATH="\${p}" "\${BASH}" -c "\${cmd//\/usr\/local\/bin/${rtUsrLocal}}"; fi
					HOME="\${h}/home" HOST_TEMP="\${h}" PATH='${rtBin}':"\${PATH}" exec bash -c "\${cmd}" ;;
				*'command -v wine'*) echo '@@gitsby-remote-tests@@'; echo yes ;;
				*'command -v'*) echo '@@gitsby-remote-tests@@'; cat '${rtFail}/lacks-'"\${host}" 2>/dev/null || true ;;
				*mkdir*) cat > /dev/null; echo '@@gitsby-remote-tests@@'; [[ ! -e '${rtFail}/nomkdir-'"\${host}" ]] || exit 1; echo made ;;
				*-test.v*)
					echo '@@gitsby-remote-tests@@'
					[[ ! -e '${rtFail}/lost-'"\${host}" ]] || exit 255
					if [[ -e '${rtFail}/gofail-'"\${host}" ]]; then printf -- '--- FAIL: TestA (0.00s)\n    a_test.go:4: boom\n'; exit 1; fi
					if [[ -e '${rtFail}/gofail0-'"\${host}" ]]; then printf -- '--- FAIL: TestA (0.00s)\n    a_test.go:4: boom\nFAIL\n'; exit 0; fi
					## As on real Windows, start's code comes back only through the call exit after it.
					if [[ -e '${rtFail}/gocrash-'"\${host}" ]]; then echo 'panic: boom'; [[ "\${cmd}" != *'& call exit %^ERRORLEVEL%' ]] || exit 2; exit 0; fi
					printf -- '=== RUN   TestA\n--- PASS: TestA (0.00s)\n' ;;
				*cicd/test.bash*)
					echo '@@gitsby-remote-tests@@'
					if [[ -e '${rtFail}/suitefail-'"\${host}" ]]; then echo '  FAIL aaaac a check'; exit 1; fi
					echo '  PASS aaaac a check' ;;
				*) echo '@@gitsby-remote-tests@@' ;;
			esac
		EOF
		fStub "${rtBin}/go" <<-EOF
			#!/usr/bin/env bash
			printf 'go %s\n' "\$*" >> '${rtLog}'
			[[ "\${1:-}" != mod ]] || exit 0
			[[ ! -e '${rtFail}/go-build' ]] || exit 1
			o=''; for a in "\$@"; do [[ "\${o}" != 1 ]] || : > "\${a}"; o=''; [[ "\${a}" != -o ]] || o=1; done
		EOF
		mv "${rtLock}" "${rtLock}.away"
		fRemoteRun --mac-bin "${rtMacBin}"
		mv "${rtLock}.away" "${rtLock}"
		fAssert "[ddg88] with no host lock script every box is skipped, none is reached, and the run passes" \
			bash -c "[[ '${rtRc}' == 0 ]] && grep -qF 'SKIP: Every box, since there is no host lock script' '${rtOut}' && ! grep -q '^ssh ' '${rtLog}'"
		for rtHost in b26 b29w vm925wa vm925w; do : > "${rtFail}/down-${rtHost}"; done
		fRemoteRun --mac-bin "${rtMacBin}"
		rm -f -- "${rtFail:?}"/down-*
		fAssert "[ddg89] a box that does not answer is skipped with a note and never taken, and the run passes" \
			bash -c "[[ '${rtRc}' == 0 ]] && grep -qF 'SKIP: b26, not reachable over ssh (tried b26)' '${rtOut}' && grep -qF 'SKIP: vm925w, not reachable over ssh (tried vm925wa,vm925w)' '${rtOut}' && ! grep -qE '^(lock|go test)' '${rtLog}'"
		fRemoteRun --mac-bin "${rtMacBin}"
		fAssert "[ddg8a] the lock wraps each box with no wait, knows the Mac as one of its other hosts and only once, and is not asked as the calling session" \
			bash -c "[[ '${rtRc}' == 0 ]] && grep -qE '^lock wrap b26 --wait 0 .* -- .*remote-tests\.bash --held mac b26 b26 win=b29w vm925w other=b26 vmFreeBSD session=unset\$' '${rtLog}' && grep -qE '^lock wrap b29w --wait 0 .* win=b29w vm925w other=b26 vmFreeBSD session=unset\$' '${rtLog}'"
		fAssert "[ddg8b] and only the first free Windows box runs"  bash -c "! grep -q '^lock wrap vm925w' '${rtLog}' && grep -qxF '  passed on: b26 b29w' '${rtOut}'"
		fAssert "[dee72] with no VM state helper the lock takes each box itself, and is told why"  bash -c "grep -qE '^lock wrap b26 --wait 0 --why gitsby: mac tests -- ' '${rtLog}' && grep -qE '^lock wrap b29w --wait 0 --why gitsby: windows tests -- ' '${rtLog}'"
		fAssert "[dedpb] with no VM state helper beside the lock the run says so, and looks for every box over ssh first" \
			bash -c "grep -qF 'note: no VM state helper (${rtLock%/*}/x_vm-state.bash), so a VM that is off or paused is skipped' '${rtOut}' && grep -q '^ssh vm925wa exit' '${rtLog}'"
		fAssert "[dedpa] the Mac's copy goes under its temp root, not its home" \
			bash -c "[[ -f '${rtMac}/gitsby-remote-tests/.gitsby-remote-tests' && ! -e '${rtMac}/home/gitsby-remote-tests' ]] && grep -qF 'b26: copying the tree to gitsby-remote-tests/tree under its temp root' '${rtOut}'"
		fAssert "[ddg8c] each box prints a line per Go test with its ID, and nothing from the Mac's login" \
			bash -c "[[ \$(grep -cxF '  PASS aaaab TestA' '${rtOut}') == 2 ]] && grep -qxF '  PASS aaaac a check' '${rtOut}' && ! grep -qF 'bashrc' '${rtOut}'"
		fAssert "[ddg8d] the Mac runs the suite in the stage's copy of the tree, under its own bash, first on PATH" \
			bash -c "grep -qF 'cd \"\$d/tree\" && PATH=/usr/local/bin:\"\$PATH\" \$lo /usr/local/bin/bash cicd/test.bash' '${rtLog}'"
		## The tests there run with no core limit and at full priority otherwise.
		fAssert "[dedq5] each Mac and Unix box runs its Go tests and test.bash on its own core budget, at low priority"  fRemoteBudgetUsed
		fAssert "[ddg8e] that copy is marked as the stage's, and has the git dir, both builds and the fetched modules" \
			bash -c "cd '${rtMac}/gitsby-remote-tests' && [[ -f .gitsby-remote-tests && -f tree/src-go/gitsby-test && \"\$(cat tree/src-go/gitsby)\" == mac ]] && git -C tree ls-files --error-unmatch src-go/a_test.go >/dev/null && grep -qx 'go mod download' '${rtLog}'"
		fAssert "[ddg8f] the Windows box gets a folder under %TEMP% for the run, removed after"  fRemoteWinCleaned b29w
		## The Mac's old trees go through the guard there, so an old.* that is a link is left, with a note.
		local rtStage="${rtMac}/gitsby-remote-tests"
		mkdir -p "${rtStage}/old.99/sub" "${rtMac}/kept"; echo keepme > "${rtMac}/kept/canary.txt"; ln -s "${rtMac}/kept" "${rtStage}/old.link"
		fRemoteRun --mac-bin "${rtMacBin}"
		fAssert "[dez5h] the Mac's copy step removes its old trees through the guard, and leaves an old.* that is a link" \
			bash -c "[[ '${rtRc}' == 0 && ! -e '${rtStage}/old.99' && -L '${rtStage}/old.link' && -f '${rtMac}/kept/canary.txt' ]] && grep -qF 'safe-rm: Refused, a link: ${rtStage}/old.link' '${rtOut}' && grep -qF 'note: ${rtStage}/old.link would not go' '${rtOut}' && grep -qxF '  passed on: b26 b29w' '${rtOut}'"
		rm -f -- "${rtStage:?}/old.link"
		## The script the Windows box got, run under pwsh, with a cmd.exe that moves the folder aside.
		if command -v pwsh >/dev/null 2>&1; then
			local rtWinTemp="${work}/remote-wintemp" rtWinBin="${work}/remote-winbin" rtGuard="${work}/remote-guard.ps1" rtLeaf=""
			mkdir -p "${rtWinTemp}" "${rtWinBin}"
			fStub "${rtWinBin}/cmd.exe" <<-'EOF'
				#!/bin/sh
				[ "$*" = "/d /c rmdir /s /q $6" ] && mv -- "$6" "$6.gone"
			EOF
			fRemoteWinGuard b29w > "${rtGuard}"; sed '$d' "${rtGuard}" > "${rtGuard}.fn.ps1"
			rtLeaf="$(sed -n "s/^if (-not (fSafeRm (Join-Path [$]env:TEMP '\(test_gitsby_[0-9-]*\)'))) { exit 1 }\$/\1/p" "${rtGuard}")"
			# shellcheck disable=SC2016  ## the inner shell does the expanding.
			fAssert "[dez5g] the Windows box's guard removes the run's folder under %TEMP%, and refuses a link, another name, a .. and one not there" \
				env TEMP="${rtWinTemp}" PATH="${rtWinBin}:${PATH}" bash -c '[[ -n "$2" ]] && mkdir -p "${TEMP}/$2/sub" "${TEMP}/other_1" "${TEMP}/kept" && ln -s "${TEMP}/kept" "${TEMP}/test_gitsby_2" \
					&& out="$(pwsh -NoProfile -NonInteractive -File "$1" </dev/null)" && [[ "${out}" == "removed ${TEMP}/$2" && ! -e "${TEMP}/$2" && -d "${TEMP}/$2.gone/sub" ]] \
					&& pwsh -NoProfile -NonInteractive -Command ". \"$1.fn.ps1\"; if ((fSafeRm \"${TEMP}/test_gitsby_2\") -or (fSafeRm \"${TEMP}/other_1\") -or (fSafeRm \"${TEMP}/test_gitsby_3\") -or (fSafeRm \"${TEMP}/kept/../$2.gone\")) { exit 1 }" </dev/null \
					&& [[ -L "${TEMP}/test_gitsby_2" && -d "${TEMP}/other_1" && -d "${TEMP}/kept" && -d "${TEMP}/$2.gone" ]]' _ "${rtGuard}" "${rtLeaf}"
			## A temp folder with a cmd metacharacter in its path is refused, and nothing is removed.
			# shellcheck disable=SC2016  ## the inner shell does the expanding.
			fAssert "[df50j] the Windows box's guard refuses a folder whose path holds a character cmd acts on, and leaves it" \
				env PATH="${rtWinBin}:${PATH}" bash -c 'mkdir -p "$1/a&b/test_gitsby_1/sub" && out="$(TEMP="$1/a&b" pwsh -NoProfile -NonInteractive -Command ". \"$2\"; if (fSafeRm \"$1/a&b/test_gitsby_1\") { exit 1 }" 2>&1 </dev/null)" \
					&& [[ "${out}" == *"safe-rm: Refused, a character cmd would act on:"* && -d "$1/a&b/test_gitsby_1/sub" ]]' _ "${rtWinTemp}" "${rtGuard}.fn.ps1"
			## The same over the class: cmd also splits at , ; and =, so only a short safe set gets by.
			## Each temp folder holds one other character, and one holds only safe ones, an 8.3 ~ and
			## a letter past ASCII among them, which goes as usual.
			# shellcheck disable=SC2016  ## PowerShell reads the variable, not bash.
			printf '%s\n' '. $env:SR_GUARD' "if (fSafeRm (Join-Path \$env:TEMP 'test_gitsby_1')) { 'gone' } else { 'left' }" > "${rtGuard}.class.ps1"
			# shellcheck disable=SC2016  ## the inner shell does the expanding.
			fAssert "[dfhks] the Windows box's guard lets only letters, digits, space and _.:~\\/- through to cmd, whatever else the temp path holds" \
				env PATH="${rtWinBin}:${PATH}" SR_GUARD="${rtGuard}.fn.ps1" bash -c 'n=0; for c in , ";" = "!" "'"'"'" + "[" "]" "{" "}" @ "#" "\$" "\`" "	" "&" "%" "^" "*" "?"; do n=$((n+1)); t="$1/class-${n}/a${c}b"; mkdir -p "${t}/test_gitsby_1/sub" || exit 1; out="$(TEMP="${t}" pwsh -NoProfile -NonInteractive -File "$2" 2>&1 </dev/null)"; \
					[[ "${out}" == *"safe-rm: Refused, a character cmd would act on:"* && "${out}" == *left* && -d "${t}/test_gitsby_1/sub" ]] || { echo "not refused: [${c}] ${out}"; exit 1; }; done; \
					t="$1/class-ok/Ab 9~1.é_-x"; mkdir -p "${t}/test_gitsby_1/sub" && out="$(TEMP="${t}" pwsh -NoProfile -NonInteractive -File "$2" 2>&1 </dev/null)" && [[ "${out}" == *gone* && ! -e "${t}/test_gitsby_1" && -d "${t}/test_gitsby_1.gone/sub" ]]' _ "${rtWinTemp}" "${rtGuard}.class.ps1"
		else
			fSkip "[dez5g] needs pwsh"
			fSkip "[df50j] needs pwsh"
			fSkip "[dfhks] needs pwsh"
		fi
		## Handed an image, as stage 7 does, every box's Go tests come from its Go, with the folder
		## the build goes in mounted at its own path. A docker that writes the -o file stands in.
		fStub "${rtBin}/docker" <<-EOF
			#!/usr/bin/env bash
			printf 'docker %s\n' "\$*" >> '${rtLog}'
			o=''; for a in "\$@"; do [[ "\${o}" != 1 ]] || : > "\${a}"; o=''; [[ "\${a}" != -o ]] || o=1; done
		EOF
		GITSBY_CICD_IMAGE=gitsby-cicd:0123456789ab GITSBY_CICD_RUN=20261025-000000_001 fRemoteRun --mac-bin "${rtMacBin}"
		rm -f -- "${rtBin:?}/docker"
		fAssert "[dednb] handed the image, the harness builds each box's Go tests with its Go" \
			bash -c "[[ '${rtRc}' == 0 ]] && grep -qE '^docker run --rm --init --name gitsby-20261025-000000_001-go-test-1 --label dev\.project=gitsby --label dev\.run=20261025-000000_001 .* -v [^ ]+/mac/tree/src-go:[^ ]+/mac/tree/src-go .* -e GOOS=darwin -e GOARCH=[a-z0-9]+ .* -w ${rt}/src-go gitsby-cicd:0123456789ab nice -n 19 go test -c ' '${rtLog}' && grep -qE '^docker run .* -v [^ ]+/win/src-go:[^ ]+/win/src-go .* -e GOOS=windows -e GOARCH=amd64 .* gitsby-cicd:0123456789ab nice -n 19 go test -c ' '${rtLog}' && ! grep -q '^go test -c' '${rtLog}' && grep -qxF '  passed on: b26 b29w' '${rtOut}'"
		: > "${rtFail}/oldlock"
		fRemoteRun --mac-bin "${rtMacBin}"
		rm -f -- "${rtFail:?}/oldlock"
		fAssert "[ddga0] a lock with no list beside its Windows one is still handed the Mac there, and the Mac is skipped with its refusal" \
			bash -c "[[ '${rtRc}' == 0 ]] && grep -qE '^lock wrap b26 .* win=b29w vm925w other=b26 session=unset\$' '${rtLog}' && grep -qF \"SKIP: b26, the lock would not take it (exit 2): x_windows-host-lock.bash: unknown host 'b26'\" '${rtOut}' && grep -qxF '  passed on: b29w; SKIP: b26' '${rtOut}'"
		: > "${rtFail}/busy-b29w"; : > "${rtFail}/down-vm925wa"
		fRemoteRun --mac-bin "${rtMacBin}"
		fAssert "[ddg8g] a Windows box someone else holds is skipped, naming who, and the next one runs, on its second name" \
			bash -c "[[ '${rtRc}' == 0 ]] && grep -qF 'SKIP: b29w, held by session abcd (pid 1, other/project)' '${rtOut}' && grep -q '^ssh vm925w .*-test\.v' '${rtLog}' && grep -qxF '  passed on: b26 vm925w; SKIP: b29w' '${rtOut}'"
		: > "${rtFail}/busy-vm925w"
		fRemoteRun --mac-bin "${rtMacBin}"
		rm -f -- "${rtFail:?}"/busy-* "${rtFail:?}"/down-*
		fAssert "[ddg8h] with every Windows box taken the run still passes, and says so" \
			bash -c "[[ '${rtRc}' == 0 ]] && grep -qF 'SKIP: vm925w, held by' '${rtOut}' && grep -qxF '  passed on: b26; SKIP: b29w vm925w' '${rtOut}'"
		: > "${rtFail}/gofail-b29w"
		fRemoteRun --mac-bin "${rtMacBin}"
		rm -f -- "${rtFail:?}/gofail-b29w"
		fAssert "[ddg8j] a failing Go test fails the run, with its line and its output" \
			bash -c "[[ '${rtRc}' == 1 ]] && grep -qxF '  FAIL aaaab TestA' '${rtOut}' && grep -qF 'a_test.go:4: boom' '${rtOut}' && grep -qxF '  passed on: b26; failed on: b29w' '${rtOut}'"
		fAssert "[dee74] the Windows box runs its Go tests on half its cores, never under 1, in the BelowNormal class" \
			bash -c "grep -qF 'ssh b29w set /a GOMAXPROCS=%NUMBER_OF_PROCESSORS%/2 >nul& (if %NUMBER_OF_PROCESSORS% LSS 2 set GOMAXPROCS=1)& echo @@gitsby-remote-tests@@& cd /d ' '${rtLog}' && grep -qE '^ssh b29w .* && start \"\" /belownormal /b /wait gitsby-test\.exe -test\.timeout=[0-9]+s -test\.v& call exit %\^ERRORLEVEL%\$' '${rtLog}'"
		: > "${rtFail}/gofail0-b29w"
		fRemoteRun --mac-bin "${rtMacBin}"
		rm -f -- "${rtFail:?}/gofail0-b29w"
		fAssert "[dee75] a Windows Go test that fails still fails the box when the run exits 0, with a warning" \
			bash -c "[[ '${rtRc}' == 1 ]] && grep -qxF \"  WARNING: b29w's go test failed a test and still exited 0\" '${rtOut}' && grep -qxF '  FAIL aaaab TestA' '${rtOut}' && grep -qxF '  passed on: b26; failed on: b29w' '${rtOut}'"
		: > "${rtFail}/gocrash-b29w"
		fRemoteRun --mac-bin "${rtMacBin}"
		rm -f -- "${rtFail:?}/gocrash-b29w"
		fAssert "[defv6] a Windows Go test that crashes, with no FAIL line, fails the box with the test's exit code" \
			bash -c "[[ '${rtRc}' == 1 ]] && grep -qxF '  FAIL: b29w go test (exit 2)' '${rtOut}' && grep -qxF '  passed on: b26; failed on: b29w' '${rtOut}'"
		: > "${rtFail}/suitefail-b26"
		fRemoteRun --mac-bin "${rtMacBin}"
		rm -f -- "${rtFail:?}/suitefail-b26"
		fAssert "[ddg8k] and so does a failing suite on the Mac"  bash -c "[[ '${rtRc}' == 1 ]] && grep -qxF '  FAIL: b26 test.bash' '${rtOut}'"
		: > "${rtFail}/lost-b26"
		fRemoteRun --mac-bin "${rtMacBin}"
		rm -f -- "${rtFail:?}/lost-b26"
		fAssert "[ddg8m] a box that drops mid-run is skipped, not failed" \
			bash -c "[[ '${rtRc}' == 0 ]] && grep -qF 'SKIP: b26, lost the connection during go test' '${rtOut}'"
		fRemoteRun
		fAssert "[ddg8n] with no universal build the Mac runs the Go tests only, and says so" \
			bash -c "[[ '${rtRc}' == 0 ]] && grep -qF 'SKIP: test.bash on b26' '${rtOut}' && ! grep -qF 'cicd/test.bash' '${rtLog}' && grep -q '^ssh b26 .*-test\.v' '${rtLog}'"
		echo 'go ' > "${rtFail}/lacks-b26"
		fRemoteRun --mac-bin "${rtMacBin}"
		rm -f -- "${rtFail:?}/lacks-b26"
		fAssert "[dedpf] a Mac without a tool the suite needs, its bash included, runs the Go tests only, fetches nothing, and says what it lacks" \
			bash -c "[[ '${rtRc}' == 0 ]] && grep -qxF '  SKIP: test.bash on b26, which lacks: go' '${rtOut}' && grep -q '^ssh b26 .*-test\.v' '${rtLog}' && ! grep -q '^ssh b26 .*cicd/test\.bash' '${rtLog}' && ! grep -q '^ssh b26 .*go mod download' '${rtLog}' && grep -qF 'PATH=/usr/local/bin:\"\$PATH\"; [ -x /usr/local/bin/bash ] || printf' '${rtLog}' && grep -qE '^ssh b26 .*git[)] git --version' '${rtLog}'"
		## vmKt6m: the tools check finds go beside Homebrew's bash, which a bare ssh PATH lacks.
		printf 'REMOTE_MAC_BASH="%s/bash"\n' "${rtBrew}" >> "${rt}/cicd/config.bash"; : > "${rtFail}/brewgo-b26"
		fRemoteRun --mac-bin "${rtMacBin}"
		rm -f -- "${rtFail:?}/brewgo-b26"; echo 'REMOTE_MAC_BASH="/usr/local/bin/bash"' >> "${rt}/cicd/config.bash"
		fAssert "[dedtn] a Mac whose go sits beside its Homebrew bash fetches the modules with that folder first on PATH, and runs the suite" \
			bash -c "[[ '${rtRc}' == 0 ]] && grep -qxF 'go mod download' '${rtLog}' && grep -qxF '  b26: test.bash against the universal build' '${rtOut}' && grep -qxF '  passed on: b26 b29w' '${rtOut}'"
		: > "${rtFail}/nomkdir-b29w"
		fRemoteRun
		rm -f -- "${rtFail:?}/nomkdir-b29w"
		fAssert "[ddg8p] a Windows folder the run did not make is never removed" \
			bash -c "[[ '${rtRc}' == 1 ]] && ! grep -q '^ssh b29w .*EncodedCommand' '${rtLog}' && grep -qF 'FAIL: b29w, could not copy the Go tests' '${rtOut}'"
		: > "${rtFail}/go-build"
		fRemoteRun
		rm -f -- "${rtFail:?}/go-build"
		fAssert "[ddg8q] Go tests that do not build for the Mac fail the run before any box is taken" \
			bash -c "[[ '${rtRc}' == 1 ]] && grep -qF 'FAIL: The Go tests do not build for darwin/amd64' '${rtOut}' && ! grep -q '^lock ' '${rtLog}'"
		## The Unix boxes, beside the Mac and Windows ones.
		fRemoteConfig
		local rtBsd="${work}/remote-unix-bsdtest@vmFreeBSD/gitsby-remote-tests" rtArm="${work}/remote-unix-tester@vmDebARM64/gitsby-remote-tests"
		echo freebsd > "${work}/remote-bsdbin"; echo arm64 > "${work}/remote-armbin"
		local rtBins=(--mac-bin "${rtMacBin}" --bin freebsd/amd64 "${work}/remote-bsdbin" --bin linux/arm64 "${work}/remote-armbin")
		fRemoteRun "${rtBins[@]}"
		fAssert "[ddgm1] each Unix box is taken by name from the lock's other list, with no wait, and every one runs" \
			bash -c "[[ '${rtRc}' == 0 ]] && grep -qE '^lock wrap vmFreeBSD --wait 0 .* -- .*remote-tests\.bash --held unix vmFreeBSD bsdtest@vmFreeBSD win=b29w vm925w other=b26 vmFreeBSD vmDebARM64 session=unset\$' '${rtLog}' && grep -qE '^lock wrap vmDebARM64 --wait 0 .* --held unix vmDebARM64 tester@vmDebARM64 win=b29w vm925w other=b26 vmFreeBSD vmDebARM64 session=unset\$' '${rtLog}' && [[ \$(grep -cxF '  PASS aaaab TestA' '${rtOut}') == 4 ]]"
		fAssert "[ddgm2] each gets the Go tests and the build for its own target, in a marked copy of the tree with the git dir" \
			bash -c "[[ -f '${rtBsd}/.gitsby-remote-tests' && -f '${rtBsd}/tree/src-go/gitsby-test' && \"\$(cat '${rtBsd}/tree/src-go/gitsby')\" == freebsd && \"\$(cat '${rtArm}/tree/src-go/gitsby')\" == arm64 ]] && git -C '${rtBsd}/tree' ls-files --error-unmatch src-go/a_test.go >/dev/null && grep -qxF '  vmFreeBSD: go test (freebsd/amd64)' '${rtOut}' && grep -qxF '  vmDebARM64: go test (linux/arm64)' '${rtOut}'"
		fAssert "[ddgm3] and runs test.bash there with the box's own bash, after fetching the modules" \
			bash -c "grep -qE '^ssh bsdtest@vmFreeBSD echo @@gitsby-remote-tests@@; .*cd \"[\$]d/tree\" && [\$]lo bash cicd/test\.bash' '${rtLog}' && grep -qE '^ssh tester@vmDebARM64 echo @@gitsby-remote-tests@@; .*cd \"[\$]d/tree\" && [\$]lo bash cicd/test\.bash' '${rtLog}' && grep -q '^ssh bsdtest@vmFreeBSD .*tar -xf .*go mod download' '${rtLog}' && grep -qF '  vmDebARM64: test.bash against the linux/arm64 build' '${rtOut}'"
		fAssert "[dedpg] each Unix box's copy goes under its temp root too, not its home" \
			bash -c "[[ -f '${rtBsd}/.gitsby-remote-tests' && -f '${rtArm}/.gitsby-remote-tests' && ! -e '${rtBsd%/*}/home/gitsby-remote-tests' && ! -e '${rtArm%/*}/home/gitsby-remote-tests' ]]"
		fAssert "[dfq5x] every box's Go test run has config.bash's time limit, so a hung test fails with its stacks"  fRemoteGoLimited 4
		echo 'declare -gA REMOTE_UNIX_WINE=([vmDebARM64]="windows/arm64")' >> "${rt}/cicd/config.bash"
		fRemoteRun "${rtBins[@]}"
		fAssert "[dfq5y] the Go test run under Wine has its own, longer limit, inside a Wine limit 300 s longer"  fRemoteWineLimited
		fRemoteConfig
		local rtLimits=0
		fRemoteLimitRefused REMOTE_GO_TEST_TIMEOUT && fRemoteLimitRefused REMOTE_GO_TEST_TIMEOUT_WINE && rtLimits=1
		fAssert "[dfq5z] a Go test limit that isn't whole seconds, native or Wine, is refused before any box is reached"  test "${rtLimits}" == 1
		echo 'go ' > "${rtFail}/lacks-tester@vmDebARM64"
		fRemoteRun "${rtBins[@]}"
		rm -f -- "${rtFail:?}/lacks-tester@vmDebARM64"
		fAssert "[ddgm4] a Unix box without a tool the suite needs runs the Go tests only, fetches nothing, and says what it lacks" \
			bash -c "[[ '${rtRc}' == 0 ]] && grep -qxF '  SKIP: test.bash on vmDebARM64, which lacks: go' '${rtOut}' && grep -q '^ssh tester@vmDebARM64 .*-test\.v' '${rtLog}' && ! grep -q '^ssh tester@vmDebARM64 .*cicd/test\.bash' '${rtLog}' && ! grep -q '^ssh tester@vmDebARM64 .*go mod download' '${rtLog}' && grep -q '^ssh bsdtest@vmFreeBSD .*cicd/test\.bash' '${rtLog}'"
		fRemoteRun --mac-bin "${rtMacBin}"
		fAssert "[ddgm5] with no build for its target a Unix box runs the Go tests only, and says so" \
			bash -c "[[ '${rtRc}' == 0 ]] && grep -qxF '  SKIP: test.bash on vmFreeBSD, since no freebsd/amd64 build was given (--bin)' '${rtOut}' && ! grep -q '^ssh bsdtest@vmFreeBSD .*cicd/test\.bash' '${rtLog}' && grep -q '^ssh bsdtest@vmFreeBSD .*-test\.v' '${rtLog}'"
		: > "${rtFail}/down-bsdtest@vmFreeBSD"; : > "${rtFail}/busy-vmDebARM64"
		fRemoteRun "${rtBins[@]}"
		rm -f -- "${rtFail:?}"/down-* "${rtFail:?}"/busy-*
		fAssert "[ddgm6] a Unix box that is off or held by someone else is skipped, and the run passes" \
			bash -c "[[ '${rtRc}' == 0 ]] && grep -qF 'SKIP: vmFreeBSD, not reachable over ssh (tried bsdtest@vmFreeBSD)' '${rtOut}' && ! grep -q '^lock wrap vmFreeBSD' '${rtLog}' && grep -qF 'SKIP: vmDebARM64, held by session abcd' '${rtOut}' && ! grep -q '^ssh tester@vmDebARM64 .*-test\.v' '${rtLog}'"
		## With the VM state helper beside the lock, vmFreeBSD a VM that is off and asleep until
		## the helper wakes it. The stub logs what it does, and fails on a marker for the host.
		local rtVm="${rtLock%/*}/x_vm-state.bash"
		fStub "${rtVm}" <<-EOF
			#!/usr/bin/env bash
			if [[ "\${1:-}" == status ]]; then
				shift; echo 'host guest state note'
				for h in "\$@"; do if [[ -f '${rtFail}/vm-'"\${h}" ]]; then echo "\${h} \${h} \$(cat '${rtFail}/vm-'"\${h}")"; else echo "\${h} - - not a VM here"; fi; done
				exit 0
			fi
			h="\$2"; printf 'vmstate %s\n' "\$*" >> '${rtLog}'
			[[ "\${1:-}" == wrap ]] || exit 2
			shift 2; opts=(); while ((\$#)) && [[ "\$1" != -- ]]; do opts+=("\$1"); shift; done; shift
			## Like the real one, it leaves a box that isn't a VM to the lock.
			[[ -f '${rtFail}/vm-'"\${h}" ]] || exec '${rtLock}' wrap "\${h}" "\${opts[@]}" -- "\$@"
			[[ ! -e '${rtFail}/noup-'"\${h}" ]] || { echo "x_vm-state.bash: \${h}: starting, was off" >&2; echo "x_vm-state.bash: \${h}: no ssh after 600s. Run restore once it settles." >&2; exit 1; }
			## vm925w's SPICE port is fixed, and any other VM up takes it first.
			if [[ "\${h}" == vm925w && -e '${rtFail}/spice-5900' ]]; then echo "x_vm-state.bash: vm925w: starting, was off" >&2; echo "error: internal error: Failed to reserve port 5900" >&2; exit 1; fi
			rm -f -- '${rtFail}'/asleep-*; echo "vmstate up \${h}" >> '${rtLog}'
			[[ "\${h}" == vm925w ]] || : > '${rtFail}/spice-5900'
			rc=0; '${rtLock}' wrap "\${h}" "\${opts[@]}" -- "\$@" || rc=\$?
			echo "vmstate restore \${h}" >> '${rtLog}'
			[[ ! -e '${rtFail}/norestore-'"\${h}" ]] || { echo "x_vm-state.bash: \${h}: still up after 300s, note kept" >&2; exit 1; }
			rm -f -- '${rtFail}/spice-5900'
			exit "\${rc}"
		EOF
		echo off > "${rtFail}/vm-vmFreeBSD"; : > "${rtFail}/asleep-bsdtest@vmFreeBSD"
		fRemoteRun "${rtBins[@]}"
		fAssert "[dedpc] a VM that is off is not looked for until the helper has woken it under the lock, and is put back after, while a box that isn't one is left alone" \
			bash -c "[[ '${rtRc}' == 0 ]] && up=\$(grep -nxF 'vmstate up vmFreeBSD' '${rtLog}' | cut -d: -f1) && back=\$(grep -nxF 'vmstate restore vmFreeBSD' '${rtLog}' | cut -d: -f1) && first=\$(grep -n '^ssh bsdtest@vmFreeBSD ' '${rtLog}' | head -n 1 | cut -d: -f1) && last=\$(grep -n '^ssh bsdtest@vmFreeBSD ' '${rtLog}' | tail -n 1 | cut -d: -f1) && (( up < first && last < back )) && grep -qE '^vmstate wrap vmFreeBSD --wait 0 --why gitsby: unix tests -- .*remote-tests\.bash --held unix vmFreeBSD bsdtest@vmFreeBSD\$' '${rtLog}' && grep -qE '^lock wrap vmFreeBSD --wait 0 --why gitsby: unix tests -- ' '${rtLog}' && grep -qE '^lock wrap vmDebARM64 --wait 0 --why ' '${rtLog}' && ! grep -qxF 'vmstate up vmDebARM64' '${rtLog}' && grep -qxF '  passed on: b26 b29w vmDebARM64 vmFreeBSD' '${rtOut}' && ! grep -qF 'note: no VM state helper' '${rtOut}'"
		fAssert "[dee71] with the helper there, every box goes through its wrap, told why, and the lock is never called around it" \
			bash -c "grep -qE '^vmstate wrap b26 --wait 0 --why gitsby: mac tests -- ' '${rtLog}' && grep -qE '^vmstate wrap b29w --wait 0 --why gitsby: windows tests -- ' '${rtLog}' && grep -qE '^vmstate wrap vmDebARM64 --wait 0 --why gitsby: unix tests -- ' '${rtLog}' && [[ \$(grep -c '^lock wrap ' '${rtLog}') == 4 && \$(grep -c '^vmstate wrap ' '${rtLog}') == 4 ]]"
		: > "${rtFail}/asleep-bsdtest@vmFreeBSD"; : > "${rtFail}/noup-vmFreeBSD"
		fRemoteRun "${rtBins[@]}"
		rm -f -- "${rtFail:?}/noup-vmFreeBSD" "${rtFail:?}"/asleep-*
		fAssert "[dedpd] a VM that does not come up is skipped with the helper's reason, named as SKIP in the summary, and the run passes" \
			bash -c "[[ '${rtRc}' == 0 ]] && grep -qxF '  SKIP: vmFreeBSD, the VM was off and did not come up (exit 1): x_vm-state.bash: vmFreeBSD: no ssh after 600s. Run restore once it settles.' '${rtOut}' && ! grep -q '^ssh bsdtest@vmFreeBSD' '${rtLog}' && grep -qxF '  passed on: b26 b29w vmDebARM64; SKIP: vmFreeBSD' '${rtOut}'"
		: > "${rtFail}/norestore-vmFreeBSD"
		fRemoteRun "${rtBins[@]}"
		rm -f -- "${rtFail:?}/norestore-vmFreeBSD" "${rtFail:?}/spice-5900"
		fAssert "[dedpe] a VM the helper could not put back is warned about, and its result stands" \
			bash -c "[[ '${rtRc}' == 0 ]] && grep -qxF '  WARNING: vmFreeBSD was off, and may not be put back (exit 1): x_vm-state.bash: vmFreeBSD: still up after 300s, note kept' '${rtOut}' && grep -qxF '  passed on: b26 b29w vmDebARM64 vmFreeBSD' '${rtOut}'"
		## b29w taken, and vm925w off: it has to be up before vmFreeBSD, which stays up after.
		echo off > "${rtFail}/vm-vm925w"; : > "${rtFail}/busy-b29w"; : > "${rtFail}/norestore-vmFreeBSD"
		fRemoteRun "${rtBins[@]}"
		rm -f -- "${rtFail:?}/vm-vm925w" "${rtFail:?}/busy-b29w" "${rtFail:?}/norestore-vmFreeBSD" "${rtFail:?}/spice-5900" "${rtFail:?}/vm-vmFreeBSD" "${rtVm:?}"
		fAssert "[dee73] the Windows box goes first, so vm925w is up before a VM that would take its port" \
			bash -c "[[ '${rtRc}' == 0 ]] && win=\$(grep -n '^vmstate wrap vm925w ' '${rtLog}' | cut -d: -f1) && other=\$(grep -nE '^vmstate wrap (b26|vmFreeBSD|vmDebARM64) ' '${rtLog}' | head -n 1 | cut -d: -f1) && (( win < other )) && grep -qE '^ssh vm925wa? .*-test\.v' '${rtLog}' && ! grep -qF 'Failed to reserve port' '${rtOut}' && grep -qxF '  passed on: b26 vm925w vmDebARM64 vmFreeBSD; SKIP: b29w' '${rtOut}'"
		: > "${rtFail}/suitefail-bsdtest@vmFreeBSD"
		fRemoteRun "${rtBins[@]}"
		rm -f -- "${rtFail:?}/suitefail-bsdtest@vmFreeBSD"
		fAssert "[ddgm7] a failing suite on a Unix box fails the run"  bash -c "[[ '${rtRc}' == 1 ]] && grep -qxF '  FAIL: vmFreeBSD test.bash' '${rtOut}' && grep -qF 'failed on: vmFreeBSD' '${rtOut}'"
		echo 'REMOTE_UNIX_HOSTS+=("vmOther:u@vmOther")' >> "${rt}/cicd/config.bash"
		fRemoteRun "${rtBins[@]}"
		fRemoteConfig
		fAssert "[ddgm8] a Unix box with no target set stops the run before anything is reached" \
			bash -c "[[ '${rtRc}' == 2 ]] && grep -qF 'REMOTE_UNIX_TARGETS has no target like freebsd/amd64 for vmOther' '${rtOut}' && [[ ! -s '${rtLog}' ]]"

		fAssert "[dedp8] Windows tries b29w before vm925w, by that name only, and vmKt6m runs beside b26" \
			bash -c "grep -qxF 'REMOTE_WINDOWS_HOSTS=(\"b29w\" \"vm925w\")' '${root}/cicd/config.bash' && ! grep -q 'b29w-wif' '${root}/cicd/config.bash' && grep -qE '^REMOTE_MAC_HOSTS=\(\"b26\" \"vmKt6m:vmkt6m\"\)\$' '${root}/cicd/config.bash'"
		fAssert "[dedp9] a box's temp root is HOST_TEMP, then TMPDIR less its last slash, then /tmp"  fRemoteDirSh
		## Last, since it replaces the copy the checks above looked at.
		mv "${rtMac}/gitsby-remote-tests" "${rtMac}/ours"
		mkdir -p "${rtMac}/gitsby-remote-tests"
		echo theirs > "${rtMac}/gitsby-remote-tests/keep.txt"
		fRemoteRun --mac-bin "${rtMacBin}"
		fAssert "[ddg8r] a folder of that name without the stage's mark is left alone, and the run fails" \
			bash -c "[[ '${rtRc}' == 1 && \"\$(cat '${rtMac}/gitsby-remote-tests/keep.txt')\" == theirs && ! -e '${rtMac}/gitsby-remote-tests/tree' ]] && grep -qF 'is not this stage' '${rtOut}'"
	fi

	## Go-only: the renamed commands, the aliases that keep every 2.1.0 spelling working, and
	## 'whoami'. The scripts are frozen at the old surface, so asserting the new names on their
	## legs would only prove that a frozen file is frozen.
	local renDir="${work}/rename"
	git clone --quiet "${origin}" "${renDir}"
	## Off since 2026-11-10: the help names the placeholder [message], as the README and the Syntax lines do. df4ej and df4ek below.
	# fAssertOut "[dbefw] help leads with the new name" 'pullcom \[msg\] \.+: Pull updates'        "${gitsby}" --help
	# fAssertOut "[dbefx] and offers br merge"          'br merge \[msg\] \.+: Merge current'      "${gitsby}" --help
	fAssertOut "[df4ej] help leads with the new name" 'pullcom \[message\] \.+: Pull updates'    "${gitsby}" --help
	fAssertOut "[df4ek] and offers br merge"          'br merge \[message\] \.+: Merge current'  "${gitsby}" --help
	fAssertOut "[dbefy] and lists whoami"             'whoami \.+: Show account, ssh key'        "${gitsby}" --help
	## Every accepted spelling, because a ladder is only worth having if the whole ladder is
	## there - a missing rung reads as a typo the tool refused for no reason.
	local spelling
	for spelling in pullcom update pull pullc pullco pullcomm pullcommit; do
		fAssert "[dbefz] '${spelling}' commits" bash -c "cd '${renDir}' && echo x >> '${spelling}.txt' && '${gitsby}' -q ${spelling} 'via ${spelling}' && git -C '${renDir}' log -1 --pretty=%s | grep -qx 'via ${spelling}'"
	done
	fAssertPlan "[dbeg0] 'br merge' merges the current branch" 'git merge --no-ff renmerge' \
		bash -c "cd '${renDir}' && '${gitsby}' -q br create renmerge >/dev/null && '${gitsby}' -q br merge 'merged' 2>&1"
	fAssertPlan "[dbeg1] 'br land' still does the same"        'git merge --no-ff renland' \
		bash -c "cd '${renDir}' && '${gitsby}' -q br create renland >/dev/null && '${gitsby}' -q br land 'landed' 2>&1"
	fAssertOut  "[dbeg2] an unknown br subcommand names merge, not land" 'switch, merge, prune' \
		bash -c "cd '${renDir}' && '${gitsby}' -q br frobnicate 2>&1"
	## whoami is the status block's identity half on its own, and the one read-only command
	## that answers outside a repo - which is where you ask it, before cloning anything.
	fAssert     "[dbeg3] whoami exits 0"              bash -c "cd '${renDir}' && '${gitsby}' whoami"
	fAssertOut  "[dbeg4] and names the commit author" '^Author \.+: test <test@test>' \
		bash -c "cd '${renDir}' && '${gitsby}' whoami 2>&1"
	fAssertNotOut "[dbeg5] and leaves out the working-tree state" 'Local changes:' \
		bash -c "cd '${renDir}' && '${gitsby}' whoami 2>&1"
	fAssert     "[dbeg6] whoami answers outside a repo" bash -c "cd '${work}' && '${gitsby}' whoami"
	fAssertFail "[dbeg7] whoami with a trailing argument rejected" \
		bash -c "cd '${renDir}' && '${gitsby}' whoami extra"
	## Both older spellings are permanent aliases, so neither may quietly become a typo.
	for spelling in who identity; do
		fAssertOut "[dbjen] '${spelling}' answers as whoami" '^Author \.+: test <test@test>' \
			bash -c "cd '${renDir}' && '${gitsby}' ${spelling} 2>&1"
	done

	## --offline was a silent spelling of --no-fetch that never stopped a push. It is refused by
	## name now, so the one thing it promised can't be believed on the strength of the word.
	fAssertOut  "[dbfhe] --offline is refused by name"              'no --offline option' \
		bash -c "cd '${renDir}' && '${gitsby}' --offline status 2>&1"
	fAssertOut  "[dbfhf] and points at the option that does exist"  'use --no-fetch' \
		bash -c "cd '${renDir}' && '${gitsby}' --offline status 2>&1"
	fAssertFail "[dbfhg] --offline ahead of raw is refused, not handed to the tool" \
		bash -c "cd '${renDir}' && '${gitsby}' --offline raw git status"
	fAssert     "[dbfhh] --no-fetch still parses"  bash -c "cd '${renDir}' && '${gitsby}' --no-fetch status"
	fAssert     "[dbfhj] and so does --nofetch"    bash -c "cd '${renDir}' && '${gitsby}' --nofetch status"

	## Options and no command ask what no arguments ask. -q means no prompts, never no output.
	fAssertOut  "[dbfhk] '-q' alone prints the command list"  'Common commands:' \
		bash -c "cd '${renDir}' && '${gitsby}' -q 2>&1"
	fAssertFail "[dbfhm] and still exits nonzero"            bash -c "cd '${renDir}' && '${gitsby}' -q"
	fAssertOut  "[dbfhn] '-q --help' prints it too"          'Common commands:' \
		bash -c "cd '${renDir}' && '${gitsby}' -q --help 2>&1"

	## pr was the one command that dropped a trailing argument in silence.
	fAssertOut  "[dbfhp] 'pr <n> extra' names the extra argument"  "Unexpected extra argument 'extra'" \
		bash -c "cd '${renDir}' && '${gitsby}' -q pr 5 extra 2>&1"
	fAssertOut  "[dbfhq] 'pr create' with an unquoted title says to quote it"  'quote your title' \
		bash -c "cd '${renDir}' && '${gitsby}' -q pr create My title 2>&1"
	fAssertOut  "[dbfhr] and a longer unquoted one says so too"  'quote it' \
		bash -c "cd '${renDir}' && '${gitsby}' -q pr create My much longer title 2>&1"

	## Ours come before 'raw', the tool's after it - which is not the same as never having heard
	## of what was typed.
	fAssertOut  "[dbfhs] an option between raw and the tool says where ours go"  "options come before 'raw'" \
		bash -c "cd '${renDir}' && '${gitsby}' raw -q git status 2>&1"

	## An option a command doesn't read is refused, not dropped. raw was the last way past --staged.
	fAssertOut  "[df4eb] --staged ahead of raw is refused"  'staged works with pullcom, sync' \
		bash -c "cd '${renDir}' && '${gitsby}' --staged raw git status 2>&1"
	fAssertOut  "[df4ec] -m on status is refused, naming what takes it"  'm works with pullcom, .* and repo connect\.' \
		bash -c "cd '${renDir}' && '${gitsby}' -q status -m hello 2>&1"
	fAssert     "[df4ed] --no-fetch and --any-identity still go ahead of raw" \
		bash -c "cd '${renDir}' && '${gitsby}' -q --no-fetch --any-identity raw git rev-parse HEAD >/dev/null"
	## '--' ends our options, the way POSIX and git have it. It used to be a positional, so
	## 'pullcom --' committed with the message '--'.
	local ddRepo="${work}/dashdash"
	git init --quiet -b main "${ddRepo}" && echo a > "${ddRepo}/a.txt"
	fAssert     "[df4er] after '--' a message can start with a dash" \
		bash -c "cd '${ddRepo}' && '${gitsby}' -q -NoFetch pullcom -- '-v bump' >/dev/null && [[ \"\$(git log -1 --format=%s)\" == '-v bump' ]]"

	## ------------------------------------------------------------------------------------
	## Directive review 20260819. Every check below fails against the build that preceded it,
	## bar the two marked as follow-up state checks on the run above them.
	local dr="${work}/$1-dirrev"
	mkdir -p "${dr}/bin" "${dr}/home/${confRel}" "${dr}/tree"
	local drCanon="${dr}"
	((isWindows)) && drCanon="$( cd "${dr}" && pwd -W )"

	## rev-parse --is-inside-work-tree answers in text and exits zero either way, so the exit
	## code says only that we are somewhere git understands. A bare repo and the .git directory
	## are both that, and neither is a place any of this means anything.
	git init --quiet --bare -b main "${dr}/bare.git"
	git init --quiet -b main "${dr}/wt"
	( cd "${dr}/wt" && echo a > a.txt && git add --all && git commit --quiet -m init )
	fAssertOut "[dbfry] a bare repo is refused by name"       'bare repository' \
		bash -c "cd '${dr}/bare.git' && '${gitsby}' -q -NoFetch status 2>&1"
	fAssertOut "[dbfrz] and the .git directory itself too"    "'\.git' directory" \
		bash -c "cd '${dr}/wt/.git' && '${gitsby}' -q -NoFetch status 2>&1"

	## With no remote at all the offline check never trips - there is nothing to find
	## unreachable - so the tag was cut, pushed nowhere, and the run ended on "Done."
	fAssertOut "[dbfs0] release with no origin refuses"       "No 'origin' remote, and a release" \
		bash -c "cd '${dr}/wt' && '${gitsby}' -q -NoFetch release 2>&1"
	fAssert    "[dbfs1] and cut no tag"                       bash -c "cd '${dr}/wt' && [[ -z \"\$(git tag --list)\" ]]"

	## A bare 'git fetch' follows the current branch's own tracking remote, and every existence
	## check afterwards reads origin. Only a fetch that names origin sees a branch pushed there.
	git init --quiet --bare -b main "${dr}/f-origin.git"
	git init --quiet --bare -b main "${dr}/f-other.git"
	git clone --quiet "${dr}/f-origin.git" "${dr}/fetchr" 2>/dev/null
	(
		cd "${dr}/fetchr" && echo a > a.txt && git add --all && git commit --quiet -m init
		git push --quiet -u origin main
		git remote add other "${dr}/f-other.git" && git push --quiet other main
		git branch --quiet --set-upstream-to=other/main main
	)
	git clone --quiet "${dr}/f-origin.git" "${dr}/pusher" 2>/dev/null
	( cd "${dr}/pusher" && git checkout --quiet -b brandnew && git push --quiet -u origin brandnew )
	fAssert "[dbfs2] the pre-command fetch names origin, not the branch's own remote" \
		bash -c "cd '${dr}/fetchr' && '${gitsby}' -q status >/dev/null 2>&1; git -C '${dr}/fetchr' show-ref --verify --quiet refs/remotes/origin/brandnew"

	## br merge puts off its remote delete while origin is unreachable; prune had no such
	## check, so each push failed and was reported as "already gone" - blaming the branch for a
	## network problem, with a summary that read as if it had finished.
	git init --quiet --bare -b main "${dr}/p-origin.git"
	git clone --quiet "${dr}/p-origin.git" "${dr}/prune" 2>/dev/null
	(
		cd "${dr}/prune" && echo a > a.txt && git add --all && git commit --quiet -m init
		git push --quiet -u origin main
		git checkout --quiet -b landed && git push --quiet -u origin landed
		git checkout --quiet main && git merge --quiet --no-ff landed -m merge && git push --quiet
	)
	fSafeRm "${dr:?}/p-origin.git" >/dev/null
	fAssertOut "[dbfs3] br prune offline leaves origin's copies alone"  "left origin's copies" \
		bash -c "cd '${dr}/prune' && '${gitsby}' -q br prune 2>&1"
	fAssert    "[dbfs4] but still deletes the local branch"    bash -c "cd '${dr}/prune' && [[ -z \"\$(git branch --list landed)\" ]]"

	## git's DWIM creates a tracking branch from a remote copy only when exactly one remote has
	## it; with two it refuses to guess, and the up-front check never noticed because it only
	## ever looks at origin.
	git init --quiet --bare -b main "${dr}/t-origin.git"
	git init --quiet --bare -b main "${dr}/t-other.git"
	git clone --quiet "${dr}/t-origin.git" "${dr}/two" 2>/dev/null
	(
		cd "${dr}/two" && echo a > a.txt && git add --all && git commit --quiet -m init
		git push --quiet -u origin main
		git checkout --quiet -b feature && git push --quiet -u origin feature
		git checkout --quiet main
		git remote add other "${dr}/t-other.git"
		git push --quiet other main && git push --quiet other feature
		git branch --quiet -D feature && git fetch --quiet --all
	)
	fAssert "[dbfs5] br switch works with two remotes with the branch" \
		bash -c "cd '${dr}/two' && '${gitsby}' -q -NoFetch br switch feature && [[ \"\$(git branch --show-current)\" == feature ]]"

	## Two accounts claiming one folder produce the same includeIf key twice. --unset-all takes
	## every entry at once, so the second pass found nothing and git's exit 5 was read as a
	## failure: the config was left with no rules at all, and the command reported an error.
	fStub "${dr}/bin/gh" <<-'GHEOF'
		#!/usr/bin/env bash
		case "$1 $2" in
			"auth token") exit 1 ;;
			"api user")   echo "${FAKE_GH_ACTIVE:-someoneelse}"; exit 0 ;;
			"config get") [[ " $* " == *" user "* ]] && { echo "${FAKE_GH_ACTIVE:-someoneelse}"; exit 0; } ;;
		esac
		exit 1
	GHEOF
	cat > "${dr}/home/${confRel}/config.shcl" <<-CFGEOF
		account.abe.path      = ${drCanon}/tree
		account.abe.ghAccount = abe
		account.abe.name      = Abe Person
		account.abe.email     = abe@example.com
		account.zed.path      = ${drCanon}/tree
		account.zed.ghAccount = zed
	CFGEOF
	: > "${dr}/home/.gitconfig"
	git init --quiet -b main "${dr}/tree/proj"
	( cd "${dr}/tree/proj" && echo a > a.txt && git add --all && git commit --quiet -m init )
	local drEnv="${acNoDiscovery} HOME='${dr}/home' GIT_CONFIG_GLOBAL='${dr}/home/.gitconfig' PATH='${dr}/bin:${PATH}'"
	fAssert "[dbfs6] account apply runs with two accounts on one folder" \
		bash -c "cd '${dr}/tree/proj' && env ${drEnv} '${gitsby}' -q account apply >/dev/null"
	fAssert "[dbfs7] and a second run leaves the rules in place" \
		bash -c "cd '${dr}/tree/proj' && env ${drEnv} '${gitsby}' -q account apply >/dev/null && grep -q 'gitsby/accounts' '${dr}/home/.gitconfig'"
	fAssertOut "[dbfs8] and the contested folder is called out" 'More than one account claims' \
		bash -c "cd '${dr}/tree/proj' && env ${drEnv} '${gitsby}' -q account 2>&1"
	## The two tie-breaks used to disagree: gitsby keeps the first rule declared, git keeps the
	## last written, and sorting the plan by text put them in opposite orders.
	fAssertOut "[dbfs9] gitsby keeps the first rule declared"  'Account \.+: abe' \
		bash -c "cd '${dr}/tree/proj' && env ${drEnv} '${gitsby}' -q account 2>&1"
	fAssert "[dbfsa] and plain git now resolves it the same way" \
		bash -c "cd '${dr}/tree/proj' && env ${drEnv} git config gitsby.ghAccount | grep -qx abe"

	## Account selection is skipped entirely under --any-identity - the token, the key and the
	## commit author all stay as they were - and the block used to name the account anyway.
	fAssertOut "[dbfsb] --any-identity says the account was not applied"  'nothing applied - gitsby was run with --any-identity' \
		bash -c "cd '${dr}/tree/proj' && env ${drEnv} '${gitsby}' -q -NoFetch --any-identity status 2>&1"

	## Treating a malformed count as zero numbers our entries over the caller's first few and
	## leaves the rest applying - half a config each, and nobody's intent.
	fAssertOut "[dbfsc] a GIT_CONFIG_COUNT that isn't a count stops the run"  "isn't a count" \
		bash -c "cd '${dr}/tree/proj' && env ${drEnv} GIT_CONFIG_COUNT=notanumber '${gitsby}' -q -NoFetch identity 2>&1"

	## A token read from a file says nothing about whose it is: the name came from a config key
	## beside it, so a stale file reports the right name and pushes as the wrong person.
	printf 'gho_stale\n' > "${dr}/token"
	cat > "${dr}/token.shcl" <<-TOKEOF
		account.abe.path      = ${drCanon}/tree
		account.abe.ghAccount = abe
		account.abe.tokenFile = ${drCanon}/token
	TOKEOF
	fAssertOut "[dbfsd] a file-sourced token is checked against the account it claims"  "authenticates as 'someoneelse'" \
		bash -c "cd '${dr}/tree/proj' && env ${drEnv} '${gitsby}' -q -NoFetch --config '${dr}/token.shcl' identity 2>&1"

	## Naming an account for a repo you only cloned tells a single-account user about a feature
	## they never configured, and claims something was applied when nothing was.
	git init --quiet -b main "${dr}/stranger"
	(
		cd "${dr}/stranger" && echo a > a.txt && git add --all && git commit --quiet -m init
		git remote add origin https://github.com/stranger/repo.git
	)
	fAssertNotOut "[dbfse] raw names no account for a repo you only cloned"  'acting as' \
		bash -c "cd '${dr}/stranger' && env ${drEnv} '${gitsby}' raw git status 2>&1"

	## Mode bits, where the platform has any worth reading. A token file everyone can read loads
	## without a word, and the fragment directory was created 0777 and left to umask.
	if ((! isWindows)); then
		chmod 644 "${dr}/token"
		fAssertOut "[dbfsf] a token file other users can read is called out"  'readable by other users' \
			bash -c "cd '${dr}/tree/proj' && env ${drEnv} '${gitsby}' -q -NoFetch --config '${dr}/token.shcl' identity 2>&1"
		fAssertOut "[df046] with the file on its own line"  "^ +: +File: .*/token$" \
			bash -c "cd '${dr}/tree/proj' && env ${drEnv} '${gitsby}' -q -NoFetch --config '${dr}/token.shcl' identity 2>&1"
		fAssertOut "[df048] and the chmod to run"  "^ +: +chmod 600 '.*/token'$" \
			bash -c "cd '${dr}/tree/proj' && env ${drEnv} '${gitsby}' -q -NoFetch --config '${dr}/token.shcl' identity 2>&1"
		fAssert "[dbfsg] the account fragments are yours alone" \
			bash -c "[[ \"\$(fMode '${dr}/home/${confRel}/accounts')\" == 700 ]] && [[ \"\$(fMode '${dr}/home/${confRel}/accounts/github.com_abe.gitconfig')\" == 600 ]]"
	else
		fSkipBlock "token file and fragment folder modes (not on Windows)"
	fi

	##••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••
	## Other git hosts. The host decides the tool, the tool is reached only for a host it serves,
	## and what never needed a host CLI works without one. A '.test' host resolves nowhere.
	##••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••••
	local fg="${work}/$1-githost"
	mkdir -p "${fg}/bin" "${fg}/debbin"
	## A deterministic tea. Logs every call the way the gh stub does, so a check can see not only
	## that a pull request was asked for but which vocabulary it was asked in.
	fStub "${fg}/bin/tea" <<'TEAEOF'
#!/usr/bin/env bash
[[ -n "${FAKE_TEA_LOG:-}" ]] && echo "$*" >> "${FAKE_TEA_LOG}"
[[ "$1" == "--version" ]] && { printf 'Version: \033[1m%s\033[0m\tgolang: 1.24.4\n' "${FAKE_TEA_VERSION:-development}"; exit 0; }
case "$1 $2" in
"logins list") [[ -n "${FAKE_TEA_FAIL:-}" ]] && { echo "${FAKE_TEA_FAIL}" >&2; exit 1; }
               printf '"Name"\t"URL"\t"SSHHost"\t"User"\t"Default"\n' ;
               printf '"work"\t"%s"\t""\t"%s"\t"true"\n' "${FAKE_TEA_URL:-https://git.example.test}" "${FAKE_TEA_USER:-giteauser}" ;;
"pulls list")  printf '"index"\t"head"\n' ; [[ -n "${FAKE_TEA_EXISTING:-}" ]] && printf '"%s"\t"%s"\n' "${FAKE_TEA_EXISTING}" "${FAKE_TEA_HEAD:-feat}" ;;
"pulls "[0-9]*) printf '"index"\t"head"\t"base"\t"state"\n"%s"\t"%s"\t"%s"\t"open"\n' "$2" "${FAKE_TEA_HEAD:-feat}" "${FAKE_TEA_BASE:-dev}" ;;
*)             [[ -n "${FAKE_TEA_ENV:-}" ]] && echo "url=${GITEA_INSTANCE_URL:-} token=${GITEA_TOKEN:-}" ;;
esac
exit 0
TEAEOF
	## The same program under the name Debian packages it as. Looking for one spelling finds it only on
	## the machines that happen to use that one.
	fStub "${fg}/debbin/tea-cli" <<'TEAEOF'
#!/usr/bin/env bash
[[ -n "${FAKE_TEA_LOG:-}" ]] && echo "$*" >> "${FAKE_TEA_LOG}"
exit 0
TEAEOF
	fStub "${fg}/bin/glab" <<'GLEOF'
#!/usr/bin/env bash
[[ -n "${FAKE_GLAB_LOG:-}" ]] && echo "$*" >> "${FAKE_GLAB_LOG}"
echo "host=${GITLAB_HOST:-} token=${GITLAB_TOKEN:-}${GITLAB_API_HOST:+ api=${GITLAB_API_HOST}}"
GLEOF
	## tig and lazygit are git underneath, so they get the account through git's own config.
	fStub "${fg}/bin/tig" <<'TIGEOF'
#!/usr/bin/env bash
git config --get-all credential.https://git.example.test.helper
TIGEOF
	## gh is on the path throughout this block, and must never be the one that answers.
	fStub "${fg}/bin/gh" <<'GHEOF'
#!/usr/bin/env bash
[[ -n "${FAKE_GH_LOG:-}" ]] && echo "$*" >> "${FAKE_GH_LOG}"
exit 0
GHEOF
	cp "${fg}/bin/gh" "${fg}/debbin/gh" 2>/dev/null; fStubShim "${fg}/debbin/gh"
	local fgRepo="${fg}/proj"
	git init --quiet -b main "${fgRepo}"
	(
		cd "${fgRepo}" || exit 1
		echo a > a.txt && git add --all && git commit --quiet -m init
		git remote add origin https://git.example.test/acme/proj.git
	)
	local fgPath="${fg}/bin:${PATH}"
	local fgDeb="${fg}/debbin:${PATH}"
	## A path with git and no host CLI. Not empty, or git is missing first. Linked, not wrapped,
	## since an env bash wrapper can't find bash here.
	mkdir -p "${fg}/gitonly"
	local fgBare="${fg}/gitonly"
	## bash as well as git: ${gitsby} is itself a '#!/usr/bin/env bash' shim, so emptying the PATH of
	## bash stops the binary launching at all - which reads as "not a git repository", not as the
	## refusal under test.
	if ! ln -s "$(command -v bash)" "${fg}/gitonly/bash" 2>/dev/null || ! ln -s "$(command -v git)" "${fg}/gitonly/git" 2>/dev/null; then
		## No symlinks (Windows without developer mode): keep the real path on, minus the stubs.
		fgBare="${PATH}"
	fi

	## The whole point: a Gitea remote is served by tea, and gh - installed, on the path, perfectly
	## willing - is not asked anything at all.
	: > "${fg}/tea.log"; : > "${fg}/gh.log"
	fAssert "[dbg5e] a Gitea remote lists pull requests through tea" \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' FAKE_TEA_LOG='${fg}/tea.log' FAKE_GH_LOG='${fg}/gh.log' '${gitsby}' -q -NoFetch pr && grep -q '^pulls list' '${fg}/tea.log'"
	fAssert "[dbg5f] and gh is never run for it, though it is installed" \
		bash -c "! grep -q . '${fg}/gh.log'"
	## Debian renames the binary because the name was taken. One spelling found is not both found.
	: > "${fg}/deb.log"
	fAssert "[dbg5g] tea is found under the 'tea-cli' name too" \
		bash -c "cd '${fgRepo}' && PATH='${fgDeb}' FAKE_TEA_LOG='${fg}/deb.log' '${gitsby}' -q -NoFetch pr && grep -q . '${fg}/deb.log'"

	## No CLI for the host: the refusal has to name the host that decided it and the tool that would
	## serve it. Telling a Gitea user to install a GitHub client is the failure this replaced.
	fAssertFail "[dbg5h] a Gitea remote with no host CLI refuses"  bash -c "cd '${fgRepo}' && PATH='${fgBare}' '${gitsby}' -q -NoFetch pr"
	fAssertOut  "[dbg5j] and names the host that decided it"  'git\.example\.test' \
		bash -c "cd '${fgRepo}' && PATH='${fgBare}' '${gitsby}' -q -NoFetch pr 2>&1"
	fAssertOut  "[dbg5k] and points at tea rather than gh"  'tea' \
		bash -c "cd '${fgRepo}' && PATH='${fgBare}' '${gitsby}' -q -NoFetch pr 2>&1"

	## 'repo url' only ever rewrites text - it asks the host nothing - so refusing it anywhere but
	## github.com was the parser's limit showing through as a rule.
	fAssertOut "[dbg5m] repo url shows a Gitea remote's ssh spelling"    'git@git\.example\.test:acme/proj\.git' \
		bash -c "cd '${fgRepo}' && '${gitsby}' -q -NoFetch repo url 2>&1"
	fAssertOut "[dbg5n] repo url shows its https spelling too"           'https://git\.example\.test/acme/proj\.git' \
		bash -c "cd '${fgRepo}' && '${gitsby}' -q -NoFetch repo url 2>&1"
	fAssert    "[dbg5p] repo url converts a Gitea remote to ssh" \
		bash -c "cd '${fgRepo}' && '${gitsby}' -q -NoFetch repo url ssh >/dev/null && git -C '${fgRepo}' remote get-url origin | grep -qx 'git@git.example.test:acme/proj.git'"
	fAssert    "[dbg5q] and back to https" \
		bash -c "cd '${fgRepo}' && '${gitsby}' -q -NoFetch repo url https >/dev/null && git -C '${fgRepo}' remote get-url origin | grep -qx 'https://git.example.test/acme/proj.git'"
	## The plan named a github.com address, and the command then set the Gitea one.
	fAssertPlan "[dcnqh] repo url plans the Gitea address it sets"  'git remote set-url origin git@git\.example\.test:acme/proj\.git' \
		bash -c "cd '${fgRepo}' && '${gitsby}' -q -NoFetch repo url ssh 2>&1; git -C '${fgRepo}' remote set-url origin https://git.example.test/acme/proj.git"

	## The identity block exists to say who the next command acts as. On a host gh does not serve it
	## had no answer at all - it printed nothing rather than saying it could not tell.
	fAssertOut "[dbg5r] the identity block names the git host"  'Git host .*git\.example\.test' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch identity 2>&1"
	fAssertOut "[dbg5s] and who tea has a login for there"      'giteauser' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch identity 2>&1"
	fAssertNotOut "[dbg5t] and prints no GitHub line for it"      'GitHub .gh.' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch identity 2>&1"
	## A tea that fails has said nothing about logins. "No login" would send someone off to add one
	## they may already have.
	fAssertOut    "[dcmp5] a tea that fails is not read as holding no login"  "\(unknown - couldn't ask tea: tea config is unreadable\)" \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' FAKE_TEA_FAIL='tea config is unreadable' '${gitsby}' -q -NoFetch identity 2>&1"
	fAssertNotOut "[dcmp6] and does not say tea has no login"  'has no login for this host' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' FAKE_TEA_FAIL='tea config is unreadable' '${gitsby}' -q -NoFetch identity 2>&1"
	fAssertOut    "[dcmp7] a tea with no login for the host still says so"  "\(unknown - 'tea login add' has no login for this host\)" \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' FAKE_TEA_URL='https://other.example.test' '${gitsby}' -q -NoFetch identity 2>&1"

	## A token is a credential for the git host that issued it. An account that banks at github.com must
	## not have its token handed to a Gitea push - and the block has to say why, not report a missing
	## token that would have been the wrong one anyway.
	cat > "${fg}/gh-acct.shcl" <<-EOF
		account.work.path      = $(fWinPath "${fgRepo}")
		account.work.ghAccount = ghonly
		account.work.tokenFile = $(fWinPath "${fg}/token")
	EOF
	echo tok_ghonly > "${fg}/token"
	fAssertOut "[dbg5v] a github.com account is not applied to a Gitea remote"  'no access token used for git\.example\.test' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/gh-acct.shcl' identity 2>&1"
	fAssertOut "[dbg5w] and says it is the host that decided that"  'git\.example\.test' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/gh-acct.shcl' identity 2>&1"
	## Declaring the host is what makes the same account apply - and the credential helper is then
	## written for THAT host, never for github.com.
	cat > "${fg}/tea-acct.shcl" <<-EOF
		account.work.path      = $(fWinPath "${fgRepo}")
		account.work.host      = git.example.test
		account.work.user      = giteauser
		account.work.tokenFile = $(fWinPath "${fg}/token")
	EOF
	fAssertNotOut "[dbg5x] an account that declares the host IS applied"  'Why:' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/tea-acct.shcl' identity 2>&1"

	## raw tea and glab. Each takes a token from its own variables, so the account's goes there, with
	## its host beside it. glab sends its token to any host, so its API is pinned to the account's too.
	fAssertOut "[ddk64] raw tea hands tea the account's token and host"  '^url=https://git\.example\.test token=tok_ghonly$' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' FAKE_TEA_ENV=1 '${gitsby}' -q -NoFetch --config '${fg}/tea-acct.shcl' raw tea whoami"
	fAssertOut "[ddk65] and so does raw glab"  '^host=https://git\.example\.test token=tok_ghonly api=git\.example\.test$' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/tea-acct.shcl' raw glab auth status"
	## glab auth status with no host checks every host glab knows, and sends our one token to all of them.
	: > "${fg}/glab.log"
	fAssert "[de9jb] raw glab auth status is pinned to the account's host" \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' FAKE_GLAB_LOG='${fg}/glab.log' '${gitsby}' -q -NoFetch --config '${fg}/tea-acct.shcl' raw glab auth status >/dev/null && grep -qx 'auth status --hostname git.example.test' '${fg}/glab.log'"
	## A host's ssh endpoint (ssh.gitlab.gnome.org) is the same service, so its token still applies.
	## glab finds the repo only through a remote on GITLAB_HOST, so the account's host goes to the API.
	git -C "${fgRepo}" remote set-url origin git@ssh.git.example.test:acme/proj.git
	fAssertOut "[de9k7] a remote on ssh.<host> still gets the account's token and host" '^host=https://ssh\.git\.example\.test token=tok_ghonly api=git\.example\.test$' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/tea-acct.shcl' raw glab api user"
	git -C "${fgRepo}" remote set-url origin https://git.example.test/acme/proj.git
	## A GitLab remote is served by glab, not tea. The remote is on the ssh endpoint, and the repo is
	## two groups deep, so glab is told the repo with -R rather than left to read it from the remote.
	mkdir -p "${fg}/glbin"
	fStub "${fg}/glbin/glab" <<'GLEOF'
#!/usr/bin/env bash
[[ -n "${FAKE_GLAB_LOG:-}" ]] && echo "$* api=${GITLAB_API_HOST:-} host=${GITLAB_HOST:-} token=${GITLAB_TOKEN:-}" >> "${FAKE_GLAB_LOG}"
case "$1 $2" in
"mr view")  if [[ -n "${FAKE_GLAB_VIEW:-}" ]]; then printf '%s\n' "${FAKE_GLAB_VIEW}"; else echo "{\"iid\":7,\"state\":\"${FAKE_GLAB_STATE:-opened}\",\"source_branch\":\"glfeat\",\"target_branch\":\"main\"}"; fi ;;
"mr list")  if [[ -n "${FAKE_GLAB_EXISTING:-}" ]]; then echo "[{\"iid\":${FAKE_GLAB_EXISTING}}]"; else echo "[]"; fi ;;
esac
exit 0
GLEOF
	local fgGl="${fg}/glproj" fgGlPath="${fg}/glbin:${fg}/bin:${PATH}"
	git init --quiet -b main "${fgGl}"
	(
		cd "${fgGl}" || exit 1
		echo a > a.txt && git add --all && git commit --quiet -m init
		git remote add origin git@ssh.gitlab.example.test:grp/sub/proj.git
		git checkout --quiet -b glfeat && echo b > b.txt && git add --all && git commit --quiet -m feat
	)
	cat > "${fg}/gl-acct.shcl" <<-EOF
		account.work.path      = $(fWinPath "${fgGl}")
		account.work.host      = gitlab.example.test
		account.work.user      = gluser
		account.work.tokenFile = $(fWinPath "${fg}/token")
	EOF
	: > "${fg}/glab.log"; : > "${fg}/tea.log"
	fAssert "[dea15] a GitLab remote lists merge requests through glab, with -R" \
		bash -c "cd '${fgGl}' && PATH='${fgGlPath}' FAKE_GLAB_LOG='${fg}/glab.log' FAKE_TEA_LOG='${fg}/tea.log' '${gitsby}' -q -NoFetch pr && grep -q '^mr list -R grp/sub/proj ' '${fg}/glab.log'"
	fAssert "[dea16] and tea is never run for it" \
		bash -c "! grep -q . '${fg}/tea.log'"
	: > "${fg}/glab.log"
	fAssert "[dea17] pr <n> shows the merge request and its diff" \
		bash -c "cd '${fgGl}' && PATH='${fgGlPath}' FAKE_GLAB_LOG='${fg}/glab.log' '${gitsby}' -q -NoFetch pr 7 && grep -q '^mr view 7 -R grp/sub/proj ' '${fg}/glab.log' && grep -q '^mr diff 7 -R grp/sub/proj ' '${fg}/glab.log'"
	: > "${fg}/glab.log"
	fAssert "[dea18] glab gets the account's token and host for pr" \
		bash -c "cd '${fgGl}' && PATH='${fgGlPath}' FAKE_GLAB_LOG='${fg}/glab.log' '${gitsby}' -q -NoFetch --config '${fg}/gl-acct.shcl' pr && grep -q 'host=https://gitlab\.example\.test token=tok_ghonly\$' '${fg}/glab.log'"
	## raw glab is left to find the repo itself, and glab takes it only from a remote on GITLAB_HOST.
	: > "${fg}/glab.log"
	fAssert "[dea3p] raw glab names the remote's ssh host, with the API on the account's" \
		bash -c "cd '${fgGl}' && PATH='${fgGlPath}' FAKE_GLAB_LOG='${fg}/glab.log' '${gitsby}' -q -NoFetch --config '${fg}/gl-acct.shcl' raw glab repo view && grep -qx 'repo view api=gitlab\.example\.test host=https://ssh\.gitlab\.example\.test token=tok_ghonly' '${fg}/glab.log'"
	## glab sends GITLAB_TOKEN to any host it's pointed at, so a run aimed at another host gets none.
	: > "${fg}/glab.log"
	fAssert "[df4w6] raw glab pointed at another host gets no token" \
		bash -c "cd '${fgGl}' && env -u GITLAB_TOKEN -u GITLAB_HOST -u GITLAB_API_HOST PATH='${fgGlPath}' FAKE_GLAB_LOG='${fg}/glab.log' '${gitsby}' -q -NoFetch --config '${fg}/gl-acct.shcl' raw glab api --hostname gitlab.com user >/dev/null && grep -qx 'api --hostname gitlab.com user api= host= token=' '${fg}/glab.log'"
	fAssertOut "[df4w7] and says so" 'not acting as the account: glab is pointed at gitlab\.com' \
		bash -c "cd '${fgGl}' && PATH='${fgGlPath}' '${gitsby}' -NoFetch --config '${fg}/gl-acct.shcl' raw glab api --hostname gitlab.com user 2>&1 >/dev/null"
	: > "${fg}/glab.log"
	fAssert "[df4w8] nor does one with -R on another host" \
		bash -c "cd '${fgGl}' && env -u GITLAB_TOKEN -u GITLAB_HOST -u GITLAB_API_HOST PATH='${fgGlPath}' FAKE_GLAB_LOG='${fg}/glab.log' '${gitsby}' -q -NoFetch --config '${fg}/gl-acct.shcl' raw glab mr list -R gitlab.com/someone/else >/dev/null && grep -qx 'mr list -R gitlab.com/someone/else api= host= token=' '${fg}/glab.log'"
	fAssertOut "[dea19] pr create refuses a branch that already has an open merge request" 'PR #3 is already open' \
		bash -c "cd '${fgGl}' && PATH='${fgGlPath}' FAKE_GLAB_EXISTING=3 '${gitsby}' -q -NoFetch pr create 2>&1 || true"
	## GitLab opens and merges a request from a branch with no history in common with its base, so
	## glab is left to it. Gitea refuses one, so tea's is refused up front, as gh's is.
	local fgUn="${fg}/unrel"
	git init --quiet -b main "${fgUn}/gl"; git init --quiet -b main "${fgUn}/tea"
	git -C "${fgUn}/gl" remote add origin git@ssh.gitlab.example.test:grp/sub/proj.git
	git -C "${fgUn}/tea" remote add origin https://git.example.test/acme/proj.git
	for h in gl tea; do
		( cd "${fgUn}/${h}" || exit 1; echo a > a.txt; git add a.txt; git commit --quiet -m init; git update-ref refs/remotes/origin/main HEAD
			git switch --quiet --orphan glown; echo o > o.txt; git add o.txt; git commit --quiet -m own )
	done
	fAssertOut "[dfjgb] pr create through glab on a branch whose history is its own is left to GitLab"  'PR #3 is already open' \
		bash -c "cd '${fgUn}/gl' && PATH='${fgGlPath}' FAKE_GLAB_EXISTING=3 '${gitsby}' -q -NoFetch pr create 2>&1 || true"
	fAssertOut "[dfjgc] and through tea it refuses up front"  "^gitsby: 'glown' shares no history with 'main', so git\\.example\\.test won't open a pull request for it\\." \
		bash -c "cd '${fgUn}/tea' && PATH='${fgPath}' FAKE_TEA_EXISTING=5 FAKE_TEA_HEAD=glown '${gitsby}' -q -NoFetch pr create 2>&1 || true"
	fAssertOut "[dea1a] pr ok reads glab's 'merged' as not open" 'PR #7 is merged, not open' \
		bash -c "cd '${fgGl}' && PATH='${fgGlPath}' FAKE_GLAB_STATE=merged '${gitsby}' -q -NoFetch pr ok 7 2>&1 || true"
	## glab's JSON is read by hand. The author's own state comes first and must not count, and the
	## branch name keeps its escaped quote and its comma.
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssertOut "[df04p] pr ok reads glab's state past a nested one, in any key order" 'PR #7 is merged, not open' \
		bash -c 'cd "$1" && PATH="$2" FAKE_GLAB_VIEW="$3" "$4" -q -NoFetch pr ok 7 2>&1 || true' _ "${fgGl}" "${fgGlPath}" \
		'{ "author": {"state": "active", "id": 3}, "title": "a \"b\", c", "source_branch": "glfeat", "target_branch": "main", "state": "merged" }' "${gitsby}"
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssertOut "[df04q] and a branch name with an escaped quote and a comma whole" "Branch '-gl\"x,y' starts with a dash" \
		bash -c 'cd "$1" && PATH="$2" FAKE_GLAB_VIEW="$3" "$4" -q -NoFetch pr ok 7 2>&1 || true' _ "${fgGl}" "${fgGlPath}" \
		'{"source_branch":"-gl\"x,y","iid":7,"target_branch":"main","state":"opened"}' "${gitsby}"
	## The base comes from the git host, through each tool's own field for it.
	fAssertOut "[dfnbv] pr ok reads the PR's base through tea" "Branch '-tb' starts with a dash" \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' FAKE_TEA_HEAD=feat FAKE_TEA_BASE=-tb '${gitsby}' -q -NoFetch pr ok 7 2>&1 || true"
	## A fork's main isn't origin's, so it isn't refused as a protected branch. It gets as far as
	## the base this clone has no copy of. tea puts the fork's owner before the branch.
	fAssertOut "[dfq12] pr ok reads a fork's head through tea, and doesn't refuse its main"  "goes into 'tbgone', which this clone has no copy of" \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' FAKE_TEA_HEAD=someone:main FAKE_TEA_BASE=tbgone '${gitsby}' -q -NoFetch pr ok 7 2>&1 || true"
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssertOut "[dfnbw] and through glab, where a merge request with no target_branch can't be read" "Can't read PR #7" \
		bash -c 'cd "$1" && PATH="$2" FAKE_GLAB_VIEW="$3" "$4" -q -NoFetch pr ok 7 2>&1 || true' _ "${fgGl}" "${fgGlPath}" \
		'{"iid":7,"state":"opened","source_branch":"glfeat"}' "${gitsby}"
	## glab gives the project each branch is in. They differ for a fork's merge request.
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssertOut "[dfq13] pr ok reads a fork's merge request through glab, and doesn't refuse its main"  "goes into 'glgone', which this clone has no copy of" \
		bash -c 'cd "$1" && PATH="$2" FAKE_GLAB_VIEW="$3" "$4" -q -NoFetch pr ok 7 2>&1 || true' _ "${fgGl}" "${fgGlPath}" \
		'{"iid":7,"state":"opened","source_branch":"main","target_branch":"glgone","source_project_id":41,"target_project_id":7}' "${gitsby}"
	# shellcheck disable=SC2016  ## the inner shell does the expanding.
	fAssertOut "[dfq14] and refuses origin's own main, from the same project"  "PR #7 proposes 'main', a protected branch" \
		bash -c 'cd "$1" && PATH="$2" FAKE_GLAB_VIEW="$3" "$4" -q -NoFetch pr ok 7 2>&1 || true' _ "${fgGl}" "${fgGlPath}" \
		'{"iid":7,"state":"opened","source_branch":"main","target_branch":"glgone","source_project_id":7,"target_project_id":7}' "${gitsby}"
	## glab's merge takes only GitLab's copy of the branch, so pr ok deletes ours after it, as gh and
	## tea do in theirs. Origin is a GitLab ssh url, carried to a local bare by a stub ssh.
	local fgMr="${fg}/glmerge"
	mkdir -p "${fgMr}/bin"
	git init --quiet --bare -b main "${fgMr}/origin.git"
	fStub "${fgMr}/bin/ssh" <<'SSHEOF'
#!/usr/bin/env bash
[[ "$1" == "-G" ]] && { dest="${!#}"; printf 'user git\nhostname %s\n' "${dest#*@}"; exit 0; }
for arg in "$@"; do
	case "${arg}" in git-upload-pack*|git-receive-pack*) exec "${arg%% *}" "${FAKE_SSH_REPO}" ;; esac
done
exit 255
SSHEOF
	fStub "${fgMr}/bin/glab" <<'GLEOF'
#!/usr/bin/env bash
[[ -n "${FAKE_GLAB_LOG:-}" ]] && echo "$*" >> "${FAKE_GLAB_LOG}"
case "$1 $2" in
"mr view")  echo "{\"iid\":$3,\"state\":\"opened\",\"source_branch\":\"${FAKE_GLAB_HEAD}\",\"target_branch\":\"${FAKE_GLAB_BASE}\"}" ;;
"mr list")  echo "[]" ;;
"mr merge") ## As GitLab does with --remove-source-branch: origin's copy goes into the base, then
            ## origin's copy is deleted and ours stays. FAKE_GLAB_LATE is a commit made on the
            ## branch here while the prompt sat.
            tip="$(git rev-parse "refs/remotes/origin/${FAKE_GLAB_HEAD}")"
            git push --quiet origin "${tip}:refs/heads/${FAKE_GLAB_BASE}" && git push --quiet origin --delete "${FAKE_GLAB_HEAD}"
            [[ -z "${FAKE_GLAB_LATE:-}" ]] || git commit --quiet --allow-empty -m late ;;
esac
exit 0
GLEOF
	local fgMc="${fgMr}/c"
	git clone --quiet "${fgMr}/origin.git" "${fgMc}" 2>/dev/null
	(
		cd "${fgMc}" || exit 1
		echo a > a.txt && git add --all && git commit --quiet -m init && git push --quiet -u origin main
		git checkout --quiet -b dev && git push --quiet -u origin dev
		git checkout --quiet -b glrace dev && echo r > r.txt && git add --all && git commit --quiet -m race && git push --quiet -u origin glrace
		git checkout --quiet -b hotfix/gl main && echo fix > fix.txt && git add --all && git commit --quiet -m fix && git push --quiet -u origin hotfix/gl
		git remote set-url origin git@ssh.gitlab.example.test:grp/proj.git
	)
	local fgMrEnv="PATH='${fgMr}/bin:${fgGlPath}' FAKE_SSH_REPO='${fgMr}/origin.git' FAKE_GLAB_LOG='${fgMr}/glab.log'"
	fAssert "[dfnbx] pr ok through glab of a hotfix opened against dev runs" \
		bash -c "cd '${fgMc}' && ${fgMrEnv} FAKE_GLAB_HEAD=hotfix/gl FAKE_GLAB_BASE=dev '${gitsby}' -q pr ok 7 > '${fgMr}/ok1.log' 2>&1"
	fAssert "[dfnby] and plans the delete of the local branch, which runs as planned"  fPlanRan '^ +git branch -D hotfix/gl'  cat "${fgMr}/ok1.log"
	fAssert "[dfnbz] and ends on dev with the branch gone, and the fix in dev, not main" \
		bash -c "cd '${fgMc}' && [[ \"\$(git branch --show-current)\" == dev ]] && ! git show-ref --verify --quiet refs/heads/hotfix/gl && git cat-file -e origin/dev:fix.txt && ! git cat-file -e origin/main:fix.txt 2>/dev/null"
	fAssert "[dfnc0] a commit made on the branch after the plan keeps it, with a warning" \
		bash -c "cd '${fgMc}' && git checkout --quiet glrace && out=\"\$(${fgMrEnv} FAKE_GLAB_HEAD=glrace FAKE_GLAB_BASE=dev FAKE_GLAB_LATE=1 '${gitsby}' -q pr ok 8 2>&1)\" && grep -qF \"WARNING: 'glrace' has commits PR #8 doesn't; left it alone.\" <<< \"\${out}\" && ! grep -qF '[ git branch -D' <<< \"\${out}\" && [[ \"\$(git log -1 --pretty=%s glrace)\" == late ]]"
	( cd "${fgMc}" || exit 1; git checkout --quiet -b glnew dev && echo n > n.txt && git add --all && git commit --quiet -m new )
	fAssert "[dfnc1] pr create through glab plans --target-branch, on the line the run announces" \
		fPlanRan '^ +glab mr create --target-branch dev --title "New"' bash -c "cd '${fgMc}' && ${fgMrEnv} '${gitsby}' -q pr create New"
	fAssert "[dfnc2] and glab gets that base" \
		bash -c "grep -q '^mr create --target-branch dev --source-branch glnew --title New ' '${fgMr}/glab.log'"
	fAssertOut "[ddk66] --any-identity hands tea nothing"  '^url= token=$' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' FAKE_TEA_ENV=1 '${gitsby}' -q -NoFetch --any-identity --config '${fg}/tea-acct.shcl' raw tea whoami"
	: > "${fg}/rawdeb.log"
	fAssert "[ddk67] raw tea runs Debian's tea-cli when that is the one installed" \
		bash -c "cd '${fgRepo}' && PATH='${fgDeb}' FAKE_TEA_LOG='${fg}/rawdeb.log' '${gitsby}' -q -NoFetch --config '${fg}/tea-acct.shcl' raw tea whoami && grep -qx whoami '${fg}/rawdeb.log'"
	fAssertOut "[ddk68] raw tig gets the account through git"  'password=\$\{GITSBY_HOST_TOKEN\}' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/tea-acct.shcl' raw tig"
	## gh reads GH_ENTERPRISE_TOKEN for an Enterprise host and never GH_TOKEN, so on a host GH_HOST
	## names the token goes there, and git's helper reads it from the same place.
	mkdir -p "${fg}/ghebin"
	fStub "${fg}/ghebin/gh" <<'GHEOF'
#!/usr/bin/env bash
case "$1 $2" in
"auth token") echo "gh=${GH_TOKEN:-} ghe=${GH_ENTERPRISE_TOKEN:-}" ;;
"api user")   echo giteauser ;;
esac
exit 0
GHEOF
	fAssertOut "[dfgvn] raw gh on an Enterprise host gets the token where gh reads it"  '^gh= ghe=tok_ghonly$' \
		bash -c "cd '${fgRepo}' && PATH='${fg}/ghebin:${fgPath}' GH_HOST=git.example.test '${gitsby}' -q -NoFetch --config '${fg}/tea-acct.shcl' raw gh auth token"
	fAssertOut "[dfgvp] and git's helper answers with it there"  '^password=tok_ghonly$' \
		bash -c "cd '${fgRepo}' && printf 'protocol=https\nhost=git.example.test\n\n' | PATH='${fg}/ghebin:${fgPath}' GH_HOST=git.example.test '${gitsby}' -q -NoFetch --config '${fg}/tea-acct.shcl' raw git credential fill"
	## Every path that hands out a token, pointed first at a host the token isn't for, then at the
	## one it is. This class was fixed one site at a time 4 times (2026111016332442, 2026111016332429,
	## 2026111016332206, then 2026111910223247 and 2026111910223233), so a new path goes in these
	## lists. A Gitea account nested in a github.com one's folder, an Enterprise one and a GitLab one,
	## each with its own token file. raw tea keeps its token on GITEA_INSTANCE_URL, and tig and
	## lazygit go through git's helper. Since 2026112017135196 the run holds one grant, and each host
	## CLI gets its variable in its own environment, so the walk has a case for each gh or glab
	## child git starts: the helpers 'gh auth setup-git' and glab write, for hosts the run isn't
	## about, asked by raw git and by gitsby's own git through core.fsmonitor. gh's store holds
	## walkstore on the Enterprise host alone, and answers for GH_HOST's host when none is named.
	local tw="${fg}/tokwalk"
	mkdir -p "${tw}/home" "${tw}/bin" "${tw}/ghcfg"
	## The fakes' helpers answer any host as gh 2.96 and glab 1.53 do: gh with GH_TOKEN for github.com and GH_ENTERPRISE_TOKEN for any other host, glab with GITLAB_TOKEN for every host. Each 'repo clone' starts a git that asks for TW_ASK's host, gh's with its own helper for the clone's host passed with -c, as gh does, and glab's and tea's with none (2026120313535843).
	fStub "${tw}/bin/gh" <<'GHEOF'
#!/usr/bin/env bash
if [[ " $* " == *" --user "* ]]; then
	h="${GH_HOST:-github.com}"
	[[ " $* " =~ \ --hostname\ ([^ ]+) ]] && h="${BASH_REMATCH[1]}"
	[[ "${h}" == ghe.walk.test ]] && echo tok_walk_ghestore
	exit 0
fi
line="$* gh=${GH_TOKEN:-} ghe=${GH_ENTERPRISE_TOKEN:-}"
[[ -n "${TW_LOG:-}" ]] && echo "${line}" >> "${TW_LOG}"
if [[ "$1 $2 $3" == "auth git-credential get" ]]; then
	h=; while IFS= read -r l && [[ -n "${l}" ]]; do [[ "${l}" == host=* ]] && h="${l#host=}"; done
	if [[ "${h}" == github.com ]]; then t="${GH_TOKEN:-}"; else t="${GH_ENTERPRISE_TOKEN:-}"; fi
	[[ -n "${t}" ]] && printf 'username=x-access-token\npassword=%s\n' "${t}"
	exit 0
fi
if [[ "$1 $2" == "repo clone" ]]; then
	h="${GH_HOST:-github.com}"
	printf 'protocol=https\nhost=%s\n\n' "${TW_ASK}" | git -c "credential.https://${h}.helper=" -c "credential.https://${h}.helper=!gh auth git-credential" credential fill
	exit 0
fi
echo "${line}"
GHEOF
	fStub "${tw}/bin/glab" <<'GLEOF'
#!/usr/bin/env bash
line="$* gl=${GITLAB_TOKEN:-}"
[[ -n "${TW_LOG:-}" ]] && echo "${line}" >> "${TW_LOG}"
if [[ "$1 $2 $3" == "auth git-credential get" ]]; then
	[[ -n "${GITLAB_TOKEN:-}" ]] && printf 'username=oauth2\npassword=%s\n' "${GITLAB_TOKEN}"
	exit 0
fi
if [[ "$1 $2" == "repo clone" ]]; then
	printf 'protocol=https\nhost=%s\n\n' "${TW_ASK}" | git credential fill
	exit 0
fi
echo "${line}"
GLEOF
	fStub "${tw}/bin/tea" <<'TEAEOF'
#!/usr/bin/env bash
[[ "$1" == --version ]] && { echo 'Version: 0.11.0'; exit 0; }
if [[ "$1" == clone ]]; then
	printf 'protocol=https\nhost=%s\n\n' "${TW_ASK}" | git credential fill
	exit 0
fi
echo "$* tea=${GITEA_TOKEN:-} gh=${GH_TOKEN:-} ghe=${GH_ENTERPRISE_TOKEN:-}"
TEAEOF
	## A git alias's or hook's command, run by an outer gitsby: a gitsby run in TW_NEST asks git for TW_ASK's host.
	fStub "${tw}/bin/twnest" <<'NESTEOF'
#!/usr/bin/env bash
cd "${TW_NEST}" || exit 1
printf 'protocol=https\nhost=%s\n\n' "${TW_ASK}" | "${TW_GITSBY}" -q -NoFetch --config "${TW_CFG}" raw git credential fill
NESTEOF
	## git runs it for any command that reads the index, and it asks git for another host's
	## credentials. Only the helper's lines are read, since gitsby's own gh and glab calls get the token.
	fStub "${tw}/bin/twfsmon" <<'FSEOF'
#!/usr/bin/env bash
printf 'protocol=https\nhost=%s\n\n' "${TW_ASK}" | git credential fill >/dev/null 2>&1
exit 1
FSEOF
	local twItem
	for twItem in gh/proj gh/gt/proj ghe/proj gl/proj bad/proj loose/gh loose/gt; do git init --quiet "${tw}/trees/${twItem}"; done
	git -C "${tw}/trees/gh/proj" remote add origin https://github.com/acme/proj.git
	git -C "${tw}/trees/gh/gt/proj" remote add origin https://gitea.walk.test/acme/proj.git
	git -C "${tw}/trees/loose/gh" remote add origin https://github.com/acme/proj.git
	git -C "${tw}/trees/loose/gt" remote add origin https://gitea.walk.test/acme/proj.git
	git -C "${tw}/trees/ghe/proj" remote add origin https://ghe.walk.test/acme/proj.git
	git -C "${tw}/trees/gl/proj" remote add origin https://gitlab.walk.test/acme/proj.git
	git -C "${tw}/trees/bad/proj" remote add origin https://github.com/acme/proj.git
	git init --quiet -b main "${tw}/trees/gl/feat"; git -C "${tw}/trees/gl/feat" remote add origin https://gitlab.walk.test/acme/proj.git
	( cd "${tw}/trees/gl/feat" || exit 1; echo a > a.txt; git add a.txt; git commit --quiet -m init; git update-ref refs/remotes/origin/main HEAD
		git switch --quiet -c glwalk; echo b > b.txt; git add b.txt; git commit --quiet -m b )
	for twItem in gh gt ghe gl bad hand; do printf 'tok_walk_%s\n' "${twItem}" > "${tw}/home/${twItem}.tok"; chmod 600 "${tw}/home/${twItem}.tok"; done
	: > "${tw}/home/.gitconfig"
	printf 'account: wgh\n\tpath: %s\n\tghaccount: walkstore\n\ttokenfile: %s\n\naccount: wgt\n\tpath: %s\n\thost: gitea.walk.test\n\tuser: gtuser\n\ttokenfile: %s\n\naccount: wghe\n\tpath: %s\n\thost: ghe.walk.test\n\ttokenfile: %s\n\naccount: wgl\n\tpath: %s\n\thost: gitlab.walk.test\n\ttokenfile: %s\n\naccount: wbad\n\tpath: %s\n\thost: https://gitea.walk.test\n\tuser: gtuser\n\ttokenfile: %s\n' \
		"$(fWinPath "${tw}/trees/gh")" "$(fWinPath "${tw}/home/gh.tok")" "$(fWinPath "${tw}/trees/gh/gt")" "$(fWinPath "${tw}/home/gt.tok")" \
		"$(fWinPath "${tw}/trees/ghe")" "$(fWinPath "${tw}/home/ghe.tok")" "$(fWinPath "${tw}/trees/gl")" "$(fWinPath "${tw}/home/gl.tok")" \
		"$(fWinPath "${tw}/trees/bad")" "$(fWinPath "${tw}/home/bad.tok")" > "${tw}/walk.shcl"
	local twEnv="${acNoDiscovery} HOME='${tw}/home' GIT_CONFIG_GLOBAL='${tw}/home/.gitconfig' GH_CONFIG_DIR='${tw}/ghcfg' PATH='${tw}/bin:${fgPath}' GIT_TERMINAL_PROMPT=0 TW_LOG='${tw}/gh.log'"
	local twG="env ${twEnv} '${gitsby}' -q -NoFetch --config '${tw}/walk.shcl'"
	local twGhe="GH_HOST=ghe.walk.test"
	local twFsmon; twFsmon="GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.fsmonitor GIT_CONFIG_VALUE_0='$(fWinPath "${tw}/bin/twfsmon")'"
	bash -c "cd '${tw}/trees/gh/proj' && ${twG} account apply" >/dev/null 2>&1
	git config --file "${tw}/home/.gitconfig" credential.https://ghe2.walk.test.helper '!gh auth git-credential'
	git config --file "${tw}/home/.gitconfig" credential.https://gitlab2.walk.test.helper '!glab auth git-credential'
	local twNest; twNest="TW_GITSBY='${gitsby}' TW_CFG='$(fWinPath "${tw}/walk.shcl")'"
	## A gitsby.ghTokenFile set by hand, outside the fragments, is the one the fallback reads, and
	## only for a run naming a GitHub login. With no gitsby.host beside it it's GitHub's, and with
	## one it isn't. The repos are in no account's folder, so no fragment helper answers
	## (2026112017135672).
	local twHandFile
	for twHandFile in hand handgt; do
		git config --file "${tw}/home/${twHandFile}.gitconfig" include.path .gitconfig
		git config --file "${tw}/home/${twHandFile}.gitconfig" gitsby.ghTokenFile "$(fWinPath "${tw}/home/hand.tok")"
	done
	git config --file "${tw}/home/handgt.gitconfig" gitsby.host gitea.walk.test
	local twHand="GITSBY_ACCOUNT=walklogin env ${twEnv} GIT_CONFIG_GLOBAL='${tw}/home/hand.gitconfig' '${gitsby}' -q -NoFetch --config '${tw}/walk.shcl'"
	local twHandGt="GITSBY_ACCOUNT=walklogin env ${twEnv} GIT_CONFIG_GLOBAL='${tw}/home/handgt.gitconfig' '${gitsby}' -q -NoFetch --config '${tw}/walk.shcl'"
	local -a twWhat=(
		"plain git asked for github.com in the nested Gitea account's folder"
		"raw git, the same"
		"raw git there, with GITSBY_ACCOUNT naming a GitHub login"
		"raw gh auth token for another host, on Enterprise"
		"raw gh -R a repo on another host, on Enterprise"
		"raw gh with GH_REPO on another host, on Enterprise"
		"pr with GH_REPO on another host, on Enterprise"
		"raw gh auth token for a ghe.com tenant, on github.com"
		"raw gh with GH_HOST on a ghe.com tenant, in a github.com repo"
		"raw glab api for another host"
		"raw git asked for a second Enterprise host gh's own helper serves, on Enterprise"
		"gitsby's own git asking for that host through gh's helper, on Enterprise"
		"pr create's own git asking for another GitLab host through glab's helper"
		"raw gh api with a URL whose ?@ names the account's host, on Enterprise"
		"raw gh api with a URL whose #@ names the account's host, on Enterprise"
		"raw glab api with a URL whose ?@ names the account's host"
		"raw git asked for github.com by an account whose host was ignored"
		"plain git, the same"
		"raw gh there"
		"raw tea in a github.com account's folder, with GITEA_INSTANCE_URL set"
		"raw git asked for a Gitea host by a run naming a GitHub login, with gitsby.ghTokenFile set by hand"
		"raw git asked for github.com by the same, with gitsby.host naming the Gitea host beside it"
		"raw gh with that gitsby.host"
		"a git raw gh repo clone starts, asking for a second Enterprise host through gh's helper, on Enterprise"
		"a git raw glab repo clone starts, asking for another GitLab host through glab's helper"
		"a git raw tea clone starts, asking for another GitLab host"
		"raw git in the nested Gitea folder, started by a raw git in the outer github.com folder, asked for github.com"
	)
	local -a twWhere=( gh/gt/proj gh/gt/proj gh/gt/proj ghe/proj ghe/proj ghe/proj ghe/proj gh/proj gh/proj gl/proj
		ghe/proj ghe/proj gl/feat ghe/proj ghe/proj gl/proj bad/proj bad/proj bad/proj gh/proj loose/gt loose/gh loose/gh
		ghe/proj gl/proj gh/gt/proj gh/proj )
	local -a twRun=(
		"printf 'protocol=https\nhost=github.com\n\n' | env ${twEnv} git credential fill"
		"printf 'protocol=https\nhost=github.com\n\n' | ${twG} raw git credential fill"
		"printf 'protocol=https\nhost=github.com\n\n' | GITSBY_ACCOUNT=walklogin ${twG} raw git credential fill"
		"${twGhe} ${twG} raw gh auth token --hostname evil.walk.test"
		"${twGhe} ${twG} raw gh pr list -R evil.walk.test/acme/proj"
		"${twGhe} GH_REPO=evil.walk.test/acme/proj ${twG} raw gh pr list"
		": > '${tw}/gh.log'; ${twGhe} GH_REPO=evil.walk.test/acme/proj ${twG} pr; cat '${tw}/gh.log'"
		"${twG} raw gh auth token --hostname acme.ghe.com"
		"GH_HOST=acme.ghe.com ${twG} raw gh api user"
		"${twG} raw glab api --hostname gitlab.com user"
		": > '${tw}/gh.log'; printf 'protocol=https\nhost=ghe2.walk.test\n\n' | ${twGhe} ${twG} raw git credential fill; cat '${tw}/gh.log'"
		": > '${tw}/gh.log'; ${twGhe} ${twFsmon} TW_ASK=ghe2.walk.test ${twG} status >/dev/null; grep '^auth git-credential' '${tw}/gh.log' || echo tok_walk_helper_never_asked"
		": > '${tw}/gh.log'; ${twFsmon} TW_ASK=gitlab2.walk.test ${twG} pr create T </dev/null >/dev/null; grep '^auth git-credential' '${tw}/gh.log' || echo tok_walk_helper_never_asked"
		"${twGhe} ${twG} raw gh api 'http://127.0.0.1:9?@ghe.walk.test/x'"
		"${twGhe} ${twG} raw gh api 'http://127.0.0.1:9#@ghe.walk.test/x'"
		"${twG} raw glab api 'http://127.0.0.1:9?@gitlab.walk.test/x'"
		"printf 'protocol=https\nhost=github.com\n\n' | ${twG} raw git credential fill"
		"printf 'protocol=https\nhost=github.com\n\n' | env ${twEnv} git credential fill"
		"${twG} raw gh auth token"
		"GITEA_INSTANCE_URL=https://gitea.walk.test ${twG} raw tea whoami"
		"printf 'protocol=https\nhost=gitea.walk.test\n\n' | ${twHand} raw git credential fill"
		"printf 'protocol=https\nhost=github.com\n\n' | ${twHandGt} raw git credential fill"
		"${twHandGt} raw gh auth token"
		"${twGhe} TW_ASK=ghe2.walk.test ${twG} raw gh repo clone acme/proj"
		"TW_ASK=gitlab2.walk.test ${twG} raw glab repo clone acme/proj"
		"TW_ASK=gitlab2.walk.test ${twG} raw tea clone acme/proj"
		"${twNest} TW_NEST='${tw}/trees/gh/gt/proj' TW_ASK=github.com ${twG} raw git -c alias.nest='!twnest' nest"
	)
	for twItem in "${!twRun[@]}"; do
		fAssertNotOut "[dfh5s] no token for a host it isn't for: ${twWhat[twItem]}"  'tok_walk_' \
			bash -c "cd '${tw}/trees/${twWhere[twItem]}' && ${twRun[twItem]}"
	done
	twWhat=(
		"plain git asked for the Gitea host in its folder"
		"plain git asked for github.com in the outer folder"
		"raw git asked for the Gitea host in its folder"
		"raw gh auth token on Enterprise"
		"raw gh -R a repo on the Enterprise host"
		"pr on Enterprise"
		"raw gh auth token for github.com"
		"raw glab api"
		"pr's glab on GitLab"
		"raw tea in the Gitea folder"
		"raw git asked for github.com by a run naming a GitHub login, with gitsby.ghTokenFile set by hand"
		"a git raw gh repo clone starts, asking for the Enterprise host through gh's own helper"
		"a git raw glab repo clone starts, asking for the account's GitLab host through gitsby's helper"
		"a git raw tea clone starts, asking for the account's Gitea host through gitsby's helper"
		"raw git in the nested Gitea folder, started by a raw git in the outer github.com folder, asked for the Gitea host"
	)
	twWhere=( gh/gt/proj gh/proj gh/gt/proj ghe/proj ghe/proj ghe/proj gh/proj gl/proj gl/proj gh/gt/proj loose/gh ghe/proj gl/proj gh/gt/proj gh/proj )
	local -a twWant=( gt gh gt ghe ghe ghe gh gl gl gt hand ghe gl gt gt )
	twRun=(
		"printf 'protocol=https\nhost=gitea.walk.test\n\n' | env ${twEnv} git credential fill"
		"printf 'protocol=https\nhost=github.com\n\n' | env ${twEnv} git credential fill"
		"printf 'protocol=https\nhost=gitea.walk.test\n\n' | ${twG} raw git credential fill"
		"${twGhe} ${twG} raw gh auth token"
		"${twGhe} ${twG} raw gh pr list -R ghe.walk.test/acme/proj"
		": > '${tw}/gh.log'; ${twGhe} ${twG} pr; cat '${tw}/gh.log'"
		"${twG} raw gh auth token --hostname github.com"
		"${twG} raw glab api user"
		": > '${tw}/gh.log'; ${twG} pr; cat '${tw}/gh.log'"
		"${twG} raw tea whoami"
		"printf 'protocol=https\nhost=github.com\n\n' | ${twHand} raw git credential fill"
		"${twGhe} TW_ASK=ghe.walk.test ${twG} raw gh repo clone acme/proj"
		"TW_ASK=gitlab.walk.test ${twG} raw glab repo clone acme/proj"
		"TW_ASK=gitea.walk.test ${twG} raw tea clone acme/proj"
		"${twNest} TW_NEST='${tw}/trees/gh/gt/proj' TW_ASK=gitea.walk.test ${twG} raw git -c alias.nest='!twnest' nest"
	)
	for twItem in "${!twRun[@]}"; do
		fAssertOut "[dfh5t] and the token still goes to its own host: ${twWhat[twItem]}"  "tok_walk_${twWant[twItem]}" \
			bash -c "cd '${tw}/trees/${twWhere[twItem]}' && ${twRun[twItem]}"
	done
	## gh answers 'auth token --user' for GH_HOST's host when none is named, so a github.com account
	## took the token gh holds for its login on Enterprise.
	twWhat=( "raw git" "plain git" )
	twRun=(
		"printf 'protocol=https\nhost=github.com\n\n' | ${twGhe} ${twG} raw git credential fill"
		"printf 'protocol=https\nhost=github.com\n\n' | env ${twGhe} ${twEnv} git credential fill"
	)
	for twItem in "${!twRun[@]}"; do
		fAssertNotOut "[dfjxg] gh's store is asked for the account's own host: ${twWhat[twItem]}"  'tok_walk_ghestore' \
			bash -c "cd '${tw}/trees/gh/proj' && ${twRun[twItem]}"
	done
	## raw gh pointed at another host gets no token, and says so, as raw glab does in [df4w7].
	fAssertOut    "[dfngg] raw gh pointed at another host says it isn't acting as the account"  'not acting as the account: gh is pointed at evil\.walk\.test, and the account.s token is for ghe\.walk\.test' \
		bash -c "cd '${tw}/trees/ghe/proj' && ${twGhe} env ${twEnv} '${gitsby}' -NoFetch --config '${tw}/walk.shcl' raw gh auth token --hostname evil.walk.test 2>&1 >/dev/null"
	fAssertNotOut "[dfngh] and pointed at its own host it doesn't"  'not acting as the account' \
		bash -c "cd '${tw}/trees/ghe/proj' && ${twGhe} env ${twEnv} '${gitsby}' -NoFetch --config '${tw}/walk.shcl' raw gh auth token 2>&1 >/dev/null"
	## A Gitea account has no GitHub login, and the line used to read only that one.
	fAssertOut "[ddk69] raw names the Gitea account it acts as"  'acting as giteauser' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' FAKE_TEA_VERSION=0.11.0 '${gitsby}' -NoFetch --config '${fg}/tea-acct.shcl' raw tea whoami 2>&1"
	## A tea older than 0.11 ignores the token and uses the first login it has for the host. Only
	## that login being somebody else is worth a word, and -q, with nobody to read it, refuses.
	fAssertOut "[ddk6a] an older tea acting as somebody else is warned about"  "WARNING: tea acts as 'someoneelse'" \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' FAKE_TEA_USER=someoneelse '${gitsby}' -NoFetch --config '${fg}/tea-acct.shcl' raw tea whoami 2>&1"
	fAssertNotOut "[ddk6f] and the line under it doesn't claim the account"  'acting as' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' FAKE_TEA_USER=someoneelse '${gitsby}' -NoFetch --config '${fg}/tea-acct.shcl' raw tea whoami 2>&1"
	fAssertNotOut "[ddk6b] a tea new enough for the token is not"  'WARNING' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' FAKE_TEA_USER=someoneelse FAKE_TEA_VERSION=0.11.0 '${gitsby}' -NoFetch --config '${fg}/tea-acct.shcl' raw tea whoami 2>&1"
	: > "${fg}/refused.log"
	fAssert "[ddk6c] and -q refuses the older one, before tea runs" \
		bash -c "cd '${fgRepo}' && ! PATH='${fgPath}' FAKE_TEA_USER=someoneelse FAKE_TEA_LOG='${fg}/refused.log' '${gitsby}' -q -NoFetch --config '${fg}/tea-acct.shcl' raw tea whoami 2>/dev/null && ! grep -q '^whoami' '${fg}/refused.log'"
	fAssertOut "[ddk6d] saying which login it would have used"  "its own login for git\.example\.test, not as 'giteauser'" \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' FAKE_TEA_USER=someoneelse '${gitsby}' -q -NoFetch --config '${fg}/tea-acct.shcl' raw tea whoami 2>&1"
	fAssertOut "[df047] with the reason and the fix as notes under it"  "^  Fix:  Update tea, or run it anyway with --any-identity\.$" \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' FAKE_TEA_USER=someoneelse '${gitsby}' -q -NoFetch --config '${fg}/tea-acct.shcl' raw tea whoami 2>&1"

	## An account with no host is taken to be github.com, and must say so apart from a typed host.
	## It also names no GitHub login, as a Gitea one wouldn't.
	cat > "${fg}/nohost.shcl" <<-EOF
		account.work.path = $(fWinPath "${fgRepo}")
		account.work.user = giteauser
	EOF
	fAssertOut "[dbh6m] an unstated host is reported as unstated, not as one the account set"  "doesn't say which git host it is for" \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/nohost.shcl' identity 2>&1 | sed 's/^ *: *//' | tr '\\n' ' ' | tr -s ' '"
	## Knowing the fix and printing it as homework is a worse answer than doing it. The advice used
	## to spell out a config line to add by hand - and before that, one the parser doesn't even take,
	## so following it exactly left the account no more applied than before. It names the command
	## that makes the edit now, which cannot be mistyped and cannot name a key nothing reads.
	fAssertOut "[dbhfv] and names the command that fixes it"  "gitsby account set work host git\.example\.test" \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/nohost.shcl' identity 2>&1"
	## Advice to edit a file that never says WHICH file is not advice. The path is on its own line
	## because it is the one thing here long enough to wreck the wrapping.
	fAssertOut "[dbhbs] and names the file to make that edit in"  '^File: .*nohost\.shcl$' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/nohost.shcl' identity 2>&1 | sed 's/^ *: *//'"
	## Anchored on the Account line: 'giteauser' is also what the tea stub answers, so an unanchored
	## match is satisfied by the Git host line and passes whether the Account line names anybody or not.
	fAssertOut "[dbh6n] and names the account's own login, not the GitHub field it hasn't got"  '^Account .*giteauser' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/nohost.shcl' identity 2>&1"

	## The ssh key and the commit identity are applied outside the credential decision, so a flat
	## "not applied" contradicted the SSH and Author lines printed directly under it - the reader is
	## looking at a key and an author this very account put there. Say which half went in.
	cat > "${fg}/nohost-id.shcl" <<-EOF
		account.work.path  = $(fWinPath "${fgRepo}")
		account.work.user  = giteauser
		account.work.name  = Gitea User
		account.work.email = giteauser@example.test
	EOF
	fAssertOut "[dbhbt] an account whose token did not apply still says what did"  'commit identity still applied' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/nohost-id.shcl' identity 2>&1 | sed 's/^ *: *//' | tr '\\n' ' ' | tr -s ' '"
	## Which half, though - it named "the SSH and Author lines" whichever half applied, so an account
	## that only set a commit identity sent the reader looking for an SSH line that is not printed
	## anywhere on screen. That reads as a second thing gone wrong.
	fAssertOut "[dbhfw] and names only the lines that are actually printed"  'that is where the Author line below comes from' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/nohost-id.shcl' identity 2>&1 | sed 's/^ *: *//' | tr '\\n' ' ' | tr -s ' '"
	fAssertNotOut "[dbhfx] not an SSH line it never printed"  'SSH and Author lines' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/nohost-id.shcl' identity 2>&1 | sed 's/^ *: *//' | tr '\\n' ' ' | tr -s ' '"
	## GIT_AUTHOR_NAME/EMAIL are exported at the top of this file for hermeticity and outrank every
	## config, so the Author line cannot show an account's identity while they are set.
	fAssertOut "[dbhbv] and the Author line under it is that account's"  '^Author .*giteauser@example\.test' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' env -u GIT_AUTHOR_NAME -u GIT_AUTHOR_EMAIL '${gitsby}' -q -NoFetch --config '${fg}/nohost-id.shcl' identity 2>&1"

	## A declared Gitea account with no token applies nothing, and said NOTHING about it. The "no
	## token" case was keyed on 'ghAccount' - a field a Gitea account has no reason to set - so
	## exactly the accounts the host key was added for fell through it in silence, which reads as
	## applied. Nor is gh what acts instead on a host gh does not serve.
	cat > "${fg}/notoken.shcl" <<-EOF
		account.work.path = $(fWinPath "${fgRepo}")
		account.work.host = git.example.test
		account.work.user = giteauser
	EOF
	fAssertOut "[dbh6p] a Gitea account with no token says it was not applied"  'no access token used for git\.example\.test' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/notoken.shcl' identity 2>&1"
	fAssertOut "[dbh6q] and names what authenticates instead"  'Git authenticates however it already would' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/notoken.shcl' identity 2>&1 | sed 's/^ *: *//' | tr '\\n' ' ' | tr -s ' '"
	fAssertNotOut "[dbh6r] rather than gh, which does not serve this host"  'gh goes on acting as' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/notoken.shcl' identity 2>&1 | sed 's/^ *: *//' | tr '\\n' ' ' | tr -s ' '"

	## 'account set': knowing the fix and printing it as homework is the worse half of an answer.
	## The whole round trip, because either half alone proves nothing - the command has to write a
	## line the loader then reads back, and the diagnostic has to stop once it has.
	cp "${fg}/nohost.shcl" "${fg}/fixme.shcl"
	## The fixture was typed in the old flat layout. The reads above converted it, so the edit goes
	## into the current one, and the rest has to have come through.
	fAssertOut "[dbhfy] 'account set' says which file it will edit, and how"  'add: +account\[work\]\.host: git\.example\.test' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/fixme.shcl' account set work host git.example.test 2>&1"
	fAssertOut "[dbhfz] and the file now has that key, in the block"  '^	host: git\.example\.test$' \
		cat "${fg}/fixme.shcl"
	fAssertOut "[dbsrt] and the rest came through the change of layout"  '^	user: giteauser$' \
		cat "${fg}/fixme.shcl"
	fAssertOut "[dbsrv] and the footer names the format"  'This config file format is SHCL' \
		cat "${fg}/fixme.shcl"
	## The point of the whole exercise: run what the Fix line said and that complaint is gone. Only
	## that one - this account still has no token, which is a different sentence about a different
	## thing, and asserting no complaint at all would be asserting the wrong fix worked.
	fAssertNotOut "[dbhg0] and the account stops being read as a github.com one"  "which git host it is for" \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/fixme.shcl' identity 2>&1"
	## Now in the current layout, an edit names the line it changes and both versions of the key.
	fAssertOut "[dbsrw] a second edit names the line and what was there"  'was: +host: git\.example\.test' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/fixme.shcl' account set work host git.example.org 2>&1"
	## A file written under SHCL 2.x is kept under a dated name, and replaced by one converted for 3.x.
	mkdir -p "${fg}/old2x"
	printf 'account: work\n\tname: C:\\\\new\n\n#\n# This config file format is SHCL.\n# "Simple Hierarchical Config Language"\n#\n' > "${fg}/old2x/config.shcl"
	fAssertOut "[ddf05] a SHCL 2.x accounts file is converted, and the old one kept"  'Converted .* from the SHCL 2\.x format' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/old2x/config.shcl' identity 2>&1"
	fAssertOut "[ddf06] and the old one sits beside it under a dated name"  '^config_backup_[0-9]{8}-[0-9]{6}_format-v2\.shcl$' \
		ls "${fg}/old2x"
	fAssertOut "[ddf07] and the new one names the format"  '^##    Format   3' \
		cat "${fg}/old2x/config.shcl"
	## A Format 3 file from the module before v3.0.0-beta1, which wrote a backslash in double quotes
	## as \\. Its content says nothing: only its time, from before the move, tells it from a v3 file.
	mkdir -p "${fg}/oldpin" "${fg}/newpin"
	printf 'account: work\n\tname: "O%sBrien \\\\ x"\n##\n##    Format   3\n##\n' "'" > "${fg}/oldpin/config.shcl"
	cp "${fg}/oldpin/config.shcl" "${fg}/newpin/config.shcl"
	touch -t 202611011200.00 "${fg}/oldpin/config.shcl"
	fAssertOut "[df08w] a Format 3 accounts file last written before the move to v3.0.0-beta1 has its escapes re-spelled"  'Converted the accounts file from the earlier SHCL 3 spelling.* 1 line\(s\) were re-spelled' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/oldpin/config.shcl' identity 2>&1"
	fAssertOut "[df08x] so the value reads as that module read it, and the old file sits beside it"  "^	name: \"O'Brien \\\\ x\"\$" \
		bash -c "set -- '${fg}/oldpin'/config_backup_*_format-v3old.shcl; [[ \$# == 1 && -f \"\$1\" ]] && cat '${fg}/oldpin/config.shcl'"
	fAssertNotOut "[df08y] and the same text written since the move is read as it is"  'Converted' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/newpin/config.shcl' identity 2>&1; ls '${fg}/newpin'"
	## A file stamped with a newer format than this build's is read by this build's rules and said
	## so, and an edit refuses before its plan, since the module would refuse the save after it.
	mkdir -p "${fg}/newer"
	printf 'account: work\n\tname: Ada\n##\n##    Format   4\n##\n' > "${fg}/newer/config.shcl"
	touch -t 202611011200.00 "${fg}/newer/config.shcl"
	fAssertOut "[dfg47] a file stamped with a newer SHCL format is read, and the run says so"  '^ok$' \
		bash -c "cd '${fgRepo}' && out=\$(PATH='${fgPath}' '${gitsby}' -NoFetch --config '${fg}/newer/config.shcl' account list 2>&1); [[ \$out == *'is in SHCL format 4, newer than this build reads'* && \$out == *'commits .: Ada'* ]] && echo ok"
	fAssertOut "[dfg48] and account set refuses before its plan, exit 1, file as it was"  '^ok$' \
		bash -c "cd '${fgRepo}' && out=\$(PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/newer/config.shcl' account set work name B 2>&1); rc=\$?; [[ \$rc == 1 && \$out == *'newer SHCL format than this build writes'* && \$out != *'Going to do'* ]] && grep -qx '	name: Ada' '${fg}/newer/config.shcl' && [[ \$(ls '${fg}/newer') == config.shcl ]] && echo ok"
	## The earlier module's window has a start too: a file from a read-only store, with time 1, isn't
	## its file, so the escapes read as text and nothing tries to convert it on every run.
	mkdir -p "${fg}/nixpin"
	cp "${fg}/newpin/config.shcl" "${fg}/nixpin/config.shcl"
	TZ=UTC touch -t 197001010000.01 "${fg}/nixpin/config.shcl"
	chmod 0555 "${fg}/nixpin"
	fAssertNotOut "[dfg4c] a Format 3 file older than the earlier module is read as it is, with no notice"  'Converted|converted|O.Brien \\ x' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -NoFetch --config '${fg}/nixpin/config.shcl' account list 2>&1 | grep -v '^Config file'; ls '${fg}/nixpin' | grep -vx config.shcl"
	chmod 0755 "${fg}/nixpin"
	## BSD touch has no '@epoch' form, which stopped this suite on macOS and FreeBSD. Use -t, with TZ=UTC for an epoch.
	fAssert "[dfgvd] no touch in this suite takes an '@epoch' date, which BSD touch refuses" \
		bash -c "! grep -nE 'touch -d .?@' '${root}/cicd/test.bash'"
	## A hand-typed 2.x value where a quote opened a run, so the '#' after it was text. The module
	## alone ends the value there; the converted file has to read what 2.x read.
	mkdir -p "${fg}/old2xrun"
	printf 'account: work\n\tname: O"Brien#2\n\tpathcontains: dev/c"#/proj\n\n#\n# This config file format is SHCL.\n# "Simple Hierarchical Config Language"\n#\n' > "${fg}/old2xrun/config.shcl"
	fAssertOut "[dfg4g] a 2.x value with a quote before a '#' reads whole after the conversion"  '^ok$' \
		bash -c "cd '${fgRepo}' && out=\$(PATH='${fgPath}' '${gitsby}' -NoFetch --config '${fg}/old2xrun/config.shcl' account list 2>&1); [[ \$out == *'Converted the accounts file from the SHCL 2.x format'* && \$out == *'O\"Brien#2 <'* ]] && grep -qxF \"	pathcontains: 'dev/c\\\"#/proj'\" '${fg}/old2xrun/config.shcl' && echo ok"
	## A value no quote can keep leaves the file as it is, and the run reads it the new way. The
	## notice says that once, with no Why line saying the opposite.
	mkdir -p "${fg}/old2xbad"
	printf 'account: work\n\tname: it'"'"'s a"b#c\n\n#\n# This config file format is SHCL.\n# "Simple Hierarchical Config Language"\n#\n' > "${fg}/old2xbad/config.shcl"
	fAssertOut "[dfhjm] a 2.x file that can't be converted says once how this run read it"  '^ok$' \
		bash -c "cd '${fgRepo}' && out=\$(PATH='${fgPath}' '${gitsby}' -NoFetch --config '${fg}/old2xbad/config.shcl' account list 2>&1); [[ \$out == *'This run read it in the new format.'* && \$out != *'in that format'* && \$out != *'new way'* && \$out == *'commits .: it'\"'\"'s a\"b <'* ]] && echo ok"
	## 2.x read a byte that isn't UTF-8 as U+FFFD, and v3 keeps the byte, so the converted file has
	## to hold U+FFFD where 2.x read it.
	mkdir -p "${fg}/old2xbyte"
	printf 'account: work\n\tname: \x87\n\n#\n# This config file format is SHCL.\n# "Simple Hierarchical Config Language"\n#\n' > "${fg}/old2xbyte/config.shcl"
	fAssertOut "[dfg5c] a 2.x value with a byte that isn't UTF-8 reads as 2.x read it after the conversion"  '^ok$' \
		bash -c "cd '${fgRepo}' && out=\$(PATH='${fgPath}' '${gitsby}' -NoFetch --config '${fg}/old2xbyte/config.shcl' account list 2>&1); [[ \$out == *'1 line(s) were re-spelled'* && \$out == *\$'\\xef\\xbf\\xbd <'* ]] && grep -qxF \$'\\tname: \\xef\\xbf\\xbd' '${fg}/old2xbyte/config.shcl' && echo ok"
	## The same on a file the last build on shcl 2.x wrote itself, compiled here from its commit.
	## Nothing may be downloaded in this suite, so its shcl module has to be in the module cache
	## already. go.mod lists it for the Go tests, so the lint and unit test stages fetch it.
	local og="${fg}/old2xbuild" ogKv ogAcct ogKey ogValue ogSet=0 ogFile ogDir
	mkdir -p "${og}/home"
	local -a ogEnv=(env GITSBY_CONFIG= XDG_CONFIG_HOME= APPDATA= HOME="${og}/home" GIT_CONFIG_GLOBAL="${og}/home/.gitconfig")
	fAssert "[ddg6f] the last build on SHCL 2.x compiles from its commit, with nothing downloaded" \
		bash -c "git -C '${root}' archive 53a62316dd3440cffada0c938b4cd8ad7351c36b src-go | tar -x -C '${og}' \
			&& cd '${og}/src-go' && env -u XDG_CONFIG_HOME -u APPDATA GOWORK=off GOPROXY=off GOFLAGS=-mod=readonly CGO_ENABLED=0 go build -o '${og}/gitsby-2x' ."
	for ogKv in 'work|email|a@x.test' 'work|path|~\dev\tools' "work|name|O'Brien \\ x" 'home|email|h@x.test' 'home|path|/srv/a b' 'home|sshkey|\\srv\keys\t1'; do
		IFS='|' read -r ogAcct ogKey ogValue <<< "${ogKv}"
		if (cd "${og}" && "${ogEnv[@]}" "${og}/gitsby-2x" -q account set "${ogAcct}" "${ogKey}" "${ogValue}") </dev/null >/dev/null 2>&1; then ogSet=$((ogSet + 1)); fi
	done
	ogFile="$(find "${og}/home" -name config.shcl -print -quit 2>/dev/null || true)"
	ogDir="$(dirname "${ogFile:-${og}/none/x}")"
	fAssert "[ddg6g] and that build writes an accounts file in the 2.x format" \
		bash -c "[[ '${ogSet}' == 6 && -n '${ogFile}' ]] && grep -qxF '# This config file format is SHCL.' '${ogFile}' && cp '${ogFile}' '${og}/written.shcl'"
	(cd "${og}" && "${ogEnv[@]}" "${og}/gitsby-2x" --config "${ogFile}" account list) </dev/null 2>/dev/null | sed -n '/^Accounts:/,$p' > "${og}/old.txt" || true
	(cd "${og}" && "${ogEnv[@]}" "${gitsby}" --config "${ogFile}" account list) </dev/null 2>"${og}/new.err" | sed -n '/^Accounts:/,$p' > "${og}/new.txt" || true
	fAssert "[ddg6h] the current build converts it on first read" \
		bash -c "grep -q 'Converted .* from the SHCL 2\.x format' '${og}/new.err' && grep -qx '##    Format   3' '${ogFile}'"
	fAssert "[ddg6j] and reads every account the way the 2.x build did" \
		bash -c "grep -qx '   work' '${og}/old.txt' && grep -qx '   home' '${og}/old.txt' && cmp -s '${og}/old.txt' '${og}/new.txt'"
	fAssert "[ddg6k] and keeps the file that build wrote, byte for byte, under a dated name" \
		bash -c "set -- '${ogDir}'/config_backup_*_format-v2.shcl; [[ \$# == 1 && -f \"\$1\" ]] && cmp -s \"\$1\" '${og}/written.shcl'"
	## A v2.1.0 accounts file: flat 'key = value' lines, as that version's accounts.md showed them,
	## in ~/.config, where it looked on every platform. That build reads it first, then this one
	## converts it on its first read and keeps the old one under a dated name.
	local fl="${fg}/flat21" flFile flDir
	local flEnv="GITSBY_CONFIG= XDG_CONFIG_HOME= APPDATA= HOME='${fl}/home' GIT_CONFIG_GLOBAL='${fl}/home/.gitconfig'"
	flDir="${fl}/home/.config/gitsby"; flFile="${flDir}/config.shcl"
	mkdir -p "${flDir}"
	cat > "${flFile}" <<-'EOF'
		# accounts, the way v2.1.0 showed them
		protocol = https                            # how new remotes are set up

		account.work.path       = ~/dev/work        # the folder tree this account owns
		account.work.ghAccount  = my-work-login
		account.work.name       = "O'Brien # x"
		account.work.email      = ada@work.example

		account.personal.pathContains = github.com/my-personal-login
		account.personal.ghAccount    = my-personal-login
		account.personal.email        = 'ada@home.example'
	EOF
	cp "${flFile}" "${fl}/written.shcl"
	(cd "${fl}" && env GITSBY_CONFIG= XDG_CONFIG_HOME= APPDATA= HOME="${fl}/home" GIT_CONFIG_GLOBAL="${fl}/home/.gitconfig" bash "${root}/legacy/bin/gitsby" account list) </dev/null 2>/dev/null | sed -n '/^Accounts:/,$p' > "${fl}/old.txt" || true
	(cd "${fl}" && env GITSBY_CONFIG= XDG_CONFIG_HOME= APPDATA= HOME="${fl}/home" GIT_CONFIG_GLOBAL="${fl}/home/.gitconfig" "${gitsby}" account list) </dev/null 2>"${fl}/new.err" | sed -n '/^Accounts:/,$p' > "${fl}/new.txt" || true
	fAssert "[df05y] a v2.1.0 flat accounts file in ~/.config is converted on first read, and says which files" \
		bash -c "grep -qF \"Converted the accounts file from the flat 'key = value' layout of v2.1.0 to SHCL.\" '${fl}/new.err' && grep -qx '  File: .*/home/\.config/gitsby/config\.shcl' '${fl}/new.err' && grep -qEx '  From: .*/config_backup_[0-9]{8}-[0-9]{6}_format-flat\.shcl' '${fl}/new.err'"
	fAssert "[df05z] and keeps the old one, byte for byte, under a dated name" \
		bash -c "set -- '${flDir}'/config_backup_*_format-flat.shcl; [[ \$# == 1 && -f \"\$1\" ]] && cmp -s \"\$1\" '${fl}/written.shcl'"
	fAssertOut "[df060] and the new one names the format"  '^##    Format   3' cat "${flFile}"
	## The two builds word the token and folder lines differently, so the names, logins and
	## authors are what is compared.
	fAssert "[df061] and reads every account the way v2.1.0 did" \
		bash -c "grep -Ev 'token|folder|anywhere' '${fl}/old.txt' > '${fl}/old.cut' && grep -Ev 'token|folder|anywhere' '${fl}/new.txt' > '${fl}/new.cut' && grep -qx '   work' '${fl}/old.cut' && grep -qF \"commits .: O'Brien # x <ada@work.example>\" '${fl}/old.cut' && grep -qx '   personal' '${fl}/old.cut' && cmp -s '${fl}/old.cut' '${fl}/new.cut'"
	fAssert "[df062] and a second run converts nothing more" \
		bash -c "cd '${fl}' && env ${flEnv} '${gitsby}' account list </dev/null >/dev/null 2>'${fl}/again.err'; ! grep -q 'Converted' '${fl}/again.err' && set -- '${flDir}'/config_backup_*; [[ \$# == 1 && -f \"\$1\" ]]"
	## A line v2.1.0 couldn't read either keeps the file as it is, and the ignored list names it.
	mkdir -p "${fl}/part"
	printf 'account.work.ghAccount = my-work-login\nnot a setting\n' > "${fl}/part/config.shcl"
	cp "${fl}/part/config.shcl" "${fl}/part.shcl"
	fAssertOut "[df063] a flat file with a line v2.1.0 couldn't read is read as it is, and names the line"  'Ignored keys .*not a setting' \
		bash -c "cd '${fl}' && env ${flEnv} '${gitsby}' --config '${fl}/part/config.shcl' account list </dev/null 2>&1"
	fAssert "[df064] and is left alone" \
		bash -c "set -- '${fl}/part'/*; [[ \$# == 1 ]] && cmp -s '${fl}/part/config.shcl' '${fl}/part.shcl'"
	## A value that would read differently converted, here a byte that isn't UTF-8, keeps the file flat, and the notice names the line.
	mkdir -p "${fl}/byte"
	printf 'account.work.name = Jos\xe9\naccount.work.email = j@x\n' > "${fl}/byte/config.shcl"
	cp "${fl}/byte/config.shcl" "${fl}/byte.shcl"
	fAssert "[dg534] a flat file whose value would read differently converted is kept as it is, read the old way, and the line named" \
		bash -c "cd '${fl}' && env ${flEnv} '${gitsby}' --config '${fl}/byte/config.shcl' account list </dev/null >'${fl}/byte.out' 2>'${fl}/byte.err'; grep -qF 'be converted' '${fl}/byte.err' && grep -qF 'line 1 reads one way' '${fl}/byte.err' && grep -qaF \$'Jos\\xe9 <j@x>' '${fl}/byte.out' && set -- '${fl}/byte'/*; [[ \$# == 1 ]] && cmp -s '${fl}/byte/config.shcl' '${fl}/byte.shcl'"
	## A key the loader ignores, written past this command, goes in the file and is dropped on every
	## read - so the file says one thing and every command does another. Refuse it at the door, and
	## name the keys that ARE read while refusing.
	fAssertOut "[dbhg1] a key nothing reads is refused, not written"  "isn't an account key gitsby reads" \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/fixme.shcl' account set work hostname git.example.test 2>&1"
	## 'host' and 'user' are interpolated into the credential helper, which git hands to a shell. The
	## loader drops one with a shell character; refusing to WRITE it is what keeps the file and
	## the behavior from disagreeing.
	fAssertOut "[dbhg2] and so is a shell character in a host name"  "isn't a plain host name" \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/fixme.shcl' account set work host 'git.example.test; id' 2>&1"
	fAssertNotOut "[dbhg3] which never reaches the file"  '; id' \
		cat "${fg}/fixme.shcl"
	## 'path' is repeatable by design, and any key at all can be in there twice by accident.
	## Replacing the first and leaving the rest looks like it worked and changes nothing that is read.
	printf 'account.dup.path = /a\naccount.dup.path = /b\n' > "${fg}/dup.shcl"
	fAssertOut "[dbhg4] a key present twice is not guessed at"  'Edit it by hand' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/dup.shcl' account set dup path /c 2>&1"
	## A refusal decided inside the plan printed as the plan, asked to continue, then refused with
	## the same sentence.
	printf 'account: work\n    host: github.com\n' > "${fg}/spaced.shcl"
	fAssertNotOut "[dcnre] a refused account set shows no plan"  'Going to do' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/spaced.shcl' account set work host 'a b' 2>&1"
	if ((hasPty)); then
		fAssertNotOut "[dcnrf] and asks nothing"  'Continue\?' \
			fAnswerPrompt y "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -NoFetch --config '${fg}/spaced.shcl' account set work host 'a b'"
	else
		fSkipBlock "the refused account set prompt (no pty)"
	fi
	## Only https and ssh are acted on. Anything else was written, shown as set, and ignored.
	fAssertOut "[dcnrg] a protocol gitsby doesn't use is refused"  "isn't a protocol gitsby uses" \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/spaced.shcl' account set work protocol git 2>&1"
	fAssertNotOut "[dcnrh] and never reaches the file"  'protocol' \
		cat "${fg}/spaced.shcl"
	## Lines an edit doesn't touch come back as they were. The plan speaks up only when the module
	## can't manage that and writes the whole file in its own layout.
	fAssertNotOut "[dd44r] an edit to a file spaced by hand says nothing about the rest of it"  'also: ' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/spaced.shcl' account set work host gitea.com 2>&1"
	fAssertOut "[dd44s] and the file keeps its spacing"  '^    host: gitea\.com$'  cat "${fg}/spaced.shcl"
	printf 'account.work.email: a@b.c\n' > "${fg}/dotted.shcl"
	fAssertOut "[dd44t] a key added under a dotted line rewrites the file, and the plan says so"  'also: +the rest of the file' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/dotted.shcl' account set work host gitea.com 2>&1"
	fAssertNotOut "[dcnrj] and once in that layout it hears nothing of it"  'also: ' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/dotted.shcl' account set work host git.example.org 2>&1"
	printf 'protocol: git\naccount: work\n\tprotocol: xyz\n' > "${fg}/badproto.shcl"
	fAssertOut "[dcnrk] account list names a protocol nothing acts on as ignored"  'account\[work\]\.protocol \(not https or ssh\)' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/badproto.shcl' account list 2>&1"
	fAssertOut "[dcnrm] and the one for every account too"  'Ignored keys \.*: protocol \(not https or ssh\)' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/badproto.shcl' account list 2>&1"
	## Three placeholders are the whole interface. Naming them without saying what they are answers
	## nothing for the one reader who ever sees this - the one who typed the command wrong.
	fAssertOut "[dbjkh] the syntax block says what '<account>' is"  '<account>  A string you define for one login' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/fixme.shcl' account set 2>&1"
	## '<key>' is a closed list, and the command that lists it is this one - a reader sent looking
	## for the keys elsewhere guesses instead, and a guess is refused a command later.
	fAssertOut "[dbjkj] and lists the keys it takes"  'One of: path, pathcontains, ghaccount, tokenfile' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/fixme.shcl' account set 2>&1 | tr '\\n' ' ' | tr -s ' '"
	## The example is two lines on one account name, because that repetition is what '<account>' is.
	fAssertOut "[dbjkk] and its example runs as printed"  'gitsby account set github.com_my-work-login path ~/dev/work' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/fixme.shcl' account set 2>&1"
	## 'pathContains' matches a run of folder names, not a glob. An example with a '*' in it reads
	## as a pattern language that isn't there, and the rule it teaches never matches anything.
	fAssertNotOut "[dbjnc] and the pathcontains example is not a glob"  '[*]' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/fixme.shcl' account set 2>&1 | grep pathcontains"
	## 'account unset' is the way back from a set, short of a hand edit. It names each line it takes
	## out, and leaves every other line as typed.
	printf 'account: work\n    host: gitea.com\n    email: w@example.com\n' > "${fg}/unset.shcl"
	fAssertPlan "[dd83p] 'account unset' names the line it removes"  'remove: +host: gitea\.com' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/unset.shcl' account unset work host 2>&1"
	fAssertNotOut "[dd83q] and the file no longer has it"  'host' \
		cat "${fg}/unset.shcl"
	fAssertOut "[dd83r] and the rest of the file is as typed"  '^    email: w@example\.com$' \
		cat "${fg}/unset.shcl"
	## A second run is a success with nothing to do, so a script can run it without checking first.
	fAssert "[dd83s] a key already gone is nothing to do, not a failure" \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/unset.shcl' account unset work host 2>&1 | grep -q 'nothing to do'"
	fAssertOut "[df365] and names the file on its own line, not in the sentence"  '^\[ account\[work\] has no .host. in the accounts file; nothing to do\. \]$' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/unset.shcl' account unset work host 2>&1"
	fAssertOut "[df368] with the file on a File line under it"  '^  File: /.*/unset\.shcl$' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/unset.shcl' account unset work host 2>&1"
	## It removes every line of the key, so a value after it would read as a narrower request than
	## the one carried out.
	fAssertOut "[dd83t] a value after the key is refused"  "\\(got '/a' too\\)" \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/unset.shcl' account unset work path /a 2>&1"
	fAssertOut "[dd83v] and with no key it prints the syntax"  'Syntax: gitsby account unset <account> <key>' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/unset.shcl' account unset work 2>&1"
	## A key's comments and the lines under it go with it, so the plan names each of those too.
	printf 'account: work\n\temail: a@x\n\t# about path\n\tpath: /srv/w\n\t\t# note\n\t\tsub: x\n' > "${fg}/unsetc.shcl"
	fAssertPlan "[dfg0j] 'account unset' names the comment above the key"  'remove: +line 3, # about path' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/unsetc.shcl' account unset work path 2>&1"
	printf 'account: work\n\temail: a@x\n\t# about path\n\tpath: /srv/w\n\t\t# note\n\t\tsub: x\n' > "${fg}/unsetc.shcl"
	fAssertPlan "[dfg0k] and the lines under it"  'remove: +line 6, sub: x' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/unsetc.shcl' account unset work path 2>&1"
	## A key on a dotted line leaves its blocks behind as lines of their own, so the plan names those too.
	printf 'account.work.email: a@x\naccount.work.name: Me\n' > "${fg}/unsetd.shcl"
	fAssertPlan "[dfh9s] and on a dotted line, the lines the save adds"  'add: +work:' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/unsetd.shcl' account unset work email 2>&1"
	## The identity block's own vocabulary. "Forge" is a word for people who already knew the answer.
	fAssertOut "[dbhg5] the identity block says 'Git host', not 'Forge'"  '^Git host \.+: git\.example\.test' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/tea-acct.shcl' identity 2>&1"
	## Narrowed to the labeled notes, which are the lines the word used to turn up in. The check
	## above proves they print at all.
	fAssertNotOut "[dbhg6] and the word is gone from the block above it"  'forge' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/nohost.shcl' identity 2>&1 | sed 's/^ *: *//' | grep -E '^(From|Why|Kept|Fix):'"

	## 'account list' is the command that always says, so the field that decides whether anything
	## applies has to be in it - stated or assumed.
	fAssertOut "[dbh6s] account list names the host an account is on"  'host \.+: git\.example\.test' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/tea-acct.shcl' account list 2>&1"
	## Shown for every account once one of them names a git host, including the ones that never said -
	## that comparison is what answers "why did this one apply and that one not". A config with a
	## single git host in it has nothing to compare and reads exactly as it did before the key existed.
	cat > "${fg}/mixed.shcl" <<-EOF
		account.tea.path = $(fWinPath "${fgRepo}")
		account.tea.host = git.example.test
		account.hub.pathContains = somewhere-else
		account.hub.ghAccount = ghonly
	EOF
	fAssertOut "[dbh6t] and marks an unstated one as the assumption it is"  'host \.+: github\.com  .default.' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/mixed.shcl' account list 2>&1"
	fAssertNotOut "[dbh6v] but a config with one git host in it is never shown the key"  'host \.+:' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/gh-acct.shcl' account list 2>&1"
	fAssertOut "[dbh6w] and prints the host-neutral login beside the GitHub one"  'login \.+: giteauser' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch --config '${fg}/tea-acct.shcl' account list 2>&1"

	## The identity gate on a host that isn't GitHub. The ssh stub greets as Gitea does, close to
	## GitHub's but not the same.
	fStub "${fg}/bin/ssh" <<'SSHEOF'
#!/usr/bin/env bash
mode=""
for a in "$@"; do case "$a" in -G) mode=G ;; -T) mode=T ;; esac; done
if [[ "${mode}" == "G" ]]; then
	printf 'user git
hostname %s
identityfile /etc/hostname
' "${FAKE_SSH_HOSTNAME:-git.example.test}"
	exit 0
fi
if [[ "${mode}" == "T" ]]; then
	echo "Hi there, ${FAKE_SSH_LOGIN:-keyowner}! You've successfully authenticated with the key named k, but Gitea does not provide shell access."
	exit 1
fi
exit 0
SSHEOF
	local fgSsh="${fg}/sshproj"
	git init --quiet -b main "${fgSsh}"
	(
		cd "${fgSsh}" || exit 1
		echo a > a.txt && git add --all && git commit --quiet -m init
		git remote add origin git@git.example.test:acme/proj.git
	)
	## Parsing Gitea's greeting is what makes every check below able to say anything at all.
	fAssertOut "[dbg65] the ssh line names the account a Gitea key authenticates as"  'SSH \.+: keyowner' \
		bash -c "cd '${fgSsh}' && PATH='${fgPath}' '${gitsby}' -q -NoFetch status 2>&1"

	local fgCanon="${fgSsh}"; ((isWindows)) && fgCanon="$( cd "${fgSsh}" && pwd -W )"
	cat > "${fg}/mine.shcl" <<-EOF
		account.mine.path = ${fgCanon}
		account.mine.host = git.example.test
		account.mine.user = gitfriend
	EOF
	cat > "${fg}/theirs.shcl" <<-EOF
		account.mine.path = ${fgCanon}
		account.mine.host = git.example.test
		account.mine.user = keyowner
	EOF
	local fgSync="cd '${fgSsh}' && PATH='${fgPath}' GITSBY_CONFIG="
	fAssertFail   "[dbg66] sync refuses when a Gitea folder's account is not the key's" \
		bash -c "${fgSync} '${gitsby}' -q -NoFetch --config '${fg}/mine.shcl' sync 'W'"
	fAssertOut    "[dbg67] and the refusal names both"  "account is 'gitfriend'.*authenticates as 'keyowner'" \
		bash -c "${fgSync} '${gitsby}' -q -NoFetch --config '${fg}/mine.shcl' sync 'W' 2>&1 || true"
	fAssertNotOut "[dbg68] --any-identity says the difference is intended"  'authenticates as' \
		bash -c "${fgSync} '${gitsby}' -q -NoFetch --any-identity --config '${fg}/mine.shcl' sync 'W' 2>&1 || true"
	fAssertNotOut "[db60e] and a matching account does not fire"  'authenticates as' \
		bash -c "${fgSync} '${gitsby}' -q -NoFetch --config '${fg}/theirs.shcl' sync 'W' 2>&1 || true"
	## An account whose only login is a GitHub one has made no claim about this host, so there is
	## nothing to compare - it must not be read as a match either.
	cat > "${fg}/ghonly.shcl" <<-EOF
		account.mine.path      = ${fgCanon}
		account.mine.ghAccount = alice
	EOF
	fAssertNotOut "[dbg69] a GitHub-only account makes no claim about a Gitea remote"  'authenticates as' \
		bash -c "${fgSync} '${gitsby}' -q -NoFetch --config '${fg}/ghonly.shcl' sync 'W' 2>&1 || true"

	## The other half: a write THROUGH tea, acting as tea's login while git pushes as the key. Same
	## mistake as the gh version of this, and it was reachable only because a tea write now counts
	## as a write at all.
	( cd "${fgSsh}" && git checkout --quiet -b fgfeat && echo w > w.txt && git add --all && git commit --quiet -m "work" )
	fAssertFail "[dbg6a] pr create refuses when tea's login is not the key's" \
		bash -c "cd '${fgSsh}' && PATH='${fgPath}' FAKE_TEA_USER=gitfriend FAKE_SSH_LOGIN=keyowner '${gitsby}' -q -NoFetch pr create 'T'"
	fAssertOut  "[dbg6b] and the refusal names tea rather than gh"  "tea acts as 'gitfriend'" \
		bash -c "cd '${fgSsh}' && PATH='${fgPath}' FAKE_TEA_USER=gitfriend FAKE_SSH_LOGIN=keyowner '${gitsby}' -q -NoFetch pr create 'T' 2>&1"
	fAssertNotOut "[dbg6c] and agreeing logins do not fire"  'acts as' \
		bash -c "cd '${fgSsh}' && PATH='${fgPath}' FAKE_TEA_USER=keyowner FAKE_SSH_LOGIN=keyowner '${gitsby}' -q -NoFetch pr create 'T' 2>&1 || true"
	## The interactive warning's gh line is for a write through gh. Here tea is the one acting, so
	## naming gh's GitHub login would point at a tool that has no part in this.
	if ((hasPty)); then
		fAssertNotOut "[df026] the interactive tea warning does not name gh's account"  'gh does the GitHub side' \
			fAnswerPrompt n "cd '${fgSsh}' && PATH='${fgPath}' FAKE_TEA_USER=gitfriend FAKE_SSH_LOGIN=keyowner FAKE_GH_LOGIN=octocat '${gitsby}' -NoFetch pr create 'T'"
	else
		fSkipBlock "the interactive tea warning (no pty)"
	fi
	## Offline, the refusal names the git host, which here isn't GitHub.
	fAssertOut "[df029] the offline pr refusal says git host, not GitHub"  'lives on the git host' \
		bash -c "cd '${fgRepo}' && PATH='${fgPath}' '${gitsby}' -q pr create 'T' 2>&1 || true"
	( cd "${fgSsh}" && git checkout --quiet main )

	## An unparseable remote is not a git host we ruled out - it is one we could not name. The standing
	## rule is that such a remote never triggers a refusal, so gh keeps the last word exactly as before.
	git init --quiet -b main "${fg}/localorigin"
	( cd "${fg}/localorigin" && echo a > a.txt && git add --all && git commit --quiet -m init && git remote add origin "${fg}/bare.git" )
	git init --quiet --bare -b main "${fg}/bare.git"
	: > "${fg}/local-gh.log"
	fAssert "[dbg5y] a local-path remote still falls through to gh, as it always did" \
		bash -c "cd '${fg}/localorigin' && PATH='${fgPath}' FAKE_GH_LOG='${fg}/local-gh.log' '${gitsby}' -q -NoFetch pr && grep -q '^pr list' '${fg}/local-gh.log'"
	: > "${fg}/local-gh.log"
	fAssert "[df4en] 'pr list' is a bare 'pr'" \
		bash -c "cd '${fg}/localorigin' && PATH='${fgPath}' FAKE_GH_LOG='${fg}/local-gh.log' '${gitsby}' -q -NoFetch pr list && grep -q '^pr list' '${fg}/local-gh.log'"
	fAssertOut "[df4ep] and an unknown word after pr is refused by name"  "Unknown 'pr' subcommand 'foo'" \
		bash -c "cd '${fg}/localorigin' && PATH='${fgPath}' '${gitsby}' -q -NoFetch pr foo 2>&1"

	if ((hasPty)); then
		## Only 'y' was a yes, so the word people actually type aborted.
		( cd "${renDir}" && echo yes >> yesword.txt )
		fAnswerPrompt yes "cd '${renDir}' && '${gitsby}' pullcom 'typed yes'" >/dev/null
		fAssert    "[dbfht] 'yes' at the prompt is taken as a yes" \
			bash -c "cd '${renDir}' && git log -1 --pretty=%s | grep -qx 'typed yes'"
		## clone took only a full URL, and said so after the plan was confirmed rather than before.
		fAssertOut "[dbfhv] 'repo clone owner/name' plans a github URL"  'git clone .*github\.com[:/]octo/demo' \
			fAnswerPrompt n "cd '${work}' && '${gitsby}' repo clone octo/demo"
	else
		fSkipBlock "prompt answers and repo clone plans (no pty)"
	fi
}

fEcho_Clean "gitsby regression tests (fixture: ${work})"

## One implementation, and it gates. The shim keeps ${gitsby} a plain single path so the
## 'bash -c' interpolation throughout the suite stays as it is.
goBin="${root}/src-go/gitsby"; [[ -x "${goBin}" ]] || goBin="${goBin}.exe"
[[ -x "${goBin}" ]] || { fEcho_Clean "no build at src-go/gitsby - run 'go build' there, or cicd.bash stage 2" >&2; exit 1; }
gitsby="${work}/gitsby-go"
printf '#!/usr/bin/env bash\nexec "%s" "$@"\n' "${goBin}" > "${gitsby}"
chmod +x "${gitsby}"
fMakeFixture "${work}/go"
fRunSuite "go"

fEcho_Clean "passed: ${pass}, failed: ${fail}, skipped: ${skips}"
((fail == 0)) || exit 1


##	History:
##		- 20260722 JC: Created, alongside the bin/gitsby refactor.
##		- 20260722 JC: Run the suite per implementation; added the pwsh leg.
##		- 20260723 JC: Checks for the update command (and its old name), and for dev fast-forwarding after a release.
##		- 20260724 JC: clone and connect checks (dev checkout, no-op re-runs, plain-dir connect, nonempty/missing-remote and collision guards).
##		- 20260724 JC: exhaustive clone/connect coverage - no-dev/empty-dir/different-url clone edges, empty-repo + matching-url connect, and the gh owner/name paths (create, add https/ssh, nonempty-refuse) via a hermetic fake gh.
##		- 20260725 JC: Release-candidate version checks, and pr ok from the merged branch - the fake gh grew a pr merge that restores the stale origin ref, since that is what makes the real failure reproduce.
##		- 20260726 JC: Offline coverage inside a compound command, and the protected-branch refusal now has to name a command that still exists. The old offline check spelled the flag --no-fetch, which pwsh rejects, and matched the rejection - green for the wrong reason.
##		- 20260727 JC: Installer option coverage (--release/--target/--arch, both implementations). The refusal checks assert the reason rather than the exit code, since an installer that never heard of --target also exits nonzero. Plan checks need the confirmation to refuse instead of block, so they run under setsid and skip where it is absent.
##		- 20260728 JC: Offline push coverage (branch commands degrade and say so, publishing commands refuse, br land keeps origin's copy of the branch until the merge is pushed), and the file list 'repo connect' shows before a first publication. The offline block gets its own origin: by that point in the suite the shared one has a dev branch, so the merge target was not what the checks assumed.
##		- 20260730 JC: SSH identity coverage. Every other check uses a local-path origin, which has no ssh identity, so the whole line had shipped untested; a fake ssh reproduces the -G user defaulting that caused the bug.
##		- 20260730 JC: Offline message coverage: an in-sync park says "Nothing to push.", the skip warning names its branch, and an offline hotfix land names the recovery that publishes the default branch. Four of the six checks fail against the prior code; the hotfix-runs and back-merge checks are regression guards.
##		- 20260808 JC: Folder-account coverage: a faked HOME, a stub gh holding a token for one of two accounts, and two directory trees. The rules are written in the spelling a user of the running platform would type - '/tmp' is an entry in the Bash build's own mount table and means nothing to the PowerShell one, so a rule spelled that way matches on one leg only and reads as a port bug.
##		- 20260808 JC: The two identity checks run with GIT_AUTHOR_NAME/EMAIL unset. This file exports them for hermeticity, and they outrank every config, so with them in place neither check could see the thing it asks about.
##		- 20260808 JC: Coverage for 'repo url', 'account list|apply', the 'raw' passthrough, and the config-file argument in both builds. The joined '--config=FILE' spelling splits the two, so each leg is pinned to what it actually does.
##		- 20260810 JC: Refusals that only checked the exit code now check the reason too: a build predating these commands also exits 1, so nonzero alone proved nothing. One "check" turned out to run only git and could not fail; it asserts something now.
##		- 20260813 JC: How release.bash reads changelog.md, pinned in the source - proving it for real would mean cutting a release. Three of the four discriminate against the prior code; "the real vNEXT section is still findable" is a regression guard, since that section was always there. Bash leg only: neither file belongs to an implementation.
##		- 20260812 JC: Paths handed to PowerShell go in the platform's spelling, via fWinPath. An MSYS path means nothing to .NET, which reads it against the current drive root, so Set-Location, the script lookup and ReadAllBytes all failed and twelve checks on Windows reported on a fixture nothing had touched - seven red, five green because the thing they forbid also never happened. Also: a unix-absolute argument is rewritten by Git Bash before the native pwsh sees it, and the system install location is the platform's own.
##		- 20260813 JC: Recursive removal. demo-repo.bash is the only script here that removes a path someone else named, so it gets real checks; the rest are pinned to removing only what mktemp handed them. Sixteen of the seventeen discriminate against the prior code; the last is a regression guard on a file that never removed anything. The filesystem-root case is pinned rather than run, because running it against a build without the guard is 'rm -rf /'.
##		- 20260813 JC: Drop the two settings a working terminal carries that outrank everything pinned here - GIT_CONFIG_COUNT with its numbered keys, which beats every config file including a repo-local one, and an inherited GH_TOKEN, which is what the fake gh reports back. Twenty checks had been reporting on the terminal rather than the code. Pinned in all three harnesses; the runtime pair is a regression guard, since a clean machine passes either way.
##		- 20260814 JC: release.bash gates on the pipeline engine belonging to the platform. It always ran the Bash one, which knows nothing about Windows, so the check a release most depends on would have been the wrong pipeline there. Source pins, same reason as the changelog ones above; both discriminate against the prior file.
##		- 20260817 JC: Go leg. Same shim treatment, non-gating: the port is written against this suite, so its failures are the distance left, printed as counts and kept out of the totals. The leg runs without -e - prep commands legitimately die where a command is not ported yet, and the assertions do the judging.
##		- 20260818 JC: The renamed commands, their aliases, and identity - checked on the compiled leg only, since the scripts are frozen at the spelling they shipped with. The offline-sync check now takes either name; it is the one message that had pinned the old one.
##		- 20260818 JC: One leg. The scripted builds moved to legacy/ and their legs went with them, so the compiled build is the subject and it gates. The checks that were never about an implementation - installers, the frozen platform gates, the source pins - stayed, repointed at legacy/; dropping them with the leg they happened to ride would have lost 58 of them silently. The PowerShell-only block went with pwsh, and the per-implementation option spellings collapsed to one.
##		- 20260819 JC: The paper-cut sweep, and a pty for the two checks that have to answer the prompt rather than have it refuse - the plan is only printed to someone who could say yes, and one of them is about the word accepted there. Fourteen checks, all of which discriminate against the prior build; skipped where there is no 'script'.
##		- 20260819 JC: Which folder a clone resolves its account from. The account block grew a bare origin to clone between its two trees, and the identity block one check that the surrounding repo's owner is never asked about - the step that leaves no trace in the output, only in which token the fetch went out with.
##		- 20260819 JC: The shipping installers, at the repo root. Their whole plan is behind the network now - the release lookup and SHA256SUMS both land before it prints - so these checks stop at the argument parse, the refusals, the Windows hand-off, and pins on what a live run reaches. The legacy block stays beside them, still aimed at frozen files. 582 -> 613.
##		- 20260819 JC: A block for the directive-review defects: the bare-repo and .git-directory gates, the fetch naming origin, prune's offline hold-back, br switch with two remotes carrying the branch, the contested-folder tie-break both ways, --any-identity's own line, a file-sourced token checked against the account it claims, and the mode bits. Eighteen of them fail against the build that preceded the fixes; the two mode-bit ones are Linux/macOS only.
##		- 20260826 JC: The accounts file in its block layout: read in every shape, edited in place with the comments kept, created with its header and footer, and a flat file rewritten by its first edit. The old flat fixtures stay as regression guards on the reader that still takes them. 793 -> 808.
##		- 20260819 JC: Installer coverage for the directive-review fixes: the pre-release fallback (a stub curl answering only the list endpoint), a whole install end to end with the network stood in for, and pins on the staging, the verification exit code and the Windows PowerShell 5.1 support. Ten of them fail against the installers that preceded the fixes.
##		- 20260819 JC: Pipeline coverage for the directive review: the reproducible-build flags and a binary built with them, the core cap, --quick's cross-builds, govulncheck, the spawn-count and kept-build scripts, -q reaching the harnesses, the lint summary on a clean log, and the demo scenario's command names. Eleven fail against the pipeline that preceded them.
##		- 20260819 JC: br prune's plan checks follow the batched deletes - one line for the locals and one for the remotes, which is what the command runs. The remote half needed a fixture of its own: a plan check has to run the command to see a plan, and the check before it had already pruned the world it shared.
##		- 20260819 JC: The second adversarial pass. A folder rule spelled through a symlink, checked both by the account line and by which entry 'account list' marks; the shipped-code warning run from a subdirectory, where the pathspec had been reading from the wrong place; and a repo-local commit name or email on its own, each of which the account had been overriding. Five checks, all five failing against the build before them.
##		- 20260819 JC: A config file's discovery inputs are now neutralized in one place. Faking HOME never covered XDG_CONFIG_HOME (tried first) or APPDATA (tried last), so every block that tests discovery read the accounts of whoever was running the suite - thirty checks went red the day this machine had a config of its own. Plus four checks for the two defects found with it: an account named through GITSBY_ACCOUNT that carries no GitHub login, and a config file with a byte-order mark on it.
##		- 20260914 JC: The pre-push gate. cicd.bash --gate against a copy of the engine whose every tool is a stub: what it runs, what it leaves out, a failure per tool, and its refusals. Then the hook in a throwaway clone: the install and its three refusals, the pushed commit gated as committed, a failing push refused, deletes and tags left alone, one gate per commit, commits and checkouts from before the gate, git's own variables kept from the gate, a missing worktree, and the lock. Linux only. 35 of the 36 fail against the tree before them; the full-run check is a regression guard. 810 -> 846.
##		- 20260914 JC: More on the pre-push gate: a push from a subdirectory with a relative --work-tree, --install-hook run through cicd.bash, an older hook of ours replaced, a gate worktree left dirty or missing its .git file, and a push off Linux. 846 -> 852.
##		- 20260914 JC: The demo stage renders from its own build, stamped with the newest release rather than the commit: no tag, a tag that is not a version, a release candidate beside its release, the build removed, a later commit left alone, and a failed build. -q reaches the generator, which renders one scenario to the same bytes twice, and the committed gif ends on three seconds of black. The two build-site pins count four sites. The fixture checks are Linux only, and the renderer checks need Pillow. Nine of the eleven fail against the tree before them; two are regression guards. 852 -> 863.
##		- 20260914 JC: A relative folder rule. account set resolves one from the folder it runs in, and plain git then applies the account there and nowhere else under home. A relative path already in a file, block or flat, is listed as ignored, shown as no folder, and named by the identity block; account apply writes no rule for one, and account list warns about one an earlier apply left behind until apply removes it. Another user's '~' is refused. Twelve of the thirteen fail against the tree before them; the warning going away is a regression guard. 863 -> 876.
##		- 20260914 JC: br prune asks origin before deleting there, and leases the delete: a branch moved or already deleted on origin since the last fetch, one moved during the prompt, and origin unreachable under --no-fetch.
##		- 20260914 JC: account set and an accounts file it can't read: refused, named, kept, still passed over by reads, not shadowed from XDG_CONFIG_HOME, and a dead link or a folder in its place. Linux only. Nine of the ten fail against the tree before them; the read check is a regression guard. 889 -> 899.
##		- 20260914 JC: A key indented under another key in the accounts file is listed by the path that reaches it: under an account's key, under a key nothing reads, and under protocol, and in the identity block too. The key it sits under still applies, and a stacked folder list lists nothing. Four of the six fail against the tree before them; two are regression guards. 899 -> 905.
##		- 20260914 JC: repo connect and a remote it can't reach: refused as unknown, with ssh's reason, no pointer at repo create, and nothing set up. A local path that isn't a repo still reads as missing, and a credential in an unreachable url is not printed. Four of the seven fail against the tree before them; three are regression guards. 905 -> 912.
##		- 20260914 JC: A tea that fails to list its logins: the Git host line says tea couldn't be asked and repeats why, not that tea holds no login, and a host tea has no login for still says so. Two of the three fail against the tree before them; the no-login check is a regression guard. 912 -> 915.
##		- 20260914 JC: account set and a place it can't look: a folder that can't be searched is refused by name, with the chmod that fixes it, and nothing goes in ahead of it in XDG_CONFIG_HOME. A file that opens and then fails to read is refused when named and when found, where it crashed. Linux only. 915 -> 922.
##		- 20260915 JC: Two account set runs at once keep both keys, and a lock another run left is waited on, then refused by name. 922 -> 925.
##		- 20260915 JC: account apply takes a --config named with no folder, and includes the fragments beside it by absolute path. Both fail against the tree before them. 939 -> 941.
##		- 20260915 JC: A folder rule holding '[' binds that folder in plain git and not the one it would match as a pattern, for path and pathcontains. A relative tokenfile or sshkey is listed as ignored, reads no token and writes no key; account set writes a relative tokenfile absolute, and refuses a relative key typed in a folder with a space. All nine fail against the tree before them. 941 -> 950.
##		- 20260915 JC: A blank GIT_SSH_COMMAND or core.sshCommand is read as plain ssh when a push is compared against the account, and the gate fails when py_compile does. All three fail against the tree before them. 950 -> 953.
##		- 20260915 JC: release counts on from a tag with no v and refuses a typed version tagged that way. A br merge or release that conflicts is backed out, leaves the target alone, and goes back to the branch it ran from. repo url plans a Gitea remote's own address. Eight fail against the tree before them; the two refusals and the untouched dev are regression guards. 953 -> 964.
##		- 20260915 JC: A new release tag is spelled like the tag it counts from, and a typed version is tagged as typed. Typed versions in the older checks now carry the v they expect. Both new checks fail against the tree before them, and so does the count from a tag with no v, which now expects 1.4.3. 964 -> 966.
##		- 20260915 JC: The hotfix note is about more than documentation, not one folder. It fires for code in any folder, stays quiet in a repo with no release tags, and says so when the comparison can't run. The three older warning checks match the new wording. All six fail against the tree before them. 966 -> 969.
##		- 20260915 JC: Origin's copies of merged branches. A prune warning's advice, followed, clears the branch. A tag with a branch's name stops nothing, and br merge merges the branch rather than the tag. br merge --no-fetch keeps a copy someone else pushed to, and an offline br merge keeps the branch here so prune can clear both. Twelve of the fourteen fail against the tree before them; the kept tag and the merge's push are regression guards. The first prune's count drops by one, since the moved branch now stays here. 925 -> 939.
##		- 20260915 JC: account set refuses before its plan, so a refused one shows no plan and asks nothing. A protocol other than https or ssh is refused and never written, and account list names one in a file as ignored, in an account and at the top. An edit that respaces the file says so in the plan. Seven of the eight fail against the tree before them; a plan for a file already spaced that way is a regression guard. The prompt check needs script. 969 -> 977.
##		- 20260915 JC: Installer checks for Code Review 20260909 items 12-14. install.ps1 runs whole installs against stubbed web cmdlets that answer the way Windows PowerShell 5.1 and PowerShell 7 each do. Both help texts are checked against the options their parsers take, and the refusals, the prompt and the notices against the blank lines around them. 977 -> 1007.
##		- 20260915 JC: Pipeline housekeeping. The banner's copyright has a line of its own, and release.bash no longer cuts the build line at a comma. The lint report passes an archive listing that names errors.go and still reports one line in each tool's format. The Windows resource takes its copyright years from the program. All five fail against the tree before them; the two build-number checks match the two-line banner. 1007 -> 1012.
##		- 20260916 JC: A Syntax: refusal defines each placeholder under it, checked on repo url, repo clone, br hotfix and raw. account list prints a missing token source as (none). 1016 -> 1021.
##		- 20260924 JC: The pre-push gate runs on pushes to main only. Its checks push to main, and a push of another branch is checked to go out ungated. 1027 -> 1028.
##		- 20260924 JC: A folder rule typed with backslashes reads as typed under shcl 3.0, where 2.x read `\t` as a tab. 1028 -> 1029.
##		- 20260926 JC: A check for each closed backlog item that had none. Accounts and identity: the gh probe skipped where nothing reads it, repo connect's account and identity, account apply's global writes and credential username, a dead folder rule, ssh's '--'. Branches: release and the back-merge beside a tag with the branch's name, a merge whose branch is already gone from origin, prune's spawn count, origin/HEAD healed, a lone or unborn default branch, masked credentials in a step, the dropped aliases. Installers: bad checksum, no SHA256SUMS, no hash tool, a portal page, a bad redirect tag, joined options, end of input, the sudo mkdir, sums from the release's own generator. Pipeline: stage 0, stage 3, dogfood, the publish message, the real backlog gate, spawn-count's regression exit, the lint globs, the release dry run. The whole suite runs with XDG_CONFIG_HOME and APPDATA poisoned. The call-stack check looked for bash's text and now looks for a Go panic. Every new check fails against its fault. 1031 -> 1208.
##		- 20260926 JC: Every check carries a test ID at the front of its label. Checks for test-id.bash, and for backlog-check knowing a relabeled check by its ID. 1208 -> 1217.
##		- 20260926 JC: The suite runs behind a proxy on a closed port, so a check that reaches the network fails every run. The frozen install.ps1 one-liner checks stub its web lookups; two of them asked the live API and went red once its anonymous limit ran out. 1217 -> 1217.
##		- 20260926 JC: A pipeline run under -q still prints every regression and fuzz check. 1217 -> 1218.
##		- 20260926 JC: The same for parity and spawn counts, and spawn-count gives each command a verdict line. 1218 -> 1219.
##		- 20260927 JC: Native fuzz targets and spawn counts print their test IDs. 1219 -> 1220.
##		- 20260927 JC: The Go unit tests print a line per test with its ID, and a failure shows its output. 1220 -> 1222.
##		- 20260928 JC: Checks for the account source line, the fragment's credential username, a root folder rule, the installers' redirect tag and end of input, committed script modes, and the release dry run's closing lines. 1222 -> 1235.
##		- 20260928 JC: Checks for the information options after a command, the clone folder in full, the installers' write access, sudo, plan and mode, the pre-release tie, the release build from the tag, tool versions outside Go and under GOPATH, the README badges and .gitignore. 1235 -> 1254.
##		- 20260928 JC: account unset. It names each line it removes, leaves the rest as typed, treats a key already gone as nothing to do, refuses a value after the key, and prints its syntax with no key. Five of the six fail against the tree before them; the rest-as-typed check is a regression guard. 1254 -> 1260.
##		- 20261001 JC: Runs on macOS. The work folder is resolved, the accounts file goes where each platform looks, and 'sed -i', 'stat', 'grep -P', 'od' and 'script' are used in forms BSD also takes or are skipped without them. On macOS XDG_CONFIG_HOME is checked as ignored. A check for minting an ID for now. 1260 -> 1261.
##		- 20261003 JC: The macOS universal joiner: the joined file, its two refusals, and the dogfood target that uses it. The rm check covers the new script. 1268 -> 1273.
##		- 20261003 JC: release.bash past its dry run, with stubs: a 'pr create' with no URL, and a phase 3 where releases/latest can't be reached and the build line can't be read. Both fail against the tree before them. 1273 -> 1275.
##		- 20261003 JC: A long --version from the published binary, thousands of tags for release.bash and gen-winres.bash, a long SHA256SUMS for the installer, and a full spawn folder. All five fail against the tree before them. 1275 -> 1280.
##		- 20261003 JC: The Bash 4.4 floor in every pipeline script, spawn counts that aren't numbers, and the backlog gate on new-format review items. Every new check fails against the tree before it. 1288 -> 1310.
##		- 20261003 JC: spawn-count.bash fails a count over the limit written beside it, --record or not. Its stub build names its shell by path. 1310 -> 1311.
##		- 20261003 JC: The PowerShell lint starts pwsh once for every file, reads its rules from the settings file, and still fails a file that does not parse. The real pwsh runs it on a fixture of its own. 1311 -> 1318.
##		- 20261003 JC: The pull step merges what the start fetch brought, so origin is asked once. A branch that tracks another remote still pulls, and `--no-fetch` still skips the pull. 1318 -> 1328.
##		- 20261003 JC: The macOS release is one universal binary. Both installers ask any Mac for it, release.bash joins it, publishes nothing per Mac CPU, checks it by checksum from Linux, and stops on a Mac build that will not join. Every new check fails against the tree before it. 1328 -> 1337.
##		- 20261003 JC: The install line with no tag, in both installers, against release lists shaped like GitHub's: a beta taken while the latest full release has no binary, a full release kept over a newer beta, a clear stop when nothing has one, and an explicit tag as before. release.bash phase 3 says which release the line takes. The older list fixtures publish a binary now. Every new check that can fail against the tree before it does. 1344 -> 1365.
##		- 20261004 JC: The dogfood macOS check reads the dogfood target list, not any line in config.bash. A file the last build on SHCL 2.x wrote is converted and lists the same accounts; that build is compiled from its commit, offline. 1365 -> 1370.
##		- 20261004 JC: The binary string checks read in the C locale, so they work on macOS, and a check for no match fails when the file was not read. The asks-origin-once fixture has its origin/HEAD set, so git before 2.47 counts the same. 1399 -> 1400.
##		- 20261004 JC: The pull line names the upstream, as git shortens it, and the step that runs is the line the plan showed. 1401 -> 1406.
##		- 20261004 JC: A tag named like origin's default branch no longer changes the name the default branch reads as. 1406 -> 1408.
##		- 20261004 JC: The release's changelog section gets a downloads table, one row per OS and one column per CPU, written from the files phase 1 built. The release body is still that section word for word. Phase 1 refuses a vNEXT that already has one, and phase 3 warns when the files it publishes and the table disagree. Four of the five new checks fail against the tree before them; the fifth, the body matching the section, held before too. 1412 -> 1417.
##		- 20261004 JC: A failed mktemp stops the suite before the exit trap is set, and the trap removes only the scratch folder the suite made and marked. It removed the folder the suite was started from before. Run for real with TMPDIR a file, from a folder with a canary in it, and no script here changes into a mktemp result unchecked. The run fails against the tree before it. 1417 -> 1444.
##		- 20261004 JC: The probe checks prove the probes overlap from the order the fake round trips start and end in, not from a time limit. Each waits for the others to start, so the checks hold on a slow box, and fail on a build that asks in turn. 1444 -> 1444.
##		- 20261004 JC: Prints through fEcho_Clean, like the other pipeline scripts. Three checks that read cicd.bash look for its new camelCase names. Every expansion braced, and shellcheck enforces it.
##		- 20261005 JC: --staged commits only the staged file, on top of origin's commit, with the rest of the tree left as it was. Its pulls have no --autostash, and the staged edit stays staged through br create from dev. A pull or a checkout that would overwrite an edit left behind is refused before the plan, with nothing committed. br switch and br merge carry the rest over. Refused where the whole tree is committed. 1453 -> 1471.
##		- 20261005 JC: pr create and release take --staged. pr create pushes the staged edit alone, and release tags it, merges, and ends back on dev with the rest of the tree as it was. A level repo with edits left out of the index has nothing new to release. A checkout of main that would overwrite an edit left behind is refused before the plan. The release refusal check is off, and repo connect is asked instead. 1471 -> 1482.
##		- 20261006 JC: A value with a newline or an ESC in it prints escaped and on one line, in the account listing and on the Author line. 1491 -> 1494.
##		- 20261006 JC: The help shows what repo connect, account set and account unset take. Each check fails against the help before it. 1494 -> 1497.
##		- 20261006 JC: raw runs tea, glab, lazygit and tig. tea and glab get the account's token and host, and an older tea acting as somebody else is warned about, or refused under -q. --any-identity before raw applies nothing and names nobody. 1497 -> 1509.
##		- 20261010 JC: cicd.bash --container hands stages 1-4 to the image, refuses --gate and a nested run, and stops on a pinned tool the recipe doesn't take. 1509 -> 1514.
##		- 20261010 JC: --container renders the demo in the image as well. 1514 -> 1515.
##		- 20261010 JC: A plain run uses the container. --no-container, or a box without docker, runs here; --container there stops. 1515 -> 1519.
##		- 20261019 JC: --leakcheck adds the soak test, in the container too, and keeps the newest 20 runs' profiles. ruff's leak rules, pip-audit, govulncheck -test, go test -count=1, and goleak in every Go package's tests are checked for. 1524 -> 1540.
##		- 20261019 JC: --leakcheck runs CodeQL too, once per release OS, over the module with its dependencies vendored in, and how its reports are read is checked on reports written here. No tracked script or Go file may start a terminal multiplexer or kill by process name. 1540 -> 1560.
##		- 20261019 JC: Every build pins plain x86-64, the README's rebuild line too, so a Core 2 Duo or a Phenom II still runs the release. Fails with the pin dropped from any one of them. 1560 -> 1561.
##		- 20261019 JC: --leakcheck's CodeQL runs Python's suite too, over the pipeline's Python and the installed source of the demo's libraries, with the bundle and its sum in the image. Python reports are read by their own rule, security only in third-party code. The demo's Pillow is the lock's, and a demo gif drawn with another Pillow than the recorded one is left alone. 1561 -> 1571.
##		- 20261019 JC: The leak checks run by default, off under --quick and --no-fuzz, with --leakcheck and --no-leakcheck to say otherwise. The run's temp files are gone once it ends, even after a TERM, and stage 6 removes the demo's repos. 1571 -> 1579.
##		- 20261021 JC: raw passes over a tool on PATH that is gitsby itself, and refuses when started under another raw, so a gh, tea, glab, lazygit or tig that leads back can't loop. 1579 -> 1591.
##		- 20261021 JC: --no-fuzz leaves out govulncheck and pip-audit, and the pip-audit checks no longer lean on it to skip the rest of stage 3. 1597 -> 1598.
##		- 20261022 JC: The goleak check lists test folders without find's GNU-only output format, which failed it on macOS, and a check keeps that format out of the suite and the installer. 1661 -> 1662.
##		- 20261023 JC: The workflow parse check's skip line names its test ID, and the image has PyYAML, so the check runs there. The Pillow lock check reads the image's own patterns, and a check holds PyYAML to the same. 1667 -> 1668.
##		- 20261023 JC: A full run's container is named and labeled for the run, and the check reads the name back from the output. 1676 -> 1677.
##		- 20261024 JC: The stage 7 checks put back the boxes they expect, so a tree with config.bash narrowed to one box passes them. 1677 -> 1677.
##		- 20261025 JC: --backlog-run-quick and its areas, --merge-gate, --backlog-run-full, --long, and the two aliases. The gate checks read the new closing line, and leave the suites out of what the gate must not run. 1677 -> 1688.
##		- 20261025 JC: --backlog-run-quick goes into the image by default, takes --container and --no-container, and falls back here without docker. The checks of what the gate runs here say --no-container, and [ddrp5] is off, since --container now goes with it. 1688 -> 1692.
##		- 20261025 JC: Stage 7 harness: b29w before vm925w, a VM through the VM state helper, each box's copy under its temp root, a Mac's tool check, and SKIP for a skipped box, in its line and the summary. The checks that read the Windows order or a skip line read the new ones. 1700 -> 1709.
##		- 20261025 JC: The core budget, the hard steps on the quarter, low priority, the container's quota, and each box's budget in stage 7. The image-Go checks want go niced, and the remote suite checks want `$lo`. 1709 -> 1714.
##		- 20261025 JC: --list and --keep-temp, the hook's --merge-gate on a commit that has it and --gate on one that doesn't, and MERGE_GATE_SKIP read from the pushed commit. The gate fixture has test-id.bash. 1715 -> 1725.
##		- 20261025 JC: release.bash builds with the image's Go where docker works, and the box's with a warning where it doesn't. --quick runs the suite, the native fuzzing and the soak test.
##		- 20261025 JC: The lint tools get -buildvcs=false through GOFLAGS, and every script whose --help prints its header prints it from the Purpose line. 1740 -> 1748.
##		- 20261026 JC: The stage 7 harness's Mac reads /usr/local/bin as an empty folder of its own, so a box with go there no longer answers for the stub.
##		- 20261026 JC: The pipeline's step lines: each step opens and closes with its time and number, a failed one says FAIL, the plan names the flag for each step that's off, and the run in the image takes its place in the count, in this box's time. The checks that read the old stage headers and skip lines read the new ones. 1748 -> 1754.
##		- 20261026 JC: The run's one cleanup line at its end, files and docker together. The stale-folder and docker checks read it. 1754 -> 1755.
##		- 20261026 JC: Test IDs are minutes since 2000 in Crockford base 32, converted from the old ones. Checks for an old ID failing, a taken minute and -n. 1757 -> 1760.
##		- 20261026 JC: Each check prints PASS, FAIL or SKIP, then its ID and label. A block a box can't run gives a SKIP for each test in it, and the total counts them. The checks that read the old lines read the new ones, plus checks for each suite's lines, the skipped blocks, the Go test lines, spawn-count's and the lint summary. 1760 -> 1768.
##		- 20261106 JC: Fixtures in shcl 3.0 beta1 syntax, lists in brackets and dash items. The control character checks feed escapes the format reads, since a backslash is text now. Checks for the commit-pin refusal in release.bash. 1771 -> 1773.
##		- 20261106 JC: No pipe into head or grep -q under pipefail. BSD grep writes a line at a time, so the Pillow lock check failed on FreeBSD. A check lists any that come back.
##		- 20261106 JC: Checks for a write asking the ssh identity once, the Go installer creating a missing folder, and the pre-command fetch dropping a ref origin deleted. 1779 -> 1782.
##		- 20261106 JC: The scratch folder and every fixture folder go through fSafeRm, still behind the name and marker checks. Checks that the guard works with no realpath, and that no script removes a folder another way.
##		- 20261107 JC: The install.ps1 checks run pwsh with telemetry off. From 7.6.9 on macOS, a first run in a fresh HOME left .dotnet in TMPDIR, which failed the temp folder check. 1825 -> 1826.
##		- 20261107 JC: Checks for the footer check's .ps1 and no-footer cases, the Windows guard's return value under pwsh, and the Bash header, disable and error helper rules.
##		- 20261107 JC: The config, default branch, SSH, token file and tea lines say why a value is unknown, and name a path on a File line.
##		- 20261107 JC: glab's JSON is read by hand. Checks for a state past a nested one, a branch name with an escaped quote and a comma, and no encoding/json in the build. 1847 -> 1850.
##		- 20261107 JC: An aliased remote asks ssh -G once, about its connect target. [dd5cb] is off, since the bare alias is no longer asked. 1850 -> 1850.
##		- 20261107 JC: --version is its one line. [dcnw7] pins that line in place of the copyright line, and keep-build --list reads it. 1850 -> 1854.
##		- 20261107 JC: A v2.1.0 flat accounts file converts on first read, found in ~/.config too. [db00e], [db010], [dbfh2] and [dcmey] are off for [df05t], [df05w], [df05x] and [df05v]. 1854 -> 1861.
##		- 20261107 JC: The gate fixture has ruff.toml, and [df06k] checks lint runs ruff under it. 1861 -> 1862.
##		- 20261107 JC: run-latest.ps1 runs once with no build and once under th-TH, [df06h] and [df06j]. 1862 -> 1864.
##		- 20261107 JC: br merge pushes the merge and deletes origin's copy in 1 atomic push, [df06m], [df06n] and [df06p]. 1864 -> 1867.
##		- 20261107 JC: A Format 3 file from before the move to v3.0.0-beta1 has its escapes re-spelled, [df08w], [df08x] and [df08y]. 1867 -> 1870.
##		- 20261108 JC: account apply gives each account a credential helper for plain git over https, [df1s0] to [df1s8] and [df1sa]. 1874 -> 1884.
##		- 20261109 JC: Ctrl+C with the run log on, [df33r]. config.bash run directly, [df33s].
##		- 20261109 JC: Inherited git config is dropped by name, not by a loop on GIT_CONFIG_COUNT, whose arithmetic ran a command hidden in a subscript. [df34d] runs each harness's lines against such a count. 1896 -> 1899.
##		- 20261109 JC: CICD_MEM_CAP needs a unit and 1g at least, [df350]. The memory scope's probe passes the run's properties, [df351].
##		- 20261109 JC: spawn-count.bash and cicd.bash name their records in UTC, [df385] [df386].
##		- 20261109 JC: gfs-rotate.bash run directly, [df3fd].
##		- 20261110 JC: a nested account's folder takes no key from the outer account's fragment after apply, [df4ws] to [df4wx].
##		- 20261111 JC: the backlog gate wants a removed check named on a line the branch adds, and sees every helper and spawn-count.bash, [df4xc] to [df4xf].
##		- 20261110 JC: release.bash cuts only from the branch 'gitsby release' cuts from, level with origin's, and stops when the pipeline changed the tree, or what is branched, merged or tagged isn't what was tested, [df4xt] to [df4y2].
##		- 20261110 JC: release.bash, gen-winres.bash and 'gitsby release' take one version shape, and the two scripts refuse what git can't tag. A stop after 'br create' says the branch is pushed. [df4yk] to [df4yq].
##		- 20261111 JC: markdownlint-cli from its lock, by sha512, with no scripts, [df50y], and the image tag follows the lock, [df50z].
##		- 20261118 JC: account apply replaces its rules in each global git config file in one go, waits on git's lock, and finds them in ~/.config/git/config, [dffzh] to [dffzz]. [dd5eg] now reads the lock refusal.
##		- 20261118 JC: repo url leaves an origin already on the asked transport alone, so an ssh host alias keeps its key, [dfg29] to [dfg2c].
##		- 20261118 JC: GIT_SSH runs the fetch and the identity probe, plink gets no OpenSSH options, and an ssh command only a shell can read is probed as plain ssh, [dfg2d] to [dfg2m]. The suite unsets GIT_SSH, GIT_SSH_COMMAND and GIT_SSH_VARIANT.
##		- 20261118 JC: the way off main that sync and br switch name takes commits along, [dfg2y] to [dfg32]. br create refuses @{-1}, [dfg35] to [dfg37]. br merge plans its 1 atomic push with no local target yet, [dfg33] and [dfg34]. pr create from dev with a commit on it names the same way off, [dfg38].
##		- 20261118 JC: An accounts file stamped with a newer SHCL format says so, and account set refuses before its plan, [dfg47] and [dfg48].
##		- 20261118 JC: A Format 3 file older than the earlier module is read as it is, [dfg4c].
##		- 20261118 JC: A hand-typed 2.x value with a quote before a "#" reads whole after the conversion, [dfg4g].
##		- 20261118 JC: A 2.x value with a byte that isn't UTF-8 reads as 2.x read it after the conversion, [dfg5c].
##		- 20261119 JC: account apply warns about a nested account with no email, and whoami flags an empty address, [dfh7n] to [dfh7r]. With GIT_DIR set, every command takes the account from that repo, [dfh7j] to [dfh7m].
##		- 20261119 JC: release.bash makes a pre-release of a version suffixed after a dot, and promotes one to its plain version, [dfhm3] [dfhm4].
##		- 20261120 JC: pr create refuses a branch that shares no history with its base through gh and tea, and leaves it to the git host through glab and in a shallow clone, [dfjg8] to [dfjgc].
##		- 20261120 JC: Each installer's --version is the date of its newest History entry, and every PowerShell file outside legacy/ is plain ASCII, [dfjqe] to [dfjqh].
##		- 20261120 JC: --release dev takes the newest release, pre-releases included, [dfjr3] to [dfjr9]; [dbfkc] [dbfkd] [dbfks] [dd5cx] [dbfm0] [dbfm1] check what replaced the refusal.
##		- 20261120 JC: diff.relative, a textconv driver and diff.ignoreSubmodules=all hide no conflict or staged edit from sync and pullcom run in a subfolder, [dfjwj] to [dfjwp].
##		- 20261121 JC: Every command that stages the whole tree refuses an edit outside a sparse checkout, and none runs the dry run of git add, or reads core.sparseCheckout, outside one, [dfksp] [dfksq].
##		- 20261121 JC: The token walk has a gitsby.ghTokenFile set by hand, with and without gitsby.host, so the fallback's host check is pinned. [dfh3s] and [dfh3t] run on a dirty tree, and [dfktt] [dfktv] check nothing was committed. 2319 -> 2325.
##		- 20261121 JC: The real publisher with an empty path list, with another staged edit, with a failed pull, with a staged edit the pull clashes with, with an untracked file in the way, and with --quiet and no message, [dfkvy] to [dfkw1], [dfkw5], [dfkw3]. A blank answer at the cicd message prompt and --help, [dfkw2] [dfkw4].
##		- 20261121 JC: pullcom leaves a submodule out of the commit when it's checked out behind the commit HEAD records, as after a pull that bumped it, [dfkzx] to [dfm01]. br switch and sync don't count it as work, [dfm09] to [dfm0b].
##		- 20261121 JC: pr create bases the pull request on the branch its push lands on, the head pr ok reads back, in the run and the plan, [dfm0q] to [dfm0s].
##		- 20261122 JC: With submodule.recurse set, the pull updates the submodules after its merge, and its plan says so. A failed update warns and the run goes on. The warning for a submodule left out names git add and --staged, for a move back made on purpose, [dfnaw] to [dfnb0].
##		- 20261122 JC: pr ok merges into the base the git host gives the pull request, through gh, tea and glab, and owes dev a back-merge only when that base is main, [dfnbj] to [dfnbw]. Through glab it deletes the merged branch here too, and pr create's plan names --target-branch, [dfnbx] to [dfnc2].
##		- 20261122 JC: Finishing a release whose push was refused, from main with an edit or a new file, refuses and leaves them, rather than committing past the tag, [dfndg] to [dfndp].
##		- 20261122 JC: pr create asks about an open PR from the branch its push lands on, [dfngf]. raw gh pointed at another host says it isn't acting as the account, [dfngg] [dfngh]. pr ok --no-fetch on the PR's own branch moves to the merge target, [dfngj] [dfngk]. install.ps1's stored PATH update runs over a stand-in key, [dfngz].
##		- 20261123 JC: pr ok merges a pull request from a fork's main, or from a fork's branch named like one only here, with no branch delete, and stays on the branch it ran from, through gh, [dfq0w] to [dfq11]. tea and glab read a fork's head, [dfq12] to [dfq14].
##		- 20261123 JC: The Ctrl+C check puts INT back to default for its run, since a suite started with INT ignored passed that down, [dfq33].
##		- 20261123 JC: Every check that brings no gh of its own gets the suite's, logged in nowhere, rather than the box's, [dfq34].
##		- 20261123 JC: Each tool version check in the image's recipe fails on a missing tool, [dfq4k]. ssh starts for the run's uid in the image, [dfq4m].
##		- 20261123 JC: pr ok names the pull request's branch and its base above the plan, a fork's too, [dfq5b] [dfq5c].
##		- 20261124 JC: Every stage 7 Go test run passes config.bash's time limit, under Wine too, and a limit that isn't whole seconds is refused, [dfq5x] [dfq5y] [dfq5z].
##		- 20261124 JC: The run under Wine has its own, longer limit, [dfq5y] [dfq5z].
##		- 20261124 JC: The text after a WARNING, SKIP, FAIL, Error or Note label in the pipeline scripts and installers starts with a capital, [dfr2g].
##		- 20261201 JC: go.mod's go line names the release toolchain, [dg27m].
##		- 20261203 JC: A submodule a pull or switch dropped leaves a folder the commit leaves out, so sync, pullcom and br switch commit and push nothing for it, [dg51q] to [dg51x].
