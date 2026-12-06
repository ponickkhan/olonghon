# Follow a credit through a lost reply

Olonghon’s synthetic provider applies 25 credits and drops its reply. The client sees `unknown`. This recording shows how to verify what happened and replay the original request.

![Recorded Python terminal session showing the offline self-test, a lost reply, a verified receipt and an identical replay.](credit-walkthrough.gif)

[Download the 27-second video (MP4)](credit-walkthrough.mp4?raw=1) · [View the final frame (PNG)](verified-replay.png)

## Terminal 1 · Start the sandbox

From a fresh directory with a Python virtual environment active, install the SDK and run its offline self-test. The recording uses Python SDK `0.2.0a8`.

```sh
pip install olonghon-sdk
olonghon-sdk self-test
olonghon-sdk serve --lose-first-reply
```

The self-test prints three `PASS` lines. The last command starts the embedded runtime on `127.0.0.1:8787` and keeps this terminal busy. Leave it running.

## Terminal 2 · Submit, verify and replay

Activate the same virtual environment in a second terminal and run `python -q`. Paste these lines into the Python prompt.

```python
from olonghon_sdk import Olonghon

client = Olonghon()
op = "demo-credit-001"
inputs = {"account": "demo-account", "units": 25}
receipt = client.submit(op, "credits.issue.v1", inputs)
print(receipt["status"])
```

On a fresh sandbox this prints `unknown`. The provider applied the credit, but the runtime lost the reply. Keep the operation ID and ask the runtime to check the provider’s record.

```python
verified = client.reconcile(op)
print(verified["status"])
```

This prints `verified`. Submit the same ID and inputs once more and compare the receipts.

```python
replay = client.submit(op, "credits.issue.v1", inputs)
print(replay == verified)
```

`True` means the replay returned the same verified receipt. In Terminal 1, press Ctrl-C to stop the runtime. Its journal lives in `.olonghon/` in the directory where you started it. Starting there again reuses the recorded receipt. Use a new directory to see the lost reply again.

[Run the Node SDK example](../../README.md#install-an-sdk) · [Read about receipt states and recovery](../../README.md#receipts-and-recovery)
