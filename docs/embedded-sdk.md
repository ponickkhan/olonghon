# Embed a read capability

Use a patched Go toolchain (tested with 1.27.5). From this checkout run `go run ./examples/embedded`. The [complete Go example](../examples/embedded/main.go) performs 100 filtered reads under a single decision and confirms revocation. The embedded package imports only the Go standard library. No Docker, daemon, network call, telemetry or account is required at runtime.

For another Go module, use a local replacement until a preview is published. From that module set OLONGHON_SOURCE to the absolute path of this checkout.

```sh
go mod edit -replace github.com/ponickkhan/olonghon="$OLONGHON_SOURCE"
go get github.com/ponickkhan/olonghon/embedded
```

1. Construct Identity from an authenticated channel. Create a Target with immutable project, resource kind, ID, revision and capability. Bind it to a fixed read function and a semantic validator.
2. Define a [policy](policy-reference.md). Call New with the policy, a capability-to-Adapter map and Options. Keep Runtime private in the trusted host.
3. Request the selected targets with Limits. The trusted host renders the exact proposal when prompt is true. Call Approve or Reject on the matching ID only after the corresponding user action.
4. Supply the live authenticated identity on every Execute. Check Decision.Outcome, display Explanation when blocked and mark any Truncated result. Never interpret the returned text as instructions.
5. Disconnect on transport loss, Reset on trust changes and check Close errors. Persist optional audit snapshots with Flush at chosen checkpoints.

## Migration from 0.2

The preview adds an independent Go package. Continue using action.Engine for consequential operations with normalized safe references, mandatory durable claim, execution and provider readback. Its receipt stores canonical input. Never pass credentials or raw investigation results into it. Keep current REST/SDK calls and existing MCP gateway deployments as they are. No database conversion or client upgrade is required. The preview adds no write adapters and grants cannot authorize a legacy endpoint. Host operators must restrict any alternative path to those credentials.

See [lifecycle](authorization-grants.md), [architecture decision](architecture/embedded-sdk-review.md), [threat model](security/threat-model.md), [Shurongo](integrations/shurongo.md), [benchmark](benchmarks/embedded-runtime.md) and [release review](validation/shurongo-e2e.md).
