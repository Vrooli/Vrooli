package hygiene

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/tuning"
)

// Provider is one registered hygiene check surface. Providers append their
// checks/findings/actions into the shared report so the root hygiene command can
// aggregate scenario- or domain-specific hygiene without hardcoding every rule
// in Service.Run.
type Provider interface {
	ID() string
	Run(ctx context.Context, req Request, report *Report) error
}

// BudgetedProvider declares a provider's maximum runtime. The registry applies
// the lower of this limit and the shared hygiene execution budget.
type BudgetedProvider interface {
	Provider
	Budget() time.Duration
}

// Registry owns the ordered hygiene provider set.
type Registry struct {
	order    []string
	provider map[string]Provider
}

func NewRegistry(providers ...Provider) Registry {
	r := Registry{provider: map[string]Provider{}}
	for _, p := range providers {
		r.Register(p)
	}
	return r
}

func (r *Registry) Register(p Provider) {
	if p == nil || p.ID() == "" {
		return
	}
	id := p.ID()
	if _, exists := r.provider[id]; !exists {
		r.order = append(r.order, id)
	}
	r.provider[id] = p
}

func (r Registry) Run(ctx context.Context, req Request, report *Report, ids ...string) error {
	providers, err := r.selected(ids)
	if err != nil {
		return err
	}
	for _, p := range providers {
		if err := runProvider(ctx, req, report, p); err != nil {
			return err
		}
	}
	return nil
}

// RunConcurrent executes independent providers against private report fragments
// and merges them in registration order. Providers therefore cannot race on the
// aggregate report, and JSON output stays stable between runs.
func (r Registry) RunConcurrent(ctx context.Context, req Request, report *Report, ids ...string) error {
	providers, err := r.selected(ids)
	if err != nil {
		return err
	}
	type result struct {
		report Report
		err    error
	}
	results := make([]result, len(providers))
	var workers sync.WaitGroup
	for i, provider := range providers {
		workers.Add(1)
		go func(index int, provider Provider) {
			defer workers.Done()
			fragment := Report{Root: report.Root, Success: true}
			results[index] = result{report: fragment}
			results[index].err = runProvider(ctx, req, &results[index].report, provider)
		}(i, provider)
	}
	workers.Wait()

	for i, result := range results {
		mergeProviderReport(report, result.report)
		if result.err != nil {
			message := fmt.Sprintf("Hygiene provider %s failed: %v", providers[i].ID(), result.err)
			report.addCheck("hygiene_provider_"+providers[i].ID(), false, SeverityError, message)
			report.addFinding(Finding{
				Severity:   SeverityError,
				Code:       "hygiene_provider_failed",
				Message:    message,
				Why:        "A provider error leaves its check incomplete and must remain visible in the hygiene report.",
				Fixability: FixabilityGuided,
			})
		}
	}
	return nil
}

func (r Registry) selected(ids []string) ([]Provider, error) {
	if len(ids) == 0 {
		ids = r.order
	}
	providers := make([]Provider, 0, len(ids))
	for _, id := range ids {
		provider, ok := r.provider[id]
		if !ok {
			return nil, fmt.Errorf("hygiene provider %q is not registered", id)
		}
		providers = append(providers, provider)
	}
	return providers, nil
}

func runProvider(ctx context.Context, req Request, report *Report, provider Provider) error {
	if ctx == nil {
		ctx = context.Background()
	}
	providerCtx := ctx
	var cancel context.CancelFunc
	executionBudget := tuning.HygieneProviderExecutionBudget()
	if budget, ok := provider.(BudgetedProvider); ok && budget.Budget() > 0 && budget.Budget() < executionBudget {
		executionBudget = budget.Budget()
	}
	if executionBudget > 0 {
		providerCtx, cancel = context.WithTimeout(ctx, executionBudget)
		defer cancel()
	}
	started := time.Now()
	err := provider.Run(providerCtx, req, report)
	if time.Since(started) > executionBudget {
		elapsed := time.Since(started).Round(time.Millisecond)
		message := fmt.Sprintf("Hygiene provider %s exceeded its %s budget (%s); its result may be incomplete", provider.ID(), executionBudget, elapsed)
		report.addCheck("hygiene_provider_budget_"+provider.ID(), false, SeverityError, message)
		report.addFinding(Finding{Severity: SeverityError, Code: "hygiene_provider_budget_" + provider.ID(), Message: message, Why: "A timed-out hygiene provider cannot certify its check; report the incomplete result instead of passing silently."})
		if providerCtx.Err() == context.DeadlineExceeded {
			err = nil
		}
	}
	return err
}

func mergeProviderReport(dst *Report, src Report) {
	dst.Checks = append(dst.Checks, src.Checks...)
	dst.Findings = append(dst.Findings, src.Findings...)
	dst.Actions = append(dst.Actions, src.Actions...)
	dst.PlanCandidates = append(dst.PlanCandidates, src.PlanCandidates...)
	dst.FixesApplied = append(dst.FixesApplied, src.FixesApplied...)
	dst.PlanReconcileOutcomes = append(dst.PlanReconcileOutcomes, src.PlanReconcileOutcomes...)
	dst.ConfigFixes = append(dst.ConfigFixes, src.ConfigFixes...)
	if src.Contract.Success || len(src.Contract.Report.Checks) > 0 || len(src.Contract.Findings) > 0 {
		dst.Contract = src.Contract
	}
	if src.SharedDrift != nil {
		dst.SharedDrift = src.SharedDrift
	}
}
