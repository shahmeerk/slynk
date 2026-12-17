# How Slynk works

This is the map of the project: what runs where, how a download travels through it, and why it is built this way. For day-to-day work on the code (running, testing, adding things) see [development.md](development.md).

## The big picture

Slynk is four containers and one rule: **torrent traffic can only ever leave through the VPN.**

```mermaid
flowchart LR
  you["Browser / phone"] -->|":8443"| panel["Slynk panel<br/>(Go, ~25 MB RAM)"]
  tv["TV / Jellyfin app"] -->|":8096"| jf["Jellyfin"]

  subgraph vpnns["gluetun's network namespace"]
    gl["gluetun<br/>VPN + firewall kill switch"]
    qb["qBittorrent"]
  end

  panel -->|"control API :8000<br/>(3 routes only)"| gl
  panel -->|"WebUI API :8080"| qb
  panel -->|"API key"| jf
  gl ==>|"WireGuard tunnel"| internet(("Internet"))

  qb -. "writes" .-> media[("media folder")]
  panel -. "lists, streams, deletes" .-> media
  jf -. "reads (read-only)" .-> media
```

| Container | Image | Job | Can reach the internet? |
|---|---|---|---|
| `gluetun` | `qmcgaw/gluetun` | Opens the WireGuard tunnel. Its firewall drops anything that isn't going through it. | Only through the tunnel |
| `qbittorrent` | `linuxserver/qbittorrent` | Downloads. It has **no network of its own**: `network_mode: service:gluetun` puts it inside gluetun's. | Only through the tunnel |
| `jellyfin` | `jellyfin/jellyfin` | Indexes the library and streams it to TVs. | Yes (for posters and metadata) |
| `slynk` | built from this repo | The panel: web UI + API, and the "brain" that keeps everything in line. | Only to the other containers |
| `gluetun-auth` | `busybox` | Runs once at start-up, writes gluetun's control-server permissions, exits. | No |
| `scanner` | built from this repo (`--target scanner`, on `clamav/clamav-debian`) | Virus-scans each finished download with ClamAV and quarantines threats. Idles at a few MB; about 1 GB for the seconds ClamAV runs. | For signature updates (not through the VPN) |

Because qBittorrent lives *inside* gluetun's network namespace, it is reached at `http://gluetun:8080` (not `qbittorrent:8080`). That's not a typo; it's the isolation.

## The panel in one paragraph

`cmd/slynk` is a single static Go binary (scratch image, ~10 MB, runs as uid 65532 on a read-only filesystem). It serves the web UI from files embedded in the binary, exposes a small JSON API, and runs two background loops. It talks to three upstream APIs (gluetun, qBittorrent, Jellyfin) and to the media folder on disk. It has **no database**: the only thing it stores is one small JSON file (`/data/state.json`) remembering whether you want the VPN on and which torrents *it* paused.

## Code map

```
cmd/
  slynk/            main binary: `serve` (default), `hashpw`, `healthcheck`, `version`
  slynk-demo/       the real panel wired to in-memory fakes + sample data (no Docker)
  slynk-devvpn/     a fake gluetun, used only by the dev stack
internal/
  app/              HTTP API, middleware, background loops, qBittorrent settings
  vpn/              the VPN on/off state machine (the most important logic in the project)
  auth/             password hashing, sessions + CSRF, login rate limiter
  config/           reads SLYNK_* environment variables, defaults, validation
  media/            library listing, streaming and deletion, all sandboxed with os.Root
  qbt/              qBittorrent WebUI API client (v4 and v5)
  gluetun/          gluetun control-server client
  jellyfin/         Jellyfin API client
  scan/             the virus-scan queue shared by the panel and the scanner container, and the scanner itself
  quality/          turns Jellyfin's stream info into the Library's quality badges and playback notes (SLYNK_PLAYER)
  fakes/            in-memory qBittorrent / gluetun / Jellyfin used by tests and the demo
web/
  static.go         serves web/public from the binary, with ETags and pre-gzipped assets
  public/           the front end: index.html, css/, js/, fonts/, img/
docker/qbittorrent/ init script + network watchdog mounted into the qBittorrent container
dev/                the real-services dev stack (fake VPN, real qBittorrent + Jellyfin)
e2e/                Playwright tests, screenshot and brand-asset generators
scripts/            setup.sh, contrast checker, icon builder
```

Dependencies are deliberately tiny: the Go standard library plus `golang.org/x/crypto` (argon2) and `golang.org/x/term` (hidden password prompt). The front end has **no framework and no build step**.

## Life of a download

1. **You paste a magnet link** and press *Add link*. The browser calls `POST /api/torrents` with the link, the category and the CSRF token.
2. **The panel checks the rules** (`preflight` in `internal/app/handlers_torrents.go`):
   - the VPN must be **connected** → otherwise `409 "Turn the VPN on first"`;
   - free disk space must be above `DISK_MIN_GB` → otherwise `507`.
   It also validates the input: magnet links, or `http(s)` links to `.torrent` files (no private/loopback IPs), or up to 5 uploaded files that really look like torrents (≤ 4 MB each).
3. **The panel hands it to qBittorrent** with a category (`Movies`, `TV`, `Other`). qBittorrent's categories are set up by the panel so each one saves straight into `library/<Category>/`. Incomplete data lives in `downloads/incomplete/` until it finishes.
4. **qBittorrent downloads** through gluetun's tunnel, skipping blocked file types (`.exe`, `.sh`, …) because the panel set its *excluded file names* list.
5. **The browser polls** `GET /api/state` every 2 seconds and redraws the Downloads card.
6. **When it finishes**, the supervisor loop notices (progress hits 100 %) and asks Jellyfin to rescan. qBittorrent stops it at once (share ratio 0, seeding time 0), and the supervisor stops any finished torrent that is still sharing, so nothing is uploaded after completion. **It also gets virus-scanned:** the supervisor writes a request into the shared scan folder; the scanner container picks it up within seconds. Genuine video files are skipped (checked by their first bytes, not just the name), so ClamAV only starts when there's something else to check. Infected files move to `quarantine/`, which Jellyfin can't see. Only downloads are scanned, never the rest of the library. See `internal/scan`.
7. **It appears in the Library** (`GET /api/library`): the panel lists the folders on disk and matches them to Jellyfin items by path to get posters and the *Watch on TV* link.
8. **Delete for good** (`DELETE /api/library/{id}?confirm=delete`): removes the matching torrent(s) from qBittorrent *with* their files, deletes anything left on disk, and tells Jellyfin the path is gone.

## The VPN switch (`internal/vpn`)

This is the heart of the safety model.

```mermaid
stateDiagram-v2
  [*] --> connected: desired = on
  connected --> disconnecting: switch OFF
  disconnecting --> off: torrents paused, then tunnel stopped
  off --> connecting: switch ON
  connecting --> connected: tunnel running + public IP seen,<br/>qBittorrent rebound to tun0,<br/>resume only what we paused
  connecting --> error: timeout (90 s)<br/>torrents stay paused
  error --> connecting: switch ON again
```

- **Turning OFF**: pause every active torrent *first* and remember their hashes, *then* stop the tunnel, then wait for gluetun to report `stopped`. If pausing fails, the VPN is left on. Order matters: nothing can download in the gap.
- **Turning ON**: start the tunnel, wait until it's `running` **and** reports a public IP, re-bind qBittorrent to the tunnel interface (it can lose its socket when the tunnel is recreated), then resume **only the torrents the switch paused**. Anything you paused yourself stays paused.
- **The choice is persisted** in `/data/state.json` and **enforced every 10 seconds** by `Reconcile`: if you said off and something restarted the tunnel (a container restart, say), the panel stops it again and re-pauses. If you said on and the tunnel is down, it starts it.
- **Only one switch at a time**: a second request while one is running gets "already switching".
- Independently of the switch, the API refuses to add or resume anything unless the state is `connected`.

## Background loops (`internal/app/supervisor.go`)

| Loop | Interval | What it does |
|---|---|---|
| `applyLoop` | until success, then every 10 min | Pushes Slynk's qBittorrent settings and categories (see below). Retries with backoff while qBittorrent is starting. |
| `superviseLoop` | every 10 s | 1. `vpn.Reconcile`. 2. **Disk guard**: if free space < `DISK_MIN_GB`, pause running downloads (they are not auto-resumed). 3. **Completion watch**: if a torrent newly reached 100 %, ask Jellyfin to rescan. Torrents already complete at start-up are ignored. |

### qBittorrent settings the panel enforces (`internal/app/prefs.go`)

The panel, not a config file, is the source of truth. On every start it sets: save/temp paths, automatic torrent management (so categories decide the folder), connection and speed limits, max active downloads, **no seeding: ratio 0 and seeding time 0, then stop**, the **excluded file names** list built from `BLOCKED_EXTENSIONS`, **autorun off**, UPnP and LSD off, local-auth bypass off, and the network interface bound to `tun0`.

The only things set outside the API are the WebUI username and password hash, written by `docker/qbittorrent/10-slynk.sh` before qBittorrent starts (it can't log in to set its own password).

## Security design

| Threat | Defence | Where |
|---|---|---|
| Torrent traffic leaks outside the VPN | qBittorrent has no network except gluetun's; gluetun's firewall is the kill switch; the panel refuses to start or resume anything unless connected; the OFF choice is re-enforced every 10 s | compose, `internal/vpn`, `preflight` |
| Panel compromise reads the VPN private key | gluetun's control API key is restricted to 3 routes by a generated `config.toml` role; `/v1/vpn/settings` returns 401 even with the key | `gluetun-auth` service |
| Someone else uses the panel | argon2id password; HMAC-signed, HttpOnly, SameSite=Strict cookie; CSRF token + Origin check on every change; 5 failed logins / 15 min / IP | `internal/auth`, `authed()` |
| XSS | Strict CSP (`script-src 'self'`, no inline anything); the UI builds DOM with text nodes, never `innerHTML` with data; posters are proxied and SVG is refused | `secure()`, `web/public/js/dom.js` |
| Path tricks (`..`, symlinks) | every library operation goes through `os.Root`; library IDs are base64url of `Category/Name` and re-validated; delete never follows symlinks | `internal/media` |
| Malicious downloads | blocked extensions skipped by qBittorrent and flagged in the UI; autorun off; every finished download scanned by ClamAV, threats quarantined; recommend `noexec` mount | prefs, `internal/scan`, docs |
| Container escape / host access | all containers `cap_drop: ALL` + minimal `cap_add`, `no-new-privileges`, memory limits, non-root, read-only panel root fs; **no Docker socket**; Jellyfin gets the library read-only | compose |
| Accidental exposure | every port binds to `127.0.0.1` by default; docs warn Docker-published ports bypass `ufw` | `.env.example`, `docs/install.md` |

Capabilities each container keeps, and why (each was verified against the real image):

- **gluetun**: `NET_ADMIN` (tunnel + firewall), `CHOWN DAC_OVERRIDE FOWNER SETUID SETGID` (it writes its own files and drops to an unprivileged DNS user).
- **qBittorrent**: `CHOWN DAC_OVERRIDE FOWNER SETUID SETGID` (the image's start-up sets ownership and switches to `PUID`), and `KILL` (the image's supervisor runs as root but qBittorrent runs as `PUID`; without `KILL` it can't stop qBittorrent, and a restart hangs forever).
- **Jellyfin, panel**: none.

## What lives on disk

```
$SLYNK_MEDIA_PATH/                 (mounted at /media in qBittorrent and the panel)
  downloads/incomplete/            partial data while downloading
  downloads/complete/              fallback save path (unused when a category is set)
  library/Movies/ TV/ Other/       finished downloads; Jellyfin sees only this, read-only, at /media/library
  quarantine/<key>/...             infected files the scanner moved out of the library (deleted with the download)

$SLYNK_DATA_DIR/
  qbittorrent/                     qBittorrent's config and resume data
  jellyfin/config, jellyfin/cache  Jellyfin's database, metadata and transcode cache
  slynk/state.json                 { desired: "on"|"off", pausedByVpn: [hashes], since }
  scan/queue/ working/ results/    virus-scan requests and results, shared by the panel and the scanner
  scan/heartbeat                   touched by the scanner every 20 s (the panel shows "isn't running" without it)
  clamav/                          ClamAV's signatures (~120 MB), refreshed daily
```

Paths are the same (`/media/library/...`) inside the panel and inside Jellyfin. That's what lets the panel match files to Jellyfin items and tell Jellyfin exactly which path was deleted. Keep them aligned if you change the mounts.

## The API

All routes except `/healthz`, `/api/login` and `/api/session` need the session cookie. Every non-GET route also needs the `X-CSRF-Token` header (and a same-origin `Origin`, if the browser sends one). Errors are always `{"error": "a sentence for humans"}`.

| Method & path | Does | Notes |
|---|---|---|
| `GET /healthz` | `ok` | Used by Docker's health check |
| `POST /api/login` | `{password}` → `{authenticated, csrf, version}` | 401 wrong, 429 rate-limited |
| `GET /api/session` | `{authenticated, csrf, version}` | How the UI decides login vs app |
| `POST /api/logout` | ends the session | |
| `GET /api/state` | everything the home page shows: `vpn`, `torrents`, speeds, `disk`, `qbittorrent`, `jellyfin`, `categories`, `blockedExtensions` | Cached 1.5 s so many tabs don't multiply upstream calls |
| `POST /api/torrents` | add: JSON `{url, category}` or multipart `url`, `category`, `file` (≤ 5) | 409 VPN off, 507 disk full, 400 bad input |
| `POST /api/torrents/{hash}/pause` | pause one | |
| `POST /api/torrents/{hash}/resume` | resume one | Same VPN/disk rules as adding |
| `DELETE /api/torrents/{hash}?files=1` | remove; `files=1` also deletes data | |
| `POST /api/vpn` | `{on: true\|false}` → 202, switch runs in the background | 409 if already switching |
| `GET /api/library` | `{entries: [...]}` with videos, flagged files, poster URL, Jellyfin link, quality, virus-scan state | |
| `DELETE /api/library/{id}?confirm=delete` | delete for good | Returns `torrentsRemoved` and any `warnings` |
| `GET /api/library/{id}/stream?file=…` | video with HTTP Range support | Sandboxed by CSP; video types only |
| `GET /api/poster/{jellyfinId}` | proxied poster image | Images only, never SVG |
| `POST /api/jellyfin/refresh` | ask Jellyfin to rescan | |

## The front end (`web/public`)

- `index.html` loads `js/theme.js` (applies the saved theme before first paint) and `js/app.js` (an ES module).
- `app.js` boots: `GET /api/session` → login screen or app. It owns routing (`#/` and `#/library`), polling (`/api/state` every 2 s while the tab is visible; the library every 12 s while you're on the Library page) and an `AbortController` that tears everything down on sign-out.
- `cards.js` builds each home card (VPN, Add, Downloads, TV, Storage). Each card exposes an `update(state)` and only touches what changed; download rows are keyed by hash so the list doesn't flicker.
- `library.js` is the Library page; `ui.js` has toasts, the confirm dialog and the preview player (native `<dialog>`).
- `dom.js` has `h(tag, props, ...children)`, the safe element builder used everywhere, and `icon(name)` for Lucide icons (generated into `icons.js`).
- `api.js` wraps `fetch`: adds the CSRF header, turns errors into `ApiError`, and broadcasts `slynk:signed-out` on a 401.
- `css/tokens.css` holds **every** colour, font, radius and spacing value for both themes; `css/app.css` uses only the tokens.
- The JS is checked by TypeScript (`// @ts-check` + JSDoc) without being compiled.

## Why it's built this way

- **Go for the panel**: one static binary, ~25 MB of RAM, no runtime to patch, trivial multi-arch builds. The memory budget on a small home server is the main constraint.
- **No database**: qBittorrent and the filesystem already hold the truth. Duplicating it would only create ways to disagree.
- **Stateless sessions**: nothing to store or clean up; signing out adds the session to a small in-memory revocation list until it expires.
- **No front-end framework or build step**: fewer dependencies to update, smaller attack surface, and anyone can read the shipped code.
- **The panel enforces qBittorrent's settings over the API** instead of shipping an INI file: settings can't drift, and an upgrade of qBittorrent can't silently re-enable something.
- **gluetun's `/v1/vpn/status` switch instead of stopping containers**: the panel never needs the Docker socket (which would be root on the host).

## Known quirks

- **qBittorrent loses its network when gluetun restarts** (its namespace disappears). Two fixes work together: compose's `depends_on: { restart: true }` restarts it when compose restarts gluetun, and `docker/qbittorrent/slynk-netwatch` restarts it within ~20 s when gluetun is restarted any other way.
- **qBittorrent 5 changed its login**: success is `204` with no body (v4 said `200 "Ok."`), failure is `401`. It also renamed pause/resume to stop/start. The client handles both versions.
- **gluetun's env-based auth can't restrict routes**, hence the generated `config.toml`.
- **Jellyfin won't drop the last item from a library folder that became empty**: it assumes the drive went missing. Deleting the very last film in a category leaves it listed in Jellyfin until something else is added (or you remove it in Jellyfin).
- **Things that can only be tested with a real VPN**: NordLynx specifics, the `tun0` rebind after a real tunnel restart, and real leak tests. These are in the on-server test plan.
