package artifacts_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/api-core/folders"

	"vrooli-bridge/internal/artifacts"
)

// endings are the two ways a send is ended from here.
var endings = map[string]struct {
	end    func(*bench, string) error
	reason folders.Reason
}{
	"cancelled": {func(b *bench, id string) error { _, err := b.service.Cancel(b.t.Context(), id); return err }, folders.ReasonCancelled},
	"limited":   {func(b *bench, _ string) error { b.fleet.change("node", readingsOnly); return nil }, folders.ReasonNotAllowed},
}

// underWay is a send its node has been told of.
func (b *bench) underWay(key string, ask artifacts.SendFolder) artifacts.FolderTransfer {
	b.t.Helper()
	ask.Key, ask.NodeID = key, "node"
	sending, err := b.service.Send(b.t.Context(), ask)
	if err != nil {
		b.t.Fatal(err)
	}
	return b.until(sending.ID, "read", func(x artifacts.FolderTransfer) bool { return x.Description != nil })
}

func (b *bench) says(node, id string, report folders.Report) {
	b.t.Helper()
	if err := b.as(node).Report(b.t.Context(), id, report); err != nil {
		b.t.Fatal(err)
	}
}

// A folder can be put in place there in the same moment it is ended here. The
// record then says that it is there, and why it was ended all the same.
func TestAFolderPutInPlaceAsItWasEndedIsSaidToBeThere(t *testing.T) {
	forgotten := folders.Report{State: folders.ReportForgotten}
	for name, x := range endings {
		for when, before := range map[string]func(*bench, string){
			"before the node has let go of it": func(*bench, string) {},
			"after the node has let go of it":  func(b *bench, id string) { b.says("node", id, forgotten) },
			"after this computer restarted": func(b *bench, id string) {
				b.says("node", id, forgotten)
				b.stop()
				b.server.Close()
				b.start()
			},
		} {
			t.Run(name+", "+when, func(t *testing.T) {
				b := newBench(t, "node")
				id := b.underWay("k", artifacts.SendFolder{Here: b.folder("work"), There: "job"}).ID
				if err := x.end(b, id); err != nil {
					t.Fatal(err)
				}
				b.until(id, "ended", in(artifacts.FolderFailed))
				before(b, id)

				b.says("node", id, folders.Report{State: folders.ReportPlaced, Path: "/n/files/job"})
				now, err := b.service.Get(t.Context(), id)
				if err != nil {
					t.Fatal(err)
				}
				if now.State != artifacts.FolderSent || now.Reason != x.reason || now.Arrived != "/n/files/job" || now.Done != now.Description.Bytes {
					t.Fatalf("%s, %s, at %q, %d bytes", now.State, now.Reason, now.Arrived, now.Done)
				}
				if !strings.Contains(now.Detail, "already in place") || strings.Contains(now.Detail, "No part") {
					t.Fatalf("it says %q", now.Detail)
				}
				if name == "limited" && !strings.Contains(now.Detail, "limit") {
					t.Fatalf("it does not name the limit: %q", now.Detail)
				}
				b.says("node", id, forgotten)
				time.Sleep(100 * time.Millisecond)
				if _, told := b.fleet.told("node", artifacts.FolderRemove); told {
					t.Fatal("it was removed without being asked")
				}

				if _, err := b.service.RemoveSent(t.Context(), id); err != nil {
					t.Fatal(err)
				}
				if order := b.order("node", artifacts.FolderRemove); order.TransferID != id || order.Path != "/n/files/job" {
					t.Fatalf("order %+v", order)
				}
				b.says("node", id, folders.Report{State: folders.ReportRemoved})
				if now, _ := b.service.Get(t.Context(), id); now.RemovedAt.IsZero() || now.State != artifacts.FolderSent {
					t.Fatalf("%s, removed at %v", now.State, now.RemovedAt)
				}
			})
		}
	}
}

// Whichever of the two is written down first, the folder is there.
func TestEndingAndArrivingInTheSameMoment(t *testing.T) {
	b := newBench(t, "node")
	work := b.folder("work")
	for i := range 20 {
		id := b.underWay(fmt.Sprint(i), artifacts.SendFolder{Here: work, There: fmt.Sprint("job", i)}).ID
		var both sync.WaitGroup
		both.Go(func() { _, _ = b.service.Cancel(t.Context(), id) })
		both.Go(func() {
			_ = b.as("node").Report(t.Context(), id, folders.Report{State: folders.ReportPlaced, Path: "/n/files/job"})
		})
		both.Wait()
		if now, err := b.service.Get(t.Context(), id); err != nil || now.State != artifacts.FolderSent {
			t.Fatalf("it is there, and called %s, %s (%v)", now.State, now.Reason, err)
		}
	}
}

// The node ends its own requests when it is told to let go, also the one that
// says the folder is there.
func TestWhatANodeSaidCountsAlsoWhenItHungUp(t *testing.T) {
	b := newBench(t, "node")
	id := b.underWay("k", artifacts.SendFolder{Here: b.folder("work"), There: "job"}).ID
	gone, hangUp := context.WithCancel(t.Context())
	hangUp()
	if err := b.service.Desk().Report(gone, "node", id, folders.Report{State: folders.ReportPlaced, Path: "/n/files/job"}); err != nil {
		t.Fatal(err)
	}
	b.until(id, "sent", in(artifacts.FolderSent))
}

// Removal was asked for while the folder's real name was not known yet. What
// the node found, or did not find, under the wished name says nothing then.
func TestARemovalAskedTooEarlyFindsTheFolderAfterAll(t *testing.T) {
	for name, answer := range map[string]folders.Report{
		"nothing was there":        {State: folders.ReportRemoved},
		"somebody else's is there": {State: folders.ReportRefused, Refusal: &folders.Refusal{Reason: folders.ReasonNotOurs}},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, "node")
			id := b.underWay("k", artifacts.SendFolder{Here: b.folder("work"), There: "job", IfThere: folders.IfThereKeepBoth}).ID
			if _, err := b.service.Cancel(t.Context(), id); err != nil {
				t.Fatal(err)
			}
			b.says("node", id, folders.Report{State: folders.ReportForgotten})
			if _, err := b.service.RemoveSent(t.Context(), id); err != nil {
				t.Fatal(err)
			}
			b.order("node", artifacts.FolderRemove)
			b.says("node", id, answer)
			b.fleet.forget("node", artifacts.FolderRemove)

			b.says("node", id, folders.Report{State: folders.ReportPlaced, Path: "/n/files/job (2)"})
			if order := b.order("node", artifacts.FolderRemove); order.TransferID != id || order.Path != "/n/files/job (2)" {
				t.Fatalf("order %+v", order)
			}
			if now, _ := b.service.Get(t.Context(), id); !now.RemovedAt.IsZero() || now.StaysBecause != "" {
				t.Fatalf("called removed at %v, or staying because %q", now.RemovedAt, now.StaysBecause)
			}
		})
	}
}

func TestALatePlacedChangesNothingElse(t *testing.T) {
	b := newBench(t, "node", "other")
	placed := folders.Report{State: folders.ReportPlaced, Path: "/n/files/job"}
	stays := func(what, node, id string) {
		t.Helper()
		_ = b.as(node).Report(t.Context(), id, placed)
		if now, _ := b.service.Get(t.Context(), id); now.State != artifacts.FolderFailed || now.Arrived != "" {
			t.Errorf("%s: %s at %q", what, now.State, now.Arrived)
		}
	}
	cancel := func(id string) {
		t.Helper()
		if _, err := b.service.Cancel(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	sending := b.underWay("one", artifacts.SendFolder{Here: b.folder("work"), There: "job"}).ID
	cancel(sending)
	stays("another computer's word", "other", sending)

	returning, err := b.service.Return(t.Context(), artifacts.ReturnFolder{Key: "two", NodeID: "node", There: "job", Here: b.dir + "/home"})
	if err != nil {
		t.Fatal(err)
	}
	cancel(returning.ID)
	stays("a return", "node", returning.ID)

	refused := b.underWay("three", artifacts.SendFolder{Here: b.folder("work"), There: "job"}).ID
	b.says("node", refused, folders.Report{State: folders.ReportRefused, Refusal: &folders.Refusal{Reason: folders.ReasonAlreadyThere}})
	stays("one the node refused itself", "node", refused)
}
