package discovery

import "testing"

func TestLargeBranchingFunctionsUsesComplexityAndSizeGate(t *testing.T) {
	base := symbol{language: "go", name: "process", signature: "func()", path: "x.go", start: 4, end: 70, bodyLines: 44, complexity: 15}
	cases := []struct {
		name string
		edit func(*symbol)
		want int
	}{
		{"positive", func(*symbol) {}, 1},
		{"low-complexity", func(s *symbol) { s.complexity = 14 }, 0},
		{"small-body", func(s *symbol) { s.bodyLines = 39 }, 0},
		{"non-go", func(s *symbol) { s.language = "typescript" }, 0},
		{"invalid-span", func(s *symbol) { s.end = 3 }, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			candidate := base
			tc.edit(&candidate)
			got := largeBranchingFunctions([]symbol{candidate})
			if len(got) != tc.want {
				t.Fatalf("got %d recommendations, want %d", len(got), tc.want)
			}
			if tc.want > 0 && (got[0].RemovableLines != 0 || got[0].ReplacementLines != 0) {
				t.Fatalf("complexity lens must not claim deletion: %+v", got[0])
			}
		})
	}
}

func TestNewLensesHaveBoundedSourceCalibration(t *testing.T) {
	want := map[string]struct {
		frame  string
		cases  int
		tp, fp int
		fn, tn int
	}{
		"dead.private-top-level-function": {
			frame: "dr7-private-function-reviewed-boundary-v1", cases: 2, tp: 1, tn: 1,
		},
		"duplication.identical-package-struct-shape": {
			frame: "dr7-identical-struct-shape-reviewed-boundary-v1", cases: 2, tp: 1, tn: 1,
		},
		"complexity.large-branching-function": {
			frame: "dr7-large-branching-function-reviewed-boundary-v1", cases: 2, tp: 1, tn: 1,
		},
	}
	for _, detector := range New().Describe() {
		expected, ok := want[detector.ID]
		if !ok {
			continue
		}
		if detector.Calibration.Precision != nil || detector.Calibration.Recall != nil || detector.Calibration.RepresentativeSample {
			t.Fatalf("%s promoted bounded cases to fleet rates: %+v", detector.ID, detector.Calibration)
		}
		var frame *CalibrationFrame
		for i := range detector.Calibration.EvidenceFrames {
			if detector.Calibration.EvidenceFrames[i].FrameID == expected.frame {
				frame = &detector.Calibration.EvidenceFrames[i]
				break
			}
		}
		if frame == nil || !frame.CompleteCensus || !frame.AdjudicationComplete || !frame.ResponseComplete || frame.Cases != expected.cases ||
			frame.TruePositive != expected.tp || frame.FalsePositive != expected.fp || frame.FalseNegative != expected.fn || frame.TrueNegative != expected.tn {
			t.Fatalf("%s source-backed case census differs from adjudication: %+v", detector.ID, frame)
		}
		if frame.Precision == nil || *frame.Precision != 1 || frame.Recall == nil || *frame.Recall != 1 {
			t.Fatalf("%s failed bounded calibration: %+v", detector.ID, frame)
		}
	}
}
