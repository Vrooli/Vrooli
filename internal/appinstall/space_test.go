package appinstall

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/appdata"
	component "github.com/vrooli/vrooli/packages/desktop-component"
)

func TestMeasuredSpaceSeparatesPreloadedCodeAndRecovery(t *testing.T) {
	dir := t.TempDir()
	room := int64(1 << 40)
	queries := 0
	a := Apps{appsRoot: dir, free: func(string) (int64, error) { queries++; return room, nil }}
	look := appdata.Look{Locations: []appdata.Location{{Class: "data", Path: dir, Bytes: 501, Files: 2, Directories: 2}, {Class: "config", Path: dir}}}
	to := Release{ArchiveBytes: 20028190, ExpandedBytes: 43917855, Entries: 112, Included: true}
	review := func() (VolumeCost, bool, error) {
		p := Plan{Wish: Wish{Action: ActionAdd}, To: &to}
		ok, err := a.spaceFor(t.Context(), &p, look, DataCopy{})
		if err != nil {
			return VolumeCost{}, false, err
		}
		if len(p.Space) != 1 {
			t.Fatal("one volume was counted twice", p.Space)
		}
		return p.Space[0], ok, nil
	}
	cost, ok, err := review()
	must(t, err)
	_, unit, err := volumeAt(dir)
	must(t, err)
	if !ok || queries != 1 || cost.DownloadBytes != 0 || cost.ReuseBytes != to.ArchiveBytes || cost.RetainedBytes != to.ExpandedBytes ||
		cost.RecoveryBytes != 501+3*unit || cost.AllowanceBytes < to.Entries*unit || cost.ReserveBytes != roomLeft ||
		cost.PeakBytes != cost.RetainedBytes+cost.AllowanceBytes+cost.RecoveryBytes {
		t.Fatal(cost)
	}
	room = int64(cost.PeakBytes + cost.ReserveBytes)
	if _, ok, err := review(); err != nil || !ok {
		t.Fatalf("exact fit refused: %v", err)
	}
	room--
	if _, ok, err := review(); err != nil || ok {
		t.Fatalf("recovery overbooked: %v", err)
	}
	room = int64(cost.RetainedBytes + roomToFinish)
	if _, _, err := review(); err == nil {
		t.Fatal("metadata and allocation costs omitted")
	}
	room = 1 << 40
	to.Included, to.DownloadBytes = false, to.ArchiveBytes
	cost, ok, err = review()
	must(t, err)
	if !ok || cost.DownloadBytes != to.ArchiveBytes || cost.ReuseBytes != 0 {
		t.Fatal(cost)
	}
	to.ExpandedBytes, to.Entries = 0, 0
	cost, _, err = review()
	must(t, err)
	if !cost.Estimated || cost.RetainedBytes != component.MaxPackageBytes {
		t.Fatal("legacy unknown counted as zero", cost)
	}
	a.free = func(string) (int64, error) { return 0, errors.New("measurement failed") }
	if _, _, err := review(); err == nil {
		t.Fatal("unknown room allowed")
	}
	v := workVolume{unit: unit}
	if err := v.reserveCopy(appdata.Location{Bytes: math.MaxUint64, Files: 1}); err == nil {
		t.Fatal("overflow allowed")
	}
}

func TestRecoverySpaceUsesSelectedCopyAndRechecksAfterStop(t *testing.T) {
	c := newComputer(t)
	a := c.apps()
	a.bundled = true
	s := a.dataOf(app)
	must(t, s.ClaimDesktop("fixture"))
	d, err := s.DesktopDataDir()
	must(t, err)
	must(t, os.Mkdir(filepath.Join(d, "entries"), 0700))
	for _, name := range []string{"a", "b", "c"} {
		must(t, os.WriteFile(filepath.Join(d, "entries", name), []byte(name), 0600))
	}
	backup, err := s.Keep(t.Context(), appdata.Left{})
	must(t, err)
	// An unmodified receipt's logical byte count alone was insufficient.
	wanted := dataCopy(s, backup)
	_, unit, err := volumeAt(d)
	must(t, err)
	must(t, os.WriteFile(filepath.Join(d, "large"), make([]byte, 2<<20), 0600))
	look, err := s.Look(t.Context())
	must(t, err)
	plan := Plan{Wish: Wish{App: app, Action: ActionGoBack, DataCopy: wanted.ID}, Data: &DataPlan{Copies: []DataCopy{wanted}}}
	ok, err := a.spaceFor(t.Context(), &plan, look, wanted)
	must(t, err)
	if !ok || plan.Space[0].RecoveryBytes != wanted.Bytes+4*unit || plan.Space[0].AllowanceBytes < 6*appdata.MaxRecordBytes {
		t.Fatalf("copy cost %+v", plan.Space)
	}
	change := change{Apps: a, view: view{folder: a.folderOf(app)}, plan: plan}
	change.folder.owner, _, err = s.Ownership()
	must(t, err)
	must(t, change.checkRecoveryRoom(t.Context()))
	must(t, os.WriteFile(filepath.Join(wanted.Folder, "data", "extra"), []byte("new data"), 0600))
	if err := change.checkRecoveryRoom(t.Context()); !errors.Is(err, ErrPlanChanged) {
		t.Fatal("grew after approval", err)
	}
}

func TestSameSizeAndTimestampDoNotAuthorizeRemoval(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one")
	c.do(ActionAdd)
	current := c.look()
	path := filepath.Join(current.path(c), "says")
	info, err := os.Stat(path)
	must(t, err)
	before := c.plan(Wish{App: app, Action: ActionRemove})
	must(t, os.WriteFile(path, []byte("two"), info.Mode().Perm()))
	must(t, os.Chtimes(path, info.ModTime(), info.ModTime()))
	after := c.plan(before.Wish)
	if !after.NeedsPerson || before.Digest == after.Digest {
		t.Fatal("unchanged size and times authorized deletion")
	}
	if _, err := c.apps().Apply(t.Context(), before.Wish, before.Digest, nil); !errors.Is(err, ErrPlanChanged) {
		t.Fatal(err)
	}
	if c.says() != "two" {
		t.Fatal("changed app lost")
	}
	if _, err := os.Lstat(filepath.Join(c.appDir(), current.Installed.ID+checkedSuffix)); !os.IsNotExist(err) {
		t.Fatal("planning wrote a metadata cache")
	}
}

func TestRecoveryDoesNotAdoptPersonalOrForeignDesktopDirectories(t *testing.T) {
	c := newComputer(t)
	a := c.apps()
	a.bundled = true
	path := filepath.Join(c.appDir(), incomingPrefix+"notes", "journal")
	must(t, os.MkdirAll(filepath.Dir(path), 0700))
	must(t, os.WriteFile(path, []byte("mine"), 0600))
	must(t, a.Recover(t.Context()))
	if read(t, path) != "mine" {
		t.Fatal("unowned files changed")
	}
}

func TestBlockedPlanKeepsTheFullSpaceQuote(t *testing.T) {
	dir := t.TempDir()
	room := int64(95 << 20)
	a := Apps{appsRoot: dir, bundled: true, free: func(string) (int64, error) { return room, nil }}
	to := Release{ArchiveBytes: 20028190, ExpandedBytes: 43917855, Entries: 112, Included: true}
	plan := Plan{Wish: Wish{Action: ActionAdd}, To: &to}
	look := appdata.Look{Nothing: true, Locations: []appdata.Location{{Class: "data", Path: dir}, {Class: "state", Path: dir}, {Class: "config", Path: dir}}}
	ok, err := a.spaceFor(t.Context(), &plan, look, DataCopy{})
	var refusal appdata.Refusal
	if ok || !errors.As(err, &refusal) || len(plan.Space) != 1 {
		t.Fatalf("blocked without evidence: %v %v", plan.Space, err)
	}
	v := plan.Space[0]
	if v.PeakBytes <= to.ExpandedBytes || v.ReserveBytes != roomToFinish || v.FreeBytes != uint64(room) || v.Shortage() != refusal.Error() {
		t.Fatal(v, err)
	}
	for _, part := range []string{"apps", "settings", "saved data", "app state", "50 MiB reserve", "95 MiB", "try again"} {
		if !strings.Contains(refusal.Error(), part) {
			t.Fatal("missing", part, refusal)
		}
	}
	if strings.Contains(refusal.Error(), dir) || strings.Contains(refusal.Error(), v.ID) {
		t.Fatal("revealed local path or opaque key")
	}
	t.Log(refusal)
	room = int64(v.PeakBytes + v.ReserveBytes)
	plan.Space = nil
	if ok, err := a.spaceFor(t.Context(), &plan, look, DataCopy{}); !ok || err != nil || plan.Space[0].Shortage() != "" {
		t.Fatal("exact fit", err)
	}
	room--
	plan.Space = nil
	if ok, err := a.spaceFor(t.Context(), &plan, look, DataCopy{}); ok || err == nil || !strings.Contains(err.Error(), "1 B more") {
		t.Fatal("one byte short", err)
	}
	look.Nothing = false
	plan.Wish.WithoutCopy = true
	plan.Space = nil
	if ok, err := a.spaceFor(t.Context(), &plan, look, DataCopy{}); ok || err == nil || !strings.Contains(err.Error(), "1 GiB reserve") {
		t.Fatal("desktop bypassed required reserve", err)
	}
}

func TestSpaceAdviceDoesNotRoundShort(t *testing.T) {
	v := VolumeCost{Uses: []string{"data", "data"}, FreeBytes: 95 << 20, PeakBytes: (72 << 20) + 1, ReserveBytes: 50 << 20}
	expected := "Free at least 27.1 MiB more on the drive for saved data, then try again. This change needs 122.1 MiB free, including a 50 MiB reserve. Available space is 95 MiB."
	if v.Shortage() != expected {
		t.Fatal(v.Shortage())
	}
	if admissionSize((95<<20)-1, false) != "94.9 MiB" || admissionSize(math.MaxUint64, true) != "17179869184 GiB" {
		t.Fatal("unsafe display rounding")
	}
}

func TestSmallShortageAboveAGiBUsesComparableUnits(t *testing.T) {
	v := VolumeCost{Uses: []string{"apps"}, Drive: "C:", PeakBytes: 7 << 18, ReserveBytes: 1 << 30, FreeBytes: 1 << 30}
	for _, part := range []string{"1.8 MiB more on C:", "1025.75 MiB free", "1024 MiB."} {
		if !strings.Contains(v.Shortage(), part) {
			t.Fatalf("missing %q in %q", part, v.Shortage())
		}
	}
	v.PeakBytes = 1
	if got := v.Shortage(); !strings.Contains(got, "1 B more") || !strings.Contains(got, "1024.000001 MiB free") {
		t.Fatal(got)
	}
}

func TestDriveLabelIsOnlyALocalLetter(t *testing.T) {
	for _, v := range []string{"", "1:", "C", "D:/path", `\\server\share`, `\\?\Volume{private}`, "Ω:"} {
		if driveLetter(v) != "" {
			t.Fatal("revealed a private or ambiguous label")
		}
	}
	v := VolumeCost{Drive: "d:", Uses: []string{"apps"}, PeakBytes: 1, ReserveBytes: roomToFinish}
	if !strings.Contains(v.Shortage(), "D: (apps)") {
		t.Fatal(v.Shortage())
	}
}
