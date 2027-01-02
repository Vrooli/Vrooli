package library

import (
	"testing"

	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

func TestOverviewCountsOnlyRunningAndSleepingApps(t *testing.T) {
	w := newWorld(t)
	states := []struct {
		id    string
		state controlplane.State
		want  libraryv1.AppState
	}{
		{"ready", controlplane.StateRunning, libraryv1.AppState_APP_STATE_ON},
		{"idle", controlplane.StateAsleep, libraryv1.AppState_APP_STATE_ASLEEP},
		{"starting", controlplane.StateStarting, libraryv1.AppState_APP_STATE_STARTING},
		{"stopped", controlplane.StateStopped, libraryv1.AppState_APP_STATE_STOPPED},
		{"trouble", controlplane.StateTrouble, libraryv1.AppState_APP_STATE_TROUBLE},
	}
	for _, app := range states {
		w.app(app.id, false, nil, nil)
		w.runs(app.id, operatorstate.ModeWhenNeeded, app.state)
	}
	overview, err := w.library.Overview(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if overview.OnCount != 1 || overview.AsleepCount != 1 {
		t.Errorf("got %d on and %d asleep, want 1 of each", overview.OnCount, overview.AsleepCount)
	}
	rooms := make(map[string]libraryv1.AppState)
	for _, room := range overview.Rooms {
		rooms[room.Id] = room.State
	}
	for _, app := range states {
		if got := rooms[app.id]; got != app.want {
			t.Errorf("room %q has state %v, want %v", app.id, got, app.want)
		}
	}
}

func TestOverviewReturnsResolvedInstallationRoots(t *testing.T) {
	w := newWorld(t)
	got, err := w.library.Overview(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got.GetInstallation().GetStateRoot() == "" || got.GetInstallation().GetSource() != "test" {
		t.Fatalf("installation roots = %+v", got.GetInstallation())
	}
}
