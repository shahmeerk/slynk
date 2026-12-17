# Changelog

All notable changes are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses [semantic versioning](https://semver.org/).

## [Unreleased]

First public version.

### Added
- Slynk panel (Go, ~10 MB image): add magnet links, `.torrent` URLs and files; live downloads with pause, resume and remove; the VPN switch; library with posters, preview, Watch on TV and Delete for good; disk guard; single-admin sign-in.
- Hardened Docker Compose stack: gluetun, qBittorrent (inside the VPN namespace), Jellyfin, panel; optional ClamAV and hardware transcoding overlays.
- gluetun control-server lock-down so the panel can never read the VPN key.
- qBittorrent settings enforced by the panel on every start (risky extensions skipped, autorun off, interface bound to the tunnel, connection and speed limits).
- Watchdog that restarts qBittorrent if its VPN container is recreated.
- Light and dark themes, mobile layout, WCAG AA contrast, Slynk branding and icons.
- Library shows each title's resolution, HDR type and best audio track (Atmos, DTS:X, TrueHD…), from Jellyfin. With `PLAYER=firetv` it also says what plays untouched on a Fire TV Stick and what gets converted.
- LEGAL.md (acceptable use, no-content policy, no warranty) and a short notice on the sign-in screen.
- Test suite: Go unit and API tests, Playwright and axe browser tests, real-service dev stack.
