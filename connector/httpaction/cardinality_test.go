package httpaction

import (
	"errors"
	"github.com/ponickkhan/olonghon/action"
	"testing"
)

func TestReadbackCardinality(t *testing.T) {
	var m readMapping
	if err := decode([]byte(`{"exactly_one":{"items":"rows","total":"total"},"key":"rows.0.key","reference":"rows.0.id","fields":{"a":"rows.0.a"}}`), &m); err != nil {
		t.Fatal(err)
	}
	const row = `{"key":"k","id":"i","a":"x"}`
	for _, tc := range []struct {
		raw               string
		single, ambiguous bool
	}{
		{`{"rows":[],"total":0}`, false, false},
		{`{"rows":[` + row + `],"total":1}`, true, false},
		{`{"rows":[` + row + "," + row + `],"total":2}`, false, true},
		{`{"rows":[` + row + `],"total":2}`, false, true},
		{`{"rows":[` + row + `],"total":0}`, false, false},
		{`{"rows":[` + row + `],"total":"1"}`, false, false},
		{`{"rows":[` + row + `],"total":1.5}`, false, false},
		{`{"rows":[` + row + `]}`, false, false},
		{`{"rows":{},"total":1}`, false, false},
	} {
		obs, err := m.observation([]byte(tc.raw))
		if (obs != nil) != tc.single || (err != nil && !errors.Is(err, action.ErrMultipleMatches)) || errors.Is(err, action.ErrMultipleMatches) != tc.ambiguous {
			t.Errorf("%s: obs=%v, err=%v", tc.raw, obs, err)
		}
	}
	// Omitting the new rule retains the former first-row behavior.
	m.ExactlyOne = exactlyOneRule{}
	obs, err := m.observation([]byte(`{"rows":[` + row + "," + row + `]}`))
	if err != nil || obs == nil {
		t.Fatalf("legacy mapping: %v, %v", obs, err)
	}
}
func TestExactlyOneConfiguration(t *testing.T) {
	for _, raw := range []string{`null`, `{}`, `"rows"`, `{"items":"rows[]"}`, `{"items":"rows","total":null}`, `{"items":"rows","total":""}`, `{"items":"rows","totals":"count"}`} {
		var r readMapping
		if err := decode([]byte(`{"exactly_one":`+raw+`}`), &r); err == nil {
			t.Errorf("accepted malformed rule %s", raw)
		}
	}
	d := fixture(t)
	d.Readback.Reference = "other.0.id"
	if _, err := newConnector(d); err == nil {
		t.Fatal("accepted evidence from an unrelated collection")
	}
	var root readMapping
	if err := decode([]byte(`{"exactly_one":{"items":"$"},"key":"0.k","reference":"0.r","fields":{"a":"0.a"}}`), &root); err != nil {
		t.Fatal(err)
	}
	if err := root.validateMatchPaths(); err != nil {
		t.Fatal(err)
	}
	if obs, err := root.observation([]byte(`[{"k":"key","r":"ref","a":"v"}]`)); obs == nil || err != nil {
		t.Fatalf("root array: %v, %v", obs, err)
	}
}
