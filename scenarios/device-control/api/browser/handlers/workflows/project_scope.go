package workflows

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	catalog "github.com/vrooli/api-core/workflows"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	basworkflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/agentaccess"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
	workflowservice "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
	"google.golang.org/protobuf/proto"
)

type observationAuthorizer interface {
	AuthorizeWorkflowObservation(context.Context, string, int) (*sessionpermission.ManagedSession, error)
}

func denyDelegation(reason string) error {
	return connect.NewError(connect.CodePermissionDenied, errors.New(reason))
}

// Executing a graph is stronger than editing its definition. A workflow
// delegation may observe a fresh browser on a single authorized web origin.
// The browser task broker owns stateful, mutating and interactive actions.
func (s *service) authorizeObservation(ctx context.Context, projectID string, def *basworkflows.WorkflowDefinitionV2, params *basexecution.ExecutionParameters, options *basexecution.ExecuteWorkflowOptions) (*workflowservice.ExecuteOptions, error) {
	id, err := uuid.Parse(projectID)
	if err != nil || id == uuid.Nil || id.String() != projectID {
		return nil, denyDelegation("exact workflow project required")
	}
	if options != nil && proto.Size(options) > 0 || params.GetStartUrl() != "" || params.GetProjectRoot() != "" ||
		params.GetSessionProfileId() != "" || params.GetSaveSessionProfileId() != "" || params.GetRestoreTabs() ||
		params.GetBrowserProfile() != nil || params.GetArtifactConfig() != nil || len(params.GetEnv()) > 0 ||
		params.GetContinueOnError() || def.GetSettings().GetBrowserProfile() != nil {
		return nil, denyDelegation("delegated execution cannot override the target, session, environment or evidence policy")
	}
	if err := catalog.CheckObserverDefinition(def); err != nil {
		return nil, denyDelegation("delegated execution needs an observer workflow")
	}
	nodes := def.GetNodes()
	nav := nodes[0].GetAction().GetNavigate()
	target := nav.GetUrl()
	u, err := url.Parse(target)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil ||
		strings.ContainsAny(target, "{}\\") || nav.GetScenario() != "" || nav.GetScenarioPath() != "" ||
		(nav.GetDestinationType() != actions.NavigateDestinationType_NAVIGATE_DESTINATION_TYPE_UNSPECIFIED &&
			nav.GetDestinationType() != actions.NavigateDestinationType_NAVIGATE_DESTINATION_TYPE_URL) {
		return nil, denyDelegation("delegated execution needs one literal opening HTTP(S) URL")
	}
	// Bound execution to the approved node count. Retries and cyclic graphs
	// require a broker that can recheck each action against a live budget.
	positions := make(map[string]int, len(nodes))
	for i, node := range nodes {
		_, dup := positions[node.GetId()]
		if dup || node.GetId() == "" || (i > 0 && node.GetAction().GetNavigate() != nil) || node.GetExecutionSettings().GetResilience() != nil {
			return nil, denyDelegation("delegated execution needs a bounded observer graph")
		}
		positions[node.GetId()] = i
	}
	for _, edge := range def.GetEdges() {
		from, okFrom := positions[edge.GetSource()]
		to, okTo := positions[edge.GetTarget()]
		if !okFrom || !okTo || from >= to {
			return nil, denyDelegation("delegated observer edges must follow node order")
		}
	}
	grant, ok := s.deps.ProjectScopes.(observationAuthorizer)
	if !ok || s.authorizeProject(ctx, projectID, false) != nil {
		return nil, denyDelegation("workflow project read scope required")
	}
	managed, err := grant.AuthorizeWorkflowObservation(ctx, target, len(nodes))
	if err != nil || managed == nil {
		return nil, denyDelegation("a live managed browser grant is required")
	}
	return &workflowservice.ExecuteOptions{ManagedSession: managed}, nil
}

func (s *service) savedExecutionOptions(ctx context.Context, req *basapi.ExecuteWorkflowRequest) (*workflowservice.ExecuteOptions, error) {
	if !agentaccess.HasBrowserAgentCredentials(ctx) {
		return executeOptionsFromProto(req.GetOptions()), nil
	}
	loaded, err := s.deps.Catalog.GetWorkflowAPI(ctx, &basapi.GetWorkflowRequest{WorkflowId: req.GetWorkflowId()})
	wf := loaded.GetWorkflow()
	if err != nil || wf == nil || wf.GetId() != req.GetWorkflowId() || wf.GetVersion() < 1 ||
		(req.WorkflowVersion != nil && req.GetWorkflowVersion() != wf.GetVersion()) {
		return nil, denyDelegation("current workflow revision required")
	}
	opts, err := s.authorizeObservation(ctx, wf.GetProjectId(), wf.GetFlowDefinition(), req.GetParameters(), req.GetOptions())
	if err != nil {
		return nil, err
	}
	opts.ReviewedWorkflow = wf
	return opts, nil
}
