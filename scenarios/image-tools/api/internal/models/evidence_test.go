package models

import (
	"context"
	"fmt"
	"strings"
	"testing"

	apidb "github.com/vrooli/api-core/database"
	dbtest "github.com/vrooli/api-core/databasetest"
	"image-tools/internal/access"
	"image-tools/internal/evidence"
	"image-tools/internal/measures"
	"image-tools/internal/verdicts"
)

func TestThreeBlindPicksChangeTheNextSelectionWithoutOverridingFitOrPins(t *testing.T) {
	ctx := context.Background()
	d := dbtest.NewSQLite(t)
	if err := apidb.EnsureSchemas(ctx, d, apidb.SchemaProviderFunc(evidence.Schema)); err != nil {
		t.Fatal(err)
	}
	rec := measures.NewRecorder(d)
	registry := testRegistry(t)
	registry.Evidence = evidence.New(d)
	rr := verdicts.NewRatings(d)
	req := SelectRequest{Context: ctx, Operation: "upscale", RightsEvaluator: allowRightsForTest, Host: gpuHost(12)}
	pick := func(want string) {
		t.Helper()
		choice, err := registry.Select(req, func(string) bool { return true })
		if err != nil || choice.Model.ID != want {
			t.Fatalf("selected %s: %v, want %s", choice.Model.ID, err, want)
		}
		if want == "cpu-default" && req.OverrideID == "" && !strings.Contains(choice.Reason, "3 of 3") {
			t.Fatalf("no pick history: %q", choice.Reason)
		}
	}
	pick("gpu-quality")
	for i, dur := range []int64{2400, 19000, 3300} {
		ids := []string{fmt.Sprintf("red-%d", i), fmt.Sprintf("blue-%d", i)}
		for n, id := range ids {
			model := []string{"cpu-default", "gpu-quality"}[n]
			if err := rec.RecordJobTrace(ctx, measures.JobTrace{JobID: id, ModelID: model, Operation: "upscale", State: "succeeded", DurationMS: dur, QueueWaitMS: 500, Tier: "local-cpu", ResultRef: "out/" + id}); err != nil {
				t.Fatal(err)
			}
			if _, err := rr.Rate(ctx, id, 1+n*4, "", "operator"); err != nil {
				t.Fatal(err)
			}
		}
		if err := registry.Evidence.Pick(ctx, ids[0], ids[1], ids[0]); err != nil {
			t.Fatal(err)
		}
		if err := registry.Evidence.Pick(ctx, ids[1], ids[0], ids[0]); err != nil {
			t.Fatal(err)
		}
		if h := registry.Evidence.HistoryFor(ctx, "upscale")["cpu-default"]; h.Wins != i+1 || h.Picks != i+1 {
			t.Fatalf("duplicate vote changed rank: %+v", h)
		}
	}
	pick("cpu-default")
	if got := registry.Evidence.Wait(ctx, "upscale", "cpu-default", "local-cpu"); got != 4 {
		t.Fatalf("median wait=%d", got)
	}
	if got := registry.Evidence.Wait(ctx, "upscale", "cpu-default", "local-gpu"); got != 0 {
		t.Fatalf("different hardware invented a wait: %d", got)
	}
	req.OverrideID = "gpu-quality"
	pick("gpu-quality")
	req.OverrideID = ""
	selected, err := registry.Select(req, func(id string) bool { return id == "gpu-quality" })
	if err != nil || selected.Model.ID != "gpu-quality" {
		t.Fatalf("disabled model chosen: %#v %v", selected, err)
	}
	req.Context = access.WithOwner(ctx, "another")
	pick("gpu-quality")
	if err := registry.Evidence.Pick(req.Context, "red-1", "blue-1", "red-1"); err == nil {
		t.Fatal("another owner rated the result")
	}
	if _, ok, _ := rr.Get(req.Context, "red-1"); ok {
		t.Fatal("private rating visible")
	}
	if _, err := rec.JobTraceByID(req.Context, "red-1"); err == nil {
		t.Fatal("private trace visible")
	}
}

func TestBalancedChoicePrefersExistingWeightsBeforeAnotherDownload(t *testing.T) {
	registry := testRegistry(t)
	req := SelectRequest{Context: context.Background(), Operation: "upscale", RightsEvaluator: allowRightsForTest, Host: gpuHost(12)}
	registry.Installed = func(ctx context.Context, id string) bool { return id == "cpu-default" }
	choice, err := registry.Select(req, func(string) bool { return true })
	if err != nil || choice.Model.ID != "cpu-default" {
		t.Fatalf("suggested an extra download: %+v %v", choice, err)
	}
	req.OverrideID = "gpu-quality"
	pinned, err := registry.Select(req, func(string) bool { return true })
	if err != nil || pinned.Model.ID != "gpu-quality" {
		t.Fatalf("changed an explicit choice: %+v %v", pinned, err)
	}
}
