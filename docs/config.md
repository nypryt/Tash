# Configuration

Tash keeps everything in one JSON file, `config.json`, plus a few sibling folders. The Settings page writes this file for you, and you can edit it by hand at any time. Every change is validated and clamped to safe ranges when it is loaded or saved, so a bad number or an unknown theme cannot break the dashboard.

Use `tash config path` to print the exact file in use, `tash config validate` to check it, and `tash config backup` before hand-editing.

## Where things live

Tash uses the operating system's user configuration directory:

| Platform | Default root |
| --- | --- |
| Windows | `%AppData%\Tash\` (for example `C:\Users\you\AppData\Roaming\Tash\`) |
| macOS | `~/Library/Application Support/Tash/` |
| Linux / WSL | `$XDG_CONFIG_HOME/Tash/` or `~/.config/Tash/` |

Set **`TASH_HOME`** to keep everything in one portable folder instead. A leading `~` is expanded, and the path is made absolute:

```powershell
# PowerShell (current session)
$env:TASH_HOME = "D:\TashData"
```

```sh
# bash / zsh
export TASH_HOME="$HOME/.tash"
```

The folder layout under the root is:

| Path | Purpose |
| --- | --- |
| `config.json` | All settings, including the Tashnet key. |
| `data/<app-id>/` | Persistent data for catalog Docker apps (bind mounts). |
| `stacks/<app-id>/compose.yaml` | Generated Compose file for each installed catalog app. |
| `plugins/<plugin-id>/` | One folder per plugin with `plugin.json` and its entry script. |
| `inbox/` | Files delivered by Tashnet peers. |
| `logs/`, `cache/` | Helper folders, created on demand. |

The root is created with owner-only permissions (`0700`). `config.json` is written atomically (temporary file, fsync, rename) with `0600` where the OS supports it. On Windows the permission bits are best-effort.

## Default configuration

`tash config init` writes the following. `agent_id` is random on every install, `name` defaults to the machine hostname, and `key` is absent until you generate one.

```json
{
  "version": 1,
  "theme": "aurora",
  "compact": false,
  "animations": true,
  "use_unicode": true,
  "show_borders": true,
  "show_clock": true,
  "refresh_seconds": 5,
  "auto_hide_unused": true,
  "modules": {
    "docker": true,
    "tailscale": true,
    "tashnet": true,
    "catalog": true,
    "plugins": true,
    "map": true
  },
  "deck": {
    "show_system": true,
    "show_tailscale": true,
    "show_tashnet": true,
    "show_docker": true,
    "show_plugins": true,
    "show_quick_actions": true,
    "show_activity": true,
    "order": [
      "system",
      "tailscale",
      "tashnet",
      "docker",
      "plugins",
      "quick",
      "activity"
    ]
  },
  "map": {
    "show_relays": true,
    "show_labels": true,
    "show_grid": true,
    "auto_fit": true
  },
  "network": {
    "probe_timeout_ms": 800,
    "discovery_ttl_seconds": 20,
    "ping_timeout_seconds": 5
  },
  "tashnet": {
    "auto_discover": true,
    "port": 47821,
    "agent_id": "a1b2c3d4e5f60718",
    "name": "your-hostname"
  },
  "plugins": {
    "timeout_seconds": 15,
    "auto_run": true
  }
}
```

Optional keys are omitted when empty: `tashnet.key`, `tashnet.inbox`, `plugins.directory`, `locations`, `disabled_plugins`, and `plugin_config`.

## Field reference

### Top level

| Key | Type | Default | Notes |
| --- | --- | --- | --- |
| `version` | number | `1` | Config schema version. Values below 1 are raised to 1. |
| `theme` | string | `"aurora"` | One of `aurora`, `nord`, `gruvbox`, `dracula`, `solarized`, `mono`. Anything else becomes `aurora`. |
| `compact` | bool | `false` | Removes inner padding from panels. |
| `animations` | bool | `true` | Animated spinner while refreshing, installing or running plugins. Turn off for a still dashboard. |
| `use_unicode` | bool | `true` | Unicode box drawing and symbols. Set `false` for ASCII terminals. |
| `show_borders` | bool | `true` | Titled panel borders. `false` reclaims two rows per panel. |
| `show_clock` | bool | `true` | Local date/time in the header. |
| `refresh_seconds` | number | `5` | Background collection interval, clamped to **2–300**. |
| `auto_hide_unused` | bool | `true` | Hide Deck cards for Docker, Tailscale, Tashnet and Plugins when they are not installed/configured. |
| `modules` | object | all `true` | Whole-page visibility; see below. |
| `deck` | object | all cards on | Deck card visibility and order; see below. |
| `map` | object | all `true` | Map rendering options; see below. |
| `network` | object | see defaults | Probe and ping timing; see below. |
| `tashnet` | object | see defaults | Network key, agent and device identity; see below. |
| `plugins` | object | see defaults | Plugin folder, timeout and auto-run; see below. |
| `locations` | object | `{}` | Manual map locations keyed by device name, MagicDNS name, Tailscale ID or IP. |
| `disabled_plugins` | array | `[]` | Plugin IDs that are disabled. The Plugins page and Settings update this list. |
| `plugin_config` | object | `{}` | Arbitrary per-plugin JSON passed to the plugin on stdin as `config`. |

### `modules`

Each boolean shows or hides a page and its Deck card:

```json
"modules": {
  "docker": true,
  "tailscale": true,
  "tashnet": true,
  "catalog": true,
  "plugins": true,
  "map": true
}
```

Hiding a page removes it from `1`–`8` navigation and Tab cycling. Hidden pages fall back to the Deck if opened directly (for example with `tash render --page catalog`). The Map page also needs the Tailscale module because it draws tailnet devices.

### `deck`

| Key | Default | Notes |
| --- | --- | --- |
| `show_system` | `true` | CPU and memory gauges, disk usage, load, uptime, process count, network rates. |
| `show_tailscale` | `true` | Tailnet summary and device list. |
| `show_tashnet` | `true` | Agent state, network ID and peers. |
| `show_docker` | `true` | Container/stack/image summary. |
| `show_plugins` | `true` | Plugin widgets. |
| `show_quick_actions` | `true` | Shortcut card. |
| `show_activity` | `true` | Recent Tash activity. |
| `order` | seven IDs | Render order. Invalid or duplicate IDs are dropped; missing cards are appended in the default order. |

Valid `order` IDs are `system`, `tailscale`, `tashnet`, `docker`, `plugins`, `quick`, `activity`. On the Settings page, select a card and use `K` / `J` to move it earlier or later.

### `map`

| Key | Default | Notes |
| --- | --- | --- |
| `show_relays` | `true` | Plot Tailscale DERP relay servers. Toggle with `g` on the Map page. |
| `show_labels` | `true` | Draw host and relay names. Toggle with `L` on the Map page. |
| `show_grid` | `true` | Faint latitude/longitude guide dots. |
| `auto_fit` | `true` | Reframe around located devices when the terminal resizes or locations change. Panning/zooming pauses auto-fit until you press `a`. |

### `network`

| Key | Default | Range | Notes |
| --- | --- | --- | --- |
| `probe_timeout_ms` | `800` | 200–5000 | Timeout for each Tashnet peer probe. |
| `discovery_ttl_seconds` | `20` | 5–600 | How long peer discovery results are cached. Lower values find new peers sooner. |
| `ping_timeout_seconds` | `5` | 2–60 | Timeout for `tailscale ping` on the Network page. |

### `tashnet`

| Key | Default | Notes |
| --- | --- | --- |
| `auto_discover` | `true` | Probe online tailnet devices for Tash agents during refresh. |
| `port` | `47821` | Agent TCP port, clamped to **1024–65535**. All peers should use the same port. |
| `key` | absent | Shared secret, `tsk_` followed by 32 random bytes encoded as unpadded base64url (43 characters). Every device with the same key joins the same Tashnet. |
| `agent_id` | random 16 hex chars | Public identity of this agent. Generated if missing. |
| `name` | hostname | Device name announced to peers and attached to messages. |
| `inbox` | `<root>/inbox` | Optional folder for received files. |

The key is stored only in your local config. It is redacted by `tash config show`, `tash doctor` and the About page unless you explicitly ask for it (`tash config show --reveal`, or `k` on the Network page). Generate one with `tash net key --new`, `g` on Network, or Settings → Tashnet → Generate network key. See [tashnet.md](tashnet.md) for the protocol and security model.

### `plugins`

| Key | Default | Notes |
| --- | --- | --- |
| `directory` | `<root>/plugins` | Folder containing one sub-folder per plugin. Empty restores the default. |
| `timeout_seconds` | `15` | Default timeout for manifests that do not set `timeout`, clamped to **2–120**. |
| `auto_run` | `true` | Run due plugins automatically during refresh. When off, plugins run only on demand (`o` or `tash plugins run`). |

`disabled_plugins` is the list of plugin IDs turned off with Space/e on the Plugins page. `plugin_config` is passed through untouched:

```json
"plugin_config": {
  "disk-check": {
    "paths": ["C:\\", "D:\\"],
    "warn_percent": 85
  }
}
```

See [plugins.md](plugins.md) for the manifest and I/O contract.

### Manual locations

Tailscale does not always share a device's location. Tash resolves each device in this order:

1. A manual override in `locations` (checked against hostname, MagicDNS name, short DNS name, Tailscale device ID and IPs).
2. The location shared by that Tailscale device.
3. The location of its current DERP relay.

Keys are matched case-insensitively, with any trailing dot removed. Values use latitude/longitude plus optional labels:

```json
"locations": {
  "atlas": {
    "lat": 51.5074,
    "lon": -0.1278,
    "city": "London",
    "country": "United Kingdom"
  },
  "kite.example.ts.net": {
    "lat": 35.6762,
    "lon": 139.6503,
    "city": "Tokyo",
    "country": "Japan"
  }
}
```

A location with `lat` and `lon` outside `-90…90` / `-180…180` is ignored. All-zero, empty entries are treated as “no override”.

## Environment variables

| Variable | Effect |
| --- | --- |
| `TASH_HOME` | Overrides the configuration root (config, data, stacks, plugins, inbox, logs, cache). |
| `TASH_PWSH` | Windows only: path to the PowerShell executable used for catalog system install plans in the TUI and CLI. When unset, Tash tries `pwsh`, `powershell.exe`, then `powershell`; if none is found it falls back to `cmd.exe` (CLI commands use `%ComSpec%` when set). |
| `TZ` | Timezone written into Docker Compose templates. If unset, Tash uses the local timezone name, or `UTC` when it cannot determine one. |

Tash also reads standard shell/terminal variables (`ComSpec`, `SHELL`, `PSModulePath`, `TERM`, `TERM_PROGRAM`, `WT_SESSION`, and others) for display and tool discovery. They do not change the dashboard's behavior.

## Command line

```sh
tash config path   [--config PATH]
tash config show   [--json] [--reveal] [--config PATH]
tash config validate [--json] [--config PATH]
tash config init   [--force] [--config PATH]
tash config backup [--config PATH]
```

- **path** prints the active config file path (whether or not it exists).
- **show** prints effective settings grouped by section. The Tashnet key is never printed in clear: the text view shows `set (network tn-…, use --reveal to print)`, and `--json` replaces it with `••••••••••••` unless `--reveal` is passed.
- **validate** parses the file, applies clamping and prints a summary. `--json` returns `path`, `exists`, `valid`, and when present `schema`, `theme`, `bytes`, or `error`. An invalid file exits 1. A missing file is not an error: defaults are valid and will be created on first run.
- **init** creates the file with defaults. Without `--force` an existing file is left alone; with `--force` it is replaced (including a new agent ID and hostname-based name).
- **backup** copies the file next to itself as `config.backup-YYYYMMDD-HHMMSS.json` and prints the destination.

All commands accept `--config PATH` to operate on a different file. Exit codes are `0` success, `1` runtime/validation failure, `2` usage error.

## Settings page

Settings writes `config.json` immediately after every change. Sections and actions:

- **Appearance** — theme, compact layout, Unicode symbols, panel borders, header clock, animations, background refresh, auto-hide unused cards.
- **Modules** — Docker, Tailscale, Tashnet, Catalog, Plugins, Map.
- **Deck Cards** — show/hide each card; `K`/`J` reorder.
- **Device Map** — relays, labels, grid, auto-fit.
- **Network** — probe timeout, discovery TTL, ping timeout.
- **Tashnet** — key, device name, agent port, auto-discovery, start/stop agent, generate key, show key and joining steps.
- **Plugins** — auto-run, default timeout, folder, create sample, rescan, open folder.
- **Config & Data** — save now, back up, open config folder, reset settings.

Reset restores the defaults for appearance, modules, Deck cards, Device Map, Network, Tashnet port/auto-discovery and Plugins (including `disabled_plugins`), while keeping your Tashnet key, agent ID, device name, manual locations and `plugin_config`. It does not create a backup automatically.

## Keybindings

### Global

| Key | Action |
| --- | --- |
| `1` … `8` | Jump to Deck, Network, Docker, Catalog, Map, Plugins, Settings, About. |
| `Tab` / `Shift+Tab` | Cycle through visible pages. |
| `r` | Refresh every collector now. |
| `t` | Cycle themes and save the choice. |
| `:` | Open the command palette. |
| `?` | Open help. |
| `q` / `Ctrl+C` | Quit (the TUI also stops the embedded Tashnet agent). |
| `Esc` | Close an overlay, or clear the Catalog search. |

### Pages

| Page | Keys |
| --- | --- |
| **Deck** | `c` Catalog · `d` Docker · `n` Network · `m` Map · `s` Settings · `p` Plugins · `:` commands. |
| **Network** | `↑`/`↓` or `j` select · `p` ping · `Enter` details · `s` message · `f` send file · `a` toggle agent · `g` new key · `k` key & join steps · `c` Catalog. |
| **Docker** | `↑`/`↓` or `j`/`k` select · `[`/`]` or `←`/`→` switch Containers/Stacks/Images · `s` start/stop · `R` restart · `l` logs · `d` remove (asks first) · `Enter` details · `c` Catalog. |
| **Catalog** | `/` search · `c`/`C` next/previous category · `↑`/`↓` or `j`/`k` select · `Enter` details · `i` install · `u` uninstall · `o` open web UI/homepage. |
| **Map** | Arrows or `h`/`j`/`k`/`l` pan · `K`/`J`/`H`/`L` pan faster (capital `L` is labels) · `+`/`-` zoom · `a` auto-fit · `g` relays · `L` labels · `n`/`p` next/previous point · `Enter` details. |
| **Plugins** | `↑`/`↓` or `j`/`k` select · `Space`/`e` enable/disable · `o` run now · `n` sample · `R` reload · `Enter` details. |
| **Settings** | `↑`/`↓` or `j`/`k` move · `←`/`→` or `Enter` change/cycle/adjust/run · `Space` toggle · `t` theme · `Esc` back. |
| **About** | `o` repository · `d` docs · `i` issues. |

### Overlays

| Overlay | Keys |
| --- | --- |
| Command palette | Type to filter, `↑`/`↓` select, `Tab` complete the highlighted command, `Enter` run, `Esc` close. |
| Prompt | Standard line editing; `Enter` submit, `Esc` cancel. |
| Confirm | `y` or `Enter` confirm; `n`, `Esc` or `q` cancel. |
| Detail / logs / help | `↑`/`↓` or `j`/`k` scroll · `PgUp`/`b` and `PgDn`/`Space`/`f` page · `g`/`Home` top · `G`/`End` bottom · `Esc`/`q`/`Enter` close. |

Terminals smaller than **64×16** show a “too small” message instead of the dashboard. At widths below **92** the sidebar is replaced by a compact navigation strip.

### Command palette

The palette accepts:

- Pages: `deck`, `network`, `docker`, `catalog`, `map`, `plugins`, `settings`, `about`.
- Actions: `refresh`, `theme`, `agent`, `key`, `help`, `quit`.
- Plugins: `plugin run`, `plugin sample`, `plugin reload`.

## TUI flags

```text
tash [--demo] [--config PATH] [--theme NAME] [--ascii] [--compact] [--no-borders] [--version]
```

Flags override the loaded config for the current run; they are not written back. `--demo` uses realistic simulated data and never touches Docker, Tailscale, Tashnet or your system. `--theme`, `--ascii`, `--compact` and `--no-borders` apply after loading the config. `--version`/`-v` prints version information and exits.

## Themes

| Theme | Character |
| --- | --- |
| `aurora` | Violet/teal default with a dark navy background. |
| `nord` | Cool blue-grey Nord palette. |
| `gruvbox` | Warm retro amber/olive. |
| `dracula` | Purple, pink and cyan on charcoal. |
| `solarized` | Blue/teal Solarized Dark. |
| `mono` | Neutral greys and white for monochrome terminals. |

Themes affect every panel, gauge, map cell and overlay. Press `t` from any page or set `"theme"` in `config.json`.

## Validation and recovery

`config.Validate` is applied on load and before every save:

- Unknown themes fall back to `aurora`.
- `version` below 1 becomes 1.
- `refresh_seconds` is clamped to 2–300.
- `network.probe_timeout_ms` is clamped to 200–5000.
- `network.discovery_ttl_seconds` is clamped to 5–600.
- `network.ping_timeout_seconds` is clamped to 2–60.
- `tashnet.port` is clamped to 1024–65535.
- `plugins.timeout_seconds` is clamped to 2–120.
- A missing `tashnet.agent_id` is generated; an empty `tashnet.name` becomes the hostname.
- `deck.order` drops invalid/duplicate IDs and appends missing cards.
- `disabled_plugins` is trimmed and de-duplicated.
- `locations` keys are trimmed, lowercased and stripped of trailing dots; entries that are all-zero or have invalid coordinates are dropped.
- Missing `locations` and `plugin_config` objects become empty objects.

`plugin_config` is passed through untouched.

The Tashnet key is only format-checked when a feature needs it (`tash net`, the agent, doctor, and key display); a malformed key is reported rather than silently replaced. If `config.json` cannot be parsed, Tash exits with the file path and JSON error instead of overwriting it. Restore a backup or delete the file to let Tash create defaults on the next run.

If a save fails (for example, the file is read-only), the TUI shows a toast with the error; the change still applies for the current session. `tash doctor` reports whether the config file exists and whether the key is valid without printing the key itself.
