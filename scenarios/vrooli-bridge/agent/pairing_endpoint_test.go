package main

import (
	"testing"
)

func TestPairingEndpointPrefersExplicitOverride(t *testing.T) {
	if got := pairingEndpoint("http://192.168.1.173:18767", " 192.168.1.50 "); got != "192.168.1.50" {
		t.Fatalf("pairingEndpoint override = %q", got)
	}
}

func TestPairingEndpointDoesNotReportUnusableAddresses(t *testing.T) {
	for _, target := range []string{"", "not a url", "http://127.0.0.1:18767"} {
		if got := pairingEndpoint(target, ""); got != "" {
			t.Fatalf("pairingEndpoint(%q) = %q, want empty", target, got)
		}
	}
}
