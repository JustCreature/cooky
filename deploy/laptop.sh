#!/bin/sh
# Runs Kitchen Hub in the background on a Mac: launchd starts it at login and after a crash.
# usage: deploy/laptop.sh start|stop
set -eu
cd "$(dirname "$0")/.."
root=$(pwd)
label="${COOKY_LABEL:-com.justcreature.cooky}" # another name allows a second copy, for tests
plist="$HOME/Library/LaunchAgents/$label.plist"
domain="gui/$(id -u)"

stop() {
  launchctl bootout "$domain/$label" 2>/dev/null || true
  # bootout returns before the app has closed the database
  for _ in 1 2 3 4 5 6 7 8 9 10; do
    launchctl print "$domain/$label" >/dev/null 2>&1 || return 0
    sleep 1
  done
}

case "${1:-}" in
stop)
  stop
  rm -f "$plist"
  echo "stopped; the data stays in $root/data"
  ;;
start)
  stop
  mkdir -p "$HOME/Library/LaunchAgents" data
  cp bin/cooky bin/cooky-service # so that "make build" does not touch the running app
  cat > "$plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>$label</string>
  <key>WorkingDirectory</key><string>$root</string>
  <key>ProgramArguments</key>
  <array><string>$root/deploy/laptop-run.sh</string></array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>$root/data/service.log</string>
  <key>StandardErrorPath</key><string>$root/data/service.log</string>
</dict>
</plist>
PLIST
  launchctl bootstrap "$domain" "$plist"
  echo "running; the log is in $root/data/service.log"
  ;;
*)
  echo "usage: $0 start|stop" >&2
  exit 2
  ;;
esac
