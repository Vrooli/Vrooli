package fetch

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	corestorage "github.com/vrooli/api-core/storage"
)

var (
	ErrInsufficientDisk     = errors.New("fetch: insufficient disk space for download")
	ErrChecksumMismatch     = errors.New("fetch: downloaded artifact checksum mismatch")
	ErrNoDownloadSource     = errors.New("fetch: no download source")
	ErrLocalPathMissing     = errors.New("fetch: local artifact path does not exist")
	ErrRepoRevisionUnpinned = errors.New("fetch: repository revision must be pinned")
	ErrCleanupUnverified    = errors.New("fetch: acquisition staging cleanup could not be verified")
	// ErrOutsideManagedRoot refuses an acquisition whose destination is not
	// inside the managed model root: model bytes never land anywhere Image Tools
	// does not manage.
	ErrOutsideManagedRoot = errors.New("fetch: model bytes may only be written inside the managed model root")
)

// Source is shared by weight and conditioning catalogs. Documentation URLs are
// never download targets; DownloadURL is an explicit custom artifact source.
type Source struct {
	DownloadURL  string   `json:"download_url"`
	SourceRepo   string   `json:"source_repo"`
	DocsURL      string   `json:"docs_url"`
	UpdateSource string   `json:"update_source"`
	LocalPath    string   `json:"local_path,omitempty"`
	Assets       []Asset  `json:"assets,omitempty"`
	Repo         RepoSpec `json:"repo,omitempty"`
	// TreeSHA256 pins the complete managed tree independently of the primary asset checksum.
	TreeSHA256 string `json:"tree_sha256,omitempty"`
	// HubCompanions are small pinned Hub repos the model's runtime reads by
	// repo id at load time (diffusers from_single_file resolves its pipeline
	// config and tokenizer this way). Inference runs offline, so the governed
	// install fetches them into the managed Hub cache and a missing one fails
	// the install instead of silently downloading during a job.
	HubCompanions []RepoSpec `json:"hub_companions,omitempty"`
	Manual        bool       `json:"manual,omitempty"`
	Checksum      Checksum   `json:"checksum"`
}

type Checksum struct {
	Algo   string `json:"algo"`
	Value  string `json:"value"`
	Status string `json:"status"`
}

func (s Source) HasRepo() bool { return strings.TrimSpace(s.Repo.RepoID) != "" }
func (s Source) HasFetchStrategy() bool {
	return strings.TrimSpace(s.LocalPath) != "" || s.HasRepo() || len(s.Assets) > 0
}

// Acquirer owns validation and publication, while each catalog owns its
// lifecycle and durable record. Callers hold an exclusive collection lease.
type Acquirer struct {
	Root      string
	Download  Downloader
	RepoFetch RepoFetcher
	DiskAvail DiskSpaceFunc
	removeAll func(string) error
	// DiskProgressObserver extends or refuses growth for host-admitted installs.
	// Asset downloads call it before writing a chunk; external repository
	// fetchers are polled and can write between observations.
	DiskProgressObserver func(context.Context, string, int64, int64) error
}

type Acquisition struct {
	Path, Checksum string
	SizeBytes      int64
}

func progressSink(emit func(int, string)) func(int, string) {
	if emit == nil {
		return func(int, string) {}
	}
	return emit
}

func (a Acquirer) Acquire(ctx context.Context, source Source, destination, pinned string, sizeMB int, emit func(int, string)) (out Acquisition, err error) {
	if source.LocalPath != "" {
		return acquireLocal(ctx, source, pinned)
	}
	if err := a.prepareDestination(destination, sizeMB); err != nil {
		return out, err
	}
	assets, err := source.installAssets(pinned)
	if err != nil {
		return out, err
	}
	stage, resumed, err := claimStage(ctx, a.Root, destination, source)
	if err != nil {
		return out, err
	}
	defer ReleaseStage(stage)
	defer func() {
		if cleanupErr := a.removeOwnedTree(stage); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("%w: %s: %v", ErrCleanupUnverified, stage, cleanupErr))
		}
	}()
	emit = progressSink(emit)
	if resumed {
		emit(5, "resuming partial download left by an interrupted install")
	}
	if out, err = a.populate(ctx, source, stage, pinned, assets, emit); err != nil {
		return out, err
	}
	if err := a.EnsureCompanions(ctx, source, emit); err != nil {
		return out, err
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	err = a.publish(stage, destination, &out)
	return out, err
}

func (a Acquirer) prepareDestination(destination string, sizeMB int) error {
	if strings.TrimSpace(a.Root) == "" {
		return errors.New("fetch: acquirer root is required to place staging")
	}
	if err := EnsureInsideRoot(a.Root, destination); err != nil {
		return err
	}
	if a.DiskAvail != nil {
		available, err := a.DiskAvail(a.Root)
		if err != nil {
			return fmt.Errorf("fetch: check disk space: %w", err)
		}
		if required := RequiredBytes(sizeMB); available < required {
			return fmt.Errorf("%w: need ~%d MiB free at %s, have %d MiB", ErrInsufficientDisk, required>>20, a.Root, available>>20)
		}
	}
	return corestorage.EnsureDirectory(filepath.Dir(destination), 0o755)
}

func (a Acquirer) publish(stage, destination string, out *Acquisition) error {
	// A failed replacement cannot destroy an existing installation. Both renames
	// stay on this filesystem; interrupted prior artifacts remain recoverable.
	previous := stage + PreviousSuffix
	if err := corestorage.RenameFile(destination, previous); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := corestorage.RenameFile(stage, destination); err != nil {
		if _, statErr := os.Stat(previous); statErr == nil {
			err = errors.Join(err, corestorage.RenameFile(previous, destination))
		}
		return err
	}
	out.Path = destination
	if err := a.removeOwnedTree(previous); err != nil {
		return errors.Join(fmt.Errorf("%w: previous artifact cleanup failed: %s", ErrCleanupUnverified, previous), err)
	}
	if _, err := os.Lstat(previous); !os.IsNotExist(err) {
		if err == nil {
			err = fmt.Errorf("previous artifact still exists")
		}
		return fmt.Errorf("%w: verify previous artifact cleanup at %s: %v", ErrCleanupUnverified, previous, err)
	}
	return nil
}

func (a Acquirer) removeOwnedTree(path string) error {
	if a.removeAll != nil {
		return a.removeAll(path)
	}
	return corestorage.RemoveTree(path)
}

// Repo pins describe a tree. A standalone asset bundle records the first
// file's digest, even if it also has a separate full-tree constraint.
func (a Acquirer) populate(ctx context.Context, source Source, dir, pinned string, assets []Asset, emit func(int, string)) (out Acquisition, err error) {
	if err := a.repo(ctx, source, dir, emit); err != nil {
		return out, err
	}
	for i, asset := range assets {
		sum, n, err := a.asset(ctx, dir, asset, emit, 5+80*i/len(assets), 80/len(assets))
		if err != nil {
			return out, err
		}
		if i == 0 {
			out.Checksum = sum
		}
		out.SizeBytes += n
	}
	if source.HasRepo() || source.TreeSHA256 != "" {
		receipt, err := source.checkedTree(ctx, dir, pinned, assets)
		if err != nil {
			return out, err
		}
		if source.HasRepo() {
			out.Checksum, out.SizeBytes = receipt.checksum, receipt.size
		}
	}
	return out, ctx.Err()
}

func (a Acquirer) repo(ctx context.Context, source Source, dir string, emit func(int, string)) error {
	if !source.HasRepo() {
		return nil
	}
	repo := source.Repo
	if a.RepoFetch == nil {
		return ErrNoDownloadSource
	}
	if strings.TrimSpace(repo.Revision) == "" {
		return ErrRepoRevisionUnpinned
	}
	emit(5, "fetching "+repo.RepoID+"@"+ShortRev(repo.Revision))
	progress := func(done, total int64) {
		if total > 0 {
			emit(5+int(80*done/total), "fetching "+repo.RepoID)
		}
	}
	var fetchErr error
	if a.DiskProgressObserver != nil {
		observed, ok := a.RepoFetch.(ObservedRepoFetcher)
		if !ok {
			return fmt.Errorf("fetch: configured repository fetcher cannot enforce bounded disk progress")
		}
		fetchErr = observed.SnapshotObserved(ctx, repo, dir, func(done, total int64) error {
			progress(done, total)
			return a.DiskProgressObserver(ctx, dir, done, total)
		})
	} else {
		fetchErr = a.RepoFetch.Snapshot(ctx, repo, dir, progress)
	}
	if fetchErr != nil {
		return fetchErr
	}
	emit(88, "verifying snapshot")
	// Verify the upstream snapshot before adding separately versioned files.
	if len(source.Assets) > 0 {
		_, fetchErr = repo.manifest(ctx, dir)
	}
	return fetchErr
}

func (a Acquirer) asset(ctx context.Context, dir string, asset Asset, emit func(int, string), base, span int) (string, int64, error) {
	dest := filepath.Join(dir, asset.Filename)
	if err := managedAsset(dir, dest); err != nil {
		return "", 0, err
	}
	if err := corestorage.EnsureDirectory(filepath.Dir(dest), 0o755); err != nil {
		return "", 0, err
	}
	message := "downloading " + asset.Filename
	emit(base, message)
	progress := func(done, total int64) {
		if total > 0 {
			emit(base+int(int64(span)*done/total), message)
		}
	}
	sum, size, err := a.downloadAsset(ctx, dest, asset, progress)
	if err != nil {
		return "", 0, err
	}
	emit(base+span, "validating "+asset.Filename)
	return asset.check(ctx, dest, sum, size)
}

func (a Acquirer) downloadAsset(ctx context.Context, dest string, asset Asset, progress func(int64, int64)) (string, int64, error) {
	observe := func(done, total int64) error {
		progress(done, total)
		if a.DiskProgressObserver == nil {
			return nil
		}
		return a.DiskProgressObserver(ctx, dest, done, total)
	}
	if downloader, ok := a.Download.(resumableDigestDownloader); ok && ValidSHA256(asset.SHA256) {
		return retryPinnedDownload(ctx, downloader, asset.URL, dest, asset.SHA256, observe)
	}
	if downloader, ok := a.Download.(digestDownloader); ok {
		return downloader.downloadWithDigest(ctx, asset.URL, dest, observe)
	}
	if a.Download == nil {
		return "", 0, ErrNoDownloadSource
	}
	if a.DiskProgressObserver == nil {
		return "", 0, a.Download.Download(ctx, asset.URL, dest, progress)
	}
	downloader, ok := a.Download.(ObservedDownloader)
	if !ok {
		return "", 0, errors.New("fetch: configured downloader cannot enforce bounded disk progress")
	}
	return "", 0, downloader.DownloadObserved(ctx, asset.URL, dest, observe)
}

func (s Source) installAssets(pinned string) ([]Asset, error) {
	if s.HasRepo() {
		if len(s.Assets) == 0 {
			return nil, nil
		}
		if s.Checksum.Value != "" {
			return nil, errors.New("fetch: combined repo+asset sources use per-asset hashes and a captured tree receipt; source checksum must be empty")
		}
	}
	assets, err := s.ResolvedAssets()
	if err != nil {
		return nil, err
	}
	if s.HasRepo() {
		return assets, nil
	}
	// The primary asset carries the catalog checksum. Florence and SigLIP,
	// for example, list their small configuration files before the weights.
	// ResolvedAssets returns a copy, so this does not reorder the catalog.
	if pin := s.Checksum.Value; pin != "" {
		for i, asset := range assets {
			if strings.EqualFold(pin, asset.SHA256) {
				assets[0], assets[i] = assets[i], assets[0]
				return assets, nil
			}
		}
		if strings.TrimSpace(assets[0].SHA256) != "" {
			return nil, fmt.Errorf("%w: catalog checksum does not identify any declared asset", ErrChecksumMismatch)
		}
	}
	if strings.TrimSpace(assets[0].SHA256) == "" {
		assets[0].SHA256 = s.pin(pinned)
	}
	return assets, nil
}

func (s Source) ResolvedAssets() ([]Asset, error) {
	assets := append([]Asset(nil), s.Assets...)
	if len(assets) == 0 && s.DownloadURL != "" {
		assets = []Asset{{URL: s.DownloadURL, SHA256: s.Checksum.Value}}
	}
	if len(assets) == 0 {
		return nil, ErrNoDownloadSource
	}
	seen := map[string]bool{}
	for i := range assets {
		if strings.TrimSpace(assets[i].URL) == "" {
			return nil, fmt.Errorf("fetch: asset %d has no url", i)
		}
		if assets[i].Filename == "" {
			u, err := url.Parse(assets[i].URL)
			if err != nil {
				return nil, err
			}
			assets[i].Filename = path.Base(u.Path)
		}
		name := assets[i].Filename
		if !validAssetName(name) || seen[filepath.Clean(name)] {
			return nil, fmt.Errorf("fetch: invalid or repeated artifact filename %q", name)
		}
		seen[filepath.Clean(name)] = true
	}
	return assets, nil
}

// RequiredBytes includes 15 percent working room. Saturate oversized
// declarations so arithmetic overflow cannot reduce a capacity check.
func RequiredBytes(sizeMB int) int64 {
	if int64(sizeMB) > math.MaxInt64>>20 {
		return math.MaxInt64
	}
	size := int64(max(0, sizeMB)) << 20
	slack := size/20*3 + size%20*3/20
	if size > math.MaxInt64-slack {
		return math.MaxInt64
	}
	return max(256<<20, size+slack)
}

func verifyChecksum(expected, actual string) error {
	if expected = strings.TrimSpace(expected); expected != "" && !strings.EqualFold(expected, actual) {
		return fmt.Errorf("%w: expected %s got %s", ErrChecksumMismatch, expected, actual)
	}
	return nil
}

// EnsureInsideRoot fails loudly unless destination is a strict descendant of
// root (after symlink resolution of the deepest existing ancestor), so a catalog
// entry, an import or a bug can never aim an acquisition at another directory.
func EnsureInsideRoot(root, destination string) error {
	canonicalRoot, err := canonicalDiskJobPath(root)
	if err != nil {
		return fmt.Errorf("%w: resolve managed root %s: %v", ErrOutsideManagedRoot, root, err)
	}
	canonicalDest, err := canonicalDiskJobPath(filepath.Dir(destination))
	if err != nil {
		return fmt.Errorf("%w: resolve destination %s: %v", ErrOutsideManagedRoot, destination, err)
	}
	canonicalDest = filepath.Join(canonicalDest, filepath.Base(destination))
	rel, err := filepath.Rel(canonicalRoot, canonicalDest)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return fmt.Errorf("%w: destination %s is outside the managed root %s; use `image-tools models install`, which stages under the root, instead of pointing a download elsewhere", ErrOutsideManagedRoot, destination, root)
	}
	return nil
}
