# Try Olonghon on a support ticket

A billing operator can take an existing support ticket through a Stripe **sandbox** credit decision, then hand the ticket ID to a second person to check the result. The gateway serves one team, one dedicated test customer, and USD invoice-balance credits. Your ticketing system stays the source of the ticket ID. Operators copy the decision back to the ticket.

## Billing admin setup

On a team-controlled host with Git, Docker Compose 2.20.2+ and OpenSSL:

```sh
git clone https://github.com/ponickkhan/olonghon.git
cd olonghon
./deploy/gateway/start.sh --init-stripe
```

Edit the generated owner-only `deploy/gateway/stripe-pilot.env` on the host. Use a Stripe sandbox customer dedicated to this pilot. Keep that customer and its Stripe account paired with the journal so old receipts can still be reconciled.

| Setting | What to enter |
| --- | --- |
| `OLONGHON_STRIPE_TEST_KEY` | A Stripe test key with permission to create and list customer balance transactions on the pilot customer |
| `OLONGHON_STRIPE_TEST_CUSTOMER` | The dedicated sandbox customer ID, starting with `cus_` |
| `OLONGHON_STRIPE_MAX_CREDIT_CENTS` | Maximum USD cents per credit, inclusive. For example, `500` allows up to $5.00. The template starts at `100`. |

Run the following in a server shell without overrides for those settings. Compose gives exported shell variables precedence over the file.

```sh
./deploy/gateway/start.sh
curl -fsS -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8788/readyz
```

Expect HTTP 204. The script generates separate writer and reader credentials in `deploy/gateway/gateway.env` and starts PostgreSQL. Give operators only the writer token and reviewers only the reader token through your team's secret manager. Keep the admin checkout, Stripe credentials and database inaccessible to client users and their agents.

The gateway listens on loopback. A remote operator can use an SSH tunnel with an account authorized for forwarding. Replace `pilot-host` with the team host:

```sh
ssh -N -L 8788:127.0.0.1:8788 pilot-host
```

On each client's machine, set `OLONGHON_ACCESS_TOKEN` from its assigned secret and use the [Codex or Claude Code connection commands](README.md#connect-a-client). Claude can use a copy of the public `claude.mcp.json`. Ask the client to call `get_stripe_test_credit_policy`. Confirm the customer and cap before taking the first ticket.

## Walk one ticket through the gateway

1. Select a ticket with an agreed credit amount. Use its opaque ID as the permanent operation ID for that credit, e.g. `SUP-4821-credit-1`. IDs accept letters, digits, dots, underscores and hyphens, start with a letter or digit, and have a 128-character limit. Put the ID in the ticket before submitting. Send only the ID and integer USD cents to Olonghon. Ticket bodies, member details, card data and real customer IDs stay in the support system.
2. With the writer token, ask: “Call `submit_stripe_test_credit` for operation `SUP-4821-credit-1`, amount 125 cents. Give me the receipt status and provider reference.” Substitute the actual ticket ID and agreed amount. Every allowed credit goes to the configured sandbox customer.
3. With the reader token, ask: “Call `get_receipt` for `SUP-4821-credit-1`. Report the amount, status and Stripe reference.” For a verified credit, match its `cbtxn_…` reference and negative USD adjustment in the test customer's balance transaction history.
4. Record the operation ID, requested cents, status, and provider reference if present in the ticket. For a retry, use exactly the same operation ID and amount. A changed amount under the same ID produces `operation_conflict`. The reviewer can use `get_operation_conflict` to inspect the original and first rejected request.

| Receipt | Operator action |
| --- | --- |
| `verified` | Record the matching Stripe transaction ID. The same request returns the stored receipt. |
| `denied` | Record the policy decision. The gateway made no Stripe write for this operation. |
| `unknown` | Have a writer call `reconcile_receipt` with the original ID. This reads Stripe. Keep the ticket open if evidence is missing. |
| `needs_review` | Stop retries and have billing inspect Stripe and the stored receipt. |

Use one operation ID for the lifetime of an intended credit. A new ID can issue another credit. This pilot enforces a per-operation cap. Ticket eligibility, separate approvals, cumulative limits and who may open tickets remain team responsibilities. Both credentials represent the same workspace in the journal.

## Change the limit or restart

Edit the cents value in `stripe-pilot.env`, rerun `./deploy/gateway/start.sh`, and read the active policy from a client. New operations use the new limit. Earlier receipts keep their original decision, including denials. Keep the named PostgreSQL volume and the protected configuration files between starts. To stop while retaining the journal:

```sh
docker compose --env-file deploy/gateway/gateway.env -f deploy/gateway/compose.yaml down
```

This pilot uses on-demand Stripe reconciliation. For the deployment boundary and token rotation, see [Operate the pilot](README.md#operate-the-pilot).
