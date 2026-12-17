#!/usr/bin/with-contenv sh
# Runs inside the qBittorrent container before the app starts (linuxserver "custom-cont-init.d").
# It makes the WebUI credentials follow the QBT_USERNAME / QBT_PASSWORD you set in .env and turns off
# anything that could run programs or skip the login. Everything else is configured by the Slynk panel.
set -eu

CONF_DIR="/config/qBittorrent"
CONF="$CONF_DIR/qBittorrent.conf"
mkdir -p "$CONF_DIR"

if [ -z "${QBT_PASSWORD:-}" ]; then
  echo "[slynk] QBT_PASSWORD is not set; refusing to start qBittorrent with a default password" >&2
  exit 1
fi

python3 - "$CONF" <<'PY'
import base64, hashlib, os, sys

path = sys.argv[1]
user = os.environ.get("QBT_USERNAME", "slynk")
salt = os.urandom(16)
key = hashlib.pbkdf2_hmac("sha512", os.environ["QBT_PASSWORD"].encode(), salt, 100000, dklen=64)
verifier = "@ByteArray(%s:%s)" % (base64.b64encode(salt).decode(), base64.b64encode(key).decode())

wanted = {
    "Preferences": {
        "WebUI\\Username": user,
        "WebUI\\Password_PBKDF2": '"%s"' % verifier,
        "WebUI\\LocalHostAuth": "true",
        "WebUI\\AuthSubnetWhitelistEnabled": "false",
        "WebUI\\CSRFProtection": "true",
        "WebUI\\ClickjackingProtection": "true",
        "WebUI\\HostHeaderValidation": "false",  # reached as gluetun:8080 from the panel
        "WebUI\\ServerDomains": "*",
    },
    "AutoRun": {"enabled": "false", "program": ""},
    **({"BitTorrent": {"Session\\DHTEnabled": "false", "Session\\PeXEnabled": "false", "Session\\LSDEnabled": "false"}} if os.environ.get("QBT_OFFLINE") == "1" else {}),
    "LegalNotice": {"Accepted": "true"},
}

lines = open(path, encoding="utf-8").read().splitlines() if os.path.exists(path) else []
out, section, seen = [], None, {s: set() for s in wanted}

def flush_missing(sec):
    for k, v in wanted.get(sec, {}).items():
        if k not in seen[sec]:
            out.append("%s=%s" % (k, v))

for line in lines:
    s = line.strip()
    if s.startswith("[") and s.endswith("]"):
        if section in wanted:
            flush_missing(section)
        section = s[1:-1]
        out.append(line)
        continue
    if section in wanted and "=" in s:
        k = s.split("=", 1)[0]
        if k in wanted[section]:
            out.append("%s=%s" % (k, wanted[section][k]))
            seen[section].add(k)
            continue
    out.append(line)
if section in wanted:
    flush_missing(section)
for sec, kv in wanted.items():
    if sec not in [l.strip()[1:-1] for l in lines if l.strip().startswith("[")]:
        out += ["", "[%s]" % sec] + ["%s=%s" % (k, v) for k, v in kv.items()]
open(path, "w", encoding="utf-8").write("\n".join(out) + "\n")
PY
chmod 600 "$CONF" 2>/dev/null || true
echo "[slynk] qBittorrent WebUI credentials applied"
