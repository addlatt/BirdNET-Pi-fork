#!/usr/bin/env bash
# Set up persistent logs, web app system controls and the nightly update job. Safe to re-run.
# Run on the Pi as the BirdNET user: bash ~/BirdNET-Pi/deployment/install-maintenance.sh
set -euo pipefail

REPO=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
LOG=/var/log/birdnet-update.log

echo "Enabling persistent logs (200 MB cap)..."
sudo install -D -m 644 "$REPO/deployment/journald-persistent.conf" \
  /etc/systemd/journald.conf.d/50-birdnet-persistent.conf
sudo mkdir -p /var/log/journal
sudo systemctl restart systemd-journald
sudo journalctl --flush

echo "Allowing the web server to control BirdNET services, power and the clock..."
sudo install -m 644 "$REPO"/deployment/birdnet-{enable,disable}@.service /etc/systemd/system/
for unit in birdnet-api birdnet-recording birdnet-custom-recording; do
  [ -e "/etc/systemd/system/$unit.service" ] || continue
  sed -e "s|%USER%|$(id -un)|g" -e "s|%HOME%|$HOME|g" -e "s|%UID%|$(id -u)|g" "$REPO/deployment/$unit.service" |
    sudo install -m 644 /dev/stdin "/etc/systemd/system/$unit.service"
done
sudo systemctl daemon-reload
sudo systemctl try-restart birdnet-api
sed "s/%USER%/$(id -un)/" "$REPO/deployment/birdnet-services.rules" |
  sudo install -D -m 644 /dev/stdin /etc/polkit-1/rules.d/50-birdnet-services.rules

echo "Installing the nightly update job..."
[ -e "$LOG" ] || sudo install -m 644 -o "$(id -un)" -g "$(id -gn)" /dev/null "$LOG"
{
  # Drop the job this replaces and any earlier copy of this one
  crontab -l 2>/dev/null | grep -vE 'BirdNET-Pi && git pull|^# Pull BirdNET-Pi updates|auto_update\.sh|^# BirdNET-Pi nightly update' || true
  echo "# BirdNET-Pi nightly update: pull, rebuild what changed, restart"
  echo "0 3 * * * $REPO/scripts/config/auto_update.sh >> $LOG 2>&1"
} | crontab -

echo "Done. Update log: $LOG"
