// Package sandbox supplies a synthetic provider with its own durable ledger.
package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync/atomic"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/ponickkhan/olonghon/action"
)

const Name = "credits.issue.v1"
const Actor = "demo-agent"

type Credit struct {
	Account string `json:"account"`
	Units   int    `json:"units"`
}
type Credits struct {
	db   *bolt.DB
	lose atomic.Bool
}

var effects = []byte("effects")

func Open(path string) (*Credits, error) {
	db, err := bolt.Open(path, 0600, &bolt.Options{Timeout: time.Second})
	if err != nil {
		return nil, err
	}
	if err = db.Update(func(tx *bolt.Tx) error { _, err := tx.CreateBucketIfNotExists(effects); return err }); err != nil {
		db.Close()
		return nil, err
	}
	return &Credits{db: db}, nil
}
func (c *Credits) Close() error   { return c.db.Close() }
func (c *Credits) LoseNextReply() { c.lose.Store(true) }
func (c *Credits) Normalize(raw json.RawMessage) (json.RawMessage, error) {
	return NormalizeCredit(raw)
}

func NormalizeCredit(raw json.RawMessage) (json.RawMessage, error) {
	var v Credit
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&v); err != nil {
		return nil, err
	}
	if decoder.Decode(&struct{}{}) != io.EOF || v.Account == "" || v.Units <= 0 {
		return nil, errors.New("positive units and account required")
	}
	return json.Marshal(v)
}
func Policy(actor, name string, raw json.RawMessage) bool {
	var v Credit
	return json.Unmarshal(raw, &v) == nil && actor == Actor && name == Name && v.Account == "demo-account" && v.Units <= 100
}
func (c *Credits) Execute(ctx context.Context, key string, input json.RawMessage) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	err := c.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(effects)
		if prior := b.Get([]byte(key)); prior != nil {
			if !bytes.Equal(prior, input) {
				return errors.New("provider key conflict")
			}
			return nil
		}
		return b.Put([]byte(key), input)
	})
	if err == nil && c.lose.Swap(false) {
		return errors.New("simulated lost response after commit")
	}
	return err
}
func (c *Credits) Observe(ctx context.Context, key string) (*action.Observation, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var obs *action.Observation
	err := c.db.View(func(tx *bolt.Tx) error {
		data := tx.Bucket(effects).Get([]byte(key))
		if data != nil {
			obs = &action.Observation{Key: key, Reference: "credit-" + key, Input: bytes.Clone(data)}
		}
		return nil
	})
	return obs, err
}
func (c *Credits) Count() (int, error) {
	n := 0
	err := c.db.View(func(tx *bolt.Tx) error { n = tx.Bucket(effects).Stats().KeyN; return nil })
	return n, err
}
