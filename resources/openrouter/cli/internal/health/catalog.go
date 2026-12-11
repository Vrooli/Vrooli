package health

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/vrooli/vrooli/resources/openrouter/cli/internal/auth"
	resourceenv "github.com/vrooli/vrooli/resources/openrouter/cli/internal/env"
)

// fetchModelEndpointData owns the shared OpenRouter transport and envelope
// handling. The returned data stays raw because spend authorization and image
// bounding intentionally apply different pricing and endpoint policies.
func fetchModelEndpointData(ctx context.Context, client HTTPClient, runtime resourceenv.Runtime, creds auth.Credentials, author, model string) (json.RawMessage, error) {
	endpoint := strings.TrimRight(runtime.APIBaseURL, "/") + "/models/" + url.PathEscape(author) + "/" + url.PathEscape(model) + "/endpoints"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+creds.APIKey)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("resolve current OpenRouter endpoint metadata: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("current OpenRouter endpoint metadata unavailable: HTTP %d", resp.StatusCode)
	}
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		return nil, fmt.Errorf("decode current endpoint metadata: %w", err)
	}
	return envelope.Data, nil
}
