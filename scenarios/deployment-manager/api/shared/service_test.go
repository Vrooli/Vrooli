package shared

import "testing"

func TestServiceOrigin(t *testing.T) {
	for _, s := range []string{"http://127.0.0.1:2345", "http://[::1]:3456", "https://site.test/api"} {
		if got, err := ServiceOrigin(s); err != nil || got != s {
			t.Errorf("valid origin %q: %q %v", s, got, err)
		}
	}
	for _, s := range []string{"http://site.test", "https://user:secret@site.test", "https://site.test?q=1", "https://site.test/path#frag", "https://site.test/../api", "https://site.test/%2fapi", "file:///tmp/file"} {
		if _, err := ServiceOrigin(s); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}
