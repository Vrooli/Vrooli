package evidence_test

import (
	"context"
	"fmt"
	"testing"

	apidb "github.com/vrooli/api-core/database"
	dbtest "github.com/vrooli/api-core/databasetest"
	"image-tools/internal/access"
	"image-tools/internal/evidence"
	"image-tools/internal/measures"
)

func TestIncompleteEvaluationAndRefusalDoNotAlterModelRank(t *testing.T) {
	ctx := context.Background()
	db := dbtest.NewSQLite(t)
	if err := apidb.EnsureSchemas(ctx, db, apidb.SchemaProviderFunc(evidence.Schema)); err != nil {
		t.Fatal(err)
	}
	store := evidence.New(db)
	rec := measures.NewRecorder(db)
	for _, id := range []string{"one", "two", "three"} {
		if err := rec.RecordJobTrace(ctx, measures.JobTrace{JobID: id, ModelID: "model", State: "failed", Operation: "upscale", FailureKind: "refused"}); err != nil {
			t.Fatal(err)
		}
	}
	meta := map[string]string{"evaluated_model": "model", "evaluated_operation": "upscale", "quality_complete": "false", "quality_report_sha256": "verified", "quality_passed": "true"}
	check := func(id string, want int) {
		t.Helper()
		if err := store.ObserveQuality(ctx, id, "report.json", meta); err != nil {
			t.Fatal(err)
		}
		rank, note := store.HistoryFor(ctx, "upscale")["model"].Rank()
		if rank != want {
			t.Errorf("%s rank=%d reason=%s want=%d", id, rank, note, want)
		}
	}
	check("partial", 0)
	meta["quality_complete"] = "true"
	check("single", 0)
	meta["quality_promotion_eligible"] = "true"
	check("promote", 4)
	meta["quality_passed"] = "false"
	check("miss", -4)
	if rank, _ := store.HistoryFor(access.WithOwner(ctx, "someone else"), "upscale")["model"].Rank(); rank != 0 {
		t.Fatal("private receipt leaked")
	}
}

func TestModelUsageIsPrivate(t *testing.T) {
	ctx := context.Background()
	db := dbtest.NewSQLite(t)
	if err := apidb.EnsureSchemas(ctx, db, apidb.SchemaProviderFunc(evidence.Schema)); err != nil {
		t.Fatal(err)
	}
	rec := measures.NewRecorder(db)
	for _, op := range []string{"upscale", "ocr"} {
		if err := rec.RecordJobTrace(access.WithOwner(ctx, op), measures.JobTrace{JobID: op, ModelID: "flex", State: "succeeded", Operation: op}); err != nil {
			t.Fatal(err)
		}
	}
	for _, op := range []string{"upscale", "ocr"} {
		result, err := rec.ModelUsageSummary(access.WithOwner(ctx, op), "flex")
		if err != nil || len(result) != 1 || result[0].LastOperation != op || result[0].SuccessfulJobs != 1 {
			t.Fatalf("private activity in summary %+v %v", result, err)
		}
	}
}

func TestAgentComparisonsCannotDisplaceOwnersBlindChoices(t *testing.T) {
	ctx := context.Background()
	db := dbtest.NewSQLite(t)
	if err := apidb.EnsureSchemas(ctx, db, apidb.SchemaProviderFunc(evidence.Schema)); err != nil {
		t.Fatal(err)
	}
	rec := measures.NewRecorder(db)
	store := evidence.New(db)
	for i := 0; i < 25; i++ {
		left, right := fmt.Sprint("a-", i), fmt.Sprint("b-", i)
		for id, model := range map[string]string{left: "a", right: "b"} {
			if err := rec.RecordJobTrace(ctx, measures.JobTrace{JobID: id, ModelID: model, State: "succeeded", ResultRef: id + ".png", Operation: "upscale"}); err != nil {
				t.Fatal(err)
			}
		}
		voter, winner := ctx, left
		if i >= 3 {
			voter = access.WithCaller(ctx, access.Actor{Kind: "agent"})
			winner = right
		}
		if err := store.Pick(voter, left, right, winner); err != nil {
			t.Fatal(err)
		}
	}
	history := store.HistoryFor(ctx, "upscale")
	a, _ := history["a"].Rank()
	b, _ := history["b"].Rank()
	if history["a"].Wins != 3 || a <= b {
		t.Fatalf("agent displaced a person's choices: %+v", history)
	}
}
