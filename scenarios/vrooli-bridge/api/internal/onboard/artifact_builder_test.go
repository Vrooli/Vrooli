package onboard

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func writeFakeLocalNodeBundle(outDir, extension, fingerprint string) error {
	if extension == ".exe" {
		if err := os.WriteFile(filepath.Join(outDir, "device-control-companion.exe"), []byte("fixture"), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(outDir, "device-control-companion.exe.fp"), []byte(fingerprint), 0600); err != nil {
			return err
		}
	}
	for _, binary := range []string{
		"vrooli" + extension, "vrooli-bridge" + extension, "vrooli-bridge-agent" + extension,
		"vrooli-watchdog" + extension, "vrooli-autoheal-loop" + extension,
	} {
		if err := os.WriteFile(filepath.Join(outDir, binary), []byte("binary"), 0o755); err != nil {
			return err
		}
	}
	for _, sidecar := range []string{"vrooli" + extension + ".fp", "vrooli-bridge" + extension + ".fp", "vrooli-bridge-agent" + extension + ".fp"} {
		if err := os.WriteFile(filepath.Join(outDir, sidecar), []byte(fingerprint+"\n"), 0o644); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(outDir, "vrooli-autoheal-loop"+extension+".freshness.json"), []byte(`{"version":1}`+"\n"), 0o644)
}

func TestArtifactBuilderRejectsMissingControlPlaneGo(t *testing.T) {
	b := &controlPlaneArtifactBuilder{
		lookPath: func(string) (string, error) { return "", os.ErrNotExist },
		run:      runArtifactCommand,
	}
	_, err := b.Build(context.Background(), ArtifactBuildParams{
		RepoDir: t.TempDir(), Target: NodePlatform{OS: "linux", Arch: "amd64"},
	})
	require.ErrorContains(t, err, "control plane cannot cross-build")
	require.ErrorContains(t, err, "Go is not installed")
}

func TestArtifactBuilderRejectsUnsupportedNodeTarget(t *testing.T) {
	b := &controlPlaneArtifactBuilder{lookPath: func(string) (string, error) { return "/usr/bin/go", nil }}
	_, err := b.Build(context.Background(), ArtifactBuildParams{
		RepoDir: t.TempDir(), Target: NodePlatform{OS: "plan9", Arch: "amd64"},
	})
	require.ErrorContains(t, err, "unsupported bridge node target")
}

func TestArtifactBuilderBuildsExactlyOneTargetWithSharedSidecars(t *testing.T) {
	root := t.TempDir()
	var callsMu sync.Mutex
	var calls [][]string
	b := &controlPlaneArtifactBuilder{
		lookPath: func(string) (string, error) { return "/usr/bin/go", nil },
		run: func(_ context.Context, dir string, args []string, name string, env []string) error {
			if dir != root || name != "go" || env != nil {
				return fmt.Errorf("unexpected build invocation: dir=%s name=%s env=%v", dir, name, env)
			}
			callsMu.Lock()
			calls = append(calls, append([]string(nil), args...))
			callsMu.Unlock()
			outDir := ""
			for i, arg := range args {
				if arg == "--out-dir" && i+1 < len(args) {
					outDir = args[i+1]
				}
			}
			if outDir == "" {
				return fmt.Errorf("node bundle build did not receive --out-dir")
			}
			return writeFakeLocalNodeBundle(outDir, "", "same-live-tree")
		},
	}

	got, err := b.Build(context.Background(), ArtifactBuildParams{
		RepoDir: root, Target: NodePlatform{OS: "darwin", Arch: "arm64"},
	})
	require.NoError(t, err)
	defer os.RemoveAll(got.Directory)
	callsMu.Lock()
	defer callsMu.Unlock()
	require.Len(t, calls, 1)
	joined := strings.Join(calls[0], " ")
	require.Contains(t, joined, "run ./cmd/vrooli-dist --node-bundle")
	require.Contains(t, joined, "--root "+root)
	require.Contains(t, joined, "--goos darwin --goarch arm64")
	require.Contains(t, joined, "--out-dir "+got.Directory)
	require.Contains(t, joined, "--allow-missing-darwin-keychain")
	for _, sidecar := range []string{got.VrooliSidecar, got.BridgeSidecar, got.AgentSidecar} {
		contents, readErr := os.ReadFile(sidecar)
		require.NoError(t, readErr)
		require.Equal(t, "same-live-tree", strings.TrimSpace(string(contents)))
	}
	require.Equal(t, "same-live-tree", got.Fingerprint)
	require.True(t, got.VrooliBootstrapOnly, "Darwin artifacts built on the control plane must be bootstrap-only")
}

// A copy of the checkout has no history. The programs still say which commit
// they come from, and Go doesn't look for a repository around the copy.
func TestArtifactBuilderNamesTheCommitOfACopy(t *testing.T) {
	var got []string
	b := &controlPlaneArtifactBuilder{
		lookPath: func(string) (string, error) { return "/usr/bin/go", nil },
		run: func(_ context.Context, _ string, _ []string, _ string, env []string) error {
			got = env
			return errors.New("far enough")
		},
	}
	t.Setenv("GOFLAGS", "-p=4")
	_, err := b.Build(t.Context(), ArtifactBuildParams{
		RepoDir: t.TempDir(), GitDir: "/checkout/.git", Target: NodePlatform{OS: "linux", Arch: "amd64"},
	})
	require.ErrorContains(t, err, "far enough")
	require.Contains(t, got, "GIT_DIR=/checkout/.git")
	require.Contains(t, got, "GOFLAGS=-p=4 -buildvcs=false")
}

func TestArtifactBuilderAcceptsWindowsTargetAndUsesExecutableSuffix(t *testing.T) {
	root := t.TempDir()
	var callsMu sync.Mutex
	var calls [][]string
	b := &controlPlaneArtifactBuilder{
		lookPath: func(string) (string, error) { return "/usr/bin/go", nil },
		run: func(_ context.Context, _ string, args []string, _ string, _ []string) error {
			callsMu.Lock()
			calls = append(calls, append([]string(nil), args...))
			callsMu.Unlock()
			outDir := ""
			for i, arg := range args {
				if arg == "--out-dir" && i+1 < len(args) {
					outDir = args[i+1]
				}
			}
			if outDir == "" {
				return fmt.Errorf("test build did not receive an output directory")
			}
			return writeFakeLocalNodeBundle(outDir, ".exe", "windows-tree")
		},
	}

	got, err := b.Build(context.Background(), ArtifactBuildParams{
		RepoDir: root, Target: NodePlatform{OS: "windows", Arch: "amd64"},
	})
	require.NoError(t, err)
	defer os.RemoveAll(got.Directory)
	require.Equal(t, "windows", got.Target.OS)
	require.Equal(t, "amd64", got.Target.Arch)
	require.False(t, got.VrooliBootstrapOnly)
	require.Equal(t, "windows-tree", got.Fingerprint)
	require.Contains(t, got.files(), filepath.Join(got.Directory, "device-control-companion.exe"))
	require.Contains(t, got.files(), filepath.Join(got.Directory, "device-control-companion.exe.fp"))
	require.True(t, strings.HasSuffix(got.Vrooli, "vrooli.exe"))
	require.True(t, strings.HasSuffix(got.BridgeCLI, "vrooli-bridge.exe"))
	require.True(t, strings.HasSuffix(got.Agent, "vrooli-bridge-agent.exe"))
	require.True(t, strings.HasSuffix(got.Watchdog, "vrooli-watchdog.exe"))
	require.True(t, strings.HasSuffix(got.AutohealLoop, "vrooli-autoheal-loop.exe"))
	require.True(t, strings.HasSuffix(got.AutohealLoopManifest, "vrooli-autoheal-loop.exe.freshness.json"))

	callsMu.Lock()
	defer callsMu.Unlock()
	require.Len(t, calls, 1)
	require.Contains(t, strings.Join(calls[0], " "), "--node-bundle")
	require.Contains(t, strings.Join(calls[0], " "), "--goos windows --goarch amd64")
}
func TestArtifactBuilderCachesBySnapshotAndBuildsOnce(t *testing.T) {
	root := t.TempDir()
	cacheRoot := t.TempDir()
	var callsMu sync.Mutex
	var calls int
	b := &controlPlaneArtifactBuilder{
		cacheRoot: cacheRoot,
		lookPath:  func(string) (string, error) { return "/usr/bin/go", nil },
		run: func(_ context.Context, _ string, args []string, _ string, _ []string) error {
			callsMu.Lock()
			calls++
			callsMu.Unlock()
			outDir := ""
			for i, arg := range args {
				if arg == "--out-dir" && i+1 < len(args) {
					outDir = args[i+1]
				}
			}
			if outDir == "" {
				return fmt.Errorf("test build did not receive an output directory")
			}
			return writeFakeLocalNodeBundle(outDir, "", "snapshot-1")
		},
	}
	first, err := b.Build(context.Background(), ArtifactBuildParams{RepoDir: root, Target: NodePlatform{OS: "linux", Arch: "amd64"}, CacheKey: "snapshot-1"})
	require.NoError(t, err)
	defer os.RemoveAll(first.Directory)
	second, err := b.Build(context.Background(), ArtifactBuildParams{RepoDir: root, Target: NodePlatform{OS: "linux", Arch: "amd64"}, CacheKey: "snapshot-1"})
	require.NoError(t, err)
	defer os.RemoveAll(second.Directory)
	callsMu.Lock()
	gotCalls := calls
	callsMu.Unlock()
	require.Equal(t, 1, gotCalls, "the second request should use the immutable snapshot cache")
	require.Equal(t, "snapshot-1", second.Fingerprint)
}
func TestArtifactBuilderRealTarget(t *testing.T) {
	if os.Getenv("BRIDGE_REAL_CROSS_BUILD") != "1" {
		t.Skip("set BRIDGE_REAL_CROSS_BUILD=1 for the control-plane cross-build gate")
	}
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "..", ".."))
	require.NoError(t, err)
	got, err := NewArtifactBuilder().Build(context.Background(), ArtifactBuildParams{
		RepoDir: root, Target: NodePlatform{OS: "linux", Arch: "amd64"},
	})
	require.NoError(t, err)
	defer os.RemoveAll(got.Directory)
	for _, path := range []string{
		got.Vrooli, got.VrooliSidecar, got.BridgeCLI,
		got.BridgeSidecar, got.Agent, got.AgentSidecar,
	} {
		info, statErr := os.Stat(path)
		require.NoError(t, statErr, path)
		require.Positive(t, info.Size(), path)
	}
	// Run with a PATH that contains no Go. If the transferred sidecar does not
	// match this exact root, freshness handling attempts a rebuild and this fails.
	cmd := exec.Command(got.Vrooli, "version")
	cmd.Env = []string{
		"HOME=" + t.TempDir(),
		"PATH=" + t.TempDir(),
		"VROOLI_SOURCE_ROOT=" + root,
	}
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	require.Contains(t, string(out), "Vrooli CLI")
}
