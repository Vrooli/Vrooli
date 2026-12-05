package resources

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/artifactlock"
)

// ManagedLaunchData identifies bytes checked before the supervisor starts the
// recorded generation. It does not claim which model is resident at inference.
type ManagedLaunchData struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
}

func verifyWhisperLaunchData(ctx context.Context, controller *Controller, manifest ResourceManifest, env, args []string) (*ManagedLaunchData, func(), error) {
	noRelease := func() {}
	if manifest.Name != "whisper" || manifest.ManagedService == nil {
		return nil, noRelease, nil
	}
	model := ""
	for i := 0; i < len(args); i++ {
		if args[i] != "-m" && args[i] != "--model" {
			continue
		}
		if model != "" || i+1 == len(args) || strings.TrimSpace(args[i+1]) == "" {
			return nil, noRelease, fmt.Errorf("managed Whisper requires one unambiguous model argument")
		}
		i++
		model = args[i]
	}
	root := managedServiceEnvValues(env)["RESOURCE_DATA_DIR"]
	if !filepath.IsAbs(model) || !filepath.IsAbs(root) {
		return nil, noRelease, nil
	}
	for _, artifact := range manifest.ManagedService.DataArtifacts {
		installed := filepath.Join(root, filepath.FromSlash(artifact.Path))
		if filepath.Clean(model) != installed {
			continue
		}
		if artifact.Acquisition == nil {
			return nil, noRelease, fmt.Errorf("declared Whisper model %s has no acquisition pin", artifact.Name)
		}
		facts, err := controller.collectManagedServiceAcquisitionFacts(ctx)
		if err != nil {
			return nil, noRelease, err
		}
		target, err := artifact.Acquisition.Resolve(facts)
		if err != nil {
			return nil, noRelease, fmt.Errorf("resolve declared Whisper model %s: %w", artifact.Name, err)
		}
		if target.Unsupported != "" || target.IsDir() || artifact.Acquisition.EffectiveKind(target) != "url" {
			return nil, noRelease, fmt.Errorf("declared Whisper model %s has no supported file pin", artifact.Name)
		}
		expected := target.ArtifactSHA256
		if expected == "" {
			if archive := strings.TrimSpace(target.Archive); archive != "" && archive != "none" {
				return nil, noRelease, fmt.Errorf("archived Whisper model %s has no extracted-file pin", artifact.Name)
			}
			expected = target.SHA256
		}
		release, err := artifactlock.AcquireContext(ctx, "resource-data:"+manifest.Name)
		if err != nil {
			return nil, noRelease, err
		}
		if err := validateManagedDataPath(root, installed); err != nil {
			release()
			return nil, noRelease, err
		}
		info, err := os.Lstat(installed)
		if err != nil || !info.Mode().IsRegular() || (artifact.SizeBytes > 0 && info.Size() != artifact.SizeBytes) {
			release()
			return nil, noRelease, fmt.Errorf("declared Whisper model %s is missing or has the wrong file type or size", artifact.Name)
		}
		if err := binaryfetch.VerifyArtifactContext(ctx, installed, "file", expected); err != nil {
			release()
			return nil, noRelease, fmt.Errorf("verify declared Whisper model %s: %w", artifact.Name, err)
		}
		return &ManagedLaunchData{Name: artifact.Name, SHA256: strings.ToLower(strings.TrimSpace(expected))}, release, nil
	}
	// Attached or explicitly undeclared models can still use their existing
	// route. Their names never acquire the managed checksum assertion.
	return nil, noRelease, nil
}

// Preflight both the service artifact and the selected data before draining a
// serving worker. The launch path repeats verification under its own lease.
func ensureManagedRestartArtifacts(ctx context.Context, c *Controller, manifest ResourceManifest) error {
	if err := ensureManagedServiceArtifact(ctx, c, manifest); err != nil {
		return err
	}
	if err := verifyManagedRestartDataGroups(ctx, c, manifest); err != nil {
		return err
	}
	if manifest.Name != "whisper" || manifest.ManagedService == nil {
		return nil
	}
	path, err := managedServiceArtifactPath(c, manifest)
	if err != nil {
		return err
	}
	artifact, err := managedServiceArtifactForLaunch(ctx, c, manifest, path)
	if err != nil {
		return err
	}
	env, err := managedServiceRuntimeEnvironment(ctx, c, manifest, path, artifact)
	if err != nil {
		return err
	}
	args, err := managedServiceLaunchArguments(ctx, manifest, env)
	if err != nil {
		return err
	}
	_, release, err := verifyWhisperLaunchData(ctx, c, manifest, env, args)
	defer release()
	return err
}
