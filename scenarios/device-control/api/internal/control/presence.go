package control

import (
	"context"
	"errors"
	"strings"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	identitydomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// Presence keeps the devices a person already added connected. It is not
// discovery: it reads the local ADB listing and retries saved routes of
// retained identities, each verified against its stored hardware claim. It
// never browses the network for new devices, pairs, wakes a screen or sends
// input. A device that needs its owner (USB authorization) is left alone.
type Presence struct {
	Interval   time.Duration // time between sweeps
	MaxBackoff time.Duration // longest wait between retries of one absent device
	Attempt    time.Duration // budget for one listing or one reconnect
}

// DefaultPresence favors a quick return after a restart, a cable or Wi-Fi
// drop, then backs off for a device that stays away.
var DefaultPresence = Presence{Interval: 30 * time.Second, MaxBackoff: 10 * time.Minute, Attempt: 25 * time.Second}

// ParsePresence reads the one setting. Keeping saved devices connected is the
// default; "false" turns it off for a host that must never contact a device
// unless asked.
func ParsePresence(raw string) (Presence, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "true":
		return DefaultPresence, nil
	case "false":
		return Presence{}, nil
	}
	return Presence{}, errors.New("DEVICE_CONTROL_KEEP_CONNECTED must be true or false")
}

type presenceRetry struct {
	wait time.Duration
	next time.Time
}

// KeepConnected runs until ctx ends. Explicit scans, viewers and leases share
// the same inventory gate, so a sweep waits its turn and never preempts them.
func (s *Service) KeepConnected(ctx context.Context, policy Presence) {
	if policy.Interval <= 0 || policy.Attempt <= 0 {
		return
	}
	retries := map[string]presenceRetry{}
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		s.restorePresence(ctx, policy, retries, time.Now())
		timer.Reset(policy.Interval)
	}
}

func (s *Service) restorePresence(ctx context.Context, policy Presence, retries map[string]presenceRetry, now time.Time) {
	if s.targetDiscovery.stopped() {
		return // draining for maintenance or shutdown
	}
	absent := s.absentDevices()
	if _, known := s.registry.Get("android-adb"); known && s.hasRetained("android-adb") {
		scan, cancel := context.WithTimeout(ctx, policy.Attempt)
		_, _ = s.DiscoverDevices(scan, "android", "")
		cancel()
		absent = s.absentDevices()
	}
	for id := range retries {
		if _, away := absent[id]; !away {
			delete(retries, id)
		}
	}
	for id := range absent {
		if ctx.Err() != nil {
			return
		}
		retry := retries[id]
		if now.Before(retry.next) {
			continue
		}
		attempt, cancel := context.WithTimeout(ctx, policy.Attempt)
		_, err := s.ReconnectDevice(attempt, id)
		cancel()
		if err == nil {
			delete(retries, id)
			continue
		}
		retry.wait = min(max(2*retry.wait, policy.Interval), max(policy.MaxBackoff, policy.Interval))
		retry.next = now.Add(retry.wait)
		retries[id] = retry
	}
}

func (s *Service) hasRetained(strategyID string) bool {
	for _, record := range s.devices.List() {
		if retiredObservation(record) || record.BridgeID != "" || record.HostNodeID != "" {
			continue
		}
		if record.StrategyID == strategyID {
			return true
		}
		for _, profile := range record.Transports {
			if profile.StrategyID == strategyID {
				return true
			}
		}
	}
	return false
}

func (s *Service) absentDevices() map[string]struct{} {
	absent := map[string]struct{}{}
	for _, record := range s.devices.List() {
		if presenceOwned(record) && !reachable(record) {
			absent[record.ID] = struct{}{}
		}
	}
	return absent
}

// presenceOwned selects identities this host may reconnect without a person.
// Emulators start on request, Bridge devices belong to their node, and an
// unauthorized phone waits for its owner to accept this computer.
func presenceOwned(record devicedomain.Record) bool {
	if record.BridgeID != "" || record.HostNodeID != "" || retiredObservation(record) || strings.HasPrefix(record.ID, "unreachable:") {
		return false
	}
	if deviceFromRecord(record).Kind != "physical" || record.Status == "unauthorized" {
		return false
	}
	switch record.StrategyID {
	case "android-adb":
		return firstNonEmpty(record.Endpoint, record.Serial) != ""
	case "google-cast":
		for _, profile := range record.Transports {
			if _, ok := retainedCast(record, profile); ok {
				return true
			}
		}
	case "android-tv-remote":
		return len(record.Claims) > 0
	}
	return false
}

func reachable(record devicedomain.Record) bool {
	switch deviceFromRecord(record).Status {
	case strategy.StatusAvailable, strategy.StatusDegraded:
		return true
	}
	return false
}

// retiredObservation identifies retained rows that can never be opened again.
// Their audit, evidence and history stay addressable by ID. They are left out
// of the device list and are never reconnected.
func retiredObservation(record devicedomain.Record) bool {
	return legacyEmulatorRecord(record) || legacyServiceRecord(record) || wipedEmulatorRecord(record)
}

// An earlier browser saved every DNS-SD instance it saw as a TV remote, such
// as a speaker's Cast zone or a music player. Only an Android TV Remote
// service, or an identity with a hardware claim, is a TV.
func legacyServiceRecord(record devicedomain.Record) bool {
	if record.StrategyID != "android-tv-remote" || len(record.Claims) > 0 {
		return false
	}
	instance := strings.ToLower(firstNonEmpty(record.Serial, strings.TrimPrefix(record.ID, "android-tv:")))
	if !strings.HasSuffix(instance, "._tcp.local") {
		return false
	}
	return !strings.Contains(instance, "._androidtvremote2._tcp.") && !strings.Contains(instance, "._androidtvremote._tcp.")
}

// An emulator identity belongs to one installation of a profile. Once its
// data is wiped and no profile name was retained, nothing can start it again.
// The profile itself is still offered wherever emulators are started.
func wipedEmulatorRecord(record devicedomain.Record) bool {
	return record.StrategyID == "android-adb" && identitydomain.IsAndroidAVD(record.Serial) &&
		!reachable(record) && strings.TrimSpace(record.Model) == "" && strings.TrimSpace(record.Name) == ""
}
