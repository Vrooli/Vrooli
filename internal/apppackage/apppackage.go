// Package apppackage makes a full app package from an app in this repository.
//
// The package has the same folders as the app's source, without the source: a
// start finds every program where a build would have put it. A private desktop
// app carries one API and static UI served by the desktop runtime.
package apppackage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/envkit-go"
	"github.com/vrooli/platform-go/managedservice"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/buildflags"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/tuning"
	component "github.com/vrooli/vrooli/packages/desktop-component"
)

// The two files that release signing expects in a stage.
const (
	ArchiveFile = "component.tar.gz"
	EntryFile   = "entry.json"
	// SignedEntryFile is the existing signed package description beside a stage.
	SignedEntryFile = "entry.signed.json"
)

// carried is what an app may read while it runs, besides its programs, its
// screens and the description of its commands. Everything else in its folder is source, tests or work in progress.
var carried = []string{
	".vrooli/service.json", ".vrooli/endpoints.json", ".vrooli/config.json", ".vrooli/config.schema.json",
	".vrooli/service-principals.json", ".vrooli/notifications.json", ".vrooli/search.json", ".vrooli/ui-manifest.json",
	".vrooli/monetization.json", ".vrooli/agent-manager", ".vrooli/program-runtime", ".vrooli/schemas",
	"config", "initialization", "prompts", "schemas", "skills", "templates",
	"manifest.json", "README.md", "LICENSE",
}

// Request is what to package. An omitted target defaults to the build host.
type Request struct {
	Root string
	App  scenario.Scenario
	// Stage is a new or empty folder for the package and its unsigned entry.
	Stage      string
	Publisher  string
	License    string
	ReleasedAt time.Time
	OS, Arch   string
	Desktop    bool
	// Log gets the output of the build tools.
	Log func(string)
}

// Build makes the package. The entry has no address yet and is not signed.
func Build(ctx context.Context, r Request) (component.Entry, error) {
	if r.OS == "" && r.Arch == "" {
		r.OS, r.Arch = runtime.GOOS, runtime.GOARCH
	}
	if !slices.Contains([]string{"windows", "linux", "darwin"}, r.OS) || !slices.Contains([]string{"amd64", "arm64"}, r.Arch) {
		return component.Entry{}, fmt.Errorf("unsupported app target %s/%s", r.OS, r.Arch)
	}
	if err := check(r.App); err != nil {
		return component.Entry{}, err
	}
	if left, err := os.ReadDir(r.Stage); err == nil && len(left) > 0 {
		return component.Entry{}, fmt.Errorf("%s is not empty", r.Stage)
	}
	if _, err := config.EnsureOwnedDirMode(r.Stage, 0o700); err != nil {
		return component.Entry{}, err
	}
	tree := filepath.Join(r.Stage, ".tree")
	defer os.RemoveAll(tree)
	b := builder{Request: r, tree: tree}
	if r.Desktop {
		launch, err := desktopLaunch(r.App, r.OS)
		if err != nil {
			return component.Entry{}, err
		}
		b.launch = &launch
	}
	if err := b.fill(ctx); err != nil {
		return component.Entry{}, err
	}
	version := r.App.Manifest.Service.Version
	entry, err := component.PackApp(tree, filepath.Join(r.Stage, ArchiveFile), component.Entry{Version: version, Publisher: r.Publisher,
		License: r.License, ReleasedAt: r.ReleasedAt.UTC().Truncate(time.Second).Format(time.RFC3339), OS: r.OS, Arch: r.Arch, Desktop: b.launch})
	if err != nil {
		return component.Entry{}, err
	}
	encoded, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return component.Entry{}, err
	}
	return entry, config.WriteOwnedFileAtomic(filepath.Join(r.Stage, EntryFile), append(encoded, '\n'), 0o600)
}

// check refuses an app that could not run from a package, with the reason.
func check(app scenario.Scenario) error {
	if app.Packaged {
		return fmt.Errorf("%s is a package already", app.Slug)
	}
	if len(app.Manifest.Lifecycle.Setup.Steps) > 0 {
		return fmt.Errorf("%s has setup steps of its own, which a package cannot run", app.Slug)
	}
	if len(app.Manifest.Components) == 0 {
		return fmt.Errorf("%s declares no components", app.Slug)
	}
	for name, part := range app.Manifest.Components {
		for _, dir := range part.Run.DataDirs {
			if !filepath.IsAbs(dir) {
				return fmt.Errorf("component %s keeps data in its own folder (%s), which an update would lose", name, dir)
			}
		}
		switch part.Build.Kind {
		case "go_module":
			if len(part.Run.Argv) == 0 || !strings.HasPrefix(part.Run.Argv[0], "{{bin.") {
				return fmt.Errorf("component %s is not started from its own program", name)
			}
		case "pnpm_vite":
			if len(part.Run.Argv) > 0 && !slices.Equal(part.Run.Argv, []string{"node", "server.js"}) {
				return fmt.Errorf("component %s does not serve its screens with node server.js", name)
			}
		default:
			return fmt.Errorf("component %s is built as %q, which cannot be packaged yet", name, part.Build.Kind)
		}
	}
	return nil
}

type builder struct {
	Request
	tree   string
	launch *component.DesktopLaunch
}

func (b builder) fill(ctx context.Context) error {
	if b.Desktop {
		if err := b.copy(".vrooli/service.json"); err != nil {
			return err
		}
		if err := b.copy(b.launch.UI); err != nil {
			return err
		}
		return b.programs(ctx, "api", b.App.Manifest.Components["api"])
	}
	commands, err := repocontract.ScenarioCLIManifestRel(b.Root)
	if err != nil {
		return err
	}
	for _, name := range append([]string{commands}, carried...) {
		if err := b.copy(name); err != nil {
			return err
		}
	}
	for name, part := range b.App.Manifest.Components {
		var err error
		if part.Build.Kind == "go_module" {
			err = b.programs(ctx, name, part)
		} else {
			err = b.screens(ctx, part)
		}
		if err != nil {
			return fmt.Errorf("component %s: %w", name, err)
		}
	}
	if err := b.programsForOthers(ctx); err != nil {
		return err
	}
	if !b.App.Manifest.CLIEnabled() {
		return nil
	}
	cli := b.App.Manifest.CLI
	name := cli.Command
	if b.OS == "windows" {
		name += ".exe"
	}
	dir := filepath.FromSlash(cli.Adapter.ModuleDir)
	return b.goBuild(ctx, filepath.Join(b.App.Path, dir), ".", filepath.Join(b.tree, dir, name), nil, nil)
}

func (b builder) programs(ctx context.Context, name string, part scenario.Component) error {
	files, err := lifecycle.BuiltFilesFor(b.App, name, b.OS)
	if err != nil {
		return err
	}
	for _, file := range files {
		relative, err := filepath.Rel(b.App.Path, file.Output)
		if err != nil || !filepath.IsLocal(relative) {
			return fmt.Errorf("%s is outside the app's own folder", file.Output)
		}
		if err := b.goBuild(ctx, filepath.Join(b.App.Path, filepath.FromSlash(part.Build.Dir)), file.Entry, filepath.Join(b.tree, relative), file.Tags, nil); err != nil {
			return err
		}
	}
	return nil
}

// programsForOthers builds what the app installs on other computers, for every
// kind of computer it runs on. An added app has no source to build it from.
func (b builder) programsForOthers(ctx context.Context) error {
	for _, program := range managedservice.All() {
		if program.Scenario != b.App.Slug || program.Carried == "" {
			continue
		}
		part, ok := b.App.Manifest.Components[program.Component]
		if !ok || part.Build.Kind != "go_module" {
			return fmt.Errorf("there is no part %q to build the %s from", program.Component, program.Label)
		}
		dir := filepath.Join(b.App.Path, filepath.FromSlash(part.Build.Dir))
		for _, target := range program.Targets {
			system, processor, _ := strings.Cut(target, "/")
			output := filepath.Join(b.tree, filepath.FromSlash(program.CarriedAt(target)))
			if err := b.goBuild(ctx, dir, program.Package, output, nil, envkit.Env{"GOOS=" + system, "GOARCH=" + processor, "CGO_ENABLED=0"}); err != nil {
				return fmt.Errorf("the %s for %s: %w", program.Label, target, err)
			}
		}
	}
	return nil
}

func (b builder) goBuild(ctx context.Context, dir, entry, output string, tags []string, target envkit.Env) error {
	policy, err := buildflags.Load(b.Root)
	if err != nil {
		return err
	}
	args := append([]string{"build"}, policy.For("scenario")...)
	if target == nil {
		target = envkit.Env{"GOOS=" + b.OS, "GOARCH=" + b.Arch}
		if b.Desktop || b.OS != runtime.GOOS || b.Arch != runtime.GOARCH {
			target = append(target, "CGO_ENABLED=0")
		}
	}
	if b.Desktop {
		flag, err := repocontract.AppRuntimeHomeBuildFlag(b.Root)
		if err != nil {
			return err
		}
		args = append(args, "-ldflags=-s -w "+flag)
	}
	// The checkout's own state says nothing about a package.
	for _, flag := range []string{"-trimpath", "-buildvcs=false"} {
		if !slices.Contains(args, flag) {
			args = append(args, flag)
		}
	}
	if len(tags) > 0 {
		args = append(args, "-tags", strings.Join(tags, ","))
	}
	return b.run(ctx, dir, append(envkit.Env{"GOWORK=off"}, target...), "go", append(args, "-o", output, entry)...)
}

// screens takes the finished screens and folds their small server into one
// file, so that the package needs node but none of its thousands of modules.
func (b builder) screens(ctx context.Context, part scenario.Component) error {
	dir := filepath.ToSlash(part.Build.Dir)
	if _, err := os.Stat(filepath.Join(b.App.Path, filepath.FromSlash(dir), "dist", "index.html")); err != nil {
		return fmt.Errorf("the screens are not built yet; run vrooli scenario setup %s: %w", b.App.Slug, err)
	}
	if err := b.copy(dir + "/dist"); err != nil {
		return err
	}
	if len(part.Run.Argv) == 0 {
		return nil
	}
	source := filepath.Join(b.App.Path, filepath.FromSlash(dir))
	esbuild, err := findEsbuild(source)
	if err != nil {
		return err
	}
	target := filepath.Join(b.tree, filepath.FromSlash(dir))
	// Some of what is folded in is written in node's older style and asks for
	// "require", which a module does not have by itself.
	banner := `import { createRequire as __createRequire } from "node:module"; const require = __createRequire(import.meta.url);`
	if err := b.run(ctx, source, nil, esbuild, "server.js", "--bundle", "--platform=node", "--format=esm", "--log-level=warning",
		"--banner:js="+banner, "--outfile="+filepath.Join(target, "server.js")); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(target, "package.json"), []byte("{\"type\":\"module\",\"private\":true}\n"), 0o644)
}

func findEsbuild(ui string) (string, error) {
	name := "esbuild"
	for _, pattern := range []string{"node_modules/esbuild/bin/", "node_modules/.pnpm/esbuild@*/node_modules/esbuild/bin/"} {
		found, err := filepath.Glob(filepath.Join(ui, filepath.FromSlash(pattern), name))
		if err != nil {
			return "", err
		}
		if len(found) > 0 {
			return found[len(found)-1], nil
		}
	}
	return "", errors.New("the tool that built the screens is not installed; run the app's setup first")
}

func (b builder) run(ctx context.Context, dir string, extra envkit.Env, name string, args ...string) error {
	command := exec.CommandContext(ctx, name, args...)
	command.Dir = dir
	command.Env = envkit.Toolchain(envkit.WithOverlay(envkit.Env(os.Environ()), envkit.SameScenario, extra), envkit.ToolchainOptions{Width: tuning.BuildWidth()})
	output, err := command.CombinedOutput()
	if b.Log != nil && len(output) > 0 {
		b.Log(string(output))
	}
	if err != nil {
		return fmt.Errorf("%s: %w: %s", filepath.Base(name), err, strings.TrimSpace(string(output[max(0, len(output)-2000):])))
	}
	return nil
}

// copy takes one file or folder along when the app has it. A package holds no
// links, and this computer's leftovers are not part of a release.
func (b builder) copy(name string) error {
	from := filepath.Join(b.App.Path, filepath.FromSlash(name))
	if _, err := os.Lstat(from); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return filepath.WalkDir(from, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(b.App.Path, path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == "node_modules" || entry.Name() == "__pycache__" {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file, and a package holds nothing else", relative)
		}
		if strings.HasSuffix(entry.Name(), ".go") {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		target := filepath.Join(b.tree, relative)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
}
