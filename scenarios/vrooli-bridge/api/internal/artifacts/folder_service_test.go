package artifacts_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/api-core/folders"
	"github.com/vrooli/platform-go/nodestate"

	"vrooli-bridge/internal/artifacts"

	_ "modernc.org/sqlite"
)

// fleet is the computers a test has, and every order they were given.
type fleet struct {
	mu     sync.Mutex
	nodes  map[string]*artifacts.FolderNode
	keys   map[string]ed25519.PrivateKey
	orders map[string][]artifacts.FolderOrder
}

func newFleet(names ...string) *fleet {
	f := &fleet{nodes: map[string]*artifacts.FolderNode{}, keys: map[string]ed25519.PrivateKey{}, orders: map[string][]artifacts.FolderOrder{}}
	for _, name := range names {
		public, private, _ := ed25519.GenerateKey(rand.Reader)
		f.keys[name] = private
		f.nodes[name] = &artifacts.FolderNode{ID: name, Name: "The " + name, Scopes: []string{"vrooli-bridge:write"}, Online: true, FreeBytes: 100 << 30, PublicKey: public}
	}
	return f
}

func (f *fleet) FolderNode(_ context.Context, id string) (artifacts.FolderNode, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if n := f.nodes[id]; n != nil {
		return *n, nil
	}
	return artifacts.FolderNode{}, artifacts.ErrNodeNotFound{ID: id}
}

func (f *fleet) change(id string, apply func(*artifacts.FolderNode)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	apply(f.nodes[id])
}

func (f *fleet) Command(_ context.Context, nodeID string, order artifacts.FolderOrder) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.orders[nodeID] = append(f.orders[nodeID], order)
	return nil
}

func (f *fleet) told(id string, action artifacts.FolderAction) (artifacts.FolderOrder, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, order := range slices.Backward(f.orders[id]) {
		if order.Action == action {
			return order, true
		}
	}
	return artifacts.FolderOrder{}, false
}

// times is how often a node was given an order for one transfer.
func (f *fleet) times(id string, action artifacts.FolderAction, transfer string) (n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, order := range f.orders[id] {
		if order.Action == action && order.TransferID == transfer {
			n++
		}
	}
	return n
}

func (f *fleet) forget(id string, action artifacts.FolderAction) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.orders[id] = slices.DeleteFunc(f.orders[id], func(o artifacts.FolderOrder) bool { return o.Action == action })
}

type bench struct {
	t       *testing.T
	service *artifacts.FolderService
	fleet   *fleet
	server  *httptest.Server
	db      *sql.DB
	dir     string
	rooms   *folders.Rooms
	stop    context.CancelFunc

	mu  sync.Mutex
	now time.Time
}

func newBench(t *testing.T, names ...string) *bench {
	t.Helper()
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "bridge.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(artifacts.Schema()); err != nil {
		t.Fatal(err)
	}
	b := &bench{t: t, fleet: newFleet(names...), db: db, dir: dir, now: time.Now(), rooms: &folders.Rooms{}}
	b.start()
	return b
}

// start runs a control plane on what the last one left behind.
func (b *bench) start() {
	ctx, cancel := context.WithCancel(context.Background())
	b.stop = cancel
	b.service = artifacts.NewFolderService(artifacts.FolderConfig{
		Repository: artifacts.NewSQLiteFolderRepository(b.db), Nodes: b.fleet, Commander: b.fleet, Rooms: b.rooms,
		Dir: filepath.Join(b.dir, "transfers"), Protected: []string{filepath.Join(b.dir, "keys")},
		Now:    func() time.Time { b.mu.Lock(); defer b.mu.Unlock(); return b.now },
		Logger: log.New(io.Discard, "", 0),
	})
	b.service.Start(ctx, 20*time.Millisecond)
	b.server = httptest.NewServer(folders.Handler("/f/", b.service.Desk(), func(r *http.Request) (string, error) { return r.Header.Get("Node"), nil }))
	service := b.service
	b.t.Cleanup(func() { cancel(); b.server.Close(); service.Wait() })
}

func (b *bench) later(d time.Duration) { b.mu.Lock(); b.now = b.now.Add(d); b.mu.Unlock() }

func (b *bench) as(node string) *folders.Client {
	return &folders.Client{Base: b.server.URL + "/f/", HTTP: http.DefaultClient, Authorize: func(r *http.Request) { r.Header.Set("Node", node) }}
}

func (b *bench) until(id, what string, ok func(artifacts.FolderTransfer) bool) artifacts.FolderTransfer {
	b.t.Helper()
	var last artifacts.FolderTransfer
	for range 1500 {
		t, err := b.service.Get(b.t.Context(), id)
		if err != nil {
			b.t.Fatal(err)
		}
		if ok(t) {
			return t
		}
		last = t
		time.Sleep(10 * time.Millisecond)
	}
	b.t.Fatalf("never %s: %+v", what, last)
	return last
}

func (b *bench) order(node string, action artifacts.FolderAction) artifacts.FolderOrder {
	b.t.Helper()
	for range 1500 {
		if order, ok := b.fleet.told(node, action); ok {
			return order
		}
		time.Sleep(10 * time.Millisecond)
	}
	b.t.Fatalf("%s was never asked for %d", node, action)
	return artifacts.FolderOrder{}
}

func (b *bench) folder(name string) string {
	b.t.Helper()
	folder := filepath.Join(b.dir, name)
	for file, size := range map[string]int{"a/one": 10, "a/two": folders.PieceSize + 5, "three": 0} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(folder, file)), 0o755); err != nil {
			b.t.Fatal(err)
		}
		data := make([]byte, size)
		_, _ = rand.Read(data)
		if err := os.WriteFile(filepath.Join(folder, file), data, 0o644); err != nil {
			b.t.Fatal(err)
		}
	}
	return folder
}

// offer is what a node says about a folder it has.
func (b *bench) offer(node, id, folder string) (*folders.Source, folders.Offer, string) {
	b.t.Helper()
	work := b.t.TempDir()
	d, left, err := folders.Scan(b.t.Context(), folder, work)
	if err != nil {
		b.t.Fatal(err)
	}
	source, err := folders.OpenSource(folder, work, d)
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() { _ = source.Close() })
	return source, folders.Offer{Description: d, LeftOut: left, Signature: ed25519.Sign(b.fleet.keys[node], folders.SignedPayload(id, d))}, work
}

var brisk = folders.Patience{First: time.Millisecond, Most: 5 * time.Millisecond, GiveUp: 10 * time.Second}

func in(state artifacts.FolderState) func(artifacts.FolderTransfer) bool {
	return func(t artifacts.FolderTransfer) bool { return t.State == state }
}

func TestAFolderIsSentOnceAndOnlySaidToBeThereWhenItIs(t *testing.T) {
	b := newBench(t, "node")
	ask := artifacts.SendFolder{Key: "k", NodeID: "node", Here: b.folder("work"), There: "job"}
	sending, err := b.service.Send(t.Context(), ask)
	if err != nil {
		t.Fatal(err)
	}
	order := b.order("node", artifacts.FolderTake)
	receiver, err := folders.OpenReceiver(sending.ID, *order.Description, folders.Destination{Path: filepath.Join(b.dir, "there")}, &folders.Rooms{})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.as("node").Pull(t.Context(), sending.ID, receiver, brisk, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := b.service.Get(t.Context(), sending.ID); got.State != artifacts.FolderSending {
		t.Fatalf("it is called %s before the node said it is there", got.State)
	}
	if err := b.as("node").Report(t.Context(), sending.ID, folders.Report{State: folders.ReportPlaced, Path: "/n/job"}); err != nil {
		t.Fatal(err)
	}
	b.until(sending.ID, "sent", in(artifacts.FolderSent))
	b.order("node", artifacts.FolderForget)

	if err := os.RemoveAll(ask.Here); err != nil {
		t.Fatal(err)
	}
	again, err := b.service.Send(t.Context(), ask)
	if err != nil || again.ID != sending.ID || again.State != artifacts.FolderSent {
		t.Fatalf("asked again: %+v, %v", again, err)
	}
	ask.There = "elsewhere"
	if _, err := b.service.Send(t.Context(), ask); !errors.Is(err, artifacts.ErrFolderKeyReused) {
		t.Fatalf("the key was used for two folders: %v", err)
	}
}

func TestAReturnContinuesAfterThisComputerRestarts(t *testing.T) {
	b := newBench(t, "node", "other")
	home := filepath.Join(b.dir, "results")
	returning, err := b.service.Return(t.Context(), artifacts.ReturnFolder{Key: "k", NodeID: "node", There: "job", Here: home})
	if err != nil {
		t.Fatal(err)
	}
	b.order("node", artifacts.FolderGive)
	source, offer, work := b.offer("node", returning.ID, b.folder("remote"))
	if err := b.as("other").Push(t.Context(), returning.ID, source, offer, brisk, nil); folders.ReasonOf(err) != folders.ReasonNotKnown {
		t.Fatalf("another computer could send into it: %v", err)
	}
	node := b.as("node")
	if err := node.Report(t.Context(), returning.ID, folders.Report{State: folders.ReportMoving}); err != nil {
		t.Fatal(err)
	}
	line := &cutOff{after: 4}
	node.HTTP = &http.Client{Transport: line}
	short := brisk
	short.GiveUp = 50 * time.Millisecond
	if err := node.Push(t.Context(), returning.ID, source, offer, short, nil); err == nil {
		t.Fatal("the line was not cut")
	}
	b.stop()
	b.server.Close()
	b.start()
	if err := b.as("node").Push(t.Context(), returning.ID, source, offer, brisk, nil); err != nil {
		t.Fatal(err)
	}
	b.until(returning.ID, "home", in(artifacts.FolderHome))
	if differences, err := folders.Compare(t.Context(), home, work, offer.Description); err != nil || len(differences) > 0 {
		t.Fatalf("differences %+v, error %v", differences, err)
	}
}

type cutOff struct {
	mu    sync.Mutex
	after int
}

func (c *cutOff) RoundTrip(r *http.Request) (*http.Response, error) {
	c.mu.Lock()
	c.after--
	cut := c.after < 0
	c.mu.Unlock()
	if cut {
		return nil, errors.New("cut off")
	}
	return http.DefaultTransport.RoundTrip(r)
}

// While this computer was off the rental ended and another computer took the
// files. They count as home only once they are here, and nobody can pass off
// other files as the rental's.
func TestFilesHeldElsewhereComeHomeAfterTheRentalIsGone(t *testing.T) {
	b := newBench(t, "rental", "watcher")
	home := filepath.Join(b.dir, "results")
	prepared, err := b.service.Return(t.Context(), artifacts.ReturnFolder{Key: "k", NodeID: "rental", There: "job", Here: home, LeaveAt: b.now.Add(time.Hour), StandbyID: "watcher", ExpectBytes: 5 << 20})
	if err != nil {
		t.Fatal(err)
	}
	if prepared.State != artifacts.FolderWaiting || prepared.Reason != artifacts.ReasonPrepared {
		t.Fatalf("%s, %s", prepared.State, prepared.Reason)
	}
	b.order("rental", artifacts.FolderGiveLater)
	b.order("watcher", artifacts.FolderHold)
	if ready, _, _ := b.service.StandbyReady(prepared); ready {
		t.Fatal("ready before either computer answered")
	}

	// Each learns where the other listens, then both say they are set.
	arm := func(node string, reaches bool) {
		t.Helper()
		order, _ := b.fleet.told(node, map[string]artifacts.FolderAction{"rental": artifacts.FolderGiveLater, "watcher": artifacts.FolderHold}[node])
		if err := b.as(node).Report(t.Context(), prepared.ID, folders.Report{State: folders.ReportArmed, Settings: order.Settings,
			Standby: &folders.Standby{Port: 4000, Addresses: []string{"192.0.2.7"}, Reaches: reaches, Room: &folders.Room{Needs: 1, Has: 2}}}); err != nil {
			t.Fatal(err)
		}
	}
	arm("rental", false)
	arm("watcher", false)
	for range 1500 {
		if order, _ := b.fleet.told("rental", artifacts.FolderGiveLater); order.Peer != nil && len(order.Peer.Addresses) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	order, _ := b.fleet.told("rental", artifacts.FolderGiveLater)
	if order.Peer == nil || !slices.Contains(order.Peer.Addresses, "192.0.2.7:4000") {
		t.Fatalf("the rental never learned where the other computer is: %+v", order.Peer)
	}
	arm("rental", true)
	arm("watcher", false)
	now := b.until(prepared.ID, "ready", func(x artifacts.FolderTransfer) bool { ready, _, _ := b.service.StandbyReady(x); return ready })
	if now.State != artifacts.FolderWaiting {
		t.Fatalf("still only prepared, but %s", now.State)
	}

	b.later(2 * time.Hour)
	b.fleet.change("rental", func(n *artifacts.FolderNode) { n.Revoked, n.RevokedAt, n.Online, n.PublicKey = true, b.now, false, nil })
	source, offer, work := b.offer("rental", prepared.ID, b.folder("remote"))
	_, forged, _ := b.offer("watcher", prepared.ID, b.folder("fake"))
	watcher := b.as("watcher")
	if err := watcher.Report(t.Context(), prepared.ID, folders.Report{State: folders.ReportHeld, Offer: &forged}); err != nil {
		t.Fatal(err)
	}
	if got, _ := b.service.Get(t.Context(), prepared.ID); got.HeldBy != "" {
		t.Fatal("files the rental did not sign were accepted")
	}
	if err := watcher.Report(t.Context(), prepared.ID, folders.Report{State: folders.ReportHeld, Offer: &offer}); err != nil {
		t.Fatal(err)
	}
	held := b.until(prepared.ID, "held", func(x artifacts.FolderTransfer) bool { return x.HeldBy == "watcher" })
	if held.State != artifacts.FolderWaiting || held.Reason != artifacts.ReasonHeld {
		t.Fatalf("%s, %s", held.State, held.Reason)
	}
	b.order("watcher", artifacts.FolderGive)
	if err := watcher.Push(t.Context(), prepared.ID, source, offer, brisk, nil); err != nil {
		t.Fatal(err)
	}
	b.until(prepared.ID, "home", in(artifacts.FolderHome))
	if differences, err := folders.Compare(t.Context(), home, work, offer.Description); err != nil || len(differences) > 0 {
		t.Fatalf("differences %+v, error %v", differences, err)
	}
	b.order("watcher", artifacts.FolderForget)
}

func TestWhatWentWrongIsSaidPlainly(t *testing.T) {
	t.Run("the computer stopped answering", func(t *testing.T) {
		b := newBench(t, "node")
		returning, err := b.service.Return(t.Context(), artifacts.ReturnFolder{Key: "k", NodeID: "node", There: "job", Here: filepath.Join(b.dir, "x")})
		if err != nil || returning.State != artifacts.FolderReturning {
			t.Fatalf("%+v, %v", returning, err)
		}
		b.fleet.change("node", func(n *artifacts.FolderNode) { n.Online = false })
		b.later(2 * time.Minute)
		b.until(returning.ID, "waiting", func(x artifacts.FolderTransfer) bool {
			return x.State == artifacts.FolderWaiting && x.Reason == folders.ReasonNotAnswering
		})
	})
	t.Run("the computer is gone and nobody has the files", func(t *testing.T) {
		b := newBench(t, "node")
		prepared, err := b.service.Return(t.Context(), artifacts.ReturnFolder{Key: "k", NodeID: "node", There: "job", Here: filepath.Join(b.dir, "x"), LeaveAt: b.now.Add(time.Minute)})
		if err != nil {
			t.Fatal(err)
		}
		b.fleet.change("node", func(n *artifacts.FolderNode) { n.Revoked, n.RevokedAt = true, b.now })
		b.later(5 * time.Minute)
		b.until(prepared.ID, "lost", func(x artifacts.FolderTransfer) bool {
			return x.State == artifacts.FolderFailed && x.Reason == artifacts.ReasonLost
		})
	})
	t.Run("no room here yet, the files stay there", func(t *testing.T) {
		b := newBench(t, "node")
		b.rooms.Free = func(string) (int64, string, error) { return folders.Spare, "disk", nil }
		prepared, err := b.service.Return(t.Context(), artifacts.ReturnFolder{Key: "k", NodeID: "node", There: "job", Here: filepath.Join(b.dir, "x"), LeaveAt: b.now.Add(time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.service.StartReturn(t.Context(), prepared.ID); err != nil {
			t.Fatal(err)
		}
		source, offer, _ := b.offer("node", prepared.ID, b.folder("remote"))
		err = b.as("node").Push(t.Context(), prepared.ID, source, offer, brisk, nil)
		if folders.ReasonOf(err) != folders.ReasonNoRoom {
			t.Fatal(err)
		}
		if err := b.as("node").Report(t.Context(), prepared.ID, folders.Report{State: folders.ReportRefused, Refusal: &folders.Refusal{Reason: folders.ReasonNoRoom}}); err != nil {
			t.Fatal(err)
		}
		got := b.until(prepared.ID, "waiting", in(artifacts.FolderWaiting))
		if got.Reason != folders.ReasonNoRoom {
			t.Fatal(got.Reason)
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		b := newBench(t, "node")
		sending, err := b.service.Send(t.Context(), artifacts.SendFolder{Key: "k", NodeID: "node", Here: b.folder("work"), There: "job"})
		if err != nil {
			t.Fatal(err)
		}
		b.order("node", artifacts.FolderTake)
		if got, err := b.service.Cancel(t.Context(), sending.ID); err != nil || got.State != artifacts.FolderFailed || got.Reason != folders.ReasonCancelled {
			t.Fatalf("%+v, %v", got, err)
		}
		b.order("node", artifacts.FolderForget)
		for range 500 {
			if left, _ := os.ReadDir(filepath.Join(b.dir, "transfers")); len(left) == 0 {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("its lists were left behind")
	})
}

func TestWhereFoldersMayGo(t *testing.T) {
	b := newBench(t, "node", "watched")
	b.fleet.change("watched", func(n *artifacts.FolderNode) { n.Scopes = []string{"vrooli-bridge:read"} })
	work := b.folder("work")
	b.folder("keys")
	link := filepath.Join(b.dir, "innocent")
	if err := os.Symlink(filepath.Join(b.dir, "keys"), link); err != nil {
		t.Skip(err)
	}
	var invalid artifacts.ErrInvalidFolder
	var refused artifacts.ErrFolderNotAllowed
	for name, x := range map[string]struct {
		ask  artifacts.SendFolder
		want any
	}{
		"keys":                       {artifacts.SendFolder{NodeID: "node", Here: filepath.Join(b.dir, "keys"), There: "job"}, &invalid},
		"a link to keys":             {artifacts.SendFolder{NodeID: "node", Here: link, There: "job"}, &invalid},
		"a folder with keys in":      {artifacts.SendFolder{NodeID: "node", Here: b.dir, There: "job"}, &invalid},
		"climbing out":               {artifacts.SendFolder{NodeID: "node", Here: work, There: "../job"}, &invalid},
		"climbing out on Windows":    {artifacts.SendFolder{NodeID: "node", Here: work, There: `a\..\..\job`}, &invalid},
		"a full path":                {artifacts.SendFolder{NodeID: "node", Here: work, There: "/srv/job"}, &refused},
		"a full Windows path":        {artifacts.SendFolder{NodeID: "node", Here: work, There: `C:\job`}, &refused},
		"a Windows share":            {artifacts.SendFolder{NodeID: "node", Here: work, There: `\\server\job`}, &refused},
		"a computer that only shows": {artifacts.SendFolder{NodeID: "watched", Here: work, There: "job"}, &refused},
	} {
		x.ask.Key = name
		if _, err := b.service.Send(t.Context(), x.ask); err == nil || !errors.As(err, x.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	b.fleet.change("node", func(n *artifacts.FolderNode) { n.Scopes = append(n.Scopes, "vrooli-bridge:destructive") })
	if _, err := b.service.Send(t.Context(), artifacts.SendFolder{Key: "full", NodeID: "node", Here: work, There: "/srv/job"}); err != nil {
		t.Errorf("full control does not reach a full path: %v", err)
	}
	// The person there may allow less than the grant says.
	b.fleet.change("node", func(n *artifacts.FolderNode) { n.OwnLimit = nodestate.LevelOperate })
	if _, err := b.service.Send(t.Context(), artifacts.SendFolder{Key: "limited", NodeID: "node", Here: work, There: "/srv/job"}); !errors.As(err, &refused) || !strings.Contains(refused.Why, nodestate.LimitedHere) {
		t.Errorf("a limited computer and a full path: %v", err)
	}
	if _, err := b.service.Send(t.Context(), artifacts.SendFolder{Key: "task", NodeID: "node", Here: work, There: "task"}); err != nil {
		t.Errorf("a limited computer gets no files for a task: %v", err)
	}
}

func TestPlacesAreKnownBeforeRenting(t *testing.T) {
	b := newBench(t, "watcher")
	b.rooms.Free = func(string) (int64, string, error) { return 50 << 30, "disk", nil }
	b.fleet.change("watcher", func(n *artifacts.FolderNode) { n.FreeBytes = 10 << 30 })
	usable := func(bytes int64, standby string) [2]bool {
		places, err := b.service.Places(t.Context(), bytes, filepath.Join(b.dir, "x"), standby)
		if err != nil {
			t.Fatal(err)
		}
		return [2]bool{places[0].Usable, places[1].Usable}
	}
	for _, x := range []struct {
		bytes   int64
		standby string
		want    [2]bool
	}{{5 << 30, "watcher", [2]bool{true, true}}, {20 << 30, "watcher", [2]bool{true, false}}, {60 << 30, "watcher", [2]bool{false, false}}, {1, "", [2]bool{true, false}}} {
		if got := usable(x.bytes, x.standby); got != x.want {
			t.Errorf("%d bytes with %q: %v, want %v", x.bytes, x.standby, got, x.want)
		}
	}
	b.fleet.change("watcher", func(n *artifacts.FolderNode) { n.Online = false })
	if usable(1, "watcher")[1] {
		t.Error("a computer that is off can hold files")
	}
}

// Nobody may store files on a computer whose person allowed only readings,
// whether the grant says so or the computer itself.
func TestAComputerThatOnlySharesReadingsIsNoPlaceForFiles(t *testing.T) {
	for name, limit := range map[string]func(*artifacts.FolderNode){
		"its own word": func(n *artifacts.FolderNode) { n.ReadingsOnly = true },
		"its grant":    func(n *artifacts.FolderNode) { n.Scopes = []string{"vrooli-bridge:read"} },
		"no grant":     func(n *artifacts.FolderNode) { n.Scopes = nil },
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, "rental", "quiet")
			b.fleet.change("quiet", limit)
			places, err := b.service.Places(t.Context(), 1, filepath.Join(b.dir, "x"), "quiet")
			if err != nil || places[1].Usable || places[1].Reason != folders.ReasonNotAllowed || places[1].Detail != folders.OnlyReadings {
				t.Fatalf("%+v (%v)", places[1], err)
			}
			var refused artifacts.ErrFolderNotAllowed
			if _, err := b.service.Send(t.Context(), artifacts.SendFolder{Key: "s", NodeID: "quiet", Here: b.folder("work"), There: "job"}); !errors.As(err, &refused) {
				t.Fatalf("a folder was sent there: %v", err)
			}
			// The files still have to come home, so the return itself stands.
			prepared, err := b.service.Return(t.Context(), artifacts.ReturnFolder{Key: "k", NodeID: "rental", There: "job", Here: filepath.Join(b.dir, "results"), LeaveAt: b.now.Add(time.Hour), StandbyID: "quiet"})
			if err != nil {
				t.Fatal(err)
			}
			if order := b.order("rental", artifacts.FolderGiveLater); order.Peer != nil {
				t.Fatalf("the rental counts on it: %+v", order.Peer)
			}
			if ready, reason, detail := b.service.StandbyReady(prepared); ready || reason != folders.ReasonNotAllowed || detail != folders.OnlyReadings {
				t.Fatalf("%v, %s, %s", ready, reason, detail)
			}
			if _, asked := b.fleet.told("quiet", artifacts.FolderHold); asked {
				t.Fatal("it was asked to hold them")
			}
		})
	}
}

func TestAComputerLimitedToReadingsLaterIsNoLongerCountedOn(t *testing.T) {
	b := newBench(t, "rental", "watcher")
	prepared, err := b.service.Return(t.Context(), artifacts.ReturnFolder{Key: "k", NodeID: "rental", There: "job", Here: filepath.Join(b.dir, "results"), LeaveAt: b.now.Add(24 * time.Hour), StandbyID: "watcher"})
	if err != nil {
		t.Fatal(err)
	}
	say := func(report folders.Report) {
		t.Helper()
		order := b.order("watcher", artifacts.FolderHold)
		report.Settings = order.Settings
		if err := b.as("watcher").Report(t.Context(), prepared.ID, report); err != nil {
			t.Fatal(err)
		}
	}
	countsOnIt := func(want bool) {
		t.Helper()
		for range 500 {
			b.later(time.Minute)
			if order, _ := b.fleet.told("rental", artifacts.FolderGiveLater); (order.Peer != nil) == want {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("the rental should count on it: %v", want)
	}
	armed := folders.Report{State: folders.ReportArmed, Standby: &folders.Standby{Port: 4000, Addresses: []string{"192.0.2.7"}, Reaches: true, Room: &folders.Room{Needs: 1, Has: 2}}}
	say(armed)
	countsOnIt(true)

	b.fleet.change("watcher", func(n *artifacts.FolderNode) { n.ReadingsOnly = true })
	countsOnIt(false)
	say(armed) // An answer from before must not bring it back.
	countsOnIt(false)
	say(folders.Report{State: folders.ReportRefused, Refusal: &folders.Refusal{Reason: folders.ReasonNotAllowed, Detail: folders.OnlyReadings}})
	now, err := b.service.Get(t.Context(), prepared.ID)
	if err != nil || now.State != artifacts.FolderWaiting || now.Reason != artifacts.ReasonPrepared {
		t.Fatalf("the return itself changed: %s, %s (%v)", now.State, now.Reason, err)
	}
	if ready, reason, _ := b.service.StandbyReady(now); ready || reason != folders.ReasonNotAllowed {
		t.Fatalf("%v, %s", ready, reason)
	}

	b.fleet.change("watcher", func(n *artifacts.FolderNode) { n.ReadingsOnly = false })
	say(armed)
	countsOnIt(true)
}

// The person at the computer with the files takes the right away. Before the
// folder has to leave nothing is lost, and after that the order is over.
func TestWhatARightTakenAwayMeansForAReturn(t *testing.T) {
	b := newBench(t, "node", "watcher")
	stopped := folders.Report{State: folders.ReportRefused, Done: 7, Refusal: &folders.Refusal{Reason: folders.ReasonNotAllowed, Detail: folders.Stopped}}
	prepare := func(key, standby string) (string, func(folders.Report) artifacts.FolderTransfer) {
		t.Helper()
		prepared, err := b.service.Return(t.Context(), artifacts.ReturnFolder{Key: key, NodeID: "node", There: key, Here: filepath.Join(b.dir, key), LeaveAt: b.now.Add(time.Hour), StandbyID: standby})
		if err != nil {
			t.Fatal(err)
		}
		return prepared.ID, func(report folders.Report) artifacts.FolderTransfer {
			t.Helper()
			if err := b.as("node").Report(t.Context(), prepared.ID, report); err != nil {
				t.Fatal(err)
			}
			now, err := b.service.Get(t.Context(), prepared.ID)
			if err != nil {
				t.Fatal(err)
			}
			return now
		}
	}
	_, say := prepare("one", "")
	if now := say(stopped); now.State != artifacts.FolderWaiting || now.Detail != folders.Stopped {
		t.Fatalf("still before its time: %s, %s", now.State, now.Detail)
	}
	if now := say(folders.Report{State: folders.ReportArmed}); now.State != artifacts.FolderWaiting || now.Reason != artifacts.ReasonPrepared || now.Detail != "" {
		t.Fatalf("allowed again, and it says %s, %s, %s", now.State, now.Reason, now.Detail)
	}
	held, sayHeld := prepare("two", "watcher")
	_, offer, _ := b.offer("node", held, b.folder("two there"))
	if err := b.as("watcher").Report(t.Context(), held, folders.Report{State: folders.ReportHeld, Offer: &offer}); err != nil {
		t.Fatal(err)
	}
	b.later(2 * time.Hour)
	if now := say(stopped); now.State != artifacts.FolderFailed || now.Detail != folders.Stopped || now.Done != 7 {
		t.Fatalf("after its time: %s, %s, %d bytes", now.State, now.Detail, now.Done)
	}
	if now := sayHeld(stopped); now.State.Settled() || now.HeldBy != "watcher" {
		t.Fatalf("the files are safe on the other computer, but %s, held by %q", now.State, now.HeldBy)
	}
}

// sent is a folder that has arrived, as its node reports it.
func (b *bench) sent(key string, ask artifacts.SendFolder) artifacts.FolderTransfer {
	b.t.Helper()
	ask.Key, ask.NodeID = key, "node"
	t, err := b.service.Send(b.t.Context(), ask)
	if err != nil {
		b.t.Fatal(err)
	}
	b.until(t.ID, "read", func(t artifacts.FolderTransfer) bool { return t.Description != nil })
	if err := b.as("node").Report(b.t.Context(), t.ID, folders.Report{State: folders.ReportPlaced, Path: "/n/files/" + ask.There}); err != nil {
		b.t.Fatal(err)
	}
	return b.until(t.ID, "sent", in(artifacts.FolderSent))
}

func TestASentFolderIsRemovedOnlyWhenItsNodeAgrees(t *testing.T) {
	b := newBench(t, "node", "other")
	report := func(node, id string, r folders.Report) {
		t.Helper()
		if err := b.as(node).Report(t.Context(), id, r); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(id string) artifacts.FolderTransfer {
		t.Helper()
		got, err := b.service.RemoveSent(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	gone := b.sent("gone", artifacts.SendFolder{Here: b.folder("one"), There: "one"})
	if got := ask(gone.ID); got.RemoveAskedAt.IsZero() || !got.RemovedAt.IsZero() {
		t.Fatalf("asked and not yet gone, but it says %+v", got)
	}
	if _, told := b.fleet.told("node", artifacts.FolderRemove); told {
		t.Fatal("it is told before it has cleaned up after the transfer")
	}
	report("node", gone.ID, folders.Report{State: folders.ReportForgotten})
	if order := b.order("node", artifacts.FolderRemove); order.TransferID != gone.ID || order.Path != "/n/files/one" {
		t.Fatalf("order %+v", order)
	}
	if err := b.as("other").Report(t.Context(), gone.ID, folders.Report{State: folders.ReportRemoved}); err == nil {
		t.Fatal("another computer may answer for it")
	}
	if got := ask(gone.ID); !got.RemovedAt.IsZero() {
		t.Fatal("another computer's word was taken for it")
	}
	report("node", gone.ID, folders.Report{State: folders.ReportRemoved})
	first := ask(gone.ID)
	if first.RemovedAt.IsZero() {
		t.Fatal("it is gone and not called so")
	}
	b.later(time.Hour)
	if second := ask(gone.ID); !second.RemovedAt.Equal(first.RemovedAt) {
		t.Fatal("a second call started over")
	}

	for reason, again := range map[folders.Reason]bool{folders.ReasonNotOurs: false, folders.ReasonNotKnown: false, folders.ReasonCannotWrite: true} {
		x := b.sent(string(reason), artifacts.SendFolder{Here: b.folder("two"), There: string(reason)})
		report("node", x.ID, folders.Report{State: folders.ReportForgotten})
		ask(x.ID)
		b.fleet.forget("node", artifacts.FolderRemove)
		report("node", x.ID, folders.Report{State: folders.ReportRefused, Refusal: &folders.Refusal{Reason: reason}})
		if got := ask(x.ID); got.StaysBecause != reason || !got.RemovedAt.IsZero() || got.State != artifacts.FolderSent {
			t.Errorf("%s: %+v", reason, got)
		}
		time.Sleep(100 * time.Millisecond)
		if n := b.fleet.times("node", artifacts.FolderRemove, x.ID); n > 1 || n == 1 != again {
			t.Errorf("%s: asked %d times again, want it %v", reason, n, again)
		}
	}
}

func TestOnlyAFolderThatWasMadeCanBeRemoved(t *testing.T) {
	b := newBench(t, "node")
	b.fleet.change("node", func(n *artifacts.FolderNode) { n.Scopes = append(n.Scopes, "vrooli-bridge:destructive") })
	work := b.folder("work")
	for name, x := range map[string]artifacts.SendFolder{
		"replaced": {Here: work, There: "job", IfThere: folders.IfThereReplace}, "everything": {Here: work, There: "."},
		"full path": {Here: work, There: "/srv/job"}, "full Windows path": {Here: work, There: `C:\job`},
	} {
		var invalid artifacts.ErrInvalidFolder
		if _, err := b.service.RemoveSent(t.Context(), b.sent(name, x).ID); !errors.As(err, &invalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	back, err := b.service.Return(t.Context(), artifacts.ReturnFolder{Key: "back", NodeID: "node", There: "job", Here: filepath.Join(b.dir, "home")})
	if err != nil {
		t.Fatal(err)
	}
	under, err := b.service.Send(t.Context(), artifacts.SendFolder{Key: "under way", NodeID: "node", Here: work, There: "next"})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{back.ID, under.ID} {
		if _, err := b.service.RemoveSent(t.Context(), id); err == nil {
			t.Errorf("%s was to be removed", id)
		}
	}
	if _, told := b.fleet.told("node", artifacts.FolderRemove); told {
		t.Error("the node was told all the same")
	}
}
