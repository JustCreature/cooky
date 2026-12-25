#!/bin/sh
# Started by launchd. Reads .env and keeps the Mac awake while it is plugged in.
set -eu
cd "$(dirname "$0")/.."
PATH="/opt/homebrew/bin:/usr/local/bin:$PATH" # yt-dlp from Homebrew
export PATH
if [ -f .env ]; then set -a; . ./.env; set +a; fi
/usr/bin/caffeinate -s -w $$ &
exec ./bin/cooky-service
