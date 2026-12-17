#!/bin/sh
set -eu
mkdir -p /tmp/owafs-tls
cp /tls/server.crt /tls/server.key /tls/pg_hba.conf /tmp/owafs-tls/
chown -R postgres:postgres /tmp/owafs-tls
chmod 700 /tmp/owafs-tls
chmod 600 /tmp/owafs-tls/server.key
exec /usr/local/bin/docker-entrypoint.sh "$@"
