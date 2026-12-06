package action

import (
	"context"
	"encoding/json"
	"time"

	bolt "go.etcd.io/bbolt"
)

// Claim returns the persisted binding. Only a durably inserted record returns
// fresh=true. Finish may change unknown to a terminal state exactly once.
type Journal interface {
	Claim(ctx context.Context, actor, key string, proposed Receipt) (stored Receipt, fresh bool, err error)
	Get(ctx context.Context, key string) (Receipt, error)
	Finish(ctx context.Context, key, status, reference string) (Receipt, error)
	Close() error
}

type localJournal struct{ db *bolt.DB }

var bucket = []byte("operations-v1")

func Open(path string, contracts map[string]Contract, allow Policy) (*Engine, error) {
	db, err := bolt.Open(path, 0600, &bolt.Options{Timeout: time.Second})
	if err != nil {
		return nil, err
	}
	if err = db.Update(func(tx *bolt.Tx) error { _, err := tx.CreateBucketIfNotExists(bucket); return err }); err != nil {
		db.Close()
		return nil, err
	}
	e, err := New(&localJournal{db}, contracts, allow)
	if err != nil {
		db.Close()
	}
	return e, err
}
func (j *localJournal) Close() error { return j.db.Close() }
func read(b *bolt.Bucket, key string) (r Receipt, err error) {
	data := b.Get([]byte(key))
	if data == nil {
		return r, ErrMissing
	}
	err = json.Unmarshal(data, &r)
	return
}
func write(b *bolt.Bucket, key string, r Receipt) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return b.Put([]byte(key), data)
}
func (j *localJournal) Get(ctx context.Context, key string) (r Receipt, err error) {
	err = j.db.View(func(tx *bolt.Tx) error { r, err = read(tx.Bucket(bucket), key); return err })
	return
}
func (j *localJournal) Claim(ctx context.Context, actor, key string, proposal Receipt) (r Receipt, fresh bool, err error) {
	err = j.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucket)
		if b.Get([]byte(key)) != nil {
			r, err = read(b, key)
			return err
		}
		fresh = true
		r = proposal
		return write(b, key, r)
	})
	return
}
func (j *localJournal) Finish(ctx context.Context, key, status, reference string) (r Receipt, err error) {
	err = j.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucket)
		r, err = read(b, key)
		if err != nil || r.Status != Unknown {
			return err
		}
		r.Status = status
		r.Reference = reference
		return write(b, key, r)
	})
	return
}
