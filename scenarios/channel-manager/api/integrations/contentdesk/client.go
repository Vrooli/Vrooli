// Package contentdesk reads saved caption revisions and delivers publication
// outcomes and metric samples through Content Desk's typed API.
package contentdesk

import (
	core "channel-manager/internal/channelmanager"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts"
	artifactsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts/artifacts_v1connect"
	ledgerv1 "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/ledger"
	ledgerconnect "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/ledger/ledger_v1connect"
)

const (
	scenarioID = "content-desk"
	timeout    = 10 * time.Second
)

type URLResolver interface {
	ResolveScenarioURLDefault(context.Context, string) (string, error)
}
type ReleaseOutcome struct {
	ReceiptID, DraftID, Status, PlatformPostID, PublishedURL                             string
	PublishedAt, ObservedAt                                                              time.Time
	DraftRevisionID, ObservationID, Source, PackageDigest, AttemptID, FirstCommentStatus string
}
type MetricSample struct {
	ID, ReleaseID, DraftID, Metric string
	Value                          float64
	ObservedAt                     time.Time
}
type Deliverer interface {
	DeliverRelease(context.Context, ReleaseOutcome) error
	DeliverMetric(context.Context, MetricSample) error
}
type Client struct {
	resolver URLResolver
	http     *http.Client
}

func NewClient() *Client {
	return NewClientWithResolver(discovery.NewResolver(discovery.ResolverConfig{}))
}
func NewClientWithResolver(resolver URLResolver) *Client {
	return &Client{resolver: resolver, http: &http.Client{Timeout: timeout}}
}

type ApprovalResolver interface {
	ResolveApproved(context.Context, string, string, string, string) (core.ReleasePackage, error)
}

// Resolution is source-owned. A stale or replaced decision cannot be
// reconstructed from caller-supplied text, attachment IDs or flags.
func (c *Client) ResolveApproved(ctx context.Context, draft, revision, digest, decision string) (core.ReleasePackage, error) {
	var p core.ReleasePackage
	err := c.withBaseURL(ctx, func(ctx context.Context, base string) error {
		client := artifactsconnect.NewArtifactsServiceClient(c.http, base)
		result, err := client.ResolveApprovedRelease(ctx, connect.NewRequest(&artifactsv1.ResolveApprovedReleaseRequest{
			DraftId: draft, DraftRevisionId: revision, PackageDigest: digest, DecisionId: decision,
		}))
		if err != nil {
			return err
		}
		r := result.Msg
		if r == nil || r.DraftId != draft || r.DraftRevisionId != revision || r.PackageDigest != digest || r.DecisionId != decision {
			return errors.New("Content Desk returned a different decision")
		}
		approved, err := time.Parse(time.RFC3339Nano, r.ApprovedAt)
		if err != nil {
			return errors.New("invalid approval time")
		}
		expires, err := time.Parse(time.RFC3339Nano, r.ExpiresAt)
		if err != nil {
			return errors.New("invalid decision expiry")
		}
		p = core.ReleasePackage{
			Origin: "content-desk", DraftID: draft, Revision: revision, Digest: digest, DecisionID: decision,
			IdentityID: r.IdentityId, IdentityRevision: r.IdentityRevision, PlatformID: r.PlatformId, Destination: r.Destination,
			Lane: r.Lane, Route: r.Route, Title: r.Title, Body: r.Body, DestinationURL: r.DestinationUrl,
			FirstComment: r.FirstComment, Disclosure: r.Disclosure, DisclosureVisible: r.DisclosureVisible,
			Visibility: r.Visibility, Format: r.FormatKind, ScheduledAt: r.ScheduledAt, Zone: r.TimeZone, ApprovedAt: approved, ExpiresAt: expires,
			CampaignID: r.CampaignId, ProjectID: r.ProjectId, EditorialPackageID: r.EditorialPackageId, EditorialPackageDigest: r.EditorialPackageDigest, BrandVersion: r.BrandVersion,
		}
		p.Placement, err = core.Placement(p.DestinationURL, p.PlatformID)
		if err != nil {
			return err
		}
		for _, a := range r.Attachments {
			if a == nil || a.DraftId != draft {
				return errors.New("media belongs to a different draft")
			}
			p.Media = append(p.Media, core.Media{ID: a.AssetId, Role: a.Role, Language: a.Language, ProducingScenario: a.ProducingScenario, ProducerVersion: a.ProducerVersion, Version: a.ReleaseVersion, SHA256: a.ContentSha256, RightsRef: a.RightsRef, MediaType: a.MediaType, Alt: a.AltText, Disclosure: a.Disclosure, Bytes: a.ByteLength, Width: int(a.Width), Height: int(a.Height), AI: a.AiGenerated})
		}
		return nil
	})
	return p, err
}

func (c *Client) DeliverRelease(ctx context.Context, outcome ReleaseOutcome) error {
	if outcome.ReceiptID == "" || outcome.DraftID == "" || outcome.PlatformPostID == "" || outcome.PublishedURL == "" || outcome.PublishedAt.IsZero() ||
		outcome.DraftRevisionID == "" || outcome.ObservationID == "" || outcome.Source == "" || outcome.PackageDigest == "" || outcome.AttemptID == "" || outcome.ObservedAt.IsZero() {
		return errors.New("delivery requires a revision-bound observation")
	}
	return c.withBaseURL(ctx, func(ctx context.Context, base string) error {
		client := artifactsconnect.NewArtifactsServiceClient(c.http, base)
		ack, err := client.RecordReleaseOutcomeV2(ctx, connect.NewRequest(&artifactsv1.RecordReleaseOutcomeRequest{
			ReceiptId: outcome.ReceiptID, DraftId: outcome.DraftID, Status: outcome.Status, PlatformPostId: outcome.PlatformPostID, PublishedUrl: outcome.PublishedURL, PublishedAt: outcome.PublishedAt.UTC().Format(time.RFC3339Nano),
			DraftRevisionId: outcome.DraftRevisionID, ObservationId: outcome.ObservationID, EvidenceSource: outcome.Source,
			PackageDigest: outcome.PackageDigest, AttemptId: outcome.AttemptID, ObservedAt: outcome.ObservedAt.UTC().Format(time.RFC3339Nano), FirstCommentStatus: outcome.FirstCommentStatus,
		}))
		if err != nil {
			return err
		}
		if ack == nil || ack.Msg == nil || ack.Msg.PublishRecordId == "" || ack.Msg.ReceiptId != outcome.ReceiptID || ack.Msg.DraftRevisionId != outcome.DraftRevisionID || ack.Msg.ObservationId != outcome.ObservationID {
			return errors.New("Content Desk did not acknowledge the submitted observation and revision")
		}
		return nil
	})
}

func (c *Client) DeliverMetric(ctx context.Context, sample MetricSample) error {
	if sample.ID == "" || sample.ReleaseID == "" || sample.DraftID == "" || sample.Metric == "" || sample.ObservedAt.IsZero() {
		return fmt.Errorf("metric delivery requires sample, release, draft, metric, and timestamp")
	}
	return c.withBaseURL(ctx, func(ctx context.Context, base string) error {
		client := ledgerconnect.NewLedgerServiceClient(c.http, base)
		response, err := client.IngestMetricSample(ctx, connect.NewRequest(&ledgerv1.IngestMetricSampleRequest{SampleId: sample.ID, ReleaseId: sample.ReleaseID, DraftId: sample.DraftID, Metric: sample.Metric, Value: sample.Value, ObservedAt: sample.ObservedAt.UTC().Format(time.RFC3339Nano)}))
		if err == nil && (response == nil || response.Msg == nil || !response.Msg.Accepted) {
			return fmt.Errorf("content desk did not acknowledge metric sample")
		}
		return err
	})
}

func (c *Client) withBaseURL(ctx context.Context, call func(context.Context, string) error) error {
	if c == nil || c.resolver == nil || c.http == nil {
		return fmt.Errorf("content desk integration is not configured")
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	base, err := c.resolver.ResolveScenarioURLDefault(callCtx, scenarioID)
	if err != nil {
		return errors.New("Content Desk unavailable")
	}
	return call(callCtx, strings.TrimRight(base, "/"))
}

// Draft is the caption selection surface. The list is a short preview only.
// Resolve the current revision before attaching a caption to a local post.
type Draft struct {
	ID       string `json:"id"`
	Body     string `json:"body"`
	Channel  string `json:"channel,omitempty"`
	Revision string `json:"revision,omitempty"`
}

func (c *Client) Drafts(ctx context.Context, id string) ([]Draft, error) {
	drafts := []Draft{}
	err := c.withBaseURL(ctx, func(ctx context.Context, base string) error {
		client := artifactsconnect.NewArtifactsServiceClient(c.http, base)
		if id != "" {
			response, err := client.GetDraftCurrentRevision(ctx, connect.NewRequest(&artifactsv1.GetDraftCurrentRevisionRequest{Id: id}))
			if err != nil {
				return err
			}
			r := response.Msg.CurrentRevision
			if r == nil || r.DraftId != id || r.RevisionId == "" || !r.HasStoredRevision {
				return fmt.Errorf("no saved revision for this draft")
			}
			drafts = append(drafts, Draft{ID: id, Revision: r.RevisionId, Body: r.Body})
			return nil
		}
		response, err := client.ListDrafts(ctx, connect.NewRequest(&artifactsv1.ListDraftsRequest{}))
		if err != nil {
			return err
		}
		for _, draft := range response.Msg.Drafts {
			if draft.Id == "" || strings.TrimSpace(draft.Body) == "" {
				continue
			}
			preview := []rune(draft.Body)
			if len(preview) > 120 {
				preview = append(preview[:120], '…')
			}
			drafts = append(drafts, Draft{ID: draft.Id, Body: string(preview), Channel: draft.Channel})
		}
		return nil
	})
	return drafts, err
}
