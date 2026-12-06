CREATE TABLE olonghon.operations (
    op_key text PRIMARY KEY,
    actor text NOT NULL,
    operation_id text NOT NULL,
    action_name text NOT NULL,
    canonical_input bytea NOT NULL,
    status text NOT NULL CHECK (status IN ('unknown','verified','denied','needs_review')),
    reference text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    recovery_started_at timestamptz,
    UNIQUE (actor, operation_id)
);
CREATE INDEX operations_waiting ON olonghon.operations (created_at, op_key)
    WHERE status = 'unknown' AND recovery_started_at IS NULL;

-- The synthetic provider commits independently, before replying to its caller.
CREATE TABLE olonghon.sandbox_credits (
    provider_key text PRIMARY KEY,
    applied_input bytea NOT NULL
);
