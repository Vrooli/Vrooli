package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	corestorage "github.com/vrooli/api-core/storage"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	"image-tools/internal/diskpolicy"
	"image-tools/internal/modelenv"
)

var commitSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// CompanionFetcher fetches a pinned Hub repo into the managed Hub cache (not a
// local_dir tree), so a runtime that loads it by repo id finds it while the Hub
// is offline. HFSnapshotFetcher is the production implementation.
type CompanionFetcher interface {
	Companion(ctx context.Context, repo RepoSpec, hubCache string) error
}

// ValidateHubCompanions checks a source's companion declarations: each names a
// repo pinned to a full commit SHA and restricts the files it takes, so the
// bounded cache charge can never turn into a hidden full-model download.
func ValidateHubCompanions(source Source) error {
	seen := map[string]bool{}
	for i, c := range source.HubCompanions {
		id := strings.TrimSpace(c.RepoID)
		if parts := strings.Split(id, "/"); len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return fmt.Errorf("hub_companions[%d]: repo_id %q must look like org/name", i, c.RepoID)
		}
		if !commitSHA.MatchString(c.Revision) {
			return fmt.Errorf("hub_companions[%d] %s: revision must be a full 40-character commit SHA", i, id)
		}
		if len(c.AllowPatterns) == 0 {
			return fmt.Errorf("hub_companions[%d] %s: allow_patterns is required (companions are small config files, never a whole model)", i, id)
		}
		if seen[id] {
			return fmt.Errorf("hub_companions[%d]: %s is declared twice", i, id)
		}
		seen[id] = true
	}
	return nil
}

// HubCacheDir is the managed Hub cache the runtime reads offline.
func HubCacheDir() string { return modelenv.MustLoad().Pins(modelenv.Root())["HF_HUB_CACHE"] }

func companionSnapshotDir(hubCache string, repo RepoSpec) string {
	return filepath.Join(hubCache, "models--"+strings.ReplaceAll(repo.RepoID, "/", "--"), "snapshots", repo.Revision)
}

func companionRef(dir string) string {
	return filepath.Join(filepath.Dir(filepath.Dir(dir)), "refs", "main")
}

// Offline resolution requires both the snapshot and its active revision.
// A process may have stopped between those two writes.
func MissingCompanions(source Source) []RepoSpec {
	missing, _ := source.companionPlan()
	return missing
}

func (s Source) companionPlan() ([]RepoSpec, error) {
	if len(s.HubCompanions) == 0 {
		return nil, nil
	}
	if err := ValidateHubCompanions(s); err != nil {
		return s.HubCompanions, err
	}
	hub := HubCacheDir()
	var missing []RepoSpec
	for _, c := range s.HubCompanions {
		if !companionActive(hub, c) {
			missing = append(missing, c)
		}
	}
	return missing, nil
}

func companionActive(hub string, c RepoSpec) bool {
	dir := companionSnapshotDir(hub, c)
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	ref := companionRef(dir)
	if err := managedAsset(hub, ref); err != nil {
		return false
	}
	f, err := os.Open(ref)
	if err != nil {
		return false
	}
	defer f.Close()
	// Permit a trailing newline without reading arbitrary cache contents.
	revision, err := io.ReadAll(io.LimitReader(f, int64(len(c.Revision)+3)))
	return err == nil && len(revision) <= len(c.Revision)+2 && strings.TrimSpace(string(revision)) == c.Revision
}

// EnsureCompanions is the only place that fetches companion repositories.
func (a Acquirer) EnsureCompanions(ctx context.Context, source Source, emit func(int, string)) error {
	missing, err := source.companionPlan()
	if err != nil || len(missing) == 0 {
		return err
	}
	fetcher, ok := a.RepoFetch.(CompanionFetcher)
	if !ok {
		return errors.New("fetch: the configured repository fetcher cannot place hub companions in the managed cache")
	}
	hub := HubCacheDir()
	if err := corestorage.EnsureDirectory(hub, 0o755); err != nil {
		return err
	}
	emit = progressSink(emit)
	for _, c := range missing {
		emit(86, "fetching hub companion "+c.RepoID+"@"+ShortRev(c.Revision))
		if err := fetcher.Companion(ctx, c, hub); err != nil {
			return fmt.Errorf("fetch: hub companion %s: %w", c.RepoID, err)
		}
		if err := publishCompanion(hub, c); err != nil {
			return err
		}
	}
	return nil
}

func publishCompanion(hub string, c RepoSpec) error {
	dir := companionSnapshotDir(hub, c)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return fmt.Errorf("fetch: hub companion %s finished but %s is absent", c.RepoID, dir)
	}
	ref := companionRef(dir)
	if err := EnsureInsideRoot(hub, ref); err != nil {
		return err
	}
	repoDir := filepath.Dir(filepath.Dir(dir))
	size, err := directoryBytes(repoDir)
	if err != nil {
		return err
	}
	if size > HuggingFaceCacheAllowanceBytes-int64(len(c.Revision)) {
		return errors.Join(fmt.Errorf("fetch: hub companion %s took %d bytes, above the %d-byte companion allowance: narrow its allow_patterns", c.RepoID, size, HuggingFaceCacheAllowanceBytes), corestorage.RemoveTree(repoDir))
	}
	if err := corestorage.EnsureDirectory(filepath.Dir(ref), 0o755); err != nil {
		return err
	}
	return corestorage.WriteFileAtomic(ref, []byte(c.Revision), 0o644)
}

// RepairCompanions places missing companions for an install whose weights are
// already valid (it would otherwise plan no disk job at all). The write is
// bounded by the companion allowance and admitted like every other write.
func RepairCompanions(ctx context.Context, admit sharedcapacity.DiskJobAdmitter, owner, job string, acquirer Acquirer, source Source, emit func(int, string)) error {
	missing, err := source.companionPlan()
	if err != nil || len(missing) == 0 {
		return err
	}
	if admit == nil {
		return errors.New("fetch: shared host disk admission is unavailable; refusing to fetch hub companions")
	}
	hub := HubCacheDir()
	if err := corestorage.EnsureDirectory(hub, 0o755); err != nil {
		return err
	}
	canonical, err := canonicalDiskJobPath(hub)
	if err != nil {
		return err
	}
	lease, err := ReserveAttempt(ctx, admit, diskpolicy.Request(owner, job, []sharedcapacity.DiskJobPath{{Path: canonical, Role: hubRole, PeakBytes: HuggingFaceCacheAllowanceBytes}}))
	if err != nil {
		return fmt.Errorf("fetch: reserve disk for hub companions: %w", err)
	}
	workCtx, guard := MaintainDiskLease(ctx, lease, 45*time.Second)
	fetchErr := acquirer.EnsureCompanions(workCtx, source, emit)
	if stopErr := guard.Stop(); stopErr != nil {
		return errors.Join(fetchErr, stopErr)
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if _, completeErr := lease.Complete(cleanup); completeErr != nil {
		fetchErr = errors.Join(fetchErr, completeErr)
	}
	return fetchErr
}
