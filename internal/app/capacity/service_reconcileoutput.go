package capacity

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"

	engine "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/repocontractmeta"
)

// ReconcileOutput is the reconciliation finding set plus the exact process
// census it was derived from. Consumers must use Inventory.Complete rather
// than interpreting an empty finding set as proof that a device is idle.
type ReconcileOutput struct {
	Findings  []engine.Finding `json:"findings"`
	Inventory ProcessInventory `json:"process_inventory"`
}

// ProcessInventory preserves sensor health, owner attribution, and device
// accounting separately. A valid process table alone is not a complete
// owner-attributed inventory if a process has no owner or device memory is
// left unexplained.
type ProcessInventory struct {
	Status                   string                 `json:"status"`
	ObservedAt               string                 `json:"observed_at,omitempty"`
	Complete                 bool                   `json:"complete"`
	OwnerAttributionComplete bool                   `json:"owner_attribution_complete"`
	DeviceAccountingComplete bool                   `json:"device_accounting_complete"`
	Processes                []ObservedGPUProcess   `json:"processes"`
	Devices                  []GPUProcessAccounting `json:"devices"`
	Warnings                 []string               `json:"warnings,omitempty"`
}

type ObservedGPUProcess struct {
	GPUIndex    int    `json:"gpu_index"`
	PID         int    `json:"pid"`
	ProcessName string `json:"process_name"`
	UsedBytes   uint64 `json:"used_bytes"`
	OwnerKind   string `json:"owner_kind,omitempty"`
	OwnerID     string `json:"owner_id"`
	Attribution string `json:"attribution"`
}

type GPUProcessAccounting struct {
	GPUIndex                int    `json:"gpu_index"`
	DeviceUsedBytes         uint64 `json:"device_used_bytes"`
	ObservedProcessBytes    uint64 `json:"observed_process_bytes"`
	UnattributedDeviceBytes int64  `json:"unattributed_device_bytes"`
	ProcessCount            int    `json:"process_count"`
}

// Reconcile classifies observed GPU consumers against the ledger.
func (s Service) Reconcile(ctx context.Context) (ReconcileOutput, error) {
	store, err := s.openStore(ctx)
	if err != nil {
		return ReconcileOutput{}, err
	}
	defer store.Close()
	policy, err := store.GetPolicy(ctx)
	if err != nil {
		return ReconcileOutput{}, err
	}
	snapshot, err := s.source().Snapshot(ctx)
	if err != nil {
		return ReconcileOutput{}, fmt.Errorf("capacity sensing unavailable: %w", err)
	}
	inventory := buildProcessInventory(ctx, snapshot, s.attributor())
	// Opportunistic, debounced sweep (§8.6) reusing the snapshot we just took, so
	// reconcile classifies against presence-refreshed/expired claims rather than a
	// ledger that still lists a dead resident. Best-effort on a cursor-backed store.
	if cursor, ok := any(store).(engine.SweepCursorStore); ok {
		_, _, _ = engine.SweepIfDue(ctx, cursor, snapshot, s.attributor(), policy, s.now())
	}
	ledger, err := store.ListClaims(ctx, engine.ClaimFilter{Statuses: engine.ActiveClaimStatuses()})
	if err != nil {
		return ReconcileOutput{}, err
	}
	findings := engine.Reconcile(ctx, snapshot, ledger, s.attributor(), policy)
	// A declaration without a claim is actionable only when its resource is
	// actually resident. Installed-but-stopped resources cannot hold VRAM and
	// must not create a permanent warning; observed-but-unclaimed residents are
	// already covered by the adoption/reconcile path above.
	observedResources := make(map[string]bool)
	attr := s.attributor()
	for _, proc := range snapshot.GPUProcesses {
		if int64(proc.UsedBytes) < policy.TrackingThreshold {
			continue
		}
		attribution := attr.Attribute(ctx, proc.PID)
		for _, owner := range []string{
			attribution.OwnerID,
			engine.NormalizeOwnerName(attribution.ContainerName),
			engine.NormalizeProcessOwner(proc.ProcessName),
		} {
			if owner = strings.TrimSpace(owner); owner != "" && owner != engine.OwnerUnknown {
				observedResources[owner] = true
			}
		}
	}
	declared, err := engine.DeclaredGPUWithoutClaimFindings(s.sourceRoot(), ledger, func(resource string) bool {
		return s.resourceInstalled(resource) && observedResources[resource]
	})
	if err != nil {
		return ReconcileOutput{}, err
	}
	findings = append(findings, declared...)
	return ReconcileOutput{Findings: findings, Inventory: inventory}, nil
}

func buildProcessInventory(ctx context.Context, snapshot hostinventory.Snapshot, attributor engine.Attributor) ProcessInventory {
	status := strings.TrimSpace(snapshot.ProbeStatuses["nvidia_gpu_processes"])
	if status == "" {
		status = "unknown"
	}
	out := ProcessInventory{Status: status, Processes: []ObservedGPUProcess{}, Devices: []GPUProcessAccounting{}}
	if provenance, ok := snapshot.FieldProvenance["gpu_processes"]; ok && !provenance.ObservedAt.IsZero() {
		out.ObservedAt = provenance.ObservedAt.UTC().Format(time.RFC3339Nano)
	}
	allOwnersKnown := true
	accounted := map[int]uint64{}
	processCounts := map[int]int{}
	for _, process := range snapshot.GPUProcesses {
		attribution := engine.Attribution{OwnerID: engine.OwnerUnknown}
		if attributor != nil {
			attribution = attributor.Attribute(ctx, process.PID)
		}
		ownerID := strings.TrimSpace(attribution.OwnerID)
		method := "control-plane"
		if ownerID == "" || ownerID == engine.OwnerUnknown {
			ownerID = engine.NormalizeProcessOwner(process.ProcessName)
			if ownerID != "" {
				attribution.OwnerKind = engine.OwnerKindResource
				method = "process-name"
			} else {
				ownerID = engine.OwnerUnknown
				method = "unattributed"
			}
		}
		if ownerID == engine.OwnerUnknown {
			allOwnersKnown = false
		}
		out.Processes = append(out.Processes, ObservedGPUProcess{
			GPUIndex: process.GPUIndex, PID: process.PID, ProcessName: process.ProcessName,
			UsedBytes: process.UsedBytes, OwnerKind: attribution.OwnerKind,
			OwnerID: ownerID, Attribution: method,
		})
		accounted[process.GPUIndex] += process.UsedBytes
		processCounts[process.GPUIndex]++
	}
	deviceAccountingComplete := true
	for _, gpu := range snapshot.GPUs {
		observed := accounted[gpu.Index]
		residual := int64(gpu.VRAMUsedBytes) - int64(observed)
		if residual != 0 {
			deviceAccountingComplete = false
		}
		out.Devices = append(out.Devices, GPUProcessAccounting{
			GPUIndex: gpu.Index, DeviceUsedBytes: gpu.VRAMUsedBytes,
			ObservedProcessBytes: observed, UnattributedDeviceBytes: residual,
			ProcessCount: processCounts[gpu.Index],
		})
	}
	out.OwnerAttributionComplete = status == "ok" && allOwnersKnown
	out.DeviceAccountingComplete = status == "ok" && deviceAccountingComplete
	out.Complete = out.OwnerAttributionComplete && out.DeviceAccountingComplete
	for _, warning := range snapshot.Warnings {
		if strings.Contains(strings.ToLower(warning), "pmon") || strings.Contains(strings.ToLower(warning), "gpu process inventory") {
			out.Warnings = append(out.Warnings, warning)
		}
	}
	return out
}

// SweepView is the JSON/text projection of one swept claim.
type SweepView struct {
	ClaimID string `json:"claim_id"`
	OwnerID string `json:"owner_id"`
	Status  string `json:"status"`
}

// SweepOutput reports the presence-driven sweep result.
type SweepOutput struct {
	Deferred  engine.ExpiryExclusions `json:"deferred,omitempty"`
	Refreshed []SweepView             `json:"refreshed"`
	Expired   []SweepView             `json:"expired"`
	Adopted   []SweepView             `json:"adopted,omitempty"`
	// IdleUnloadCandidates are claims idle beyond their idle_unload_ttl that the
	// broker WOULD autonomously unload (advisory). The CLI sweep verb only reports
	// them — actuation happens solely in the always-on maintenance pass under
	// enforce=on. Empty unless a resource declares idle_unload_ttl (or the
	// default_idle_unload_ttl lever is set).
	IdleUnloadCandidates []SweepView `json:"idle_unload_candidates,omitempty"`
}

// Sweep runs the resident-claim heartbeat driver: it renews the heartbeat of
// active non-op claims whose owner is still observed holding GPU memory, then
// expires every active claim whose deadline lapsed with no observed owner. This
// is the engine-gap closer for resident model-server containers that cannot
// heartbeat themselves. It mutates the ledger but never enforces.
func (s Service) Sweep(ctx context.Context) (SweepOutput, error) {
	store, err := s.openStore(ctx)
	if err != nil {
		return SweepOutput{}, err
	}
	defer store.Close()
	policy, err := store.GetPolicy(ctx)
	if err != nil {
		return SweepOutput{}, err
	}
	snapshot, err := s.source().Snapshot(ctx)
	if err != nil {
		return SweepOutput{}, fmt.Errorf("capacity sensing unavailable: %w", err)
	}
	now := s.now()
	result, err := engine.SweepWithFootprints(ctx, store, snapshot, s.attributor(), policy, now, s.footprintResolver(ctx))
	if err != nil {
		return SweepOutput{}, err
	}
	out := SweepOutput{
		Deferred:  result.Deferred,
		Refreshed: make([]SweepView, 0, len(result.Refreshed)),
		Expired:   make([]SweepView, 0, len(result.Expired)),
	}
	for _, c := range result.Refreshed {
		out.Refreshed = append(out.Refreshed, SweepView{ClaimID: c.ClaimID, OwnerID: c.OwnerID, Status: c.Status})
	}
	for _, c := range result.Expired {
		out.Expired = append(out.Expired, SweepView{ClaimID: c.ClaimID, OwnerID: c.OwnerID, Status: c.Status})
	}
	// Claim-on-observe adoption (§Phase 6): adopt declared-but-unclaimed residents
	// into the ledger from their resource.json capacity block (idempotent,
	// declared-only, advisory-safe). Skipped when no source root resolves.
	if root := s.sourceRoot(); root != "" {
		loadSpec := func(name string) (engine.ResourceClaimSpec, bool, error) {
			return engine.LoadResourceClaimSpec(root, name)
		}
		if adopted, adoptErr := engine.AdoptObservedResidents(ctx, store, snapshot, s.attributor(), policy, loadSpec, now); adoptErr == nil {
			for _, c := range adopted {
				out.Adopted = append(out.Adopted, SweepView{ClaimID: c.ClaimID, OwnerID: c.OwnerID, Status: c.Status})
			}
		}
	}
	// Advisory idle-unload candidates (§Phase 3): report (never actuate) which
	// active claims are idle beyond their idle_unload_ttl. PlanIdleUnload is a pure
	// planner; the CLI verb only surfaces the would-unload — actuation lives in the
	// always-on maintenance pass under enforce=on.
	if active, listErr := store.ListClaims(ctx, engine.ClaimFilter{Statuses: engine.ActiveClaimStatuses()}); listErr == nil {
		for _, a := range engine.PlanIdleUnload(active, policy, now).Actions {
			out.IdleUnloadCandidates = append(out.IdleUnloadCandidates, SweepView{ClaimID: a.ClaimID, OwnerID: a.OwnerID, Status: a.ToStep})
		}
	}
	return out, nil
}

func (s Service) footprintResolver(ctx context.Context) engine.FootprintResolver {
	root := s.sourceRoot()
	if root == "" {
		return nil
	}
	doc, stateErr := operatorstate.New(operatorstate.Config{RepoRoot: root}).Load(ctx)
	return func(claim engine.CapacityClaim) (engine.FootprintIdentity, error) {
		resourceManifest, err := manifestpkg.Load(manifestpkg.DefaultPath(root, claim.OwnerID))
		if err != nil {
			return engine.FootprintIdentity{}, err
		}
		rung := "dynamic"
		seed := claim.AmountBytes
		if claim.DegradeProfile != nil {
			for _, step := range claim.DegradeProfile.Steps {
				if step.AmountBytes == claim.AmountBytes {
					rung, seed = step.Label, step.AmountBytes
					break
				}
			}
		}
		values := make(map[string]any)
		if stateErr == nil {
			if choice, ok := doc.Resources[claim.OwnerID]; ok && choice.Capacity != nil {
				values = choice.Capacity.Tunables
			}
		}
		if resourceManifest.Acceleration == nil {
			return engine.FootprintIdentity{}, fmt.Errorf("resource %q has no acceleration declaration", claim.OwnerID)
		}
		parts := make([]string, 0, len(resourceManifest.Acceleration.Capacity.Tunables))
		for _, tunable := range resourceManifest.Acceleration.Capacity.Tunables {
			if !tunable.EffectiveScalesFootprint() {
				continue
			}
			value := tunable.Default
			if override, ok := values[tunable.Name]; ok {
				if err := tunable.ValidateValue(override); err != nil {
					return engine.FootprintIdentity{}, err
				}
				value = override
			}
			parts = append(parts, fmt.Sprintf("%s=%v", tunable.Name, value))
		}
		sort.Strings(parts)
		gpu := 0
		if claim.GPUIndex != nil {
			gpu = *claim.GPUIndex
		}
		return engine.FootprintIdentity{
			Resource: claim.OwnerID, Rung: rung, TunablesKey: strings.Join(parts, ";"),
			GPUIndex: gpu, SeedBytes: seed,
		}, nil
	}
}

// RecommendRequest narrows the right-sizing scan.
type RecommendRequest struct {
	OwnerID string
}

// RecommendOutput is the advisory right-sizing suggestion set.
type RecommendOutput struct {
	Recommendations []engine.Recommendation `json:"recommendations"`
}

// Recommend compares active VRAM claims' declared reservations against their
// observed peaks and returns advisory right-sizing suggestions (§Phase 4). It
// never applies anything (contract C7) and stays silent for claims without
// enough observed data. It runs an opportunistic, debounced sweep first so the
// peaks it reads are fresh.
func (s Service) Recommend(ctx context.Context, req RecommendRequest) (RecommendOutput, error) {
	store, err := s.openStore(ctx)
	if err != nil {
		return RecommendOutput{}, err
	}
	defer store.Close()
	policy, err := store.GetPolicy(ctx)
	if err != nil {
		return RecommendOutput{}, err
	}
	// Best-effort fresh sample before reading peaks (cursor-backed + sensing only).
	_, _, _ = engine.MaybeSweepWithFootprints(ctx, store, s.source(), s.attributor(), policy, s.now, s.footprintResolver(ctx))
	filter := engine.ClaimFilter{OwnerID: req.OwnerID, Statuses: engine.ActiveClaimStatuses()}
	claims, err := store.ListClaims(ctx, filter)
	if err != nil {
		return RecommendOutput{}, err
	}
	footprintStore, ok := store.(engine.FootprintRepository)
	if !ok {
		return RecommendOutput{}, fmt.Errorf("capacity store does not support durable footprints")
	}
	footprints, err := footprintStore.ListFootprints(ctx, engine.FootprintFilter{})
	if err != nil {
		return RecommendOutput{}, err
	}
	return RecommendOutput{Recommendations: engine.RecommendWithFootprints(claims, footprints, policy, s.footprintResolver(ctx))}, nil
}

// GCOutput reports what terminal-claim GC pruned.
type GCOutput struct {
	Pruned         int    `json:"pruned"`
	Bytes          int64  `json:"bytes"`
	RetentionSpent string `json:"retention"`
}

// GC prunes terminal (released/expired/preempted) claims older than the
// terminal_retention lever. It is always safe — it frees no live capacity, only
// trimming dead history (plan §Phase 1). A retention of 0 disables GC.
func (s Service) GC(ctx context.Context) (GCOutput, error) {
	store, err := s.openStore(ctx)
	if err != nil {
		return GCOutput{}, err
	}
	defer store.Close()
	policy, err := store.GetPolicy(ctx)
	if err != nil {
		return GCOutput{}, err
	}
	out := GCOutput{RetentionSpent: policy.TerminalRetention.String()}
	if policy.TerminalRetention <= 0 {
		return out, nil
	}
	res, err := store.GCTerminalClaims(ctx, s.now().Add(-policy.TerminalRetention))
	if err != nil {
		return GCOutput{}, err
	}
	out.Pruned = res.Count
	out.Bytes = res.Bytes
	return out, nil
}

// PolicyEntry is one key/value lever for rendering.
type PolicyEntry struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// PolicyOutput is the full policy as ordered entries.
type PolicyOutput struct {
	Entries []PolicyEntry `json:"entries"`
}

// PolicyGet returns one key (when Key set) or all levers.
func (s Service) PolicyGet(ctx context.Context, key string) (PolicyOutput, error) {
	store, err := s.openStore(ctx)
	if err != nil {
		return PolicyOutput{}, err
	}
	defer store.Close()
	policy, err := store.GetPolicy(ctx)
	if err != nil {
		return PolicyOutput{}, err
	}
	return policyOutput(policy, key)
}

// PolicySet validates and persists one lever, returning the resulting policy.
func (s Service) PolicySet(ctx context.Context, key, value string) (PolicyOutput, error) {
	store, err := s.openStore(ctx)
	if err != nil {
		return PolicyOutput{}, err
	}
	defer store.Close()
	policy, err := store.SetPolicyKey(ctx, key, value)
	if err != nil {
		return PolicyOutput{}, err
	}
	return policyOutput(policy, "")
}

func policyOutput(policy engine.Policy, key string) (PolicyOutput, error) {
	if strings.TrimSpace(key) != "" {
		val, err := policy.Get(key)
		if err != nil {
			return PolicyOutput{}, err
		}
		return PolicyOutput{Entries: []PolicyEntry{{Key: key, Value: val}}}, nil
	}
	out := PolicyOutput{}
	for _, k := range engine.PolicyKeys {
		val, err := policy.Get(k)
		if err != nil {
			return PolicyOutput{}, err
		}
		out.Entries = append(out.Entries, PolicyEntry{Key: k, Value: val})
	}
	return out, nil
}

func envEnforce() string {
	return strings.TrimSpace(os.Getenv(engine.EnvEnforce))
}

// resourceInstalled reports whether a resource has anything on this host to
// hold a claim with. It is deliberately evidence-based rather than a
// configuration read: a resource listed as enabled but never installed still
// cannot reserve VRAM.
func (s Service) resourceInstalled(resource string) bool {
	root := strings.TrimSpace(s.sourceRoot())
	if root == "" || strings.TrimSpace(resource) == "" {
		return false
	}
	home, err := config.HomeDir()
	if err != nil {
		return true
	}
	// A managed-service resource stages its artifact in the per-user store; a
	// compose or docker resource keeps its declared data directory. Either is
	// evidence the resource exists here.
	for _, candidate := range []string{
		filepath.Join(home, repocontractmeta.ProjectConfigDir, "artifacts", resource),
		filepath.Join(root, "resources", resource, "data"),
	} {
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return true
		}
	}
	return false
}
