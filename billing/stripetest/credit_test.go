package stripetest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/ponickkhan/olonghon/action"
)

func TestLostReplyAndPaginatedEvidence(t *testing.T) {
	const customer = "cus_Pilot"
	a, err := New("rkcs_test_fixture", customer, true)
	if err != nil {
		t.Fatal(err)
	}
	var writes atomic.Int32
	var storedKey string
	var duplicate atomic.Bool
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/customers/"+customer+"/balance_transactions" {
			t.Errorf("wrong path %s", r.URL.Path)
		}
		switch r.Method {
		case "POST":
			writes.Add(1)
			storedKey = r.FormValue("metadata[olonghon_operation_key]")
			if storedKey == "" || r.Header.Get("Idempotency-Key") != "olonghon-"+storedKey || r.FormValue("amount") != "-25" || r.FormValue("currency") != "usd" {
				t.Error("wrong Stripe request")
			}
			fmt.Fprint(w, `{"id":"cbtxn_trial"}`)
		case "GET":
			tx := map[string]any{"id": "cbtxn_trial", "object": "customer_balance_transaction", "type": "adjustment", "customer": customer, "amount": -25, "currency": "usd", "livemode": false, "metadata": map[string]string{"olonghon_operation_key": storedKey}}
			page := map[string]any{"object": "list", "has_more": false, "data": []any{tx}}
			if r.URL.Query().Get("starting_after") == "" {
				page["has_more"] = true
				first := map[string]any{"id": "cbtxn_newer"}
				if duplicate.Load() {
					first["metadata"] = tx["metadata"]
				}
				page["data"] = []any{first}
			} else if r.URL.Query().Get("starting_after") != "cbtxn_newer" {
				t.Error("wrong cursor")
			}
			json.NewEncoder(w).Encode(page)
		default:
			t.Error("unexpected method")
		}
	}))
	defer s.Close()
	a.endpoint = s.URL
	e, err := action.Open(filepath.Join(t.TempDir(), "journal"), map[string]action.Contract{Name: a}, func(_, _ string, input json.RawMessage) bool { return a.Allows(input) })
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	req := action.Request{ID: "ticket-25", Action: Name, Input: json.RawMessage(`{"customer":"cus_Pilot","amount_cents":25}`)}
	ctx := context.Background()
	r, err := e.Submit(ctx, "pilot", req)
	if err != nil || r.Status != action.Unknown {
		t.Fatal(r, err)
	}
	r, err = e.Reconcile(ctx, "pilot", req.ID)
	if err != nil || r.Status != action.Verified || r.Reference != "cbtxn_trial" {
		t.Fatal(r, err)
	}
	r, err = e.Submit(ctx, "pilot", req)
	if err != nil || r.Reference != "cbtxn_trial" || writes.Load() != 1 {
		t.Fatal(r, err, writes.Load())
	}
	req.ID = "duplicate-evidence"
	duplicate.Store(true)
	r, err = e.Submit(ctx, "pilot", req)
	if err != nil || r.Status != action.NeedsReview {
		t.Fatal(r, err)
	}
}
func TestTestModeOnly(t *testing.T) {
	if _, err := New("sk_live_fixture", "cus_Test", false); err == nil {
		t.Fatal("live key accepted")
	}
	a, err := New("rk_test_fixture", "cus_Test", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`{"customer":"cus_Other","amount_cents":25}`, `{"customer":"cus_Test","amount_cents":101}`} {
		if a.Allows(json.RawMessage(raw)) {
			t.Fatal("unauthorized credit", raw)
		}
	}
}

func TestTeamCreditLimit(t *testing.T) {
	for _, limit := range []int64{25, 500} {
		policy := Policy{Customer: "cus_Test", MaxCreditCents: limit}
		a, err := NewWithPolicy("rk_test_fixture", policy, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			customer string
			cents    int64
			allow    bool
		}{
			{policy.Customer, limit, true}, {policy.Customer, limit + 1, false},
			{policy.Customer, 0, false}, {"cus_Other", 1, false},
		} {
			raw, err := json.Marshal(Credit{Customer: tc.customer, Amount: tc.cents})
			if err != nil || a.Allows(raw) != tc.allow {
				t.Fatalf("limit %d, input %s: expected allow=%v", limit, raw, tc.allow)
			}
		}
	}
}
