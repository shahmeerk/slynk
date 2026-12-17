# Troubleshooting

Start with `docker compose ps` and `docker compose logs --tail 50 <service>` (`gluetun`, `qbittorrent`, `jellyfin`, `slynk`). Remove anything private before sharing logs.

## gluetun is "unhealthy" / the switch won't turn on
- Check `docker compose logs gluetun`. Typical causes: wrong or missing `WIREGUARD_PRIVATE_KEY`, a provider that needs `WIREGUARD_ADDRESSES`, or a country with no servers (`SERVER_COUNTRIES`).
- `/dev/net/tun` must exist on the host (`ls -l /dev/net/tun`).
- The panel waits up to 90&nbsp;seconds for a connection. Slow servers may need another try.

## The panel says qBittorrent isn't reachable
- qBittorrent lives inside gluetun's network, so it's only reachable once gluetun is up. Wait for gluetun to be healthy.
- After `docker compose up -d --force-recreate gluetun`, qBittorrent restarts itself within about a minute to rejoin the new network. If it doesn't, `docker compose up -d`.

## "qBittorrent rejected the username or password"
`QBT_USERNAME`/`QBT_PASSWORD` in `.env` changed after the first run. They're applied at container start: `docker compose up -d --force-recreate qbittorrent`.

## I can't sign in
- Wrong password: re-create the hash with `docker run --rm -it --entrypoint /slynk slynk:local hashpw` and put it in `.env` as `SLYNK_PASSWORD_HASH`.
- "Too many attempts": wait 15 minutes, or restart the panel.
- Behind HTTPS and the cookie isn't kept? Set `SLYNK_COOKIE_SECURE=true`. Over plain HTTP keep it `false`.

## "Turn the VPN on first"
By design: Slynk won't start torrents unless the tunnel is connected.

## A torrent is stuck on "Getting info" or "Waiting for peers"
Magnet links need a moment to find peers. If it persists, the torrent may have no seeds, or your VPN server may not allow P2P (use a P2P-capable server; some countries or providers restrict it).

## "Not enough disk space"
Free space is below `DISK_MIN_GB`. Delete things in the Library or move the media folder to a bigger disk. Running downloads are paused automatically and are **not** resumed on their own.

## Nothing shows in Library, or no poster
- Jellyfin has to scan first (a minute or two). Press *Rescan*.
- Check the library folders in Jellyfin match [install.md](install.md#3-one-time-jellyfin-setup) and that `JELLYFIN_API_KEY` is set.
- Posters need internet metadata providers to be enabled in Jellyfin.

## Files are missing after "Delete for good"
That is what it does: it removes the files from `library/`, the torrent from qBittorrent, and asks Jellyfin to update. It cannot be undone.

## The TV can't connect
Jellyfin must be bound to an address the TV can reach ([tv-setup.md](tv-setup.md)). Check with a browser on another device first.

## Permission errors
`PUID`/`PGID` in `.env` must own `SLYNK_MEDIA_PATH` and `SLYNK_DATA_DIR`: `sudo chown -R <PUID>:<PGID> <folder>`.

## Memory is tight
Lower `JELLYFIN_MEM_LIMIT`, `MAX_CONNECTIONS` and `MAX_ACTIVE_DOWNLOADS`. Jellyfin is by far the largest user; the panel itself uses about 25&nbsp;MB.

## Still stuck?
Open an issue with your Slynk version, VPN provider (not your key) and the log lines around the problem.
