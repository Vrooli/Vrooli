package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/runtimediagnostics"
	"github.com/vrooli/vrooli/internal/lifecycle/transition"
	"github.com/vrooli/vrooli/internal/logx"
	"github.com/vrooli/vrooli/internal/network"
	"github.com/vrooli/vrooli/internal/ports"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/runtimeprofile"
	"github.com/vrooli/vrooli/internal/runtimesupervisor"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

const (
	runtimeRegistryInstanceEnv   = "VROOLI_RUNTIME_INSTANCE_ID"
	runtimeRegistryGenerationEnv = "VROOLI_RUNTIME_GENERATION"
)

type scenarioRuntimeStore interface {
	scenarioruntime.LifecycleRepository
	scenarioruntime.PortClaimRepository
	scenarioruntime.CleanupRepository
	scenarioruntime.HealthRepository
	scenarioruntime.ProcessRefRepository
	scenarioruntime.EventRepository
	scenarioruntime.StartOperationRepository
	scenarioruntime.DemandLeaseRepository
	DemandStopStarted(context.Context, string, int64) (bool, error)
	ExtendDemandIdle(context.Context, []scenarioruntime.Instance, time.Time) error
	Close() error
}

type runtimeRegistrySession struct {
	enabled             bool
	store               scenarioRuntimeStore
	instance            scenarioruntime.Instance
	claims              map[string]scenarioruntime.PortClaim
	version             string
	diagnosticsDir      string
	instanceStorageRoot string
	startOperationID    string
}

type runtimeRegistryStopSession struct {
	enabled   bool
	store     scenarioRuntimeStore
	instances []scenarioruntime.Instance
	// processRecords contains live process references recovered from the
	// registry. Filesystem records are not sufficient after a supervisor or
	// older lifecycle process has removed them while the child remains alive.
	processRecords []process.Record
	processRefIDs  []string
	// claimedPorts snapshots the ports this instance owned before stop began.
	// They are the authority for reclaiming a listener that outlived its
	// tracked process record, including dynamically allocated ports that are
	// not present in the manifest's fixed-port set.
	claimedPorts map[int]struct{}
}

func resolveInstanceStorageRoot(root string) (string, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return "", nil
	}
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("instance storage root must be absolute")
	}
	return filepath.Clean(root), nil
}

func validateInstanceStorageRoot(root string) error {
	_, err := resolveInstanceStorageRoot(root)
	return err
}

func (s runtimeRegistryStopSession) peerOwnerPIDs() []int {
	pids := make([]int, 0, len(s.processRecords))
	for _, record := range s.processRecords {
		if record.PID > 0 {
			pids = append(pids, record.PID)
		}
	}
	return pids
}

func disabledRuntimeRegistrySession() runtimeRegistrySession {
	return runtimeRegistrySession{}
}

func (r *Runner) beginRuntimeRegistryStart(ctx context.Context, item scenario.Scenario, demandManaged bool, startOperationID string) (runtimeRegistrySession, error) {
	diagnosticsDir, err := runtimeprofile.Directory(r.Home)
	if err != nil {
		return runtimeRegistrySession{}, fmt.Errorf("resolve runtime diagnostics directory: %w", err)
	}
	deps := r.runtimeDeps()
	store, err := deps.runtimeRegistry(ctx, r.Home)
	if err != nil {
		return runtimeRegistrySession{}, err
	}
	host, err := deps.hostSession(ctx, r.Home)
	if err != nil {
		_ = store.Close()
		return runtimeRegistrySession{}, fmt.Errorf("resolve host session: %w", err)
	}
	sourceDir, err := r.effectiveSourceDir(item)
	if err != nil {
		_ = store.Close()
		return runtimeRegistrySession{}, err
	}
	ownerPID := os.Getpid()
	policy := scenarioruntime.SupervisionPolicyManaged
	if demandManaged {
		policy = scenarioruntime.SupervisionPolicyDemand
	}
	buildIdentity, err := scenarioBuildIdentity(item)
	if err != nil {
		_ = store.Close()
		return runtimeRegistrySession{}, fmt.Errorf("compute scenario build identity: %w", err)
	}
	if item.RetainedReleaseID != "" && (!validRetainedReleaseIdentity(item.RetainedReleaseID, buildIdentity)) {
		_ = store.Close()
		return runtimeRegistrySession{}, fmt.Errorf("retained runtime identity disagrees with selected release %q", item.RetainedReleaseID)
	}
	instance, err := store.CreateLease(ctx, scenarioruntime.Instance{
		Scenario:                  item.Slug,
		BuildIdentity:             buildIdentity,
		RuntimeReleaseID:          item.RetainedReleaseID,
		RuntimeReleaseOperationID: item.RetainedSelectionOperationID,
		StartOperationID:          startOperationID,
		Variant:                   item.Variant,
		Status:                    scenarioruntime.StatusStarting,
		Phase:                     scenarioruntime.PhasePlanning,
		ScopePath:                 r.Root,
		OwnerKind:                 scenarioruntime.OwnerKindLifecycle,
		SupervisionPolicy:         policy,
		OwnerPID:                  &ownerPID,
		WorkingDir:                sourceDir,
		HostBootID:                host.BootID,
		HostSessionID:             host.SessionID,
	}, scenarioruntime.DefaultHeartbeatTTL)
	if err != nil {
		_ = store.Close()
		return runtimeRegistrySession{}, fmt.Errorf("create scenario runtime lease: %w", err)
	}
	if item.RetainedReleaseID != "" {
		details, _ := json.Marshal(map[string]any{
			"release_id": item.RetainedReleaseID, "generation": instance.Generation,
			"build_identity": buildIdentity, "runtime_dir": sourceDir,
			"release_selection_operation_id": item.RetainedSelectionOperationID,
			"start_operation_id":             startOperationID,
			"canonical_data_origin":          item.Path,
		})
		if _, err := store.RecordEvent(ctx, scenarioruntime.Event{
			InstanceID: instance.InstanceID, Scenario: item.Slug,
			EventType: "runtime_release_selected", DetailsJSON: string(details),
		}); err != nil {
			// No component has been launched. Leave a failed lease, not an
			// apparent running release without durable artifact evidence.
			_, _ = store.UpdateInstanceStatus(context.WithoutCancel(ctx), instance.InstanceID, instance.Generation, scenarioruntime.StatusFailed, "planning")
			_ = store.Close()
			return runtimeRegistrySession{}, fmt.Errorf("record retained runtime identity: %w", err)
		}
	}
	return runtimeRegistrySession{
		enabled:          true,
		store:            store,
		instance:         instance,
		claims:           map[string]scenarioruntime.PortClaim{},
		version:          item.Manifest.Version,
		diagnosticsDir:   diagnosticsDir,
		startOperationID: startOperationID,
	}, nil
}

// A stopping status alone does not identify the actor that owns teardown.
// Both a prepared and a partially signaled claim exclude every other actor.
func demandStopOwned(ctx context.Context, store scenarioRuntimeStore, instance scenarioruntime.Instance) (bool, error) {
	if instance.Status != scenarioruntime.StatusStopping || instance.SupervisionPolicy != scenarioruntime.SupervisionPolicyDemand {
		return false, nil
	}
	_, err := store.DemandStopStarted(ctx, instance.InstanceID, instance.Generation)
	if errors.Is(err, scenarioruntime.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (r *Runner) beginRuntimeRegistryStop(ctx context.Context, scenarioName, variant string) (runtimeRegistryStopSession, error) {
	store, err := r.runtimeDeps().runtimeRegistry(ctx, r.Home)
	if err != nil {
		return runtimeRegistryStopSession{}, err
	}
	// Scope by variant so stopping one instance never marks/releases a sibling's
	// rows. A normalized variant (never empty) restricts the filter to exactly
	// this instance; an empty variant would match all variants (the dangerous
	// reap-sibling behavior this fixes), so callers pass the resolved variant.
	filter := scenarioruntime.InstanceFilter{
		Scenario: scenarioName,
		Variant:  scenarioruntime.InstanceKey{Scenario: scenarioName, Variant: variant}.Normalize().Variant,
	}
	// A stopped row can still own a live process when an earlier supervisor or
	// lifecycle binary released its lease before it reaped the child. Inspect
	// every row for the requested instance, but only recover references that are
	// current-host, marked running, live, and still identify themselves as this
	// exact runtime instance. This prevents a recycled PID from becoming a
	// stop target.
	allInstances, err := store.ListInstances(ctx, filter)
	if err != nil {
		_ = store.Close()
		return runtimeRegistryStopSession{}, fmt.Errorf("list all scenario runtime leases for stop: %w", err)
	}
	host, err := r.runtimeDeps().hostSession(ctx, r.Home)
	if err != nil {
		_ = store.Close()
		return runtimeRegistryStopSession{}, fmt.Errorf("resolve host session for runtime process stop: %w", err)
	}
	var instances []scenarioruntime.Instance
	candidates := scenarioruntime.StopCandidateInstanceStatuses()
	facts := transition.Facts{Intent: transition.Stop, Presence: transition.Absent, Demand: transition.DemandUnclaimed}
	for _, instance := range allInstances {
		if claimed, err := demandStopOwned(ctx, store, instance); err != nil {
			_ = store.Close()
			return runtimeRegistryStopSession{}, err
		} else if claimed {
			facts.Demand = transition.DemandClaimed
		}
		if !slices.Contains(candidates, instance.Status) && instance.Status != scenarioruntime.StatusStopping {
			continue
		}
		instances = append(instances, instance)
		if facts.Presence == transition.Absent {
			facts.Presence = transition.Registered
		}
		if scenarioruntime.IsActiveInstanceStatus(instance.Status) || instance.Status == scenarioruntime.StatusStopping {
			switch {
			case host.BootID == "" || instance.HostBootID == "":
				facts.Presence = transition.Unverified
			case instance.HostBootID == host.BootID && facts.Presence != transition.Unverified:
				facts.Presence = transition.Authoritative
			}
		}
	}
	if transition.Decide(facts) == transition.Block {
		_ = store.Close()
		if facts.Demand == transition.DemandClaimed {
			return runtimeRegistryStopSession{}, scenarioruntime.ErrDemandStopOwned
		}
		return runtimeRegistryStopSession{}, fmt.Errorf("%w for %s: missing host boot identity", process.ErrOwnershipUnknown, scenarioName)
	}
	processRecords := make([]process.Record, 0)
	processRefIDs := make([]string, 0)
	claimedPorts := make(map[int]struct{})
	claims, err := store.ListPortClaims(ctx, scenarioruntime.PortClaimFilter{
		Scenario: scenarioName,
		Variant:  filter.Variant,
		Statuses: scenarioruntime.ActivePortClaimStatuses(),
	})
	if err != nil {
		_ = store.Close()
		return runtimeRegistryStopSession{}, fmt.Errorf("list runtime port claims for %s@%s: %w", scenarioName, filter.Variant, err)
	}
	for _, claim := range claims {
		if claim.Port > 0 {
			claimedPorts[claim.Port] = struct{}{}
		}

	}
	for _, instance := range allInstances {
		refs, listErr := store.ListProcessRefs(ctx, instance.InstanceID)
		if listErr != nil {
			_ = store.Close()
			return runtimeRegistryStopSession{}, fmt.Errorf("list runtime processes for %s: %w", instance.InstanceID, listErr)
		}
		for _, ref := range refs {
			if ref.Status != WaitVerdictRunning || instance.HostBootID != host.BootID {
				continue
			}
			active := scenarioruntime.IsActiveInstanceStatus(instance.Status) || instance.Status == scenarioruntime.StatusStopping
			if ref.PID == nil || *ref.PID <= 0 || ref.HostBootID != host.BootID {
				if active {
					_ = store.Close()
					return runtimeRegistryStopSession{}, fmt.Errorf("%w for runtime process reference %s", process.ErrOwnershipUnknown, ref.RefID)
				}
				continue
			}
			if !r.runtimeDeps().isPIDRunning(*ref.PID) {
				// The process is gone, so clear the durable running marker while
				// this scenario's stop reconciles its runtime ownership.
				processRefIDs = append(processRefIDs, ref.RefID)
				continue
			}
			env, envErr := r.runtimeDeps().readProcessEnv(*ref.PID)
			launchMismatch := strings.HasPrefix(ref.RefID, "launch-") && env["VROOLI_COMPONENT_GENERATION"] != strings.TrimPrefix(ref.RefID, "launch-")
			if envErr != nil || env[runtimeRegistryInstanceEnv] != instance.InstanceID || env["VROOLI_SCENARIO"] != scenarioName || env["VROOLI_VARIANT"] != filter.Variant || launchMismatch {
				if active && r.runtimeDeps().isPIDRunning(*ref.PID) {
					_ = store.Close()
					return runtimeRegistryStopSession{}, fmt.Errorf("%w for runtime process reference %s pid %d", process.ErrOwnershipUnknown, ref.RefID, *ref.PID)
				}
				continue
			}
			pgid := 0
			if ref.PGID != nil {
				pgid = *ref.PGID
			}
			processRecords = append(processRecords, process.Record{
				PID:       *ref.PID,
				PGID:      pgid,
				ProcessID: ref.ProcessID,
				Scenario:  scenarioName,
				Step:      ref.Step,
				Command:   ref.Command,
				LogFile:   ref.LogFile,
				StartedAt: ref.StartedAt,
				Status:    ref.Status,
			})
			processRefIDs = append(processRefIDs, ref.RefID)
		}
	}
	return runtimeRegistryStopSession{enabled: true, store: store, instances: instances, processRecords: processRecords, processRefIDs: processRefIDs, claimedPorts: claimedPorts}, nil
}

// closeRuntimeRegistryStore closes a session's store only when the session was
// enabled and actually acquired one. A disabled session owns no handle.
func closeRuntimeRegistryStore(enabled bool, store scenarioRuntimeStore) error {
	if !enabled || store == nil {
		return nil
	}
	return store.Close()
}

func (s runtimeRegistryStopSession) admit(ctx context.Context) error {
	for _, instance := range s.instances {
		if scenarioruntime.IsActiveInstanceStatus(instance.Status) {
			if _, err := s.store.UpdateInstanceStatus(ctx, instance.InstanceID, instance.Generation, scenarioruntime.StatusStopping, instance.Phase); err != nil {
				return fmt.Errorf("mark scenario runtime stopping: %w", err)
			}
		}
	}
	return nil
}

func (s runtimeRegistrySession) close() error {
	return closeRuntimeRegistryStore(s.enabled, s.store)
}

func (s *runtimeRegistrySession) setPhase(ctx context.Context, phase string) error {
	if !s.enabled {
		return nil
	}
	updated, err := s.store.UpdateInstanceStatus(ctx, s.instance.InstanceID, s.instance.Generation, scenarioruntime.StatusStarting, phase)
	if err != nil {
		return fmt.Errorf("update scenario runtime phase: %w", err)
	}
	s.instance = updated
	return nil
}

// leaseRenewalWarning builds the pump's error sink for one phase. Renewal
// failures are surfaced rather than swallowed: they are the early signal that
// something reaped the lease out from under a live start.
func (r *Runner) leaseRenewalWarning(item scenario.Scenario, phase string) func(error) {
	return func(err error) {
		r.logWarn("Failed to renew scenario runtime lease during phase",
			logx.AttrScenario, item.Slug,
			logx.AttrPhase, phase,
			logx.AttrError, err,
		)
	}
}

// leaseHeartbeatInterval renews well inside the TTL so a single slow or failed
// renewal never lets the lease lapse. Overridden in tests.
var leaseHeartbeatInterval = scenarioruntime.DefaultHeartbeatTTL / 3

// keepLeaseAlive runs fn while renewing the runtime lease on a ticker.
//
// Phases are the long pole of a start: a cold setup builds the whole UI and can
// run for minutes, and nothing inside ExecutePhaseDetailed touches the registry.
// Without this pump the lease sits at its creation deadline for the entire
// phase, so it is already past due the moment the phase ends — which both makes
// the lease a lie about liveness and hands any concurrent `--clean-stale` sweep
// a live start to reap.
//
// The returned pump is stopped AND joined before keepLeaseAlive returns, so the
// caller regains exclusive access to the session; that serialization is what
// makes it safe for the pump to write s.instance without a lock.
func (s *runtimeRegistrySession) keepLeaseAlive(ctx context.Context, onError func(error), fn func() error) error {
	if !s.enabled {
		return fn()
	}
	interval := leaseHeartbeatInterval
	if interval <= 0 {
		interval = time.Second
	}
	done := make(chan struct{})
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				// A failed renewal is reported but never aborts the phase: the
				// post-phase heartbeat is the authoritative gate, and a
				// transient store error should not discard minutes of build.
				if err := s.heartbeat(ctx); err != nil && onError != nil {
					onError(err)
				}
			}
		}
	}()
	err := fn()
	close(done)
	<-exited
	return err
}

func (s *runtimeRegistrySession) heartbeat(ctx context.Context) error {
	if !s.enabled {
		return nil
	}
	updated, err := s.store.HeartbeatLease(ctx, s.instance.InstanceID, s.instance.Generation, scenarioruntime.DefaultHeartbeatTTL)
	if err != nil {
		return fmt.Errorf("heartbeat scenario runtime lease: %w", err)
	}
	s.instance = updated
	// Reserved port claims expire on their own TTL; renew them with the lease
	// so a slow start (e.g. a long setup build) keeps its ports instead of
	// having them expired-and-stolen by a concurrent allocation.
	if _, err := s.store.RenewReservedPortClaimsForInstance(ctx, s.instance.InstanceID, time.Now().UTC().Add(scenarioruntime.DefaultReservedClaimTTL)); err != nil {
		return fmt.Errorf("renew scenario runtime port reservations: %w", err)
	}
	return nil
}

func (s runtimeRegistrySession) portClaimOptions(ctx context.Context) ports.RuntimeClaimOptions {
	if !s.enabled {
		return ports.RuntimeClaimOptions{}
	}
	return ports.RuntimeClaimOptions{
		Enabled:    true,
		Context:    ctx,
		Store:      s.store,
		InstanceID: s.instance.InstanceID,
	}
}

func (s *runtimeRegistrySession) adoptOrReservePorts(ctx context.Context, item scenario.Scenario, env ports.Environment) error {
	if !s.enabled {
		return nil
	}
	if len(env.RuntimeClaims) > 0 {
		for name, claim := range env.RuntimeClaims {
			s.claims[name] = claim
		}
	}
	summaries := item.Manifest.SortedPorts()
	for _, summary := range summaries {
		if _, ok := s.claims[summary.Name]; ok {
			continue
		}
		port, ok := env.AllocatedPorts[summary.Name]
		if !ok || port <= 0 {
			continue
		}
		claim, err := s.store.AcquirePortClaim(ctx, scenarioruntime.PortClaim{
			InstanceID: s.instance.InstanceID,
			Scenario:   item.Slug,
			Variant:    item.Variant,
			PortName:   summary.Name,
			EnvVar:     summary.EnvVar,
			Port:       port,
			BindHost:   "127.0.0.1",
			URL:        runtimePortURL(summary.Name, port),
			Status:     scenarioruntime.ClaimStatusReserved,
		})
		if err != nil {
			return fmt.Errorf("reserve scenario runtime port claim %s=%d: %w", summary.Name, port, err)
		}
		s.claims[summary.Name] = claim
	}
	return nil
}

func (s runtimeRegistrySession) injectEnv(env map[string]string) {
	if !s.enabled || env == nil {
		return
	}
	if s.instanceStorageRoot != "" {
		env["VROOLI_STORAGE_ROOT"] = s.instanceStorageRoot
	}
	env[runtimeRegistryInstanceEnv] = s.instance.InstanceID
	env[runtimeRegistryGenerationEnv] = strconv.FormatInt(s.instance.Generation, 10)
	if s.diagnosticsDir != "" {
		env[runtimediagnostics.DirectoryEnv] = s.diagnosticsDir
	}
	if s.instance.BuildIdentity != "" {
		env[buildIdentityEnv] = s.instance.BuildIdentity
	}
	if s.instance.RuntimeReleaseID != "" {
		env[runtimeReleaseIDEnv] = s.instance.RuntimeReleaseID
		env[runtimeReleaseOperationIDEnv] = s.instance.RuntimeReleaseOperationID
	}
	if s.instance.StartOperationID != "" {
		env[startOperationIDEnv] = s.instance.StartOperationID
	}
}

func (s runtimeRegistrySession) validateCandidateHealth(item scenario.Scenario, snapshot scenarioruntime.HealthSnapshot) error {
	if !s.enabled {
		return nil
	}
	expectedBuild := strings.TrimSpace(s.instance.BuildIdentity)
	if expectedBuild == "" {
		return fmt.Errorf("scenario %q candidate has no selected source build identity", item.Slug)
	}
	if strings.TrimSpace(item.SourcePath()) == "" {
		return fmt.Errorf("scenario %q candidate has no current source path to verify", item.Slug)
	}
	currentBuild, err := scenarioBuildIdentity(item)
	if err != nil {
		return fmt.Errorf("recompute scenario %q current source identity: %w", item.Slug, err)
	}
	if !buildIdentityMatches(expectedBuild, currentBuild) {
		return fmt.Errorf("scenario %q current source identity changed during startup: selected %q, current %q", item.Slug, expectedBuild, currentBuild)
	}
	if snapshot.InstanceID != s.instance.InstanceID || snapshot.Scenario != item.Slug {
		return fmt.Errorf("scenario %q health sample belongs to instance %q / scenario %q, expected %q / %q", item.Slug, snapshot.InstanceID, snapshot.Scenario, s.instance.InstanceID, item.Slug)
	}
	bindings, err := item.Manifest.ArtifactHealthChecks()
	if err != nil {
		return err
	}
	health := item.Manifest.HealthConfig()
	if health == nil || len(health.Checks) == 0 {
		return nil
	}
	if snapshot.Readiness == nil || !*snapshot.Readiness {
		return fmt.Errorf("scenario %q startup health snapshot has no positive readiness proof", item.Slug)
	}
	if snapshot.Status != scenarioruntime.HealthStatusHealthy && snapshot.Status != scenarioruntime.HealthStatusDegraded {
		return fmt.Errorf("scenario %q startup health status %q is not acceptable", item.Slug, snapshot.Status)
	}
	if strings.TrimSpace(s.instance.StartOperationID) == "" {
		return fmt.Errorf("scenario %q candidate has no start-operation identity", item.Slug)
	}
	if !buildIdentityMatches(expectedBuild, snapshot.BuildIdentity) {
		return fmt.Errorf("scenario %q served build identity %q, expected %q", item.Slug, snapshot.BuildIdentity, expectedBuild)
	}
	if len(bindings) > 0 {
		expected := currentBuild
		if item.RetainedReleaseID != "" {
			expected = strings.TrimSpace(item.RetainedArtifactBuildIdentity)
		}
		if err := snapshot.VerifyArtifacts(bindings, expected); err != nil {
			return fmt.Errorf("scenario %q: %w", item.Slug, err)
		}
	}
	if s.instance.RuntimeReleaseID != "" && (strings.TrimSpace(s.instance.RuntimeReleaseOperationID) == "" || snapshot.RuntimeReleaseID != s.instance.RuntimeReleaseID) {
		return fmt.Errorf("scenario %q served runtime release %q, expected %q", item.Slug, snapshot.RuntimeReleaseID, s.instance.RuntimeReleaseID)
	}
	if s.instance.RuntimeReleaseOperationID != "" && snapshot.RuntimeReleaseOperationID != s.instance.RuntimeReleaseOperationID {
		return fmt.Errorf("scenario %q reported runtime release selection operation %q, expected %q", item.Slug, snapshot.RuntimeReleaseOperationID, s.instance.RuntimeReleaseOperationID)
	}
	if s.instance.StartOperationID != "" && snapshot.StartOperationID != s.instance.StartOperationID {
		return fmt.Errorf("scenario %q reported start operation %q, expected %q", item.Slug, snapshot.StartOperationID, s.instance.StartOperationID)
	}
	return nil
}

func (s runtimeRegistrySession) recordHealth(ctx context.Context, item scenario.Scenario, snapshot scenarioruntime.HealthSnapshot) error {
	if !s.enabled {
		return nil
	}
	// Persist the exact sample for diagnosis, including a rejected observation;
	// the final running transition re-reads and validates it before readiness.
	snapshot.InstanceID = s.instance.InstanceID
	snapshot.Scenario = item.Slug
	if _, err := s.store.UpsertHealthSnapshot(ctx, snapshot); err != nil {
		return fmt.Errorf("write scenario runtime health snapshot: %w", err)
	}
	return s.validateCandidateHealth(item, snapshot)
}

// recordReusedHealth refreshes the profile-specific observation for an
// already-running instance. Reuse probes allow legacy endpoints without
// identity proof, so this deliberately persists the observation without
// applying startup's stricter build-identity acceptance checks.
func (r *Runner) recordReusedHealth(ctx context.Context, item scenario.Scenario, instance scenarioruntime.Instance, snapshot scenarioruntime.HealthSnapshot) error {
	store, err := r.runtimeDeps().runtimeRegistry(ctx, r.Home)
	if err != nil {
		return fmt.Errorf("open scenario runtime registry to refresh reused health: %w", err)
	}
	defer store.Close()
	snapshot.InstanceID = instance.InstanceID
	snapshot.Scenario = item.Slug
	if _, err := store.UpsertHealthSnapshot(ctx, snapshot); err != nil {
		return fmt.Errorf("refresh reused scenario runtime health snapshot: %w", err)
	}
	return nil
}

func validRetainedReleaseIdentity(releaseID, buildIdentity string) bool {
	return strings.TrimSpace(releaseID) != "" && buildIdentity == "sha256:"+releaseID
}

func (s *runtimeRegistrySession) bindPorts(ctx context.Context) error {
	if !s.enabled {
		return nil
	}
	for name, claim := range s.claims {
		bound, err := s.store.BindPortClaim(ctx, claim.ClaimID)
		if err != nil {
			if errors.Is(err, scenarioruntime.ErrClaimNotReservable) {
				alreadyBound, lookupErr := s.boundClaim(ctx, claim.ClaimID)
				if lookupErr != nil {
					return fmt.Errorf("bind scenario runtime port claim %s=%d: %w (inspect claim: %v)", name, claim.Port, err, lookupErr)
				}
				if alreadyBound.Status == scenarioruntime.ClaimStatusBound {
					s.claims[name] = alreadyBound
					continue
				}
			}
			return fmt.Errorf("bind scenario runtime port claim %s=%d: %w", name, claim.Port, err)
		}
		s.claims[name] = bound
	}
	return nil
}

func (s *runtimeRegistrySession) boundClaim(ctx context.Context, claimID string) (scenarioruntime.PortClaim, error) {
	claims, err := s.store.ListPortClaims(ctx, scenarioruntime.PortClaimFilter{InstanceID: s.instance.InstanceID})
	if err != nil {
		return scenarioruntime.PortClaim{}, err
	}
	for _, claim := range claims {
		if claim.ClaimID == claimID {
			return claim, nil
		}
	}
	return scenarioruntime.PortClaim{}, scenarioruntime.ErrNotFound
}

func (s *runtimeRegistrySession) markRunning(ctx context.Context, item scenario.Scenario) error {
	if !s.enabled {
		return nil
	}
	snapshot, err := s.store.GetHealthSnapshot(ctx, s.instance.InstanceID)
	if err != nil {
		return fmt.Errorf("refuse to mark scenario %q ready without its accepted health sample: %w", item.Slug, err)
	}
	if err := (runtimeRegistrySession(*s)).validateCandidateHealth(item, snapshot); err != nil {
		return fmt.Errorf("refuse to mark scenario %q ready: %w", item.Slug, err)
	}
	updated, err := s.store.UpdateInstanceStatus(ctx, s.instance.InstanceID, s.instance.Generation, scenarioruntime.StatusRunning, "develop")
	if err != nil {
		return fmt.Errorf("mark scenario runtime running: %w", err)
	}
	s.instance = updated
	return nil
}

func (s runtimeRegistrySession) publishPeerRecord(ctx context.Context, home string) error {
	if !s.enabled {
		return nil
	}
	refs, err := s.store.ListProcessRefs(ctx, s.instance.InstanceID)
	if err != nil {
		return fmt.Errorf("read peer owner process: %w", err)
	}
	ownerPID := 0
	for _, ref := range refs {
		if ref.Status == WaitVerdictRunning && ref.PID != nil && *ref.PID > 0 {
			ownerPID = *ref.PID
			break
		}
	}
	if ownerPID == 0 {
		// A scenario with no durable process has nothing discoverable to publish.
		// This is valid for lifecycle-only helpers and avoids advertising the
		// short-lived control-plane command as the peer owner.
		return nil
	}
	ports := make(map[string]int, len(s.claims))
	for name, claim := range s.claims {
		if claim.Status == scenarioruntime.ClaimStatusBound {
			ports[name] = claim.Port
		}
	}
	provides := make([]string, 0, len(ports))
	for name := range ports {
		provides = append(provides, name)
	}
	sort.Strings(provides)
	return writePeerRecord(home, PeerRecord{
		Scenario:  s.instance.Scenario,
		Instance:  s.instance.Variant,
		Tier:      1,
		Version:   s.version,
		Provides:  provides,
		OwnerPID:  ownerPID,
		StartedAt: s.instance.StartedAt,
		Ports:     ports,
	})
}

// attachSupervision hands the freshly-started instance to the runtime
// supervisor before this command returns.
//
// Without it the start ends with the instance owned by THIS process, which is
// about to exit: the lease then names a dead owner and nothing renews it, so
// the scenario reads as stopped roughly 30 seconds later and stays that way
// until some future supervisor tick adopts it. Every consumer that asks in
// between is told a healthy, listening scenario is down, and `--auto-start`
// consumers respond by rebuilding it. Closing the handover here removes the
// window rather than narrowing it.
//
// Failing to attach is not a failed start: the scenario is up either way. It
// degrades to the previous behavior, loudly, so the gap is visible in the log
// instead of showing up later as a mystery restart.
func (r *Runner) attachSupervision(ctx context.Context, session *runtimeRegistrySession, item scenario.Scenario) {
	if !session.enabled {
		return
	}
	// With the supervisor disabled by policy there is nothing to hand off to,
	// and waiting to discover that would tax every start.
	if runtimesupervisor.ModeFromEnv() == runtimesupervisor.ModeOff {
		return
	}
	attached := false
	err := Await(r.awaitClock(), supervisionAttachPolicy, func() (bool, error) {
		instance, ok, err := session.store.AttachLiveSupervision(ctx,
			session.instance.InstanceID, session.instance.Generation, scenarioruntime.DefaultSupervisedLeaseTTL)
		if err != nil {
			// A transient store error should not strand ownership; keep
			// trying until the policy's deadline.
			r.logDebug("Supervision attach attempt failed",
				logx.AttrScenario, item.Slug, logx.AttrError, err)
			return false, nil
		}
		if !ok {
			return false, nil
		}
		session.instance = instance
		attached = true
		return true, nil
	})
	if attached {
		r.logDebug("Handed runtime ownership to the supervisor",
			logx.AttrScenario, item.Slug,
			"supervisor_id", session.instance.SupervisorID,
		)
		return
	}
	r.logWarn("No live runtime supervisor to take ownership; this instance keeps lifecycle ownership and its lease will lapse when this command exits",
		logx.AttrScenario, item.Slug,
		logx.AttrOperation, "attach_supervision",
		logx.AttrError, err,
	)
}

func (r *Runner) ensureRuntimeSupervisor(ctx context.Context, session runtimeRegistrySession) error {
	if !session.enabled {
		return nil
	}
	mode := runtimesupervisor.ModeFromEnv()
	if mode == runtimesupervisor.ModeOff {
		return nil
	}
	deps := r.runtimeDeps()
	// Both writers are nil on purpose: the supervisor outlives this CLI, so
	// wiring it to our streams either discards its output or points it at a
	// descriptor that dies with us. EnsureRunning routes it to the supervisor's
	// own log file instead.
	err := deps.ensureRuntimeSupervisor(ctx, r.Home, nil, nil)
	if err == nil {
		return nil
	}
	if mode == runtimesupervisor.ModeAuto {
		r.logWarn("Runtime supervisor auto-start failed; scenario remains registry-managed but awaits adoption",
			logx.AttrScenario, session.instance.Scenario,
			logx.AttrOperation, "ensure_runtime_supervisor",
			"error", err.Error(),
		)
		return nil
	}
	return fmt.Errorf("ensure runtime supervisor: %w", err)
}

func (s *runtimeRegistrySession) fail(ctx context.Context, cause error) error {
	if !s.enabled || s.store == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), buildAdmissionCleanupTimeout)
	defer cancel()
	if _, err := s.store.ReleaseActivePortClaimsForInstance(cleanupCtx, s.instance.InstanceID); err != nil {
		return fmt.Errorf("release scenario runtime claims after failure: %w", err)
	}
	if _, err := s.store.UpdateInstanceStatus(cleanupCtx, s.instance.InstanceID, s.instance.Generation, scenarioruntime.StatusFailed, s.instance.Phase); err != nil {
		return fmt.Errorf("mark scenario runtime failed: %w", err)
	}
	details, _ := json.Marshal(map[string]string{"error": cause.Error()})
	if _, err := s.store.RecordEvent(cleanupCtx, scenarioruntime.Event{
		InstanceID:  s.instance.InstanceID,
		Scenario:    s.instance.Scenario,
		EventType:   scenarioruntime.EventTypeStartFailed,
		DetailsJSON: string(details),
	}); err != nil {
		return fmt.Errorf("record scenario runtime failure event: %w", err)
	}
	return nil
}

func (s runtimeRegistryStopSession) close() error {
	return closeRuntimeRegistryStore(s.enabled, s.store)
}

func (s runtimeRegistryStopSession) finish(ctx context.Context) error {
	if !s.enabled {
		return nil
	}
	for _, instance := range s.instances {
		if _, err := s.store.ReleaseActivePortClaimsForInstance(ctx, instance.InstanceID); err != nil {
			return fmt.Errorf("release scenario runtime claims during stop: %w", err)
		}
		if _, err := s.store.StopLease(ctx, instance.InstanceID, instance.Generation, "scenario stopped"); err != nil {
			return fmt.Errorf("stop scenario runtime lease: %w", err)
		}
	}
	endedAt := time.Now().UTC()
	for _, refID := range s.processRefIDs {
		if _, err := s.store.UpdateProcessRefStatus(ctx, refID, scenarioruntime.ProcessRefStatusExited, &endedAt); err != nil && !errors.Is(err, scenarioruntime.ErrNotFound) {
			return fmt.Errorf("mark runtime process %s exited during stop: %w", refID, err)
		}
	}
	return nil
}

func recordRuntimeProcessRef(ctx context.Context, deps lifecycleDeps, home string, env map[string]string, record process.Record) error {
	instanceID := strings.TrimSpace(env[runtimeRegistryInstanceEnv])
	if instanceID == "" {
		return nil
	}
	generationText := strings.TrimSpace(env[runtimeRegistryGenerationEnv])
	generation, parseErr := strconv.ParseInt(generationText, 10, 64)
	if parseErr != nil || generation <= 0 {
		return fmt.Errorf("runtime process reference has invalid runtime generation %q", generationText)
	}
	if record.RuntimeInstanceID != instanceID || record.RuntimeGeneration != generation {
		return fmt.Errorf("runtime process launch identity does not match its admitted instance generation")
	}
	store, err := deps.runtimeRegistry(ctx, home)
	if err != nil {
		return err
	}
	defer store.Close()
	instance, err := store.GetInstance(ctx, instanceID)
	if err != nil {
		return fmt.Errorf("resolve runtime instance for process ref: %w", err)
	}
	if instance.Generation != generation || (instance.Status != scenarioruntime.StatusStarting && instance.Status != scenarioruntime.StatusRunning) {
		return fmt.Errorf("runtime process launch belongs to stale or inactive instance generation %d (current=%d status=%s)", generation, instance.Generation, instance.Status)
	}
	host, err := deps.hostSession(ctx, home)
	if err != nil {
		return fmt.Errorf("resolve host session for process ref: %w", err)
	}
	pid := record.PID
	pgid := record.PGID
	refID := ""
	if record.Generation != "" {
		refID = process.LaunchRefID(record.Generation)
	}
	_, err = store.AddProcessRef(ctx, scenarioruntime.ProcessRef{
		RefID:      refID,
		InstanceID: instanceID,
		PID:        &pid,
		PGID:       &pgid,
		ProcessID:  record.ProcessID,
		Step:       record.Step,
		Command:    record.Command,
		LogFile:    record.LogFile,
		Status:     record.Status,
		StartedAt:  record.StartedAt,
		HostBootID: host.BootID,
	})
	if err != nil {
		return fmt.Errorf("write scenario runtime process ref: %w", err)
	}
	return nil
}

func runtimePortURL(portName string, port int) string {
	return scenarioruntime.LocalPortURL(portName, port)
}

// registryRuntimeView is the lifecycle-facing view of registry-authoritative
// runtime state. It captures everything the start/dependency reuse decisions
// need: whether there is an authoritative instance, the ports it claims, and
// the recorded health snapshot. ProviderAbsent separately carries conservative
// process and listener evidence for recovery of a crashed API; it never grants
// authority to signal a process.
type registryRuntimeView struct {
	Present          bool
	Authoritative    bool
	Instance         scenarioruntime.Instance
	Claims           []scenarioruntime.PortClaim
	Ports            map[string]int
	HealthStatus     string
	ProviderAbsent   bool
	UnverifiedReason string
}

// lookupRegistryRuntime returns the authoritative registry runtime for a
// scenario, or a zero view if no authoritative instance exists. The caller
// can use the result to decide whether to reuse, restart, or start fresh —
// without consulting legacy process records.
func (r *Runner) lookupRegistryRuntime(ctx context.Context, item scenario.Scenario) (registryRuntimeView, error) {
	deps := r.runtimeDeps()
	store, err := deps.runtimeRegistry(ctx, r.Home)
	if err != nil {
		return registryRuntimeView{}, err
	}
	defer store.Close()

	instances, err := store.ListInstances(ctx, scenarioruntime.InstanceFilter{
		Scenario: item.Slug,
		Variant:  scenarioruntime.InstanceKey{Scenario: item.Slug, Variant: item.Variant}.Normalize().Variant,
		Statuses: append(scenarioruntime.ActiveInstanceStatuses(), scenarioruntime.StatusStopping),
	})
	if err != nil {
		return registryRuntimeView{}, err
	}
	if len(instances) == 0 {
		return registryRuntimeView{}, nil
	}

	var latest scenarioruntime.Instance
	for _, instance := range instances {
		if instance.Status == scenarioruntime.StatusStopping {
			if claimed, err := demandStopOwned(ctx, store, instance); err != nil {
				return registryRuntimeView{}, err
			} else if claimed {
				return registryRuntimeView{}, scenarioruntime.ErrDemandStopOwned
			}
			// An interrupted explicit stop can be reconciled by another explicit
			// operation under the instance lock. It cannot serve as a reuse target.
			continue
		}
		if latest.InstanceID == "" || isNewerInstance(instance, latest) {
			latest = instance
		}
	}

	if latest.InstanceID == "" {
		// Only a single interrupted stop has an unambiguous provider inventory.
		// Demand-owned stops were excluded above.
		if len(instances) != 1 {
			return registryRuntimeView{Present: true}, nil
		}
		latest = instances[0]
	}
	providerClaims, err := store.ListPortClaims(ctx, scenarioruntime.PortClaimFilter{
		InstanceID: latest.InstanceID,
	})
	if err != nil {
		return registryRuntimeView{}, err
	}
	// Expired claims cannot advertise an endpoint, but retain the port that
	// must be checked before proving a crashed provider absent.
	var claims []scenarioruntime.PortClaim
	for _, claim := range providerClaims {
		if scenarioruntime.IsActivePortClaimStatus(claim.Status) {
			claims = append(claims, claim)
		}
	}
	refs, err := store.ListProcessRefs(ctx, latest.InstanceID)
	if err != nil {
		return registryRuntimeView{}, err
	}
	health, err := store.GetHealthSnapshot(ctx, latest.InstanceID)
	if err != nil && !errors.Is(err, scenarioruntime.ErrNotFound) {
		return registryRuntimeView{}, err
	}

	host, err := deps.hostSession(ctx, r.Home)
	if err != nil {
		return registryRuntimeView{}, fmt.Errorf("resolve host session: %w", err)
	}
	// Only Known/Listening is read below, so skip attribution and the
	// subprocess it costs.
	snapshot := network.CaptureTCPListenerPorts()
	absent := providerKnownAbsent(item, latest, host.BootID, providerClaims, refs, snapshot.Listening, process.IsPIDRunning)
	if latest.Status == scenarioruntime.StatusStopping {
		// Never reuse a stopping instance. Normal teardown still verifies
		// process ownership before completing the interrupted stop.
		return registryRuntimeView{Present: true, ProviderAbsent: absent}, nil
	}
	reconciled := scenarioruntime.ReconcileRuntime(scenarioruntime.ReconcileInput{
		Now:           time.Now().UTC(),
		CurrentBootID: host.BootID,
		Instance:      latest,
		Claims:        claims,
		ProcessRefs:   refs,
		Processes:     scenarioruntime.ProcessEvidenceForInstance(latest, refs, process.IsPIDRunning),
		Listeners: scenarioruntime.ListenerEvidenceFromClaims(claims, refs, func(port int) scenarioruntime.ListenerEvidence {
			state := snapshot.Listening(port)
			if !state.Known {
				return scenarioruntime.ListenerEvidence{Known: false}
			}
			return scenarioruntime.ListenerEvidence{Known: true, Listening: state.Listening}
		}),
	})

	view := registryRuntimeView{
		Present:        true,
		Authoritative:  reconciled.Authoritative,
		Instance:       latest,
		HealthStatus:   health.Status,
		ProviderAbsent: absent,
	}
	if !reconciled.Authoritative {
		if reconciled.Classification == scenarioruntime.ReconcileUnverified {
			view.UnverifiedReason = reconciled.Reason
		}
		return view, nil
	}
	authClaims := make([]scenarioruntime.PortClaim, 0, len(reconciled.Claims))
	ports := map[string]int{}
	for _, claim := range reconciled.Claims {
		if !claim.Authoritative {
			continue
		}
		authClaims = append(authClaims, claim.Claim)
		if claim.Claim.Port <= 0 {
			continue
		}
		key := claim.Claim.EnvVar
		if key == "" {
			key = item.Manifest.PortEnvVar(claim.Claim.PortName)
		}
		if key == "" {
			continue
		}
		if _, exists := ports[key]; !exists {
			ports[key] = claim.Claim.Port
		}
	}
	view.Claims = authClaims
	view.Ports = ports
	return view, nil
}

func isNewerInstance(candidate, current scenarioruntime.Instance) bool {
	if candidate.Generation != current.Generation {
		return candidate.Generation > current.Generation
	}
	if !candidate.UpdatedAt.Equal(current.UpdatedAt) {
		return candidate.UpdatedAt.After(current.UpdatedAt)
	}
	return candidate.InstanceID > current.InstanceID
}
