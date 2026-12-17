#!/usr/bin/env bash
# Creates a ready-to-use .env: copies .env.example, generates every secret, asks for your panel password
# and hashes it. Nothing leaves your machine. Run it from the repo root:  ./scripts/setup.sh
set -euo pipefail
cd "$(dirname "$0")/.."

[ -e .env ] && { echo ".env already exists. Move it away first if you want to start over." >&2; exit 1; }
command -v docker >/dev/null || { echo "Docker is required: https://docs.docker.com/engine/install/" >&2; exit 1; }
command -v openssl >/dev/null || { echo "openssl is required to generate secrets." >&2; exit 1; }

set_var() { # set_var NAME VALUE   (values here never contain | or newlines)
  local tmp; tmp=$(mktemp)
  awk -v k="$1" -v v="$2" 'BEGIN{FS=OFS="="} $1==k {print k "=" v; next} {print}' .env >"$tmp" && cat "$tmp" >.env
  rm -f "$tmp"
}

umask 077
cp .env.example .env
chmod 600 .env

set_var PUID "$(id -u)"
set_var PGID "$(id -g)"
set_var GLUETUN_API_KEY "$(openssl rand -hex 24)"
set_var QBT_PASSWORD "$(openssl rand -hex 24)"
set_var SLYNK_SESSION_SECRET "$(openssl rand -hex 32)"

# Folders for the containers that run as you. If Docker created them, they'd belong to root and those
# containers couldn't write to them.
mkdir -p data/slynk data/scan data/clamav data/jellyfin/config data/jellyfin/cache

echo "Building the panel and scanner images (a few minutes the first time)…"
docker compose build slynk scanner >/dev/null

echo
hash=$(docker run --rm -it --entrypoint /slynk "${SLYNK_IMAGE:-slynk:local}" hashpw | tr -d '\r')
set_var SLYNK_PASSWORD_HASH "$hash"

cat <<'MSG'

Done. A private .env was created (permissions 600). Still to do by hand:
  1. Open .env and set WIREGUARD_PRIVATE_KEY (and VPN_SERVICE_PROVIDER if you don't use NordVPN): docs/vpn-setup.md
  2. Set SLYNK_BIND / JELLYFIN_BIND to the address you'll browse to (default: this machine only).
  3. docker compose up -d
  4. Open Jellyfin once, create its admin user and a Movies/TV/Other library, then create an API key and
     put it in .env as JELLYFIN_API_KEY: docs/install.md
MSG
