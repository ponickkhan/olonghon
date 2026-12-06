#!/bin/sh
# Runs inside an empty Python or Node container. Each retry uses a new consumer project.
set -eu
if command -v go; then
    echo "Go is present in the SDK test environment" >&2
    exit 1
fi
deadline=$(( $(date +%s) + 2700 ))
while :; do
    attempt=$(mktemp -d)
    cd "$attempt"
    if [ "$SDK" = pip ]; then
        python -m venv venv
        if PIP_CONFIG_FILE=/dev/null PIP_INDEX_URL=https://pypi.org/simple PIP_NO_CACHE_DIR=1 \
            venv/bin/pip install --disable-pip-version-check olonghon-sdk; then
            actual=$(venv/bin/python -c 'from importlib.metadata import version; print(version("olonghon-sdk"))')
        else
            actual=unavailable
        fi
    else
        npm init -y >/dev/null
        if npm_config_cache="$attempt/cache" npm_config_registry=https://registry.npmjs.org \
            npm install --no-audit --no-fund olonghon-sdk; then
            actual=$(node -p 'require("./node_modules/olonghon-sdk/package.json").version')
        else
            actual=unavailable
        fi
    fi
    echo "$SDK installed $actual (expected $EXPECTED_VERSION)"
    if [ "$actual" = "$EXPECTED_VERSION" ]; then
        if [ "$SDK" = pip ]; then
            # Let pip apply PEP 440 to the SemVer tag (for example, alpha.3 maps to a3).
            venv/bin/pip install --disable-pip-version-check --no-index --dry-run "olonghon-sdk==${RELEASE_TAG#v}"
        fi
        ln -s "$attempt" /consumer
        exit 0
    fi
    cd /tmp
    rm -rf "$attempt"
    if [ "$(date +%s)" -ge "$deadline" ]; then
        echo "The unpinned install did not resolve to this release within 45 minutes" >&2
        exit 1
    fi
    sleep 60
done
