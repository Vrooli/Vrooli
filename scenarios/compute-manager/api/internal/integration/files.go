package integration

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"compute-manager/internal/plain"
	"compute-manager/internal/rental"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/folders"
	"github.com/vrooli/api-core/folders/carrier"
	"github.com/vrooli/api-core/nodereach"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	keptv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/kept"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts"
)

//go:embed files.sql
var filesSchema string

// FilesSchema is the table of file copies.
func FilesSchema() string { return filesSchema }

const (
	keptDays = 30
	// forgotten is how long a copy nobody asks for keeps its half of the
	// files on this computer.
	forgotten = 3 * 24 * time.Hour
	// sizing is how long a review waits for a computer to say how much it
	// holds. It answers within seconds when it is on.
	sizing = 12 * time.Second
	// oneDay is far enough away that a return prepared only to be measured
	// never leaves: it is prepared anew, or called off, long before.
	oneDay = 24 * time.Hour
)

// Carrier moves folders between computers and keeps copies of them.
type Carrier interface {
	Send(ctx context.Context, key, nodeID, here, there string, ifThere folders.IfThere) (*artifactsv1.FolderTransfer, error)
	Return(ctx context.Context, r carrier.Return) (*artifactsv1.FolderTransfer, error)
	Status(ctx context.Context, id string) (*artifactsv1.FolderTransfer, error)
	StartReturn(ctx context.Context, id string) (*artifactsv1.FolderTransfer, error)
	ChangeReturn(ctx context.Context, id string, leaveAt time.Time, standby string, expectBytes int64) (*artifactsv1.FolderTransfer, error)
	Cancel(ctx context.Context, id string) (*artifactsv1.FolderTransfer, error)
	Places(ctx context.Context, bytes int64, here, standby string) ([]*artifactsv1.FolderPlace, error)
	Keep(ctx context.Context, key, folder, name string, days int) (*keptv1.KeptCopy, error)
	KeptCopy(ctx context.Context, id string) (*keptv1.KeptCopy, error)
	KeptRoom(ctx context.Context, bytes int64) (*keptv1.CheckKeptRoomResponse, error)
	Restore(ctx context.Context, key, copyID, to string) (*keptv1.KeptRestore, error)
}

// Files copies the files of rented computers for the rental engine. They pass
// through a folder on this computer: Bridge carries them here, and Data Backup
// Manager keeps them.
type Files struct {
	DB      database.SQLExecutor
	Carrier Carrier
	// Node is Bridge's id for the computer of a rental.
	Node func(ctx context.Context, rentalID string) (string, error)
	// Standby is Bridge's id for the computer that takes files while this one
	// is off, or empty.
	Standby func(ctx context.Context) (string, error)
	// Storage is what a provider offers for files after a computer is gone. Nil,
	// or a nil answer, means that it offers nothing.
	Storage func(providerID string) ProviderStorage
	// Dir is where files pass through on this computer.
	Dir string
	Now func() time.Time

	mu sync.Mutex
	// since is when this program first copied something.
	since time.Time
}

var _ rental.Copier = (*Files)(nil)

// ProviderStorage holds a rental's files at its provider when no computer of
// this person can take them.
type ProviderStorage interface {
	// Room says whether this many bytes fit, and what a day of them costs.
	Room(ctx context.Context, bytes int64) (name string, perDay *sharedv1.Money, err error)
}

// Outlook implements rental.Copier.
func (f *Files) Outlook(ctx context.Context, providerID string, bytes int64) (rental.Outlook, error) {
	out := rental.Outlook{Off: rental.WhileOff{Where: "lost", Why: "no other computer is chosen to keep watch"}}
	standby, err := f.Standby(ctx)
	if err != nil {
		slog.Warn("the computer that keeps watch is not known", "error", err)
		out.Off.Why = "it cannot be read which computer keeps watch"
	}
	places, err := f.Carrier.Places(ctx, bytes, f.Dir, standby)
	if err != nil {
		return out, plainly(err)
	}
	for _, p := range places {
		switch {
		case p.GetKind() == "here" && !p.GetUsable():
			out.Cannot = noRoomHere(p)
		case p.GetKind() == "standby" && p.GetUsable():
			out.Off = rental.WhileOff{Where: "watcher", Place: p.GetName()}
		case p.GetKind() == "standby" && standby != "":
			out.Off.Why = p.GetName() + " cannot take them: " + words(p.GetReason(), p.GetReasonDetail())
		}
	}
	if out.Off.Where == "lost" && f.Storage != nil {
		if storage := f.Storage(providerID); storage != nil {
			if name, perDay, err := storage.Room(ctx, bytes); err == nil {
				out.Off = rental.WhileOff{Where: "provider", Place: name, PerDay: perDay}
			}
		}
	}
	room, err := f.Carrier.KeptRoom(ctx, bytes)
	if err != nil {
		return out, plainly(err)
	}
	out.Place = room.GetDestinationName()
	if err := keptRoom(room); err != nil && out.Cannot == "" {
		out.Cannot = plain.Of(err, plain.Fault)
	}
	return out, nil
}

func noRoomHere(p *artifactsv1.FolderPlace) string {
	return fmt.Sprintf("they need %s on this computer, and %s is free", size(p.GetNeedsBytes()), size(p.GetHasBytes()))
}

func keptRoom(room *keptv1.CheckKeptRoomResponse) error {
	switch {
	case room.GetUsable():
		return nil
	case room.GetReason() == "no_destination":
		return plain.New("no backup drive can be reached. Data Backup Manager needs one")
	}
	return plain.Errorf("they need %s on a backup drive, and %s is free", size(room.GetNeedsBytes()), size(room.GetHasBytes()))
}

// MachineNode finds Bridge's current id for a machine it joined.
func MachineNode(ctx context.Context, bridge *nodereach.Client, machineID string) (string, error) {
	if machineID == "" {
		return "", plain.New("it has not joined yet")
	}
	machine, err := bridge.GetMachine(ctx, machineID, quick)
	if err != nil {
		return "", unanswered("Bridge does not answer", err)
	}
	for _, link := range machine.GetMachine().GetNodeLineage() {
		if link.GetCurrent() {
			return link.GetNodeId(), nil
		}
	}
	return "", plain.New("it has not joined yet")
}

func (f *Files) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

// fileCopy is one copy and how far it got.
type fileCopy struct {
	Key       string
	From, To  rental.Place
	InFailed  int
	OutFailed int
	KeptID    string
	Place     string
	Bytes     int64
	KeptUntil time.Time
	Done      bool
	StartedAt time.Time
	DoneAt    time.Time
	// NodeID is the computer the files come from. Bridge may not know it any
	// more when they arrive. LeaveAt and Standby are the order it has, and
	// MoveID is Bridge's name for the move.
	NodeID, Standby, MoveID string
	LeaveAt                 time.Time

	// away is where the files are whole already, and left how much longer that
	// takes.
	away string
	left time.Duration
	// home means that folders were left out because they are home already, and
	// nothing that there was no other file.
	home, nothing bool
}

// step names one half of the copy to the app that does it.
func (c *fileCopy) step(name string, failed int) string {
	return fmt.Sprintf("compute-manager:%s:%s:%d", c.Key, name, failed)
}

var errUnmeasured = plain.New("that computer did not say how much it holds. Is it on?")

// Plan implements rental.Copier.
func (f *Files) Plan(ctx context.Context, from, to rental.Place) (int64, time.Duration, error) {
	var bytes int64
	var err error
	switch from.Kind {
	case "rental":
		bytes, err = f.size(ctx, from.ID, to.Kind == "kept")
	case "kept":
		var c *keptv1.KeptCopy
		if c, err = f.kept(ctx, from.ID); err == nil {
			bytes = c.GetBytes()
		}
	default:
		err = plain.Errorf("files cannot be copied from a %s", from.Kind)
	}
	if err != nil {
		return 0, 0, err
	}
	// Room is said now, and not found out in the middle.
	places, err := f.Carrier.Places(ctx, bytes, f.Dir, "")
	if err != nil {
		return 0, 0, plainly(err)
	}
	for _, p := range places {
		if p.GetKind() == "here" && !p.GetUsable() {
			return 0, 0, plain.New(noRoomHere(p))
		}
	}
	takes := carrier.Takes(bytes)
	switch to.Kind {
	case "kept":
		room, err := f.Carrier.KeptRoom(ctx, bytes)
		if err != nil {
			return 0, 0, plainly(err)
		}
		if err := keptRoom(room); err != nil {
			return 0, 0, err
		}
	case "rental":
		if from.Kind == "rental" {
			takes *= 2 // Here, and on to the next one.
		}
	default:
		return 0, 0, plain.Errorf("files cannot be copied to a %s", to.Kind)
	}
	return bytes, takes, nil
}

// size asks a computer how much it holds. A return that is only prepared
// answers that, and is called off again.
func (f *Files) size(ctx context.Context, rentalID string, leaveOutHome bool) (int64, error) {
	node, err := f.Node(ctx, rentalID)
	if err != nil {
		return 0, err
	}
	now := f.now()
	asked, err := f.Carrier.Return(ctx, carrier.Return{
		Key: fmt.Sprintf("compute-manager:size:%s:%d", node, now.UnixNano()), NodeID: node, There: carrier.Everything,
		Here: filepath.Join(f.Dir, "size-"+node), LeaveAt: now.Add(oneDay), LeaveOutHome: leaveOutHome,
	})
	if err != nil {
		return 0, plainly(err)
	}
	defer func() {
		done, cancel := context.WithTimeout(context.WithoutCancel(ctx), quick)
		defer cancel()
		_, _ = f.Carrier.Cancel(done, asked.GetId())
	}()
	wait, cancel := context.WithTimeout(ctx, sizing)
	defer cancel()
	for {
		if asked.GetState() == carrier.Failed {
			return 0, plain.New(saying(asked))
		}
		if asked.GetReason() == "prepared" && asked.GetMeasuredAt() != nil {
			return asked.GetBytes(), nil
		}
		select {
		case <-wait.Done():
			return 0, errUnmeasured
		case <-time.After(250 * time.Millisecond):
		}
		if asked, err = f.Carrier.Status(wait, asked.GetId()); err != nil {
			if wait.Err() != nil {
				return 0, errUnmeasured
			}
			return 0, plainly(err)
		}
	}
}

// kept is the newest whole copy of a rental's files.
func (f *Files) kept(ctx context.Context, rentalID string) (*keptv1.KeptCopy, error) {
	var id string
	err := f.DB.QueryRowContext(ctx, `SELECT kept_id FROM rental_file_copies WHERE to_kind = 'kept' AND to_id = ? AND done = 1 AND kept_id <> '' ORDER BY done_at DESC LIMIT 1`, rentalID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, plain.New("no copy of its files was kept")
	}
	if err != nil {
		return nil, err
	}
	c, err := f.Carrier.KeptCopy(ctx, id)
	if err != nil {
		return nil, plainly(err)
	}
	if c.GetState() != keptv1.KeptState_KEPT_STATE_KEPT {
		return nil, plain.New("the copy of its files is no longer kept")
	}
	return c, nil
}

// Copy implements rental.Copier. Each call does the next step of the copy and
// returns, so the engine sees it move. A half that failed for good is an
// error, and the next call does that half again, not the other one.
func (f *Files) Copy(ctx context.Context, key string, from, to rental.Place) (rental.Copy, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, err := f.open(ctx, key, from, to)
	if err != nil {
		return rental.Copy{}, err
	}
	if c.Done && c.MoveID != "" {
		if moved, err := f.Carrier.Status(ctx, c.MoveID); err == nil {
			c.home = leftHome(moved)
		}
	}
	if !c.Done {
		err := f.next(ctx, c)
		if saveErr := f.save(ctx, c); saveErr != nil {
			return rental.Copy{}, errors.Join(err, saveErr)
		}
		if !c.Done {
			return rental.Copy{Away: c.away != "", Left: c.left, Place: c.away, Bytes: c.Bytes}, err
		}
	}
	// Every step reads the files back before it says it is done.
	return rental.Copy{Done: c.Done, Verified: c.Done, Place: c.Place, Bytes: c.Bytes, KeptUntil: c.KeptUntil, Empty: c.To.Kind == "kept" && c.KeptID == "", Home: c.home}, nil
}

type stepFailed struct{ why string }

func (e *stepFailed) Error() string { return e.why }
func (e *stepFailed) Plain() string { return e.why }

// passing is where the files of one copy are on this computer.
func (f *Files) passing(c *fileCopy) string {
	sum := sha256.Sum256([]byte(c.Key))
	return filepath.Join(f.Dir, hex.EncodeToString(sum[:8]))
}

func (f *Files) next(ctx context.Context, c *fileCopy) error {
	dir := f.passing(c)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	files := filepath.Join(dir, "files")
	var digest string
	var err error
	var failed *stepFailed
	switch c.From.Kind {
	case "rental":
		digest, err = f.fetch(ctx, c, files)
	case "kept":
		digest, err = f.restore(ctx, c, files)
	default:
		err = plain.Errorf("files cannot be copied from a %s", c.From.Kind)
	}
	if errors.As(err, &failed) {
		c.InFailed++
		c.MoveID, c.away = "", ""
		return errors.Join(err, folders.RemoveTree(dir))
	}
	if err != nil || digest == "" {
		return err
	}
	c.away = "this computer"
	var arrived string
	switch {
	case c.To.Kind == "kept" && c.nothing:
		arrived = digest // There is nothing to keep.
	case c.To.Kind == "kept":
		arrived, err = f.keep(ctx, c, files)
	case c.To.Kind == "rental":
		arrived, err = f.deliver(ctx, c, files)
	default:
		err = plain.Errorf("files cannot be copied to a %s", c.To.Kind)
	}
	if err == nil && arrived != "" && arrived != digest {
		// They changed while they were on this computer.
		c.InFailed++
		c.OutFailed++
		c.MoveID, c.away = "", ""
		return errors.Join(plain.New("what arrived is not what left. It is copied again"), folders.RemoveTree(dir))
	}
	if errors.As(err, &failed) {
		c.OutFailed++
	}
	if err != nil || arrived == "" {
		return err
	}
	c.Done, c.DoneAt = true, f.now()
	return folders.RemoveTree(dir)
}

// Prepare implements rental.Copier.
func (f *Files) Prepare(ctx context.Context, key string, from, to rental.Place, at time.Time) (rental.Prepared, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, err := f.open(ctx, key, from, to)
	if err != nil {
		return rental.Prepared{}, err
	}
	dir := f.passing(c)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return rental.Prepared{}, err
	}
	moved, err := f.order(ctx, c, filepath.Join(dir, "files"), at)
	if err != nil {
		return rental.Prepared{}, plainly(err)
	}
	if standby := f.standbyFor(ctx, c.NodeID); moved.GetReason() == "prepared" && (at.Sub(c.LeaveAt).Abs() >= time.Minute || standby != c.Standby) {
		if moved, err = f.Carrier.ChangeReturn(ctx, c.MoveID, at, standby, 0); err != nil {
			return rental.Prepared{}, plainly(err)
		}
		c.LeaveAt, c.Standby = at, standby
	}
	if moved.GetState() == carrier.Failed {
		c.InFailed++
		c.MoveID = ""
		return rental.Prepared{}, errors.Join(plain.New(saying(moved)), f.save(ctx, c))
	}
	out := rental.Prepared{Bytes: moved.GetBytes(), Takes: carrier.Takes(moved.GetBytes())}
	if moved.GetMeasuredAt() != nil {
		out.MeasuredAt = moved.GetMeasuredAt().AsTime()
	}
	return out, f.save(ctx, c)
}

// standbyFor is the computer that takes a node's files while this one is off.
func (f *Files) standbyFor(ctx context.Context, node string) string {
	if standby, err := f.Standby(ctx); err == nil && standby != node {
		return standby
	}
	return ""
}

// order asks for a rental's files at a time, or reads the order it gave.
func (f *Files) order(ctx context.Context, c *fileCopy, to string, at time.Time) (*artifactsv1.FolderTransfer, error) {
	if c.NodeID == "" {
		node, err := f.Node(ctx, c.From.ID)
		if err != nil {
			return nil, err
		}
		c.NodeID = node
	}
	if c.MoveID != "" {
		return f.Carrier.Status(ctx, c.MoveID)
	}
	standby := f.standbyFor(ctx, c.NodeID)
	moved, err := f.Carrier.Return(ctx, carrier.Return{Key: c.step("return", c.InFailed), NodeID: c.NodeID, There: carrier.Everything, Here: to, LeaveAt: at, Standby: standby, LeaveOutHome: c.To.Kind == "kept"})
	if err == nil {
		c.MoveID, c.LeaveAt, c.Standby = moved.GetId(), at, standby
	}
	return moved, err
}

// fetch brings a rental's files here. Like every step it answers with the
// digest of the files once they are there, and with nothing until then. When
// this computer goes off meanwhile, they wait on the standby computer.
func (f *Files) fetch(ctx context.Context, c *fileCopy, to string) (string, error) {
	moved, err := f.order(ctx, c, to, f.now())
	if err == nil && moved.GetReason() == "prepared" {
		moved, err = f.Carrier.StartReturn(ctx, c.MoveID)
	}
	if moved.GetPlaceNodeId() != "" {
		c.away, c.Bytes = moved.GetPlaceName(), moved.GetBytes()
	}
	c.left = max(carrier.Takes(moved.GetBytes()-moved.GetDoneBytes())-4*time.Minute, 0)
	c.home, c.nothing = leftHome(moved), moved.GetFiles() == 0
	return f.arrived(c, moved, err, carrier.Home)
}

// leftHome says whether a computer kept back folders that are home already.
func leftHome(moved *artifactsv1.FolderTransfer) bool {
	return slices.ContainsFunc(moved.GetLeftOut(), func(l *artifactsv1.FolderLeftOut) bool { return l.GetWhy() == folders.AlreadyHome })
}

// Drop implements rental.Copier.
func (f *Files) Drop(ctx context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, err := scanCopy(f.DB.QueryRowContext(ctx, `SELECT `+copyColumns+` FROM rental_file_copies WHERE key = ?`, key))
	if errors.Is(err, sql.ErrNoRows) || err == nil && c.Done {
		return nil
	}
	if err != nil {
		return err
	}
	return f.forget(ctx, c)
}

// forget calls off a copy that is not done, and removes what it left here.
func (f *Files) forget(ctx context.Context, c *fileCopy) error {
	if c.MoveID != "" {
		var failed *nodereach.Error
		if _, err := f.Carrier.Cancel(ctx, c.MoveID); err != nil && (!errors.As(err, &failed) || !failed.Final) {
			return plainly(err)
		}
	}
	if err := folders.RemoveTree(f.passing(c)); err != nil {
		return err
	}
	_, err := f.DB.ExecContext(ctx, `DELETE FROM rental_file_copies WHERE key = ?`, c.Key)
	return err
}

func (f *Files) deliver(ctx context.Context, c *fileCopy, from string) (string, error) {
	node, err := f.Node(ctx, c.To.ID)
	if err != nil {
		return "", err
	}
	moved, err := f.Carrier.Send(ctx, c.step("send", c.OutFailed), node, from, carrier.Everything, folders.IfThereRefuse)
	return f.arrived(c, moved, err, carrier.Sent)
}

func (f *Files) arrived(c *fileCopy, moved *artifactsv1.FolderTransfer, err error, there artifactsv1.FolderState) (string, error) {
	if err != nil {
		return "", plainly(err)
	}
	switch moved.GetState() {
	case there:
		c.Bytes = moved.GetBytes()
		return moved.GetDigest(), nil
	case carrier.Failed:
		return "", &stepFailed{saying(moved)}
	}
	return "", nil
}

func (f *Files) keep(ctx context.Context, c *fileCopy, from string) (string, error) {
	kept, err := f.Carrier.Keep(ctx, c.step("keep", c.OutFailed), from, "Files of a rented computer", keptDays)
	if err != nil {
		return "", plainly(err)
	}
	c.KeptID = kept.GetId()
	switch kept.GetState() {
	case keptv1.KeptState_KEPT_STATE_KEPT:
		c.Bytes, c.Place, c.KeptUntil = kept.GetBytes(), kept.GetDestinationName(), kept.GetKeepUntil().AsTime()
		return kept.GetDigest(), nil
	case keptv1.KeptState_KEPT_STATE_COPYING, keptv1.KeptState_KEPT_STATE_CHECKING:
		return "", nil
	}
	return "", &stepFailed{words(kept.GetReason(), kept.GetReasonDetail())}
}

func (f *Files) restore(ctx context.Context, c *fileCopy, to string) (string, error) {
	kept, err := f.kept(ctx, c.From.ID)
	if err != nil {
		return "", err
	}
	restored, err := f.Carrier.Restore(ctx, c.step("restore", c.InFailed), kept.GetId(), to)
	if err != nil {
		return "", plainly(err)
	}
	switch restored.GetState() {
	case keptv1.KeptRestoreState_KEPT_RESTORE_STATE_RESTORED:
		return kept.GetDigest(), nil
	case keptv1.KeptRestoreState_KEPT_RESTORE_STATE_FAILED:
		return "", &stepFailed{words(restored.GetReason(), restored.GetReasonDetail())}
	}
	return "", nil
}

// open finds a copy by its key, or writes it down before anything starts.
func (f *Files) open(ctx context.Context, key string, from, to rental.Place) (*fileCopy, error) {
	now := f.now()
	if f.since.IsZero() {
		f.since = now
	}
	// After this computer was off for days, everything looks forgotten until
	// the engine has asked for what it still wants.
	if now.Sub(f.since) > time.Hour {
		if err := f.giveUp(ctx, now.Add(-forgotten)); err != nil {
			return nil, err
		}
	}
	if _, err := f.DB.ExecContext(ctx, `INSERT INTO rental_file_copies (key, from_kind, from_id, to_kind, to_id, started_at, asked_at) VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(key) DO UPDATE SET asked_at = excluded.asked_at`, key, from.Kind, from.ID, to.Kind, to.ID, now.UnixMilli(), now.UnixMilli()); err != nil {
		return nil, err
	}
	c, err := scanCopy(f.DB.QueryRowContext(ctx, `SELECT `+copyColumns+` FROM rental_file_copies WHERE key = ?`, key))
	if err != nil {
		return nil, err
	}
	if c.From != from || c.To != to {
		return nil, plain.New("this copy was already asked for between other computers")
	}
	return c, nil
}

// giveUp removes what copies nobody asks for any more left on this computer.
func (f *Files) giveUp(ctx context.Context, before time.Time) error {
	rows, err := f.DB.QueryContext(ctx, `SELECT `+copyColumns+` FROM rental_file_copies WHERE done = 0 AND asked_at < ?`, before.UnixMilli())
	if err != nil {
		return err
	}
	defer rows.Close()
	var old []*fileCopy
	for rows.Next() {
		c, err := scanCopy(rows)
		if err != nil {
			return err
		}
		old = append(old, c)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, c := range old {
		if err := f.forget(ctx, c); err != nil {
			return err
		}
	}
	return nil
}

const copyColumns = `key, from_kind, from_id, to_kind, to_id, in_failed, out_failed, kept_id, place, bytes, kept_until, done, started_at, done_at, node_id, standby_id, move_id, leave_at`

func scanCopy(row interface{ Scan(...any) error }) (*fileCopy, error) {
	c := &fileCopy{}
	var until, started, done, leave int64
	if err := row.Scan(&c.Key, &c.From.Kind, &c.From.ID, &c.To.Kind, &c.To.ID, &c.InFailed, &c.OutFailed, &c.KeptID, &c.Place, &c.Bytes, &until, &c.Done, &started, &done, &c.NodeID, &c.Standby, &c.MoveID, &leave); err != nil {
		return nil, err
	}
	c.StartedAt = time.UnixMilli(started)
	if leave > 0 {
		c.LeaveAt = time.UnixMilli(leave)
	}
	if until > 0 {
		c.KeptUntil = time.UnixMilli(until)
	}
	if done > 0 {
		c.DoneAt = time.UnixMilli(done)
	}
	return c, nil
}

func (f *Files) save(ctx context.Context, c *fileCopy) error {
	milli := func(t time.Time) int64 {
		if t.IsZero() {
			return 0
		}
		return t.UnixMilli()
	}
	_, err := f.DB.ExecContext(ctx, `UPDATE rental_file_copies SET in_failed=?, out_failed=?, kept_id=?, place=?, bytes=?, kept_until=?, done=?, done_at=?, node_id=?, standby_id=?, move_id=?, leave_at=? WHERE key=?`,
		c.InFailed, c.OutFailed, c.KeptID, c.Place, c.Bytes, milli(c.KeptUntil), c.Done, milli(c.DoneAt), c.NodeID, c.Standby, c.MoveID, milli(c.LeaveAt), c.Key)
	return err
}

// plainly makes a failure of Bridge or Data Backup Manager fit for a page. A
// carrier's error is a sentence for a person already. Of Bridge, only a final
// no is about what was asked, so only that is repeated. Everything else is a
// program's own words and goes to the log.
func plainly(err error) error {
	var failed *nodereach.Error
	var carried *carrier.Error
	switch {
	case errors.As(err, &carried):
		return &plain.Error{Says: carried.Says, Cause: err}
	case !errors.As(err, &failed):
		return err
	case failed.Final && failed.Detail != "":
		return plain.New(failed.Detail)
	case failed.Kind == nodereach.ErrBridgeUnavailable:
		return unanswered("Bridge does not answer", err)
	}
	return unanswered("Bridge could not do it just now", err)
}

func unanswered(says string, cause error) error {
	return &plain.Error{Says: says, Cause: cause}
}

func saying(t *artifactsv1.FolderTransfer) string { return words(t.GetReason(), t.GetReasonDetail()) }

func words(reason, detail string) string {
	reason = strings.ReplaceAll(reason, "_", " ")
	if detail == "" {
		return reason
	}
	return reason + ": " + detail
}

func size(bytes int64) string {
	if bytes < 1e9 {
		return fmt.Sprintf("%d MB", (bytes+1e6-1)/1e6)
	}
	return fmt.Sprintf("%.1f GB", float64(bytes)/1e9)
}
