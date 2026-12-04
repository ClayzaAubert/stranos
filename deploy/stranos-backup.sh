#!/bin/sh
# Stranos daily database backup. Installed as /usr/local/bin/stranos-backup.
set -eu

BACKUP_DIR="${BACKUP_DIR:-/var/backups/stranos}"
KEEP_DAYS="${KEEP_DAYS:-7}"
STAMP=$(date -u +%Y-%m-%d)
TARGET="$BACKUP_DIR/stranos-$STAMP.sql.gz"

mkdir -p "$BACKUP_DIR"
chmod 0700 "$BACKUP_DIR"

mariadb-dump --single-transaction --routines --default-character-set=utf8mb4 \
  stranos | gzip -c > "$TARGET.tmp"
mv "$TARGET.tmp" "$TARGET"
chmod 0600 "$TARGET"

find "$BACKUP_DIR" -name 'stranos-*.sql.gz' -type f -mtime "+$KEEP_DAYS" -delete

echo "backup written: $TARGET"
