package ai

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"image-tools/internal/access"
	internalai "image-tools/internal/ai"
	"image-tools/internal/httpx"
)

func TestAdmissionRemediesSurviveBothTransports(t *testing.T) {
	for _, tc := range []struct {
		cause  error
		status int
		rpc    connect.Code
		code   string
	}{
		{internalai.ErrModelNotInstalled, 409, connect.CodeFailedPrecondition, httpx.CodeModelMissing},
		{internalai.ErrSpendCap, 402, connect.CodeFailedPrecondition, httpx.CodeSpendLimit},
		{internalai.ErrSpendUnavailable, 503, connect.CodeUnavailable, httpx.CodeUnavailable},
	} {
		err := planAdmissionError(tc.cause)
		rest := httptest.NewRecorder()
		writeAdmissionError(rest, err)
		rpc := admissionRPCError(err)
		if rest.Code != tc.status || !strings.Contains(rest.Body.String(), tc.code) || rpc.Code() != tc.rpc || rpc.Meta().Get("Image-Tools-Error") != tc.code || !errors.Is(err, tc.cause) {
			t.Errorf("lost remedy for %v: %d %s %v", tc.cause, rest.Code, rest.Body.String(), rpc)
		}
	}
}

func TestSpendingIsPrivateAndUnavailableIsNeverZero(t *testing.T) {
	h := &Deps{Engine: &internalai.Engine{}}
	for _, tc := range []struct {
		ctx    context.Context
		status int
	}{
		{access.WithGuest(t.Context()), 403},
		{access.WithCaller(t.Context(), access.Actor{Kind: "agent"}), 403},
		{t.Context(), 503},
	} {
		r := httptest.NewRequestWithContext(tc.ctx, http.MethodGet, spendingEndpoint().Path, nil)
		w := httptest.NewRecorder()
		h.spending(w, r)
		if w.Code != tc.status || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") || strings.Contains(w.Body.String(), "recorded_usd") {
			t.Fatalf("unexpected spending response %d %v %s", w.Code, w.Header(), w.Body.String())
		}
	}
}
