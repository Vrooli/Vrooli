package capture

import (
	"net/netip"
	"testing"
)

// [REQ:SEO-AUDIT-CORE]
func TestPublicDestination(t *testing.T) {
	for _, s := range []string{"https://127.0.0.1/", "http://user:pass@example.org/", "https://example.org:8443", "https://example.org/?access_token=x", "file:///foo"} {
		if _, e := PublicURL(s); e == nil {
			t.Error("accepted private or credentialed target", s)
		}
	}
	if u, e := PublicURL("https://Example.com/en?lang=en#part"); e != nil || u.String() != "https://example.com/en?lang=en" {
		t.Fatal(u, e)
	}
	good := netip.MustParseAddr("93.184.216.34")
	if !publicAnswers([]netip.Addr{good}) {
		t.Fatal("public host blocked")
	}
	for _, s := range []string{"127.0.0.1", "10.0.0.4", "::1", "192.0.2.1", "100.65.0.1", "::ffff:127.0.0.1", "2001:db8::1", "169.254.169.254"} {
		if publicAnswers([]netip.Addr{good, netip.MustParseAddr(s)}) {
			t.Fatal("mixed DNS accepted", s)
		}
	}
}

func TestRejectSoftErrorAndRequireMarker(t *testing.T) {
	var b BrowserView
	if b.inspect([]byte("<title>Temporarily unavailable</title><h1>Try again</h1>"), "") {
		t.Fatal("soft error accepted")
	}
	html := []byte("<h1>Visitor guide</h1><script>Sign up</script>")
	if b.inspect(html, "Sign up") || !b.inspect(html, "visitor guide") {
		t.Fatal("marker evidence mismatch")
	}
}

func TestImmutableBoundedEvidence(t *testing.T) {
	r := Report{ID: "a", Actor: "owner", ProjectID: "abc", Status: "verified", Links: []Link{{Href: "#ok"}}}
	raw := []byte("source")
	Store(&r, raw)
	r.Links[0].Href = "forged"
	raw[0] = 'b'
	if _, ok := Fresh("other", "abc", ""); ok {
		t.Fatal("cross-actor cache hit")
	}
	if _, ok := Fresh("owner", "different", ""); ok {
		t.Fatal("cross-project cache hit")
	}
	got, source, ok := Lookup("a")
	if !ok || string(source) != "source" || got.Links[0].Href != "#ok" {
		t.Fatal("evidence mutated")
	}
}

func TestWithheldReasonDoesNotEchoUnverifiedContent(t *testing.T) {
	input := []byte(`{"manifest":{"privacy":{"redaction_status":"partial","redaction_reason":"canvas: private data"}}}`)
	if got := withheldReason(input); got != "Device Control cannot check the privacy of canvas graphics. Verify the page manually." {
		t.Fatal(got)
	}
	if withheldReason(nil) == withheldReason(input) {
		t.Fatal("missing evidence cannot identify a canvas")
	}
}
