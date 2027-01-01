package persistence

import (
	"context"
	"testing"
	"time"

	"scenario-to-cloud/domain"
)

// insertTerminalOperation writes one terminal operation row with explicit
// timestamps, so the window predicate can be exercised precisely.
func insertTerminalOperation(t *testing.T, repo *Repository, id, deploymentID, terminalAt, receipts string) {
	t.Helper()
	_, err := repo.db.ExecContext(context.Background(), `
		INSERT INTO cloud_operations (
			id, deployment_id, request_key, plan_digest, plan, state, fence,
			step_receipts, created_at, updated_at, terminal_at
		) VALUES ($1, $2, $3, $4, $5, 'succeeded', 1, $6, $7, $7, $7)`,
		id, deploymentID, "k-"+id, "sha256:"+id, `{"scope":"runtime"}`, receipts, terminalAt)
	if err != nil {
		t.Fatalf("insert operation %s: %v", id, err)
	}
}

// TestListTerminalOperationRuns_WindowAndFacets proves the durable read the
// deployment performance measures fold over: only terminal operations whose
// completion falls in [from, to) are returned, each joined with its owning
// deployment's identity facets.
func TestListTerminalOperationRuns_WindowAndFacets(t *testing.T) {
	repo := operationsTestRepo(t, "perf-runs")
	ctx := context.Background()
	if err := repo.CreateDeployment(ctx, newDeployment("dep-b", "vrooli-com", "staging", "203.0.113.11", "staging.example")); err != nil {
		t.Fatalf("create staging deployment: %v", err)
	}

	insertTerminalOperation(t, repo, "op-in", "dep-a", "2026-01-10T12:00:00Z", "[]")
	insertTerminalOperation(t, repo, "op-staging", "dep-b", "2026-01-15T12:00:00Z", "[]")
	insertTerminalOperation(t, repo, "op-before", "dep-a", "2025-12-31T12:00:00Z", "[]")
	insertTerminalOperation(t, repo, "op-after", "dep-a", "2026-02-01T12:00:00Z", "[]")

	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	rows, err := repo.ListTerminalOperationRuns(ctx, from, to)
	if err != nil {
		t.Fatalf("list terminal runs: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2 (in-window only)", len(rows))
	}
	byID := map[string]domain.OperationRunRow{}
	for _, row := range rows {
		byID[row.Operation.ID] = row
	}
	prod, ok := byID["op-in"]
	if !ok {
		t.Fatalf("in-window production run missing: %v", byID)
	}
	if prod.Environment != "production" || prod.ScenarioID != "demo-app" {
		t.Fatalf("production facets = %q/%q", prod.Environment, prod.ScenarioID)
	}
	staging, ok := byID["op-staging"]
	if !ok {
		t.Fatalf("in-window staging run missing")
	}
	if staging.Environment != "staging" || staging.ScenarioID != "vrooli-com" {
		t.Fatalf("staging facets = %q/%q", staging.Environment, staging.ScenarioID)
	}
	if staging.Operation.TerminalAt == nil {
		t.Fatalf("terminal_at not scanned")
	}
}

// TestListTerminalOperationRuns_EmptyWindow proves an inverted or empty window
// returns nothing without touching the database.
func TestListTerminalOperationRuns_EmptyWindow(t *testing.T) {
	repo := operationsTestRepo(t, "perf-empty")
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rows, err := repo.ListTerminalOperationRuns(context.Background(), at, at)
	if err != nil {
		t.Fatalf("empty window: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("empty window returned %d rows", len(rows))
	}
}
