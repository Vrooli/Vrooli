// Package library resolves media location URIs and manages managed copies.
//
// Locations are data, not hardcoded paths. A media record can point at:
//   - storage://<scenario>/<class>/<subpath> (declared scenario storage)
//   - file://<absolute-path> (registered external / research location)
//   - asset://<asset-id> (Asset Studio managed bytes reference)
//   - remote://<governed-reference>
package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/api-core/storage"
)

const SelfScenario = "video-studio"

var ErrNonLocal = errors.New("location is not a local filesystem path")

type ParsedURI struct {
	Scheme   string
	Scenario string
	Class    string
	Subpath  string
	Path     string
}

type Resolver struct {
	scenario       string
	rootOverride   string
	appID          string
	storage        *storage.Resolver
	assetStudioURL string
}

func NewResolver(scenario string) (*Resolver, error) {
	if scenario == "" {
		scenario = SelfScenario
	}
	r, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		return nil, err
	}
	return &Resolver{
		scenario: scenario, appID: "vrooli", storage: r,
		assetStudioURL: strings.TrimRight(strings.TrimSpace(os.Getenv("ASSET_STUDIO_API_URL")), "/"),
	}, nil
}

// WithRootOverride is used by tests and controlled imports to pin the class
// roots under one isolated tree.
func (r *Resolver) WithRootOverride(root string) *Resolver {
	cp := *r
	cp.rootOverride = root
	return &cp
}

// SetAssetStudioURL configures the owning Asset Studio origin used to resolve
// asset:// references. Empty means asset references stay metadata-only.
func (r *Resolver) SetAssetStudioURL(origin string) {
	r.assetStudioURL = strings.TrimRight(strings.TrimSpace(origin), "/")
}

func (r *Resolver) AssetStudioURL() string { return r.assetStudioURL }

func (r *Resolver) AssetContentURL(assetID string) string {
	if r.assetStudioURL == "" || strings.TrimSpace(assetID) == "" {
		return ""
	}
	return r.assetStudioURL + "/api/v1/assets/" + url.PathEscape(assetID) + "/content"
}

// FetchAsset streams an Asset Studio-managed blob through its range-capable
// content edge. Callers must close the returned reader.
func (r *Resolver) FetchAsset(ctx context.Context, assetID string) (io.ReadCloser, string, error) {
	endpoint := r.AssetContentURL(assetID)
	if endpoint == "" {
		return nil, "", ErrNonLocal
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("fetch asset %q: %w", assetID, err)
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		return nil, "", fmt.Errorf("asset studio returned %d for %q", resp.StatusCode, assetID)
	}
	return resp.Body, resp.Header.Get("Content-Type"), nil
}

func (r *Resolver) Scenario() string { return r.scenario }

func (r *Resolver) namespaceFor(scenario string) (string, error) {
	if scenario == r.scenario {
		return storage.ScenarioNamespace(scenario)
	}
	return scenario, nil
}

func (r *Resolver) ClassDir(class storage.Class) (string, error) {
	ns, err := r.namespaceFor(r.scenario)
	if err != nil {
		return "", err
	}
	paths, err := r.storage.Resolve(storage.Options{ScenarioID: ns, RootOverride: r.rootOverride})
	if err != nil {
		return "", err
	}
	dir, err := paths.ForClass(class)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

func (r *Resolver) DataDir() (string, error) {
	return r.ClassDir(storage.ClassData)
}

func (r *Resolver) ClassPath(scenario string, class storage.Class, subpath string) (string, error) {
	if scenario == "" {
		return "", fmt.Errorf("storage URI is missing a scenario")
	}
	ns, err := r.namespaceFor(scenario)
	if err != nil {
		return "", err
	}
	return r.storage.Path(storage.Options{ScenarioID: ns, RootOverride: r.rootOverride}, class, subpath)
}

func ParseURI(uri string) (ParsedURI, error) {
	raw := strings.TrimSpace(uri)
	if raw == "" {
		return ParsedURI{}, errors.New("empty location URI")
	}
	switch {
	case strings.HasPrefix(raw, "file://"):
		rest := strings.TrimPrefix(raw, "file://")
		if strings.HasPrefix(rest, "~") {
			home, err := os.UserHomeDir()
			if err == nil {
				rest = filepath.Join(home, strings.TrimPrefix(rest, "~"))
			}
		} else if strings.HasPrefix(rest, "/") {
			// file:///abs/path -> /abs/path; file://host/path is rejected
			if !strings.HasPrefix(raw, "file:///") {
				u, err := url.Parse(raw)
				if err != nil {
					return ParsedURI{}, err
				}
				if u.Host != "" && u.Host != "localhost" {
					return ParsedURI{}, fmt.Errorf("remote file host not supported: %s", u.Host)
				}
				rest = u.Path
			} else {
				rest = raw[len("file://"):]
			}
		}
		if rest == "" || !strings.HasPrefix(rest, "/") {
			return ParsedURI{}, fmt.Errorf("file URI must be absolute: %s", uri)
		}
		return ParsedURI{Scheme: "file", Path: filepath.Clean(rest)}, nil
	case strings.HasPrefix(raw, "storage://"):
		rest := strings.TrimPrefix(raw, "storage://")
		parts := strings.SplitN(rest, "/", 3)
		if len(parts) < 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
			return ParsedURI{}, fmt.Errorf("storage URI must be storage://<scenario>/<class>/<subpath>: %s", uri)
		}
		return ParsedURI{Scheme: "storage", Scenario: parts[0], Class: parts[1], Subpath: parts[2]}, nil
	case strings.HasPrefix(raw, "asset://"):
		return ParsedURI{Scheme: "asset", Path: strings.TrimPrefix(raw, "asset://")}, nil
	case strings.HasPrefix(raw, "remote://"):
		return ParsedURI{Scheme: "remote", Path: strings.TrimPrefix(raw, "remote://")}, nil
	default:
		return ParsedURI{}, fmt.Errorf("unsupported location URI scheme: %s", uri)
	}
}

func (r *Resolver) ResolveURI(uri string) (string, error) {
	p, err := ParseURI(uri)
	if err != nil {
		return "", err
	}
	switch p.Scheme {
	case "file":
		return p.Path, nil
	case "storage":
		return r.ClassPath(p.Scenario, storage.Class(p.Class), p.Subpath)
	default:
		return "", fmt.Errorf("%w: %s", ErrNonLocal, uri)
	}
}

type StoredFile struct {
	Path       string
	RelSubpath string
	URI        string
	Sha256     string
	SizeBytes  int64
}

func StringBool(v bool) *bool { return &v }

// Store copyBytes into the scenario's managed data/media tree. Deduplication is
// content-addressed: the same bytes always resolve to the same managed URI.
func (r *Resolver) StoreCopy(sourcePath, subdir string) (StoredFile, error) {
	dataDir, err := r.DataDir()
	if err != nil {
		return StoredFile{}, err
	}
	sha, size, err := HashFile(sourcePath)
	if err != nil {
		return StoredFile{}, err
	}
	ext := strings.ToLower(filepath.Ext(sourcePath))
	if ext == "" {
		ext = ".bin"
	}
	subdir = strings.Trim(subdir, "/")
	rel := filepath.Join(subdir, sha[:2], sha+ext)
	target := filepath.Join(dataDir, rel)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return StoredFile{}, err
	}
	if st, err := os.Stat(target); err == nil && st.Size() == size {
		// Already present with matching size; verify hash before trusting it.
		if existing, _, herr := HashFile(target); herr == nil && existing == sha {
			return StoredFile{
				Path: target, RelSubpath: rel,
				URI:    "storage://" + SelfScenario + "/data/" + filepath.ToSlash(rel),
				Sha256: sha, SizeBytes: size,
			}, nil
		}
	}
	src, err := os.Open(sourcePath)
	if err != nil {
		return StoredFile{}, err
	}
	defer src.Close()
	tmp, err := os.CreateTemp(filepath.Dir(target), ".import-*")
	if err != nil {
		return StoredFile{}, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	copied := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, copied), src); err != nil {
		tmp.Close()
		return StoredFile{}, err
	}
	if hex.EncodeToString(copied.Sum(nil)) != sha {
		tmp.Close()
		return StoredFile{}, errors.New("source changed while copying media")
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return StoredFile{}, err
	}
	if err := tmp.Close(); err != nil {
		return StoredFile{}, err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return StoredFile{}, err
	}
	return StoredFile{
		Path: target, RelSubpath: rel,
		URI:    "storage://" + SelfScenario + "/data/" + filepath.ToSlash(rel),
		Sha256: sha, SizeBytes: size,
	}, nil
}

func HashReader(reader io.Reader) (string, int64, error) {
	h := sha256.New()
	n, err := io.Copy(h, reader)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func HashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	return HashReader(f)
}

func MimeForExt(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mov":
		return "video/quicktime"
	case ".mkv":
		return "video/x-matroska"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".json":
		return "application/json"
	case ".txt", ".md":
		return "text/plain; charset=utf-8"
	default:
		return "application/octet-stream"
	}
}
