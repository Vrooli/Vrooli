package scenariocli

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
	"strings"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/envkit-go"
	repocontract "github.com/vrooli/repo-contract-go"
)

type serviceManifest struct {
	CLI *cliConfig `json:"cli,omitempty"`
}

type cliConfig struct {
	Enabled   bool               `json:"enabled"`
	Command   string             `json:"command,omitempty"`
	Adapter   cliAdapterConfig   `json:"adapter,omitempty"`
	Freshness *cliFreshnessCheck `json:"freshness,omitempty"`
}

type cliAdapterConfig struct {
	Kind      string `json:"kind,omitempty"`
	ModuleDir string `json:"module_dir,omitempty"`
}

type cliFreshnessCheck struct {
	Inputs []string `json:"inputs,omitempty"`
}

type installMetadata struct {
	BinaryName  string `json:"binary_name"`
	Fingerprint string `json:"fingerprint"`
}

type scenarioCLI struct {
	name         string
	binaryName   string
	scenarioPath string
	servicePath  string
	modulePath   string
	config       *cliConfig
}

func ResolveExecutable(root, home, name string) (string, error) {
	return ResolveExecutableContext(context.Background(), root, home, name)
}

func ResolveExecutableContext(ctx context.Context, root, home, name string) (string, error) {
	root = filepath.Clean(strings.TrimSpace(root))
	name = strings.TrimSpace(name)
	if root == "" {
		return "", errors.New("repo root is required")
	}
	if name == "" {
		return "", errors.New("scenario name is required")
	}

	home = strings.TrimSpace(home)
	location, err := repocontract.LocateApp(root, home, name)
	if err != nil {
		return "", fmt.Errorf("discover scenario CLI %q: %w", name, err)
	}
	item, err := discoverScenarioCLI(location)
	if err != nil {
		return "", err
	}
	if repocontract.IsAppPackage(location.Path) {
		// A package brings its command, built and checked. Run that one.
		path := filepath.Join(item.modulePath, item.binaryName)
		if runtime.GOOS == "windows" {
			path += ".exe"
		}
		if err := requireFile(path); err != nil {
			return "", fmt.Errorf("discover scenario CLI %q: %w", name, err)
		}
		return path, nil
	}
	if err := ensureScenarioCLI(ctx, root, home, item); err != nil {
		return "", err
	}
	return installedBinaryPath(home, item.binaryName)
}

func ResolveExecutableFromRepoRoot(name string) (string, error) {
	return ResolveExecutableFromRepoRootContext(context.Background(), name)
}

func ResolveExecutableFromRepoRootContext(ctx context.Context, name string) (string, error) {
	root, err := repocontract.FindRepoRootFromEnvOrCWD()
	if err != nil {
		return "", err
	}
	home, _ := userHomeDir()
	return ResolveExecutableContext(ctx, root, home, name)
}

func discoverScenarioCLI(location repocontract.AppLocation) (scenarioCLI, error) {
	name, scenarioRoot, servicePath := location.ID, location.Path, location.ServicePath()
	manifest, err := readServiceManifest(servicePath)
	if err != nil {
		return scenarioCLI{}, fmt.Errorf("discover scenario CLI %q: %w", name, err)
	}
	if manifest.CLI == nil || !manifest.CLI.Enabled {
		return scenarioCLI{}, fmt.Errorf("discover scenario CLI %q: %w", name, fs.ErrNotExist)
	}

	item := scenarioCLI{
		name:         name,
		binaryName:   strings.TrimSpace(manifest.CLI.Command),
		scenarioPath: scenarioRoot,
		servicePath:  servicePath,
		config:       manifest.CLI,
	}
	switch item.config.Adapter.Kind {
	case "go_module":
		item.modulePath = filepath.Join(scenarioRoot, filepath.FromSlash(item.config.Adapter.ModuleDir))
		if repocontract.IsAppPackage(scenarioRoot) {
			return item, nil
		}
		if err := requireFile(filepath.Join(item.modulePath, "go.mod")); err != nil {
			return scenarioCLI{}, fmt.Errorf("discover scenario CLI %q: %w", name, err)
		}
	default:
		return scenarioCLI{}, fmt.Errorf("discover scenario CLI %q: unsupported adapter kind %q", name, item.config.Adapter.Kind)
	}
	return item, nil
}

func readServiceManifest(path string) (serviceManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return serviceManifest{}, err
	}
	var manifest serviceManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return serviceManifest{}, fmt.Errorf("parse %s: %w", path, err)
	}
	if manifest.CLI != nil {
		if err := manifest.CLI.validate(); err != nil {
			return serviceManifest{}, fmt.Errorf("validate cli in %s: %w", path, err)
		}
	}
	return manifest, nil
}

func (cfg *cliConfig) validate() error {
	if cfg == nil || !cfg.Enabled {
		return nil
	}
	cfg.Command = strings.TrimSpace(cfg.Command)
	cfg.Adapter.Kind = strings.TrimSpace(cfg.Adapter.Kind)
	cfg.Adapter.ModuleDir = strings.TrimSpace(cfg.Adapter.ModuleDir)
	if cfg.Command == "" {
		return errors.New("command is required when cli.enabled=true")
	}
	switch cfg.Adapter.Kind {
	case "go_module":
		if cfg.Adapter.ModuleDir == "" {
			return errors.New("adapter.module_dir is required for cli.adapter.kind=go_module")
		}
	default:
		return fmt.Errorf("unsupported cli.adapter.kind %q", cfg.Adapter.Kind)
	}
	return nil
}

func ensureScenarioCLI(ctx context.Context, root, home string, item scenarioCLI) error {
	binaryPath, err := installedBinaryPath(home, item.binaryName)
	if err != nil {
		return err
	}
	if _, err := os.Stat(binaryPath); err == nil {
		current, currentErr := installedBinaryCurrent(home, item)
		if currentErr != nil {
			return currentErr
		}
		if current {
			return nil
		}
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	return installScenarioCLI(ctx, root, home, item)
}

func installedBinaryCurrent(home string, item scenarioCLI) (bool, error) {
	meta, ok, err := readInstallMetadata(home, item)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, nil
	}
	fingerprint, err := computeScenarioCLIFingerprint(item)
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(meta.Fingerprint) == fingerprint, nil
}

func installScenarioCLI(ctx context.Context, root, home string, item scenarioCLI) error {
	installDir, err := installDir(home)
	if err != nil {
		return err
	}
	switch item.config.Adapter.Kind {
	case "go_module":
		installerDir, err := cliInstallerDir(root, item.modulePath)
		if err != nil {
			return err
		}
		spec, err := scenarioFreshnessSpec(item)
		if err != nil {
			return err
		}
		args := cliutil.GoModuleInstallerArgs(item.modulePath, item.servicePath, item.binaryName, installDir, spec)
		cmd := exec.CommandContext(ctx, "go", args...)
		cmd.Dir = installerDir
		cmd.Env = envkit.Toolchain(envkit.WithOverlay(envkit.Env(os.Environ()), envkit.SameScenario, nil), envkit.ToolchainOptions{})
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.Stdin = os.Stdin
		if err := cmd.Run(); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported scenario CLI adapter kind %q", item.config.Adapter.Kind)
	}

	fingerprint, err := computeScenarioCLIFingerprint(item)
	if err != nil {
		return err
	}
	return writeInstallMetadata(home, item, installMetadata{
		BinaryName:  item.binaryName,
		Fingerprint: fingerprint,
	})
}

func cliInstallerDir(root, modulePath string) (string, error) {
	for _, base := range []string{root, filepath.Clean(modulePath)} {
		dir := filepath.Clean(base)
		for {
			candidate := filepath.Join(dir, "packages", "cli-core")
			if info, err := os.Stat(candidate); err == nil && info.IsDir() {
				return candidate, nil
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return "", fmt.Errorf("locate cli installer for module %s", modulePath)
}

func readInstallMetadata(home string, item scenarioCLI) (installMetadata, bool, error) {
	metaPath, err := installMetadataPath(home, item)
	if err != nil {
		return installMetadata{}, false, err
	}
	data, err := os.ReadFile(metaPath)
	if err != nil {
		if os.IsNotExist(err) {
			return installMetadata{}, false, nil
		}
		return installMetadata{}, false, err
	}
	var meta installMetadata
	if err := json.Unmarshal(data, &meta); err != nil {
		return installMetadata{}, false, fmt.Errorf("parse install metadata %s: %w", metaPath, err)
	}
	return meta, true, nil
}

func writeInstallMetadata(home string, item scenarioCLI, meta installMetadata) error {
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	path, err := installMetadataPath(home, item)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func requireFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("%s is a directory", path)
	}
	return nil
}
