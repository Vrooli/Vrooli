package handlers_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/schedule"
	"workspace-sandbox/internal/handlers"
	"workspace-sandbox/internal/lifecyclecontrol"
	"workspace-sandbox/internal/process"
	"workspace-sandbox/internal/testutil/mocks/procmocks"
	"workspace-sandbox/internal/testutil/mocks/sandboxiface"
	"workspace-sandbox/internal/types"
)

// TestUDSLifecycleIntentConnectsKernelPeerToDisposableOwner exercises the
// whole private control boundary: the server resolves the connected process,
// injects its tracked sandbox principal, and the handler persists the exact
// server-derived instance identity before returning the fail-closed response.
func TestUDSLifecycleIntentConnectsKernelPeerToDisposableOwner(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("kernel peer credentials are currently supported on Linux")
	}
	root, state := t.TempDir(), t.TempDir()
	ids := []uuid.UUID{uuid.New(), uuid.New()}
	sandboxes := []*types.Sandbox{
		activeSandboxWithScenario(t, ids[0], root, t.TempDir()),
		activeSandboxWithScenario(t, ids[1], root, t.TempDir()),
	}
	service := &sandboxiface.FakeService{BeginProcessFn: func(_ context.Context, id uuid.UUID) (*types.Sandbox, func(), error) {
		for _, sb := range sandboxes {
			if sb.ID == id {
				return sb, func() {}, nil
			}
		}
		return nil, nil, types.NewNotFoundError(id.String())
	}}
	starter := procmocks.NewFakeStarter()
	manager, store, _ := disposableScenarioManager(t, starter, ids, root, state)
	h := &handlers.Handlers{Service: service, DisposableScenarioManager: manager}
	h.Config.Driver.BaseDir = state
	tracker := process.NewTracker(schedule.System())
	if _, err := tracker.Track(ids[0], os.Getpid(), "onboarding-api", ""); err != nil {
		t.Fatalf("track client owner: %v", err)
	}
	socketDir, err := os.MkdirTemp("/tmp", "wsl-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(socketDir) })
	if err := os.Chmod(socketDir, 0o700); err != nil {
		t.Fatal(err)
	}
	srv, err := lifecyclecontrol.Listen(socketDir+"/control.sock", tracker, h.LifecycleControlHandler())
	if err != nil {
		t.Fatalf("listen on private lifecycle socket: %v", err)
	}
	srv.Start()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := srv.Close(ctx); err != nil {
			t.Errorf("close private lifecycle socket: %v", err)
		}
	})
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", srv.Path())
	}}
	t.Cleanup(func() { transport.CloseIdleConnections() })
	client := &http.Client{Transport: transport, Timeout: 2 * time.Second}
	spoofed, err := client.Post("http://lifecycle.test/v1/disposable-scenario-intents", "application/json", strings.NewReader(`{"scenario":"alpha","sandbox_id":"`+ids[1].String()+`"}`))
	if err != nil {
		t.Fatalf("post spoofed private scenario intent: %v", err)
	}
	if spoofed.StatusCode != http.StatusBadRequest {
		body, _ := io.ReadAll(spoofed.Body)
		spoofed.Body.Close()
		t.Fatalf("spoofed identity status=%d body=%s; expected strict-payload rejection", spoofed.StatusCode, body)
	}
	spoofed.Body.Close()
	if _, err := store.Get(t.Context(), ids[0], "alpha"); err == nil {
		t.Fatal("spoofed payload persisted an intent")
	}
	resp, err := client.Post("http://lifecycle.test/v1/disposable-scenario-intents", "application/json", strings.NewReader(`{"scenario":"alpha"}`))
	if err != nil {
		t.Fatalf("post private scenario intent: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("private start status=%d body=%s; expected durable fail-closed response", resp.StatusCode, body)
	}
	stored, err := store.Get(t.Context(), ids[0], "alpha")
	if err != nil || stored.SandboxID != ids[0] || stored.Status != types.DisposableScenarioBlocked {
		t.Fatalf("server-derived intent=%+v err=%v", stored, err)
	}
	if _, err := store.Get(t.Context(), ids[1], "alpha"); err == nil {
		t.Fatal("UDS peer intent was attributed to a different sandbox")
	}
	if len(starter.Calls) != 0 {
		t.Fatalf("fail-closed start invoked a process starter: %+v", starter.Calls)
	}
}
