#!/bin/sh
# Started by launchd every night. Output goes to data/backup.log.
set -eu
cd "$(dirname "$0")/.."
PATH="/opt/homebrew/bin:/usr/local/bin:$PATH" # rclone from Homebrew
COOKY_BIN=./bin/cooky-service # bin/cooky may be missing or half built
BACKUP_TRIES=10
export PATH COOKY_BIN BACKUP_TRIES
date '+%Y-%m-%d %H:%M:%S backup'
if ! ./scripts/backup.sh; then
  echo "the backup failed"
  osascript -e 'display notification "The backup failed. Look at data/backup.log." with title "Kitchen Hub"' || true
  exit 1
fi
