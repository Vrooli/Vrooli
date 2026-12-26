package billing

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"landing-page-business-suite-api/internal/commerce"
	"landing-page-business-suite-api/internal/intelligence"
)

// UsageDependencies are API composition concerns used by the usage transport.
// Metering policy remains owned by internal/commerce.
type UsageDependencies struct {
	UserEmail              func(context.Context) string
	UserID                 func(context.Context) string
	SubscriptionTier       func(context.Context, string) (string, error)
	ResolveBusinessAccount func(context.Context, string, string, string) (string, error)
	WriteError             func(http.ResponseWriter, int, string, string)
	LogError               func(string, map[string]any)
}

// GetBusinessAccountUsageSummary resolves membership and subscription from the
// authenticated account context before returning the account's own metering
// view. A caller-supplied tier is never treated as authority.
func GetBusinessAccountUsageSummary(svc *commerce.UsageService, accountSvc *commerce.Service, deps UsageDependencies) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userIdentity := deps.UserEmail(r.Context())
		userID := deps.UserID(r.Context())
		if userIdentity == "" || userID == "" {
			deps.WriteError(w, http.StatusUnauthorized, "Authentication required", "unauthorized")
			return
		}
		requestedID := strings.TrimSpace(r.URL.Query().Get("business_account_id"))
		if requestedID == "" || deps.ResolveBusinessAccount == nil || accountSvc == nil {
			deps.WriteError(w, http.StatusBadRequest, "business_account_id is required", "validation")
			return
		}
		accountID, err := deps.ResolveBusinessAccount(r.Context(), userID, userIdentity, requestedID)
		if err != nil {
			deps.WriteError(w, http.StatusForbidden, "Business account access is not available", "forbidden")
			return
		}
		subscription, err := accountSvc.GetSubscriptionForBusinessAccountContext(r.Context(), userIdentity, accountID)
		if err != nil {
			deps.LogError("get_business_account_subscription_failed", map[string]any{"error": err.Error(), "business_account_id": accountID})
			deps.WriteError(w, http.StatusInternalServerError, "Failed to get business account subscription", "server_error")
			return
		}
		tier := "free"
		if subscription != nil && subscription.PlanTier != nil && strings.TrimSpace(*subscription.PlanTier) != "" {
			tier = strings.TrimSpace(*subscription.PlanTier)
		}
		summary, err := svc.GetBusinessAccountUsageSummary(r.Context(), accountID, tier)
		if err != nil {
			deps.LogError("get_business_account_usage_summary_failed", map[string]any{"error": err.Error(), "business_account_id": accountID})
			deps.WriteError(w, http.StatusInternalServerError, "Failed to get business account usage summary", "server_error")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(summary); err != nil {
			deps.LogError("encode_response_failed", map[string]any{"error": err.Error()})
		}
	}
}

// GetBusinessAccountBrowserSessionReceipt exposes the same finalized LPBS
// receipt to any browser adapter after the BAS session proof is reconciled.
// Account membership is resolved from the authenticated principal; a caller
// cannot use a reservation ID to discover another account's usage.
func GetBusinessAccountBrowserSessionReceipt(svc *commerce.UsageService, deps UsageDependencies) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userIdentity := deps.UserEmail(r.Context())
		userID := deps.UserID(r.Context())
		if userIdentity == "" || userID == "" {
			deps.WriteError(w, http.StatusUnauthorized, "Authentication required", "unauthorized")
			return
		}
		requestedAccount := strings.TrimSpace(r.URL.Query().Get("business_account_id"))
		reservationID := strings.TrimSpace(mux.Vars(r)["reservationID"])
		if requestedAccount == "" || reservationID == "" || deps.ResolveBusinessAccount == nil || svc == nil {
			deps.WriteError(w, http.StatusBadRequest, "business_account_id and reservation_id are required", "validation")
			return
		}
		accountID, err := deps.ResolveBusinessAccount(r.Context(), userID, userIdentity, requestedAccount)
		if err != nil {
			deps.WriteError(w, http.StatusForbidden, "Business account access is not available", "forbidden")
			return
		}
		receipt, found, err := svc.GetBusinessAccountBrowserSessionReceipt(r.Context(), accountID, reservationID)
		if err != nil {
			deps.LogError("get_browser_session_receipt_failed", map[string]any{"error": err.Error(), "business_account_id": accountID})
			deps.WriteError(w, http.StatusInternalServerError, "Failed to get browser session receipt", "server_error")
			return
		}
		if !found {
			deps.WriteError(w, http.StatusNotFound, "Browser session receipt is not available for this account", "not_found")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(receipt); err != nil && deps.LogError != nil {
			deps.LogError("encode_browser_session_receipt_failed", map[string]any{"error": err.Error()})
		}
	}
}

type agentManagerBrowserSessionCloseRequest struct {
	RunID          string `json:"run_id"`
	SessionID      string `json:"session_id"`
	GrantReceipt   string `json:"grant_receipt"`
	ProofReference string `json:"proof_reference"`
}

// SettleAgentManagerBrowserSession binds settlement to LPBS's existing
// reservation using AM's run/session/grant tuple. Account, actor and
// reservation ownership are resolved from LPBS storage, never from the body.
func SettleAgentManagerBrowserSession(usage *commerce.UsageService, metered *intelligence.MeteredInferenceService, deps UsageDependencies) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if usage == nil || metered == nil {
			deps.WriteError(w, http.StatusServiceUnavailable, "Browser session settlement is unavailable.", "server_error")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		var request agentManagerBrowserSessionCloseRequest
		if err := decoder.Decode(&request); err != nil || decoder.Decode(new(any)) != io.EOF {
			deps.WriteError(w, http.StatusBadRequest, "Invalid browser session close request.", "validation")
			return
		}
		request.RunID = strings.TrimSpace(request.RunID)
		request.SessionID = strings.TrimSpace(request.SessionID)
		request.GrantReceipt = strings.TrimSpace(request.GrantReceipt)
		request.ProofReference = strings.TrimSpace(request.ProofReference)
		if request.RunID == "" || request.SessionID == "" || request.GrantReceipt == "" || request.ProofReference == "" || len(request.GrantReceipt) > 512 || len(request.ProofReference) > 256 {
			deps.WriteError(w, http.StatusBadRequest, "run_id, session_id, grant_receipt and proof_reference are required.", "validation")
			return
		}
		grantDigest := sha256.Sum256([]byte(request.GrantReceipt))
		grantFingerprint := hex.EncodeToString(grantDigest[:])
		reservationID, accountID, actor, status, evidenceFingerprint, found, err := usage.ResolveBrowserSessionSettlementBinding(r.Context(), request.RunID, request.SessionID, grantFingerprint)
		if err != nil {
			deps.WriteError(w, http.StatusInternalServerError, "Failed to resolve browser session reservation.", "server_error")
			return
		}
		if !found {
			deps.WriteError(w, http.StatusNotFound, "Browser session reservation is not available.", "not_found")
			return
		}
		if status == "pending" {
			binding := intelligence.BrowserSessionBinding{ReservationID: reservationID, RunID: request.RunID, SessionID: request.SessionID, GrantReceipt: request.GrantReceipt}
			proof := intelligence.BrowserEvidenceProof{RunID: request.RunID, GrantReceipt: request.GrantReceipt, Reference: request.ProofReference}
			if err := metered.ReconcileClosedBrowserSessionFromAgentManager(r.Context(), actor, accountID, binding, proof); err != nil {
				deps.WriteError(w, http.StatusConflict, "Browser session proof could not be verified and settled.", "validation")
				return
			}
		} else if status == "settled" {
			proofDigest := sha256.Sum256([]byte(request.ProofReference))
			if evidenceFingerprint != hex.EncodeToString(proofDigest[:]) {
				deps.WriteError(w, http.StatusConflict, "Browser session proof does not match the settled reservation.", "validation")
				return
			}
		} else {
			deps.WriteError(w, http.StatusConflict, "Browser session reservation is not in a settleable state.", "validation")
			return
		}
		receipt, found, err := usage.GetBusinessAccountBrowserSessionReceipt(r.Context(), accountID, reservationID)
		if err != nil {
			deps.WriteError(w, http.StatusInternalServerError, "Failed to read browser session receipt.", "server_error")
			return
		}
		if !found {
			deps.WriteError(w, http.StatusConflict, "Browser session receipt is not finalized.", "validation")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(receipt); err != nil {
			return
		}
	}
}

// Fixed diagnostic fields avoid copying private causes or request identity into logs.
func logDirectUsagePreflightFailure(deps UsageDependencies, authority, reason string) {
	if deps.LogError != nil {
		deps.LogError("report_usage_preflight_failed", map[string]any{
			"phase": "preflight", "authority": authority, "reason": reason,
			"code": "meter_authority_unavailable",
		})
	}
}

func ReportUsage(svc *commerce.UsageService, deps UsageDependencies) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userIdentity := deps.UserEmail(r.Context())
		if userIdentity == "" {
			deps.WriteError(w, http.StatusUnauthorized, "Authentication required", "unauthorized")
			return
		}

		// The endpoint is intentionally batch-shaped. A single object remains
		// accepted as a one-item batch so older clients fail closed on identity
		// while they migrate to the durable outbox protocol.
		var raw json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			deps.WriteError(w, http.StatusBadRequest, "Invalid request body", "validation")
			return
		}

		var requests []commerce.UsageReportRequest
		if len(raw) > 0 && raw[0] == '[' {
			if err := json.Unmarshal(raw, &requests); err != nil {
				deps.WriteError(w, http.StatusBadRequest, "Invalid request body", "validation")
				return
			}
		} else {
			var request commerce.UsageReportRequest
			if err := json.Unmarshal(raw, &request); err != nil {
				deps.WriteError(w, http.StatusBadRequest, "Invalid request body", "validation")
				return
			}
			requests = []commerce.UsageReportRequest{request}
		}
		if len(requests) == 0 {
			deps.WriteError(w, http.StatusBadRequest, "At least one usage item is required", "validation")
			return
		}

		// SubscriptionTier is composed from the authenticated subject's subscription.
		// No body tier, account or app field can grant metering authority.
		if deps.SubscriptionTier == nil {
			logDirectUsagePreflightFailure(deps, "subscription_tier", "missing_callback")
			deps.WriteError(w, http.StatusServiceUnavailable, commerce.ErrDirectUsageAuthorityUnavailable.Error(), "meter_authority_unavailable")
			return
		}
		tier, err := deps.SubscriptionTier(r.Context(), userIdentity)
		if err != nil || strings.TrimSpace(tier) == "" {
			reason := "empty_tier"
			if err != nil {
				reason = "lookup_failed"
			}
			logDirectUsagePreflightFailure(deps, "subscription_tier", reason)
			deps.WriteError(w, http.StatusServiceUnavailable, commerce.ErrDirectUsageAuthorityUnavailable.Error(), "meter_authority_unavailable")
			return
		}
		// Validate the entire batch before the first RecordUsage call. A rejected
		// cost/app/unknown item must never leave an earlier count item written.
		for i := range requests {
			requests[i].UserIdentity = userIdentity
			requests[i].Tier = tier
			if err := svc.ValidateDirectUsage(r.Context(), requests[i]); err != nil {
				if errors.Is(err, commerce.ErrDirectUsageScopeUnavailable) {
					deps.WriteError(w, http.StatusServiceUnavailable, err.Error(), "billing_scope_unavailable")
				} else if errors.Is(err, commerce.ErrDirectUsageAuthorityUnavailable) {
					logDirectUsagePreflightFailure(deps, "tier_limits", "lookup_unavailable")
					deps.WriteError(w, http.StatusServiceUnavailable, commerce.ErrDirectUsageAuthorityUnavailable.Error(), "meter_authority_unavailable")
				} else {
					deps.WriteError(w, http.StatusBadRequest, err.Error(), "validation")
				}
				return
			}
		}
		if err := svc.RecordUsageBatch(r.Context(), requests); err != nil {
			switch {
			case errors.Is(err, commerce.ErrDirectUsageScopeUnavailable):
				deps.WriteError(w, http.StatusServiceUnavailable, err.Error(), "billing_scope_unavailable")
			case errors.Is(err, commerce.ErrDirectUsageAuthorityUnavailable):
				deps.WriteError(w, http.StatusServiceUnavailable, commerce.ErrDirectUsageAuthorityUnavailable.Error(), "meter_authority_unavailable")
			case errors.Is(err, commerce.ErrUsageOperationConflict):
				deps.WriteError(w, http.StatusConflict, commerce.ErrUsageOperationConflict.Error(), "usage_operation_conflict")
			case errors.Is(err, commerce.ErrUsagePersistence):
				deps.LogError("report_usage_failed", map[string]any{"phase": "persistence", "code": "usage_unavailable"})
				deps.WriteError(w, http.StatusServiceUnavailable, commerce.ErrUsagePersistence.Error(), "usage_unavailable")
			default:
				deps.WriteError(w, http.StatusBadRequest, err.Error(), "validation")
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{"success": true, "recorded": len(requests)}); err != nil {
			deps.LogError("encode_response_failed", map[string]any{"error": err.Error()})
		}
	}
}

func GetUsageSummary(svc *commerce.UsageService, accountSvc *commerce.Service, deps UsageDependencies) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userIdentity := deps.UserEmail(r.Context())
		if userIdentity == "" {
			deps.WriteError(w, http.StatusUnauthorized, "Authentication required", "unauthorized")
			return
		}
		tier := r.URL.Query().Get("tier")
		if tier == "" && accountSvc != nil {
			if sub, err := accountSvc.GetSubscriptionContext(r.Context(), userIdentity); err == nil && sub != nil && sub.PlanTier != nil {
				tier = *sub.PlanTier
			}
		}
		summary, err := svc.GetUsageSummary(r.Context(), userIdentity, tier)
		if err != nil {
			deps.LogError("get_usage_summary_failed", map[string]any{"error": err.Error(), "user_identity": userIdentity})
			deps.WriteError(w, http.StatusInternalServerError, "Failed to get usage summary", "server_error")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(summary); err != nil {
			deps.LogError("encode_response_failed", map[string]any{"error": err.Error()})
		}
	}
}

func AdminUsageSummary(svc *commerce.UsageService, deps UsageDependencies) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		billingPeriod := r.URL.Query().Get("period")
		records, err := svc.GetAllUsageForPeriod(r.Context(), billingPeriod)
		if err != nil {
			deps.LogError("admin_usage_summary_failed", map[string]any{"error": err.Error(), "billing_period": billingPeriod})
			deps.WriteError(w, http.StatusInternalServerError, "Failed to get usage summary", "server_error")
			return
		}
		if records == nil {
			records = []commerce.UsageRecord{}
		}
		userTotals, appTotals := make(map[string]int64), make(map[string]int64)
		for _, record := range records {
			userTotals[record.UserIdentity] += record.UsageAmount
			if record.AppBundleKey != nil {
				appTotals[*record.AppBundleKey] += record.UsageAmount
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{"billing_period": billingPeriod, "records": records, "user_totals": userTotals, "app_totals": appTotals, "total_users": len(userTotals), "total_records": len(records)}); err != nil {
			deps.LogError("encode_response_failed", map[string]any{"error": err.Error()})
		}
	}
}

func CheckLimit(svc *commerce.UsageService, deps UsageDependencies) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userIdentity := deps.UserEmail(r.Context())
		if userIdentity == "" {
			deps.WriteError(w, http.StatusUnauthorized, "Authentication required", "unauthorized")
			return
		}
		limitKey := r.URL.Query().Get("limit_key")
		if limitKey == "" {
			deps.WriteError(w, http.StatusBadRequest, "limit_key is required", "validation")
			return
		}
		tier, err := quotaTier(r.Context(), userIdentity, deps)
		if err != nil {
			deps.WriteError(w, http.StatusServiceUnavailable, "Subscription service unavailable", "server_error")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		canProceed, remaining, err := svc.CheckLimit(r.Context(), userIdentity, tier, limitKey, 1)
		if err != nil {
			deps.LogError("check_limit_failed", map[string]any{"error": err.Error(), "user_identity": userIdentity, "limit_key": limitKey})
			deps.WriteError(w, http.StatusInternalServerError, "Failed to check limit", "server_error")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{"can_proceed": canProceed, "remaining": remaining, "limit_key": limitKey}); err != nil {
			deps.LogError("encode_response_failed", map[string]any{"error": err.Error()})
		}
	}
}

type reservationRequest struct {
	ExpectedUserID *string `json:"expected_user_id,omitempty"`
	LimitKey       string  `json:"limit_key"`
	Amount         int64   `json:"amount"`
	WindowSeconds  int64   `json:"window_seconds,omitempty"`
}

// ReserveCredits exposes the authenticated reservation boundary. Tier is
// resolved from LPBS subscription state; clients cannot choose a stronger
// plan by putting one in the request body.
func ReserveCredits(svc *commerce.UsageService, deps UsageDependencies) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userIdentity := deps.UserEmail(r.Context())
		if userIdentity == "" {
			deps.WriteError(w, http.StatusUnauthorized, "Authentication required", "unauthorized")
			return
		}
		var request reservationRequest
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		if err := decoder.Decode(&request); err != nil || decoder.Decode(new(any)) != io.EOF {
			deps.WriteError(w, http.StatusBadRequest, "Invalid request body", "validation")
			return
		}
		// An integration may constrain the payer, never supply its authority.
		if expected := request.ExpectedUserID; expected != nil && (deps.UserID == nil || *expected == "" || deps.UserID(r.Context()) != *expected) {
			deps.WriteError(w, http.StatusForbidden, "Reservation account does not match the authenticated session", "forbidden")
			return
		}
		tier, err := quotaTier(r.Context(), userIdentity, deps)
		if err != nil {
			deps.WriteError(w, http.StatusServiceUnavailable, "Subscription service unavailable", "server_error")
			return
		}
		if request.WindowSeconds < 0 || request.WindowSeconds > int64((24*time.Hour)/time.Second) {
			deps.WriteError(w, http.StatusBadRequest, "reservation window exceeds maximum of 24h0m0s", "reservation")
			return
		}
		if keys := r.Header.Values("Idempotency-Key"); len(keys) > 1 || (len(keys) == 1 && strings.TrimSpace(keys[0]) == "") {
			deps.WriteError(w, http.StatusBadRequest, "Supply one nonempty Idempotency-Key", "validation")
			return
		}
		hold, err := svc.ReserveQuota(r.Context(), commerce.QuotaRequest{
			Actor: userIdentity, Tier: tier, LimitKey: request.LimitKey, Amount: request.Amount,
			Window: time.Duration(request.WindowSeconds) * time.Second, IdempotencyKey: r.Header.Get("Idempotency-Key"),
		})
		if err != nil {
			reservationError(w, deps, err, "reserve_quota_failed")
			return
		}
		writeReservationJSON(w, hold)
	}
}

// RefreshReservation extends only the authenticated subject's active hold.
// No provider lease or additional allowance is created by this operation.
func RefreshReservation(svc *commerce.UsageService, deps UsageDependencies) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor := deps.UserEmail(r.Context())
		if actor == "" {
			deps.WriteError(w, http.StatusUnauthorized, "Authentication required", "unauthorized")
			return
		}
		var request struct {
			ExpectedUserID string    `json:"expected_user_id"`
			LimitKey       string    `json:"limit_key"`
			Amount         int64     `json:"amount"`
			WindowSeconds  int64     `json:"window_seconds"`
			PreviousExpiry time.Time `json:"previous_expiry"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil || decoder.Decode(new(any)) != io.EOF ||
			request.LimitKey != "compute_minutes" || request.Amount < 1 || request.WindowSeconds < 2 ||
			request.WindowSeconds > 86400 || request.PreviousExpiry.IsZero() {
			deps.WriteError(w, http.StatusBadRequest, "Use the previous compute reservation and its expiry", "validation")
			return
		}
		if deps.UserID == nil || request.ExpectedUserID == "" || deps.UserID(r.Context()) != request.ExpectedUserID {
			deps.WriteError(w, http.StatusForbidden, "Reservation account does not match the authenticated session", "forbidden")
			return
		}
		tier, err := quotaTier(r.Context(), actor, deps)
		if err != nil {
			deps.WriteError(w, http.StatusServiceUnavailable, "Subscription service unavailable", "server_error")
			return
		}
		hold, err := svc.RefreshQuota(r.Context(), mux.Vars(r)["reservationID"], request.PreviousExpiry, commerce.QuotaRequest{
			Actor: actor, Tier: tier, LimitKey: request.LimitKey, Amount: request.Amount, Window: time.Duration(request.WindowSeconds) * time.Second,
		})
		if err != nil {
			reservationError(w, deps, err, "refresh_reservation_failed")
			return
		}
		writeReservationJSON(w, hold)
	}
}

func FinalizeReservation(svc *commerce.UsageService, deps UsageDependencies) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userIdentity := deps.UserEmail(r.Context())
		if userIdentity == "" {
			deps.WriteError(w, http.StatusUnauthorized, "Authentication required", "unauthorized")
			return
		}
		var request struct {
			ActualAmount *int64 `json:"actual_amount"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		if err := decoder.Decode(&request); err != nil || decoder.Decode(new(any)) != io.EOF {
			deps.WriteError(w, http.StatusBadRequest, "Invalid request body", "validation")
			return
		}
		if request.ActualAmount == nil {
			deps.WriteError(w, http.StatusBadRequest, "actual_amount is required", "validation")
			return
		}
		reservationID := mux.Vars(r)["reservationID"]
		tier, err := quotaTier(r.Context(), userIdentity, deps)
		if err != nil {
			deps.WriteError(w, http.StatusServiceUnavailable, "Subscription service unavailable", "server_error")
			return
		}
		if err := svc.FinalizeQuota(r.Context(), userIdentity, tier, reservationID, *request.ActualAmount); err != nil {
			reservationError(w, deps, err, "finalize_reservation_failed")
			return
		}
		writeReservationJSON(w, map[string]any{"reservation_id": reservationID, "status": "finalized", "actual_amount": *request.ActualAmount})
	}
}

func ReleaseReservation(svc *commerce.UsageService, deps UsageDependencies) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userIdentity := deps.UserEmail(r.Context())
		if userIdentity == "" {
			deps.WriteError(w, http.StatusUnauthorized, "Authentication required", "unauthorized")
			return
		}
		reservationID := mux.Vars(r)["reservationID"]
		tier, err := quotaTier(r.Context(), userIdentity, deps)
		if err != nil {
			deps.WriteError(w, http.StatusServiceUnavailable, "Subscription service unavailable", "server_error")
			return
		}
		if err := svc.ReleaseQuota(r.Context(), userIdentity, tier, reservationID); err != nil {
			reservationError(w, deps, err, "release_reservation_failed")
			return
		}
		writeReservationJSON(w, map[string]any{"reservation_id": reservationID, "status": "released"})
	}
}

func quotaTier(ctx context.Context, identity string, deps UsageDependencies) (string, error) {
	if deps.SubscriptionTier == nil {
		return "", errors.New("subscription authority is unavailable")
	}
	tier, err := deps.SubscriptionTier(ctx, identity)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(tier) == "" {
		return "free", nil
	}
	return tier, nil
}

func reservationError(w http.ResponseWriter, deps UsageDependencies, err error, event string) {
	w.Header().Set("Cache-Control", "no-store")
	status, code, message := http.StatusInternalServerError, "server_error", "Unable to confirm the reservation"
	switch {
	case errors.Is(err, commerce.ErrQuotaInput):
		status, code, message = http.StatusBadRequest, "validation", "Invalid reservation terms"
	case errors.Is(err, commerce.ErrQuotaExhausted):
		status, code, message = http.StatusPaymentRequired, "quota_exhausted", "Subscription quota limit exceeded"
	case errors.Is(err, commerce.ErrQuotaUnavailable):
		status, code, message = http.StatusServiceUnavailable, "quota_unavailable", "Verified billing scope is unavailable"
	case errors.Is(err, commerce.ErrQuotaConflict):
		status, code, message = http.StatusConflict, "reservation_conflict", "Reservation state, deadline, or terms changed"
	case errors.Is(err, commerce.ErrReservationNotOwned):
		status, code, message = http.StatusForbidden, "forbidden", "This reservation belongs to another account or application"
	case errors.Is(err, sql.ErrNoRows):
		status, code, message = http.StatusNotFound, "not_found", "Reservation not found"
	}
	if status >= 500 && deps.LogError != nil {
		deps.LogError(event, map[string]any{"error": err.Error()})
	}
	deps.WriteError(w, status, message, code)
}

func writeReservationJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

// UsageHealth is an unauthenticated monitoring endpoint. Its timeout remains
// request-derived so cancellation propagates to the usage store.
func UsageHealth(svc *commerce.UsageService, deps UsageDependencies) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		status, err := svc.HealthCheck(ctx)
		if err != nil {
			deps.LogError("usage_health_check_failed", map[string]any{"error": err.Error()})
			w.WriteHeader(http.StatusServiceUnavailable)
			if encodeErr := json.NewEncoder(w).Encode(map[string]any{"healthy": false, "error": err.Error()}); encodeErr != nil {
				deps.LogError("encode_response_failed", map[string]any{"error": encodeErr.Error()})
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if !status.Healthy {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		if err := json.NewEncoder(w).Encode(status); err != nil {
			deps.LogError("encode_response_failed", map[string]any{"error": err.Error()})
		}
	}
}
