// Package postgres implements the shared action journal and the durable recovery handoff.
package postgres

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ponickkhan/olonghon/action"
)

//go:embed migrations/001_runtime.sql
var migration string

//go:embed migrations/002_conflicts.sql
var conflictMigration string

type Store struct{ pool *pgxpool.Pool }

func Open(ctx context.Context, dsn string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("invalid PostgreSQL connection settings")
	}
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second
	p, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	err = pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(681040031);
CREATE SCHEMA IF NOT EXISTS olonghon;
CREATE TABLE IF NOT EXISTS olonghon.migrations(version integer PRIMARY KEY);`)
		if err != nil {
			return err
		}
		var ver int
		if err = tx.QueryRow(ctx, "SELECT COALESCE(max(version),0) FROM olonghon.migrations").Scan(&ver); err != nil {
			return err
		}
		switch ver {
		case 0:
			if _, err = tx.Exec(ctx, migration); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, "INSERT INTO olonghon.migrations(version) VALUES(1)"); err != nil {
				return err
			}
			fallthrough
		case 1:
			if _, err = tx.Exec(ctx, conflictMigration); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, "INSERT INTO olonghon.migrations(version) VALUES(2)")
			return err
		case 2:
			return nil
		default:
			return fmt.Errorf("unsupported journal schema version %d", ver)
		}
	})
	if err != nil {
		p.Close()
		return nil, err
	}
	return &Store{p}, nil
}
func (s *Store) Close() error                   { s.pool.Close(); return nil }
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

func (s *Store) Get(ctx context.Context, key string) (action.Receipt, error) {
	var r action.Receipt
	var data []byte
	err := s.pool.QueryRow(ctx, `SELECT operation_id,action_name,canonical_input,status,reference FROM olonghon.operations WHERE op_key=$1`, key).Scan(&r.ID, &r.Action, &data, &r.Status, &r.Reference)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, action.ErrMissing
	}
	r.Input = data
	return r, err
}
func (s *Store) Claim(ctx context.Context, actor, key string, r action.Receipt) (action.Receipt, bool, error) {
	// A replay conflicts on both the derived key and (actor, operation_id).
	// Let either unique index resolve concurrent inserts before reading the winner.
	tag, err := s.pool.Exec(ctx, `INSERT INTO olonghon.operations(op_key,actor,operation_id,action_name,canonical_input,status)
VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, key, actor, r.ID, r.Action, []byte(r.Input), r.Status)
	if err != nil {
		return action.Receipt{}, false, err
	}
	if tag.RowsAffected() == 1 {
		return r, true, nil
	}
	existing, err := s.Get(ctx, key)
	return existing, false, err
}
func (s *Store) Finish(ctx context.Context, key, status, reference string) (action.Receipt, error) {
	_, err := s.pool.Exec(ctx, `UPDATE olonghon.operations SET status=$2, reference=$3 WHERE op_key=$1 AND status='unknown'`, key, status, reference)
	if err != nil {
		return action.Receipt{}, err
	}
	return s.Get(ctx, key)
}

type Pending struct{ Key, Actor, ID string }

func (s *Store) Pending(ctx context.Context) ([]Pending, error) {
	rows, err := s.pool.Query(ctx, `SELECT op_key,actor,operation_id FROM olonghon.operations
WHERE status='unknown' AND recovery_started_at IS NULL AND created_at < now()-interval '2 seconds'
ORDER BY created_at,op_key LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Pending])
}
func (s *Store) MarkStarted(ctx context.Context, key string) error {
	_, err := s.pool.Exec(ctx, `UPDATE olonghon.operations SET recovery_started_at=now() WHERE op_key=$1 AND recovery_started_at IS NULL`, key)
	return err
}

func (s *Store) ListUnresolved(ctx context.Context, actor, after string, limit int) ([]action.ReviewItem, error) {
	rows, err := s.pool.Query(ctx, `SELECT operation_id, action_name, status FROM olonghon.operations
WHERE actor=$1 AND op_key>$2 AND status IN ('unknown','needs_review')
ORDER BY op_key LIMIT $3`, actor, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return pgx.CollectRows(rows, pgx.RowToStructByPos[action.ReviewItem])
}
