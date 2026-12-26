// Package prosedetect scores prose for how machine-generated it reads.
//
// It is deliberately small, deterministic and offline: a fixed, versioned
// feature vector plus a calibration document (data) produce a probability in
// [0,1], a band, and the per-feature contributions that moved the score. It
// depends only on textmetrics for the shared statistical primitives.
//
// Two rules the package holds:
//
//   - A calibration is data, not code. A better detector is a new calibration
//     file with a new revision; the scorer never changes to learn something.
//   - Short text fails closed. Below MinWords the result is not confident and
//     the band is "unknown" — never silently "human". A detector that guesses
//     human from three words is worse than one that abstains.
package prosedetect

import "math"

// Bands a score can land in.
const (
	BandHuman   = "human"
	BandMixed   = "mixed"
	BandAI      = "ai"
	BandUnknown = "unknown"
)

// Contribution is one feature's signed push on the logit, retained so a reader
// can see why a text scored where it did.
type Contribution struct {
	Name         string  `json:"name"`
	Value        float64 `json:"value"`
	Z            float64 `json:"z"`
	Weight       float64 `json:"weight"`
	Contribution float64 `json:"contribution"`
}

// Result is one text's detection reading.
type Result struct {
	CalibrationID        string         `json:"calibration_id"`
	Reliability          string         `json:"reliability"`
	AILikelihood         float64        `json:"ai_likelihood"`
	Logit                float64        `json:"logit"`
	Band                 string         `json:"band"`
	Flagged              bool           `json:"flagged"`
	Confident            bool           `json:"confident"`
	InsufficientEvidence bool           `json:"insufficient_evidence"`
	Words                int            `json:"words"`
	Sentences            int            `json:"sentences"`
	Contributions        []Contribution `json:"contributions"`
	Notes                []string       `json:"notes"`
}

// Score applies a calibration to a text.
func Score(cal Calibration, text string) Result {
	vector := Features(text)
	logit := cal.Intercept
	contributions := make([]Contribution, 0, len(cal.Features))
	for _, weight := range cal.Features {
		value, _ := vector.Value(weight.Name)
		scale := weight.Scale
		if scale <= 0 {
			scale = 1
		}
		z := (value - weight.Mean) / scale
		push := weight.Weight * z
		logit += push
		contributions = append(contributions, Contribution{
			Name: weight.Name, Value: value, Z: round(z, 6), Weight: weight.Weight, Contribution: round(push, 6),
		})
	}
	likelihood := sigmoid(logit)
	result := Result{
		CalibrationID: cal.ID,
		Reliability:   cal.Reliability,
		AILikelihood:  round(likelihood, 6),
		Logit:         round(logit, 6),
		Flagged:       likelihood >= cal.Thresholds.Flag,
		Words:         vector.Words,
		Sentences:     vector.Sentences,
		Contributions: contributions,
	}
	switch {
	case likelihood <= cal.Thresholds.HumanMax:
		result.Band = BandHuman
	case likelihood >= cal.Thresholds.AIMin:
		result.Band = BandAI
	default:
		result.Band = BandMixed
	}
	if vector.Words < cal.MinWords {
		result.InsufficientEvidence = true
		result.Confident = false
		result.Band = BandUnknown
		result.Notes = append(result.Notes, "text is shorter than the calibration's minimum; the reading is not confident")
	} else {
		result.Confident = true
	}
	if cal.Reliability != "fitted" {
		result.Notes = append(result.Notes, "calibration reliability is "+cal.Reliability+"; fit on a labeled corpus for a measured detector")
	}
	return result
}

// ScoreDefault scores a text with the shipped prior.
func ScoreDefault(text string) Result { return Score(MustDefaultCalibration(), text) }

func sigmoid(z float64) float64 {
	if z >= 0 {
		return 1 / (1 + math.Exp(-z))
	}
	exp := math.Exp(z)
	return exp / (1 + exp)
}
