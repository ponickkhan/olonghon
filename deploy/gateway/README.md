# Self-host Olonghon for Codex and Claude Code

Run a private, single-workspace MCP gateway on a machine with Docker Compose 2.20.2+ and OpenSSL. The gateway runs the Go action engine and persists its journal and synthetic provider ledger in PostgreSQL. Its only host port is the loopback MCP endpoint at `http://127.0.0.1:8788/mcp`.

To register your own service for MCP clients, start the gateway with `./deploy/gateway/start.sh --actions path/to/actions.json`. [HTTP action configuration and provider contract](../../docs/http-actions.md)

For a billing team with its own support tickets and Stripe sandbox, start with the [billing pilot guide](billing-pilot.md).

## Start the gateway

From the source checkout:

```sh
./deploy/gateway/start.sh
```

Compose waits for the gateway and its database. `GET /readyz` returns HTTP 204 when PostgreSQL is reachable and 503 when it is unavailable. The first start creates `deploy/gateway/gateway.env` with owner-only permissions. Keep this file with the database volume across restarts. The gateway uses separate read and write credentials. Both refer to the same workspace. Anyone with the write credential can request the pilot action under host policy.

## Review a cancellation ticket

Open the [gateway home page](http://127.0.0.1:8788/) on the host or through the team’s SSH tunnel. The browser opens the ticket preview. Choose **New preview**, enter a case label, draft amount, date and ledger source, then fill in the evidence you can verify. The worksheet flags missing records and shows its credit assessment. An operator can also reopen an existing JSON review file.

Choose **Share review → Copy review link** and paste the link into a private support ticket or team chat. Your teammate opens it at the same gateway address and port. When using loopback addresses, both people need a local gateway or tunnel at that address. A team with an authenticated HTTPS gateway should use its shared address instead.

The link contains a snapshot in the URL fragment, readable by anyone who has the link. It has no expiry or revocation. The gateway serves the blank worksheet and receives no case details. Changes stay in the current tab. Copy a new link to hand off changes and keep the original link to reopen the earlier snapshot. For large reviews use **Ticket note** or **Save review file**. The worksheet cannot authorize or issue a credit.

## Signed-in local review

To serve a case through the gateway with separate operator and reviewer accounts, place a version 1 worksheet JSON in `deploy/gateway/local-review/case.json` and run:

```sh
./deploy/gateway/start.sh --local-review
```

The first start generates two passwords in the owner-only `deploy/gateway/local-review.env` file. Open the gateway home page and sign in as `operator`. Under **Evidence to verify**, choose **Edit evidence**. Record findings with their sources, enter the documented credit amount and team limit if known, and check the decision preview. **Save evidence** updates the operator’s working copy in PostgreSQL. The original worksheet stays intact. Choose **Share with reviewer** and open the copied link in a separate browser session as `reviewer`. The link identifies a snapshot stored in the gateway’s PostgreSQL volume. Signing out ends that browser session. Each shared link keeps the evidence and decision for that version. Later edits and shares preserve earlier links. Restarting the gateway ends active sessions and preserves saved evidence and shared snapshots. This assessment never issues a credit. Rerun with the same flag to keep this mode enabled.

This profile uses local HTTP on a loopback address, keeps case inputs and passwords outside the image and repository, and loads the case at startup. The signed-in workspace only reviews records. The standalone worksheet is available at `/tickets/preview`; its fragment links have different sharing semantics.

## Connect a client

Run these commands in the same shell you use to launch the client. Loading the generated file creates shell variables. Export only the credential you want the client to receive.

```sh
. ./deploy/gateway/gateway.env
export OLONGHON_ACCESS_TOKEN="$OLONGHON_GATEWAY_TOKEN"
```

For an inspection-only client, use `export OLONGHON_ACCESS_TOKEN="$OLONGHON_READ_TOKEN"`. The reader can list unresolved operations, inspect receipts, and use `get_operation_conflict` to compare the original receipt with the first rejected change under an operation ID. The writer also has access to submit and reconcile.

**Codex CLI** can register the endpoint by environment variable name. Start a new Codex session after adding it.

```sh
codex mcp add olonghon --url http://127.0.0.1:8788/mcp --bearer-token-env-var OLONGHON_ACCESS_TOKEN
codex
```

**Claude Code** can load the checked-in configuration for one session:

```sh
claude --mcp-config ./deploy/gateway/claude.mcp.json
```

## Try the handoff

1. In Codex, ask: “Use Olonghon to submit 25 synthetic credits to demo-account for operation ID support-414. Report the receipt.”
2. In Claude Code, ask: “Use Olonghon to read support-414. If its status is unknown, reconcile that same ID and report the provider reference.”
3. In either client, repeat the original request with the same ID and amount. Compare the receipts. Changing the amount under that ID gives a conflict. Requesting 101 units under a fresh ID gives a policy denial.

A normal credit is verified immediately. To rehearse a lost reply, start the services and run the command below in another terminal. This second gateway uses the same journal and policy. Point the submitting client at `http://127.0.0.1:8789/mcp` and use a **new** operation ID. The first new allowed credit through this listener commits at the synthetic provider and returns `unknown`. The other client can reconcile it on the normal listener.

```sh
docker compose --env-file deploy/gateway/gateway.env -f deploy/gateway/compose.yaml \
  run --rm -p 127.0.0.1:8789:8788 gateway --listen 0.0.0.0:8788 --lose-first-reply
```

The built-in action is fictional service credit. The policy allows up to 100 units per operation on `demo-account`. A new operation ID creates a separate business intent. Hosts integrating a real provider must own the mapping from business intent to ID.

To exercise an external billing ledger, follow the [Stripe sandbox lost-reply trial](stripe-test.md).

## Operate the pilot

Stop the services with `docker compose --env-file deploy/gateway/gateway.env -f deploy/gateway/compose.yaml down`. The named PostgreSQL volume retains the journal. Restart with the start script. To rotate a gateway token, replace it in the environment file, restart the service, and give the new credential to the intended clients. Changing the database password separately requires changing the PostgreSQL role password as well.

The container runs as a non-root user with a read-only filesystem. The database has no published host port. The gateway connects as a separate non-superuser role. This profile provides on-demand reconciliation. The stock Temporal worker supports the synthetic provider. Use the Stripe-enabled gateway for Stripe reconciliation.

For a shared production deployment, configure TLS at ingress, bind callers to tenant identities and tool permissions, isolate provider credentials and write paths, and operate backups, restore drills, rate limits, and monitoring. The pilot groups both clients under one workspace actor and does not attribute operations to individual people. The provider adapter and its readback must be validated against the real provider before enabling live effects.

[Codex MCP configuration](https://developers.openai.com/codex/mcp) · [Claude Code MCP configuration](https://code.claude.com/docs/en/mcp)
