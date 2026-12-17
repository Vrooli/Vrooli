// Package measures reads browser execution quality from the execution index.
package measures

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"connectrpc.com/connect"
	"github.com/go-chi/chi/v5"
	"github.com/vrooli/api-core/connectx"
	coredb "github.com/vrooli/api-core/database"
	measurelib "github.com/vrooli/measures-go"
	basmeasuresv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/measures"
	basmeasuresconnect "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/measures/measuresv1connect"
	sharedmeasuresv1 "github.com/vrooli/vrooli/packages/proto/gen/go/measures/v1"
)

const (
	ExecutionSuccessRate = "executions.pass-rate"
	ExecutionDurationP95 = "executions.p95-duration"
	StepFailureRate      = "execution_metrics.step-failure-rate"
	SelectorFailureRate  = "telemetry.selector-failure-rate"
)

// Metrics is the narrow aggregate seam used by both transports.
type Metrics interface {
	Aggregate(context.Context, time.Time, time.Time) (Aggregate, error)
}

type Aggregate struct {
	TerminalExecutions   int64
	SuccessfulExecutions int64
	DurationP95Ms        float64
	StepCount            int64
	FailedSteps          int64
	SelectorAttempts     int64
	FailedSelectors      int64
}

type SQLRepository struct{ db *coredb.RoutedDB }

func NewSQLRepository(db *coredb.RoutedDB) *SQLRepository { return &SQLRepository{db: db} }

// Terminal executions and their observations share a creation window.
// Historical rows without observations still contribute execution status and
// duration. An incomplete counter tuple never supplies a numerator or denominator.
const aggregateSQL = `WITH terminal AS (
  SELECT status, (julianday(completed_at) - julianday(started_at)) * 86400000.0 AS duration_ms,
         observed_steps, failed_steps, selector_attempts, failed_selectors
  FROM executions
  WHERE status IN ('completed', 'failed')
    AND julianday(created_at) >= julianday(?) AND julianday(created_at) < julianday(?)
), observations AS (
  SELECT COALESCE(SUM(observed_steps), 0), COALESCE(SUM(failed_steps), 0),
         COALESCE(SUM(selector_attempts), 0), COALESCE(SUM(failed_selectors), 0)
  FROM terminal
  WHERE observed_steps > 0 AND failed_steps BETWEEN 0 AND observed_steps
    AND failed_selectors BETWEEN 0 AND failed_steps
    AND selector_attempts BETWEEN failed_selectors AND observed_steps - failed_steps + failed_selectors
), duration_ranked AS (
  SELECT duration_ms, ROW_NUMBER() OVER (ORDER BY duration_ms) AS rn,
         COUNT(*) OVER () AS total
  FROM terminal
  WHERE status = 'completed' AND duration_ms >= 0
)
SELECT
  (SELECT COUNT(*) FROM terminal),
  (SELECT COUNT(*) FROM terminal WHERE status = 'completed'),
  COALESCE((SELECT duration_ms FROM duration_ranked WHERE rn = (95 * total + 99) / 100), 0),
  observations.*
FROM observations`

func (r *SQLRepository) Aggregate(ctx context.Context, from, to time.Time) (Aggregate, error) {
	if r == nil || r.db == nil {
		return Aggregate{}, fmt.Errorf("browser measures repository is not configured")
	}
	lo, hi := from.UTC().Format(time.RFC3339Nano), to.UTC().Format(time.RFC3339Nano)
	var a Aggregate
	err := r.db.QueryRowContext(ctx, aggregateSQL, lo, hi).Scan(
		&a.TerminalExecutions, &a.SuccessfulExecutions, &a.DurationP95Ms,
		&a.StepCount, &a.FailedSteps, &a.SelectorAttempts, &a.FailedSelectors,
	)
	return a, err
}

func ratio(n, d int64) float64 {
	if d == 0 {
		return 0
	}
	return float64(n) / float64(d)
}

type spec struct {
	decl        measurelib.MeasureDeclaration
	value       func(Aggregate) string
	denominator func(Aggregate) int64
}

func specs() []spec {
	params := func() map[string]measurelib.Param {
		return map[string]measurelib.Param{"window": {Name: "window", Type: measurelib.ParamTypeTimeWindow, Default: string(measurelib.TokenThisWeek)}}
	}
	return []spec{
		{measurelib.MeasureDeclaration{Name: ExecutionSuccessRate, Scenario: "device-control", Domain: "executions", Intent: "Fraction of terminal browser executions that completed successfully.", Questions: []string{"what is the browser execution pass rate", "how often do browser executions succeed", "what fraction of executions passed"}, Params: params(), Result: measurelib.Result{Kind: measurelib.ResultScalar, ValueField: "rate", Unit: "ratio", SummaryTemplate: "{rate} execution pass rate ({window})"}, Effect: measurelib.EffectRead, RunEligible: true}, func(a Aggregate) string {
			return strconv.FormatFloat(ratio(a.SuccessfulExecutions, a.TerminalExecutions), 'f', -1, 64)
		}, func(a Aggregate) int64 { return a.TerminalExecutions }},
		{measurelib.MeasureDeclaration{Name: ExecutionDurationP95, Scenario: "device-control", Domain: "executions", Intent: "95th percentile duration of completed browser executions.", Questions: []string{"what is the p95 browser execution duration", "how long do browser executions take", "what is the slowest typical browser execution"}, Params: params(), Result: measurelib.Result{Kind: measurelib.ResultScalar, ValueField: "durationMs", Unit: "milliseconds", SummaryTemplate: "{durationMs} ms p95 execution duration ({window})"}, Effect: measurelib.EffectRead, RunEligible: true}, func(a Aggregate) string { return strconv.FormatFloat(a.DurationP95Ms, 'f', -1, 64) }, nil},
		{measurelib.MeasureDeclaration{Name: StepFailureRate, Scenario: "device-control", Domain: "execution_metrics", Intent: "Fraction of observed steps that failed after retries.", Questions: []string{"what is the browser step failure rate", "how many execution steps fail", "are browser workflow steps failing"}, Params: params(), Result: measurelib.Result{Kind: measurelib.ResultScalar, ValueField: "rate", Unit: "ratio", SummaryTemplate: "{rate} step failure rate ({window})"}, Effect: measurelib.EffectRead, RunEligible: true}, func(a Aggregate) string { return strconv.FormatFloat(ratio(a.FailedSteps, a.StepCount), 'f', -1, 64) }, func(a Aggregate) int64 { return a.StepCount }},
		{measurelib.MeasureDeclaration{Name: SelectorFailureRate, Scenario: "device-control", Domain: "telemetry", Intent: "Fraction of observed selector-targeted steps that failed after retries.", Questions: []string{"what is the selector failure rate", "how often do browser selectors fail", "are locator interactions failing"}, Params: params(), Result: measurelib.Result{Kind: measurelib.ResultScalar, ValueField: "rate", Unit: "ratio", SummaryTemplate: "{rate} selector failure rate ({window})"}, Effect: measurelib.EffectRead, RunEligible: true}, func(a Aggregate) string {
			return strconv.FormatFloat(ratio(a.FailedSelectors, a.SelectorAttempts), 'f', -1, 64)
		}, func(a Aggregate) int64 { return a.SelectorAttempts }},
	}
}

func unavailableError(name string) error {
	return fmt.Errorf("measure %q is unavailable: no observations in the selected time window", name)
}

func resolveWindow(tw *sharedmeasuresv1.TimeWindow, now time.Time) (measurelib.Range, error) {
	if tw == nil || tw.GetWindow() == nil {
		return measurelib.ResolveToken(measurelib.TokenThisWeek, now, time.UTC)
	}
	return measurelib.ResolveTimeWindow(tw, now, time.UTC)
}

func declarationRegistry(m Metrics, now func() time.Time) (*measurelib.Registry, error) {
	if now == nil {
		now = time.Now
	}
	r := measurelib.NewRegistry(measurelib.WithClock(now))
	for _, s := range specs() {
		s := s
		if err := r.Register(s.decl, func(ctx context.Context, req measurelib.MeasureRequest) (measurelib.MeasureResult, error) {
			rng, err := measurelib.ResolveToken(measurelib.TimeWindowToken(req.Params["window"]), now(), time.UTC)
			if err != nil {
				return measurelib.MeasureResult{}, err
			}
			a, err := m.Aggregate(ctx, rng.From, rng.To)
			if err != nil {
				return measurelib.MeasureResult{}, err
			}
			if s.denominator != nil && s.denominator(a) == 0 {
				return measurelib.MeasureResult{}, unavailableError(s.decl.Name)
			}
			return measurelib.MeasureResult{Value: s.value(a), Provenance: measurelib.Provenance{ExecutedQuery: "Terminal browser executions created in [from,to) and their recorded step outcomes"}}, nil
		}); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// Handler is the typed Connect implementation. The serve registry is exposed
// by Mount, which keeps both transports on the same Metrics seam.
type Handler struct {
	metrics Metrics
	now     func() time.Time
}

func (h *Handler) value(ctx context.Context, name string, tw *sharedmeasuresv1.TimeWindow) (float64, error) {
	rng, err := resolveWindow(tw, h.now())
	if err != nil {
		return 0, connect.NewError(connect.CodeInvalidArgument, err)
	}
	a, err := h.metrics.Aggregate(ctx, rng.From, rng.To)
	if err != nil {
		return 0, connect.NewError(connect.CodeInternal, err)
	}
	for _, s := range specs() {
		if s.decl.Name == name {
			if s.denominator != nil && s.denominator(a) == 0 {
				return 0, connect.NewError(connect.CodeFailedPrecondition, unavailableError(name))
			}
			v, e := strconv.ParseFloat(s.value(a), 64)
			return v, e
		}
	}
	return 0, connect.NewError(connect.CodeNotFound, fmt.Errorf("unknown measure %q", name))
}

func (h *Handler) ExecutionSuccessRate(ctx context.Context, req *connect.Request[basmeasuresv1.MeasureRequest]) (*connect.Response[basmeasuresv1.RateResponse], error) {
	v, e := h.value(ctx, ExecutionSuccessRate, req.Msg.GetWindow())
	if e != nil {
		return nil, e
	}
	return connect.NewResponse(&basmeasuresv1.RateResponse{Rate: v}), nil
}

func (h *Handler) ExecutionDurationP95(ctx context.Context, req *connect.Request[basmeasuresv1.MeasureRequest]) (*connect.Response[basmeasuresv1.DurationResponse], error) {
	v, e := h.value(ctx, ExecutionDurationP95, req.Msg.GetWindow())
	if e != nil {
		return nil, e
	}
	return connect.NewResponse(&basmeasuresv1.DurationResponse{DurationMs: v}), nil
}

func (h *Handler) StepFailureRate(ctx context.Context, req *connect.Request[basmeasuresv1.MeasureRequest]) (*connect.Response[basmeasuresv1.RateResponse], error) {
	v, e := h.value(ctx, StepFailureRate, req.Msg.GetWindow())
	if e != nil {
		return nil, e
	}
	return connect.NewResponse(&basmeasuresv1.RateResponse{Rate: v}), nil
}

func (h *Handler) SelectorFailureRate(ctx context.Context, req *connect.Request[basmeasuresv1.MeasureRequest]) (*connect.Response[basmeasuresv1.RateResponse], error) {
	v, e := h.value(ctx, SelectorFailureRate, req.Msg.GetWindow())
	if e != nil {
		return nil, e
	}
	return connect.NewResponse(&basmeasuresv1.RateResponse{Rate: v}), nil
}

func ServeMount(db *coredb.RoutedDB, now func() time.Time) (connectx.ServiceMount, error) {
	if now == nil {
		now = time.Now
	}
	metrics := NewSQLRepository(db)
	path, connectHandler := basmeasuresconnect.NewMeasuresServiceHandler(&Handler{metrics: metrics, now: now})
	return connectx.ServiceMount{Path: path, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { connectHandler.ServeHTTP(w, r) })}, nil
}

// MountHTTP adds the framework-agnostic /measures registry to a chi router.
func MountHTTP(r chi.Router, db *coredb.RoutedDB, now func() time.Time) error {
	if now == nil {
		now = time.Now
	}
	registry, err := declarationRegistry(NewSQLRepository(db), now)
	if err != nil {
		return err
	}
	r.Mount("/measures", http.StripPrefix("/measures", registry.Handler()))
	return nil
}
