#!/bin/sh
# Copies the app to a Raspberry Pi over SSH and installs it there.
# usage: deploy/deploy-pi.sh pi@raspberrypi.local
set -eu
target="${1:?usage: make deploy-pi PI=pi@raspberrypi.local}"
cd "$(dirname "$0")/.."
dir=$(ssh "$target" 'test "$(uname -m)" = aarch64 || { echo "this needs a 64-bit system" >&2; exit 1; }; mktemp -d')
# When something fails or someone presses Ctrl-C, do not leave the files behind.
clean() {
  ssh -o ConnectTimeout=10 "$target" "rm -rf '$dir'" || echo "could not remove $dir on the Pi" >&2
}
trap clean EXIT
trap 'exit 130' HUP INT TERM
scp -q bin/cooky-arm64 deploy/install-pi.sh deploy/cooky.service deploy/cooky-backup.service deploy/cooky-backup.timer \
  scripts/backup.sh "$target:$dir/"
scp -q .env.example "$target:$dir/env.example"
ssh -t "$target" "sudo sh '$dir/install-pi.sh' && rm -rf '$dir'"
trap - EXIT
