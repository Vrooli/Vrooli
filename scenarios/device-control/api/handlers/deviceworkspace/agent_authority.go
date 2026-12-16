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
	"time"

	"device-control/internal/control"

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
	VerifyDeviceTargetGrant(context.Context, string, control.DeviceTargetRunBinding) error
}

type AgentRunStatusChecker interface {
	DeviceTargetGrantActive(context.Context, control.DeviceTargetRunBinding) (bool, error)
}

type agentManagerAuthority struct {
	resolve func(context.Context) (string, error)
	client  *http.Client
}

func AgentManagerAuthority(resolve func(context.Context) (string, error)) AgentRunAuthority {
	return &agentManagerAuthority{
		resolve: resolve,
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
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if a.resolve == nil {
		return ErrAgentRunUnavailable
	}
	base, err := a.resolve(ctx)
	if err != nil {
		return ErrAgentRunUnavailable
	}
	request, err := agentManagerRequest(ctx, base, agentManagerDevicePath, map[string]string{"target_id": binding.TargetID})
	if err != nil {
		return err
	}
	header := cliutil.HeaderAgentIdentityToken
	if cliutil.IsWorkspaceTargetCredential(token) {
		header = cliutil.HeaderWorkspaceTargetCredential
	}
	request.Header.Set(header, token)
	request.Header.Set(deviceGrantHeader, binding.GrantReceipt)
	response, err := a.client.Do(request)
	if err != nil {
		return ErrAgentRunUnavailable
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return ErrAgentRunRefused
	case http.StatusOK:
	default:
		return ErrAgentRunUnavailable
	}
	var decision deviceTargetDecision
	decoder := json.NewDecoder(io.LimitReader(response.Body, 8<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&decision) != nil || decoder.Decode(new(any)) != io.EOF {
		return ErrAgentRunUnavailable
	}
	if decision.TargetID != binding.TargetID || decision.RunID != binding.RunID || decision.OwnerKey != binding.Owner ||
		subtle.ConstantTimeCompare([]byte(decision.GrantReceipt), []byte(binding.GrantReceipt)) != 1 ||
		!decision.ExpiresAt.Equal(binding.ExpiresAt) || !time.Now().Before(decision.ExpiresAt) {
		return ErrAgentRunRefused
	}
	return nil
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
