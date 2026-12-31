// Package imagetools is brand-manager's production adapter onto the image-tools
// scenario — the concrete implementation of the generation.ImageBackend seam.
//
// It is the only place brand-manager talks to image-tools, and it does so over
// image-tools' public HTTP/Connect surface (never by importing image-tools' Go
// packages or shelling out to its CLI):
//
//   - Model-backed ops (text_to_image / edit_instruct / background_removal) use
//     the REST multipart submit edge (POST /api/v1/ai/{operation}); the op runs
//     as a durable job, so the client blocks ONCE on JobsService.WaitJob and then
//     downloads the result blob (GET /api/v1/blobs/{ref}). image-tools job ids
//     never escape this package.
//   - Deterministic operations use the synchronous ops edge, which streams
//     the result bytes directly.
//   - Readiness uses ModelsService.ExplainResolution per operation.
//
// image-tools' base URL is resolved at call time via api-core service discovery,
// so the two scenarios stay decoupled from each other's ports.
package imagetools

import (
	"context"
	"net/http"
	"time"

	"brand-manager/internal/generation"

	"github.com/vrooli/api-core/discovery"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
)

// scenarioName is the image-tools scenario id used for service discovery.
const scenarioName = "image-tools"

// image-tools operation names brand-manager drives.
const (
	opTextToImage      = "text_to_image"
	opEditInstruct     = "edit_instruct"
	opBackgroundRemove = "background_removal"
)

// brand operation labels reported by Status (brand-manager vocabulary).
const (
	brandOpGenerate         = "generate"
	brandOpEdit             = "edit"
	brandOpRemoveBackground = "remove_background"
)

// Client implements generation.ImageBackend over image-tools' HTTP surface.
type Client struct {
	httpClient *http.Client
	resolve    func(ctx context.Context) (string, error)
}

var _ generation.ImageBackend = (*Client)(nil)

// NewClient builds the production image-tools client. AI ops can take a while on
// CPU, so the HTTP timeout is generous; the durable job itself is unaffected by
// a client-side timeout once submitted (WaitJob is a fresh request).
func NewClient() *Client {
	return &Client{
		httpClient: &http.Client{Timeout: 2 * time.Hour},
		resolve: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, scenarioName)
		},
	}
}

// NewClientWithResolver injects a base-URL resolver + HTTP client (for tests).
func NewClientWithResolver(resolve func(ctx context.Context) (string, error), httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 2 * time.Hour}
	}
	return &Client{httpClient: httpClient, resolve: resolve}
}

// Generate runs text_to_image.
func (c *Client) Generate(ctx context.Context, req generation.ImageGenerateRequest) (generation.ImageOutput, error) {
	params := &sharedv1.AIParams{
		Prompt:         req.Prompt,
		NegativePrompt: req.NegativePrompt,
		Width:          int32(req.Width),
		Height:         int32(req.Height),
		Seed:           &req.Seed,
		OpenrouterRole: req.OpenRouterRole,
		ModelOverride:  req.ModelOverride,
		AllowByok:      req.AllowBYOK,
		QualityPolicy:  req.QualityPolicy,
		FallbackPolicy: req.FallbackPolicy,
		Priority:       req.Priority,
		AllowReclaim:   &req.AllowReclaim,
	}
	return c.submitAndWait(ctx, opTextToImage, nil, params)
}

// Edit runs edit_instruct over the source image.
func (c *Client) Edit(ctx context.Context, req generation.ImageEditRequest) (generation.ImageOutput, error) {
	params := &sharedv1.AIParams{
		Prompt:         req.Instruction,
		Seed:           &req.Seed,
		OpenrouterRole: req.OpenRouterRole,
		ModelOverride:  req.ModelOverride,
		AllowByok:      req.AllowBYOK,
		QualityPolicy:  req.QualityPolicy,
		FallbackPolicy: req.FallbackPolicy,
		Priority:       req.Priority,
		AllowReclaim:   &req.AllowReclaim,
	}
	return c.submitAndWait(ctx, opEditInstruct, req.Source, params)
}

// RemoveBackground runs background_removal over the source image.
func (c *Client) RemoveBackground(ctx context.Context, req generation.ImageRemoveBackgroundRequest) (generation.ImageOutput, error) {
	// Prefer the default cutout provider. A higher catalog tier can require
	// a separate host executable even when the built-in ONNX backend is ready.
	params := &sharedv1.AIParams{
		QualityPolicy: "fast",
		ModelOverride: req.ModelOverride,
		AllowByok:     req.AllowBYOK,
	}
	return c.submitAndWait(ctx, opBackgroundRemove, req.Source, params)
}
