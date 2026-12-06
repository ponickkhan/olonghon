"""Translate the release version and update the three tracked version declarations."""
import json
import re
import sys
import tomllib
from pathlib import Path

NUMBER = r"(0|[1-9][0-9]*)"
VERSION = re.compile(rf"v?{NUMBER}\.{NUMBER}\.{NUMBER}(?:-(alpha|beta|rc)\.{NUMBER})?")
STAGES = {"alpha": (0, "a"), "beta": (1, "b"), "rc": (2, "rc"), None: (3, "")}


def versions(value):
    match = VERSION.fullmatch(value)
    if not match:
        raise ValueError("Use a version such as 1.2.0, 1.2.0-alpha.1, 1.2.0-beta.2 or 1.2.0-rc.1")
    major, minor, patch, stage, serial = match.groups()
    rank, suffix = STAGES[stage]
    python = f"{major}.{minor}.{patch}{suffix}{serial or ''}"
    return value.removeprefix("v"), python, (int(major), int(minor), int(patch), rank, int(serial or 0))


def next_alpha(current):
    _, _, (major, minor, patch, stage, serial) = versions(current)
    if stage == STAGES["alpha"][0]:
        return f"{major}.{minor}.{patch}-alpha.{serial + 1}"
    return f"{major}.{minor}.{patch + 1}-alpha.1"


def update(value):
    node_file = Path("clients/typescript/package.json")
    python_file = Path("clients/python/pyproject.toml")
    node, python, order = versions(value)
    old_node, old_python, old_order = versions(json.loads(node_file.read_text())["version"])
    if old_order >= order:
        raise ValueError(f"Release {node} must be newer than {old_node}")
    if tomllib.loads(python_file.read_text())["project"]["version"] != old_python:
        raise ValueError("The current SDK versions disagree")
    edits = (
        (node_file, f'"version": "{old_node}"', f'"version": "{node}"'),
        (python_file, f'version = "{old_python}"', f'version = "{python}"'),
        (Path("README.md"), f"Developer preview {old_node} · MIT", f"Developer preview {node} · MIT"),
    )
    changes = {}
    for path, before, after in edits:
        source = path.read_text()
        if source.count(before) != 1:
            raise ValueError(f"Expected one matching version declaration in {path}")
        changes[path] = source.replace(before, after)
    for path, content in changes.items():
        path.write_text(content)


if __name__ == "__main__":
    command, version = sys.argv[1:]
    if command == "tag":
        print("v" + versions(version)[0])
    elif command == "next-alpha":
        print(next_alpha(version))
    elif command == "update":
        update(version)
    else:
        raise SystemExit("Expected tag, next-alpha or update")
