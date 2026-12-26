package middleware_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/middleware"
)

func TestPrivacySafeRequestLoggerRedactsSessionPathAndOmitsQueryAndBody(t *testing.T) {
	buf := &bytes.Buffer{}
	logger := logrus.New()
	logger.SetOutput(buf)
	logger.SetFormatter(&logrus.TextFormatter{DisableTimestamp: true, DisableColors: true})
	secrets := []string{"session-owner-42", "receipt-query-secret", "cookie-query-secret", "receipt-body-secret", "cookie-body-secret", "sdp-body-secret", "clipboard-body-secret", "typed-input-secret"}
	body := strings.Join(secrets[3:], "|")
	handler := middleware.NewPrivacySafeRequestLogger(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusNoContent)
	}))
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/browser/recordings/live/session/"+secrets[0]+"/close?receipt="+secrets[1]+"&cookie="+secrets[2], strings.NewReader(body))
	handler.ServeHTTP(recorder, request)

	logged := buf.String()
	require.Equal(t, http.StatusNoContent, recorder.Code)
	require.Contains(t, logged, "/api/v1/browser/recordings/live/session/:session/close")
	require.Contains(t, logged, "HTTP request")
	for _, secret := range secrets {
		require.NotContains(t, logged, secret)
	}
}

func TestPrivacySafeRequestLoggerRedactsRecordingWebSocketSession(t *testing.T) {
	buf := &bytes.Buffer{}
	logger := logrus.New()
	logger.SetOutput(buf)
	logger.SetFormatter(&logrus.TextFormatter{DisableTimestamp: true, DisableColors: true})
	handler := middleware.NewPrivacySafeRequestLogger(logger)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/ws/sessions/stream-owner-secret", nil))
	require.Contains(t, buf.String(), "/ws/sessions/:session")
	require.NotContains(t, buf.String(), "stream-owner-secret")
}

func TestPrivacySafeRequestLoggerRedactsAgentBrowserOwnerSessionPath(t *testing.T) {
	buf := &bytes.Buffer{}
	logger := logrus.New()
	logger.SetOutput(buf)
	logger.SetFormatter(&logrus.TextFormatter{DisableTimestamp: true, DisableColors: true})
	handler := middleware.NewPrivacySafeRequestLogger(logger)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/v1/browser/sessions/owner-session-secret/stream-cookie", nil))
	require.Contains(t, buf.String(), "/api/v1/browser/sessions/:session/stream-cookie")
	require.NotContains(t, buf.String(), "owner-session-secret")
}

func TestPrivacySafeRequestLoggerRedactsLegacyRecordingLivePath(t *testing.T) {
	buf := &bytes.Buffer{}
	logger := logrus.New()
	logger.SetOutput(buf)
	logger.SetFormatter(&logrus.TextFormatter{DisableTimestamp: true, DisableColors: true})
	handler := middleware.NewPrivacySafeRequestLogger(logger)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/v1/recordings/live/session/owner-secret/close?receipt=secret", nil))
	require.Contains(t, buf.String(), "/api/v1/recordings/live/session/:session/close")
	require.NotContains(t, buf.String(), "owner-secret")
	require.NotContains(t, buf.String(), "secret")
}
