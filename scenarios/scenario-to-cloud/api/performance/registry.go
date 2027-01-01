package performance

import (
	"context"
	"fmt"
	"time"

	measures "github.com/vrooli/measures-go"

	"scenario-to-cloud/deploymentmetrics"
)

// Method names of the RPCs the measures are bound to. They mirror the manifest
// bindings; cli-health validates that the (service, method) pairs exist and that
// the manifest params match the request message.
const (
	ServiceName = "DeploymentsService"

	DurationMethod = "SummarizeDeploymentDuration"
	DowntimeMethod = "SummarizeDeploymentDowntime"
	SummaryMethod  = "SummarizeDeploymentPerformance"
)

// measureParams is the shared parameter set: the canonical time window plus two
// dynamic-enum identity filters (their value space is supplied at runtime, so
// extraction is constrained rather than best-effort).
func measureParams() map[string]measures.Param {
	return map[string]measures.Param{
		"window": {
			Name:    "window",
			Type:    measures.ParamTypeTimeWindow,
			Default: string(measures.TokenThisMonth),
		},
		"environment": {
			Name:         "environment",
			Type:         measures.ParamTypeEnum,
			ValuesSource: "deployment_environments",
		},
		"scenario_id": {
			Name:         "scenario_id",
			Type:         measures.ParamTypeEnum,
			ValuesSource: "deployment_scenarios",
		},
	}
}

// Declarations returns the three deployment performance measure declarations,
// mirroring the manifest `measure` blocks. They are the runtime serve mirror of
// the manifest SSOT; a test asserts the two stay in sync.
func Declarations() []measures.MeasureDeclaration {
	params := measureParams()
	return []measures.MeasureDeclaration{
		{
			Name:   DurationMeasure,
			Domain: "deployment",
			Intent: "The average total deployment time (wall-clock ms) of terminal deployment operations in a time window.",
			Questions: []string{
				"what is the average deployment time this month",
				"how long do deployments take",
				"average total deployment time last 30 days",
			},
			Params:      params,
			Result:      measures.Result{Kind: measures.ResultScalar, ValueField: "avg_ms", Unit: "ms", SummaryTemplate: "{avg_ms} ms average deployment time ({window})"},
			Effect:      measures.EffectRead,
			RunEligible: true,
			Service:     ServiceName,
			Method:      DurationMethod,
		},
		{
			Name:   DowntimeMeasure,
			Domain: "deployment",
			Intent: "The average measured downtime (wall-clock ms) of terminal cloud deployments in a time window; runs whose downtime is unknown are excluded.",
			Questions: []string{
				"what is the average deployment downtime this month",
				"how much downtime do deployments cause",
				"average downtime for cloud deployments last 30 days",
			},
			Params:      params,
			Result:      measures.Result{Kind: measures.ResultScalar, ValueField: "avg_ms", Unit: "ms", SummaryTemplate: "{avg_ms} ms average deployment downtime ({window})"},
			Effect:      measures.EffectRead,
			RunEligible: true,
			Service:     ServiceName,
			Method:      DowntimeMethod,
		},
		{
			Name:   SummaryMeasure,
			Domain: "deployment",
			Intent: "The count, average, minimum and maximum total deployment time and downtime of terminal deployment operations in a time window.",
			Questions: []string{
				"what are the deployment time and downtime statistics this month",
				"min and max deployment time this month",
				"deployment performance summary last 30 days",
			},
			Params:      params,
			Result:      measures.Result{Kind: measures.ResultTable, ValueField: "statistic", Unit: "ms", SummaryTemplate: "deployment performance over {window}"},
			Effect:      measures.EffectRead,
			RunEligible: true,
			Service:     ServiceName,
			Method:      SummaryMethod,
		},
	}
}

// NewRegistry builds the measures-go serve registry over the durable row source.
// It is mounted at /measures so the measures-health behavioral probe and the
// search-hub execution proxy can answer the declared measures.
func NewRegistry(src deploymentmetrics.RowSource, now func() time.Time) (*measures.Registry, error) {
	if now == nil {
		now = time.Now
	}
	reg := measures.NewRegistry(measures.WithClock(now))
	for _, decl := range Declarations() {
		decl := decl
		if err := reg.Register(decl, computeFunc(src, decl.Name, now)); err != nil {
			return nil, fmt.Errorf("register measure %q: %w", decl.Name, err)
		}
	}
	return reg, nil
}

// computeFunc wires one measure to the shared Summarize query path.
func computeFunc(src deploymentmetrics.RowSource, name string, now func() time.Time) measures.ComputeFunc {
	return func(ctx context.Context, req measures.MeasureRequest) (measures.MeasureResult, error) {
		window, err := WindowFromToken(req.Params["window"], req.Params["environment"], req.Params["scenario_id"], now())
		if err != nil {
			return measures.MeasureResult{}, err
		}
		summary, err := Summarize(ctx, src, window)
		if err != nil {
			return measures.MeasureResult{}, err
		}
		provenance := measures.Provenance{ExecutedQuery: Provenance(summary)}
		switch name {
		case DurationMeasure:
			return measures.MeasureResult{Value: DurationAnswer(summary), Provenance: provenance}, nil
		case DowntimeMeasure:
			return measures.MeasureResult{Value: DowntimeAnswer(summary), Provenance: provenance}, nil
		default:
			return measures.MeasureResult{Fields: SummaryRows(summary), Provenance: provenance}, nil
		}
	}
}
