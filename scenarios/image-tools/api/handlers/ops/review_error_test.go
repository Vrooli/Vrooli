package ops

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"image-tools/internal/safety"
)

func TestOverlayWithoutRequiredChecksIsUnavailable(t *testing.T) {
	server, _, records := newTestServer(t)
	server.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			decisions := &safety.Decisions{HoldReview: func(context.Context, string, bool) (func(), error) { return nil, errors.New("checker offline") }}
			next.ServeHTTP(w, r.WithContext(safety.WithDecisions(r.Context(), decisions)))
		})
	})
	body, ct := multipartBody(t, pngBytes(t, 80, 60), `{"text":"hello"}`, nil)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ops/overlay?output=blob", body)
	req.Header.Set("Content-Type", ct)
	w := httptest.NewRecorder()
	server.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable || len(records.jobs) != 1 || records.jobs[0].ResultRef != "" {
		t.Fatalf("withheld output code=%d response=%q jobs=%v", w.Code, w.Body.String(), records.jobs)
	}
}
