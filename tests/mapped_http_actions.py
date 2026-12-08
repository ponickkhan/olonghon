"""Run a native inventory API unchanged; drop the write reply at a proxy."""
from contextlib import contextmanager
import http.client
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
from pathlib import Path
import socket
import sqlite3
import subprocess
import tempfile
from threading import Thread
from urllib.parse import parse_qs, urlsplit

from http_actions import ROOT, Olonghon, OlonghonError, running


class Inventory(BaseHTTPRequestHandler):
    """Standalone provider fixture: native write command and query response shapes."""

    def do_POST(self):
        assert self.path == "/v2/holds"
        key = self.headers["X-Request-ID"]
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        assert key and key == body["metadata"]["external_id"]
        assert type(body["item"]["count"]) is int and type(body["expedite"]) is bool
        with sqlite3.connect(self.server.db) as db:
            db.execute("INSERT INTO write_attempts VALUES (?)", (key,))
            db.execute(
                """INSERT INTO holds (external_id, location, product, reserved_units, expedited)
                   VALUES (?, ?, ?, ?, ?) ON CONFLICT(external_id) DO NOTHING""",
                (key, body["destination"]["code"], body["item"]["code"],
                 body["item"]["count"], body["expedite"]),
            )
        self.send_response(201)
        self.end_headers()

    def do_GET(self):
        url = urlsplit(self.path)
        assert url.path == "/v2/holds/search"
        key, = parse_qs(url.query)["external_id"]
        with sqlite3.connect(self.server.db) as db:
            db.row_factory = sqlite3.Row
            rows = [dict(r) for r in db.execute("SELECT * FROM holds WHERE external_id=?", (key,))]
        for row in rows:
            row["expedited"] = bool(row["expedited"])
            row["status"] = "reserved"
        self.send_response(200)
        self.end_headers()
        self.wfile.write(json.dumps({"matches": rows}).encode())


class DropWriteReply(BaseHTTPRequestHandler):
    def forward(self):
        upstream = http.client.HTTPConnection("127.0.0.1", self.server.upstream, timeout=5)
        try:
            body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
            upstream.request(self.command, self.path, body=body, headers=dict(self.headers))
            reply = upstream.getresponse()
            result = reply.read()
            if self.command == "POST":
                assert reply.status == 201
                self.connection.shutdown(socket.SHUT_RDWR)
                return
            self.send_response(reply.status)
            self.end_headers()
            self.wfile.write(result)
        finally:
            upstream.close()

    do_POST = do_GET = forward


@contextmanager
def serve(handler, **attributes):
    with HTTPServer(("127.0.0.1", 0), handler) as server:
        for key, value in attributes.items():
            setattr(server, key, value)
        thread = Thread(target=server.serve_forever)
        thread.start()
        try:
            yield server.server_port
        finally:
            server.shutdown()
            thread.join()


def verify(tmp, binary, simulate):
    dbfile = tmp / "warehouse.db"
    with sqlite3.connect(dbfile) as db:
        db.executescript("""
            CREATE TABLE holds(
                hold_number INTEGER PRIMARY KEY, external_id TEXT UNIQUE,
                location TEXT, product TEXT, reserved_units INTEGER, expedited INTEGER
            );
            CREATE TABLE write_attempts(key TEXT);
        """)
    with serve(Inventory, db=dbfile) as provider, serve(DropWriteReply, upstream=provider) as proxy:
        config = json.loads((ROOT / "examples/mapped-api/actions.json").read_text())
        cfg = config["actions"][0]
        cfg["endpoint"] = f"http://127.0.0.1:{provider if simulate else proxy}/v2/holds"
        config_file = tmp / "actions.json"
        config_file.write_text(json.dumps(config))
        args = [binary, "serve", "--actions", config_file, "--state", tmp / "state", "--port", "0"]
        data = {"site": "east", "sku": "BIN-3", "units": 2, "priority": False}
        name = cfg["name"]
        with running(args + (["--lose-first-reply"] if simulate else [])) as base:
            client = Olonghon(base)
            assert client.submit("blocked", name, {**data, "site": "west"})["status"] == "denied"
            assert client.submit("pick-42", name, data)["status"] == "unknown"
        with running(args) as base:
            client = Olonghon(base)
            receipt = client.reconcile("pick-42")
            assert receipt["status"] == "verified" and receipt["reference"] == "1"
            assert receipt["input"] == data and client.submit("pick-42", name, data) == receipt
            try:
                client.submit("pick-42", name, {**data, "units": 3})
            except OlonghonError as err:
                assert err.status == 409
            else:
                raise AssertionError("changed retry accepted")
    with sqlite3.connect(dbfile) as db:
        assert db.execute("SELECT COUNT(*) FROM write_attempts").fetchone() == (1,)
        assert db.execute("SELECT location, product, reserved_units, expedited FROM holds").fetchall() == [("east", "BIN-3", 2, 0)]


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        binary = root / "olonghon"
        subprocess.run(["go", "build", "-o", binary, "./cmd/olonghon"], cwd=ROOT, check=True)
        for simulate in (False, True):
            state = root / ("switch" if simulate else "dropped-connection")
            state.mkdir()
            verify(state, binary, simulate)
    print("PASS: lost reply, restart, verified native readback, replay and conflict; one provider write and one reservation.")
