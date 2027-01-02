//go:build linux

package privilegebroker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/hostreboot"
	"github.com/vrooli/vrooli/internal/hostsession"
)

const (
	legacyRebootTimer      = "vrooli-scheduled-reboot.timer"
	legacyRebootService    = "vrooli-scheduled-reboot.service"
	systemctlBinary        = "/usr/bin/systemctl"
	rebootPollInterval     = time.Second
	rebootOperationTimeout = 30 * time.Second
	rebootJournal          = "/var/lib/vrooli/host-reboot/intent.json"
)

func installedHostReboot(executor Executor, uid uint32) (*hostreboot.Coordinator, error) {
	dir := filepath.Dir(rebootJournal)
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	owner, err := config.PrivatePathOwner(dir, info)
	if err != nil || owner != "uid:0" {
		return nil, errors.Join(errors.New("host reboot state directory is not root-owned"), err)
	}
	participant, ownerErr := hostreboot.InstalledParticipants(uid)
	coordinator, err := hostreboot.New(rebootJournal, hostsession.CurrentBootID(), participant, func(ctx context.Context) error {
		if err := verifyLegacyRebootIdle(ctx, executor); err != nil {
			return errors.Join(hostreboot.ErrDispatchNotAttempted, err)
		}
		if err := ctx.Err(); err != nil {
			return errors.Join(hostreboot.ErrDispatchNotAttempted, err)
		}
		if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
			return errors.Join(hostreboot.ErrDispatchNotAttempted, context.DeadlineExceeded)
		}
		_, err := executor.Run(ctx, systemctlBinary, "reboot", "--no-block")
		return err
	})
	return coordinator, errors.Join(err, ownerErr)
}

// inspectLegacyUnit distinguishes a provably unloaded unit from transport or
// manager errors. Job catches a queued start before ActiveState changes.
func inspectLegacyUnit(ctx context.Context, executor Executor, unit string) (loaded, busy bool, err error) {
	out, err := executor.Run(ctx, systemctlBinary, "show", "--all", "--property=LoadState,ActiveState,Job", unit)
	values := make(map[string]string)
	for _, line := range strings.Split(string(out), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok {
			values[key] = value
		}
	}
	job, hasJob := values["Job"]
	if values["LoadState"] == "not-found" && values["ActiveState"] == "inactive" && hasJob && (job == "" || job == "0") {
		var exit *exec.ExitError
		if err == nil || (errors.As(err, &exit) && exit.ExitCode() == 1) {
			return false, false, nil
		}
	}
	if err != nil {
		return false, false, err
	}
	if values["LoadState"] == "" || values["ActiveState"] == "" || !hasJob {
		return false, false, fmt.Errorf("unable to inspect systemd unit %s", unit)
	}
	return true, values["ActiveState"] != "inactive" || (job != "" && job != "0"), nil
}

func verifyLegacyRebootIdle(ctx context.Context, executor Executor) error {
	// Read the timer first, then the service. An elapsed timer can have
	// queued the service even when the timer is already inactive.
	for _, unit := range []string{legacyRebootTimer, legacyRebootService, "reboot.target"} {
		_, busy, err := inspectLegacyUnit(ctx, executor, unit)
		if err != nil {
			return err
		}
		if busy {
			return fmt.Errorf("systemd unit %s still requires reboot migration or recovery", unit)
		}
	}
	return nil
}

func cancelLegacyReboot(ctx context.Context, executor Executor) (bool, error) {
	found := false
	for _, unit := range []string{legacyRebootTimer, legacyRebootService} {
		loaded, _, err := inspectLegacyUnit(ctx, executor, unit)
		if err != nil {
			return false, err
		}
		found = found || loaded
	}
	if found {
		// Always stop the pair. A timer can instantiate the paired service
		// after inspection. Unknown units can make stop return nonzero.
		_, stopErr := executor.Run(ctx, systemctlBinary, "stop", legacyRebootTimer, legacyRebootService)
		if err := verifyLegacyRebootIdle(ctx, executor); err != nil {
			return false, errors.Join(stopErr, err)
		}
		return true, nil
	}
	_, busy, err := inspectLegacyUnit(ctx, executor, "reboot.target")
	if busy {
		return false, hostreboot.ErrDispatchStarted
	}
	return false, err
}

func (b *Broker) executeSystemReboot(ctx context.Context, req Request) Result {
	if b.config.HostReboot == nil {
		return NewFailure(req.RequestID, req.Action, "reboot_lifecycle_unavailable")
	}
	operation, cancel := context.WithTimeout(ctx, rebootOperationTimeout)
	defer cancel()
	if err := verifyLegacyRebootIdle(operation, b.config.Executor); err != nil {
		return rebootFailure(req, "reboot_legacy_state_unresolved", err)
	}
	now := time.Now()
	due := now.Add(time.Duration(req.Reboot.DelayMinutes) * time.Minute)
	prepareAt := now
	grace := 45 * time.Second
	if req.Reboot.DelayMinutes > 0 {
		if start := due.Add(-b.config.RebootPrepareLead); start.After(now) {
			prepareAt = start
		}
		grace = time.Minute
	}
	deadline := due.Add(grace)
	if approved := req.Reboot.DispatchDeadline; approved != nil && approved.Before(deadline) {
		deadline = *approved
	}
	if !deadline.After(due) {
		return NewFailure(req.RequestID, req.Action, "reboot_window_outside_authority")
	}
	changed, err := b.config.HostReboot.Schedule(operation, req.RequestID, req.Reboot.DecisionID, prepareAt, due, deadline)
	if err != nil {
		return rebootFailure(req, "reboot_schedule_failed", err)
	}
	status := "already_present"
	if changed {
		status = "changed"
	}
	return Result{Status: status, Changed: changed, Evidence: Evidence{
		Available: true, Active: true, Detail: "durable reboot intent accepted",
	}}
}

func (b *Broker) executeSystemRebootCancel(ctx context.Context, req Request) Result {
	operation, cancel := context.WithTimeout(ctx, rebootOperationTimeout)
	defer cancel()
	var changed bool
	var err error
	if b.config.HostReboot != nil {
		changed, err = b.config.HostReboot.Cancel()
	}
	legacyChanged, legacyErr := cancelLegacyReboot(operation, b.config.Executor)
	if err := errors.Join(legacyErr, err); err != nil {
		return rebootFailure(req, "reboot_cancel_failed", err)
	}
	status := "unchanged"
	if changed || legacyChanged {
		status = "changed"
	}
	return Result{Status: status, Changed: changed || legacyChanged, Evidence: Evidence{Available: true}}
}

func rebootFailure(req Request, code string, err error) Result {
	switch {
	case errors.Is(err, hostreboot.ErrUnavailable):
		code = "reboot_lifecycle_unavailable"
	case errors.Is(err, hostreboot.ErrDispatchStarted):
		code = "reboot_dispatch_started"
	case errors.Is(err, hostreboot.ErrClosed):
		code = "reboot_operation_closed"
	case errors.Is(err, hostreboot.ErrConflict):
		code = "reboot_operation_conflict"
	}
	result := NewFailure(req.RequestID, req.Action, code)
	result.Evidence.Detail = err.Error()
	return result
}

func (b *Broker) inspectSystemReboot(ctx context.Context, req Request) Result {
	if b.config.HostReboot == nil {
		return NewFailure(req.RequestID, req.Action, "reboot_lifecycle_unavailable")
	}
	operation, cancel := context.WithTimeout(ctx, rebootOperationTimeout)
	defer cancel()
	status, err := b.config.HostReboot.Inspect(operation)
	if err != nil {
		return rebootFailure(req, "reboot_inspect_failed", err)
	}
	if status.Configured {
		if err := verifyLegacyRebootIdle(operation, b.config.Executor); err != nil {
			status.Configured = false
			status.Blocker = err.Error()
		}
	}
	return Result{Status: "completed", HostReboot: &status}
}
