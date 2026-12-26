package storepackage

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestStoredReceiptRequiresMatchingVersionAndPlatformChecks(t *testing.T) {
	r := Receipt{Schema: "vrooli.desktop-package.v1", Status: "local_only", App: "example", Version: "1.2.3",
		CreatedAt: time.Now().UTC(), Bytes: 12, SHA256: strings.Repeat("a", 64), Identity: "org.example.app"}
	for _, tc := range []struct {
		shop, arch, file string
		checks           []string
	}{
		{"win", "x64", "package.msix", []string{"pe_x64", "store_assets", "makeappx"}},
		{"mac", "arm64", "package.zip", []string{"bundle_identity", "arm64", "developer_id", "hardened_runtime", "stapled", "gatekeeper"}},
	} {
		t.Run(tc.shop, func(t *testing.T) {
			r.Shop, r.Architecture, r.File, r.Checks = tc.shop, tc.arch, tc.file, tc.checks
			check := func(version string, want bool) {
				t.Helper()
				raw, err := json.Marshal(r)
				if err != nil {
					t.Fatal(err)
				}
				got, err := parseReceipt(string(raw), r.App, r.Shop, version)
				if (err == nil) != want || (got != nil) != want {
					t.Fatalf("version %q checks %v: got %v, %v", version, r.Checks, got, err)
				}
			}
			check("", true)
			check("1.2.3", true)
			check("1.2.4", false)
			r.Checks = r.Checks[:len(r.Checks)-1]
			check("", false)
		})
	}
}
