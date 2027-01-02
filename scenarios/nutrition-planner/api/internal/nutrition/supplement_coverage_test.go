package nutrition

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/supplement"
)

func TestSupplementCoverageSeparatesPlannedRecordedAndExpectedDoses(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(catalog.Schema()); err != nil {
		t.Fatal(err)
	}
	food := catalog.NewSQLiteRepository(db, schedule.System())
	product, err := food.Create(ctx, catalog.Revision{WorkspaceID: "home", ConceptID: "vitamin-c", Name: "Vitamin C", ProductName: "Vitamin C 500 mg",
		ServingQuantity: decimalx.KnownInt(1), ServingUnit: "capsule", Nutrients: []catalog.NutrientValue{{NutrientID: "vitamin_c", Amount: decimalx.KnownInt(500), Unit: "mg",
			Basis: decimalx.KnownInt(1), BasisUnit: "capsule", Evidence: catalog.EvidenceSource, SourceRef: "label:vitamin-c"}}})
	if err != nil {
		t.Fatal(err)
	}
	ref := "catalog:" + product.ID + ":1"
	read := &coverageRead{CoverageService: CoverageService{Catalog: food}, ctx: ctx, workspace: "home", catalog: map[string]catalog.Revision{}}
	day := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC) // Monday in the workspace-local calendar.
	schedules := []supplement.Schedule{
		{ID: "vitamin", Revision: 1, WorkspaceID: "home", ProductRevisionID: ref, Dose: decimalx.KnownInt(1), DoseUnit: "capsule", Weekdays: []int{1}, LocalTimes: []string{"08:00", "20:00"}, StartDate: "2026-11-01", Confirmed: true},
		{ID: "unlinked", Revision: 1, WorkspaceID: "home", ProductRevisionID: "bad-reference", Dose: decimalx.KnownInt(1), DoseUnit: "capsule", Weekdays: []int{1}, LocalTimes: []string{"21:00"}, StartDate: "2026-11-01", Confirmed: true},
		{ID: "paused", Revision: 1, WorkspaceID: "home", ProductRevisionID: ref, Dose: decimalx.KnownInt(1), DoseUnit: "capsule", Weekdays: []int{1}, LocalTimes: []string{"10:00"}, StartDate: "2026-11-01", Paused: true, Confirmed: true},
	}
	intakes := []supplement.Intake{{ID: "vitamin-am", WorkspaceID: "home", Date: "2026-11-30", ProductRevisionID: ref, Quantity: decimalx.KnownInt(2), Unit: "capsule", ScheduleID: "vitamin", ScheduleRevision: 1, ScheduledLocalTime: "08:00"}}
	planned, recorded, expected, err := read.supplementCoverage(day, "2026-11-30", "12:00", schedules, intakes)
	if err != nil {
		t.Fatal(err)
	}
	if len(planned) != 3 || len(recorded) != 1 || len(expected) != 3 {
		t.Fatalf("planned=%+v recorded=%+v expected=%+v", planned, recorded, expected)
	}
	if planned[0].label != "Scheduled supplement · 08:00" || planned[0].product == nil || !planned[0].product.entry.Scheduled || planned[0].product.entry.ScheduledLocalTime != "08:00" {
		t.Fatalf("scheduled dose lost its occurrence context: %+v", planned[0])
	}
	if recorded[0].label != "Recorded supplement" || recorded[0].product == nil || recorded[0].product.entry.ScheduledLocalTime != "08:00" {
		t.Fatalf("recorded dose lost its actual quantity or time: %+v", recorded[0])
	}
	if expected[0].label != "Recorded supplement" || expected[1].label != "Scheduled supplement · 20:00" || expected[2].gap != "product is not linked to a catalog revision" {
		t.Fatalf("expected-dose projection duplicated a consumed dose or hid a gap: %+v", expected)
	}
	if _, err := read.supplementFact(ref, "label", decimalx.KnownInt(1), "capsule"); err != nil {
		t.Fatal(err)
	}
	missing, err := read.supplementFact("catalog:missing:1", "missing product", decimalx.KnownInt(1), "capsule")
	if err != nil || missing.gap != "pinned food evidence is unavailable" {
		t.Fatalf("missing pinned evidence fact=%+v err=%v", missing, err)
	}
	invalidPin, err := read.supplementFact("not-a-pin", "unlinked", decimalx.KnownInt(1), "capsule")
	if err != nil || invalidPin.gap != "product is not linked to a catalog revision" {
		t.Fatalf("unlinked supplement fact=%+v err=%v", invalidPin, err)
	}
}

func TestActiveSupplementIntakesKeepsOnlyLatestCorrectionPerDate(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE supplement_intakes (
		workspace_id TEXT NOT NULL,intake_id TEXT NOT NULL,local_date TEXT NOT NULL,product_revision_id TEXT NOT NULL,
		quantity TEXT NOT NULL,unit TEXT NOT NULL,schedule_id TEXT NOT NULL,schedule_revision INTEGER NOT NULL,
		scheduled_local_time TEXT NOT NULL,correction_of TEXT NOT NULL,recorded_at TEXT NOT NULL,
		PRIMARY KEY(workspace_id,intake_id));`); err != nil {
		t.Fatal(err)
	}
	for _, row := range [][6]string{
		{"home", "morning-old", "2026-11-30", "catalog:c:1", "1", ""},
		{"home", "morning-fixed", "2026-11-30", "catalog:c:1", "2", "morning-old"},
		{"home", "other-day", "2026-12-01", "catalog:c:1", "1", ""},
		{"other", "foreign", "2026-11-30", "catalog:c:1", "9", ""},
	} {
		if _, err := db.Exec(`INSERT INTO supplement_intakes(workspace_id,intake_id,local_date,product_revision_id,quantity,unit,schedule_id,schedule_revision,scheduled_local_time,correction_of,recorded_at) VALUES(?,?,?,?,?,'capsule','',0,'',?,?)`,
			row[0], row[1], row[2], row[3], row[4], row[5], "2026-11-30T10:00:00Z"); err != nil {
			t.Fatal(err)
		}
	}
	repo := supplement.NewIntakeRepository(db)
	service := CoverageService{SupplementIntakes: &repo}
	active, err := service.activeSupplementIntakes(ctx, "home", "2026-11-30", "2026-11-30")
	if err != nil {
		t.Fatal(err)
	}
	items := active["2026-11-30"]
	if len(items) != 1 || items[0].ID != "morning-fixed" || items[0].Quantity.String() != "2" {
		t.Fatalf("active corrected intakes=%+v", active)
	}
	if _, ok := active["2026-12-01"]; ok {
		t.Fatalf("intake outside requested range was returned: %+v", active)
	}
	empty, err := (CoverageService{}).activeSupplementIntakes(ctx, "home", "", "")
	if err != nil || len(empty) != 0 {
		t.Fatalf("unconfigured intake repository=%+v err=%v", empty, err)
	}
}
