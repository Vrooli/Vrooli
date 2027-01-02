package releasedesk

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Repo is the registered repository a desk reads. Dir is the work tree GCT
// already manages; the desk only reads its object database.
type Repo struct {
	ID        string
	Dir       string
	Name      string
	RemoteURL string
}

// RepoResolver maps a registered repository ID to its directory.
type RepoResolver func(ctx context.Context, repoID string) (Repo, error)

// Publisher reports whether a GitHub publishing connection exists. The desk
// never publishes; it only shows the capability so the locked action is
// honest about why it is locked.
type Publisher interface {
	Capability(ctx context.Context, repo Repo) PublishState
}

type PublishState struct {
	Available       bool
	State           string
	Reason          string
	ConnectionState string
}

// LockedPublisher is the default: no GitHub connection is wired.
type LockedPublisher struct{}

func (LockedPublisher) Capability(context.Context, Repo) PublishState {
	return PublishState{State: "locked", Reason: "Connect GitHub first. Copy-out works without it.", ConnectionState: "not_connected"}
}

// InputError is a refusal the operator can fix (bad ref, unknown area).
type InputError struct{ Message string }

func (e InputError) Error() string { return e.Message }

func inputErr(format string, args ...any) error {
	return InputError{Message: fmt.Sprintf(format, args...)}
}

// Service is the Release Desk domain: snapshot, desk document, capped AI
// runs over the advisory job table, operator edits, privacy and handoff.
type Service struct {
	Store       *Store
	Runner      *Runner
	Git         GitReader
	Repos       RepoResolver
	Context     ContextFinder
	Publisher   Publisher
	Now         func() time.Time
	Concurrency int

	mu       sync.Mutex
	snaps    map[string]*Snapshot
	snapLRU  []string
	deskLock map[string]*sync.Mutex
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) concurrency() int {
	if s.Concurrency > 0 {
		return s.Concurrency
	}
	return 2
}

// canDispatch reports whether this request may call the execution owner.
// Providers accept work only with the caller's own verified credentials, which
// GCT keeps request-local and never stores with a job, so every provider call
// happens inside a request that carries them.
func (s *Service) canDispatch(ctx context.Context) bool {
	if s.Runner == nil || s.Runner.Provider == nil {
		return true // the runner records provider_unavailable itself
	}
	if checker, ok := s.Runner.Provider.(CredentialChecker); ok {
		return checker.CanStart(ctx)
	}
	return true
}

func NewID(prefix string) string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

func (s *Service) deskMutex(id string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deskLock == nil {
		s.deskLock = map[string]*sync.Mutex{}
	}
	m, ok := s.deskLock[id]
	if !ok {
		m = &sync.Mutex{}
		s.deskLock[id] = m
	}
	return m
}

func (s *Service) lockDesk(id string) func() {
	m := s.deskMutex(id)
	m.Lock()
	return m.Unlock
}

// snapshot returns a decoded snapshot, keeping the two most recent in memory.
func (s *Service) snapshot(ctx context.Context, id string) (*Snapshot, error) {
	s.mu.Lock()
	if snap, ok := s.snaps[id]; ok {
		s.mu.Unlock()
		return snap, nil
	}
	s.mu.Unlock()
	snap, err := s.Store.GetSnapshot(ctx, id)
	if err != nil {
		return nil, err
	}
	s.remember(id, snap)
	return snap, nil
}

func (s *Service) remember(id string, snap *Snapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snaps == nil {
		s.snaps = map[string]*Snapshot{}
	}
	if _, ok := s.snaps[id]; !ok {
		s.snapLRU = append(s.snapLRU, id)
	}
	s.snaps[id] = snap
	for len(s.snapLRU) > 3 {
		delete(s.snaps, s.snapLRU[0])
		s.snapLRU = s.snapLRU[1:]
	}
}

func deskID(repo, base, head string) string {
	return "desk-" + shortDigest(repo+"\x00"+base+"\x00"+head)
}

func validRefName(ref string) error {
	ref = strings.TrimSpace(ref)
	if ref == "" || len(ref) > 200 || strings.HasPrefix(ref, "-") || strings.ContainsAny(ref, " \t\r\n\x00~^:?*[\\") || strings.Contains(ref, "..") || strings.Contains(ref, "@{") {
		return inputErr("%q is not a branch or tag name", ref)
	}
	return nil
}

// pin resolves a ref in the local repository (never fetching) and records
// the version tag reachable from it.
func (s *Service) pin(ctx context.Context, repo Repo, ref string) (Pin, error) {
	if err := validRefName(ref); err != nil {
		return Pin{}, err
	}
	sha, err := ResolveRef(ctx, s.Git, repo.Dir, ref)
	if err != nil {
		return Pin{}, inputErr("%s", err.Error())
	}
	return Pin{Ref: ref, Commit: sha}, nil
}

// buildSnapshot returns the stored snapshot for the pins or builds one.
func (s *Service) buildSnapshot(ctx context.Context, repo Repo, base, head Pin) (string, *Snapshot, error) {
	id := SnapshotID(repo.ID, base.Commit, head.Commit)
	if snap, err := s.snapshot(ctx, id); err == nil {
		return id, snap, nil
	} else if !errors.Is(err, ErrNotFound) {
		return "", nil, err
	}
	snap, err := Builder{Git: s.Git, Now: s.Now}.Build(ctx, repo.ID, repo.Dir, base, head)
	if err != nil {
		return "", nil, err
	}
	if err := s.Store.PutSnapshot(ctx, id, snap); err != nil {
		return "", nil, err
	}
	s.remember(id, snap)
	_ = s.Store.PruneSnapshots(ctx, repo.ID, 4)
	return id, snap, nil
}

// OpenDesk pins both refs and returns the desk for the pair, creating it on
// first use. Reopening keeps the existing pins; CheckDesk reports movement.
func (s *Service) OpenDesk(ctx context.Context, repoID, baseRef, headRef string) (*Desk, *Snapshot, error) {
	baseRef, headRef = strings.TrimSpace(baseRef), strings.TrimSpace(headRef)
	if baseRef == headRef {
		return nil, nil, inputErr("choose two different branches to compare")
	}
	repo, err := s.Repos(ctx, repoID)
	if err != nil {
		return nil, nil, err
	}
	if existing, err := s.Store.FindDesk(ctx, repoID, baseRef, headRef); err == nil {
		snap, err := s.snapshot(ctx, existing.SnapshotID)
		if err == nil {
			return existing, snap, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return nil, nil, err
		}
		// The snapshot was pruned or its format changed: rebuild at the
		// desk's pinned commits so the operator's work stays anchored.
		return s.rebuildPinned(ctx, repo, existing)
	} else if !errors.Is(err, ErrNotFound) {
		return nil, nil, err
	}
	return s.createPinnedDesk(ctx, repo, repoID, baseRef, headRef)
}

func (s *Service) rebuildPinned(ctx context.Context, repo Repo, desk *Desk) (*Desk, *Snapshot, error) {
	old, err := s.Store.GetSnapshot(ctx, desk.SnapshotID)
	var base, head Pin
	if err == nil {
		base, head = old.Base, old.Head
	} else {
		if base, err = s.pin(ctx, repo, desk.BaseRef); err != nil {
			return nil, nil, err
		}
		if head, err = s.pin(ctx, repo, desk.HeadRef); err != nil {
			return nil, nil, err
		}
	}
	id, snap, err := s.buildSnapshot(ctx, repo, Pin{Ref: base.Ref, Commit: base.Commit}, Pin{Ref: head.Ref, Commit: head.Commit})
	if err != nil {
		return nil, nil, err
	}
	if id != desk.SnapshotID {
		err := s.mutate(ctx, desk.RepositoryID, desk.ID, 0, func(d *Desk, _ *Snapshot) error {
			d.SnapshotID = id
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
		desk.SnapshotID = id
	}
	return desk, snap, nil
}

// LoadDesk returns a desk and its pinned snapshot.
func (s *Service) LoadDesk(ctx context.Context, repoID, id string) (*Desk, *Snapshot, error) {
	desk, err := s.Store.GetDesk(ctx, repoID, id)
	if err != nil {
		return nil, nil, err
	}
	snap, err := s.snapshot(ctx, desk.SnapshotID)
	if errors.Is(err, ErrNotFound) {
		repo, repoErr := s.Repos(ctx, repoID)
		if repoErr != nil {
			return nil, nil, repoErr
		}
		return s.rebuildPinned(ctx, repo, desk)
	}
	return desk, snap, err
}

// mutate applies fn to the latest desk under compare-and-swap. A non-zero
// expected revision makes the operator's edit fail when the desk changed
// under them; background writers pass zero and retry on conflict.
func (s *Service) mutate(ctx context.Context, repoID, id string, expected uint64, fn func(*Desk, *Snapshot) error) error {
	for attempt := 0; attempt < 5; attempt++ {
		desk, err := s.Store.GetDesk(ctx, repoID, id)
		if err != nil {
			return err
		}
		if expected != 0 && desk.Revision != expected {
			return ErrConflict
		}
		snap, err := s.snapshot(ctx, desk.SnapshotID)
		if err != nil {
			return err
		}
		if err := fn(desk, snap); err != nil {
			return err
		}
		err = s.Store.SaveDesk(ctx, desk, s.now())
		if err == nil {
			return nil
		}
		if !errors.Is(err, ErrConflict) || expected != 0 {
			return err
		}
	}
	return ErrConflict
}

// ListDesks returns the repository's desks, newest first.
func (s *Service) ListDesks(ctx context.Context, repoID string) ([]*Desk, error) {
	return s.Store.ListDesks(ctx, repoID)
}

func (s *Service) createPinnedDesk(ctx context.Context, repo Repo, repoID, baseRef, headRef string) (*Desk, *Snapshot, error) {
	base, err := s.pin(ctx, repo, baseRef)
	if err != nil {
		return nil, nil, err
	}
	head, err := s.pin(ctx, repo, headRef)
	if err != nil {
		return nil, nil, err
	}
	id, snap, err := s.buildSnapshot(ctx, repo, base, head)
	if err != nil {
		return nil, nil, err
	}
	now := s.now()
	desk := &Desk{ID: deskID(repoID, baseRef, headRef), RepositoryID: repoID, BaseRef: baseRef, HeadRef: headRef, SnapshotID: id, OpenedAt: now, UpdatedAt: now, PinnedAt: now}
	desk.Version, _, _, _ = SuggestVersion(snap)
	saved, _, err := s.Store.CreateDesk(ctx, desk)
	if err != nil {
		return nil, nil, err
	}
	if saved.SnapshotID != id {
		snap, err = s.snapshot(ctx, saved.SnapshotID)
		if err != nil {
			return nil, nil, err
		}
	}

	return saved, snap, nil
}
