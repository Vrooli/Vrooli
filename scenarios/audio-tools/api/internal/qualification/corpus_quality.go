package trustfloor

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
)

// CorpusQualityMeasurementField is reserved to the experiment report owner.
// The current schema postdates the caller-write boundary.
const (
	CorpusQualityMeasurementField  = "quality_measurement"
	CorpusQualityMeasurementSchema = "corpus-quality-subgroups-v3"
	CorpusQualityCleanMaxWER       = 0.10
	CorpusQualityNoisyMaxWER       = 0.20
	CorpusQualityMinRefWords       = 3000
	CorpusQualityMinAccentRefWords = 500
)

func CorpusQualityAccents() []string {
	return []string{"", "uk", "us", "south_african"}
}

type CorpusQualityMetric struct {
	Name      string   `json:"name"`
	Condition string   `json:"condition"`
	Accent    string   `json:"accent,omitempty"`
	Available bool     `json:"available"`
	SNRDB     float64  `json:"snr_db"`
	WER       *float64 `json:"wer,omitempty"`
	RefWords  int      `json:"ref_words"`
	MaxWER    float64  `json:"max_wer"`
}

func corpusQualityMetricsPass(metrics []CorpusQualityMetric) bool {
	expected := make(map[string]float64, 12)
	for _, accent := range CorpusQualityAccents() {
		if accent == "" {
			expected["clean"] = CorpusQualityCleanMaxWER
			expected["noisy_20db"] = CorpusQualityNoisyMaxWER
			expected["noisy_10db"] = CorpusQualityNoisyMaxWER
			continue
		}
		prefix := "accent_noise:" + accent + ":"
		expected[prefix+"clean"] = CorpusQualityCleanMaxWER
		expected[prefix+"20db"] = CorpusQualityNoisyMaxWER
		expected[prefix+"10db"] = CorpusQualityNoisyMaxWER
	}
	for _, metric := range metrics {
		limit, required := expected[metric.Name]
		minWords := CorpusQualityMinRefWords
		if strings.HasPrefix(metric.Name, "accent_noise:") {
			minWords = CorpusQualityMinAccentRefWords
		}
		if !required || !metric.Available || metric.RefWords < minWords || metric.WER == nil ||
			math.IsNaN(*metric.WER) || *metric.WER < 0 || *metric.WER > limit || metric.MaxWER != limit {
			return false
		}
		delete(expected, metric.Name)
	}
	return len(expected) == 0
}

type qualityMachineReceipt struct {
	CorpusRevision string `json:"corpus_revision"`
	ProviderCell   struct {
		EngineID   string `json:"engine_id"`
		ModelID    string `json:"model_id"`
		Capability string `json:"capability"`
		Strategy   string `json:"strategy"`
	} `json:"provider_cell"`
	Acceptance map[string]struct {
		InBand                 bool `json:"in_band"`
		NegativeControlsPassed bool `json:"negative_controls_passed"`
	} `json:"acceptance"`
	QualityMeasurement struct {
		SchemaVersion string                `json:"schema_version"`
		Passed        bool                  `json:"passed"`
		Metrics       []CorpusQualityMetric `json:"metrics"`
		Corpus        struct {
			Revision string `json:"revision"`
			Eligible bool   `json:"eligible"`
		} `json:"corpus"`
		ProviderCell struct {
			EngineID      string `json:"engine_id"`
			ModelID       string `json:"model_id"`
			Capability    string `json:"capability"`
			Strategy      string `json:"strategy"`
			PolicyProfile string `json:"policy_profile"`
		} `json:"provider_cell"`
	} `json:"quality_measurement"`
}

// ValidateCorpusQuality joins the authored measurement to its persisted row.
func ValidateCorpusQuality(item QualificationEvidence, capability string) error {
	if item.Kind != QualificationCorpusQuality || !item.Passed {
		return errors.New("corpus quality requires a passing experiment report")
	}
	var machine qualityMachineReceipt
	if err := json.Unmarshal(item.MachineJSON, &machine); err != nil {
		return fmt.Errorf("parse owner quality receipt: %w", err)
	}
	claim := machine.Acceptance["corpus-quality"]
	for _, cell := range []struct {
		name, engine, model, capability, strategy string
	}{
		{"receipt provider cell", machine.ProviderCell.EngineID, machine.ProviderCell.ModelID, machine.ProviderCell.Capability, machine.ProviderCell.Strategy},
		{"quality measurement provider cell", machine.QualityMeasurement.ProviderCell.EngineID, machine.QualityMeasurement.ProviderCell.ModelID, machine.QualityMeasurement.ProviderCell.Capability, machine.QualityMeasurement.ProviderCell.Strategy},
	} {
		if cell.engine != item.EngineID || cell.model != item.ModelID || cell.capability != capability || cell.strategy != item.Strategy {
			return fmt.Errorf("%s identity does not match model %q capability %q and stored receipt", cell.name, item.ModelID, capability)
		}
	}
	measurement := machine.QualityMeasurement
	if measurement.SchemaVersion != CorpusQualityMeasurementSchema ||
		!measurement.Passed || !claim.InBand || !claim.NegativeControlsPassed ||
		!measurement.Corpus.Eligible || machine.CorpusRevision == "" || measurement.Corpus.Revision != machine.CorpusRevision ||
		measurement.ProviderCell.PolicyProfile != item.PolicyProfile || !corpusQualityMetricsPass(measurement.Metrics) {
		return errors.New("owner quality receipt lacks a passing measured quality outcome")
	}
	return nil
}
