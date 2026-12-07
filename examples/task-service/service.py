"""Small local task service with durable, independent write and readback paths."""
import argparse
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
import re
import sqlite3


class Tasks(BaseHTTPRequestHandler):
    def do_POST(self):
        key = self.headers.get("Idempotency-Key", "")
        if self.path != "/tasks":
            return self.send_error(404)
        if not re.fullmatch("[a-f0-9]{64}", key):
            return self.send_error(400)
        try:
            size = int(self.headers.get("Content-Length", "0"))
            if not 0 < size <= 65536:
                return self.send_error(400)
            task = json.loads(self.rfile.read(size))
            if (not isinstance(task, dict) or set(task) != {"queue", "title"}
                    or not all(isinstance(v, str) and v.strip() for v in task.values())):
                return self.send_error(400)
        except (ValueError, UnicodeError):
            return self.send_error(400)
        db = self.server.db
        with db:
            db.execute("INSERT INTO tasks (op, queue, title) VALUES (?, ?, ?) ON CONFLICT(op) DO NOTHING",
                       (key, task["queue"], task["title"]))
            saved = db.execute("SELECT queue, title FROM tasks WHERE op=?", (key,)).fetchone()
        if saved != (task["queue"], task["title"]):
            return self.send_error(409)
        self.send_response(204)
        self.end_headers()

    def do_GET(self):
        match = re.fullmatch("/tasks/([a-f0-9]{64})", self.path)
        if not match:
            return self.send_error(404)
        row = self.server.db.execute("SELECT id, op, queue, title FROM tasks WHERE op=?",
                                     (match[1],)).fetchone()
        if not row:
            return self.send_error(404)
        body = json.dumps({"reference": f"task-{row[0]}", "key": row[1],
                           "input": {"queue": row[2], "title": row[3]}}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--db", default="tasks.db")
    parser.add_argument("--port", type=int, default=8091)
    args = parser.parse_args()
    with HTTPServer(("127.0.0.1", args.port), Tasks) as server:
        server.db = sqlite3.connect(args.db)
        server.db.execute("CREATE TABLE IF NOT EXISTS tasks (id INTEGER PRIMARY KEY, op TEXT UNIQUE NOT NULL, queue TEXT NOT NULL, title TEXT NOT NULL)")
        print(f"Task service ready at http://127.0.0.1:{server.server_port}/tasks", flush=True)
        server.serve_forever()
