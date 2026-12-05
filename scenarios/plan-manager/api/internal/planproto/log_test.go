package planproto

import (
	"slices"
	"testing"

	"plan-manager/internal/planmodel"
)

func TestLogEntryRetainsHistoricalBugDraftWithoutRepairCommand(t *testing.T) {
	capture := planmodel.CaptureDisposition{
		State: "draft", DraftID: "draft-42", Needs: []string{"actual"},
		Warnings:   []string{"reproduction is incomplete"},
		NextAction: []string{"prompt-manager", "team", "bug-repair", "scenario-qa", "draft-42"},
	}
	entry := planmodel.LogEntry{
		Type:     planmodel.LogEntryBugReport,
		Capture:  capture,
		Evidence: []string{"run:42"},
		Downstream: planmodel.DownstreamRef{
			System: "scenario-qa", Kind: "bug_report", Reference: "knw-42", Capture: capture,
		},
	}
	out := LogEntryToProto(entry)
	for _, data := range []struct {
		draftID string
		action  []string
		needs   []string
	}{
		{out.GetCapture().GetDraftId(), out.GetCapture().GetNextAction(), out.GetCapture().GetNeeds()},
		{out.GetDownstream().GetCapture().GetDraftId(), out.GetDownstream().GetCapture().GetNextAction(), out.GetDownstream().GetCapture().GetNeeds()},
	} {
		if data.draftID != "draft-42" || len(data.action) != 0 || !slices.Equal(data.needs, capture.Needs) {
			t.Fatalf("historical draft projection = %+v", data)
		}
	}
	if !slices.Equal(out.GetEvidence(), entry.Evidence) || out.GetDownstream().GetReference() != "knw-42" {
		t.Fatalf("historical provenance lost: %v", out)
	}
	if len(entry.Capture.NextAction) == 0 || len(entry.Downstream.Capture.NextAction) == 0 {
		t.Fatal("projection changed the source entry")
	}

	entry.Type = planmodel.LogEntryRecord
	entry.Capture.NextAction = []string{"swarm-manager", "records", "edit", "draft-42"}
	record := LogEntryToProto(entry)
	if !slices.Equal(record.GetCapture().GetNextAction(), entry.Capture.NextAction) {
		t.Fatalf("record repair action lost: %v", record.GetCapture())
	}
}
