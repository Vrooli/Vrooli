package library

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/vrooli/cli-core/cliapp"
)

const (
	defaultOrientationReindexLimit = 50
	maxOrientationReindexLimit     = 200
)

type orientationReindexResult struct {
	Processed  int    `json:"processed"`
	Updated    int    `json:"updated"`
	Failed     int    `json:"failed"`
	NextCursor string `json:"next_cursor"`
}

// orientationReindex requests one bounded page at a time, keeping progress
// server-owned and allowing SIGINT/SIGTERM to cancel the active request.
func (h *handlers) orientationReindex(ctx cliapp.RunContext) error {
	limit := defaultOrientationReindexLimit
	if raw := strings.TrimSpace(ctx.Flag("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > maxOrientationReindexLimit {
			return fmt.Errorf("--limit must be an integer from 1 to %d", maxOrientationReindexLimit)
		}
		limit = parsed
	}

	requestCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	client, baseURL := cliapp.NewConnectHTTPClientWithTimeout(h.core, 0)
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/orientation-reindex"

	var totals orientationReindexResult
	cursor := ""
	for {
		page, err := folderImportRequest[orientationReindexResult](requestCtx, client, strings.TrimRight(baseURL, "/"), http.MethodPost, endpoint, map[string]any{
			"limit":  limit,
			"cursor": cursor,
		})
		if err != nil {
			if requestCtx.Err() != nil {
				return fmt.Errorf("orientation reindex interrupted after %d processed, %d updated, %d failed: %w", totals.Processed, totals.Updated, totals.Failed, requestCtx.Err())
			}
			return err
		}
		if page.Processed < 0 || page.Updated < 0 || page.Failed < 0 || page.Updated+page.Failed > page.Processed {
			return fmt.Errorf("photo library returned invalid orientation reindex counts")
		}
		totals.Processed += page.Processed
		totals.Updated += page.Updated
		totals.Failed += page.Failed
		if page.NextCursor == "" {
			break
		}
		if page.NextCursor == cursor {
			return fmt.Errorf("photo library returned a non-advancing orientation reindex cursor after %d processed", totals.Processed)
		}
		cursor = page.NextCursor
	}

	if _, err := fmt.Fprintf(ctx.Stdout(), "Orientation reindex complete: processed=%d updated=%d failed=%d\n", totals.Processed, totals.Updated, totals.Failed); err != nil {
		return err
	}
	if totals.Failed > 0 {
		return fmt.Errorf("orientation reindex completed with %d failed assets", totals.Failed)
	}
	return nil
}
