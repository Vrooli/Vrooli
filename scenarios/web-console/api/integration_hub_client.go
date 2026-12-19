package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/browserbase"
	"github.com/vrooli/api-core/hostedsearch"
	"github.com/vrooli/cli-core/keycatalog"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	commonv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
)

const consoleKeyID = "web-console-openrouter"

// A redirect must never receive the owner's assertion, setup code or key.
func hubHTTPClient(base *http.Client) *http.Client {
	client := *base
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client.Timeout = 15 * time.Second
	return &client
}

func (s *Server) hubAvailable() bool {
	return s != nil && keycatalog.SecureBase(s.integrationHubURL)
}

func (s *Server) hubClient() (commonv1connect.ConnectionServiceClient, error) {
	if !s.hubAvailable() {
		return nil, errors.New("integration hub unavailable")
	}
	return commonv1connect.NewConnectionServiceClient(hubHTTPClient(http.DefaultClient), s.integrationHubURL), nil
}

func (s *Server) listHubConnections(ctx context.Context, source *http.Request) ([]*commonv1.Connection, error) {
	client, err := s.hubClient()
	if err != nil {
		return nil, err
	}
	request := connect.NewRequest(&commonv1.ListConnectionsRequest{})
	if err := s.applyOwnerHeaders(ctx, source, "integration-hub", request.Header()); err != nil {
		return nil, err
	}
	response, err := client.ListConnections(ctx, request)
	if err != nil {
		return nil, err
	}
	return response.Msg.GetConnections(), nil
}

// The Account form owns exactly one connection. Each submission is a new
// operation. Reusing a constant receipt would silently ignore later edits.
func (s *Server) consoleKeyRequest(ctx context.Context, source *http.Request, value string) (*connect.Request[commonv1.ConnectionMutationRequest], error) {
	req := connect.NewRequest(&commonv1.ConnectionMutationRequest{ConnectionId: consoleKeyID, ConnectorId: webConsoleOpenRouterConnector, CredentialValue: value})
	if err := s.applyOwnerHeaders(ctx, source, "integration-hub", req.Header()); err != nil {
		return nil, err
	}
	return req, nil
}

func (s *Server) createHubConnection(ctx context.Context, source *http.Request, value string) error {
	client, err := s.hubClient()
	if err != nil {
		return err
	}
	request, err := s.consoleKeyRequest(ctx, source, value)
	if err != nil {
		return err
	}
	request.Msg.DisplayName = "OpenRouter API credential"
	if _, err = client.CreateConnection(ctx, request); connect.CodeOf(err) != connect.CodeAlreadyExists {
		return err
	}
	rotated, err := s.consoleKeyRequest(ctx, source, value)
	if err != nil {
		return err
	}
	_, err = client.RotateConnection(ctx, rotated)
	return err
}

func (s *Server) deleteHubConnection(ctx context.Context, source *http.Request) error {
	client, err := s.hubClient()
	if err != nil {
		return err
	}
	request, err := s.consoleKeyRequest(ctx, source, "")
	if err != nil {
		return err
	}
	_, err = client.DeleteConnection(ctx, request)
	return err
}

type providerTarget struct {
	ID        string `json:"id"`
	Connector string `json:"connector"`
}

type providerObservation struct {
	State     string    `json:"state"`
	CheckedAt time.Time `json:"checked_at"`
}

// Hub independently checks identity, ownership, connector and key version.
// Only a fixed endpoint and non-secret state cross the browser boundary.
func (s *Server) checkHubProvider(source *http.Request, target providerTarget) (providerObservation, error) {
	var out providerObservation
	if !s.hubAvailable() {
		return out, errors.New("integration hub unavailable")
	}
	body, err := json.Marshal(target)
	if err != nil {
		return out, err
	}
	req, err := http.NewRequestWithContext(source.Context(), http.MethodPost, strings.TrimRight(s.integrationHubURL, "/")+"/api/v1/integrations/provider-checks", bytes.NewReader(body))
	if err != nil {
		return out, errors.New("invalid Hub configuration")
	}
	req.Header.Set("Content-Type", "application/json")
	if err := s.applyOwnerHeaders(source.Context(), source, "integration-hub", req.Header); err != nil {
		return out, err
	}
	resp, err := hubHTTPClient(http.DefaultClient).Do(req)
	if err != nil {
		return out, errors.New("Hub unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return out, connect.NewError(connect.CodeNotFound, errors.New("connection not found"))
	}
	if resp.StatusCode != http.StatusOK {
		return out, errors.New("Hub check unavailable")
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
	if err != nil || len(raw) > 4096 || json.Unmarshal(raw, &out) != nil || out.CheckedAt.IsZero() {
		return providerObservation{}, errors.New("invalid Hub result")
	}
	switch out.State {
	case "accepted", "rejected", "permission_denied", "rate_limited", "billing_required", "quota_exhausted", "unavailable", "unexpected_response":
		return out, nil
	default:
		return providerObservation{}, errors.New("unknown Hub result")
	}
}

func (s *Server) providerCheckHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !webConsoleSameOrigin(w, r) {
		return
	}
	if !s.hubAvailable() || !s.hubOwnerPresent(r) {
		writeRequestCatalogError(w, r, "credentials.test", "permission_denied", "Sign in to check a provider")
		return
	}
	var target providerTarget
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&target) != nil || dec.Decode(new(any)) != io.EOF || strings.TrimSpace(target.ID) == "" {
		writeRequestCatalogError(w, r, "credentials.test", "invalid_argument", "Expected a connection and provider")
		return
	}
	if _, ok := keycatalog.CheckFor(target.Connector); !ok {
		writeRequestCatalogError(w, r, "credentials.test", "invalid_argument", "Provider check unavailable")
		return
	}
	result, err := s.checkHubProvider(r, target)
	if err != nil {
		writeRequestCatalogFailure(w, r, "credentials.test", "credential_operation_failed", "Provider check unavailable", err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// keyActionHandler keeps Hub as the only authority. Create never overwrites,
// and every change to an existing key requires both its ID and connector.
func (s *Server) keyActionHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !webConsoleSameOrigin(w, r) {
		return
	}
	const operation = "credentials.provision"
	if !s.hubAvailable() || !s.hubOwnerPresent(r) {
		writeRequestCatalogError(w, r, operation, "permission_denied", "Sign in to manage connections")
		return
	}
	var in struct {
		providerTarget
		Action string `json:"action"`
		Value  string `json:"value"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	invalid := func() { writeRequestCatalogError(w, r, operation, "invalid_argument", "Invalid key operation") }
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
		invalid()
		return
	}
	spec, ok := keycatalog.Lookup(in.Connector)
	if !ok || (spec.ID == "browserbase" && in.Action == "create" && !(browserbase.Request{ConnectionID: in.ID}).Valid()) || strings.TrimSpace(in.ID) == "" || in.ID != strings.TrimSpace(in.ID) || len(in.ID) > 256 || (in.ID == consoleKeyID && spec.ID != webConsoleOpenRouterConnector) {
		invalid()
		return
	}
	client, err := s.hubClient()
	if err != nil {
		writeRequestCatalogError(w, r, operation, "credential_authority_unavailable", "Hub unavailable")
		return
	}
	req := connect.NewRequest(&commonv1.ConnectionMutationRequest{ConnectionId: in.ID, ConnectorId: spec.ID})
	if err := s.applyOwnerHeaders(r.Context(), r, "integration-hub", req.Header()); err != nil {
		writeRequestCatalogError(w, r, operation, "permission_denied", "Verified owner access required")
		return
	}
	switch in.Action {
	case "create", "rotate":
		if strings.TrimSpace(in.Value) == "" {
			invalid()
			return
		}
		req.Msg.CredentialValue = strings.TrimSpace(in.Value)
		if in.Action == "create" {
			req.Msg.DisplayName = spec.Name + " · " + in.ID
			_, err = client.CreateConnection(r.Context(), req)
		} else {
			_, err = client.RotateConnection(r.Context(), req)
		}
	case "enable-search", "disable-search", "enable-browserbase", "disable-browserbase":
		_, searchable := hostedsearch.KeyEnv(spec.ID)
		switch {
		case searchable && (in.Action == "enable-search" || in.Action == "disable-search") && in.Value == "":
			req.Msg.BindingScenarioSlug = "web-search"
			req.Msg.BindingContext = "live-search"
		case spec.ID == "browserbase" && (in.Action == "enable-browserbase" || in.Action == "disable-browserbase") && in.Value == "":
			req.Msg.BindingScenarioSlug = browserbase.Scenario
			req.Msg.BindingContext = browserbase.Binding
		default:
			invalid()
			return
		}
		req.Msg.RequiredScopes = []string{spec.Scope}
		if in.Action == "enable-search" || in.Action == "enable-browserbase" {
			_, err = client.BindConnection(r.Context(), req)
		} else {
			_, err = client.UnbindConnection(r.Context(), req)
		}
	case "probe", "delete":
		if in.Value != "" {
			invalid()
			return
		}
		if in.Action == "probe" {
			_, err = client.ProbeConnection(r.Context(), req)
		} else {
			_, err = client.DeleteConnection(r.Context(), req)
		}
	default:
		invalid()
		return
	}
	if connect.CodeOf(err) == connect.CodeAlreadyExists {
		writeJSON(w, http.StatusConflict, map[string]string{"code": "already_exists", "message": "Connection ID already exists"})
		return
	}
	if err != nil {
		writeRequestCatalogFailure(w, r, operation, "credential_operation_failed", "Key operation failed", errors.New("Hub rejected key operation"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
