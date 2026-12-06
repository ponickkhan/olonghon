"""Exercise both installed native CLIs against the same local PostgreSQL instance on POSIX."""
import hashlib
import os
from pathlib import Path
import signal
import subprocess
import sys
import uuid
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager
from threading import Barrier

from olonghon_sdk import Olonghon, OlonghonError


@contextmanager
def api(command):
    with subprocess.Popen([*command, "stack", "--role=api", "--port=0"],
                          start_new_session=True, stdout=subprocess.PIPE, text=True) as process:
        try:
            line = process.stdout.readline().strip()
            assert line.startswith("Olonghon stack ready at http://127.0.0.1:"), line
            yield Olonghon(line.split()[-1])
        finally:
            if process.poll() is None:
                os.killpg(process.pid, signal.SIGTERM)


def concurrent_operation(first, second):
    operation = "package-test-" + uuid.uuid4().hex
    inputs = {"account": "demo-account", "units": 25}
    gate = Barrier(32, timeout=30)

    def submit(i):
        gate.wait()
        return (first, second)[i % 2].submit(operation, "credits.issue.v1", inputs)

    with ThreadPoolExecutor(max_workers=32) as pool:
        receipts = list(pool.map(submit, range(32)))
    assert all(r["id"] == operation and r["status"] in ("unknown", "verified") for r in receipts)
    key = hashlib.sha256(("demo-agent\0" + operation).encode()).hexdigest()
    receipt = first.get(operation)
    assert receipt == second.get(operation) and receipt["status"] == "verified"
    assert receipt["reference"] == "credit-" + key
    try:
        second.submit(operation, "credits.issue.v1", {**inputs, "units": 26})
    except OlonghonError as exc:
        assert exc.status == 409
    else:
        raise AssertionError("changed input accepted")
    return key


def main():
    with api([sys.executable, "-m", "olonghon_sdk"]) as first, api(["node", "node_modules/olonghon-sdk/cli.js"]) as second:
        key = concurrent_operation(first, second)
        count = subprocess.check_output(
            ["docker", "compose", "exec", "-T", "postgres", "psql", "-U", "olonghon", "-d", "olonghon", "-Atc",
             f"SELECT count(*) FROM olonghon.sandbox_credits WHERE provider_key='{key}'"],
            cwd=Path(__file__).resolve().parents[1], text=True, timeout=15)
        assert count.strip() == "1", count
        print("PASS  32 concurrent requests across both packaged PostgreSQL runtimes, one credit, changed input rejected.")


if __name__ == "__main__":
    main()
