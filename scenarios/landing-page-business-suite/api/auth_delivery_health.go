package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/health"
	maildns "github.com/vrooli/vrooli/packages/maildns-go"
	"landing-page-business-suite-api/internal/administration"
	"landing-page-business-suite-api/internal/emaildelivery"
)

// signInDeliveryWindow is the reporting window for the 24-hour operator
// report and for health. It is a day rather than an hour because health used
// to forget a broken provider as soon as the failed attempts aged out: the
// site reported healthy again while sign-in was still impossible, and only
// degraded while a customer happened to be failing to sign in.
const signInDeliveryWindow = 24 * time.Hour

// signInDeliveryCheck makes a failing sign-in mail provider visible in health
// instead of only in logs. It is optional: the API still serves, but
// customers cannot receive codes, so operators see degraded status.
func (s *Server) signInDeliveryCheck() health.Checker {
	return health.Func("sign_in_email", func(ctx context.Context) error {
		if s.userAuthService == nil {
			return errors.New("sign-in service unavailable")
		}
		// Registry eligibility first: a deployment with no enabled, usable
		// provider cannot deliver a code whether or not anyone has tried. This
		// follows the same route decision as the worker instead of checking a
		// fixed pair of legacy configuration sources.
		if isProductionEnvironment() {
			providers, err := emaildelivery.LoadProviders(ctx, s.routedDB)
			if err != nil {
				return fmt.Errorf("read email provider registry: %w", err)
			}
			decision := emaildelivery.Router{
				Credentials: emailCredentialChecker{service: s.emailService},
				DNS:         emailDNSChecker{service: s.mailDNSService, domain: senderDomain},
				Quota:       emailQuotaChecker{db: s.routedDB},
				Circuit:     emailCircuitChecker{db: s.routedDB},
			}.Select(ctx, emaildelivery.PurposeSignIn, providers)
			if decision.Chosen == nil {
				for _, candidate := range decision.Candidates {
					if candidate.SkipReason != "" {
						return fmt.Errorf("no eligible sign-in email provider: %s (%s)", candidate.Provider.ID, candidate.SkipReason)
					}
				}
				return errors.New("no enabled sign-in email provider is registered")
			}
		}
		summary, err := s.userAuthService.DeliveryHealth(ctx, signInDeliveryWindow)
		if err != nil {
			return fmt.Errorf("read sign-in delivery outcomes: %w", err)
		}
		if summary.LastFailure != nil && (summary.LastSuccess == nil || summary.LastFailure.After(*summary.LastSuccess)) {
			return fmt.Errorf("the most recent sign-in email failed (%d of %d attempts in the last 24 hours): %s",
				summary.Failed, summary.Failed+summary.Sent, summary.LastError)
		}
		return nil
	})
}

func (s *Server) signInEmailDNSCheck() health.Checker {
	return health.Func("sign_in_email_dns", func(ctx context.Context) error {
		if s.mailDNSService == nil {
			return errors.New("email readiness unavailable")
		}
		report := s.mailDNSService.Verify(ctx, senderDomain(), s.mailDNSRequirements(ctx))
		if report.DMARC.Status == maildns.Fail {
			return fmt.Errorf("dmarc: %s", report.DMARC.Detail)
		}
		for _, check := range report.Providers {
			if check.Status == maildns.Fail {
				return fmt.Errorf("%s: %s", check.Provider, check.Detail)
			}
		}
		return nil
	})
}

// signInDeliveryReport exposes recent outcomes to administrators.
func (s *Server) signInDeliveryReport(w http.ResponseWriter, r *http.Request) {
	summary, err := s.userAuthService.DeliveryHealth(r.Context(), 24*time.Hour)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Unable to read sign-in delivery outcomes.", ApiErrorTypeServerError)
		return
	}
	report := map[string]any{"window_hours": 24, "delivery": summary}
	if metrics, err := s.userAuthService.DeliveryReportMetrics(r.Context()); err == nil {
		report["delivery_24h"] = map[string]any{"sent": metrics.Sent, "failed": metrics.Failed, "delivered": metrics.Delivered, "bounced": metrics.Bounced, "deferred": metrics.Deferred, "dropped": metrics.Dropped, "last_error": metrics.LastError, "last_webhook_event": metrics.LastWebhookEvent}
	}
	if outbox, err := emaildelivery.StatusCounts(r.Context(), s.routedDB); err == nil {
		report["outbox"] = outbox
	}
	if details, err := s.emailDeliveryAdminDetails(r.Context(), r.URL.Query().Get("recipient"), r.URL.Query().Get("message_id")); err == nil {
		for key, value := range details {
			report[key] = value
		}
	}
	writeJSON(w, report)
}

// emailDeliveryAdminDetails is deliberately read-only and returns provider
// diagnostics, not secrets. It is kept behind the existing administrator/
// metrics route so message addresses never become a public API.
func (s *Server) emailDeliveryAdminDetails(ctx context.Context, recipient, messageID string) (map[string]any, error) {
	if s.routedDB == nil {
		return nil, errors.New("email database unavailable")
	}
	providers, err := emaildelivery.LoadProviders(ctx, s.routedDB)
	if err != nil {
		return nil, err
	}
	router := emaildelivery.Router{
		Credentials: emailCredentialChecker{service: s.emailService},
		DNS:         emailDNSChecker{service: s.mailDNSService, domain: senderDomain},
		Quota:       emailQuotaChecker{db: s.routedDB},
		Circuit:     emailCircuitChecker{db: s.routedDB},
	}
	decision := router.Select(ctx, emaildelivery.PurposeSignIn, providers)
	providerRows := make([]map[string]any, 0, len(decision.Candidates))
	for _, candidate := range decision.Candidates {
		provider := candidate.Provider
		credentialOK, credentialDetail := emailCredentialChecker{service: s.emailService}.Verify(ctx, provider)
		dnsOK, dnsDetail := emailDNSChecker{service: s.mailDNSService, domain: senderDomain}.Verify(ctx, provider)
		state, remedy := "ready", ""
		switch {
		case !provider.Enabled:
			state, remedy = "off", "Enable this provider in the email provider registry."
		case !credentialOK:
			state, remedy = "needs_setup", "Provision or rotate the referenced credential, then rerun provider verification."
		case !dnsOK:
			state, remedy = "needs_dns", dnsDetail
		case candidate.SkipReason != "":
			state, remedy = "skipped", candidate.SkipReason
		}
		providerRows = append(providerRows, map[string]any{
			"id": provider.ID, "transport": provider.Transport, "enabled": provider.Enabled,
			"cost_rank": provider.CostRank, "recommended": provider.Recommended,
			"credential": map[string]any{"ok": credentialOK, "detail": credentialDetail},
			"dns":        map[string]any{"ok": dnsOK, "detail": dnsDetail},
			"state":      state, "remedy": remedy, "skip_reason": candidate.SkipReason,
		})
	}
	routingRows := make([]map[string]any, 0, len(decision.Candidates))
	for _, candidate := range decision.Candidates {
		routingRows = append(routingRows, map[string]any{"provider_id": candidate.Provider.ID, "cost_rank": candidate.Provider.CostRank, "skip_reason": candidate.SkipReason, "eligible": candidate.SkipReason == ""})
	}
	result := map[string]any{"providers": providerRows, "routing": routingRows}
	if decision.Chosen != nil {
		result["chosen_provider"] = decision.Chosen.ID
	}
	for key, value := range emaildelivery.AdminDetails(ctx, s.routedDB, recipient, messageID) {
		result[key] = value
	}
	return result, nil
}

func (s *Server) emailReadinessReport(w http.ResponseWriter, r *http.Request) {
	if s.mailDNSService == nil {
		http.Error(w, "email readiness unavailable", http.StatusServiceUnavailable)
		return
	}
	report := s.mailDNSService.Verify(r.Context(), senderDomain(), s.mailDNSRequirements(r.Context()))
	writeJSON(w, report)
}

func senderDomain() string {
	parts := strings.Split(strings.TrimSpace(strings.ToLower(resolveConfig("EMAIL_FROM_ADDRESS"))), "@")
	if len(parts) != 2 {
		return ""
	}
	return strings.TrimSuffix(parts[1], ".")
}

func (s *Server) mailDNSRequirements(ctx context.Context) []maildns.ProviderRequirement {
	if s == nil || s.routedDB == nil {
		return nil
	}
	providers, err := emaildelivery.LoadProviders(ctx, s.routedDB)
	if err != nil {
		return nil
	}
	requirements := make([]maildns.ProviderRequirement, 0, len(providers))
	for _, provider := range providers {
		if provider.Enabled {
			requirements = append(requirements, providerMailDNSRequirements(provider)...)
		}
	}
	return requirements
}

func (s *Server) signInDeliveryProbe(w http.ResponseWriter, r *http.Request) {
	var request struct {
		To string `json:"to"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&request); err != nil || !administration.LooksLikeEmail(request.To) {
		writeJSONError(w, http.StatusBadRequest, "A valid destination email is required.", ApiErrorTypeValidation)
		return
	}
	started, err := s.userAuthService.RequestSignIn(r.Context(), administration.SignInRequest{Email: request.To, IPAddress: getClientIP(r), UserAgent: r.UserAgent(), Context: json.RawMessage(`{"purpose":"probe"}`)})
	if err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, "Unable to send delivery probe.", ApiErrorTypeServerError)
		return
	}
	writeJSON(w, map[string]any{"request_id": started.RequestID, "expires_at": started.ExpiresAt.UTC().Format(time.RFC3339)})
}
