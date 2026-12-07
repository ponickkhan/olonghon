package ticketpreview

import (
	"net/url"
	"strings"
	"testing"
)

func TestEvidenceRequiresDocumentedFindings(t *testing.T) {
	for _, tc := range []struct{ field, value string }{
		{"terms_state", "no"}, {"period_state", "other"}, {"settled_ref", "  "}, {"terms_ref", strings.Repeat("😀", 251)},
		{"period_ref", "ref\x00x"}, {"requested", "1.001"}, {"requested", "0"}, {"limit", "1000000000"}, {"limit", "-4.20"},
	} {
		form := url.Values{"terms_state": {"yes"}, "period_state": {"yes"}, "settled_state": {"yes"},
			"terms_ref": {"Signed terms"}, "period_ref": {"Invoice 1"}, "settled_ref": {"Payment 1"}, "requested": {""}, "limit": {""}}
		form.Set(tc.field, tc.value)
		if _, err := applyEvidence([]byte(`{}`), form); err == nil {
			t.Errorf("accepted invalid %s", tc.field)
		}
	}
}

func TestOptionalCents(t *testing.T) {
	for value, want := range map[string]int64{" 000.01 ": 1, "7": 700, "7.2": 720, "999999999.99": 99999999999} {
		got, err := optionalCents(value)
		if err != nil || got == nil || *got != want {
			t.Errorf("invalid conversion for %q", value)
		}
	}
	got, err := optionalCents(" ")
	if got != nil || err != nil {
		t.Fatal("unknown amount should remain empty")
	}
}
