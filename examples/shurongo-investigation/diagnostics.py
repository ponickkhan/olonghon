"""Private synthetic SQLite fixture. Only the parent selects the database path."""
import json
import sqlite3
import sys
from contextlib import closing
from pathlib import Path

path = Path(sys.argv[1]).resolve()
if sys.argv[2] == "seed":
    with closing(sqlite3.connect(path)) as db:
        db.executescript("""
        CREATE TABLE jobs(project, job, state, detail, customer);
        INSERT INTO jobs VALUES
          ('north','J42','failed','worker unavailable','private-customer-701'),
          ('south','J99','ok','restricted','private-customer-902');
        CREATE VIEW diagnostics AS
          SELECT job,state,detail FROM jobs WHERE project='north';
        """)
    sys.exit(0)


def authorize(action, table, column, database, source):
    if action == sqlite3.SQLITE_SELECT:
        return sqlite3.SQLITE_OK
    if action == sqlite3.SQLITE_READ:
        if table == "diagnostics" or (source == "diagnostics" and table == "jobs"
                                       and column in ("project", "job", "state", "detail")):
            return sqlite3.SQLITE_OK
    return sqlite3.SQLITE_DENY


with closing(sqlite3.connect(path.as_uri() + "?mode=ro", uri=True)) as db:
    db.row_factory = sqlite3.Row
    db.execute("PRAGMA query_only=ON")
    db.set_authorizer(authorize)
    for forbidden in ("DELETE FROM jobs", "SELECT customer FROM jobs", "SELECT job FROM jobs"):
        try:
            db.execute(forbidden)
        except sqlite3.DatabaseError:
            continue
        raise RuntimeError("fixture isolation failed")
    print(json.dumps([dict(row) for row in db.execute(
        "SELECT job,state,detail FROM diagnostics LIMIT 5")]))
