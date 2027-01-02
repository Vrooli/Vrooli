package wiring

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
)

func TestTheRoomForALocalModelIsWhatIsReallyHere(t *testing.T) {
	const gb = uint64(1) << 30
	model := setup.LocalModel{Part: "engine", Entry: "store/small/1b"}
	folder, disk, seen := t.TempDir(), 50*gb, true
	parts := []controlplane.Engine{{ID: "engine", State: controlplane.StateAsleep}}
	var failed error
	testutil.Swap(t, &graphicsMemory, func(context.Context) (uint64, bool) { return 12 * gb, seen })
	testutil.Swap(t, &engineData, func(string) (string, error) { return folder, nil })
	testutil.Swap(t, &freeDisk, func(context.Context) *uint64 { return &disk })
	testutil.Swap(t, &engines, func(context.Context) ([]controlplane.Engine, error) { return parts, failed })

	want := setup.LocalRoom{Known: true, Graphics: 12 * gb, Disk: disk, PartHere: true}
	if got := localRoom(t.Context(), model); got != want {
		t.Errorf("before the download: %+v", got)
	}
	entry := filepath.Join(folder, "store", "small", "1b")
	if err := os.MkdirAll(filepath.Dir(entry), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(entry, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	want.Downloaded = true
	if got := localRoom(t.Context(), model); got != want {
		t.Errorf("downloaded, and the part asleep: %+v", got)
	}
	if other := localRoom(t.Context(), setup.LocalModel{Part: "engine", Entry: "store/small/2b"}); other.Downloaded {
		t.Error("another size of the model counts as this one")
	}
	if unsaid := localRoom(t.Context(), setup.LocalModel{Part: "engine"}); unsaid.Downloaded {
		t.Error("a model nobody can look for counts as downloaded")
	}
	want.PartHere = false
	for _, state := range []controlplane.State{controlplane.StateNotInstalled, controlplane.StateOff, controlplane.StateStopped, controlplane.StateTrouble, controlplane.StateUnknown} {
		parts[0].State = state
		if got := localRoom(t.Context(), model); got != want {
			t.Errorf("the part is %s: %+v", state, got)
		}
	}
	parts, failed, seen = nil, errors.New("no answer"), false
	if got := localRoom(t.Context(), model); got != (setup.LocalRoom{Downloaded: true}) {
		t.Errorf("nobody can look: %+v", got)
	}
}
