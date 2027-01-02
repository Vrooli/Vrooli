package secrets

import "context"

type BundleSecret = BundleSecretPlan
type Target = BundleSecretTarget
type Prompt = PromptMetadata

type Client struct{}

func NewClient() *Client { return &Client{} }

func (*Client) FetchBundleSecrets(ctx context.Context, scenario, tier string) ([]BundleSecret, error) {
	m, err := plan(ctx, scenario, tier, nil, true)
	if err != nil {
		return nil, err
	}
	return m.BundleSecrets, nil
}
