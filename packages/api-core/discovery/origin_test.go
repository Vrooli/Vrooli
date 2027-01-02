package discovery

import "testing"

func TestParseHTTPOrigin(t *testing.T) {
	for raw, want := range map[string]string{
		" http://127.0.0.1:3210/ ": "http://127.0.0.1:3210",
		"https://device.local":     "https://device.local",
		"http://[::1]:65535":       "http://[::1]:65535",
	} {
		if got, err := ParseHTTPOrigin(raw); err != nil || got.String() != want {
			t.Errorf("ParseHTTPOrigin(%q) = %v, %v, want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{
		"", "//host", "ws://host", "http://:3000", "http://host:", "http://host:0",
		"https://host:65536", "https://user:secret@host", "https://host/route",
		"https://host//", "https://host/%2f", "https://host?", "https://host#",
		"https://host?q=secret", "https://host/#secret",
	} {
		if _, err := ParseHTTPOrigin(raw); err != errInvalidOrigin {
			t.Errorf("ParseHTTPOrigin accepted invalid input or disclosed details for %q", raw)
		}
	}
}
