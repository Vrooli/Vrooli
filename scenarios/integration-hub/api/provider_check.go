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

type providerCheckInput struct {
	ID        string `json:"id"`
	Connector string `json:"connector"`
}

func (v providerVerifier) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	owner, err := v.hub.identity(r.Context())
	if err != nil {
		http.Error(w, "verified owner required", http.StatusUnauthorized)
		return
	}
	in, err := decodeProviderCheckInput(w, r)
	if err != nil {
		http.Error(w, "expected connection id and connector", http.StatusBadRequest)
		return
	}
	check, ok := keycatalog.CheckFor(in.Connector)
	if !ok {
		http.Error(w, "provider check unsupported", http.StatusBadRequest)
		return
	}
	release, ok := v.hub.providerChecks.reserve(w, owner, in.ID)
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
	h := v.hub
	// Keep the network call outside the shared store lock. A concurrent rotate,
	// revoke or delete must invalidate the observation, never undo the mutation.
	outcome := providerCheck{State: checkProvider(ctx, v.transport, check, key), CheckedAt: h.now().UTC()}
	if r.Context().Err() != nil {
		return
	}
	if err := h.saveProviderCheck(r.Context(), record, version, outcome); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(outcome); err != nil {
		return
	}
}

func decodeProviderCheckInput(w http.ResponseWriter, r *http.Request) (providerCheckInput, error) {
	if !isJSONRequest(r) {
		return providerCheckInput{}, errors.New("content type must be application/json")
	}
	var input providerCheckInput
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || input.ID == "" || input.Connector == "" {
		return providerCheckInput{}, errors.New("invalid provider check request")
	}
	return input, nil
}

func isJSONRequest(r *http.Request) bool {
	mediaType := strings.TrimSpace(strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0])
	return strings.EqualFold(mediaType, "application/json")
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
	if err := h.persistLocked(ctx, current, false, "", ""); err != nil {
		return errors.New("could not save provider check")
	}
	return nil
}

func checkProvider(ctx context.Context, transport http.RoundTripper, spec keycatalog.Verification, key string) string {
	req, err := providerCheckRequest(ctx, spec, key)
	if err != nil {
		return "unavailable"
	}
	client := http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return "unavailable"
	}
	defer resp.Body.Close()
	return providerResponseState(resp, spec)
}

func providerCheckRequest(ctx context.Context, spec keycatalog.Verification, key string) (*http.Request, error) {
	method := spec.Method
	if method == "" {
		method = http.MethodGet
	}
	var body io.Reader
	if spec.Body != "" {
		body = strings.NewReader(spec.Body)
	}
	req, err := http.NewRequestWithContext(ctx, method, spec.URL, body)
	if err != nil {
		return nil, err
	}
	if spec.AuthStyle == keycatalog.AuthBasic {
		req.SetBasicAuth(key, "")
	} else {
		req.Header.Set(spec.Header, spec.Prefix+key)
	}
	req.Header.Set("Accept", "application/json")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	for name, value := range spec.Headers {
		req.Header.Set(name, value)
	}
	return req, nil
}

func providerResponseState(resp *http.Response, spec keycatalog.Verification) string {
	if state := providerHTTPState(resp.StatusCode); state != "" {
		return state
	}
	raw, ok := readProviderResponse(resp.Body)
	if !ok {
		return "unexpected_response"
	}
	if spec.Field == "$items" {
		return providerItemsState(raw)
	}
	var body map[string]json.RawMessage
	if json.Unmarshal(raw, &body) != nil {
		return "unexpected_response"
	}
	if spec.State == keycatalog.ResponseSlackAuth {
		return slackAuthState(body)
	}
	if !validProviderEnvelope(body) {
		return "unexpected_response"
	}
	if !validProviderErrors(body, spec.ErrorField) {
		return "unexpected_response"
	}
	value, ok := providerResponseField(raw, body, spec.Field)
	if !ok {
		return "unexpected_response"
	}
	return providerFieldState(spec.State, value, body["success"] != nil)
}

func validProviderErrors(body map[string]json.RawMessage, field string) bool {
	if field == "" {
		return true
	}
	encodedErrors, exists := body[field]
	if !exists {
		return true
	}
	var apiErrors []json.RawMessage
	return json.Unmarshal(encodedErrors, &apiErrors) == nil && len(apiErrors) == 0
}

func providerResponseField(raw []byte, body map[string]json.RawMessage, field string) (json.RawMessage, bool) {
	if !strings.Contains(field, ".") {
		value, exists := body[field]
		return value, exists && len(value) > 0
	}
	var pathValue any
	if json.Unmarshal(raw, &pathValue) != nil {
		return nil, false
	}
	for _, part := range strings.Split(field, ".") {
		object, ok := pathValue.(map[string]any)
		if !ok {
			return nil, false
		}
		pathValue, ok = object[part]
		if !ok {
			return nil, false
		}
	}
	value, err := json.Marshal(pathValue)
	return value, err == nil && len(value) > 0
}

func readProviderResponse(body io.Reader) ([]byte, bool) {
	const maxBody = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(body, maxBody+1))
	return raw, err == nil && len(raw) <= maxBody
}

func providerItemsState(raw []byte) string {
	var items []map[string]json.RawMessage
	if json.Unmarshal(raw, &items) != nil || items == nil {
		return "unexpected_response"
	}
	for _, item := range items {
		if len(item) == 0 {
			return "unexpected_response"
		}
	}
	return "accepted"
}

func validProviderEnvelope(body map[string]json.RawMessage) bool {
	if body["error"] != nil {
		return false
	}
	if success := body["success"]; success != nil && !bytes.Equal(success, []byte("true")) {
		return false
	}
	return true
}

func providerHTTPState(status int) string {
	switch status {
	case http.StatusUnauthorized:
		return "rejected"
	case http.StatusForbidden:
		return "permission_denied"
	case http.StatusPaymentRequired:
		return "billing_required"
	case http.StatusTooManyRequests:
		return "rate_limited"
	case http.StatusOK:
		return ""
	default:
		return "unavailable"
	}
}

func providerFieldState(kind keycatalog.ResponseState, value json.RawMessage, hasSuccess bool) string {
	if validate, ok := providerResponseValidators[kind]; ok {
		return validate(value, hasSuccess)
	}
	return objectListState(value)
}

type providerFieldValidator func(json.RawMessage, bool) string

var providerResponseValidators = map[keycatalog.ResponseState]providerFieldValidator{
	keycatalog.ResponseObjectList:      listResponseState,
	keycatalog.ResponseAccountName:     accountNameState,
	keycatalog.ResponseObject:          objectFieldState,
	keycatalog.ResponseFirecrawlCredit: firecrawlCreditState,
	keycatalog.ResponseOpenRouter:      openRouterFieldState,
	keycatalog.ResponseTavily:          tavilyFieldState,
	keycatalog.ResponseCloudflareToken: cloudflareTokenState,
	keycatalog.ResponseBraveAdmin:      braveAdminKeyState,
	keycatalog.ResponseLinearViewer:    linearViewerState,
}

func listResponseState(value json.RawMessage, _ bool) string {
	return objectListState(value)
}

func slackAuthState(body map[string]json.RawMessage) string {
	var ok bool
	if json.Unmarshal(body["ok"], &ok) != nil {
		return "unexpected_response"
	}
	if !ok {
		var reason string
		if json.Unmarshal(body["error"], &reason) != nil || strings.TrimSpace(reason) == "" {
			return "unexpected_response"
		}
		return "rejected"
	}
	var userID, botID, teamID, enterpriseID string
	_ = json.Unmarshal(body["user_id"], &userID)
	_ = json.Unmarshal(body["bot_id"], &botID)
	_ = json.Unmarshal(body["team_id"], &teamID)
	_ = json.Unmarshal(body["enterprise_id"], &enterpriseID)
	if strings.TrimSpace(userID) == "" && strings.TrimSpace(botID) == "" {
		return "unexpected_response"
	}
	if strings.TrimSpace(teamID) == "" && strings.TrimSpace(enterpriseID) == "" {
		return "unexpected_response"
	}
	return "accepted"
}

func linearViewerState(value json.RawMessage, _ bool) string {
	var viewer struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(value, &viewer) != nil || strings.TrimSpace(viewer.ID) == "" {
		return "unexpected_response"
	}
	return "accepted"
}

func objectFieldState(value json.RawMessage, _ bool) string {
	var object map[string]json.RawMessage
	if json.Unmarshal(value, &object) != nil || len(object) == 0 {
		return "unexpected_response"
	}
	return "accepted"
}

func cloudflareTokenState(value json.RawMessage, hasSuccess bool) string {
	var result struct {
		Status string `json:"status"`
	}
	if !hasSuccess || json.Unmarshal(value, &result) != nil || strings.TrimSpace(result.Status) == "" {
		return "unexpected_response"
	}
	if result.Status != "active" {
		return "rejected"
	}
	return "accepted"
}

func braveAdminKeyState(value json.RawMessage, _ bool) string {
	var status string
	if json.Unmarshal(value, &status) != nil || strings.TrimSpace(status) == "" {
		return "unexpected_response"
	}
	if status != "active" {
		return "rejected"
	}
	return "accepted"
}

func accountNameState(value json.RawMessage, _ bool) string {
	if !nonEmptyJSONString(value) {
		return "unexpected_response"
	}
	return "accepted"
}

func openRouterFieldState(value json.RawMessage, _ bool) string { return openRouterCreditState(value) }
func tavilyFieldState(value json.RawMessage, _ bool) string     { return tavilyUsageState(value) }

func objectListState(value json.RawMessage) string {
	if !nonEmptyObjectList(value) {
		return "unexpected_response"
	}
	return "accepted"
}

func nonEmptyJSONString(value json.RawMessage) bool {
	var text string
	return json.Unmarshal(value, &text) == nil && strings.TrimSpace(text) != ""
}

func firecrawlCreditState(value json.RawMessage, hasSuccess bool) string {
	var data struct {
		Remaining *float64 `json:"remainingCredits"`
	}
	if json.Unmarshal(value, &data) != nil || data.Remaining == nil || !hasSuccess {
		return "unexpected_response"
	}
	if *data.Remaining <= 0 {
		return "quota_exhausted"
	}
	return "accepted"
}

func openRouterCreditState(value json.RawMessage) string {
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
	return "accepted"
}

func tavilyUsageState(value json.RawMessage) string {
	var data struct{ Usage, Limit *float64 }
	if json.Unmarshal(value, &data) != nil || data.Usage == nil {
		return "unexpected_response"
	}
	if data.Limit != nil && *data.Limit > 0 && *data.Usage >= *data.Limit {
		return "quota_exhausted"
	}
	return "accepted"
}

func nonEmptyObjectList(value json.RawMessage) bool {
	var entries []map[string]json.RawMessage
	if json.Unmarshal(value, &entries) != nil || entries == nil {
		return false
	}
	for _, entry := range entries {
		if len(entry) == 0 {
			return false
		}
	}
	return true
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
	allow := func(record ConnectionRecord) bool { return !bound || searchBound(record) }
	denial := "live-search binding required"
	return v.connectionKeyWithBinding(ctx, w, owner, id, connector, allow, denial)
}

func (v providerVerifier) connectionKeyWithBinding(ctx context.Context, w http.ResponseWriter, owner, id, connector string, allow func(ConnectionRecord) bool, denial string) (ConnectionRecord, string, string, bool) {
	record, status, matches, statusErr := v.captureConnectionKeyWithBinding(ctx, owner, id, connector, allow)
	if !matches || !matchesProvider(record, owner, id, connector) {
		http.Error(w, "connection not found", http.StatusNotFound)
		return ConnectionRecord{}, "", "", false
	}
	if !allow(record) {
		http.Error(w, denial, http.StatusForbidden)
		return ConnectionRecord{}, "", "", false
	}
	if record.Status != commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED {
		http.Error(w, "check stored key first", http.StatusConflict)
		return ConnectionRecord{}, "", "", false
	}
	if !credentialAvailable(status, statusErr) {
		http.Error(w, "stored key unavailable", http.StatusServiceUnavailable)
		return ConnectionRecord{}, "", "", false
	}
	key, err := v.reader.readKey(ctx, record.CredentialAuthorityRef, status.Version)
	if !validCredentialValue(key, err) {
		http.Error(w, "stored key unavailable", http.StatusServiceUnavailable)
		return ConnectionRecord{}, "", "", false
	}
	return record, status.Version, key, true
}

func (v providerVerifier) captureConnectionKeyWithBinding(ctx context.Context, owner, id, connector string, allow func(ConnectionRecord) bool) (ConnectionRecord, CredentialStatus, bool, error) {
	h := v.hub
	// Capture the version while the owner/id still names this connector. A
	// delete and recreate can reuse the authority address for another provider.
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	record, err := h.authorizedRecord(owner, id)
	if err != nil {
		return ConnectionRecord{}, CredentialStatus{}, false, err
	}
	if !matchesProvider(record, owner, id, connector) || !allow(record) || !connectionConnected(record) {
		return record, CredentialStatus{}, true, nil
	}
	status, statusErr := h.credentials.Status(ctx, record.CredentialAuthorityRef, credentialField)
	return record, status, true, statusErr
}

func matchesProvider(record ConnectionRecord, owner, id, connector string) bool {
	return record.ConnectorID == connector && record.CredentialAuthorityRef == authorityRef(owner, id)
}

func connectionConnected(record ConnectionRecord) bool {
	return record.Status == commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED
}

func credentialAvailable(status CredentialStatus, err error) bool {
	return err == nil && status.Configured && status.ProviderState == "available" && status.Version != ""
}

func validCredentialValue(key string, err error) bool {
	return err == nil && key != "" && !strings.ContainsAny(key, "\r\n\x00")
}
