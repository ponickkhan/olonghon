package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
)

// InitReviewSnapshots installs the optional local workspace's review storage.
func (s *Store) InitReviewSnapshots(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS olonghon.local_review_snapshots (
        id text PRIMARY KEY, digest bytea UNIQUE NOT NULL, record jsonb NOT NULL
    );
    CREATE TABLE IF NOT EXISTS olonghon.local_review_drafts (
        case_key text PRIMARY KEY, revision bigint NOT NULL, record jsonb NOT NULL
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

func (s *Store) ReadReviewDraft(ctx context.Context, key string) (json.RawMessage, int64, error) {
	var record json.RawMessage
	var revision int64
	err := s.pool.QueryRow(ctx, "SELECT record, revision FROM olonghon.local_review_drafts WHERE case_key=$1", key).Scan(&record, &revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, nil
	}
	return record, revision, err
}

func (s *Store) SaveReviewDraft(ctx context.Context, key string, expected int64, record json.RawMessage) (bool, error) {
	if expected == 0 {
		result, err := s.pool.Exec(ctx, `INSERT INTO olonghon.local_review_drafts (case_key,revision,record)
   VALUES ($1,1,$2) ON CONFLICT (case_key) DO NOTHING`, key, record)
		return result.RowsAffected() == 1, err
	}
	result, err := s.pool.Exec(ctx, `UPDATE olonghon.local_review_drafts SET record=$3, revision=revision+1
  WHERE case_key=$1 AND revision=$2`, key, expected, record)
	return result.RowsAffected() == 1, err
}
