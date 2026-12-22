#!/bin/sh
# Portable Tash launcher: keeps config, plugins, stacks and NAS data in
# tash-home/ beside the binary so the whole folder can be moved or copied.
set -eu
DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
export TASH_HOME="${TASH_HOME:-$DIR/tash-home}"
exec "$DIR/tash" "$@"
