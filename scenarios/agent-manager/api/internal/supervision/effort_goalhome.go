package supervision

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/goalhome"

	"github.com/google/uuid"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Goal-home board facts (DL-9). An enrollment registers a goal home with
// destination_ref "path:<repo-relative goal home>/GOAL.md". The board reads
// it through no-symlink, size-bounded reads under the project root and shows
// the facts as a typed EffortGoalHome. A fact that cannot be read is absent
// (unknown), never zero.
const (
	goalHomeAcceptedMeasured  = 5
	goalHomeNeedsOperatorMax  = 8
	goalHomeItemBytes         = 512
	goalHomeHandoffCodePoints = 4_000
	goalHomeCanaryUnknown     = "unknown"
)

// EffortSpendReader reads weighted-token facts from the run owner. Weighted
// tokens are non-cache tokens times the model tier weight, the weighting the
// token caps use.
type EffortSpendReader interface {
	// WeightedRunTokens returns a run's weighted tokens; known is false when
	// its usage is not authoritatively metered.
	WeightedRunTokens(ctx context.Context, runID uuid.UUID) (weighted float64, known bool, err error)
	// RunTokens returns a run's token total from the owner's one usage
	// account; known is false when its usage is not authoritatively metered.
	RunTokens(ctx context.Context, runID uuid.UUID) (tokens int64, known bool, err error)
	// TokenCapUsage returns an active run's weighted usage (nil when unknown),
	// its cap (0 for none) and the cap mode (off, report or enforce).
	TokenCapUsage(ctx context.Context, runID uuid.UUID) (weighted *float64, limit int64, mode string)
}

// SetSpendReader installs the weighted-token reader for goal-home spend and
// cap facts. Without one those facts read unknown.
func (s *EffortService) SetSpendReader(r EffortSpendReader) { s.spend = r }

// goalHomeCache keeps parsed goal homes and terminal runs' weighted spend
// between scan intervals.
type goalHomeCache struct {
	mu    sync.Mutex
	homes map[string]cachedGoalHome
	spent map[uuid.UUID]float64
}

type cachedGoalHome struct {
	at   time.Time
	home *goalhome.Home
	err  error
}

// goalHomeDestination reads an enrollment destination of the form
// "path:<repo-relative goal home>/GOAL.md" (v1) or ".../CHARTER.md" (Phase-2
// v2; DL-9 registration) and returns the goal-home directory. Both sentinels
// name the same directory; the reader sniffs the file set inside it.
func goalHomeDestination(destination string) (string, bool) {
	ref, ok := strings.CutPrefix(strings.TrimSpace(destination), "path:")
	if !ok {
		return "", false
	}
	ref, _, _ = strings.Cut(ref, "#")
	if base := path.Base(ref); base != goalhome.GoalFile && base != goalhome.CharterFile {
		return "", false
	}
	home, err := NormalizeGoalHome(path.Dir(ref))
	return home, err == nil
}

// safeGoalHomeFS serves goal-home reads through safeRead: no symlinks, no
// escape from the goal home, and a byte cap per file.
type safeGoalHomeFS struct {
	root  *os.Root
	limit int64
}

func (f safeGoalHomeFS) Open(name string) (fs.File, error) {
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
}

func (f safeGoalHomeFS) ReadFile(name string) ([]byte, error) {
	return safeRead(f.root, name, f.limit)
}

func (f safeGoalHomeFS) ReadDir(name string) ([]fs.DirEntry, error) {
	dir, err := safeChildRoot(f.root, name)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	handle, err := dir.Open(".")
	if err != nil {
		return nil, err
	}
	defer handle.Close()
	entries, err := handle.ReadDir(-1)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	return entries, err
}

// readGoalHome parses a goal home under the project root, cached for one scan
// interval.
func (s *EffortService) readGoalHome(home string) (*goalhome.Home, error) {
	now := s.now()
	s.goalHomes.mu.Lock()
	cached, ok := s.goalHomes.homes[home]
	s.goalHomes.mu.Unlock()
	if ok && now.Sub(cached.at) < s.config.Interval {
		return cached.home, cached.err
	}
	parsed, err := s.loadGoalHome(home)
	s.goalHomes.mu.Lock()
	if s.goalHomes.homes == nil {
		s.goalHomes.homes = map[string]cachedGoalHome{}
	}
	s.goalHomes.homes[home] = cachedGoalHome{at: now, home: parsed, err: err}
	s.goalHomes.mu.Unlock()
	return parsed, err
}

func (s *EffortService) loadGoalHome(home string) (*goalhome.Home, error) {
	if strings.TrimSpace(s.config.ProjectRoot) == "" {
		return nil, errors.New("project root is not configured")
	}
	root, err := openSafeRoot(s.config.ProjectRoot)
	if err != nil {
		return nil, fmt.Errorf("project root: %w", err)
	}
	defer root.Close()
	at := root
	for _, part := range strings.Split(filepath.FromSlash(home), string(filepath.Separator)) {
		next, err := safeChildRoot(at, part)
		if at != root {
			at.Close()
		}
		if err != nil {
			return nil, fmt.Errorf("goal home %s: %w", home, err)
		}
		at = next
	}
	defer at.Close()
	return goalhome.LoadBoardProjectionV2(safeGoalHomeFS{root: at, limit: s.config.FileBytes})
}

// GoalHomeForOrchestrator returns the goal home of the enrolled effort the run
// holds as orchestrator, and false when it holds none with a goal home.
func (s *EffortService) GoalHomeForOrchestrator(ctx context.Context, run *domain.Run) (*goalhome.Home, string, bool, error) {
	if run == nil {
		return nil, "", false, nil
	}
	for _, work := range run.WorkReferences {
		if !publicActiveEffortReference(work) || work.GetRelationship() != "orchestrator" {
			continue
		}
		e, _, err := s.repo.GetEffort(ctx, work.GetId())
		if errors.Is(err, ErrNotFound) || (err == nil && (e == nil || e.Withdrawn)) {
			continue
		}
		if err != nil {
			return nil, "", false, err
		}
		dir, ok := goalHomeDestination(e.GetDestinationRef())
		if !ok {
			continue
		}
		home, err := s.loadGoalHome(dir)
		if err == nil && len(home.Missing) > 0 {
			return nil, dir, true, fmt.Errorf("goal-home policy files are missing: %s", strings.Join(home.Missing, ", "))
		}
		if err == nil && !home.EpochsComplete {
			return nil, dir, true, errors.New("goal-home epoch evidence is incomplete; orchestrator decisions require a complete home")
		}
		return home, dir, true, err
	}
	return nil, "", false, nil
}

// projectGoalHome builds the board's goal-home facts for an enrollment whose
// destination is a registered goal home, or nil for any other enrollment.
func (s *EffortService) projectGoalHome(ctx context.Context, e *pb.EffortEnrollment, row *pb.EffortBoardRow) *pb.EffortGoalHome {
	dir, ok := goalHomeDestination(e.GetDestinationRef())
	if !ok {
		return nil
	}
	home, err := s.readGoalHome(dir)
	return s.projectGoalHomeWithSnapshot(ctx, e, row, effortGoalHomeSnapshot{dir: dir, home: home, err: err}, nil, nil)
}

type effortGoalHomeSnapshot struct {
	dir  string
	home *goalhome.Home
	err  error
}

func (s *EffortService) effortGoalHomeSnapshot(e *pb.EffortEnrollment) effortGoalHomeSnapshot {
	dir, ok := goalHomeDestination(e.GetDestinationRef())
	if !ok {
		return effortGoalHomeSnapshot{}
	}
	home, err := s.readGoalHome(dir)
	return effortGoalHomeSnapshot{dir: dir, home: home, err: err}
}

func effortGoalHomeRunIDs(snapshot effortGoalHomeSnapshot) []uuid.UUID {
	if snapshot.home == nil || !snapshot.home.EpochsComplete {
		return nil
	}
	ids, seen := []uuid.UUID{}, map[uuid.UUID]bool{}
	accepted := 0
	for i := len(snapshot.home.Epochs) - 1; i >= 0; i-- {
		epoch := snapshot.home.Epochs[i]
		if epoch.Epoch.IsAccepted() {
			if accepted >= goalHomeAcceptedMeasured {
				continue
			}
			accepted++
		}
		for _, raw := range goalhome.WorkerRunIDs(epoch.Epoch.Fields["workers"]) {
			id, err := uuid.Parse(raw)
			if err == nil && !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	return ids
}

func (s *EffortService) projectGoalHomeWithSnapshot(ctx context.Context, e *pb.EffortEnrollment, row *pb.EffortBoardRow, snapshot effortGoalHomeSnapshot, runs map[uuid.UUID]*domain.Run, accounts map[uuid.UUID]EffortRunAccounting) *pb.EffortGoalHome {
	dir := snapshot.dir
	if dir == "" {
		return nil
	}
	out := &pb.EffortGoalHome{Path: dir, State: "available", CanaryStatus: goalHomeCanaryUnknown, ReadAt: timestamppb.New(s.now().UTC())}
	home, err := snapshot.home, snapshot.err
	if err != nil {
		out.State = "unavailable"
		out.Limitations = append(out.Limitations, "goal home unreadable: "+err.Error())
	} else {
		if !home.EpochsComplete {
			out.State = "partial"
		}
		for _, finding := range home.Warnings {
			if finding.Blocking {
				out.State = "partial"
			}
		}
		s.goalHomeFileFacts(out, home)
		if home.EpochsComplete {
			s.goalHomeSpendFactsBatch(ctx, out, home, runs, accounts)
			s.goalHomeCapFactsBatch(ctx, out, home, row, runs, accounts)
		} else {
			out.Limitations = append(out.Limitations, "epoch-derived spend and cap facts are unknown until all epoch files are safely readable")
		}
	}
	if decisions, err := s.ListDecisions(ctx, &pb.ListEffortDecisionsRequest{GoalHome: dir, EffortRef: e.EffortRef}); err != nil {
		out.State = "partial"
		out.Limitations = append(out.Limitations, "decisions unavailable: "+err.Error())
	} else {
		if decisions.GetNextPageToken() != "" {
			out.State = "partial"
			out.Limitations = append(out.Limitations, "decision history exceeds this board projection; use decision list or sync to read every page")
		}
		for _, d := range decisions.GetDecisions() {
			if d.RecordedAt == nil {
				out.OpenDecisions = append(out.OpenDecisions, d)
			}
		}
	}
	if err := s.projectResearchMeasurements(ctx, e.GetEffortRef(), out); err != nil {
		out.State = "partial"
		out.Limitations = append(out.Limitations, "research measurements unavailable: "+err.Error())
	}
	return out
}

// projectResearchMeasurements reads source-backed dimension events from the
// same durable per-effort signal log used by the board. The latest event is
// current; trend is derived only when a prior observation exists.
func (s *EffortService) projectResearchMeasurements(ctx context.Context, effortRef string, out *pb.EffortGoalHome) error {
	signals, latest, err := s.repo.ListEffortSignals(ctx, effortRef, 0, maxSignalPage)
	if err != nil {
		return err
	}
	if latest > int64(len(signals)) {
		out.State = "partial"
		out.Limitations = append(out.Limitations, "measurement signal history exceeds the 500-event board projection; use effort signals to page the complete history")
	}
	type key struct{ topic, dimension string }
	series := map[key][]*pb.ResearchMeasurement{}
	for _, signal := range signals {
		measurement := signal.GetMeasurement()
		if signal.GetKind() != SignalMeasurement || measurement == nil {
			continue
		}
		k := key{measurement.GetTopicId(), measurement.GetDimensionId()}
		series[k] = append(series[k], measurement)
	}
	for k, events := range series {
		latestEvent := events[len(events)-1]
		row := &pb.ResearchDimensionProjection{
			TopicId: k.topic, WorkstreamIds: append([]string(nil), latestEvent.GetWorkstreamIds()...),
			DimensionId: k.dimension, Current: latestEvent.GetValue(), Unit: latestEvent.GetUnit(),
			TargetOp: latestEvent.GetTargetOp(), Target: latestEvent.GetTargetValue(),
			ObservedAt: latestEvent.GetObservedAt(), ProducerId: latestEvent.GetProducerId(),
			ProducerRevision: latestEvent.GetProducerRevision(), SourceLocator: latestEvent.GetSourceLocator(),
			SourceSha256: latestEvent.GetSourceSha256(), Trend: "insufficient_data",
		}
		if len(events) > 1 {
			row.TrendDelta = latestEvent.GetValue() - events[len(events)-2].GetValue()
			switch {
			case row.TrendDelta > 0:
				row.Trend = "up"
			case row.TrendDelta < 0:
				row.Trend = "down"
			default:
				row.Trend = "flat"
			}
		}
		if len(events) >= 3 {
			tail := events[len(events)-3:]
			if tail[0].GetValue() == tail[1].GetValue() && tail[1].GetValue() == tail[2].GetValue() {
				row.TriggerState = "flatline"
				row.TriggerDetail = fmt.Sprintf("research dimension unchanged at %g %s across 3 accepted observations", latestEvent.GetValue(), latestEvent.GetUnit())
			}
		}
		out.ResearchDimensions = append(out.ResearchDimensions, row)
	}
	sort.Slice(out.ResearchDimensions, func(i, j int) bool {
		if out.ResearchDimensions[i].GetTopicId() != out.ResearchDimensions[j].GetTopicId() {
			return out.ResearchDimensions[i].GetTopicId() < out.ResearchDimensions[j].GetTopicId()
		}
		return out.ResearchDimensions[i].GetDimensionId() < out.ResearchDimensions[j].GetDimensionId()
	})
	return nil
}

func (s *EffortService) goalHomeFileFacts(out *pb.EffortGoalHome, home *goalhome.Home) {
	if len(home.Queue.Handoffs) == 1 {
		out.Handoff = boundedEffortContext(strings.TrimSpace(home.Queue.Handoffs[0].Body), goalHomeHandoffCodePoints)
	} else {
		out.Limitations = append(out.Limitations, "a single STATUS.md handoff is unavailable; remaining-work narrative is unknown")
	}
	for _, missing := range home.Missing {
		out.Limitations = append(out.Limitations, missing+" is missing")
	}
	for _, warning := range home.Warnings {
		out.Limitations = append(out.Limitations, fmt.Sprintf("%s %s: %s", warning.Code, warning.File, warning.Detail))
	}
	if d := home.Goal.Destination; d != nil {
		out.DestinationMetric, out.DestinationOp, out.DestinationTarget = d.Metric, d.Op, proto.Float64(d.Target)
	} else {
		out.Limitations = append(out.Limitations, "CHARTER.md has no '- Destination: <metric> <op> <n>' line; destination unknown")
	}
	if c := home.Goal.Current; c != nil {
		out.CurrentValue = proto.Float64(c.Value)
		if !c.At.IsZero() {
			out.CurrentAsOf = timestamppb.New(c.At)
		}
	}
	// CHARTER/STATUS facts; zero/empty when the file is absent.
	out.BudgetSeconds = home.Goal.BudgetSeconds
	for _, surface := range home.Scoreboard {
		out.SurfaceScoreboard = append(out.SurfaceScoreboard, &pb.SurfaceProgress{
			Surface: surface.Surface, Target: surface.Target, State: surface.State, OwnerRun: surface.OwnerRun,
		})
	}
	if !home.EpochsComplete {
		for _, name := range home.IncompleteEpochFiles {
			out.Limitations = append(out.Limitations, name+" could not be safely read or parsed; epoch facts are unknown")
		}
		out.Limitations = append(out.Limitations, "active and accepted epoch facts are unknown until the epoch set is completely readable; review before acceptance")
	} else {
		var active *goalhome.EpochFile
		activePriority := 0
		for i := len(home.Epochs) - 1; i >= 0; i-- {
			epoch := home.Epochs[i]
			if epoch.Epoch.IsAccepted() {
				if out.LastAcceptedUnit == "" {
					out.LastAcceptedUnit = epoch.ID()
					if accepted := epoch.Epoch.LastAcceptance(); accepted != nil && !accepted.At.IsZero() {
						out.LastAcceptedAt = timestamppb.New(accepted.At)
					}
					if accepted := epoch.Epoch.LastAcceptance(); accepted != nil && accepted.Yield != nil {
						out.LastYield = accepted.Yield.String()
					}
				}
				continue
			}
			workers := goalhome.WorkerRunIDs(epoch.Epoch.Fields["workers"])
			out.ActiveUnits = append(out.ActiveUnits, &pb.EffortActiveUnit{UnitId: epoch.ID(), Status: epoch.Epoch.Fields["status"], Workers: workers})
			priority := goalHomeEpochPriority(epoch.Epoch)
			if active == nil || priority > activePriority {
				active = &epoch
				activePriority = priority
			}
		}
		if active != nil {
			out.ActiveUnit = active.ID()
			out.ActiveStatus = active.Epoch.Fields["status"]
			rawWorkers := active.Epoch.Fields["workers"]
			out.ActiveWorkers = goalhome.WorkerRunIDs(rawWorkers)
			if strings.TrimSpace(rawWorkers) != "" && len(goalhome.WorkerRunIDs(rawWorkers)) == 0 {
				out.Limitations = append(out.Limitations, "active epoch Workers field is not a well-formed UUID list")
			}
		}
	}
	for i, item := range home.Queue.NeedsOperator {
		if i == goalHomeNeedsOperatorMax {
			out.Limitations = append(out.Limitations, fmt.Sprintf("%d more ## Needs operator items", len(home.Queue.NeedsOperator)-i))
			break
		}
		first, _, _ := strings.Cut(item.Text, "\n")
		if len(first) > goalHomeItemBytes {
			first = first[:goalHomeItemBytes]
		}
		out.NeedsOperator = append(out.NeedsOperator, first)
	}
	if home.WorkaroundsKnown {
		open := uint32(0)
		for _, entry := range home.Workarounds.Entries {
			if entry.Open {
				open++
			}
		}
		out.OpenWorkarounds = proto.Uint32(open)
	}
	for _, entry := range home.Feedback.Entries {
		if entry.Open() {
			out.OpenFeedbackIds = append(out.OpenFeedbackIds, entry.ID)
		}
	}
	for _, finding := range goalhome.Lint(home).Findings {
		if finding.Blocking && !slices.Contains(out.LintFindings, finding.Code) {
			out.LintFindings = append(out.LintFindings, finding.Code)
		}
	}
}

// goalHomeEpochPriority prefers reopened accepted work, then explicitly active
// work, to admitted work. Unknown non-accepted statuses remain visible as a
// fallback, but cannot hide an active epoch. "active" is retained for existing
// goal homes that use that legacy status prefix.
func goalHomeEpochPriority(epoch *goalhome.Epoch) int {
	if epoch != nil && epoch.LastAcceptance() != nil && !epoch.IsAccepted() {
		return 2
	}
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(epoch.Fields["status"])))
	if len(fields) == 0 {
		return 0
	}
	switch fields[0] {
	case "in-progress", "parked", "active":
		return 2
	case "admitted":
		return 1
	default:
		return 0
	}
}

func missingFile(home *goalhome.Home, name string) bool {
	for _, missing := range home.Missing {
		if missing == name {
			return true
		}
	}
	return false
}

// goalHomeSpendFacts averages the weighted spend of the last accepted epochs
// whose every Workers run is metered. An epoch with an unmetered or unknown
// worker is left out, never counted as zero.
func (s *EffortService) goalHomeSpendFacts(ctx context.Context, out *pb.EffortGoalHome, home *goalhome.Home) {
	s.goalHomeSpendFactsBatch(ctx, out, home, nil, nil)
}

func (s *EffortService) goalHomeSpendFactsBatch(ctx context.Context, out *pb.EffortGoalHome, home *goalhome.Home, runs map[uuid.UUID]*domain.Run, accounts map[uuid.UUID]EffortRunAccounting) {
	if s.spend == nil {
		out.Limitations = append(out.Limitations, "weighted spend reader unavailable; spend per accepted epoch unknown")
		return
	}
	total, considered := 0.0, 0
	for i := len(home.Epochs) - 1; i >= 0 && considered < goalHomeAcceptedMeasured; i-- {
		epoch := home.Epochs[i]
		if !epoch.Epoch.IsAccepted() {
			continue
		}
		considered++
		spent, ok := s.epochSpendBatch(ctx, goalhome.WorkerRunIDs(epoch.Epoch.Fields["workers"]), runs, accounts)
		if !ok {
			continue
		}
		total += spent
		out.AcceptedUnitsMeasured++
	}
	if out.AcceptedUnitsMeasured > 0 {
		out.WeightedTokensPerAcceptedUnit = proto.Float64(total / float64(out.AcceptedUnitsMeasured))
	}
	if unmeasured := considered - int(out.AcceptedUnitsMeasured); unmeasured > 0 {
		out.Limitations = append(out.Limitations, fmt.Sprintf("%d of the last %d accepted epochs have an unmetered or unknown worker; left out of spend", unmeasured, considered))
	}
}

func (s *EffortService) epochSpendBatch(ctx context.Context, workers []string, runs map[uuid.UUID]*domain.Run, accounts map[uuid.UUID]EffortRunAccounting) (float64, bool) {
	if runs == nil && accounts == nil {
		return s.epochSpend(ctx, workers)
	}
	if len(workers) == 0 {
		return 0, false
	}
	total := 0.0
	for _, raw := range workers {
		id, err := uuid.Parse(raw)
		if err != nil {
			return 0, false
		}
		s.goalHomes.mu.Lock()
		spent, ok := s.goalHomes.spent[id]
		s.goalHomes.mu.Unlock()
		if !ok {
			account, exists := accounts[id]
			if !exists || !account.WeightedPresent || !account.WeightedKnown {
				return 0, false
			}
			spent = account.WeightedTokens
			if run := runs[id]; run != nil && run.Status.IsTerminal() {
				s.goalHomes.mu.Lock()
				if s.goalHomes.spent == nil {
					s.goalHomes.spent = map[uuid.UUID]float64{}
				}
				s.goalHomes.spent[id] = spent
				s.goalHomes.mu.Unlock()
			}
		}
		total += spent
	}
	return total, true
}

func (s *EffortService) epochSpend(ctx context.Context, workers []string) (float64, bool) {
	if len(workers) == 0 {
		return 0, false
	}
	total := 0.0
	for _, raw := range workers {
		id, err := uuid.Parse(raw)
		if err != nil {
			return 0, false
		}
		s.goalHomes.mu.Lock()
		spent, ok := s.goalHomes.spent[id]
		s.goalHomes.mu.Unlock()
		if !ok {
			weighted, known, err := s.spend.WeightedRunTokens(ctx, id)
			if err != nil || !known {
				return 0, false
			}
			spent = weighted
			// A terminal run's metered spend never changes.
			if run, err := s.controller.GetRun(ctx, id); err == nil && run != nil && run.Status.IsTerminal() {
				s.goalHomes.mu.Lock()
				if s.goalHomes.spent == nil {
					s.goalHomes.spent = map[uuid.UUID]float64{}
				}
				s.goalHomes.spent[id] = spent
				s.goalHomes.mu.Unlock()
			}
		}
		total += spent
	}
	return total, true
}

// goalHomeCapFacts reads the cap usage of the effort's active runs: the row's
// active assignments and the active epoch's workers.
func (s *EffortService) goalHomeCapFacts(ctx context.Context, out *pb.EffortGoalHome, home *goalhome.Home, row *pb.EffortBoardRow) {
	s.goalHomeCapFactsBatch(ctx, out, home, row, nil, nil)
}

func (s *EffortService) goalHomeCapFactsBatch(ctx context.Context, out *pb.EffortGoalHome, home *goalhome.Home, row *pb.EffortBoardRow, runs map[uuid.UUID]*domain.Run, accounts map[uuid.UUID]EffortRunAccounting) {
	if s.spend == nil || s.controller == nil {
		return
	}
	roles := map[string]string{}
	var order []string
	add := func(id, role string) {
		if _, seen := roles[id]; !seen {
			order = append(order, id)
		}
		if roles[id] == "" {
			roles[id] = role
		}
	}
	for _, a := range row.GetAssignments() {
		state := domain.RunStatus(a.GetRuntimeState())
		if a.GetSubject().GetRunId() != "" && (state.IsActive() || state == domain.RunStatusParked) {
			add(a.GetSubject().GetRunId(), a.GetSubject().GetRole())
		}
	}
	for _, id := range out.ActiveWorkers {
		add(id, "worker")
	}
	for _, unit := range out.ActiveUnits {
		for _, id := range unit.Workers {
			add(id, "worker")
		}
	}
	for _, raw := range order {
		id, err := uuid.Parse(raw)
		if err != nil {
			continue
		}
		var run *domain.Run
		if runs == nil && accounts == nil {
			run, _ = s.controller.GetRun(ctx, id)
		} else {
			run = runs[id]
		}
		if run == nil || run.Status.IsTerminal() {
			continue
		}
		account := accounts[id]
		var weighted *float64
		if account.WeightedPresent {
			weighted = proto.Float64(account.WeightedTokens)
		}
		usage := &pb.EffortCapUsage{RunId: raw, Role: roles[raw], WeightedTokens: weighted, Mode: account.TokenCapMode}
		limit := account.TokenCap
		if limit > 0 {
			usage.Cap = proto.Int64(limit)
		}
		out.CapUsage = append(out.CapUsage, usage)
	}
}
