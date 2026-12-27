package server

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"video-studio/internal/store"
)

// --- styles registry endpoints ---

func (s *Server) handleListStyles(w http.ResponseWriter, r *http.Request) {
	styles, err := s.store.ListStyles(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": styles, "total": len(styles)})
}

func (s *Server) handleGetStyle(w http.ResponseWriter, r *http.Request) {
	style, err := s.store.GetStyle(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "style not found")
		return
	}
	writeJSON(w, http.StatusOK, style)
}

// --- caption-kit registry endpoints ---

func (s *Server) handleListCaptionKits(w http.ResponseWriter, r *http.Request) {
	kits, err := s.store.ListCaptionKits(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": kits, "total": len(kits)})
}

func (s *Server) handleGetCaptionKit(w http.ResponseWriter, r *http.Request) {
	kit, err := s.store.GetCaptionKit(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "caption kit not found")
		return
	}
	writeJSON(w, http.StatusOK, kit)
}

// --- library references ---

func (s *Server) handleListLibraryReferences(w http.ResponseWriter, r *http.Request) {
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	refs, err := s.store.ListLibraryReferences(r.Context(), kind, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": refs, "total": len(refs)})
}

func (s *Server) handleAttachLibraryReference(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ItemKind  string `json:"item_kind"`
		ItemID    string `json:"item_id"`
		WorkID    string `json:"work_id"`
		VersionID string `json:"version_id"`
		Role      string `json:"role"`
		Note      string `json:"note"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	ref, err := s.store.UpsertLibraryReference(r.Context(), store.LibraryReference{
		ItemKind: body.ItemKind, ItemID: body.ItemID, WorkID: body.WorkID,
		VersionID: body.VersionID, Role: body.Role, Note: body.Note,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, "attach_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ref)
}

func (s *Server) handleDetachLibraryReference(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteLibraryReference(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "reference not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": r.PathValue("id")})
}

// libraryItem is one catalogue row (format/style/kit/capability) plus its references.
type libraryItem struct {
	ItemKind        string          `json:"item_kind"`
	ItemID          string          `json:"item_id"`
	Name            string          `json:"name"`
	Category        string          `json:"category,omitempty"`
	References      int             `json:"references"`
	RatedReferences int             `json:"rated_references"`
	BestRating      float64         `json:"best_rating"`
	HasReference    bool            `json:"has_reference"`
	ReferenceWorks  []referenceView `json:"reference_works"`
}

type referenceView struct {
	WorkID        string  `json:"work_id"`
	Title         string  `json:"title"`
	Purpose       string  `json:"purpose"`
	Status        string  `json:"status"`
	Campaign      string  `json:"campaign,omitempty"`
	Versions      int     `json:"versions"`
	RatedVersions int     `json:"rated_versions"`
	BestRating    float64 `json:"best_rating"`
	Source        string  `json:"source"`
	ReferenceID   string  `json:"reference_id,omitempty"`
	Role          string  `json:"role,omitempty"`
	VersionID     string  `json:"version_id,omitempty"`
	Note          string  `json:"note,omitempty"`
}

// catalogue returns the items for a kind plus a per-item record lookup.
func (s *Server) buildCoverage(r *http.Request, kind string) ([]libraryItem, []store.WorkScore, error) {
	ctx := r.Context()
	scores, err := s.store.WorkScores(ctx)
	if err != nil {
		return nil, nil, err
	}
	explicit, err := s.store.ListLibraryReferences(ctx, kind, "")
	if err != nil {
		return nil, nil, err
	}
	items := []libraryItem{}
	add := func(itemID, name, category string, record map[string]any) {
		_ = record
		views := s.referencesForItem(kind, itemID, explicit, scores)
		cov := libraryItem{
			ItemKind: kind, ItemID: itemID, Name: name, Category: category,
			ReferenceWorks: views,
		}
		for _, v := range views {
			if v.RatedVersions > 0 {
				cov.RatedReferences++
			}
			if v.BestRating > cov.BestRating {
				cov.BestRating = v.BestRating
			}
		}
		cov.References = len(views)
		cov.HasReference = len(views) > 0
		items = append(items, cov)
	}
	switch kind {
	case "format":
		formats, err := s.store.ListFormats(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, f := range formats {
			add(f.Key, f.Name, f.Category, nil)
		}
	case "style":
		records, err := s.store.ListStyles(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, rec := range records {
			add(mapString(rec, "id"), mapString(rec, "name"), mapString(rec, "category"), rec)
		}
	case "kit":
		records, err := s.store.ListProductionKits(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, rec := range records {
			add(mapString(rec, "id"), mapString(rec, "name"), mapString(rec, "kind"), rec)
		}
	case "capability":
		records, err := s.store.ListCapabilities(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, rec := range records {
			add(mapString(rec, "id"), mapString(rec, "name"), mapString(rec, "concern"), rec)
		}
	case "caption":
		records, err := s.store.ListCaptionKits(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, rec := range records {
			add(mapString(rec, "id"), mapString(rec, "name"), mapString(rec, "caption_family"), rec)
		}
	default:
		return nil, nil, fmt.Errorf("unknown item kind %q (use format, style, kit, capability or caption)", kind)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].References != items[j].References {
			return items[i].References < items[j].References
		}
		return items[i].ItemID < items[j].ItemID
	})
	return items, scores, nil
}

// referencesForItem merges explicit links with, for formats, the works whose
// format_key names the format.
func (s *Server) referencesForItem(kind, itemID string, explicit []store.LibraryReference, scores []store.WorkScore) []referenceView {
	byWork := map[string]store.WorkScore{}
	for _, sc := range scores {
		byWork[sc.ID] = sc
	}
	views := map[string]referenceView{}
	mk := func(sc store.WorkScore, source, refID, role, versionID, note string) referenceView {
		return referenceView{
			WorkID: sc.ID, Title: sc.Title, Purpose: sc.Purpose, Status: sc.Status, Campaign: sc.Campaign,
			Versions: sc.Versions, RatedVersions: sc.RatedVersions, BestRating: sc.BestRating,
			Source: source, ReferenceID: refID, Role: role, VersionID: versionID, Note: note,
		}
	}
	for _, ref := range explicit {
		if ref.ItemID != itemID {
			continue
		}
		views[ref.WorkID] = mk(byWork[ref.WorkID], "linked", ref.ID, ref.Role, ref.VersionID, ref.Note)
	}
	if kind == "format" {
		for _, sc := range scores {
			if sc.FormatKey == itemID {
				if _, ok := views[sc.ID]; !ok {
					views[sc.ID] = mk(sc, "format-key", "", "", "", "")
				}
			}
		}
	}
	out := make([]referenceView, 0, len(views))
	for _, v := range views {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].BestRating != out[j].BestRating {
			return out[i].BestRating > out[j].BestRating
		}
		return out[i].Title < out[j].Title
	})
	return out
}

func (s *Server) handleLibraryCoverage(w http.ResponseWriter, r *http.Request) {
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	if kind == "" {
		kind = "format"
	}
	items, _, err := s.buildCoverage(r, kind)
	if err != nil {
		writeError(w, http.StatusBadRequest, "coverage_failed", err.Error())
		return
	}
	withRef, rated, missing := 0, 0, 0
	for _, it := range items {
		if it.HasReference {
			withRef++
		} else {
			missing++
		}
		if it.RatedReferences > 0 {
			rated++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"kind":  kind,
		"items": items,
		"total": len(items),
		"summary": map[string]any{
			"items": len(items), "with_reference": withRef, "rated": rated, "missing": missing,
		},
	})
}

func (s *Server) handleLibraryReferences(w http.ResponseWriter, r *http.Request) {
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if kind == "" || id == "" {
		writeError(w, http.StatusBadRequest, "missing_args", "kind and id are required")
		return
	}
	items, _, err := s.buildCoverage(r, kind)
	if err != nil {
		writeError(w, http.StatusBadRequest, "references_failed", err.Error())
		return
	}
	for _, it := range items {
		if it.ItemID == id {
			writeJSON(w, http.StatusOK, it)
			return
		}
	}
	writeJSON(w, http.StatusOK, libraryItem{ItemKind: kind, ItemID: id, ReferenceWorks: []referenceView{}})
}

func (s *Server) itemRecord(r *http.Request, kind, id string) (map[string]any, string, error) {
	switch kind {
	case "format":
		f, err := s.store.GetFormat(r.Context(), id)
		if err != nil {
			return nil, "", err
		}
		rec, _ := f.Record.(map[string]any)
		return rec, f.Name, nil
	case "style":
		rec, err := s.store.GetStyle(r.Context(), id)
		return rec, mapString(rec, "name"), err
	case "kit":
		rec, err := s.store.GetProductionKit(r.Context(), id)
		return rec, mapString(rec, "name"), err
	case "capability":
		rec, err := s.store.GetCapability(r.Context(), id)
		return rec, mapString(rec, "name"), err
	case "caption":
		rec, err := s.store.GetCaptionKit(r.Context(), id)
		return rec, mapString(rec, "name"), err
	default:
		return nil, "", fmt.Errorf("unknown item kind %q", kind)
	}
}

func (s *Server) handleLibraryPrompt(w http.ResponseWriter, r *http.Request) {
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if kind == "" || id == "" {
		writeError(w, http.StatusBadRequest, "missing_args", "kind and id are required")
		return
	}
	rec, name, err := s.itemRecord(r, kind, id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "library item not found")
		return
	}
	items, _, err := s.buildCoverage(r, kind)
	if err != nil {
		writeError(w, http.StatusBadRequest, "prompt_failed", err.Error())
		return
	}
	var item *libraryItem
	for i := range items {
		if items[i].ItemID == id {
			item = &items[i]
		}
	}
	prompt := buildLibraryPrompt(kind, id, name, rec, item)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "item_kind": kind, "item_id": id, "name": name,
		"has_reference": item != nil && item.HasReference,
		"references":    itemRefCount(item),
		"prompt":        prompt,
	})
}

func itemRefCount(item *libraryItem) int {
	if item == nil {
		return 0
	}
	return item.References
}

func titleCase(key string) string {
	parts := strings.Split(strings.ReplaceAll(key, "_", " "), " ")
	for i, p := range parts {
		if p == "" {
			continue
		}
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, " ")
}

func recordList(rec map[string]any, key string) []string {
	out := []string{}
	raw, ok := rec[key].([]any)
	if !ok {
		return out
	}
	for _, v := range raw {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

func buildLibraryPrompt(kind, id, name string, rec map[string]any, item *libraryItem) string {
	var b strings.Builder
	status := "has NO reference yet"
	if item != nil && item.HasReference {
		status = fmt.Sprintf("currently has %d reference(s), best operator rating %.1f/10", item.References, item.BestRating)
		if item.RatedReferences == 0 {
			status += " (none rated yet)"
		}
	}
	fmt.Fprintf(&b, "Commission a reference film for the Video Studio library item `%s/%s` (%s).\n\n", kind, id, name)
	fmt.Fprintf(&b, "Current state: %s.\n\n", status)
	b.WriteString("Goal: produce ONE short, high-quality reference that shows what this item is supposed to look like, then register it so the operator can rate the exact cut and the feedback feeds the quality ledger (and, for a format, its proof status).\n\n")

	if d := mapString(rec, "promise"); d != "" {
		fmt.Fprintf(&b, "Promise: %s\n", d)
	}
	if d := mapString(rec, "description"); d != "" {
		fmt.Fprintf(&b, "Description: %s\n", d)
	}
	if rt, ok := rec["runtime_seconds"].(map[string]any); ok {
		fmt.Fprintf(&b, "Runtime to target: %v-%v s (default %v).\n", rt["min"], rt["max"], rt["default"])
	}
	if hookStrings := recordList(rec, "quality_rules"); len(hookStrings) > 0 {
		b.WriteString("\nQuality gates it must pass:\n")
		for _, q := range hookStrings {
			fmt.Fprintf(&b, "- %s\n", q)
		}
	}
	for _, key := range []string{"caption_family", "hook_lockup_family", "role", "concern"} {
		if v := mapString(rec, key); v != "" {
			fmt.Fprintf(&b, "\n%s: %s\n", titleCase(key), v)
		}
	}
	for _, key := range []string{"invariants", "signature_devices", "overlay_roles", "reveals", "formats", "styles", "adapters", "capabilities"} {
		if vals := recordList(rec, key); len(vals) > 0 {
			fmt.Fprintf(&b, "\n%s: %s\n", titleCase(key), strings.Join(vals, ", "))
		}
	}

	b.WriteString("\nDeliver, in order:\n")
	b.WriteString("1. A short piece that demonstrates the hook and at least three beats; keep it a real film, not a slideshow.\n")
	if kind == "format" {
		fmt.Fprintf(&b, "2. A registered managed master: `video-studio create-work --purpose showcase --format %s --campaign format-references --title \"<title>\"`, then `create-version`, then `verify` + `promote` the location.\n", id)
	} else {
		fmt.Fprintf(&b, "2. A registered managed master: `video-studio create-work --purpose showcase --campaign library-references --title \"<title>\"` (this is %s evidence; set `--format <key>` only if the piece also proves a format), then `create-version`, then `verify` + `promote` the location.\n", kind)
	}
	fmt.Fprintf(&b, "3. Link it as evidence: `video-studio library attach --kind %s --id %s --work <work-id>`.\n", kind, id)
	b.WriteString("4. Ask the operator for an exact-version review; attach any finding to the item's shared entity so it routes to this item's owner (e.g. `format:<id>`, `aesthetic:<id>`).\n")
	b.WriteString("\nRules: never copy a real channel or its protected assets; cite sources for every claim; no page chrome (no section labels, slide numbers or counters); one idea per beat; keep the exact master and provenance; the operator holds publication.\n")
	b.WriteString("\nKeep this brief and re-read it with `video-studio library prompt --kind " + kind + " --id " + id + "`.\n")
	return b.String()
}
