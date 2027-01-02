package keycatalog

import "testing"

func TestSecureBase(t *testing.T) {
	for _, base := range []string{"http://127.0.0.1:9000", "http://[::1]", "http://localhost", "https://host.example/search"} {
		if !SecureBase(base) {
			t.Errorf("unexpected refusal for %s", base)
		}
	}
	for _, base := range []string{"", ":", "https://", "file:///tmp/test", "http://localhost.example", "http://remote.example", "https://username@host", "https://host?", "https://host?query=1", "https://host#fragment"} {
		if SecureBase(base) {
			t.Errorf("invalid assertion target accepted: %s", base)
		}
	}
}
