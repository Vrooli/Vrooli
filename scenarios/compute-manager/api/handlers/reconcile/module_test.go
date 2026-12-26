package reconcile

import (
	"context"
	"database/sql"
	"testing"

	"compute-manager/internal/provider"
	internalreconcile "compute-manager/internal/reconcile"
	"compute-manager/internal/store"
	"connectrpc.com/connect"
	reconcilev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/reconcile"
	_ "modernc.org/sqlite"
)

func TestSweepRunnerPersistsBothDirectionsWithoutDestroyingProvider(t *testing.T) { // [REQ:COMPUTEM-P0-003]
	db, err := sql.Open("sqlite", "file:reconcile-runner?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(store.Schema() + `INSERT INTO instances(provider,id,provider_instance_id,state,reservation_id,created_at,expires_at,tenant) VALUES
 ('other','other-id','missing-1','running','foreign','2026-09-04T02:00:00Z','','owner'),
 ('fake','local-1','missing-1','unknown','reservation-1','2026-09-04T02:00:00Z','','owner');
 INSERT INTO release_operations VALUES ('release-test-key','owner','local-1','fake','missing-1','release','ambiguous','','','');`)
	if err != nil {
		t.Fatal(err)
	}
	fake := &provider.Fake{}
	providerInstance, err := fake.Create(context.Background(), provider.Spec{Region: "fsn1", Size: "small"})
	if err != nil {
		t.Fatal(err)
	}
	settled := ""
	runner := SweepRunner(db, internalreconcile.Service{Provider: fake}, func(_ context.Context, reservationID string, _ float64) error {
		settled = reservationID
		return nil
	})
	findings, err := runner(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 2 || settled != "reservation-1" {
		t.Fatalf("findings=%#v settled=%q; want both directions and settlement", findings, settled)
	}
	var state string
	if err := db.QueryRow("SELECT state FROM release_operations WHERE idempotency_key='release-test-key'").Scan(&state); err != nil || state != "released" {
		t.Fatalf("receipt=%q err=%v", state, err)
	}
	if findings[0].InstanceId != "local-1" {
		t.Fatalf("missing local identity %v", findings)
	}
	if fake.DestroyCalls != 0 {
		t.Fatalf("destroy calls = %d, want 0", fake.DestroyCalls)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM reconcile_findings`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("stored findings = %d, want 2", count)
	}
	if _, err := fake.Describe(context.Background(), providerInstance.ID); err != nil {
		t.Fatalf("provider-only instance was destroyed: %v", err)
	}
}

type partialInventory struct {
	*provider.Fake
	omit bool
}

func (p *partialInventory) List(ctx context.Context) ([]provider.Instance, error) {
	if p.omit {
		return nil, nil
	}
	return p.Fake.List(ctx)
}

func TestQuarantinePreservesProviderUntilExactAbsence(t *testing.T) { // [REQ:COMPUTEM-P0-003]
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(store.Schema()); err != nil {
		t.Fatal(err)
	}
	p := &partialInventory{Fake: &provider.Fake{}}
	created, err := p.Create(ctx, provider.Spec{Region: "fsn1", Size: "small"})
	if err != nil {
		t.Fatal(err)
	}
	sweep := SweepRunner(db, internalreconcile.Service{Provider: p}, nil)
	findings, err := sweep(ctx)
	if err != nil || len(findings) != 1 {
		t.Fatalf("first sweep %v %v", findings, err)
	}
	id := findings[0].Id
	mark := func() error {
		_, err := (&service{db: db}).QuarantineFinding(ctx, connect.NewRequest(&reconcilev1.QuarantineFindingRequest{Id: id}))
		return err
	}
	for i := 0; i < 2; i++ {
		if err := mark(); err != nil {
			t.Fatal(err)
		}
		got, err := sweep(ctx)
		if err != nil || len(got) != 1 || got[0].Id != id || got[0].Status != "quarantined" {
			t.Fatalf("duplicate or lost quarantine: %v %v", got, err)
		}
	}
	if _, err := p.Describe(ctx, created.ID); err != nil || p.DestroyCalls != 0 {
		t.Fatal("quarantine changed provider state")
	}
	assertStatus := func(status string) {
		t.Helper()
		got, err := (&service{db: db}).list(ctx, "")
		if err != nil || len(got) != 1 || got[0].Status != status {
			t.Fatalf("want %s got %v %v", status, got, err)
		}
	}
	p.omit = true
	if _, err := sweep(ctx); err != nil {
		t.Fatal(err)
	}
	assertStatus("quarantined")
	delete(p.Instances, created.ID)
	if _, err := sweep(ctx); err != nil {
		t.Fatal(err)
	}
	assertStatus("absent")
	if err := mark(); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("closed finding reopened: %v", err)
	}
	p.omit = false
	p.Instances[created.ID] = created
	got, err := sweep(ctx)
	if err != nil || len(got) != 1 || got[0].Status != "open" || got[0].Id == id {
		t.Fatalf("reappearance hidden: %v %v", got, err)
	}
	id = got[0].Id
	if _, err := db.Exec(`INSERT INTO instances(provider,id,provider_instance_id,state,created_at,expires_at,tenant) VALUES ('fake','recovered',?,'running','','','operator')`, created.ID); err != nil {
		t.Fatal(err)
	}
	if err := mark(); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("marked recovered instance: %v", err)
	}
	if _, err := sweep(ctx); err != nil {
		t.Fatal(err)
	}
	matched, err := (&service{db: db}).list(ctx, "matched")
	if err != nil || len(matched) != 1 || matched[0].Id != id || p.DestroyCalls != 0 {
		t.Fatalf("recovered identity: %v %v", matched, err)
	}
}

func TestUnavailableSweepCannotReturnHistoricalFindingsAsFresh(t *testing.T) {
	_, err := (&service{}).RunReconciliation(context.Background(), connect.NewRequest(&reconcilev1.RunReconciliationRequest{}))
	if connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("sweep error = %v", err)
	}
}

type namedInventory struct {
	*provider.Fake
	name string
}

func (p namedInventory) Name() string { return p.name }

func TestRentalReconciliationKeepsOverlappingProviderIDsSeparate(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(store.Schema() + `INSERT INTO instances(provider,id,provider_instance_id,state,reservation_id,created_at,expires_at,tenant) VALUES
 ('first','local-1','12','running','reservation-1','2026-09-04T02:00:00Z','','owner'),
 ('second','local-2','12','running','reservation-2','2026-09-04T02:00:00Z','','owner');`)
	if err != nil {
		t.Fatal(err)
	}
	first := namedInventory{&provider.Fake{Instances: map[string]provider.Instance{"12": {ID: "12"}}}, "first"}
	second := namedInventory{&provider.Fake{}, "second"}
	var settled []string
	enabled := false
	run := RentalSweepRunner(db, []provider.AbsenceVerifier{first, second}, func(_ context.Context, name string) (bool, error) {
		return name == "first" || enabled, nil
	}, func(_ context.Context, key string, _ float64) error { settled = append(settled, key); return nil })
	if _, err := run(context.Background()); err == nil || len(settled) != 0 {
		t.Fatalf("unconfigured rental inventory should be unknown: %v, %v", settled, err)
	}
	enabled = true
	findings, err := run(context.Background())
	if err != nil || len(findings) != 1 || findings[0].Provider != "second" || len(settled) != 1 || settled[0] != "reservation-2" || first.DestroyCalls+second.DestroyCalls != 0 {
		t.Fatalf("findings=%v settled=%v err=%v", findings, settled, err)
	}
}
