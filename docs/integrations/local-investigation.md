# Test an investigation with Claude Code and Codex

Run from the repository root on macOS 14 or later with Go, Xcode command line tools, and Python 3 with SQLite. The build uses the current Mac architecture. No Docker, Shurongo installation, server login or client configuration edits are needed.

```sh
# Local checks only, no AI account
./examples/shurongo-investigation/local-app.sh test

# Run those checks, then use each signed-in CLI in a fresh session
./examples/shurongo-investigation/local-app.sh both
```

Choose `claude` or `codex` instead of `both` to run just one client. Each selected CLI sends the prompt and filtered synthetic results to its provider using your existing account and may consume usage. The build may download Go modules. The script prints the private temporary folder containing the ad-hoc signed Investigation.app, client answers and audit snapshots. Remove that folder after reviewing the results. The app runs through standard input and output from a CLI. It has no window or installed service.

## What to look for

The prompt asks why last night's sync failed, requests three reads and asks for evidence. It supplies no diagnosis or evidence IDs. The expected finding is a healthy application with an offline worker (H7), a lost heartbeat (L9) and a failed sync job (J42). The underlying reason the worker went offline remains unknown.

Each client must have a different session. Its `audit/events.json` must contain an approval, exactly one authorized read each for server.health, logs.search and jobs.history in any order, revocation and session end. The runner checks this sequence and the evidence references in each answer. Read the answers for reasoning quality. The Go client also checks every result against the expected filtered row and rejects an attempt to supply SQL and an unknown tool. The negative launch test withholds host approval. The native boundary tests cover bad IDs, lost host, cancellation and concurrent calls.

## Trust boundary

1. The [runner](../../examples/shurongo-investigation/try-clients.py) starts each CLI in its own empty folder. It supplies a process-only MCP configuration. Claude uses restricted mode with built-in tools disabled. Codex runs read-only with shell, apps, plugins, multi-agent and web search disabled.
2. [Swift](../../examples/shurongo-investigation/InvestigationHost.swift) launches the bundled Go helper with no inherited environment. MCP uses standard input and output. Only the host and helper share the private socket on descriptor 3. No listening port is opened.
3. Swift checks all three immutable north targets and revisions. The launcher supplies explicit fixture consent via `--approve-fixture`. The [helper](../../examples/shurongo-investigation/native.go) creates one 30-minute, 100-read, 256 KiB grant. This is simulated consent for synthetic data. Neither an operator dialog nor verification of the client's real identity is exercised.
4. Each read passes through the embedded runtime before a numbered callback to Swift. Swift checks the target again and owns the sample health, log and temporary SQLite view. The helper filters and validates results before returning them. A cancelled in-flight callback or broken private channel ends the session. Normal teardown revokes the grant, saves the bounded audit snapshot and removes the disposable database. Forced termination can interrupt cleanup.

## Recorded local result

On Apple silicon, Claude Code 2.1.332 and Codex CLI 0.172.0 each completed two non-interactive investigations. Both independently identified the worker failure and cited all three records. Each final session returned 54, 85 and 62 bytes of filtered row data. Each had one grant and three authorized reads. Closing the host during an idle approved session also revoked access and removed the database. The combined boundary tests passed 15 consecutive race-enabled runs. The default repository race suite had 82 passes, zero failures and two PostgreSQL skips. Go vet passed.

This clears a local interoperability check. Keep live infrastructure on hold pending authenticated native client binding, real operator confirmation, production signing checks, lifecycle tests and validation with disposable infrastructure accounts. See the [Shurongo guide](shurongo.md).
