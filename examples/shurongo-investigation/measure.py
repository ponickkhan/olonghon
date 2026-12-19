"""Local helper benchmark on macOS. Pass a freshly built helper executable."""
import json
import resource
import subprocess
import sys
from pathlib import Path
from tempfile import TemporaryDirectory
import time


def report(name, values):
    samples = sorted(values)
    print(name, len(samples), "p50/p95/p99 us",
          *(round(samples[(len(samples)*p-1)//100]/1000, 2) for p in (50, 95, 99)))


def start():
    before = time.perf_counter_ns()
    p = subprocess.Popen([sys.argv[1]], stdin=subprocess.PIPE, stdout=subprocess.PIPE, env={})
    assert json.loads(p.stdout.readline())["State"] == "ready"
    return p, time.perf_counter_ns() - before


def command(p, name):
    p.stdin.write(json.dumps({"Command": name, "Capability": "server.health"}).encode() + b"\n")
    p.stdin.flush()
    return json.loads(p.stdout.readline())["State"]


def stop(p):
    p.stdin.close()
    assert p.wait(timeout=5) == 0


first, cold = start()
print("first launch us", cold/1000)
stop(first)
warm = []
for _ in range(100):
    p, elapsed = start()
    warm.append(elapsed)
    stop(p)
report("warm launch", warm)
p, _ = start()
assert command(p, "register") == "registered"
assert command(p, "approve") == "authorized"
rss = subprocess.check_output(["ps", "-o", "rss=", "-p", str(p.pid)])
print("idle KiB", int(rss))
cpu = resource.getrusage(resource.RUSAGE_CHILDREN)
times = []
begin = time.perf_counter_ns()
for _ in range(5000):
    before = time.perf_counter_ns()
    assert command(p, "check") == "authorized"
    times.append(time.perf_counter_ns() - before)
duration = (time.perf_counter_ns() - begin)/1e9
stop(p)
end = resource.getrusage(resource.RUSAGE_CHILDREN)
report("IPC check", times)
print("checks/s", int(len(times)/duration), "child CPU %", round(100*(
    end.ru_utime+end.ru_stime-cpu.ru_utime-cpu.ru_stime)/duration, 2))

# Separate the real fixture connection/query/teardown from SDK authorization.
diagnostics = Path(__file__).with_name("diagnostics.py")
with TemporaryDirectory() as directory:
    query = [sys.executable, "-I", str(diagnostics), str(Path(directory) / "jobs.db")]
    subprocess.run([*query, "seed"], check=True)
    samples = []
    for _ in range(100):
        before = time.perf_counter_ns()
        rows = json.loads(subprocess.check_output([*query, "read"]))
        samples.append(time.perf_counter_ns() - before)
        assert len(rows) == 1 and rows[0]["job"] == "J42"
    report("Python + SQLite view", samples)
    print("queries/s", round(1e9 * len(samples) / sum(samples), 2))
