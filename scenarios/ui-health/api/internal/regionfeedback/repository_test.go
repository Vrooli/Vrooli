package regionfeedback

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	_ "modernc.org/sqlite"
)

func TestAcceptCreatesBothQueuesAndIsIdempotent(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db)
	event := map[string]any{"schema": "ux-region-feedback/v1", "kind": "correction", "correction_id": "c-1", "owner_scenario": "nutrition-planner", "corpus": "ex1", "storage": "local", "private": true, "text": "Increase the spacing.", "capture": map[string]any{"id": "cap-1"}, "region": map[string]any{"id": "region-1"}}
	first, replay, err := repo.Accept(context.Background(), event)
	if err != nil || replay || first.EventSHA256 == "" {
		t.Fatalf("first Accept = (%+v, %v, %v)", first, replay, err)
	}
	var firstCorrection map[string]any
	if err := json.Unmarshal(first.Correction, &firstCorrection); err != nil || firstCorrection["text"] != event["text"] {
		t.Fatalf("receipt does not retain exact correction: correction=%s err=%v", first.Correction, err)
	}
	region, _ := firstCorrection["region"].(map[string]any)
	if region["id"] != "region-1" || firstCorrection["correction_id"] != "c-1" {
		t.Fatalf("receipt lost the exact correction or region identity: %s", first.Correction)
	}
	second, replay, err := repo.Accept(context.Background(), event)
	if err != nil || !replay || !reflect.DeepEqual(second, first) {
		t.Fatalf("replay = (%+v, %v, %v)", second, replay, err)
	}
	var owners, ex1, receipts int
	for query, target := range map[string]*int{"SELECT count(*) FROM ux_region_feedback_owner_queue": &owners, "SELECT count(*) FROM ux_region_feedback_ex1_queue": &ex1, "SELECT count(*) FROM ux_region_feedback_receipts": &receipts} {
		if err := db.QueryRow(query).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	if owners != 1 || ex1 != 1 || receipts != 1 {
		t.Fatalf("counts owner=%d ex1=%d receipts=%d", owners, ex1, receipts)
	}
	if _, err := db.Exec(`UPDATE ux_region_feedback_owner_queue SET event_json = replace(event_json, 'Increase the spacing.', 'Tampered event.') WHERE correction_id = 'c-1'`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.Accept(context.Background(), event); err == nil {
		t.Fatal("replay with a changed owner queue event must not claim an intact durable receipt")
	}
	if _, err := db.Exec(`UPDATE ux_region_feedback_owner_queue SET event_json = ? WHERE correction_id = 'c-1'`, string(first.Correction)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM ux_region_feedback_owner_queue WHERE correction_id = 'c-1'`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.Accept(context.Background(), event); err == nil {
		t.Fatal("replay with a missing owner queue entry must not claim an intact durable receipt")
	}
	event["text"] = "Change the spacing."
	if _, _, err := repo.Accept(context.Background(), event); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("changed replay error = %v", err)
	}
}
