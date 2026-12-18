package nodebundle

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/internal/buildinfo"
)

func TestAssetNamesAndLayoutsCoverEveryTarget(t *testing.T) {
	for _, target := range Targets() {
		if !Supported(target) {
			t.Fatalf("matrix target %+v is not supported", target)
		}
		ext := extension(target.OS)
		if got, want := CLIAssetName(target), "vrooli_"+target.OS+"_"+target.Arch+ext; got != want {
			t.Fatalf("CLI asset name = %q, want %q", got, want)
		}
		if got, want := BridgeCLIAssetName(target), "vrooli-bridge-cli_"+target.OS+"_"+target.Arch+ext; got != want {
			t.Fatalf("Bridge CLI asset name = %q, want %q", got, want)
		}
		if got, want := AgentAssetName(target), "vrooli-bridge-agent_"+target.OS+"_"+target.Arch+ext; got != want {
			t.Fatalf("agent asset name = %q, want %q", got, want)
		}
		cli, bridge, agent := Paths(target, false)
		if cli != "vrooli"+ext || bridge != "vrooli-bridge"+ext || agent != "vrooli-bridge-agent"+ext {
			t.Fatalf("local paths for %+v = %q %q %q", target, cli, bridge, agent)
		}
		watchdog, loop, loopManifest := SupportPaths(target, false)
		if watchdog != "vrooli-watchdog"+ext || loop != "vrooli-autoheal-loop"+ext || loopManifest != loop+".freshness.json" {
			t.Fatalf("support paths for %+v = %q %q %q", target, watchdog, loop, loopManifest)
		}
		if got := AutohealLoopManifestAssetName(target); got != AutohealLoopAssetName(target)+".freshness.json" {
			t.Fatalf("loop manifest asset = %q", got)
		}
	}
	if Supported(Target{OS: "plan9", Arch: "amd64"}) {
		t.Fatal("unsupported target was accepted")
	}
}

func TestBuildProducesSharedSidecarsAndExpectedModuleBuilds(t *testing.T) {
	root := t.TempDir()
	outDir := filepath.Join(t.TempDir(), "bundle")
	type call struct {
		dir  string
		name string
		args []string
		env  []string
	}
	var calls []call
	target := Target{OS: "darwin", Arch: "arm64"}
	options := BuildOptions{
		Root:                       root,
		OutDir:                     outDir,
		Target:                     Target{OS: "darwin", Arch: "arm64"},
		Version:                    "v1.2.3",
		AllowMissingDarwinKeychain: true,
		BuildDistribution: func(_ context.Context, opts buildinfo.DistributionBuildOptions) (buildinfo.DistributionArtifact, error) {
			if opts.Output != filepath.Join(outDir, "vrooli") || opts.Target != target {
				t.Fatalf("distribution options = %+v", opts)
			}
			if !opts.AllowMissingDarwinKeychain {
				t.Fatal("darwin prebuild must allow the bootstrap-only CLI")
			}
			if err := os.WriteFile(opts.Output, []byte("cli-binary"), 0o755); err != nil {
				return buildinfo.DistributionArtifact{}, err
			}
			if err := os.WriteFile(opts.Output+".fp", []byte("tree-fingerprint\n"), 0o644); err != nil {
				return buildinfo.DistributionArtifact{}, err
			}
			return buildinfo.DistributionArtifact{SidecarPath: opts.Output + ".fp"}, nil
		},
		WatchdogFingerprint: func(string) (string, error) { return strings.Repeat("a", 64), nil },
		RuntimeHomeFlag:     func(string) (string, error) { return "-X example.RuntimeHome=" + strings.Repeat("b", 64), nil },
		LoopFreshnessManifest: func(_, _ string) (cliutil.FreshnessManifest, error) {
			return cliutil.FreshnessManifest{Version: cliutil.FreshnessManifestVersion(), CheckType: "go_module", KeyInputs: map[string]string{"cgo_enabled": "0"}, Files: []cliutil.FileManifestEntry{}}, nil
		},
		RunCommand: func(_ context.Context, dir, name string, args, env []string) error {
			calls = append(calls, call{dir: dir, name: name, args: append([]string(nil), args...), env: append([]string(nil), env...)})
			output := ""
			for i, arg := range args {
				if arg == "-o" && i+1 < len(args) {
					output = args[i+1]
				}
			}
			if output == "" {
				t.Fatalf("module build did not receive -o: %v", args)
			}
			return os.WriteFile(output, []byte("module-binary"), 0o755)
		},
	}
	result, err := Build(context.Background(), options)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(calls) != 4 {
		t.Fatalf("go builds = %d, want bridge CLI, agent, watchdog, and autoheal loop", len(calls))
	}
	for _, recorded := range calls {
		joinedEnv := strings.Join(recorded.env, "\n")
		for _, want := range []string{"CGO_ENABLED=0", "GOOS=darwin", "GOARCH=arm64", "GOWORK=off"} {
			if !strings.Contains(joinedEnv, want) {
				t.Fatalf("module env missing %q: %v", want, recorded.env)
			}
		}
		if !strings.HasPrefix(recorded.dir, root) {
			t.Fatalf("module dir = %q", recorded.dir)
		}
	}
	if result.Fingerprint != "tree-fingerprint" || !result.VrooliBootstrapOnly {
		t.Fatalf("result = %+v", result)
	}
	for _, path := range []string{result.Watchdog, result.AutohealLoop, result.AutohealLoopManifest} {
		info, statErr := os.Stat(path)
		if statErr != nil || info.Size() == 0 {
			t.Fatalf("support artifact %s missing or empty: %v", path, statErr)
		}
	}
	for _, sidecar := range []string{result.BridgeSidecar, result.AgentSidecar} {
		raw, readErr := os.ReadFile(sidecar)
		if readErr != nil || strings.TrimSpace(string(raw)) != "tree-fingerprint" {
			t.Fatalf("sidecar %s = %q, %v", sidecar, raw, readErr)
		}
	}
}

func TestBuildSkipExistingAdoptsCompleteBundleWithoutBuilding(t *testing.T) {
	root := t.TempDir()
	outDir := filepath.Join(t.TempDir(), "release")
	target := Target{OS: "windows", Arch: "amd64"}
	cli, bridge, agent := Paths(target, true)
	watchdog, loop, loopManifest := SupportPaths(target, true)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{cli: "cli", cli + ".fp": "existing-tree\n", bridge: "bridge", agent: "agent", watchdog: "watchdog", loop: "loop", loopManifest: `{"version":1}`} {
		if err := os.WriteFile(filepath.Join(outDir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	result, err := Build(context.Background(), BuildOptions{
		Root: root, OutDir: outDir, Target: target, ReleaseLayout: true, SkipExisting: true,
		BuildDistribution: func(context.Context, buildinfo.DistributionBuildOptions) (buildinfo.DistributionArtifact, error) {
			t.Fatal("skip-existing rebuilt the CLI")
			return buildinfo.DistributionArtifact{}, nil
		},
		RunCommand: func(context.Context, string, string, []string, []string) error {
			t.Fatal("skip-existing rebuilt a module")
			return nil
		},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if result.Fingerprint != "existing-tree" || !strings.HasSuffix(result.Agent, ".exe") {
		t.Fatalf("result = %+v", result)
	}
}

func TestBuildRejectsUnsupportedTargetAndEmptyOutput(t *testing.T) {
	if _, err := Build(context.Background(), BuildOptions{Root: t.TempDir(), OutDir: t.TempDir(), Target: Target{OS: "plan9", Arch: "amd64"}}); err == nil || !strings.Contains(err.Error(), "unsupported bridge node target") {
		t.Fatalf("unsupported target error = %v", err)
	}
}

func TestBuildRealNodeBundleIncludesSatisfiableSupportArtifacts(t *testing.T) {
	if os.Getenv("VROOLI_NODE_BUNDLE_REAL_BUILD") != "1" {
		t.Skip("set VROOLI_NODE_BUNDLE_REAL_BUILD=1 to build and verify the current host bundle")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	target := Target{OS: runtime.GOOS, Arch: runtime.GOARCH}
	if raw := strings.TrimSpace(os.Getenv("VROOLI_NODE_BUNDLE_REAL_TARGET")); raw != "" {
		partOS, partArch, ok := strings.Cut(raw, "/")
		if !ok {
			t.Fatalf("VROOLI_NODE_BUNDLE_REAL_TARGET must be os/arch, got %q", raw)
		}
		target = Target{OS: partOS, Arch: partArch}
	}
	outDir := t.TempDir()
	result, err := Build(context.Background(), BuildOptions{
		Root: root, OutDir: outDir, Target: target, Version: "v0.0.0-test",
		AllowMissingDarwinKeychain: target.OS == "darwin",
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	for _, path := range []string{result.Watchdog, result.AutohealLoop, result.AutohealLoopManifest} {
		info, statErr := os.Stat(path)
		if statErr != nil || info.Size() == 0 {
			t.Fatalf("support artifact %s missing or empty: %v", path, statErr)
		}
	}
	expectedWatchdog := buildinfo.ManagedWatchdogVersion(mustWatchdogFingerprint(t, root))
	if target.OS == runtime.GOOS && target.Arch == runtime.GOARCH {
		cmd := exec.Command(result.Watchdog, "--version")
		versionOut, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("watchdog --version: %v: %s", err, versionOut)
		}
		if strings.TrimSpace(string(versionOut)) != expectedWatchdog {
			t.Fatalf("watchdog version = %q, want %q", strings.TrimSpace(string(versionOut)), expectedWatchdog)
		}
	}
	loopManifest, ok, err := cliutil.ReadFreshnessManifest(cliutil.FreshnessManifestPath(result.AutohealLoop))
	if err != nil || !ok {
		t.Fatalf("read loop freshness manifest: ok=%v err=%v", ok, err)
	}
	loopDir := filepath.Join(root, "scenarios", "vrooli-autoheal", "cli", "loop")
	spec := cliutil.FreshnessSpec{
		SourceRoot: loopDir, ContextRoot: root, Inputs: loopManifest.Inputs,
		SkipFiles:    []string{filepath.Base(result.AutohealLoop)},
		SkipSuffixes: []string{"_test.go", cliutil.FreshnessManifestSuffix},
	}
	verdict, err := cliutil.EvaluateFreshness(spec, loopManifest, loopManifest.KeyInputs)
	if err != nil || verdict.Stale {
		t.Fatalf("loop freshness against checkout = %+v, %v", verdict, err)
	}
}

func mustWatchdogFingerprint(t *testing.T, root string) string {
	t.Helper()
	fingerprint, err := buildinfo.ComputeSourceFingerprintForPaths(root, buildinfo.FingerprintTargetsForExecutable("vrooli-watchdog")...)
	if err != nil {
		t.Fatal(err)
	}
	return fingerprint
}
