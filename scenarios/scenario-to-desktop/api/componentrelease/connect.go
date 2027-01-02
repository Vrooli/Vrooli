package componentrelease

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain/domainconnect"
	"scenario-to-desktop-api/deploy"
)

// PublishCapability is what publishing asks of a person. No agent has it.
const PublishCapability = "scenario-to-desktop:destructive"

// Website is one deploy target's side of publishing.
type Website interface {
	Publisher
	ListPublisher
	ListRemoteProfiles(context.Context) ([]deploy.RemoteProfile, error)
}

// Deps are where the service finds the website and the release key's owner.
type Deps struct {
	Target  func(name string) (*deploy.DeployTarget, error)
	Website func(*deploy.DeployTarget) Website
	Signer  interface {
		Signer
		ListSigner
	}
	// TrustAnchor is the file with the public release key.
	TrustAnchor string
}

type connectService struct {
	domainconnect.UnimplementedAppReleaseServiceHandler
	deps Deps
}

// NewConnectService serves planning and publishing. Its caller puts the
// verified principal in the context.
func NewConnectService(deps Deps) domainconnect.AppReleaseServiceHandler {
	return &connectService{deps: deps}
}

// mayPublish admits a person who may publish. An agent can plan, and a person
// says yes.
func mayPublish(ctx context.Context) error {
	if _, err := authn.RequireIndependentHuman(ctx); err != nil {
		return connect.NewError(connect.CodePermissionDenied, errors.New("only a signed-in person can publish"))
	}
	if _, err := authn.RequireCapability(ctx, PublishCapability); err != nil {
		return connect.NewError(connect.CodePermissionDenied, fmt.Errorf("publishing needs the capability %s", PublishCapability))
	}
	return nil
}

func (s *connectService) website(name string) (Website, *deploy.DeployTarget, error) {
	target, err := s.deps.Target(name)
	if err != nil {
		return nil, nil, connect.NewError(connect.CodeNotFound, err)
	}
	return s.deps.Website(target), target, nil
}

func (s *connectService) request(ctx context.Context, name, stage string) (AppRequest, Website, error) {
	website, target, err := s.website(name)
	if err != nil {
		return AppRequest{}, nil, err
	}
	profiles, err := website.ListRemoteProfiles(ctx)
	if err != nil {
		return AppRequest{}, nil, connect.NewError(connect.CodeUnavailable, err)
	}
	for _, profile := range profiles {
		if profile.Tag == target.RemoteProfile {
			return AppRequest{StageDir: stage, Site: siteOf(profile.APIBase), TrustAnchor: s.deps.TrustAnchor, RemoteProfile: target.RemoteProfile}, website, nil
		}
	}
	return AppRequest{}, nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("the website has no profile %q", target.RemoteProfile))
}

// siteOf is the public address behind a profile's API address.
func siteOf(api string) string {
	return strings.TrimSuffix(strings.TrimRight(api, "/"), "/api/v1")
}

func (s *connectService) PlanApp(ctx context.Context, r *connect.Request[domainv1.PlanAppRequest]) (*connect.Response[domainv1.PlanAppResponse], error) {
	request, _, err := s.request(ctx, r.Msg.GetTarget(), r.Msg.GetStageDir())
	if err != nil {
		return nil, err
	}
	plan, err := PlanApp(request)
	if err != nil {
		return nil, failure(err)
	}
	return connect.NewResponse(&domainv1.PlanAppResponse{Plan: planToProto(plan.Plan), AppId: plan.Entry.ID, Release: plan.Entry.Release(), Address: plan.Entry.ArtifactURL}), nil
}

func (s *connectService) PublishApp(ctx context.Context, r *connect.Request[domainv1.PublishAppRequest]) (*connect.Response[domainv1.PublishAppResponse], error) {
	if err := mayPublish(ctx); err != nil {
		return nil, err
	}
	request, website, err := s.request(ctx, r.Msg.GetTarget(), r.Msg.GetStageDir())
	if err != nil {
		return nil, err
	}
	result, err := PublishApp(ctx, s.deps.Signer, website, request, r.Msg.GetPlanDigest())
	if err != nil {
		return nil, failure(err)
	}
	entry := result.SignedEntry.Entry
	return connect.NewResponse(&domainv1.PublishAppResponse{AppId: entry.ID, Release: entry.Release(), Address: entry.ArtifactURL}), nil
}

func (s *connectService) PlanAppList(ctx context.Context, r *connect.Request[domainv1.PlanAppListRequest]) (*connect.Response[domainv1.PlanAppListResponse], error) {
	website, target, err := s.website(r.Msg.GetTarget())
	if err != nil {
		return nil, err
	}
	plan, err := PlanList(ctx, website, target.RemoteProfile)
	if err != nil {
		return nil, failure(err)
	}
	return connect.NewResponse(&domainv1.PlanAppListResponse{SingleChange: singleAppChange(plan.previous, plan.next), Plan: planToProto(plan.Plan), Changed: plan.Changed, Apps: int32(plan.Apps), LeftOut: leftOutToProto(plan.LeftOut)}), nil
}

func (s *connectService) PublishAppList(ctx context.Context, r *connect.Request[domainv1.PublishAppListRequest]) (*connect.Response[domainv1.PublishAppListResponse], error) {
	if err := mayPublish(ctx); err != nil {
		return nil, err
	}
	website, target, err := s.website(r.Msg.GetTarget())
	if err != nil {
		return nil, err
	}
	result, err := PublishList(ctx, s.deps.Signer, website, s.deps.TrustAnchor, target.RemoteProfile, r.Msg.GetPlanDigest())
	if err != nil {
		return nil, failure(err)
	}
	return connect.NewResponse(&domainv1.PublishAppListResponse{Sequence: result.Sequence, Apps: int32(result.Apps), LeftOut: leftOutToProto(result.LeftOut)}), nil
}

func failure(err error) error {
	if errors.Is(err, ErrPlanChanged) {
		return connect.NewError(connect.CodeAborted, err)
	}
	return connect.NewError(connect.CodeFailedPrecondition, err)
}

func planToProto(plan Plan) *domainv1.AppReleasePlan {
	return &domainv1.AppReleasePlan{Digest: plan.Digest, Sentences: plan.Sentences, Blocked: plan.Blocked}
}

func leftOutToProto(apps []*listv1.LeftOutApp) []*domainv1.LeftOutApp {
	result := make([]*domainv1.LeftOutApp, 0, len(apps))
	for _, app := range apps {
		result = append(result, &domainv1.LeftOutApp{Id: app.GetId(), Reason: app.GetReason()})
	}
	return result
}
