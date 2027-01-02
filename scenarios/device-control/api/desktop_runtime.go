package main

import (
	"context"
	"fmt"
	"net"
	"sync"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
)

// A login may be enrolled in Studio well after API startup. Enrollment and
// shutdown serialize here. A restart is required to switch owners, never to
// attach the first one. Viewer lifetimes do not affect this owner.
type desktopRuntime struct {
	instance   string
	admission  <-chan struct{}
	run        func(context.Context, string) error
	mu         sync.Mutex
	path       string
	helperPath string
	closed     bool
	cancel     context.CancelFunc
	done       chan struct{}
	err        error // read after done
}

func (d *desktopRuntime) activate(path string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || path == "" || d.path != "" && d.path != path {
		return desktophelper.ErrBootstrap
	}
	if d.path == path {
		return nil
	}
	cfg, err := desktophelper.LoadOwnerBootstrap(path)
	if err != nil || d.helperPath != "" && d.helperPath != cfg.HelperConfigPath {
		return desktophelper.ErrBootstrap
	}
	d.helperPath = cfg.HelperConfigPath
	ctx, cancel := context.WithCancel(context.Background())
	d.path, d.cancel, d.done = path, cancel, make(chan struct{})
	go func() {
		defer close(d.done)
		d.err = d.run(ctx, path)
	}()
	return nil
}

func (d *desktopRuntime) stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	if d.cancel != nil {
		d.cancel()
	}
}

func (d *desktopRuntime) wait(ctx context.Context) error {
	// stop freezes enrollment before a caller waits for owner cleanup.
	d.stop()
	if d.done == nil {
		return nil
	}
	select {
	case <-d.done:
		return d.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (d *desktopRuntime) ownerBlocker() *commonv1.LifecycleBlocker {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.done == nil {
		return nil
	}
	select {
	case <-d.done:
		if d.err != nil {
			return unknownDesktop("desktop_owner_cleanup_uncertain", "API desktop owner cleanup did not finish successfully")
		}
	default:
		select {
		case <-d.admission:
			return &commonv1.LifecycleBlocker{Code: "desktop_owner_active", Message: "API desktop owner has not joined its accepted RPC handlers", Disposition: commonv1.LifecycleBlockerDisposition_LIFECYCLE_BLOCKER_DISPOSITION_BLOCKING, Observed: true}
		default:
		}
	}
	return nil
}

func unknownDesktop(code, message string) *commonv1.LifecycleBlocker {
	return &commonv1.LifecycleBlocker{Code: code, Message: message, Disposition: commonv1.LifecycleBlockerDisposition_LIFECYCLE_BLOCKER_DISPOSITION_UNKNOWN, Observed: true}
}

// Take one coherent snapshot. A persisted login may outlive several scenario
// instances. Only the sidecar in this instance can be submitted for a pinned
// process wait. An older terminal receipt is neither a launch nor a wait.
func (d *desktopRuntime) components(ctx context.Context, exits map[string]string) ([]*commonv1.LifecycleManagedComponent, []*commonv1.LifecycleWorkItem, []*commonv1.LifecycleBlocker, bool) {
	d.mu.Lock()
	path := d.helperPath
	d.mu.Unlock()
	if path == "" {
		return nil, nil, nil, true
	}
	shutdown := &commonv1.LifecycleWorkItem{Id: "owner/desktop-helper-shutdown", Kind: "desktop-helper-shutdown", Status: "unknown"}
	exit := &commonv1.LifecycleWorkItem{Id: "owner/desktop-helper-process-exit", Kind: "desktop-helper-process-exit", Status: "unknown"}
	work := []*commonv1.LifecycleWorkItem{shutdown, exit}
	incomplete := func(message string) ([]*commonv1.LifecycleManagedComponent, []*commonv1.LifecycleWorkItem, []*commonv1.LifecycleBlocker, bool) {
		return nil, work, []*commonv1.LifecycleBlocker{unknownDesktop("desktop_helper_receipt_unavailable", message)}, false
	}
	receipt, err := desktophelper.ReadLifecycleReceipt(ctx, path)
	if err != nil || receipt.RuntimeInstanceID != d.instance {
		return incomplete("waiting for this runtime's desktop helper registration")
	}
	components := []*commonv1.LifecycleManagedComponent{{Name: "desktop-helper", Generation: receipt.ComponentGeneration}}
	// An inherited fence is held by a replacement API. Its new helper cannot
	// admit requests yet. Resuming must not depend on stopping that helper.
	select {
	case <-d.admission:
	default:
		if receipt.ComponentGeneration != "" && len(exits) == 0 && (receipt.Status == desktophelper.WaitingForLogin || idleReplacementHelper(ctx, path, receipt)) {
			return components, []*commonv1.LifecycleWorkItem{{Id: "owner/desktop-helper-startup", Kind: "desktop-helper-startup", Status: "idle"}}, nil, true
		}
	}

	var blockers []*commonv1.LifecycleBlocker
	exited := receipt.ComponentGeneration != "" && exits["desktop-helper"] == receipt.ComponentGeneration
	switch receipt.Status {
	case desktophelper.WaitingForLogin:
		shutdown.Status = "idle"
	case sessions.HelperLifecycleControllerCleanupCompleted:
		shutdown.Status = "completed"
	case sessions.HelperLifecycleRunning:
		if exited {
			blockers = append(blockers, unknownDesktop("desktop_helper_cleanup_uncertain", "exited helper has no successful controller cleanup receipt"))
		} else {
			blockers = append(blockers, unknownDesktop("desktop_helper_liveness_unconfirmed", "last helper receipt reports running, but current process liveness is unconfirmed"))
		}
	case sessions.HelperLifecycleStopping:
		shutdown.Status = "stopping"
		blockers = append(blockers, &commonv1.LifecycleBlocker{Code: "desktop_helper_shutdown_pending", Message: fmt.Sprintf("desktop helper shutdown is pending with %d accepted RPC handler(s); receipt code %s", receipt.ActiveRequests, receipt.ErrorCode), Disposition: commonv1.LifecycleBlockerDisposition_LIFECYCLE_BLOCKER_DISPOSITION_BLOCKING, Observed: true})
	case sessions.HelperLifecycleUncertain:
		shutdown.Status = "uncertain"
		blockers = append(blockers, unknownDesktop("desktop_helper_cleanup_uncertain", "desktop helper cleanup did not produce a successful terminal receipt"))
	default:
		return incomplete("desktop helper shutdown receipt has an unsupported state")
	}
	if exited {
		exit.Status = "completed"
	} else {
		blockers = append(blockers, unknownDesktop("desktop_helper_process_exit_unobserved", "desktop helper cleanup receipt does not establish helper process exit"))
	}
	if receipt.ComponentGeneration == "" {
		return nil, work, append(blockers, unknownDesktop("desktop_helper_generation_unavailable", "desktop helper did not identify its component launch")), false
	}
	return components, work, blockers, true
}

// Unknown, busy or unreconciled state stays blocking.
func idleReplacementHelper(ctx context.Context, path string, receipt desktophelper.LifecycleReceipt) bool {
	if receipt.Status != sessions.HelperLifecycleRunning || receipt.ActiveRequests != 0 || receipt.ErrorCode != "" {
		return false
	}
	reg, err := desktophelper.ReadRegistration(ctx, path)
	if err != nil || reg.HelperID != receipt.HelperID || reg.Epoch != receipt.Epoch || reg.ComponentGeneration != receipt.ComponentGeneration {
		return false
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", reg.SocketPath)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}
