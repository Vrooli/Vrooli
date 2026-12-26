package resources

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/binaryfetch"
)

// managedComposeManifest is the provenance record written beside a composed
// managed-service artifact (.vrooli-compose-manifest.json).
type managedComposeManifest struct {
	SchemaVersion string                       `json:"schema_version"`
	Platform      string                       `json:"platform"`
	Steps         []managedComposeManifestStep `json:"steps"`
}

type managedComposeManifestStep struct {
	Role         string `json:"role"`
	Kind         string `json:"kind"`
	Dest         string `json:"dest"`
	SourceDigest string `json:"source_digest,omitempty"`
}

const managedComposeManifestSchemaVersion = "v1"

func writeManagedComposeManifest(ctx context.Context, target binaryfetch.AcquisitionTarget, root, platform, resourceRoot string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	records := make([]managedComposeManifestStep, 0, len(target.Compose))
	for _, step := range target.Compose {
		digest := step.SHA256
		if step.Kind == "local" {
			if !filepath.IsLocal(filepath.FromSlash(step.Dest)) {
				return fmt.Errorf("local compose destination must stay within staging root")
			}
			value, err := managedRegularFileSHA256(ctx, filepath.Join(root, filepath.FromSlash(step.Dest)))
			if err != nil {
				return fmt.Errorf("hash staged local compose input %q: %w", step.Dest, err)
			}
			digest = value
		}
		if step.Kind == "python-wheels" {
			value, err := binaryfetch.FileDigestContext(ctx, filepath.Join(resourceRoot, filepath.FromSlash(step.Lockfile)))
			if err != nil {
				return err
			}
			digest = value
		}
		records = append(records, managedComposeManifestStep{Role: step.Role, Kind: step.Kind, Dest: step.Dest, SourceDigest: digest})
	}
	data, err := json.MarshalIndent(managedComposeManifest{SchemaVersion: managedComposeManifestSchemaVersion, Platform: platform, Steps: records}, "", "  ")
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, ".vrooli-compose-manifest.json"), append(data, '\n'), tuning.PermFile)
}

func managedRegularFileSHA256(ctx context.Context, path string) (string, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !before.Mode().IsRegular() {
		return "", fmt.Errorf("digest input %q is not a regular file", path)
	}
	sum, err := binaryfetch.FileDigestContext(ctx, path)
	if err != nil {
		return "", err
	}
	after, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !after.Mode().IsRegular() || !os.SameFile(before, after) {
		return "", fmt.Errorf("digest input %q changed during hashing", path)
	}
	return sum, nil
}

// Host-tool/state fingerprints historically follow final regular symlinks.
func managedFileSHA256(path string) (string, error) {
	return binaryfetch.FileDigestContext(context.Background(), path)
}
