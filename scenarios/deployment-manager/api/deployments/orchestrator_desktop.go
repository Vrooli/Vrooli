package deployments

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"deployment-manager/releases"
)

// deployPackageAndInstall generates the desktop wrapper and builds installers.
func (o *Orchestrator) deployPackageAndInstall(ds *deployState) int {
	o.deployGenerateWrapper(ds)
	if releaseStageFailed(ds) {
		ds.response.Status = "failed"
		return http.StatusBadGateway
	}
	o.deployValidateRuntime(ds)
	if releaseStageFailed(ds) {
		ds.response.Status = "failed"
		return http.StatusBadGateway
	}
	o.deployCopyBinaries(ds)
	if releaseStageFailed(ds) {
		ds.response.Status = "failed"
		return http.StatusBadGateway
	}
	o.deployBuildInstallers(ds)
	if releaseStageFailed(ds) {
		ds.response.Status = "failed"
		return http.StatusBadGateway
	}
	o.deployVisualValidation(ds)
	return 0
}

func (o *Orchestrator) deployGenerateWrapper(ds *deployState) {
	if ds.req.SkipPackaging {
		step := o.startStep("Generate desktop wrapper")
		step.Status = "skipped"
		step.Message = "packaging skipped by request"
		ds.response.Steps = append(ds.response.Steps, step)
		return
	}

	step := o.startStep("Generate desktop wrapper")
	if ds.req.DryRun {
		step.Status = "skipped"
		step.Message = "dry run - would generate Electron wrapper via scenario-to-desktop"
		ds.response.Steps = append(ds.response.Steps, step)
		return
	}

	desktopClient, err := NewDesktopPackagerClient(o.log)
	if err != nil {
		o.failStep(&step, fmt.Sprintf("failed to create desktop client: %v", err))
		ds.response.Steps = append(ds.response.Steps, step)
		o.log("warn", map[string]interface{}{
			"msg":   "scenario-to-desktop not available, skipping packaging",
			"error": err.Error(),
		})
		return
	}

	packCtx, cancel := context.WithTimeout(ds.ctx, ds.effectiveTimeout)
	defer cancel()

	genReq := &QuickGenerateRequest{
		ScenarioName:        ds.profile.Scenario,
		TemplateType:        "universal",
		DeploymentMode:      ds.deploymentMode,
		DistributionChannel: ds.manifest.Distribution,
		BundleManifestPath:  ds.response.ManifestPath,
		Platforms:           ds.installerTargets,
		StrategyID:          resolvePackagingStrategy(ds.req.StrategyID, ds.profile.Settings),
	}

	if ds.deploymentMode == "bundled" {
		id, path, err := desktopClient.generateBundle(packCtx, genReq)
		ds.response.DesktopBuildID = id
		if err != nil {
			o.failStep(&step, fmt.Sprintf("desktop generation failed: %v", err))
		} else {
			ds.response.DesktopPath = path
			o.successStep(&step, fmt.Sprintf("generated Electron wrapper at %s", path))
		}
		ds.response.Steps = append(ds.response.Steps, step)
		return
	}
	genResp, err := desktopClient.QuickGenerate(packCtx, genReq)
	if err != nil {
		o.failStep(&step, fmt.Sprintf("desktop generation failed: %v", err))
		ds.response.Steps = append(ds.response.Steps, step)
		return
	}

	buildStatus, err := desktopClient.WaitForBuild(packCtx, genResp.BuildID, 3*time.Second)
	if err != nil {
		o.failStep(&step, fmt.Sprintf("desktop generation timed out or failed: %v", err))
		ds.response.Steps = append(ds.response.Steps, step)
		return
	}

	ds.response.DesktopBuildID = genResp.BuildID
	ds.response.DesktopPath = buildStatus.OutputPath
	o.successStep(&step, fmt.Sprintf("generated Electron wrapper at %s", buildStatus.OutputPath))
	ds.response.Steps = append(ds.response.Steps, step)
}

func (o *Orchestrator) deployValidateRuntime(ds *deployState) {
	if ds.deploymentMode != "bundled" || ds.response.DesktopPath == "" {
		return
	}

	step := o.startStep("Validate runtime supervisor")
	runtimePath := filepath.Join(ds.response.DesktopPath, "bundle", "runtime")
	info, err := os.Stat(runtimePath)
	if err != nil || !info.IsDir() {
		o.failStep(&step, fmt.Sprintf("runtime supervisor missing at %s", runtimePath))
	} else {
		entries, _ := os.ReadDir(runtimePath)
		if len(entries) == 0 {
			o.failStep(&step, fmt.Sprintf("runtime supervisor directory empty at %s", runtimePath))
		} else {
			o.successStep(&step, "runtime supervisor present")
		}
	}
	ds.response.Steps = append(ds.response.Steps, step)
}

func (o *Orchestrator) deployCopyBinaries(ds *deployState) {
	if ds.req.DryRun || ds.req.SkipPackaging || ds.response.DesktopPath == "" || ds.response.ManifestPath == "" {
		return
	}

	step := o.startStep("Copy binaries into bundle")
	manifestDir := filepath.Dir(ds.response.ManifestPath)
	bundleDir := filepath.Join(ds.response.DesktopPath, "bundle")
	missing, err := copyBuiltBinariesToBundle(ds.manifest, manifestDir, bundleDir, ds.buildPlatforms)
	if err != nil {
		o.failStep(&step, fmt.Sprintf("failed to copy binaries into bundle: %v", err))
	} else if len(missing) > 0 {
		o.failStep(&step, fmt.Sprintf("copied binaries with %d missing artifact(s): %s", len(missing), strings.Join(missing, ", ")))
	} else {
		o.successStep(&step, "copied binaries into bundle/bin for target platforms")
	}
	ds.response.Steps = append(ds.response.Steps, step)
}

func (o *Orchestrator) deployBuildInstallers(ds *deployState) {
	if ds.req.SkipInstallers {
		step := o.startStep("Build platform installers")
		step.Status = "skipped"
		step.Message = "installer build skipped by request"
		ds.response.Steps = append(ds.response.Steps, step)
		return
	}

	if ds.req.SkipPackaging || ds.response.DesktopPath == "" {
		step := o.startStep("Build platform installers")
		step.Status = "skipped"
		step.Message = "skipped - no desktop wrapper generated"
		ds.response.Steps = append(ds.response.Steps, step)
		return
	}

	step := o.startStep("Build platform installers")
	if ds.req.DryRun {
		step.Status = "skipped"
		step.Message = "dry run - would build MSI/PKG/AppImage installers"
		ds.response.Steps = append(ds.response.Steps, step)
		return
	}

	installCtx, cancel := context.WithTimeout(ds.ctx, ds.effectiveTimeout)
	defer cancel()

	installers, err := o.buildInstallersWithPnpm(installCtx, ds.response.DesktopPath, ds.installerTargets)
	if err != nil {
		o.failStep(&step, fmt.Sprintf("installer build failed: %v", err))
	} else {
		ds.response.Installers = installers
		o.successStep(&step, fmt.Sprintf("built installers for %d platform(s)", len(ds.installerTargets)))
	}
	ds.response.Steps = append(ds.response.Steps, step)
}

func (o *Orchestrator) deployVisualValidation(ds *deployState) {
	if !ds.req.VisualValidation || ds.req.SkipValidation || ds.response.DesktopPath == "" {
		return
	}

	step := o.startStep("Visual validation")
	if ds.req.DryRun {
		step.Status = "skipped"
		step.Message = "dry run - would run visual validation with screen recording"
	} else {
		step.Status = "warning"
		step.Message = "visual validation: review video at /api/v1/validations endpoint"
		ds.response.NextSteps = append(ds.response.NextSteps,
			"Review the recorded smoke test video via the validation API",
			"Approve or reject at POST /api/v1/validations/{id}/review",
		)
	}
	ds.response.Steps = append(ds.response.Steps, step)
}

// deployFinalizeAndPublish publishes and determines overall status.
func (o *Orchestrator) deployFinalizeAndPublish(ds *deployState) {
	if !ds.req.DryRun && strings.TrimSpace(ds.req.ReleaseID) != "" && o.publishedVersionsRepo == nil {
		step := o.startStep("Publish to approved destination")
		o.failStep(&step, "commercial publication requires a published-version repository")
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "failed"
		return
	}
	if o.publishedVersionsRepo != nil && !ds.req.DryRun {
		step := o.startStep("Publish to approved destination")
		if ds.req.AuthorizationCheck == nil {
			o.failStep(&step, "canonical release authorization is required before publication")
			ds.response.Steps = append(ds.response.Steps, step)
			ds.response.Status = "blocked"
			return
		}
		if err := ds.req.AuthorizationCheck(ds.ctx); err != nil {
			o.failStep(&step, fmt.Sprintf("current release authorization failed before publication: %v", err))
			ds.response.Steps = append(ds.response.Steps, step)
			ds.response.Status = "blocked"
			return
		}
		o.publishToDestination(ds.ctx, ds.profile, ds.req, ds.response, &step)
		ds.response.Steps = append(ds.response.Steps, step)
		if ds.response.Status == releases.StatusTrial {
			return
		}
	}

	allPassed := true
	for _, s := range ds.response.Steps {
		if s.Status == "failed" {
			allPassed = false
			break
		}
	}

	if allPassed {
		ds.response.Status = "success"
		if ds.req.RetainedArtifact != nil {
			ds.response.NextSteps = []string{"Check the approved release receipt and the published update endpoint."}
		} else if len(ds.response.Installers) > 0 {
			ds.response.NextSteps = []string{
				"Download installers from the Installers field in this response",
				fmt.Sprintf("Or find them at: %s/dist-electron/", ds.response.DesktopPath),
			}
		} else if ds.response.DesktopPath != "" {
			ds.response.NextSteps = []string{
				fmt.Sprintf("cd %s", ds.response.DesktopPath),
				"pnpm install",
				"pnpm run dist:all  # Build installers for all platforms",
			}
		} else {
			ds.response.NextSteps = []string{
				fmt.Sprintf("cd %s", filepath.Join(resolveScenarioDir(o.vrooli, ds.profile.Scenario), "platforms", "electron")),
				"pnpm install",
				"pnpm run dist:all  # Build installers for all platforms",
			}
		}
	} else {
		if ds.response.Status != "ambiguous" {
			ds.response.Status = "failed"
		}
	}
}
