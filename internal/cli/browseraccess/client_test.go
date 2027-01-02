package browseraccess

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestIsolatedScreenshotRelease(t *testing.T) {
	for _, failure := range []string{"", "observe", "close"} {
		t.Run(failure, func(t *testing.T) {
			var steps []string
			owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.Header.Get("X-Agent-Identity-Token") != "actor" || r.Header.Get("X-Vrooli-Browser-Grant-Receipt") != "lease" {
					t.Error("missing admission")
				}
				var req map[string]any
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
				}
				switch r.URL.Path {
				case "/api/v1/browser/sessions":
					steps = append(steps, "open")
					if !reflect.DeepEqual(req, map[string]any{"backend": "managed", "reuse_mode": "fresh", "start_url": "https://fixture.example/", "viewport_width": float64(390), "viewport_height": float64(844)}) {
						t.Errorf("bad session plan: %v", req)
					}
					io.WriteString(w, `{"session_id":"s-1"}`)
				case "/api/v1/browser/sessions/s-1/observe", "/api/v1/browser/sessions/s-1/close":
					step := strings.TrimPrefix(r.URL.Path, "/api/v1/browser/sessions/s-1/")
					steps = append(steps, step)
					if len(req) != 0 {
						t.Error("unexpected input")
					}
					if failure == step {
						http.Error(w, "private detail", 403)
						return
					}
					io.WriteString(w, `{"session_id":"s-1","title":"ready"}`)
				default:
					t.Errorf("unexpected route %s", r.URL.Path)
				}
			}))
			defer owner.Close()
			client := brokerClient{baseURL: owner.URL + "/api/v1", token: "actor", grant: "lease", client: owner.Client()}
			data, err := client.screenshot(context.Background(), "https://fixture.example/", 390, 844)
			if (err == nil) != (failure == "") || err != nil && strings.Contains(err.Error(), "private") {
				t.Fatal("invalid error handling")
			}
			if failure == "" && !strings.Contains(string(data), "ready") {
				t.Fatal("missing observation")
			}
			if !reflect.DeepEqual(steps, []string{"open", "observe", "close"}) {
				t.Fatalf("order %v", steps)
			}
		})
	}
}

func TestScreenshotRejectsUnexpectedDestination(t *testing.T) {
	for _, v := range [][3]string{{"file:///private", "", ""}, {"https://user:secret@test.invalid", "", ""}, {"", "../a", ""}, {"", "web-console", "//invalid.example"}, {"", "web-console", "/\\bad"}, {"https://one.invalid", "web-console", "/"}} {
		if _, err := screenshotTarget(t.Context(), v[0], v[1], v[2]); err == nil {
			t.Error("unexpected target accepted")
		}
	}
	for _, size := range [][2]int{{-1, 1000}, {300, 0}, {3600, 3600}} {
		if _, err := (&brokerClient{}).screenshot(t.Context(), "https://fixture.example", size[0], size[1]); err == nil {
			t.Error("unbounded viewport")
		}
	}
}
