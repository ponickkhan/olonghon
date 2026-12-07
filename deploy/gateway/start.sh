#!/bin/sh
set -eu
cd "$(dirname "$0")"
umask 077
case "$#:${1-}" in
    1:--init-stripe)
        # Never overwrite the team's configuration on a second initialization.
        (set -C; cat > stripe-pilot.env <<'ENV'
OLONGHON_STRIPE_TEST_KEY=
OLONGHON_STRIPE_TEST_CUSTOMER=
OLONGHON_STRIPE_MAX_CREDIT_CENTS=100
ENV
        ) || exit 1
        echo "Edit deploy/gateway/stripe-pilot.env, then run ./deploy/gateway/start.sh"
        exit 0 ;;
    0:) ;;
    *) echo "Usage: $0 [--init-stripe]" >&2; exit 2 ;;
esac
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
if [ -f stripe-pilot.env ]; then
    docker compose --env-file gateway.env --env-file stripe-pilot.env -f compose.yaml -f stripe-test.yaml up --build -d --wait
else
    docker compose --env-file gateway.env -f compose.yaml up --build -d --wait
fi
