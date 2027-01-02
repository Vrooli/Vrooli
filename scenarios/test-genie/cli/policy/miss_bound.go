package policy

import "math"

// MissBound describes a statistical check on operator-supplied counts. It
// cannot qualify the runs behind those counts or authorize a policy rollout.
type MissBound struct {
	Pairs          int64   `json:"pairs"`
	Misses         int64   `json:"misses"`
	UpperMissRate  float64 `json:"upperMissRate"`
	WithinLimit    bool    `json:"withinLimit"`
	EvidenceStatus string  `json:"evidenceStatus"`
}

const missBoundEvidenceStatus = "counts_only_not_run_verified"

func calculateMissBound(budget ShadowBudget, pairs, misses int64) (MissBound, error) {
	if pairs < 1 || pairs > 1<<53 || misses < 0 || misses > pairs {
		return MissBound{}, invalid("observed counts require positive pairs and misses between zero and pairs")
	}
	upper := 1.0
	switch {
	case misses == 0:
		upper = -math.Expm1(math.Log(budget.AlphaPerLook) / float64(pairs))
	case misses < pairs:
		// Bound work for the direct exact-tail sum used by the CLI.
		if pairs > 1_000_000 {
			return MissBound{}, invalid("mixed outcomes support at most one million pairs in the exact calculation")
		}
		upper = upperBinomialMissRate(pairs, misses, budget.AlphaPerLook)
	}
	return MissBound{
		Pairs: pairs, Misses: misses, UpperMissRate: upper,
		WithinLimit: upper <= budget.MissLimit, EvidenceStatus: missBoundEvidenceStatus,
	}, nil
}

// The one-sided Clopper–Pearson upper bound solves P_p(X <= misses) = alpha.
// This probability decreases with p. Returning the upper end of the bracket
// avoids understating the limit due to bisection rounding.
func upperBinomialMissRate(pairs, misses int64, alpha float64) float64 {
	low, high := 0.0, 1.0
	logAlpha := math.Log(alpha)
	for range 64 {
		mid := low + (high-low)/2
		if mid == low || mid == high {
			break
		}
		if logBinomialLowerTail(pairs, misses, mid) > logAlpha {
			low = mid
		} else {
			high = mid
		}
	}
	return high
}

func logBinomialLowerTail(pairs, misses int64, rate float64) float64 {
	logSurvival := math.Log1p(-rate)
	logOdds := math.Log(rate) - logSurvival
	term := float64(pairs) * logSurvival
	sum := term
	for k := int64(1); k <= misses; k++ {
		term += math.Log(float64(pairs-k+1)/float64(k)) + logOdds
		peak, floor := max(sum, term), min(sum, term)
		sum = peak + math.Log1p(math.Exp(floor-peak))
	}
	return sum
}
