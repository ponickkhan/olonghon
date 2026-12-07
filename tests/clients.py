"""Run both SDKs against a temporary local server. Requires Go, Python and Node."""
import os
from pathlib import Path
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "clients/python"))
from olonghon_sdk import Olonghon, OlonghonError


def main():
    with tempfile.TemporaryDirectory() as tmp:
        binary = Path(tmp) / "olonghon"
        subprocess.run(["go", "build", "-o", str(binary), "./cmd/olonghon"], cwd=ROOT, check=True)
        with subprocess.Popen([str(binary), "serve", "--port", "0", "--state", tmp, "--lose-first-reply"],
                              stdout=subprocess.PIPE, text=True) as server:
            try:
                line = server.stdout.readline().strip()
                if not line.startswith("Olonghon synthetic provider ready at http://127.0.0.1:"):
                    raise RuntimeError("Sandbox server did not start")
                base_url = line.split()[-1]
                client = Olonghon(base_url)
                value = {"account": "demo-account", "units": 25}
                assert client.submit("cross-client", "credits.issue.v1", value)["status"] == "unknown"
                subprocess.run(["node", str(ROOT / "tests/clients.mjs"), base_url], check=True)
                assert client.get("cross-client")["status"] == "verified"
                assert client.reconcile("cross-client") == client.submit("cross-client", "credits.issue.v1", value)
                try:
                    client.submit("cross-client", "credits.issue.v1", {**value, "units": 50})
                except OlonghonError as err:
                    assert err.status == 409
                else:
                    raise AssertionError("Changed input accepted")
                conflict = client.get_conflict("cross-client")
                assert conflict["rejected_request"]["input"]["units"] == 26  # First rejection, from Node.
                assert conflict["original_receipt"] == client.get("cross-client")
                print("PASS: Python and typed JS client share one operation, receipt, denial and conflict semantics.")
            finally:
                server.terminate()


if __name__ == "__main__":
    main()
