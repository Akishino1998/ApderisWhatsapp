#!/usr/bin/env bash
set -euo pipefail
: "${OWAFS_BACKUP_IDENTITY:?Set the age identity file}"
test "$#" -eq 1
test -f "$1"
command -v age >/dev/null
name="owafs-restore-$(date +%s)-$RANDOM"
cleanup() { docker rm -f -v "$name" >/dev/null 2>&1 || true; }
trap cleanup EXIT
start=$(date +%s)
# No network, host ports, gateway process, or production credentials.
docker run -d --name "$name" --network none -e POSTGRES_HOST_AUTH_METHOD=trust postgres:17-alpine >/dev/null
ready=0
for _ in $(seq 1 60); do
  if docker exec "$name" pg_isready -U postgres >/dev/null 2>&1; then ready=1; break; fi
  sleep 1
done
test "$ready" -eq 1
docker exec "$name" createdb -U postgres owafs_drill
age --decrypt -i "$OWAFS_BACKUP_IDENTITY" "$1" |
  docker exec -i "$name" pg_restore -U postgres -d owafs_drill --exit-on-error --no-owner --no-acl
docker exec "$name" psql -X -v ON_ERROR_STOP=1 -U postgres -d owafs_drill -c \
  "DO \$\$ BEGIN IF to_regclass('gateway.accounts') IS NULL OR to_regclass('gateway.messages') IS NULL OR to_regnamespace('whatsmeow') IS NULL THEN RAISE EXCEPTION 'Incomplete restore'; END IF; END \$\$;" >/dev/null
printf 'Restore drill complete in %ss\n' "$(( $(date +%s) - start ))"
