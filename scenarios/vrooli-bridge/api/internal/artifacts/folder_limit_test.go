package artifacts_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/api-core/folders"

	"vrooli-bridge/internal/artifacts"
)

// Two limits a person can set on this computer, as the grant they leave.
func readingsOnly(n *artifacts.FolderNode) { n.Scopes = []string{"vrooli-bridge:read"} }
func filesFolderOnly(n *artifacts.FolderNode) {
	n.Scopes = []string{"vrooli-bridge:write"}
}
func everythingAllowed(n *artifacts.FolderNode) {
	n.Scopes = []string{"vrooli-bridge:write", "vrooli-bridge:destructive"}
}

// midway does something once, after a number of requests were answered, and
// counts the blocks that still went through afterwards.
type midway struct {
	mu     sync.Mutex
	after  int
	act    func()
	acted  bool
	blocks int
}

func (m *midway) RoundTrip(r *http.Request) (*http.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.after--; m.after < 0 && !m.acted {
		m.acted = true
		m.act()
	}
	answer, err := http.DefaultTransport.RoundTrip(r)
	if err == nil && m.acted && answer.StatusCode == http.StatusOK && !strings.HasSuffix(r.URL.Path, "/report") {
		m.blocks++
	}
	return answer, err
}

// staged lists what is still being put together in a folder.
func staged(t *testing.T, dir, id string) (found []string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), id) {
			found = append(found, entry.Name())
		}
	}
	return found
}

func (b *bench) eventually(what string, ok func() bool) {
	b.t.Helper()
	for range 1500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	b.t.Fatalf("never %s", what)
}

// ended checks what a person is told about a folder a limit stopped.
func (b *bench) ended(id, names string) {
	b.t.Helper()
	now := b.until(id, "ended", func(x artifacts.FolderTransfer) bool { return x.State.Settled() })
	if now.State != artifacts.FolderFailed || now.Reason != folders.ReasonNotAllowed ||
		!strings.Contains(now.Detail, "limit") || !strings.Contains(now.Detail, names) || !strings.Contains(now.Detail, "original is untouched") {
		b.t.Fatalf("it ended as %s, %s, %q", now.State, now.Reason, now.Detail)
	}
	b.eventually("told the computer to let go of it", func() bool { return b.fleet.times("node", artifacts.FolderForget, id) > 0 })
	b.eventually("cleared its lists", func() bool {
		_, err := os.Stat(filepath.Join(b.dir, "transfers", id))
		return os.IsNotExist(err)
	})
}

// A limit set on this computer ends a folder that is already on its way, in
// either direction and whether or not the other computer is asking right now.
func TestALimitSetHereEndsAFolderOnItsWay(t *testing.T) {
	for name, x := range map[string]struct {
		there string
		limit func(*artifacts.FolderNode)
		names string
	}{
		"readings only":                    {"job", readingsOnly, "files"},
		"readings only, and a full path":   {"/srv/job", readingsOnly, "files"},
		"the files folder, not full paths": {"/srv/job", filesFolderOnly, "files folder"},
	} {
		t.Run("sent, "+name, func(t *testing.T) {
			b := newBench(t, "node")
			b.fleet.change("node", everythingAllowed)
			work := b.folder("work")
			_, before, index := b.offer("node", "before", work)
			sending, err := b.service.Send(t.Context(), artifacts.SendFolder{Key: "k", NodeID: "node", Here: work, There: x.there})
			if err != nil {
				t.Fatal(err)
			}
			order := b.order("node", artifacts.FolderTake)
			receiver, err := folders.OpenReceiver(sending.ID, *order.Description, folders.Destination{Path: filepath.Join(b.dir, "there")}, &folders.Rooms{})
			if err != nil {
				t.Fatal(err)
			}
			line := &midway{after: 2, act: func() { b.fleet.change("node", x.limit) }}
			node := b.as("node")
			node.HTTP = &http.Client{Transport: line}
			if err := node.Pull(t.Context(), sending.ID, receiver, brisk, nil); err == nil || !folders.Final(err) {
				t.Fatalf("it went on: %v", err)
			}
			if line.blocks > 0 {
				t.Errorf("%d more blocks were sent", line.blocks)
			}
			b.ended(sending.ID, x.names)
			if differences, err := folders.Compare(t.Context(), work, index, before.Description); err != nil || len(differences) > 0 {
				t.Errorf("the original changed: %+v, %v", differences, err)
			}

			b.fleet.change("node", everythingAllowed)
			b.sent("again", artifacts.SendFolder{Here: work, There: x.there})
			if now, _ := b.service.Get(t.Context(), sending.ID); now.State != artifacts.FolderFailed {
				t.Errorf("the ended one is %s now", now.State)
			}
		})
		t.Run("returned, "+name, func(t *testing.T) {
			b := newBench(t, "node")
			b.fleet.change("node", everythingAllowed)
			home := filepath.Join(b.dir, "results")
			bring := func(key string) (artifacts.FolderTransfer, *folders.Source, folders.Offer) {
				t.Helper()
				returning, err := b.service.Return(t.Context(), artifacts.ReturnFolder{Key: key, NodeID: "node", There: x.there, Here: home})
				if err != nil {
					t.Fatal(err)
				}
				source, offer, _ := b.offer("node", returning.ID, filepath.Join(b.dir, "remote"))
				return returning, source, offer
			}
			b.folder("remote")
			returning, source, offer := bring("k")
			line := &midway{after: 3, act: func() { b.fleet.change("node", x.limit) }}
			node := b.as("node")
			node.HTTP = &http.Client{Transport: line}
			if err := node.Push(t.Context(), returning.ID, source, offer, brisk, nil); err == nil || !folders.Final(err) {
				t.Fatalf("it went on: %v", err)
			}
			if line.blocks > 0 {
				t.Errorf("%d more blocks were taken", line.blocks)
			}
			b.ended(returning.ID, x.names)
			b.eventually("cleared what had arrived", func() bool { return len(staged(t, b.dir, returning.ID)) == 0 })
			if _, err := os.Stat(home); !os.IsNotExist(err) {
				t.Errorf("something is in its place: %v", err)
			}

			b.fleet.change("node", everythingAllowed)
			again, source, offer := bring("again")
			if err := b.as("node").Push(t.Context(), again.ID, source, offer, brisk, nil); err != nil {
				t.Fatal(err)
			}
			b.until(again.ID, "home", in(artifacts.FolderHome))
		})
		t.Run("asked for while it says nothing, "+name, func(t *testing.T) {
			b := newBench(t, "node")
			b.fleet.change("node", everythingAllowed)
			sending, err := b.service.Send(t.Context(), artifacts.SendFolder{Key: "s", NodeID: "node", Here: b.folder("work"), There: x.there})
			if err != nil {
				t.Fatal(err)
			}
			returning, err := b.service.Return(t.Context(), artifacts.ReturnFolder{Key: "r", NodeID: "node", There: x.there, Here: filepath.Join(b.dir, "results")})
			if err != nil {
				t.Fatal(err)
			}
			b.order("node", artifacts.FolderTake)
			b.fleet.change("node", func(n *artifacts.FolderNode) { x.limit(n); n.Online = false })
			b.ended(sending.ID, x.names)
			b.ended(returning.ID, x.names)
		})
	}
}

func TestALimitThatStillAllowsAFolderLeavesItAlone(t *testing.T) {
	b := newBench(t, "node")
	b.fleet.change("node", everythingAllowed)
	home := filepath.Join(b.dir, "results")
	returning, err := b.service.Return(t.Context(), artifacts.ReturnFolder{Key: "k", NodeID: "node", There: "job", Here: home})
	if err != nil {
		t.Fatal(err)
	}
	source, offer, _ := b.offer("node", returning.ID, b.folder("remote"))
	node := b.as("node")
	node.HTTP = &http.Client{Transport: &midway{after: 3, act: func() { b.fleet.change("node", filesFolderOnly) }}}
	if err := node.Push(t.Context(), returning.ID, source, offer, brisk, nil); err != nil {
		t.Fatal(err)
	}
	b.until(returning.ID, "home", in(artifacts.FolderHome))
}

// Once every byte is here nothing more is taken from the limited computer, so
// what is only being checked still counts as home.
func TestAFolderThatHasArrivedWholeIsHomeDespiteALimit(t *testing.T) {
	b := newBench(t, "node")
	home := filepath.Join(b.dir, "results")
	returning, err := b.service.Return(t.Context(), artifacts.ReturnFolder{Key: "k", NodeID: "node", There: "job", Here: home})
	if err != nil {
		t.Fatal(err)
	}
	source, offer, work := b.offer("node", returning.ID, b.folder("remote"))
	node := b.as("node")
	node.HTTP = &http.Client{Transport: afterFinish(func() { b.fleet.change("node", readingsOnly) })}
	if err := node.Push(t.Context(), returning.ID, source, offer, brisk, nil); err != nil {
		t.Fatal(err)
	}
	b.until(returning.ID, "home", in(artifacts.FolderHome))
	if differences, err := folders.Compare(t.Context(), home, work, offer.Description); err != nil || len(differences) > 0 {
		t.Fatalf("differences %+v, error %v", differences, err)
	}
}

// afterFinish acts once the request to put the folder in place was answered.
type afterFinish func()

func (act afterFinish) RoundTrip(r *http.Request) (*http.Response, error) {
	answer, err := http.DefaultTransport.RoundTrip(r)
	if strings.HasSuffix(r.URL.Path, "/finish") {
		act()
	}
	return answer, err
}

// A folder that only has to leave later loses nothing to a limit before then.
// The computer drops the order, so that it cannot hand the folder to another
// one either, and gets it again once the limit is lifted.
func TestAPreparedReturnWaitsWhileALimitIsSetHere(t *testing.T) {
	b := newBench(t, "node")
	prepared, err := b.service.Return(t.Context(), artifacts.ReturnFolder{Key: "k", NodeID: "node", There: "job", Here: filepath.Join(b.dir, "results"), LeaveAt: b.now.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	b.order("node", artifacts.FolderGiveLater)
	waits := func(reason folders.Reason) artifacts.FolderTransfer {
		t.Helper()
		return b.until(prepared.ID, "waiting for "+string(reason), func(x artifacts.FolderTransfer) bool {
			return x.State == artifacts.FolderWaiting && x.Reason == reason
		})
	}

	b.fleet.change("node", readingsOnly)
	if now := waits(folders.ReasonNotAllowed); !strings.Contains(now.Detail, "limit") {
		t.Fatalf("it does not name the limit: %q", now.Detail)
	}
	b.order("node", artifacts.FolderForget)
	b.fleet.forget("node", artifacts.FolderGiveLater)
	source, offer, _ := b.offer("node", prepared.ID, b.folder("remote"))
	if _, err := b.service.StartReturn(t.Context(), prepared.ID); err != nil {
		t.Fatal(err)
	}
	if err := b.as("node").Push(t.Context(), prepared.ID, source, offer, brisk, nil); folders.ReasonOf(err) != folders.ReasonNotAllowed {
		t.Fatalf("asked for by hand, it came: %v", err)
	}
	// An answer from before the limit must not hide it.
	if err := b.as("node").Report(t.Context(), prepared.ID, folders.Report{State: folders.ReportArmed}); err != nil {
		t.Fatal(err)
	}
	if now, _ := b.service.Get(t.Context(), prepared.ID); now.Reason != folders.ReasonNotAllowed {
		t.Fatalf("still limited, and it says %s, %s", now.State, now.Reason)
	}
	if _, asked := b.fleet.told("node", artifacts.FolderGiveLater); asked {
		t.Fatal("the order was given again while it is limited")
	}

	b.fleet.change("node", filesFolderOnly)
	if now := waits(artifacts.ReasonPrepared); now.Detail != "" {
		t.Fatalf("lifted, and it still says %q", now.Detail)
	}
	b.order("node", artifacts.FolderGiveLater)

	b.fleet.change("node", readingsOnly)
	waits(folders.ReasonNotAllowed)
	b.later(2 * time.Hour)
	b.ended(prepared.ID, "files")
}

// The other computer may have the files when the time has come. They are only
// given up once it had time to say so.
func TestFilesAnotherComputerTookComeHomeDespiteALimit(t *testing.T) {
	b := newBench(t, "node", "watcher")
	prepare := func(key string) (string, func(folders.Report)) {
		t.Helper()
		prepared, err := b.service.Return(t.Context(), artifacts.ReturnFolder{Key: key, NodeID: "node", There: key, Here: filepath.Join(b.dir, "home "+key), LeaveAt: b.now.Add(time.Hour), StandbyID: "watcher"})
		if err != nil {
			t.Fatal(err)
		}
		say := func(report folders.Report) {
			t.Helper()
			report.Settings = 1
			if err := b.as("watcher").Report(t.Context(), prepared.ID, report); err != nil {
				t.Fatal(err)
			}
		}
		say(folders.Report{State: folders.ReportArmed})
		return prepared.ID, say
	}
	taken, sayTaken := prepare("taken")
	empty, sayEmpty := prepare("empty")
	b.later(61 * time.Minute)
	b.fleet.change("node", readingsOnly)
	limited := func(x artifacts.FolderTransfer) bool { return x.Reason == folders.ReasonNotAllowed }
	for _, id := range []string{taken, empty} {
		if now := b.until(id, "limited", limited); now.State != artifacts.FolderWaiting {
			t.Fatalf("given up at once: %s, %s", now.State, now.Detail)
		}
	}
	source, offer, _ := b.offer("node", taken, b.folder("remote"))
	sayTaken(folders.Report{State: folders.ReportHeld, Offer: &offer})
	if err := b.as("watcher").Push(t.Context(), taken, source, offer, brisk, nil); err != nil {
		t.Fatal(err)
	}
	b.until(taken, "home", in(artifacts.FolderHome))

	b.later(20 * time.Minute)
	sayEmpty(folders.Report{State: folders.ReportArmed})
	b.ended(empty, "files")
}
