package control

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts"
	artifactsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts/artifacts_v1connect"
)

// artifactRefScheme prefixes a Bridge produced-artifact reference, which encodes
// the run and the artifact name: bridge://run/<run_id>/<name>.
const artifactRefScheme = "bridge://run/"

// FleetArtifact is one bounded artifact produced by a dispatched run. Its bytes
// are returned to the operator; they are never retained by this service.
type FleetArtifact struct {
	RunID     string `json:"run_id"`
	Name      string `json:"name"`
	MediaType string `json:"media_type"`
	Ref       string `json:"artifact_ref"`
	Data      []byte `json:"-"`
}

// ErrFleetArtifactsUnavailable means no Bridge artifact client is configured,
// so a produced artifact's bytes cannot be fetched.
var ErrFleetArtifactsUnavailable = errors.New("fleet artifact fetch is unavailable")

// FetchFleetArtifact fetches the bytes a dispatched run produced, from the ref
// the run returned (bridge://run/<run_id>/<name>). It closes the capture loop: a
// frame a remote run captured is returned as bytes rather than a dangling
// reference. A fetch with no Bridge artifact client configured is refused.
func (s *Service) FetchFleetArtifact(ctx context.Context, ref string) (FleetArtifact, error) {
	if s == nil || s.artifacts == nil {
		return FleetArtifact{}, ErrFleetArtifactsUnavailable
	}
	runID, name, err := parseArtifactRef(ref)
	if err != nil {
		return FleetArtifact{}, err
	}
	return s.artifacts.Fetch(ctx, runID, name)
}

// BridgeArtifacts fetches the bytes a dispatched run produced. The node uploads
// a produced artifact to Bridge under its run; Bridge is the fetch seam, so a
// captured frame comes back as bytes rather than a dangling reference.
type BridgeArtifacts interface {
	Fetch(ctx context.Context, runID, name string) (FleetArtifact, error)
}

// NewBridgeArtifacts constructs the owner-authenticated Bridge artifact client.
func NewBridgeArtifacts(httpClient *http.Client, resolveURL func(context.Context, string) (string, error), credentials BridgeCredentialConfig) BridgeArtifacts {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	if resolveURL == nil {
		resolveURL = discovery.ResolveScenarioURLDefault
	}
	return &lazyBridgeArtifacts{
		httpClient: &ownerSessionHTTPClient{
			base: httpClient,
			resolveCredential: func(ctx context.Context) (string, string, error) {
				return resolveBridgeOwnerCredential(ctx, credentials)
			},
		},
		resolveURL: resolveURL,
	}
}

type lazyBridgeArtifacts struct {
	httpClient connect.HTTPClient
	resolveURL func(context.Context, string) (string, error)
}

func (l *lazyBridgeArtifacts) Fetch(ctx context.Context, runID, name string) (FleetArtifact, error) {
	runID = strings.TrimSpace(runID)
	name = strings.TrimSpace(name)
	if runID == "" || name == "" {
		return FleetArtifact{}, fmt.Errorf("a run id and artifact name are required")
	}
	base, err := l.resolveURL(ctx, "vrooli-bridge")
	if err != nil {
		return FleetArtifact{}, err
	}
	client := artifactsconnect.NewArtifactsServiceClient(l.httpClient, strings.TrimRight(base, "/"))
	resp, err := client.GetRunArtifact(ctx, connect.NewRequest(&artifactsv1.GetRunArtifactRequest{RunId: runID, Name: name}))
	if err != nil {
		return FleetArtifact{}, fmt.Errorf("fetch bridge run artifact %q: %w", name, err)
	}
	artifact := resp.Msg
	if artifact == nil {
		return FleetArtifact{}, fmt.Errorf("bridge returned no artifact for run %q name %q", runID, name)
	}
	return FleetArtifact{
		RunID:     artifact.GetRunId(),
		Name:      artifact.GetName(),
		MediaType: artifact.GetMediaType(),
		Ref:       artifact.GetArtifactRef(),
		Data:      artifact.GetData(),
	}, nil
}

// parseArtifactRef splits a Bridge produced-artifact reference
// (bridge://run/<run_id>/<name>) into its run id and artifact name.
func parseArtifactRef(ref string) (string, string, error) {
	ref = strings.TrimSpace(ref)
	if !strings.HasPrefix(ref, artifactRefScheme) {
		return "", "", fmt.Errorf("artifact reference %q is not a bridge run artifact", ref)
	}
	rest := strings.TrimPrefix(ref, artifactRefScheme)
	runID, name, ok := strings.Cut(rest, "/")
	if !ok || strings.TrimSpace(runID) == "" || strings.TrimSpace(name) == "" || strings.Contains(name, "/") {
		return "", "", fmt.Errorf("artifact reference %q is malformed", ref)
	}
	return runID, name, nil
}
