# Verify a lost reply with Stripe Billing

This optional gateway profile issues a USD invoice-balance credit to one dedicated Stripe sandbox customer. The host fixes the customer ID and sets a per-operation cap that defaults to 100 cents. To configure a persistent team gateway, follow the [billing pilot guide](billing-pilot.md). The MCP clients receive gateway credentials. The gateway alone needs a Stripe test key with permission to create and list customer balance transactions.

## Start the trial

Initialize the gateway as described in the [self-hosting guide](README.md). In a separate server shell set `OLONGHON_STRIPE_TEST_KEY` and `OLONGHON_STRIPE_TEST_CUSTOMER` from your secret store. Use a fresh test customer with a zero starting balance and an empty transaction history. Keep this customer bound to the same trial journal for the lifetime of its receipts.

From the checkout, run a separate local listener against that gateway's database. The option below discards the first successful Stripe credit response before the engine can record the outcome.

```sh
docker compose --env-file deploy/gateway/gateway.env \
  -f deploy/gateway/compose.yaml -f deploy/gateway/stripe-test.yaml build gateway
docker compose --env-file deploy/gateway/gateway.env \
  -f deploy/gateway/compose.yaml -f deploy/gateway/stripe-test.yaml \
  run --rm -p 127.0.0.1:8789:8788 gateway \
  --listen 0.0.0.0:8788 --lose-first-stripe-reply
```

In separate client shells, use the [Codex and Claude Code connection instructions](README.md#connect-a-client) with the Stripe-enabled endpoint at `http://127.0.0.1:8789/mcp`. In the Claude Code example, set `OLONGHON_MCP_URL` to that endpoint. Keep the Stripe key out of both client processes. The normal gateway and Temporal worker must also have a compatible adapter to reconcile this action. The stock worker only has the synthetic provider.

## Verify with two clients and the provider

1. Choose a fresh business operation ID. Ask Codex to call `submit_stripe_test_credit` once with that ID and `amount_cents=25`. The first result should be `unknown`.
2. Independently list the customer's balance transactions in Stripe. There should be one test-mode USD adjustment of `-25` cents. Record its `cbtxn_…` ID. Stripe uses a negative amount for a credit.
3. Ask Claude Code to call `get_receipt` followed by `reconcile_receipt` for the same operation. Expect `unknown`, then `verified` with that exact Stripe transaction ID.
4. Restart the Stripe-enabled gateway against the same PostgreSQL journal. Ask Codex to repeat the original tool call with the identical ID and amount. Expect the same verified reference. List the Stripe transactions again and check that the count remains one and the customer balance remains `-25` cents.

The adapter sends the engine's stable operation key in Stripe's idempotency header and transaction metadata. Reconciliation only lists transactions. It follows pagination, checks the amount, currency, customer, mode and transaction type, and requires one matching record. Missing evidence leaves the receipt unknown. Duplicate or inconsistent evidence sends it to manual review. A fresh business ID is a separate intent.

[Stripe customer balance transaction creation](https://docs.stripe.com/api/customer_balance_transactions/create) · [Transaction history](https://docs.stripe.com/api/customer_balance_transactions/list) · [Stripe idempotency](https://docs.stripe.com/api/idempotent_requests)
