package artifacts_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/folders"

	"vrooli-bridge/internal/artifacts"
)

// arrives brings a folder home up to the moment everything is here, and hangs
// up before the node hears that it is in its place.
func (b *bench) arrives(ask artifacts.ReturnFolder, line hangsUp) (id, index string, d folders.Description) {
	b.t.Helper()
	ask.Key, ask.NodeID, ask.There = "k", "node", "job"
	returning, err := b.service.Return(b.t.Context(), ask)
	if err != nil {
		b.t.Fatal(err)
	}
	if line.then == nil {
		line.then = func() {}
	}
	source, offer, index := b.offer("node", returning.ID, b.folder("remote"))
	node := b.as("node")
	node.HTTP = &http.Client{Transport: &line}
	short := brisk
	short.GiveUp = 50 * time.Millisecond
	if err := node.Push(b.t.Context(), returning.ID, source, offer, short, nil); err == nil {
		b.t.Fatal("the node heard how it ended")
	}
	return returning.ID, index, offer.Description
}

// hangsUp loses the answer to the last request, and everything after it. With
// instead, that request never arrives either.
type hangsUp struct {
	then    func()
	instead bool
	done    bool
}

func (h *hangsUp) RoundTrip(r *http.Request) (*http.Response, error) {
	if h.done {
		return nil, http.ErrHandlerTimeout
	}
	last := strings.HasSuffix(r.URL.Path, "/finish")
	if !last || !h.instead {
		answer, err := http.DefaultTransport.RoundTrip(r)
		if err != nil || !last {
			return answer, err
		}
		answer.Body.Close()
	}
	h.done = true
	h.then()
	return nil, http.ErrHandlerTimeout
}

func same(t *testing.T, folder, index string, d folders.Description) bool {
	t.Helper()
	differences, err := folders.Compare(t.Context(), folder, index, d)
	return err == nil && len(differences) == 0
}

// The record of a cancelled return says failed only if nothing is here, and
// home only if everything is.
func TestAReturnCancelledAsItArrivesSaysWhatIsHere(t *testing.T) {
	seen := map[artifacts.FolderState]int{}
	for round := range 12 {
		b := newBench(t, "node")
		home := filepath.Join(b.dir, "results")
		id, index, d := b.arrives(artifacts.ReturnFolder{Here: home}, hangsUp{})
		time.Sleep(time.Duration(round) * 5 * time.Millisecond)
		if _, err := b.service.Cancel(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		now, err := b.service.Get(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		_, missing := os.Lstat(home)
		switch {
		case now.State == artifacts.FolderHome && now.Arrived == home && same(t, home, index, d):
		case now.State == artifacts.FolderFailed && now.Reason == folders.ReasonCancelled && os.IsNotExist(missing):
		default:
			t.Fatalf("%s, %s at %q, and here: %v", now.State, now.Reason, now.Arrived, missing)
		}
		seen[now.State]++
		b.eventually("told the computer to let go", func() bool { return b.fleet.times("node", artifacts.FolderForget, id) > 0 })
	}
	t.Logf("%v", seen)
}

// The folder is in its place, and nobody wrote that down before this computer
// restarted, or the computer it came from was deleted.
func TestAFolderThatIsHereIsHomeWhateverHappensNext(t *testing.T) {
	for name, x := range map[string]struct {
		restarts bool
		next     func(*bench, string)
	}{
		"cancelled":                      {false, cancelled},
		"restarted":                      {true, func(b *bench, _ string) { b.start() }},
		"restarted and cancelled":        {true, func(b *bench, id string) { b.start(); cancelled(b, id) }},
		"limited while this one was off": {true, func(b *bench, _ string) { b.fleet.change("node", readingsOnly); b.start() }},
		"its computer was deleted":       {false, gone},
		"deleted while this one was off": {true, func(b *bench, id string) { gone(b, id); b.start() }},
		"nobody ever asks how it ended":  {false, func(*bench, string) {}},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, "node")
			home := filepath.Join(b.dir, "results")
			id, index, d := b.arrives(artifacts.ReturnFolder{Here: home}, hangsUp{instead: x.restarts})
			if x.restarts {
				// It ends right after the folder got into its place.
				b.stop()
				b.server.Close()
				receiver, err := folders.OpenReceiver(id, d, folders.Destination{Path: home, IfThere: folders.IfThereRefuse}, &folders.Rooms{})
				if err != nil {
					t.Fatal(err)
				}
				if err := receiver.Finish(t.Context()); err != nil {
					t.Fatal(err)
				}
				receiver.Close()
			}
			b.eventually("in its place", func() bool { _, err := os.Lstat(home); return err == nil })
			x.next(b, id)
			now := b.until(id, "settled", func(x artifacts.FolderTransfer) bool { return x.State.Settled() })
			if now.State != artifacts.FolderHome || now.Arrived != home || !same(t, home, index, d) {
				t.Fatalf("%s, %s, %q at %q", now.State, now.Reason, now.Detail, now.Arrived)
			}
			b.eventually("told the computer to let go", func() bool {
				return strings.Contains(name, "deleted") || b.fleet.times("node", artifacts.FolderForget, id) > 0
			})
			b.eventually("cleared its stage", func() bool { return len(staged(t, b.dir, id)) == 0 })
		})
	}
}

func cancelled(b *bench, id string) {
	if _, err := b.service.Cancel(b.t.Context(), id); err != nil {
		b.t.Fatal(err)
	}
}

func gone(b *bench, _ string) {
	b.fleet.change("node", func(n *artifacts.FolderNode) { n.Revoked, n.RevokedAt = true, b.now })
	b.later(5 * time.Minute)
}

// This computer ended while a return took the place of a person's folder.
func TestARestartWhileReplacingLosesNoFolder(t *testing.T) {
	theirs := func(t *testing.T, dir string) {
		t.Helper()
		if data, err := os.ReadFile(filepath.Join(dir, "mine")); err != nil || string(data) != "mine" {
			t.Fatalf("the person's folder is not at %s: %q, %v", dir, data, err)
		}
	}
	begin := func(t *testing.T) (b *bench, id, home, aside string) {
		t.Helper()
		b = newBench(t, "node")
		home = filepath.Join(b.dir, "results")
		if err := os.MkdirAll(home, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, "mine"), []byte("mine"), 0o600); err != nil {
			t.Fatal(err)
		}
		returning, err := b.service.Return(t.Context(), artifacts.ReturnFolder{Key: "k", NodeID: "node", There: "job", Here: home, IfThere: folders.IfThereReplace})
		if err != nil {
			t.Fatal(err)
		}
		b.stop()
		b.server.Close()
		aside = filepath.Join(b.dir, "replaced-"+returning.ID)
		if err := os.Rename(home, aside); err != nil {
			t.Fatal(err)
		}
		return b, returning.ID, home, aside
	}
	t.Run("it goes back at once", func(t *testing.T) {
		b, id, home, _ := begin(t)
		b.start()
		b.eventually("back", func() bool { _, err := os.Lstat(home); return err == nil })
		theirs(t, home)
		if now, _ := b.service.Get(t.Context(), id); now.State.Settled() {
			t.Fatalf("the return ended: %s", now.State)
		}
	})
	t.Run("somebody else's is there now", func(t *testing.T) {
		b, id, home, aside := begin(t)
		if err := os.MkdirAll(filepath.Join(home, "new work"), 0o755); err != nil {
			t.Fatal(err)
		}
		b.start()
		if _, err := b.service.Cancel(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		now := b.until(id, "named", func(x artifacts.FolderTransfer) bool { return strings.Contains(x.Detail, aside) })
		if now.State != artifacts.FolderFailed || now.Reason != folders.ReasonCancelled {
			t.Fatalf("%s, %s", now.State, now.Reason)
		}
		b.order("node", artifacts.FolderForget) // The rest of the clean-up goes on.
		b.says("node", id, folders.Report{State: folders.ReportForgotten})
		time.Sleep(100 * time.Millisecond)
		theirs(t, aside)
		if now, _ := b.service.Get(t.Context(), id); strings.Count(now.Detail, aside) != 1 {
			t.Fatalf("it says %q", now.Detail)
		}
	})
}
