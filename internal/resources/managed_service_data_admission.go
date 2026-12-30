package resources

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/tuning"
	"github.com/vrooli/vrooli/packages/capacity"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

const (
	managedDataHeartbeat     = 15 * time.Second
	managedDataLedgerTimeout = 10 * time.Second
	managedDataProbeTimeout  = 30 * time.Second
	managedDataFileOverhead  = binaryfetch.ManagedDataFileOverhead
	// Existing archive declarations predate expansion bounds. Allow for model
	// compression and small highly compressed support files when sizing them.
	legacyModelArchiveExpansion = 8
	legacyModelArchiveMinimum   = 64 << 20
	legacyModelArchiveEntries   = 4096
)

type managedDataArtifactPlan struct {
	name, path, source           string
	target                       binaryfetch.AcquisitionTarget
	spec                         binaryfetch.Target
	installedBytes, stagingBytes int64
}

type managedDataPlanMode uint8

const (
	managedDataAcquire managedDataPlanMode = iota
	managedDataFreshPreview
	managedDataReusePreview
)

func planManagedDataArtifacts(ctx context.Context, root string, manifest ResourceManifest, dataRoot string, declarations []resourcedeployment.ManagedServiceDataArtifact, facts binaryfetch.Facts) ([]managedDataArtifactPlan, error) {
	return planManagedDataArtifactsWithMode(ctx, root, manifest, dataRoot, declarations, facts, managedDataAcquire)
}

func planManagedDataArtifactsWithMode(ctx context.Context, root string, manifest ResourceManifest, dataRoot string, declarations []resourcedeployment.ManagedServiceDataArtifact, facts binaryfetch.Facts, mode managedDataPlanMode) ([]managedDataArtifactPlan, error) {
	// A runner can move XDG_DATA_HOME under its private runtime. A supervised
	// resource outlives that directory. Do not duplicate models there or point
	// a long-lived worker at files that run cleanup can remove. Never fall back
	// to the operator's store across a sandbox boundary.
	if runtimeRoot := strings.TrimSpace(os.Getenv("VROOLI_AGENT_RUNTIME_ROOT")); runtimeRoot != "" && len(declarations) > 0 {
		if rel, err := filepath.Rel(runtimeRoot, dataRoot); err == nil && filepath.IsLocal(rel) {
			return nil, fmt.Errorf("resource %s data directory %q is inside a private agent runtime; acquire managed data from the owning host or an independently provisioned resource storage root", manifest.Name, dataRoot)
		}
	}
	var plans []managedDataArtifactPlan
	for _, artifact := range declarations {
		plan, err := planManagedDataArtifact(ctx, root, manifest, dataRoot, artifact, facts, mode)
		if err != nil {
			return nil, fmt.Errorf("plan %s data artifact: %w", artifact.Name, err)
		}
		if plan != nil {
			plans = append(plans, *plan)
		}
	}
	return plans, nil
}

func planManagedDataArtifact(ctx context.Context, root string, manifest ResourceManifest, dataRoot string, artifact resourcedeployment.ManagedServiceDataArtifact, facts binaryfetch.Facts, mode managedDataPlanMode) (*managedDataArtifactPlan, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if artifact.Acquisition == nil {
		return nil, errors.New("data artifact is missing its acquisition declaration")
	}
	target, err := artifact.Acquisition.Resolve(facts)
	if err != nil {
		return nil, err
	}
	if target.Unsupported != "" {
		return nil, errors.New(target.Unsupported)
	}
	if artifact.Acquisition.EffectiveKind(target) != "url" {
		return nil, errors.New("managed data acquisition requires a URL artifact")
	}
	path := filepath.Join(dataRoot, filepath.FromSlash(artifact.Path))
	if err := validateManagedDataPath(dataRoot, path); err != nil {
		return nil, err
	}
	layout := strings.ToLower(strings.TrimSpace(target.Layout))
	if layout == "" {
		layout = managedServiceAcquisitionFile
	}
	if mode != managedDataFreshPreview && verifyManagedServiceDataArtifact(ctx, path, layout, target) == nil {
		if mode == managedDataReusePreview {
			return nil, nil
		}
		digest := target.SHA256
		if target.ArtifactSHA256 != "" {
			digest = target.ArtifactSHA256
		}
		return nil, writeDataArtifactChecksum(path, layout, digest)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	plan := &managedDataArtifactPlan{name: artifact.Name, path: path, target: target, spec: binaryfetch.Target{
		Name: filepath.Base(path), URL: target.URL, SHA256: target.SHA256,
		Archive: target.Archive, Layout: layout, BinPath: target.BinPath, Mode: target.Mode,
		DownloadBytes: target.DownloadBytes, MaxExpandedBytes: target.MaxExpandedBytes, MaxEntries: target.MaxEntries,
		ExpandedSHA256: target.ArtifactSHA256,
	}}
	archive := strings.ToLower(strings.TrimSpace(target.Archive))
	archived := archive != "" && archive != "none"
	if archived && layout == managedServiceAcquisitionFile && target.ArtifactSHA256 == "" {
		return nil, errors.New("archived file target requires artifact_sha256 for the extracted file")
	}
	if !archived && layout == managedServiceAcquisitionFile {
		source := filepath.Join(root, "resources", manifest.Name, "artifacts", filepath.Base(path))
		if info, err := os.Lstat(source); mode != managedDataFreshPreview && err == nil && info.Mode().IsRegular() && info.Size() > 0 &&
			binaryfetch.VerifyArtifactContext(ctx, source, layout, target.SHA256) == nil {
			plan.source = source
			if plan.spec.DownloadBytes == 0 {
				plan.spec.DownloadBytes = info.Size()
			}
		}
		if artifact.SizeBytes > 0 {
			if plan.spec.DownloadBytes > 0 && plan.spec.DownloadBytes != artifact.SizeBytes {
				return nil, errors.New("installed size differs from the pinned raw download size")
			}
			plan.spec.DownloadBytes = artifact.SizeBytes
		}
	}
	if mode != managedDataAcquire && plan.source == "" {
		if plan.spec.DownloadBytes <= 0 {
			return nil, errors.New("data preview requires a declared download size")
		}
		if archived && (plan.spec.MaxExpandedBytes <= 0 || plan.spec.MaxEntries <= 0) {
			return nil, errors.New("archived data preview requires declared extraction bounds")
		}
	} else if mode == managedDataAcquire && plan.source == "" {
		auth, err := resolveAcquisitionAuthorization(ctx, manifest, target)
		if err != nil {
			return nil, err
		}
		plan.spec.Authorization = auth
		if plan.spec.DownloadBytes == 0 {
			probeCtx, stop := context.WithTimeout(ctx, managedDataProbeTimeout)
			size, err := binaryfetch.ProbeDownloadSize(probeCtx, plan.spec)
			stop()
			if err != nil {
				return nil, fmt.Errorf("determine bounded download bytes; supply download_bytes for this target: %w", err)
			}
			plan.spec.DownloadBytes = size
		}
	}
	if err := plan.size(archived); err != nil {
		return nil, err
	}
	return plan, nil
}

func validateManagedDataPath(root, path string) error {
	relative, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(relative) || relative == "." {
		return fmt.Errorf("data artifact path %s must be below RESOURCE_DATA_DIR", path)
	}
	// Storage configuration selects the resource root. Internal symlinks
	// cannot redirect staged or installed bytes to an unreserved write path.
	for candidate := path; candidate != filepath.Clean(root); candidate = filepath.Dir(candidate) {
		info, err := os.Lstat(candidate)
		switch {
		case os.IsNotExist(err):
		case err != nil:
			return err
		case info.Mode()&os.ModeSymlink != 0:
			return fmt.Errorf("data artifact path %s contains a symlink", candidate)
		}
	}
	return nil
}

func (p *managedDataArtifactPlan) size(archived bool) error {
	if p.spec.DownloadBytes <= 0 {
		return errors.New("download size must be positive")
	}
	if !archived {
		installedBytes, err := binaryfetch.PlanRawManagedDataFile(p.spec.DownloadBytes)
		p.installedBytes = installedBytes
		return err
	}
	if p.spec.MaxExpandedBytes == 0 && p.spec.MaxEntries == 0 {
		if p.spec.DownloadBytes > math.MaxInt64/legacyModelArchiveExpansion {
			return errors.New("archive expansion bound overflows")
		}
		p.spec.MaxExpandedBytes = max(legacyModelArchiveMinimum, p.spec.DownloadBytes*legacyModelArchiveExpansion)
		p.spec.MaxEntries = legacyModelArchiveEntries
	}
	var err error
	p.installedBytes, p.stagingBytes, err = binaryfetch.PlanArchivedManagedData(
		p.spec.DownloadBytes, p.spec.MaxExpandedBytes, p.spec.MaxEntries,
		p.spec.Layout == managedServiceAcquisitionFile && p.spec.Archive != binaryfetch.SingleZstdFile)
	return err
}

func addManagedDataBytes(a, b int64) (int64, error) {
	if a < 0 || b < 0 || a > math.MaxInt64-b {
		return 0, errors.New("managed data peak exceeds the supported byte range")
	}
	return a + b, nil
}

func managedDataDiskPaths(plans []managedDataArtifactPlan) ([]capacity.DiskJobPath, error) {
	type pathPeak struct{ installed, peak int64 }
	peaks := make(map[string]pathPeak)
	for _, plan := range plans {
		parent := filepath.Dir(plan.path)
		size, err := addManagedDataBytes(peaks[parent].installed, plan.installedBytes)
		if err != nil {
			return nil, err
		}
		peak, err := addManagedDataBytes(size, plan.stagingBytes)
		if err != nil {
			return nil, err
		}
		peaks[parent] = pathPeak{installed: size, peak: max(peak, peaks[parent].peak)}
	}
	paths := make([]capacity.DiskJobPath, 0, len(peaks))
	for parent, peak := range peaks {
		paths = append(paths, capacity.DiskJobPath{Path: parent, Role: "model data and staging", PeakBytes: peak.peak})
	}
	sort.Slice(paths, func(i, j int) bool { return paths[i].Path < paths[j].Path })
	return paths, nil
}

func (c *Controller) acquireAdmittedManagedData(ctx context.Context, name string, artifacts []managedDataArtifactPlan) error {
	paths, err := managedDataDiskPaths(artifacts)
	if err != nil {
		return err
	}
	admitter := c.managedDataDiskAdmitter
	if admitter == nil {
		broker, err := capacity.NewBroker(ctx, "")
		if err != nil {
			return fmt.Errorf("open shared disk admission for %s data: %w", name, err)
		}
		defer broker.Close()
		admitter = broker
	}

	lease, err := admitter.ReserveDiskJob(ctx, capacity.DiskJobRequest{
		OwnerID: "resource:" + name, JobID: "data-" + time.Now().UTC().Format("20060102T150405.000000000"), Paths: paths,
	})
	if err != nil {
		return fmt.Errorf("reserve shared disk for %s data acquisition: %w", name, err)
	}
	leaseID := lease.Reservation().ID
	workCtx, stop := context.WithCancelCause(ctx)
	heartbeatDone := make(chan struct{})
	go heartbeatManagedDataLease(workCtx, lease, stop, heartbeatDone, managedDataHeartbeat)
	var workErr error
	for _, artifact := range artifacts {
		if workErr = installAdmittedManagedData(workCtx, artifact, leaseID); workErr != nil {
			workErr = fmt.Errorf("acquire %s data artifact: %w", artifact.name, workErr)
			break
		}
	}
	stop(nil)
	<-heartbeatDone
	cause := context.Cause(workCtx)
	if cause == context.Canceled {
		cause = ctx.Err()
	}
	if cause != nil && !errors.Is(workErr, cause) {
		workErr = errors.Join(workErr, cause)
	}
	if errors.Is(workErr, errManagedDataCleanup) {
		return fmt.Errorf("disk lease %s retained for cleanup: %w", leaseID, workErr)
	}
	completeCtx, finish := context.WithTimeout(context.WithoutCancel(ctx), managedDataLedgerTimeout)
	defer finish()
	if _, err := lease.Complete(completeCtx); err != nil {
		return errors.Join(workErr, fmt.Errorf("complete shared data disk lease %s: %w", leaseID, err))
	}
	return workErr
}

func heartbeatManagedDataLease(ctx context.Context, lease capacity.DiskJobLease, stop context.CancelCauseFunc, done chan<- struct{}, interval time.Duration) {
	defer close(done)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			heartbeatCtx, finish := context.WithTimeout(ctx, managedDataLedgerTimeout)
			err := lease.Heartbeat(heartbeatCtx)
			finish()
			if err != nil {
				stop(fmt.Errorf("renew shared model data disk lease %s: %w", lease.Reservation().ID, err))
				return
			}
		}
	}
}

var errManagedDataCleanup = errors.New("unverified model data staging cleanup")

func installAdmittedManagedData(ctx context.Context, artifact managedDataArtifactPlan, leaseID string) (result error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	parent := filepath.Dir(artifact.path)
	if err := os.MkdirAll(parent, tuning.PermDir); err != nil {
		return err
	}
	scratch, err := os.MkdirTemp(parent, ".managed-data-"+leaseID+"-*")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(scratch); err != nil {
			result = errors.Join(result, fmt.Errorf("%w at %s: %w", errManagedDataCleanup, scratch, err))
		}
	}()
	spec := artifact.spec
	spec.ScratchDir = scratch
	if spec.Layout == managedServiceAcquisitionDir {
		stage := filepath.Join(scratch, "tree")
		if _, err := binaryfetch.FetchDir(ctx, spec, stage, nil); err != nil {
			return err
		}
		receipt, err := acquiredDataTreeReceipt(ctx, stage, artifact.target)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := installManagedServiceDataTree(artifact.path, stage, spec.BinPath); err != nil {
			return err
		}
		return writeDataArtifactTreeReceipt(managedServiceDataTreeReceiptPath(artifact.path, spec.SHA256), receipt)
	}

	staged := filepath.Join(scratch, spec.Name)
	if artifact.source != "" {
		if err := copyDataArtifact(ctx, artifact.source, staged, spec.DownloadBytes); err != nil {
			return err
		}
	} else if _, err := binaryfetch.FetchData(ctx, spec, scratch, nil); err != nil {
		return err
	}
	if artifact.source != "" || (artifact.target.ArtifactSHA256 != "" && !strings.EqualFold(artifact.target.ArtifactSHA256, spec.SHA256)) {
		if err := verifyManagedServiceDataArtifact(ctx, staged, spec.Layout, artifact.target); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(staged, artifact.path); err != nil {
		return err
	}
	digest := spec.SHA256
	if artifact.target.ArtifactSHA256 != "" {
		digest = artifact.target.ArtifactSHA256
	}
	return writeDataArtifactChecksum(artifact.path, spec.Layout, digest)
}
