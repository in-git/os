#!/usr/bin/env bash
set -euo pipefail

APP_DIR="/opt/apps/web"
BACKUP_DIR="/tmp/web-backup"

echo "Preparing release..."
mkdir -p "$BACKUP_DIR"
ls -la "$APP_DIR"
echo "Done."
