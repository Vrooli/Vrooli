// Package diagnostics provides honest, scoped operational and data-health
// reporting. It reports actionable findings rather than a single global score.
package diagnostics

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"nutrition-planner/internal/planning"
)

type SQLExecutor interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type ProviderStatus struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Reason string `json:"reason"`
}
type Finding struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Count    int    `json:"count"`
	Message  string `json:"message"`
	Action   string `json:"action"`
}
type Report struct {
	WorkspaceID     string                `json:"workspaceId"`
	GeneratedAt     time.Time             `json:"generatedAt"`
	SchemaVersion   int64                 `json:"schemaVersion"`
	DatabaseOK      bool                  `json:"databaseOk"`
	Providers       []ProviderStatus      `json:"providers"`
	ImageGeneration ImageGenerationStatus `json:"imageGeneration"`
	Findings        []Finding             `json:"findings"`
}

// ImageGenerationStatus keeps readiness, user permission, and dispatch policy
// separate. A ready Image Tools model is not a cost quote or permission to run.
type ImageGenerationStatus struct {
	Capability      string `json:"capability"`
	Reason          string `json:"reason"`
	Permission      string `json:"permission"`
	DispatchAllowed bool   `json:"dispatchAllowed"`
	QuoteAvailable  bool   `json:"quoteAvailable"`
}

func Build(ctx context.Context, db SQLExecutor, workspaceID string, now time.Time, providers []ProviderStatus) (Report, error) {
	report := Report{WorkspaceID: workspaceID, GeneratedAt: now.UTC(), DatabaseOK: true, Providers: providers, ImageGeneration: ImageGenerationStatus{Capability: "unknown", Permission: "off", Reason: "Image Tools capability has not been checked."}, Findings: []Finding{}}
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&report.SchemaVersion); err != nil {
		return Report{}, err
	}
	failed, err := count(ctx, db, `SELECT COUNT(*) FROM jobs WHERE workspace_id=? AND state=?`, workspaceID, "failed")
	if err != nil {
		return Report{}, err
	}
	if failed > 0 {
		report.Findings = append(report.Findings, Finding{Code: "failed_jobs", Severity: "warning", Count: failed, Message: "Some optional work failed and needs review.", Action: "Review failed jobs before retrying."})
	}
	cutoff := now.UTC().Add(-30 * 24 * time.Hour).Format(time.RFC3339Nano)
	oldPrices, err := count(ctx, db, `SELECT COUNT(*) FROM price_observations WHERE workspace_id=? AND observed_at<?`, workspaceID, cutoff)
	if err != nil {
		return Report{}, err
	}
	if oldPrices > 0 {
		report.Findings = append(report.Findings, Finding{Code: "old_prices", Severity: "info", Count: oldPrices, Message: "Some price observations are older than 30 days.", Action: "Refresh or confirm prices before relying on checkout estimates."})
	}
	unknownTargets, err := count(ctx, db, `SELECT COUNT(*) FROM nutrition_targets
		WHERE workspace_id=? AND active=1 AND lower_bound IN ('', 'unknown') AND upper_bound IN ('', 'unknown')`, workspaceID)
	if err != nil {
		return Report{}, err
	}
	if unknownTargets > 0 {
		report.Findings = append(report.Findings, Finding{Code: "unknown_targets", Severity: "warning", Count: unknownTargets, Message: "Some active nutrient targets have no known bound.", Action: "Review target values before treating coverage as complete."})
	}
	unresolvedRecipes, err := unresolvedRecipeCount(ctx, db, workspaceID)
	if err != nil {
		return Report{}, err
	}
	if unresolvedRecipes > 0 {
		report.Findings = append(report.Findings, Finding{Code: "unresolved_ingredients", Severity: "warning", Count: unresolvedRecipes, Message: "Some recipes contain unresolved or unknown ingredient data.", Action: "Review ingredient mappings before using exact nutrition or cost totals."})
	}
	planFinding, err := currentPlanFinding(ctx, db, workspaceID)
	if err != nil {
		return Report{}, err
	}
	if planFinding.Code != "" {
		report.Findings = append(report.Findings, planFinding)
	}
	return report, nil
}

func count(ctx context.Context, db SQLExecutor, query string, args ...any) (int, error) {
	var value int
	err := db.QueryRowContext(ctx, query, args...).Scan(&value)
	return value, err
}

func unresolvedRecipeCount(ctx context.Context, db SQLExecutor, workspaceID string) (int, error) {
	rows, err := db.QueryContext(ctx, `SELECT groups_json FROM recipe_revisions WHERE workspace_id=?`, workspaceID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return 0, err
		}
		var value any
		if json.Unmarshal([]byte(raw), &value) == nil && containsUnknown(value) {
			count++
		}
	}
	return count, rows.Err()
}

func currentPlanFinding(ctx context.Context, db SQLExecutor, workspaceID string) (Finding, error) {
	var metadata, unresolved string
	err := db.QueryRowContext(ctx, `SELECT metadata_json, unresolved_json FROM plan_state WHERE workspace_id=?`, workspaceID).Scan(&metadata, &unresolved)
	if errors.Is(err, sql.ErrNoRows) {
		return Finding{}, nil
	}
	if err != nil {
		return Finding{}, err
	}
	var draft planning.Draft
	if json.Unmarshal([]byte(metadata), &draft) != nil || json.Unmarshal([]byte(unresolved), &draft.Unresolved) != nil {
		return Finding{
			Code: "unreadable_plan", Severity: "warning", Count: 1,
			Message: "The saved plan contains unreadable data.",
			Action:  "Restore a workspace export with a readable plan to recover it.",
		}, nil
	}
	if len(draft.Unresolved) == 0 {
		return Finding{}, nil
	}
	return Finding{
		Code: "incomplete_coverage", Severity: "warning", Count: len(draft.Unresolved),
		Message: "The current plan contains unresolved slots or evaluations.",
		Action:  "Open the current plan and resolve the highest-priority gap.",
	}, nil
}

func containsUnknown(value any) bool {
	switch v := value.(type) {
	case string:
		return v == "unknown" || v == "unresolved" || v == "needs_information"
	case []any:
		for _, item := range v {
			if containsUnknown(item) {
				return true
			}
		}
	case map[string]any:
		for key, item := range v {
			if key == "unresolved" || key == "unknown" || containsUnknown(item) {
				return true
			}
		}
	}
	return false
}
