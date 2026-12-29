package resources

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/artifactlock"
	"github.com/vrooli/vrooli/internal/capacity"
)

// ManagedLaunchData identifies bytes checked before the supervisor starts the
// recorded generation. It does not claim which model is resident at inference.
type ManagedLaunchData struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
}

func verifyWhisperLaunchData(ctx context.Context, controller *Controller, manifest ResourceManifest, env, args []string) (*ManagedLaunchData, func(), error) {
	data, release, err := verifiedWhisperFile(ctx, controller, manifest, env, args)
	if model, ok := ctx.Value(whisperLaunchModelKey{}).(capacity.ModelIdentity); ok && err == nil && (data == nil || data.SHA256 != model.Digest) {
		return nil, release, fmt.Errorf("Whisper launch file differs from the selected capacity model")
	}
	return data, release, err
}

func verifiedWhisperFile(ctx context.Context, controller *Controller, manifest ResourceManifest, env, args []string) (*ManagedLaunchData, func(), error) {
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
		// An unconditional weight file is identical across hardware backends.
		var facts binaryfetch.Facts
		if targets := artifact.Acquisition.Targets; len(targets) != 1 || len(targets[0].When) != 0 {
			var err error
			facts, err = controller.collectManagedServiceAcquisitionFacts(ctx)
			if err != nil {
				return nil, noRelease, err
			}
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
	if manifest.ManagedService == nil || (manifest.Name != "whisper" && managedServiceTempTemplate(manifest) == "") {
		return nil
	}
	path, err := managedServiceArtifactPath(c, manifest)
	if err != nil {
		return err
	}
	artifact, err := managedServiceRestartArtifact(ctx, c, manifest, path)
	if err != nil {
		return err
	}
	env, err := managedServiceRuntimeEnvironment(ctx, c, manifest, path, artifact)
	if err != nil {
		return err
	}
	if err := prepareManagedServiceTemp(manifest, env); err != nil {
		return err
	}
	if manifest.Name != "whisper" {
		return nil
	}
	args, err := managedServiceLaunchArguments(ctx, manifest, env)
	if err != nil {
		return err
	}
	_, release, err := verifyWhisperLaunchData(ctx, c, manifest, env, args)
	defer release()
	return err
}

// Bind the launch path and reservation to one declared file. The caller owns
// the lifecycle lock. Admission independently checks the model before writing.
func selectWhisperWorker(manifest ResourceManifest, choice capacity.FitResourceChoice) (ResourceManifest, error) {
	decl := manifest.Acceleration
	if decl == nil || manifest.ManagedService == nil {
		return manifest, fmt.Errorf("missing managed Whisper configuration")
	}
	t, ok := decl.Capacity.Tunable(capacity.WhisperModelTunable)
	if !ok {
		return manifest, nil
	}
	value, ok := choice.Tunables[t.Name]
	if !ok {
		value = t.Default
	}
	if err := t.ValidateValue(value); err != nil {
		return manifest, err
	}
	name, ok := value.(string)
	if !ok || decl.Claim == nil {
		return manifest, fmt.Errorf("invalid Whisper model selection")
	}
	service := *manifest.ManagedService
	spec, path, err := capacity.WhisperModelSpec(*decl.Claim, service.DataArtifacts, name)
	if err != nil {
		return manifest, err
	}
	service.Environment = maps.Clone(service.Environment)
	if service.Environment == nil {
		return manifest, fmt.Errorf("missing Whisper launch environment")
	}
	service.Environment["WHISPER_MODEL_PATH"] = "${RESOURCE_DATA_DIR}/" + path
	accel := *decl
	accel.Claim = &spec
	manifest.Acceleration = &accel
	manifest.ManagedService = &service
	return manifest, nil
}

func (c *Controller) prepareWhisperWorker(ctx context.Context, manifest ResourceManifest, supervisor *ManagedServiceSupervisor, action string) (ResourceManifest, context.Context, error) {
	if manifest.Acceleration == nil {
		return manifest, ctx, nil
	}
	if _, ok := manifest.Acceleration.Capacity.Tunable(capacity.WhisperModelTunable); !ok {
		return manifest, ctx, nil
	}
	choices, err := c.capacityChoices(ctx)
	if err != nil {
		return manifest, ctx, err
	}
	selected, err := selectWhisperWorker(manifest, choices[manifest.Name])
	if err != nil {
		return manifest, ctx, err
	}
	model := selected.Acceleration.Claim.Profile.Model
	state, running, err := supervisor.Status()
	if err != nil {
		return manifest, ctx, err
	}
	launchCtx := context.WithValue(ctx, whisperLaunchModelKey{}, model)
	if running && (state.SelectedData == nil || state.SelectedData.SHA256 != model.Digest) {
		if action == brokerTransportStart {
			return manifest, ctx, fmt.Errorf("running Whisper worker differs from selected %s; restart required", model.Name)
		}
		// A missing or corrupt replacement must fail before admission can
		// replace the live worker's claim. Launch rechecks under the data lock.
		env := renderManagedServiceEnvironment(resourceEnvForResource(c.Root, c.Home, manifest.Name), selected.ManagedService.Environment)
		_, release, err := verifyWhisperLaunchData(launchCtx, c, selected, env, []string{"-m", managedServiceEnvValues(env)["WHISPER_MODEL_PATH"]})
		release()
		if err != nil {
			return manifest, ctx, fmt.Errorf("verify replacement before Whisper admission: %w", err)
		}
	}
	return selected, launchCtx, nil
}
