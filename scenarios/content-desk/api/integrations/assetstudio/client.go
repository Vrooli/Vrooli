// Package assetstudio is Content Desk's metadata-only Asset Studio boundary.
package assetstudio

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"content-desk/internal/artifacts"
	"github.com/vrooli/api-core/discovery"
	studio "github.com/vrooli/vrooli/packages/proto/gen/go/asset-studio/v1/studio"
	studioconnect "github.com/vrooli/vrooli/packages/proto/gen/go/asset-studio/v1/studio/studio_v1connect"
)

const scenarioID = "asset-studio"

type Reference struct {
	ID, AltText, Status string
	Pin                 artifacts.AssetPin
}
type Resolver interface {
	ResolveReleasedAsset(context.Context, string) (Reference, error)
	ResolveCandidate(context.Context, string) (Reference, error)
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
	return &Client{resolver: resolver, http: &http.Client{Timeout: 15 * time.Second}}
}

func (c *Client) ResolveReleasedAsset(ctx context.Context, id string) (Reference, error) {
	return c.resolve(ctx, id, true)
}
func (c *Client) ResolveCandidate(ctx context.Context, id string) (Reference, error) {
	return c.resolve(ctx, id, false)
}
func (c *Client) resolve(ctx context.Context, id string, released bool) (Reference, error) {
	if id == "" {
		return Reference{}, fmt.Errorf("asset id is required")
	}
	if c == nil || c.resolver == nil || c.http == nil {
		return Reference{}, fmt.Errorf("asset studio integration is not configured")
	}
	call, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	base, err := c.resolver.ResolveScenarioURLDefault(call, scenarioID)
	if err != nil {
		return Reference{}, fmt.Errorf("resolve asset studio: %w", err)
	}
	client := studioconnect.NewStudioServiceClient(c.http, strings.TrimRight(base, "/"))
	var a *studio.AssetReference
	if released {
		res, err := client.GetReleasedAssetReference(call, connect.NewRequest(&studio.GetReleasedAssetReferenceRequest{AssetId: id}))
		if err != nil {
			return Reference{}, fmt.Errorf("get released asset reference: %w", err)
		}
		a = res.Msg.GetAsset()
	} else {
		res, err := client.GetAssetCandidate(call, connect.NewRequest(&studio.GetAssetCandidateRequest{AssetId: id}))
		if err != nil {
			return Reference{}, fmt.Errorf("get asset candidate: %w", err)
		}
		a = res.Msg.GetAsset()
	}
	if a.GetId() != id {
		return Reference{}, fmt.Errorf("asset studio returned a mismatched asset")
	}
	validDimensions := a.Width > 0 && a.Height > 0
	if a.MediaType == "text/vtt" {
		validDimensions = a.Width == 0 && a.Height == 0
	}
	if digest, err := hex.DecodeString(a.ContentSha256); err != nil || len(digest) != 32 || a.ByteLength <= 0 || a.MediaType == "" || !validDimensions {
		return Reference{}, fmt.Errorf("asset has no verified digest, length, type or dimensions")
	}
	if released && (a.Status != "released" || a.ReleaseVersion == "" || a.RightsRef == "" || a.Disclosure == "") {
		return Reference{}, fmt.Errorf("asset is missing release, rights or disclosure evidence")
	}
	if a.Status != "released" && a.Status != "in_review" {
		return Reference{}, fmt.Errorf("select a candidate in Asset Studio first")
	}
	return Reference{ID: id, AltText: a.AltText, Status: a.Status, Pin: artifacts.AssetPin{ContentSHA256: a.ContentSha256, ByteLength: a.ByteLength, ReleaseVersion: a.ReleaseVersion, RightsRef: a.RightsRef, Disclosure: a.Disclosure, MediaType: a.MediaType, Width: a.Width, Height: a.Height, ProducingScenario: a.ProducingScenario, ProducerVersion: a.ProducerVersion, AIGenerated: a.AiGenerated}}, nil
}
