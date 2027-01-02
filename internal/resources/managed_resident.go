package resources

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/internal/accel"
	"github.com/vrooli/vrooli/internal/capacity"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
)

// The broker owns the generation-guarded claim transition. Its CPU callback
// may reuse an installation, but it cannot acquire a different one.
func managedResidentDowngrade(manifest ResourceManifest) bool {
	return hasManagedResident(manifest) && os.Getenv("VROOLI_CAPACITY_DEGRADE") == "1"
}

// The executable may already be current if the old controller refreshed the
// resource CLI. A drained restart must still replace an activity-only edge.
func needsResidentEdgeUpgrade(resource, dir string, pid int) bool {
	if !activityedge.RequiresResidentAdmission(resource) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	enabled, err := residentAdmissionSupported(ctx, resource, dir, pid)
	return err == nil && !enabled
}

func residentAdmissionSupported(ctx context.Context, resource, dir string, pid int) (bool, error) {
	edge, err := cliutil.ObserveProcessBinding(pid)
	if err != nil {
		return false, err
	}
	return activityedge.ControlSocketSupportsResidentAdmission(ctx, filepath.Join(dir, "activity-edge.control.sock"), resource, edge)
}

// RequireManagedResidentEdge protects capacity callbacks that depend on the
// current placement protocol. A new resource CLI can run with an older
// controller, which would restage a CPU artifact during the downgrade.
func RequireManagedResidentEdge(ctx context.Context, resource string) error {
	if !activityedge.RequiresResidentAdmission(resource) {
		return fmt.Errorf("no managed admission edge for %q", resource)
	}
	dir, err := resolveCompanionDir(resource)
	if err != nil {
		return err
	}
	pid, ok := readCompanionPID(filepath.Join(dir, "activity-edge.pid"))
	if !ok || pid <= 1 {
		return fmt.Errorf("cannot verify %s managed activity edge", resource)
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	enabled, err := residentAdmissionSupported(ctx, resource, dir, pid)
	if err != nil {
		return fmt.Errorf("verify %s managed activity edge: %w", resource, err)
	}
	if !enabled {
		return fmt.Errorf("%s capacity downgrade requires a managed restart with the updated controller and resource CLI", resource)
	}
	return nil
}

// bindManagedResident hands the verified placement to the stable edge. A new
// worker or bridge invalidates the binding even when a PID gets reused.
func bindManagedResident(ctx context.Context, manifest ResourceManifest, supervisor *ManagedServiceSupervisor) error {
	if !hasManagedResident(manifest) {
		return nil
	}
	placement, err := observeManagedResident(ctx, manifest, supervisor)
	if err != nil {
		return err
	}
	dir, err := resolveCompanionDir(manifest.Name)
	if err != nil {
		return err
	}
	// Broker callbacks commit their own generation-checked transition. A
	// direct CPU start/restart must also clear the previous worker's VRAM.
	if placement.CPU && !managedResidentDowngrade(manifest) {
		store, err := capacity.NewSQLiteStore(ctx, capacity.Config{})
		if err != nil {
			return err
		}
		defer store.Close()
		if err := recordResidentCPU(ctx, store, manifest.Name); err != nil {
			return fmt.Errorf("record %s verified CPU placement: %w", manifest.Name, err)
		}
	}
	bindCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := activityedge.ControlSocketBindResident(bindCtx, filepath.Join(dir, "activity-edge.control.sock"), placement); err != nil {
		return fmt.Errorf("enroll %s private capacity edge (restart the resource to replace an older edge): %w", manifest.Name, err)
	}
	return nil
}

// Controller enrollment and resource-owned reconciliation share a single proof
// of who owns the endpoint and exactly which worker generation is behind it.
func observeManagedResident(ctx context.Context, manifest ResourceManifest, supervisor *ManagedServiceSupervisor) (activityedge.ResidentPlacement, error) {
	state, running, err := supervisor.Status()
	if err != nil || !running {
		return activityedge.ResidentPlacement{}, fmt.Errorf("verify %s resident ownership: running=%t err=%v", manifest.Name, running, err)
	}
	dir, err := resolveCompanionDir(manifest.Name)
	if err != nil {
		return activityedge.ResidentPlacement{}, err
	}
	network, err := readActivityEdgeNamespace(manifest)
	if err != nil {
		return activityedge.ResidentPlacement{}, err
	}
	edgePID, edgeOK := readCompanionPID(filepath.Join(dir, "activity-edge.pid"))
	bridgePID, bridgeOK := readCompanionPID(filepath.Join(dir, "upstream-bridge.pid"))
	if !bridgeOK || !edgeOK || !activityBridgeMatches(bridgePID, edgePID, network) ||
		!sameNetworkNamespace(bridgePID, network.ChildPID) || cliutil.ProcessParent(network.ChildPID) != state.PID {
		return activityedge.ResidentPlacement{}, fmt.Errorf("private %s bridge does not belong to the supervised worker and edge", manifest.Name)
	}
	owner, err := cliutil.ObserveProcessBinding(state.PID)
	if err != nil {
		return activityedge.ResidentPlacement{}, err
	}
	edge, err := cliutil.ObserveProcessBinding(edgePID)
	if err != nil {
		return activityedge.ResidentPlacement{}, err
	}
	bridge, err := cliutil.ObserveProcessBinding(bridgePID)
	if err != nil {
		return activityedge.ResidentPlacement{}, err
	}
	cpu := managedCPUInvocationObserved(manifest, state)
	selection, selected := ctx.Value(managedServiceBackendKey{}).(managedServiceBackend)
	if selected && selection.resource == manifest.Name && selection.backend == accel.BackendCPU && !cpu {
		return activityedge.ResidentPlacement{}, fmt.Errorf("cannot verify %s declared CPU invocation after startup", manifest.Name)
	}
	current, running, err := supervisor.Status()
	if err != nil || !running || !sameManagedServiceOwner(state, current) {
		return activityedge.ResidentPlacement{}, fmt.Errorf("%s managed process changed during placement verification", manifest.Name)
	}
	return activityedge.ResidentPlacement{Resource: manifest.Name, Edge: edge, Owner: owner, Bridge: bridge, CPU: cpu}, nil
}

func recordResidentCPU(ctx context.Context, store capacity.ClaimRepository, resource string) error {
	claims, err := store.ListClaims(ctx, capacity.ClaimFilter{
		OwnerKind: capacity.OwnerKindResource, OwnerID: resource,
		ResourceKind: capacity.ResourceKindVRAM, Statuses: capacity.ActiveClaimStatuses(),
	})
	if err != nil || len(claims) == 0 {
		return err
	}
	if len(claims) != 1 || claims[0].Protected || claims[0].ActivityState != capacity.ActivityIdle {
		return fmt.Errorf("expected one unprotected idle claim for %s", resource)
	}
	claim := claims[0]
	if claim.Status == capacity.StatusDegraded && claim.AmountBytes == 0 {
		return nil
	}
	_, err = store.DegradeClaim(ctx, claim.ClaimID, claim.Generation, string(accel.BackendCPU), 0)
	return err
}

// unloadManagedResident retains only the wake edge. The broker writes the
// unloaded step against its captured generation after successful return.
// An ordinary operator stop instead stops every companion and releases claims.
func unloadManagedResident(ctx context.Context, manifest ResourceManifest, supervisor *ManagedServiceSupervisor) error {
	if err := controlResourceActivityEdge(ctx, manifest.Name, "drain"); err != nil {
		return fmt.Errorf("drain %s before unload: %w", manifest.Name, err)
	}
	stopCtx, cancel := managedServiceStopContext(ctx, manifest)
	defer cancel()
	if err := stopManagedService(stopCtx, manifest, supervisor); err != nil {
		return fmt.Errorf("stop %s model server: %w", manifest.Name, err)
	}
	for _, c := range manifest.Companions {
		if c.Name != manifestpkg.ActivityEdgeCompanionName {
			if err := stopCompanion(manifest.Name, c); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("stop %s %s: %w", manifest.Name, c.Name, err)
			}
		}
	}
	return controlResourceActivityEdge(ctx, manifest.Name, "resume")
}
