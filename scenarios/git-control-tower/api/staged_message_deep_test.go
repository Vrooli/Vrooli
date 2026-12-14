package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"git-control-tower/internal/stagedmessages"
	ampb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
	"google.golang.org/protobuf/types/known/structpb"
)

func stagedDeepInput(count int) stagedmessages.DraftInput {
	in := stagedmessages.DraftInput{FormatVersion: 3, JobID: "deep-job", ContinuationOfJobID: "old-job", Snapshot: &v1.StagedMessageSnapshot{RepositoryId: "repo", Digest: "deep-subject"}, PriorResult: &v1.StagedMessageSuggestion{Title: "Previous draft", Body: "Preserve previously described behavior.", Coverage: &v1.StagedMessageCoverage{Partial: true}}}
	for i := 0; i < count; i++ {
		path := fmt.Sprintf("scenarios/scope-%02d/file-%04d.go", i%12, i)
		in.Snapshot.Files = append(in.Snapshot.Files, &v1.StagedMessageFile{Path: path, EditCount: 1, OmissionReason: "quick sample omitted this patch"})
		in.PriorResult.Coverage.UncoveredPaths = append(in.PriorResult.Coverage.UncoveredPaths, path)
	}
	return in
}

func TestDirectDeepWorkflowInputHasNoSyntheticParentCoverage(t *testing.T) {
	in := stagedmessages.DraftInput{FormatVersion: 4, Mode: v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP, JobID: "initial-deep-job", Snapshot: &v1.StagedMessageSnapshot{RepositoryId: "repo", Digest: "initial-subject"}}
	in.Snapshot.Files = []*v1.StagedMessageFile{
		{Path: "src/one.go", EditCount: 1, Patch: "@@ -1 +1 @@\n-old\n+new\n"},
		{Path: "src/two.go", EditCount: 1, OmissionReason: "quick sample omitted detail"},
	}
	packed, err := packageStagedMessageInput(in, "/workspace/registered-fixture")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(packed)
	if err != nil {
		t.Fatal(err)
	}
	var projection stagedMessageCompactInput
	if err := json.Unmarshal(raw, &projection); err != nil {
		t.Fatal(err)
	}
	if projection.FormatVersion != 4 || projection.DraftContext.InvestigationMode != "deep" || projection.DraftContext.EvidenceJobID != in.JobID || projection.DraftContext.PreviousTitle != "" || projection.DraftContext.PreviousBody != "" || len(projection.DraftContext.PreviouslyCoveredIDs) != 0 {
		t.Fatalf("initial deep workflow input implied a parent draft: %+v", projection.DraftContext)
	}
	if len(projection.DraftContext.Files) != 1 || projection.DraftContext.Files[0].ID != 1 || !projection.DraftContext.Files[0].CompletePatch || projection.DraftContext.Files[0].Patch != in.Snapshot.Files[0].Patch {
		t.Fatal("initial deep admission did not include the representative immutable patch already captured for this job")
	}
	if !projection.DraftContext.InventoryComplete || len(projection.DraftContext.Inventory) != 2 || projection.DraftContext.Inventory[0].ID != 1 || projection.DraftContext.Inventory[0].Path != "src/one.go" {
		t.Fatal("deep initial admission did not include its complete bounded immutable inventory")
	}
	if strings.Contains(strings.Join(projection.DraftContext.Limitations, " "), "still write the best supported message") == false {
		t.Fatal("initial deep instructions still make the evidence CLI a drafting prerequisite")
	}
}

func TestDirectDeepLargeSelectionKeepsCapturedPatchesWhenInventoryExceedsPrompt(t *testing.T) {
	in := stagedmessages.DraftInput{FormatVersion: 4, Mode: v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP, JobID: "large-initial-deep-job", Snapshot: &v1.StagedMessageSnapshot{RepositoryId: "repo", Digest: "large-initial-subject"}}
	for index := 0; index < 595; index++ {
		file := &v1.StagedMessageFile{Path: fmt.Sprintf("scenarios/scope-%02d/file-%04d.go", index%12, index), EditCount: 1, OmissionReason: "representative patch not captured"}
		if index < 64 {
			file.Patch = fmt.Sprintf("@@ -1 +1 @@\n-old %d\n+new behavior %d\n", index, index)
			file.OmissionReason = ""
		}
		in.Snapshot.Files = append(in.Snapshot.Files, file)
	}
	packed, err := packageStagedMessageInput(in, "/workspace/registered-fixture")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(packed)
	if err != nil {
		t.Fatal(err)
	}
	var projection stagedMessageCompactInput
	if err := json.Unmarshal(raw, &projection); err != nil {
		t.Fatal(err)
	}
	if projection.DraftContext.InventoryComplete || len(projection.DraftContext.Files) == 0 {
		t.Fatalf("large deep input dropped all concrete evidence when inventory exceeded the prompt bound: complete=%v patches=%d", projection.DraftContext.InventoryComplete, len(projection.DraftContext.Files))
	}
	limitations := strings.Join(projection.DraftContext.Limitations, " ")
	if !strings.Contains(limitations, "still write the best supported suggestion") {
		t.Fatalf("large deep input still treats the evidence CLI as a drafting prerequisite: %s", limitations)
	}
}

func TestDeepContinuationKeepsUncoveredCapturedPatchesWhenEvidenceCLIIsUnavailable(t *testing.T) {
	in := stagedmessages.DraftInput{
		FormatVersion: 4, Mode: v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP,
		JobID: "continued-deep-job", ContinuationOfJobID: "prior-quick-job",
		Snapshot: &v1.StagedMessageSnapshot{RepositoryId: "repo", Digest: "continued-subject"},
		PriorResult: &v1.StagedMessageSuggestion{
			Title: "Update staged behavior", Body: "Preserve this earlier useful draft.",
			Coverage: &v1.StagedMessageCoverage{Partial: true},
		},
	}
	priorCovered := map[string]bool{}
	for index := 0; index < 609; index++ {
		path := fmt.Sprintf("scenarios/scope-%02d/file-%04d.go", index%12, index)
		file := &v1.StagedMessageFile{Path: path, EditCount: 1, OmissionReason: "patch not captured"}
		if index < 45 {
			file.Patch = fmt.Sprintf("@@ -1 +1 @@\n-old %d\n+new behavior %d\n", index, index)
			file.OmissionReason = ""
		}
		if index < 5 {
			priorCovered[path] = true
			in.PriorResult.Coverage.CoveredPaths = append(in.PriorResult.Coverage.CoveredPaths, path)
		}
		in.Snapshot.Files = append(in.Snapshot.Files, file)
	}

	packed, err := packageStagedMessageInput(in, "/workspace/registered-fixture")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(packed)
	if err != nil {
		t.Fatal(err)
	}
	var projection stagedMessageCompactInput
	if err := json.Unmarshal(raw, &projection); err != nil {
		t.Fatal(err)
	}
	if projection.DraftContext.InvestigationMode != "continuation" || projection.DraftContext.PreviousBody != in.PriorResult.Body || len(projection.DraftContext.PreviouslyCoveredIDs) != len(priorCovered) {
		t.Fatalf("continuation lost its parent intent or verified coverage: %+v", projection.DraftContext)
	}
	if len(projection.DraftContext.Files) == 0 {
		t.Fatal("continuation dropped every captured immutable patch and still depended on the evidence CLI")
	}
	for _, file := range projection.DraftContext.Files {
		if priorCovered[file.Path] || !file.CompletePatch || file.Patch == "" {
			t.Fatalf("continuation repeated covered evidence or supplied an incomplete patch: %+v", file)
		}
	}
	limitations := strings.Join(projection.DraftContext.Limitations, " ")
	if !strings.Contains(limitations, "still write the best supported message") {
		t.Fatalf("continuation still treats CLI access as a drafting prerequisite: %s", limitations)
	}
}

func TestDeepContinuationAcceptsExactlySuppliedCapturedPatchAsEvidence(t *testing.T) {
	in := stagedmessages.DraftInput{
		FormatVersion: 4, Mode: v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP,
		JobID: "continued-captured-job", ContinuationOfJobID: "prior-quick-job",
		Snapshot: &v1.StagedMessageSnapshot{RepositoryId: "repo", Digest: "continued-captured-subject", Files: []*v1.StagedMessageFile{
			{Path: "src/new.go", Patch: "@@ -1 +1 @@\\n-old behavior\\n+new behavior\\n"},
		}},
		PriorResult: &v1.StagedMessageSuggestion{Title: "Previous draft", Body: "Preserve the earlier behavior summary.", Coverage: &v1.StagedMessageCoverage{Partial: true}},
	}
	execution := deepExecutionFixture(t, in)
	setCompactOutput(t, execution, stagedMessageCompactResult{
		Title: "Update staged behavior", Body: "Change the behavior implemented by the staged file.",
		Trailers: []any{}, CoveredFileIDs: []int{1}, SourceIDs: []string{}, Unknowns: []string{},
		MessageScope: "limited", MessageScopeExplanation: "The remaining staged selection was not inspected.",
	})
	got, err := decodeStagedMessageSynthesisResult(execution, in, nil, nil)
	if err != nil {
		t.Fatalf("continuation with a verified captured patch was rejected: %v", err)
	}
	if len(got.Coverage.CoveredPaths) != 1 || got.Coverage.CoveredPaths[0] != "src/new.go" {
		t.Fatalf("captured continuation patch was not counted as detailed evidence: %+v", got.Coverage)
	}
}

func TestEmptyDeepContinuationPreservesThePreviousMessage(t *testing.T) {
	in := stagedmessages.DraftInput{
		FormatVersion: 4, Mode: v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP,
		JobID: "empty-limited-job", ContinuationOfJobID: "prior-job",
		Snapshot:    &v1.StagedMessageSnapshot{RepositoryId: "repo", Digest: "empty-limited-subject", Files: []*v1.StagedMessageFile{{Path: "src/change.go", EditCount: 1, Patch: "@@ -1 +1 @@\n-old\n+new\n"}}},
		PriorResult: &v1.StagedMessageSuggestion{Title: "Previous draft", Body: "Useful earlier message.", Coverage: &v1.StagedMessageCoverage{Partial: true}},
	}
	execution := deepExecutionFixture(t, in)
	setCompactOutput(t, execution, stagedMessageCompactResult{
		Title: "Update Go packages", Body: "  ", Trailers: []any{}, CoveredFileIDs: []int{},
		SourceIDs: []string{}, Unknowns: []string{"The scoped CLI could not start."},
		MessageScope: "limited", MessageScopeExplanation: "The new investigation made no progress.",
	})
	got, err := decodeStagedMessageSynthesisResult(execution, in, nil, nil)
	if err != nil {
		t.Fatalf("empty continuation did not preserve its previous draft: %v", err)
	}
	if got.Title != in.PriorResult.Title || got.Body != in.PriorResult.Body || got.MessageScope != v1.StagedMessageScope_STAGED_MESSAGE_SCOPE_LIMITED || len(got.Unknowns) == 0 || got.Unknowns[0] == "" {
		t.Fatalf("empty continuation replaced the useful parent draft: %+v", got)
	}
}

func TestDirectDeepResultDecodesFromJobBoundEvidence(t *testing.T) {
	in := stagedmessages.DraftInput{FormatVersion: 4, Mode: v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP, JobID: "initial-deep-job", Snapshot: &v1.StagedMessageSnapshot{RepositoryId: "repo", Digest: "initial-subject"}}
	in.Snapshot.Files = []*v1.StagedMessageFile{{Path: "src/one.go", EditCount: 1, Patch: "@@ -1 +1 @@\n-old\n+new\n"}}
	execution := deepExecutionFixture(t, in)
	setCompactOutput(t, execution, stagedMessageCompactResult{
		Title: "Update the staged behavior", Body: "Describe the inspected change.",
		Trailers: []any{}, CoveredFileIDs: []int{1}, Unknowns: []string{},
		MessageScope: "whole_selection", MessageScopeExplanation: "The complete inventory and inspected patch support this summary.",
	})
	got, err := decodeStagedMessageSynthesisResult(execution, in, nil, map[int]bool{1: true})
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Update the staged behavior" || got.Coverage.Partial || len(got.Coverage.CoveredPaths) != 1 {
		t.Fatalf("direct deep result did not retain job-bound evidence: %+v", got)
	}
	unpatched := in
	unpatchedFile := *in.Snapshot.Files[0]
	unpatchedFile.Patch = ""
	unpatchedFile.OmissionReason = "patch not supplied"
	unpatched.Snapshot = &v1.StagedMessageSnapshot{RepositoryId: in.Snapshot.RepositoryId, Digest: in.Snapshot.Digest, Files: []*v1.StagedMessageFile{&unpatchedFile}}
	unpatchedExecution := deepExecutionFixture(t, unpatched)
	setCompactOutput(t, unpatchedExecution, stagedMessageCompactResult{
		Title: "Update the staged behavior", Body: "Describe the inspected change.", Trailers: []any{},
		CoveredFileIDs: []int{1}, Unknowns: []string{}, MessageScope: "whole_selection",
		MessageScopeExplanation: "The complete inventory and inspected patch support this summary.",
	})
	if _, err := decodeStagedMessageSynthesisResult(unpatchedExecution, unpatched, nil, map[int]bool{1: true}); err == nil {
		t.Fatal("direct deep result accepted claimed coverage without a supplied or job-bound patch")
	}
	setCompactOutput(t, execution, stagedMessageCompactResult{
		Title: "Update the staged behavior", Body: "The complete inventory supports this summary.",
		Trailers: []any{}, CoveredFileIDs: []int{}, Unknowns: []string{},
		MessageScope: "whole_selection", MessageScopeExplanation: "The supplied complete inventory and bounded selection evidence support this summary.",
	})
	got, err = decodeStagedMessageSynthesisResult(execution, in, nil, nil)
	if err != nil || got.MessageScope != v1.StagedMessageScope_STAGED_MESSAGE_SCOPE_WHOLE_SELECTION || !got.Coverage.Partial {
		t.Fatalf("exact prompt inventory did not support scope while keeping patch coverage separate: result=%+v err=%v", got, err)
	}
	withoutPromptInventory(t, execution)
	got, err = decodeStagedMessageSynthesisResult(execution, in, nil, nil)
	if err != nil || got.MessageScope != v1.StagedMessageScope_STAGED_MESSAGE_SCOPE_LIMITED {
		t.Fatalf("missing prompt inventory did not constrain synthesis scope: result=%+v err=%v", got, err)
	}
}

func withoutPromptInventory(t *testing.T, execution *ampb.WorkflowExecution) {
	t.Helper()
	raw, err := json.Marshal(execution.GetInput().AsInterface())
	if err != nil {
		t.Fatal(err)
	}
	var input stagedMessageCompactInput
	if err := json.Unmarshal(raw, &input); err != nil {
		t.Fatal(err)
	}
	input.DraftContext.InventoryComplete = false
	input.DraftContext.Inventory = nil
	raw, err = json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	execution.Input, err = structpb.NewValue(value)
	if err != nil {
		t.Fatal(err)
	}
}

func deepExecutionFixture(t *testing.T, in stagedmessages.DraftInput) *ampb.WorkflowExecution {
	t.Helper()
	packed, err := packageStagedMessageInput(in, "/workspace/registered-fixture")
	if err != nil {
		t.Fatal(err)
	}
	input, err := structpb.NewValue(packed)
	if err != nil {
		t.Fatal(err)
	}
	return &ampb.WorkflowExecution{Id: "deep-execution", Owner: "git-control-tower", WorkflowKey: stagedMessageDeepWorkflowKey, IdempotencyKey: "original-key", Input: input, Status: ampb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_RUNNING}
}

func TestDeepResultCanCover4096OnlyWithActualExecutionEvidence(t *testing.T) {
	in := stagedDeepInput(4096)
	execution := deepExecutionFixture(t, in)
	ids := []any{}
	eligible := map[int]bool{}
	for i := 1; i <= 4096; i++ {
		ids = append(ids, i)
		eligible[i] = true
	}
	result := map[string]any{"title": "Update behavior across the staged selection", "body": "Describe all examined behavior groups.", "trailers": []any{}, "covered_file_ids": ids, "source_ids": []any{}, "unknowns": []any{}}
	execution.Output, _ = structpb.NewValue(map[string]any{"result": result})
	got, err := decodeStagedMessageResultWithEvidence(execution, in, eligible)
	if err != nil || got.Coverage.Partial || len(got.Coverage.CoveredPaths) != 4096 {
		t.Fatalf("full evidence still capped at quick sample: %v %v", got, err)
	}
	delete(eligible, 4096)
	if _, err := decodeStagedMessageResultWithEvidence(execution, in, eligible); err == nil {
		t.Fatal("never-supplied tail file accepted as covered")
	}
	raw, _ := json.Marshal(execution.Input.AsInterface())
	output, _ := json.Marshal(execution.Output.AsInterface())
	if len(raw) > stagedMessageMaxWorkflowInputBytes || len(output) > 60<<10 {
		t.Fatalf("deep owner bounds exceeded: input=%d output=%d", len(raw), len(output))
	}
	t.Logf("complete files=4096; AM input=%d; model result=%d", len(raw), len(output))
}

func TestEvidenceAuthorizationBindsOwnerBeforeHandleIsPersisted(t *testing.T) {
	in := stagedDeepInput(285)
	for _, name := range []string{"valid", "nil execution", "wrong execution", "wrong key", "wrong subject"} {
		t.Run(name, func(t *testing.T) {
			execution := deepExecutionFixture(t, in)
			switch name {
			case "nil execution":
				execution = nil
			case "wrong execution":
				execution.Id = "foreign"
			case "wrong key":
				execution.IdempotencyKey = "foreign-key"
			case "wrong subject":
				execution.Input, _ = structpb.NewValue(map[string]any{})
			}
			owner := &stagedWorkflowFake{execution: execution}
			p := stagedAgentFixture(owner, nil)
			err := p.AuthorizeEvidence(stagedAgentOwnerContext(), in, "original-key", "deep-execution")
			if (name == "valid") != (err == nil) {
				t.Fatalf("authorization result: %v", err)
			}
			if name != "valid" && connect.CodeOf(err) != connect.CodePermissionDenied {
				t.Fatalf("wrong binding not denied: %v", err)
			}
		})
	}
}

func TestLifecycleAdapterRejectsForeignSiblingHandle(t *testing.T) {
	for _, action := range []string{"get", "wait", "cancel"} {
		t.Run(action, func(t *testing.T) {
			owner := &stagedWorkflowFake{execution: stagedAgentExecution(ampb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_RUNNING)}
			owner.execution.Id = "foreign-sibling"
			p := stagedAgentFixture(owner, nil)
			var err error
			switch action {
			case "get":
				_, err = p.Get(context.Background(), "original", stagedmessages.DraftInput{})
			case "wait":
				_, err = p.Wait(context.Background(), "original", stagedmessages.DraftInput{}, time.Second)
			case "cancel":
				_, err = p.Cancel(context.Background(), "original", stagedmessages.DraftInput{})
			}
			if err == nil || owner.cancels != 0 {
				t.Fatalf("foreign sibling accepted or cancelled: %v", err)
			}
		})
	}
}

func TestSynthesisResultSeparatesWholeMessageFromSelectiveInspection(t *testing.T) {
	for _, count := range []int{285, 4096} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			in := stagedDeepInput(count)
			in.FormatVersion = 4
			execution := deepExecutionFixture(t, in)
			if count <= 285 && !mustDeepInventoryComplete(t, execution) {
				t.Fatal("bounded full inventory was omitted despite fitting in the workflow context")
			}
			if count > 285 && mustDeepInventoryComplete(t, execution) {
				t.Fatal("oversized inventory was marked complete in a bounded workflow context")
			}
			inventory := map[int]bool{}
			for i := 1; i <= count; i++ {
				inventory[i] = true
			}
			evidence := map[int]bool{1: true, count: true}
			result := map[string]any{"title": "Summarize the full selection across affected themes", "body": "Use important details without claiming every patch was read.", "trailers": []any{}, "covered_file_ids": []any{1, count}, "source_ids": []any{}, "unknowns": []any{}, "message_scope": "whole_selection", "message_scope_explanation": "The full immutable inventory identifies all scope groups; two important patches support the summary."}
			execution.Output, _ = structpb.NewValue(map[string]any{"result": result})
			got, err := decodeStagedMessageSynthesisResult(execution, in, evidence, inventory)
			if err != nil {
				t.Fatal(err)
			}
			if got.MessageScope != v1.StagedMessageScope_STAGED_MESSAGE_SCOPE_WHOLE_SELECTION || !got.Coverage.Partial || len(got.Coverage.CoveredPaths) != 2 || len(got.Unknowns) != 0 {
				t.Fatalf("message scope inflated inspection: %v", got.Coverage)
			}
			withoutPromptInventory(t, execution)
			delete(inventory, count)
			limited, err := decodeStagedMessageSynthesisResult(execution, in, evidence, inventory)
			if err != nil || limited.MessageScope != v1.StagedMessageScope_STAGED_MESSAGE_SCOPE_LIMITED || !strings.Contains(limited.MessageScopeExplanation, "complete immutable inventory") {
				t.Fatalf("unverifiable whole-selection claim was not safely constrained: result=%v err=%v", limited, err)
			}
			result["message_scope"] = "limited"
			result["message_scope_explanation"] = "The final scope group was not available; its intent remains unknown."
			execution.Output, _ = structpb.NewValue(map[string]any{"result": result})
			if _, err := decodeStagedMessageSynthesisResult(execution, in, evidence, inventory); err != nil {
				t.Fatalf("truthful limited synthesis rejected: %v", err)
			}
			result["covered_file_ids"] = []any{1, 2, count}
			execution.Output, _ = structpb.NewValue(map[string]any{"result": result})
			if _, err := decodeStagedMessageSynthesisResult(execution, in, evidence, inventory); err == nil {
				t.Fatal("inventory substituted for inspected patch")
			}
		})
	}
}

func mustDeepInventoryComplete(t *testing.T, execution *ampb.WorkflowExecution) bool {
	t.Helper()
	raw, err := json.Marshal(execution.GetInput().AsInterface())
	if err != nil {
		t.Fatal(err)
	}
	var input stagedMessageCompactInput
	if err := json.Unmarshal(raw, &input); err != nil {
		t.Fatal(err)
	}
	return input.DraftContext.InventoryComplete
}

func TestCompletePromptInventoryMustMatchCanonicalSnapshot(t *testing.T) {
	in := stagedmessages.DraftInput{FormatVersion: 4, Mode: v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP, JobID: "inventory-job", Snapshot: &v1.StagedMessageSnapshot{RepositoryId: "repo", Digest: "inventory-subject", Files: []*v1.StagedMessageFile{{Path: "src/one.go", Status: "modified", EditCount: 2, Patch: "@@ diff @@\n+one"}, {Path: "src/two.go", Status: "added", EditCount: 1, Patch: "@@ diff @@\n+two"}}}}
	execution := deepExecutionFixture(t, in)
	setCompactOutput(t, execution, stagedMessageCompactResult{
		Title: "Update both staged behaviors", Trailers: []any{}, CoveredFileIDs: []int{}, SourceIDs: []string{}, Unknowns: []string{},
		MessageScope: "whole_selection", MessageScopeExplanation: "The complete immutable inventory and selected evidence support both changes.",
	})
	if _, err := decodeStagedMessageSynthesisResult(execution, in, nil, nil); err != nil {
		t.Fatalf("exact prompt inventory rejected: %v", err)
	}
	raw, _ := json.Marshal(execution.GetInput().AsInterface())
	var projection stagedMessageCompactInput
	if err := json.Unmarshal(raw, &projection); err != nil {
		t.Fatal(err)
	}
	projection.DraftContext.Inventory[0].Path = "invented/path.go"
	raw, _ = json.Marshal(projection)
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	execution.Input, _ = structpb.NewValue(value)
	if _, err := decodeStagedMessageSynthesisResult(execution, in, nil, nil); err == nil {
		t.Fatal("tampered prompt inventory gained whole-selection authority")
	}
}

func TestEvidenceAuthorizationExplicitlyReadsRetainedInputBeforeHandle(t *testing.T) {
	in := stagedDeepInput(285)
	in.FormatVersion = 4
	execution := deepExecutionFixture(t, in)
	owner := &stagedWorkflowFake{execution: execution}
	p := stagedAgentFixture(owner, nil)
	if err := p.AuthorizeEvidence(stagedAgentOwnerContext(), in, "original-key", execution.Id); err != nil {
		t.Fatal(err)
	}
	if owner.results != 1 || owner.gets != 0 {
		t.Fatalf("evidence binding used metadata instead of explicit payload read: metadata=%d payload=%d", owner.gets, owner.results)
	}
}

// [REQ:GCT-OT-P1-002] Retained execution 03731f67-87aa-4f77-be8d-c0b06011dce6
// delivered all 285 inventory entries and ten new patches, then returned file
// IDs as context references despite having no selected context. Preserve its
// prior/read/claimed ID sets with sanitized paths and message text.
func TestSynthesisKeepsFileInspectionSeparateFromEmptyContextSources(t *testing.T) {
	in := stagedDeepInput(285)
	in.FormatVersion = 4
	priorIDs := []int{1, 20, 39, 64, 71, 90, 115, 128, 153, 160, 185, 204, 223, 255, 263, 265, 266, 268, 274, 277, 278, 279, 281, 282, 283, 284}
	readIDs := []int{45, 51, 109, 141, 170, 191, 207, 261, 273, 275}
	claimedIDs := []int{1, 20, 39, 45, 51, 64, 71, 90, 115, 128, 153, 160, 185, 204, 223, 255, 263, 265, 266, 268, 273, 274, 277, 278, 279, 281, 282, 283, 284}
	prior, evidence, inventory := map[int]bool{}, map[int]bool{}, map[int]bool{}
	for _, id := range priorIDs {
		prior[id] = true
	}
	for _, id := range readIDs {
		evidence[id] = true
	}
	in.PriorResult.Coverage.CoveredPaths = nil
	in.PriorResult.Coverage.UncoveredPaths = nil
	for i, file := range in.Snapshot.Files {
		scope := "agent-manager"
		if i >= 262 {
			scope = "ai-gateway"
		}
		file.Path = fmt.Sprintf("scenarios/%s/api/file-%03d.go", scope, i+1)
		inventory[i+1] = true
		if prior[i+1] {
			in.PriorResult.Coverage.CoveredPaths = append(in.PriorResult.Coverage.CoveredPaths, file.Path)
		} else {
			in.PriorResult.Coverage.UncoveredPaths = append(in.PriorResult.Coverage.UncoveredPaths, file.Path)
		}
	}
	execution := deepExecutionFixture(t, in)
	result := stagedMessageCompactResult{
		Title:    "Improve agent execution and inference behavior",
		Body:     "Coordinate lifecycle, conversation, supervision and inference changes across the staged selection.",
		Trailers: []any{}, Unknowns: []string{}, CoveredFileIDs: claimedIDs,
		SourceIDs:               []string{"45", "51", "109", "170", "191", "273", "275"},
		MessageScope:            "whole_selection",
		MessageScopeExplanation: "The complete inventory and selected important patches support a summary of both affected behavior groups.",
	}
	decode := func() (*v1.StagedMessageSuggestion, error) {
		setCompactOutput(t, execution, result)
		return decodeStagedMessageSynthesisResult(execution, in, evidence, inventory)
	}
	if _, err := decode(); err == nil {
		t.Fatal("file IDs became source references despite empty selected context")
	}
	// Correct only the source namespace; retain the entire actual inspection set.
	result.SourceIDs = []string{}
	got, err := decode()
	if err != nil || got.MessageScope != v1.StagedMessageScope_STAGED_MESSAGE_SCOPE_WHOLE_SELECTION || len(got.Coverage.CoveredPaths) != 29 || len(got.Coverage.UncoveredPaths) != 256 || len(got.SourceIds) != 0 {
		t.Fatalf("whole-selection synthesis lost supported sparse inspection: result=%v err=%v", got, err)
	}
	withoutPromptInventory(t, execution)
	delete(inventory, 285)
	limited, err := decode()
	if err != nil || limited.MessageScope != v1.StagedMessageScope_STAGED_MESSAGE_SCOPE_LIMITED || !strings.Contains(limited.MessageScopeExplanation, "complete immutable inventory") {
		t.Fatalf("unverifiable whole-selection claim was not safely constrained: result=%v err=%v", limited, err)
	}
	inventory[285] = true
	result.CoveredFileIDs = append(append([]int{}, claimedIDs...), 285)
	if _, err := decode(); err == nil {
		t.Fatal("inventory-only file became inspected without a prior or whole-patch receipt")
	}
}
