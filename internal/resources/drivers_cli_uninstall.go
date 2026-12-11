package resources

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/cliresolve"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/artifactlease"
	"github.com/vrooli/vrooli/internal/artifactledger"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/tuning"
)

func uninstallNativeCLI(controller *Controller, manifest ResourceManifest) error {
	runtimeHome, err := repocontract.VrooliUserRoot(controller.Home)
	if err != nil {
		return fmt.Errorf("resolve runtime home: %w", err)
	}
	binDir := filepath.Join(runtimeHome, "bin")
	binary := filepath.Join(binDir, externalCLIBinary(manifest))
	cleanBinary, err := filepath.Abs(binary)
	if err != nil || filepath.Dir(cleanBinary) != binDir {
		return fmt.Errorf("refuse to uninstall unsafe native CLI path %q", binary)
	}
	// Resource manifests share ~/.vrooli/bin with the control-plane and
	// scenario CLIs. A malformed or future manifest must never turn resource
	// uninstall into a root-control-plane removal.
	switch filepath.Base(cleanBinary) {
	case "vrooli", "vrooli-api", "vrooli-agent-launcher", "vrooli-policy-runner", "vrooli-gocacheprog":
		return fmt.Errorf("refuse to uninstall protected control-plane CLI %q", filepath.Base(cleanBinary))
	}
	ledger, err := artifactledger.New(controller.Home)
	if err != nil {
		return fmt.Errorf("prepare native CLI removal ledger: %w", err)
	}
	for _, artifact := range []struct {
		kind string
		path string
	}{
		{kind: "binary", path: cleanBinary},
		{kind: "manifest", path: cliutil.InstalledManifestPath(cleanBinary)},
		{kind: "build-metadata", path: cliutil.InstalledBuildMetadataPath(cleanBinary)},
	} {
		err := ledger.Guard(artifactledger.Removal{
			Path:      artifact.path,
			Subject:   cleanBinary,
			Kind:      artifact.kind,
			Component: "resources.uninstallNativeCLI",
			Predicate: "operator requested uninstall of the named resource CLI",
		}, func() error { return os.Remove(artifact.path) })
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("uninstall native CLI %s: %w", manifest.Name, err)
		}
	}
	if err := artifactlease.Remove(cleanBinary); err != nil {
		return fmt.Errorf("remove native CLI ownership record %s: %w", manifest.Name, err)
	}
	return nil
}

func runInstallCommand(ctx context.Context, controller *Controller, manifest ResourceManifest) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if manifest.ManagedService != nil && len(manifest.ManagedService.DataArtifacts) > 0 {
		if err := ensureManagedServiceDataArtifacts(ctx, controller, manifest); err != nil {
			return err
		}
	}
	if manifest.CLI != nil && manifest.CLI.Enabled {
		if sourceBuild := manifest.CLI.SourceBuild; sourceBuild != nil {
			if err := runSourceBuild(ctx, controller, manifest, sourceBuild); err != nil {
				return err
			}
		}
	}
	command := manifest.Install.Command
	if len(command) == 0 {
		command = manifest.Install.Platforms[manifestpkg.CurrentPlatform()]
	}
	if len(command) == 0 {
		return nil
	}
	program := command[0]
	// CLI setup publishes into the canonical runtime bin directory. GUI
	// launches need not inherit an interactive shell's PATH configuration.
	if manifest.CLI != nil && program == manifest.CLI.Command {
		if installed, err := cliresolve.Executable(controller.Home, program); err == nil {
			program = installed
		}
	}

	stderrTail := newTailBuffer(driversCliParameterB << driversCliParameterA)
	env, err := resourceEnvForManifest(controller.Root, controller.Home, manifest)
	if err != nil {
		return err
	}
	runCtx, cancel := context.WithTimeout(ctx, tuning.ResourceCommandTimeout())
	defer cancel()
	cmd := shell.Command(shell.Spec{
		Context: runCtx,
		Name:    program,
		Args:    command[1:],
		Dir:     controller.Root,
		Env:     env,
		Stdout:  io.Discard,
		Stderr:  stderrTail,
	})
	if err := cmd.Start(); err != nil {
		return err
	}
	waitErr := cmd.Wait()
	if runCtx.Err() != nil {
		return runCtx.Err()
	}
	if waitErr != nil {
		if detail := strings.TrimSpace(stderrTail.String()); detail != "" {
			return fmt.Errorf("%w\n%s", waitErr, detail)
		}
	}
	return waitErr
}

// runSourceBuild is the Go-native source-checkout installation path. It is
// intentionally separate from deployed resource distribution: developers with
// a checkout need Go to build changed source, while desktop bundles consume
// signed prebuilt artifacts and never reach this code.
func runSourceBuild(ctx context.Context, controller *Controller, manifest ResourceManifest, sourceBuild *scenario.CLISourceBuildConfig) error {
	if sourceBuild.Kind != "go_module" {
		return fmt.Errorf("unsupported resource source build kind %q", sourceBuild.Kind)
	}
	resourceRoot := filepath.Join(controller.Root, "resources", manifest.Name)
	moduleDir := filepath.Join(resourceRoot, filepath.FromSlash(manifest.CLI.Adapter.ModuleDir))
	manifestPath := filepath.Join(resourceRoot, "resource.json")
	installerDir := filepath.Join(controller.Root, "packages", "cli-core")
	runtimeHome, err := repocontract.VrooliUserRoot(controller.Home)
	if err != nil {
		return fmt.Errorf("resolve runtime home: %w", err)
	}
	installDir := filepath.Join(runtimeHome, "bin")
	spec := cliutil.CanonicalResourceGoModuleFreshnessSpec(resourceRoot, moduleDir, manifest.CLI.Command, manifest.CLI.Freshness.Inputs)
	args := cliutil.GoModuleInstallerArgs(moduleDir, manifestPath, manifest.CLI.Command, installDir, spec)
	stderrTail := newTailBuffer(driversCliParameterB << driversCliParameterA)
	cmd := shell.NewCommandContext(ctx, "go", args...)
	cmd.Dir = installerDir
	cmd.Env = resourceEnvForResource(controller.Root, controller.Home, manifest.Name)
	cmd.Stdout = io.Discard
	cmd.Stderr = stderrTail
	if err := runSourceBuildCommandFn(cmd); err != nil {
		if detail := strings.TrimSpace(stderrTail.String()); detail != "" {
			return fmt.Errorf("source-build resource CLI: %w\n%s", err, detail)
		}
		return fmt.Errorf("source-build resource CLI: %w", err)
	}
	return nil
}

// tailBuffer is an io.Writer that retains only the last max bytes written —
// enough to surface the tail of a failing command's stderr (where the error
// reason typically lives) without buffering unbounded output.
type tailBuffer struct {
	max int
	buf []byte
}

func newTailBuffer(max int) *tailBuffer { return &tailBuffer{max: max} }

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.buf = append(b.buf, p...)
	if len(b.buf) > b.max {
		b.buf = b.buf[len(b.buf)-b.max:]
	}
	return len(p), nil
}

func (b *tailBuffer) String() string { return string(b.buf) }
