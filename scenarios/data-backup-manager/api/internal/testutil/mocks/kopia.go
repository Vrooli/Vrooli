package mocks

import (
	"context"
	"fmt"
	"sync"
	"time"

	"data-backup-manager/internal/engine"
)

// FakeKopiaEngine satisfies engine.KopiaEngine for tests that must not touch
// kopia or the network. Each method has an overridable func field so a test
// can program exactly the behavior it needs (canned stats, an injected error,
// a checksum-mismatch on verify); when a func field is nil the fake records
// the call and returns a sensible default. Every call is recorded in Calls so
// tests can assert engine interactions after the fact.
//
// The defaults model a minimally-working engine: RepoCreate succeeds and
// remembers the repo; SnapshotCreate returns a deterministic incrementing id;
// RepoStatus reports encryption on. Tests that need failure or specific values
// set the matching func field.
type FakeKopiaEngine struct {
	mu sync.Mutex

	// Programmable behavior. Leave nil to use the default.
	RepoCreateFn         func(ctx context.Context, spec engine.RepoSpec) error
	RepoConnectFn        func(ctx context.Context, spec engine.RepoSpec) error
	RepoRebindFn         func(ctx context.Context, repo, absolutePath string) error
	RepoRegisteredPathFn func(ctx context.Context, repo string) (string, error)
	RepoInventoryAtFn    func(ctx context.Context, repo, absolutePath string) ([]engine.Snapshot, error)
	RepoStatusFn         func(ctx context.Context, repo string) (engine.RepoStatus, error)
	PassphraseRefFn      func(repo string) string
	RepoStatsFn          func(ctx context.Context, repo string) (engine.RepoStats, error)
	RepoMaintenanceFn    func(ctx context.Context, repo string) (engine.Maintenance, error)
	RepoMaintainFn       func(ctx context.Context, repo string) error
	RepoDeleteFn         func(ctx context.Context, repo string) error
	SnapshotCreateFn     func(ctx context.Context, repo, path string, meta engine.SnapshotMetadata) (engine.Snapshot, error)
	SnapshotListFn       func(ctx context.Context, repo, path string) ([]engine.Snapshot, error)
	SnapshotListByTagsFn func(ctx context.Context, repo string, tags []string) ([]engine.Snapshot, error)
	SnapshotRestoreFn    func(ctx context.Context, repo, snapshotID, target string) error
	SnapshotVerifyFn     func(ctx context.Context, repo, snapshotID string, verifyPercent int) error
	SnapshotDeleteFn     func(ctx context.Context, repo, snapshotID string) error
	BrowseSnapshotFn     func(ctx context.Context, repo, snapshotID, path string) ([]engine.SnapshotEntry, error)
	ApplyRetentionFn     func(ctx context.Context, repo, source string, policy engine.RetentionPolicy) (int, error)

	// Recorded state.
	Calls         []string
	Repos         []engine.RepoSpec
	SnapshotMetas []engine.SnapshotMetadata
	snapshotSeq   int
	connected     map[string]string
}

// Compile-time guarantee.
var _ engine.KopiaEngine = (*FakeKopiaEngine)(nil)

func (f *FakeKopiaEngine) record(format string, args ...any) {
	f.Calls = append(f.Calls, fmt.Sprintf(format, args...))
}

func (f *FakeKopiaEngine) RepoCreate(ctx context.Context, spec engine.RepoSpec) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("RepoCreate(%s,%s)", spec.Name, spec.Backend)
	if f.RepoCreateFn != nil {
		return f.RepoCreateFn(ctx, spec)
	}
	f.Repos = append(f.Repos, spec)
	return nil
}

func (f *FakeKopiaEngine) RepoConnect(ctx context.Context, spec engine.RepoSpec) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("RepoConnect(%s,%s)", spec.Name, spec.Backend)
	if f.RepoConnectFn != nil {
		return f.RepoConnectFn(ctx, spec)
	}
	return nil
}

func (f *FakeKopiaEngine) RepoRebind(ctx context.Context, repo, absolutePath string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("RepoRebind(%s,%s)", repo, absolutePath)
	if f.RepoRebindFn != nil {
		if err := f.RepoRebindFn(ctx, repo, absolutePath); err != nil {
			return err
		}
	}
	if f.connected == nil {
		f.connected = map[string]string{}
	}
	f.connected[repo] = absolutePath
	return nil
}

func (f *FakeKopiaEngine) RepoRegisteredPath(ctx context.Context, repo string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.RepoRegisteredPathFn != nil {
		return f.RepoRegisteredPathFn(ctx, repo)
	}
	return f.connected[repo], nil
}

func (f *FakeKopiaEngine) RepoStatus(ctx context.Context, repo string) (engine.RepoStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("RepoStatus(%s)", repo)
	if f.RepoStatusFn != nil {
		return f.RepoStatusFn(ctx, repo)
	}
	return engine.RepoStatus{EncryptionAlgorithm: "AES256-GCM-HMAC-SHA256", Connected: true}, nil
}

// PassphraseRef mirrors the production credential-authority convention by
// default so tests can assert the bundle carries the real identity/field
// reference; override PassphraseRefFn
// to inject a custom value.
func (f *FakeKopiaEngine) PassphraseRef(repo string) string {
	if f.PassphraseRefFn != nil {
		return f.PassphraseRefFn(repo)
	}
	return "vrooli/kopia/" + repo + ":repository-passphrase"
}

func (f *FakeKopiaEngine) RepoStats(ctx context.Context, repo string) (engine.RepoStats, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("RepoStats(%s)", repo)
	if f.RepoStatsFn != nil {
		return f.RepoStatsFn(ctx, repo)
	}
	return engine.RepoStats{}, nil
}

func (f *FakeKopiaEngine) RepoMaintenance(ctx context.Context, repo string) (engine.Maintenance, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("RepoMaintenance(%s)", repo)
	if f.RepoMaintenanceFn != nil {
		return f.RepoMaintenanceFn(ctx, repo)
	}
	return engine.Maintenance{Owner: "me@here", LastFull: time.Now()}, nil
}

func (f *FakeKopiaEngine) RepoMaintain(ctx context.Context, repo string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("RepoMaintain(%s)", repo)
	if f.RepoMaintainFn != nil {
		return f.RepoMaintainFn(ctx, repo)
	}
	return nil
}

func (f *FakeKopiaEngine) RepoDelete(ctx context.Context, repo string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("RepoDelete(%s)", repo)
	if f.RepoDeleteFn != nil {
		return f.RepoDeleteFn(ctx, repo)
	}
	return nil
}

func (f *FakeKopiaEngine) SnapshotCreate(ctx context.Context, repo, path string, meta engine.SnapshotMetadata) (engine.Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("SnapshotCreate(%s,%s)", repo, path)
	f.SnapshotMetas = append(f.SnapshotMetas, meta)
	if f.SnapshotCreateFn != nil {
		return f.SnapshotCreateFn(ctx, repo, path, meta)
	}
	f.snapshotSeq++
	return engine.Snapshot{ID: fmt.Sprintf("snap-%d", f.snapshotSeq), Path: path, Source: FakeSnapshotSource(meta, path)}, nil
}

func (f *FakeKopiaEngine) SnapshotList(ctx context.Context, repo, path string) ([]engine.Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("SnapshotList(%s,%s)", repo, path)
	if f.SnapshotListFn != nil {
		return f.SnapshotListFn(ctx, repo, path)
	}
	return nil, nil
}

func (f *FakeKopiaEngine) RepoInventoryAt(ctx context.Context, repo, absolutePath string) ([]engine.Snapshot, error) {
	f.record("RepoInventoryAt(%s,%s)", repo, absolutePath)
	if f.RepoInventoryAtFn != nil {
		return f.RepoInventoryAtFn(ctx, repo, absolutePath)
	}
	return nil, nil
}

func (f *FakeKopiaEngine) SnapshotListByTags(ctx context.Context, repo string, tags []string) ([]engine.Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("SnapshotListByTags(%s,%v)", repo, tags)
	if f.SnapshotListByTagsFn != nil {
		return f.SnapshotListByTagsFn(ctx, repo, tags)
	}
	if f.SnapshotListFn != nil {
		return f.SnapshotListFn(ctx, repo, "")
	}
	return nil, nil
}

func (f *FakeKopiaEngine) SnapshotRestore(ctx context.Context, repo, snapshotID, target string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("SnapshotRestore(%s,%s,%s)", repo, snapshotID, target)
	if f.SnapshotRestoreFn != nil {
		return f.SnapshotRestoreFn(ctx, repo, snapshotID, target)
	}
	return nil
}

func (f *FakeKopiaEngine) SnapshotDelete(ctx context.Context, repo, snapshotID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("SnapshotDelete(%s,%s)", repo, snapshotID)
	if f.SnapshotDeleteFn != nil {
		return f.SnapshotDeleteFn(ctx, repo, snapshotID)
	}
	return nil
}

func (f *FakeKopiaEngine) SnapshotVerify(ctx context.Context, repo, snapshotID string, verifyPercent int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("SnapshotVerify(%s,%s,%d)", repo, snapshotID, verifyPercent)
	if f.SnapshotVerifyFn != nil {
		return f.SnapshotVerifyFn(ctx, repo, snapshotID, verifyPercent)
	}
	return nil
}

func (f *FakeKopiaEngine) BrowseSnapshot(ctx context.Context, repo, snapshotID, path string) ([]engine.SnapshotEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("BrowseSnapshot(%s,%s,%s)", repo, snapshotID, path)
	if f.BrowseSnapshotFn != nil {
		return f.BrowseSnapshotFn(ctx, repo, snapshotID, path)
	}
	return nil, nil
}

// ApplyRetention defaults to a source that already honors its bound.
func (f *FakeKopiaEngine) ApplyRetention(ctx context.Context, repo, source string, policy engine.RetentionPolicy) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("ApplyRetention(%s,%s,%d,%d,%d,%d,%d,%d)", repo, source, policy.KeepLatest, policy.KeepHourly, policy.KeepDaily, policy.KeepWeekly, policy.KeepMonthly, policy.KeepAnnual)
	if f.ApplyRetentionFn != nil {
		return f.ApplyRetentionFn(ctx, repo, source, policy)
	}
	return policy.KeepLatest + policy.KeepHourly + policy.KeepDaily + policy.KeepWeekly + policy.KeepMonthly + policy.KeepAnnual, nil
}

// FakeSnapshotSource is the source identity the fake records a snapshot
// under: like kopia, the override source wins over the captured path, and it
// is deliberately not equal to either so tests catch code that retains by path.
func FakeSnapshotSource(meta engine.SnapshotMetadata, path string) string {
	if meta.OverrideSource != "" {
		return "fake@host:/recorded/" + meta.OverrideSource
	}
	return "fake@host:" + path
}
