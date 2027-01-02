package database_test

import (
	"context"
	"testing"

	db "github.com/vrooli/api-core/databasetest"
	"image-tools/internal/database"
)

func TestMigrateEvidencePreservesAttributionAndDoesNotDuplicateRuns(t *testing.T) {
	d, ctx := db.NewSQLite(t), context.Background()
	_, err := d.ExecContext(ctx, `
CREATE TABLE job_trace(job_id,operation,model_id,backend,tier,lane,state,duration_ms,queue_wait_ms,result_ref,error,failure_kind,recorded_at);
INSERT INTO job_trace VALUES ('one','make','red','local','cpu','CPU','succeeded',150,13,'kept','','','2026-12-12T08:00:00Z');
CREATE TABLE op_measure(operation,model_id,tier,state,duration_ms,queue_wait_ms,fallback_used,recorded_at);
INSERT INTO op_measure VALUES ('make','red','cpu','succeeded',150,13,1,'2026-12-12T08:00:00Z'),('crop','','','succeeded',40,0,0,'2026-12-12T08:00:01Z');
CREATE TABLE job_rating(job_id,score,note,rated_by,rated_at,model_id,operation);
INSERT INTO job_rating VALUES ('one',4,'a keeper','operator','2026-12-12T08:01:00Z','red','make');
CREATE TABLE model_profile(operation,model_id,profile,status,duration_ms,peak_memory_b,device,evidence,recorded_at);
INSERT INTO model_profile VALUES('make','red','cold','measured',150,0,'cpu','one','2026-12-12T08:00:00Z');
`)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := database.Migrate(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	for _, pred := range []string{"kind='run' AND model_id='red' AND fallback_used=1 AND result_ref='kept'", "kind='sample' AND operation='crop'", "kind='rating' AND actor='operator' AND score=4 AND note='a keeper'", "kind='profile' AND profile='cold'"} {
		var n int
		if err := d.QueryRowContext(ctx, "SELECT COUNT(*) FROM model_evidence WHERE owner_key='personal-local-owner' AND "+pred).Scan(&n); err != nil || n != 1 {
			t.Fatalf("%s: %d %v", pred, n, err)
		}
	}
	var n int
	if err := d.QueryRowContext(ctx, "SELECT COUNT(*) FROM model_evidence").Scan(&n); err != nil || n != 4 {
		t.Fatalf("%d records: %v", n, err)
	}
}
