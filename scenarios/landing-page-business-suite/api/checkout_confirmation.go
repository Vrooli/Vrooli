package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"landing-page-business-suite-api/internal/logx"
)

// A person is waiting for these answers, so Stripe gets a short time to reply;
// the quiet check finishes the work later.
const buyerConfirmationTimeout = 5 * time.Second

// confirmWaitingCheckouts is best effort: what the caller is told comes from
// our records, which stay true when Stripe does not answer.
func confirmWaitingCheckouts(ctx context.Context, confirm func(context.Context) error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), buyerConfirmationTimeout)
	defer cancel()
	if err := confirm(ctx); err != nil {
		logx.Info("checkout_confirmation_failed", map[string]interface{}{"level": "warn", "error": err.Error()})
	}
}

// confirmCheckoutReturn serves the page a buyer lands on after paying. It says
// nothing about the checkout: it only makes us look.
func (s *Server) confirmCheckoutReturn(w http.ResponseWriter, r *http.Request) {
	var request struct {
		SessionID string `json:"session_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&request); err != nil || !strings.HasPrefix(request.SessionID, "cs_") {
		writeJSONError(w, http.StatusBadRequest, "A checkout session ID is required.", ApiErrorTypeValidation)
		return
	}
	confirmWaitingCheckouts(r.Context(), func(ctx context.Context) error {
		return s.stripeService.ConfirmCheckout(ctx, request.SessionID)
	})
	w.WriteHeader(http.StatusNoContent)
}

// startCheckoutConfirmation looks once a minute for checkouts whose outcome we
// never heard, then checks for missing fees on paid website orders.
func (s *Server) startCheckoutConfirmation() func() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			if err := s.stripeService.ConfirmDueCheckouts(ctx); err != nil && ctx.Err() == nil {
				logx.Error("checkout_confirmation_failed", map[string]interface{}{"error": err.Error()})
			}
			feeCtx, stop := context.WithTimeout(ctx, 15*time.Second)
			err := s.stripeService.ReconcileCheckoutFees(feeCtx)
			stop()
			if err != nil && ctx.Err() == nil {
				logx.Info("checkout_fees_unavailable", map[string]any{"level": "warn", "message": "Some website payments still lack verified fees."})
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
