package fetch

import (
	"context"
	"errors"
	"fmt"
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

func (a Acquirer) Acquire(ctx context.Context, source Source, destination, pinned string, sizeMB int, emit func(int, string)) (out Acquisition, err error) {
	if emit == nil {
		emit = func(int, string) {}
	}
	if source.LocalPath != "" {
		return acquireLocal(source, pinned)
	}
	if strings.TrimSpace(a.Root) == "" {
		return out, errors.New("fetch: acquirer root is required to place staging")
	}
	if err := EnsureInsideRoot(a.Root, destination); err != nil {
		return out, err
	}
	if a.DiskAvail != nil {
		available, err := a.DiskAvail(a.Root)
		if err != nil {
			return out, fmt.Errorf("fetch: check disk space: %w", err)
		}
		if required := RequiredBytes(sizeMB); available < required {
			return out, fmt.Errorf("%w: need ~%d MiB free at %s, have %d MiB", ErrInsufficientDisk, required>>20, a.Root, available>>20)
		}
	}
	if err := corestorage.EnsureDirectory(filepath.Dir(destination), 0o755); err != nil {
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
	if resumed {
		emit(5, "resuming partial download left by an interrupted install")
	}
	if source.HasRepo() && len(source.Assets) > 0 {
		// Some capabilities combine a pinned upstream directory with separately
		// versioned auxiliary assets (for example a ControlNet weight snapshot,
		// pose task bundle and license notice). Verify each asset at fetch time,
		// then pin the complete published tree as one installed capability.
		if source.Checksum.Value != "" {
			return out, fmt.Errorf("fetch: combined repo+asset sources use per-asset hashes and a captured tree receipt; source checksum must be empty")
		}
		if _, _, err = a.repo(ctx, source, stage, "", emit); err == nil {
			_, _, err = a.assets(ctx, source, stage, "", emit)
		}
		if err == nil {
			out.Checksum, out.SizeBytes, err = TreeManifestHash(stage)
			if err == nil && pinned != "" {
				err = verifyChecksum(pinned, out.Checksum)
			}
		}
	} else if source.HasRepo() {
		out.Checksum, out.SizeBytes, err = a.repo(ctx, source, stage, pinned, emit)
	} else {
		out.Checksum, out.SizeBytes, err = a.assets(ctx, source, stage, pinned, emit)
	}
	if err != nil {
		return out, err
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if source.TreeSHA256 != "" {
		manifest, err := readTreeManifestContext(ctx, stage)
		if err != nil {
			return out, err
		}
		if err := verifyChecksum(source.TreeSHA256, manifest.checksum); err != nil {
			return out, fmt.Errorf("fetch: staged tree: %w", err)
		}
	}
	// Companions are part of the same install: a model whose runtime needs a Hub
	// repo that cannot be placed in the managed cache is not published.
	if err := a.EnsureCompanions(ctx, source, emit); err != nil {
		return out, err
	}
	// A failed replacement cannot destroy an existing installation. Both renames
	// stay on this filesystem; interrupted prior artifacts remain recoverable.
	previous := stage + PreviousSuffix
	if err := corestorage.RenameFile(destination, previous); err != nil && !errors.Is(err, os.ErrNotExist) {
		return out, err
	}
	if err := corestorage.RenameFile(stage, destination); err != nil {
		if _, statErr := os.Stat(previous); statErr == nil {
			err = errors.Join(err, corestorage.RenameFile(previous, destination))
		}
		return out, err
	}
	out.Path = destination
	if err := a.removeOwnedTree(previous); err != nil {
		return out, errors.Join(fmt.Errorf("%w: previous artifact cleanup failed: %s", ErrCleanupUnverified, previous), err)
	}
	if _, err := os.Lstat(previous); !os.IsNotExist(err) {
		if err == nil {
			err = fmt.Errorf("previous artifact still exists")
		}
		return out, fmt.Errorf("%w: verify previous artifact cleanup at %s: %v", ErrCleanupUnverified, previous, err)
	}
	return out, nil
}

func (a Acquirer) removeOwnedTree(path string) error {
	if a.removeAll != nil {
		return a.removeAll(path)
	}
	return corestorage.RemoveTree(path)
}

// ValidateInstalled rechecks an existing installation against the current
// catalog manifest. The persisted checksum is a fallback pin for artifacts
// whose upstream catalog does not publish one; a newly declared checksum is
// authoritative when the catalog changes.
func (a Acquirer) ValidateInstalled(source Source, installed, pinned string) error {
	if source.LocalPath != "" {
		_, err := acquireLocal(source, pinned)
		return err
	}
	if source.TreeSHA256 != "" {
		_, _, err := a.ValidateInstalledTree(context.Background(), source, installed)
		return err
	}
	if source.HasRepo() {
		manifest, err := readRepoManifest(installed, source.Repo)
		if err != nil {
			return err
		}
		if err := verifyChecksum(firstNonEmpty(source.Checksum.Value, pinned), manifest.checksum); err != nil {
			return err
		}
		if len(source.Assets) == 0 {
			return nil
		}
	}
	assets, err := source.ResolvedAssets()
	if err != nil {
		return err
	}
	for i, asset := range assets {
		path := filepath.Join(installed, asset.Filename)
		if err := ValidateArtifact(path, asset); err != nil {
			return fmt.Errorf("fetch: installed artifact %q failed validation: %w", asset.Filename, err)
		}
		sum, _, err := HashFile(path)
		if err != nil {
			return err
		}
		expected := asset.SHA256
		if i == 0 && expected == "" {
			expected = firstNonEmpty(source.Checksum.Value, pinned)
		}
		if err := verifyChecksum(expected, sum); err != nil {
			return fmt.Errorf("fetch: installed artifact %q failed checksum validation: %w", asset.Filename, err)
		}
	}
	return nil
}

// ValidateInstalledTree validates an existing managed tree and returns its
// receipt hash in one content pass. Receipt assets must be regular files in
// the tree, so a symlink cannot make a receipt omit the bytes it validates.
func (a Acquirer) ValidateInstalledTree(ctx context.Context, source Source, installed string) (string, int64, error) {
	manifest, err := readTreeManifestContext(ctx, installed)
	if err != nil {
		return "", 0, err
	}
	if err := verifyChecksum(source.TreeSHA256, manifest.checksum); err != nil {
		return "", 0, fmt.Errorf("fetch: installed tree: %w", err)
	}
	if source.LocalPath != "" {
		if err := a.ValidateInstalled(source, installed, ""); err != nil {
			return "", 0, err
		}
		return manifest.checksum, manifest.size, nil
	}
	if source.HasRepo() {
		if err := verifyRepoManifest(ctx, installed, source.Repo, manifest); err != nil {
			return "", 0, err
		}
		if err := verifyChecksum(source.Checksum.Value, manifest.checksum); err != nil {
			return "", 0, err
		}
		if len(source.Assets) == 0 {
			return manifest.checksum, manifest.size, nil
		}
	}
	assets, err := source.ResolvedAssets()
	if err != nil {
		return "", 0, err
	}
	for i, asset := range assets {
		if !filepath.IsLocal(asset.Filename) || strings.Contains(asset.Filename, "\\") || asset.Filename == "." {
			return "", 0, fmt.Errorf("fetch: invalid artifact filename %q", asset.Filename)
		}
		digest, ok := manifest.files[filepath.ToSlash(filepath.Clean(asset.Filename))]
		if !ok {
			return "", 0, fmt.Errorf("fetch: installed artifact %q is not a regular file in the managed tree", asset.Filename)
		}
		if err := ValidateArtifact(filepath.Join(installed, asset.Filename), asset); err != nil {
			return "", 0, fmt.Errorf("fetch: installed artifact %q failed validation: %w", asset.Filename, err)
		}
		expected := asset.SHA256
		if i == 0 && expected == "" {
			expected = source.Checksum.Value
		}
		if err := verifyChecksum(expected, digest); err != nil {
			return "", 0, fmt.Errorf("fetch: installed artifact %q failed checksum validation: %w", asset.Filename, err)
		}
	}
	return manifest.checksum, manifest.size, nil
}

func acquireLocal(source Source, fallbackPin string) (Acquisition, error) {
	path := source.LocalPath
	info, err := os.Stat(path)
	if err != nil {
		return Acquisition{}, fmt.Errorf("%w: %s: %w", ErrLocalPathMissing, path, err)
	}
	out := Acquisition{Path: path}
	if info.IsDir() {
		manifest, err := readTreeManifest(path)
		if err != nil {
			return Acquisition{}, err
		}
		for _, asset := range source.Assets {
			if !filepath.IsLocal(asset.Filename) {
				return Acquisition{}, fmt.Errorf("fetch: invalid local component filename %q", asset.Filename)
			}
			name := filepath.ToSlash(filepath.Clean(asset.Filename))
			digest, present := manifest.files[name]
			if !present {
				return Acquisition{}, fmt.Errorf("fetch: local component %q is not a regular file in the weight directory", asset.Filename)
			}
			if err := ValidateArtifact(filepath.Join(path, asset.Filename), asset); err != nil {
				return Acquisition{}, fmt.Errorf("fetch: local component %q: %w", asset.Filename, err)
			}
			if err := verifyChecksum(asset.SHA256, digest); err != nil {
				return Acquisition{}, fmt.Errorf("fetch: local component %q: %w", asset.Filename, err)
			}
		}
		out.Checksum, out.SizeBytes = manifest.checksum, manifest.size
	} else {
		out.Checksum, out.SizeBytes, err = HashFile(path)
		if err != nil {
			return Acquisition{}, err
		}
	}
	if err := verifyChecksum(firstNonEmpty(source.Checksum.Value, fallbackPin), out.Checksum); err != nil {
		return Acquisition{}, err
	}
	return out, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func (a Acquirer) repo(ctx context.Context, source Source, dir, pinned string, emit func(int, string)) (string, int64, error) {
	if a.RepoFetch == nil {
		return "", 0, ErrNoDownloadSource
	}
	if strings.TrimSpace(source.Repo.Revision) == "" {
		return "", 0, ErrRepoRevisionUnpinned
	}
	emit(5, "fetching "+source.Repo.RepoID+"@"+ShortRev(source.Repo.Revision))
	progress := func(done, total int64) {
		if total > 0 {
			emit(5+int(80*done/total), "fetching "+source.Repo.RepoID)
		}
	}
	var fetchErr error
	if a.DiskProgressObserver != nil {
		observed, ok := a.RepoFetch.(ObservedRepoFetcher)
		if !ok {
			return "", 0, fmt.Errorf("fetch: configured repository fetcher cannot enforce bounded disk progress")
		}
		fetchErr = observed.SnapshotObserved(ctx, source.Repo, dir, func(done, total int64) error {
			progress(done, total)
			return a.DiskProgressObserver(ctx, dir, done, total)
		})
	} else {
		fetchErr = a.RepoFetch.Snapshot(ctx, source.Repo, dir, progress)
	}
	if fetchErr != nil {
		return "", 0, fetchErr
	}
	emit(88, "verifying snapshot")
	manifest, err := readRepoManifest(dir, source.Repo)
	if err != nil {
		return "", 0, err
	}
	expected := firstNonEmpty(source.Checksum.Value, pinned)
	return manifest.checksum, manifest.size, verifyChecksum(expected, manifest.checksum)
}

func readRepoManifest(root string, repo RepoSpec) (treeManifest, error) {
	manifest, err := readTreeManifest(root)
	if err != nil {
		return treeManifest{}, err
	}
	if err := verifyRepoManifest(context.Background(), root, repo, manifest); err != nil {
		return treeManifest{}, err
	}
	return manifest, nil
}

func verifyRepoManifest(ctx context.Context, root string, repo RepoSpec, manifest treeManifest) error {
	for name, expected := range repo.FileSHA256 {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !filepath.IsLocal(name) || strings.Contains(name, "\\") || filepath.ToSlash(filepath.Clean(name)) != name || name == "." {
			return fmt.Errorf("fetch: invalid pinned repository path %q", name)
		}
		if !ValidSHA256(expected) {
			return fmt.Errorf("fetch: invalid SHA-256 pin for repository file %q", name)
		}
		actual, exists := manifest.files[name]
		if !exists {
			// Explicit pins still apply to files excluded from the tree manifest.
			var err error
			actual, _, err = hashFileContext(ctx, filepath.Join(root, filepath.FromSlash(name)))
			if err != nil {
				return fmt.Errorf("fetch: verify pinned repository file %q: %w", name, err)
			}
		}
		if err := verifyChecksum(expected, actual); err != nil {
			return fmt.Errorf("fetch: repository file %q failed checksum validation: %w", name, err)
		}
	}
	return nil
}

func (a Acquirer) assets(ctx context.Context, source Source, dir, pinned string, emit func(int, string)) (primary string, total int64, err error) {
	assets, err := source.ResolvedAssets()
	if err != nil {
		return "", 0, err
	}
	if a.Download == nil {
		return "", 0, ErrNoDownloadSource
	}
	for i, asset := range assets {
		if !filepath.IsLocal(asset.Filename) || strings.Contains(asset.Filename, "\\") || asset.Filename == "." {
			return "", 0, fmt.Errorf("fetch: invalid artifact filename %q", asset.Filename)
		}
		dest := filepath.Join(dir, asset.Filename)
		if err := corestorage.EnsureDirectory(filepath.Dir(dest), 0o755); err != nil {
			return "", 0, err
		}
		base, span := 5+80*i/len(assets), 80/len(assets)
		emit(base, "downloading "+asset.Filename)
		progress := func(done, total int64) {
			if total > 0 {
				emit(base+int(int64(span)*done/total), "downloading "+asset.Filename)
			}
		}
		observe := func(done, total int64) error {
			progress(done, total)
			if a.DiskProgressObserver != nil {
				return a.DiskProgressObserver(ctx, dest, done, total)
			}
			return nil
		}
		var sum string
		var size int64
		var downloadErr error
		expected := asset.SHA256
		if i == 0 && expected == "" {
			expected = firstNonEmpty(source.Checksum.Value, pinned)
		}
		if downloader, ok := a.Download.(resumableDigestDownloader); ok && ValidSHA256(expected) {
			sum, size, downloadErr = retryPinnedDownload(ctx, downloader, asset.URL, dest, expected, observe)
		} else if downloader, ok := a.Download.(digestDownloader); ok {
			sum, size, downloadErr = downloader.downloadWithDigest(ctx, asset.URL, dest, observe)
		} else if a.DiskProgressObserver != nil {
			observed, ok := a.Download.(ObservedDownloader)
			if !ok {
				return "", 0, fmt.Errorf("fetch: configured downloader cannot enforce bounded disk progress")
			}
			downloadErr = observed.DownloadObserved(ctx, asset.URL, dest, observe)
		} else {
			downloadErr = a.Download.Download(ctx, asset.URL, dest, progress)
		}
		if downloadErr != nil {
			return "", 0, downloadErr
		}
		emit(base+span, "validating "+asset.Filename)
		if err := ValidateArtifact(dest, asset); err != nil {
			return "", 0, err
		}
		if sum == "" {
			sum, size, err = HashFile(dest)
			if err != nil {
				return "", 0, err
			}
		}
		if i == 0 && expected == "" {
			primary = sum
		} else if i == 0 {
			primary = sum
		}
		if err := verifyChecksum(expected, sum); err != nil {
			return "", 0, err
		}
		total += size
	}
	return primary, total, nil
}

func (s Source) ResolvedAssets() ([]Asset, error) {
	assets := append([]Asset(nil), s.Assets...)
	if len(assets) == 0 && s.DownloadURL != "" {
		assets = []Asset{{URL: s.DownloadURL, SHA256: s.Checksum.Value}}
	}
	if len(assets) == 0 {
		return nil, ErrNoDownloadSource
	}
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
	}
	return assets, nil
}

func RequiredBytes(sizeMB int) int64 { return max(256<<20, int64(float64(int64(sizeMB)<<20)*1.15)) }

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
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("%w: destination %s is outside the managed root %s; use `image-tools models install`, which stages under the root, instead of pointing a download elsewhere", ErrOutsideManagedRoot, destination, root)
	}
	return nil
}
