//go:build audio_lab

package experiment

import (
	"errors"
	"math"
	"strings"
	"testing"

	experimentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment"
)

func TestValidateRecipeReturnsSpeakerProfilePolicyError(t *testing.T) {
	err := ValidateRecipe(&experimentv1.ExperimentRecipe{Speaker: &experimentv1.SpeakerExperimentRecipe{
		ExtractionEnabled: true,
	}})
	if !errors.Is(err, ErrSpeakerProfileRequired) {
		t.Fatalf("ValidateRecipe() error = %v, want ErrSpeakerProfileRequired", err)
	}
}

func TestValidateRecipeRejectsRealtimeTailEvidence(t *testing.T) {
	err := ValidateRecipe(&experimentv1.ExperimentRecipe{
		LatencyTailSeconds: 1,
		Cells: []*experimentv1.EvaluationCell{{
			EngineId: "engine", Strategy: "batch", ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_REALTIME, RepeatCount: 1,
		}},
	})
	if err == nil {
		t.Fatal("ValidateRecipe() unexpectedly accepted realtime tail evidence")
	}
}

func TestValidateRecipeBoundsInputGainConditions(t *testing.T) {
	for _, gainDB := range []float64{-80, -20, 0, 24} {
		err := ValidateRecipe(&experimentv1.ExperimentRecipe{Augmentation: &experimentv1.AugmentationRecipe{InputGainDb: []float64{gainDB}}})
		if err != nil {
			t.Errorf("ValidateRecipe(input_gain_db=%g) error = %v", gainDB, err)
		}
	}
	for _, gainDB := range []float64{-80.01, 24.01} {
		err := ValidateRecipe(&experimentv1.ExperimentRecipe{Augmentation: &experimentv1.AugmentationRecipe{InputGainDb: []float64{gainDB}}})
		if err == nil {
			t.Errorf("ValidateRecipe(input_gain_db=%g) unexpectedly succeeded", gainDB)
		}
	}
	err := ValidateRecipe(&experimentv1.ExperimentRecipe{Augmentation: &experimentv1.AugmentationRecipe{InputGainDb: []float64{math.NaN()}}})
	if err == nil || !strings.Contains(err.Error(), "must be a finite number") {
		t.Fatalf("ValidateRecipe(NaN) error = %v, want finite-number validation", err)
	}
}

func TestValidateRecipeBoundsVADProbabilityThresholdGrid(t *testing.T) {
	for _, threshold := range []float64{0, 0.5, 1} {
		if err := ValidateRecipe(&experimentv1.ExperimentRecipe{VadProbabilityThresholds: []float64{threshold}}); err != nil {
			t.Errorf("ValidateRecipe(threshold=%g) error = %v", threshold, err)
		}
	}
	for _, threshold := range []float64{-0.01, 1.01, math.NaN(), math.Inf(1)} {
		if err := ValidateRecipe(&experimentv1.ExperimentRecipe{VadProbabilityThresholds: []float64{threshold}}); err == nil {
			t.Errorf("ValidateRecipe(threshold=%g) unexpectedly succeeded", threshold)
		}
	}
	if err := ValidateRecipe(&experimentv1.ExperimentRecipe{VadProbabilityThresholds: []float64{0.5, 0.5}}); err == nil {
		t.Fatal("ValidateRecipe unexpectedly accepted a duplicate candidate threshold")
	}
}

func TestValidateRecipeBoundsNoiseGainCrossConditions(t *testing.T) {
	base := &experimentv1.AugmentationRecipe{NoiseTypes: []string{"white"}, InputGainDb: []float64{-20}, CrossNoiseWithInputGain: true}
	if err := ValidateRecipe(&experimentv1.ExperimentRecipe{Augmentation: base}); err != nil {
		t.Fatalf("ValidateRecipe(default SNR cross) error = %v", err)
	}
	base.SnrDb = make([]float64, 17)
	if err := ValidateRecipe(&experimentv1.ExperimentRecipe{Augmentation: base}); err == nil || !strings.Contains(err.Error(), "more than 16") {
		t.Fatalf("ValidateRecipe(17 cross combinations) error = %v, want 16-combination admission bound", err)
	}
	for _, augmentation := range []*experimentv1.AugmentationRecipe{
		{InputGainDb: []float64{-20}, CrossNoiseWithInputGain: true},
		{NoiseTypes: []string{"white"}, CrossNoiseWithInputGain: true},
	} {
		if err := ValidateRecipe(&experimentv1.ExperimentRecipe{Augmentation: augmentation}); err == nil || !strings.Contains(err.Error(), "requires noise_types and input_gain_db") {
			t.Errorf("ValidateRecipe(%+v) error = %v, want required cross inputs", augmentation, err)
		}
	}
}

func TestValidateRecipeAcceptsOnlyDeclaredReportRetentionModes(t *testing.T) {
	for _, mode := range []experimentv1.ReportRetentionMode{
		experimentv1.ReportRetentionMode_REPORT_RETENTION_MODE_UNSPECIFIED,
		experimentv1.ReportRetentionMode_REPORT_RETENTION_MODE_PRESERVE_TRANSCRIPTS,
		experimentv1.ReportRetentionMode_REPORT_RETENTION_MODE_METRICS_ONLY,
	} {
		if err := ValidateRecipe(&experimentv1.ExperimentRecipe{ReportRetentionMode: mode}); err != nil {
			t.Errorf("ValidateRecipe(mode=%s) error = %v", mode, err)
		}
	}
	if err := ValidateRecipe(&experimentv1.ExperimentRecipe{ReportRetentionMode: experimentv1.ReportRetentionMode(99)}); err == nil {
		t.Fatal("ValidateRecipe accepted an unknown report retention mode")
	}
}

func TestValidateRecipeRejectsExecutableGapsBeforeQueueing(t *testing.T) {
	tests := []struct {
		name string
		cell *experimentv1.EvaluationCell
	}{
		{name: "product path", cell: &experimentv1.EvaluationCell{EngineId: "engine", Strategy: "passthrough", ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_PRODUCT_PATH, RepeatCount: 1}},
		{name: "fault profile", cell: &experimentv1.EvaluationCell{EngineId: "engine", Strategy: "passthrough", ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_DETERMINISTIC, RepeatCount: 1, FaultProfile: "drop-tail"}},
		{name: "policy profile", cell: &experimentv1.EvaluationCell{EngineId: "engine", Strategy: "passthrough", ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_DETERMINISTIC, RepeatCount: 1, PolicyProfile: "strict"}},
		{name: "warm start", cell: &experimentv1.EvaluationCell{EngineId: "engine", Strategy: "passthrough", ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_DETERMINISTIC, RepeatCount: 1, WarmStart: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := ValidateRecipe(&experimentv1.ExperimentRecipe{Cells: []*experimentv1.EvaluationCell{tt.cell}}); err == nil {
				t.Fatal("ValidateRecipe unexpectedly accepted an unsupported execution mode")
			}
		})
	}
}

func TestValidateRecipeRejectsSpeakerStagesOnBatchCells(t *testing.T) {
	err := ValidateRecipe(&experimentv1.ExperimentRecipe{
		Cells:   []*experimentv1.EvaluationCell{{EngineId: "engine", Strategy: "batch", ReplayLane: experimentv1.ReplayLane_REPLAY_LANE_DETERMINISTIC, RepeatCount: 1}},
		Speaker: &experimentv1.SpeakerExperimentRecipe{TargetProfileId: "profile", ExtractionEnabled: true},
	})
	if err == nil {
		t.Fatal("ValidateRecipe unexpectedly accepted batch speaker extraction")
	}
}
