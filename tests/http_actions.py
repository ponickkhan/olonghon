"""Verify a Python service can be mediated by the CLI and called by both SDKs."""
from contextlib import contextmanager
import json
from pathlib import Path
import sqlite3
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "clients" / "python"))
from olonghon_sdk import Olonghon, OlonghonError


@contextmanager
def running(args):
    proc = subprocess.Popen(args, stdout=subprocess.PIPE, text=True, cwd=ROOT)
    try:
        line = proc.stdout.readline()
        if "ready at http://127.0.0.1:" not in line:
            raise RuntimeError("Service failed to start")
        yield line.split()[-1]
    finally:
        proc.terminate()
        proc.wait(timeout=10)


def verify(tmp):
    example = ROOT / "examples" / "task-service"
    binary, tasks = tmp / "olonghon", tmp / "tasks.db"
    subprocess.run(["go", "build", "-o", binary, "./cmd/olonghon"], cwd=ROOT, check=True)
    with running([sys.executable, "-u", example / "service.py", "--db", tasks, "--port", "0"]) as url:
        config = json.loads((example / "actions.json").read_text())
        config["actions"][0]["endpoint"] = url
        path = tmp / "actions.json"
        path.write_text(json.dumps(config))
        args = [binary, "serve", "--actions", path, "--state", tmp / "journal", "--port", "0"]
        with running(args) as base:
            sdk = Olonghon(base)
            task = {"queue": "support", "title": "Follow up"}
            assert sdk.submit("task-42", "tasks.create.v1", task)["reference"] == "task-1"
            assert sdk.submit("task-43", "tasks.create.v1", {**task, "queue": "private"})["status"] == "denied"
            try:
                sdk.submit("task-42", "tasks.create.v1", {**task, "title": "Changed"})
            except OlonghonError as err:
                assert err.status == 409
            else:
                raise AssertionError("Expected conflict")
        with running(args) as base:
            subprocess.run(["node", "--input-type=module", "-e", """
import assert from 'node:assert/strict';
import {Olonghon} from './clients/typescript/index.js';
const client = new Olonghon(process.argv[1]);
const receipt = await client.get('task-42');
assert.equal(receipt.status, 'verified');
assert.equal(receipt.reference, 'task-1');
assert.deepEqual(await client.submit('task-42','tasks.create.v1',{title:'Follow up',queue:'support'}), receipt);
""", base], check=True, cwd=ROOT)
        with sqlite3.connect(tasks) as db:
            assert db.execute("SELECT queue,title FROM tasks").fetchall() == [("support", "Follow up")]


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as directory:
        verify(Path(directory))
    print("PASS: Python submitted a task; Node replayed it after restart; the service stored one task.")
