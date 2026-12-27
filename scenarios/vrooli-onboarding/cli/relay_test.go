package main

import (
	"encoding/json"
	"os"
	"testing"
)

// The relay to a joined computer passes only a call that is declared, and asks
// for what it declares. A call that hands out keys is a change, so a computer
// that may only be looked at refuses it.
func TestCallsForKeysAreRelayedAsChanges(t *testing.T) {
	data, err := os.ReadFile("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	effects := map[string]string{}
	var walk func(any)
	walk = func(node any) {
		switch value := node.(type) {
		case map[string]any:
			if method, ok := value["method"].(string); ok {
				effect, _ := value["effect"].(string)
				effects[method] = effect
			}
			for _, inside := range value {
				walk(inside)
			}
		case []any:
			for _, inside := range value {
				walk(inside)
			}
		}
	}
	var manifest any
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	walk(manifest)
	for _, method := range []string{"MakeRecoverySheet", "PackKeys"} {
		if effects[method] != "write" {
			t.Errorf("%s is declared %q", method, effects[method])
		}
	}
}
