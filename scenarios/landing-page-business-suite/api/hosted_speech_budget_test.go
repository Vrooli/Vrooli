package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
)

func TestHostedSpeechPostOutlivesOrdinaryWriteDeadlineWithinDeliveryWindow(t *testing.T) {
	const (
		ordinaryTimeout = 75 * time.Millisecond
		supplierLatency = 180 * time.Millisecond
		deliveryWindow  = time.Second
	)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("wait-for-deadline") {
			<-r.Context().Done()
			http.Error(w, r.Context().Err().Error(), http.StatusGatewayTimeout)
			return
		}
		timer := time.NewTimer(supplierLatency)
		defer timer.Stop()
		select {
		case <-r.Context().Done():
			http.Error(w, r.Context().Err().Error(), http.StatusGatewayTimeout)
		case <-timer.C:
			_, _ = io.WriteString(w, `{"receipt_id":"controlled-delivery"}`)
		}
	})
	app := &Server{router: mux.NewRouter()}
	require.NoError(t, mountHostedSpeechBatchOperation(app.router, hostedSTTBatchPath, handler, deliveryWindow))
	app.router.Handle("/ordinary", handler).Methods(http.MethodPost)
	server := httptest.NewUnstartedServer(app.Router())
	server.Config.WriteTimeout = ordinaryTimeout
	server.Start()
	t.Cleanup(server.Close)
	client := server.Client()
	client.Timeout = 3 * time.Second
	request := func(method, path string) (*http.Response, error) {
		t.Helper()
		req, err := http.NewRequest(method, server.URL+path, nil)
		require.NoError(t, err)
		return client.Do(req)
	}

	response, err := request(http.MethodPost, hostedSTTBatchPath)
	require.NoError(t, err, "hosted speech response must survive beyond the ordinary write timeout")
	body, err := io.ReadAll(response.Body)
	require.NoError(t, response.Body.Close())
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.JSONEq(t, `{"receipt_id":"controlled-delivery"}`, string(body))

	for _, endpoint := range []struct{ method, path string }{
		{http.MethodDelete, hostedSTTBatchPath},
		{http.MethodPost, hostedSTTBatchPath + "/ack"},
		{http.MethodPost, "/ordinary"},
	} {
		response, err := request(endpoint.method, endpoint.path)
		if response != nil {
			_ = response.Body.Close()
		}
		require.Error(t, err, "%s %s must retain the ordinary write timeout", endpoint.method, endpoint.path)
	}

	start := time.Now()
	response, err = request(http.MethodPost, hostedSTTBatchPath+"?wait-for-deadline")
	require.NoError(t, err, "the operation deadline must arrive before the client disconnects")
	body, err = io.ReadAll(response.Body)
	require.NoError(t, response.Body.Close())
	require.NoError(t, err)
	require.Equal(t, http.StatusGatewayTimeout, response.StatusCode)
	require.Equal(t, "context deadline exceeded", strings.TrimSpace(string(body)))
	require.GreaterOrEqual(t, time.Since(start), deliveryWindow)
}

type hostedSpeechDeadlineRecorder struct {
	*httptest.ResponseRecorder
}

// Recorder-based policy and authorization tests have no socket deadlines.
// Deadline behavior is exercised separately through a real HTTP server.
func (hostedSpeechDeadlineRecorder) SetWriteDeadline(time.Time) error { return nil }
