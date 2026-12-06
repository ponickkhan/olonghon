"""Build both registry artifacts, including offline native CLIs, into the given directory."""
import argparse
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[1]


def build(output):
    output.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory() as tmp:
        stage = Path(tmp)
        # Only copy source-controlled package inputs, never a previous build.
        for filename in subprocess.check_output(
                ["git", "ls-files", "clients/python", "clients/typescript"], cwd=ROOT, text=True).splitlines():
            relative = Path(filename).relative_to("clients")
            dest = stage / relative
            dest.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(ROOT / filename, dest)

        runtime = stage / "python" / "olonghon_sdk" / "runtime"
        runtime.mkdir()
        for system in ("darwin", "linux", "windows"):
            for arch in ("amd64", "arm64"):
                suffix = ".exe" if system == "windows" else ""
                binary = runtime / f"olonghon-{system}-{arch}{suffix}"
                subprocess.run(["go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w",
                                "-o", str(binary), "./cmd/olonghon"], cwd=ROOT, check=True,
                               env={**os.environ, "GOOS": system, "GOARCH": arch, "CGO_ENABLED": "0"})
                binary.chmod(0o755)

        go_root = Path(subprocess.check_output(["go", "env", "GOROOT"], text=True, cwd=ROOT).strip())
        go_license = go_root / "LICENSE"
        if not go_license.is_file():  # Homebrew keeps the license beside libexec.
            go_license = go_root.parent / "LICENSE"
        licenses = [("Go", go_license)]
        for module in ("go.etcd.io/bbolt", "golang.org/x/sys"):
            directory = subprocess.check_output(["go", "list", "-m", "-f", "{{.Dir}}", module],
                                                cwd=ROOT, text=True).strip()
            licenses.append((module, Path(directory) / "LICENSE"))
        (runtime / "NOTICES.txt").write_text("\n\n".join(name + "\n" + path.read_text() for name, path in licenses))
        shutil.copytree(runtime, stage / "typescript" / "runtime")

        subprocess.run([sys.executable, "-m", "pip", "wheel", "--no-deps", "--wheel-dir", str(output),
                        str(stage / "python")], check=True)
        subprocess.run(["npm", "pack", "--pack-destination", str(output)], cwd=stage / "typescript", check=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path)
    build(parser.parse_args().output.resolve())
