package action_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ponickkhan/olonghon/action"
	"github.com/ponickkhan/olonghon/sandbox"
)

var intent = action.Request{ID: "job-42", Action: sandbox.Name, Input: json.RawMessage(`{"account":"demo-account","units":25}`)}

type probe struct {
	*sandbox.Credits
	calls   atomic.Int32
	after   func()
	observe func(context.Context, string) (*action.Observation, error)
}

func (p *probe) Execute(ctx context.Context, key string, v json.RawMessage) error {
	p.calls.Add(1)
	err := p.Credits.Execute(ctx, key, v)
	if p.after != nil {
		p.after()
	}
	return err
}
func (p *probe) Observe(ctx context.Context, key string) (*action.Observation, error) {
	if p.observe != nil {
		return p.observe(ctx, key)
	}
	return p.Credits.Observe(ctx, key)
}

func setup(t *testing.T, dir string) (*action.Engine, *probe) {
	t.Helper()
	ledger, err := sandbox.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ledger.Close() })
	p := &probe{Credits: ledger}
	e, err := action.Open(filepath.Join(dir, "ops.db"), map[string]action.Contract{sandbox.Name: p}, sandbox.Policy)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e, p
}

func TestCrashAfterProviderCommit(t *testing.T) {
	if dir := os.Getenv("OLONGHON_TEST_CRASH_DIR"); dir != "" {
		e, p := setup(t, dir)
		p.after = func() { os.Exit(73) }
		e.Submit(context.Background(), sandbox.Actor, intent)
		t.Fatal("did not reach crash point")
	}
	dir := t.TempDir()
	child := exec.Command(os.Args[0], "-test.run=^TestCrashAfterProviderCommit$")
	child.Env = append(os.Environ(), "OLONGHON_TEST_CRASH_DIR="+dir)
	err := child.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 73 {
		t.Fatalf("unexpected child exit: %v", err)
	}
	e, p := setup(t, dir)
	before, err := e.Get(sandbox.Actor, intent.ID)
	if err != nil || before.Status != action.Unknown {
		t.Fatalf("before reconciliation: %+v %v", before, err)
	}
	r, err := e.Submit(context.Background(), sandbox.Actor, intent)
	count, countErr := p.Count()
	if err != nil || countErr != nil || count != 1 || p.calls.Load() != 0 || r.Status != action.Verified {
		t.Fatalf("recovery: %+v, count=%d, err=%v/%v", r, count, err, countErr)
	}
}

func TestConcurrentReplaysDispatchOnce(t *testing.T) {
	e, p := setup(t, t.TempDir())
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := e.Submit(context.Background(), sandbox.Actor, intent)
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	r, err := e.Get(sandbox.Actor, intent.ID)
	if err != nil || r.Status != action.Verified || p.calls.Load() != 1 {
		t.Fatalf("%+v calls=%d err=%v", r, p.calls.Load(), err)
	}
}

func TestMissingOrContradictoryEvidence(t *testing.T) {
	e, p := setup(t, t.TempDir())
	ctx := context.Background()
	p.observe = func(context.Context, string) (*action.Observation, error) { return nil, nil }
	for i := 0; i < 2; i++ {
		r, err := e.Submit(ctx, sandbox.Actor, intent)
		if err != nil || r.Status != action.Unknown {
			t.Fatalf("%+v %v", r, err)
		}
	}
	p.observe = func(_ context.Context, key string) (*action.Observation, error) {
		return &action.Observation{Key: key, Reference: "external-ref", Input: json.RawMessage(`{"account":"demo-account","units":24}`)}, nil
	}
	r, err := e.Reconcile(ctx, sandbox.Actor, intent.ID)
	if err != nil || r.Status != action.NeedsReview || p.calls.Load() != 1 {
		t.Fatalf("%+v %v", r, err)
	}
}
func TestPolicyAndIDBinding(t *testing.T) {
	e, p := setup(t, t.TempDir())
	ctx := context.Background()
	r, err := e.Submit(ctx, "another-agent", intent)
	if err != nil || r.Status != action.Denied || p.calls.Load() != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err = e.Get(sandbox.Actor, intent.ID); !errors.Is(err, action.ErrMissing) {
		t.Fatal("actor isolation failed")
	}
	if _, err = e.Submit(ctx, sandbox.Actor, intent); err != nil {
		t.Fatal(err)
	}
	same := intent
	same.Input = json.RawMessage(`{"units":25, "account":"demo-account"}`)
	r, err = e.Submit(ctx, sandbox.Actor, same)
	if err != nil || r.Status != action.Verified {
		t.Fatalf("normalized replay: %+v %v", r, err)
	}
	same.Input = json.RawMessage(`{"units":26, "account":"demo-account"}`)
	if _, err = e.Submit(ctx, sandbox.Actor, same); !errors.Is(err, action.ErrConflict) {
		t.Fatal("changed input accepted")
	}
	same.ID = "different"
	same.Input = json.RawMessage(`{"account":"demo-account","units":25,"approval":true}`)
	if _, err = e.Submit(ctx, sandbox.Actor, same); !errors.Is(err, action.ErrInvalid) {
		t.Fatalf("unexpected field accepted: %v", err)
	}
	if p.calls.Load() != 1 {
		t.Fatal("unexpected dispatch")
	}
}
