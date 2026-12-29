package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/workspaceipc"
	"web-console/internal/workspaceactor"

	"github.com/vrooli/api-core/discovery"
)

const browserTargetsPath = "/api/v1/browser/targets"
const browserTargetLeaseHeader = "X-Browser-Target-Lease"

type browserTargetsProxy struct {
	authorizeHandoff func(context.Context, uuid.UUID, browserTargetHandoffSelection) (browserTargetDecision, error)
	actors           *workspaceTargetActors
	resolve          func(context.Context) (string, error)
	client           *http.Client
}

func (s *Server) mountBrowserTargets(runAuthority *webConsoleBrowserPaneReceiptResolver, actors *workspaceTargetActors) {
	proxy := &browserTargetsProxy{
		authorizeHandoff: runAuthority.authorizeTargetHandoff,
		actors:           actors,
		resolve:          func(context.Context) (string, error) { return workspaceipc.BaseURL, nil },
		client:           workspaceipc.NewClient("device-control", 25*time.Second),
	}
	proxy.mount(s.router)
}

func (p *browserTargetsProxy) mount(router *mux.Router) {
	router.Handle(browserTargetsPath, p).Methods(http.MethodGet, http.MethodPost)
	router.Handle(browserTargetsPath+"/profiles", p).Methods(http.MethodGet)
	router.Handle(browserTargetsPath+"/default/open", p).Methods(http.MethodPost)
	for _, action := range []string{"frame", "frame-stream", "activity", "state", "navigation-history", "history", "history/{checkpoint}"} {
		router.Handle(browserTargetsPath+"/{target}/"+action, p).Methods(http.MethodGet)
	}
	for _, action := range []string{"open", "open-address", "claim", "release", "extension-action", "navigate", "viewport", "input", "share", "take-control", "return"} {
		router.Handle(browserTargetsPath+"/{target}/"+action, p).Methods(http.MethodPost)
	}
}

func (p *browserTargetsProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	operation := requestCatalogOperation(r)
	principal, err := authn.RequireIndependentHuman(r.Context())
	if err != nil || principal.Source == identity.SourceUIFailOpen || principal.OwnerSubject() == "" ||
		(!principal.ExpiresAt.IsZero() && !time.Now().Before(principal.ExpiresAt)) {
		writeTargetProxyError(w, r, operation, "permission_denied", "Verified human browser access is required")
		return
	}
	capability := "web-console:read"
	if r.Method == http.MethodPost {
		capability = "web-console:write"
	}
	if _, err := authn.RequireCapability(r.Context(), capability); err != nil {
		writeTargetProxyError(w, r, operation, "permission_denied", "Browser workspace access is not granted")
		return
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" ||
		(r.Header.Get("Origin") != "" && !webSocketSameOrigin(r)) ||
		(r.Method == http.MethodPost && r.Header.Get("Origin") == "") {
		writeTargetProxyError(w, r, operation, "permission_denied", "Browser target requests must come from this workspace")
		return
	}
	var targetID uuid.UUID
	if target := mux.Vars(r)["target"]; target != "" {
		targetID, err = uuid.Parse(target)
		if err != nil || targetID == uuid.Nil || targetID.String() != target {
			writeTargetProxyError(w, r, operation, "invalid_argument", "Invalid browser target")
			return
		}
	}
	checkpoint := mux.Vars(r)["checkpoint"]
	if checkpoint != "" {
		id, err := uuid.Parse(checkpoint)
		if err != nil || id == uuid.Nil || id.String() != checkpoint {
			writeTargetProxyError(w, r, operation, "invalid_argument", "Invalid browser checkpoint")
			return
		}
	}
	lease := r.Header.Get(browserTargetLeaseHeader)
	idempotencyKey := r.Header.Get("Idempotency-Key")
	if len(lease) > 256 || len(idempotencyKey) > 128 {
		writeTargetProxyError(w, r, operation, "invalid_argument", "Invalid browser target lease")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		writeRequestBodyError(w, r, operation, err)
		return
	}
	owner := sha256.Sum256([]byte(principal.OwnerSubject()))
	ownerKey := hex.EncodeToString(owner[:])
	returning := strings.HasSuffix(r.URL.Path, "/return")
	handoff := strings.HasSuffix(r.URL.Path, "/share") || returning
	var actorHandoff workspaceActorHandoff
	if handoff {
		var selection browserTargetHandoffSelection
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.DisallowUnknownFields()
		if dec.Decode(&selection) != nil || dec.Decode(new(any)) != io.EOF || selection.SessionID == "" ||
			len(selection.ControlID) > 128 || (returning && selection.RunID == uuid.Nil) {
			writeTargetProxyError(w, r, operation, "invalid_argument", "Invalid browser handoff request")
			return
		}
		if p.authorizeHandoff == nil {
			writeTargetProxyError(w, r, operation, "dependency_unavailable", "Browser handoff authority unavailable")
			return
		}
		selection.providerOrigin = func(ctx context.Context) (string, error) {
			return p.currentBrowserTargetOrigin(ctx, targetID, ownerKey)
		}
		decision, err := p.authorizeHandoff(r.Context(), targetID, selection)
		if err != nil {
			switch {
			case errors.Is(err, errBrowserAuthorityUnavailable):
				writeTargetProxyFailure(w, r, operation, "dependency_unavailable", "Could not check browser sharing. Try again shortly.", err)
				return
			case errors.Is(err, errBrowserRunUnavailable):
				writeTargetProxyError(w, r, operation, "browser_handoff_requires_turn", "This conversation needs an authorized turn to control the browser")
				return
			case errors.Is(err, errNativeBrowserNeedsOrigin):
				writeTargetProxyError(w, r, operation, "browser_handoff_requires_origin", "Browser handoff requires a browser origin")
				return
			}
			writeTargetProxyFailure(w, r, operation, "permission_denied", "This conversation has no authorized browser driver", err)
			return
		}
		actorHandoff = workspaceActorHandoff{run: decision.RunID, sessionID: selection.SessionID, shared: !returning}
		body, err = json.Marshal(browserTargetOwnerHandoff{ControlID: selection.ControlID, Decision: &decision})
		if err != nil {
			writeTargetProxyFailure(w, r, operation, "target_provider_failed", "Browser handoff decision unavailable", err)
			return
		}
	}
	base, err := p.resolve(r.Context())
	if err != nil {
		writeTargetProxyFailure(w, r, operation, "dependency_unavailable", "Browser provider unavailable", err)
		return
	}
	baseURL, err := discovery.ParseHTTPOrigin(base)
	if err != nil {
		writeTargetProxyFailure(w, r, operation, "dependency_unavailable", "Browser provider unavailable", err)
		return
	}
	baseURL = baseURL.JoinPath(r.URL.Path)
	request, err := http.NewRequestWithContext(r.Context(), r.Method, baseURL.String(), bytes.NewReader(body))
	if err != nil {
		writeTargetProxyFailure(w, r, operation, "invalid_argument", "Invalid browser target request", err)
		return
	}
	request.Header.Set("X-Browser-Target-Owner", ownerKey)
	if mediaType := workspaceStreamType(path.Base(r.URL.Path)); r.Method == http.MethodGet && mediaType != "" {
		if len(body) != 0 {
			writeTargetProxyError(w, r, operation, "invalid_argument", "A browser stream request requires an empty body")
			return
		}
		serveWorkspaceStream(w, request, p.client, principal.ExpiresAt, operation, mediaType)
		return
	}
	liveFrame := r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/frame")
	frameTag := r.Header.Get("If-None-Match")
	if liveFrame && validBrowserFrameTag(frameTag) {
		request.Header.Set("If-None-Match", frameTag)
	}
	if len(body) != 0 {
		request.Header.Set("Content-Type", "application/json")
	}
	if lease != "" {
		request.Header.Set(browserTargetLeaseHeader, lease)
	}
	if r.Method == http.MethodPost && r.URL.Path == browserTargetsPath && idempotencyKey != "" {
		request.Header.Set("Idempotency-Key", idempotencyKey)
	}
	response, err := p.client.Do(request)
	if err != nil {
		writeTargetProxyFailure(w, r, operation, "target_provider_failed", "Browser provider unavailable", err)
		return
	}
	defer response.Body.Close()
	// A private step intentionally has no image. Preserve only the signal,
	// never a provider body, a previous frame tag or any capture metadata.
	if liveFrame && response.StatusCode == http.StatusLocked {
		w.WriteHeader(http.StatusLocked)
		return
	}
	responseTag := response.Header.Get("ETag")
	if liveFrame && response.StatusCode == http.StatusNotModified && validBrowserFrameTag(responseTag) && responseTag == frameTag {
		w.Header().Set("ETag", responseTag)
		w.WriteHeader(http.StatusNotModified)
		return
	}
	// Never forward redirects, credentials, cookies, or raw provider errors
	// onto the Aquila origin.
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		status := response.StatusCode
		if status != http.StatusBadRequest && status != http.StatusNotFound && status != http.StatusConflict && status != http.StatusForbidden && status != http.StatusServiceUnavailable {
			status = http.StatusBadGateway
		}
		if status == http.StatusConflict && (strings.HasSuffix(r.URL.Path, "/navigate") || strings.HasSuffix(r.URL.Path, "/navigation-history")) {
			var result struct {
				Error string `json:"error"`
			}
			if json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&result) == nil {
				if result.Error == "history_extension_outdated" {
					writeTargetProxyError(w, r, operation, "history_extension_outdated", "Update or reload Vrooli Device Control in Chrome and share the tab again.")
					return
				}
				if result.Error == "navigation_unavailable" && strings.HasSuffix(r.URL.Path, "/navigate") {
					writeTargetProxyError(w, r, operation, "navigation_unavailable", "There is no available history entry in that direction.")
					return
				}
			}
		}
		code, message := targetProviderError(status)
		writeTargetProxyError(w, r, operation, code, message)
		return
	}
	contentType := "application/json"
	limit := int64(1 << 20)
	if strings.HasSuffix(r.URL.Path, "/extension-action") {
		// The popup can return a base64 PNG to its controlling workspace.
		limit = 8 << 20
	}
	if checkpoint != "" || liveFrame {
		contentType = "image/jpeg"
		limit = 8 << 20
	}
	payload, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || int64(len(payload)) > limit ||
		(len(payload) != 0 && strings.TrimSpace(strings.SplitN(response.Header.Get("Content-Type"), ";", 2)[0]) != contentType) {
		writeTargetProxyFailure(w, r, operation, "target_provider_failed", "Invalid response from browser provider", err)
		return
	}
	actorTarget := workspaceactor.Target{OwnerKey: ownerKey, Provider: "browser", ID: targetID.String()}
	if targetID == uuid.Nil {
		actorTarget.ID = ""
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == browserTargetsPath:
		payload = p.actors.projectTargetInventory(r.Context(), actorTarget, principal.OwnerSubject(), payload)
	case r.URL.Path == browserTargetsPath || strings.HasSuffix(r.URL.Path, "/open") || strings.HasSuffix(r.URL.Path, "/open-address") ||
		handoff || strings.HasSuffix(r.URL.Path, "/state") || strings.HasSuffix(r.URL.Path, "/take-control") || strings.HasSuffix(r.URL.Path, "/claim"):
		payload = p.actors.projectTarget(r.Context(), actorTarget, principal.OwnerSubject(), payload, actorHandoff)
	case strings.HasSuffix(r.URL.Path, "/history"):
		payload = p.actors.projectHistory(r.Context(), actorTarget, principal.OwnerSubject(), payload)
	}
	if liveFrame {
		if validBrowserFrameTag(responseTag) {
			w.Header().Set("ETag", responseTag)
		}
		const widthHeader, heightHeader = "X-Browser-Frame-Width", "X-Browser-Frame-Height"
		width, widthErr := strconv.Atoi(response.Header.Get(widthHeader))
		height, heightErr := strconv.Atoi(response.Header.Get(heightHeader))
		if widthErr == nil && heightErr == nil && width > 0 && height > 0 {
			w.Header().Set(widthHeader, strconv.Itoa(width))
			w.Header().Set(heightHeader, strconv.Itoa(height))
		}
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(response.StatusCode)
	_, _ = w.Write(payload)
}

func validBrowserFrameTag(tag string) bool {
	if len(tag) != 34 || tag[0] != '"' || tag[33] != '"' {
		return false
	}
	_, err := hex.DecodeString(tag[1:33])
	return err == nil
}

func (p *browserTargetsProxy) currentBrowserTargetOrigin(ctx context.Context, target uuid.UUID, owner string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	base, err := p.resolve(ctx)
	if err != nil {
		return "", err
	}
	endpoint, err := discovery.ParseHTTPOrigin(base)
	if err != nil {
		return "", errors.New("Browser provider unavailable")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet,
		endpoint.JoinPath(browserTargetsPath, target.String(), "state").String(), nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("X-Browser-Target-Owner", owner)
	response, err := p.client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	var state struct {
		ID  uuid.UUID `json:"id"`
		URL string    `json:"url"`
	}
	if response.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&state) != nil || state.ID != target {
		return "", errors.New("Browser target state unavailable")
	}
	location, err := url.Parse(state.URL)
	if err != nil || (location.Scheme != "https" && location.Scheme != "http") || location.Hostname() == "" ||
		location.User != nil || strings.Contains(location.Host, "*") {
		return "", errNativeBrowserNeedsOrigin
	}
	return location.Scheme + "://" + strings.ToLower(location.Host), nil
}
