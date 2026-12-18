package clients

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"audio-tools/internal/byok/envelope"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/lpbsbatch"
)

func TestHostedBatchPendingReplaysExactSubmit(t *testing.T) {
	for _, path := range []string{sttBatchPath, ttsPresetBatchPath} {
		t.Run(path, func(t *testing.T) {
			var requests atomic.Int32
			door := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, http.MethodPost, r.Method)
				assert.Equal(t, path, r.URL.Path)
				assert.Equal(t, "Bearer fixture", r.Header.Get("Authorization"))
				assert.Equal(t, "fixture-operation", r.Header.Get("Idempotency-Key"))
				raw, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				assert.Equal(t, `{"text":"Café prêt"}`, string(raw))
				if requests.Add(1) <= 2 {
					w.Header().Set(lpbsbatch.StateHeader, lpbsbatch.StatePending)
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				_, _ = io.WriteString(w, `{"receipt_id":"prepared"}`)
			}))
			defer door.Close()
			client := UnavailableClient{BaseURL: door.URL, Doer: door.Client()}
			var result struct {
				ReceiptID string `json:"receipt_id"`
			}
			err := client.batchCall(t.Context(), path, "fixture", "fixture-operation", map[string]string{"text": "Café prêt"}, &result, nil)
			require.NoError(t, err)
			require.Equal(t, "prepared", result.ReceiptID)
			require.EqualValues(t, 3, requests.Load())
		})
	}
}

func TestHostedBatchPendingUsesHeadersWithoutReadingErrorBody(t *testing.T) {
	body := &pendingResponseBody{}
	client := UnavailableClient{BaseURL: "http://fixture.invalid", Doer: batchTestDoer(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusServiceUnavailable,
			Header: http.Header{lpbsbatch.StateHeader: []string{lpbsbatch.StatePending}}, Body: body}, nil
	})}
	err := client.batchAttempt(t.Context(), http.MethodPost, sttBatchPath, "fixture", "fixture-operation", nil, nil, nil, true)
	require.ErrorIs(t, err, envelope.ErrHostedBatchPending)
	require.False(t, body.read)
	require.True(t, body.closed)
}

type pendingResponseBody struct{ read, closed bool }

func (b *pendingResponseBody) Read([]byte) (int, error) {
	b.read = true
	return 0, io.EOF
}

func (b *pendingResponseBody) Close() error {
	b.closed = true
	return nil
}

func TestHostedBatchRetriesOnlyTypedSubmitPending(t *testing.T) {
	for _, tc := range []struct {
		name, method, path, state string
		status                    int
	}{
		{"untyped unavailable", http.MethodPost, sttBatchPath, "", 503},
		{"unexpected state", http.MethodPost, sttBatchPath, "other", 503},
		{"supplier failure", http.MethodPost, sttBatchPath, lpbsbatch.StatePending, 502},
		{"acknowledgement", http.MethodPost, ttsPresetBatchPath + "/ack", lpbsbatch.StatePending, 503},
		{"cancel", http.MethodDelete, sttBatchPath, lpbsbatch.StatePending, 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			door := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				w.Header().Set(lpbsbatch.StateHeader, tc.state)
				w.WriteHeader(tc.status)
			}))
			defer door.Close()
			client := UnavailableClient{BaseURL: door.URL, Doer: door.Client()}
			err := client.batchRequest(t.Context(), tc.method, tc.path, "fixture", "fixture-operation", nil, nil, nil)
			require.Error(t, err)
			require.NotErrorIs(t, err, envelope.ErrHostedBatchPending)
			require.EqualValues(t, 1, requests.Load())
		})
	}
}

func TestHostedBatchPendingEndsWithBoundedAttempts(t *testing.T) {
	var requests atomic.Int32
	door := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set(lpbsbatch.StateHeader, lpbsbatch.StatePending)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer door.Close()
	client := UnavailableClient{BaseURL: door.URL, Doer: door.Client()}
	err := client.batchCall(t.Context(), sttBatchPath, "fixture", "fixture-operation", nil, nil, nil)
	require.ErrorIs(t, err, envelope.ErrHostedBatchPending)
	require.EqualValues(t, 1+batchPendingRetries, requests.Load())
}

func TestHostedBatchPendingHonorsCallerCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	client := UnavailableClient{BaseURL: "http://fixture.invalid", Doer: batchTestDoer(func(r *http.Request) (*http.Response, error) {
		calls++
		cancel()
		return &http.Response{StatusCode: http.StatusServiceUnavailable,
			Header: http.Header{lpbsbatch.StateHeader: []string{lpbsbatch.StatePending}}, Body: http.NoBody}, nil
	})}
	err := client.batchCall(ctx, sttBatchPath, "fixture", "fixture-operation", nil, nil, nil)
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 1, calls)
}

type batchTestDoer func(*http.Request) (*http.Response, error)

func (d batchTestDoer) Do(r *http.Request) (*http.Response, error) { return d(r) }
