package recall

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Oversized corpora keep the same streaming read.
const maxVectorSnapshotBytes = 256 << 20
const maxCachedScopes = 2

type vectorSnapshotVersion struct {
	scope                                 string
	pointer, generation, sources, vectors int64
}

// VectorSnapshotStats reports bounded cache and revision metadata for one
// stored-vector read. It never contains vector values, entry IDs, or query text.
type VectorSnapshotStats struct {
	Cache            string
	EntryCount       int
	Bytes            int64
	LoadTime         time.Duration
	VersionReadTime  time.Duration
	PointerVersion   int64
	Generation       int64
	SourceRevision   int64
	VectorRevision   int64
	AfterPointer     int64
	AfterGeneration  int64
	AfterSources     int64
	AfterVectors     int64
	VersionStable    bool
	VersionAfterRead bool
}

// scopedSnapshot coalesces reads of the same scope. It retains two scopes
// within one byte budget so a small scoped query can leave shared memory warm.
type scopedSnapshot[K comparable, V any] struct {
	mu      sync.Mutex
	recent  []scopeSnapshotEntry[K, V]
	loading map[string]chan struct{}
}

type scopeSnapshotEntry[K comparable, V any] struct {
	scope   string
	version K
	value   V
	bytes   int64
}

type scopedSnapshotObservation[K comparable] struct {
	cache            string
	versionBefore    K
	versionAfter     K
	versionStable    bool
	versionAfterRead bool
	bytes            int64
	loadTime         time.Duration
	versionReadTime  time.Duration
}

func readVectorSnapshotVersion(ctx context.Context, scope string, db sqliteReader) (vectorSnapshotVersion, error) {
	version := vectorSnapshotVersion{scope: scope}
	err := db.QueryRowContext(ctx, `
SELECT active.version, COALESCE(g.version,0), COALESCE(revisions.source_version,0), COALESCE(revisions.vector_version,0)
FROM vector_generation_active active
LEFT JOIN vector_generations g ON g.generation_id=active.generation_id
LEFT JOIN vector_scope_read_version revisions ON revisions.scope=?
WHERE active.singleton=1`, scope).Scan(&version.pointer, &version.generation, &version.sources, &version.vectors)
	return version, err
}

func (s *scopedSnapshot[K, V]) cachedVersion(scope string) K {
	var zero K
	if s == nil {
		return zero
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, entry := range s.recent {
		if entry.scope == scope {
			return entry.version
		}
	}
	return zero
}

var ErrSnapshotChanged = errors.New("recall visibility changed during retrieval, retry the request")

func (s *scopedSnapshot[K, V]) getObserved(ctx context.Context, scope string, readVersion func() (K, error), load func() (V, error), size func(V) int64, budget int64) (V, scopedSnapshotObservation[K], error) {
	var zero V
	var observation scopedSnapshotObservation[K]
	waited, retried := false, false
	for {
		if err := ctx.Err(); err != nil {
			observation.cache = "cancelled"
			return zero, observation, err
		}
		versionStart := time.Now()
		version, err := readVersion()
		observation.versionReadTime += time.Since(versionStart)
		if err != nil {
			observation.cache = "version_error"
			return zero, observation, err
		}
		observation.versionBefore = version
		s.mu.Lock()
		for i, item := range s.recent {
			if item.scope != scope {
				continue
			}
			copy(s.recent[i:], s.recent[i+1:])
			s.recent[len(s.recent)-1] = scopeSnapshotEntry[K, V]{}
			s.recent = s.recent[:len(s.recent)-1]
			if item.version == version {
				s.recent = append(s.recent, item)
				s.mu.Unlock()
				observation.cache = "hit"
				if waited {
					observation.cache = "coalesced_hit"
				}
				observation.versionAfter = version
				observation.versionStable = true
				observation.versionAfterRead = true
				observation.bytes = item.bytes
				return item.value, observation, nil
			}
			break
		}
		if waiting := s.loading[scope]; waiting != nil {
			s.mu.Unlock()
			waited = true
			select {
			case <-waiting:
				continue
			case <-ctx.Done():
				observation.cache = "wait_cancelled"
				return zero, observation, ctx.Err()
			}
		}
		if s.loading == nil {
			s.loading = make(map[string]chan struct{})
		}
		done := make(chan struct{})
		s.loading[scope] = done
		s.mu.Unlock()

		loadStart := time.Now()
		value, err := load()
		observation.loadTime += time.Since(loadStart)
		item := scopeSnapshotEntry[K, V]{scope: scope, version: version, value: value}
		// The budget controls retention only. Every projection needs a
		// visibility check, including projections too large to retain.
		var versionErr error
		if err == nil {
			item.bytes = size(value)
			observation.bytes = item.bytes
			versionStart = time.Now()
			observation.versionAfter, versionErr = readVersion()
			observation.versionReadTime += time.Since(versionStart)
			observation.versionAfterRead = versionErr == nil
			observation.versionStable = versionErr == nil && observation.versionAfter == version
		}
		cacheable := err == nil && observation.versionStable && item.bytes <= budget
		s.mu.Lock()
		if cacheable {
			var resident int64
			for _, current := range s.recent {
				resident += current.bytes
			}
			for len(s.recent) == maxCachedScopes || resident+item.bytes > budget {
				resident -= s.recent[0].bytes
				s.recent[0] = scopeSnapshotEntry[K, V]{}
				s.recent = s.recent[1:]
			}
			s.recent = append(s.recent, item)
		}
		delete(s.loading, scope)
		close(done)
		s.mu.Unlock()
		switch {
		case err != nil:
			observation.cache = "load_error"
			return zero, observation, err
		case versionErr != nil:
			observation.cache = "miss_version_error"
			return zero, observation, versionErr
		case !observation.versionStable:
			if retried {
				observation.cache = "miss_version_changed"
				return zero, observation, ErrSnapshotChanged
			}
			retried = true
			observation = scopedSnapshotObservation[K]{loadTime: observation.loadTime, versionReadTime: observation.versionReadTime}
			continue
		case cacheable:
			observation.cache = "miss_cached"
		default:
			observation.cache = "miss_over_budget"
		}
		return value, observation, err
	}
}

func vectorSnapshotSize(vectors map[string][][]float64) int64 {
	var size int64
	for id, spaces := range vectors {
		// Account for the map entry, strings, slice headers and values.
		size += int64(64 + len(id) + 24*len(spaces))
		for _, space := range spaces {
			size += 8 * int64(len(space))
		}
	}
	return size
}
