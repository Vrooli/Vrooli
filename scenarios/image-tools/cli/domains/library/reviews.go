package library

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
)

func (h *handlers) categories(ctx cliapp.RunContext) error {
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/assets/" + url.PathEscape(ctx.Positional("asset-id")) + "/categories/suggestions"
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) review(ctx cliapp.RunContext) error {
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/assets/" + url.PathEscape(ctx.Positional("asset-id")) + "/review"
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) reviewSave(ctx cliapp.RunContext) error {
	rating, err := strconv.Atoi(ctx.Flag("rating"))
	if err != nil || rating < 0 || rating > 5 {
		return fmt.Errorf("--rating must be an integer from 0 to 5")
	}
	favorite, err := strconv.ParseBool(ctx.Flag("favorite"))
	if err != nil {
		return fmt.Errorf("--favorite must be true or false")
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/assets/" + url.PathEscape(ctx.Positional("asset-id")) + "/review"
	return h.request(ctx, http.MethodPut, endpoint, map[string]any{
		"rating": rating, "favorite": favorite, "review_state": ctx.Flag("state"), "note": ctx.Flag("note"),
	})
}

func (h *handlers) reviewBatch(ctx cliapp.RunContext) error {
	rating, err := strconv.Atoi(ctx.Flag("rating"))
	if err != nil || rating < 0 || rating > 5 {
		return fmt.Errorf("--rating must be an integer from 0 to 5")
	}
	favorite, err := strconv.ParseBool(ctx.Flag("favorite"))
	if err != nil {
		return fmt.Errorf("--favorite must be true or false")
	}
	assetIDs := splitUniqueAssetIDs(ctx.Flag("asset-ids"))
	if len(assetIDs) == 0 || len(assetIDs) > 200 {
		return fmt.Errorf("--asset-ids must contain 1 to 200 unique photo asset IDs")
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/assets/review/batch"
	return h.request(ctx, http.MethodPost, endpoint, map[string]any{
		"asset_ids": assetIDs, "rating": rating, "favorite": favorite,
		"review_state": ctx.Flag("state"), "note": ctx.Flag("note"),
	})
}

func splitUniqueAssetIDs(value string) []string {
	parts := strings.Split(value, ",")
	seen := make(map[string]struct{}, len(parts))
	ids := make([]string, 0, len(parts))
	for _, part := range parts {
		id := strings.TrimSpace(part)
		if id == "" {
			return nil
		}
		if _, ok := seen[id]; ok {
			return nil
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}

func (h *handlers) categoryReview(ctx cliapp.RunContext) error {
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/assets/" + url.PathEscape(ctx.Positional("asset-id")) + "/categories/suggestions/" + url.PathEscape(ctx.Positional("suggestion-id"))
	return h.request(ctx, http.MethodPatch, endpoint, map[string]string{"review_state": ctx.Flag("state")})
}

func (h *handlers) categoryOverride(ctx cliapp.RunContext) error {
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/assets/" + url.PathEscape(ctx.Positional("asset-id")) + "/categories/override"
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) categoryOverrideSet(ctx cliapp.RunContext) error {
	value := strings.TrimSpace(ctx.Flag("categories"))
	categories := []string{}
	if value != "" {
		for _, category := range strings.Split(value, ",") {
			category = strings.TrimSpace(category)
			if category == "" {
				return fmt.Errorf("--categories must be comma-separated category names without empty entries")
			}
			categories = append(categories, category)
		}
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/assets/" + url.PathEscape(ctx.Positional("asset-id")) + "/categories/override"
	return h.request(ctx, http.MethodPut, endpoint, map[string][]string{"categories": categories})
}

func (h *handlers) categoryOverrideClear(ctx cliapp.RunContext) error {
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) +
		"/assets/" + url.PathEscape(ctx.Positional("asset-id")) + "/categories/override"
	return h.request(ctx, http.MethodDelete, endpoint, nil)
}

func (h *handlers) categoryOverrideBatchSet(ctx cliapp.RunContext) error {
	assetIDs := splitUniqueAssetIDs(ctx.Flag("asset-ids"))
	if len(assetIDs) == 0 || len(assetIDs) > 200 {
		return fmt.Errorf("--asset-ids must contain 1 to 200 unique photo asset IDs")
	}
	value := strings.TrimSpace(ctx.Flag("categories"))
	categories := []string{}
	if value != "" {
		for _, category := range strings.Split(value, ",") {
			category = strings.TrimSpace(category)
			if category == "" {
				return fmt.Errorf("--categories must be comma-separated category names without empty entries")
			}
			categories = append(categories, category)
		}
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/assets/categories/override/batch"
	return h.request(ctx, http.MethodPut, endpoint, map[string]any{"asset_ids": assetIDs, "categories": categories})
}

func (h *handlers) categoryOverrideBatchClear(ctx cliapp.RunContext) error {
	assetIDs := splitUniqueAssetIDs(ctx.Flag("asset-ids"))
	if len(assetIDs) == 0 || len(assetIDs) > 200 {
		return fmt.Errorf("--asset-ids must contain 1 to 200 unique photo asset IDs")
	}
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/assets/categories/override/batch-clear"
	return h.request(ctx, http.MethodPost, endpoint, map[string][]string{"asset_ids": assetIDs})
}

func (h *handlers) categorySuggest(ctx cliapp.RunContext) error {
	client, baseURL := cliapp.NewConnectHTTPClientWithTimeout(h.core, 0)
	return suggestCategories(context.Background(), client, baseURL, ctx.Positional("library-id"), ctx.Positional("asset-id"), ctx.Flag("operation-id"))
}
