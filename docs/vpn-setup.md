# VPN setup

Slynk uses [gluetun](https://github.com/qdm12/gluetun) for the tunnel and kill switch, so it supports every provider gluetun does. WireGuard is recommended (faster and lighter than OpenVPN).

All VPN settings live in `.env`. **Never share it or commit it.**

## NordVPN (NordLynx / WireGuard)

NordVPN doesn't show your WireGuard key in its app. You can get it once with an access token:

1. In your Nord Account → **Services → NordVPN → Manual setup**, generate an **access token**.
2. Fetch your NordLynx private key with that token (the token is a credential: treat it like a password and revoke it afterwards if you like):
   ```bash
   curl -s -u token:<YOUR_ACCESS_TOKEN> https://api.nordvpn.com/v1/users/services/credentials | python3 -c 'import sys,json; print(json.load(sys.stdin)["nordlynx_private_key"])'
   ```
3. In `.env`:
   ```
   VPN_SERVICE_PROVIDER=nordvpn
   VPN_TYPE=wireguard
   WIREGUARD_PRIVATE_KEY=<the key>
   SERVER_COUNTRIES=Netherlands     # optional
   ```

Never enter your Nord account password anywhere in Slynk. It is never needed.

## Mullvad

```
VPN_SERVICE_PROVIDER=mullvad
VPN_TYPE=wireguard
WIREGUARD_PRIVATE_KEY=<from your Mullvad WireGuard config>
```
Mullvad also needs `WIREGUARD_ADDRESSES` (the `Address =` line, e.g. `10.x.x.x/32`). Add it to the `gluetun` service environment in a `docker-compose.override.yml`.

## Any other provider

See the [gluetun wiki](https://github.com/qdm12/gluetun-wiki/tree/main/setup/providers) for your provider's variable names. Anything gluetun reads from its environment can be added to a `docker-compose.override.yml`:

```yaml
services:
  gluetun:
    environment:
      WIREGUARD_ADDRESSES: 10.x.x.x/32
```

OpenVPN works too (`VPN_TYPE=openvpn`, plus `OPENVPN_USER` and `OPENVPN_PASSWORD`).

## Checking that it works

1. Open the panel and flip the **VPN switch** on. The shield should say *Protected* and show an address that isn't your home address.
2. Compare with `curl https://ifconfig.me` from the host: they should differ.
3. With the VPN **off**, the panel pauses torrents and refuses to add new ones. That's the design.

## Good to know

- The panel's switch stops and starts the *tunnel*, not the containers, so your settings and torrents stay put.
- If gluetun is restarted, qBittorrent restarts itself shortly after to rejoin it. This is automatic.
- Port forwarding isn't enabled by default. If your provider supports it, configure it through gluetun's own settings.
