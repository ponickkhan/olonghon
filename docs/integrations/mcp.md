# MCP investigation

For the combined Swift host and MCP server, see [Run with Claude Code and Codex](local-investigation.md).

From the repository root, with a patched Go toolchain and Python 3 including SQLite, run the complete deterministic client and server.

```sh
go run ./examples/shurongo-investigation
go test -race ./examples/shurongo-investigation/...
```

For a separate client, build `go build -o /tmp/investigate ./examples/shurongo-investigation`. Set the client's stdio command to the absolute executable path and the arguments to `["serve"]`. Run the optional Python interoperability client with `python3 examples/shurongo-investigation/client.py /tmp/investigate` in an environment with `mcp==1.30.0`.

One trusted launcher owns each stdio channel. The synthetic host preselects north and simulates one approval. The official Go client discovers and invokes three read-only tools with empty object inputs. server.health reports H7, logs.search selects the fixed sync error L9 and jobs.history reads J42. Input schemas reject additional arguments. The server checks arguments independently. Unknown tools return fixed errors. Structured results include Decision and optional Classification, Rows and Truncated. Only authorized projected data appears in the text representation. No dynamic metadata, raw query, client-controlled identity or approval tool is provided.

The host caps inbound frames at 16 KiB, results at five rows and 1,024 data bytes per call, fixture database workers at four and read deadlines at three seconds. Session closure ends the grant. A read-only SQLite URI, query_only and the SQLite authorizer confine the connection to the diagnostics view. Each query closes its connection. The client verifies the diagnosis and the saved audit path. The standalone server defaults to memory-only audit. Persistent test metadata is selected by the trusted launcher.

The [official Go SDK](https://github.com/modelcontextprotocol/go-sdk) handles negotiation, stdio and cancellation. This example permits 2026-07-28, 2025-11-25 and 2025-06-18. [MCP authorization](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization) distinguishes transport authorization from resource decisions. A native host must bind a real channel to an authenticated principal before creating a grant. Keep privileged helper commands outside the MCP method table. Client-specific prompts can still occur.
