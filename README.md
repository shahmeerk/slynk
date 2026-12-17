<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/hero-dark.png">
    <img src="docs/images/hero.png" alt="Slynk: Grab it. Stream it. Stay private." width="100%">
  </picture>
</p>

<p align="center">
  <b>Grab it. Stream it. Stay private.</b><br>
  A tiny, self-hosted panel that downloads torrents <i>only</i> through your VPN and streams them to your TV with Jellyfin.
</p>

<p align="center">
  <a href="https://github.com/OWNER/slynk/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/OWNER/slynk/actions/workflows/ci.yml/badge.svg"></a>
  <img alt="License" src="https://img.shields.io/badge/license-Apache--2.0-7C5CFF">
  <img alt="Panel image size" src="https://img.shields.io/badge/panel%20image-~10%20MB-2EE6C5">
  <img alt="Panel memory" src="https://img.shields.io/badge/panel%20RAM-~25%20MB-2EE6C5">
</p>

---

Slynk ties four small pieces together and gives you **one simple page** to run them:

| Piece | Job |
|---|---|
| **gluetun** | The VPN, with a kill switch. Everything torrent-related lives inside its network. |
| **qBittorrent** | Downloads. It has no network of its own, so if the VPN drops, it has nowhere to go. |
| **Jellyfin** | Streams your library to your TV, phone or browser. |
| **Slynk panel** | The page you actually use: add a link, watch progress, flip the VPN switch, delete things. |

<p align="center">
  <img src="docs/screenshots/home-desktop.png" alt="Slynk home: VPN switch, add-a-link box, live downloads" width="860">
</p>

## What you get

- **Add by link, `.torrent` URL or file** and choose Movies, TV or Other.
- **Live downloads** with progress, speed and time left. Pause, resume or remove.
- **One big VPN switch.** Off means *everything* is paused and the tunnel is closed, with a clear "Torrents paused" banner. On brings the tunnel up and resumes only what the switch paused.
- **A library you can see**: posters, a quick in-browser preview, **Watch on TV**, and **Delete for good** which removes the files *and* the torrent and tells Jellyfin.
- **Disk guard.** Warns when space is getting low and refuses new downloads (and pauses running ones) before the disk fills.
- **Safe by default.** Risky file types (`.exe`, `.bat`, `.js`, `.sh`, …) are never downloaded, and every finished download is **virus-scanned with ClamAV**. Threats are moved to quarantine and flagged in the Library.
- **See what you've got**: each title shows its resolution, HDR type and best audio track (Atmos, DTS:X, TrueHD…).
- **Light and dark**, phone friendly, keyboard friendly, WCAG&nbsp;AA contrast.
- **Tiny.** The panel is one static Go binary: a ~10&nbsp;MB image that idles around 25&nbsp;MB of RAM.

<p align="center">
  <img src="docs/screenshots/library-desktop.png" alt="Library with posters and Watch on TV buttons" width="420">
  &nbsp;
  <img src="docs/screenshots/home-mobile.png" alt="Slynk on a phone" width="190">
</p>

## Quick start

You need a Linux machine (or a Mac or Windows PC) with Docker, and a WireGuard-capable VPN subscription. See [docs/vpn-setup.md](docs/vpn-setup.md) for NordVPN, Mullvad, Proton and others.

```bash
git clone https://github.com/OWNER/slynk.git && cd slynk
./scripts/setup.sh          # creates .env, generates secrets, asks for your panel password
$EDITOR .env                # add your VPN key (WIREGUARD_PRIVATE_KEY)
docker compose up -d
```

Open **http://127.0.0.1:8443**, sign in, flip the VPN switch on, and add a link. Full walkthrough, including the one-time Jellyfin setup: [docs/install.md](docs/install.md). Getting it onto your TV: [docs/tv-setup.md](docs/tv-setup.md).

## Configuration

Everything lives in `.env` (created from [`.env.example`](.env.example), which documents every setting). The ones you will actually touch:

| Setting | Default | What it does |
|---|---|---|
| `SLYNK_MEDIA_PATH` | `./data/media` | Where downloads and the library live. Use a dedicated folder. |
| `SLYNK_BIND` / `SLYNK_PORT` | `127.0.0.1` / `8443` | Address and port of the panel. |
| `JELLYFIN_BIND` / `JELLYFIN_PORT` | `127.0.0.1` / `8096` | Address and port of Jellyfin. |
| `JELLYFIN_PUBLIC_URL` | empty | The address your TV and browser use, so "Watch on TV" links work. |
| `SCAN_DOWNLOADS` | `true` | Virus-scan each finished download with ClamAV (about 1&nbsp;GB of RAM for the seconds a scan runs). |
| `PLAYER` | `generic` | What you watch on: `firetv` adds notes in Library about what will reach your sound system untouched. |
| `VPN_SERVICE_PROVIDER`, `VPN_TYPE` | `nordvpn`, `wireguard` | Any [gluetun provider](https://github.com/qdm12/gluetun-wiki). |
| `WIREGUARD_PRIVATE_KEY` | none | From your VPN provider. Lives only in `.env`. |
| `SERVER_COUNTRIES` | any | Optional comma-separated list. |
| `DISK_WARN_GB` / `DISK_MIN_GB` | `30` / `15` | Warn below the first, refuse new torrents below the second. |
| `MAX_CONNECTIONS`, `MAX_ACTIVE_DOWNLOADS` | `100`, `3` | Keeps a small machine comfortable. |
| `DOWNLOAD_LIMIT_KIB`, `UPLOAD_LIMIT_KIB` | `0` | Speed caps in KiB/s. `0` is unlimited. |
| `BLOCKED_EXTENSIONS` | built-in list | Extra or replacement file types to skip. |
| `SLYNK_COOKIE_SECURE` | `false` | Set to `true` if you serve the panel over HTTPS. |
| `JELLYFIN_MEM_LIMIT` | `768m` | Jellyfin's memory cap. |

## Security model

Slynk is built so that a mistake leaks as little as possible. The short version, with the reasoning in [SECURITY.md](SECURITY.md):

- **No VPN, no torrents.** qBittorrent shares gluetun's network namespace. It cannot reach the internet any other way, and the panel refuses to start or resume anything unless the tunnel is connected.
- **The panel can't read your VPN key.** gluetun's control API is locked to the three routes the panel needs; even with the API key, `/v1/vpn/settings` (which contains the WireGuard key) answers 401.
- **Least privilege everywhere.** Every container drops all capabilities and re-adds only what it provably needs, sets `no-new-privileges`, has a memory limit and log rotation, and runs as a non-root user. The panel's root filesystem is read-only. **The Docker socket is never mounted.**
- **Jellyfin sees the library read-only.** It can't touch downloads or settings.
- **Locked-down panel.** One admin password (argon2id), HttpOnly SameSite=Strict session cookie, CSRF token on every change, an Origin check, a login rate limit (5 failures per 15 minutes per address), and a strict Content-Security-Policy with no inline scripts.
- **Safe file handling.** Library operations can't escape the media folder, even through symlinks or `..`. Risky extensions are skipped by qBittorrent.
- **Private by default.** Ports bind to `127.0.0.1`. **Heads up:** ports published by Docker bypass `ufw`/`firewalld` rules. Bind to a private address (a Tailscale or LAN IP), never `0.0.0.0` on an internet-facing machine. Details in [docs/install.md](docs/install.md#network-exposure).
- **Secrets only in `.env`** (`chmod 600`, git-ignored) and never logged.

## FAQ

**Is this legal?** Slynk is a general-purpose tool, like a web browser or a download manager. Using it for content you have the right to download is fine; using it for anything else isn't. See [LEGAL.md](LEGAL.md).

**Does it work without Docker?** The panel is a single binary, but the VPN isolation relies on Docker networking. Run the whole stack with Compose.

**Which VPNs work?** Any provider [gluetun supports](https://github.com/qdm12/gluetun-wiki), with WireGuard or OpenVPN. NordVPN, Mullvad and Proton are the most common.

**Does it seed?** No. Every torrent stops the moment its download completes: qBittorrent's share limits are set to 0, and the panel stops any finished torrent that is still sharing. While a download runs, BitTorrent swaps pieces with other peers, and the dashboard shows each download's upload speed and how much it has sent. Port forwarding is off by default.

**Can I use it on a Raspberry Pi / ARM server?** Yes. Images are published for `amd64` and `arm64`.

**Why Jellyfin and not Plex?** Jellyfin is free and open source, with no account and no phoning home.

**My TV can't play a file.** See [docs/tv-setup.md](docs/tv-setup.md) for direct-play tips and hardware transcoding.

**Something is stuck.** [docs/troubleshooting.md](docs/troubleshooting.md).

## Development

```bash
make test        # Go unit and API tests
make lint        # go vet, golangci-lint, Biome, type checks, contrast check
make demo        # run the panel against fakes, with sample data, at http://127.0.0.1:8443
make e2e         # browser and accessibility tests against the demo
make dev-stack   # real qBittorrent + Jellyfin + panel with a fake VPN (needs Docker)
```

How it all fits together: [docs/architecture.md](docs/architecture.md). Working on the code: [docs/development.md](docs/development.md). Contribution rules: [CONTRIBUTING.md](CONTRIBUTING.md).

## Legal

Slynk is a general-purpose download manager and media front end. **Use it only for content you have the right to download and watch**: your own files, public-domain and openly licensed works, and material you are otherwise legally entitled to. Downloading with BitTorrent also uploads to others, so this applies to what you share, too.

The project hosts, indexes and links to no content. It has no search or indexer integrations and won't accept any. You run your own copy and are responsible for how you use it. A VPN protects your privacy; it doesn't make anything lawful. The software is provided "as is", with no warranty and no liability (Apache-2.0, sections 7–8).

Full notice: **[LEGAL.md](LEGAL.md)**. Slynk is not affiliated with qBittorrent, Jellyfin, gluetun, NordVPN, Mullvad, Proton or any other project named here.

## License

[Apache-2.0](LICENSE). Bundled fonts (Space Grotesk, Inter, JetBrains Mono: SIL OFL) and Lucide icons (ISC) keep their own licenses; see `web/public/fonts/LICENSES.md` and `web/public/js/LUCIDE-LICENSE.txt`.
