<#
.SYNOPSIS
    Tash installer for Windows (PowerShell 5.1 or newer).

.DESCRIPTION
    Installs the Tash terminal dashboard for the current user, records
    acceptance of the Tash Terms & Conditions, creates the TASH_HOME and PATH
    environment values, and installs Tailscale and Go when they are missing.

    The installer either uses a local artifact (the tash.exe or portable zip
    shipped next to this script, or -Artifact PATH) or downloads the portable
    archive for this architecture from the GitHub release, verifying SHA-256
    against the release SHA256SUMS.

.PARAMETER Version
    Tash release version to install (default 1.2.1 or $env:TASH_VERSION).

.PARAMETER InstallDir
    Destination folder for tash.exe (default %LOCALAPPDATA%\Programs\Tash).

.PARAMETER Artifact
    Optional local tash.exe, portable .zip, or folder containing tash.exe.

.PARAMETER HomeDir
    Value for the TASH_HOME environment variable (default existing TASH_HOME
    or %APPDATA%\Tash).

.PARAMETER AcceptTerms
    Accept the Tash Terms & Conditions non-interactively. Without this switch
    the installer asks and aborts unless you explicitly answer yes.

.PARAMETER SkipTailscale
    Do not try to install Tailscale when it is missing.

.PARAMETER SkipGo
    Do not try to install the Go toolchain when it is missing.

.PARAMETER NoPath
    Do not add the install folder to the user PATH.

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File .\install.ps1 -AcceptTerms

.EXAMPLE
    .\install.cmd -Artifact .\tash_windows_amd64.exe -AcceptTerms -SkipTailscale -SkipGo
#>
[CmdletBinding()]
param(
    [string]$Version = "",
    [string]$InstallDir = "",
    [string]$Artifact = "",
    [string]$HomeDir = "",
    [switch]$AcceptTerms,
    [switch]$SkipTailscale,
    [switch]$SkipGo,
    [switch]$NoPath
)

$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"
try { [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12 } catch { }

$Repo = "https://github.com/nypryt/Tash"
$TermsUrl = "$Repo/blob/main/TERMS.md"
if (-not $Version) {
    if ($env:TASH_VERSION) { $Version = $env:TASH_VERSION } else { $Version = "1.2.1" }
}
if (-not $InstallDir) { $InstallDir = Join-Path $env:LOCALAPPDATA "Programs\Tash" }
$ReleaseBase = "$Repo/releases/download/v$Version"

function Write-Step([string]$msg) { Write-Host "==> $msg" -ForegroundColor Cyan }
function Write-Warn([string]$msg) { Write-Host "warning: $msg" -ForegroundColor Yellow }

function Get-RemoteFile([string]$url, [string]$dest) {
    Write-Host "    GET $url"
    Invoke-WebRequest -Uri $url -OutFile $dest -UseBasicParsing
}

function Get-Sha256([string]$path) {
    (Get-FileHash -Algorithm SHA256 -LiteralPath $path).Hash.ToLowerInvariant()
}

function Assert-Checksum([string]$file, [string]$sumsFile) {
    $name = Split-Path -Leaf $file
    $line = $null
    foreach ($l in (Get-Content -LiteralPath $sumsFile)) {
        $trim = $l.Trim()
        if (-not $trim) { continue }
        $parts = $trim -split '\s+'
        if ($parts.Count -ge 2) {
            $listed = $parts[1].TrimStart('*')
            if ($listed -ieq $name) { $line = $parts[0].ToLowerInvariant(); break }
        }
    }
    if (-not $line) { throw "SHA256SUMS has no entry for $name" }
    $actual = Get-Sha256 $file
    if ($actual -ne $line) {
        throw "Checksum mismatch for $name`n  expected $line`n  actual   $actual"
    }
    Write-Host "    SHA-256 OK  $name"
}

function Resolve-Artifact([string]$arch, [string]$workDir) {
    if ($Artifact) {
        if (-not (Test-Path -LiteralPath $Artifact)) { throw "Artifact not found: $Artifact" }
        $item = Get-Item -LiteralPath $Artifact
        if ($item.PSIsContainer) {
            $cand = Join-Path $item.FullName "tash.exe"
            if (-not (Test-Path -LiteralPath $cand)) { throw "No tash.exe found in folder $($item.FullName)" }
            return @{ Binary = $cand; SourceDir = $item.FullName }
        }
        $sums = Join-Path $item.DirectoryName "SHA256SUMS"
        if ($item.Extension -ieq ".zip") {
            if (Test-Path -LiteralPath $sums) { Assert-Checksum $item.FullName $sums }
            $dest = Join-Path $workDir "extract"
            Expand-Archive -LiteralPath $item.FullName -DestinationPath $dest -Force
            $cand = Get-ChildItem -LiteralPath $dest -Recurse -Filter "tash.exe" -File | Select-Object -First 1
            if (-not $cand) { throw "No tash.exe found inside $($item.FullName)" }
            return @{ Binary = $cand.FullName; SourceDir = $cand.DirectoryName }
        }
        if ($item.Extension -ine ".exe") { throw "Unsupported artifact type: $($item.FullName) (expected .exe, .zip or a folder)" }
        if (Test-Path -LiteralPath $sums) { Assert-Checksum $item.FullName $sums }
        return @{ Binary = $item.FullName; SourceDir = $item.DirectoryName }
    }

    # A binary or portable folder sitting next to this script is used directly.
    $localNames = @("tash_windows_$arch.exe", "tash.exe")
    foreach ($name in $localNames) {
        $cand = Join-Path $PSScriptRoot $name
        if (Test-Path -LiteralPath $cand) {
            $sums = Join-Path $PSScriptRoot "SHA256SUMS"
            if (Test-Path -LiteralPath $sums) { Assert-Checksum $cand $sums }
            return @{ Binary = $cand; SourceDir = $PSScriptRoot }
        }
    }

    # Otherwise download the portable archive from the GitHub release.
    $asset = "tash_${Version}_windows_${arch}_portable.zip"
    $zipPath = Join-Path $workDir $asset
    Write-Step "Downloading $asset"
    Get-RemoteFile "$ReleaseBase/$asset" $zipPath
    $sumsPath = Join-Path $workDir "SHA256SUMS"
    Get-RemoteFile "$ReleaseBase/SHA256SUMS" $sumsPath
    Assert-Checksum $zipPath $sumsPath
    $dest = Join-Path $workDir "extract"
    Expand-Archive -LiteralPath $zipPath -DestinationPath $dest -Force
    $cand = Get-ChildItem -LiteralPath $dest -Recurse -Filter "tash.exe" -File | Select-Object -First 1
    if (-not $cand) { throw "No tash.exe found inside $asset" }
    return @{ Binary = $cand.FullName; SourceDir = $cand.DirectoryName }
}

function Add-UserPath([string]$dir) {
    $dir = $dir.TrimEnd('\')
    $cur = [Environment]::GetEnvironmentVariable("Path", "User")
    if ($null -eq $cur) { $cur = "" }
    $parts = @($cur -split ';' | Where-Object { $_ -and $_.Trim() })
    $found = $false
    foreach ($p in $parts) {
        if ($p.Trim().TrimEnd('\') -ieq $dir) { $found = $true; break }
    }
    if (-not $found) {
        $new = (@($parts) + $dir) -join ';'
        [Environment]::SetEnvironmentVariable("Path", $new, "User")
    }
    $procParts = @($env:Path -split ';' | Where-Object { $_ -and $_.Trim() })
    $inProc = $false
    foreach ($p in $procParts) {
        if ($p.Trim().TrimEnd('\') -ieq $dir) { $inProc = $true; break }
    }
    if (-not $inProc) { $env:Path = "$dir;$env:Path" }
}

function Add-ProcessPath([string]$dir) {
    if (-not (Test-Path -LiteralPath $dir)) { return }
    $clean = $dir.TrimEnd('\')
    foreach ($p in ($env:Path -split ';')) {
        if ($p.Trim().TrimEnd('\') -ieq $clean) { return }
    }
    $env:Path = "$clean;$env:Path"
}

function Test-CommandExists([string]$name) {
    return $null -ne (Get-Command $name -ErrorAction SilentlyContinue)
}

# --- Detect platform --------------------------------------------------------

if ($env:PROCESSOR_ARCHITEW6432) { $archRaw = $env:PROCESSOR_ARCHITEW6432 } else { $archRaw = $env:PROCESSOR_ARCHITECTURE }
switch ($archRaw.ToUpperInvariant()) {
    "AMD64" { $arch = "amd64" }
    "ARM64" { $arch = "arm64" }
    "X86"   { $arch = "386" }
    default { throw "Unsupported processor architecture: $archRaw" }
}

if ($env:TASH_HOME) { $TashHome = $env:TASH_HOME }
elseif ($env:APPDATA) { $TashHome = Join-Path $env:APPDATA "Tash" }
else { $TashHome = Join-Path $HOME "Tash" }
if ($HomeDir) { $TashHome = $HomeDir }

Write-Host ""
Write-Host "Tash $Version installer" -ForegroundColor White
Write-Host "Nypr Studioz  ·  $Repo"
Write-Host "Target: windows-$arch   Install folder: $InstallDir"
Write-Host ""

# --- Terms & Conditions (required before anything is changed) ---------------

Write-Host "Tash is free software under the Apache License 2.0, but it comes with a" -ForegroundColor Gray
Write-Host "Terms & Conditions that include a warranty disclaimer and a limitation of" -ForegroundColor Gray
Write-Host "liability: Nypr Studioz, Opencode and Nypr are not responsible for damage" -ForegroundColor Gray
Write-Host "arising from installing or using Tash." -ForegroundColor Gray
Write-Host "Read the full text: $TermsUrl" -ForegroundColor Gray
Write-Host "It is also embedded in Tash: run 'tash terms' at any time." -ForegroundColor Gray
Write-Host ""
if (-not $AcceptTerms) {
    $answer = Read-Host "Do you accept the Tash Terms & Conditions? Type YES to accept"
    if ($null -eq $answer -or $answer.Trim() -notmatch '^(?i)yes$') {
        Write-Host "Installation cancelled: the Tash Terms & Conditions must be accepted." -ForegroundColor Red
        exit 1
    }
    Write-Host "Terms accepted." -ForegroundColor Green
} else {
    Write-Host "Terms accepted (-AcceptTerms)." -ForegroundColor Green
}
Write-Host ""

$workDir = Join-Path ([IO.Path]::GetTempPath()) ("tash-install-" + [Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $workDir | Out-Null
try {
    # --- Get and install the binary -----------------------------------------
    $resolved = Resolve-Artifact $arch $workDir
    Write-Step "Installing Tash to $InstallDir"
    New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    $targetExe = Join-Path $InstallDir "tash.exe"
    if ([IO.Path]::GetFullPath($resolved.Binary) -ine [IO.Path]::GetFullPath($targetExe)) {
        Copy-Item -LiteralPath $resolved.Binary -Destination $targetExe -Force
    }
    foreach ($doc in @("README.md", "LICENSE", "NOTICE", "TERMS.md")) {
        $src = Join-Path $resolved.SourceDir $doc
        if (Test-Path -LiteralPath $src) { Copy-Item -LiteralPath $src -Destination (Join-Path $InstallDir $doc) -Force }
    }

    $installed = & $targetExe version --short 2>$null
    if ($LASTEXITCODE -ne 0) { throw "Installed tash.exe did not run (exit $LASTEXITCODE)" }
    Write-Host "    Installed: $installed"

    # --- Environment values --------------------------------------------------
    New-Item -ItemType Directory -Force -Path $TashHome | Out-Null
    $env:TASH_HOME = $TashHome
    [Environment]::SetEnvironmentVariable("TASH_HOME", $TashHome, "User")
    Write-Step "TASH_HOME = $TashHome (user environment)"
    if (-not $NoPath) {
        Add-UserPath $InstallDir
        Write-Step "Added $InstallDir to the user PATH"
    }

    # --- Record Terms acceptance in config.json -----------------------------
    Write-Step "Recording Terms acceptance"
    & $targetExe terms --accept
    if ($LASTEXITCODE -ne 0) { throw "Could not record Terms acceptance (tash terms --accept exited $LASTEXITCODE)" }
    $status = & $targetExe terms --json 2>$null
    if (($status -join "`n") -notmatch '"accepted":\s*true') {
        throw "Terms acceptance was not saved to the Tash config"
    }
    Write-Host "    Terms & Conditions accepted and saved."

    # --- Optional tools ------------------------------------------------------
    $haveWinget = Test-CommandExists "winget"

    if (-not $SkipTailscale -and -not (Test-CommandExists "tailscale")) {
        Write-Step "Tailscale not found - installing Tailscale"
        $ok = $false
        if ($haveWinget) {
            & winget install --id Tailscale.Tailscale -e --accept-source-agreements --accept-package-agreements
            if ($LASTEXITCODE -eq 0) { $ok = $true }
            else { Write-Warn "winget could not install Tailscale (exit $LASTEXITCODE); trying the direct installer" }
        }
        if (-not $ok -and $arch -ne "386") {
            try {
                $msiName = "tailscale-setup-latest-amd64.msi"
                if ($arch -eq "arm64") { $msiName = "tailscale-setup-latest-arm64.msi" }
                $msi = Join-Path $workDir $msiName
                Get-RemoteFile "https://pkgs.tailscale.com/stable/$msiName" $msi
                $proc = Start-Process -FilePath "msiexec.exe" -ArgumentList @("/i", "`"$msi`"", "/qn", "/norestart") -Wait -PassThru -Verb RunAs
                if ($proc.ExitCode -eq 0 -or $proc.ExitCode -eq 3010) { $ok = $true }
                else { Write-Warn "Tailscale installer exited $($proc.ExitCode)" }
            } catch {
                Write-Warn "Could not run the Tailscale installer: $($_.Exception.Message)"
            }
        }
        if ($ok) { Write-Host "    Tailscale installed." -ForegroundColor Green }
        else { Write-Warn "Tailscale was not installed automatically. Get it from https://tailscale.com/download" }
        Add-ProcessPath "C:\Program Files\Tailscale"
    } elseif (-not $SkipTailscale) {
        Write-Host "    Tailscale is already installed." -ForegroundColor Green
    }

    if (-not $SkipGo -and -not (Test-CommandExists "go")) {
        Add-ProcessPath "C:\Program Files\Go\bin"
    }
    if (-not $SkipGo -and -not (Test-CommandExists "go")) {
        Write-Step "Go not found - installing the Go toolchain"
        $ok = $false
        if ($haveWinget) {
            & winget install --id GoLang.Go -e --accept-source-agreements --accept-package-agreements
            if ($LASTEXITCODE -eq 0) { $ok = $true }
            else { Write-Warn "winget could not install Go (exit $LASTEXITCODE); trying the official archive" }
            Add-ProcessPath "C:\Program Files\Go\bin"
            if (Test-CommandExists "go") { $ok = $true }
        }
        if (-not $ok) {
            try {
                $releases = Invoke-RestMethod -Uri "https://go.dev/dl/?mode=json" -UseBasicParsing
                $rel = $null
                foreach ($r in $releases) { if ($r.stable) { $rel = $r; break } }
                if (-not $rel) { throw "no stable Go release listed" }
                $file = $null
                foreach ($f in $rel.files) {
                    if ($f.os -eq "windows" -and $f.arch -eq $arch -and $f.kind -eq "archive") { $file = $f; break }
                }
                if (-not $file) { throw "no Go archive for windows-$arch" }
                $goZip = Join-Path $workDir $file.filename
                Get-RemoteFile "https://go.dev/dl/$($file.filename)" $goZip
                $actual = Get-Sha256 $goZip
                if ($file.sha256 -and $actual -ne $file.sha256.ToLowerInvariant()) { throw "Go archive checksum mismatch" }
                $goRoot = Join-Path $env:LOCALAPPDATA "Programs\Go"
                New-Item -ItemType Directory -Force -Path $goRoot | Out-Null
                Expand-Archive -LiteralPath $goZip -DestinationPath $goRoot -Force
                $goBin = Join-Path $goRoot "go\bin"
                Add-ProcessPath $goBin
                if (-not $NoPath) {
                    $cur = [Environment]::GetEnvironmentVariable("Path", "User")
                    if ($cur -notmatch [regex]::Escape($goBin)) {
                        [Environment]::SetEnvironmentVariable("Path", ((@($cur -split ';' | Where-Object { $_ }) + $goBin) -join ';'), "User")
                    }
                }
                $ok = (Test-Path -LiteralPath (Join-Path $goBin "go.exe"))
            } catch {
                Write-Warn "Could not install Go automatically: $($_.Exception.Message)"
            }
        }
        if ($ok) { Write-Host "    Go installed." -ForegroundColor Green }
        else { Write-Warn "Go was not installed automatically. Get it from https://go.dev/dl/" }
    } elseif (-not $SkipGo) {
        Write-Host "    Go is already installed." -ForegroundColor Green
    }

    Write-Host ""
    Write-Host "$installed is ready." -ForegroundColor Green
    Write-Host "  Binary:    $targetExe"
    Write-Host "  Config:    $(Join-Path $TashHome 'config.json')"
    Write-Host "  TASH_HOME: $TashHome"
    Write-Host "  Terms:     accepted"
    if (-not $NoPath) { Write-Host "  PATH:      $InstallDir added to your user PATH" }
    Write-Host ""
    Write-Host "Open a new terminal, then run: tash        (or: tash --demo)"
    Write-Host "Other commands: tash doctor · tash terms · tash version"
} finally {
    if (Test-Path -LiteralPath $workDir) { Remove-Item -LiteralPath $workDir -Recurse -Force -ErrorAction SilentlyContinue }
}
