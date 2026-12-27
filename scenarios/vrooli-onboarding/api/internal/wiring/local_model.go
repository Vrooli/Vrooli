package wiring

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"

	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/hostcheck"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
)

// These are variables so that a test can put a small computer here.
var (
	graphicsMemory = largestCard
	engineData     = func(id string) (string, error) { return doors.Whole().EngineData(id) }
	engines        = func(ctx context.Context) ([]controlplane.Engine, error) { return doors.Whole().Engines(ctx) }
	freeDisk       = func(ctx context.Context) *uint64 { return hostcheck.Facts(ctx).DiskFreeBytes }
)

// localRoom looks what this computer has for a model of its own. It only looks:
// nothing is started, loaded or downloaded.
func localRoom(ctx context.Context, model setup.LocalModel) setup.LocalRoom {
	var room setup.LocalRoom
	card, seen := graphicsMemory(ctx)
	disk := freeDisk(ctx)
	if room.Known = seen && disk != nil; room.Known {
		room.Graphics, room.Disk = card, *disk
	}
	parts, err := engines(ctx)
	if err != nil {
		slog.WarnContext(ctx, "the shared parts are not known", "error", err)
	}
	room.PartHere = slices.ContainsFunc(parts, func(part controlplane.Engine) bool {
		return part.ID == model.Part && part.State != controlplane.StateNotInstalled && part.State != controlplane.StateOff
	})
	if folder, err := engineData(model.Part); err == nil && model.Entry != "" {
		entry, err := os.Stat(filepath.Join(folder, filepath.FromSlash(model.Entry)))
		room.Downloaded = err == nil && entry.Mode().IsRegular()
	}
	return room
}

// largestCard is the memory of the largest graphics card, because a model has to
// fit on one. False: nobody could look, or a card does not say.
func largestCard(ctx context.Context) (uint64, bool) {
	snapshot, err := hostinventory.Collect(ctx)
	if err != nil {
		return 0, false
	}
	var largest uint64
	for _, card := range snapshot.GPUs {
		largest = max(largest, card.DedicatedVRAMBytes())
	}
	return largest, largest > 0 || len(snapshot.GPUs) == 0
}
