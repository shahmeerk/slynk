# Install

Slynk runs as a Docker Compose stack. Allow about 15 minutes the first time.

## What you need

- A machine that stays on: a small Linux box, a NAS or an old laptop is plenty. 2&nbsp;GB of RAM free is comfortable; the whole stack idles at roughly 600&nbsp;MB (Jellyfin is most of it).
- [Docker Engine](https://docs.docker.com/engine/install/) with the Compose plugin.
- A VPN subscription that supports WireGuard (see [vpn-setup.md](vpn-setup.md)).
- Disk space: a dedicated folder or disk for media.

## 1. Get the code and create your settings

```bash
git clone https://github.com/OWNER/slynk.git
cd slynk
./scripts/setup.sh
```

The script copies `.env.example` to `.env` (permissions `600`), generates the random secrets, builds the panel image and asks you for a panel password (twice, hidden). Then edit `.env`:

| Set | To |
|---|---|
| `WIREGUARD_PRIVATE_KEY` | your VPN key ([vpn-setup.md](vpn-setup.md)) |
| `SLYNK_MEDIA_PATH` | the folder for downloads and the library, e.g. `/srv/media` |
| `SLYNK_BIND`, `JELLYFIN_BIND` | the address you'll browse to (see [Network exposure](#network-exposure)) |
| `JELLYFIN_PUBLIC_URL` | what your TV types, e.g. `http://my-server:8096` |

Create the media folders once, owned by the user in `PUID`/`PGID`:

```bash
mkdir -p /srv/media/downloads/incomplete /srv/media/downloads/complete /srv/media/library/{Movies,TV,Other}
chown -R "$(id -u):$(id -g)" /srv/media
```

`scripts/setup.sh` also creates Slynk's own data folders (`data/slynk`, `data/scan`, `data/clamav`, `data/jellyfin/…`) owned by you. If you skipped the script, create them yourself before the first start. If Docker creates them, they belong to root, and the panel, scanner and Jellyfin can't write to them:

```bash
mkdir -p data/slynk data/scan data/clamav data/jellyfin/config data/jellyfin/cache
```

Don't point `SLYNK_MEDIA_PATH` at a folder that holds anything else you care about, such as photos. Slynk only deletes inside `library/`, but a dedicated folder is the safe habit.

## 2. Start it

```bash
docker compose up -d
docker compose ps      # wait for everything to say "healthy"
```

gluetun shows "unhealthy" until the VPN connects. If it stays that way, read [troubleshooting.md](troubleshooting.md).

## 3. One-time Jellyfin setup

1. Open `JELLYFIN_PUBLIC_URL` in a browser and run the wizard: create an admin user.
2. Add libraries (**Dashboard → Libraries**). Use these exact paths:
   | Name | Type | Folder |
   |---|---|---|
   | Movies | Movies | `/media/library/Movies` |
   | TV | Shows | `/media/library/TV` |
   | Other | Home videos & photos | `/media/library/Other` |
3. **Dashboard → API Keys → +**, name it `slynk`, copy the key into `.env` as `JELLYFIN_API_KEY`.
4. `docker compose up -d` again so the panel picks it up.

## 4. Use it

Open the panel (default `http://127.0.0.1:8443`), sign in, flip the **VPN switch** on. When the shield says *Protected* and shows a VPN address (not your home one), add a magnet link.

## Network exposure

Docker publishes ports by editing the firewall itself, so **`ufw` and `firewalld` rules don't protect them**. Pick the bind address deliberately:

| You want | Set `SLYNK_BIND` / `JELLYFIN_BIND` to |
|---|---|
| Only on this machine | `127.0.0.1` (default) |
| From your phone/laptop over [Tailscale](https://tailscale.com) | the machine's Tailscale IP (`tailscale ip -4`) |
| From the TV on your home Wi-Fi | the machine's LAN IP, for Jellyfin only |
| Never | `0.0.0.0` on anything reachable from the internet |

Keep the panel on Tailscale or localhost. Jellyfin is the only thing the TV needs. qBittorrent is never published.

## Hardening the disk (recommended)

Mount the media disk `noexec,nosuid,nodev` so nothing downloaded can ever run, for example in `/etc/fstab`:

```
UUID=<your-disk-uuid>  /srv/media  ext4  defaults,noexec,nosuid,nodev  0  2
```

(Compose can't set mount flags on bind mounts, so this is done on the host.)

## Optional extras

- **Hardware transcoding:** add `docker-compose.hwaccel.yml` (`COMPOSE_FILE=docker-compose.yml:docker-compose.hwaccel.yml`) and set `RENDER_GID` to your `render` group id. Most TVs direct-play and don't need this.
- **Virus scanning** is on by default: each finished download is checked with ClamAV and threats go to `quarantine/`. It needs about 1&nbsp;GB of RAM for the few seconds a scan runs. Switch it off with `SCAN_DOWNLOADS=false`.
- **Your own tweaks:** put them in `docker-compose.override.yml`. It's git-ignored.

## Updating

```bash
git pull
docker compose pull          # third-party images
docker compose up -d --build
```

## Backing up

Back up `.env`, the settings folder (`SLYNK_DATA_DIR`) and, if you care about them, your library. Downloads in progress are disposable.

## Uninstalling

`docker compose down` stops everything and keeps your files. `docker compose down -v` also removes Docker volumes (the generated gluetun auth file only). Your media and settings folders are never touched by Compose.
