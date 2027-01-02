package heldcopy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/folders"
	"github.com/vrooli/api-core/storage"

	"data-backup-manager/internal/destinations"
	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/workgate"
)

// Catalog owns the identity checks and read lease on a mounted backup.
// Import is never called by a preview.
type Catalog interface {
	GetDestination(context.Context, string) (destinations.Destination, error)
	ImportExistingDestination(context.Context, destinations.ImportExistingInput) (destinations.Destination, error)
	WithResolvedDestinationForRead(context.Context, string, func(destinations.Destination) error) error
}

type Restorer interface {
	SnapshotRestore(ctx context.Context, repo, snapshotID, target string) error
}

// RecoveryService owns one queue on this computer. The work gate participates in
// maintenance and shutdown, including verification and staging cleanup.
type RecoveryService struct {
	Service
	Catalog  Catalog
	Restorer Restorer
	Work     *workgate.Gate
	Rooms    *folders.Rooms
	Root     string
	Base     context.Context

	mu      sync.Mutex
	active  string
	closed  bool
	workers sync.WaitGroup
}

type Plan struct {
	Holdings
	NeedsAttachment bool
	OutputRoot      string
	Digest          string
}

type Selection struct {
	Folder, Digest, Key string
	IDs                 []string
}

type State string

const (
	Waiting   State = "waiting"
	Restoring State = "restoring"
	Checking  State = "checking"
	Recovered State = "recovered"
	Failed    State = "failed"
)

type Progress struct {
	Item           Item
	Owner          string
	State          State
	Reason, Folder string
}

type Recovery struct {
	ID, RequestDigest  string
	Copy               Copy
	Items              []Progress
	Folder             string
	Finished, Attached bool
}

var (
	ErrBusy       = errors.New("A recovery is already running. Follow it before starting another.")
	ErrChanged    = errors.New("The backup or your selection changed. Review the files again.")
	ErrUnknown    = errors.New("No recovery was found for this request.")
	ErrInvalid    = errors.New("Choose at least one item from this backup.")
	ErrConflict   = errors.New("This computer knows a different backup with that identity. Check the drive in Data Backup Manager.")
	errIncomplete = errors.New("The files did not match the saved copy. Nothing was placed in this item's folder.")
	errUnsafe     = errors.New("This copy includes a link outside the folder or a special file. It needs a manual restore.")
	errOccupied   = errors.New("The recovery folder is already in use. Its contents were left alone.")
)

func digest(v any) string {
	data, _ := json.Marshal(v)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (s *RecoveryService) Plan(ctx context.Context, folder string) (Plan, error) {
	ticket, err := s.Work.Admit(ctx, "recovery_preview")
	if err != nil {
		return Plan{}, err
	}
	defer ticket.Done()
	ctx = ticket.Start(ctx)
	h, err := s.List(ctx, folder)
	if err != nil {
		return Plan{}, err
	}
	p := Plan{Holdings: h, OutputRoot: s.Root}
	registered, err := s.Catalog.GetDestination(ctx, h.Copy.DestinationID)
	var missing destinations.ErrDestinationNotFound
	switch {
	case errors.As(err, &missing):
		p.NeedsAttachment = true
	case err != nil:
		return Plan{}, err
	case !matches(registered, h.Copy):
		return Plan{}, ErrConflict
	}
	p.Digest = digest(p)
	return p, nil
}

func matches(d destinations.Destination, b Copy) bool {
	// The v1 manifest stores RFC3339 seconds. A first-party SQLite catalog
	// can retain fractional seconds for the very same creation.
	made := d.CreatedAt
	if b.MadeAt.Nanosecond() == 0 {
		made = made.Truncate(time.Second)
	}
	return d.ID == b.DestinationID && d.Name == b.Name && d.BackendKind == destinations.BackendFilesystem &&
		made.Equal(b.MadeAt)
}

// Start reopens the bundle and replays the preview before the first effect.
// The same button press can be retried after a lost HTTP response, including
// after import changes the catalog or a service restart.
func (s *RecoveryService) Start(ctx context.Context, pick Selection) (Recovery, error) {
	if len(pick.IDs) == 0 || len(pick.IDs) > 4096 || len(pick.Key) > 128 || strings.TrimSpace(pick.Key) == "" || pick.Digest == "" {
		return Recovery{}, ErrInvalid
	}
	pick.IDs = slices.Sorted(slices.Values(pick.IDs))
	for i, id := range pick.IDs {
		if !label.MatchString(id) || i > 0 && id == pick.IDs[i-1] {
			return Recovery{}, ErrInvalid
		}
	}
	id, request := digest(pick.Key), digest(pick)
	s.mu.Lock()
	seen, err := s.replay(id, request)
	s.mu.Unlock()
	if seen.ID != "" || err != nil {
		return seen, err
	}
	plan, err := s.Plan(ctx, pick.Folder)
	if err != nil {
		return Recovery{}, err
	}
	if pick.Digest != plan.Digest {
		return Recovery{}, ErrChanged
	}
	r := Recovery{ID: id, RequestDigest: request, Copy: plan.Copy, Folder: filepath.Join(s.Root, id, "files")}
	for _, owner := range plan.Owners {
		for _, item := range owner.Items {
			if _, ok := slices.BinarySearch(pick.IDs, item.SnapshotID); ok {
				r.Items = append(r.Items, Progress{Item: item, Owner: owner.Name, State: Waiting})
			}
		}
	}
	if len(r.Items) != len(pick.IDs) {
		return Recovery{}, ErrChanged
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if seen, err := s.replay(id, request); seen.ID != "" || err != nil {
		return seen, err
	}
	ticket, err := s.Work.Admit(ctx, "held_restore")
	if err != nil {
		return Recovery{}, err
	}
	defer ticket.Abort()
	if err := privateRoot(s.Root); err != nil {
		return Recovery{}, err
	}
	dir := filepath.Dir(r.Folder)
	if err := os.Mkdir(dir, 0700); err != nil {
		return Recovery{}, err
	}
	if err := os.Mkdir(r.Folder, 0700); err != nil {
		return Recovery{}, err
	}
	if err := s.save(r); err != nil {
		return Recovery{}, err
	}
	if err := storage.WriteFileAtomic(filepath.Join(s.Root, "latest"), []byte(id), 0600); err != nil {
		return Recovery{}, err
	}
	s.active = id
	ticket.Queue(id)
	output := r
	output.Items = slices.Clone(r.Items)
	s.workers.Go(func() {
		defer ticket.Done()
		defer func() { s.mu.Lock(); s.active = ""; s.mu.Unlock() }()
		s.run(engine.WithPatience(ticket.Start(s.Base), engine.ForALook), r, plan.NeedsAttachment, pick.IDs)
	})
	return output, nil
}

func privateRoot(root string) error {
	if !filepath.IsAbs(root) {
		return errors.New("a private recovery folder is required")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("the recovery folder must be private")
	}
	return nil
}

func (s *RecoveryService) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	done := make(chan struct{})
	go func() { s.workers.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *RecoveryService) replay(id, request string) (Recovery, error) {
	if s.closed {
		return Recovery{}, workgate.ErrClosed
	}
	r, err := s.get(id)
	if errors.Is(err, ErrUnknown) {
		if s.active != "" {
			return Recovery{}, ErrBusy
		}
		return Recovery{}, nil
	}
	if err != nil {
		return Recovery{}, err
	}
	if r.RequestDigest != request {
		return Recovery{}, ErrChanged
	}
	return r, nil
}

func (s *RecoveryService) save(r Recovery) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return storage.WriteFileAtomic(filepath.Join(s.Root, r.ID, "receipt.json"), data, 0600)
}

func (s *RecoveryService) Get(id string) (Recovery, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.get(id)
}

var receiptID = regexp.MustCompile("^[0-9a-f]{64}$")

func (s *RecoveryService) get(id string) (Recovery, error) {
	if id == "" {
		data, err := os.ReadFile(filepath.Join(s.Root, "latest"))
		if errors.Is(err, os.ErrNotExist) {
			return Recovery{}, nil
		}
		if err != nil {
			return Recovery{}, err
		}
		id = string(data)
	}
	if !receiptID.MatchString(id) {
		return Recovery{}, ErrUnknown
	}
	data, err := os.ReadFile(filepath.Join(s.Root, id, "receipt.json"))
	if errors.Is(err, os.ErrNotExist) {
		return Recovery{}, ErrUnknown
	}
	if err != nil {
		return Recovery{}, err
	}
	var r Recovery
	if json.Unmarshal(data, &r) != nil || r.ID != id || len(r.Items) == 0 {
		return Recovery{}, errors.New("unreadable recovery record")
	}
	// A crash may land between rename and the last saved receipt. Never infer
	// success from a folder's presence, nor remove anything already placed.
	if !r.Finished && s.active != r.ID {
		r.stop("Recovery was interrupted. Check the recovery folder before trying again.")
	}
	return r, nil
}

func (r *Recovery) stop(reason string) {
	for i := range r.Items {
		row := &r.Items[i]
		if row.State != Recovered && row.State != Failed {
			row.State = Failed
			row.Reason = reason
		}
	}
	r.Finished = true
}

func (s *RecoveryService) run(ctx context.Context, r Recovery, attach bool, ids []string) {
	finish := func(reason string) { r.stop(reason); _ = s.save(r) }
	if attach {
		b := r.Copy
		d, err := s.Catalog.ImportExistingDestination(ctx, destinations.ImportExistingInput{
			ID: b.DestinationID, Name: b.Name, Location: b.Folder, Backend: destinations.BackendFilesystem,
			CreatedAt: b.MadeAt, ExpectedSnapshotIDs: ids, ExpectedRepositoryID: b.RepositoryID,
		})
		if err != nil || !matches(d, b) {
			finish("Could not confirm the backup connection. Check its drive and identity in Data Backup Manager.")
			return
		}
		r.Attached = true
	}
	for i := range r.Items {
		if ctx.Err() != nil {
			finish("The service stopped before recovery finished.")
			return
		}
		row := &r.Items[i]
		row.State = Restoring
		if s.save(r) != nil {
			finish("The recovery record could not be saved. Check disk space.")
			return
		}
		if err := s.restore(ctx, &r, i); err != nil {
			row.State = Failed
			switch {
			case errors.Is(err, errIncomplete), errors.Is(err, errUnsafe), errors.Is(err, errOccupied), errors.Is(err, ErrConflict):
				row.Reason = err.Error()
			case folders.ReasonOf(err) == folders.ReasonNoRoom:
				row.Reason = "There is not enough disk space to restore and check this item."
			default:
				row.Reason = "Recovery stopped for this item. Check the drive and free space, then try it again."
			}
		}
		if s.save(r) != nil {
			finish("The recovery record could not be saved. Check the recovery folder.")
			return
		}
	}
	finish("")
}

var pathUnsafe = regexp.MustCompile("[^a-zA-Z0-9._-]+")

// restore reads a single snapshot twice from the resolved destination.
// The first read produces an independent manifest. Only the second, verified
// byte for byte and path for path, can be published in the new private folder.
func (s *RecoveryService) restore(ctx context.Context, r *Recovery, i int) error {
	row := &r.Items[i]
	return s.Catalog.WithResolvedDestinationForRead(ctx, r.Copy.DestinationID, func(from destinations.Destination) error {
		if !matches(from, r.Copy) || from.Location != r.Copy.Folder {
			return ErrConflict
		}
		observed, err := s.Describe(ctx, from.Location)
		if err != nil || observed.RepositoryID != r.Copy.RepositoryID || observed.Name != from.Name || observed.DestinationID != from.ID {
			return ErrConflict
		}
		if row.Item.Bytes > math.MaxInt64/2 {
			return errIncomplete
		}
		hold, err := s.Rooms.Hold(r.Folder, row.Item.Bytes*2)
		if err != nil {
			return err
		}
		defer hold.Release()
		stage, err := os.MkdirTemp(filepath.Dir(r.Folder), ".checking-")
		if err != nil {
			return err
		}
		defer folders.RemoveTree(stage)
		index := filepath.Join(stage, "index")
		read := func(name string) (string, error) {
			dir := filepath.Join(stage, name)
			if err := os.Mkdir(dir, 0700); err != nil {
				return "", err
			}
			if err := s.Restorer.SnapshotRestore(ctx, from.Name, row.Item.SnapshotID, dir); err != nil {
				return "", err
			}
			if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
				return "", errUnsafe
			}
			return dir, nil
		}
		original, err := read("original")
		if err != nil {
			return err
		}
		row.State = Checking
		if err := s.save(*r); err != nil {
			return err
		}
		description, left, err := folders.Scan(ctx, original, index)
		if err != nil {
			return err
		}
		if left.Count > 0 {
			return errUnsafe
		}
		if description.Bytes != row.Item.Bytes || description.Files != row.Item.Files {
			return errIncomplete
		}
		files, err := read("files")
		if err != nil {
			return err
		}
		diffs, err := folders.CompareOn(ctx, files, index, description)
		if err != nil {
			return err
		}
		if len(diffs) != 0 {
			return errIncomplete
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		label := pathUnsafe.ReplaceAllString(row.Owner+"-"+row.Item.Name, "-")
		to := filepath.Join(r.Folder, fmt.Sprintf("%04d-%.150s", i+1, label))
		if _, err := os.Lstat(to); !errors.Is(err, os.ErrNotExist) {
			return errOccupied
		}
		if err := os.Rename(files, to); err != nil {
			return err
		}
		row.State, row.Folder = Recovered, to
		return nil
	})
}
