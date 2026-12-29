package kept

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/api-core/folders"

	"data-backup-manager/internal/destinations"
	"data-backup-manager/internal/engine"
)

// CheckRoom says whether bytes could be kept now. Reading a copy back needs
// the same space again, on the scratch disk.
func (s *Service) CheckRoom(ctx context.Context, bytes int64) (Room, error) {
	if bytes < 0 {
		return Room{}, ErrInvalid{"bytes", "cannot be negative"}
	}
	room, held, err := s.findRoom(ctx, bytes, "")
	release(held)
	return room, err
}

func release(held []*folders.Hold) {
	for _, hold := range held {
		hold.Release()
	}
}

// findRoom promises space at the destination with the most of it, and on the
// scratch disk. Storage that cannot say how much is free comes last.
func (s *Service) findRoom(ctx context.Context, bytes int64, folder string) (Room, []*folders.Hold, error) {
	list, err := s.d.Destinations.ListDestinations(ctx, 200)
	if err != nil {
		return Room{}, nil, err
	}
	none := Room{Reason: ReasonNoDestination, Needs: bytes}
	var best Room
	var bestAt string
	for _, d := range list {
		if d.ProvisioningState != "" && d.ProvisioningState != destinations.ProvisioningReady {
			continue
		}
		here := Room{DestinationID: d.ID, DestinationName: d.Name, Needs: bytes}
		location := ""
		if err := s.d.Destinations.WithResolvedDestinationForRead(ctx, d.ID, func(d destinations.Destination) error {
			if d.BackendKind == destinations.BackendFilesystem {
				location = d.RepositoryLocation
				_, err := os.Stat(location)
				return err
			}
			return nil
		}); err != nil {
			continue // Unplugged or unreachable.
		}
		if folder != "" && location != "" && within(folder, location) {
			continue // The copy would hold itself.
		}
		if none.Reason == ReasonNoDestination {
			none.Reason = folders.ReasonNoRoom
		}
		if blocked, _, err := s.d.Destinations.WouldBlock(ctx, d.ID, bytes); err != nil || blocked {
			continue
		}
		if location != "" {
			room, err := s.d.Rooms.Check(location, bytes)
			if err != nil {
				continue
			}
			here.Has, here.Usable = room.Has, room.Enough()
		} else {
			here.Usable = true
		}
		switch {
		case best.DestinationID == "",
			here.Usable && !best.Usable,
			here.Usable == best.Usable && location != "" && (bestAt == "" || here.Has > best.Has):
			best, bestAt = here, location
		}
	}
	if best.DestinationID == "" {
		return none, nil, nil
	}
	if !best.Usable {
		best.Reason = folders.ReasonNoRoom
		return best, nil, nil
	}
	var held []*folders.Hold
	if bestAt != "" {
		hold, err := s.d.Rooms.Hold(bestAt, bytes)
		if err != nil {
			return s.noRoom(best, bestAt, err)
		}
		held = append(held, hold)
	}
	scratch, done, err := s.scratch(ctx)
	if err != nil {
		release(held)
		return Room{}, nil, err
	}
	defer done()
	hold, err := s.d.Rooms.Hold(scratch, bytes)
	if err != nil {
		release(held)
		return s.noRoom(best, scratch, err)
	}
	return best, append(held, hold), nil
}

func (s *Service) noRoom(room Room, dir string, err error) (Room, []*folders.Hold, error) {
	if folders.ReasonOf(err) != folders.ReasonNoRoom {
		return Room{}, nil, err
	}
	if left, err := s.d.Rooms.Check(dir, room.Needs); err == nil {
		room.Has = left.Has
	}
	room.Usable, room.Reason = false, folders.ReasonNoRoom
	return room, nil, nil
}

func within(folder, name string) bool {
	if real, err := filepath.EvalSymlinks(folder); err == nil {
		folder = real
	}
	if real, err := filepath.EvalSymlinks(name); err == nil {
		name = real
	}
	rel, err := filepath.Rel(folder, name)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (s *Service) scratch(ctx context.Context) (string, func(), error) {
	if s.d.OpenScratch != nil {
		return s.d.OpenScratch(ctx, "kept", true)
	}
	return s.d.Scratch, func() {}, os.MkdirAll(s.d.Scratch, 0o700)
}

// keep takes one copy from wherever it is to kept or failed. A stopped server
// leaves the state as it is, and the next one starts the copy again.
func (s *Service) keep(ctx context.Context, id string) error {
	c, err := s.store.copyBy(ctx, "id", id)
	if err != nil || (c.State != Copying && c.State != Checking) {
		return err
	}
	from := c.State
	err = s.keepNow(ctx, &c, &from)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil {
		return nil
	}
	c.State, c.Reason, c.Detail = Failed, folders.ReasonOf(err), detail(err)
	if c.Reason == "" {
		c.Reason = ReasonDestination
	}
	if _, saveErr := s.store.saveCopy(ctx, c, from); saveErr != nil {
		return errors.Join(err, saveErr)
	}
	_ = os.RemoveAll(s.index(c.ID))
	return errors.Join(err, s.clear(ctx))
}

func detail(err error) string {
	var refusal *folders.Refusal
	if errors.As(err, &refusal) {
		return refusal.Detail
	}
	return err.Error()
}

func (s *Service) keepNow(ctx context.Context, c *Copy, from *State) error {
	if err := s.removeSnapshots(ctx, *c, *from); err != nil {
		return fmt.Errorf("an earlier try is still at %s: %w", c.DestinationName, err)
	}
	c.SnapshotID, c.DestinationID, c.DestinationName = "", "", ""

	index := s.index(c.ID)
	if err := os.RemoveAll(index); err != nil {
		return err
	}
	description, left, err := folders.Scan(ctx, c.Folder, index)
	if err != nil {
		return err
	}
	c.Description, c.LeftOut = description, left.Count
	room, held, err := s.findRoom(ctx, description.Need(), c.Folder)
	defer release(held)
	if err != nil {
		return err
	}
	if !room.Usable {
		if room.Reason == ReasonNoDestination {
			return folders.Refuse(room.Reason, "no backup destination can be reached")
		}
		return folders.Refuse(room.Reason, "needs %d bytes at %s and to read it back, has %d", room.Needs, room.DestinationName, room.Has)
	}

	// Where it goes is written down first, so a copy made just before a crash
	// is found again.
	c.State, c.DestinationID, c.DestinationName = Copying, room.DestinationID, room.DestinationName
	if err := s.move(ctx, *c, from); err != nil {
		return err
	}
	if err := s.d.Destinations.WithResolvedDestinationForWrite(ctx, c.DestinationID, func(to destinations.Destination) error {
		snapshot, err := s.d.Engine.SnapshotCreate(ctx, to.Name, c.Folder, engine.SnapshotMetadata{
			Description:    "Kept copy: " + c.Name,
			OverrideSource: source,
			Tags:           []string{"dbm:true", "dbm.kind:kept", tagKept + c.ID},
			Everything:     true,
		})
		c.SnapshotID = snapshot.ID
		return err
	}); err != nil {
		return err
	}
	c.State = Checking
	if err := s.move(ctx, *c, from); err != nil {
		return err
	}
	if err := s.readBack(ctx, *c); err != nil {
		return err
	}
	c.State, c.VerifiedAt = Kept, s.d.Clock.Now()
	c.KeepUntil = c.VerifiedAt.AddDate(0, 0, c.Days)
	return s.move(ctx, *c, from)
}

func (s *Service) move(ctx context.Context, c Copy, from *State) error {
	moved, err := s.store.saveCopy(ctx, c, *from)
	if err != nil {
		return err
	}
	if !moved {
		return fmt.Errorf("copy %s is no longer %s", c.ID, *from)
	}
	*from = c.State
	return nil
}

// readBack restores the copy to scratch and compares every file.
func (s *Service) readBack(ctx context.Context, c Copy) error {
	base, done, err := s.scratch(ctx)
	if err != nil {
		return err
	}
	defer done()
	dir := filepath.Join(base, "kept-"+c.ID)
	if err := folders.RemoveTree(dir); err != nil {
		return err
	}
	defer func() { _ = folders.RemoveTree(dir) }()
	err = s.fetch(ctx, c, filepath.Join(dir, "files"))
	if folders.ReasonOf(err) != folders.ReasonCorrupt {
		return err
	}
	// The copy may be faithful to a folder that changed under it.
	again, _, scanErr := folders.Scan(ctx, c.Folder, filepath.Join(dir, "again"))
	if scanErr == nil && again.Digest() != c.Description.Digest() {
		return folders.Refuse(folders.ReasonChanged, "%s changed while it was being copied", c.Folder)
	}
	return err
}

// fetch restores the copy into dir, which does not exist, and compares it.
func (s *Service) fetch(ctx context.Context, c Copy, dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return folders.Refuse(folders.ReasonCannotWrite, "%v", err)
	}
	if err := s.d.Destinations.WithResolvedDestinationForRead(ctx, c.DestinationID, func(from destinations.Destination) error {
		return s.d.Engine.SnapshotRestore(ctx, from.Name, c.SnapshotID, dir)
	}); err != nil {
		return err
	}
	if err := folders.Prune(dir); err != nil {
		return err
	}
	differences, err := folders.CompareOn(ctx, dir, s.index(c.ID), c.Description)
	if err != nil {
		return err
	}
	if len(differences) > 0 {
		return folders.Refuse(folders.ReasonCorrupt, "%s: %s", differences[0].Path, differences[0].What)
	}
	return nil
}

func (s *Service) restore(ctx context.Context, id string) error {
	r, err := s.store.restoreBy(ctx, "id", id)
	if err != nil || r.State != Working {
		return err
	}
	c, err := s.store.copyBy(ctx, "id", r.CopyID)
	if err != nil {
		return err
	}
	err = s.restoreNow(ctx, c, r)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	r.State, r.FinishedAt = Restored, s.d.Clock.Now()
	if err != nil {
		r.State, r.Reason, r.Detail = RestoreFailed, folders.ReasonOf(err), detail(err)
		if r.Reason == "" {
			r.Reason = ReasonDestination
		}
	}
	_, saveErr := s.store.saveRestore(ctx, r, Working)
	return errors.Join(err, saveErr)
}

func (s *Service) restoreNow(ctx context.Context, c Copy, r Restore) error {
	if inside, err := os.ReadDir(r.To); err == nil && len(inside) > 0 {
		// A server that stopped just after placing the files finds them here.
		if differences, err := folders.CompareOn(ctx, r.To, s.index(c.ID), c.Description); err == nil && len(differences) == 0 {
			return nil
		}
		return folders.Refuse(folders.ReasonAlreadyThere, "%s is not empty", r.To)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return folders.Refuse(folders.ReasonAlreadyThere, "%s is not a folder", r.To)
	}
	parent := filepath.Dir(r.To)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return folders.Refuse(folders.ReasonCannotWrite, "%v", err)
	}
	hold, err := s.d.Rooms.Hold(parent, c.Description.Need())
	if err != nil {
		return err
	}
	defer hold.Release()
	stage := folders.StageDir(r.ID, r.To)
	if err := folders.RemoveTree(stage); err != nil {
		return err
	}
	defer func() { _ = folders.RemoveTree(stage) }()
	files := filepath.Join(stage, "files")
	if err := s.fetch(ctx, c, files); err != nil {
		return err
	}
	if mode := os.FileMode(c.Description.RootMode).Perm(); mode != 0 {
		_ = os.Chmod(files, mode)
	}
	if err := os.Remove(r.To); err != nil && !errors.Is(err, os.ErrNotExist) {
		return folders.Refuse(folders.ReasonAlreadyThere, "%s is no longer empty", r.To)
	}
	if err := os.Rename(files, r.To); err != nil {
		return folders.Refuse(folders.ReasonCannotWrite, "%v", err)
	}
	return nil
}
