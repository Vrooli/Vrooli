package integration

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"compute-manager/internal/plain"
	"compute-manager/internal/rental"

	"github.com/vrooli/api-core/folders"
	"github.com/vrooli/api-core/folders/carrier"
	"github.com/vrooli/api-core/nodereach"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	keptv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/kept"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts"
	"google.golang.org/protobuf/types/known/timestamppb"
	_ "modernc.org/sqlite"
)

// carried moves folders between directories that stand for computers. Work is
// done the second time it is asked about, as real work takes a while.
type carried struct {
	Carrier
	t         *testing.T
	computers string
	moves     map[string]*artifactsv1.FolderTransfer
	copies    map[string]*keptv1.KeptCopy
	restores  map[string]*keptv1.KeptRestore
	returns   []carrier.Return
	begun     map[string]int
	fail      map[string]string // the kind of step, and why it fails
	cancelled int
	// waits lets a prepared return wait for its time.
	waits   bool
	files   int64
	leftOut []*artifactsv1.FolderLeftOut
	changed []carrier.Return
	room    int64
	standby *artifactsv1.FolderPlace
}

func digestOf(t *testing.T, folder string) string {
	t.Helper()
	d, _, err := folders.Scan(context.Background(), folder, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d.Contents
}

func (c *carried) copy(from, to string) string {
	c.t.Helper()
	if err := os.CopyFS(to, os.DirFS(from)); err != nil {
		c.t.Fatal(err)
	}
	return digestOf(c.t, to)
}

func (c *carried) move(kind, key string, busy, done artifactsv1.FolderState, carry func() string) *artifactsv1.FolderTransfer {
	m := c.moves[key]
	switch {
	case m == nil:
		c.begun[kind]++
		c.moves[key] = &artifactsv1.FolderTransfer{Id: key, State: busy}
	case m.State != busy:
	case c.fail[kind] != "":
		m.State, m.Reason = carrier.Failed, c.fail[kind]
	default:
		m.State, m.Digest, m.Bytes, m.Files, m.LeftOut = done, carry(), 5, c.files, c.leftOut
	}
	return c.moves[key]
}

func (c *carried) Return(_ context.Context, r carrier.Return) (*artifactsv1.FolderTransfer, error) {
	if strings.Contains(r.Key, ":size:") {
		m := &artifactsv1.FolderTransfer{Id: r.Key, State: carrier.Waiting, Reason: "prepared"}
		c.moves[r.Key] = m
		return m, nil
	}
	c.returns = append(c.returns, r)
	if c.waits && r.LeaveAt.After(time.Now()) {
		c.moves[r.Key] = &artifactsv1.FolderTransfer{Id: r.Key, State: carrier.Waiting, Reason: "prepared", Bytes: 7e9, MeasuredAt: timestamppb.Now()}
		return c.moves[r.Key], nil
	}
	return c.goOn(r), nil
}

func (c *carried) goOn(r carrier.Return) *artifactsv1.FolderTransfer {
	return c.move("return", r.Key, carrier.Returning, carrier.Home, func() string { return c.copy(filepath.Join(c.computers, r.NodeID), r.Here) })
}

func (c *carried) StartReturn(_ context.Context, id string) (*artifactsv1.FolderTransfer, error) {
	c.begun["start"]++
	c.moves[id].State, c.moves[id].Reason = carrier.Returning, ""
	return c.moves[id], nil
}

func (c *carried) ChangeReturn(_ context.Context, id string, at time.Time, standby string, _ int64) (*artifactsv1.FolderTransfer, error) {
	c.changed = append(c.changed, carrier.Return{Key: id, LeaveAt: at, Standby: standby})
	return c.moves[id], nil
}

func (c *carried) Send(_ context.Context, key, node, here, _ string, _ folders.IfThere) (*artifactsv1.FolderTransfer, error) {
	return c.move("send", key, carrier.Sending, carrier.Sent, func() string { return c.copy(here, filepath.Join(c.computers, node)) }), nil
}

func (c *carried) Status(_ context.Context, id string) (*artifactsv1.FolderTransfer, error) {
	if c.moves[id].State == carrier.Returning && c.moves[id].PlaceNodeId == "" {
		for _, r := range c.returns {
			if r.Key == id {
				return c.goOn(r), nil
			}
		}
	}
	if c.moves[id].Reason == "prepared" {
		c.moves[id].Bytes, c.moves[id].MeasuredAt = 7e9, timestamppb.Now()
	}
	return c.moves[id], nil
}

func (c *carried) Cancel(_ context.Context, id string) (*artifactsv1.FolderTransfer, error) {
	c.cancelled++
	return c.moves[id], nil
}

func (c *carried) Places(_ context.Context, bytes int64, _, standby string) ([]*artifactsv1.FolderPlace, error) {
	out := []*artifactsv1.FolderPlace{{Kind: "here", Usable: true}}
	if standby != "" {
		out = append(out, c.standby)
	}
	return out, nil
}

func (c *carried) KeptRoom(_ context.Context, bytes int64) (*keptv1.CheckKeptRoomResponse, error) {
	return &keptv1.CheckKeptRoomResponse{Usable: bytes <= c.room, Reason: "no_room", NeedsBytes: bytes, HasBytes: c.room}, nil
}

func (c *carried) Keep(_ context.Context, key, folder, _ string, days int) (*keptv1.KeptCopy, error) {
	k := c.copies[key]
	switch {
	case k == nil:
		c.begun["keep"]++
		c.copies[key] = &keptv1.KeptCopy{Id: key, State: keptv1.KeptState_KEPT_STATE_COPYING}
	case k.State != keptv1.KeptState_KEPT_STATE_COPYING:
	case c.fail["keep"] != "":
		k.State, k.Reason = keptv1.KeptState_KEPT_STATE_FAILED, c.fail["keep"]
	default:
		k.State, k.DestinationName, k.Bytes = keptv1.KeptState_KEPT_STATE_KEPT, "Backup drive", 5
		k.KeepUntil = timestamppb.New(time.Now().AddDate(0, 0, days))
		k.Digest = c.copy(folder, filepath.Join(c.computers, "kept", strings.ReplaceAll(key, ":", "_")))
	}
	return c.copies[key], nil
}

func (c *carried) KeptCopy(_ context.Context, id string) (*keptv1.KeptCopy, error) {
	return c.copies[id], nil
}

func (c *carried) Restore(_ context.Context, key, id, to string) (*keptv1.KeptRestore, error) {
	if c.restores[key] == nil {
		c.begun["restore"]++
		c.copy(filepath.Join(c.computers, "kept", strings.ReplaceAll(id, ":", "_")), to)
		c.restores[key] = &keptv1.KeptRestore{State: keptv1.KeptRestoreState_KEPT_RESTORE_STATE_RESTORED}
	}
	return c.restores[key], nil
}

func newFiles(t *testing.T) (*Files, *carried) {
	t.Helper()
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "files.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(FilesSchema()); err != nil {
		t.Fatal(err)
	}
	c := &carried{
		t: t, files: 1, computers: filepath.Join(dir, "computers"), room: 10e9, fail: map[string]string{}, begun: map[string]int{},
		moves: map[string]*artifactsv1.FolderTransfer{}, copies: map[string]*keptv1.KeptCopy{}, restores: map[string]*keptv1.KeptRestore{},
	}
	if err := os.MkdirAll(filepath.Join(c.computers, "node-old", "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.computers, "node-old", "out", "film"), []byte("frame"), 0o644); err != nil {
		t.Fatal(err)
	}
	return &Files{
		DB: db, Carrier: c, Dir: filepath.Join(dir, "passing"),
		Node:    func(_ context.Context, id string) (string, error) { return "node-" + id, nil },
		Standby: func(context.Context) (string, error) { return "harbor", nil },
	}, c
}

func copyUntilDone(t *testing.T, f *Files, key string, from, to rental.Place) rental.Copy {
	t.Helper()
	for range 10 {
		got, err := f.Copy(context.Background(), key, from, to)
		if err != nil {
			t.Fatal(err)
		}
		if got.Done {
			return got
		}
	}
	t.Fatal("it never finished")
	return rental.Copy{}
}

func requireNothingPassing(t *testing.T, f *Files) {
	t.Helper()
	if left, err := os.ReadDir(f.Dir); err != nil || len(left) != 0 {
		t.Fatalf("this computer still holds %v (%v)", left, err)
	}
}

func TestAnEndedRentalsFilesAreKeptAndGoToTheNextOne(t *testing.T) { // [REQ:COMPUTEM-P2-004]
	f, c := newFiles(t)
	old, kept, next := rental.Place{Kind: "rental", ID: "old"}, rental.Place{Kind: "kept", ID: "old"}, rental.Place{Kind: "rental", ID: "next"}
	got := copyUntilDone(t, f, "end:old", old, kept)
	if !got.Verified || got.Place != "Backup drive" || got.Bytes != 5 || time.Until(got.KeptUntil) < 29*24*time.Hour {
		t.Fatalf("%+v", got)
	}
	requireNothingPassing(t, f)
	if r := c.returns[0]; r.Standby != "harbor" || r.There != carrier.Everything {
		t.Fatalf("when this computer goes off meanwhile, the files have nowhere to wait: %+v", r)
	}
	copyUntilDone(t, f, "end:old", old, kept)

	copyUntilDone(t, f, "back:next", kept, next)
	requireNothingPassing(t, f)
	if digestOf(t, filepath.Join(c.computers, "node-next")) != digestOf(t, filepath.Join(c.computers, "node-old")) {
		t.Fatal("the next computer got other files")
	}
	for kind, n := range c.begun {
		if n != 1 {
			t.Fatalf("%s started %d times", kind, n)
		}
	}
}

func TestOnlyTheHalfThatFailedIsDoneAgain(t *testing.T) { // [REQ:COMPUTEM-P2-004]
	f, c := newFiles(t)
	old, next := rental.Place{Kind: "rental", ID: "old"}, rental.Place{Kind: "rental", ID: "next"}
	c.fail["send"] = "no_room"
	var err error
	for range 5 {
		if _, err = f.Copy(context.Background(), "move:1", old, next); err != nil {
			break
		}
	}
	if err == nil || !strings.Contains(err.Error(), "no room") {
		t.Fatalf("it says %v", err)
	}
	delete(c.fail, "send")
	copyUntilDone(t, f, "move:1", old, next)
	if c.begun["return"] != 1 || c.begun["send"] != 2 {
		t.Fatalf("%v", c.begun)
	}
}

func TestFilesThatChangedOnTheWayAreNotCalledCopied(t *testing.T) { // [REQ:COMPUTEM-P2-004]
	f, c := newFiles(t)
	old, kept := rental.Place{Kind: "rental", ID: "old"}, rental.Place{Kind: "kept", ID: "old"}
	for c.begun["keep"] == 0 {
		if _, err := f.Copy(context.Background(), "end:old", old, kept); err != nil {
			t.Fatal(err)
		}
	}
	here := c.returns[0].Here
	if err := os.WriteFile(filepath.Join(here, "out", "film"), []byte("wrong"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := f.Copy(context.Background(), "end:old", old, kept); err == nil || got.Done {
		t.Fatalf("a changed copy passed: %+v", got)
	}
	copyUntilDone(t, f, "end:old", old, kept)
}

func TestNoRoomIsSaidBeforeACopyStarts(t *testing.T) {
	f, c := newFiles(t)
	old, kept := rental.Place{Kind: "rental", ID: "old"}, rental.Place{Kind: "kept", ID: "old"}
	bytes, takes, err := f.Plan(context.Background(), old, kept)
	if err != nil || bytes != 7e9 || takes < carrier.Takes(7e9) {
		t.Fatalf("%d bytes in %v: %v", bytes, takes, err)
	}
	c.room = 1e9
	if _, _, err := f.Plan(context.Background(), old, kept); err == nil || !strings.Contains(err.Error(), "7.0 GB") || !strings.Contains(err.Error(), "1.0 GB") {
		t.Fatalf("it says %v", err)
	}
	if c.cancelled != 2 || len(c.begun) != 0 {
		t.Fatalf("asking left something behind: %d called off, %v started", c.cancelled, c.begun)
	}
	if _, _, err := f.Plan(context.Background(), kept, rental.Place{Kind: "rental", ID: "next"}); err == nil {
		t.Fatal("it promised files that nobody kept")
	}
}

type bucket struct{ err error }

func (b bucket) Room(context.Context, int64) (string, *sharedv1.Money, error) {
	return "Provider storage", &sharedv1.Money{}, b.err
}

// awayApps is a Bridge and a Data Backup Manager that fail in their own words.
type awayApps struct {
	*carried
	bridge, backups error
}

func (a awayApps) Places(ctx context.Context, bytes int64, here, standby string) ([]*artifactsv1.FolderPlace, error) {
	if a.bridge != nil {
		return nil, a.bridge
	}
	return a.carried.Places(ctx, bytes, here, standby)
}

func (a awayApps) KeptRoom(context.Context, int64) (*keptv1.CheckKeptRoomResponse, error) {
	return nil, a.backups
}

func TestAnotherAppsOwnWordsNeverReachThePage(t *testing.T) {
	raw := errors.New(`exec: "vrooli": executable file not found in $PATH`)
	for want, a := range map[string]awayApps{
		"Bridge does not answer":             {bridge: &nodereach.Error{Kind: nodereach.ErrBridgeUnavailable, Err: raw}},
		"Bridge could not do it just now":    {bridge: &nodereach.Error{Kind: nodereach.ErrTransport, Detail: raw.Error(), Err: raw}},
		"the folder is outside its files":    {bridge: &nodereach.Error{Kind: nodereach.ErrInvalidRequest, Final: true, Detail: "the folder is outside its files", Err: raw}},
		"Data Backup Manager is not running": {backups: &carrier.Error{Says: "Data Backup Manager is not running", Cause: raw}},
	} {
		f, c := newFiles(t)
		a.carried = c
		f.Carrier = a
		_, offer := f.Outlook(t.Context(), "", 1)
		_, _, plan := f.Plan(t.Context(), rental.Place{Kind: "rental", ID: "old"}, rental.Place{Kind: "kept", ID: "old"})
		for where, err := range map[string]error{"offer": offer, "plan": plan} {
			if err == nil || plain.Of(err, plain.Fault) != want {
				t.Errorf("%s: %v, want %q", where, err, want)
			}
		}
	}
	f, _ := newFiles(t)
	f.Standby = func(context.Context) (string, error) { return "", raw }
	if out, err := f.Outlook(t.Context(), "", 1); err != nil || strings.Contains(out.Off.Why, "exec") {
		t.Errorf("%q (%v)", out.Off.Why, err)
	}
}

func TestWhereFilesWaitWhileThisComputerIsOff(t *testing.T) {
	f, c := newFiles(t)
	where := func() rental.WhileOff {
		t.Helper()
		w, err := f.Outlook(context.Background(), "any", 1e9)
		if err != nil || w.Cannot != "" {
			t.Fatal(w, err)
		}
		return w.Off
	}
	c.standby = &artifactsv1.FolderPlace{Kind: "standby", Name: "Harbor", Usable: true}
	if w := where(); w.Where != "watcher" || w.Place != "Harbor" {
		t.Fatalf("%+v", w)
	}
	c.standby = &artifactsv1.FolderPlace{Kind: "standby", Name: "Harbor", Reason: "no_room"}
	if w := where(); w.Where != "lost" || !strings.Contains(w.Why, "Harbor") {
		t.Fatalf("%+v", w)
	}
	f.Storage = func(string) ProviderStorage { return bucket{} }
	if w := where(); w.Where != "provider" {
		t.Fatalf("%+v", w)
	}
	f.Storage = func(string) ProviderStorage { return bucket{errors.New("full")} }
	f.Standby = func(context.Context) (string, error) { return "", nil }
	if w := where(); w.Where != "lost" {
		t.Fatalf("%+v", w)
	}
}

func TestAPreparedCopyLeavesByItselfAndIsFoundAgain(t *testing.T) {
	f, c := newFiles(t)
	c.waits = true
	now := time.Now()
	f.Now = func() time.Time { return now }
	old, kept := rental.Place{Kind: "rental", ID: "old"}, rental.Place{Kind: "kept", ID: "old"}
	prepare := func(at time.Time) rental.Prepared {
		t.Helper()
		got, err := f.Prepare(context.Background(), "clock:old", old, kept, at)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	at := now.Add(5 * time.Hour)
	if got := prepare(at); got.Bytes != 7e9 || got.MeasuredAt.IsZero() || got.Takes != carrier.Takes(7e9) {
		t.Fatalf("%+v", got)
	}
	if r := c.returns[0]; !r.LeaveAt.Equal(at) || r.Standby != "harbor" || r.There != carrier.Everything {
		t.Fatalf("ordered %+v", r)
	}
	prepare(at)
	if len(c.changed) != 0 {
		t.Fatal("the same order was changed")
	}
	prepare(at.Add(-time.Hour))
	if len(c.returns) != 1 || len(c.changed) != 1 || !c.changed[0].LeaveAt.Equal(at.Add(-time.Hour)) {
		t.Fatalf("ordered %d times, changed %+v", len(c.returns), c.changed)
	}

	// Off for a week. The rental ended, Bridge has forgotten its computer, and
	// the files are on the one that keeps watch.
	now = now.Add(7 * 24 * time.Hour)
	f.since = time.Time{}
	f.Node = func(context.Context, string) (string, error) { return "", errors.New("no such computer") }
	m := c.moves[c.returns[0].Key]
	m.Reason, m.PlaceNodeId, m.PlaceName = "held", "harbor", "Harbor"
	if _, err := f.Copy(context.Background(), "clock:another", rental.Place{Kind: "kept", ID: "x"}, kept); err == nil {
		t.Fatal("copied files nobody kept")
	}
	got, err := f.Copy(context.Background(), "clock:old", old, kept)
	if err != nil || !got.Away || got.Place != "Harbor" || got.Done {
		t.Fatalf("%+v %v", got, err)
	}
	m.State, m.Reason, m.PlaceNodeId = carrier.Returning, "", ""
	if got := copyUntilDone(t, f, "clock:old", old, kept); !got.Verified {
		t.Fatalf("%+v", got)
	}
	if c.cancelled != 0 {
		t.Fatal("files that were waited for were called off")
	}
}

func TestACopyStartsNowWhenItsRentalEndsSooner(t *testing.T) {
	f, c := newFiles(t)
	c.waits = true
	old, kept := rental.Place{Kind: "rental", ID: "old"}, rental.Place{Kind: "kept", ID: "old"}
	if _, err := f.Prepare(context.Background(), "k", old, kept, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	copyUntilDone(t, f, "k", old, kept)
	if c.begun["start"] != 1 || len(c.returns) != 1 {
		t.Fatalf("%v, ordered %d times", c.begun, len(c.returns))
	}
}

func TestADroppedCopyLeavesNothing(t *testing.T) {
	f, c := newFiles(t)
	c.waits = true
	old, kept := rental.Place{Kind: "rental", ID: "old"}, rental.Place{Kind: "kept", ID: "old"}
	if _, err := f.Prepare(context.Background(), "k", old, kept, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := f.Drop(context.Background(), "k"); err != nil {
			t.Fatal(err)
		}
	}
	requireNothingPassing(t, f)
	if c.cancelled != 1 {
		t.Fatalf("called off %d times", c.cancelled)
	}
}

func TestWhatIsHomeAlreadyIsNotKeptAgain(t *testing.T) {
	for name, files := range map[string]int64{"nothing else": 0, "something else": 1} {
		t.Run(name, func(t *testing.T) {
			f, c := newFiles(t)
			c.leftOut, c.files = []*artifactsv1.FolderLeftOut{{Path: "task-1", Why: folders.AlreadyHome}}, files
			old, kept := rental.Place{Kind: "rental", ID: "old"}, rental.Place{Kind: "kept", ID: "old"}
			for range 2 { // Asked again, it says the same.
				if got := copyUntilDone(t, f, "end:old", old, kept); !got.Home || got.Empty != (files == 0) || !got.Verified {
					t.Fatalf("%+v", got)
				}
			}
			if !c.returns[0].LeaveOutHome || c.begun["keep"] != int(files) {
				t.Fatalf("asked %+v, kept %d times", c.returns[0], c.begun["keep"])
			}
			requireNothingPassing(t, f)
			if _, _, err := f.Plan(context.Background(), kept, rental.Place{Kind: "rental", ID: "next"}); (err != nil) != (files == 0) {
				t.Fatalf("a copy of nothing cannot be brought back: %v", err)
			}
		})
	}
}

func TestAMoveToAnotherComputerTakesEverything(t *testing.T) {
	f, c := newFiles(t)
	copyUntilDone(t, f, "move:1", rental.Place{Kind: "rental", ID: "old"}, rental.Place{Kind: "rental", ID: "next"})
	if c.returns[0].LeaveOutHome {
		t.Fatal("the next computer would lack the folders of its tasks")
	}
}
