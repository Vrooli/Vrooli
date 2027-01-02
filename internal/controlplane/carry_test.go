package controlplane

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/vrooli/api-core/storage/storagetest"
	"github.com/vrooli/repo-contract-go/repocontracttest"

	"github.com/vrooli/vrooli/internal/appdata"
)

// keeper is a computer whose app notes keeps one file.
func keeper(t *testing.T, text string) *home {
	h := newHome(t)
	// Each computer keeps things in its own home, so not in the one place that
	// the other tests of this package share.
	t.Setenv(storagetest.RootEnv, "")
	repocontracttest.WriteRepoContract(t, h.door.root, "scenarios")
	h.app("notes", nil)
	h.settings(fields{"apps": fields{"notes": fields{"mode": "put_away"}}})
	if text != "" {
		h.write(h.note(), text)
	}
	return h
}

func (h *home) note() string {
	return filepath.Join(h.door.home, ".vrooli", "data", "vrooli", "notes", "note.json")
}

func TestAnAppsThingsGoFromDoorToDoor(t *testing.T) {
	here, there := keeper(t, "kept"), keeper(t, "")
	parcel, err := here.door.HandOver(t.Context(), "notes", "move-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := there.door.TakeIn(t.Context(), "notes", parcel, "move-1"); !errors.As(err, new(CarryRefusal)) {
		t.Fatalf("a folder that nobody sent: %v", err)
	}
	place, err := there.door.ArrivedDir()
	if err != nil {
		t.Fatal(err)
	}
	arrived := parcel
	arrived.Folder = filepath.Join(place, "move-1")
	if err := os.CopyFS(arrived.Folder, os.DirFS(parcel.Folder)); err != nil {
		t.Fatal(err)
	}
	if err := there.door.TakeIn(t.Context(), "notes", arrived, "move-1"); err != nil {
		t.Fatal(err)
	}
	want, _ := os.ReadFile(here.note())
	if got, err := os.ReadFile(there.note()); err != nil || string(got) != string(want) {
		t.Fatalf("there = %q, %v, want %q", got, err, want)
	}
}

func TestAnAppIsPutAwayBeforeItsThingsMove(t *testing.T) {
	for name, one := range map[string]struct {
		mode    string
		running bool
		want    error
	}{
		"put away":        {"put_away", false, nil},
		"never set up":    {"", false, nil},
		"asleep":          {"when_needed", false, nil},
		"always on":       {"always_on", false, refuseRunning},
		"still running":   {"put_away", true, refuseRunning},
		"open for a user": {"when_needed", true, refuseRunning},
	} {
		h := keeper(t, "kept")
		if h.settings(fields{}); one.mode != "" {
			h.settings(fields{"apps": fields{"notes": fields{"mode": one.mode}}})
		}
		if one.running {
			h.start("notes", "managed")
		}
		if _, err := h.door.HandOver(t.Context(), "notes", "key", false); !errors.Is(err, one.want) {
			t.Errorf("%s: HandOver = %v, want %v", name, err, one.want)
		}
		if err := h.door.TakeIn(t.Context(), "notes", Parcel{}, "key"); one.want != nil && !errors.Is(err, one.want) {
			t.Errorf("%s: TakeIn = %v, want %v", name, err, one.want)
		}
	}
	h := keeper(t, "kept")
	if _, err := h.door.HandOver(t.Context(), "nothing", "key", false); !errors.Is(err, ErrNotFound) {
		t.Errorf("an app that is not here: %v", err)
	}
}

// A running app must not get older data under its hands because an earlier
// change was cut off.
func TestARunningAppKeepsItsDataWhenAnEarlierChangeWasCutOff(t *testing.T) {
	h := keeper(t, "kept")
	root, err := h.door.appsRoot()
	if err != nil {
		t.Fatal(err)
	}
	data := appdata.Open(h.door.home, root, "notes")
	old, err := data.Keep(t.Context(), appdata.Left{})
	if err != nil {
		t.Fatal(err)
	}
	// A valid saved transaction names its release; malformed records stay refused.
	if err := data.WriteTry(appdata.Try{Release: "2.0.0-abc", SameRelease: true, Before: old.ID()}); err != nil {
		t.Fatal(err)
	}
	h.write(h.note(), "newer")
	h.start("notes", "managed")
	if _, err := h.door.HandOver(t.Context(), "notes", "key", false); !errors.Is(err, refuseRunning) {
		t.Fatalf("HandOver = %v", err)
	}
	if got, _ := os.ReadFile(h.note()); string(got) != `"newer"` {
		t.Fatalf("it now keeps %s", got)
	}
}

func TestHowMuchAnAppKeepsIsReadWithoutTouchingIt(t *testing.T) {
	const kept = "twelve bytes"
	h := keeper(t, kept)
	size := uint64(len(kept) + len(`""`))                                    // the made-up app writes it down as JSON
	h.settings(fields{"apps": fields{"notes": fields{"mode": "always_on"}}}) // not put away
	before := h.tree()
	// One that isn't here costs only its own answer.
	sizes, err := h.door.KeptBytes(t.Context(), "nothing", "notes")
	if !maps.Equal(sizes, map[string]uint64{"notes": size}) || !errors.Is(err, ErrNotFound) {
		t.Errorf("KeptBytes = %v, %v", sizes, err)
	}
	if after := h.tree(); !slices.Equal(after, before) {
		t.Errorf("the look left something: %q, before %q", after, before)
	}
	if sizes, err := keeper(t, "").door.KeptBytes(t.Context(), "notes"); err != nil || !maps.Equal(sizes, map[string]uint64{"notes": 0}) {
		t.Errorf("an app that keeps nothing: %v, %v", sizes, err)
	}
}

// tree lists every file below the home.
func (h *home) tree() []string {
	var found []string
	_ = filepath.WalkDir(h.door.home, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			found = append(found, path)
		}
		return nil
	})
	return found
}
