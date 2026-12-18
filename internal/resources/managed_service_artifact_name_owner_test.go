package resources

import (
	"context"
	"path/filepath"
	"testing"
)

func TestManagedArtifactLifecycleCallersShareResourceNameFence(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_RESOURCE_ARTIFACT_DIR", filepath.Join(root, "artifacts"))
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", filepath.Join(root, "storage"))
	controller := NewController(filepath.Join(root, "repo"), filepath.Join(root, "home"))
	for _, name := range []string{"../victim", "/victim", "..", `nested\\resource`} {
		t.Run(name, func(t *testing.T) {
			if _, err := controller.StageManagedServiceArtifact(context.Background(), name, "1.0.0"); err == nil {
				t.Fatalf("staging accepted unsafe resource name %q", name)
			}
			if _, err := controller.PruneManagedServiceArtifacts(name, ArtifactRetentionOptions{Apply: true}); err == nil {
				t.Fatalf("retention accepted unsafe resource name %q", name)
			}
			manifest := managedServiceTestManifest("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
			manifest.Name = name
			if err := uninstallManagedServiceArtifact(context.Background(), controller, manifest); err == nil {
				t.Fatalf("uninstall accepted unsafe resource name %q", name)
			}
		})
	}
}
