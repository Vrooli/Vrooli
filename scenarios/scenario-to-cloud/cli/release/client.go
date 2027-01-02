// Package release provides immutable release commands for the CLI: build a
// revision-pinned release, read one by digest, and verify one.
package release

import (
	"context"
	"time"

	"connectrpc.com/connect"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/releases"
	releasesv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/releases/releasesv1connect"
	"google.golang.org/protobuf/types/known/structpb"

	"scenario-to-cloud/cli/internal/transport"
)

// buildTimeout bounds one release build. A release compiles the native control
// plane and every runtime scenario's Go components, so the CLI's ordinary
// request timeout would cancel a build that is still making progress.
const buildTimeout = 45 * time.Minute

// Client provides access to the immutable release surface.
type Client struct {
	tr transport.Transport
}

// NewClient creates a release client over the shared transport.
func NewClient(tr transport.Transport) *Client {
	return &Client{tr: tr}
}

func (c *Client) service(timeout time.Duration) releasesv1connect.ReleasesServiceClient {
	if timeout <= 0 {
		return releasesv1connect.NewReleasesServiceClient(c.tr.HTTP, c.tr.BaseURL)
	}
	return releasesv1connect.NewReleasesServiceClient(c.tr.Bounded(timeout), c.tr.BaseURL)
}

// BuildRequest is the transport-neutral description of one release build. A
// non-empty SourceCommit makes the build revision-pinned: the server checks out
// that commit in an isolated clone, so the release records a clean source.
type BuildRequest struct {
	Manifest           map[string]any
	ClosureDigest      string
	GOOS               string
	GOARCH             string
	TrustMode          string
	VerifyReproducible bool
	SourceCommit       string
	ScenarioID         string
}

// Build builds (or returns the identical existing) release.
func (c *Client) Build(ctx context.Context, req BuildRequest) (*releasesv1.BuildReleaseResponse, error) {
	message := &releasesv1.BuildReleaseRequest{
		ClosureDigest:      req.ClosureDigest,
		Goos:               req.GOOS,
		Goarch:             req.GOARCH,
		TrustMode:          req.TrustMode,
		VerifyReproducible: req.VerifyReproducible,
		SourceCommit:       req.SourceCommit,
		ScenarioId:         req.ScenarioID,
	}
	// A pinned build resolves its manifest from the immutable checkout, and the
	// server refuses a request that carries one. An absent map must stay an
	// absent field, not an empty Struct.
	if req.Manifest != nil {
		manifest, err := structpb.NewStruct(req.Manifest)
		if err != nil {
			return nil, err
		}
		message.Manifest = manifest
	}
	response, err := c.service(buildTimeout).BuildRelease(ctx, connect.NewRequest(message))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

// Get reads one complete stored release by digest.
func (c *Client) Get(ctx context.Context, digest string) (*releasesv1.GetReleaseResponse, error) {
	response, err := c.service(0).GetRelease(ctx, connect.NewRequest(&releasesv1.GetReleaseRequest{ReleaseDigest: digest}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

// VerifyRequest asks for every cloud-side trust check without writing.
type VerifyRequest struct {
	TrustMode string
	GOOS      string
	GOARCH    string
}

// Verify re-runs every trust and archive check for one stored release.
func (c *Client) Verify(ctx context.Context, digest string, req VerifyRequest) (*releasesv1.VerifyReleaseResponse, error) {
	response, err := c.service(0).VerifyRelease(ctx, connect.NewRequest(&releasesv1.VerifyReleaseRequest{
		ReleaseDigest: digest,
		TrustMode:     req.TrustMode,
		Goos:          req.GOOS,
		Goarch:        req.GOARCH,
	}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}
