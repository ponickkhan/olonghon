package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
)

// InitReviewSnapshots installs the optional local workspace's independent table.
func (s *Store) InitReviewSnapshots(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS olonghon.local_review_snapshots (
        id text PRIMARY KEY, digest bytea UNIQUE NOT NULL, record jsonb NOT NULL
    )`)
	return err
}

func (s *Store) ShareReview(ctx context.Context, id string, record json.RawMessage) (string, error) {
	digest := sha256.Sum256(record)
	err := s.pool.QueryRow(ctx, `INSERT INTO olonghon.local_review_snapshots AS snap (id,digest,record)
        VALUES ($1,$2,$3) ON CONFLICT (digest) DO UPDATE SET digest=EXCLUDED.digest RETURNING snap.id`,
		id, digest[:], record).Scan(&id)
	return id, err
}

func (s *Store) ReadReview(ctx context.Context, id string) (json.RawMessage, error) {
	var record json.RawMessage
	err := s.pool.QueryRow(ctx, "SELECT record FROM olonghon.local_review_snapshots WHERE id=$1", id).Scan(&record)
	return record, err
}
