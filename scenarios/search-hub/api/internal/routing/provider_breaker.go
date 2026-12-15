package routing

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	aisearch "github.com/vrooli/ai-go/search"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
)

// ProviderDemotionState is the durable, queryable portion of zero-yield
// evidence. It contains no corpus data and survives a Search Hub restart.
type ProviderDemotionState struct {
	ProviderID    string
	Routed        int64
	Hits          int64
	EmptyStreak   int64
	Demoted       bool
	Probation     bool
	DecayDeadline time.Time
	Trigger       string
}

type DemotionStore interface {
	Load(context.Context) ([]ProviderDemotionState, error)
	Save(context.Context, ProviderDemotionState) error
}

// defaultZeroYieldMinimumRoutes requires repeated successful empty responses
// before demotion; transport failures are deliberately excluded.
const defaultZeroYieldMinimumRoutes int64 = aisearch.DefaultRouterZeroYieldMinimumRoutes

// defaultZeroYieldDemotionWindow bounds how long a provider stays out of
// automatic routing before a shadow/probation request can test recovery.
const defaultZeroYieldDemotionWindow = aisearch.DefaultRouterDemotionWindow

// DefaultRecoveryProbeInterval keeps unattended recovery traffic low-rate:
// the loop waits at least one minute between sweeps, while a provider still
// has a 15-minute decay window before it can be probed.
const DefaultRecoveryProbeInterval = time.Minute

// DefaultRecoveryProbeQuery is intentionally generic and bounded. Provider
// owners remain responsible for corpus quality; a hit proves only that the
// provider has become useful enough to re-enter automatic routing.
const DefaultRecoveryProbeQuery = "recovery probe"

// providerBreakers keeps only short-lived availability state. It deliberately
// never caches provider results or corpus content: Search Hub remains a thin
// router and providers stay authoritative for every returned hit.
type providerBreakers struct {
	mu                     sync.Mutex
	config                 rerankBreakerConfig
	byID                   map[string]*rerankBreaker
	stats                  map[string]*providerYieldStats
	zeroYieldMinimumRoutes int64
	demotionWindow         time.Duration
	store                  DemotionStore
	restored               bool
}

type providerYieldStats struct {
	routed        int64
	hits          int64
	demoted       bool
	emptyStreak   int64
	decayDeadline time.Time
	probation     bool
	trigger       string
}

func newProviderBreakers(cfg rerankBreakerConfig, stores ...DemotionStore) *providerBreakers {
	if cfg.FailureThreshold <= 0 || cfg.Cooldown <= 0 {
		return nil
	}
	minimumRoutes := cfg.ZeroYieldMinimumRoutes
	if minimumRoutes <= 0 {
		minimumRoutes = defaultZeroYieldMinimumRoutes
	}
	demotionWindow := cfg.DemotionWindow
	if demotionWindow <= 0 {
		demotionWindow = defaultZeroYieldDemotionWindow
	}
	var store DemotionStore
	if len(stores) > 0 {
		store = stores[0]
	}
	return &providerBreakers{
		config: cfg, byID: make(map[string]*rerankBreaker), stats: make(map[string]*providerYieldStats),
		zeroYieldMinimumRoutes: minimumRoutes, demotionWindow: demotionWindow,
		store: store,
	}
}

func (p *providerBreakers) restore(ctx context.Context) int {
	if p == nil || p.store == nil {
		return 0
	}
	p.mu.Lock()
	if p.restored {
		p.mu.Unlock()
		return 0
	}
	p.restored = true
	p.mu.Unlock()
	states, err := p.store.Load(ctx)
	if err != nil {
		return 0
	}
	reconciled := make([]ProviderDemotionState, 0)
	p.mu.Lock()
	for _, state := range states {
		if state.Probation {
			state.Probation = false
			reconciled = append(reconciled, state)
		}
		p.stats[state.ProviderID] = &providerYieldStats{
			routed: state.Routed, hits: state.Hits, emptyStreak: state.EmptyStreak,
			demoted: state.Demoted, probation: state.Probation,
			decayDeadline: state.DecayDeadline, trigger: state.Trigger,
		}
	}
	p.mu.Unlock()
	for _, state := range reconciled {
		p.persist(state.ProviderID, providerYieldStats{
			routed: state.Routed, hits: state.Hits, emptyStreak: state.EmptyStreak,
			demoted: state.Demoted, probation: false,
			decayDeadline: state.DecayDeadline, trigger: state.Trigger,
		})
	}
	if len(reconciled) > 0 {
		log.Printf("search-hub routing: reconciled %d persisted probation state(s) at startup", len(reconciled))
	}
	return len(reconciled)
}

func (p *providerBreakers) persist(id string, stats providerYieldStats) {
	if p == nil || p.store == nil {
		return
	}
	_ = p.store.Save(context.Background(), ProviderDemotionState{
		ProviderID: id, Routed: stats.routed, Hits: stats.hits, EmptyStreak: stats.emptyStreak,
		Demoted: stats.demoted, Probation: stats.probation, DecayDeadline: stats.decayDeadline,
		Trigger: stats.trigger,
	})
}

func (p *providerBreakers) breaker(id string) *rerankBreaker {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if b := p.byID[id]; b != nil {
		return b
	}
	b := newRerankBreaker(p.config)
	p.byID[id] = b
	return b
}

func (p *providerBreakers) yieldStats(id string) *providerYieldStats {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if s := p.stats[id]; s != nil {
		return s
	}
	s := &providerYieldStats{}
	p.stats[id] = s
	return s
}

func (p *providerBreakers) allow(id string, now time.Time) (bool, string) {
	ok, note, _ := p.allowClaim(id, now)
	return ok, note
}

func (p *providerBreakers) allowClaim(id string, now time.Time) (bool, string, uint64) {
	b := p.breaker(id)
	if b == nil {
		return true, "", 0
	}
	ok, note, claimed := b.allowClaim(now)
	if ok {
		return true, "", claimed
	}
	return false, fmt.Sprintf("provider %s circuit unavailable: %s", id, strings.Replace(note, "reranker circuit", "provider circuit", 1)), 0
}

func (p *providerBreakers) record(id string, degraded bool, now time.Time) {
	b := p.breaker(id)
	if b == nil {
		return
	}
	if degraded {
		b.recordFailure(now)
		return
	}
	b.recordSuccess()
}

// A router interruption has no owner answer. A provider can still return
// genuine partial results with its own degraded legs.
func interruptedGroup(group *routingv1.ProviderResultGroup) bool {
	if !group.GetDegraded() || len(group.GetHits()) != 0 || len(group.GetDegradations()) != 1 {
		return false
	}
	d := group.GetDegradations()[0]
	if d.GetLeg() != "provider" {
		return false
	}
	switch d.GetReason() {
	case "provider_call_deadline_exhausted", "provider_queue_deadline_exhausted", "federation_budget_exhausted", "query_deadline_exhausted", "query_cancelled":
		return true
	}
	return false
}

// providerFailed reports whether a group is a failed call (transport, HTTP or
// mapping error) rather than an answer. A provider that answers and reports a
// partial-leg degradation of its own (for example a dense leg down while
// lexical hits remain) answered: counting that as a failure kept such circuits
// open indefinitely, because every recovery probe got the same honest answer.
func providerFailed(group *routingv1.ProviderResultGroup) bool {
	return group == nil || interruptedGroup(group) || (group.GetDegraded() && len(group.GetDegradations()) == 0)
}

// supplementalOutcomeHasCircuitEvidence separates a provider's own failed
// request from cancellation by the shared supplemental-query budget. Derived
// queries may update transport availability, but they do not contribute
// successful zero-yield demotion evidence.
func supplementalOutcomeHasCircuitEvidence(ctx context.Context, group *routingv1.ProviderResultGroup) bool {
	if interruptedGroup(group) {
		return group.GetDegradations()[0].GetReason() == "provider_call_deadline_exhausted"
	}
	if !providerFailed(group) || ctx == nil || ctx.Err() == nil {
		return true
	}
	note := strings.ToLower(group.GetNote())
	if note == "" {
		return false
	}
	return !strings.Contains(note, context.Canceled.Error()) && !strings.Contains(note, context.DeadlineExceeded.Error())
}

// 401/403 describe this caller's authority, not shared provider health.
func (p *providerBreakers) recordGroup(id string, group *routingv1.ProviderResultGroup, now time.Time, probeClaimed uint64) {
	if group != nil && group.GetDegraded() && (group.GetNote() == "provider returned HTTP 401" || group.GetNote() == "provider returned HTTP 403") {
		if probeClaimed != 0 {
			p.breaker(id).releaseProbe(probeClaimed)
		}
		return
	}
	p.record(id, providerFailed(group), now)
}

func (p *providerBreakers) recordResult(id string, hitCount int, degraded, explicit bool, now time.Time) {
	s := p.yieldStats(id)
	if s == nil {
		return
	}
	p.mu.Lock()
	defer func() {
		snapshot := *s
		p.mu.Unlock()
		p.persist(id, snapshot)
	}()
	// A transport/dependency failure belongs to the circuit breaker. It is not
	// evidence that a healthy corpus yielded nothing.
	if degraded {
		if s.demoted && s.probation {
			p.recoveryProbeFailedLocked(s, now, "provider response degraded")
		}
		return
	}
	s.routed++
	s.hits += int64(hitCount)
	if explicit {
		if hitCount > 0 {
			s.demoted = false
			s.probation = false
			s.emptyStreak = 0
			s.decayDeadline = time.Time{}
			s.trigger = "explicit hit recovery"
			s.routed = 0
			s.hits = 0
		} else {
			// Explicit selection is evidence too. Track zero-yield streaks so
			// status and operators can see the corpus is producing no hits, but
			// never demote an explicitly selected provider as a side effect of
			// the caller's intentional choice.
			s.emptyStreak++
		}
		return
	}
	if hitCount > 0 {
		s.demoted = false
		s.probation = false
		s.emptyStreak = 0
		s.decayDeadline = time.Time{}
		s.trigger = "successful hit recovery"
	} else {
		s.emptyStreak++
	}
	if s.emptyStreak >= p.zeroYieldMinimumRoutes {
		s.demoted = true
		s.probation = false
		if s.decayDeadline.IsZero() || !now.Before(s.decayDeadline) {
			s.decayDeadline = now.Add(p.demotionWindow)
		}
		s.trigger = fmt.Sprintf("%d successful empty routes with zero hits", s.emptyStreak)
	}
}

func (p *providerBreakers) eligibleAutomatic(id string, now time.Time) bool {
	if p == nil {
		return true
	}
	// Selection is read-only. An eligible leaf may never be dispatched.
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.stats[id]
	return s == nil || !s.demoted || !now.Before(s.decayDeadline)
}

func (p *providerBreakers) beginRecoveryProbe(id string, now time.Time) bool {
	_, claimed := p.admitAutomatic(id, now)
	return claimed
}

// Only a dispatched graded read or scheduled recovery can own probation.
// The expired demotion deadline cannot also serve as an in-flight lease.
func (p *providerBreakers) admitAutomatic(id string, now time.Time) (allowed, claimed bool) {
	if p == nil {
		return true, false
	}
	p.mu.Lock()
	s := p.stats[id]
	if s == nil || !s.demoted {
		p.mu.Unlock()
		return true, false
	}
	if now.Before(s.decayDeadline) {
		p.mu.Unlock()
		return false, false
	}
	s.probation = true
	s.decayDeadline = now.Add(p.demotionWindow)
	snapshot := *s
	p.mu.Unlock()
	p.persist(id, snapshot)
	return true, true
}

// beginFailureRecoveryProbe claims the same single probation discipline for a
// transport circuit whose cooldown elapsed. It intentionally does not use
// rerankBreaker.allow: that method marks the circuit as probing and the probe's
// own Query would then reject itself. The recovery query bypasses the normal
// allow gate after this claim and records success/failure through the normal
// breaker path.
func (p *providerBreakers) beginFailureRecoveryProbe(id string, now time.Time) bool {
	if p == nil {
		return false
	}
	b := p.breaker(id)
	if b == nil {
		return false
	}
	b.mu.Lock()
	due := b.open && now.Sub(b.openedAt) >= b.cooldown && !b.probing
	if due {
		b.probing = true
		b.probeID++
	}
	b.mu.Unlock()
	if !due {
		return false
	}
	p.mu.Lock()
	s := p.stats[id]
	if s == nil {
		s = &providerYieldStats{}
		p.stats[id] = s
	}
	if s.probation {
		p.mu.Unlock()
		b.mu.Lock()
		b.probing = false
		b.mu.Unlock()
		return false
	}
	s.probation = true
	if s.demoted {
		s.decayDeadline = now.Add(p.demotionWindow)
	}
	snapshot := *s
	p.mu.Unlock()
	p.persist(id, snapshot)
	return true
}

// finishFailureRecoveryProbe releases the shared probation slot when a probe
// did not reach the normal fan-out result recorder.
func (p *providerBreakers) finishFailureRecoveryProbe(id string, now time.Time, reason string) {
	if p == nil {
		return
	}
	b := p.breaker(id)
	b.mu.Lock()
	if b.open {
		b.openedAt = now
	}
	b.probing = false
	b.mu.Unlock()
	p.mu.Lock()
	var snapshot providerYieldStats
	persistState := false
	if s := p.stats[id]; s != nil {
		s.probation = false
		if strings.TrimSpace(reason) != "" {
			s.trigger = "failure recovery probe unavailable: " + strings.TrimSpace(reason)
		}
		snapshot = *s
		persistState = true
	}
	p.mu.Unlock()
	if persistState {
		p.persist(id, snapshot)
	}
}

// clearExpiredProbation prevents a persisted or in-memory recovery slot from
// becoming a permanent latch when the probe owner disappears. Once the decay
// deadline has elapsed, the slot is no longer in-flight; the next automatic
// request may claim a fresh probation probe.
func (p *providerBreakers) clearExpiredProbation(id string, now time.Time) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	s := p.stats[id]
	if s == nil || !s.demoted || !s.probation || s.decayDeadline.IsZero() || now.Before(s.decayDeadline) {
		p.mu.Unlock()
		return false
	}
	s.probation = false
	s.trigger = "expired recovery probation cleared"
	snapshot := *s
	p.mu.Unlock()
	p.persist(id, snapshot)
	return true
}

// recoveryProbeFailed releases a probation slot after a transport/degraded
// failure without counting that failure as a graded empty response.
func (p *providerBreakers) recoveryProbeFailed(id string, now time.Time, reason string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	s := p.stats[id]
	if s == nil || !s.demoted {
		p.mu.Unlock()
		return
	}
	p.recoveryProbeFailedLocked(s, now, reason)
	snapshot := *s
	p.mu.Unlock()
	p.persist(id, snapshot)
}

func (p *providerBreakers) recoveryProbeFailedLocked(s *providerYieldStats, now time.Time, reason string) {
	s.probation = false
	s.decayDeadline = now.Add(p.demotionWindow)
	if strings.TrimSpace(reason) == "" {
		s.trigger = "recovery probe unavailable"
	} else {
		s.trigger = "recovery probe unavailable: " + strings.TrimSpace(reason)
	}
}

func (p *providerBreakers) demotion(id string) (bool, int64, int64) {
	if p == nil {
		return false, 0, 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.stats[id]
	if s == nil {
		return false, 0, 0
	}
	return s.demoted, s.routed, s.hits
}

func (p *providerBreakers) demotionDeadline(id string) time.Time {
	if p == nil {
		return time.Time{}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if s := p.stats[id]; s != nil {
		return s.decayDeadline
	}
	return time.Time{}
}

// withheldReason explains why automatic routing dropped a provider before
// fan-out. It mirrors the status surface's demotion reason so an ordinary query
// response can attribute a withheld provider instead of silently omitting it.
func (p *providerBreakers) withheldReason(id string) string {
	if p == nil {
		return "not eligible for automatic routing"
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.stats[id]
	if s == nil {
		return "not eligible for automatic routing"
	}
	reason := fmt.Sprintf("demoted from automatic routing after %d successful empty route(s) (window routed=%d, hits=%d)",
		s.emptyStreak, s.routed, s.hits)
	if s.probation {
		reason += "; recovery probe in flight"
	}
	if !s.decayDeadline.IsZero() {
		reason += fmt.Sprintf("; decay deadline=%s", s.decayDeadline.Format(time.RFC3339))
	}
	if s.trigger != "" {
		reason += "; trigger=" + s.trigger
	}
	return reason
}

func (p *providerBreakers) state(id string) *providerYieldStats {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if stats := p.stats[id]; stats != nil {
		copy := *stats
		return &copy
	}
	return nil
}

// states returns every persisted accounting key, including scope-derived
// keys that are not registry leaves. Status uses this to keep historical
// accounting visible instead of silently dropping it.
func (p *providerBreakers) states() map[string]providerYieldStats {
	out := make(map[string]providerYieldStats)
	if p == nil {
		return out
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, stats := range p.stats {
		if stats != nil {
			out[id] = *stats
		}
	}
	return out
}

func (p *providerBreakers) openImmediately(id string, now time.Time) {
	if b := p.breaker(id); b != nil {
		b.openImmediately(now)
	}
}

// repromote clears only the graded-empty demotion evidence. Transport breaker
// state is intentionally untouched: an operator may restore a useful corpus
// to automatic routing without pretending its endpoint is reachable.
func (p *providerBreakers) repromote(id string, now time.Time) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	stats, ok := p.stats[id]
	if ok {
		stats.demoted = false
		stats.probation = false
		stats.routed = 0
		stats.hits = 0
		stats.emptyStreak = 0
		stats.decayDeadline = time.Time{}
		stats.trigger = "operator repromotion at " + now.UTC().Format(time.RFC3339)
		copy := *stats
		p.mu.Unlock()
		p.persist(id, copy)
		return true
	}
	p.mu.Unlock()
	return false
}

func isScenarioNotRunning(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "not running") || strings.Contains(s, "stopped") || strings.Contains(s, "scenario unavailable")
}

func (p *providerBreakers) status(id string, now time.Time) (bool, string) {
	b := p.breaker(id)
	if b == nil {
		return false, ""
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.open {
		return false, ""
	}
	if now.Sub(b.openedAt) >= b.cooldown {
		return true, "provider circuit recovery probe is due"
	}
	return true, fmt.Sprintf("provider circuit open after %d consecutive failure(s); retry after %s", b.failures, b.openedAt.Add(b.cooldown).Format(time.RFC3339))
}
