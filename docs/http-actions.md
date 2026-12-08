# Connect an HTTP action

Olonghon loads a host-owned action configuration at startup. Callers supply a stable operation ID and input. The host chooses the endpoint, credentials, allowed values, and action version. The same configuration works with the local REST runtime and the self-hosted MCP gateway.

## Run from pip or npm

In a project directory with your own `actions.json`, choose either SDK. Each package includes the local REST runtime for macOS, Linux and Windows on x64 and ARM64.

**Python 3.9+** (use a virtual environment):

```sh
python -m pip install -U olonghon-sdk
olonghon-sdk serve --actions ./actions.json --state .olonghon
```

**Node 18+**:

```sh
npm install olonghon-sdk
npx olonghon-sdk serve --actions ./actions.json --state .olonghon
```

For example, to connect a service that creates support tasks, save this as `actions.json` and replace the URL with your service’s endpoint:

```json
{
  "actions": [{
    "name": "tasks.create.v1",
    "description": "Create a task in a named work queue.",
    "endpoint": "https://your-service.example/tasks",
    "fields": ["queue", "title"],
    "allow": {"queue": ["support"]}
  }]
}
```

Leave the runtime running. From a second terminal in the same environment, submit through the installed client:

```python
from olonghon_sdk import Olonghon
receipt = Olonghon().submit("intake-42", "tasks.create.v1",
                           {"queue": "support", "title": "Follow up on onboarding"})
print(receipt)
```

Or in a Node ES module:

```js
import { Olonghon } from "olonghon-sdk";
const client = new Olonghon();
console.log(await client.submit("intake-42", "tasks.create.v1", {
  queue: "support", title: "Follow up on onboarding"
}));
```

Both clients default to the runtime at `http://127.0.0.1:8787`. Reuse the same state directory and operation ID on restart to keep receipts and replay protection. The service implements the write and readback contract below.

## Try a task service

With Go and Python 3 installed, start the included task service from a source checkout:

```sh
python3 examples/task-service/service.py
```

In a second terminal, start the runtime:

```sh
go run ./cmd/olonghon serve --actions examples/task-service/actions.json --state .olonghon/tasks
```

From a third terminal, create one task using the Python SDK in the checkout:

```sh
PYTHONPATH=clients/python python3 - <<'PY'
from olonghon_sdk import Olonghon
client = Olonghon()
print(client.submit("intake-42", "tasks.create.v1", {
    "queue": "support", "title": "Follow up on onboarding"
}))
PY
```

Look up the same receipt from Node:

```sh
node --input-type=module -e "import { Olonghon } from './clients/typescript/index.js'; console.log(await new Olonghon().get('intake-42'))"
```

The task service writes to its own SQLite database. The receipt identifies the stored task. A fresh request for a different queue is denied before dispatch. Reusing `intake-42` with different input returns a conflict. For an automated cross-language check including a restart, run `python3 tests/http_actions.py` with Go, Python and Node installed.

## Map an existing API

The runtime bundled with either SDK can call an existing JSON endpoint and verify the result through a separate GET on the same origin. Start with the [inventory actions.json](../examples/mapped-api/actions.json). This example uses the following mappings.

| Action input or evidence | Write to the inventory API | Read from the inventory API |
| --- | --- | --- |
| Number of units | `item.count` | `matches.0.reserved_units` |
| Priority flag | `expedite` | `matches.0.expedited` |
| Operation key | `X-Request-ID` header and `metadata.external_id` | `matches.0.external_id` |
| Provider receipt number | Assigned by the service | `matches.0.hold_number` |

1. Set `endpoint` to your write URL. List the required caller fields in `fields` and their permitted values in `allow` for the fields you want to restrict. Input values default to nonempty strings. Declare booleans and integers under `types`. Integers must be JSON integer literals between −9007199254740991 and 9007199254740991. Policy choices are written as strings, including `"true"` and `"2"`.
2. In `request.fields`, map every input to its destination in the service’s JSON object. Choose POST (default), PUT or PATCH. Set `key_header`, `key_field`, or both to deliver Olonghon’s stable provider key. With neither set, Olonghon uses the `Idempotency-Key` header.
3. In `readback.path`, place `{key}` in a path segment or query value, such as `/v2/holds/search?external_id={key}`. Choose a lookup that uniquely identifies the write. Set `key`, `reference`, and every entry in `fields` to paths in the returned record. Use dots for nested objects and zero-based indexes for returned arrays. The reference may be a string or a signed 64-bit integer. If a record can exist before the write takes effect, use `when` to require an applied status from the service.
4. Keep the existing operation ID on retry. A lost write reply leaves the receipt `unknown`. Reconcile reads the service record using GET. A 404, missing evidence, or a pending status keeps the receipt open. A complete applied record with a different key or different input produces `needs_review`. A matching record produces `verified`.

For a lookup that returns a list, add `exactly_one` inside `readback`. Set `items` to the array path (or `"$"` for a top-level array). Map the key, reference and input fields from element zero of that array. If your API paginates, set `total` to the path of its exact integer count across all matching records. With no total, the query must return all matches or at least the first two from the start of a complete search.

For example, an OpenSearch mapping can use:

```json
"exactly_one": {"items": "hits.hits", "total": "hits.total.value"}
```

Request an exact count with `track_total_hits=true` and use `when` to require `"hits.total.relation": "eq"` before verifying. Zero results, a missing or malformed required count, or incomplete single-record evidence leave the receipt `unknown`. One result must still match the original key and input. Two or more returned items or a total greater than one produce a durable `needs_review` receipt with no provider reference. Replays never resend. Omitting `exactly_one` preserves the original mapping behavior. The rule evaluates evidence available at reconciliation time. Previously verified receipts are replayed from the journal.

The service must already store or expose a key known before dispatch and provide independent readback of the applied values. If the only lookup uses an ID returned exclusively in the lost reply, this configuration cannot establish the outcome. Scope direct write credentials to the gateway where mediation is required.

Run the lost-reply check from this checkout with Go and Python 3 installed. It starts a local inventory API and a proxy, drops the successful write’s reply, restarts Olonghon, reconciles and checks the provider’s database for exactly one write attempt and one reservation.

```sh
python3 tests/mapped_http_actions.py
```

To exercise recovery against your own **staging API**, install either SDK as shown above. Save your mapping in the project as `actions.json` and start the bundled runtime with the matching command.

```sh
# pip
olonghon-sdk serve --actions ./actions.json --state .olonghon --lose-first-reply

# npm
npx olonghon-sdk serve --actions ./actions.json --state .olonghon --lose-first-reply
```

Use a test record and a fresh operation ID. The switch discards the first successful write acknowledgement in that runtime process. The service receives a real write.

```python
from olonghon_sdk import Olonghon

client = Olonghon()
data = {"site": "east", "sku": "BIN-3", "units": 2, "priority": False}
first = client.submit("staging-hold-42", "stock.reserve.v2", data)
assert first["status"] == "unknown"
verified = client.reconcile("staging-hold-42")
assert verified["status"] == "verified"  # Reconcile again if readback is still pending.
assert client.submit("staging-hold-42", "stock.reserve.v2", data) == verified
print(verified["reference"])
```

Check the printed reference in the provider’s own records. Retain the state directory and operation ID when repeating the check for that write.

The same mapping works through the REST SDKs and the MCP gateway built from this checkout. The two mapping blocks are optional and independent. Omit either to use the default contract for that side.

## Default HTTP contract

1. Give the action a versioned name and list its required input fields. The default input is a flat object of nonempty strings. It rejects missing and extra fields. The `allow` map requires an exact match to one listed value for **each** policy field. At least one explicit rule is required. [Example configuration](../examples/task-service/actions.json)
2. Implement **POST** at the configured endpoint. The JSON body is the validated action input. Use the `Idempotency-Key` header to identify and deduplicate the write. Return a 2xx status when accepted. Olonghon also needs a matching readback before it reports success.
3. Implement **GET** at `<endpoint>/<key>`. Read the effect from the service’s records. Return HTTP 200 with the operation key, a stable service reference, and the input fields as actually applied. Return 404 while the outcome is unknown.

```json
{"key":"<received idempotency key>","reference":"task-1","input":{"queue":"support","title":"Follow up on onboarding"}}
```

An uncertain write leaves an `unknown` receipt. Reconciliation performs GET only. A mismatched recorded effect goes to `needs_review`. If an existing API cannot look up an effect by the key, an adapter must maintain a reliable mapping to its provider record. Keep direct write credentials on the service side and restrict other routes that could bypass the gateway.

Use HTTPS for service endpoints outside loopback. For a service requiring a bearer token, set `bearer_env` in that action’s configuration to the **name** of a host environment variable. Set the variable before launching the runtime. The connector sends the token on both write and readback requests and does not follow redirects. Keep old action versions and their readback routes available while receipts remain unresolved.

## Connect an MCP client

Set the endpoint to a URL reachable from the gateway container. For the standard Compose launcher, use `bearer_env: "OLONGHON_CONNECTOR_TOKEN"` if authentication is required and export that variable before launch. Run:

```sh
./deploy/gateway/start.sh --actions path/to/actions.json
```

Connect a [gateway client](../deploy/gateway/README.md#connect-a-client). Both gateway roles can use `list_actions` to see names, descriptions, required fields and their configured types. A writer can call `submit_action` with `operation_id`, `action`, and `input`. A reader can inspect the resulting `get_receipt`. The gateway shares receipts among callers in one workspace. The local REST and Compose MCP launch modes use separate journals.
