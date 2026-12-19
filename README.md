# <img src="internal/ticketpreview/Olonghon-River-Teal-Mark.svg" width="40" height="40" alt=""> Olonghon

Developer preview 0.2.0-alpha.12 · MIT

Olonghon mediates actions proposed by AI agents. The host registers an action contract and a deterministic authorization policy. The runtime journals the approved input before dispatch and checks the provider’s record before reporting success. Any client can submit an intent over REST.

## Embedded investigations · v0.3 development preview

Give an authenticated client temporary access to selected reads. A host approval covers repeated calls within a project, resource revision, time limit and budget. The host owns credentials and executes each read. The Go package runs in process with no service setup.

```sh
go run ./examples/embedded
go run ./examples/shurongo-investigation
```

The second command uses Python 3 with SQLite for disposable data and a real MCP stdio client. It diagnoses a failed job, checks the filtered output and prints a private audit path. This branch contains the preview source. The released Python and npm packages still expose the action runtime.

[Try Claude Code and Codex on macOS](docs/integrations/local-investigation.md) · [Quickstart](docs/embedded-sdk.md) · [Swift](docs/integrations/swift.md) · [MCP](docs/integrations/mcp.md) · [Validation and release decision](docs/validation/shurongo-e2e.md)

## Connect your own tool

Install either SDK and start the bundled runtime with `olonghon-sdk serve --actions ./actions.json` (npm: `npx olonghon-sdk serve --actions ./actions.json`). [Run from pip or npm](docs/http-actions.md#run-from-pip-or-npm)

Give Olonghon a versioned action name, its required fields, an allow rule, and an HTTP endpoint in a host-owned [configuration file](examples/task-service/actions.json). Your service can run in any language. It accepts the action with an idempotency key and exposes a lookup by that key so Olonghon can verify what happened.

If your API already accepts a client key and can look up the resulting record, the runtime bundled with either SDK can map its existing JSON formats in `actions.json`. The inventory example includes a repeatable test that drops a successful write’s reply and counts the records after recovery. [Map an existing API](docs/http-actions.md#map-an-existing-api)

For example, a task service can allow a support agent to create tasks in the `support` queue. A Python client can submit the task, a TypeScript client can retrieve its receipt, and an MCP client can discover configured actions with `list_actions`. [Connect a service and run the task example](docs/http-actions.md)

Use Olonghon from **Codex or Claude Code** with the [self-hosted MCP gateway](deploy/gateway/README.md). Both clients can work on the same operation and verify its receipt.

**First billing team?** [Self-host the Stripe sandbox pilot and work a support ticket](deploy/gateway/billing-pilot.md). Set your own USD credit limit, issue a credit using your ticket ID, and have a teammate check the receipt.

## Walk through a billing review

A fictional member’s dues ended on February 28, but an $18 March invoice was drafted. The operator has the cancellation confirmation and invoice. One check remains before the credit can go to an approver. Did the payment settle, and does the ledger show a prior credit?

From a clone of this repository with Docker running (Compose v2.20.2+), Python 3.9+, and Make, run:

```sh
make review-demo
```

Open the local URL printed in the terminal and use the generated sample sign-ins. The command loads the fictional worksheet into a separate gateway and database. Its default port is 8789. If that port is busy, run `OLONGHON_REVIEW_DEMO_PORT=8790 make review-demo`.

**1. Open the case as the operator.** The timeline shows the draft after the last day of membership. **Hold for evidence** identifies the outstanding payment check.

![Operator view of the sample March dues case showing the $18 draft, billing timeline, and one open evidence check.](docs/demo/cancellation-review/operator.png)

**2. Record the finding and share.** In **Edit evidence**, under **Settlement and prior credits**, choose **Full charge settled and remains uncredited**. Paste this sample source reference:

> Sample receipt R-018 shows $18.00 settled on March 3. The sample ledger lists no return or prior credit as of March 5.

The requested $18 is within the $25 team limit. The preview changes to **Ready for authorized review**. The operator selects **Save evidence**, then **Share with reviewer**.

<details>
<summary>See the decision preview before saving</summary>

![Evidence editor with the sample receipt, requested credit, team limit, and updated decision before saving.](docs/demo/cancellation-review/edit-evidence.png)

</details>

**3. Open the link as the reviewer.** Copy the review link, open it in a private browser window on the same computer, and sign in as `reviewer` with the printed password. The reviewer can expand the saved sources and copy a ticket note. The link keeps this version even if the operator later edits the case. Issuing a credit requires a separate authorized action.

![Read-only reviewer snapshot showing zero open checks and the sample settlement reference for the $18 request.](docs/demo/cancellation-review/reviewer.png)

Run `make review-demo-stop` to stop the sample. Running `make review-demo` again from the same checkout restores the saved review and prints the same sign-ins. [Starting worksheet](docs/demo/cancellation-review/sample.json) · [Set up a workspace for your own cases](deploy/gateway/README.md#signed-in-local-review)

For a standalone worksheet, open **New preview** in the [default gateway](http://127.0.0.1:8788/). Anyone with a standalone worksheet link can read its contents. [Standalone preview and handoff](deploy/gateway/README.md#review-a-cancellation-ticket)

## How policy mediation works

![An agent submits an intent. Olonghon checks host policy and journals the decision. A fresh allowed operation can reach the provider. Readback determines the receipt status.](docs/architecture/policy-mediation.svg)

In the bundled example, host policy allows `demo-agent` to issue up to 100 credits to `demo-account`. A request for 101 is journaled as `denied` and stops there.

If a provider applies a credit and its reply gets lost, the receipt stays `unknown`. Reconciliation reads the provider’s record using the original key. Once the evidence matches, the receipt becomes `verified`. Replaying the same operation ID and input returns that receipt. Changing the action or input under the same ID produces a conflict.

This boundary depends on the host keeping provider write credentials in the adapter. [See the action engine](action/engine.go) and [receipt states](#receipts-and-recovery).

## Watch a Stripe credit survive a lost reply

![Side-by-side replay. Codex submits a 25-cent credit and receives an unknown receipt. Claude Code verifies it. After replay, Codex requests $1.01 on a fresh ID. Claude reads the denial and Stripe still shows only the original 25-cent credit.](docs/demo/stripe-credit-replay.gif)

The left panel follows Codex and Claude Code. The right panel shows the customer’s Stripe sandbox ledger. The 25¢ credit survives a lost reply and a replay. Codex then requests **$1.01** under a fresh operation ID. The host’s **$1.00 per-credit limit** produces a `denied` receipt. Claude reads it and compares the Stripe snapshots taken before and after the request. Both show the same 25¢ adjustment and a −$0.25 balance. [Stripe integration and trial instructions](https://github.com/ponickkhan/olonghon/blob/300619cb3e092b6ae21439b485c7e2df12ff7ec9/deploy/gateway/stripe-test.md)

**Run this demo in your own Stripe sandbox.** From a clone of this repository, run:

```sh
make stripe-demo
```

Have Git, Make, Python 3.9+, Docker with Compose 2.20.2+, and signed-in Codex and Claude Code CLIs available. Enter your Stripe sandbox key at the hidden prompt, or supply it through `OLONGHON_STRIPE_TEST_KEY`. The key needs permission to create and read customers and customer balance transactions. The clients use your normal model access.

Each run creates a new sandbox customer and checks both the allowed credit and the over-limit request. The runner reads Stripe directly and gives Claude the before-and-after transaction IDs and balances. For the denial check, Claude has a read-only gateway credential. The final pass requires a stored denial without a provider reference and exactly one Stripe transaction: the original credit. The demo fetches the pinned gateway source, removes its temporary Docker project and local journal on exit, and leaves the test customer and credit in Stripe for inspection.

## Try Olonghon in one minute

Install either SDK and run its bundled CLI. The self-test uses temporary files on your machine and runs offline after installation. It simulates a lost reply, reopens the journal, and checks that exactly one synthetic credit was applied. It also checks mapped readback with zero, one and two candidate records.

[![Python SDK session showing a lost reply, a verified credit and a replay that returns the same receipt.](docs/demo/verified-replay.png)](docs/demo/README.md)

[Watch the 27-second walkthrough and follow the commands](docs/demo/README.md) · [Download the video (MP4)](docs/demo/credit-walkthrough.mp4?raw=1)

## Install an SDK

**Python 3.9+** · Run in a virtual environment.

```sh
pip install olonghon-sdk
olonghon-sdk self-test
```

You can also use `python -m olonghon_sdk self-test` to select the CLI in a specific Python environment.

**Node 18+ / TypeScript** · Run in your project directory.

```sh
npm install olonghon-sdk
npx olonghon-sdk self-test
```

Both packages include the native CLI for macOS, Linux and Windows on x64 and ARM64. The launcher selects the matching executable locally. Go, Docker, API keys and a running service are unnecessary for the self-test. Clients installed before the bundled CLI release can upgrade with `pip install --upgrade olonghon-sdk` or `npm install olonghon-sdk@latest`.

To try the SDK against the embedded runtime, replace `self-test` with `serve --lose-first-reply` in the launcher command above.

In a second terminal, use the Python example below or run this JavaScript from the directory where you installed the package.

```sh
node --input-type=module <<'JS'
import { Olonghon } from 'olonghon-sdk';
const client = new Olonghon();
const receipt = await client.submit('first-credit', 'credits.issue.v1', {account: 'demo-account', units: 25});
console.log(receipt.status, (await client.reconcile(receipt.id)).status);
JS
```

On a fresh sandbox the example prints `unknown verified`. Repeating it returns the verified receipt.

## Run the shared runtime

With an installed SDK and the shared services running, start the PostgreSQL-backed runtime with `olonghon-sdk stack` (Python) or `npx olonghon-sdk stack` (Node). Use `stack --role=api` to run just the API with PostgreSQL, or `stack --role=worker` to run the Temporal recovery worker.

From the source directory, run `make stack-run` with Go 1.26+, Make and Docker Compose v2. Compose starts PostgreSQL 17 and a persistent Temporal development server. The Go process starts the API and worker. The SDK examples below can connect immediately. Press Ctrl-C to stop the Go process, then run `make stack-down` to stop the services and retain their volumes.

| Component | Responsibility |
| --- | --- |
| Go API | Validate the action contract, evaluate host policy and claim the single dispatch opportunity. Serve receipts over REST. |
| PostgreSQL | Bind actor and operation ID to canonical input, persist the decision and coordinate concurrent API processes. |
| Temporal worker | Recheck uncertain provider outcomes after crashes. Retry readback up to eight times within three minutes. |
| Python and TypeScript clients | Submit stable operation IDs, read receipts and request reconciliation. Both use the same REST contract. |

To run the API and worker independently, start `make stack-up`, then run `go run ./cmd/olonghon-stack --role=api` and `go run ./cmd/olonghon-stack --role=worker` in separate terminals. The API can accept intents while the worker is offline. An unknown operation becomes eligible for background readback after two seconds. A stable Temporal workflow ID makes a repeated handoff safe. The workflow carries operation identifiers. Canonical action input stays in the journal.

The local API listens on 127.0.0.1 port 8787. The local PostgreSQL and Temporal ports are 55432 and 57233. Override the runtime connections with `OLONGHON_DATABASE_URL`, `OLONGHON_TEMPORAL_ADDRESS` and `OLONGHON_TEMPORAL_NAMESPACE`. Use one dedicated namespace per independent journal. The Compose profile uses development credentials, a single sandbox principal and a separate synthetic credit ledger in the same PostgreSQL database. Every provider mutation commits in its own transaction. Tenant authentication, credential isolation and a production Temporal deployment are deployment work.

## Run the embedded self-test

To run the same test from the Go source, use Go 1.26 or later. Go downloads the pinned dependencies on first use.

```sh
go run ./cmd/olonghon self-test
```

The demo issues 25 fictional service credits. The provider records them and loses its reply. The runtime reports `unknown`. The test reopens both databases, verifies the effect using the provider’s record, replays the request, rejects a changed amount under the original ID and denies a new over-limit operation. It checks the provider’s final ledger contains one effect. It uses a temporary directory and needs no accounts, credentials, LLM or running services.

## Use a client

For the embedded profile, start the single-principal local service. If the shared runtime is already running, go directly to the examples. The flag injects one lost reply after the first new allowed operation commits.

```sh
go run ./cmd/olonghon serve --lose-first-reply
```

In another terminal, run either example from the same source directory.

```sh
PYTHONPATH=clients/python python3 examples/credit.py
node examples/credit.mjs
```

Both examples use the same operation ID and input. Running the second example reuses the first receipt. Use a new ID for a genuinely new business intent. After a client transport error, retain the original ID and inputs. The default server persists state in `.olonghon/` and listens on 127.0.0.1 port 8787. The `--state` and `--port` options override those defaults.

For source development, the REST clients can be imported directly from their client directories. To build the distributable wheel and npm tarball with their native launchers on macOS or Linux, run `python3 scripts/package_sdks.py dist` in a Git checkout with Go, pip and npm installed. The Node ESM client includes TypeScript declarations.

```python
from olonghon_sdk import Olonghon

client = Olonghon()
receipt = client.submit("support-ticket-42", "credits.issue.v1",
                        {"account": "demo-account", "units": 25})
if receipt["status"] == "unknown":
    receipt = client.reconcile(receipt["id"])
print(receipt["status"], receipt.get("reference"))
```

## Review unresolved operations

From the source checkout, start the embedded runtime with `go run ./cmd/olonghon serve --lose-first-reply`. Open **http://127.0.0.1:8787/review** in a browser. The same view is available on the shared runtime’s API port. The service binds the view to the same local sandbox actor as the REST API.

To put a support ticket in the queue, submit this request in a second terminal against a fresh sandbox. Leave it unresolved for the operator.

```sh
curl -sS http://127.0.0.1:8787/v1/operations \
  -H 'Content-Type: application/json' \
  -d '{"id":"ticket-402","action":"credits.issue.v1","input":{"account":"demo-account","units":25}}'
```

Refresh the queue, open **ticket-402**, then select **Check provider record**. The receipt shows the requested input and, once verified, the provider reference. Returning to the queue shows the ticket has cleared. Missing evidence leaves an operation in the queue. Conflicting evidence is labeled **Evidence mismatch** for manual investigation. Viewing the queue and opening a receipt read only the journal. Checking the provider performs readback and can update the receipt. It never reissues the action.

## Bring an action

Implement the Go interface in `action/engine.go`. See `sandbox/credits.go` for a complete adapter and its independently persisted provider ledger.

| Contract method | Responsibility |
| --- | --- |
| Normalize | Validate all fields and produce deterministic JSON for the intended effect. Use integer quantities or another exact representation where appropriate. |
| Execute | Apply the effect using the supplied stable provider key. Keep credentials in the host. Return an error if the response is uncertain. |
| Observe | Look up that key at the provider. Return the observed key, provider reference and actual effect fields, or nil if the outcome is unknown. |

Pass versioned action names and your host policy to `action.Open`. Keep a compatible adapter available for operations pending reconciliation. The policy receives the trusted actor, action name and normalized input. In the example it allows a single actor to issue up to 100 units per operation for one account. A repeated denied intent retains its original denial.

```go
engine, err := action.Open("journal.db", map[string]action.Contract{
    "credits.issue.v1": provider,
}, hostPolicy)
```

The host supplies the actor to `Submit`, `Get` and `Reconcile`. The included HTTP server binds every request to the same sandbox actor. A deployed integration needs its own authenticated identity binding and control over every provider write path. An agent with direct provider credentials can bypass mediation.

## Receipts and recovery

| Status | Meaning |
| --- | --- |
| denied | Policy rejected this intent before dispatch. |
| unknown | Dispatch was durably claimed, but the provider effect is unverified. Reconciliation performs readback only. |
| verified | The provider returned the expected key and effect fields and a nonempty reference. |
| needs_review | Provider evidence failed a contract check. Inspect the provider record before taking further action. |

A given actor and operation ID bind one action and its normalized input. Different input under that ID yields HTTP 409. Different IDs represent separate intents. The host must supply a stable business ID across agent retries.

The journal and provider commit independently. A crash after the journal claim and before dispatch can leave an operation unknown with no external effect. Reconciliation withholds another write when readback cannot resolve that ambiguity. In the shared profile, exhausted background readback leaves the receipt unknown for operator investigation or a later explicit readback. Compensation and human approval are outside this preview. Provider evidence is only as trustworthy as the adapter. Use a versioned correction action with its own authorization for a later correction.

## REST

| Method | Path | Result |
| --- | --- | --- |
| POST | /v1/operations | Submit JSON with `id`, `action` and `input`. Returns a receipt, including for policy denials. |
| GET | /v1/operations/{id} | Read the persisted receipt for the current actor. |
| GET | /v1/operations/{id}/conflict | Read the first rejected change to the actor’s operation ID. Returns 404 when no conflict has been recorded. |
| POST | /v1/operations/{id}/reconcile | Try provider readback for an unknown receipt. |

A changed retry receives HTTP 409 with `code: operation_conflict`. The built-in journals keep the original receipt as observed at rejection, the first conflicting normalized request, and its UTC timestamp. Later conflicts preserve that first record. Use `get_conflict(id)` in the Python source SDK or `getConflict(id)` in the TypeScript source SDK. For the current execution status, read the original receipt. Older journals begin collecting evidence on upgrade. PostgreSQL schema v2 requires upgrading the API and worker together before restarting them.

The embedded profile uses bbolt for single-process local durability. The self-test and client service keep the synthetic provider ledger in a separate database. This embedded profile runs offline once Go dependencies have been cached.

## Development checks

```sh
make stack-test
```

The Go tests terminate a child process immediately after the provider commit, reopen both stores, submit 32 concurrent replays, and exercise missing or contradictory evidence. The client test starts a temporary loopback service, submits from Python, reconciles from Node, and checks the same receipt from both clients. The shared-runtime test kills the API after the provider has committed, starts a fresh API, checks that the receipt is still unknown, and starts the worker. It checks the completed workflow in Temporal and counts the effect in PostgreSQL. A separate PostgreSQL race test sends the same operation through two independent connection pools and counts calls to the provider. CI is configured to run the suite on pushes and pull requests. The full suite requires Go, Docker Compose, Make, Python 3.9+, Node 18+ and a Go race-detector toolchain.

### Publishing a release

Open **Actions → Cut an Olonghon release → Run workflow** on `main`. Select **alpha**, leave **Version** empty and click **Run workflow**. From `0.2.0-alpha.6`, Actions calculates tag `v0.2.0-alpha.7`, npm version `0.2.0-alpha.7` and Python version `0.2.0a7`. Each alpha increments the sequence number. After a beta, rc or stable version, **alpha** starts at `alpha.1` of the next patch. Choose **exact** to supply a specific version or start a different release line. Stable versions create a GitHub Release. Alpha, beta and rc versions create a prerelease. The workflow commits both manifests and the README version, pushes the commit and tag together, creates the release and waits for publishing and verification. Its run summary links to the tagged publisher. Select **Preview** to dry-run the proposed commit and tag, then rehearse publishing and fresh installs against the current published version.

The existing manual tag-and-release process also works. Publishing a GitHub Release manually starts **Release the Python and npm SDKs**.

The workflow builds both packages from the tagged commit, tests the same artifacts on Linux, macOS and Windows (x64 and ARM64), then publishes them through the registries’ trusted publishers. The npm publication uses the `latest` dist-tag, including for prereleases. PyPI and npm authenticate `ponickkhan/olonghon` and the workflow filename `publish-pypi.yml`, using GitHub environments `pypi` and `npm` respectively. After a partial publication, use **Re-run failed jobs** on the original run to reuse the tested artifacts. If the workflow itself needed a fix, run the corrected workflow from `main` with the original tag and its SDK artifact ID. It verifies the artifact belongs to that release, retests both packages and resumes publication. An existing version with different bytes fails the check.

Once both publishers succeed, **Verify published SDKs** checks the unpinned installs against the release, runs the bundled self-tests offline, exercises concurrent PostgreSQL requests, and checks OpenSearch duplicate receipts through both installed SDKs without Go. A search page with one hit and an exact total of two must yield `needs_review`. It allows 45 minutes for registry propagation. To rehearse, run the release workflow manually from `main` with the current published tag. It builds and tests the packages, checks the registry identities and runs the public install checks without uploading.

This is a local developer preview under the MIT license.
