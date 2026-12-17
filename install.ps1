#!/usr/bin/env pwsh

<#
.SYNOPSIS
    Downloads and installs the gitsby binary for this platform.
.DESCRIPTION
    Shows the plan and asks first. Runs on Windows PowerShell 5.1 as well as PowerShell 7+,
    since 5.1 is what a fresh Windows install has; what it installs is a static binary and
    needs no PowerShell at all.

    Options:
        -Target user|system   Install for you (default) or for all users.
        -System               The same thing as -Target system.
        -Arch amd64|arm64     Which binary to fetch. Detected from this machine by default.
                              macOS has one binary for both.
        -Tag TAG              A published release tag (default: the latest release).
        -Ref TAG              The older name for -Tag.
        -Yes                  Don't ask for confirmation.
        -Help                 Show the options and exit. '--help' works too.
        -Version              The installer's own version. '--version' works too.
        -Release stable|dev   stable (default): the newest full release.
                              dev: the newest release, pre-releases included.
    The Bash installer's spellings work as well, such as --target=system and --yes.

    The options are listed here rather than as parameter help. They belong to the function
    inside, since a script-level param() block breaks the iex one-liner.
.EXAMPLE
    irm https://raw.githubusercontent.com/yottacore/gitsby/main/install.ps1 | iex
.EXAMPLE
    & ([scriptblock]::Create((irm https://raw.githubusercontent.com/yottacore/gitsby/main/install.ps1))) -System -Yes
.NOTES
    Copyright (C) 2026 Jim Collier
    Licensed under The MIT License (MIT). Full text at: https://mit-license.org/
    SPDX-License-Identifier: MIT
    History: at bottom of script.
#>


# Keep the blank line under the shebang and the two above this. Without them the comment help
# binds to the first function rather than the script, and Get-Help on the file shows an
# auto-generated stub instead.
function Install-Gitsby {
    # Attribute lives inside the function, not at file scope: the file is also read as text
    # and evaluated (iex / scriptblock), where a top-level attribute is a parse error.
    [Diagnostics.CodeAnalysis.SuppressMessageAttribute('PSAvoidUsingWriteHost', '', Justification = 'Interactive installer; console text is the point.')]
    [CmdletBinding()]
    param(
        [ValidateSet('user', 'system')][string]$Target,
        [ValidateSet('x64', 'x86_64', 'amd64', 'arm64', 'aarch64')][string]$Arch,
        [switch]$System,
        [switch]$Yes,
        # -Ref was this parameter's name while gitsby was a script installed from a tree. It
        # names a published release now, and the old spelling stays as an alias for good.
        [Alias('Ref')][ValidatePattern('^[A-Za-z0-9._/-]+$')][string]$Tag,
        # No ValidateSet, so a wrong value gets the same message as in the Bash installer.
        [string]$Release,
        [switch]$Help,
        [switch]$Version
    )

    Set-StrictMode -Version Latest
    $ErrorActionPreference = 'Stop'

    # Windows PowerShell 5.1 is what a fresh Windows has, so the one-liner has to work there. It
    # lacks these 3 variables, TLS 1.2 on, and -UseBasicParsing.
    $isPS7 = $PSVersionTable.PSVersion.Major -ge 6
    $onWindows = if ($isPS7) { [bool]$IsWindows } else { $true }
    $onMac = if ($isPS7) { [bool]$IsMacOS } else { $false }
    if (-not $isPS7) {
        # 5.1 offers SSL3 and TLS 1.0 by default, and github.com accepts neither.
        try { [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12 }
        catch { Write-Verbose 'Could not raise the TLS version; the download may fail.' }
    }

    if ($Help) {
        Write-Host ''
        Write-Host 'Usage: install.ps1 [OPTIONS]'
        Write-Host 'Downloads and installs gitsby (with confirmation).'
        Write-Host 'Options:'
        Write-Host '  -Target user|system   Install for you (default) or for all users.'
        Write-Host '  -System               The same thing as -Target system.'
        Write-Host '  -Arch amd64|arm64     Which binary to fetch. Detected from this machine by default.'
        Write-Host '                        macOS has one binary for both.'
        Write-Host '  -Tag TAG              A published release tag (default: the latest release).'
        Write-Host '  -Ref TAG              The older name for -Tag.'
        Write-Host '  -Yes                  Do not ask for confirmation.'
        Write-Host '  -Help                 This.'
        Write-Host "  -Version              The installer's own version."
        Write-Host '  -Release stable|dev   stable (default): the newest full release.'
        Write-Host '                        dev: the newest release, pre-releases included.'
        Write-Host ''
        return
    }
    # The date of the newest History entry below. test.bash holds the two together.
    $installerVersion = '2026-11-24'
    if ($Version) {
        Write-Output "gitsby installer ${installerVersion}"
        return
    }

    $repo = 'yottacore/gitsby'

    # dev once installed a branch tip. A branch has no build, so it means pre-releases now.
    if ($Release -and $Release -notin 'stable', 'dev') {
        throw "-Release takes 'stable' or 'dev' (got '${Release}')."
    }
    $takePre = $Release -eq 'dev'
    if ($takePre -and $Tag) {
        throw '-Release dev and -Tag both pick the release; give one of them.'
    }
    # The tag goes in a download URL, so a path-shaped one walks out of this repo and installs
    # somebody else's binary while the plan on screen still names ours. ValidatePattern admits
    # '..' and a leading '/', so both are checked here. Reads as a harmless version selector,
    # which is exactly why the confirm prompt is no protection.
    function Test-PathTag([string]$name) {
        return ($name -match '(^|/)\.\.(/|$)' -or $name -match '^/' -or $name -match '//')
    }
    if ($Tag -and (Test-PathTag $Tag)) {
        throw "-Tag names a published release, not a path (got '${Tag}')."
    }
    $installSystemWide = $System.IsPresent -or ($Target -eq 'system')

    # Which asset belongs to this machine. Go's own spelling, since that is what the release
    # is named by. Anything else falls through to the SHA256SUMS lookup below, which is the
    # authority on what this release actually published.
    $goOs = if ($onWindows) { 'windows' } elseif ($onMac) { 'darwin' } else { 'linux' }
    # Detection goes in its own variable rather than back in $Arch: assigning to a parameter
    # re-runs its ValidateSet, so an x86 or 32-bit ARM box would die with a binder error
    # instead of being told what this release does publish.
    $archName = if ($Arch) { $Arch } else {
        # RuntimeInformation arrived in .NET Framework 4.7.1, so an older 5.1 box falls back to
        # the environment. Both spellings end up as the same two names below.
        $osArch = try { [string][Runtime.InteropServices.RuntimeInformation]::OSArchitecture }
        catch { [string]$env:PROCESSOR_ARCHITECTURE }
        switch ($osArch) {
            'X64'   { 'amd64' }
            'Arm64' { 'arm64' }
            default { "$_".ToLowerInvariant() }
        }
    }
    # -Arch used to be accepted and ignored, back when the product was one script that ran
    # everywhere. It picks the binary now, so spell the two the release actually publishes.
    $goArch = switch ($archName) {
        { $_ -in 'x64', 'x86_64', 'amd64' } { 'amd64'; break }
        { $_ -in 'arm64', 'aarch64' }       { 'arm64'; break }
        default                             { $archName }
    }
    # One universal binary runs on both Mac CPUs, so there is nothing to pick.
    if ($onMac) {
        if ($Arch) {
            Write-Host ''
            Write-Host "[ The macOS binary runs on both CPUs, so -Arch ${Arch} changes nothing here. ]"
        }
        $goArch = 'universal'
    }
    $asset = "gitsby-${goOs}-${goArch}"
    if ($onWindows) { $asset += '.exe' }

    # Whatever names a release reaches a download URL, so it is checked the same way as a typed tag.
    function Assert-PlainTag([string]$name) {
        if ($name -notmatch '^[A-Za-z0-9._/-]+$' -or (Test-PathTag $name)) { throw "The resolved release tag ('${name}') isn't a plain git tag; aborting." }
    }
    # SHA256SUMS says whether a release has a binary for this platform and what it should hash to,
    # and is fetched before the plan. Every install path is verified.
    function Get-ChecksumText([string]$name) {
        try {
            # GitHub serves SHA256SUMS as application/octet-stream, and Invoke-WebRequest returns
            # .Content as bytes for anything it doesn't consider text. Splitting those into lines
            # matched nothing, so every default install skipped verification and said there was no
            # SHA256SUMS - which wasn't true.
            $body = (Invoke-WebRequest -Uri "https://github.com/${repo}/releases/download/${name}/SHA256SUMS" -UseBasicParsing).Content
            if ($body -is [byte[]]) { return [Text.Encoding]::UTF8.GetString($body) }
            return [string]$body
        } catch { return '' }
    }
    # A binary is an asset named gitsby-<os>-<arch>, for any platform. v2.1.0 and older publish
    # the scripts that came before them, so they don't count. Any platform rather than this one,
    # so every machine is pointed at the same release, and one it leaves out is told what it does
    # publish.
    function Test-GitsbyBinary([string]$sumsText) {
        return [bool]($sumsText -match '(?m)^[0-9a-fA-F]{64}\s+\*?gitsby-\S+\r?$')
    }

    # No -Tag: the newest full release with a gitsby binary, or while none has one, the newest
    # such pre-release. With -Release dev, the newest of either. Its own variable, since
    # assigning to $Tag re-runs its ValidatePattern.
    $tagName = $Tag
    $sums = ''
    $sumsFor = ''
    if (-not $tagName) {
        # releases/latest first: a redirect, so no auth and no rate limit. It never names a
        # pre-release, so dev goes to the list. 7's headers have Location as a property; 5.1's
        # need the indexer. Unreadable is no answer.
        function Read-LocationHeader($response) {
            try {
                $headers = $response.Headers
                if ($headers -is [Collections.IDictionary] -or $headers -is [Collections.Specialized.NameValueCollection]) {
                    return [string]@($headers['Location'])[0]
                }
                return [string]$headers.Location
            } catch { return '' }
        }
        $location = ''
        if (-not $takePre) {
            try {
                # Not Stop. On 5.1 that turns the redirect into an error with no response attached,
                # and only carrying on hands back the 302 itself. 7 throws either way, response and all.
                $resp = Invoke-WebRequest -Uri "https://github.com/${repo}/releases/latest" -MaximumRedirection 0 -UseBasicParsing -ErrorAction SilentlyContinue
                $location = Read-LocationHeader $resp
            } catch {
                if ($_.Exception.PSObject.Properties['Response'] -and $_.Exception.Response) { $location = Read-LocationHeader $_.Exception.Response }
            }
        }
        $noBinary = ''
        if ($location -match '/releases/tag/([^/\s]+)') {
            $tagName = $Matches[1]
            # Scraped from a redirect header, so checked before it reaches a URL.
            Assert-PlainTag $tagName
            $sums = Get-ChecksumText $tagName
            $sumsFor = $tagName
            # A full release with only the old scripts in it. One with no SHA256SUMS at all stays
            # put, for the check below to name.
            if ($sums -and -not (Test-GitsbyBinary $sums)) {
                $noBinary = $tagName
                $tagName = ''
            }
        }
        if (-not $tagName) {
            # The list says what each release published, so one request settles it.
            # releases/latest skips pre-releases, and that is the other case this is for.
            try {
                $releaseList = Invoke-RestMethod -Uri "https://api.github.com/repos/${repo}/releases" -UseBasicParsing
            } catch {
                if ($noBinary) {
                    throw "${noBinary}, the latest full release, has no gitsby binary, and the release list that would name one couldn't be read. GitHub may be unreachable, or rate-limiting this address (60 requests an hour, unauthenticated). A specific release always works: -Tag TAG. ($($_.Exception.Message))"
                }
                throw "Couldn't work out the latest release of ${repo}. GitHub may be unreachable, or rate-limiting this address (60 requests an hour, unauthenticated). A specific release always works: -Tag TAG. ($($_.Exception.Message))"
            }
            # Wrapped only once assigned. 5.1 sends the whole array down the pipeline as one object,
            # so @() around the call made a list of one, and every tag name came out as one tag.
            $releases = @($releaseList)
            $withBinary = @($releases | Where-Object { @($_.assets | Where-Object { [string]$_.name -like 'gitsby-*' }).Count -gt 0 })
            # Highest version wins, not newest listed, so a backported fix isn't taken. A tie keeps the newer listed, which is the first, so only a higher key replaces the best. Not Sort-Object: it isn't stable past 16 items, and 5.1 has no -Stable.
            # Only dev ('any') weighs a full release against a pre-release, and puts it above pre-releases of its own version.
            # The version is the first 3 numbers split at . _ or -, as install.bash's vkey reads it, so v3.1.0.rc1 is a 3.1.0 candidate and v3.0.0.1 doesn't outrank v3.0.0. [version] read the first as nothing and the second as newer. Padded, so it compares as text.
            function Select-NewestRelease([object[]]$list, [string]$kind) {
                $best = $null
                $bestKey = ''
                foreach ($release in $list) {
                    $isPre = [bool]$release.prerelease
                    if (($kind -eq 'full' -and $isPre) -or ($kind -eq 'pre' -and -not $isPre)) { continue }
                    $parts = @(([string]$release.tag_name -replace '^[vV]', '') -split '[._-]')
                    $key = ''
                    foreach ($i in 0..2) {
                        $n = if ($i -lt $parts.Count -and $parts[$i] -match '^0*(\d+)') { $Matches[1] } else { '0' }
                        $key += $n.PadLeft(20, '0')
                    }
                    $key += $(if ($isPre) { '0' } else { '1' })
                    if ([string]::CompareOrdinal($key, $bestKey) -gt 0) { $best = $release; $bestKey = $key }
                }
                $best
            }
            $newestFull = Select-NewestRelease $withBinary 'full'
            $newestPre = Select-NewestRelease $withBinary 'pre'
            $newestAny = Select-NewestRelease $withBinary 'any'
            if ($takePre) {
                if (-not $newestAny) { throw "No release of ${repo} publishes a gitsby binary yet, so there is nothing to install. Build it instead: git clone https://github.com/${repo}.git; cd gitsby/src-go; go build -o gitsby ." }
                $tagName = [string]$newestAny.tag_name
            } elseif ($newestFull) {
                $tagName = [string]$newestFull.tag_name
            } elseif ($newestPre) {
                $tagName = [string]$newestPre.tag_name
                Write-Host ''
                Write-Host "[ No full release has a gitsby binary yet; taking the newest pre-release, ${tagName}. ]"
            } else {
                throw "No release of ${repo} publishes a gitsby binary yet, so there is nothing to install. Build it instead: git clone https://github.com/${repo}.git; cd gitsby/src-go; go build -o gitsby ."
            }
        }
    }
    Assert-PlainTag $tagName

    $base = "https://github.com/${repo}/releases/download/${tagName}"
    if ($sumsFor -ne $tagName) { $sums = Get-ChecksumText $tagName }
    if (-not $sums) {
        throw "Release ${tagName} publishes no SHA256SUMS, so nothing here can be verified. (A release published seconds ago may not be servable yet; try again shortly.)"
    }
    $want = ''
    $published = foreach ($sumLine in ($sums -split "`r?`n")) {
        if ($sumLine -match '^([0-9a-fA-F]{64})\s+\*?(gitsby-\S+)$') {
            if ($Matches[2] -eq $asset) { $want = $Matches[1] }
            $Matches[2] -replace '^gitsby-', '' -replace '\.exe$', ''
        }
    }
    if (-not $want) {
        $alsoRan = if ($published) { " It publishes: $($published -join ', ')." } else { '' }
        throw "Release ${tagName} publishes no gitsby binary for ${goOs}/${goArch}.${alsoRan} Build it for yours instead: git clone https://github.com/${repo}.git; cd gitsby/src-go; go build -o gitsby ."
    }

    # Destination: per-user by default; -System needs elevation (sudo / admin shell).
    if ($onWindows) {
        $destDir = if ($installSystemWide) { Join-Path -Path $env:ProgramFiles -ChildPath 'gitsby' } else { Join-Path -Path $env:LOCALAPPDATA -ChildPath 'Programs/gitsby' }
        $destPath = Join-Path -Path $destDir -ChildPath 'gitsby.exe'
    } else {
        $destDir = if ($installSystemWide) { '/usr/local/bin' } else { Join-Path -Path $HOME -ChildPath '.local/bin' }
        $destPath = Join-Path -Path $destDir -ChildPath 'gitsby'
    }

    # A stored PATH can name the folder as %LOCALAPPDATA%\..., with a trailing slash, or with /
    # in place of \, so entries are trimmed before comparing. %VAR% is expanded only with -expand,
    # for a stored REG_EXPAND_SZ value. Windows leaves it as text in a plain REG_SZ one, and the
    # session PATH has already had whatever expanding it gets, so there it names no folder.
    function Test-OnPath([string]$list, [string]$dir, [bool]$onWindows, [bool]$expand) {
        $tidy = {
            param([string]$entry)
            if ($expand) { $entry = [Environment]::ExpandEnvironmentVariables($entry) }
            $entry = $entry.Trim().Trim('"')
            if ($onWindows) { $entry.Replace('/', '\').TrimEnd('\') } else { $entry.TrimEnd('/') }
        }
        $want = & $tidy $dir
        $sep = if ($onWindows) { ';' } else { ':' }
        foreach ($entry in ($list -split $sep)) {
            if (-not $entry.Trim()) { continue }
            $have = & $tidy $entry
            if (($onWindows -and $have -eq $want) -or $have -ceq $want) { return $true }
        }
        $false
    }

    # Found out here rather than at the copy, after the download. Elevating was passed over:
    # the iex and scriptblock forms have no file to start again as administrator.
    function Test-Writable([string]$dir) {
        $probeDir = $dir
        while ($probeDir -and -not (Test-Path -LiteralPath $probeDir -PathType Container)) { $probeDir = Split-Path -Path $probeDir -Parent }
        if (-not $probeDir) { return $false }
        try {
            $probe = [IO.File]::Create((Join-Path -Path $probeDir -ChildPath ('.gitsby.probe.' + [IO.Path]::GetRandomFileName())), 1, [IO.FileOptions]::DeleteOnClose)
            $probe.Dispose()
            return $true
        } catch { return $false }
    }
    if (-not (Test-Writable $destDir)) {
        if ($installSystemWide) {
            $elevate = if ($onWindows) { 'Run PowerShell as administrator' } else { 'Run it with sudo' }
            throw "Installing for all users needs write access to ${destDir}, which this shell doesn't have. ${elevate}, or install for this account alone, which is the default."
        }
        throw "Can't install to ${destDir}: this account can't write there. Check its owner and permissions."
    }

    Write-Host ''
    Write-Host '[ gitsby installer (PowerShell) ]'
    Write-Host 'This will:'
    Write-Host "  - Download ${asset} (${tagName}) from github.com/${repo}"
    Write-Host '  - Verify it against the release''s published SHA256SUMS'
    if (Test-Path -LiteralPath $destPath) { Write-Host "  - Install it to ${destPath}, replacing the one already there" }
    else { Write-Host "  - Install it to ${destPath}" }
    if (-not (Test-Path -LiteralPath $destDir -PathType Container)) { Write-Host "  - Create ${destDir} (it doesn't exist yet)" }
    # What an earlier install on Windows had to leave behind, because the old copy was running.
    if ($onWindows -and (Test-Path -LiteralPath $destPath) -and (Get-ChildItem -LiteralPath $destDir -Filter 'gitsby.exe.replaced-*' -ErrorAction SilentlyContinue)) {
        Write-Host "  - Remove the old copies an earlier install left in ${destDir}"
    }
    # Windows puts nothing on PATH for you, so without this the install finishes with a program
    # that cannot be run by name. On *nix the destination is a conventional bin dir already.
    if ($onWindows -and -not (Test-OnPath -list $env:PATH -dir $destDir -onWindows $onWindows -expand $false)) {
        $pathScopeLabel = if ($installSystemWide) { 'system' } else { 'account' }
        Write-Host "  - Add ${destDir} to your ${pathScopeLabel} PATH (new shells only; this one is unchanged)"
    }
    Write-Host "  - Run 'gitsby --version' to verify"
    if (-not $Yes) {
        $answer = Read-Host 'Continue? [y/N]'
        # Cast: Read-Host returns AutomationNull at EOF, and -notmatch on that yields an empty
        # (falsy) collection - so a non-tty stdin would sail past the prompt unasked.
        # throw, not exit: 'exit' inside iex or a scriptblock ends the CALLER's session.
        if ("${answer}" -notmatch '^(y|yes)$') { throw 'Aborted.' }
    }

    Write-Host ''
    Write-Host '[ Downloading ... ]'
    # Private random subdirectory, not a predictable name in shared temp.
    $tmpDir = Join-Path -Path ([IO.Path]::GetTempPath()) -ChildPath ([IO.Path]::GetRandomFileName())
    New-Item -ItemType Directory -Path $tmpDir | Out-Null
    try {
        $tmpFile = Join-Path -Path $tmpDir -ChildPath $asset
        try {
            Invoke-WebRequest -Uri "${base}/${asset}" -OutFile $tmpFile -UseBasicParsing
        } catch {
            throw "Couldn't download ${asset} from release ${tagName}. ($($_.Exception.Message))"
        }
        if ((Get-Item -LiteralPath $tmpFile).Length -eq 0) { throw "Downloaded ${asset} is empty; aborting." }
        # A captive portal or a proxy answers with a page, not a binary. It would fail the
        # checksum anyway, but as tampering rather than as the network problem it is.
        # -AsByteStream is 7's spelling of what 5.1 calls -Encoding Byte; each is an error on
        # the other's parser, so the branch is on the version rather than on a try/catch.
        $firstByte = if ($isPS7) { Get-Content -LiteralPath $tmpFile -AsByteStream -TotalCount 1 }
        else { Get-Content -LiteralPath $tmpFile -Encoding Byte -TotalCount 1 }
        if ($firstByte -eq [byte][char]'<') {
            throw 'The download came back as a web page, not a binary - something between here and GitHub is intercepting it.'
        }

        $got = (Get-FileHash -Algorithm SHA256 -LiteralPath $tmpFile).Hash
        # Get-FileHash answers in upper case and SHA256SUMS is written in lower.
        if ($got.ToLowerInvariant() -cne $want.ToLowerInvariant()) { throw "Checksum mismatch for ${asset}; aborting. (Corrupted download or tampering.)" }
        Write-Host '[ Checksum verified. ]'

        Write-Host ''
        Write-Host "[ Installing to ${destPath} ... ]"
        New-Item -ItemType Directory -Force -Path $destDir | Out-Null
        # Staged in the destination folder and renamed over the target, since a move from the temp
        # dir isn't atomic across filesystems and left a truncated exe.
        function Install-Binary([string]$source, [string]$destPath, [bool]$onWindows) {
            $destDir = Split-Path -Parent $destPath
            $staged = Join-Path -Path $destDir -ChildPath ('.gitsby.install.' + [IO.Path]::GetRandomFileName())
            $retired = ''
            try {
                Copy-Item -LiteralPath $source -Destination $staged -Force
                # 755 whatever the umask, the same as the Bash installer.
                if (-not $onWindows) { chmod 755 $staged }
                # Windows will not delete or overwrite a running executable, but it will rename one:
                # move the incumbent aside, then put the new one in its place. What it leaves behind
                # goes at the next install, once nothing is holding it open.
                if ($onWindows -and (Test-Path -LiteralPath $destPath)) {
                    Get-ChildItem -LiteralPath $destDir -Filter 'gitsby.exe.replaced-*' -ErrorAction SilentlyContinue |
                        ForEach-Object { Remove-Item -Force -LiteralPath $_.FullName -ErrorAction SilentlyContinue }
                    $retired = "${destPath}.replaced-" + [IO.Path]::GetRandomFileName()
                    Move-Item -Force -LiteralPath $destPath -Destination $retired
                }
                Move-Item -Force -LiteralPath $staged -Destination $destPath
            } catch {
                $failure = $_
                $stranded = ''
                # The old copy goes back first, since whatever failed the move may fail the cleanup too.
                if ($retired -and (Test-Path -LiteralPath $retired) -and -not (Test-Path -LiteralPath $destPath)) {
                    try { Move-Item -LiteralPath $retired -Destination $destPath }
                    catch { $stranded = " The old copy couldn't be put back either: rename ${retired} to ${destPath}." }
                }
                Remove-Item -Force -LiteralPath $staged -ErrorAction SilentlyContinue
                if ($stranded) { throw "$($failure.Exception.Message)${stranded}" }
                throw $failure
            }
            # Only once the new one is in place. One that's running stays, for the next install.
            if ($retired) { Remove-Item -Force -LiteralPath $retired -ErrorAction SilentlyContinue }
        }
        Install-Binary -source $tmpFile -destPath $destPath -onWindows $onWindows

        Write-Host ''
        Write-Host '[ Verifying ... ]'
        # Two ways to fail here. A binary that can't start at all throws, and one that starts and
        # fails only sets $LASTEXITCODE, which $ErrorActionPreference never sees.
        $startError = ''
        try { & $destPath --version } catch { $startError = $_.Exception.Message }
        if ($startError -or $LASTEXITCODE -ne 0) {
            $how = if ($startError) { $startError } else { "exit ${LASTEXITCODE}" }
            throw "Installed ${destPath}, but it would not run (${how}). The download verified against the release checksum, so this is the binary not being runnable on this machine rather than a bad download."
        }

        # The registry write below tells nobody, so Explorer would keep handing the old PATH to
        # every shell it starts until sign-out. SetEnvironmentVariable sends this itself, but it
        # rewrites an expandable PATH as plain text. SMTO_ABORTIFHUNG with a timeout, so a hung
        # window can't stall the install.
        function Send-EnvironmentChange {
            if (-not ('GitsbyInstall.Win32' -as [type])) {
                Add-Type -Namespace 'GitsbyInstall' -Name 'Win32' -MemberDefinition '[DllImport("user32.dll", SetLastError = true, CharSet = CharSet.Unicode)] public static extern IntPtr SendMessageTimeout(IntPtr hWnd, uint Msg, UIntPtr wParam, string lParam, uint fuFlags, uint uTimeout, out UIntPtr lpdwResult);'
            }
            $result = [UIntPtr]::Zero
            # HWND_BROADCAST, WM_SETTINGCHANGE, SMTO_ABORTIFHUNG.
            $sent = [GitsbyInstall.Win32]::SendMessageTimeout([IntPtr]0xffff, 0x1A, [UIntPtr]::Zero, 'Environment', 2, 5000, [ref]$result)
            if ($sent -eq [IntPtr]::Zero) { throw 'WM_SETTINGCHANGE was not delivered.' }
        }

        # Straight at the registry, since GetEnvironmentVariable expands PATH and writing that
        # back bakes in literals. The kind it had is kept. Windows only, so ';'. Gives the result
        # line's first sentence.
        function Add-StoredPath([string]$keyPath, [string]$destDir, [string]$pathScope) {
            $pathKey = Get-Item -LiteralPath $keyPath
            $stored = [string]$pathKey.GetValue('PATH', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
            $storedKind = if ($stored) { $pathKey.GetValueKind('PATH') } else { $null }
            if (Test-OnPath -list $stored -dir $destDir -onWindows $true -expand ($storedKind -eq [Microsoft.Win32.RegistryValueKind]::ExpandString)) {
                return "${destDir} is already on your ${pathScope} PATH."
            }
            $joined = if ([string]::IsNullOrEmpty($stored)) { $destDir } else { $stored.TrimEnd(';') + ';' + $destDir }
            if (-not $stored) {
                $storedKind = if ($joined -match '%') { [Microsoft.Win32.RegistryValueKind]::ExpandString } else { [Microsoft.Win32.RegistryValueKind]::String }
            }
            Set-ItemProperty -LiteralPath $keyPath -Name 'PATH' -Value $joined -Type $storedKind
            "Added ${destDir} to your ${pathScope} PATH."
        }

        $pathSep = [IO.Path]::PathSeparator
        if (-not (Test-OnPath -list $env:PATH -dir $destDir -onWindows $onWindows -expand $false)) {
            if ($onWindows) {
                # Persist it, as promised in the plan. Same word as the plan's.
                $pathScope = if ($installSystemWide) { 'system' } else { 'account' }
                $pathKeyPath = if ($installSystemWide) { 'HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager\Environment' } else { 'HKCU:\Environment' }
                try {
                    $what = Add-StoredPath -keyPath $pathKeyPath -destDir $destDir -pathScope $pathScope
                    $env:PATH = $env:PATH.TrimEnd($pathSep) + $pathSep + $destDir
                } catch {
                    Write-Host "Note: Couldn't update PATH ($($_.Exception.Message)). Add ${destDir} to it to run 'gitsby' by name."
                    $pathScope = ''
                }
                if ($pathScope) {
                    # Sent even when the registry already had it, since an install by an older
                    # copy of this script never told Explorer.
                    $told = $true
                    try { Send-EnvironmentChange } catch { $told = $false }
                    $next = if ($told) { 'Open a new shell to pick it up.' } else { 'Sign out and back in to pick it up.' }
                    Write-Host "[ ${what} ${next} ]"
                }
            } else {
                Write-Host "Note: ${destDir} isn't on your PATH; add it in your shell profile."
            }
        }
        Write-Host ''
        Write-Host '[ Done. ]'
        Write-Host ''
    } finally {
        ## LiteralPath, like every other removal in the tree: the temp path is ours, but a bracket
        ## anywhere in it would otherwise be read as a wildcard rather than as a character.
        ## Only a real folder right under the temp folder, so a link or a stray path goes nowhere.
        if ($tmpDir -and $tmpDir -notmatch '\.\.' -and (Test-Path -LiteralPath $tmpDir -PathType Container)) {
            $tmpItem = Get-Item -LiteralPath $tmpDir -Force
            ## Both spelled by Get-Item, so a short 8.3 temp path compares the same on each side.
            $tmpRoot = (Get-Item -LiteralPath ([IO.Path]::GetTempPath()) -Force).FullName.TrimEnd('\', '/')
            if (-not ($tmpItem.Attributes -band [IO.FileAttributes]::ReparsePoint) -and $tmpItem.Parent.FullName.TrimEnd('\', '/') -eq $tmpRoot) {
                Remove-Item -LiteralPath $tmpDir -Recurse -Force
            } else { Write-Warning "Left the temp folder in place, since it isn't one this installer made: $tmpDir" }
        }
    }
}

# A function, not top-level script text: 'iex' evaluates a top-level param() block in the
# caller's scope, where [ValidateSet] validates against its own empty default and dies before
# anything runs - so the documented one-liner never worked. Splatting $args keeps every
# documented shape binding: -Tag after the scriptblock form, and pwsh -File install.ps1 -Yes.
try {
    # '--help' is what the README documents for both installers, and what anyone types out of
    # habit. PowerShell's binder would only ever report it as a parameter nobody has heard of.
    if (@($args) | Where-Object { $_ -in '--help', '-h', '/?', '-?' }) { Install-Gitsby -Help }
    else {
        # The Bash installer's long options, with the value joined by '=' or apart. In a child
        # scope, since under iex a variable set at this level is set in the caller's session.
        & {
            $named = @{}
            $rest = @()
            for ($i = 0; $i -lt $args.Count; $i++) {
                $word = $args[$i]
                if ($word -is [string] -and $word -match '^--(target|arch|tag|ref|release)(=(.*))?$') {
                    $name = $Matches[1]
                    if ($Matches[2]) { $named[$name] = $Matches[3] }
                    elseif ($i + 1 -lt $args.Count) { $i++; $named[$name] = [string]$args[$i] }
                    else { throw "--${name} needs a value." }
                } elseif ($word -is [string] -and $word -match '^--(system|yes|version)$') {
                    $named[$Matches[1]] = $true
                } else {
                    $rest += $word
                }
            }
            Install-Gitsby @named @rest
        } @args
    }
} catch {
    # From a file: report and exit nonzero, or a binding error leaves exit 0. As text (iex):
    # rethrow, since 'exit' ends the session, and PowerShell prints the error.
    [Console]::Error.WriteLine('')
    if ($PSCommandPath) {
        [Console]::Error.WriteLine("install.ps1: $($_.Exception.Message)")
        [Console]::Error.WriteLine('')
        exit 1
    }
    throw
}


# History:
#   - 20260722 JC: Created.
#   - 20260724 JC: Latest-release lookup via the releases/latest redirect (API scrape
#     is now the rate-limited fallback); random private temp dir; shebang sanity check;
#     release-asset downloads verify against a SHA256SUMS asset when published; named
#     parameters throughout; trailing blank line.
#   - 20260727 JC: Options now spelled -Release, -Target and -Arch, to match the other
#     installers. -System and -Ref still work.
#   - 20260727 JC: Body wrapped in a function: as top-level text the param() block never
#     bound (its ValidateSet validated its own empty default and died), a decline ended the
#     caller's session, and StrictMode leaked into it. Refuses at EOF instead of proceeding.
#     PowerShell 7 is now checked before anything reads $IsWindows.
#   - 20260728 JC: The failed-download message names '-Release dev', like install.bash's does. It used to send you to the Bash installer, which resolves the same stale release and fails the same way.
#   - 20260731 JC: SHA256SUMS is decoded from bytes before it's read. GitHub serves it as
#     octet-stream, so the response body arrived as a byte array and no checksum was ever
#     found - the default install path had been unverified since the check was added.
#   - 20260819 JC: Installs the binary for this platform, as gitsby.exe on Windows. -Arch is
#     real (it picks the asset) and -Ref is now -Tag, naming a release rather than any git
#     ref. -Release is bound only to explain itself. Every route is a release asset now, so
#     every route is verified and the unverified branch of the plan no longer exists.
#     SHA256SUMS is fetched before the plan is printed, because it is what says whether this
#     platform has a binary at all - and it names the ones that do when this one doesn't.
#   - 20260819 JC: Detection no longer lands back in -Arch and -Tag. Assigning to a parameter
#     re-runs its own validation, so an x86 box and a malformed scraped tag each died in the
#     binder instead of reaching the message written for them. PATH is now read raw from the
#     registry before it is rewritten - the expanded copy would have baked %USERPROFILE%-style
#     entries in as literals, for good, on a PATH we only meant to append to.
#   - 20260819 JC: Runs on Windows PowerShell 5.1: the three platform variables get a fallback,
#     TLS 1.2 is switched on, every web request asks for basic parsing, and the byte read is
#     spelled the way each version spells it. A fresh Windows box has 5.1 and nothing else, so
#     the documented one-liner could not work on the machine most likely to be running it.
#   - 20260819 JC: -Help, and '--help' with it - the README documented an option that did not
#     exist. The verification step reads $LASTEXITCODE, which nothing did: a native command's
#     nonzero exit does not trip $ErrorActionPreference, so a binary that would not run at all
#     was reported as installed. The binary is staged in the destination directory and renamed
#     over the target, since a move from the system temp is only atomic within one filesystem.
#   - 20260819 JC: The release fallback is one. Both routes asked releases/latest, which is
#     defined as the newest release that is NOT a pre-release - so on a repo whose newest
#     publication is one, the fallback failed exactly as the primary had, and blamed rate
#     limiting for it.
#   - 20260915 JC: The latest release is found on Windows PowerShell 5.1. There the redirect
#     came back as an error with no response, and the list behind it arrived as one item, so
#     every tag name made one tag. A system install that can't write its folder is refused
#     before the plan. The comment help lists the options, the Bash installer's long options
#     work, and a binary that can't start gets the "would not run" message. -Help lists -Ref,
#     errors have a blank line either side, and the plan says when it replaces a copy.
#   - 20260928 JC: A tag read from the release redirect gets the same path check as a typed
#     one. A user install checks it can write its folder before the plan. The binary is
#     installed 755 whatever the umask. The plan says when it creates the folder, and when it
#     clears copies an earlier install left behind.
#   - 20261003 JC: A Mac takes gitsby-darwin-universal, one binary for both CPUs, in place of
#     one per CPU. -Arch there is noted and changes nothing.
#   - 20261003 JC: With no -Tag, the newest full release that publishes a gitsby binary, or
#     while none does, the newest pre-release that does. v2.1.0 publishes only the old
#     scripts, so until 3.0.0 the install line found nothing to install. releases/latest is
#     still asked first, and the release list only when its SHA256SUMS names no binary.
#   - 20261106 JC: The temp folder is removed only when it's a real folder right under the
#     temp folder, and otherwise left with a warning.
#   - 20261107 JC: The build-it-yourself message no longer claims there is nothing for go build to fetch.
#   - 20261119 JC: An upgrade on Windows that can't put the new gitsby.exe in place puts the old one
#     back, rather than leaving none. The old copy is deleted only once the new one is in.
#   - 20261120 JC: A PATH that already names the folder as %LOCALAPPDATA%\..., or with a trailing
#     slash, is seen as having it, so no second entry goes in and the result says it was already
#     there. The plan and the result both call the scopes account and system.
#   - 20261120 JC: -Version prints the installer's own version, the date of its newest change.
#     The copyright line is plain ASCII, like the rest of the file.
#   - 20261120 JC: -Release dev takes the newest release, pre-releases included. It was refused,
#     since it once meant a branch tip.
#   - 20261122 JC: With no -Tag, a release's version is its first 3 numbers, as install.bash reads
#     it, so a tag with a dot suffix or a 4th number picks the same release in both. A %VAR% PATH
#     entry counts only in a stored REG_EXPAND_SZ value, the one place Windows expands it.
#   - 20261122 JC: The stored PATH update is its own function, Add-StoredPath, so the already-on
#     result line is checked off Windows too.
#   - 20261124 JC: The PATH note starts with a capital after its label.
