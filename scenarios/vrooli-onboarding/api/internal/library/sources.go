package library

import (
	"context"
	"time"

	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/house"
)

// ControlPlane is what the library asks of the one door that starts and stops
// things. The library decides and explains; it holds no process logic.
type ControlPlane interface {
	Apps(ctx context.Context) ([]controlplane.App, error)
	Engines(ctx context.Context) ([]controlplane.Engine, error)
	Wake(ctx context.Context, app string) (controlplane.Woken, error)
}

// Offers joins what vrooli.com offers with the signed packages on this computer.
// It answers from the disk and never waits for the network.
type Offers interface {
	Library(ctx context.Context) (appinstall.Library, error)
}

// House keeps the rooms.
type House interface {
	Get(ctx context.Context) (house.View, error)
	Settle(ctx context.Context, ids []string) (house.View, error)
}

// Meter measures memory. Latest answers at once with the last measurement and
// takes a new one in the background when that one is old.
type Meter interface {
	Latest() (Reading, bool)
}

// Reading is one measurement of this computer.
type Reading struct {
	At                    time.Time
	TotalBytes, FreeBytes uint64
	Units                 []Unit
}

// Unit is one running process group that Vrooli started, for an app or an engine.
type Unit struct {
	Engine bool
	Name   string
	Bytes  uint64
}
