# Plugins

Tash plugins are small scripts or programs that turn anything you can query into dashboard widgets. A plugin is just a folder with a `plugin.json` manifest and an entry file. Tash runs the entry on a schedule, passes it JSON on stdin, and reads widgets back from stdout. There is no SDK to install and no server to host.

The built-in **Plugins** page lists every plugin, shows its last result, and lets you enable, disable, run, reload and create a starter plugin.

## Folder layout

Plugins live in the Tash plugins directory, one folder per plugin:

```text
<config-root>/plugins/
  sample/
    plugin.json
    sample.ps1        # or sample.sh on macOS/Linux
  disk-check/
    plugin.json
    check.py
```

The default directory is `<config-root>/plugins`, where the config root is `%AppData%\Tash`, `~/Library/Application Support/Tash`, `~/.config/Tash`, or `TASH_HOME`. Set `plugins.directory` in `config.json` to use another folder. `tash plugins dir` prints the active path.

Folder names are only cosmetic; the plugin's identity is the `id` inside `plugin.json`. Tash rescans the directory on startup, when the folder changes in Settings, and when you press `R` on the Plugins page.

## Manifest

`plugin.json` is the only required file. A complete example:

```json
{
  "id": "disk-check",
  "name": "Disk space",
  "version": "1.0.0",
  "description": "Free space on the drives I care about",
  "author": "you",
  "entry": "check.ps1",
  "args": ["--brief"],
  "interval": 300,
  "timeout": 20,
  "env": {
    "CHECK_MODE": "fast"
  }
}
```

| Field | Type | Required | Default | Notes |
| --- | --- | --- | --- | --- |
| `id` | string | yes | — | Lowercase letters, digits, `-` and `_`; must start with a letter or digit; 1–40 characters. Must be unique. |
| `name` | string | no | `id` | Display name. |
| `version` | string | no | `0.0.0` | Free-form. |
| `description` | string | no | empty | Shown on the Plugins page and in details. |
| `author` | string | no | empty | Free-form. |
| `entry` | string | yes | — | Relative path inside the plugin folder. Absolute paths and `..` escapes are rejected. Must be an existing file. |
| `args` | array | no | `[]` | Extra arguments appended to the interpreter command. |
| `interval` | number | no | `60` | Seconds between automatic runs, clamped to **5–86400**. |
| `timeout` | number | no | `plugins.timeout_seconds` (15) | Seconds per run, clamped to **1–120**. |
| `env` | object | no | `{}` | Extra literal environment variables for the process. Applied after Tash's `TASH_*` variables and wins on name collisions. |

Validation is strict: a plugin with a bad ID, a missing entry, or an entry outside its folder is listed as **broken** with the reason, and is never executed. Entry paths are resolved with all symlinks evaluated; an escaping symlink is rejected. See [Security notes](#security-notes) and the host environment policy under [Environment](#environment).

## Plugin catalog

The **Plugins** page lists both local plugins and downloadable plugins from [`github.com/nypryt/Tash-Plugins`](https://github.com/nypryt/Tash-Plugins). Press `c` to switch between the local list and the catalog; the catalog only shows top-level folders whose `plugin.json` is a valid plugin manifest (invalid or placeholder folders are skipped) and every catalog entry is checked again before installation.

```sh
tash plugins catalog [--json]
tash plugins install <id> [--json]
tash plugins remove <id> [--json]
```

- **catalog** fetches the repository tree, validates each folder's `plugin.json`, and lists the installable plugins with installed/local state.
- **install** downloads the plugin folder (including subfolders) into the plugins directory, validates the manifest and entry, and never overwrites an existing installed plugin. In the catalog view `i` installs or reinstalls and `x` removes.
- **remove** deletes an installed plugin folder after confirmation in the UI (or directly from the CLI).

The empty state on both the local and catalog views explains where the catalog lives (`github.com/nypryt/Tash-Plugins`) and how to open it.

## Plugin extensions

Manifests may declare additional optional extension fields. Older manifests remain valid unchanged, and disabled or broken plugins contribute nothing.

```json
{
  "id": "weather",
  "name": "Weather",
  "entry": "weather.sh",
  "modules": [
    {"id": "forecast", "name": "Forecast", "description": "Detailed forecast", "icon": "cloud"}
  ],
  "settings": [
    {"id": "city", "name": "City", "type": "text", "default": "London"},
    {"id": "units", "label": "Units", "type": "choice", "options": ["c", "f"], "default": "c"},
    {"id": "refresh", "type": "number", "min": 1, "max": 60, "default": 10}
  ],
  "tabs": [
    {"id": "today", "name": "Today", "module": "forecast"},
    {"id": "week", "name": "Week", "module": "forecast"}
  ],
  "cards": [
    {"id": "now", "title": "Weather now", "widget": "Weather"},
    {"id": "rain", "title": "Rain", "widget": "Rain chance"}
  ],
  "catalog_apps": [
    {
      "id": "my-weather",
      "name": "My Weather",
      "category": "Monitoring",
      "description": "Local weather dashboard.",
      "kind": "docker",
      "compose": "name: tash-my-weather\nservices:\n  app:\n    image: example/weather\n    ports:\n      - \"{{web}}:8080\"\n",
      "ports": [{"key": "web", "label": "Web UI", "port": 8090, "proto": "tcp"}]
    }
  ],
  "permissions": ["network"],
  "concurrency": 2,
  "rename_modules": {"pihole": "DNS"},
  "remove_modules": ["docker"],
  "rename_settings": {"nas_quota": "NAS size"},
  "remove_settings": ["term"]
}
```

| Field | Limits / rules |
| --- | --- |
| `modules` | Up to 16 `{id, name, description, icon}` entries. Each adds a visible module page (with its own navigation entry) that renders the plugin's widgets; IDs must match `[a-z0-9][a-z0-9_-]{0,39}`. Widgets can set `"tab": "<id-or-name>"` to group under a declared tab. |
| `settings` | Up to 32 `{id, name, label, description, type, default, options, min, max}` entries. `type` is `text` (default), `bool`, `number`, `choice` or `password`; `choice` requires `options`. Values are edited in Settings (`plugin:<plugin>:<setting>`) and stored in `plugin_config.<plugin>`. |
| `tabs` | Up to 16 `{id, name, description, icon, module}` entries. A tab with a `module` belongs to that plugin module page; without `module` it applies to every module the plugin contributes. |
| `cards` | Up to 16 `{id, title, description, widget}` entries. Each adds a dedicated Deck card (`plugin:<plugin>:<card>`) showing the named widget (matched by title/id, otherwise the first widget). Cards can be hidden in Settings. |
| `catalog_apps` | Up to 16 custom Catalog apps. `id`, `name`, `description` and `category` are required; `kind` is `docker` (requires `compose`) or `system` (requires `install`). Built-in apps win when IDs collide; invalid entries are skipped. |
| `permissions` | Optional list from the closed set `network`, `filesystem`, `process`, `docker`, `system`, `nas`, `config`, `notifications`. Unknown names make the manifest broken. They are passed to the plugin as `Input.Permissions` and shown in details/settings; they are informational, not a sandbox. |
| `concurrency` | Clamped to 1–8 (default 1). Controls how many overlapping runs of this plugin may execute before new callers join an in-flight run. |
| `rename_modules` | Map of built-in or plugin module ID → display name. |
| `remove_modules` | List of built-in/plugin module IDs to hide entirely. |
| `rename_settings` | Map of setting ID → display label. |
| `remove_settings` | List of built-in setting IDs to hide. |

Built-in module IDs are `docker`, `tailscale`, `tashnet`, `catalog`, `plugins`, `map`, `nas` and `pihole`. Module and setting IDs are reserved for their existing owners; plugin module pages start after the built-in page range, and `TASH_*` environment variables stay reserved. `tash plugins extensions` prints the currently contributed modules, settings, tabs, cards and catalog apps.

## Entry types

The entry file extension selects the interpreter:

| Extension | Runs with | Command |
| --- | --- | --- |
| `.ps1` | PowerShell | `pwsh`, `powershell.exe` or `powershell` with `-NoProfile -ExecutionPolicy Bypass -File <entry> [args]` |
| `.sh` | POSIX shell | `/bin/sh`, `sh` or `bash` with `<entry> [args]` |
| `.bat`, `.cmd` | Windows command shell | `cmd.exe /c <entry> [args]` (Windows only) |
| `.py` | Python | `python3`, `python` or `py` with `<entry> [args]` |
| `.js` | Node.js | `node` or `node.exe` with `<entry> [args]` |
| anything else | Direct execution | The file itself with `[args]`; use this for compiled binaries and executables with a shebang. |

Tash runs the process with the plugin folder as the working directory. Interpreters are resolved from `PATH`, so Python or Node.js must be installed if you use those entry types. On Windows, `.sh` files need a shell on `PATH` such as Git Bash; `.ps1` is the natural choice.

## Execution contract

### Environment

Every plugin receives these variables:

| Variable | Value |
| --- | --- |
| `TASH_PLUGIN_ID` | The manifest `id`. |
| `TASH_PLUGIN_DIR` | Absolute path to the plugin folder. |
| `TASH_HOSTNAME` | The machine hostname. |
| `TASH_OS` | `windows`, `darwin`, `linux`, etc. |
| `TASH_ARCH` | `amd64`, `arm64`, `386`, … |
| `TASH_VERSION` | The running Tash version. |

Manifest `env` entries are added after these. They are literal strings; Tash does not expand variables in them, and they override any inherited or `TASH_*` variable with the same name.

#### Host environment policy (`plugins.inherit_env`)

Whether the rest of Tash's host environment is passed to the child is controlled by the global `plugins.inherit_env` setting in `config.json` (default **`false`**):

- **`false` (default, restricted):** the child starts from a small allowlisted base environment on the host, then `TASH_*` variables, then manifest `env`. Nothing else from the host environment is passed, so host credentials, cloud tokens, CI secrets and unrelated variables do not leak into plugins by accident. The allowlist keeps ordinary interpreters and toolchains working: `PATH`, `HOME`, `USER`, `LOGNAME`, `SHELL`, `TMPDIR`, `TMP`, `TEMP`, `TZ`, `LANG`, `LC_ALL`, plus Windows basics such as `SystemRoot`, `windir`, `ComSpec`, `PATHEXT`, `USERPROFILE`, `HOMEDRIVE`, `HOMEPATH`, `APPDATA`, `LOCALAPPDATA`, `ProgramFiles`, `ProgramFiles(x86)`, `ProgramData`, `NUMBER_OF_PROCESSORS`, `PROCESSOR_ARCHITECTURE` and `OS`.
- **`true` (inherit host environment):** the child inherits Tash's complete host environment, with the `TASH_*` variables and manifest `env` appended. Use this only for plugins you trust that genuinely need host environment variables (for example an existing tool's credentials).

This setting changes only which environment variables are passed to the child; it is **not** a sandbox. In both modes a plugin runs as your user and can still read files, environment-adjacent secrets such as `config.json` (including `tashnet.key`), and anything else your account can access. The restricted default limits accidental leakage through the environment, not a malicious plugin. See [Security notes](#security-notes).

### Input (stdin)

Tash writes one JSON object to stdin and closes it:

```json
{
  "protocol": 1,
  "plugin": "disk-check",
  "hostname": "atlas",
  "os": "windows",
  "arch": "amd64",
  "tash_version": "1.2.3",
  "time": "2026-01-02T15:04:05.1234567Z",
  "config": {
    "paths": ["C:\\", "D:\\"],
    "warn_percent": 85
  }
}
```

`config` is the merged contents of `plugin_config.<id>` from `config.json`, including values for any manifest-declared `settings` (with defaults and type validation applied) and any other saved keys passed through untouched. It is omitted when there are neither. `permissions` lists the manifest's declared permissions when any are set. Plugins that do not need input can ignore stdin entirely; Tash still writes it and will not block.

### Output (stdout)

Any of these forms is accepted:

1. **Wrapped widgets** — the recommended shape:

   ```json
   {
     "widgets": [
       {
         "title": "Disk C:",
         "value": "62% used",
         "detail": "112 GB free of 476 GB",
         "status": "ok",
         "sparkline": [55, 58, 60, 61, 62]
       }
     ]
   }
   ```

2. **A single widget object** with a `title` or `value`:

   ```json
   {"title": "Uptime", "value": "14d 3h", "status": "ok"}
   ```

3. **An array of widget objects**:

   ```json
   [{"title": "A", "value": "1"}, {"title": "B", "value": "2"}]
   ```

4. **Plain text** — the first line becomes the value (up to 120 runes), and the remaining lines are joined into the detail (up to 300 runes). This is handy for one-liners:

   ```text
   42% used
   /home has 118 GB free
   ```

Output is trimmed before parsing. Empty output is an error. Exit code `0` means success; any other exit code marks the run as failed, and the first non-empty line of stderr (up to 200 runes) becomes the error shown in the UI.

### Widgets

| Field | Type | Limits |
| --- | --- | --- |
| `title` | string | Trimmed; defaults to the plugin name; max **60** runes. |
| `value` | string | Trimmed; max **160** runes; an empty value becomes `—`. |
| `detail` | string | Trimmed; max **400** runes. |
| `status` | string | `ok`, `warn` or `err`. Anything else (including empty) becomes `ok`. |
| `sparkline` | array of numbers | Max **64** points. `NaN` and infinities are dropped; an empty result removes the sparkline. |
| `tab` | string | Trimmed; max **40** runes. Groups the widget under a declared tab ID or display name on a plugin module page. |

A plugin can return at most **8** widgets per run. Extra widgets are dropped. Widgets from disabled plugins and plugins whose last run failed are not shown on the Deck.

### Scheduling and concurrency

When `plugins.auto_run` is `true` (the default), Tash runs each enabled plugin when its cached result is older than its `interval`. Up to **6** plugins run concurrently. A run is cancelled when it exceeds `timeout`; the UI shows `timed out after Ns`.

`plugins.auto_run: false` disables background runs. Plugins then run only when you press `o` on the Plugins page, use the `plugin run` palette command, or call `tash plugins run <id>`. Cached results remain visible.

The default timeout for manifests without `timeout` is `plugins.timeout_seconds` (default 15, clamped to 2–120 in config). Manifest timeouts are clamped to 1–120.

## Worked examples

### PowerShell (Windows)

`plugins/disk/plugin.json`:

```json
{
  "id": "disk",
  "name": "Disk space",
  "entry": "disk.ps1",
  "interval": 300,
  "timeout": 20
}
```

`plugins/disk/disk.ps1`:

```powershell
$inputJson = [Console]::In.ReadToEnd()
$ctx = $inputJson | ConvertFrom-Json
$warn = 85
if ($ctx.config.warn_percent) { $warn = [int]$ctx.config.warn_percent }

$widgets = @()
Get-PSDrive -PSProvider FileSystem | Where-Object { $_.Used -ne $null } | ForEach-Object {
  $total = $_.Used + $_.Free
  if ($total -le 0) { return }
  $pct = [math]::Round(($_.Used / $total) * 100)
  $status = if ($pct -ge $warn) { "warn" } else { "ok" }
  $widgets += @{
    title = "Disk $($_.Name):"
    value = "$pct% used"
    detail = "$([math]::Round($_.Free / 1GB, 1)) GB free of $([math]::Round($total / 1GB, 1)) GB"
    status = $status
  }
}

@{ widgets = $widgets } | ConvertTo-Json -Depth 6
```

### POSIX shell (macOS/Linux)

`plugins/load/plugin.json`:

```json
{
  "id": "load",
  "name": "Load average",
  "entry": "load.sh",
  "interval": 30
}
```

`plugins/load/load.sh` (remember `chmod +x load.sh`):

```sh
#!/bin/sh
set -eu
if [ -r /proc/loadavg ]; then
  load=$(cut -d' ' -f1 /proc/loadavg)
else
  load=$(sysctl -n vm.loadavg | awk '{print $2}')
fi
printf '{"widgets":[{"title":"Load average","value":"%s","status":"ok"}]}\n' "$load"
```

### Python

```python
#!/usr/bin/env python3
import json, shutil, sys

ctx = json.load(sys.stdin)
path = ctx.get("config", {}).get("path", "/")
usage = shutil.disk_usage(path)
free = round(100 * usage.free / usage.total)
print(json.dumps({
    "widgets": [{
        "title": "Free space",
        "value": f"{free}%",
        "detail": path,
        "status": "warn" if free < 10 else "ok",
        "sparkline": [free],
    }]
}))
```

### Node.js

```javascript
let raw = "";
process.stdin.on("data", (c) => (raw += c));
process.stdin.on("end", () => {
  const ctx = JSON.parse(raw || "{}");
  const widget = {
    title: "Node",
    value: process.version,
    detail: `plugin ${ctx.plugin} on ${ctx.os}/${ctx.arch}`,
    status: "ok",
  };
  process.stdout.write(JSON.stringify({ widgets: [widget] }));
});
```

### Compiled binary

Set `"entry": "bin/mytool"` (or `mytool.exe` on Windows). Tash executes it directly. Binaries can be platform-specific; ship one folder per platform or detect `TASH_OS` inside the program.

## Plugin configuration

Arbitrary JSON per plugin lives in `config.json`:

```json
"plugin_config": {
  "disk": {
    "warn_percent": 85
  },
  "api-check": {
    "url": "https://example.com/health",
    "token": "secret"
  }
}
```

It is passed as `config` on stdin. Undeclared keys are passed through untouched; keys matching manifest `settings` are normalized against their declared type, range and defaults (invalid saved values fall back to the default). Values can be strings, numbers, booleans, arrays or nested objects. Tash does not redact `plugin_config`. Because `config.json` also holds the Tashnet key, keep it private (`0600` where supported). Manifest settings can be edited in Settings or with `tash plugins config <id> key=value` (use `--unset KEY` to revert to the default).

## Managing plugins

### Plugins page

| Key | Action |
| --- | --- |
| `↑` / `↓` or `j` / `k` | Select a plugin. |
| `Space` or `e` | Enable or disable the selected plugin. |
| `o` | Run the selected plugin now. |
| `n` | Create the sample plugin if it does not exist. |
| `R` | Rescan the plugins folder (or reload the downloadable catalog in catalog view). |
| `c` | Switch between the local plugins list and the downloadable catalog from `github.com/nypryt/Tash-Plugins`. |
| `i` | Catalog view: install or reinstall the selected plugin. |
| `x` | Remove the selected plugin folder (asks first). |
| `Enter` | Details: manifest, extensions, last error, widgets and duration. |

Disabled plugin IDs are stored in `disabled_plugins` in `config.json`. The Deck shows widgets from enabled plugins with a successful last run, plus dedicated cards declared in `cards`. Settings shows plugin-declared settings, plugin cards, and rename/remove overrides from enabled plugins.

### CLI

```sh
tash plugins list [--json] [--config PATH]
tash plugins run <id> [--json] [--config PATH]
tash plugins sample [--config PATH]
tash plugins dir [--config PATH]
tash plugins catalog [--json] [--config PATH]
tash plugins install <id> [--json] [--config PATH]
tash plugins remove <id> [--json] [--config PATH]
tash plugins config <id> [key=value ...] [--unset KEY] [--json] [--config PATH]
tash plugins extensions [--json] [--config PATH]
```

- **list** prints `ID`, `STATE` (`enabled`, `disabled`, `broken`), name, version, interval and last run. `--json` emits the full status array, including cached widgets and errors.
- **run** executes one plugin immediately and prints its widgets, duration and errors. `--json` returns `{"result": …}` plus `error` when the run failed. It exits `1` if the plugin failed or reported an error.
- **sample** creates `plugins/sample/` with a working manifest and script for the current OS. It is idempotent.
- **dir** prints the active plugins folder.
- **catalog** lists valid downloadable plugins from `github.com/nypryt/Tash-Plugins` with their installed/local state; `--json` emits the raw entries.
- **install** downloads and validates a catalog plugin into the plugins folder; **remove** deletes an installed plugin folder.
- **config** shows or updates saved values for a plugin's settings (including manifest-declared settings); `--unset` removes a value so it falls back to the default.
- **extensions** prints contributed modules, settings, tabs, Deck cards and Catalog apps; `--json` emits the full extension set.

Exit codes: `0` success, `1` runtime failure, `2` usage error.

### Command palette

`:plugin run`, `:plugin sample` and `:plugin reload` run the same actions from any page.

## Troubleshooting

| Symptom | Likely cause | Fix |
| --- | --- | --- |
| Plugin listed as **broken** | Missing/invalid `plugin.json`, bad `id`, entry missing, or entry escapes the folder. | Open details or `tash plugins list` to read the exact error. |
| `PowerShell is required` / `sh is required` / `Python is required` / `Node.js is required` | The interpreter for that entry type is not on `PATH`. | Install it, or switch to a compiled entry or another extension. |
| `timed out after Ns` | The script ran longer than its timeout. | Raise `timeout` (max 120) or make the script faster. Remember `interval` is not a deadline. |
| `plugin produced no output` | The script printed nothing. | Print JSON or at least one line. Do not write only to stderr. |
| `invalid character …` | The script printed logs before/after the JSON. | Write diagnostics to stderr; keep stdout machine-readable. |
| Widgets missing from the Deck | Plugin disabled, last run failed, or `auto_run` is off with no cached result. | Check the Plugins page; run it with `o`. |
| Sparkline missing | All points were `NaN`/infinite or the list was empty. | Emit finite numbers. |
| Output truncated | Widget limits are enforced. | Shorten title/value/detail; split data across widgets (max 8). |

## Security notes

Plugins are ordinary programs and run with **your** user privileges. There is **no sandbox**, permission prompt, filesystem jail, network restriction or resource limit beyond the timeout and output caps; manifest `permissions` are declarative metadata passed to the plugin, not an enforcement boundary. Only install plugins you trust (including from the catalog), and review scripts before enabling them. Catalog installation validates manifests and plugin IDs before writing into the plugins folder and never overwrites an installed plugin. Prefer the default `plugins.inherit_env: false` so host credentials in environment variables are not exposed; set `inherit_env: true` only when a trusted plugin needs them. Store secrets in `plugin_config` only if you are comfortable with them living in `config.json`; prefer the OS keychain or environment variables for high-value credentials.

Entry validation resolves symlinks: `resolveEntry` resolves the plugin folder and the manifest entry with `filepath.EvalSymlinks`, requires the resolved path to remain inside the resolved plugin folder, and requires a regular file. A symlink that points outside the plugin folder (whether a file or a directory component) marks the plugin broken and it is never executed. A symlink whose target stays inside the plugin folder is allowed. Validation happens when the plugin is loaded; the script itself still executes with your full account privileges and can modify files in its own folder or anywhere else you can write, so treat plugin folders as code you trust.

When a plugin run times out or is cancelled, Tash terminates the child process and, where the platform supports it, its child processes (the process group on Unix, `taskkill /PID <pid> /T /F` with a direct kill fallback on Windows). This is cleanup for runaway scripts, not containment: a plugin can start detached processes or open network connections regardless, because it has your user privileges.
