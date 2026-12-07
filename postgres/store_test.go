package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ponickkhan/olonghon/action"
	"github.com/ponickkhan/olonghon/postgres"
	"github.com/ponickkhan/olonghon/sandbox"
)

type counted struct {
	*postgres.Credits
	calls *atomic.Int32
}

func (c counted) Execute(ctx context.Context, key string, raw json.RawMessage) error {
	c.calls.Add(1)
	return c.Credits.Execute(ctx, key, raw)
}

// Two independent pools compete for the same intent. Count adapter calls as
// well as inspecting receipts, since a provider can deduplicate repeated sends.
func TestConcurrentPostgresDispatch(t *testing.T) {
	dsn := os.Getenv("OLONGHON_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set OLONGHON_TEST_DATABASE_URL to exercise PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var calls atomic.Int32
	var engines [2]*action.Engine
	for i := range engines {
		store, err := postgres.Open(ctx, dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { store.Close() })
		engines[i], err = action.New(store, map[string]action.Contract{sandbox.Name: counted{&postgres.Credits{Store: store}, &calls}}, sandbox.Policy)
		if err != nil {
			t.Fatal(err)
		}
	}
	r := action.Request{ID: fmt.Sprintf("parallel-%d", time.Now().UnixNano()), Action: sandbox.Name, Input: json.RawMessage(`{"account":"demo-account","units":25}`)}
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(e *action.Engine) {
			defer wg.Done()
			<-start
			if _, err := e.Submit(ctx, sandbox.Actor, r); err != nil {
				t.Error(err)
			}
		}(engines[i%2])
	}
	close(start)
	wg.Wait()
	receipt, err := engines[0].GetContext(ctx, sandbox.Actor, r.ID)
	if err != nil || receipt.Status != action.Verified || calls.Load() != 1 {
		t.Fatalf("receipt=%v calls=%d err=%v", receipt, calls.Load(), err)
	}
	r.Input = json.RawMessage(`{"account":"demo-account","units":26}`)
	if _, err := engines[1].Submit(ctx, sandbox.Actor, r); !errors.Is(err, action.ErrConflict) {
		t.Fatalf("changed input: %v", err)
	}
	conflict, err := engines[0].GetConflict(ctx, sandbox.Actor, r.ID)
	if err != nil || conflict.Original.Reference != receipt.Reference || conflict.RecordedAt.IsZero() ||
		string(conflict.Rejected.Input) != string(r.Input) || conflict.Rejected.ID != r.ID {
		t.Fatalf("unexpected conflict evidence: %+v, %v", conflict, err)
	}
	if _, err := engines[1].GetConflict(ctx, "other-actor", r.ID); !errors.Is(err, action.ErrMissing) {
		t.Fatalf("cross-actor conflict read: %v", err)
	}
}
