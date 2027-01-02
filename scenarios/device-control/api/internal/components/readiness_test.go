package components

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/platform-go/substrate"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/hosttools"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestReadinessProjectsConsumersHostArtifactAndGuidedAction(t *testing.T) {
	profiles := map[string]strategy.Profile{
		"android-adb": {
			Platform:        strategy.PlatformAndroid,
			DeviceClasses:   []string{strategy.ClassPhone},
			DiscoveryScopes: []string{strategy.ScopeAndroid},
			Components: []strategy.ComponentRequirement{
				{Name: strategy.ComponentADB, Required: true, Reason: "ADB commands run through adb"},
				{Name: strategy.ComponentFFmpeg, Required: false, Reason: "recording audio"},
			},
		},
		"google-cast": {
			Platform:        strategy.PlatformCast,
			DeviceClasses:   []string{strategy.ClassTV},
			DiscoveryScopes: []string{strategy.ScopeGoogleTV},
		},
	}
	resolve := func(name string) hosttools.Resolution {
		if name == strategy.ComponentADB {
			return hosttools.Resolution{Name: name, Available: false, Source: hosttools.SourceMissing, NextAction: "missing adb"}
		}
		return hosttools.Resolution{Name: name, Available: true, Path: "/usr/bin/" + name, Source: hosttools.SourcePath}
	}
	readiness := ReadinessFor(profiles, substrate.Windows, "amd64", resolve)
	byName := map[string]Readiness{}
	for _, item := range readiness {
		byName[item.Name] = item
	}
	adb := byName[strategy.ComponentADB]
	require.False(t, adb.Available)
	require.Equal(t, strategy.ActionInstallAndroidSDK, adb.ActionID)
	require.Contains(t, adb.NextAction, "adb")
	require.Len(t, adb.RequiredBy, 1)
	require.Equal(t, "android-adb", adb.RequiredBy[0].StrategyID)
	require.True(t, adb.RequiredBy[0].Required)
	require.NotNil(t, adb.HostArtifact)
	require.Equal(t, "windows", adb.HostArtifact.OS)
	require.Contains(t, adb.HostArtifact.Files, "AdbWinApi.dll")
	require.True(t, adb.ArtifactPinned, "the shipped platform-tools archives carry a pinned SHA-256")

	ffmpeg := byName[strategy.ComponentFFmpeg]
	require.True(t, ffmpeg.Available)
	require.Empty(t, ffmpeg.ActionID)
	require.NotNil(t, ffmpeg.HostArtifact)
	require.Equal(t, "any", ffmpeg.HostArtifact.OS)
	require.Len(t, ffmpeg.RequiredBy, 1)
	require.False(t, ffmpeg.RequiredBy[0].Required)

	ffprobe := byName[strategy.ComponentFFprobe]
	require.Empty(t, ffprobe.RequiredBy, "an adapter with no component declaration is not attached")
}

func TestReadinessReportsStagedProvenance(t *testing.T) {
	dir := t.TempDir()
	digest := "b" + strings.Repeat("0", 63)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "adb"), []byte("#!/bin/sh\n"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "release.json"), []byte(`{"schema":"`+hosttools.StagedManifestSchema+`","release":true,"platform":{"os":"linux","arch":"amd64"},"tools":{"adb":{"files":[{"name":"adb","sha256":"`+digest+`"}],"executable":"adb","source":"official","license":"Platform-tools license"}}}`), 0o644))
	resolve := func(name string) hosttools.Resolution {
		if name == strategy.ComponentADB {
			return hosttools.Resolution{Name: name, Available: true, Path: filepath.Join(dir, "adb"), Source: hosttools.SourceBundled}
		}
		return hosttools.Resolution{Name: name, Available: false, Source: hosttools.SourceMissing}
	}
	readiness := ReadinessFor(nil, substrate.Linux, "amd64", resolve)
	staged := map[string]*StagedProvenance{}
	for _, item := range readiness {
		staged[item.Name] = item.Staged
	}
	require.NotNil(t, staged[strategy.ComponentADB])
	require.Equal(t, "linux-amd64", staged[strategy.ComponentADB].Platform)
	require.True(t, staged[strategy.ComponentADB].Release)
	require.Equal(t, digest, staged[strategy.ComponentADB].Digest)
	require.Equal(t, "Platform-tools license", staged[strategy.ComponentADB].License)
	require.Nil(t, staged[strategy.ComponentFFmpeg], "a PATH or missing tool has no staged provenance")
}

func TestCheckRunsTheDeclaredHealthProbe(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "adb")
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\necho 'Android Debug Bridge version 1.0.41'\n"), 0o755))
	component, ok := strategy.ComponentByName(strategy.ComponentADB)
	require.True(t, ok)
	health := Check(context.Background(), component, hosttools.Resolution{Name: "adb", Path: path, Available: true, Source: hosttools.SourceBundled})
	require.Equal(t, HealthReady, health.Status)
	require.Contains(t, health.Detail, "Android Debug Bridge version")
	require.GreaterOrEqual(t, health.DurationMS, int64(0))

	failing := filepath.Join(dir, "bad-adb")
	require.NoError(t, os.WriteFile(failing, []byte("#!/bin/sh\necho broken >&2\nexit 3\n"), 0o755))
	failed := Check(context.Background(), component, hosttools.Resolution{Name: "adb", Path: failing, Available: true, Source: hosttools.SourcePath})
	require.Equal(t, HealthFailed, failed.Status)
	require.Equal(t, 3, failed.ExitCode)
	require.Contains(t, failed.Detail, "broken")

	missing := Check(context.Background(), component, hosttools.Resolution{Name: "adb", Source: hosttools.SourceMissing})
	require.Equal(t, HealthUnavailable, missing.Status)
}

func TestComponentActionsAdvertiseOnlyImplementedAutomatableSteps(t *testing.T) {
	for _, spec := range strategy.Actions() {
		switch spec.ID {
		case strategy.ActionInstallAndroidSDK, strategy.ActionUpdateADB, strategy.ActionRepairADB:
			if spec.AutoRunnable {
				t.Fatalf("%s is guided staging, not an in-process action", spec.ID)
			}
		}
	}
}
