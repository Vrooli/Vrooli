package pipeline

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
	"scenario-to-desktop-api/artifactcustody"
	"scenario-to-desktop-api/bundle"
	"scenario-to-desktop-api/generation"
	"scenario-to-desktop-api/preflight"
)

// CandidateProject prepares a bundled desktop project with the same admission,
// packaging, preflight and generation stages as a local installer. Production
// trust and the candidate workspace are fixed here, outside the RPC payload.
type CandidateProject struct {
	RepoRoot     string
	Builds       generation.BuildStore
	Preflight    preflight.Service
	ResourceRoot string
	ToolRoot     string
}

// The VPS snapshot omits desktop peers and the desktop runtime. Resolve
// those from the same commit without copying ignored developer outputs.
func (p CandidateProject) Checkout(ctx context.Context, commit, dest string) error {
	if (len(commit) != 40 && len(commit) != 64) || strings.Trim(commit, "0123456789abcdef") != "" || !filepath.IsAbs(p.RepoRoot) {
		return errors.New("a pinned desktop source repository is required")
	}
	for _, args := range [][]string{
		{"clone", "--local", "--shared", "--no-checkout", "--", p.RepoRoot, dest},
		{"-C", dest, "--no-replace-objects", "-c", "core.autocrlf=false", "-c", "core.eol=lf", "checkout", "--detach", commit},
	} {
		if err := exec.CommandContext(ctx, "git", args...).Run(); err != nil {
			return fmt.Errorf("check out the desktop peer sources at %s: %w", commit, err)
		}
	}
	hash, err := exec.CommandContext(ctx, "git", "-C", dest, "rev-parse", "HEAD").Output()
	if err != nil || strings.TrimSpace(string(hash)) != commit {
		return errors.New("desktop checkout does not match the source release")
	}
	return nil
}

type candidateRuntime string

func (root candidateRuntime) Resolve() (string, error) {
	dir := filepath.Join(string(root), "scenarios", "scenario-to-desktop", "runtime")
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", errors.New("the pinned desktop runtime is unavailable")
	}
	return dir, nil
}

func (p CandidateProject) Generate(ctx context.Context, root, scenario, platform string) error {
	app := filepath.Join(root, "scenarios", scenario)
	renderer, err := artifactcustody.FileDigest(filepath.Join(app, "ui", "dist", "index.html"))
	if err != nil {
		return fmt.Errorf("pinned desktop renderer unavailable: %w", err)
	}
	// Signing policy is applied to the generated project by the candidate
	// owner only. Never auto-discover or provision keys during generation.
	signDuringGeneration := false
	input := &StageInput{PipelineID: uuid.NewString(), ScenarioPath: app, Config: &PipelineConfig{
		ScenarioName: scenario, DeploymentMode: DeploymentModeBundled, StrategyID: generation.DefaultStrategyID,
		Platforms: []string{platform}, LocationMode: "proper", Sign: &signDuringGeneration,
		ArtifactTrustMode:    resourcedeployment.ArtifactTrustProduction,
		ResourceArtifactRoot: p.ResourceRoot, ToolArtifactRoot: p.ToolRoot,
		Stages: []string{StageResolveDeployment, StageBundle, StagePreflight, StageGenerate},
	}}
	analyzer := generation.NewAnalyzer(root)
	generator := generation.NewService(generation.WithVrooliRoot(root), generation.WithTemplateDir(filepath.Join(root, "scenarios", "scenario-to-desktop", "templates")), generation.WithBuildStore(p.Builds))
	packager := bundle.NewPackager(bundle.WithRuntimeResolver(candidateRuntime(root)))
	for _, stage := range []Stage{
		NewResolveDeploymentStage(),
		NewBundleStage(WithBundlePackager(packager), WithManifestGenerator(NewDeploymentManagerGenerator())),
		NewPreflightStage(WithPreflightService(p.Preflight), WithBundleabilityChecker(analyzer)),
		NewGenerateStage(WithGenerateService(generator), WithScenarioAnalyzer(analyzer), WithGenerateBuildStore(p.Builds)),
	} {
		if err := ctx.Err(); err != nil {
			return err
		}
		result := stage.Execute(ctx, input)
		if result.Status != StatusCompleted {
			return fmt.Errorf("desktop %s did not complete: %s", stage.Name(), result.Error)
		}
		switch stage.Name() {
		case StageResolveDeployment:
			if input.ResourceDeploymentPlan == nil || !input.ResourceDeploymentPlan.Promotable {
				return errors.New("the desktop resource plan is not promotable")
			}
		case StageBundle:
			if input.BundleResult == nil {
				return errors.New("desktop bundle receipt missing")
			}
			if err := verifyDesktopRendererEntry(input.BundleResult.ManifestPath, renderer); err != nil {
				return err
			}
		}
	}
	if input.DesktopPath != filepath.Join(app, "platforms", "electron") {
		return errors.New("generated desktop project is outside the pinned checkout")
	}
	return nil
}
