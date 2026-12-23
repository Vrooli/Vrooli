package supervision

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/goalhome"

	"github.com/google/uuid"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	eventpb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-events/v1/domain"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const goalHomeRef = "scenarios/device-control/docs/internal/goal"

// fakeSpend meters the runs it knows; any other run is unmetered.
type fakeSpend struct {
	weighted map[uuid.UUID]float64
	limit    int64
}

type countingEffortSpend struct{ weighted, runs, caps int }

func (s *countingEffortSpend) WeightedRunTokens(context.Context, uuid.UUID) (float64, bool, error) {
	s.weighted++
	return 1, true, nil
}

func (s *countingEffortSpend) RunTokens(context.Context, uuid.UUID) (int64, bool, error) {
	s.runs++
	return 1, true, nil
}

func (s *countingEffortSpend) TokenCapUsage(context.Context, uuid.UUID) (*float64, int64, string) {
	s.caps++
	return nil, 0, "report"
}

func (f fakeSpend) WeightedRunTokens(_ context.Context, id uuid.UUID) (float64, bool, error) {
	value, ok := f.weighted[id]
	return value, ok, nil
}

func (f fakeSpend) RunTokens(_ context.Context, id uuid.UUID) (int64, bool, error) {
	value, ok := f.weighted[id]
	return int64(value), ok, nil
}

func (f fakeSpend) TokenCapUsage(_ context.Context, id uuid.UUID) (*float64, int64, string) {
	if value, ok := f.weighted[id]; ok {
		return &value, f.limit, "report"
	}
	return nil, f.limit, "report"
}

// goalHomeTree copies the trimmed BAS v2 goal home under root/goalHomeRef,
// applying edits by file name.
func goalHomeTree(t *testing.T, root string, edits map[string]func(string) string) string {
	t.Helper()
	source, home := filepath.Join("..", "goalhome", "testdata", "v2-bas"), filepath.Join(root, filepath.FromSlash(goalHomeRef))
	err := filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		name, _ := filepath.Rel(source, path)
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(data)
		if edit := edits[name]; edit != nil {
			text = edit(text)
		}
		if err := os.MkdirAll(filepath.Join(home, filepath.Dir(name)), 0o755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(home, name), []byte(text), 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, edit := range edits {
		if _, err := os.Stat(filepath.Join(home, name)); os.IsNotExist(err) {
			if err := os.WriteFile(filepath.Join(home, name), []byte(edit("")), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	return home
}

// journeyGoal makes a tree's destination "journeys >= 24" at the given reading,
// chaining extra STATUS edits after it.
func journeyGoal(current string, status ...func(string) string) map[string]func(string) string {
	return map[string]func(string) string{
		goalhome.CharterFile: func(text string) string {
			return strings.Replace(text, "- Destination: runtime lines <= 205000", "- Destination: journeys >= 24", 1)
		},
		goalhome.StatusFile: func(text string) string {
			text = strings.Replace(text, "## Current: 253452 @ 2026-10-07", "## Current: "+current, 1)
			for _, edit := range status {
				text = edit(text)
			}
			return text
		},
	}
}

func replaceOnce(old, new string) func(string) string {
	return func(text string) string { return strings.Replace(text, old, new, 1) }
}

// writeGoalHome writes a minimal goal home of the given files under the project root.
func writeGoalHome(t *testing.T, root string, files map[string]string) {
	t.Helper()
	home := filepath.Join(root, filepath.FromSlash(goalHomeRef))
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(home, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// goalHomeBoardRow registers the goal home on an enrollment and reads its row.
func goalHomeBoardRow(t *testing.T, s *EffortService, c *fakeActionController) *pb.EffortBoardRow {
	t.Helper()
	ctx := context.Background()
	e := enrollmentFixture(t, s, c, domain.RunStatusRunning)
	e.DestinationRef = "path:" + goalHomeRef + "/GOAL.md"
	if _, err := s.ReconcileMetadata(ctx, &pb.ReconcileEffortMetadataRequest{Enrollment: e, ExpectedRevision: e.Revision, IdempotencyKey: "goal-home"}, EffortActor{ID: "owner", Operator: true}); err != nil {
		t.Fatal(err)
	}
	board, err := s.Board(ctx, &pb.GetEffortBoardRequest{EffortRef: e.EffortRef})
	if err != nil || len(board.Rows) != 1 {
		t.Fatalf("board: %v %v", board, err)
	}
	return board.Rows[0]
}

func TestEffortGoalHomeProjectsRegisteredHome(t *testing.T) {
	s, _, c := effortFixture(t)
	s.config.ProjectRoot = t.TempDir()
	measured, active := uuid.MustParse("a7240424-43e7-4d36-87f6-2b2e83d0c959"), uuid.New()
	goalHomeTree(t, s.config.ProjectRoot, journeyGoal("12 @ 2026-10-07",
		replaceOnce("(none; the operator answered BAS-FB-063 on 2026-10-06)", "- BAS-D-070 Close the goal or re-aim at quality?"),
		replaceOnce("- unit: E26  status: acceptance review (BAS-FB-064 gate amendment)  workers: e8c322ca-72e7-434c-9d37-1d2cf853961f", "- unit: E27  status: in-progress  workers: "+active.String()),
	))
	c.runs[measured] = &domain.Run{ID: measured, Status: domain.RunStatusComplete}
	c.runs[active] = &domain.Run{ID: active, Status: domain.RunStatusRunning}
	c.accounts = map[uuid.UUID]EffortRunAccounting{
		measured: {WeightedTokens: 640000, WeightedPresent: true, WeightedKnown: true},
		active:   {WeightedTokens: 120000, WeightedPresent: true, WeightedKnown: true, TokenCap: 1000000, TokenCapMode: "report"},
	}
	s.SetSpendReader(fakeSpend{weighted: map[uuid.UUID]float64{measured: 640000, active: 120000}, limit: 1000000})

	boardRow := goalHomeBoardRow(t, s, c)
	home := boardRow.GetGoalHome()
	if home == nil || home.State != "available" || home.Path != goalHomeRef {
		t.Fatalf("goal home not projected: %+v", home)
	}
	if home.DestinationMetric != "journeys" || home.DestinationOp != ">=" || home.GetDestinationTarget() != 24 || home.GetCurrentValue() != 12 {
		t.Fatalf("destination facts: %+v", home)
	}
	if home.ActiveUnit != "E27" || home.ActiveStatus != "in-progress" || len(home.ActiveWorkers) != 1 || home.ActiveWorkers[0] != active.String() {
		t.Fatalf("active epoch facts: %+v", home)
	}
	if home.LastAcceptedUnit != "E25" || home.LastAcceptedAt == nil {
		t.Fatalf("last acceptance: %+v", home)
	}
	// Local test-only enrollment: three deliberately stable, source-shaped
	// values are persisted through RecordCallerSignal and read back through the
	// same EffortService board projection. This proves the board path; it is not
	// a live Agent Manager enrollment or alarm claim.
	effortRef := boardRow.GetEnrollment().GetEffortRef()
	orchestratorID := boardRow.GetEnrollment().GetSubjects()[0].GetRunId()
	orchestratorUUID := uuid.MustParse(orchestratorID)
	c.runs[orchestratorUUID].WorkReferences = []*eventpb.WorkReference{effortReference(effortRef, "orchestrator")}
	for i := 0; i < 3; i++ {
		measurement := &pb.ResearchMeasurement{
			TopicId: "experiment-operations", WorkstreamIds: []string{"EO1"}, DimensionId: "computed-measures",
			Value: 1, Unit: "dimensions", TargetOp: ">=", TargetValue: 436,
			ObservedAt: timestamppb.New(time.Date(2026, 12, 22, 0, 40+i, 0, 0, time.UTC)),
			ProducerId: "research-desk.measurement-producer", ProducerRevision: "v1",
			SourceLocator:  "/home/matthalloran8/.vrooli/research/topics",
			SourceSha256:   "a9114bd22cda1f7db09a8c61c24d7b1db5cdd0f90d0917e7de1cf2a66922f127",
			IdempotencyKey: "computed-measures:test-stable-" + string(rune('0'+i)),
		}
		if _, err := s.RecordCallerSignal(context.Background(), &pb.RecordEffortSignalRequest{EffortRef: effortRef, Kind: SignalMeasurement, RunId: orchestratorID, Measurement: measurement}); err != nil {
			t.Fatal(err)
		}
	}
	board, err := s.Board(context.Background(), &pb.GetEffortBoardRequest{EffortRef: effortRef})
	if err != nil || len(board.GetRows()) != 1 {
		t.Fatalf("measurement board: %v %+v", err, board)
	}
	dimensions := board.GetRows()[0].GetGoalHome().GetResearchDimensions()
	if len(dimensions) != 1 || dimensions[0].GetTopicId() != "experiment-operations" || dimensions[0].GetCurrent() != 1 || dimensions[0].GetTarget() != 436 || dimensions[0].GetUnit() != "dimensions" || dimensions[0].GetTrend() != "flat" || dimensions[0].GetTriggerState() != "flatline" || dimensions[0].GetSourceSha256() != "a9114bd22cda1f7db09a8c61c24d7b1db5cdd0f90d0917e7de1cf2a66922f127" {
		t.Fatalf("typed dimension or stable-value alarm missing from board: %+v", dimensions)
	}
	if len(home.NeedsOperator) != 1 || !strings.Contains(home.NeedsOperator[0], "BAS-D-070") {
		t.Fatalf("needs operator: %q", home.NeedsOperator)
	}
	if home.OpenWorkarounds == nil || home.GetOpenWorkarounds() != 3 || len(home.OpenFeedbackIds) == 0 {
		t.Fatalf("workaround and feedback facts: %+v", home)
	}
	// Of the accepted E23-E25 only E25's worker is metered, so only E25 is measured.
	if home.AcceptedUnitsMeasured != 1 || home.GetWeightedTokensPerAcceptedUnit() != 640000 {
		t.Fatalf("spend per accepted epoch: measured=%d mean=%v", home.AcceptedUnitsMeasured, home.WeightedTokensPerAcceptedUnit)
	}
	if !strings.Contains(strings.Join(home.Limitations, "; "), "unmetered or unknown worker") {
		t.Fatalf("an unmeasured accepted epoch must be named: %q", home.Limitations)
	}
	var capped *pb.EffortCapUsage
	for _, usage := range home.CapUsage {
		if usage.RunId == active.String() {
			capped = usage
		}
	}
	if capped == nil || capped.Role != "worker" || capped.GetWeightedTokens() != 120000 || capped.GetCap() != 1000000 || capped.Mode != "report" {
		t.Fatalf("active worker cap usage: %+v", home.CapUsage)
	}
	if home.CanaryStatus != "unknown" {
		t.Fatalf("canary status = %q", home.CanaryStatus)
	}
}

func TestEffortBoardBatchFailureDoesNotFallBackToPerRunGoalHomeReads(t *testing.T) {
	s, repo, c := effortFixture(t)
	s.config.ProjectRoot = t.TempDir()
	measured, active := uuid.New(), uuid.New()
	goalHomeTree(t, s.config.ProjectRoot, journeyGoal("12 @ 2026-10-07",
		replaceOnce("- unit: E26  status: acceptance review (BAS-FB-064 gate amendment)  workers: e8c322ca-72e7-434c-9d37-1d2cf853961f", "- unit: E27  status: in-progress  workers: "+active.String()),
		replaceOnce("workers: a7240424-43e7-4d36-87f6-2b2e83d0c959", "workers: "+measured.String()),
	))
	c.runs[measured] = &domain.Run{ID: measured, Status: domain.RunStatusComplete}
	c.runs[active] = &domain.Run{ID: active, Status: domain.RunStatusRunning}
	c.batchErr, c.returnNilBatch = errors.New("batch unavailable"), true
	spend := &countingEffortSpend{}
	s.SetSpendReader(spend)
	e := &pb.EffortEnrollment{EffortRef: "effort:goal-home-batch-error", Revision: 1, DestinationRef: "path:" + goalHomeRef + "/GOAL.md"}
	if err := repo.SaveEffort(context.Background(), e, &pb.EffortBoardRow{}, 0, "seed-batch-error", "seed-batch-error"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Board(context.Background(), &pb.GetEffortBoardRequest{EffortRef: e.EffortRef}); err != nil {
		t.Fatal(err)
	}
	if c.boardBatchReads != 1 || c.getRunReads != 0 || spend.weighted != 0 || spend.runs != 0 || spend.caps != 0 {
		t.Fatalf("batch failure regressed to per-run reads: batch=%d get_run=%d weighted=%d tokens=%d caps=%d", c.boardBatchReads, c.getRunReads, spend.weighted, spend.runs, spend.caps)
	}
}

func TestEffortGoalHomeProjectsActiveEpochIndependentlyOfLatestAcceptance(t *testing.T) {
	s, _, c := effortFixture(t)
	s.config.ProjectRoot = t.TempDir()
	writeGoalHome(t, s.config.ProjectRoot, map[string]string{
		"CHARTER.md":  "# Goal\n\n- Destination: journeys >= 24\n",
		"STATUS.md":   "# Status\n\n## Current: 12 @ 2026-10-07\n\n## Active\n\n- unit: E1  status: active — D35 same-run correction continuation admitted  workers: 11111111-1111-4111-8111-111111111111\n\n## Handoff\n\nContinue the admitted work.\n",
		"FEEDBACK.md": "# Feedback\n\n## Resolved\n",
		"LOG.md":      "# Log\n\n## Accepted units\n\n- E3 | ACCEPTED 2026-10-18T10:03:08Z | gates=G1,G2,G3 | delivered\n",
	})
	facts := goalHomeBoardRow(t, s, c).GetGoalHome()
	if facts == nil || facts.ActiveUnit != "E1" || facts.ActiveStatus != "active — D35 same-run correction continuation admitted" {
		t.Fatalf("the explicit active epoch must remain visible beside a later accepted epoch: %+v", facts)
	}
	if facts.LastAcceptedUnit != "E3" || facts.LastAcceptedAt == nil {
		t.Fatalf("latest acceptance must be reported independently: %+v", facts)
	}
	if len(facts.ActiveWorkers) != 1 || facts.ActiveWorkers[0] != "11111111-1111-4111-8111-111111111111" {
		t.Fatalf("workers must come from the selected active epoch: %q", facts.ActiveWorkers)
	}
}

func TestEffortGoalHomeProjectsReopenedEpochDespiteStaleAcceptedStatus(t *testing.T) {
	s, _, c := effortFixture(t)
	s.config.ProjectRoot = t.TempDir()
	writeGoalHome(t, s.config.ProjectRoot, map[string]string{
		"CHARTER.md":  "# Goal\n\n- Destination: journeys >= 24\n",
		"STATUS.md":   "# Status\n\n## Current: 12 @ 2026-10-07\n\n## Handoff\n\nContinue the reopened work.\n",
		"FEEDBACK.md": "# Feedback\n\n## Resolved\n",
		"LOG.md":      "# Log\n\n## Accepted units\n\n- E3 | ACCEPTED 2026-10-18T10:03:08Z | gates=G1,G2,G3 | delivered\n\n## Reopened\n\n- E3 | 2026-10-18T10:10:00Z\n",
	})
	facts := goalHomeBoardRow(t, s, c).GetGoalHome()
	if facts == nil || facts.ActiveUnit != "E3" || facts.ActiveStatus != "accepted" {
		t.Fatalf("a later directive must reopen E3 even when its status text is stale: %+v", facts)
	}
	if facts.LastAcceptedUnit != "" || facts.LastAcceptedAt != nil {
		t.Fatalf("reopened E3 must not remain the latest accepted epoch: %+v", facts)
	}
	if len(facts.ActiveWorkers) != 0 {
		t.Fatalf("workers must come only from the selected reopened epoch: %q", facts.ActiveWorkers)
	}
}

func TestEffortGoalHomeNewestActiveEpochWinsReopenedTie(t *testing.T) {
	s, _, c := effortFixture(t)
	s.config.ProjectRoot = t.TempDir()
	writeGoalHome(t, s.config.ProjectRoot, map[string]string{
		"CHARTER.md":  "# Goal\n\n- Destination: journeys >= 24\n",
		"STATUS.md":   "# Status\n\n## Current: 12 @ 2026-10-07\n\n## Active\n\n- unit: E2  status: in-progress\n\n## Handoff\n\nContinue the current work.\n",
		"FEEDBACK.md": "# Feedback\n\n## Resolved\n",
		"LOG.md":      "# Log\n\n## Accepted units\n\n- E1 | ACCEPTED 2026-10-18T10:03:08Z | gates=G1,G2,G3 | delivered\n\n## Reopened\n\n- E1 | 2026-10-18T10:10:00Z\n",
	})
	facts := goalHomeBoardRow(t, s, c).GetGoalHome()
	if facts == nil || facts.ActiveUnit != "E2" || facts.ActiveStatus != "in-progress" {
		t.Fatalf("newer explicitly active E2 must win the shared active-priority tie: %+v", facts)
	}
	if facts.LastAcceptedUnit != "" {
		t.Fatalf("reopened E1 must not be reported as accepted: %+v", facts)
	}
}

func TestEffortGoalHomeLeavesProseWorkersUnknown(t *testing.T) {
	s, _, c := effortFixture(t)
	s.config.ProjectRoot = t.TempDir()
	goalHomeTree(t, s.config.ProjectRoot, map[string]func(string) string{
		goalhome.StatusFile: replaceOnce("workers: e8c322ca-72e7-434c-9d37-1d2cf853961f\n", "workers: attempt 1 task 8e9bda82-a42e-4bbe-aec8-9ac0a6957122 / run 7e762c65-72ee-413c-b051-e498d384baaa\n"),
	})

	home := goalHomeBoardRow(t, s, c).GetGoalHome()
	if home == nil || home.ActiveUnit != "E26" || len(home.ActiveWorkers) != 0 {
		t.Fatalf("prose must not become active workers: %+v", home)
	}
	if !strings.Contains(strings.Join(home.Limitations, "; "), "Workers field is not a well-formed UUID list") {
		t.Fatalf("malformed worker field must remain an explicit limitation: %q", home.Limitations)
	}
}

func TestEffortGoalHomeMissingFactsReadUnknownNotZero(t *testing.T) {
	s, _, c := effortFixture(t)
	s.config.ProjectRoot = t.TempDir()
	home := filepath.Join(s.config.ProjectRoot, filepath.FromSlash(goalHomeRef))
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "STATUS.md"), []byte("# Queue\n\n## Needs operator\n\n(none)\n\n## Handoff\n\nStart E1.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	facts := goalHomeBoardRow(t, s, c).GetGoalHome()
	if facts == nil || facts.State != "partial" {
		t.Fatalf("goal home: %+v", facts)
	}
	if facts.DestinationTarget != nil || facts.CurrentValue != nil || facts.OpenWorkarounds != nil || facts.WeightedTokensPerAcceptedUnit != nil || facts.LastAcceptedUnit != "" {
		t.Fatalf("missing facts must stay unknown, not zero: %+v", facts)
	}
	limitations := strings.Join(facts.Limitations, "; ")
	for _, want := range []string{"CHARTER.md is missing", "LOG.md is missing", "destination unknown", "epoch-derived spend and cap facts are unknown"} {
		if !strings.Contains(limitations, want) {
			t.Fatalf("limitations omit %q: %s", want, limitations)
		}
	}
}

func TestEffortGoalHomeRefusesSymlinkedHome(t *testing.T) {
	s, _, c := effortFixture(t)
	s.config.ProjectRoot = t.TempDir()
	outside := t.TempDir()
	goalHomeTree(t, outside, nil)
	link := filepath.Join(s.config.ProjectRoot, filepath.FromSlash(goalHomeRef))
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, filepath.FromSlash(goalHomeRef)), link); err != nil {
		t.Fatal(err)
	}
	facts := goalHomeBoardRow(t, s, c).GetGoalHome()
	if facts == nil || facts.State != "unavailable" || facts.ActiveUnit != "" || len(facts.NeedsOperator) != 0 {
		t.Fatalf("a symlinked goal home must read unavailable: %+v", facts)
	}
}

func TestEffortGoalHomeSharesDefaultFileCapAndHonorsConfiguredOverride(t *testing.T) {
	root := t.TempDir()
	epoch := "# E99\n\n- Status: in-progress\n\n## Slice log\n" + strings.Repeat("x\n", goalhome.DefaultBoardFileBytes/2+2)
	home := goalHomeTree(t, root, journeyGoal("12 @ 2026-10-20", replaceOnce("(none; the operator answered BAS-FB-063 on 2026-10-06)", "- Review the current handoff")))

	logPath := filepath.Join(home, goalhome.LogFile)
	logBytes, _ := os.ReadFile(logPath)
	logBytes = append(logBytes, []byte("\n"+epoch)...)
	if err := os.WriteFile(logPath, logBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	defaultService, _, defaultController := effortFixture(t)
	defaultService.config.ProjectRoot = root
	if defaultService.config.FileBytes != int64(goalhome.DefaultBoardFileBytes) {
		t.Fatalf("board default cap = %d, want shared default %d", defaultService.config.FileBytes, goalhome.DefaultBoardFileBytes)
	}
	defaultFacts := goalHomeBoardRow(t, defaultService, defaultController).GetGoalHome()
	if defaultFacts == nil || defaultFacts.State != "partial" {
		t.Fatalf("an oversized epoch should preserve a partial bounded projection: %+v", defaultFacts)
	}
	if defaultFacts.DestinationMetric != "journeys" || defaultFacts.CurrentValue == nil || len(defaultFacts.NeedsOperator) == 0 {
		t.Fatalf("bounded GOAL and QUEUE facts should remain visible: %+v", defaultFacts)
	}
	if defaultFacts.ActiveUnit != "" || defaultFacts.LastAcceptedUnit != "" || defaultFacts.WeightedTokensPerAcceptedUnit != nil || len(defaultFacts.CapUsage) != 0 {
		t.Fatalf("incomplete epoch evidence must not project epoch-derived claims: %+v", defaultFacts)
	}
	if !strings.Contains(strings.Join(defaultFacts.Limitations, "\n"), "LOG.md") || !strings.Contains(strings.Join(defaultFacts.Limitations, "\n"), "review before acceptance") {
		t.Fatalf("partial projection must identify the unknown epoch and require review: %+v", defaultFacts.Limitations)
	}
	board, err := defaultService.Board(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(board.Rows) != 1 || board.Rows[0].NextAction != "review goal-home evidence" || !board.Partial {
		t.Fatalf("an otherwise quiet row must direct review of incomplete epoch evidence: %+v", board.Rows)
	}
	orchestrator := enrollmentFixture(t, defaultService, defaultController, domain.RunStatusRunning)
	orchestrator.DestinationRef = "path:" + goalHomeRef + "/GOAL.md"
	if _, err := defaultService.ReconcileMetadata(context.Background(), &pb.ReconcileEffortMetadataRequest{
		Enrollment: orchestrator, ExpectedRevision: orchestrator.Revision, IdempotencyKey: "goal-home-partial-orchestrator",
	}, EffortActor{ID: "owner", Operator: true}); err != nil {
		t.Fatal(err)
	}
	partialRun := &domain.Run{WorkReferences: []*eventpb.WorkReference{{
		Kind: "effort", Id: orchestrator.EffortRef, Relationship: "orchestrator", Verified: true,
		Visibility: eventpb.WorkReferenceVisibility_WORK_REFERENCE_VISIBILITY_PUBLIC,
		State:      eventpb.WorkReferenceState_WORK_REFERENCE_STATE_ACTIVE,
	}}}
	partialHome, _, found, err := defaultService.GoalHomeForOrchestrator(context.Background(), partialRun)
	if err == nil || !found || partialHome != nil {
		t.Fatalf("orchestrator policy reader must fail closed on cached partial epoch evidence: home=%+v found=%t err=%v", partialHome, found, err)
	}
	rootHandle, err := openSafeRoot(filepath.Join(root, filepath.FromSlash(goalHomeRef)))
	if err != nil {
		t.Fatal(err)
	}
	_, strictErr := goalhome.LoadV2(safeGoalHomeFS{root: rootHandle, limit: defaultService.config.FileBytes})
	rootHandle.Close()
	if strictErr == nil {
		t.Fatal("strict goal-home loading must still reject the oversized epoch")
	}

	defaultService.config.FileBytes = int64(len(logBytes) + 1)
	defaultService.goalHomes.mu.Lock()
	delete(defaultService.goalHomes.homes, goalHomeRef)
	defaultService.goalHomes.mu.Unlock()
	customBoard, err := defaultService.Board(context.Background(), nil)
	if err != nil || len(customBoard.Rows) < 1 {
		t.Fatalf("board with configured larger cap: %v %+v", err, customBoard)
	}
	var customFacts *pb.EffortGoalHome
	for _, row := range customBoard.Rows {
		if row.GetGoalHome() != nil && row.GetGoalHome().GetPath() == goalHomeRef {
			customFacts = row.GetGoalHome()
			break
		}
	}
	if customFacts == nil || customFacts.State != "available" || customFacts.ActiveUnit != "E26" {
		t.Fatalf("a configured larger safe-read cap must remain authoritative and preserve typed epoch parsing: %+v", customFacts)
	}
}

func TestEffortGoalHomePartialProjectionDoesNotFollowEpochSymlinks(t *testing.T) {
	s, _, c := effortFixture(t)
	s.config.ProjectRoot = t.TempDir()
	home := goalHomeTree(t, s.config.ProjectRoot, journeyGoal("12 @ 2026-10-20"))
	epoch := filepath.Join(home, goalhome.LogFile)
	if err := os.Remove(epoch); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "E25.md")
	if err := os.WriteFile(outside, []byte("# E25\n\n- Status: accepted\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, epoch); err != nil {
		t.Fatal(err)
	}
	facts := goalHomeBoardRow(t, s, c).GetGoalHome()
	if facts == nil || facts.State != "partial" || facts.DestinationMetric == "" || facts.LastAcceptedUnit != "" {
		t.Fatalf("a symlinked epoch must remain unread and leave only known root facts visible: %+v", facts)
	}
	if !strings.Contains(strings.Join(facts.Limitations, "\n"), "LOG.md") {
		t.Fatalf("the unsafe epoch must be named as incomplete: %+v", facts.Limitations)
	}
}

func TestGoalHomeDestinationAcceptsOnlyRepoRelativeGoalFiles(t *testing.T) {
	for raw, want := range map[string]string{
		"path:" + goalHomeRef + "/GOAL.md":          goalHomeRef,
		"path:" + goalHomeRef + "/GOAL.md#frontier": goalHomeRef,
		"path:" + goalHomeRef + "/CHARTER.md":       goalHomeRef,
		"path:" + goalHomeRef + "/QUEUE.md":         "",
		"path:/etc/GOAL.md":                         "",
		"path:../outside/GOAL.md":                   "",
		"doc:target":                                "",
	} {
		got, ok := goalHomeDestination(raw)
		if got != want || ok != (want != "") {
			t.Fatalf("%s: got %q %v, want %q", raw, got, ok, want)
		}
	}
}

// copyTree copies every file under source into dest, preserving relative paths.
func copyTree(t *testing.T, source, dest string) {
	t.Helper()
	err := filepath.WalkDir(source, func(p string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(source, p)
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Join(dest, filepath.Dir(rel)), 0o755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dest, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestEffortGoalHomeReadsPhase2FormatThroughSniff registers a Phase-2 home
// (CHARTER/STATUS/LOG/FEEDBACK) and asserts the board reads its load-bearing
// facts through the v2 sniff, including the new budget_seconds and scoreboard.
func TestEffortGoalHomeReadsPhase2FormatThroughSniff(t *testing.T) {
	s, _, c := effortFixture(t)
	s.config.ProjectRoot = t.TempDir()
	copyTree(t, filepath.Join("..", "goalhome", "testdata", "v2-bas"), filepath.Join(s.config.ProjectRoot, filepath.FromSlash(goalHomeRef)))

	owner := uuid.MustParse("e8c322ca-72e7-434c-9d37-1d2cf853961f")    // STATUS ## Active worker + export surface owner
	measured := uuid.MustParse("a7240424-43e7-4d36-87f6-2b2e83d0c959") // LOG E25's sole metered worker
	c.runs[owner] = &domain.Run{ID: owner, Status: domain.RunStatusRunning}
	c.runs[measured] = &domain.Run{ID: measured, Status: domain.RunStatusComplete}
	c.accounts = map[uuid.UUID]EffortRunAccounting{
		owner:    {WeightedTokens: 120000, WeightedPresent: true, WeightedKnown: true, TokenCap: 1000000, TokenCapMode: "report"},
		measured: {WeightedTokens: 640000, WeightedPresent: true, WeightedKnown: true},
	}
	s.SetSpendReader(fakeSpend{weighted: map[uuid.UUID]float64{owner: 120000, measured: 640000}, limit: 1000000})

	facts := goalHomeBoardRow(t, s, c).GetGoalHome()
	if facts == nil || facts.State != "available" || facts.Path != goalHomeRef {
		t.Fatalf("v2 home not projected through the sniff: %+v", facts)
	}
	// CHARTER: destination + budget.
	if facts.DestinationMetric != "runtime lines" || facts.DestinationOp != "<=" || facts.GetDestinationTarget() != 205000 {
		t.Fatalf("destination from CHARTER: %+v", facts)
	}
	if facts.BudgetSeconds != 72*3600 {
		t.Fatalf("budget_seconds from CHARTER '- Budget: 72h': got %d", facts.BudgetSeconds)
	}
	// STATUS: current + scoreboard + active.
	if facts.GetCurrentValue() != 253452 {
		t.Fatalf("current from STATUS: %v", facts.GetCurrentValue())
	}
	if len(facts.SurfaceScoreboard) != 3 {
		t.Fatalf("scoreboard rows from STATUS: %+v", facts.SurfaceScoreboard)
	}
	if first := facts.SurfaceScoreboard[0]; first.Surface != "Workflow codec" || first.State != "accepted" || first.OwnerRun != "" {
		t.Fatalf("accepted surface row (owner '-' means none): %+v", first)
	}
	if export := facts.SurfaceScoreboard[2]; export.Surface != "Export replay" || export.State != "rough" || export.OwnerRun != owner.String() {
		t.Fatalf("export surface row: %+v", export)
	}
	if len(facts.ActiveWorkers) != 1 || facts.ActiveWorkers[0] != owner.String() || facts.ActiveStatus == "" {
		t.Fatalf("active unit from STATUS ## Active: %+v", facts)
	}
	// LOG: accepted units drive last-accepted + spend. Only E25's worker is metered.
	if facts.LastAcceptedAt == nil {
		t.Fatalf("last accepted from LOG ## Accepted units: %+v", facts)
	}
	if facts.AcceptedUnitsMeasured != 1 || facts.GetWeightedTokensPerAcceptedUnit() != 640000 {
		t.Fatalf("spend from LOG: measured=%d mean=%v", facts.AcceptedUnitsMeasured, facts.GetWeightedTokensPerAcceptedUnit())
	}
}

func TestEffortGoalHomeWithoutCurrentFilesReadsUnknown(t *testing.T) {
	s, _, c := effortFixture(t)
	s.config.ProjectRoot = t.TempDir()
	home := goalHomeTree(t, s.config.ProjectRoot, nil)
	for _, name := range []string{goalhome.CharterFile, goalhome.StatusFile, goalhome.LogFile} {
		if err := os.Remove(filepath.Join(home, name)); err != nil {
			t.Fatal(err)
		}
	}
	facts := goalHomeBoardRow(t, s, c).GetGoalHome()
	if facts == nil || facts.State != "partial" || facts.DestinationTarget != nil || facts.ActiveUnit != "" || facts.LastAcceptedUnit != "" {
		t.Fatalf("a home without CHARTER/STATUS/LOG must stay unknown: %+v", facts)
	}
}

func TestOrchestratorParkReadsSteeringFreshAfterBoardCache(t *testing.T) {
	s, _, _, controller := decisionFixture(t)
	s.config.ProjectRoot = t.TempDir()
	homeDir := goalHomeTree(t, s.config.ProjectRoot, nil)
	s.config.Interval = time.Hour
	if _, err := s.readGoalHome(goalHomeRef); err != nil {
		t.Fatal(err)
	}
	var run *domain.Run
	for _, candidate := range controller.runs {
		if len(candidate.WorkReferences) > 0 {
			run = candidate
			break
		}
	}
	if run == nil {
		t.Fatal("fixture has no enrolled orchestrator")
	}
	feedbackPath := filepath.Join(homeDir, goalhome.FeedbackFile)
	feedback := []byte("# Feedback\n\n## Open directives\n\n### FRESH-POLICY — updated scope (2026-10-25, supervisor)\n\nStatus: open. Use the revised product target.\n")
	if err := os.WriteFile(feedbackPath, feedback, 0o600); err != nil {
		t.Fatal(err)
	}
	home, _, applies, err := s.GoalHomeForOrchestrator(t.Context(), run)
	if err != nil || !applies {
		t.Fatalf("fresh read: applies=%t err=%v", applies, err)
	}
	if d := goalhome.DecideFeedbackPark(home); d.Allowed || !strings.Contains(d.Reason, "FRESH-POLICY") {
		t.Fatalf("cached board hid new steering: %+v", d)
	}
	statusPath := filepath.Join(homeDir, goalhome.StatusFile)
	status, err := os.ReadFile(statusPath)
	if err != nil {
		t.Fatal(err)
	}
	status = []byte(strings.Replace(string(status), "## Handoff", "## Handoff\n\nFRESH-POLICY: amended owned scope and continued product implementation.", 1))
	if err := os.WriteFile(statusPath, status, 0o600); err != nil {
		t.Fatal(err)
	}
	home, _, _, err = s.GoalHomeForOrchestrator(t.Context(), run)
	if err != nil {
		t.Fatal(err)
	}
	if d := goalhome.DecideFeedbackPark(home); !d.Allowed {
		t.Fatalf("cached board hid fresh acknowledgement: %+v", d)
	}
	if err := os.Remove(feedbackPath); err != nil {
		t.Fatal(err)
	}
	if _, _, applies, err := s.GoalHomeForOrchestrator(t.Context(), run); !applies || err == nil || !strings.Contains(err.Error(), goalhome.FeedbackFile) {
		t.Fatalf("missing steering file became empty policy: applies=%t err=%v", applies, err)
	}
}

func TestEffortGoalHomeCapturesOnlyUnambiguousHandoff(t *testing.T) {
	s, _, _ := effortFixture(t)
	for _, tc := range []struct {
		name     string
		handoffs []goalhome.HandoffSection
		want     string
	}{
		{"single", []goalhome.HandoffSection{{Body: "A tested partial result.\n\nThirty-one visual states and current-source validation remain open."}}, "Thirty-one visual states"},
		{"missing", nil, ""},
		{"ambiguous", []goalhome.HandoffSection{{Body: "First"}, {Body: "Second"}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := &pb.EffortGoalHome{}
			s.goalHomeFileFacts(out, &goalhome.Home{Queue: goalhome.Queue{Handoffs: tc.handoffs}})
			if tc.want != "" {
				if !strings.Contains(out.Handoff, tc.want) || !strings.Contains(out.Handoff, "\n\n") {
					t.Fatalf("handoff narrative or paragraphs lost: %q", out.Handoff)
				}
			} else if out.Handoff != "" || !strings.Contains(strings.Join(out.Limitations, " "), "remaining-work narrative is unknown") {
				t.Fatalf("unavailable handoff was guessed: %+v", out)
			}
		})
	}
}
