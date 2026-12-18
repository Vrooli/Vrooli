package components

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"react-component-library/internal/librarywalk"
	"react-component-library/internal/tokenparity"
)

// defaultListLimit caps List rows when callers pass 0. Business
// policy, not transport policy — lives next to the only code that
// applies it.
const defaultListLimit = 200

// maxSlugResolutionScan bounds the catalog scan used to resolve an unqualified
// component name. It sits above the live catalog size so resolution stays
// complete, and exists only so a pathological catalog cannot turn a lookup into
// an unbounded read.
const maxSlugResolutionScan = 2000

// toKebabSlug lowercases and hyphenates a catalog slug so PascalCase library
// names and the kebab-case ids an experience spec is required to use resolve to
// the same component.
func toKebabSlug(name string) string {
	var b strings.Builder
	for i, r := range strings.TrimSpace(name) {
		if i > 0 && unicode.IsUpper(r) {
			b.WriteByte('-')
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return strings.Trim(b.String(), "-")
}

// Service is the application-layer surface handlers and the indexer
// depend on. Owns validation, default substitution, and any cross-
// handler policy that doesn't belong in transport.
type Service interface {
	Upsert(ctx context.Context, in UpsertInput) (Component, error)
	Get(ctx context.Context, id string) (Component, error)
	GetByLibraryID(ctx context.Context, libraryID string) (Component, error)
	List(ctx context.Context, q SearchQuery) ([]Component, error)
	GetContent(ctx context.Context, id string) (Content, error)
	GetContentAt(ctx context.Context, id, path string) (Content, error)
	ListVersions(ctx context.Context, componentID string, limit int) ([]ComponentVersion, error)
	GetVersion(ctx context.Context, componentID, version string) (ComponentVersion, error)
	// VersionPresence is GetVersion's cheap cousin for callers that only need to
	// know whether the version exists and whether its source is on disk
	// ("materialized") or evicted. componentID is the registry id.
	VersionPresence(ctx context.Context, componentID, version string) (string, error)
	ListStories(ctx context.Context, q StoryQuery) ([]ComponentStory, error)
	GetVersionContent(ctx context.Context, componentID, version string) (Content, error)
	MaterializeVersion(ctx context.Context, componentID, version, into string) error
	ListDesignStyles(ctx context.Context) ([]DesignStyle, error)
	ValidateDesignStyle(ctx context.Context, id string) error
	ValidateStyleFit(ctx context.Context, componentID, version, scenario string) (StyleFitVerdict, error)
	UpdateContent(ctx context.Context, id string, in WriteContentInput) (Content, error)
	UpdateContentAt(ctx context.Context, id, path string, in WriteContentInput) (Content, error)
	// DeleteContentAt removes one companion file from the open draft and
	// returns what was removed.
	DeleteContentAt(ctx context.Context, id, path, expectedSHA256 string) (Content, error)
	InitializeComponent(ctx context.Context, in InitializeComponentInput) (InitializeComponentResult, error)
	IngestComponent(ctx context.Context, in IngestComponentInput) (IngestComponentResult, error)
	CreateComponentVersion(ctx context.Context, in CreateComponentVersionInput) (CreateComponentVersionResult, error)
	UpdateComponentManifest(ctx context.Context, in UpdateComponentManifestInput) (Component, error)
}

// Materializer is the narrow capability used by package/export consumers to
// restore an immutable version without coupling them to the catalog service.
type Materializer interface {
	EnsureMaterialized(ctx context.Context, componentID, version, into string) (MaterializeResult, error)
}

// PresenceReconciler applies the reachability-derived materialization tier.
// It is intentionally narrow so lifecycle domains can trigger the same
// policy without depending on the versions transport package.
type PresenceReconciler interface {
	ReconcilePresence(ctx context.Context, componentID string, apply bool) error
}

// MaterializeResult reports the outcome of one idempotent restore.
type MaterializeResult struct {
	Version        string
	Directory      string
	FilesWritten   int
	AlreadyPresent bool
	Transient      bool
}

type AuthoringService interface {
	BeginComponentVersion(ctx context.Context, in BeginComponentVersionInput) (AuthoringVersionResult, error)
	CheckComponentVersion(ctx context.Context, componentID, version string) (CheckComponentVersionResult, error)
	PublishComponentVersion(ctx context.Context, in PublishComponentVersionInput) (AuthoringVersionResult, error)
	// AlreadyPublished reports whether a publish request is the retry of one
	// that already succeeded (no active draft, and the latest release was
	// published from the draft the request names or, unnamed, just now). Callers
	// that run proofs before publishing ask first, so a retry costs none.
	AlreadyPublished(ctx context.Context, in PublishComponentVersionInput) (AuthoringVersionResult, bool, error)
}

// TypeScriptCheckResult is the compiler-stage outcome for one active draft.
// Runner faults remain distinct from ordinary compiler diagnostics.
type TypeScriptCheckResult struct {
	Passed      bool
	Message     string
	Remediation string
}

// TypeScriptChecker receives the exact source selected by the refreshed
// authored manifest and version record.
type TypeScriptChecker interface {
	Check(context.Context, string, string, string, string) TypeScriptCheckResult
}

type TypeScriptCheckerFunc func(context.Context, string, string, string, string) TypeScriptCheckResult

func (f TypeScriptCheckerFunc) Check(ctx context.Context, manifestPath, sourcePath, component, version string) TypeScriptCheckResult {
	return f(ctx, manifestPath, sourcePath, component, version)
}

// ContentChangeListener is an optional sink the service invokes after a
// successful UpdateContent write. Wired by main.go to drive the
// versions recorder (req 11). Listener errors are logged at the
// handler edge and do not roll back the save — the file on disk is
// already updated. Keep listeners idempotent and fast.
type ContentChangeListener interface {
	OnContentSaved(ctx context.Context, c Component, content Content) error
}

// ServiceJSONReader is the target-scenario-tree seam ValidateStyleFit
// uses to read .vrooli/service.json. Production walks the configured
// scenarios root with a traversal guard; tests inject a fake.
type ServiceJSONReader interface {
	Read(ctx context.Context, scenario string) ([]byte, error)
}

type service struct {
	repo       Repository
	content    ContentStore
	source     SourceStore
	services   ServiceJSONReader
	listener   ContentChangeListener
	ingest     ScenarioSourceReader
	typescript TypeScriptChecker
	debt       ReleaseDebtRetirer
}

func NewService(repo Repository) Service {
	return &service{repo: repo}
}

func NewServiceWithScenarioReader(repo Repository, services ServiceJSONReader) Service {
	return &service{repo: repo, services: services}
}

// ReleaseDebtRetirer retires the routed story-gate debt a release pays. It runs
// in the step that writes the release, under the library mutation lock, so the
// debt list never lags the library by a publish. Production wiring supplies it;
// an isolated fixture library has no list and no retirer.
type ReleaseDebtRetirer func(ctx context.Context, published Component) error

// SetReleaseDebtRetirer installs the retirement a release runs.
func SetReleaseDebtRetirer(svc Service, retirer ReleaseDebtRetirer) {
	if target, ok := svc.(*service); ok {
		target.debt = retirer
	}
}

// SetTypeScriptChecker installs the bounded package-tool runner. Production
// wiring supplies it; tests can inject a deterministic compiler outcome.
func SetTypeScriptChecker(svc Service, checker TypeScriptChecker) {
	if target, ok := svc.(*service); ok {
		target.typescript = checker
	}
}

// NewPackageTypeScriptChecker runs the package's existing TypeScript owner
// against one exact active draft without invoking the package build.
func NewPackageTypeScriptChecker(sourceRoot string) TypeScriptChecker {
	repoRoot := filepath.Clean(filepath.Join(sourceRoot, "..", "..", ".."))
	tool := filepath.Join(repoRoot, "packages", "react-component-library", "tooling", "build.mjs")
	return TypeScriptCheckerFunc(func(ctx context.Context, manifestPath, sourcePath, component, version string) TypeScriptCheckResult {
		if _, err := exec.LookPath("node"); err != nil {
			return TypeScriptCheckResult{Message: "TypeScript runner unavailable: node was not found", Remediation: "restore the scenario Node toolchain before checking this draft"}
		}
		if _, err := os.Stat(tool); err != nil {
			return TypeScriptCheckResult{Message: "TypeScript runner unavailable: package compiler tool was not found", Remediation: "restore packages/react-component-library/tooling/build.mjs before checking this draft"}
		}
		bounded, cancel := context.WithTimeout(ctx, 3*time.Minute)
		defer cancel()
		command := exec.CommandContext(bounded, "node", tool, "--draft-typecheck", "--component", component, "--version", version, "--manifest", manifestPath, "--source", sourcePath)
		command.Dir = repoRoot
		output, err := command.CombinedOutput()
		message := strings.TrimSpace(string(output))
		if len(message) > 4000 {
			message = message[len(message)-4000:]
		}
		if bounded.Err() == context.DeadlineExceeded {
			return TypeScriptCheckResult{Message: "TypeScript runner timed out after 3m", Remediation: "retry the draft check after confirming the package compiler is responsive"}
		}
		if err != nil {
			if message == "" {
				message = err.Error()
			}
			if strings.Contains(message, "TypeScript runner unavailable") {
				return TypeScriptCheckResult{Message: message, Remediation: "restore the package TypeScript toolchain before checking this draft"}
			}
			return TypeScriptCheckResult{Message: message, Remediation: "repair the reported TypeScript errors before publishing"}
		}
		return TypeScriptCheckResult{Passed: true, Message: message}
	})
}

// NewServiceWithContent wires the optional ContentStore seam. Read
// paths work without it; GetContent/UpdateContent return an error when
// content is nil. Production constructs the store from the configured
// source root; tests inject a fake.
func NewServiceWithContent(repo Repository, content ContentStore) Service {
	s := &service{repo: repo, content: content}
	if source, ok := content.(SourceStore); ok {
		s.source = source
	}
	return s
}

// SetContentChangeListener installs the post-save listener. Designed
// to be called once at boot before any requests land; not concurrency-
// safe with in-flight UpdateContent.
func SetContentChangeListener(svc Service, l ContentChangeListener) {
	if s, ok := svc.(*service); ok {
		s.listener = l
	}
}

func SetServiceJSONReader(svc Service, reader ServiceJSONReader) {
	if s, ok := svc.(*service); ok {
		s.services = reader
	}
}

// SetScenarioSourceReader enables the ingest workflow to read a source file
// from a sibling scenario through the same guarded filesystem seam adoptions
// use. It is installed once during process wiring.
func SetScenarioSourceReader(svc Service, reader ScenarioSourceReader) {
	if s, ok := svc.(*service); ok {
		s.ingest = reader
	}
}

var _ Service = (*service)(nil)

func (s *service) Upsert(ctx context.Context, in UpsertInput) (Component, error) {
	ctx, releaseMutation, mutationErr := s.acquireMutation(ctx)
	if mutationErr != nil {
		return Component{}, mutationErr
	}
	defer releaseMutation()
	in.LibraryID = strings.TrimSpace(in.LibraryID)
	if in.LibraryID == "" {
		return Component{}, ErrInvalidHeader{SourcePath: in.SourcePath, Field: "libraryId", Reason: "required"}
	}
	return s.repo.Upsert(ctx, in)
}

func (s *service) Get(ctx context.Context, id string) (Component, error) {
	c, err := s.repo.Get(ctx, id)
	if err == nil || !errors.As(err, &ErrComponentNotFound{}) {
		return c, err
	}
	// Public component identifiers are the stable manifest library IDs. Keep
	// accepting the internal UUID as well, but make both identifiers equivalent
	// at the service boundary so sibling domains do not need to guess which one
	// the repository stores.
	c, err = s.repo.GetByLibraryID(ctx, id)
	if err == nil || !errors.As(err, &ErrComponentNotFound{}) {
		return c, err
	}
	// Callers legitimately hold the unqualified slug rather than the
	// library-qualified id: the CLI takes a component name, and an experience
	// spec pins the same component in kebab-case because its schema requires
	// kebab-case ids. Resolve those to the same component instead of reporting
	// it missing, which reads as "this component does not exist".
	return s.getBySlug(ctx, id)
}

// getBySlug resolves an unqualified component name or stable catalog id. It
// matches catalog ids exactly (case-insensitively), then matches the catalog
// slug case-insensitively and in kebab-case. It refuses an ambiguous match
// rather than picking one, so the caller is told to qualify the id.
func (s *service) getBySlug(ctx context.Context, name string) (Component, error) {
	wanted := strings.TrimSpace(name)
	if wanted == "" {
		return Component{}, ErrComponentNotFound{IDOrLibraryID: name}
	}
	all, listErr := s.repo.List(ctx, SearchQuery{Limit: maxSlugResolutionScan})
	if listErr != nil {
		return Component{}, ErrComponentNotFound{IDOrLibraryID: name}
	}
	var matches []Component
	for _, candidate := range all {
		if strings.EqualFold(strings.TrimSpace(candidate.CatalogID), wanted) {
			matches = append(matches, candidate)
			continue
		}
		if strings.Contains(wanted, ":") {
			continue
		}
		slug := strings.TrimSpace(candidate.Slug)
		if slug == "" {
			continue
		}
		if strings.EqualFold(slug, wanted) || strings.EqualFold(toKebabSlug(slug), toKebabSlug(wanted)) {
			matches = append(matches, candidate)
		}
	}
	if len(matches) != 1 {
		return Component{}, ErrComponentNotFound{IDOrLibraryID: name}
	}
	return matches[0], nil
}

func (s *service) GetByLibraryID(ctx context.Context, libraryID string) (Component, error) {
	return s.repo.GetByLibraryID(ctx, libraryID)
}

func (s *service) List(ctx context.Context, q SearchQuery) ([]Component, error) {
	if q.Limit <= 0 {
		q.Limit = defaultListLimit
	}
	return s.repo.List(ctx, q)
}

func (s *service) GetContent(ctx context.Context, id string) (Content, error) {
	return s.GetContentAt(ctx, id, "")
}

func (s *service) GetContentAt(ctx context.Context, id, path string) (Content, error) {
	if s.content == nil {
		return Content{}, errNoContentStore
	}
	c, err := s.Get(ctx, id)
	if err != nil {
		return Content{}, err
	}
	draftVersion := strings.TrimSpace(c.DraftVersion)
	if draftVersion != "" {
		draft, draftErr := s.repo.GetVersion(ctx, c.ID, draftVersion)
		if draftErr != nil {
			return Content{}, fmt.Errorf("resolve active draft %s@%s: %w", c.LibraryID, draftVersion, draftErr)
		}
		if draft.Status != VersionStatusDraft {
			return Content{}, ErrInvalidHeader{SourcePath: draft.SourcePath, Field: "draft", Reason: "active draft pointer does not resolve to a mutable draft"}
		}
		c.SourcePath = draft.SourcePath
	}
	if path != "" {
		store, ok := s.content.(PathContentStore)
		if !ok {
			return Content{}, errNoContentStore
		}
		return store.ReadPath(ctx, c, path)
	}
	return s.content.Read(ctx, c)
}

func (s *service) ListVersions(ctx context.Context, componentID string, limit int) ([]ComponentVersion, error) {
	c, err := s.Get(ctx, componentID)
	if err != nil {
		return nil, err
	}
	return s.repo.ListVersions(ctx, c.ID, limit)
}

func (s *service) GetVersion(ctx context.Context, componentID, version string) (ComponentVersion, error) {
	c, err := s.Get(ctx, componentID)
	if err != nil {
		return ComponentVersion{}, err
	}
	return s.repo.GetVersion(ctx, c.ID, version)
}

func (s *service) VersionPresence(ctx context.Context, componentID, version string) (string, error) {
	return s.repo.VersionPresence(ctx, componentID, version)
}

func (s *service) ListStories(ctx context.Context, q StoryQuery) ([]ComponentStory, error) {
	if strings.HasPrefix(q.ComponentID, PageStoryPrefix) {
		if q.Version != "" && q.Version != PageStoryVersion {
			return nil, fmt.Errorf("page subjects use version %q", PageStoryVersion)
		}
		page, err := LoadPageStory(ctx, filepath.Dir(s.source.Root()), q.ComponentID)
		if err != nil {
			return nil, err
		}
		return []ComponentStory{page.Projection}, nil
	}
	if q.Limit <= 0 {
		q.Limit = defaultListLimit
	}
	if strings.TrimSpace(q.ComponentID) != "" {
		component, err := s.Get(ctx, q.ComponentID)
		if err != nil {
			return nil, err
		}
		q.ComponentID = component.ID
	}
	rows, err := s.repo.ListStories(ctx, q)
	if err != nil || q.ComponentID != "" || q.Version != "" || s.source == nil {
		return rows, err
	}
	pages, err := LoadPageStories(ctx, filepath.Dir(s.source.Root()))
	if err != nil {
		return nil, err
	}
	for i := len(pages) - 1; i >= 0; i-- {
		rows = append([]ComponentStory{pages[i].Projection}, rows...)
	}
	if len(rows) > q.Limit {
		rows = rows[:q.Limit]
	}
	return rows, nil
}

func (s *service) ValidateStyleFit(ctx context.Context, componentID, version, scenario string) (StyleFitVerdict, error) {
	cid := strings.TrimSpace(componentID)
	if cid == "" {
		return StyleFitVerdict{}, fmt.Errorf("component_id required")
	}
	scn := strings.TrimSpace(scenario)
	if scn == "" {
		return StyleFitVerdict{}, fmt.Errorf("scenario required")
	}
	if s.services == nil {
		return StyleFitVerdict{}, fmt.Errorf("service.json reader not configured")
	}

	component, err := s.Get(ctx, cid)
	if err != nil {
		return StyleFitVerdict{}, err
	}
	if strings.TrimSpace(version) != "" {
		if _, err := s.GetVersion(ctx, cid, strings.TrimSpace(version)); err != nil {
			return StyleFitVerdict{}, err
		}
	}

	styleID, err := readScenarioDesignStyle(ctx, s.services, scn)
	if err != nil {
		return StyleFitVerdict{}, err
	}
	out := StyleFitVerdict{
		Kind:          StyleFitVerdictInfo,
		ComponentID:   cid,
		Version:       strings.TrimSpace(version),
		Scenario:      scn,
		ScenarioStyle: styleID,
		Detail:        fmt.Sprintf("component %q declares no affinity for scenario design style %q", component.LibraryID, styleID),
	}
	if styleID == "" {
		out.Kind = StyleFitVerdictWarn
		out.Detail = fmt.Sprintf("scenario %q does not declare generation.design.id", scn)
		return out, nil
	}
	for _, affinity := range component.DesignStyles {
		if !strings.EqualFold(affinity.StyleID, styleID) {
			continue
		}
		out.Affinity = affinity.Affinity
		out.Detail = styleFitDetail(component.LibraryID, styleID, affinity)
		switch affinity.Affinity {
		case DesignAffinityNative, DesignAffinityCompatible:
			out.Kind = StyleFitVerdictOK
		case DesignAffinityDiscouraged:
			out.Kind = StyleFitVerdictWarn
		default:
			out.Kind = StyleFitVerdictInfo
		}
		return out, nil
	}
	return out, nil
}

func (s *service) GetVersionContent(ctx context.Context, componentID, version string) (Content, error) {
	v, err := s.GetVersion(ctx, componentID, version)
	if err != nil {
		return Content{}, err
	}
	return Content{Body: v.Content, SourcePath: v.SourcePath, SHA256: v.ContentSHA256}, nil
}

func (s *service) MaterializeVersion(ctx context.Context, componentID, version, into string) error {
	_, err := s.EnsureMaterialized(ctx, componentID, version, into)
	return err
}

func (s *service) EnsureMaterialized(ctx context.Context, componentID, version, into string) (MaterializeResult, error) {
	ctx, releaseMutation, mutationErr := s.acquireMutation(ctx)
	if mutationErr != nil {
		return MaterializeResult{}, mutationErr
	}
	defer releaseMutation()
	store, ok := s.content.(*FSContentStore)
	if !ok {
		return MaterializeResult{}, fmt.Errorf("materialization requires a filesystem content store")
	}
	c, err := s.Get(ctx, componentID)
	if err != nil {
		return MaterializeResult{}, err
	}
	v, err := s.repo.GetVersion(ctx, c.ID, strings.TrimSpace(version))
	if err != nil {
		return MaterializeResult{}, err
	}
	if len(v.Files) == 0 && strings.TrimSpace(into) == "" && v.Presence == "evicted" {
		restored, restoreErr := store.RestoreRetiredSource(v)
		if restoreErr != nil {
			return MaterializeResult{}, restoreErr
		}
		if restored {
			if _, indexErr := NewIndexer(s.repo, store.Root(), nil).IndexManifest(ctx, c.ManifestPath); indexErr != nil {
				return MaterializeResult{}, fmt.Errorf("re-index restored retired source: %w", indexErr)
			}
			v, err = s.repo.GetVersion(ctx, c.ID, strings.TrimSpace(version))
			if err != nil {
				return MaterializeResult{}, err
			}
		}
	}
	result, err := store.Materialize(ctx, v, into)
	if err != nil {
		return MaterializeResult{}, err
	}
	if strings.TrimSpace(into) == "" || filepath.Clean(into) == filepath.Clean(store.Root()) {
		if err := s.repo.SetVersionPresence(ctx, c.ID, version, "materialized"); err != nil {
			return MaterializeResult{}, err
		}
		// Bytes on disk are authoritative over the manifest's cold-tier
		// marker. Left in evictedVersions, the release stays out of the
		// package export map, so restoring it would not repair the imports
		// that asked for it.
		if err := store.ClearMaterializedEvictedMarker(c, version); err != nil {
			return MaterializeResult{}, fmt.Errorf("clear evicted marker for %s@%s: %w", c.LibraryID, version, err)
		}
	}
	result.Version = v.Version
	result.Transient = strings.TrimSpace(into) != "" && filepath.Clean(into) != filepath.Clean(store.Root())
	return result, nil
}

// GetVersionContentAt reads a companion source file beside an immutable
// version entry. Preview and adoption probe for this optional capability so
// consumers that only need catalog metadata do not implement file access.
func (s *service) GetVersionContentAt(ctx context.Context, componentID, version, path string) (Content, error) {
	if s.content == nil {
		return Content{}, errNoContentStore
	}
	v, err := s.GetVersion(ctx, componentID, version)
	if err != nil {
		return Content{}, err
	}
	c, err := s.Get(ctx, componentID)
	if err != nil {
		return Content{}, err
	}
	entry := filepath.Base(c.SourcePath)
	if entry == "." || entry == string(filepath.Separator) || entry == "" || strings.HasSuffix(entry, ".json") {
		entry = c.Slug + ".tsx"
	}
	c.SourcePath = v.SourcePath
	if v.Presence == "evicted" {
		if _, err := s.EnsureMaterialized(ctx, componentID, version, ""); err != nil {
			return Content{}, err
		}
	}
	if !strings.Contains(filepath.ToSlash(c.SourcePath), "/versions/") {
		c.SourcePath = filepath.ToSlash(filepath.Join("components", c.Slug, "versions", v.Version, entry))
	}
	store, ok := s.content.(PathContentStore)
	if !ok {
		return Content{}, errNoContentStore
	}
	return store.ReadPath(ctx, c, path)
}

func (s *service) UpdateContent(ctx context.Context, id string, in WriteContentInput) (Content, error) {
	return s.UpdateContentAt(ctx, id, "", in)
}

// activeDraft resolves the component and its one mutable draft. Every governed
// draft write binds to the explicit draft: the component projection points at
// the latest release for consumers, which authoring must never touch.
func (s *service) activeDraft(ctx context.Context, id string) (Component, ComponentVersion, error) {
	c, err := s.Get(ctx, id)
	if err != nil {
		return Component{}, ComponentVersion{}, err
	}
	draftVersion := strings.TrimSpace(c.DraftVersion)
	if draftVersion == "" {
		return Component{}, ComponentVersion{}, ErrInvalidHeader{SourcePath: c.ManifestPath, Field: "draft", Reason: "released component versions are immutable; begin a draft before writing content"}
	}
	draft, err := s.repo.GetVersion(ctx, c.ID, draftVersion)
	if err != nil {
		return Component{}, ComponentVersion{}, fmt.Errorf("resolve active draft %s@%s: %w", c.LibraryID, draftVersion, err)
	}
	if draft.Status != VersionStatusDraft {
		return Component{}, ComponentVersion{}, ErrInvalidHeader{SourcePath: draft.SourcePath, Field: "draft", Reason: "active draft pointer does not resolve to a mutable draft"}
	}
	c.SourcePath = draft.SourcePath
	return c, draft, nil
}

// refreshDraft leaves every read model a draft write affects current: the
// derived catalog artifacts (a source change can change the dependency lock)
// and the draft's index rows (its story contract, dependency lock and entry
// source). Only this selected manifest/version is refreshed, so component-test
// discovery and the preview reader see what was just written with no separate
// `components index`. Content-only test or embedding stores have no source
// root; that optional seam stays usable without an index operation.
func (s *service) refreshDraft(ctx context.Context, c Component, draftVersion string) error {
	if err := s.deriveCatalog(c, false); err != nil {
		return err
	}
	if s.source != nil {
		if _, err := NewIndexer(s.repo, s.source.Root(), nil).IndexAuthoringManifest(ctx, c.ManifestPath, draftVersion); err != nil {
			return fmt.Errorf("refresh active draft index %s@%s: %w", c.LibraryID, draftVersion, err)
		}
	}
	return nil
}

func (s *service) UpdateContentAt(ctx context.Context, id, path string, in WriteContentInput) (Content, error) {
	ctx, releaseMutation, mutationErr := s.acquireMutation(ctx)
	if mutationErr != nil {
		return Content{}, mutationErr
	}
	defer releaseMutation()
	if s.content == nil {
		return Content{}, errNoContentStore
	}
	c, draft, err := s.activeDraft(ctx, id)
	if err != nil {
		return Content{}, err
	}
	// JSON is a source artifact, not an opaque text blob. Normalize it at the
	// write boundary so story contracts, experience contracts, and companion
	// metadata remain deterministic regardless of which authoring surface wrote
	// them. TypeScript formatting is owned by the source store's version-creation
	// path; JSON can be canonicalized without a toolchain.
	if strings.EqualFold(filepath.Ext(firstNonEmpty(path, c.SourcePath)), ".json") {
		formatted, formatErr := canonicalJSONText(in.Body)
		if formatErr != nil {
			return Content{}, fmt.Errorf("format JSON artifact %q: %w", firstNonEmpty(path, c.SourcePath), formatErr)
		}
		in.Body = formatted
	}
	var written Content
	if path != "" {
		store, ok := s.content.(PathContentStore)
		if !ok {
			return Content{}, errNoContentStore
		}
		written, err = store.WritePath(ctx, c, path, in)
	} else {
		written, err = s.content.Write(ctx, c, in)
	}
	if err != nil {
		return Content{}, err
	}
	if path == c.Slug+".tsx" && filepath.Base(c.SourcePath) != path && s.source != nil {
		if err := s.source.UpdateManifest(ctx, c, UpdateComponentManifestInput{
			ComponentID: c.ID, VersionEntries: map[string]string{draft.Version: path}, PreserveVersionPointers: true,
		}); err != nil {
			return Content{}, fmt.Errorf("select canonical draft entry %s: %w", path, err)
		}
	}
	if err := s.refreshDraft(ctx, c, draft.Version); err != nil {
		return Content{}, err
	}
	if s.listener != nil {
		// Listener errors are non-fatal — the file is already written.
		// Callers swallow + log at the handler edge.
		_ = s.listener.OnContentSaved(ctx, c, written)
	}
	return written, nil
}

// DeleteContentAt removes one companion file from the component's open draft
// and leaves the derived read models current, exactly as a write does. Released
// versions are immutable, so it fails when there is no draft; the entry source
// is the component itself and cannot be deleted.
func (s *service) DeleteContentAt(ctx context.Context, id, path string, expectedSHA256 string) (Content, error) {
	ctx, releaseMutation, mutationErr := s.acquireMutation(ctx)
	if mutationErr != nil {
		return Content{}, mutationErr
	}
	defer releaseMutation()
	store, ok := s.content.(PathContentStore)
	if !ok {
		return Content{}, errNoContentStore
	}
	if strings.TrimSpace(path) == "" {
		return Content{}, ErrInvalidHeader{Field: "path", Reason: "the file to delete is required"}
	}
	c, draft, err := s.activeDraft(ctx, id)
	if err != nil {
		return Content{}, err
	}
	if filepath.Base(c.SourcePath) == path {
		return Content{}, ErrInvalidHeader{SourcePath: c.SourcePath, Field: "path", Reason: "the entry source is the component itself and cannot be deleted from its draft"}
	}
	removed, err := store.DeletePath(ctx, c, path, expectedSHA256)
	if err != nil {
		return Content{}, err
	}
	if err := s.refreshDraft(ctx, c, draft.Version); err != nil {
		return Content{}, err
	}
	return removed, nil
}

// UpdateVersionContentAt writes a companion artifact in an explicitly named
// draft version. Preview authoring uses this narrow seam to persist a frame
// choice without ever mutating a released version or falling back to the
// manifest's moving latest pointer.
func (s *service) UpdateVersionContentAt(ctx context.Context, componentID, version, path string, in WriteContentInput) (Content, error) {
	ctx, releaseMutation, mutationErr := s.acquireMutation(ctx)
	if mutationErr != nil {
		return Content{}, mutationErr
	}
	defer releaseMutation()
	if s.content == nil {
		return Content{}, errNoContentStore
	}
	if strings.TrimSpace(path) == "" {
		return Content{}, ErrInvalidHeader{SourcePath: path, Field: "path", Reason: "version companion path is required"}
	}
	c, err := s.Get(ctx, componentID)
	if err != nil {
		return Content{}, err
	}
	v, err := s.GetVersion(ctx, c.ID, strings.TrimSpace(version))
	if err != nil {
		return Content{}, err
	}
	if v.Status != VersionStatusDraft {
		return Content{}, ErrInvalidHeader{SourcePath: v.SourcePath, Field: "version", Reason: "released component versions are immutable; create a draft first"}
	}
	store, ok := s.content.(PathContentStore)
	if !ok {
		return Content{}, errNoContentStore
	}
	entry := filepath.Base(c.SourcePath)
	if entry == "." || entry == string(filepath.Separator) || entry == "" || strings.HasSuffix(entry, ".json") {
		entry = c.Slug + ".tsx"
	}
	c.SourcePath = v.SourcePath
	if !strings.Contains(filepath.ToSlash(c.SourcePath), "/versions/") {
		c.SourcePath = filepath.ToSlash(filepath.Join("components", c.Slug, "versions", v.Version, entry))
	}
	if strings.EqualFold(filepath.Ext(path), ".json") {
		formatted, formatErr := canonicalJSONText(in.Body)
		if formatErr != nil {
			return Content{}, fmt.Errorf("format JSON artifact %q: %w", path, formatErr)
		}
		in.Body = formatted
	}
	written, err := store.WritePath(ctx, c, path, in)
	if err != nil {
		return Content{}, fmt.Errorf("write version artifact %q from %q: %w", path, c.SourcePath, err)
	}
	if path == c.Slug+".tsx" && filepath.Base(c.SourcePath) != path {
		if err := s.source.UpdateManifest(ctx, c, UpdateComponentManifestInput{
			ComponentID: c.ID, VersionEntries: map[string]string{v.Version: path}, PreserveVersionPointers: true,
		}); err != nil {
			return Content{}, fmt.Errorf("select canonical draft entry %s: %w", path, err)
		}
	}
	if err := s.deriveCatalog(c, false); err != nil {
		return Content{}, err
	}
	if _, err := NewIndexer(s.repo, s.source.Root(), nil).IndexAuthoringManifest(ctx, c.ManifestPath, v.Version); err != nil {
		return Content{}, err
	}
	return written, nil
}

func (s *service) InitializeComponent(ctx context.Context, in InitializeComponentInput) (InitializeComponentResult, error) {
	ctx, releaseMutation, mutationErr := s.acquireMutation(ctx)
	if mutationErr != nil {
		return InitializeComponentResult{}, mutationErr
	}
	defer releaseMutation()
	if s.source == nil {
		return InitializeComponentResult{}, errNoSourceStore
	}
	in.LibraryID = strings.TrimSpace(in.LibraryID)
	in.Slug = normalizeSlug(firstNonEmpty(in.Slug, in.DisplayName, in.LibraryID))
	if in.LibraryID == "" {
		in.LibraryID = "react-component-library:" + in.Slug
	}
	if _, err := s.repo.GetByLibraryID(ctx, in.LibraryID); err == nil {
		return InitializeComponentResult{}, ErrComponentAlreadyExists{LibraryID: in.LibraryID}
	} else if !errors.As(err, &ErrComponentNotFound{}) {
		return InitializeComponentResult{}, err
	}
	// The indexer rejects an unknown slot after the files exist, which used to
	// leave an unindexed asset tree behind and report the asset as not found.
	if _, err := normalizeComponentSlot(in.Slot); err != nil {
		return InitializeComponentResult{}, ErrInvalidHeader{SourcePath: "component.json", Field: "slot", Reason: fmt.Sprintf("%v; use %s, %s or %s", err, ComponentSlotUIPrimitive, ComponentSlotUIPattern, ComponentSlotLayoutNav)}
	}
	manifestPath, sourcePath, err := s.source.InitializeComponent(ctx, in)
	if err != nil {
		return InitializeComponentResult{}, err
	}
	// The asset directory did not exist before this call (the store refuses an
	// existing manifest), so a failed index removes exactly what was written.
	abandon := func(cause error) (InitializeComponentResult, error) {
		if cleanupErr := removeAllInRoot(s.source.Root(), filepath.Join(s.source.Root(), filepath.Dir(manifestPath))); cleanupErr != nil {
			return InitializeComponentResult{}, fmt.Errorf("%w (remove failed initialization files: %v)", cause, cleanupErr)
		}
		return InitializeComponentResult{}, cause
	}
	indexed, err := NewIndexer(s.repo, s.source.Root(), nil).Run(ctx)
	if err != nil {
		return abandon(err)
	}
	c, err := s.repo.GetByLibraryID(ctx, in.LibraryID)
	if err != nil {
		for _, indexErr := range indexed.Errors {
			if strings.Contains(indexErr.Error(), filepath.ToSlash(manifestPath)) {
				return abandon(fmt.Errorf("new asset %s was rejected by the indexer: %w", in.LibraryID, indexErr))
			}
		}
		return abandon(err)
	}
	return InitializeComponentResult{Component: c, ManifestPath: manifestPath, SourcePath: sourcePath}, nil
}

func (s *service) BeginComponentVersion(ctx context.Context, in BeginComponentVersionInput) (AuthoringVersionResult, error) {
	ctx, releaseMutation, mutationErr := s.acquireMutation(ctx)
	if mutationErr != nil {
		return AuthoringVersionResult{}, mutationErr
	}
	defer releaseMutation()
	c, err := s.Get(ctx, strings.TrimSpace(in.Component))
	if err != nil {
		return AuthoringVersionResult{}, err
	}
	if c.DraftVersion != "" {
		return AuthoringVersionResult{}, ErrInvalidHeader{SourcePath: c.ManifestPath, Field: "draft", Reason: fmt.Sprintf("active draft %s already exists; publish or discard it before beginning another", c.DraftVersion)}
	}
	releaseVersion := strings.TrimSpace(in.Version)
	if releaseVersion == "" {
		releaseVersion, err = bumpReleaseVersion(c.LatestVersion, in.Bump)
		if err != nil {
			return AuthoringVersionResult{}, err
		}
	}
	if err := validateVersionToken(releaseVersion); err != nil {
		return AuthoringVersionResult{}, err
	}
	if strings.Contains(releaseVersion, "-") {
		return AuthoringVersionResult{}, ErrInvalidHeader{SourcePath: c.ManifestPath, Field: "version", Reason: "begin version must identify a release semver without a prerelease suffix"}
	}
	draftVersion := releaseVersion + "-draft.1"
	created, err := s.CreateComponentVersion(ctx, CreateComponentVersionInput{
		ComponentID: c.ID,
		Version:     draftVersion,
		FromVersion: c.LatestVersion,
		Intent:      VersionIntentDraft,
	})
	if err != nil {
		return AuthoringVersionResult{}, err
	}
	return s.authoringResult(created)
}

func (s *service) CheckComponentVersion(ctx context.Context, componentID, version string) (CheckComponentVersionResult, error) {
	if s.source == nil {
		return CheckComponentVersionResult{}, errNoSourceStore
	}
	c, err := s.Get(ctx, strings.TrimSpace(componentID))
	if err != nil {
		return CheckComponentVersionResult{}, err
	}
	// A focused check is also the freshness boundary for authoring. The
	// registry is an index, not the source of truth; re-index this one manifest
	// before resolving its version and dependency closure so edits to a draft
	// cannot be hidden behind a stale catalog row. This deliberately avoids a
	// global walk, keeping the rapid component loop independent of unrelated
	// catalog errors.
	version = firstNonEmpty(strings.TrimSpace(version), c.DraftVersion, c.LatestVersion)
	refreshed, refreshErr := NewIndexer(s.repo, s.source.Root(), nil).IndexAuthoringManifest(ctx, c.ManifestPath, version)
	if refreshErr == nil {
		c = refreshed
	}
	version = firstNonEmpty(strings.TrimSpace(version), c.DraftVersion, c.LatestVersion)
	result := CheckComponentVersionResult{Component: c, Version: version, Passed: true}
	add := func(stage, verdict, message, remediation string) {
		result.Checks = append(result.Checks, ComponentVersionCheck{Stage: stage, Verdict: verdict, Message: message, Remediation: remediation})
		if verdict != "passed" {
			result.Passed = false
		}
	}
	if refreshErr != nil {
		add("index", "failed", "focused source refresh failed: "+refreshErr.Error(), "repair the selected component before checking it again")
		return result, nil
	}
	v, err := s.repo.GetVersion(ctx, c.ID, version)
	if err != nil {
		return CheckComponentVersionResult{}, err
	}
	if strings.TrimSpace(v.Content) == "" {
		add("source", "failed", "version entry source is empty", "restore the entry source before publishing")
	} else {
		add("source", "passed", "version entry source is present", "")
	}
	if invalid := unsupportedLayoutGap(v.Content); invalid != "" {
		add("layout-gap", "failed", invalid+" has no matching RCL spacing rule", "Use a named gap such as xs within groups and md between groups.")
	}
	if strings.Contains(v.Content, "data-rcl-library-id") {
		if problem := runtimeIdentityProblem(v.Content, c.LibraryID, version); problem != "" {
			add("runtime-identity", "failed", problem, "stamp the rendered identity with this asset's exact version")
		} else {
			add("runtime-identity", "passed", "rendered component identity matches this version", "")
		}
	}
	shapeProblems, shapeErr := ValidateLibraryVersionShape(s.source.Root(), filepath.Dir(v.SourcePath), c.Slug)
	if shapeErr != nil {
		add("version-shape", "failed", shapeErr.Error(), "repair the version directory before publishing")
	} else if len(shapeProblems) > 0 {
		add("version-shape", "failed", FormatVersionShapeFindings(shapeProblems), "repair the version directory before publishing")
	} else {
		add("version-shape", "passed", "version directory matches the declared new-version shape", "")
	}
	if _, err := ResolveDependencyClosure(ctx, s, c.ID, version); err != nil {
		add("dependencies", "failed", err.Error(), "repair the version-pinned dependency closure")
	} else {
		add("dependencies", "passed", "version-pinned dependency closure resolved", "")
	}
	if version == c.DraftVersion && strings.Contains(version, "-draft.") && componentAssetRoot(c) == "components" {
		verdict, message := draftFallbackParity(s.source.Root(), filepath.Dir(v.SourcePath))
		add("fallback-parity", verdict, message, "write var(--token) without a fallback, copy the canonical value verbatim, or declare the property inside this version")
	}
	if version == c.DraftVersion && strings.Contains(version, "-draft.") && componentAssetRoot(c) == "components" {
		if err := validateDraftUsageContract(s.source.Root(), c, version); err != nil {
			add("usage-contract", "failed", err.Error(), "restore usage-contract.json and stamp componentId/version to this asset draft")
		} else {
			add("usage-contract", "passed", "usage contract is present when required and identifies this draft", "")
		}
	}
	if s.typescript != nil && version == c.DraftVersion && strings.Contains(version, "-draft.") {
		manifestPath, sourcePath := c.ManifestPath, v.SourcePath
		if !filepath.IsAbs(manifestPath) {
			manifestPath = filepath.Join(s.source.Root(), manifestPath)
		}
		if !filepath.IsAbs(sourcePath) {
			sourcePath = filepath.Join(s.source.Root(), sourcePath)
		}
		check := s.typescript.Check(ctx, manifestPath, sourcePath, c.Slug, version)
		verdict := "failed"
		if check.Passed {
			verdict = "passed"
		}
		add("typescript", verdict, check.Message, check.Remediation)
	}
	if !requiresStoryValidation(c) {
		add("story", "passed", "story contract is not applicable to this non-renderable asset", "")
		add("experience-contract", "passed", "experience contract is not applicable to this non-renderable asset", "")
		return result, nil
	}
	storyPath := filepath.Join(s.source.Root(), componentAssetRoot(c), c.Slug, "versions", version, "story.json")
	story, err := os.ReadFile(storyPath)
	if err != nil {
		add("story", "failed", "story.json is missing or unreadable: "+err.Error(), "restore the version story contract")
		return result, nil
	}
	contract, diagnostics := ParseStoryContract(story)
	if len(StoryContractErrors(diagnostics)) > 0 || contract == nil {
		add("story", "failed", StoryContractErrorSummary(diagnostics), "repair story.json before publishing")
		return result, nil
	}
	gaps, gapsErr := EnumCoverageGaps(ctx, s.source.Root(), c, version, contract)
	switch {
	case gapsErr != nil:
		add("story", "failed", gapsErr.Error(), "make the component's props readable by the TypeScript compiler (export a component named for the asset with an explicit props type) so enum coverage can be checked")
	case len(gaps) > 0:
		messages := make([]string, 0, len(gaps))
		for _, gap := range gaps {
			messages = append(messages, gap.Error())
		}
		add("story", "failed", strings.Join(messages, "; "), "add a story whose args render each missing enum option (one option of an open set is enough), or declare an option the component draws like another in the contract's `aliases`")
	default:
		add("story", "passed", "story contract parsed and every enum option is rendered by a story", "")
	}
	if version == c.DraftVersion && strings.Contains(version, "-draft.") {
		if removed := draftStoryRetirement(s.source.Root(), c, contract); len(removed) > 0 {
			add("story-retirement", "failed",
				fmt.Sprintf("stories %s carried by %s are gone without a record: %s", c.LatestVersion, version, strings.Join(removed, "; ")),
				"restore each story, or list it in story.json `retired` with {id, reason, replacedBy?}")
		} else {
			add("story-retirement", "passed", "every story that tested something in the previous release is kept or retired with a reason", "")
		}
	}
	contractPath := experienceContractPath(s.source.Root(), c.Slug, componentAssetRoot(c), version)
	contractBytes, contractErr := os.ReadFile(contractPath)
	if os.IsNotExist(contractErr) {
		// Contracts were introduced after the earliest library releases. Keep
		// those immutable historical versions checkable while requiring and
		// formatting contracts whenever a version actually carries one.
		add("experience-contract", "passed", "no experience contract is attached to this legacy version", "")
	} else if contractErr != nil {
		add("experience-contract", "failed", "experience-contract.json is unreadable: "+contractErr.Error(), "restore the version experience contract")
	} else if diagnostics := validateExperienceContract(contractBytes, *contract); len(diagnostics) > 0 {
		add("experience-contract", "failed", strings.Join(diagnostics, "; "), "repair experience-contract.json and align its states with story.json")
	} else {
		add("experience-contract", "passed", "experience contract is readable and its state references match story.json", "")
	}
	return result, nil
}

// validateDraftUsageContract makes one version-owned usage contract mandatory
// at the draft boundary. The latest release remains immutable; draft-begin
// gives a legacy asset the minimal contract (identity only) and every
// subsequent draft inherits and re-stamps it. Publication still refuses a draft
// whose contract was removed or names another asset or version.
func validateDraftUsageContract(root string, component Component, version string) error {
	draftPath := filepath.Join(root, componentAssetRoot(component), component.Slug, "versions", version, "usage-contract.json")
	body, err := os.ReadFile(draftPath)
	if err != nil {
		return fmt.Errorf("usage-contract.json is required for component drafts and must be readable: %w", err)
	}
	var contract struct {
		ComponentID string `json:"componentId"`
		Version     string `json:"version"`
	}
	if err := json.Unmarshal(body, &contract); err != nil {
		return fmt.Errorf("usage-contract.json is invalid JSON: %w", err)
	}
	if contract.ComponentID != component.LibraryID {
		return fmt.Errorf("usage-contract componentId %q does not match %q", contract.ComponentID, component.LibraryID)
	}
	if contract.Version != version {
		return fmt.Errorf("usage-contract version %q does not match draft %q", contract.Version, version)
	}
	return nil
}

func requiresStoryValidation(c Component) bool {
	root := componentAssetRoot(c)
	return root == "components" || root == "primitives"
}

func (s *service) PublishComponentVersion(ctx context.Context, in PublishComponentVersionInput) (AuthoringVersionResult, error) {
	ctx, releaseMutation, mutationErr := s.acquireMutation(ctx)
	if mutationErr != nil {
		return AuthoringVersionResult{}, mutationErr
	}
	defer releaseMutation()
	c, err := s.Get(ctx, strings.TrimSpace(in.Component))
	if err != nil {
		return AuthoringVersionResult{}, err
	}
	if published, ok, err := s.alreadyPublished(ctx, c, in); err != nil {
		return AuthoringVersionResult{}, err
	} else if ok {
		// The retry of a publish whose debt retirement failed is where that failure
		// is finished (retiring is idempotent) or reported again; it is never read
		// as a clean success.
		if err := s.retireReleaseDebt(ctx, c, published.Version.Version); err != nil {
			return AuthoringVersionResult{}, err
		}
		return published, nil
	}
	draftVersion := firstNonEmpty(strings.TrimSpace(in.DraftVersion), c.DraftVersion)
	if draftVersion == "" || !strings.Contains(draftVersion, "-") {
		return AuthoringVersionResult{}, ErrInvalidHeader{SourcePath: c.ManifestPath, Field: "draft", Reason: "an active prerelease draft is required"}
	}
	releaseVersion := firstNonEmpty(strings.TrimSpace(in.Version), strings.SplitN(draftVersion, "-", 2)[0])
	created, err := s.CreateComponentVersion(ctx, CreateComponentVersionInput{
		ComponentID:             c.ID,
		Version:                 releaseVersion,
		FromVersion:             draftVersion,
		Intent:                  VersionIntentRelease,
		ChangelogMD:             in.ChangelogMD,
		AcknowledgeParityWaiver: in.AcknowledgeParityWaiver,
		verifyReleaseProof:      in.VerifyDraftProof,
	})
	if err != nil {
		return AuthoringVersionResult{}, err
	}
	return s.authoringResult(created)
}

func (s *service) AlreadyPublished(ctx context.Context, in PublishComponentVersionInput) (AuthoringVersionResult, bool, error) {
	c, err := s.Get(ctx, strings.TrimSpace(in.Component))
	if err != nil {
		return AuthoringVersionResult{}, false, err
	}
	return s.alreadyPublished(ctx, c, in)
}

// publishRetryWindow is how long after a publish an argument-less publish of the
// same asset, finding no draft, is read as a retry of that publish rather than
// as a request with nothing to publish. A request that names the draft or the
// release it expects is matched exactly and has no window.
const publishRetryWindow = 30 * time.Minute

// alreadyPublished answers a publish that found no active draft. A retry after
// a success (a transport retry, a re-run command) arrives after the draft became
// the release, and must read as success, not as "no draft". The latest release
// answers it when its provenance record shows it was published from a draft and
// the request does not contradict that: a named release must be this one, a
// named draft must be the one it was published from, and an unnamed request must
// arrive within publishRetryWindow of the publish.
func (s *service) alreadyPublished(ctx context.Context, c Component, in PublishComponentVersionInput) (AuthoringVersionResult, bool, error) {
	ledger, ok := s.source.(interface {
		ReleaseProvenance(string, string) (ReleaseProvenance, bool, error)
	})
	latest := strings.TrimSpace(c.LatestVersion)
	if !ok || latest == "" || strings.TrimSpace(c.DraftVersion) != "" {
		return AuthoringVersionResult{}, false, nil
	}
	record, found, err := ledger.ReleaseProvenance(c.LibraryID, latest)
	if err != nil || !found || record.Backfilled || record.DraftVersion == "" {
		return AuthoringVersionResult{}, false, err
	}
	named := false
	if v := strings.TrimSpace(in.Version); v != "" {
		if v != latest {
			return AuthoringVersionResult{}, false, nil
		}
		named = true
	}
	if d := strings.TrimSpace(in.DraftVersion); d != "" {
		if d != record.DraftVersion {
			return AuthoringVersionResult{}, false, nil
		}
		named = true
	}
	if !named && time.Since(record.PublishedAt) > publishRetryWindow {
		return AuthoringVersionResult{}, false, nil
	}
	version, err := s.repo.GetVersion(ctx, c.ID, latest)
	if err != nil {
		return AuthoringVersionResult{}, false, err
	}
	result, err := s.authoringResult(CreateComponentVersionResult{Component: c, Version: version, SourcePath: version.SourcePath})
	if err != nil {
		return AuthoringVersionResult{}, false, err
	}
	result.AlreadyPublished = true
	return result, true, nil
}

func (s *service) authoringResult(created CreateComponentVersionResult) (AuthoringVersionResult, error) {
	paths, err := versionArtifactPaths(s.source, created.Component, created.Version.Version)
	if err != nil {
		return AuthoringVersionResult{}, err
	}
	return AuthoringVersionResult{Component: created.Component, Version: created.Version, SourcePath: created.SourcePath, ArtifactPaths: paths}, nil
}

func bumpReleaseVersion(current, bump string) (string, error) {
	parts := strings.Split(strings.TrimSpace(current), ".")
	if len(parts) != 3 {
		return "", ErrInvalidHeader{SourcePath: "component.json", Field: "latest", Reason: "latest version must be x.y.z before it can be bumped"}
	}
	values := make([]int, 3)
	for index, part := range parts {
		value, err := strconv.Atoi(part)
		if err != nil || value < 0 {
			return "", ErrInvalidHeader{SourcePath: "component.json", Field: "latest", Reason: "latest version must be x.y.z before it can be bumped"}
		}
		values[index] = value
	}
	switch firstNonEmpty(strings.ToLower(strings.TrimSpace(bump)), "patch") {
	case "major":
		values[0]++
		values[1], values[2] = 0, 0
	case "minor":
		values[1]++
		values[2] = 0
	case "patch":
		values[2]++
	default:
		return "", ErrInvalidHeader{SourcePath: "component.json", Field: "bump", Reason: "must be major, minor, or patch"}
	}
	return fmt.Sprintf("%d.%d.%d", values[0], values[1], values[2]), nil
}

func versionArtifactPaths(source SourceStore, c Component, version string) ([]string, error) {
	if source == nil {
		return nil, errNoSourceStore
	}
	dir := filepath.Join(source.Root(), componentAssetRoot(c), c.Slug, "versions", version)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("list version artifacts: %w", err)
	}
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		paths = append(paths, filepath.ToSlash(filepath.Join(componentAssetRoot(c), c.Slug, "versions", version, entry.Name())))
	}
	sort.Strings(paths)
	return paths, nil
}

func (s *service) CreateComponentVersion(ctx context.Context, in CreateComponentVersionInput) (CreateComponentVersionResult, error) {
	ctx, releaseMutation, mutationErr := s.acquireMutation(ctx)
	if mutationErr != nil {
		return CreateComponentVersionResult{}, mutationErr
	}
	defer releaseMutation()
	if s.source == nil {
		return CreateComponentVersionResult{}, errNoSourceStore
	}
	c, err := s.Get(ctx, in.ComponentID)
	if err != nil {
		return CreateComponentVersionResult{}, err
	}
	intent := in.Intent
	if intent == "" && !strings.Contains(in.Version, "-") {
		intent = VersionIntentRelease
	}
	if intent == VersionIntentRelease {
		check, checkErr := s.CheckComponentVersion(ctx, c.ID, firstNonEmpty(in.FromVersion, in.Version))
		if checkErr != nil {
			return CreateComponentVersionResult{}, checkErr
		}
		if !check.Passed {
			return CreateComponentVersionResult{}, ErrVersionCheckFailed{LibraryID: c.LibraryID, Version: check.Version, Checks: check.Checks}
		}
		coverageVersion := firstNonEmpty(in.FromVersion, in.Version)
		if err := releaseStoryCoverage(ctx, s.source.Root(), c, coverageVersion); err != nil {
			return CreateComponentVersionResult{}, err
		}
		from := firstNonEmpty(in.FromVersion, c.DraftVersion)
		if from != "" && in.ParityReport == nil {
			if draft, err := s.repo.GetVersion(ctx, c.ID, from); err == nil && draft.ParityReport != nil {
				if len(draft.ParityReport.Findings) > 0 && !in.AcknowledgeParityWaiver {
					return CreateComponentVersionResult{}, ErrParityWaiverRequired{ComponentID: c.ID, Version: from, Findings: draft.ParityReport.Findings}
				}
				report := *draft.ParityReport
				report.Acknowledged = in.AcknowledgeParityWaiver
				in.ParityReport = &report
			}
		}
	}
	if in.verifyReleaseProof != nil {
		if err := in.verifyReleaseProof(ctx); err != nil {
			return CreateComponentVersionResult{}, err
		}
	}
	previous := c
	sourcePath, err := s.source.CreateVersion(ctx, c, in)
	if err != nil {
		return CreateComponentVersionResult{}, err
	}
	rollback := func(cause error) error {
		if store, ok := s.source.(interface {
			RollbackVersion(context.Context, Component, string) error
		}); ok {
			if rollbackErr := store.RollbackVersion(ctx, previous, in.Version); rollbackErr != nil {
				return errors.Join(cause, rollbackErr)
			}
			// Reconcile any rows written before the index failure. The original
			// cause remains authoritative even when this best-effort sweep fails.
			_, _ = NewIndexer(s.repo, s.source.Root(), nil).IndexAuthoringManifest(ctx, previous.ManifestPath, in.Version)
		}
		return cause
	}
	// A new version's lock, manifest and (for a release) package exports are
	// derived artifacts: derive them before the index reads them, so the
	// version starts current and a publication never leaves the export map
	// stale for the next asset check.
	if intent == VersionIntentDraft || intent == VersionIntentRelease {
		if err := s.deriveCatalog(c, intent == VersionIntentRelease); err != nil {
			return CreateComponentVersionResult{}, rollback(err)
		}
	}
	if _, err := NewIndexer(s.repo, s.source.Root(), nil).IndexAuthoringManifest(ctx, c.ManifestPath, in.Version); err != nil {
		return CreateComponentVersionResult{}, rollback(err)
	}
	c, err = s.Get(ctx, in.ComponentID)
	if err != nil {
		return CreateComponentVersionResult{}, rollback(err)
	}
	v, err := s.repo.GetVersion(ctx, c.ID, in.Version)
	if err != nil {
		return CreateComponentVersionResult{}, rollback(err)
	}
	if intent == VersionIntentRelease && strings.Contains(strings.TrimSpace(in.FromVersion), "-") {
		// The draft's own tests become the release's, importing the release.
		if store, ok := s.source.(interface {
			AdoptDraftTests(context.Context, Component, string, string) error
		}); ok {
			if err := store.AdoptDraftTests(ctx, previous, in.FromVersion, in.Version); err != nil {
				return CreateComponentVersionResult{}, rollback(err)
			}
		}
		if store, ok := s.source.(interface {
			RemoveVersion(context.Context, Component, string) error
		}); ok {
			if err := store.RemoveVersion(ctx, previous, in.FromVersion); err != nil {
				return CreateComponentVersionResult{}, rollback(err)
			}
		}
	}
	if intent == VersionIntentRelease {
		// Last, because the retirement measures the library as the release left it.
		if err := s.retireReleaseDebt(ctx, c, in.Version); err != nil {
			return CreateComponentVersionResult{}, err
		}
	}
	return CreateComponentVersionResult{Component: c, Version: v, SourcePath: sourcePath}, nil
}

// retireReleaseDebt runs the installed ReleaseDebtRetirer for a release that is
// already written, so a failure is reported with its repair rather than rolled
// back: the stale-entry test stays red until `go run ./cmd/prune-story-debt` has
// run. Retiring is idempotent, which is what lets a retry of the publish finish
// it. Without a retirer (an isolated fixture library) there is nothing to retire.
func (s *service) retireReleaseDebt(ctx context.Context, c Component, version string) error {
	if s.debt == nil {
		return nil
	}
	if err := s.debt(ctx, c); err != nil {
		return fmt.Errorf("%s@%s was released, but its paid story-gate debt was not retired (publish again to retry it, or run `go run ./cmd/prune-story-debt` in the api directory): %w", c.LibraryID, version, err)
	}
	return nil
}

func (s *service) UpdateComponentManifest(ctx context.Context, in UpdateComponentManifestInput) (Component, error) {
	ctx, releaseMutation, mutationErr := s.acquireMutation(ctx)
	if mutationErr != nil {
		return Component{}, mutationErr
	}
	defer releaseMutation()
	if s.source == nil {
		return Component{}, errNoSourceStore
	}
	c, err := s.Get(ctx, in.ComponentID)
	if err != nil {
		var notFound ErrComponentNotFound
		if !errors.As(err, &notFound) {
			return Component{}, err
		}
		// A malformed version pointer can make a manifest intentionally fail
		// indexing. Manifest repair must still remain available through the
		// governed command surface, otherwise the only recovery path is a direct
		// catalog-file edit. Resolve the authored identity from disk for this
		// narrow not-indexed case; the normal index below remains the authority
		// that accepts or rejects the repaired manifest.
		c, err = s.resolveAuthoredManifestComponent(in.ComponentID)
		if err != nil {
			return Component{}, err
		}
	}
	metadataOnly := strings.TrimSpace(in.LatestVersion) == "" && strings.TrimSpace(in.DraftVersion) == ""
	in.PreserveVersionPointers = metadataOnly
	// The durable ledger, not a stale manifest marker, owns cold-tier truth.
	// This also makes a metadata-only governed update recover an authored asset
	// whose registry projection was lost: unverifiable evicted markers are
	// cleared instead of permanently preventing the asset from re-indexing.
	in.ReconcileEvictedVersions = true
	if strings.TrimSpace(c.ID) != "" {
		versions, listErr := s.repo.ListVersions(ctx, c.ID, 100000)
		if listErr != nil {
			return Component{}, listErr
		}
		for _, version := range versions {
			if version.Presence == "evicted" {
				in.EvictedVersions = append(in.EvictedVersions, version.Version)
			}
		}
	}
	if err := s.source.UpdateManifest(ctx, c, in); err != nil {
		return Component{}, err
	}
	if metadataOnly {
		// An explicit entry is a structural repair, not merely metadata. Re-index
		// immediately so a component that was absent from the live registry is
		// restored by the same governed operation that repaired its manifest.
		if strings.TrimSpace(in.Entry) != "" {
			if _, err := NewIndexer(s.repo, s.source.Root(), nil).IndexManifest(ctx, c.ManifestPath); err != nil {
				return Component{}, err
			}
			return s.Get(ctx, in.ComponentID)
		}
		headers := make(map[string]string, len(c.Headers)+1)
		for key, value := range c.Headers {
			headers[key] = value
		}
		catalogID := c.CatalogID
		if value := strings.TrimSpace(in.CatalogID); value != "" {
			catalogID = value
		}
		if in.ClearCatalogID {
			catalogID = ""
			delete(headers, "catalogId")
		} else if catalogID != "" {
			headers["catalogId"] = catalogID
		}
		displayName := firstNonEmpty(strings.TrimSpace(in.DisplayName), c.DisplayName, c.Slug)
		description := firstNonEmpty(strings.TrimSpace(in.Description), c.Description)
		tags := append([]string(nil), c.Tags...)
		if in.Tags != nil {
			tags = cleanTags(in.Tags)
		}
		dependencies := append([]AssetDependency(nil), c.Dependencies...)
		if in.Dependencies != nil {
			dependencies = append([]AssetDependency(nil), in.Dependencies...)
		}
		return s.repo.Upsert(ctx, UpsertInput{
			CatalogID: catalogID, LibraryID: c.LibraryID, Slug: c.Slug,
			DisplayName: displayName, Description: description, Slot: c.Slot, Category: c.Category,
			ManifestPath: c.ManifestPath, SourcePath: c.SourcePath, Version: c.Version,
			LatestVersion: c.LatestVersion, DraftVersion: c.DraftVersion, Tags: tags, Headers: headers,
			DesignStyles: c.DesignStyles, AssetKind: c.AssetKind, Dependencies: dependencies,
		})
	}
	if _, err := NewIndexer(s.repo, s.source.Root(), nil).IndexManifest(ctx, c.ManifestPath); err != nil {
		return Component{}, err
	}
	return s.Get(ctx, in.ComponentID)
}

func (s *service) resolveAuthoredManifestComponent(componentID string) (Component, error) {
	wanted := strings.TrimSpace(componentID)
	if wanted == "" {
		return Component{}, ErrComponentNotFound{IDOrLibraryID: componentID}
	}
	type authoredManifest struct {
		CatalogID   string   `json:"catalogId"`
		LibraryID   string   `json:"libraryId"`
		DisplayName string   `json:"displayName"`
		Description string   `json:"description"`
		Slot        string   `json:"slot"`
		Category    string   `json:"category"`
		Latest      string   `json:"latest"`
		Draft       string   `json:"draft"`
		Tags        []string `json:"tags"`
		AssetKind   string   `json:"assetKind"`
	}

	root := s.source.Root()
	var found *Component
	err := librarywalk.WalkContext(context.Background(), root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if entry.Name() == "versions" || entry.Name() == "node_modules" || strings.HasPrefix(entry.Name(), ".") && path != root {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Name() != "component.json" {
			return nil
		}
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		var manifest authoredManifest
		if decodeErr := json.Unmarshal(raw, &manifest); decodeErr != nil || strings.TrimSpace(manifest.LibraryID) != wanted {
			return nil
		}
		relative, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		manifestPath := filepath.ToSlash(relative)
		assetKind, kindErr := assetKindForManifestPath(manifestPath, manifest.AssetKind)
		if kindErr != nil {
			return kindErr
		}
		if found != nil {
			return ErrInvalidHeader{SourcePath: manifestPath, Field: "libraryId", Reason: "duplicates another authored manifest"}
		}
		component := Component{
			CatalogID:     strings.TrimSpace(manifest.CatalogID),
			LibraryID:     strings.TrimSpace(manifest.LibraryID),
			Slug:          filepath.Base(filepath.Dir(path)),
			DisplayName:   strings.TrimSpace(manifest.DisplayName),
			Description:   strings.TrimSpace(manifest.Description),
			Slot:          strings.TrimSpace(manifest.Slot),
			Category:      strings.TrimSpace(manifest.Category),
			LatestVersion: strings.TrimSpace(manifest.Latest),
			DraftVersion:  strings.TrimSpace(manifest.Draft),
			ManifestPath:  manifestPath,
			Tags:          append([]string(nil), manifest.Tags...),
			AssetKind:     assetKind,
		}
		found = &component
		return nil
	})
	if err != nil {
		return Component{}, err
	}
	if found == nil {
		return Component{}, ErrComponentNotFound{IDOrLibraryID: componentID}
	}
	return *found, nil
}

// errNoContentStore signals that the service was constructed without a
// ContentStore. Surfaces as Internal at the transport edge — it's a
// wiring bug, not a caller error.
var (
	errNoContentStore = contentStoreUnconfiguredError{}
	errNoSourceStore  = sourceStoreUnconfiguredError{}
)

type contentStoreUnconfiguredError struct{}

func (contentStoreUnconfiguredError) Error() string {
	return "components service: ContentStore not configured"
}

type sourceStoreUnconfiguredError struct{}

func (sourceStoreUnconfiguredError) Error() string {
	return "components service: SourceStore not configured"
}

// componentRetirementSnapshot preserves registry-only versions and their file
// mirrors before the registry can be pruned. It is preparation, never deletion.
type componentRetirementSnapshot struct {
	Component Component
	Versions  []ComponentVersion
	Stories   []ComponentStory
}

func prepareComponentRetirementSnapshot(ctx context.Context, repo Repository, c Component) (componentRetirementSnapshot, error) {
	const limit = 100000
	out := componentRetirementSnapshot{Component: c}
	versions, err := repo.ListVersions(ctx, c.ID, limit)
	if err != nil {
		return out, err
	}
	if len(versions) >= limit {
		return out, fmt.Errorf("retirement snapshot version limit reached")
	}
	for _, version := range versions {
		full, err := repo.GetVersion(ctx, c.ID, version.Version)
		if err != nil {
			return componentRetirementSnapshot{}, fmt.Errorf("snapshot version %s: %w", version.Version, err)
		}
		out.Versions = append(out.Versions, full)
	}
	out.Stories, err = repo.ListStories(ctx, StoryQuery{ComponentID: c.ID, Limit: limit})
	if err != nil {
		return componentRetirementSnapshot{}, err
	}
	if len(out.Stories) >= limit {
		return componentRetirementSnapshot{}, fmt.Errorf("retirement snapshot story limit reached")
	}
	return out, nil
}

type componentRetirementArchiveStore interface {
	PersistComponentRetirementSnapshot(componentRetirementSnapshot) (string, error)
	ArchiveComponentSource(Component) (string, error)
}

type componentRetirementArchive struct{ SnapshotPath, SourceArchivePath string }

// RetirementArchive identifies the preserved registry snapshot and authored
// source tree. Catalog coordination belongs to the retirement package.
type RetirementArchive = componentRetirementArchive

// ArchiveRetirementHistory preserves history before withdrawing authored source.
// Callers must complete consumer and catalog preflight before invoking it.
func ArchiveRetirementHistory(ctx context.Context, repo Repository, store *FSContentStore, c Component) (RetirementArchive, error) {
	return archiveComponentWithHistory(ctx, repo, store, c)
}

// archiveComponentWithHistory is the ordered mutation seam. Caller-owned
// consumer and catalog preflight must finish before invoking it.
func archiveComponentWithHistory(ctx context.Context, repo Repository, store componentRetirementArchiveStore, c Component) (componentRetirementArchive, error) {
	var out componentRetirementArchive
	if err := ctx.Err(); err != nil {
		return out, err
	}
	snapshot, err := prepareComponentRetirementSnapshot(ctx, repo, c)
	if err != nil {
		return out, err
	}
	if err = ctx.Err(); err != nil {
		return out, err
	}
	out.SnapshotPath, err = store.PersistComponentRetirementSnapshot(snapshot)
	if err != nil {
		return out, err
	}
	if err = ctx.Err(); err != nil {
		return out, err
	}
	out.SourceArchivePath, err = store.ArchiveComponentSource(c)
	return out, err
}

// draftFallbackParity applies the corpus fallback-parity gate to one draft
// before it becomes an immutable release, so a disagreeing fallback is fixed
// in the draft instead of surviving in the corpus.
func draftFallbackParity(libraryRoot, versionDir string) (verdict, message string) {
	repoRoot := RepositoryRootFromLibrary(libraryRoot)
	if repoRoot == "" {
		// Like the token contract, the rule applies only inside a repository
		// that carries the canonical vocabulary; a standalone library tree has
		// nothing to compare against.
		return "passed", "no canonical token vocabulary beside this library; fallback parity is not applicable"
	}
	canonical, err := tokenparity.LoadCanonical(repoRoot)
	if err != nil {
		return "failed", "read canonical token vocabulary: " + err.Error()
	}
	if !filepath.IsAbs(versionDir) {
		versionDir = filepath.Join(libraryRoot, versionDir)
	}
	entries, err := os.ReadDir(versionDir)
	if err != nil {
		return "failed", "read draft version: " + err.Error()
	}
	sources := map[string][]byte{}
	for _, entry := range entries {
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if entry.IsDir() || (ext != ".ts" && ext != ".tsx") {
			continue
		}
		data, readErr := os.ReadFile(filepath.Join(versionDir, entry.Name()))
		if readErr != nil {
			return "failed", "read draft source: " + readErr.Error()
		}
		sources[entry.Name()] = data
	}
	mismatches := tokenparity.CheckVersion(canonical, sources)
	if len(mismatches) == 0 {
		return "passed", "every token fallback matches the canonical vocabulary"
	}
	messages := make([]string, 0, len(mismatches))
	for _, mismatch := range mismatches {
		messages = append(messages, fmt.Sprintf("%s: %s fallback %q disagrees with canonical %q", mismatch.File, mismatch.Property, mismatch.Value, mismatch.Canonical))
	}
	return "failed", strings.Join(messages, "; ")
}

// Stack and Inline emit data-gap selectors, so CSS lengths silently lose spacing.
var literalLayoutGap = regexp.MustCompile(`<(Stack|Inline)\s[^>]*?\bgap\s*=\s*["']([0-9.]+(?:rem|em|px|%|vh|vw))["']`)

func unsupportedLayoutGap(source string) string {
	for _, m := range literalLayoutGap.FindAllStringSubmatch(source, -1) {
		if strings.Contains(source, "@vrooli/react-component-library/"+m[1]+"/") {
			return m[1] + " gap=" + strconv.Quote(m[2])
		}
	}
	return ""
}
