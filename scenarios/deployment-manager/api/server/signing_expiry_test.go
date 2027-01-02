package server

import (
	"testing"
	"time"

	"deployment-manager/codesigning"
)

func TestEarliestSigningExpiryUsesOnlyDatedCodeSigningCertificates(t *testing.T) {
	certs := []codesigning.DiscoveredCertificate{
		{ExpiresAt: "2026-02-01T00:00:00Z"},
		{IsCodeSign: true},
		{IsCodeSign: true, ExpiresAt: "unknown"},
		{IsCodeSign: true, ExpiresAt: "2026-04-01T00:00:00Z"},
		{IsCodeSign: true, ExpiresAt: "2026-04-01T01:00:00+02:00"},
	}
	if got := earliestSigningExpiry(certs[:3]); !got.IsZero() {
		t.Fatalf("unexpected expiry without a valid signing date: %v", got)
	}
	want := time.Date(2026, time.March, 31, 23, 0, 0, 0, time.UTC)
	if got := earliestSigningExpiry(certs); !got.Equal(want) {
		t.Fatalf("earliest expiry = %v, want %v", got, want)
	}
}
