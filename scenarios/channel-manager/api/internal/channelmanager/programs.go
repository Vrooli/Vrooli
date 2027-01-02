package channelmanager

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// EnvironmentProbe is intentionally credential-free. The environment provider
// receives only the opaque environment reference and returns an observed
// region; provisioning and proxy credentials remain outside Channel Manager.
type EnvironmentProbe interface {
	Probe(context.Context, string) (observedRegion string, err error)
}

type EnvironmentLiveness struct {
	IdentityID     string    `json:"identity_id"`
	ExpectedRegion string    `json:"expected_region"`
	ObservedRegion string    `json:"observed_region"`
	Status         string    `json:"status"`
	Reason         string    `json:"reason"`
	CheckedAt      time.Time `json:"checked_at"`
}

type Observation struct {
	Metric string
	Value  float64
	At     time.Time
}

// ProgramOutcome is append-only evidence for one warming-program decision.
// Descriptor revisions never overwrite the gate results that justified a
// graduation or quarantine.
type ProgramOutcome struct {
	IdentityID string                `json:"identity_id"`
	ProgramID  string                `json:"program_id"`
	Outcome    string                `json:"outcome"`
	At         time.Time             `json:"at"`
	Gates      map[string]GateResult `json:"gates"`
}
type Flag struct {
	Metric          string
	Value, Baseline float64
	RaisedAt        time.Time
}
type GateResult struct {
	GateID     string    `json:"gate_id"`
	Outcome    string    `json:"outcome"`
	Repeats    int       `json:"repeats"`
	MeasuredAt time.Time `json:"measured_at"`
}

func (s *Service) StartProgram(identityID, programID string) error {
	i := s.Identities[identityID]
	p, ok := s.Programs[programID]
	if i == nil || !ok || i.PlatformID != p.PlatformID {
		return errors.New("identity and warming program are incompatible")
	}
	if err := i.checkActionAccess(); err != nil {
		return err
	}
	for _, pre := range p.Preconditions {
		if !i.Attestations[pre] {
			return ErrPreconditions
		}
	}
	i.Status = "warming"
	s.RunningPrograms[identityID] = programID
	s.ProgramStartedAt[identityID] = s.clock.Now().UTC()
	s.appendActivity(ActivityEvent{EventType: "program.started", OccurredAt: s.ProgramStartedAt[identityID], IdentityID: identityID, ActorType: "operator", CorrelationID: programID})
	return nil
}

// EvaluateGate is idempotent after a gate resolves. It refuses premature
// measurements, bounds inconclusive repeats, and turns a failed gate into a
// terminal quarantine that cancels all pending work.
func (s *Service) EvaluateGate(identityID, gateID string, now time.Time) (GateResult, error) {
	i := s.Identities[identityID]
	if i == nil {
		return GateResult{}, errors.New("identity not found")
	}
	program := s.runningProgram(identityID)
	if program == nil {
		return GateResult{}, errors.New("identity has no running program")
	}
	var gate *Gate
	for idx := range program.Gates {
		if program.Gates[idx].ID == gateID {
			gate = &program.Gates[idx]
			break
		}
	}
	if gate == nil {
		return GateResult{}, errors.New("gate not found")
	}
	if s.GateResults[identityID] != nil {
		if prior, ok := s.GateResults[identityID][gateID]; ok && prior.Outcome != "inconclusive" {
			return prior, nil
		}
	}
	if now.Before(s.ProgramStartedAt[identityID].Add(time.Duration(gate.WaitMinutes) * time.Minute)) {
		return GateResult{GateID: gateID, Outcome: "waiting"}, nil
	}
	result := GateResult{GateID: gateID, Outcome: "inconclusive", MeasuredAt: now}
	if prior, ok := s.GateResults[identityID][gateID]; ok {
		result.Repeats = prior.Repeats + 1
	} else {
		result.Repeats = 1
	}
	for n := len(s.Observations[identityID]) - 1; n >= 0; n-- {
		o := s.Observations[identityID][n]
		if o.Metric == gate.Metric {
			if o.Value >= gate.Minimum {
				result.Outcome = "pass"
			}
			break
		}
	}
	if s.GateResults[identityID] == nil {
		s.GateResults[identityID] = map[string]GateResult{}
	}
	// Record the deciding measurement before quarantine snapshots the program
	// outcome, so the append-only evidence contains the terminal gate result.
	s.GateResults[identityID][gateID] = result
	if result.Outcome == "inconclusive" && result.Repeats >= gate.MaxRepeats {
		result.Outcome = "fail"
		s.GateResults[identityID][gateID] = result
		_ = s.Quarantine(identityID)
	}
	s.GateResults[identityID][gateID] = result
	return result, nil
}

// Graduate grants lanes only when every declared criterion is explicitly
// satisfied. Time elapsed is never an input to this decision.
func (s *Service) Graduate(identityID string, criteria map[string]bool, lanes []string) error {
	i := s.Identities[identityID]
	if i == nil {
		return errors.New("identity not found")
	}
	if i.Status != "warming" {
		return errors.New("only warming identities may graduate")
	}
	p := s.runningProgram(identityID)
	if p == nil {
		return errors.New("identity has no running program")
	}
	for _, criterion := range p.GraduationCriteria {
		if !criteria[criterion] {
			return fmt.Errorf("graduation criterion %q is not satisfied", criterion)
		}
	}
	i.Status = "active"
	i.LaneGrants = append([]string(nil), lanes...)
	s.appendProgramOutcome(identityID, "graduated", s.clock.Now().UTC())
	return nil
}

func (s *Service) RecordObservation(identityID, metric string, value float64, at time.Time, min int, decay float64) (*Flag, error) {
	if s.Identities[identityID] == nil {
		return nil, errors.New("identity not found")
	}
	items := append(s.Observations[identityID], Observation{metric, value, at})
	s.Observations[identityID] = items
	s.appendActivity(ActivityEvent{EventType: "observation.recorded", OccurredAt: at, IdentityID: identityID, ActorType: "operator", Details: map[string]string{"metric": metric}})
	var total float64
	var n int
	for _, o := range items {
		if o.Metric == metric {
			total += o.Value
			n++
		}
	}
	if n < min {
		return nil, nil
	}
	baseline := total / float64(n)
	if value < baseline*decay {
		f := Flag{metric, value, baseline, at}
		s.Flags[identityID] = append(s.Flags[identityID], f)
		s.Identities[identityID].Status = "paused"
		return &f, nil
	}
	return nil, nil
}

// CheckEnvironment records liveness even when the provider cannot answer.
// A configured identity is paused on mismatch or unknown so no queued action
// can proceed while its region invariant is unproven.
func (s *Service) CheckEnvironment(ctx context.Context, identityID string, probe EnvironmentProbe, at time.Time) (EnvironmentLiveness, error) {
	identity := s.Identities[identityID]
	if identity == nil {
		return EnvironmentLiveness{}, errors.New("identity not found")
	}
	record := EnvironmentLiveness{IdentityID: identityID, ExpectedRegion: identity.ExpectedRegion, CheckedAt: at}
	if identity.ExpectedRegion == "" {
		record.Status, record.Reason = "not_configured", "identity has no expected region"
		s.EnvironmentChecks[identityID] = record
		return record, nil
	}
	if probe == nil {
		record.Status, record.Reason = "unknown", "environment probe is unavailable"
	} else {
		observed, err := probe.Probe(ctx, identity.EnvironmentRef)
		record.ObservedRegion = observed
		if err != nil {
			record.Status, record.Reason = "unknown", err.Error()
		} else if observed != identity.ExpectedRegion {
			record.Status, record.Reason = "mismatch", "observed region differs from identity expectation"
		} else {
			record.Status = "healthy"
		}
	}
	if record.Status == "unknown" || record.Status == "mismatch" {
		identity.Status = "paused"
	}
	s.EnvironmentChecks[identityID] = record
	s.appendActivity(ActivityEvent{EventType: "environment.checked", OccurredAt: at, IdentityID: identityID, ActorType: "system", Details: map[string]string{"status": record.Status}})
	return record, nil
}

func (s *Service) Quarantine(identityID string) error {
	i := s.Identities[identityID]
	if i == nil {
		return errors.New("identity not found")
	}
	i.Status = "quarantined"
	for _, a := range s.Actions {
		if a.IdentityID == identityID && (a.Status == Scheduled || a.Status == Due) {
			if r := s.byAction(a.ID); r != nil && (r.Package != nil || r.ProviderState != "" || r.Attempt != nil) {
				// Existing reservations stay fenced until explicitly cancelled.
				// Quarantine cannot recall a provider-held or unknown operation.
				continue
			}
			_ = s.transitionAction(a, ActionCancel)
		}
	}
	now := s.clock.Now().UTC()
	s.appendProgramOutcome(identityID, "quarantined", now)
	s.appendActivity(ActivityEvent{EventType: "identity.quarantined", OccurredAt: now, IdentityID: identityID, ActorType: "system"})
	return nil
}

func (s *Service) appendProgramOutcome(identityID, outcome string, at time.Time) {
	programID := s.RunningPrograms[identityID]
	if programID == "" {
		return
	}
	gates := make(map[string]GateResult, len(s.GateResults[identityID]))
	for id, result := range s.GateResults[identityID] {
		gates[id] = result
	}
	s.ProgramOutcomes = append(s.ProgramOutcomes, ProgramOutcome{IdentityID: identityID, ProgramID: programID, Outcome: outcome, At: at, Gates: gates})
}
