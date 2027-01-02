# Tashnet

Tashnet is Tash's encrypted device-to-device layer. It lets Tash instances that share one **network key** find each other over Tailscale and exchange status, performance and storage summaries, shared locations, short messages, file drops, pings, opt-in remote commands and remote NAS access through a small authenticated agent. There is no Tash server, no account and no relay operated by this project: traffic goes directly between your devices, inside Tailscale's WireGuard tunnels.

Tashnet is optional. The dashboard works without it, and nothing is exposed when no key is configured.

## What you need

- **Tailscale** installed, signed in to the same tailnet and connected on every device. Tashnet uses the Tailscale IP, so the tailnet must be up before the agent starts.
- The **same network key** on every device.
- TCP port **47821** (configurable) reachable between tailnet devices. Tailscale ACLs must allow it; the host firewall usually does not need a rule because Tailscale traffic arrives on the tailnet interface.
- Tash running, or `tash net agent` running headless on the devices you want to reach.

## Keys and identifiers

### Network key

A key looks like this:

```text
tsk_5nQ0m8Yt2c0Kq3Wv7pX1sR4uB6hJ9aLdE2fG3hI4jK5
```

It is `tsk_` followed by 32 cryptographically random bytes encoded with unpadded base64url, for **43 characters** after the prefix. The key is the only secret in Tashnet: every device with the same key joins the same network and can call every authenticated endpoint on every peer.

Generate one with:

```sh
tash net key --new
```

or press `g` on the Network page, or use Settings → Tashnet → Generate network key. `--new` writes the key to `config.json` immediately and prints it once. Replacing the key invalidates the old one for every device until they are updated.

The key is stored only in your local `config.json` (mode `0600` where supported). It is redacted by `tash config show`, `tash doctor`, and most UI surfaces; `tash net key` prints only the public network ID unless you pass `--show`, and the Network page's `k` view shows it deliberately.

### Network ID

Every key has a public fingerprint:

```text
NetworkID = "tn-" + hex(SHA-256("tashnet-network-v1|" + key)[0:6])
```

That is `tn-` plus 12 lowercase hex characters. It is safe to share: it identifies the network for discovery and for telling “same network” peers from “different network” peers, but it cannot be used to recover the key. Two devices with different keys see each other as *different network* rather than as trusted peers.

### Authentication token

The bearer token used on authenticated endpoints is derived deterministically:

```text
AuthToken = hex(SHA-256("tashnet-auth-v1|" + key))
```

The result is 64 lowercase hex characters. It is never written to disk; each agent computes it from the key at startup and each client computes it from the same key. A request must send:

```http
Authorization: Bearer <AuthToken>
```

Comparison is constant-time. A missing or wrong key produces `401 unauthorized` on the authenticated endpoints. Discovery does not rely on that: `GET /v1/hello` is unauthenticated and reports the agent's `network_id`, which Tash compares with its own derived network ID to tell “a Tash agent on another network” from “a Tash agent on my network.”

## Transport and security model

Tashnet is HTTP over the Tailscale interface:

- The agent binds to the device's **Tailscale IPv4** (or a specific `--ip`) on the configured port. It does not bind to `0.0.0.0`, so it is not reachable from the LAN or the public internet by default.
- Tailscale encrypts every packet with WireGuard and authenticates devices through the tailnet. Tash does not add TLS on top; there is no certificate to manage, and plain HTTP inside the tunnel avoids a second encryption layer.
- Clients never use an HTTP proxy and never follow redirects.
- `/healthz` and `/v1/hello` are deliberately unauthenticated so discovery and health checks work before a key is trusted. They reveal only public identity: app name, version, device name, hostname, OS/arch, network ID, port and an optional location.
- Everything else — stats, messages, files, pings, SSH and NAS operations — requires the derived bearer token.
- **Location sharing** is on by default: the agent advertises this device's resolved location (manual `locations` override, otherwise Tailscale shared location or relay-derived location) in `/v1/hello`. Set `tashnet.hide_location: true` (Settings → Tashnet → Share location) to stop sharing it.
- **SSH is opt-in**: `POST /v1/ssh` is refused unless this device sets `tashnet.allow_ssh: true` (Settings → Tashnet → Allow SSH from peers). The shared key, same-network check, request timeouts and output caps still apply.
- The network key is a bearer secret. Anyone who obtains it can join the network, read shared status/location, and — if SSH is enabled on a device — run commands there. Share it only over a trusted channel (a password manager, a direct message you trust, or in person), rotate it if it leaks, and never commit it to a repository.
- Tashnet is not a general-purpose VPN or file sync tool. It does not persist messages, scan files, deduplicate uploads, or provide per-device authorization beyond the shared key.

## Agent endpoints

The agent is an `http.Server` with a 5-second header read timeout, a 90-second idle timeout and a 30-second read deadline for request bodies that is refreshed before every body read. The per-read idle deadline (`agentBodyIdleTimeout`, 30 seconds) bounds stalled uploads without cutting off legitimate large transfers that keep making progress: as long as bytes arrive, the transfer may run up to the client's 30-minute transfer limit; if no bytes arrive for 30 seconds the body read fails, the handler aborts, and any partial inbox or NAS temporary file is removed. The deadline is set when a body-consuming request starts and cleared when it finishes so keep-alive connections can serve the next request.

| Method | Path | Auth | Purpose |
| --- | --- | --- | --- |
| `GET` | `/healthz` | no | Liveness probe. Returns `200` with the text `ok`. |
| `GET` | `/v1/hello` | no | Public identity and protocol handshake. |
| `GET` | `/v1/stats` | yes | Full peer summary: identity, performance, per-mount storage and NAS usage. |
| `GET` | `/v1/ping` | yes | Authenticated latency probe used by peers to measure round-trip time. |
| `POST` | `/v1/ssh` | yes + opt-in | Run a command on a peer that set `tashnet.allow_ssh`. |
| `GET` | `/v1/messages` | yes | The peer's recent message feed. |
| `POST` | `/v1/msg` | yes | Deliver a short message to the peer. |
| `PUT` | `/v1/files/{name}` | yes | Upload a file into the peer's inbox. |
| `*` | `/v1/nas/*` | yes | Remote NAS info, listing, download, upload, mkdir and delete; see [NAS endpoints](#nas-endpoints). |

Errors are JSON: `{"error":"unauthorized"}` with an appropriate status. Wrong methods return `405` and an `Allow` header. Unknown paths return `404`. Responses use `Cache-Control: no-store` and `X-Content-Type-Options: nosniff`.

### `GET /v1/hello`

```json
{
  "protocol": 1,
  "app": "tash",
  "version": "1.2.4",
  "agent_id": "a1b2c3d4e5f60718",
  "network_id": "tn-1a2b3c4d5e6f",
  "name": "atlas",
  "hostname": "atlas",
  "os": "linux",
  "arch": "amd64",
  "port": 47821,
  "location": {"lat": 51.5074, "lon": -0.1278, "city": "London", "country": "United Kingdom"},
  "time": "2026-01-02T15:04:05Z"
}
```

`location` is omitted when `tashnet.hide_location` is enabled or when no location is known; otherwise it is the resolved location for this device (manual `locations` overrides first, then Tailscale shared location or relay). A peer accepts a hello only when `app` is `tash` and `protocol` is `1`; anything else is “not a Tash agent” or “unsupported Tashnet protocol”.

### `GET /v1/ping`

Authenticated lightweight probe. Returns `200` with a small JSON object and is used by the Network page's Tashnet ping action to report round-trip latency in milliseconds. Peers without a configured Tashnet key get `401`.

### `POST /v1/ssh`

Opt-in remote command endpoint. The request body (max 64 KiB) is JSON such as `{"command":"uptime","timeout":15}`. The agent refuses with `401` for a wrong/missing key and `403` unless `tashnet.allow_ssh` is true; a different-network key is simply unauthorized. Commands are limited to 8192 bytes, run through the system shell (`cmd.exe /C` on Windows, `/bin/sh -c` elsewhere) without stdin, time out after `timeout` seconds (default 30, clamped 1–120), and capture at most 64 KiB each of stdout and stderr. The response is `SSHResponse` (`stdout`, `stderr`, `exit_code`, `duration_ms`); a timeout exits `124`. The Network page's `x` action prompts for a command and calls this endpoint over the encrypted tailnet. Only enable SSH on devices you intend to control remotely with the shared Tashnet key.

### `GET /v1/stats`

Returns the `/v1/hello` identity fields (with a fresh `time`) plus the peer's performance, storage and NAS summary:

```json
{
  "protocol": 1,
  "app": "tash",
  "version": "1.2.4",
  "name": "atlas",
  "hostname": "atlas",
  "agent_id": "a1b2c3d4e5f60718",
  "network_id": "tn-1a2b3c4d5e6f",
  "os": "linux",
  "arch": "amd64",
  "port": 47821,
  "uptime": 93784,
  "cpu_percent": 7.4,
  "cpu_cores": 8,
  "cpu_model": "Example CPU",
  "procs": 214,
  "mem_percent": 41.2,
  "mem_used": 6612348928,
  "mem_total": 17179869184,
  "swap_used": 134217728,
  "swap_total": 2147483648,
  "load1": 0.42,
  "load5": 0.31,
  "load15": 0.27,
  "load_supported": true,
  "net_rx": 1844674407,
  "net_tx": 982451653,
  "disks": [
    {"mount": "/", "used": 128849018880, "total": 512110190592, "percent": 25.2}
  ],
  "nas": {
    "enabled": true,
    "quota_bytes": 10737418240,
    "used_bytes": 1825361100,
    "free_bytes": 8912057216,
    "files": 42,
    "dirs": 7
  }
}
```

`uptime` is in seconds; memory, swap, network totals, disk and NAS sizes are bytes. CPU model, cores, process count, swap, load and network totals are omitted when unavailable; load is supported on Unix-like hosts and `load_supported` reports that. Disks are the mounted local filesystems Tash reports on the peer. `nas` is present only when the NAS module is enabled: it contains usage when sharing is on, and `{"enabled":false,"quota_bytes":…,"used_bytes":0,"free_bytes":…}` without creating or scanning the NAS folder when sharing is off.

The agent collects the full snapshot in the background at startup and refreshes it every 10 seconds. A `/v1/stats` request waits briefly (up to 700 ms) for the first snapshot and otherwise falls back to a quick CPU/memory/uptime summary so a slow disk or network probe never blocks discovery; the next requests and the next 10-second refresh pick up the complete details. A stats request never exposes a peer's private files or NAS contents — only the usage counters above.

### `GET /v1/messages`

Returns an array of the most recent messages, oldest first:

```json
[
  {
    "id": "9f3a1c7b2d4e",
    "from": "atlas",
    "from_id": "a1b2c3d4e5f60718",
    "text": "Backup finished",
    "at": "2026-01-02T15:04:05Z"
  }
]
```

The agent keeps at most **100** messages in memory. The dashboard shows the newest **30**. Messages do not survive an agent restart.

### `POST /v1/msg`

Request body:

```json
{
  "from": "atlas",
  "from_id": "a1b2c3d4e5f60718",
  "text": "Backup finished"
}
```

- Body limit: **64 KiB**.
- `text` is required; control characters other than tab/newline are stripped, CRLF is normalized to LF, surrounding whitespace is trimmed, and the result is capped at **4000 runes**.
- `from` is capped at 64 runes; if empty, the receiver uses its own configured device name.
- Success: `201 Created` with the stored message, including its new `id` and UTC timestamp.

### `PUT /v1/files/{name}`

Streams the request body into the inbox directory:

- Maximum body: **4 GiB**; larger uploads get `413 Request Entity Too Large`.
- The file name is path-unescaped and sanitized with `platform.SafeName`; path separators cannot escape the inbox.
- The stored name is `<YYYYMMDD-HHMMSS>-<4 hex>-<safe name>`, for example `20260102-150405-9f3a-report.pdf`.
- The inbox is created with mode `0700`. The file is allocated and opened atomically with `O_CREATE|O_EXCL` and mode `0600`; if a generated name collides with a concurrent upload, Tash retries with a new random suffix (up to 16 attempts) instead of failing after a check-then-open race. The body is streamed into the already-open handle, so concurrent uploads can never overwrite each other.
- If copying the body fails (client disconnect, read idle timeout, I/O error) or exceeds 4 GiB, the partial inbox file is removed.
- Success: `201 Created` with `{"name":"20260102-150405-9f3a-report.pdf","bytes":12345}`.
- The client sends only regular files, uses an idle-bounded stream, and gives up after a 30-minute overall deadline.

Files are one-way drops. Tash does not notify the sender when the recipient opens them, and it does not delete them automatically.

## NAS endpoints

The NAS API exposes the shared storage folder — or, from another Tashnet device, any same-network peer's shared folder — with the same bearer authentication and the same request-body deadline rules as file drops. Paths are relative to the NAS root (`?path=folder/file`); an empty path is the root. Endpoints:

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/v1/nas/info` | Usage, quota, file and folder counts. |
| `GET` | `/v1/nas/list?path=DIR` | Entries and usage summary for a folder (default `/`). Hidden temporary uploads are omitted. |
| `GET` | `/v1/nas/file?path=FILE` | Download a regular file as `application/octet-stream`. |
| `PUT` | `/v1/nas/file?path=FILE` | Stream an upload to `FILE` (bounded by the configured NAS quota), replacing an existing regular file. |
| `DELETE` | `/v1/nas/file?path=PATH[&recursive=1]` | Delete a file, or an empty/non-empty folder when `recursive=1`. |
| `POST` | `/v1/nas/mkdir` | Create a folder; JSON body `{"path":"folder/sub"}`. |

Errors use the JSON error shape with statuses such as `400` (invalid path, symlink, not a directory, is a directory), `401` (unauthorized), `403` (NAS disabled on this device), `404` (not found), `409` (already exists / directory not empty) and `413` (quota exceeded). `DELETE` and `PUT` on `/v1/nas/file` are refused on the root.

Security and concurrency rules:

- Path validation (`nasCleanPath`) rejects NUL and control characters, `..`, backslash traversal, colon/drive-like components, components ending in a dot or space, and the reserved `.tash-upload-*` prefix used for staging/backup files so a client cannot hide files from listings or quota accounting. Symlinks (`os.ModeSymlink`) are refused anywhere in a path, both in the final component and in any parent folder. NAS state exists only while `nas.enabled` is true; otherwise list/upload/download/mkdir/delete return `403` (`info` still reports current usage and quota).
- A per-canonical-root lock serializes path validation, revalidation and filesystem operations for the TUI, CLI and agent HTTP handlers in this process. Validation is repeated under the lock at commit time, so a path or parent folder swapped for a symlink while an upload is staging is rejected.
- Uploads take a second per-root quota transaction lock. While staging, data is written to a hidden `.tash-upload-*` temporary file in the destination folder (mode `0600`) using at most the remaining quota plus the size of the file being replaced. At commit the destination and quota are rechecked under the lock, then the temp file is installed with an atomic rename. If the platform refuses a plain replace, the original is renamed to a hidden backup, the new file installed, and the original restored if that fails; the backup is removed only after a successful install. A failed replacement leaves the original intact and reports the backup path if even restoring failed. Concurrent uploads therefore cannot over-commit `quota_bytes`, and no upload can observe or count another's unfinished temp file.
- Usage scans (`info`, `list`, quota checks) walk the root and propagate any traversal or `Info` error as a failure; an incomplete scan is never presented as reliable accounting or treated as zero usage. Symlink entries encountered during a walk are skipped and not counted.
- Downloads reopen the file and verify the opened handle against the validated `Lstat` result (`os.SameFile`) before streaming, so a file swapped between validation and open cannot expose a symlink or non-regular file. Client downloads write to a hidden `.tash-download-*` temp file beside the destination and atomically replace it only after a complete copy, preserving an existing destination on failure.
- Caveat: these guarantees serialize Tash's own local and HTTP operations. Go's portable `os` API is path-based rather than `openat`/handle-relative on every target, so a separate process with write permission inside the NAS folder is outside the per-root lock. Keep the NAS folder owner-only (`0700`, the default).

The default allocation is **10 GiB**, clamped to **1 MiB–10 TiB**; adjust it in Settings, with `a` on the NAS page, or with `tash nas quota`. Client NAS transfers use a 30-minute overall deadline; agent-side NAS uploads are also subject to the 30-second per-read idle deadline described above.

On the NAS page, `p` (`nas_device`) cycles the browser between this device and any same-network peer that advertises a NAS module. Remote browsing uses the `/v1/nas/*` endpoints above: the UI lists, downloads, uploads, creates folders, deletes and previews files through the authenticated HTTP client, keeping separate navigation state for each device. A peer with sharing disabled reports `enabled:false` and its quota; the UI shows that disabled state instead of an empty folder, and quota/enable/disable actions (`a`, `e`) are blocked for remote targets because only that peer's own user can change them. Local backup, integrity and website actions apply to this device only, and remote uploads remain bounded by the peer's quota through the same quota transaction lock.

## Peer discovery

Discovery is intentionally simple and local:

1. Tash reads `tailscale status` and considers online devices other than itself.
2. For each device it picks the first non-loopback IPv4 address (falling back to IPv6 when needed).
3. It probes `GET /v1/hello` on the configured port, with up to **12** probes in flight.
4. For a peer whose advertised `network_id` matches yours, it also fetches the authenticated `GET /v1/stats` (timeout `3 × probe_timeout_ms`, clamped to **1.2–4 s**) and attaches the performance, per-mount storage and NAS summary to the peer. If stats fail or lack disks/NAS data, the peer is still listed and cached as a partial entry.
5. Results are cached for `network.discovery_ttl_seconds` (default **20 s**). Partial entries expire after **2 s** so the next discovery retries the full stats as soon as the peer's background collector is ready. Failures are cached for half the TTL so new agents appear quickly.
6. Peers are sorted: same network first, then lowest latency, then name.

A peer is on your network when its advertised `network_id` equals yours. Different-network peers are still listed (so you can see that something is running there) but are marked *different network* and cannot be messaged, use remote NAS or expose stats until the keys match. The discovery list uses the peer's advertised location from `/v1/hello`; performance, storage and NAS counters come only from the authenticated stats call. The cache holds at most 512 entries and evicts stale ones.

Discovery requires `tashnet.auto_discover` (default `true`). With it off, the Network page still shows local agent state and messages but does not scan for peers. `network.probe_timeout_ms` controls each probe (default 800 ms, range 200–5000).

## Dashboard

Open the Network page with `2` or `n` from the Deck.

| Key | Action |
| --- | --- |
| `↑` / `↓` or `j` / `k` | Select a tailnet device. |
| `Home` / `G` | Jump to the first/last device. |
| `Enter` | Device details, including Tashnet peer state, location, latency, performance, per-disk storage and NAS usage. |
| `p` | Ping the device with `tailscale ping`. |
| `l` | Ping a Tashnet peer and show its latency. |
| `x` | Run a command over Tashnet SSH (the peer must enable “Allow SSH from peers”). |
| `s` | Send a message to the selected Tashnet peer. |
| `f` | Send a file to the selected peer's inbox. |
| `a` | Start or stop the embedded agent. |
| `g` | Generate a new network key and restart the agent (confirmation first). |
| `k` | Show the key, network ID, port, device name and joining steps. |
| `c` | Open the Catalog. |

When Tailscale is connected, a valid key is configured and the Tashnet module is enabled, the TUI starts the embedded agent automatically once per session. It stops when you quit. Use `a` if you want it off (or on) for the current session. The agent also runs when you launch `tash net agent`, which is the right choice for a headless box.

## Command line

```sh
tash net status  [--json] [--config PATH]
tash net key     [--new] [--show] [--json] [--config PATH]
tash net ping    <host-or-ip> [--timeout SECONDS] [--config PATH]
tash net stats   <ip> [--port N] [--json] [--config PATH]
tash net message <ip> <text...> [--port N] [--from NAME] [--json] [--config PATH]
tash net file    <ip> <local-path> [--port N] [--json] [--config PATH]
tash net webcode [--config PATH]
tash net websync [--on | --off] [--dry-run] [--no-files] [--every 5m] [--site URL] [--config PATH]
tash net agent   [--ip ADDR] [--config PATH]
```

Aliases: `status`/`ls`, `key`/`keys`, `message`/`msg`/`send`, `file`/`sendfile`, `agent`/`serve`.

- **status** collects Tailscale state, checks for a local agent on `127.0.0.1` and the Tailscale IP, fetches recent messages when one answers, discovers peers, and prints key state, network ID, agent address, port, peers (name, address, trust, latency, version) and messages newest first. `--json` emits the full `tashnet.Status`.
- **key** prints the network ID and hides the key unless `--show`. `--new` generates and saves a key, prints it, and tells you to update every device. `--json` returns `key_set`, `network_id`, `config`, `generated`, and the key only with `--show` or `--new`.
- **ping** runs `tailscale ping` with the configured timeout (default 5 s).
- **stats** calls `/v1/stats` on a peer. The human-readable output prints uptime, CPU and memory; `--json` emits the full snapshot including identity, cores/model, processes, swap, load, network totals, disks and NAS usage.
- **message** posts to `/v1/msg`. Text is all remaining arguments; `--from` defaults to the configured device name.
- **file** uploads one regular file to the peer's inbox.
- **webcode** derives and prints your website login code from the Tashnet key. Log in with it on the Tash website, then **websync** uploads the dashboard summary to your account at `https://tashsite.pages.dev`; `--on` keeps it synced while Tash runs, `--off` stops auto-sync and `--dry-run` prints the payload without sending it.
- **agent** runs the agent in the foreground until Ctrl+C. It requires a key, resolves the Tailscale IPv4 unless `--ip` is given, and prints the listening address, network ID and device name.

Exit codes: `0` success, `1` runtime failure (including a missing/invalid key or an unreachable peer), `2` usage error.

## Joining a second device

1. Install Tailscale on both devices, sign in to the same tailnet, and confirm `tailscale status` shows both as online.
2. On the first device: `tash net key --new` (or `g` on Network). Copy the `tsk_…` key.
3. On the second device: open Settings → **Network key**, press `Enter`, and paste the key. Or set `tashnet.key` directly in its `config.json`.
4. Start Tash on both. Within a refresh or two they appear on each other's Network page, marked *same network*.
5. Test with `tash net stats <peer-tailscale-ip>` or send a message with `s`.

The port must match on both sides (`tashnet.port`, default 47821). If you change it, update every device and restart the agents.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| `no network key configured` | Run `tash net key --new` or paste a key in Settings. |
| `network key is malformed` | The key must be `tsk_` plus 43 base64url characters; re-copy it without spaces or line breaks. |
| Agent will not start: `Tailscale is not connected` | Bring Tailscale up (`tailscale up`) and wait for the daemon to report an IP. |
| `listen on …: address already in use` | Another agent (or `tash net agent`) is already using the port. Stop it or change `tashnet.port` on **all** devices. |
| Peer not discovered | Both devices online in Tailscale? Agent running on the peer? Same port? Tailscale ACLs allow TCP 47821? `tashnet.auto_discover` on? |
| Peer shows *different network* | The keys differ. Copy the same key to both devices. |
| `401 unauthorized` from stats/message/file | Same cause: the keys differ, or the peer rotated its key. |
| Messages disappear after restart | Messages are in memory only; this is expected. |
| File upload returns `413` | The inbox upload exceeds 4 GiB, or a NAS upload would exceed the peer's quota. |
| Upload stalls or times out | No body bytes arrived for the 30-second per-read idle deadline, or the client's 30-minute overall transfer deadline elapsed. Partial inbox/NAS temp files are removed; retry on a healthier link. |
| Agent reachable on `127.0.0.1` but not from peers | The agent is bound to loopback because no Tailscale IP was available. Reconnect Tailscale and restart the agent. |
| Tailscale is missing or was uninstalled | The dashboard keeps running: the Network page shows Tailscale as unavailable and Tashnet cannot start (it needs a Tailscale IP). Reinstall Tailscale and refresh. |
| Key changed but peers still fail | Restart the agent on every device so it derives the new token. The TUI's `g` does this automatically. |

## Threat model in one paragraph

Tashnet assumes the tailnet itself is trusted and that the network key is shared only among devices you control. Tailscale authenticates devices and encrypts traffic; the key adds a second, application-level gate so that merely being on the same tailnet is not enough to read stats or drop files. There is no protection against a compromised device that already holds the key, no per-user permissions, no message signing beyond the bearer token, and no encryption at rest for messages or received files. Treat the key like a password and the inbox like any other download folder.
