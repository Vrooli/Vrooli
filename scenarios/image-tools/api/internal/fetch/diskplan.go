package fetch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/envkit-go"

	"github.com/vrooli/vrooli/packages/capacity"
	"image-tools/internal/diskpolicy"
	"image-tools/internal/modelenv"
)

const (
	InstallOwnerCeilingBytes = int64(25_000_000_000)
	// HuggingFaceCacheAllowanceBytes bounds the Hub cache charge. Repo
	// snapshots use snapshot_download(local_dir=staging), which writes files
	// and incomplete downloads under the staging directory (charged to the
	// model root); the Hub cache only receives metadata and any small configs a
	// runtime smoke resolves.
	HuggingFaceCacheAllowanceBytes = int64(512 << 20)
	sizeProbeTimeout               = 5 * time.Second
	sizeProbeBodyLimit             = 1 << 20
)

const (
	stagingRole   = "model-adapter-staging-and-final"
	temporaryRole = "installer-and-model-tool-temporary"
	hubRole       = "huggingface-hub-cache"
	homeRole      = "huggingface-home-cache"
)

// PlanInstallDiskJob admits one staged copy, scratch space, and the managed
// cache. A reviewed declaration may exceed the owner ceiling for probes.
// Every plan remains subject to the shared host disk floor.
func PlanInstallDiskJob(ctx context.Context, ownerID, jobID, root string, sizeMB int, source Source, buildExpansion int) (capacity.DiskJobRequest, error) {
	if strings.TrimSpace(ownerID) == "" || strings.TrimSpace(jobID) == "" || strings.TrimSpace(root) == "" {
		return capacity.DiskJobRequest{}, errors.New("image-tools disk plan requires owner, job, and model root")
	}
	size, probed, err := source.estimate(ctx, sizeMB)
	if err != nil {
		return capacity.DiskJobRequest{}, err
	}
	paths, err := installPaths(root, size)
	if err != nil {
		return capacity.DiskJobRequest{}, err
	}
	total, err := installCharge(paths, size, buildExpansion)
	if err != nil {
		return capacity.DiskJobRequest{}, err
	}
	if probed && total > InstallOwnerCeilingBytes {
		return capacity.DiskJobRequest{}, fmt.Errorf("complete model/adapter install peak %d bytes exceeds the 25 GB owner planning ceiling", total)
	}
	return diskpolicy.Request(ownerID, jobID, paths), nil
}

// DeclaredInstallBytes previews the same staging, temp and cache charges as
// admission, without probing a source, reserving disk or revealing paths.
// Different volumes or aliased paths can change the final per-disk charge.
func (s Source) DeclaredInstallBytes(sizeMB, buildExpansion int) (size, peak int64) {
	size, err := s.declaredBytes(sizeMB)
	if err != nil || size <= 0 || size > math.MaxInt64/2 {
		return 0, 0
	}
	paths := []capacity.DiskJobPath{{Role: stagingRole}, {Role: temporaryRole}, {Role: hubRole}, {Role: homeRole}}
	peak, err = installCharge(paths, size, buildExpansion)
	if err != nil {
		return 0, 0
	}
	return size, peak
}

func installCharge(paths []capacity.DiskJobPath, size int64, buildExpansion int) (int64, error) {
	return chargePaths(paths, size, size+max(size/10, 64<<20), int64(max(1, buildExpansion)))
}

func (s Source) estimate(ctx context.Context, sizeMB int) (int64, bool, error) {
	size, err := s.declaredBytes(sizeMB)
	if err != nil || size > 0 {
		return size, false, err
	}
	size, err = ProbeSourceSize(ctx, s)
	if err != nil {
		return 0, true, fmt.Errorf("bounded size probe failed before acquisition: %w", err)
	}
	return size, true, nil
}

// The snapshot is exact. A catalog estimate may cover only the primary
// checkpoint, so every auxiliary file contributes to the lower bound.
func (s Source) declaredBytes(sizeMB int) (int64, error) {
	if s.LocalPath != "" {
		return 0, errors.New("local-path artifacts do not write an install copy and do not need a disk acquisition lease")
	}
	if err := s.Repo.ValidateSnapshotSize(); err != nil {
		return 0, err
	}
	minimum := s.Repo.SnapshotBytes
	for _, asset := range s.Assets {
		if asset.MinBytes > math.MaxInt64-minimum {
			return 0, errors.New("artifact bundle size overflows bytes")
		}
		minimum += max(0, asset.MinBytes)
	}
	if s.Repo.SnapshotBytes > 0 || sizeMB <= 0 {
		return minimum, nil
	}
	if int64(sizeMB) > math.MaxInt64>>20 {
		return 0, errors.New("catalog size overflows bytes")
	}
	return max(minimum, int64(sizeMB)<<20), nil
}

func installPaths(root string, size int64) ([]capacity.DiskJobPath, error) {
	if size <= 0 || size > math.MaxInt64/2 {
		return nil, errors.New("invalid install size or peak overflow")
	}
	pins := modelenv.MustLoad().Pins(modelenv.Root())
	byPath := map[string]capacity.DiskJobPath{}
	for _, item := range []struct{ path, role string }{
		{root, stagingRole},
		{os.TempDir(), temporaryRole},
		{pins["HF_HOME"], homeRole},
		{pins["HF_HUB_CACHE"], hubRole},
	} {
		canonical, err := canonicalDiskJobPath(item.path)
		if err != nil {
			return nil, fmt.Errorf("resolve %s for disk admission: %w", item.role, err)
		}
		entry := byPath[canonical]
		entry.Path = canonical
		entry.Role = strings.TrimPrefix(entry.Role+","+item.role, ",")
		byPath[canonical] = entry
	}
	paths := make([]capacity.DiskJobPath, 0, len(byPath))
	for _, key := range slices.Sorted(maps.Keys(byPath)) {
		paths = append(paths, byPath[key])
	}
	return paths, nil
}

// Initial admission and later extensions share the same charges. Roles can
// alias on disk. A cache charged to the Hub already includes its home marker.
func chargePaths(paths []capacity.DiskJobPath, size, staging, expansion int64) (int64, error) {
	if staging > math.MaxInt64/expansion {
		return 0, errors.New("model build peak overflows bytes")
	}
	var total int64
	for i, p := range paths {
		var peak, extra int64
		if diskJobPathHasRole(p.Role, stagingRole) {
			peak = staging * expansion
		}
		if diskJobPathHasRole(p.Role, temporaryRole) {
			extra = max(128<<20, min(size/16, 2<<30))
		}
		switch {
		case diskJobPathHasRole(p.Role, hubRole), diskJobPathHasRole(p.Role, "huggingface-transformers-cache"):
			extra += min(size, HuggingFaceCacheAllowanceBytes)
		case diskJobPathHasRole(p.Role, homeRole):
			extra++
		}
		if peak > math.MaxInt64-extra {
			return 0, fmt.Errorf("disk admission peak overflows for canonical path %s", p.Path)
		}
		paths[i].PeakBytes = max(p.PeakBytes, peak+extra)
		if total > math.MaxInt64-paths[i].PeakBytes {
			return 0, errors.New("install peak overflows bytes")
		}
		total += paths[i].PeakBytes
	}
	return total, nil
}

func canonicalDiskJobPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	candidate := filepath.Clean(abs)
	var suffix []string
	for {
		info, statErr := os.Stat(candidate)
		if statErr == nil {
			if !info.IsDir() {
				return "", fmt.Errorf("disk admission path %s is not a directory", path)
			}
			resolved, resolveErr := filepath.EvalSymlinks(candidate)
			if resolveErr != nil {
				return "", resolveErr
			}
			return filepath.Clean(filepath.Join(append([]string{resolved}, suffix...)...)), nil
		}
		if !os.IsNotExist(statErr) {
			return "", statErr
		}
		parent := filepath.Dir(candidate)
		if parent == candidate {
			return "", fmt.Errorf("disk admission path %s has no existing parent", path)
		}
		suffix = append([]string{filepath.Base(candidate)}, suffix...)
		candidate = parent
	}
}

// PinHuggingFaceCache returns a copy of the production repository fetcher with
// all Hugging Face cache paths redirected to the admitted filesystem.
func PinHuggingFaceCache(repo RepoFetcher, cachePath string) RepoFetcher {
	fetcher, ok := repo.(*HFSnapshotFetcher)
	if !ok || strings.TrimSpace(cachePath) == "" {
		return repo
	}
	clone := *fetcher
	values := make(map[string]string)
	baseEnv := envkit.WithOverlay(envkit.Env(os.Environ()), envkit.SameScenario, nil)
	for _, item := range append(baseEnv, fetcher.Env...) {
		key, value, found := strings.Cut(item, "=")
		if found {
			values[key] = value
		}
	}
	values["HF_HOME"] = filepath.Dir(cachePath)
	values["HF_HUB_CACHE"] = cachePath
	values["HUGGINGFACE_HUB_CACHE"] = cachePath
	keys := slices.Sorted(maps.Keys(values))
	clone.Env = make([]string, 0, len(keys))
	for _, key := range keys {
		clone.Env = append(clone.Env, key+"="+values[key])
	}
	return &clone
}

// GrowthCeilingBytes bounds lease extensions for a planned request: twice the
// plan, and never less than the fixed probe ceiling. Shared admission still
// refuses any extension the host cannot hold.
func GrowthCeilingBytes(request capacity.DiskJobRequest) int64 {
	var total int64
	for _, p := range request.Paths {
		if total > math.MaxInt64/2-p.PeakBytes {
			return math.MaxInt64 / 2
		}
		total += p.PeakBytes
	}
	return max(InstallOwnerCeilingBytes, 2*total)
}

// HuggingFaceCachePath selects the cache declared by the admitted request.
func HuggingFaceCachePath(request capacity.DiskJobRequest) string {
	for _, path := range request.Paths {
		if diskJobPathHasRole(path.Role, hubRole) {
			return path.Path
		}
	}
	return ""
}

// ProbeSourceSize performs a bounded metadata-only probe. It reads no artifact
// bodies beyond one byte when a server ignores Range, and caps repository
// manifests to one MiB and five seconds.
func ProbeSourceSize(ctx context.Context, source Source) (int64, error) {
	probeCtx, cancel := context.WithTimeout(ctx, sizeProbeTimeout)
	defer cancel()
	client := &http.Client{Timeout: sizeProbeTimeout}
	var total int64
	if source.HasRepo() {
		repoBytes, err := probeRepoSize(probeCtx, client, source.Repo)
		if err != nil {
			return 0, err
		}
		total = repoBytes
	}
	assets, err := source.installAssets("")
	if err != nil {
		return 0, err
	}

	for _, asset := range assets {
		size, err := probeURLSize(probeCtx, client, asset.URL)
		if err != nil {
			return 0, fmt.Errorf("probe %s: %w", asset.Filename, err)
		}
		if total > math.MaxInt64-size {
			return 0, errors.New("artifact size sum overflows bytes")
		}
		total += size
	}
	return total, nil
}

func probeURLSize(ctx context.Context, client *http.Client, rawURL string) (int64, error) {
	head, err := http.NewRequestWithContext(ctx, http.MethodHead, rawURL, nil)
	if err != nil || head.URL.Scheme != "http" && head.URL.Scheme != "https" {
		return 0, errors.New("artifact URL must use HTTP(S)")
	}
	response, err := client.Do(head)
	if err != nil {
		return 0, err
	}
	response.Body.Close()
	if response.StatusCode == http.StatusOK && response.ContentLength > 0 {
		return response.ContentLength, nil
	}
	return probeRange(ctx, client, rawURL)
}

// A one-byte 206 has Content-Length 1 regardless of the artifact size.
// Only a well-formed range declares the complete length.
func probeRange(ctx context.Context, client *http.Client, rawURL string) (int64, error) {
	response, err := requestBytes(ctx, client, rawURL, "bytes=0-0")
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusOK && response.ContentLength == 1 {
		return 1, nil
	}
	if response.StatusCode == http.StatusPartialContent {
		end, total, err := contentRange(response, 0)
		if err == nil && end == 0 {
			return total, nil
		}
	}
	return 0, fmt.Errorf("server did not provide a bounded content length (status %d)", response.StatusCode)
}

func probeRepoSize(ctx context.Context, client *http.Client, repo RepoSpec) (int64, error) {
	if strings.TrimSpace(repo.RepoID) == "" || strings.TrimSpace(repo.Revision) == "" {
		return 0, ErrRepoRevisionUnpinned
	}
	u := "https://huggingface.co/api/models/" + url.PathEscape(repo.RepoID) + "/tree/" + url.PathEscape(repo.Revision) + "?recursive=true&expand=true"
	response, err := requestBytes(ctx, client, u, "")
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("metadata endpoint returned HTTP %d", response.StatusCode)
	}
	// A single bounded metadata request must describe the entire tree.
	for _, link := range response.Header.Values("Link") {
		if strings.Contains(strings.ToLower(link), "next") {
			return 0, errors.New("repository metadata is paginated; declare the pinned snapshot size")
		}
	}
	body, err := readBounded(response, sizeProbeBodyLimit, fmt.Errorf("repository size metadata exceeds %d-byte probe limit", sizeProbeBodyLimit))
	if err != nil {
		return 0, err
	}
	return repoMetadataBytes(body)
}

func repoMetadataBytes(body []byte) (int64, error) {
	var files []struct {
		Type string `json:"type"`
		Size int64  `json:"size"`
	}
	if err := json.Unmarshal(body, &files); err != nil {
		return 0, err
	}
	var total int64
	for _, file := range files {
		if file.Type == "directory" || file.Size <= 0 {
			continue
		}
		if total > math.MaxInt64-file.Size {
			return 0, errors.New("repository size sum overflows bytes")
		}
		total += file.Size
	}
	if total <= 0 {
		return 0, errors.New("repository metadata contains no file sizes")
	}
	return total, nil
}
