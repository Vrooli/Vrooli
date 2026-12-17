package onboard

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	nodebundle "github.com/vrooli/vrooli/packages/node-bundle"
)

// controlPlaneArtifactBuilder builds one node bundle from one repository root.
// It delegates the entire build to cmd/vrooli-dist's shared node-bundle mode,
// the same contract used by release packaging, so Bridge never duplicates
// module paths, sidecar rules, or asset naming.
type controlPlaneArtifactBuilder struct {
	lookPath  func(string) (string, error)
	run       func(context.Context, string, []string, string, []string) error
	cacheRoot string
	mu        sync.Mutex
}

// NewArtifactBuilder constructs the production control-plane cross-builder.
// The optional stateDir argument is the Bridge-owned state directory. Keeping
// the argument optional preserves the small constructor used by isolated
// tests, while production keeps cached executables beside the other Bridge
// state instead of in an operator-wide cache shared by unrelated services.
func NewArtifactBuilder(stateDirs ...string) ArtifactBuilder {
	root := ""
	if len(stateDirs) > 0 {
		root = strings.TrimSpace(stateDirs[0])
	}
	if root == "" {
		var err error
		root, err = os.UserCacheDir()
		if err != nil || strings.TrimSpace(root) == "" {
			root = os.TempDir()
		}
	}
	return &controlPlaneArtifactBuilder{
		lookPath:  exec.LookPath,
		run:       runArtifactCommand,
		cacheRoot: filepath.Join(root, "artifacts"),
	}
}

var _ ArtifactBuilder = (*controlPlaneArtifactBuilder)(nil)

func (b *controlPlaneArtifactBuilder) Build(ctx context.Context, p ArtifactBuildParams) (PrebuiltArtifacts, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	root := strings.TrimSpace(p.RepoDir)
	if root == "" {
		return PrebuiltArtifacts{}, fmt.Errorf("artifact build repository root is required")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return PrebuiltArtifacts{}, fmt.Errorf("resolve artifact build root: %w", err)
	}
	if !supportedBridgeTarget(p.Target) {
		return PrebuiltArtifacts{}, fmt.Errorf("unsupported bridge node target %s/%s", p.Target.OS, p.Target.Arch)
	}
	if _, err := b.lookPath("go"); err != nil {
		return PrebuiltArtifacts{}, fmt.Errorf("control plane cannot cross-build node artifacts: Go is not installed or not on PATH")
	}
	if strings.TrimSpace(p.CacheKey) != "" && b.cacheRoot != "" {
		if cached, ok := b.loadCache(p.CacheKey, p.Target); ok {
			return cached, nil
		}
	}

	dir, err := os.MkdirTemp("", "vrooli-bridge-node-artifacts-*")
	if err != nil {
		return PrebuiltArtifacts{}, fmt.Errorf("create artifact staging directory: %w", err)
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(dir)
		}
	}()

	args := []string{
		"run", "./cmd/vrooli-dist", "--node-bundle",
		"--root", root, "--goos", p.Target.OS, "--goarch", p.Target.Arch, "--out-dir", dir,
	}
	if p.Target.OS == "darwin" {
		// A Linux control plane cannot link the macOS Security framework. The
		// resulting Darwin binary is explicitly bootstrap-only: the remote
		// bootstrap applies host requirements, then rebuilds the final Vrooli
		// CLI natively with CGO and the macOS SDK before installing the agent.
		args = append(args, "--allow-missing-darwin-keychain")
	}
	if err := b.run(ctx, root, args, "go", nil); err != nil {
		return PrebuiltArtifacts{}, fmt.Errorf("cross-build node artifacts: %w", err)
	}

	vrooliName, bridgeName, agentName, watchdogName, loopName, loopManifestName := localArtifactNames(p.Target)
	vrooliPath := filepath.Join(dir, vrooliName)
	bridgePath := filepath.Join(dir, bridgeName)
	agentPath := filepath.Join(dir, agentName)
	watchdogPath := filepath.Join(dir, watchdogName)
	loopPath := filepath.Join(dir, loopName)
	loopManifestPath := filepath.Join(dir, loopManifestName)
	vrooliSidecar := vrooliPath + nodebundle.SidecarSuffix
	bridgeSidecar := bridgePath + nodebundle.SidecarSuffix
	agentSidecar := agentPath + nodebundle.SidecarSuffix
	for _, name := range localBundleFileNames(p.Target) {
		path := filepath.Join(dir, name)
		info, statErr := os.Stat(path)
		if statErr != nil || info.IsDir() || info.Size() == 0 {
			return PrebuiltArtifacts{}, fmt.Errorf("node bundle artifact %s is missing or empty", name)
		}
	}
	fingerprintBytes, err := os.ReadFile(vrooliSidecar)
	if err != nil {
		return PrebuiltArtifacts{}, fmt.Errorf("read shared Vrooli freshness sidecar: %w", err)
	}
	fingerprint := strings.TrimSpace(string(fingerprintBytes))
	if fingerprint == "" {
		return PrebuiltArtifacts{}, fmt.Errorf("shared Vrooli freshness sidecar is empty")
	}

	keep = true
	result := PrebuiltArtifacts{
		Directory: dir, Vrooli: vrooliPath, VrooliSidecar: vrooliSidecar,
		BridgeCLI: bridgePath, BridgeSidecar: bridgeSidecar,
		Agent: agentPath, AgentSidecar: agentSidecar,
		Watchdog: watchdogPath, AutohealLoop: loopPath, AutohealLoopManifest: loopManifestPath,
		Fingerprint: fingerprint, Target: p.Target,
		VrooliBootstrapOnly: p.Target.OS == "darwin",
	}
	if strings.TrimSpace(p.CacheKey) != "" && b.cacheRoot != "" {
		b.saveCache(p.CacheKey, p.Target, result)
	}
	return result, nil
}
func (b *controlPlaneArtifactBuilder) cacheDir(key string, target NodePlatform) string {
	clean := strings.NewReplacer("/", "_", "\\", "_", " ", "_").Replace(strings.TrimSpace(key))
	return filepath.Join(b.cacheRoot, clean+"-"+target.OS+"-"+target.Arch)
}

func (b *controlPlaneArtifactBuilder) loadCache(key string, target NodePlatform) (PrebuiltArtifacts, bool) {
	dir := b.cacheDir(key, target)
	names := localBundleFileNames(target)
	for _, name := range names {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			return PrebuiltArtifacts{}, false
		}
	}
	tmp, err := os.MkdirTemp("", "vrooli-bridge-cached-artifacts-*")
	if err != nil {
		return PrebuiltArtifacts{}, false
	}
	for _, name := range names {
		if err := copyArtifact(filepath.Join(dir, name), filepath.Join(tmp, name)); err != nil {
			_ = os.RemoveAll(tmp)
			return PrebuiltArtifacts{}, false
		}
	}
	vrooliName, bridgeName, agentName, watchdogName, loopName, loopManifestName := localArtifactNames(target)
	vrooliPath := filepath.Join(tmp, vrooliName)
	bridgePath := filepath.Join(tmp, bridgeName)
	agentPath := filepath.Join(tmp, agentName)
	watchdogPath := filepath.Join(tmp, watchdogName)
	loopPath := filepath.Join(tmp, loopName)
	loopManifestPath := filepath.Join(tmp, loopManifestName)
	fingerprint, err := os.ReadFile(vrooliPath + nodebundle.SidecarSuffix)
	if err != nil || strings.TrimSpace(string(fingerprint)) == "" {
		_ = os.RemoveAll(tmp)
		return PrebuiltArtifacts{}, false
	}
	return PrebuiltArtifacts{
		Directory: tmp, Vrooli: vrooliPath, VrooliSidecar: vrooliPath + nodebundle.SidecarSuffix,
		BridgeCLI: bridgePath, BridgeSidecar: bridgePath + nodebundle.SidecarSuffix, Agent: agentPath, AgentSidecar: agentPath + nodebundle.SidecarSuffix,
		Watchdog: watchdogPath, AutohealLoop: loopPath, AutohealLoopManifest: loopManifestPath,
		Fingerprint: strings.TrimSpace(string(fingerprint)), Target: target, VrooliBootstrapOnly: target.OS == "darwin",
	}, true
}

func (b *controlPlaneArtifactBuilder) saveCache(key string, target NodePlatform, artifacts PrebuiltArtifacts) {
	if err := os.MkdirAll(b.cacheRoot, 0o700); err != nil {
		return
	}
	stage, err := os.MkdirTemp(b.cacheRoot, ".artifacts-")
	if err != nil {
		return
	}
	defer os.RemoveAll(stage)
	for _, path := range artifacts.files() {
		if err := copyArtifact(path, filepath.Join(stage, filepath.Base(path))); err != nil {
			return
		}
	}
	dest := b.cacheDir(key, target)
	if err := os.RemoveAll(dest); err != nil {
		return
	}
	_ = os.Rename(stage, dest)
}

func copyArtifact(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func nodeBundleTarget(target NodePlatform) nodebundle.Target {
	return nodebundle.Target{OS: target.OS, Arch: target.Arch}
}

func supportedBridgeTarget(target NodePlatform) bool {
	return nodebundle.Supported(nodeBundleTarget(target))
}

func localArtifactNames(target NodePlatform) (string, string, string, string, string, string) {
	cli, bridge, agent := nodebundle.Paths(nodeBundleTarget(target), false)
	watchdog, loop, loopManifest := nodebundle.SupportPaths(nodeBundleTarget(target), false)
	return cli, bridge, agent, watchdog, loop, loopManifest
}

func localBundleFileNames(target NodePlatform) []string {
	cli, bridge, agent, watchdog, loop, loopManifest := localArtifactNames(target)
	suffix := nodebundle.SidecarSuffix
	return []string{cli, cli + suffix, bridge, bridge + suffix, agent, agent + suffix, watchdog, loop, loopManifest}
}

func runArtifactCommand(ctx context.Context, dir string, args []string, name string, env []string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = env
	}
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(output.String())
		if detail != "" {
			return fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), detail)
		}
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}
