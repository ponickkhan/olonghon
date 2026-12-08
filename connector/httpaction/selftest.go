package httpaction

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/ponickkhan/olonghon/action"
)

// sampleSearch supplies local provider replies to the same readback mapper used by HTTP.
type sampleSearch struct {
	*connector
	count int
}

func (*sampleSearch) Execute(context.Context, string, json.RawMessage) error { return nil }
func (s *sampleSearch) Observe(_ context.Context, key string) (*action.Observation, error) {
	rows := make([]map[string]string, s.count)
	for i := range rows {
		rows[i] = map[string]string{"key": key, "id": strconv.Itoa(i + 1), "queue": "support"}
	}
	raw, err := json.Marshal(map[string]any{"matches": rows})
	if err != nil {
		return nil, err
	}
	return s.Readback.observation(raw)
}

// SelfTestReadback exercises the configured readback rule and durable receipts without network access.
func SelfTestReadback(journal string) error {
	var def definition
	err := decode([]byte(`{"name":"search","description":"Self-test","endpoint":"http://127.0.0.1/search",
 "fields":["queue"],"allow":{"queue":["support"]},"readback":{"path":"/search?q={key}",
 "exactly_one":{"items":"matches"},"key":"matches.0.key","reference":"matches.0.id","fields":{"queue":"matches.0.queue"}}}`), &def)
	if err != nil {
		return err
	}
	c, err := newConnector(def)
	if err != nil {
		return err
	}
	sample := &sampleSearch{connector: c}
	engine, err := action.Open(journal, map[string]action.Contract{def.Name: sample}, func(string, string, json.RawMessage) bool { return true })
	if err != nil {
		return err
	}
	defer engine.Close()
	for count, want := range []string{action.Unknown, action.Verified, action.NeedsReview} {
		sample.count = count
		got, err := engine.Submit(context.Background(), "selftest", action.Request{ID: strconv.Itoa(count), Action: def.Name, Input: json.RawMessage(`{"queue":"support"}`)})
		if err != nil {
			return err
		}
		if got.Status != want || (count == 1 && got.Reference != "1") || (count != 1 && got.Reference != "") {
			return fmt.Errorf("readback self-test with %d matches: got %+v, expected %s", count, got, want)
		}
	}
	return nil
}
