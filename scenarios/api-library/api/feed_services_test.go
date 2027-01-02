package main

import "testing"

func TestSourceChecksDisabledInheritsRatesSettingOnlyWhenUnset(t *testing.T) {
	for _, tc := range []struct {
		source, rates string
		want          bool
	}{
		{"off", "on", true},
		{"on", "off", false},
		{"", "off", true},
		{"", "on", false},
	} {
		if got := sourceChecksDisabled(tc.source, tc.rates); got != tc.want {
			t.Errorf("source=%q rates=%q: got %v want %v", tc.source, tc.rates, got, tc.want)
		}
	}
}
