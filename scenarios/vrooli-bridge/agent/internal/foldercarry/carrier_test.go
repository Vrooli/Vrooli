package foldercarry

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/vrooli/api-core/folders"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"

	"vrooli-bridge/agent/internal/nodecred"
)

const (
	give      = channelv1.FolderAction_FOLDER_ACTION_GIVE
	giveLater = channelv1.FolderAction_FOLDER_ACTION_GIVE_LATER
	hold      = channelv1.FolderAction_FOLDER_ACTION_HOLD
	take      = channelv1.FolderAction_FOLDER_ACTION_TAKE
	forget    = channelv1.FolderAction_FOLDER_ACTION_FORGET
	remove    = channelv1.FolderAction_FOLDER_ACTION_REMOVE
)

// home stands in for the control plane. Switched off, it answers nobody.
type home struct {
	t      *testing.T
	server *httptest.Server
	source *folders.Source
	to     string

	mu       sync.Mutex
	off      bool
	receiver *folders.Receiver
	onBlock  func()                      // called when a part of a folder's contents travels
	onFinish func()                      // called once everything is here
	reports  map[string][]folders.Report // by node
}

func newHome(t *testing.T) *home {
	h := &home{t: t, reports: map[string][]folders.Report{}, to: filepath.Join(t.TempDir(), "home")}
	handler := folders.Handler(Route, h, func(r *http.Request) (string, error) { return r.Header.Get(nodecred.HeaderNode), nil })
	h.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		off, onBlock := h.off, h.onBlock
		h.mu.Unlock()
		if onBlock != nil && strings.Contains(r.URL.Path, "/"+string(folders.PartContent)+"/") {
			onBlock()
		}
		if off {
			panic(http.ErrAbortHandler)
		}
		handler.ServeHTTP(w, r)
	}))
	h.server.Config.ErrorLog = log.New(io.Discard, "", 0)
	t.Cleanup(h.server.Close)
	return h
}

func (h *home) turn(off bool) { h.mu.Lock(); h.off = off; h.mu.Unlock() }
func (h *home) Source(context.Context, string, string) (*folders.Source, error) {
	if h.source == nil {
		return nil, folders.Refuse(folders.ReasonNotKnown, "")
	}
	return h.source, nil
}
func (h *home) Offered(context.Context, string, string) (folders.Offer, error) {
	return folders.Offer{}, folders.Refuse(folders.ReasonNotKnown, "")
}
func (h *home) Open(ctx context.Context, caller, id string, offer folders.Offer) (folders.Progress, error) {
	h.mu.Lock()
	if h.receiver == nil {
		receiver, err := folders.OpenReceiver(id, offer.Description, folders.Destination{Path: h.to}, &folders.Rooms{})
		if err != nil {
			h.mu.Unlock()
			return folders.Progress{}, err
		}
		h.receiver = receiver
	}
	h.mu.Unlock()
	return h.Progress(ctx, caller, id)
}
func (h *home) Receiver(context.Context, string, string) (*folders.Receiver, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.receiver, nil
}
func (h *home) Progress(context.Context, string, string) (folders.Progress, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.receiver.Answer()
}
func (h *home) Finish(ctx context.Context, caller, id string) (folders.Progress, error) {
	if h.onFinish != nil {
		h.onFinish()
	}
	h.receiver.FinishSoon(context.Background())
	return h.Progress(ctx, caller, id)
}
func (h *home) Report(_ context.Context, caller, _ string, report folders.Report) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.reports[caller] = append(h.reports[caller], report)
	return nil
}

func (h *home) said(node string) []folders.Report {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.reports[node])
}

func (h *home) wait(node string, what string, ok func(folders.Report) bool) folders.Report {
	h.t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		h.mu.Lock()
		for _, report := range h.reports[node] {
			if ok(report) {
				h.mu.Unlock()
				return report
			}
		}
		h.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	h.t.Fatalf("%s never reported %s; got %+v", node, what, h.reports[node])
	return folders.Report{}
}

func state(want folders.ReportState) func(folders.Report) bool {
	return func(r folders.Report) bool { return r.State == want }
}

type computer struct {
	*Carrier
	stop func()
	key  ed25519.PublicKey
	dir  string
}

func newComputer(t *testing.T, h *home, id, dir string, change func(*Config)) *computer {
	t.Helper()
	credential, err := nodecred.LoadOrCreate(filepath.Join(dir, "node_key"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{NodeID: id, ControlPlaneURL: h.server.URL, StateDir: dir, Credential: credential, Listen: "127.0.0.1:0", Away: 300 * time.Millisecond, Logger: log.New(io.Discard, "", 0)}
	if change != nil {
		change(&cfg)
	}
	key, err := base64.StdEncoding.DecodeString(credential.PublicKeyBase64())
	if err != nil {
		t.Fatal(err)
	}
	c := New(cfg)
	c.checkPeer, c.retryLeaving, c.checkRight = 50*time.Millisecond, 50*time.Millisecond, 10*time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	c.Start(ctx)
	computer := &computer{Carrier: c, key: key, dir: dir}
	computer.stop = sync.OnceFunc(func() { cancel(); c.Wait() })
	t.Cleanup(computer.stop)
	return computer
}

func (c *computer) address(t *testing.T) string {
	t.Helper()
	for range 500 {
		c.mu.Lock()
		server := c.server
		c.mu.Unlock()
		if server != nil {
			return "127.0.0.1:" + strconv.Itoa(server.port)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("it does not listen")
	return ""
}

func writeWork(t *testing.T, c *computer) (folder, index string, d folders.Description) {
	t.Helper()
	folder = filepath.Join(c.FilesDir(), "job")
	for name, text := range map[string]string{"out/result.txt": "it worked", "out/big.bin": string(make([]byte, 3*folders.PieceSize)), "log": "x"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(folder, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	index = t.TempDir()
	d, _, err := folders.Scan(context.Background(), folder, index)
	if err != nil {
		t.Fatal(err)
	}
	return folder, index, d
}

func requireSame(t *testing.T, folder, index string, d folders.Description) {
	t.Helper()
	differences, err := folders.Compare(context.Background(), folder, index, d)
	if err != nil || len(differences) > 0 {
		t.Fatalf("differences %+v, error %v", differences, err)
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 3000 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(what)
}

// The rental has to go at its time. With home off, the other computer gets the
// files, whichever of the two can reach the other, and brings them home later.
func TestFilesWaitOnTheOtherComputerWhileHomeIsOff(t *testing.T) {
	for name, reach := range map[string]struct{ rentalReaches, standbyReaches bool }{
		"the rental reaches it":         {true, false},
		"only it can reach the rental":  {false, true},
		"it restarts while it has them": {true, true},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHome(t)
			rental := newComputer(t, h, "rental", t.TempDir(), nil)
			standbyDir := t.TempDir()
			standby := newComputer(t, h, "standby", standbyDir, nil)
			_, index, d := writeWork(t, rental)

			leave := time.Now().Add(1200 * time.Millisecond)
			order := func(settings int64, rentalKnows, standbyKnows []string) {
				standby.Handle(&channelv1.FolderCommand{Action: hold, TransferId: "t1", Settings: settings, LeaveAt: timestamppb.New(leave), ExpectBytes: 1 << 20,
					Peer: &channelv1.FolderPeer{NodeId: "rental", PublicKey: rental.key, Addresses: standbyKnows}})
				rental.Handle(&channelv1.FolderCommand{Action: giveLater, TransferId: "t1", Path: "job", Settings: settings, LeaveAt: timestamppb.New(leave),
					Peer: &channelv1.FolderPeer{NodeId: "standby", PublicKey: standby.key, Addresses: rentalKnows}})
			}
			order(1, nil, nil)
			var rentalKnows, standbyKnows []string
			if reach.rentalReaches {
				rentalKnows = []string{standby.address(t)}
			}
			if reach.standbyReaches {
				standbyKnows = []string{rental.address(t)}
			}
			order(2, rentalKnows, standbyKnows)
			h.wait("rental", "that it is armed", func(r folders.Report) bool { return r.State == folders.ReportArmed && r.Settings == 2 })
			h.wait("standby", "that it is armed", func(r folders.Report) bool {
				return r.State == folders.ReportArmed && r.Settings == 2 && r.Standby.Room.Enough()
			})
			h.turn(true)

			eventually(t, "the rental never let go of its files", func() bool { return rental.job("t1").snapshot().Given })
			requireSame(t, standby.waitingDir("t1"), index, d)
			rental.stop() // It is deleted.
			if reach.rentalReaches && reach.standbyReaches {
				standby.stop()
				standby = newComputer(t, h, "standby", standbyDir, nil)
			}

			h.turn(false)
			held := h.wait("standby", "that it holds the files", state(folders.ReportHeld))
			if !ed25519.Verify(rental.key, folders.SignedPayload("t1", held.Offer.Description), held.Offer.Signature) {
				t.Fatal("the files are not signed by the rental")
			}
			standby.Handle(&channelv1.FolderCommand{Action: give, TransferId: "t1"})
			eventually(t, "the files never came home", func() bool { return standby.job("t1").snapshot().Given })
			requireSame(t, h.to, index, d)

			standby.Handle(&channelv1.FolderCommand{Action: forget, TransferId: "t1"})
			h.wait("standby", "that nothing is left", state(folders.ReportForgotten))
			if left, _ := os.ReadDir(filepath.Join(standbyDir, "folders", "waiting")); len(left) != 0 {
				t.Fatalf("still holds %v", left)
			}
			standby.mu.Lock()
			defer standby.mu.Unlock()
			if standby.server != nil {
				t.Fatal("it still listens without an order")
			}
		})
	}
}

func TestWhileHomeAnswersNobodyElseGetsTheFiles(t *testing.T) {
	h := newHome(t)
	rental := newComputer(t, h, "rental", t.TempDir(), nil)
	standby := newComputer(t, h, "standby", t.TempDir(), nil)
	_, index, d := writeWork(t, rental)
	leave := timestamppb.New(time.Now().Add(300 * time.Millisecond))
	standby.Handle(&channelv1.FolderCommand{Action: hold, TransferId: "t1", Settings: 1, LeaveAt: leave, Peer: &channelv1.FolderPeer{NodeId: "rental", PublicKey: rental.key}})
	rental.Handle(&channelv1.FolderCommand{Action: giveLater, TransferId: "t1", Path: "job", Settings: 1, LeaveAt: leave,
		Peer: &channelv1.FolderPeer{NodeId: "standby", PublicKey: standby.key, Addresses: []string{standby.address(t)}}})
	eventually(t, "the files never came home", func() bool { return rental.job("t1").snapshot().Given })
	requireSame(t, h.to, index, d)
	if standby.job("t1").snapshot().Done != "" {
		t.Fatal("the other computer has a copy nobody needed")
	}
}

func TestTheDirectLinkLetsOnlyTheNamedComputerIn(t *testing.T) {
	h := newHome(t)
	standby := newComputer(t, h, "standby", t.TempDir(), nil)
	rental := newComputer(t, h, "rental", t.TempDir(), nil)
	stranger := newComputer(t, h, "rental", t.TempDir(), nil) // Same name, another key.
	standby.Handle(&channelv1.FolderCommand{Action: hold, TransferId: "t1", Settings: 1, LeaveAt: timestamppb.New(time.Now().Add(time.Hour)), ExpectBytes: 10,
		Peer: &channelv1.FolderPeer{NodeId: "rental", PublicKey: rental.key}})
	address := standby.address(t)
	toStandby := &peer{NodeID: "standby", PublicKey: standby.key}

	if err := rental.clientFor(toStandby, address).Hello(t.Context()); err != nil {
		t.Fatalf("the named computer was not let in: %v", err)
	}
	if err := stranger.clientFor(toStandby, address).Hello(t.Context()); err == nil {
		t.Fatal("a stranger was let in")
	}
	if err := rental.clientFor(&peer{NodeID: "standby", PublicKey: stranger.key}, address).Hello(t.Context()); err == nil {
		t.Fatal("it spoke to a computer with another key")
	}
	// The named computer, but with files another one signed or far too many.
	_, _, d := writeWork(t, stranger)
	forged := folders.Offer{Description: d, Signature: stranger.credential.SignFolderOffer(folders.SignedPayload("t1", d))}
	if err := rental.clientFor(toStandby, address).Push(t.Context(), "t1", nil, forged, folders.DefaultPatience, nil); folders.ReasonOf(err) != folders.ReasonNotAllowed {
		t.Fatalf("files signed by someone else: %v", err)
	}
	d.Bytes = 1 << 40
	d.Files = 1 << 20
	huge := folders.Offer{Description: d, Signature: rental.credential.SignFolderOffer(folders.SignedPayload("t1", d))}
	if err := rental.clientFor(toStandby, address).Push(t.Context(), "t1", nil, huge, folders.DefaultPatience, nil); !folders.Final(err) {
		t.Fatalf("a folder that would fill the disk: %v", err)
	}
}

func TestAFolderArrivesAlsoAfterTheAgentRestarts(t *testing.T) {
	h := newHome(t)
	origin := newComputer(t, h, "origin", t.TempDir(), nil)
	folder, index, d := writeWork(t, origin)
	source, err := folders.OpenSource(folder, index, d)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	h.source = source
	h.turn(true)
	dir := t.TempDir()
	first := newComputer(t, h, "n", dir, nil)
	command := &channelv1.FolderCommand{Action: take, TransferId: "t2", Path: "in/work", Description: d.ToProto()}
	first.Handle(command)
	first.stop()

	h.turn(false)
	second := newComputer(t, h, "n", dir, nil)
	placed := h.wait("n", "that the folder is there", state(folders.ReportPlaced))
	if want := filepath.Join(second.FilesDir(), "in", "work"); placed.Path != want {
		t.Fatalf("placed at %s, want %s", placed.Path, want)
	}
	requireSame(t, placed.Path, index, d)

	// Home did not hear it and asks again. That must not fail as "already there".
	h.mu.Lock()
	h.reports["n"] = nil
	h.mu.Unlock()
	eventually(t, "the job did not end", func() bool { return second.job("t2").finished() })
	second.Handle(command)
	h.wait("n", "again that the folder is there", state(folders.ReportPlaced))
	second.Handle(&channelv1.FolderCommand{Action: forget, TransferId: "t2"})
	h.wait("n", "that nothing is left", state(folders.ReportForgotten))
	requireSame(t, placed.Path, index, d)
}

func TestPathsTheAgentRefuses(t *testing.T) {
	h := newHome(t)
	dir := t.TempDir()
	c := newComputer(t, h, "n", dir, nil)
	elsewhere := t.TempDir()
	inside := filepath.Join(elsewhere, "link")
	if err := os.Symlink(dir, inside); err != nil {
		t.Skip(err)
	}
	for _, path := range []string{"../up", "a/../../up", "", dir, filepath.Join(dir, "node_key"), filepath.Dir(dir), filepath.Join(dir, "folders", "x"), inside, filepath.Join(inside, "new"), dir + "/files/../node_key"} {
		if full, err := c.resolve(path); err == nil {
			t.Errorf("%q leads to %s", path, full)
		}
	}
	for _, path := range []string{"job", "a/b", filepath.Join(elsewhere, "new"), filepath.Join(dir, "files", "job")} {
		if _, err := c.resolve(path); err != nil {
			t.Errorf("%q was refused: %v", path, err)
		}
	}
}

func readingsOnly(c *Config) { c.PresenceOnly = func() bool { return true } }

// limit is set and lifted by the person at a computer while its agent runs.
type limit struct{ atomic.Bool }

func (l *limit) on(c *Config) { c.PresenceOnly = l.Load }

func (c *computer) listens() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.server != nil
}

// Whoever joined it allowed its readings and nothing else.
func TestAComputerThatOnlySharesReadingsTakesNoFiles(t *testing.T) {
	h := newHome(t)
	other := newComputer(t, h, "other", t.TempDir(), nil)
	_, _, d := writeWork(t, other)
	soon := timestamppb.New(time.Now().Add(time.Hour))
	from := &channelv1.FolderPeer{NodeId: "other", PublicKey: other.key}
	for name, command := range map[string]*channelv1.FolderCommand{
		"hold":  {Action: hold, Settings: 1, LeaveAt: soon, ExpectBytes: 1, Peer: from},
		"take":  {Action: channelv1.FolderAction_FOLDER_ACTION_TAKE, Path: "job", IfThere: "refuse", Description: d.ToProto()},
		"give":  {Action: give, Path: "job"},
		"later": {Action: giveLater, Path: "job", Settings: 1, LeaveAt: soon, Peer: from},
	} {
		dir := t.TempDir()
		quiet := newComputer(t, h, name, dir, readingsOnly)
		command.TransferId = "t-" + name
		quiet.Handle(command)
		refused := h.wait(name, "a refusal", state(folders.ReportRefused))
		if refused.Refusal.Reason != folders.ReasonNotAllowed || refused.Refusal.Detail != folders.OnlyReadings {
			t.Errorf("%s: %+v", name, refused.Refusal)
		}
		if quiet.listens() || quiet.job(command.TransferId) != nil {
			t.Errorf("%s: it opened a port or keeps the order", name)
		}
		for _, private := range []string{"files", "folders"} {
			if left, _ := os.ReadDir(filepath.Join(dir, private)); len(left) != 0 {
				t.Errorf("%s: it stored %v", name, left)
			}
		}
	}
}

func TestLimitingAComputerToReadingsEndsItsOpenOrder(t *testing.T) {
	h := newHome(t)
	other := newComputer(t, h, "other", t.TempDir(), nil)
	dir := t.TempDir()
	standby := newComputer(t, h, "standby", dir, nil)
	order := &channelv1.FolderCommand{Action: hold, TransferId: "t1", Settings: 1, LeaveAt: timestamppb.New(time.Now().Add(time.Hour)), ExpectBytes: 1, Peer: &channelv1.FolderPeer{NodeId: "other", PublicKey: other.key}}
	standby.Handle(order)
	eventually(t, "it never listened", standby.listens)
	standby.stop()

	standby = newComputer(t, h, "standby", dir, readingsOnly)
	h.wait("standby", "that it takes none any more", state(folders.ReportRefused))
	if standby.listens() || standby.job("t1") != nil {
		t.Fatal("the old order goes on")
	}
	standby.stop()
	if again := newComputer(t, h, "standby", dir, nil); again.job("t1") != nil {
		t.Fatal("the old order came back")
	}
}

// The sender may be gone, so these are the only copy.
func TestFilesThatWereAcceptedBeforeStillGoHome(t *testing.T) {
	h := newHome(t)
	rental := newComputer(t, h, "rental", t.TempDir(), nil)
	dir := t.TempDir()
	standby := newComputer(t, h, "standby", dir, nil)
	_, index, d := writeWork(t, rental)
	leave := timestamppb.New(time.Now().Add(time.Second))
	take := &channelv1.FolderCommand{Action: hold, TransferId: "t1", Settings: 1, LeaveAt: leave, ExpectBytes: 1 << 20, Peer: &channelv1.FolderPeer{NodeId: "rental", PublicKey: rental.key}}
	standby.Handle(take)
	rental.Handle(&channelv1.FolderCommand{Action: giveLater, TransferId: "t1", Path: "job", Settings: 1, LeaveAt: leave, Peer: &channelv1.FolderPeer{NodeId: "standby", PublicKey: standby.key, Addresses: []string{standby.address(t)}}})
	h.turn(true)
	eventually(t, "the rental never let go of its files", func() bool { return rental.job("t1").snapshot().Given })
	rental.stop()
	standby.stop()

	standby = newComputer(t, h, "standby", dir, readingsOnly)
	h.turn(false)
	take.Settings = 2
	standby.Handle(take)
	h.wait("standby", "that it holds the files", state(folders.ReportHeld))
	if standby.listens() {
		t.Fatal("it opened a port")
	}
	standby.Handle(&channelv1.FolderCommand{Action: give, TransferId: "t1"})
	eventually(t, "the files never came home", func() bool { return standby.job("t1").snapshot().Given })
	requireSame(t, h.to, index, d)
}

// A computer that ends hands over everything, and the next one starts with it.
func TestTheWholeFilesFolderMovesToAnEmptyComputer(t *testing.T) {
	h := newHome(t)
	old := newComputer(t, h, "old", t.TempDir(), nil)
	writeWork(t, old)
	index := t.TempDir()
	d, _, err := folders.Scan(context.Background(), old.FilesDir(), index)
	if err != nil {
		t.Fatal(err)
	}
	h.to = filepath.Join(t.TempDir(), "kept")
	old.Handle(&channelv1.FolderCommand{TransferId: "out", Action: channelv1.FolderAction_FOLDER_ACTION_GIVE_LATER, Path: ".", LeaveAt: timestamppb.New(time.Now().Add(time.Hour)), Settings: 1})
	h.wait("old", "its size", func(r folders.Report) bool {
		return r.State == folders.ReportArmed && r.Size != nil && *r.Size == d.Bytes
	})
	old.Handle(&channelv1.FolderCommand{TransferId: "out", Action: channelv1.FolderAction_FOLDER_ACTION_GIVE, Path: "."})
	eventually(t, "everything came home", func() bool { _, err := os.Stat(h.to); return err == nil })
	requireSame(t, h.to, index, d)

	if h.source, err = folders.OpenSource(h.to, index, d); err != nil {
		t.Fatal(err)
	}
	defer h.source.Close()
	take := func(ifThere string) *channelv1.FolderCommand {
		return &channelv1.FolderCommand{TransferId: "in", Action: channelv1.FolderAction_FOLDER_ACTION_TAKE, Path: ".", IfThere: ifThere, Description: d.ToProto()}
	}
	next := newComputer(t, h, "next", t.TempDir(), nil)
	next.Handle(take("refuse"))
	h.wait("next", "that it has them", state(folders.ReportPlaced))
	requireSame(t, next.FilesDir(), index, d)

	for id, ifThere := range map[string]string{"busy": "refuse", "keen": "replace"} {
		busy := newComputer(t, h, id, t.TempDir(), nil)
		writeWork(t, busy)
		busy.Handle(take(ifThere))
		h.wait(id, "a refusal", state(folders.ReportRefused))
		requireSame(t, busy.FilesDir(), index, d)
	}
}

// TestOnlyTheFolderATransferMadeIsRemoved puts something else in its place in
// every way a person could.
func TestOnlyTheFolderATransferMadeIsRemoved(t *testing.T) {
	for name, x := range map[string]struct {
		path   string // asked for, when it is not where the folder went
		change func(t *testing.T, folder, files string)
		stays  string // beneath the files folder
	}{
		"as it was made":           {},
		"with a task's work in it": {change: func(t *testing.T, folder, _ string) { write(t, filepath.Join(folder, "out", "result")) }},
		"already gone":             {change: func(t *testing.T, folder, _ string) { must(t, os.RemoveAll(folder)) }},
		"renamed by a person":      {change: func(t *testing.T, folder, files string) { must(t, os.Rename(folder, filepath.Join(files, "mine"))) }, stays: "mine/a.txt"},
		"mark taken out":           {change: func(t *testing.T, folder, _ string) { must(t, os.Remove(filepath.Join(folder, ".vrooli-folder"))) }, stays: "job/a.txt"},
		"another transfer's mark":  {change: func(t *testing.T, folder, _ string) { must(t, folders.Mark(folder, "someone-else")) }, stays: "job/a.txt"},
		"a mark that is a link": {change: func(t *testing.T, folder, files string) {
			must(t, os.Rename(filepath.Join(folder, ".vrooli-folder"), filepath.Join(files, "mark")))
			must(t, os.Symlink(filepath.Join(files, "mark"), filepath.Join(folder, ".vrooli-folder")))
		}, stays: "job/a.txt"},
		"another folder in its place": {change: func(t *testing.T, folder, files string) {
			must(t, os.Rename(folder, filepath.Join(files, "moved")))
			write(t, filepath.Join(folder, "theirs"))
		}, stays: "job/theirs"},
		"a link to it in its place": {change: func(t *testing.T, folder, files string) {
			must(t, os.Rename(folder, filepath.Join(files, "moved")))
			must(t, os.Symlink(filepath.Join(files, "moved"), folder))
		}, stays: "moved/a.txt"},
		"a file in its place": {change: func(t *testing.T, folder, _ string) {
			must(t, os.RemoveAll(folder))
			write(t, folder)
		}, stays: "job"},
		"through a link that leads out": {path: "way/job", change: func(t *testing.T, folder, files string) {
			outside := filepath.Join(filepath.Dir(filepath.Dir(files)), "outside")
			must(t, os.MkdirAll(outside, 0o755))
			must(t, os.Rename(folder, filepath.Join(outside, "job")))
			must(t, os.Symlink(outside, filepath.Join(files, "way")))
		}, stays: "way/job/a.txt"},
		"the whole files folder": {path: ".", stays: "job/a.txt"},
		"climbing out":           {path: "../files/job", stays: "job/a.txt"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHome(t)
			c := newComputer(t, h, "node", filepath.Join(t.TempDir(), "agent"), nil)
			here := filepath.Join(t.TempDir(), "here")
			write(t, filepath.Join(here, "a.txt"))
			index := t.TempDir()
			d, _, err := folders.Scan(t.Context(), here, index)
			must(t, err)
			h.source, err = folders.OpenSource(here, index, d)
			must(t, err)
			t.Cleanup(func() { _ = h.source.Close() })
			c.Handle(&channelv1.FolderCommand{Action: take, TransferId: "t1", Path: "job", IfThere: "refuse", Description: d.ToProto()})
			placed := h.wait("node", "placed", state(folders.ReportPlaced))
			if again, _, err := folders.Scan(t.Context(), placed.Path, t.TempDir()); err != nil || again.Contents != d.Contents {
				t.Fatalf("the mark counts as one of its files: %v", err)
			}
			if x.change != nil {
				x.change(t, placed.Path, c.FilesDir())
			}
			path := x.path
			if path == "" {
				path = placed.Path
			}
			// Twice, because the control plane repeats what it hears no answer to.
			for range 2 {
				c.Handle(&channelv1.FolderCommand{Action: remove, TransferId: "t1", Path: path})
			}
			answered := func(r folders.Report) bool {
				return r.State == folders.ReportRemoved || r.State == folders.ReportRefused
			}
			got := h.wait("node", "an answer", answered)
			eventually(t, "both answers", func() bool {
				h.mu.Lock()
				defer h.mu.Unlock()
				n := 0
				for _, r := range h.reports["node"] {
					if answered(r) {
						n++
						if r.State != got.State {
							t.Errorf("the second answer is %s, the first %s", r.State, got.State)
						}
					}
				}
				return n == 2
			})
			_, inPlace := os.Lstat(placed.Path)
			if x.stays == "" || name == "renamed by a person" {
				if got.State != folders.ReportRemoved || !os.IsNotExist(inPlace) {
					t.Errorf("answered %+v, there: %v", got, inPlace)
				}
			} else if got.State != folders.ReportRefused {
				t.Errorf("answered %+v", got)
			}
			if x.stays != "" {
				if _, err := os.Stat(filepath.Join(c.FilesDir(), filepath.FromSlash(x.stays))); err != nil {
					t.Errorf("a person's file is gone: %v", err)
				}
			}
		})
	}
}

// TestWhatIsHomeDoesNotTravelTwice sends two folders, brings both home, and
// then asks for everything, as before the end of a rental.
func TestWhatIsHomeDoesNotTravelTwice(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("elsewhere everything is copied")
	}
	const giveLater = channelv1.FolderAction_FOLDER_ACTION_GIVE_LATER
	for name, tc := range map[string]struct {
		change  func(t *testing.T, files string)
		restart bool
		all     bool // not asked to leave anything out
		want    []string
	}{
		"nothing else is there": {change: func(*testing.T, string) {}},
		"after a restart":       {change: func(*testing.T, string) {}, restart: true},
		"a file was added to a task's folder after it came home": {
			change: func(t *testing.T, files string) { write(t, filepath.Join(files, "task-1", "late")) },
			want:   []string{"task-1/film", "task-1/late"},
		},
		"somebody made a folder by hand": {
			change: func(t *testing.T, files string) { write(t, filepath.Join(files, "mine", "notes")) },
			want:   []string{"mine/notes"},
		},
		"another folder took its name": {
			change: func(t *testing.T, files string) {
				must(t, os.Rename(filepath.Join(files, "task-1"), filepath.Join(files, "old")))
				write(t, filepath.Join(files, "task-1", "film"))
			},
			want: []string{"old/film", "task-1/film"},
		},
		"everything is wanted": {change: func(*testing.T, string) {}, all: true, want: []string{"task-1/film", "task-2/film"}},
	} {
		t.Run(name, func(t *testing.T) {
			h, dir := newHome(t), t.TempDir()
			c := newComputer(t, h, "rented", dir, nil)
			for _, task := range []string{"task-1", "task-2"} {
				from, index := t.TempDir(), t.TempDir()
				write(t, filepath.Join(from, "film"))
				d, _, err := folders.Scan(context.Background(), from, index)
				must(t, err)
				h.source, err = folders.OpenSource(from, index, d)
				must(t, err)
				c.Handle(&channelv1.FolderCommand{TransferId: "to-" + task, Action: channelv1.FolderAction_FOLDER_ACTION_TAKE, Path: task, IfThere: "refuse", Description: d.ToProto()})
				eventually(t, "it has "+task, func() bool { return folders.MadeByTransfer(filepath.Join(c.FilesDir(), task)) })
				_ = h.source.Close()
				time.Sleep(200 * time.Millisecond)

				h.renew(filepath.Join(t.TempDir(), "results"))
				c.Handle(&channelv1.FolderCommand{TransferId: "from-" + task, Action: channelv1.FolderAction_FOLDER_ACTION_GIVE, Path: task})
				eventually(t, task+" is home", func() bool { return slices.Contains(c.home(context.Background()), task) })
				// The control plane has it, and wants nothing of it kept there.
				c.Handle(&channelv1.FolderCommand{TransferId: "from-" + task, Action: channelv1.FolderAction_FOLDER_ACTION_FORGET})
				eventually(t, "its record is gone", func() bool { _, err := os.Stat(c.recordFile("from-" + task)); return os.IsNotExist(err) })
			}
			if tc.restart {
				c.stop()
				c = newComputer(t, h, "rented", dir, nil)
			}
			tc.change(t, c.FilesDir())
			h.renew(filepath.Join(t.TempDir(), "everything"))
			c.Handle(&channelv1.FolderCommand{TransferId: "all", Action: giveLater, Path: everything, LeaveAt: timestamppb.New(time.Now().Add(time.Second)), Settings: 1, LeaveOutHome: !tc.all})
			size := h.wait("rented", "its size", func(r folders.Report) bool { return r.State == folders.ReportArmed && r.Size != nil })
			if (*size.Size == 0) != (len(tc.want) == 0) {
				t.Fatalf("it says %d bytes have to leave, want %v", *size.Size, tc.want)
			}
			eventually(t, "it arrived", func() bool { _, err := os.Stat(h.to); return err == nil })
			var got []string
			must(t, filepath.WalkDir(h.to, func(file string, item os.DirEntry, err error) error {
				if err == nil && !item.IsDir() {
					rel, _ := filepath.Rel(h.to, file)
					got = append(got, filepath.ToSlash(rel))
				}
				return err
			}))
			if !slices.Equal(got, tc.want) {
				t.Fatalf("%v travelled, want %v", got, tc.want)
			}
		})
	}
}

// renew makes home ready for the next folder.
func (h *home) renew(to string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.to, h.receiver = to, nil
	h.reports = map[string][]folders.Report{}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, file string) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(file), 0o755))
	must(t, os.WriteFile(file, []byte(file), 0o644))
}
