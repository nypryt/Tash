# Contributing to Tash

Thanks for helping improve Tash. This guide covers the development workflow, the project's platform constraints, what tests we expect and how releases are validated.

## Requirements

- **Go 1.21 or newer** (the version declared in `go.mod`; pure Go, no cgo for production builds).
- Git.
- Optional for manual verification: Docker (with Compose v2) and Tailscale. The automated test suite uses seams and fake clients/servers, so Docker and Tailscale are not required to run `go test ./...`.
- Windows builds use PowerShell 5.1+ or `pwsh`; Unix builds use `bash` and GNU/POSIX utilities.

## Getting started

```sh
git clone https://github.com/nypryt/Tash.git
cd Tash

go test ./... -count=1
go vet ./...
go run ./cmd/tash --demo                       # interactive dashboard with simulated data
go run ./cmd/tash render --demo --page deck     # render one frame without a TTY
go run ./cmd/tash render --demo --page map --width 120 --height 36
```

The first interactive run creates a default `config.json` and asks you to accept the Terms & Conditions. Use `go run ./cmd/tash terms --accept` for CLI-only development, or set `TASH_HOME` to a scratch directory so you do not touch your real config.

To build and validate a full release locally:

```sh
# bash / Git Bash
bash scripts/build.sh all
go run ./scripts/validate-release -dist dist

# Windows PowerShell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\build.ps1 -Target all
go run ./scripts/validate-release -dist dist
```

`dist/` is gitignored; never commit build outputs.

## Project conventions

Please keep changes consistent with the existing code and these invariants:

- **Pure Go, no cgo.** All nine release targets build with `CGO_ENABLED=0`; do not add dependencies that require cgo. Use `-trimpath`.
- **Embedded assets only.** The app catalog (42 apps and Compose templates), Terms text, icons and map outlines are compiled into the binary. Do not fetch catalog data from the network.
- **Cross-platform first.** Code must compile for Windows (`amd64`, `arm64`, `386`), Linux (`amd64`, `arm64`, `armv7`), macOS (`amd64`, `arm64`) and FreeBSD (`amd64`). Put OS-specific code behind build tags in separate files (see `internal/execx/proc_unix.go`, `proc_windows.go` and `scripts/installer/env_*.go`).
- **Config writes are atomic** (temp file + fsync/close + rename) and owner-only where the OS supports it (`0700` directories, `0600` files). Validation and clamping belong in `internal/config` and must be covered by tests; schema changes need a migration and documentation update.
- **Protect secrets.** Never log, print or display the Tashnet key by default. Redaction rules for `tash config show`, `tash doctor`, JSON output and UI views must be preserved. Config backups contain the key.
- **Tashnet deadlines and bounds.** Keep request body sizes, timeouts and output caps bounded. The agent refreshes the per-read idle deadline on every body read so slow progressing uploads succeed while stalled uploads are aborted and partial files removed. Do not replace this with a fixed whole-body timeout that breaks legitimate large transfers.
- **NAS safety.** Path validation and filesystem operations must stay serialized per canonical NAS root, with validation repeated under the lock at commit time. Uploads stage outside the lock to hidden `.tash-upload-*` files and commit atomically; replacement failure must never delete the last good copy. Quota checks must be transactional across concurrent uploads. Usage scans must propagate errors and fail closed. Refuse traversal, symlinks and non-regular files.
- **Plugins are unsandboxed.** Never describe or implement them as a sandbox. Entry resolution must resolve symlinks (`filepath.EvalSymlinks`), verify containment inside the resolved plugin directory and require a regular file. The default plugin environment is restricted (`plugins.inherit_env: false`); `inherit_env: true` inherits the host environment. Plugins run with the user's privileges.
- **Bounded command execution.** Use `internal/execx` for commands with timeouts/output caps. Cancellation must terminate the child and its process tree (process group on Unix, `taskkill /T /F` fallback on Windows), but do not claim process-tree isolation. Process-tree termination is cleanup, not a sandbox.
- **UI frames never wrap.** Every rendered line must stay within the terminal width and leave the final column untouched; keep the render matrix tests passing across wide, narrow, tiny (down to 1×1), ASCII, compact and borderless modes. Page numbers and digit keys stay contiguous when modules are hidden.
- **Offline map correctness.** The projection preserves the world's aspect ratio and letterboxes the view with ocean margins; zoom 1 must show the whole 360°×180° world. Add projection/view tests for map changes.
- **Collectors tolerate missing tools.** Docker, Tailscale and Tashnet are optional. A missing binary, malformed output, timeout, permission error or a tool disappearing at runtime must not crash the dashboard; failed subsystems report unavailable states and the rest of Tash keeps working.

## Tests

Every bug fix should include a regression test, and new behavior should have tests covering success and failure paths.

```sh
go test ./... -count=1
go vet ./...
go test -race ./...          # needs CGO_ENABLED=1 and a C compiler; CI runs this on Linux
go test ./internal/tashnet -run TestName -v
```

Notes:

- Tests use local `httptest` servers, temp directories and injected function seams/variables rather than real Docker, Tailscale or network access. If you add a seam for tests, keep it unexported and restore globals with `t.Cleanup`.
- Timeout/concurrency tests should use short, generous margins and avoid depending on wall-clock speed. Do not leave goroutines, listeners or temp files behind.
- Keep tests platform-aware: skip only when a facility genuinely cannot exist on the host (for example symlink creation without privileges on Windows), and keep the rest running.
- CI (`.github/workflows/ci.yml`) runs `go test ./...` and `go vet ./...` on Ubuntu, Windows and macOS, `go test -race ./...` on Ubuntu, and a full cross-build plus `scripts/validate-release` on Ubuntu.

## Changing configuration, plugins or docs

- Update `docs/config.md` when adding or changing a config field, default, clamp, migration or environment variable. Document the field in the default JSON and the field reference.
- Update `docs/plugins.md` for manifest fields, environment behavior or security notes.
- Update `docs/tashnet.md` for protocol, endpoint, timeout or NAS behavior changes.
- Keep `README.md` accurate for user-facing flags, artifact names, install/uninstall steps and build commands. There should be no merge-conflict markers or references to retired script installers.
- `TERMS.md` and `internal/legal/terms.go` are embedded legal text; do not edit them as part of a code change unless the release explicitly requires a Terms version change (which needs a version bump and test updates).

## Versioning and release checklist

Version policy: bump the patch component by **+0.0.1** for small improvements/fixes and the minor component by **+0.1** for larger batches. The authoritative version is the root `VERSION` file; `internal/version.Version` must match it (enforced by `go test ./internal/version`). `Makefile`, `scripts/build.ps1`, `scripts/build.sh`, `scripts/portable` and `scripts/validate-release` all consume `VERSION`.

Before opening a release PR or tagging a release:

1. Update `VERSION` (for example `1.2.2`) and `internal/version/version.go` (`Version`), keeping them identical.
2. Add a `CHANGELOG.md` entry describing user-visible changes and fixes.
3. Run `go test ./... -count=1`, `go vet ./...`, and `go test -race ./...` (or rely on CI).
4. Build all nine targets:
   - `bash scripts/build.sh all`, or
   - `powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\build.ps1 -Target all`.
5. Validate the complete output: `go run ./scripts/validate-release -dist dist`. It checks all 27 expected artifacts, `SHA256SUMS`, executable headers, Go build metadata (`GOOS`, `GOARCH`, `CGO_ENABLED=0`, `GOARM=7`), embedded version, installer payloads/docs, portable archive contents/modes/launchers and host-native `--version` output.
6. Smoke-test on a host matching a target if possible: run `dist/tash --version` and the host installer with `--version` (running the installer with `--accept-terms --dir ... --home ... --no-tools --no-path` in a scratch location also verifies install without touching your profile). On Windows, run the setup `.exe` with the same flags.
7. Ensure `dist/` is not staged and no version literal was left stale elsewhere.
8. Commit with a clear message. Maintainers create the release tag and upload the validated `dist/` artifacts; do not push or force-push shared branches without coordination.

## Commit guidelines

- Keep commits focused and explain the why in the body when it is not obvious.
- Use a concise imperative subject line, for example `Fix NAS quota race under concurrent uploads`.
- Include tests and documentation updates in the same commit as the behavior change where practical.
- Do not commit secrets, `config.json` files, generated `dist/` outputs or editor-specific files.

## License and Terms

Tash is distributed under the license in `LICENSE.md` and is subject to the embedded Terms & Conditions in `TERMS.md`. By contributing, you agree that your contributions may be distributed as part of Tash under those terms. See `SECURITY.md` for how to report vulnerabilities privately.
