package components

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/platform-go/substrate"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/hosttools"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func zipFixture(t *testing.T, files map[string]string) ([]byte, string) {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, content := range files {
		entry, err := writer.Create(name)
		require.NoError(t, err)
		_, err = entry.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	payload := buffer.Bytes()
	digest := sha256.Sum256(payload)
	return payload, hex.EncodeToString(digest[:])
}

func fixtureComponent(url, digest string, size int) strategy.Component {
	return strategy.Component{
		Name: "fixturetool", Title: "Fixture tool", Kind: strategy.ComponentKindHostTool,
		Reason: "test", License: "MIT fixture",
		Artifacts: []strategy.ComponentArtifact{{
			OS: "linux", Arch: "amd64", URL: url, SHA256: digest, SizeBytes: int64(size),
			Archive: "zip", Files: []string{"fixturetool", "fixturetool.helper.dll"},
			License: "MIT fixture", Source: "fixture",
		}},
		HealthCheck: strategy.ComponentHealthCheck{Command: []string{"version"}},
	}
}

func TestManagerInstallPublishesVerifiedComponentAndResolverFindsIt(t *testing.T) {
	payload, digest := zipFixture(t, map[string]string{
		"bundle/bin/fixturetool":            "fixture binary",
		"bundle/bin/fixturetool.helper.dll": "fixture sidecar",
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	component := fixtureComponent(server.URL+"/fixture.zip", digest, len(payload))
	root := t.TempDir()
	manager := &Manager{Root: root, HostOS: substrate.Linux, Arch: "amd64"}

	result, err := manager.Install(t.Context(), component, strategy.ActionInstallAndroidSDK)
	require.NoError(t, err)
	require.Equal(t, "installed", result.Status)
	require.NotNil(t, result.Staged)
	destination := filepath.Join(root, "fixturetool")
	require.FileExists(t, filepath.Join(destination, "fixturetool"))
	require.FileExists(t, filepath.Join(destination, "fixturetool.helper.dll"))
	manifest, ok := hosttools.ReadStaged(destination)
	require.True(t, ok)
	require.True(t, manifest.Release)
	require.Equal(t, "linux", manifest.Platform.OS)
	require.Equal(t, "amd64", manifest.Platform.Arch)
	require.Equal(t, digest, manifest.Tools["fixturetool"].ArchiveSHA256)
	require.Equal(t, result.Staged.Files, manifest.Tools["fixturetool"].Files)
	info, err := os.Stat(filepath.Join(destination, "fixturetool"))
	require.NoError(t, err)
	require.NotZero(t, info.Mode()&0o111)

	t.Setenv(hosttools.EnvComponentDir, root)
	hosttools.Invalidate()
	t.Cleanup(hosttools.Invalidate)
	resolved := hosttools.Resolve("fixturetool")
	require.True(t, resolved.Available)
	require.Equal(t, filepath.Join(destination, "fixturetool"), resolved.Path)
	require.Equal(t, hosttools.SourceBundled, resolved.Source)
}

func TestManagerRefusesUnpinnedArtifactWithoutNetwork(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests++
	}))
	defer server.Close()
	component := fixtureComponent(server.URL+"/fixture.zip", "", 0)
	manager := &Manager{Root: t.TempDir(), HostOS: substrate.Linux, Arch: "amd64"}
	result, err := manager.Install(t.Context(), component, strategy.ActionRepairADB)
	require.NoError(t, err)
	require.Equal(t, "guided", result.Status)
	require.Contains(t, result.Reason, "SHA-256")
	require.Zero(t, requests)
}

func TestManagerRejectsDigestMismatchAndPreservesPreviousInstall(t *testing.T) {
	goodPayload, goodDigest := zipFixture(t, map[string]string{
		"fixturetool":            "good binary",
		"fixturetool.helper.dll": "good sidecar",
	})
	var current []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(current)
	}))
	defer server.Close()
	root := t.TempDir()
	manager := &Manager{Root: root, HostOS: substrate.Linux, Arch: "amd64"}
	current = goodPayload
	component := fixtureComponent(server.URL+"/fixture.zip", goodDigest, len(goodPayload))
	_, err := manager.Install(t.Context(), component, strategy.ActionInstallAndroidSDK)
	require.NoError(t, err)
	original, err := os.ReadFile(filepath.Join(root, "fixturetool", "fixturetool"))
	require.NoError(t, err)

	badPayload := []byte("corrupted")
	current = badPayload
	bad := fixtureComponent(server.URL+"/fixture.zip", goodDigest, len(badPayload))
	_, err = manager.Install(t.Context(), bad, strategy.ActionRepairADB)
	require.ErrorContains(t, err, "does not match declared")
	remaining, err := os.ReadFile(filepath.Join(root, "fixturetool", "fixturetool"))
	require.NoError(t, err)
	require.Equal(t, original, remaining)
}

func TestManagerRejectsMissingDeclaredFileAndTraversal(t *testing.T) {
	payload, digest := zipFixture(t, map[string]string{"fixturetool": "binary"})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	component := fixtureComponent(server.URL+"/fixture.zip", digest, len(payload))
	manager := &Manager{Root: t.TempDir(), HostOS: substrate.Linux, Arch: "amd64"}
	_, err := manager.Install(t.Context(), component, strategy.ActionInstallAndroidSDK)
	require.ErrorContains(t, err, "missing declared file fixturetool.helper.dll")

	badPayload, badDigest := zipFixture(t, map[string]string{
		"../fixturetool": "escaping binary",
	})
	payload = badPayload
	component = fixtureComponent(server.URL+"/fixture.zip", badDigest, len(badPayload))
	_, err = manager.Install(t.Context(), component, strategy.ActionInstallAndroidSDK)
	require.ErrorContains(t, err, "unsafe path")
}

// TestLivePinnedCatalogArtifactInstalls exercises the real reviewed artifact
// when an operator opts in. The regular suite uses local zip fixtures so it
// stays offline and deterministic.
func TestLivePinnedCatalogArtifactInstalls(t *testing.T) {
	if os.Getenv("DEVICE_CONTROL_LIVE_COMPONENT_INSTALL") != "1" {
		t.Skip("set DEVICE_CONTROL_LIVE_COMPONENT_INSTALL=1 to exercise the real pinned artifact")
	}
	component, ok := strategy.ComponentByName(strategy.ComponentADB)
	require.True(t, ok)
	hostOS := substrate.HostOSFromGOOS(runtime.GOOS)
	support := ManagedInstallSupport(component, string(hostOS), runtime.GOARCH)
	if !support.Installable {
		t.Skipf("no managed artifact for %s-%s: %s", hostOS, runtime.GOARCH, support.Reason)
	}
	root := t.TempDir()
	t.Setenv(hosttools.EnvComponentDir, root)
	t.Cleanup(hosttools.Invalidate)
	manager := &Manager{Root: root, HostOS: hostOS, Arch: runtime.GOARCH}
	result, err := manager.Install(t.Context(), component, strategy.ActionInstallAndroidSDK)
	require.NoError(t, err)
	require.Equal(t, "installed", result.Status)
	require.True(t, result.Artifact.Pinned())
	health := Check(t.Context(), component, hosttools.Resolve(component.Name))
	require.Equal(t, HealthReady, health.Status, health.Detail)
}

func windowsComponent(url, digest string, size int, files ...string) strategy.Component {
	return strategy.Component{
		Name: "adb", Title: "Android Platform-Tools (adb)", Kind: strategy.ComponentKindHostTool,
		Reason: "test", License: "Android SDK Platform-Tools license",
		Artifacts: []strategy.ComponentArtifact{
			{
				OS: "any", Arch: "any", URL: "https://example.invalid/fallback.zip",
				SHA256: strings.Repeat("0", 64), SizeBytes: 1, Archive: "zip",
				Files: []string{"adb.exe"}, Source: "fixture",
			},
			{
				OS: "windows", Arch: "amd64", URL: url, SHA256: digest, SizeBytes: int64(size),
				Archive: "zip", Files: files, License: "Android SDK Platform-Tools license", Source: "official",
			},
		},
		HealthCheck: strategy.ComponentHealthCheck{Command: []string{"version"}},
	}
}

func TestManagerInstallsWindowsArtifactWithSidecarDLLsAndPrefersExactPlatform(t *testing.T) {
	payload, digest := zipFixture(t, map[string]string{
		"platform-tools/adb.exe":          "fixture adb",
		"platform-tools/AdbWinApi.dll":    "fixture api",
		"platform-tools/AdbWinUsbApi.dll": "fixture usb",
		"platform-tools/README.txt":       "ignored",
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	component := windowsComponent(server.URL+"/platform-tools-win.zip", digest, len(payload),
		"adb.exe", "AdbWinApi.dll", "AdbWinUsbApi.dll")
	root := t.TempDir()
	manager := &Manager{Root: root, HostOS: substrate.Windows, Arch: "amd64"}

	result, err := manager.Install(t.Context(), component, strategy.ActionInstallAndroidSDK)
	require.NoError(t, err)
	require.Equal(t, "installed", result.Status)
	require.NotNil(t, result.Staged)
	require.Equal(t, "adb.exe", result.Staged.Executable)
	require.Len(t, result.Staged.Files, 3)
	destination := filepath.Join(root, "adb")
	for _, name := range []string{"adb.exe", "AdbWinApi.dll", "AdbWinUsbApi.dll"} {
		require.FileExists(t, filepath.Join(destination, name))
		require.NoFileExists(t, filepath.Join(destination, "README.txt"))
		info, statErr := os.Stat(filepath.Join(destination, name))
		require.NoError(t, statErr)
		require.Zero(t, info.Mode()&0o111, "Windows files are not marked executable")
	}
	manifest, ok := hosttools.ReadStaged(destination)
	require.True(t, ok)
	require.Equal(t, "windows", manifest.Platform.OS)
	require.Equal(t, "amd64", manifest.Platform.Arch)
	require.Equal(t, "adb.exe", manifest.Tools["adb"].Executable)
	require.Equal(t, server.URL+"/platform-tools-win.zip", manifest.Tools["adb"].URL)
	require.Equal(t, digest, manifest.Tools["adb"].ArchiveSHA256)
}

func TestManagerInstallsWindowsSingleFileWithDeclaredExecutableSuffix(t *testing.T) {
	payload := []byte("fixture raw executable")
	digest := sha256.Sum256(payload)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	component := strategy.Component{
		Name: "fixturetool", Title: "Fixture tool", Kind: strategy.ComponentKindHostTool,
		Reason: "test", License: "MIT fixture",
		Artifacts: []strategy.ComponentArtifact{{
			OS: "windows", Arch: "amd64", URL: server.URL + "/fixturetool",
			SHA256: hex.EncodeToString(digest[:]), SizeBytes: int64(len(payload)),
			Archive: "", Files: []string{"fixturetool"}, Source: "fixture",
		}},
		HealthCheck: strategy.ComponentHealthCheck{Command: []string{"version"}},
	}
	root := t.TempDir()
	manager := &Manager{Root: root, HostOS: substrate.Windows, Arch: "amd64"}
	result, err := manager.Install(t.Context(), component, strategy.ActionInstallAndroidSDK)
	require.NoError(t, err)
	require.Equal(t, "installed", result.Status)
	require.Equal(t, "fixturetool.exe", result.Staged.Executable)
	require.FileExists(t, filepath.Join(root, "fixturetool", "fixturetool.exe"))
	require.Equal(t, "fixturetool.exe", result.Staged.Files[0].Name)
}

func TestManagerSelectsMacOSUniversalArtifactForAppleSilicon(t *testing.T) {
	payload, digest := zipFixture(t, map[string]string{"adb": "universal Mach-O fixture"})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	component := strategy.Component{
		Name: "adb", Title: "Android Platform-Tools (adb)", Kind: strategy.ComponentKindHostTool,
		Reason: "test", License: "Android SDK Platform-Tools license",
		Artifacts: []strategy.ComponentArtifact{
			{OS: "macos", Arch: "amd64", URL: "https://example.invalid/darwin.zip", SHA256: strings.Repeat("a", 64), SizeBytes: 1, Archive: "zip", Files: []string{"adb"}, Source: "official"},
			{OS: "macos", Arch: "arm64", URL: server.URL + "/darwin.zip", SHA256: digest, SizeBytes: int64(len(payload)), Archive: "zip", Files: []string{"adb"}, Source: "official"},
		},
		HealthCheck: strategy.ComponentHealthCheck{Command: []string{"version"}},
	}
	root := t.TempDir()
	manager := &Manager{Root: root, HostOS: substrate.MacOS, Arch: "arm64"}
	result, err := manager.Install(t.Context(), component, strategy.ActionInstallAndroidSDK)
	require.NoError(t, err)
	require.Equal(t, "installed", result.Status)
	require.Equal(t, server.URL+"/darwin.zip", result.Artifact.URL)
	require.Equal(t, "adb", result.Staged.Executable)
	info, err := os.Stat(filepath.Join(root, "adb", "adb"))
	require.NoError(t, err)
	require.NotZero(t, info.Mode()&0o111)
	manifest, ok := hosttools.ReadStaged(filepath.Join(root, "adb"))
	require.True(t, ok)
	require.Equal(t, "macos", manifest.Platform.OS)
	require.Equal(t, "arm64", manifest.Platform.Arch)
}

func TestManagedInstallSupportHonestRefusals(t *testing.T) {
	base := strategy.Component{
		Name: "fixturetool", Kind: strategy.ComponentKindHostTool,
		Artifacts: []strategy.ComponentArtifact{{OS: "windows", Arch: "amd64", Files: []string{"fixturetool"}, Source: "fixture"}},
	}
	if support := ManagedInstallSupport(base, "windows", "arm64"); support.Installable || !strings.Contains(support.Reason, "no artifact is declared") {
		t.Fatalf("unsupported arch support = %+v", support)
	}
	base.Artifacts[0].URL = "http://example.com/fixture.zip"
	base.Artifacts[0].SHA256 = strings.Repeat("b", 64)
	base.Artifacts[0].Archive = "zip"
	if support := ManagedInstallSupport(base, "windows", "amd64"); support.Installable || !strings.Contains(support.Reason, "HTTPS") {
		t.Fatalf("remote http support = %+v", support)
	}
	base.Artifacts[0].URL = "https://user:secret@example.com/fixture.zip"
	if support := ManagedInstallSupport(base, "windows", "amd64"); support.Installable || !strings.Contains(support.Reason, "HTTPS") {
		t.Fatalf("userinfo support = %+v", support)
	}
	base.Artifacts[0].URL = "https://example.com/fixture.tar.gz"
	base.Artifacts[0].Archive = "tar.gz"
	if support := ManagedInstallSupport(base, "windows", "amd64"); support.Installable || !strings.Contains(support.Reason, "unsupported archive") {
		t.Fatalf("unsupported archive support = %+v", support)
	}
	base.Artifacts[0].URL = "https://example.com/fixture.zip"
	base.Artifacts[0].Archive = "zip"
	if support := ManagedInstallSupport(base, "windows", "amd64"); !support.Installable {
		t.Fatalf("valid artifact support = %+v", support)
	}
}
