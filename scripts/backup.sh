#!/bin/sh
# ObservePilot backup (AGENTS.md Phase 9 "Backup and restore").
#   scripts/backup.sh /backups/observepilot-$(date +%F)
#
# Backs up:
#   1. PostgreSQL metadata (inventory, identities, config, alerts, audit) — pg_dump custom format
#   2. VictoriaMetrics — instant snapshot via /snapshot/create, copied with vmbackup
#   3. Loki — chunks/index live in object storage (S3/MinIO) in production: use
#      bucket versioning / replication; for filesystem mode the volume is archived.
#
# Environment:
#   PG_DSN        postgres://… (default: compose service)
#   VM_URL        http://victoriametrics:8428
#   VMBACKUP_DST  fs:///path or s3://bucket/path (optional, requires vmbackup)
#   LOKI_VOLUME   docker volume name for filesystem Loki (optional)
set -eu
DEST="${1:?usage: backup.sh <destination-dir>}"
PG_DSN="${PG_DSN:-postgres://observepilot:observepilot@localhost:5432/observepilot?sslmode=disable}"
VM_URL="${VM_URL:-http://localhost:8428}"
mkdir -p "$DEST"

echo "==> PostgreSQL"
pg_dump --format=custom --no-owner --dbname="$PG_DSN" --file="$DEST/postgres.dump"

echo "==> VictoriaMetrics snapshot"
SNAP=$(curl -fsS "$VM_URL/snapshot/create" | sed -n 's/.*"snapshot":"\([^"]*\)".*/\1/p')
echo "snapshot: $SNAP" | tee "$DEST/victoriametrics.snapshot"
if [ -n "${VMBACKUP_DST:-}" ] && command -v vmbackup >/dev/null 2>&1; then
  vmbackup -storageDataPath="${VM_STORAGE:-/storage}" -snapshotName="$SNAP" -dst="$VMBACKUP_DST"
  curl -fsS "$VM_URL/snapshot/delete?snapshot=$SNAP" >/dev/null
else
  echo "    vmbackup not run (set VMBACKUP_DST and install vmbackup to copy the snapshot)"
fi

if [ -n "${LOKI_VOLUME:-}" ]; then
  echo "==> Loki volume $LOKI_VOLUME"
  docker run --rm -v "$LOKI_VOLUME":/data:ro -v "$(cd "$DEST" && pwd)":/backup alpine tar -czf /backup/loki.tar.gz -C /data .
fi
echo "Backup written to $DEST"
