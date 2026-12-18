package repocontract

import (
	"strings"
	"testing"
)

func TestIsScenarioSlug(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  bool
	}{
		{name: "letters and digits", value: "code-facts2", want: true},
		{name: "single digit", value: "7", want: true},
		{name: "64 bytes", value: strings.Repeat("a", 64), want: true},
		{name: "empty", value: "", want: false},
		{name: "65 bytes", value: strings.Repeat("a", 65), want: false},
		{name: "leading hyphen", value: "-scenario", want: false},
		{name: "uppercase", value: "Code-Facts", want: false},
		{name: "underscore", value: "code_facts", want: false},
		{name: "path separator", value: "../code-facts", want: false},
		{name: "non ASCII", value: "scénario", want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := IsScenarioSlug(test.value); got != test.want {
				t.Fatalf("IsScenarioSlug(%q) = %t, want %t", test.value, got, test.want)
			}
		})
	}
}
