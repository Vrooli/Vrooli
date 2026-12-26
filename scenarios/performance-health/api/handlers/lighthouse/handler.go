// Package lighthouse mounts performance-health's LighthouseService — wraps the
// Lighthouse CLI to score a scenario's UI, with a clean skip when unavailable.
package lighthouse

import (
	"context"
	"log"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/localhttp"

	internallh "performance-health/internal/lighthouse"

	lighthousev1 "github.com/vrooli/vrooli/packages/proto/gen/go/performance-health/v1/lighthouse"
	lighthouseconnect "github.com/vrooli/vrooli/packages/proto/gen/go/performance-health/v1/lighthouse/lighthouse_v1connect"
)

// Handler implements the generated LighthouseServiceHandler.
type Handler struct {
	lighthouseconnect.UnimplementedLighthouseServiceHandler
	svc    *internallh.Service
	logger *log.Logger
}

// NewHandler builds a lighthouse Handler.
func NewHandler(svc *internallh.Service, logger *log.Logger) *Handler {
	if logger == nil {
		logger = log.Default()
	}
	return &Handler{svc: svc, logger: logger}
}

var _ lighthouseconnect.LighthouseServiceHandler = (*Handler)(nil)

// RunLighthouse scores a scenario's pages (clean skip when unavailable).
func (h *Handler) RunLighthouse(ctx context.Context, req *connect.Request[lighthousev1.RunLighthouseRequest]) (*connect.Response[lighthousev1.RunLighthouseResponse], error) {
	scenario := req.Msg.GetScenario()
	if scenario == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errInvalid("scenario is required"))
	}
	scope := lighthousev1.LighthouseScope_LIGHTHOUSE_SCOPE_CONFIGURED_PAGES
	var res internallh.Result
	var err error
	if req.Msg.RoutePath != "" || req.Msg.ColdLoads != 0 || req.Msg.ReviewedUrl != "" {
		if !localhttp.IsOwner(ctx) {
			return nil, connect.NewError(connect.CodePermissionDenied, errInvalid("reviewed Lighthouse loads require the private owner socket"))
		}
		selection, ok := internallh.SelectRoute(scenario, req.Msg.RoutePath, req.Msg.ReviewedUrl, req.Msg.ColdLoads)
		if !ok || req.Msg.Path != "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errInvalid("supply a local scenario without a directory override and either a canonical route with one or three cold loads or a reviewed URL with one load"))
		}
		scope = lighthousev1.LighthouseScope_LIGHTHOUSE_SCOPE_ANONYMOUS_LANDING
		res, err = h.svc.ScoreRoute(ctx, scenario, selection)
	} else {
		res, err = h.svc.Score(ctx, scenario, req.Msg.GetPath())
	}
	if err != nil {
		h.logger.Printf("lighthouse.RunLighthouse(%s): %v", scenario, err)
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	out := &lighthousev1.RunLighthouseResponse{Scope: scope,
		Scenario:  res.Scenario,
		RoutePath: res.RoutePath,
		ColdLoads: res.ColdLoads,
		Outcome:   outcomeToProto(res.Outcome),
		Reason:    res.Reason,
	}
	for _, p := range res.Pages {
		out.Pages = append(out.Pages, &lighthousev1.PageScore{
			Url:                 p.URL,
			Performance:         p.Performance,
			Accessibility:       p.Accessibility,
			AccessibilityStatus: lighthousev1.LighthouseAccessibilityStatus_LIGHTHOUSE_ACCESSIBILITY_STATUS_OBSERVED_NON_GATING,
			BestPractices:       p.BestPractices,
			Seo:                 p.SEO,
			Violations:          p.Violations,
			ErrorViolations:     p.ErrorViolations,
			LcpMs:               p.LCPMs,
		})
	}
	return connect.NewResponse(out), nil
}

func outcomeToProto(o internallh.Outcome) lighthousev1.LighthouseOutcome {
	switch o {
	case internallh.OutcomeScored:
		return lighthousev1.LighthouseOutcome_LIGHTHOUSE_OUTCOME_SCORED
	case internallh.OutcomeSkipped:
		return lighthousev1.LighthouseOutcome_LIGHTHOUSE_OUTCOME_SKIPPED
	case internallh.OutcomeFailed, internallh.OutcomeConfigurationInvalid, internallh.OutcomeUnavailable:
		return lighthousev1.LighthouseOutcome_LIGHTHOUSE_OUTCOME_FAILED
	default:
		return lighthousev1.LighthouseOutcome_LIGHTHOUSE_OUTCOME_UNSPECIFIED
	}
}

type invalidArg string

func (e invalidArg) Error() string { return string(e) }

func errInvalid(msg string) error { return invalidArg(msg) }
