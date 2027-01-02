package agentaccess

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"

	"device-control/cli/browser/internal/appctx"

	"github.com/vrooli/api-core/browserinteraction"
)

// streamBrowserEvents opens the managed session's SSE observation stream and
// prints each data event as JSON until the session closes or the operator
// interrupts it. The rollout headers authenticate the agent context before the
// broker authorizes one observe admission.
func streamBrowserEvents(ctx *appctx.Context, sessionID string, query url.Values, headers map[string]string, out io.Writer) error {
	watchCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	base := strings.TrimRight(strings.TrimSpace(ctx.Core.APIRootBase()), "/")
	if base == "" {
		return fmt.Errorf("api base URL is empty")
	}
	endpoint := base + ctx.Core.APIPath("/browser/sessions/"+url.PathEscape(sessionID)+"/observations/stream") + "?" + query.Encode()
	req, err := http.NewRequestWithContext(watchCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("create observation stream request: %w", err)
	}
	req.Header.Set("X-Client-Source", "cli")
	req.Header.Set("Accept", "text/event-stream")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	if token := strings.TrimSpace(ctx.Token()); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := (&http.Client{Transport: ctx.Core.HTTPClient.Transport()}).Do(req)
	if err != nil {
		return fmt.Errorf("open observation stream: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		payload, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return browserinteraction.ResponseError(resp.StatusCode, payload)
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 1<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "data:") {
			_, _ = fmt.Fprintln(out, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	if err := scanner.Err(); err != nil && watchCtx.Err() == nil {
		return fmt.Errorf("read observation stream: %w", err)
	}
	return nil
}
