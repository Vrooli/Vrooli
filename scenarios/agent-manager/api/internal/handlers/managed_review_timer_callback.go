package handlers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"agent-manager/internal/domain"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/principalrole"
	"github.com/vrooli/cli-core/cliutil"
)

const (
	managedReviewTimerCallbackPath   = "/api/v1/research/managed-review/timer-callback"
	managedReviewTimerSettlementPath = "/api/v1/research/managed-review/timer-callback/settlement"
	managedReviewTimerCallbackScope  = "agent-manager:managed-review.callback"
)

// ManagedReviewTimerCallbackRole is exclusive to Web Console's provider-owner
// callback. It is not the general run-create or browser-pane service identity.
var ManagedReviewTimerCallbackRole = principalrole.NewRole("scenario-authenticator:agent-manager", managedReviewTimerCallbackScope,
	"agent-manager", "-managed-review-timer-callback", "Web Console managed review timer callback")

type ManagedReviewTimerIntentRegistrar interface {
	RegisterManagedReviewTimerIntent(context.Context, string, string, string, string, string) (*domain.ManagedReviewTimerIntent, bool, error)
	ArmManagedReviewTimerCall(context.Context, string, string, string, string, string, string) (*domain.ManagedReviewTimerActionOutcome, error)
	ConsumeManagedReviewTimerIntent(context.Context, string, domain.ManagedReviewTurnSettlement) (*domain.ManagedReviewTimerIntent, bool, error)
}

type managedReviewTimerCallbackRequest struct {
	WebConsoleSessionID string `json:"web_console_session_id"`
	OwnerGeneration     string `json:"owner_generation"`
	ThreadID            string `json:"thread_id"`
	TurnID              string `json:"turn_id"`
	CallID              string `json:"call_id"`
	GoalObjective       string `json:"goal_objective"`
}

type managedReviewTimerSettlementRequest struct {
	IntentKey  string                             `json:"intent_key"`
	Settlement domain.ManagedReviewTurnSettlement `json:"settlement"`
}

// RegisterManagedReviewTimerCallback installs the peer-only active-call action.
// It returns park-confirmed only after the exact durable await handle exists.
func RegisterManagedReviewTimerCallback(router *mux.Router, registrar ManagedReviewTimerIntentRegistrar) {
	router.HandleFunc(managedReviewTimerCallbackPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !isManagedReviewTimerCallbackPrincipal(r.Context()) || len(r.Header.Values(cliutil.HeaderAgentIdentityToken)) != 0 {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "managed_review_callback_caller_refused"})
			return
		}
		if _, err := authn.RequireCapability(r.Context(), managedReviewTimerCallbackScope); err != nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "managed_review_callback_capability_required"})
			return
		}
		if registrar == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "managed_review_callback_unavailable"})
			return
		}
		var request managedReviewTimerCallbackRequest
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF ||
			request.WebConsoleSessionID == "" || request.OwnerGeneration == "" || request.ThreadID == "" || request.TurnID == "" || request.CallID == "" || request.GoalObjective == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "managed_review_callback_requires_exact_coordinates"})
			return
		}
		outcome, err := registrar.ArmManagedReviewTimerCall(r.Context(), request.WebConsoleSessionID, request.OwnerGeneration, request.ThreadID, request.TurnID, request.CallID, request.GoalObjective)
		valid := outcome != nil && (outcome.State == "no_pending" || outcome.State == "unknown" || outcome.State == "failure") && outcome.ParkReceipt == nil
		if outcome != nil && outcome.State == "park_confirmed" {
			valid = outcome.IntentKey != "" && outcome.ParkReceipt != nil && outcome.ParkReceipt.Producer == "review-timer" && outcome.ParkReceipt.Key != "" &&
				!outcome.ParkReceipt.Deadline.IsZero() && !outcome.ParkReceipt.RegisteredAt.IsZero()
		}
		if err != nil || !valid {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "managed_review_callback_refused"})
			return
		}
		writeJSON(w, http.StatusOK, outcome)
	}).Methods(http.MethodPost)
	router.HandleFunc(managedReviewTimerSettlementPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !isManagedReviewTimerCallbackPrincipal(r.Context()) || len(r.Header.Values(cliutil.HeaderAgentIdentityToken)) != 0 {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "managed_review_callback_caller_refused"})
			return
		}
		if _, err := authn.RequireCapability(r.Context(), managedReviewTimerCallbackScope); err != nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "managed_review_callback_capability_required"})
			return
		}
		if registrar == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "managed_review_callback_unavailable"})
			return
		}
		var request managedReviewTimerSettlementRequest
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF || request.IntentKey == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "managed_review_settlement_requires_exact_receipt"})
			return
		}
		intent, consumed, err := registrar.ConsumeManagedReviewTimerIntent(r.Context(), request.IntentKey, request.Settlement)
		if err != nil || intent == nil || intent.Settlement == nil || (intent.State != domain.ManagedReviewTimerIntentSettled && intent.State != domain.ManagedReviewTimerIntentScheduleRetained && intent.State != domain.ManagedReviewTimerIntentParkConfirmed) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "managed_review_settlement_refused"})
			return
		}
		parkConfirmed := intent.ParkReceipt != nil && intent.State == domain.ManagedReviewTimerIntentParkConfirmed
		// Keep the response within the existing strict caller's receipt schema.
		// Its optional state distinguishes timer outcomes while status/settlement
		// continue to acknowledge only the exact native turn settlement.
		state := intent.TimerState
		if parkConfirmed {
			state = domain.ManagedReviewTimerIntentParkConfirmed
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"status": "settled", "state": state, "intent_key": intent.Key, "consumed": consumed, "settlement": intent.Settlement})
	}).Methods(http.MethodPost)
}

func isManagedReviewTimerCallbackPrincipal(ctx context.Context) bool {
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok || !principal.IsVerified() || principal.Kind != identity.ActorService {
		return false
	}
	source, err := ManagedReviewTimerCallbackRole.Source(principal)
	return err == nil && source == "web-console"
}
