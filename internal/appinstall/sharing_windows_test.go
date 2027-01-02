package appinstall

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
	"golang.org/x/sys/windows"
)

func holdReader(t *testing.T, path string, shareDelete bool) *os.File {
	t.Helper()
	native, err := windows.UTF16PtrFromString(path)
	must(t, err)
	share := uint32(windows.FILE_SHARE_READ)
	if shareDelete {
		share |= windows.FILE_SHARE_DELETE | windows.FILE_SHARE_WRITE
	}
	h, err := windows.CreateFile(native, windows.GENERIC_READ, share, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	must(t, err)
	file := os.NewFile(uintptr(h), path)
	t.Cleanup(func() { file.Close() })
	return file
}

func TestWindowsReaderAndCurrentRelease(t *testing.T) {
	f := folder{app: "alpha", dir: t.TempDir()}
	path := filepath.Join(f.dir, repocontract.AppPointerFile)
	must(t, f.writePointer("rA", ""))
	a := read(t, path)
	one := holdReader(t, path, false)
	err := f.writePointer("rB", "rA")
	if err == nil || read(t, path) != a {
		t.Fatal("replacement changed the active release while delete sharing was denied", err)
	}
	if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		t.Fatal(err)
	}
	t.Logf("reader denies delete: %v", err)
	must(t, one.Close())
	must(t, f.writePointer("rB", "rA"))
	t.Log("close and retry: replacement succeeded")
	b := read(t, path)
	two := holdReader(t, path, true)
	// MoveFileEx behavior is filesystem-dependent, including with
	// FILE_SHARE_DELETE. A denied replacement must leave the same
	// generation current, and a retry may proceed after the reader closes.
	err = f.writePointer("rC", "rB")
	if err != nil {
		if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			t.Fatal(err)
		}
		if read(t, path) != b {
			t.Fatal("denied replacement lost the active release")
		}
		t.Logf("share-delete did not allow replacement in this environment: %v", err)
	}
	buf := make([]byte, len(b))
	n, readErr := two.Read(buf)
	must(t, readErr)
	if n != len(b) || string(buf) != b {
		t.Fatal("original reader lost its release")
	}
	if err != nil {
		must(t, two.Close())
		must(t, f.writePointer("rC", "rB"))
		t.Log("reader closed before retry")
	} else {
		t.Log("replacement while shared reader was open succeeded")
	}
	now, found, err := f.pointer()
	must(t, err)
	if !found || now.Current != "rC" || now.Previous != "rB" {
		t.Fatal(now)
	}
	t.Log("current rC, previous rB, old reader rB")
}

func TestWindowsSharingErrorRetainsNativeReason(t *testing.T) {
	for _, v := range []error{windows.ERROR_SHARING_VIOLATION, windows.ERROR_LOCK_VIOLATION} {
		err := retryWhenClosed(&os.PathError{Op: "replace", Path: "private file", Err: v})
		if !errors.Is(err, v) || !strings.Contains(err.Error(), "try again") || strings.Contains(err.Error(), "private file") {
			t.Fatal(err)
		}
	}
	if retryWhenClosed(windows.ERROR_ACCESS_DENIED) != windows.ERROR_ACCESS_DENIED {
		t.Fatal("access denial mislabeled as a lock")
	}
	denied := &os.LinkError{Op: "rename", Old: "private source", New: "private destination", Err: windows.ERROR_ACCESS_DENIED}
	err := retryWhenClosed(errors.Join(errors.New("recovery"), denied))
	if !errors.Is(err, windows.ERROR_ACCESS_DENIED) || !strings.Contains(err.Error(), "write access") || !strings.Contains(err.Error(), "try again") || strings.Contains(err.Error(), "private") {
		t.Fatal("denied folder swap lost the cause or lacked a safe recovery action", err)
	}
}

func TestWindowsVolumeUsesTheContainingMount(t *testing.T) {
	dir := t.TempDir()
	id, unit, err := volumeAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	other, cluster, err := volumeAt(filepath.Join(dir, "missing", "child"))
	if err != nil || other != id || cluster != unit || unit == 0 {
		t.Fatalf("volume identity or allocation unit mismatch: %v", err)
	}
	t.Logf("allocation unit=%d", unit)
}
