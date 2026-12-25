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
  "tash_version": "1.2.2",
  "time": "2026-01-02T15:04:05.1234567Z",
  "config": {
    "paths": ["C:\\", "D:\\"],
    "warn_percent": 85
  }
}
```

`config` is the contents of `plugin_config.<id>` from `config.json`, or omitted when unset. Plugins that do not need input can ignore stdin entirely; Tash still writes it and will not block.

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

It is passed through untouched as `config` on stdin. Tash does not validate or redact it. Values can be strings, numbers, booleans, arrays or nested objects. Because `config.json` also holds the Tashnet key, keep it private (`0600` where supported).

## Managing plugins

### Plugins page

| Key | Action |
| --- | --- |
| `↑` / `↓` or `j` / `k` | Select a plugin. |
| `Space` or `e` | Enable or disable the selected plugin. |
| `o` | Run the selected plugin now. |
| `n` | Create the sample plugin if it does not exist. |
| `R` | Rescan the plugins folder. |
| `Enter` | Details: manifest, last error, widgets and duration. |

Disabled plugin IDs are stored in `disabled_plugins` in `config.json`. The Deck shows widgets from enabled plugins with a successful last run.

### CLI

```sh
tash plugins list [--json] [--config PATH]
tash plugins run <id> [--json] [--config PATH]
tash plugins sample [--config PATH]
tash plugins dir [--config PATH]
```

- **list** prints `ID`, `STATE` (`enabled`, `disabled`, `broken`), name, version, interval and last run. `--json` emits the full status array, including cached widgets and errors.
- **run** executes one plugin immediately and prints its widgets, duration and errors. `--json` returns `{"result": …}` plus `error` when the run failed. It exits `1` if the plugin failed or reported an error.
- **sample** creates `plugins/sample/` with a working manifest and script for the current OS. It is idempotent.
- **dir** prints the active plugins folder.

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

Plugins are ordinary programs and run with **your** user privileges. There is **no sandbox**, permission prompt, filesystem jail, network restriction or resource limit beyond the timeout and output caps. Only install plugins you trust, and review scripts before enabling them. Prefer the default `plugins.inherit_env: false` so host credentials in environment variables are not exposed; set `inherit_env: true` only when a trusted plugin needs them. Store secrets in `plugin_config` only if you are comfortable with them living in `config.json`; prefer the OS keychain or environment variables for high-value credentials.

Entry validation resolves symlinks: `resolveEntry` resolves the plugin folder and the manifest entry with `filepath.EvalSymlinks`, requires the resolved path to remain inside the resolved plugin folder, and requires a regular file. A symlink that points outside the plugin folder (whether a file or a directory component) marks the plugin broken and it is never executed. A symlink whose target stays inside the plugin folder is allowed. Validation happens when the plugin is loaded; the script itself still executes with your full account privileges and can modify files in its own folder or anywhere else you can write, so treat plugin folders as code you trust.

When a plugin run times out or is cancelled, Tash terminates the child process and, where the platform supports it, its child processes (the process group on Unix, `taskkill /PID <pid> /T /F` with a direct kill fallback on Windows). This is cleanup for runaway scripts, not containment: a plugin can start detached processes or open network connections regardless, because it has your user privileges.
