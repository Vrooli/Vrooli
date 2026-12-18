package channel

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
)

func TestWindowRequiresExactArtifactAndReleasesOnlyItsChild(t *testing.T) {
	home := t.TempDir()
	launches, forgotten := 0, 0
	artifact := filepath.Join(home, "device-control-companion.exe")
	adapter := localCompanionLifecycleAdapter{desktop: fixtureCompanion(t, "main", desktopv1.ReadinessState_READINESS_STATE_READY), window: &companionWindow{start: func(exe string) (io.Closer, <-chan struct{}, error) {
		if exe != artifact {
			t.Fatalf("unexpected executable")
		}
		reader, pipe := io.Pipe()
		done := make(chan struct{})
		go func() { defer close(done); _, _ = reader.Read(make([]byte, 1)); reader.Close() }()
		launches++
		return pipe, done, nil
	}}}
	adapter.window.forget = func() error { forgotten++; return nil }
	call := func(ctx context.Context, k companionv1.CompanionOperationKind) *companionv1.CompanionResponse {
		return adapter.handleCompanionWindow(ctx, &companionv1.CompanionCommand{Kind: k, DisplayId: "main"}, &companionv1.CompanionResponse{}, artifact)
	}
	start, stop := companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSTALL, companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_REVOKE
	if call(t.Context(), start).GetReasonCode() != "artifact_not_installed" || launches != 0 {
		t.Fatal("started a missing artifact")
	}
	if err := os.WriteFile(artifact, []byte("fake"), 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if r := call(t.Context(), start); r.GetState() != companionv1.CompanionState_COMPANION_STATE_READY {
			t.Fatalf("readiness %#v", r)
		}
	}
	if launches != 1 || call(t.Context(), stop).GetState() != companionv1.CompanionState_COMPANION_STATE_REVOKED || forgotten != 1 {
		t.Fatal("did not release the single child")
	}
	if call(t.Context(), stop).GetReasonCode() != "unmanaged_window" || forgotten != 2 {
		t.Fatal("reported closure of an unrelated process")
	}
}
