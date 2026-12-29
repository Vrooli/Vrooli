package activityedge

import (
	"net/http"
	"testing"
	"time"
)

// Scenario API binaries install a forwarding wrapper as the default
// transport before main. A private resource edge must own its own dialer.
func TestPrivateActivityEdgeAcceptsWrappedTransport(t *testing.T) {
	original := http.DefaultTransport
	http.DefaultTransport = struct{ http.RoundTripper }{original}
	defer func() { http.DefaultTransport = original }()
	h, err := ForResource("whisper")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.server("127.0.0.1:0", "unix:///private/bridge.sock", time.Second); err != nil {
		t.Fatal(err)
	}
}
