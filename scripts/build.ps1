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
$Version = $env:VERSION
if (-not $Version) {
    $versionFile = Join-Path (Get-Location) "VERSION"
    if (-not (Test-Path -LiteralPath $versionFile -PathType Leaf)) {
        [Console]::Error.WriteLine("build.ps1: VERSION file not found at $versionFile")
        exit 2
    }
    $Version = (Get-Content -Raw -LiteralPath $versionFile).Trim()
}
if (-not $Version) {
    [Console]::Error.WriteLine("build.ps1: VERSION is empty")
    exit 2
}
$Commit = $env:COMMIT
if (-not $Commit) {
    try {
        # Capture git output before taking the first line; piping straight into
        # Select-Object -First 1 can stop git early and leave $LASTEXITCODE as
        # -1, which used to stamp release builds with "dev".
        $gitOut = & git rev-parse --short HEAD 2>$null
        if ($LASTEXITCODE -eq 0 -and $gitOut) {
            $Commit = ([string]($gitOut | Select-Object -First 1)).Trim()
        } else {
            $Commit = $null
        }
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
foreach ($obsolete in @("install.ps1", "install.cmd", "install.sh")) {
    $old = Join-Path "dist" $obsolete
    if (Test-Path -LiteralPath $old) { Remove-Item -LiteralPath $old -Force }
}

$ldflags = "-s -w -X tash.dev/tash/internal/version.Version=$Version -X tash.dev/tash/internal/version.Commit=$Commit -X tash.dev/tash/internal/version.Date=$Date"
$built = @()

# Save and restore Go environment variables so the caller's shell is unaffected.
$saved = @{}
foreach ($v in @("CGO_ENABLED", "GOOS", "GOARCH", "GOAMD64", "GOARM", "GOWORK", "GO111MODULE")) {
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

        # Native installer executable embedding the binary, docs and Terms.
        if ($goos -eq "windows") {
            $installerName = "tash_${Version}_${goos}_${archLabel}_setup.exe"
        } else {
            $installerName = "tash_${Version}_${goos}_${archLabel}_installer"
        }
        $repoRoot = (Get-Location).Path
        $installerOut = Join-Path (Join-Path $repoRoot "dist") $installerName
        $stage = Join-Path ([IO.Path]::GetTempPath()) ("tash-installer-build-" + [Guid]::NewGuid().ToString("N"))
        New-Item -ItemType Directory -Force -Path $stage | Out-Null
        try {
            $payload = Join-Path $stage "payload"
            New-Item -ItemType Directory -Force -Path $payload | Out-Null
            $payloadBin = if ($goos -eq "windows") { "tash.exe" } else { "tash" }
            Copy-Item -LiteralPath (Join-Path $repoRoot $out) -Destination (Join-Path $payload $payloadBin) -Force
            foreach ($doc in @("README.md", "LICENSE.md", "NOTICE", "TERMS.md")) {
                $docSrc = Join-Path $repoRoot $doc
                if (Test-Path -LiteralPath $docSrc) {
                    Copy-Item -LiteralPath $docSrc -Destination (Join-Path $payload $doc) -Force
                }
            }
            Get-ChildItem -LiteralPath (Join-Path $repoRoot "scripts\installer") -Filter "*.go" -File |
                Where-Object { $_.Name -notlike "*_test.go" } |
                ForEach-Object { Copy-Item -LiteralPath $_.FullName -Destination (Join-Path $stage $_.Name) -Force }
            $goMod = "module tashinstaller`n`ngo 1.21`n"
            [IO.File]::WriteAllText((Join-Path $stage "go.mod"), $goMod, (New-Object System.Text.UTF8Encoding($false)))
            $env:GOWORK = "off"
            $env:GO111MODULE = "on"
            $instLd = "-s -w -X main.version=$Version -X main.commit=$Commit -X main.buildDate=$Date -X main.targetOS=$goos -X main.targetArch=$archLabel"
            Push-Location $stage
            try {
                Write-Host "==> installer $t -> dist/$installerName"
                & $Go build -trimpath -ldflags $instLd -o $installerOut .
                if ($LASTEXITCODE -ne 0) {
                    throw "installer build failed for $t (exit $LASTEXITCODE)"
                }
            } finally {
                Pop-Location
            }
            $built += $installerOut
        } finally {
            Remove-Item -LiteralPath $stage -Recurse -Force -ErrorAction SilentlyContinue
        }
    }
} finally {
    foreach ($v in $saved.Keys) {
        [Environment]::SetEnvironmentVariable($v, $saved[$v], "Process")
    }
}

# Portable archives: binary, launcher and documentation in one folder.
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

# macOS disk images: package each darwin binary into a ZAAP .dmg.
foreach ($t in $resolved) {
    $spec = Get-TargetSpec $t
    if ($spec.GOOS -ne "darwin") { continue }
    $archLabel = $spec.ArchLabel
    $binary = "tash_darwin_${archLabel}"
    $out = Join-Path "dist" $binary
    $dmgName = "Tash-${Version}-darwin-${archLabel}.dmg"
    $dmgOut = Join-Path "dist" $dmgName
    Write-Host "==> dmg $t -> $dmgOut"
    $dmgLines = & $Go run ./scripts/zaap "-binary=$out" "-arch=$archLabel" "-out=$dmgOut" "-version=$Version" "-docs=."
    if ($LASTEXITCODE -ne 0) {
        throw "DMG build failed for $t (exit $LASTEXITCODE)"
    }
    $dmgLines | ForEach-Object { if ($_ -and $_.Trim()) { Write-Host $_ } }
    if (-not (Test-Path -LiteralPath $dmgOut -PathType Leaf)) {
        throw "DMG output missing for ${t}: $dmgOut"
    }
    $built += $dmgOut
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
