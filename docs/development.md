# Developing Slynk

Everything you need to work on Slynk day to day. For how the system fits together, read [architecture.md](architecture.md) first; this page assumes it.

## Tools

| Tool | Why | Install (macOS) |
|---|---|---|
| Go (version in `go.mod`) | the panel | `brew install go` |
| Node 22+ | browser tests, lint, asset generators | `brew install node` |
| Docker Desktop | dev stack, image builds | docker.com |
| golangci-lint | Go lint | `brew install golangci-lint` |
| gitleaks | secret scanning | `brew install gitleaks` |
| ffmpeg (optional) | makes a real test video for previews | `brew install ffmpeg` |

One-time setup inside the repo:

```bash
cd e2e && npm ci && npx playwright install chromium && cd ..
```

`make help` lists every task.

## Three ways to run it

Pick the lightest one that can show what you're working on.

### 1. The demo: no Docker, instant

```bash
make demo          # → http://127.0.0.1:8443   password: slynk-demo-pass
```

The **real panel code** (same API, same UI) wired to in-memory fakes from `internal/fakes`: a VPN that "connects" in a couple of seconds, a qBittorrent whose downloads tick forward, and a Jellyfin with posters. It seeds five library items, four downloads and one risky `.exe` so every state is visible. Data lives in a temp folder and is thrown away on exit.

| Flag | Effect |
|---|---|
| `-listen 127.0.0.1:9000` | another address |
| `-password …` | another password |
| `-empty` | no sample data (see the empty states) |
| `-disk low` / `-disk critical` | fake a nearly full disk (warning banner / downloads blocked) |
| `-fast` | the fake VPN connects instantly (what the tests use) |
| `-dir path` | use this media folder instead of a temporary one |

Front-end changes need a rebuild (`make demo` again) because the UI is embedded in the binary.

### 2. The dev stack: real qBittorrent and Jellyfin, fake VPN

```bash
make dev-stack     # first run pulls images and sets Jellyfin up (~1–2 min)
```

| | URL | Login |
|---|---|---|
| Panel | http://127.0.0.1:18443 | `slynk-dev-pass` |
| Jellyfin | http://127.0.0.1:18096 | `admin` / `dev-admin-password` |

What's real: qBittorrent 5.x, Jellyfin, ClamAV (the scanner container, with real signatures in `dev/data/clamav`), the panel's Docker image, the hardened container settings, the qBittorrent init script and watchdog. What's fake: the VPN (`cmd/slynk-devvpn` speaks gluetun's API). The tunnel network is `internal: true`, so **qBittorrent cannot reach the internet at all**, and DHT/PeX/LSD are off. Nothing ever touches a real swarm from your laptop.

The stack tests check the scanner with the EICAR test file, a harmless string every antivirus flags. The test assembles it at runtime so the repository never contains it, which keeps antivirus on contributors' machines quiet. The demo (`make demo`) runs the real scanner code with a stand-in for ClamAV that flags one planted file by name.

`e2e/stack/bootstrap.mjs` runs the Jellyfin setup wizard through its API, creates an API key and the three libraries, and writes the key to `dev/data/panel.env`.

```bash
make dev-stack-down    # stop and remove containers (data stays in dev/data; delete it for a clean slate)
# rebuild just the panel after a code change:
DEV_PASSWORD_HASH=$(echo slynk-dev-pass | go run ./cmd/slynk hashpw) docker compose -f dev/docker-compose.dev.yml up -d --build slynk
```

### 3. The production stack

`docker-compose.yml` with a real `.env` (`./scripts/setup.sh` creates one). Needs a real WireGuard key, so it belongs on the server, not your laptop. See [install.md](install.md).

## Tests

| Layer | Command | Speed | What it covers |
|---|---|---|---|
| Go unit + API | `make test` | ~10 s | Everything in `internal/`: auth, rate limit, CSRF/Origin, security headers, every API route against the fakes, VPN state machine (order of operations, timeouts, persistence, reconcile), library sandboxing (symlinks, `..`), qBittorrent v4/v5 differences |
| Lint + types | `make lint` | ~15 s | `go vet`, golangci-lint (incl. gosec), Biome on all JS/TS, TypeScript checks on the e2e code **and** the browser JS, WCAG contrast of every token pair |
| Browser + a11y | `make e2e` | ~15 s | Playwright against the demo: sign-in and lockout, adding (link, file, validation), live progress, pause/resume/remove, VPN switch, library, preview, delete, disk banners, theme, mobile layout, plus axe scans (WCAG 2.2 AA) in both themes and on mobile |
| Real stack | `make dev-stack && make e2e-stack` | ~1 min | Real qBittorrent + Jellyfin: a torrent finishes, appears in the library and in Jellyfin, streams with Range, is deleted everywhere; blocked files are skipped; the switch pauses and resumes real torrents; the OFF choice survives panel and VPN restarts; nothing is published on all interfaces |
| Secrets | `make secrets-scan` | seconds | gitleaks over the working tree and history |

Every browser test starts its **own** demo process on a free port, so tests can't interfere with each other and run in parallel.

The real-stack torrents are built by `e2e/tests/torrent.ts` from files the test writes to disk first, so qBittorrent verifies them and finishes instantly with no network.

CI (`.github/workflows/ci.yml`) runs Go, web, demo-e2e, gitleaks and a compose validation on every push and PR. `release.yml` builds the multi-arch image (amd64 + arm64) and pushes it to GHCR when you push a `v*` tag.

## Recipes

### Add an API endpoint
1. Write the handler in `internal/app/handlers_*.go`. Use `writeJSON` / `writeErr` (errors are sentences a non-technical user can act on).
2. Register it in `Handler()` in `internal/app/app.go`, wrapped in `a.authed(...)`. Use Go 1.22 patterns (`"POST /api/thing/{id}"`, `r.PathValue("id")`).
3. If it starts or resumes downloads, call `a.preflight(r)` first.
4. If it changes what `/api/state` shows, call `a.dropStateCache()`.
5. Add a test in `internal/app/app_test.go`: `newEnv(t, nil)` gives you the app wired to the fakes and a signed-in client (pass a function instead of `nil` to tweak the config).

### Add a setting
1. Add the field and its `SLYNK_*` variable with a default in `internal/config/config.go`, and validate it.
2. Map it in `docker-compose.yml` (`SLYNK_FOO: ${FOO:-default}`) and document it in `.env.example`.
3. If users will touch it, add it to the configuration table in the README.

### Change what qBittorrent is told to do
Edit `qbtPrefs()` in `internal/app/prefs.go`. Keys are the WebUI API's preference names. Unknown keys are ignored by qBittorrent, so check the spelling against the running version with `GET /api/v2/app/preferences` (the dev stack is ideal for this).

### Add or change a UI card
Cards live in `web/public/js/cards.js` and follow one shape: build the DOM once with `h()`, return `{ el, update(state) }`, and in `update` change only what differs. Use tokens from `tokens.css` for every colour and size. Add a Playwright test in `e2e/tests/ui.flows.spec.ts`; the a11y spec will scan it automatically if it's on a page it visits.

### Add an icon
Icons come from Lucide and are baked into `web/public/js/icons.js` (only the ones used). Add the name to the list in `scripts/build-icons.mjs`, then regenerate from a copy of `lucide-static`:
```bash
npm pack lucide-static && tar -xzf lucide-static-*.tgz      # in a scratch folder, not the repo
node scripts/build-icons.mjs /path/to/package/icons
```

### Change colours or the look
Edit `web/public/css/tokens.css` (both themes), then run `node scripts/contrast.mjs`. It fails if any text or control pair drops below WCAG AA. Regenerate the README screenshots with `make screenshots`.

### Change the logo or icons
Everything is generated from code in `e2e/brand.mjs`: SVG logos, favicons, PWA icons, the social preview and the README hero, in light and dark. Edit, then `make brand`. Never edit the PNGs by hand.

### Cut a release
1. Update `CHANGELOG.md` (move *Unreleased* under the new version).
2. `git tag v0.1.0 && git push --tags`. CI builds and publishes `ghcr.io/<owner>/slynk:0.1.0`, `:0.1` and `:latest`.

## Debugging

| Want to… | Do |
|---|---|
| see panel logs | `docker compose logs -f slynk` (dev: add `-f dev/docker-compose.dev.yml`) |
| more detail | `SLYNK_LOG_LEVEL=debug` |
| talk to qBittorrent directly | it's only reachable inside the Docker network: `docker run --rm --network slynk-dev_vpnnet curlimages/curl -s http://gluetun:8080/api/v2/app/version` (log in first for most routes) |
| check what the UI receives | browser dev tools → Network → `state` |
| check memory | `docker stats` (panel ≈ 25 MB, limit 64 MB) |
| poke the API by hand | sign in with curl and reuse the cookie; send the `csrf` from the login response as `X-CSRF-Token` on POST/DELETE |

## Conventions

- **Keep it small.** Standard library first. A new Go dependency or npm runtime dependency needs a real reason.
- **User-facing text is friendly and actionable**: say what happened and what to do ("Turn the VPN on first."), never a stack trace. Button labels are verbs: *Add link*, *Pause*, *Delete for good*, *Watch on TV*.
- **No secrets, hostnames, IPs or personal paths in the repo.** Your own deployment bits go in `.env`, `docker-compose.override.yml` or `deploy/private/`, all git-ignored.
- **Formatting is automatic**: `gofmt` for Go, `biome check --write` for JS/TS (`cd e2e && npm run lint` checks).
- **Commits**: one idea each, present tense, explain the *why* in the body when it isn't obvious.

## Gotchas worth knowing before you lose an afternoon

- **qBittorrent's address is `gluetun:8080`**, because it shares gluetun's network.
- **Editing `docker/qbittorrent/*` needs the qBittorrent container recreated** (`up -d --force-recreate qbittorrent`); the init script and watchdog are copied in at start.
- **If gluetun is recreated, qBittorrent is cut off** until it restarts. The watchdog handles it within ~20 s; `docker compose up -d` also fixes it.
- **qBittorrent needs `CAP_KILL`**, or the container can never stop itself cleanly (see architecture.md).
- **Jellyfin keeps the last item of an emptied library folder**, which is why the real-stack test keeps a second file around.
- **The browser JS has no build step**, but it is type-checked. Keep `// @ts-check` and JSDoc types, and run `make lint`.
- **CSP forbids inline scripts and styles**, including `style="…"` attributes. Use classes, or set `el.style.setProperty(...)` from JS (allowed).
- **`go.mod` says Go 1.26**: the Dockerfile's build image must match.
