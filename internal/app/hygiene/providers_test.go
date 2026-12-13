package hygiene

import (
	"context"
	"sync"
	"testing"
	"time"
)

type overBudgetProvider struct{}

func (overBudgetProvider) ID() string            { return "slow" }
func (overBudgetProvider) Budget() time.Duration { return time.Millisecond }
func (overBudgetProvider) Run(context.Context, Request, *Report) error {
	time.Sleep(5 * time.Millisecond)
	return nil
}

func TestRegistryBlocksOnProviderBudgetOverrun(t *testing.T) {
	var report Report
	if err := NewRegistry(overBudgetProvider{}).Run(context.Background(), Request{}, &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Findings) != 1 || report.Findings[0].Severity != SeverityError {
		t.Fatalf("findings = %#v", report.Findings)
	}
	if report.Findings[0].Code != "hygiene_provider_budget_slow" {
		t.Fatalf("finding = %#v", report.Findings[0])
	}
	if len(report.Checks) != 1 || report.Checks[0].Passed || report.Checks[0].Severity != SeverityError {
		t.Fatalf("budget check = %#v, want an explicitly failed blocking check", report.Checks)
	}
}

type barrierProvider struct {
	id      string
	started chan<- string
	release <-chan struct{}
}

func (p barrierProvider) ID() string { return p.id }

func (p barrierProvider) Run(_ context.Context, _ Request, report *Report) error {
	p.started <- p.id
	<-p.release
	report.addCheck(p.id, true, SeverityInfo, "complete")
	return nil
}

func TestRegistryRunsIndependentProvidersConcurrentlyAndMergesInOrder(t *testing.T) {
	started := make(chan string, 2)
	release := make(chan struct{})
	registry := NewRegistry(
		barrierProvider{id: "first", started: started, release: release},
		barrierProvider{id: "second", started: started, release: release},
	)
	var report Report
	var runErr error
	var done sync.WaitGroup
	done.Add(1)
	go func() {
		defer done.Done()
		runErr = registry.RunConcurrent(context.Background(), Request{}, &report)
	}()

	seen := map[string]bool{}
	for range 2 {
		select {
		case id := <-started:
			seen[id] = true
		case <-time.After(time.Second):
			close(release)
			done.Wait()
			t.Fatal("providers did not start concurrently")
		}
	}
	close(release)
	done.Wait()
	if runErr != nil {
		t.Fatalf("RunConcurrent: %v", runErr)
	}
	if !seen["first"] || !seen["second"] {
		t.Fatalf("started providers = %v", seen)
	}
	if len(report.Checks) != 2 || report.Checks[0].Name != "first" || report.Checks[1].Name != "second" {
		t.Fatalf("checks merged in nondeterministic order: %#v", report.Checks)
	}
}
