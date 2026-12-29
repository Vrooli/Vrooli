package toolprofiles

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	blenderrenderer "github.com/vrooli/vrooli/internal/tools/blender-renderer"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

func TestResolveBlenderWithoutDeclarationReportsAvailabilityWithoutPATHLookup(t *testing.T) {
	message, err := Resolve(context.Background(), filepath.Join(t.TempDir(), "bundle"), resourcedeployment.BlenderToolID, nil)
	if err != nil {
		t.Fatal(err)
	}
	profile, ok := message.(*cliv1.BlenderToolProfile)
	state := cliv1.RendererToolProfileState_RENDERER_TOOL_PROFILE_STATE_MISSING
	if system, arch := blenderrenderer.RuntimePlatform(); system != "linux" || arch != "amd64" {
		state = cliv1.RendererToolProfileState_RENDERER_TOOL_PROFILE_STATE_UNSUPPORTED_PLATFORM
	}
	if !ok || profile.GetState() != state || profile.GetProfileId() != blenderrenderer.ProfileID {
		t.Fatalf("unexpected absent profile result: %#v", message)
	}
}

func TestResolveRejectsUnrecognizedDeclaredTreeBeforeInspectingPayload(t *testing.T) {
	declaration := resourcedeployment.ToolProfilePackage{ToolID: resourcedeployment.BlenderToolID, ProfileID: blenderrenderer.ProfileID, OS: "linux", Architecture: "amd64", TreeSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	_, err := Resolve(context.Background(), t.TempDir(), resourcedeployment.BlenderToolID, []resourcedeployment.ToolProfilePackage{declaration})
	if err == nil {
		t.Fatal("expected pinned-tree declaration mismatch")
	}
}

func TestResolveRejectsCallerSelectedProfileAndRelativeBundleRoot(t *testing.T) {
	if _, err := Resolve(context.Background(), t.TempDir(), "../blender", nil); err == nil {
		t.Fatal("unsupported selector accepted")
	}
	if _, err := Resolve(context.Background(), "relative", resourcedeployment.BlenderToolID, nil); err == nil {
		t.Fatal("relative bundle root accepted")
	}
}

func TestResolveRejectsBundleToolsSymlink(t *testing.T) {
	base := t.TempDir()
	bundle := filepath.Join(base, "bundle")
	external := filepath.Join(base, "outside")
	if err := os.MkdirAll(bundle, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(external, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, filepath.Join(bundle, "tools")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := Resolve(context.Background(), bundle, resourcedeployment.BlenderToolID, nil); err == nil {
		t.Fatal("bundle tools symlink was followed")
	}
}

func TestResolveRejectsSelectedPackageSymlink(t *testing.T) {
	base := t.TempDir()
	bundle := filepath.Join(base, "bundle")
	external := filepath.Join(base, "outside")
	if err := os.MkdirAll(filepath.Join(bundle, "tools"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(external, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, filepath.Join(bundle, "tools", resourcedeployment.BlenderToolID)); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := Resolve(context.Background(), bundle, resourcedeployment.BlenderToolID, nil); err == nil {
		t.Fatal("selected renderer package symlink was followed")
	}
}
