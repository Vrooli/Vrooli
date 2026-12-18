package setup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/tuning"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/buildflags"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/buildsnapshot"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/shell"
)

func RunBuild(root, home string, stdout, stderr io.Writer) error {
	if err := lifecycle.ProvisionGeneratedPackages(root, home, stdout, stdout); err != nil {
		return fmt.Errorf("provision generated packages: %w", err)
	}
	buildDir := filepath.Join(config.RepoConfigDir(root), "build")
	if outputDir := strings.TrimSpace(os.Getenv("VROOLI_BUILD_DIR")); outputDir != "" {
		buildDir = outputDir
	}
	if err := os.MkdirAll(buildDir, tuning.PermDir); err != nil {
		return err
	}

	gitCommit := "unknown"
	if output, err := shell.Output(shell.Spec{Dir: root, Name: "git", Args: []string{"rev-parse", "HEAD"}}); err == nil {
		if value := strings.TrimSpace(string(output)); value != "" {
			gitCommit = value
		}
	}
	buildTime := time.Now().UTC().Format(time.RFC3339)
	stageDir, err := os.MkdirTemp(buildDir, ".build-*")
	if err != nil {
		return fmt.Errorf("create build staging directory: %w", err)
	}
	defer os.RemoveAll(stageDir)

	// Compile from an immutable capture of the compiler inputs so a concurrent
	// edit cannot split the artifact from its fingerprint, schema descriptor or
	// provenance record. This replaces the old scan-compile-rescan guard.
	_, _ = fmt.Fprintf(stdout, "Building from a snapshot of the compiler inputs (HEAD %s).\n", shortCommit(gitCommit))
	return buildFromSnapshotWithProgress(context.Background(), root, buildCohortSourcePaths, stdout, func(buildRoot string) error {
		buildEnv, err := freezeGoBuildEnvironment(buildRoot, stageDir)
		if err != nil {
			return fmt.Errorf("capture Go build environment: %w", err)
		}

		goFlags := []string{"-trimpath"}
		if policy, policyErr := buildflags.Load(buildRoot); policyErr == nil && len(policy.For("develop")) > 0 {
			goFlags = policy.For("develop")
		}
		if err := rejectUnsupportedGoFlags(goFlags); err != nil {
			return err
		}
		// The snapshot is a temporary worktree (its .git is a file, not a
		// directory), so Go's VCS discovery would walk outside it and stamp
		// whatever repository it happened to find. Provenance comes from the
		// injected fingerprint and commit instead. Distribution builds already
		// pin the same flag.
		if !slices.Contains(goFlags, "-buildvcs=false") {
			goFlags = append(goFlags, "-buildvcs=false")
		}

		type buildStep struct {
			name  string
			build func(string) error
		}
		var rootCLIReceipt buildinfo.ExecutableBuildReceipt
		steps := []buildStep{
			{name: "vrooli-api", build: func(output string) error {
				return buildProjectBinary(buildRoot, output, "./cmd/vrooli-api", buildinfo.FingerprintTargetsForExecutable("vrooli-api"), gitCommit, buildTime, buildEnv.root, buildEnv.goCommand, goFlags, stdout, stderr)
			}},
			{name: "vrooli", build: func(output string) error {
				var err error
				rootCLIReceipt, err = buildLocalCLIBinary(context.Background(), buildRoot, stageDir, output, buildEnv, goFlags, gitCommit, buildTime, stdout, stderr, true)
				return err
			}},
			{name: "vrooli-watchdog", build: func(output string) error {
				return buildProjectBinary(buildRoot, output, "./cmd/vrooli-watchdog", buildinfo.FingerprintTargetsForExecutable("vrooli-watchdog"), gitCommit, buildTime, buildEnv.root, buildEnv.goCommand, goFlags, stdout, stderr)
			}},
			{name: "vrooli-atomic-install", build: func(output string) error {
				return buildProjectBinary(buildRoot, output, "./cmd/vrooli-atomic-install", buildinfo.FingerprintTargetsForExecutable("vrooli-atomic-install"), gitCommit, buildTime, buildEnv.root, buildEnv.goCommand, goFlags, stdout, stderr)
			}},
			{name: "vrooli-agent-launcher", build: func(output string) error {
				return buildProjectBinary(buildRoot, output, "./cmd/vrooli-agent-launcher", []string{"cmd/vrooli-agent-launcher", "packages/cli-core", "packages/opencode-version"}, gitCommit, buildTime, buildEnv.root, buildEnv.goCommand, goFlags, stdout, stderr)
			}},
			{name: "vrooli-gocacheprog", build: func(output string) error {
				return buildProjectBinary(buildRoot, output, "./cmd/vrooli-gocacheprog", buildinfo.FingerprintTargetsForExecutable("vrooli-gocacheprog"), gitCommit, buildTime, buildEnv.root, buildEnv.goCommand, goFlags, stdout, stderr)
			}},
			{name: "vrooli-policy-runner", build: func(output string) error {
				return buildNestedModuleBinary(filepath.Join(buildRoot, "cmd", "vrooli-policy-runner"), output, buildEnv.nested, buildEnv.goCommand, stdout, stderr)
			}},
		}

		var buildErrors []error
		for _, step := range steps {
			stagedPath := filepath.Join(stageDir, step.name)
			if err := step.build(stagedPath); err != nil {
				buildErrors = append(buildErrors, fmt.Errorf("build %s: %w", step.name, err))
			}
		}
		if err := errors.Join(buildErrors...); err != nil {
			return fmt.Errorf("project build failed; existing binaries were left untouched:\n%w", err)
		}
		if err := buildEnv.verifyWorkspaces(); err != nil {
			return err
		}
		if err := buildEnv.verifyNoVendor(); err != nil {
			return err
		}
		stagedRootCLI := filepath.Join(stageDir, "vrooli")
		if err := buildinfo.WriteExecutableBuildReceipt(stagedRootCLI, rootCLIReceipt); err != nil {
			return fmt.Errorf("stage root CLI build receipt: %w", err)
		}

		for _, step := range steps {
			stagedPath := filepath.Join(stageDir, step.name)
			finalPath := filepath.Join(buildDir, step.name)
			if step.name == "vrooli" {
				if err := buildinfo.PublishExecutableBuildBundle(stagedPath, finalPath); err != nil {
					return fmt.Errorf("publish root CLI artifact bundle: %w", err)
				}
			} else {
				if err := platform.AtomicReplace(stagedPath, finalPath); err != nil {
					return fmt.Errorf("publish built %s: %w", step.name, err)
				}
			}
		}
		return nil
	})
}

// buildFromSnapshot runs build against an immutable capture of root's compiler
// inputs. The live checkout is read once, for the snapshot: everything the
// build compiles and everything the artifact records then describe the same
// moment, however many agents edit the checkout meanwhile.
func buildFromSnapshot(ctx context.Context, root string, targets []string, build func(buildRoot string) error) error {
	return buildFromSnapshotWithProgress(ctx, root, targets, io.Discard, build)
}

func buildFromSnapshotWithProgress(ctx context.Context, root string, targets []string, progress io.Writer, build func(buildRoot string) error) error {
	started := time.Now()
	_, _ = fmt.Fprintln(progress, "Capturing project compiler inputs...")
	snapshot, err := buildsnapshot.Create(ctx, buildsnapshot.Options{Root: root, Targets: targets})
	if err != nil {
		return err
	}
	defer func() { _ = snapshot.Remove(context.WithoutCancel(ctx)) }()
	_, _ = fmt.Fprintf(progress, "Captured project compiler inputs: %d files, %d bytes, %s.\n", snapshot.Files, snapshot.Bytes, time.Since(started).Round(time.Millisecond))
	return build(snapshot.Dir)
}

func shortCommit(commit string) string {
	if len(commit) > 12 {
		return commit[:12]
	}
	return commit
}

// These are the seven command roots and all of their in-repository module
// replacements. Excluding unrelated scenarios avoids treating their test
// fixtures as build inputs to the control plane.
var buildCohortSourcePaths = []string{
	"cmd/vrooli", "cmd/vrooli-watchdog", "cmd/vrooli-api", "cmd/vrooli-atomic-install", "cmd/vrooli-agent-launcher", "cmd/vrooli-gocacheprog", "cmd/vrooli-policy-runner",
	"internal", "cli", "packages", "scenarios/scenario-to-desktop/runtime", "go.mod", "go.sum",
}

func buildProjectBinary(root, outputPath, target string, fingerprintPaths []string, gitCommit, buildTime string, env []string, goCommand string, goFlags []string, stdout, stderr io.Writer) error {
	fingerprint, err := buildinfo.ComputeSourceFingerprintForPaths(root, fingerprintPaths...)
	if err != nil {
		return err
	}
	return buildProjectBinaryWithFingerprint(root, outputPath, target, fingerprint, gitCommit, buildTime, env, goCommand, goFlags, stdout, stderr)
}

// buildProjectBinaryWithReceipt is the root CLI's typed stamping path. It
// accepts the receipt already computed from the immutable build snapshot, so
// the linker identity and sidecar cannot diverge through separate scans.
func buildProjectBinaryWithReceipt(ctx context.Context, root, outputPath, target string, receipt buildinfo.ExecutableBuildReceipt, gitCommit, buildTime string, env []string, goCommand string, goFlags []string, stdout, stderr io.Writer) error {
	if !receipt.MatchesExecutable("vrooli") || target != "./cmd/vrooli" {
		return fmt.Errorf("root CLI build requires a vrooli fingerprint receipt and ./cmd/vrooli target")
	}
	return buildProjectBinaryWithFingerprints(ctx, root, outputPath, target, receipt.SourceFingerprint, receipt.ContextFingerprint, gitCommit, buildTime, env, goCommand, goFlags, stdout, stderr)
}

func buildProjectBinaryWithFingerprint(root, outputPath, target, fingerprint, gitCommit, buildTime string, env []string, goCommand string, goFlags []string, stdout, stderr io.Writer) error {
	return buildProjectBinaryWithFingerprints(context.Background(), root, outputPath, target, fingerprint, "", gitCommit, buildTime, env, goCommand, goFlags, stdout, stderr)
}

func buildProjectBinaryWithFingerprints(ctx context.Context, root, outputPath, target, fingerprint, contextFingerprint, gitCommit, buildTime string, env []string, goCommand string, goFlags []string, stdout, stderr io.Writer) error {
	ldflags := fmt.Sprintf(
		"-s -w -X %s.GitCommit=%s -X %s.BuildTime=%s -X %s.Fingerprint=%s",
		"github.com/vrooli/vrooli/internal/buildinfo",
		gitCommit,
		"github.com/vrooli/vrooli/internal/buildinfo",
		buildTime,
		"github.com/vrooli/vrooli/internal/buildinfo",
		fingerprint,
	)
	if contextFingerprint != "" {
		ldflags += " -X github.com/vrooli/vrooli/internal/buildinfo.BuildContextFingerprint=" + contextFingerprint
	}
	runtimeHomeFlag, err := buildinfo.RuntimeHomeBuildFlag(root)
	if err != nil {
		return fmt.Errorf("freeze build runtime-home authority: %w", err)
	}
	ldflags += " " + runtimeHomeFlag
	if target == "./cmd/vrooli-watchdog" {
		ldflags += " -X main.buildVersion=" + buildinfo.ManagedWatchdogVersion(fingerprint)
	}

	spec := shell.Spec{
		Context: ctx,
		Name:    goCommand,
		Args:    append(append([]string{"build"}, goFlags...), "-ldflags", ldflags, "-o", outputPath, target),
		Dir:     root,
		Env:     env,
		Stdout:  stdout,
		Stderr:  stderr,
		Stdin:   os.Stdin,
	}
	if contextFingerprint != "" && ctx.Done() != nil {
		return cliinstall.RunOwnedCLICommand(ctx, shell.CommandWithDefaults(spec))
	}
	return shell.Run(spec)
}

// buildNestedModuleBinary builds a binary whose source lives in its own Go
// module beneath the repo root.
//
// vrooli-policy-runner is deliberately a separate module: it is the process
// boundary for native coding-agent hooks, runs on every Bash tool call, and
// must not drag in the main module's dependency graph. That isolation means it
// cannot be built with `go build ./cmd/...` from the repo root, so it builds
// from its own directory and does not receive the main module's buildinfo
// ldflags (those -X symbols do not exist in this module).
func buildNestedModuleBinary(moduleDir, outputPath string, env []string, goCommand string, stdout, stderr io.Writer) error {
	// -buildvcs=false: this module is often built inside a snapshot worktree,
	// whose .git is a file. Go's VCS discovery would then walk out of the tree
	// and stamp an unrelated repository, or fail outright.
	return shell.Run(shell.Spec{
		Name:   goCommand,
		Args:   []string{"build", "-trimpath", "-buildvcs=false", "-o", outputPath, "."},
		Dir:    moduleDir,
		Env:    env,
		Stdout: stdout,
		Stderr: stderr,
		Stdin:  os.Stdin,
	})
}
