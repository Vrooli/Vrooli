package main

import (
	"reflect"
	"testing"
)

// [REQ:SEC-CLI-001] Automation-friendly command normalization
func TestNormalizeArgs(t *testing.T) {
	app := &App{}
	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{name: "config alias", in: []string{"config"}, want: []string{"configure"}},
		{name: "credentials default status", in: []string{"credentials", "--resource", "postgres"}, want: []string{"credentials", "status", "--resource", "postgres"}},
		{name: "scenario default list", in: []string{"scenario"}, want: []string{"scenarios", "list"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := app.normalizeArgs(tt.in); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("normalizeArgs(%v) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}
