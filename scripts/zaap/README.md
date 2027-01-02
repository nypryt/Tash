# ZAAP — Tash macOS `.dmg` packager

ZAAP (`scripts/zaap`) turns the built `darwin-amd64` and `darwin-arm64` Tash
binaries into valid macOS disk images. It is used automatically by
`scripts/build.ps1` and `scripts/build.sh` and verified by
`scripts/validate-release`; it can also be run directly.

## Output

For each macOS target the release contains:

| Target | Disk image |
| --- | --- |
| `darwin-amd64` | `dist/Tash-<version>-darwin-amd64.dmg` |
| `darwin-arm64` | `dist/Tash-<version>-darwin-arm64.dmg` |

The standalone `dist/tash_darwin_<arch>` binary, native installer and portable
archive are still produced unchanged, and the DMG is listed in
`dist/SHA256SUMS`.

The DMG is an application disk image for mounting on macOS, not a bootable
macOS OS installer or ISO. Trying to boot it in a VM produces a "no bootable
disk" error; mount it and copy `Tash.app` to `/Applications` instead.

The mounted volume contains:

```
Tash.app/
  Contents/
    Info.plist
    PkgInfo
    MacOS/tash
    Resources/zaap.json
Applications -> /Applications
README.md
LICENSE.md
NOTICE
TERMS.md
```

`Info.plist` records the bundle executable, bundle id, version and
architecture (`CFBundleExecutable`, `CFBundleIdentifier`,
`CFBundleShortVersionString`, `TASHArchitecture`, `TASHBinaryPath`).
`Resources/zaap.json` mirrors the `tash-zaap` dictionary stored in the DMG
resource plist, including the architecture and the binary's SHA-256.

## Usage

Build a DMG:

```sh
go run ./scripts/zaap \
  -binary dist/tash_darwin_arm64 \
  -arch arm64 \
  -out dist/Tash-1.2.4-darwin-arm64.dmg \
  -version 1.2.4 \
  -docs .
```

Verify an existing DMG (optionally checking that a specific built binary is the
one embedded in the image):

```sh
go run ./scripts/zaap -verify dist/Tash-1.2.4-darwin-arm64.dmg
go run ./scripts/zaap -verify -out dist/Tash-1.2.4-darwin-arm64.dmg \
  -binary dist/tash_darwin_arm64
```

Flags:

- `-binary FILE` — built Mach-O binary to package (also the expected binary
  for `-verify` when supplied).
- `-arch ARCH` — `amd64` or `arm64` (also accepts `darwin-amd64` /
  `darwin-arm64`, `x86_64` and `aarch64` aliases).
- `-out FILE` — output `.dmg` path (defaults to
  `Tash-<version>-darwin-<arch>.dmg`).
- `-version VERSION` — stamped version (default `internal/version.Version`,
  itself kept in sync with `VERSION`).
- `-volume NAME` — mounted volume name (default `Tash`).
- `-docs DIR` — directory to read `README.md`, `LICENSE.md`, `NOTICE` and
  `TERMS.md` from; missing files are skipped (default `.`).
- `-force-pure` — never call `hdiutil`, even on macOS.
- `-timestamp RFC3339` — timestamp stored in the HFS+ catalog and metadata
  (default `2026-01-01T00:00:00Z`).
- `-verify` — parse and validate a DMG instead of creating one.

## Packaging modes

### Native macOS mode (`hdiutil`)

When running on macOS with `hdiutil` available (and without `-force-pure`),
ZAAP stages `Tash.app`, the `Applications` symlink and the root documents in a
path-safe temporary directory and runs:

```sh
hdiutil create -volname Tash -srcfolder <stage> -ov -format UDZO <out>
```

It then injects the `tash-zaap` dictionary into the DMG's XML resource plist
and updates the `koly` trailer's XML offset/length. The data fork and its
checksums are untouched. If `hdiutil` fails, ZAAP falls back to the pure-Go
mode so a build still produces a valid DMG.

### Pure-Go fallback

On every non-macOS host (including the Ubuntu and Windows CI/build hosts) and
with `-force-pure`, ZAAP uses only the Go standard library:

1. Builds an HFS+ volume (`H+` volume header, allocation bitmap, catalog and
   extents/attributes B-trees) containing the same application bundle, an
   absolute `Applications` symlink and the root documents.
2. Wraps the HFS+ volume in a GPT-partitioned disk image: protective MBR,
   primary and backup GPT headers/tables, an `Apple_HFS` partition and the
   surrounding free-space regions. macOS diskimages requires this partitioned
   layout; a bare partitionless image fails to mount with “no volume”.
3. Wraps the disk in a UDIF image with `ImageVariant: 1`, one `blkx` table per
   GPT region (8 total), zlib-compressed 1 MiB runs, per-table CRC32 checksums
   and the master/data-fork checksums in the resource plist and 512-byte `koly`
   trailer.
4. Uses a fixed timestamp and deterministic segment/disk GUIDs so identical
   inputs produce byte-for-byte identical DMGs.

No external tools and no third-party Go modules are required. The HFS+ writer
and reader are adapted from the MIT-licensed `wintomac` project
(`LICENSE-wintomac.txt`).

## Verification

`zaap.Verify` (used by `-verify` and `scripts/validate-release`) never mounts
the image. It checks:

- the `koly` trailer signature/version and that the XML plist and data fork
  lie inside the file;
- the `resource-fork`/`blkx` table (`mish` header, version, runs and
  terminator), the data-fork CRC32 and the master CRC32 derived from the blkx
  checksums;
- expansion of raw, zero/ignore and zlib-compressed runs to reconstruct the
  disk payload (so native UDZO images are verified too);
- the `tash-zaap` metadata (version, architecture, bundle/binary names, binary
  SHA-256 and size);
- for the pure-Go image: `ImageVariant: 1`, exact GPT region coverage in the
  8 `blkx` tables with per-region CRC32s, the protective MBR, primary/backup
  GPT headers and tables (CRCs, GUIDs, partition bounds), the `Apple_HFS`
  partition, and an independent parse of the HFS+ volume header, catalog
  B-tree, extents/attributes forks, file contents, modes and symlink;
- the `Info.plist`, `zaap.json` and extracted Mach-O executable (magic and CPU
  type matching the architecture, exact SHA-256 and byte-for-byte content);
- the `Applications` symlink target `/Applications`;
- with `-binary`, that the extracted binary equals the supplied file (and for
  native HFS+ images, that the metadata SHA-256 matches and the uncompressed
  payload contains the built binary).

## Staging safety

`ValidateRelPath`, `SafeJoin` and `WriteStagedFile` reject absolute paths,
drive letters, colons, backslashes, NUL bytes, empty/dot/dot-dot components and
components ending in spaces or dots. Directory creation walks components with
`Lstat`, refuses to traverse or overwrite symlinks, and never writes outside
the staging root. Option values for bundle/binary names and document names are
validated before staging.

## Tests

```sh
CGO_ENABLED=0 go test ./scripts/zaap
```

The tests build images for both architectures, inspect the `koly` trailer and
resource plist, extract and compare the embedded Mach-O payload, verify
deterministic output, exercise corruption/tampering detection, and check path
traversal and symlink-escape protection.
