# Changelog

All notable changes to Tash are documented in this file. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and versions follow the release policy in `README.md` (patch `+0.0.1`, minor `+0.1`).

## [1.2.4] - 2027-01-02

### Added

- **UI resolution scale**: Settings → Appearance → Resolution scale adjusts Tash's layout metrics from 75% to 200% in Windows-like steps (`75, 80, 90, 100, 110, 120, 125, 150, 175, 200`). Saved as `ui_scale` in `config.json` (default `100`, clamped to 75–200); it scales the navigation sidebar width and panel padding without changing terminal glyph size or the minimum terminal thresholds.
- **Full services and ports on `!`**: pressing `!` (rebindable `alerts`) now shows active alerts plus a complete **Services & Ports** list with each service's address/port, status, detail and every listening socket with protocol, bind address, process name and PID. The Deck Status card stays compact and points to `!`.
- **Complete keybinding coverage**: every page shortcut is now a named, rebindable action — Deck, Network (including details), Docker (including tab switching), Catalog, Map, NAS, Pi-hole, Plugins, the plugin catalog and plugin module pages, Settings card reordering, About (including the Logo view) and global actions. Page actions are scoped to their page, global actions always win, and actions on different pages may share the same key; existing custom bindings remain valid.
- **Richer Tashnet peers**: same-network peers now share location, a performance summary (CPU cores/model/usage, memory, swap, load, process count, uptime and network totals), per-mount storage usage and NAS usage/quota. `/v1/stats` returns the full snapshot from a cached background collector; discovery attaches these details to peer entries so Network details show performance, storage and NAS information and point to remote NAS browsing.
- **Remote NAS browsing**: select any same-network peer with `p` (`nas_device`) on the NAS page to list, upload, download, create folders, delete and preview files on that peer's NAS over Tashnet. Peers with sharing disabled report their disabled state instead of pretending to be empty; quota and enable/disable controls stay local-only.
- **Regression tests** for resolution scaling, alert/services overlays, single-line editor footers, full keybinding coverage/scoped conflicts, Tashnet stats/discovery/cache/disabled NAS and remote NAS browsing.

### Changed

- Resolution scaling is configured in Settings and `config.json` (`ui_scale`), with scaled sidebar width and panel padding across every page.
- Theme editor and gradient editor now show a single concise footer hint line instead of two.
- Tashnet stats are collected in the background at agent start and refreshed every 10 seconds; `/v1/stats` briefly waits for the first snapshot and falls back to a quick summary instead of blocking peers. Partial discovery entries expire quickly so storage/NAS details appear as soon as the full snapshot is ready.
- When the NAS module is enabled but sharing is disabled, `/v1/stats` reports a disabled `NASInfo` with the configured quota/free space without creating or scanning the NAS folder.
- Network device details show a Tashnet peer's location, performance, disks and NAS summary; the NAS page labels remote targets clearly and preserves each peer's own enabled/disabled state.
- Version stamped as `1.2.4` (`Solstice`) across `VERSION`, `internal/version`, builds, installers, portable archives, DMGs and docs.
- ZAAP pure-Go macOS disk images now build a real HFS+ volume inside a GPT-partitioned UDIF image (protective MBR, primary/backup GPT, Apple_HFS partition, per-region compressed blkx tables, `ImageVariant: 1`) instead of the old single-run ISO9660 image that macOS rejected with “no volume”.

### Fixed

- macOS `.dmg` images created on non-macOS hosts failed to mount with a “no volume” error; the pure-Go packager now emits the partitioned HFS+/GPT layout macOS diskimages expects, and `scripts/validate-release` plus `zaap -verify` independently parse and verify the GPT and HFS+ structures, files, modes, symlink and payload.
- Tashnet peer details no longer stay blank while the stats snapshot is warming up; stale partial cache entries are refreshed instead of hiding storage and NAS data for the full discovery TTL.
- Remote NAS browsing no longer shows the local device's disabled warning or allows local quota/enable actions to affect this device while a peer is selected.

## [1.2.3] - 2026-12-31

### Added

- **Rainbow theme**: a seventh built-in theme (`rainbow`) with an animated, continuously shifting full-hue palette — described in Settings as “VERY COOL!”. It works with `--theme rainbow`, the theme editor and all pages/overlays.
- **Pi-hole integration**: a new Pi-hole page with DNS blocking controls, query summary, top domains, top clients and recent queries, plus a Deck card and `pihole` config (`url`, `api_token`, `password`, `timeout_seconds`). Pi-hole v6 password and legacy v5 API token auth are supported.
- **Tashnet location and SSH**: Tashnet agents share this device's resolved location with peers unless `tashnet.hide_location` disables it; same-network peers can opt in to remote command execution with `tashnet.allow_ssh` (off by default). Devices can ping each other over Tashnet and the Network page shows latency, location and SSH availability. New agent endpoints `/v1/ping` and `/v1/ssh`.
- **Plugin catalog**: the Plugins page and `tash plugins catalog` list downloadable plugins from `github.com/nypryt/Tash-Plugins`, keeping only entries with valid plugin-format manifests, with install/remove from the UI and CLI. The empty state explains where the catalog lives.
- **Plugin extensibility**: plugins can add/rename/remove modules, add/rename/remove settings, add tabs, add dedicated Deck cards, register custom Catalog apps, and declare permissions and per-plugin concurrency (1–8). Disabled or broken plugins contribute nothing; plugin settings persist under `plugin_config`; plugin modules/tabs/cards/settings render dynamically across navigation, Settings, Deck and detail pages. Built-in modules, settings and the `TASH_*` environment namespace remain reserved.
- **Installer dependency prompts**: when Tailscale or Go is missing, the Windows and Unix installers ask whether to install each tool (`[Y/n]`) instead of silently skipping or forcing installation; `--skip-tailscale`, `--skip-go` and `--no-tools` still bypass the prompts. Installer probes are injectable for tests.
- **NAS previews and backups**: opening files in the NAS page previews text in Tash, opens images/GIFs/videos/audio in the desktop viewer, and falls back to a download or toast when no desktop viewer is available. New SHA-256-manifest NAS backup, verified restore and integrity verification (`nas_backup.go`, `tash nas backup|restore|verify`), persistent baseline index, UI actions (`b` backup, `v` verify, `s` download, `w` website sync) and website-account NAS sync (`tash nas website`, `/api/sync`).
- **Website account integration**: Tashnet key-derived login codes (`tash net webcode`), dashboard uploads (`tash net websync`, auto-sync) and NAS summary/backup details synced to the Tash website at `https://tashsite.pages.dev` (source `github.com/nypryt/tashsite`).
- **Status Deck card and alerts**: a new default-on **Status** card summarizes IPs, services/ports, devices (Tailscale/Tashnet/Docker), up/down state and active alerts. Alerts detect NAS corruption and unexpected service/container shutdowns across snapshots, open with `!` (rebindable), appear in Status/Activity and toast on errors.
- **Explicit downgrade support**: `tash update --version VERSION` / `--ref REF` (and Settings → Updates → Install / downgrade version) resolves and installs an older Tash release over the running executable. `config.json` now preserves unknown fields from newer versions when saved, so downgrading keeps modern settings/data and re-upgrading later keeps them.
- **Web terminal on port 9090**: `tash webterm` (Settings → Network → Web terminal) serves an xterm.js terminal bound to the machine's Tailscale address on port 9090, with keyboard and touch controls (Ctrl, Alt, Esc, Tab, arrows, paste) for phones and other devices. Token/cookie auth, origin checks, a four-session cap and fail-closed Tailscale binding are built in.
- **ZAAP macOS disk images**: `scripts/zaap` packages the `darwin-amd64` (Intel) and `darwin-arm64` (Apple Silicon) binaries into `.dmg` images with a `Tash.app` bundle, `Applications` symlink and docs. On macOS it uses `hdiutil` UDZO with injected `tash-zaap` metadata; elsewhere it builds a deterministic pure-Go UDIF/ISO9660 DMG. Build scripts emit and checksum both DMGs and `scripts/validate-release` verifies them.
- **About “Logo” view**: pressing ` on the About page toggles a full-screen “Logo” view: cmatrix-style digital rain in the active theme with the TASH wordmark centered and glowing.
- Tests for plugin extensions/catalog/runtime UI, Pi-hole, Tashnet ping/SSH/location, NAS backups/restore/verify and previews, alerts/status card, webterm, ZAAP, self-update install/checksum/rollback/downgrade flow, installer prompts and config downgrade preservation.

### Changed

- Version stamped as `1.2.3` in `VERSION`, `internal/version`, build scripts, installers, portable archives, DMGs, docs and tests.
- Settings now include Pi-hole connection fields, Tashnet location/SSH toggles, WebTerm controls, an install/downgrade version action, plugin settings/card toggles and plugin module/setting renames, plus rebindable keys for alerts, NAS backup/verify/website/download and Pi-hole actions.
- **Self-update now installs Tash itself**: `tash update` (and Settings → Updates → Check for update) downloads the matching platform binary (or portable archive) from the GitHub Release, verifies it against the release `SHA256SUMS`, checks that it reports the expected version, and atomically replaces the running executable with a backup and rollback on failure; `--dest DIR` installs a copy to a folder. Refs or channels without a published binary are built from source with the installed Go toolchain and installed the same way. No source archive is downloaded to Downloads. Restart Tash to use the new version.
- Global search (`/`) indexes every page, setting, app, plugin, container and dynamic plugin module; every key binding except `Ctrl+C` can be rebound.
- NAS page shortcuts now include `b` backup, `v` verify, `w` website sync and `s` download.
- Installer/portable release artifacts for macOS now accompany ZAAP `.dmg` images; release validation checks all 29 artifacts including both DMGs.
- Docs updated for the new features, config fields, plugin manifest extensions, Tashnet endpoints and ZAAP.

### Fixed

- Demo-mode refresh no longer discards live plugin extensions/statuses, so plugin cards, settings and catalog apps keep working in demo mode.
- NAS media previews on remote peers without a desktop viewer now download a copy to Downloads instead of failing silently; local media opens with the platform viewer and falls back to a toast when none exists.
- Config saves keep fields unknown to the running version at top level and in nested objects, and future schema numbers are not lowered on save.

### Security

- Self-update downloads are verified against the release `SHA256SUMS` before installation, the installed binary must report the expected version, and an update that fails verification rolls back to the previous executable. Checksum mismatches fail closed without falling back to a source build.
- Tashnet SSH remains opt-in per device (`tashnet.allow_ssh: false` by default), requires the shared-network bearer token, refuses peers on another network, caps command output and enforces timeouts.
- Web terminal binds only to the Tailscale address by default, requires a random per-start token (query or HttpOnly cookie), checks Origin/Host, limits concurrent sessions and refuses to start outside Tailscale unless explicitly allowed.
- Plugin catalog installations validate manifests and plugin IDs before writing into the plugins folder; plugin extensions reject reserved built-in IDs and unknown permissions.

## [1.2.2] - 2026-12-26

### Added

- Deck display customization: the Disk card can show `C:` only, `D:` only, both drives combined, or both drives separately (`display.disk_mode`: `c`, `d`, `combined`, `separate` or via `:disk c|d|combined|separate`), and the System card adds a tolerant GPU meter directly under the CPU meter plus toggles for the GPU meter, sparklines and network rates (`display.show_gpu`, `display.show_sparklines`, `display.show_net_rates`). GPU discovery queries `nvidia-smi` and, on Linux, the DRM sysfs counters for NVIDIA, AMD, Intel and Virtio GPUs; missing hardware, drivers or tools never fail a snapshot.
- Appearance settings: `show_gradient` disables gradient coloring, `show_host` hides the header hostname and `show_footer_hints` hides the key-hint footer (toasts stay visible).
- True-color custom theme editor (`:theme editor` or Settings → Custom theme editor): a live hue/saturation color wheel, brightness controls and direct 8-bit RGB channel editing covering all 16,777,216 accent colors; `s`/`[`/`]` or `1`–`6` switch between the editable palette slots `primary`, `secondary`, `accent`, `good`, `warn` and `bad`. `primary` is the seed accent and the other slots follow the palette derived from it unless explicitly overridden; overrides matching the derived color are dropped, and hand-edited extra slot overrides are preserved. Enter saves a named theme as JSON under the Tash config `themes/` folder and applies it immediately. Built-in themes are reserved, invalid/corrupt theme files are ignored, and unknown themes fall back to `aurora`. Custom themes also work with `tash --theme NAME` and `tash render --themes`.
- Gradient customization (`:gradient editor` or Settings → Gradient colors): a live blended preview and the same hue/saturation color wheel, brightness controls and 8-bit RGB channel editing edit the Start and End stops; `s`/`[`/`]` or `1`/`2` switch stops, `r` resets to the active theme's colors, Enter applies and saves `gradient_from`/`gradient_to` (`#RRGGBB`, optional and normalized uppercase) to `config.json`, and Esc cancels. Empty or invalid stops fall back to the active theme's Primary → Secondary gradient across the header wordmark, About banner, Terms header and Settings previews; `show_gradient: false` keeps flat accents while the gradient editor still previews full color with a warning. Settings shows a live preview for the gradient accent and gradient colors rows.
- Privacy mode (`:privacy` or Settings → Privacy mode): ANSI-aware redaction replaces sensitive values with `#` while preserving widths and colors across every page, overlay and detail view, with a `PRIVATE` header badge. Blur categories (emails, hostnames, locations, IP addresses, paths, network names, file names and plugin details) can be toggled individually; the redaction lexicon is built from the current snapshot, config and plugins.
- Catalog expanded to 42 curated apps (40 Docker Compose stacks + 2 native installers) in 14 categories, adding `Finance` and `Automation`: Jellyseerr, PhotoPrism, Paperless-ngx, Stirling-PDF, Actual Budget, Homebox, Node-RED, ntfy, SearXNG, ChangeDetection.io, Umami and Docmost. All Compose templates remain embedded and token-validated.
- Installer Terms acceptance now accepts case-insensitive affirmative variants (`y`, `yes`, `yep`, `yea`, `sure`, `accept`, `accepted`, `agree`, `ok` and similar) at the `[y/N]` prompt; empty input, EOF or anything else still cancels before making changes.
- Test coverage for GPU probing, Deck display modes/rendering, theme editor palette editing (multi-slot overrides, primary re-derivation, legacy themes) and persistence, gradient endpoint validation/rendering and the gradient editor (wheel/RGB, preview, reset, apply, cancel, ASCII/small sizes, privacy frames), privacy redaction, Tailscale-off/uninstall resilience and settings toggles.

### Changed

- Project license aligned to the PolyForm Noncommercial License 1.0.0 across `LICENSE.md`, `NOTICE`, `TERMS.md`, installer/payload metadata, version metadata, About page, config schema and documentation; attribution to Nypr Studioz, Opencode and Nypr retained.
- Version stamped as `1.2.2` in `VERSION`, `internal/version`, build scripts, installers, portable archives, docs and tests.
- Deck, Network, Settings, About and Help overlays updated for the new display, theme, gradient editor, privacy and catalog features; demo snapshot includes a GPU sample.
- Agent `/v1/stats` includes a quick-collection path so lightweight stats requests report system/GPU data without a full Docker/Tailscale scan.
- CI installs the current stable Go toolchain while `go.mod` keeps Go 1.21 as the language minimum. Go 1.21-linked Mach-O test binaries lack `LC_UUID`, which dyld on macOS 26 rejects with `missing LC_UUID load command` / `abort trap`; Go 1.25.9+ includes the linker fix.

### Fixed

- Tash no longer crashes when Tailscale is not installed, is stopped or needs login, returns malformed/empty/timed-out status or is uninstalled while Tash is running; the Network page, Deck card and overlays degrade to unavailable/offline states and snapshots keep retrying.
- Windows CI: Compose template tests now normalize CRLF line endings before structural checks.
- Windows/macOS CI: plugin symlink containment tests compare resolved targets by file identity (`os.SameFile`) instead of exact path strings, tolerating Windows 8.3 short paths and macOS `/private/var` canonicalization.
- `ShowGradient`, `ShowHost` and `ShowFooterHints` are honored by the renderer (previously `ShowGradient` was only applied on the About page).
- Demo/empty snapshots render safely without GPU, Tailscale, Docker or NAS data.

### Security

- Privacy mode redacts sensitive literals and patterns in the final rendered frame without altering ANSI escapes or column widths, including in ASCII-only mode and overlays, and fails safe by enabling all categories when privacy is enabled with none selected.
- Custom theme files are validated against slug/accent/color rules and written atomically with owner-only permissions.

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
