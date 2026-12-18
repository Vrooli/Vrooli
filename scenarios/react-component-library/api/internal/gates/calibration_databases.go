package gates

// Calibration is the anti-fabrication boundary for catalog gates. A fixture is
// a small, real catalog asset with one deliberately planted defect. The gate
// is run against an isolated overlay containing that asset; a clean result is
// therefore a failed calibration, not evidence of quality.

import (
	"context"
	"encoding/json"
	"path/filepath"
)

func createPerformanceBudgetDatabase(targetPath, assetID string) error {
	if err := removeGateDB(targetPath); err != nil {
		return err
	}
	db, err := openGateDB(context.Background(), targetPath)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.ExecContext(context.Background(), `CREATE TABLE component_test_reports (id TEXT PRIMARY KEY, results_json TEXT NOT NULL, created_at TEXT NOT NULL)`); err != nil {
		return err
	}
	payload := map[string]any{
		"results": []map[string]any{{
			"stage":          "declared_behavior",
			"assetLibraryId": calibrationDirectoryName(assetID),
			"subject":        "slow-story",
			"evidence": []map[string]any{{
				"kind": "performance",
				"performance": map[string]any{
					"mountMs": 10.0,
				},
			}},
		}},
	}
	results, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(context.Background(), `INSERT INTO component_test_reports(id, results_json, created_at) VALUES (?, ?, ?)`, "calibration-performance-budget", string(results), "2026-01-01T00:00:00Z")
	return err
}

func createCompositionCalibrationDatabase(targetPath, assetID string) error {
	if err := calibrationMkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return err
	}
	if err := removeGateDB(targetPath); err != nil {
		return err
	}
	db, err := openGateDB(context.Background(), targetPath)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := createCalibrationEvidenceSchema(context.Background(), db, false); err != nil {
		return err
	}
	children := make([]map[string]any, 0, 40)
	for index := 0; index < 40; index++ {
		children = append(children, map[string]any{"dom": map[string]any{"tag": "div", "attributes": map[string]string{}}})
	}
	tree, err := json.Marshal(map[string]any{
		"dom":      map[string]any{"tag": "section", "attributes": map[string]string{"data-rcl-asset": assetID}},
		"children": children,
	})
	if err != nil {
		return err
	}
	_, err = db.ExecContext(context.Background(), `INSERT INTO reconcile_evidence(id,scenario,document_kind,component_id,example_name,state_id,ax_node_json,measurement_json,checked_at) VALUES(?,?,?,?,?,?,?,?,?)`, "calibration-composition", "react-component-library", "component", assetID, "default", "default", string(tree), `{}`, "2026-01-01T00:00:00Z")
	return err
}
