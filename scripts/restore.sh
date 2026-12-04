#!/bin/sh
# ObservePilot restore — counterpart of scripts/backup.sh.
#   scripts/restore.sh /backups/observepilot-2026-01-01
# Stop the Platform API before restoring PostgreSQL.
set -eu
SRC="${1:?usage: restore.sh <backup-dir>}"
PG_DSN="${PG_DSN:-postgres://observepilot:observepilot@localhost:5432/observepilot?sslmode=disable}"

echo "==> PostgreSQL (clean restore)"
pg_restore --clean --if-exists --no-owner --dbname="$PG_DSN" "$SRC/postgres.dump"

if [ -n "${VMBACKUP_DST:-}" ] && command -v vmrestore >/dev/null 2>&1; then
  echo "==> VictoriaMetrics (stop VictoriaMetrics first)"
  vmrestore -src="$VMBACKUP_DST" -storageDataPath="${VM_STORAGE:-/storage}"
fi

if [ -f "$SRC/loki.tar.gz" ] && [ -n "${LOKI_VOLUME:-}" ]; then
  echo "==> Loki volume $LOKI_VOLUME (stop Loki first)"
  docker run --rm -v "$LOKI_VOLUME":/data -v "$(cd "$SRC" && pwd)":/backup alpine sh -c 'rm -rf /data/* && tar -xzf /backup/loki.tar.gz -C /data'
fi
echo "Restore complete. Start the Platform API; migrations run automatically."
