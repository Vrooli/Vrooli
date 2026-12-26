package bundles

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"deployment-manager/secrets"
)

type testReader string

func (url testReader) FetchBundleSecrets(ctx context.Context, scenario, tier string) ([]secrets.BundleSecret, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", string(url)+"/api/v1/deployment/secrets/"+scenario+"?tier="+tier, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("plan status %d", res.StatusCode)
	}
	var payload struct {
		Secrets []secrets.BundleSecret `json:"bundle_secrets"`
	}
	err = json.NewDecoder(res.Body).Decode(&payload)
	return payload.Secrets, err
}
