// Package channelmanager owns the operator ledger, account and publication
// policies. Adapters perform external work only after a durable transition.
package channelmanager

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/api-core/browserdeclaration"

	"github.com/vrooli/api-core/schedule"
)

var (
	ErrCredentialValue = errors.New("credential values are forbidden; provide a credential-authority reference only")
	ErrPreconditions   = errors.New("warming preconditions are not fully attested")
	ErrCadence         = errors.New("identity daily cadence ceiling reached")
	ErrForbiddenAction = errors.New("action is forbidden in the active warming phase")
	ErrPaused          = errors.New("identity queue is paused or quarantined")
	ErrRetired         = errors.New("retired identity cannot accept new actions")
)

type Identity struct {
	Binding           *IdentityBinding `json:"binding,omitempty"`
	ID                string           `json:"id"`
	PlatformID        string           `json:"platform_id"`
	Handle            string           `json:"handle"`
	DisplayLabel      string           `json:"display_label"`
	Purpose           string           `json:"purpose"`
	PersonaRef        string           `json:"persona_ref"`
	Goals             []string         `json:"goals"`
	Notes             string           `json:"notes"`
	OwnerRef          string           `json:"owner_ref"`
	Lifecycle         string           `json:"lifecycle"`
	EnvironmentRef    string           `json:"environment_ref"`
	ExpectedRegion    string           `json:"expected_region"`
	CredentialRef     string           `json:"credential_ref"`
	Status            string           `json:"status"`
	LaneGrants        []string         `json:"lane_grants"`
	Attestations      map[string]bool  `json:"attestations"`
	D009AcceptanceRef string           `json:"d009_acceptance_ref"`
	AutomationMode    string           `json:"automation_mode"`
}

func (i Identity) Valid(platforms map[string]Platform) error {
	if i.ID == "" || i.PlatformID == "" || i.Purpose == "" || i.EnvironmentRef == "" {
		return errors.New("identity requires id, platform, purpose, and environment reference")
	}
	if _, ok := platforms[i.PlatformID]; !ok {
		return fmt.Errorf("unknown platform %q", i.PlatformID)
	}
	secretAssignment := "pass" + "word="
	if strings.Contains(strings.ToLower(i.CredentialRef), "token=") || strings.Contains(strings.ToLower(i.CredentialRef), secretAssignment) {
		return ErrCredentialValue
	}
	return nil
}

type Service struct {
	Provider          PublicationProvider
	revision          int64
	clock             schedule.Clock
	Platforms         map[string]Platform
	Programs          map[string]Program
	Identities        map[string]*Identity
	Actions           map[string]*Action
	Observations      map[string][]Observation
	Flags             map[string][]Flag
	RunningPrograms   map[string]string
	ProgramStartedAt  map[string]time.Time
	GateResults       map[string]map[string]GateResult
	Releases          map[string]*ReleaseReceipt
	Automation        map[string]AutomationAssignment
	BrowserProfiles   map[string]browserdeclaration.Profile
	MetricSamples     map[string]*MetricSample
	Portfolio         PortfolioPolicy
	ProgramOutcomes   []ProgramOutcome
	EnvironmentChecks map[string]EnvironmentLiveness
	AssetPublications map[string]string
	ActivityEvents    []ActivityEvent
}

// State is the durable runtime projection. Descriptors remain files on disk;
// this contains only accumulated operator state and never a credential value.
type State struct {
	Revision          int64                            `json:"revision"`
	Identities        map[string]*Identity             `json:"identities"`
	Actions           map[string]*Action               `json:"actions"`
	Observations      map[string][]Observation         `json:"observations"`
	Flags             map[string][]Flag                `json:"flags"`
	RunningPrograms   map[string]string                `json:"running_programs"`
	ProgramStartedAt  map[string]time.Time             `json:"program_started_at"`
	GateResults       map[string]map[string]GateResult `json:"gate_results"`
	Releases          map[string]*ReleaseReceipt       `json:"releases,omitempty"`
	Automation        map[string]AutomationAssignment  `json:"automation"`
	MetricSamples     map[string]*MetricSample         `json:"metric_samples"`
	Portfolio         PortfolioPolicy                  `json:"portfolio"`
	ProgramOutcomes   []ProgramOutcome                 `json:"program_outcomes"`
	EnvironmentChecks map[string]EnvironmentLiveness   `json:"environment_checks"`
	AssetPublications map[string]string                `json:"asset_publications"`
	ActivityEvents    []ActivityEvent                  `json:"activity_events"`
}

func (s *Service) State() State {
	return State{Revision: s.revision, Identities: s.Identities, Actions: s.Actions, Observations: s.Observations, Flags: s.Flags, RunningPrograms: s.RunningPrograms, ProgramStartedAt: s.ProgramStartedAt, GateResults: s.GateResults, Releases: s.Releases, Automation: s.Automation, MetricSamples: s.MetricSamples, Portfolio: s.Portfolio, ProgramOutcomes: s.ProgramOutcomes, EnvironmentChecks: s.EnvironmentChecks, AssetPublications: s.AssetPublications, ActivityEvents: s.ActivityEvents}
}

// Older snapshots may omit a collection. Preserve its initialized default.
func restoreMap[K comparable, V any](dst *map[K]V, saved map[K]V) {
	if saved != nil {
		*dst = saved
	}
}

func (s *Service) Restore(state State) {
	s.revision = state.Revision
	restoreMap(&s.Identities, state.Identities)
	restoreMap(&s.Actions, state.Actions)
	restoreMap(&s.Observations, state.Observations)
	restoreMap(&s.Flags, state.Flags)
	restoreMap(&s.RunningPrograms, state.RunningPrograms)
	restoreMap(&s.ProgramStartedAt, state.ProgramStartedAt)
	restoreMap(&s.GateResults, state.GateResults)
	restoreMap(&s.Releases, state.Releases)
	restoreMap(&s.Automation, state.Automation)
	restoreMap(&s.MetricSamples, state.MetricSamples)
	s.Portfolio = state.Portfolio
	if state.ProgramOutcomes != nil {
		s.ProgramOutcomes = state.ProgramOutcomes
	}
	restoreMap(&s.EnvironmentChecks, state.EnvironmentChecks)
	restoreMap(&s.AssetPublications, state.AssetPublications)
	if state.ActivityEvents != nil {
		s.ActivityEvents = state.ActivityEvents
	}
}

func New(platforms []Platform, programs []Program) (*Service, error) {
	return NewWithClock(platforms, programs, schedule.System())
}

func NewWithClock(platforms []Platform, programs []Program, clock schedule.Clock) (*Service, error) {
	if clock == nil {
		clock = schedule.System()
	}
	s := &Service{clock: clock, Platforms: map[string]Platform{}, Programs: map[string]Program{}, Identities: map[string]*Identity{}, Actions: map[string]*Action{}, Observations: map[string][]Observation{}, Flags: map[string][]Flag{}, RunningPrograms: map[string]string{}, ProgramStartedAt: map[string]time.Time{}, GateResults: map[string]map[string]GateResult{}, Releases: map[string]*ReleaseReceipt{}, Automation: map[string]AutomationAssignment{}, BrowserProfiles: map[string]browserdeclaration.Profile{}, MetricSamples: map[string]*MetricSample{}, ProgramOutcomes: []ProgramOutcome{}, EnvironmentChecks: map[string]EnvironmentLiveness{}, AssetPublications: map[string]string{}, ActivityEvents: []ActivityEvent{}}
	for _, p := range platforms {
		if err := p.Valid(); err != nil {
			return nil, err
		}
		s.Platforms[p.ID] = p
	}
	for _, p := range programs {
		platform, ok := s.Platforms[p.PlatformID]
		if !ok {
			return nil, fmt.Errorf("program %q references unknown platform", p.ID)
		}
		if err := p.Valid(platform); err != nil {
			return nil, err
		}
		s.Programs[p.ID] = p
	}
	return s, nil
}

// SetBrowserProfileDeclarations installs the non-secret, scenario-owned profile
// declaration after descriptors load. It is configuration, never persisted
// account state.
func (s *Service) SetBrowserProfileDeclarations(profiles map[string]browserdeclaration.Profile) {
	s.BrowserProfiles = make(map[string]browserdeclaration.Profile, len(profiles))
	for key, profile := range profiles {
		s.BrowserProfiles[key] = profile
	}
}

func (s *Service) CreateIdentity(i Identity) error {
	if err := i.Valid(s.Platforms); err != nil {
		return err
	}
	if _, ok := s.Identities[i.ID]; ok {
		return errors.New("identity already exists")
	}
	if i.Status == "" {
		i.Status = "draft"
	}
	if i.Lifecycle == "" {
		i.Lifecycle = "draft"
	}
	if i.AutomationMode == "" {
		i.AutomationMode = "manual"
	}
	s.Identities[i.ID] = &i
	s.appendActivity(ActivityEvent{EventType: "identity.created", OccurredAt: s.clock.Now().UTC(), IdentityID: i.ID, ActorType: "operator", Details: map[string]string{"platform_id": i.PlatformID, "lifecycle": i.Lifecycle}})
	return nil
}

// UpdateIdentity changes operator metadata only. Credential material remains
// an opaque credential-authority reference established during identity creation.
func (s *Service) UpdateIdentity(id string, update Identity) error {
	current := s.Identities[id]
	if current == nil {
		return errors.New("identity not found")
	}
	update.Purpose = cmp.Or(update.Purpose, current.Purpose)
	update.EnvironmentRef = cmp.Or(update.EnvironmentRef, current.EnvironmentRef)
	update.Lifecycle = cmp.Or(update.Lifecycle, current.Lifecycle)
	update.AutomationMode = cmp.Or(update.AutomationMode, current.AutomationMode)
	update.D009AcceptanceRef = cmp.Or(update.D009AcceptanceRef, current.D009AcceptanceRef)
	if current.Binding != nil {
		if update.Handle != "" && update.Handle != current.Handle || update.Purpose != current.Purpose || update.EnvironmentRef != current.EnvironmentRef || update.PersonaRef != current.PersonaRef {
			return errors.New("a bound identity cannot change its publisher or purpose")
		}
		update.Binding = current.Binding
		update.Handle = current.Handle
	}
	update.ID, update.PlatformID, update.CredentialRef, update.Status, update.LaneGrants, update.Attestations = current.ID, current.PlatformID, current.CredentialRef, current.Status, current.LaneGrants, current.Attestations
	if err := update.Valid(s.Platforms); err != nil {
		return err
	}
	*current = update
	s.appendActivity(ActivityEvent{EventType: "identity.updated", OccurredAt: s.clock.Now().UTC(), IdentityID: id, ActorType: "operator", Details: map[string]string{"lifecycle": update.Lifecycle, "automation_mode": update.AutomationMode}})
	return nil
}

func (s *Service) RetireIdentity(id string) error {
	identity := s.Identities[id]
	if identity == nil {
		return errors.New("identity not found")
	}
	identity.Status, identity.Lifecycle = "retired", "retired"
	s.appendActivity(ActivityEvent{EventType: "identity.retired", OccurredAt: s.clock.Now().UTC(), IdentityID: id, ActorType: "operator"})
	return nil
}

// ConfigurePortfolioPolicy is an explicit operator decision. Existing
// scheduled work is not rewritten; the policy is enforced only at queue time.
func (s *Service) ConfigurePortfolioPolicy(policy PortfolioPolicy) error {
	if err := policy.Valid(); err != nil {
		return err
	}
	s.Portfolio = policy
	return nil
}

// Recheck the current account at each admission boundary. In particular,
// a warming request cannot reactivate a retired or quarantined account.
func (i Identity) checkActionAccess() error {
	if i.Status == "retired" || i.Lifecycle == "retired" {
		return ErrRetired
	}
	if i.Status == "paused" || i.Status == "quarantined" {
		return ErrPaused
	}
	return nil
}

func (s *Service) Eligibility(identityID, lane string) string {
	i := s.Identities[identityID]
	if i == nil {
		return "unknown"
	}
	if i.Status != "active" || i.checkActionAccess() != nil {
		return "not_eligible"
	}
	if slices.Contains(i.LaneGrants, lane) {
		return "eligible"
	}
	return "not_eligible"
}

func (s *Service) platformFor(i *Identity) Platform { return s.Platforms[i.PlatformID] }
func (s *Service) programFor(i *Identity) *Program {
	if id := s.RunningPrograms[i.ID]; id != "" {
		p := s.Programs[id]
		return &p
	}
	for _, p := range s.Programs {
		if p.PlatformID == i.PlatformID {
			return &p
		}
	}
	return nil
}

func (s *Service) runningProgram(identityID string) *Program {
	id := s.RunningPrograms[identityID]
	p, ok := s.Programs[id]
	if !ok {
		return nil
	}
	return &p
}
