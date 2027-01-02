package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/principalrole"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"web-console/backends/codex"
	sessionsH "web-console/handlers/sessions"
	"web-console/internal/sessionstore"
)

const reviewRegistrationTool = "arm_managed_review_timer"
const researchReviewManagerAdmission = "research-desk-commission-manager"
const managedReviewTimerCallbackPath = "/api/v1/research/managed-review/timer-callback"
const managedReviewAdmissionPath = "/api/v1/research/managed-review/admission"

var managedReviewAdmissionRole = principalrole.NewRole("scenario-authenticator:agent-manager", "agent-manager:managed-review.admission",
	"agent-manager", "-managed-review-admission", "Web Console managed review admission read")
var managedReviewTimerCallbackRole = principalrole.NewRole("scenario-authenticator:agent-manager", "agent-manager:managed-review.callback",
	"agent-manager", "-managed-review-timer-callback", "Web Console managed review timer callback")

type managedReviewAdmissionKey struct {
	SessionID, Fingerprint, PriorOwner, ThreadID string
}

// Admission is returned by the owner of the durable managed research run.
// A resume additionally requires a fresh reserved child identity.
type managedReviewAdmission struct {
	Key              managedReviewAdmissionKey
	Kind             string
	RecoveryIdentity string
}

type managedReviewTimerCoordinates struct {
	SessionID       string `json:"web_console_session_id"`
	OwnerGeneration string `json:"owner_generation"`
	ThreadID        string `json:"thread_id"`
	TurnID          string `json:"turn_id"`
	CallID          string `json:"call_id"`
}

type managedReviewTimerParkReceipt struct {
	Producer     string    `json:"producer"`
	Key          string    `json:"key"`
	Deadline     time.Time `json:"deadline"`
	RegisteredAt time.Time `json:"registered_at"`
}

type managedReviewTimerOutcome struct {
	State       string                         `json:"state"`
	IntentKey   string                         `json:"intent_key,omitempty"`
	Reason      string                         `json:"reason,omitempty"`
	ParkReceipt *managedReviewTimerParkReceipt `json:"park_receipt,omitempty"`
}

type managedReviewOwnerClient interface {
	ReviewAdmission(context.Context, managedReviewAdmissionKey) (*managedReviewAdmission, error)
	ArmReviewTimer(context.Context, managedReviewTimerCoordinates, string) (managedReviewTimerOutcome, error)
}

// The composition owner supplies both authenticated admission and the
// dedicated peer credential. There is no ambient or child-credential fallback.
type managedReviewHTTPClient struct {
	baseURL    *url.URL
	resolve    func(context.Context) (*url.URL, error)
	transport  *http.Client
	admit      func(context.Context, managedReviewAdmissionKey) (*managedReviewAdmission, error)
	token      func(context.Context) (string, error)
	admitToken func(context.Context) (string, error)
}

func newManagedReviewHTTPClient() managedReviewHTTPClient {
	credential := func(identity string) func(context.Context) (string, error) {
		return func(context.Context) (string, error) {
			authority, err := credentialauthority.Default()
			if err != nil {
				return "", err
			}
			id, err := credentialauthority.ParseIdentity(identity)
			if err != nil {
				return "", err
			}
			return authority.Require(id, "credential")
		}
	}
	admissionTokens := managedReviewAdmissionRole.NewTokens("web-console", credential(managedReviewAdmissionRole.CredentialIdentity("web-console")))
	callbackTokens := managedReviewTimerCallbackRole.NewTokens("web-console", credential(managedReviewTimerCallbackRole.CredentialIdentity("web-console")))
	return managedReviewHTTPClient{
		resolve: func(ctx context.Context) (*url.URL, error) {
			base, err := discovery.ResolveScenarioURLDefault(ctx, "agent-manager")
			if err != nil {
				return nil, err
			}
			return url.Parse(base)
		},
		transport:  &http.Client{Timeout: 15 * time.Second},
		admitToken: admissionTokens.Token,
		token:      callbackTokens.Token,
	}
}

func (c managedReviewHTTPClient) resolvedBase(ctx context.Context) (*url.URL, error) {
	if c.baseURL != nil {
		return c.baseURL, nil
	}
	if c.resolve == nil {
		return nil, errors.New("managed review owner URL is unavailable")
	}
	return c.resolve(ctx)
}

func (c managedReviewHTTPClient) ReviewAdmission(ctx context.Context, key managedReviewAdmissionKey) (*managedReviewAdmission, error) {
	if (c.token == nil && c.admitToken == nil) || c.transport == nil {
		return nil, errors.New("managed review owner service is unavailable")
	}
	token, err := c.serviceToken(ctx, true)
	if err != nil {
		return nil, err
	}
	if c.admit != nil {
		return c.admit(ctx, key)
	}
	baseURL, err := c.resolvedBase(ctx)
	if err != nil || baseURL == nil || baseURL.Host == "" || baseURL.User != nil || (baseURL.Scheme != "http" && baseURL.Scheme != "https") ||
		key.SessionID == "" || len(key.Fingerprint) != 64 || strings.ToLower(key.Fingerprint) != key.Fingerprint ||
		(key.PriorOwner == "") != (key.ThreadID == "") {
		return nil, errors.New("managed review admission owner transport is unavailable")
	}
	if _, err := hex.DecodeString(key.Fingerprint); err != nil {
		return nil, errors.New("managed review admission fingerprint is invalid")
	}
	data, err := json.Marshal(struct {
		SessionID   string `json:"web_console_session_id"`
		Fingerprint string `json:"create_fingerprint"`
		PriorOwner  string `json:"prior_owner_generation,omitempty"`
		ThreadID    string `json:"thread_id,omitempty"`
	}{key.SessionID, key.Fingerprint, key.PriorOwner, key.ThreadID})
	if err != nil {
		return nil, err
	}
	endpoint := baseURL.ResolveReference(&url.URL{Path: managedReviewAdmissionPath})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	client := *c.transport
	client.Jar = nil
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	var admission struct {
		SessionID   string `json:"web_console_session_id"`
		Fingerprint string `json:"create_fingerprint"`
		PriorOwner  string `json:"prior_owner_generation"`
		ThreadID    string `json:"thread_id"`
		Kind        string `json:"kind"`
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 4096))
	decoder.DisallowUnknownFields()
	if response.StatusCode != http.StatusOK || decoder.Decode(&admission) != nil || decoder.Decode(new(any)) != io.EOF ||
		admission.SessionID != key.SessionID || admission.Fingerprint != key.Fingerprint || admission.PriorOwner != key.PriorOwner ||
		admission.ThreadID != key.ThreadID || admission.Kind != researchReviewManagerAdmission {
		return nil, errors.New("managed review owner did not confirm exact admission")
	}
	return &managedReviewAdmission{Key: key, Kind: admission.Kind}, nil
}

func (c managedReviewHTTPClient) serviceToken(ctx context.Context, admission bool) (string, error) {
	tokenProvider := c.token
	if admission && c.admitToken != nil {
		tokenProvider = c.admitToken
	}
	if tokenProvider == nil {
		return "", errors.New("managed review callback service identity is unavailable")
	}
	token, err := tokenProvider(ctx)
	if err != nil || token == "" || strings.TrimSpace(token) != token {
		return "", errors.New("managed review callback service identity is unavailable")
	}
	return token, nil
}

func (c managedReviewHTTPClient) ArmReviewTimer(ctx context.Context, coordinates managedReviewTimerCoordinates, goalObjective string) (managedReviewTimerOutcome, error) {
	baseURL, err := c.resolvedBase(ctx)
	if c.transport == nil || err != nil || baseURL == nil || baseURL.Host == "" || baseURL.User != nil ||
		(baseURL.Scheme != "http" && baseURL.Scheme != "https") || strings.TrimSpace(goalObjective) == "" {
		return managedReviewTimerOutcome{State: "failure", Reason: "review timer owner transport or active objective is unavailable"}, nil
	}
	token, err := c.serviceToken(ctx, false)
	if err != nil {
		return managedReviewTimerOutcome{State: "failure", Reason: "review timer owner identity is unavailable"}, nil
	}
	requestBody := struct {
		managedReviewTimerCoordinates
		GoalObjective string `json:"goal_objective"`
	}{managedReviewTimerCoordinates: coordinates, GoalObjective: goalObjective}
	data, err := json.Marshal(requestBody)
	if err != nil {
		return managedReviewTimerOutcome{State: "failure", Reason: "review timer request could not be encoded"}, nil
	}
	endpoint := baseURL.ResolveReference(&url.URL{Path: managedReviewTimerCallbackPath})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(data))
	if err != nil {
		return managedReviewTimerOutcome{State: "failure", Reason: "review timer request could not be created"}, nil
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	client := *c.transport
	client.Jar = nil
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		return managedReviewTimerOutcome{State: "unknown", Reason: "Agent Manager did not confirm the review timer outcome"}, nil
	}
	defer response.Body.Close()
	var outcome managedReviewTimerOutcome
	decoder := json.NewDecoder(io.LimitReader(response.Body, 4096))
	decoder.DisallowUnknownFields()
	if response.StatusCode != http.StatusOK || decoder.Decode(&outcome) != nil || decoder.Decode(new(any)) != io.EOF || !validManagedReviewTimerOutcome(outcome) {
		return managedReviewTimerOutcome{State: "unknown", Reason: "Agent Manager did not confirm the review timer outcome"}, nil
	}
	return outcome, nil
}

func validManagedReviewTimerOutcome(outcome managedReviewTimerOutcome) bool {
	switch outcome.State {
	case "park_confirmed":
		return outcome.IntentKey != "" && outcome.ParkReceipt != nil && outcome.ParkReceipt.Producer == "review-timer" && outcome.ParkReceipt.Key != "" && !outcome.ParkReceipt.Deadline.IsZero() && !outcome.ParkReceipt.RegisteredAt.IsZero()
	case "no_pending", "unknown", "failure":
		return outcome.ParkReceipt == nil
	default:
		return false
	}
}

func (r *managedCodexRegistry) reviewAdmission(ctx context.Context, key managedReviewAdmissionKey, descriptor sessionstore.LaunchDescriptor) (*managedReviewAdmission, error) {
	if r.reviewOwner == nil || key.SessionID == "" || key.Fingerprint == "" || descriptor.ControlsVersion != 1 || !descriptor.NetworkAccessDisabled {
		return nil, nil
	}
	admission, err := r.reviewOwner.ReviewAdmission(ctx, key)
	if err != nil || admission == nil {
		return nil, err
	}
	if admission.Key != key || admission.Kind != researchReviewManagerAdmission || (key.ThreadID != "") != (admission.RecoveryIdentity != "") ||
		len(admission.RecoveryIdentity) > 16384 || strings.TrimSpace(admission.RecoveryIdentity) != admission.RecoveryIdentity {
		return nil, errors.New("managed review owner returned mismatched admission")
	}
	snapshot := *admission
	return &snapshot, nil
}

func managedReviewLaunchKey(ctx context.Context, in sessionsH.CreateInput) managedReviewAdmissionKey {
	p, ok := identity.PrincipalFromContext(ctx)
	if !ok || !p.IsVerified() || p.Kind != identity.ActorService || p.Source != identity.SourceScenarioAuthenticator ||
		p.Subject != "agent-manager" || in.Owner != "agent-manager" || in.AgentRunIdentityToken == "" ||
		in.ManagedToolProfile != sessionstore.ManagedToolProfileResearchReview ||
		in.Origin != string(sessionstore.OriginProgrammatic) || in.HumanOwnerSubject != "" ||
		in.LaunchMode != string(sessionstore.LaunchModeCodexAppServer) {
		return managedReviewAdmissionKey{}
	}
	return managedReviewAdmissionKey{SessionID: in.RequestedSessionID, Fingerprint: in.RequestFingerprint}
}

func managedReviewToolCatalog() (codex.DynamicToolCatalog, error) {
	return codex.NewDynamicToolCatalog([]codex.DynamicToolSpec{{
		Name:        reviewRegistrationTool,
		Description: "Arm the exact pending managed research review timer now, while this manager turn is active.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}})
}

func armManagedReviewTimer(ctx context.Context, client managedReviewOwnerClient, entry managedCodexEntry, ownerGeneration string, call codex.DynamicToolCall, objective string) (managedReviewTimerOutcome, error) {
	failure := func(reason string) managedReviewTimerOutcome {
		return managedReviewTimerOutcome{State: "failure", Reason: reason}
	}
	if client == nil || entry.reviewKey.SessionID == "" || entry.reviewKey.SessionID != entry.session.ID ||
		entry.reviewKey.Fingerprint != entry.session.CreateFingerprint || call.Name != reviewRegistrationTool ||
		entry.session.NativeOwner != ownerGeneration || entry.session.NativeThreadID != call.ThreadID || strings.TrimSpace(objective) == "" {
		return failure("exact current managed review owner was not confirmed"), nil
	}
	var arguments map[string]json.RawMessage
	if json.Unmarshal(call.Arguments, &arguments) != nil || arguments == nil || len(arguments) != 0 {
		return failure("managed review timer tool accepts no arguments"), nil
	}
	coordinates := managedReviewTimerCoordinates{
		SessionID: entry.session.ID, OwnerGeneration: ownerGeneration, ThreadID: call.ThreadID, TurnID: call.TurnID, CallID: call.CallID,
	}
	outcome, err := client.ArmReviewTimer(ctx, coordinates, objective)
	if err != nil {
		return failure("Agent Manager did not confirm the timer action"), nil
	}
	if !validManagedReviewTimerOutcome(outcome) {
		return managedReviewTimerOutcome{State: "unknown", Reason: "Agent Manager returned an unconfirmed timer result"}, nil
	}
	if outcome.State == "park_confirmed" && outcome.ParkReceipt == nil {
		return managedReviewTimerOutcome{State: "unknown", Reason: "Agent Manager did not return the exact await handle"}, nil
	}
	return outcome, nil
}

func formatManagedReviewTimerOutcome(outcome managedReviewTimerOutcome) string {
	data, err := json.Marshal(outcome)
	if err != nil {
		return `{"state":"unknown","reason":"timer result could not be encoded"}`
	}
	return string(data)
}
