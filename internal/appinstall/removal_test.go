package appinstall

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/internal/appdata"
)

func (c *computer) refusesStaleRemoval(plan Plan) {
	c.t.Helper()
	if plan.Blocked != "" || !plan.NeedsPerson {
		c.t.Fatalf("expected an actionable removal for the owner: %+v", plan)
	}
	_, err := c.apps().Apply(c.t.Context(), plan.Wish, plan.Digest, nil)
	if !errors.Is(err, ErrPlanChanged) {
		c.t.Fatalf("applied a stale removal: %v", err)
	}
}

func TestRemovalReviewCoversTheSavedFilesAndEmptyDirectories(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one")
	c.do(ActionAdd)
	c.note("draft A")
	empty := filepath.Join(dataIn(c.home), "place", "空")
	must(t, os.MkdirAll(empty, 0o700))
	wish := Wish{App: app, Action: ActionRemove, DeleteData: true}
	plan := c.plan(wish)
	c.note("draft B")
	c.refusesStaleRemoval(plan)
	plan = c.plan(wish)
	must(t, os.Remove(empty))
	c.refusesStaleRemoval(plan)
	if c.noted() != "draft B" || c.running() != "one" {
		t.Fatal("the review changed the app or its data")
	}
	c.grant(wish)
	if c.noted() != "" {
		t.Fatal("freshly approved deletion did not finish")
	}
}

func TestRemovalReviewCoversSavedCopiesAndChangedReleases(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one", "db")
	c.do(ActionAdd)
	first := c.look()
	writeFiles(t, first.path(c), map[string]string{"extra": "first"})
	c.note("draft A")
	c.offer(2, "two", "db")
	c.grant(Wish{Action: ActionUpdate, SetMineAside: true})
	copyID := c.copies()[0].ID()
	plan := c.plan(Wish{Action: ActionRemove, App: app, DeleteCopy: copyID})
	writeFiles(t, filepath.Join(c.appDir(), copyID, "data"), map[string]string{"notes": "draft B"})
	c.refusesStaleRemoval(plan)
	plan = c.plan(Wish{Action: ActionRemove, App: app, Release: first.Installed.ID})
	writeFiles(t, first.path(c), map[string]string{"extra": "other"})
	c.refusesStaleRemoval(plan)
	plan = c.plan(Wish{Action: ActionRemove, App: app})
	writeFiles(t, first.path(c), map[string]string{"extra": "again"})
	c.refusesStaleRemoval(plan)
	if c.running() != "two" || read(t, filepath.Join(first.path(c), "extra")) != "again" {
		t.Fatal("the review changed the app or its retained copy")
	}
}

func TestRemovalReviewExpiredByAFinalSaveOnStop(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one")
	c.do(ActionAdd)
	c.note("before")
	plan := c.plan(Wish{Action: ActionRemove, App: app, DeleteData: true})
	apps := c.apps()
	apps.step = func(name string) {
		if name == "stopped to remove" {
			c.note("latest")
		}
	}
	if _, err := apps.Apply(t.Context(), plan.Wish, plan.Digest, nil); !errors.Is(err, ErrPlanChanged) {
		t.Fatal("last save did not expire the removal review", err)
	}
	if c.running() != "one" || c.noted() != "latest" {
		t.Fatal("the previous app and its last save should still be available")
	}
}

func TestRemovalReviewStillAppliesAfterTheOwnerIsKilled(t *testing.T) {
	for _, test := range []struct {
		step int
		name string
	}{
		{3, "pointer removed"}, {4, "data settled"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := newComputer(t)
			c.offer(1, "one")
			c.do(ActionAdd)
			c.note("before")
			root := c.look().path(c)
			wish := Wish{Action: ActionRemove, App: app, DeleteData: true}
			if step, stopped := c.killAt(wish, test.step); !stopped || step != test.name {
				t.Fatalf("stopped at %q, want %q", step, test.name)
			}
			c.note("latest")
			if test.step == 4 {
				must(t, os.Mkdir(filepath.Join(root, "new folder"), 0o700))
			}
			if err := c.apps().Recover(t.Context()); !errors.Is(err, appdata.ErrRemovalChanged) {
				t.Fatal("recovery did not report the changed inventory", err)
			}
			must(t, c.apps().Recover(t.Context()))
			must(t, c.apps().Recover(t.Context()))
			if c.noted() != "latest" || c.running() != "" {
				t.Fatal("a later save was deleted or the removed app was restarted")
			}
			if test.step == 4 && !there(filepath.Join(root, "new folder")) {
				t.Fatal("sweep deleted an unreviewed folder")
			}
		})
	}
}
