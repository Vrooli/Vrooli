package control

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/discovery"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"

	"github.com/google/uuid"
)

type DiscoveredService struct {
	StrategyID       string            `json:"strategy_id"`
	Transport        string            `json:"transport"`
	TransportKind    string            `json:"transport_kind,omitempty"`
	Service          string            `json:"service"`
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	Model            string            `json:"model,omitempty"`
	Endpoint         string            `json:"endpoint"`
	Address          string            `json:"address,omitempty"`
	Port             int               `json:"port,omitempty"`
	TXT              map[string]string `json:"txt,omitempty"`
	IdentityKey      string            `json:"identity_key,omitempty"`
	IdentityKind     string            `json:"identity_kind,omitempty"`
	Paired           bool              `json:"paired"`
	PairingAvailable bool              `json:"pairing_available"`
}

// DiscoverLAN returns a transient view. A service filter also narrows the
// transports that are actually contacted.
func (s *Service) DiscoverLAN(ctx context.Context, requested ...string) ([]DiscoveredService, error) {
	filter := map[string]bool{}
	for _, service := range requested {
		name := strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(service)), "."), ".local")
		if name == "" {
			return nil, ErrDiscoveryScope
		}
		filter[name] = true
	}
	ctx, finish, err := s.beginDiscovery(ctx)
	if err != nil {
		return nil, err
	}
	defer finish()
	services := []DiscoveredService{}
	var failures []string
	discoverers := make([]strategy.ServiceDiscoverer, 0)
	knownServices := map[string]bool{}
	for _, adapter := range s.registry.Strategies() {
		discoverer, ok := adapter.(strategy.ServiceDiscoverer)
		if !ok {
			continue
		}
		discoverers = append(discoverers, discoverer)
		for _, name := range discoverer.DiscoveredServiceTypes() {
			knownServices[strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), "."), ".local")] = true
		}
	}
	for name := range filter {
		if !knownServices[name] {
			return nil, ErrDiscoveryScope
		}
	}
	for _, discoverer := range discoverers {
		serviceTypes := discoverer.DiscoveredServiceTypes()
		if len(filter) != 0 {
			matched := false
			for _, serviceType := range serviceTypes {
				name := strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(serviceType)), "."), ".local")
				if filter[name] {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		adapter, ok := discoverer.(strategy.Strategy)
		if !ok {
			continue
		}
		id := adapter.ID()
		transportKind := ""
		if profiler, ok := adapter.(strategy.Profiler); ok {
			transportKind = profiler.Profile().TransportKind
		}
		targets, discoverErr := discoverer.DiscoverTargets(ctx)
		if discoverErr != nil {
			detail := discoverErr.Error()
			if diagnostic := discovery.Diagnose(discoverErr); diagnostic.NextAction != "" {
				detail += " — " + diagnostic.NextAction
			}
			failures = append(failures, id+": "+detail)
			continue
		}
		for _, target := range targets {
			transport := firstNonEmpty(target.Transport, id)
			name := targetName(devicedomain.Record{ID: target.InventoryID(), IdentityKey: target.IdentityKey, Name: target.Name, Model: target.Model, Endpoint: target.Endpoint}, "")
			services = append(services, DiscoveredService{
				StrategyID: id, Transport: transport, TransportKind: transportKind, Service: target.Service, ID: target.InventoryID(),
				Name: name, Model: target.Model, Endpoint: target.Endpoint, Address: target.Address, Port: target.Port,
				TXT: target.TXT, IdentityKey: target.IdentityKey, IdentityKind: target.IdentityKind,
				Paired: target.Paired, PairingAvailable: target.PairingAvailable,
			})
		}
	}
	if len(filter) > 0 {
		services = slices.DeleteFunc(services, func(item DiscoveredService) bool {
			return !filter[strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(item.Service), "."), ".local")]
		})
	}
	if len(failures) > 0 {
		return services, fmt.Errorf("LAN discovery degraded: %s", strings.Join(failures, "; "))
	}
	return services, nil
}

var pairingPIN = regexp.MustCompile(`^[0-9a-fA-F]{6}$`)

const pairingSessionTTL = 2 * time.Minute

// preparePairingAdapter resolves the selected service exactly once, without
// probing unrelated transports or following an address to a different TV.
func (s *Service) preparePairingAdapter(ctx context.Context, deviceID string) (strategy.Pairer, error) {
	var selectedAdapter strategy.Strategy
	var selected strategy.DiscoveredTarget
	found := false
	for _, adapter := range s.registry.Strategies() {
		discoverer, ok := adapter.(strategy.ServiceDiscoverer)
		if !ok {
			continue
		}
		scoper, ok := adapter.(strategy.PairingTargetScoper)
		if !ok {
			continue
		}
		if availability, ok := adapter.(strategy.PairingAvailability); ok && !availability.PairingAvailable() {
			continue
		}
		targets, err := discoverer.DiscoverTargets(ctx)
		if err != nil {
			return nil, fmt.Errorf("Android TV Remote discovery unavailable")
		}
		for i := range targets {
			target := &targets[i]
			if target.InventoryID() != deviceID || strings.TrimSpace(target.Serial) == "" || strings.TrimSpace(target.Endpoint) == "" {
				continue
			}
			if found && (selected.Serial != target.Serial || selected.Endpoint != target.Endpoint) {
				return nil, fmt.Errorf("ambiguous Android TV Remote identity")
			}
			selectedAdapter, selected, found = adapter, *target, true
			if _, ok := scoper.ScopePairingTarget(*target); !ok {
				return nil, fmt.Errorf("the selected Android TV Remote was not discovered")
			}
		}
	}
	if !found || selectedAdapter == nil {
		if !anyPairingCapable(s.registry.Strategies()) {
			return nil, fmt.Errorf("Android TV Remote pairing requires a configured certificate store")
		}
		return nil, fmt.Errorf("the selected Android TV Remote was not discovered")
	}
	unlock, err := s.lockInventory(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if known, exists := s.devices.Get(deviceID); !exists {
		s.devices.UpsertIdentity(devicedomain.Record{
			ID: deviceID, IdentityKey: selected.IdentityKey, IdentityKind: selected.IdentityKind,
			Serial: selected.Serial, Name: selected.Name, Model: selected.Model, Endpoint: selected.Endpoint,
			Kind: "physical", StrategyID: selectedAdapter.ID(), Transport: selectedAdapter.ID(), ObservedAt: time.Now().UTC(),
			Status: strategy.StatusUnavailable, Health: strategy.StatusUnavailable, HealthReason: "pairing_required",
		})
	} else if known.StrategyID == selectedAdapter.ID() && known.Serial != "" && known.Serial != selected.Serial {
		return nil, fmt.Errorf("the selected Android TV Remote identity changed")
	}
	for _, adapter := range s.registry.Strategies() {
		if adapter.ID() != selectedAdapter.ID() {
			continue
		}
		if scoper, ok := adapter.(strategy.PairingTargetScoper); ok {
			if pairer, ok := scoper.ScopePairingTarget(selected); ok {
				return pairer, nil
			}
		}
	}
	return nil, fmt.Errorf("the selected Android TV Remote was not discovered")
}

func anyPairingCapable(adapters []strategy.Strategy) bool {
	for _, adapter := range adapters {
		if _, ok := adapter.(strategy.PairingTargetScoper); !ok {
			continue
		}
		if availability, ok := adapter.(strategy.PairingAvailability); !ok || availability.PairingAvailable() {
			return true
		}
	}
	return false
}

// BeginPairDevice reserves a single prompt for this television before the
// network exchange. Only its originating operator may consume or dismiss it.
func (s *Service) BeginPairDevice(ctx context.Context, owner, deviceID string) (string, error) {
	if owner == "" || !strings.HasPrefix(deviceID, "android-tv:") || strings.TrimSpace(strings.TrimPrefix(deviceID, "android-tv:")) == "" || strings.ContainsAny(deviceID, "/\\?#\r\n\t\x00") {
		return "", fmt.Errorf("a pairing owner and target are required")
	}
	pairingID := uuid.NewString()
	s.mu.Lock()
	for _, pending := range s.pendingPairings {
		if pending.deviceID == deviceID {
			s.mu.Unlock()
			return "", fmt.Errorf("a pairing attempt is already active for this television")
		}
	}
	if s.pendingPairings == nil {
		s.pendingPairings = map[string]pendingPairing{}
	}
	p := pendingPairing{owner: owner, deviceID: deviceID}
	s.pendingPairings[pairingID] = p
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	pairer, err := s.preparePairingAdapter(ctx, deviceID)
	if err == nil {
		p.session, err = pairer.BeginPairing(ctx)
	}
	s.mu.Lock()
	if err != nil || p.session == nil {
		delete(s.pendingPairings, pairingID)
		s.mu.Unlock()
		if err != nil {
			return "", err
		}
		return "", fmt.Errorf("pairing handshake unavailable")
	}
	p.expiresAt = time.Now().Add(pairingSessionTTL)
	p.timer = time.AfterFunc(pairingSessionTTL, func() { s.expirePairing(pairingID) })
	s.pendingPairings[pairingID] = p
	s.mu.Unlock()
	if ctx.Err() != nil {
		_ = s.CancelPairDevice(owner, deviceID, pairingID)
		return "", ctx.Err()
	}
	return pairingID, nil
}

// takePairing selects the sole terminal action. Timeout, cancellation and
// completion race on the same transition, without holding the service lock
// across TLS shutdown or the final code exchange.
func (s *Service) takePairing(owner, deviceID, pairingID string, expiry bool) (pendingPairing, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pendingPairings[pairingID]
	if !ok || p.session == nil || (expiry && time.Now().Before(p.expiresAt)) || (!expiry && (owner == "" || owner != p.owner || deviceID != p.deviceID)) {
		return pendingPairing{}, nil
	}
	next, admitted := p.close.beginClose()
	if !admitted {
		return pendingPairing{}, fmt.Errorf("pairing session is closing or its closure is uncertain")
	}
	if p.timer != nil {
		p.timer.Stop()
	}
	p.close = next
	s.pendingPairings[pairingID] = p
	return p, nil
}

func (s *Service) closePairing(pairingID string, p pendingPairing) error {
	err := p.session.Close()
	s.mu.Lock()
	s.settlePairingClose(pairingID, err)
	s.mu.Unlock()
	if err != nil {
		return fmt.Errorf("pairing shutdown could not be verified")
	}
	return nil
}

func (s *Service) expirePairing(pairingID string) {
	if p, _ := s.takePairing("", "", pairingID, true); p.session != nil {
		_ = s.closePairing(pairingID, p)
	}
}

func (s *Service) CancelPairDevice(owner, deviceID, pairingID string) error {
	p, err := s.takePairing(owner, deviceID, pairingID, false)
	if err != nil || p.session == nil {
		return err
	}
	return s.closePairing(pairingID, p)
}

func (s *Service) CompletePairDevice(ctx context.Context, owner, deviceID, pairingID string, secret []byte) (strategy.PairResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	defer clear(secret)
	p, err := s.takePairing(owner, deviceID, pairingID, false)
	result := strategy.PairResult{Outcome: "failed", Transport: "android-tv-remote"}
	if err != nil || p.session == nil {
		return result, fmt.Errorf("pairing session is unavailable or expired")
	}
	switch {
	case !time.Now().Before(p.expiresAt):
		err = fmt.Errorf("pairing session expired")
	case !pairingPIN.Match(secret):
		result.Outcome = "invalid"
		err = fmt.Errorf("pairing code must contain exactly six hexadecimal characters")
	default:
		result, err = p.session.Complete(ctx, secret)
		if err != nil {
			err = fmt.Errorf("pairing failed: %s", result.Detail)
		}
	}
	// An incorrect code is an exchange failure. Only a failed Close means the
	// host cannot account for a live connection.
	closeErr := s.closePairing(pairingID, p)
	s.recordPairAudit(ctx, p.deviceID, result.Transport, result.Outcome)
	if err != nil {
		return result, err
	}
	return result, closeErr
}

func (s *Service) recordPairAudit(ctx context.Context, deviceID, transport, outcome string) {
	record := Audit{ID: uuid.NewString(), Actor: "operator", DeviceID: deviceID, Transport: transport, Verb: "pair", Outcome: outcome, CreatedAt: time.Now().UTC(), RedactionVerified: true, Interactive: true, EvidenceBacked: false}

	s.journal.Append(ctx, record)
}

// settlePairingClose applies the outcome of a close the caller began: a
// verified close removes the session, a failed one leaves it uncertain. The
// caller holds s.mu.
func (s *Service) settlePairingClose(pairingID string, closeErr error) {
	current, stillPending := s.pendingPairings[pairingID]
	if !stillPending {
		return
	}
	next, removed := current.close.closeResult(closeErr)
	if removed {
		delete(s.pendingPairings, pairingID)
		return
	}
	current.close = next
	s.pendingPairings[pairingID] = current
}
