package wiring

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
)

func TestKeysAreOnlyAddedAndTheFileIsGoneAfterwards(t *testing.T) {
	folder := t.TempDir()
	const script = `
folder=$1; shift
echo "$*" >>"$folder/asked"
cat >"$folder/words"
while [ $# -gt 0 ]; do [ "$1" = --input ] && { cat "$2" >"$folder/file"; printf %s "$2" >"$folder/path"; }; shift; done
echo '{"restored":1,"kept":["vrooli/mail:key"]}'`
	testutil.Swap(t, &doors.Command, func(ctx context.Context, name string, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "sh", append([]string{"-c", script, "fake", folder, name}, args...)...)
	})
	kept, err := putKeys(t.Context(), []byte("locked"), "made-up-words")
	if err != nil || !slices.Equal(kept, []string{"vrooli/mail:key"}) {
		t.Fatalf("%v, %v", kept, err)
	}
	read := func(name string) string {
		data, _ := os.ReadFile(filepath.Join(folder, name))
		return string(data)
	}
	if got := read("asked"); !strings.HasPrefix(got, "vrooli credentials recovery restore --only-missing --input ") || strings.Contains(got, "made-up-words") {
		t.Errorf("asked = %q", got)
	}
	if read("words") != "made-up-words" || read("file") != "locked" {
		t.Errorf("given %q and %q", read("words"), read("file"))
	}
	if _, err := os.Stat(filepath.Dir(read("path"))); !os.IsNotExist(err) {
		t.Errorf("the file is left behind in %s", filepath.Dir(read("path")))
	}
}

func TestAnOlderVrooliIsSaidAndNeverAskedThePlainWay(t *testing.T) {
	asked := filepath.Join(t.TempDir(), "asked")
	testutil.Swap(t, &doors.Command, func(ctx context.Context, name string, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "sh", "-c", `echo "$0 $*" >>"`+asked+`"; echo "Runtime error: unknown option: --record" >&2; exit 1`, name)
	})
	if _, _, err := (keyFile{}).Write(t.Context(), "made-up-words", "a.recovery"); !errors.Is(err, setup.ErrOldVrooli) {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(asked); strings.Count(string(got), "\n") != 1 {
		t.Errorf("asked again = %q", got)
	}
}

func TestOnlyItsOwnLeftoversAreCleared(t *testing.T) {
	temp, outside := t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", temp)
	old := time.Now().Add(-time.Hour)
	folder := func(path string) string {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "keys"), []byte("locked"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
		return path
	}
	left := folder(filepath.Join(temp, keyFolder+"left"))
	young := folder(filepath.Join(temp, keyFolder+"young"))
	other := folder(filepath.Join(temp, "somebody-else"))
	kept := folder(filepath.Join(outside, "kept"))
	if err := os.Chtimes(young, time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(kept, filepath.Join(temp, keyFolder+"link")); err != nil {
		t.Fatal(err)
	}
	clearLeftovers(sheetTime)
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Error("the leftover is still there")
	}
	for _, path := range []string{young, other, filepath.Join(kept, "keys")} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s is gone", path)
		}
	}
}
