# Changelog

All notable changes to Tash are documented in this file. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and versions follow the release policy in `README.md` (patch `+0.0.1`, minor `+0.1`).

## [1.2.1] - 2026-12-23

### Added

- Native, self-contained installer executables for all nine release targets: Windows `tash_1.2.1_windows_<arch>_setup.exe` and Unix `tash_1.2.1_<goos>_<arch>_installer` for Linux, macOS and FreeBSD. Each embeds the target binary, `README.md`, `LICENSE.md`, `NOTICE` and `TERMS.md`; requires accepting the embedded Terms & Conditions (`--accept-terms` or typing `YES`); installs the binary and docs; records and verifies Terms acceptance; sets `TASH_HOME` and `PATH` or profile blocks; and attempts optional Tailscale and Go installation.
- Portable archives for all nine targets (`tash_<version>_windows_<arch>_portable.zip`, `tash_<version>_<goos>_<arch>_portable.tar.gz`) containing only the binary, idempotent `tash.cmd`/`tash.sh` launcher (pins `TASH_HOME` to `tash-home/` beside the binary) and docs (`README.md`, `LICENSE.md`, `NOTICE`, `TERMS.md`).
- Offline, zoomable world map fix: aspect-ratio-preserving projection with letterboxed ocean margins, full 360°×180° world visible at zoom 1, zoom clamped to 1–9, plus toggleable DERP relays and labels.
- Release validation tool (`scripts/validate-release`, `make validate`) checking all 27 expected artifacts, `SHA256SUMS`, executable headers, Go build metadata, embedded version, installer payload/docs, portable contents/modes/launchers and host `--version` output.
- CI workflow (`.github/workflows/ci.yml`): `go test ./...` and `go vet ./...` on Ubuntu, Windows and macOS; `go test -race ./...` on Ubuntu; full cross-build plus release validation on Ubuntu.
- `plugins.inherit_env` setting (default `false`) for plugin host-environment policy. Default restricted mode passes an allowlisted base environment plus `TASH_*` and manifest `env`; `true` inherits the host environment.
- Documentation: rewritten `README.md`; updated `docs/plugins.md`, `docs/config.md` and `docs/tashnet.md`; new `CONTRIBUTING.md`, `SECURITY.md` and this `CHANGELOG.md`.
- Test coverage for Docker, Tailscale, snapshot, platform, execx, Tashnet agent/client, plugin security and NAS concurrency/replacement/timeout behavior.

### Changed

- Centralized version management in the root `VERSION` file (`1.2.1`), consumed by `Makefile`, `scripts/build.ps1`, `scripts/build.sh`, `scripts/portable` and `scripts/validate-release`; `internal/version` is kept in sync and checked by a test.
- Build scripts now emit native installer executables and portable archives directly; retired script-based installers are no longer built, shipped or referenced in user documentation.
- Portable archives include only the binary, portable launcher and docs (`README.md`, `LICENSE.md`, `NOTICE`, `TERMS.md`).
- `execx` cancellation now terminates the child and its process tree (process group on Unix, `taskkill /PID <pid> /T /F` with direct-kill fallback on Windows) and supports an explicit environment-replacement option.
- Plugin manifests and entry resolution evaluate symlinks and require the resolved entry to stay inside the resolved plugin folder as a regular file; plugins remain unsandboxed and run with user privileges (now documented explicitly).
- Tailscale, Docker and snapshot collection tolerate missing binaries, malformed output, timeouts, permission errors and tools disappearing at runtime without taking down the dashboard.
- Snapshot history now guards against network counter decreases (no unsigned underflow).

### Fixed

- NAS concurrent uploads can no longer over-consume the quota: quota checks and commits are serialized per NAS root across TUI, CLI and agent requests.
- NAS file replacement no longer deletes an existing file before a retry rename; uploads and local downloads stage to temporary files and replace atomically with backup/restore fallback so the original survives failures.
- NAS usage accounting no longer ignores traversal/inspection errors: `info`, listings and quota checks propagate errors and fail closed instead of treating incomplete scans as reliable usage.
- NAS path validation and filesystem operations are serialized per root, revalidated under the lock at commit time, and downloads verify the opened handle; symlink/traversal protections hardened and documented (including the external-process caveat).
- Tashnet agent enforces a 30-second per-read idle deadline for request bodies, refreshed before each read, so stalled uploads time out and clean partial files while slow progressing large uploads succeed. Deadlines are cleared per request for keep-alive connections.
- Tashnet inbox uploads allocate and open files atomically with `O_EXCL`, retrying filename collisions (up to 16 attempts) instead of failing check-then-open races under concurrent uploads.
- Workspace dashboard resilience: Tailscale missing at startup or uninstalled while Tash is running no longer crashes or blanks the dashboard; the Network page reports Tailscale as unavailable and other pages/actions remain usable.
- NAS page ignores stale loading responses from earlier requests/folders, preventing old results from overwriting newer ones or clearing busy state incorrectly.
- Map rendering no longer stretches the world; zoom 1 shows the complete world with correct aspect ratio.
- Removed merge-conflict markers and outdated install instructions from `README.md`.

### Security

- Fixed plugin entry symlink escapes by resolving plugin directories and entries with `filepath.EvalSymlinks` and enforcing containment plus regular-file checks.
- Mitigated host environment leakage into plugins by defaulting to a restricted allowlist environment (`plugins.inherit_env: false`), with an explicit opt-in for inherited host environments; documented that plugins are never sandboxed.
- Hardened NAS quota enforcement, file replacement, error-propagating accounting and path validation as described above.
- Bounded Tashnet uploads with per-read idle deadlines and atomic inbox allocation, and documented agent/server limits, key handling and threat model in `SECURITY.md`.

## Earlier releases

- **1.2.0 / 1.1.x**: interactive dashboard, embedded 30-app catalog, Docker and Tailscale views, offline world map, NAS page, Tashnet agent and peer tools, plugins, themes, configurable clock/navigation/keybindings, configurable clock and navigation positions, Terms acceptance flow, and pure-Go builds for Windows, Linux, macOS and FreeBSD.
