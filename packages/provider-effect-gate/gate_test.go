package effectgate

import "testing"

func TestDefaultAndUnknownProviderModesAreClosed(t *testing.T) {
	gate, err := New(Config{Modes: map[string]Mode{"hetzner": Live, "akash": Stub}})
	if err != nil {
		t.Fatal(err)
	}
	for _, provider := range []string{"", "unknown", "akash"} {
		if gate.AllowsMutation(provider) || gate.RequireMutation(provider, "create") == nil {
			t.Fatalf("provider %q unexpectedly allows mutation", provider)
		}
	}
	if !gate.AllowsMutation("hetzner") {
		t.Fatal("explicit live mode should allow the established provider")
	}
}

func TestGateRejectsInvalidModes(t *testing.T) {
	if _, err := New(Config{Default: Mode("automatic")}); err == nil {
		t.Fatal("invalid default mode accepted")
	}
	if _, err := New(Config{Modes: map[string]Mode{"akash": Mode("test")}}); err == nil {
		t.Fatal("invalid provider mode accepted")
	}
}
