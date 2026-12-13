package discovery

import "testing"

func TestDirectoryRejectsInvalidObservations(t *testing.T) {
	for _, raw := range []string{"[]", "null", "<html>", `[{"id":"a","website":"https://a"},{"id":"a","website":"https://b"}]`, `[{"id":"a","website":"http://a"}]`} {
		if _, err := communityDigest([]byte(raw)); err == nil {
			t.Error("accepted invalid provider file", raw)
		}
	}
	for _, raw := range []string{"{}", "null", "<html>", `{"api":{"preferred":"missing","versions":{}}}`, `{"api":{"preferred":"v1","versions":{"v1":{"swaggerUrl":"https://other.example"}}}}`} {
		if _, err := openAPIDigest([]byte(raw)); err == nil {
			t.Error("accepted invalid spec index", raw)
		}
	}
}
