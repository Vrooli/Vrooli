package integration

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"compute-manager/internal/enroll"
	"compute-manager/internal/rental"

	"connectrpc.com/connect"
	machinesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"
	machinesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines/machines_v1connect"
	onboardv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard"
	onboardconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard/onboard_v1connect"
)

// BridgeClient joins rented computers to Bridge.
type BridgeClient struct {
	// Address finds Bridge for each call, because it may start after this app.
	Address func(context.Context) (string, error)
	// Authorization is the whole header of the person this computer belongs to.
	Authorization func(context.Context) (string, error)
	Client        *http.Client
}

func (c *BridgeClient) clients(ctx context.Context) (onboardconnect.OnboardServiceClient, machinesconnect.MachineServiceClient, error) {
	base, err := c.Address(ctx)
	if err != nil {
		return nil, nil, away("vrooli-bridge", err)
	}
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, nil, fmt.Errorf("a trusted Bridge origin is required")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())) {
		return nil, nil, fmt.Errorf("Bridge requires HTTPS outside loopback")
	}
	httpClient := c.Client
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	// Never replay a Bridge mutation or forward service credentials on a redirect.
	bound := *httpClient
	bound.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if bound.Timeout <= 0 {
		bound.Timeout = 30 * time.Second
	}
	base = strings.TrimRight(base, "/")
	return onboardconnect.NewOnboardServiceClient(&bound, base), machinesconnect.NewMachineServiceClient(&bound, base), nil
}

// FirstBoot is the start-up script that lets this Bridge, and nobody else, into
// a new server.
func (c *BridgeClient) FirstBoot(ctx context.Context) (string, error) {
	onboard, _, err := c.clients(ctx)
	if err != nil {
		return "", err
	}
	req := connect.NewRequest(&onboardv1.GetOnboardingPublicKeyRequest{})
	if err := c.authorize(ctx, req.Header()); err != nil {
		return "", err
	}
	resp, err := onboard.GetOnboardingPublicKey(ctx, req)
	if err != nil {
		return "", fmt.Errorf("get bridge onboarding public key: %w", err)
	}
	return enroll.FirstBoot(resp.Msg.GetPublicKey(), resp.Msg.GetFingerprint())
}

// RegisterRental checks the actual returned Machine. Bridge deduplicates
// active locator claims, so a successful CreateMachine may describe another
// customer's previous rental of the same address.
func (c *BridgeClient) RegisterRental(ctx context.Context, host string, since time.Time) (string, error) {
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) || since.IsZero() {
		return "", fmt.Errorf("public rental IPv4 and creation time are required")
	}
	machine, err := c.createMachine(ctx, host)
	if err != nil {
		return "", err
	}
	if machine.GetId() == "" || machine.GetLifecycle() != "active" || !machine.GetCreatedAt().IsValid() || machine.GetCreatedAt().AsTime().Before(since) ||
		len(machine.GetLocators()) != 1 || machine.Locators[0].GetKind() != "ip" || machine.Locators[0].GetValue() != host ||
		machine.GetEnrollmentGeneration() != 0 || len(machine.NodeLineage) != 0 {
		return "", fmt.Errorf("no fresh unclaimed Bridge machine matches the rental")
	}
	return machine.Id, nil
}

func (c *BridgeClient) createMachine(ctx context.Context, host string) (*machinesv1.Machine, error) {
	_, machines, err := c.clients(ctx)
	if err != nil {
		return nil, err
	}
	req := connect.NewRequest(&machinesv1.CreateMachineRequest{Locators: []*machinesv1.ConnectionLocator{{Kind: "ip", Value: host}}})
	if err := c.authorize(ctx, req.Header()); err != nil {
		return nil, err
	}
	resp, err := machines.CreateMachine(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("create bridge machine: %w", err)
	}
	if resp.Msg.GetMachine() == nil {
		return nil, fmt.Errorf("bridge returned no machine")
	}
	return resp.Msg.GetMachine(), nil
}

func (c *BridgeClient) GetOnboarding(ctx context.Context, operationID string) (rental.Onboarding, error) {
	onboard, _, err := c.clients(ctx)
	if err != nil {
		return rental.Onboarding{}, err
	}
	req := connect.NewRequest(&onboardv1.GetOnboardingRequest{Id: strings.TrimSpace(operationID)})
	if err := c.authorize(ctx, req.Header()); err != nil {
		return rental.Onboarding{}, err
	}
	resp, err := onboard.GetOnboarding(ctx, req)
	if err != nil {
		return rental.Onboarding{}, fmt.Errorf("read bridge onboarding evidence failed")
	}
	op := resp.Msg.GetOp()
	if op == nil {
		return rental.Onboarding{}, fmt.Errorf("bridge returned no onboarding operation")
	}
	return rental.Onboarding{OperationID: op.GetId(), MachineID: op.GetMachineId(), Host: op.GetHost(), User: op.GetUser(), State: op.GetState().String()}, nil
}

// FindOnboarding reattaches to a durable operation after a lost response. It
// only returns an exact host and MachineID match; callers must reject any
// ambiguous result before advancing their local state.
func (c *BridgeClient) FindOnboarding(ctx context.Context, host, machineID string) (rental.Onboarding, bool, error) {
	onboard, _, err := c.clients(ctx)
	if err != nil {
		return rental.Onboarding{}, false, err
	}
	req := connect.NewRequest(&onboardv1.ListOnboardingsRequest{Host: strings.TrimSpace(host), Limit: 100})
	if err := c.authorize(ctx, req.Header()); err != nil {
		return rental.Onboarding{}, false, err
	}
	resp, err := onboard.ListOnboardings(ctx, req)
	if err != nil {
		return rental.Onboarding{}, false, fmt.Errorf("read bridge onboarding history failed")
	}
	var match rental.Onboarding
	for _, op := range resp.Msg.GetOps() {
		if op.GetMachineId() != machineID || op.GetHost() != host {
			continue
		}
		candidate := rental.Onboarding{OperationID: op.GetId(), MachineID: op.GetMachineId(), Host: op.GetHost(), User: op.GetUser(), State: op.GetState().String()}
		if match.OperationID != "" && match.OperationID != candidate.OperationID {
			return rental.Onboarding{}, false, fmt.Errorf("bridge onboarding history has multiple matching operations")
		}
		match = candidate
	}
	return match, match.OperationID != "", nil
}

func (c *BridgeClient) StartOnboarding(ctx context.Context, host, user, machineID string) (string, error) {
	onboard, _, err := c.clients(ctx)
	if err != nil {
		return "", err
	}
	req := connect.NewRequest(&onboardv1.StartOnboardingRequest{Host: host, User: user, MachineId: machineID})
	if err := c.authorize(ctx, req.Header()); err != nil {
		return "", err
	}
	resp, err := onboard.StartOnboarding(ctx, req)
	if err != nil || strings.TrimSpace(resp.Msg.GetOpId()) == "" {
		return "", fmt.Errorf("start bridge onboarding failed")
	}
	return resp.Msg.GetOpId(), nil
}

var _ rental.Bridge = (*BridgeClient)(nil)

func (c *BridgeClient) authorize(ctx context.Context, headers interface{ Set(string, string) }) error {
	if c.Authorization == nil {
		return fmt.Errorf("Bridge owner authorization is unavailable")
	}
	proof, err := c.Authorization(ctx)
	if err != nil || strings.TrimSpace(proof) == "" || proof != strings.TrimSpace(proof) {
		return fmt.Errorf("Bridge owner authorization is unavailable")
	}
	headers.Set("Authorization", proof)
	return nil
}
