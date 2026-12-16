package main

import "testing"

// The derived endpoint stays on the concrete LAN IPv4 address. Auto-selecting
// "<hostname>.local" looked convenient on the control-plane host but failed on
// minimouse when macOS mDNS resolved the name to an unreachable IPv6 address;
// stable names belong in explicit operator configuration or managed DNS.
func TestControlPlaneURLForIPStaysOnConcreteAddress(t *testing.T) {
	if got := controlPlaneURLForIP("192.168.1.173", "18767"); got != "http://192.168.1.173:18767" {
		t.Fatalf("derived URL = %q", got)
	}
	if got := controlPlaneURLForIP("", "18767"); got != "http://127.0.0.1:18767" {
		t.Fatalf("empty IP fallback = %q", got)
	}
	if got := controlPlaneURLForIP("2001:db8::1", "18767"); got != "http://[2001:db8::1]:18767" {
		t.Fatalf("IPv6 URL = %q", got)
	}
}
