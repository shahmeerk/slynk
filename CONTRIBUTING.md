# Contributing

Thanks for helping! Slynk aims to stay **small, safe and boring to run**. Features that add RAM, privileges or surface area need a good reason.

New here? Read [docs/architecture.md](docs/architecture.md) (how it works) and [docs/development.md](docs/development.md) (how to run, test and change it).

## Set up

You need Go (see `go.mod`), Node 22+, Docker (only for the dev stack and image builds), and optionally `golangci-lint` and `gitleaks`.

```bash
git clone https://github.com/OWNER/slynk.git && cd slynk
(cd e2e && npm ci && npx playwright install chromium)
make demo      # panel + fake VPN/qBittorrent/Jellyfin with sample data: http://127.0.0.1:8443 (password: slynk-demo-pass)
```

## Checks

Run these before opening a PR; CI runs them too.

```bash
make test        # Go tests with the race detector
make lint        # go vet, golangci-lint, Biome, type checks, contrast check
make e2e         # Playwright flows and axe accessibility scans (dark, light, mobile)
make dev-stack && make e2e-stack   # real qBittorrent + Jellyfin, for changes touching those integrations
```

## Guidelines

- **The frontend has no build step** and no framework. Plain ES modules, built with the small `h()` helper. Never use `innerHTML` with data.
- **Design tokens live in one file**: `web/public/css/tokens.css`. Don't hard-code colours; run `node scripts/contrast.mjs` if you change any.
- **Keep the panel light.** The backend uses the standard library plus `x/crypto` and `x/term`. Think before adding a dependency.
- **Security first.** Anything that touches auth, file paths, or what a container can do needs a test, and a line in SECURITY.md if it changes the model.
- **Never commit** secrets, real hostnames or IPs, or personal paths. `make secrets-scan` runs gitleaks. Use `deploy/private/` (git-ignored) or `docker-compose.override.yml` for your own deployment bits.
- **Tests with the change.** API changes get a Go test; UI changes get a Playwright test and, if visual, a screenshot in the PR.
- **Conventional, readable commits.** One idea per commit.

## Project layout

```
cmd/slynk          the panel (serve, hashpw, healthcheck)
cmd/slynk-demo     the panel against in-memory fakes, with sample data
cmd/slynk-devvpn   fake gluetun for the dev stack
internal/          app (HTTP API), auth, config, media, vpn, qbt, gluetun, jellyfin, fakes
web/public         the UI (served from the binary)
docker/            qBittorrent init and watchdog scripts
dev/               the real-services dev stack
e2e/               Playwright tests, screenshots, brand asset generator
```

By contributing you agree your work is released under the project's [Apache-2.0 license](LICENSE).
