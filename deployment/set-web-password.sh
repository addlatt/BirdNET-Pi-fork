#!/usr/bin/env bash
# Set, change or remove the web app password (username: birdnet).
# Viewing birds stays open. The password is needed to change or control
# anything and to open settings, logs, diagnostics or the web terminal.
# Run on the Pi:
#   bash ~/BirdNET-Pi/deployment/set-web-password.sh            # set or change
#   bash ~/BirdNET-Pi/deployment/set-web-password.sh --remove
set -euo pipefail

SITE=/etc/caddy/Caddyfile
AUTH=/etc/caddy/birdnet-auth.caddy
IMPORT="import $AUTH*" # the * makes a missing file (no password) valid

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

if [ "${1:-}" != --remove ]; then
  read -rsp "New password: " password; echo
  read -rsp "Repeat password: " repeat; echo
  [ "$password" = "$repeat" ] || { echo "Passwords do not match." >&2; exit 1; }
  [ "${#password}" -ge 8 ] || { echo "Use at least 8 characters." >&2; exit 1; }
  # Passed on stdin so it never appears in the process list
  hash=$(printf '%s\n' "$password" | caddy hash-password)
  cat > "$tmp/auth" <<CONF
# Managed by deployment/set-web-password.sh
@birdnet_changes not method GET HEAD OPTIONS
@birdnet_private path /terminal* /legacy* /adminer* /settings* /advanced-settings* /services* /backup* /api/settings* /api/services* /api/diagnostics* /api/logs* /api/tasks* /api/backup* /ws/logs*
basic_auth @birdnet_changes {
	birdnet $hash
}
basic_auth @birdnet_private {
	birdnet $hash
}
CONF
fi

# Keep the current files so a bad config can be undone
cp "$SITE" "$tmp/site.old"
sudo cat "$AUTH" > "$tmp/auth.old" 2>/dev/null || rm -f "$tmp/auth.old"
restore() {
  sudo install -m 644 "$tmp/site.old" "$SITE"
  if [ -e "$tmp/auth.old" ]; then sudo install -m 640 -g caddy "$tmp/auth.old" "$AUTH"; else sudo rm -f "$AUTH"; fi
  echo "The new configuration was rejected; nothing was changed." >&2
  exit 1
}

if [ -e "$tmp/auth" ]; then sudo install -m 640 -g caddy "$tmp/auth" "$AUTH"; else sudo rm -f "$AUTH"; fi
if ! grep -qF "$IMPORT" "$SITE"; then
  awk -v line="	$IMPORT" '{ print } !done && /^http:\/\/.*\{/ { print line; done = 1 }' "$tmp/site.old" > "$tmp/site"
  grep -qF "$IMPORT" "$tmp/site" || { echo "No http:// site found in $SITE" >&2; restore; }
  sudo install -m 644 "$tmp/site" "$SITE"
fi
sudo caddy validate --adapter caddyfile --config "$SITE" > "$tmp/log" 2>&1 || { tail -3 "$tmp/log" >&2; restore; }
sudo systemctl reload caddy || restore

if [ -e "$tmp/auth" ]; then echo "Password set. The username is: birdnet"; else echo "Password removed."; fi
