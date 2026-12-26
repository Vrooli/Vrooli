package database

import (
	"context"
	"testing"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/invocationreadmodel"
	"agent-manager/internal/runsignal"

	"github.com/google/uuid"
)

// TestInvocationReadModelReadersHonourRunScope seeds one Agent Manager run and
// one operator session; with a scope set the cohort returns only runs in it,
// and without one both.
func TestInvocationReadModelReadersHonourRunScope(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()
	repo := &invocationReadModelRepository{db: db}
	now := time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)
	seed := func(id, mode string) {
		if _, err := db.ExecContext(ctx, `INSERT INTO runs (id, execution_mode, status) VALUES (?, ?, 'complete')`, id, mode); err != nil {
			t.Fatal(err)
		}
		started, ended := now, now.Add(time.Minute)
		fact := invocationreadmodel.Fact{InvocationFact: runsignal.InvocationFact{Version: "v1", CallEventID: id + "-call", ToolName: "shell", Ownership: "external", Outcome: "success", Fingerprint: id, Availability: "available"}, RunID: id, OccurredAt: now, TimeBasis: "call_event", RunStatus: "complete"}
		run := invocationreadmodel.RunFact{RunID: id, OccurredAt: ended, CreatedAt: started, StartedAt: &started, EndedAt: &ended, DurationMS: 60000, Status: "complete", TotalTokens: 10, CostTimeBasis: "ended_at", ProjectedAt: now}
		if err := repo.ReplaceProjection(ctx, []invocationreadmodel.Fact{fact}, nil, invocationreadmodel.Watermark{RunID: id, LastEventID: id + "-call", LastEventAt: now, ClassifierVersion: "v1", ProjectedAt: now}, run); err != nil {
			t.Fatal(err)
		}
	}
	seed("in-scope", "headless")
	seed("out-of-scope", "interactive")

	base := invocationreadmodel.Filter{From: &now, To: ptrTime(now.Add(time.Hour))}
	scoped := base
	scoped.Scope = invocationreadmodel.ScopeAgentManager
	check := func(name string, f invocationreadmodel.Filter, want int) {
		t.Helper()
		ids := func(c invocationreadmodel.Cohort, err error) int {
			if err != nil {
				t.Fatal(err)
			}
			return c.MatchedRuns
		}
		if got := ids(repo.Cohort(ctx, f, 10)); got != want {
			t.Errorf("%s fact cohort runs=%d want %d", name, got, want)
		}
	}
	check("scoped", scoped, 1)
	check("unscoped", base, 2)
	cohort, err := repo.Cohort(ctx, scoped, 10)
	if err != nil || len(cohort.RunIDs) != 1 || cohort.RunIDs[0] != "in-scope" {
		t.Fatalf("scoped cohort=%+v err=%v", cohort, err)
	}
}

func TestTimestampFallbackInvocationRemainsVisibleInItsTimeWindow(t *testing.T) {
	db := setupTestDB(t)
	repo := &invocationReadModelRepository{db: db}
	ctx := context.Background()
	projectedAt := time.Date(2026, 11, 27, 6, 0, 0, 0, time.UTC)
	runID := uuid.New()
	run := &domain.Run{ID: runID, Status: domain.RunStatusComplete}
	call := domain.NewToolCallEvent(runID, "shell", "missing-time", map[string]any{"command": "agent-manager run list"})
	call.Timestamp = time.Time{}
	facts, watermark := invocationreadmodel.Project(run, []*domain.RunEvent{call}, projectedAt, nil)
	if len(facts) != 1 || !facts[0].OccurredAt.Equal(projectedAt) || facts[0].TimeBasis != "projection_time" {
		t.Fatalf("projected facts=%+v, want one explicit fallback-time fact", facts)
	}
	if !watermark.LastEventAt.IsZero() {
		t.Fatalf("watermark changed source event time: %+v", watermark)
	}
	if err := repo.Replace(ctx, facts, watermark); err != nil {
		t.Fatalf("persist projection: %v", err)
	}
	stored, err := repo.Watermark(ctx, runID.String())
	if err != nil || stored == nil || stored.LastEventID != call.ID.String() || !stored.LastEventAt.IsZero() || !stored.ProjectedAt.Equal(projectedAt) {
		t.Fatalf("stored watermark=%+v err=%v, want source identity/time and projection time preserved", stored, err)
	}

	query := func(from, to time.Time) int {
		t.Helper()
		cohort, err := repo.Cohort(ctx, invocationreadmodel.Filter{From: &from, To: &to}, 10)
		if err != nil {
			t.Fatal(err)
		}
		return cohort.MatchedRuns
	}
	if got := query(projectedAt, projectedAt.Add(time.Hour)); got != 1 {
		t.Fatalf("fallback time window matched %d runs, want 1", got)
	}
	if got := query(projectedAt.Add(time.Hour), projectedAt.Add(2*time.Hour)); got != 0 {
		t.Fatalf("unrelated time window matched %d runs, want 0", got)
	}
}
