package httpaction

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/ponickkhan/olonghon/action"
)

func fixture(t *testing.T) definition {
	t.Helper()
	raw, err := os.ReadFile("../../examples/mapped-api/actions.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Actions []definition `json:"actions"`
	}
	if err = decode(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg.Actions[0]
}

func TestRejectInvalidMapping(t *testing.T) {
	for name, alter := range map[string]func(*definition){
		"extra field":         func(d *definition) { d.Request.Fields["other"] = "one.two" },
		"missing read field":  func(d *definition) { delete(d.Readback.Fields, "sku") },
		"duplicate write":     func(d *definition) { d.Request.Fields["units"] = d.Request.Fields["sku"] },
		"overlapping objects": func(d *definition) { d.Request.KeyField = "item" },
		"credential header":   func(d *definition) { d.Request.KeyHeader = "Authorization" },
		"cross origin":        func(d *definition) { d.Readback.Path = "//another.invalid/{key}" },
		"missing key":         func(d *definition) { d.Readback.Path = "/v2/holds" },
		"missing reference":   func(d *definition) { d.Readback.Reference = "" },
		"invalid method":      func(d *definition) { d.Request.Method = "GET" },
		"invalid field type":  func(d *definition) { d.Types["units"] = "float" },
		"unknown input":       func(d *definition) { d.Types["unitz"] = "integer" },
	} {
		t.Run(name, func(t *testing.T) {
			d := fixture(t)
			alter(&d)
			if _, err := newConnector(d); err == nil {
				t.Fatal("invalid config accepted")
			}
		})
	}
}

func TestMappedReadbackIsEvidence(t *testing.T) {
	const input = `{"site":"east","sku":"tray","priority":false,"units":2}`
	for _, tc := range []struct {
		name   string
		change func(map[string]any)
		want   string
	}{
		{"applied", func(map[string]any) {}, action.Verified},
		{"still pending", func(r map[string]any) { r["status"] = "pending" }, action.Unknown},
		{"missing evidence", func(r map[string]any) { delete(r, "reserved_units") }, action.Unknown},
		{"missing reference", func(r map[string]any) { delete(r, "hold_number") }, action.Unknown},
		{"wrong operation", func(r map[string]any) { r["external_id"] = "other" }, action.NeedsReview},
		{"wrong units", func(r map[string]any) { r["reserved_units"] = 3 }, action.NeedsReview},
		{"wrong type", func(r map[string]any) { r["reserved_units"] = "2" }, action.NeedsReview},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "POST" {
					w.WriteHeader(http.StatusAccepted)
					return
				}
				row := map[string]any{"hold_number": 12, "external_id": r.URL.Query().Get("external_id"), "location": "east", "product": "tray", "reserved_units": 2, "expedited": false, "status": "reserved"}
				tc.change(row)
				json.NewEncoder(w).Encode(map[string]any{"matches": []any{row}})
			}))
			defer server.Close()
			d := fixture(t)
			d.Endpoint = server.URL + "/v2/holds"
			c, err := newConnector(d)
			if err != nil {
				t.Fatal(err)
			}
			registry := Registry{actions: map[string]*connector{d.Name: c}}
			contracts := map[string]action.Contract{}
			allow, err := registry.Register(contracts, "app", nil)
			if err != nil {
				t.Fatal(err)
			}
			engine, err := action.Open(filepath.Join(t.TempDir(), "journal"), contracts, allow)
			if err != nil {
				t.Fatal(err)
			}
			defer engine.Close()
			got, err := engine.Submit(t.Context(), "app", action.Request{ID: "sample", Action: d.Name, Input: json.RawMessage(input)})
			if err != nil || got.Status != tc.want {
				t.Fatalf("receipt=%+v err=%v, want %s", got, err, tc.want)
			}
		})
	}
}

func TestMappedFieldTypes(t *testing.T) {
	d := fixture(t)
	d.Allow = map[string][]string{"units": {"2"}, "priority": {"false"}}
	c, err := newConnector(d)
	if err != nil {
		t.Fatal(err)
	}
	r := Registry{actions: map[string]*connector{d.Name: c}}
	policy, err := r.Register(map[string]action.Contract{}, "app", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"null", `"2"`, "1.1", "9007199254740992", "false"} {
		if _, err := c.Normalize(json.RawMessage(`{"site":"east","sku":"tray","priority":false,"units":` + v + `}`)); err == nil {
			t.Fatalf("invalid integer %s", v)
		}
	}
	for _, tc := range []struct {
		units string
		want  bool
	}{{"2", true}, {"3", false}} {
		n, err := c.Normalize(json.RawMessage(`{"site":"east","sku":"tray","priority":false,"units":` + tc.units + `}`))
		if err != nil || policy("app", d.Name, n) != tc.want {
			t.Fatal("typed policy mismatch")
		}
	}
}
