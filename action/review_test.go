package action_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ponickkhan/olonghon/action"
	"github.com/ponickkhan/olonghon/postgres"
	"github.com/ponickkhan/olonghon/sandbox"
)

func TestReviewAcrossJournals(t *testing.T) {
	for _, backend := range []string{"embedded", "postgres"} {
		t.Run(backend, func(t *testing.T) {
			dir := t.TempDir()
			ledger, err := sandbox.Open(filepath.Join(dir, "provider"))
			if err != nil {
				t.Fatal(err)
			}
			defer ledger.Close()
			p := &probe{Credits: ledger}
			p.observe = func(context.Context, string) (*action.Observation, error) { return nil, nil }
			contracts := map[string]action.Contract{sandbox.Name: p}
			allow := func(actor, name string, input json.RawMessage) bool { return true }
			ctx := context.Background()
			open := func() *action.Engine {
				t.Helper()
				var e *action.Engine
				var err error
				if backend == "embedded" {
					e, err = action.Open(filepath.Join(dir, "journal"), contracts, allow)
				} else {
					dsn := os.Getenv("OLONGHON_TEST_DATABASE_URL")
					if dsn == "" {
						t.Skip("PostgreSQL connection required")
					}
					store, openErr := postgres.Open(ctx, dsn)
					if openErr != nil {
						t.Fatal(openErr)
					}
					e, err = action.New(store, contracts, allow)
				}
				if err != nil {
					t.Fatal(err)
				}
				return e
			}
			e := open()
			actor := fmt.Sprintf("operator-%d", time.Now().UnixNano())
			req := intent
			want := map[string]string{}
			submit := func(actor, id string) {
				t.Helper()
				req.ID = id
				if _, err := e.Submit(ctx, actor, req); err != nil {
					t.Fatal(err)
				}
			}
			for i := 0; i < 27; i++ {
				id := fmt.Sprintf("ticket-%02d", i)
				submit(actor, id)
				want[id] = action.Unknown
			}
			submit(actor+"-other", "private-case")
			p.observe = func(context.Context, string) (*action.Observation, error) {
				return &action.Observation{Reference: "mismatch"}, nil
			}
			submit(actor, "disputed")
			want["disputed"] = action.NeedsReview
			p.observe = nil
			submit(actor, "resolved")
			e.Close()
			e = open()
			defer e.Close()
			after := ""
			for pageNo := 0; pageNo < 2; pageNo++ {
				page, err := e.Review(ctx, actor, after)
				if err != nil {
					t.Fatal(err)
				}
				if pageNo == 0 && (len(page.Items) != 25 || page.Next == "") {
					t.Fatalf("invalid first page: %+v", page)
				}
				if pageNo == 1 && page.Next != "" {
					t.Fatal("unexpected third page")
				}
				for _, row := range page.Items {
					if want[row.ID] != row.Status || row.Action != sandbox.Name {
						t.Fatalf("unexpected review item: %+v", row)
					}
					delete(want, row.ID)
				}
				after = page.Next
			}
			if len(want) != 0 {
				t.Fatalf("missing operations: %v", want)
			}
		})
	}
}
