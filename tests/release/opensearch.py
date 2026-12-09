"""Exercise published pip and npm clients against an independent, ephemeral OpenSearch index."""
import json
import subprocess
import sys
from urllib.parse import urlencode


SDK, CONSUMER, CLI, SEARCH = sys.argv[1:]
INDEX = "release-tickets"
BASE = "http://127.0.0.1:9200"
RUNTIME = "http://127.0.0.1:8790"
READBACK = "/release-tickets/_search?q=operation:{key}&size={size}&track_total_hits=true&allow_partial_search_results=false"

# Load the public client from the same installation that supplied the running CLI.
PYTHON_CLIENT = """
import json, sys
from olonghon_sdk import Olonghon
url, method, operation, action = sys.argv[1:]
client = Olonghon(url)
receipt = (client.submit(operation, action, {"title": operation}) if method == "submit"
           else client.reconcile(operation))
print(json.dumps(receipt))
"""
NODE_CLIENT = """
import { Olonghon } from 'olonghon-sdk';
const [url, method, operation, action] = process.argv.slice(1);
const client = new Olonghon(url);
const receipt = method === 'submit'
    ? await client.submit(operation, action, {title: operation})
    : await client.reconcile(operation);
console.log(JSON.stringify(receipt));
"""


def docker(*args, data=None):
    return subprocess.check_output(["docker", *args], input=data, text=True, timeout=60)


def provider(method, path, data=None):
    command = ["exec", "-i", SEARCH, "curl", "-fsS", "--max-time", "10", "-X", method]
    if data is not None:
        command += ["-H", "Content-Type: application/json", "--data-binary", "@-"]
    return json.loads(docker(*command, BASE + path, data=None if data is None else json.dumps(data)))


def definition(size):
    return {
        "name": f"tickets.page{size}", "description": "Index a release test ticket",
        "endpoint": f"{BASE}/{INDEX}/_doc", "fields": ["title"],
        "allow": {"title": ["single", "duplicates", "paginated"]},
        "request": {"key_field": "operation", "fields": {"title": "title"}},
        "readback": {
            "path": READBACK.replace("{size}", str(size)),
            "exactly_one": {"items": "hits.hits", "total": "hits.total.value"},
            "when": {"hits.total.relation": "eq"}, "key": "hits.hits.0._source.operation",
            "reference": "hits.hits.0._id", "fields": {"title": "hits.hits.0._source.title"},
        },
    }


def call(method, operation, size):
    client = (["/consumer/venv/bin/python", "-c", PYTHON_CLIENT] if SDK == "pip" else
              ["node", "--input-type=module", "-e", NODE_CLIENT])
    return json.loads(docker("exec", "-w", "/consumer", CONSUMER, *client,
                             RUNTIME, method, operation, f"tickets.page{size}"))


def check_case(operation, count, size):
    # Refresh is disabled so the candidate is initially invisible to the runtime.
    first = call("submit", operation, size)
    assert first["status"] == "unknown", first
    provider("POST", f"/{INDEX}/_refresh")
    initial = provider("GET", f"/{INDEX}/_search?q=title:{operation}")["hits"]
    assert initial["total"] == {"relation": "eq", "value": 1}, initial
    original, = initial["hits"]
    source = original["_source"]
    assert source["title"] == operation
    if count == 2:
        duplicate = provider("POST", f"/{INDEX}/_doc?refresh=true", source)
        assert duplicate["_id"] != original["_id"], duplicate

    query = urlencode({"q": "operation:" + source["operation"], "size": size,
                       "track_total_hits": "true", "allow_partial_search_results": "false"})
    hits = provider("GET", f"/{INDEX}/_search?{query}")["hits"]
    assert hits["total"] == {"relation": "eq", "value": count}, hits
    assert len(hits["hits"]) == min(size, count), hits
    assert all(hit["_source"] == source for hit in hits["hits"]), hits
    receipt = call("reconcile", operation, size)
    if count == 1:
        assert receipt["status"] == "verified" and receipt["reference"] == original["_id"], receipt
    else:
        assert receipt["status"] == "needs_review" and not receipt.get("reference"), receipt
    assert call("submit", operation, size) == receipt
    provider("POST", f"/{INDEX}/_refresh")
    assert provider("GET", f"/{INDEX}/_count?q=title:{operation}")["count"] == count
    print(f"PASS {SDK}: {len(hits['hits'])} visible on page, {count} total, "
          f"{receipt['status']}; replay preserved the receipt and document count.", flush=True)


def main():
    provider("PUT", "/" + INDEX, {
        "settings": {"number_of_replicas": 0, "refresh_interval": "-1"},
        "mappings": {"properties": {"operation": {"type": "keyword"}, "title": {"type": "keyword"}}},
    })
    config = {"actions": [definition(1), definition(2)]}
    docker("exec", "-i", CONSUMER, "sh", "-c", "cat > /tmp/search-actions.json", data=json.dumps(config))
    docker("exec", "-d", CONSUMER, "sh", "-c", 'exec "$@" >/tmp/search-runtime.log 2>&1', "sh",
           CLI, "serve", "--actions", "/tmp/search-actions.json", "--state", "/tmp/search-journal",
           "--port", "8790", "--lose-first-reply")
    try:
        docker("exec", CONSUMER, "timeout", "40", "sh", "-c",
               'until grep -q "ready at http" /tmp/search-runtime.log; do sleep 1; done')
    except subprocess.CalledProcessError:
        print(docker("exec", CONSUMER, "cat", "/tmp/search-runtime.log"), file=sys.stderr)
        raise
    # The installed runtime drops its first successful write acknowledgement in the paginated case.
    check_case("paginated", count=2, size=1)
    check_case("single", count=1, size=1)
    check_case("duplicates", count=2, size=2)


if __name__ == "__main__":
    main()
