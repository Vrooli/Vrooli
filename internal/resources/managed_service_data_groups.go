package resources

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/artifactlock"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/packages/capacity"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

// ensureManagedServiceDataArtifacts stages model and other non-executable
// inputs below RESOURCE_DATA_DIR. They use the same host-fact selection and
// digest verification as the launch artifact, but never become executable or
// part of the supervisor's launch path.
//
//nolint:gocyclo // managed-service data acquisition coordinates declaration, cache, fetch, and verification states.
func ensureManagedServiceDataArtifacts(ctx context.Context, controller *Controller, manifest ResourceManifest) error {
	return acquireManagedServiceDataArtifacts(ctx, controller, manifest, selectDataArtifacts(manifest, ""), 0)
}

// AcquireManagedServiceDataGroup acquires only a declared group. It cannot
// introduce arbitrary URLs, executable inputs, or a parallel download lock.
func (c *Controller) AcquireManagedServiceDataGroup(ctx context.Context, name, group string) (int, error) {
	if group == "" {
		return 0, fmt.Errorf("a declared data group is required")
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}

	manifest, err := c.ResourceManifest(name)
	if err != nil {
		return 0, err
	}
	selected := selectDataArtifacts(manifest, group)
	if len(selected) == 0 {
		return 0, fmt.Errorf("resource %s has no declared data group %q", name, group)
	}
	release, err := acquireManagedServiceLifecycleLock(ctx, manifest.Name)
	if err != nil {
		return 0, err
	}
	defer release()
	if err := acquireManagedServiceDataArtifacts(ctx, c, manifest, selected, time.Second); err != nil {
		return 0, err
	}
	return len(selected), nil
}

// ManagedDataGroupPreview describes the additional disk request for a declared group.
type ManagedDataGroupPreview struct {
	Resource  string                 `json:"resource"`
	Group     string                 `json:"group"`
	Status    string                 `json:"status"`
	Artifacts int                    `json:"artifacts"`
	Paths     []capacity.DiskJobPath `json:"paths"`
}

// PreviewManagedServiceDataGroup calculates the owner's fresh disk request
// without a network probe, installation or capacity reservation.
func (c *Controller) PreviewManagedServiceDataGroup(ctx context.Context, name, group string) (ManagedDataGroupPreview, error) {
	return c.previewManagedServiceDataGroup(ctx, name, group, managedDataFreshPreview, "fresh_data_preview")
}

// PreviewManagedServiceDataGroupReuse checks existing artifacts by digest and
// calculates the disk request for remaining data without changing local state.
func (c *Controller) PreviewManagedServiceDataGroupReuse(ctx context.Context, name, group string) (ManagedDataGroupPreview, error) {
	return c.previewManagedServiceDataGroup(ctx, name, group, managedDataReusePreview, "reuse_data_preview")
}

func (c *Controller) previewManagedServiceDataGroup(ctx context.Context, name, group string, mode managedDataPlanMode, status string) (ManagedDataGroupPreview, error) {
	var preview ManagedDataGroupPreview
	if strings.TrimSpace(group) == "" {
		return preview, fmt.Errorf("a declared data group is required")
	}
	manifest, err := c.ResourceManifest(name)
	if err != nil {
		return preview, err
	}
	selected := selectDataArtifacts(manifest, group)
	if len(selected) == 0 {
		return preview, fmt.Errorf("resource %s has no declared data group %q", name, group)
	}
	dataRoot := strings.TrimSpace(managedServiceEnvValues(resourceEnvForResource(c.Root, c.Home, name))["RESOURCE_DATA_DIR"])
	if dataRoot == "" {
		return preview, fmt.Errorf("managed-service data artifacts require RESOURCE_DATA_DIR")
	}
	snapshot, err := hostinventory.Collect(ctx)
	if err != nil {
		return preview, fmt.Errorf("collect host facts for %s data artifacts: %w", name, err)
	}
	facts := c.AcquisitionFactsWithOperatorPreference(ctx, snapshot.AcceleratorFacts())
	plans, err := planManagedDataArtifactsWithMode(ctx, c.Root, manifest, dataRoot, selected, facts, mode)
	if err != nil {
		return preview, err
	}
	paths, err := managedDataDiskPaths(plans)
	if err != nil {
		return preview, err
	}
	return ManagedDataGroupPreview{Resource: name, Group: group, Status: status, Artifacts: len(plans), Paths: paths}, nil
}

func verifyManagedServiceDataGroupAvailability(ctx context.Context, manifest ResourceManifest) error {
	return checkManagedServiceDataGroups(ctx, manifest, nil)
}

func verifyManagedRestartDataGroups(ctx context.Context, c *Controller, manifest ResourceManifest) error {
	if manifest.ManagedService == nil || manifest.ManagedService.MinimumDataGroups == 0 {
		return nil
	}
	snapshot, err := hostinventory.Collect(ctx)
	if err != nil {
		return err
	}
	facts := c.AcquisitionFactsWithOperatorPreference(ctx, snapshot.AcceleratorFacts())
	return checkManagedServiceDataGroups(ctx, manifest, func(path string, artifact resourcedeployment.ManagedServiceDataArtifact) error {
		if artifact.Acquisition == nil {
			return errors.New("missing data acquisition declaration")
		}
		target, err := artifact.Acquisition.Resolve(facts)
		if err != nil {
			return err
		}
		if target.Unsupported != "" || artifact.Acquisition.EffectiveKind(target) != "url" {
			return errors.New("unsupported data acquisition target")
		}
		return verifyManagedServiceDataArtifact(ctx, path, strings.ToLower(strings.TrimSpace(target.Layout)), target)
	})
}

func checkManagedServiceDataGroups(ctx context.Context, manifest ResourceManifest, verify func(string, resourcedeployment.ManagedServiceDataArtifact) error) error {
	if manifest.ManagedService == nil || manifest.ManagedService.MinimumDataGroups == 0 {
		return nil
	}
	release, err := artifactlock.AcquireContext(ctx, "resource-data:"+manifest.Name)
	if err != nil {
		return err
	}
	defer release()
	paths, err := resourceStoragePaths(manifest.Name)
	if err != nil {
		return err
	}
	groups := map[string]bool{}
	var verificationFailure error
	for _, artifact := range manifest.ManagedService.DataArtifacts {
		if artifact.Group == "" || artifact.AcquisitionMode != "on-demand" {
			continue
		}
		if _, seen := groups[artifact.Group]; !seen {
			groups[artifact.Group] = true
		}
		if !groups[artifact.Group] {
			continue
		}
		path := filepath.Join(paths.DataDir, filepath.FromSlash(artifact.Path))
		stat, err := os.Lstat(path)
		if err != nil || stat.Mode()&os.ModeSymlink != 0 || !(stat.IsDir() || stat.Mode().IsRegular()) || (artifact.SizeBytes > 0 && stat.Size() != artifact.SizeBytes) {
			groups[artifact.Group] = false
			continue
		}
		if verify != nil {
			err := validateManagedDataPath(paths.DataDir, path)
			if err == nil {
				err = verify(path, artifact)
			}
			if err != nil {
				groups[artifact.Group] = false
				if verificationFailure == nil {
					verificationFailure = fmt.Errorf("verify data group %q artifact %q: %w", artifact.Group, artifact.Name, err)
				}
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	available := 0
	for _, complete := range groups {
		if complete {
			available++
		}
	}
	if available < manifest.ManagedService.MinimumDataGroups {
		return errors.Join(fmt.Errorf("resource %s requires %d acquired data group(s), found %d; use vrooli resource acquisition data %s --group GROUP before start", manifest.Name, manifest.ManagedService.MinimumDataGroups, available, manifest.Name), verificationFailure)
	}
	return nil
}

func selectDataArtifacts(manifest ResourceManifest, group string) []resourcedeployment.ManagedServiceDataArtifact {
	if manifest.ManagedService == nil {
		return nil
	}
	var selected []resourcedeployment.ManagedServiceDataArtifact
	for _, artifact := range manifest.ManagedService.DataArtifacts {
		if group != "" && artifact.Group == group || group == "" && artifact.AcquisitionMode != "on-demand" {
			selected = append(selected, artifact)
		}
	}
	return selected
}

func acquireManagedServiceDataArtifacts(ctx context.Context, controller *Controller, manifest ResourceManifest, declarations []resourcedeployment.ManagedServiceDataArtifact, lockWait time.Duration) error {
	if manifest.ManagedService == nil || len(declarations) == 0 {
		return nil
	}
	env := managedServiceEnvValues(resourceEnvForResource(controller.Root, controller.Home, manifest.Name))
	dataRoot := strings.TrimSpace(env["RESOURCE_DATA_DIR"])
	if dataRoot == "" {
		return fmt.Errorf("managed-service data artifacts require RESOURCE_DATA_DIR")
	}
	lockCtx := ctx
	cancelLock := func() {}
	if lockWait > 0 {
		lockCtx, cancelLock = context.WithTimeout(ctx, lockWait)
	}
	release, err := artifactlock.AcquireContext(lockCtx, "resource-data:"+manifest.Name)
	cancelLock()
	if err != nil {
		return fmt.Errorf("resource %s data is busy or acquisition was cancelled: %w", manifest.Name, err)
	}
	defer release()

	snapshot, err := hostinventory.Collect(ctx)
	if err != nil {
		return fmt.Errorf("collect host facts for %s data artifacts: %w", manifest.Name, err)
	}
	facts := controller.AcquisitionFactsWithOperatorPreference(ctx, snapshot.AcceleratorFacts())
	if managedResidentDowngrade(manifest) {
		// A placement callback must be possible with the current model
		// files. Refuse missing or changed pins before draining the worker.
		missing, err := planManagedDataArtifactsWithMode(ctx, controller.Root, manifest, dataRoot, declarations, facts, managedDataReusePreview)
		if err != nil {
			return err
		}
		if len(missing) != 0 {
			return fmt.Errorf("cannot change %s placement without acquiring data artifact %s", manifest.Name, missing[0].name)
		}
		return nil
	}
	artifacts, err := planManagedDataArtifacts(ctx, controller.Root, manifest, dataRoot, declarations, facts)
	if err != nil {
		return err
	}
	if len(artifacts) != 0 {
		if err := controller.acquireAdmittedManagedData(ctx, manifest.Name, artifacts); err != nil {
			return err
		}
	}
	if err := noteModelCachesLocked(manifest, modelCacheEventInstalled, declarations); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "warning: model-cache usage not recorded; cleanup remains protected: %s\n", err)
	}
	return nil
}
