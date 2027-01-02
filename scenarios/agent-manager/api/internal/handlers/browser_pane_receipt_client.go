package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/vrooli/api-core/workspaceipc"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

const (
	browserPaneIssuerPrincipal = "agent-manager-browser-pane-issuer"
	browserPaneIssuerScope     = "device-control:browser-pane.issue"
	browserPaneIssuerIdentity  = "scenario-authenticator/service-principal/agent-manager-browser-pane-issuer/device-control"
)

// DiscoveredBrowserPaneReceiptIssuer uses a dedicated service identity for
// live-pane delegation. It intentionally does not reuse the evidence-proof
// principal; the credential must be separately declared and operator-issued.
type DiscoveredBrowserPaneReceiptIssuer struct {
	Tokens     *servicetoken.Tokens
	private    *http.Client
	Client     *http.Client
	ResolveURL func(context.Context) (string, error)
}

func NewDiscoveredBrowserPaneReceiptIssuer() *DiscoveredBrowserPaneReceiptIssuer {
	transport := &http.Transport{
		DialContext:  (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns: 8, IdleConnTimeout: 30 * time.Second, TLSHandshakeTimeout: 5 * time.Second,
	}
	tokens := servicetoken.New(servicetoken.Config{
		Name: "agent-manager browser pane issuer",
		Credential: func(context.Context) (string, error) {
			authority, err := credentialauthority.Default()
			if err != nil {
				return "", err
			}
			identity, err := credentialauthority.ParseIdentity(browserPaneIssuerIdentity)
			if err != nil {
				return "", err
			}
			return authority.Require(identity, "credential")
		},
		Expect:        servicetoken.ExpectIdentity(browserPaneIssuerPrincipal, "scenario-authenticator:device-control", browserPaneIssuerScope),
		RefreshMargin: time.Minute,
	})
	return &DiscoveredBrowserPaneReceiptIssuer{
		private: workspaceipc.PrivateClient("device-control", "agent-manager", 8*time.Second), Tokens: tokens, Client: &http.Client{
			Timeout: 8 * time.Second, Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		ResolveURL: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "device-control")
		},
	}
}

func (c *DiscoveredBrowserPaneReceiptIssuer) IssueBrowserPaneReceipt(ctx context.Context, runID uuid.UUID, grant, profileID, sessionID, role string) (BrowserPaneReceipt, error) {
	return c.issueBrowserPaneReceipt(ctx, runID, grant, profileID, sessionID, role, time.Time{})
}

func (c *DiscoveredBrowserPaneReceiptIssuer) IssueBrowserPaneReceiptUntil(ctx context.Context, runID uuid.UUID, grant, profileID, sessionID, role string, notAfter time.Time) (BrowserPaneReceipt, error) {
	return c.issueBrowserPaneReceipt(ctx, runID, grant, profileID, sessionID, role, notAfter)
}

func (c *DiscoveredBrowserPaneReceiptIssuer) issueBrowserPaneReceipt(ctx context.Context, runID uuid.UUID, grant, profileID, sessionID, role string, notAfter time.Time) (BrowserPaneReceipt, error) {
	if c == nil || c.Tokens == nil || c.Client == nil || c.ResolveURL == nil {
		return BrowserPaneReceipt{}, errors.New("Device Control pane receipt issuer unavailable")
	}
	requestBody := map[string]any{"run_id": runID.String(), "grant_receipt": grant, "profile_id": profileID, "session_id": sessionID, "role": role}
	if !notAfter.IsZero() {
		requestBody["not_after"] = notAfter.UTC()
	}
	body, err := json.Marshal(requestBody)
	if err != nil {
		return BrowserPaneReceipt{}, errors.New("Device Control pane receipt request invalid")
	}
	response, err := workspaceipc.PostJSON(ctx, c.private, c.Client, c.ResolveURL, c.Tokens.Token, "/api/v1/browser/internal/pane-stream-receipts/issue", body)
	if err != nil {
		return BrowserPaneReceipt{}, errors.New("Device Control pane receipt request failed")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return BrowserPaneReceipt{}, fmt.Errorf("Device Control pane receipt refused request (HTTP %d)", response.StatusCode)
	}
	encoded, err := io.ReadAll(io.LimitReader(response.Body, (8<<10)+1))
	if err != nil || len(encoded) > 8<<10 {
		return BrowserPaneReceipt{}, errors.New("Device Control pane receipt response exceeded limit")
	}
	var result BrowserPaneReceipt
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return BrowserPaneReceipt{}, errors.New("Device Control pane receipt response invalid")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return BrowserPaneReceipt{}, errors.New("Device Control pane receipt response has trailing data")
	}
	if result.SessionID != sessionID || result.Role != role || strings.TrimSpace(result.Receipt) == "" || (!notAfter.IsZero() && (result.ExpiresAt.IsZero() || result.ExpiresAt.After(notAfter))) {
		return BrowserPaneReceipt{}, errors.New("Device Control pane receipt response binding mismatch")
	}
	return result, nil
}

func (c *DiscoveredBrowserPaneReceiptIssuer) ListBrowserPaneSessions(ctx context.Context, runID uuid.UUID, grant, profileID string) ([]BrowserPaneSession, error) {
	if c == nil || c.Tokens == nil || c.Client == nil || c.ResolveURL == nil {
		return nil, errors.New("Device Control pane session issuer unavailable")
	}
	body, err := json.Marshal(map[string]string{"run_id": runID.String(), "grant_receipt": grant, "profile_id": profileID})
	if err != nil {
		return nil, errors.New("Device Control pane session request invalid")
	}
	response, err := workspaceipc.PostJSON(ctx, c.private, c.Client, c.ResolveURL, c.Tokens.Token, "/api/v1/browser/internal/pane-stream-receipts/list", body)
	if err != nil {
		return nil, errors.New("Device Control pane session request failed")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("Device Control pane session list refused (HTTP %d)", response.StatusCode)
	}
	encoded, err := io.ReadAll(io.LimitReader(response.Body, (16<<10)+1))
	if err != nil || len(encoded) > 16<<10 {
		return nil, errors.New("Device Control pane session list exceeded limit")
	}
	var result struct {
		Sessions []BrowserPaneSession `json:"sessions"`
	}
	dec := json.NewDecoder(bytes.NewReader(encoded))
	dec.DisallowUnknownFields()
	if dec.Decode(&result) != nil {
		return nil, errors.New("Device Control pane session list invalid")
	}
	var trailing any
	if dec.Decode(&trailing) != io.EOF {
		return nil, errors.New("Device Control pane session list has trailing data")
	}
	if len(result.Sessions) > 64 {
		return nil, errors.New("Device Control pane session list exceeded count")
	}
	for index, session := range result.Sessions {
		result.Sessions[index].ExclusiveControl = response.Header.Get("Vrooli-Browser-Exclusive-Control") == "1"
		if strings.TrimSpace(session.SessionID) == "" || strings.TrimSpace(session.Mode) == "" {
			return nil, errors.New("Device Control pane session binding invalid")
		}
	}
	return result.Sessions, nil
}

type panePairing struct {
	SessionID string    `json:"session_id,omitempty"`
	Code      string    `json:"pairing_code"`
	Origin    string    `json:"bridge_origin"`
	ExpiresAt time.Time `json:"expires_at"`
}

var errNoPendingPairing = errors.New("no pending selected-tab pairing")

func (c *DiscoveredBrowserPaneReceiptIssuer) PairBrowserPane(ctx context.Context, runID uuid.UUID, grant, profile, token string, dedicated bool, owner string) (panePairing, error) {
	unavailable := errors.New("Device Control pane pairing unavailable")
	if c == nil || c.Tokens == nil || c.Client == nil || c.ResolveURL == nil {
		return panePairing{}, unavailable
	}
	if strings.TrimSpace(owner) == "" {
		return panePairing{}, errors.New("Device Control pane pairing requires a verified owner")
	}
	body, err := json.Marshal(map[string]any{"run_id": runID.String(), "grant_receipt": grant, "profile_id": profile, "identity_token": token, "dedicated_agent_tab": dedicated, "owner_subject": owner})
	if err != nil {
		return panePairing{}, unavailable
	}
	response, err := workspaceipc.PostJSON(ctx, c.private, c.Client, c.ResolveURL, c.Tokens.Token, "/api/v1/browser/internal/pane-stream-receipts/pair", body)
	if err != nil {
		return panePairing{}, unavailable
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusConflict {
		return panePairing{}, errNoPendingPairing
	}
	if response.StatusCode != http.StatusOK {
		return panePairing{}, unavailable
	}
	var result panePairing
	data, err := io.ReadAll(io.LimitReader(response.Body, 4097))
	if err != nil || len(data) > 4096 || json.Unmarshal(data, &result) != nil || result.Code == "" || result.Origin == "" || !result.ExpiresAt.After(time.Now()) {
		return panePairing{}, unavailable
	}
	return result, nil
}
