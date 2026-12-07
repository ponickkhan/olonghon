"""Start or stop the signed-in March dues sample using Docker Compose."""

import argparse
import hashlib
import os
from pathlib import Path
import secrets
import shutil
import subprocess
import tempfile


ROOT = Path(__file__).resolve().parents[1]
GATEWAY = ROOT / "deploy" / "gateway"
SAMPLE = ROOT / "docs" / "demo" / "cancellation-review" / "sample.json"
SIGN_INS = GATEWAY / ".review-demo.env"
KEYS = (
    "OLONGHON_OPERATOR_PASSWORD",
    "OLONGHON_REVIEWER_PASSWORD",
    "OLONGHON_PG_PASSWORD",
    "OLONGHON_PG_ADMIN_PASSWORD",
    "OLONGHON_GATEWAY_TOKEN",
    "OLONGHON_READ_TOKEN",
)


def credentials():
    if not SIGN_INS.exists():
        # Atomically publish a complete owner-only file, even on concurrent starts.
        fd, name = tempfile.mkstemp(dir=GATEWAY, prefix=SIGN_INS.name + ".")
        try:
            with os.fdopen(fd, "w") as tmp:
                for key in KEYS:
                    tmp.write(f"{key}={secrets.token_hex(24)}\n")
            try:
                os.link(name, SIGN_INS)
            except FileExistsError:
                pass
        finally:
            os.unlink(name)
    values = dict(line.split("=", 1) for line in SIGN_INS.read_text().splitlines())
    if not all(values.get(key) for key in KEYS):
        raise ValueError("The sample credential file is incomplete.")
    return {key: values[key] for key in KEYS}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--stop", action="store_true")
    args = parser.parse_args()
    if not shutil.which("docker"):
        raise SystemExit("Install Docker with Compose and start Docker before running the sample.")
    port = os.environ.get("OLONGHON_REVIEW_DEMO_PORT", "8789")
    if not port.isascii() or not port.isdecimal() or not 1 <= int(port) <= 65535:
        raise SystemExit("Use a sample port between 1 and 65535.")
    if args.stop and not SIGN_INS.exists():
        print("This checkout has no sample sign-ins or running sample to stop.")
        return

    values = credentials()
    # Different checkouts retain independent databases, even when they use the same port.
    project = "olonghon-review-demo-" + hashlib.sha256(os.fsencode(ROOT)).hexdigest()[:12]
    env = {**os.environ, **values, "OLONGHON_GATEWAY_PORT": port,
           "OLONGHON_REVIEW_CASE_MOUNT": str(SAMPLE)}
    compose = ["docker", "compose", "--env-file", os.devnull, "-p", project,
               "-f", "compose.yaml", "-f", "local-review.yaml"]
    if args.stop:
        subprocess.run(compose + ["down"], env=env, cwd=GATEWAY, check=True)
        return
    subprocess.run(compose + ["up", "--build", "-d", "--wait"], env=env,
                   cwd=GATEWAY, check=True)
    print(f"""
Open the March dues sample at http://127.0.0.1:{port}/

Username    Password
operator    {values['OLONGHON_OPERATOR_PASSWORD']}
reviewer    {values['OLONGHON_REVIEWER_PASSWORD']}

1. Sign in as operator. Under Edit evidence, find Settlement and prior credits.
   Select "Full charge settled and remains uncredited" and enter this sample source:

   Sample receipt R-018 shows $18.00 settled on March 3. The sample ledger
   lists no return or prior credit as of March 5.

2. Check for "Ready for authorized review", then Save evidence. Select
   Share with reviewer and copy the review link.
3. Open that link in a private browser window and sign in as reviewer.

Run the same command again to see the sign-ins. To stop and keep the review,
run make review-demo-stop.""")


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, subprocess.CalledProcessError) as error:
        raise SystemExit(str(error))
