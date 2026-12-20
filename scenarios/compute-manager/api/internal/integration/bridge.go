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

	"connectrpc.com/connect"
	machinesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"
	machinesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines/machines_v1connect"
	onboardv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard"
	onboardconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard/onboard_v1connect"
)

type BridgeClient struct {
	BaseURL string
	Token   func(context.Context) (string, error)
	Client  *http.Client
}

type OnboardingEvidence struct {
	OperationID, MachineID, Host, User, State string
}

func (c *BridgeClient) clients() (onboardconnect.OnboardServiceClient, machinesconnect.MachineServiceClient, error) {
	u, err := url.Parse(c.BaseURL)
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
	return onboardconnect.NewOnboardServiceClient(&bound, strings.TrimRight(c.BaseURL, "/")), machinesconnect.NewMachineServiceClient(&bound, strings.TrimRight(c.BaseURL, "/")), nil
}

func (c *BridgeClient) GetOnboardingPublicKey(ctx context.Context) (string, string, error) {
	onboard, _, err := c.clients()
	if err != nil {
		return "", "", err
	}
	req := connect.NewRequest(&onboardv1.GetOnboardingPublicKeyRequest{})
	if err := c.authorize(ctx, req.Header()); err != nil {
		return "", "", err
	}
	resp, err := onboard.GetOnboardingPublicKey(ctx, req)
	if err != nil {
		return "", "", fmt.Errorf("get bridge onboarding public key: %w", err)
	}
	return resp.Msg.GetPublicKey(), resp.Msg.GetFingerprint(), nil
}

func (c *BridgeClient) CreateMachine(ctx context.Context, host string) (string, error) {
	machine, err := c.createMachine(ctx, host)
	return machine.GetId(), err
}

// RegisterRental checks the actual returned Machine. Bridge deduplicates
// active locator claims, so a successful CreateMachine may describe another
// customer's previous rental of the same address.
func (c *BridgeClient) RegisterRental(ctx context.Context, host string, since time.Time, readOnly bool) (string, error) {
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) || since.IsZero() {
		return "", fmt.Errorf("public rental IPv4 and creation time are required")
	}
	var machine *machinesv1.Machine
	if readOnly {
		fleet, err := c.FleetMachines(ctx)
		if err != nil {
			return "", err
		}
		machine, err = activeMachine(fleet, host)
		if err != nil {
			return "", err
		}
	} else {
		machine, err = c.createMachine(ctx, host)
		if err != nil {
			return "", err
		}
	}
	if machine.GetId() == "" || machine.GetLifecycle() != "active" || !machine.GetCreatedAt().IsValid() || machine.GetCreatedAt().AsTime().Before(since) ||
		len(machine.GetLocators()) != 1 || machine.Locators[0].GetKind() != "ip" || machine.Locators[0].GetValue() != host ||
		machine.GetEnrollmentGeneration() != 0 || len(machine.NodeLineage) != 0 {
		return "", fmt.Errorf("no fresh unclaimed Bridge machine matches the rental")
	}
	return machine.Id, nil
}

func (c *BridgeClient) createMachine(ctx context.Context, host string) (*machinesv1.Machine, error) {
	_, machines, err := c.clients()
	if err != nil {
		return nil, err
	}
	kind := "hostname"
	if net.ParseIP(strings.TrimSpace(host)) != nil {
		kind = "ip"
	}
	req := connect.NewRequest(&machinesv1.CreateMachineRequest{Locators: []*machinesv1.ConnectionLocator{{Kind: kind, Value: strings.TrimSpace(host), Ordinal: 0}}})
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

// FleetMachines reads the owner inventory once, including the durable enrollment lineage.
func (c *BridgeClient) FleetMachines(ctx context.Context) ([]*machinesv1.Machine, error) {
	_, machines, err := c.clients()
	if err != nil {
		return nil, err
	}
	req := connect.NewRequest(&machinesv1.ListMachinesRequest{})
	if err := c.authorize(ctx, req.Header()); err != nil {
		return nil, err
	}
	resp, err := machines.ListMachines(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("read bridge machine inventory failed")
	}
	return resp.Msg.GetMachines(), nil
}

// FindMachine reattaches to a machine created before a lost Bridge response.
// It requires one exact hostname/IP locator match and refuses ambiguity.
func (c *BridgeClient) FindMachine(ctx context.Context, host string) (string, bool, error) {
	machines, err := c.FleetMachines(ctx)
	if err != nil {
		return "", false, err
	}
	match, err := activeMachine(machines, host)
	return match.GetId(), match.GetId() != "", err
}

func activeMachine(machines []*machinesv1.Machine, host string) (*machinesv1.Machine, error) {
	wantHost := strings.TrimSpace(host)
	wantKind := "hostname"
	if net.ParseIP(wantHost) != nil {
		wantKind = "ip"
	}
	var match *machinesv1.Machine
	for _, machine := range machines {
		if machine.GetLifecycle() != "active" {
			continue
		}
		for _, locator := range machine.GetLocators() {
			if locator.GetKind() != wantKind || strings.TrimSpace(locator.GetValue()) != wantHost {
				continue
			}
			if match != nil && match.GetId() != machine.GetId() {
				return nil, fmt.Errorf("bridge inventory has multiple exact host matches")
			}
			match = machine
		}
	}
	return match, nil
}

// ArchiveMachine releases the Bridge attachment while preserving its durable
// history. It never contacts the adopted host or removes the Bridge key.
func (c *BridgeClient) ArchiveMachine(ctx context.Context, machineID string) error {
	_, machines, err := c.clients()
	if err != nil {
		return err
	}
	getReq := connect.NewRequest(&machinesv1.GetMachineRequest{Id: strings.TrimSpace(machineID)})
	if err := c.authorize(ctx, getReq.Header()); err != nil {
		return err
	}
	got, err := machines.GetMachine(ctx, getReq)
	if err != nil {
		return fmt.Errorf("read bridge machine before release: %w", err)
	}
	machine := got.Msg.GetMachine()
	if machine == nil || machine.GetId() != getReq.Msg.Id || getReq.Msg.Id == "" {
		return fmt.Errorf("bridge did not confirm the requested machine identity")
	}
	if machine.Lifecycle == "archived" {
		return nil
	}
	if machine.Lifecycle != "active" || machine.Version <= 0 {
		return fmt.Errorf("bridge machine has no active version")
	}
	archiveReq := connect.NewRequest(&machinesv1.ArchiveMachineRequest{Id: machine.Id, Version: machine.Version})
	if err := c.authorize(ctx, archiveReq.Header()); err != nil {
		return err
	}
	result, err := machines.ArchiveMachine(ctx, archiveReq)
	if err != nil {
		return fmt.Errorf("archive bridge machine attachment: %w", err)
	}
	archived := result.Msg.GetMachine()
	if archived.GetId() != machine.Id || archived.GetLifecycle() != "archived" {
		return fmt.Errorf("bridge did not confirm archive of the requested machine")
	}
	return nil
}

// MachineLifecycle reads the exact persisted Bridge machine identifier. A
// release retry may use this only to confirm an archive; it must not infer
// archive success from a locator or mutable host address.
func (c *BridgeClient) MachineLifecycle(ctx context.Context, machineID string) (string, error) {
	_, machines, err := c.clients()
	if err != nil {
		return "", err
	}
	req := connect.NewRequest(&machinesv1.GetMachineRequest{Id: strings.TrimSpace(machineID)})
	if err := c.authorize(ctx, req.Header()); err != nil {
		return "", err
	}
	resp, err := machines.GetMachine(ctx, req)
	if err != nil {
		return "", fmt.Errorf("read exact bridge machine lifecycle: %w", err)
	}
	if resp.Msg.GetMachine() == nil || resp.Msg.GetMachine().GetId() != strings.TrimSpace(machineID) {
		return "", fmt.Errorf("bridge returned a different machine identity")
	}
	return resp.Msg.GetMachine().GetLifecycle(), nil
}

func (c *BridgeClient) StartOnboarding(ctx context.Context, host, user, machineID string) (string, error) {
	return c.startOnboarding(ctx, host, user, machineID, "")
}

// StartOnboardingWithPassword is the request-scoped secure first-touch path.
// The byte slice is consumed and cleared here; Bridge owns the transient SSH
// use and zeroes its own copy. Callers must not persist or log the value.
func (c *BridgeClient) StartOnboardingWithPassword(ctx context.Context, host, user, machineID string, password []byte) (string, error) {
	defer clear(password)
	secret := string(password)
	defer func() { secret = "" }()
	return c.startOnboarding(ctx, host, user, machineID, secret)
}

func (c *BridgeClient) GetOnboarding(ctx context.Context, operationID string) (OnboardingEvidence, error) {
	onboard, _, err := c.clients()
	if err != nil {
		return OnboardingEvidence{}, err
	}
	req := connect.NewRequest(&onboardv1.GetOnboardingRequest{Id: strings.TrimSpace(operationID)})
	if err := c.authorize(ctx, req.Header()); err != nil {
		return OnboardingEvidence{}, err
	}
	resp, err := onboard.GetOnboarding(ctx, req)
	if err != nil {
		return OnboardingEvidence{}, fmt.Errorf("read bridge onboarding evidence failed")
	}
	op := resp.Msg.GetOp()
	if op == nil {
		return OnboardingEvidence{}, fmt.Errorf("bridge returned no onboarding operation")
	}
	return OnboardingEvidence{OperationID: op.GetId(), MachineID: op.GetMachineId(), Host: op.GetHost(), User: op.GetUser(), State: op.GetState().String()}, nil
}

// FindOnboarding reattaches to a durable operation after a lost response. It
// only returns an exact host and MachineID match; callers must reject any
// ambiguous result before advancing their local state.
func (c *BridgeClient) FindOnboarding(ctx context.Context, host, machineID string) (OnboardingEvidence, bool, error) {
	onboard, _, err := c.clients()
	if err != nil {
		return OnboardingEvidence{}, false, err
	}
	req := connect.NewRequest(&onboardv1.ListOnboardingsRequest{Host: strings.TrimSpace(host), Limit: 100})
	if err := c.authorize(ctx, req.Header()); err != nil {
		return OnboardingEvidence{}, false, err
	}
	resp, err := onboard.ListOnboardings(ctx, req)
	if err != nil {
		return OnboardingEvidence{}, false, fmt.Errorf("read bridge onboarding history failed")
	}
	var match OnboardingEvidence
	for _, op := range resp.Msg.GetOps() {
		if op.GetMachineId() != machineID || op.GetHost() != host {
			continue
		}
		candidate := OnboardingEvidence{OperationID: op.GetId(), MachineID: op.GetMachineId(), Host: op.GetHost(), User: op.GetUser(), State: op.GetState().String()}
		if match.OperationID != "" && match.OperationID != candidate.OperationID {
			return OnboardingEvidence{}, false, fmt.Errorf("bridge onboarding history has multiple matching operations")
		}
		match = candidate
	}
	return match, match.OperationID != "", nil
}

func (c *BridgeClient) startOnboarding(ctx context.Context, host, user, machineID, password string) (string, error) {
	onboard, _, err := c.clients()
	if err != nil {
		return "", err
	}
	req := connect.NewRequest(&onboardv1.StartOnboardingRequest{Host: host, User: user, MachineId: machineID, SshPassword: password})
	defer func() { req.Msg.SshPassword = "" }()
	if err := c.authorize(ctx, req.Header()); err != nil {
		return "", err
	}
	resp, err := onboard.StartOnboarding(ctx, req)
	if err != nil || strings.TrimSpace(resp.Msg.GetOpId()) == "" {
		// Do not propagate transport details that could contain request data.
		return "", fmt.Errorf("start bridge onboarding failed")
	}
	return resp.Msg.GetOpId(), nil
}

func (c *BridgeClient) authorize(ctx context.Context, headers interface{ Set(string, string) }) error {
	if c.Token == nil {
		return fmt.Errorf("Bridge owner authorization is unavailable")
	}
	token, err := c.Token(ctx)
	if err != nil || strings.TrimSpace(token) == "" || token != strings.TrimSpace(token) {
		return fmt.Errorf("Bridge owner authorization is unavailable")
	}
	headers.Set("Authorization", "Bearer "+token)
	return nil
}
