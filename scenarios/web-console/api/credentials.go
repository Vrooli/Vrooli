package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/ai-provider-go/openai"
	"github.com/vrooli/api-core/browserbase"
	"github.com/vrooli/api-core/hostedsearch"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/cli-core/keycatalog"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	lpbsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

const (
	webConsoleSubscriptionIdentity = credentialclient.SubscriptionIdentity
	webConsoleSubscriptionField    = credentialclient.SubscriptionField
	webConsoleOpenRouterIdentity   = "vrooli/openrouter"
	webConsoleOpenRouterField      = "api-key"
	webConsoleOpenRouterConnector  = "openrouter"
)

type credentialProvisionRequest struct {
	Identity string `json:"identity"`
	Field    string `json:"field"`
	Value    string `json:"value"`
}

type connectionMetadata struct {
	ConnectorID       string   `json:"connector_id,omitempty"`
	ProviderCheck     string   `json:"provider_check,omitempty"`
	ProviderState     string   `json:"provider_state,omitempty"`
	ProviderCheckedAt string   `json:"provider_checked_at,omitempty"`
	ID                string   `json:"id"`
	Provider          string   `json:"provider"`
	ConnectionName    string   `json:"connection_name"`
	Status            string   `json:"status"`
	AccountLabel      string   `json:"account_label,omitempty"`
	Scopes            []string `json:"scopes,omitempty"`
	Bindings          []string `json:"bindings,omitempty"`
	LastVerifiedAt    string   `json:"last_verified_at,omitempty"`
	Freshness         string   `json:"freshness,omitempty"`
	NextAction        string   `json:"next_action,omitempty"`
	SupportedActions  []string `json:"supported_actions,omitempty"`
}

// connectionsHandler projects credential-authority status into the
// provider-neutral connected-account view. It never returns a credential
// value, fingerprint, or other derived secret material.
func (s *Server) connectionsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !webConsoleSameOrigin(w, r) {
		return
	}
	if s == nil {
		writeRequestCatalogError(w, r, "credentials.connections", "credential_authority_unavailable", "Connection authority is unavailable")
		return
	}
	if strings.TrimSpace(s.integrationHubURL) != "" {
		if !s.hubOwnerPresent(r) {
			writeRequestCatalogError(w, r, "credentials.connections", "permission_denied", "Sign in to manage connections")
			return
		}
		connections, err := s.listHubConnections(r.Context(), r)
		if connect.CodeOf(err) == connect.CodeUnauthenticated || connect.CodeOf(err) == connect.CodePermissionDenied {
			writeRequestCatalogError(w, r, "credentials.connections", "permission_denied", "Owner access required")
			return
		}
		if err != nil {
			writeRequestCatalogFailure(w, r, "credentials.connections", "credential_operation_failed", "Connection status is temporarily unavailable", err)
			return
		}
		projected := make([]connectionMetadata, 0, len(connections))
		for _, connection := range connections {
			projected = append(projected, projectHubConnection(connection))
		}
		writeJSON(w, http.StatusOK, map[string]any{"connections": projected, "key_connectors": keycatalog.All()})
		return
	}
	if s.credentialClient == nil {
		writeRequestCatalogError(w, r, "credentials.connections", "credential_authority_unavailable", "Connection authority is unavailable")
		return
	}
	status, err := s.credentialClient.Status(r.Context(), webConsoleOpenRouterIdentity, webConsoleOpenRouterField)
	if err != nil {
		writeRequestCatalogFailure(w, r, "credentials.connections", "credential_operation_failed", "Connection status is temporarily unavailable", err)
		return
	}
	if !status.Configured && status.ProviderState == "unavailable" {
		// Do not turn an authority outage into a misleading empty state, and do
		// not return provider diagnostics to the browser.
		writeRequestCatalogError(w, r, "credentials.connections", "credential_operation_failed", "Connection status is temporarily unavailable")
		return
	}
	connections := []connectionMetadata{}
	if status.Configured {
		connections = append(connections, connectionMetadata{
			ID:               webConsoleOpenRouterIdentity,
			Provider:         "OpenRouter",
			ConnectionName:   "OpenRouter API credential",
			Status:           "connected",
			Bindings:         []string{"ai-command-generation"},
			NextAction:       "Manage this credential in Account settings.",
			SupportedActions: []string{"test", "delete"},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"connections": connections})
}

func projectHubConnection(connection *commonv1.Connection) connectionMetadata {
	if connection == nil {
		return connectionMetadata{}
	}
	searchBound, browserBound := false, false
	bindings := make([]string, 0, len(connection.GetBindings()))
	for _, binding := range connection.GetBindings() {
		if slug := strings.TrimSpace(binding.GetScenarioSlug()); slug != "" {
			if slug == "web-search" && binding.GetContext() == "live-search" {
				searchBound = true
			}
			if slug == browserbase.Scenario && binding.GetContext() == browserbase.Binding {
				browserBound = true
			}
			bindings = append(bindings, slug)
		}
	}
	scopes := make([]string, 0, len(connection.GetScopes()))
	for _, scope := range connection.GetScopes() {
		if name := strings.TrimSpace(scope.GetName()); name != "" {
			scopes = append(scopes, name)
		}
	}
	var actions []string
	_, searchable := hostedsearch.KeyEnv(connection.GetConnectorId())
	if _, managed := keycatalog.Lookup(connection.GetConnectorId()); managed {
		for _, action := range connection.GetSupportedActions() {
			switch action {
			case commonv1.ConnectionActionKind_CONNECTION_ACTION_KIND_BIND:
				if connection.GetConnectorId() == "browserbase" && !browserBound && connection.GetStatus() == commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED {
					actions = append(actions, "enable-browserbase")
				}
				if searchable && !searchBound && connection.GetStatus() == commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED {
					actions = append(actions, "enable-search")
				}
			case commonv1.ConnectionActionKind_CONNECTION_ACTION_KIND_UNBIND:
				if connection.GetConnectorId() == "browserbase" && browserBound {
					actions = append(actions, "disable-browserbase")
				}
				if searchable && searchBound {
					actions = append(actions, "disable-search")
				}
			case commonv1.ConnectionActionKind_CONNECTION_ACTION_KIND_DELETE:
				actions = append(actions, "delete")
			case commonv1.ConnectionActionKind_CONNECTION_ACTION_KIND_ROTATE:
				actions = append(actions, "rotate")
			case commonv1.ConnectionActionKind_CONNECTION_ACTION_KIND_TEST:
				actions = append(actions, "probe")
			}
		}
	}
	var check, state string
	if spec, ok := keycatalog.CheckFor(connection.GetConnectorId()); ok && connection.GetStatus() == commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED {
		check = spec.URL
		state = strings.TrimPrefix(connection.GetReasonCode(), "provider_")
		if state == "" {
			state = "unchecked"
		}
	}
	return connectionMetadata{
		ConnectorID: connection.GetConnectorId(), ProviderCheck: check, ProviderState: state,
		ID: connection.GetId(), Provider: connection.GetConnectorName(), ConnectionName: connection.GetDisplayName(), AccountLabel: connection.GetAccountLabel(),
		Status: projectHubStatus(connection.GetStatus()), Scopes: scopes, Bindings: bindings,
		LastVerifiedAt: connection.GetLastVerifiedAt(), Freshness: connection.GetFreshness(), NextAction: connection.GetNextAction(), SupportedActions: actions,
		ProviderCheckedAt: connection.GetProviderCheckedAt(),
	}
}

func projectHubStatus(status commonv1.ConnectionStatus) string {
	switch status {
	case commonv1.ConnectionStatus_CONNECTION_STATUS_UNSPECIFIED,
		commonv1.ConnectionStatus_CONNECTION_STATUS_UNKNOWN:
		return "unknown"
	case commonv1.ConnectionStatus_CONNECTION_STATUS_NEEDS_REAUTHORIZATION,
		commonv1.ConnectionStatus_CONNECTION_STATUS_EXPIRED,
		commonv1.ConnectionStatus_CONNECTION_STATUS_INSUFFICIENT_SCOPE,
		commonv1.ConnectionStatus_CONNECTION_STATUS_PROVIDER_OUTAGE,
		commonv1.ConnectionStatus_CONNECTION_STATUS_PROVIDER_UNAVAILABLE:
		return "needs_attention"
	default:
		return strings.ToLower(strings.TrimPrefix(status.String(), "CONNECTION_STATUS_"))
	}
}

func delegatedHubRequest(r *http.Request) bool {
	return provenance.FromContext(r.Context()).IsAgent() || r.Header.Get(cliutil.HeaderAgentIdentityToken) != "" || r.Header.Get(cliutil.HeaderAgentOperationToken) != ""
}

func hubIdentityPresent(r *http.Request) bool {
	if r == nil || delegatedHubRequest(r) {
		return false
	}
	return strings.TrimSpace(r.Header.Get("Cf-Access-Jwt-Assertion")) != "" || strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.Header.Get("Authorization"))), "bearer ")
}

// credentialProvisionHandler is deliberately metadata-only on output. The
// authority is the only durable secret store; the browser receives status,
// never a value or a derived representation of one.
func (s *Server) credentialProvisionHandler(w http.ResponseWriter, r *http.Request) {
	if !webConsoleSameOrigin(w, r) {
		return
	}
	if s == nil {
		writeRequestCatalogError(w, r, "credentials.provision", "credential_authority_unavailable", "Credential authority is unavailable")
		return
	}
	var request credentialProvisionRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&request); err != nil {
		writeRequestBodyError(w, r, "credentials.provision", err)
		return
	}
	if strings.TrimSpace(request.Identity) == "" || strings.TrimSpace(request.Field) == "" || strings.TrimSpace(request.Value) == "" {
		writeRequestCatalogError(w, r, "credentials.provision", "invalid_argument", "Identity, field, and value are required")
		return
	}
	if strings.TrimSpace(s.integrationHubURL) != "" && strings.TrimSpace(request.Identity) == webConsoleOpenRouterIdentity && strings.TrimSpace(request.Field) == webConsoleOpenRouterField {
		if !s.hubOwnerPresent(r) {
			writeRequestCatalogError(w, r, "credentials.provision", "permission_denied", "Sign in to manage connections")
			return
		}
		if err := s.createHubConnection(r.Context(), r, request.Value); err != nil {
			writeRequestCatalogFailure(w, r, "credentials.provision", "credential_operation_failed", "Credential could not be stored", err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"identity": request.Identity, "field": request.Field, "configured": true})
		return
	}
	if s.credentialClient == nil {
		writeRequestCatalogError(w, r, "credentials.provision", "credential_authority_unavailable", "Credential authority is unavailable")
		return
	}
	refs, err := s.credentialClient.List(r.Context())
	if err != nil {
		writeRequestCatalogFailure(w, r, "credentials.provision", "credential_operation_failed", "Credential inventory is temporarily unavailable", err)
		return
	}
	declared := false
	for _, ref := range refs {
		if ref.LogicalID == strings.TrimSpace(request.Identity) && ref.Field == strings.TrimSpace(request.Field) {
			declared = true
			break
		}
	}
	if !declared {
		writeRequestCatalogError(w, r, "credentials.provision", "permission_denied", "Credential is not declared by Web Console")
		return
	}
	response, err := s.credentialClient.Provision(r.Context(), credentialclient.ProvisionRequest{
		Identity: strings.TrimSpace(request.Identity), Field: strings.TrimSpace(request.Field), Value: request.Value,
	})
	if err != nil {
		writeRequestCatalogFailure(w, r, "credentials.provision", "credential_operation_failed", "Credential could not be stored", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"identity": response.Identity, "field": response.Field, "configured": true})
}

func (s *Server) credentialDeleteHandler(w http.ResponseWriter, r *http.Request) {
	if !webConsoleSameOrigin(w, r) {
		return
	}
	if s == nil {
		writeRequestCatalogError(w, r, "credentials.delete", "credential_authority_unavailable", "Credential authority is unavailable")
		return
	}
	var request credentialProvisionRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&request); err != nil {
		writeRequestBodyError(w, r, "credentials.delete", err)
		return
	}
	if strings.TrimSpace(request.Identity) == "" || strings.TrimSpace(request.Field) == "" {
		writeRequestCatalogError(w, r, "credentials.delete", "invalid_argument", "Identity and field are required")
		return
	}
	if strings.TrimSpace(s.integrationHubURL) != "" && strings.TrimSpace(request.Identity) == webConsoleOpenRouterIdentity && strings.TrimSpace(request.Field) == webConsoleOpenRouterField {
		if !s.hubOwnerPresent(r) {
			writeRequestCatalogError(w, r, "credentials.delete", "permission_denied", "Sign in to manage connections")
			return
		}
		if err := s.deleteHubConnection(r.Context(), r); err != nil && connect.CodeOf(err) != connect.CodeNotFound {
			writeRequestCatalogFailure(w, r, "credentials.delete", "credential_operation_failed", "Credential could not be removed", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if s.credentialClient == nil {
		writeRequestCatalogError(w, r, "credentials.delete", "credential_authority_unavailable", "Credential authority is unavailable")
		return
	}
	refs, err := s.credentialClient.List(r.Context())
	if err != nil {
		writeRequestCatalogFailure(w, r, "credentials.delete", "credential_operation_failed", "Credential inventory is temporarily unavailable", err)
		return
	}
	declared := false
	for _, ref := range refs {
		if ref.LogicalID == strings.TrimSpace(request.Identity) && ref.Field == strings.TrimSpace(request.Field) {
			declared = true
			break
		}
	}
	if !declared {
		writeRequestCatalogError(w, r, "credentials.delete", "permission_denied", "Credential is not declared by Web Console")
		return
	}
	if err := s.credentialClient.Delete(r.Context(), strings.TrimSpace(request.Identity), strings.TrimSpace(request.Field)); err != nil {
		writeRequestCatalogFailure(w, r, "credentials.delete", "credential_operation_failed", "Credential could not be removed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) credentialTestHandler(w http.ResponseWriter, r *http.Request) {
	if !webConsoleSameOrigin(w, r) {
		return
	}
	if s == nil {
		writeRequestCatalogError(w, r, "credentials.test", "credential_authority_unavailable", "Credential authority is unavailable")
		return
	}
	if strings.TrimSpace(s.integrationHubURL) != "" {
		if !s.hubOwnerPresent(r) {
			writeRequestCatalogError(w, r, "credentials.test", "permission_denied", "Sign in to manage connections")
			return
		}
		observation, probeErr := s.checkHubProvider(r, providerTarget{ID: consoleKeyID, Connector: webConsoleOpenRouterConnector})
		if probeErr != nil {
			if connect.CodeOf(probeErr) == connect.CodeNotFound {
				writeJSON(w, http.StatusNotFound, map[string]any{"valid": false, "source": "none", "checked_at": time.Now().UTC()})
				return
			}
			logRequestCatalogFailure(r, "credentials.test", "credential_operation_failed", http.StatusBadGateway, false, probeErr)
			writeJSON(w, http.StatusBadGateway, map[string]any{"valid": false, "source": "integration_hub", "checked_at": time.Now().UTC()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"valid": observation.State == "accepted", "source": "integration_hub", "checked_at": observation.CheckedAt, "state": observation.State})
		return
	}
	if s.credentialClient == nil {
		writeRequestCatalogError(w, r, "credentials.test", "credential_authority_unavailable", "Credential authority is unavailable")
		return
	}
	key, err := s.credentialClient.Resolve(r.Context(), webConsoleOpenRouterIdentity, webConsoleOpenRouterField)
	if err != nil {
		if connect.CodeOf(err) == connect.CodeNotFound {
			writeJSON(w, http.StatusNotFound, map[string]any{"valid": false, "source": "none", "checked_at": time.Now().UTC()})
			return
		}
		writeRequestCatalogFailure(w, r, "credentials.test", "credential_operation_failed", "Credential status could not be verified", err)
		return
	}
	if strings.TrimSpace(key) == "" {
		writeJSON(w, http.StatusNotFound, map[string]any{"valid": false, "source": "none", "checked_at": time.Now().UTC()})
		return
	}
	requestCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err := probeOpenRouterKey(requestCtx, key, http.DefaultClient, "https://openrouter.ai/api/v1"); err != nil {
		logRequestCatalogFailure(r, "credentials.test", "target_provider_failed", http.StatusBadGateway, false, err)
		writeJSON(w, http.StatusBadGateway, map[string]any{"valid": false, "source": "credential_authority", "checked_at": time.Now().UTC()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true, "source": "credential_authority", "checked_at": time.Now().UTC()})
}

func probeOpenRouterKey(ctx context.Context, key string, client openai.HTTPClient, baseURL string) error {
	provider := openai.New(openai.Config{ProviderName: "openrouter", BaseURL: baseURL, APIKey: key, HTTPClient: client})
	_, err := provider.ListModels(ctx)
	return err
}

func webConsoleSameOrigin(w http.ResponseWriter, r *http.Request) bool {
	if isWebConsoleSameOrigin(r) {
		return true
	}
	writeRequestCatalogError(w, r, "request.same_origin", "permission_denied", "A same-origin request is required")
	return false
}

func isWebConsoleSameOrigin(r *http.Request) bool {
	peer := strings.TrimSpace(r.RemoteAddr)
	if host, _, err := net.SplitHostPort(peer); err == nil {
		peer = host
	} else {
		peer = strings.Trim(peer, "[]")
	}
	loopback := false
	if ip := net.ParseIP(peer); ip != nil {
		loopback = ip.IsLoopback()
	}

	// The UI server is a same-origin reverse proxy. At the API hop, Host names
	// the API port while Origin names the UI authority; the proxy preserves the
	// browser-facing authority in X-Forwarded-Host. Trust that header only on a
	// loopback hop, where it was supplied by our own colocated UI server.
	authority := strings.TrimSpace(r.Host)
	if loopback {
		if forwarded := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); forwarded != "" && !strings.ContainsAny(forwarded, ",/\\") {
			authority = forwarded
		}
	}
	rawOrigin := strings.TrimSpace(r.Header.Get("Origin"))
	if rawOrigin == "" {
		return loopback
	}
	origin, err := url.Parse(rawOrigin)
	if err != nil || (origin.Scheme != "http" && origin.Scheme != "https") || origin.Host == "" || origin.User != nil || origin.Host != authority || origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" {
		return false
	}
	return true
}

func (s *Server) subscriptionSessionModule() *monetization.SessionModule {
	if s == nil {
		return monetization.NewSessionModule(nil, webConsoleSubscriptionIdentity, webConsoleSubscriptionField)
	}
	module := monetization.NewSessionModule(s.credentialClient, webConsoleSubscriptionIdentity, webConsoleSubscriptionField)
	module.Resolver = s.subscriptionResolver
	module.OnDelete = func(context.Context) error {
		if s.entitlements != nil {
			return s.entitlements.Clear()
		}
		return nil
	}
	return module
}

// subscriptionMachine is this machine's LPBS customer session. Loopback
// sign-in and hosted approval (account:connect) both install it here; only
// the credential authority ever holds its refresh token.
type subscriptionMachine struct{ s *Server }

// SignedIn is true only when the stored session still refreshes. A revoked or
// expired session counts as signed out so the person can connect again.
func (m subscriptionMachine) SignedIn(ctx context.Context) (bool, error) {
	if m.s == nil || m.s.subscriptionResolver == nil {
		return false, credentialclient.ErrCredentialAuthorityUnavailable
	}
	_, err := m.s.subscriptionResolver.Resolve(ctx)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, credentialclient.ErrCredentialAbsent), errors.Is(err, credentialclient.ErrSubscriptionUnauthorized):
		return false, nil
	}
	return false, err
}

// Connect stores an approved refresh token and rotates it once, which proves
// the grant before the machine reports itself signed in. It never replaces a
// working session.
func (m subscriptionMachine) Connect(ctx context.Context, refreshToken string) error {
	if m.s == nil || m.s.subscriptionResolver == nil {
		return credentialclient.ErrCredentialAuthorityUnavailable
	}
	module := m.s.subscriptionSessionModule()
	err := module.Connect(ctx, refreshToken)
	if errors.Is(err, monetization.ErrSessionConfigured) {
		if on, statusErr := m.SignedIn(ctx); statusErr != nil || on {
			return err
		}
		if err := module.Remove(ctx); err != nil {
			return err
		}
		err = module.Connect(ctx, refreshToken)
	}
	if err != nil {
		return err
	}
	if _, err := m.s.subscriptionResolver.Resolve(ctx); err != nil {
		if errors.Is(err, credentialclient.ErrSubscriptionUnauthorized) {
			_ = module.Remove(ctx)
		}
		return err
	}
	return nil
}

func (m subscriptionMachine) SignOut(ctx context.Context) error { return m.s.signOutSubscription(ctx) }

// signOutSubscription disconnects this machine from the customer account. It
// first revokes the session at LPBS, so a copied refresh token stops working,
// then removes the local credential and every grant derived from it.
func (s *Server) signOutSubscription(ctx context.Context) error {
	s.revokeSubscriptionSession(ctx)
	if err := s.subscriptionSessionModule().Remove(ctx); err != nil {
		return err
	}
	s.backupGrant(ctx, "codex")
	s.backupGrant(ctx, "opencode")
	activePaidCodingSessions.Clear()
	s.clearCodingBackups()
	return nil
}

func (s *Server) subscriptionSignOutHandler(w http.ResponseWriter, r *http.Request) {
	if !webConsoleSameOrigin(w, r) {
		return
	}
	if err := s.signOutSubscription(r.Context()); err != nil {
		writeRequestCatalogFailure(w, r, "auth.subscription_session.remove", "upstream_failed", "Subscription session could not be removed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// revokeSubscriptionSession is best effort: an unreachable issuer must not
// prevent a local sign-out. The session then lapses at its own expiry or can
// be revoked from LPBS Account security.
func (s *Server) revokeSubscriptionSession(ctx context.Context) {
	if s == nil || s.subscriptionResolver == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	base := strings.TrimRight(strings.TrimSpace(s.subscriptionResolver.LPBSBaseURL), "/")
	access, err := s.subscriptionResolver.ResolveAt(ctx, base)
	if err != nil || strings.TrimSpace(access.AccessToken) == "" {
		return
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/auth/logout", nil)
	if err != nil {
		return
	}
	request.Header.Set("Authorization", "Bearer "+access.AccessToken)
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if s.subscriptionResolver.HTTPClient != nil {
		client.Transport = s.subscriptionResolver.HTTPClient.Transport
	}
	if response, err := client.Do(request); err == nil {
		_ = response.Body.Close()
	}
}

// subscriptionAuthorizationURL gives the browser the same LPBS issuer that
// the server-side code exchange uses. This prevents hosted/local issuer drift.
func (s *Server) subscriptionAuthorizationURL(w http.ResponseWriter, r *http.Request) {
	if !webConsoleSameOrigin(w, r) {
		return
	}
	if s == nil || s.subscriptionResolver == nil {
		writeRequestCatalogError(w, r, "subscription_authorization_url", "subscription_authority_unavailable", "Subscription sign-in is temporarily unavailable")
		return
	}
	authority, err := url.Parse(strings.TrimRight(strings.TrimSpace(s.subscriptionResolver.LPBSBaseURL), "/"))
	if err != nil || authority.Host == "" || authority.User != nil || (authority.Scheme != "http" && authority.Scheme != "https") {
		writeRequestCatalogError(w, r, "subscription_authorization_url", "subscription_authority_unavailable", "Subscription sign-in is temporarily unavailable")
		return
	}
	authority.Path = strings.TrimRight(authority.Path, "/") + "/auth/login"
	authority.RawQuery = ""
	authority.Fragment = ""
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"authorization_url": authority.String()})
}

// subscriptionAuthorizationExchange completes the LPBS PKCE callback on the
// server side. The refresh token is persisted by ConsumerSessionResolver in
// credential authority and never crosses back through the browser.
func (s *Server) subscriptionAuthorizationExchange(w http.ResponseWriter, r *http.Request) {
	if !webConsoleSameOrigin(w, r) {
		return
	}
	if s == nil || s.subscriptionResolver == nil {
		writeRequestCatalogError(w, r, "subscription_authorization_exchange", "subscription_authority_unavailable", "Subscription sign-in is temporarily unavailable")
		return
	}
	var request struct {
		Code         string `json:"code"`
		CodeVerifier string `json:"code_verifier"`
		RedirectURI  string `json:"redirect_uri"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&request); err != nil || strings.TrimSpace(request.Code) == "" || strings.TrimSpace(request.CodeVerifier) == "" || strings.TrimSpace(request.RedirectURI) == "" {
		writeRequestCatalogError(w, r, "subscription_authorization_exchange", "invalid_authorization_request", "The sign-in callback is incomplete or invalid")
		return
	}
	access, err := s.subscriptionResolver.CompleteAuthorizationCode(r.Context(), s.subscriptionResolver.LPBSBaseURL, "web-console", request.RedirectURI, request.Code, credentialclient.PKCEChallenge{Verifier: request.CodeVerifier})
	if err != nil {
		if errors.Is(err, credentialclient.ErrSubscriptionUnauthorized) {
			writeRequestCatalogError(w, r, "subscription_authorization_exchange", "subscription_authorization_rejected", "The subscription authority rejected sign-in")
		} else {
			writeRequestCatalogFailure(w, r, "subscription_authorization_exchange", "subscription_authorization_failed", "The subscription authority could not complete sign-in", err)
		}
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"access_token": access.AccessToken, "expires_at": access.ExpiresAt.UTC().Format(time.RFC3339)})
}

// subscriptionAccessTokenHandler reacquires a short-lived browser bearer from
// the server-owned refresh credential. The browser keeps the result in memory
// only; the refresh credential never crosses this response.
func (s *Server) subscriptionAccessTokenHandler(w http.ResponseWriter, r *http.Request) {
	if !webConsoleSameOrigin(w, r) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if s == nil || s.subscriptionResolver == nil {
		writeRequestCatalogError(w, r, "subscription_access_token", "subscription_authority_unavailable", "Subscription sign-in is temporarily unavailable")
		return
	}
	access, err := s.subscriptionResolver.Resolve(r.Context())
	if err != nil || strings.TrimSpace(access.AccessToken) == "" {
		if errors.Is(err, credentialclient.ErrCredentialAbsent) || errors.Is(err, credentialclient.ErrSubscriptionUnauthorized) {
			writeRequestCatalogError(w, r, "subscription_access_token", "subscription_sign_in_required", "A subscription sign-in is required")
		} else {
			if err == nil {
				err = errors.New("subscription resolver returned an empty access token")
			}
			writeRequestCatalogFailure(w, r, "subscription_access_token", "subscription_authority_unavailable", "Subscription sign-in is temporarily unavailable", err)
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": access.AccessToken,
		"expires_at":   access.ExpiresAt.UTC().Format(time.RFC3339),
	})
}

func (s *Server) subscriptionSummaryHandler(w http.ResponseWriter, r *http.Request) {
	if !webConsoleSameOrigin(w, r) {
		return
	}
	if s == nil || s.subscriptionResolver == nil || s.entitlements == nil {
		writeRequestCatalogError(w, r, "subscription.summary", "subscription_authority_unavailable", "Subscription authority is temporarily unavailable")
		return
	}
	access, err := s.subscriptionResolver.Resolve(r.Context())
	if err != nil {
		if errors.Is(err, credentialclient.ErrCredentialAbsent) || errors.Is(err, credentialclient.ErrSubscriptionUnauthorized) {
			writeRequestCatalogError(w, r, "subscription.summary", "subscription_sign_in_required", "A subscription sign-in is required")
		} else {
			writeRequestCatalogFailure(w, r, "subscription.summary", "subscription_authority_unavailable", "Subscription authority is temporarily unavailable", err)
		}
		return
	}
	identity, err := s.subscriptionResolver.ResolveIdentityAt(r.Context(), s.subscriptionResolver.LPBSBaseURL, access.AccessToken)
	if err != nil {
		writeRequestCatalogFailure(w, r, "subscription.summary", "subscription_authority_unavailable", "Subscription authority is temporarily unavailable", err)
		return
	}
	lease, err := s.entitlements.GetWithAccess(r.Context(), identity, access.AccessToken)
	if err != nil {
		writeRequestCatalogFailure(w, r, "subscription.summary", "subscription_authority_unavailable", "Subscription authority is temporarily unavailable", err)
		return
	}
	snapshot := monetization.SnapshotFromLease(lease, time.Now().UTC())
	writeJSON(w, http.StatusOK, map[string]any{
		"configured": true, "status": snapshot.Status, "plan_tier": snapshot.Tier,
		"credits": snapshot.Credits, "not_after": snapshot.ExpiresAt,
	})
}

// commercialContextHandler is a same-origin, optional projection for bundled
// consumers. LPBS remains the authority: Web Console forwards the caller's
// access token and returns only the typed, presentation-safe response.
func (s *Server) commercialContextHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !webConsoleSameOrigin(w, r) {
		return
	}
	if s == nil || s.subscriptionResolver == nil {
		writeRequestCatalogError(w, r, "commercial_context", "subscription_authority_unavailable", "Commercial context is temporarily unavailable")
		return
	}
	access, err := s.subscriptionResolver.Resolve(r.Context())
	if err != nil || strings.TrimSpace(access.AccessToken) == "" {
		if errors.Is(err, credentialclient.ErrCredentialAbsent) || errors.Is(err, credentialclient.ErrSubscriptionUnauthorized) || (err == nil && strings.TrimSpace(access.AccessToken) == "") {
			writeRequestCatalogError(w, r, "commercial_context", "subscription_sign_in_required", "A subscription sign-in is required")
		} else {
			writeRequestCatalogFailure(w, r, "commercial_context", "subscription_authority_unavailable", "Commercial context is temporarily unavailable", err)
		}
		return
	}
	client := lpbsconnect.NewAccountServiceClient(http.DefaultClient, strings.TrimRight(s.subscriptionResolver.LPBSBaseURL, "/"), connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			req.Header().Set("Authorization", "Bearer "+access.AccessToken)
			return next(ctx, req)
		}
	})))
	var request lpbsv1.CommercialContextRequest
	if placement := strings.TrimSpace(r.URL.Query().Get("placement")); placement != "" {
		request.Placement = placement
	}
	if capability := strings.TrimSpace(r.URL.Query().Get("capability_id")); capability != "" {
		request.CapabilityId = capability
	}
	response, err := client.GetCommercialContext(r.Context(), connect.NewRequest(&request))
	if err != nil {
		writeRequestCatalogFailure(w, r, "commercial_context", "commercial_context_failed", "Commercial context could not be loaded", err)
		return
	}
	body, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(response.Msg)
	if err != nil {
		writeRequestCatalogFailure(w, r, "commercial_context", "internal_error", "Commercial context could not be prepared", err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}
