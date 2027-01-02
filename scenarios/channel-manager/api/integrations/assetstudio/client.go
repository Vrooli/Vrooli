// Package assetstudio searches and verifies released media metadata.
// Artifact bytes and storage keys stay in Asset Studio.
package assetstudio

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	searchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/asset-studio/v1/search"
	searchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/asset-studio/v1/search/search_v1connect"
	studiov1 "github.com/vrooli/vrooli/packages/proto/gen/go/asset-studio/v1/studio"
	studioconnect "github.com/vrooli/vrooli/packages/proto/gen/go/asset-studio/v1/studio/studio_v1connect"
)

const scenarioID = "asset-studio"

type Reference struct {
	ProducingScenario string `json:"producingScenario,omitempty"`
	ProducerVersion   string `json:"producerVersion,omitempty"`
	ID                string `json:"id"`
	Alt               string `json:"alt"`
	Disclosure        string `json:"disclosure"`
	MediaType         string `json:"mediaType"`
	AI                bool   `json:"ai"`
	ContentSHA256     string `json:"contentSha256,omitempty"`
	ByteLength        int64  `json:"byteLength,omitempty"`
	ReleaseVersion    string `json:"releaseVersion,omitempty"`
	RightsRef         string `json:"-"`
	Width             int    `json:"width,omitempty"`
	Height            int    `json:"height,omitempty"`
}

func (c *Client) SearchReleased(ctx context.Context, query string) ([]Reference, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	base, err := c.resolver.ResolveScenarioURLDefault(ctx, scenarioID)
	if err != nil {
		return nil, err
	}
	resp, err := searchconnect.NewSearchServiceClient(c.http, strings.TrimRight(base, "/")).Search(ctx, connect.NewRequest(&searchv1.SearchRequest{Query: query, Limit: 50}))
	if err != nil {
		return nil, err
	}
	results := []Reference{}
	for _, r := range resp.Msg.Results {
		if r.Kind == "released-asset" && r.Id != "" {
			results = append(results, Reference{ID: r.Id, Alt: r.Title})
		}
	}
	return results, nil
}

// Resolver is deliberately small so the release boundary remains testable and
// fails closed if provenance cannot be confirmed.
type Resolver interface {
	ResolveReleasedAsset(context.Context, string) (Reference, error)
}

type URLResolver interface {
	ResolveScenarioURLDefault(context.Context, string) (string, error)
}
type Client struct {
	resolver URLResolver
	http     *http.Client
}

func NewClient() *Client {
	return NewClientWithResolver(discovery.NewResolver(discovery.ResolverConfig{}))
}
func NewClientWithResolver(resolver URLResolver) *Client {
	return &Client{resolver: resolver, http: &http.Client{Timeout: 10 * time.Second}}
}

func (c *Client) ResolveReleasedAsset(ctx context.Context, assetID string) (Reference, error) {
	if assetID == "" {
		return Reference{}, fmt.Errorf("asset id is required")
	}
	if c == nil || c.resolver == nil || c.http == nil {
		return Reference{}, fmt.Errorf("asset studio integration is not configured")
	}
	callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	baseURL, err := c.resolver.ResolveScenarioURLDefault(callCtx, scenarioID)
	if err != nil {
		return Reference{}, fmt.Errorf("resolve asset studio: %w", err)
	}
	response, err := studioconnect.NewStudioServiceClient(c.http, strings.TrimRight(baseURL, "/")).GetReleasedAssetReference(callCtx, connect.NewRequest(&studiov1.GetReleasedAssetReferenceRequest{AssetId: assetID}))
	if err != nil {
		return Reference{}, fmt.Errorf("get released asset reference: %w", err)
	}
	if response == nil || response.Msg == nil || response.Msg.Asset == nil || response.Msg.Asset.Id == "" {
		return Reference{}, fmt.Errorf("asset studio returned no released asset reference")
	}
	a := response.Msg.Asset
	if a.Id != assetID || a.Status != "released" {
		return Reference{}, fmt.Errorf("release identity or status changed")
	}
	return Reference{ID: a.Id, ProducingScenario: a.ProducingScenario, ProducerVersion: a.ProducerVersion, Alt: a.AltText, Disclosure: a.Disclosure, MediaType: a.MediaType, AI: a.AiGenerated, ContentSHA256: a.ContentSha256, ByteLength: a.ByteLength, ReleaseVersion: a.ReleaseVersion, RightsRef: a.RightsRef, Width: int(a.Width), Height: int(a.Height)}, nil
}
