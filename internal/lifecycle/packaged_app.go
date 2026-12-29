package lifecycle

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vrooli/api-core/staleness"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/appdata"
	"github.com/vrooli/vrooli/internal/buildinfo"
	nodert "github.com/vrooli/vrooli/internal/nodejsruntime"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// carriesBuilds reports whether an app is started from builds that came with it.
// A signed package has no source on this computer, and a release installation
// must never turn a start into a source build.
func carriesBuilds(item scenario.Scenario) bool {
	return item.Packaged || releaseInstallation()
}

// releaseInstallation reports whether this whole Vrooli came as a release.
func releaseInstallation() bool {
	return os.Getenv(buildinfo.ArtifactModeEnvVar) == "1"
}

// settleAppData gives an app the data that the copy about to start can read:
// back after an update that was cut off, or out of an earlier release's folder.
// The installer does this itself for the copy it tries by path.
func (r *Runner) settleAppData(ctx context.Context, item scenario.Scenario, opts StartOptions) error {
	key := scenarioruntime.InstanceKey{Scenario: item.Slug, Variant: item.Variant}.Normalize()
	if !key.IsLive() || opts.CustomPath != "" || opts.InstanceStorageRoot != "" {
		return nil
	}
	return appdata.BeforeStart(ctx, r.Root, r.Home, item.Slug, item.Path)
}

// packagedRunEnvironment tells an app's own startup check that there is nothing
// here to rebuild itself from.
func packagedRunEnvironment(env map[string]string) map[string]string {
	env = cloneStringMap(env)
	if env == nil {
		env = map[string]string{}
	}
	env[staleness.SkipEnvVar] = "true"
	return env
}

// NodeVersion is the Node that an app's own programs run with, or empty when it
// needs none or runs in a source checkout with the one that is there. What came
// built gets the release that it names, otherwise the one that Vrooli pins: the
// computer it came to may have no Node at all, or one that nobody tried it with.
func NodeVersion(item scenario.Scenario) (string, error) {
	if version := strings.TrimSpace(item.Manifest.Runtime.Node.Version); version != "" {
		return version, nil
	}
	if carriesBuilds(item) {
		for _, component := range item.Manifest.Components {
			if len(component.Run.Argv) > 0 && component.Run.Argv[0] == "node" {
				return nodert.PinnedVersion()
			}
		}
	}
	return "", nil
}

// EnsureNode returns the folder of the Node that an app runs with, and fetches
// it when this computer lacks it. It is empty when NodeVersion is.
func EnsureNode(ctx context.Context, home string, item scenario.Scenario) (string, error) {
	version, err := NodeVersion(item)
	if err != nil || version == "" {
		return "", err
	}
	manager := nodert.RuntimeManager{Home: home}
	if strings.TrimSpace(item.Manifest.Runtime.Node.Version) == "" {
		return manager.EnsurePinned(ctx)
	}
	return manager.Ensure(ctx, version)
}

// packagedBuildIdentity names the exact release that serves. The marker holds
// the fingerprint of every other file in the package, so two releases with the
// same version number still have different identities.
func packagedBuildIdentity(item scenario.Scenario) (string, error) {
	data, err := os.ReadFile(filepath.Join(item.SourcePath(), filepath.FromSlash(repocontract.AppPackageMarker)))
	if err != nil {
		return "", fmt.Errorf("read app package marker for build identity: %w", err)
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(data)), nil
}

// BuiltFile is one program that a component's build makes.
type BuiltFile struct {
	// Entry is the Go package, relative to the component's build folder.
	Entry  string
	Output string
	Tags   []string
}

// BuiltFiles returns what the build of one component makes and where a start
// looks for it. Packaging uses it, so that a package has the layout a start
// expects.
func BuiltFiles(item scenario.Scenario, name string) ([]BuiltFile, error) {
	return BuiltFilesFor(item, name, runtime.GOOS)
}

// BuiltFilesFor resolves the same lifecycle outputs for a release target.
func BuiltFilesFor(item scenario.Scenario, name, system string) ([]BuiltFile, error) {
	component, ok := item.Manifest.Components[name]
	if !ok {
		return nil, fmt.Errorf("app %q has no component %q", item.Slug, name)
	}
	spec := builderRegistry[strings.TrimSpace(component.Build.Kind)]
	targets, err := componentBuildTargets(name, item.Path, item.Slug, component, spec, system)
	if err != nil {
		return nil, err
	}
	files := make([]BuiltFile, 0, len(targets))
	for _, target := range targets {
		files = append(files, BuiltFile{Entry: target.Entry, Output: target.Output, Tags: target.Tags})
	}
	return files, nil
}
