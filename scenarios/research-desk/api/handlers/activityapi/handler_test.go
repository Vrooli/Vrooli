package activityapi

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/schedule"

	"research-desk/internal/childresult"
	"research-desk/internal/home"
	"research-desk/internal/skillscripts"
	"research-desk/internal/testutil"
	"research-desk/internal/writer"

	apiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	activityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/research-desk/v1/activity"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/research-desk/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Over the testutil archive of real research-home excerpts: local-models is a real prepared
// packet with a LEDGER.md.

const commission = "local-models-w1-20261111"

func newHandler(t *testing.T) (*handler, string, *schedule.Fake) {
	t.Helper()
	h := testutil.NewHome(t)
	research := h.Research
	clock := schedule.NewFake(time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC))
	reader := home.NewReader(home.Config{ResearchDir: research, CodexDir: h.Codex}, home.Deps{Clock: clock, Procs: home.FixedProcs{}})
	w := writer.New(research, h.State, testutil.EntryChars)
	t.Cleanup(func() { w.Close() })
	return NewHandler(Deps{Reader: reader, Looks: w, EntryChars: testutil.EntryChars, Logger: log.New(io.Discard, "", 0)}), research, clock
}

// [REQ:RD-P0-013]
func TestChangesSinceTheRecordedLook(t *testing.T) {
	h, research, clock := newHandler(t)
	ctx := context.Background()
	req := &activityv1.GetChangesRequest{Subject: activityv1.ChangeSubject_CHANGE_SUBJECT_COMMISSION, Id: commission}
	first, err := h.GetChanges(ctx, connect.NewRequest(req))
	if err != nil || !first.Msg.Since.AsTime().Equal(clock.Now().Add(-24*time.Hour)) || first.Msg.BaselineKind != activityv1.Baseline_BASELINE_LAST_DAY || !strings.HasPrefix(first.Msg.Baseline, "no look recorded; the last 24 hours") {
		t.Fatalf("with no look recorded the changes are the last 24 hours' and say so: %+v %v", first, err)
	}
	// The look OperatorService.MarkSeen records.
	snap, err := h.deps.Reader.Snapshot(ctx, home.Options{MissionCheck: true})
	if err != nil {
		t.Fatal(err)
	}
	look, err := snap.Look(home.LookCommission, commission)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.deps.Looks.(*writer.Writer).WriteState(home.LookName(home.LookCommission, commission), look); err != nil {
		t.Fatal(err)
	}

	ledger := filepath.Join(research, "cohorts", commission, home.LedgerFile)
	f, err := os.OpenFile(ledger, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("\nUnit 5: nothing new.\n")
	f.Close()
	future := time.Now().Add(time.Hour)
	os.Chtimes(ledger, future, future)
	clock.Advance(time.Hour)

	second, err := h.GetChanges(ctx, connect.NewRequest(&activityv1.GetChangesRequest{Subject: req.Subject, Id: commission}))
	if err != nil {
		t.Fatal(err)
	}
	if second.Msg.Since == nil || len(second.Msg.Ledger) != 1 || second.Msg.Ledger[0].Text != "\nUnit 5: nothing new.\n" || !strings.HasPrefix(second.Msg.Baseline, "the look recorded at") {
		t.Fatalf("changes since the recorded look: %+v", second.Msg)
	}

	// --since compares with a time instead.
	since := &activityv1.GetChangesRequest{Subject: req.Subject, Id: commission, Since: timestamppb.New(time.Now().Add(30 * time.Minute))}
	third, err := h.GetChanges(ctx, connect.NewRequest(since))
	if err != nil || len(third.Msg.Files) != 1 || third.Msg.Files[0].Path != ledger || len(third.Msg.Ledger) != 0 || !third.Msg.Since.AsTime().Equal(since.Since.AsTime()) {
		t.Fatalf("changes since a time: %+v %v", third, err)
	}

	if _, err := h.GetChanges(ctx, connect.NewRequest(&activityv1.GetChangesRequest{Subject: activityv1.ChangeSubject_CHANGE_SUBJECT_TOPIC, Id: "nope"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("an unknown topic is not found: %v", err)
	}
}

func TestCommissionShowsSteeringAndEntries(t *testing.T) {
	h, research, _ := newHandler(t)
	h.deps.ManagedReview = func(_ context.Context, c *home.Commission, now time.Time) []string {
		if c.ID != commission || now.IsZero() {
			t.Fatal("review missing selected commission or snapshot time")
		}
		return []string{"test gate needs review"}
	}
	op := "# Operator — x\n\n### 2026-11-12T10:14:03Z · direction · via hand\nModels first.\n### stray\n"
	if err := os.WriteFile(filepath.Join(research, "cohorts", commission, home.OperatorFile), []byte(op), 0o644); err != nil {
		t.Fatal(err)
	}
	resp, err := h.GetCommission(context.Background(), connect.NewRequest(&activityv1.GetCommissionRequest{Id: commission}))
	if err != nil {
		t.Fatal(err)
	}
	m := resp.Msg
	if !slices.Contains(m.Commission.Flags, "test gate needs review") {
		t.Fatal(m.Commission.Flags)
	}
	if m.GetRetainedSupervisionReview() != nil {
		t.Errorf("a prepared commission has no live supervision projection: %v", m.GetRetainedSupervisionReview())
	}
	if m.Steering.Value || !m.Steering.Evidence.Known {
		t.Errorf("the real local-models charter has no Steering sentence, and that is known from the charter: %+v", m.Steering)
	}
	if len(m.OperatorEntries) != 1 || m.OperatorEntries[0].Via != "hand" || len(m.OperatorUnparsedHeadings) != 1 || m.OperatorUnparsedHeadings[0].Line == 0 || m.OperatorUnparsedHeadings[0].Text == "" {
		t.Errorf("entries written by hand are read, and a heading that is not one is reported with its line: %+v unparsed=%+v", m.OperatorEntries, m.OperatorUnparsedHeadings)
	}
	if max, _ := testutil.EntryChars(); max == 0 || m.EntryCharsMax != int32(max) {
		t.Errorf("the entry limit comes from limits.json: %d, want %d", m.EntryCharsMax, max)
	}
}

type snapshotFunc func(context.Context, home.Options) (*home.Snapshot, error)

func (fn snapshotFunc) Snapshot(ctx context.Context, opts home.Options) (*home.Snapshot, error) {
	return fn(ctx, opts)
}

func TestCommissionProjectsRetainedSupervisionReview(t *testing.T) {
	at := time.Date(2026, 12, 7, 9, 10, 11, 123000000, time.FixedZone("EST", -5*60*60))
	const ledger = "/research/cohorts/commission/supervision.jsonl"
	for _, tc := range []struct {
		name   string
		review *home.RetainedSupervisionReview
	}{
		{"pending", &home.RetainedSupervisionReview{
			Deadline: home.Time{Value: at, Evidence: home.From(ledger, at.Add(-time.Minute))},
			Subjects: []string{"owner-a", "owner-b"},
		}},
		{"none pending", &home.RetainedSupervisionReview{
			Deadline: home.Time{Evidence: home.From(ledger, at)},
		}},
		{"unknown", &home.RetainedSupervisionReview{
			Deadline: home.Time{Evidence: home.Evidence{Source: ledger, Reason: "malformed ledger"}},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := NewHandler(Deps{Reader: snapshotFunc(func(_ context.Context, opts home.Options) (*home.Snapshot, error) {
				if !opts.SupervisionReview || opts.SupervisionCommission != commission {
					t.Fatalf("review read must target exactly %q: %+v", commission, opts)
				}
				return &home.Snapshot{Commissions: []*home.Commission{{
					ID: commission, State: home.StateLive, RetainedSupervisionReview: tc.review,
				}}}, nil
			})})
			resp, err := h.GetCommission(context.Background(), connect.NewRequest(&activityv1.GetCommissionRequest{Id: commission}))
			if err != nil {
				t.Fatal(err)
			}
			got := resp.Msg.GetRetainedSupervisionReview()
			deadline := got.GetDeadline()
			evidence, want := deadline.GetEvidence(), tc.review.Deadline
			if got == nil || evidence == nil || evidence.GetKnown() != want.Known || evidence.GetSource() != ledger ||
				evidence.GetReason() != want.Reason || strings.Join(got.GetSubjects(), ",") != strings.Join(tc.review.Subjects, ",") {
				t.Fatalf("retained review = %v, want %+v", got, tc.review)
			}
			if ts := deadline.GetValue(); want.Value.IsZero() && ts != nil ||
				!want.Value.IsZero() && (ts == nil || ts.AsTime() != want.Value.UTC()) {
				t.Fatalf("deadline timestamp = %v, want %v", ts, want.Value)
			}
		})
	}
}

type runTreeReaderStub struct {
	managedTree *apiv1.RunTree
	effortTree  *apiv1.RunTree
	effortTrees map[string]*apiv1.RunTree
	native      *apiv1.GetRunTreeByWebConsoleThreadResponse
	err         error
	managedID   string
	effortID    string
	effortIDs   []string
	effortFrom  time.Time
	effortTo    time.Time
	sessionID   string
	threadID    string
}

type runResultReaderStub struct {
	run   *domainv1.Run
	err   error
	id    string
	calls int
}

func (s *runResultReaderStub) GetRun(_ context.Context, id string) (*domainv1.Run, error) {
	s.calls++
	s.id = id
	return s.run, s.err
}

func (s *runTreeReaderStub) GetRunTree(_ context.Context, id string) (*apiv1.RunTree, error) {
	s.managedID = id
	return s.managedTree, s.err
}

func (s *runTreeReaderStub) GetRunTreeEffortWindow(_ context.Context, id string, from, to time.Time) (*apiv1.RunTree, error) {
	s.effortID, s.effortFrom, s.effortTo = id, from, to
	s.effortIDs = append(s.effortIDs, id)
	if tree := s.effortTrees[id]; tree != nil {
		return tree, s.err
	}
	return s.effortTree, s.err
}

func (s *runTreeReaderStub) GetRunTreeByWebConsoleThread(_ context.Context, sessionID, threadID string) (*apiv1.GetRunTreeByWebConsoleThreadResponse, error) {
	s.sessionID, s.threadID = sessionID, threadID
	return s.native, s.err
}

func TestCommissionSupervisionHierarchyReadsActorHomesOnlyAfterCompleteExactTree(t *testing.T) {
	rootID := "d47163a3-1ba3-5e7b-96dd-e6f8fc450b3f"
	childID := "789f4a02-8838-4c09-a6cb-6c67b65208fd"
	parent := rootID
	for _, truncated := range []bool{false, true} {
		t.Run(map[bool]string{false: "complete", true: "truncated"}[truncated], func(t *testing.T) {
			reader := &runTreeReaderStub{managedTree: &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: rootID, Children: []*apiv1.RunTreeNode{{RunId: childID, ParentRunId: &parent}}}, Truncated: truncated}}
			var readActors []string
			h := NewHandler(Deps{
				Reader: snapshotFunc(func(context.Context, home.Options) (*home.Snapshot, error) {
					return &home.Snapshot{Now: time.Now(), Commissions: []*home.Commission{{ID: commission, Launch: &home.LaunchRecord{CommissionID: commission, ManagedRunID: rootID}}}}, nil
				}),
				RunTrees: reader,
				ListSupervisionEpisodeIDs: func(_ context.Context, gotCommission, actorID string) ([]string, error) {
					if reader.managedID != rootID || gotCommission != commission {
						t.Fatalf("actor home read before exact complete root tree: root=%q commission=%q", reader.managedID, gotCommission)
					}
					readActors = append(readActors, actorID)
					return nil, nil
				},
				ReadSupervisionEpisode: func(context.Context, string, string, string) (skillscripts.SupervisionEpisode, error) {
					return skillscripts.SupervisionEpisode{}, nil
				},
			})
			got, err := h.GetCommissionSupervisionHierarchy(context.Background(), connect.NewRequest(&activityv1.GetCommissionSupervisionHierarchyRequest{Id: commission}))
			if err != nil || got.Msg.GetRootRunId() != rootID || got.Msg.GetTree() == nil {
				t.Fatalf("hierarchy response=%+v err=%v", got, err)
			}
			if truncated {
				if len(readActors) != 0 || len(got.Msg.GetActors()) != 0 || got.Msg.GetReason() != "commission_tree_truncated_actor_lineage_unverified" {
					t.Fatalf("truncated tree must not open actor homes: reads=%v response=%+v", readActors, got.Msg)
				}
				return
			}
			if len(readActors) != 2 || readActors[0] != rootID || readActors[1] != childID || len(got.Msg.GetActors()) != 2 || got.Msg.GetActors()[1].GetParentRunId() != rootID {
				t.Fatalf("complete tree actor join = reads %v, response %+v", readActors, got.Msg)
			}
		})
	}
}

func TestCommissionSupervisionHierarchyDoesNotReadDuplicateActorIDs(t *testing.T) {
	rootID := "d47163a3-1ba3-5e7b-96dd-e6f8fc450b3f"
	childID := "789f4a02-8838-4c09-a6cb-6c67b65208fd"
	parent := rootID
	reader := &runTreeReaderStub{managedTree: &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: rootID, Children: []*apiv1.RunTreeNode{
		{RunId: childID, ParentRunId: &parent}, {RunId: childID, ParentRunId: &parent},
	}}, NodeCount: 3}}
	var reads []string
	h := NewHandler(Deps{
		Reader: snapshotFunc(func(context.Context, home.Options) (*home.Snapshot, error) {
			return &home.Snapshot{Commissions: []*home.Commission{{ID: commission, Launch: &home.LaunchRecord{CommissionID: commission, ManagedRunID: rootID}}}}, nil
		}),
		RunTrees: reader,
		ListSupervisionEpisodeIDs: func(_ context.Context, _, actorID string) ([]string, error) {
			reads = append(reads, actorID)
			return nil, nil
		},
		ReadSupervisionEpisode: func(context.Context, string, string, string) (skillscripts.SupervisionEpisode, error) {
			return skillscripts.SupervisionEpisode{}, nil
		},
	})
	got, err := h.GetCommissionSupervisionHierarchy(context.Background(), connect.NewRequest(&activityv1.GetCommissionSupervisionHierarchyRequest{Id: commission}))
	if err != nil || len(reads) != 1 || reads[0] != rootID || len(got.Msg.GetActors()) != 3 {
		t.Fatalf("duplicate actor join = reads %v response=%+v err=%v", reads, got, err)
	}
	for _, actor := range got.Msg.GetActors()[1:] {
		if actor.GetActorHomeReadState() != "unknown" || actor.GetReason() != "actor_lineage_missing_or_ambiguous" {
			t.Fatalf("duplicate actor must stay explicit unknown: %+v", actor)
		}
	}
}

func TestCommissionRunTreeUsesOnlyRetainedExactBindings(t *testing.T) {
	readAt := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	rootID := "d47163a3-1ba3-5e7b-96dd-e6f8fc450b3f"
	tree := &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: rootID}, NodeCount: 1}
	reader := &runTreeReaderStub{managedTree: tree}
	h := NewHandler(Deps{Reader: snapshotFunc(func(context.Context, home.Options) (*home.Snapshot, error) {
		return &home.Snapshot{Now: readAt, Commissions: []*home.Commission{{ID: commission, Launch: &home.LaunchRecord{CommissionID: commission, ManagedRunID: rootID}}}}, nil
	}), RunTrees: reader})
	managed, err := h.GetCommissionRunTree(context.Background(), connect.NewRequest(&activityv1.GetCommissionRunTreeRequest{Id: commission}))
	if err != nil || managed.Msg.GetBindingState() != activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_EXACT_MANAGED_RUN || managed.Msg.GetRootRunId() != rootID || managed.Msg.GetTreeReadState() != activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_AVAILABLE || managed.Msg.GetTree().GetRoot().GetRunId() != rootID || !managed.Msg.GetObservedAt().AsTime().Equal(readAt) || reader.managedID != rootID {
		t.Fatalf("managed exact root projection = %+v, err=%v", managed, err)
	}
	reader.managedTree = &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: "different-root"}, NodeCount: 1}
	managed, err = h.GetCommissionRunTree(context.Background(), connect.NewRequest(&activityv1.GetCommissionRunTreeRequest{Id: commission}))
	if err != nil || managed.Msg.GetTreeReadState() != activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_UNAVAILABLE || managed.Msg.GetTree() != nil {
		t.Fatalf("managed root mismatch must stay unavailable: %+v, err=%v", managed, err)
	}

	reader = &runTreeReaderStub{native: &apiv1.GetRunTreeByWebConsoleThreadResponse{
		Resolution: apiv1.RunTreeResolution_RUN_TREE_RESOLUTION_EXACT, CandidateCount: 1, RootRunId: rootID, Tree: tree,
	}}
	h.deps.RunTrees = reader
	nativeHandler := NewHandler(Deps{Reader: snapshotFunc(func(context.Context, home.Options) (*home.Snapshot, error) {
		return &home.Snapshot{Now: readAt, Commissions: []*home.Commission{{ID: commission, Launch: &home.LaunchRecord{
			CommissionID: commission, WebConsoleSessionID: "web-session-exact", ThreadID: "runner-thread-exact",
		}}}}, nil
	}), RunTrees: reader})
	native, err := nativeHandler.GetCommissionRunTree(context.Background(), connect.NewRequest(&activityv1.GetCommissionRunTreeRequest{Id: commission}))
	if err != nil || native.Msg.GetBindingState() != activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_EXACT_SESSION_THREAD || native.Msg.GetRootRunId() != rootID || reader.sessionID != "web-session-exact" || reader.threadID != "runner-thread-exact" {
		t.Fatalf("native exact root projection = %+v, selector=(%q,%q), err=%v", native, reader.sessionID, reader.threadID, err)
	}
	reader.native = &apiv1.GetRunTreeByWebConsoleThreadResponse{
		Resolution: apiv1.RunTreeResolution_RUN_TREE_RESOLUTION_EXACT, CandidateCount: 1, RootRunId: rootID,
		Tree: &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: "different-root"}, NodeCount: 1},
	}
	native, err = nativeHandler.GetCommissionRunTree(context.Background(), connect.NewRequest(&activityv1.GetCommissionRunTreeRequest{Id: commission}))
	if err != nil || native.Msg.GetTreeReadState() != activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_UNAVAILABLE || native.Msg.GetTree() != nil {
		t.Fatalf("native root mismatch must stay unavailable: %+v, err=%v", native, err)
	}

	reader.native = &apiv1.GetRunTreeByWebConsoleThreadResponse{Resolution: apiv1.RunTreeResolution_RUN_TREE_RESOLUTION_AMBIGUOUS, CandidateCount: 2}
	native, err = nativeHandler.GetCommissionRunTree(context.Background(), connect.NewRequest(&activityv1.GetCommissionRunTreeRequest{Id: commission}))
	if err != nil || native.Msg.GetBindingState() != activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_AMBIGUOUS || native.Msg.GetCandidateCount() != 2 || native.Msg.GetRootRunId() != "" || native.Msg.GetTree() != nil {
		t.Fatalf("ambiguous native roots must not leak a selected tree: %+v, err=%v", native, err)
	}
}

func TestManagedChildResultRequiresExactCommissionRootBeforeReadingChildRun(t *testing.T) {
	rootID := "d47163a3-1ba3-5e7b-96dd-e6f8fc450b3f"
	childID := "789f4a02-8838-4c09-a6cb-6c67b65208fd"
	results := &runResultReaderStub{run: &domainv1.Run{Id: childID}}
	reader := &runTreeReaderStub{managedTree: &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: "ebd7a86a-36fa-4c79-a778-a3f82b35e49f"}, NodeCount: 1}}
	h := NewHandler(Deps{
		Reader: snapshotFunc(func(context.Context, home.Options) (*home.Snapshot, error) {
			return &home.Snapshot{Now: time.Now(), Commissions: []*home.Commission{{ID: commission, Launch: &home.LaunchRecord{CommissionID: commission, ManagedRunID: rootID}}}}, nil
		}),
		RunTrees: reader, RunResults: results,
	})
	got, err := h.GetManagedChildResult(context.Background(), connect.NewRequest(&activityv1.GetManagedChildResultRequest{
		CommissionId: commission, ChildRunId: childID, ContractId: "research:topic:stream",
	}))
	if err != nil || got.Msg.GetTreeReadState() != activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_UNAVAILABLE || results.calls != 0 {
		t.Fatalf("mismatched root must stop before exact child read: response=%+v reads=%d err=%v", got, results.calls, err)
	}
	reader.managedTree = &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: rootID}, NodeCount: 1, Truncated: true}
	got, err = h.GetManagedChildResult(context.Background(), connect.NewRequest(&activityv1.GetManagedChildResultRequest{
		CommissionId: commission, ChildRunId: childID, ContractId: "research:topic:stream",
	}))
	if err != nil || got.Msg.GetTreeReadState() != activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_AVAILABLE || got.Msg.GetLineageState() != activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_UNKNOWN || results.calls != 0 {
		t.Fatalf("truncated tree must keep lineage unknown and stop before run read: response=%+v reads=%d err=%v", got, results.calls, err)
	}
}

func TestManagedChildResultResponsePreservesPerReceiptStateWithoutConformance(t *testing.T) {
	value := 0
	ref := childresult.GateReceiptRef{CheckID: "gate-1", Target: "target-a", Ref: "/research/topics/topic/model/receipts/gate.json", SHA256: strings.Repeat("a", 64)}
	receipt := childresult.ApplyGateReceiptVerifications(childresult.Receipt{
		SubmittedPairs:        []childresult.GateTarget{{CheckID: ref.CheckID, Target: ref.Target}},
		SubmittedGateReceipts: []childresult.GateReceiptRef{ref},
	}, []childresult.GateReceiptVerification{{
		CheckID: ref.CheckID, Target: ref.Target, Ref: ref.Ref, SHA256: ref.SHA256, State: childresult.StateVerified, Result: "fail",
		Value: &value, MeasuredAt: "2026-12-08T00:00:00Z", ContractRevisionSHA256: strings.Repeat("b", 64),
	}})
	response := childResultResponse(&activityv1.GetManagedChildResultResponse{}, receipt)
	if !slices.Contains(response.GetReasons(), `gate_verified_failed check_id="gate-1" target="target-a"`) {
		t.Fatalf("missing failure reason: %+v", response)
	}
	if response.GetGateEvidenceState() != activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_VERIFIED ||
		response.GetConformanceState() != activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_UNKNOWN ||
		len(response.GetGateReceiptVerifications()) != 1 {
		t.Fatalf("gate receipt summary = %+v", response)
	}
	check := response.GetGateReceiptVerifications()[0]
	if check.GetCheckId() != "gate-1" || check.GetTarget() != "target-a" ||
		check.GetState() != activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_VERIFIED ||
		check.GetResult() != "fail" || check.Value == nil || check.GetValue() != 0 || check.GetMeasuredAt() != "2026-12-08T00:00:00Z" {
		t.Fatalf("per-reference verification = %+v", check)
	}
}

func TestManagedChildResultResponsePreservesArtifactIntegrityWithoutConformance(t *testing.T) {
	response := childResultResponse(&activityv1.GetManagedChildResultResponse{}, childresult.Receipt{
		ArtifactEvidenceState: childresult.StateVerified, ConformanceState: childresult.StateUnknown,
		ArtifactVerifications: []childresult.ArtifactIntegrityVerification{{
			Ref: "agent-manager-artifact:94089746-e6da-4974-bf3e-b9c46b1905cb", SHA256: strings.Repeat("a", 64),
			State: childresult.StateVerified, ActualSHA256: strings.Repeat("a", 64), ContentSize: 512,
		}},
	})
	if response.GetArtifactEvidenceState() != activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_VERIFIED ||
		response.GetConformanceState() != activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_UNKNOWN || len(response.GetArtifactVerifications()) != 1 {
		t.Fatalf("artifact integrity summary = %+v", response)
	}
	check := response.GetArtifactVerifications()[0]
	if check.GetState() != activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_VERIFIED ||
		check.GetActualSha256() != strings.Repeat("a", 64) || check.GetContentSize() != 512 {
		t.Fatalf("artifact owner verification = %+v", check)
	}
}

func TestManagedChildResultResponseSeparatesLandingEvidenceFromDimensionOutcome(t *testing.T) {
	response := childResultResponse(&activityv1.GetManagedChildResultResponse{}, childresult.Receipt{
		ConformanceState: childresult.StateFailed,
		DimensionVerifications: []childresult.DimensionEvidenceVerification{{
			DimensionID: "dimension-a", Ref: "agent-manager-artifact:94089746-e6da-4974-bf3e-b9c46b1905cb",
			SHA256: strings.Repeat("a", 64), State: childresult.StateVerified, LandingResult: "failed",
		}},
	})
	if response.GetConformanceState() != activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_FAILED ||
		len(response.GetDimensionEvidenceVerifications()) != 1 {
		t.Fatalf("dimension evidence summary = %+v", response)
	}
	check := response.GetDimensionEvidenceVerifications()[0]
	if check.GetDimensionId() != "dimension-a" || check.GetState() != activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_VERIFIED || check.GetLandingResult() != "failed" {
		t.Fatalf("landing verifier outcome = %+v", check)
	}
}

func TestArtifactOwnerReplyMustCoverExactSubmittedReferences(t *testing.T) {
	refs := []childresult.ArtifactRef{
		{Ref: "agent-manager-artifact:94089746-e6da-4974-bf3e-b9c46b1905cb", SHA256: strings.Repeat("a", 64)},
		{Ref: "agent-manager-artifact:73987857-0a40-47d7-acc4-cd57bde1d65a", SHA256: strings.Repeat("b", 64)},
	}
	checks := []childresult.ArtifactIntegrityVerification{
		{Ref: refs[1].Ref, SHA256: refs[1].SHA256, State: childresult.StateVerified, ActualSHA256: refs[1].SHA256},
		{Ref: refs[0].Ref, SHA256: refs[0].SHA256, State: childresult.StateVerified, ActualSHA256: refs[0].SHA256},
	}
	if !artifactVerificationsMatchRequest(checks, refs) {
		t.Fatal("complete exact owner replies should be accepted independent of order")
	}
	checks[1].Ref = "agent-manager-artifact:00000000-0000-0000-0000-000000000000"
	if artifactVerificationsMatchRequest(checks, refs) {
		t.Fatal("owner reply with a different artifact ID should be rejected")
	}
	checks = append(checks[:1], checks[0])
	if artifactVerificationsMatchRequest(checks, refs) {
		t.Fatal("duplicate owner reply with missing coverage should be rejected")
	}
}

func TestCommissionRunTreeKeepsMissingAndUnavailableUnknown(t *testing.T) {
	makeHandler := func(c *home.Commission, trees RunTreeReader) *handler {
		return NewHandler(Deps{Reader: snapshotFunc(func(context.Context, home.Options) (*home.Snapshot, error) {
			return &home.Snapshot{Now: time.Now(), Commissions: []*home.Commission{c}}, nil
		}), RunTrees: trees})
	}
	for _, tc := range []struct {
		name   string
		launch *home.LaunchRecord
		trees  RunTreeReader
		want   activityv1.CommissionRunBindingState
		reason string
	}{
		{name: "no launch", want: activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_NO_LAUNCH_RECORD, reason: "launch_record_missing"},
		{name: "missing selector", launch: &home.LaunchRecord{}, want: activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_MISSING_SELECTOR, reason: "launch_session_thread_missing"},
		{name: "reader unavailable", launch: &home.LaunchRecord{ManagedRunID: "d47163a3-1ba3-5e7b-96dd-e6f8fc450b3f"}, want: activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_EXACT_MANAGED_RUN, reason: "agent_manager_reader_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := makeHandler(&home.Commission{ID: commission, Launch: tc.launch}, tc.trees).GetCommissionRunTree(context.Background(), connect.NewRequest(&activityv1.GetCommissionRunTreeRequest{Id: commission}))
			if err != nil || got.Msg.GetBindingState() != tc.want || got.Msg.GetReason() != tc.reason || got.Msg.GetTree() != nil {
				t.Fatalf("unknown root state = %+v, err=%v", got, err)
			}
		})
	}
}

func TestCommissionRunTreeEffortWindowResolvesExactRootsAndProjectsUnknowns(t *testing.T) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	rootID := "d47163a3-1ba3-5e7b-96dd-e6f8fc450b3f"
	effort := int64(4200)
	tree := &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: rootID, EffortActiveMs: &effort, EffortCoverage: "partial", EffortFreshness: "stale", EffortReason: "one source missing"}, NodeCount: 1, Truncated: true, EffortCoverage: "partial", EffortFreshness: "mixed", EffortActiveMs: &effort}
	managedReader := &runTreeReaderStub{effortTree: tree}
	managedHandler := NewHandler(Deps{Reader: snapshotFunc(func(context.Context, home.Options) (*home.Snapshot, error) {
		return &home.Snapshot{Now: to, Commissions: []*home.Commission{{ID: commission, Launch: &home.LaunchRecord{CommissionID: commission, ManagedRunID: rootID}}}}, nil
	}), RunTrees: managedReader})
	managed, err := managedHandler.GetCommissionRunTreeEffortWindow(context.Background(), connect.NewRequest(&activityv1.GetCommissionRunTreeEffortWindowRequest{Id: commission, From: timestamppb.New(from), To: timestamppb.New(to)}))
	if err != nil || managed.Msg.GetBindingState() != activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_EXACT_MANAGED_RUN || managed.Msg.GetRootRunId() != rootID || managed.Msg.GetTreeReadState() != activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_AVAILABLE || managed.Msg.GetTree().GetRoot().GetEffortActiveMs() != effort || managed.Msg.GetTree().GetRoot().GetEffortCoverage() != "partial" || !managed.Msg.GetTree().GetTruncated() || managedReader.effortID != rootID || !managedReader.effortFrom.Equal(from) || !managedReader.effortTo.Equal(to) {
		t.Fatalf("managed effort projection = %+v, reader=%+v, err=%v", managed, managedReader, err)
	}
	unknownTree := &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: rootID, EffortCoverage: "unknown", EffortFreshness: "missing"}, NodeCount: 1, EffortCoverage: "unknown", EffortFreshness: "missing"}
	if unknownTree.GetEffortActiveMs() != 0 || unknownTree.EffortActiveMs != nil {
		t.Fatal("fixture must preserve missing effort as absent, not zero")
	}

	nativeReader := &runTreeReaderStub{native: &apiv1.GetRunTreeByWebConsoleThreadResponse{Resolution: apiv1.RunTreeResolution_RUN_TREE_RESOLUTION_EXACT, CandidateCount: 1, RootRunId: rootID, Tree: &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: rootID}}}, effortTree: unknownTree}
	nativeHandler := NewHandler(Deps{Reader: snapshotFunc(func(context.Context, home.Options) (*home.Snapshot, error) {
		return &home.Snapshot{Now: to, Commissions: []*home.Commission{{ID: commission, Launch: &home.LaunchRecord{CommissionID: commission, WebConsoleSessionID: "session-exact", ThreadID: "thread-exact"}}}}, nil
	}), RunTrees: nativeReader})
	native, err := nativeHandler.GetCommissionRunTreeEffortWindow(context.Background(), connect.NewRequest(&activityv1.GetCommissionRunTreeEffortWindowRequest{Id: commission, From: timestamppb.New(from), To: timestamppb.New(to)}))
	if err != nil || native.Msg.GetBindingState() != activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_EXACT_SESSION_THREAD || nativeReader.sessionID != "session-exact" || nativeReader.threadID != "thread-exact" || nativeReader.effortID != rootID || native.Msg.GetTree().GetRoot().EffortActiveMs != nil || native.Msg.GetTree().GetRoot().GetEffortCoverage() != "unknown" {
		t.Fatalf("native exact window or missing effort projection = %+v, reader=%+v, err=%v", native, nativeReader, err)
	}
	nativeReader.native = &apiv1.GetRunTreeByWebConsoleThreadResponse{Resolution: apiv1.RunTreeResolution_RUN_TREE_RESOLUTION_AMBIGUOUS, CandidateCount: 2}
	nativeReader.effortID = ""
	ambiguous, err := nativeHandler.GetCommissionRunTreeEffortWindow(context.Background(), connect.NewRequest(&activityv1.GetCommissionRunTreeEffortWindowRequest{Id: commission, From: timestamppb.New(from), To: timestamppb.New(to)}))
	if err != nil || ambiguous.Msg.GetBindingState() != activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_AMBIGUOUS || ambiguous.Msg.GetCandidateCount() != 2 || ambiguous.Msg.GetTree() != nil || nativeReader.effortID != "" {
		t.Fatalf("ambiguous root must not be queried: %+v, reader=%+v, err=%v", ambiguous, nativeReader, err)
	}
}

func TestCommissionRunTreeEffortWindowRejectsInvalidWindowsAndPreservesMissingRoot(t *testing.T) {
	rootID := "d47163a3-1ba3-5e7b-96dd-e6f8fc450b3f"
	reader := &runTreeReaderStub{effortTree: &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: rootID}}}
	h := NewHandler(Deps{Reader: snapshotFunc(func(context.Context, home.Options) (*home.Snapshot, error) {
		return &home.Snapshot{Now: time.Now(), Commissions: []*home.Commission{{ID: commission, Launch: &home.LaunchRecord{}}}}, nil
	}), RunTrees: reader})
	validFrom := timestamppb.New(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	for name, req := range map[string]*activityv1.GetCommissionRunTreeEffortWindowRequest{
		"missing":   {Id: commission},
		"reversed":  {Id: commission, From: timestamppb.New(validFrom.AsTime().Add(time.Hour)), To: validFrom},
		"oversized": {Id: commission, From: validFrom, To: timestamppb.New(validFrom.AsTime().Add(90*24*time.Hour + time.Second))},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := h.GetCommissionRunTreeEffortWindow(context.Background(), connect.NewRequest(req))
			if connect.CodeOf(err) != connect.CodeInvalidArgument {
				t.Fatalf("invalid window error = %v", err)
			}
		})
	}
	missing, err := h.GetCommissionRunTreeEffortWindow(context.Background(), connect.NewRequest(&activityv1.GetCommissionRunTreeEffortWindowRequest{Id: commission, From: validFrom, To: timestamppb.New(validFrom.AsTime().Add(time.Hour))}))
	if err != nil || missing.Msg.GetBindingState() != activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_MISSING_SELECTOR || missing.Msg.GetTreeReadState() != activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_NOT_ATTEMPTED || missing.Msg.GetTree() != nil || reader.effortID != "" {
		t.Fatalf("missing exact root should stay unresolved: %+v, err=%v", missing, err)
	}
}

func TestSupervisionEpisodeManagerEffortUsesRetainedEpisodeAndExactManagerRoot(t *testing.T) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(3 * time.Hour)
	rootID := "d47163a3-1ba3-5e7b-96dd-e6f8fc450b3f"
	active := int64(8100)
	subjectActive := int64(4200)
	tree := &apiv1.RunTree{
		Root: &apiv1.RunTreeNode{RunId: rootID, EffortActiveMs: &active, EffortCoverage: "partial", Children: []*apiv1.RunTreeNode{
			{RunId: "subject-run", ParentRunId: &rootID, EffortActiveMs: &subjectActive, EffortCoverage: "complete"},
		}},
		NodeCount: 2,
		Truncated: false,
	}
	reader := &runTreeReaderStub{managedTree: tree, effortTree: tree}
	readAt := to.Add(time.Minute)
	h := NewHandler(Deps{
		Reader: snapshotFunc(func(context.Context, home.Options) (*home.Snapshot, error) {
			return &home.Snapshot{Now: readAt, Commissions: []*home.Commission{{
				ID: commission, Dir: "/research/cohorts/" + commission,
				Launch: &home.LaunchRecord{CommissionID: commission, ManagedRunID: rootID},
			}}}, nil
		}),
		RunTrees: reader,
		ReadSupervisionEpisode: func(_ context.Context, commissionID, actorRunID, episodeID string) (skillscripts.SupervisionEpisode, error) {
			if commissionID != commission || actorRunID != "" || episodeID != "episode-1" {
				t.Fatalf("episode selector = %q / %q / %q", commissionID, actorRunID, episodeID)
			}
			return skillscripts.SupervisionEpisode{
				Episode: episodeID, Role: "research-supervisor", Subject: "workstream-owner-a", ActorKind: "commission_root", SubjectRunID: "subject-run", Mode: "optimize", Status: "exited",
				StartedAt: from, EndedAt: &to, CheckedAt: readAt,
				RuntimeBinding: skillscripts.SupervisionRuntimeBinding{CommissionID: commission, State: "exact_managed_run", ManagedRunID: rootID},
			}, nil
		},
	})
	got, err := h.GetSupervisionEpisodeManagerEffortWindow(context.Background(), connect.NewRequest(&activityv1.GetSupervisionEpisodeManagerEffortWindowRequest{Id: commission, Episode: "episode-1"}))
	if err != nil || got.Msg.GetMode() != "optimize" || got.Msg.GetSubject() != "workstream-owner-a" || got.Msg.GetManagerRunId() != rootID ||
		got.Msg.GetActorRunId() != rootID || got.Msg.GetActorBindingState() != activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_EXACT_COMMISSION_ROOT ||
		got.Msg.GetBindingState() != activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_EXACT_MANAGED_RUN ||
		got.Msg.GetSubjectBindingState() != activityv1.SupervisionSubjectBindingState_SUPERVISION_SUBJECT_BINDING_STATE_EXACT_DIRECT_CHILD ||
		got.Msg.GetSubjectRunId() != "subject-run" || got.Msg.GetSubjectNode().GetEffortActiveMs() != subjectActive ||
		got.Msg.GetTreeReadState() != activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_AVAILABLE ||
		got.Msg.GetTree().GetRoot().GetEffortActiveMs() != active ||
		!reader.effortFrom.Equal(from) || !reader.effortTo.Equal(to) || !got.Msg.GetObservedAt().AsTime().Equal(readAt) {
		t.Fatalf("episode manager effort projection = %+v, reader=%+v, err=%v", got, reader, err)
	}
}

func TestSupervisionEpisodeExplicitManagedRootReadsItsActorHome(t *testing.T) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(time.Hour)
	rootID := "d47163a3-1ba3-5e7b-96dd-e6f8fc450b3f"
	active := int64(1200)
	tree := &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: rootID, EffortActiveMs: &active}, NodeCount: 1}
	reader := &runTreeReaderStub{managedTree: tree, effortTree: tree}
	h := NewHandler(Deps{
		Reader: snapshotFunc(func(context.Context, home.Options) (*home.Snapshot, error) {
			return &home.Snapshot{Now: to, Commissions: []*home.Commission{{ID: commission, Launch: &home.LaunchRecord{CommissionID: commission, ManagedRunID: rootID}}}}, nil
		}),
		ReadSupervisionEpisode: func(_ context.Context, commissionID, actorRunID, episodeID string) (skillscripts.SupervisionEpisode, error) {
			if commissionID != commission || actorRunID != rootID || episodeID != "root-episode" {
				t.Fatalf("root actor selector = %q / %q / %q", commissionID, actorRunID, episodeID)
			}
			return skillscripts.SupervisionEpisode{Episode: episodeID, CommissionID: commission, ActorRunID: rootID, ActorKind: "managed_run", Mode: "monitor", Status: "exited", StartedAt: from, EndedAt: &to, CheckedAt: to,
				RuntimeBinding: skillscripts.SupervisionRuntimeBinding{CommissionID: commission, State: "exact_managed_run", ManagedRunID: rootID}}, nil
		},
		RunTrees: reader,
	})
	got, err := h.GetSupervisionEpisodeManagerEffortWindow(context.Background(), connect.NewRequest(&activityv1.GetSupervisionEpisodeManagerEffortWindowRequest{Id: commission, ActorRunId: rootID, Episode: "root-episode"}))
	if err != nil || got.Msg.GetActorBindingState() != activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_EXACT_MANAGED_RUN ||
		got.Msg.GetActorRunId() != rootID || len(reader.effortIDs) != 1 || reader.effortIDs[0] != rootID {
		t.Fatalf("explicit root actor episode = %+v, reads=%v, err=%v", got, reader.effortIDs, err)
	}
}

func TestSupervisionEpisodeEffortReadsNestedActorAfterExactCommissionLineage(t *testing.T) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(time.Hour)
	rootID := "d47163a3-1ba3-5e7b-96dd-e6f8fc450b3f"
	managerChild := "6e17cddb-9d43-4d73-8c9f-35279628714e"
	actorID := "789f4a02-8838-4c09-a6cb-6c67b65208fd"
	subjectID := "01bc8f2e-3d08-4c78-8d2f-c111a667314e"
	managerTree := &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: rootID, Children: []*apiv1.RunTreeNode{{
		RunId: managerChild, ParentRunId: &rootID, Children: []*apiv1.RunTreeNode{{RunId: actorID, ParentRunId: &managerChild}},
	}}}, NodeCount: 3}
	active := int64(2300)
	actorTree := &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: actorID, EffortActiveMs: &active, Children: []*apiv1.RunTreeNode{{
		RunId: subjectID, ParentRunId: &actorID,
	}}}, NodeCount: 2}
	reader := &runTreeReaderStub{managedTree: managerTree, effortTrees: map[string]*apiv1.RunTree{actorID: actorTree}}
	allocation, remaining := int64(9000), int64(1800)
	h := NewHandler(Deps{
		Reader: snapshotFunc(func(context.Context, home.Options) (*home.Snapshot, error) {
			return &home.Snapshot{Now: to, Commissions: []*home.Commission{{ID: commission, Dir: "/research/cohorts/" + commission,
				Launch: &home.LaunchRecord{CommissionID: commission, ManagedRunID: rootID}}}}, nil
		}),
		ReadSupervisionEpisode: func(_ context.Context, commissionID, actorRunID, episodeID string) (skillscripts.SupervisionEpisode, error) {
			if commissionID != commission || actorRunID != actorID || episodeID != "nested" {
				t.Fatalf("nested episode selector = %q / %q / %q", commissionID, actorRunID, episodeID)
			}
			return skillscripts.SupervisionEpisode{Episode: "nested", CommissionID: commission, ActorKind: "managed_run", ActorRunID: actorID, SubjectRunID: subjectID, Mode: "monitor", Status: "exited",
				StartedAt: from, EndedAt: &to, CheckedAt: to,
				// This cumulative total includes episodes retained in another commission.
				ModeDwell:      &skillscripts.SupervisionModeDwell{State: "available", Goal: "topic:demo/WS1", Mode: "monitor", ElapsedSeconds: 7200, EpisodeCount: 4, AllocationSeconds: &allocation, RemainingSeconds: &remaining, AllocationState: "exact"},
				RuntimeBinding: skillscripts.SupervisionRuntimeBinding{CommissionID: commission, State: "exact_managed_run", ManagedRunID: rootID}}, nil
		},
		RunTrees: reader,
	})
	got, err := h.GetSupervisionEpisodeManagerEffortWindow(context.Background(), connect.NewRequest(&activityv1.GetSupervisionEpisodeManagerEffortWindowRequest{Id: commission, ActorRunId: actorID, Episode: "nested"}))
	if err != nil || got.Msg.GetActorBindingState() != activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_EXACT_MANAGED_RUN ||
		got.Msg.GetActorRunId() != actorID || got.Msg.GetTree().GetRoot().GetRunId() != actorID ||
		got.Msg.GetTree().GetRoot().GetEffortActiveMs() != active || got.Msg.GetSubjectBindingState() != activityv1.SupervisionSubjectBindingState_SUPERVISION_SUBJECT_BINDING_STATE_EXACT_DIRECT_CHILD ||
		got.Msg.GetSubjectNode().GetRunId() != subjectID || got.Msg.GetModeDwell().GetState() != "available" ||
		got.Msg.GetModeDwell().GetGoal() != "topic:demo/WS1" || got.Msg.GetModeDwell().GetElapsedSeconds() != 7200 || got.Msg.GetModeDwell().GetEpisodeCount() != 4 ||
		got.Msg.GetModeDwell().GetAllocationSeconds() != 9000 || got.Msg.GetModeDwell().GetRemainingSeconds() != 1800 ||
		len(reader.effortIDs) != 1 || reader.effortIDs[0] != actorID {
		t.Fatalf("nested actor effort = %+v, reads=%v, err=%v", got, reader.effortIDs, err)
	}
}

func TestSupervisionEpisodeNestedActorRequiresCompleteExactCommissionMembership(t *testing.T) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(time.Hour)
	rootID := "d47163a3-1ba3-5e7b-96dd-e6f8fc450b3f"
	actorID := "789f4a02-8838-4c09-a6cb-6c67b65208fd"
	wrongParentID := "6e17cddb-9d43-4d73-8c9f-35279628714e"
	request := connect.NewRequest(&activityv1.GetSupervisionEpisodeManagerEffortWindowRequest{Id: commission, ActorRunId: actorID, Episode: "nested"})
	for _, tc := range []struct {
		name  string
		tree  *apiv1.RunTree
		want  activityv1.SupervisionActorBindingState
		reads int
	}{
		{name: "missing nested actor ID remains unknown", tree: &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: rootID, Children: []*apiv1.RunTreeNode{{RunId: actorID, ParentRunId: &rootID}}}, NodeCount: 2}, want: activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_UNKNOWN, reads: 0},
		{name: "nonmember is refused", tree: &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: rootID}, NodeCount: 1}, want: activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_NOT_IN_COMMISSION_TREE, reads: 0},
		{name: "mismatched parent link is ambiguous", tree: &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: rootID, Children: []*apiv1.RunTreeNode{{RunId: actorID, ParentRunId: &wrongParentID}}}, NodeCount: 2}, want: activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_AMBIGUOUS, reads: 0},
		{name: "duplicate ancestor identity is ambiguous", tree: &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: rootID, Children: []*apiv1.RunTreeNode{
			{RunId: wrongParentID, ParentRunId: &rootID, Children: []*apiv1.RunTreeNode{{RunId: actorID, ParentRunId: &wrongParentID}}},
			{RunId: wrongParentID, ParentRunId: &rootID},
		}}, NodeCount: 4}, want: activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_AMBIGUOUS, reads: 0},
		{name: "truncated manager tree remains unverified", tree: &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: rootID}, NodeCount: 1, Truncated: true}, want: activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_TREE_TRUNCATED, reads: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			actorIDInEpisode := actorID
			if tc.want == activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_UNKNOWN {
				actorIDInEpisode = ""
			}
			reader := &runTreeReaderStub{managedTree: tc.tree, effortTree: tc.tree}
			h := NewHandler(Deps{
				Reader: snapshotFunc(func(context.Context, home.Options) (*home.Snapshot, error) {
					return &home.Snapshot{Now: to, Commissions: []*home.Commission{{ID: commission, Dir: "/research/cohorts/" + commission,
						Launch: &home.LaunchRecord{CommissionID: commission, ManagedRunID: rootID}}}}, nil
				}),
				ReadSupervisionEpisode: func(context.Context, string, string, string) (skillscripts.SupervisionEpisode, error) {
					return skillscripts.SupervisionEpisode{Episode: "nested", CommissionID: commission, ActorKind: "managed_run", ActorRunID: actorIDInEpisode, Mode: "monitor", Status: "exited", StartedAt: from, EndedAt: &to, CheckedAt: to,
						RuntimeBinding: skillscripts.SupervisionRuntimeBinding{CommissionID: commission, State: "exact_managed_run", ManagedRunID: rootID}}, nil
				},
				RunTrees: reader,
			})
			got, err := h.GetSupervisionEpisodeManagerEffortWindow(context.Background(), request)
			if err != nil || got.Msg.GetActorBindingState() != tc.want || len(reader.effortIDs) != tc.reads {
				t.Fatalf("binding=%v reads=%v response=%+v err=%v", got.Msg.GetActorBindingState(), reader.effortIDs, got, err)
			}
		})
	}
}

func TestSupervisionEpisodeDirectReportJoinRejectsDuplicateSubjectIDInActorTree(t *testing.T) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(time.Hour)
	rootID := "d47163a3-1ba3-5e7b-96dd-e6f8fc450b3f"
	actorID := "789f4a02-8838-4c09-a6cb-6c67b65208fd"
	subjectID := "01bc8f2e-3d08-4c78-8d2f-c111a667314e"
	otherChildID := "996f0c74-7496-4b3b-91ee-d2485f1a462a"
	commissionTree := &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: rootID, Children: []*apiv1.RunTreeNode{{RunId: actorID, ParentRunId: &rootID}}}, NodeCount: 2}
	actorTree := &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: actorID, Children: []*apiv1.RunTreeNode{
		{RunId: subjectID, ParentRunId: &actorID},
		{RunId: otherChildID, ParentRunId: &actorID, Children: []*apiv1.RunTreeNode{{RunId: subjectID, ParentRunId: &otherChildID}}},
	}}, NodeCount: 4}
	reader := &runTreeReaderStub{managedTree: commissionTree, effortTrees: map[string]*apiv1.RunTree{actorID: actorTree}}
	h := NewHandler(Deps{
		Reader: snapshotFunc(func(context.Context, home.Options) (*home.Snapshot, error) {
			return &home.Snapshot{Now: to, Commissions: []*home.Commission{{ID: commission, Dir: "/research/cohorts/" + commission,
				Launch: &home.LaunchRecord{CommissionID: commission, ManagedRunID: rootID}}}}, nil
		}),
		ReadSupervisionEpisode: func(context.Context, string, string, string) (skillscripts.SupervisionEpisode, error) {
			return skillscripts.SupervisionEpisode{Episode: "nested", CommissionID: commission, ActorKind: "managed_run", ActorRunID: actorID, SubjectRunID: subjectID,
				StartedAt: from, EndedAt: &to, CheckedAt: to,
				RuntimeBinding: skillscripts.SupervisionRuntimeBinding{CommissionID: commission, State: "exact_managed_run", ManagedRunID: rootID}}, nil
		},
		RunTrees: reader,
	})
	got, err := h.GetSupervisionEpisodeManagerEffortWindow(context.Background(), connect.NewRequest(&activityv1.GetSupervisionEpisodeManagerEffortWindowRequest{Id: commission, ActorRunId: actorID, Episode: "nested"}))
	if err != nil || got.Msg.GetSubjectBindingState() != activityv1.SupervisionSubjectBindingState_SUPERVISION_SUBJECT_BINDING_STATE_AMBIGUOUS || got.Msg.GetSubjectNode() != nil {
		t.Fatalf("duplicate subject join = %+v, err=%v", got, err)
	}
}

func TestSupervisionEpisodeManagerEffortKeepsLegacyBindingUnknown(t *testing.T) {
	called := false
	rootID := "d47163a3-1ba3-5e7b-96dd-e6f8fc450b3f"
	reader := &runTreeReaderStub{managedTree: &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: rootID}, NodeCount: 1}}
	h := NewHandler(Deps{
		Reader: snapshotFunc(func(context.Context, home.Options) (*home.Snapshot, error) {
			return &home.Snapshot{Now: time.Now(), Commissions: []*home.Commission{{ID: commission, Launch: &home.LaunchRecord{CommissionID: commission, ManagedRunID: rootID}}}}, nil
		}),
		ReadSupervisionEpisode: func(context.Context, string, string, string) (skillscripts.SupervisionEpisode, error) {
			return skillscripts.SupervisionEpisode{Episode: "legacy", Mode: "monitor", Status: "active", StartedAt: time.Now().Add(-time.Hour), CheckedAt: time.Now()}, nil
		},
		RunTrees: reader,
	})
	got, err := h.GetSupervisionEpisodeManagerEffortWindow(context.Background(), connect.NewRequest(&activityv1.GetSupervisionEpisodeManagerEffortWindowRequest{Id: commission, Episode: "legacy"}))
	called = reader.effortID != ""
	if err != nil || got.Msg.GetBindingState() != activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_MISSING_SELECTOR || got.Msg.GetSubjectBindingState() != activityv1.SupervisionSubjectBindingState_SUPERVISION_SUBJECT_BINDING_STATE_UNKNOWN || got.Msg.GetReason() != "episode_runtime_binding_unknown" || got.Msg.GetTree() != nil || called {
		t.Fatalf("legacy episode must remain unknown without an Agent Manager read: %+v, err=%v", got, err)
	}
}

func TestSupervisionEpisodeSubjectRunMustBeFoundAsDirectChildOrStayUnverified(t *testing.T) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(time.Hour)
	rootID := "d47163a3-1ba3-5e7b-96dd-e6f8fc450b3f"
	makeHandler := func(tree *apiv1.RunTree) *handler {
		return NewHandler(Deps{
			Reader: snapshotFunc(func(context.Context, home.Options) (*home.Snapshot, error) {
				return &home.Snapshot{Now: to, Commissions: []*home.Commission{{ID: commission, Dir: "/research/cohorts/" + commission,
					Launch: &home.LaunchRecord{CommissionID: commission, ManagedRunID: rootID}}}}, nil
			}),
			ReadSupervisionEpisode: func(context.Context, string, string, string) (skillscripts.SupervisionEpisode, error) {
				return skillscripts.SupervisionEpisode{
					Episode: "episode", SubjectRunID: "subject-run", Mode: "monitor", Status: "exited",
					StartedAt: from, EndedAt: &to, CheckedAt: to,
					RuntimeBinding: skillscripts.SupervisionRuntimeBinding{CommissionID: commission, State: "exact_managed_run", ManagedRunID: rootID},
				}, nil
			},
			RunTrees: &runTreeReaderStub{managedTree: tree, effortTree: tree},
		})
	}
	request := connect.NewRequest(&activityv1.GetSupervisionEpisodeManagerEffortWindowRequest{Id: commission, Episode: "episode"})
	for _, tc := range []struct {
		name      string
		tree      *apiv1.RunTree
		wantState activityv1.SupervisionSubjectBindingState
	}{
		{name: "complete tree excludes direct child", tree: &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: rootID}, NodeCount: 1}, wantState: activityv1.SupervisionSubjectBindingState_SUPERVISION_SUBJECT_BINDING_STATE_NOT_DIRECT_CHILD},
		{name: "truncated tree cannot prove absence", tree: &apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: rootID}, NodeCount: 1, Truncated: true}, wantState: activityv1.SupervisionSubjectBindingState_SUPERVISION_SUBJECT_BINDING_STATE_TREE_TRUNCATED},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := makeHandler(tc.tree).GetSupervisionEpisodeManagerEffortWindow(context.Background(), request)
			if err != nil || got.Msg.GetSubjectBindingState() != tc.wantState || got.Msg.GetSubjectNode() != nil || got.Msg.GetTreeReadState() != activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_AVAILABLE {
				t.Fatalf("subject binding = %+v, err=%v", got, err)
			}
		})
	}
}

// The overview shows the desk's own routes beside the lenses it read.
func TestOverviewShowsTheDesksRoutes(t *testing.T) {
	h, _, _ := newHandler(t)
	h.deps.Routes = func(context.Context) []home.Lens {
		return []home.Lens{{Name: "web-console access", Available: true, Reason: "Web Console access: local availability policy (no desk credential)"}}
	}
	resp, err := h.GetOverview(context.Background(), connect.NewRequest(&activityv1.GetOverviewRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	last := resp.Msg.Lenses[len(resp.Msg.Lenses)-1]
	if last.Name != "web-console access" || !strings.Contains(last.Reason, "local availability policy") {
		t.Fatalf("lenses = %v", resp.Msg.Lenses)
	}
}

// An unknown commission says whether the operator
// may assert it never started; every commission says when an entry is read;
// topics carry their last research write apart from mission edits.
func TestTheWireCarriesAssertionReadingAndResearchWrites(t *testing.T) {
	h, research, clock := newHandler(t)
	ctx := context.Background()
	// STATE.md rewritten after the build: unknown, with nothing found for it.
	state := filepath.Join(research, "cohorts", commission, home.StateFile)
	later := testutil.Base.Add(time.Hour)
	if err := os.Chtimes(state, later, later); err != nil {
		t.Fatal(err)
	}
	list, err := h.ListCommissions(ctx, connect.NewRequest(&activityv1.ListCommissionsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list.Msg.Commissions {
		if c.EntryReading.GetWhen() == sharedv1.ReadWhen_READ_WHEN_UNSPECIFIED || c.EntryReading.GetMessage() == "" {
			t.Errorf("%s: no entry reading", c.Id)
		}
		if c.Id == commission && (c.State != activityv1.CommissionState_COMMISSION_STATE_UNKNOWN || !c.NeverStarted.GetAssertable() || !strings.HasPrefix(c.NeverStarted.GetReason(), "no session or goal names this charter")) {
			t.Errorf("%s: %s %+v", c.Id, c.State, c.NeverStarted)
		}
		if c.State != activityv1.CommissionState_COMMISSION_STATE_UNKNOWN && c.NeverStarted != nil {
			t.Errorf("%s: only an unknown commission carries never_started", c.Id)
		}
	}

	topics, err := h.ListTopics(ctx, connect.NewRequest(&activityv1.ListTopicsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if observed := topics.Msg.GetObservedAt(); observed == nil || !observed.AsTime().Equal(clock.Now()) {
		t.Errorf("topic list carries the time its snapshot was read: got %v, want %s", observed, clock.Now())
	}
	first := topics.Msg.Topics[0]
	if w := first.LastResearchWrite; !w.GetAt().GetEvidence().GetKnown() || !strings.Contains(w.GetAt().GetEvidence().GetSource(), "/runs/") || w.GetTopic() != first.Topic {
		t.Errorf("the first topic's last research write is in a run folder: %+v", w)
	}
	overview, err := h.GetOverview(ctx, connect.NewRequest(&activityv1.GetOverviewRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if overview.Msg.LatestResearchWrite.GetTopic() != first.Topic {
		t.Errorf("the overview's latest research write is the first topic's: %+v", overview.Msg.LatestResearchWrite)
	}
}

func TestHistoricalSettlementEndsAQuietUnknownCommission(t *testing.T) {
	h, research, _ := newHandler(t)
	statePath := filepath.Join(research, "cohorts", commission, home.StateFile)
	later := testutil.Base.Add(time.Hour)
	if err := os.Chtimes(statePath, later, later); err != nil {
		t.Fatal(err)
	}
	activityStart, activityEnd := testutil.Base.Add(-2*time.Hour), testutil.Base.Add(-time.Hour)
	record := home.HistoricalSettlement{
		Schema: home.SettlementSchema, CommissionID: commission, Status: string(home.HistoricalClosed),
		AsOf: testutil.Base.Add(-time.Minute), ActivityStart: &activityStart, ActivityEnd: &activityEnd, RecordedAt: testutil.Base, RecordedBy: "run-42",
		Reason: "The closeout records the historical disposition.", Evidence: []string{"cohorts/" + commission + "/README.md"},
	}
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(research, "cohorts", commission, home.SettlementFile)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	resp, err := h.ListCommissions(context.Background(), connect.NewRequest(&activityv1.ListCommissionsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range resp.Msg.Commissions {
		if got.Id != commission {
			continue
		}
		if got.State != activityv1.CommissionState_COMMISSION_STATE_ENDED || !strings.Contains(got.StateRule, "records it as landed") {
			t.Fatalf("a recorded disposition with no open window reads as ended with its disposition: %s (%s)", got.State, got.StateRule)
		}
		if s := got.HistoricalSettlement; s == nil || s.Status != string(home.HistoricalClosed) || len(s.EvidencePaths) != 1 || s.RecordedBy != "run-42" {
			t.Fatalf("historical disposition and citation are surfaced separately: %+v", s)
		}
		return
	}
	t.Fatalf("commission %s missing from list", commission)
}

// Topics carry their research skills and programs by prefix id, and the
// list carries the research home's own, each with what stops it resolving.
func TestListTopicsCarriesResearchSkillsAndPrograms(t *testing.T) {
	h, research, _ := newHandler(t)
	for rel, content := range map[string]string{
		"topics/local-model-performance/skills/present/SKILL.md": "---\nname: present\ndescription: Present.\n---\n",
		"topics/local-model-performance/programs/pulse.json":     `{"name":"research/pulse"}`,
		"topics/local-model-performance/programs/pulse.py":       "program.report()\n",
		"skills/research-review/SKILL.md":                        "---\nname: research-review\ndescription: Review.\n---\n",
	} {
		path := filepath.Join(research, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	topics, err := h.ListTopics(context.Background(), connect.NewRequest(&activityv1.ListTopicsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	var files *activityv1.TopicWorkspaceFiles
	for _, topic := range topics.Msg.Topics {
		if topic.Topic == "local-model-performance" {
			files = topic.WorkspaceFiles
		}
	}
	if !files.GetCapabilitiesEvidence().GetKnown() || len(files.GetCapabilities()) != 2 {
		t.Fatalf("topic capabilities = %+v", files.GetCapabilities())
	}
	skill, program := files.Capabilities[0], files.Capabilities[1]
	if skill.Id != "research/local-model-performance/present" || skill.Kind != activityv1.CapabilityKind_CAPABILITY_KIND_SKILL || len(skill.Problems) != 0 || !strings.HasSuffix(skill.Path, "SKILL.md") {
		t.Errorf("skill = %+v", skill)
	}
	if program.Id != "research/local-model-performance/pulse" || program.Kind != activityv1.CapabilityKind_CAPABILITY_KIND_PROGRAM || len(program.Problems) != 1 || !strings.Contains(program.Problems[0], "research/pulse") {
		t.Errorf("a contract named for another scope is a problem: %+v", program)
	}
	supervisor := topics.Msg.HomeCapabilities
	if !topics.Msg.GetHomeCapabilitiesEvidence().GetKnown() || len(supervisor) != 1 || supervisor[0].Id != "research/research-review" {
		t.Errorf("home capabilities = %+v", supervisor)
	}
}

func TestListTopicsCarriesUnreadableRunFolderEvidence(t *testing.T) {
	h, research, _ := newHandler(t)
	topic := "partial-topic"
	runs := filepath.Join(research, "topics", topic, "runs")
	if err := os.MkdirAll(filepath.Dir(runs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(runs, []byte("runs folder is an unreadable file"), 0o644); err != nil {
		t.Fatal(err)
	}
	resp, err := h.ListTopics(context.Background(), connect.NewRequest(&activityv1.ListTopicsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range resp.Msg.Topics {
		if got.Topic == topic {
			if len(got.Unreadable) != 1 || !strings.Contains(got.Unreadable[0].GetReason(), runs) {
				t.Fatalf("topic list must carry partial run-folder evidence: %+v", got.Unreadable)
			}
			return
		}
	}
	t.Fatalf("topic %q missing from list", topic)
}

func TestSummaryDistinguishesObservedManagerFromLaunch(t *testing.T) {
	c := &home.Commission{ID: commission, Launch: &home.LaunchRecord{ManagedRunID: "retained", ManagedSessionID: "session"}}
	if summary(c).ObservedManager != nil {
		t.Fatal("launch alone cannot attest a manager observation")
	}
	c.ObservedManager = &home.ObservedManager{RunID: "retained", SessionID: "session"}
	c.State = home.StateStopped
	got := summary(c)
	if got.GetObservedManager().GetRunId() != "retained" || got.GetObservedManager().GetSessionId() != "session" || got.Session != nil {
		t.Fatalf("lost observed OpenCode identity: %+v", got)
	}
}
