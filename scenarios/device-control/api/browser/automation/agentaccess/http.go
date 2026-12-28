package agentaccess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/browserinteraction"
	"github.com/vrooli/api-core/identity"
	actionsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/harness"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
	"google.golang.org/protobuf/encoding/protojson"
)

// HTTPHandler is the transport adapter for CLI, MCP and program-runtime
// clients. All session operations delegate to Broker; this handler has no
// driver or browser lifecycle of its own.
type HTTPHandler struct {
	Studio                *StudioTabs
	Broker                *Broker
	Workflows             WorkflowCatalog
	ProjectScopes         ProjectScopeAuthorizer
	Harnesses             *harness.Registry
	HarnessDriver         harnessDriver
	BridgeOrigin          string
	BridgeExtensionOrigin string
	EvidenceTokenVerifier authn.TokenVerifier
}

func (h *HTTPHandler) RegisterRoutes(r chi.Router) {
	if h.Broker != nil && h.BridgeOrigin != "" && h.BridgeExtensionOrigin != "" {
		h.Broker.mu.Lock()
		h.Broker.pairingEnabled = true
		h.Broker.bridgeOrigin = h.BridgeOrigin
		h.Broker.mu.Unlock()
	}
	r.Route("/internal/evidence-proof", func(internal chi.Router) {
		internal.Use(h.evidenceVerifierMiddleware)
		internal.Post("/verify", h.verifyEvidenceProof)
		internal.Post("/consume", h.consumeEvidenceProof)
	})
	r.Get("/bridge/socket", h.selectedTabSocket)
	r.Post("/bridge/pair", h.pairSelectedTab)
	r.Options("/bridge/pair", h.pairSelectedTab)
	r.Post("/sessions/{sessionID}/stream-cookie", h.streamCookie)
	r.Route("/workspace-targets/{sessionID}", func(target chi.Router) {
		target.With(nativeWorkspaceContext(true)).Post("/attach", h.attach)
		target.With(nativeWorkspaceContext(false)).Post("/observe", h.observe)
		target.With(nativeWorkspaceContext(false)).Post("/act", h.act)
		target.With(nativeWorkspaceContext(false)).Post("/close", h.close)
	})
	r.Group(func(browser chi.Router) {
		browser.Use(h.agentContext)
		browser.Post("/sessions", h.open)
		browser.Get("/capabilities", h.capabilities)
		browser.Get("/capabilities/profile", h.profileCapabilities)
		browser.Post("/sessions/{sessionID}/attach", h.attach)
		browser.Post("/sessions/{sessionID}/observe", h.observe)
		browser.Get("/sessions/{sessionID}/observations/stream", h.observeStream)
		browser.Post("/sessions/{sessionID}/lighthouse", h.lighthouse)
		// /task is a deliberately small, Broker-owned harness vocabulary for
		// external clients. It never accepts a driver/CDP handle or page script.
		browser.Post("/sessions/{sessionID}/task", h.runHarnessTask)
		browser.Post("/sessions/{sessionID}/sequence", h.runHarnessSequence)
		browser.Get("/sessions/{sessionID}/accessibility-tree", h.accessibilityTree)
		browser.Post("/sessions/{sessionID}/app-monitor-capture", h.appMonitorCapture)
		browser.Get("/sessions/{sessionID}/extensions/inventory", h.extensionInventory)
		browser.Get("/sessions/{sessionID}/history", h.navigationHistory)
		browser.Post("/sessions/{sessionID}/handoff", h.handoff)
		browser.Post("/sessions/{sessionID}/act", h.act)
		browser.Post("/sessions/{sessionID}/audio/diagnostics", h.audioDiagnostics)
		browser.Post("/sessions/{sessionID}/audio/{command}", h.audioPlayback)
		browser.Get("/sessions/{sessionID}/trace", h.trace)
		browser.Post("/sessions/{sessionID}/trace/draft", h.draftTrace)
		browser.Post("/sessions/{sessionID}/trace/promote", h.promote)
		browser.Post("/sessions/{sessionID}/workflows/{workflowID}/replay", h.replayPromotedWorkflow)
		browser.Post("/sessions/{sessionID}/workflows/{workflowID}/validate", h.validateRunProgram)
		browser.Post("/sessions/{sessionID}/workflows/{workflowID}/repair", h.repairRunProgram)
		browser.Post("/sessions/{sessionID}/extensions/install", h.installExtension)
		browser.Post("/sessions/{sessionID}/extensions/preflight", h.preflightExtensionLifecycle)
		browser.Post("/sessions/{sessionID}/extensions/{extensionID}/reload", h.reloadExtension)
		browser.Post("/sessions/{sessionID}/extensions/{extensionID}/load", h.loadExtension)
		browser.Post("/sessions/{sessionID}/extensions/{extensionID}/action", h.extensionAction)
		browser.Post("/sessions/{sessionID}/extensions/{extensionID}/unload", h.unloadExtension)
		browser.Get("/sessions/{sessionID}/extensions/{extensionID}/validate", h.validateExtension)
		browser.Post("/sessions/{sessionID}/close", h.close)
		browser.Get("/harnesses", h.listHarnesses)
		browser.Post("/sessions/{sessionID}/harnesses/{adapterID}/qualify", h.qualify)
		browser.Post("/sessions/{sessionID}/harnesses/{adapterID}/mcp", h.harnessMessage)
	})
}

func (h *HTTPHandler) evidenceVerifierMiddleware(next http.Handler) http.Handler {
	if h.EvidenceTokenVerifier == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeErrorStatus(w, http.StatusServiceUnavailable, errors.New("Agent Manager evidence verifier is not configured"))
		})
	}
	provider := authn.TokenProvider{
		ProviderSource: identity.SourceScenarioAuthenticator,
		Verifier:       h.EvidenceTokenVerifier,
		Extract: func(r *http.Request) string {
			value, found := strings.CutPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer ")
			if !found {
				return ""
			}
			return strings.TrimSpace(value)
		},
	}
	return authn.Middleware(authn.Config{Providers: []authn.Provider{provider}})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, ok := identity.PrincipalFromContext(r.Context())
		if !ok || !principal.IsVerified() || principal.Kind != identity.ActorService {
			writeErrorStatus(w, http.StatusUnauthorized, errors.New("verified Agent Manager service identity required"))
			return
		}
		source, err := BrowserEvidenceVerifierRole.Source(principal)
		if err != nil || source != "agent-manager" {
			writeErrorStatus(w, http.StatusForbidden, errors.New("Agent Manager browser evidence verifier role required"))
			return
		}
		if _, err := authn.RequireCapability(r.Context(), BrowserEvidenceVerifierScope); err != nil {
			writeErrorStatus(w, http.StatusForbidden, err)
			return
		}
		next.ServeHTTP(w, r)
	}))
}

type streamCookieRequest struct {
	Receipt string     `json:"receipt"`
	Role    StreamRole `json:"role"`
}

func (h *HTTPHandler) streamCookie(w http.ResponseWriter, r *http.Request) {
	var request streamCookieRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	issued, err := h.Broker.IssueStreamCookie(r.Context(), chi.URLParam(r, "sessionID"), request.Receipt, request.Role)
	if err != nil {
		writeError(w, err)
		return
	}
	maxAge := int(time.Until(issued.ExpiresAt).Seconds())
	if maxAge < 1 {
		writeErrorStatus(w, http.StatusUnauthorized, errors.New("stream receipt expired"))
		return
	}
	http.SetCookie(w, &http.Cookie{Name: issued.Name, Value: issued.Value, Path: issued.Path, HttpOnly: true, Secure: r.TLS != nil || strings.HasPrefix(strings.ToLower(r.Header.Get("Origin")), "https://"), SameSite: http.SameSiteStrictMode, MaxAge: maxAge, Expires: issued.ExpiresAt})
	writeResponse(w, map[string]any{"session_id": issued.SessionID, "role": issued.Role, "expires_at": issued.ExpiresAt}, nil)
}

func (h *HTTPHandler) extensionInventory(w http.ResponseWriter, r *http.Request) {
	response, err := h.Broker.SelectedTabExtensions(r.Context(), chi.URLParam(r, "sessionID"))
	writeResponse(w, response, err)
}

func (h *HTTPHandler) navigationHistory(w http.ResponseWriter, r *http.Request) {
	response, err := h.Broker.NavigationHistory(r.Context(), chi.URLParam(r, "sessionID"))
	writeResponse(w, response, err)
}

func (h *HTTPHandler) handoff(w http.ResponseWriter, r *http.Request) {
	response, err := h.Broker.Handoff(r.Context(), chi.URLParam(r, "sessionID"))
	writeResponse(w, response, err)
}

func (h *HTTPHandler) pairSelectedTab(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if h.BridgeExtensionOrigin == "" || origin != h.BridgeExtensionOrigin {
		writeErrorStatus(w, http.StatusForbidden, errors.New("selected-tab bridge extension origin is not permitted"))
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", h.BridgeExtensionOrigin)
	w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Add("Vary", "Origin")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var request PairTabRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if h.BridgeOrigin == "" {
		writeError(w, errors.New("selected-tab bridge public origin is not configured"))
		return
	}
	if strings.HasPrefix(request.PairingCode, "studio-") {
		response, err := h.Studio.pair(request)
		writeResponse(w, response, err)
		return
	}
	response, err := h.Broker.PairSelectedTab(r.Context(), request, h.BridgeOrigin)
	writeResponse(w, response, err)
}

// This single-use ticket route is outside Agent Manager run-header middleware;
// the browser extension cannot send those headers after authenticated pairing.
func (h *HTTPHandler) selectedTabSocket(w http.ResponseWriter, r *http.Request) {
	if ticket := r.URL.Query().Get("ticket"); strings.HasPrefix(ticket, "studio-") {
		h.Studio.connect(w, r, ticket)
		return
	}
	h.Broker.ConnectSelectedTab(w, r, h.BridgeExtensionOrigin)
}

func (h *HTTPHandler) agentContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokens, grants := r.Header.Values("X-Agent-Identity-Token"), r.Header.Values(browserGrantHeader)
		if len(tokens) != 1 || strings.TrimSpace(tokens[0]) == "" || len(grants) != 1 || strings.TrimSpace(grants[0]) == "" ||
			len(r.Header.Values(workspaceTargetCredentialHeader)) != 0 {
			writeErrorStatus(w, http.StatusUnauthorized, errors.New("one Agent Manager identity token and browser grant receipt are required"))
			return
		}
		ctx := WithBrowserAgentCredentials(r.Context(), strings.TrimSpace(tokens[0]), strings.TrimSpace(grants[0]))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func nativeWorkspaceContext(attach bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tokens, grants := r.Header.Values(workspaceTargetCredentialHeader), r.Header.Values(browserGrantHeader)
			if len(tokens) != 1 || strings.TrimSpace(tokens[0]) == "" || len(grants) != 1 || strings.TrimSpace(grants[0]) == "" ||
				len(r.Header.Values("X-Agent-Identity-Token")) != 0 {
				writeErrorStatus(w, http.StatusUnauthorized, errors.New("one workspace target credential and browser grant receipt are required"))
				return
			}
			handle := chi.URLParam(r, "sessionID")
			if attach {
				id, err := uuid.Parse(handle)
				if err != nil || id == uuid.Nil || id.String() != handle {
					writeError(w, ErrSessionNotOwned)
					return
				}
			} else if _, _, err := parseWorkspaceHandle(handle); err != nil {
				writeError(w, err)
				return
			}
			credentials := workspaceTargetCredentials{token: strings.TrimSpace(tokens[0]), grantReceipt: strings.TrimSpace(grants[0])}
			ctx := context.WithValue(r.Context(), workspaceTargetCredentialsKey{}, credentials)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func writeErrorStatus(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func (h *HTTPHandler) capabilities(w http.ResponseWriter, r *http.Request) {
	required, err := parseRequiredCapabilities(r.URL.Query().Get("required"))
	if err != nil {
		writeError(w, err)
		return
	}
	response, err := h.Broker.Capabilities(r.Context(), required)
	writeResponse(w, response, err)
}

func (h *HTTPHandler) profileCapabilities(w http.ResponseWriter, r *http.Request) {
	required, err := parseRequiredCapabilities(r.URL.Query().Get("required"))
	if err != nil {
		writeError(w, err)
		return
	}
	response, err := h.Broker.CapabilityPreview(r.Context(), required)
	writeResponse(w, response, err)
}

func parseRequiredCapabilities(raw string) ([]sessionpermission.Capability, error) {
	known := map[string]sessionpermission.Capability{
		"observe": sessionpermission.CapabilityObserve, "control": sessionpermission.CapabilityControl,
		"accessibility_tree": sessionpermission.CapabilityAccessibilityTree,
		"approval_receipt":   sessionpermission.CapabilityApprovalReceipt, "credit_budget": sessionpermission.CapabilityCreditBudget,
		"byte_budget":       sessionpermission.CapabilityByteBudget,
		"history_retention": sessionpermission.CapabilityHistoryRetention,
		"history_read":      sessionpermission.CapabilityHistoryRead, "history_export": sessionpermission.CapabilityHistoryExport,
		"credential_use": sessionpermission.CapabilityCredentialUse, "extension_inventory": sessionpermission.CapabilityExtensionInventory,
		"extension_host_permissions": sessionpermission.CapabilityExtensionHostPermissions, "extension_load": sessionpermission.CapabilityExtensionLoad,
		"extension_install": sessionpermission.CapabilityExtensionInstall, "handoff": sessionpermission.CapabilityHandoff,
		"reconnect": sessionpermission.CapabilityReconnect, "preserve_user_state": sessionpermission.CapabilityPreserveUserState,
		"audio_capture":         sessionpermission.CapabilityAudioCapture,
		"audio_device_evidence": sessionpermission.CapabilityAudioDeviceEvidence,
		"app_monitor_metrics":   sessionpermission.CapabilityAppMonitorMetrics,
		"app_monitor_trace":     sessionpermission.CapabilityAppMonitorTrace,
	}
	var required []sessionpermission.Capability
	for _, value := range strings.Split(raw, ",") {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		capability, ok := known[value]
		if !ok {
			return nil, errors.New("unknown required browser capability: " + value)
		}
		required = append(required, capability)
	}
	return required, nil
}

func (h *HTTPHandler) audioPlayback(w http.ResponseWriter, r *http.Request) {
	command := session.AudioPlaybackCommand(strings.TrimSpace(chi.URLParam(r, "command")))
	if command != session.AudioPlaybackRestart && command != session.AudioPlaybackStop {
		writeErrorStatus(w, http.StatusBadRequest, errors.New("unsupported audio command"))
		return
	}
	if err := h.Broker.AudioPlayback(r.Context(), chi.URLParam(r, "sessionID"), command); err != nil {
		writeError(w, err)
		return
	}
	writeResponse(w, map[string]any{"session_id": chi.URLParam(r, "sessionID"), "command": command, "completed": true}, nil)
}

func (h *HTTPHandler) audioDiagnostics(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Surface string `json:"surface"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.Surface != "audio-tools" && request.Surface != "swarm-manager" {
		writeErrorStatus(w, http.StatusBadRequest, errors.New("unsupported Audio Tools diagnostic surface"))
		return
	}
	diagnostics, err := h.Broker.AudioDiagnostics(r.Context(), chi.URLParam(r, "sessionID"), request.Surface)
	writeResponse(w, map[string]any{"session_id": chi.URLParam(r, "sessionID"), "diagnostics": diagnostics}, err)
}

type installExtensionRequest struct {
	Scenario string `json:"scenario,omitempty"`
	// ExtensionID is an optional assertion for legacy callers. The broker never
	// treats it as authority; the artifact owner derives the installed ID.
	ExtensionID    string `json:"extension_id,omitempty"`
	ArtifactRef    string `json:"artifact_ref"`
	ExpectedDigest string `json:"expected_digest"`
}

func (h *HTTPHandler) installExtension(w http.ResponseWriter, r *http.Request) {
	var request installExtensionRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if err := request.resolveRelease(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	response, err := h.Broker.InstallExtension(r.Context(), chi.URLParam(r, "sessionID"), request.ExtensionID, request.ArtifactRef, request.ExpectedDigest)
	writeResponse(w, response, err)
}

func (h *HTTPHandler) preflightExtensionLifecycle(w http.ResponseWriter, r *http.Request) {
	var request installExtensionRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if err := request.resolveRelease(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	err := h.Broker.PreflightExtensionLifecycle(r.Context(), chi.URLParam(r, "sessionID"), request.ArtifactRef, request.ExpectedDigest, request.ExtensionID)
	writeResponse(w, map[string]bool{"ready": err == nil}, err)
}

func (h *HTTPHandler) reloadExtension(w http.ResponseWriter, r *http.Request) {
	response, err := h.Broker.ReloadExtension(r.Context(), chi.URLParam(r, "sessionID"), chi.URLParam(r, "extensionID"))
	writeResponse(w, response, err)
}

func (h *HTTPHandler) loadExtension(w http.ResponseWriter, r *http.Request) {
	response, err := h.Broker.LoadExtension(r.Context(), chi.URLParam(r, "sessionID"), chi.URLParam(r, "extensionID"))
	writeResponse(w, response, err)
}

func (h *HTTPHandler) unloadExtension(w http.ResponseWriter, r *http.Request) {
	response, err := h.Broker.UnloadExtension(r.Context(), chi.URLParam(r, "sessionID"), chi.URLParam(r, "extensionID"))
	writeResponse(w, response, err)
}

func (h *HTTPHandler) validateExtension(w http.ResponseWriter, r *http.Request) {
	response, err := h.Broker.ValidateExtension(r.Context(), chi.URLParam(r, "sessionID"), chi.URLParam(r, "extensionID"))
	writeResponse(w, response, err)
}

func (h *HTTPHandler) open(w http.ResponseWriter, r *http.Request) {
	var request OpenRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	response, err := h.Broker.Open(r.Context(), request)
	writeResponse(w, response, err)
}

func (h *HTTPHandler) attach(w http.ResponseWriter, r *http.Request) {
	var request AttachRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	request.SessionID = chi.URLParam(r, "sessionID")
	response, err := h.Broker.Attach(r.Context(), request)
	writeResponse(w, response, err)
}

func (h *HTTPHandler) observe(w http.ResponseWriter, r *http.Request) {
	var request ObserveRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	response, err := h.Broker.Observe(r.Context(), chi.URLParam(r, "sessionID"), request)
	writeResponse(w, response, err)
}

// observeStream follows console and network events for one browser session
// over SSE. Authorization and every pre-stream failure are resolved before the
// response commits; after that, a gap event reports an authorization or
// takeover interruption rather than closing the channel silently.
func (h *HTTPHandler) observeStream(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "sessionID")
	modalities, err := driver.NormalizeObservationModalities(r.URL.Query()["modality"])
	if err != nil {
		writeErrorStatus(w, http.StatusBadRequest, err)
		return
	}
	controller := http.NewResponseController(w)
	opened := false
	onOpen := func() {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Accel-Buffering", "no")
		w.Header().Set("Connection", "keep-alive")
		w.WriteHeader(http.StatusOK)
		_ = controller.Flush()
		opened = true
	}
	publish := func(event ObservationEvent) error {
		payload, err := json.Marshal(event)
		if err != nil {
			return nil
		}
		_ = controller.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if _, err := w.Write(append(append([]byte("data: "), payload...), '\n', '\n')); err != nil {
			return err
		}
		if controller.Flush() != nil {
			return io.EOF
		}
		return nil
	}
	err = h.Broker.StreamObservations(r.Context(), sessionID, modalities, onOpen, publish)
	if err == nil || errors.Is(err, io.EOF) || r.Context().Err() != nil {
		return
	}
	if !opened {
		writeError(w, err)
		return
	}
	reason, nextAction := observationStreamInterruption(err)
	payload, marshalErr := json.Marshal(ObservationEvent{
		SessionID: sessionID, Modality: modalities[0], Kind: "gap",
		ObservedAt: time.Now().UTC(), Reason: reason, NextAction: nextAction,
	})
	if marshalErr != nil {
		return
	}
	_ = controller.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, _ = w.Write(append(append([]byte("data: "), payload...), '\n', '\n'))
	_ = controller.Flush()
}

func observationStreamInterruption(err error) (string, string) {
	switch {
	case errors.Is(err, errSessionBusy):
		return "human control has taken over the browser session", "Release human control and observe the current page again."
	case errors.Is(err, errPrivateInputRequired):
		return "private content is visible in the selected tab", "Complete private entry in Chrome and observe the page again."
	case errors.Is(err, errObservationInterrupted):
		return "selected-tab observation was interrupted", "Reconnect the tab and observe the page again."
	case errors.Is(err, errObservationUnavailable):
		return "selected-tab observation is unavailable", "Update the Vrooli Chrome extension or reconnect the tab, then observe again."
	case errors.Is(err, ErrSessionNotOwned):
		return "browser session ownership ended", "Reopen or reattach the browser session before observing again."
	case errors.Is(err, sessionpermission.ErrDenied) || strings.Contains(strings.ToLower(err.Error()), "authorize") || strings.Contains(strings.ToLower(err.Error()), "permission"):
		return "browser observation authorization was revoked", "Reauthorize the session and observe the current page again."
	default:
		return "browser observation stream ended", "Check the session status and reconnect if the page is still open."
	}
}

func (h *HTTPHandler) act(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Instruction struct {
			Index  int             `json:"index"`
			NodeID string          `json:"node_id"`
			Action json.RawMessage `json:"action"`
		} `json:"instruction"`
		TargetURL       string `json:"target_url,omitempty"`
		ApprovalReceipt string `json:"approval_receipt,omitempty"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	var action actionsv1.ActionDefinition
	if err := protojson.Unmarshal(request.Instruction.Action, &action); err != nil {
		writeError(w, fmt.Errorf("decode typed browser action: %w", err))
		return
	}
	// Live requests cannot inject execution context, preload HTML or trusted metadata.
	instruction := contracts.CompiledInstruction{Index: request.Instruction.Index, NodeID: request.Instruction.NodeID, Action: &action}
	response, err := h.Broker.Act(r.Context(), chi.URLParam(r, "sessionID"), ActRequest{
		Instruction: instruction, TargetURL: request.TargetURL, ApprovalReceipt: request.ApprovalReceipt,
	})
	writeResponse(w, response, err)
}

func (h *HTTPHandler) trace(w http.ResponseWriter, r *http.Request) {
	response, err := h.Broker.Trace(r.Context(), chi.URLParam(r, "sessionID"))
	writeResponse(w, response, err)
}

// draftTrace previews a session trace without writing to a run or project.
type traceDraftInput struct {
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Assertions  []json.RawMessage `json:"assertions"`
}

func (h *HTTPHandler) draftTrace(w http.ResponseWriter, r *http.Request) {
	var request traceDraftInput
	if !decodeJSON(w, r, &request) {
		return
	}
	response, err := h.Broker.previewTrace(r.Context(), chi.URLParam(r, "sessionID"), request)
	writeResponse(w, response, err)
}

func (b *Broker) previewTrace(ctx context.Context, sessionID string, request traceDraftInput) (traceDraftHTTPResponse, error) {
	if strings.TrimSpace(request.Name) == "" || len(request.Assertions) == 0 {
		return traceDraftHTTPResponse{}, errors.New("name and at least one typed assertion are required")
	}
	assertions, err := decodeActionDefinitions(request.Assertions)
	if err != nil {
		return traceDraftHTTPResponse{}, fmt.Errorf("decode typed assertions: %w", err)
	}
	response, err := b.DraftTrace(ctx, sessionID, PromoteRequest{Name: strings.TrimSpace(request.Name), Description: strings.TrimSpace(request.Description), Assertions: assertions})
	return encodeTraceDraftResponse(response, err)
}

func (h *HTTPHandler) promote(w http.ResponseWriter, r *http.Request) {
	var request struct {
		ProjectID   string            `json:"project_id"`
		Name        string            `json:"name"`
		Description string            `json:"description,omitempty"`
		Assertions  []json.RawMessage `json:"assertions"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	assertions, err := decodeActionDefinitions(request.Assertions)
	if err != nil {
		writeErrorStatus(w, http.StatusBadRequest, fmt.Errorf("decode typed assertions: %w", err))
		return
	}
	response, err := SavePromotedTrace(r.Context(), h.Broker, h.Workflows, h.ProjectScopes, chi.URLParam(r, "sessionID"), PromoteRequest{
		Name: strings.TrimSpace(request.Name), Description: strings.TrimSpace(request.Description), ProjectID: request.ProjectID, Assertions: assertions,
	})
	writeTraceDraftResponse(w, response, err)
}

func decodeActionDefinitions(encoded []json.RawMessage) ([]*actionsv1.ActionDefinition, error) {
	definitions := make([]*actionsv1.ActionDefinition, 0, len(encoded))
	for index, raw := range encoded {
		var action actionsv1.ActionDefinition
		if err := (protojson.UnmarshalOptions{}).Unmarshal(raw, &action); err != nil {
			return nil, fmt.Errorf("assertion %d: %w", index+1, err)
		}
		definitions = append(definitions, &action)
	}
	return definitions, nil
}

type traceDraftHTTPResponse struct {
	DraftDigest        string                 `json:"draft_digest"`
	Evidence           []TraceCompileEvidence `json:"evidence"`
	TraceID            string                 `json:"trace_id"`
	SessionID          string                 `json:"session_id"`
	WorkflowID         string                 `json:"workflow_id,omitempty"`
	WorkflowVersion    int32                  `json:"workflow_version,omitempty"`
	Definition         json.RawMessage        `json:"definition"`
	RequiredParameters []Parameter            `json:"required_parameters"`
	ActionCount        int                    `json:"action_count"`
}

func writeTraceDraftResponse(w http.ResponseWriter, response PromotedFlow, err error) {
	encoded, err := encodeTraceDraftResponse(response, err)
	writeResponse(w, encoded, err)
}

func encodeTraceDraftResponse(response PromotedFlow, err error) (traceDraftHTTPResponse, error) {
	if err != nil {
		return traceDraftHTTPResponse{}, err
	}
	definition, err := protojson.Marshal(response.Definition)
	if err != nil {
		return traceDraftHTTPResponse{}, fmt.Errorf("encode typed workflow draft: %w", err)
	}
	return traceDraftHTTPResponse{
		DraftDigest: response.DraftDigest, Evidence: response.Evidence, TraceID: response.TraceID,
		SessionID: response.SessionID, WorkflowID: response.WorkflowID, WorkflowVersion: response.WorkflowVersion,
		Definition: definition, RequiredParameters: response.RequiredParameters, ActionCount: response.ActionCount,
	}, nil
}

func (h *HTTPHandler) validateRunProgram(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Version int32 `json:"workflow_version"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	result, err := h.Broker.ReadPromotedRun(r.Context(), chi.URLParam(r, "sessionID"), chi.URLParam(r, "workflowID"), request.Version)
	writeTraceDraftResponse(w, result, err)
}

func (h *HTTPHandler) repairRunProgram(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Version int32 `json:"workflow_version"`
		SelectorRepair
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	result, err := h.Broker.runProgram(r.Context(), chi.URLParam(r, "sessionID"), chi.URLParam(r, "workflowID"), request.Version, &request.SelectorRepair)
	writeTraceDraftResponse(w, result, err)
}

func (h *HTTPHandler) replayPromotedWorkflow(w http.ResponseWriter, r *http.Request) {
	var request struct {
		WorkflowVersion int32             `json:"workflow_version"`
		Parameters      map[string]string `json:"parameters"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.WorkflowVersion <= 0 {
		writeErrorStatus(w, http.StatusBadRequest, errors.New("positive workflow_version is required for deterministic replay"))
		return
	}
	workflowID := chi.URLParam(r, "workflowID")
	loaded, err := LoadPromotedWorkflow(r.Context(), h.Broker, h.Workflows, h.ProjectScopes, chi.URLParam(r, "sessionID"), workflowID, request.WorkflowVersion)
	if err != nil {
		writeErrorStatus(w, http.StatusPreconditionFailed, errors.New("saved workflow is unavailable or project scope was denied"))
		return
	}
	result, err := h.Broker.ReplayPromotedFlow(r.Context(), chi.URLParam(r, "sessionID"), loaded.GetWorkflow().GetFlowDefinition(), request.Parameters)
	writeResponse(w, map[string]any{"result": result, "workflow_id": loaded.GetWorkflow().GetId(), "workflow_version": loaded.GetWorkflow().GetVersion()}, err)
}

func (h *HTTPHandler) close(w http.ResponseWriter, r *http.Request) {
	if err := h.Broker.Close(r.Context(), chi.URLParam(r, "sessionID")); err != nil {
		if errors.Is(err, errClosedWithoutAttestation) {
			// The driver lease has ended and the run transcript is recorded.
			// Never claim attested evidence or invite a retry of the browser operation.
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{"closed": true, "evidence_warning": "Trusted service attestation unavailable. No settlement confirmed."})
			return
		}
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) listHarnesses(w http.ResponseWriter, _ *http.Request) {
	if h.Harnesses == nil {
		writeError(w, errors.New("harness registry unavailable"))
		return
	}
	writeResponse(w, h.Harnesses.List(), nil)
}

func (h *HTTPHandler) qualify(w http.ResponseWriter, r *http.Request) {
	if h.Harnesses == nil {
		writeError(w, errors.New("harness registry unavailable"))
		return
	}
	ctx, id := r.Context(), chi.URLParam(r, "sessionID")
	if err := h.Broker.allowHarness(ctx, id); err != nil {
		writeErrorStatus(w, http.StatusForbidden, errActiveHarnessRequired)
		return
	}
	result := h.Harnesses.Qualify(chi.URLParam(r, "adapterID"), func() error {
		_, err := h.Broker.AccessibilityTree(ctx, id)
		return err
	})
	writeResponse(w, result, nil)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(w, err)
		return false
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		writeError(w, errors.New("request body must contain one JSON value"))
		return false
	}
	return true
}

func writeResponse(w http.ResponseWriter, value any, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func writeBrowserRejection(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(browserinteraction.Reject(status, code))
}

func writeError(w http.ResponseWriter, err error) {
	var failure *driver.Error
	switch {
	case errors.Is(err, ErrBrowserActionFailed):
		writeBrowserRejection(w, http.StatusUnprocessableEntity, "BROWSER_ACTION_FAILED")
		return
	case errors.Is(err, errSessionBusy):
		writeBrowserRejection(w, http.StatusConflict, errSessionBusy.Error())
		return
	case errors.Is(err, errReferenceStale):
		writeBrowserRejection(w, http.StatusConflict, errReferenceStale.Error())
		return
	case errors.Is(err, errPrivateInputRequired):
		writeBrowserRejection(w, http.StatusForbidden, errPrivateInputRequired.Error())
		return
	case errors.Is(err, errObservationUnavailable):
		writeErrorStatus(w, http.StatusServiceUnavailable, err)
		return
	case errors.As(err, &failure):
		if failure.Status < 400 || failure.Status >= 500 {
			writeBrowserRejection(w, http.StatusBadGateway, "OUTCOME_UNKNOWN")
			return
		}
		var envelope struct{ Error struct{ Code string } }
		if len(failure.Message) <= 4096 {
			_ = json.Unmarshal([]byte(failure.Message), &envelope)
		}
		writeBrowserRejection(w, failure.Status, envelope.Error.Code)
		return
	}
	status := http.StatusBadRequest
	if errors.Is(err, sessionpermission.ErrDenied) || strings.Contains(strings.ToLower(err.Error()), "authorize") || strings.Contains(strings.ToLower(err.Error()), "permission") {
		status = http.StatusForbidden
	}
	if errors.Is(err, ErrSessionNotOwned) {
		status = http.StatusNotFound
	}
	if errors.Is(err, ErrAuthorizerRequired) || errors.Is(err, ErrExtensionOwnerUnavailable) {
		status = http.StatusServiceUnavailable
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}
