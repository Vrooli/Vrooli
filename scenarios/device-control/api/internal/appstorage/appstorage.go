// Package appstorage resolves declared persistent-storage locations for known
// desktop applications. The catalog is data, not a per-application branch: an
// application that is not declared yields no location (unknown), and a declared
// location is reported only when the directory exists on this host. Paths are
// reported, never read.
package appstorage

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Application is one declared application identity and its per-platform
// persistent-storage roots. Names are display-name aliases and Executables are
// process executable basenames; both are matched case-insensitively.
type Application struct {
	ID          string              `json:"id"`
	Names       []string            `json:"names,omitempty"`
	Executables []string            `json:"executables,omitempty"`
	Directories map[string][]string `json:"directories"`
}

// Catalog is the declared known-application storage catalog.
type Catalog struct {
	Version      int           `json:"version"`
	Applications []Application `json:"applications"`
}

const catalogVersion = 1

//go:embed catalog.json
var catalogJSON []byte

var embedded = mustCatalog()

func mustCatalog() Catalog {
	catalog, err := Parse(catalogJSON)
	if err != nil {
		panic("appstorage: embedded catalog is invalid: " + err.Error())
	}
	return catalog
}

// Parse decodes and validates one catalog document.
func Parse(data []byte) (Catalog, error) {
	var catalog Catalog
	if err := json.Unmarshal(data, &catalog); err != nil {
		return Catalog{}, err
	}
	if problems := Validate(catalog); len(problems) > 0 {
		return Catalog{}, fmt.Errorf("invalid storage catalog: %s", strings.Join(problems, "; "))
	}
	return catalog, nil
}

// maxCatalogBytes bounds an operator-supplied overlay file.
const maxCatalogBytes = 256 << 10

// Source names for a storage catalog snapshot.
const (
	SourceEmbedded = "embedded"
	SourceOverlay  = "overlay"
)

// Snapshot is one queryable view of the resolver's current catalog: the merged
// declarations, where they came from, the live-reload generation and when they
// were last loaded. On a failed reload Error is set and Catalog is empty so a
// caller cannot mistake a stale catalog for the operator's current declaration.
type Snapshot struct {
	Catalog     Catalog   `json:"catalog"`
	Source      string    `json:"source"`
	OverlayPath string    `json:"overlay_path,omitempty"`
	Generation  uint64    `json:"generation"`
	LoadedAt    time.Time `json:"loaded_at"`
	Error       string    `json:"error,omitempty"`
}

type overlaySignature struct {
	exists  bool
	mode    os.FileMode
	size    int64
	modTime time.Time
}

type resolverState struct {
	mu          sync.Mutex
	overlayPath string
	catalog     Catalog
	source      string
	signature   overlaySignature
	generation  uint64
	loadedAt    time.Time
	lastError   string
}

// Resolver resolves declared storage locations against one catalog. The zero
// Resolver uses the embedded catalog; construct one with LoadResolver to apply
// an operator overlay. A non-empty overlay is re-read when its file signature
// changes, so operators can update declarations without restarting the helper;
// an invalid update fails closed (no locations are resolved) until it is fixed.
type Resolver struct {
	state *resolverState
}

// LoadResolver returns a resolver over the embedded catalog, plus the optional
// operator-declarable overlay at overlayPath when it is non-empty. An overlay
// entry with the same id replaces the embedded entry; new ids are appended.
// A malformed or unreadable overlay fails closed rather than silently ignoring
// the operator's declaration.
func LoadResolver(overlayPath string) (Resolver, error) {
	path := strings.TrimSpace(overlayPath)
	if path == "" {
		return Resolver{state: &resolverState{
			catalog: cloned(embedded), source: SourceEmbedded,
			generation: 1, loadedAt: time.Now().UTC(),
		}}, nil
	}
	merged, signature, err := readOverlay(path)
	if err != nil {
		return Resolver{}, err
	}
	return Resolver{state: &resolverState{
		overlayPath: path, catalog: cloned(merged), source: SourceOverlay,
		signature: signature, generation: 1, loadedAt: time.Now().UTC(),
	}}, nil
}

// readOverlay validates the overlay file and returns the merged catalog with
// the file signature read before the content. The signature is returned even
// on error so a bad file is not re-read until it changes.
func readOverlay(path string) (Catalog, overlaySignature, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return Catalog{}, overlaySignature{}, fmt.Errorf("app storage catalog overlay: %w", err)
	}
	signature := overlaySignature{exists: true, mode: info.Mode(), size: info.Size(), modTime: info.ModTime()}
	if !info.Mode().IsRegular() || info.Size() > maxCatalogBytes {
		return Catalog{}, signature, fmt.Errorf("app storage catalog overlay must be a regular file no larger than %d bytes", maxCatalogBytes)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Catalog{}, signature, fmt.Errorf("app storage catalog overlay: %w", err)
	}
	overlay, err := Parse(data)
	if err != nil {
		return Catalog{}, signature, fmt.Errorf("app storage catalog overlay %s: %w", path, err)
	}
	merged := mergeCatalogs(embedded, overlay)
	if problems := Validate(merged); len(problems) > 0 {
		return Catalog{}, signature, fmt.Errorf("merged app storage catalog is invalid: %s", strings.Join(problems, "; "))
	}
	return merged, signature, nil
}

// refreshLocked reloads the overlay when its file signature changed. The caller
// holds state.mu. A missing overlay after startup is an error: the operator
// declared an overlay and silently falling back to embedded would ignore it.
func (s *resolverState) refreshLocked() error {
	if s.overlayPath == "" {
		return nil
	}
	info, statErr := os.Lstat(s.overlayPath)
	signature := overlaySignature{}
	if statErr == nil {
		signature = overlaySignature{exists: true, mode: info.Mode(), size: info.Size(), modTime: info.ModTime()}
	} else {
		s.signature = signature
		s.lastError = fmt.Sprintf("app storage catalog overlay: %v", statErr)
		return fmt.Errorf("%s", s.lastError)
	}
	if signature == s.signature {
		if s.lastError != "" {
			return fmt.Errorf("%s", s.lastError)
		}
		return nil
	}
	merged, readSignature, err := readOverlay(s.overlayPath)
	s.signature = readSignature
	if err != nil {
		s.lastError = err.Error()
		return err
	}
	s.catalog = cloned(merged)
	s.source = SourceOverlay
	s.generation++
	s.loadedAt = time.Now().UTC()
	s.lastError = ""
	return nil
}

// current returns the current catalog and snapshot metadata, refreshing a
// changed overlay first. A failed refresh keeps the error sticky until the
// overlay signature changes again.
func (r Resolver) current() (Catalog, Snapshot, error) {
	if r.state == nil {
		return embedded, Snapshot{
			Catalog: cloned(embedded), Source: SourceEmbedded,
			Generation: 1, LoadedAt: time.Now().UTC(),
		}, nil
	}
	s := r.state
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.refreshLocked()
	snapshot := Snapshot{
		Catalog: cloned(s.catalog), Source: s.source, OverlayPath: s.overlayPath,
		Generation: s.generation, LoadedAt: s.loadedAt,
	}
	if err != nil {
		snapshot.Catalog = Catalog{}
		snapshot.Error = err.Error()
		return Catalog{}, snapshot, err
	}
	return s.catalog, snapshot, nil
}

// Snapshot returns a copy of the current catalog and its live-reload metadata.
// A changed overlay is reloaded; an invalid overlay returns an error and an
// empty catalog in the snapshot until the file is corrected.
func (r Resolver) Snapshot() (Snapshot, error) {
	_, snapshot, err := r.current()
	return snapshot, err
}

// Catalog returns a copy of the resolver's catalog entries. On a failed
// overlay reload it returns nil (fail closed).
func (r Resolver) Catalog() []Application {
	catalog, _, err := r.current()
	if err != nil {
		return nil
	}
	return clonedApplications(catalog.Applications)
}

// Locations resolves the declared storage directories for one application and
// platform using the resolver's catalog. A changed overlay is reloaded; while
// the overlay is invalid no locations are resolved.
func (r Resolver) Locations(platform, name, executable string) []string {
	catalog, _, err := r.current()
	if err != nil {
		return nil
	}
	return resolve(catalog, platform, name, executable)
}

// LocationsForProcess resolves the locations for a running process, using the
// process executable as an additional match hint on Linux.
func (r Resolver) LocationsForProcess(platform, name string, pid uint32) []string {
	executable := processExecutable(pid)
	return r.Locations(platform, name, executable)
}

func mergeCatalogs(base, overlay Catalog) Catalog {
	merged := Catalog{Version: catalogVersion}
	index := map[string]int{}
	for _, app := range base.Applications {
		index[app.ID] = len(merged.Applications)
		merged.Applications = append(merged.Applications, app)
	}
	for _, app := range overlay.Applications {
		if existing, ok := index[app.ID]; ok {
			merged.Applications[existing] = app
			continue
		}
		index[app.ID] = len(merged.Applications)
		merged.Applications = append(merged.Applications, app)
	}
	return merged
}

func cloned(catalog Catalog) Catalog {
	return Catalog{Version: catalog.Version, Applications: clonedApplications(catalog.Applications)}
}

func clonedApplications(applications []Application) []Application {
	out := make([]Application, 0, len(applications))
	for _, app := range applications {
		copied := Application{
			ID:          app.ID,
			Names:       slices.Clone(app.Names),
			Executables: slices.Clone(app.Executables),
			Directories: make(map[string][]string, len(app.Directories)),
		}
		for platform, directories := range app.Directories {
			copied.Directories[platform] = slices.Clone(directories)
		}
		out = append(out, copied)
	}
	return out
}

// AllLocations returns every existing declared storage directory for one
// platform in catalog order. It shares the resolver's live-reload/fail-closed
// behavior and is bounded to 64 unique clean absolute directories. Callers use
// it for observations that are not tied to one named application (for example
// discovering a running browser's DevToolsActivePort profile file).
func (r Resolver) AllLocations(platform string) []string {
	catalog, _, err := r.current()
	if err != nil {
		return nil
	}
	platform = canonicalPlatform(platform)
	if platform == "" {
		return nil
	}
	out := make([]string, 0, 8)
	seen := map[string]bool{}
	for _, app := range catalog.Applications {
		for _, template := range app.Directories[platform] {
			location, ok := expandExisting(template)
			if !ok || seen[location] {
				continue
			}
			seen[location] = true
			out = append(out, location)
			if len(out) >= 64 {
				return out
			}
		}
	}
	return out
}

// CatalogApplications returns a copy of the embedded entries in catalog order
// so a caller cannot mutate the embedded declaration.
func CatalogApplications() []Application {
	return clonedApplications(embedded.Applications)
}

// Validate reports every catalog declaration error. Paths are templates: they
// must be absolute after expanding `~` or an environment variable, and may not
// escape their root with `..`.
func Validate(catalog Catalog) []string {
	var problems []string
	if catalog.Version != catalogVersion {
		problems = append(problems, fmt.Sprintf("unsupported catalog version %d", catalog.Version))
	}
	seenIDs := map[string]bool{}
	for _, app := range catalog.Applications {
		id := strings.TrimSpace(app.ID)
		if id == "" {
			problems = append(problems, "application entry needs an id")
		}
		if seenIDs[id] {
			problems = append(problems, "duplicate application id "+id)
		}
		seenIDs[id] = true
		if len(app.Names) == 0 && len(app.Executables) == 0 {
			problems = append(problems, "application "+id+" needs a name or executable match")
		}
		if len(app.Directories) == 0 {
			problems = append(problems, "application "+id+" declares no storage directories")
		}
		for platform, directories := range app.Directories {
			if platform != "linux" && platform != "darwin" && platform != "windows" {
				problems = append(problems, "application "+id+" has unknown platform "+platform)
			}
			if len(directories) == 0 {
				problems = append(problems, "application "+id+" has no directories for "+platform)
			}
			for _, template := range directories {
				if problem := validateTemplate(template); problem != "" {
					problems = append(problems, "application "+id+" path "+template+": "+problem)
				}
			}
		}
	}
	return problems
}

func validateTemplate(template string) string {
	value := strings.TrimSpace(template)
	if value == "" || value != template {
		return "must be non-empty without surrounding whitespace"
	}
	if len(value) > 512 || strings.ContainsRune(value, 0) {
		return "is unbounded or contains NUL"
	}
	if strings.Contains(value, "..") {
		return "must not contain parent directory segments"
	}
	if !strings.HasPrefix(value, "~/") && !strings.HasPrefix(value, "${") && !strings.HasPrefix(value, "/") {
		return "must be absolute, home-relative or start with an environment variable"
	}
	return ""
}

// Locations resolves the declared storage directories for one application and
// platform against the embedded catalog. platform accepts the Go/helper
// spelling ("linux", "darwin", "windows"); "macos" is normalized to darwin.
// Matching is by declared display name alias or exact executable basename; an
// unknown application returns nil. Only existing directories are returned,
// expanded to clean absolute paths.
func Locations(platform, name, executable string) []string {
	return Resolver{}.Locations(platform, name, executable)
}

// LocationsForProcess resolves the locations for a running process, using the
// process executable as an additional match hint on Linux. A missing or
// unreadable /proc entry simply omits that hint.
func LocationsForProcess(platform, name string, pid uint32) []string {
	return Resolver{}.LocationsForProcess(platform, name, pid)
}

func processExecutable(pid uint32) string {
	if pid == 0 {
		return ""
	}
	target, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return ""
	}
	return target
}

func resolve(catalog Catalog, platform, name, executable string) []string {
	platform = canonicalPlatform(platform)
	if platform == "" {
		return nil
	}
	matchedName := normalize(name)
	matchedExecutable := normalize(executable)
	out := make([]string, 0, 4)
	seen := map[string]bool{}
	for _, app := range catalog.Applications {
		if !matches(app, matchedName, matchedExecutable) {
			continue
		}
		for _, template := range app.Directories[platform] {
			location, ok := expandExisting(template)
			if !ok || seen[location] {
				continue
			}
			seen[location] = true
			out = append(out, location)
			if len(out) >= 16 {
				return out
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func matches(app Application, name, executable string) bool {
	for _, alias := range app.Names {
		if name != "" && normalize(alias) == name {
			return true
		}
	}
	for _, alias := range app.Names {
		if executable != "" && normalize(alias) == executable {
			return true
		}
	}
	for _, alias := range app.Executables {
		if executable != "" && normalize(alias) == executable {
			return true
		}
	}
	return false
}

func canonicalPlatform(platform string) string {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "linux":
		return "linux"
	case "darwin", "macos", "mac":
		return "darwin"
	case "windows", "win32":
		return "windows"
	default:
		return ""
	}
}

func normalize(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	value = filepath.Base(value)
	value = strings.TrimSuffix(strings.ToLower(value), ".exe")
	return value
}

func expandExisting(template string) (string, bool) {
	value := template
	if strings.HasPrefix(value, "~/") {
		home, err := os.UserHomeDir()
		if err != nil || strings.TrimSpace(home) == "" {
			return "", false
		}
		value = filepath.Join(home, value[2:])
	}
	expanded := os.ExpandEnv(value)
	if expanded == "" || strings.Contains(expanded, "$") || !filepath.IsAbs(expanded) {
		return "", false
	}
	expanded = filepath.Clean(expanded)
	info, err := os.Stat(expanded)
	if err != nil || !info.IsDir() {
		return "", false
	}
	return expanded, true
}
