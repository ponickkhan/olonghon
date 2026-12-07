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

## Adapt an existing service

1. Give the action a versioned name and list its required input fields. This connector accepts flat objects of nonempty strings. It rejects missing and extra fields. The `allow` map requires an exact match to one listed value for **each** policy field. At least one explicit rule is required. [Example configuration](../examples/task-service/actions.json)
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

Connect a [gateway client](../deploy/gateway/README.md#connect-a-client). Both gateway roles can use `list_actions` to see names, descriptions and required fields. A writer can call `submit_action` with `operation_id`, `action`, and `input`. A reader can inspect the resulting `get_receipt`. The gateway shares receipts among callers in one workspace. The local REST and Compose MCP launch modes use separate journals.
