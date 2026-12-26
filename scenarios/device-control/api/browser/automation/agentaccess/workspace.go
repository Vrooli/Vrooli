package agentaccess

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

const (
	workspaceHandlePrefix           = "workspace."
	workspaceTargetCredentialHeader = "X-Vrooli-Workspace-Target-Credential"
	browserGrantHeader              = "X-Vrooli-Browser-Grant-Receipt"
)

type workspaceTargetCredentialsKey struct{}

type workspaceTargetCredentials struct{ token, grantReceipt string }

func nativeWorkspaceCredentials(ctx context.Context) (workspaceTargetCredentials, bool) {
	credentials, ok := ctx.Value(workspaceTargetCredentialsKey{}).(workspaceTargetCredentials)
	return credentials, ok
}

// SetManagedTargets wires the owner of persistent browser contexts into the
// same authenticated toolbox used by run-scoped browser sessions.
func (b *Broker) SetManagedTargets(service *browsertargets.Service, authority *AgentManagerRunContext) {
	b.workspace, b.workspaceAuthority = service, authority
	if service != nil && authority != nil {
		service.SetNativeAssignmentStatus(authority.nativeBrowserAssignmentActive)
	}
}

func workspaceHandle(targetID uuid.UUID, controlID string) string {
	return workspaceHandlePrefix + targetID.String() + "." + controlID
}

func parseWorkspaceHandle(handle string) (uuid.UUID, string, error) {
	target, control, ok := strings.Cut(strings.TrimPrefix(handle, workspaceHandlePrefix), ".")
	targetID, targetErr := uuid.Parse(target)
	controlID, controlErr := uuid.Parse(control)
	if !ok || targetErr != nil || controlErr != nil || targetID == uuid.Nil || controlID == uuid.Nil ||
		workspaceHandle(targetID, controlID.String()) != handle {
		return uuid.Nil, "", ErrSessionNotOwned
	}
	return targetID, controlID.String(), nil
}

var errWorkspaceRunRevoked = errors.New("active Agent Manager workspace browser grant required")

func (a *AgentManagerRunContext) nativeBrowserAssignmentActive(ctx context.Context, binding browsertargets.RunBinding) (bool, error) {
	endpoint, client, err := a.endpoint("/api/v1/browser/targets/native-status")
	if err != nil {
		return false, ErrAuthorizerRequired
	}
	payload, err := json.Marshal(struct {
		TargetID     uuid.UUID `json:"target_id"`
		RunID        uuid.UUID `json:"run_id"`
		Owner        string    `json:"owner_key"`
		GrantReceipt string    `json:"grant_receipt"`
		ExpiresAt    time.Time `json:"expires_at"`
	}{binding.TargetID, binding.RunID, binding.Owner, binding.GrantReceipt, binding.ExpiresAt})
	if err != nil {
		return false, ErrAuthorizerRequired
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(payload))
	if err != nil {
		return false, ErrAuthorizerRequired
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := queryWorkspaceAuthority(client, req)
	if err != nil {
		return false, ErrAuthorizerRequired
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		return false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return false, ErrAuthorizerRequired
	}
	var result struct {
		Active *bool `json:"active"`
	}
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 4<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&result) != nil || decoder.Decode(new(any)) != io.EOF || result.Active == nil {
		return false, ErrAuthorizerRequired
	}
	return *result.Active, nil
}

func queryWorkspaceAuthority(client *http.Client, req *http.Request) (*http.Response, error) {
	// The run credentials are for the configured Agent Manager only.
	ownerClient := *client
	ownerClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return ownerClient.Do(req)
}

func (a *AgentManagerRunContext) resolveBrowserTarget(ctx context.Context, targetID uuid.UUID) (browsertargets.AgentPolicy, error) {
	native, isNative := nativeWorkspaceCredentials(ctx)
	credentialHeader, token, grant := workspaceTargetCredentialHeader, native.token, native.grantReceipt
	if !isNative {
		credentials, err := credentialsFromContext(ctx)
		if err != nil {
			return browsertargets.AgentPolicy{}, sessionpermission.ErrDenied
		}
		credentialHeader, token, grant = "X-Agent-Identity-Token", credentials.identityToken, credentials.grantReceipt
	}
	endpoint, client, err := a.endpoint("/api/v1/browser/targets/authorize")
	if err != nil {
		return browsertargets.AgentPolicy{}, ErrAuthorizerRequired
	}
	payload, err := json.Marshal(map[string]uuid.UUID{"target_id": targetID})
	if err != nil {
		return browsertargets.AgentPolicy{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(payload))
	if err != nil {
		return browsertargets.AgentPolicy{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(credentialHeader, token)
	req.Header.Set(browserGrantHeader, grant)
	resp, err := queryWorkspaceAuthority(client, req)
	if err != nil {
		return browsertargets.AgentPolicy{}, ErrAuthorizerRequired
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
			return browsertargets.AgentPolicy{}, fmt.Errorf("%w: %w", sessionpermission.ErrDenied, errWorkspaceRunRevoked)
		}
		return browsertargets.AgentPolicy{}, ErrAuthorizerRequired
	}
	var response struct {
		TargetID            uuid.UUID `json:"target_id"`
		RunID               uuid.UUID `json:"run_id"`
		Owner               string    `json:"owner_key"`
		GrantReceipt        string    `json:"grant_receipt"`
		ProfileID           string    `json:"profile_id"`
		View                bool      `json:"view"`
		AllowedOrigins      []string  `json:"allowed_origins"`
		MaxActions          int64     `json:"max_actions"`
		MaxBytes            int64     `json:"max_bytes"`
		InvocationStartedAt time.Time `json:"invocation_started_at"`
		ExpiresAt           time.Time `json:"expires_at"`
		Native              bool      `json:"native,omitempty"`
	}
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&response) != nil || decoder.Decode(new(any)) != io.EOF {
		return browsertargets.AgentPolicy{}, ErrAuthorizerRequired
	}
	ownerKey, err := hex.DecodeString(response.Owner)
	if err != nil || len(ownerKey) != 32 || hex.EncodeToString(ownerKey) != response.Owner ||
		response.TargetID != targetID || response.RunID == uuid.Nil || response.ProfileID == "" || !response.View || response.Native != isNative ||
		subtle.ConstantTimeCompare([]byte(response.GrantReceipt), []byte(grant)) != 1 ||
		response.InvocationStartedAt.IsZero() || !response.InvocationStartedAt.Before(response.ExpiresAt) ||
		!response.ExpiresAt.After(time.Now()) || response.MaxActions <= 0 || response.MaxBytes <= 0 ||
		len(response.AllowedOrigins) == 0 {
		return browsertargets.AgentPolicy{}, sessionpermission.ErrDenied
	}
	var nativeOrigin string
	if isNative {
		if len(response.AllowedOrigins) != 1 || !browsertargets.IsWorkspaceOrigin(response.AllowedOrigins[0]) {
			return browsertargets.AgentPolicy{}, sessionpermission.ErrDenied
		}
		nativeOrigin = response.AllowedOrigins[0]
	}
	for i, origin := range response.AllowedOrigins {
		origin = strings.TrimSpace(origin)
		if _, err := originPattern(origin); err != nil {
			return browsertargets.AgentPolicy{}, sessionpermission.ErrDenied
		}
		response.AllowedOrigins[i] = origin
	}
	slices.Sort(response.AllowedOrigins)
	response.AllowedOrigins = slices.Compact(response.AllowedOrigins)
	return browsertargets.AgentPolicy{
		RunBinding: browsertargets.RunBinding{
			Owner: response.Owner, TargetID: targetID, RunID: response.RunID,
			GrantReceipt: response.GrantReceipt, InvocationStartedAt: response.InvocationStartedAt.UTC(), ExpiresAt: response.ExpiresAt,
			NativeOrigin: nativeOrigin,
		},
		ProfileID: response.ProfileID, AllowedOrigins: response.AllowedOrigins, View: response.View,
		MaxActions: response.MaxActions, MaxBytes: response.MaxBytes,
	}, nil
}

func (b *Broker) workspacePolicy(ctx context.Context, targetID uuid.UUID) (browsertargets.AgentPolicy, error) {
	if b.workspace == nil || b.workspaceAuthority == nil {
		return browsertargets.AgentPolicy{}, ErrAuthorizerRequired
	}
	return b.workspaceAuthority.resolveBrowserTarget(ctx, targetID)
}

func (b *Broker) attachWorkspace(ctx context.Context, req AttachRequest, targetID uuid.UUID) (SessionInfo, error) {
	if req.TabID != "" || req.ApprovalReceipt != "" || req.ConsentReceipt != "" {
		return SessionInfo{}, sessionpermission.ErrDenied
	}
	policy, err := b.workspacePolicy(ctx, targetID)
	if err != nil {
		return SessionInfo{}, err
	}
	if req.PermissionRef != "" && policy.ProfileID != req.PermissionRef {
		return SessionInfo{}, sessionpermission.ErrDenied
	}
	native, isNative := nativeWorkspaceCredentials(ctx)
	ordinary, _ := credentialsFromContext(ctx)
	controlID, err := b.workspace.AttachAgent(ctx, policy, func(ctx context.Context) (bool, error) {
		if isNative {
			ctx = context.WithValue(ctx, workspaceTargetCredentialsKey{}, native)
		} else {
			ctx = WithBrowserAgentCredentials(ctx, ordinary.identityToken, ordinary.grantReceipt)
		}
		current, err := b.workspaceAuthority.resolveBrowserTarget(ctx, targetID)
		if err != nil {
			return errors.Is(err, errWorkspaceRunRevoked), err
		}
		return !current.SameInvocation(policy.RunBinding) || !current.ExpiresAt.Equal(policy.ExpiresAt) || current.View != policy.View ||
			current.ProfileID != policy.ProfileID || !slices.Equal(current.AllowedOrigins, policy.AllowedOrigins), nil
	})
	if err != nil {
		return SessionInfo{}, workspaceOperationError(err)
	}
	capabilities := []string{"act.workspace-typed-v1", "close"}
	if policy.View {
		capabilities = append(capabilities, "observe.navigation-state", "observe.screenshot")
		if !isNative {
			capabilities = append(capabilities, "observe.accessibility-tree")
		}
	}
	return SessionInfo{SessionID: workspaceHandle(targetID, controlID), PermissionRef: policy.ProfileID,
		Mode: string(sessionpermission.BackendManaged), Role: string(sessionpermission.EffectAct), Capabilities: capabilities}, nil
}

func (b *Broker) workspaceOperation(ctx context.Context, handle string, operation func(browsertargets.AgentPolicy, string) error) error {
	targetID, controlID, err := parseWorkspaceHandle(handle)
	if err != nil {
		return err
	}
	policy, err := b.workspacePolicy(ctx, targetID)
	if err == nil {
		err = operation(policy, controlID)
	}
	if errors.Is(err, errWorkspaceRunRevoked) || errors.Is(err, browsertargets.ErrLease) {
		b.workspace.RecheckAgent(ctx, targetID, controlID)
	}
	return workspaceOperationError(err)
}

func workspaceOperationError(err error) error {
	switch {
	case errors.Is(err, browsertargets.ErrOriginChanged):
		return fmt.Errorf("%w: %s", sessionpermission.ErrDenied, browsertargets.ErrOriginChanged)
	case errors.Is(err, browsertargets.ErrLease), errors.Is(err, browsertargets.ErrNotFound):
		return ErrSessionNotOwned
	case errors.Is(err, browsertargets.ErrOffline), errors.Is(err, browsertargets.ErrUnavailable):
		return fmt.Errorf("%w: managed browser target is unavailable", ErrAuthorizerRequired)
	default:
		return err
	}
}

func (b *Broker) observeWorkspace(ctx context.Context, handle string, req ObserveRequest) (Observation, error) {
	if req != (ObserveRequest{}) {
		return Observation{}, errors.New("workspace observation uses the target's active page")
	}
	var result Observation
	err := b.workspaceOperation(ctx, handle, func(policy browsertargets.AgentPolicy, controlID string) error {
		state, screenshot, err := b.workspace.ObserveAgent(ctx, policy, controlID)
		if err == nil {
			result = Observation{SessionID: handle, ObservedAt: time.Now().UTC(), URL: state.URL, Title: state.Title, Screenshot: screenshot}
		}
		return err
	})
	return result, err
}

func (b *Broker) workspaceAccessibilityTree(ctx context.Context, handle string) (*driver.AccessibilityTreeResponse, error) {
	var result *driver.AccessibilityTreeResponse
	err := b.workspaceOperation(ctx, handle, func(policy browsertargets.AgentPolicy, controlID string) error {
		tree, err := b.workspace.AgentAccessibilityTree(ctx, policy, controlID)
		if err == nil {
			tree.SessionID = handle
			result = tree
		}
		return err
	})
	return result, err
}

func (b *Broker) actWorkspace(ctx context.Context, handle string, req ActRequest) (ActionResult, error) {
	if req.ApprovalReceipt != "" || (req.TargetURL != "" && req.TargetURL != req.Instruction.Action.GetNavigate().GetUrl()) {
		return ActionResult{}, sessionpermission.ErrDenied
	}
	var result ActionResult
	err := b.workspaceOperation(ctx, handle, func(policy browsertargets.AgentPolicy, controlID string) error {
		outcome, err := b.workspace.RunAgent(ctx, policy, controlID, req.Instruction)
		if err != nil {
			return err
		}
		if !outcome.Success {
			return ErrBrowserActionFailed
		}
		result = ActionResult{SessionID: handle, Outcome: outcome}
		return nil
	})
	return result, err
}

type workspaceAwareOpenAuthorizer struct {
	owner   sessionpermission.OpenAuthorizer
	reserve func(context.Context) error
}

func (a workspaceAwareOpenAuthorizer) AuthorizeOpen(ctx context.Context, request sessionpermission.OpenRequest) error {
	if err := a.owner.AuthorizeOpen(ctx, request); err != nil {
		return err
	}
	return a.reserve(ctx)
}
