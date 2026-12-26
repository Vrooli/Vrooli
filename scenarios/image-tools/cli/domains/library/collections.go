package library

import (
	"fmt"
	"net/http"
	"net/url"

	"github.com/vrooli/cli-core/cliapp"
)

func (h *handlers) trashBatch(ctx cliapp.RunContext) error {
	return h.setAssetsTrash(ctx, true)
}

func (h *handlers) restoreBatch(ctx cliapp.RunContext) error {
	return h.setAssetsTrash(ctx, false)
}

func (h *handlers) setAssetsTrash(ctx cliapp.RunContext, trashed bool) error {
	assetIDs := splitUniqueAssetIDs(ctx.Flag("asset-ids"))
	if len(assetIDs) == 0 || len(assetIDs) > 200 {
		return fmt.Errorf("--asset-ids must contain 1 to 200 unique photo asset IDs")
	}
	state := "restore"
	if trashed {
		state = "trash"
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/assets/" + state + "/batch"
	return h.request(ctx, http.MethodPost, endpoint, map[string]any{"asset_ids": assetIDs})
}

func (h *handlers) repairQueue(ctx cliapp.RunContext) error {
	values := url.Values{}
	for _, name := range []string{"cursor", "limit"} {
		if value := ctx.Flag(name); value != "" {
			values.Set(name, value)
		}
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/repair-queue"
	if encoded := values.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) searches(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodGet, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/saved-searches", nil)
}

func (h *handlers) searchCreate(ctx cliapp.RunContext) error {
	filters, err := parseJSONObjectFlag(ctx.Flag("review-filters"))
	if err != nil {
		return fmt.Errorf("--review-filters: %w", err)
	}
	structuralFilters, err := parseJSONObjectFlag(ctx.Flag("structural-filters"))
	if err != nil {
		return fmt.Errorf("--structural-filters: %w", err)
	}
	return h.request(ctx, http.MethodPost,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/saved-searches",
		map[string]any{
			"label": ctx.Flag("label"), "query": ctx.Flag("query"), "sort": ctx.Flag("sort"),
			"subject_id": ctx.Flag("subject-id"), "review_filters": filters, "structural_filters": structuralFilters,
		})
}

func (h *handlers) searchDelete(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodDelete,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/saved-searches/"+url.PathEscape(ctx.Positional("search-id")), nil)
}

func (h *handlers) albums(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodGet, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/albums", nil)
}

func (h *handlers) albumCreate(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodPost,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/albums",
		map[string]string{"label": ctx.Flag("label")})
}

func (h *handlers) albumDelete(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodDelete,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/albums/"+url.PathEscape(ctx.Positional("album-id")), nil)
}

func (h *handlers) albumAssets(ctx cliapp.RunContext) error {
	values := url.Values{}
	for _, pair := range [][2]string{{"q", "q"}, {"cursor", "cursor"}, {"limit", "limit"}, {"sort", "sort"}, {"state", "state"}, {"favorite", "favorite"}, {"review-state", "review_state"}, {"min-rating", "min_rating"}, {"min-width", "min_width"}, {"max-width", "max_width"}, {"min-height", "min_height"}, {"max-height", "max_height"}, {"format", "format"}, {"media-type", "media_type"}, {"orientation-state", "orientation_state"}} {
		if value := ctx.Flag(pair[0]); value != "" {
			values.Set(pair[1], value)
		}
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/albums/" + url.PathEscape(ctx.Positional("album-id")) + "/assets"
	if encoded := values.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) albumAdd(ctx cliapp.RunContext) error {
	return h.updateAlbumAssets(ctx, false)
}

func (h *handlers) albumRemove(ctx cliapp.RunContext) error {
	return h.updateAlbumAssets(ctx, true)
}

func (h *handlers) updateAlbumAssets(ctx cliapp.RunContext, remove bool) error {
	assetIDs := splitUniqueAssetIDs(ctx.Flag("asset-ids"))
	if len(assetIDs) == 0 || len(assetIDs) > 200 {
		return fmt.Errorf("--asset-ids must contain 1 to 200 unique photo asset IDs")
	}
	method := http.MethodPost
	if remove {
		method = http.MethodDelete
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/albums/" + url.PathEscape(ctx.Positional("album-id")) + "/assets"
	return h.request(ctx, method, endpoint, map[string]any{"asset_ids": assetIDs})
}

func (h *handlers) tags(ctx cliapp.RunContext) error {
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/assets/" + url.PathEscape(ctx.Positional("asset-id")) + "/tags"
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) tagCatalog(ctx cliapp.RunContext) error {
	values := url.Values{}
	for _, name := range []string{"q", "limit", "cursor"} {
		if value := ctx.Flag(name); value != "" {
			values.Set(name, value)
		}
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/tags"
	if encoded := values.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) tagsAdd(ctx cliapp.RunContext) error { return h.batchTag(ctx, "", http.MethodPost) }
func (h *handlers) tagsRemove(ctx cliapp.RunContext) error {
	return h.batchTag(ctx, "-remove", http.MethodPost)
}
func (h *handlers) tagsRestore(ctx cliapp.RunContext) error {
	return h.batchTag(ctx, "-restore", http.MethodPost)
}

func (h *handlers) tagsRemoveAll(ctx cliapp.RunContext) error {
	return h.collectionTagLifecycle(ctx, "remove-all")
}

func (h *handlers) tagsRestoreAll(ctx cliapp.RunContext) error {
	return h.collectionTagLifecycle(ctx, "restore-all")
}

func (h *handlers) collectionTagLifecycle(ctx cliapp.RunContext, action string) error {
	return h.request(ctx, http.MethodPost,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/tags/"+action,
		map[string]string{"label": ctx.Flag("label")})
}

func (h *handlers) batchTag(ctx cliapp.RunContext, suffix, method string) error {
	assetIDs, err := parseIDList(ctx.Flag("asset-ids"))
	if err != nil {
		return fmt.Errorf("--asset-ids: %w", err)
	}
	return h.request(ctx, method,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/tags/batch"+suffix,
		map[string]any{"asset_ids": assetIDs, "label": ctx.Flag("label")})
}

func (h *handlers) tagsRename(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodPost,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/tags/rename",
		map[string]string{"old_label": ctx.Flag("old-label"), "new_label": ctx.Flag("new-label")})
}

func (h *handlers) subjects(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodGet, "/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/subjects", nil)
}

func (h *handlers) subjectCreate(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodPost,
		"/api/v1/library/libraries/"+url.PathEscape(ctx.Positional("library-id"))+"/subjects",
		map[string]string{"kind": ctx.Flag("kind"), "label": ctx.Flag("label")})
}

func (h *handlers) subjectMerge(ctx cliapp.RunContext) error {
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/subjects/" + url.PathEscape(ctx.Positional("source-subject-id")) + "/merge"
	return h.request(ctx, http.MethodPost, endpoint, map[string]string{"target_subject_id": ctx.Flag("target-subject-id")})
}

func (h *handlers) subjectSplit(ctx cliapp.RunContext) error {
	assetIDs, err := parseIDList(ctx.Flag("asset-ids"))
	if err != nil {
		return fmt.Errorf("--asset-ids: %w", err)
	}
	if len(assetIDs) == 0 || len(assetIDs) > 200 {
		return fmt.Errorf("--asset-ids must contain 1 to 200 unique photo asset IDs")
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/subjects/" + url.PathEscape(ctx.Positional("source-subject-id")) + "/split"
	return h.request(ctx, http.MethodPost, endpoint, map[string]any{"label": ctx.Flag("label"), "asset_ids": assetIDs})
}

func (h *handlers) subjectAssets(ctx cliapp.RunContext) error {
	values := url.Values{}
	for _, pair := range [][2]string{{"search", "search"}, {"cursor", "cursor"}, {"limit", "limit"}, {"sort", "sort"}, {"min-width", "min_width"}, {"max-width", "max_width"}, {"min-height", "min_height"}, {"max-height", "max_height"}, {"format", "format"}, {"media-type", "media_type"}, {"orientation-state", "orientation_state"}} {
		if value := ctx.Flag(pair[0]); value != "" {
			values.Set(pair[1], value)
		}
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/subjects/" + url.PathEscape(ctx.Positional("subject-id")) + "/assets"
	if encoded := values.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) subjectAssign(ctx cliapp.RunContext) error {
	return h.subjectAssignment(ctx, http.MethodPut)
}
func (h *handlers) subjectRemove(ctx cliapp.RunContext) error {
	return h.subjectAssignment(ctx, http.MethodDelete)
}

func (h *handlers) subjectAssignment(ctx cliapp.RunContext, method string) error {
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/assets/" + url.PathEscape(ctx.Positional("asset-id")) + "/subjects/" + url.PathEscape(ctx.Positional("subject-id"))
	return h.request(ctx, method, endpoint, nil)
}

func (h *handlers) subjectBatchAssign(ctx cliapp.RunContext) error {
	return h.subjectBatch(ctx, "batch")
}
func (h *handlers) subjectBatchRemove(ctx cliapp.RunContext) error {
	return h.subjectBatch(ctx, "batch-remove")
}

func (h *handlers) subjectBatch(ctx cliapp.RunContext, action string) error {
	assetIDs, err := parseIDList(ctx.Flag("asset-ids"))
	if err != nil {
		return fmt.Errorf("--asset-ids: %w", err)
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/subjects/" + url.PathEscape(ctx.Positional("subject-id")) + "/assets/" + action
	return h.request(ctx, http.MethodPost, endpoint, map[string]any{"asset_ids": assetIDs})
}
