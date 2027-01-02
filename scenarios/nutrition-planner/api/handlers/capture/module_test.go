package capture

import "testing"

func TestUsableGatewayURLRequiresLocalOrPrivateEndpoint(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want bool
	}{
		{"loopback", "http://127.0.0.1:8080", true},
		{"ipv6 loopback", "http://[::1]:8080", true},
		{"private address", "http://10.0.0.4:8080", true},
		{"container service", "http://ai-gateway:8080", true},
		{"local discovery", "https://ai-gateway.vrooli:8080", true},
		{"public endpoint", "https://example.com", false},
		{"public IP", "http://203.0.113.12:8080", false},
		{"credentials", "http://user:pass@ai-gateway:8080", false},
		{"query", "http://ai-gateway:8080?redirect=elsewhere", false},
		{"unsupported scheme", "file:///tmp/gateway", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := usableGatewayURL(test.url); got != test.want {
				t.Fatalf("usableGatewayURL(%q) = %v, want %v", test.url, got, test.want)
			}
		})
	}
}
