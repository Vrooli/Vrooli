package integration

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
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

// OnboardingKey is the canonical authorized-key line for the key Bridge uses to
// first-touch a rented server. A provider can be handed this key at create time
// so the server accepts Bridge the moment it boots, without any user-data
// script. It is the same key FirstBoot installs.
func (c *BridgeClient) OnboardingKey(ctx context.Context) (string, error) {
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
	return enroll.PublicKey(resp.Msg.GetPublicKey(), resp.Msg.GetFingerprint())
}

// RegisterRental checks the actual returned Machine. Bridge deduplicates
// active locator claims, so a successful CreateMachine may describe another
// customer's previous rental of the same address.
func (c *BridgeClient) RegisterRental(ctx context.Context, host string, port int, since time.Time) (string, error) {
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) || since.IsZero() {
		return "", rental.ErrRegistrationInput
	}
	// Several servers can share one address and answer on different ports. The
	// port is part of what Bridge claims; its Machine keeps the plain address.
	at := host
	if port != 0 && port != 22 {
		at = net.JoinHostPort(host, strconv.Itoa(port))
	}
	machine, err := c.createMachine(ctx, at)
	if err != nil {
		return "", err
	}
	if machine.GetId() == "" || machine.GetLifecycle() != "active" || !machine.GetCreatedAt().IsValid() || machine.GetCreatedAt().AsTime().Before(since) ||
		len(machine.GetLocators()) != 1 || machine.Locators[0].GetKind() != "ip" || machine.Locators[0].GetValue() != host ||
		machine.GetEnrollmentGeneration() != 0 || len(machine.NodeLineage) != 0 {
		return "", rental.ErrRegistrationMismatch
	}
	return machine.Id, nil
}

func (c *BridgeClient) createMachine(ctx context.Context, host string) (*machinesv1.Machine, error) {
	_, machines, err := c.clients(ctx)
	if err != nil {
		return nil, rental.ErrRegistrationUnavailable
	}
	req := connect.NewRequest(&machinesv1.CreateMachineRequest{Locators: []*machinesv1.ConnectionLocator{{Kind: "ip", Value: host}}})
	if err := c.authorize(ctx, req.Header()); err != nil {
		return nil, rental.ErrRegistrationOwner
	}
	resp, err := machines.CreateMachine(ctx, req)
	if err != nil {
		switch connect.CodeOf(err) {
		case connect.CodePermissionDenied, connect.CodeUnauthenticated:
			return nil, rental.ErrRegistrationOwner
		case connect.CodeUnavailable, connect.CodeDeadlineExceeded:
			return nil, rental.ErrRegistrationUnavailable
		case connect.CodeInvalidArgument:
			return nil, rental.ErrRegistrationRejected
		default:
			return nil, fmt.Errorf("create bridge machine: %w", err)
		}
	}
	if resp.Msg.GetMachine() == nil {
		return nil, rental.ErrRegistrationMismatch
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

// Delivery reads what the latest join of this computer did with the apps it is
// sent. A join that failed brought none.
func (c *BridgeClient) Delivery(ctx context.Context, host, machineID string) (rental.Delivery, error) {
	var none rental.Delivery
	onboard, _, err := c.clients(ctx)
	if err != nil {
		return none, err
	}
	list := connect.NewRequest(&onboardv1.ListOnboardingsRequest{Host: strings.TrimSpace(host), Limit: 100})
	if err := c.authorize(ctx, list.Header()); err != nil {
		return none, err
	}
	all, err := onboard.ListOnboardings(ctx, list)
	if err != nil {
		return none, fmt.Errorf("read bridge onboarding history failed")
	}
	var latest *onboardv1.OnboardingOp
	for _, op := range all.Msg.GetOps() {
		if op.GetMachineId() == machineID && (latest == nil || op.GetCreatedAt().AsTime().After(latest.GetCreatedAt().AsTime())) {
			latest = op
		}
	}
	if latest == nil {
		return none, nil
	}
	req := connect.NewRequest(&onboardv1.GetOnboardingRequest{Id: latest.GetId()})
	if err := c.authorize(ctx, req.Header()); err != nil {
		return none, err
	}
	got, err := onboard.GetOnboarding(ctx, req)
	if err != nil || got.Msg.GetOp() == nil {
		return none, fmt.Errorf("read bridge onboarding evidence failed")
	}
	op := got.Msg.GetOp()
	missing := false
	for _, event := range got.Msg.GetEvents() {
		// Bridge's name for the step that sends them.
		if event.GetStepId() == "packaged-apps" {
			missing = event.GetStatus() == onboardv1.OnboardingStepStatus_ONBOARDING_STEP_STATUS_FAILED
		}
	}
	switch op.GetState() {
	case onboardv1.OnboardingState_ONBOARDING_STATE_SUCCEEDED, onboardv1.OnboardingState_ONBOARDING_STATE_PAIRED:
	case onboardv1.OnboardingState_ONBOARDING_STATE_FAILED, onboardv1.OnboardingState_ONBOARDING_STATE_CANCELLED:
		missing = true
	default:
		return rental.Delivery{Running: true}, nil
	}
	return rental.Delivery{Missing: missing, Ended: op.GetFinishedAt().AsTime()}, nil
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

func (c *BridgeClient) StartOnboarding(ctx context.Context, computer enroll.Computer) (string, error) {
	onboard, _, err := c.clients(ctx)
	if err != nil {
		return "", err
	}
	req := connect.NewRequest(enroll.JoinRequest(computer))
	if err := c.authorize(ctx, req.Header()); err != nil {
		return "", err
	}
	resp, err := onboard.StartOnboarding(ctx, req)
	// These two are Bridge's checks of the request, before it starts anything.
	if code := connect.CodeOf(err); code == connect.CodeInvalidArgument || code == connect.CodeFailedPrecondition {
		return "", fmt.Errorf("%w: %w", rental.ErrRefused, err)
	}
	if err != nil || strings.TrimSpace(resp.Msg.GetOpId()) == "" {
		return "", fmt.Errorf("start bridge onboarding failed")
	}
	return resp.Msg.GetOpId(), nil
}

// JoinsRented asks the Bridge that is running whether it would join a rented
// server, with the request a join makes, as a try that changes nothing. Only a
// clear yes counts: an older Bridge refuses the way back, and one that does not
// answer is not known to join.
func (c *BridgeClient) JoinsRented(ctx context.Context) bool { return c.tries(ctx, "presence") }

// SendsApps asks the same about a rented computer that also gets the apps it is
// rented for.
func (c *BridgeClient) SendsApps(ctx context.Context) bool { return c.tries(ctx, "rental") }

func (c *BridgeClient) tries(ctx context.Context, preset string) bool {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	onboard, _, err := c.clients(ctx)
	if err != nil {
		return false
	}
	// An address kept for examples and a machine nobody has: nothing is touched.
	join := enroll.JoinRequest(enroll.Computer{Host: "203.0.113.1", User: "root", MachineID: "can-you-join", Rented: true})
	join.SetupPreset = preset
	req := connect.NewRequest(join)
	req.Header().Set("X-Dry-Run", "true")
	if err := c.authorize(ctx, req.Header()); err != nil {
		return false
	}
	resp, err := onboard.StartOnboarding(ctx, req)
	return err == nil && resp.Msg.GetDryRun()
}

// Leave revokes the node of a computer that is gone and removes its entry, so
// that Bridge stops reaching for it and the address is free for the next one.
func (c *BridgeClient) Leave(ctx context.Context, machineID string) error {
	_, machines, err := c.clients(ctx)
	if err != nil {
		return err
	}
	read := func() (*machinesv1.Machine, error) {
		req := connect.NewRequest(&machinesv1.GetMachineRequest{Id: machineID})
		if err := c.authorize(ctx, req.Header()); err != nil {
			return nil, err
		}
		resp, err := machines.GetMachine(ctx, req)
		if connect.CodeOf(err) == connect.CodeNotFound {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read bridge machine: %w", err)
		}
		return resp.Msg.GetMachine(), nil
	}
	machine, err := read()
	if err != nil || machine == nil || machine.GetLifecycle() == "removed" {
		return err
	}
	if slices.ContainsFunc(machine.GetNodeLineage(), func(n *machinesv1.NodeLineage) bool { return n.GetCurrent() }) {
		req := connect.NewRequest(&machinesv1.RevokeMachineNodeRequest{MachineId: machineID})
		if err := c.authorize(ctx, req.Header()); err != nil {
			return err
		}
		if _, err := machines.RevokeMachineNode(ctx, req); err != nil {
			return fmt.Errorf("revoke bridge node: %w", err)
		}
		if machine, err = read(); err != nil || machine == nil {
			return err
		}
	}
	req := connect.NewRequest(&machinesv1.RemoveMachineRequest{Id: machineID, Version: machine.GetVersion()})
	if err := c.authorize(ctx, req.Header()); err != nil {
		return err
	}
	if _, err := machines.RemoveMachine(ctx, req); err != nil {
		return fmt.Errorf("remove bridge machine: %w", err)
	}
	return nil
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
