package control

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	dispatchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/dispatch"
	dispatchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/dispatch/dispatch_v1connect"
)

// routedLeaseHeld reports whether token is currently held for deviceID per
// Bridge's reach record. It is the read a node uses so a dispatched actuation
// is authorized by Bridge rather than an unverifiable assertion (D-034). A
// missing lease client, an empty token, or a failed read means "not held".
func (s *Service) routedLeaseHeld(ctx context.Context, deviceID, token string) bool {
	if s == nil || s.leases == nil || strings.TrimSpace(token) == "" {
		return false
	}
	// Reach records are keyed by the device's Bridge attachment id, matching
	// registerDeviceReach on the control plane.
	held, _, err := s.leases.Held(ctx, s.deviceReachID(deviceID), token)
	return err == nil && held
}

// BridgeDeviceLeases records the short-lived reach record Bridge checks a
// device-scoped dispatch against. Device Control owns the lease's lifecycle and
// policy (D-008); Bridge stores only the token and its expiry, so a released or
// expired token can never authorize a later dispatch.
type BridgeDeviceLeases interface {
	// Hold records the reach record for deviceID while token is the lease Device
	// Control holds. ttl bounds the record; zero uses the Bridge default.
	Hold(ctx context.Context, deviceID, token, actor string, ttl time.Duration) error
	// Release drops the reach record for deviceID. It is idempotent.
	Release(ctx context.Context, deviceID, token string) error
	// Held reports whether token is currently held for deviceID, and the record's
	// expiry. It is the read a node uses to authorize a dispatched actuation
	// against Bridge rather than a session it holds (D-034).
	Held(ctx context.Context, deviceID, token string) (bool, time.Time, error)
}

// NewBridgeDeviceLeases constructs the owner-authenticated Bridge lease client.
func NewBridgeDeviceLeases(httpClient *http.Client, resolveURL func(context.Context, string) (string, error), credentials BridgeCredentialConfig) BridgeDeviceLeases {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	if resolveURL == nil {
		resolveURL = discovery.ResolveScenarioURLDefault
	}
	return &lazyBridgeDeviceLeases{
		httpClient: &ownerSessionHTTPClient{
			base: httpClient,
			resolveCredential: func(ctx context.Context) (string, string, error) {
				return resolveBridgeOwnerCredential(ctx, credentials)
			},
		},
		resolveURL: resolveURL,
	}
}

type lazyBridgeDeviceLeases struct {
	httpClient connect.HTTPClient
	resolveURL func(context.Context, string) (string, error)
}

func (l *lazyBridgeDeviceLeases) Hold(ctx context.Context, deviceID, token, actor string, ttl time.Duration) error {
	deviceID = strings.TrimSpace(deviceID)
	token = strings.TrimSpace(token)
	if deviceID == "" || token == "" {
		return fmt.Errorf("bridge device lease requires a device id and token")
	}
	base, err := l.baseURL(ctx)
	if err != nil {
		return err
	}
	client := dispatchconnect.NewDispatchServiceClient(l.httpClient, base)
	if _, err := client.HoldDeviceLease(ctx, connect.NewRequest(&dispatchv1.HoldDeviceLeaseRequest{
		DeviceId:   deviceID,
		LeaseToken: token,
		Actor:      strings.TrimSpace(actor),
		TtlSeconds: int64(ttl / time.Second),
	})); err != nil {
		return fmt.Errorf("hold bridge device lease for %q: %w", deviceID, err)
	}
	return nil
}

func (l *lazyBridgeDeviceLeases) Release(ctx context.Context, deviceID, token string) error {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return nil
	}
	base, err := l.baseURL(ctx)
	if err != nil {
		return err
	}
	client := dispatchconnect.NewDispatchServiceClient(l.httpClient, base)
	if _, err := client.ReleaseDeviceLease(ctx, connect.NewRequest(&dispatchv1.ReleaseDeviceLeaseRequest{
		DeviceId:   deviceID,
		LeaseToken: strings.TrimSpace(token),
	})); err != nil {
		return fmt.Errorf("release bridge device lease for %q: %w", deviceID, err)
	}
	return nil
}

func (l *lazyBridgeDeviceLeases) Held(ctx context.Context, deviceID, token string) (bool, time.Time, error) {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return false, time.Time{}, nil
	}
	base, err := l.baseURL(ctx)
	if err != nil {
		return false, time.Time{}, err
	}
	client := dispatchconnect.NewDispatchServiceClient(l.httpClient, base)
	resp, err := client.GetDeviceLease(ctx, connect.NewRequest(&dispatchv1.GetDeviceLeaseRequest{
		DeviceId:   deviceID,
		LeaseToken: strings.TrimSpace(token),
	}))
	if err != nil {
		return false, time.Time{}, fmt.Errorf("get bridge device lease for %q: %w", deviceID, err)
	}
	var expires time.Time
	if ts := resp.Msg.GetExpiresAt(); ts != nil {
		expires = ts.AsTime()
	}
	return resp.Msg.GetHeld(), expires, nil
}

func (l *lazyBridgeDeviceLeases) baseURL(ctx context.Context) (string, error) {
	base, err := l.resolveURL(ctx, "vrooli-bridge")
	if err != nil {
		return "", err
	}
	return strings.TrimRight(base, "/"), nil
}
