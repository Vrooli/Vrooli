package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/packagegov"
)

func provisionSharedPackageWithOptions(dependency sharedPackageDependency, stdout, logWriter io.Writer, options sharedPackageProvisionOptions) error {
	if err := validateGeneratedOwnerContract(dependency.Package); err != nil {
		return err
	}
	if dependencyUsesProtoArtifact(dependency) && strings.TrimSpace(options.Scenario) != "" {
		return provisionSelectedProtoArtifact(dependency, options, logWriter)
	}
	commands := append([]packagegov.CommandSpec{}, dependency.Generation...)
	commands = append(commands, dependency.Build...)
	if len(commands) == 0 {
		// A file dependency may be source-only. Its consumer's package manager
		// links the source tree directly, so there is no artifact to provision.
		// Empty lifecycle manifests are the explicit governed representation of
		// that case; do not manufacture a build or reject an otherwise valid
		// dependency.
		return nil
	}
	if options.Context == nil {
		options.Context = context.Background()
	}
	var release func()
	if strings.TrimSpace(options.Home) != "" {
		var err error
		release, err = acquireSharedPackageLockContext(options.Context, options.Home, dependency.Name, dependency.Root, logWriter)
		if err != nil {
			return &SharedPackageProvisioningError{
				PackageName: dependency.Name,
				Command:     "shared package lock",
				Reason:      "could not acquire",
				Err:         err,
			}
		}
		defer release()
		if dependencyUsesProtoArtifact(dependency) && strings.TrimSpace(options.Scenario) == "" {
			baseEnv := options.Env
			if baseEnv == nil {
				baseEnv = os.Environ()
			}
			options.Env = append(append([]string(nil), baseEnv...), protoLockHeldEnv+"=true")
		}
	}

	for _, command := range commands {
		commandText := strings.Join(command.Run, " ")
		if len(command.Outputs) == 0 {
			return &SharedPackageProvisioningError{
				PackageName: dependency.Name,
				Command:     commandText,
				Reason:      "declares no build outputs",
			}
		}
		freshnessStartedAt := time.Now()
		fresh, err := sharedPackageOutputsFresh(options.Home, dependency.Root, command.Name, command.Outputs, command.Inputs, command.Ignore, []string{command.ArtifactSelection})
		_, _ = fmt.Fprintf(logWriter, "shared-package-freshness event=checked package=%q command=%q fresh=%t elapsed_ms=%d\n", dependency.Name, command.Name, fresh, time.Since(freshnessStartedAt).Milliseconds())
		if err != nil {
			return &SharedPackageProvisioningError{PackageName: dependency.Name, Command: commandText, Reason: "could not inspect declared outputs", Err: err}
		}
		if fresh {
			_, _ = fmt.Fprintf(logWriter, "shared package %s: %s outputs are fresh\n", dependency.Name, command.Name)
			continue
		}
		// Release bundles carry their published package outputs. On a release
		// target (artifact mode) there is no source build toolchain budget and
		// no reason to regenerate outputs that shipped with the immutable
		// release. Only fall back to running the command when an output is
		// actually absent.
		if releaseInstallation() {
			if outputs, outputErr := declaredOutputFiles(dependency.Root, command.Outputs); outputErr == nil && len(outputs) > 0 {
				_, _ = fmt.Fprintf(logWriter, "shared package %s: %s outputs shipped with release; skipping source rebuild\n", dependency.Name, command.Name)
				continue
			}
		}
		// The package lock excludes other lifecycle builds, but it cannot
		// exclude an agent editing this shared worktree. Bind this build to the
		// source digest observed before execution and refuse to stamp its outputs
		// if the source changes while the command runs.
		buildSnapshot, err := sharedPackageSourceSnapshotWithHome(options.Home, dependency.Root, command.Outputs, command.Inputs, command.Ignore, []string{command.ArtifactSelection})
		buildSourceDigest := buildSnapshot.Digest
		if err != nil {
			return &SharedPackageProvisioningError{PackageName: dependency.Name, Command: commandText, Reason: "could not snapshot sources before build", Err: err}
		}

		startedAt := time.Now()
		_, _ = fmt.Fprintf(logWriter, "shared-package-command event=start package=%q command=%q root=%q pid=%d\n", dependency.Name, commandText, dependency.Root, os.Getpid())
		evidenceWriter := &sharedPackageRuntimeEvidenceWriter{writer: stdout, logWriter: logWriter, packageName: dependency.Name}
		buildErr := packagegov.RunCommandsWithOptions(dependency.Root, []packagegov.CommandSpec{command}, evidenceWriter, evidenceWriter, packagegov.CommandOptions{
			Env:      options.Env,
			Stdin:    options.Stdin,
			Scenario: options.Scenario,
		})
		_, _ = fmt.Fprintf(logWriter, "shared-package-command event=end package=%q command=%q root=%q pid=%d duration_ms=%d status=%q\n", dependency.Name, commandText, dependency.Root, os.Getpid(), time.Since(startedAt).Milliseconds(), commandStatus(buildErr))
		afterSnapshot, err := sharedPackageSourceSnapshotWithHome(options.Home, dependency.Root, command.Outputs, command.Inputs, command.Ignore, []string{command.ArtifactSelection})
		afterBuildDigest := afterSnapshot.Digest
		if err != nil {
			return &SharedPackageProvisioningError{PackageName: dependency.Name, Command: commandText, Reason: "could not verify sources after build", Err: errors.Join(err, buildErr)}
		}
		// A command that declares an artifact selection publishes and selects an
		// artifact as its own output (protogen generate, the component library
		// build), so the selection moving while it ran is its doing. The package
		// lock serializes lifecycle publishers, and the outputs are materialized
		// from what is now selected. Any change to a source file is still a
		// concurrent edit and is refused.
		stampDigest := buildSourceDigest
		if afterBuildDigest != buildSourceDigest {
			if command.ArtifactSelection != "" && afterSnapshot.Selection != buildSnapshot.Selection && len(afterSnapshot.changedFilesSince(buildSnapshot)) == 0 {
				_, _ = fmt.Fprintf(logWriter, "shared-package-command event=selection-moved package=%q command=%q selection=%q action=%q\n", dependency.Name, command.Name, command.ArtifactSelection, "recorded freshness against the artifact the build selected")
				stampDigest = afterBuildDigest
			} else {
				changed := summarizeChangedFiles(afterSnapshot.changedSince(buildSnapshot))
				_, _ = fmt.Fprintf(logWriter, "shared-package-command event=source-changed package=%q command=%q before_digest=%q after_digest=%q changed=%q action=%q\n", dependency.Name, command.Name, buildSourceDigest, afterBuildDigest, changed, "refused freshness stamp and restart candidate")
				return &SharedPackageProvisioningError{
					PackageName: dependency.Name,
					Command:     commandText,
					Code:        "source-changed-during-build",
					Reason:      "shared package source changed while the build was running (" + changed + "); lifecycle refused to mark these outputs current. Retry after package edits settle",
					Err:         buildErr,
				}
			}
		}
		if buildErr != nil {
			return &SharedPackageProvisioningError{PackageName: dependency.Name, Command: commandText, Reason: "failed", Err: buildErr}
		}
		files, err := declaredOutputFiles(dependency.Root, command.Outputs)
		if err != nil {
			return &SharedPackageProvisioningError{PackageName: dependency.Name, Command: commandText, Reason: "could not inspect outputs after provisioning", Err: err}
		}
		if len(files) == 0 {
			return &SharedPackageProvisioningError{PackageName: dependency.Name, Command: commandText, Reason: "completed without producing a declared output"}
		}
		// The owner verified its fallback for this consumer. Sharing a fresh
		// stamp would let a different consumer skip that compatibility check.
		if evidenceWriter.degraded {
			continue
		}
		// Record the sources behind these outputs so an unchanged package is
		// not regenerated on the next start. Failing to record is not fatal —
		// the cost is only regenerating again — but it must never be silent,
		// because a stamp that is never written looks exactly like a cache
		// that never helps.
		if err := recordSharedPackageStampForDigest(options.Home, dependency, command, stampDigest); err != nil {
			_, _ = fmt.Fprintf(logWriter, "shared package %s: could not record %s freshness stamp: %v\n", dependency.Name, command.Name, err)
		}
	}
	// Repository setup owns generation, but standalone Go consumers also need
	// the selected immutable artifact and its freshness stamp. Materialize it
	// after generation so a scoped publication cannot leave installed CLIs
	// apparently current while their shared generated contract changed.
	if dependencyUsesProtoArtifact(dependency) && strings.TrimSpace(options.Scenario) == "" {
		if err := provisionSelectedProtoArtifact(dependency, options, logWriter); err != nil {
			return err
		}
	}
	return nil
}
