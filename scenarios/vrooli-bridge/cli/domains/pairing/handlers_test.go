package pairing

import (
	"strings"
	"testing"

	pairingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing"
)

func testPresets() []*pairingv1.PermissionPreset {
	return []*pairingv1.PermissionPreset{
		{Name: "read-only", Description: "Read status and telemetry", Scopes: []string{"system-monitor:read"}, Withholds: []string{"write", "destructive"}},
		{Name: "operate", Description: "Operate", Scopes: []string{"system-monitor:read", "system-monitor:write"}},
		{Name: "full-control", Description: "Full control", Scopes: []string{"system-monitor:destroy"}},
	}
}

func TestAPresetIsFoundByItsName(t *testing.T) {
	if scopes, err := presetScopes(testPresets(), "operate"); err != nil || len(scopes) != 2 {
		t.Fatalf("operate = %v, %v", scopes, err)
	}
	if _, err := presetScopes(testPresets(), "bogus"); err == nil || !strings.Contains(err.Error(), "read-only, operate, full-control") {
		t.Fatalf("unknown preset error = %v", err)
	}
}

func TestFormatRequestShowsFactsWordsAndApproveCommand(t *testing.T) {
	got := formatRequest(&pairingv1.PairingRequest{
		Id:                "req-1",
		Name:              "win-box",
		Os:                "windows",
		Arch:              "amd64",
		Status:            pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_PENDING,
		ConfirmationWords: []string{"amber", "orbit", "cedar"},
		KeyFingerprint:    "fp-123",
		Endpoint:          "192.168.1.20",
		Capabilities:      []string{"scenario"},
	})
	for _, expected := range []string{
		"req-1 — win-box [windows/amd64 status=pending]",
		"key fingerprint: fp-123",
		"confirmation words: amber orbit cedar",
		"endpoint: 192.168.1.20",
		"capabilities: scenario",
		"vrooli-bridge pair approve req-1 --confirm amber --confirm orbit --confirm cedar",
	} {
		if !strings.Contains(got, expected) {
			t.Fatalf("formatRequest missing %q:\n%s", expected, got)
		}
	}
}
