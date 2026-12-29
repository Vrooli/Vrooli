package sourcebuild

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"time"
)

// StageBuilder is the existing supported build owner adapter. It produces an
// unsigned desktop-component app stage (entry.json and component.tar.gz) from
// a pinned source tree. Production uses only Vrooli's existing
// `vrooli scenario package` owner inside protected isolation; tests inject a
// deterministic safe implementation.
type StageBuilder interface {
	Build(ctx context.Context, run BuilderRun) (BuilderOutcome, error)
}

type BuilderRun struct {
	Request   Request
	Plan      BuildPlan
	SourceDir string
	OutputDir string
	Timeout   time.Duration
	// ExpectedBuilderIdentity binds the exact provisioned toolchain content
	// approved by the execution review.
	ExpectedBuilderIdentity string
}

type BuilderOutcome struct {
	Isolation IsolationOutcome
}

func buildPlan(req Request) BuildPlan {
	osName := "linux"
	switch {
	case req.Target == TargetDesktop && req.Platform == "windows":
		osName = "windows"
	case req.Target == TargetDesktop && req.Platform == "macos":
		osName = "darwin"
	}
	return BuildPlan{
		Target:               req.Target,
		Platform:             req.Platform,
		OS:                   osName,
		Arch:                 "amd64",
		Builder:              "vrooli scenario package",
		Packaging:            "desktop-component",
		Signing:              "separate-release-approval-or-bind",
		RequiresStartupProof: req.Target == TargetDesktop,
	}
}

// ProtectedStageBuilder runs the existing packaging owner only through the
// managed isolation boundary. The builder never executes package commands on
// the host and never falls back when isolation is unavailable.
type ProtectedStageBuilder struct {
	Isolation Isolation
	Toolchain *TrustedBuilder
}

func (b ProtectedStageBuilder) Build(ctx context.Context, run BuilderRun) (BuilderOutcome, error) {
	if b.Isolation == nil {
		return BuilderOutcome{}, newPrerequisite("workspace-sandbox managed isolation is not configured")
	}
	if run.SourceDir == "" || run.OutputDir == "" {
		return BuilderOutcome{}, newError(CodeInvalidRequest, "builder requires pinned source and output directories", nil)
	}
	if info, err := os.Lstat(run.SourceDir); err != nil || !info.IsDir() {
		return BuilderOutcome{}, newPrerequisite("pinned source directory is unavailable")
	}
	// The stage is created by the isolation owner inside the disposable
	// sandbox copy, never inside the reviewed host source tree. Source files
	// stay read-only; only this single workspace directory is writable.
	stageBase, err := newStageName()
	if err != nil {
		return BuilderOutcome{}, newPrerequisite("source build stage name is unavailable: " + err.Error())
	}
	rel := func(name string) string { return stageBase + "/" + name }

	args := []string{
		"scenario", "package", run.Request.Scenario,
		"--stage", "/workspace/" + stageBase,
		"--os", run.Plan.OS,
		"--arch", run.Plan.Arch,
		"--stage-only",
	}
	if run.Request.Target == TargetDesktop {
		args = append(args, "--desktop")
	}
	outcome, err := b.Isolation.Run(ctx, IsolationRun{
		SourceDir: run.SourceDir,
		OutputDir: run.OutputDir,
		Command:   "vrooli",
		Args:      args,
		Env: map[string]string{
			"VROOLI_ROOT": "/workspace",
			"NO_COLOR":    "1",
		},
		Outputs:                   []string{rel(EntryFileName), rel(PackageFileName)},
		OptionalOutputs:           []string{rel(StartCheckFileName)},
		Timeout:                   run.Timeout,
		Toolchain:                 b.Toolchain,
		ExpectedToolchainIdentity: run.ExpectedBuilderIdentity,
		WritablePaths:             []string{stageBase},
	})
	if err != nil {
		if typed, ok := err.(*Error); ok {
			return BuilderOutcome{}, typed
		}
		return BuilderOutcome{}, newError(CodeBuildFailed, "protected scenario package build failed", err)
	}
	return BuilderOutcome{Isolation: outcome}, nil
}

func newStageName() (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return ".deployment-manager-stage-" + hex.EncodeToString(raw[:]), nil
}
