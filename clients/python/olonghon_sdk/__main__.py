"""Run the Olonghon CLI bundled with the installed SDK."""
import os
import platform
from pathlib import Path
import subprocess
import sys


def main():
    system = {"Linux": "linux", "Darwin": "darwin", "Windows": "windows"}.get(platform.system())
    machine = platform.machine().lower()
    arch = {"x86_64": "amd64", "amd64": "amd64", "aarch64": "arm64", "arm64": "arm64"}.get(machine)
    if not system or not arch:
        sys.exit(f"Bundled Olonghon CLI is unavailable for {platform.system()} {machine}. "
                 "Supported systems: Linux, macOS and Windows on x64 or ARM64.")
    suffix = ".exe" if system == "windows" else ""
    binary = Path(__file__).resolve().parent / "runtime" / f"olonghon-{system}-{arch}{suffix}"
    if not binary.is_file():
        sys.exit("Bundled Olonghon CLI is missing. Install the published wheel with pip install -U olonghon-sdk.")
    args = [str(binary), *sys.argv[1:]]
    if os.name == "nt":
        return subprocess.call(args)
    os.execv(binary, args)


if __name__ == "__main__":
    sys.exit(main())
