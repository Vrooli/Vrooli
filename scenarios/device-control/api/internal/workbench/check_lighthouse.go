package workbench

import (
	"context"
	"time"

	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	browser "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/landing"
)

func reviewedRoute(def *browser.WorkflowDefinitionV2) (landing.Route, bool) {
	if len(def.GetNodes()) == 0 {
		return landing.Route{}, false
	}
	first := def.Nodes[0]
	nav := first.GetAction().GetNavigate()
	if nav.GetDestinationType() != actions.NavigateDestinationType_NAVIGATE_DESTINATION_TYPE_SCENARIO || nav.GetUrl() != "" {
		return landing.Route{}, false
	}
	for _, e := range def.Edges {
		if e.GetTarget() == first.Id {
			return landing.Route{}, false
		}
	}
	route := nav.GetScenarioPath()
	if route == "" {
		route = "/"
	}
	return landing.OpeningRoute(nav.GetScenario(), route)
}

func (s *service) measurePage(ctx context.Context, target landing.Route, expires int64) (*landing.Scores, string) {
	remaining := time.Duration(expires-s.now().UnixMilli()) * time.Millisecond
	if remaining <= 0 {
		return nil, "expired"
	}
	bounded, cancel := context.WithTimeout(ctx, remaining)
	defer cancel()
	return target.Measure(bounded, s.auditor)
}
