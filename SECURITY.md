# Security Policy

## Reporting a vulnerability

Please report security issues **privately**. Do not open a public issue containing exploit details, proof-of-concept code, keys or tokens.

- Prefer GitHub's private vulnerability reporting / security advisory for the repository if it is enabled.
- Otherwise email the maintainer at **nypryt@gmail.com** with a description, affected version, reproduction steps and impact.

Include the Tash version (`tash version --json`), operating system/architecture and whether the issue is in Tash itself or in an optional integration (Docker, Tailscale, Go tooling). Never send real Tashnet keys, tokens or personal data; use throwaway keys.

This is a small volunteer-run project, so responses are best-effort. Please allow time for a fix before public disclosure; we will credit reporters who want credit.

## Supported versions

Security fixes are made on the current release line (`1.2.x`). Older builds and locally modified forks are not supported.

## Tash's security model

Tash is a local single-user terminal application. It runs with the privileges of the user who launches it and is not designed as a multi-tenant service or sandbox. The architecture and protections below are the boundaries worth testing; they are also documented in `docs/tashnet.md`, `docs/plugins.md`, `docs/config.md` and `SECURITY.md` is the high-level summary.

### Tashnet transport and authentication

- Tashnet is HTTP carried over the Tailscale interface (WireGuard). Tash does not add TLS on top. The agent binds to the Tailscale IPv4 address (or an explicit `--ip`) on the configured port, not `0.0.0.0`; clients ignore HTTP proxies and do not follow redirects.
- The bearer token is derived deterministically: `AuthToken = hex(SHA-256("tashnet-auth-v1|" + key))`. Requests send `Authorization: Bearer <token>` and the agent compares it in constant time. The key itself is never sent over the wire.
- Network keys are `tsk_` plus 32 random bytes encoded as unpadded base64url (43 characters). They are stored only in `config.json` (`0600` where supported) and are redacted by `tash config show`, `tash doctor` and normal UI views; `--reveal`, `--show`, `--new` and the Network page's key view reveal them deliberately. Backups of `config.json` contain the key.
- `GET /healthz` and `GET /v1/hello` are intentionally unauthenticated and expose only public identity: app, version, device name, hostname, OS/arch, network ID, port and optional manual location. All stats, messages, files and NAS endpoints require the bearer token.
- Any device holding the same network key is fully trusted: there is no per-device authorization or signing beyond the shared bearer token. There is no encryption at rest for messages or received files; messages are in memory only. Treat the tailnet and the key as part of your trust boundary, and use Tailscale ACLs to limit who can reach the agent port.

### Agent request handling

- The HTTP server sets a 5-second header read timeout and a 90-second idle timeout.
- Body-consuming endpoints (`POST /v1/msg`, `PUT /v1/files/{name}`, `PUT /v1/nas/file`, `POST /v1/nas/mkdir`) use a 30-second per-read idle deadline refreshed before every body read. Stalled uploads are aborted; slow uploads that keep making progress may continue up to the client's 30-minute overall transfer deadline. Partial inbox/NAS temporary files are removed on failure.
- Body limits: 64 KiB for JSON message and mkdir requests, 4 GiB for inbox file drops; NAS uploads are bounded by the configured NAS quota (max 10 TiB) and the 30-minute client deadline.
- Inbox drops sanitize the supplied name with `platform.SafeName`, allocate names atomically with `O_CREATE|O_EXCL` and mode `0600` (retrying collisions up to 16 times), and create the inbox directory with mode `0700`. Concurrent uploads cannot overwrite one another.
- Error responses use JSON and include `Cache-Control: no-store` and `X-Content-Type-Options: nosniff`.

### NAS path containment and concurrency

- Client paths are parsed and validated (`nasCleanPath`): NUL/control characters, `..` traversal, backslash traversal, colon/drive-like components and components ending in `.` or space are rejected so the tree stays portable across operating systems.
- Symbolic links are refused anywhere in a NAS path (`os.ModeSymlink` on the final component or any parent). Directory listings skip symlinks and special files. Directory creation and traversal re-check each component for symlinks.
- Tash serializes validation and filesystem operations with a per-canonical-root mutex shared by the TUI, CLI and agent HTTP handlers in the process. Uploads stage data in hidden `.tash-upload-*` temp files (mode `0600`), then revalidate the destination and recheck quota under the lock before committing with atomic rename. If a platform refuses a plain replace, the original is moved to a hidden backup, the new file installed, and the backup restored if install fails; the backup is only removed after success.
- Concurrent uploads are serialized through a per-root quota transaction lock (`uploadMu`). Quota accounting includes replacing an existing file's size, so concurrent uploads cannot over-commit `quota_bytes`.
- Usage scans walk the tree and propagate errors. An incomplete scan is reported as an error and never treated as reliable usage or as zero usage for quota decisions.
- Downloads verify the opened handle against the previously inspected `Lstat` (`os.SameFile`, regular file) before streaming. Local download destinations are written to hidden `.tash-download-*` temp files and atomically replace the destination only after a complete copy, preserving any existing destination on failure.
- **Caveat:** the per-root lock covers operations performed by Tash processes. Go's portable `os` package is path-based rather than `openat`/handle-relative on every target, so another local process with write permission inside the NAS folder is outside that lock. The NAS folder defaults to owner-only permissions (`0700`); keep it that way and do not let untrusted local users write to it.

### Plugins

- Plugins are ordinary programs and are **never sandboxed**. They run with the full privileges of your user. They can read `config.json` (including `tashnet.key`), your files and your network. The timeout, output caps and process-tree termination are reliability controls, not isolation.
- Entry resolution (`resolveEntry`) resolves the plugin folder and entry with `filepath.EvalSymlinks`, verifies that the resolved entry remains inside the resolved plugin folder, and requires a regular file. Symlinks escaping the plugin folder are rejected and mark the plugin broken. Symlinks inside the plugin folder are allowed only when the resolved target stays inside.
- By default (`plugins.inherit_env: false`) child processes start from a small allowlisted base environment (`PATH`, home/user/shell/temp/locale and Windows system variables) plus `TASH_*` and manifest `env` values. This limits accidental leakage of host environment variables (tokens, credentials, CI secrets) but does not restrict what a malicious plugin can read from disk or the network. Setting `plugins.inherit_env: true` passes the complete host environment and should be reserved for trusted plugins.
- On timeout or cancellation Tash kills the child and its process tree where supported (process group on Unix; `taskkill /PID <pid> /T /F` with direct kill fallback on Windows). A plugin can still detach processes or open network connections; do not treat termination as containment.
- Only install plugins you trust, review scripts before enabling them, and keep plugin directories owned by your user. `plugin_config` is passed to the plugin on stdin and is not redacted.

### Configuration and build/release integrity

- **Privacy mode is display-only redaction.** When enabled, Tash builds a lexicon from the current snapshot, configuration and plugins and masks matching literals and patterns (emails, hostnames, locations, IP addresses, paths, network names, file names, plugin details) with `#` in the final rendered frame, preserving ANSI styling and column widths. It does not remove or encrypt data in `config.json`, backups, plugin input, logs or files on disk, and the plugin `plugin_config` passed on stdin is not redacted.
- Custom themes are validated (slug name, `#RRGGBB` colors, known palette slots only) and written atomically with owner-only permissions to the `themes/` folder under the config root. Corrupt, invalid or oversized names are ignored; unknown themes fall back to `aurora`.
- `config.json` is written atomically (temporary file, fsync, rename) with owner-only permissions where the OS supports it (Windows permission bits are best-effort). The config root is created `0700`. Invalid JSON causes Tash to exit with the file path and parse error rather than overwrite the file.
- The key is only validated when a Tashnet feature needs it; a malformed key is reported, not silently replaced. If the key leaks, generate a new one (`tash net key --new` or `g` on Network) and update every trusted device; restart agents so they derive the new token.
- All release targets build with `CGO_ENABLED=0`, `-trimpath`, and stamped version metadata from the authoritative `VERSION` file. Native installers embed the target binary, `README.md`, `LICENSE.md`, `NOTICE` and `TERMS.md`, require accepting the Terms before changing files or environment, verify the installed binary's version, and record acceptance with `tash terms --accept` verified via `tash terms --json`.
- `scripts/validate-release` checks all 27 expected artifacts for all nine targets, `SHA256SUMS` completeness/format/hashes, executable headers, Go build metadata (`GOOS`, `GOARCH`, `CGO_ENABLED=0`, `GOARM=7`), embedded version, installer payloads/docs, portable archive entries/modes/launchers and host-native `--version`. CI runs tests, vet, race tests and a full cross-build plus release validation.
- The build scripts do not code-sign artifacts or publish them; if you distribute binaries, sign them with your platform tooling and publish the validated `SHA256SUMS`. Users should verify checksums before running downloaded artifacts.
- Optional tools (Tailscale, Go) are installed on a best-effort basis by the installers using platform package managers or official download endpoints (Windows Go archives are verified against the SHA-256 from `go.dev/dl` metadata). Optional tool install failures print a warning and do not fail the Tash installation.

### What is out of scope

- Vulnerabilities in Tailscale, Docker, the Go toolchain, the terminal emulator, third-party packages or the official installers used for optional tools should be reported upstream.
- Attacks that require an attacker to already have your user privileges, write access to your `TASH_HOME`/config/NAS/plugin folders, or your Tashnet key are outside Tash's threat model (except where a documented check should still have prevented a path escape or overwrite).
- Physical access, compromised operating system or malware running as your user.

## Hardening recommendations

- Keep `config.json` and its directory private; remember config backups contain the Tashnet key.
- Use long random Tashnet keys (`tash net key --new`), rotate them if a device is lost, and use Tailscale ACLs to limit access to port `47821` (or your configured port).
- Leave `plugins.inherit_env` at `false` unless a trusted plugin truly needs host environment variables.
- Install only plugins you have reviewed, and keep the plugins folder owner-only.
- Leave NAS sharing disabled when you do not need it, keep the NAS folder owner-only, set a quota you can afford and verify peer devices before sharing the network key.
- Run the dashboard as your normal user, not as root/Administrator, unless you specifically need privileged catalog system installs.
