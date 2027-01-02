package urlpolicy

import "testing"

func TestIsPublicHTTPSPage(t *testing.T) {
	for _, tc := range []struct {
		name string
		url  string
		max  int
		want bool
	}{
		{"public URL", "https://example.org/path?q=1", 2048, true},
		{"subdomain", "https://docs.example.org/", 2048, true},
		{"HTTP", "http://example.org", 2048, false},
		{"userinfo", "https://user@example.org", 2048, false},
		{"IPv4", "https://127.0.0.1/path", 2048, false},
		{"IPv6", "https://[::1]/path", 2048, false},
		{"single label", "https://service/path", 2048, false},
		{"localhost suffix", "https://api.localhost/", 2048, false},
		{"local suffix", "https://api.local/", 2048, false},
		{"internal suffix", "https://api.internal/", 2048, false},
		{"test suffix", "https://api.test/", 2048, false},
		{"fragment", "https://example.org/#part", 2048, false},
		{"newline", "https://example.org/\n", 2048, false},
		{"too long", "https://example.org/", 8, false},
		{"invalid bound", "https://example.org/", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsPublicHTTPSPage(tc.url, tc.max); got != tc.want {
				t.Fatalf("IsPublicHTTPSPage(%q, %d) = %t, want %t", tc.url, tc.max, got, tc.want)
			}
		})
	}
}
