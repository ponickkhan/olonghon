#!/bin/sh
set -eu
if [ "${1-}" = "--actions" ] && [ "$#" -eq 2 ]; then
    test -f "$2" || { echo "Action configuration file not found." >&2; exit 2; }
    OLONGHON_ACTIONS_SOURCE=$(cd "$(dirname "$2")" && pwd)/$(basename "$2")
    export OLONGHON_ACTIONS_SOURCE
fi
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
    2:--actions|1:--local-review|0:) ;;
    *) echo "Usage: $0 [--init-stripe|--local-review|--actions FILE]" >&2; exit 2 ;;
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
if [ "${1-}" = "--local-review" ]; then
    test -s local-review/case.json || { echo "Place a review JSON file in deploy/gateway/local-review/case.json first." >&2; exit 1; }
    if [ ! -f local-review.env ]; then
        tmp_review=$(mktemp ./gateway.env.XXXXXX)
        for role in OPERATOR REVIEWER; do
            printf 'OLONGHON_%s_PASSWORD=%s\n' "$role" "$(openssl rand -hex 20)" >> "$tmp_review"
        done
        ln "$tmp_review" local-review.env || test -f local-review.env
        rm -f "$tmp_review"
    fi
    docker compose --env-file gateway.env --env-file local-review.env -f compose.yaml -f local-review.yaml up --build -d --wait
elif [ "${1-}" = "--actions" ]; then
    docker compose --env-file gateway.env -f compose.yaml -f http-actions.yaml up --build -d --wait
elif [ -f stripe-pilot.env ]; then
    docker compose --env-file gateway.env --env-file stripe-pilot.env -f compose.yaml -f stripe-test.yaml up --build -d --wait
else
    docker compose --env-file gateway.env -f compose.yaml up --build -d --wait
fi
