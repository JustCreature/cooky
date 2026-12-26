#!/bin/sh
# Started by launchd every night. Output goes to data/backup.log.
set -eu
cd "$(dirname "$0")/.."
PATH="/opt/homebrew/bin:/usr/local/bin:$PATH" # rclone from Homebrew
# The copy that the service runs: a newer bin/cooky from development would migrate the live database.
COOKY_BIN=./bin/cooky-service
export PATH COOKY_BIN
date '+%Y-%m-%d %H:%M:%S backup'
if ! ./scripts/backup.sh; then
  echo "the backup failed"
  osascript -e 'display notification "The backup failed. Look at data/backup.log." with title "Kitchen Hub"' || true
  exit 1
fi
