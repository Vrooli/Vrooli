// Responsibility: authenticated LPBS model discovery and device-key custody.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"

	"web-console/handlers/modelselection"
)

// codingKey is issued by LPBS. Web Console never creates a billing credential
// or interprets a browser-supplied account as authority to spend.
type codingKey struct {
	ID        string `json:"id"`
	Key       string `json:"key"`
	ExpiresAt int64  `json:"expires_at"`
}

type codingModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// The authority returns this number but not a verifiable reader source, so
	// GetAccountRoleModelChoices deliberately does not expose it as known.
	ContextWindowTokens int64 `json:"context_window_tokens"`
}

// codingAuthority talks only to the authenticated landing-page door. HTTP
// failures retain their status so funding refusal cannot become a retry.
type codingAuthorityRefusal int

func (e codingAuthorityRefusal) Error() string {
	return fmt.Sprintf("coding authority refused the operation (HTTP %d)", int(e))
}

type codingAuthority struct {
	BaseURL string
	Client  *http.Client
}

func (a codingAuthority) request(ctx context.Context, method, path, token string, input, output any) error {
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(a.BaseURL, "/")+"/api/v1/ai"+path, body)
	if err != nil {
		return errors.New("invalid coding authority URL")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	client := a.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	response, err := client.Do(req)
	if err != nil {
		return errors.New("coding authority unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return codingAuthorityRefusal(response.StatusCode)
	}
	if output == nil {
		_, err = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
		return err
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(output); err != nil {
		return errors.New("invalid coding authority response")
	}
	return nil
}

func (a codingAuthority) models(ctx context.Context, access, harness string) ([]codingModel, string, error) {
	var response struct {
		Data   []codingModel `json:"data"`
		Reason string        `json:"reason"`
	}
	err := a.request(ctx, http.MethodGet, "/models?harness="+url.QueryEscape(harness), access, nil, &response)
	return response.Data, response.Reason, err
}

const eligibilityProbeCap int64 = 1

// creditCapLimit is the selectable spending cap for a paid coding session:
// the continuation policy's caps in money, converted to LPBS wallet credits at
// the live bundle's rate so launcher and plan-limit sheet offer the same caps.
func creditCapLimit(bundle *shared.Bundle) (modelselection.ApplicableLimit, bool) {
	terms := creditTermsFor(creditFacts{State: fundingReady, Bundle: bundle}, continuationRules)
	if len(terms.Caps) == 0 || terms.DefaultCap <= 0 {
		return modelselection.ApplicableLimit{}, false
	}
	options := make([]int64, 0, len(terms.Caps))
	for _, c := range terms.Caps {
		options = append(options, c.Credits)
	}
	multiplier := bundle.GetDisplayCreditsMultiplier()
	if multiplier <= 0 {
		multiplier = 1
	}
	return modelselection.ApplicableLimit{
		Kind: modelselection.LimitKindSelectableCredits, MaxValue: options[len(options)-1], Unit: terms.CreditLabel,
		Provenance: "Web Console paid-session cap enforced by LPBS-issued session credentials",
		Options:    options, DefaultValue: terms.DefaultCap, DisplayMultiplier: multiplier,
	}, true
}

func (s *Server) codingAuthorityDevice(ctx context.Context, account string, cap int64) (codingAuthority, codingKey, error) {
	if s == nil || s.subscriptionResolver == nil || strings.TrimSpace(account) == "" || cap <= 0 {
		return codingAuthority{}, codingKey{}, errors.New("choose a linked billing account to use Vrooli credits")
	}
	access, err := s.subscriptionResolver.Resolve(ctx)
	if err != nil {
		return codingAuthority{}, codingKey{}, errors.New("sign in to Vrooli to use credits")
	}
	authority := codingAuthority{BaseURL: s.subscriptionResolver.LPBSBaseURL, Client: s.subscriptionResolver.HTTPClient}
	var device codingKey
	err = authority.request(ctx, http.MethodPost, "/keys/device", access.AccessToken, map[string]any{
		"business_account_id": account, "app_bundle_key": "web-console", "max_credits": cap,
	}, &device)
	if err == nil && (device.ID == "" || device.Key == "" || device.ExpiresAt <= time.Now().Unix()) {
		err = errors.New("coding authority returned an invalid device credential")
	}
	return authority, device, err
}

// GetAccountRoleModelChoices composes resource-owned own-account choices with
// the door's current eligible paid choices. No local boolean can approve a
// harness, supplier or model. Issuance verifies account membership in LPBS.
func (s *Server) GetAccountRoleModelChoices(ctx context.Context, agent, target, command, account string) modelselection.Result {
	result := s.GetRoleModelChoices(ctx, agent, target, command)
	if target != "" && target != "local" || result.CommandLiteral {
		return result
	}
	// Eligibility comes from the door; the cap selector needs the live bundle
	// rate. Without prices the models stay listed and the cap is unreported,
	// so a launch carrying an owner-approved cap still resolves its model.
	limit := modelselection.ApplicableLimit{Kind: modelselection.LimitKindNotReported}
	if overview, err := s.lpbsPricing(ctx); err == nil {
		if priced, ok := creditCapLimit(overview.GetBundle()); ok {
			limit = priced
		}
	}
	// The probe key only lists eligible models; it must not demand a session's
	// worth of balance, which the launch's own key reserves.
	authority, device, err := s.codingAuthorityDevice(ctx, account, eligibilityProbeCap)
	if err != nil {
		result.Detail = err.Error()
		return result
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = authority.revoke(cleanup, device.Key, device.ID)
	}()
	models, reason, err := authority.models(ctx, device.Key, agent)
	if err != nil {
		result.Detail = err.Error()
		return result
	}
	if len(models) == 0 {
		result.Detail = reason
		return result
	}
	for _, model := range models {
		if !safeNativeModelArg.MatchString(model.ID) {
			continue
		}
		label := model.Name
		if label == "" {
			label = model.ID
		}
		result.Choices = append(result.Choices, modelselection.Choice{
			Model: model.ID, DisplayName: label, Source: "vrooli-credits", Provider: "vrooli",
			// LPBS currently gives a number without identifying the reader or
			// provenance contract. Keep it unknown until that source is verifiable.
			LaunchModel: model.ID, SourceLabel: "Vrooli credits", Metered: true, PolicyCurrent: true,
			RouteKind:       modelselection.RouteKindVrooliCredit,
			ApplicableLimit: modelselection.ApplicableLimit{Kind: limit.Kind, MaxValue: limit.MaxValue, Unit: limit.Unit, Provenance: limit.Provenance, Options: slices.Clone(limit.Options), DefaultValue: limit.DefaultValue, DisplayMultiplier: limit.DisplayMultiplier},
		})
	}
	return result
}

func (a codingAuthority) revoke(ctx context.Context, authority, id string) error {
	err := a.request(ctx, http.MethodDelete, "/keys/"+url.PathEscape(id), authority, nil, nil)
	// A known issued parent that no longer authenticates cannot authorize any child.
	var refusal codingAuthorityRefusal
	if errors.As(err, &refusal) && int(refusal) == http.StatusUnauthorized {
		return nil
	}
	return err
}
