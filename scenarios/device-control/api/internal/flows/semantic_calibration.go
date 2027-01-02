package flows

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const (
	SemanticCalibrationSchema   = "device-control.semantic-option-calibration/v1"
	CalibrationGoalOnly         = "goal_only_per_option_known_state"
	CalibrationScreenAndGoal    = "screen_and_goal_per_option_known_state"
	semanticCalibrationMaxAge   = 500 * time.Millisecond
	semanticCalibrationMaxBytes = 2 << 20
)

// SemanticCalibrationMetadata is an explicit, opt-in task identity for the
// private local capture path. It contains no output path; storage is selected
// by the Device Control process environment.
type SemanticCalibrationMetadata struct {
	SuiteVersion   string `json:"suite_version"`
	TaskID         string `json:"task_id"`
	Target         string `json:"target"`
	Representation string `json:"representation"`
	ScreenContext  string `json:"screen_context,omitempty"`
}

type semanticCalibrationMetadataKey struct{}

var semanticCalibrationIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

func WithSemanticCalibrationMetadata(ctx context.Context, metadata SemanticCalibrationMetadata) context.Context {
	return context.WithValue(ctx, semanticCalibrationMetadataKey{}, metadata)
}

func SemanticCalibrationMetadataFromContext(ctx context.Context) (SemanticCalibrationMetadata, bool) {
	metadata, ok := ctx.Value(semanticCalibrationMetadataKey{}).(SemanticCalibrationMetadata)
	return metadata, ok
}

func ValidateSemanticCalibrationMetadata(metadata SemanticCalibrationMetadata) error {
	if !semanticCalibrationIDPattern.MatchString(strings.TrimSpace(metadata.SuiteVersion)) || !semanticCalibrationIDPattern.MatchString(strings.TrimSpace(metadata.TaskID)) || !semanticCalibrationIDPattern.MatchString(strings.TrimSpace(metadata.Target)) {
		return errors.New("semantic calibration metadata requires frozen suite, task, and target identity")
	}
	if metadata.Representation != CalibrationGoalOnly {
		return fmt.Errorf("live semantic calibration capture requires the production representation %q", CalibrationGoalOnly)
	}
	if metadata.ScreenContext != "" {
		return errors.New("goal-only capture must not include screen context")
	}
	return nil
}

// SemanticCalibrationTerminal is an independent typed readback. For the
// semantic-option benchmark, the expected and observed values must be the
// exact selected-control label, rather than a matching text search.
type SemanticCalibrationTerminal struct {
	Kind     string `json:"kind"`
	Expected string `json:"expected"`
	Observed string `json:"observed"`
}

// SemanticCalibrationOption is the exact closed-set option sent to Gateway.
// Descriptions may contain visible device text and must remain local/private.
type SemanticCalibrationOption struct {
	ID          string `json:"id"`
	Description string `json:"description"`
}

// SemanticCalibrationRecord is a private, opt-in capture for comparing
// decision input representations. It is deliberately separate from the
// default AgentInferenceEvidence JSON, which contains opaque IDs only.
type SemanticCalibrationRecord struct {
	Schema              string                      `json:"schema"`
	SuiteVersion        string                      `json:"suite_version"`
	TaskID              string                      `json:"task_id"`
	Target              string                      `json:"target"`
	RunID               string                      `json:"run_id"`
	Representation      string                      `json:"representation"`
	Goal                string                      `json:"goal"`
	ScreenContext       string                      `json:"screen_context,omitempty"`
	State               string                      `json:"state"`
	SnapshotSource      string                      `json:"snapshot_source"`
	SnapshotObservedAt  time.Time                   `json:"snapshot_observed_at"`
	SnapshotFreshnessMS int64                       `json:"snapshot_freshness_ms"`
	SnapshotElements    int                         `json:"snapshot_elements"`
	SnapshotTruncated   bool                        `json:"snapshot_truncated"`
	Options             []SemanticCalibrationOption `json:"options"`
	ExpectedOptionID    string                      `json:"expected_option_id"`
	Terminal            SemanticCalibrationTerminal `json:"terminal"`
	TerminalVerified    bool                        `json:"terminal_verified"`
	Provider            string                      `json:"provider"`
	Model               string                      `json:"model"`
	Locality            string                      `json:"locality"`
	ProviderCalls       int32                       `json:"provider_calls"`
	Outcome             string                      `json:"outcome"`
	CandidateOptionID   string                      `json:"candidate_option_id,omitempty"`
	SelectedOptionID    string                      `json:"selected_option_id,omitempty"`
	CandidateConfidence *float64                    `json:"candidate_confidence,omitempty"`
	AcceptanceThreshold float64                     `json:"acceptance_threshold"`
	LatencyMS           int64                       `json:"latency_ms"`
	ResidencyLeaseMS    int64                       `json:"residency_lease_ms"`
	GatewayDecideMS     int64                       `json:"gateway_decide_ms"`
	DeadlineClass       string                      `json:"deadline_class,omitempty"`
	DeadlineMS          int64                       `json:"deadline_ms"`
	InputTokens         *int64                      `json:"input_tokens,omitempty"`
	OutputTokens        *int64                      `json:"output_tokens,omitempty"`
	CostMicros          *int64                      `json:"cost_micros,omitempty"`
	InputProvenance     string                      `json:"input_tokens_provenance,omitempty"`
	OutputProvenance    string                      `json:"output_tokens_provenance,omitempty"`
	CostProvenance      string                      `json:"cost_provenance,omitempty"`
	OptionSetSHA256     string                      `json:"option_set_sha256"`
}

type semanticOptionChoiceSet struct {
	Options          []*inferencev1.DecisionOption
	OptionIDs        []string
	ControlOptionIDs []string
	ByID             map[string]AgentPlan
}

func cloneSemanticCalibrationWorld(world AgentWorld) *AgentWorld {
	clone := AgentWorld{Goal: world.Goal, StepKinds: append([]string(nil), world.StepKinds...)}
	if world.Semantics == nil {
		return &clone
	}
	snapshot := *world.Semantics
	snapshot.Elements = append([]strategy.SemanticElement(nil), world.Semantics.Elements...)
	for index := range snapshot.Elements {
		if world.Semantics.Elements[index].Selected != nil {
			selected := *world.Semantics.Elements[index].Selected
			snapshot.Elements[index].Selected = &selected
		}
		if world.Semantics.Elements[index].Checked != nil {
			checked := *world.Semantics.Elements[index].Checked
			snapshot.Elements[index].Checked = &checked
		}
	}
	clone.Semantics = &snapshot
	return &clone
}

// buildSemanticOptionChoiceSet is shared by the production controller and
// calibration capture so captured options cannot drift from the request.
func buildSemanticOptionChoiceSet(world AgentWorld) semanticOptionChoiceSet {
	set := semanticOptionChoiceSet{ByID: map[string]AgentPlan{}}
	if world.Semantics == nil || world.Semantics.Truncated {
		return set
	}
	resolvableTargets := semanticOptionResolvableTargetCounts(world.Semantics)
	for i, el := range world.Semantics.Elements {
		if !el.Enabled || el.Editable || (!el.Clickable && !el.Focusable) {
			continue
		}
		label := strings.TrimSpace(el.Text)
		if label == "" {
			label = strings.TrimSpace(el.Description)
		}
		if label == "" {
			label = strings.TrimSpace(el.ResourceID)
		}
		if label == "" || el.TextRedacted {
			continue
		}
		// Agent execution resolves semantic-target plans by exact text,
		// description, or resource ID. Do not offer a label that would resolve
		// to multiple actionable elements: such a choice can never be executed
		// unambiguously and would only turn a model selection into a failed step.
		if resolvableTargets[label] != 1 {
			continue
		}
		id := fmt.Sprintf("control_%03d", i)
		set.Options = append(set.Options, &inferencev1.DecisionOption{Label: id, Description: semanticOptionDescription(label, el)})
		set.OptionIDs = append(set.OptionIDs, id)
		set.ControlOptionIDs = append(set.ControlOptionIDs, id)
		set.ByID[id] = AgentPlan{StepKind: "semantic-target", Action: label}
	}
	if semanticOptionCanScroll(world) {
		for _, option := range []struct{ id, description, direction string }{
			{"scroll_down", "Scroll down once to reveal content below the current view.", "down"},
			{"scroll_up", "Scroll up once to reveal content above the current view.", "up"},
		} {
			set.Options = append(set.Options, &inferencev1.DecisionOption{Label: option.id, Description: option.description})
			set.OptionIDs = append(set.OptionIDs, option.id)
			set.ByID[option.id] = AgentPlan{StepKind: "scroll-to", Value: option.direction}
		}
	}
	for _, kind := range world.StepKinds {
		if kind != "key" {
			continue
		}
		for _, option := range []struct{ id, description, key string }{{"press_back", "Press Back to return to the previous screen.", "KEYCODE_BACK"}, {"press_home", "Press Home to return to the launcher.", "KEYCODE_HOME"}} {
			set.Options = append(set.Options, &inferencev1.DecisionOption{Label: option.id, Description: option.description})
			set.OptionIDs = append(set.OptionIDs, option.id)
			set.ByID[option.id] = AgentPlan{StepKind: "key", Value: option.key}
		}
		break
	}
	if len(set.ControlOptionIDs) == 0 && len(set.Options) == 0 {
		return set
	}
	set.Options = append(set.Options, &inferencev1.DecisionOption{Label: semanticFallbackOption, Description: "Abstain because no visible option fits the goal."})
	set.OptionIDs = append(set.OptionIDs, semanticFallbackOption)
	return set
}

func semanticOptionCanScroll(world AgentWorld) bool {
	declared := false
	for _, kind := range world.StepKinds {
		if kind == "scroll-to" {
			declared = true
			break
		}
	}
	if !declared || world.Semantics == nil || world.Semantics.Truncated {
		return false
	}
	for _, element := range world.Semantics.Elements {
		if element.Enabled && element.Scrollable {
			return true
		}
	}
	return false
}

func semanticOptionResolvableTargetCounts(snapshot *strategy.SemanticSnapshot) map[string]int {
	counts := map[string]int{}
	if snapshot == nil || snapshot.Truncated {
		return counts
	}
	for _, element := range snapshot.Elements {
		if !element.Enabled || element.Editable || (!element.Clickable && !element.Focusable) {
			continue
		}
		// Execution counts an element once even if more than one of its fields
		// equals the target, so preserve that contract while counting in O(n).
		values := map[string]struct{}{}
		for _, value := range []string{element.Text, element.Description, element.ResourceID} {
			if value != "" {
				values[value] = struct{}{}
			}
		}
		for value := range values {
			counts[value]++
		}
	}
	return counts
}

// NewSemanticCalibrationRecord captures the exact offered options and the
// independent typed terminal readback (including failed or missing readback)
// for one local semantic decision. It does not persist device text; callers
// must opt into the private writer explicitly.
func NewSemanticCalibrationRecord(world AgentWorld, suiteVersion, taskID, target, runID, representation, screenContext string, terminal SemanticCalibrationTerminal, locality string, inference *AgentInferenceEvidence) (SemanticCalibrationRecord, error) {
	if inference == nil || inference.Role != SemanticOptionRole || inference.ProviderCallsMade < 1 {
		return SemanticCalibrationRecord{}, errors.New("calibration requires an actual semantic-option provider call")
	}
	if strings.TrimSpace(inference.Provider) == "" || strings.TrimSpace(inference.Model) == "" || locality != "local" {
		return SemanticCalibrationRecord{}, errors.New("calibration requires explicit local provider and model identity")
	}
	if strings.TrimSpace(suiteVersion) == "" || strings.TrimSpace(taskID) == "" || strings.TrimSpace(target) == "" || strings.TrimSpace(runID) == "" {
		return SemanticCalibrationRecord{}, errors.New("calibration requires frozen task, target, suite, and run identities")
	}
	if representation != CalibrationGoalOnly && representation != CalibrationScreenAndGoal {
		return SemanticCalibrationRecord{}, fmt.Errorf("unsupported calibration representation %q", representation)
	}
	if strings.TrimSpace(world.Goal) == "" || world.Semantics == nil || world.Semantics.Truncated || world.Semantics.Source == "" || world.Semantics.ObservedAt.IsZero() || world.Semantics.FreshnessMS < 0 || world.Semantics.FreshnessMS > semanticCalibrationMaxAge.Milliseconds() {
		return SemanticCalibrationRecord{}, errors.New("calibration requires a fresh, complete, sourced semantic snapshot and goal")
	}
	if representation == CalibrationScreenAndGoal && strings.TrimSpace(screenContext) == "" {
		return SemanticCalibrationRecord{}, errors.New("screen-and-goal representation requires its exact screen context")
	}
	if terminal.Kind != "selected_control" || strings.TrimSpace(terminal.Expected) == "" {
		return SemanticCalibrationRecord{}, errors.New("calibration requires a typed selected_control terminal assertion")
	}
	set := buildSemanticOptionChoiceSet(world)
	if len(set.ControlOptionIDs) == 0 {
		return SemanticCalibrationRecord{}, errors.New("calibration snapshot offered no actionable semantic controls")
	}
	groundTruth := ""
	for _, id := range set.ControlOptionIDs {
		if set.ByID[id].Action == terminal.Expected {
			if groundTruth != "" {
				return SemanticCalibrationRecord{}, errors.New("terminal label maps to multiple opaque options")
			}
			groundTruth = id
		}
	}
	if groundTruth == "" {
		return SemanticCalibrationRecord{}, errors.New("typed terminal control was not offered in the captured option set")
	}
	validIDs := make(map[string]struct{}, len(set.OptionIDs))
	options := make([]SemanticCalibrationOption, 0, len(set.Options))
	for _, option := range set.Options {
		validIDs[option.GetLabel()] = struct{}{}
		options = append(options, SemanticCalibrationOption{ID: option.GetLabel(), Description: option.GetDescription()})
	}
	if inference.CandidateOptionID != "" {
		if _, ok := validIDs[inference.CandidateOptionID]; !ok {
			return SemanticCalibrationRecord{}, errors.New("model candidate was not in the captured option set")
		}
	}
	if inference.SelectedOptionID != "" {
		if _, ok := validIDs[inference.SelectedOptionID]; !ok {
			return SemanticCalibrationRecord{}, errors.New("accepted option was not in the captured option set")
		}
	}
	state := "The user wants to: " + strings.TrimSpace(world.Goal)
	if representation == CalibrationScreenAndGoal {
		state = "Current screen: " + strings.TrimSpace(screenContext) + ". " + state
	}
	setBytes, err := json.Marshal(options)
	if err != nil {
		return SemanticCalibrationRecord{}, fmt.Errorf("encode option set: %w", err)
	}
	setHash := sha256.Sum256(setBytes)
	inputProvenance := inference.InputProvenance
	if inputProvenance == "" {
		inputProvenance = "gateway_not_reported"
		if inference.InputTokens != nil {
			inputProvenance = "gateway_reported_source_unspecified"
		}
	}
	outputProvenance := inference.OutputProvenance
	if outputProvenance == "" {
		outputProvenance = "gateway_not_reported"
		if inference.OutputTokens != nil {
			outputProvenance = "gateway_reported_source_unspecified"
		}
	}
	costProvenance := inference.CostProvenance
	if costProvenance == "" {
		costProvenance = "gateway_not_reported"
		if inference.CostMicros != nil {
			costProvenance = "gateway_reported_basis_unspecified"
		}
	}
	record := SemanticCalibrationRecord{
		Schema: SemanticCalibrationSchema, SuiteVersion: suiteVersion, TaskID: taskID, Target: target, RunID: runID,
		Representation: representation, Goal: strings.TrimSpace(world.Goal), ScreenContext: screenContext, State: state,
		SnapshotSource: world.Semantics.Source, SnapshotObservedAt: world.Semantics.ObservedAt.UTC(), SnapshotFreshnessMS: world.Semantics.FreshnessMS,
		SnapshotElements: len(world.Semantics.Elements), SnapshotTruncated: world.Semantics.Truncated, Options: options,
		ExpectedOptionID: groundTruth, Terminal: terminal, TerminalVerified: terminal.Observed == terminal.Expected, Provider: inference.Provider, Model: inference.Model, Locality: locality,
		ProviderCalls: inference.ProviderCallsMade, Outcome: inference.Outcome, CandidateOptionID: inference.CandidateOptionID,
		SelectedOptionID: inference.SelectedOptionID, CandidateConfidence: inference.CandidateConfidence, AcceptanceThreshold: inference.AcceptanceThreshold,
		LatencyMS: inference.LatencyMS, ResidencyLeaseMS: inference.ResidencyLeaseMS, GatewayDecideMS: inference.GatewayDecideMS,
		DeadlineClass: inference.DeadlineClass, DeadlineMS: inference.DeadlineMS, InputTokens: inference.InputTokens, OutputTokens: inference.OutputTokens,
		CostMicros: inference.CostMicros, InputProvenance: inputProvenance, OutputProvenance: outputProvenance,
		CostProvenance: costProvenance, OptionSetSHA256: hex.EncodeToString(setHash[:]),
	}
	return record, nil
}

// WriteSemanticCalibrationRecord writes sensitive option text only to an
// owner-private directory and an exclusive 0600 file. The caller chooses this
// path explicitly; ordinary agent runs never invoke this writer.
func WriteSemanticCalibrationRecord(path string, record SemanticCalibrationRecord) error {
	if err := validateSemanticCalibrationRecord(record); err != nil {
		return err
	}
	if !filepath.IsAbs(path) {
		return errors.New("calibration record path must be absolute")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create private calibration directory: %w", err)
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("calibration directory must be a real private directory with no group/other access")
	}
	encoded, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return fmt.Errorf("encode calibration record: %w", err)
	}
	if len(encoded) > semanticCalibrationMaxBytes {
		return errors.New("calibration record exceeds the size limit")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return fmt.Errorf("create exclusive calibration record: %w", err)
	}
	removeOnFailure := true
	defer func() {
		_ = f.Close()
		if removeOnFailure {
			_ = os.Remove(path)
		}
	}()
	if _, err := f.Write(encoded); err != nil {
		return fmt.Errorf("write calibration record: %w", err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("sync calibration record: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close calibration record: %w", err)
	}
	removeOnFailure = false
	return nil
}

func validateSemanticCalibrationRecord(record SemanticCalibrationRecord) error {
	if record.Schema != SemanticCalibrationSchema || record.TaskID == "" || record.RunID == "" || record.SuiteVersion == "" || record.Target == "" || record.Locality != "local" {
		return errors.New("calibration record identity/schema is incomplete or non-local")
	}
	if record.SnapshotSource == "" || record.SnapshotObservedAt.IsZero() || record.SnapshotFreshnessMS < 0 || record.SnapshotFreshnessMS > semanticCalibrationMaxAge.Milliseconds() || record.SnapshotTruncated || len(record.Options) < 2 {
		return errors.New("calibration record lacks a complete fresh option snapshot")
	}
	if record.Terminal.Kind != "selected_control" || record.Terminal.Expected == "" || record.ExpectedOptionID == "" || record.TerminalVerified != (record.Terminal.Observed == record.Terminal.Expected) {
		return errors.New("calibration record lacks consistent typed terminal assertion/readback")
	}
	seen := map[string]struct{}{}
	goldFound := false
	for _, option := range record.Options {
		if option.ID == "" || option.Description == "" {
			return errors.New("calibration record has an incomplete offered option")
		}
		if _, exists := seen[option.ID]; exists {
			return errors.New("calibration record has duplicate option IDs")
		}
		seen[option.ID] = struct{}{}
		if option.ID == record.ExpectedOptionID {
			goldFound = true
		}
	}
	if !goldFound {
		return errors.New("typed terminal's expected option is absent from the offered set")
	}
	if record.Provider == "" || record.Model == "" || record.ProviderCalls < 1 {
		return errors.New("calibration record lacks accepted local inference identity")
	}
	if record.CandidateOptionID != "" {
		if _, ok := seen[record.CandidateOptionID]; !ok {
			return errors.New("calibration candidate is not offered")
		}
	}
	if record.SelectedOptionID != "" {
		if _, ok := seen[record.SelectedOptionID]; !ok {
			return errors.New("calibration accepted option is not offered")
		}
	}
	encoded, err := json.Marshal(record.Options)
	if err != nil {
		return err
	}
	hash := sha256.Sum256(encoded)
	if record.OptionSetSHA256 != hex.EncodeToString(hash[:]) {
		return errors.New("calibration option-set fingerprint does not match offered options")
	}
	return nil
}

// SemanticCalibrationRecordValid exposes the strict eligibility check to
// corpus loaders without returning or normalizing any screen text.
func SemanticCalibrationRecordValid(record SemanticCalibrationRecord) error {
	return validateSemanticCalibrationRecord(record)
}
