package jobs

import (
	"strings"
	"testing"
	"time"

	"image-tools/internal/access"
)

func TestLedgerCountsPendingAcrossOwnersAndDoesNotMistakeQuotesForCharges(t *testing.T) {
	m := &Manager{st: newStore(newJobsDB(t))}
	ctx := access.WithOwner(t.Context(), "north")
	now := time.Now()
	earlier := now.Add(-time.Hour)
	for _, j := range []Job{
		{ID: "pending", Owner: "south", State: StateQueued, Payload: []byte(`{"tier":"byok"}`)},
		{ID: "billed", Owner: "north", State: StateSucceeded, Meta: map[string]string{"cost_usd": "0.005"}, FinishedAt: &earlier},
		{ID: "quote", Owner: "north", State: StateSucceeded, Meta: map[string]string{"route_estimated_cost_usd": "1"}, FinishedAt: &now},
		{ID: "failed", Owner: "south", State: StateFailed, Meta: map[string]string{"gateway_evidence": `{"cost_usd":0.01}`}, FinishedAt: &now},
	} {
		j.CreatedAt = earlier
		j.Operation = "test"
		j.Lane = LaneCPU
		if err := m.st.insert(access.WithOwner(ctx, j.Owner), j); err != nil {
			t.Fatal(err)
		}
	}
	active, err := m.ListActive(ctx)
	if err != nil || len(active) != 0 {
		t.Fatalf("ordinary list must stay private %v %v", active, err)
	}
	finished, pending, err := m.CloudLedger(ctx, 2)
	if err != nil || len(pending) != 1 || pending[0].ID != "pending" || len(finished) != 2 || finished[0].ID != "failed" || finished[1].ID != "billed" {
		t.Fatalf("ledger has wrong costs or commitments: %v %v %v", pending, finished, err)
	}
}

func TestLedgerUsesChargeIndexAcrossOwners(t *testing.T) {
	db := newJobsDB(t)
	if err := EnsureOwnerIndexes(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	var id, parent, aux int
	var plan string
	err := db.QueryRowContext(t.Context(), `EXPLAIN QUERY PLAN SELECT id,meta FROM jobs WHERE `+chargeRows+` ORDER BY julianday(finished_at) DESC,id LIMIT 100`).Scan(&id, &parent, &aux, &plan)
	if err != nil || !strings.Contains(plan, "idx_jobs_charges") {
		t.Fatalf("ledger should read only receipts: %s %v", plan, err)
	}
}
