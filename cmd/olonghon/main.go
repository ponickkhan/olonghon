package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/ponickkhan/olonghon/action"
	"github.com/ponickkhan/olonghon/connector/httpaction"
	"github.com/ponickkhan/olonghon/internal/httpapi"
	"github.com/ponickkhan/olonghon/internal/stackcli"
	"github.com/ponickkhan/olonghon/sandbox"
)

type runtime struct {
	engine   *action.Engine
	provider *sandbox.Credits
}

func openRuntime(dir string) (*runtime, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	provider, err := sandbox.Open(filepath.Join(dir, "sandbox.db"))
	if err != nil {
		return nil, err
	}
	engine, err := action.Open(filepath.Join(dir, "journal.db"), map[string]action.Contract{sandbox.Name: provider}, sandbox.Policy)
	if err != nil {
		provider.Close()
		return nil, err
	}
	return &runtime{engine, provider}, nil
}
func (r *runtime) close() { r.engine.Close(); r.provider.Close() }

func selfTest() error {
	dir, err := os.MkdirTemp("", "olonghon-self-test-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	ctx := context.Background()
	r, err := openRuntime(dir)
	if err != nil {
		return err
	}
	req := action.Request{ID: "lost-reply", Action: sandbox.Name, Input: json.RawMessage(`{"account":"demo-account","units":25}`)}
	r.provider.LoseNextReply()
	first, err := r.engine.Submit(ctx, sandbox.Actor, req)
	r.close()
	if err != nil {
		return err
	}
	if first.Status != action.Unknown {
		return fmt.Errorf("expected unknown, got %s", first.Status)
	}
	fmt.Println("PASS  Provider committed; response lost; outcome recorded as unknown.")
	r, err = openRuntime(dir)
	if err != nil {
		return err
	}
	defer r.close()
	recovered, err := r.engine.Reconcile(ctx, sandbox.Actor, req.ID)
	if err != nil {
		return err
	}
	if recovered.Status != action.Verified {
		return fmt.Errorf("readback failed: %s", recovered.Status)
	}
	replay, err := r.engine.Submit(ctx, sandbox.Actor, req)
	if err != nil {
		return err
	}
	if replay.Reference != recovered.Reference || replay.Status != action.Verified {
		return errors.New("replay receipt changed")
	}
	fmt.Println("PASS  Reopened journal and provider; verified by readback; replay returned the same receipt.")
	req.Input = json.RawMessage(`{"account":"demo-account","units":101}`)
	if _, err = r.engine.Submit(ctx, sandbox.Actor, req); !errors.Is(err, action.ErrConflict) {
		return fmt.Errorf("expected key conflict, got %v", err)
	}
	req.ID = "over-limit"
	denied, err := r.engine.Submit(ctx, sandbox.Actor, req)
	if err != nil {
		return err
	}
	if denied.Status != action.Denied {
		return errors.New("policy failed")
	}
	n, err := r.provider.Count()
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("expected 1 provider effect, got %d", n)
	}
	fmt.Println("PASS  Changed input rejected; over-limit action denied; exactly one synthetic credit recorded.")
	if err := httpaction.SelfTestReadback(filepath.Join(dir, "readback.db")); err != nil {
		return err
	}
	fmt.Println("PASS  Readback kept zero matches unknown, accepted one matching record, and flagged two for review.")
	return nil
}

// lostReply discards the first successful write acknowledgement across the
// configured actions. Policy checks, dispatch and readback still run normally.
type lostReply struct {
	action.Contract
	first *sync.Once
}

func (c lostReply) Execute(ctx context.Context, key string, input json.RawMessage) error {
	err := c.Contract.Execute(ctx, key, input)
	if err == nil {
		c.first.Do(func() { err = errors.New("simulated lost write acknowledgement") })
	}
	return err
}

func serve(args []string) error {
	options := flag.NewFlagSet("serve", flag.ContinueOnError)
	dir := options.String("state", ".olonghon", "local journal and synthetic provider directory")
	port := options.Int("port", 8787, "loopback port; 0 picks an available port")
	actionsFile := options.String("actions", "", "host HTTP action configuration file")
	lose := options.Bool("lose-first-reply", false, "simulate loss of the first successful write acknowledgement")
	if err := options.Parse(args); err != nil {
		return err
	}
	var engine *action.Engine
	label := "synthetic provider"
	if *actionsFile != "" {
		registry, err := httpaction.Load(*actionsFile)
		if err != nil {
			return err
		}
		contracts := make(map[string]action.Contract)
		policy, err := registry.Register(contracts, sandbox.Actor, nil)
		if err != nil {
			return err
		}
		if *lose {
			var first sync.Once
			for name, contract := range contracts {
				contracts[name] = lostReply{contract, &first}
			}
		}
		if err = os.MkdirAll(*dir, 0700); err != nil {
			return err
		}
		engine, err = action.Open(filepath.Join(*dir, "journal.db"), contracts, policy)
		if err != nil {
			return err
		}
		defer engine.Close()
		label = "HTTP actions"
	} else {
		r, err := openRuntime(*dir)
		if err != nil {
			return err
		}
		defer r.close()
		if *lose {
			r.provider.LoseNextReply()
		}
		engine = r.engine
	}
	l, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		return err
	}
	fmt.Printf("Olonghon %s ready at http://%s\n", label, l.Addr())
	server := http.Server{Handler: httpapi.New(engine, l.Addr().String()), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second}
	return server.Serve(l)
}
func main() {
	var err error
	if len(os.Args) == 2 && os.Args[1] == "self-test" {
		err = selfTest()
	} else if len(os.Args) >= 2 && os.Args[1] == "serve" {
		err = serve(os.Args[2:])
	} else if len(os.Args) >= 2 && os.Args[1] == "stack" {
		err = stackcli.Run(os.Args[2:])
	} else {
		fmt.Fprintln(os.Stderr, "Usage: olonghon self-test | serve [--actions FILE] [--state DIR] [--port PORT] [--lose-first-reply] | stack [--role all|api|worker] [--port PORT]")
		os.Exit(2)
	}
	if err != nil {
		log.Fatal(err)
	}
}
