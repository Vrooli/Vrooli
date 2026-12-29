package pipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"

	"scenario-to-desktop-api/generation"
	"scenario-to-desktop-api/shared/validation"
	"scenario-to-desktop-api/storagepaths"
)

// Local builds can reuse a release directory prepared with vrooli-dist. The
// resolve stage still verifies the manifest, each file and the service pins.
// Production always needs an explicit release directory and its signature.
func defaultPrivateResources(config *PipelineConfig) {
	if config.ResourceArtifactRoot != "" || !privateStage(config) || len(config.Platforms) != 1 {
		return
	}
	platform, err := resourcedeployment.ParsePlatform(config.Platforms[0])
	if err != nil {
		return
	}
	locator, err := storagepaths.NewLocator()
	if err != nil {
		return
	}
	root, err := locator.PrivateResourceRoot()
	if err != nil {
		return
	}
	dir := filepath.Join(root, platform.String())
	if info, err := os.Lstat(filepath.Join(dir, "release-manifest.json")); err == nil && info.Mode().IsRegular() {
		config.ResourceArtifactRoot = dir
	}
}

func privateStage(c *PipelineConfig) bool {
	return c != nil && isStagingLocation(c.LocationMode) && c.ArtifactTrustMode == resourcedeployment.ArtifactTrustDevelopmentLocal && (c.Sign == nil || !*c.Sign) && !c.Publish && c.DeployConfig == nil
}

// Resolve only the recorded installer under this job's staging directory.
// A path supplied by the HTTP caller or a scan for the newest file would
// silently substitute bytes when another build finishes.
func stagedInstaller(id string, config *PipelineConfig, target, path string) (*os.File, error) {
	platform, err := resourcedeployment.ParsePlatform(target)
	ext := map[string]string{"linux": ".AppImage", "windows": ".exe", "macos": ".dmg"}[platform.OS]
	if err != nil || ext == "" || !privateStage(config) || !validation.IsSafeScenarioName(config.ScenarioName) ||
		len(config.Platforms) != 1 || target != config.Platforms[0] || filepath.Ext(path) != ext {
		return nil, os.ErrInvalid
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, os.ErrInvalid
	}
	strategy := config.StrategyID
	if strategy == "" {
		strategy = generation.DefaultStrategyID
	}
	output, err := generation.StrategyOutputName(strategy)
	if err != nil {
		return nil, err
	}
	locator, err := storagepaths.NewLocator()
	if err != nil {
		return nil, err
	}
	base, err := locator.StagingRoot()
	if err != nil {
		return nil, err
	}
	relative := filepath.Join(config.ScenarioName, id, "platforms", output, "dist-electron", filepath.Base(path))
	if filepath.Join(base, relative) != path {
		return nil, os.ErrInvalid
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Lstat(relative)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
		return nil, os.ErrNotExist
	}
	return root.Open(relative)
}

func installerDigest(f *os.File) (string, int64) {
	hash := sha256.New()
	n, err := io.Copy(hash, f)
	if err != nil || n <= 0 {
		return "", 0
	}
	return hex.EncodeToString(hash.Sum(nil)), n
}

func privateInstallerDigest(id string, config *PipelineConfig, files map[string]string) (string, int64) {
	if !privateStage(config) || len(config.Platforms) != 1 {
		return "", 0
	}
	target := config.Platforms[0]
	f, err := stagedInstaller(id, config, target, files[target])
	if err != nil {
		return "", 0
	}
	defer f.Close()
	return installerDigest(f)
}

// ServePrivateInstaller is the raw-byte companion to PipelineService.Get.
// The pipeline records its digest before completion. Eviction, legacy jobs or
// changed bytes leave completion intact but withdraw the download.
func (h *Handler) ServePrivateInstaller(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if _, err := authn.RequireCapability(r.Context(), "scenario-to-desktop:read"); err != nil {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	id, target := mux.Vars(r)["id"], mux.Vars(r)["target"]
	s, ok := h.orchestrator.GetStatus(id)
	if !ok || s == nil || s.PipelineID != id || s.Status != StatusCompleted || s.InstallerSHA256 == "" || s.Config == nil || s.ScenarioName != s.Config.ScenarioName {
		http.NotFound(w, r)
		return
	}
	f, err := stagedInstaller(id, s.Config, target, s.FinalArtifacts[target])
	if err != nil {
		http.Error(w, "installer no longer retained", http.StatusGone)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	digest, size := installerDigest(f)
	if err != nil || !info.Mode().IsRegular() || digest != s.InstallerSHA256 || size != info.Size() || (s.InstallerBytes > 0 && size != s.InstallerBytes) {
		http.Error(w, "installer changed", http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": info.Name()}))
	w.Header().Set("X-Vrooli-Artifact-SHA256", s.InstallerSHA256)
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		http.Error(w, "installer unreadable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("X-Vrooli-Artifact-Bytes", strconv.FormatInt(info.Size(), 10))
	if mux.Vars(r)["operation"] == "download" {
		w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
		_, _ = io.Copy(w, f)
	}
}
