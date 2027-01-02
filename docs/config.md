# Configuration

Tash keeps everything in one JSON file, `config.json`, plus a few sibling folders. The Settings page writes this file for you, and you can edit it by hand at any time. Every change is validated and clamped to safe ranges when it is loaded or saved, so a bad number or an unknown theme cannot break the dashboard.

Use `tash config path` to print the exact file in use, `tash config validate` to check it, and `tash config backup` before hand-editing.

## Where things live

Tash uses the operating system's user configuration directory:

| Platform | Default root |
| --- | --- |
| Windows | `%AppData%\Tash\` (for example `C:\Users\you\AppData\Roaming\Tash\`) |
| macOS | `~/Library/Application Support/Tash/` |
| Linux / WSL / FreeBSD | `$XDG_CONFIG_HOME/Tash/` or `~/.config/Tash/` |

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
| `nas/` | Shared Tashnet NAS storage (override with `nas.directory`). |
| `logs/`, `cache/` | Helper folders, created on demand. |

The root is created with owner-only permissions (`0700`). `config.json` is written atomically (temporary file, fsync, rename) with `0600` where the OS supports it. On Windows the permission bits are best-effort.

## Default configuration

`tash config init` writes the following. `agent_id` is random on every install, `name` defaults to the machine hostname, and `tashnet.key` is absent until you generate one. Optional keys with empty values are omitted (for example `clock_timezone`, `terms_version`, `nas.directory` and `tashnet.inbox`).

```json
{
  "version": 3,
  "terms_accepted": false,
  "theme": "aurora",
  "ui_scale": 100,
  "compact": false,
  "animations": true,
  "use_unicode": true,
  "show_borders": true,
  "show_clock": true,
  "clock_format": "Mon 15:04:05",
  "show_gradient": true,
  "show_host": true,
  "show_footer_hints": true,
  "refresh_seconds": 5,
  "auto_hide_unused": true,
  "display": {
    "disk_mode": "c",
    "show_gpu": true,
    "show_sparklines": true,
    "show_net_rates": true
  },
  "privacy": {
    "enabled": false,
    "email": true,
    "hostnames": true,
    "locations": true,
    "ips": true,
    "paths": true,
    "network": true,
    "files": true,
    "plugins": true
  },
  "modules": {
    "docker": true,
    "tailscale": true,
    "tashnet": true,
    "catalog": true,
    "plugins": true,
    "map": true,
    "nas": true,
    "pihole": true
  },
  "nav": {
    "position": "left"
  },
  "keymap": {
    "about_docs": "d",
    "about_issues": "i",
    "about_logo": "`",
    "about_source": "s",
    "about_terms": "l",
    "about_website": "o",
    "alerts": "!",
    "catalog_details": "enter",
    "catalog_install": "i",
    "catalog_next_category": "]",
    "catalog_open": "o",
    "catalog_prev_category": "[",
    "catalog_search": "f",
    "catalog_uninstall": "u",
    "deck_catalog": "c",
    "deck_docker": "d",
    "deck_map": "m",
    "deck_network": "n",
    "deck_plugins": "p",
    "deck_settings": "s",
    "docker_catalog": "c",
    "docker_details": "enter",
    "docker_logs": "l",
    "docker_next_tab": "]",
    "docker_prev_tab": "[",
    "docker_remove": "d",
    "docker_restart": "R",
    "docker_toggle": "s",
    "help": "?",
    "map_details": "enter",
    "map_fit": "a",
    "map_labels": "L",
    "map_next": "n",
    "map_prev": "p",
    "map_relays": "g",
    "map_zoom_in": "+",
    "map_zoom_out": "-",
    "nas_backup": "b",
    "nas_delete": "d",
    "nas_device": "p",
    "nas_download": "s",
    "nas_newdir": "n",
    "nas_open": "o",
    "nas_quota": "a",
    "nas_toggle": "e",
    "nas_upload": "u",
    "nas_verify": "v",
    "nas_website": "w",
    "nav_next": "tab",
    "nav_prev": "shift+tab",
    "network_agent": "a",
    "network_catalog": "c",
    "network_details": "enter",
    "network_file": "f",
    "network_key": "k",
    "network_message": "s",
    "network_newkey": "g",
    "network_ping": "p",
    "network_ssh": "x",
    "network_tashnet_ping": "l",
    "palette": ":",
    "pihole_open": "w",
    "pihole_refresh": "R",
    "pihole_toggle": "b",
    "plugin_module_back": "esc",
    "plugin_module_run": "o",
    "plugin_module_tab_next": "right",
    "plugin_module_tab_prev": "left",
    "plugins_catalog": "c",
    "plugins_catalog_back": "esc",
    "plugins_catalog_install": "i",
    "plugins_catalog_remove": "d",
    "plugins_details": "enter",
    "plugins_reload": "R",
    "plugins_remove": "x",
    "plugins_run": "o",
    "plugins_sample": "n",
    "plugins_toggle": "e",
    "quit": "q",
    "refresh": "r",
    "search": "/",
    "settings_card_down": "J",
    "settings_card_up": "K",
    "theme": "t"
  },
  "deck": {
    "show_system": true,
    "show_tailscale": true,
    "show_tashnet": true,
    "show_docker": true,
    "show_pihole": true,
    "show_plugins": true,
    "show_quick_actions": true,
    "show_activity": true,
    "show_status": true,
    "order": [
      "status",
      "system",
      "tailscale",
      "tashnet",
      "docker",
      "pihole",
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
  "nas": {
    "enabled": true,
    "quota_bytes": 10737418240
  },
  "pihole": {
    "timeout_seconds": 4
  },
  "plugins": {
    "timeout_seconds": 15,
    "auto_run": true
  },
  "web_term": {
    "enabled": false,
    "port": 9090
  }
}
```

The Pi-hole object is serialized as `pihole` (`url`, `api_token`, `password`, `timeout_seconds`); `pihole.url`, `pihole.api_token` and `pihole.password` are omitted when empty. Optional keys are omitted when empty: `terms_version`, `clock_timezone`, `gradient_from`, `gradient_to`, `tashnet.key`, `tashnet.inbox`, `tashnet.hide_location`/`tashnet.allow_ssh`/`web_term.addr` (omitted when false/empty), `nas.directory`, `plugins.directory`, `plugins.inherit_env` (omitted when `false`), `locations`, `disabled_plugins` and `plugin_config`. Schema version 3 adds `modules.pihole`; older files are migrated with Pi-hole visible.

## Field reference

### Top level

| Key | Type | Default | Notes |
| --- | --- | --- | --- |
| `version` | number | `3` | Config schema version. Version 1 files are migrated to 2 (keeping the NAS module enabled) and version 1–2 files to 3 (enabling the Pi-hole module). A future version number written by a newer Tash is preserved on save. |
| `terms_accepted` / `terms_version` | bool / string | `false` / absent | Set by `tash terms --accept` (and the installers). The dashboard requires accepted Terms before first use. |
| `theme` | string | `"aurora"` | One of the built-in themes (`aurora`, `nord`, `gruvbox`, `dracula`, `solarized`, `mono`, `rainbow` — the animated full-hue theme) or the name of a valid custom theme JSON file saved in the `themes/` folder. Anything else becomes `aurora`. |
| `ui_scale` | number | `100` | UI resolution scale in percent, clamped to **75–200**. Settings → Resolution scale cycles the presets `75, 80, 90, 100, 110, 120, 125, 150, 175, 200`. Scales sidebar width and panel padding, not terminal glyph size; minimum terminal thresholds stay `64×16`. |
| `compact` | bool | `false` | Removes inner padding from panels. |
| `animations` | bool | `true` | Animated spinner while refreshing, installing or running plugins. Turn off for a still dashboard. |
| `use_unicode` | bool | `true` | Unicode box drawing and monochrome symbols. Set `false` for strict ASCII terminals; `--ascii` does the same for one run. |
| `show_borders` | bool | `true` | Titled panel borders. `false` reclaims two rows per panel. |
| `show_gradient` | bool | `true` | Blend between theme colors on the header wordmark, About banner and Terms header. `false` renders the header and About banner as flat bold text instead; the gradient editor still previews full color with a warning. |
| `gradient_from` / `gradient_to` | string / string | absent (`#RRGGBB`) | Optional custom gradient Start and End stop colors, normalized to uppercase `#RRGGBB`. Empty or invalid stops fall back to the active theme's Primary → Secondary colors. Edit with `:gradient editor` or Settings → Gradient colors. |
| `show_host` | bool | `true` | Show this computer's hostname on the right side of the header when the terminal is wide enough. |
| `show_footer_hints` | bool | `true` | Show context-sensitive key hints along the bottom row. `false` hides them; toasts still appear. |
| `display` | object | see defaults | Deck display controls: disk mode, GPU meter, sparklines and network rates; see below. |
| `privacy` | object | enabled `false`, all blur categories `true` | Privacy mode and per-category blur controls; see below. |
| `show_clock` | bool | `true` | Clock in the header. |
| `clock_format` | string | `"Mon 15:04:05"` | Go time layout for the header clock. Empty resets to the default. Built-in Settings presets: `Mon 15:04:05`, `15:04:05`, `3:04:05 PM`, `Mon 02 Jan 15:04`, `2006-01-02 15:04:05`. |
| `clock_timezone` | string | absent (`System`) | IANA timezone for the header clock, for example `Europe/Stockholm`, `America/New_York` or `UTC`. Empty uses the computer's local time. An unknown zone is dropped back to System. |
| `refresh_seconds` | number | `5` | Background collection interval, clamped to **2–300**. |
| `auto_hide_unused` | bool | `true` | Hide Deck cards for Docker, Tailscale, Tashnet and Plugins when they are not installed/configured. |
| `modules` | object | all `true` | Whole-page visibility; see below. |
| `nav` | object | `{"position":"left"}` | Navigation bar placement; see below. |
| `keymap` | object | defaults below | Rebindable global and page-scoped shortcuts; see below. |
| `deck` | object | all cards on | Deck card visibility and order; see below. |
| `map` | object | all `true` | Map rendering options; see below. |
| `network` | object | see defaults | Probe and ping timing; see below. |
| `tashnet` | object | see defaults | Network key, agent and device identity; see below. |
| `nas` | object | see defaults | Shared storage state, allocation and optional folder; see below. |
| `pihole` | object | empty URL, 4 s timeout | Pi-hole dashboard connection: `url` (web root, e.g. `http://pi.hole`), `api_token` (legacy v5 token), `password` (v6 admin/app password; falls back to `api_token`), `timeout_seconds` (clamped 1–30). See below. |
| `plugins` | object | see defaults | Plugin folder, timeout and auto-run; see below. |
| `web_term` | object | `enabled:false`, `port:9090` | Browser terminal over Tailscale. `enabled` persists the Settings toggle; `port` is clamped 1024–65535; optional `addr` pins an explicit listen address. See below. |
| `beta_release` | bool | `false` | Use the `preview` branch for update checks/self-installs, with the beta warning shown in Settings. Omitted when false. |
| `locations` | object | `{}` | Manual map locations keyed by device name, MagicDNS name, Tailscale ID or IP. |
| `disabled_plugins` | array | `[]` | Plugin IDs that are disabled. The Plugins page and Settings update this list. |
| `plugin_config` | object | `{}` | Arbitrary per-plugin JSON passed to the plugin on stdin as `config`. |

### `display`

| Key | Type | Default | Notes |
| --- | --- | --- | --- |
| `disk_mode` | string | `"c"` | Which drives the Deck System card shows: `c` (C: only), `d` (D: only), `combined` (C: and D: added into one usage meter) or `separate` (one meter for each drive). Non-Windows systems and hosts without the requested drive fall back gracefully. Invalid values reset to `c`. |
| `show_gpu` | bool | `true` | Show the GPU utilization meter directly under the CPU meter, with VRAM when reported. Missing GPUs or tools show a short unavailable notice and never fail snapshot collection. |
| `show_sparklines` | bool | `true` | Draw compact history sparklines next to CPU and memory readings on wide enough cards. |
| `show_net_rates` | bool | `true` | Show live receive/transmit rates on the System card; when off, total bytes are shown instead. |

### `privacy`

| Key | Type | Default | Notes |
| --- | --- | --- | --- |
| `enabled` | bool | `false` | Turns privacy mode on. Sensitive values are redacted across every page, overlay and detail view, and a `PRIVATE` badge appears in the header. Toggle quickly with `:privacy`. |
| `email` | bool | `true` | Mask email addresses. |
| `hostnames` | bool | `true` | Mask hostnames, device names and node names. |
| `locations` | bool | `true` | Mask city, region, country and relay locations. |
| `ips` | bool | `true` | Mask IPv4 and IPv6 addresses. |
| `paths` | bool | `true` | Mask filesystem paths (config, data, plugin, NAS and home folders). |
| `network` | bool | `true` | Mask network names, tailnet identifiers and Tashnet keys/network IDs. |
| `files` | bool | `true` | Mask file and folder names in NAS listings and transfers. |
| `plugins` | bool | `true` | Mask plugin names, descriptions and widget output. |

When `privacy.enabled` is `true` but every blur category is `false`, validation fails safe and turns all categories on so nothing leaks.

### `modules`

Each boolean shows or hides a page and its navigation entry:

```json
"modules": {
  "docker": true,
  "tailscale": true,
  "tashnet": true,
  "catalog": true,
  "plugins": true,
  "map": true,
  "nas": true,
  "pihole": true
}
```

Hiding a page removes it from navigation, digit keys and Tab cycling. Visible pages are always numbered contiguously from `1` (for example hiding Docker makes Catalog `3`, Map `4`, NAS `5` and so on), and the digit keys follow the page numbers shown on screen. Hidden pages fall back to the Deck if opened directly (for example with `tash render --page catalog`). The Network page is shown when either Tailscale or Tashnet is enabled; the Map page needs both Map and Tailscale because it draws tailnet devices; Tashnet normally decorates the Network page. The NAS and Pi-hole pages have their own toggles. Plugins can add extra module pages and rename or remove built-in modules.

### `nav`

| Key | Default | Notes |
| --- | --- | --- |
| `position` | `"left"` | `left` or `right` draws a sidebar on wide terminals; `top` or `bottom` draws a navigation strip above or below the content. On terminals narrower than **92** columns any sidebar position becomes a horizontal strip (`bottom` stays at the bottom, all others move to the top) so the content keeps its width. |

### `keymap`

Every shortcut except `Ctrl+C` can be rebound in Settings → Key Bindings. This includes global actions and page-scoped actions for Deck, Network, Docker, Catalog, Map, NAS, Pi-hole, Plugins (local, catalog and module pages), Settings card reordering and About (including the Logo view). Values are the key strings Bubble Tea reports; use a single character (`q`, `a`, `/`, `?`) or a key name: `space`, `esc`/`escape`, `enter`/`return`, `tab`, `shift+tab`, `backspace`, `delete`/`del`, `up`, `down`, `left`, `right`, `home`, `end`, `pgup`, `pgdown`, or `ctrl+a` … `ctrl+z` (except `ctrl+c`, and `ctrl+i`/`ctrl+m`/`ctrl+h`/`ctrl+j` which collide with Tab/Enter/Backspace).

Page-scoped actions only fire on their own page, so different pages may share the same key (for example `c` is Catalog on Network/Docker/Plugins and a Deck shortcut). Global actions are checked first and always shadow page actions they share a key with. Within the same page scope (and among global actions), duplicate bindings are conflicts; page actions can never take a global key, and a page action being rebound moves any conflicting default in that scope instead of breaking it.

| Action ID | Default | Scope | Effect |
| --- | --- | --- | --- |
| `quit` | `q` | global | Quit Tash from anywhere. Ctrl+C always quits as a safety net. |
| `help` | `?` | global | Open the help overlay listing pages and shortcuts. |
| `palette` | `:` | global | Open the : command palette. |
| `search` | `/` | global | Open global search across every page, setting, app, plugin and container. |
| `alerts` | `!` | global | Open active alerts plus the full services and listening-ports list. |
| `catalog_search` | `f` | catalog | On the Catalog page: filter the app list. |
| `refresh` | `r` | global | Refresh every collector immediately. |
| `theme` | `t` | global | Cycle through the built-in and custom color themes. |
| `nav_next` | `tab` | global | Cycle to the next visible page. |
| `nav_prev` | `shift+tab` | global | Cycle to the previous visible page. |
| `nas_quota` | `a` | nas | On the NAS page: change the shared space allocation. |
| `nas_upload` | `u` | nas | On the NAS page: upload a local file to the current folder. |
| `nas_newdir` | `n` | nas | On the NAS page: create a folder in the current folder. |
| `nas_delete` | `d` | nas | On the NAS page: delete the selected file or folder. |
| `nas_open` | `o` | nas | On the NAS page: open or preview the selected file — text and photos open in Tash or the desktop viewer, videos in the desktop player. |
| `nas_download` | `s` | nas | On the NAS page: copy the selected file to Downloads/TashNAS on this computer. |
| `nas_device` | `p` | nas | On the NAS page: cycle between the local NAS and peers. |
| `nas_toggle` | `e` | nas | On the NAS page: enable or disable sharing this device's NAS. |
| `nas_backup` | `b` | nas | On the NAS page: archive the NAS with a SHA-256 manifest into Downloads/TashNAS. |
| `nas_verify` | `v` | nas | On the NAS page: scan the local NAS for interrupted uploads and checksum changes. |
| `nas_website` | `w` | nas | On the NAS page: upload the NAS listing, usage and integrity summary to your Tash website account. |
| `pihole_refresh` | `R` | pihole | On the Pi-hole page: query Pi-hole immediately. |
| `pihole_toggle` | `b` | pihole | On the Pi-hole page: enable or disable DNS blocking. |
| `pihole_open` | `w` | pihole | On the Pi-hole page: open the Pi-hole web interface. |
| `deck_catalog` | `c` | deck | On the Deck: jump to the App Catalog. |
| `deck_docker` | `d` | deck | On the Deck: jump to Docker. |
| `deck_network` | `n` | deck | On the Deck: jump to Network. |
| `deck_map` | `m` | deck | On the Deck: jump to the Device Map. |
| `deck_settings` | `s` | deck | On the Deck: jump to Settings. |
| `deck_plugins` | `p` | deck | On the Deck: jump to Plugins. |
| `network_ping` | `p` | network | On the Network page: ping the selected device with tailscale ping. |
| `network_message` | `s` | network | On the Network page: send a message to the selected Tashnet peer. |
| `network_file` | `f` | network | On the Network page: send a file to the selected peer's inbox. |
| `network_agent` | `a` | network | On the Network page: start or stop the local Tashnet agent. |
| `network_newkey` | `g` | network | On the Network page: generate a new Tashnet network key. |
| `network_key` | `k` | network | On the Network page: show the network key and joining steps. |
| `network_catalog` | `c` | network | On the Network page: open the App Catalog. |
| `network_tashnet_ping` | `l` | network | On the Network page: ping the selected peer through Tashnet. |
| `network_ssh` | `x` | network | On the Network page: run a command on the selected peer that allows SSH. |
| `network_details` | `enter` | network | On the Network page: show details for the selected device. |
| `docker_prev_tab` | `[` | docker | On the Docker page: switch to the previous tab (Containers, Stacks, Images). |
| `docker_next_tab` | `]` | docker | On the Docker page: switch to the next tab (Containers, Stacks, Images). |
| `docker_details` | `enter` | docker | On the Docker page: show details for the selected container, stack or image. |
| `docker_toggle` | `s` | docker | On the Docker page: start or stop the selected container. |
| `docker_restart` | `R` | docker | On the Docker page: restart the selected container. |
| `docker_logs` | `l` | docker | On the Docker page: show logs for the selected container. |
| `docker_remove` | `d` | docker | On the Docker page: remove the selected container, image or stack (asks first). |
| `docker_catalog` | `c` | docker | On the Docker page: open the Catalog. |
| `catalog_prev_category` | `[` | catalog | On the Catalog page: switch to the previous category. |
| `catalog_next_category` | `]` | catalog | On the Catalog page: switch to the next category. |
| `catalog_details` | `enter` | catalog | On the Catalog page: show full details for the selected app. |
| `catalog_install` | `i` | catalog | On the Catalog page: install the selected app. |
| `catalog_uninstall` | `u` | catalog | On the Catalog page: uninstall the selected app (keeps app data). |
| `catalog_open` | `o` | catalog | On the Catalog page: open the selected app's web UI or homepage. |
| `map_fit` | `a` | map | On the Map page: fit the map around all devices. |
| `map_relays` | `g` | map | On the Map page: toggle DERP relays. |
| `map_labels` | `L` | map | On the Map page: toggle device and relay labels. |
| `map_zoom_in` | `+` | map | On the Map page: zoom in. |
| `map_zoom_out` | `-` | map | On the Map page: zoom out. |
| `map_next` | `n` | map | On the Map page: select the next point. |
| `map_prev` | `p` | map | On the Map page: select the previous point. |
| `map_details` | `enter` | map | On the Map page: show details for the selected point. |
| `settings_card_up` | `K` | settings | On the Settings page: move the selected Deck card earlier in the Deck order. |
| `settings_card_down` | `J` | settings | On the Settings page: move the selected Deck card later in the Deck order. |
| `plugins_toggle` | `e` | plugins | On the Plugins page: enable or disable the selected plugin. |
| `plugins_run` | `o` | plugins | On the Plugins page: run the selected plugin now. |
| `plugins_sample` | `n` | plugins | On the Plugins page: create the sample plugin. |
| `plugins_reload` | `R` | plugins | On the Plugins page: rescan local plugins or refresh the plugin catalog. |
| `plugins_remove` | `x` | plugins | On the Plugins page: remove the selected local plugin. |
| `plugins_catalog` | `c` | plugins | On the Plugins page: open or close the plugin catalog. |
| `plugins_catalog_install` | `i` | plugins | On the plugin catalog: install or update the selected plugin. |
| `plugins_catalog_remove` | `d` | plugins | On the plugin catalog: remove the selected plugin. |
| `plugins_catalog_back` | `esc` | plugins | On the plugin catalog: return to local plugins. |
| `plugins_details` | `enter` | plugins | On the Plugins page: show details and recent output for the selected plugin. |
| `plugin_module_run` | `o` | plugin_module | On a plugin module page: run the module's plugin now. |
| `plugin_module_tab_prev` | `left` | plugin_module | On a plugin module page: switch to the previous tab. |
| `plugin_module_tab_next` | `right` | plugin_module | On a plugin module page: switch to the next tab. |
| `plugin_module_back` | `esc` | plugin_module | On a plugin module page: return to the Plugins page. |
| `about_website` | `o` | about | On the About page: open the Tash website. |
| `about_source` | `s` | about | On the About page: open the website source. |
| `about_docs` | `d` | about | On the About page: open the documentation. |
| `about_issues` | `i` | about | On the About page: open the issue tracker. |
| `about_terms` | `l` | about | On the About page: open the Terms & Conditions. |
| `about_logo` | `` ` `` | about | On the About page: open the full-screen Logo view. |

`Esc`, arrows, `Enter`, `Backspace`, `Delete`, `PageUp`/`PageDown`, `Home`/`End`, `Space` and the fixed editing/navigation keys (`0`–`9`, `j`/`k`/`h`/`l`, `g`/`G`) are reserved for interface navigation and cannot be bound. `Ctrl+C` is always reserved. Duplicate bindings are rejected in Settings; in a hand-edited file, invalid, reserved or conflicting entries fall back to the action's default (Actions conflicting only with a global default are preserved, so old overrides like `quit = x` keep working). All help, footer and page labels reflect the current keymap immediately.

### `nas`

| Key | Default | Notes |
| --- | --- | --- |
| `enabled` | `true` | Enable or disable sharing this device's NAS folder with Tashnet peers. |
| `quota_bytes` | `10737418240` (10 GiB) | Shared-space allocation across files stored in the NAS folder, clamped to **1 MiB–10 TiB**. The `tash nas quota` command and NAS page accept friendly sizes such as `10G`, `512M`, `2T`; bare numbers are GiB. |
| `directory` | absent (`<root>/nas`) | Optional NAS folder override. Empty restores the default. |

NAS files and folders are revalidated under a lock shared by every local operation on the same canonical NAS root (TUI, CLI and agent HTTP requests). Sharing traversal is rejected: `..`, control characters, colon/drive-like names, trailing dots/spaces and the reserved `.tash-upload-*` staging prefix are invalid, and symbolic links anywhere in a path are refused. Uploads are staged to hidden temporary files, checked against the quota together with any file they replace, and committed with an atomic rename; if the platform refuses a direct replace, the original is moved aside to a temporary backup, restored on failure, and only removed after the new file is installed. Concurrent uploads cannot exceed `quota_bytes`. Usage scans propagate filesystem errors and fail closed — an incomplete scan is never reported as reliable usage or treated as zero usage for quota decisions. Downloads verify the opened handle and write to a temporary file before replacing the destination, so a failed download preserves any existing local file. `tash nas info` and `tash nas ls` report scan errors instead of silently under-counting.

NAS backup archives are zip files with a `tash-nas-manifest.json` listing every file's canonical path, size and SHA-256. Restore verifies the manifest and file hashes before writing anything and refuses to overwrite existing files without `--overwrite`/`--yes`; backups and `tash nas verify --update` refresh the persistent `nas-index.json` baseline used by integrity checks. CLI: `tash nas backup`, `restore`, `verify`, `website`. Dashboard actions: `b`, `v`, `w`, `s` (`nas_backup`, `nas_verify`, `nas_website`, `nas_download`).

### `deck`

| Key | Default | Notes |
| --- | --- | --- |
| `show_status` | `true` | Status overview: IPs, services/ports, devices (Tailscale/Tashnet/Docker), failures and active alerts. |
| `show_system` | `true` | CPU and memory gauges, disk usage, load, uptime, process count, network rates. |
| `show_tailscale` | `true` | Tailnet summary and device list. |
| `show_tashnet` | `true` | Agent state, network ID and peers. |
| `show_docker` | `true` | Container/stack/image summary. |
| `show_pihole` | `true` | Pi-hole blocking state and query summary. |
| `show_plugins` | `true` | Plugin widgets and plugin-declared Deck cards. |
| `show_quick_actions` | `true` | Shortcut card. |
| `show_activity` | `true` | Recent Tash activity and alerts. |
| `order` | nine IDs | Render order. Invalid or duplicate IDs are dropped; missing cards are appended in the default order. |

Valid `order` IDs are `status`, `system`, `tailscale`, `tashnet`, `docker`, `pihole`, `plugins`, `quick`, `activity`. On the Settings page, select a card and use `K` / `J` to move it earlier or later. Plugins can add extra cards (`plugin:<plugin>:<card>`) which are toggled in Settings as well.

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
| `hide_location` | `false` | Stop sharing this device's resolved location with Tashnet peers. Omitted when false. |
| `allow_ssh` | `false` | Opt in to authenticated remote commands from same-network Tashnet peers (`POST /v1/ssh`). Off by default. Omitted when false. |

The key is stored only in your local config. It is redacted by `tash config show`, `tash doctor` and the About page unless you explicitly ask for it (`tash config show --reveal`, or `k` on the Network page). Generate one with `tash net key --new`, `g` on Network, or Settings → Tashnet → Generate network key. See [tashnet.md](tashnet.md) for the protocol and security model.

### `pihole`

| Key | Default | Notes |
| --- | --- | --- |
| `url` | empty | Pi-hole web root, e.g. `http://pi.hole` or `http://192.168.1.10:8089`. A URL without a scheme gets `http://`. |
| `api_token` | empty | Legacy Pi-hole v5 API token (`SID`/API token flow). |
| `password` | empty | Pi-hole v6 admin or app password. Also accepted as a fallback when `api_token` is set for v5. |
| `timeout_seconds` | `4` | HTTP timeout for Pi-hole queries, clamped 1–30. |

Secrets are redacted by `tash config show` unless `--reveal` is passed. The Pi-hole page shows blocking state, query totals, top domains, top clients and recent queries; the block/allow toggle uses the authenticated API.

### `web_term`

| Key | Default | Notes |
| --- | --- | --- |
| `enabled` | `false` | Persists whether the browser terminal should be running. Toggle in Settings → Network → Web terminal or run `tash webterm`. |
| `port` | `9090` | Listen port, clamped 1024–65535. |
| `addr` | empty | Optional explicit listen address (still must be a Tailscale address unless `--allow-non-tailscale` is passed on the CLI). |

The server binds this machine's Tailscale IPv4 address by default, requires a random per-start login token (URL query or HttpOnly cookie), rejects mismatched origins and allows at most four concurrent sessions. See `tash webterm --help`.

### `plugins`

| Key | Default | Notes |
| --- | --- | --- |
| `directory` | `<root>/plugins` | Folder containing one sub-folder per plugin. Empty restores the default. |
| `timeout_seconds` | `15` | Default timeout for manifests that do not set `timeout`, clamped to **2–120**. |
| `auto_run` | `true` | Run due plugins automatically during refresh. When off, plugins run only on demand (`o` or `tash plugins run`). |
| `inherit_env` | `false` | Pass Tash's full host environment to plugin processes. Default `false` gives plugins a small allowlisted base environment plus `TASH_*` and manifest `env` values; `true` inherits the complete host environment. This limits accidental environment leakage only — plugins are never sandboxed and always run with your user privileges. |

`disabled_plugins` is the list of plugin IDs turned off with Space/e on the Plugins page. `plugin_config` is passed through untouched:

```json
"plugin_config": {
  "disk-check": {
    "paths": ["C:\\", "D:\\"],
    "warn_percent": 85
  }
}
```

`config.json` also holds `plugin_config` and the Tashnet key, so keep it private (`0600` where supported). `plugin_config.<id>` stores both arbitrary values passed to the plugin on stdin and values for settings declared in the plugin manifest (edited in Settings as `plugin:<id>:<setting>`). The host environment passed to plugin processes is governed globally by `plugins.inherit_env` (default `false`); see [plugins.md](plugins.md#environment) for the allowlist and security implications.

Plugins can declare `modules`, `settings`, `tabs`, `cards`, `catalog_apps`, `permissions`, `concurrency`, `rename_modules`, `remove_modules`, `rename_settings` and `remove_settings`. Disabled or broken plugins contribute no extensions; plugin cards (`plugin:<plugin>:<card>`) can be hidden and plugin modules/settings can be renamed or removed from Settings.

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
| `TASH_HOME` | Overrides the configuration root (config, data, stacks, plugins, inbox, NAS, logs, cache). The installers create it and the portable launchers point it at `tash-home/` beside the binary. |
| `TASH_PWSH` | Windows only: path to the PowerShell executable used for catalog system install plans in the TUI and CLI. When unset, Tash tries `pwsh`, `powershell.exe`, then `powershell`; if none is found it falls back to `cmd.exe` (CLI commands use `%ComSpec%` when set). |
| `TZ` | Timezone written into Docker Compose templates. If unset, Tash uses the local timezone name, or `UTC` when it cannot determine one. This does not change the header clock; use `clock_timezone` for that. |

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

- **Appearance** — resolution scale (75%–200%), theme, custom theme editor, compact layout, Unicode symbols, panel borders, header clock, clock format, clock timezone, navigation bar position (left/right/top/bottom), animations, background refresh, gradient accents (on/off), gradient colors editor, header hostname, footer key hints, auto-hide unused cards.
- **Modules** — Tailscale, Tashnet, Docker, App Catalog, Plugins, Device Map, NAS, Pi-hole (plus plugin modules and module renames/removals).
- **Deck Cards** — show/hide each card including Status and plugin cards; `K`/`J` reorder.
- **Device Map** — relays, labels, grid, auto-fit.
- **Network** — probe timeout, discovery TTL, ping timeout, Web terminal toggle/port.
- **Tashnet** — key, device name, agent port, auto-discovery, location sharing, allow SSH, start/stop agent, generate key, join steps.
- **Pi-hole** — URL, API token (v5), password (v6).
- **Plugins** — auto-run, default timeout, folder, create sample, rescan, open folder, plugin settings (text/bool/choice/number/password) and plugin card toggles.
- **Updates** — Beta release channel, check for update (downloads, verifies and installs Tash itself; restart to use it), Install / downgrade version.
- **Key Bindings** — rebind every action except `Ctrl+C` (global actions plus Deck, Network, Docker, Catalog, Map, NAS, Pi-hole, Plugins/catalog/module, Settings card and About/page actions). Press `Enter` and type a single key, a key name (`space`, `tab`, `shift+tab`, `ctrl+k`, …), or press the key combination itself. Conflicts are checked per scope and global actions always win.
- **Config & Data** — save now, back up, open config folder, reset settings.

Reset restores the defaults for appearance (including clock format/timezone and navigation bar position), modules, Key Bindings, Deck cards, Device Map, Network, Tashnet port/auto-discovery, NAS, and Plugins (including `disabled_plugins`), while keeping your accepted Terms, Tashnet key, agent ID, device name, manual locations and `plugin_config`. It does not create a backup automatically.

Prompt-based key rebinding starts with an empty field (its hint shows the current key) so you can type a literal key, a key name, or press a combination. Reserved, duplicate or unknown keys are rejected with a toast and the previous binding stays. The same keymap powers the footer hints and the help overlay, so every hint updates to match your bindings.

## Keybindings

### Global

| Key | Action |
| --- | --- |
| `1` … `9` | Jump to the visible page with that number. Page numbers stay contiguous when modules are hidden. |
| `Tab` / `Shift+Tab` | Cycle through visible pages (rebindable as `nav_next` / `nav_prev`). |
| `r` | Refresh every collector now (rebindable). |
| `t` | Cycle themes and save the choice (rebindable). |
| `/` | Open global search (rebindable as `search`). |
| `!` | Open alerts plus the full services and listening-ports list (rebindable as `alerts`). |
| `:` | Open the command palette (rebindable). |
| `?` | Open help (rebindable). |
| `q` / `Ctrl+C` | Quit (rebindable as `quit`; `Ctrl+C` is always a hard quit). The TUI also stops the embedded Tashnet agent. |
| `Esc` | Close an overlay, or clear the Catalog search. |

The default navigation bar sits on the left on wide terminals; set `nav.position` to `left`, `right`, `top` or `bottom`. On narrow terminals (< 92 columns) a sidebar position becomes a compact strip, `bottom` stays at the bottom, and the other positions sit at the top.

### Pages

| Page | Keys |
| --- | --- |
| **Deck** | `c` Catalog · `d` Docker · `n` Network · `m` Map · `s` Settings · `p` Plugins · `:` commands. |
| **Network** | `↑`/`↓` or `j` select · `p` ping · `Enter` details · `s` message · `f` send file · `a` toggle agent · `g` new key · `k` key & join steps · `c` Catalog. |
| **Docker** | `↑`/`↓` or `j`/`k` select · `[`/`]` or `←`/`→` switch Containers/Stacks/Images · `s` start/stop · `R` restart · `l` logs · `d` remove (asks first) · `Enter` details · `c` Catalog. |
| **Catalog** | `/` search · `←`/`→` previous/next category (also `c`/`C`, `h`/`l`, `[`/`]`) · `↑`/`↓` or `j`/`k` select · `Enter` details · `i` install · `u` uninstall · `o` open web UI/homepage. |
| **Map** | Arrows or `h`/`j`/`k`/`l` pan · `K`/`J`/`H`/`L` pan faster (capital `L` is labels) · `+`/`-` zoom · `a` auto-fit · `g` relays · `L` labels · `n`/`p` next/previous point · `Enter` details. The offline map preserves the aspect ratio of continents and countries at every zoom; no network or tiles are used. |
| **NAS** | `↑`/`↓` or `j`/`k` select · `Enter`/`→` open folder or download file · `←`/`Backspace` go up (or back to the local NAS) · `u` upload · `n` new folder · `d` delete (asks first) · `o` open local file · `p` switch local/peer · `e` or `Space` enable/disable sharing · `a` change quota. All NAS actions except `Space` are rebindable; defaults are shown here. |
| **Plugins** | `↑`/`↓` or `j`/`k` select · `Space`/`e` enable/disable · `o` run now · `n` sample · `R` reload · `Enter` details. |
| **Settings** | `↑`/`↓` or `j`/`k` move · `←`/`→` or `Enter` change/cycle/adjust/run · `Space` toggle · `t` theme · `Esc` back. |
| **About** | `o` repository · `d` docs · `i` issues. |

### Overlays

| Overlay | Keys |
| --- | --- |
| Command palette | Type to filter, `↑`/`↓` select, `Tab` complete the highlighted command, `Enter` run, `Esc` close. |
| Prompt | Standard line editing; `Enter` submit, `Esc` cancel. Key-rebinding prompts accept a typed character, a key name, or a key combination. |
| Confirm | `y` or `Enter` confirm; `n`, `Esc` or `q` cancel. |
| Detail / logs / help | `↑`/`↓` or `j`/`k` scroll · `PgUp`/`b` and `PgDn`/`Space`/`f` page · `g`/`Home` top · `G`/`End` bottom · `Esc`/`q`/`Enter` close. |
| Theme editor | Arrows or `h`/`j`/`k`/`l` move hue (←→) and saturation (↑↓) · `-`/`+` brightness · `Tab` switches wheel/RGB channel editing · `s`/`[`/`]` or `1`–`6` choose slot (`primary`, `secondary`, `accent`, `good`, `warn`, `bad`) · `Enter` prompts for a name and saves · `Esc` cancels. |
| Gradient editor | Same hue × saturation wheel, brightness and `Tab` RGB controls · `s`/`[`/`]` or `1`/`2` choose Start or End stop · `r` resets to the active theme's colors · `Enter` applies and saves `gradient_from`/`gradient_to` · `Esc` cancels. |

Terminals smaller than **64×16** show a “too small” message instead of the dashboard. At widths below **92** the sidebar is replaced by a compact navigation strip (sides become horizontal strips). Long footer hints wrap onto up to three lines instead of being clipped (the Theme and Gradient editors show a single concise footer hint line), and every rendered line leaves the terminal's final column untouched to avoid wrap corruption.

### Command palette

The palette accepts:

- Pages: `deck`, `network`, `docker`, `catalog`, `map`, `nas`, `plugins`, `settings`, `about`.
- Actions: `refresh`, `theme`, `theme editor`, `gradient editor`, `themes`, `privacy`, `disk c`, `disk d`, `disk combined`, `disk separate`, `gpu`, `agent`, `key`, `help`, `quit`.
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

### Custom themes and the true-color theme editor

Open the editor with `:theme editor` or Settings → Custom theme editor. It renders a live 24-bit hue × saturation color wheel with a brightness control; `Tab` switches to 8-bit RGB channel editing so every one of the 16,777,216 (16.7M) accent colors is reachable. The overlay recolors itself as you move, and `Enter` prompts for a name and writes a JSON theme file into the `themes/` folder under the Tash config root:

```json
{
  "name": "ocean_blue",
  "accent": "#0CC84D",
  "colors": {
    "secondary": "#1E88E5",
    "accent": "#FFB300"
  }
}
```

- `name` must be a lower-case slug (`a–z`, `0–9`, `_`, `-`, 1–32 characters); built-in theme names are reserved.
- `accent` is a `#RRGGBB` color. The remaining palette slots are derived deterministically from its hue, saturation and brightness, so a single accent produces a complete readable theme.
- Press `s`/`[`/`]` or `1`–`6` to switch between the six editable palette slots: `primary`, `secondary`, `accent`, `good`, `warn` and `bad`. `primary` is the seed accent (stored as `accent` in the JSON); the other slots start at the colors derived from it. A non-primary slot is saved as a `colors` override only when its chosen color differs from the color derived from `primary`, so slots you leave untouched keep following `primary` when you change the seed.
- Optional `colors` overrides accept any palette slot: `primary`, `secondary`, `accent`, `good`, `warn`, `bad`, `text`, `muted`, `faint`, `border`, `focus`, `selection`, `on_selection`, `panel`, `panel_alt`, `land`, `ocean`, `grid`, `relay`, `track`. Hand-edited custom themes may therefore override slots beyond the six exposed in the editor; those extra overrides are preserved when the theme is saved again from the editor.
- Files are written atomically with owner-only permissions; corrupt or invalid files are ignored, and unknown or removed custom themes fall back to `aurora`.

Custom themes appear in Settings theme cycling, `tash render --themes`, `--theme NAME` and `tash config validate`. Use Settings → Custom themes folder (or `:themes`) to open the folder in your file manager and export/copy themes.

### Custom gradient colors

The Tash gradient is used on the header wordmark, the About banner and the Terms header. By default it runs from the active theme's `Primary` to its `Secondary` color. Open the live editor with `:gradient editor` or Settings → Gradient colors (the Settings row also shows a live preview):

- Start and End stops use the same 24-bit hue × saturation color wheel, brightness controls and `Tab` RGB channel editing as the theme editor, with a live blended bar and wordmark preview.
- `s`/`[`/`]` or `1`/`2` switch between the Start and End stops.
- `r` resets both stops to the active theme's `Primary` and `Secondary` colors.
- `Enter` applies the stops, sets `show_gradient` behavior unchanged, and saves normalized `gradient_from` and `gradient_to` (`#RRGGBB`) to `config.json` (or clears them when reset to theme colors). `Esc` cancels without changing the config.
- Set `"show_gradient": false` to keep flat accents on the header and About banner; the gradient editor and Settings preview still show the full-color gradient with a notice that gradient accents are off. The Terms header keeps its gradient.

## Validation and recovery

`config.Validate` is applied on load and before every save:

- Unknown themes (neither built-in nor a valid custom theme in `themes/`) fall back to `aurora`.
- `gradient_from` and `gradient_to` are trimmed and normalized to uppercase `#RRGGBB`; empty or invalid values are cleared so the gradient follows the active theme.
- An invalid `display.disk_mode` resets to `c`.
- If `privacy.enabled` is true with no blur categories selected, all categories are turned on.
- `version` below 1 becomes 1, then version 1 files are migrated to schema **2** with `modules.nas = true` (so existing installs keep the NAS page), and version 1–2 files to schema **3** with `modules.pihole = true`. Lower/unknown schema versions are raised to 3; a future schema written by a newer version is preserved on save.
- An empty `clock_format` becomes `Mon 15:04:05`; whitespace is trimmed.
- `clock_timezone` is trimmed; an unknown IANA timezone is cleared back to the system clock.
- An invalid `nav.position` becomes `left`.
- `ui_scale` defaults to 100 when zero and is clamped to 75–200.
- `keymap` entries are normalized; invalid, reserved or `ctrl+c` bindings fall back to the action's default. Hand-edited duplicate keys are dropped (a conflicting action falls back to its default when that default is free). Missing action IDs are filled with defaults.
- `refresh_seconds` is clamped to 2–300.
- `nas.quota_bytes` defaults to 10 GiB when zero/negative and is clamped to 1 MiB–10 TiB; `nas.directory` is trimmed.
- `network.probe_timeout_ms` is clamped to 200–5000.
- `network.discovery_ttl_seconds` is clamped to 5–600.
- `network.ping_timeout_seconds` is clamped to 2–60.
- `tashnet.port` is clamped to 1024–65535.
- `plugins.timeout_seconds` is clamped to 2–120; `plugins.inherit_env` is a boolean (default `false`, omitted from JSON when false).
- A missing `tashnet.agent_id` is generated; an empty `tashnet.name` becomes the hostname.
- `deck.order` drops invalid/duplicate IDs and appends missing cards.
- `disabled_plugins` is trimmed and de-duplicated.
- `locations` keys are trimmed, lowercased and stripped of trailing dots; entries that are all-zero or have invalid coordinates are dropped.
- Missing `locations` and `plugin_config` objects become empty objects.

`plugin_config` is passed through untouched.

The Tashnet key is only format-checked when a feature needs it (`tash net`, the agent, doctor, and key display); a malformed key is reported rather than silently replaced. If `config.json` cannot be parsed, Tash exits with the file path and JSON error instead of overwriting it. Restore a backup or delete the file to let Tash create defaults on the next run.

If a save fails (for example, the file is read-only), the TUI shows a toast with the error; the change still applies for the current session. `tash doctor` reports whether the config file exists and whether the key is valid without printing the key itself.
