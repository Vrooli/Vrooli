package destinations

import (
	"context"
	"errors"
	"sync"
	"time"

	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/failures"
)

// proofLife is how long one successful opening answers for a repository. Every
// backup opens it again anyway and fails on what is broken, so the proof only
// saves the openings in between: a run of three hundred targets needs one, not
// one for each.
const proofLife = time.Hour

// storeKey names one repository on one volume. A different disk, path or
// repository is not covered by an earlier proof.
type storeKey struct{ path, marker, volume string }

type proofs struct {
	mu   sync.Mutex
	last map[string]proof
}

type proof struct {
	of storeKey
	at time.Time
}

func (p *proofs) holds(id string, of storeKey) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	last, ok := p.last[id]
	return ok && last.of == of && time.Since(last.at) < proofLife
}

func (p *proofs) keep(id string, of storeKey) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.last == nil {
		p.last = map[string]proof{}
	}
	p.last[id] = proof{of: of, at: time.Now()}
}

// renew makes a write that worked count as an opening, so that one snapshot of
// many hours does not cost another look before its retention.
func (p *proofs) renew(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if last, ok := p.last[id]; ok {
		last.at = time.Now()
		p.last[id] = last
	}
}

func (p *proofs) drop(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.last, id)
}

// connect registers the path with resource-kopia when it is not the registered
// one. Connecting opens the repository, so it is left out when it would change
// nothing.
func (s *service) connect(ctx context.Context, name, path string) error {
	if registered, err := s.eng.RepoRegisteredPath(ctx, name); err != nil {
		return err
	} else if registered == path {
		return nil
	}
	return s.eng.RepoRebind(ctx, name, path)
}

// proveOpen shows with one listing that the key opens this repository, and that
// its index and the records of its snapshots can be read. path is where the
// repository really lies.
func (s *service) proveOpen(ctx context.Context, d Destination, path string) error {
	of := storeKey{path: path}
	if d.BackendKind == BackendFilesystem {
		of.marker, _ = repositoryUniqueID(path)
	}
	if d.DeviceIdentity != nil {
		of.volume = d.DeviceIdentity.UUID + "/" + d.DeviceIdentity.Serial
	}
	if s.proofs.holds(d.ID, of) {
		return nil
	}
	last, _, err := s.repo.Measurement(ctx, d.ID)
	if err != nil {
		return err
	}
	if last.Damage != "" {
		// It may have been repaired or accepted since. If that can't be found
		// out now, the damage on record still counts.
		if now, err := s.measure(ctx, d); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if _, seenAgain := errors.AsType[failures.StoreUnreadable](err); seenAgain {
				return err
			}
			return failures.StoreUnreadable{Finding: now.Damage, Err: err}
		}
	}
	began := time.Now()
	if _, err := s.eng.SnapshotList(engine.WithPatience(ctx, engine.ForALook), d.Name, ""); err != nil {
		cause := failures.Classify(err)
		if ctx.Err() != nil || failures.NothingLearned(cause.Code) || cause.Code == failures.ProcessInterrupted || cause.Category == failures.CategoryCredential {
			return err
		}
		return failures.StoreUnreadable{Finding: "repository snapshot metadata could not be enumerated", Err: err}
	}
	s.proofs.keep(d.ID, of)
	return s.repo.SaveOpening(ctx, d.ID, time.Since(began))
}

func (s *service) LastOpening(ctx context.Context, id string) (time.Duration, error) {
	return s.repo.Opening(ctx, id)
}

// ProveStore resolves a destination for reading and shows that its repository
// opens. See proveOpen.
func (s *service) ProveStore(ctx context.Context, id string) (Destination, error) {
	var proven Destination
	err := s.WithResolvedDestinationForRead(ctx, id, func(d Destination) error {
		proven = d
		return s.proveOpen(ctx, d, d.RepositoryLocation)
	})
	return proven, err
}

// Reachable checks the drive, its identity and that the repository is there,
// without opening the repository.
func (s *service) Reachable(ctx context.Context, id string) error {
	d, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	_, _, err = s.locateForRead(ctx, d)
	return err
}
