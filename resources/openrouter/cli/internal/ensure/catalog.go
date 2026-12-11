package ensure

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	sharedensure "github.com/vrooli/ai-provider-go/ensure"
	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/vrooli/resources/openrouter/cli/internal/auth"
	"github.com/vrooli/vrooli/resources/openrouter/cli/internal/config"

	resourceenv "github.com/vrooli/vrooli/resources/openrouter/cli/internal/env"
)

// liveCatalogChecker probes the live OpenRouter catalog. It hits /models for
// chat-family endpoints and /images/models for the images endpoint, collecting
// every visible model id. It is best-effort: missing key or any HTTP error is
// returned to Run, which degrades to a warning rather than failing.
type liveCatalogChecker struct {
	httpClient *http.Client
	runtime    resourceenv.Runtime
	resolveKey func(ctx context.Context) (auth.Credentials, error)
}

// NewCatalogChecker builds the production checker, or returns nil when no usable
// API key is configured (so ensure skips the live check cleanly).
func NewCatalogChecker(ctx context.Context) sharedensure.CatalogChecker {
	runtime := resourceenv.Load()
	resolver := auth.NewResolver()
	creds, _ := resolver.Resolve(ctx)
	if !creds.Valid() {
		return nil
	}
	return &liveCatalogChecker{
		httpClient: &http.Client{Timeout: tuning.CredentialServiceTimeout()},
		runtime:    runtime,
		resolveKey: func(ctx context.Context) (auth.Credentials, error) {
			r := auth.NewResolver()
			return r.Resolve(ctx)
		},
	}
}

func (c *liveCatalogChecker) Present(ctx context.Context, endpoint string, models []string) (map[string]bool, error) {
	creds, err := c.resolveKey(ctx)
	if err != nil || !creds.Valid() {
		return nil, fmt.Errorf("no usable OpenRouter API key")
	}
	url := config.ModelsEndpoint(c.runtime.APIBaseURL)
	if endpoint == "images" {
		url = config.ImagesModelsEndpoint(c.runtime.APIBaseURL)
	}
	return sharedensure.ObserveCatalog(ctx, []string{url}, models, func(ctx context.Context, url string) ([]string, error) {
		return c.fetchIDs(ctx, url, creds.APIKey)
	})
}

func (c *liveCatalogChecker) fetchIDs(ctx context.Context, url, apiKey string) ([]string, error) {
	body, err := config.FetchCatalog(ctx, c.httpClient, url, apiKey)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode catalog %s: %w", url, err)
	}
	if parsed.Data == nil {
		return nil, fmt.Errorf("catalog %s has no model data array", url)
	}
	ids := make([]string, 0, len(parsed.Data))
	for _, m := range parsed.Data {
		ids = append(ids, strings.TrimSpace(m.ID))
	}
	return ids, nil
}
