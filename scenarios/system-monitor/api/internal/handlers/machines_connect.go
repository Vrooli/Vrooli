package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/scopecatalog"
	pairingpb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing"
	registrypb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/apierrors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/httputil"
)

var errBridgeUnavailable = errors.New("bridge is unavailable")

const pairingCodeTTLSeconds = 600

type machineConnectView struct {
	BridgeAvailable     bool                 `json:"bridge_available"`
	EnrollmentAvailable bool                 `json:"enrollment_available"`
	Error               string               `json:"error,omitempty"`
	Local               *machineBridgeView   `json:"local,omitempty"`
	PendingRequests     []pairingRequestView `json:"pending_requests"`
	Presets             []pairingPresetView  `json:"presets"`
}

type pairingRequestView struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	OS                string   `json:"os,omitempty"`
	Arch              string   `json:"arch,omitempty"`
	Endpoint          string   `json:"endpoint,omitempty"`
	ConfirmationWords []string `json:"confirmation_words"`
	KeyFingerprint    string   `json:"key_fingerprint,omitempty"`
	CreatedAt         string   `json:"created_at,omitempty"`
}

type pairingPresetView struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Scopes      []string `json:"scopes"`
	GrantLevel  string   `json:"grant_level,omitempty"`
	Elevated    bool     `json:"elevated,omitempty"`
	Withholds   []string `json:"withholds,omitempty"`
}

type pairingCodeRequest struct {
	Name   string `json:"name"`
	Preset string `json:"preset"`
}

type pairingCodeResponse struct {
	Code                  string   `json:"code"`
	ControlPlanePublicKey string   `json:"control_plane_public_key"`
	ExpiresAt             string   `json:"expires_at,omitempty"`
	Preset                string   `json:"preset"`
	Scopes                []string `json:"scopes"`
}

type pairingDecisionRequest struct {
	Approve           bool     `json:"approve"`
	Preset            string   `json:"preset"`
	ConfirmationWords []string `json:"confirmation_words"`
}

type pairingDecisionResponse struct {
	NodeID   string `json:"node_id,omitempty"`
	Approved bool   `json:"approved"`
}

type grantAccessResponse struct {
	ID         string   `json:"id"`
	ReadAccess bool     `json:"read_access"`
	GrantLevel string   `json:"grant_level"`
	Grant      string   `json:"grant"`
	Scopes     []string `json:"scopes"`
}

type machineUpdateResponse struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	ReadAccess bool     `json:"read_access"`
	GrantLevel string   `json:"grant_level"`
	Grant      string   `json:"grant"`
	Scopes     []string `json:"scopes"`
}

type renameMachineRequest struct {
	Name string `json:"name"`
}

type applyPermissionsRequest struct {
	Preset  string `json:"preset"`
	Confirm bool   `json:"confirm"`
}

type forgetMachineRequest struct {
	ConfirmName string `json:"confirm_name"`
}

type forgetMachineResponse struct {
	ID      string `json:"id"`
	Removed bool   `json:"removed"`
}

// HandleMachineConnect returns the local Bridge enrollment, pending join
// requests and the permission presets Bridge offers. Pairing itself stays in
// Bridge, which owns credentials and approval; Vega presents the governed
// workflow beside the fleet.
func (h *MetricsHandler) HandleMachineConnect(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	view := machineConnectView{
		PendingRequests: []pairingRequestView{},
		Presets:         []pairingPresetView{},
	}
	if h.bridge == nil {
		view.Error = "Vrooli Bridge is not configured for this installation."
		_ = httputil.JSON(w, view)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()

	var nodes []*registrypb.Node
	var nodeErr error
	var enrollment nodereach.Enrollment
	var enrollmentErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		nodes, nodeErr = h.bridge.List(ctx, 5*time.Second)
	}()
	go func() {
		defer wg.Done()
		enrollment, enrollmentErr = h.bridge.ListEnrollment(ctx, false, 5*time.Second)
	}()
	wg.Wait()

	if nodeErr != nil {
		view.Error = "Vrooli Bridge is unavailable."
		_ = httputil.JSON(w, view)
		return
	}
	view.BridgeAvailable = true
	var local *registrypb.Node
	for _, node := range nodes {
		if node == nil || node.GetKind() != registrypb.NodeKind_NODE_KIND_CONTROL_PLANE || node.GetId() == "" {
			continue
		}
		if local == nil || preferLocalNode(node, local) {
			local = node
		}
	}
	if local != nil {
		view.Local = bridgeView(local)
	}
	if enrollmentErr != nil {
		view.EnrollmentAvailable = false
		view.Error = "Pairing state is unavailable. Check Vrooli Bridge and retry."
		_ = httputil.JSON(w, view)
		return
	}
	view.EnrollmentAvailable = true
	view.Presets = presetViews(enrollment.Presets)
	for _, request := range enrollment.Requests {
		if request == nil || request.GetId() == "" {
			continue
		}
		row := pairingRequestView{
			ID:                request.GetId(),
			Name:              firstNonEmpty(request.GetName(), request.GetId()),
			OS:                request.GetOs(),
			Arch:              request.GetArch(),
			Endpoint:          request.GetEndpoint(),
			ConfirmationWords: append([]string(nil), request.GetConfirmationWords()...),
			KeyFingerprint:    request.GetKeyFingerprint(),
		}
		if request.GetCreatedAt().IsValid() {
			row.CreatedAt = request.GetCreatedAt().AsTime().UTC().Format(time.RFC3339)
		}
		view.PendingRequests = append(view.PendingRequests, row)
	}
	_ = httputil.JSON(w, view)
}

// HandleIssueMachinePairingCode mints a one-time join code with a scope set
// resolved from Bridge's own presets. The browser never submits arbitrary
// grants, so a malformed request cannot widen the permission ceiling.
func (h *MetricsHandler) HandleIssueMachinePairingCode(w http.ResponseWriter, r *http.Request) {
	if !h.requireMachineMutationOperator(w, r) {
		return
	}
	if h.bridge == nil {
		httputil.HandleError(w, h.log, r, apierrors.Unavailable("Vrooli Bridge"))
		return
	}
	var input pairingCodeRequest
	if err := decodeJSONBody(r, &input); err != nil {
		httputil.HandleError(w, h.log, r, apierrors.Validation("body", err.Error()))
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len(input.Name) > 128 || strings.ContainsAny(input.Name, "\r\n\t") {
		httputil.HandleError(w, h.log, r, apierrors.Validation("name", "provide a machine name up to 128 characters"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	preset, presetErr := h.resolvePreset(ctx, input.Preset)
	if presetErr != nil {
		httputil.HandleError(w, h.log, r, presetErr)
		return
	}
	issued, err := h.bridge.IssueCode(ctx, nodereach.CodeRequest{
		Name: input.Name, Scopes: preset.Scopes, TTLSeconds: pairingCodeTTLSeconds,
	}, 5*time.Second)
	if err != nil {
		h.writeBridgeError(w, r, err, "issue a pairing code")
		return
	}
	response := pairingCodeResponse{
		Code: issued.GetCode(), ControlPlanePublicKey: issued.GetControlPlanePublicKey(),
		Preset: preset.Name, Scopes: append([]string(nil), preset.Scopes...),
	}
	if issued.GetExpiresAt().IsValid() {
		response.ExpiresAt = issued.GetExpiresAt().AsTime().UTC().Format(time.RFC3339)
	}
	_ = httputil.JSON(w, response)
}

// HandleDecideMachinePairing approves or rejects one pending join request.
// Approval requires both a server-resolved preset and the confirmation words
// the joining machine displayed; Bridge validates those words again.
func (h *MetricsHandler) HandleDecideMachinePairing(w http.ResponseWriter, r *http.Request) {
	if !h.requireMachineMutationOperator(w, r) {
		return
	}
	if h.bridge == nil {
		httputil.HandleError(w, h.log, r, apierrors.Unavailable("Vrooli Bridge"))
		return
	}
	requestID := strings.TrimSpace(r.PathValue("id"))
	if requestID == "" || len(requestID) > 256 {
		httputil.HandleError(w, h.log, r, apierrors.Validation("id", "provide a pairing request id"))
		return
	}
	var input pairingDecisionRequest
	if err := decodeJSONBody(r, &input); err != nil {
		httputil.HandleError(w, h.log, r, apierrors.Validation("body", err.Error()))
		return
	}
	decision := nodereach.DecideRequest{RequestID: requestID, Approve: input.Approve}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	if input.Approve {
		words := make([]string, 0, len(input.ConfirmationWords))
		for _, word := range input.ConfirmationWords {
			if trimmed := strings.TrimSpace(word); trimmed != "" {
				words = append(words, trimmed)
			}
		}
		if len(words) == 0 {
			httputil.HandleError(w, h.log, r, apierrors.Validation("confirmation_words", "confirm the words shown on the joining machine"))
			return
		}
		preset, err := h.resolvePreset(ctx, input.Preset)
		if err != nil {
			httputil.HandleError(w, h.log, r, err)
			return
		}
		decision.Scopes = preset.Scopes
		decision.ConfirmationWords = words
	}
	nodeID, err := h.bridge.Decide(ctx, decision, 5*time.Second)
	if err != nil {
		h.writeBridgeError(w, r, err, "decide the pairing request")
		return
	}
	_ = httputil.JSON(w, pairingDecisionResponse{NodeID: nodeID, Approved: input.Approve})
}

// HandleGrantMachineMonitorAccess adds the minimum read scopes Vega needs to a
// connected node, preserving every existing grant. It repairs the common
// "online but no read access" state without granting write or destructive
// authority.
func (h *MetricsHandler) HandleGrantMachineMonitorAccess(w http.ResponseWriter, r *http.Request) {
	if !h.requireMachineMutationOperator(w, r) {
		return
	}
	if h.bridge == nil {
		httputil.HandleError(w, h.log, r, apierrors.Unavailable("Vrooli Bridge"))
		return
	}
	nodeID := strings.TrimSpace(r.PathValue("id"))
	if nodeID == "" || nodeID == "." || nodeID == ".." || strings.ContainsAny(nodeID, "/\\") {
		httputil.HandleError(w, h.log, r, apierrors.Validation("id", "select a linked machine"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	node, err := h.bridge.GetNode(ctx, nodeID, 5*time.Second)
	if err != nil {
		h.writeBridgeError(w, r, err, "read the machine grant")
		return
	}
	if node.GetRevokedAt() != nil {
		httputil.HandleError(w, h.log, r, apierrors.Validation("machine", "relink this machine in Bridge before granting access"))
		return
	}
	scopes := append([]string(nil), node.GetScopes()...)
	if !hasMachineScope(scopes, "read") {
		required := monitoringReadScopes()
		for _, scope := range required {
			if !hasScope(scopes, scope) {
				scopes = append(scopes, scope)
			}
		}
		updated, updateErr := h.bridge.SetScopes(ctx, nodeID, scopes, 5*time.Second)
		if updateErr != nil {
			h.writeBridgeError(w, r, updateErr, "update the machine grant")
			return
		}
		if updated != nil {
			scopes = append([]string(nil), updated.GetScopes()...)
		}
	}
	level, summary := grantSummary(scopes)
	_ = httputil.JSON(w, grantAccessResponse{
		ID: nodeID, ReadAccess: hasMachineScope(scopes, "read"), GrantLevel: level, Grant: summary,
		Scopes: scopes,
	})
}

// HandleRenameMachine changes the owner-visible label of one linked machine
// through Bridge's compare-and-set update, preserving its grant and transport
// fields. The local control-plane enrollment stays managed in Bridge.
func (h *MetricsHandler) HandleRenameMachine(w http.ResponseWriter, r *http.Request) {
	if !h.requireMachineMutationOperator(w, r) {
		return
	}
	if h.bridge == nil {
		httputil.HandleError(w, h.log, r, apierrors.Unavailable("Vrooli Bridge"))
		return
	}
	nodeID, ok := machinePathID(r)
	if !ok {
		httputil.HandleError(w, h.log, r, apierrors.Validation("id", "select a linked machine"))
		return
	}
	var input renameMachineRequest
	if err := decodeJSONBody(r, &input); err != nil {
		httputil.HandleError(w, h.log, r, apierrors.Validation("body", err.Error()))
		return
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || len(name) > 128 || strings.ContainsAny(name, "\r\n\t") {
		httputil.HandleError(w, h.log, r, apierrors.Validation("name", "provide a machine name up to 128 characters"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	node, err := h.bridge.GetNode(ctx, nodeID, 5*time.Second)
	if err != nil {
		h.writeBridgeError(w, r, err, "read the machine")
		return
	}
	if err := requireManagedNode(node); err != nil {
		httputil.HandleError(w, h.log, r, err)
		return
	}
	updated, err := h.bridge.Rename(ctx, nodeID, name, 5*time.Second)
	if err != nil {
		h.writeBridgeError(w, r, err, "rename the machine")
		return
	}
	_ = httputil.JSON(w, machineUpdateView(updated))
}

// HandleApplyMachinePermissions replaces a linked node's grant with one
// server-resolved Bridge permission preset. Presets that add write or
// destructive authority require an explicit confirmation; Bridge still owns
// preset validation and the revision-guarded update.
func (h *MetricsHandler) HandleApplyMachinePermissions(w http.ResponseWriter, r *http.Request) {
	if !h.requireMachineMutationOperator(w, r) {
		return
	}
	if h.bridge == nil {
		httputil.HandleError(w, h.log, r, apierrors.Unavailable("Vrooli Bridge"))
		return
	}
	nodeID, ok := machinePathID(r)
	if !ok {
		httputil.HandleError(w, h.log, r, apierrors.Validation("id", "select a linked machine"))
		return
	}
	var input applyPermissionsRequest
	if err := decodeJSONBody(r, &input); err != nil {
		httputil.HandleError(w, h.log, r, apierrors.Validation("body", err.Error()))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	node, err := h.bridge.GetNode(ctx, nodeID, 5*time.Second)
	if err != nil {
		h.writeBridgeError(w, r, err, "read the machine grant")
		return
	}
	if err := requireManagedNode(node); err != nil {
		httputil.HandleError(w, h.log, r, err)
		return
	}
	preset, presetErr := h.resolvePreset(ctx, input.Preset)
	if presetErr != nil {
		httputil.HandleError(w, h.log, r, presetErr)
		return
	}
	if preset.Elevated && !input.Confirm {
		httputil.HandleError(w, h.log, r, apierrors.Validation("confirm", "confirm write or destructive authority before applying this permission"))
		return
	}
	if sameScopeSet(node.GetScopes(), preset.Scopes) {
		_ = httputil.JSON(w, machineUpdateView(node))
		return
	}
	updated, err := h.bridge.SetScopes(ctx, nodeID, preset.Scopes, 5*time.Second)
	if err != nil {
		h.writeBridgeError(w, r, err, "update the machine grant")
		return
	}
	_ = httputil.JSON(w, machineUpdateView(updated))
}

// HandleForgetMachine revokes and removes one linked Bridge node. The operator
// confirms the machine name so a destructive fleet action cannot be triggered
// by a stray click; Bridge's Forget sequence revokes before removing.
func (h *MetricsHandler) HandleForgetMachine(w http.ResponseWriter, r *http.Request) {
	if !h.requireMachineMutationOperator(w, r) {
		return
	}
	if h.bridge == nil {
		httputil.HandleError(w, h.log, r, apierrors.Unavailable("Vrooli Bridge"))
		return
	}
	nodeID, ok := machinePathID(r)
	if !ok {
		httputil.HandleError(w, h.log, r, apierrors.Validation("id", "select a linked machine"))
		return
	}
	var input forgetMachineRequest
	if err := decodeJSONBody(r, &input); err != nil {
		httputil.HandleError(w, h.log, r, apierrors.Validation("body", err.Error()))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	node, err := h.bridge.GetNode(ctx, nodeID, 5*time.Second)
	if err != nil {
		h.writeBridgeError(w, r, err, "read the machine")
		return
	}
	if err := rejectLocalBridgeNode(node); err != nil {
		httputil.HandleError(w, h.log, r, err)
		return
	}
	name := firstNonEmpty(node.GetName(), node.GetId())
	if !strings.EqualFold(strings.TrimSpace(input.ConfirmName), strings.TrimSpace(name)) {
		httputil.HandleError(w, h.log, r, apierrors.Validation("confirm_name", "type the machine name to confirm removal"))
		return
	}
	if err := h.bridge.Forget(ctx, nodeID, 5*time.Second); err != nil {
		h.writeBridgeError(w, r, err, "remove the machine")
		return
	}
	_ = httputil.JSON(w, forgetMachineResponse{ID: nodeID, Removed: true})
}

func machinePathID(r *http.Request) (string, bool) {
	nodeID := strings.TrimSpace(r.PathValue("id"))
	if nodeID == "" || nodeID == "." || nodeID == ".." || strings.ContainsAny(nodeID, "/\\") {
		return "", false
	}
	return nodeID, true
}

func requireManagedNode(node *registrypb.Node) *apierrors.APIError {
	if err := rejectLocalBridgeNode(node); err != nil {
		return err
	}
	if node.GetRevokedAt() != nil {
		return apierrors.Validation("machine", "this machine is revoked; forget it or relink it in Bridge")
	}
	return nil
}

func rejectLocalBridgeNode(node *registrypb.Node) *apierrors.APIError {
	if node.GetKind() == registrypb.NodeKind_NODE_KIND_CONTROL_PLANE {
		return apierrors.Validation("machine", "manage this computer through its local Bridge enrollment")
	}
	return nil
}

func machineUpdateView(node *registrypb.Node) machineUpdateResponse {
	level, summary := grantSummary(node.GetScopes())
	return machineUpdateResponse{
		ID: node.GetId(), Name: firstNonEmpty(node.GetName(), node.GetId()),
		ReadAccess: hasMachineScope(node.GetScopes(), "read"), GrantLevel: level, Grant: summary,
		Scopes: append([]string(nil), node.GetScopes()...),
	}
}

func sameScopeSet(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	counts := make(map[string]int, len(left))
	for _, scope := range left {
		counts[strings.TrimSpace(scope)]++
	}
	for _, scope := range right {
		key := strings.TrimSpace(scope)
		if counts[key] == 0 {
			return false
		}
		counts[key]--
	}
	return true
}

func monitoringReadScopes() []string {
	required := []string{"system-monitor:read"}
	transport, ok := scopecatalog.TransportScope("system-monitor:read")
	if ok && transport != "" && transport != "system-monitor:read" {
		required = append(required, transport)
	}
	return required
}

func hasScope(scopes []string, required string) bool {
	return scopecatalog.MatchCapability(scopes, required)
}

func (h *MetricsHandler) resolvePreset(ctx context.Context, name string) (pairingPresetView, *apierrors.APIError) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "read-only"
	}
	enrollment, err := h.bridge.ListEnrollment(ctx, false, 5*time.Second)
	if err != nil {
		return pairingPresetView{}, apierrors.Unavailable("Vrooli Bridge")
	}
	for _, preset := range enrollment.Presets {
		if preset == nil || preset.GetName() != name {
			continue
		}
		if len(preset.GetScopes()) == 0 {
			return pairingPresetView{}, apierrors.Validation("preset", "the selected permission preset grants no scopes")
		}
		return presetView(preset), nil
	}
	return pairingPresetView{}, apierrors.Validation("preset", "choose a permission preset offered by Vrooli Bridge")
}

func presetViews(presets []*pairingpb.PermissionPreset) []pairingPresetView {
	out := make([]pairingPresetView, 0, len(presets))
	for _, preset := range presets {
		if preset == nil || preset.GetName() == "" {
			continue
		}
		out = append(out, presetView(preset))
	}
	return out
}

func presetView(preset *pairingpb.PermissionPreset) pairingPresetView {
	level, _ := grantSummary(preset.GetScopes())
	return pairingPresetView{
		Name: preset.GetName(), Description: preset.GetDescription(),
		Scopes:     append([]string(nil), preset.GetScopes()...),
		GrantLevel: level,
		Elevated:   presetRequiresConfirmation(preset.GetScopes()),
		Withholds:  append([]string(nil), preset.GetWithholds()...),
	}
}

func presetRequiresConfirmation(scopes []string) bool {
	return scopecatalog.MatchCapability(scopes, "system-monitor:write") ||
		scopecatalog.MatchCapability(scopes, "system-monitor:destructive")
}

func decodeJSONBody(r *http.Request, out any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return errors.New("provide a valid JSON request body")
	}
	return nil
}

func (h *MetricsHandler) writeBridgeError(w http.ResponseWriter, r *http.Request, err error, action string) {
	switch {
	case nodereach.IsKind(err, nodereach.ErrInvalidRequest):
		httputil.HandleError(w, h.log, r, apierrors.Validation("machine", "the machine state changed or the confirmation did not match; refresh and retry"))
	case nodereach.IsKind(err, nodereach.ErrNodeNotFound):
		httputil.HandleError(w, h.log, r, apierrors.NotFound("machine", "requested"))
	default:
		httputil.HandleError(w, h.log, r, apierrors.Unavailable("Vrooli Bridge"))
	}
	_ = action
}
