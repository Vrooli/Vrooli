package foldercarry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/api-core/folders"

	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
)

// The agent had ended while a folder took the place of a person's, and somebody
// put something else there since. Told to let go, it says where the first one is.
func TestAFolderThatCannotGoBackIsNamedWhenItLetsGo(t *testing.T) {
	h := newHome(t)
	from := filepath.Join(t.TempDir(), "work")
	index, d := largeWork(t, from)
	source, err := folders.OpenSource(from, index, d)
	must(t, err)
	defer source.Close()
	h.source = source
	h.turn(true) // It stays on its way.
	c := newComputer(t, h, "n", t.TempDir(), nil)
	place := filepath.Join(c.FilesDir(), "work")
	aside := filepath.Join(c.FilesDir(), "replaced-t1")
	order := func(action channelv1.FolderAction, id, path string) {
		c.Handle(&channelv1.FolderCommand{Action: action, TransferId: id, Path: path, IfThere: "replace", Description: d.ToProto()})
	}
	for id, path := range map[string]string{"t1": "work", "t2": "other"} {
		order(take, id, path)
		stage := folders.StageDir(id, filepath.Join(c.FilesDir(), path))
		eventually(t, "it never started", func() bool { _, err := os.Stat(stage); return err == nil })
	}
	must(t, os.MkdirAll(aside, 0o755))
	write(t, filepath.Join(aside, "theirs"))
	must(t, os.MkdirAll(place, 0o755))
	write(t, filepath.Join(place, "new work"))

	h.turn(false)
	order(forget, "t1", "")
	first := h.wait("n", "that it let go", state(folders.ReportForgotten))
	if first.Refusal == nil || first.Refusal.Reason != folders.ReasonCannotWrite || !strings.Contains(first.Refusal.Detail, aside) {
		t.Fatalf("it does not say where the folder is: %+v", first.Refusal)
	}
	for _, kept := range []string{filepath.Join(aside, "theirs"), filepath.Join(place, "new work")} {
		if _, err := os.Stat(kept); err != nil {
			t.Error(err)
		}
	}

	// Letting go of one that left nothing behind says no more than that.
	h.renew(h.to)
	order(forget, "t2", "")
	if plain := h.wait("n", "that it let go of the other", state(folders.ReportForgotten)); plain.Refusal != nil {
		t.Errorf("it says %+v", plain.Refusal)
	}
}
