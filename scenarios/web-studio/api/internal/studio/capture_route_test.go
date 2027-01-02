package studio

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCaptureOutlivesTheOrdinaryResponseDeadline(t *testing.T) {
	slow := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(120 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	})
	for name, tc := range map[string]struct {
		handler http.Handler
		answers bool
	}{"ordinary": {slow, false}, "capture": {captureRoute(slow), true}} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewUnstartedServer(tc.handler)
			server.Config.WriteTimeout = 40 * time.Millisecond
			server.Start()
			defer server.Close()
			res, err := http.Get(server.URL)
			if err == nil {
				res.Body.Close()
			}
			if (err == nil) != tc.answers {
				t.Fatalf("answered = %v, want %v (%v)", err == nil, tc.answers, err)
			}
		})
	}
}
