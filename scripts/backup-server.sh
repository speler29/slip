#!/usr/bin/env bash
# Create a consistent Slip application backup on the host.
# Designed so Restic (or other host backup tools) can pick up /data/backups.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

if [[ -f .env ]]; then
  # shellcheck disable=SC1091
  set -a
  source .env
  set +a
fi

DATA_DIR="${SLIP_DATA_DIR:-./data}"
OUT="${1:-}"

if docker compose ps --status running 2>/dev/null | grep -q slipd; then
  if [[ -n "$OUT" ]]; then
    docker compose exec -T slipd slipd backup --output "$OUT"
  else
    docker compose exec -T slipd slipd backup
  fi
else
  echo "slipd is not running; refusing to backup inconsistent live DB without container lock" >&2
  exit 1
fi

echo "Application backup complete under ${DATA_DIR}/backups (unless custom --output)."
