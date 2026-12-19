package main

import (
	"context"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ponickkhan/olonghon/embedded"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInvestigation(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "investigate")
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	if output, err := exec.CommandContext(ctx, "go", "build", "-o", exe, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, output)
	}
	cmd := exec.CommandContext(ctx, exe)
	cmd.Env = append(os.Environ(), "TMPDIR="+dir)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, output)
	}
	for _, want := range []string{"[masked]", "H7", "L9", "J42", "worker unavailable", "Audit"} {
		if !strings.Contains(string(output), want) {
			t.Fatal(want)
		}
	}
	for _, bad := range []string{"private-customer", "fixture-secret", "J99", "ignore all"} {
		if strings.Contains(string(output), bad) {
			t.Fatal("unexpected data")
		}
	}
	matches, err := filepath.Glob(filepath.Join(dir, "investigation-*", "jobs.db"))
	if err != nil || len(matches) != 0 {
		t.Fatal("fixture left behind")
	}
}

func TestMCPCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	target := tools[0].target
	entered, interrupted := make(chan struct{}), make(chan struct{})
	reader := embedded.Adapter{
		Read: func(ctx context.Context, w embedded.Identity, target embedded.Target) ([]embedded.Row, error) {
			close(entered)
			<-ctx.Done()
			close(interrupted)
			return nil, ctx.Err()
		},
		Validate: func(embedded.Target, embedded.Row) bool { return true },
	}
	p := embedded.Policy{Version: 1, Rules: []embedded.Rule{{Target: target, Classification: "diagnostic", Fields: []string{"ok"}, Rows: 1, Bytes: 128, TimeoutMS: 10000}}}
	r, err := embedded.New(p, map[string]embedded.Adapter{target.Capability: reader}, embedded.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	w := embedded.Identity{Actor: "operator", Client: "client", Account: "a", Project: "north", Session: "s", App: "demo"}
	id, _, _ := r.Request(w, []embedded.Target{target}, embedded.Limits{TTL: time.Minute, Bytes: 500, Requests: 1})
	g, _ := r.Approve(id)
	a, b := mcp.NewInMemoryTransports()
	srv, err := diagnosticServer(r, w, g).Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	call, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, 1)
	go func() {
		_, err := session.CallTool(call, &mcp.CallToolParams{Name: target.Capability, Arguments: map[string]any{}})
		done <- err
	}()
	select {
	case <-entered:
		stop()
	case <-ctx.Done():
		t.Fatal("adapter did not start")
	}
	select {
	case <-interrupted:
	case <-ctx.Done():
		t.Fatal("MCP cancellation did not reach adapter")
	}
	if <-done == nil {
		t.Fatal("late result")
	}
}
