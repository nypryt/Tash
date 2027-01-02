# Tash: Your network, at a glance.

**Tash** is a customizable, single-binary terminal dashboard and companion CLI for the machines and services behind your network. Docker, Tailscale, encrypted Tashnet peer-to-peer tools and shared NAS storage, an offline embedded app catalog, custom plugins and a zoomable world map live together in one fast, keyboard-first window on Windows, macOS, Linux and FreeBSD.

```
 ◆ TASH  ›  Deck                                                  DEMO    ·  DEMO  ·  Tue 17:39:18
╭─ Navigation ───────╮ ╭─ ▤ System ───── 16 cores · x86_64 ─╮ ╭─ ◈ Tailscale ───────── Connected ─╮
│  ◈ Deck        1   │ │ aurora-node         Windows 11 Pro │ │ foxgrove.ts.net      ● 6/9 online │
│  ⇄ Network     2   │ │ Uptime 3d 7h 22m · 412 procs · lo… │ │ This device  aurora-node · 100.1… │
│  ▣ Docker      3   │ │                                    │ │ ● atlas                 macOS · … │
│  ▤ Catalog     4   │ │ CPU  14.8%                         │ │ ● kite                  Linux · … │
│  ◎ Map         5   │ ╰────────────────────────────────────╯ ╰───────────────────────────────────╯
│  ▦ NAS         6   │
│  ✦ Plugins     7   │ ╭─ ⇄ Tashnet ───────────── Agent on ─╮ ╭─ ▣ Docker ──────────── 7 running ─╮
│  ⚙ Settings    8   │ │ ● agent listening   tn-7c3e9a1b4d… │ │ 7 running / 8 total  ·  Docker 2… │
│  ⓘ About       9   │ │ 5 peers on this Tashnet · 5 total… │ │ ● jellyfin                   8096 │
│                    │ │ ◫ ember Grafana…           44m ago │ │ ● tash-pi-hole               8089 │
│  ─ STATUS ──────── │ │ ◫ kite Backup …            21m ago │ │ ● tash-uptime-kuma           3001 │
│  ● Tailscale Conn… │ ╰────────────────────────────────────╯ ╰───────────────────────────────────╯
│  ● Tashnet on · 5… │
│  ● Docker  7/8 up  │ ╭─ ✦ Plugin Widgets ───── 4 widgets ─╮ ╭─ ⌁ Quick Actions ─────────────────╮
│  ● Plugins 4 acti… │ │ ◆ Weather                     18°C │ │  c  Catalog   d  Docker           │
│  ● Catalog 42 apps │ │   Partly cloudy · San Francisco    │ │  n  Network   m  Map              │
│                    │ │ ◆ CI Build                 passing │ │  p  Plugins   s  Settings         │
│                    │ │   tash/main · 3m 12s               │ │                                   │
│                    │ ╰────────────────────────────────────╯ ╰───────────────────────────────────╯
│                    │
│                    │ ╭─ ◔ Activity ────────────────────────────────────────────────── 9 events ─╮
│                    │ │ ● Container tash-minecraft is Exited (0) 2 hours ago            just now │
│                    │ │ ● Plugin battery ran in 95 ms                                    25s ago │
│                    │ │ ● Plugin ci-build ran in 812 ms                                  40s ago │
│                    │ │ ● Plugin weather ran in 420 ms                                    2m ago │
╰────────────────────╯ ╰──────────────────────────────────────────────────────────────────────────╯
 c catalog  ·  d docker  ·  n network  ·  m map  ·  s settings  ·  p plugins  ·  : commands
 ? help

```
> -> Run `tash render --demo --page deck` , or `tash --demo` to explore the live dashboard with simulated data.
---

## Highlights

- **Deck**: a customizable first page of live cards: **Status** (IPs, compact services/ports summary, devices and active alerts — press `!` for the full services and ports list), **System** (CPU, GPU and memory gauges, disk usage with C: only / D: only / combined / separate modes, load, uptime, process count, sparklines and network rates), **Tailscale**, **Tashnet**, **Docker**, **Pi-hole**, **Plugin Widgets**, **Quick Actions** and **Activity**. The GPU meter sits directly under the CPU meter and degrades gracefully when no supported GPU or tool is present. Hide, show or reorder cards in Settings.
- **Network**: Tailscale tailnet devices with online state, DERP relay, latency and shared locations; Tashnet agent controls, peer discovery, messages, file drops, key management, location sharing and opt-in SSH access. Same-network peers share location, performance (CPU, memory, swap, load, uptime, network totals), per-disk storage and NAS usage on the Network details view, and ping Tashnet devices to see their latency; start/stop the embedded agent from the TUI.
- **Pi-hole**: a dedicated Pi-hole page with DNS blocking on/off, query summary, top domains, top clients and recent queries, backed by a Deck card. Works with Pi-hole v6 passwords and legacy v5 API tokens; configure URL and credentials in Settings.
- **Docker**: containers, Compose stacks and images with start, stop, restart, live logs, removal and a detail view; stack rows show the Compose file and point to the Catalog for changes; auto-detects the Docker socket/daemon and Compose v2.
- **Catalog**: 42 curated apps embedded in the binary (40 Docker Compose stacks + 2 native installers), 14 categories, search, detail pages, Compose previews, one-key install/uninstall, port-conflict checks, and **no network fetch for catalog data**.
- **Map**: an offline, zoomable world map with embedded continent outlines (no tiles, no internet), plotting Tailscale devices and DERP relays. The projection preserves the world's aspect ratio with letterboxed ocean margins, so zoom 1 shows the whole world correctly. Locations resolve from manual config override → Tailscale shared location → nearest DERP relay. Toggle relays and labels, pan, zoom and inspect points.
- **Tashnet**: encrypted device-to-device messaging, stats and file drops between devices that share one Tashnet network key, carried over Tailscale (WireGuard) with a derived bearer token, peer discovery, and an embedded authenticated agent with bounded read deadlines and atomic inbox file allocation.
- **NAS**: Tashnet's shared storage space. Browse, upload, download, create folders, delete and preview files on the local NAS or on any same-network peer over the encrypted tailnet (press `p` to switch devices; remote peers report their own enabled/disabled state and quota), with a configurable per-device quota, live folder listing and share enable/disable. Open files directly from the NAS: text previews in Tash, while images/GIFs/videos/audio open in the desktop viewer, with a download fallback when no viewer exists. Create SHA-256-manifest **backups**, **restore** them after verification, run **integrity checks** against a saved baseline, and sync NAS details to your Tash website account. Uploads are quota-checked under a per-root lock, staged to hidden temporary files and committed atomically; replacement failures preserve the original file, and incomplete usage scans are reported as errors instead of being trusted. It has its own module toggle and can be hidden like any other page.
- **Plugins**: drop-in scripts or programs in a folder that return widgets as JSON; built-in sample plugin, enable/disable, run-now, auto-refresh, per-plugin config, timeouts and cancel/process-tree cleanup. The Plugins page also lists downloadable plugins from `github.com/nypryt/Tash-Plugins` (valid plugin-format entries only) with install/remove, and plugins can extend Tash itself: add, rename or remove modules, add/rename/remove settings, add tabs and dedicated Deck cards, register custom Catalog apps, and declare permissions and concurrency. By default plugins receive a small allowlisted environment plus `TASH_*` and manifest `env` instead of your full host environment; `plugins.inherit_env: true` passes everything through for trusted plugins. Plugins are **not sandboxed** and run with your user privileges.
- **Settings**: resolution scale (75%–200%, Windows-like presets `75, 80, 90, 100, 110, 120, 125, 150, 175, 200` scaling the sidebar width and panel padding), themes and a multi-slot true-color theme editor, gradient accents plus a gradient color editor with live preview and hue color wheel, header hostname, footer key hints, Display controls (disk mode C: / D: / combined / separate, GPU meter, sparklines, network rates), refresh interval, compact mode, Unicode/ASCII symbols, borders, header clock with configurable format and IANA timezone (or system time), navigation bar position (left/right/top/bottom), module visibility including NAS and Pi-hole, map options, Tashnet settings (location sharing, SSH), Pi-hole and Web terminal settings, privacy mode with per-category blur controls, plugin controls including the restricted-environment toggle and plugin extensions, deck card reordering, update/downgrade installs, user-rebindable shortcuts for every page and global action (except `Ctrl+C`), and **Key Bindings**, all written back to `config.json`.
- **Themes**: seven built-in themes (`aurora`, `nord`, `gruvbox`, `dracula`, `solarized`, `mono`, and the animated **rainbow** theme) plus your own custom themes. Press `t` any page to cycle; run `:theme editor` (or Settings → Custom theme editor) for the live true-color hue/saturation color wheel, brightness controls and 8-bit RGB channel editing covering all 16.7 million accent colors, with `s`/`[`/`]` or `1`–`6` selecting the `primary`, `secondary`, `accent`, `good`, `warn` and `bad` palette slots. Run `:gradient editor` (or Settings → Gradient colors) to customize the `gradient_from`/`gradient_to` Start and End stops with a live blended preview, `r` reset to the active theme's colors, Enter to apply and Esc to cancel. Saved themes are exported as JSON into the `themes/` folder, survive config reloads and work with `tash --theme NAME` and `tash render --themes`. TrueColor output is forced for `tash render` even when piped.
- **Alerts and Status**: the Status card and `!` overlay track failures such as NAS corruption, unexpected service or container shutdowns, Pi-hole outages and collector warnings, and `!` also lists every service and listening port with address, status, process name and PID; active alerts are also merged into Activity and shown as error toasts.
- **About “Logo”**: press ` on the About page for the full-screen **Logo** view — cmatrix-style digital rain in the active theme with the glowing TASH wordmark centered in it.
- **Web terminal**: `tash webterm` serves a browser terminal (xterm.js) on port 9090 over Tailscale, with keyboard and touch controls (Ctrl, Alt, Esc, Tab, arrows, paste) for phones and other devices. It can also be started from Settings → Network → Web terminal.
- **Self-updates and downgrades**: check for updates on the stable or Beta channel and install Tash itself over the running executable, or explicitly install an older version (`tash update --version …` / Settings → Updates → Install / downgrade version). Published releases download the platform binary, verify its SHA-256 against the release `SHA256SUMS`, validate the reported version and replace the executable atomically with rollback on failure; unreleased refs are built from source with Go and installed the same way. Downgrades preserve your data and `config.json` keeps fields from newer versions, so re-upgrading keeps modern settings. Restart Tash after an in-place update.
- **Privacy mode**: toggle with `:privacy` or in Settings to blur emails, hostnames, locations, IP addresses, file paths, network names, file names and plugin details across every page, overlay and detail view. A `PRIVATE` badge marks the header while active, and the blur categories are individually customizable.
- **CLI companion**: `version`, `doctor`, `render` (demo or live), `catalog`, `net`/`tashnet`, `nas`, `plugins`, `config`, `update`, `webterm`, `terms` for scripting, automation and diagnostics.
- **Keyboard-first**: up to nine pages with digit keys `1`–`9`. Page numbers stay contiguous when modules are hidden, so the digits always match what is on screen. Navigation sits in a left/right sidebar or a top/bottom strip; narrow terminals collapse the sidebar into a compact strip. Includes a command palette (`:`), full help (`?`), scrollable detail overlays, prompt and confirm dialogs, wrapped footer hints and toasts. Every frame stays inside the terminal width minus its last column to avoid wrap corruption on Windows Terminal and ConPTY.
- **Resilient collectors**: Tailscale, Docker and Tashnet are optional. If Tailscale is missing at startup, stopped, half-installed, or uninstalled while Tash is running, Tash never crashes: the Network page, Deck card and overlay report it as unavailable or offline, snapshots keep retrying gracefully, and the rest of the dashboard (Docker, Catalog, Map, Settings and plugins) keeps working.
- **No emoji**: only monochrome Unicode symbols and box drawing, with a strict ASCII fallback (`--ascii` or `use_unicode: false`).

## Platform support

| Platform | Architectures | Notes |
| --- | --- | --- |
| **Windows** | `amd64`, `arm64`, `386` | PowerShell, cmd and Windows Terminal; winget-based native install plans. |
| **macOS** | `arm64` (Apple Silicon), `amd64` (Intel) | Pure-Go static binaries. Build with Go 1.21 for the lowest supported deployment target: macOS 10.15 Catalina (Intel) and macOS 11 Big Sur (Apple Silicon). |
| **Linux** | `amd64`, `arm64`, `arm` (v7) | Distributions with `/proc`; WSL is detected. |
| **FreeBSD** | `amd64` | Pure-Go static binary; NAS and dashboard work without cgo. |

Tash is written in pure Go (no cgo) and compiles to static, dependency-free binaries. The only tool dependencies at runtime are optional: Docker, Tailscale, PowerShell for the sample plugin on Windows, Python or Node.js if you use those plugin entry types, and whatever system package manager the catalog's native install plans use.

## Install

Release assets include a native installer executable for every supported target and a **portable archive for all nine targets**. Installers and portable builds both require accepting the embedded **Tash Terms & Conditions** (warranty disclaimer and limitation of liability) before use; the installers record your acceptance in `config.json`.

### Windows installer

Native Windows installer executables are named `tash_<version>_windows_<arch>_setup.exe` — for 1.2.4:

- `tash_1.2.4_windows_amd64_setup.exe`
- `tash_1.2.4_windows_arm64_setup.exe`
- `tash_1.2.4_windows_386_setup.exe`

Run the one for your architecture from PowerShell or cmd:

```powershell
.\tash_1.2.4_windows_amd64_setup.exe --accept-terms
```

Without `--accept-terms` the installer prints the Terms notice and asks you to type `YES`; empty input, EOF or anything not recognized as affirmative (`y`, `yes`, `yep`, `yea`, `sure`, `accept`, `accepted`, `agree`, `ok`, and similar variants, case-insensitive) cancels before any file, environment variable or PATH change is made. The installer is a self-contained native executable: it embeds `tash.exe`, `README.md`, `LICENSE.md`, `NOTICE` and `TERMS.md`. It installs `tash.exe` and the docs into `%LOCALAPPDATA%\Programs\Tash`, sets the user environment variable `TASH_HOME` to `%APPDATA%\Tash`, adds the install folder to your user `PATH` (and current session), runs the installed binary to record Terms acceptance (`tash terms --accept`) and verifies it with `tash terms --json`, and installs **Tailscale** and **Go** when they are missing (via winget, with official-download fallbacks). A failed optional tool install prints a warning with the download link; the Tash install still succeeds.

Options: `--accept-terms`, `--dir PATH` (install folder), `--home PATH` (folder for `TASH_HOME`), `--skip-tailscale`, `--skip-go`, `--no-tools`, `--no-path`, `--version`, `-h`/`--help`.

### Linux, macOS and FreeBSD installer

Native Unix installer executables are named `tash_<version>_<goos>_<arch>_installer`, for example:

- `tash_1.2.4_linux_amd64_installer`, `tash_1.2.4_linux_arm64_installer`, `tash_1.2.4_linux_armv7_installer`
- `tash_1.2.4_darwin_amd64_installer`, `tash_1.2.4_darwin_arm64_installer`
- `tash_1.2.4_freebsd_amd64_installer`

Make it executable if needed and run it:

```sh
chmod +x ./tash_1.2.4_linux_amd64_installer
./tash_1.2.4_linux_amd64_installer --accept-terms
```

Without `--accept-terms` the installer asks you to accept the Terms with `[y/N]`; empty input, EOF or anything not recognized as affirmative cancels before making changes. Like the Windows installer, it embeds the Tash binary, docs and Terms and verifies the installed binary's version after copying. It installs:

- `tash` to `~/.local/bin` (change the prefix with `--dir PATH` or `--prefix PATH`),
- docs to `~/.local/share/tash`,
- `TASH_HOME` to `~/.config/Tash` on Linux and FreeBSD (honoring `XDG_CONFIG_HOME`) or `~/Library/Application Support/Tash` on macOS, unless `--home PATH` is given,
- an idempotent profile block delimited by `# >>> tash installer >>>` and `# <<< tash installer <<<` in `~/.profile` (plus `~/.bashrc` or `~/.zshrc` based on `$SHELL`) that exports `TASH_HOME` and adds the install and optional Go bin folders to `PATH`.

It also installs **Tailscale** and **Go** when missing (best effort): Homebrew cask on macOS, the official Tailscale installer script or `pkg` on Linux/FreeBSD, and official Go archives with checksum verification where available. Failures print a warning and download link without failing the Tash installation.

Options: `--accept-terms`, `--dir PATH`, `--prefix PATH` (alias for `--dir`), `--home PATH`, `--skip-tailscale`, `--skip-go`, `--no-tools`, `--no-path`, `--version`, `-h`/`--help`. With `--no-path`, Tash is installed and `TASH_HOME` is exported for the current session only; shell profiles are not edited. With `--no-tools`, Tailscale and Go are not checked or installed. When Tailscale or Go is missing, both installers prompt `[Y/n]` before installing each tool; `--skip-tailscale`, `--skip-go` and `--no-tools` bypass the prompts.

### macOS disk images (ZAAP)

Each macOS target also ships as a ZAAP-built `.dmg` disk image:

- `Tash-1.2.4-darwin-amd64.dmg` — Intel Macs
- `Tash-1.2.4-darwin-arm64.dmg` — Apple Silicon Macs

Open the DMG, then drag `Tash.app` onto the `Applications` shortcut. The volume also contains `README.md`, `LICENSE.md`, `NOTICE` and `TERMS.md`. The DMG is an application disk image, **not** a bootable macOS OS installer; booting it as a virtual machine disk will report that no bootable disk was found. ZAAP (`scripts/zaap`) creates a compressed `hdiutil` UDZO image on macOS and a deterministic pure-Go HFS+/GPT UDIF image on other hosts; see [scripts/zaap/README.md](scripts/zaap/README.md).

### Portable builds

Every target also ships as a self-contained portable archive that unpacks to `tash-<version>-portable/`:

- Windows: `tash_<version>_windows_<arch>_portable.zip` — contains `tash.exe`, `tash.cmd`, `README.md`, `LICENSE.md`, `NOTICE` and `TERMS.md`.
- Linux, macOS, FreeBSD: `tash_<version>_<goos>_<arch>_portable.tar.gz` — contains `tash`, `tash.sh`, `README.md`, `LICENSE.md`, `NOTICE` and `TERMS.md`.

Extract the archive and run `tash.cmd` (or `tash.exe`) on Windows, or `./tash.sh` (or `./tash`) on Unix. The bundled `tash.cmd` / `tash.sh` launcher sets `TASH_HOME` to `tash-home/` beside the binary (the Unix launcher honors an already-set `TASH_HOME`), so configuration, plugins, Compose files, NAS files and inbox stay inside the extracted folder and it can be moved or copied. Portable archives contain only the binary, launcher and documentation — there are no installer scripts inside.

## Quick start

Requirements: **Go 1.21 or newer** to build. No runtime dependencies for the dashboard itself.

```sh
# Run the interactive dashboard straight from source
go run ./cmd/tash

# Explore with simulated data (no system calls, nothing to install)
go run ./cmd/tash --demo

# Accept the Terms & Conditions from the command line
go run ./cmd/tash terms --accept

# Build a binary for the current platform
go build -o tash ./cmd/tash        # Windows: go build -o tash.exe ./cmd/tash
```

On first launch Tash creates a default `config.json` (see [Configuration](#configuration)) and opens on the Deck. Until `terms_accepted` is true it shows the Terms & Conditions acceptance screen; run `tash terms --accept` (or use the installer) to accept, then press `?` for the full key map, `:` for the command palette, and `q` to quit.

Ready-made cross-platform builds, native installers and portable archives live in `scripts/` and the `Makefile`:

```sh
make build          # current platform into ./dist/tash[.exe]
make cross          # all 9 targets: binaries, installers, portable archives + dist/SHA256SUMS
make validate       # verify the release artifacts in ./dist
make test           # go test ./...
make vet            # go vet ./...
```

On Windows without `make`:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\build.ps1 -Target all
# PowerShell 7 also works:
pwsh ./scripts/build.ps1 -Target all
```

On Unix, or from Git Bash on Windows:

```sh
bash scripts/build.sh all
```

See [Building & releasing](#building--releasing) for version stamping, artifact names and validation.

## Using the dashboard

| Area | Keys |
| --- | --- |
| **Global** | `1`–`9` jump to the visible page with that number (contiguous after hiding modules) · `Tab`/`Shift+Tab` cycle visible pages · `r` refresh · `t` cycle theme · `/` global search · `!` alerts and full services/ports · `:` command palette · `?` help · `q`/`Ctrl+C` quit · `Esc` clear search / close overlay. Every key except `Ctrl+C` can be rebound in Settings → Key Bindings |
| **Deck** | `c` Catalog · `d` Docker · `n` Network · `m` Map · `s` Settings · `p` Plugins · `:` commands |
| **Network** | `↑`/`↓` or `j` move · `p` ping device · `l` Tashnet ping and latency · `x` run a command over Tashnet SSH (peer must allow SSH) · `Enter` details (location, performance, storage, NAS) · `s` message selected peer · `f` send file · `a` start/stop Tashnet agent · `g` generate new network key · `k` show key & joining info · `c` open Catalog |
| **Docker** | `↑`/`↓` or `j`/`k` move · `[`/`]` or `←`/`→` switch Containers/Stacks/Images · `s` start/stop · `R` restart · `l` live logs · `d` remove (asks first) · `c` open Catalog |
| **Catalog** | `/` search · `←`/`→` (or `c`/`C`, `h`/`l`, `[`/`]`) previous/next category · `↑`/`↓` or `j`/`k` move · `Enter` details & Compose preview · `i` install · `u` uninstall · `o` open web UI or homepage |
| **Map** | Arrows or `h j k l` pan · `+`/`-` zoom · `a` auto-fit · `g` toggle DERP relays · `L` toggle labels · `n`/`p` next/previous point · `Enter` details |
| **NAS** | `↑`/`↓` or `j`/`k` move · `Enter`/`→` open folder or preview/open file · `←`/`Backspace` up one folder · `u` upload · `n` new folder · `d` delete (asks first) · `o` open/preview selected file · `s` download to Downloads/TashNAS · `p` switch local/peer · `e` or `Space` enable/disable · `a` change quota · `b` backup with SHA-256 manifest · `v` integrity check · `w` sync NAS details to your Tash website account. All NAS keys except `Space` are rebindable |
| **Pi-hole** | `R` refresh · `b` toggle DNS blocking · `w` open Pi-hole admin UI. Rebindable |
| **Plugins** | `↑`/`↓` or `j`/`k` select · `Space`/`e` enable/disable · `o` run now · `n` create sample plugin · `R` reload folder · `Enter` details · `c` toggle downloadable catalog from `nypryt/Tash-Plugins` · `i` install/update catalog plugin · `d` remove catalog plugin · `Esc` (rebindable `plugins_catalog_back`) back to local plugins. Plugin module pages: `o` run · `←`/`→` switch tabs · `Esc` back |
| **Settings** | `↑`/`↓` or `j`/`k` move · `←`/`→` or `Enter` change/cycle/adjust/run · `Space` toggle · `t` cycle theme · `Esc` back. Includes appearance (resolution scale 75%–200%, gradient accents, gradient colors editor with live preview, header hostname, footer hints), Display (disk mode, GPU meter, sparklines, network rates), clock format and timezone (system or IANA), navigation bar position (left/right/top/bottom), module visibility including NAS and Pi-hole, Pi-hole connection, Tashnet location/SSH, Web terminal, privacy mode and per-category blur controls, plugins and plugin extensions, self-updates/downgrade installs, and Key Bindings |
| **About** | `o` website · `s` website source · `d` docs · `i` issues · `l` legal · `` ` `` toggle **Logo** (cmatrix-style rain + glowing TASH wordmark) |

The **command palette** (`:`) accepts page names (`deck`, `network`, `docker`, `catalog`, `map`, `nas`, `plugins`, `settings`, `about`), actions (`refresh`, `theme`, `theme editor`, `gradient editor`, `themes`, `privacy`, `disk c`, `disk d`, `disk combined`, `disk separate`, `gpu`, `agent`, `key`, `help`, `quit`) and plugin commands (`plugin run`, `plugin sample`, `plugin reload`).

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
tash nas <command> ...                Info, ls, upload, download, mkdir, rm, quota, enable, disable
tash plugins <command> ...            List, run, sample, dir
tash config <command> ...             Path, show, validate, init, backup
tash update [flags]                   Check, install, upgrade or downgrade Tash itself
tash webterm [flags]                  Browser terminal (xterm.js) served over Tailscale
tash terms [--accept] [--json]        Read the Terms & Conditions and acceptance state
tash version [--short] [--json]       Version, commit, build date and platform
```

Flags can be placed before or after positional arguments (`tash catalog install jellyfin --yes` and `tash net status --json` both work). Commands marked as gated (`catalog`, `net`, `nas`, `plugins`) require accepted Terms.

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

Prints a grouped, read-only report: version/platform, config file and Tashnet key validity (never the key itself), folders, Docker and Tailscale probes, Tashnet agent health, embedded catalog counts and plugin status. A missing Tailscale or Docker installation is reported as unavailable rather than crashing the report or dashboard. Exits non-zero on failures. `--fast` skips Docker/Tailscale/agent probes; `--json` emits machine-readable checks.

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
tash net webcode                             Print your website login code
tash net websync [--on|--off]                Upload the dashboard to your website account
tash net agent [--ip ADDR]                   Run the Tashnet agent in the foreground
```

Tashnet agents advertise this device's location unless `tashnet.hide_location` is on, and accept `/v1/ping` from same-network peers. Remote command execution (`POST /v1/ssh`, used by `x` on the Network page) is strictly opt-in with `tashnet.allow_ssh` and requires the shared Tashnet key. See [docs/tashnet.md](docs/tashnet.md) for the protocol, security model and endpoints.

### `tash nas`

```sh
tash nas info [--json]                                         Usage, quota and folder
tash nas ls [path] [--peer IP] [--port N] [--json]             List the local or a peer's NAS
tash nas upload <local> <remote> [--peer IP]                   Upload a file into the NAS
tash nas download <remote> <local> [--peer IP]                 Download a file from the NAS
tash nas mkdir <path> [--peer IP]                              Create a folder
tash nas rm <path> [--recursive] [--yes] [--peer IP]           Delete a file or folder
tash nas backup [dest.zip] [--peer IP] [--website]             Archive the NAS with a SHA-256 manifest
tash nas restore <archive.zip> [--overwrite] [--yes]           Verify and restore a backup into the NAS
tash nas verify [--update] [--json]                            Check for corruption / update the baseline
tash nas website [--dry-run] [--site URL]                      Sync NAS details to your website account
tash nas quota [SIZE] [--json]                                 Show or change the allocation (10G, 512M, 2T)
tash nas enable | disable [--json]                             Toggle sharing this device's NAS
```

All commands accept `--config PATH`. `tash nas` is gated like `catalog`, `net` and `plugins`: accept the Terms with `tash terms --accept` first. Quota changes and uploads are serialized per NAS root so concurrent CLI, TUI and agent operations cannot over-commit the allocation.

Backups are zip archives with `tash-nas-manifest.json` recording per-file SHA-256 hashes; restore verifies every hash before writing unless `--overwrite`/`--yes` confirm replacement, and integrity verification compares the current NAS against the persisted baseline index (created/updated by backups and `tash nas verify --update`). Failures raise the `nas-corruption` alert in the dashboard.

### `tash terms`

```sh
tash terms                 Read the embedded Terms & Conditions (version 1.0)
tash terms --accept        Accept them and save terms_accepted/terms_version to config.json
tash terms --json          Print terms text, version and acceptance state as JSON
```

### `tash plugins`

```sh
tash plugins list [--json]
tash plugins run <id> [--json]
tash plugins sample
tash plugins dir
tash plugins catalog [--json]        # valid downloadable plugins from nypryt/Tash-Plugins
tash plugins install <id>            # download and install a catalog plugin
tash plugins remove <id>
tash plugins config <id> [key=value ...] [--unset KEY]
tash plugins extensions [--json]     # modules, settings, tabs, cards and apps plugins add
```

The Plugins page lists local plugins plus the downloadable catalog from `github.com/nypryt/Tash-Plugins` (only entries with valid plugin-format manifests are shown; the empty state points to the catalog). Plugins can extend Tash with modules, settings, tabs, Deck cards, catalog apps, permissions and concurrency limits; `tash plugins extensions` prints what is currently contributed. See [docs/plugins.md](docs/plugins.md) for the manifest schema, extension fields, environment policy, I/O contract and a worked example.

### `tash config`

```sh
tash config path
tash config show [--json] [--reveal]     Tashnet key is redacted unless --reveal
tash config validate [--json]
tash config init [--force]
tash config backup
```

### `tash update`

```sh
tash update                            # check active channel; install Tash if newer
tash update --beta                     # check the preview branch instead of main
tash update --version 1.2.2            # install an older/newer release by version
tash update --ref V.1.2.1 --dest ./bin # install a specific tag, branch or commit into ./bin/tash
tash update --version 1.2.2 --check    # resolve only, do not download or install
tash update --json
```

`--version` tries `V.<version>`, `v<version>` and the bare version as GitHub refs, resolves the version recorded at that ref, and installs Tash itself: the matching platform release binary (or the binary inside the release portable archive) is downloaded from GitHub Releases, verified against the release `SHA256SUMS`, run with `version --json` to confirm the expected version, then atomically installed over the running executable. The running executable is moved aside as a backup during verification and restored on failure; the previous executable may be kept beside the new one on Windows until the next update because Windows cannot delete a running executable. Restart Tash after an in-place update — existing data and `config.json` are never touched.

Refs without a published binary (for example a branch commit ahead of the latest release) are downloaded to a temporary staging folder, built with the installed Go toolchain (`CGO_ENABLED=0`) and installed the same way; no source archive is left in Downloads. `--dest DIR` installs a copy to `DIR/tash` (`tash.exe` on Windows) instead of replacing the running executable. Older versions are allowed for downgrades: your data is untouched and `config.json` preserves unknown fields from newer versions on save, so re-upgrading later keeps those settings. The same check/install and explicit version/downgrade flow is available in Settings → Updates → Check for update and Install / downgrade version.

### `tash webterm`

```sh
tash webterm                                  # Tailscale IPv4, port 9090 (web_term.port)
tash webterm --port 9090 --no-open
tash webterm --loopback                       # 127.0.0.1 only
tash webterm --addr 100.64.1.5:9090           # explicit Tailscale address
tash webterm --allow-non-tailscale            # opt in to another address / loopback fallback
```

Serves a phone-friendly xterm.js terminal with keyboard and touch keys (Ctrl, Alt, Esc, Tab, arrows, Paste). It binds the machine's Tailscale IPv4 address by default and fails closed when Tailscale is unavailable unless `--loopback` or `--allow-non-tailscale` is given. Each start generates a random token required by the page and WebSocket (URL query or HttpOnly cookie); origins must match the host and concurrent sessions are capped. The server and shell processes stop when the command exits. The same start/stop control is in Settings → Network → Web terminal (persisted as `web_term.enabled`).

## Configuration

Config lives in the OS user config directory under `Tash/config.json`; set `TASH_HOME` to keep everything (config, data, stacks, plugins, inbox, NAS) in a portable folder.

| OS | Default root |
| --- | --- |
| Windows | `%AppData%\Tash\` |
| macOS | `~/Library/Application Support/Tash/` |
| Linux / WSL / FreeBSD | `~/.config/Tash/` (or `$XDG_CONFIG_HOME/Tash/`) |

Inside the root: `config.json`, `themes/` (custom theme JSON files), `data/` (Docker app data), `stacks/` (generated Compose files), `plugins/`, `inbox/` (Tashnet file drops), `nas/` (shared NAS storage), plus `logs/` and `cache/` helpers.

Highlights of what `config.json` controls (see [docs/config.md](docs/config.md) for every field and default):

- **Appearance:** `theme` (built-in name including `rainbow`, or custom theme saved in `themes/`), `ui_scale` (resolution scale 75–200, default `100`), `compact`, `use_unicode`, `show_borders`, `show_gradient`, `gradient_from`/`gradient_to` (optional custom gradient Start/End `#RRGGBB`; empty follows the active theme), `show_host`, `show_footer_hints`, `show_clock`, `clock_format` (Go time layout presets) and `clock_timezone` (system local time when empty, or an IANA zone such as `Europe/Stockholm`), `animations`, `refresh_seconds`, `beta_release`
- **Display:** `display.disk_mode` (`c`, `d`, `combined` or `separate`), `display.show_gpu`, `display.show_sparklines`, `display.show_net_rates`
- **Privacy:** `privacy.enabled` plus `privacy.email`, `privacy.hostnames`, `privacy.locations`, `privacy.ips`, `privacy.paths`, `privacy.network`, `privacy.files` and `privacy.plugins` blur toggles (all default on when privacy mode is enabled without a selection)
- **Navigation & Modules:** `nav.position` (`left`, `right`, `top` or `bottom`); show/hide Docker, Tailscale, Tashnet, Catalog, Plugins, Map, **NAS** and **Pi-hole**; visible page numbers and digit keys stay contiguous; show/hide and reorder the nine Deck cards (`status`, `system`, `tailscale`, `tashnet`, `docker`, `pihole`, `plugins`, `quick`, `activity`); `auto_hide_unused`
- **Key Bindings:** `keymap` rebinds every shortcut except `Ctrl+C` — global actions (`alerts` `!`, `search` `/`, `refresh` `r`, `theme` `t`, …) and page-scoped actions for Deck, Network, Docker, Catalog, Map, NAS, Pi-hole, Plugins/plugin catalog/module pages, Settings card reordering and About (including `` about_logo ``). Page scopes may share keys with other pages; global actions always win. Reserved navigation/editing keys and `Ctrl+C` stay fixed.
- **Pi-hole:** `pihole.url`, `pihole.api_token` (v5), `pihole.password` (v6), `pihole.timeout_seconds`
- **NAS:** `nas.enabled`, `nas.quota_bytes` (default 10 GiB, clamped 1 MiB–10 TiB) and optional `nas.directory`
- **Map:** `show_relays`, `show_labels`, `show_grid`, `auto_fit`
- **Network & Tashnet:** probe timeout, discovery TTL, ping timeout, port, device name, auto-discovery, network key, inbox location, `hide_location` (disable location sharing), `allow_ssh` (opt-in remote commands from same-network peers)
- **Web terminal:** `web_term.enabled`, `web_term.port` (default 9090), optional `web_term.addr`
- **Plugins:** folder override, default timeout, auto-run, `inherit_env` (default `false`; see [docs/plugins.md](docs/plugins.md) and [docs/config.md](docs/config.md)), `disabled_plugins`, per-plugin `plugin_config` (also stores plugin-declared setting values)
- **Locations:** manual overrides keyed by device name / MagicDNS name, resolved before Tailscale shared locations and DERP relays
- **Terms:** `terms_accepted` / `terms_version`, written by `tash terms --accept` and the installers

Saving is atomic and keeps owner-only permissions where the OS supports it. `tash config backup` copies the file next to itself with a timestamp.

## Tashnet in one minute

1. Generate a network key once: `tash net key --new` (or press `g` on the Network page). The key looks like `tsk_` + 43 base64url characters (32 random bytes).
2. Put the same key into every device that should join: on the other device open Settings → **Network key**, press `Enter` and paste it (or set `tashnet.key` in its `config.json`).
3. Start the agent: the TUI starts it automatically once Tailscale is connected and a key is set (toggle with `a` on Network). For headless use, run `tash net agent`. It binds to your device's Tailscale IP on port `47821` (configurable) and only answers on the encrypted tailnet.
4. Peers on the same network are discovered automatically; authenticated endpoints exchange stats, messages, files and NAS operations. Requests carry `Authorization: Bearer <SHA-256("tashnet-auth-v1|" + key)>`.

`tash net key` prints a public Network ID (`tn-…`, a truncated hash of the key) so you can compare devices without revealing the secret. Never share the network key itself; anyone who has it can join your Tashnet. The agent derives its token from the key at startup; rotating the key requires restarting the agent on every device.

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

Entry paths are resolved with symlinks evaluated and must stay inside the plugin folder; escaped symlinks mark the plugin broken. Plugins run with **your** user privileges and are **never sandboxed**. By default they get a small allowlisted base environment plus `TASH_*` and manifest `env`; set `plugins.inherit_env` to `true` only for trusted plugins that need your full host environment. See [docs/plugins.md](docs/plugins.md) for the complete contract.

## Building & releasing

```
make build                 # current platform -> ./dist/tash[.exe]
make cross                 # all 9 targets -> ./dist (binaries, installers, portables, DMGs, SHA256SUMS)
make validate              # verify ./dist with scripts/validate-release
make test                  # go test ./...
make vet                   # go vet ./...
make fmt                   # go fmt ./...
make run                   # go run ./cmd/tash --demo
make clean                 # remove ./dist ./bin
```

| Target | GOOS | GOARCH | Extra |
| --- | --- | --- | --- |
| `windows-amd64` | windows | amd64 | `GOAMD64=v1` (runs on any x86-64 CPU) |
| `windows-arm64` | windows | arm64 | Native ARM64 Windows |
| `windows-386` | windows | 386 | 32-bit Windows |
| `linux-amd64` | linux | amd64 | `GOAMD64=v1`, static |
| `linux-arm64` | linux | arm64 | Static |
| `linux-armv7` | linux | arm | `GOARM=7` |
| `darwin-amd64` | darwin | amd64 | Intel macOS; deployment target follows the Go toolchain |
| `darwin-arm64` | darwin | arm64 | Apple Silicon |
| `freebsd-amd64` | freebsd | amd64 | Static FreeBSD binary |

All builds use `CGO_ENABLED=0` and `-trimpath -ldflags "-s -w -X …"`. The single authoritative release version lives in the root `VERSION` file (currently `1.2.4`). `Makefile`, `scripts/build.ps1`, `scripts/build.sh`, `scripts/portable` and `scripts/validate-release` all consume it; `internal/version.Version` is kept in lockstep with `VERSION` and `go test ./internal/version` enforces the match. Builds stamp:

```
-X tash.dev/tash/internal/version.Version=<version>
-X tash.dev/tash/internal/version.Commit=<commit>
-X tash.dev/tash/internal/version.Date=<RFC3339 build date>
```

`scripts/build.ps1` (PowerShell) and `scripts/build.sh` (bash) build every target by default, or just the ones you name (`scripts/build.sh windows-amd64 darwin-arm64`, `pwsh ./scripts/build.ps1 -Target windows-amd64,darwin-arm64`). Environment overrides: `VERSION` (or `$env:VERSION`), `COMMIT`, `DATE`, `GO`. For each target they produce:

- `dist/tash_<goos>_<arch>[.exe]` — the standalone binary (for example `dist/tash_windows_amd64.exe`, `dist/tash_linux_armv7`, `dist/tash_darwin_arm64`, `dist/tash_freebsd_amd64`).
- `dist/tash_<version>_windows_<arch>_setup.exe` — the native Windows installer executable embedding that target's binary plus docs and Terms.
- `dist/tash_<version>_<goos>_<arch>_installer` — the native Linux, macOS or FreeBSD installer executable embedding that target's binary plus docs and Terms.
- `dist/tash_<version>_<goos>_<arch>_portable.zip` (Windows) or `.tar.gz` (Linux, macOS, FreeBSD) — portable archive containing the binary, the `tash.cmd` or `tash.sh` launcher and `README.md`, `LICENSE.md`, `NOTICE`, `TERMS.md`.
- `dist/Tash-<version>-darwin-<arch>.dmg` — macOS disk image for `darwin-amd64` and `darwin-arm64`, built by [ZAAP](scripts/zaap/README.md) with a `Tash.app` bundle, `Applications` symlink and documentation (native `hdiutil` UDZO on macOS, deterministic pure-Go HFS+/GPT UDIF fallback elsewhere).
- `dist/SHA256SUMS` — SHA-256 checksums (`<digest>  <filename>`) for every binary, installer, portable archive and DMG produced by the run.

### Release validation

After a full build, verify the complete release automatically:

```sh
go run ./scripts/validate-release -dist dist
```

The validator fails (non-zero exit) unless all 29 expected artifacts are present and consistent. It checks:

- exact artifact names for all 9 targets (3 artifacts each, plus a DMG for each of the 2 darwin targets) and `SHA256SUMS` completeness, format and hashes, with no unexpected or obsolete script installers;
- executable headers for each target format (PE, ELF, Mach-O) and Go build metadata (`GOOS`, `GOARCH`, `CGO_ENABLED=0`, `GOARM=7` for `linux-armv7`);
- embedded release version in binaries and installers, and that each installer embeds its matching binary and all docs (`README.md`, `LICENSE.md`, `NOTICE`, `TERMS.md`);
- portable archive entries, permissions, launcher contents (`TASH_HOME` pointing to `tash-home`), embedded binary and docs;
- macOS DMGs: `koly` trailer, resource plist and `tash-zaap` metadata, `blkx` run table/checksums, and the embedded binary payload (`Tash.app/Contents/MacOS/tash`) and `Info.plist` metadata;
- host-native `--version` output for the matching host binary and installer.

The validator runs as part of the CI release job, and `make validate` is a shortcut locally after `make cross`.

### Versioning

Bump the patch component by **+0.0.1** (for example `1.2.2` → `1.2.4`) for small improvements and bug fixes, and bump the minor component by **+0.1** (for example `1.2.x` → `1.3.0`) for a larger batch of changes. Update `VERSION`, keep `internal/version.Version` in sync, and add a `CHANGELOG.md` entry. Do not hard-code version strings elsewhere; let the build scripts stamp metadata.

### Continuous integration

`.github/workflows/ci.yml` runs on pushes and pull requests:

- `go test ./...` and `go vet ./...` on Ubuntu, Windows and macOS;
- `go test -race ./...` on Ubuntu (the race detector needs cgo and a C compiler);
- a full cross-build of all 9 targets via `scripts/build.sh all`, followed by `go run ./scripts/validate-release -dist dist`, on Ubuntu.

CI installs the current **stable** Go toolchain rather than the `go 1.21` language minimum declared in `go.mod`: Go 1.21/older toolchains emit Mach-O test binaries without `LC_UUID`, which dyld on macOS 26 rejects (`missing LC_UUID load command`). Go 1.25.9+ contains the linker fix. The module still builds with Go 1.21 or newer locally.

### macOS minimum version

Tash avoids cgo and ships a pure-Go binary. The minimum macOS version is whatever the Go toolchain that builds it supports: **Go 1.21** binaries run on **macOS 10.15 Catalina or later (Intel)** and **macOS 11 Big Sur or later (Apple Silicon)**. Building with Go 1.21 (the version declared in `go.mod`) therefore gives the lowest possible deployment target; newer toolchains may raise it. For older Intel Macs where Docker Desktop is unsupported, the catalog's Docker notes suggest `brew install colima docker docker-compose && colima start`.

## Project layout

```
cmd/tash/               CLI entry point: dashboard, render, doctor, catalog, net, nas, plugins, config, update, webterm, terms
internal/ui/            Bubble Tea app, pages (deck, network, docker, catalog, map, nas, plugins, settings, about),
                        overlays, themes, ANSI-aware layout components and static render API
internal/config/        config schema v2, defaults, validation, migrations, key binding normalization, atomic save
internal/tashnet/       network keys, auth tokens, agent HTTP server, client, peer discovery, NAS storage/API
internal/catalog/       embedded catalog.json, compose/*.yaml templates, renderer, Docker installer
internal/plugins/       plugin discovery, manifest validation, runner, env policy, widget parser, sample generator
internal/docker/        Docker CLI + daemon inspection, containers/stacks/images/logs/actions
internal/tailscale/     Tailscale CLI inspection, ping, shared locations, DERP relay map
internal/snapshot/      background collector combining all data sources
internal/demo/          animated demo snapshot used by --demo and render --demo
internal/geo/           offline continent polygons, aspect-correct projection, view math, world map renderer
internal/sysinfo/       CPU, memory, swap, load, disks, GPU probe, network rates (gopsutil)
internal/platform/      OS-specific paths, shell/open helpers, admin detection, WSL detection
internal/execx/         bounded command execution with timeouts, output caps and child process-tree termination
internal/version/       product metadata and ldflags-injected build info
docs/                   detailed guides (config, catalog, tashnet, plugins)
scripts/                cross-platform build scripts, native installer sources, portable launchers, archive packer,
                        release validator (scripts/validate-release)
.github/workflows/      CI (tests, vet, race, cross-build and release validation)
VERSION                 authoritative release version consumed by build scripts and validator
CHANGELOG.md            release history
```

## Testing & quality

```sh
go test ./...                                      # full test suite
go vet ./...                                       # static checks
go test -race ./...                                # race detector (requires CGO_ENABLED=1 and a C compiler)
go run ./scripts/validate-release -dist dist       # verify a built release
```

The test suite covers the embedded catalog (42 apps, all Compose templates and fragments) and rendering, UI render matrices across wide, narrow and tiny terminals (down to 1×1), all themes, the true-color theme editor (multi-slot palette coverage, 8-bit RGB round-trips, primary re-derivation, saving/loading legacy and new custom themes) and gradient editor (Start/End stops, live preview, wheel/RGB controls, reset/apply/cancel, endpoint validation and persistence), ASCII mode, compact mode and borderless mode, Deck display modes (disk C:/D:/combined/separate, GPU meter, sparklines, network rates), appearance and privacy toggles, keybinding normalization, clock timezone/format handling, aspect-correct map projection, plus targeted subsystem tests for GPU probing, Docker, Tailscale, snapshot collection, platform helpers, the Tashnet agent and client, execx timeouts and process-tree termination, and plugins.

Security and resilience regressions have dedicated tests: plugin symlink containment and environment policy; NAS concurrent quota accounting, atomic replacement failure injection, incomplete-scan error propagation, symlink/path traversal rejection, upload/download cleanup and concurrent uploads; agent read-deadline idle timeouts and slow progressing uploads; inbox file allocation collision retries; Tailscale missing at startup, stopped/needs-login, malformed or timed-out output, disappearing before exec and being uninstalled while the dashboard is running (every page renders without panicking); privacy-mode redaction of emails, hostnames, locations, IPs, paths, network names, file names and plugin details across pages, overlays and ASCII output without changing frame widths; and malformed or timed-out subsystem responses.

A saved visual check can be produced with `tash render --demo --page <page> --width 120 --height 36`.

## Documentation

- [docs/config.md](docs/config.md): config schema, defaults, environment variables, keybindings, validation
- [docs/catalog.md](docs/catalog.md): embedded catalog, app list, install/uninstall flow, adding apps
- [docs/tashnet.md](docs/tashnet.md): network keys, protocol, endpoints, timeouts, NAS, security model, CLI
- [docs/plugins.md](docs/plugins.md): plugin manifests, environment policy, I/O contract, examples, security notes
- [CONTRIBUTING.md](CONTRIBUTING.md): development setup, tests, coding and commit conventions, release checklist
- [SECURITY.md](SECURITY.md): reporting vulnerabilities, security model and hardening notes
- [CHANGELOG.md](CHANGELOG.md): release history

## License & copyright

Copyright © 2026 Nypr Studioz. All rights reserved.

Tash is released under the [PolyForm Noncommercial License 1.0.0](LICENSE.md). It is built with Go and open-source packages including Bubble Tea, Lip Gloss, gopsutil, go-runewidth, termenv and x/ansi; their licenses and trademarks belong to their respective authors. Use is also subject to the embedded Tash Terms & Conditions (`TERMS.md`).
