package kept

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/folders"
	"github.com/vrooli/api-core/schedule"

	"data-backup-manager/internal/asyncpool"
	"data-backup-manager/internal/destinations"
	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/workgate"
)

const (
	defaultDays = 30
	mostDays    = 365

	// source is one for all kept copies, so files they share are stored once.
	// Its policy names no retention, and Kopia then never ends one by itself.
	source  = "dbm@kept:/folders"
	tagKept = "dbm.kept_id:"
)

// Destinations is what this domain needs from the destinations domain.
type Destinations interface {
	ListDestinations(ctx context.Context, pageSize int) ([]destinations.Destination, error)
	WithResolvedDestinationForWrite(ctx context.Context, id string, use func(destinations.Destination) error) error
	WithResolvedDestinationForRead(ctx context.Context, id string, use func(destinations.Destination) error) error
	WouldBlock(ctx context.Context, id string, pendingBytes int64) (bool, string, error)
}

// Engine is what this domain needs from the backup engine.
type Engine interface {
	SnapshotCreate(ctx context.Context, repo, path string, meta engine.SnapshotMetadata) (engine.Snapshot, error)
	SnapshotListByTags(ctx context.Context, repo string, tags []string) ([]engine.Snapshot, error)
	SnapshotRestore(ctx context.Context, repo, snapshotID, target string) error
	SnapshotDelete(ctx context.Context, repo, snapshotID string) error
}

type Deps struct {
	DB           database.SQLExecutor
	Destinations Destinations
	Engine       Engine
	Work         *workgate.Gate
	Clock        schedule.Clock
	Logger       *log.Logger
	// BaseContext lives as long as the server.
	BaseContext context.Context
	// IndexDir holds what each copy was compared with.
	IndexDir string
	// Scratch is where a copy is read back, when OpenScratch names no other.
	Scratch     string
	OpenScratch func(ctx context.Context, purpose string, create bool) (string, func(), error)
	Rooms       *folders.Rooms
	// Every is how often copies past their day are looked for. An hour when zero.
	Every time.Duration
}

type Service struct {
	d     Deps
	store store
	pool  *asyncpool.Pool[job]
	sweep sync.Mutex
	round sync.WaitGroup
	stop  context.CancelFunc
}

type job struct {
	copyID, restoreID string
	ticket            *workgate.Ticket
}

// NewService starts the workers. Resume picks up what an earlier process left.
func NewService(d Deps) *Service {
	if d.Clock == nil {
		d.Clock = schedule.System()
	}
	if d.Logger == nil {
		d.Logger = log.Default()
	}
	if d.BaseContext == nil {
		d.BaseContext = context.Background()
	}
	if d.Rooms == nil {
		d.Rooms = &folders.Rooms{}
	}
	if d.Every <= 0 {
		d.Every = time.Hour
	}
	s := &Service{d: d, store: store{d.DB}, pool: asyncpool.New[job](2, 256)}
	s.pool.Bind(d.BaseContext, s.run)
	return s
}

// Resume continues unfinished work and lets go of copies past their day, now
// and every hour.
func (s *Service) Resume(ctx context.Context) error {
	copies, err := s.store.copies(ctx, `WHERE state IN (?, ?)`, Copying, Checking)
	if err != nil {
		return err
	}
	restores, err := s.store.restores(ctx, `WHERE state=?`, Working)
	if err != nil {
		return err
	}
	base, stop := context.WithCancel(s.d.BaseContext)
	s.stop = stop
	s.round.Go(func() {
		for _, c := range copies {
			_ = s.submit(base, job{copyID: c.ID})
		}
		for _, r := range restores {
			_ = s.submit(base, job{restoreID: r.ID})
		}
		tick := time.NewTicker(s.d.Every)
		defer tick.Stop()
		for {
			if err := s.LetGoExpired(base); err != nil && base.Err() == nil {
				s.d.Logger.Printf("kept copies: %v", err)
			}
			select {
			case <-base.Done():
				return
			case <-tick.C:
			}
		}
	})
	return nil
}

func (s *Service) Shutdown(ctx context.Context) error {
	if s.stop != nil {
		s.stop()
	}
	err := s.pool.Shutdown(ctx)
	done := make(chan struct{})
	go func() { s.round.Wait(); close(done) }()
	select {
	case <-done:
		return err
	case <-ctx.Done():
		return errors.Join(err, ctx.Err())
	}
}

func (s *Service) submit(ctx context.Context, j job) error {
	ticket, err := s.d.Work.Admit(ctx, "kept_copy")
	if err != nil {
		return err
	}
	j.ticket = ticket
	ticket.Queue(j.copyID + j.restoreID)
	s.pool.Submit(j)
	return nil
}

func (s *Service) run(ctx context.Context, j job) {
	defer j.ticket.Done()
	ctx = j.ticket.Start(ctx)
	var err error
	if j.copyID != "" {
		err = s.keep(ctx, j.copyID)
	} else {
		err = s.restore(ctx, j.restoreID)
	}
	if err != nil && ctx.Err() == nil {
		s.d.Logger.Printf("kept copies: %s%s: %v", j.copyID, j.restoreID, err)
	}
}

// Keep records the wish and answers at once. The same key gives the same copy,
// and tries again when that one failed.
func (s *Service) Keep(ctx context.Context, key, folder, name string, days int) (Copy, error) {
	if key = strings.TrimSpace(key); key == "" {
		return Copy{}, ErrInvalid{"idempotency_key", "is required"}
	}
	if days == 0 {
		days = defaultDays
	}
	if days < 1 || days > mostDays {
		return Copy{}, ErrInvalid{"days", fmt.Sprintf("must be between 1 and %d", mostDays)}
	}
	if !filepath.IsAbs(folder) {
		return Copy{}, ErrInvalid{"folder", "must be a full path on this computer"}
	}
	folder = filepath.Clean(folder)
	if name = strings.TrimSpace(name); name == "" {
		name = filepath.Base(folder)
	}
	c, err := s.store.copyBy(ctx, "idempotency_key", key)
	if err != nil && !isNotFound(err) {
		return Copy{}, err
	}
	if err == nil && c.Folder != folder {
		return Copy{}, ErrInvalid{"idempotency_key", "already used for another folder"}
	}
	if err == nil && c.State != Failed {
		return c, nil
	}
	ticket, err := s.d.Work.Admit(ctx, "kept_copy")
	if err != nil {
		return Copy{}, err
	}
	defer ticket.Abort()
	if c.ID != "" {
		// What the failed try left behind goes first, in the worker.
		again := c
		again.State, again.Reason, again.Detail, again.Name, again.Days = Copying, "", "", name, days
		if moved, err := s.store.saveCopy(ctx, again, Failed); err != nil || !moved {
			return s.reread(ctx, key, err)
		}
	} else {
		c = Copy{ID: uuid.NewString(), Key: key, Name: name, Folder: folder, Days: days, State: Copying, CreatedAt: s.d.Clock.Now()}
		if err := s.store.insertCopy(ctx, c); err != nil {
			return Copy{}, err
		}
	}
	saved, err := s.store.copyBy(ctx, "idempotency_key", key)
	if err != nil || saved.ID != c.ID {
		return saved, err // Somebody else's identical request came first.
	}
	ticket.Queue(c.ID)
	s.pool.Submit(job{copyID: c.ID, ticket: ticket})
	return saved, nil
}

func (s *Service) reread(ctx context.Context, key string, err error) (Copy, error) {
	if err != nil {
		return Copy{}, err
	}
	return s.store.copyBy(ctx, "idempotency_key", key)
}

func (s *Service) Get(ctx context.Context, id string) (Copy, error) {
	return s.store.copyBy(ctx, "id", id)
}

// List leaves out copies that failed or are gone, unless all is asked for.
func (s *Service) List(ctx context.Context, all bool) ([]Copy, error) {
	if all {
		return s.store.copies(ctx, "")
	}
	return s.store.copies(ctx, `WHERE state NOT IN (?, ?)`, Failed, Gone)
}

// InUse reports whether a copy is being made or read back at the destination.
func (s *Service) InUse(ctx context.Context, destinationID string) (bool, error) {
	list, err := s.store.copies(ctx, `WHERE destination_id=? AND (state IN (?, ?, ?) OR EXISTS
		(SELECT 1 FROM kept_restores WHERE copy_id=kept_copies.id AND state=?))`, destinationID, Copying, Checking, Ending, Working)
	return len(list) > 0, err
}

// Restore puts a kept copy into a folder on this computer, which must be empty
// or not exist. It answers at once.
func (s *Service) Restore(ctx context.Context, key, copyID, to string) (Restore, error) {
	if key = strings.TrimSpace(key); key == "" {
		return Restore{}, ErrInvalid{"idempotency_key", "is required"}
	}
	if !filepath.IsAbs(to) || filepath.Dir(filepath.Clean(to)) == filepath.Clean(to) {
		return Restore{}, ErrInvalid{"to", "must be the full path of a folder on this computer"}
	}
	to = filepath.Clean(to)
	c, err := s.store.copyBy(ctx, "id", copyID)
	if err != nil {
		return Restore{}, err
	}
	r, err := s.store.restoreBy(ctx, "idempotency_key", key)
	if err != nil && !isNotFound(err) {
		return Restore{}, err
	}
	known := err == nil
	if known && (r.CopyID != copyID || r.To != to) {
		return Restore{}, ErrInvalid{"idempotency_key", "already used for another restore"}
	}
	if known && r.State != RestoreFailed {
		return r, nil
	}
	if c.State != Kept {
		return Restore{}, ErrNotKept{ID: c.ID, State: c.State}
	}
	ticket, err := s.d.Work.Admit(ctx, "kept_restore")
	if err != nil {
		return Restore{}, err
	}
	defer ticket.Abort()
	if known {
		again := r
		again.State, again.Reason, again.Detail, again.FinishedAt = Working, "", "", time.Time{}
		moved, err := s.store.saveRestore(ctx, again, RestoreFailed)
		if err != nil {
			return Restore{}, err
		}
		if !moved {
			return s.store.restoreBy(ctx, "id", r.ID)
		}
	} else {
		r = Restore{ID: uuid.NewString(), Key: key, CopyID: copyID, To: to, State: Working, CreatedAt: s.d.Clock.Now()}
		if err := s.store.insertRestore(ctx, r); err != nil {
			return Restore{}, err
		}
	}
	saved, err := s.store.restoreBy(ctx, "idempotency_key", key)
	if isNotFound(err) {
		return Restore{}, ErrNotKept{ID: copyID, State: Ending} // Its day came just now.
	}
	if err != nil || saved.ID != r.ID {
		return saved, err
	}
	ticket.Queue(r.ID)
	s.pool.Submit(job{restoreID: r.ID, ticket: ticket})
	return saved, nil
}

func (s *Service) GetRestore(ctx context.Context, id string) (Restore, error) {
	return s.store.restoreBy(ctx, "id", id)
}

// LetGo ends a copy before its day.
func (s *Service) LetGo(ctx context.Context, id string) (Copy, error) {
	c, err := s.store.copyBy(ctx, "id", id)
	if err != nil || c.State == Ending || c.State == Gone {
		return c, err
	}
	if c.State != Kept {
		return c, ErrNotKept{ID: id, State: c.State}
	}
	moved, err := s.store.startEnding(ctx, id)
	if err != nil {
		return c, err
	}
	if !moved {
		return c, ErrInUse{ID: id}
	}
	if err := s.submitSweep(); err != nil {
		return c, err
	}
	return s.store.copyBy(ctx, "id", id)
}

// submitSweep runs outside the request, because a destination can be slow.
func (s *Service) submitSweep() error {
	ticket, err := s.d.Work.Admit(s.d.BaseContext, "kept_ending")
	if err != nil {
		return nil // Closed for maintenance. The next round does it.
	}
	ticket.Queue("ending")
	s.round.Go(func() {
		defer ticket.Done()
		if err := s.clear(ticket.Start(s.d.BaseContext)); err != nil {
			s.d.Logger.Printf("kept copies: %v", err)
		}
	})
	return nil
}

// LetGoExpired ends every copy past its day, and finishes endings that could
// not reach their destination before.
func (s *Service) LetGoExpired(ctx context.Context) error {
	kept, err := s.store.copies(ctx, `WHERE state=?`, Kept)
	if err != nil {
		return err
	}
	now := s.d.Clock.Now()
	for _, c := range kept {
		if !c.KeepUntil.IsZero() && !now.Before(c.KeepUntil) {
			if _, err := s.store.startEnding(ctx, c.ID); err != nil {
				return err
			}
		}
	}
	return s.clear(ctx)
}

func (s *Service) clear(ctx context.Context) error {
	s.sweep.Lock()
	defer s.sweep.Unlock()
	left, err := s.store.copies(ctx, `WHERE state=? OR (state=? AND destination_id<>'')`, Ending, Failed)
	if err != nil {
		return err
	}
	var problems []error
	for _, c := range left {
		was := c.State
		err := s.removeSnapshots(ctx, c, was)
		if errors.Is(err, errMovedOn) {
			continue
		}
		if err != nil {
			problems = append(problems, fmt.Errorf("%s still has to leave %s: %w", c.ID, c.DestinationName, err))
			continue
		}
		c.SnapshotID = ""
		if was == Ending {
			c.State = Gone
			if err := os.RemoveAll(s.index(c.ID)); err != nil {
				problems = append(problems, err)
			}
		} else {
			c.DestinationID, c.DestinationName = "", ""
		}
		if _, err := s.store.saveCopy(ctx, c, was); err != nil {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}

// removeSnapshots deletes what carries this copy's own mark, and nothing else.
// It looks at the state again once it has the destination to itself: a failed
// copy may meanwhile have been started again and hold a new snapshot.
func (s *Service) removeSnapshots(ctx context.Context, c Copy, while State) error {
	if c.DestinationID == "" {
		return nil
	}
	return s.d.Destinations.WithResolvedDestinationForWrite(ctx, c.DestinationID, func(to destinations.Destination) error {
		if now, err := s.store.copyBy(ctx, "id", c.ID); err != nil || now.State != while {
			return errors.Join(err, errMovedOn)
		}
		found, err := s.d.Engine.SnapshotListByTags(ctx, to.Name, []string{tagKept + c.ID})
		if err != nil {
			return err
		}
		for _, snapshot := range found {
			if err := s.d.Engine.SnapshotDelete(ctx, to.Name, snapshot.ID); err != nil {
				return err
			}
		}
		return nil
	})
}

var errMovedOn = errors.New("the copy is in another state now")

func (s *Service) index(id string) string { return filepath.Join(s.d.IndexDir, id) }
