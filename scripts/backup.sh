#!/bin/sh
# Snapshots the database and copies backups, photos and memories to the rclone remote.
# Without RCLONE_REMOTE it only writes the snapshot. "make laptop-start" and the Raspberry Pi run this every night.
set -eu
cd "$(dirname "$0")/.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
data="${DATA_DIR:-./data}"

"${COOKY_BIN:-./bin/cooky}" backup
if [ -z "${RCLONE_REMOTE:-}" ]; then
  echo "saved on this computer only; to upload it, set RCLONE_REMOTE in .env, for example gdrive:kitchen-hub"
  exit 0
fi
# "copy" never deletes on the remote, so a local mistake cannot wipe the backups.
for dir in backups uploads memories; do
  if [ -d "$data/$dir" ]; then rclone copy "$data/$dir" "$RCLONE_REMOTE/$dir"; fi
done
echo "uploaded to $RCLONE_REMOTE"
