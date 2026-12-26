//go:build rehearsal && linux

package app

import (
	"context"
	"errors"

	"compute-manager/internal/computers"
	appconfig "compute-manager/internal/config"
)

// startable refuses to work with real providers. This program believes that a
// rental can take tasks, which only a pretend server in the rehearsal can.
func startable(cfg appconfig.Config) error {
	if len(cfg.PretendProviders) == 0 {
		return errors.New("this program is built for the rehearsal and starts only with pretend providers")
	}
	return nil
}

// installs brings System Monitor the way the button does. The rehearsal's
// server answers that by starting a finished one.
type installs struct{ computers.Installer }

func (installs) Suits(_ context.Context, os, _ string) (bool, string) {
	return os == "linux", "The rehearsal only has servers with Linux."
}

func (i installs) Send(ctx context.Context, nodeID, requestID string) (string, error) {
	return i.Install(ctx, nodeID, requestID)
}

func (i installs) Sending(ctx context.Context, operationID string) (computers.Progress, error) {
	return i.Installing(ctx, operationID)
}

func courier(remote *computers.Remote) computers.Courier { return installs{remote} }
