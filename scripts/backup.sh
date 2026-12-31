#!/bin/sh
# Snapshots the database and copies backups, photos, videos and memories to the rclone remote.
# Without RCLONE_REMOTE it only writes the snapshot. "make laptop-start" and the Raspberry Pi run this every night.
# What the caller sets wins over .env: DATA_DIR=./data-dev RCLONE_REMOTE= make backup
set -eu
cd "$(dirname "$0")/.."
given=$(export -p)
if [ -f .env ]; then set -a; . ./.env; set +a; fi
eval "$given"
data="${DATA_DIR:-./data}"

"${COOKY_BIN:-./bin/cooky}" backup
if [ -z "${RCLONE_REMOTE:-}" ]; then
  echo "saved on this computer only; to upload it, set RCLONE_REMOTE in .env, for example gdrive:kitchen-hub"
  exit 0
fi
# The journal stays on this computer: it has private talk in it, and photos. So this is a list, and never the whole folder.
# "copy" never deletes on the remote, so a local mistake cannot wipe the backups.
upload() {
  for dir in backups uploads media memories exams; do
    [ ! -d "$data/$dir" ] || rclone copy "$data/$dir" "$RCLONE_REMOTE/$dir" || return 1
  done
}
# The nightly jobs try for a few minutes, because a computer that has just woken up has no network yet.
# "rclone --retries" does not help there: without a network, rclone gives up before the first try.
tries="${BACKUP_TRIES:-1}"
until upload; do
  tries=$((tries - 1))
  if [ "$tries" -le 0 ]; then
    echo "the upload failed; the snapshot is only on this computer" >&2
    exit 1
  fi
  echo "trying the upload again in 30 seconds"
  sleep 30
done
echo "uploaded to $RCLONE_REMOTE"
