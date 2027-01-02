package models

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	corestorage "github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/packages/capacity"

	"image-tools/internal/fetch"
)

const (
	lamaResolution          = 1024
	lamaOpset               = 17
	buildProvenance         = "build-provenance.json"
	lamaBuildModule         = "image_tools_sidecar.lama_export"
	lamaBuildTimeout        = 45 * time.Minute
	lamaBuildRAMBytes       = int64(16 << 30)
	lamaBuildCPUMillicores  = int64(2000)
	lamaBuildTorchThreads   = "2"
	lamaUtilsSourceSHA256   = "0a399137ac692a8c0eac6b8f1befacdd9d8f3443397d8a0b000845010c2b0cfc"
	lamaUtilsPreparedSHA256 = "929aede2965c0a5d060e0c4809c19bf2e88c7748239bf7ab59dca1cdac4388a2"
	lamaSourcePreparation   = "replace pinned training-only seed_everything import with equivalent local seed helper"
	lamaCheckpointSHA256    = "12cb5eb5d515400f262b48d4e7c1994183e170aedb4b86699d9a55b770038e16"
	lamaCheckpointKeyPrefix = "model.generator."
	lamaReferenceONNXSHA256 = "1faef5301d78db7dda502fe59966957ec4b79dd64e16f03ed96913c7a4eb68d6"
	lamaReferenceTolerance  = 0.5
)

var modelBuildLocks sync.Map // model ID -> *sync.Mutex; serializes recovery and build per model.

func lockModelBuild(modelID string) func() {
	lockValue, _ := modelBuildLocks.LoadOrStore(modelID, &sync.Mutex{})
	lock := lockValue.(*sync.Mutex)
	lock.Lock()
	return lock.Unlock
}

// BuildConfig supplies only the interpreter side of the one closed export
// profile. The module and its accepted arguments are fixed in this package.
type BuildConfig struct {
	Python        string
	PythonPath    string
	ReferenceONNX string
	Capacity      BuildCapacityBrokerFactory
	Operations    BuildOperationOwner
}

func (cfg *BuildConfig) configured() bool {
	return cfg != nil && strings.TrimSpace(cfg.Python) != "" && cfg.Capacity != nil && cfg.Operations != nil && strings.TrimSpace(cfg.ReferenceONNX) != ""
}

func (in *Installer) ensureBuild(ctx context.Context, m Model, dir, jobID string, emit func(int, string)) (modelHash string, buildErr error) {
	profile := m.BuildProfile
	if profile == nil {
		return "", nil
	}

	if !in.Build.configured() {
		return "", fmt.Errorf("models: build profile %q requires the provisioned Python environment, native RAM broker, and operation owner", profile.Kind)
	}
	unlockBuild := lockModelBuild(m.ID)
	defer unlockBuild()
	if err := in.recoverPendingBuild(ctx, m.ID); err != nil {
		return "", err
	}
	if sum, ready := buildOutputReady(profile, dir); ready {
		return sum, nil
	}

	if err := profile.validateInputs(dir); err != nil {
		return "", err
	}
	return in.Build.withCapacity(ctx, m.ID, func(buildCtx context.Context) (string, error, bool) {
		return in.exportModel(buildCtx, m, dir, jobID, emit)
	})
}

// Keep the claim until the exporter has stopped or its lease expires. A
// canceled request cannot shorten the reservation for an unconfirmed exit.
func (cfg *BuildConfig) withCapacity(ctx context.Context, modelID string, run func(context.Context) (string, error, bool)) (sum string, buildErr error) {
	buildCtx, cancel := context.WithTimeout(ctx, lamaBuildTimeout)
	defer cancel()
	broker, err := cfg.Capacity(buildCtx)
	if err != nil {
		return "", fmt.Errorf("models: open native capacity broker: %w", err)
	}
	if broker == nil {
		return "", fmt.Errorf("models: native capacity broker factory returned nil")
	}
	defer func() {
		if closeErr := broker.Close(); closeErr != nil {
			buildErr = errors.Join(buildErr, fmt.Errorf("models: close native capacity broker: %w", closeErr))
		}
	}()
	owner := "image-tools:model-build:" + modelID
	lease, verdict, err := broker.Admit(buildCtx, capacity.Work{OwnerID: owner, Demand: capacity.Demand{RAMBytes: lamaBuildRAMBytes, CPUMilli: lamaBuildCPUMillicores}, NoReclaim: true})
	if err != nil {
		return "", fmt.Errorf("models: reserve RAM for model build: %w", err)
	}
	if lease == nil {
		return "", fmt.Errorf("models: native RAM admission %s: %s", verdict.Kind, verdict.Reason)
	}
	claim := capacity.Maintain(buildCtx, lease)
	var retainRAMClaim bool
	defer func() {
		claim.StopRenew()
		if retainRAMClaim {
			buildErr = errors.Join(buildErr, errors.New("models: native exporter outcome unknown; RAM claim will expire without early release"))
		} else if releaseErr := claim.Release(context.WithoutCancel(ctx)); releaseErr != nil {
			buildErr = errors.Join(buildErr, fmt.Errorf("models: release RAM capacity lease: %w", releaseErr))
		}
		if lost := claim.Lost(); lost != nil {
			buildErr = errors.Join(buildErr, fmt.Errorf("models: RAM capacity lease renewal failed: %w", lost))
		}
	}()

	sum, buildErr, retainRAMClaim = run(claim.Context())
	return sum, buildErr
}

func (in *Installer) exportModel(ctx context.Context, m Model, dir, jobID string, emit func(int, string)) (sum string, buildErr error, retain bool) {
	profile := m.BuildProfile
	outputStage := filepath.Join(dir, ".lama-export-in-progress.onnx")
	receiptStage := filepath.Join(dir, ".lama-export-in-progress.json")
	failurePath := filepath.Join(dir, ".lama-export-failure.json")
	stagePaths := []string{outputStage, receiptStage, failurePath}
	if err := removeBuildTempPaths(stagePaths, corestorage.RemoveTree); err != nil {
		return "", fmt.Errorf("models: remove stale exporter temporary files: %w", err), false
	}
	defer func() {
		if err := removeBuildTempPaths(stagePaths, corestorage.RemoveTree); err != nil {
			buildErr = errors.Join(buildErr, fmt.Errorf("models: exporter temporary-file cleanup: %w", err))
		}
	}()

	args := []string{
		"-m", lamaBuildModule,
		"--source-archive", filepath.Join(dir, profile.SourceAsset),
		"--checkpoint", filepath.Join(dir, profile.CheckpointAsset),
		"--reference-onnx", in.Build.ReferenceONNX,
		"--output", outputStage, "--receipt", receiptStage,
		"--capacity-claim-bytes", fmt.Sprint(lamaBuildRAMBytes),
		"--cpu-claim-millicores", fmt.Sprint(lamaBuildCPUMillicores),
		"--failure-report", failurePath,
	}
	extraEnv := threadEnvironment(lamaBuildTorchThreads)
	if in.Build.PythonPath != "" {
		extraEnv = append(extraEnv, "PYTHONPATH="+in.Build.PythonPath)
	}
	emit(91, "exporting pinned Big-LaMa generator to fixed 1024 ONNX")
	if strings.TrimSpace(jobID) == "" || in.State == nil {
		return "", errors.New("models: native exporter operation requires a durable install job identity and operation store"), false
	}

	output, err, retain := in.runOwnedBuild(ctx, jobID, m.ID, dir, in.Build.Python, args, extraEnv)
	if err != nil {
		return "", exportFailure(err, failurePath, output), retain
	}
	sum, err = profile.verifyExport(outputStage, receiptStage)
	if err != nil {
		return "", err, retain
	}
	if err = profile.publish(dir, outputStage, receiptStage); err != nil {
		return "", err, retain
	}
	return sum, nil, retain
}

func exportFailure(runErr error, failurePath string, output []byte) error {
	if data, readErr := os.ReadFile(failurePath); readErr == nil {
		output = data
	}
	detail := strings.TrimSpace(string(output))
	if len(detail) > 2048 {
		detail = detail[len(detail)-2048:]
	}
	if detail != "" {
		return fmt.Errorf("models: LaMa export failed: %w: %s", runErr, detail)
	}
	return fmt.Errorf("models: LaMa export failed: %w", runErr)
}

func (p BuildProfile) publish(dir, outputStage, receiptStage string) error {
	outputPath := filepath.Join(dir, p.OutputFilename)
	receiptPath := filepath.Join(dir, buildProvenance)
	if err := corestorage.RenameFile(outputStage, outputPath); err != nil {
		return fmt.Errorf("models: publish built ONNX: %w", err)
	}
	if err := corestorage.RenameFile(receiptStage, receiptPath); err != nil {
		cleanupErr := removeBuildTempPaths([]string{outputPath}, corestorage.RemoveTree)
		return errors.Join(fmt.Errorf("models: publish build receipt: %w", err), cleanupErr)
	}
	return nil
}

func removeBuildTempPaths(paths []string, removeAll func(string) error) error {
	if removeAll == nil {
		removeAll = corestorage.RemoveTree
	}
	var errs []error
	for _, path := range paths {
		if err := removeAll(path); err != nil {
			errs = append(errs, fmt.Errorf("remove %s: %w", path, err))
			continue
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			if err == nil {
				err = errors.New("path remains after removal")
			}
			errs = append(errs, fmt.Errorf("verify absence of %s: %w", path, err))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return errors.Join(fetch.ErrCleanupUnverified, err)
	}
	return nil
}
