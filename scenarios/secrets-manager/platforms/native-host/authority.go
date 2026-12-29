package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/secrets-manager-native-host/protocol"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

const (
	nativeHostBaseURL   = "SECRETS_MANAGER_NATIVE_HOST_URL"
	nativeHostTransport = "SECRETS_MANAGER_NATIVE_HOST_TOKEN"
)

var errPrivateUnlock = errors.New("private vault needs unlock")

type httpAuthority struct {
	pending        devicePair
	baseURL        string
	transportToken string
	client         *http.Client
	mu             sync.Mutex
	sessions       map[string]httpAuthoritySession
}

type httpAuthoritySession struct {
	Expires    time.Time
	OwnerToken string
	Workspace  string
	Origin     string
}

func projectTransportToken() (string, error) {
	identity, err := credentialauthority.ParseIdentity("vrooli/secrets-manager/native-host")
	if err != nil {
		return "", err
	}
	authority, err := credentialauthority.Default()
	if err != nil {
		return "", err
	}
	return authority.Require(identity, "transport-token")
}

func newHTTPAuthorityFromEnv() protocol.Authority {
	return configuredAuthority(projectTransportToken)
}

func configuredAuthority(resolve func() (string, error)) protocol.Authority {
	baseURL := strings.TrimRight(strings.TrimSpace(os.Getenv(nativeHostBaseURL)), "/")
	transportToken := strings.TrimSpace(os.Getenv(nativeHostTransport))
	config := loadConfig()
	if baseURL == "" {
		baseURL = config.URL
	}
	if baseURL == config.URL && config.Device != "" {
		transportToken = config.Device
	} else if baseURL == config.URL && config.ProjectTransport && transportToken == "" {
		value, err := resolve()
		if err != nil || strings.TrimSpace(value) == "" {
			return nil
		}
		transportToken = strings.TrimSpace(value)
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" || parsed.User != nil || (parsed.Scheme != "https" && !localVault(baseURL)) || parsed.Fragment != "" || parsed.RawQuery != "" || (transportToken == "" && !localVault(baseURL)) {
		return nil
	}
	return &httpAuthority{baseURL: baseURL, transportToken: transportToken, client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, sessions: make(map[string]httpAuthoritySession)}
}

func (a *httpAuthority) Enroll(ctx context.Context, request protocol.EnrollmentRequest, ownerToken string) error {
	if strings.TrimSpace(ownerToken) == "" {
		return protocol.ErrUnauthorized
	}
	return a.call(ctx, ownerToken, request.WorkspaceID, "/api/v1/native-host/enroll", map[string]string{
		"extension_id": request.ExtensionID,
		"origin":       request.Origin,
	}, nil)
}

func (a *httpAuthority) Metadata(ctx context.Context, request protocol.MetadataRequest, ownerToken string) ([]protocol.MetadataRecord, error) {
	if strings.TrimSpace(ownerToken) == "" {
		return nil, protocol.ErrUnauthorized
	}
	input := map[string]any{
		"extension_id": request.ExtensionID,
		"workspace_id": request.WorkspaceID,
		"origin":       request.Scope.Origin,
		"tab_id":       request.Scope.TabID,
		"frame_id":     request.Scope.FrameID,
		"document_id":  request.Scope.DocumentID,
	}
	var response struct {
		Items []protocol.MetadataRecord `json:"items"`
	}
	if err := a.call(ctx, ownerToken, request.WorkspaceID, "/api/v1/native-host/metadata", input, &response); err != nil {
		return nil, err
	}
	return response.Items, nil
}

func (a *httpAuthority) Save(ctx context.Context, request protocol.SaveRequest, ownerToken string) (protocol.MetadataRecord, error) {
	return a.write(ctx, "/api/v1/native-host/save", map[string]any{"kind": request.Kind,
		"extension_id": request.ExtensionID, "workspace_id": request.WorkspaceID, "vault_id": request.VaultID,
		"origin": request.Scope.Origin, "tab_id": request.Scope.TabID, "frame_id": request.Scope.FrameID,
		"document_id": request.Scope.DocumentID, "name": request.Name, "username": request.Username,
		"uri": request.URI, "password": request.Password, "totp": request.TOTP,
	}, ownerToken, request.WorkspaceID)
}

func (a *httpAuthority) Update(ctx context.Context, request protocol.UpdateRequest, ownerToken string) (protocol.MetadataRecord, error) {
	return a.write(ctx, "/api/v1/native-host/update", map[string]any{
		"extension_id": request.ExtensionID, "workspace_id": request.WorkspaceID, "vault_id": request.VaultID,
		"origin": request.Scope.Origin, "tab_id": request.Scope.TabID, "frame_id": request.Scope.FrameID,
		"document_id": request.Scope.DocumentID, "item_id": request.ItemID, "item_revision": request.Revision,
		"name": request.Name, "username": request.Username, "uri": request.URI, "password": request.Password, "totp": request.TOTP,
	}, ownerToken, request.WorkspaceID)
}

func (a *httpAuthority) write(ctx context.Context, path string, input any, ownerToken, workspace string) (protocol.MetadataRecord, error) {
	var response protocol.MetadataRecord
	if err := a.call(ctx, ownerToken, workspace, path, input, &response); err != nil {
		return protocol.MetadataRecord{}, err
	}
	return response, nil
}

func (a *httpAuthority) Unlock(ctx context.Context, request protocol.UnlockRequest, ownerToken string) error {
	if strings.TrimSpace(ownerToken) == "" {
		return protocol.ErrUnauthorized
	}
	input := map[string]any{
		"extension_id":  request.ExtensionID,
		"workspace_id":  request.WorkspaceID,
		"grant_id":      request.GrantID,
		"origin":        request.Scope.Origin,
		"tab_id":        request.Scope.TabID,
		"frame_id":      request.Scope.FrameID,
		"document_id":   request.Scope.DocumentID,
		"item_id":       request.Scope.ItemID,
		"item_revision": request.Scope.Revision,
		"field":         request.Field,
	}
	if err := a.call(ctx, ownerToken, request.WorkspaceID, "/api/v1/native-host/unlock", input, nil); err != nil {
		return err
	}
	a.mu.Lock()
	for id, s := range a.sessions {
		if s.Expires.Before(time.Now()) {
			delete(a.sessions, id)
		}
	}
	a.sessions[request.SessionID] = httpAuthoritySession{Expires: time.Now().Add(protocol.MaxLifetime), OwnerToken: ownerToken, Workspace: request.WorkspaceID, Origin: request.Scope.Origin}
	a.mu.Unlock()
	return nil
}

func (a *httpAuthority) Fill(ctx context.Context, request protocol.FillRequest) (string, error) {
	a.mu.Lock()
	session, ok := a.sessions[request.SessionID]

	a.mu.Unlock()
	if !ok {
		return "", protocol.ErrUnauthorized
	}
	input := map[string]any{
		"extension_id":  request.ExtensionID,
		"workspace_id":  request.WorkspaceID,
		"grant_id":      request.GrantID,
		"origin":        request.Scope.Origin,
		"tab_id":        request.Scope.TabID,
		"frame_id":      request.Scope.FrameID,
		"document_id":   request.Scope.DocumentID,
		"item_id":       request.Scope.ItemID,
		"item_revision": request.Scope.Revision,
		"field":         request.Field,
	}
	if request.Field == "card" {
		input["passphrase"] = request.Passphrase
	}
	var response struct {
		Credential string `json:"credential"`
	}
	if err := a.call(ctx, session.OwnerToken, session.Workspace, "/api/v1/native-host/fill", input, &response); err != nil {
		return "", err
	}
	if response.Credential == "" {
		return "", errors.New("native authority returned an empty credential")
	}
	return response.Credential, nil
}

func (a *httpAuthority) Revoke(ctx context.Context, request protocol.FillRequest) error {
	a.mu.Lock()
	session, ok := a.sessions[request.SessionID]
	delete(a.sessions, request.SessionID)
	a.mu.Unlock()
	if !ok {
		return protocol.ErrUnauthorized
	}
	return a.call(ctx, session.OwnerToken, session.Workspace, "/api/v1/native-host/revoke", map[string]string{
		"extension_id": request.ExtensionID,
		"origin":       session.Origin,
	}, nil)
}

func (a *httpAuthority) call(ctx context.Context, ownerToken, workspace, path string, input any, output any) error {
	payload, err := json.Marshal(input)
	if err != nil {
		return fmt.Errorf("native authority request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.baseURL+path, strings.NewReader(string(payload)))
	if err != nil {
		return fmt.Errorf("native authority request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if path != "/api/v1/shared/browser" {
		if ownerToken != "" && ownerToken != "open-mode" {
			req.Header.Set("Authorization", "Bearer "+ownerToken)
		}
		req.Header.Set("X-Workspace-ID", workspace)
		req.Header.Set("X-Secrets-Manager-Native-Host-Token", a.transportToken)
	}
	response, err := a.client.Do(req)
	if err != nil {
		return fmt.Errorf("native authority unavailable: %w", protocol.ErrAuthorityUnavailable)
	}
	defer response.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(response.Body, 64*1024+1))
	if readErr != nil || len(body) > 64*1024 {
		return fmt.Errorf("native authority unavailable: %w", protocol.ErrAuthorityUnavailable)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		if path == "/api/v1/native-host/window" {
			var failure struct {
				Error string `json:"error"`
			}
			if json.Unmarshal(body, &failure) == nil {
				switch failure.Error {
				case "device_pairing_required":
					return errDeviceRequired
				case "vault_session_required":
					return errPrivateUnlock
				case "owner_auth_unconfigured":
					return protocol.ErrUnauthorized
				}
			}
		}
		if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
			return protocol.ErrUnauthorized
		}
		if response.StatusCode >= 500 || response.StatusCode == http.StatusNotFound {
			return protocol.ErrAuthorityUnavailable
		}
		return fmt.Errorf("native authority rejected request: status %d", response.StatusCode)
	}
	if output != nil && len(body) > 0 {
		if err := json.Unmarshal(body, output); err != nil {
			return fmt.Errorf("native authority returned invalid response: %w", protocol.ErrAuthorityUnavailable)
		}
	}
	return nil
}

// Public discovery never sends a browser credential or accepts a caller-selected URL.
func (a *httpAuthority) publicWindow(ctx context.Context, state map[string]any) (map[string]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.baseURL+"/api/v1/shared/items", nil)
	if err == nil {
		if resp, err := a.client.Do(req); err == nil {
			defer resp.Body.Close()
			var data struct {
				Items []struct {
					ID   string `json:"id"`
					Name string `json:"name"`
					Type string `json:"type"`
					Who  string `json:"who"`
				} `json:"items"`
			}
			if resp.StatusCode == 200 && json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&data) == nil {
				shared := []any{}
				for _, item := range data.Items {
					if item.Who == "every_agent" {
						shared = append(shared, item)
					}
				}
				state["shared"] = shared
				state["discovered"] = true
			}
		}
	}
	raw, err := json.Marshal(state)
	return map[string]string{"window": string(raw)}, err
}

// Control maps a closed set of extension actions onto existing owner handlers.
// The browser never chooses an API path or supplies the transport credential.
func (a *httpAuthority) Control(ctx context.Context, req protocol.Request) (map[string]string, error) {
	p := req.Payload
	token, workspace := p["session_token"], p["workspace_id"]
	if req.Operation == "login" {
		var result struct {
			Access string `json:"access_token"`
		}
		if err := a.call(ctx, "", "", "/api/v1/auth/login", map[string]string{"email": p["email"], "password": p["password"]}, &result); err != nil {
			return nil, err
		}
		if result.Access == "" {
			return nil, protocol.ErrUnauthorized
		}
		return map[string]string{"session_token": result.Access}, nil
	}
	switch req.Operation {
	case "shared-browser":
		input := map[string]string{"action": p["action"]}
		if p["action"] == "fill" {
			input["origin"] = req.Scope.Origin
			input["item_id"] = p["item_id"]
		} else {
			input["session"] = p["session"]
		}
		var result map[string]string
		err := a.call(ctx, "", "", "/api/v1/shared/browser", input, &result)
		return result, err
	case "pair", "claim":
		return a.pair(ctx, req.Operation)
	case "window":
		var result map[string]string
		page, _ := strconv.Atoi(p["page"])
		err := a.call(ctx, token, workspace, "/api/v1/native-host/window", map[string]any{"page": page, "extension_id": req.ExtensionID, "origin": req.Scope.Origin}, &result)
		if errors.Is(err, errDeviceRequired) {
			state := map[string]any{"pair": true, "locked": true}
			if a.pending.ExpiresAt.After(time.Now()) {
				state["code"] = a.pending.Code
			}
			return a.publicWindow(ctx, state)
		}
		if errors.Is(err, errPrivateUnlock) {
			return a.publicWindow(ctx, map[string]any{"locked": true, "private": true, "workspace": "local"})
		}
		if errors.Is(err, protocol.ErrUnauthorized) {
			return a.publicWindow(ctx, map[string]any{"join": true})
		}
		if err == nil {
			var state map[string]any
			if json.Unmarshal([]byte(result["window"]), &state) == nil && state["locked"] == true {
				return a.publicWindow(ctx, state)
			}
		}
		return result, err
	case "owner-use":
		var result map[string]string
		err := a.call(ctx, token, workspace, "/api/v1/native-host/owner-use", map[string]any{"extension_id": req.ExtensionID, "workspace_id": workspace, "origin": req.Scope.Origin, "tab_id": req.Scope.TabID, "frame_id": req.Scope.FrameID, "document_id": req.Scope.DocumentID, "item_id": req.Scope.ItemID, "item_revision": req.Scope.Revision, "field": p["field"]}, &result)
		return result, err
	case "lock", "open-vault":
		action := "lock"
		body := map[string]string{}
		if req.Operation == "open-vault" {
			action = "unlock"
			body["passphrase"] = p["passphrase"]
		}
		var result struct {
			OwnerToken string `json:"owner_token"`
		}
		if err := a.call(ctx, token, workspace, "/api/v1/vaults/personal/"+action, body, &result); err != nil {
			return nil, err
		}
		if result.OwnerToken != "" {
			return map[string]string{"session_token": result.OwnerToken}, nil
		}
		return nil, nil
	case "after-save":
		return nil, a.call(ctx, token, workspace, "/api/v1/native-host/after-save", map[string]any{"extension_id": req.ExtensionID, "workspace_id": workspace, "origin": req.Scope.Origin, "tab_id": req.Scope.TabID, "frame_id": req.Scope.FrameID, "document_id": req.Scope.DocumentID, "item_id": req.Scope.ItemID, "item_revision": req.Scope.Revision, "action": p["action"], "passphrase": p["passphrase"]}, nil)
	case "pause", "resume":
		return nil, a.call(ctx, token, workspace, "/api/v1/native-host/drive", map[string]string{"grant_id": p["grant_id"], "action": req.Operation, "passphrase": p["passphrase"]}, nil)
	case "exit-all":
		return nil, a.call(ctx, token, workspace, "/api/v1/access/exit-all", map[string]string{}, nil)
	case "leave", "approve", "deny", "give-back":
		id := p["request_id"]
		if !validID(id) {
			return nil, protocol.ErrUnauthorized
		}
		if req.Operation == "leave" {
			return nil, a.call(ctx, token, workspace, "/api/v1/grants/"+url.PathEscape(id)+"/revoke", map[string]string{}, nil)
		}
		body := map[string]string{"request_digest": p["request_digest"]}
		if req.Operation == "give-back" {
			body["passphrase"] = p["passphrase"]
		}
		if req.Operation == "approve" {
			var proof struct {
				Token string `json:"assurance_token"`
			}
			if err := a.call(ctx, token, workspace, "/api/v1/assurance", map[string]string{"operation": "approve-access-request:" + id, "request_digest": p["request_digest"], "passphrase": p["passphrase"]}, &proof); err != nil {
				return nil, err
			}
			body["assurance_token"] = proof.Token
		}
		return nil, a.call(ctx, token, workspace, "/api/v1/access-requests/"+url.PathEscape(id)+"/"+req.Operation, body, nil)
	}
	return nil, protocol.ErrUnauthorized
}
