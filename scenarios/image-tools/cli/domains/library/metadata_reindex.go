package library

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/cli-core/cliapp"
)

const (
	defaultMetadataReindexLimit = 50
	maxMetadataReindexLimit     = 200
)

type metadataReindexRun struct {
	ID               string `json:"id"`
	LibraryID        string `json:"library_id"`
	Policy           string `json:"policy"`
	Timezone         string `json:"timezone"`
	ExtractorVersion string `json:"extractor_version"`
	ParserVersion    string `json:"parser_version"`
	Status           string `json:"status"`
	Total            int    `json:"total_count"`
	Pending          int    `json:"pending_count"`
	Processing       int    `json:"processing_count"`
	Complete         int    `json:"complete_count"`
	Failed           int    `json:"failed_count"`
}

type metadataReindexItem struct {
	AssetID     string `json:"asset_id"`
	State       string `json:"state"`
	FailureCode string `json:"failure_code,omitempty"`
}

type metadataReindexResponse struct {
	Run        metadataReindexRun `json:"run"`
	Processed  int                `json:"processed"`
	Failed     int                `json:"failed"`
	NextCursor string             `json:"next_cursor"`
}

func metadataReindexLimit(ctx cliapp.RunContext) (int, error) {
	limit := defaultMetadataReindexLimit
	if raw := strings.TrimSpace(ctx.Flag("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > maxMetadataReindexLimit {
			return 0, fmt.Errorf("--limit must be an integer from 1 to %d", maxMetadataReindexLimit)
		}
		limit = parsed
	}
	return limit, nil
}

func metadataReindexEndpoint(libraryID string) string {
	return "/api/v1/library/libraries/" + url.PathEscape(libraryID) + "/metadata-reindex"
}

func (h *handlers) metadataReindex(ctx cliapp.RunContext) error {
	limit, err := metadataReindexLimit(ctx)
	if err != nil {
		return err
	}
	runID := strings.TrimSpace(ctx.Flag("run-id"))
	policy := strings.TrimSpace(ctx.Flag("policy"))
	if runID == "" && policy != "basic" && policy != "descriptive" {
		return fmt.Errorf("starting a backfill requires --policy basic|descriptive")
	}
	if runID != "" && policy != "" {
		return fmt.Errorf("--policy applies only when starting a new run; omit it with --run-id")
	}

	requestCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	client, baseURL := cliapp.NewConnectHTTPClientWithTimeout(h.core, 0)
	base := strings.TrimRight(baseURL, "/")
	collectionURL := metadataReindexEndpoint(ctx.Positional("library-id"))
	if runID == "" {
		created, createErr := folderImportRequest[struct {
			Run metadataReindexRun `json:"run"`
		}](requestCtx, client, base, http.MethodPost, collectionURL, map[string]string{"policy": policy})
		if createErr != nil {
			return createErr
		}
		runID = created.Run.ID
		if runID == "" {
			return fmt.Errorf("photo library created a backfill without a run ID")
		}
	}
	// Keep standard output as one JSON response for automation. The run ID is
	// also repeated in any interruption/error, and stderr makes it visible
	// before a long-running page starts without corrupting the JSON document.
	if _, err := fmt.Fprintf(ctx.Stderr(), "Metadata backfill run ID: %s\n", runID); err != nil {
		return err
	}
	endpoint := collectionURL + "/" + url.PathEscape(runID) + "/process"
	cursor := ""
	for {
		if requestCtx.Err() != nil {
			return fmt.Errorf("metadata backfill interrupted; resume with --run-id %s", runID)
		}
		page, pageErr := folderImportRequest[metadataReindexResponse](requestCtx, client, base, http.MethodPost, endpoint, map[string]any{"limit": limit, "cursor": cursor})
		if pageErr != nil {
			if requestCtx.Err() != nil {
				return fmt.Errorf("metadata backfill run %s interrupted; resume with --run-id %s", runID, runID)
			}
			return fmt.Errorf("metadata backfill run %s could not continue; resume with --run-id %s: %w", runID, runID, pageErr)
		}
		if page.Processed < 0 || page.Failed < 0 || page.Failed > page.Processed || page.Run.ID != runID {
			return fmt.Errorf("metadata backfill run %s received an invalid process response; resume with --run-id %s", runID, runID)
		}
		if page.Run.Status == "cancelled" {
			if err := printMetadataReindexRun(ctx, page.Run); err != nil {
				return err
			}
			return fmt.Errorf("metadata backfill run %s is cancelled", runID)
		}
		if page.NextCursor != "" {
			if page.NextCursor == cursor {
				return fmt.Errorf("metadata backfill run %s returned a non-advancing cursor; resume with --run-id %s", runID, runID)
			}
			cursor = page.NextCursor
			continue
		}
		if page.Run.Pending > 0 || page.Run.Processing > 0 {
			// An interrupted or concurrent worker may still hold a lease. Start
			// from the first page after polling so expired leases are reclaimed.
			cursor = ""
			timer := time.NewTimer(2 * time.Second)
			select {
			case <-requestCtx.Done():
				timer.Stop()
				return fmt.Errorf("metadata backfill run %s interrupted; resume with --run-id %s", runID, runID)
			case <-timer.C:
			}
			continue
		}
		if page.Run.Failed > 0 {
			codes, summaryErr := h.metadataReindexFailureCounts(requestCtx, client, base, collectionURL, runID, limit)
			if summaryErr != nil {
				return fmt.Errorf("metadata backfill run %s finished with %d failed items; failure summary unavailable: %w", runID, page.Run.Failed, summaryErr)
			}
			if err := printJSON(ctx, map[string]any{"run": page.Run, "failure_codes": orderedMetadataFailureCounts(codes)}); err != nil {
				return err
			}
			return fmt.Errorf("metadata backfill run %s completed with %d failed items", runID, page.Run.Failed)
		}
		return printMetadataReindexRun(ctx, page.Run)
	}
}

func (h *handlers) metadataReindexes(ctx cliapp.RunContext) error {
	limit, err := metadataReindexLimit(ctx)
	if err != nil {
		return err
	}
	values := url.Values{"limit": []string{strconv.Itoa(limit)}}
	if cursor := ctx.Flag("cursor"); cursor != "" {
		values.Set("cursor", cursor)
	}
	return h.request(ctx, http.MethodGet, metadataReindexEndpoint(ctx.Positional("library-id"))+"?"+values.Encode(), nil)
}

func (h *handlers) metadataReindexShow(ctx cliapp.RunContext) error {
	endpoint := metadataReindexEndpoint(ctx.Positional("library-id")) + "/" + url.PathEscape(ctx.Positional("run-id"))
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) metadataReindexItems(ctx cliapp.RunContext) error {
	limit, err := metadataReindexLimit(ctx)
	if err != nil {
		return err
	}
	state := strings.TrimSpace(ctx.Flag("state"))
	if state != "" && state != "pending" && state != "processing" && state != "complete" && state != "failed" {
		return fmt.Errorf("--state must be pending, processing, complete, or failed")
	}
	values := url.Values{"limit": []string{strconv.Itoa(limit)}}
	if cursor := ctx.Flag("cursor"); cursor != "" {
		values.Set("cursor", cursor)
	}
	if state != "" {
		values.Set("state", state)
	}
	endpoint := metadataReindexEndpoint(ctx.Positional("library-id")) + "/" + url.PathEscape(ctx.Positional("run-id")) + "/items?" + values.Encode()
	data, err := h.requestBytes(http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	var page struct {
		Items      []metadataReindexItem `json:"items"`
		NextCursor string                `json:"next_cursor"`
	}
	if err := json.Unmarshal(data, &page); err != nil {
		return fmt.Errorf("decode metadata backfill items: %w", err)
	}
	return printJSON(ctx, map[string]any{"items": page.Items, "next_cursor": page.NextCursor})
}

func (h *handlers) metadataReindexAction(ctx cliapp.RunContext, action string) error {
	endpoint := metadataReindexEndpoint(ctx.Positional("library-id")) + "/" + url.PathEscape(ctx.Positional("run-id")) + "/" + action
	return h.request(ctx, http.MethodPost, endpoint, map[string]any{})
}

func (h *handlers) metadataReindexRetry(ctx cliapp.RunContext) error {
	return h.metadataReindexAction(ctx, "retry")
}

func (h *handlers) metadataReindexCancel(ctx cliapp.RunContext) error {
	return h.metadataReindexAction(ctx, "cancel")
}

func (h *handlers) metadataReindexFailureCounts(ctx context.Context, client folderImportHTTPClient, base, collectionURL, runID string, limit int) (map[string]int, error) {
	counts := make(map[string]int)
	cursor := ""
	for {
		values := url.Values{"limit": []string{strconv.Itoa(limit)}}
		if cursor != "" {
			values.Set("cursor", cursor)
		}
		endpoint := collectionURL + "/" + url.PathEscape(runID) + "/items?" + values.Encode()
		page, err := folderImportRequest[struct {
			Items      []metadataReindexItem `json:"items"`
			NextCursor string                `json:"next_cursor"`
		}](ctx, client, base, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		for _, item := range page.Items {
			if item.State == "failed" {
				code := item.FailureCode
				if code == "" {
					code = "unknown"
				}
				counts[code]++
			}
		}
		if page.NextCursor == "" {
			return counts, nil
		}
		if page.NextCursor == cursor {
			return nil, fmt.Errorf("non-advancing item cursor")
		}
		cursor = page.NextCursor
	}
}

func printMetadataReindexRun(ctx cliapp.RunContext, run metadataReindexRun) error {
	return printJSON(ctx, map[string]any{"run": run})
}

func orderedMetadataFailureCounts(counts map[string]int) []map[string]any {
	codes := make([]string, 0, len(counts))
	for code := range counts {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	ordered := make([]map[string]any, 0, len(codes))
	for _, code := range codes {
		ordered = append(ordered, map[string]any{"code": code, "count": counts[code]})
	}
	return ordered
}

func printJSON(ctx cliapp.RunContext, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(ctx.Stdout(), string(data))
	return err
}
