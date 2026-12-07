package action

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	bolt "go.etcd.io/bbolt"
)

// ConflictRecord is the first rejected change for an actor's operation ID.
// Original is the receipt as seen during that submission, before any later recovery.
type ConflictRecord struct {
	Original   Receipt   `json:"original_receipt"`
	Rejected   Request   `json:"rejected_request"`
	RecordedAt time.Time `json:"recorded_at"`
}

// ConflictJournal adds bounded conflict evidence to a Journal. Implementations
// must preserve the first committed record when multiple submissions race.
type ConflictJournal interface {
	RecordConflict(context.Context, string, ConflictRecord) error
	GetConflict(context.Context, string) (ConflictRecord, error)
}

var conflictBucket = []byte("operation-conflicts-v1")
var ErrConflictJournalUnavailable = errors.New("journal does not support conflict inspection")

func (e *Engine) GetConflict(ctx context.Context, actor, id string) (ConflictRecord, error) {
	key, err := keyFor(actor, id)
	if err != nil {
		return ConflictRecord{}, err
	}
	store, ok := e.store.(ConflictJournal)
	if !ok {
		return ConflictRecord{}, ErrConflictJournalUnavailable
	}
	return store.GetConflict(ctx, key)
}

func (j *localJournal) RecordConflict(ctx context.Context, key string, record ConflictRecord) error {
	return j.db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists(conflictBucket)
		if err != nil {
			return err
		}
		if b.Get([]byte(key)) != nil {
			return nil
		}
		data, err := json.Marshal(record)
		if err != nil {
			return err
		}
		return b.Put([]byte(key), data)
	})
}

func (j *localJournal) GetConflict(ctx context.Context, key string) (record ConflictRecord, err error) {
	err = j.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket(conflictBucket)
		if b == nil {
			return ErrMissing
		}
		data := b.Get([]byte(key))
		if data == nil {
			return ErrMissing
		}
		return json.Unmarshal(data, &record)
	})
	return
}
