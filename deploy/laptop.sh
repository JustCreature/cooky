#!/bin/sh
# Runs Kitchen Hub in the background on a Mac: launchd starts it at login and after a crash.
# A second job makes a backup every night.
# usage: deploy/laptop.sh start|stop
set -eu
cd "$(dirname "$0")/.."
root=$(pwd)
label="${COOKY_LABEL:-com.justcreature.cooky}" # another name allows a second copy, for tests
backup_label="$label.backup"
agents="$HOME/Library/LaunchAgents"
domain="gui/$(id -u)"

# remove LABEL: stops the job and forgets it.
remove() {
  rm -f "$agents/$1.plist"
  launchctl bootout "$domain/$1" 2>/dev/null || true
  # bootout returns before the app has closed the database, and launchd kills an app that takes too long.
  tries=30
  while launchctl print "$domain/$1" >/dev/null 2>&1; do
    tries=$((tries - 1))
    if [ "$tries" -eq 0 ]; then
      echo "the running copy does not stop; look at: launchctl print $domain/$1" >&2
      return 1
    fi
    sleep 1
  done
}

xml() { printf '%s' "$1" | sed 's/&/\&amp;/g; s/</\&lt;/g; s/>/\&gt;/g'; }

# add LABEL SCRIPT LOG WHEN: hands a script to launchd. WHEN is the part of the plist that says when it runs.
add() {
  mkdir -p "$agents" data
  root_xml=$(xml "$root")
  cat > "$agents/$1.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>$(xml "$1")</string>
  <key>WorkingDirectory</key><string>$root_xml</string>
  <key>ProgramArguments</key>
  <array><string>$root_xml/deploy/$2</string></array>
  $4
  <key>StandardOutPath</key><string>$root_xml/data/$3</string>
  <key>StandardErrorPath</key><string>$root_xml/data/$3</string>
</dict>
</plist>
PLIST
  launchctl bootstrap "$domain" "$agents/$1.plist"
}

case "${1:-}" in
stop)
  remove "$backup_label"
  remove "$label"
  echo "stopped, also the nightly backup; the data stays in $root/data"
  ;;
start)
  remove "$backup_label"
  remove "$label"
  cp bin/cooky bin/cooky-service # so that "make build" does not touch the running app
  add "$label" laptop-run.sh service.log "<key>RunAtLoad</key><true/><key>KeepAlive</key><true/>"
  if [ -f .env ]; then set -a; . ./.env; set +a; fi
  address="${ADDR:-127.0.0.1:8080}"
  case "$address" in
  :* | 0.0.0.0:* | "[::]:"*) address="127.0.0.1:${address##*:}" ;; # these mean "listen everywhere"
  esac
  address="http://$address"
  for _ in 1 2 3 4 5 6 7 8 9 10; do
    sleep 1
    # Ask for the name, because another app may answer on a port that is in use.
    if curl -s -m 2 "$address/api/openapi.yaml" | grep -q 'title: Kitchen Hub API'; then
      echo "running at $address; the log is in $root/data/service.log"
      # A Mac that sleeps at this time makes the backup when it wakes up.
      add "$backup_label" laptop-backup.sh backup.log \
        "<key>StartCalendarInterval</key><dict><key>Hour</key><integer>3</integer><key>Minute</key><integer>30</integer></dict>"
      echo "backup every night at 03:30 to ${RCLONE_REMOTE:-$root/data/backups only, because RCLONE_REMOTE is not set}"
      exit 0
    fi
  done
  tail -n 3 data/service.log >&2
  echo "the app did not start; if the address is in use, set another port with ADDR in .env" >&2
  remove "$label" || true
  exit 1
  ;;
*)
  echo "usage: $0 start|stop" >&2
  exit 2
  ;;
esac
