# Read policy reference

The host supplies trusted JSON to ParsePolicy or Go values to ValidatePolicy and New. Configuration is local. ValidatePolicy checks the same constraints as New. ParsePolicy rejects unknown or repeated fields, nulls, invalid UTF-8, trailing input and documents over 1 MiB.

```json
{
  "Version": 1,
  "Rules": [{
    "Target": {"Project":"north","Kind":"worker","ID":"sync","Revision":"r1","Capability":"worker.health"},
    "Classification":"diagnostic",
    "Fields":["state","owner"], "Mask":["owner"],
    "Rows":5, "Bytes":2048, "TimeoutMS":2000
  }]
}
```

Register an Adapter under worker.health with both Read and Validate. Keys and identity components use 1–96 ASCII letters, digits, periods, underscores or hyphens, starting with a letter or digit. Version is a positive increasing integer. Update invalidates all approvals and grants on success. Invalid changes return an error. Reset before reloading when a failed reload must suspend access.

Targets match all five attributes exactly. A Deny rule for that target overrides permission. Omission denies by default. Grant only a subset of the allowed targets. One capability maps to one trusted adapter. Resource IDs stand for immutable registry entries, such as a pinned root, a log selector, a table projection or a preconfigured read-only view. The adapter must re-resolve and compare the revision under the same handle lock used to begin I/O. Never resolve a caller-controlled path, URL, query or shell fragment.

Allow rules require a classification, 1–64 approved field names, 1–1,000 rows, 2–1,048,576 bytes and 1–60,000 ms. Mask must be a subset of Fields. Only top-level string fields survive projection. The SDK masks selected fields and replaces suspicious or oversized values, then validates a copy through the host callback. The entire result is withheld on validation failure. Rows exceeding the byte or count limit are omitted and Truncated is set. JSON row-array bytes count against the grant, excluding transport wrappers and static metadata. Enforce upstream fetch limits separately.

Simulate evaluates current scope and budgets without sending a read or reserving capacity. Only Execute can dispatch. Decision provides Outcome, Reason and a fixed Explanation.

| Outcome | Reasons |
|---|---|
| ALLOW | authorized |
| REQUIRE_APPROVAL | scope_required |
| REQUIRE_REAUTHENTICATION | context_changed |
| EXPIRED | grant_expired |
| REVOKED | grant_revoked |
| BUDGET_EXCEEDED | budget_exhausted, rate_limit |
| DENY | outside_policy, interrupted, invalid_result, adapter_failed |

The example MCP boundary additionally uses invalid_input. Map unknown or unsupported outcomes to refusal.
