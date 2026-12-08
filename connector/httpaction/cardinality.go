package httpaction

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/ponickkhan/olonghon/action"
)

type exactlyOneRule struct {
	Items string `json:"items"`
	Total string `json:"total,omitempty"`
}

// Reject explicit null or malformed rules at startup. Only omission disables the guard.
func (r *exactlyOneRule) UnmarshalJSON(raw []byte) error {
	var paths struct {
		Items string          `json:"items"`
		Total json.RawMessage `json:"total"`
	}
	if err := decode(raw, &paths); err != nil {
		return err
	}
	if paths.Items != "$" && !objectPath.MatchString(paths.Items) {
		return errors.New("readback exactly_one.items needs an array path or $")
	}
	var total string
	if paths.Total != nil && (json.Unmarshal(paths.Total, &total) != nil || !objectPath.MatchString(total)) {
		return errors.New("readback exactly_one.total needs a JSON path to an exact integer count")
	}
	*r = exactlyOneRule{Items: paths.Items, Total: total}
	return nil
}

func (m *readMapping) validateMatchPaths() error {
	if m.ExactlyOne.Items == "" {
		return nil
	}
	prefix := "0."
	if m.ExactlyOne.Items != "$" {
		prefix = m.ExactlyOne.Items + ".0."
	}
	if !strings.HasPrefix(m.Key, prefix) || !strings.HasPrefix(m.Reference, prefix) {
		return errors.New("readback key and reference must come from the exactly_one item")
	}
	for _, path := range m.Fields {
		if !strings.HasPrefix(path, prefix) {
			return errors.New("readback fields must come from the exactly_one item")
		}
	}
	return nil
}

func (r exactlyOneRule) check(record any) (bool, error) {
	collection := record
	if r.Items != "$" {
		collection, _ = lookup(record, r.Items)
	}
	rows, _ := collection.([]any)
	if len(rows) > 1 {
		return false, action.ErrMultipleMatches
	}
	if r.Total != "" {
		value, _ := lookup(record, r.Total)
		number, ok := value.(json.Number)
		if !ok {
			return false, nil
		}
		count, err := number.Int64()
		if err != nil || count < 1 {
			return false, nil
		}
		if count > 1 {
			return false, action.ErrMultipleMatches
		}
	}
	return len(rows) == 1, nil
}
