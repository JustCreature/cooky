#!/bin/sh
# Installs or updates Kitchen Hub on a Raspberry Pi. deploy-pi.sh copies it there and runs it as root.
set -eu
cd "$(dirname "$0")"
id cooky >/dev/null 2>&1 || useradd --system --home-dir /var/lib/cooky --shell /usr/sbin/nologin cooky
install -d /opt/cooky/bin /opt/cooky/scripts
install -d -m 0750 -o cooky -g cooky /var/lib/cooky
install -d -m 0700 /etc/cooky
if [ ! -f /etc/cooky/env ]; then
  # systemd sets DATA_DIR; an empty value here would win over it
  sed '/^DATA_DIR=/d' env.example > /etc/cooky/env
  chmod 600 /etc/cooky/env
fi
# Rename instead of overwriting, because the old version is still running.
install cooky-arm64 /opt/cooky/bin/cooky.new
mv /opt/cooky/bin/cooky.new /opt/cooky/bin/cooky
install backup.sh /opt/cooky/scripts/backup.sh
install -m 0644 cooky.service cooky-backup.service cooky-backup.timer /etc/systemd/system/
systemctl daemon-reload
systemctl enable cooky.service cooky-backup.timer
systemctl start cooky-backup.timer
systemctl restart cooky.service
echo "installed; settings are in /etc/cooky/env, the log is in: journalctl -u cooky"
