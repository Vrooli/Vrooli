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
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidtvremote"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/googlecast"

	"github.com/google/uuid"
)

type DiscoveredService struct {
	StrategyID       string            `json:"strategy_id"`
	Transport        string            `json:"transport"`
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
	probe := map[string]bool{}
	for _, service := range requested {
		name := strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(service)), "."), ".local")
		switch {
		case slices.Contains(discovery.GoogleCastServices, name):
			probe["google-cast"] = true
		case slices.Contains(discovery.AndroidTVRemoteServices, name):
			probe["android-tv-remote"] = true
		default:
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
	for _, id := range []string{"android-tv-remote", "google-cast"} {
		if len(filter) != 0 && !probe[id] {
			continue
		}
		item, ok := s.registry.Get(id)
		if !ok {
			continue
		}
		declaration, _ := strategy.DescribeInventory(ctx, item)
		pairingAvailable := declaration.Capabilities[strategy.CapPairing].Status == strategy.StatusAvailable
		switch id {
		case "android-tv-remote":
			if remote, ok := item.(*androidtvremote.Strategy); ok {
				pairingAvailable = pairingAvailable && remote.PairingAvailable()
			}
			discoverer, ok := item.(interface {
				DiscoverMDNS(context.Context) ([]androidtvremote.Device, error)
			})
			if ok {
				devices, err := discoverer.DiscoverMDNS(ctx)
				if err != nil {
					failures = append(failures, id+": "+err.Error())
					continue
				}
				for _, device := range devices {
					paired := false
					if checker, checkerOK := item.(interface {
						IsPaired(context.Context, string) bool
					}); checkerOK {
						paired = checker.IsPaired(ctx, device.Serial)
					}
					services = append(services, DiscoveredService{StrategyID: id, Transport: "android-tv-remote", Service: device.Service, ID: device.InventoryID(), Name: targetName(devicedomain.Record{ID: device.InventoryID(), IdentityKey: device.IdentityKey, Name: device.Name, Model: device.Model, Endpoint: device.Endpoint}, ""), Model: device.Model, Endpoint: device.Endpoint, Address: device.Address, Port: device.Port, TXT: device.TXT, IdentityKey: device.IdentityKey, IdentityKind: device.IdentityKind, Paired: paired, PairingAvailable: pairingAvailable})
				}
			}
		case "google-cast":
			discoverer, ok := item.(interface {
				DiscoverCast(context.Context) ([]googlecast.Device, error)
			})
			if ok {
				devices, err := discoverer.DiscoverCast(ctx)
				if err != nil {
					failures = append(failures, id+": "+err.Error())
					continue
				}
				for _, device := range devices {
					services = append(services, DiscoveredService{StrategyID: id, Transport: "google-cast", Service: device.Service, ID: device.InventoryID(), Name: targetName(devicedomain.Record{ID: device.InventoryID(), IdentityKey: device.IdentityKey, Name: device.Name, Model: device.Model, Endpoint: device.Endpoint}, ""), Model: device.Model, Endpoint: device.Endpoint, Address: device.Address, Port: device.Port, TXT: device.TXT, IdentityKey: device.IdentityKey, IdentityKind: device.IdentityKind, PairingAvailable: pairingAvailable})
				}
			}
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
	adapter, _ := s.registry.Get("android-tv-remote")
	remote, ok := adapter.(*androidtvremote.Strategy)
	if !ok || !remote.PairingAvailable() {
		return nil, fmt.Errorf("Android TV Remote pairing requires a configured certificate store")
	}
	observed, err := remote.DiscoverMDNS(ctx)
	if err != nil {
		return nil, fmt.Errorf("Android TV Remote discovery unavailable")
	}
	var selected *androidtvremote.Device
	for i := range observed {
		d := &observed[i]
		if d.InventoryID() != deviceID || strings.TrimSpace(d.Serial) == "" || strings.TrimSpace(d.Endpoint) == "" {
			continue
		}
		if selected != nil && (selected.Serial != d.Serial || selected.Endpoint != d.Endpoint) {
			return nil, fmt.Errorf("ambiguous Android TV Remote identity")
		}
		selected = d
	}
	if selected == nil {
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
			Kind: "physical", StrategyID: remote.ID(), Transport: remote.ID(), ObservedAt: time.Now().UTC(),
			Status: strategy.StatusUnavailable, Health: strategy.StatusUnavailable, HealthReason: "pairing_required",
		})
	} else if known.StrategyID == remote.ID() && known.Serial != "" && known.Serial != selected.Serial {
		return nil, fmt.Errorf("the selected Android TV Remote identity changed")
	}
	return remote.ForPairing(*selected), nil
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
