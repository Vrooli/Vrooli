package agentaccess

import "testing"

func TestSelectedTabSocketFollowsPairingAPIMount(t *testing.T) {
	for origin, want := range map[string]string{
		"http://localhost:8080":             "ws://localhost:8080/api/v1/browser/bridge/socket?ticket=one%2Btwo",
		"https://example.test/":             "wss://example.test/api/v1/browser/bridge/socket?ticket=one%2Btwo",
		"https://example.test/api/v1/":      "wss://example.test/api/v1/browser/bridge/socket?ticket=one%2Btwo",
		"https://example.test/proxy/api/v1": "wss://example.test/proxy/api/v1/browser/bridge/socket?ticket=one%2Btwo",
	} {
		got, err := makeWebSocketURL(origin, "one+two")
		if err != nil || got != want {
			t.Errorf("origin %q returned %q, %v, want %q", origin, got, err, want)
		}
	}
}
