#!/usr/bin/env bash
# Nightly updater: pull main, rebuild whatever changed, restart services.
#
# - Only fast-forwards; never discards local changes.
# - Rebuilds a component when its sources differ from the last successful
#   build, so a failed build is retried on the next run.
# - New builds are swapped in only once complete, and binaries are rolled back
#   if the restarted service is not healthy.
#
# Installed into the user's crontab by deployment/install-maintenance.sh.
set -uo pipefail

REPO=${BIRDNET_DIR:-$(cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")/../.." && pwd)}
BRANCH=${BIRDNET_BRANCH:-main}
HEALTH_URL=${BIRDNET_HEALTH_URL:-http://127.0.0.1:8080/api/health}
RETRY_DELAY=${BIRDNET_RETRY_DELAY:-60}
SETTLE=${BIRDNET_SETTLE:-10}
FAILED=0

log() { echo "$(date '+%F %T') $*"; }
fail() { log "ERROR: $*"; FAILED=1; }

# Identifies the committed sources of a component
source_id() {
  local path
  for path in "$@"; do git rev-parse "HEAD:$path" || return 1; done | sha256sum | cut -d' ' -f1
}

needs_build() { # <name> <output> <source id>
  [ ! -e "$2" ] || [ "$(cat "bin/.built-$1" 2>/dev/null)" != "$3" ]
}

update_code() {
  local current attempt
  current=$(git symbolic-ref --short -q HEAD)
  if [ "$current" != "$BRANCH" ]; then
    fail "on branch '${current:-detached}', not '$BRANCH'; not updating code"
    return
  fi
  for attempt in 1 2 3; do
    if git fetch --quiet origin "$BRANCH"; then
      git merge --ff-only FETCH_HEAD || fail "cannot fast-forward to origin/$BRANCH"
      return
    fi
    log "fetch attempt $attempt failed"
    [ "$attempt" -eq 3 ] || sleep "$RETRY_DELAY"
  done
  fail "could not reach origin"
}

api_healthy() {
  local i
  for ((i = 0; i < SETTLE; i++)); do
    sleep 1
    curl -fsS -m 3 -o /dev/null "$HEALTH_URL" 2>/dev/null && return 0
  done
  return 1
}

# Restart=always hides crashes behind "active", so require the same process
# to survive the settle period.
recording_healthy() { # <unit>
  local pid
  sleep 1
  pid=$(systemctl show -p MainPID --value "$1")
  sleep "$SETTLE"
  systemctl is-active --quiet "$1" && [ "$(systemctl show -p MainPID --value "$1")" = "$pid" ]
}

restart() { sudo -n systemctl restart "$@"; }

build_go() { # <binary> <package>
  log "building $1"
  if nice -n 10 go build -ldflags="-s -w" -o "bin/$1.new" "$2"; then
    [ ! -e "bin/$1" ] || cp -p "bin/$1" "bin/$1.prev"
    mv -f "bin/$1.new" "bin/$1"
  else
    rm -f "bin/$1.new"
    fail "$1 build failed; keeping the current version"
    return 1
  fi
}

rollback() { # <binary>
  if [ -e "bin/$1.prev" ]; then
    cp -p "bin/$1.prev" "bin/$1.new" && mv -f "bin/$1.new" "bin/$1"
    fail "$1 was unhealthy after the update; rolled back"
  else
    fail "$1 is unhealthy and there is no previous version"
  fi
}

update_server() {
  local id
  id=$(source_id cmd internal go.mod go.sum) || { fail "cannot read server sources"; return; }
  needs_build server bin/birdnet-server "$id" || return 0
  build_go birdnet-server ./cmd/server || return
  if restart birdnet-api && api_healthy; then
    echo "$id" > bin/.built-server
    log "birdnet-server updated"
  else
    rollback birdnet-server
    restart birdnet-api
  fi
}

update_web() {
  local id
  id=$(source_id web) || { fail "cannot read web sources"; return; }
  needs_build web web/dist/index.html "$id" || return 0
  log "building web"
  rm -rf web/dist.new
  if (cd web && nice -n 10 npm ci --no-audit --no-fund &&
      nice -n 10 npm run build -- --outDir dist.new) && [ -s web/dist.new/index.html ]; then
    rm -rf web/dist.prev
    [ ! -e web/dist ] || mv web/dist web/dist.prev
    mv web/dist.new web/dist
    echo "$id" > bin/.built-web
    log "web updated"
  else
    rm -rf web/dist.new
    fail "web build failed; keeping the current version"
  fi
}

# Recording and analysis restart on every run, as the previous cron job intended.
update_recording() {
  local id unit built=0
  local units=()
  for unit in birdnet-recording birdnet-custom-recording; do
    if systemctl is-enabled --quiet "$unit" 2>/dev/null; then units+=("$unit"); fi
  done
  id=$(source_id cmd internal go.mod go.sum) || { fail "cannot read recording sources"; return; }
  if needs_build recording bin/birdnet-recording "$id"; then
    build_go birdnet-recording ./cmd/birdnet-recording && built=1
  fi
  restart birdnet_analysis || fail "could not restart birdnet_analysis"
  for unit in "${units[@]}"; do
    if restart "$unit" && recording_healthy "$unit"; then continue; fi
    if [ "$built" -eq 1 ]; then
      rollback birdnet-recording
      restart "$unit"
      return
    fi
    fail "$unit is not healthy"
  done
  if [ "$built" -eq 1 ]; then
    echo "$id" > bin/.built-recording
    log "birdnet-recording updated"
  fi
}

main() {
  cd "$REPO" || exit 1
  mkdir -p bin
  exec 9> bin/.auto-update.lock
  flock -n 9 || { log "another update is running"; exit 1; }
  log "update started at $(git rev-parse --short HEAD)"
  update_code
  update_server
  update_web
  update_recording
  log "update finished at $(git rev-parse --short HEAD), $([ "$FAILED" -eq 0 ] && echo ok || echo 'WITH ERRORS')"
  exit "$FAILED"
}

main "$@"
