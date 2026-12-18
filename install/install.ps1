# SPDX-License-Identifier: MIT
#
# AgentBell installer for Windows (SPEC-Distribution-001 D9, D10, D11).
#
#   irm https://raw.githubusercontent.com/astro05/AgentBell/main/install/install.ps1 | iex
#
# Options, as parameters of the downloaded script or, for the piped one-liner, as variables:
#   -Version vX.Y.Z    AGENTBELL_VERSION          install that release (default: the latest)
#   -InstallDir DIR    AGENTBELL_INSTALL_DIR      install into DIR (default: %LOCALAPPDATA%\Programs\agentbell)
#   -NoModifyPath      AGENTBELL_NO_MODIFY_PATH=1   don't add DIR to the user Path
#   -NoSetup           AGENTBELL_NO_SETUP=1         don't offer to run 'agentbell setup'
#   -Uninstall         AGENTBELL_UNINSTALL=1        remove AgentBell's hooks, files, program and Path entry
#
# It needs no admin rights, checks the download's SHA-256 against the release's checksums.txt,
# and never puts an unchecked file in place. Exit codes: 0 ok, 1 failure, 2 bad option.

function Invoke-AgentBellInstaller {
    param([string[]]$Arguments)

    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue' # Windows PowerShell 5.1 downloads slowly with a progress bar

    function Write-Step([string]$Text) { [Console]::Error.WriteLine("agentbell installer: $Text") }
    function Exit-Installer([string]$Code, [string]$Text) {
        Write-Step "$Text ($Code)"
        throw "AGENTBELL_EXIT_1"
    }

    $base = if ($env:AGENTBELL_DOWNLOAD_BASE) { $env:AGENTBELL_DOWNLOAD_BASE.TrimEnd('/') } else { 'https://github.com/astro05/AgentBell/releases' }
    $version = $env:AGENTBELL_VERSION
    $installDir = $env:AGENTBELL_INSTALL_DIR
    $modifyPath = $env:AGENTBELL_NO_MODIFY_PATH -ne '1'
    $offerSetup = $env:AGENTBELL_NO_SETUP -ne '1'
    $uninstall = $env:AGENTBELL_UNINSTALL -eq '1'
    # The registry key under HKCU that holds the user Path; tests give a key of their own.
    $pathKey = if ($env:AGENTBELL_PATH_KEY) { $env:AGENTBELL_PATH_KEY } else { 'Environment' }

    for ($i = 0; $i -lt $Arguments.Count; $i++) {
        switch -Regex ($Arguments[$i]) {
            '^-(-)?version$' {
                if ($i + 1 -ge $Arguments.Count) { Write-Step '-Version needs a release tag, like v1.2.3 (E_USAGE)'; throw 'AGENTBELL_EXIT_2' }
                $version = $Arguments[++$i]
            }
            '^-(-)?installdir$' {
                if ($i + 1 -ge $Arguments.Count) { Write-Step '-InstallDir needs a folder (E_USAGE)'; throw 'AGENTBELL_EXIT_2' }
                $installDir = $Arguments[++$i]
            }
            '^-(-)?nomodifypath$' { $modifyPath = $false }
            '^-(-)?nosetup$' { $offerSetup = $false }
            '^-(-)?uninstall$' { $uninstall = $true }
            default {
                Write-Step "unknown option: $($Arguments[$i]) (E_USAGE)"
                Write-Step 'Options: -Version vX.Y.Z, -InstallDir DIR, -NoModifyPath, -NoSetup, -Uninstall'
                throw 'AGENTBELL_EXIT_2'
            }
        }
    }
    if ($version -and $version -notmatch '^v\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$') {
        Write-Step "-Version $version is not a release tag like v1.2.3 (E_USAGE)"
        throw 'AGENTBELL_EXIT_2'
    }
    if (-not $installDir) { $installDir = Join-Path $env:LOCALAPPDATA 'Programs\agentbell' }
    $installDir = $installDir.TrimEnd('\')
    $exe = Join-Path $installDir 'agentbell.exe'

    # The user Path, read and written as it is stored: %VAR% entries stay unexpanded, and the
    # value keeps its type (REG_EXPAND_SZ for a new one).
    function Get-UserPath {
        $key = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey($pathKey)
        try {
            $raw = [string]$key.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
            $kind = [Microsoft.Win32.RegistryValueKind]::ExpandString
            if ($key.GetValueNames() -contains 'Path') { $kind = $key.GetValueKind('Path') }
            return @{ Raw = $raw; Kind = $kind }
        } finally { $key.Close() }
    }
    function Write-UserPath([string]$Raw, $Kind) {
        $key = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey($pathKey)
        try { $key.SetValue('Path', $Raw, $Kind) } finally { $key.Close() }
        if ($pathKey -eq 'Environment') {
            # Tell running programs (Explorer, new terminals) that the environment changed.
            if (-not ('AgentBell.Broadcast' -as [type])) {
                Add-Type -Namespace AgentBell -Name Broadcast -MemberDefinition @'
[DllImport("user32.dll", SetLastError = true, CharSet = CharSet.Unicode)]
public static extern System.IntPtr SendMessageTimeout(System.IntPtr hWnd, uint Msg, System.UIntPtr wParam, string lParam, uint fuFlags, uint uTimeout, out System.UIntPtr lpdwResult);
'@
            }
            $result = [UIntPtr]::Zero
            [void][AgentBell.Broadcast]::SendMessageTimeout([IntPtr]0xffff, 0x1A, [UIntPtr]::Zero, 'Environment', 2, 5000, [ref]$result)
        }
    }
    function Test-SameFolder([string]$A, [string]$B) { $A.TrimEnd('\') -ieq $B.TrimEnd('\') }

    if ($uninstall) {
        if (Test-Path -LiteralPath $exe) {
            & $exe uninstall --all --purge --yes
            if ($LASTEXITCODE -ne 0) { Write-Step "'agentbell uninstall' failed; the program is removed anyway" }
            # Windows keeps the file of a running program: a Hook's notify ends within seconds, a
            # Tray that didn't stop doesn't (SPEC-Distribution-001 D18).
            for ($try = 1; $try -le 5; $try++) {
                try { Remove-Item -LiteralPath $exe -Force; break } catch {
                    if ($try -eq 5) {
                        Exit-Installer 'E_IN_USE' 'agentbell.exe is in use; close the AgentBell tray (agentbell tray --stop) and run this again'
                    }
                    Start-Sleep -Milliseconds 500
                }
            }
        }
        if (Test-Path -LiteralPath $installDir) {
            try { Remove-Item -LiteralPath $installDir -Recurse -Force } catch {
                Exit-Installer 'E_PERMISSION' "can't remove $installDir (is agentbell still running?): $($_.Exception.Message)"
            }
        }
        $path = Get-UserPath
        $entries = @($path.Raw -split ';' | Where-Object { $_ -ne '' })
        $kept = @($entries | Where-Object { -not (Test-SameFolder $_ $installDir) })
        if ($kept.Count -ne $entries.Count) { Write-UserPath ($kept -join ';') $path.Kind }
        [Console]::Out.WriteLine("AgentBell removed from $installDir")
        return
    }

    # The platform: x64 PowerShell on an ARM64 machine still gets the arm64 build.
    $onWindows = [Environment]::OSVersion.Platform -eq [PlatformID]::Win32NT
    $cpu = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
    $arch = switch ($cpu) { 'AMD64' { 'amd64' } 'ARM64' { 'arm64' } default { '' } }
    if (-not $onWindows -or -not $arch) {
        Exit-Installer 'E_UNSUPPORTED_PLATFORM' "this is $cpu; AgentBell runs on linux/amd64, linux/arm64, darwin/amd64, darwin/arm64, windows/amd64, windows/arm64 (on macOS and Linux use install.sh)"
    }
    $asset = "agentbell_windows_$arch.zip"

    # Windows PowerShell 5.1 may still offer only TLS 1.0 (EC-14).
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

    $url = if ($version) { "$base/download/$version" } else { "$base/latest/download" }
    $tmp = Join-Path ([IO.Path]::GetTempPath()) ('agentbell-install-' + [Guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $tmp | Out-Null
    try {
        function Get-Download([string]$From, [string]$To) {
            try {
                Invoke-WebRequest -Uri $From -OutFile $To -UseBasicParsing -TimeoutSec 120 -UserAgent 'agentbell-installer'
            } catch {
                $status = 0
                if ($_.Exception.Response) { $status = [int]$_.Exception.Response.StatusCode }
                if ($status -eq 404) {
                    $release = if ($version) { $version } else { 'latest' }
                    Exit-Installer 'E_RELEASE_NOT_FOUND' "there is no $release release with $(Split-Path -Leaf $From) ($From)"
                }
                Exit-Installer 'E_NETWORK' "can't download ${From}: $($_.Exception.Message)"
            }
        }
        Write-Step "downloading $asset"
        $archive = Join-Path $tmp $asset
        Get-Download "$url/$asset" $archive
        Get-Download "$url/checksums.txt" (Join-Path $tmp 'checksums.txt')

        $expected = ''
        foreach ($line in Get-Content -LiteralPath (Join-Path $tmp 'checksums.txt')) {
            $fields = $line -split '\s+'
            if ($fields.Count -ge 2 -and $fields[1].TrimStart('*') -eq $asset) { $expected = $fields[0].ToLowerInvariant(); break }
        }
        if (-not $expected) { Exit-Installer 'E_CHECKSUM' "checksums.txt has no line for $asset; nothing was installed" }
        $actual = (Get-FileHash -Algorithm SHA256 -LiteralPath $archive).Hash.ToLowerInvariant()
        if ($actual -ne $expected) { Exit-Installer 'E_CHECKSUM' "$asset has SHA-256 $actual, but checksums.txt says $expected; nothing was installed" }

        $unpacked = Join-Path $tmp 'x'
        try { Expand-Archive -LiteralPath $archive -DestinationPath $unpacked -Force } catch {
            Exit-Installer 'E_ARCHIVE' "$asset is damaged: $($_.Exception.Message)"
        }
        $fresh = Join-Path $unpacked 'agentbell.exe'
        if (-not (Test-Path -LiteralPath $fresh)) { Exit-Installer 'E_ARCHIVE' "$asset holds no agentbell.exe" }
        $installed = if ($version) { $version.TrimStart('v') } else { '' }
        if (-not $installed) {
            # "agentbell 1.2.3 (commit, date, os/arch)": the release that "latest" was.
            $words = "$(& $fresh version 2>$null)" -split ' '
            if ($LASTEXITCODE -ne 0 -or $words.Count -lt 2) { Exit-Installer 'E_ARCHIVE' "the downloaded agentbell.exe doesn't run here" }
            $installed = $words[1]
        }

        # Into place last. A running agentbell.exe (a Hook) can be renamed but not replaced: it
        # moves aside to agentbell.exe.old, which AgentBell deletes at its next start (EC-05).
        try {
            New-Item -ItemType Directory -Force -Path $installDir | Out-Null
            $old = "$exe.old"
            if (Test-Path -LiteralPath $old) { Remove-Item -LiteralPath $old -Force -ErrorAction SilentlyContinue }
            if (Test-Path -LiteralPath $exe) { Move-Item -LiteralPath $exe -Destination $old -Force }
            Move-Item -LiteralPath $fresh -Destination $exe -Force
            if (Test-Path -LiteralPath $old) { Remove-Item -LiteralPath $old -Force -ErrorAction SilentlyContinue }
        } catch {
            Exit-Installer 'E_PERMISSION' "can't put agentbell.exe in ${installDir}: $($_.Exception.Message)"
        }
    } finally {
        Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
    }

    if ($modifyPath) {
        $path = Get-UserPath
        $entries = @($path.Raw -split ';' | Where-Object { $_ -ne '' })
        if (-not ($entries | Where-Object { Test-SameFolder $_ $installDir })) {
            Write-UserPath ((@($entries) + $installDir) -join ';') $path.Kind
            Write-Step "added $installDir to your user Path; new terminals will find agentbell"
        }
        if (-not (($env:Path -split ';') | Where-Object { $_ -and (Test-SameFolder $_ $installDir) })) {
            $env:Path = ($env:Path.TrimEnd(';') + ';' + $installDir)
        }
    } else {
        Write-Step "$installDir is not added to your Path; agentbell is at $exe"
    }

    [Console]::Out.WriteLine("AgentBell $installed installed to $exe")

    if ($offerSetup) {
        if ([Environment]::UserInteractive -and -not [Console]::IsInputRedirected) {
            $answer = Read-Host 'Set up AgentBell for your agents now? [Y/n]'
            if ($answer -match '^(y|yes)?$') { & $exe setup } else { Write-Step 'Run: agentbell setup' }
        } else {
            Write-Step 'Run: agentbell setup'
        }
    }
}

$agentbellExit = 0
try {
    Invoke-AgentBellInstaller -Arguments $args
} catch {
    if ("$($_.Exception.Message)" -match '^AGENTBELL_EXIT_(\d)$') {
        $agentbellExit = [int]$Matches[1]
    } else {
        [Console]::Error.WriteLine("agentbell installer: $($_.Exception.Message) (E_INTERNAL)")
        $agentbellExit = 1
    }
}
if ($MyInvocation.MyCommand.Path) {
    exit $agentbellExit # the downloaded script, run with -File
}
$global:LASTEXITCODE = $agentbellExit # piped into iex: the session stays open
