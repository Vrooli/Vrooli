package aisearch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	pkg "github.com/vrooli/ai-go/search"

	"knowledge-observatory/internal/doccontract"
)

// ErrScenariosRootRequired is returned by NewDocSource when no scenarios root
// is configured (KO cannot locate the repository to index).
var ErrScenariosRootRequired = errors.New("aisearch: scenarios root is required")

// maxDocBytes skips pathologically large files (generated dumps, vendored
// blobs) that are never useful documentation. 1 MiB comfortably covers every
// hand-written doc in the repo.
const maxDocBytes = 1 << 20

// docExtensions are the text/markdown extensions kodocsource indexes. Manifest
// entries pointing at non-prose artifacts (e.g. .json schemas) are skipped.
var docExtensions = map[string]struct{}{
	".md":       {},
	".mdx":      {},
	".markdown": {},
	".txt":      {},
}

// prunedDirs are directory names never descended while discovering manifests —
// VCS metadata, dependency trees, build output, generated code, runtime data,
// and test fixtures. Pruning keeps discovery fast and avoids permission-denied
// runtime data dirs (e.g. resources/*/instances).
var prunedDirs = map[string]struct{}{
	".git": {}, "node_modules": {}, "vendor": {}, "dist": {}, "build": {},
	".next": {}, ".turbo": {}, ".cache": {}, ".vrooli": {}, "coverage": {},
	"instances": {}, "gen": {}, "testdata": {}, "__pycache__": {}, ".venv": {},
}

// DocSource is KO's manifest-aware documentation Source. It reads registered
// documents first with their owner-declared metadata, sweeps each scenario and
// project docs/ tree for unregistered prose, and supplements scenario/project
// README.md and PRD.md files outside those trees. It implements
// github.com/vrooli/ai-go/search.Source.
type DocSource struct {
	repoRoot      string
	scenariosRoot string
	walkDir       func(string, fs.WalkDirFunc) error
}

// SourceExclusion records a manifest-declared document that is intentionally
// absent from the searchable corpus. It is metadata only; no document body is
// read or synthesized for the excluded path.
type SourceExclusion struct {
	Scenario string `json:"scenario"`
	Path     string `json:"path"`
	Maturity string `json:"maturity"`
	Reason   string `json:"reason"`
}

// SnapshotSource exposes explicit manifest exclusions alongside searchable
// documents so generation plans can account for accepted absence separately
// from an incomplete source read.
type SnapshotSource interface {
	LoadSnapshot(context.Context) ([]pkg.SourceDoc, []SourceExclusion, error)
}

var _ pkg.Source = (*DocSource)(nil)

// NewDocSource builds a documentation source rooted at the given scenarios
// directory; the repository root is its parent (mirroring docsearch.Service).
func NewDocSource(scenariosRoot string) (*DocSource, error) {
	scenariosRoot = strings.TrimSpace(scenariosRoot)
	if scenariosRoot == "" {
		return nil, ErrScenariosRootRequired
	}
	info, err := os.Stat(scenariosRoot)
	if err != nil || !info.IsDir() {
		return nil, ErrScenariosRootRequired
	}
	repoRoot := filepath.Dir(scenariosRoot)
	if repoRoot == "" || repoRoot == scenariosRoot {
		return nil, ErrScenariosRootRequired
	}
	return &DocSource{repoRoot: repoRoot, scenariosRoot: scenariosRoot}, nil
}

// LoadAll enumerates every documentation file as a SourceDoc. Discovery fails
// as a whole when an expected manifest, walk, or document read fails so callers
// cannot publish a partial corpus as complete. Output is sorted by ID.
func (s *DocSource) LoadAll(ctx context.Context) ([]pkg.SourceDoc, error) {
	docs, _, err := s.LoadSnapshot(ctx)
	return docs, err
}

// LoadSnapshot returns searchable documents plus explicit absences declared by
// the owning document manifests. Missing active, stub, or draft documents
// remain errors; only missing, retired, deferred, and not-applicable entries
// may be absent from disk.
func (s *DocSource) LoadSnapshot(ctx context.Context) ([]pkg.SourceDoc, []SourceExclusion, error) {
	seen := make(map[string]struct{}, 512)
	out := make([]pkg.SourceDoc, 0, 512)
	exclusions := make([]SourceExclusion, 0)

	manifests, err := s.findManifests(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, manifestAbs := range manifests {
		if err := s.loadManifest(manifestAbs, seen, &out, &exclusions); err != nil {
			return nil, nil, err
		}
	}

	// Manifest-registered docs are added first (richest metadata wins via seen);
	// the sweep then backfills any documentation file a manifest omitted so
	// search coverage is complete, not manifest-gated.
	if err := s.supplementDocsTrees(ctx, seen, &out); err != nil {
		return nil, nil, err
	}
	if err := s.supplementReadmesAndPRDs(ctx, seen, &out); err != nil {
		return nil, nil, err
	}

	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	sort.Slice(exclusions, func(i, j int) bool {
		if exclusions[i].Scenario != exclusions[j].Scenario {
			return exclusions[i].Scenario < exclusions[j].Scenario
		}
		return exclusions[i].Path < exclusions[j].Path
	})
	return out, exclusions, nil
}

// findManifests collects every docs/manifest.json under the repo root, pruning
// heavy/irrelevant directories.
func (s *DocSource) findManifests(ctx context.Context) ([]string, error) {
	var manifests []string
	err := s.walk(s.repoRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			if p != s.repoRoot {
				if _, pruned := prunedDirs[d.Name()]; pruned || isCandidateWorkspaceDir(d.Name()) || s.isHiddenScenarioCheckout(p) {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if d.Name() == "manifest.json" && filepath.Base(filepath.Dir(p)) == "docs" {
			manifests = append(manifests, p)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("discover documentation manifests under %s: %w", s.repoRoot, err)
	}
	sort.Strings(manifests)
	return manifests, nil
}

// Candidate worktrees and hidden checkouts under scenarios/ are temporary
// working copies, not source scenarios. Their manifests can lag file cleanup,
// so excluding their roots is an explicit source-coverage rule.
func isCandidateWorkspaceDir(name string) bool {
	return strings.HasPrefix(name, ".candidate-")
}

func (s *DocSource) isHiddenScenarioCheckout(path string) bool {
	rel, err := filepath.Rel(s.scenariosRoot, path)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return false
	}
	first := strings.Split(filepath.Clean(rel), string(filepath.Separator))[0]
	return strings.HasPrefix(first, ".")
}

// loadManifest parses one manifest and appends a SourceDoc for each of its
// documents (deduped against seen).
func (s *DocSource) loadManifest(manifestAbs string, seen map[string]struct{}, out *[]pkg.SourceDoc, exclusions *[]SourceExclusion) error {
	manifest, err := doccontract.LoadManifest(manifestAbs)
	if err != nil {
		return fmt.Errorf("load documentation manifest %s: %w", manifestAbs, err)
	}
	// The base directory is the parent of docs/ (the scenario/project root),
	// matching doccontract's NormalizeManifestPath convention (docs/<x>, or a
	// bare path for ../ references that escape docs/).
	baseDirAbs := filepath.Dir(filepath.Dir(manifestAbs))
	scope, scenario := s.deriveScopeScenario(baseDirAbs)
	generatedContract, err := s.templateGeneratedContract(baseDirAbs)
	if err != nil {
		return fmt.Errorf("load documentation manifest %s template contract: %w", manifestAbs, err)
	}

	for _, section := range manifest.Sections {
		for _, doc := range section.Documents {
			normalized := doccontract.NormalizeManifestPath(doc.Path)
			if normalized == "" {
				return fmt.Errorf("load documentation manifest %s: invalid document path %q", manifestAbs, doc.Path)
			}
			fileAbs := filepath.Join(baseDirAbs, filepath.FromSlash(normalized))
			if _, statErr := os.Stat(fileAbs); errors.Is(statErr, os.ErrNotExist) {
				reason := ""
				if allowsMissingManifestSource(doc.Maturity) {
					reason = "declared_maturity"
				} else if generatedContract != "" && normalized == generatedContract {
					reason = "template_generated_output"
				}
				if reason != "" {
					*exclusions = append(*exclusions, SourceExclusion{Scenario: scenario, Path: s.repoRelative(fileAbs), Maturity: strings.TrimSpace(doc.Maturity), Reason: reason})
					continue
				}
			}
			meta := docMeta{
				docType:      strings.TrimSpace(doc.DocType),
				title:        strings.TrimSpace(doc.Title),
				description:  strings.TrimSpace(doc.Description),
				audience:     doc.Audience,
				canonicalFor: doc.CanonicalFor,
				maturity:     strings.TrimSpace(doc.Maturity),
				scope:        scope,
				scenario:     scenario,
				origin:       SourceManifest,
				knowledge:    doccontract.KnowledgeMetadata(doc, s.repoRelative(fileAbs)),
			}
			if err := s.addDoc(fileAbs, meta, seen, out); err != nil {
				return fmt.Errorf("load documentation manifest %s document %q: %w", manifestAbs, doc.Path, err)
			}
		}
	}
	return nil
}

func (s *DocSource) templateGeneratedContract(baseDirAbs string) (string, error) {
	templatesRoot := filepath.Join(s.repoRoot, "templates", "scenarios")
	rel, err := filepath.Rel(templatesRoot, baseDirAbs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", nil
	}
	data, err := os.ReadFile(filepath.Join(baseDirAbs, "template.json"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	var template struct {
		Docs struct {
			GeneratedDesignContract string `json:"generatedDesignContract"`
		} `json:"docs"`
	}
	if err := json.Unmarshal(data, &template); err != nil {
		return "", err
	}
	generated := strings.TrimSpace(template.Docs.GeneratedDesignContract)
	if generated == "" {
		return "", nil
	}
	return doccontract.NormalizeManifestPath(filepath.ToSlash(filepath.Join("..", generated))), nil
}

func allowsMissingManifestSource(maturity string) bool {
	switch strings.TrimSpace(maturity) {
	case "missing", "retired", "deferred", "not-applicable":
		return true
	default:
		return false
	}
}

// supplementDocsTrees indexes every documentation file under each docs/ tree
// (project, scenarios, template scenarios) that a manifest did not already
// register. It runs after the manifest pass and dedups via seen, so
// manifest-registered docs keep their richer metadata while un-listed files
// still become searchable with inferred metadata (title from first heading,
// docType inferred). This makes search coverage a property of the filesystem,
// not of manifest hygiene (plan §3.2 "all-docs discovery").
func (s *DocSource) supplementDocsTrees(ctx context.Context, seen map[string]struct{}, out *[]pkg.SourceDoc) error {
	type tree struct {
		dirAbs   string
		scope    string
		scenario string
	}
	trees := []tree{{dirAbs: filepath.Join(s.repoRoot, "docs"), scope: ScopeProject}}
	addScenarioTrees := func(parent string, optional bool) error {
		entries, err := os.ReadDir(parent)
		if err != nil {
			if optional && errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return fmt.Errorf("list documentation source directories %s: %w", parent, err)
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			trees = append(trees, tree{
				dirAbs:   filepath.Join(parent, e.Name(), "docs"),
				scope:    ScopeScenario,
				scenario: e.Name(),
			})
		}
		return nil
	}
	if err := addScenarioTrees(s.scenariosRoot, false); err != nil {
		return err
	}
	if err := addScenarioTrees(filepath.Join(s.repoRoot, "templates", "scenarios"), true); err != nil {
		return err
	}

	for _, tr := range trees {
		if err := s.sweepDocsTree(ctx, tr.dirAbs, tr.scope, tr.scenario, seen, out); err != nil {
			return err
		}
	}
	return nil
}

// trackerFiles are filenames never indexed for search regardless of discovery
// path (manifest, sweep, or README/PRD supplement): internal status/scratch
// trackers that are not user-facing documentation and otherwise flood results
// (438 chunks — 209 PROGRESS + 229 PROBLEMS — across the repo as of 2026-06).
// They remain valid docs in the manifest/viewer; they are just excluded from the
// semantic index. addDoc enforces this for every path.
var trackerFiles = map[string]struct{}{
	"progress.md":             {},
	"problems.md":             {},
	"refactoring_progress.md": {},
}

// sweepDocsTree walks one docs/ directory, adding every text doc not already
// seen. Pruned subdirectories (build output, runtime data, fixtures) are
// skipped; tracker files are filtered centrally in addDoc.
func (s *DocSource) sweepDocsTree(ctx context.Context, dirAbs, scope, scenario string, seen map[string]struct{}, out *[]pkg.SourceDoc) error {
	info, err := os.Stat(dirAbs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil // A source tree is optional when the repository has none.
		}
		return fmt.Errorf("inspect documentation tree %s: %w", dirAbs, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("documentation tree %s is not a directory", dirAbs)
	}
	err = s.walk(dirAbs, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			if _, pruned := prunedDirs[d.Name()]; pruned {
				return filepath.SkipDir
			}
			return nil
		}
		if _, ok := docExtensions[strings.ToLower(filepath.Ext(p))]; !ok {
			return nil
		}
		if err := s.addDoc(p, docMeta{scope: scope, scenario: scenario, origin: SourceSweep}, seen, out); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("discover documentation under %s: %w", dirAbs, err)
	}
	return nil
}

func (s *DocSource) walk(root string, fn fs.WalkDirFunc) error {
	if s.walkDir != nil {
		return s.walkDir(root, fn)
	}
	return filepath.WalkDir(root, fn)
}

// supplementReadmesAndPRDs adds the project root and each scenario's README.md
// and PRD.md when they were not already registered by a manifest, so a scenario
// without a docs manifest is still discoverable.
func (s *DocSource) supplementReadmesAndPRDs(ctx context.Context, seen map[string]struct{}, out *[]pkg.SourceDoc) error {
	type loc struct {
		dirAbs   string
		scope    string
		scenario string
	}
	locs := []loc{{dirAbs: s.repoRoot, scope: ScopeProject}}
	entries, err := os.ReadDir(s.scenariosRoot)
	if err != nil {
		return fmt.Errorf("list scenarios for README/PRD discovery %s: %w", s.scenariosRoot, err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		locs = append(locs, loc{
			dirAbs:   filepath.Join(s.scenariosRoot, e.Name()),
			scope:    ScopeScenario,
			scenario: e.Name(),
		})
	}
	for _, l := range locs {
		if err := ctx.Err(); err != nil {
			return err
		}
		for _, f := range []struct {
			name    string
			docType string
			origin  string
		}{
			{"README.md", "readme", SourceReadme},
			{"PRD.md", "prd", SourcePRD},
		} {
			if err := s.addDoc(filepath.Join(l.dirAbs, f.name), docMeta{
				docType:  f.docType,
				scope:    l.scope,
				scenario: l.scenario,
				origin:   f.origin,
			}, seen, out); err != nil {
				return err
			}
		}
	}
	return nil
}

// docMeta is the metadata carried from discovery into a SourceDoc's payload.
type docMeta struct {
	knowledge    map[string]any
	docType      string
	title        string
	description  string
	audience     []string
	canonicalFor []string
	maturity     string
	scope        string
	scenario     string
	origin       string
}

// addDoc reads one file and appends a SourceDoc, deduping by repo-relative
// path and skipping missing/oversized/non-text/out-of-repo files.
func (s *DocSource) addDoc(fileAbs string, meta docMeta, seen map[string]struct{}, out *[]pkg.SourceDoc) error {
	relPath := s.repoRelative(fileAbs)
	if relPath == "" || strings.HasPrefix(relPath, "../") {
		return fmt.Errorf("source path escapes repository root: %s", fileAbs)
	}
	if _, ok := seen[relPath]; ok {
		return nil
	}
	if _, ok := docExtensions[strings.ToLower(filepath.Ext(fileAbs))]; !ok {
		return nil // Non-prose manifest artifacts are intentionally excluded.
	}
	if _, isTracker := trackerFiles[strings.ToLower(filepath.Base(fileAbs))]; isTracker {
		return nil // Internal status trackers are intentionally excluded.
	}
	info, err := os.Stat(fileAbs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && (meta.origin == SourceReadme || meta.origin == SourcePRD) {
			return nil // Root README/PRD supplements are optional.
		}
		return fmt.Errorf("stat source document %s: %w", relPath, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("source document %s is not a regular file", relPath)
	}
	if info.Size() > maxDocBytes {
		return nil // Oversized documents are an intentional bounded-index exclusion.
	}
	body, err := os.ReadFile(fileAbs)
	if err != nil {
		return fmt.Errorf("read source document %s: %w", relPath, err)
	}
	seen[relPath] = struct{}{}

	title := meta.title
	if title == "" {
		title = firstHeading(string(body))
	}
	if title == "" {
		title = titleFromPath(relPath)
	}
	docType := meta.docType
	if docType == "" {
		docType = inferDocType(relPath)
	}

	payload := map[string]any{
		MetaScenario:     meta.scenario,
		MetaRelativePath: relPath,
		MetaPath:         relPath,
		MetaDocType:      docType,
		MetaTitle:        title,
		MetaDescription:  meta.description,
		MetaAudience:     normalizeStrings(meta.audience),
		MetaCanonicalFor: normalizeStrings(meta.canonicalFor),
		MetaMaturity:     meta.maturity,
		MetaScope:        meta.scope,
		MetaSource:       meta.origin,
		MetaPathPrefixes: pathPrefixes(relPath),
	}

	if meta.knowledge == nil {
		meta.knowledge = doccontract.KnowledgeMetadata(doccontract.Document{}, relPath)
	}
	for k, v := range meta.knowledge {
		payload[k] = v
	}
	payload["file_sha256"] = doccontract.FileSHA256(body)

	*out = append(*out, pkg.SourceDoc{
		ID:          relPath,
		Kind:        DocKind,
		ContentHash: contentHash(string(body), title, meta.description, docType, meta.maturity, meta.scope, meta.scenario, payload[MetaAudience], payload[MetaCanonicalFor], meta.knowledge),
		Body:        string(body),
		Meta:        payload,
	})
	return nil
}

// pathPrefixes returns the ancestor directory prefixes of a repo-relative path,
// e.g. "docs/concepts/ARCHITECTURE.md" -> ["docs", "docs/concepts"]. Stored in
// the payload so a path scope ("docs/concepts") can filter server-side by exact
// segment match, instead of relying on a global top-K then a client trim (which
// returns nothing when in-prefix docs fall outside the global shortlist).
func pathPrefixes(relPath string) []string {
	parts := strings.Split(relPath, "/")
	if len(parts) <= 1 {
		return nil
	}
	prefixes := make([]string, 0, len(parts)-1)
	for i := 1; i < len(parts); i++ {
		prefixes = append(prefixes, strings.Join(parts[:i], "/"))
	}
	return prefixes
}

// deriveScopeScenario classifies a manifest base directory (the parent of
// docs/) as a project-level or scenario-level corpus and names the scenario.
func (s *DocSource) deriveScopeScenario(baseDirAbs string) (scope, scenario string) {
	baseRel := s.repoRelative(baseDirAbs)
	baseRel = strings.Trim(baseRel, "/")
	if baseRel == "" || baseRel == "." {
		return ScopeProject, ""
	}
	parts := strings.Split(baseRel, "/")
	switch {
	case parts[0] == "scenarios" && len(parts) >= 2:
		return ScopeScenario, parts[1]
	case parts[0] == "templates" && len(parts) >= 3 && parts[1] == "scenarios":
		return ScopeScenario, parts[2]
	default:
		return ScopeProject, ""
	}
}

// repoRelative returns the forward-slashed repo-relative path of an absolute
// path, or "" if it cannot be made relative.
func (s *DocSource) repoRelative(abs string) string {
	rel, err := filepath.Rel(s.repoRoot, abs)
	if err != nil {
		return ""
	}
	return filepath.ToSlash(rel)
}

// contentHash is the source-level drift gate. It hashes the file body together
// with every embedding- and payload-affecting metadata field, so a manifest
// metadata edit (title/description/facets) busts the source-level skip and
// re-plans the file even though its bytes are unchanged (plan §4.6). The
// contextual composer embeds title+description+heading-path, so those must be
// covered; facets ride the payload, so they are covered too.
func contentHash(parts ...any) string {
	h := sha256.New()
	for _, p := range parts {
		switch v := p.(type) {
		case string:
			h.Write([]byte(v))
		case map[string]any:
			encoded, _ := json.Marshal(v)
			h.Write(encoded)
		case []string:
			for _, e := range v {
				h.Write([]byte(e))
				h.Write([]byte{0x1e})
			}
		}
		h.Write([]byte{0x1f})
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)[:16])
}

// normalizeStrings trims, drops empties, and returns a non-nil slice for stable
// payload encoding.
func normalizeStrings(in []string) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// firstHeading returns the text of a leading ATX heading (the document title),
// or "" if the body opens with prose instead of a heading.
func firstHeading(body string) string {
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			return strings.TrimSpace(strings.TrimLeft(trimmed, "# "))
		}
		return "" // prose before any heading: no title heading
	}
	return ""
}

// titleFromPath derives a human title from a file's base name when no manifest
// title or heading is available (e.g. "ERROR-HANDLING.md" -> "Error Handling").
func titleFromPath(relPath string) string {
	base := strings.TrimSuffix(path.Base(relPath), path.Ext(relPath))
	base = strings.NewReplacer("-", " ", "_", " ").Replace(base)
	fields := strings.Fields(base)
	for i, f := range fields {
		fields[i] = strings.ToUpper(f[:1]) + strings.ToLower(f[1:])
	}
	return strings.Join(fields, " ")
}

// inferDocType guesses a docType for files lacking a manifest docType.
func inferDocType(relPath string) string {
	base := strings.ToLower(strings.TrimSuffix(path.Base(relPath), path.Ext(relPath)))
	switch base {
	case "readme":
		return "readme"
	case "prd":
		return "prd"
	default:
		return "doc"
	}
}
