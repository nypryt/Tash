# Tashnet

Tashnet is Tash's encrypted device-to-device layer. It lets Tash instances that share one **network key** find each other over Tailscale and exchange status, short messages and file drops through a small authenticated agent. There is no Tash server, no account and no relay operated by this project: traffic goes directly between your devices, inside Tailscale's WireGuard tunnels.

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
- Everything else — stats, messages and files — requires the derived bearer token.
- The network key is a bearer secret. Anyone who obtains it can join the network and read or send data. Share it only over a trusted channel (a password manager, a direct message you trust, or in person), rotate it if it leaks, and never commit it to a repository.
- Tashnet is not a general-purpose VPN or file sync tool. It does not persist messages, scan files, deduplicate uploads, or provide per-device authorization beyond the shared key.

## Agent endpoints

The agent is an `http.Server` with a 5-second header timeout and a 90-second idle timeout.

| Method | Path | Auth | Purpose |
| --- | --- | --- | --- |
| `GET` | `/healthz` | no | Liveness probe. Returns `200` with the text `ok`. |
| `GET` | `/v1/hello` | no | Public identity and protocol handshake. |
| `GET` | `/v1/stats` | yes | CPU, memory and uptime for the peer. |
| `GET` | `/v1/messages` | yes | The peer's recent message feed. |
| `POST` | `/v1/msg` | yes | Deliver a short message to the peer. |
| `PUT` | `/v1/files/{name}` | yes | Upload a file into the peer's inbox. |

Errors are JSON: `{"error":"unauthorized"}` with an appropriate status. Wrong methods return `405` and an `Allow` header. Unknown paths return `404`. Responses use `Cache-Control: no-store` and `X-Content-Type-Options: nosniff`.

### `GET /v1/hello`

```json
{
  "protocol": 1,
  "app": "tash",
  "version": "0.1.0",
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

`location` is omitted unless a manual location in `config.json` matches the hostname or device name. A peer accepts a hello only when `app` is `tash` and `protocol` is `1`; anything else is “not a Tash agent” or “unsupported Tashnet protocol”.

### `GET /v1/stats`

Returns the hello fields plus:

```json
{
  "uptime": 93784,
  "cpu_percent": 7.4,
  "mem_percent": 41.2,
  "mem_used": 6612348928,
  "mem_total": 17179869184
}
```

`uptime` is in seconds. Memory values are bytes.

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
- Files are created with `O_EXCL` and mode `0600`; the inbox is created with `0700`.
- Success: `201 Created` with `{"name":"20260102-150405-9f3a-report.pdf","bytes":12345}`.
- The client sends only regular files and gives up after 30 minutes.

Files are one-way drops. Tash does not notify the sender when the recipient opens them, and it does not delete them automatically.

## Peer discovery

Discovery is intentionally simple and local:

1. Tash reads `tailscale status` and considers online devices other than itself.
2. For each device it picks the first non-loopback IPv4 address (falling back to IPv6 when needed).
3. It probes `GET /v1/hello` on the configured port, with up to **12** probes in flight.
4. Results are cached for `network.discovery_ttl_seconds` (default **20 s**). Failures are cached for half the TTL so new agents appear quickly.
5. Peers are sorted: same network first, then lowest latency, then name.

A peer is on your network when its advertised `network_id` equals yours. Different-network peers are still listed (so you can see that something is running there) but are marked *different network* and cannot be messaged or used for stats until the keys match. The cache holds at most 512 entries and evicts stale ones.

Discovery requires `tashnet.auto_discover` (default `true`). With it off, the Network page still shows local agent state and messages but does not scan for peers. `network.probe_timeout_ms` controls each probe (default 800 ms, range 200–5000).

## Dashboard

Open the Network page with `2` or `n` from the Deck.

| Key | Action |
| --- | --- |
| `↑` / `↓` or `j` / `k` | Select a tailnet device. |
| `Home` / `G` | Jump to the first/last device. |
| `Enter` | Device details, including Tashnet peer state and location. |
| `p` | Ping the device with `tailscale ping`. |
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
tash net agent   [--ip ADDR] [--config PATH]
```

Aliases: `status`/`ls`, `key`/`keys`, `message`/`msg`/`send`, `file`/`sendfile`, `agent`/`serve`.

- **status** collects Tailscale state, checks for a local agent on `127.0.0.1` and the Tailscale IP, fetches recent messages when one answers, discovers peers, and prints key state, network ID, agent address, port, peers (name, address, trust, latency, version) and messages newest first. `--json` emits the full `tashnet.Status`.
- **key** prints the network ID and hides the key unless `--show`. `--new` generates and saves a key, prints it, and tells you to update every device. `--json` returns `key_set`, `network_id`, `config`, `generated`, and the key only with `--show` or `--new`.
- **ping** runs `tailscale ping` with the configured timeout (default 5 s).
- **stats** calls `/v1/stats` on a peer and prints or emits CPU, memory and uptime.
- **message** posts to `/v1/msg`. Text is all remaining arguments; `--from` defaults to the configured device name.
- **file** uploads one regular file to the peer's inbox.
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
| File upload returns `413` | The file exceeds 4 GiB. |
| Agent reachable on `127.0.0.1` but not from peers | The agent is bound to loopback because no Tailscale IP was available. Reconnect Tailscale and restart the agent. |
| Key changed but peers still fail | Restart the agent on every device so it derives the new token. The TUI's `g` does this automatically. |

## Threat model in one paragraph

Tashnet assumes the tailnet itself is trusted and that the network key is shared only among devices you control. Tailscale authenticates devices and encrypts traffic; the key adds a second, application-level gate so that merely being on the same tailnet is not enough to read stats or drop files. There is no protection against a compromised device that already holds the key, no per-user permissions, no message signing beyond the bearer token, and no encryption at rest for messages or received files. Treat the key like a password and the inbox like any other download folder.
