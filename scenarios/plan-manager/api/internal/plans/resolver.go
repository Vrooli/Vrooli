package plans

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"plan-manager/internal/planmodel"

	repocontract "github.com/vrooli/repo-contract-go"
)

// SourceReader is the filesystem seam for the plan-source resolver. It reads
// markdown plan sources from the hygiene-blessed fallback read locations
// (~/.vrooli/plans, <repo>/docs/plans, <repo>/plans). Production wires the
// os-backed reader; tests inject a fake. Kept narrow so the domain never imports
// path/filesystem concerns beyond a byte read.
type SourceReader interface {
	ReadFile(path string) ([]byte, error)
	WriteFile(path string, data []byte) error
	ListMarkdownFiles(dir string) ([]string, error)
	RemoveFile(path string) error
}

// OSSourceReader is the production SourceReader (reads from disk).
type OSSourceReader struct{}

// ReadFile reads the named file from disk.
func (OSSourceReader) ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }

// WriteFile writes the named file to disk.
func (OSSourceReader) WriteFile(path string, data []byte) error {
	return os.WriteFile(path, data, 0o644)
}

// RemoveFile removes the named file from disk.
func (OSSourceReader) RemoveFile(path string) error { return os.Remove(path) }

// ListMarkdownFiles returns direct child markdown files in dir, excluding the
// fallback projection index. Missing directories are treated as empty.
func (OSSourceReader) ListMarkdownFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if name == fallbackIndexFilename || !strings.EqualFold(filepath.Ext(name), ".md") {
			continue
		}
		out = append(out, filepath.Join(dir, name))
	}
	return out, nil
}

var _ SourceReader = OSSourceReader{}

// FallbackReadLocations are the ordered fallback read/import locations the
// resolver treats as valid plan sources (the canonical write location is the
// ~/.vrooli home store owned by the repository). These are relative hints; the
// import path accepts an explicit source path. The order encodes precedence.
var FallbackReadLocations = []string{
	"~/.vrooli/plans",
	"docs/plans",
	"plans",
}

const fallbackIndexFilename = "_index.json"

// Dry-run reconciliation is read-only, so filesystem inspections can be
// parallelized without reordering the report. Keep the worker count bounded to
// avoid turning a large plan tree into unbounded disk and parser pressure.
const reconcileDryRunWorkers = 8

// Import canonicalizes a markdown plan (from one of the configured source locations) into
// the structured model and persists it through Create. When markdown is empty,
// the source is read from sourcePath via the SourceReader seam. References are
// parsed from the [CODE:]/[REQ:]/[DOC:] grammar. The fallback source is NOT
// mutated (non-destructive import — see docs/concepts/DATA.md).
func (s *service) Import(ctx context.Context, sourcePath, markdown, title, slug string, workspace WorkspaceScope) (Plan, error) {
	sourcePath, err := resolveWorkspacePath(sourcePath, workspace)
	if err != nil {
		return Plan{}, err
	}
	if strings.TrimSpace(markdown) == "" {
		if strings.TrimSpace(sourcePath) == "" {
			return Plan{}, ErrInvalidPlan{Reason: "import requires markdown or a source path"}
		}
		if s.reader == nil {
			return Plan{}, ErrInvalidPlan{Reason: "no source reader configured; pass inline markdown"}
		}
		raw, err := s.reader.ReadFile(sourcePath)
		if err != nil {
			return Plan{}, fmt.Errorf("read plan source %q: %w", sourcePath, err)
		}
		markdown = string(raw)
	}
	parsed, err := ParsePlanMarkdown(markdown)
	if err != nil {
		return Plan{}, err
	}
	if override := strings.TrimSpace(title); override != "" {
		parsed.Title = override
	}
	if override := slugify(slug); override != "" {
		parsed.Slug = override
	}
	// Record import provenance unless the markdown already
	// carried it. Import is non-destructive: the source file is never mutated.
	if parsed.ImportProvenance == nil {
		parsed.ImportProvenance = &ImportProvenance{
			SourcePath:     strings.TrimSpace(sourcePath),
			ImportedAt:     s.now(),
			OriginalFormat: OriginalFormatLegacyMarkdown,
			Note:           "Canonicalized from markdown via plans import (non-destructive).",
			WorkspaceID:    strings.TrimSpace(workspace.ID),
			WorkspaceRoot:  strings.TrimSpace(workspace.Root),
		}
	} else if strings.TrimSpace(parsed.ImportProvenance.SourcePath) == "" && strings.TrimSpace(sourcePath) != "" {
		// Legacy markdown may already carry import provenance from an older
		// Plan Manager that did not retain the source path. Fill that missing
		// identity at the import boundary so the next reconcile can recognize
		// the source as canonical instead of importing another suffixed copy.
		parsed.ImportProvenance.SourcePath = strings.TrimSpace(sourcePath)
		if strings.TrimSpace(parsed.ImportProvenance.WorkspaceRoot) == "" {
			parsed.ImportProvenance.WorkspaceRoot = strings.TrimSpace(workspace.Root)
		}
	}
	// Imports preserve historical provenance rather than silently claiming a
	// fresh before-state. A current declarative collection survives import; every
	// other import must take the explicit execution-time adoption path.
	if !parsed.BaselineSet.IsCurrent() {
		parsed.BaselineSet = BaselineSetIntent{Compatibility: planmodel.BaselineSetCompatibilityLegacy}
	}
	stampCanonicalWorkspace(&parsed, workspace)
	return s.Create(ctx, parsed)
}

func (s *service) ImportSuperseding(ctx context.Context, sourcePath, markdown, title, slug string, workspace WorkspaceScope, supersede string) (Plan, Plan, error) {
	supersede = strings.TrimSpace(supersede)
	if supersede == "" {
		return Plan{}, Plan{}, ErrInvalidPlan{Reason: "supersede target is required"}
	}
	var imported, replaced Plan
	err := s.repo.WithTx(ctx, func(repo Repository) error {
		txService := &service{
			repo: repo, clock: s.clock, reader: s.reader, mirror: noMirrorStore{}, maturity: s.maturity,
		}
		var err error
		replaced, err = txService.Get(ctx, supersede, workspace)
		if err != nil {
			return err
		}
		imported, err = txService.Import(ctx, sourcePath, markdown, title, slug, workspace)
		if err != nil {
			return err
		}
		if imported.ID == replaced.ID {
			return ErrInvalidPlan{Reason: "an imported plan cannot supersede itself"}
		}
		imported.Supersedes = appendUnique(imported.Supersedes, replaced.ID)
		imported.UpdatedAt = txService.now()
		imported.ContentHash = contentHash(imported)
		replaced.SupersededBy = appendUnique(replaced.SupersededBy, imported.ID)
		replaced.Status = PlanStatusArchived
		replaced.UpdatedAt = txService.now()
		if err := repo.SaveEdge(ctx, PlanEdge{FromPlanID: imported.ID, ToPlanID: replaced.ID, Kind: EdgeKindSupersedes}); err != nil {
			return err
		}
		if err := repo.Save(ctx, imported); err != nil {
			return err
		}
		return repo.Save(ctx, replaced)
	})
	if err != nil {
		return Plan{}, Plan{}, err
	}
	imported, _ = s.publishMirror(ctx, imported)
	replaced, _ = s.publishMirror(ctx, replaced)
	return imported, replaced, nil
}

// Migrate ensures a plan resolved from a fallback location is present in the
// canonical home store. If the plan is already canonical it is idempotently
// touched; otherwise the resolver reads the fallback ~/.vrooli/plans index (plus
// the documented fallback locations), parses the referenced markdown, and
// imports it as a structured plan. The fallback source is never destructively
// removed here.
func (s *service) Migrate(ctx context.Context, idOrSlug string) (Plan, error) {
	p, err := s.Get(ctx, idOrSlug, WorkspaceScope{})
	if err == nil {
		p.UpdatedAt = s.now()
		if err := s.repo.Save(ctx, p); err != nil {
			return Plan{}, err
		}
		return p, nil
	}
	var notFound ErrPlanNotFound
	if !errors.As(err, &notFound) {
		return Plan{}, err
	}
	sourcePath, markdown, err := s.resolveFallbackPlanSource(strings.TrimSpace(idOrSlug))
	if err != nil {
		return Plan{}, err
	}
	return s.Import(ctx, sourcePath, markdown, "", "", WorkspaceScope{})
}

// Reconcile repairs rendered mirrors and optionally canonicalizes misplaced
// markdown sources in bulk. Source files are retired only when explicitly
// requested and provenance/content checks prove the source is already canonical,
// imported, or duplicate.
func (s *service) Reconcile(ctx context.Context, req ReconcileRequest) (ReconcileResult, error) {
	if !req.RepairMirrors && !req.SourceIntake {
		req.RepairMirrors = true
		req.SourceIntake = true
	}
	if req.ConflictPolicy == "" {
		req.ConflictPolicy = ReconcileConflictSkipExisting
	}
	if !req.SourceRuntimeHomePlans && !req.SourceDocsPlans && !req.SourceRepoPlans {
		req.SourceRuntimeHomePlans = true
		req.SourceDocsPlans = true
		req.SourceRepoPlans = true
	}
	result := ReconcileResult{DryRun: req.DryRun}
	workspace := normalizeWorkspaceScope(req.Workspace)
	existing, err := s.repo.List(ctx, ListFilter{
		IncludeArchived: true,
		WorkspaceID:     workspace.ID,
		WorkspaceRoot:   workspace.Root,
	})
	if err != nil {
		return result, err
	}
	allExisting := existing
	if workspace.ID != "" || workspace.Root != "" {
		allExisting, err = s.repo.List(ctx, ListFilter{IncludeArchived: true})
		if err != nil {
			return result, err
		}
	}
	if req.RepairMirrors {
		mirrorPlans := make([]Plan, 0, len(existing))
		for _, p := range existing {
			if p.Status == PlanStatusArchived && !req.IncludeArchived {
				continue
			}
			mirrorPlans = append(mirrorPlans, p)
		}
		if req.DryRun {
			mirrorItems, err := parallelReconcileItems(ctx, len(mirrorPlans), func(index int) ReconcileItem {
				return s.reconcileMirrorItem(ctx, mirrorPlans[index], true)
			})
			if err != nil {
				return result, err
			}
			result.Items = append(result.Items, mirrorItems...)
		} else {
			for _, p := range mirrorPlans {
				result.Items = append(result.Items, s.reconcileMirrorItem(ctx, p, false))
			}
		}
	}
	if req.SourceIntake {
		items, err := s.reconcileSourceIntakeItems(ctx, req, allExisting)
		if err != nil {
			return result, err
		}
		result.Items = append(result.Items, items...)
	}
	// Repairing mirrors is also when their index gets swept. The index had no
	// removal path, so records for deleted files and duplicate ids accumulated
	// forever — and because every plan write rewrites the whole index, that dead
	// weight is a per-write cost, not just wasted bytes. A store that keeps no
	// index simply does not implement the optional interface.
	if req.RepairMirrors && !req.DryRun {
		if pruner, ok := s.mirror.(MirrorIndexPruner); ok {
			pruned, pruneErr := pruner.PruneIndex()
			switch {
			case pruneErr != nil:
				result.Items = append(result.Items, ReconcileItem{
					Action:          ReconcileActionConflict,
					SourcePath:      mirrorIndexFilename,
					SourceUntouched: true,
					Error:           "prune mirror index: " + pruneErr.Error(),
				})
			case pruned.MissingFile > 0 || pruned.DuplicateID > 0:
				result.Items = append(result.Items, ReconcileItem{
					Action:     ReconcileActionMirrorRepaired,
					SourcePath: mirrorIndexFilename,
					Error: fmt.Sprintf("pruned mirror index: %d -> %d records (%d missing file, %d duplicate id)",
						pruned.Before, pruned.After, pruned.MissingFile, pruned.DuplicateID),
				})
			}
		}
	}
	return result, nil
}

func (s *service) reconcileMirrorItem(ctx context.Context, p Plan, dryRun bool) ReconcileItem {
	item := ReconcileItem{
		PlanID: p.ID,
		Slug:   p.Slug,
		Title:  p.Title,
		Mirror: s.ensureMirrorPath(ctx, p),
	}
	_, meta, err := s.mirror.Read(ctx, p)
	if err == nil && meta.Status == RenderedMirrorStatusFresh {
		item.Action = ReconcileActionMirrorFresh
		item.Mirror = meta
		return item
	}
	if meta.Status != "" {
		item.Mirror = meta
	}
	if dryRun {
		item.Action = ReconcileActionMirrorRepairNeeded
		if err != nil {
			item.Error = err.Error()
		}
		return item
	}
	repaired, repairErr := s.publishMirror(ctx, p)
	item.Mirror = repaired.Mirror
	if repairErr != nil {
		item.Action = ReconcileActionMirrorRepairNeeded
		item.Error = repairErr.Error()
		return item
	}
	item.Action = ReconcileActionMirrorRepaired
	return item
}

func (s *service) reconcileSourceIntakeItems(ctx context.Context, req ReconcileRequest, allExisting []Plan) ([]ReconcileItem, error) {
	if s.reader == nil {
		return nil, ErrInvalidPlan{Reason: "no source reader configured; cannot scan plan sources"}
	}
	index := s.buildSourceIntakeIndex(ctx, allExisting)
	var out []ReconcileItem
	for _, dir := range reconcileSourceDirs(req) {
		items, err := s.reconcileSourceIntakeDir(ctx, req, expandPlanLocation(dir), index)
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
	}
	return out, nil
}

type sourceIntakeIndex struct {
	protectedMirrorPaths map[string]bool
	importedSources      map[string]Plan
	contentHashes        map[string]Plan
	slugs                map[string]Plan
	ids                  map[string]Plan
}

func (s *service) buildSourceIntakeIndex(ctx context.Context, plans []Plan) *sourceIntakeIndex {
	index := &sourceIntakeIndex{
		protectedMirrorPaths: make(map[string]bool, len(plans)),
		importedSources:      make(map[string]Plan, len(plans)),
		contentHashes:        make(map[string]Plan, len(plans)),
		slugs:                make(map[string]Plan, len(plans)),
		ids:                  make(map[string]Plan, len(plans)),
	}
	for _, p := range plans {
		if meta, err := s.mirror.PathFor(ctx, p); err == nil && strings.TrimSpace(meta.Path) != "" {
			index.protectedMirrorPaths[filepath.Clean(meta.Path)] = true
		}
		if p.ImportProvenance != nil && strings.TrimSpace(p.ImportProvenance.SourcePath) != "" {
			index.importedSources[filepath.Clean(p.ImportProvenance.SourcePath)] = p
		}
		if strings.TrimSpace(p.ContentHash) != "" {
			index.contentHashes[p.ContentHash] = p
		}
		if strings.TrimSpace(p.Slug) != "" {
			index.slugs[p.Slug] = p
		}
		if strings.TrimSpace(p.ID) != "" {
			index.ids[p.ID] = p
		}
	}
	return index
}

func (s *service) reconcileSourceIntakeDir(ctx context.Context, req ReconcileRequest, root string, index *sourceIntakeIndex) ([]ReconcileItem, error) {
	paths, err := s.listIntakeSourcePaths(root, req.IncludeArchivedSources)
	if err != nil {
		return []ReconcileItem{{Action: ReconcileActionConflict, SourcePath: root, SourceUntouched: true, Error: err.Error()}}, nil
	}
	sort.Strings(paths)
	if req.DryRun {
		return parallelReconcileItems(ctx, len(paths), func(indexPath int) ReconcileItem {
			return s.reconcileIntakeSource(ctx, req, filepath.Clean(paths[indexPath]), index)
		})
	}
	out := make([]ReconcileItem, 0, len(paths))
	for _, sourcePath := range paths {
		out = append(out, s.reconcileIntakeSource(ctx, req, filepath.Clean(sourcePath), index))
	}
	return out, nil
}

// parallelReconcileItems evaluates independent read-only work with a fixed
// worker bound. Results occupy their input slots so callers retain the same
// ordering as the former sequential loops. A canceled run returns no partial
// item slice; the caller can therefore distinguish an incomplete report from a
// complete dry-run result.
func parallelReconcileItems(ctx context.Context, count int, reconcile func(index int) ReconcileItem) ([]ReconcileItem, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if count == 0 {
		return nil, nil
	}
	workers := min(count, reconcileDryRunWorkers)
	items := make([]ReconcileItem, count)
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case index, ok := <-jobs:
					if !ok {
						return
					}
					if ctx.Err() != nil {
						return
					}
					items[index] = reconcile(index)
				}
			}
		}()
	}

	dispatchCanceled := false
	for index := range count {
		select {
		case <-ctx.Done():
			dispatchCanceled = true
		case jobs <- index:
		}
		if dispatchCanceled {
			break
		}
	}
	close(jobs)
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func (s *service) reconcileIntakeSource(ctx context.Context, req ReconcileRequest, clean string, index *sourceIntakeIndex) ReconcileItem {
	if index.protectedMirrorPaths[clean] {
		return ReconcileItem{Action: ReconcileActionAlreadyCanonical, SourcePath: clean, SourceUntouched: true}
	}
	if p, ok := index.importedSources[clean]; ok {
		item := ReconcileItem{Action: ReconcileActionAlreadyCanonical, PlanID: p.ID, Slug: p.Slug, Title: p.Title, SourcePath: clean, Mirror: p.Mirror, SourceUntouched: true}
		return s.retireSourceIfEligible(req, item, index.protectedMirrorPaths)
	}
	raw, err := s.reader.ReadFile(clean)
	if err != nil {
		return ReconcileItem{Action: ReconcileActionConflict, SourcePath: clean, SourceUntouched: true, Error: err.Error()}
	}
	// A file this system rendered is never a novel intake source. Check that
	// before the database-keyed guards below, because every one of them fails
	// open when the plan is absent from the database — which is exactly the
	// state that re-imported the mirror tree as 640 slug-suffixed duplicates.
	if markerID, markerSlug, marked := ParseMirrorMarker(string(raw)); marked {
		if match, known := index.ids[markerID]; known {
			return ReconcileItem{
				Action:          ReconcileActionAlreadyCanonical,
				PlanID:          match.ID,
				Slug:            match.Slug,
				Title:           match.Title,
				SourcePath:      clean,
				Mirror:          match.Mirror,
				SourceUntouched: true,
			}
		}
		// Marked, but its plan is gone: an orphaned mirror. Importing it would
		// mint a suffixed duplicate rather than restore the original, so report
		// it and leave the file alone. Restoring identity is a recovery
		// operation, not something a routine reconcile should infer.
		return ReconcileItem{
			Action:          ReconcileActionSkippedDuplicate,
			PlanID:          markerID,
			Slug:            markerSlug,
			SourcePath:      clean,
			SourceUntouched: true,
			Error:           "rendered mirror has no matching plan; re-importing would create a suffixed duplicate rather than restore plan " + markerID,
		}
	}
	parsed, err := ParsePlanMarkdown(string(raw))
	if err != nil {
		return ReconcileItem{Action: ReconcileActionParseFailed, SourcePath: clean, SourceUntouched: true, Error: err.Error()}
	}
	// A rendered mirror can itself be present in an intake directory. Its
	// Import Provenance points at the original source, while the mirror path is
	// necessarily different. Treat that provenance as canonical identity so a
	// reconcile remains idempotent instead of creating a suffixed duplicate
	// slug on every pass.
	if parsed.ImportProvenance != nil {
		provenancePath := resolveProvenanceSourcePath(parsed.ImportProvenance.SourcePath, req.Workspace)
		if match, ok := index.importedSources[provenancePath]; ok {
			return ReconcileItem{
				Action:          ReconcileActionAlreadyCanonical,
				PlanID:          match.ID,
				Slug:            match.Slug,
				Title:           parsed.Title,
				SourcePath:      clean,
				Mirror:          match.Mirror,
				SourceUntouched: true,
			}
		}
	}
	parsed.ContentHash = contentHash(parsed)
	if match, ok := index.contentHashes[parsed.ContentHash]; ok {
		return s.reconcileDuplicateIntakeSource(req, clean, parsed, match, index)
	}
	if match, ok := index.slugs[reconcileParsedSlug(parsed)]; ok {
		return reconcileSlugConflict(clean, parsed, match)
	}
	return s.importIntakeSource(ctx, req, clean, raw, parsed, index)
}

func resolveProvenanceSourcePath(sourcePath string, workspace WorkspaceScope) string {
	sourcePath = strings.TrimSpace(sourcePath)
	if sourcePath == "" {
		return ""
	}
	if filepath.IsAbs(sourcePath) {
		return filepath.Clean(sourcePath)
	}
	if root := strings.TrimSpace(workspace.Root); root != "" {
		return filepath.Clean(filepath.Join(root, sourcePath))
	}
	return filepath.Clean(sourcePath)
}

func (s *service) reconcileDuplicateIntakeSource(req ReconcileRequest, clean string, parsed, match Plan, index *sourceIntakeIndex) ReconcileItem {
	action := ReconcileActionSkippedDuplicate
	if req.ConflictPolicy == ReconcileConflictReportOnly {
		action = ReconcileActionConflict
	}
	item := ReconcileItem{Action: action, PlanID: match.ID, Slug: match.Slug, Title: parsed.Title, SourcePath: clean, Mirror: match.Mirror, SourceUntouched: true}
	return s.retireSourceIfEligible(req, item, index.protectedMirrorPaths)
}

func reconcileSlugConflict(clean string, parsed, match Plan) ReconcileItem {
	parsedSlug := reconcileParsedSlug(parsed)
	return ReconcileItem{
		Action:          ReconcileActionConflict,
		PlanID:          match.ID,
		Slug:            match.Slug,
		Title:           parsed.Title,
		SourcePath:      clean,
		Mirror:          match.Mirror,
		SourceUntouched: true,
		Error:           fmt.Sprintf("plan slug %q already exists", parsedSlug),
	}
}

func (s *service) importIntakeSource(ctx context.Context, req ReconcileRequest, clean string, raw []byte, parsed Plan, index *sourceIntakeIndex) ReconcileItem {
	item := ReconcileItem{Action: ReconcileActionImportPlanned, Title: parsed.Title, SourcePath: clean, SourceUntouched: true}
	if req.DryRun {
		return s.retireSourceIfEligible(req, item, index.protectedMirrorPaths)
	}
	imported, err := s.Import(ctx, clean, string(raw), "", "", req.Workspace)
	if err != nil {
		item.Action = ReconcileActionConflict
		item.Error = err.Error()
		return item
	}
	item.Action = ReconcileActionImported
	item.PlanID = imported.ID
	item.Slug = imported.Slug
	item.Title = imported.Title
	item.Mirror = imported.Mirror
	index.contentHashes[imported.ContentHash] = imported
	index.importedSources[clean] = imported
	if imported.ImportProvenance != nil && strings.TrimSpace(imported.ImportProvenance.SourcePath) != "" {
		index.importedSources[filepath.Clean(imported.ImportProvenance.SourcePath)] = imported
	}
	index.slugs[imported.Slug] = imported
	return s.retireSourceIfEligible(req, item, index.protectedMirrorPaths)
}

func (s *service) retireSourceIfEligible(req ReconcileRequest, item ReconcileItem, protectedMirrorPaths map[string]bool) ReconcileItem {
	if !req.RetireSources || strings.TrimSpace(item.SourcePath) == "" || !sourceRetirementEligible(item.Action) {
		return item
	}
	clean := filepath.Clean(item.SourcePath)
	if protectedMirrorPaths[clean] || (strings.TrimSpace(item.Mirror.Path) != "" && filepath.Clean(item.Mirror.Path) == clean) {
		return item
	}
	item.SourceRetirementPlanned = true
	if req.DryRun {
		item.SourceUntouched = true
		return item
	}
	if err := s.reader.RemoveFile(clean); err != nil {
		item.Error = appendReconcileError(item.Error, fmt.Sprintf("source retirement failed: %v", err))
		item.SourceUntouched = true
		return item
	}
	if err := s.removeSourceFromFallbackIndex(clean); err != nil {
		item.Error = appendReconcileError(item.Error, fmt.Sprintf("fallback index cleanup failed: %v", err))
		item.SourceUntouched = true
		return item
	}
	item.SourcePath = clean
	item.SourceUntouched = false
	item.SourceRemoved = true
	return item
}

func sourceRetirementEligible(action ReconcileAction) bool {
	switch action {
	case ReconcileActionAlreadyCanonical, ReconcileActionImportPlanned, ReconcileActionImported, ReconcileActionSkippedDuplicate:
		return true
	default:
		return false
	}
}

func reconcileParsedSlug(p Plan) string {
	if slug := slugify(p.Slug); slug != "" {
		return slug
	}
	return slugify(p.Title)
}

func appendReconcileError(existing, next string) string {
	existing = strings.TrimSpace(existing)
	next = strings.TrimSpace(next)
	if existing == "" {
		return next
	}
	if next == "" {
		return existing
	}
	return existing + "; " + next
}

func (s *service) listIntakeSourcePaths(root string, includeArchived bool) ([]string, error) {
	seen := map[string]bool{}
	archived := map[string]bool{}
	var out []string
	indexPath := filepath.Join(root, fallbackIndexFilename)
	if raw, err := s.reader.ReadFile(indexPath); err == nil {
		var idx fallbackIndex
		if err := json.Unmarshal(raw, &idx); err != nil {
			return nil, fmt.Errorf("decode fallback plan index %q: %w", indexPath, err)
		}
		for _, record := range idx.Plans {
			sourcePath := strings.TrimSpace(record.Path)
			if sourcePath == "" {
				sourcePath = filepath.Join(root, record.Slug+".md")
			}
			clean := filepath.Clean(sourcePath)
			if record.Archived && !includeArchived {
				// Don't rediscover an excluded index entry as loose markdown.
				archived[clean] = true
				continue
			}
			if _, err := s.reader.ReadFile(clean); err != nil {
				if sourceMissing(err) {
					continue
				}
				return nil, fmt.Errorf("read indexed fallback plan %q: %w", clean, err)
			}
			if !seen[clean] {
				seen[clean] = true
				out = append(out, clean)
			}
		}
	}
	paths, err := s.reader.ListMarkdownFiles(root)
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		// Directory documentation is not a loose plan source. Explicitly
		// indexed plans with this filename were already handled above.
		if strings.EqualFold(filepath.Base(path), "README.md") {
			continue
		}
		clean := filepath.Clean(path)
		if !seen[clean] && !archived[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	return out, nil
}

func (s *service) removeSourceFromFallbackIndex(sourcePath string) error {
	indexPath := filepath.Join(filepath.Dir(sourcePath), fallbackIndexFilename)
	raw, err := s.reader.ReadFile(indexPath)
	if err != nil {
		if sourceMissing(err) {
			return nil
		}
		return err
	}
	var idx fallbackIndex
	if err := json.Unmarshal(raw, &idx); err != nil {
		return fmt.Errorf("decode fallback plan index %q: %w", indexPath, err)
	}
	cleanSource := filepath.Clean(sourcePath)
	kept := idx.Plans[:0]
	changed := false
	for _, record := range idx.Plans {
		recordPath := fallbackRecordSourcePath(filepath.Dir(indexPath), record)
		if filepath.Clean(recordPath) == cleanSource {
			changed = true
			continue
		}
		kept = append(kept, record)
	}
	if !changed {
		return nil
	}
	idx.Plans = kept
	next, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return err
	}
	next = append(next, '\n')
	return s.reader.WriteFile(indexPath, next)
}

func fallbackRecordSourcePath(root string, record fallbackPlanRecord) string {
	sourcePath := strings.TrimSpace(record.Path)
	if sourcePath == "" {
		return filepath.Join(root, record.Slug+".md")
	}
	return sourcePath
}

func sourceMissing(err error) bool {
	return errors.Is(err, os.ErrNotExist)
}

func reconcileSourceDirs(req ReconcileRequest) []string {
	var dirs []string
	if req.SourceRuntimeHomePlans {
		dirs = append(dirs, FallbackReadLocations[0])
	}
	if req.SourceDocsPlans {
		dirs = append(dirs, workspaceLocation(FallbackReadLocations[1], req.Workspace))
	}
	if req.SourceRepoPlans {
		dirs = append(dirs, workspaceLocation(FallbackReadLocations[2], req.Workspace))
	}
	return dirs
}

type fallbackIndex struct {
	Version int                  `json:"version"`
	Plans   []fallbackPlanRecord `json:"plans"`
}

type fallbackPlanRecord struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Slug        string    `json:"slug"`
	Path        string    `json:"path"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Archived    bool      `json:"archived"`
	ContentHash string    `json:"content_hash"`
}

func (s *service) resolveFallbackPlanSource(idOrSlug string) (string, string, error) {
	if strings.TrimSpace(idOrSlug) == "" {
		return "", "", ErrInvalidPlan{Reason: "migrate requires a plan id or slug"}
	}
	if s.reader == nil {
		return "", "", ErrInvalidPlan{Reason: "no source reader configured; cannot read fallback plans"}
	}
	for _, location := range FallbackReadLocations {
		dir := expandPlanLocation(location)
		if sourcePath, markdown, ok, err := s.resolveFallbackFromIndex(dir, idOrSlug); ok || err != nil {
			return sourcePath, markdown, err
		}
		sourcePath := filepath.Join(dir, idOrSlug+".md")
		raw, err := s.reader.ReadFile(sourcePath)
		if err == nil {
			return sourcePath, string(raw), nil
		}
		if !os.IsNotExist(err) {
			continue
		}
	}
	return "", "", ErrPlanNotFound{ID: idOrSlug}
}

func (s *service) resolveFallbackFromIndex(dir, idOrSlug string) (string, string, bool, error) {
	indexPath := filepath.Join(dir, fallbackIndexFilename)
	raw, err := s.reader.ReadFile(indexPath)
	if err != nil {
		return "", "", false, nil
	}
	var idx fallbackIndex
	if err := json.Unmarshal(raw, &idx); err != nil {
		return "", "", true, fmt.Errorf("decode fallback plan index %q: %w", indexPath, err)
	}
	for _, record := range idx.Plans {
		if record.Archived {
			continue
		}
		if record.ID != idOrSlug && record.Slug != idOrSlug {
			continue
		}
		sourcePath := strings.TrimSpace(record.Path)
		if sourcePath == "" {
			sourcePath = filepath.Join(dir, record.Slug+".md")
		}
		raw, err := s.reader.ReadFile(sourcePath)
		if err != nil {
			return "", "", true, fmt.Errorf("read fallback plan %q: %w", sourcePath, err)
		}
		return sourcePath, string(raw), true, nil
	}
	return "", "", false, nil
}

func expandPlanLocation(location string) string {
	if location == "~/.vrooli/plans" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if path, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyPlans); err == nil {
				return path
			}
		}
	}
	if strings.HasPrefix(location, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, strings.TrimPrefix(location, "~/"))
		}
	}
	return filepath.Clean(location)
}

func workspaceLocation(location string, workspace WorkspaceScope) string {
	root := strings.TrimSpace(workspace.Root)
	if root == "" || filepath.IsAbs(location) || strings.HasPrefix(location, "~/") {
		return location
	}
	return filepath.Join(root, location)
}

func resolveWorkspacePath(path string, workspace WorkspaceScope) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", nil
	}
	root := strings.TrimSpace(workspace.Root)
	if root == "" {
		return filepath.Clean(path), nil
	}
	cleanRoot, err := filepath.Abs(root)
	if err != nil {
		return "", ErrInvalidPlan{Reason: fmt.Sprintf("invalid workspace root %q: %v", root, err)}
	}
	cleanRoot = filepath.Clean(cleanRoot)
	contract, err := repocontract.LoadDefault(cleanRoot)
	if err != nil {
		return "", ErrInvalidPlan{Reason: fmt.Sprintf("invalid workspace root %q: %v", cleanRoot, err)}
	}
	var resolved string
	if filepath.IsAbs(path) {
		resolved = filepath.Clean(path)
	} else {
		resolved = filepath.Clean(filepath.Join(cleanRoot, path))
	}
	if !pathWithin(cleanRoot, resolved) {
		if pathWithinRuntimeHomePlans(contract, resolved) {
			return resolved, nil
		}
		return "", ErrInvalidPlan{Reason: fmt.Sprintf("import source %q is outside workspace root %q", resolved, cleanRoot)}
	}
	return resolved, nil
}

func pathWithinRuntimeHomePlans(contract *repocontract.Contract, path string) bool {
	if contract == nil {
		return false
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return false
	}
	entry, err := contract.RuntimeHomeEntry(home, repocontract.HomeKeyPlans)
	if err != nil {
		return false
	}
	return pathWithin(entry.AbsPath, path)
}

func pathWithin(root, path string) bool {
	root = filepath.Clean(root)
	path = filepath.Clean(path)
	if root == path {
		return true
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

// ParsePlanMarkdown parses a markdown plan into the structured model.
func ParsePlanMarkdown(markdown string) (Plan, error) {
	return planmodel.ParsePlanMarkdown(markdown)
}
