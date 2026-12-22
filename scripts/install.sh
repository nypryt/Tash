#!/bin/sh
# Tash installer for Linux, macOS and FreeBSD.
#
# Installs the Tash terminal dashboard, records acceptance of the Tash Terms &
# Conditions in config.json, writes TASH_HOME and PATH into your shell profile,
# and installs Tailscale and Go when they are missing (best effort).
set -eu

VERSION="${TASH_VERSION:-1.2.1}"
PREFIX="${TASH_PREFIX:-$HOME/.local}"
ARTIFACT=""
ACCEPT_TERMS=0
SKIP_TAILSCALE=0
SKIP_GO=0
NO_TOOLS=0
NO_PATH=0

usage() {
    cat <<EOF
Tash installer for Linux, macOS and FreeBSD

Usage: install.sh [options]

Options:
  --version VERSION     Release version to install (default $VERSION, or \$TASH_VERSION)
  --prefix DIR          Install prefix; the binary goes to DIR/bin/tash (default $PREFIX)
  --artifact PATH       Local tash binary, .tar.gz/.zip portable archive, or folder with tash
  --accept-terms        Accept the Tash Terms & Conditions non-interactively
  --skip-tailscale      Do not install Tailscale when it is missing
  --skip-go             Do not install Go when it is missing
  --no-tools            Do not check or install Tailscale or Go
  --no-path             Do not edit shell profiles to add PATH / TASH_HOME
  -h, --help            Show this help

Without --artifact the installer uses a tash binary next to this script when
one is present, otherwise it downloads the release binary from GitHub and
verifies it against the release SHA256SUMS. Acceptance of the Terms &
Conditions is always required: without --accept-terms you are asked to type
yes before anything is installed.
EOF
}

have() { command -v "$1" >/dev/null 2>&1; }

need_arg() {
    if [ "$#" -lt 2 ]; then
        echo "install.sh: $1 needs a value" >&2
        exit 2
    fi
}

while [ "$#" -gt 0 ]; do
    case "$1" in
        --version) need_arg "$@"; VERSION="$2"; shift 2 ;;
        --version=*) VERSION="${1#*=}"; shift ;;
        --prefix) need_arg "$@"; PREFIX="$2"; shift 2 ;;
        --prefix=*) PREFIX="${1#*=}"; shift ;;
        --artifact) need_arg "$@"; ARTIFACT="$2"; shift 2 ;;
        --artifact=*) ARTIFACT="${1#*=}"; shift ;;
        --accept-terms) ACCEPT_TERMS=1; shift ;;
        --skip-tailscale) SKIP_TAILSCALE=1; shift ;;
        --skip-go) SKIP_GO=1; shift ;;
        --no-tools) NO_TOOLS=1; shift ;;
        --no-path) NO_PATH=1; shift ;;
        -h|--help) usage; exit 0 ;;
        *) echo "install.sh: unknown option '$1' (try --help)" >&2; exit 2 ;;
    esac
done

[ -n "$VERSION" ] || { echo "install.sh: version cannot be empty" >&2; exit 2; }
[ -n "$PREFIX" ] || { echo "install.sh: prefix cannot be empty" >&2; exit 2; }

# --- Detect platform ---------------------------------------------------------

OS_RAW="$(uname -s 2>/dev/null || echo unknown)"
case "$OS_RAW" in
    Linux) GOOS=linux ;;
    Darwin) GOOS=darwin ;;
    FreeBSD) GOOS=freebsd ;;
    MINGW*|MSYS*|CYGWIN*|Windows_NT)
        echo "install.sh: Windows detected. Use install.cmd or install.ps1 instead." >&2
        exit 1
        ;;
    *) echo "install.sh: unsupported operating system '$OS_RAW'" >&2; exit 1 ;;
esac

ARCH_RAW="$(uname -m 2>/dev/null || echo unknown)"
case "$ARCH_RAW" in
    x86_64|amd64) GOARCH=amd64 ;;
    aarch64|arm64) GOARCH=arm64 ;;
    armv7|armv7l|armv8l) GOARCH=armv7 ;;
    *) echo "install.sh: unsupported architecture '$ARCH_RAW'" >&2; exit 1 ;;
esac

case "$GOOS-$GOARCH" in
    linux-amd64|linux-arm64|linux-armv7|darwin-amd64|darwin-arm64|freebsd-amd64) ;;
    *) echo "install.sh: no Tash build for $GOOS-$GOARCH" >&2; exit 1 ;;
esac

SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
RELEASE_BASE="https://github.com/nypryt/Tash/releases/download/v$VERSION"
TERMS_URL="https://github.com/nypryt/Tash/blob/main/TERMS.md"
BIN_DIR="$PREFIX/bin"
SHARE_DIR="$PREFIX/share/tash"

if [ -n "${TASH_HOME:-}" ]; then
    TASH_HOME_DIR="$TASH_HOME"
elif [ "$GOOS" = "darwin" ]; then
    TASH_HOME_DIR="$HOME/Library/Application Support/Tash"
else
    TASH_HOME_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/Tash"
fi

# --- Terms & Conditions (required before anything is changed) ---------------

echo
echo "Tash $VERSION installer"
echo "Nypr Studioz  ·  https://github.com/nypryt/Tash"
echo "Target: $GOOS-$GOARCH   Install prefix: $PREFIX"
echo
echo "Tash is free software under the Apache License 2.0, but it comes with a"
echo "Terms & Conditions that include a warranty disclaimer and a limitation of"
echo "liability: Nypr Studioz, Opencode and Nypr are not responsible for damage"
echo "arising from installing or using Tash."
echo "Read the full text: $TERMS_URL"
echo "It is also embedded in Tash: run 'tash terms' at any time."
echo
if [ "$ACCEPT_TERMS" -ne 1 ]; then
    printf 'Do you accept the Tash Terms & Conditions? Type yes to accept: '
    answer=""
    IFS= read -r answer || true
    case "$answer" in
        yes|YES|Yes|y|Y) ;;
        *)
            echo "Installation cancelled: the Tash Terms & Conditions must be accepted." >&2
            exit 1
            ;;
    esac
    echo "Terms accepted."
else
    echo "Terms accepted (--accept-terms)."
fi
echo

# --- Work folder and helpers -------------------------------------------------

WORK_BASE="${TMPDIR:-/tmp}"
WORK="$(mktemp -d "$WORK_BASE/tash-install.XXXXXX" 2>/dev/null || true)"
if [ -z "$WORK" ]; then
    WORK="$WORK_BASE/tash-install.$$"
    mkdir -p "$WORK"
fi
cleanup() { rm -rf "$WORK"; }
trap cleanup EXIT HUP INT TERM

fetch() { # url dest
    if have curl; then
        curl -fsSL "$1" -o "$2"
    elif have wget; then
        wget -qO "$2" "$1"
    else
        return 1
    fi
}

fetch_stdout() { # url
    if have curl; then
        curl -fsSL "$1"
    elif have wget; then
        wget -qO- "$1"
    else
        return 1
    fi
}

sha256_of() {
    if have sha256sum; then
        sha256sum "$1" | awk '{print $1}'
    elif have shasum; then
        shasum -a 256 "$1" | awk '{print $1}'
    elif have openssl; then
        openssl dgst -sha256 "$1" | awk '{print $NF}'
    else
        return 1
    fi
}

verify_sums() { # file sumsfile
    f="$1"; sums="$2"
    name="$(basename "$f")"
    expected="$(awk -v n="$name" '{f=$2; sub(/^\*/, "", f); if (f == n) {print tolower($1); exit}}' "$sums" 2>/dev/null || true)"
    if [ -z "$expected" ]; then
        echo "install.sh: no checksum for $name in $sums" >&2
        return 1
    fi
    actual="$(sha256_of "$f" 2>/dev/null || true)"
    if [ "$actual" != "$expected" ]; then
        echo "install.sh: checksum mismatch for $name (expected $expected, got $actual)" >&2
        return 1
    fi
    echo "    SHA-256 OK  $name"
}

extract_archive() { # archive destdir
    mkdir -p "$2"
    case "$1" in
        *.tar.gz|*.tgz) tar -xzf "$1" -C "$2" ;;
        *.zip)
            if have unzip; then unzip -q -o "$1" -d "$2"
            else echo "install.sh: unzip is required to extract $1" >&2; return 1
            fi
            ;;
        *) return 1 ;;
    esac
}

from_artifact() { # path -> SRC_BIN, SRC_DIR
    src="$1"
    if [ -d "$src" ]; then
        if [ -f "$src/tash_${GOOS}_${GOARCH}" ]; then
            SRC_BIN="$src/tash_${GOOS}_${GOARCH}"; SRC_DIR="$src"; return 0
        fi
        if [ -f "$src/tash" ]; then
            SRC_BIN="$src/tash"; SRC_DIR="$src"; return 0
        fi
        echo "install.sh: no tash binary found in folder $src" >&2
        return 1
    fi
    if [ ! -f "$src" ]; then
        echo "install.sh: artifact not found: $src" >&2
        return 1
    fi
    sdir="$(CDPATH= cd -- "$(dirname -- "$src")" && pwd)"
    case "$src" in
        *.tar.gz|*.tgz|*.zip)
            if [ -f "$sdir/SHA256SUMS" ]; then verify_sums "$src" "$sdir/SHA256SUMS" || return 1; fi
            extract_archive "$src" "$WORK/extract" || return 1
            SRC_BIN="$(find "$WORK/extract" -type f -name tash | head -n 1)"
            if [ -z "$SRC_BIN" ]; then
                echo "install.sh: no tash binary inside $src" >&2
                return 1
            fi
            SRC_DIR="$(dirname -- "$SRC_BIN")"
            ;;
        *)
            if [ -f "$sdir/SHA256SUMS" ]; then verify_sums "$src" "$sdir/SHA256SUMS" || return 1; fi
            SRC_BIN="$src"; SRC_DIR="$sdir"
            ;;
    esac
    return 0
}

# --- Locate the binary -------------------------------------------------------

SRC_BIN=""
SRC_DIR=""
if [ -n "$ARTIFACT" ]; then
    from_artifact "$ARTIFACT" || exit 1
else
    if [ -f "$SCRIPT_DIR/tash_${GOOS}_${GOARCH}" ]; then
        SRC_BIN="$SCRIPT_DIR/tash_${GOOS}_${GOARCH}"
        SRC_DIR="$SCRIPT_DIR"
        if [ -f "$SCRIPT_DIR/SHA256SUMS" ]; then verify_sums "$SRC_BIN" "$SCRIPT_DIR/SHA256SUMS" || exit 1; fi
    elif [ -f "$SCRIPT_DIR/tash" ] && { [ -f "$SCRIPT_DIR/tash.sh" ] || [ -f "$SCRIPT_DIR/TERMS.md" ]; }; then
        SRC_BIN="$SCRIPT_DIR/tash"
        SRC_DIR="$SCRIPT_DIR"
    else
        asset="tash_${GOOS}_${GOARCH}"
        echo "==> Downloading $asset ($VERSION)"
        if ! fetch "$RELEASE_BASE/$asset" "$WORK/$asset"; then
            echo "install.sh: download failed: $RELEASE_BASE/$asset" >&2
            exit 1
        fi
        if ! fetch "$RELEASE_BASE/SHA256SUMS" "$WORK/SHA256SUMS"; then
            echo "install.sh: could not download $RELEASE_BASE/SHA256SUMS" >&2
            exit 1
        fi
        verify_sums "$WORK/$asset" "$WORK/SHA256SUMS" || exit 1
        SRC_BIN="$WORK/$asset"
        SRC_DIR="$WORK"
    fi
fi

# --- Install binary and bundled documentation --------------------------------

echo "==> Installing Tash to $BIN_DIR/tash"
mkdir -p "$BIN_DIR" "$SHARE_DIR"
if [ "$SRC_BIN" != "$BIN_DIR/tash" ]; then
    cp "$SRC_BIN" "$BIN_DIR/tash.tmp.$$"
    chmod 0755 "$BIN_DIR/tash.tmp.$$"
    mv -f "$BIN_DIR/tash.tmp.$$" "$BIN_DIR/tash"
else
    chmod 0755 "$BIN_DIR/tash"
fi
for doc in README.md LICENSE NOTICE TERMS.md; do
    if [ -f "$SRC_DIR/$doc" ]; then
        cp "$SRC_DIR/$doc" "$SHARE_DIR/$doc"
    elif [ -f "$SCRIPT_DIR/$doc" ]; then
        cp "$SCRIPT_DIR/$doc" "$SHARE_DIR/$doc"
    fi
done

export TASH_HOME="$TASH_HOME_DIR"
TASH_VER="$("$BIN_DIR/tash" version --short 2>/dev/null || echo "Tash $VERSION")"
echo "    Installed: $TASH_VER"

# --- Record Terms acceptance in config.json ----------------------------------

echo "==> Recording Terms acceptance"
"$BIN_DIR/tash" terms --accept
if ! "$BIN_DIR/tash" terms --json 2>/dev/null | grep -q '"accepted": *true'; then
    echo "install.sh: Terms acceptance was not saved to config.json" >&2
    exit 1
fi
echo "    Terms & Conditions accepted and saved."

# --- Tools: Tailscale and Go (best effort) -----------------------------------

as_root() {
    if [ "$(id -u)" -eq 0 ]; then
        "$@"
    elif have sudo; then
        sudo "$@"
    else
        return 1
    fi
}

EXTRA_PATH=""

if [ "$NO_TOOLS" -eq 0 ] && [ "$SKIP_TAILSCALE" -eq 0 ]; then
    if have tailscale; then
        echo "    Tailscale is already installed."
    else
        echo "==> Tailscale not found - installing Tailscale"
        ts_ok=0
        case "$GOOS" in
            linux)
                if have curl; then
                    if as_root sh -c 'curl -fsSL https://tailscale.com/install.sh | sh'; then ts_ok=1; fi
                elif have wget; then
                    if as_root sh -c 'wget -qO- https://tailscale.com/install.sh | sh'; then ts_ok=1; fi
                fi
                ;;
            darwin)
                if have brew; then
                    if brew install --cask tailscale; then ts_ok=1; fi
                fi
                ;;
            freebsd)
                if have pkg; then
                    if as_root pkg install -y tailscale; then ts_ok=1; fi
                fi
                ;;
        esac
        if [ "$ts_ok" -eq 1 ]; then
            echo "    Tailscale installed."
        else
            echo "warning: Tailscale was not installed automatically. Get it from https://tailscale.com/download" >&2
        fi
    fi
fi

if [ "$NO_TOOLS" -eq 0 ] && [ "$SKIP_GO" -eq 0 ]; then
    if have go; then
        echo "    Go is already installed."
    else
        echo "==> Go not found - installing the Go toolchain"
        go_ok=0
        go_tar_arch=""
        case "$GOARCH" in
            amd64) go_tar_arch="amd64" ;;
            arm64) go_tar_arch="arm64" ;;
            armv7) go_tar_arch="armv6l" ;;
        esac
        if [ -n "$go_tar_arch" ]; then
            go_ver="$(fetch_stdout 'https://go.dev/VERSION?m=text' 2>/dev/null | head -n 1 || true)"
            case "$go_ver" in
                go*) ;;
                *) go_ver="" ;;
            esac
            if [ -n "$go_ver" ]; then
                tarball="${go_ver}.${GOOS}-${go_tar_arch}.tar.gz"
                if fetch "https://go.dev/dl/$tarball" "$WORK/$tarball" &&
                    mkdir -p "$WORK/go-extract" &&
                    tar -xzf "$WORK/$tarball" -C "$WORK/go-extract"; then
                    rm -rf "$HOME/.local/go"
                    mkdir -p "$HOME/.local"
                    if mv "$WORK/go-extract/go" "$HOME/.local/go"; then
                        EXTRA_PATH="$HOME/.local/go/bin"
                        export PATH="$EXTRA_PATH:$PATH"
                        go_ok=1
                    fi
                fi
            fi
        fi
        if [ "$go_ok" -eq 1 ]; then
            echo "    Go installed into $HOME/.local/go"
        else
            echo "warning: Go was not installed automatically. Get it from https://go.dev/dl/" >&2
        fi
    fi
fi

# --- Environment: TASH_HOME and PATH in shell profiles -----------------------

escape_sq() { printf '%s' "$1" | sed "s/'/'\\\\''/g"; }

update_rc() { # rcfile
    rc="$1"
    tmp="$rc.tash.$$"
    if [ -f "$rc" ]; then
        awk '
            BEGIN { skip = 0; held = "" }
            /^# >>> tash installer >>>$/ { held = ""; skip = 1; next }
            /^# <<< tash installer <<<$/ { skip = 0; next }
            skip { next }
            {
                if (held != "") { print held; held = "" }
                if ($0 ~ /^[[:space:]]*$/) { held = $0 } else { print }
            }
            END { if (held != "") print held }
        ' "$rc" > "$tmp"
    else
        : > "$tmp"
    fi
    {
        printf '\n# >>> tash installer >>>\n'
        printf "export TASH_HOME='%s'\n" "$(escape_sq "$TASH_HOME_DIR")"
        if [ -n "$EXTRA_PATH" ]; then
            printf "export PATH='%s':'%s':\"\$PATH\"\n" "$(escape_sq "$BIN_DIR")" "$(escape_sq "$EXTRA_PATH")"
        else
            printf "export PATH='%s':\"\$PATH\"\n" "$(escape_sq "$BIN_DIR")"
        fi
        printf '# <<< tash installer <<<\n'
    } >> "$tmp"
    mv -f "$tmp" "$rc"
}

RC_LIST=""
if [ "$NO_PATH" -eq 0 ]; then
    update_rc "$HOME/.profile"
    RC_LIST="$HOME/.profile"
    case "${SHELL:-}" in
        */bash|bash)
            update_rc "$HOME/.bashrc"
            RC_LIST="$RC_LIST, $HOME/.bashrc"
            ;;
        */zsh|zsh)
            update_rc "$HOME/.zshrc"
            RC_LIST="$RC_LIST, $HOME/.zshrc"
            ;;
    esac
fi

export PATH="$BIN_DIR:$PATH"
if [ -n "$EXTRA_PATH" ]; then
    export PATH="$EXTRA_PATH:$PATH"
fi

# --- Done --------------------------------------------------------------------

echo
echo "$TASH_VER is ready."
echo "  Binary:    $BIN_DIR/tash"
echo "  Config:    $TASH_HOME_DIR/config.json"
echo "  TASH_HOME: $TASH_HOME_DIR"
echo "  Terms:     accepted"
if [ "$NO_PATH" -eq 0 ]; then
    echo "  Profile:   TASH_HOME and PATH added to $RC_LIST"
fi
echo
echo "Open a new terminal, then run: tash        (or: tash --demo)"
echo "Other commands: tash doctor · tash terms · tash version"
