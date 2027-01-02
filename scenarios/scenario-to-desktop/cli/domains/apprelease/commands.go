// Package apprelease provides the commands that put packaged apps, and the list
// of apps, on the website.
package apprelease

import (
	"context"
	"fmt"
	"path/filepath"

	"scenario-to-desktop/cli/internal/support"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain/domainconnect"
)

type commands struct {
	rpc domainconnect.AppReleaseServiceClient
}

func Register(deps support.Dependencies) cliapp.SubcommandGroup {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(deps.ScenarioApp())
	c := commands{rpc: domainconnect.NewAppReleaseServiceClient(httpClient, baseURL)}
	target := cliapp.Positional{Name: "target", Required: true, Description: "Saved deploy target"}
	stage := cliapp.Flag{Name: "stage", Required: true, Description: "Folder that `vrooli scenario package` filled"}
	plan := cliapp.Flag{Name: "plan", Required: true, Description: "Digest of the plan you agree to"}
	return cliapp.SubcommandGroup{Name: "app-release", Description: "Plan and publish packaged apps and the list of apps", NeedsAPI: true, Subcommands: []cliapp.Command{
		(cliapp.Command{Name: "plan", Description: "Say what publishing a packaged app would do", Args: cliapp.ArgSchema{Positionals: []cliapp.Positional{target}, Flags: []cliapp.Flag{stage}}}).WithPrimitive(c.plan()),
		(cliapp.Command{Name: "publish", Description: "Sign and upload a packaged app as planned", Args: cliapp.ArgSchema{Positionals: []cliapp.Positional{target}, Flags: []cliapp.Flag{stage, plan}}}).WithPrimitive(c.publish()),
		(cliapp.Command{Name: "plan-list", Description: "Say how the list of apps would change", Args: cliapp.ArgSchema{Positionals: []cliapp.Positional{target}}}).WithPrimitive(c.planList()),
		(cliapp.Command{Name: "publish-list", Description: "Sign and publish the list of apps as planned", Args: cliapp.ArgSchema{Positionals: []cliapp.Positional{target}, Flags: []cliapp.Flag{plan}}}).WithPrimitive(c.publishList()),
	}}
}

func (c commands) plan() cliapp.PrimitiveHandler {
	return cliapp.ProtoList(func(ctx cliapp.OperationContext) (*domainv1.PlanAppResponse, error) {
		stage, err := filepath.Abs(ctx.Flag("stage"))
		if err != nil {
			return nil, err
		}
		response, err := c.rpc.PlanApp(context.Background(), connect.NewRequest(&domainv1.PlanAppRequest{Target: ctx.Positional("target"), StageDir: stage}))
		if err != nil {
			return nil, cliapp.WrapAPIError("plan the app", err, nil)
		}
		return response.Msg, nil
	}, func(ctx cliapp.OperationContext, response *domainv1.PlanAppResponse) cliapp.ListReport {
		return planReport(fmt.Sprintf("Publish %s, release %s", response.GetAppId(), response.GetRelease()), response.GetPlan(),
			fmt.Sprintf("scenario-to-desktop app-release publish %s --stage %s --plan %s", ctx.Positional("target"), ctx.Flag("stage"), response.GetPlan().GetDigest()))
	})
}

func (c commands) planList() cliapp.PrimitiveHandler {
	return cliapp.ProtoList(func(ctx cliapp.OperationContext) (*domainv1.PlanAppListResponse, error) {
		response, err := c.rpc.PlanAppList(context.Background(), connect.NewRequest(&domainv1.PlanAppListRequest{Target: ctx.Positional("target")}))
		if err != nil {
			return nil, cliapp.WrapAPIError("plan the list of apps", err, nil)
		}
		return response.Msg, nil
	}, func(ctx cliapp.OperationContext, response *domainv1.PlanAppListResponse) cliapp.ListReport {
		return planReport("Publish the list of apps", response.GetPlan(),
			fmt.Sprintf("scenario-to-desktop app-release publish-list %s --plan %s", ctx.Positional("target"), response.GetPlan().GetDigest()))
	})
}

func planReport(summary string, plan *domainv1.AppReleasePlan, next string) cliapp.ListReport {
	report := cliapp.ListReport{Summary: []string{summary}, ResultsHeading: "What happens", Results: plan.GetSentences()}
	if plan.GetBlocked() != "" {
		report.Summary = append(report.Summary, "Not possible: "+plan.GetBlocked())
		return report
	}
	report.RetrievalHints = []string{"A signed-in person who may publish says yes with `" + next + "`."}
	return report
}

func (c commands) publish() cliapp.PrimitiveHandler {
	return cliapp.ProtoMutation(func(ctx cliapp.OperationContext) (*domainv1.PublishAppResponse, error) {
		stage, err := filepath.Abs(ctx.Flag("stage"))
		if err != nil {
			return nil, err
		}
		response, err := c.rpc.PublishApp(context.Background(), connect.NewRequest(&domainv1.PublishAppRequest{Target: ctx.Positional("target"), StageDir: stage, PlanDigest: ctx.Flag("plan")}))
		if err != nil {
			return nil, cliapp.WrapAPIError("publish the app", err, nil)
		}
		return response.Msg, nil
	}, func(ctx cliapp.OperationContext, response *domainv1.PublishAppResponse) cliapp.MutationReport {
		return cliapp.MutationReport{Result: []string{fmt.Sprintf("%s, release %s, is on the website. People see it when the list of apps is published.", response.GetAppId(), response.GetRelease())},
			Changes: []string{"Address: " + response.GetAddress()}, NextCommand: []string{"scenario-to-desktop app-release plan-list " + ctx.Positional("target")}}
	})
}

func (c commands) publishList() cliapp.PrimitiveHandler {
	return cliapp.ProtoMutation(func(ctx cliapp.OperationContext) (*domainv1.PublishAppListResponse, error) {
		response, err := c.rpc.PublishAppList(context.Background(), connect.NewRequest(&domainv1.PublishAppListRequest{Target: ctx.Positional("target"), PlanDigest: ctx.Flag("plan")}))
		if err != nil {
			return nil, cliapp.WrapAPIError("publish the list of apps", err, nil)
		}
		return response.Msg, nil
	}, func(_ cliapp.OperationContext, response *domainv1.PublishAppListResponse) cliapp.MutationReport {
		report := cliapp.MutationReport{Result: []string{fmt.Sprintf("List %d is published. People see %d apps.", response.GetSequence(), response.GetApps())}}
		for _, app := range response.GetLeftOut() {
			report.Changes = append(report.Changes, fmt.Sprintf("Left out: %s (%s)", app.GetId(), app.GetReason()))
		}
		return report
	})
}
