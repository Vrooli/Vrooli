package releaseinstall

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

func TestVerifiedFullSetupRuntimeReturnsExactSignedPathsAndRefusesDrift(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	home := t.TempDir()
	req := withFullSetupSuccess(fullSetupRequest(f, anchor, home))
	lookPath := fullSetupLookPath()
	plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	prepared.close()
	outcome, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, lookPath)
	if err != nil || !outcome.Complete {
		t.Fatalf("confirm outcome=%+v err=%v", outcome, err)
	}
	target := publicbundle.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}
	identity, ok, err := verifiedFullSetupRuntime(ctx, home, target, anchor)
	if err != nil || !ok {
		t.Fatalf("verifiedFullSetupRuntime ok=%t err=%v", ok, err)
	}
	manifestRaw, err := os.ReadFile(f.manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := parseManifest(manifestRaw)
	if err != nil {
		t.Fatal(err)
	}
	cli, bridge, agent := publicbundle.Paths(target, false)
	if identity.Version != "v1.2.3" || identity.Profile != "development" || identity.Channel != ChannelRelease ||
		identity.InstallDir != plan.Location.InstallDir || identity.SourceRoot != plan.Location.SourceDir ||
		identity.BinaryPath != filepath.Join(plan.Location.InstallDir, cli) ||
		identity.BridgePath != filepath.Join(plan.Location.InstallDir, bridge) ||
		identity.AgentPath != filepath.Join(plan.Location.InstallDir, agent) ||
		identity.AgentSHA256 != strings.ToLower(manifest[publicbundle.AgentAssetName(target)]) ||
		identity.BridgeSHA256 != strings.ToLower(manifest[publicbundle.BridgeCLIAssetName(target)]) ||
		identity.ManifestSHA256 == "" || identity.Revision == "" {
		t.Fatalf("identity = %+v", identity)
	}
	// A tampered Bridge executable is refused; nothing is repaired.
	bridgePath := identity.BridgePath
	original, err := os.ReadFile(bridgePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bridgePath, append(append([]byte(nil), original...), []byte("changed\n")...), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := verifiedFullSetupRuntime(ctx, home, target, anchor); err == nil || !strings.Contains(err.Error(), "not verified") {
		t.Fatalf("tampered bridge error = %v", err)
	}
	if err := os.WriteFile(bridgePath, original, 0o755); err != nil {
		t.Fatal(err)
	}
	// No full setup present is a safe negative fact, not an error.
	emptyHome := t.TempDir()
	if _, ok, err := verifiedFullSetupRuntime(ctx, emptyHome, target, anchor); err != nil || ok {
		t.Fatalf("absent full setup ok=%t err=%v", ok, err)
	}
}
