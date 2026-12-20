package hostmaintenance

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/operatordecision"
	"github.com/vrooli/vrooli/internal/hostinventory"
)

// fakeStore is the in-memory durable record the service needs. It mirrors the
// SQLite semantics the tests care about: a baseline is written once per boot, a
// decision id can own only one grant, and a suppression with a boot id stops
// matching after a reboot.
type fakeStore struct {
	baselines    map[string]*Baseline
	asks         map[string]*operatordecision.PendingAsk
	grants       map[string]*Grant
	suppressions []Suppression
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		baselines: map[string]*Baseline{},
		asks:      map[string]*operatordecision.PendingAsk{},
		grants:    map[string]*Grant{},
	}
}

func baselineKey(bootID, fingerprint string) string { return bootID + "\x00" + fingerprint }

func (f *fakeStore) GetMaintenanceBaseline(_ context.Context, bootID, fingerprint string) (*Baseline, error) {
	baseline, ok := f.baselines[baselineKey(bootID, fingerprint)]
	if !ok {
		return nil, nil
	}
	copy := *baseline
	return &copy, nil
}

func (f *fakeStore) EnsureMaintenanceBaseline(_ context.Context, baseline Baseline) (*Baseline, error) {
	key := baselineKey(baseline.BootID, baseline.Fingerprint)
	if existing, ok := f.baselines[key]; ok {
		copy := *existing
		return &copy, nil
	}
	baseline.Generation = 1
	f.baselines[key] = &baseline
	copy := baseline
	return &copy, nil
}

func (f *fakeStore) AdvanceMaintenanceGeneration(_ context.Context, bootID, fingerprint string) (int, error) {
	baseline, ok := f.baselines[baselineKey(bootID, fingerprint)]
	if !ok {
		return 0, nil
	}
	baseline.Generation++
	return baseline.Generation, nil
}

func (f *fakeStore) GetMaintenanceAsk(_ context.Context, id string) (*operatordecision.PendingAsk, error) {
	ask, ok := f.asks[id]
	if !ok {
		return nil, nil
	}
	copy := *ask
	copy.Extra = map[string]string{}
	for key, value := range ask.Extra {
		copy.Extra[key] = value
	}
	return &copy, nil
}

func (f *fakeStore) PutMaintenanceAsk(_ context.Context, ask *operatordecision.PendingAsk) error {
	copy := *ask
	copy.Extra = map[string]string{}
	for key, value := range ask.Extra {
		copy.Extra[key] = value
	}
	f.asks[ask.ID] = &copy
	return nil
}

func (f *fakeStore) CountOutstandingMaintenanceAsks(_ context.Context, subject string, now time.Time) (int, error) {
	count := 0
	for _, ask := range f.asks {
		if ask.Subject == subject && ask.State == operatordecision.PendingStatePending && now.Before(ask.ExpiresAt) {
			count++
		}
	}
	return count, nil
}

func (f *fakeStore) ActiveMaintenanceSuppression(_ context.Context, fingerprint, bootID string, now time.Time) (*Suppression, error) {
	var matches []Suppression
	for _, suppression := range f.suppressions {
		if suppression.Fingerprint != fingerprint || !suppression.Until.After(now) {
			continue
		}
		if suppression.BootID != "" && suppression.BootID != bootID {
			continue
		}
		matches = append(matches, suppression)
	}
	if len(matches) == 0 {
		return nil, nil
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].Until.After(matches[j].Until) })
	selected := matches[0]
	return &selected, nil
}

func (f *fakeStore) RecordMaintenanceSuppression(_ context.Context, suppression Suppression) error {
	f.suppressions = append(f.suppressions, suppression)
	return nil
}

func (f *fakeStore) RecordMaintenanceGrant(_ context.Context, grant Grant) (bool, error) {
	for _, existing := range f.grants {
		if existing.DecisionID == grant.DecisionID {
			return false, nil
		}
	}
	if _, exists := f.grants[grant.GrantID]; exists {
		return false, nil
	}
	copy := grant
	f.grants[grant.GrantID] = &copy
	return true, nil
}

func (f *fakeStore) ActiveMaintenanceGrant(_ context.Context, fingerprint, bootID string, generation int, now time.Time) (*Grant, error) {
	for _, grant := range f.grants {
		if grant.Fingerprint == fingerprint && grant.BootID == bootID && grant.Generation == generation &&
			grant.State == GrantStatePendingExecution && grant.ExpiresAt.After(now) {
			copy := *grant
			return &copy, nil
		}
	}
	return nil, nil
}

func (f *fakeStore) GetMaintenanceGrant(_ context.Context, grantID string) (*Grant, error) {
	grant, ok := f.grants[grantID]
	if !ok {
		return nil, nil
	}
	copy := *grant
	return &copy, nil
}

func (f *fakeStore) ConsumeMaintenanceGrant(_ context.Context, grantID string, _ time.Time) error {
	grant, ok := f.grants[grantID]
	if !ok || grant.State != GrantStatePendingExecution {
		return ErrGrantNotUsable
	}
	grant.State = GrantStateConsumed
	return nil
}

func (f *fakeStore) RevokeMaintenanceGrants(_ context.Context, fingerprint, bootID string, generation int, _ time.Time) error {
	for _, grant := range f.grants {
		if grant.Fingerprint == fingerprint && grant.BootID == bootID && grant.Generation == generation && grant.State == GrantStatePendingExecution {
			grant.State = GrantStateRevoked
		}
	}
	return nil
}

// recordingPublisher keeps every event the service publishes.
type recordingPublisher struct{ events []eventbus.DomainEvent }

func (p *recordingPublisher) PublishDomainEvent(_ context.Context, event eventbus.DomainEvent) error {
	p.events = append(p.events, event)
	return nil
}

func (p *recordingPublisher) count(eventType string) int {
	count := 0
	for _, event := range p.events {
		if event.EventType == eventType {
			count++
		}
	}
	return count
}

type testRig struct {
	service     *Service
	store       *fakeStore
	publisher   *recordingPublisher
	now         time.Time
	currentBoot string
}

func newTestRig(t *testing.T) *testRig {
	t.Helper()
	rig := &testRig{
		store:       newFakeStore(),
		publisher:   &recordingPublisher{},
		now:         time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC),
		currentBoot: "boot-1",
	}
	rig.service = NewService(rig.store)
	rig.service.SetPublisher(rig.publisher)
	rig.service.SetClock(func() time.Time { return rig.now })
	rig.service.SetBootID(func() string { return rig.currentBoot })
	rig.service.SetBarsResolver(func() (Bars, error) {
		return Bars{MaintenanceSharePercent: 10, CriticalGrowthBytesPerDay: 64 * 1024 * 1024, Sustain: 0, Source: "test"}, nil
	})
	_, err := rig.store.EnsureMaintenanceBaseline(context.Background(), Baseline{
		BootID: rig.currentBoot, Fingerprint: Fingerprint, Bytes: 120, ObservedAt: rig.now.Add(-MinGrowthWindow),
	})
	if err != nil {
		t.Fatalf("seed mature baseline: %v", err)
	}
	return rig
}

func (r *testRig) input(unreclaimable uint64) Input {
	value := unreclaimable
	reclaimable := uint64(0)
	slab := unreclaimable
	return Input{
		OS:                     "linux",
		TotalBytes:             1000,
		AvailableBytes:         0,
		SlabBytes:              &slab,
		SlabReclaimableBytes:   &reclaimable,
		SlabUnreclaimableBytes: &value,
		BootID:                 r.currentBoot,
		ObservedAt:             r.now,
	}
}

func (r *testRig) resolution(answer string) operatordecision.DecisionResolution {
	askID := AskID(r.currentBoot, 1)
	return operatordecision.DecisionResolution{
		AskID:           askID,
		State:           operatordecision.StateAnswered,
		Answer:          answer,
		AnsweredBy:      "operator@example.test",
		Source:          DecisionSource,
		SourceEventType: DecisionEventType,
		Correlation: map[string]string{
			"fingerprint": Fingerprint,
			"boot_id":     r.currentBoot,
			"generation":  "1",
		},
	}
}

func TestEvaluateClassification(t *testing.T) {
	bars := Bars{MaintenanceSharePercent: 10, CriticalGrowthBytesPerDay: 64 * 1024 * 1024, Source: "test"}
	at := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	input := func(os string, unrec *uint64, observedAt time.Time) Input {
		return Input{OS: os, TotalBytes: 1000, AvailableBytes: 0, SlabUnreclaimableBytes: unrec, BootID: "boot-1", ObservedAt: observedAt}
	}
	ptr := func(value uint64) *uint64 { return &value }

	tests := []struct {
		name     string
		input    Input
		baseline *Baseline
		want     Level
	}{
		{name: "non-linux is unsupported", input: input("darwin", nil, at), want: LevelUnsupported},
		{name: "linux without SUnreclaim is unsupported", input: input("linux", nil, at), want: LevelUnsupported},
		{name: "small reading is ok", input: input("linux", ptr(30), at), want: LevelOK},
		{name: "above half the bar is a warning", input: input("linux", ptr(50), at), want: LevelWarn},
		{name: "large without a baseline is a warning", input: input("linux", ptr(120), at), want: LevelWarn},
		{
			name:     "a previous boot cannot establish the trend",
			input:    input("linux", ptr(120), at),
			baseline: &Baseline{BootID: "old-boot", Bytes: 120, ObservedAt: at.Add(-MinGrowthWindow), Generation: 1},
			want:     LevelWarn,
		},
		{
			name:     "large and flat needs maintenance",
			input:    input("linux", ptr(120), at),
			baseline: &Baseline{BootID: "boot-1", Bytes: 120, ObservedAt: at.Add(-MinGrowthWindow), Generation: 1},
			want:     LevelMaintenanceRequired,
		},
		{
			name:     "shrinking is not maintenance",
			input:    input("linux", ptr(150), at),
			baseline: &Baseline{BootID: "boot-1", Bytes: 250, ObservedAt: at.Add(-24 * time.Hour), Generation: 1},
			want:     LevelWarn,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			verdict := Evaluate(test.input, test.baseline, bars)
			if verdict.Level != test.want {
				t.Fatalf("level = %q, want %q (reason: %s)", verdict.Level, test.want, verdict.Reason)
			}
			if verdict.Reason == "" {
				t.Fatal("verdict has no reason")
			}
		})
	}

	unsupported := Evaluate(input("darwin", nil, at), nil, bars)
	if unsupported.Unreclaimable != 0 || unsupported.SharePercent != 0 {
		t.Fatalf("unsupported verdict fabricated numbers: %+v", unsupported)
	}

	const gib = uint64(1024 * 1024 * 1024)
	growing := gib + gib/2
	critical := Evaluate(Input{
		OS: "linux", TotalBytes: 4 * gib, AvailableBytes: 0,
		SlabUnreclaimableBytes: &growing, BootID: "boot-1", ObservedAt: at,
	}, &Baseline{BootID: "boot-1", Bytes: gib, ObservedAt: at.Add(-48 * time.Hour), Generation: 1}, bars)
	if critical.Level != LevelCritical {
		t.Fatalf("fast-growing level = %q, want critical (reason: %s)", critical.Level, critical.Reason)
	}
}

func TestEvaluateGrowthMath(t *testing.T) {
	bars := Bars{MaintenanceSharePercent: 10, CriticalGrowthBytesPerDay: 64 * 1024 * 1024, Source: "test"}
	at := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	const gib = 1024 * 1024 * 1024
	current := uint64(gib + gib/2)
	input := Input{
		OS: "linux", TotalBytes: 4 * gib, AvailableBytes: 0,
		SlabUnreclaimableBytes: &current, BootID: "boot-1", ObservedAt: at,
	}
	baseline := &Baseline{BootID: "boot-1", Bytes: gib, ObservedAt: at.Add(-48 * time.Hour), Generation: 1}
	verdict := Evaluate(input, baseline, bars)
	if verdict.GrowthBytes != int64(gib/2) {
		t.Fatalf("growth bytes = %d, want %d", verdict.GrowthBytes, int64(gib/2))
	}
	if verdict.GrowthBytesPerDay != int64(gib/4) {
		t.Fatalf("growth per day = %d, want %d", verdict.GrowthBytesPerDay, int64(gib/4))
	}
	if verdict.Level != LevelCritical {
		t.Fatalf("level = %q, want critical", verdict.Level)
	}

	young := Evaluate(input, &Baseline{BootID: "boot-1", Bytes: gib, ObservedAt: at.Add(-30 * time.Minute), Generation: 1}, bars)
	if young.GrowthRateKnown {
		t.Fatal("growth rate was trusted before the minimum window")
	}
	if young.GrowthBytesPerDay != 0 {
		t.Fatalf("growth per day = %d, want 0", young.GrowthBytesPerDay)
	}
}

func TestObserveWaitsForCurrentBootTrendBeforeAsking(t *testing.T) {
	rig := newTestRig(t)
	rig.currentBoot = "boot-2"
	ctx := context.Background()
	verdict, err := rig.service.Observe(ctx, rig.input(120))
	if err != nil || verdict.Level != LevelWarn || !strings.Contains(verdict.Reason, "Determining its trend") {
		t.Fatalf("fresh boot verdict = %+v, err = %v", verdict, err)
	}
	if got := rig.publisher.count(DecisionEventType); got != 0 {
		t.Fatalf("fresh boot decision events = %d, want 0", got)
	}

	rig.now = rig.now.Add(MinGrowthWindow)
	verdict, err = rig.service.Observe(ctx, rig.input(120))
	if err != nil || verdict.Level != LevelMaintenanceRequired || !verdict.GrowthRateKnown {
		t.Fatalf("mature boot verdict = %+v, err = %v", verdict, err)
	}
	if got := rig.publisher.count(DecisionEventType); got != 1 {
		t.Fatalf("mature boot decision events = %d, want 1", got)
	}
}

func TestUnansweredBackoffEscalates(t *testing.T) {
	cases := []struct {
		generation int
		want       time.Duration
	}{
		{generation: 1, want: 7 * 24 * time.Hour},
		{generation: 2, want: 14 * 24 * time.Hour},
		{generation: 3, want: 30 * 24 * time.Hour},
		{generation: 4, want: 60 * 24 * time.Hour},
		{generation: 52, want: 60 * 24 * time.Hour},
	}
	for _, test := range cases {
		if got := UnansweredBackoff(test.generation); got != test.want {
			t.Errorf("UnansweredBackoff(%d) = %s, want %s", test.generation, got, test.want)
		}
	}
}

func TestObserveDoesNotWithdrawAskOnWarningFlicker(t *testing.T) {
	rig := newTestRig(t)
	ctx := context.Background()
	if _, err := rig.service.Observe(ctx, rig.input(120)); err != nil {
		t.Fatalf("raise: %v", err)
	}
	if got := rig.publisher.count(DecisionEventType); got != 1 {
		t.Fatalf("decision events = %d, want 1", got)
	}
	// A reading between the observation and maintenance bars is a warning, not
	// clearance. It must keep the pending ask instead of withdrawing and
	// re-raising it on the next threshold crossing.
	rig.now = rig.now.Add(time.Minute)
	verdict, err := rig.service.Observe(ctx, rig.input(60))
	if err != nil {
		t.Fatalf("warning flicker: %v", err)
	}
	if verdict.Level != LevelWarn {
		t.Fatalf("level = %q, want warn", verdict.Level)
	}
	if got := rig.publisher.count(operatordecision.DecisionWithdrawnEventType(DecisionSource, DecisionKind)); got != 0 {
		t.Fatalf("withdrawal events = %d, want 0", got)
	}
	ask, _ := rig.store.GetMaintenanceAsk(ctx, AskID("boot-1", 1))
	if ask == nil || ask.State != operatordecision.PendingStatePending {
		t.Fatalf("ask after warning = %+v, want still pending", ask)
	}
	baseline, _ := rig.store.GetMaintenanceBaseline(ctx, "boot-1", Fingerprint)
	if baseline.Generation != 1 {
		t.Fatalf("generation = %d, want 1", baseline.Generation)
	}
}

func TestObserveBacksOffExpiredAskWithoutRepeating(t *testing.T) {
	rig := newTestRig(t)
	ctx := context.Background()
	if _, err := rig.service.Observe(ctx, rig.input(120)); err != nil {
		t.Fatalf("raise: %v", err)
	}
	if got := rig.publisher.count(DecisionEventType); got != 1 {
		t.Fatalf("decision events = %d, want 1", got)
	}
	// Let the ask expire unanswered. The next breaching observation must not
	// publish a replacement every tick: it records an escalating backoff.
	rig.now = rig.now.Add(AskWindow + time.Hour)
	verdict, err := rig.service.Observe(ctx, rig.input(120))
	if err != nil {
		t.Fatalf("observe after expiry: %v", err)
	}
	if verdict.SuppressedUntil.IsZero() || verdict.SuppressionKind != SuppressionUnanswered {
		t.Fatalf("verdict = %+v, want unanswered suppression", verdict)
	}
	if got := rig.publisher.count(DecisionEventType); got != 1 {
		t.Fatalf("decision events after expiry = %d, want 1", got)
	}
	if got := len(rig.store.suppressions); got != 1 {
		t.Fatalf("suppressions = %d, want 1", got)
	}
	backoff := rig.store.suppressions[0]
	if backoff.Kind != SuppressionUnanswered || backoff.BootID != "boot-1" {
		t.Fatalf("backoff = %+v", backoff)
	}
	if want := rig.now.Add(UnansweredBackoff(1)); !backoff.Until.Equal(want) {
		t.Fatalf("backoff until = %s, want %s", backoff.Until, want)
	}
	baseline, _ := rig.store.GetMaintenanceBaseline(ctx, "boot-1", Fingerprint)
	if baseline.Generation != 2 {
		t.Fatalf("generation = %d, want 2", baseline.Generation)
	}
	// Still suppressed while the backoff window is open.
	rig.now = rig.now.Add(backoff.Until.Sub(rig.now) - time.Hour)
	if _, err := rig.service.Observe(ctx, rig.input(120)); err != nil {
		t.Fatalf("observe during backoff: %v", err)
	}
	if got := rig.publisher.count(DecisionEventType); got != 1 {
		t.Fatalf("decision events during backoff = %d, want 1", got)
	}
	// Once the backoff ends, a new episode raises exactly one fresh ask.
	rig.now = backoff.Until.Add(time.Minute)
	if _, err := rig.service.Observe(ctx, rig.input(120)); err != nil {
		t.Fatalf("observe after backoff: %v", err)
	}
	if got := rig.publisher.count(DecisionEventType); got != 2 {
		t.Fatalf("decision events after backoff = %d, want 2", got)
	}
	fresh, _ := rig.store.GetMaintenanceAsk(ctx, AskID("boot-1", 2))
	if fresh == nil || fresh.State != operatordecision.PendingStatePending {
		t.Fatalf("fresh ask = %+v, want pending generation 2", fresh)
	}
}

func TestObserveRaisesOneAskPerEpisodeAndWithdraws(t *testing.T) {
	rig := newTestRig(t)
	ctx := context.Background()

	verdict, err := rig.service.Observe(ctx, rig.input(120))
	if err != nil {
		t.Fatalf("first observe: %v", err)
	}
	if verdict.Level != LevelMaintenanceRequired {
		t.Fatalf("level = %q, want maintenance_required", verdict.Level)
	}
	if got := rig.publisher.count(DecisionEventType); got != 1 {
		t.Fatalf("decision events = %d, want 1", got)
	}
	ask, _ := rig.store.GetMaintenanceAsk(ctx, AskID("boot-1", 1))
	if ask == nil || ask.State != operatordecision.PendingStatePending {
		t.Fatalf("ask = %+v, want one pending ask", ask)
	}

	rig.now = rig.now.Add(time.Minute)
	if _, err := rig.service.Observe(ctx, rig.input(120)); err != nil {
		t.Fatalf("repeat observe: %v", err)
	}
	if got := rig.publisher.count(DecisionEventType); got != 1 {
		t.Fatalf("decision events after repeat = %d, want 1 (idempotent raise)", got)
	}

	rig.now = rig.now.Add(time.Minute)
	clear, err := rig.service.Observe(ctx, rig.input(10))
	if err != nil {
		t.Fatalf("clear observe: %v", err)
	}
	if clear.Level != LevelOK {
		t.Fatalf("clear level = %q, want ok", clear.Level)
	}
	if got := rig.publisher.count(operatordecision.DecisionWithdrawnEventType(DecisionSource, DecisionKind)); got != 1 {
		t.Fatalf("withdrawal events = %d, want 1", got)
	}
	withdrawn, _ := rig.store.GetMaintenanceAsk(ctx, AskID("boot-1", 1))
	if withdrawn.State != operatordecision.PendingStateWithdrawn {
		t.Fatalf("ask state = %q, want withdrawn", withdrawn.State)
	}
	baseline, _ := rig.store.GetMaintenanceBaseline(ctx, "boot-1", Fingerprint)
	if baseline.Generation != 2 {
		t.Fatalf("generation = %d, want 2", baseline.Generation)
	}

	rig.now = rig.now.Add(time.Minute)
	if _, err := rig.service.Observe(ctx, rig.input(10)); err != nil {
		t.Fatalf("second clear observe: %v", err)
	}
	if got := rig.publisher.count(operatordecision.DecisionWithdrawnEventType(DecisionSource, DecisionKind)); got != 1 {
		t.Fatalf("withdrawal events after second clear = %d, want 1", got)
	}
}

func TestObserveRespectsSuppressionAndGrant(t *testing.T) {
	rig := newTestRig(t)
	ctx := context.Background()
	if _, err := rig.service.Observe(ctx, rig.input(120)); err != nil {
		t.Fatalf("raise: %v", err)
	}
	rig.now = rig.now.Add(time.Minute)
	if _, err := rig.service.HandleResolution(ctx, rig.resolution(OptionRemindLater)); err != nil {
		t.Fatalf("remind-later: %v", err)
	}
	before := rig.publisher.count(DecisionEventType)
	rig.now = rig.now.Add(time.Minute)
	verdict, err := rig.service.Observe(ctx, rig.input(120))
	if err != nil {
		t.Fatalf("observe after suppression: %v", err)
	}
	if verdict.SuppressedUntil.IsZero() {
		t.Fatal("verdict does not report the suppression")
	}
	if got := rig.publisher.count(DecisionEventType); got != before {
		t.Fatalf("decision events = %d, want %d while suppressed", got, before)
	}

	grantRig := newTestRig(t)
	if _, err := grantRig.service.Observe(ctx, grantRig.input(120)); err != nil {
		t.Fatalf("raise for grant: %v", err)
	}
	grantRig.now = grantRig.now.Add(time.Minute)
	if _, err := grantRig.service.HandleResolution(ctx, grantRig.resolution(OptionRebootScheduled)); err != nil {
		t.Fatalf("reboot-scheduled: %v", err)
	}
	before = grantRig.publisher.count(DecisionEventType)
	grantRig.now = grantRig.now.Add(time.Minute)
	verdict, err = grantRig.service.Observe(ctx, grantRig.input(120))
	if err != nil {
		t.Fatalf("observe after grant: %v", err)
	}
	if verdict.GrantID == "" {
		t.Fatal("verdict does not report the live grant")
	}
	if got := grantRig.publisher.count(DecisionEventType); got != before {
		t.Fatalf("decision events = %d, want %d while granted", got, before)
	}
}

func TestResolutionRecordsGrantAndRejectsReplay(t *testing.T) {
	rig := newTestRig(t)
	ctx := context.Background()
	if _, err := rig.service.Observe(ctx, rig.input(120)); err != nil {
		t.Fatalf("raise: %v", err)
	}
	rig.now = rig.now.Add(time.Minute)
	outcome, err := rig.service.HandleResolution(ctx, rig.resolution(OptionRebootScheduled))
	if err != nil {
		t.Fatalf("reboot-scheduled: %v", err)
	}
	if outcome.State != "grant" || outcome.GrantID == "" {
		t.Fatalf("outcome = %+v, want a grant", outcome)
	}
	grant, _ := rig.store.GetMaintenanceGrant(ctx, outcome.GrantID)
	if grant == nil {
		t.Fatal("grant was not stored")
	}
	if grant.State != GrantStatePendingExecution {
		t.Fatalf("grant state = %q, want %q", grant.State, GrantStatePendingExecution)
	}
	if grant.BootID != "boot-1" || grant.Fingerprint != Fingerprint || grant.Generation != 1 {
		t.Fatalf("grant identity = %+v", grant)
	}
	if !grant.NotBefore.Equal(rig.now.Add(RebootLead)) {
		t.Fatalf("not_before = %s, want %s", grant.NotBefore, rig.now.Add(RebootLead))
	}
	if !grant.ExpiresAt.Equal(rig.now.Add(GrantLifetime)) {
		t.Fatalf("expires_at = %s, want %s", grant.ExpiresAt, rig.now.Add(GrantLifetime))
	}

	replay, err := rig.service.HandleResolution(ctx, rig.resolution(OptionRebootScheduled))
	if !errors.Is(err, ErrDecisionExhausted) {
		t.Fatalf("replay error = %v, want ErrDecisionExhausted", err)
	}
	if replay.State != "stale" {
		t.Fatalf("replay outcome = %+v, want stale", replay)
	}
	if len(rig.store.grants) != 1 {
		t.Fatalf("grants = %d, want 1", len(rig.store.grants))
	}
}

func TestResolutionSuppressionHorizons(t *testing.T) {
	if RemindHorizon != 7*24*time.Hour {
		t.Fatalf("RemindHorizon = %s, want 7 days", RemindHorizon)
	}
	if IgnoreHorizon != 30*24*time.Hour {
		t.Fatalf("IgnoreHorizon = %s, want 30 days", IgnoreHorizon)
	}
	cases := []struct {
		answer  string
		kind    string
		horizon time.Duration
		bootID  string
	}{
		{answer: OptionRemindLater, kind: SuppressionRemindLater, horizon: RemindHorizon, bootID: ""},
		{answer: OptionIgnore, kind: SuppressionIgnore, horizon: IgnoreHorizon, bootID: "boot-1"},
	}
	for _, test := range cases {
		t.Run(test.answer, func(t *testing.T) {
			rig := newTestRig(t)
			ctx := context.Background()
			if _, err := rig.service.Observe(ctx, rig.input(120)); err != nil {
				t.Fatalf("raise: %v", err)
			}
			rig.now = rig.now.Add(time.Minute)
			outcome, err := rig.service.HandleResolution(ctx, rig.resolution(test.answer))
			if err != nil {
				t.Fatalf("resolution: %v", err)
			}
			if outcome.State != "suppressed" {
				t.Fatalf("outcome = %+v, want suppressed", outcome)
			}
			if len(rig.store.suppressions) != 1 {
				t.Fatalf("suppressions = %d, want 1", len(rig.store.suppressions))
			}
			suppression := rig.store.suppressions[0]
			if suppression.Kind != test.kind || suppression.BootID != test.bootID {
				t.Fatalf("suppression = %+v, want kind %q boot %q", suppression, test.kind, test.bootID)
			}
			if !suppression.Until.Equal(rig.now.Add(test.horizon)) {
				t.Fatalf("until = %s, want %s", suppression.Until, rig.now.Add(test.horizon))
			}
			// The ignore horizon ends at the next boot, not only by time.
			rig.currentBoot = "boot-2"
			active, _ := rig.store.ActiveMaintenanceSuppression(ctx, Fingerprint, "boot-2", rig.now)
			if test.bootID != "" && active != nil {
				t.Fatalf("boot-scoped suppression survived a reboot: %+v", active)
			}
		})
	}
}

func TestResolutionRejectsStaleGenerationAndBoot(t *testing.T) {
	rig := newTestRig(t)
	ctx := context.Background()
	if _, err := rig.service.Observe(ctx, rig.input(120)); err != nil {
		t.Fatalf("raise: %v", err)
	}
	if _, err := rig.store.AdvanceMaintenanceGeneration(ctx, "boot-1", Fingerprint); err != nil {
		t.Fatalf("advance generation: %v", err)
	}
	if _, err := rig.service.HandleResolution(ctx, rig.resolution(OptionRebootScheduled)); !errors.Is(err, ErrStaleResolution) {
		t.Fatalf("stale generation error = %v, want ErrStaleResolution", err)
	}
	if len(rig.store.grants) != 0 {
		t.Fatalf("grants = %d, want 0", len(rig.store.grants))
	}

	bootRig := newTestRig(t)
	if _, err := bootRig.service.Observe(ctx, bootRig.input(120)); err != nil {
		t.Fatalf("raise for boot: %v", err)
	}
	stale := bootRig.resolution(OptionRebootScheduled)
	bootRig.currentBoot = "boot-2"
	if _, err := bootRig.service.HandleResolution(ctx, stale); !errors.Is(err, ErrStaleResolution) {
		t.Fatalf("stale boot error = %v, want ErrStaleResolution", err)
	}
	if len(bootRig.store.grants) != 0 {
		t.Fatalf("grants = %d, want 0", len(bootRig.store.grants))
	}
}

func TestClearRevokesAGrant(t *testing.T) {
	rig := newTestRig(t)
	ctx := context.Background()
	if _, err := rig.service.Observe(ctx, rig.input(120)); err != nil {
		t.Fatalf("raise: %v", err)
	}
	rig.now = rig.now.Add(time.Minute)
	outcome, err := rig.service.HandleResolution(ctx, rig.resolution(OptionRebootScheduled))
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	rig.now = rig.now.Add(time.Minute)
	if _, err := rig.service.Observe(ctx, rig.input(10)); err != nil {
		t.Fatalf("clear: %v", err)
	}
	grant, _ := rig.store.GetMaintenanceGrant(ctx, outcome.GrantID)
	if grant.State != GrantStateRevoked {
		t.Fatalf("grant state = %q, want revoked", grant.State)
	}
}

func TestGrantRevalidation(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	grant := Grant{
		GrantID: "grant-1", BootID: "boot-1", Fingerprint: Fingerprint, Generation: 2,
		NotBefore: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour), State: GrantStatePendingExecution,
	}
	if err := grant.Validate("boot-1", Fingerprint, 2, now); err != nil {
		t.Fatalf("valid grant refused: %v", err)
	}
	revoked := grant
	revoked.State = GrantStateRevoked
	for name, test := range map[string]struct {
		grant      Grant
		bootID     string
		generation int
		now        time.Time
	}{
		"other boot":       {grant: grant, bootID: "boot-2", generation: 2, now: now},
		"other generation": {grant: grant, bootID: "boot-1", generation: 3, now: now},
		"before notice":    {grant: grant, bootID: "boot-1", generation: 2, now: now.Add(-2 * time.Minute)},
		"expired":          {grant: grant, bootID: "boot-1", generation: 2, now: now.Add(2 * time.Hour)},
		"revoked":          {grant: revoked, bootID: "boot-1", generation: 2, now: now},
	} {
		if err := test.grant.Validate(test.bootID, Fingerprint, test.generation, test.now); !errors.Is(err, ErrGrantNotUsable) {
			t.Fatalf("%s: error = %v, want ErrGrantNotUsable", name, err)
		}
	}
}

func TestDecisionFactsMatchTheOperatorMenu(t *testing.T) {
	snapshot := decisionSnapshot{
		Level: LevelMaintenanceRequired, Fingerprint: Fingerprint, BootID: "boot-1", Generation: 1,
		UnreclaimableBytes: 2 * 1024 * 1024 * 1024, UsedBytes: 8 * 1024 * 1024 * 1024, SharePercent: 25,
		Reason: "large and flat", AssertedAt: time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC),
	}
	facts := decisionFacts(snapshot, snapshot.AssertedAt, "")
	if err := facts.Validate(); err != nil {
		t.Fatalf("facts are invalid: %v", err)
	}
	if len(facts.Options) != 3 {
		t.Fatalf("options = %d, want 3", len(facts.Options))
	}
	want := map[string]string{
		OptionRebootScheduled: "Schedule a reboot in the next maintenance window",
		OptionRemindLater:     "Remind me in a week",
		OptionIgnore:          "Ignore for this boot (30 days)",
	}
	for _, option := range facts.Options {
		if want[option.Key] != option.Label {
			t.Fatalf("option %q label = %q, want %q", option.Key, option.Label, want[option.Key])
		}
	}
	if facts.Recommended != OptionRebootScheduled || facts.RecommendationReason == "" {
		t.Fatalf("recommendation = %q/%q", facts.Recommended, facts.RecommendationReason)
	}
	if facts.Explainer == "" || facts.BigPicture == "" || facts.TechnicalDetails == "" {
		t.Fatal("facts are missing their explanation")
	}
}

func TestCheckHasNoScriptedActions(t *testing.T) {
	check := NewCheck(WithSnapshotReader(func(context.Context) (hostinventory.Snapshot, error) {
		return hostinventory.Snapshot{OS: "linux"}, nil
	}))
	if actions := check.RecoveryActions(nil); len(actions) != 0 {
		t.Fatalf("actions = %d, want 0", len(actions))
	}
	result := check.ExecuteAction(context.Background(), "reboot")
	if result.Success || result.Error == "" {
		t.Fatalf("ExecuteAction = %+v, want a refusal", result)
	}
}
