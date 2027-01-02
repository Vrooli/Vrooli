package resources

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"

	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

// UnconfiguredManagedService identifies a private service that has never
// been selected or provisioned. An unavailable endpoint is not proof of
// absence. Existing data, an explicit choice, a broken installation or an
// unreadable state must retain the binding and its normal failure behavior.
func (c *Controller) UnconfiguredManagedService(ctx context.Context, name string) bool {
	manifest, err := c.ResourceManifest(name)
	if err != nil || manifest.ManagedService == nil || manifest.ManagedService.Acquisition == nil {
		return false
	}
	mode, err := managedServiceProvider(manifest, nil)
	if err != nil || mode != resourcedeployment.ProviderManagedPrivate {
		return false
	}
	settings, err := c.operatorStateService().Effective(ctx)
	if err != nil {
		return false
	}
	if _, selected := settings.Resources[name]; selected {
		return false
	}
	artifact, err := managedServiceArtifactPath(c, manifest)
	if err != nil {
		return false
	}
	if _, err := os.Lstat(artifact); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	paths, err := resourceStoragePaths(name)
	if err != nil {
		return false
	}
	for _, dir := range []string{paths.DataDir, paths.ConfigDir, paths.StateDir, paths.CredentialDir} {
		if !emptyServiceDirectory(dir) {
			return false
		}
	}
	return true
}

// Supervisor inspection can create empty directories before a first install.
func emptyServiceDirectory(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return errors.Is(err, fs.ErrNotExist)
	}
	if !info.IsDir() {
		return false
	}
	dir, err := os.Open(path)
	if err != nil {
		return false
	}
	defer dir.Close()
	_, err = dir.Readdirnames(1)
	return errors.Is(err, io.EOF)
}
