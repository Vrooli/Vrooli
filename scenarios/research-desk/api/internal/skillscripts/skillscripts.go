// Package skillscripts runs the research-coordination skill's scripts
// (mission_check.py, packet.py) and reads its templates/limits.json. The desk
// never re-implements what these files own; it runs them and reads their
// JSON. Managed comparison registration is an internal helper invoked only
// after LaunchService admission; it has no standalone command.
package skillscripts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"research-desk/internal/home"
)

// Paths locates the skills folder.
type Paths struct {
	// Skills is <repo>/scenarios/research-desk/skills.
	Skills string
	// ResearchDir is the configured Research Desk home, used to resolve
	// commission and canonical actor supervision homes.
	ResearchDir string
}

// Coordination is the research-coordination skill folder.
func (p Paths) Coordination() string { return filepath.Join(p.Skills, "research-coordination") }

// MissionCheck is mission_check.py.
func (p Paths) MissionCheck() string {
	return filepath.Join(p.Coordination(), "scripts", "mission_check.py")
}

// Packet is packet.py.
func (p Paths) Packet() string { return filepath.Join(p.Coordination(), "scripts", "packet.py") }

// SupervisionReview reads the earliest retained deadline, its subjects and the separate overdue scope.
func (p Paths) SupervisionReview(ctx context.Context, runner Runner, commissionDir string) (home.ReviewDeadline, error) {
	var due home.ReviewDeadline
	history := filepath.Join(commissionDir, home.SupervisionFile)
	args := []string{"query", "--home", commissionDir, "--open-only"}
	if p.ResearchDir != "" {
		root, err := filepath.Abs(p.ResearchDir)
		if err != nil {
			return due, fmt.Errorf("resolve Research Desk home: %w", err)
		}
		commission, err := filepath.Abs(commissionDir)
		if err != nil {
			return due, fmt.Errorf("resolve commission home: %w", err)
		}
		if filepath.Dir(filepath.Dir(commission)) != root || filepath.Base(filepath.Dir(commission)) != "cohorts" {
			return due, errors.New("supervision review home is outside the canonical commission root")
		}
		if resolved, err := filepath.EvalSymlinks(commission); err != nil || resolved != commission {
			return due, errors.New("supervision review home is missing or uses symlink paths")
		}
		args = append(args, "--goal-home", root, "--commission-id", filepath.Base(commission))
		if managedRunID, ok, err := managedCommissionRootRun(commission); err != nil {
			return due, err
		} else if ok {
			actorHome := filepath.Join(root, "actors", managedRunID)
			if resolved, err := filepath.EvalSymlinks(actorHome); err != nil || resolved != actorHome {
				return due, errors.New("managed supervision actor home is missing or uses symlink paths")
			}
			history = filepath.Join(actorHome, home.SupervisionFile)
			args = append(args, "--history-actor-run-id", managedRunID)
		}
	}
	info, err := os.Lstat(history)
	if err != nil {
		return due, err
	}
	if !info.Mode().IsRegular() {
		return due, fmt.Errorf("%s is not a managed regular file", home.SupervisionFile)
	}
	script := filepath.Join(p.Coordination(), "scripts", "supervision.py")
	result, err := runner.Run(ctx, script, args, nil)
	if err != nil {
		return due, err
	}
	if result.ExitCode != 0 {
		return due, fmt.Errorf("supervision.py exited %d: %s", result.ExitCode, firstLine(result.Stderr))
	}
	var view struct {
		HistoryState string          `json:"history_state"`
		NextReview   json.RawMessage `json:"next_review_by"`
		Subjects     []string        `json:"next_review_subjects"`
		DueSubjects  []string        `json:"due_subjects"`
	}
	if err := json.Unmarshal(result.Stdout, &view); err != nil {
		return due, fmt.Errorf("unreadable supervision query: %w", err)
	}
	if view.HistoryState != "observed" || len(view.NextReview) == 0 {
		return due, errors.New("no observed supervision history")
	}
	if err := json.Unmarshal(view.NextReview, &due.At); err != nil {
		return due, fmt.Errorf("invalid retained review deadline: %w", err)
	}
	if due.At.IsZero() {
		return due, nil
	}
	if len(view.Subjects) == 0 {
		return home.ReviewDeadline{}, errors.New("no direct report for the retained deadline")
	}
	due.Subjects = view.Subjects
	due.DueSubjects = view.DueSubjects
	return due, nil
}

// managedCommissionRootRun returns the launch's exact managed root ID. A
// missing launch preserves legacy/native commission-ledger reads; malformed
// canonical files remain an error rather than selecting another ledger.
func managedCommissionRootRun(commissionDir string) (string, bool, error) {
	packetPath := filepath.Join(commissionDir, "PACKET.json")
	launchPath := filepath.Join(commissionDir, "LAUNCH.json")
	packetBytes, err := os.ReadFile(packetPath)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read commission packet: %w", err)
	}
	var packet struct {
		Schema       string `json:"schema"`
		CommissionID string `json:"commission_id"`
	}
	if err := json.Unmarshal(packetBytes, &packet); err != nil || packet.Schema != "research-desk.packet/v1" || packet.CommissionID != filepath.Base(commissionDir) {
		return "", false, errors.New("commission packet identity is invalid")
	}
	launchBytes, err := os.ReadFile(launchPath)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read commission launch: %w", err)
	}
	var launch struct {
		Schema       string `json:"schema"`
		CommissionID string `json:"commission_id"`
		ManagedRunID string `json:"managed_run_id"`
	}
	if err := json.Unmarshal(launchBytes, &launch); err != nil || launch.Schema != "research-desk.launch/v1" || launch.CommissionID != packet.CommissionID {
		return "", false, errors.New("commission launch identity is invalid")
	}
	if launch.ManagedRunID == "" {
		return "", false, nil
	}
	parsed, err := uuid.Parse(launch.ManagedRunID)
	if err != nil || parsed.String() != launch.ManagedRunID {
		return "", false, errors.New("commission managed root is not a canonical UUID")
	}
	return launch.ManagedRunID, true, nil
}

// SupervisionEpisode is the retained identity and observed time window for one
// exact owner-side supervision episode. An active episode has no EndedAt; its
// window ends at CheckedAt for callers that need a bounded observation.
type SupervisionEpisode struct {
	Episode        string
	CommissionID   string
	Role           string
	Subject        string
	SubjectRunID   string
	ActorRunID     string
	ActorKind      string
	Mode           string
	Status         string
	StartedAt      time.Time
	EndedAt        *time.Time
	CheckedAt      time.Time
	RuntimeBinding SupervisionRuntimeBinding
	Dwell          *SupervisionDwellBinding
	ModeDwell      *SupervisionModeDwell
}

// SupervisionDwellBinding identifies the episode's retained goal and actor
// scope, which the query's cumulative mode row must match exactly.
type SupervisionDwellBinding struct {
	Goal       string
	ActorScope string
}

// SupervisionModeDwell is the script-owned cumulative wall-time projection.
// It remains separate from the episode interval and Agent Manager effort.
type SupervisionModeDwell struct {
	State             string
	Goal              string
	Mode              string
	ElapsedSeconds    int64
	AllocationSeconds *int64
	RemainingSeconds  *int64
	EpisodeCount      int32
	FallbackUsed      *bool
	Overdue           bool
	OverrunSeconds    *int64
	AllocationState   string
	Reason            string
}

type supervisionModeDwellRow struct {
	Goal              string `json:"goal"`
	Mode              string `json:"mode"`
	ActorScope        string `json:"actor_scope"`
	Episodes          int32  `json:"episodes"`
	ElapsedSeconds    int64  `json:"elapsed_seconds"`
	AllocationSeconds *int64 `json:"allocation_seconds"`
	RemainingSeconds  *int64 `json:"remaining_seconds"`
	FallbackUsed      *bool  `json:"fallback_used"`
	Overdue           bool   `json:"overdue"`
	OverrunSeconds    *int64 `json:"overrun_seconds"`
	AllocationState   string `json:"allocation_state"`
	Reason            string `json:"reason"`
}

// SupervisionRuntimeBinding is identity explicitly retained on the episode.
// Empty fields stay empty for legacy unbound episodes.
type SupervisionRuntimeBinding struct {
	CommissionID        string
	State               string
	ManagedRunID        string
	WebConsoleSessionID string
	ThreadID            string
}

// SupervisionEpisode reads one exact episode from the commission root ledger
// or the canonical actor home beneath the configured Research Desk root. The
// caller supplies selectors, never a path; actor IDs are accepted only in
// canonical UUID form.
func (p Paths) SupervisionEpisode(ctx context.Context, runner Runner, commissionID, actorRunID, episodeID string) (SupervisionEpisode, error) {
	var episode SupervisionEpisode
	if commissionID == "" || episodeID == "" || filepath.Base(commissionID) != commissionID || commissionID == "." || commissionID == ".." {
		return episode, errors.New("commission and episode selectors are required")
	}
	if p.ResearchDir == "" {
		return episode, errors.New("Research Desk home is not configured")
	}
	commissionDir := filepath.Join(p.ResearchDir, "cohorts", commissionID)
	ledgerDir := commissionDir
	if actorRunID != "" {
		parsed, parseErr := uuid.Parse(actorRunID)
		if parseErr != nil || parsed.String() != actorRunID {
			return episode, errors.New("actor run ID must be a canonical UUID")
		}
		actorsDir := filepath.Join(p.ResearchDir, "actors")
		if info, statErr := os.Lstat(actorsDir); statErr != nil {
			return episode, fmt.Errorf("actor history home is unavailable: %w", statErr)
		} else if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return episode, errors.New("actor history root is not a managed directory")
		}
		ledgerDir = filepath.Join(actorsDir, actorRunID)
		if info, statErr := os.Lstat(ledgerDir); statErr != nil {
			return episode, fmt.Errorf("actor history home is unavailable: %w", statErr)
		} else if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return episode, errors.New("actor history home is not a managed directory")
		}
	}
	history := filepath.Join(ledgerDir, home.SupervisionFile)
	info, err := os.Lstat(history)
	if err != nil {
		return episode, err
	}
	if !info.Mode().IsRegular() {
		return episode, fmt.Errorf("%s is not a managed regular file", home.SupervisionFile)
	}
	script := filepath.Join(p.Coordination(), "scripts", "supervision.py")
	args := []string{"query", "--home", commissionDir, "--goal-home", p.ResearchDir, "--commission-id", commissionID}
	if actorRunID != "" {
		args = append(args, "--history-actor-run-id", actorRunID)
	}
	args = append(args, "--episode", episodeID)
	result, err := runner.Run(ctx, script, args, nil)
	if err != nil {
		return episode, err
	}
	if result.ExitCode != 0 {
		return episode, fmt.Errorf("supervision.py exited %d: %s", result.ExitCode, firstLine(result.Stderr))
	}
	type runtimeBinding struct {
		CommissionID        string `json:"commission_id"`
		State               string `json:"state"`
		ManagedRunID        string `json:"managed_run_id"`
		WebConsoleSessionID string `json:"web_console_session_id"`
		ThreadID            string `json:"thread_id"`
	}
	type episodeRow struct {
		Episode        string          `json:"episode"`
		CommissionID   string          `json:"commission_id"`
		Role           string          `json:"role"`
		Subject        string          `json:"subject"`
		SubjectRunID   string          `json:"subject_run_id"`
		ActorRunID     string          `json:"actor_run_id"`
		ActorKind      string          `json:"actor_kind"`
		Mode           string          `json:"mode"`
		Status         string          `json:"status"`
		StartedAt      string          `json:"started_at"`
		ExitedAt       *string         `json:"exited_at"`
		RuntimeBinding *runtimeBinding `json:"runtime_binding"`
		Dwell          *struct {
			Goal       string `json:"goal"`
			ActorScope string `json:"actor_scope"`
		} `json:"dwell"`
	}
	var view struct {
		CheckedAt string                    `json:"checked_at"`
		Episodes  []episodeRow              `json:"episodes"`
		ModeDwell []supervisionModeDwellRow `json:"mode_dwell"`
	}
	if err := json.Unmarshal(result.Stdout, &view); err != nil {
		return episode, fmt.Errorf("unreadable supervision query: %w", err)
	}
	var matches []episodeRow
	for _, candidate := range view.Episodes {
		if candidate.Episode != episodeID {
			continue
		}
		if actorRunID != "" {
			if candidate.ActorRunID != actorRunID || candidate.CommissionID != commissionID {
				continue
			}
		} else {
			candidateCommission := candidate.CommissionID
			if candidateCommission == "" && candidate.RuntimeBinding != nil {
				candidateCommission = candidate.RuntimeBinding.CommissionID
			}
			if candidateCommission != "" && candidateCommission != commissionID {
				continue
			}
		}
		matches = append(matches, candidate)
	}
	if len(matches) != 1 {
		return episode, fmt.Errorf("supervision query did not return exactly one episode for commission %q actor %q and episode %q", commissionID, actorRunID, episodeID)
	}
	row := matches[0]
	if row.Status != "active" && row.Status != "exited" {
		return episode, fmt.Errorf("supervision episode %q has invalid status %q", episodeID, row.Status)
	}
	if episode.CheckedAt, err = parseSupervisionTime(view.CheckedAt, "checked_at"); err != nil {
		return episode, err
	}
	if episode.StartedAt, err = parseSupervisionTime(row.StartedAt, "started_at"); err != nil {
		return episode, err
	}
	if row.ExitedAt != nil {
		ended, parseErr := parseSupervisionTime(*row.ExitedAt, "exited_at")
		if parseErr != nil {
			return episode, parseErr
		}
		episode.EndedAt = &ended
	}
	if (row.Status == "exited") != (episode.EndedAt != nil) {
		return episode, fmt.Errorf("supervision episode %q status and exited_at disagree", episodeID)
	}
	episode.Episode, episode.CommissionID, episode.Role, episode.Subject = row.Episode, row.CommissionID, row.Role, row.Subject
	episode.SubjectRunID = row.SubjectRunID
	episode.ActorRunID = row.ActorRunID
	episode.ActorKind = row.ActorKind
	episode.Mode, episode.Status = row.Mode, row.Status
	if row.RuntimeBinding != nil {
		episode.RuntimeBinding = SupervisionRuntimeBinding{
			CommissionID:        row.RuntimeBinding.CommissionID,
			State:               row.RuntimeBinding.State,
			ManagedRunID:        row.RuntimeBinding.ManagedRunID,
			WebConsoleSessionID: row.RuntimeBinding.WebConsoleSessionID,
			ThreadID:            row.RuntimeBinding.ThreadID,
		}
	}
	if row.Dwell != nil {
		episode.Dwell = &SupervisionDwellBinding{Goal: row.Dwell.Goal, ActorScope: row.Dwell.ActorScope}
	}
	episode.ModeDwell = matchingModeDwell(view.ModeDwell, row.Mode, episode.Dwell)
	if episode.CommissionID != "" && episode.CommissionID != commissionID {
		return SupervisionEpisode{}, fmt.Errorf("supervision episode %q belongs to commission %q, not %q", episodeID, episode.CommissionID, commissionID)
	}
	if episode.RuntimeBinding.CommissionID != "" && episode.RuntimeBinding.CommissionID != commissionID {
		return SupervisionEpisode{}, fmt.Errorf("supervision episode %q runtime binding belongs to commission %q, not %q", episodeID, episode.RuntimeBinding.CommissionID, commissionID)
	}
	if actorRunID != "" && episode.CommissionID != commissionID {
		return SupervisionEpisode{}, fmt.Errorf("supervision episode %q has no exact commission association for %q", episodeID, commissionID)
	}
	if actorRunID != "" && episode.ActorRunID != actorRunID {
		return SupervisionEpisode{}, fmt.Errorf("supervision episode %q belongs to actor %q, not %q", episodeID, episode.ActorRunID, actorRunID)
	}
	if actorRunID != "" && episode.Dwell != nil && episode.Dwell.ActorScope != "managed_run:"+actorRunID {
		return SupervisionEpisode{}, fmt.Errorf("supervision episode %q dwell belongs to actor scope %q, not %q", episodeID, episode.Dwell.ActorScope, actorRunID)
	}
	return episode, nil
}

// SupervisionEpisodeIDs returns the exact episode identifiers in one
// canonical managed actor home. Callers must establish Agent Manager lineage
// before calling this method; selectors never include a filesystem path.
func (p Paths) SupervisionEpisodeIDs(ctx context.Context, runner Runner, commissionID, actorRunID string) ([]string, error) {
	if commissionID == "" || filepath.Base(commissionID) != commissionID || commissionID == "." || commissionID == ".." {
		return nil, errors.New("commission selector is required")
	}
	parsed, parseErr := uuid.Parse(actorRunID)
	if parseErr != nil || parsed.String() != actorRunID {
		return nil, errors.New("actor run ID must be a canonical UUID")
	}
	if p.ResearchDir == "" {
		return nil, errors.New("Research Desk home is not configured")
	}
	actorsDir := filepath.Join(p.ResearchDir, "actors")
	if info, err := os.Lstat(actorsDir); err != nil {
		return nil, fmt.Errorf("actor history home is unavailable: %w", err)
	} else if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("actor history root is not a managed directory")
	}
	actorDir := filepath.Join(actorsDir, actorRunID)
	if info, err := os.Lstat(actorDir); err != nil {
		return nil, fmt.Errorf("actor history home is unavailable: %w", err)
	} else if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("actor history home is not a managed directory")
	}
	ledger := filepath.Join(actorDir, home.SupervisionFile)
	if info, err := os.Lstat(ledger); err != nil {
		return nil, fmt.Errorf("actor supervision ledger is unavailable: %w", err)
	} else if !info.Mode().IsRegular() {
		return nil, errors.New("actor supervision ledger is not a managed regular file")
	}
	commissionDir := filepath.Join(p.ResearchDir, "cohorts", commissionID)
	result, err := runner.Run(ctx, filepath.Join(p.Coordination(), "scripts", "supervision.py"), []string{
		"query", "--home", commissionDir, "--goal-home", p.ResearchDir,
		"--commission-id", commissionID, "--history-actor-run-id", actorRunID,
	}, nil)
	if err != nil {
		return nil, err
	}
	if result.ExitCode != 0 {
		return nil, fmt.Errorf("supervision.py exited %d: %s", result.ExitCode, firstLine(result.Stderr))
	}
	var view struct {
		Episodes []struct {
			Episode      string `json:"episode"`
			CommissionID string `json:"commission_id"`
			ActorRunID   string `json:"actor_run_id"`
		} `json:"episodes"`
	}
	if err := json.Unmarshal(result.Stdout, &view); err != nil {
		return nil, fmt.Errorf("unreadable supervision query: %w", err)
	}
	ids := make([]string, 0, len(view.Episodes))
	seen := make(map[string]struct{}, len(view.Episodes))
	for _, row := range view.Episodes {
		if row.Episode == "" || row.CommissionID != commissionID || row.ActorRunID != actorRunID {
			return nil, errors.New("supervision query returned an episode with an unknown actor or commission binding")
		}
		if _, exists := seen[row.Episode]; exists {
			return nil, errors.New("supervision query returned an ambiguous duplicate episode ID")
		}
		seen[row.Episode] = struct{}{}
		ids = append(ids, row.Episode)
	}
	return ids, nil
}

func matchingModeDwell(rows []supervisionModeDwellRow, mode string, dwell *SupervisionDwellBinding) *SupervisionModeDwell {
	unknown := &SupervisionModeDwell{State: "unknown", Mode: mode, AllocationState: "unknown", Reason: "episode_goal_or_actor_binding_missing"}
	if dwell == nil || dwell.Goal == "" || dwell.ActorScope == "" {
		return unknown
	}
	var matches []supervisionModeDwellRow
	for _, row := range rows {
		if row.Goal == dwell.Goal && row.Mode == mode && row.ActorScope == dwell.ActorScope {
			matches = append(matches, row)
		}
	}
	if len(matches) != 1 {
		unknown.Goal = dwell.Goal
		unknown.Reason = "cumulative_mode_dwell_missing_or_ambiguous"
		return unknown
	}
	row := matches[0]
	return &SupervisionModeDwell{
		State: "available", Goal: row.Goal, Mode: row.Mode, ElapsedSeconds: row.ElapsedSeconds,
		AllocationSeconds: row.AllocationSeconds, RemainingSeconds: row.RemainingSeconds,
		EpisodeCount: row.Episodes, FallbackUsed: row.FallbackUsed, Overdue: row.Overdue,
		OverrunSeconds: row.OverrunSeconds, AllocationState: row.AllocationState, Reason: row.Reason,
	}
}

func parseSupervisionTime(value, field string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid supervision %s: %w", field, err)
	}
	return parsed.UTC(), nil
}

// Limits is templates/limits.json.
func (p Paths) Limits() string { return filepath.Join(p.Coordination(), "templates", "limits.json") }

// Result is one finished script run.
type Result struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// Runner runs one Python script. The seam lets tests run scripts without a
// subprocess and lets the API report an absent interpreter as a lens.
type Runner interface {
	Run(ctx context.Context, script string, args []string, stdin []byte) (Result, error)
}

// Python runs scripts with python3 under a timeout.
type Python struct {
	Interpreter string
	Timeout     time.Duration
}

// NewPython returns a Runner using python3 and a 30 s timeout.
func NewPython() Python { return Python{Interpreter: "python3", Timeout: 30 * time.Second} }

// Run executes the script. A non-zero exit is a Result, not an error; an error
// means the script could not run or did not finish.
func (p Python) Run(ctx context.Context, script string, args []string, stdin []byte) (Result, error) {
	if _, err := os.Stat(script); err != nil {
		return Result{}, fmt.Errorf("%s is missing; the research-coordination skill must be in %s: %w", filepath.Base(script), filepath.Dir(filepath.Dir(script)), err)
	}
	ctx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.Interpreter, append([]string{"-I", script}, args...)...)
	cmd.Stdin = bytes.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	result := Result{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return result, nil
	case ctx.Err() != nil:
		return result, fmt.Errorf("%s did not finish within %s", filepath.Base(script), p.Timeout)
	case errors.As(err, &exitErr):
		result.ExitCode = exitErr.ExitCode()
		return result, nil
	default:
		return result, fmt.Errorf("run %s with %s (install python3 3.10+): %w", filepath.Base(script), p.Interpreter, err)
	}
}

// RunCode runs a small owner-internal Python entrypoint under the same
// interpreter, timeout and isolation policy as scripts. The code itself is
// supplied by the calling Go owner; user input remains in stdin/argv.
func (p Python) RunCode(ctx context.Context, code string, args []string, stdin []byte) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()
	commandArgs := append([]string{"-I", "-c", code}, args...)
	cmd := exec.CommandContext(ctx, p.Interpreter, commandArgs...)
	cmd.Stdin = bytes.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	result := Result{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return result, nil
	case ctx.Err() != nil:
		return result, fmt.Errorf("Python code did not finish within %s", p.Timeout)
	case errors.As(err, &exitErr):
		result.ExitCode = exitErr.ExitCode()
		return result, nil
	default:
		return result, fmt.Errorf("run Python code with %s: %w", p.Interpreter, err)
	}
}

// MissionChecker runs mission_check.py --json over a research home.
type MissionChecker struct {
	Paths  Paths
	Runner Runner
}

// MissionCheck returns the script's JSON list. Exit 1 (some topic has errors)
// still carries the full list; the errors are per topic in the output.
func (m MissionChecker) MissionCheck(ctx context.Context, researchDir string) ([]byte, string, error) {
	script := m.Paths.MissionCheck()
	result, err := m.Runner.Run(ctx, script, []string{researchDir, "--json"}, nil)
	if err != nil {
		return nil, script, err
	}
	if result.ExitCode != 0 && result.ExitCode != 1 {
		return nil, script, fmt.Errorf("mission_check.py exited %d: %s", result.ExitCode, firstLine(result.Stderr))
	}
	return result.Stdout, script, nil
}

// Limits is templates/limits.json: packet gates, launch defaults and the
// read-set ceilings the no-growth test enforces.
type Limits struct {
	TemplateVersion string `json:"template_version"`
	Gates           struct {
		CharterBytes int    `json:"charter_bytes"`
		StanceChars  int    `json:"stance_chars"`
		KernelChars  int    `json:"kernel_chars"`
		StanceEnding string `json:"stance_ending"`
	} `json:"gates"`
	Defaults struct {
		SupervisorModel  string `json:"supervisor_model"`
		SupervisorEffort string `json:"supervisor_effort"`
		OwnerModelTier   string `json:"owner_model_tier"`
	} `json:"defaults"`
	// Session is the Web Console policy each launched session gets.
	Session struct {
		// IdleArchiveAfter is the idle policy's window (a Go duration).
		IdleArchiveAfter string `json:"idle_archive_after"`
	} `json:"session"`
	// Models lists the values packet.py accepts for each model field.
	Models struct {
		SupervisorModel  []string `json:"supervisor_model"`
		SupervisorEffort []string `json:"supervisor_effort"`
		OwnerModelTier   []string `json:"owner_model_tier"`
	} `json:"models"`
	Ceilings struct {
		SchedulerStartBytes int            `json:"scheduler_start_bytes"`
		SchedulerUnitBytes  int            `json:"scheduler_unit_bytes"`
		OwnerStartBytes     int            `json:"owner_start_bytes"`
		MissionBytes        int            `json:"mission_bytes"`
		SkillBytes          map[string]int `json:"skill_bytes"`
		LongEffortBytes     int            `json:"long_effort_s2_s3_bytes"`
	} `json:"ceilings"`
	// ReadSets name what each role is told to read: "charter", "STATE.md",
	// "long_effort_s2_s3", or a path under the skills folder.
	ReadSets struct {
		SchedulerStart []string `json:"scheduler_start"`
		SchedulerUnit  []string `json:"scheduler_unit"`
		OwnerStart     []string `json:"owner_start"`
		// OwnerTopic names files in topics/<topic>/ each owner also reads.
		OwnerTopic []string `json:"owner_topic"`
	} `json:"read_sets"`
	// Packet bounds a spec; packet.py reads the same values.
	Packet struct {
		TopicsMax             int `json:"topics_max"`
		AllowanceHoursMin     int `json:"allowance_hours_min"`
		AllowanceHoursMax     int `json:"allowance_hours_max"`
		AllowanceHoursDefault int `json:"allowance_hours_default"`
		OrderedWorkstreamsMax int `json:"ordered_workstreams_max"`
	} `json:"packet"`
	// EntryCharsMax bounds one OPERATOR.md or VERDICTS.md entry: the
	// operator's words, not material, which belongs in a file named by path.
	EntryCharsMax int `json:"entry_chars_max"`
	// Path is where the limits were read from.
	Path string `json:"-"`
}

// LoadLimits reads limits.json.
func LoadLimits(path string) (*Limits, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var limits Limits
	if err := json.Unmarshal(data, &limits); err != nil {
		return nil, fmt.Errorf("%s is not valid limits JSON: %w", path, err)
	}
	if limits.Gates.CharterBytes <= 0 || limits.Ceilings.SchedulerUnitBytes <= 0 {
		return nil, fmt.Errorf("%s has no charter_bytes gate or scheduler_unit_bytes ceiling", path)
	}
	p := limits.Packet
	if p.TopicsMax <= 0 || p.AllowanceHoursMin <= 0 || p.AllowanceHoursMax < p.AllowanceHoursMin || p.AllowanceHoursDefault < p.AllowanceHoursMin || p.AllowanceHoursDefault > p.AllowanceHoursMax || p.OrderedWorkstreamsMax <= 0 || limits.EntryCharsMax <= 0 {
		return nil, fmt.Errorf("%s needs packet.topics_max, an allowance_hours min ≤ default ≤ max, packet.ordered_workstreams_max and entry_chars_max, all positive", path)
	}
	limits.Path = path
	return &limits, nil
}

func firstLine(b []byte) string {
	line, _, _ := bytes.Cut(bytes.TrimSpace(b), []byte("\n"))
	if len(line) == 0 {
		return "no stderr"
	}
	return string(line)
}

// Ceilings reads limits.json's read sets and ceilings and measures each
// skill-text item they name (limits.json is the only list).
func (p Paths) Ceilings() (*home.Ceilings, error) {
	limits, err := LoadLimits(p.Limits())
	if err != nil {
		return nil, err
	}
	c := &home.Ceilings{
		CharterBytes: limits.Gates.CharterBytes,
		Roles: []home.RoleReads{
			{Key: "scheduler_start", Items: limits.ReadSets.SchedulerStart, CeilingBytes: int64(limits.Ceilings.SchedulerStartBytes)},
			{Key: "scheduler_unit", Items: limits.ReadSets.SchedulerUnit, CeilingBytes: int64(limits.Ceilings.SchedulerUnitBytes)},
			{Key: home.OwnerStartKey, Items: limits.ReadSets.OwnerStart, CeilingBytes: int64(limits.Ceilings.OwnerStartBytes)},
		},
		Fixed:        map[string]home.FileFact{},
		Unmeasured:   map[string]string{},
		OwnerTopic:   limits.ReadSets.OwnerTopic,
		MissionBytes: int64(limits.Ceilings.MissionBytes),
		Source:       limits.Path,
	}
	for _, role := range c.Roles {
		for _, item := range role.Items {
			if home.CommissionItem(item) != "" {
				continue
			}
			if fact, err := p.Measure(item); err != nil {
				c.Unmeasured[item] = err.Error()
			} else {
				c.Fixed[item] = fact
			}
		}
	}
	return c, nil
}

// LongEffortItem is the read-set item for §2–§3 of
// docs/agent-system/LONG_EFFORT_DESIGN.md, bounded as limits.json's note says.
const (
	LongEffortItem = "long_effort_s2_s3"
	longEffortFrom = "## 2. Design rules"
	longEffortTo   = "## 4. Codex"
)

// LongEffortDesign is docs/agent-system/LONG_EFFORT_DESIGN.md in the repo
// that holds the skills folder.
func (p Paths) LongEffortDesign() string {
	return filepath.Join(p.Skills, "..", "..", "..", "docs", "agent-system", "LONG_EFFORT_DESIGN.md")
}

// Measure sizes one skill-text item: a path under the skills folder or the
// long-effort excerpt.
func (p Paths) Measure(item string) (home.FileFact, error) {
	if item == LongEffortItem {
		path := filepath.Clean(p.LongEffortDesign())
		data, err := os.ReadFile(path)
		if err != nil {
			return home.FileFact{}, fmt.Errorf("read %s: %w", path, err)
		}
		text := string(data)
		from, to := strings.Index(text, longEffortFrom), strings.Index(text, longEffortTo)
		if from < 0 || to < from {
			return home.FileFact{}, fmt.Errorf("%s no longer has %q before %q", path, longEffortFrom, longEffortTo)
		}
		info, err := os.Stat(path)
		if err != nil {
			return home.FileFact{}, err
		}
		return home.FileFact{Name: "LONG_EFFORT_DESIGN.md §2–§3", Path: path, Bytes: int64(to - from), Modified: info.ModTime()}, nil
	}
	path := filepath.Join(p.Skills, filepath.FromSlash(item))
	info, err := os.Stat(path)
	if err != nil {
		return home.FileFact{}, fmt.Errorf("%s is not in the skills folder: %w", item, err)
	}
	if !info.Mode().IsRegular() {
		return home.FileFact{}, fmt.Errorf("%s is not a file", path)
	}
	return home.FileFact{Name: item, Path: path, Bytes: info.Size(), Modified: info.ModTime()}, nil
}
