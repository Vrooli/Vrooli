// Package activity serves the read-only projection of the research home:
// what is moving, which commissions exist, which topics they cover, and what
// each role must read (SYSTEM.md §3, §4, §9).
package activityapi

import (
	"context"
	"errors"
	"log"
	"slices"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"research-desk/internal/childresult"
	"research-desk/internal/home"
	"research-desk/internal/skillscripts"
	"research-desk/internal/wire"

	apiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	activityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/research-desk/v1/activity"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/research-desk/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// WebConsoleLens is the overview lens for Web Console access.
const WebConsoleLens = "web-console access"

// Deps wires the activity handler.
type Deps struct {
	ManagedReview func(context.Context, *home.Commission, time.Time) []string
	Reader        home.Snapshotter
	// Looks reads the look snapshots OperatorService.MarkSeen records in the
	// desk state folder; nil refuses GetChanges (failed_precondition).
	Looks Looks
	// Routes reports the desk's own routes to other scenarios (optional
	// scenarios, the courier's health), shown with the overview's lenses;
	// nil shows none.
	Routes func(context.Context) []home.Lens
	// WebConsoleAccess says how the desk reaches Web Console:
	// the overview's kind and sentence, and its WebConsoleLens. Nil shows
	// neither.
	WebConsoleAccess func(context.Context) wire.Access
	// EntryChars is limits.json's entry_chars_max, shown beside the
	// commission's entry fields; nil or an error leaves it 0.
	EntryChars func() (int, error)
	// RunTrees reads Agent Manager hierarchy facts. Nil leaves the root and
	// tree evidence unavailable without changing the rest of the home read.
	RunTrees RunTreeReader
	// RunResults reads one exact Agent Manager run only after the hierarchy
	// reader has proven the selected child belongs to the commission tree.
	RunResults RunResultReader
	// ReachReceipts verifies exact child-submitted Reach receipts through the
	// Research Model owner. Nil leaves each submitted receipt unknown.
	ReachReceipts ReachReceiptVerifier
	// RunArtifacts verifies report-v2 artifact refs against bytes owned by the
	// exact Agent Manager child run. Nil leaves submitted artifacts unknown.
	RunArtifacts RunArtifactIntegrityVerifier
	// LandingDimensions applies only frozen Research Desk landing-role rules.
	// It receives Agent Manager's exact-run integrity results, never child paths.
	LandingDimensions LandingDimensionEvidenceVerifier
	// SupervisionEpisodes reads one exact episode from the owner script. Nil
	// keeps the episode-effort projection unavailable without weakening the
	// commission's ordinary activity reads.
	ReadSupervisionEpisode    func(context.Context, string, string, string) (skillscripts.SupervisionEpisode, error)
	ListSupervisionEpisodeIDs func(context.Context, string, string) ([]string, error)
	Logger                    *log.Logger
}

// RunTreeReader uses source-owned managed run IDs or an exact native
// Web Console session/thread selector; it never resolves from labels or text.
type RunTreeReader interface {
	GetRunTree(context.Context, string) (*apiv1.RunTree, error)
	GetRunTreeEffortWindow(context.Context, string, time.Time, time.Time) (*apiv1.RunTree, error)
	GetRunTreeByWebConsoleThread(context.Context, string, string) (*apiv1.GetRunTreeByWebConsoleThreadResponse, error)
}

type RunResultReader interface {
	GetRun(context.Context, string) (*domainv1.Run, error)
}

type ReachReceiptVerifier interface {
	VerifyChildReceipts(context.Context, []byte, string, []childresult.GateReceiptRef) ([]childresult.GateReceiptVerification, error)
}

type RunArtifactIntegrityVerifier interface {
	VerifyRunArtifacts(context.Context, string, []childresult.ArtifactRef) ([]childresult.ArtifactIntegrityVerification, error)
}

type LandingDimensionEvidenceVerifier interface {
	VerifyDimensions(context.Context, string, string, []byte, []childresult.DimensionArtifactRef, []childresult.ArtifactIntegrityVerification) ([]childresult.DimensionEvidenceVerification, error)
}

type commissionRootBinding struct {
	State          activityv1.CommissionRunBindingState
	CandidateCount int32
	RunID          string
	Tree           *apiv1.RunTree
	Reason         string
	ReadState      activityv1.CommissionRunTreeReadState
}

// resolveCommissionRoot is the single exact-identity gate shared by current,
// bounded, and episode-scoped hierarchy reads.
func (h *handler) resolveCommissionRoot(ctx context.Context, commission *home.Commission) commissionRootBinding {
	bound := commissionRootBinding{ReadState: activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_NOT_ATTEMPTED}
	if commission == nil || commission.Launch == nil {
		bound.State = activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_NO_LAUNCH_RECORD
		bound.Reason = "launch_record_missing"
		return bound
	}
	launch := commission.Launch
	if launch.ManagedRunID != "" {
		bound.State = activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_EXACT_MANAGED_RUN
		bound.RunID = launch.ManagedRunID
		if h.deps.RunTrees == nil {
			bound.ReadState = activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_UNAVAILABLE
			bound.Reason = "agent_manager_reader_unavailable"
		}
		return bound
	}
	if launch.WebConsoleSessionID == "" || launch.ThreadID == "" {
		bound.State = activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_MISSING_SELECTOR
		bound.Reason = "launch_session_thread_missing"
		return bound
	}
	if h.deps.RunTrees == nil {
		bound.State = activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_UNAVAILABLE
		bound.ReadState = activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_UNAVAILABLE
		bound.Reason = "agent_manager_reader_unavailable"
		return bound
	}
	resolved, err := h.deps.RunTrees.GetRunTreeByWebConsoleThread(ctx, launch.WebConsoleSessionID, launch.ThreadID)
	if err != nil || resolved == nil {
		bound.State = activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_UNAVAILABLE
		bound.ReadState = activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_UNAVAILABLE
		bound.Reason = "agent_manager_resolution_unavailable"
		return bound
	}
	bound.CandidateCount = resolved.GetCandidateCount()
	switch resolved.GetResolution() {
	case apiv1.RunTreeResolution_RUN_TREE_RESOLUTION_EXACT:
		bound.State = activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_EXACT_SESSION_THREAD
		bound.RunID, bound.Tree = resolved.GetRootRunId(), resolved.GetTree()
		if bound.RunID == "" || bound.Tree == nil || bound.Tree.GetRoot() == nil || bound.Tree.GetRoot().GetRunId() != bound.RunID {
			bound.ReadState = activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_UNAVAILABLE
			bound.Reason = "exact_resolution_missing_or_mismatched_tree_root"
			return bound
		}
		bound.ReadState = activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_AVAILABLE
	case apiv1.RunTreeResolution_RUN_TREE_RESOLUTION_NO_MATCH:
		bound.State = activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_NO_MATCH
		bound.Reason = "no_exact_session_thread_match"
	case apiv1.RunTreeResolution_RUN_TREE_RESOLUTION_AMBIGUOUS:
		bound.State = activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_AMBIGUOUS
		bound.Reason = "multiple_exact_session_thread_matches"
	default:
		bound.State = activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_UNAVAILABLE
		bound.ReadState = activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_UNAVAILABLE
		bound.Reason = "agent_manager_resolution_unknown"
	}
	return bound
}

// Looks reads the desk's look snapshots (internal/writer).
type Looks interface {
	ReadState(name string, into any) (bool, error)
}

type handler struct{ deps Deps }

// NewHandler returns the Connect handler.
func NewHandler(deps Deps) *handler {
	if deps.Logger == nil {
		deps.Logger = log.Default()
	}
	return &handler{deps: deps}
}

func (h *handler) snapshot(ctx context.Context, opts home.Options) (*home.Snapshot, error) {
	snap, err := h.deps.Reader.Snapshot(ctx, opts)
	return snap, h.fail("snapshot", err)
}

// fail maps an error to its wire code by cause (wire.Error).
func (h *handler) fail(op string, err error) error {
	return wire.Error(h.deps.Logger, "activity: "+op, err)
}

func (h *handler) GetOverview(ctx context.Context, _ *connect.Request[activityv1.GetOverviewRequest]) (*connect.Response[activityv1.GetOverviewResponse], error) {
	snap, err := h.snapshot(ctx, home.Options{SupervisionReview: true})
	if err != nil {
		return nil, err
	}
	counts := map[home.State]int32{}
	resp := &activityv1.GetOverviewResponse{GeneratedAt: wire.Timestamp(snap.Now), ResearchHome: snap.ResearchDir}
	for _, c := range snap.Commissions {
		counts[c.State]++
		if c.State.Running() {
			resp.Running = append(resp.Running, summary(c))
		}
	}
	for _, state := range stateOrder {
		if n := counts[state]; n > 0 {
			resp.StateCounts = append(resp.StateCounts, &activityv1.StateCount{State: wire.State(state), Count: n})
		}
	}
	for _, o := range snap.Overlaps() {
		resp.Overlaps = append(resp.Overlaps, &activityv1.Overlap{Topic: o.Topic, CommissionIds: o.CommissionIDs})
	}
	for _, o := range snap.OpenOverlaps() {
		resp.OpenOverlaps = append(resp.OpenOverlaps, &activityv1.Overlap{Topic: o.Topic, CommissionIds: o.CommissionIDs})
	}
	resp.Lenses = lenses(snap.Lenses)
	if h.deps.Routes != nil {
		resp.Lenses = append(resp.Lenses, lenses(h.deps.Routes(ctx))...)
	}
	if h.deps.WebConsoleAccess != nil {
		a := h.deps.WebConsoleAccess(ctx)
		resp.WebConsoleAccessKind, resp.WebConsoleAccess = a.Kind, a.Said
		resp.Lenses = append(resp.Lenses, &activityv1.Lens{Name: WebConsoleLens, Available: a.Automatic, Reason: a.Said})
	}
	for _, w := range snap.AnswersWaiting() {
		resp.AnswersWaiting = append(resp.AnswersWaiting, &activityv1.AnswerWaiting{
			Owner: w.Owner, ItemId: w.ItemID, Answer: w.Answer, AnsweredAt: wire.Timestamp(w.At), Inbox: w.Inbox, LiveWindowReads: w.LiveWindowReads,
		})
	}
	resp.Unreadable = wire.EvidenceList(snap.AllUnreadable())
	resp.LatestResearchWrite = wire.ResearchWrite(snap.LatestResearchWrite())
	return connect.NewResponse(resp), nil
}

func (h *handler) ListCommissions(ctx context.Context, req *connect.Request[activityv1.ListCommissionsRequest]) (*connect.Response[activityv1.ListCommissionsResponse], error) {
	snap, err := h.snapshot(ctx, home.Options{})
	if err != nil {
		return nil, err
	}
	resp := &activityv1.ListCommissionsResponse{}
	for _, c := range snap.Commissions {
		if len(req.Msg.States) == 0 || slices.Contains(req.Msg.States, wire.State(c.State)) {
			resp.Commissions = append(resp.Commissions, summary(c))
		}
	}
	return connect.NewResponse(resp), nil
}

func (h *handler) GetCommission(ctx context.Context, req *connect.Request[activityv1.GetCommissionRequest]) (*connect.Response[activityv1.GetCommissionResponse], error) {
	id := req.Msg.GetId()
	snap, err := h.snapshot(ctx, home.Options{SupervisionReview: id != "", SupervisionCommission: id})
	if err != nil {
		return nil, err
	}
	c, err := snap.Find(req.Msg.Id)
	if err != nil {
		return nil, h.fail("get commission", err)
	}
	resp := &activityv1.GetCommissionResponse{
		Commission:      summary(c),
		Files:           wire.Files(c.Files),
		RecordErrors:    c.RecordErrors,
		Steering:        wire.Flag(c.Steering),
		Decisions:       wire.Flag(c.Decisions),
		OperatorEntries: wire.Entries(c.Operator),
		Unreadable:      wire.EvidenceList(c.Unreadable),
	}
	if h.deps.ManagedReview != nil {
		if flags := h.deps.ManagedReview(ctx, c, snap.Now); len(flags) > 0 {
			resp.Commission.Flags = slices.Concat(resp.Commission.Flags, flags)
		}
	}
	if review := c.RetainedSupervisionReview; review != nil {
		resp.RetainedSupervisionReview = &activityv1.RetainedSupervisionReview{
			Deadline: wire.Time(review.Deadline),
			Subjects: review.Subjects,
		}
	}
	if c.Operator != nil {
		resp.OperatorUnparsedHeadings = wire.UnparsedHeadings(c.Operator.Unparsed)
	}
	for i := range c.Matches {
		resp.Matches = append(resp.Matches, match(&c.Matches[i]))
	}
	for _, run := range c.Runs {
		resp.Runs = append(resp.Runs, &activityv1.RunFolder{Topic: run.Topic, Path: run.Path, LastWrite: wire.Time(run.LastWrite), Checkpoint: wire.File(run.Checkpoint)})
	}
	resp.ReadSets = wire.ReadSets(snap.ReadSets(c))
	resp.Ceilings = ceilingsEvidence(snap)
	if h.deps.EntryChars != nil {
		if max, err := h.deps.EntryChars(); err == nil {
			resp.EntryCharsMax = int32(max)
		}
	}
	return connect.NewResponse(resp), nil
}

func (h *handler) GetCommissionRunTree(ctx context.Context, req *connect.Request[activityv1.GetCommissionRunTreeRequest]) (*connect.Response[activityv1.GetCommissionRunTreeResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("request is required"))
	}
	id := req.Msg.GetId()
	snap, err := h.snapshot(ctx, home.Options{})
	if err != nil {
		return nil, err
	}
	commission, err := snap.Find(id)
	if err != nil {
		return nil, h.fail("get commission run tree", err)
	}
	result := &activityv1.GetCommissionRunTreeResponse{
		CommissionId: id, TreeReadState: activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_NOT_ATTEMPTED,
		ObservedAt: timestamppb.New(snap.Now),
	}
	bound := h.resolveCommissionRoot(ctx, commission)
	result.BindingState, result.CandidateCount = bound.State, bound.CandidateCount
	result.RootRunId, result.Reason, result.TreeReadState = bound.RunID, bound.Reason, bound.ReadState
	if bound.Reason != "" {
		return connect.NewResponse(result), nil
	}
	if bound.Tree != nil {
		result.Tree, result.TreeReadState = bound.Tree, activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_AVAILABLE
		return connect.NewResponse(result), nil
	}
	tree, err := h.deps.RunTrees.GetRunTree(ctx, bound.RunID)
	if err != nil || tree == nil || tree.GetRoot() == nil || tree.GetRoot().GetRunId() != bound.RunID {
		result.TreeReadState = activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_UNAVAILABLE
		result.Reason = "agent_manager_tree_unavailable_or_root_mismatch"
		return connect.NewResponse(result), nil
	}
	result.Tree, result.TreeReadState = tree, activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_AVAILABLE
	return connect.NewResponse(result), nil
}

// GetCommissionSupervisionHierarchy joins the commission's exact complete
// Agent Manager tree to actor-owned episodes. No actor home is opened until
// the exact root and complete tree have been established.
func (h *handler) GetCommissionSupervisionHierarchy(ctx context.Context, req *connect.Request[activityv1.GetCommissionSupervisionHierarchyRequest]) (*connect.Response[activityv1.GetCommissionSupervisionHierarchyResponse], error) {
	if req == nil || req.Msg == nil || req.Msg.GetId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("commission id is required"))
	}
	id := req.Msg.GetId()
	snap, err := h.snapshot(ctx, home.Options{})
	if err != nil {
		return nil, err
	}
	commission, err := snap.Find(id)
	if err != nil {
		return nil, h.fail("get commission supervision hierarchy", err)
	}
	result := &activityv1.GetCommissionSupervisionHierarchyResponse{
		CommissionId: id, TreeReadState: activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_NOT_ATTEMPTED,
		ObservedAt: timestamppb.New(snap.Now),
	}
	bound := h.resolveCommissionRoot(ctx, commission)
	result.BindingState, result.CandidateCount, result.RootRunId = bound.State, bound.CandidateCount, bound.RunID
	result.TreeReadState, result.Reason = bound.ReadState, bound.Reason
	if bound.Reason != "" {
		return connect.NewResponse(result), nil
	}
	if h.deps.RunTrees == nil {
		result.TreeReadState = activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_UNAVAILABLE
		result.Reason = "agent_manager_reader_unavailable"
		return connect.NewResponse(result), nil
	}
	tree := bound.Tree
	if tree == nil {
		tree, err = h.deps.RunTrees.GetRunTree(ctx, bound.RunID)
	}
	if err != nil || tree == nil || tree.GetRoot() == nil || tree.GetRoot().GetRunId() != bound.RunID {
		result.TreeReadState = activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_UNAVAILABLE
		result.Reason = "agent_manager_tree_unavailable_or_root_mismatch"
		return connect.NewResponse(result), nil
	}
	result.Tree, result.TreeReadState = tree, activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_AVAILABLE
	if tree.GetTruncated() {
		result.Reason = "commission_tree_truncated_actor_lineage_unverified"
		return connect.NewResponse(result), nil
	}
	if h.deps.ListSupervisionEpisodeIDs == nil || h.deps.ReadSupervisionEpisode == nil {
		result.Reason = "supervision_episode_reader_unavailable"
		return connect.NewResponse(result), nil
	}
	counts := runTreeIDCounts(tree)
	var walk func(*apiv1.RunTreeNode, string, bool)
	walk = func(node *apiv1.RunTreeNode, parentID string, valid bool) {
		if node == nil {
			return
		}
		actorID := node.GetRunId()
		actor := &activityv1.SupervisionHierarchyActor{
			ActorRunId: actorID, ParentRunId: parentID,
			ActorHomeReadState: "unknown",
		}
		result.Actors = append(result.Actors, actor)
		if actorID == "" {
			actor.Reason = "actor_run_id_missing"
		} else {
			lineageOK := valid && counts[actorID] == 1 && (node == tree.GetRoot() || node.GetParentRunId() == parentID)
			if !lineageOK {
				actor.Reason = "actor_lineage_missing_or_ambiguous"
			} else if _, parseErr := uuid.Parse(actorID); parseErr != nil || mustCanonicalUUID(actorID) != actorID {
				actor.Reason = "actor_run_id_not_canonical_uuid"
			} else {
				ids, listErr := h.deps.ListSupervisionEpisodeIDs(ctx, id, actorID)
				if listErr != nil {
					actor.Reason = "actor_supervision_home_missing_or_unreadable"
				} else {
					actor.ActorHomeReadState = "available"
					for _, episodeID := range ids {
						read, readErr := h.GetSupervisionEpisodeManagerEffortWindow(ctx, connect.NewRequest(&activityv1.GetSupervisionEpisodeManagerEffortWindowRequest{Id: id, Episode: episodeID, ActorRunId: actorID}))
						if readErr != nil || read == nil || read.Msg == nil {
							actor.ActorHomeReadState = "partial"
							actor.Reason = "supervision_episode_read_unavailable"
							continue
						}
						actor.Episodes = append(actor.Episodes, read.Msg)
						if read.Msg.GetTreeReadState() != activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_AVAILABLE {
							actor.ActorHomeReadState = "partial"
							if actor.Reason == "" {
								actor.Reason = "one_or_more_episode_effort_reads_unavailable"
							}
						}
					}
				}
			}
		}
		for _, child := range node.GetChildren() {
			if child == nil {
				continue
			}
			edgeOK := counts[node.GetRunId()] == 1 && counts[child.GetRunId()] == 1 && child.GetParentRunId() == node.GetRunId()
			walk(child, node.GetRunId(), valid && edgeOK)
		}
	}
	walk(tree.GetRoot(), "", true)
	return connect.NewResponse(result), nil
}

// GetManagedChildResult proves complete-tree membership and the exact direct-
// parent contract binding before asking Agent Manager for the child's result.
// It validates only report shape/identity; gate quality remains unknown until
// an independent Research Model receipt verifier checks submitted evidence.
func (h *handler) GetManagedChildResult(ctx context.Context, req *connect.Request[activityv1.GetManagedChildResultRequest]) (*connect.Response[activityv1.GetManagedChildResultResponse], error) {
	if req == nil || req.Msg == nil || req.Msg.GetCommissionId() == "" || req.Msg.GetChildRunId() == "" || req.Msg.GetContractId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("commission id, child run id and contract id are required"))
	}
	id := req.Msg.GetCommissionId()
	snap, err := h.snapshot(ctx, home.Options{})
	if err != nil {
		return nil, err
	}
	commission, err := snap.Find(id)
	if err != nil {
		return nil, h.fail("get managed child result", err)
	}
	response := &activityv1.GetManagedChildResultResponse{
		CommissionId: id, ChildRunId: req.Msg.GetChildRunId(), ContractId: req.Msg.GetContractId(),
		TreeReadState:     activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_NOT_ATTEMPTED,
		LineageState:      activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_UNKNOWN,
		BindingState:      activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_UNKNOWN,
		ResultState:       activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_UNKNOWN,
		GateEvidenceState: activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_UNKNOWN,
		ConformanceState:  activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_UNKNOWN,
		ObservedAt:        timestamppb.New(snap.Now),
	}
	bound := h.resolveCommissionRoot(ctx, commission)
	response.RootRunId = bound.RunID
	if bound.Reason != "" {
		response.TreeReadState = bound.ReadState
		response.Reasons = append(response.Reasons, bound.Reason)
		return connect.NewResponse(response), nil
	}
	if h.deps.RunTrees == nil {
		response.TreeReadState = activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_UNAVAILABLE
		response.Reasons = append(response.Reasons, "agent_manager_reader_unavailable")
		return connect.NewResponse(response), nil
	}
	tree := bound.Tree
	if tree == nil {
		tree, err = h.deps.RunTrees.GetRunTree(ctx, bound.RunID)
	}
	if err != nil || tree == nil || tree.GetRoot() == nil || tree.GetRoot().GetRunId() != bound.RunID {
		response.TreeReadState = activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_UNAVAILABLE
		response.Reasons = append(response.Reasons, "agent_manager_tree_unavailable_or_root_mismatch")
		return connect.NewResponse(response), nil
	}
	response.TreeReadState = activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_AVAILABLE
	receipt := childresult.InspectBinding(id, tree, req.Msg.GetChildRunId(), req.Msg.GetContractId())
	if receipt.LineageState != childresult.StateVerified || receipt.BindingState != childresult.StateVerified {
		return connect.NewResponse(childResultResponse(response, receipt)), nil
	}
	if h.deps.RunResults == nil {
		receipt.Reasons = append(receipt.Reasons, "agent_manager_exact_run_reader_unavailable")
		return connect.NewResponse(childResultResponse(response, receipt)), nil
	}
	run, readErr := h.deps.RunResults.GetRun(ctx, req.Msg.GetChildRunId())
	if readErr != nil {
		receipt.Reasons = append(receipt.Reasons, "agent_manager_exact_run_result_unavailable")
		return connect.NewResponse(childResultResponse(response, receipt)), nil
	}
	receipt = childresult.EvaluateRun(receipt, run)
	if receipt.ReportValid != nil && *receipt.ReportValid && receipt.ReportSchema == childresult.ReportSchema && len(receipt.SubmittedArtifacts) > 0 {
		if h.deps.RunArtifacts == nil {
			receipt = childresult.ApplyArtifactIntegrityVerifications(receipt, unknownArtifactVerifications(receipt.SubmittedArtifacts, "agent_manager_run_artifact_owner_unavailable"))
		} else {
			checks, verifyErr := h.deps.RunArtifacts.VerifyRunArtifacts(ctx, req.Msg.GetChildRunId(), receipt.SubmittedArtifacts)
			if verifyErr != nil {
				checks = unknownArtifactVerifications(receipt.SubmittedArtifacts, "agent_manager_run_artifact_verification_unavailable")
			} else if !artifactVerificationsMatchRequest(checks, receipt.SubmittedArtifacts) {
				checks = unknownArtifactVerifications(receipt.SubmittedArtifacts, "agent_manager_run_artifact_owner_returned_incomplete_or_ambiguous_results")
			}
			receipt = childresult.ApplyArtifactIntegrityVerifications(receipt, checks)
		}
	}
	if receipt.ReportValid != nil && *receipt.ReportValid && len(receipt.SubmittedGateReceipts) > 0 {
		refs := receipt.SubmittedGateReceipts
		var checks []childresult.GateReceiptVerification
		reason := "research_model_reach_receipt_owner_unavailable"
		if h.deps.ReachReceipts != nil {
			var verifyErr error
			checks, verifyErr = h.deps.ReachReceipts.VerifyChildReceipts(ctx, receipt.ContractSnapshot(), receipt.ContractRevisionSHA256, refs)
			if verifyErr == nil {
				reason = ""
			} else {
				reason = "research_model_reach_receipt_verification_unavailable"
			}
		}
		if reason != "" {
			checks = make([]childresult.GateReceiptVerification, 0, len(refs))
			for _, ref := range refs {
				checks = append(checks, childresult.GateReceiptVerification{CheckID: ref.CheckID, Target: ref.Target, Ref: ref.Ref, SHA256: ref.SHA256,
					State: childresult.StateUnknown, Reason: reason})
			}
		}
		receipt = childresult.ApplyGateReceiptVerifications(receipt, checks)
	}
	if receipt.ReportValid != nil && *receipt.ReportValid && receipt.ReportSchema == childresult.ReportSchema && len(receipt.SubmittedDimensions) > 0 {
		if h.deps.LandingDimensions == nil {
			receipt = childresult.ApplyDimensionEvidenceVerifications(receipt, unknownDimensionVerifications(receipt.SubmittedDimensions, "research_desk_landing_owner_unavailable"))
		} else {
			checks, verifyErr := h.deps.LandingDimensions.VerifyDimensions(ctx, receipt.CommissionID, req.Msg.GetChildRunId(), receipt.ContractSnapshot(), receipt.SubmittedDimensions, receipt.ArtifactVerifications)
			if verifyErr != nil {
				checks = unknownDimensionVerifications(receipt.SubmittedDimensions, "research_desk_landing_verification_unavailable")
			} else if !dimensionVerificationsMatchRequest(checks, receipt.SubmittedDimensions) {
				checks = unknownDimensionVerifications(receipt.SubmittedDimensions, "research_desk_landing_owner_returned_incomplete_or_ambiguous_results")
			}
			receipt = childresult.ApplyDimensionEvidenceVerifications(receipt, checks)
		}
	}
	return connect.NewResponse(childResultResponse(response, receipt)), nil
}

func unknownArtifactVerifications(refs []childresult.ArtifactRef, reason string) []childresult.ArtifactIntegrityVerification {
	checks := make([]childresult.ArtifactIntegrityVerification, 0, len(refs))
	for _, ref := range refs {
		checks = append(checks, childresult.ArtifactIntegrityVerification{Ref: ref.Ref, SHA256: ref.SHA256, State: childresult.StateUnknown, Reason: reason})
	}
	return checks
}

func unknownDimensionVerifications(refs []childresult.DimensionArtifactRef, reason string) []childresult.DimensionEvidenceVerification {
	checks := make([]childresult.DimensionEvidenceVerification, 0, len(refs))
	for _, ref := range refs {
		checks = append(checks, childresult.DimensionEvidenceVerification{DimensionID: ref.DimensionID, Ref: ref.Ref, SHA256: ref.SHA256, State: childresult.StateUnknown, Reason: reason})
	}
	return checks
}

func dimensionVerificationsMatchRequest(checks []childresult.DimensionEvidenceVerification, refs []childresult.DimensionArtifactRef) bool {
	if len(checks) != len(refs) {
		return false
	}
	want := make(map[childresult.DimensionArtifactRef]int, len(refs))
	for _, ref := range refs {
		want[ref]++
	}
	for _, check := range checks {
		key := childresult.DimensionArtifactRef{DimensionID: check.DimensionID, Ref: check.Ref, SHA256: check.SHA256}
		if want[key] != 1 || (check.State != childresult.StateVerified && check.State != childresult.StateInvalid && check.State != childresult.StateUnknown) ||
			(check.State != childresult.StateVerified && check.Reason == "") ||
			(check.State == childresult.StateVerified && check.LandingResult != "passed" && check.LandingResult != "failed") {
			return false
		}
		want[key] = 0
	}
	for _, count := range want {
		if count != 0 {
			return false
		}
	}
	return true
}

func artifactVerificationsMatchRequest(checks []childresult.ArtifactIntegrityVerification, refs []childresult.ArtifactRef) bool {
	if len(checks) != len(refs) {
		return false
	}
	counts := make(map[childresult.ArtifactRef]int, len(checks))
	for _, check := range checks {
		if check.State != childresult.StateVerified && check.State != childresult.StateInvalid && check.State != childresult.StateUnknown {
			return false
		}
		if check.State != childresult.StateVerified && check.Reason == "" {
			return false
		}
		if check.State == childresult.StateVerified && (check.ActualSHA256 != check.SHA256 || check.ContentSize < 0) {
			return false
		}
		counts[childresult.ArtifactRef{Ref: check.Ref, SHA256: check.SHA256}]++
	}
	for _, ref := range refs {
		if counts[ref] != 1 {
			return false
		}
	}
	return true
}

func childResultResponse(response *activityv1.GetManagedChildResultResponse, receipt childresult.Receipt) *activityv1.GetManagedChildResultResponse {
	response.ParentRunId = receipt.ParentRunID
	response.ContractRevisionSha256 = receipt.ContractRevisionSHA256
	response.LineageState = childEvidenceState(receipt.LineageState)
	response.BindingState = childEvidenceState(receipt.BindingState)
	response.ResultState = childEvidenceState(receipt.ResultState)
	response.GateEvidenceState = childEvidenceState(receipt.GateEvidenceState)
	response.ArtifactEvidenceState = childEvidenceState(receipt.ArtifactEvidenceState)
	response.ConformanceState = childEvidenceState(receipt.ConformanceState)
	response.ReportValid = receipt.ReportValid
	response.Reasons = append(response.Reasons, receipt.Reasons...)
	for _, pair := range receipt.SubmittedPairs {
		response.SubmittedPairs = append(response.SubmittedPairs, &activityv1.ChildResultGateTarget{CheckId: pair.CheckID, Target: pair.Target})
	}
	for _, artifact := range receipt.SubmittedArtifacts {
		response.SubmittedArtifacts = append(response.SubmittedArtifacts, &activityv1.ChildResultArtifactRef{Ref: artifact.Ref, Sha256: artifact.SHA256})
	}
	for _, dimension := range receipt.SubmittedDimensions {
		response.SubmittedDimensionArtifacts = append(response.SubmittedDimensionArtifacts, &activityv1.ChildResultDimensionArtifactRef{
			DimensionId: dimension.DimensionID, Ref: dimension.Ref, Sha256: dimension.SHA256,
		})
	}
	for _, gateReceipt := range receipt.SubmittedGateReceipts {
		response.SubmittedGateReceipts = append(response.SubmittedGateReceipts, &activityv1.ChildResultGateReceiptRef{
			CheckId: gateReceipt.CheckID, Target: gateReceipt.Target, Ref: gateReceipt.Ref, Sha256: gateReceipt.SHA256,
		})
	}
	for _, check := range receipt.GateReceiptChecks {
		verified := &activityv1.ChildResultGateReceiptVerification{
			CheckId: check.CheckID, Target: check.Target, Ref: check.Ref, Sha256: check.SHA256,
			State: childEvidenceState(check.State), Reason: check.Reason, Result: check.Result,
			MeasuredAt: check.MeasuredAt, ContractRevisionSha256: check.ContractRevisionSHA256,
		}
		if check.Value != nil {
			value := int32(*check.Value)
			verified.Value = &value
		}
		response.GateReceiptVerifications = append(response.GateReceiptVerifications, verified)
	}
	for _, check := range receipt.ArtifactVerifications {
		response.ArtifactVerifications = append(response.ArtifactVerifications, &activityv1.ChildResultArtifactVerification{
			Ref: check.Ref, Sha256: check.SHA256, State: childEvidenceState(check.State), Reason: check.Reason,
			ActualSha256: check.ActualSHA256, ContentSize: check.ContentSize,
		})
	}
	for _, check := range receipt.DimensionVerifications {
		response.DimensionEvidenceVerifications = append(response.DimensionEvidenceVerifications, &activityv1.ChildResultDimensionEvidenceVerification{
			DimensionId: check.DimensionID, Ref: check.Ref, Sha256: check.SHA256,
			State: childEvidenceState(check.State), Reason: check.Reason, LandingResult: check.LandingResult,
		})
	}
	return response
}

func childEvidenceState(state string) activityv1.ChildEvidenceState {
	switch state {
	case childresult.StateVerified:
		return activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_VERIFIED
	case childresult.StateInvalid:
		return activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_INVALID
	case childresult.StateAmbiguous:
		return activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_AMBIGUOUS
	case childresult.StateAvailable:
		return activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_AVAILABLE
	case childresult.StateFailed:
		return activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_FAILED
	default:
		return activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_UNKNOWN
	}
}

func runTreeIDCounts(tree *apiv1.RunTree) map[string]int {
	counts := make(map[string]int)
	var walk func(*apiv1.RunTreeNode)
	walk = func(node *apiv1.RunTreeNode) {
		if node == nil {
			return
		}
		if node.GetRunId() != "" {
			counts[node.GetRunId()]++
		}
		for _, child := range node.GetChildren() {
			walk(child)
		}
	}
	if tree != nil {
		walk(tree.GetRoot())
	}
	return counts
}

func mustCanonicalUUID(raw string) string {
	id, err := uuid.Parse(raw)
	if err != nil {
		return ""
	}
	return id.String()
}

// GetCommissionRunTreeEffortWindow resolves the same retained exact root as
// GetCommissionRunTree, then asks Agent Manager for its bounded effort read.
func (h *handler) GetCommissionRunTreeEffortWindow(ctx context.Context, req *connect.Request[activityv1.GetCommissionRunTreeEffortWindowRequest]) (*connect.Response[activityv1.GetCommissionRunTreeEffortWindowResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("request is required"))
	}
	if req.Msg.GetFrom() == nil || req.Msg.GetTo() == nil || req.Msg.GetFrom().CheckValid() != nil || req.Msg.GetTo().CheckValid() != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("from and to must be valid UTC timestamps"))
	}
	from, to := req.Msg.GetFrom().AsTime().UTC(), req.Msg.GetTo().AsTime().UTC()
	if !from.Before(to) || to.Sub(from) > 90*24*time.Hour {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("effort window must be positive and no longer than 90 days"))
	}
	id := req.Msg.GetId()
	snap, err := h.snapshot(ctx, home.Options{})
	if err != nil {
		return nil, err
	}
	commission, err := snap.Find(id)
	if err != nil {
		return nil, h.fail("get commission effort window", err)
	}
	result := &activityv1.GetCommissionRunTreeEffortWindowResponse{
		CommissionId: id, TreeReadState: activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_NOT_ATTEMPTED,
		ObservedAt: timestamppb.New(snap.Now), From: timestamppb.New(from), To: timestamppb.New(to),
	}
	bound := h.resolveCommissionRoot(ctx, commission)
	result.BindingState, result.CandidateCount = bound.State, bound.CandidateCount
	result.RootRunId, result.TreeReadState, result.Reason = bound.RunID, bound.ReadState, bound.Reason
	if bound.Reason != "" {
		return connect.NewResponse(result), nil
	}
	rootID := bound.RunID
	if h.deps.RunTrees == nil {
		result.TreeReadState = activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_UNAVAILABLE
		result.Reason = "agent_manager_reader_unavailable"
		return connect.NewResponse(result), nil
	}
	tree, readErr := h.deps.RunTrees.GetRunTreeEffortWindow(ctx, rootID, from, to)
	if readErr != nil || tree == nil || tree.GetRoot() == nil || tree.GetRoot().GetRunId() != rootID {
		result.TreeReadState = activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_UNAVAILABLE
		result.Reason = "agent_manager_tree_unavailable_or_root_mismatch"
		return connect.NewResponse(result), nil
	}
	result.Tree, result.TreeReadState = tree, activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_AVAILABLE
	return connect.NewResponse(result), nil
}

// GetSupervisionEpisodeManagerEffortWindow proves the requested actor's exact
// membership before opening its retained home, then reads only the episode's
// half-open effort interval.
func (h *handler) GetSupervisionEpisodeManagerEffortWindow(ctx context.Context, req *connect.Request[activityv1.GetSupervisionEpisodeManagerEffortWindowRequest]) (*connect.Response[activityv1.GetSupervisionEpisodeManagerEffortWindowResponse], error) {
	if req == nil || req.Msg == nil || req.Msg.GetId() == "" || req.Msg.GetEpisode() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("commission id and episode are required"))
	}
	snap, err := h.snapshot(ctx, home.Options{})
	if err != nil {
		return nil, err
	}
	commission, err := snap.Find(req.Msg.GetId())
	if err != nil {
		return nil, h.fail("get supervision episode effort", err)
	}
	result := &activityv1.GetSupervisionEpisodeManagerEffortWindowResponse{
		CommissionId: req.Msg.GetId(), Episode: req.Msg.GetEpisode(),
		TreeReadState:       activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_NOT_ATTEMPTED,
		SubjectBindingState: activityv1.SupervisionSubjectBindingState_SUPERVISION_SUBJECT_BINDING_STATE_UNKNOWN,
		ActorBindingState:   activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_UNKNOWN,
		ObservedAt:          timestamppb.New(snap.Now),
	}
	bound := h.resolveCommissionRoot(ctx, commission)
	result.BindingState, result.CandidateCount = bound.State, bound.CandidateCount
	result.TreeReadState, result.Reason = bound.ReadState, bound.Reason
	if bound.Reason != "" {
		return connect.NewResponse(result), nil
	}
	rootID := bound.RunID
	result.ManagerRunId = rootID
	if h.deps.RunTrees == nil {
		result.TreeReadState = activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_UNAVAILABLE
		result.Reason = "agent_manager_reader_unavailable"
		return connect.NewResponse(result), nil
	}
	actorID := req.Msg.GetActorRunId()
	if actorID != "" {
		parsed, parseErr := uuid.Parse(actorID)
		if parseErr != nil || parsed.String() != actorID {
			result.Reason = "episode_actor_run_id_not_canonical_uuid"
			return connect.NewResponse(result), nil
		}
	} else {
		// Empty selector preserves commission-root ledger reads for legacy rows.
		actorID = rootID
	}
	// Validate complete run-tree identity and unique lineage before reading an
	// actor home or requesting an effort window.
	var managerTree *apiv1.RunTree
	var readErr error
	if bound.Tree != nil {
		managerTree = bound.Tree
	} else {
		managerTree, readErr = h.deps.RunTrees.GetRunTree(ctx, rootID)
	}
	if readErr != nil || managerTree == nil || managerTree.GetRoot() == nil || managerTree.GetRoot().GetRunId() != rootID {
		result.TreeReadState = activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_UNAVAILABLE
		result.Reason = "agent_manager_tree_unavailable_or_root_mismatch"
		return connect.NewResponse(result), nil
	}
	result.TreeReadState = activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_AVAILABLE
	if managerTree.GetTruncated() {
		result.ActorBindingState = activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_TREE_TRUNCATED
		result.SubjectBindingState = activityv1.SupervisionSubjectBindingState_SUPERVISION_SUBJECT_BINDING_STATE_TREE_TRUNCATED
		result.Reason = "commission_tree_truncated_actor_lineage_unverified"
		return connect.NewResponse(result), nil
	}
	if actorID == rootID {
		if countRunTreeID(managerTree, rootID) != 1 {
			result.ActorBindingState = activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_AMBIGUOUS
			result.Reason = "episode_actor_lineage_unverified"
			return connect.NewResponse(result), nil
		}
		if req.Msg.GetActorRunId() != "" {
			result.ActorBindingState = activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_EXACT_MANAGED_RUN
		} else {
			result.ActorBindingState = activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_EXACT_COMMISSION_ROOT
		}
	} else {
		state := actorLineageState(managerTree, rootID, actorID)
		result.ActorBindingState = state
		if state != activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_EXACT_MANAGED_RUN {
			result.Reason = "episode_actor_lineage_unverified"
			return connect.NewResponse(result), nil
		}
	}
	if h.deps.ReadSupervisionEpisode == nil {
		result.TreeReadState = activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_UNAVAILABLE
		result.Reason = "supervision_episode_reader_unavailable"
		return connect.NewResponse(result), nil
	}
	selector := req.Msg.GetActorRunId()
	episode, episodeErr := h.deps.ReadSupervisionEpisode(ctx, commission.ID, selector, req.Msg.GetEpisode())
	if episodeErr != nil || episode.Episode != req.Msg.GetEpisode() {
		result.TreeReadState = activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_UNAVAILABLE
		result.Reason = "supervision_episode_missing_or_unreadable"
		return connect.NewResponse(result), nil
	}
	if selector != "" {
		if episode.ActorRunID != selector || episode.CommissionID != commission.ID {
			result.ActorBindingState = activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_UNKNOWN
			result.Reason = "episode_actor_or_commission_binding_mismatch"
			return connect.NewResponse(result), nil
		}
		if actorID == rootID && episode.ActorKind != "managed_run" {
			result.Reason = "episode_actor_binding_kind_mismatch"
			return connect.NewResponse(result), nil
		}
		if actorID != rootID && episode.ActorKind != "managed_run" {
			result.Reason = "episode_actor_binding_kind_mismatch"
			return connect.NewResponse(result), nil
		}
	} else {
		if episode.ActorRunID != "" && episode.ActorRunID != rootID {
			result.Reason = "episode_actor_binding_mismatch"
			return connect.NewResponse(result), nil
		}
		if episode.CommissionID != "" && episode.CommissionID != commission.ID {
			result.Reason = "episode_commission_binding_mismatch"
			return connect.NewResponse(result), nil
		}
		if episode.ActorRunID == "" && (episode.ActorKind == "managed_run" || episode.ActorKind == "unknown") {
			result.ActorBindingState = activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_UNKNOWN
			result.Reason = "episode_actor_identity_missing"
			return connect.NewResponse(result), nil
		}
	}
	if (episode.RuntimeBinding.State == "exact_managed_run" || episode.RuntimeBinding.State == "exact_native_thread") && episode.RuntimeBinding.CommissionID != commission.ID {
		result.BindingState = activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_UNAVAILABLE
		result.Reason = "episode_commission_binding_mismatch"
		return connect.NewResponse(result), nil
	}
	if dwell := episode.ModeDwell; dwell != nil {
		result.ModeDwell = &activityv1.SupervisionModeDwell{
			State: dwell.State, Goal: dwell.Goal, Mode: dwell.Mode,
			ElapsedSeconds: dwell.ElapsedSeconds, AllocationSeconds: dwell.AllocationSeconds,
			RemainingSeconds: dwell.RemainingSeconds, EpisodeCount: dwell.EpisodeCount,
			FallbackUsed: dwell.FallbackUsed, Overdue: dwell.Overdue,
			OverrunSeconds: dwell.OverrunSeconds, AllocationState: dwell.AllocationState, Reason: dwell.Reason,
		}
	} else {
		result.ModeDwell = &activityv1.SupervisionModeDwell{State: "unknown", AllocationState: "unknown", Reason: "cumulative_mode_dwell_unavailable"}
	}
	wantBinding := activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_EXACT_MANAGED_RUN
	if episode.RuntimeBinding.State == "exact_native_thread" {
		wantBinding = activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_EXACT_SESSION_THREAD
	}
	if bound.State != wantBinding {
		result.BindingState = activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_UNAVAILABLE
		result.Reason = "episode_launch_binding_mismatch"
		return connect.NewResponse(result), nil
	}
	switch episode.RuntimeBinding.State {
	case "exact_managed_run":
		if commission.Launch == nil || episode.RuntimeBinding.ManagedRunID == "" || commission.Launch.ManagedRunID != episode.RuntimeBinding.ManagedRunID {
			result.BindingState = activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_UNAVAILABLE
			result.Reason = "episode_launch_binding_mismatch"
			return connect.NewResponse(result), nil
		}
	case "exact_native_thread":
		if commission.Launch == nil || episode.RuntimeBinding.WebConsoleSessionID == "" || episode.RuntimeBinding.ThreadID == "" ||
			episode.RuntimeBinding.WebConsoleSessionID != commission.Launch.WebConsoleSessionID || episode.RuntimeBinding.ThreadID != commission.Launch.ThreadID {
			result.BindingState = activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_UNAVAILABLE
			result.Reason = "episode_launch_binding_mismatch"
			return connect.NewResponse(result), nil
		}
	default:
		result.BindingState = activityv1.CommissionRunBindingState_COMMISSION_RUN_BINDING_STATE_MISSING_SELECTOR
		result.Reason = "episode_runtime_binding_unknown"
		return connect.NewResponse(result), nil
	}
	result.Subject, result.Role, result.Mode, result.Status = episode.Subject, episode.Role, episode.Mode, episode.Status
	result.SubjectRunId, result.ActorRunId = episode.SubjectRunID, actorID
	result.ObservedAt = timestamppb.New(episode.CheckedAt)
	if episode.SubjectRunID == "" {
		result.SubjectBindingState = activityv1.SupervisionSubjectBindingState_SUPERVISION_SUBJECT_BINDING_STATE_UNKNOWN
	} else {
		result.SubjectBindingState = activityv1.SupervisionSubjectBindingState_SUPERVISION_SUBJECT_BINDING_STATE_NOT_READ
	}
	from := episode.StartedAt.UTC()
	to := episode.CheckedAt.UTC()
	if episode.EndedAt != nil {
		to = episode.EndedAt.UTC()
	}
	if from.IsZero() || to.IsZero() || !from.Before(to) || to.After(episode.CheckedAt) || to.Sub(from) > 90*24*time.Hour {
		result.TreeReadState = activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_UNAVAILABLE
		result.Reason = "episode_window_invalid_or_exceeds_90_days"
		return connect.NewResponse(result), nil
	}
	result.From, result.To = timestamppb.New(from), timestamppb.New(to)
	actorTree, readErr := h.deps.RunTrees.GetRunTreeEffortWindow(ctx, actorID, from, to)
	if readErr != nil || actorTree == nil || actorTree.GetRoot() == nil || actorTree.GetRoot().GetRunId() != actorID {
		result.TreeReadState = activityv1.CommissionRunTreeReadState_COMMISSION_RUN_TREE_READ_STATE_UNAVAILABLE
		result.Reason = "agent_manager_actor_tree_unavailable_or_root_mismatch"
		return connect.NewResponse(result), nil
	}
	if actorTree.GetTruncated() {
		result.ActorBindingState = activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_TREE_TRUNCATED
		result.SubjectBindingState = activityv1.SupervisionSubjectBindingState_SUPERVISION_SUBJECT_BINDING_STATE_TREE_TRUNCATED
		result.Reason = "actor_tree_truncated_direct_report_unverified"
		return connect.NewResponse(result), nil
	}
	result.Tree = actorTree
	if episode.SubjectRunID != "" {
		var matches []*apiv1.RunTreeNode
		if root := actorTree.GetRoot(); root != nil {
			for _, child := range root.GetChildren() {
				if child.GetRunId() == episode.SubjectRunID && child.GetParentRunId() == actorID {
					matches = append(matches, child)
				}
			}
		}
		switch {
		case countRunTreeID(actorTree, episode.SubjectRunID) > 1:
			result.SubjectBindingState = activityv1.SupervisionSubjectBindingState_SUPERVISION_SUBJECT_BINDING_STATE_AMBIGUOUS
		case len(matches) == 1:
			result.SubjectBindingState = activityv1.SupervisionSubjectBindingState_SUPERVISION_SUBJECT_BINDING_STATE_EXACT_DIRECT_CHILD
			result.SubjectNode = matches[0]
		case len(matches) == 0:
			if actorTree.GetTruncated() {
				result.SubjectBindingState = activityv1.SupervisionSubjectBindingState_SUPERVISION_SUBJECT_BINDING_STATE_TREE_TRUNCATED
			} else {
				result.SubjectBindingState = activityv1.SupervisionSubjectBindingState_SUPERVISION_SUBJECT_BINDING_STATE_NOT_DIRECT_CHILD
			}
		default:
			result.SubjectBindingState = activityv1.SupervisionSubjectBindingState_SUPERVISION_SUBJECT_BINDING_STATE_AMBIGUOUS
		}
	}
	return connect.NewResponse(result), nil
}

// actorLineageState proves unique membership through child links rooted at the
// commission run. Labels and the subject relation are deliberately irrelevant.
func actorLineageState(tree *apiv1.RunTree, rootID, actorID string) activityv1.SupervisionActorBindingState {
	if tree == nil || tree.GetRoot() == nil || tree.GetRoot().GetRunId() != rootID || tree.GetTruncated() {
		return activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_TREE_TRUNCATED
	}
	counts := make(map[string]int)
	var countIDs func(*apiv1.RunTreeNode)
	countIDs = func(node *apiv1.RunTreeNode) {
		if node == nil {
			return
		}
		if node.GetRunId() != "" {
			counts[node.GetRunId()]++
		}
		for _, child := range node.GetChildren() {
			countIDs(child)
		}
	}
	countIDs(tree.GetRoot())
	var matches []*apiv1.RunTreeNode
	var walk func(*apiv1.RunTreeNode, string, bool)
	walk = func(parent *apiv1.RunTreeNode, parentID string, lineageValid bool) {
		for _, child := range parent.GetChildren() {
			if child == nil {
				continue
			}
			edgeValid := child.GetParentRunId() == parentID && counts[parentID] == 1 && counts[child.GetRunId()] == 1
			if child.GetRunId() == actorID {
				if lineageValid && edgeValid {
					matches = append(matches, child)
				} else {
					matches = append(matches, nil)
				}
			}
			walk(child, child.GetRunId(), lineageValid && edgeValid)
		}
	}
	walk(tree.GetRoot(), rootID, true)
	switch len(matches) {
	case 0:
		return activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_NOT_IN_COMMISSION_TREE
	case 1:
		if matches[0] == nil {
			return activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_AMBIGUOUS
		}
		return activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_EXACT_MANAGED_RUN
	default:
		return activityv1.SupervisionActorBindingState_SUPERVISION_ACTOR_BINDING_STATE_AMBIGUOUS
	}
}

func countRunTreeID(tree *apiv1.RunTree, runID string) int {
	if tree == nil || tree.GetRoot() == nil || runID == "" {
		return 0
	}
	count := 0
	var walk func(*apiv1.RunTreeNode)
	walk = func(node *apiv1.RunTreeNode) {
		if node == nil {
			return
		}
		if node.GetRunId() == runID {
			count++
		}
		for _, child := range node.GetChildren() {
			walk(child)
		}
	}
	walk(tree.GetRoot())
	return count
}

func (h *handler) ListTopics(ctx context.Context, _ *connect.Request[activityv1.ListTopicsRequest]) (*connect.Response[activityv1.ListTopicsResponse], error) {
	snap, err := h.snapshot(ctx, home.Options{MissionCheck: true})
	if err != nil {
		return nil, err
	}
	resp := &activityv1.ListTopicsResponse{ObservedAt: wire.Timestamp(snap.Now)}
	resp.ResearchHome = snap.ResearchDir
	resp.HomeCapabilities = wire.Capabilities(snap.Capabilities)
	resp.HomeCapabilitiesEvidence = wire.Evidence(snap.Capabilities.Evidence)
	for _, t := range snap.Topics {
		check := &activityv1.MissionCheck{
			Mode: t.Check.Mode, Open: int32(t.Check.Open), Active: int32(t.Check.Active), Landed: int32(t.Check.Landed),
			Errors: t.Check.Errors, Warnings: t.Check.Warnings, Evidence: wire.Evidence(t.Check.Evidence),
		}
		check.Workstreams = wire.Workstreams(t.Check.Workstreams)
		resp.Topics = append(resp.Topics, &activityv1.TopicSummary{
			Topic:                t.Slug,
			Title:                wire.Text(t.Title),
			LastResearchWrite:    wire.ResearchWrite(t.LastResearchWrite),
			LastReview:           reviewTouch(t.LastReview),
			CommissionIds:        t.CommissionIDs,
			LiveCommissionIds:    t.Live,
			PausedCommissionIds:  t.Paused,
			LimitedCommissionIds: t.Limited,
			HaltedCommissionIds:  t.Halted,
			Aliases:              t.Aliases,
			Mission:              wire.File(t.Mission),
			MissionCheck:         check,
			Unreadable:           wire.EvidenceList(t.Unreadable),
			WorkspaceFiles: &activityv1.TopicWorkspaceFiles{
				CurrentView: &activityv1.TopicOptionalFile{
					File: wire.File(t.Documents.CurrentView.File), Evidence: wire.Evidence(t.Documents.CurrentView.Evidence),
				},
				Tools: &activityv1.TopicOptionalFile{
					File: wire.File(t.Documents.Tools.File), Evidence: wire.Evidence(t.Documents.Tools.Evidence),
				},
				FeedbackFiles:        wire.Files(t.Documents.FeedbackFiles),
				FeedbackEvidence:     wire.Evidence(t.Documents.FeedbackEvidence),
				FeedbackTruncated:    t.Documents.FeedbackTruncated,
				Capabilities:         wire.Capabilities(t.Documents.Capabilities),
				CapabilitiesEvidence: wire.Evidence(t.Documents.Capabilities.Evidence),
			},
		})
	}
	return connect.NewResponse(resp), nil
}

func (h *handler) GetChanges(ctx context.Context, req *connect.Request[activityv1.GetChangesRequest]) (*connect.Response[activityv1.GetChangesResponse], error) {
	if h.deps.Looks == nil {
		return nil, h.fail("changes", home.Cause(home.ErrRefused, errors.New("changes since the last look are not available in this instance")))
	}
	subject := home.LookCommission
	switch req.Msg.Subject {
	case activityv1.ChangeSubject_CHANGE_SUBJECT_COMMISSION:
	case activityv1.ChangeSubject_CHANGE_SUBJECT_TOPIC:
		subject = home.LookTopic
	default:
		return nil, h.fail("changes", home.Cause(home.ErrInvalid, errors.New("subject must be CHANGE_SUBJECT_COMMISSION or CHANGE_SUBJECT_TOPIC")))
	}
	snap, err := h.snapshot(ctx, home.Options{MissionCheck: true})
	if err != nil {
		return nil, err
	}
	var prev *home.Look
	var since time.Time
	if req.Msg.Since != nil {
		since = req.Msg.Since.AsTime()
	} else {
		var look home.Look
		found, err := h.deps.Looks.ReadState(home.LookName(subject, req.Msg.Id), &look)
		if err != nil {
			return nil, h.fail("read the last look", err)
		}
		if found {
			prev = &look
		}
	}
	changes, err := snap.Changes(prev, since, subject, req.Msg.Id)
	if err != nil {
		return nil, h.fail("changes", err)
	}
	resp := &activityv1.GetChangesResponse{
		Since: wire.Timestamp(changes.Since), Checkpoints: wire.Files(changes.Checkpoints), ShowcaseLines: changes.ShowcaseLines,
		Files: wire.Files(changes.Files), Truncated: changes.Truncated, Baseline: changes.Baseline,
		Unreadable: wire.EvidenceList(changes.Unreadable), BaselineKind: baselines[changes.BaselineKind],
		NotShown: changes.NotShown,
	}
	for _, l := range changes.Ledger {
		resp.Ledger = append(resp.Ledger, &activityv1.LedgerAddition{Path: l.Path, Text: l.Text, Truncated: l.Truncated, FromDatedHeadings: l.FromDatedHeadings})
	}
	for _, c := range changes.StatusChanges {
		resp.StatusChanges = append(resp.StatusChanges, &activityv1.StatusChange{Topic: c.Topic, Workstream: c.Workstream, Before: c.Before, After: c.After})
	}
	return connect.NewResponse(resp), nil
}

func summary(c *home.Commission) *activityv1.CommissionSummary {
	out := &activityv1.CommissionSummary{
		Id:              c.ID,
		Folder:          c.Dir,
		Title:           wire.Text(c.Title),
		State:           wire.State(c.State),
		StateRule:       c.StateRule,
		Flags:           c.Flags,
		Halt:            wire.Halt(c.Halt),
		StateEvidence:   wire.EvidenceList(c.StateEvidence),
		Stalled:         c.Stalled,
		TopicsEvidence:  wire.Evidence(c.TopicsEvidence),
		Started:         wire.Time(c.Started),
		AllowanceEnd:    wire.Time(c.AllowanceEnd),
		LastWrite:       wire.Time(c.LastWrite),
		Ended:           wire.Time(c.Ended),
		TouchedAfterEnd: wire.Time(c.TouchedAfterEnd),
		Claim:           wire.Text(c.Claim),
		LaunchedBy:      c.LaunchedBy(),
		EntryReading:    wire.EntryReading(c.EntryReading()),
	}
	if observed := c.ObservedManager; observed != nil {
		out.ObservedManager = &activityv1.ObservedManager{RunId: observed.RunID, SessionId: observed.SessionID}
	}
	if c.State == home.StateUnknown {
		out.NeverStarted = wire.NeverStarted(c.NeverStarted)
	}
	if s := c.HistoricalSettlement; s != nil {
		out.HistoricalSettlement = &activityv1.HistoricalSettlement{
			Status: s.Status, AsOf: wire.Timestamp(s.AsOf), RecordedAt: wire.Timestamp(s.RecordedAt),
			Reason: s.Reason, EvidencePaths: append([]string(nil), s.Evidence...), RecordedBy: s.RecordedBy,
		}
		if s.ActivityStart != nil {
			out.HistoricalSettlement.ActivityStart = wire.Timestamp(*s.ActivityStart)
			out.HistoricalSettlement.ActivityEnd = wire.Timestamp(*s.ActivityEnd)
		}
	}
	for _, ref := range c.Topics {
		out.Topics = append(out.Topics, &activityv1.TopicRef{Topic: ref.Topic, Basis: ref.Basis, Source: ref.Source})
	}
	if c.Session != nil {
		out.Session = match(c.Session)
	}
	return out
}

var baselines = map[home.BaselineKind]activityv1.Baseline{
	home.BaselineLook:    activityv1.Baseline_BASELINE_LOOK,
	home.BaselineAsked:   activityv1.Baseline_BASELINE_ASKED,
	home.BaselineLastDay: activityv1.Baseline_BASELINE_LAST_DAY,
}

func reviewTouch(r *home.ReviewTouch) *activityv1.ReviewTouch {
	if r == nil {
		return nil
	}
	return &activityv1.ReviewTouch{ReviewId: r.ReviewID, File: wire.File(&r.File)}
}

func match(m *home.Match) *activityv1.SessionMatch {
	kind := activityv1.MatchKind_MATCH_KIND_RELATED
	if m.Kind == home.MatchExact {
		kind = activityv1.MatchKind_MATCH_KIND_EXACT
	}
	return &activityv1.SessionMatch{
		Kind: kind, Basis: m.Basis, WebConsoleSessionId: m.SessionID, ThreadId: m.ThreadID,
		GoalStatus: m.GoalStatus, At: wire.Timestamp(m.At), Source: m.Source, WindowOpen: m.WindowOpen,
	}
}

func lenses(list []home.Lens) []*activityv1.Lens {
	out := make([]*activityv1.Lens, 0, len(list))
	for _, l := range list {
		out = append(out, &activityv1.Lens{Name: l.Name, Available: l.Available, Reason: l.Reason, Command: l.Command})
	}
	return out
}

// ceilingsEvidence names the limits.json the read sets were measured
// against, or why there were no ceilings.
func ceilingsEvidence(snap *home.Snapshot) *sharedv1.Evidence {
	if snap.Ceilings != nil {
		return wire.Evidence(home.From(snap.Ceilings.Source, snap.Now))
	}
	for _, lens := range snap.Lenses {
		if lens.Name == home.LimitsLens {
			return wire.Evidence(home.Unknown(lens.Reason))
		}
	}
	return wire.Evidence(home.Unknown("no ceilings source configured"))
}
