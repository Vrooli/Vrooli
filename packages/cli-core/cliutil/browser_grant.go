package cliutil

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ResolveBrowserGrant asks the run owner for the current signed identity's
// browser receipt. Never persist the result or accept a caller-selected run.
func ResolveBrowserGrant(ctx context.Context, token string) (string, error) {
	if strings.TrimSpace(token) == "" || IsWorkspaceTargetCredential(token) {
		return "", errors.New("browser access requires a signed agent identity")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	base, err := ResolveScenarioAPIBaseURL(ctx, ScenarioAPIBaseOptions{Target: "agent-manager"})
	if err != nil {
		return "", fmt.Errorf("locate Agent Manager for browser access: %w", err)
	}
	return readBrowserGrant(ctx, base, token)
}

func readBrowserGrant(ctx context.Context, base, token string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/browser/resolve-context", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set(HeaderAgentIdentityToken, token)
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("request browser access from Agent Manager: %w", err)
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusForbidden:
		return "", errors.New("Agent Manager denied browser access for this run (HTTP 403). Check its browser and network policy. Personal tabs require separate sharing in Web Console")
	case http.StatusUnauthorized:
		return "", errors.New("Agent Manager could not verify this session (HTTP 401). Check the agent identity broker")
	default:
		return "", fmt.Errorf("Agent Manager browser context unavailable (HTTP %d)", res.StatusCode)
	}
	var result struct {
		Receipt string `json:"grant_receipt"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 128<<10)).Decode(&result) != nil || result.Receipt == "" || strings.ContainsAny(result.Receipt, " \r\n\t") {
		return "", errors.New("Agent Manager returned no usable browser receipt")
	}
	return result.Receipt, nil
}
