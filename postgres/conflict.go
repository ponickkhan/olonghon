package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/ponickkhan/olonghon/action"
)

func (s *Store) RecordConflict(ctx context.Context, key string, record action.ConflictRecord) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO olonghon.operation_conflicts(op_key,evidence) VALUES($1,$2) ON CONFLICT (op_key) DO NOTHING`, key, data)
	return err
}

func (s *Store) GetConflict(ctx context.Context, key string) (action.ConflictRecord, error) {
	var record action.ConflictRecord
	var data []byte
	err := s.pool.QueryRow(ctx, `SELECT evidence FROM olonghon.operation_conflicts WHERE op_key=$1`, key).Scan(&data)
	if errors.Is(err, pgx.ErrNoRows) {
		return record, action.ErrMissing
	}
	if err != nil {
		return record, err
	}
	err = json.Unmarshal(data, &record)
	return record, err
}
