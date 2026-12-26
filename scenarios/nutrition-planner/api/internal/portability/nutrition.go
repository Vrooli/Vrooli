package portability

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/schedule"
	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/nutrition"
)

const catalogRecordKind = "catalog_revision"
const activityKind = "activity"
const mealIntakeRecordKind = "meal_intake"

type mealIntakeRecord struct {
	WorkspaceID    string `json:"workspaceId"`
	Date           string `json:"date"`
	SlotName       string `json:"slotName"`
	RecipeID       string `json:"recipeId"`
	RecipeRevision int64  `json:"recipeRevision"`
	Quantity       string `json:"quantity"`
	Remaining      string `json:"remainingQuantity"`
	EatenMinute    *int   `json:"eatenMinute,omitempty"`
}

func mealIntakeID(date, slot string) string { return date + "/" + slot }

// eatenOrUnknown stores an absent eaten time (older backups) as unknown.
func eatenOrUnknown(minute *int) int {
	if minute == nil {
		return -1
	}
	return *minute
}

func appendNutritionRecords(out *Export, workspace string, revisions []catalog.Revision, meals []nutrition.MealIntake, activities []nutrition.Activity) error {
	if activities != nil {
		out.Manifest.RecordKinds = append(out.Manifest.RecordKinds, activityKind)
		for _, a := range activities {
			if err := a.Validate(); err != nil {
				return err
			}
			data, err := json.Marshal(a)
			if err != nil {
				return err
			}
			out.Records = append(out.Records, Record{Kind: activityKind, ID: a.ID, Data: data})
		}
	}
	if revisions != nil {
		out.Manifest.RecordKinds = append(out.Manifest.RecordKinds, catalogRecordKind)
	}
	if meals != nil {
		out.Manifest.RecordKinds = append(out.Manifest.RecordKinds, mealIntakeRecordKind)
	}
	for _, revision := range revisions {
		if revision.WorkspaceID != workspace {
			return errors.New("catalog revision export workspace does not match owning workspace")
		}
		data, err := json.Marshal(revision)
		if err != nil {
			return err
		}
		out.Records = append(out.Records, Record{Kind: catalogRecordKind, ID: revision.ID, Revision: revision.Revision, Data: data})
	}
	for _, item := range meals {
		row := mealIntakeRecord{workspace, item.Date, item.SlotName, item.RecipeID, item.RecipeRevision, item.Quantity.String(), item.RemainingQuantity.String(), item.EatenMinute}
		data, err := json.Marshal(row)
		if err != nil {
			return err
		}
		out.Records = append(out.Records, Record{Kind: mealIntakeRecordKind, ID: mealIntakeID(item.Date, item.SlotName), Data: data})
	}
	return nil
}

func readMealIntakeRecord(record Record, workspace string) (mealIntakeRecord, error) {
	var item mealIntakeRecord
	if err := json.Unmarshal(record.Data, &item); err != nil {
		return item, err
	}
	_, dateErr := time.Parse(nutrition.LocalDateLayout, item.Date)
	amount, aErr := decimalx.Parse(item.Quantity)
	remaining, rErr := decimalx.Parse(item.Remaining)
	aCmp, aCmpErr := decimalx.Compare(amount, decimalx.KnownInt(0))
	rCmp, rCmpErr := decimalx.Compare(remaining, decimalx.KnownInt(0))
	if dateErr != nil || aErr != nil || rErr != nil || aCmpErr != nil || rCmpErr != nil || aCmp <= 0 || rCmp < 0 ||
		item.WorkspaceID != workspace || item.RecipeRevision < 1 || strings.TrimSpace(item.RecipeID) == "" || strings.TrimSpace(item.SlotName) == "" ||
		record.ID != mealIntakeID(item.Date, item.SlotName) || record.Revision != 0 ||
		item.EatenMinute != nil && (*item.EatenMinute < 0 || *item.EatenMinute >= 24*60) {
		return item, errors.New("invalid recorded meal identity, date, recipe pin, or quantities")
	}
	item.Quantity, item.Remaining = amount.String(), remaining.String()
	return item, nil
}

func readCatalogRecord(record Record, workspace string) (catalog.Revision, error) {
	var row catalog.Revision
	if err := json.Unmarshal(record.Data, &row); err != nil {
		return row, err
	}
	if row.ID != record.ID || row.Revision != record.Revision || row.Revision < 1 || row.WorkspaceID != workspace || row.CreatedAt.IsZero() {
		return row, errors.New("invalid catalog identity, workspace, revision, or timestamp")
	}
	return row, catalog.Validate(row)
}

func replaceMealIntakes(ctx context.Context, tx *sql.Tx, workspace, sourceWorkspace string, envelope Export, remap map[string]string) error {
	if !containsString(envelope.Manifest.RecordKinds, mealIntakeRecordKind) {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM nutrition_meal_intakes WHERE workspace_id=?`, workspace); err != nil {
		return err
	}
	for _, record := range envelope.Records {
		if record.Kind != mealIntakeRecordKind {
			continue
		}
		item, err := readMealIntakeRecord(record, sourceWorkspace)
		if err != nil {
			return err
		}
		if mapped := remap[item.RecipeID]; mapped != "" {
			item.RecipeID = mapped
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO nutrition_meal_intakes(workspace_id,event_date,slot_name,recipe_id,recipe_revision,quantity,remaining_quantity,eaten_minute) VALUES(?,?,?,?,?,?,?,?)`,
			workspace, item.Date, item.SlotName, item.RecipeID, item.RecipeRevision, item.Quantity, item.Remaining, eatenOrUnknown(item.EatenMinute)); err != nil {
			return err
		}
	}
	return nil
}

func replaceCatalog(ctx context.Context, tx *sql.Tx, workspace, sourceWorkspace string, envelope Export, clock schedule.Clock) (map[string]string, error) {
	if !containsString(envelope.Manifest.RecordKinds, catalogRecordKind) {
		return nil, nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM catalog_revisions WHERE workspace_id=?`, workspace); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM catalog_concepts WHERE workspace_id=? AND NOT EXISTS (
		SELECT 1 FROM catalog_revisions WHERE concept_id = catalog_concepts.id
	)`, workspace); err != nil {
		return nil, err
	}
	remap := map[string]string{}
	concepts := map[string]string{}
	repo := catalog.NewSQLiteRepository(tx, clock)
	for _, record := range envelope.Records {
		if record.Kind != catalogRecordKind {
			continue
		}
		item, err := readCatalogRecord(record, sourceWorkspace)
		if err != nil {
			return nil, err
		}
		original, concept := item.ID, item.ConceptID
		item.WorkspaceID = workspace
		item.ID, err = remapCatalogID(ctx, tx, workspace, original, remap, `SELECT workspace_id FROM catalog_revisions WHERE id=? LIMIT 1`)
		if err != nil {
			return nil, err
		}
		item.ConceptID, err = remapCatalogID(ctx, tx, workspace, concept, concepts, `SELECT workspace_id FROM catalog_concepts WHERE id=?`)
		if err != nil {
			return nil, err
		}
		if _, err := repo.Create(ctx, item); err != nil {
			return nil, fmt.Errorf("restore catalog %q: %w", original, err)
		}
	}
	return remap, nil
}

func remapCatalogID(ctx context.Context, tx *sql.Tx, workspace, id string, mapped map[string]string, lookup string) (string, error) {
	if value := mapped[id]; value != "" {
		return value, nil
	}
	var owner string
	if err := tx.QueryRowContext(ctx, lookup, id).Scan(&owner); err == nil && owner != workspace {
		mapped[id] = uuid.NewSHA1(uuid.NameSpaceOID, []byte(workspace+"\x00nooch-catalog\x00"+id)).String()
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	} else {
		mapped[id] = id
	}
	return mapped[id], nil
}

func remapCatalogReference(original string, remap map[string]string) string {
	parts := strings.Split(original, ":")
	if len(parts) == 3 && parts[0] == "catalog" && remap[parts[1]] != "" {
		return "catalog:" + remap[parts[1]] + ":" + parts[2]
	}
	return original
}
