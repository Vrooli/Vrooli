// Package lighthouse measures a scenario's UI with sandboxed Chrome and
// the per-page thresholds in .vrooli/lighthouse.json. The experience phase
// owns accessibility verdicts.
package lighthouse

import (
	"context"
	"errors"
)

// Outcome describes whether a Lighthouse run scored or was cleanly skipped.
type Outcome int

const (
	OutcomeUnspecified Outcome = iota
	OutcomeScored
	OutcomeSkipped
	OutcomeFailed
	OutcomeConfigurationInvalid
	OutcomeUnavailable
)

// PageScore is one Lighthouse run against one page. Accessibility is retained as
// an observed score; the API classifies it explicitly as non-gating.
type PageScore struct {
	URL           string
	Performance   float64
	Accessibility float64
	BestPractices float64
	SEO           float64
	LCPMs         *int64
	// Violations holds every threshold breach (error- and warn-level) as a
	// human string, for display and the proto response.
	Violations []string
	// ErrorViolations holds only the error-threshold breaches — the subset that
	// must FAIL the phase (restoring the native perf phase's Lighthouse gating).
	// Warn-level breaches stay in Violations only and do not fail.
	ErrorViolations []string
}

// Result is the outcome of a Lighthouse run.
type Result struct {
	Scenario  string
	RoutePath string
	ColdLoads uint32
	Outcome   Outcome
	Pages     []PageScore
	Reason    string
}

// Runner is the seam that invokes the Lighthouse CLI for a scenario's pages.
// The real implementation shells the CLI; tests drive a fake. An empty result
// with a reason signals a clean skip (CLI absent / no UI URL).
type Runner interface {
	Run(ctx context.Context, scenario, path string) (Result, error)
}

// RouteRunner measures only the selected route. A configured-page runner
// cannot substitute for this narrower operation.
type RouteRunner interface {
	RunRoute(ctx context.Context, scenario string, selection Selection) (Result, error)
}

func (s *Service) ScoreRoute(ctx context.Context, scenario string, selection Selection) (Result, error) {
	if s != nil {
		if r, ok := s.runner.(RouteRunner); ok {
			return r.RunRoute(ctx, scenario, selection)
		}
	}
	return Result{}, errors.New("reviewed Lighthouse loads are unavailable")
}

// Service is the Lighthouse engine.
type Service struct {
	runner Runner
}

// NewService wires a Lighthouse Service over the runner seam.
func NewService(runner Runner) *Service { return &Service{runner: runner} }

// Score runs Lighthouse for a scenario, returning a clean skip when impossible.
func (s *Service) Score(ctx context.Context, scenario, path string) (Result, error) {
	if s == nil {
		return Result{}, errors.New("lighthouse: service not wired")
	}
	if scenario == "" {
		return Result{}, errors.New("lighthouse: scenario is required")
	}
	if s.runner == nil {
		return Result{Scenario: scenario, Outcome: OutcomeSkipped, Reason: "lighthouse runner not wired"}, nil
	}
	res, err := s.runner.Run(ctx, scenario, path)
	if err != nil {
		return Result{}, err
	}
	res.Scenario = scenario
	return res, nil
}
