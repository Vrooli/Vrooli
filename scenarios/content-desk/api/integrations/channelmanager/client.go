// Package channelmanager contains Content Desk's sole outbound Channel Manager
// boundary. It deliberately exposes release references, never credentials,
// sessions, or platform-specific account state.
package channelmanager

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	channelmanagerv1 "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager"
	channelmanagerconnect "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager/channelmanager_v1connect"
)

const (
	scenarioID     = "channel-manager"
	requestTimeout = 10 * time.Second
)

// Submission is the minimal editorial request Channel Manager needs to create
// a durable release action. The body and platform credentials remain in their
// respective owning scenarios.
type Submission struct {
	PackageDigest, DecisionID                                  string
	IdentityID, Lane, DraftID, DraftRevisionID, IdempotencyKey string
	AssetIDs                                                   []string
	DisclosureVisible                                          bool
}

// Receipt is a projected Channel Manager release record. A scheduled receipt
// is not a publication claim; Content Desk records publication only after its
// outcome is delivered to the ledger inbox.
type Receipt struct{ ID, ActionID, Status string }

type Submitter interface {
	SubmitRelease(context.Context, Submission) (Receipt, error)
}
type Target struct{ IdentityID, Lane, Destination, Route, FormatKind string }
type Eligibility struct{ Status, Reason, IdentityRevision, Destination, Route, PlatformID, CheckedAt, ExpiresAt string }
type EligibilityChecker interface {
	CheckEligibility(context.Context, Target) (Eligibility, error)
}
type URLResolver interface {
	ResolveScenarioURLDefault(context.Context, string) (string, error)
}

// Client resolves the dependency for each call so a restart or test-shadow
// port change cannot leave Content Desk pointing at a stale process.
type Client struct {
	resolver URLResolver
	http     *http.Client
}

func NewClient() *Client {
	return NewClientWithResolver(discovery.NewResolver(discovery.ResolverConfig{}), &http.Client{Timeout: requestTimeout})
}

// NewClientWithResolver keeps an isolated rehearsal on its own transport.
func NewClientWithResolver(resolver URLResolver, httpClient *http.Client) *Client {
	return &Client{resolver: resolver, http: httpClient}
}

func (c *Client) peer(ctx context.Context) (channelmanagerconnect.ChannelManagerServiceClient, error) {
	if c == nil || c.resolver == nil || c.http == nil {
		return nil, fmt.Errorf("channel manager integration is not configured")
	}
	baseURL, err := c.resolver.ResolveScenarioURLDefault(ctx, scenarioID)
	if err != nil {
		return nil, err
	}
	return channelmanagerconnect.NewChannelManagerServiceClient(c.http, strings.TrimRight(baseURL, "/")), nil
}

// A transport failure is ambiguous. Only explicit replay with the original
// key is safe. Never retry through v1, even on an older peer.
func (c *Client) SubmitRelease(ctx context.Context, s Submission) (Receipt, error) {
	if s.IdentityID == "" || s.Lane == "" || s.DraftID == "" || s.DraftRevisionID == "" || s.IdempotencyKey == "" || s.PackageDigest == "" || s.DecisionID == "" {
		return Receipt{}, fmt.Errorf("channel manager requires identity, lane, draft, approved draft revision, package digest, decision and idempotency key")
	}
	call, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	peer, err := c.peer(call)
	if err != nil {
		return Receipt{}, err
	}
	res, err := peer.SubmitReleaseV2(call, connect.NewRequest(&channelmanagerv1.SubmitReleaseRequest{IdentityId: s.IdentityID, Lane: s.Lane, DraftId: s.DraftID, DraftRevisionId: s.DraftRevisionID, IdempotencyKey: s.IdempotencyKey, AssetIds: s.AssetIDs, DisclosureVisible: s.DisclosureVisible, PackageDigest: s.PackageDigest, DecisionId: s.DecisionID}))
	if err != nil {
		return Receipt{}, err
	}
	r := res.Msg.GetReceipt()
	if r.GetId() == "" || r.DraftId != s.DraftID || r.DraftRevisionId != s.DraftRevisionID || r.PackageDigest != s.PackageDigest || r.DecisionId != s.DecisionID {
		return Receipt{}, fmt.Errorf("channel manager did not confirm the submitted release decision")
	}
	return Receipt{ID: r.Id, ActionID: r.ActionId, Status: r.Status}, nil
}

// Eligibility is scoped to a concrete account, action and format. A generic
// overview never grants permission for this placement.
func (c *Client) CheckEligibility(ctx context.Context, t Target) (Eligibility, error) {
	if t.IdentityID == "" || t.Lane == "" || t.Route == "" || t.FormatKind == "" {
		return Eligibility{}, fmt.Errorf("a complete release target is required")
	}
	call, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	peer, err := c.peer(call)
	if err != nil {
		return Eligibility{}, err
	}
	res, err := peer.GetEligibility(call, connect.NewRequest(&channelmanagerv1.GetEligibilityRequest{
		IdentityId: t.IdentityID, Lane: t.Lane, Destination: t.Destination, Route: t.Route, Action: "publish", FormatKind: t.FormatKind}))
	if err != nil {
		return Eligibility{}, err
	}
	m := res.Msg
	return Eligibility{Status: m.Eligibility, Reason: m.Reason, IdentityRevision: m.IdentityRevision, Destination: m.Destination, Route: m.Route, PlatformID: m.PlatformId, CheckedAt: m.CheckedAt, ExpiresAt: m.ExpiresAt}, nil
}

// DistributionState is a credential-free projection of whether Channel Manager
// currently has a live, attributable distribution surface. It never carries an
// account handle, credential reference or platform-specific detail.
type DistributionState struct {
	Connected  bool
	Source     string
	ObservedAt string
}

const (
	overviewSource      = "channel-manager:overview"
	identityStatusAlive = "active"
)

// ConnectedSurfaces reports whether Channel Manager currently has any identity
// in the active state, which is the observed condition for a wired distribution
// surface. A reachable owner with no active identity is a real disconnected
// reading. An unreachable owner returns an error so the caller keeps the stored
// value instead of fabricating a verdict.
func (c *Client) ConnectedSurfaces(ctx context.Context) (DistributionState, error) {
	if c == nil || c.resolver == nil || c.http == nil {
		return DistributionState{}, fmt.Errorf("channel manager integration is not configured")
	}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		callCtx, cancel := context.WithTimeout(ctx, requestTimeout)
		baseURL, err := c.resolver.ResolveScenarioURLDefault(callCtx, scenarioID)
		if err == nil {
			client := channelmanagerconnect.NewChannelManagerServiceClient(c.http, strings.TrimRight(baseURL, "/"))
			response, callErr := client.GetOverview(callCtx, connect.NewRequest(&channelmanagerv1.GetOverviewRequest{}))
			if callErr == nil && response != nil && response.Msg != nil {
				cancel()
				return DistributionState{Connected: hasActiveIdentity(response.Msg.Identities), Source: overviewSource, ObservedAt: time.Now().UTC().Format(time.RFC3339Nano)}, nil
			}
			if callErr == nil {
				callErr = fmt.Errorf("channel manager returned no overview")
			}
			err = callErr
		}
		cancel()
		lastErr = err
		if !retryable(err) {
			break
		}
	}
	return DistributionState{}, fmt.Errorf("channel manager overview unavailable: %w", lastErr)
}

func hasActiveIdentity(identities []*channelmanagerv1.Identity) bool {
	for _, identity := range identities {
		if identity.GetStatus() == identityStatusAlive {
			return true
		}
	}
	return false
}

func retryable(err error) bool {
	return connect.CodeOf(err) == connect.CodeUnavailable || connect.CodeOf(err) == connect.CodeDeadlineExceeded
}

// DestinationChoice is a private selector projection. It carries no account
// credentials or workflow configuration. Eligibility is rechecked at use.
type DestinationChoice struct {
	IdentityID, Label, Lane string
	Eligibility
}
type TargetLister interface {
	ListTargets(context.Context, string, string) ([]DestinationChoice, error)
}

func (c *Client) ListTargets(ctx context.Context, platform, format string) ([]DestinationChoice, error) {
	call, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	peer, err := c.peer(call)
	if err != nil {
		return nil, err
	}
	res, err := peer.GetOverview(call, connect.NewRequest(&channelmanagerv1.GetOverviewRequest{}))
	if err != nil {
		return nil, err
	}
	var targets []DestinationChoice
	for _, id := range res.Msg.Identities {
		if id.PlatformId != platform {
			continue
		}
		label := id.DisplayLabel
		if label == "" {
			label = id.Handle
		}
		if label == "" {
			label = id.Id
		}
		for _, lane := range id.LaneGrants {
			e, err := c.CheckEligibility(call, Target{IdentityID: id.Id, Lane: lane, FormatKind: format, Route: "manual"})
			if err != nil {
				return nil, err
			}
			targets = append(targets, DestinationChoice{IdentityID: id.Id, Label: label, Lane: lane, Eligibility: e})
		}
	}
	return targets, nil
}
