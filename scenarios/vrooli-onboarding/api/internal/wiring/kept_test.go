package wiring

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/storage/storagetest"
	"github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/controlplane"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/house"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
)

// place is one computer, with an app that keeps one note.
type place struct {
	t          *testing.T
	root, home string
	door       *controlplane.Door
}

func newPlace(t *testing.T) place {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	testutil.AppFile(t, root, "notes", "")
	// The key that lists of apps are checked with has to be there. No list is read.
	testutil.Write(t, filepath.Join(root, "install", "vrooli-release.pub"), "a key")
	home := filepath.Join(root, "home")
	return place{t, root, home, controlplane.Open(root, home)}
}

// here makes it the computer that this program runs on.
func (p place) here() place {
	p.t.Setenv(storagetest.RootEnv, "")
	p.t.Setenv("HOME", p.home)
	p.t.Setenv("VROOLI_HOME", filepath.Join(p.home, ".vrooli"))
	return p
}

func (p place) note() string {
	return filepath.Join(p.home, ".vrooli", "data", "vrooli", "notes", "note.txt")
}

// send carries the notes of one computer to the other, as a move does.
func (p place) send(to place, key string) {
	p.t.Helper()
	parcel, err := p.here().door.HandOver(p.t.Context(), "notes", key, false)
	if err != nil {
		p.t.Fatal(err)
	}
	arrivals, err := to.here().door.ArrivedDir()
	if err != nil {
		p.t.Fatal(err)
	}
	from := parcel.Folder
	parcel.Folder = filepath.Join(arrivals, key)
	if err := os.CopyFS(parcel.Folder, os.DirFS(from)); err != nil {
		p.t.Fatal(err)
	}
	if err := to.door.TakeIn(p.t.Context(), "notes", parcel, key); err != nil {
		p.t.Fatal(err)
	}
}

func (p place) reads(path string) string {
	p.t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		p.t.Fatal(err)
	}
	return string(text)
}

// The app goes to another computer, is used there, and comes back. The copy that is
// kept then holds what was on this computer before, not what came: whoever deletes
// it has to know which one goes.
func TestWhatWasHereBeforeAnArrivalIsNotWhatArrived(t *testing.T) {
	mine, attic := newPlace(t), newPlace(t)
	testutil.Write(t, mine.note(), "written here")
	mine.send(attic, "there")
	testutil.Write(t, attic.note(), "written in the attic")
	attic.send(mine, "back")

	mine.here()
	found, err := library.New(library.Config{
		Files: &library.Files{Root: mine.root, Home: mine.home}, Control: mine.door, Offers: offers{root: mine.root, home: mine.home}, Now: time.Now,
		House:    &house.Store{Dir: func(context.Context) (string, error) { return mine.home, nil }, Now: time.Now},
		Computer: func() library.Computer { return library.Computer{Name: "mine"} },
	}).App(t.Context(), "notes")
	if err != nil {
		t.Fatal(err)
	}
	kept := found.GetDetail().GetKeptData()
	if len(kept) != 1 || kept[0].GetWhy() != libraryv1.KeptWhy_KEPT_WHY_BEFORE_ARRIVAL {
		t.Fatalf("kept = %v", kept)
	}
	if now, before := mine.reads(mine.note()), mine.reads(filepath.Join(kept[0].GetFolder(), "data", "note.txt")); now != "written in the attic" || before != "written here" {
		t.Errorf("in use %q, kept %q", now, before)
	}
}
