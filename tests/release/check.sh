#!/usr/bin/env bash
# The GitHub runner orchestrates a Go-free consumer and a disposable database.
set -euo pipefail
consumer="olonghon-release-$SDK"
network="$consumer-private"
database="$consumer-postgres"
export OLONGHON_DATABASE_URL='postgres://olonghon:release-test@postgres/olonghon?sslmode=disable'
case "$SDK" in
    pip) image=python:3.12-slim; cli=/consumer/venv/bin/olonghon-sdk ;;
    npm) image=node:22-bookworm-slim; cli=/consumer/node_modules/.bin/olonghon-sdk ;;
    *) echo "Unexpected SDK: $SDK" >&2; exit 1 ;;
esac

case "$1" in
install)
    git check-ref-format "refs/tags/$RELEASE_TAG"
    tag="refs/tags/$RELEASE_TAG"
    node_version=$(git show "$tag:clients/typescript/package.json" | jq -er .version)
    [[ "$RELEASE_TAG" == "v$node_version" ]] || { echo "Release tag and npm manifest disagree" >&2; exit 1; }
    expected=$node_version
    if [[ "$SDK" == pip ]]; then
        expected=$(git show "$tag:clients/python/pyproject.toml" |
            python3 -c 'import sys, tomllib; print(tomllib.load(sys.stdin.buffer)["project"]["version"])')
    fi
    docker run -d --name "$consumer" --network bridge "$image" sleep infinity
    docker exec -i -e SDK -e RELEASE_TAG -e EXPECTED_VERSION="$expected" "$consumer" sh < tests/release/install.sh
    docker network disconnect bridge "$consumer"
    ;;
self-test)
    if [[ "$SDK" == pip ]]; then
        docker exec "$consumer" "$cli" self-test
    else
        docker exec -w /consumer "$consumer" npx --offline olonghon-sdk self-test
    fi
    ;;
postgres)
    docker network create --internal "$network"
    docker network connect "$network" "$consumer"
    docker run -d --name "$database" --network "$network" --network-alias postgres \
        -e POSTGRES_USER=olonghon -e POSTGRES_PASSWORD=release-test \
        postgres:17-alpine@sha256:f9cf3e1f0066f0eb0c48707d864f0ac5941e9ff454a072077d97a4d278d07d73
    # Wait for TCP; the image's temporary bootstrap server only listens on a Unix socket.
    docker exec "$database" timeout 90 sh -c 'until pg_isready -h 127.0.0.1 -U olonghon; do sleep 1; done'
    for port in 8787 8788; do
        docker exec -d -e OLONGHON_DATABASE_URL "$consumer" sh -c \
            'exec "$1" stack --role=api --port="$2" > "/tmp/api-$2.log" 2>&1' sh "$cli" "$port"
        if ! docker exec "$consumer" timeout 45 sh -c \
            'until grep -q "Olonghon stack ready" "/tmp/api-$1.log"; do sleep 1; done' sh "$port"; then
            docker exec "$consumer" cat "/tmp/api-$port.log"
            exit 1
        fi
    done
    sql=(docker exec -i "$database" psql -X -qAt -v ON_ERROR_STOP=1 -U olonghon)
    "${sql[@]}" <<'SQL'
CREATE TABLE release_write_attempts (provider_key text NOT NULL);
CREATE FUNCTION count_release_write() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO release_write_attempts VALUES (NEW.provider_key);
    RETURN NEW;
END;
$$;
CREATE TRIGGER count_release_write BEFORE INSERT ON olonghon.sandbox_credits
FOR EACH ROW EXECUTE FUNCTION count_release_write();
SQL
    scratch=$(mktemp -d)
    trap 'rm -rf "$scratch"' EXIT
    if [[ "$SDK" == pip ]]; then
        docker cp tests/packaged_postgres.py "$consumer:/tmp/packaged_postgres.py"
        docker exec -i -w /tmp "$consumer" /consumer/venv/bin/python - > "$scratch/keys" <<'PY'
from packaged_postgres import Olonghon, concurrent_operation
clients = [Olonghon(f'http://127.0.0.1:{p}') for p in (8787, 8788)]
for _ in range(10):
    print(concurrent_operation(*clients))
PY
    else
        # Resolve the ESM import from the same project as the unpinned npm install.
        docker exec -i -w /consumer "$consumer" node --input-type=module < tests/release/concurrent.mjs > "$scratch/keys"
    fi
    "${sql[@]}" > "$scratch/counts" <<'SQL'
WITH attempts AS (SELECT provider_key, count(*) AS n FROM release_write_attempts GROUP BY provider_key),
credits AS (SELECT provider_key, count(*) AS n FROM olonghon.sandbox_credits GROUP BY provider_key)
SELECT provider_key, coalesce(attempts.n, 0), coalesce(credits.n, 0)
FROM attempts FULL JOIN credits USING (provider_key) ORDER BY provider_key;
SQL
    python3 - "$scratch" <<'PY'
from pathlib import Path
import sys
root = Path(sys.argv[1])
keys = set((root / 'keys').read_text().splitlines())
counts = (root / 'counts').read_text().splitlines()
assert len(keys) == 10 and sorted(key + '|1|1' for key in keys) == sorted(counts), counts
print('PASS: 10 operations x 32 concurrent requests; one write attempt and one credit per operation.')
PY
    ;;
opensearch)
    # Share the installed consumer's loopback. No published ports or external credentials.
    search=$(docker run -d --network "container:$consumer" \
        -e discovery.type=single-node -e network.host=127.0.0.1 -e node.store.allow_mmap=false \
        -e DISABLE_INSTALL_DEMO_CONFIG=true -e DISABLE_SECURITY_PLUGIN=true \
        -e 'OPENSEARCH_JAVA_OPTS=-Xms384m -Xmx384m' \
        opensearchproject/opensearch:2.12.0@sha256:645d3d9390ade7ebef988d3c9bc61a6616f1863ff41efe97e2347d6bf7972504)
    trap 'docker rm -fv "$search" >/dev/null' EXIT
    if ! docker exec "$search" timeout 120 sh -c \
        'until curl -fsS --max-time 3 http://127.0.0.1:9200/_cluster/health >/dev/null 2>&1; do sleep 1; done'; then
        docker logs --tail 80 "$search"
        exit 1
    fi
    python3 tests/release/opensearch.py "$SDK" "$consumer" "$cli" "$search"
    ;;
*) exit 2 ;;
esac
