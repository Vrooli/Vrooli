package discovery

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	facts "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"tidiness-manager/internal/testutil"
)

func TestExpandedSourceFramesExposeWeightedEstimatesWithoutFleetRates(t *testing.T) {
	want := map[string]struct {
		frame                 string
		cases                 int
		tp, fp, fn, tn        int
		precision, recall     float64
		precisionCI, recallCI [2]float64
	}{
		"dead.private-top-level-function": {
			frame: "dr7-private-function-31-target-source-review-v2", cases: 121,
			tp: 47, fp: 2, fn: 5, tn: 67,
			precision: .9481741410557977, recall: .07359339318547548,
			precisionCI: [2]float64{.8309859154929577, 1}, recallCI: [2]float64{.02751240733122765, .5690999291282779},
		},
		"complexity.large-branching-function": {
			frame: "dr7-complexity-31-target-current-snapshot-v1", cases: 305,
			tp: 72, fp: 4, fn: 74, tn: 155,
			precision: .971015273204706, recall: .24496129079281093,
			precisionCI: [2]float64{.8925343120004023, 1}, recallCI: [2]float64{.13953777555467015, .545592374529187},
		},
		"duplication.identical-package-struct-shape": {
			frame: "dr7-struct-shape-31-target-pair-challenge-v1", cases: 217,
			tp: 135, fp: 0, fn: 4, tn: 78,
			precision: 1, recall: .970697647799462,
			precisionCI: [2]float64{1, 1}, recallCI: [2]float64{.9134550371872887, .9871330920788098},
		},
	}
	for _, detector := range New().Describe() {
		expected, ok := want[detector.ID]
		if !ok {
			continue
		}
		if detector.Calibration.Precision != nil || detector.Calibration.Recall != nil || detector.Calibration.RepresentativeSample {
			t.Fatalf("%s promoted a current-source frame to fleet rates: %+v", detector.ID, detector.Calibration)
		}
		var frame *CalibrationFrame
		for i := range detector.Calibration.EvidenceFrames {
			if detector.Calibration.EvidenceFrames[i].FrameID == expected.frame {
				frame = &detector.Calibration.EvidenceFrames[i]
				break
			}
		}
		if frame == nil || frame.Cases != expected.cases || frame.TruePositive != expected.tp || frame.FalsePositive != expected.fp ||
			frame.FalseNegative != expected.fn || frame.TrueNegative != expected.tn || frame.WeightedEstimate == nil {
			t.Fatalf("%s expanded source frame differs from adjudication: %+v", detector.ID, frame)
		}
		weighted := frame.WeightedEstimate
		if weighted.Precision != expected.precision || weighted.Recall != expected.recall || weighted.PrecisionCI95 != expected.precisionCI || weighted.RecallCI95 != expected.recallCI {
			t.Fatalf("%s weighted estimate differs from the reviewed frame: %+v", detector.ID, weighted)
		}
	}
}

func TestSupportedRecommendationConsumerReturnsExpandedLensResults(t *testing.T) {
	want := map[string]struct {
		caseID string
		frame  string
	}{
		"dead.private-top-level-function":            {caseID: "dr7-pf-v2-p013", frame: "dr7-private-function-31-target-source-review-v2"},
		"complexity.large-branching-function":        {caseID: "dr7-cx-v1-cx-005", frame: "dr7-complexity-31-target-current-snapshot-v1"},
		"duplication.identical-package-struct-shape": {caseID: "dr7-ss-v1-8d76ed588119-1-2", frame: "dr7-struct-shape-31-target-pair-challenge-v1"},
	}
	cases := map[string]corpusCase{}
	for _, c := range corpusCases() {
		cases[c.ID] = c
	}
	registry := New()
	for detectorID, selected := range want {
		c, ok := cases[selected.caseID]
		if !ok {
			t.Fatalf("missing recommendation fixture %s", selected.caseID)
		}
		if c.DetectorID != detectorID || c.Predicted == nil || !*c.Predicted {
			t.Fatalf("fixture does not record a hit for %s: %+v", detectorID, c)
		}
		target := strings.Split(c.Source, "/")[1]
		targetRoot := filepath.Join("/repo/scenarios", target)
		unitsByArea := map[string][]*common.CodeGraphNode{}
		for _, sym := range c.Symbols {
			parts := strings.SplitN(sym.Path, "/", 3)
			if len(parts) != 3 {
				t.Fatalf("invalid sample source path %q", sym.Path)
			}
			area, relative := parts[1], parts[2]
			attrs := map[string]string{
				"signature": sym.Signature, "type_expression": sym.TypeExpression,
				"body_hash": sym.BodyHash, "start_line": strconv.Itoa(sym.Start),
				"end_line": strconv.Itoa(sym.End), "body_lines": strconv.Itoa(sym.BodyLines),
				"package_name_occurrences": strconv.Itoa(sym.Occurrences),
				"cyclomatic_complexity":    strconv.Itoa(sym.Complexity),
				"exported":                 strconv.FormatBool(sym.Exported), "package_id": sym.Package,
				"receiver": sym.Receiver,
			}
			unitsByArea[area] = append(unitsByArea[area], testutil.GraphNode(sym.Name+"-"+strconv.Itoa(sym.Start), sym.Name, relative, attrs))
		}
		var units []testutil.GraphUnit
		for area, nodes := range unitsByArea {
			units = append(units, testutil.GraphUnit{ID: "dr7:" + area, Language: "go", RootPath: filepath.Join(targetRoot, area), Nodes: nodes})
		}
		report := testutil.GraphReport(targetRoot, units...)
		report.Target.Requested = &facts.CodeTarget{Scenario: target}
		result := registry.Recommend(report, nil, 0, 0)
		found := false
		for _, opportunity := range result.Recommendations {
			if opportunity.DetectorID != detectorID {
				continue
			}
			found = true
			frameFound := false
			for _, frame := range opportunity.Calibration.EvidenceFrames {
				if frame.FrameID == selected.frame && frame.WeightedEstimate != nil {
					frameFound = true
				}
			}
			if !frameFound {
				t.Fatalf("%s recommendation did not carry weighted evidence frame %s: %+v", detectorID, selected.frame, opportunity.Calibration)
			}
		}
		if !found {
			t.Fatalf("supported in-process consumer returned no recommendation for %s", detectorID)
		}
	}
}
