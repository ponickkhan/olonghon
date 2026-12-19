// One host decision authorizes repeated, bounded reads.
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/ponickkhan/olonghon/embedded"
)

func main() {
	who := embedded.Identity{Actor: "operator", App: "monitor", Account: "demo", Client: "local", Project: "north", Session: "fixture"}
	target := embedded.Target{Project: "north", Kind: "worker", ID: "sync", Revision: "r1", Capability: "worker.health"}
	policy := embedded.Policy{Version: 1, Rules: []embedded.Rule{{
		Target: target, Classification: "diagnostic", Fields: []string{"state"}, Rows: 1, Bytes: 256, TimeoutMS: 500,
	}}}
	adapter := embedded.Adapter{
		Read: func(ctx context.Context, w embedded.Identity, t embedded.Target) ([]embedded.Row, error) {
			if w != who || t != target {
				return nil, fmt.Errorf("binding changed")
			}
			return []embedded.Row{{"state": "offline", "private": "excluded"}}, nil
		},
		Validate: func(_ embedded.Target, row embedded.Row) bool {
			return row["state"] == "offline" || row["state"] == "healthy"
		},
	}
	r, err := embedded.New(policy, map[string]embedded.Adapter{target.Capability: adapter}, embedded.Options{})
	if err != nil {
		log.Fatal(err)
	}
	defer r.Close()
	proposal, prompt, decision := r.Request(who, []embedded.Target{target}, embedded.Limits{TTL: 30 * time.Minute, Requests: 100, Bytes: 65536})
	if !prompt {
		log.Fatal(decision.Explanation)
	}
	// Simulates the operator accepting this exact proposal in trusted host UI.
	grant, decision := r.Approve(proposal)
	if decision.Outcome != "ALLOW" {
		log.Fatal(decision.Explanation)
	}
	for range 100 {
		result := r.Execute(context.Background(), who, grant.ID, target)
		if result.Decision.Outcome != "ALLOW" || len(result.Rows) != 1 || len(result.Rows[0]) != 1 {
			log.Fatal("read failed")
		}
	}
	fmt.Println("1 approval, 100 filtered reads,", r.Active()[0].Bytes, "data bytes")
	r.Revoke(grant.ID)
	fmt.Println(r.Simulate(who, grant.ID, target).Outcome)
}
