#!/usr/bin/env bash
set -euo pipefail
umask 077
: "${OWAFS_BACKUP_RECIPIENT:?Set an age recipient}"
: "${OWAFS_BACKUP_DIR:?Set the backup directory}"
command -v age >/dev/null
mkdir -p "$OWAFS_BACKUP_DIR"
work=$(mktemp -d "$OWAFS_BACKUP_DIR/.backup-XXXXXXXX")
trap 'rm -f "$work/database.dump.age" "$work/media.tar.age"; rmdir "$work"' EXIT
stamp=$(date -u +%Y%m%dT%H%M%SZ)
target="$OWAFS_BACKUP_DIR/owafs-$stamp.age"
test ! -e "$target"
media_target="$target.media.tar.age"
test ! -e "$media_target"
docker compose exec -T postgres sh -c 'PGPASSWORD="$POSTGRES_PASSWORD" pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" --format=custom --no-owner --no-acl' |
  age -r "$OWAFS_BACKUP_RECIPIENT" -o "$work/database.dump.age"
docker compose exec -T gateway tar -C /var/lib/owafs/media -cf - . |
  age -r "$OWAFS_BACKUP_RECIPIENT" -o "$work/media.tar.age"
mv "$work/media.tar.age" "$media_target"
mv "$work/database.dump.age" "$target"
printf 'Backup encrypted: %s\n' "$target"
