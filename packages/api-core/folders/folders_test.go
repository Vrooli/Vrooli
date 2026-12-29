package folders

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// makeFolder builds a folder with the shapes that tend to break copies: many
// tiny files, a file across several pieces, empty files and directories,
// links, a program, a read-only file inside a read-only directory.
func makeFolder(t *testing.T, small, bigBytes int) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "work")
	random := rand.NewChaCha8([32]byte{1})
	write := func(name string, size int, mode fs.FileMode) {
		t.Helper()
		full := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		data := make([]byte, size)
		_, _ = random.Read(data)
		if err := os.WriteFile(full, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(full, mode); err != nil {
			t.Fatal(err)
		}
	}
	for i := range small {
		write(fmt.Sprintf("small/%03d/file-%05d.txt", i%37, i), i%700, 0o644)
	}
	write("big.bin", bigBytes, 0o640)
	write("bin/run me.sh", 40, 0o755)
	write("notes/grüße – 你好.md", 12, 0o600)
	write("locked/kept.txt", 9, 0o400)
	if err := os.MkdirAll(filepath.Join(dir, "empty/inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		for name, target := range map[string]string{"bin/latest": "run me.sh", "up": "notes/../notes", "notes/back": "../bin"} {
			if name == "up" {
				continue // Refused by CheckLink; covered by its own test.
			}
			if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.Chmod(filepath.Join(dir, "locked"), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, "locked"), 0o700) })
	return dir
}

func scan(t *testing.T, folder string) (string, Description) {
	t.Helper()
	work := t.TempDir()
	d, left, err := Scan(context.Background(), folder, work)
	if err != nil {
		t.Fatal(err)
	}
	if left.Count != 0 {
		t.Fatalf("left out %+v", left)
	}
	return work, d
}

func requireSame(t *testing.T, folder, work string, d Description) {
	t.Helper()
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(folder, "locked"), 0o700) })
	differences, err := Compare(context.Background(), folder, work, d)
	if err != nil || len(differences) > 0 {
		t.Fatalf("differences %+v, error %v", differences, err)
	}
	stray, _ := filepath.Glob(filepath.Join(filepath.Dir(folder), stagePrefix+"*"))
	if len(stray) > 0 {
		t.Fatalf("left behind %v", stray)
	}
}

// oneDesk serves a single transfer in both directions.
type oneDesk struct {
	source *Source
	to     Destination
	rooms  *Rooms

	mu       sync.Mutex
	receiver *Receiver
}

func (d *oneDesk) Source(context.Context, string, string) (*Source, error) { return d.source, nil }
func (d *oneDesk) Offered(context.Context, string, string) (Offer, error) {
	return Offer{Description: d.source.Description()}, nil
}
func (d *oneDesk) Open(_ context.Context, _, id string, offer Offer) (Progress, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.receiver == nil {
		receiver, err := OpenReceiver(id, offer.Description, d.to, d.rooms)
		if err != nil {
			return Progress{}, err
		}
		d.receiver = receiver
	}
	return d.receiver.Answer()
}
func (d *oneDesk) Receiver(context.Context, string, string) (*Receiver, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.receiver == nil {
		return nil, refuse(ReasonNotKnown, "nothing was offered")
	}
	return d.receiver, nil
}
func (d *oneDesk) Finish(ctx context.Context, caller, id string) (Progress, error) {
	receiver, err := d.Receiver(ctx, caller, id)
	if err != nil {
		return Progress{}, err
	}
	receiver.FinishSoon(context.Background())
	return receiver.Answer()
}
func (d *oneDesk) Progress(ctx context.Context, caller, id string) (Progress, error) {
	receiver, err := d.Receiver(ctx, caller, id)
	if err != nil {
		return Progress{}, err
	}
	return receiver.Answer()
}
func (d *oneDesk) Report(context.Context, string, string, Report) error { return nil }

// badLine loses some requests, loses some answers, and damages some bytes in
// both directions.
type badLine struct {
	n       atomic.Int64
	lose    int64
	damage  int64
	damaged atomic.Int64
	lost    atomic.Int64
}

func (b *badLine) RoundTrip(r *http.Request) (*http.Response, error) {
	n := b.n.Add(1)
	if b.lose > 0 && n%b.lose == 0 {
		b.lost.Add(1)
		return nil, errors.New("connection dropped")
	}
	hurt := b.damage > 0 && n%b.damage == 0
	if hurt && r.Method == http.MethodPut {
		data, _ := io.ReadAll(r.Body)
		if len(data) > 0 {
			data[len(data)/2] ^= 0x20
			b.damaged.Add(1)
		}
		r = r.Clone(r.Context())
		r.Body = io.NopCloser(bytes.NewReader(data))
	}
	response, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	if b.lose > 0 && n%b.lose == b.lose/2 {
		response.Body.Close()
		b.lost.Add(1)
		return nil, errors.New("answer lost")
	}
	if hurt && r.Method == http.MethodGet && response.Header.Get(blockHashHeader) != "" {
		data, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if len(data) > 0 {
			data[0] ^= 1
			b.damaged.Add(1)
		}
		response.Body = io.NopCloser(bytes.NewReader(data))
	}
	return response, nil
}

var quick = Patience{First: time.Millisecond, Most: 5 * time.Millisecond, GiveUp: 5 * time.Second}

func connect(t *testing.T, desk Desk, line http.RoundTripper) *Client {
	t.Helper()
	server := httptest.NewServer(Handler("/f/", desk, func(r *http.Request) (string, error) {
		if r.Header.Get("X-Test-Caller") == "" {
			return "", errors.New("no caller")
		}
		return r.Header.Get("X-Test-Caller"), nil
	}))
	t.Cleanup(server.Close)
	return &Client{Base: server.URL + "/f/", HTTP: &http.Client{Transport: line},
		Authorize: func(r *http.Request) { r.Header.Set("X-Test-Caller", "a") }}
}

func TestAFolderSurvivesABadLineInBothDirections(t *testing.T) {
	folder := makeFolder(t, 1500, 5*PieceSize+123)
	work, d := scan(t, folder)
	source, err := OpenSource(folder, work, d)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()

	t.Run("pull", func(t *testing.T) {
		to := filepath.Join(t.TempDir(), "deep", "there")
		line := &badLine{lose: 4, damage: 3}
		receiver, err := OpenReceiver("one", d, Destination{Path: to}, &Rooms{})
		if err != nil {
			t.Fatal(err)
		}
		if err := connect(t, &oneDesk{source: source}, line).Pull(context.Background(), "one", receiver, quick, nil); err != nil {
			t.Fatal(err)
		}
		if err := receiver.Discard(); err != nil {
			t.Fatal(err)
		}
		requireSame(t, to, work, d)
		if line.lost.Load() == 0 || line.damaged.Load() == 0 {
			t.Fatalf("the line was not bad: lost %d, damaged %d", line.lost.Load(), line.damaged.Load())
		}
	})
	t.Run("push", func(t *testing.T) {
		to := filepath.Join(t.TempDir(), "there")
		line := &badLine{lose: 4, damage: 3}
		desk := &oneDesk{to: Destination{Path: to}, rooms: &Rooms{}}
		if err := connect(t, desk, line).Push(context.Background(), "two", source, Offer{Description: d}, quick, nil); err != nil {
			t.Fatal(err)
		}
		if err := desk.receiver.Discard(); err != nil {
			t.Fatal(err)
		}
		requireSame(t, to, work, d)
		if line.lost.Load() == 0 || line.damaged.Load() == 0 {
			t.Fatalf("the line was not bad: lost %d, damaged %d", line.lost.Load(), line.damaged.Load())
		}
	})
}

// fill moves blocks by hand until limit content pieces have arrived.
func fill(t *testing.T, from *Source, into *Receiver, limit int64) {
	t.Helper()
	for {
		part, want := into.Wanted(1)
		if len(want) == 0 || part == PartContent && want[0] >= limit {
			return
		}
		data, err := from.Read(part, want[0])
		if err != nil {
			t.Fatal(err)
		}
		if err := into.Put(part, want[0], data); err != nil {
			t.Fatal(err)
		}
	}
}

func TestARestartContinuesFromWhatIsOnDisk(t *testing.T) {
	folder := makeFolder(t, 20, 6*PieceSize)
	work, d := scan(t, folder)
	source, err := OpenSource(folder, work, d)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	to := Destination{Path: filepath.Join(t.TempDir(), "there")}
	first, err := OpenReceiver("r", d, to, &Rooms{})
	if err != nil {
		t.Fatal(err)
	}
	fill(t, source, first, 4)
	first.Close()

	again, err := OpenReceiver("r", d, to, &Rooms{})
	if err != nil {
		t.Fatal(err)
	}
	if part, want := again.Wanted(100); part != PartContent || int64(len(want)) != d.Pieces()-4 || want[0] != 4 {
		t.Fatalf("asked for %s %v of %d pieces", part, want, d.Pieces())
	}
	if _, err := os.Lstat(to.Path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("something is visible before the folder is complete")
	}

	// What the disk lost after a power cut is noticed and asked for again.
	file, err := os.OpenFile(filepath.Join(again.dir, filesDir, "big.bin"), os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteAt(make([]byte, 512), PieceSize+7); err != nil {
		t.Fatal(err)
	}
	file.Close()
	fill(t, source, again, d.Pieces())
	if err := again.Finish(context.Background()); ReasonOf(err) != ReasonNotReady {
		t.Fatalf("damage on disk was not noticed: %v", err)
	}
	fill(t, source, again, d.Pieces())
	if err := again.Finish(context.Background()); err != nil {
		t.Fatal(err)
	}
	again.Close()

	// The sender may never have heard that it was placed.
	repeated, err := OpenReceiver("r", d, to, &Rooms{})
	if err != nil {
		t.Fatal(err)
	}
	if repeated.Placed() != to.Path {
		t.Fatalf("placed at %q", repeated.Placed())
	}
	if err := repeated.Discard(); err != nil {
		t.Fatal(err)
	}
	requireSame(t, to.Path, work, d)
}

func TestTheDestinationIsNeverOverwrittenBySurprise(t *testing.T) {
	folder := makeFolder(t, 3, 100)
	work, d := scan(t, folder)
	source, err := OpenSource(folder, work, d)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	occupied := func(t *testing.T) string {
		to := filepath.Join(t.TempDir(), "there")
		if err := os.MkdirAll(to, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(to, "mine"), []byte("mine"), 0o600); err != nil {
			t.Fatal(err)
		}
		return to
	}
	carry := func(t *testing.T, to Destination) string {
		receiver, err := OpenReceiver("x", d, to, &Rooms{})
		if err != nil {
			t.Fatal(err)
		}
		fill(t, source, receiver, d.Pieces())
		if err := receiver.Finish(context.Background()); err != nil {
			t.Fatal(err)
		}
		placed := receiver.Placed()
		if err := receiver.Discard(); err != nil {
			t.Fatal(err)
		}
		requireSame(t, placed, work, d)
		return placed
	}
	t.Run("refuse", func(t *testing.T) {
		if _, err := OpenReceiver("x", d, Destination{Path: occupied(t)}, &Rooms{}); ReasonOf(err) != ReasonAlreadyThere {
			t.Fatal(err)
		}
	})
	t.Run("keep both", func(t *testing.T) {
		to := occupied(t)
		if placed := carry(t, Destination{Path: to, IfThere: IfThereKeepBoth}); placed != to+" (2)" {
			t.Fatalf("placed at %s", placed)
		}
		if data, _ := os.ReadFile(filepath.Join(to, "mine")); string(data) != "mine" {
			t.Fatal("the folder that was there changed")
		}
	})
	t.Run("replace", func(t *testing.T) {
		to := occupied(t)
		if placed := carry(t, Destination{Path: to, IfThere: IfThereReplace}); placed != to {
			t.Fatalf("placed at %s", placed)
		}
	})
	t.Run("empty folder is free", func(t *testing.T) {
		to := filepath.Join(t.TempDir(), "there")
		if err := os.Mkdir(to, 0o755); err != nil {
			t.Fatal(err)
		}
		carry(t, Destination{Path: to})
	})
}

func TestNoRoomIsSaidBeforeAnythingIsSent(t *testing.T) {
	folder := makeFolder(t, 3, 3*PieceSize)
	_, d := scan(t, folder)
	rooms := &Rooms{Free: func(string) (int64, string, error) { return Spare + d.Need()*3/2, "disk", nil }}
	parent := t.TempDir()
	first, err := OpenReceiver("a", d, Destination{Path: filepath.Join(parent, "a")}, rooms)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenReceiver("b", d, Destination{Path: filepath.Join(parent, "b")}, rooms); ReasonOf(err) != ReasonNoRoom {
		t.Fatalf("two folders were promised the same space: %v", err)
	}
	if entries, _ := os.ReadDir(parent); len(entries) != 1 {
		t.Fatalf("a refused folder left something behind: %v", entries)
	}
	if err := first.Discard(); err != nil {
		t.Fatal(err)
	}
	second, err := OpenReceiver("b", d, Destination{Path: filepath.Join(parent, "b")}, rooms)
	if err != nil {
		t.Fatalf("space was not given back: %v", err)
	}
	_ = second.Discard()
}

func TestAChangedSourceIsNotSent(t *testing.T) {
	folder := makeFolder(t, 3, 2*PieceSize)
	work, d := scan(t, folder)
	source, err := OpenSource(folder, work, d)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	if err := os.WriteFile(filepath.Join(folder, "big.bin"), bytes.Repeat([]byte("x"), 2*PieceSize), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := source.Read(PartContent, 0); ReasonOf(err) != ReasonChanged || !Final(err) {
		t.Fatalf("got %v", err)
	}
}

func TestLinksThatLeaveAreReportedNotFollowed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("making links needs a permission Windows does not give by default")
	}
	folder := makeFolder(t, 1, 1)
	for name, target := range map[string]string{"etc": "/etc", "out": "../../secret", "bin/sly": "../small/../../x"} {
		if err := os.Symlink(target, filepath.Join(folder, name)); err != nil {
			t.Fatal(err)
		}
	}
	_, left, err := Scan(context.Background(), folder, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if left.Count != 3 {
		t.Fatalf("left out %+v", left)
	}
}

func TestPathRulesOfEveryPlatform(t *testing.T) {
	everywhere := []string{"", ".", "..", "../x", "a/../../x", "/etc/passwd", "a//b", "a/./b", "a/", "a\x00b", "a/..", "\xff"}
	onlyWindows := []string{`..\x`, `a\b`, `C:\x`, "C:x", "c:/x", "file.txt:stream", "NUL", "a/con.txt", "COM1", "lpt¹", "aux .txt", "CONOUT$", "dot.", "space ", "a?b", "a\x01b", `\\server\share`}
	fine := []string{"a", "a/b.txt", "..a", "a..b", "...x", "console", "com10", "grüße/你好", ".hidden", strings.Repeat("n", 255)}
	for _, goos := range []string{"linux", "darwin", "windows"} {
		for _, name := range everywhere {
			if err := CheckPath(goos, name); !Final(err) {
				t.Errorf("%s accepted %q", goos, name)
			}
		}
		for _, name := range onlyWindows {
			if err := CheckPath(goos, name); (err != nil) != (goos == "windows") {
				t.Errorf("%s said %v about %q", goos, err, name)
			}
		}
		for _, name := range fine {
			if err := CheckPath(goos, name); err != nil {
				t.Errorf("%s refused %q: %v", goos, name, err)
			}
		}
		for _, link := range [][2]string{{"l", "/etc"}, {"l", ".."}, {"a/l", "../../x"}, {"a/l", "b/../../x"}, {"l", "a/../b"}, {"l", ""}} {
			if err := CheckLink(goos, link[0], link[1]); ReasonOf(err) != ReasonLinkRefused {
				t.Errorf("%s accepted the link %v", goos, link)
			}
		}
		for _, link := range [][2]string{{"l", "a"}, {"a/l", "../b"}, {"a/b/l", "../../c/d"}, {"l", "./a"}} {
			if err := CheckLink(goos, link[0], link[1]); err != nil {
				t.Errorf("%s refused the link %v: %v", goos, link, err)
			}
		}
	}
	for _, target := range []string{`..\..\x`, `C:\x`, "C:x"} {
		if err := CheckLink("windows", "a/l", target); err == nil {
			t.Errorf("windows accepted a link to %q", target)
		}
	}
}

// A sender that ignores every rule still cannot write outside the folder or
// list the same place twice.
func TestAHostileManifestIsRefusedBeforeAnyContent(t *testing.T) {
	hash := strings.Repeat("0", 64)
	file := func(name string) string { return fmt.Sprintf(`{"p":%q,"k":"f","h":%q}`, name, hash) }
	dir := func(name string) string { return fmt.Sprintf(`{"p":%q,"k":"d","m":493}`, name) }
	link := func(name, to string) string { return fmt.Sprintf(`{"p":%q,"k":"l","t":%q}`, name, to) }
	for name, lines := range map[string][]string{
		"climbs out":         {file("../escaped")},
		"full path":          {file("/tmp/escaped")},
		"through a link":     {link("a", "."), file("a/escaped")},
		"link leaves":        {link("a", "../..")},
		"link through link":  {dir("a"), link("a/b", "../c/../../escaped")},
		"unlisted directory": {file("a/b")},
		"twice":              {file("a"), file("a")},
		"out of order":       {file("b"), file("a")},
		"unknown field":      {`{"p":"a","k":"f","h":"` + hash + `","setuid":true}`},
		"unknown kind":       {`{"p":"a","k":"device"}`},
		"negative size":      {`{"p":"a","k":"f","s":-5,"h":"` + hash + `"}`},
	} {
		t.Run(name, func(t *testing.T) {
			work := t.TempDir()
			manifest, err := newHashedFile(filepath.Join(work, manifestName))
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintln(manifest, strings.Join(lines, "\n"))
			d := Description{PieceSize: PieceSize}
			for _, line := range lines {
				switch {
				case strings.Contains(line, `"k":"d"`):
					d.Dirs++
				case strings.Contains(line, `"k":"l"`):
					d.Links++
				default:
					d.Files++
				}
			}
			if d.ManifestSHA256, d.ManifestBytes, err = manifest.finish(); err != nil {
				t.Fatal(err)
			}
			manifest.close()
			d.PiecesSHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
			d.Contents = d.PiecesSHA256
			data, err := os.ReadFile(filepath.Join(work, manifestName))
			if err != nil {
				t.Fatal(err)
			}
			parent := t.TempDir()
			receiver, err := OpenReceiver("h", d, Destination{Path: filepath.Join(parent, "in", "there")}, &Rooms{})
			if err != nil {
				t.Fatal(err)
			}
			if err := receiver.Put(PartManifest, 0, data); !Final(err) {
				t.Fatalf("accepted: %v", err)
			}
			_ = receiver.Discard()
			if entries, _ := os.ReadDir(filepath.Join(parent, "in")); len(entries) != 0 {
				t.Fatalf("something was written: %v", entries)
			}
			if entries, _ := os.ReadDir(parent); len(entries) != 1 {
				t.Fatalf("something escaped: %v", entries)
			}
		})
	}
}

func TestAnEmptyFolderIsStillAFolder(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "empty")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	work, d := scan(t, folder)
	to := filepath.Join(t.TempDir(), "there")
	receiver, err := OpenReceiver("e", d, Destination{Path: to}, &Rooms{})
	if err != nil {
		t.Fatal(err)
	}
	if err := receiver.Finish(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := receiver.Discard(); err != nil {
		t.Fatal(err)
	}
	requireSame(t, to, work, d)
}

func TestAStrangerIsNotServed(t *testing.T) {
	client := connect(t, &oneDesk{}, http.DefaultTransport)
	client.Authorize = nil
	if err := client.Hello(context.Background()); err == nil {
		t.Fatal("a caller without proof was answered")
	}
}

// Cancelling while the files are being read back must not leave a folder that
// looks finished.
func TestCancellingDuringTheCheckPlacesNothingUnchecked(t *testing.T) {
	folder := makeFolder(t, 400, 3*PieceSize)
	work, d := scan(t, folder)
	source, err := OpenSource(folder, work, d)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	for round := range 25 {
		to := filepath.Join(t.TempDir(), "there")
		receiver, err := OpenReceiver("c", d, Destination{Path: to}, &Rooms{})
		if err != nil {
			t.Fatal(err)
		}
		fill(t, source, receiver, d.Pieces())
		damaged, err := os.OpenFile(filepath.Join(receiver.dir, filesDir, "big.bin"), os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = damaged.WriteAt([]byte("damaged"), 100)
		damaged.Close()
		receiver.FinishSoon(context.Background())
		time.Sleep(time.Duration(round) * 100 * time.Microsecond)
		if err := receiver.Discard(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(to); !errors.Is(err, fs.ErrNotExist) {
			t.Fatal("a damaged folder was placed")
		}
		if err := receiver.Put(PartContent, 0, make([]byte, PieceSize)); err == nil {
			t.Fatal("a closed receiver took a block")
		}
	}
}

// One folder may be read while another is still arriving inside it.
func TestAHalfArrivedFolderIsNobodysFile(t *testing.T) {
	folder := makeFolder(t, 5, 100)
	work, before := scan(t, folder)
	size, err := Measure(t.Context(), folder)
	if err != nil || size != before.Bytes {
		t.Fatalf("measured %d, holds %d, %v", size, before.Bytes, err)
	}
	arriving, err := OpenReceiver("in", before, Destination{Path: filepath.Join(folder, "new")}, &Rooms{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = arriving.Discard() }()
	_, after := scan(t, folder)
	if after.Digest() != before.Digest() {
		t.Fatal("it was taken for a file of the folder")
	}
	differences, err := Compare(t.Context(), folder, work, before)
	if err != nil || len(differences) > 0 {
		t.Fatalf("%+v, %v", differences, err)
	}
	if again, err := Measure(t.Context(), folder); err != nil || again != size {
		t.Fatalf("measured %d, %v", again, err)
	}
}

// A folder written back from a copy loses exactly what a scan leaves out.
func TestPruneRemovesOnlyWhatAScanLeavesOut(t *testing.T) {
	folder := makeFolder(t, 5, 100)
	_, before := scan(t, folder)
	if err := os.Symlink(t.TempDir(), filepath.Join(folder, "way-out")); err != nil {
		t.Skip("no links on this computer")
	}
	if err := Prune(folder); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(folder, "way-out")); err == nil {
		t.Fatal("the way out is still there")
	}
	if _, after := scan(t, folder); after.Digest() != before.Digest() {
		t.Fatal("it removed something else too")
	}
}

// A home computer may not keep what a rented one knows about a file, and the
// files are the same all the same.
func TestTheSameFilesHaveTheSameContentsOnEveryDisk(t *testing.T) {
	folder := t.TempDir()
	file := filepath.Join(folder, "run.sh")
	write := func(text string, mode os.FileMode, at time.Time) Description {
		t.Helper()
		if err := errors.Join(os.WriteFile(file, []byte(text), 0o600), os.Chmod(file, mode), os.Chtimes(file, at, at)); err != nil {
			t.Fatal(err)
		}
		d, _, err := Scan(context.Background(), folder, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	here := write("echo hi", 0o755, time.Unix(1_000_000_001, 5))
	there := write("echo hi", 0o600, time.Unix(1_000_000_002, 0))
	if here.Contents != there.Contents || here.Digest() == there.Digest() {
		t.Fatalf("contents %s and %s, digests %s and %s", here.Contents, there.Contents, here.Digest(), there.Digest())
	}
	if other := write("echo ho", 0o600, time.Unix(1_000_000_002, 0)); other.Contents == there.Contents {
		t.Fatal("another text has the same contents")
	}
	if err := os.Rename(file, filepath.Join(folder, "walk.sh")); err != nil {
		t.Fatal(err)
	}
	if moved, _, err := Scan(context.Background(), folder, t.TempDir()); err != nil || moved.Contents == here.Contents {
		t.Fatalf("another name has the same contents (%v)", err)
	}
}
