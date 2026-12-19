# Olonghon v0.3 · Integration and release review

**HOLD for live Shurongo Beta 11 access. GO for isolated integration development.** Candidate version `v0.3.0-alpha.1` after maintainer review. This is a local branch based on `v0.2.0-alpha.12`. No package or tag was published. Shurongo was reviewed read-only. Its installed app, connections, signing configuration and credentials were outside the test.

## Follow-up · combined native test

The [local investigation app](../integrations/local-investigation.md) now runs Swift, MCP and the embedded runtime in one ad-hoc signed macOS bundle. Claude Code and Codex CLI both passed with isolated grants and synthetic records. This supersedes the separate-example and client-test limitations below. The original milestone results remain for comparison. Production signing, real client authentication, native approval and disposable infrastructure tests remain open.

## Original milestone

The existing runtime durably claims one action before dispatch and reconciles uncertain outcomes by provider readback. Repeating that lifecycle for every health poll would store sensitive inputs, write to disk and replay stale answers. The [decision record](../architecture/embedded-sdk-review.md) compares the six deployment options. A new Go runtime authorizes fresh reads. Its caller owns authentication, resource binding, adapters, confirmation and teardown. A private child keeps the Swift host in charge of native reads. The [MCP example](../integrations/mcp.md) uses a separate stdio channel for untrusted data requests.

| Area | Implementation and evidence |
|---|---|
| Verified | Go policy validation, matching, grant and pending approval lifecycle, per-channel limits and cancellation, bounded projection, versioned local snapshots and cleanup |
| Verified | Go and Python MCP clients, real SQLite view permissions, fixed local tools, Swift executable and Go helper on arm64 and translated x86-64 |
| Partially implemented | Swift and MCP are separate runnable references. The synthetic host approves a fixed scope. App identity and fingerprints must come from the real trusted host |
| Implemented, unverified on target | Universal executable slices built and ad-hoc signatures verified. No physical Intel Mac or clean macOS 14 device test |
| Blocked by scope or environment | No live SSH, SFTP or MySQL investigation, signed Shurongo build, notarization, native approval UI, Claude Code or Codex interactive run |
| Intentionally deferred | Streaming and writable tools, arbitrary queries, durable grants, system service, XPC, new Swift ABI and new Python/TS grant bindings. No need for those to test the read contract |

### Public interface and files

- [embedded/policy.go](../../embedded/policy.go) defines Identity, Target, Rule, Policy, Adapter, Row, Decision, Result, Limits, ParsePolicy and ValidatePolicy. [runtime.go](../../embedded/runtime.go) implements New, Request, Approve, Reject, Simulate, Execute, Active, Update, Revoke, Disconnect, Reset and Close. [audit.go](../../embedded/audit.go) adds Options, Event, History, Flush and ClearHistory. Platform lock files select local persistence on Darwin/Linux and memory-only use elsewhere.
- [Go sample](../../examples/embedded/main.go), [MCP server/client](../../examples/shurongo-investigation/main.go), diagnostics.py, client.py, SwiftHost.swift, swift-demo.sh, helper/main.go and measure.py provide reproducible fixtures. Tests are adjacent to the SDK, server and helper. [Guide and migration](../embedded-sdk.md) links the policy, lifecycle, threat model and integration guides. The root README introduces the preview.
- go.mod and go.sum update x/net and its companion modules. The gateway Dockerfile pins the patched Go 1.26.12 builder. Existing action, REST, MCP gateway, billing, SDK source and journal formats are unchanged. Rebuild from source with a patched toolchain. Published wheels and npm archives predate this branch.

## End-to-end findings

The deterministic client started a separate MCP process, discovered three tools and read north under one simulated 30-minute grant. H7 showed a healthy application and offline worker. Log L9 associated the lost heartbeat with J42. The restricted database view returned failed J42 with worker unavailable. The diagnosis was that the sync likely failed because the worker was unavailable. Synthetic evidence only. The mock operator field was masked. Customer fields, debug tokens, instruction text and south's J99 were absent. SQLite rejected direct table reads and writes. The database connection closed, the client disconnected, the grant ended and the parent verified the saved six-event audit sequence and fixture cleanup.

The Swift fixture exercised native launch, registration, temporary grant, callback, masked result, out-of-scope request, explicit expansion, cancellation, in-flight revocation, denial on reuse, history and EOF. Universal slices and ad-hoc signatures passed local checks. Real tool traffic ran through official Go SDK v1.9.0 (2026-07-28) and Python mcp 1.30.0 (2025-11-25). An independent reviewer verified 2025-06-18 on stdio. MCP cancellation was exercised over paired SDK transports. No AI model produced or evaluated the diagnosis.

## Validation record

| Check | Observed result |
|---|---|
| Go 1.27.5, go test -race -count=1 ./... with disposable PostgreSQL | 77 test and subtest passes, 0 failures, 0 skips. Includes 26 embedded, 7 helper, 2 investigation, 25 HTTP connector, 7 action, 3 Stripe fixture, 3 ticket preview and 4 other gateway/API/store checks. Embedded statement coverage 89.7% |
| SDK control matrix | Zero observed unauthorized dispatches or synthetic secret leaks in final checks. Concurrent 160 attempts per project allowed 100 each. Request, byte, rate, idle, expiry, mismatch, cancellation, restart, migration, corruption and simulated ENOSPC tested |
| Recovery | Local and PostgreSQL replays, Temporal worker following a killed API, mapped HTTP lost response, gateway restart and 32 concurrent requests through two installed runtimes passed. One credit in the database and zero duplicate dispatches observed in the covered cases |
| Packaging | Built wheel and npm tarball from branch sources retaining alpha.12 manifest versions. Installed in disposable macOS projects and separate Go-free Linux Python/Node containers. Offline self-tests passed. OpenSearch for both packages verified 1/1 and returned needs_review for 1/2 and 2/2. Replay preserved counts and receipts |
| Other regressions | Python/Node shared client, HTTP action, mapped action, ticket preview JS, gateway Compose restart, CLI self-test and mocked Stripe lost reply passed. No live Stripe call. No public release workflow invoked |
| Static and dependency checks | go vet, go mod verify and the strict TypeScript 5.9.3 declaration check passed. Initial govulncheck reported 13 reachable advisories on Go 1.27.2 and old x/net. With Go 1.27.5 and x/net v0.64.0 the final govulncheck v1.11.0 reported none |
| [Measurements](../benchmarks/embedded-runtime.md) | One approval for 100 reads, no additional prompts. Policy p95 0.167 µs, helper IPC p95 46.54 µs, idle 5,664 KiB. First helper launch 641 ms missed 500 ms |

The Go count uses named test and subtest events. Hardware measurements ran separately with OLONGHON_MEASURE=1. External scripts and platform runs are reported individually. The ordinary checkout can run `go test -race ./...` without Docker, skipping PostgreSQL-dependent coverage. For full legacy checks, use `make stack-test` and `make stack-down` on an isolated machine with the documented ports free. The gateway smoke test requires a dedicated disposable Compose project. Use the [integration contract](../integrations/shurongo.md) for the native and MCP commands.

## Independent review and outstanding gates

Three independent reviews covered policy, Go lifecycle, IPC, Swift, MCP, developer experience and tests. Changes included cloning data before validator callbacks, passing verified identity to the reader, invalidating pending expansions, crash-released file locks, preserving history on failed cleanup, bounding helper callbacks and history, suppressing unknown tool reflection, limiting database subprocesses and testing serialized MCP responses. A reviewer reproduced session-wide revocation cancelling only the pending read. It now ends the grant independent of callback ID. A regression checks the next decision. Follow-up reviewers confirmed the earlier timeout, reflected error and core fixes.

There is no production security certification. Reads depend on trusted adapters, pinned handles and cooperative cancellation. Previously returned data remains available to its recipient. Unflushed history can be lost on crash. Clear history while idle and Reset before waiting for Close. The synthetic validator checks known-safe values. Real log filtering requires domain-specific validation. An app with independent credential paths can bypass this package.

### Release checklist

- [x] Verify source-only examples, named test suites, dependency checks, packaged legacy flows and isolated teardown.
- [x] Reproduce the investigation with independent SDK clients and a native disposable host.
- [x] Combine Swift and MCP and run both signed-in CLI clients against synthetic data.
- [ ] Verify authenticated client binding, native confirmation and immutable resource resolution in a distribution-signed native host. Verify sleep, lock, project switch, disconnect and helper replacement on actual supported macOS devices.
- [ ] Exercise the selected AI clients and disposable infrastructure accounts, including read-only database privileges and adapter-level cancellation. Review real result schemas before permitting any customer environment.
- [ ] Resolve or explicitly accept the first-launch latency miss. Recheck platform distribution, pinned toolchains, release artifacts and security scan on the release commit. Obtain explicit publication authorization.
