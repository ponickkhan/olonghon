CREATE TABLE olonghon.operation_conflicts (
    op_key text PRIMARY KEY REFERENCES olonghon.operations(op_key) ON DELETE CASCADE,
    evidence bytea NOT NULL
);
