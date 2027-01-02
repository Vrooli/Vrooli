package main

import "testing"

func TestBrokerInternalOriginsRequireExplicitPolicy(t *testing.T) {
	for _, origin := range []string{
		"https://127.0.0.1",
		"https://[::1]",
		"https://[fd00::1]",
		"https://[fe80::1]",
		"https://192.168.2.1",
	} {
		if _, err := validateBrokerOrigin(origin, false); err == nil {
			t.Errorf("allowed internal destination %s without explicit policy", origin)
		}
		if _, err := validateBrokerOrigin(origin, true); err != nil {
			t.Errorf("rejected explicitly approved internal destination %s: %v", origin, err)
		}
	}
}
