package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	maildns "github.com/vrooli/vrooli/packages/maildns-go"
	"landing-page-business-suite-api/internal/emaildelivery"
	"landing-page-business-suite-api/internal/logx"
)

// emailDeliveryAdapter is the composition boundary between the provider
// registry and the existing wire transports. It classifies ambiguous network
// failures as unknown so the worker never submits the same message to a
// different provider after an uncertain handoff.
type emailDeliveryAdapter struct {
	service *EmailService
}

func (a emailDeliveryAdapter) Send(ctx context.Context, provider emaildelivery.Provider, message emaildelivery.Message) emaildelivery.Outcome {
	if a.service == nil {
		return emaildelivery.Outcome{Kind: emaildelivery.OutcomePermanent, Detail: "email service unavailable"}
	}
	switch provider.Transport {
	case "mailgun_http":
		delivery, err := a.service.sendViaMailgun(ctx, message.Recipient, message.Sender, message.Subject, message.TextBody, message.HTMLBody)
		if err == nil {
			return emaildelivery.Outcome{Kind: emaildelivery.OutcomeAccepted, ProviderMessageID: delivery.ProviderMessageID}
		}
		return classifyEmailTransportError(err)
	case "sendgrid_http":
		// Provider callbacks correlate to the auth token row, never to a
		// token-derived outbox deduplication key.
		var requestID string
		if message.Purpose == emaildelivery.PurposeSignIn && message.TemplateRef == "auth.sign-in" {
			var metadata struct {
				ID string `json:"auth_token_id"`
			}
			if json.Unmarshal(message.TemplateData, &metadata) != nil || uuid.Validate(metadata.ID) != nil {
				return emaildelivery.Outcome{Kind: emaildelivery.OutcomePermanent, Detail: "invalid_signin_metadata"}
			}
			requestID = metadata.ID
		}
		delivery, err := a.service.sendViaSendGridCategory(ctx, message.Recipient, message.Subject, message.TextBody, message.HTMLBody, requestID, string(message.Purpose))
		if err == nil {
			return emaildelivery.Outcome{Kind: emaildelivery.OutcomeAccepted, ProviderMessageID: delivery.ProviderMessageID}
		}
		return classifyEmailTransportError(err)
	case "mailgun_smtp", "smtp":
		branding := a.service.currentBranding()
		config, err := a.service.extractSMTPConfigWithError(branding)
		if err != nil {
			return emaildelivery.Outcome{Kind: emaildelivery.OutcomePermanent, Detail: "smtp credentials: " + err.Error()}
		}
		if !config.IsConfigured() {
			return emaildelivery.Outcome{Kind: emaildelivery.OutcomePermanent, Detail: "smtp sender configuration is incomplete"}
		}
		if err := a.service.sendSMTPMultipartWithIdempotency(config, message.Recipient, message.Subject, message.TextBody, message.HTMLBody, message.DedupeKey); err != nil {
			return classifyEmailTransportError(err)
		}
		return emaildelivery.Outcome{Kind: emaildelivery.OutcomeAccepted}
	case "development":
		if a.service.developmentRecorder == nil {
			return emaildelivery.Outcome{Kind: emaildelivery.OutcomePermanent, Detail: "development email recorder unavailable"}
		}
		if err := a.service.developmentRecorder(message.Recipient, message.Subject, message.TextBody, message.HTMLBody); err != nil {
			return emaildelivery.Outcome{Kind: emaildelivery.OutcomeTemporary, Detail: err.Error()}
		}
		return emaildelivery.Outcome{Kind: emaildelivery.OutcomeAccepted}
	default:
		return emaildelivery.Outcome{Kind: emaildelivery.OutcomePermanent, Detail: "unsupported email transport " + provider.Transport}
	}
}

// Only a typed provider response establishes a rejection. In particular,
// arbitrary diagnostic text must never authorize another submission.
type mailHTTPError struct {
	provider string
	status   int
	retryAt  time.Time
}

func mailResponseError(provider string, resp *http.Response) *mailHTTPError {
	e := &mailHTTPError{provider: provider, status: resp.StatusCode}
	raw := resp.Header.Get("Retry-After")
	if seconds, err := strconv.ParseUint(raw, 10, 32); err == nil {
		e.retryAt = time.Now().UTC().Add(time.Duration(seconds) * time.Second)
	} else if at, err := http.ParseTime(raw); err == nil {
		e.retryAt = at
	}
	return e
}

func (e *mailHTTPError) Error() string {
	return fmt.Sprintf("%s returned HTTP %d", e.provider, e.status)
}

func classifyEmailTransportError(err error) emaildelivery.Outcome {
	var response *mailHTTPError
	if errors.As(err, &response) {
		switch {
		case response.status == http.StatusTooManyRequests && (response.provider == "SendGrid" || response.provider == "Mailgun"):
			return emaildelivery.Outcome{Kind: emaildelivery.OutcomeTemporary, Detail: "rate_limited", RetryAt: response.retryAt}
		case response.status >= 400 && response.status < 500 && response.status != http.StatusRequestTimeout && response.status != http.StatusTooManyRequests:
			return emaildelivery.Outcome{Kind: emaildelivery.OutcomePermanent, Detail: "provider_rejected"}
		}
	}
	return emaildelivery.Outcome{Kind: emaildelivery.OutcomeUnknown, Detail: "acceptance_unknown"}
}

type emailCredentialChecker struct{ service *EmailService }

type emailQuotaChecker struct {
	db interface {
		QueryRowContext(context.Context, string, ...any) *sql.Row
	}
}

func (c emailQuotaChecker) Available(ctx context.Context, provider emaildelivery.Provider) (bool, string) {
	if c.db == nil {
		return true, "quota state unavailable; no persisted window was found"
	}
	for period, ceiling := range provider.PublishedLimits {
		if ceiling <= 0 {
			continue
		}
		var used int
		err := c.db.QueryRowContext(ctx, `SELECT used_count FROM email_quota_windows WHERE provider_id=$1 AND window_key=$2 AND window_ends_at > NOW()`, provider.ID, period).Scan(&used)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return false, "quota state could not be read"
		}
		if used >= ceiling {
			return false, fmt.Sprintf("%s quota exhausted (%d/%d)", period, used, ceiling)
		}
	}
	return true, "quota available"
}

type emailCircuitChecker struct {
	db interface {
		QueryRowContext(context.Context, string, ...any) *sql.Row
	}
}

func (c emailCircuitChecker) Available(ctx context.Context, provider emaildelivery.Provider) (bool, string) {
	if c.db == nil {
		return true, "circuit state unavailable; treating provider as closed"
	}
	var openUntil sql.NullTime
	err := c.db.QueryRowContext(ctx, `SELECT open_until FROM email_provider_circuits WHERE provider_id=$1`, provider.ID).Scan(&openUntil)
	if err != nil && err != sql.ErrNoRows {
		return false, "provider circuit state could not be read"
	}
	if err == sql.ErrNoRows || !openUntil.Valid || !openUntil.Time.After(time.Now().UTC()) {
		return true, "provider circuit is closed"
	}
	return false, "provider circuit is open until " + openUntil.Time.UTC().Format(time.RFC3339)
}

func (c emailCredentialChecker) Verify(ctx context.Context, provider emaildelivery.Provider) (bool, string) {
	if c.service == nil {
		return false, "email service unavailable"
	}
	switch provider.Transport {
	case "mailgun_http":
		status, detail := c.service.verifyMailgunAPI(ctx)
		return status >= 200 && status < 300, detail
	case "sendgrid_http":
		if c.service.IsSendGridConfigured() {
			return true, "SendGrid credential and sender are configured"
		}
		return false, "SendGrid credential or sender is not configured"
	case "mailgun_smtp", "smtp":
		config, err := c.service.extractSMTPConfigWithError(c.service.currentBranding())
		if err != nil {
			return false, err.Error()
		}
		if config.IsConfigured() {
			return true, "SMTP credential and sender are configured"
		}
		return false, "SMTP credential or sender is not configured"
	default:
		return false, "unsupported email transport"
	}
}

type emailDNSChecker struct {
	service *maildns.Service
	domain  func() string
}

func (c emailDNSChecker) Verify(ctx context.Context, provider emaildelivery.Provider) (bool, string) {
	if c.service == nil || c.domain == nil {
		return false, "mail DNS verifier unavailable"
	}
	requirements := providerMailDNSRequirements(provider)
	if len(requirements) == 0 {
		return false, "provider has no DNS requirements"
	}
	report := c.service.Verify(ctx, c.domain(), requirements)
	for _, verdict := range report.Providers {
		if verdict.Provider == provider.ID || verdict.Provider == provider.Transport {
			return verdict.Status == maildns.Pass, verdict.Detail
		}
	}
	return false, "provider DNS authorization verdict missing"
}

func providerMailDNSRequirements(provider emaildelivery.Provider) []maildns.ProviderRequirement {
	spf, _ := provider.DNSRequirements["spf_mechanism"].(string)
	requirement := maildns.ProviderRequirement{Name: provider.ID, SPFMechanism: strings.TrimSpace(spf), RequireSenderAuth: true}
	if dkim, ok := provider.DNSRequirements["dkim"].([]any); ok {
		for _, raw := range dkim {
			entry, _ := raw.(map[string]any)
			selector, _ := entry["selector"].(string)
			typeName, _ := entry["type"].(string)
			expected, _ := entry["expected"].(string)
			requirement.DKIM = append(requirement.DKIM, maildns.DKIMRequirement{Selector: selector, Type: typeName, Expected: expected})
		}
	}
	return []maildns.ProviderRequirement{requirement}
}

func startEmailDeliveryWorker(db interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, service *EmailService, dnsService *maildns.Service, domain func() string) func() {
	ctx, cancel := context.WithCancel(context.Background())
	worker := emaildelivery.Worker{
		DB:     db,
		Router: emaildelivery.Router{Credentials: emailCredentialChecker{service: service}, DNS: emailDNSChecker{service: dnsService, domain: domain}, Quota: emailQuotaChecker{db: db}, Circuit: emailCircuitChecker{db: db}},
		Adapters: map[string]emaildelivery.Adapter{
			emaildelivery.ProviderMailgun:  emailDeliveryAdapter{service: service},
			emaildelivery.ProviderSendGrid: emailDeliveryAdapter{service: service},
		},
		AdapterFor: func(provider emaildelivery.Provider) emaildelivery.Adapter {
			return emailDeliveryAdapter{service: service}
		},
		Now: time.Now,
		OnRetry: func(failures int, delay time.Duration) {
			logx.Error("email_delivery_worker_retry", map[string]interface{}{"consecutive_failures": failures, "delay_ms": delay.Milliseconds()})
		},
	}
	go func() { _ = worker.Run(ctx, 2*time.Second) }()
	return cancel
}
