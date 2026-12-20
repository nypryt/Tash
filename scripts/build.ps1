# Build Tash cross-platform release binaries into .\dist.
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
$Version = if ($env:VERSION) { $env:VERSION } else { "0.1.0" }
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
    "darwin-arm64"
)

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

# Save and restore Go environment variables so the caller's shell is unaffected.
$saved = @{}
foreach ($v in @("CGO_ENABLED", "GOOS", "GOARCH", "GOAMD64", "GOARM")) {
    $saved[$v] = [Environment]::GetEnvironmentVariable($v, "Process")
}

try {
    $env:CGO_ENABLED = "0"

    foreach ($t in $resolved) {
        $goos = $null
        $goarch = $null
        $archLabel = $null
        $amd64 = $false
        $goarm = $null

        switch ($t) {
            "windows-amd64" { $goos = "windows"; $goarch = "amd64"; $amd64 = $true }
            "windows-arm64" { $goos = "windows"; $goarch = "arm64" }
            "windows-386"   { $goos = "windows"; $goarch = "386" }
            "linux-amd64"   { $goos = "linux";   $goarch = "amd64"; $amd64 = $true }
            "linux-arm64"   { $goos = "linux";   $goarch = "arm64" }
            "linux-armv7"   { $goos = "linux";   $goarch = "arm"; $archLabel = "armv7"; $goarm = "7" }
            "darwin-amd64"  { $goos = "darwin";  $goarch = "amd64" }
            "darwin-arm64"  { $goos = "darwin";  $goarch = "arm64" }
        }

        if (-not $archLabel) { $archLabel = $goarch }
        $binary = "tash_${goos}_${archLabel}"
        if ($goos -eq "windows") { $binary += ".exe" }
        $out = Join-Path "dist" $binary

        $env:GOOS = $goos
        $env:GOARCH = $goarch
        if ($amd64) { $env:GOAMD64 = "v1" } else { Remove-Item Env:GOAMD64 -ErrorAction SilentlyContinue }
        if ($goarm) { $env:GOARM = $goarm } else { Remove-Item Env:GOARM -ErrorAction SilentlyContinue }

        Write-Host "==> $t -> dist/$binary"
        & $Go build -trimpath -ldflags $ldflags -o $out ./cmd/tash
        if ($LASTEXITCODE -ne 0) {
            throw "go build failed for $t (exit $LASTEXITCODE)"
        }
    }
} finally {
    foreach ($v in $saved.Keys) {
        [Environment]::SetEnvironmentVariable($v, $saved[$v], "Process")
    }
}

# Write checksums for every release binary currently in dist/.
$sums = @()
Get-ChildItem -Path "dist" -File -Filter "tash_*" |
    Sort-Object Name |
    ForEach-Object {
        $hash = (Get-FileHash -Algorithm SHA256 -Path $_.FullName).Hash.ToLowerInvariant()
        $sums += "$hash  $($_.Name)"
    }
$sumsPath = Join-Path "dist" "SHA256SUMS"
[System.IO.File]::WriteAllText((Join-Path (Get-Location).Path $sumsPath), (($sums -join "`n") + "`n"), (New-Object System.Text.UTF8Encoding($false)))

Write-Host "Wrote dist/SHA256SUMS:"
$sums | ForEach-Object { Write-Host $_ }
