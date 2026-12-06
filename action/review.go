package action

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"

	bolt "go.etcd.io/bbolt"
)

// ReviewItem contains just the fields an operator needs to select a receipt.
type ReviewItem struct {
	ID, Action, Status string
}

type ReviewPage struct {
	Items []ReviewItem
	Next  string
}

// ReviewJournal is optional for host-supplied journals. Rows are scoped to the
// actor and ordered by operation key, starting strictly after the cursor.
type ReviewJournal interface {
	ListUnresolved(ctx context.Context, actor, after string, limit int) ([]ReviewItem, error)
}

func (e *Engine) Review(ctx context.Context, actor, after string) (ReviewPage, error) {
	if !ids.MatchString(actor) {
		return ReviewPage{}, ErrInvalid
	}
	if after != "" {
		raw, err := hex.DecodeString(after)
		if err != nil || len(raw) != 32 || hex.EncodeToString(raw) != after {
			return ReviewPage{}, ErrInvalid
		}
	}
	store, ok := e.store.(ReviewJournal)
	if !ok {
		return ReviewPage{}, errors.New("journal does not support review")
	}
	const pageSize = 25
	items, err := store.ListUnresolved(ctx, actor, after, pageSize+1)
	if err != nil {
		return ReviewPage{}, err
	}
	page := ReviewPage{Items: items}
	if len(items) > pageSize {
		page.Items = items[:pageSize]
		page.Next, err = keyFor(actor, page.Items[pageSize-1].ID)
	}
	return page, err
}

func (j *localJournal) ListUnresolved(ctx context.Context, actor, after string, limit int) ([]ReviewItem, error) {
	var items []ReviewItem
	err := j.db.View(func(tx *bolt.Tx) error {
		cursor := tx.Bucket(bucket).Cursor()
		start := []byte(after)
		k, data := cursor.Seek(start)
		if k != nil && bytes.Equal(k, start) {
			k, data = cursor.Next()
		}
		for ; k != nil && len(items) < limit; k, data = cursor.Next() {
			if err := ctx.Err(); err != nil {
				return err
			}
			var row ReviewItem
			if err := json.Unmarshal(data, &row); err != nil {
				return err
			}
			if row.Status != Unknown && row.Status != NeedsReview {
				continue
			}
			// Older local journals store the actor only in the derived key.
			expected, err := keyFor(actor, row.ID)
			if err == nil && expected == string(k) {
				items = append(items, row)
			}
		}
		return nil
	})
	return items, err
}
