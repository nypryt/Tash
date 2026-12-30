#!/usr/bin/env bash
# Build Tash cross-platform release binaries, portable archives and checksums
# into ./dist.
#
# Usage:
#   scripts/build.sh                       # every target
#   scripts/build.sh all                   # every target
#   scripts/build.sh windows-amd64 linux-arm64
#
# Environment overrides: VERSION, COMMIT, DATE, GO (Go binary, default "go").
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT="$(pwd)"

GO="${GO:-go}"
if [ -z "${VERSION:-}" ]; then
  VERSION="$(tr -d ' \t\r\n' < VERSION)"
fi
if [ -z "$VERSION" ]; then
  echo "build.sh: VERSION file is empty or missing" >&2
  exit 2
fi
if [ -z "${COMMIT:-}" ]; then
  COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo dev)"
fi
DATE="${DATE:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"

ALL_TARGETS=(
  windows-amd64
  windows-arm64
  windows-386
  linux-amd64
  linux-arm64
  linux-armv7
  darwin-amd64
  darwin-arm64
  freebsd-amd64
)

if [ "$#" -eq 0 ]; then
  set -- all
fi

targets=()
for arg in "$@"; do
  if [ "$arg" = "all" ]; then
    targets+=("${ALL_TARGETS[@]}")
  else
    targets+=("$arg")
  fi
done

if ! command -v "$GO" >/dev/null 2>&1; then
  echo "build.sh: Go toolchain not found (looked for '$GO')" >&2
  exit 1
fi

# Validate every target before building anything.
for target in "${targets[@]}"; do
  case "$target" in
    windows-amd64|windows-arm64|windows-386|linux-amd64|linux-arm64|linux-armv7|darwin-amd64|darwin-arm64|freebsd-amd64) ;;
    *)
      echo "build.sh: unknown target '$target'" >&2
      echo "valid targets: ${ALL_TARGETS[*]}" >&2
      exit 2
      ;;
  esac
done

mkdir -p dist
rm -f dist/install.sh dist/install.ps1 dist/install.cmd

LDFLAGS="-s -w -X tash.dev/tash/internal/version.Version=${VERSION} -X tash.dev/tash/internal/version.Commit=${COMMIT} -X tash.dev/tash/internal/version.Date=${DATE}"
generated=()

for target in "${targets[@]}"; do
  goos=""
  goarch=""
  arch=""
  extra_name=""
  extra_env=()

  case "$target" in
    windows-amd64) goos=windows; goarch=amd64; extra_env=("GOAMD64=v1") ;;
    windows-arm64) goos=windows; goarch=arm64 ;;
    windows-386)   goos=windows; goarch=386 ;;
    linux-amd64)   goos=linux;   goarch=amd64; extra_env=("GOAMD64=v1") ;;
    linux-arm64)   goos=linux;   goarch=arm64 ;;
    linux-armv7)   goos=linux;   goarch=arm;   extra_name=armv7; extra_env=("GOARM=7") ;;
    darwin-amd64)  goos=darwin;  goarch=amd64 ;;
    darwin-arm64)  goos=darwin;  goarch=arm64 ;;
    freebsd-amd64) goos=freebsd; goarch=amd64 ;;
  esac

  if [ -n "$extra_name" ]; then
    arch="$extra_name"
  else
    arch="$goarch"
  fi
  name="tash_${goos}_${arch}"
  if [ "$goos" = "windows" ]; then
    name="${name}.exe"
  fi
  out="dist/${name}"

  echo "==> ${target} -> ${out}"
  env CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" ${extra_env[@]+"${extra_env[@]}"} \
    "$GO" build -trimpath -ldflags "$LDFLAGS" -o "$out" ./cmd/tash
  generated+=("$out")

  # Native installer executable embedding the binary, docs and Terms.
  if [ "$goos" = "windows" ]; then
    installer_name="tash_${VERSION}_${goos}_${arch}_setup.exe"
  else
    installer_name="tash_${VERSION}_${goos}_${arch}_installer"
  fi
  installer_out="$ROOT/dist/${installer_name}"
  stage="$(mktemp -d "${TMPDIR:-/tmp}/tash-installer.XXXXXX")"
  mkdir -p "$stage/payload"
  if [ "$goos" = "windows" ]; then
    cp "$out" "$stage/payload/tash.exe"
  else
    cp "$out" "$stage/payload/tash"
  fi
  for doc in README.md LICENSE.md NOTICE TERMS.md; do
    [ -f "$doc" ] && cp "$doc" "$stage/payload/$doc"
  done
  for src in scripts/installer/*.go; do
    case "$src" in
      *_test.go) ;;
      *) cp "$src" "$stage/" ;;
    esac
  done
  printf 'module tashinstaller\n\ngo 1.21\n' > "$stage/go.mod"
  installer_ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.buildDate=${DATE} -X main.targetOS=${goos} -X main.targetArch=${arch}"
  echo "==> installer ${target} -> dist/${installer_name}"
  (
    cd "$stage"
    env GOWORK=off GO111MODULE=on CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" ${extra_env[@]+"${extra_env[@]}"} \
      "$GO" build -trimpath -ldflags "$installer_ldflags" -o "$installer_out" .
  )
  rm -rf "$stage"
  chmod 0755 "$installer_out" 2>/dev/null || true
  generated+=("dist/${installer_name}")

  # Portable archive: binary, launcher and documentation.
  archive="$("$GO" run ./scripts/portable -version="$VERSION" -os="$goos" -arch="$arch" \
    -binary="$out" -out=dist -docs=. -scripts=scripts)"
  archive="${archive//$'\r'/}"
  archive="${archive//\\//}"
  if [ -z "$archive" ]; then
    echo "build.sh: portable archive for ${target} did not report an output path" >&2
    exit 1
  fi
  echo "==> portable ${target} -> ${archive}"
  generated+=("$archive")

  # macOS disk image: package the darwin binary into a ZAAP .dmg.
  if [ "$goos" = "darwin" ]; then
    dmg_name="Tash-${VERSION}-darwin-${arch}.dmg"
    dmg_out="dist/${dmg_name}"
    echo "==> dmg ${target} -> ${dmg_out}"
    env CGO_ENABLED=0 "$GO" run ./scripts/zaap \
      -binary="$out" -arch="$arch" -out="$dmg_out" -version="$VERSION" -docs=.
    if [ ! -f "$dmg_out" ]; then
      echo "build.sh: DMG output missing for ${target}: ${dmg_out}" >&2
      exit 1
    fi
    generated+=("$dmg_out")
  fi
done

# Write checksums for every artifact produced by this build.
(
  cd dist
  : > SHA256SUMS
  while IFS= read -r rel; do
    [ -n "$rel" ] || continue
    f="${rel#dist/}"
    if command -v sha256sum >/dev/null 2>&1; then
      sha256sum "$f" | sed 's/^\([0-9a-fA-F]\{64\}\) [ *]/\1  /' >> SHA256SUMS
    else
      shasum -a 256 "$f" | sed 's/^\([0-9a-fA-F]\{64\}\) [ *]/\1  /' >> SHA256SUMS
    fi
  done < <(printf '%s\n' "${generated[@]}" | LC_ALL=C sort -u)
)

echo "Wrote dist/SHA256SUMS:"
cat dist/SHA256SUMS
