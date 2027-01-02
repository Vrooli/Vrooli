package strategy

import (
	"context"
	"strings"
	"testing"
)

type substrateStub struct {
	id   string
	decl Declaration
}

func (s substrateStub) ID() string { return s.id }
func (s substrateStub) Describe(context.Context) (Declaration, error) {
	return s.decl, nil
}

func TestVerifyFailsClosedOnUnknownSubstrate(t *testing.T) {
	s := substrateStub{id: "stub", decl: Declaration{
		StrategyID: "stub", Status: StatusAvailable,
		Substrates:   []string{"not-a-substrate"},
		Capabilities: map[string]Capability{},
	}}
	report := Verify(context.Background(), s)
	found := false
	for _, failure := range report.Failed {
		if strings.Contains(failure, "unknown execution substrate") {
			found = true
		}
	}
	if !found {
		t.Fatalf("failed = %+v, want an unknown-substrate finding", report.Failed)
	}
	if report.Status != StatusDegraded {
		t.Fatalf("status = %q, want %q", report.Status, StatusDegraded)
	}
}

func TestVerifyAcceptsKnownSubstrate(t *testing.T) {
	s := substrateStub{id: "stub", decl: Declaration{
		StrategyID: "stub", Status: StatusAvailable,
		Substrates:   []string{"macos-host"},
		Capabilities: map[string]Capability{},
	}}
	for _, failure := range Verify(context.Background(), s).Failed {
		if strings.Contains(failure, "unknown execution substrate") {
			t.Fatalf("a known substrate was reported as unknown: %s", failure)
		}
	}
}
