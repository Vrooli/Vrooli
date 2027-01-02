package middleware_test

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/middleware"

	"github.com/vrooli/api-core/scheduletest"

	"github.com/stretchr/testify/require"
)

// TestLoggingMiddleware_LogsDuration proves the FakeClock seam works:
// the middleware reads time twice (request start, request end), so
// advancing the fake clock inside the inner handler produces a
// deterministic duration string in the log output.
//
// Without the Clock seam this test would have to time.Sleep(150ms)
// and assert on a fuzzy match — flaky on loaded CI, undefined on
// fast hardware.
func TestLoggingMiddleware_LogsDuration(t *testing.T) {
	clk := scheduletest.New(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	buf := &bytes.Buffer{}
	logger := log.New(buf, "", 0)

	mw := middleware.NewLoggingMiddleware(clk, logger)
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clk.Advance(150 * time.Millisecond) // simulate work
		w.WriteHeader(http.StatusOK)
	}))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/probe", nil)
	handler.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, buf.String(), "[GET]", "method should appear in log line")
	require.Contains(t, buf.String(), "/probe", "URI should appear in log line")
	require.Contains(t, buf.String(), "150ms", "deterministic duration must appear (150 * time.Millisecond)")
}

func TestLoggingMiddlewareRequiresLogger(t *testing.T) {
	clk := scheduletest.New(time.Time{})
	require.PanicsWithValue(t, "middleware.NewLoggingMiddleware requires Logger", func() {
		middleware.NewLoggingMiddleware(clk, nil)
	})
}

func TestLoggingMiddlewareOmitsQueryAndBodySecrets(t *testing.T) {
	clk := scheduletest.New(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	buf := &bytes.Buffer{}
	logger := log.New(buf, "", 0)
	body := "sdp-body-secret clipboard-body-secret input-body-secret"
	handler := middleware.NewLoggingMiddleware(clk, logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusNoContent)
	}))
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/device/control?token=query-token-secret&sdp=query-sdp-secret", strings.NewReader(body))
	handler.ServeHTTP(recorder, request)

	require.Equal(t, http.StatusNoContent, recorder.Code)
	require.Contains(t, buf.String(), "/device/control")
	for _, secret := range []string{"query-token-secret", "query-sdp-secret", "sdp-body-secret", "clipboard-body-secret", "input-body-secret"} {
		require.NotContains(t, buf.String(), secret)
	}
}
