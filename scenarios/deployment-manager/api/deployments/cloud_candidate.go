package deployments

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	s2creleasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/releases"
	s2creleasesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/releases/releasesv1connect"
)

// Honor the current operator for interactive release inspections. Background
// catalog reads use the service identity. Agent proofs are build-only.
func (c *HTTPCloudHealthClient) releaseClient(ctx context.Context, build bool) (s2creleasesconnect.ReleasesServiceClient, error) {
	baseURL, err := c.baseURLFor(ctx)
	if err != nil {
		return nil, err
	}
	httpClient := c.httpClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	if operator, ok := cloudOperatorClient(ctx, baseURL, httpClient); ok {
		if build {
			operator.Timeout = 10 * time.Minute
		}
		return s2creleasesconnect.NewReleasesServiceClient(operator, baseURL), nil
	}
	if build {
		if provenance.ForwardedIdentityToken(ctx) != "" {
			return s2creleasesconnect.NewReleasesServiceClient(candidateBuildHTTPClient(ctx, baseURL, httpClient), baseURL), nil
		}
	}
	options, err := c.scenarioToCloudClientOptions(ctx)
	if err != nil {
		return nil, err
	}
	return s2creleasesconnect.NewReleasesServiceClient(httpClient, baseURL, options...), nil
}

func (candidate CloudImmutableCandidate) matchesCleanSource(commit string) bool {
	return candidate.Complete && candidate.SourceCommit == commit && strings.TrimSpace(candidate.ReleaseDigest) != ""
}

func (candidate CloudImmutableCandidate) matchesBuild(request CloudImmutableCandidateBuildRequest) bool {
	return candidate.matchesCleanSource(request.SourceCommit) && candidate.SourceSnapshot == "pinned-git-commit" &&
		candidate.ScenarioID == request.ScenarioID && candidate.GOOS == request.GOOS && candidate.GOARCH == request.GOARCH
}

func (request CloudImmutableCandidateBuildRequest) complete() bool {
	return cloudFieldsPresent(request.SourceCommit, request.ScenarioID, request.GOOS, request.GOARCH)
}

// ListCleanCandidates asks S2C to filter its release-owner catalog by exact
// source provenance. The result is deliberately only a safe review projection;
// no filesystem paths or secrets cross this boundary.
func (c *HTTPCloudHealthClient) ListCleanCandidates(ctx context.Context, sourceCommit string) ([]CloudImmutableCandidate, error) {
	sourceCommit = strings.TrimSpace(sourceCommit)
	if sourceCommit == "" {
		return nil, errors.New("source commit is required")
	}
	client, err := c.releaseClient(ctx, false)
	if err != nil {
		return nil, err
	}
	pageToken := ""
	result := make([]CloudImmutableCandidate, 0)
	seenDigests := make(map[string]struct{})
	seenPageTokens := make(map[string]struct{})
	for {
		response, err := client.ListReleases(ctx, connect.NewRequest(&s2creleasesv1.ListReleasesRequest{PageSize: 100, PageToken: pageToken, SourceCommit: sourceCommit, RequireCleanSource: true}))
		if err != nil {
			return nil, fmt.Errorf("list S2C immutable releases: %w", err)
		}
		if response.Msg.GetSchemaVersion() != "1" {
			return nil, errors.New("S2C immutable release list is incomplete")
		}
		result = appendCleanCandidates(result, seenDigests, sourceCommit, response.Msg.GetReleases())
		pageToken = response.Msg.GetNextPageToken()
		if pageToken == "" {
			break
		}
		if _, repeated := seenPageTokens[pageToken]; repeated {
			return nil, errors.New("S2C immutable release listing repeated a page token")
		}
		seenPageTokens[pageToken] = struct{}{}
	}
	return result, nil
}

// Fail closed on owner filter mismatches and deduplicate across pages.
func appendCleanCandidates(result []CloudImmutableCandidate, seen map[string]struct{}, commit string, releases []*s2creleasesv1.ReleaseCandidate) []CloudImmutableCandidate {
	for _, release := range releases {
		candidate := CloudImmutableCandidate{
			ScenarioID: release.GetScenarioId(), SourceSnapshot: release.GetSourceSnapshot(), ReleaseDigest: release.GetReleaseDigest(),
			SourceCommit: release.GetSourceCommit(), Complete: release.GetComplete(), BuiltAt: release.GetBuiltAt(),
			BundleSHA256: release.GetBundleSha256(), GOOS: release.GetGoos(), GOARCH: release.GetGoarch(),
		}
		if release.GetSourceDirty() || !candidate.matchesCleanSource(commit) {
			continue
		}
		if _, duplicate := seen[candidate.ReleaseDigest]; duplicate {
			continue
		}
		seen[candidate.ReleaseDigest] = struct{}{}
		result = append(result, candidate)
	}
	return result
}

// BuildCandidateRelease asks S2C to materialize an immutable release from one
// exact clean source commit. S2C owns source cloning, manifest resolution,
// closure derivation, bundle creation, and provenance.
func (c *HTTPCloudHealthClient) BuildCandidateRelease(ctx context.Context, request CloudImmutableCandidateBuildRequest) (CloudImmutableCandidate, error) {
	request.SourceCommit = strings.TrimSpace(request.SourceCommit)
	request.ScenarioID = strings.TrimSpace(request.ScenarioID)
	request.GOOS = strings.TrimSpace(request.GOOS)
	request.GOARCH = strings.TrimSpace(request.GOARCH)
	if !request.complete() {
		return CloudImmutableCandidate{}, errors.New("source commit, scenario, and native CLI platform are required")
	}
	client, err := c.releaseClient(ctx, true)
	if err != nil {
		return CloudImmutableCandidate{}, err
	}
	return c.buildAndVerifyCandidate(ctx, client, request)
}

func (c *HTTPCloudHealthClient) buildAndVerifyCandidate(ctx context.Context, client s2creleasesconnect.ReleasesServiceClient, request CloudImmutableCandidateBuildRequest) (CloudImmutableCandidate, error) {
	built, err := client.BuildRelease(ctx, connect.NewRequest(&s2creleasesv1.BuildReleaseRequest{
		SourceCommit: request.SourceCommit, ScenarioId: request.ScenarioID, Goos: request.GOOS, Goarch: request.GOARCH,
	}))
	if err != nil {
		return CloudImmutableCandidate{}, fmt.Errorf("build S2C release from pinned candidate source: %w", err)
	}
	if built.Msg.GetSchemaVersion() != "1" || built.Msg.GetRelease() == nil {
		return CloudImmutableCandidate{}, errors.New("S2C pinned release build returned an incomplete response")
	}
	release := built.Msg.GetRelease()
	inputs := release.GetInputs()
	source := inputs.GetSource()
	manifest := release.GetManifest()
	candidate := CloudImmutableCandidate{
		ScenarioID: inputs.GetScenarioId(), SourceSnapshot: source.GetSnapshot(), ReleaseDigest: release.GetReleaseDigest(),
		SourceCommit: source.GetCommit(), Complete: release.GetComplete(), BuiltAt: inputs.GetBuiltAt(),
		BundleSHA256: manifest.GetBundleSha256(), GOOS: manifest.GetNativeCli().GetGoos(), GOARCH: manifest.GetNativeCli().GetGoarch(),
	}
	if source.GetDirty() || !candidate.matchesBuild(request) {
		return CloudImmutableCandidate{}, errors.New("S2C pinned release does not match the requested clean source and native CLI platform")
	}
	verified, err := client.VerifyRelease(ctx, connect.NewRequest(&s2creleasesv1.VerifyReleaseRequest{
		ReleaseDigest: release.GetReleaseDigest(), Goos: request.GOOS, Goarch: request.GOARCH,
	}))
	if err != nil {
		return CloudImmutableCandidate{}, fmt.Errorf("verify S2C pinned release: %w", err)
	}
	if verified.Msg.GetSchemaVersion() != "1" || !verified.Msg.GetVerified() || verified.Msg.GetReleaseDigest() != candidate.ReleaseDigest {
		return CloudImmutableCandidate{}, errors.New("S2C pinned release did not pass owner verification")
	}
	return candidate, nil
}

// candidateBuildHTTPClient forwards a verified agent proof only to the exact
// S2C origin selected for this call. This is a deliberate scenario-to-scenario
// hop; generic api-core forwarding is loopback-only and would strip a
// discovered service-DNS destination.
func candidateBuildHTTPClient(ctx context.Context, destination string, source *http.Client) *http.Client {
	clone := *source
	base := source.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	if forwarding, ok := base.(provenance.ForwardingTransport); ok {
		base = forwarding.Base
	}
	if forwarding, ok := base.(*provenance.ForwardingTransport); ok {
		base = forwarding.Base
	}
	clone.Transport = &candidateBuildIdentityTransport{
		base: base, destination: normalizedOrigin(destination),
		identityToken: provenance.ForwardedIdentityToken(ctx), operationToken: provenance.ForwardedOperationToken(ctx),
	}
	return &clone
}

func normalizedOrigin(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return ""
	}
	return strings.ToLower(parsed.Scheme + "://" + parsed.Host)
}

type candidateBuildIdentityTransport struct {
	base           http.RoundTripper
	destination    string
	identityToken  string
	operationToken string
}

func (t *candidateBuildIdentityTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	clone := request.Clone(request.Context())
	clone.Header = request.Header.Clone()
	clone.Header.Del(cliutil.HeaderAgentIdentityToken)
	clone.Header.Del(cliutil.HeaderAgentOperationToken)
	if normalizedOrigin(request.URL.Scheme+"://"+request.URL.Host) == t.destination && t.destination != "" {
		if t.identityToken != "" {
			clone.Header.Set(cliutil.HeaderAgentIdentityToken, t.identityToken)
		}
		if t.operationToken != "" {
			clone.Header.Set(cliutil.HeaderAgentOperationToken, t.operationToken)
		}
	}
	return base.RoundTrip(clone)
}
