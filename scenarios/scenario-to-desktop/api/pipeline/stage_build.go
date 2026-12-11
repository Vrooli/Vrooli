package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"scenario-to-desktop-api/build"
	"scenario-to-desktop-api/shared/errors"
)

// BuildStage implements the Electron build stage of the pipeline.
type BuildStage struct {
	service      build.Service
	store        build.Store
	timeProvider TimeProvider
}

// BuildStageOption configures a BuildStage.
type BuildStageOption func(*BuildStage)

// WithBuildService sets the build service.
func WithBuildService(svc build.Service) BuildStageOption {
	return func(s *BuildStage) {
		s.service = svc
	}
}

// WithBuildStore sets the build status store.
func WithBuildStore(store build.Store) BuildStageOption {
	return func(s *BuildStage) {
		s.store = store
	}
}

// WithBuildTimeProvider sets the time provider.
func WithBuildTimeProvider(tp TimeProvider) BuildStageOption {
	return func(s *BuildStage) {
		s.timeProvider = tp
	}
}

// NewBuildStage creates a new build stage.
func NewBuildStage(opts ...BuildStageOption) *BuildStage {
	s := &BuildStage{
		timeProvider: NewRealTimeProvider(),
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// BundleValidationResult contains the result of bundle configuration validation.
type BundleValidationResult struct {
	Valid           bool
	BundleExists    bool
	BundlePath      string
	IncludedInBuild bool
	Error           string
	Suggestion      string
}

// validateBundleConfiguration checks if the bundle directory exists and is properly
// configured in package.json extraResources. Returns a validation result with details.
func validateBundleConfiguration(desktopPath string) *BundleValidationResult {
	result := &BundleValidationResult{Valid: true}

	// Check if bundle directory exists
	bundlePath := filepath.Join(desktopPath, "bundle")
	if info, err := os.Stat(bundlePath); err == nil && info.IsDir() {
		result.BundleExists = true
		result.BundlePath = bundlePath
	} else {
		// No bundle directory - external server mode, no validation needed
		result.BundleExists = false
		return result
	}

	// Bundle exists, verify it's included in package.json extraResources
	packagePath := filepath.Join(desktopPath, "package.json")
	packageData, err := os.ReadFile(packagePath)
	if err != nil {
		result.Valid = false
		result.Error = fmt.Sprintf("Cannot read package.json: %v", err)
		result.Suggestion = "Ensure package.json exists in the desktop directory"
		return result
	}

	// Parse package.json to check extraResources
	var packageJSON struct {
		Build struct {
			ExtraResources []interface{} `json:"extraResources"`
		} `json:"build"`
	}
	if err := json.Unmarshal(packageData, &packageJSON); err != nil {
		result.Valid = false
		result.Error = fmt.Sprintf("Invalid package.json format: %v", err)
		result.Suggestion = "Fix the JSON syntax in package.json"
		return result
	}

	// Check if bundle is included in extraResources
	result.IncludedInBuild = false
	for _, resource := range packageJSON.Build.ExtraResources {
		switch r := resource.(type) {
		case string:
			if strings.Contains(r, "bundle") {
				result.IncludedInBuild = true
				break
			}
		case map[string]interface{}:
			// Check "from" field for bundle reference
			if from, ok := r["from"].(string); ok {
				if strings.Contains(from, "bundle") {
					result.IncludedInBuild = true
					break
				}
			}
		}
	}

	if !result.IncludedInBuild {
		result.Valid = false
		result.Error = fmt.Sprintf("Bundle directory exists at '%s' but is not included in electron-builder extraResources", bundlePath)
		result.Suggestion = `Add bundle to extraResources in package.json:
  "build": {
    "extraResources": [
      { "from": "bundle", "to": "bundle" },
      ...existing resources...
    ]
  }`
	}

	return result
}

// Name returns the stage name.
func (s *BuildStage) Name() string {
	return StageBuild
}

// Dependencies returns stages that must complete before this one.
func (s *BuildStage) Dependencies() []string {
	return []string{StageGenerate}
}

// CanSkip returns whether this stage can be skipped.
// Build is never skipped - it's always required.
func (s *BuildStage) CanSkip(input *StageInput) bool {
	return false
}

// Execute runs the Electron build stage.
func (s *BuildStage) Execute(ctx context.Context, input *StageInput) *StageResult {
	result := newStageResult(s.Name(), s.timeProvider)

	if checkCancellation(ctx, result, s.timeProvider) {
		return result
	}

	if s.service == nil {
		failStage(result, s.timeProvider, errors.ErrBuildServiceNotConfigured())
		return result
	}

	desktopPath := input.DesktopPath
	if desktopPath == "" {
		failStage(result, s.timeProvider, errors.ErrBuildDesktopPathMissing())
		return result
	}

	// Validate bundle configuration before starting build
	// This catches misconfigurations early (before smoke test) with clear guidance
	bundleValidation := validateBundleConfiguration(desktopPath)
	if !bundleValidation.Valid {
		failStage(result, s.timeProvider, errors.New(errors.CodeBundleInvalid, bundleValidation.Error).
			InDomain("build").
			WithRecovery(errors.RecoveryFixInput, bundleValidation.Suggestion).
			WithManualSteps([]string{
				"Check if the bundle directory exists: " + bundleValidation.BundlePath,
				"Edit package.json to add bundle to extraResources",
				"Run the pipeline again after fixing the configuration",
			}).
			WithDetails(map[string]interface{}{
				"bundle_path":       bundleValidation.BundlePath,
				"bundle_exists":     bundleValidation.BundleExists,
				"included_in_build": bundleValidation.IncludedInBuild,
			}))
		result.Logs = append(result.Logs,
			"Bundle configuration validation failed:",
			"  "+bundleValidation.Error,
			"  Suggestion: "+bundleValidation.Suggestion,
		)
		return result
	}

	if bundleValidation.BundleExists {
		result.Logs = append(result.Logs, fmt.Sprintf("Bundle configuration validated: %s", bundleValidation.BundlePath))
	}

	if s.store == nil {
		failStage(result, s.timeProvider, errors.ErrBuildStoreNotConfigured())
		return result
	}
	scenarioName := input.Config.ScenarioName
	platforms := input.Config.Platforms

	result.Logs = append(result.Logs,
		fmt.Sprintf("Building for scenario: %s", scenarioName),
		fmt.Sprintf("Desktop path: %s", desktopPath),
		fmt.Sprintf("Platforms: %v", platforms),
	)

	// Generate build ID
	buildID := fmt.Sprintf("build-%s-%d", scenarioName, time.Now().UnixMilli())

	// Initialize build status before executing the build.
	// The build service checks if the status exists and exits immediately if not,
	// so we must create it here first.
	s.initBuildStore(buildID, scenarioName, platforms, input.Provenance)

	buildCtx, cancel := context.WithTimeout(ctx, build.DefaultBuildTimeout)
	defer cancel()
	s.service.PerformScenarioDesktopBuild(buildCtx, buildID, build.ScenarioBuildRequest{
		ScenarioName: scenarioName, DesktopPath: desktopPath, Platforms: platforms,
		Clean: input.Config.Clean, Unsigned: ShouldSkipSigning(input.Config),
	})
	if checkCancellation(ctx, result, s.timeProvider) {
		return result
	}
	if buildCtx.Err() != nil {
		failStage(result, s.timeProvider, errors.ErrBuildTimedOut(buildID, build.DefaultBuildTimeout.String()))
		return result
	}
	buildStatus, ok := s.store.Get(buildID)
	if !ok {
		failStage(result, s.timeProvider, errors.ErrBuildStoreNotConfigured())
		return result
	}

	// Check build result
	if failed := s.handleBuildResult(result, buildStatus); failed {
		return result
	}

	// Update input for next stage
	input.BuildResult = buildStatus

	completeStage(result, s.timeProvider, buildStatus)

	// Log platform results
	for platform, platResult := range buildStatus.PlatformResults {
		switch platResult.Status {
		case BuildStatusReady:
			result.Logs = append(result.Logs, fmt.Sprintf("  %s: built (%s)", platform, platResult.Artifact))
		case BuildStatusSkipped:
			result.Logs = append(result.Logs, fmt.Sprintf("  %s: skipped (%s)", platform, platResult.SkipReason))
		default:
			result.Logs = append(result.Logs, fmt.Sprintf("  %s: %s", platform, platResult.Status))
		}
	}

	return result
}

// initBuildStore creates the status that the build service updates during execution.
func (s *BuildStage) initBuildStore(buildID, scenarioName string, platforms []string, provenance *BuildProvenance) {
	if s.store == nil {
		return
	}
	now := time.Unix(s.timeProvider.Now(), 0)
	metadata := map[string]interface{}{}
	if provenance != nil {
		metadata["git_commit_hash"] = provenance.GitCommitHash
		metadata["git_branch"] = provenance.GitBranch
		metadata["git_dirty"] = provenance.GitDirty
		metadata["built_at"] = provenance.BuiltAt
		metadata["version"] = provenance.Version
	}
	initialStatus := &build.Status{
		BuildID:            buildID,
		ScenarioName:       scenarioName,
		Status:             "building",
		RequestedPlatforms: platforms,
		PlatformResults:    make(map[string]*build.PlatformResult),
		CreatedAt:          now,
		BuildLog:           []string{},
		ErrorLog:           []string{},
		Artifacts:          map[string]string{},
		Metadata:           metadata,
	}
	for _, plt := range platforms {
		initialStatus.PlatformResults[plt] = &build.PlatformResult{
			Platform: plt,
			Status:   "pending",
		}
	}
	s.store.Save(initialStatus)
}

// handleBuildResult logs and checks the build status. Returns true if the stage should fail.
func (s *BuildStage) handleBuildResult(result *StageResult, buildStatus *build.Status) bool {
	switch buildStatus.Status {
	case BuildStatusReady:
		result.Logs = append(result.Logs, "All platforms built successfully")
	case BuildStatusPartial:
		result.Logs = append(result.Logs, "Build completed with some platform failures")
	case BuildStatusFailed:
		lastOutput := ""
		if len(buildStatus.ErrorLog) > 0 {
			lastOutput = buildStatus.ErrorLog[len(buildStatus.ErrorLog)-1]
		}
		failedPlatform := ""
		for platform, platResult := range buildStatus.PlatformResults {
			if platResult.Status == BuildStatusFailed {
				failedPlatform = platform
				break
			}
		}
		failStage(result, s.timeProvider, errors.ErrBuildPlatformFailed(
			fmt.Errorf("build failed: %s", lastOutput),
			failedPlatform,
			lastOutput,
		))
		result.Details = buildStatus
		return true
	}
	return false
}
