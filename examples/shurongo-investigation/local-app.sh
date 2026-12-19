#!/bin/sh
# Build a private, ad-hoc signed test bundle. No installation or client settings changes.
set -eu
umask 077
cd "$(dirname "$0")"
case "${1:-test}" in
    test|build|claude|codex|both) ;;
    *) echo "Usage: $0 [test|build|claude|codex|both]" >&2; exit 2 ;;
esac
run=$(mktemp -d "${TMPDIR:-/tmp}/olonghon-lab.XXXXXXXX")
app="$run/Investigation.app"
bin="$app/Contents/MacOS"
mkdir -p "$bin" "$app/Contents/Resources"
cp diagnostics.py "$app/Contents/Resources/"
cat > "$app/Contents/Info.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>Investigation</string>
<key>CFBundleIdentifier</key><string>local.olonghon.investigation</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleVersion</key><string>1</string>
<key>LSBackgroundOnly</key><true/>
<key>LSMinimumSystemVersion</key><string>14.0</string>
</dict></plist>
PLIST
go build -trimpath -o "$bin/policy-mcp" .
swiftc -target "$(uname -m)-apple-macosx14.0" InvestigationHost.swift -o "$bin/Investigation"
codesign --force --sign - "$bin/policy-mcp"
codesign --force --sign - "$app"
codesign --verify --strict --deep "$app"
echo "Local test bundle: $app"
if [ "${1:-test}" = build ]; then exit 0; fi
go test -count=1 -run '^TestNativeBoundary$' .
if TMPDIR="$run" "$bin/Investigation" --deny-fixture "$run/denied" </dev/null >"$run/denial.out" 2>"$run/denial.err"; then
    echo "Expected the host to decline the session" >&2
    exit 1
fi
test ! -e "$run/denied/events.json" && test ! -s "$run/denial.out" || exit 1
echo "PASS native denial · no grant or MCP output"
TMPDIR="$run" "$bin/policy-mcp" test-native "$bin/Investigation"
if [ "${1:-test}" != test ]; then
    python3 -I try-clients.py "$run" "$1"
fi
