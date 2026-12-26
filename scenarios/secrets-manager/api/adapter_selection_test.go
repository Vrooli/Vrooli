package main

import (
	"encoding/json"
	"testing"
)

func TestAdapterSelectionIsExplicitAndUnambiguous(t *testing.T) {
	item := VaultItem{Type: "api_credential", ID: "key", VaultID: "personal", Username: "fixture", URI: "https://example.test"}
	match := keyAdapter{"local", "personal", item.ID, item.Username, item.URI, "/issue", "/inspect"}
	other := match
	other.Item = "another"
	for _, tc := range []struct {
		name      string
		profiles  any
		available bool
	}{
		{"single", match, true}, {"several", []keyAdapter{other, match}, true}, {"ambiguous", []keyAdapter{match, match}, false}, {"different", other, false}, {"none", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := json.Marshal(tc.profiles)
			t.Setenv("SECRETS_MANAGER_KEY_ADAPTER", string(raw))
			if _, ok := keyAdapterFor("local", item); ok != tc.available {
				t.Fatalf("available = %v", ok)
			}
			if _, ok := keyAdapterFor("other", item); ok {
				t.Fatal("cross-workspace adapter")
			}
		})
	}
	for _, raw := range []string{`[{"unknown":true}]`, `{}{}`, `[{}]` + " trailing"} {
		if _, ok := selectAdapter(raw, func(keyAdapter) bool { return true }); ok {
			t.Fatal("invalid adapter accepted")
		}
	}
}
