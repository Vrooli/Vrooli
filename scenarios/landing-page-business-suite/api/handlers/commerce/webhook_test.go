package billing

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"landing-page-business-suite-api/internal/commerce"
)

func TestWebhookRejectsOversizedBodyBeforeService(t *testing.T) {
	called := false
	status := 0
	deps := WebhookDependencies{
		Handle: func(context.Context, []byte, string) error { called = true; return nil },
		WriteError: func(_ http.ResponseWriter, got int, _, _ string) {
			status = got
		},
		WriteJSON: func(http.ResponseWriter, any) {},
		Log:       func(string, map[string]any) {},
	}
	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(make([]byte, maxWebhookBodyBytes+1)))
	req.Header.Set("Stripe-Signature", "sig")
	Webhook(deps).ServeHTTP(httptest.NewRecorder(), req)
	if status != http.StatusRequestEntityTooLarge || called {
		t.Fatalf("status=%d called=%t", status, called)
	}
}

func TestWebhookMapsProcessorFailureWithoutLeakingDetails(t *testing.T) {
	status, message := 0, ""
	deps := WebhookDependencies{
		Handle: func(context.Context, []byte, string) error { return errors.New("provider secret") },
		WriteError: func(_ http.ResponseWriter, got int, gotMessage, _ string) {
			status, message = got, gotMessage
		},
		WriteJSON: func(http.ResponseWriter, any) {},
		Log:       func(string, map[string]any) {},
	}
	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewBufferString("{}"))
	req.Header.Set("Stripe-Signature", "sig")
	Webhook(deps).ServeHTTP(httptest.NewRecorder(), req)
	if status != http.StatusBadRequest || message != "Webhook processing failed" {
		t.Fatalf("status=%d message=%q", status, message)
	}
}

func TestWebhookPassesRequestContextToProcessor(t *testing.T) {
	type contextKey struct{}
	want := "selected-db-pool"
	var got context.Context
	deps := WebhookDependencies{
		Handle:     func(ctx context.Context, _ []byte, _ string) error { got = ctx; return nil },
		WriteError: func(http.ResponseWriter, int, string, string) { t.Fatal("unexpected webhook error") },
		WriteJSON:  func(http.ResponseWriter, any) {},
		Log:        func(string, map[string]any) {},
	}
	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewBufferString("{}"))
	req = req.WithContext(context.WithValue(req.Context(), contextKey{}, want))
	req.Header.Set("Stripe-Signature", "sig")
	Webhook(deps).ServeHTTP(httptest.NewRecorder(), req)
	if got == nil || got.Value(contextKey{}) != want {
		t.Fatalf("processor context value = %v, want %q", got, want)
	}
}

func TestWebhookPassesRawSignedPayloadUnchangedToProcessor(t *testing.T) {
	wantBody := []byte("{ \"id\" : \"evt_product_updated\", \"type\" : \"product.updated\" }\n")
	wantSignature := "t=1700000000,v1=exact-provider-signature"
	var gotBody []byte
	gotSignature := ""
	deps := WebhookDependencies{
		Handle: func(_ context.Context, body []byte, signature string) error {
			gotBody = append([]byte(nil), body...)
			gotSignature = signature
			return nil
		},
		WriteError: func(http.ResponseWriter, int, string, string) { t.Fatal("unexpected webhook error") },
		WriteJSON:  func(http.ResponseWriter, any) {},
		Log:        func(string, map[string]any) {},
	}
	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(wantBody))
	req.Header.Set("Stripe-Signature", wantSignature)
	Webhook(deps).ServeHTTP(httptest.NewRecorder(), req)
	if !bytes.Equal(gotBody, wantBody) || gotSignature != wantSignature {
		t.Fatalf("processor got body %q and signature %q; want exact body %q and signature %q", gotBody, gotSignature, wantBody, wantSignature)
	}
}

func TestWebhookRetriesInFlightReceipt(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString("{}"))
	req.Header.Set("Stripe-Signature", "fixture")
	w := httptest.NewRecorder()
	Webhook(WebhookDependencies{
		Handle:     func(context.Context, []byte, string) error { return commerce.ErrStripeWebhookReceiptBusy },
		WriteError: func(w http.ResponseWriter, status int, _, _ string) { w.WriteHeader(status) },
		WriteJSON:  func(http.ResponseWriter, any) { t.Fatal("acknowledged an uncommitted event") },
	})(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d", w.Code)
	}
}
