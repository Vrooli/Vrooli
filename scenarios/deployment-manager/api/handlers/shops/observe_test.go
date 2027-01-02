package shops

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPublicObservationRequiresActualDownload(t *testing.T) {
	const file = "test installer"
	var site *httptest.Server
	site = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("private request")
		}
		if r.URL.Path == "/file" {
			w.Write([]byte(file))
			return
		}
		if r.URL.Path != "/api/v1/downloads" || r.URL.Query().Get("platform") != "linux" {
			t.Error(r.URL)
		}
		app := r.URL.Query().Get("app")
		switch app {
		case "missing":
			http.NotFound(w, r)
			return
		case "closed":
			w.WriteHeader(404)
			w.Write([]byte(`{"message":"Download not found for this platform."}`))
			return
		case "paid":
			w.WriteHeader(403)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"app_key": app, "release_version": "1", "platform": "linux", "artifact_url": site.URL + "/file"})
	}))
	defer site.Close()
	q := ramp.ShopRequest{Platform: "linux", Version: "1", Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(file))), Channel: "stable"}
	for app, want := range map[string]string{"private-test": "open", "paid": "needs_you", "closed": "closed", "missing": ""} {
		state, _, err := observe(context.Background(), site.Client(), site.URL, app, q)
		if state != want || (err != nil) != (want == "") {
			t.Fatal(app, state, err)
		}
	}
	q.Digest = fmt.Sprintf("%x", sha256.Sum256([]byte("other")))
	if state, _, _ := observe(context.Background(), site.Client(), site.URL, "private-test", q); state != "stuck" {
		t.Fatal(state)
	}
	if _, _, err := observe(context.Background(), publicClient(), site.URL, "private-test", q); err == nil {
		t.Fatal("local proof accepted by production transport")
	}
}
