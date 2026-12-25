#!/bin/sh
# Snapshots the database and copies backups and photos to the rclone remote.
# Cron example (daily at 03:30):
#   30 3 * * * cd /path/to/cooky && ./scripts/backup.sh >> data/backup.log 2>&1
set -eu
cd "$(dirname "$0")/.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
data="${DATA_DIR:-./data}"
: "${RCLONE_REMOTE:?set RCLONE_REMOTE in .env, for example gdrive:kitchen-hub}"

./bin/cooky backup
# "copy" never deletes on the remote, so a local mistake cannot wipe the backups.
for dir in backups uploads memories; do
  if [ -d "$data/$dir" ]; then rclone copy "$data/$dir" "$RCLONE_REMOTE/$dir"; fi
done
