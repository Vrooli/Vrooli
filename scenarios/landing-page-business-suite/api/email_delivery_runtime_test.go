package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"landing-page-business-suite-api/internal/emaildelivery"
)

func TestProviderMailDNSRequirementsDecodeRegistryShape(t *testing.T) {
	requirements := providerMailDNSRequirements(emaildelivery.Provider{
		ID: "sendgrid",
		DNSRequirements: map[string]any{
			"spf_mechanism": "include:sendgrid.net",
			"dkim":          []any{map[string]any{"selector": "s1", "type": "CNAME", "expected": "sendgrid.net"}},
		},
	})
	if len(requirements) != 1 || !requirements[0].RequireSenderAuth || requirements[0].SPFMechanism != "include:sendgrid.net" || len(requirements[0].DKIM) != 1 || requirements[0].DKIM[0].Selector != "s1" {
		t.Fatalf("requirements = %#v", requirements)
	}
}

func TestClassifyEmailTransportErrorPreservesAmbiguousHandoffs(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want emaildelivery.OutcomeKind
	}{
		{errors.New("context deadline exceeded"), emaildelivery.OutcomeUnknown},
		{errors.New("connection lost: temporarily unavailable 429"), emaildelivery.OutcomeUnknown},
		{&mailHTTPError{status: 400}, emaildelivery.OutcomePermanent},
		{&mailHTTPError{status: 408}, emaildelivery.OutcomeUnknown},
		{&mailHTTPError{provider: "SendGrid", status: 429}, emaildelivery.OutcomeTemporary},
		{&mailHTTPError{status: 502}, emaildelivery.OutcomeUnknown},
	} {
		if got := classifyEmailTransportError(tc.err); got.Kind != tc.want {
			t.Errorf("outcome %s want %s", got.Kind, tc.want)
		}
	}
}

func TestSendGridOutboxCorrelation(t *testing.T) {
	const id = "10000000-0000-0000-0000-000000000000"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Args map[string]string `json:"custom_args"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || len(payload.Args) != 1 || payload.Args["lpbs_sign_in_request_id"] != id {
			t.Error("unexpected sign-in correlation")
		}
		w.Header().Set("X-Message-Id", "fixture")
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()
	svc := NewEmailServiceWithOptions(EmailServiceOptions{SendGridConfig: &SendGridConfig{APIKey: "SG.test", FromEmail: "sender@example.test"}, SendGridEndpoint: server.URL, HTTPClient: server.Client()})
	adapter := emailDeliveryAdapter{service: svc}
	message := emaildelivery.Message{Purpose: emaildelivery.PurposeSignIn, Recipient: "buyer@example.test", TemplateRef: "auth.sign-in", IdempotencyKey: "signin:private", TemplateData: []byte(`{"auth_token_id":"` + id + `"}`)}
	outcome := adapter.Send(context.Background(), emaildelivery.Provider{Transport: "sendgrid_http"}, message)
	if outcome.Kind != emaildelivery.OutcomeAccepted || outcome.ProviderMessageID != "fixture" {
		t.Fatal("missing acceptance correlation")
	}
}

func TestMailRetryAfter(t *testing.T) {
	for _, value := range []string{"120", time.Now().UTC().Add(121 * time.Second).Format(http.TimeFormat)} {
		resp := &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": []string{value}}}
		outcome := classifyEmailTransportError(mailResponseError("Mailgun", resp))
		if outcome.Kind != emaildelivery.OutcomeTemporary || time.Until(outcome.RetryAt) < 119*time.Second {
			t.Fatal("retry too early")
		}
		if classifyEmailTransportError(mailResponseError("other", resp)).Kind != emaildelivery.OutcomeUnknown {
			t.Fatal("unrecognized provider authorized retry")
		}
	}
}

func TestSendGridOutboxSecurityNoticesDisableTracking(t *testing.T) {
	for _, purpose := range []emaildelivery.Purpose{emaildelivery.PurposeSecurity, emaildelivery.PurposePasskey} {
		t.Run(string(purpose), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload struct {
					Categories []string                   `json:"categories"`
					Args       map[string]string          `json:"custom_args"`
					Tracking   map[string]map[string]bool `json:"tracking_settings"`
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Error(err)
				}
				if len(payload.Categories) != 1 || payload.Categories[0] != string(purpose) || len(payload.Args) != 0 {
					t.Error("unexpected notification metadata")
				}
				for _, key := range []string{"open_tracking", "click_tracking", "subscription_tracking"} {
					if enabled, ok := payload.Tracking[key]["enable"]; !ok || enabled {
						t.Errorf("%s must be explicitly disabled", key)
					}
				}
				if enabled, ok := payload.Tracking["click_tracking"]["enable_text"]; !ok || enabled {
					t.Error("text link tracking must be disabled")
				}
				w.Header().Set("X-Message-Id", "fixture")
				w.WriteHeader(http.StatusAccepted)
			}))
			defer server.Close()
			svc := NewEmailServiceWithOptions(EmailServiceOptions{SendGridConfig: &SendGridConfig{APIKey: "SG.test", FromEmail: "sender@example.invalid"}, SendGridEndpoint: server.URL, HTTPClient: server.Client()})
			outcome := (emailDeliveryAdapter{service: svc}).Send(t.Context(), emaildelivery.Provider{Transport: "sendgrid_http"}, emaildelivery.Message{Purpose: purpose, Recipient: "owner@example.invalid", Subject: "Security notice", TextBody: "Fixture only", IdempotencyKey: "internal-only"})
			if outcome.Kind != emaildelivery.OutcomeAccepted {
				t.Fatal("expected provider acceptance")
			}
		})
	}
}
