#!/usr/bin/env bash
set -euo pipefail

ENV_FILE="${ENV_FILE:-/etc/soft-candy/.env.release}"
BACKUP_DIR="${BACKUP_DIR:-/var/backups/soft-candy}"
TS="$(date +%Y%m%d-%H%M%S)"

set -a
# shellcheck disable=SC1090
source "$ENV_FILE"
set +a

UPLOAD_DIR="${UPLOAD_DIR:-/opt/soft-candy/uploads}"
DEST="$BACKUP_DIR/$TS"
mkdir -p "$DEST"

pg_dump "$DATABASE_URL" | gzip > "$DEST/db.sql.gz"

if [ -d "$UPLOAD_DIR" ]; then
  tar -czf "$DEST/uploads.tar.gz" -C "$(dirname "$UPLOAD_DIR")" "$(basename "$UPLOAD_DIR")"
fi

find "$BACKUP_DIR" -type f -mtime +30 -delete
echo "Backup written to $DEST"
