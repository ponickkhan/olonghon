"""Run the README's lost-reply and policy-denial demo in the caller's Stripe sandbox."""
import getpass
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import signal
import subprocess
import sys
import tempfile
from urllib.error import HTTPError
from urllib.parse import urlencode
from urllib.request import build_opener, HTTPRedirectHandler, Request
import uuid

GATEWAY_REV = "300619cb3e092b6ae21439b485c7e2df12ff7ec9"
UPSTREAM = "https://github.com/ponickkhan/olonghon.git"
ACTION = "stripe.test.invoice_credit.v1"
SUBMIT = "submit_stripe_test_credit"


class DemoError(Exception):
    pass


def require(ok, message):
    if not ok:
        raise DemoError(message)


def say(message):
    print(message, flush=True)


def test_key():
    key = os.environ.pop("OLONGHON_STRIPE_TEST_KEY", "")
    if not key and sys.stdin.isatty():
        key = getpass.getpass("Stripe sandbox secret or restricted key (hidden): ")
    require(re.fullmatch(r"(sk|rk|rkcs)_test_[A-Za-z0-9]+", key),
            "Provide a Stripe sandbox key at the prompt or in OLONGHON_STRIPE_TEST_KEY.")
    return key


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


class Stripe:
    def __init__(self, key):
        self.key = key
        self.http = build_opener(NoRedirect())

    def request(self, path, form=None, idempotency_key=None):
        headers = {"Authorization": "Bearer " + self.key, "Stripe-Version": "2026-11-18.endive"}
        if idempotency_key:
            headers["Idempotency-Key"] = idempotency_key
        body = None if form is None else urlencode(form).encode()
        req = Request("https://api.stripe.com/v1/" + path, body, headers)
        try:
            with self.http.open(req, timeout=30) as response:
                return json.load(response)
        except HTTPError as exc:
            raise DemoError(f"Stripe returned HTTP {exc.code}. Check the sandbox key and its customer and balance-transaction permissions.") from None

    def customer(self, operation):
        obj = self.request("customers", {"description": "Olonghon README demo",
                                         "metadata[olonghon_demo]": operation}, operation + "-customer")
        require(obj.get("livemode") is False and re.fullmatch(r"cus_[A-Za-z0-9]+", obj.get("id", "")),
                "Stripe did not return a test customer.")
        return obj["id"]

    def check_ledger(self, customer, operation, credited):
        obj = self.request("customers/" + customer)
        # Two rows are enough to disprove uniqueness on this fresh customer.
        page = self.request(f"customers/{customer}/balance_transactions?limit=2")
        rows = page["data"]
        count = 1 if credited else 0
        require(obj["id"] == customer and obj["livemode"] is False, "Unexpected Stripe customer or mode.")
        require(page["has_more"] is False and len(rows) == count and obj["balance"] == -25 * count,
                f"Expected {count} Stripe transaction(s) and a {-25 * count} cent balance. "
                f"Read {len(rows)} row(s), has_more={page['has_more']}, balance={obj['balance']} cents.")
        if credited:
            tx = rows[0]
            key = hashlib.sha256(("demo-agent\0" + operation).encode()).hexdigest()
            require(tx["object"] == "customer_balance_transaction" and tx["type"] == "adjustment" and
                    tx["livemode"] is False and tx["customer"] == customer and tx["amount"] == -25 and
                    tx["currency"] == "usd" and tx["metadata"].get("olonghon_operation_key") == key and
                    re.fullmatch(r"cbtxn_[A-Za-z0-9]+", tx["id"]), "Stripe returned an unexpected adjustment.")
        return {"transaction_ids": [tx["id"] for tx in rows], "balance_cents": obj["balance"]}


def client_events(command, room, env):
    result = subprocess.run(command, cwd=room, env=env, stdin=subprocess.DEVNULL,
                            capture_output=True, text=True, timeout=240)
    require(result.returncode == 0, f"{command[0]} failed. Check its login, model access, and MCP support.")
    return [json.loads(line) for line in result.stdout.splitlines() if line.strip()]


def codex_submit(room, env, url, operation, amount_cents=25):
    args = ["codex", "exec", "--ephemeral", "--ignore-user-config", "--skip-git-repo-check",
            "-s", "read-only", "--json", "-c", f'mcp_servers.olonghon.url="{url}"',
            "-c", 'mcp_servers.olonghon.bearer_token_env_var="OLONGHON_ACCESS_TOKEN"',
            "-c", f'mcp_servers.olonghon.enabled_tools=["{SUBMIT}"]',
            "-c", f'mcp_servers.olonghon.tools.{SUBMIT}.approval_mode="approve"',
            f"Use only Olonghon's {SUBMIT} once for operation_id {operation}, amount_cents {amount_cents}. "
            "Report its receipt. Do not use shell, retry, or reconcile."]
    results = []
    for event in client_events(args, room, env):
        item = event.get("item", {})
        if event.get("type") == "item.completed" and item.get("type") == "mcp_tool_call":
            require(item.get("server") == "olonghon" and item.get("tool") == SUBMIT and
                    item.get("arguments") == {"operation_id": operation, "amount_cents": amount_cents} and
                    item.get("status") == "completed" and not item.get("error"), "Unexpected Codex MCP call.")
            results.append(item["result"]["structured_content"])
    require(len(results) == 1, "Expected one completed Codex submission.")
    return results[0]


def claude_check(room, env, url, operation, *, ledger_comparison=None):
    config = room / "claude-mcp.json"
    config.write_text(json.dumps({"mcpServers": {"olonghon": {
        "type": "http", "url": url, "headers": {"Authorization": "Bearer ${OLONGHON_ACCESS_TOKEN}"}}}}))
    names = ["mcp__olonghon__get_receipt"]
    if ledger_comparison is None:
        names.append("mcp__olonghon__reconcile_receipt")
        prompt = (f"Use Olonghon get_receipt and then reconcile_receipt, once each, for operation_id {operation}. "
                  "Report both statuses and the provider reference. Do not submit a credit.")
    else:
        prompt = (f"Read operation_id {operation} once with Olonghon get_receipt. "
                  "Compare the independent Stripe API snapshots immediately before and after this request: "
                  f"{json.dumps(ledger_comparison)}. "
                  "Return only a JSON object with these fields: receipt_status (from the tool), "
                  "ledger_changed (boolean), and transaction_ids (the final Stripe list).")

    args = ["claude", "-p", "--no-session-persistence", "--strict-mcp-config", "--mcp-config", str(config),
            "--tools", "", "--allowedTools", *names, "--output-format", "stream-json", "--verbose", "--",
            prompt]
    calls, results = {}, []
    report = ""
    for event in client_events(args, room, env):
        if event.get("type") == "result" and not event.get("is_error"):
            report = event.get("result", "")
        for block in event.get("message", {}).get("content", []):
            if not isinstance(block, dict):
                continue
            if block.get("type") == "tool_use":
                require(block.get("input") == {"operation_id": operation}, "Unexpected Claude Code tool input.")
                calls[block["id"]] = block["name"]
            elif block.get("type") == "tool_result":
                require(not block.get("is_error"), "Claude Code reported an MCP tool error.")
                content = block["content"]
                if isinstance(content, list):
                    content = next(c["text"] for c in content if c.get("type") == "text")
                results.append((calls[block["tool_use_id"]], json.loads(content)))
    require(list(calls.values()) == names and [name for name, _ in results] == names,
            "Claude Code did not complete the requested receipt checks.")
    if ledger_comparison is not None:
        summary = json.loads(report.strip().removeprefix("```json").removesuffix("```").strip())
        require(summary.get("receipt_status") == "denied" and summary.get("ledger_changed") is False and
                summary.get("transaction_ids") == ledger_comparison["after"]["transaction_ids"],
                "Claude Code did not confirm the denial and unchanged Stripe ledger.")
    return [receipt for _, receipt in results]


def check_receipt(receipt, operation, customer, status, reference=None, *, amount_cents=25):
    require(receipt.get("id") == operation and receipt.get("action") == ACTION and
            receipt.get("input") == {"customer": customer, "amount_cents": amount_cents} and
            receipt.get("status") == status and receipt.get("reference") == reference,
            f"Expected a {status} receipt bound to this request and Stripe reference.")


def demo(root, key):
    operation = "demo-" + uuid.uuid4().hex
    say(f"Starting Stripe sandbox trial {operation}")
    # Fetch one immutable gateway revision while that integration is under review.
    src = root / "gateway"
    subprocess.run(["git", "init", "-q", str(src)], check=True)
    subprocess.run(["git", "-C", str(src), "fetch", "-q", "--depth=1", UPSTREAM, GATEWAY_REV], check=True)
    subprocess.run(["git", "-C", str(src), "checkout", "-q", "--detach", GATEWAY_REV], check=True)
    deploy = src / "deploy/gateway"
    fault = root / "fault.yaml"
    fault.write_text('services:\n  gateway:\n    command: ["--listen","0.0.0.0:8788","--lose-first-stripe-reply"]\n')
    room = root / "clients"
    room.mkdir()
    token = secrets.token_hex(32)
    env = {k: v for k, v in os.environ.items() if "STRIPE" not in k.upper() and not k.startswith("OLONGHON_")}
    agents = {**env, "OLONGHON_ACCESS_TOKEN": token}
    read_token = secrets.token_hex(32)
    hosting = {**env, "OLONGHON_PG_PASSWORD": secrets.token_hex(32),
               "OLONGHON_PG_ADMIN_PASSWORD": secrets.token_hex(32), "OLONGHON_GATEWAY_TOKEN": token,
               "OLONGHON_READ_TOKEN": read_token,
               "OLONGHON_GATEWAY_PORT": "0", "OLONGHON_STRIPE_TEST_KEY": key,
               "OLONGHON_STRIPE_TEST_CUSTOMER": "cus_BuildOnly"}
    compose = ["docker", "compose", "-p", "olonghon-" + operation, "--env-file", os.devnull,
               "-f", str(deploy / "compose.yaml"), "-f", str(deploy / "stripe-test.yaml"), "-f", str(fault)]

    def docker(*args, capture=False):
        return subprocess.run([*compose, *args], cwd=deploy, env=hosting, check=True,
                              capture_output=capture, text=True)

    def gateway_url():
        address = docker("port", "gateway", "8788", capture=True).stdout.strip()
        require(re.fullmatch(r"127\.0\.0\.1:[0-9]+", address), "Expected a loopback gateway.")
        return "http://" + address + "/mcp"

    stripe = Stripe(key)
    try:
        say("Building the pinned gateway…")
        docker("build", "gateway")
        customer = stripe.customer(operation)
        say(f"Created sandbox customer {customer}")
        stripe.check_ledger(customer, operation, False)
        hosting["OLONGHON_STRIPE_TEST_CUSTOMER"] = customer
        docker("up", "-d", "--wait", "--wait-timeout", "120")
        url = gateway_url()
        say("Codex is submitting a 25¢ invoice credit…")
        first = codex_submit(room, agents, url, operation)
        check_receipt(first, operation, customer, "unknown")
        credited = stripe.check_ledger(customer, operation, True)
        reference = credited["transaction_ids"][0]
        say(f"Codex: unknown. Stripe: one adjustment, {reference}.")
        before, verified = claude_check(room, agents, url, operation)
        check_receipt(before, operation, customer, "unknown")
        check_receipt(verified, operation, customer, "verified", reference)
        require(stripe.check_ledger(customer, operation, True) == credited, "Stripe reference changed.")
        say("Claude Code: unknown → verified. Restarting the gateway and replaying from Codex…")
        docker("restart", "gateway")
        docker("up", "-d", "--wait", "--wait-timeout", "120")
        url = gateway_url()
        require(codex_submit(room, agents, url, operation) == verified, "Codex replay changed the receipt.")
        before_denial = stripe.check_ledger(customer, operation, True)
        require(before_denial == credited, "Stripe ledger changed on replay.")
        say(f"PASS: same receipt after restart. Stripe confirms 1 transaction, −$0.25, {reference}.")
        denied_id = operation + "-over-limit"
        say(f"Codex is requesting 101¢ against the 100¢ limit using a fresh ID: {denied_id}")
        denied = codex_submit(room, agents, url, denied_id, amount_cents=101)
        check_receipt(denied, denied_id, customer, "denied", amount_cents=101)
        after_denial = stripe.check_ledger(customer, operation, True)
        require(after_denial == before_denial, "Stripe ledger changed after the denied request.")
        say("Codex: denied. Claude Code is reading the receipt and comparing both Stripe snapshots…")
        stored, = claude_check(room, {**env, "OLONGHON_ACCESS_TOKEN": read_token}, url, denied_id,
                               ledger_comparison={"before": before_denial, "after": after_denial})
        require(stored == denied, "Claude Code read a different denial receipt.")
        say(f"PASS: Claude confirmed denied, with no provider reference. Stripe still has "
            f"1 transaction, −$0.25, {reference}.")
    finally:
        docker("down", "--volumes", "--rmi", "local", "--remove-orphans")


def main():
    for name in ("git", "docker", "codex", "claude"):
        require(shutil.which(name), f"Install {name} before running this demo.")
    key = test_key()
    for command, message in [
        (["docker", "compose", "version"], "Install Docker Compose v2."),
        (["docker", "info"], "Start Docker first."),
        (["codex", "login", "status"], "Sign in with codex login first."),
        (["claude", "auth", "status"], "Sign in with claude auth login first."),
    ]:
        result = subprocess.run(command, capture_output=True, timeout=30)
        require(result.returncode == 0, message)
    with tempfile.TemporaryDirectory(prefix="olonghon-stripe-demo-") as tmp:
        demo(Path(tmp).resolve(), key)


if __name__ == "__main__":
    def interrupt(signum, frame):
        raise KeyboardInterrupt

    signal.signal(signal.SIGTERM, interrupt)
    try:
        main()
    except KeyboardInterrupt:
        sys.exit("Demo interrupted.")
    except (DemoError, OSError, ValueError, KeyError, StopIteration, subprocess.SubprocessError) as exc:
        sys.exit(f"Demo stopped: {exc}")
