package deployments

import (
	"context"
	"deployment-manager/internal/releasefiles"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"deployment-manager/build"
	"deployment-manager/bundles"
)

func resolveBuildPlatforms(inputs []string) []string {
	defaultPlatforms := []string{"linux-x64", "linux-arm64", "darwin-x64", "darwin-arm64", "win-x64"}
	if len(inputs) == 0 {
		return defaultPlatforms
	}

	allowed := make(map[string]bool)
	for _, p := range build.SupportedPlatforms {
		allowed[p.Name] = true
	}

	var result []string
	add := func(name string) {
		if !allowed[name] {
			return
		}
		for _, existing := range result {
			if existing == name {
				return
			}
		}
		result = append(result, name)
	}

	for _, raw := range inputs {
		switch strings.ToLower(raw) {
		case "win", "windows", "win-x64":
			add("win-x64")
		case "mac":
			add("darwin-x64")
			add("darwin-arm64")
		case "darwin-x64":
			add("darwin-x64")
		case "darwin-arm64":
			add("darwin-arm64")
		case "linux":
			add("linux-x64")
			add("linux-arm64")
		case "linux-x64":
			add("linux-x64")
		case "linux-arm64":
			add("linux-arm64")
		default:
			add(strings.ToLower(raw))
		}
	}

	if len(result) == 0 {
		return defaultPlatforms
	}
	return result
}

func resolveInstallerTargets(inputs []string) []string {
	if len(inputs) == 0 {
		return []string{"win", "mac", "linux"}
	}
	targetSet := map[string]bool{}
	add := func(name string) {
		targetSet[name] = true
	}
	for _, raw := range inputs {
		switch strings.ToLower(raw) {
		case "win", "windows", "win-x64":
			add("win")
		case "mac", "darwin", "darwin-arm64", "darwin-x64":
			add("mac")
		case "linux", "linux-x64", "linux-arm64":
			add("linux")
		}
	}
	if len(targetSet) == 0 {
		return []string{"win", "mac", "linux"}
	}
	var out []string
	for _, name := range []string{"win", "mac", "linux"} {
		if targetSet[name] {
			out = append(out, name)
		}
	}
	return out
}

func copyBuiltBinariesToBundle(manifest *bundles.Manifest, manifestDir, bundleDir string, platforms []string) ([]string, error) {
	if manifest == nil {
		return nil, fmt.Errorf("manifest is nil")
	}
	platformSet := make(map[string]bool)
	for _, p := range platforms {
		platformSet[p] = true
	}

	if err := os.MkdirAll(filepath.Join(bundleDir, "bin"), 0o700); err != nil {
		return nil, err
	}

	var missing []string
	for _, svc := range manifest.Services {
		for platform, bin := range svc.Binaries {
			if len(platformSet) > 0 && !platformSet[platform] {
				continue
			}

			src := bin.Path
			if !filepath.IsAbs(src) {
				src = filepath.Join(manifestDir, filepath.FromSlash(bin.Path))
			}

			if _, err := os.Stat(src); err != nil {
				missing = append(missing, fmt.Sprintf("%s:%s", svc.ID, platform))
				continue
			}

			if !filepath.IsLocal(platform) || platform == "." || platform != filepath.Base(platform) {
				return missing, fmt.Errorf("invalid platform directory")
			}
			destDir := filepath.Join(bundleDir, "bin", platform)
			if err := os.MkdirAll(destDir, 0o700); err != nil {
				return missing, err
			}

			dest := filepath.Join(destDir, filepath.Base(src))
			if err := copyFilePreserveMode(src, dest); err != nil {
				return missing, err
			}
		}
	}

	return missing, nil
}

func copyFilePreserveMode(src, dst string) error {
	return releasefiles.Copy(src, dst, false)
}

func (o *Orchestrator) buildInstallersWithPnpm(ctx context.Context, desktopPath string, platforms []string) (map[string]string, error) {
	if len(platforms) == 0 {
		platforms = []string{"win", "mac", "linux"}
	}

	packageManager := "pnpm"
	if _, err := exec.LookPath(packageManager); err != nil {
		o.log("warn", map[string]interface{}{
			"msg":   "pnpm not found, falling back to npm",
			"error": err.Error(),
		})
		packageManager = "npm"
	}

	if err := o.runCommandLogged(ctx, packageManager, []string{"install"}, desktopPath); err != nil {
		return nil, err
	}

	distDir := filepath.Join(desktopPath, "dist-electron")
	if err := os.MkdirAll(distDir, 0o700); err != nil {
		return nil, err
	}

	installers := make(map[string]string)
	var missing []string
	for _, platform := range platforms {
		cmd := []string{"run", fmt.Sprintf("dist:%s", platform)}
		if err := o.runCommandLogged(ctx, packageManager, cmd, desktopPath); err != nil {
			return installers, fmt.Errorf("%s build failed: %w", platform, err)
		}

		artifact, err := findInstallerArtifact(distDir, platform)
		if err != nil {
			o.log("error", map[string]interface{}{
				"msg":      "installer built but artifact not located",
				"platform": platform,
				"error":    err.Error(),
			})
			missing = append(missing, platform)
			continue
		}
		installers[platform] = artifact
	}
	if len(missing) > 0 {
		return installers, fmt.Errorf("installer artifacts missing for platform(s): %s", strings.Join(missing, ", "))
	}

	return installers, nil
}

type commandRunner interface {
	Run(context.Context, string, []string, string) ([]byte, error)
}

type processCommandRunner struct{}

func (processCommandRunner) Run(ctx context.Context, bin string, args []string, dir string) ([]byte, error) {
	if !slices.Equal(args, []string{"install"}) && !(len(args) == 2 && args[0] == "run" && slices.Contains([]string{"dist:win", "dist:mac", "dist:linux"}, args[1])) {
		return nil, fmt.Errorf("unsupported desktop build action")
	}
	var cmd *exec.Cmd
	switch bin {
	case "npm":
		cmd = exec.CommandContext(ctx, "npm")
	case "pnpm":
		cmd = exec.CommandContext(ctx, "pnpm")
	default:
		return nil, fmt.Errorf("unsupported desktop package manager")
	}
	cmd.Args = append(cmd.Args, args...)
	cmd.Dir = dir
	return cmd.CombinedOutput()
}

func (o *Orchestrator) runCommandLogged(ctx context.Context, bin string, args []string, dir string) error {
	runner := o.commandRunner
	if runner == nil {
		runner = processCommandRunner{}
	}
	return runCommandLoggedWith(runner, ctx, bin, args, dir, o.log)
}

func runCommandLogged(ctx context.Context, bin string, args []string, dir string, log func(string, map[string]interface{})) error {
	return runCommandLoggedWith(processCommandRunner{}, ctx, bin, args, dir, log)
}

func runCommandLoggedWith(runner commandRunner, ctx context.Context, bin string, args []string, dir string, log func(string, map[string]interface{})) error {
	output, err := runner.Run(ctx, bin, args, dir)
	log("info", map[string]interface{}{
		"msg":  "command completed",
		"cmd":  fmt.Sprintf("%s %s", bin, strings.Join(args, " ")),
		"dir":  dir,
		"ok":   err == nil,
		"logs": string(output),
	})
	if err != nil {
		return fmt.Errorf("%s %s failed: %v", bin, strings.Join(args, " "), err)
	}
	return nil
}

func findInstallerArtifact(distDir, platform string) (string, error) {
	var patterns []string
	switch platform {
	case "win":
		patterns = []string{"*.exe", "*.msi"}
	case "mac":
		patterns = []string{"*.dmg", "*.pkg", "*.zip"}
	case "linux":
		patterns = []string{"*.AppImage", "*.deb", "*.tar.gz"}
	default:
		return "", fmt.Errorf("unknown platform %s", platform)
	}

	var candidates []string
	for _, pattern := range patterns {
		matches, err := filepath.Glob(filepath.Join(distDir, pattern))
		if err == nil {
			candidates = append(candidates, matches...)
		}
	}

	if len(candidates) == 0 {
		return "", fmt.Errorf("no installer artifacts matched for %s", platform)
	}

	sort.Slice(candidates, func(i, j int) bool {
		infoI, _ := os.Stat(candidates[i])
		infoJ, _ := os.Stat(candidates[j])
		if infoI == nil || infoJ == nil {
			return candidates[i] < candidates[j]
		}
		return infoI.ModTime().After(infoJ.ModTime())
	})

	return candidates[0], nil
}
