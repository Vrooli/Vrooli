package visualhealth

import (
	"strings"
	"testing"

	pb "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth"
)

func TestInterceptedControlRequiresDirectHitEvidence(t *testing.T) {
	step := &pb.VisualStepArtifact{StepId: "detail", LayoutJson: `{
		"viewport":{"width":390,"height":820},
		"elements":[
		  {"tag":"button","nodeKey":"#view","width":150,"height":44,"centerInterceptedBy":"#grabber"},
		  {"tag":"button","nodeKey":"#disabled","width":100,"height":44,"disabled":true,"centerInterceptedBy":"#grabber"},
		  {"tag":"button","nodeKey":"#hidden","width":100,"height":44,"visibility":"hidden","centerInterceptedBy":"#grabber"},
		  {"tag":"button","nodeKey":"#unmeasured","width":100,"height":44}
		]}`}
	findings, _ := analyzeLayout(step)
	count := 0
	for _, f := range findings {
		if f.Code != "visual_control_intercepted" {
			continue
		}
		count++
		if f.Severity != severityError || f.Location != "#view" || !strings.Contains(f.Evidence, "#grabber") || f.StepId != step.StepId {
			t.Fatalf("incorrect hit evidence: %v", f)
		}
	}
	if count != 1 {
		t.Fatalf("want only the intercepted enabled control, got %v", findings)
	}
}

func TestDialogFrameOverflowRequiresMeasuredConstraint(t *testing.T) {
	step := &pb.VisualStepArtifact{StepId: "landscape", LayoutJson: `{
 "viewport":{"width":844,"height":390},
 "elements":[
 {"tag":"iframe","nodeKey":"#packet","width":796,"height":312,"dialogFrameHeight":249,"inScrollContainer":true},
 {"tag":"iframe","nodeKey":"#fit","width":796,"height":249,"dialogFrameHeight":249},
 {"tag":"iframe","nodeKey":"#rounding","width":796,"height":250,"dialogFrameHeight":249},
 {"tag":"iframe","nodeKey":"#unknown","width":796,"height":312},
 {"tag":"iframe","nodeKey":"#hidden","width":796,"height":312,"dialogFrameHeight":249,"display":"none"},
 {"tag":"div","nodeKey":"#list","width":796,"height":900,"dialogFrameHeight":249}
 ]}`}
	findings, _ := analyzeLayout(step)
	count := 0
	for _, finding := range findings {
		if finding.Code != "visual_dialog_frame_overflow" {
			continue
		}
		count++
		if finding.Location != "#packet" || finding.Severity != severityWarning || !strings.Contains(finding.Evidence, "249px") {
			t.Fatalf("incorrect evidence %v", finding)
		}
	}
	if count != 1 {
		t.Fatalf("expected one oversized frame, got %v", findings)
	}
}

func TestInspectorFrameUnderfillRequiresExclusiveMeasuredSpace(t *testing.T) {
	step := &pb.VisualStepArtifact{StepId: "decision", LayoutJson: `{
 "viewport":{"width":1200,"height":820},
 "elements":[
 {"tag":"iframe","nodeKey":"#collapsed","rect":{"width":752,"height":150},"inspectorFrameHeight":679,"dialogFrameHeight":679},
 {"tag":"iframe","nodeKey":"#fit","width":752,"height":679,"inspectorFrameHeight":679},
 {"tag":"iframe","nodeKey":"#rounding","width":752,"height":678,"inspectorFrameHeight":679},
 {"tag":"iframe","nodeKey":"#bounded","width":752,"height":400,"inspectorFrameHeight":679,"dialogFrameHeight":400},
 {"tag":"iframe","nodeKey":"#preview","width":752,"height":150,"dialogFrameHeight":679},
 {"tag":"iframe","nodeKey":"#hidden","width":752,"height":150,"inspectorFrameHeight":679,"display":"none"},
 {"tag":"div","nodeKey":"#list","width":752,"height":150,"inspectorFrameHeight":679}
 ]}`}
	findings, _ := analyzeLayout(step)
	count := 0
	for _, finding := range findings {
		if finding.Code != "visual_inspector_frame_underfill" {
			continue
		}
		count++
		if finding.Location != "#collapsed" || !strings.Contains(finding.Evidence, "679px") || finding.Severity != severityWarning {
			t.Fatalf("incorrect underfill evidence %v", finding)
		}
	}
	if count != 1 {
		t.Fatalf("expected only collapsed document, got %v", findings)
	}
}
