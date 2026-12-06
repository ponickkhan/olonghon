"""Check whether a public registry already serves the exact file from this release run."""
import base64
import hashlib
import json
from pathlib import Path
import sys
from urllib.error import HTTPError
from urllib.parse import quote
from urllib.request import urlopen


def status(registry, version, artifact):
    if registry == "pypi":
        url = f"https://pypi.org/pypi/olonghon-sdk/{quote(version, safe='')}/json"
    elif registry == "npm":
        url = f"https://registry.npmjs.org/olonghon-sdk/{quote(version, safe='')}"
    else:
        raise ValueError(f"Unknown registry {registry}")
    try:
        with urlopen(url, timeout=30) as response:
            metadata = json.load(response)
    except HTTPError as exc:
        if exc.code == 404:
            return "absent"
        raise

    if registry == "pypi":
        matching = [f for f in metadata["urls"] if f["filename"] == artifact.name and not f["yanked"]]
        identical = len(matching) == 1 and matching[0]["digests"]["sha256"] == hashlib.sha256(artifact.read_bytes()).hexdigest()
    else:
        digest = base64.b64encode(hashlib.sha512(artifact.read_bytes()).digest()).decode()
        identical = metadata["dist"]["integrity"] == "sha512-" + digest
    if not identical:
        raise ValueError(f"{registry} already has {version} with different or withdrawn files")
    return "present"


if __name__ == "__main__":
    print(status(sys.argv[1], sys.argv[2], Path(sys.argv[3])))
