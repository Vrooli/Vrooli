//go:build !linux

package privilegebroker

import (
	"context"
	"errors"
	"time"

	"github.com/vrooli/vrooli/internal/hostreboot"
)

const (
	rebootPollInterval     = time.Second
	rebootOperationTimeout = 30 * time.Second
)

func installedHostReboot(Executor, uint32) (*hostreboot.Coordinator, error) {
	return nil, errors.New("coordinated host reboot is supported only on Linux with systemd")
}

func (*Broker) executeSystemReboot(_ context.Context, req Request) Result {
	return NewFailure(req.RequestID, req.Action, "reboot_unsupported")
}

func (*Broker) executeSystemRebootCancel(_ context.Context, req Request) Result {
	return NewFailure(req.RequestID, req.Action, "reboot_unsupported")
}

func (*Broker) inspectSystemReboot(_ context.Context, req Request) Result {
	return NewFailure(req.RequestID, req.Action, "reboot_unsupported")
}
