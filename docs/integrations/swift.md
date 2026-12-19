# Swift host and private helper

For the combined Swift host and MCP server, see [Run with Claude Code and Codex](local-investigation.md).

On macOS with the Swift command line tools and Go installed, run from the checkout root.

```sh
sh examples/shurongo-investigation/swift-demo.sh
# On Apple silicon with Rosetta available
TEST_ROSETTA=1 sh examples/shurongo-investigation/swift-demo.sh
```

The script builds and verifies ad-hoc universal binaries in a disposable directory. [SwiftHost.swift](../../examples/shurongo-investigation/SwiftHost.swift) launches the [child](../../examples/shurongo-investigation/helper/main.go) with an empty environment and two private inherited pipes. The host registers a fixed synthetic catalog, approves the initial grant, reads filtered worker status, observes scope_required, explicitly expands, cancels a read, revokes during another, checks the denial and inspects history. EOF closes the child. The test harness includes a 15-second watchdog.

## Control protocol

Newline-delimited JSON, 8 KiB inbound, one operation at a time, increasing positive read IDs. The helper emits ready, then accepts register and trusted approve or expand commands. A read carries a capability and an ID. Only a host_read with the expected ID authorizes the pending host adapter. Reply with return and the same ID, or cancel. A session revoke applies irrespective of callback ID. The helper enforces a two-second callback deadline, masks the owner and withholds debug fields. History retains at most 128 events. Discard replies after disconnect. Terminate the session on unexpected or malformed frames. This privileged channel is never the MCP endpoint.

## Packaging gate

Private descriptor possession binds this demo to its launcher. The development CLI accepts a build path. For distribution, resolve a fixed nested executable inside the verified app bundle. Verify its code requirement and team identity, restrict environment and inherited descriptors, and apply sandbox entitlements appropriate to the host. Build both slices for the supported deployment target, combine before signing, sign nested code first and the app last, verify the resulting app and test a notarized build on a clean machine. Keep production identities outside this demo. A signed XPC service with peer validation is a future option where stronger OS isolation is required. [Apple signing guidance](https://developer.apple.com/documentation/xcode/creating-distribution-signed-code-for-the-mac)
