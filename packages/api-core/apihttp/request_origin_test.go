package apihttp

import (
	"net/http/httptest"
	"testing"
)

func TestSameOriginOrNonBrowser(t *testing.T) {
	for _, test := range []struct {
		name, origin, site, host string
		want                     bool
	}{
		{"command", "", "", "", true},
		{"local UI", "http://localhost:7070", "same-origin", "localhost:7070", true},
		{"published UI", "https://kitchen.example", "same-origin", "kitchen.example", true},
		{"other origin", "https://other.example", "same-origin", "kitchen.example", false},
		{"other site", "", "cross-site", "", false},
		{"untrusted origin", "null", "none", "", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/data", nil)
			r.RemoteAddr = "127.0.0.1:8080"
			if test.origin != "" {
				r.Header.Set("Origin", test.origin)
			}
			if test.site != "" {
				r.Header.Set("Sec-Fetch-Site", test.site)
			}
			if test.host != "" {
				r.Header.Set("X-Forwarded-Host", test.host)
			}
			if got := SameOriginOrNonBrowser(r); got != test.want {
				t.Errorf("accepted = %t, want %t", got, test.want)
			}
			r.Header.Add("Sec-Fetch-Site", "same-origin")
			r.Header.Add("Sec-Fetch-Site", "cross-site")
			if SameOriginOrNonBrowser(r) {
				t.Fatal("ambiguous Fetch Metadata accepted")
			}
		})
	}
}
