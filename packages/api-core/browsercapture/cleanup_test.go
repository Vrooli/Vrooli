package browsercapture

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestReleasePublicAfterCancellation(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "DELETE" || r.URL.Path != Path+"bundles/"+testID {
			t.Errorf("unexpected cleanup call %s", r.URL.Path)
		}
		if calls.Add(1) == 1 {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	}))
	defer server.Close()
	c := Client{BaseURL: server.URL, HTTP: server.Client()}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	manifest := testManifest()
	raw := func() []byte { b, _ := json.Marshal(map[string]any{"manifest": manifest}); return b }
	manifest.Privacy.External = true
	manifest.Privacy.Ephemeral = true
	if c.ReleasePublic(ctx, raw()) == nil || calls.Load() != 0 {
		t.Fatal("retained scenario cleanup attempted")
	}
	manifest.Source.Kind = "url"
	manifest.Privacy.RedactionStatus = "partial"
	if e := c.ReleasePublic(ctx, raw()); e != nil || calls.Load() != 2 {
		t.Fatal("cleanup not retried", e)
	}
	manifest.Privacy.Ephemeral = false
	if c.ReleasePublic(ctx, raw()) == nil || calls.Load() != 2 {
		t.Fatal("retained public capture cleanup attempted")
	}
}
