# Tash: Your network, at a glance.

**Tash** is a customizable, single-binary terminal dashboard and companion CLI for the machines and services behind your network. Docker, Tailscale, encrypted Tashnet peer-to-peer tools, an offline embedded app catalog, custom plugins and a zoomable world map live together in one fast, keyboard-first window on Windows, macOS and Linux.

```
 ◆ TASH  ›  Deck                                   DEMO  ·  5s  ·  Sat 13:01:22  ·  ⌂ aurora-node
╭─ Navigation ───────╮ ╭─ ▤ System ──────── 16 cores · x86_64 ─╮ ╭─ ◈ Tailscale ──────────── Connected ─╮
│  ◈ Deck        1   │ │ aurora-node           Windows 11 Pro  │ │ foxgrove.ts.net        ● 6/9 online   │
│  ⇄ Network     2   │ │ Uptime 3d 7h 22m · 412 procs          │ │ This device  aurora-node · 100.10…    │
│  ▣ Docker      3   │ │ CPU  32.7%  ▁▃▅▆█▆▅▄▁▃▃▅█▆█   │ │ ● atlas               macOS · London  │
│  ▤ Catalog     4   │ │ ██████████████░░░░░░░░░░░░░░░░░░░░░   │ │ ● kite                  Linux · Tokyo │
│  ◎ Map         5   │ ╰───────────────────────────────────────╯ ╰───────────────────────────────────────╯
│  ✦ Plugins     6   │ ╭─ ⇄ Tashnet ───────────── Agent on ─╮ ╭─ ▣ Docker ─────────────── 7 running───╮
│  ⚙ Settings    7   │ │ ● agent listening   tn-7c3e9a1b4…   │ │ 7 running / 8 total · Docker 27.5.1   │
│  ⓘ About       8   │ │ 5 peers on this Tashnet · 5 total   │ │ ● jellyfin   ● tash-pi-hole   ● …     │
```

<<<<<<< HEAD
 > -> Run `tash render --demo --page deck` , or `tash --demo` to explore the live dashboard with simulated data.
=======
 > -> Run `tash render --demo --page deck`, or `tash --demo` to explore the live dashboard with simulated data.
>>>>>>> c6b5e7a (Fix catalog scrolling and add NAS feature)

---

## Highlights

- **Deck**: a customizable first page of live cards: **System** (CPU and memory gauges, disk usage, load, uptime, process count, network rates), **Tailscale**, **Tashnet**, **Docker**, **Plugin Widgets**, **Quick Actions** and **Activity**. Hide, show or reorder cards in Settings.
- **Network**: Tailscale tailnet devices with online state, DERP relay, latency and shared locations; Tashnet agent controls, peer discovery, messages, file drops, key management and ping; start/stop the embedded agent from the TUI.
- **Docker**: containers, Compose stacks and images with start, stop, restart, live logs, removal and a detail view; stack rows show the Compose file and point to the Catalog for changes; auto-detects the Docker socket/daemon and Compose v2.
- **Catalog**: 30 curated apps embedded in the binary (28 Docker Compose stacks + 2 native installers), 12 categories, search, detail pages, Compose previews, one-key install/uninstall, port-conflict checks, and **no network fetch for catalog data**.
- **Map**: an offline, zoomable world map with embedded continent outlines (no tiles, no internet), plotting Tailscale devices and DERP relays. Locations resolve from manual config override → Tailscale shared location → nearest DERP relay. Toggle relays and labels, pan, zoom and inspect points.
- **Tashnet**: encrypted device-to-device messaging, stats and file drops between devices that share one Tashnet network key, carried over Tailscale (WireGuard) with a derived bearer token, peer discovery, and an embedded authenticated agent.
- **Plugins**: drop-in scripts or programs in a folder that return widgets as JSON; built-in sample plugin, enable/disable, run-now, auto-refresh, per-plugin config and timeouts.
- **Settings**: themes, refresh interval, compact mode, Unicode/ASCII symbols, borders, header clock, animations, auto-hide unused cards, module visibility, map options, Tashnet settings, plugin controls, deck card reordering, all written back to `config.json`.
- **Themes**: `aurora`, `nord`, `gruvbox`, `dracula`, `solarized`, `mono`. Press `t` from any page to cycle; TrueColor output is forced for `tash render` even when piped.
- **CLI companion**: `version`, `doctor`, `render` (demo or live), `catalog`, `net`/`tashnet`, `plugins`, `config` for scripting, automation and diagnostics.
- **Keyboard-first**: eight pages on keys `1`–`8`, a command palette (`:`), full help (`?`), scrollable detail overlays, prompt and confirm dialogs, toasts, and a responsive layout with a sidebar on wide terminals, a compact nav strip on narrow ones, and a friendly "too small" screen below 64×16.

## Platform support

| Platform | Architectures | Notes |
| --- | --- | --- |
| **Windows** | `amd64`, `arm64`, `386` | PowerShell, cmd and Windows Terminal; winget-based native install plans. |
| **macOS** | `arm64` (Apple Silicon), `amd64` (Intel) | Pure-Go static binaries. Build with Go 1.21 for the lowest supported deployment target: macOS 10.15 Catalina (Intel) and macOS 11 Big Sur (Apple Silicon). |
| **Linux** | `amd64`, `arm64`, `arm` (v7) | Distributions with `/proc`; WSL is detected. |

Tash is written in pure Go (no cgo) and compiles to static, dependency-free binaries. The only tool dependencies at runtime are optional: Docker, Tailscale, PowerShell for the sample plugin on Windows, Python or Node.js if you use those plugin entry types, and whatever system package manager the catalog's native install plans use.

## Quick start

Requirements: **Go 1.21 or newer** to build. No runtime dependencies for the dashboard itself.

```sh
# Run the interactive dashboard straight from source
go run ./cmd/tash

# Explore with simulated data (no system calls, nothing to install)
go run ./cmd/tash --demo

# Build a binary for the current platform
go build -o tash ./cmd/tash        # Windows: go build -o tash.exe ./cmd/tash
```

On first launch Tash creates a default `config.json` (see [Configuration](#configuration)) and opens on the Deck. Press `?` for the full key map, `:` for the command palette, and `q` to quit.

Ready-made cross-platform builds live in `scripts/` and the `Makefile`:

```sh
make build          # current platform into ./dist
make cross          # Windows (amd64/arm64/386), Linux (amd64/arm64/arm), macOS (amd64/arm64)
make test           # go test ./...
```

On Windows without `make`:

```powershell
pwsh ./scripts/build.ps1 -Target all
# Windows PowerShell 5.1 also works:
powershell -ExecutionPolicy Bypass -File .\scripts\build.ps1 -Target all
```

See [Building & releasing](#building--releasing) for version stamping and output names.

## Using the dashboard

| Area | Keys |
| --- | --- |
| **Global** | `1`–`8` jump to pages · `Tab`/`Shift+Tab` cycle visible pages · `r` refresh · `t` cycle theme · `:` command palette · `?` help · `q`/`Ctrl+C` quit · `Esc` clear search / close overlay |
| **Deck** | `c` Catalog · `d` Docker · `n` Network · `m` Map · `s` Settings · `p` Plugins · `:` commands |
| **Network** | `↑`/`↓` or `j` move · `p` ping device · `Enter` details · `s` message selected peer · `f` send file · `a` start/stop Tashnet agent · `g` generate new network key · `k` show key & joining info |
| **Docker** | `↑`/`↓` or `j`/`k` move · `[`/`]` or `←`/`→` switch Containers/Stacks/Images · `s` start/stop · `R` restart · `l` live logs · `d` remove (asks first) · `c` open Catalog |
| **Catalog** | `/` search · `c`/`C` cycle categories · `↑`/`↓` or `j`/`k` move · `Enter` details & Compose preview · `i` install · `u` uninstall · `o` open web UI or homepage |
| **Map** | Arrows or `h j k l` pan · `+`/`-` zoom · `a` auto-fit · `g` toggle DERP relays · `L` toggle labels · `n`/`p` next/previous point · `Enter` details |
| **Plugins** | `↑`/`↓` or `j`/`k` select · `Space`/`e` enable/disable · `o` run now · `n` create sample plugin · `R` reload folder · `Enter` details |
| **Settings** | `↑`/`↓` or `j`/`k` move · `←`/`→` or `Enter` change/cycle/adjust/run · `Space` toggle · `t` cycle theme · `Esc` back |
| **About** | `o` repository · `d` docs · `i` issues |

The **command palette** (`:`) accepts page names (`deck`, `network`, `docker`, `catalog`, `map`, `plugins`, `settings`, `about`), actions (`refresh`, `theme`, `agent`, `key`, `help`, `quit`) and plugin commands (`plugin run`, `plugin sample`, `plugin reload`).

Dashboard flags:

```
tash [--demo] [--config PATH] [--theme NAME] [--ascii] [--compact] [--no-borders] [--version]
```

## Command line

```
tash                                  Launch the interactive dashboard
tash render [flags]                   Render one frame (demo or live) to stdout
tash doctor [--fast] [--json]         Check config, folders, tools and content
tash catalog <command> ...            List, inspect, install, uninstall, render Compose
tash net|tashnet <command> ...        Status, key, ping, message, file, agent
tash plugins <command> ...            List, run, sample, dir
tash config <command> ...             Path, show, validate, init, backup
tash version [--short] [--json]       Version, commit, build date and platform
```

Flags can be placed before or after positional arguments (`tash catalog install jellyfin --yes` and `tash net status --json` both work).

### `tash render`

Renders a single frame without needing a TTY: ideal for screenshots, docs, CI smoke tests and status banners.

```sh
tash render --demo --page deck --width 120 --height 36
tash render --demo --page map --theme nord --width 140 --height 40 > map.ansi
tash render --demo --page about --ascii --no-color
tash render --page docker --width 100 --height 30     # live snapshot
tash render --pages                                   # list valid page names
tash render --themes                                  # list theme names
```

Flags: `--demo`, `--page` (with aliases such as `home`, `tailscale`, `containers`, `apps`, `world`, `preferences`, `info`), `--width` 20–500 (default 120), `--height` 8–200 (default 36), `--theme`, `--ascii`, `--compact`, `--no-borders`, `--config PATH`, `--no-color`, `--color` (default true, forces TrueColor even when redirected), `--pages`, `--themes`.

### `tash doctor`

Prints a grouped, read-only report: version/platform, config file and Tashnet key validity (never the key itself), folders, Docker and Tailscale probes, Tashnet agent health, embedded catalog counts and plugin status. Exits non-zero on failures. `--fast` skips Docker/Tailscale/agent probes; `--json` emits machine-readable checks.

### `tash catalog`

```sh
tash catalog list [--category CAT] [--search TEXT] [--kind docker|system] [--json]
tash catalog categories [--json]
tash catalog show <id> [--compose] [--json]
tash catalog compose <id>
tash catalog install <id> [--yes] [--dry-run]
tash catalog uninstall <id> [--yes] [--purge] [--dry-run]
```

- **Docker apps** render the embedded Compose template, write it to `<stacks>/<id>/compose.yaml` and run `docker compose -p tash-<id> -f <file> up -d --remove-orphans`. Data lives under `<data>/<id>`. Uninstall runs `compose down`; `--purge` also deletes the data and stack folders. Port conflicts and missing Docker/daemon/Compose v2 are checked first.
- **System apps** (Tailscale, Docker) print the embedded per-OS plan and run it interactively in your terminal (PowerShell on Windows, `/bin/sh` on Unix) so `sudo` / UAC prompts work.

See [docs/catalog.md](docs/catalog.md) for the embedded app list and how to add apps.

### `tash net` (alias `tash tashnet`)

```sh
tash net status [--json]                     Key state, agent, peers, messages
tash net key [--new] [--show] [--json]       Network ID, or generate/save a new key
tash net ping <host> [--timeout SECONDS]     tailscale ping
tash net stats <ip> [--port N] [--json]      CPU/memory stats from a peer agent
tash net message <ip> <text...> [--from NAME] Send a message to a peer
tash net file <ip> <local-path>              Send a file into a peer's inbox
tash net agent [--ip ADDR]                   Run the Tashnet agent in the foreground
```

See [docs/tashnet.md](docs/tashnet.md) for the protocol, security model and endpoints.

### `tash plugins`

```sh
tash plugins list [--json]
tash plugins run <id> [--json]
tash plugins sample
tash plugins dir
```

See [docs/plugins.md](docs/plugins.md) for the manifest schema, input/output JSON and a worked example.

### `tash config`

```sh
tash config path
tash config show [--json] [--reveal]     Tashnet key is redacted unless --reveal
tash config validate [--json]
tash config init [--force]
tash config backup
```

## Configuration

Config lives in the OS user config directory under `Tash/config.json`; set `TASH_HOME` to keep everything (config, data, stacks, plugins, inbox) in a portable folder.

| OS | Default root |
| --- | --- |
| Windows | `%AppData%\Tash\` |
| macOS | `~/Library/Application Support/Tash/` |
| Linux / WSL | `~/.config/Tash/` (or `$XDG_CONFIG_HOME/Tash/`) |

Inside the root: `config.json`, `data/` (Docker app data), `stacks/` (generated Compose files), `plugins/`, `inbox/` (Tashnet file drops), plus `logs/` and `cache/` helpers.

Highlights of what `config.json` controls (see [docs/config.md](docs/config.md) for every field and default):

- **Appearance:** `theme`, `compact`, `use_unicode`, `show_borders`, `show_clock`, `animations`, `refresh_seconds`
- **Modules & Deck:** show/hide Docker, Tailscale, Tashnet, Catalog, Plugins and Map; show/hide and reorder the seven Deck cards; `auto_hide_unused`
- **Map:** `show_relays`, `show_labels`, `show_grid`, `auto_fit`
- **Network & Tashnet:** probe timeout, discovery TTL, ping timeout, port, device name, auto-discovery, network key, inbox location
- **Plugins:** folder override, default timeout, auto-run, `disabled_plugins`, per-plugin `plugin_config`
- **Locations:** manual overrides keyed by device name / MagicDNS name, resolved before Tailscale shared locations and DERP relays

Saving is atomic and keeps owner-only permissions where the OS supports it. `tash config backup` copies the file next to itself with a timestamp.

## Tashnet in one minute

1. Generate a network key once: `tash net key --new` (or press `g` on the Network page). The key looks like `tsk_` + 43 base64url characters (32 random bytes).
2. Put the same key into every device that should join: on the other device open Settings → **Network key**, press `Enter` and paste it (or set `tashnet.key` in its `config.json`).
3. Start the agent: the TUI starts it automatically once Tailscale is connected and a key is set (toggle with `a` on Network). For headless use, run `tash net agent`. It binds to your device's Tailscale IP on port `47821` (configurable) and only answers on the encrypted tailnet.
4. Peers on the same network are discovered automatically; authenticated endpoints exchange stats, messages and files. Requests carry `Authorization: Bearer <SHA-256("tashnet-auth-v1|" + key)>`.

`tash net key` prints a public Network ID (`tn-…`, a truncated hash of the key) so you can compare devices without revealing the secret. Never share the network key itself; anyone who has it can join your Tashnet.

## Plugins in one minute

```sh
tash plugins sample        # creates <plugins>/sample with plugin.json + script
tash plugins run sample
```

A plugin is a folder under the plugins directory with a `plugin.json` manifest and an entry script or program. Tash sends a JSON context on stdin and reads widgets from stdout:

```json
{"widgets":[{"title":"Disk","value":"72% used","detail":"1.4 TB free","status":"ok","sparkline":[61,64,68,72]}]}
```

Plain text, a single widget object or an array of widgets are also accepted. `.ps1`, `.sh`, `.py`, `.js`, `.cmd`/`.bat` and native executables are supported. Plugins refresh on their own interval (default 60s), show up as Deck widgets and on the Plugins page, and can be enabled/disabled or run on demand.

## Building & releasing

```
make build                 # current platform -> ./dist/tash[.exe]
make cross                 # all targets below -> ./dist
make test                  # go test ./...
make vet                   # go vet ./...
make fmt                   # go fmt ./...
make clean                 # remove ./dist ./bin
make run                   # go run ./cmd/tash --demo
```

| Target | GOOS | GOARCH | Extra |
| --- | --- | --- | --- |
| `windows-amd64` | windows | amd64 | `GOAMD64=v1` (runs on any x86-64 CPU) |
| `windows-arm64` | windows | arm64 | Native ARM64 Windows |
| `windows-386` | windows | 386 | 32-bit Windows |
| `linux-amd64` | linux | amd64 | `GOAMD64=v1`, static |
| `linux-arm64` | linux | arm64 | |
| `linux-armv7` | linux | arm | `GOARM=7` |
| `darwin-amd64` | darwin | amd64 | Intel macOS; deployment target follows the Go toolchain |
| `darwin-arm64` | darwin | arm64 | Apple Silicon |

All builds use `CGO_ENABLED=0` and `-trimpath -ldflags "-s -w -X …"`. Version metadata is injected into `tash.dev/tash/internal/version`:

```
-X tash.dev/tash/internal/version.Version=<version>
-X tash.dev/tash/internal/version.Commit=<commit>
-X tash.dev/tash/internal/version.Date=<RFC3339 build date>
```

`scripts/build.sh` (bash) and `scripts/build.ps1` (PowerShell) build every target by default, or just the ones you name (for example `scripts/build.sh windows-amd64 darwin-arm64`, or `pwsh ./scripts/build.ps1 -Target windows-amd64,darwin-arm64`). Both scripts write SHA-256 checksums to `dist/SHA256SUMS`.

### macOS minimum version

Tash avoids cgo and ships a pure-Go binary. The minimum macOS version is whatever the Go toolchain that builds it supports: **Go 1.21** binaries run on **macOS 10.15 Catalina or later (Intel)** and **macOS 11 Big Sur or later (Apple Silicon)**. Building with Go 1.21 (the version declared in `go.mod`) therefore gives the lowest possible deployment target; newer toolchains may raise it. For older Intel Macs where Docker Desktop is unsupported, the catalog's Docker notes suggest `brew install colima docker docker-compose && colima start`.

## Project layout

```
cmd/tash/               CLI entry point: dashboard, render, doctor, catalog, net, plugins, config
internal/ui/            Bubble Tea app, pages (deck, network, docker, catalog, map, plugins, settings, about),
                        overlays, themes, ANSI-aware layout components and static render API
internal/config/        config schema, defaults, validation, atomic save, backup, redaction
internal/tashnet/       network keys, auth tokens, agent HTTP server, client, peer discovery, controller
internal/catalog/       embedded catalog.json, compose/*.yaml templates, renderer, Docker installer
internal/plugins/       plugin discovery, manifest validation, runner, widget parser, sample generator
internal/docker/        Docker CLI + daemon inspection, containers/stacks/images/logs/actions
internal/tailscale/     Tailscale CLI inspection, ping, shared locations, DERP relay map
internal/snapshot/      background collector combining all data sources
internal/demo/          animated demo snapshot used by --demo and render --demo
internal/geo/           offline continent polygons, projection, view math, world map renderer
internal/sysinfo/       CPU, memory, swap, load, disks, network rates (gopsutil)
internal/platform/      OS-specific paths, shell/open helpers, admin detection, WSL detection
internal/execx/         safe command execution with timeouts and interactive shell helper
internal/version/       product metadata and ldflags-injected build info
docs/                   detailed guides (config, catalog, tashnet, plugins)
scripts/                cross-platform build scripts
```

## Testing & quality

```sh
go test ./...      # catalog integrity/rendering, Tashnet key+agent round trip, plugins, UI render matrix, CLI helpers
go vet ./...
gofmt -l .
```

The UI test suite renders every page across wide, narrow and tiny terminals (down to 1×1), all themes, ASCII mode, compact mode and borderless mode, asserting frames never exceed the requested width or height and that key content (branding, copyright, page data) is present. A saved visual check can be produced with `tash render --demo --page <page> --width 120 --height 36`.

## Documentation

- [docs/config.md](docs/config.md): config schema, defaults, environment variables, keybindings
- [docs/catalog.md](docs/catalog.md): embedded catalog, app list, install/uninstall flow, adding apps
- [docs/tashnet.md](docs/tashnet.md): network keys, protocol, endpoints, security model, CLI
- [docs/plugins.md](docs/plugins.md): plugin manifests, I/O contract, examples, troubleshooting

## License & copyright

Copyright © 2026 Tash Project. All rights reserved.

Tash is released under the [Apache 2.0 License](LICENSE). It is built with Go and open-source packages including Bubble Tea, Lip Gloss, gopsutil, go-runewidth, termenv and x/ansi; their licenses and trademarks belong to their respective authors.
