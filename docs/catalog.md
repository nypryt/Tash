# App Catalog

Tash ships with an embedded catalog of **42** self-hosted apps: **40 Docker Compose stacks** and **2 native system apps**. The catalog, its metadata and every Compose template are compiled into the binary. Tash never fetches a catalog from the network, so browsing and installing work offline (images still need to be pulled by Docker, and native plans use your package manager).

The **Catalog** page lists the apps with search, category filters, details and Compose previews. Docker apps install as ordinary Compose projects you could manage by hand afterwards; system apps run a per-OS plan in your terminal.

Plugins can add their own custom apps with the manifest's `catalog_apps` field (see [plugins.md](plugins.md#plugin-extensions)). Plugin apps are merged into the live Catalog after the 42 built-ins: built-in apps win on ID collisions, invalid entries are skipped, and a plugin app with no `detect` list falls back to detecting its own ID on `PATH`. Disabled or broken plugins contribute no apps.

## Apps

Categories appear in this order in the Catalog page and in `tash catalog categories`.

| Category | Count | Apps |
| --- | --- | --- |
| Essentials | 2 | Tailscale, Docker |
| Dev | 4 | Portainer, Gitea, code-server, Dockge |
| Network | 4 | Pi-hole, AdGuard Home, Nginx Proxy Manager, SearXNG |
| Files | 4 | Syncthing, Nextcloud, File Browser, Paperless-ngx |
| Media | 5 | Jellyfin, Navidrome, Immich, Jellyseerr, PhotoPrism |
| Monitoring | 6 | Uptime Kuma, Grafana, Prometheus, Netdata, Dozzle, Umami |
| Home | 3 | Home Assistant, Mealie, HomeBox |
| Security | 1 | Vaultwarden |
| Productivity | 4 | IT Tools, Excalidraw, Stirling PDF, Docmost |
| AI | 2 | Ollama, Open WebUI |
| Backup | 2 | Duplicati, Watchtower |
| Games | 1 | Minecraft Server |
| Finance | 1 | Actual Budget |
| Automation | 3 | Node-RED, ntfy, changedetection.io |

### Full list

Host ports are the values Tash writes into the generated Compose file. Web UI links work once the app is installed and running.

| ID | App | Category | Kind | Host ports | Web UI / API |
| --- | --- | --- | --- | --- | --- |
| `tailscale` | Tailscale | Essentials | system | — | — |
| `docker` | Docker | Essentials | system | — | — |
| `pi-hole` | Pi-hole | Network | docker | 8089 (web), 8053 TCP+UDP (dns) | http://localhost:8089/admin |
| `adguardhome` | AdGuard Home | Network | docker | 3000 (web), 8054 TCP+UDP (dns) | http://localhost:3000 |
| `nginx-proxy-manager` | Nginx Proxy Manager | Network | docker | 81 (admin), 80 (http), 443 (https) | http://localhost:81 |
| `syncthing` | Syncthing | Files | docker | 8384 (web), 22000 TCP+UDP (sync) | http://localhost:8384 |
| `nextcloud` | Nextcloud | Files | docker | 8080 (web) | http://localhost:8080 |
| `filebrowser` | File Browser | Files | docker | 8086 (web) | http://localhost:8086 |
| `jellyfin` | Jellyfin | Media | docker | 8096 (web) | http://localhost:8096 |
| `navidrome` | Navidrome | Media | docker | 4533 (web) | http://localhost:4533 |
| `immich` | Immich | Media | docker | 2283 (web) | http://localhost:2283 |
| `uptime-kuma` | Uptime Kuma | Monitoring | docker | 3001 (web) | http://localhost:3001 |
| `grafana` | Grafana | Monitoring | docker | 3002 (web) | http://localhost:3002 |
| `prometheus` | Prometheus | Monitoring | docker | 9090 (web) | http://localhost:9090 |
| `netdata` | Netdata | Monitoring | docker | 19999 (web) | http://localhost:19999 |
| `dozzle` | Dozzle | Monitoring | docker | 8082 (web) | http://localhost:8082 |
| `home-assistant` | Home Assistant | Home | docker | 8123 (web) | http://localhost:8123 |
| `mealie` | Mealie | Home | docker | 9001 (web) | http://localhost:9001 |
| `vaultwarden` | Vaultwarden | Security | docker | 8081 (web) | http://localhost:8081 |
| `portainer` | Portainer | Dev | docker | 9443 (web), 8000 (edge) | https://localhost:9443 |
| `gitea` | Gitea | Dev | docker | 3003 (web), 2222 (ssh) | http://localhost:3003 |
| `code-server` | code-server | Dev | docker | 8443 (web) | http://localhost:8443 |
| `dockge` | Dockge | Dev | docker | 5001 (web) | http://localhost:5001 |
| `it-tools` | IT Tools | Productivity | docker | 8083 (web) | http://localhost:8083 |
| `excalidraw` | Excalidraw | Productivity | docker | 8084 (web) | http://localhost:8084 |
| `ollama` | Ollama | AI | docker | 11434 (api) | — (API only) |
| `open-webui` | Open WebUI | AI | docker | 3004 (web) | http://localhost:3004 |
| `duplicati` | Duplicati | Backup | docker | 8200 (web) | http://localhost:8200 |
| `watchtower` | Watchtower | Backup | docker | — | — |
| `minecraft` | Minecraft Server | Games | docker | 25565 (game) | — |
| `jellyseerr` | Jellyseerr | Media | docker | 5055 (web) | http://localhost:5055 |
| `photoprism` | PhotoPrism | Media | docker | 2342 (web) | http://localhost:2342 |
| `paperless-ngx` | Paperless-ngx | Files | docker | 8000 (web) | http://localhost:8000 |
| `stirling-pdf` | Stirling PDF | Productivity | docker | 8090 (web) | http://localhost:8090 |
| `actualbudget` | Actual Budget | Finance | docker | 5006 (web) | http://localhost:5006 |
| `homebox` | HomeBox | Home | docker | 7745 (web) | http://localhost:7745 |
| `node-red` | Node-RED | Automation | docker | 1880 (web) | http://localhost:1880 |
| `ntfy` | ntfy | Automation | docker | 2586 (web) | http://localhost:2586 |
| `searxng` | SearXNG | Network | docker | 8888 (web) | http://localhost:8888 |
| `changedetection` | changedetection.io | Automation | docker | 5000 (web) | http://localhost:5000 |
| `umami` | Umami | Monitoring | docker | 3005 (web) | http://localhost:3005 |
| `docmost` | Docmost | Productivity | docker | 3006 (web) | http://localhost:3006 |

Popular picks (`tailscale`, `docker`, `portainer`, `pi-hole`, `syncthing`, `jellyfin`, `immich`, `uptime-kuma`, `home-assistant`, `ollama`) sort first in search results. Each app also carries notes shown in the details view — default logins to change, where data lives, DNS port choices, and OS quirks. For example, Pi-hole uses host port 8053 for DNS so it does not collide with a local resolver, and the Immich/Nextcloud stacks include their databases.

## What a Docker install creates

For a Docker app with id `<id>`:

| Thing | Location / value |
| --- | --- |
| Compose file | `<config-root>/stacks/<id>/compose.yaml` (mode `0600`) |
| Data folder | `<config-root>/data/<id>/` (bind mounts come from here) |
| Compose project | `tash-<id>` |
| Containers | `tash-<id>` (or `tash-<id>-…` for multi-service stacks) |
| Labels | `tash.managed=true`, `tash.app=<id>` |

Installing runs:

```sh
docker compose -p tash-<id> -f <config-root>/stacks/<id>/compose.yaml up -d --remove-orphans
```

with a 20-minute timeout (25 minutes for the CLI command overall). Uninstalling runs `docker compose … down --remove-orphans` and keeps `data/<id>` unless you purge. The TUI's uninstall never deletes data; the CLI accepts `--purge` to also remove `data/<id>` and `stacks/<id>`.

Before installing, Tash checks that:

- Docker is installed, the daemon is running, and Docker Compose v2 is available (`docker compose` or the standalone `docker-compose`).
- Every declared host port can be bound on `127.0.0.1` for its protocol (TCP unless declared UDP). A busy port aborts the install with the conflicting label and port.
- The app is not already installed (for Docker apps: a container with project `tash-<id>` or a stack named `tash-<id>` exists).

The details view and `tash catalog compose <id>` show the rendered file before you install. In the TUI, press `o` to open the app's web UI when it is installed and running, otherwise its homepage.

## Compose templates and tokens

Each Docker app has a template at `internal/catalog/compose/<id>.yaml`. Templates are plain Compose YAML with `{{token}}` placeholders:

| Token | Replaced with |
| --- | --- |
| `{{data}}` | Absolute path to `<config-root>/data/<id>`, using forward slashes. |
| `{{tz}}` | `TZ` from the environment if set; otherwise the local timezone name; `UTC` if unknown. |
| `{{puid}}` | `1000` on Windows; `os.Getuid()` on Unix. |
| `{{pgid}}` | `1000` on Windows; `os.Getgid()` on Unix. |
| `{{name}}` | The app's display name. |
| `{{app}}` | The app's ID. |
| `{{<port-key>}}` | The port number declared in the app's `ports` list (for example `{{web}}`). |

Example (`compose/jellyfin.yaml`):

```yaml
name: tash-jellyfin
services:
  jellyfin:
    image: jellyfin/jellyfin:latest
    container_name: tash-jellyfin
    restart: unless-stopped
    labels:
      - "tash.managed=true"
      - "tash.app=jellyfin"
    ports:
      - "{{web}}:8096"
    environment:
      - "PUID={{puid}}"
      - "PGID={{pgid}}"
      - "TZ={{tz}}"
    volumes:
      - "{{data}}/config:/config"
      - "{{data}}/cache:/cache"
      - "{{data}}/media:/media"
```

Rendering is a literal replacement of known tokens. If anything matching `{{…}}` remains afterwards, the install fails with `unresolved template tokens`, so a typo cannot reach Docker.

## System apps

`tailscale` and `docker` are native packages. They have no Compose file; instead `catalog.json` holds a detection list and per-OS install/uninstall plans:

```json
"detect": ["docker", "docker.exe", "C:/Program Files/Docker/Docker/resources/bin/docker.exe", "/usr/local/bin/docker", "/opt/homebrew/bin/docker"],
"install": {
  "windows": ["winget install --id Docker.DockerDesktop -e --accept-source-agreements --accept-package-agreements"],
  "darwin": ["brew install --cask docker", "open -a Docker"],
  "linux": ["curl -fsSL https://get.docker.com | sudo sh", "sudo systemctl enable --now docker", "sudo usermod -aG docker $USER"]
},
"uninstall": {
  "windows": ["winget uninstall --id Docker.DockerDesktop -e"],
  "darwin": ["brew uninstall --cask docker"],
  "linux": ["sudo apt-get remove -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin", "sudo apt-get autoremove -y"]
}
```

- **Detection**: installed when any `detect` entry is found on `PATH` or as an absolute path.
- **Plan selection**: the `install`/`uninstall` array for `runtime.GOOS`; `freebsd` falls back to `linux`. If there is no plan, Tash says so and points at the homepage.
- **TUI**: writes the commands to a temporary script in the cache folder and runs it in the foreground (PowerShell on Windows with `$ErrorActionPreference = 'Stop'` and exit-code checks, `cmd.exe` if no PowerShell exists, `/bin/sh` with `set -e` elsewhere), then deletes the script. `TASH_PWSH` overrides the PowerShell executable. The script stops at the first failing command.
- **CLI**: runs each command in your terminal with the OS shell (`PowerShell -Command` or `cmd.exe /c` on Windows, `/bin/sh -c` on Unix), so `sudo` and UAC prompts work. On Windows, set `TASH_PWSH` to choose the PowerShell executable.
- System apps are never removed by `--purge`; `--purge` only applies to Docker data.

## Catalog page

Open with `4` or from the Deck (`c`).

| Key | Action |
| --- | --- |
| `/` | Search by name, tagline, tag, description or ID. Leave empty to clear. |
| `Esc` | Clear an active search. |
| `c` / `]` / `→` / `l` | Next category. |
| `C` / `[` / `←` / `h` | Previous category. |
| `↑` / `↓` or `j` / `k` | Select an app. |
| `Home` / `G`, `PgUp` / `PgDn` | Jump or page through the list. |
| `Enter` | Details: description, state, ports, notes, Compose preview or install plan. |
| `i` | Install the selected app. |
| `u` | Uninstall the selected app (asks first). |
| `o` | Open web UI when running, otherwise the homepage. |

On wide terminals the list sits beside a details panel. A small spinner marks an app while it installs or uninstalls, and the result (with captured Compose output for Docker apps) appears in a detail overlay. Search and category filters combine. In demo mode installs and uninstalls are simulated.

## Command line

```sh
tash catalog list      [--category CAT] [--search TEXT] [--kind docker|system] [--json] [--config PATH]
tash catalog categories [--json]
tash catalog show      <id> [--compose] [--json] [--config PATH]
tash catalog compose   <id> [--config PATH]
tash catalog install   <id> [--yes] [--dry-run] [--config PATH]
tash catalog uninstall <id> [--yes] [--purge] [--dry-run] [--config PATH]
```

Aliases: `list`/`ls`/`search`, `categories`/`cats`, `show`/`info`, `install`/`add`, `uninstall`/`remove`/`rm`.

- **list** prints a table filtered by category, substring search and kind; `--json` emits the app array.
- **categories** prints each category and its app count; `--json` emits objects with `name` and `count`.
- **show** prints the app's details, resolved web UI, ports, notes and OS plans; `--compose` appends the rendered Compose file. `--json` returns an object with `app`, `ports`, `plans` and, for Docker apps, `compose_rendered`.
- **compose** prints only the rendered Compose file for a Docker app. It works without Docker being installed.
- **install** checks Docker and ports, prints the project, compose path and data folder, asks for confirmation unless `--yes`, then runs Compose. `--dry-run` prints the rendered plan without changing anything. For system apps it shows the plan, asks for confirmation, and runs it in the foreground.
- **uninstall** asks first unless `--yes`; `--purge` also deletes app data and the stack file. `--dry-run` shows what would happen.

Flags may appear before or after the app id (`tash catalog install jellyfin --yes` and `tash catalog install --yes jellyfin` are equivalent). Exit codes: `0` success, `1` failure or cancelled prompt, `2` usage error.

Example session:

```sh
tash catalog categories
tash catalog search --search media
tash catalog show jellyfin
tash catalog compose jellyfin
tash catalog install jellyfin --yes
tash catalog uninstall jellyfin --purge --yes
```

## Adding or editing catalog apps

The catalog is data plus YAML in two files:

- `internal/catalog/catalog.json` — app metadata, ports, notes, plans.
- `internal/catalog/compose/<id>.yaml` — Compose template (Docker apps only).

Both are embedded at build time (`//go:embed catalog.json` and `//go:embed compose/*.yaml`). To add an app:

1. Add an entry to `apps` in `catalog.json`:

   ```json
   {
     "id": "my-app",
     "name": "My App",
     "icon": "◆",
     "tagline": "One line shown in the list",
     "description": "Longer description shown in details.",
     "category": "Productivity",
     "tags": ["notes", "self-hosted"],
     "homepage": "https://example.com",
     "kind": "docker",
     "popular": false,
     "ports": [
       {"key": "web", "label": "Web UI", "port": 8099}
     ],
     "webui": "http://localhost:{{web}}",
     "notes": ["Change the default password after first launch."],
     "requires": ["Docker"]
   }
   ```

2. Create `internal/catalog/compose/my-app.yaml` using only the tokens listed above:

   ```yaml
   name: tash-my-app
   services:
     app:
       image: example/my-app:latest
       container_name: tash-my-app
       restart: unless-stopped
       labels:
         - "tash.managed=true"
         - "tash.app=my-app"
       ports:
         - "{{web}}:8080"
       environment:
         - "TZ={{tz}}"
       volumes:
         - "{{data}}/config:/config"
   ```

3. Run the tests and build:

   ```sh
   go test ./internal/catalog
   go build ./...
   ```

`catalog.Load` validates every entry and refuses to start with a bad catalog:

- `id` must match `^[a-z0-9][a-z0-9-]{1,40}$` and be unique.
- `name`, `description` and `category` are required.
- `kind` must be `docker` or `system`.
- Docker apps need a non-empty template whose embedded file matches exactly.
- System apps need both `detect` and `install` entries.
- Port `key` must match `^[a-z][a-z0-9_]*$` and be unique per app; ports must be 1–65535.
- Compose templates may use `data`, `tz`, `puid`, `pgid`, `name`, `app` and the app's own port keys; `webui` may use only port keys.
- Tags, icon, notes, requires and popular are optional. New categories appear automatically in the order they first occur in `catalog.json`.

`TestEmbeddedCatalogIntegrity` in `internal/catalog/catalog_test.go` asserts there are 42 apps, that each Docker app's template exists and is embedded verbatim, that each system app has plans for Windows, macOS and Linux, and that port placeholders render. Update that test if you intentionally change the catalog size.

For a system app, set `"kind": "system"`, omit `compose`/`webui`/`ports`, and provide `detect`, `install` and `uninstall` maps keyed by `windows`, `darwin` and `linux` (with `linux` reused for `freebsd`).
