# Build Tash cross-platform release binaries, portable archives and checksums
# into .\dist.
#
# Usage:
#   pwsh ./scripts/build.ps1                              # every target
#   pwsh ./scripts/build.ps1 -Target all                  # every target
#   pwsh ./scripts/build.ps1 -Target windows-amd64,darwin-arm64
#
# Environment overrides: VERSION, COMMIT, DATE, GO (Go binary, default "go").
param(
    [string[]]$Target = @("all")
)

$ErrorActionPreference = "Stop"

Set-Location (Split-Path -Parent $PSScriptRoot)

$Go = if ($env:GO) { $env:GO } else { "go" }
$Version = if ($env:VERSION) { $env:VERSION } else { "1.2.1" }
$Commit = $env:COMMIT
if (-not $Commit) {
    try {
        $Commit = (& git rev-parse --short HEAD 2>$null | Select-Object -First 1)
        if ($LASTEXITCODE -ne 0) { $Commit = $null }
    } catch {
        $Commit = $null
    }
    if (-not $Commit) { $Commit = "dev" }
}
$Date = if ($env:DATE) { $env:DATE } else { [DateTime]::UtcNow.ToString("yyyy-MM-ddTHH:mm:ssZ") }

$AllTargets = @(
    "windows-amd64",
    "windows-arm64",
    "windows-386",
    "linux-amd64",
    "linux-arm64",
    "linux-armv7",
    "darwin-amd64",
    "darwin-arm64",
    "freebsd-amd64"
)

function Get-TargetSpec([string]$name) {
    switch ($name) {
        "windows-amd64" { return @{ GOOS = "windows"; GOARCH = "amd64"; ArchLabel = "amd64"; AMD64 = $true;  GOARM = "" } }
        "windows-arm64" { return @{ GOOS = "windows"; GOARCH = "arm64"; ArchLabel = "arm64"; AMD64 = $false; GOARM = "" } }
        "windows-386"   { return @{ GOOS = "windows"; GOARCH = "386";   ArchLabel = "386";   AMD64 = $false; GOARM = "" } }
        "linux-amd64"   { return @{ GOOS = "linux";   GOARCH = "amd64"; ArchLabel = "amd64"; AMD64 = $true;  GOARM = "" } }
        "linux-arm64"   { return @{ GOOS = "linux";   GOARCH = "arm64"; ArchLabel = "arm64"; AMD64 = $false; GOARM = "" } }
        "linux-armv7"   { return @{ GOOS = "linux";   GOARCH = "arm";   ArchLabel = "armv7"; AMD64 = $false; GOARM = "7" } }
        "darwin-amd64"  { return @{ GOOS = "darwin";  GOARCH = "amd64"; ArchLabel = "amd64"; AMD64 = $false; GOARM = "" } }
        "darwin-arm64"  { return @{ GOOS = "darwin";  GOARCH = "arm64"; ArchLabel = "arm64"; AMD64 = $false; GOARM = "" } }
        "freebsd-amd64" { return @{ GOOS = "freebsd"; GOARCH = "amd64"; ArchLabel = "amd64"; AMD64 = $false; GOARM = "" } }
    }
    throw "build.ps1: unknown target '$name'. Valid targets: $($AllTargets -join ', ')"
}

if (-not $Target -or $Target.Count -eq 0) {
    $Target = @("all")
}

$resolved = @()
foreach ($t in $Target) {
    # Accept comma-separated values even when they arrive as a single string.
    foreach ($part in ($t -split ",")) {
        $name = $part.Trim()
        if (-not $name) { continue }
        if ($name -eq "all") {
            $resolved += $AllTargets
        } else {
            $resolved += $name
        }
    }
}
if ($resolved.Count -eq 0) {
    [Console]::Error.WriteLine("build.ps1: no targets given. Valid targets: $($AllTargets -join ', ')")
    exit 2
}

foreach ($t in $resolved) {
    if ($AllTargets -notcontains $t) {
        [Console]::Error.WriteLine("build.ps1: unknown target '$t'. Valid targets: $($AllTargets -join ', ')")
        exit 2
    }
}

if (-not (Get-Command $Go -ErrorAction SilentlyContinue)) {
    [Console]::Error.WriteLine("build.ps1: Go toolchain not found (looked for '$Go')")
    exit 1
}

New-Item -ItemType Directory -Force -Path "dist" | Out-Null

$ldflags = "-s -w -X tash.dev/tash/internal/version.Version=$Version -X tash.dev/tash/internal/version.Commit=$Commit -X tash.dev/tash/internal/version.Date=$Date"
$built = @()

# Save and restore Go environment variables so the caller's shell is unaffected.
$saved = @{}
foreach ($v in @("CGO_ENABLED", "GOOS", "GOARCH", "GOAMD64", "GOARM")) {
    $saved[$v] = [Environment]::GetEnvironmentVariable($v, "Process")
}

try {
    $env:CGO_ENABLED = "0"

    foreach ($t in $resolved) {
        $spec = Get-TargetSpec $t
        $goos = $spec.GOOS
        $goarch = $spec.GOARCH
        $archLabel = $spec.ArchLabel
        $binary = "tash_${goos}_${archLabel}"
        if ($goos -eq "windows") { $binary += ".exe" }
        $out = Join-Path "dist" $binary

        $env:GOOS = $goos
        $env:GOARCH = $goarch
        if ($spec.AMD64) { $env:GOAMD64 = "v1" } else { Remove-Item Env:GOAMD64 -ErrorAction SilentlyContinue }
        if ($spec.GOARM) { $env:GOARM = $spec.GOARM } else { Remove-Item Env:GOARM -ErrorAction SilentlyContinue }

        Write-Host "==> $t -> dist/$binary"
        & $Go build -trimpath -ldflags $ldflags -o $out ./cmd/tash
        if ($LASTEXITCODE -ne 0) {
            throw "go build failed for $t (exit $LASTEXITCODE)"
        }
        $built += $out
    }
} finally {
    foreach ($v in $saved.Keys) {
        [Environment]::SetEnvironmentVariable($v, $saved[$v], "Process")
    }
}

# Portable archives: binary, launcher, installer and documentation in one folder.
foreach ($t in $resolved) {
    $spec = Get-TargetSpec $t
    $goos = $spec.GOOS
    $archLabel = $spec.ArchLabel
    $binary = "tash_${goos}_${archLabel}"
    if ($goos -eq "windows") { $binary += ".exe" }
    $out = Join-Path "dist" $binary
    $archiveLines = & $Go run ./scripts/portable "-version=$Version" "-os=$goos" "-arch=$archLabel" "-binary=$out" "-out=dist" "-docs=." "-scripts=scripts"
    if ($LASTEXITCODE -ne 0) {
        throw "portable archive failed for $t (exit $LASTEXITCODE)"
    }
    $archive = @($archiveLines | Where-Object { $_ -and $_.Trim() } | Select-Object -Last 1)
    if (-not $archive) {
        throw "portable archive for $t did not report an output path"
    }
    $archive = $archive.Trim()
    Write-Host "==> portable $t -> $archive"
    $built += $archive
}

# Standalone installers alongside the release artifacts.
foreach ($name in @("install.ps1", "install.cmd", "install.sh")) {
    $src = Join-Path "scripts" $name
    $dst = Join-Path "dist" $name
    Copy-Item -LiteralPath $src -Destination $dst -Force
    Write-Host "==> installer scripts/$name -> dist/$name"
    $built += $dst
}

# Write checksums for every artifact produced by this build.
$sums = @()
foreach ($file in @($built | Sort-Object -Unique)) {
    $full = if ([IO.Path]::IsPathRooted($file)) { $file } else { Join-Path (Get-Location).Path $file }
    if (-not (Test-Path -LiteralPath $full -PathType Leaf)) {
        throw "release artifact missing: $file"
    }
    $hash = (Get-FileHash -Algorithm SHA256 -LiteralPath $full).Hash.ToLowerInvariant()
    $sums += "$hash  $(Split-Path -Leaf $full)"
}
$sumsPath = Join-Path "dist" "SHA256SUMS"
[System.IO.File]::WriteAllText((Join-Path (Get-Location).Path $sumsPath), (($sums -join "`n") + "`n"), (New-Object System.Text.UTF8Encoding($false)))

Write-Host "Wrote dist/SHA256SUMS:"
$sums | ForEach-Object { Write-Host $_ }
