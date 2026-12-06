"""Exercise the Go API, persistent journal, and real Temporal worker with Compose."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import time
import uuid
from contextlib import ExitStack

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "clients/python"))
from olonghon_sdk import Olonghon, OlonghonError


def compose(*args):
    return subprocess.check_output(
        ["docker", "compose", "exec", "-T", *args], cwd=ROOT, text=True, timeout=15
    ).strip()


def stop(process):
    if process.poll() is None:
        process.terminate()
        try:
            process.wait(timeout=10)
        except subprocess.TimeoutExpired:
            process.kill()
            process.wait()


def main():
    with tempfile.TemporaryDirectory() as tmp, ExitStack() as cleanup:
        binary = Path(tmp) / "olonghon-stack"
        subprocess.run(["go", "build", "-o", binary, "./cmd/olonghon-stack"], cwd=ROOT, check=True)

        def start_api(*args):
            proc = subprocess.Popen([binary, "--role=api", "--port=0", *args],
                                    text=True, stdout=subprocess.PIPE)
            cleanup.callback(stop, proc)
            line = proc.stdout.readline().strip()
            assert line.startswith("Olonghon stack ready at http://127.0.0.1:"), line
            return proc, Olonghon(line.split()[-1])

        first, client = start_api("--lose-first-reply")
        op = "test-" + uuid.uuid4().hex
        key = hashlib.sha256(("demo-agent\0" + op).encode()).hexdigest()
        args = (op, "credits.issue.v1", {"account": "demo-account", "units": 25})
        assert client.submit(*args)["status"] == "unknown"
        first.kill()
        first.wait()
        _, client = start_api()
        assert client.get(op)["status"] == "unknown"
        worker = subprocess.Popen([binary, "--role=worker"])
        cleanup.callback(stop, worker)
        deadline = time.monotonic() + 60
        while time.monotonic() < deadline:
            assert worker.poll() is None, "recovery worker exited"
            if client.get(op)["status"] == "verified":
                break
            time.sleep(.25)
        else:
            raise AssertionError("worker did not recover the operation")

        receipt = client.get(op)
        assert receipt["reference"] == "credit-" + key
        assert client.submit(*args) == receipt
        try:
            client.submit(op, args[1], {**args[2], "units": 26})
        except OlonghonError as err:
            assert err.status == 409
        else:
            raise AssertionError("conflicting intent accepted")
        denied = client.submit(op + "-denied", args[1], {**args[2], "units": 101})
        assert denied["status"] == "denied"

        evidence = compose("postgres", "psql", "-U", "olonghon", "-d", "olonghon", "-Atc",
                           f"SELECT count(*) FROM olonghon.sandbox_credits WHERE provider_key='{key}'")
        assert evidence == "1", evidence
        deadline = time.monotonic() + 15
        while time.monotonic() < deadline:
            history = json.loads(compose("temporal", "temporal", "workflow", "show",
                                         "--workflow-id", "olonghon-recovery-" + key,
                                         "--output", "json"))
            if any(e.get("eventType") == "EVENT_TYPE_WORKFLOW_EXECUTION_COMPLETED"
                   for e in history["events"]):
                break
            time.sleep(.25)
        else:
            raise AssertionError("Temporal did not record completed recovery")
        print("PASS  Lost reply, killed API, persisted unknown, worker readback, completed Temporal history.")
        print("PASS  Replay returned the same receipt, changed input conflicted, policy denied, one credit recorded.")


if __name__ == "__main__":
    main()
