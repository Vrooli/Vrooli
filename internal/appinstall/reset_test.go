package appinstall

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/appdata"
)

func resetFixture(t *testing.T) *computer {
	t.Helper()
	c := newComputer(t)
	c.offer(1, "one")
	c.do(ActionAdd)
	writeFiles(t, dataIn(c.home), map[string]string{"notes": "mine", "db/keep.txt": "still"})
	return c
}

func TestResetKeepsACopyByDefaultAndPutBackRestoresIt(t *testing.T) {
	c := resetFixture(t)
	outcome, err := c.ask(Wish{Action: ActionReset})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(outcome.Sentence, "starts again") || !strings.Contains(outcome.Sentence, "kept") {
		t.Fatalf("sentence = %q", outcome.Sentence)
	}
	if _, err := os.Stat(filepath.Join(dataIn(c.home), "notes")); !os.IsNotExist(err) {
		t.Fatalf("live data was not cleared: %v", err)
	}
	copies := c.copies()
	if len(copies) != 1 || copies[0].Why != appdata.WhyReset || !copies[0].Mine() {
		t.Fatalf("copies = %+v", copies)
	}
	if stopped := read(t, c.runtime.state+".stopped"); stopped != "true" {
		t.Fatalf("app was not stopped before its data moved (record=%q)", stopped)
	}
	if c.running() == "" {
		t.Fatal("the reset app did not start again")
	}
	if _, err := c.ask(Wish{Action: ActionGoBack, DataCopy: copies[0].ID()}); err != nil {
		t.Fatal(err)
	}
	if got := c.data("notes"); got != "mine" {
		t.Fatalf("restored notes = %q", got)
	}
	if got := c.data(filepath.Join("db", "keep.txt")); got != "still" {
		t.Fatalf("restored nested data = %q", got)
	}
}

func TestResetWithExplicitDeleteRemovesLiveDataAndCopies(t *testing.T) {
	c := resetFixture(t)
	if _, err := c.ask(Wish{Action: ActionReset}); err != nil {
		t.Fatal(err)
	}
	plan := c.plan(Wish{Action: ActionReset, App: app, DeleteData: true})
	if !strings.Contains(strings.Join(plan.Sentences, " "), "cannot be undone") {
		t.Fatalf("sentences = %q", plan.Sentences)
	}
	if _, err := c.apps().Apply(context.Background(), plan.Wish, plan.Digest, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dataIn(c.home)); !os.IsNotExist(err) {
		t.Fatalf("saved data still exists: %v", err)
	}
	if copies := c.copies(); len(copies) != 0 {
		t.Fatalf("copies survived explicit delete: %+v", copies)
	}
	if stopped := read(t, c.runtime.state+".stopped"); stopped != "true" {
		t.Fatalf("app was not stopped before its data was deleted (record=%q)", stopped)
	}
	if c.running() == "" {
		t.Fatal("the reset app did not start again")
	}
}

func TestResetRefusesWithoutRoomAndLeavesDataAlone(t *testing.T) {
	c := resetFixture(t)
	c.room = 1
	plan := c.plan(Wish{Action: ActionReset, App: app})
	if plan.Blocked == "" || !strings.Contains(plan.Blocked, "Free at least") {
		t.Fatalf("plan = %+v", plan)
	}
	if _, err := c.apps().Apply(context.Background(), plan.Wish, plan.Digest, nil); !errors.Is(err, ErrBlocked) {
		t.Fatalf("apply = %v", err)
	}
	if got := c.data("notes"); got != "mine" {
		t.Fatalf("notes = %q", got)
	}
	if copies := c.copies(); len(copies) != 0 {
		t.Fatalf("copies = %+v", copies)
	}
}

func TestResetRefusesAnOwnApp(t *testing.T) {
	c := newComputer(t)
	writeFiles(t, c.appDir(), appFiles("mine"))
	c.offer(1, "one")
	if _, err := c.try(ActionReset); !errors.Is(err, ErrBlocked) {
		t.Fatalf("reset own app = %v", err)
	}
}

func TestResetRestartsTheSameReleaseWhenInterruptedAfterStop(t *testing.T) {
	c := resetFixture(t)
	// The intent is on record before the writer stops. A program that stops here
	// leaves a record that the next recovery restarts the same release.
	installed := c.look().Installed
	if installed == nil {
		t.Fatal("no installed release")
	}
	if err := c.apps().dataOf(app).WriteTry(appdata.Try{
		Release: installed.ID, ReleasedAt: installed.ReleasedAt, WasRunning: true, SameRelease: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := c.apps().Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c.running() == "" {
		t.Fatal("recovery did not restart the release")
	}
	if _, found, err := c.apps().dataOf(app).ReadTry(); err != nil || found {
		t.Fatalf("try record = found %v, %v", found, err)
	}
	if _, err := os.Stat(filepath.Join(c.home, ".vrooli", "apps", app, appdata.TryFile)); err == nil {
		t.Fatalf("try record remains after recovery")
	}
}
