package channelmanager

import (
	"crypto/rand"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
)

type IdentityBinding struct {
	Revision     string    `json:"revision"`
	Destination  string    `json:"destination"`
	ProfileID    string    `json:"profile_id,omitempty"`
	ProofRef     string    `json:"proof_ref,omitempty"`
	Actor        string    `json:"actor,omitempty"`
	CheckedAt    time.Time `json:"checked_at"`
	ExpiresAt    time.Time `json:"expires_at"`
	Disconnected bool      `json:"disconnected"`
	Zone         string    `json:"zone"`
	GapMinutes   int       `json:"gap_minutes"`
}

type CapabilityQuery struct{ IdentityID, Lane, Destination, Action, Format, Route string }
type Capability struct {
	Eligibility, Reason, Repair, PlatformID, Revision, Destination, Route string
	CheckedAt, ExpiresAt                                                  time.Time
}

var safeReference = regexp.MustCompile(`^[a-zA-Z0-9@][a-zA-Z0-9._:/@-]{0,255}$`)
var authorityReference = regexp.MustCompile(`^authority://[a-zA-Z0-9][a-zA-Z0-9._/-]{0,255}$`)

func (i *Identity) revision() string {
	if i.Binding == nil {
		return ""
	}
	return i.Binding.Revision
}

func (i *Identity) canAttest(b IdentityBinding) error {
	if err := i.checkActionAccess(); err != nil {
		return err
	}
	if !slices.Contains([]string{"draft", "active"}, i.Status) || i.Purpose == "persona-actor" || i.PersonaRef != "" || strings.TrimSpace(i.Handle) == "" {
		return errors.New("select a real owned account with a public handle")
	}
	if i.Binding != nil && (i.Binding.Destination != b.Destination || i.Binding.ProfileID != b.ProfileID) {
		return errors.New("a different destination or profile needs a new identity")
	}
	return nil
}

func (b *IdentityBinding) validate(lanes []string, now time.Time) error {
	if len(lanes) == 0 || !safeReference.MatchString(b.ProofRef) || !safeReference.MatchString(b.Destination) || !b.ExpiresAt.After(now) {
		return errors.New("supply a destination, lane, proof reference and future expiry")
	}
	for _, lane := range lanes {
		if !safeReference.MatchString(lane) {
			return errors.New("invalid lane")
		}
	}
	if b.Zone == "" {
		b.Zone = "UTC"
	}
	if _, err := time.LoadLocation(b.Zone); err != nil || b.Zone == "Local" {
		return errors.New("choose an IANA time zone")
	}
	return nil
}

func (s *Service) bindPublisher(i *Identity, lanes []string, b *IdentityBinding) error {
	if err := i.canAttest(*b); err != nil {
		return err
	}
	if err := b.validate(lanes, s.clock.Now()); err != nil {
		return err
	}
	for _, other := range s.Identities {
		if other.ID == i.ID || other.Binding == nil {
			continue
		}
		if other.matchesPublisher(i, *b) {
			return errors.New("this publisher or profile is already bound")
		}
	}
	i.LaneGrants = slices.Clone(lanes)
	i.Status, i.Lifecycle = "active", "active"
	return nil
}

func (i *Identity) matchesPublisher(other *Identity, b IdentityBinding) bool {
	if b.ProfileID != "" && b.ProfileID == i.Binding.ProfileID {
		return true
	}
	return i.PlatformID == other.PlatformID && (i.Binding.Destination == b.Destination ||
		strings.EqualFold(strings.TrimPrefix(i.Handle, "@"), strings.TrimPrefix(other.Handle, "@")))
}

func (s *Service) BindManual(id, expected string, lanes []string, binding IdentityBinding) error {
	i := s.Identities[id]
	if i == nil {
		return errors.New("identity not found")
	}
	if i.revision() != expected {
		return ErrLedgerConflict
	}
	if binding.Actor == "" {
		return errors.New("record the attesting operator")
	}
	if binding.Disconnected {
		if i.Binding == nil {
			return errors.New("no binding to disconnect")
		}
		binding.Destination, binding.ProfileID = i.Binding.Destination, i.Binding.ProfileID
		binding.Zone, binding.GapMinutes = i.Binding.Zone, i.Binding.GapMinutes
		binding.ExpiresAt = s.clock.Now()
		i.LaneGrants = nil
	} else if err := s.bindPublisher(i, lanes, &binding); err != nil {
		return err
	}
	binding.Revision = "binding-" + rand.Text()
	binding.CheckedAt = s.clock.Now().UTC()
	i.Binding = &binding
	event := "identity.manual_attestation"
	if binding.Disconnected {
		event = "identity.disconnected"
	}
	s.appendActivity(ActivityEvent{EventType: event, OccurredAt: binding.CheckedAt, IdentityID: i.ID, ActorType: "operator", CorrelationID: binding.Revision})
	return nil
}

func (c Capability) deny(reason, repair string) Capability {
	c.Eligibility, c.Reason, c.Repair = "not_eligible", reason, repair
	return c
}

func (q *CapabilityQuery) defaults(p Platform) {
	if q.Action == "" {
		q.Action = "publish"
	}
	if q.Route == "" {
		q.Route = "manual"
	}
	if q.Format == "" && len(p.PostTypes) == 1 {
		q.Format = p.PostTypes[0].FormatKind
	}
}

func (q CapabilityQuery) checkDescriptor(c Capability, p Platform) Capability {
	if q.Action != "publish" || !slices.Contains(p.ActionKinds, q.Action) {
		return c.deny("action_unavailable", "Check this action with the platform owner.")
	}
	if !slices.Contains([]string{"manual", "provider"}, q.Route) || !slices.Contains([]string{"linkedin", "x", "site", "youtube"}, p.ID) {
		return c.deny("route_unavailable", "Use a supported manual destination.")
	}
	if !slices.ContainsFunc(p.PostTypes, func(t PostType) bool { return t.FormatKind == q.Format }) {
		return c.deny("format_unavailable", "Choose a format listed for this account.")
	}
	return c
}

func (s *Service) checkBinding(c Capability, q CapabilityQuery, i *Identity) Capability {
	b := i.Binding
	switch {
	case i.checkActionAccess() != nil:
		return c.deny("account_suspended", "Review the account status.")
	case b == nil:
		return c.deny("attestation_missing", "Bind the account to the intended publisher.")
	case b.Disconnected:
		return c.deny("disconnected", "Reconnect the same publisher with fresh evidence.")
	case q.Destination != "" && q.Destination != b.Destination:
		return c.deny("publisher_mismatch", "Select the original publisher.")
	case !b.ExpiresAt.After(c.CheckedAt):
		return c.deny("attestation_expired", "Renew the ownership check.")
	case s.Eligibility(i.ID, q.Lane) != "eligible":
		return c.deny("lane_denied", "Check the lane with the account owner.")
	}
	c.Reason, c.Eligibility = "manual_attestation", "eligible"
	return c
}

// Capability describes one operation only. There is no implied access to a
// platform account, a browser session, an inbox or scheduled provider posts.
func (s *Service) Capability(q CapabilityQuery) Capability {
	i := s.Identities[q.IdentityID]
	result := Capability{CheckedAt: s.clock.Now().UTC(), Route: q.Route}
	if i == nil {
		result.Eligibility, result.Reason, result.Repair = "unknown", "identity_missing", "Select a managed account."
		return result
	}
	result.PlatformID = i.PlatformID
	if b := i.Binding; b != nil {
		result.Revision, result.Destination, result.ExpiresAt = b.Revision, b.Destination, b.ExpiresAt
	}
	p, ok := s.Platforms[i.PlatformID]
	if !ok {
		return result.deny("descriptor_missing", "Keep this account in local planning.")
	}
	q.defaults(p)
	result.Route = q.Route
	result = q.checkDescriptor(result, p)
	if result.Reason != "" {
		return result
	}
	result = s.checkBinding(result, q, i)
	if result.Eligibility != "eligible" || q.Route == "manual" {
		return result
	}
	q.Destination = result.Destination
	if s.Provider == nil || !s.Provider.Qualified(q, *i.Binding) {
		return result.deny("provider_unavailable", "Verify the provider grant, target and readback.")
	}
	result.Reason = "provider_qualified"
	return result
}

func (i Identity) suppliesGrants() bool {
	return !slices.Contains([]string{"", "draft"}, i.Status) || i.Binding != nil || i.LaneGrants != nil || i.Attestations != nil ||
		i.D009AcceptanceRef != "" || !slices.Contains([]string{"", "manual"}, i.AutomationMode)
}

// Identity inputs are untrusted metadata. In particular neither the CLI nor
// a generic JSON import can authorize a lane or manufacture a provider role.
func ValidateIdentityInput(i Identity, create bool) error {
	if i.suppliesGrants() || create && !slices.Contains([]string{"", "draft"}, i.Lifecycle) {
		return errors.New("create a draft and use the owner activation operation to grant access")
	}
	if i.CredentialRef != "" && (!create || !authorityReference.MatchString(i.CredentialRef) || strings.Contains(i.CredentialRef, "..")) {
		return ErrCredentialValue
	}
	return nil
}
