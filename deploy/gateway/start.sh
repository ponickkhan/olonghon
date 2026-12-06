#!/bin/sh
set -eu
cd "$(dirname "$0")"
umask 077
if [ ! -f gateway.env ]; then
    tmp=$(mktemp ./gateway.env.XXXXXX)
    trap 'rm -f "$tmp"' EXIT
    for name in OLONGHON_GATEWAY_TOKEN OLONGHON_READ_TOKEN OLONGHON_PG_PASSWORD OLONGHON_PG_ADMIN_PASSWORD; do
        secret=$(openssl rand -hex 32)
        printf '%s=%s\n' "$name" "$secret" >> "$tmp"
    done
    # Publish only a complete file. Concurrent starts keep the first set of keys.
    ln "$tmp" gateway.env || test -f gateway.env
fi
docker compose --env-file gateway.env up --build -d --wait
