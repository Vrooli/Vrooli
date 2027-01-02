package capacity

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	engine "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

// A resource that claims with its manifest ladder (the companion path) is
// granted the sized ladder, and the claim list shows the basis and declared
// amount beside the granted amount.
func TestCompanionClaimIsSizedAndListShowsItsBasis(t *testing.T) {
	ctx := context.Background()
	svc := testService(t, gpuSnapshot(16, 0), nil)
	manifest := filepath.Join(svc.SourceRoot, "resources", "model", "resource.json")
	if err := os.MkdirAll(filepath.Dir(manifest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, []byte(`{"acceleration":{"backends":["cuda","cpu"],"claim":{"resource_kind":"vram","default_preferred_bytes":2147483648,"floor_bytes":0,"default_priority":"service","confidence":"estimated","profile":{"steps":[{"label":"gpu","default_amount_bytes":2147483648},{"label":"cpu","default_amount_bytes":0}]}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := svc.openStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sqlite := store.(*engine.SQLiteStore)
	if _, err := sqlite.SetPolicyKey(ctx, "sizing_settle_samples", "2"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := sqlite.RecordFootprint(ctx, engine.FootprintObservation{Resource: "model", Rung: "gpu", Bytes: gib(1), Source: engine.FootprintSourceMeasured}); err != nil {
			t.Fatal(err)
		}
	}
	store.Close()

	out, err := svc.Claim(ctx, ClaimRequest{
		OwnerKind: engine.OwnerKindResource, OwnerID: "model", ResourceKind: engine.ResourceKindVRAM,
		PreferredBytes: gib(2), PriorityTier: "service", NoReclaim: true,
		ProfileJSON: `{"steps":[{"label":"gpu","amount_bytes":2147483648},{"label":"cpu","amount_bytes":0}]}`,
	})
	sized := kernel.WithHeadroom(engine.DefaultSizingHeadroomPct, gib(1))
	if err != nil || out.Claim.AmountBytes != sized {
		t.Fatalf("claim = %+v, %v; want the settled footprint's %d", out, err, sized)
	}

	list, err := svc.List(ctx, ListRequest{})
	if err != nil || len(list.Claims) != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	view := list.Claims[0]
	if view.Basis != string(kernel.Measured) || view.Rung != "gpu" || view.DeclaredBytes == nil || *view.DeclaredBytes != gib(2) || view.SizedBytes == nil || *view.SizedBytes != sized {
		t.Fatalf("claim view = %+v; want gpu rung measured at %d, declared %d", view, sized, gib(2))
	}
}

// An operation RAM claim lists its declared literal and sized amount, and its
// process-tree footprint is shown as partial evidence that only raises.
func TestOperationClaimListsPartialBasis(t *testing.T) {
	ctx := context.Background()
	svc := testService(t, gpuSnapshot(16, 0), nil)
	store, err := svc.openStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sqlite := store.(*engine.SQLiteStore)
	for _, row := range []engine.FootprintObservation{
		{Resource: "forge", Rung: engine.FootprintRungOperation, Bytes: gib(2), Source: engine.FootprintSourceMeasured},
		{Resource: "model", Rung: "gpu", Bytes: gib(1), Source: engine.FootprintSourceMeasured},
	} {
		if _, err := sqlite.RecordFootprint(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	sized := kernel.WithHeadroom(engine.DefaultSizingHeadroomPct, gib(2))
	if _, err := sqlite.CreateClaim(ctx, engine.CapacityClaim{OwnerKind: engine.OwnerKindOp, OwnerID: "forge:job-1", ResourceKind: engine.ResourceKindRAM,
		AmountBytes: sized, PreferredBytes: gib(1), FloorBytes: sized, Priority: engine.PriorityBatch, Status: engine.StatusGranted}, time.Hour); err != nil {
		t.Fatal(err) // the shape AdmitWork records: the literal as preferred, the grant as floor
	}
	store.Close()

	list, err := svc.List(ctx, ListRequest{})
	if err != nil || len(list.Claims) != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	view := list.Claims[0]
	if view.Rung != engine.FootprintRungOperation || view.Basis != string(kernel.Sourced) || !view.BasisPartial || view.DeclaredBytes == nil || *view.DeclaredBytes != gib(1) || view.SizedBytes == nil || *view.SizedBytes != sized {
		t.Fatalf("operation claim view = %+v; want rung operation, sourced and partial, declared 1 GiB, sized %d", view, sized)
	}
	footprints, err := svc.Footprint(ctx, FootprintRequest{Action: "list"})
	if err != nil || len(footprints.Footprints) != 2 {
		t.Fatalf("footprints = %+v, %v", footprints, err)
	}
	for _, row := range footprints.Footprints {
		if row.Partial != (row.Rung == engine.FootprintRungOperation) {
			t.Fatalf("footprint %s/%s partial=%t; only the operation row is partial", row.Resource, row.Rung, row.Partial)
		}
	}
}
