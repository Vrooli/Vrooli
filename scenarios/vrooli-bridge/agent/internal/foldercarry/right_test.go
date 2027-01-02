package foldercarry

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/vrooli/api-core/folders"
	"github.com/vrooli/platform-go/nodestate"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
)

// largeWork is too large to travel in one round of blocks.
func largeWork(t *testing.T, folder string) (index string, d folders.Description) {
	t.Helper()
	must(t, os.MkdirAll(folder, 0o755))
	file, err := os.Create(filepath.Join(folder, "film"))
	must(t, err)
	must(t, file.Truncate(100*folders.PieceSize))
	must(t, file.Close())
	index = t.TempDir()
	d, _, err = folders.Scan(context.Background(), folder, index)
	must(t, err)
	return index, d
}

func requireEmpty(t *testing.T, what string, dirs ...string) {
	t.Helper()
	for _, dir := range dirs {
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Errorf("%s: %s still has %v", what, dir, left)
		}
	}
}

func stopped(t *testing.T, h *home, node string) folders.Report {
	t.Helper()
	got := h.wait(node, "that it stopped", state(folders.ReportRefused))
	if got.Refusal.Reason != folders.ReasonNotAllowed || got.Refusal.Detail != folders.Stopped {
		t.Fatalf("it says %+v", got.Refusal)
	}
	return got
}

// Only what was read before may travel on. The order cannot be completed, so
// it ends, and the person there still has everything.
func TestARightTakenAwayWhileAFolderLeavesEndsTheOrder(t *testing.T) {
	h, dir, limited := newHome(t), t.TempDir(), &limit{}
	c := newComputer(t, h, "n", dir, limited.on)
	folder := filepath.Join(c.FilesDir(), "job")
	index, d := largeWork(t, folder)
	h.onBlock = func() { limited.Store(true) }
	order := &channelv1.FolderCommand{Action: give, TransferId: "t1", Path: "job"}
	c.Handle(order)

	got := stopped(t, h, "n")
	_, had := h.receiver.Stage()
	if had >= d.Bytes/2 || got.Done > had {
		t.Fatalf("home has %d of %d bytes, and it says %d", had, d.Bytes, got.Done)
	}
	if _, err := os.Stat(h.to); !os.IsNotExist(err) {
		t.Fatal("an incomplete folder is in place")
	}
	requireSame(t, folder, index, d)
	eventually(t, "it keeps the order", func() bool { return c.job("t1") == nil })
	requireEmpty(t, "after the end", filepath.Join(dir, "folders"))

	// Allowed again, the same order works without a restart.
	h.mu.Lock()
	h.onBlock = nil
	h.mu.Unlock()
	limited.Store(false)
	c.Handle(order)
	eventually(t, "the files never came home", func() bool { return c.job("t1").snapshot().Given })
	requireSame(t, h.to, index, d)
}

// Nothing has to be read any more, so the folder may still arrive, also when
// home asks for it once again.
func TestAFolderHomeAlreadyHasWholeStillArrives(t *testing.T) {
	h, limited := newHome(t), &limit{}
	c := newComputer(t, h, "n", t.TempDir(), limited.on)
	_, index, d := writeWork(t, c)
	order := &channelv1.FolderCommand{Action: give, TransferId: "t1", Path: "job"}
	h.onFinish = func() { limited.Store(true); c.Handle(order) }
	c.Handle(order)
	eventually(t, "it did not arrive", func() bool { j := c.job("t1"); return j != nil && j.snapshot().Given })
	requireSame(t, h.to, index, d)
	c.Handle(order)
	time.Sleep(100 * time.Millisecond)
	for _, report := range h.said("n") {
		if report.State == folders.ReportRefused {
			t.Fatalf("it arrived, and still %+v", report.Refusal)
		}
	}
}

func TestARightTakenAwayWhileAFolderArrivesLeavesNothingOfIt(t *testing.T) {
	h, dir, limited := newHome(t), t.TempDir(), &limit{}
	from := filepath.Join(t.TempDir(), "work")
	index, d := largeWork(t, from)
	source, err := folders.OpenSource(from, index, d)
	must(t, err)
	defer source.Close()
	h.source, h.onBlock = source, func() { limited.Store(true) }
	c := newComputer(t, h, "n", dir, limited.on)
	order := &channelv1.FolderCommand{Action: take, TransferId: "t1", Path: "in/work", IfThere: "refuse", Description: d.ToProto()}
	c.Handle(order)
	stopped(t, h, "n")
	eventually(t, "it keeps the order", func() bool { return c.job("t1") == nil })
	requireEmpty(t, "after the end", filepath.Join(c.FilesDir(), "in"), filepath.Join(dir, "folders"))

	h.mu.Lock()
	h.onBlock = nil
	h.mu.Unlock()
	limited.Store(false)
	c.Handle(order)
	placed := h.wait("n", "that it is there", state(folders.ReportPlaced))
	requireSame(t, placed.Path, index, d)

	// In place is in place: saying so again takes no right.
	eventually(t, "the job did not end", func() bool { return c.job("t1").finished() })
	limited.Store(true)
	h.renew(h.to)
	c.Handle(order)
	h.wait("n", "again that it is there", state(folders.ReportPlaced))
}

// A folder that was to leave later is not read for it any more, not even
// measured.
func TestARightTakenAwayEndsAnOrderForLater(t *testing.T) {
	h, limited := newHome(t), &limit{}
	other := newComputer(t, h, "other", t.TempDir(), nil)
	c := newComputer(t, h, "n", t.TempDir(), limited.on)
	folder, index, d := writeWork(t, c)
	order := &channelv1.FolderCommand{Action: giveLater, TransferId: "t1", Path: "job", Settings: 1, LeaveAt: timestamppb.New(time.Now().Add(time.Hour)),
		Peer: &channelv1.FolderPeer{NodeId: "other", PublicKey: other.key}}
	c.Handle(order)
	eventually(t, "it never listened", c.listens)
	limited.Store(true)
	stopped(t, h, "n")
	if c.listens() || c.job("t1") != nil {
		t.Fatal("the order goes on")
	}
	requireSame(t, folder, index, d)
	limited.Store(false)
	h.renew(h.to)
	c.Handle(order)
	h.wait("n", "that it is armed again", state(folders.ReportArmed))
	eventually(t, "it never listened again", c.listens)
}

// The other computer's files are half here when the person here takes the right
// away. That computer still has them.
func TestARightTakenAwayEndsHoldingAFolderThatIsStillArriving(t *testing.T) {
	h, dir, limited := newHome(t), t.TempDir(), &limit{}
	rental := newComputer(t, h, "rental", t.TempDir(), nil)
	standby := newComputer(t, h, "standby", dir, limited.on)
	folder := filepath.Join(rental.FilesDir(), "job")
	index, d := largeWork(t, folder)
	leave := timestamppb.New(time.Now().Add(500 * time.Millisecond))
	hold := &channelv1.FolderCommand{Action: hold, TransferId: "t1", Settings: 1, LeaveAt: leave, ExpectBytes: d.Bytes, Peer: &channelv1.FolderPeer{NodeId: "rental", PublicKey: rental.key}}
	standby.Handle(hold)
	rental.Handle(&channelv1.FolderCommand{Action: giveLater, TransferId: "t1", Path: "job", Settings: 1, LeaveAt: leave, Peer: &channelv1.FolderPeer{NodeId: "standby", PublicKey: standby.key, Addresses: []string{standby.address(t)}}})
	h.turn(true)
	eventually(t, "nothing ever arrived", func() bool {
		j := standby.job("t1")
		j.mu.Lock()
		defer j.mu.Unlock()
		if j.receiver == nil {
			return false
		}
		_, done := j.receiver.Stage()
		return done > 0
	})
	limited.Store(true)
	eventually(t, "it goes on", func() bool { return standby.job("t1") == nil && !standby.listens() })
	requireEmpty(t, "after the end", filepath.Join(dir, "folders", "waiting"))
	if rental.job("t1").snapshot().Given {
		t.Fatal("the rental believes that its files are safe")
	}
	requireSame(t, folder, index, d)
	h.turn(false)
	stopped(t, h, "standby")
	eventually(t, "the files never came home", func() bool { return rental.job("t1").snapshot().Given })
	requireSame(t, h.to, index, d)
}

// By the time home hears of it, the right may have been given again.
func TestAnOldStopDoesNotEndTheNewOrder(t *testing.T) {
	h, limited := newHome(t), &limit{}
	c := newComputer(t, h, "n", t.TempDir(), limited.on)
	writeWork(t, c)
	order := &channelv1.FolderCommand{Action: giveLater, TransferId: "t1", Path: "job", Settings: 1, LeaveAt: timestamppb.New(time.Now().Add(time.Hour))}
	c.Handle(order)
	h.wait("n", "that it is armed", state(folders.ReportArmed))
	h.turn(true)
	limited.Store(true)
	eventually(t, "the order goes on", func() bool { return c.job("t1") == nil })
	limited.Store(false)
	c.Handle(order)
	h.renew(h.to)
	h.turn(false)
	h.wait("n", "that it is armed", state(folders.ReportArmed))
	time.Sleep(3 * folders.DefaultPatience.First)
	for _, report := range h.said("n") {
		if report.State == folders.ReportRefused {
			t.Fatalf("home hears %+v", report.Refusal)
		}
	}
}

// At "operate" a task's files travel through the files folder. Nothing else on
// that computer is read or written, also not through a link in that folder.
func TestWithoutFullControlOnlyTheFilesFolderIsUsed(t *testing.T) {
	h, limited := newHome(t), &limit{}
	limited.Store(true)
	c := newComputer(t, h, "n", t.TempDir(), func(cfg *Config) { cfg.FullPaths = func() bool { return !limited.Load() } })
	_, index, d := writeWork(t, c)
	private := filepath.Join(t.TempDir(), "private")
	must(t, os.MkdirAll(private, 0o755))
	write(t, filepath.Join(private, "film"))
	link := filepath.Join(c.FilesDir(), "link")
	if err := os.Symlink(private, link); err != nil {
		t.Skip(err)
	}
	later := timestamppb.New(time.Now().Add(time.Hour))
	for name, order := range map[string]*channelv1.FolderCommand{
		"give":                {Action: give, Path: private},
		"later":               {Action: giveLater, Path: private, Settings: 1, LeaveAt: later},
		"take":                {Action: take, Path: filepath.Join(private, "new"), IfThere: "refuse", Description: d.ToProto()},
		"give through a link": {Action: give, Path: "link"},
		"take through a link": {Action: take, Path: "link/new", IfThere: "refuse", Description: d.ToProto()},
	} {
		h.renew(filepath.Join(t.TempDir(), "home"))
		order.TransferId = "limited"
		c.Handle(order)
		got := h.wait("n", "a refusal", state(folders.ReportRefused))
		if got.Refusal.Reason != folders.ReasonNotAllowed || !strings.HasPrefix(got.Refusal.Detail, nodestate.LimitedHere) || c.job("limited") != nil {
			t.Errorf("%s: %+v", name, got.Refusal)
		}
	}
	if left, _ := os.ReadDir(private); len(left) != 1 {
		t.Errorf("something was put there: %v", left)
	}

	h.renew(filepath.Join(t.TempDir(), "home"))
	c.Handle(&channelv1.FolderCommand{Action: give, TransferId: "own", Path: "job"})
	eventually(t, "the task's files never came home", func() bool { return c.job("own").snapshot().Given })
	requireSame(t, h.to, index, d)
}

func TestFullControlTakenAwayEndsOnlyWhatNeedsIt(t *testing.T) {
	h, limited := newHome(t), &limit{}
	dir := t.TempDir()
	full := func(cfg *Config) { cfg.FullPaths = func() bool { return !limited.Load() } }
	c := newComputer(t, h, "n", dir, full)
	writeWork(t, c)
	elsewhere := filepath.Join(t.TempDir(), "work")
	index, d := largeWork(t, elsewhere)
	h.onBlock = func() { limited.Store(true) }
	c.Handle(&channelv1.FolderCommand{Action: giveLater, TransferId: "own", Path: "job", Settings: 1, LeaveAt: timestamppb.New(time.Now().Add(time.Hour))})
	c.Handle(&channelv1.FolderCommand{Action: give, TransferId: "full", Path: elsewhere})
	got := h.wait("n", "that it stopped", state(folders.ReportRefused))
	if !strings.HasPrefix(got.Refusal.Detail, nodestate.LimitedHere) {
		t.Errorf("it says %+v", got.Refusal)
	}
	eventually(t, "it keeps the order", func() bool { return c.job("full") == nil })
	if _, err := os.Stat(h.to); !os.IsNotExist(err) {
		t.Error("an incomplete folder is in place")
	}
	requireSame(t, elsewhere, index, d)
	if j := c.job("own"); j == nil || j.finished() {
		t.Error("the order in the files folder ended too")
	}
}
