package main

import (
	browserextension "github.com/vrooli/vrooli/packages/browserextension-go"
	"testing"
)

func TestChromeHostInventory(t *testing.T) {
	self := chromeInventoryEntry{browserextension.DeviceControlExtensionID, "1.9.23", true}
	companion := chromeInventoryEntry{browserextension.SecretsManagerExtensionID, "1.2.0", false}
	other := chromeInventoryEntry{"third-party", "1", true}
	for _, tc := range []struct {
		status  string
		entries []chromeInventoryEntry
		valid   bool
	}{
		{"", nil, true},
		{"partial", []chromeInventoryEntry{self}, true},
		{"partial", []chromeInventoryEntry{self, {companion.ID, companion.Version, true}}, true},
		{"partial", []chromeInventoryEntry{self, other}, false},
		{"partial", []chromeInventoryEntry{self, self}, false},
		{"complete", []chromeInventoryEntry{self, companion}, true},
		{"complete", []chromeInventoryEntry{self}, true},
		{"complete", []chromeInventoryEntry{self, other}, false},
		{"complete", []chromeInventoryEntry{self, self}, false},
		{"complete", []chromeInventoryEntry{companion}, false},
		{"partial", []chromeInventoryEntry{self, companion}, false},
	} {
		if (chromeInventory{tc.status, tc.entries}).valid(self.Version) != tc.valid {
			t.Errorf("unexpected inventory validation for %+v", tc)
		}
	}
}
