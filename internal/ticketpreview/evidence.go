package ticketpreview

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

var usd = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,2})?$`)

func optionalCents(value string) (*int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	if !usd.MatchString(value) {
		return nil, errors.New("Enter a USD amount with up to two decimal places.")
	}
	units, fraction, _ := strings.Cut(value, ".")
	n, err := strconv.ParseInt(strings.TrimLeft(units, "0")+(fraction + "00")[:2], 10, 64)
	if err != nil || n <= 0 || n > 99999999999 {
		return nil, errors.New("Enter an amount above zero and below $1 billion.")
	}
	return &n, nil
}

type finding struct {
	State string `json:"state"`
	Ref   string `json:"ref"`
}

// Only the evidence and assessment amounts come from the operator form.
func applyEvidence(record json.RawMessage, form url.Values) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(record, &fields); err != nil {
		return nil, err
	}
	findings := make(map[string]finding)
	for _, key := range []string{"terms", "period", "settled"} {
		state, ref := form.Get(key+"_state"), strings.TrimSpace(form.Get(key+"_ref"))
		if state != "unknown" && state != "yes" && !(key != "terms" && state == "no") {
			return nil, errors.New("Choose a finding for each evidence item.")
		}
		if !utf8.ValidString(ref) || strings.ContainsRune(ref, 0) || len(utf16.Encode([]rune(ref))) > 500 || (state != "unknown" && ref == "") {
			return nil, errors.New("Each verified finding needs a source reference of up to 500 characters.")
		}
		findings[key] = finding{state, ref}
	}
	fields["evidence"], _ = json.Marshal(findings)
	for _, key := range []string{"requested", "limit"} {
		if !form.Has(key) {
			return nil, errors.New("Include the requested credit and team limit fields, even when unknown.")
		}
		amount, err := optionalCents(form.Get(key))
		if err != nil {
			return nil, err
		}
		fields[key], _ = json.Marshal(amount)
	}
	return json.Marshal(fields)
}
