from olonghon_sdk import Olonghon

client = Olonghon()
receipt = client.submit("example-credit", "credits.issue.v1", {"account": "demo-account", "units": 25})
if receipt["status"] == "unknown":
    receipt = client.reconcile(receipt["id"])
print(receipt)
