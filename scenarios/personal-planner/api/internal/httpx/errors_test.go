package httpx_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"personal-planner/internal/httpx"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	errorsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/shared"
)

// TestWriteError exercises the canonical non-2xx writer end-to-end:
// status code, content-type, and the proto-typed body decoded back via
// protojson. Handlers rely on this round-trip — if the writer drifts
// from the proto-side schema, every error path silently lies on the
// wire.
func TestWriteError(t *testing.T) {
	cases := []struct {
		name        string
		status      int
		code        string
		message     string
		wantStatus  int
		wantCode    string
		wantMessage string
	}{
		{
			name:        "invalid_request",
			status:      http.StatusBadRequest,
			code:        httpx.CodeInvalidRequest,
			message:     "title required",
			wantStatus:  http.StatusBadRequest,
			wantCode:    "invalid_request",
			wantMessage: "title required",
		},
		{
			name:        "not_found",
			status:      http.StatusNotFound,
			code:        httpx.CodeNotFound,
			message:     "note 7 not found",
			wantStatus:  http.StatusNotFound,
			wantCode:    "not_found",
			wantMessage: "note 7 not found",
		},
		{
			name:        "invalid UTF-8 in user-facing message",
			status:      http.StatusBadRequest,
			code:        httpx.CodeInvalidRequest,
			message:     "invalid label \xff",
			wantStatus:  http.StatusBadRequest,
			wantCode:    "invalid_request",
			wantMessage: "invalid label \uFFFD",
		},
		{
			name:        "unauthenticated",
			status:      http.StatusUnauthorized,
			code:        httpx.CodeUnauthenticated,
			message:     "verified calendar event owner required",
			wantStatus:  http.StatusUnauthorized,
			wantCode:    "unauthenticated",
			wantMessage: "verified calendar event owner required",
		},
		{
			name:        "internal",
			status:      http.StatusInternalServerError,
			code:        httpx.CodeInternal,
			message:     "transient store failure",
			wantStatus:  http.StatusInternalServerError,
			wantCode:    "internal",
			wantMessage: "transient store failure",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			httpx.WriteError(rec, tc.status, tc.code, tc.message)

			require.Equal(t, tc.wantStatus, rec.Code)
			require.Equal(t, "application/json", rec.Header().Get("Content-Type"))

			var got errorsv1.ErrorEnvelope
			err := protojson.Unmarshal(rec.Body.Bytes(), &got)
			require.NoError(t, err, "envelope must round-trip through protojson")
			require.Equal(t, tc.wantCode, got.Code)
			require.Equal(t, tc.wantMessage, got.Message)
		})
	}
}
