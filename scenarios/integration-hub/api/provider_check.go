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

	"github.com/vrooli/cli-core/keycatalog"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

// The check is an independent human operation. Ordinary connection reads,
// probes, refreshes and background health checks never contact a provider.
type providerCheck struct {
	State     string    `json:"state"`
	CheckedAt time.Time `json:"checked_at"`
}

type versionedKeyReader interface {
	readKey(context.Context, string, string) (string, error)
}

type providerVerifier struct {
	hub       *Hub
	reader    versionedKeyReader
	transport http.RoundTripper
}

func (v providerVerifier) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "POST required", 405)
		return
	}
	owner, err := v.hub.identity(r.Context())
	if err != nil {
		http.Error(w, "verified owner required", 401)
		return
	}
	var in struct {
		ID        string `json:"id"`
		Connector string `json:"connector"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if !strings.EqualFold(strings.TrimSpace(strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0]), "application/json") || dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || in.ID == "" {
		http.Error(w, "expected connection id and connector", 400)
		return
	}
	check, ok := keycatalog.CheckFor(in.Connector)
	if !ok {
		http.Error(w, "provider check unsupported", 400)
		return
	}
	h := v.hub
	release, ok := h.providerChecks.reserve(w, owner, in.ID)
	if !ok {
		return
	}
	defer release()
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	record, version, key, ok := v.connectionKey(ctx, w, owner, in.ID, in.Connector, false)
	if !ok {
		return
	}
	// Keep the network call outside the shared store lock. A concurrent rotate,
	// revoke or delete must invalidate the observation, never undo the mutation.
	outcome := providerCheck{State: checkProvider(ctx, v.transport, check, in.Connector, key), CheckedAt: h.now().UTC()}
	if r.Context().Err() != nil {
		return
	}
	if err := h.saveProviderCheck(r.Context(), record, version, outcome); err != nil {
		http.Error(w, err.Error(), 409)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(outcome); err != nil {
		return
	}
}

func (h *Hub) saveProviderCheck(ctx context.Context, before ConnectionRecord, version string, result providerCheck) error {
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	current, err := h.authorizedRecord(before.Owner, before.ID)
	if err != nil || current.ConnectorID != before.ConnectorID || current.Status != commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED || current.CredentialAuthorityRef != before.CredentialAuthorityRef {
		return errors.New("connection changed during check")
	}
	status, err := h.credentials.Status(ctx, current.CredentialAuthorityRef, credentialField)
	if err != nil || !status.Configured || status.ProviderState != "available" || status.Version != version {
		return errors.New("stored key changed during check")
	}
	current.ProviderCheck = &result
	current.CredentialVersion = version
	if err := h.persistLocked(current, false, "", ""); err != nil {
		return errors.New("could not save provider check")
	}
	return nil
}

func checkProvider(ctx context.Context, transport http.RoundTripper, spec keycatalog.Verification, id, key string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, spec.URL, nil)
	if err != nil {
		return "unavailable"
	}
	req.Header.Set(spec.Header, spec.Prefix+key)
	req.Header.Set("Accept", "application/json")
	if id == "anthropic" {
		req.Header.Set("anthropic-version", "2023-06-01")
	}
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return "unavailable"
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 401:
		return "rejected"
	case 403:
		return "permission_denied"
	case 402:
		return "billing_required"
	case 429:
		return "rate_limited"
	case 200:
	default:
		return "unavailable"
	}
	const maxBody = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	var body map[string]json.RawMessage
	if err != nil || len(raw) > maxBody || json.Unmarshal(raw, &body) != nil || body["error"] != nil || (body["success"] != nil && !bytes.Equal(body["success"], []byte("true"))) {
		return "unexpected_response"
	}
	value := body[spec.Field]
	if len(value) == 0 {
		return "unexpected_response"
	}
	switch id {
	case "firecrawl":
		var data struct {
			Remaining *float64 `json:"remainingCredits"`
		}
		if json.Unmarshal(value, &data) != nil || data.Remaining == nil || body["success"] == nil {
			return "unexpected_response"
		}
		if *data.Remaining <= 0 {
			return "quota_exhausted"
		}
	case "openrouter":
		var data struct {
			Label     string   `json:"label"`
			Remaining *float64 `json:"limit_remaining"`
		}
		if json.Unmarshal(value, &data) != nil || data.Label == "" {
			return "unexpected_response"
		}
		if data.Remaining != nil && *data.Remaining <= 0 {
			return "quota_exhausted"
		}
	case "tavily":
		var data struct{ Usage, Limit *float64 }
		if json.Unmarshal(value, &data) != nil || data.Usage == nil {
			return "unexpected_response"
		}
		if data.Limit != nil && *data.Limit > 0 && *data.Usage >= *data.Limit {
			return "quota_exhausted"
		}
	case "replicate", "elevenlabs":
		var name string
		if json.Unmarshal(value, &name) != nil || strings.TrimSpace(name) == "" {
			return "unexpected_response"
		}
	default:
		var entries []map[string]json.RawMessage
		if json.Unmarshal(value, &entries) != nil || entries == nil {
			return "unexpected_response"
		}
		for _, entry := range entries {
			if len(entry) == 0 {
				return "unexpected_response"
			}
		}
	}
	return "accepted"
}

func observedProviderState(check *providerCheck, now time.Time) string {
	if check == nil {
		return "unchecked"
	}
	if age := now.Sub(check.CheckedAt); age < 0 || age > 24*time.Hour {
		return "stale"
	}
	return check.State
}

func providerGuidance(check *providerCheck, now time.Time) string {
	state := observedProviderState(check, now)
	switch state {
	case "unchecked":
		return "Provider unchecked · run integration-hub verify"
	case "stale":
		return "Provider check stale · verify again"
	}
	action := map[string]string{
		"accepted":            "Metadata request accepted",
		"rejected":            "Key rejected · rotate the key",
		"permission_denied":   "Access denied · review permissions",
		"rate_limited":        "Rate limited · retry later",
		"quota_exhausted":     "Check provider credits or key limit",
		"billing_required":    "Review billing with provider",
		"unexpected_response": "Unexpected provider response · check provider documentation",
	}[state]
	if action == "" {
		action = "Provider unreachable · retry later"
	}
	return action + " (" + check.CheckedAt.UTC().Format(time.RFC3339) + ")"
}

// A key must be read at the exact version captured under the connection lock.
func (v providerVerifier) connectionKey(ctx context.Context, w http.ResponseWriter, owner, id, connector string, bound bool) (ConnectionRecord, string, string, bool) {
	h := v.hub
	// Capture the version while the owner/id still names this connector. A
	// delete and recreate can reuse the authority address for another provider.
	h.store.mu.Lock()
	record, err := h.authorizedRecord(owner, id)
	var status CredentialStatus
	var statusErr error
	matches := err == nil && record.ConnectorID == connector && record.CredentialAuthorityRef == authorityRef(owner, id)
	if matches && (!bound || searchBound(record)) && record.Status == commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED {
		status, statusErr = h.credentials.Status(ctx, record.CredentialAuthorityRef, credentialField)
	}
	h.store.mu.Unlock()
	if !matches {
		http.Error(w, "connection not found", 404)
		return ConnectionRecord{}, "", "", false
	}
	if bound && !searchBound(record) {
		http.Error(w, "live-search binding required", 403)
		return ConnectionRecord{}, "", "", false
	}
	if record.Status != commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED {
		http.Error(w, "check stored key first", 409)
		return ConnectionRecord{}, "", "", false
	}
	if statusErr != nil || !status.Configured || status.ProviderState != "available" || status.Version == "" {
		http.Error(w, "stored key unavailable", 503)
		return ConnectionRecord{}, "", "", false
	}
	key, err := v.reader.readKey(ctx, record.CredentialAuthorityRef, status.Version)
	if err != nil || key == "" || strings.ContainsAny(key, "\r\n\x00") {
		http.Error(w, "stored key unavailable", 503)
		return ConnectionRecord{}, "", "", false
	}
	return record, status.Version, key, true
}
