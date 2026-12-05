package demand

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ForecastPlan is a dated comparison contract. It deliberately contains no
// numeric forecast until the inputs are available and supported.
type ForecastPlan struct {
	ID                  string    `json:"id,omitempty"`
	TargetLine          string    `json:"target_line"`
	TargetName          string    `json:"target_name"`
	SeedKeyword         string    `json:"seed_keyword"`
	ComparisonSet       []string  `json:"comparison_set"`
	ComparisonCount     int       `json:"comparison_count"`
	CreatedAt           time.Time `json:"created_at"`
	CompareAt           time.Time `json:"compare_at"`
	Status              string    `json:"status"`
	ExpectedImpressions *float64  `json:"expected_impressions,omitempty"`
	ExpectedClicks      *float64  `json:"expected_clicks,omitempty"`
	ExpectedConversions *float64  `json:"expected_conversions,omitempty"`
	ActualImpressions   *float64  `json:"actual_impressions,omitempty"`
	ActualClicks        *float64  `json:"actual_clicks,omitempty"`
	ActualConversions   *float64  `json:"actual_conversions,omitempty"`
	ProviderCostUSD     *float64  `json:"provider_cost_usd"`
	CostNote            string    `json:"cost_note"`
	MissingInputs       []string  `json:"missing_inputs"`
	EvidenceRefs        []string  `json:"evidence_refs"`
}

type ForecastPlanRequest struct {
	TargetLine    string   `json:"target_line"`
	TargetName    string   `json:"target_name"`
	SeedKeyword   string   `json:"seed_keyword"`
	ComparisonSet []string `json:"comparison_set"`
}

func (s *SQLStore) CreateForecastPlan(ctx context.Context, in ForecastPlanRequest, now time.Time) (ForecastPlan, error) {
	if s == nil || s.db == nil {
		return ForecastPlan{}, fmt.Errorf("demand store is unavailable")
	}
	in.TargetLine = strings.ToUpper(strings.TrimSpace(in.TargetLine))
	in.TargetName = strings.TrimSpace(in.TargetName)
	in.SeedKeyword = strings.TrimSpace(in.SeedKeyword)
	if in.TargetLine != "O3" && in.TargetLine != "O14" {
		return ForecastPlan{}, fmt.Errorf("target_line must be O3 or O14")
	}
	if in.TargetName == "" || len(in.TargetName) > 255 || in.SeedKeyword == "" || len(in.SeedKeyword) > 256 {
		return ForecastPlan{}, fmt.Errorf("target_name and seed_keyword are required and must fit their limits")
	}
	set := make([]string, 0, len(in.ComparisonSet))
	seen := map[string]bool{}
	for _, candidate := range in.ComparisonSet {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" || len(candidate) > 255 || seen[strings.ToLower(candidate)] {
			continue
		}
		seen[strings.ToLower(candidate)] = true
		set = append(set, candidate)
	}
	if len(set) < 1 {
		return ForecastPlan{}, fmt.Errorf("comparison_set needs at least one distinct candidate")
	}
	containsTarget := false
	for _, candidate := range set {
		if strings.EqualFold(candidate, in.TargetName) {
			containsTarget = true
		}
	}
	if !containsTarget {
		return ForecastPlan{}, fmt.Errorf("target_name must be present in comparison_set")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()
	compareAt := now.AddDate(0, 0, 60)
	missing := []string{
		"comparable search-volume measurements from the same provider, region, language, and window",
		"Search Console impressions/clicks baseline for this property and query",
		"approved connection to collect the 60-day Search Console outcome",
		"sourced intent and SERP winnability review for each candidate",
		"line value and AI-absorption task evidence",
		"measured provider and local-host cost per query",
		"adopted page/property and publication authorization",
	}
	status := "awaiting_inputs"
	if len(set) < 2 {
		status = "awaiting_comparison_candidates"
		missing = append(missing, "at least one additional comparable candidate")
	}
	refs := []string{}
	providerCostTotal := 0.0
	providerCostKnown := true
	rows, err := s.db.QueryContext(ctx, `
		SELECT id::text, provider_cost_usd FROM demand_research_runs
		WHERE target_line=$1 AND COALESCE(target_name,'')=$2 AND query=$3
		ORDER BY observed_at DESC LIMIT 10`, in.TargetLine, in.TargetName, in.SeedKeyword)
	if err != nil {
		return ForecastPlan{}, err
	}
	for rows.Next() {
		var id string
		var queryCost sql.NullFloat64
		if err := rows.Scan(&id, &queryCost); err != nil {
			rows.Close()
			return ForecastPlan{}, err
		}
		refs = append(refs, "research:"+id)
		if queryCost.Valid {
			providerCostTotal += queryCost.Float64
		} else {
			providerCostKnown = false
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return ForecastPlan{}, err
	}
	rows.Close()
	if len(refs) == 0 {
		missing = append(missing, "archived source evidence for this exact candidate/query")
	}
	var providerCost *float64
	costNote := "Provider query cost is unknown because no archived source record is linked; local host allocation is unmeasured."
	if len(refs) > 0 && providerCostKnown {
		providerCost = &providerCostTotal
		costNote = "Provider spend is the sum of provider_cost_usd for the linked research records. Local host allocation remains unmeasured; source cache details remain in each record."
	} else if len(refs) > 0 {
		costNote = "Provider spend is unknown because at least one linked research record has an unknown provider_cost_usd. Local host allocation is unmeasured; see each record's cost_note."
	}
	setJSON, err := json.Marshal(set)
	if err != nil {
		return ForecastPlan{}, err
	}
	missingJSON, err := json.Marshal(missing)
	if err != nil {
		return ForecastPlan{}, err
	}
	refsJSON, err := json.Marshal(refs)
	if err != nil {
		return ForecastPlan{}, err
	}
	updateRow := s.db.QueryRowContext(ctx, `
		UPDATE demand_forecast_plans SET missing_inputs=$5,evidence_refs=$6,cost_note=$7,provider_cost_usd=$8
		WHERE id=(SELECT id FROM demand_forecast_plans WHERE target_line=$1 AND target_name=$2 AND query=$3 AND comparison_set=$4::jsonb
			AND status IN ('awaiting_inputs','awaiting_comparison_candidates') ORDER BY created_at DESC LIMIT 1)
		RETURNING id::text,target_line,target_name,query,comparison_set,comparison_count,created_at,compare_at,status,
			expected_impressions,expected_clicks,expected_conversions,actual_impressions,actual_clicks,actual_conversions,
			provider_cost_usd,cost_note,missing_inputs,evidence_refs`,
		in.TargetLine, in.TargetName, in.SeedKeyword, setJSON, missingJSON, refsJSON, costNote, providerCost,
	)
	if updated, updateErr := scanForecastPlan(updateRow); updateErr == nil {
		return updated, nil
	} else if updateErr != sql.ErrNoRows {
		return ForecastPlan{}, updateErr
	}
	return scanForecastPlan(s.db.QueryRowContext(ctx, `
		INSERT INTO demand_forecast_plans
			(target_line,target_name,query,comparison_set,comparison_count,created_at,compare_at,status,
			 provider_cost_usd,cost_note,missing_inputs,evidence_refs)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		RETURNING id::text,target_line,target_name,query,comparison_set,comparison_count,created_at,compare_at,status,
			 expected_impressions,expected_clicks,expected_conversions,actual_impressions,actual_clicks,actual_conversions,
			 provider_cost_usd,cost_note,missing_inputs,evidence_refs`,
		in.TargetLine, in.TargetName, in.SeedKeyword, setJSON, len(set), now, compareAt, status, providerCost, costNote, missingJSON, refsJSON,
	))
}

type forecastRow interface{ Scan(...any) error }

func scanForecastPlan(row forecastRow) (ForecastPlan, error) {
	var plan ForecastPlan
	var setJSON, missingJSON, refsJSON []byte
	var expectedImp, expectedClicks, expectedConv, actualImp, actualClicks, actualConv, cost sql.NullFloat64
	err := row.Scan(&plan.ID, &plan.TargetLine, &plan.TargetName, &plan.SeedKeyword, &setJSON, &plan.ComparisonCount,
		&plan.CreatedAt, &plan.CompareAt, &plan.Status, &expectedImp, &expectedClicks, &expectedConv, &actualImp, &actualClicks, &actualConv,
		&cost, &plan.CostNote, &missingJSON, &refsJSON)
	if err != nil {
		return ForecastPlan{}, err
	}
	setPtr := func(v sql.NullFloat64) *float64 {
		if !v.Valid {
			return nil
		}
		n := v.Float64
		return &n
	}
	plan.ExpectedImpressions, plan.ExpectedClicks, plan.ExpectedConversions = setPtr(expectedImp), setPtr(expectedClicks), setPtr(expectedConv)
	plan.ActualImpressions, plan.ActualClicks, plan.ActualConversions = setPtr(actualImp), setPtr(actualClicks), setPtr(actualConv)
	plan.ProviderCostUSD = setPtr(cost)
	if err := json.Unmarshal(setJSON, &plan.ComparisonSet); err != nil {
		return ForecastPlan{}, err
	}
	if err := json.Unmarshal(missingJSON, &plan.MissingInputs); err != nil {
		return ForecastPlan{}, err
	}
	if err := json.Unmarshal(refsJSON, &plan.EvidenceRefs); err != nil {
		return ForecastPlan{}, err
	}
	return plan, nil
}

func (s *SQLStore) ListForecastPlans(ctx context.Context, line string, limit int) ([]ForecastPlan, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("demand store is unavailable")
	}
	line = strings.ToUpper(strings.TrimSpace(line))
	if line != "O3" && line != "O14" {
		return nil, fmt.Errorf("target_line must be O3 or O14")
	}
	if limit < 1 || limit > 200 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id::text,target_line,target_name,query,comparison_set,comparison_count,created_at,compare_at,status,
			expected_impressions,expected_clicks,expected_conversions,actual_impressions,actual_clicks,actual_conversions,
			provider_cost_usd,cost_note,missing_inputs,evidence_refs
		FROM demand_forecast_plans WHERE target_line=$1 ORDER BY created_at DESC LIMIT $2`, line, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var plans []ForecastPlan
	for rows.Next() {
		var plan ForecastPlan
		var setJSON, missingJSON, refsJSON []byte
		var expectedImp, expectedClicks, expectedConv, actualImp, actualClicks, actualConv, cost sql.NullFloat64
		if err := rows.Scan(&plan.ID, &plan.TargetLine, &plan.TargetName, &plan.SeedKeyword, &setJSON, &plan.ComparisonCount,
			&plan.CreatedAt, &plan.CompareAt, &plan.Status, &expectedImp, &expectedClicks, &expectedConv, &actualImp, &actualClicks, &actualConv,
			&cost, &plan.CostNote, &missingJSON, &refsJSON); err != nil {
			return nil, err
		}
		setPtr := func(v sql.NullFloat64) *float64 {
			if !v.Valid {
				return nil
			}
			n := v.Float64
			return &n
		}
		plan.ExpectedImpressions, plan.ExpectedClicks, plan.ExpectedConversions = setPtr(expectedImp), setPtr(expectedClicks), setPtr(expectedConv)
		plan.ActualImpressions, plan.ActualClicks, plan.ActualConversions = setPtr(actualImp), setPtr(actualClicks), setPtr(actualConv)
		plan.ProviderCostUSD = setPtr(cost)
		if err := json.Unmarshal(setJSON, &plan.ComparisonSet); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(missingJSON, &plan.MissingInputs); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(refsJSON, &plan.EvidenceRefs); err != nil {
			return nil, err
		}
		plans = append(plans, plan)
	}
	return plans, rows.Err()
}
