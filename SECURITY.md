# Security

## Reporting a vulnerability

Please **don't open a public issue** for a security problem. Use GitHub's private reporting instead:
**Security tab → "Report a vulnerability"** on this repository. Include what you found, how to reproduce it, and what you think the impact is. You'll get an acknowledgement within a few days. Please give us reasonable time to fix it before disclosing publicly.

Supported versions: the latest release only.

## Design principles

| Goal | How |
|---|---|
| Torrent traffic never leaves except through the VPN | qBittorrent runs in gluetun's network namespace (`network_mode: service:gluetun`). gluetun's firewall is the kill switch. The panel also refuses to add or resume torrents unless the tunnel reports connected, and re-applies the stored on/off choice every 10 seconds. |
| A compromised panel can't steal the VPN key | gluetun's control server uses a `config.toml` role that allows only `GET/PUT /v1/vpn/status` and `GET /v1/publicip/ip`. The file is generated at start-up from `GLUETUN_API_KEY` by a one-shot container. Everything else, including `/v1/vpn/settings`, returns 401. |
| Least privilege | Every container: `cap_drop: [ALL]` plus only the capabilities it demonstrably needs, `no-new-privileges`, memory limits, log rotation. qBittorrent and the panel run unprivileged; the panel's root filesystem is read-only. |
| No path to the host | The Docker socket is never mounted. Only the media and data folders are. Jellyfin gets the library read-only. |
| Strong panel auth | Single admin password hashed with argon2id (stored in a `$`-free format that is safe in `.env`). Stateless HMAC-signed session cookie: HttpOnly, SameSite=Strict, `Secure` when `SLYNK_COOKIE_SECURE=true`. CSRF token on every state-changing request plus an Origin check. 5 failed logins per 15 minutes per address. |
| No script injection | Strict CSP (`default-src 'self'`, no inline script or style). The UI builds DOM with text nodes; no `innerHTML` for data. |
| Files stay where they should | Library listing, streaming and deletion use `os.Root`, so `..` and symlinks can't leave the media folder, and deletion never follows a symlink. |
| Risky downloads are skipped | qBittorrent's excluded-file-names list is enforced by the panel on every start: `exe, bat, cmd, scr, msi, js, vbs, lnk, ps1, sh, apk, dmg, jar, com, pif, hta, reg`. Autorun is forced off. |
| Secrets stay secret | Only in `.env` (`chmod 600`, git-ignored). Never logged. The repo is scanned with gitleaks in CI. |

## What you must do

1. **Bind carefully.** Ports published by Docker bypass `ufw` and `firewalld`. Keep `SLYNK_BIND` and `JELLYFIN_BIND` on `127.0.0.1` or a private (Tailscale / LAN) address. Never `0.0.0.0` on a machine reachable from the internet.
2. **Use HTTPS if the panel leaves your machine.** On a trusted private network such as Tailscale this is optional; otherwise put a TLS proxy in front and set `SLYNK_COOKIE_SECURE=true`.
3. **Mount the media disk `noexec,nosuid,nodev`** if you can (an `/etc/fstab` option or a dedicated partition). Compose can't set this on bind mounts. It means a downloaded file can never be executed even if something else fails.
4. **Keep images updated.** Dependabot proposes updates to pinned tags; re-pull regularly.
5. **Don't expose qBittorrent.** It isn't published and doesn't need to be.

## Known limits

- Slynk can't make an illegal or malicious file safe. Extension blocking is a first filter. Every finished download is also scanned with ClamAV and anything it flags is moved to quarantine, but no antivirus catches everything, and video files are skipped (players read them as data and never run them).
- A `.torrent` URL is fetched by qBittorrent from inside the VPN network, so it can't reach your LAN. Only `http`/`https` is allowed and literal private, loopback and link-local IP addresses are refused. Slynk doesn't resolve host names, so a name that points at an internal address isn't blocked; from inside the VPN network that can only reach the other containers on the Docker network. Only the signed-in admin can submit URLs.
- A VPN provider can see that you use their service. That's inherent.
