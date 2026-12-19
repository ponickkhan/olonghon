package main

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"
	"time"
)

func TestPipeLifecycle(t *testing.T) {
	for _, mode := range []string{"timeout", "disconnect", "stale", "cancel", "revoke"} {
		t.Run(mode, func(t *testing.T) {
			in, host := io.Pipe()
			reader, out := io.Pipe()
			defer reader.Close()
			defer host.Close()
			finished := make(chan error, 1)
			go func() { finished <- run(in, out); out.Close() }()
			decode := json.NewDecoder(reader)
			send := json.NewEncoder(host)
			receive := func() response {
				t.Helper()
				timer := time.AfterFunc(4*time.Second, func() { reader.Close() })
				defer timer.Stop()
				var reply response
				if err := decode.Decode(&reply); err != nil {
					t.Fatal(err)
				}
				return reply
			}
			if receive().State != "ready" {
				t.Fatal("startup")
			}
			for _, command := range []string{"register", "approve", "read"} {
				if err := send.Encode(message{Command: command, ID: 1, Capability: "server.health"}); err != nil {
					t.Fatal(err)
				}
				r := receive()
				if command == "read" && r.State != "host_read" {
					t.Fatal(r)
				}
			}
			switch mode {
			case "disconnect":
				host.Close()
			case "stale":
				send.Encode(message{Command: "return", ID: 2, Value: "healthy"})
			case "revoke":
				send.Encode(message{Command: "revoke"})
			case "timeout":
			default:
				send.Encode(message{Command: mode, ID: 1})
			}
			reply := receive()
			if reply.Result == nil || len(reply.Result.Rows) > 0 || reply.State == "authorized" {
				t.Fatal(reply)
			}
			if mode == "revoke" {
				send.Encode(message{Command: "check", Capability: "server.health"})
				if receive().State != "grant_revoked" {
					t.Fatal("session still active")
				}
			}
			host.Close()
			if err := <-finished; err != nil {
				t.Fatal(err)
			}
		})
	}
}
func TestMalformedFrame(t *testing.T) {
	var out bytes.Buffer
	if run(bytes.NewBufferString("{bad-secret}\n"), &out) == nil || bytes.Contains(out.Bytes(), []byte("bad-secret")) {
		t.Fatal("malformed frame")
	}
}
