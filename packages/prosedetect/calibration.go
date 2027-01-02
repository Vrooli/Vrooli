package prosedetect

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

// CalibrationSchema is the identity of the calibration document. A calibration
// is data: a fitted model is a new file with a new revision, never an engine
// edit. That is what lets a better detector ship without touching the scorer.
const CalibrationSchema = "prosedetect-calibration/v1"

//go:embed calibrations/prior.json
var priorJSON []byte

// FeatureWeight normalizes one feature and gives its logistic weight. A feature
// with weight 0 is recorded (so the vector stays complete) but does not move
// the score.
type FeatureWeight struct {
	Name   string  `json:"name"`
	Mean   float64 `json:"mean"`
	Scale  float64 `json:"scale"`
	Weight float64 `json:"weight"`
}

// Thresholds are the band and flag cutoffs on the calibrated probability.
type Thresholds struct {
	HumanMax float64 `json:"human_max"`
	AIMin    float64 `json:"ai_min"`
	Flag     float64 `json:"flag"`
}

// Provenance names where a calibration came from. It is required so a reader can
// tell a documented prior from a model fit on a labeled corpus.
type Provenance struct {
	SourceKind string `json:"source_kind"`
	Source     string `json:"source"`
	Confidence string `json:"confidence"`
	ObservedAt string `json:"observed_at"`
}

// Calibration is a complete, self-describing detector.
type Calibration struct {
	Schema         string          `json:"schema"`
	ID             string          `json:"id"`
	Revision       string          `json:"revision"`
	FeatureVersion string          `json:"feature_version"`
	Reliability    string          `json:"reliability"` // "prior" or "fitted"
	MinWords       int             `json:"min_words"`
	Intercept      float64         `json:"intercept"`
	Features       []FeatureWeight `json:"features"`
	Thresholds     Thresholds      `json:"thresholds"`
	TargetFPR      float64         `json:"target_fpr"`
	Provenance     Provenance      `json:"provenance"`
	Notes          []string        `json:"notes"`
}

// DefaultCalibration returns the shipped prior. A prior is a documented starting
// point, not a measured detector: fit a calibration on a labeled corpus before
// treating a number as reliable.
func DefaultCalibration() (Calibration, error) {
	var cal Calibration
	if err := json.Unmarshal(priorJSON, &cal); err != nil {
		return Calibration{}, fmt.Errorf("parse embedded prior: %w", err)
	}
	if err := cal.Validate(); err != nil {
		return Calibration{}, fmt.Errorf("embedded prior invalid: %w", err)
	}
	return cal, nil
}

// MustDefaultCalibration is DefaultCalibration for package-level callers and
// tests where an invalid embedded prior is a build defect, not a runtime case.
func MustDefaultCalibration() Calibration {
	cal, err := DefaultCalibration()
	if err != nil {
		panic(err)
	}
	return cal
}

// LoadCalibration reads a calibration document from disk and validates it.
func LoadCalibration(path string) (Calibration, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return Calibration{}, err
	}
	var cal Calibration
	if err := json.Unmarshal(body, &cal); err != nil {
		return Calibration{}, fmt.Errorf("parse calibration: %w", err)
	}
	if err := cal.Validate(); err != nil {
		return Calibration{}, err
	}
	return cal, nil
}

// Validate rejects a calibration that would score with unknown features, a
// non-versioned feature set, or unordered thresholds.
func (c Calibration) Validate() error {
	if c.Schema != CalibrationSchema {
		return fmt.Errorf("calibration schema must be %q", CalibrationSchema)
	}
	if c.ID == "" || c.Revision == "" {
		return errors.New("calibration id and revision are required")
	}
	if c.FeatureVersion != FeatureVersion {
		return fmt.Errorf("calibration feature_version %q does not match %q", c.FeatureVersion, FeatureVersion)
	}
	if c.Reliability != "prior" && c.Reliability != "fitted" {
		return fmt.Errorf("calibration reliability must be prior or fitted, got %q", c.Reliability)
	}
	if c.MinWords < 0 {
		return errors.New("calibration min_words must be >= 0")
	}
	if !(0 <= c.Thresholds.HumanMax && c.Thresholds.HumanMax < c.Thresholds.AIMin && c.Thresholds.AIMin <= 1) {
		return errors.New("calibration thresholds must satisfy 0 <= human_max < ai_min <= 1")
	}
	if c.Thresholds.Flag < 0 || c.Thresholds.Flag > 1 {
		return errors.New("calibration flag threshold must be in [0,1]")
	}
	if c.TargetFPR < 0 || c.TargetFPR > 1 {
		return errors.New("calibration target_fpr must be in [0,1]")
	}
	known := map[string]bool{}
	for _, name := range featureNames {
		known[name] = true
	}
	seen := map[string]bool{}
	nonzero := 0
	for _, weight := range c.Features {
		if !known[weight.Name] {
			return fmt.Errorf("calibration names unknown feature %q", weight.Name)
		}
		if seen[weight.Name] {
			return fmt.Errorf("calibration repeats feature %q", weight.Name)
		}
		seen[weight.Name] = true
		if weight.Scale <= 0 {
			return fmt.Errorf("calibration feature %q scale must be > 0", weight.Name)
		}
		if weight.Weight != 0 {
			nonzero++
		}
	}
	if len(c.Features) == 0 || nonzero == 0 {
		return errors.New("calibration has no weighted features")
	}
	if c.Provenance.SourceKind == "" || c.Provenance.Source == "" {
		return errors.New("calibration provenance is incomplete")
	}
	return nil
}

// Weights returns the normalized weights as a name-keyed lookup.
func (c Calibration) Weights() map[string]FeatureWeight {
	out := make(map[string]FeatureWeight, len(c.Features))
	for _, weight := range c.Features {
		out[weight.Name] = weight
	}
	return out
}
