package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/targetmodel"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
)

func TestDesktopHelperLifecycleInventorySurfacesPendingReceiptAndStillBlocksExit(t *testing.T) {
	dir := t.TempDir()
	stateDir := filepath.Join(dir, "state")
	require.NoError(t, os.Mkdir(stateDir, 0700))
	require.NoError(t, os.Chmod(dir, 0700))
	surface := targetmodel.SurfaceRef{Target: targetmodel.TargetRef{OwnerScenario: "vrooli-bridge", ResourceID: "host", HostNodeID: "host"}, OwnerScenario: "device-control", SurfaceID: "desktop"}
	helper := desktophelper.Config{Version: 1, Surface: surface, SessionID: "os-session", StateDirectory: stateDir, XAuthorityFile: filepath.Join(dir, "authority"), GrantStatusFile: filepath.Join(dir, "grants"), PublicKey: base64.StdEncoding.EncodeToString(make([]byte, 32))}
	helperConfigPath := filepath.Join(dir, "helper.json")
	writeJSON := func(path string, value any) {
		data, err := json.Marshal(value)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(path, data, 0600))
	}
	writeJSON(helperConfigPath, helper)
	ownerBootstrapPath := filepath.Join(dir, "owner.json")
	owner := desktophelper.OwnerBootstrap{DeviceID: "host-desktop", HelperConfigPath: helperConfigPath, Helper: helper}
	owner.Helper.PublicKey = ""
	writeJSON(ownerBootstrapPath, owner)
	writeJSON(filepath.Join(stateDir, "registration.json"), desktophelper.Registration{HelperID: "helper-generation-4", Epoch: 4, SessionID: helper.SessionID, Surface: surface, SocketPath: filepath.Join(stateDir, "helper.sock")})
	receipt := desktophelper.LifecycleReceipt{HelperID: "helper-generation-4", Epoch: 4, SessionID: helper.SessionID, Surface: surface, Status: sessions.HelperLifecycleStopping, ActiveRequests: 2, ErrorCode: "rpc_drain_timeout", ObservedAt: time.Now().UTC()}
	require.NoError(t, desktophelper.WriteLifecycleReceipt(stateDir, receipt))

	startup := make(chan struct{})
	close(startup)
	runtime := desktopRuntime{admission: startup, path: ownerBootstrapPath, helperPath: helperConfigPath}
	observe := func(exits map[string]string) ([]*commonv1.LifecycleManagedComponent, []*commonv1.LifecycleWorkItem, []*commonv1.LifecycleBlocker, bool) {
		return runtime.components(context.Background(), exits)
	}
	components, work, blockers, complete := observe(nil)
	require.False(t, complete, "a receipt without its component launch can describe work but cannot authorize a pinned wait")
	require.Empty(t, components)
	require.Contains(t, lifecycleWorkStatus(work, "desktop-helper-shutdown"), "stopping")
	require.Contains(t, lifecycleWorkStatus(work, "desktop-helper-process-exit"), "unknown")
	require.Contains(t, lifecycleBlockerCode(blockers, "desktop_helper_shutdown_pending"), "desktop_helper_shutdown_pending")
	require.Contains(t, lifecycleBlockerCode(blockers, "desktop_helper_process_exit_unobserved"), "desktop_helper_process_exit_unobserved")

	// Launch binding makes enumeration complete while exit remains a blocker.
	receipt.ComponentGeneration = "component-generation"
	require.NoError(t, desktophelper.WriteLifecycleReceipt(stateDir, receipt))
	writeJSON(filepath.Join(stateDir, "registration.json"), desktophelper.Registration{HelperID: receipt.HelperID, Epoch: receipt.Epoch, SessionID: helper.SessionID, Surface: surface, SocketPath: filepath.Join(stateDir, "helper.sock"), ComponentGeneration: receipt.ComponentGeneration})
	components, managedWork, managedBlockers, enumerated := observe(nil)
	require.True(t, enumerated)
	require.Len(t, components, 1)
	require.Equal(t, "unknown", lifecycleWorkStatus(managedWork, "desktop-helper-process-exit"))
	require.NotEmpty(t, managedBlockers)
	_, managedWork, managedBlockers, enumerated = observe(map[string]string{"desktop-helper": "other-generation"})
	require.True(t, enumerated)
	require.Equal(t, "unknown", lifecycleWorkStatus(managedWork, "desktop-helper-process-exit"))
	require.NotEmpty(t, managedBlockers)
	_, managedWork, managedBlockers, enumerated = observe(map[string]string{"desktop-helper": receipt.ComponentGeneration})
	require.True(t, enumerated)
	require.Equal(t, "completed", lifecycleWorkStatus(managedWork, "desktop-helper-process-exit"))
	require.NotEmpty(t, managedBlockers, "process exit cannot hide pending controller cleanup")

	receipt.Status = sessions.HelperLifecycleRunning
	receipt.ActiveRequests = 0
	receipt.ErrorCode = ""
	receipt.ObservedAt = time.Now().UTC()
	require.NoError(t, desktophelper.WriteLifecycleReceipt(stateDir, receipt))
	_, work, blockers, complete = observe(nil)
	require.True(t, complete, "a last-known running receipt still enumerates its owner work")
	require.Equal(t, "unknown", lifecycleWorkStatus(work, "desktop-helper-shutdown"))
	require.Contains(t, lifecycleBlockerCode(blockers, "desktop_helper_liveness_unconfirmed"), "desktop_helper_liveness_unconfirmed")

	receipt.Status = sessions.HelperLifecycleControllerCleanupCompleted
	receipt.ActiveRequests = 0
	receipt.ErrorCode = ""
	receipt.ObservedAt = time.Now().UTC()
	require.NoError(t, desktophelper.WriteLifecycleReceipt(stateDir, receipt))
	_, work, blockers, complete = observe(nil)
	require.True(t, complete, "cleanup receipt plus registration enumerates the process-exit work item")
	require.Equal(t, "completed", lifecycleWorkStatus(work, "desktop-helper-shutdown"))
	require.Equal(t, "unknown", lifecycleWorkStatus(work, "desktop-helper-process-exit"))
	require.Contains(t, lifecycleBlockerCode(blockers, "desktop_helper_process_exit_unobserved"), "desktop_helper_process_exit_unobserved")
	_, managedWork, managedBlockers, enumerated = observe(map[string]string{"desktop-helper": receipt.ComponentGeneration})
	require.True(t, enumerated)
	require.Equal(t, "completed", lifecycleWorkStatus(managedWork, "desktop-helper-process-exit"))
	require.Empty(t, managedBlockers, "matching owner wait plus successful cleanup must release the blocker")
	// A completed wait for an earlier instance cannot be reused, even if
	// its protected directory and all registrations survived replacement.
	runtime.instance = "new-instance"
	stale, _, blocked, ok := observe(map[string]string{"desktop-helper": receipt.ComponentGeneration})
	require.False(t, ok)
	require.Empty(t, stale)
	require.NotEmpty(t, blocked)

	// A locked login has no active controller, but still requires the exact
	// launcher to wait for the process at shutdown.
	receipt = desktophelper.LifecycleReceipt{RuntimeInstanceID: runtime.instance, ComponentGeneration: "new-generation", Status: desktophelper.WaitingForLogin, SessionID: helper.SessionID, Surface: surface}
	require.NoError(t, desktophelper.WriteLifecycleReceipt(stateDir, receipt))
	runtime.admission = make(chan struct{})
	standby, _, blocked, ok := observe(nil)
	require.True(t, ok)
	require.Empty(t, blocked)
	require.Equal(t, "new-generation", standby[0].Generation)
	runtime.admission = startup
	_, _, blocked, ok = observe(map[string]string{"desktop-helper": "other"})
	require.True(t, ok)
	require.NotEmpty(t, blocked)
	_, _, blocked, ok = observe(map[string]string{"desktop-helper": receipt.ComponentGeneration})
	require.True(t, ok)
	require.Empty(t, blocked)

}

func TestMainRunsPreflightBeforeCompanionConfigValidation(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	require.NoError(t, err)
	var mainFn *ast.FuncDecl
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == "main" {
			mainFn = fn
			break
		}
	}
	require.NotNil(t, mainFn)
	require.NotEmpty(t, mainFn.Body.List)

	first, ok := mainFn.Body.List[0].(*ast.IfStmt)
	require.True(t, ok, "preflight must be the first statement in main")
	preflightCall := false
	ast.Inspect(first.Cond, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || selector.Sel.Name != "Run" {
			return true
		}
		owner, ok := selector.X.(*ast.Ident)
		preflightCall = ok && owner.Name == "preflight"
		return true
	})
	require.True(t, preflightCall, "first startup guard must call api-core preflight directly")
	returns := false
	ast.Inspect(first.Body, func(node ast.Node) bool {
		if _, ok := node.(*ast.ReturnStmt); ok {
			returns = true
		}
		return true
	})
	require.True(t, returns, "a preflight re-exec must stop the current startup")

	configValidationAfterPreflight := false
	for _, stmt := range mainFn.Body.List[1:] {
		ast.Inspect(stmt, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == "validateCompanionConfig" {
				configValidationAfterPreflight = true
			}
			return true
		})
	}
	require.True(t, configValidationAfterPreflight, "normal startup must continue validating companion configuration")
}

func lifecycleWorkStatus(work []*commonv1.LifecycleWorkItem, kind string) string {
	for _, item := range work {
		if item.GetKind() == kind {
			return item.GetStatus()
		}
	}
	return ""
}

func lifecycleBlockerCode(blockers []*commonv1.LifecycleBlocker, code string) string {
	for _, blocker := range blockers {
		if blocker.GetCode() == code {
			return blocker.GetCode()
		}
	}
	return ""
}

func TestDesktopReplacementInventoryWithIdleHelper(t *testing.T) {
	path := os.Getenv("DEVICE_CONTROL_TEST_IDLE_OWNER")
	if path == "" {
		t.Skip("requires an idle managed helper")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	owner, err := desktophelper.LoadOwnerBootstrap(path)
	require.NoError(t, err)
	receipt, err := desktophelper.ReadLifecycleReceipt(ctx, owner.HelperConfigPath)
	require.NoError(t, err)
	runtime := desktopRuntime{instance: receipt.RuntimeInstanceID, path: path, helperPath: owner.HelperConfigPath, admission: make(chan struct{})}
	initial, _, blockers, complete := runtime.components(ctx, nil)
	require.True(t, complete)
	require.Empty(t, blockers)
	require.Len(t, initial, 1)
	require.NotEmpty(t, initial[0].Generation)

	opened := make(chan struct{})
	close(opened)
	runtime.admission = opened
	components, _, blockers, complete := runtime.components(ctx, nil)
	require.True(t, complete)
	require.Equal(t, initial, components)
	require.NotEmpty(t, blockers)
}

func TestPresenceWaitsForAdmissionAndExitsWithOwner(t *testing.T) { // [REQ:DVC-P0-033]
	ready := make(chan struct{})
	called := make(chan struct{}, 2)
	ctx, cancel := context.WithCancel(t.Context())
	pending := afterAdmission(ctx, ready, func(context.Context) { called <- struct{}{} })
	cancel()
	select {
	case <-pending:
	case <-time.After(time.Second):
		t.Fatal("canceled replacement never exited")
	}
	require.Empty(t, called)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	released := make(chan struct{})
	job := func(ctx context.Context) {
		called <- struct{}{}
		<-ctx.Done()
		<-released
	}
	done := afterAdmission(ctx, ready, job, job)
	close(ready)
	for range 2 {
		select {
		case <-called:
		case <-time.After(time.Second):
			t.Fatal("admitted owner did not start independent workers")
		}
	}
	stop()
	select {
	case <-done:
		t.Fatal("cancellation was accepted as worker completion")
	default:
	}
	close(released)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("worker exit was never observed")
	}
}
