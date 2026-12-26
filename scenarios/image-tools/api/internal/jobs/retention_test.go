package jobs

import (
	"context"
	"testing"
	"time"

	"image-tools/internal/access"
)

func TestRetentionGroupsAllReferencesBeforeTakingOnePage(t *testing.T) {
	db := newJobsDB(t)
	st := newStore(db)
	ctx := t.Context()
	now := time.Now()
	old := now.Add(-90 * 24 * time.Hour)
	recent := now.Add(-time.Hour)
	owner := access.Owner(ctx)
	insert := func(id, ref string, finished time.Time, meta map[string]string) {
		t.Helper()
		job := Job{ID: id, Owner: owner, Operation: "test", State: StateSucceeded, Lane: LaneCPU, CreatedAt: old, FinishedAt: &finished, ResultRef: "out/" + ref, Meta: meta}
		if err := st.insert(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	insert("a", "pinned", old, nil)
	insert("b", "new", old, nil)
	insert("c", "kept", old, nil)
	insert("d", "opened", old, nil)
	insert("e", "selected", old, nil)
	insert("f", "cache", old, nil)
	insert("p", "pinned", old.Add(time.Hour), map[string]string{"retention_pinned": "true"})
	insert("n", "new", recent, nil)
	insert("z", "cache", old.Add(time.Hour), nil)
	if err := KeepOutput(ctx, db, "out/kept"); err != nil {
		t.Fatal(err)
	}
	if err := recordUse(ctx, db, "out/opened", false); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = ClaimOutput(ctx, tx, "rev", "out/selected"); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE output_usage SET last_used=? WHERE ref<>'out/opened'", old.UTC().Format(jobTimeFormat)); err != nil {
		t.Fatal(err)
	}
	for _, limit := range []int{1, 200} {
		got, err := st.listRetentionCandidates(ctx, now.Add(-30*24*time.Hour), limit)
		if err != nil || len(got) != 1 || got[0].ID != "z" || got[0].Owner != owner {
			t.Fatalf("limit=%d candidates=%+v err=%v", limit, got, err)
		}
	}
}

// A shared cleanup request may only project its own pins, even when its
// cache candidates happen to include the same reference from another owner.
// The installation's background sweeper sees both owners in one pass.
func TestOutputUsageProjectsOnlyVisiblePins(t *testing.T) {
	db := newJobsDB(t)
	m := New(db, Config{})
	parent := access.WithOwner(t.Context(), "alice")
	sibling := access.WithOwner(t.Context(), "bob")
	const ref = "out/reused"
	if err := KeepOutput(parent, db, ref); err != nil {
		t.Fatal(err)
	}
	if err := m.TouchOutput(sibling, ref); err != nil {
		t.Fatal(err)
	}
	earlier := time.Now().Add(-time.Hour)
	original := map[string]string{"cost_usd": "0.25"}
	for _, request := range []context.Context{parent, sibling} {
		job := Job{ID: access.Owner(request), Owner: access.Owner(request), State: StateSucceeded, Operation: "fixture", Lane: LaneCPU,
			CreatedAt: earlier, FinishedAt: &earlier, ResultRef: ref, Meta: original}
		if err := m.st.insert(request, job); err != nil {
			t.Fatal(err)
		}
	}
	refs, err := m.ListManagedOutputs(t.Context(), 100)
	if err != nil || len(refs) != 2 {
		t.Fatalf("owner sweep %v %v", refs, err)
	}
	if err = m.OutputUsage(sibling, refs); err != nil {
		t.Fatal(err)
	}
	for _, job := range refs {
		if job.Meta["retention_pinned"] != "" {
			t.Fatalf("shared request observed a different owner's pin on %q", job.Owner)
		}
		if job.FinishedAt.After(earlier) != (job.Owner == access.Owner(sibling)) {
			t.Fatalf("usage leaked across owners: %s %v", job.Owner, job.FinishedAt)
		}
	}
	for i := range refs {
		refs[i].Meta = original
	}
	if err = m.OutputUsage(t.Context(), refs); err != nil {
		t.Fatal(err)
	}
	for _, job := range refs {
		wantPin := job.Owner == access.Owner(parent)
		if (job.Meta["retention_pinned"] == "true") != wantPin || !job.FinishedAt.After(earlier) {
			t.Fatalf("bad projected job %+v", job)
		}
	}
	if original["retention_pinned"] != "" {
		t.Fatal("pin was written into another job's receipt")
	}
	candidates, err := m.ListRetentionCandidates(t.Context(), time.Now().Add(time.Hour), 0)
	if err != nil || len(candidates) != 1 || candidates[0].Owner != access.Owner(sibling) {
		t.Fatalf("candidates %v %v", candidates, err)
	}
	costs, err := m.ListCostRecords(t.Context(), 0)
	if err != nil || len(costs) != 2 {
		t.Fatalf("installation spend records %v %v", costs, err)
	}
}
