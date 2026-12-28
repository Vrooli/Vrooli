package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Build history expires. A ZIP's verification receipt lives as long as the
// release and remains addressable without loading the whole archive at startup.
func (bm *BuildManager) receiptPath(id string) (string, error) {
	if !filepath.IsLocal(id) || filepath.Base(id) != id || id == "." {
		return "", fmt.Errorf("invalid release build ID %q", id)
	}
	return filepath.Join(filepath.Dir(bm.statePath), ".releases", id+".json"), nil
}

func (bm *BuildManager) archiveRelease(build *ExtensionBuild) error {
	if bm.statePath == "" || build.Status != ExtensionBuildReady || build.ArtifactPath == "" {
		return nil
	}
	path, err := bm.receiptPath(build.BuildID)
	if err != nil {
		return err
	}
	receipt := ExtensionBuild{
		BuildID: build.BuildID, ScenarioName: build.ScenarioName, Status: build.Status,
		Config: ExtensionConfig{Version: build.Config.Version}, CreatedAt: build.CreatedAt, CompletedAt: build.CompletedAt,
		ArtifactPath: build.ArtifactPath, ArtifactBytes: build.ArtifactBytes,
		ArtifactSHA256: build.ArtifactSHA256, ManifestSHA256: build.ManifestSHA256,
	}
	raw, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", raw, 0600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func (bm *BuildManager) archivedRelease(id string) (*ExtensionBuild, bool) {
	if bm.statePath == "" {
		return nil, false
	}
	path, err := bm.receiptPath(id)
	if err != nil {
		return nil, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var build ExtensionBuild
	if json.Unmarshal(raw, &build) != nil || build.BuildID != id || build.Status != ExtensionBuildReady {
		return nil, false
	}
	return &build, true
}
