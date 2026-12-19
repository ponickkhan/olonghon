// Private protocol for the Swift fixture. The parent owns both pipe ends.
// Never attach an MCP client or an untrusted process to this control channel.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/ponickkhan/olonghon/embedded"
)

type message struct {
	Command    string
	Capability string
	Value      string
	ID         int
}
type response struct {
	State  string
	ID     int
	Result *embedded.Result `json:",omitempty"`
	Events []embedded.Event `json:",omitempty"`
}

func run(in io.Reader, out io.Writer) error {
	scan := bufio.NewScanner(in)
	scan.Buffer(make([]byte, 1024), 8192)
	send := json.NewEncoder(out)
	var runtime *embedded.Runtime
	var grant embedded.Grant
	targets := map[string]embedded.Target{}
	who := embedded.Identity{Actor: "operator", App: "swift", Account: "fixture", Client: "host", Project: "north", Session: "private-pipe"}
	limits := embedded.Limits{TTL: 30 * time.Minute, Requests: 100, Bytes: 65536}
	var current int
	var cancel context.CancelFunc

	frames := make(chan message)
	stopped := make(chan struct{})
	defer close(stopped)
	go func() {
		defer close(frames)
		for scan.Scan() {
			var m message
			decoder := json.NewDecoder(strings.NewReader(scan.Text()))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&m) != nil || decoder.Decode(new(any)) != io.EOF {
				m = message{Command: "invalid"}
			}
			select {
			case frames <- m:
			case <-stopped:
				return
			}
		}
	}()
	defer func() {
		if cancel != nil {
			cancel()
		}
		if runtime != nil {
			runtime.Close()
		}
	}()
	if err := send.Encode(response{State: "ready"}); err != nil {
		return err
	}
	// One read at a time. Only its matching callback or cancellation can finish it.
	for m := range frames {
		res := response{State: "denied", ID: m.ID}
		switch m.Command {
		case "invalid":
			return fmt.Errorf("invalid frame")
		case "register":
			if runtime != nil {
				return fmt.Errorf("duplicate registration")
			}
			policy := embedded.Policy{Version: 1}
			adapters := map[string]embedded.Adapter{}
			for _, name := range []string{"server.health", "service.status"} {
				t := embedded.Target{Project: "north", Kind: "server", ID: "worker", Revision: "v1", Capability: name}
				targets[name] = t
				policy.Rules = append(policy.Rules, embedded.Rule{Target: t, Classification: "health", Fields: []string{"state", "owner"}, Mask: []string{"owner"}, Rows: 1, Bytes: 128, TimeoutMS: 2000})
				adapters[name] = embedded.Adapter{
					Read: func(ctx context.Context, principal embedded.Identity, target embedded.Target) ([]embedded.Row, error) {
						if principal != who || target != t {
							return nil, fmt.Errorf("wrong binding")
						}
						if err := send.Encode(response{State: "host_read", ID: current}); err != nil {
							return nil, err
						}
						select {
						case <-ctx.Done():
							return nil, ctx.Err()
						case frame, ok := <-frames:
							if frame.Command == "revoke" {
								runtime.Revoke(grant.ID)
								return nil, context.Canceled
							}
							if !ok || frame.ID != current {
								cancel()
								return nil, context.Canceled
							}
							if frame.Command == "return" {
								return []embedded.Row{{"state": frame.Value, "owner": "synthetic", "debug": "private"}}, nil

							}
							cancel()
							return nil, context.Canceled

						}
					},
					Validate: func(_ embedded.Target, row embedded.Row) bool {
						return row["state"] == "offline" || row["state"] == "healthy"
					},
				}
			}
			var err error
			runtime, err = embedded.New(policy, adapters, embedded.Options{Retain: 128})
			if err != nil {
				return err
			}
			res.State = "registered"
		case "shutdown":
			return nil
		default:
			if runtime == nil {
				return fmt.Errorf("registration required")
			}
			switch m.Command {
			case "approve", "expand":
				scope := []embedded.Target{targets["server.health"]}
				if m.Command == "expand" {
					scope = append(scope, targets["service.status"])
				}
				if grant.ID != "" {
					runtime.Revoke(grant.ID)
				}
				id, _, _ := runtime.Request(who, scope, limits)
				var d embedded.Decision
				grant, d = runtime.Approve(id)
				res.State = d.Reason
			case "check", "read":
				target := targets[m.Capability]
				decision := runtime.Simulate(who, grant.ID, target)
				res.State = decision.Reason
				if m.Command == "read" && decision.Outcome == "ALLOW" {
					if m.ID <= current {
						return fmt.Errorf("nonmonotonic request")
					}
					current = m.ID
					ctx, stop := context.WithCancel(context.Background())
					cancel = stop
					result := runtime.Execute(ctx, who, grant.ID, target)
					stop()
					res.State = result.Decision.Reason
					res.Result = &result
				}
			case "revoke":
				runtime.Revoke(grant.ID)
				res.State = "revoked"
			case "history":
				res.Events = runtime.History()
				res.State = "history"
			}
		}
		if err := send.Encode(res); err != nil {
			return err
		}
	}
	return scan.Err()
}

func main() {
	if run(os.Stdin, os.Stdout) != nil {
		os.Exit(1)
	}
}
