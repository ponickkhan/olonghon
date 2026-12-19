# ADR 003 · Embedded investigations

Decision before implementation, reviewed against 150e58c (alpha.12) and the local Shurongo Beta 10 source tree.

## Existing paths

- action.Engine normalizes an input and checks a host policy, claims an actor/operation binding in bbolt or PostgreSQL, dispatches once, then reconciles by comparing observed key, input and reference. The conflict snapshot preserves the rejected request. Unknown outcomes survive restart. Temporal relays pending reads of provider state. HTTP exactly_one and Stripe have distinct provider semantics. These are useful for consequential operations with safe inputs and a verifiable effect.
- REST and its review queue use the sandbox actor. The Python and TS clients wrap REST and ship a CLI. MCP separates bearer read/write servers within one workspace. The billing workspace has its own browser authentication. None establishes per-project, per-client grants. Persisting raw log queries as canonical input, claiming each poll, or caching a past health response as a permanent receipt would be incorrect. Existing race, recovery, mapped HTTP, PostgreSQL, gateway and release tests remain regression gates.
- Local main has email experiments outside the release. Keep them in their original checkout. Review-reasons is a separate branch. New code is additive. Preserve action, gateway, Temporal, database schemas and published clients.

## Host assessment

Shurongo's ProjectLink uses stable UUIDs and launch fingerprints. Bind both, plus account, project, authenticated channel and policy revision. Tabs can outlive a project switch. Recheck the resolved object when the adapter acquires its handle. SSHRun and Session own PTY / prompt / stop and paste handling. SFTP owns framed file operations, TransferWorker and TransferJournal own recovery. Exclude terminal input, transfers and arbitrary paths. TunnelManager handles ownership, retry, sleep and wake. Disconnect grant lifetime from tunnel auto-reconnect. MySQLCheck reads a greeting only. A future diagnostics adapter needs separate database-enforced read grants on selected views. VaultKeychain binds records to destinations. Keep all secrets, S3 access and prompts there. Activity exports are user-visible, so send only safe event codes. build.sh builds macOS 14 slices and signs nested tools first. No Shurongo changes.

## Alternatives

| Approach | Boundary and failures | Cost, portability and distribution |
|---|---|---|
| Embed Go | Host and trusted adapters share fate and memory | Lowest call overhead, one binary, portable Go. Requires a bridge in Swift |
| Standalone runtime | Independent lifecycle and potential stale authority, network authentication required | Reuses server deployment, heavier idle memory and setup. Keep for shared writes |
| Swift reimplementation | Native lifecycle, policy drift across languages | Easy signing, duplicated enforcement and test maintenance |
| C archive | Direct Swift calls, host crash risk and callback ownership | No IPC latency, per-architecture cgo, Go runtime and ABI packaging |
| Bundled child on private pipes | Process isolation, parent exclusively owns descriptor pair, EOF ends scope | Extra RSS, framing and hop, language-neutral. Sign inside app |
| Installed IPC service / XPC | XPC supports native service lifecycle, named endpoints require peer verification | Additional launch, signing and macOS-specific maintenance. Defer until multiple processes require it |

Choose a reusable Go read library and a private child reference for Swift. Host owns MCP, principal, immutable resource handles, approval and teardown. Separate the MCP data channel from the privileged helper protocol. Private inherited handles authenticate by possession under trusted launch. Never accept a caller's identity from tool arguments. No listener, shared bearer file or automatic grant restoration. Production must verify the bundled executable and protect its launch environment.

## Enforcement

Treat the model, arguments, returned data and tool metadata as untrusted. Compile a small default-deny exact-match policy. Reserve requests atomically, revalidate at dispatch and before releasing a bounded result. Cancellation is cooperative. Record low-volume, bounded audit metadata and keep grants volatile. Use one private, versioned atomic snapshot for optional evidence. SQLite adds a driver and schema machinery, bbolt adds file locking and corruption handling. Neither is needed for one writer and a small ring. No raw payloads in evidence. Stateful handles stay host-owned. Refuse consequential operations through this interface. Existing action contracts remain responsible for durable claim, idempotency and readback. A future bridge must bind approval to normalized intent and fail closed before dispatch on required audit failure.

## Prior art and reuse

- [MCP authorization](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization), [stdio](https://modelcontextprotocol.io/specification/2025-11-25/basic/transports) and the [official Go SDK](https://github.com/modelcontextprotocol/go-sdk) cover transports, schema handling and negotiation. Reuse the pinned SDK. Protocol authentication alone cannot grant access to a host resource.
- [RFC 9396](https://www.ietf.org/rfc/rfc9396.html) motivates explicit authorization details. [Capability URL risks](https://www.w3.org/TR/capability-urls/) inform keeping authority off URLs and logs.
- [Cedar authorization](https://docs.cedarpolicy.com/auth/authorization.html) informs forbid precedence. [OPA integration](https://www.openpolicyagent.org/docs/integration) supports embedded policy evaluation. Consider either for complex enterprise rules. Neither removes host session, filtering and cancellation obligations. Exact grants need no expression interpreter.
- [Apple XPC](https://developer.apple.com/documentation/xpc) is a candidate for a future separately sandboxed service. The reference assumes a trusted OS user and trusted parent. Compromised native hosts, direct credentials and malicious adapters can bypass in-process control.
