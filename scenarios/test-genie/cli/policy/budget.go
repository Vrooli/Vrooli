package policy

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"

	"github.com/vrooli/cli-core/cliapp"
)

type ShadowBudget struct {
	MissLimit                 float64    `json:"missLimit"`
	FamilyConfidence          float64    `json:"familyConfidence"`
	Cohorts                   int        `json:"cohorts"`
	LooksPerCohort            int        `json:"looksPerCohort"`
	AlphaPerLook              float64    `json:"alphaPerLook"`
	ZeroMissPairsPerCohort    int64      `json:"zeroMissPairsPerCohort"`
	IllustrativePairCount     int64      `json:"illustrativePairCount,omitempty"`
	IllustrativeUpperMissRate *float64   `json:"illustrativeUpperMissRate,omitempty"`
	Observed                  *MissBound `json:"observed,omitempty"`
}

// For zero misses in n independent Bernoulli trials, the one-sided exact
// upper limit p solves (1-p)^n = alpha. Allocate alpha equally across all
// preregistered cohorts and looks by the union bound.
func shadowBudget(limit, confidence float64, cohorts, looks int, illustrativePairs int64) (ShadowBudget, error) {
	if !(limit > 0 && limit < 1 && confidence > 0 && confidence < 1) ||
		cohorts < 1 || looks < 1 || illustrativePairs < 0 {
		return ShadowBudget{}, invalid("miss limit and confidence must be between zero and one; cohorts and looks must be positive")
	}
	alpha := (1 - confidence) / float64(cohorts) / float64(looks)
	logAlpha := math.Log(alpha)
	count := math.Ceil(logAlpha / math.Log1p(-limit))
	if count > 1<<53 {
		return ShadowBudget{}, invalid("the requested sample exceeds exact integer representation")
	}
	upper := func(n float64) float64 { return -math.Expm1(logAlpha / n) }
	if count > 1 && upper(count-1) <= limit {
		count--
	}
	if upper(count) > limit {
		count++
	}
	result := ShadowBudget{
		MissLimit: limit, FamilyConfidence: confidence, Cohorts: cohorts, LooksPerCohort: looks,
		AlphaPerLook: alpha, ZeroMissPairsPerCohort: int64(count), IllustrativePairCount: illustrativePairs,
	}
	if illustrativePairs > 0 {
		bound := upper(float64(illustrativePairs))
		result.IllustrativeUpperMissRate = &bound
	}
	return result, nil
}

func runBudget(ctx cliapp.RunContext) error {
	limit, limitErr := strconv.ParseFloat(ctx.Flag("miss-limit"), 64)
	confidence, confidenceErr := strconv.ParseFloat(ctx.Flag("confidence"), 64)
	cohorts, cohortsErr := strconv.Atoi(ctx.Flag("cohorts"))
	looks, looksErr := strconv.Atoi(ctx.Flag("looks"))
	illustrative, illustrativeErr := strconv.ParseInt(ctx.Flag("illustrative-pairs"), 10, 64)
	if limitErr != nil || confidenceErr != nil || cohortsErr != nil || looksErr != nil || illustrativeErr != nil {
		return invalid("budget requires numeric miss-limit, confidence, cohorts, looks, and illustrative-pairs")
	}
	budget, err := shadowBudget(limit, confidence, cohorts, looks, illustrative)
	if err != nil {
		return err
	}
	pairText, missText := ctx.Flag("observed-pairs"), ctx.Flag("observed-misses")
	if pairText != "" || missText != "" {
		pairs, pairErr := strconv.ParseInt(pairText, 10, 64)
		misses, missErr := strconv.ParseInt(missText, 10, 64)
		if pairErr != nil || missErr != nil {
			return invalid("supply both observed-pairs and observed-misses as counts")
		}
		bound, err := calculateMissBound(budget, pairs, misses)
		if err != nil {
			return err
		}
		budget.Observed = &bound
	}
	return writeBudget(ctx.Stdout(), budget, ctx.JSON())
}

func writeBudget(out io.Writer, budget ShadowBudget, asJSON bool) error {
	if asJSON {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(budget)
	}
	_, err := fmt.Fprintf(out, "Shadow sample budget: %d independent zero-miss pairs per cohort\n  %.2f%% family confidence, %.2f%% miss limit, %d cohort(s), %d look(s) per cohort\n",
		budget.ZeroMissPairsPerCohort, 100*budget.FamilyConfidence, 100*budget.MissLimit, budget.Cohorts, budget.LooksPerCohort)
	if err != nil {
		return err
	}
	if budget.IllustrativeUpperMissRate != nil {
		_, err = fmt.Fprintf(out, "  With %d independent pairs and zero misses, the upper miss rate is %.3f%%\n",
			budget.IllustrativePairCount, 100*(*budget.IllustrativeUpperMissRate))
	}
	if err == nil && budget.Observed != nil {
		observed := budget.Observed
		_, err = fmt.Fprintf(out, "  Supplied counts: %d misses in %d independent pairs; upper rate %.6f%%; within limit: %t\n",
			observed.Misses, observed.Pairs, 100*observed.UpperMissRate, observed.WithinLimit)
		if err == nil {
			_, err = fmt.Fprintf(out, "  Evidence status: %s; counts are not verified against run receipts\n", observed.EvidenceStatus)
		}
	}
	return err
}
