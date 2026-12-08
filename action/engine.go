// Package action mediates one authorized operation at a time. A committed intent
// consumes the only dispatch opportunity; retries can only inspect or reconcile.
package action

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"
)

var (
	ErrInvalid  = errors.New("invalid request")
	ErrConflict = errors.New("operation ID already binds different input or action")
	ErrMissing  = errors.New("operation not found")
	// ErrMultipleMatches means provider readback found more than one candidate for this operation.
	ErrMultipleMatches = errors.New("provider readback found multiple matches")
	ids                = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

type Request struct {
	ID     string          `json:"id"`
	Action string          `json:"action"`
	Input  json.RawMessage `json:"input"`
}

type Receipt struct {
	Request
	Status    string `json:"status"`
	Reference string `json:"reference,omitempty"`
}

const (
	Unknown     = "unknown"
	Verified    = "verified"
	Denied      = "denied"
	NeedsReview = "needs_review"
)

// Observation is provider readback. Input describes the actual applied effect.
type Observation struct {
	Key       string
	Reference string
	Input     json.RawMessage
}

// Contract implementations validate input and return canonical JSON from Normalize.
// Observe returns nil when the provider cannot yet establish the outcome.
type Contract interface {
	Normalize(json.RawMessage) (json.RawMessage, error)
	Execute(context.Context, string, json.RawMessage) error
	Observe(context.Context, string) (*Observation, error)
}

// Policy is pure, deterministic and supplied by the host. Actor is a trusted
// host identity. Keep provider credentials exclusively on the executor side.
type Policy func(actor, action string, input json.RawMessage) bool

type Engine struct {
	store     Journal
	contracts map[string]Contract
	allow     Policy
}

// New constructs a runtime over a durable journal. Close releases its store.
func New(store Journal, contracts map[string]Contract, allow Policy) (*Engine, error) {
	if store == nil {
		return nil, fmt.Errorf("%w: journal required", ErrInvalid)
	}
	if allow == nil || len(contracts) == 0 {
		return nil, fmt.Errorf("%w: contracts and policy required", ErrInvalid)
	}
	registered := make(map[string]Contract, len(contracts))
	for name, c := range contracts {
		if !ids.MatchString(name) || c == nil {
			return nil, fmt.Errorf("%w: bad contract", ErrInvalid)
		}
		registered[name] = c
	}
	return &Engine{store, registered, allow}, nil
}

func (e *Engine) Close() error { return e.store.Close() }

func keyFor(actor, id string) (string, error) {
	if !ids.MatchString(actor) || !ids.MatchString(id) {
		return "", fmt.Errorf("%w: invalid actor or operation ID", ErrInvalid)
	}
	digest := sha256.Sum256([]byte(actor + "\x00" + id))
	return hex.EncodeToString(digest[:]), nil
}

func (e *Engine) Get(actor, id string) (Receipt, error) {
	return e.GetContext(context.Background(), actor, id)
}

func (e *Engine) GetContext(ctx context.Context, actor, id string) (Receipt, error) {
	key, err := keyFor(actor, id)
	if err != nil {
		return Receipt{}, err
	}
	return e.store.Get(ctx, key)
}

// Use the same compact representation that the journal stores inside a receipt.
func normalizeInput(contract Contract, raw json.RawMessage) (json.RawMessage, error) {
	input, err := contract.Normalize(raw)
	if err != nil || !json.Valid(input) {
		return nil, fmt.Errorf("%w: invalid action input", ErrInvalid)
	}
	return json.Marshal(input)
}

func (e *Engine) Submit(ctx context.Context, actor string, req Request) (Receipt, error) {
	key, err := keyFor(actor, req.ID)
	if err != nil {
		return Receipt{}, err
	}
	c, ok := e.contracts[req.Action]
	if !ok {
		return Receipt{}, fmt.Errorf("%w: unknown action", ErrInvalid)
	}
	input, err := normalizeInput(c, req.Input)
	if err != nil {
		return Receipt{}, err
	}
	req.Input = input
	r := Receipt{Request: req, Status: Unknown}
	if !e.allow(actor, req.Action, input) {
		r.Status = Denied
	}
	r, fresh, err := e.store.Claim(ctx, actor, key, r)
	if err != nil {
		return Receipt{}, err
	}
	if r.Action != req.Action || !bytes.Equal(r.Input, input) {
		if journal, ok := e.store.(ConflictJournal); ok {
			record := ConflictRecord{Original: r, Rejected: req, RecordedAt: time.Now().UTC()}
			if err := journal.RecordConflict(ctx, key, record); err != nil {
				return Receipt{}, err
			}
		}
		return Receipt{}, ErrConflict
	}
	if r.Status != Unknown {
		return r, nil
	}
	if fresh {
		// The claim is already durable. A lost reply never permits a second send.
		if err := c.Execute(ctx, key, input); err != nil {
			return e.GetContext(ctx, actor, req.ID)
		}
	}
	return e.Reconcile(ctx, actor, req.ID)
}

func (e *Engine) Reconcile(ctx context.Context, actor, id string) (Receipt, error) {
	r, err := e.GetContext(ctx, actor, id)
	if err != nil || r.Status != Unknown {
		return r, err
	}
	c := e.contracts[r.Action]
	if c == nil {
		return r, fmt.Errorf("missing contract %q to reconcile stored operation", r.Action)
	}
	key, _ := keyFor(actor, id)
	obs, err := c.Observe(ctx, key)
	if errors.Is(err, ErrMultipleMatches) {
		return e.store.Finish(ctx, key, NeedsReview, "")
	}
	if err != nil || obs == nil {
		return e.GetContext(ctx, actor, id)
	}
	status := NeedsReview
	observed, normalizeErr := normalizeInput(c, obs.Input)
	if normalizeErr == nil && obs.Reference != "" && obs.Key == key && bytes.Equal(observed, r.Input) {
		status = Verified
	}
	return e.store.Finish(ctx, key, status, obs.Reference)
}
