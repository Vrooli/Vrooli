package httpjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http/httptest"
	"testing"
)

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("client disconnected")
}

func TestEncodeWritesJSON(t *testing.T) {
	var response bytes.Buffer
	Encode(&response, map[string]string{"status": "ready"})
	if got, want := response.String(), "{\"status\":\"ready\"}\n"; got != want {
		t.Fatalf("Encode() = %q, want %q", got, want)
	}
}

func TestErrorWritesJSONEnvelopeAndStatus(t *testing.T) {
	response := httptest.NewRecorder()
	Error(response, 422, "invalid source")
	var body map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || response.Code != 422 || response.Header().Get("Content-Type") != "application/json" || body["error"] != "invalid source" {
		t.Fatalf("unexpected JSON error response: status=%d headers=%v body=%s err=%v", response.Code, response.Header(), response.Body.String(), err)
	}
}

func TestEncodeLogsWriteFailure(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	Encode(failingWriter{}, map[string]string{"status": "ready"})
	if !bytes.Contains(logs.Bytes(), []byte("failed to write JSON response")) {
		t.Fatalf("expected failed response write to be logged, got %q", logs.String())
	}
}
