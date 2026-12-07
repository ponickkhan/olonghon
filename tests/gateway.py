"""Smoke-test a running gateway Compose deployment, including a gateway restart."""
import json
import subprocess
import uuid
from pathlib import Path
from urllib.request import Request, urlopen

ROOT = Path(__file__).resolve().parents[1]
DEPLOY = ROOT / "deploy/gateway"
COMPOSE = ["docker", "compose", "--env-file", "gateway.env", "-f", "compose.yaml"]
VERSION = "2025-06-18"


def main():
    with urlopen("http://127.0.0.1:8788/", timeout=10) as preview:
        assert preview.url.endswith("/tickets/preview")
        assert 'id="share"' in preview.read().decode()
        assert "connect-src 'none'" in preview.headers["Content-Security-Policy"]
    settings = dict(line.split("=", 1) for line in (DEPLOY / "gateway.env").read_text().splitlines())
    endpoint = "http://127.0.0.1:8788/mcp"
    headers = {
        "Content-Type": "application/json",
        "Accept": "application/json, text/event-stream",
        "MCP-Protocol-Version": VERSION,
        "Authorization": "Bearer " + settings["OLONGHON_GATEWAY_TOKEN"],
    }

    def rpc(method, params, notification=False):
        message = {"jsonrpc": "2.0", "method": method, "params": params}
        if not notification:
            message["id"] = 1
        with urlopen(Request(endpoint, json.dumps(message).encode(), headers), timeout=10) as resp:
            if not notification:
                return json.load(resp)["result"]

    def connect():
        result = rpc("initialize", {"protocolVersion": VERSION, "capabilities": {},
                                    "clientInfo": {"name": "deployment-test", "version": "1"}})
        assert result["protocolVersion"] == VERSION
        rpc("notifications/initialized", {}, notification=True)

    def call(name, inputs):
        result = rpc("tools/call", {"name": name, "arguments": inputs})
        assert not result.get("isError"), result["content"]
        return result["structuredContent"]

    connect()
    ticket = {"operation_id": "deploy-" + uuid.uuid4().hex, "account": "demo-account", "units": 25}
    receipt = call("submit_credit", ticket)
    assert receipt["status"] == "verified" and receipt["reference"]
    subprocess.run([*COMPOSE, "restart", "gateway"], cwd=DEPLOY, check=True)
    subprocess.run([*COMPOSE, "up", "-d", "--wait"], cwd=DEPLOY, check=True)
    connect()
    assert call("get_receipt", {"operation_id": ticket["operation_id"]}) == receipt
    assert call("submit_credit", ticket) == receipt
    print("PASS: the authenticated MCP receipt and replay survived a gateway restart.")


if __name__ == "__main__":
    main()
