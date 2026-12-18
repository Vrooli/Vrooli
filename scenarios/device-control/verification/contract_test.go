package verification

import (
	"strings"
	"testing"
)

func TestInputBinding(t *testing.T) {
	raw := []byte(`{"url":"fixture://healthy","profile":"standard","interaction":{"click":"Show details","expect_text":"Details"}}`)
	in, err := ParseInput(raw)
	if err != nil {
		t.Fatal(err)
	}
	same, err := ParseInput([]byte(`{"profile":"standard", "interaction":{"expect_text":"Details","click":"Show details"}, "url":"fixture://healthy"}`))
	if err != nil || in.Fingerprint() != same.Fingerprint() {
		t.Fatal("irrelevant order changed job identity")
	}
	if len(in.Viewports()) != 2 || len(in.RequiredChecks()) != 6 {
		t.Fatal("wrong standard coverage")
	}
	same.Interaction.ExpectText = "Account changed"
	if in.Fingerprint() == same.Fingerprint() {
		t.Fatal("interaction changed without invalidating proof")
	}
	in.Profile = "quick"
	in.ExpectText = strings.Repeat("á", 120)
	if in.Validate() != nil || len(in.Viewports()) != 1 || len(in.RequiredChecks()) != 7 {
		t.Fatal("quick coverage")
	}
	in.ExpectText += "X"
	if in.Validate() == nil {
		t.Fatal("accepted oversized assertion")
	}
}

func TestRejectAmbiguousInput(t *testing.T) {
	for _, raw := range []string{
		`{"url":"fixture://healthy","profile":"quick","URL":"fixture://healthy"}`,
		`{"url":"fixture://healthy","profile":"quick","profile":"quick"}`,
		`{"url":"fixture://healthy","profile":"quick","interaction":{"click":"a","click":"b","expect_text":"x"}}`,
		`{"url":"fixture://healthy","profile":"quick","interaction":null}`,
		`{"url":"fixture://healthy","profile":"quick","expect_text":""}`,
		`{"url":"fixture://healthy","profile":"quick","expect_text":" x"}`,
		`{"url":"fixture://healthy","profile":"quick","expect_text":"line\nbreak"}`,
		`{"url":"fixture://healthy","profile":"quick","timeout":100}`,
		`{"url":"fixture://healthy","profile":"quick"} {}`,
		`{"url":"fixture://healthy","profile":"standard","interaction":{"click":"Show details"}}`,
		`{"url":"fixture://healthy","profile":"unlimited"}`,
		`{"url":"fixture://healthy"}`,
		strings.Repeat(" ", MaxInputBytes) + `{}`,
	} {
		if _, err := ParseInput([]byte(raw)); err == nil {
			t.Errorf("accepted ambiguous job %.120s", raw)
		}
	}
}

func TestClosedURLGrammar(t *testing.T) {
	for _, url := range []string{
		"fixture://unknown", "fixture://healthy/", "file:///tmp/test", "http://example.com",
		"https://127.0.0.1/", "https://router.local/", "https://[::1]/",
		"https://example.com:443/", "https://user@example.com", "https://example.com/?token=test",
		"https://example.com#", "https://example.com%2f.host/", "https://example.com/path%5c",
		"https://example.com\\@host.org", "https://UPPERCASE.net", "https://.example.com",
		"https://localhost", "https://example.com/path%00", "https://example.com/" + strings.Repeat("a", 2048),
	} {
		if (Input{URL: url, Profile: "quick"}).Validate() == nil {
			t.Errorf("accepted %.100s", url)
		}
	}
	for _, url := range []string{"fixture://healthy", "fixture://broken", "https://review.example.com/page", "https://review.example.com"} {
		if err := (Input{URL: url, Profile: "quick"}).Validate(); err != nil {
			t.Errorf("%s: %v", url, err)
		}
	}
}
