package rental

import (
	_ "embed"
	"os"
	"testing"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/provider"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
)

// instanceTables is how an installation from before rentals stored them.
//
//go:embed testdata/instances.sql
var instanceTables string

func (w *world) exec(query string, args ...any) {
	w.Helper()
	if _, err := w.DB.Exec(query, args...); err != nil {
		w.Fatalf("%v in %s", err, query)
	}
}

func TestOldRentalsKeepWorking(t *testing.T) {
	w := newWorld(t)
	w.exec(`DROP TABLE IF EXISTS instances; DROP TABLE IF EXISTS instance_intents; DROP TABLE IF EXISTS release_operations; DROP TABLE IF EXISTS managed_acquisitions; DROP TABLE IF EXISTS managed_enrollments; DROP TABLE IF EXISTS adopted_vps_instances; DROP TABLE IF EXISTS reservations; DROP TABLE IF EXISTS enrollment_queue; DROP TABLE IF EXISTS renewal_operations; DROP TABLE IF EXISTS spend_quotes; DROP TABLE IF EXISTS spend_admissions; DROP TABLE IF EXISTS usage_records;`)
	w.exec(instanceTables)
	now := w.clock().UTC()
	at := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339Nano) }
	const owner = "deployment-manager"
	intent := func(id, key, state, server string) {
		w.exec(`INSERT INTO instance_intents(id,idempotency_key,requested_by,provider,spec_json,state,instance_id,created_at) VALUES(?,?,?,'fake',?,?,?,?)`, id, key, owner, `{"region":"eu","size":"small","expires_at":"`+at(2*time.Hour)+`"}`, state, server, at(-2*time.Hour))
	}
	instance := func(id, key, server, state, ends, ended string) {
		w.exec(`INSERT INTO instances(id,provider,provider_instance_id,state,region,size,address,ssh_user,ssh_port,tenant,spend_idempotency_key,expires_at,created_at,destroyed_at) VALUES(?,'fake',?,?,'eu','small','198.51.100.9','root',22,?,?,?,?,?)`, id, server, state, owner, key, ends, at(-2*time.Hour), ended)
	}
	server := func(intentID, key string) string {
		s, err := w.fake.Create(t.Context(), provider.Spec{Region: "eu", Size: "small", Tags: map[string]string{provider.MarkIntent: intentID, "vrooli-tenant": owner, "vrooli-request": key}})
		if err != nil {
			t.Fatal(err)
		}
		return s.ID
	}
	onID := server("intent-on", "deploy-on-000001")
	intent("intent-on", "deploy-on-000001", "fulfilled", onID)
	instance("inst-on", "deploy-on-000001", onID, "INSTANCE_STATE_READY", at(3*time.Hour), "")
	w.exec(`UPDATE instances SET bridge_machine_id='machine-9' WHERE id='inst-on'`)
	w.exec(`INSERT INTO managed_acquisitions VALUES('deploy-on-000001','digest-on','inst-on','acquired','',?,?)`, at(-2*time.Hour), at(-2*time.Hour))
	w.exec(`INSERT INTO managed_enrollments VALUES('enroll-on-000001','digest-enroll','deploy-on-000001','inst-on','ready','machine-9','join-9','',?,?)`, at(-time.Hour), at(-time.Hour))

	intent("intent-gone", "deploy-gone-0001", "fulfilled", "fake-gone")
	instance("inst-gone", "deploy-gone-0001", "fake-gone", "INSTANCE_STATE_DESTROYED", at(time.Hour), at(-time.Hour))
	w.exec(`INSERT INTO release_operations VALUES('release-gone-01',?,'inst-gone','fake','fake-gone','release','released','',?,?)`, owner, at(-time.Hour), at(-time.Hour))

	stuck := server("intent-stuck", "deploy-stuck-001")
	intent("intent-stuck", "deploy-stuck-001", "fulfilled", stuck)
	instance("inst-stuck", "deploy-stuck-001", stuck, "INSTANCE_STATE_READY", at(5*time.Hour), "")
	w.exec(`INSERT INTO release_operations VALUES('release-stuck-1',?,'inst-stuck','fake',?,'release','ambiguous','no answer',?,?)`, owner, stuck, at(-time.Minute), at(-time.Minute))

	server("intent-lost", "deploy-lost-0001")
	intent("intent-lost", "deploy-lost-0001", "open", "")
	intent("intent-no", "deploy-refused-1", "refused", "")

	instance("inst-own", "", "someone's own server", "INSTANCE_STATE_READY", at(100*time.Hour), "")
	w.exec(`INSERT INTO adopted_vps_instances VALUES('inst-own','Mine','ready','',1,'adopt-1',?)`, at(0))

	creates := w.fake.CreateCalls
	for range 2 {
		if err := w.Migrate(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	var rentals, operations int
	if err := w.DB.QueryRow(`SELECT (SELECT COUNT(*) FROM rentals),(SELECT COUNT(*) FROM rental_operations)`).Scan(&rentals, &operations); err != nil || rentals != 4 || operations != 7 {
		t.Fatalf("%d rentals and %d operations, want 4 and 7 (%v)", rentals, operations, err)
	}
	if r := w.want("inst-on", On); r.MachineID != "machine-9" || r.RequestKey != "deploy-on-000001" || r.Purpose != ForDeployment || !r.EndsAt.Equal(now.Add(3*time.Hour)) {
		t.Fatalf("%+v", r)
	}
	if r := w.want("inst-gone", Ended); r.EndedBy != ByPerson || !r.EndedAt.Equal(now.Add(-time.Hour)) {
		t.Fatalf("%+v", r)
	}
	if op, _, err := w.EndByKey(t.Context(), service, "release-gone-01", "inst-gone"); err != nil || op.State != rentalv1.OperationState_OPERATION_STATE_DONE {
		t.Fatalf("an old release no longer reads back: %v %v", op, err)
	}
	w.pass(3 * time.Minute)
	w.want("inst-stuck", Ended)
	if op, _, err := w.EndByKey(t.Context(), service, "release-stuck-1", "inst-stuck"); err != nil || op.State != rentalv1.OperationState_OPERATION_STATE_DONE {
		t.Fatalf("%v %v", op, err)
	}
	if r := w.want("intent-lost", On); r.ServerID == "" {
		t.Fatalf("%+v", r)
	}
	if w.fake.CreateCalls != creates || w.bridge.starts > 1 {
		t.Fatalf("bought %d more servers and joined %d times", w.fake.CreateCalls-creates, w.bridge.starts)
	}
	if again, err := w.Order(t.Context(), Order{Key: "deploy-on-000001", Digest: "digest-on", Owner: owner, Provider: "fake", Purpose: ForDeployment, Lifetime: time.Hour}); err != nil || again.ID != "inst-on" {
		t.Fatalf("asking again for an old order: %+v %v", again, err)
	}
	if j, err := w.JoinByKey(t.Context(), "enroll-on-000001"); err != nil || j.State != JoinReady || j.Digest != "digest-enroll" {
		t.Fatalf("%+v %v", j, err)
	}
	w.pass(3*time.Hour + time.Minute)
	w.want("inst-on", Ended)
	if left := w.fake.Charging(); len(left) != 0 {
		t.Fatalf("still charging for %v", left)
	}
}

func TestAnUnreadableOldRentalStopsTheStart(t *testing.T) {
	w := newWorld(t)
	w.exec(`DROP TABLE IF EXISTS instances; DROP TABLE IF EXISTS instance_intents`)
	_, _ = w.DB.Exec(instanceTables)
	w.exec(`INSERT INTO instances(id,provider,provider_instance_id,state,tenant,expires_at,created_at) VALUES('i','fake','s','INSTANCE_STATE_READY','me','','not a time')`)
	if err := w.Migrate(t.Context()); err == nil {
		t.Fatal("a rental that may still charge was dropped without a word")
	}
}

// COMPUTE_MANAGER_DB_COPY names a copy of a real database to try this on.
func TestMigratesACopyOfARealDatabase(t *testing.T) {
	source := os.Getenv("COMPUTE_MANAGER_DB_COPY")
	if source == "" {
		t.Skip("COMPUTE_MANAGER_DB_COPY is not set")
	}
	raw, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	path := t.TempDir() + "/copy.db"
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	db := openFile(t, path)
	for _, schema := range []string{limit.Schema(), Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	w := newWorld(t)
	e := w.restart(db)
	for range 2 {
		if err := e.Migrate(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	var before, after int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM instances WHERE id NOT IN (SELECT instance_id FROM adopted_vps_instances)),(SELECT COUNT(*) FROM rentals)`).Scan(&before, &after); err != nil || after < before {
		t.Fatalf("%d instances became %d rentals (%v)", before, after, err)
	}
	t.Logf("%d instances became %d rentals", before, after)
}
