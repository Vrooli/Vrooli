package appdata

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsOpenReaderAndCheckpointedSwap(t *testing.T) {
	for _, shareDelete := range []bool{false, true} {
		name := "read"
		if shareDelete {
			name = "read-write-delete"
		}
		t.Run(name, func(t *testing.T) {
			c := newComputer(t)
			s := c.desktop()
			c.must(s.ClaimDesktop("Publisher"))
			c.write(c.data("app.db"), "revision A")
			from := c.folder("revision B")
			path, err := windows.UTF16PtrFromString(c.data("app.db"))
			c.must(err)
			share := uint32(windows.FILE_SHARE_READ)
			if shareDelete {
				share |= windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE
			}
			handle, err := windows.CreateFile(path, windows.GENERIC_READ, share, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
			c.must(err)
			reader := os.NewFile(uintptr(handle), c.data("app.db"))
			defer reader.Close()
			_, err = s.Replace(t.Context(), from, Left{Release: "1.0.0-abc", Why: WhyReplaced})
			if err != nil {
				if !errors.Is(err, windows.ERROR_ACCESS_DENIED) && !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
					t.Fatal(err)
				}
				c.want(c.data("app.db"), "revision A")
				next, pending, readErr := s.unfinished()
				c.must(readErr)
				if !pending {
					t.Fatal("failed directory move lost its checkpoint")
				}
				c.want(filepath.Join(next.Places["data"].Waiting, "app.db"), "revision B")
				t.Log("original and waiting copies retained while the reader is open")
			} else {
				t.Log("filesystem permitted the move with an open reader")
			}
			buf := make([]byte, len("revision A"))
			n, readErr := reader.Read(buf)
			c.must(readErr)
			if n != len(buf) || string(buf) != "revision A" {
				t.Fatal("open reader changed revision")
			}
			c.must(reader.Close())
			// A new owner can recover using only durable state, repeatedly.
			c.must(c.desktop().finish())
			c.must(c.desktop().finish())
			c.want(c.data("app.db"), "revision B")
			c.gone(s.path(SwapFile))
			copies, err := s.Copies()
			c.must(err)
			if len(copies) != 1 {
				t.Fatalf("expected exactly one old copy, got %d", len(copies))
			}
			c.want(c.inCopy(copies[0], "app.db"), "revision A")
			c.must(s.ClaimDesktop("Publisher"))
		})
	}
}

// A real Windows directory move may fail even when the reader shared
// delete. Some Windows filesystems and emulators allow it instead. Exercise
// the observed ERROR_ACCESS_DENIED outcome independently on either one.
type openDataFolder struct {
	disk
	live string
}

func (d openDataFolder) Rename(from, to string) error {
	if from == d.live {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: windows.ERROR_ACCESS_DENIED}
	}
	return d.disk.Rename(from, to)
}

func TestWindowsDeniedSwapResumesOnceAfterClose(t *testing.T) {
	c := newComputer(t)
	s := c.desktop()
	c.must(s.ClaimDesktop("Publisher"))
	c.write(c.data("app.db"), "revision A")
	s.disk = openDataFolder{s.disk, c.data("")}
	_, err := s.Replace(t.Context(), c.folder("revision B"), Left{Release: "1.0.0-abc", Why: WhyReplaced})
	if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		t.Fatalf("lost the native reason: %v", err)
	}
	next, pending, err := s.unfinished()
	c.must(err)
	if !pending {
		t.Fatal("missing checkpoint")
	}
	for i := 0; i < 2; i++ {
		c.want(c.data("app.db"), "revision A")
		c.want(filepath.Join(next.Places["data"].Waiting, "app.db"), "revision B")
		if err := s.finish(); !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			t.Fatal("failed retry did not preserve checkpoint", err)
		}
	}
	c.must(c.desktop().finish())
	c.must(c.desktop().finish())
	c.want(c.data("app.db"), "revision B")
	c.gone(s.path(SwapFile))
	copies, err := s.Copies()
	c.must(err)
	if len(copies) != 1 || copies[0].ID() != next.Kept.ID() {
		t.Fatal("more than one copy after recovery")
	}
	c.want(c.inCopy(copies[0], "app.db"), "revision A")
	c.must(s.ClaimDesktop("Publisher"))
}
