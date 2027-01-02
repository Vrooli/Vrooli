package componentrelease

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/packages/desktop-component/offers"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	"scenario-to-desktop-api/deploy"
)

// website is a whole deploy target: it takes packages and lists.
type website struct {
	fixturePublisher
	shop
}

func (*website) ListRemoteProfiles(context.Context) ([]deploy.RemoteProfile, error) {
	return []deploy.RemoteProfile{{Tag: "shop", APIBase: site + "/api/v1"}}, nil
}

func as(t *testing.T, kind identity.ActorKind, scopes ...string) context.Context {
	return identity.WithPrincipal(t.Context(), identity.Principal{Kind: kind, Subject: "somebody", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: scopes})
}

func TestOnlyAPersonWhoMayPublishCanPublish(t *testing.T) {
	key, web := releasetest.NewKey(t), &website{shop: shop{list: listOf(1, "tide-notes")}}
	service := NewConnectService(Deps{
		Target: func(name string) (*deploy.DeployTarget, error) {
			if name != "live" {
				return nil, errors.New("no such target")
			}
			return &deploy.DeployTarget{ScenarioName: "landing-page-business-suite", RemoteProfile: "shop"}, nil
		},
		Website: func(*deploy.DeployTarget) Website { return web }, Signer: throwawaySigner{t: t, key: key}, TrustAnchor: anchorOf(t, key),
	})
	stage := stagedApp(t)

	// Planning is open to everybody, agents too.
	app, err := service.PlanApp(t.Context(), connect.NewRequest(&domainv1.PlanAppRequest{Target: "live", StageDir: stage}))
	if err != nil {
		t.Fatal(err)
	}
	list, err := service.PlanAppList(t.Context(), connect.NewRequest(&domainv1.PlanAppListRequest{Target: "live"}))
	if err != nil {
		t.Fatal(err)
	}
	publishApp := &domainv1.PublishAppRequest{Target: "live", StageDir: stage, PlanDigest: app.Msg.GetPlan().GetDigest()}
	publishList := &domainv1.PublishAppListRequest{Target: "live", PlanDigest: list.Msg.GetPlan().GetDigest()}

	for name, ctx := range map[string]context.Context{
		"nobody":                   t.Context(),
		"an agent with the scope":  as(t, identity.ActorAgent, PublishCapability),
		"a service with the scope": as(t, identity.ActorService, PublishCapability),
		"a person without it":      as(t, identity.ActorHuman, "scenario-to-desktop:write"),
	} {
		if _, err := service.PublishApp(ctx, connect.NewRequest(publishApp)); connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Errorf("%s published an app: %v", name, err)
		}
		if _, err := service.PublishAppList(ctx, connect.NewRequest(publishList)); connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Errorf("%s published the list: %v", name, err)
		}
	}
	if web.calls != 0 || web.published != nil {
		t.Fatal("something reached the website")
	}

	person := as(t, identity.ActorHuman, PublishCapability)
	if _, err := service.PublishApp(person, connect.NewRequest(&domainv1.PublishAppRequest{Target: "live", StageDir: stage, PlanDigest: "another"})); connect.CodeOf(err) != connect.CodeAborted || web.calls != 0 {
		t.Fatalf("an unseen plan was carried out: %v", err)
	}
	done, err := service.PublishApp(person, connect.NewRequest(publishApp))
	if err != nil {
		t.Fatal(err)
	}
	if done.Msg.GetAddress() != offers.FileURL(site, "tide-notes", web.digest) || done.Msg.GetAddress() != app.Msg.GetAddress() || done.Msg.GetRelease() != app.Msg.GetRelease() {
		t.Fatalf("published %v, planned %v", done.Msg, app.Msg)
	}
	if _, err := service.PublishAppList(person, connect.NewRequest(publishList)); err != nil {
		t.Fatal(err)
	}
	if _, err := offers.Verify(web.published, key.PublicPEM); err != nil {
		t.Fatal(err)
	}
	if _, err := service.PlanAppList(t.Context(), connect.NewRequest(&domainv1.PlanAppListRequest{Target: "elsewhere"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("an unknown target: %v", err)
	}
}

func TestTheListPlanNamesTheAppsThatAreLeftOut(t *testing.T) {
	web := &website{shop: shop{list: listOf(1, "tide-notes"), leftOut: []*listv1.LeftOutApp{{Id: "bird-song", Reason: "nobody has said what it costs"}}}}
	service := NewConnectService(Deps{
		Target:  func(string) (*deploy.DeployTarget, error) { return &deploy.DeployTarget{RemoteProfile: "shop"}, nil },
		Website: func(*deploy.DeployTarget) Website { return web },
	})
	plan, err := service.PlanAppList(t.Context(), connect.NewRequest(&domainv1.PlanAppListRequest{Target: "live"}))
	if err != nil {
		t.Fatal(err)
	}
	if left := plan.Msg.GetLeftOut(); plan.Msg.GetPlan().GetBlocked() != "" || plan.Msg.GetApps() != 1 || len(left) != 1 || left[0].GetId() != "bird-song" || left[0].GetReason() == "" {
		t.Fatalf("plan %v", plan.Msg)
	}
}
