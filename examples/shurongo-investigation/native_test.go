package main

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ponickkhan/olonghon/embedded"
)

// Use separate streams to ensure MCP cannot authorize its own host callbacks.
func TestNativeBoundary(t *testing.T) {
	for _, mode := range []string{"denied", "bad_approval_id", "missing_identity", "bound", "wrong_response", "disconnect", "cancel", "parallel"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			lab := mode == "missing_identity" || mode == "bound"
			dir := filepath.Join(t.TempDir(), "audit")
			host, priv := net.Pipe()
			defer host.Close()
			agent, public := net.Pipe()
			defer agent.Close()
			limit, _ := ctx.Deadline()
			host.SetDeadline(limit)
			agent.SetDeadline(limit)
			done := make(chan error, 1)
			go func() { defer public.Close(); done <- runNative(ctx, priv, public, public, dir, lab) }()
			wait := func() error {
				select {
				case err := <-done:
					return err
				case <-ctx.Done():
					t.Fatal("native server stalled")
					return nil
				}
			}
			input, output := json.NewDecoder(host), json.NewEncoder(host)
			var req nativeRequest
			if err := input.Decode(&req); err != nil || req.ID != 1 || req.Target != nil || len(req.Scope) != 3 {
				t.Fatalf("scope %v %v", req, err)
			}
			for i, tool := range tools {
				if req.Scope[i] != tool.target {
					t.Fatal("scope mismatch")
				}
			}
			id := 1
			if mode == "bad_approval_id" {
				id++
			}
			var binding *nativeBinding
			if mode == "bound" {
				binding = &nativeBinding{"uid-501", "claude-23", "D3729C4B-2000-4111-8333-1234567890AB", "aabbccddaabbccddaabbccddaabbccddaabbccddaabbccddaabbccddaabbccdd"}
			}
			if err := output.Encode(nativeReply{ID: id, Binding: binding, Approved: mode != "denied"}); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "events.json")
			if mode == "bad_approval_id" || mode == "denied" || mode == "missing_identity" {
				if wait() == nil {
					t.Fatal("invalid approval accepted")
				}
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatal("grant issued on invalid approval")
				}
				return
			}
			client := mcp.NewClient(&mcp.Implementation{Name: "agent", Version: "1"}, nil)
			session, err := client.Connect(ctx, &mcp.IOTransport{Reader: agent, Writer: agent}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			call, interrupt := context.WithCancel(ctx)
			defer interrupt()
			count := 1
			if mode == "parallel" {
				count = 3
			}
			results := make(chan bool, count)
			for _, tool := range tools[:count] {
				go func() {
					res, err := session.CallTool(call, &mcp.CallToolParams{Name: tool.target.Capability, Arguments: map[string]any{}})
					results <- err == nil && !res.IsError && safeContent(res)
				}()
			}
			for i := 0; i < count; i++ {
				var cb nativeRequest
				if err := input.Decode(&cb); err != nil || cb.ID != i+2 || cb.Target == nil || cb.Scope != nil {
					t.Fatalf("callback %v %v", cb, err)
				}
				if binding != nil {
					if cb.Target.Project != binding.Project || cb.Target.Revision != binding.Revision {
						t.Fatal("unbound target")
					}
					cb.Target.Project = "north"
					cb.Target.Revision = "r1"
				}
				j := slices.IndexFunc(tools, func(d diagnostic) bool { return d.target == *cb.Target })
				if j < 0 {
					t.Fatal("unknown target")
				}
				switch mode {
				case "disconnect":
					host.Close()
				case "cancel":
					interrupt()
				default:
					if mode == "wrong_response" {
						cb.ID++
					}
					if err := output.Encode(nativeReply{ID: cb.ID, Rows: []embedded.Row{tools[j].row}}); err != nil {
						t.Fatal(err)
					}
				}
			}
			for range count {
				select {
				case ok := <-results:
					if ok != (mode == "parallel" || mode == "bound") {
						t.Fatalf("unexpected delivery %v", ok)
					}
				case <-ctx.Done():
					t.Fatal("client stalled")
				}
			}
			if mode == "parallel" || mode == "bound" {
				session.Close()
			}
			wait()
			var log struct{ Events []embedded.Event }
			data, err := os.ReadFile(path)
			if err != nil || json.Unmarshal(data, &log) != nil || len(log.Events) != 3+count {
				t.Fatal("missing audit")
			}
			e := log.Events
			if e[0].Reason != "approved" || e[len(e)-2].Reason != "revoked" || e[len(e)-1].Reason != "session_ended" {
				t.Fatal(e)
			}
			for _, ev := range e[1 : len(e)-2] {
				if (ev.Bytes > 0) != (mode == "parallel" || mode == "bound") {
					t.Fatal(ev)
				}
			}
		})
	}
}

func TestLabSessionLimits(t *testing.T) {
	b := nativeBinding{"uid-501", "codex-42", "D3729C4B-2000-4111-8333-1234567890AB", "aabbccddaabbccddaabbccddaabbccddaabbccddaabbccddaabbccddaabbccdd"}
	for _, bad := range []nativeBinding{
		{"", b.Client, b.Project, b.Revision},
		{b.Actor, "client-controlled", b.Project, b.Revision},
		{b.Actor, b.Client, "north", b.Revision},
		{b.Actor, b.Client, b.Project, "changed"},
	} {
		if bad.valid() {
			t.Fatal("invalid binding accepted")
		}
	}
	n := 0
	r, w, g, err := openSession("", "shurongo-lab", &b, func(context.Context, embedded.Target) ([]embedded.Row, error) {
		n++
		return []embedded.Row{tools[0].row}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if w.Client != b.Client || w.Actor != b.Actor || w.Project != b.Project || g.Limits.Bytes != 3072 || g.Expires.Sub(g.Created) != 5*time.Minute {
		t.Fatal("approval mismatch")
	}
	read := func(who embedded.Identity, target embedded.Target) string {
		return r.Execute(t.Context(), who, g.ID, target).Decision.Reason
	}
	other := w
	other.Client = "claude-42"
	changed := g.Scope[0]
	changed.Revision = "changed"
	if read(other, g.Scope[0]) != "context_changed" || read(w, changed) != "outside_policy" || n != 0 {
		t.Fatal("identity or resource change allowed")
	}
	for range 3 {
		if read(w, g.Scope[0]) != "authorized" {
			t.Fatal("unexpected denial")
		}
	}
	if read(w, g.Scope[0]) != "budget_exhausted" || n != 3 {
		t.Fatal("fourth dispatch")
	}
}
