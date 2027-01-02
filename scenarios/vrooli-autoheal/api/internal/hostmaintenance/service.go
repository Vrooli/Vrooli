package hostmaintenance

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/vrooli/api-core/operatordecision"
	"github.com/vrooli/vrooli/internal/hostsession"
	"github.com/vrooli/vrooli/internal/setpoint"
)

// Service observes the slab, raises at most one operator decision per episode,
// and records the operator's answer. It never executes a reboot and never calls
// the privilege broker.
type Service struct {
	store     Store
	publisher Publisher
	now       func() time.Time
	bootID    func() string
	bars      func() (Bars, error)
	// blastRadius optionally reports what would be interrupted by a reboot. It
	// is a function so production can leave it nil rather than invent a count.
	blastRadius func(context.Context) (string, bool)
	// contextURL optionally deep-links the operator to a review surface. Empty
	// is honest: the explainer page already carries the whole decision.
	contextURL func(context.Context, Verdict) string
	sustain    *setpoint.Sustainer
	// rebooter and executionPolicy are the execution half. Both must be set for
	// a grant to become a reboot; an unset rebooter is a build that only observes.
	rebooter        Rebooter
	executionPolicy ExecutionPolicy
	rebootWindow    func(time.Time) time.Duration
}

// NewService builds the service over the scenario's durable store. A nil
// publisher keeps asks durable but unnotified, exactly like operatordecision.
func NewService(store Store) *Service {
	return &Service{
		store:        store,
		now:          func() time.Time { return time.Now().UTC() },
		bootID:       hostsession.CurrentBootID,
		bars:         ResolveBars,
		sustain:      setpoint.NewSustainer(setpoint.NewMemoryState()),
		rebootWindow: DefaultRebootWindow,
	}
}

// SetPublisher wires the events publisher raised decisions are published to.
func (s *Service) SetPublisher(publisher Publisher) {
	if s != nil {
		s.publisher = publisher
	}
}

// SetClock replaces the wall clock; tests use it to move through horizons.
func (s *Service) SetClock(now func() time.Time) {
	if s != nil && now != nil {
		s.now = now
	}
}

// SetBootID replaces the boot-id reader; tests use it to simulate a reboot.
func (s *Service) SetBootID(bootID func() string) {
	if s != nil && bootID != nil {
		s.bootID = bootID
	}
}

// SetBarsResolver replaces the per-run setpoint read; tests pin deterministic
// bars.
func (s *Service) SetBarsResolver(resolve func() (Bars, error)) {
	if s != nil && resolve != nil {
		s.bars = resolve
	}
}

// SetBlastRadius supplies the reboot's blast radius when it can be computed
// cheaply. A nil function omits it from the facts rather than fabricating one.
func (s *Service) SetBlastRadius(report func(context.Context) (string, bool)) {
	if s != nil {
		s.blastRadius = report
	}
}

// SetContextURL supplies an optional review link for the decision.
func (s *Service) SetContextURL(resolve func(context.Context, Verdict) string) {
	if s != nil {
		s.contextURL = resolve
	}
}

func (s *Service) raiser() operatordecision.Raiser {
	return operatordecision.Raiser{
		Source:    DecisionSource,
		Kind:      DecisionKind,
		Store:     pendingStore{store: s.store},
		Publisher: s.publisher,
		Clock:     clockFunc(s.now),
		Window:    AskWindow,
	}
}

// clockFunc adapts the service's clock seam to schedule.NowSource, which is
// what operatordecision.Raiser accepts.
type clockFunc func() time.Time

func (f clockFunc) Now() time.Time { return f() }

// pendingStore adapts the scenario store to operatordecision.PendingStore
// without making the substrate know about maintenance episodes.
type pendingStore struct{ store Store }

func (p pendingStore) Get(ctx context.Context, id string) (*operatordecision.PendingAsk, error) {
	return p.store.GetMaintenanceAsk(ctx, id)
}

func (p pendingStore) Put(ctx context.Context, ask *operatordecision.PendingAsk) error {
	return p.store.PutMaintenanceAsk(ctx, ask)
}

func (p pendingStore) CountOutstandingForSubject(ctx context.Context, subject string, now time.Time) (int, error) {
	return p.store.CountOutstandingMaintenanceAsks(ctx, subject, now)
}

// Observe evaluates one reading and reconciles the operator ask with it. It
// returns the verdict the check reports; a raise/withdraw failure is returned
// so the caller can surface it, while a suppression or live grant is part of the
// verdict rather than an error.
func (s *Service) Observe(ctx context.Context, in Input) (Verdict, error) {
	if s == nil || s.store == nil {
		return Verdict{}, ErrUnavailable
	}
	now := s.now()
	if in.ObservedAt.IsZero() {
		in.ObservedAt = now
	}
	if in.BootID == "" {
		in.BootID = s.bootID()
	}
	bars, err := s.bars()
	if err != nil {
		return Verdict{}, err
	}

	// An unsupported platform has no number to baseline. Withdrawing a pending
	// ask is honest; revoking a grant on the strength of an absent reading is not.
	if unsupported := Evaluate(in, nil, bars); unsupported.Level == LevelUnsupported {
		unsupported.SetpointSource = bars.Source
		if baseline, baselineErr := s.store.GetMaintenanceBaseline(ctx, in.BootID, Fingerprint); baselineErr == nil && baseline != nil {
			unsupported.Generation = baseline.Generation
			if err := s.clearEpisode(ctx, in.BootID, baseline.Generation, "the host stopped exposing a kernel slab reading", false); err != nil {
				return unsupported, err
			}
		}
		return unsupported, nil
	}

	baseline, err := s.store.EnsureMaintenanceBaseline(ctx, Baseline{
		BootID:      in.BootID,
		Fingerprint: Fingerprint,
		Bytes:       *in.SlabUnreclaimableBytes,
		ObservedAt:  in.ObservedAt,
	})
	if err != nil {
		return Verdict{}, fmt.Errorf("record host maintenance baseline: %w", err)
	}
	verdict := Evaluate(in, baseline, bars)
	if verdict.Level == LevelUnsupported {
		return verdict, nil
	}

	// A breach only counts after the authored sustain, exactly like host pressure.
	// Until then the reading is reported as a warning so it is visible without
	// paging the operator. Warm-up must not clear an existing ask: a restart
	// would otherwise withdraw a valid request before re-raising it.
	breaching := breachLevel(verdict.Level)
	if breaching {
		if !s.sustain.Breach(Fingerprint, true, bars.Sustain) {
			verdict.Level = LevelWarn
			verdict.Reason = fmt.Sprintf("breach observed; waiting out the %s setpoint sustain. %s", bars.Sustain, verdict.Reason)
			return verdict, nil
		}
	} else {
		s.sustain.Breach(Fingerprint, false, 0)
		// A missing trend supports neither a new ask nor withdrawal of an existing one.
		if verdict.awaitingTrend(bars) {
			return verdict, nil
		}
		// Hysteresis: a warning flicker around a threshold is not clearance.
		// Withdrawing and re-raising on the next tick floods the operator with
		// duplicate asks for one unchanged condition. Only a genuinely clear
		// reading (below the observation bar) clears the episode.
		if verdict.Level != LevelOK {
			return verdict, nil
		}
		if err := s.clearEpisode(ctx, in.BootID, verdict.Generation, verdict.Reason, true); err != nil {
			return verdict, err
		}
		return verdict, nil
	}

	suppression, suppressionErr := s.store.ActiveMaintenanceSuppression(ctx, Fingerprint, in.BootID, now)
	if suppressionErr != nil {
		return verdict, fmt.Errorf("read host maintenance suppression: %w", suppressionErr)
	}
	if suppression != nil {
		verdict.SuppressedUntil = suppression.Until
		verdict.SuppressionKind = suppression.Kind
		return verdict, nil
	}
	grant, grantErr := s.store.ActiveMaintenanceGrant(ctx, Fingerprint, in.BootID, verdict.Generation, now)
	if grantErr != nil {
		return verdict, fmt.Errorf("read host maintenance grant: %w", grantErr)
	}
	if grant != nil {
		verdict.GrantID = grant.GrantID
		return verdict, nil
	}
	backedOff, err := s.backOffClosedAsk(ctx, in.BootID, &verdict, now)
	if err != nil {
		return verdict, err
	}
	if backedOff {
		return verdict, nil
	}
	generation, err := s.raise(ctx, verdict)
	if err != nil {
		return verdict, err
	}
	verdict.Generation = generation
	return verdict, nil
}

// backOffClosedAsk suppresses re-raising after an ask closed without an answer
// (expired, ignored by timeout, or withdrawn during a noisy threshold flicker).
// The wait escalates with the episode generation: 7, 14, 30, then 60 days.
// It advances the generation before recording the suppression so the eventual
// next ask has a fresh id and a stale answer can never replay against it.
func (s *Service) backOffClosedAsk(ctx context.Context, bootID string, verdict *Verdict, now time.Time) (bool, error) {
	if verdict.Generation < 1 {
		return false, nil
	}
	ask, err := s.store.GetMaintenanceAsk(ctx, AskID(bootID, verdict.Generation))
	if err != nil {
		return false, fmt.Errorf("read host maintenance ask: %w", err)
	}
	if ask == nil {
		return false, nil
	}
	if ask.State == operatordecision.PendingStatePending && now.Before(ask.ExpiresAt) {
		return false, nil
	}
	delay := UnansweredBackoff(verdict.Generation)
	until := now.Add(delay).UTC()
	nextGeneration, err := s.store.AdvanceMaintenanceGeneration(ctx, bootID, verdict.Fingerprint)
	if err != nil {
		return false, fmt.Errorf("advance host maintenance generation: %w", err)
	}
	if nextGeneration > 0 {
		verdict.Generation = nextGeneration
	}
	if err := s.store.RecordMaintenanceSuppression(ctx, Suppression{
		Fingerprint: verdict.Fingerprint,
		BootID:      bootID,
		Kind:        SuppressionUnanswered,
		Until:       until,
		Reason:      fmt.Sprintf("previous ask closed (%s) without an answer; next reminder after %.0f days", ask.State, delay.Hours()/24),
		DecisionID:  ask.ID,
		CreatedAt:   now.UTC(),
	}); err != nil {
		return false, fmt.Errorf("record unanswered host maintenance backoff: %w", err)
	}
	verdict.SuppressedUntil = until
	verdict.SuppressionKind = SuppressionUnanswered
	return true, nil
}

// breachLevel reports whether a level needs an operator answer.
func breachLevel(level Level) bool {
	return level == LevelCritical || level == LevelMaintenanceRequired
}

// raise writes or retries the one ask for this episode. Rebuilding the facts
// from the stored snapshot keeps a retried publication byte-identical, which is
// what lets operatordecision treat it as the same ask rather than a new revision.
func (s *Service) raise(ctx context.Context, verdict Verdict) (int, error) {
	now := s.now()
	askID := AskID(verdict.BootID, verdict.Generation)
	existing, err := s.store.GetMaintenanceAsk(ctx, askID)
	if err != nil {
		return 0, fmt.Errorf("read host maintenance ask: %w", err)
	}
	// A closed ask for this generation means an operator already answered it, or
	// it expired, and the condition is still present. Advance the generation
	// before asking again so the answer to the old ask can never be replayed
	// against the new one.
	if existing != nil && !(existing.State == operatordecision.PendingStatePending && now.Before(existing.ExpiresAt)) {
		generation, advanceErr := s.store.AdvanceMaintenanceGeneration(ctx, verdict.BootID, verdict.Fingerprint)
		if advanceErr != nil {
			return 0, fmt.Errorf("advance host maintenance generation: %w", advanceErr)
		}
		verdict.Generation = generation
		askID = AskID(verdict.BootID, generation)
		existing = nil
	}
	var snapshot decisionSnapshot
	factsNow := now
	if existing != nil {
		replayed, ok := snapshotFromExtra(existing.Extra)
		if !ok {
			// The stored row predates this shape or is corrupt; rebuilding it
			// from live numbers would publish new facts under an old id.
			return 0, fmt.Errorf("host maintenance ask %s carries no usable snapshot", askID)
		}
		snapshot = replayed
		// Keep the deadline, page and event identity frozen at the raise time so
		// a retry or a repeated observation republishes the same ask instead of
		// minting a new revision every tick.
		factsNow = existing.RaisedAt
	} else {
		blastRadius := ""
		if s.blastRadius != nil {
			if value, ok := s.blastRadius(ctx); ok {
				blastRadius = value
			}
		}
		snapshot = snapshotFromVerdict(verdict, now, blastRadius)
	}
	contextURL := ""
	if s.contextURL != nil {
		contextURL = s.contextURL(ctx, verdict)
	}
	ask := operatordecision.PendingAsk{
		ID:      askID,
		Subject: SubjectKey(verdict.BootID, verdict.Generation),
		Extra:   snapshot.toExtra(),
	}
	_, err = s.raiser().Raise(ctx, ask, decisionFacts(snapshot, factsNow, contextURL))
	if err != nil {
		return 0, fmt.Errorf("raise host maintenance decision: %w", err)
	}
	return verdict.Generation, nil
}

// clearEpisode withdraws the open ask and revokes any grant once the condition no
// longer needs the operator, then advances the episode generation so a later
// recurrence is a new ask and an old answer cannot authorize it.
func (s *Service) clearEpisode(ctx context.Context, bootID string, generation int, reason string, revokeGrants bool) error {
	if generation < 1 {
		return nil
	}
	askID := AskID(bootID, generation)
	ask, err := s.store.GetMaintenanceAsk(ctx, askID)
	if err != nil {
		return fmt.Errorf("read host maintenance ask: %w", err)
	}
	if ask == nil {
		return nil
	}
	if ask.State == operatordecision.PendingStatePending {
		withdrawn, withdrawErr := s.raiser().Withdraw(ctx, askID, SubjectKey(bootID, generation), withdrawalReason(reason))
		if withdrawErr != nil {
			return fmt.Errorf("withdraw host maintenance decision: %w", withdrawErr)
		}
		if !withdrawn {
			log.Printf("vrooli-autoheal: host maintenance ask %s was already closed", askID)
		}
	}
	if revokeGrants {
		if err := s.store.RevokeMaintenanceGrants(ctx, Fingerprint, bootID, generation, s.now()); err != nil {
			return fmt.Errorf("revoke host maintenance grant: %w", err)
		}
	}
	if _, err := s.store.AdvanceMaintenanceGeneration(ctx, bootID, Fingerprint); err != nil {
		return fmt.Errorf("advance host maintenance generation: %w", err)
	}
	return nil
}

func withdrawalReason(reason string) string {
	reason = "the kernel slab condition no longer needs an answer: " + reason
	if len(reason) > operatordecision.MaxWithdrawalReason {
		return reason[:operatordecision.MaxWithdrawalReason]
	}
	return reason
}

// ResolutionOutcome is what one operator answer recorded. State is
// "grant", "suppressed" or "ignored"; nothing here executes.
type ResolutionOutcome struct {
	State            string
	GrantID          string
	SuppressionUntil time.Time
}

// HandleResolution maps one verified operator answer onto a durable grant or
// suppression. The caller (the signed webhook effect) has already confirmed the
// answer with the Hub; this method re-checks the durable ask, the current boot
// and the live generation so a replayed or stale answer writes nothing.
func (s *Service) HandleResolution(ctx context.Context, resolution operatordecision.DecisionResolution) (ResolutionOutcome, error) {
	if s == nil || s.store == nil {
		return ResolutionOutcome{}, ErrUnavailable
	}
	if resolution.SourceEventType != DecisionEventType {
		return ResolutionOutcome{}, ErrNotOurDecision
	}
	now := s.now()
	ask, err := s.store.GetMaintenanceAsk(ctx, resolution.AskID)
	if err != nil {
		return ResolutionOutcome{}, fmt.Errorf("read host maintenance ask: %w", err)
	}
	if ask == nil || ask.State != operatordecision.PendingStatePending || !now.Before(ask.ExpiresAt) {
		return ResolutionOutcome{State: "stale"}, ErrDecisionExhausted
	}
	snapshot, ok := snapshotFromExtra(ask.Extra)
	if !ok {
		return ResolutionOutcome{State: "stale"}, ErrStaleResolution
	}
	currentBoot := s.bootID()
	if snapshot.BootID == "" || snapshot.BootID != currentBoot || snapshot.BootID != resolution.Correlation["boot_id"] {
		return ResolutionOutcome{State: "stale"}, ErrStaleResolution
	}
	generationText := resolution.Correlation["generation"]
	if generationText != "" && generationText != fmt.Sprint(snapshot.Generation) {
		return ResolutionOutcome{State: "stale"}, ErrStaleResolution
	}
	if fingerprint := resolution.Correlation["fingerprint"]; fingerprint != "" && fingerprint != snapshot.Fingerprint {
		return ResolutionOutcome{State: "stale"}, ErrStaleResolution
	}
	// The requester reference is the exact event revision the Hub resolved. A
	// mismatch means the answer belongs to a request we have since replaced.
	if resolution.RequesterRef != "" && ask.EventID != "" && resolution.RequesterRef != ask.EventID {
		return ResolutionOutcome{State: "stale"}, ErrStaleResolution
	}
	baseline, err := s.store.GetMaintenanceBaseline(ctx, snapshot.BootID, snapshot.Fingerprint)
	if err != nil {
		return ResolutionOutcome{}, fmt.Errorf("read host maintenance baseline: %w", err)
	}
	if baseline == nil || baseline.Generation != snapshot.Generation {
		// The episode was cleared or superseded after the ask was raised; the
		// answer belongs to a situation that no longer exists.
		return ResolutionOutcome{State: "stale"}, ErrStaleResolution
	}

	if resolution.State != operatordecision.StateAnswered {
		ask.State = askStateFor(resolution.State)
		ask.ResolvedAt = timePointer(now)
		ask.ResolvedBy = resolution.AnsweredBy
		return ResolutionOutcome{State: "ignored"}, s.store.PutMaintenanceAsk(ctx, ask)
	}

	outcome := ResolutionOutcome{State: "ignored"}
	switch resolution.Answer {
	case OptionRebootScheduled:
		grant := Grant{
			GrantID:     operatordecision.CorrelationID("host-maint-grant", snapshot.Fingerprint, snapshot.BootID, fmt.Sprint(snapshot.Generation), resolution.AskID),
			BootID:      snapshot.BootID,
			Fingerprint: snapshot.Fingerprint,
			Generation:  snapshot.Generation,
			DecisionID:  resolution.AskID,
			NotBefore:   now.Add(RebootLead).UTC(),
			ExpiresAt:   now.Add(GrantLifetime).UTC(),
			State:       GrantStatePendingExecution,
			ApprovedBy:  resolution.AnsweredBy,
			CreatedAt:   now.UTC(),
		}
		if _, err := s.store.RecordMaintenanceGrant(ctx, grant); err != nil {
			return outcome, fmt.Errorf("record host maintenance grant: %w", err)
		}
		outcome = ResolutionOutcome{State: "grant", GrantID: grant.GrantID}
	case OptionRemindLater:
		until := now.Add(RemindHorizon).UTC()
		if err := s.store.RecordMaintenanceSuppression(ctx, Suppression{
			Fingerprint: snapshot.Fingerprint,
			Kind:        SuppressionRemindLater,
			Until:       until,
			Reason:      "operator asked to be reminded later",
			DecisionID:  resolution.AskID,
			CreatedAt:   now.UTC(),
		}); err != nil {
			return outcome, fmt.Errorf("record host maintenance suppression: %w", err)
		}
		outcome = ResolutionOutcome{State: "suppressed", SuppressionUntil: until}
	case OptionIgnore:
		// The boot id is stored with the horizon: the suppression ends at the
		// earlier of the next boot and thirty days.
		until := now.Add(IgnoreHorizon).UTC()
		if err := s.store.RecordMaintenanceSuppression(ctx, Suppression{
			Fingerprint: snapshot.Fingerprint,
			BootID:      snapshot.BootID,
			Kind:        SuppressionIgnore,
			Until:       until,
			Reason:      "operator ignored this boot",
			DecisionID:  resolution.AskID,
			CreatedAt:   now.UTC(),
		}); err != nil {
			return outcome, fmt.Errorf("record host maintenance suppression: %w", err)
		}
		outcome = ResolutionOutcome{State: "suppressed", SuppressionUntil: until}
	default:
		// An answer this package never offered is drift between the menu and the
		// resolver, not an operator decision. Refuse it rather than recording a
		// rejection the operator never made.
		return ResolutionOutcome{State: "unrecognized"},
			fmt.Errorf("unrecognized host maintenance answer %q", resolution.Answer)
	}

	ask.State = operatordecision.PendingStateApproved
	if resolution.Answer != OptionRebootScheduled {
		ask.State = operatordecision.PendingStateRejected
	}
	ask.ResolvedAt = timePointer(now)
	ask.ResolvedBy = resolution.AnsweredBy
	if err := s.store.PutMaintenanceAsk(ctx, ask); err != nil {
		return outcome, fmt.Errorf("resolve host maintenance ask: %w", err)
	}
	return outcome, nil
}

func askStateFor(state string) string {
	switch state {
	case operatordecision.StateWithdrawn:
		return operatordecision.PendingStateWithdrawn
	case operatordecision.StateAnswered, operatordecision.StateDefaulted:
		return operatordecision.PendingStateApproved
	default:
		return operatordecision.PendingStateRejected
	}
}

func timePointer(t time.Time) *time.Time {
	utc := t.UTC()
	return &utc
}
