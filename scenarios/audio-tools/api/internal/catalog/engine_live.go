package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"audio-tools/internal/controlplane"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
)

type observedWorker struct {
	pid                                  int
	artifact, modelDigest, runtimeDigest string
}

// ControlPlaneRun is the narrow command seam used by the bounded live
// resolver. The concrete control-plane client owns binary discovery. The
// resolver may invoke it concurrently for independent inventory probes.
type ControlPlaneRun func(context.Context, ...string) ([]byte, error)

// LiveResolver caches control-plane observations so engine selection does not
// shell once per request. A start/stop lifecycle event can invalidate it.
type LiveResolver struct {
	run       ControlPlaneRun
	ttl       time.Duration
	available func(context.Context, string) bool

	mu         sync.Mutex
	checked    time.Time
	facts      map[string]EngineFacts
	refreshing bool
	revision   uint64
}

const (
	staleInventoryMaxAge    = 2
	staleLivenessBudget     = 500 * time.Millisecond
	backgroundRefreshBudget = 11 * time.Second
)

func NewLiveResolver(run ControlPlaneRun, ttl time.Duration) *LiveResolver {
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	return &LiveResolver{run: run, ttl: ttl}
}

// SetAvailability adds the provider-owned liveness signal to the control-plane
// facts. It is optional so registry tests remain independent of live services.
func (r *LiveResolver) SetAvailability(fn func(context.Context, string) bool) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.available = fn
	r.checked = time.Time{}
	r.facts = nil
	r.revision++
	r.mu.Unlock()
}

func (r *LiveResolver) Invalidate() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.checked = time.Time{}
	r.facts = nil
	r.revision++
	r.mu.Unlock()
}

func (r *LiveResolver) Resolve(ctx context.Context, registry *EngineRegistry) (Resolution, error) {
	return r.resolve(ctx, registry, true)
}

// ResolveForAdmission never waits for a cold control-plane inventory read.
// Managed engines require a fresh or bounded stale inventory snapshot.
// Explicit attachments use bounded provider liveness.
func (r *LiveResolver) ResolveForAdmission(ctx context.Context, registry *EngineRegistry) (Resolution, error) {
	return r.resolve(ctx, registry, false)
}

// ResolveCached combines the bounded inventory snapshot with serviceability
// supplied by the caller. It never probes the control plane or mutates the cache.
func (r *LiveResolver) ResolveCached(registry *EngineRegistry, serviceable func(string) bool) (Resolution, bool) {
	if r == nil || registry == nil || serviceable == nil {
		return Resolution{}, false
	}
	r.mu.Lock()
	facts := cloneFacts(r.facts)
	age := time.Since(r.checked)
	r.mu.Unlock()
	if facts == nil || age > staleInventoryMaxAge*r.ttl {
		return Resolution{}, false
	}
	for _, engine := range registry.Engines() {
		if canProbeProvider(engine, facts) {
			applyProviderLiveness(facts, engine, serviceable(engine.ID))
		}
	}
	resolution, _ := registry.ResolveFacts(facts)
	return resolution, true
}

// StartInventoryRefresh keeps managed engine facts current even when no
// requests arrive. The caller owns the service lifetime through ctx.
func (r *LiveResolver) StartInventoryRefresh(ctx context.Context, registry *EngineRegistry) {
	if r == nil || r.run == nil || ctx == nil || registry == nil || ctx.Err() != nil {
		return
	}
	hasManagedEngine := false
	for _, engine := range registry.Engines() {
		if engine.Kind == EngineKindLocalResource && engine.Resource != "" && !engine.AttachOnly {
			hasManagedEngine = true
			break
		}
	}
	if !hasManagedEngine {
		return
	}
	go func() {
		ticker := time.NewTicker(max(r.ttl/2, time.Nanosecond))
		defer ticker.Stop()
		for {
			r.startRefresh(ctx, registry)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func (r *LiveResolver) resolve(ctx context.Context, registry *EngineRegistry, allowColdProbe bool) (Resolution, error) {
	if registry == nil {
		return Resolution{}, fmt.Errorf("sttengine: registry is nil")
	}
	if ctx == nil {
		return Resolution{}, fmt.Errorf("sttengine: request context is nil")
	}
	if r == nil {
		if !allowColdProbe {
			return registry.ResolveFacts(expiredInventoryFacts(registry))
		}
		facts, err := (*LiveResolver)(nil).observe(ctx, registry)
		resolution, resolveErr := registry.ResolveFacts(facts)
		if resolveErr != nil && err != nil {
			return resolution, err
		}
		return resolution, resolveErr
	}

	now := time.Now()
	r.mu.Lock()
	cached := cloneFacts(r.facts)
	age := now.Sub(r.checked)
	revision := r.revision
	fresh := cached != nil && age < r.ttl
	canUseStale := cached != nil && !fresh && age <= time.Duration(staleInventoryMaxAge)*r.ttl && r.available != nil
	r.mu.Unlock()

	var facts map[string]EngineFacts
	var err error
	switch {
	case fresh:
		facts = r.refreshLiveness(ctx, registry, cached, false)
	case canUseStale:
		r.refreshAsync(ctx, registry)
		facts = r.refreshLiveness(ctx, registry, cached, false)
	case cached != nil:
		// An over-age snapshot cannot prove that host policy and resource
		// installation facts still apply. Do not turn that uncertainty into a
		// synchronous control-plane wait. Refresh asynchronously; retain only
		// last-known serviceable managed engines whose provider liveness is
		// confirmed right now, mark the choice degraded, and never let an
		// attach-only fallback silently outrank a still-live managed engine.
		// Without a provider liveness signal, fail closed as before.
		r.refreshAsync(ctx, registry)
		if r.currentAvailability() != nil {
			facts = r.refreshLiveness(ctx, registry, staleInventoryFacts(registry, cached), false)
		} else {
			facts = r.refreshLiveness(ctx, registry, expiredInventoryFacts(registry), true)
		}
	default:
		if !allowColdProbe {
			r.refreshAsync(ctx, registry)
			facts = r.refreshLiveness(ctx, registry, expiredInventoryFacts(registry), true)
			break
		}
		facts, err = r.observe(ctx, registry)
		if err == nil {
			r.mu.Lock()
			if revision == r.revision {
				r.facts = cloneFacts(facts)
				r.checked = time.Now()
			}
			r.mu.Unlock()
		}
	}
	resolution, resolveErr := registry.ResolveFacts(facts)
	if resolveErr != nil && err != nil {
		return resolution, err
	}
	return resolution, resolveErr
}

func expiredInventoryFacts(registry *EngineRegistry) map[string]EngineFacts {
	facts := make(map[string]EngineFacts, len(registry.Engines()))
	for _, engine := range registry.Engines() {
		if engine.Kind == EngineKindLocalResource {
			facts[engine.ID] = EngineFacts{
				ServiceabilityObserved: true,
				Serviceable:            false,
				SignalUnavailable:      true,
				Reason:                 "control-plane inventory unavailable or exceeded freshness bound",
			}
			continue
		}
		facts[engine.ID] = EngineFacts{PlatformSupported: true, Installed: true, Running: true, Healthy: true, WorkloadCapable: true, Reason: "non-local engine is request-gated"}
	}
	return facts
}

// staleInventoryFacts keeps an over-age snapshot's last-known serviceable
// managed engines eligible for a degraded, provider-liveness-confirmed
// selection. Attach-only engines and previously unhealthy managed engines
// retain the fail-closed expired facts, so a stale managed fact can only
// survive when the provider confirms it is live right now.
func staleInventoryFacts(registry *EngineRegistry, cached map[string]EngineFacts) map[string]EngineFacts {
	facts := expiredInventoryFacts(registry)
	if cached == nil {
		return facts
	}
	for _, engine := range registry.Engines() {
		if engine.Kind != EngineKindLocalResource || engine.AttachOnly {
			continue
		}
		previous, ok := cached[engine.ID]
		if !ok || !lastKnownServiceable(previous) {
			continue
		}
		previous.ServiceabilityObserved = true
		previous.Serviceable = true
		previous.SignalUnavailable = true
		previous.Attached = false
		previous.Reason = "control-plane inventory exceeded freshness bound; last-known serviceable, confirming provider liveness"
		facts[engine.ID] = previous
	}
	return facts
}

func lastKnownServiceable(fact EngineFacts) bool {
	if !fact.PlatformSupported {
		return false
	}
	if fact.ServiceabilityObserved {
		return fact.Serviceable
	}
	return !fact.SignalUnavailable && fact.Installed && fact.Running && fact.Healthy
}

// refreshLiveness updates a request-owned snapshot. With no current inventory,
// only an explicit attachment can establish serviceability.
func (r *LiveResolver) refreshLiveness(ctx context.Context, registry *EngineRegistry, snapshot map[string]EngineFacts, attachmentsOnly bool) map[string]EngineFacts {
	available := r.currentAvailability()
	if available == nil {
		return snapshot
	}
	type liveness struct {
		engine      Engine
		serviceable bool
	}
	results := make(chan liveness, len(registry.Engines()))
	var wg sync.WaitGroup
	for _, engine := range registry.Engines() {
		if (attachmentsOnly && !engine.AttachOnly) || !canProbeProvider(engine, snapshot) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			probeCtx, cancel := context.WithTimeout(ctx, staleLivenessBudget)
			defer cancel()
			results <- liveness{engine: engine, serviceable: available(probeCtx, engine.ID)}
		}()
	}
	wg.Wait()
	close(results)
	for result := range results {
		applyProviderLiveness(snapshot, result.engine, result.serviceable)
	}
	return snapshot
}

func canProbeProvider(engine Engine, snapshot map[string]EngineFacts) bool {
	// Liveness alone supplies no platform or installation evidence for a
	// managed resource whose inventory failed.
	facts, observed := snapshot[engine.ID]
	return engine.Kind == EngineKindLocalResource && (engine.AttachOnly || (observed && (facts.PlatformSupported || !facts.SignalUnavailable)))
}

func applyProviderLiveness(snapshot map[string]EngineFacts, engine Engine, serviceable bool) {
	if engine.AttachOnly {
		snapshot[engine.ID] = attachmentFacts(engine, serviceable)
		return
	}
	facts := snapshot[engine.ID]
	facts.ServiceabilityObserved = true
	facts.Serviceable = serviceable
	facts.Running = serviceable
	facts.Healthy = serviceable
	if !serviceable {
		facts.Reason = "provider liveness unavailable; cached inventory not admitted"
	}
	snapshot[engine.ID] = facts
}

func attachmentFacts(engine Engine, serviceable bool) EngineFacts {
	reason := "configured attachment did not confirm provider liveness"
	if serviceable {
		reason = "provider liveness confirmed for externally managed endpoint"
	}
	return EngineFacts{
		PlatformSupported: true, ServiceabilityObserved: true, Serviceable: serviceable,
		Running: serviceable, Healthy: serviceable, Attached: serviceable,
		WorkloadCapable: len(engine.Strategies) > 0, Reason: reason,
	}
}

// refreshAsync coalesces expired-inventory refreshes. A bounded control-plane
// probe can therefore update the shared snapshot without blocking a resident
// model's next interactive admission.
func (r *LiveResolver) refreshAsync(parent context.Context, registry *EngineRegistry) {
	if parent == nil || parent.Err() != nil {
		return
	}
	// Request-triggered refreshes survive the request while keeping its
	// diagnostic values. The probe itself still has a fixed deadline.
	r.startRefresh(context.WithoutCancel(parent), registry)
}

func (r *LiveResolver) startRefresh(parent context.Context, registry *EngineRegistry) {
	if parent.Err() != nil {
		return
	}
	r.mu.Lock()
	if r.refreshing {
		r.mu.Unlock()
		return
	}
	r.refreshing = true
	revision := r.revision
	r.mu.Unlock()
	go func() {
		defer func() {
			r.mu.Lock()
			r.refreshing = false
			r.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(parent, backgroundRefreshBudget)
		defer cancel()
		facts, err := r.observe(ctx, registry)
		if err != nil {
			return
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if revision != r.revision || parent.Err() != nil {
			return
		}
		r.facts = cloneFacts(facts)
		r.checked = time.Now()
	}()
}

func (r *LiveResolver) observe(ctx context.Context, registry *EngineRegistry) (map[string]EngineFacts, error) {
	if r == nil || r.run == nil {
		facts := make(map[string]EngineFacts, len(registry.Engines()))
		for _, engine := range registry.Engines() {
			facts[engine.ID] = EngineFacts{SignalUnavailable: true, Reason: "control-plane unavailable"}
		}
		if r != nil {
			facts = r.refreshLiveness(ctx, registry, facts, true)
		}
		return facts, fmt.Errorf("sttengine: control-plane unavailable")
	}
	facts := make(map[string]EngineFacts, len(registry.Engines()))
	available := r.currentAvailability()
	runProbe := func(args ...string) ([]byte, error) {
		probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		return r.run(probeCtx, args...)
	}
	// Resource status and acceleration probes are independent. Run them
	// concurrently under the same per-probe bound so a cold engine inventory
	// costs at most one probe budget per engine.
	type observation struct {
		id    string
		facts EngineFacts
		err   error
	}
	observations := make(chan observation, len(registry.Engines()))
	var wg sync.WaitGroup
	for _, engine := range registry.Engines() {
		if engine.Kind != EngineKindLocalResource || strings.TrimSpace(engine.Resource) == "" {
			facts[engine.ID] = EngineFacts{PlatformSupported: true, Installed: true, Running: true, Healthy: true, WorkloadCapable: true, Reason: "non-local engine is request-gated"}
			continue
		}
		engine := engine
		wg.Add(1)
		go func() {
			defer wg.Done()
			if engine.AttachOnly && available != nil {
				probeCtx, cancel := context.WithTimeout(ctx, staleLivenessBudget)
				defer cancel()
				observations <- observation{id: engine.ID, facts: attachmentFacts(engine, available(probeCtx, engine.ID))}
				return
			}
			type probeResult struct {
				body []byte
				err  error
			}
			statusResult := make(chan probeResult, 1)
			accelerationResult := make(chan probeResult, 1)
			go func() {
				body, err := runProbe("resource", "status", engine.Resource, "--json")
				statusResult <- probeResult{body: body, err: err}
			}()
			go func() {
				body, err := runProbe("resource", "acceleration", "explain", engine.Resource, "--json")
				accelerationResult <- probeResult{body: body, err: err}
			}()
			statusProbe := <-statusResult
			accelerationProbe := <-accelerationResult
			if statusProbe.err != nil {
				observations <- observation{id: engine.ID, facts: EngineFacts{SignalUnavailable: true, Reason: "control-plane status unavailable"}, err: statusProbe.err}
				return
			}
			var s controlplane.ResourceStatus
			if err := json.Unmarshal(statusProbe.body, &s); err != nil {
				observations <- observation{id: engine.ID, facts: EngineFacts{SignalUnavailable: true, Reason: "control-plane status malformed"}, err: err}
				return
			}
			// Attach-only mode: the provider's own health probe is the
			// serviceability truth when lifecycle ownership is external. A
			// manually started (or externally managed) resource can be healthy
			// even though the control plane never installed or started it; a
			// control-plane "unsupported" platform verdict is about the managed
			// artifact, not about a server the operator deliberately attached.
			attached := false
			if available != nil {
				livenessCtx, cancel := context.WithTimeout(ctx, staleLivenessBudget)
				serviceable := available(livenessCtx, engine.ID)
				cancel()
				if serviceable {
					if !s.Installed || !s.Running || !s.Healthy {
						s.Installed, s.Running, s.Healthy = true, true, true
						attached = true
					}
				} else {
					s.Running = false
					s.Healthy = false
				}
			}
			observedMode := strings.TrimSpace(s.Resource.ObservedMode)
			accelerated := observedMode != "" && observedMode != "cpu"
			signalUnavailable := false
			accel, accelErr := accelerationProbe.body, accelerationProbe.err
			if accelErr == nil {
				var a struct {
					Selected  string `json:"selected"`
					Placement struct {
						State    string `json:"state"`
						Observed string `json:"observed"`
					} `json:"placement"`
				}
				if json.Unmarshal(accel, &a) == nil {
					accelerated = a.Placement.State == "ok" && a.Selected != "" && a.Selected != "cpu"
					explicitPlacement := strings.TrimSpace(a.Placement.Observed)
					if observedMode == "" || observedMode == "not_evaluated" {
						observedMode = explicitPlacement
					} else if explicitPlacement != "" && observedMode != explicitPlacement {
						observedMode = ""
					}
				} else {
					signalUnavailable = true
				}
			} else {
				signalUnavailable = true
			}
			statusCode := s.Code()
			platformSupported := statusCode != "unsupported_platform"
			reason := fmt.Sprintf("control-plane resource status: status_code=%s observed_mode=%s", statusCode, s.Resource.ObservedMode)
			if attached {
				platformSupported = true
				reason = "attached: provider health confirmed; lifecycle ownership is external (" + reason + ")"
			}
			var worker observedWorker
			if s.Resource.Serving && s.Healthy && !attached {
				raw := s.Resource.Raw
				worker = observedWorker{raw.PID, raw.SelectedData.Name, raw.SelectedData.SHA256, raw.ArtifactSHA256}
			}
			observations <- observation{id: engine.ID, facts: EngineFacts{
				worker:            worker,
				PlatformSupported: platformSupported,
				Installed:         s.Installed, Running: s.Running, Healthy: s.Healthy,
				WorkloadCapable:   len(engine.Strategies) > 0,
				Accelerated:       accelerated,
				ObservedMode:      observedMode,
				Attached:          attached,
				SignalUnavailable: signalUnavailable,
				Reason:            reason,
			}}
		}()
	}
	wg.Wait()
	close(observations)
	var firstErr error
	var managedObserved bool
	for result := range observations {
		facts[result.id] = result.facts
		if firstErr == nil && result.err != nil {
			firstErr = result.err
		}
		if result.err == nil && !registry.byID[result.id].AttachOnly {
			managedObserved = true
		}
	}
	// An optional resource can fail independently. Cache the proven inventory
	// and preserve the failed candidate's rejection in that same snapshot.
	if managedObserved {
		return facts, nil
	}
	return facts, firstErr
}

func cloneFacts(in map[string]EngineFacts) map[string]EngineFacts {
	if in == nil {
		return nil
	}
	out := make(map[string]EngineFacts, len(in))
	for id, facts := range in {
		out[id] = facts
	}
	return out
}

func (r *LiveResolver) currentAvailability() func(context.Context, string) bool {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.available
}

// ObservedDeviceClass reads the most recent placement for a single engine.
// Cold, stale or conflicting inventory cannot establish a GPU result.
func (r *LiveResolver) ObservedDeviceClass(engineID string) string {
	return r.recentEngine(engineID).deviceClass()
}

// WhisperPlacement reports a device only if the worker observed by the
// control plane is the one that returned the verified transcript.
func (r *LiveResolver) WhisperPlacement(engineID string, identity activityedge.WhisperInferenceIdentity) (class, mode string) {
	f := r.recentEngine(engineID)
	if identity.OwnerPID <= 1 || identity.Generation == "" || identity.SelectedModelArtifact == "" ||
		identity.SelectedModelSHA256 == "" || identity.RuntimeSHA256 == "" || f.SignalUnavailable ||
		f.worker != (observedWorker{identity.OwnerPID, identity.SelectedModelArtifact, identity.SelectedModelSHA256, identity.RuntimeSHA256}) {
		return "unobserved", ""
	}
	if class = f.deviceClass(); class == "unobserved" {
		return class, ""
	}
	return class, f.ObservedMode
}

func (r *LiveResolver) recentEngine(engineID string) EngineFacts {
	if r == nil {
		return EngineFacts{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	f, ok := r.facts[engineID]
	if !ok || !f.Running || time.Since(r.checked) > r.ttl {
		return EngineFacts{}
	}
	return f
}

func (f EngineFacts) deviceClass() string {
	switch f.ObservedMode {
	case "cpu":
		return "cpu"
	case "cuda", "vulkan", "metal", "rocm":
		if f.Accelerated && !f.SignalUnavailable {
			return "gpu"
		}
	}
	return "unobserved"
}
