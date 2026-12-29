package files

// Read-time sync: bring the index in line with the files before any read.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path"
	"path/filepath"
	"time"
)

// Sync brings the index for corpus (or one topic) in line with the files.
// budget <= 0 means no limit. It returns the corpus paths left unsynced.
func (s *Service) Sync(ctx context.Context, corpus, topic string, budget time.Duration) (SyncReport, map[string]bool, error) {
	corpus, root, err := s.root(corpus)
	if err != nil {
		return SyncReport{}, nil, err
	}
	if err := validTopic(topic); err != nil {
		return SyncReport{}, nil, err
	}
	started := time.Now()
	select {
	case <-ctx.Done():
		return SyncReport{}, nil, ctx.Err()
	case s.syncSlot <- struct{}{}:
		defer func() { <-s.syncSlot }()
	}
	if err := ctx.Err(); err != nil {
		return SyncReport{}, nil, err
	}
	report := SyncReport{At: started.UTC()}
	walked := walk(ctx, root, topic)
	// Never reconcile a partial directory listing as a set of deletions.
	if err := ctx.Err(); err != nil {
		return report, nil, err
	}
	entries := walked.Entries
	report.Problems, report.Stats = walked.Problems, walked.Stats
	report.Seen = len(entries)
	prefix := ""
	if topic != "" {
		prefix = path.Join("topics", topic) + "/"
	}
	have, err := s.store.indexedUnder(ctx, corpus, prefix)
	if err != nil {
		return report, nil, err
	}
	changed := statChanged(entries, have)
	// Whatever is left in `have` no longer exists (or is now excluded).
	if err := s.removeAll(ctx, corpus, have); err != nil {
		return report, nil, err
	}
	report.Removed = len(have)
	// The read budget bounds the *apply* work, not the walk. The walk can take
	// seconds over a large corpus; counting it against the budget starved the
	// apply loop entirely (zero files reindexed per sync, the whole corpus
	// stuck pending), so the index never caught up.
	pending, err := s.applyWithin(ctx, corpus, root, changed, &report, time.Now(), budget)
	if err != nil {
		return report, nil, err
	}
	report.Pending = len(pending)
	report.Partial = len(pending) > 0
	report.Duration = time.Since(started)
	return report, pending, nil
}

// A zero limit represents a full read. Raising the cap on a small file
// does not invalidate it. Existing truncated rows need one refresh.
func (e Entry) readLimit() int64 {
	if e.Truncated() {
		return e.MaxBytes
	}
	return 0
}

type fileChange struct {
	Entry
	oldHash string
}

// Keep the prior content hash from the same index scan. Metadata-only
// changes to feed membership and tail line offsets require new chunk rows.
func statChanged(entries []Entry, have map[string]indexed) []fileChange {
	var changed []fileChange
	for _, e := range entries {
		old, ok := have[e.Path]
		delete(have, e.Path)
		if ok && old.Size == e.Size && old.MtimeNS == e.MtimeNS && old.ChangedNS == e.ChangedNS && old.Feed == e.Feed && old.ReadLimit == e.readLimit() {
			continue
		}
		if old.Feed != e.Feed || e.Kind.tail() && (e.Truncated() || old.ReadLimit != 0) {
			old.Hash = ""
		}
		changed = append(changed, fileChange{e, old.Hash})
	}
	return changed
}

// applyWithin reindexes changed files in batches until budget (<= 0: none)
// runs out, counting them in report, and returns the paths left pending.
func (s *Service) applyWithin(ctx context.Context, corpus, root string, changed []fileChange, report *SyncReport, started time.Time, budget time.Duration) (map[string]bool, error) {
	pending := map[string]bool{}
	for i := 0; i < len(changed); i += syncBatch {
		if budget > 0 && time.Since(started) > budget {
			for _, e := range changed[i:] {
				pending[e.Path] = true
			}
			break
		}
		n, err := s.apply(ctx, corpus, root, changed[i:min(i+syncBatch, len(changed))])
		report.Changed += n
		if err != nil {
			return nil, err
		}
	}
	return pending, nil
}

// apply reindexes a batch in one transaction. Content-identical files only
// get their stat refreshed.
func (s *Service) apply(ctx context.Context, corpus, root string, batch []fileChange) (int, error) {
	tx, err := s.beginUpdate(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	changed := 0
	for _, e := range batch {
		did, err := s.reindex(ctx, tx, corpus, root, e.Entry, e.oldHash)
		if err != nil {
			return 0, err
		}
		if did {
			changed++
		}
	}
	if err := tx.publish(ctx, &s.vectors); err != nil {
		return 0, err
	}
	return changed, nil
}

// reindex rereads one file inside tx: a vanished or unreadable file is
// dropped, identical content only refreshes its stat, anything else is
// rechunked. It reports whether the content changed.
func (s *Service) reindex(ctx context.Context, tx *chunkUpdate, corpus, root string, e Entry, oldHash string) (bool, error) {
	content, firstLine, err := readCapped(filepath.Join(root, filepath.FromSlash(e.Path)), e.Kind, e.Size, e.MaxBytes)
	if err != nil {
		// Vanished or unreadable between walk and read: drop it.
		return false, s.store.remove(ctx, tx, corpus, e.Path)
	}
	sum := sha256.Sum256(content)
	hash := hex.EncodeToString(sum[:])
	if oldHash == hash {
		return false, s.store.touch(ctx, tx, corpus, e)
	}
	return true, s.store.replace(ctx, tx, corpus, e, hash, chunkFile(e.Kind, content, firstLine))
}
