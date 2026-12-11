package api

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"browser-automation-studio/cli/internal/appctx"
	"github.com/vrooli/cli-core/cliutil"
)

func Do(ctx *appctx.Context, method, path string, query url.Values, body []byte, headers map[string]string) (int, []byte, error) {
	if ctx == nil || ctx.Core == nil {
		return 0, nil, fmt.Errorf("missing app context")
	}
	base := strings.TrimRight(strings.TrimSpace(ctx.Core.APIRootBase()), "/")
	if base == "" {
		return 0, nil, fmt.Errorf("api base URL is empty")
	}

	endpoint := base + ctx.Core.APIPath(path)
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	var reader io.Reader
	if len(body) > 0 {
		reader = bytes.NewReader(body)
	}

	req, err := http.NewRequest(method, endpoint, reader)
	if err != nil {
		return 0, nil, fmt.Errorf("create request: %w", err)
	}

	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	// Identify this request as coming from the CLI for client source restrictions
	req.Header.Set("X-Client-Source", "cli")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	if token := strings.TrimSpace(ctx.Token()); token != "" {
		req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", token))
	}

	timeout := ctx.Core.HTTPClient.Timeout()
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	client := &http.Client{Timeout: timeout}
	if len(req.Header.Values(cliutil.HeaderWorkspaceTargetCredential)) > 0 {
		if err := cliutil.ValidateWorkspaceTargetRequest(req); err != nil {
			return 0, nil, err
		}
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("read response: %w", err)
	}

	return resp.StatusCode, data, nil
}
