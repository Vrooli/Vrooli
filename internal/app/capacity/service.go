// Package capacity (import alias capacityapp) is the application service behind
// the `vrooli capacity` CLI group. It wires the internal/capacity engine
// (claim ledger + Decide + Reconcile) to typed request/response shapes the CLI
// parses and renders. The engine is imported as `engine`.
package capacity

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/buildinfo"
	engine "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/hostpressure"
	"github.com/vrooli/vrooli/internal/operatorstate"
)

// Store is the ledger surface the service needs (the engine's two repositories
// plus Close). It is an interface so tests inject an in-memory or temp store.
type Store interface {
	engine.ClaimRepository
	engine.PolicyRepository
	GCTerminalClaims(ctx context.Context, olderThan time.Time) (engine.GCResult, error)
	Close() error
}

type FootprintRequest struct {
	Action   string
	Resource string
	// Rung and TunablesKey narrow a reset to one row set; a nil TunablesKey
	// matches every tunables key.
	Rung        string
	TunablesKey *string
}

// DiskJobStore is the durable multi-filesystem lease surface used by the disk
// admission CLI and owner adapters. The capability is returned only on create
// and must be held by the job owner.
type DiskJobStore interface {
	ReserveDiskJob(context.Context, engine.DiskJobRequest) (engine.DiskJobReceipt, string, error)
	HeartbeatDiskJob(context.Context, string, string, int, string) error
	ObserveDiskJob(context.Context, string, string, int, string) (engine.DiskJobHeadroom, error)
	ExtendDiskJob(context.Context, string, string, int, string, []engine.DiskJobPath) (engine.DiskJobReceipt, error)
	SampleDiskJobPath(context.Context, string, string, int, string, string, string, string, bool, bool, int64, int64) (engine.DiskJobReceipt, error)
	CompleteDiskJob(context.Context, string, string, int, string) (engine.DiskJobReceipt, error)
	GetDiskJob(context.Context, string) (engine.DiskJobReceipt, error)
	ListDiskJobs(context.Context, bool) ([]engine.DiskJobReceipt, error)
	ListDiskHeadroom(context.Context) (engine.DiskHeadroomSnapshot, error)
	ReconcileDiskJob(context.Context, string, bool, bool) (engine.DiskJobReceipt, error)
	SettleLapsedDiskLeases(context.Context) ([]engine.DiskJobReceipt, error)
}

type DiskJobCredential struct {
	ID           string `json:"id"`
	Capability   string `json:"capability"`
	ProcessID    int    `json:"process_id"`
	ProcessStart string `json:"process_start"`
}

func (s Service) DiskJobReserve(ctx context.Context, req engine.DiskJobRequest) (engine.DiskJobReceipt, DiskJobCredential, error) {
	store, err := s.openStore(ctx)
	if err != nil {
		return engine.DiskJobReceipt{}, DiskJobCredential{}, err
	}
	defer store.Close()
	repo, ok := store.(DiskJobStore)
	if !ok {
		return engine.DiskJobReceipt{}, DiskJobCredential{}, fmt.Errorf("capacity store does not support disk jobs")
	}
	r, capability, err := repo.ReserveDiskJob(ctx, req)
	if err != nil {
		return engine.DiskJobReceipt{}, DiskJobCredential{}, err
	}
	return r, DiskJobCredential{ID: r.ID, Capability: capability, ProcessID: r.ProcessID, ProcessStart: r.ProcessStart}, nil
}

func (s Service) DiskJobHeartbeat(ctx context.Context, c DiskJobCredential) (engine.DiskJobReceipt, error) {
	store, err := s.openStore(ctx)
	if err != nil {
		return engine.DiskJobReceipt{}, err
	}
	defer store.Close()
	repo, ok := store.(DiskJobStore)
	if !ok {
		return engine.DiskJobReceipt{}, fmt.Errorf("capacity store does not support disk jobs")
	}
	if err := repo.HeartbeatDiskJob(ctx, c.ID, c.Capability, c.ProcessID, c.ProcessStart); err != nil {
		return engine.DiskJobReceipt{}, err
	}
	return repo.GetDiskJob(ctx, c.ID)
}

func (s Service) DiskJobObserve(ctx context.Context, c DiskJobCredential) (engine.DiskJobHeadroom, error) {
	store, err := s.openStore(ctx)
	if err != nil {
		return engine.DiskJobHeadroom{}, err
	}
	defer store.Close()
	repo, ok := store.(DiskJobStore)
	if !ok {
		return engine.DiskJobHeadroom{}, fmt.Errorf("capacity store does not support disk jobs")
	}
	return repo.ObserveDiskJob(ctx, c.ID, c.Capability, c.ProcessID, c.ProcessStart)
}

func (s Service) DiskJobExtend(ctx context.Context, c DiskJobCredential, paths []engine.DiskJobPath) (engine.DiskJobReceipt, error) {
	store, err := s.openStore(ctx)
	if err != nil {
		return engine.DiskJobReceipt{}, err
	}
	defer store.Close()
	repo, ok := store.(DiskJobStore)
	if !ok {
		return engine.DiskJobReceipt{}, fmt.Errorf("capacity store does not support disk jobs")
	}
	return repo.ExtendDiskJob(ctx, c.ID, c.Capability, c.ProcessID, c.ProcessStart, paths)
}

func (s Service) DiskJobSamplePath(ctx context.Context, c DiskJobCredential, path, dockerContainer, dockerDestination string, dockerUpperDir, dockerRootDir bool, bytes, largerPeakBytes int64) (engine.DiskJobReceipt, error) {
	store, err := s.openStore(ctx)
	if err != nil {
		return engine.DiskJobReceipt{}, err
	}
	defer store.Close()
	repo, ok := store.(DiskJobStore)
	if !ok {
		return engine.DiskJobReceipt{}, fmt.Errorf("capacity store does not support disk job path samples")
	}
	return repo.SampleDiskJobPath(ctx, c.ID, c.Capability, c.ProcessID, c.ProcessStart, path, dockerContainer, dockerDestination, dockerUpperDir, dockerRootDir, bytes, largerPeakBytes)
}

func (s Service) DiskJobComplete(ctx context.Context, c DiskJobCredential) (engine.DiskJobReceipt, error) {
	store, err := s.openStore(ctx)
	if err != nil {
		return engine.DiskJobReceipt{}, err
	}
	defer store.Close()
	repo, ok := store.(DiskJobStore)
	if !ok {
		return engine.DiskJobReceipt{}, fmt.Errorf("capacity store does not support disk jobs")
	}
	return repo.CompleteDiskJob(ctx, c.ID, c.Capability, c.ProcessID, c.ProcessStart)
}

func (s Service) DiskJobList(ctx context.Context, active bool) ([]engine.DiskJobReceipt, error) {
	store, err := s.openStore(ctx)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	repo, ok := store.(DiskJobStore)
	if !ok {
		return nil, fmt.Errorf("capacity store does not support disk jobs")
	}
	if active {
		// Active means counted by admission, and admission does not count a
		// lease past its heartbeat deadline. Settle those first so the listing
		// agrees with the ledger instead of showing dead reservations.
		if _, err := repo.SettleLapsedDiskLeases(ctx); err != nil {
			return nil, err
		}
	}
	return repo.ListDiskJobs(ctx, active)
}

// DiskHeadroom refreshes current filesystem capacity against all active
// reservations. Its result is observational and never an admission verdict.
func (s Service) DiskHeadroom(ctx context.Context) (engine.DiskHeadroomSnapshot, error) {
	store, err := s.openStore(ctx)
	if err != nil {
		return engine.DiskHeadroomSnapshot{}, err
	}
	defer store.Close()
	repo, ok := store.(DiskJobStore)
	if !ok {
		return engine.DiskHeadroomSnapshot{}, fmt.Errorf("capacity store does not support disk headroom observations")
	}
	return repo.ListDiskHeadroom(ctx)
}

func (s Service) DiskJobReconcile(ctx context.Context, id string, processStoppedVerified, cleanupVerified bool) (engine.DiskJobReceipt, error) {
	store, err := s.openStore(ctx)
	if err != nil {
		return engine.DiskJobReceipt{}, err
	}
	defer store.Close()
	repo, ok := store.(DiskJobStore)
	if !ok {
		return engine.DiskJobReceipt{}, fmt.Errorf("capacity store does not support disk jobs")
	}
	return repo.ReconcileDiskJob(ctx, id, processStoppedVerified, cleanupVerified)
}

type FootprintOutput struct {
	Footprints []FootprintView `json:"footprints,omitempty"`
	Reset      int64           `json:"reset,omitempty"`
	Resource   string          `json:"resource,omitempty"`
	Rung       string          `json:"rung,omitempty"`
	Action     string          `json:"action"`
}

// FootprintView is one footprint row as listed. SeedEqual marks a row whose
// peak is exactly its rung's declared amount: a seed an earlier version wrote,
// which sizing does not count as a measurement.
type FootprintView struct {
	engine.Footprint
	SeedEqual bool `json:"seed_equal,omitempty"`
	// Partial marks a row whose measurement may not cover the whole lease (an
	// operation's process tree): it never settles and can only raise.
	Partial bool `json:"partial,omitempty"`
}

type FitRequest struct {
	SimulatedVRAM     *int64
	SimulatedBackends []string
	SimulatedCompute  string
}

// Fit evaluates enabled resource declarations without requiring a running
// broker process. The ledger is optional input for durable measured footprints
// and the sizing levers; without it every rung is its declared amount.
func (s Service) Fit(ctx context.Context, req FitRequest) (engine.FitVerdict, error) {
	root := s.sourceRoot()
	if root == "" {
		return engine.FitVerdict{}, fmt.Errorf("capacity fit requires a Vrooli source root")
	}
	resources, err := engine.LoadDeclaredResources(root)
	if err != nil {
		return engine.FitVerdict{}, err
	}
	doc, err := s.operatorState(ctx, root)
	if err != nil {
		return engine.FitVerdict{}, fmt.Errorf("load operator state for capacity fit: %w", err)
	}
	snapshot, err := s.source().Snapshot(ctx)
	if err != nil {
		return engine.FitVerdict{}, fmt.Errorf("capacity sensing unavailable: %w", err)
	}
	hostSource := "measured"
	overrides := map[string]string{}
	if req.SimulatedVRAM != nil {
		overrides[hostinventory.FactAccelVRAMBytes] = strconv.FormatInt(*req.SimulatedVRAM, 10)
		hostSource = "simulated"
	}
	if len(req.SimulatedBackends) > 0 {
		overrides[hostinventory.FactAccelBackends] = strings.Join(req.SimulatedBackends, ",")
		overrides[hostinventory.FactAccelBackend] = req.SimulatedBackends[0]
		hostSource = "simulated"
	}
	if req.SimulatedCompute != "" {
		overrides[hostinventory.FactAccelCUDACompute] = req.SimulatedCompute
		overrides[hostinventory.FactGPUCUDACompute] = req.SimulatedCompute
		hostSource = "simulated"
	}
	if len(overrides) > 0 {
		snapshot = snapshot.WithAcceleratorFactOverrides(overrides)
	}
	facts := snapshot.AcceleratorFacts()
	vram, _ := strconv.ParseInt(facts[hostinventory.FactAccelVRAMBytes], 10, 64)
	machine := engine.FitMachine{
		VRAMBytes: vram, UsableBytes: vram,
		Backends: splitNonEmpty(facts[hostinventory.FactAccelBackends]),
		Compute:  facts[hostinventory.FactAccelCUDACompute],
	}
	posture := doc.CapacityPosture
	if posture == "" {
		posture = engine.CapacityPostureBalanced
	}
	var reserveOverride *int64
	if doc.Capacity != nil {
		reserveOverride = doc.Capacity.TransientHeadroomReserveBytes
	}
	state := engine.FitStateForPosture(posture, reserveOverride, doc.CapacityChoices())
	var footprints []engine.Footprint
	policy := engine.DefaultPolicy()
	if store, openErr := s.openStore(ctx); openErr == nil {
		if repo, ok := store.(engine.FootprintRepository); ok {
			footprints, _ = repo.ListFootprints(ctx, engine.FootprintFilter{})
		}
		if stored, policyErr := store.GetPolicy(ctx); policyErr == nil {
			policy = stored
		}
		_ = store.Close()
	}
	out := engine.Fit(machine, state, resources, footprints, policy)
	out.HostSource = hostSource
	return out, nil
}

func splitNonEmpty(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func (s Service) Footprint(ctx context.Context, req FootprintRequest) (FootprintOutput, error) {
	store, err := s.openStore(ctx)
	if err != nil {
		return FootprintOutput{}, err
	}
	defer store.Close()
	footprints, ok := store.(engine.FootprintRepository)
	if !ok {
		return FootprintOutput{}, fmt.Errorf("capacity store does not support durable footprints")
	}
	switch req.Action {
	case "list":
		rows, err := footprints.ListFootprints(ctx, engine.FootprintFilter{Resource: req.Resource})
		if err != nil {
			return FootprintOutput{}, err
		}
		// Declarations only mark seed-equal rows; an unreadable tree leaves
		// every row unmarked rather than failing the list.
		manifests, _ := engine.LoadDeclaredResources(s.sourceRoot())
		declared := engine.Sizer{Manifests: manifests}
		views := make([]FootprintView, 0, len(rows))
		for _, row := range rows {
			views = append(views, FootprintView{Footprint: row, SeedEqual: declared.SeedEqual(row), Partial: !engine.MeasuresCompletely(row.Rung)})
		}
		return FootprintOutput{Footprints: views, Resource: req.Resource, Action: req.Action}, nil
	case "reset":
		if strings.TrimSpace(req.Rung) == "" && req.TunablesKey != nil {
			return FootprintOutput{}, fmt.Errorf("footprint reset --tunables-key needs --rung")
		}
		if strings.TrimSpace(req.Rung) != "" && strings.TrimSpace(req.Resource) == "" {
			return FootprintOutput{}, fmt.Errorf("footprint reset --rung needs --resource")
		}
		count, err := footprints.ResetFootprints(ctx, engine.FootprintFilter{Resource: req.Resource, Rung: req.Rung, TunablesKey: req.TunablesKey})
		if err == nil {
			key := "*"
			if req.TunablesKey != nil {
				key = *req.TunablesKey
			}
			fmt.Fprintf(os.Stderr, "capacity footprint reset: resource=%q rung=%q tunables_key=%q rows=%d at=%s\n", req.Resource, req.Rung, key, count, s.now().Format(time.RFC3339))
		}
		return FootprintOutput{Reset: count, Resource: req.Resource, Rung: req.Rung, Action: req.Action}, err
	default:
		return FootprintOutput{}, fmt.Errorf("footprint requires an action: list|reset")
	}
}

// Service performs capacity operations for the CLI. The three seams (OpenStore,
// Source, Attributor) are injectable; nil values resolve production defaults.
type Service struct {
	OpenStore func(ctx context.Context) (Store, error)
	Source    engine.CapacitySource
	// MemoryPressure injects fresh PSI evidence; nil uses the production reader only with the default source.
	MemoryPressure func() hostpressure.Reading
	Attributor     engine.Attributor
	// Scopes reads the host's units for the consumer view. Nil reads the
	// kernel's own accounting.
	Scopes engine.ScopeSource
	// Exec is the adopter callback used when enforce mode must reclaim idle
	// lower-priority capacity. Nil uses the production resource-CLI executor;
	// tests inject a recorder so broker actuation remains hermetic.
	Exec  engine.ApplyExecutor
	Clock func() time.Time
	// SourceRoot is the Vrooli source root used to resolve a resource's declared
	// capacity block for claim-on-observe adoption. Empty falls back to
	// the canonical source-root resolver; when neither resolves, adoption is a
	// no-op (the maintenance pass remains the always-on adoption driver).
	SourceRoot string
	// LoadOperatorState is the read seam used by fit. Nil uses the canonical
	// operator-state service; tests inject a document without touching host state.
	LoadOperatorState func(ctx context.Context, root string) (operatorstate.Document, error)
}

func (s Service) sourceRoot() string {
	if strings.TrimSpace(s.SourceRoot) != "" {
		return s.SourceRoot
	}
	root, err := buildinfo.ResolveSourceRoot()
	if err != nil {
		// Source-root discovery is optional for claim adoption; failure preserves
		// the existing no-op behavior while using the canonical resolver.
		return ""
	}
	return root
}

func (s Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock().UTC()
	}
	return time.Now().UTC()
}

func (s Service) openStore(ctx context.Context) (Store, error) {
	if s.OpenStore != nil {
		return s.OpenStore(ctx)
	}
	return engine.NewSQLiteStore(ctx, engine.Config{})
}

func (s Service) source() engine.CapacitySource {
	if s.Source != nil {
		return s.Source
	}
	return engine.HostInventorySource{}
}

func (s Service) attributor() engine.Attributor {
	if s.Attributor != nil {
		return s.Attributor
	}
	return engine.NewDockerAttributor()
}

// ClaimView is the JSON/text projection of a claim.
type ClaimView struct {
	ClaimID        string `json:"claim_id"`
	OwnerKind      string `json:"owner_kind"`
	OwnerID        string `json:"owner_id"`
	InstanceID     string `json:"instance_id,omitempty"`
	ResourceKind   string `json:"resource_kind"`
	GPUIndex       *int   `json:"gpu_index,omitempty"`
	AmountBytes    int64  `json:"amount_bytes"`
	PreferredBytes int64  `json:"preferred_bytes"`
	FloorBytes     int64  `json:"floor_bytes"`
	Priority       int    `json:"priority"`
	PriorityTier   string `json:"priority_tier"`
	Protected      bool   `json:"protected"`
	YieldWhenIdle  bool   `json:"yield_when_idle"`
	Status         string `json:"status"`
	ActivityState  string `json:"activity_state"`
	Generation     int64  `json:"generation"`
	CreatedAt      string `json:"created_at"`
	// UpdatedAt is the terminal-transition timestamp for terminal claims;
	// active claims use it as their last mutation time.
	UpdatedAt         string  `json:"updated_at"`
	LastActiveAt      *string `json:"last_active_at,omitempty"`
	ObservedBytes     int64   `json:"observed_bytes"`
	ObservedPeakBytes int64   `json:"observed_peak_bytes"`
	ObservedAt        *string `json:"observed_at,omitempty"`
	IdleUnloadTTL     string  `json:"idle_unload_ttl,omitempty"`
	IdleGrace         string  `json:"idle_grace,omitempty"`
	IdleReclaimState  string  `json:"idle_reclaim_state,omitempty"`
	// HolderPID is the process holding the claim's lease, when one is recorded.
	HolderPID int `json:"holder_pid,omitempty"`
	// Rung, Basis, DeclaredBytes and SizedBytes say how a resource claim's
	// amount is sized: the rung it sits at, the basis of amount_bytes
	// (measured or sourced), the rung's declared amount, and the amount the
	// current evidence sizes it at. SizingNote explains a sourced amount that
	// footprints could not size. Absent for claims that are not resource
	// claims, and on mutation responses.
	Rung          string `json:"rung,omitempty"`
	Basis         string `json:"basis,omitempty"`
	DeclaredBytes *int64 `json:"declared_bytes,omitempty"`
	SizedBytes    *int64 `json:"sized_bytes,omitempty"`
	SizingNote    string `json:"sizing_note,omitempty"`
	// BasisPartial marks measured evidence that may not cover the whole lease
	// (an operation's process tree): it raises the declared amount and never
	// lowers it.
	BasisPartial bool `json:"basis_partial,omitempty"`
}
