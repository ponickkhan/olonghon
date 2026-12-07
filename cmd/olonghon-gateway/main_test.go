package main

import "testing"

func TestCreditLimit(t *testing.T) {
	for _, tc := range []struct {
		value      string
		configured bool
		want       int64
	}{{"", false, 100}, {"25", true, 25}, {"500", true, 500}, {"", true, 0},
		{"0", true, 0}, {"-1", true, 0}, {"1.25", true, 0}, {"ten", true, 0},
		{"9223372036854775808", true, 0}} {
		got, err := creditLimit(tc.value, tc.configured)
		if got != tc.want || (err != nil) != (tc.want == 0) {
			t.Errorf("creditLimit(%q, %t) = %d, %v", tc.value, tc.configured, got, err)
		}
	}
}
