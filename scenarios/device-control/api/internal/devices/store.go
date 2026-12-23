// Package devices owns the durable-in-memory identity map for physical targets.
// It deliberately knows nothing about how a strategy drives a device.
package devices

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type Record struct {
	ID, Name, Kind, DeviceClass, Serial, Model, OSVersion, StrategyID string
	BridgeID, BridgeKind, TransportKind                               string
	IdentityKey                                                       string
	IdentityKind                                                      string
	Claims                                                            []identity.IdentityClaim
	IdentityReason                                                    string
	Endpoint                                                          string
	Status, Health, HealthReason, HostNodeID, Transport               string
	Capabilities                                                      []strategy.Capability
	Operations                                                        []string
	LiveCapture                                                       []string
	Properties                                                        []strategy.PropertyDescriptor
	FirstSeenAt, LastSeenAt                                           time.Time
	ObservedAt                                                        time.Time
	Transports                                                        []strategy.DeviceTransport
}

type Store struct {
	mu      sync.RWMutex
	records map[string]Record
	merges  map[string]MergeSnapshot
}

type MergeSnapshot struct {
	CanonicalBefore Record
	Members         map[string]Record
	Claim           identity.IdentityClaim
}

func NewStore() *Store {
	return &Store{records: map[string]Record{}, merges: map[string]MergeSnapshot{}}
}

// ADBSerialClaim identifies the Android hardware even when a composed
// device currently selects a Cast or TV remote endpoint.
func (r Record) ADBSerialClaim() string {
	for _, claim := range r.Claims {
		if claim.Kind == identity.ADBSerial {
			return claim.Value
		}
	}
	return ""
}

// Local enumeration refreshes routes independently of the attached-device
// registry. It cannot silently detach a previously bound identity.
func inheritAttachment(record *Record, existing Record) {
	if existing.BridgeID != "" && record.BridgeID == "" {
		record.BridgeID, record.BridgeKind = existing.BridgeID, existing.BridgeKind
		if record.HostNodeID == "" {
			record.HostNodeID = existing.HostNodeID
		}
	}
}

func (s *Store) Upsert(record Record) Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := record.ObservedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	old, existed := s.records[record.ID]
	inheritAttachment(&record, old)
	if !existed || old.FirstSeenAt.IsZero() {
		record.FirstSeenAt = now
	} else {
		record.FirstSeenAt = old.FirstSeenAt
	}
	record.LastSeenAt = now
	record.ObservedAt = now
	if len(record.Capabilities) == 0 {
		record.Capabilities = old.Capabilities
	}
	if len(record.Properties) == 0 {
		record.Properties = old.Properties
	}
	s.records[record.ID] = clone(record)
	return clone(record)
}

// UpsertIdentity writes a device under its hardware identity and removes
// stale endpoint-keyed rows for the same physical target. A transport address
// is deliberately treated as an alias, never as a second device.
func (s *Store) UpsertIdentity(record Record) Record {
	saved, _ := s.UpsertIdentityWithPersistence(record, nil)
	return saved
}

// UpsertIdentityWithPersistence retains the resolved identity and its
// profiles before readers can act on a newly trusted transport.
func (s *Store) UpsertIdentityWithPersistence(record Record, persist func(Record) error) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record.Claims = normalizedClaims(record)
	if len(record.Claims) > 0 && record.IdentityKey == "" {
		record.IdentityKey = record.Claims[0].Value
	}
	canonicalID := record.ID
	var existing Record
	var hasExisting bool
	for id, candidate := range s.records {
		if candidate.Kind != "physical" || id == record.ID {
			continue
		}
		candidateClaims := candidate.Claims
		if len(candidateClaims) == 0 {
			candidateClaims = normalizedClaims(candidate)
		}
		if identity.ClaimsMatch(candidateClaims, record.Claims) {
			canonicalID, existing, hasExisting = id, candidate, true
			existing.Claims = candidateClaims
			break
		}
		if sameEndpoint(candidate.Endpoint, record.Endpoint) && record.Endpoint != "" {
			record.IdentityReason = "address-only-correlation-refused"
			candidate.IdentityReason = "address-only-correlation-refused"
			s.records[id] = clone(candidate)
		}
	}
	if current, ok := s.records[canonicalID]; ok {
		if len(current.Claims) > 0 && len(record.Claims) > 0 && !identity.ClaimsMatch(current.Claims, record.Claims) {
			// A reused transport id with a conflicting hardware claim is a
			// distinct identity, never an overwrite of the old audit owner.
			canonicalID = record.ID + "#conflict-" + string(record.Claims[0].Kind)
		} else {
			existing, hasExisting = current, true
		}
	}
	if hasExisting {
		record.ID = canonicalID
		inheritAttachment(&record, existing)
		record.FirstSeenAt = existing.FirstSeenAt
		record.Transports = mergeTransports(existing.Transports, record)
		record.Claims = mergeClaims(existing.Claims, record.Claims)
		if record.StrategyID == "" {
			record.StrategyID = existing.StrategyID
		}
		if record.Transport == "" {
			record.Transport = existing.Transport
		}
		if record.Serial == "" {
			record.Serial = existing.Serial
		}
		if record.DeviceClass == "" {
			record.DeviceClass = existing.DeviceClass
		}
		if record.TransportKind == "" {
			record.TransportKind = existing.TransportKind
		}
		if record.IdentityKey == "" {
			record.IdentityKey = existing.IdentityKey
		}
		if record.IdentityKind == "" {
			record.IdentityKind = existing.IdentityKind
		}
	} else {
		record.Transports = mergeTransports(nil, record)
	}
	now := record.ObservedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	old, existed := s.records[record.ID]
	if !existed || old.FirstSeenAt.IsZero() {
		record.FirstSeenAt = now
	} else {
		record.FirstSeenAt = old.FirstSeenAt
	}
	record.LastSeenAt = now
	record.ObservedAt = now
	if len(record.Capabilities) == 0 {
		record.Capabilities = old.Capabilities
	}
	if len(record.Properties) == 0 {
		record.Properties = old.Properties
	}
	if persist != nil {
		if err := persist(clone(record)); err != nil {
			return Record{}, err
		}
	}
	s.records[record.ID] = clone(record)
	return clone(record), nil
}

func normalizedClaims(record Record) []identity.IdentityClaim {
	claims := make([]identity.IdentityClaim, 0, len(record.Claims)+1)
	for _, claim := range record.Claims {
		if claim.Valid() {
			claims = appendUniqueClaim(claims, claim)
		}
	}
	if len(claims) == 0 {
		kind := strings.TrimSpace(record.IdentityKind)
		if kind == "" {
			switch record.StrategyID {
			case "android-adb":
				kind = string(identity.ADBSerial)
			case "android-tv-remote":
				kind = string(identity.BluetoothMAC)
			case "google-cast":
				kind = string(identity.CastID)
			}
		}
		value := strings.TrimSpace(record.IdentityKey)
		if value == "" && kind == string(identity.ADBSerial) {
			value = strings.TrimSpace(record.Serial)
		}
		if value != "" {
			if claim, err := identity.NewClaim(kind, value, record.StrategyID, "observed"); err == nil {
				claims = append(claims, claim)
			}
		}
	}
	return claims
}

func appendUniqueClaim(claims []identity.IdentityClaim, claim identity.IdentityClaim) []identity.IdentityClaim {
	for _, existing := range claims {
		if existing.Key() == claim.Key() && existing.Evidence == claim.Evidence {
			return claims
		}
	}
	return append(claims, claim)
}

func mergeClaims(left, right []identity.IdentityClaim) []identity.IdentityClaim {
	merged := append([]identity.IdentityClaim(nil), left...)
	for _, claim := range right {
		merged = appendUniqueClaim(merged, claim)
	}
	return merged
}

func sameEndpoint(left, right string) bool {
	return left != "" && right != "" && strings.EqualFold(strings.TrimSpace(left), strings.TrimSpace(right))
}

func mergeTransports(existing []strategy.DeviceTransport, record Record) []strategy.DeviceTransport {
	merged := append([]strategy.DeviceTransport(nil), existing...)
	for _, candidate := range record.Transports {
		mergeTransport(&merged, candidate)
	}
	name := record.Transport
	if name == "" {
		name = record.StrategyID
	}
	role := transportRole(record.StrategyID)
	transport := strategy.DeviceTransport{StrategyID: record.StrategyID, Name: name, Role: role, TransportKind: record.TransportKind, DeviceClass: record.DeviceClass, Endpoint: record.Endpoint, Health: record.Health, HealthReason: record.HealthReason, Capabilities: map[string]strategy.Capability{}, Operations: append([]string(nil), record.Operations...), LiveCapture: append([]string(nil), record.LiveCapture...), Endpoints: []string{record.Endpoint}, Properties: append([]strategy.PropertyDescriptor(nil), record.Properties...), ObservedAt: strategy.TimePtr(record.ObservedAt)}
	for _, capability := range record.Capabilities {
		transport.Capabilities[capability.Name] = capability
	}
	for i := range merged {
		if merged[i].StrategyID == transport.StrategyID && merged[i].Name == transport.Name {
			transport.CastPeerSHA256 = merged[i].CastPeerSHA256
			merged[i] = transport
			return merged
		}
	}
	mergeTransport(&merged, transport)
	sort.Slice(merged, func(i, j int) bool { return merged[i].Name < merged[j].Name })
	return merged
}

func transportRole(strategyID string) string {
	switch strings.ToLower(strings.TrimSpace(strategyID)) {
	case "google-cast":
		return "state-and-property-actuation"
	case "android-tv-remote":
		return "relative-key-actuation"
	default:
		return "transport"
	}
}

func mergeTransport(merged *[]strategy.DeviceTransport, transport strategy.DeviceTransport) {
	if transport.StrategyID == "" && transport.Name == "" {
		return
	}
	if strings.TrimSpace(transport.Role) == "" {
		transport.Role = transportRole(transport.StrategyID)
	}
	for i := range *merged {
		if (*merged)[i].StrategyID == transport.StrategyID && (*merged)[i].Name == transport.Name {
			if transport.CastPeerSHA256 == "" {
				transport.CastPeerSHA256 = (*merged)[i].CastPeerSHA256
			}
			if transport.TransportKind == "" {
				transport.TransportKind = (*merged)[i].TransportKind
			}
			if transport.DeviceClass == "" {
				transport.DeviceClass = (*merged)[i].DeviceClass
			}
			transport.Operations = mergeStrings((*merged)[i].Operations, transport.Operations)
			transport.LiveCapture = mergeStrings((*merged)[i].LiveCapture, transport.LiveCapture)
			transport.Endpoints = mergeStrings((*merged)[i].Endpoints, transport.Endpoints, []string{(*merged)[i].Endpoint, transport.Endpoint})
			(*merged)[i] = transport
			return
		}
	}
	*merged = append(*merged, transport)
}

func mergeStrings(groups ...[]string) []string {
	seen := map[string]bool{}
	out := make([]string, 0)
	for _, group := range groups {
		for _, value := range group {
			value = strings.TrimSpace(value)
			if value == "" || seen[value] {
				continue
			}
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}

func (s *Store) MarkAbsentExcept(now time.Time, present map[string]bool, reason func(Record) string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, record := range s.records {
		if (record.Kind != "physical" && record.Kind != "emulator" && record.Kind != "desktop") || present[id] {
			continue
		}
		record.Status = "unreachable"
		record.Health = "unreachable"
		record.HealthReason = reason(record)
		record.ObservedAt = now
		s.records[id] = clone(record)
	}
}

func (s *Store) MarkAbsent(now time.Time, reason func(Record) string) {
	s.MarkAbsentExcept(now, nil, reason)
}

func (s *Store) Get(id string) (Record, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	record, ok := s.records[id]
	return clone(record), ok
}

// Forget removes an explicitly owner-forgotten device identity. Normal
// disappearance uses MarkAbsent so audit attribution survives reconnects;
// forgetting is the deliberate, irreversible removal of that retained row.
func (s *Store) Forget(id string) bool {
	ok, _ := s.ForgetWithPersistence(id, nil)
	return ok
}

func (s *Store) ForgetWithPersistence(id string, persist func() error) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.records[id]; !ok {
		return false, nil
	}
	if persist != nil {
		if err := persist(); err != nil {
			return false, err
		}
	}
	delete(s.records, id)
	for canonical, snapshot := range s.merges {
		if canonical == id {
			delete(s.merges, canonical)
			continue
		}
		if _, ok := snapshot.Members[id]; ok {
			delete(s.merges, canonical)
		}
	}
	return true, nil
}

// Merge combines two identities only after the caller has supplied a valid
// shared observed claim or an explicit owner assertion. The pre-merge records
// are retained so split can restore both identities without losing transport
// attribution.
func (s *Store) Merge(canonicalID, memberID string, claim identity.IdentityClaim) (Record, error) {
	return s.MergeWithPersistence(canonicalID, memberID, claim, nil)
}

// MergeWithPersistence prepares a merge under the store lock, invokes persist
// before publishing the new in-memory identities, then commits the change to
// the store. A persistence failure therefore leaves both identities readable
// in their original form. The callback must be atomic in its own persistence
// layer.
func (s *Store) MergeWithPersistence(canonicalID, memberID string, claim identity.IdentityClaim, persist func(Record, MergeSnapshot) error) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := identity.ValidateClaim(claim); err != nil {
		return Record{}, err
	}
	canonical, ok := s.records[canonicalID]
	if !ok {
		return Record{}, fmt.Errorf("identity %q not found", canonicalID)
	}
	member, ok := s.records[memberID]
	if !ok {
		return Record{}, fmt.Errorf("identity %q not found", memberID)
	}
	if canonicalID == memberID {
		return Record{}, fmt.Errorf("cannot merge an identity with itself")
	}
	if claim.Evidence != "owner-asserted" && !identity.ClaimsMatch([]identity.IdentityClaim{claim}, canonical.Claims) {
		return Record{}, fmt.Errorf("canonical identity %q does not carry claim %s=%s", canonicalID, claim.Kind, claim.Value)
	}
	if claim.Evidence != "owner-asserted" && !identity.ClaimsMatch([]identity.IdentityClaim{claim}, member.Claims) {
		return Record{}, fmt.Errorf("member identity %q does not carry claim %s=%s", memberID, claim.Kind, claim.Value)
	}
	if _, containsMembers := s.merges[memberID]; containsMembers {
		return Record{}, fmt.Errorf("split %q before merging it into another device", memberID)
	}
	merged := clone(canonical)
	if canonical.BridgeID != "" && member.BridgeID != "" &&
		(canonical.BridgeID != member.BridgeID || canonical.HostNodeID != member.HostNodeID || canonical.BridgeKind != member.BridgeKind) {
		return Record{}, fmt.Errorf("cannot combine different Bridge attachments")
	}
	inheritAttachment(&merged, member)
	if merged.BridgeID != "" && canonical.ADBSerialClaim() != "" && member.ADBSerialClaim() != "" && canonical.ADBSerialClaim() != member.ADBSerialClaim() {
		return Record{}, fmt.Errorf("cannot transfer a Bridge attachment to another Android serial")
	}
	merged.Claims = mergeClaims(canonical.Claims, member.Claims)
	merged.Claims = appendUniqueClaim(merged.Claims, claim)
	merged.Transports = mergeTransports(canonical.Transports, Record{StrategyID: member.StrategyID, Transport: member.Transport, Endpoint: member.Endpoint, Health: member.Health, HealthReason: member.HealthReason, Capabilities: member.Capabilities, Properties: member.Properties, ObservedAt: member.ObservedAt})
	for _, transport := range member.Transports {
		mergeTransport(&merged.Transports, transport)
	}
	if merged.Name == "" {
		merged.Name = member.Name
	}
	if merged.Model == "" {
		merged.Model = member.Model
	}
	merged.IdentityReason = "merged-on-" + string(claim.Kind)
	snapshot := MergeSnapshot{CanonicalBefore: clone(canonical), Members: map[string]Record{memberID: clone(member)}, Claim: claim}
	if current, ok := s.merges[canonicalID]; ok {
		// Every member belongs to the original group, including when a second
		// merge is performed before the next restart.
		snapshot.CanonicalBefore = clone(current.CanonicalBefore)
		for id, record := range current.Members {
			snapshot.Members[id] = clone(record)
		}
	}
	if persist != nil {
		if err := persist(clone(merged), snapshot); err != nil {
			return Record{}, err
		}
	}
	s.records[canonicalID] = clone(merged)
	delete(s.records, memberID)
	if s.merges == nil {
		s.merges = map[string]MergeSnapshot{}
	}
	s.merges[canonicalID] = snapshot
	return clone(merged), nil
}

// Split restores every pre-merge identity for canonicalID. The operation is
// intentionally all-or-nothing from the store's perspective.
func (s *Store) Split(canonicalID string) ([]Record, error) {
	return s.SplitWithPersistence(canonicalID, nil)
}

// SplitWithPersistence only publishes the restored members after their
// snapshots, routes and claims have committed together.
func (s *Store) SplitWithPersistence(canonicalID string, persist func([]Record) error) ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	snapshot, ok := s.merges[canonicalID]
	if !ok {
		return nil, fmt.Errorf("identity %q has no merge history", canonicalID)
	}
	restored := []Record{clone(snapshot.CanonicalBefore)}
	for _, record := range snapshot.Members {
		if _, present := s.records[record.ID]; present {
			return nil, fmt.Errorf("cannot replace rediscovered device %q", record.ID)
		}
		restored = append(restored, clone(record))
	}
	// A pairing may have arrived after these snapshots were taken.
	// Carry it only to the member with the original hardware claim.
	current := s.records[canonicalID]
	if serial := current.ADBSerialClaim(); current.BridgeID != "" && serial != "" {
		for i := range restored {
			if restored[i].ADBSerialClaim() == serial {
				inheritAttachment(&restored[i], current)
			}
		}
	}
	sort.Slice(restored, func(i, j int) bool { return restored[i].ID < restored[j].ID })
	if persist != nil {
		if err := persist(restored); err != nil {
			return nil, err
		}
	}
	for _, record := range restored {
		s.records[record.ID] = clone(record)
	}
	delete(s.merges, canonicalID)
	return restored, nil
}

// RestoreMerge rehydrates durable merge history before inventory resumes.
func (s *Store) RestoreMerge(canonicalID string, snapshot MergeSnapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.merges == nil {
		s.merges = map[string]MergeSnapshot{}
	}
	current, ok := s.merges[canonicalID]
	if !ok {
		current = MergeSnapshot{CanonicalBefore: clone(snapshot.CanonicalBefore), Members: map[string]Record{}, Claim: snapshot.Claim}
	}
	for id, record := range snapshot.Members {
		current.Members[id] = clone(record)
	}
	s.merges[canonicalID] = current
}

func (s *Store) MergeSnapshot(canonicalID string) (MergeSnapshot, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	snapshot, ok := s.merges[canonicalID]
	if !ok {
		return MergeSnapshot{}, false
	}
	copySnapshot := MergeSnapshot{CanonicalBefore: clone(snapshot.CanonicalBefore), Members: map[string]Record{}, Claim: snapshot.Claim}
	for id, record := range snapshot.Members {
		copySnapshot.Members[id] = clone(record)
	}
	return copySnapshot, true
}

func (s *Store) List() []Record {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Record, 0, len(s.records))
	for _, record := range s.records {
		out = append(out, clone(record))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func clone(record Record) Record {
	capabilities := make([]strategy.Capability, len(record.Capabilities))
	copy(capabilities, record.Capabilities)
	record.Capabilities = capabilities
	record.Properties = append([]strategy.PropertyDescriptor(nil), record.Properties...)
	record.LiveCapture = append([]string(nil), record.LiveCapture...)
	record.Claims = append([]identity.IdentityClaim(nil), record.Claims...)
	record.Transports = append([]strategy.DeviceTransport(nil), record.Transports...)
	for i := range record.Transports {
		record.Transports[i].Capabilities = cloneCapabilities(record.Transports[i].Capabilities)
		record.Transports[i].LiveCapture = append([]string(nil), record.Transports[i].LiveCapture...)
		record.Transports[i].Properties = append([]strategy.PropertyDescriptor(nil), record.Transports[i].Properties...)
	}
	return record
}

func cloneCapabilities(input map[string]strategy.Capability) map[string]strategy.Capability {
	if input == nil {
		return nil
	}
	out := make(map[string]strategy.Capability, len(input))
	for key, value := range input {
		out[key] = value
	}
	return out
}
