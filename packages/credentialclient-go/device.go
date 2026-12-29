package credentialclient

// Device sign-in (RFC 8628) for a computer whose person signs in on another
// device. The secret stays here; only the short code is shown.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// DeviceVerificationPath is the website page where the person types the code.
// Nothing about one attempt goes in the address.
const DeviceVerificationPath = "/auth/device"

var (
	// ErrDeviceUnsupported means the website has no device sign-in.
	ErrDeviceUnsupported = errors.New("the website has no device sign-in")
	ErrDevicePending     = errors.New("device sign-in waiting for approval")
	ErrDeviceSlowDown    = errors.New("device sign-in asked too often")
	ErrDeviceDenied      = errors.New("device sign-in declined")
	ErrDeviceExpired     = errors.New("device sign-in expired")
)

// DeviceStart is one attempt. Keep Secret in process memory only.
type DeviceStart struct {
	Secret    string
	Code      string
	ExpiresIn time.Duration
	Interval  time.Duration
}

// BeginDevice asks for a code. computer is what the approval page calls this
// computer.
func BeginDevice(ctx context.Context, client *http.Client, authority, computer string) (DeviceStart, error) {
	var out struct {
		Secret    string `json:"device_code"`
		Code      string `json:"user_code"`
		ExpiresIn int    `json:"expires_in"`
		Interval  int    `json:"interval"`
	}
	if err := postDevice(ctx, client, authority, "/api/v1/auth/device", map[string]string{"computer": computer}, &out); err != nil {
		return DeviceStart{}, err
	}
	if out.Secret == "" || out.Code == "" || out.ExpiresIn <= 0 {
		return DeviceStart{}, ErrSubscriptionUnavailable
	}
	return DeviceStart{Secret: out.Secret, Code: out.Code, ExpiresIn: time.Duration(out.ExpiresIn) * time.Second, Interval: time.Duration(out.Interval) * time.Second}, nil
}

// PollDevice asks once whether the attempt was approved, and returns the
// refresh token when it was. Store it only in credential authority.
func PollDevice(ctx context.Context, client *http.Client, authority, secret string) (string, error) {
	var out struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := postDevice(ctx, client, authority, "/api/v1/auth/device/token", map[string]string{"device_code": secret}, &out); err != nil {
		return "", err
	}
	if out.RefreshToken == "" {
		return "", ErrSubscriptionUnavailable
	}
	return out.RefreshToken, nil
}

func postDevice(ctx context.Context, client *http.Client, authority, path string, in, out any) error {
	base := strings.TrimRight(strings.TrimSpace(authority), "/")
	if err := ValidateSubscriptionAuthority(base); err != nil {
		return err
	}
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	if client == nil {
		client = &http.Client{Timeout: credentialHTTPTimeout}
	}
	// A redirect would replay the secret at another origin.
	direct := *client
	direct.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := direct.Do(request)
	if err != nil {
		return fmt.Errorf("%w: device sign-in: %v", ErrSubscriptionUnavailable, err)
	}
	defer response.Body.Close()
	answer := io.LimitReader(response.Body, 8<<10)
	switch {
	case response.StatusCode == http.StatusOK:
		// A site without the route may answer any path with its front page.
		if !strings.HasPrefix(response.Header.Get("Content-Type"), "application/json") {
			return ErrDeviceUnsupported
		}
		return json.NewDecoder(answer).Decode(out)
	case response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusMethodNotAllowed:
		return ErrDeviceUnsupported
	}
	var refusal struct {
		Error string `json:"error"`
	}
	_ = json.NewDecoder(answer).Decode(&refusal)
	switch refusal.Error {
	case "authorization_pending":
		return ErrDevicePending
	case "slow_down":
		return ErrDeviceSlowDown
	case "access_denied":
		return ErrDeviceDenied
	case "expired_token":
		return ErrDeviceExpired
	}
	return fmt.Errorf("%w: device sign-in status %d", ErrSubscriptionUnavailable, response.StatusCode)
}
