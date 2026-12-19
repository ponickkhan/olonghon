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
	for _, mode := range []string{"denied", "bad_approval_id", "wrong_response", "disconnect", "cancel", "parallel"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			dir := filepath.Join(t.TempDir(), "audit")
			host, priv := net.Pipe()
			defer host.Close()
			agent, public := net.Pipe()
			defer agent.Close()
			limit, _ := ctx.Deadline()
			host.SetDeadline(limit)
			agent.SetDeadline(limit)
			done := make(chan error, 1)
			go func() { defer public.Close(); done <- runNative(ctx, priv, public, public, dir) }()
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
			if err := output.Encode(nativeReply{ID: id, Approved: mode != "denied"}); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "events.json")
			if mode == "bad_approval_id" || mode == "denied" {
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
					if ok != (mode == "parallel") {
						t.Fatalf("unexpected delivery %v", ok)
					}
				case <-ctx.Done():
					t.Fatal("client stalled")
				}
			}
			if mode == "parallel" {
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
				if (ev.Bytes > 0) != (mode == "parallel") {
					t.Fatal(ev)
				}
			}
		})
	}
}
