package portability

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"nutrition-planner/internal/supplement"
)

const supplementIntakeKind = "supplement_intake"

func appendSupplementIntakes(out *Export, workspaceID string, items []supplement.Intake) error {
	if items == nil {
		return nil
	}
	out.Manifest.RecordKinds = append(out.Manifest.RecordKinds, supplementIntakeKind)
	for _, item := range items {
		if item.WorkspaceID != workspaceID {
			return fmt.Errorf("supplement intake %q belongs to another workspace", item.ID)
		}
		data, err := json.Marshal(item)
		if err != nil {
			return err
		}
		out.Records = append(out.Records, Record{Kind: supplementIntakeKind, ID: item.ID, Data: data})
	}
	return nil
}

func readSupplementIntake(record Record, workspace string) (supplement.Intake, error) {
	var item supplement.Intake
	if err := json.Unmarshal(record.Data, &item); err != nil {
		return item, err
	}
	if item.ID != record.ID || item.WorkspaceID != workspace || record.Revision != 0 || item.RecordedAt.IsZero() {
		return item, fmt.Errorf("invalid supplement intake identity or timestamp")
	}
	return item, item.Validate()
}

func validateSupplementIntakes(items map[string]supplement.Intake, catalogPins map[string]bool, schedules map[string]map[int64]supplement.Schedule) error {
	type occurrence struct{ scheduleID, date, localTime string }
	roots := make(map[occurrence]bool)
	corrected := make(map[string]string)
	for id, item := range items {
		product, revision, _ := supplement.CatalogPin(item.ProductRevisionID)
		if !catalogPins[fmt.Sprintf("%s:%d", product, revision)] {
			return fmt.Errorf("supplement intake %q references a missing catalog product revision", id)
		}
		if item.ScheduleID != "" {
			if schedule, ok := schedules[item.ScheduleID][item.ScheduleRevision]; !ok || !item.MatchesSchedule(schedule) {
				return fmt.Errorf("supplement intake %q references a missing or mismatched schedule occurrence", id)
			}
		}
		if item.CorrectionOf != "" {
			prior, ok := items[item.CorrectionOf]
			if !ok || !prior.SameOrigin(item) || item.RecordedAt.Before(prior.RecordedAt) || corrected[prior.ID] != "" {
				return fmt.Errorf("supplement intake %q has invalid correction history", id)
			}
			corrected[prior.ID] = id
		} else if item.ScheduleID != "" {
			key := occurrence{item.ScheduleID, item.Date, item.ScheduledLocalTime}
			if roots[key] {
				return fmt.Errorf("supplement intake %q duplicates a scheduled occurrence", id)
			}
			roots[key] = true
		}
	}
	visited := 0
	for id, item := range items {
		if item.CorrectionOf == "" {
			for current := id; current != ""; current = corrected[current] {
				visited++
			}
		}
	}
	if visited != len(items) {
		return fmt.Errorf("supplement intake history has a correction cycle")
	}
	return nil
}

func replaceSupplementIntakes(ctx context.Context, tx *sql.Tx, workspace, sourceWorkspace string, envelope Export, catalogRemap, scheduleRemap map[string]string) error {
	if !containsString(envelope.Manifest.RecordKinds, supplementIntakeKind) {
		return nil
	}
	var items []supplement.Intake
	for _, record := range envelope.Records {
		if record.Kind != supplementIntakeKind {
			continue
		}
		item, err := readSupplementIntake(record, sourceWorkspace)
		if err != nil {
			return err
		}
		item.ProductRevisionID = remapCatalogReference(item.ProductRevisionID, catalogRemap)
		if id := scheduleRemap[item.ScheduleID]; id != "" {
			item.ScheduleID = id
		}
		items = append(items, item)
	}
	return supplement.RestoreIntakes(ctx, tx, workspace, items)
}
