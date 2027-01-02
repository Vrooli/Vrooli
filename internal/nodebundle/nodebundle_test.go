package nodebundle

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/internal/buildinfo"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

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
	var callsMu sync.Mutex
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
			callsMu.Lock()
			calls = append(calls, call{dir: dir, name: name, args: append([]string(nil), args...), env: append([]string(nil), env...)})
			callsMu.Unlock()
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

func TestBuildReportsTheFailureThatCanceledTheOtherCompilers(t *testing.T) {
	root := t.TempDir()
	reason := errors.New("agent compiler failed")
	_, err := Build(t.Context(), BuildOptions{
		Root: root, OutDir: t.TempDir(), Target: Target{OS: "linux", Arch: "amd64"},
		BuildDistribution: func(ctx context.Context, _ buildinfo.DistributionBuildOptions) (buildinfo.DistributionArtifact, error) {
			<-ctx.Done()
			return buildinfo.DistributionArtifact{}, ctx.Err()
		},
		WatchdogFingerprint: func(string) (string, error) { return strings.Repeat("a", 64), nil },
		RuntimeHomeFlag:     func(string) (string, error) { return "runtime-home", nil },
		RunCommand: func(ctx context.Context, dir, name string, args, env []string) error {
			if dir == filepath.Join(root, "scenarios", "vrooli-bridge", "agent") {
				return reason
			}
			<-ctx.Done()
			return ctx.Err()
		},
	})
	if !errors.Is(err, reason) || !strings.Contains(err.Error(), "node agent") {
		t.Fatalf("expected the agent compiler diagnostic, got %v", err)
	}
}

func TestBuildSkipExistingAdoptsCompleteBundleWithoutBuilding(t *testing.T) {
	root := t.TempDir()
	outDir := filepath.Join(t.TempDir(), "release")
	target := Target{OS: "windows", Arch: "amd64"}
	cli, bridge, agent := publicbundle.Paths(target, true)
	watchdog, loop, loopManifest := publicbundle.SupportPaths(target, true)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	companion := publicbundle.CompanionAssetName(target)
	for name, body := range map[string]string{cli: "cli", cli + ".fp": "existing-tree\n", bridge: "bridge", agent: "agent", companion: "companion", companion + ".fp": "existing-tree\n", watchdog: "watchdog", loop: "loop", loopManifest: `{"version":1}`} {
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

func TestVerifyReleaseLayoutRejectsIncompleteDirectory(t *testing.T) {
	err := VerifyReleaseLayout(t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "missing required release artifact") {
		t.Fatalf("VerifyReleaseLayout error = %v", err)
	}
}

func TestBuildReleaseLayoutIncludesWindowsCompanionOnlyForManagedTarget(t *testing.T) {
	for _, target := range []Target{{OS: "windows", Arch: "amd64"}, {OS: "windows", Arch: "arm64"}} {
		t.Run(target.OS+"/"+target.Arch, func(t *testing.T) {
			root, outDir := t.TempDir(), filepath.Join(t.TempDir(), "release")
			var built []string
			_, err := Build(context.Background(), BuildOptions{
				Root: root, OutDir: outDir, Target: target, ReleaseLayout: true,
				BuildDistribution: func(_ context.Context, opts buildinfo.DistributionBuildOptions) (buildinfo.DistributionArtifact, error) {
					if err := os.WriteFile(opts.Output, []byte("cli"), 0o755); err != nil {
						return buildinfo.DistributionArtifact{}, err
					}
					if err := os.WriteFile(opts.Output+".fp", []byte("tree-fingerprint\n"), 0o644); err != nil {
						return buildinfo.DistributionArtifact{}, err
					}
					return buildinfo.DistributionArtifact{SidecarPath: opts.Output + ".fp"}, nil
				},
				WatchdogFingerprint: func(string) (string, error) { return strings.Repeat("a", 64), nil },
				RuntimeHomeFlag:     func(string) (string, error) { return "runtime-home", nil },
				LoopFreshnessManifest: func(_, _ string) (cliutil.FreshnessManifest, error) {
					return cliutil.FreshnessManifest{Version: cliutil.FreshnessManifestVersion(), CheckType: "go_module", KeyInputs: map[string]string{"cgo_enabled": "0"}, Files: []cliutil.FileManifestEntry{}}, nil
				},
				RunCommand: func(_ context.Context, dir, name string, args, env []string) error {
					for i, arg := range args {
						if arg == "-o" && i+1 < len(args) {
							built = append(built, filepath.Base(args[i+1]))
							return os.WriteFile(args[i+1], []byte("module"), 0o755)
						}
					}
					t.Fatalf("module build did not receive -o: %v", args)
					return nil
				},
			})
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			companion := publicbundle.CompanionAssetName(target)
			_, statErr := os.Stat(filepath.Join(outDir, companion))
			if publicbundle.RuntimeTarget(target) {
				if statErr != nil || !slices.Contains(built, companion) {
					t.Fatalf("managed release layout missing companion %s: built=%v err=%v", companion, built, statErr)
				}
				raw, readErr := os.ReadFile(filepath.Join(outDir, companion+".fp"))
				if readErr != nil || strings.TrimSpace(string(raw)) != "tree-fingerprint" {
					t.Fatalf("companion sidecar = %q, %v", raw, readErr)
				}
			} else if !errors.Is(statErr, os.ErrNotExist) || slices.Contains(built, companion) {
				t.Fatalf("non-managed release layout built companion: built=%v err=%v", built, statErr)
			}
		})
	}
}
