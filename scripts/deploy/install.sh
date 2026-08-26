#!/usr/bin/env bash
set -euo pipefail

BIN="${1:-dist/soft-candy}"
if [ ! -f "$BIN" ]; then
  echo "Usage: sudo bash scripts/deploy/install.sh /path/to/soft-candy" >&2
  exit 1
fi

id -u softcandy >/dev/null 2>&1 || useradd --system --home /opt/soft-candy --shell /usr/sbin/nologin softcandy

install -d -m 0750 /opt/soft-candy
install -d -m 0750 /etc/soft-candy
install -m 0755 "$BIN" /opt/soft-candy/soft-candy
install -m 0755 scripts/deploy/backup.sh /opt/soft-candy/backup.sh
install -m 0644 scripts/deploy/soft-candy.service /etc/systemd/system/soft-candy.service
install -m 0644 scripts/deploy/nginx-soft-candy.conf /etc/nginx/conf.d/soft-candy.conf

if [ ! -f /etc/soft-candy/.env.release ]; then
  install -m 0640 .env.example /etc/soft-candy/.env.release
  echo "Created /etc/soft-candy/.env.release from .env.example; edit it before starting." >&2
fi

chown -R softcandy:softcandy /opt/soft-candy /etc/soft-candy
systemctl daemon-reload

echo "Installed. Next steps:"
echo "  1. edit /etc/soft-candy/.env.release"
echo "  2. sudo systemctl enable --now soft-candy"
echo "  3. configure certbot and uncomment HTTPS in /etc/nginx/conf.d/soft-candy.conf"
