package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"

	"github.com/jackc/pgx/v5"

	"github.com/ponickkhan/olonghon/action"
	"github.com/ponickkhan/olonghon/sandbox"
)

// Credits is a synthetic provider. Its write has a separate transaction from the journal claim.
type Credits struct {
	Store    *Store
	LoseNext atomic.Bool
}

func (c *Credits) Normalize(raw json.RawMessage) (json.RawMessage, error) {
	return sandbox.NormalizeCredit(raw)
}
func (c *Credits) Execute(ctx context.Context, key string, input json.RawMessage) error {
	tag, err := c.Store.pool.Exec(ctx, "INSERT INTO olonghon.sandbox_credits VALUES($1,$2) ON CONFLICT DO NOTHING", key, []byte(input))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		obs, err := c.Observe(ctx, key)
		if err != nil {
			return err
		}
		if obs == nil || !bytes.Equal(obs.Input, input) {
			return errors.New("synthetic provider key conflict")
		}
	}
	if c.LoseNext.Swap(false) {
		return errors.New("lost reply after synthetic provider commit")
	}
	return nil
}
func (c *Credits) Observe(ctx context.Context, key string) (*action.Observation, error) {
	var applied []byte
	err := c.Store.pool.QueryRow(ctx, "SELECT applied_input FROM olonghon.sandbox_credits WHERE provider_key=$1", key).Scan(&applied)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &action.Observation{Key: key, Reference: "credit-" + key, Input: applied}, nil
}
