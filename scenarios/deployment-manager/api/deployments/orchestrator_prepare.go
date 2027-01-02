package deployments

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"deployment-manager/build"
	"deployment-manager/bundles"
)

// deployLoadProfile loads the profile and checks the release gate.
func (o *Orchestrator) deployLoadProfile(ds *deployState) int {
	step := o.startStep("Load profile")
	profile, err := o.profileRepo.Get(ds.ctx, ds.req.ProfileID)
	if err != nil {
		o.failStep(&step, fmt.Sprintf("failed to load profile: %v", err))
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "failed"
		return http.StatusBadGateway
	}
	if profile == nil {
		o.failStep(&step, "profile not found")
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "failed"
		return http.StatusNotFound
	}
	ds.profile = profile
	ds.response.Scenario = profile.Scenario
	o.successStep(&step, fmt.Sprintf("loaded profile for scenario %s", profile.Scenario))
	ds.response.Steps = append(ds.response.Steps, step)

	// Release gate check
	// Release-bound executions carry the canonical readiness authorization
	// check, which is revalidated immediately before publication. Re-running
	// the legacy commit/platform approval projection here would create a second
	// decision boundary and could block an otherwise valid exact release.
	if o.approvalsRepo != nil && ds.req.AuthorizationCheck == nil {
		step = o.startStep("Check release gate")
		gate, gateErr := o.approvalsRepo.CheckReleaseGate(ds.ctx, ds.req.ProfileID, ds.req.GitCommitHash)
		if gateErr != nil {
			o.failStep(&step, fmt.Sprintf("release gate check failed: %v", gateErr))
			ds.response.Steps = append(ds.response.Steps, step)
			ds.response.Status = "failed"
			return http.StatusInternalServerError
		}
		if !gate.Ready {
			msg := fmt.Sprintf("release gate blocked for commit %s", ds.req.GitCommitHash)
			if gate.Reason != "" {
				msg += ": " + strings.ReplaceAll(gate.Reason, "_", " ")
			}
			for _, p := range gate.Platforms {
				if p.Status != ApprovalStatusApproved {
					msg += fmt.Sprintf(" %s=%s", p.Platform, p.Status)
				}
			}
			o.failStep(&step, msg)
			ds.response.Steps = append(ds.response.Steps, step)
			ds.response.Status = "blocked"
			return http.StatusPreconditionFailed
		}
		o.successStep(&step, fmt.Sprintf("all required platforms approved for commit %s", ds.req.GitCommitHash))
		ds.response.Steps = append(ds.response.Steps, step)
	}

	return 0
}

// deployValidateAndSign validates the profile and applies signing config.
func (o *Orchestrator) deployValidateAndSign(ds *deployState) int {
	if !ds.req.SkipValidation {
		step := o.startStep("Validate profile")
		if err := o.validateProfile(ds.ctx, ds.req.ProfileID); err != nil {
			o.failStep(&step, err.Error())
			ds.response.Steps = append(ds.response.Steps, step)
			ds.response.Status = "failed"
			return http.StatusBadRequest
		}
		o.successStep(&step, "profile validation passed")
		ds.response.Steps = append(ds.response.Steps, step)
	} else {
		step := o.startStep("Validate profile")
		step.Status = "skipped"
		step.Message = "validation skipped by request"
		ds.response.Steps = append(ds.response.Steps, step)
	}

	// Apply signing config if provided
	if len(ds.req.SigningConfig) > 0 {
		step := o.startStep("Apply signing configuration")
		if ds.req.DryRun {
			step.Status = "skipped"
			step.Message = "dry run - would apply signing config"
		} else {
			if err := o.applySigningConfig(ds.ctx, ds.profile.Scenario, ds.req.SigningConfig); err != nil {
				o.failStep(&step, fmt.Sprintf("failed to apply signing config: %v", err))
				o.log("warn", map[string]interface{}{
					"msg":      "signing config application failed",
					"scenario": ds.profile.Scenario,
					"error":    err.Error(),
				})
				ds.response.Steps = append(ds.response.Steps, step)
				ds.response.Status = "failed"
				return http.StatusBadGateway
			} else {
				o.successStep(&step, "signing configuration applied to scenario-to-desktop")
			}
		}
		ds.response.Steps = append(ds.response.Steps, step)
	}

	// Check signing readiness
	step := o.startStep("Check signing readiness")
	signingWarnings := o.checkSigningReadiness(ds.ctx, ds.profile.Scenario)
	if len(signingWarnings) > 0 {
		if ds.req.ReleaseID != "" {
			o.failStep(&step, "commercial release signing readiness failed: "+strings.Join(signingWarnings, "; "))
			ds.response.Steps = append(ds.response.Steps, step)
			ds.response.Status = "failed"
			return http.StatusPreconditionFailed
		}
		step.Status = "warning"
		step.Message = strings.Join(signingWarnings, "; ")
		o.log("warn", map[string]interface{}{
			"msg":      "signing not fully configured",
			"scenario": ds.profile.Scenario,
			"issues":   signingWarnings,
		})
	} else {
		o.successStep(&step, "signing configuration ready")
	}
	ds.response.Steps = append(ds.response.Steps, step)

	return 0
}

// deployAssembleManifest fetches the bundle skeleton, applies swaps, and writes the manifest.
func (o *Orchestrator) deployAssembleManifest(ds *deployState) int {
	step := o.startStep("Assemble manifest")
	manifest, err := bundles.FetchSkeletonBundle(ds.ctx, ds.profile.Scenario)
	if err != nil {
		o.failStep(&step, fmt.Sprintf("failed to fetch bundle skeleton: %v", err))
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "failed"
		return http.StatusBadGateway
	}
	distribution := strings.TrimSpace(ds.req.Distribution)
	if distribution == "" {
		distribution = "direct"
	}
	needsTunnel := distribution == "direct" && (ds.profile.Scenario == "web-console" || ds.req.BundleTunnelManager)
	if _, err := applyDistribution(manifest, ds.profile.Scenario, distribution, ds.req.BundleTunnelManager); err != nil {
		code := http.StatusBadRequest
		if needsTunnel {
			code = http.StatusUnprocessableEntity
		}
		o.failStep(&step, err.Error())
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "failed"
		return code
	}

	// Apply swaps from profile. A commercial release cannot continue with an
	// incomplete profile because the resulting artifact would no longer be
	// attributable to the reviewed configuration.
	profileSwaps, err := o.profileRepo.GetSwaps(ds.ctx, ds.req.ProfileID)
	if err != nil {
		o.failStep(&step, fmt.Sprintf("failed to load profile swaps: %v", err))
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "failed"
		return http.StatusBadGateway
	}
	for _, ps := range profileSwaps {
		manifest.Swaps = append(manifest.Swaps, bundles.ManifestSwap{
			Original:    ps.From,
			Replacement: ps.To,
			Reason:      ps.Reason,
			Limitations: ps.Limitations,
		})
	}

	// Populate missing asset metadata. A commercial release must fail closed if
	// the exact asset set cannot be enumerated or hashed.
	scenarioDir := filepath.Join(ds.scenarioBaseDir, ds.profile.Scenario)
	if err := populateAssetMetadata(manifest, scenarioDir); err != nil {
		if ds.req.ReleaseID != "" {
			o.failStep(&step, fmt.Sprintf("failed to prepare exact asset metadata: %v", err))
			ds.response.Steps = append(ds.response.Steps, step)
			ds.response.Status = "failed"
			return http.StatusBadGateway
		}
		step.Status = "warning"
		step.Message = fmt.Sprintf("assembled manifest with %d swaps (asset metadata partial: %v)", len(manifest.Swaps), err)
		o.log("warn", map[string]interface{}{
			"msg":      "asset metadata population incomplete",
			"scenario": ds.profile.Scenario,
			"error":    err.Error(),
		})
	}
	if step.Status == "running" {
		o.successStep(&step, fmt.Sprintf("assembled manifest with %d swaps", len(manifest.Swaps)))
	}
	ds.response.Steps = append(ds.response.Steps, step)

	// Normalize CLI services
	step = o.startStep("Normalize CLI services")
	pruned, err := pruneNonCrossPlatformCLIs(manifest, filepath.Join(ds.scenarioBaseDir, ds.profile.Scenario))
	if err != nil {
		step.Status = "warning"
		step.Message = fmt.Sprintf("failed to normalize CLI services: %v", err)
		o.log("warn", map[string]interface{}{
			"msg":      "normalize cli services failed",
			"scenario": ds.profile.Scenario,
			"error":    err.Error(),
		})
	} else if len(pruned) > 0 {
		step.Status = "warning"
		step.Message = fmt.Sprintf("omitted %d CLI service(s) not cross-platform: %s", len(pruned), strings.Join(pruned, ", "))
		o.log("warn", map[string]interface{}{
			"msg":       "omitted non-cross-platform cli services",
			"scenario":  ds.profile.Scenario,
			"services":  strings.Join(pruned, ","),
			"remediate": "make cli cross-platform (see test-genie) to include in bundle",
		})
	} else {
		o.successStep(&step, "CLI services are cross-platform or none present")
	}
	ds.response.Steps = append(ds.response.Steps, step)

	ds.manifest = manifest
	ds.outputDir = ds.req.OutputDir
	if ds.outputDir == "" {
		ds.outputDir = resolveScenarioDir(o.vrooli, ds.profile.Scenario)
	}

	// Write manifest
	step = o.startStep("Export manifest")
	if !ds.req.DryRun {
		if err := os.MkdirAll(ds.outputDir, 0o700); err != nil {
			o.failStep(&step, fmt.Sprintf("failed to create output dir: %v", err))
			ds.response.Steps = append(ds.response.Steps, step)
			ds.response.Status = "failed"
			return http.StatusInternalServerError
		}

		manifestPath := filepath.Join(ds.outputDir, "bundle.json")
		manifestData, err := json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			o.failStep(&step, fmt.Sprintf("failed to encode manifest: %v", err))
			ds.response.Steps = append(ds.response.Steps, step)
			ds.response.Status = "failed"
			return http.StatusInternalServerError
		}
		if err := os.WriteFile(manifestPath, manifestData, 0o600); err != nil {
			o.failStep(&step, fmt.Sprintf("failed to write manifest: %v", err))
			ds.response.Steps = append(ds.response.Steps, step)
			ds.response.Status = "failed"
			return http.StatusInternalServerError
		}
		ds.response.ManifestPath = manifestPath
		o.successStep(&step, fmt.Sprintf("wrote manifest to %s", manifestPath))
	} else {
		step.Status = "skipped"
		step.Message = "dry run - would write manifest"
	}
	ds.response.Steps = append(ds.response.Steps, step)

	return 0
}

// deployBuildBinaries compiles service binaries for target platforms.
func (o *Orchestrator) deployBuildBinaries(ds *deployState) int {
	if ds.req.SkipBuild {
		step := o.startStep("Build binaries")
		step.Status = "skipped"
		step.Message = "build skipped by request"
		ds.response.Steps = append(ds.response.Steps, step)
		return 0
	}

	step := o.startStep("Build binaries")

	var buildableServices []bundles.ServiceEntry
	for _, svc := range ds.manifest.Services {
		if svc.Build != nil {
			buildableServices = append(buildableServices, svc)
		}
	}

	if len(buildableServices) == 0 {
		step.Status = "skipped"
		step.Message = "no services with build configuration found"
		ds.response.Steps = append(ds.response.Steps, step)
		return 0
	}
	if ds.req.DryRun {
		step.Status = "skipped"
		step.Message = fmt.Sprintf("dry run - would build %d service(s)", len(buildableServices))
		ds.response.Steps = append(ds.response.Steps, step)
		return 0
	}

	scenarioDir := resolveScenarioDir(o.vrooli, ds.profile.Scenario)
	builder := build.NewBuilder(scenarioDir, o.log)

	if len(ds.buildPlatforms) == 0 {
		o.failStep(&step, "no valid target platforms resolved")
		ds.response.Steps = append(ds.response.Steps, step)
		ds.response.Status = "failed"
		return http.StatusBadRequest
	}

	buildCtx, cancel := context.WithTimeout(ds.ctx, ds.effectiveTimeout)
	defer cancel()

	allSucceeded := true
	var buildErrors []string
	var allResults []build.BuildResult
	for _, svc := range buildableServices {
		result, err := builder.BuildAll(buildCtx, svc.ID, svc.Build, ds.buildPlatforms)
		if err != nil {
			o.log("error", map[string]interface{}{
				"msg":     "build failed",
				"service": svc.ID,
				"error":   err.Error(),
			})
			allSucceeded = false
			buildErrors = append(buildErrors, fmt.Sprintf("%s: %v", svc.ID, err))
			continue
		}
		allResults = append(allResults, result.Results...)
		if !result.AllSucceeded {
			allSucceeded = false
		}
	}

	ds.response.BuildResults = &build.BuildAllResult{
		Results:      allResults,
		AllSucceeded: allSucceeded,
	}

	if allSucceeded {
		manifestDir := filepath.Dir(ds.response.ManifestPath)
		updateManifestBinaryPaths(ds.manifest, allResults, scenarioDir, manifestDir)

		if ds.response.ManifestPath != "" {
			manifestData, err := json.MarshalIndent(ds.manifest, "", "  ")
			if err != nil {
				o.failStep(&step, fmt.Sprintf("failed to encode built manifest: %v", err))
			} else if err := os.WriteFile(ds.response.ManifestPath, manifestData, 0o600); err != nil {
				o.failStep(&step, fmt.Sprintf("failed to persist built manifest: %v", err))
			}
		}
		if step.Status != "failed" {
			o.successStep(&step, fmt.Sprintf("built %d service(s) for %d platform(s)", len(buildableServices), len(ds.buildPlatforms)))
		}
	} else {
		message := "some builds failed"
		if len(buildErrors) > 0 {
			message += ": " + strings.Join(buildErrors, "; ")
		}
		o.failStep(&step, message)
	}
	ds.response.Steps = append(ds.response.Steps, step)

	if !allSucceeded {
		ds.response.Status = "failed"
		return http.StatusBadGateway
	}
	return 0
}
