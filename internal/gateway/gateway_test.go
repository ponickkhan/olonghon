package gateway_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ponickkhan/olonghon/action"
	"github.com/ponickkhan/olonghon/billing/stripetest"
	"github.com/ponickkhan/olonghon/connector/httpaction"
	"github.com/ponickkhan/olonghon/internal/gateway"
	"github.com/ponickkhan/olonghon/sandbox"
)

type bearer string

func (b bearer) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func TestSharedMCPReceipt(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dir := t.TempDir()
	p, err := sandbox.Open(filepath.Join(dir, "ledger"))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	// Register a second, host-defined service alongside the existing credit action.
	service := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodPut {
			var body struct {
				Payload struct {
					Queue  string
					Count  int
					Urgent bool
				}
			}
			if json.NewDecoder(req.Body).Decode(&body) != nil || body.Payload.Queue != "support" || body.Payload.Count != 3 || !body.Payload.Urgent || req.Header.Get("X-Request-ID") == "" {
				t.Error("unexpected mapped write")
				out.WriteHeader(http.StatusBadRequest)
				return
			}
			out.WriteHeader(204)
			return
		}
		if req.Method != http.MethodGet || req.URL.Path != "/lookup" {
			http.NotFound(out, req)
			return
		}
		json.NewEncoder(out).Encode(map[string]any{"key": req.URL.Query().Get("key"), "number": 5, "queue": "support", "total": 3, "urgent": true})
	}))
	defer service.Close()
	config := filepath.Join(dir, "actions.json")
	if err := os.WriteFile(config, []byte(`{"actions":[{"name":"tasks.create.v1","description":"Create a task","fields":["queue","count","urgent"], "types":{"count":"integer","urgent":"boolean"},
        "allow":{"queue":["support"]},"endpoint":"`+service.URL+`/tasks",
        "request":{"method":"PUT","key_header":"X-Request-ID","fields":{"queue":"payload.queue","count":"payload.count","urgent":"payload.urgent"}},
        "readback":{"path":"/lookup?key={key}","key":"key","reference":"number","fields":{"queue":"queue","count":"total","urgent":"urgent"}}}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	registry, err := httpaction.Load(config)
	if err != nil {
		t.Fatal(err)
	}
	contracts := map[string]action.Contract{sandbox.Name: p}
	allow, err := registry.Register(contracts, sandbox.Actor, sandbox.Policy)
	if err != nil {
		t.Fatal(err)
	}
	e, err := action.Open(filepath.Join(dir, "journal"), contracts, allow)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	writer, reader := strings.Repeat("w", 32), strings.Repeat("r", 32)
	if _, err := gateway.New(e, writer, writer, nil, nil); err == nil {
		t.Fatal("accepted duplicate credentials")
	}
	policy := stripetest.Policy{Customer: "cus_Test", MaxCreditCents: 500}
	handler, err := gateway.New(e, writer, reader, &policy, registry)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(handler)
	defer s.Close()
	for _, tc := range []struct {
		auth, origin string
		status       int
	}{{"", "", 401}, {"Bearer wrong", "", 401}, {"Bearer " + writer, "https://example.org", 403}} {
		req := httptest.NewRequest("POST", "/mcp", nil)
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Authorization", tc.auth)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Fatalf("unexpected HTTP status %d", w.Code)
		}
	}
	connect := func(token string) *mcp.ClientSession {
		t.Helper()
		client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
		cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: s.URL + "/mcp", HTTPClient: &http.Client{Transport: bearer(token)}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return cs
	}
	w, r := connect(writer), connect(reader)
	defer w.Close()
	defer r.Close()
	names := func(cs *mcp.ClientSession) []string {
		t.Helper()
		result, err := cs.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, tool := range result.Tools {
			out = append(out, tool.Name)
		}
		slices.Sort(out)
		return out
	}
	if !slices.Equal(names(r), []string{"get_operation_conflict", "get_receipt", "get_stripe_test_credit_policy", "list_actions", "list_unresolved"}) || len(names(w)) != 9 {
		t.Fatal("unexpected capabilities")
	}
	id := map[string]any{"operation_id": "ticket-414"}
	credit := map[string]any{"operation_id": "ticket-414", "account": "demo-account", "units": 25}
	call := func(cs *mcp.ClientSession, name string, args map[string]any, wantErr bool) json.RawMessage {
		t.Helper()
		result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil || result.IsError {
			if wantErr {
				return nil
			}
			t.Fatalf("%s: result=%v err=%v", name, result, err)
		}
		if wantErr {
			t.Fatalf("expected %s to fail", name)
		}
		raw, err := json.Marshal(result.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	status := func(raw json.RawMessage) string {
		var r action.Receipt
		if err := json.Unmarshal(raw, &r); err != nil {
			t.Fatal(err)
		}
		return r.Status
	}
	task := map[string]any{"operation_id": "task-5", "action": "tasks.create.v1", "input": map[string]any{"queue": "support", "count": 3, "urgent": true}}
	catalog := string(call(r, "list_actions", map[string]any{}, false))
	if !strings.Contains(catalog, "tasks.create.v1") || !strings.Contains(catalog, `"count":"integer"`) || !strings.Contains(catalog, `"urgent":"boolean"`) || strings.Contains(catalog, service.URL) {
		t.Fatal("bad public action descriptor")
	}
	call(r, "submit_action", task, true)
	call(w, "submit_action", map[string]any{"operation_id": "bad-count", "action": "tasks.create.v1", "input": map[string]any{"queue": "support", "count": "3", "urgent": true}}, true)
	if status(call(w, "submit_action", task, false)) != action.Verified || status(call(r, "get_receipt", map[string]any{"operation_id": "task-5"}, false)) != action.Verified {
		t.Fatal("custom action handoff failed")
	}
	for _, client := range []*mcp.ClientSession{r, w} {
		var got stripetest.Policy
		if err := json.Unmarshal(call(client, "get_stripe_test_credit_policy", map[string]any{}, false), &got); err != nil || got != policy {
			t.Fatalf("unexpected published policy: %+v %v", got, err)
		}
	}
	call(r, "submit_stripe_test_credit", map[string]any{"operation_id": "SUP-9", "amount_cents": 25}, true)
	call(r, "submit_credit", credit, true)
	p.LoseNextReply()
	if status(call(w, "submit_credit", credit, false)) != action.Unknown {
		t.Fatal("expected unknown")
	}
	if !strings.Contains(string(call(r, "list_unresolved", map[string]any{}, false)), "ticket-414") {
		t.Fatal("missing queue item")
	}
	call(r, "reconcile_receipt", id, true)
	if status(call(r, "get_receipt", id, false)) != action.Unknown {
		t.Fatal("read changed receipt")
	}
	verified := call(w, "reconcile_receipt", id, false)
	if status(verified) != action.Verified || string(verified) != string(call(w, "submit_credit", credit, false)) {
		t.Fatal("replay changed receipt")
	}
	credit["units"] = 50
	conflictResult, err := w.CallTool(ctx, &mcp.CallToolParams{Name: "submit_credit", Arguments: credit})
	if err != nil || !conflictResult.IsError {
		t.Fatalf("expected tool-level conflict: %v %v", conflictResult, err)
	}
	payload, _ := json.Marshal(conflictResult.StructuredContent)
	var detail struct{ Code string }
	if json.Unmarshal(payload, &detail) != nil || detail.Code != "operation_conflict" {
		t.Fatal(string(payload))
	}
	var conflict action.ConflictRecord
	if err := json.Unmarshal(call(r, "get_operation_conflict", id, false), &conflict); err != nil {
		t.Fatal(err)
	}
	if conflict.Original.Reference == "" || !strings.Contains(string(conflict.Rejected.Input), `"units":50`) {
		t.Fatal(conflict)
	}
	if string(call(r, "get_receipt", id, false)) != string(verified) {
		t.Fatal("rejection changed original receipt")
	}
	credit["operation_id"] = "too-large"
	credit["units"] = 101
	if status(call(w, "submit_credit", credit, false)) != action.Denied {
		t.Fatal("policy denial missing")
	}
	if n, err := p.Count(); err != nil || n != 1 {
		t.Fatalf("ledger count=%d error=%v", n, err)
	}
}
