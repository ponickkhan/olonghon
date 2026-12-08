# Olonghon SDK

Olonghon authorizes agent actions, records intent before dispatch and verifies the outcome against the provider.

```sh
npm install olonghon-sdk
npx olonghon-sdk self-test
```

The self-test runs offline after installation. It simulates a lost reply and checks that the provider recorded exactly one credit. It also checks mapped readback with zero, one and two candidate records. The package bundles the native CLI for macOS, Linux and Windows on x64 and ARM64.

To use an HTTP service you own, save its action configuration as `actions.json` and run:

```sh
npx olonghon-sdk serve --actions ./actions.json --state .olonghon
```

The bundled REST runtime starts on `http://127.0.0.1:8787` and persists receipts in `.olonghon`. [Configuration example and HTTP service contract](https://github.com/ponickkhan/olonghon/blob/main/docs/http-actions.md#run-from-pip-or-npm)

For a staging trial, add `--lose-first-reply` to the serve command. Submit once, reconcile by reading the service record, and replay with the same operation ID. [Map your existing API and try a lost reply](https://github.com/ponickkhan/olonghon/blob/main/docs/http-actions.md#map-an-existing-api)

Run `npx olonghon-sdk stack --role=api` with `OLONGHON_DATABASE_URL` set to your PostgreSQL connection URL to use the shared journal. Repeated concurrent submissions reuse one dispatch claim.

For an SDK walkthrough and the shared runtime, see the [Olonghon quickstart](https://github.com/ponickkhan/olonghon#install-an-sdk).
