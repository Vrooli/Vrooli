package deviceworkspace

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/hostdesktop"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/workspaceipc"
	"github.com/vrooli/cli-core/cliutil"
)

const (
	agentManagerDevicePath       = "/api/v1/device/targets/authorize"
	agentManagerDeviceStatusPath = "/api/v1/device/targets/status"
	deviceGrantHeader            = "X-Vrooli-Device-Grant-Receipt"
)

var (
	ErrAgentRunRefused     = errors.New("current Agent Manager identity does not hold this device turn. In Web Console, open Devices, choose the device and select Share with this conversation. Then run device-control agent attach <device-id> and retry.")
	ErrAgentRunUnavailable = errors.New("Agent Manager device authority is unavailable")
)

type AgentRunAuthority interface {
	targetService(string, AgentTargetService) AgentTargetService
	requestGuestTurn(context.Context, string, string) (*control.TurnRequest, error)
	desktopCandidate(context.Context, string) (control.DeviceTargetRunBinding, error)
	OpenIsolated(context.Context, string) (control.DeviceTarget, error)
	StopIsolated(control.DeviceTargetRunBinding) error
	VerifyDeviceTargetGrant(context.Context, string, control.DeviceTargetRunBinding) error
}

type AgentRunStatusChecker interface {
	DeviceTargetGrantActive(context.Context, control.DeviceTargetRunBinding) (bool, error)
}

type agentManagerAuthority struct {
	emulators GuestPool
	status    AgentRunStatusChecker
	resolve   func(context.Context) (string, error)
	client    *http.Client
}

// UseControlService routes guest provisioning through the control plane's
// placement resolver: local when this host can host a guest, otherwise a
// trusted Bridge node through the persistent routed-guest lane (D-073).
func (a *agentManagerAuthority) UseControlService(service *control.Service) {
	if a == nil || service == nil {
		return
	}
	a.emulators.open = func(ctx context.Context, owner, poolKey string, studio bool) (*control.IsolatedAndroid, emulatorProvider, error) {
		session, err := service.StartGuestRequest(ctx, control.GuestStartRequest{Owner: owner, PoolKey: poolKey, Studio: studio})
		if err != nil {
			return nil, nil, err
		}
		if session == nil || session.Service == nil {
			return nil, nil, control.ErrAndroidEmulatorUnavailable
		}
		return session, session.Service, nil
	}
	a.emulators.available = service.GuestReadiness
	a.emulators.restore = service.RestoreRemoteGuests
}

func AgentManagerAuthority(resolve func(context.Context) (string, error)) *agentManagerAuthority {
	return &agentManagerAuthority{
		resolve:   resolve,
		emulators: GuestPool{open: openGuest, guests: make(map[uuid.UUID]*guest)},
		status:    AgentManagerStatusAuthority(),
		client: &http.Client{
			// This exchange uses only the credentials explicitly set by the provider.
			Transport: &http.Transport{ForceAttemptHTTP2: true, IdleConnTimeout: 90 * time.Second},
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

type agentManagerStatusAuthority struct {
	client *http.Client
}

func AgentManagerStatusAuthority() AgentRunStatusChecker {
	return &agentManagerStatusAuthority{client: workspaceipc.NewClient("agent-manager", 5*time.Second)}
}

func agentManagerRequest(ctx context.Context, base, path string, value any) (*http.Request, error) {
	endpoint, err := url.Parse(base)
	if err != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.Host == "" ||
		endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return nil, ErrAgentRunUnavailable
	}
	body, err := json.Marshal(value)
	if err != nil {
		return nil, ErrAgentRunUnavailable
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.JoinPath(path).String(), bytes.NewReader(body))
	if err != nil {
		return nil, ErrAgentRunUnavailable
	}
	request.Header.Set("Content-Type", "application/json")
	return request, nil
}

type deviceTargetDecision struct {
	TargetID     string    `json:"target_id"`
	RunID        uuid.UUID `json:"run_id"`
	OwnerKey     string    `json:"owner_key"`
	GrantReceipt string    `json:"grant_receipt"`
	ExpiresAt    time.Time `json:"expires_at"`
}

func (a *agentManagerAuthority) VerifyDeviceTargetGrant(ctx context.Context, token string, binding control.DeviceTargetRunBinding) error {
	if strings.HasPrefix(binding.GrantReceipt, isolatedGrant) {
		current, err := a.ordinaryRun(ctx, token)
		if err != nil {
			return err
		}
		if !a.emulators.authorized(binding, current, true) {
			return ErrAgentRunRefused
		}
		return nil
	}
	if binding.GrantReceipt == "" {
		return ErrAgentRunRefused
	}
	decision, err := a.deviceDecision(ctx, token, binding.TargetID, binding.GrantReceipt)
	if err != nil {
		return err
	}
	if decision.TargetID != binding.TargetID || decision.RunID != binding.RunID || decision.Owner != binding.Owner ||
		subtle.ConstantTimeCompare([]byte(decision.GrantReceipt), []byte(binding.GrantReceipt)) != 1 ||
		!decision.ExpiresAt.Equal(binding.ExpiresAt) || !time.Now().Before(decision.ExpiresAt) {
		return ErrAgentRunRefused
	}
	return nil
}

func (a *agentManagerAuthority) desktopCandidate(ctx context.Context, token string) (control.DeviceTargetRunBinding, error) {
	if token == "" || cliutil.IsWorkspaceTargetCredential(token) {
		return control.DeviceTargetRunBinding{}, ErrAgentRunRefused
	}
	return a.deviceDecision(ctx, token, hostdesktop.ID, "")
}

func (a *agentManagerAuthority) deviceDecision(ctx context.Context, token, target, receipt string) (control.DeviceTargetRunBinding, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if a.resolve == nil {
		return control.DeviceTargetRunBinding{}, ErrAgentRunUnavailable
	}
	base, err := a.resolve(ctx)
	if err != nil {
		return control.DeviceTargetRunBinding{}, ErrAgentRunUnavailable
	}
	selection := map[string]any{"target_id": target}
	if receipt == "" {
		selection["request_turn"] = true
	}
	request, err := agentManagerRequest(ctx, base, agentManagerDevicePath, selection)
	if err != nil {
		return control.DeviceTargetRunBinding{}, err
	}
	header := cliutil.HeaderAgentIdentityToken
	if cliutil.IsWorkspaceTargetCredential(token) {
		header = cliutil.HeaderWorkspaceTargetCredential
	}
	request.Header.Set(header, token)
	if receipt != "" {
		request.Header.Set(deviceGrantHeader, receipt)
	}
	response, err := a.client.Do(request)
	if err != nil {
		return control.DeviceTargetRunBinding{}, ErrAgentRunUnavailable
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return control.DeviceTargetRunBinding{}, ErrAgentRunRefused
	case http.StatusOK:
	default:
		return control.DeviceTargetRunBinding{}, ErrAgentRunUnavailable
	}
	var decision deviceTargetDecision
	decoder := json.NewDecoder(io.LimitReader(response.Body, 8<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&decision) != nil || decoder.Decode(new(any)) != io.EOF {
		return control.DeviceTargetRunBinding{}, ErrAgentRunUnavailable
	}
	if decision.TargetID != target || decision.RunID == uuid.Nil || decision.OwnerKey == "" || decision.GrantReceipt == "" || !time.Now().Before(decision.ExpiresAt) || strings.HasPrefix(decision.GrantReceipt, isolatedGrant) {
		return control.DeviceTargetRunBinding{}, ErrAgentRunRefused
	}
	return control.DeviceTargetRunBinding{TargetID: target, RunID: decision.RunID, Owner: decision.OwnerKey, GrantReceipt: decision.GrantReceipt, ExpiresAt: decision.ExpiresAt}, nil
}

func (a *agentManagerStatusAuthority) DeviceTargetGrantActive(ctx context.Context, binding control.DeviceTargetRunBinding) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	request, err := agentManagerRequest(ctx, workspaceipc.BaseURL, agentManagerDeviceStatusPath, deviceTargetDecision{
		TargetID: binding.TargetID, RunID: binding.RunID, OwnerKey: binding.Owner, GrantReceipt: binding.GrantReceipt, ExpiresAt: binding.ExpiresAt,
	})
	if err != nil {
		return false, err
	}
	response, err := a.client.Do(request)
	if err != nil {
		return false, ErrAgentRunUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return false, ErrAgentRunUnavailable
	}
	var status struct {
		Active *bool `json:"active"`
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 1024))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&status) != nil || decoder.Decode(new(any)) != io.EOF || status.Active == nil {
		return false, ErrAgentRunUnavailable
	}
	return *status.Active, nil
}
