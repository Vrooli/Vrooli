package workflow

import (
	"context"
	"testing"

	apiidentity "github.com/vrooli/api-core/identity"
	"github.com/vrooli/browser-automation-studio/automation/executor"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
)

func TestAccountlessExecutionUsesTheSameCapacityLimit(t *testing.T) {
	for _, path := range []string{"saved", "adhoc", "capture"} {
		t.Run(path, func(t *testing.T) {
			var svc *WorkflowService
			var slotHeld bool
			svcFixture, repo, _ := newCompletionFixture(t, "saved", func(ctx context.Context, _ executor.Request) error {
				if got := monetization.UserIdentityFromContext(ctx); got != "" {
					t.Errorf("unexpected billing identity %q", got)
				}
				svc.executionLifecycleMu.Lock()
				slotHeld = svc.executionSlotsInUse == 1
				svc.executionLifecycleMu.Unlock()
				return nil
			})
			svc = svcFixture
			svc.maxConcurrentExecutions = 1
			ctx := context.Background()
			workflow, err := svc.GetWorkflowAPI(ctx, &basapi.GetWorkflowRequest{WorkflowId: repo.workflow.ID.String()})
			if err != nil {
				t.Fatal(err)
			}
			req := &basexecution.ExecuteAdhocRequest{FlowDefinition: workflow.Workflow.FlowDefinition, WaitForCompletion: true}
			switch path {
			case "saved":
				_, err = svc.ExecuteWorkflowAPIWithOptions(ctx, &basapi.ExecuteWorkflowRequest{WorkflowId: repo.workflow.ID.String(), WaitForCompletion: true}, nil)
			case "adhoc":
				_, err = svc.ExecuteAdhocWorkflowAPI(ctx, req)
			case "capture":
				if _, err := svc.ExecuteSystemCaptureAdhocWorkflowAPIWithOptions(ctx, req, nil); err == nil {
					t.Fatal("system capture must verify its service principal")
				}
				_, err = svc.ExecuteSystemCaptureAdhocWorkflowAPIWithOptions(captureServicePrincipalContext(), req, nil)
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slotHeld {
				t.Fatal("execution did not hold its concurrency slot")
			}
		})
	}
}

func captureServicePrincipalContext() context.Context {
	return apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{
		Kind: apiidentity.ActorService, Subject: "experience-manager-bas-capture", Verified: true,
		Issuer: "scenario-authenticator", Audience: "scenario-authenticator:browser-automation-studio",
		Scopes: []string{"browser-automation-studio:capture"},
	})
}
