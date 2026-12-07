package httpaction_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ponickkhan/olonghon/action"
	"github.com/ponickkhan/olonghon/connector/httpaction"
)

func config(t *testing.T, endpoint string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "actions.json")
	data := fmt.Sprintf(`{"actions":[{"name":"tasks.create.v1","description":"Create a task","fields":["queue","title"],"allow":{"queue":["support"]},"endpoint":%q,"bearer_env":"TASK_TEST_TOKEN"}]}`, endpoint)
	if err := os.WriteFile(p, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestHTTPActionRecovery(t *testing.T) {
	t.Setenv("TASK_TEST_TOKEN", "example-token")
	var writes atomic.Int32
	var mismatch atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer example-token" {
			t.Error("missing provider credential")
		}
		if r.Method == http.MethodPost {
			if r.URL.Path != "/tasks" || len(r.Header.Get("Idempotency-Key")) != 64 {
				t.Error("missing key or invalid write path")
			}
			writes.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable) // The task was stored before the response failed.
			return
		}
		key := strings.TrimPrefix(r.URL.Path, "/tasks/")
		if len(key) != 64 {
			t.Error("bad lookup path")
		}
		title := "Follow up"
		if mismatch.Load() {
			title = "Other task"
		}
		json.NewEncoder(w).Encode(map[string]any{"key": key, "reference": "task-1", "input": map[string]string{"queue": "support", "title": title}})
	}))
	defer provider.Close()
	registry, err := httpaction.Load(config(t, provider.URL+"/tasks"))
	if err != nil {
		t.Fatal(err)
	}
	contracts := make(map[string]action.Contract)
	policy, err := registry.Register(contracts, "app", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(contracts, "app", nil); err == nil {
		t.Fatal("overwrote registered action")
	}
	engine, err := action.Open(filepath.Join(t.TempDir(), "journal"), contracts, policy)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	ctx := context.Background()
	submit := func(actor, id, raw string) (action.Receipt, error) {
		return engine.Submit(ctx, actor, action.Request{ID: id, Action: "tasks.create.v1", Input: json.RawMessage(raw)})
	}
	const input = `{"title":"Follow up","queue":"support"}`
	for _, tc := range []struct{ actor, id, raw string }{{"app", "denied", `{"queue":"other","title":"Follow up"}`}, {"other", "actor-denied", input}} {
		got, err := submit(tc.actor, tc.id, tc.raw)
		if err != nil || got.Status != action.Denied {
			t.Fatalf("denial: %+v %v", got, err)
		}
	}
	if _, err = submit("app", "bad", `{"queue":"support","extra":"abc"}`); err == nil || writes.Load() != 0 {
		t.Fatal("invalid or denied input dispatched")
	}
	got, err := submit("app", "one", input)
	if err != nil || got.Status != action.Unknown {
		t.Fatalf("lost reply: %+v %v", got, err)
	}
	got, err = engine.Reconcile(ctx, "app", "one")
	if err != nil || got.Status != action.Verified || got.Reference != "task-1" {
		t.Fatalf("readback: %+v %v", got, err)
	}
	got, err = submit("app", "one", `{"queue":"support","title":"Follow up"}`)
	if err != nil || got.Status != action.Verified || writes.Load() != 1 {
		t.Fatal("replay caused another dispatch")
	}
	mismatch.Store(true)
	if _, err = submit("app", "two", input); err != nil {
		t.Fatal(err)
	}
	got, err = engine.Reconcile(ctx, "app", "two")
	if err != nil || got.Status != action.NeedsReview {
		t.Fatalf("mismatched observation: %+v %v", got, err)
	}
}

func TestConnectorConfiguration(t *testing.T) {
	t.Setenv("TASK_TEST_TOKEN", "")
	if _, err := httpaction.Load(config(t, "https://service.example/tasks")); err == nil {
		t.Fatal("missing token accepted")
	}
	t.Setenv("TASK_TEST_TOKEN", "example")
	for _, endpoint := range []string{"http://service.example/tasks", "https://user@service.example/tasks", "https://service.example/tasks?token=x", "/tasks"} {
		if _, err := httpaction.Load(config(t, endpoint)); err == nil {
			t.Fatalf("accepted invalid endpoint %q", endpoint)
		}
	}
}
