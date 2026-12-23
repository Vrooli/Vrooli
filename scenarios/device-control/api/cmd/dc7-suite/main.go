// dc7-suite executes the frozen DC7 task manifest through Device Control and
// writes one privacy-safe comparison row per route attempt.
package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/evidence"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/navigationmemory"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"go.yaml.in/yaml/v3"
)

type suite struct {
	Version       string            `yaml:"version"`
	Principles    []string          `yaml:"principles"`
	Routes        []string          `yaml:"routes"`
	Targets       []suiteTarget     `yaml:"targets"`
	Tasks         []task            `yaml:"tasks"`
	Substitutions []suiteSubstitute `yaml:"substitutions"`
}

type suiteSubstitute struct {
	OldTaskID       string `yaml:"old_task_id"`
	NewTaskID       string `yaml:"new_task_id"`
	OldGoal         string `yaml:"old_goal"`
	OldAssertion    string `yaml:"old_assertion"`
	NewGoal         string `yaml:"new_goal"`
	NewAssertion    string `yaml:"new_assertion"`
	ValidatedIn     string `yaml:"validated_in_suite"`
	ValidatedTaskID string `yaml:"validated_task_id"`
	Reason          string `yaml:"reason"`
}

type suiteTarget struct {
	ID           string `yaml:"id"`
	Class        string `yaml:"class"`
	Availability string `yaml:"availability"`
}

type targetBinding struct {
	DeviceID, HomePackage, SettingsPackage, YouTubePackage string
}

// targetMapFlag accepts repeatable TARGET=VALUE bindings for one-cohort runs.
type targetMapFlag map[string]string

func (m *targetMapFlag) Set(raw string) error {
	target, value, ok := strings.Cut(raw, "=")
	target, value = strings.TrimSpace(target), strings.TrimSpace(value)
	if !ok || target == "" || value == "" {
		return errors.New("expected TARGET=VALUE")
	}
	if *m == nil {
		*m = make(targetMapFlag)
	}
	if _, exists := (*m)[target]; exists {
		return fmt.Errorf("duplicate target binding for %q", target)
	}
	(*m)[target] = value
	return nil
}

func (m targetMapFlag) String() string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	values := make([]string, 0, len(keys))
	for _, key := range keys {
		values = append(values, key+"="+m[key])
	}
	return strings.Join(values, ",")
}

type task struct {
	ID                   string `yaml:"id"`
	Target               string `yaml:"target"`
	Start                string `yaml:"start"`
	StartPackage         string `yaml:"start_package,omitempty"`
	StartExpectedPackage string `yaml:"start_expected_package,omitempty"`
	ResetControl         string `yaml:"reset_control,omitempty"`
	StartSelectedControl string `yaml:"start_selected_control,omitempty"`
	StartMatch           string `yaml:"start_match,omitempty"`
	Goal                 string `yaml:"goal"`
	Assertion            string `yaml:"assertion"`
	Expected             string `yaml:"expected"`
	ExpectedFrom         string `yaml:"expected_from,omitempty"`
}

var suiteAndroidPackageName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)

type agentResponse struct {
	Agent control.AgentRun `json:"agent"`
}

type row struct {
	RunID, SuiteVersion, TaskID, Target, Route, AssertionKind, AssertionExpected                                                                                                   string
	AssertionObserved, StartFingerprint, EndFingerprint, FailureCode, EvidenceRef                                                                                                  string
	ServingBuildIdentity, ServingStartOperationID                                                                                                                                  string
	StartStateMatchFingerprint, EndStateMatchFingerprint                                                                                                                           string
	AnchorHashKeyID                                                                                                                                                                string
	StartAnchorHashes, EndAnchorHashes                                                                                                                                             []string
	StartAnchorCounts, EndAnchorCounts                                                                                                                                             navigationmemory.ComparisonAnchorCounts
	StartAssertionKind, StartAssertionExpected, StartAssertionObserved                                                                                                             string
	StartSelectedControlExpected, StartSelectedControlObserved                                                                                                                     string
	StartTargetUnselectedExpected, StartTargetUnselectedObserved                                                                                                                   string
	SemanticSource, ModelRoute, DecisionOutcome, InputTokenProvenance, OutputTokenProvenance, CostProvenance                                                                       string
	StateObservationSource, StateObservationPath, StateObservationStatus                                                                                                           string
	StateObservationFields                                                                                                                                                         []string
	SemanticDecisionDeadlines, FallbackOutcome                                                                                                                                     string
	SemanticResidencyLeaseEvents, SemanticResidencyModels, SemanticResidencyDigests, SemanticResidencyDecisionClasses, SemanticResidencyDeclaredVRAMBytes                          string
	SemanticResidencyResidentBeforeAcquire, SemanticResidencyMemoryObserved, SemanticResidencyEnsureMS, SemanticResidencyObservedVRAMBytes                                         string
	SemanticOptionIDs, CandidateOptionIDs, SelectedOptionIDs                                                                                                                       string
	SemanticCandidateConfidences, SemanticAcceptanceThresholds                                                                                                                     string
	SemanticCalibrationCaptureStatus                                                                                                                                               string
	SemanticResidencyLeaseKnown, SemanticGatewayDecideKnown, SemanticGatewayCallAttemptsKnown                                                                                      bool
	SemanticCalibrationRecordsWrittenKnown                                                                                                                                         bool
	SemanticOptionDecisionCountsKnown, RouteAttributionKnown                                                                                                                       bool
	CostBasis                                                                                                                                                                      string
	Success                                                                                                                                                                        bool
	DirectRouteStepsKnown, InferenceAttemptsKnown                                                                                                                                  bool
	Steps, WallMS, ObservationMS, ObservationFreshnessMS, DecisionMS, SemanticDecisionMS, FallbackPlannerMS, FallbackDeadlineMS, ActionMS, VerificationMS                          int64
	StateObservationMS                                                                                                                                                             int64
	SemanticResidencyLeaseMS, SemanticGatewayDecideMS                                                                                                                              int64
	SemanticOptionDecisionCalls, SemanticOptionGatewayAttempts, SemanticOptionSelections, SemanticOptionNonSelections                                                              int
	SemanticObservationCalls, SemanticEventChannelCalls, SemanticDumpFallbackCalls, SemanticUIAutomatorStandardCalls, SemanticUIAutomatorCompressedCalls, SemanticOtherSourceCalls int
	SemanticEventChannelObserveUS, SemanticUIAutomatorStandardObserveUS, SemanticUIAutomatorCompressedObserveUS, SemanticOtherSourceObserveUS                                      int64
	NavigationMemoryUS                                                                                                                                                             int64
	NavigationMemoryHit                                                                                                                                                            bool
	NavigationPathLength, InferenceAttempts, DirectRouteSteps, SemanticGatewayCallAttempts, SemanticCalibrationRecordsWritten                                                      int
	DirectTypedRouteAttempts, DirectHomeNavigationAttempts, DirectSemanticLabelMatches, NavigationMemoryReplayAttempts                                                             int
	StateObservationReads                                                                                                                                                          int
	ModelCalls                                                                                                                                                                     string
	InputTokens, OutputTokens, CostUSD                                                                                                                                             string
	CaptureReports                                                                                                                                                                 string
	CaptureImpact                                                                                                                                                                  string
}

type runner struct {
	client                                        *http.Client
	baseURL, deviceID, actor                      string
	servingBuildIdentity, servingStartOperationID string
	homePackage, settingsPackage, youtubePackage  string
	anchorDiagnosticKey                           []byte
	anchorHashKeyID                               string
	captureSemanticCalibration                    bool
	captureImpact                                 bool
	recordingSeconds                              int
	recordingRequireAudio                         bool
}

type servingIdentity struct {
	BuildIdentity    string `json:"build_identity"`
	StartOperationID string `json:"start_operation_id"`
	Readiness        bool   `json:"readiness"`
}

var header = []string{
	"run_id", "suite_version", "task_id", "target", "route", "attempt", "success", "assertion_kind", "assertion_expected", "assertion_observed",
	"steps", "wall_ms", "observation_ms", "observation_freshness_ms", "state_observation_ms", "state_observation_reads", "state_observation_source", "state_observation_path", "state_observation_status", "state_observation_fields", "decision_ms", "semantic_decision_ms", "semantic_residency_lease_ms", "semantic_residency_lease_events", "semantic_residency_models", "semantic_residency_digests", "semantic_residency_declared_vram_bytes", "semantic_residency_decision_classes", "semantic_residency_resident_before_acquire", "semantic_residency_memory_observed", "semantic_residency_ensure_ms", "semantic_residency_observed_vram_bytes", "semantic_gateway_decide_ms", "semantic_gateway_call_attempts", "semantic_candidate_confidences", "semantic_acceptance_thresholds", "semantic_decision_deadlines", "fallback_planner_ms", "fallback_deadline_ms", "fallback_outcome", "action_ms", "verification_ms", "semantic_source", "semantic_observation_calls", "semantic_event_channel_calls", "semantic_dump_fallback_calls", "semantic_uiautomator_standard_calls", "semantic_uiautomator_compressed_calls", "semantic_other_source_calls", "semantic_event_channel_observe_us", "semantic_uiautomator_standard_observe_us", "semantic_uiautomator_compressed_observe_us", "semantic_other_source_observe_us", "direct_route_steps", "direct_typed_route_attempts", "direct_home_navigation_attempts", "direct_semantic_label_matches", "navigation_memory_replay_attempts", "navigation_memory_hit", "navigation_path_length", "navigation_memory_us",
	"model_calls", "inference_attempts", "model_route", "decision_outcome", "semantic_calibration_capture_status", "semantic_calibration_records_written", "input_tokens", "input_tokens_provenance", "output_tokens", "output_tokens_provenance", "cost_usd", "cost_provenance", "cost_basis",
	"semantic_option_decisions", "semantic_option_gateway_attempts", "semantic_option_selected", "semantic_option_not_selected",
	"semantic_option_ids", "candidate_option_ids", "selected_option_ids",
	"start_state_fingerprint", "end_state_fingerprint", "start_state_match_fingerprint", "end_state_match_fingerprint",
	"anchor_hash_key_id", "start_match_anchor_count", "start_match_resource_id_anchor_count", "start_match_text_anchor_count", "start_match_description_anchor_count", "start_match_actionable_anchor_count", "start_match_selected_known_count", "start_match_checked_known_count", "start_match_anchor_hmacs",
	"end_match_anchor_count", "end_match_resource_id_anchor_count", "end_match_text_anchor_count", "end_match_description_anchor_count", "end_match_actionable_anchor_count", "end_match_selected_known_count", "end_match_checked_known_count", "end_match_anchor_hmacs",
	"start_assertion_kind", "start_assertion_expected", "start_assertion_observed", "start_selected_control_expected", "start_selected_control_observed", "start_target_unselected_expected", "start_target_unselected_observed", "failure_code", "evidence_ref", "capture_reports",
	"capture_impact",
	"serving_build_identity", "serving_start_operation_id",
}

type captureReportRecord struct {
	TargetClass         string                    `json:"target_class"`
	Source              string                    `json:"source"`
	Transport           string                    `json:"transport,omitempty"`
	Width               int                       `json:"width,omitempty"`
	Height              int                       `json:"height,omitempty"`
	FreshnessMS         *int64                    `json:"freshness_ms,omitempty"`
	FreshnessStatus     string                    `json:"freshness_status,omitempty"`
	FreshnessReason     string                    `json:"freshness_reason,omitempty"`
	RequestToVerifiedMS *int64                    `json:"request_to_verified_ms,omitempty"`
	VerificationStage   string                    `json:"verification_stage,omitempty"`
	FrameCount          *int                      `json:"frame_count,omitempty"`
	DurationMS          *int64                    `json:"duration_ms,omitempty"`
	EffectiveFPS        *float64                  `json:"effective_fps,omitempty"`
	AudioPreRollMS      *int64                    `json:"audio_pre_roll_ms,omitempty"`
	AudioMetricsStatus  string                    `json:"audio_metrics_status,omitempty"`
	AudioMetricsReason  string                    `json:"audio_metrics_reason,omitempty"`
	AudioRMSDBFS        *float64                  `json:"audio_rms_dbfs,omitempty"`
	AudioPeakSample     *int                      `json:"audio_peak_sample,omitempty"`
	DropAccounting      string                    `json:"drop_accounting"`
	DropCounterSource   string                    `json:"drop_counter_source,omitempty"`
	DropCounterScope    string                    `json:"drop_counter_scope,omitempty"`
	SourceFrames        *int                      `json:"source_frames,omitempty"`
	DroppedFrames       *int                      `json:"dropped_frames,omitempty"`
	DropReason          string                    `json:"drop_reason,omitempty"`
	AuxiliarySampler    *evidence.SamplerCounters `json:"auxiliary_sampler,omitempty"`
	EncodedTimeline     *evidence.VideoTimeline   `json:"encoded_timeline,omitempty"`
}

type captureImpactRecord struct {
	Phase                     string               `json:"phase"`
	Target                    string               `json:"target"`
	TaskID                    string               `json:"task_id"`
	Route                     string               `json:"route"`
	AgentRunID                string               `json:"agent_run_id,omitempty"`
	ActionVerified            bool                 `json:"action_verified"`
	ActionDisposition         string               `json:"action_disposition,omitempty"`
	CaptureDisposition        string               `json:"capture_disposition"`
	CaptureToActionStartMS    *int64               `json:"capture_to_action_start_ms,omitempty"`
	ActionToCaptureRequestMS  *int64               `json:"action_to_capture_request_ms,omitempty"`
	CaptureRequestToPersistMS *int64               `json:"capture_request_to_persist_ms,omitempty"`
	ArtifactPersisted         bool                 `json:"artifact_persisted"`
	Reason                    string               `json:"reason,omitempty"`
	Report                    *captureReportRecord `json:"report,omitempty"`
	captureCompletedAt        time.Time
}

func captureReportsJSON(references []evidence.Reference) string {
	reports := make([]captureReportRecord, 0)
	for _, ref := range references {
		if ref.Capture == nil {
			continue
		}
		capture := ref.Capture
		reports = append(reports, captureReportRecord{TargetClass: capture.TargetClass, Source: capture.Source, Transport: capture.Transport, Width: capture.Width, Height: capture.Height, FreshnessMS: capture.FreshnessMS, FreshnessStatus: capture.FreshnessStatus, FreshnessReason: capture.FreshnessReason, RequestToVerifiedMS: capture.RequestToVerifiedMS, VerificationStage: capture.VerificationStage, FrameCount: capture.FrameCount, DurationMS: capture.DurationMS, EffectiveFPS: capture.EffectiveFPS, AudioPreRollMS: capture.AudioPreRollMS, AudioMetricsStatus: capture.AudioMetricsStatus, AudioMetricsReason: capture.AudioMetricsReason, AudioRMSDBFS: capture.AudioRMSDBFS, AudioPeakSample: capture.AudioPeakSample, DropAccounting: capture.DropAccounting, DropCounterSource: capture.DropCounterSource, DropCounterScope: capture.DropCounterScope, SourceFrames: capture.SourceFrames, DroppedFrames: capture.DroppedFrames, DropReason: capture.DropReason, AuxiliarySampler: capture.AuxiliarySampler, EncodedTimeline: capture.EncodedTimeline})
	}
	encoded, err := json.Marshal(reports)
	if err != nil {
		return "[]"
	}
	return string(encoded)
}

func captureImpactsJSON(records []captureImpactRecord) string {
	if records == nil {
		records = []captureImpactRecord{}
	}
	encoded, err := json.Marshal(records)
	if err != nil {
		return "[]"
	}
	return string(encoded)
}

func launcherChangeTask(t task) bool {
	goal := strings.ToLower(strings.TrimSpace(t.Goal))
	return t.Start == "launcher" || goal == "return_home" || strings.HasPrefix(goal, "launch package:") || goal == "open_apps" || goal == "open_input_picker"
}

func captureReportForReference(refs []evidence.Reference) *captureReportRecord {
	for _, ref := range refs {
		if ref.Capture != nil {
			encoded := captureReportsJSON([]evidence.Reference{ref})
			var reports []captureReportRecord
			if json.Unmarshal([]byte(encoded), &reports) == nil && len(reports) > 0 {
				return &reports[0]
			}
		}
	}
	return nil
}

func capturePersisted(refs []evidence.Reference) bool {
	for _, ref := range refs {
		if ref.Capture != nil && ref.Capture.VerificationStage == "evidence_persisted" {
			return true
		}
	}
	return false
}

func main() {
	var suitePath, apiURL, deviceID, targetFilter, taskFilter, output, summaryOutput, compareWith string
	var expectedBuildIdentity, expectedStartOperationID string
	var anchorDiagnosticKeyPath string
	var coverageEvidence, coverageOutput, unrunReason string
	var homePackage, settingsPackage, youtubePackage string
	var targetDevices, targetHomePackages, targetSettingsPackages, targetYouTubePackages targetMapFlag
	var seed int64
	var execute, captureSemanticCalibration, captureImpact, recordingRequireAudio bool
	var recordingSeconds int
	flag.StringVar(&suitePath, "suite", "", "frozen suite YAML")
	flag.StringVar(&apiURL, "api", os.Getenv("DEVICE_CONTROL_API_URL"), "Device Control base URL")
	flag.StringVar(&expectedBuildIdentity, "expected-build-identity", "", "exact build_identity from the lifecycle-selected Device Control candidate; required for execution")
	flag.StringVar(&expectedStartOperationID, "expected-start-operation-id", "", "exact start_operation_id from the lifecycle-selected Device Control candidate; required for execution")
	flag.StringVar(&deviceID, "device", "", "exact Device Control device ID")
	flag.StringVar(&targetFilter, "target", "", "run only this suite target ID")
	flag.StringVar(&taskFilter, "task", "", "run only this exact task ID (diagnostic use)")
	flag.StringVar(&output, "out", "", "new CSV output path (must not exist)")
	flag.StringVar(&summaryOutput, "summary-out", "", "optional new Markdown comparison table path (must not exist)")
	flag.StringVar(&compareWith, "compare-with", "", "prior standard/compressed condition CSV to pair with this run (requires --summary-out)")
	flag.StringVar(&anchorDiagnosticKeyPath, "anchor-diagnostic-key", "", "private 32-byte key file for redacted per-anchor HMAC diagnostics; reuse it across paired conditions")
	flag.StringVar(&coverageEvidence, "coverage-evidence", "", "retained suite CSV for a complete offline manifest coverage matrix")
	flag.StringVar(&coverageOutput, "coverage-out", "", "new Markdown path for the offline complete coverage matrix")
	flag.StringVar(&unrunReason, "unrun-reason", "no retained result row for this manifest task/route in the selected evidence CSV", "reason to show for manifest task/route rows missing from retained evidence")
	flag.StringVar(&homePackage, "home-package", "", "exact launcher package observed in a fresh target inventory; required for safe reset and dynamic Home expectations")
	flag.StringVar(&settingsPackage, "settings-package", "com.android.settings", "settings package for settings start screens")
	flag.StringVar(&youtubePackage, "youtube-package", "", "verified YouTube package for YouTube start screens")
	flag.Var(&targetDevices, "target-device", "repeatable exact target binding TARGET=DEVICE_ID; use one per suite target for a multi-target cohort")
	flag.Var(&targetHomePackages, "target-home-package", "repeatable fresh inventory binding TARGET=HOME_PACKAGE; required for each selected target in a multi-target cohort")
	flag.Var(&targetSettingsPackages, "target-settings-package", "repeatable inventory binding TARGET=SETTINGS_PACKAGE; required when that target's selected tasks start in Settings")
	flag.Var(&targetYouTubePackages, "target-youtube-package", "repeatable inventory binding TARGET=YOUTUBE_PACKAGE; required when that target's selected tasks start in YouTube")
	flag.BoolVar(&captureSemanticCalibration, "capture-semantic-calibration", false, "opt into one private local semantic-option capture for the selected held-out task")
	flag.BoolVar(&captureImpact, "capture-impact", false, "capture local-only before/after screenshots around launcher-changing DC7 actions and report typed action/persistence impact; requires --execute --target and --task")
	flag.IntVar(&recordingSeconds, "recording-seconds", 0, "optionally request a bounded post-action recording (1..60 seconds) for the selected --target/--task")
	flag.BoolVar(&recordingRequireAudio, "require-audio", false, "require audio for --recording-seconds using the existing capture-owner contract")
	flag.Int64Var(&seed, "seed", 1201, "fixed seed for paired baseline/controller order")
	flag.BoolVar(&execute, "execute", false, "actuate devices; omission validates and prints the route plan only")
	flag.Parse()
	if suitePath == "" {
		fatalf("--suite is required")
	}
	data, err := os.ReadFile(suitePath)
	if err != nil {
		fatalf("read suite: %v", err)
	}
	var manifest suite
	if err := yaml.Unmarshal(data, &manifest); err != nil {
		fatalf("parse suite YAML: %v", err)
	}
	if targetFilter != "" && !manifestHasTarget(manifest, targetFilter) {
		fatalf("unknown target filter %q", targetFilter)
	}
	if err := validateSuite(manifest); err != nil {
		fatalf("validate suite: %v", err)
	}
	if coverageEvidence != "" || coverageOutput != "" {
		if coverageEvidence == "" || coverageOutput == "" || execute {
			fatalf("offline coverage requires --coverage-evidence and --coverage-out, and cannot use --execute")
		}
		evidenceRows, err := readCoverageEvidenceCSV(coverageEvidence)
		if err != nil {
			fatalf("read coverage evidence: %v", err)
		}
		file, err := os.OpenFile(coverageOutput, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			fatalf("create coverage matrix: %v", err)
		}
		if err := writeCoverageMatrix(file, manifest, evidenceRows, coverageEvidence, unrunReason); err != nil {
			_ = file.Close()
			fatalf("write coverage matrix: %v", err)
		}
		if err := file.Close(); err != nil {
			fatalf("close coverage matrix: %v", err)
		}
		fmt.Printf("wrote offline coverage matrix: tasks=%d route_rows=%d evidence_rows=%d; no device calls made\n", len(manifest.Tasks), len(manifest.Tasks)*len(manifest.Routes), len(evidenceRows))
		return
	}
	selected, err := resolveSelectedTasks(manifest, targetFilter, taskFilter, targetHomePackages, homePackage)
	if err != nil {
		fatalf("select tasks: %v", err)
	}
	if captureSemanticCalibration {
		if !execute || taskFilter == "" || targetFilter == "" || len(selected) != 1 {
			fatalf("--capture-semantic-calibration requires --execute and exactly one explicit --target/--task")
		}
		if selected[0].Assertion != "selected_control" {
			fatalf("semantic calibration requires a frozen selected_control terminal assertion")
		}
		if !slices.Contains(manifest.Routes, "decide_accurate_controller") {
			fatalf("semantic calibration requires the frozen decide_accurate_controller route")
		}
	}
	if recordingSeconds < 0 || recordingSeconds > 60 {
		fatalf("--recording-seconds must be between 0 and 60")
	}
	if recordingRequireAudio && recordingSeconds == 0 {
		fatalf("--require-audio requires --recording-seconds")
	}
	if recordingSeconds > 0 {
		captureImpact = true
	}
	if captureImpact && (!execute || targetFilter == "" || taskFilter == "" || len(selected) != 1) {
		fatalf("--capture-impact requires --execute and exactly one explicit --target/--task")
	}
	if captureImpact && recordingSeconds == 0 && !launcherChangeTask(selected[0]) {
		fatalf("--capture-impact without --recording-seconds requires a launcher-changing task")
	}
	if !execute {
		fmt.Printf("validated %d task(s), routes=%s, target_filter=%s; no device calls made\n", len(selected), strings.Join(manifest.Routes, ","), valueOrAllTargets(targetFilter))
		return
	}
	if output == "" || apiURL == "" {
		fatalf("--api and --out are required for execution")
	}
	if strings.TrimSpace(expectedBuildIdentity) == "" || strings.TrimSpace(expectedStartOperationID) == "" {
		fatalf("--expected-build-identity and --expected-start-operation-id are required for execution; source identity must come from the lifecycle-selected candidate")
	}
	bindings, err := buildTargetBindings(manifest, selected, targetDevices, targetHomePackages, targetSettingsPackages, targetYouTubePackages, deviceID, homePackage, settingsPackage, youtubePackage)
	if err != nil {
		fatalf("target bindings: %v", err)
	}
	servingIdentity, err := verifyServingIdentity(context.Background(), &http.Client{Timeout: 3 * time.Second}, strings.TrimRight(apiURL, "/"), servingIdentity{BuildIdentity: strings.TrimSpace(expectedBuildIdentity), StartOperationID: strings.TrimSpace(expectedStartOperationID)})
	if err != nil {
		fatalf("refuse suite before device calls: %v", err)
	}
	var anchorDiagnosticKey []byte
	if anchorDiagnosticKeyPath != "" {
		anchorDiagnosticKey, err = readAnchorDiagnosticKey(anchorDiagnosticKeyPath)
		if err != nil {
			fatalf("read anchor diagnostic key: %v", err)
		}
	}
	if compareWith != "" && len(anchorDiagnosticKey) < 32 {
		fatalf("--compare-with requires a private --anchor-diagnostic-key of at least 32 bytes")
	}
	var comparisonRows []row
	if compareWith != "" {
		if summaryOutput == "" {
			fatalf("--compare-with requires --summary-out")
		}
		comparisonRows, err = readComparisonRows(compareWith)
		if err != nil {
			fatalf("read comparison CSV before device calls: %v", err)
		}
		if err := validateComparisonRows(comparisonRows, manifest, anchorDiagnosticKey); err != nil {
			fatalf("validate comparison CSV before device calls: %v", err)
		}
		if err := validateComparisonServingIdentity(comparisonRows, servingIdentity); err != nil {
			fatalf("validate comparison serving identity before device calls: %v", err)
		}
	}
	file, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		fatalf("create output: %v", err)
	}
	defer file.Close()
	csvOut := csv.NewWriter(file)
	if err := csvOut.Write(header); err != nil {
		fatalf("write CSV header: %v", err)
	}
	client := &http.Client{Timeout: 2 * time.Minute}
	anchorHashKeyID := navigationmemory.ComparisonAnchorDiagnosticKeyID(anchorDiagnosticKey)
	baseRunner := runner{client: client, baseURL: strings.TrimRight(apiURL, "/"), actor: "dc7-suite", servingBuildIdentity: servingIdentity.BuildIdentity, servingStartOperationID: servingIdentity.StartOperationID, anchorDiagnosticKey: anchorDiagnosticKey, anchorHashKeyID: anchorHashKeyID, captureSemanticCalibration: captureSemanticCalibration, captureImpact: captureImpact, recordingSeconds: recordingSeconds, recordingRequireAudio: recordingRequireAudio}
	rng := rand.New(rand.NewSource(seed))
	allResults := make([]row, 0, len(selected)*len(manifest.Routes))
	for _, current := range selected {
		r := runnerForTarget(baseRunner, bindings[current.Target])
		routes := taskRouteSequence(manifest.Routes, rng)
		var frozenStart string
		for attempt, route := range routes {
			result := r.runTask(context.Background(), manifest.Version, current, route, frozenStart)
			if frozenStart == "" {
				if current.StartMatch == "actionable_controls" {
					frozenStart = result.StartStateMatchFingerprint
				} else {
					frozenStart = result.StartFingerprint
				}
			}
			if err := csvOut.Write(result.csvRecord(attempt + 1)); err != nil {
				fatalf("write result row: %v", err)
			}
			csvOut.Flush()
			if err := csvOut.Error(); err != nil {
				fatalf("flush result row: %v", err)
			}
			allResults = append(allResults, result)
			fmt.Printf("%s %-28s %-28s success=%t wall_ms=%d failure=%s\n", current.ID, route, result.RunID, result.Success, result.WallMS, result.FailureCode)
			if isHeldLeaseConflict(result) {
				fatalf("suite stopped after a shared input lease conflict; resolve the existing lease before resuming")
			}
		}
	}
	if compareWith != "" {
		if err := validateComparisonRows(allResults, manifest, anchorDiagnosticKey); err != nil {
			fatalf("refuse comparison summary with invalid current rows: %v", err)
		}
	}
	if summaryOutput != "" {
		summary, err := os.OpenFile(summaryOutput, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			fatalf("create summary: %v", err)
		}
		summaryTarget := valueOrAllTargets(targetFilter)
		if targetFilter == "" && len(bindings) == 1 {
			for target := range bindings {
				summaryTarget = target
			}
		}
		if err := writeScorecardSummary(summary, manifest.Version, summaryTarget, seed, len(selected), manifest.Routes, allResults); err != nil {
			_ = summary.Close()
			fatalf("write summary: %v", err)
		}
		if compareWith != "" {
			if err := writeObservationPairSummary(summary, compareWith, comparisonRows, allResults); err != nil {
				_ = summary.Close()
				fatalf("write observation pair summary: %v", err)
			}
		}
		if err := summary.Close(); err != nil {
			fatalf("close summary: %v", err)
		}
	}
}

func taskRouteSequence(manifestRoutes []string, rng *rand.Rand) []string {
	paired := pairedRoutes(manifestRoutes, rng)
	return append([]string{"direct"}, paired...)
}

func isHeldLeaseConflict(result row) bool {
	return result.FailureCode == "reset_failed" && strings.Contains(strings.ToLower(result.EvidenceRef), "already has a held lease")
}

// comparableObservationPair applies the measurement-only cross-source rule.
// Navigation replay continues using the stricter source-path Fingerprint.
func comparableObservationPair(left, right row) bool {
	return observationPairRejectReason(left, right) == ""
}

func observationPairRejectReason(left, right row) string {
	if left.TaskID == "" || left.TaskID != right.TaskID || left.Target != right.Target || left.Route != right.Route {
		return "task/target/route mismatch"
	}
	if left.StartStateMatchFingerprint == "" || left.StartStateMatchFingerprint != right.StartStateMatchFingerprint {
		return "semantic start key mismatch"
	}
	if left.StartAssertionKind != "foreground_package" || right.StartAssertionKind != "foreground_package" ||
		left.StartAssertionExpected == "" || left.StartAssertionExpected != right.StartAssertionExpected ||
		left.StartAssertionObserved != left.StartAssertionExpected || right.StartAssertionObserved != right.StartAssertionExpected {
		return "exact reset foreground assertion mismatch"
	}
	if left.StartSelectedControlExpected != right.StartSelectedControlExpected || left.StartSelectedControlObserved != right.StartSelectedControlObserved {
		return "selected-control reset assertion mismatch"
	}
	if left.StartSelectedControlExpected != "" && left.StartSelectedControlObserved != left.StartSelectedControlExpected {
		return "selected-control reset assertion mismatch"
	}
	if left.StartTargetUnselectedExpected != right.StartTargetUnselectedExpected || left.StartTargetUnselectedObserved != right.StartTargetUnselectedObserved {
		return "target-unselected reset assertion mismatch"
	}
	if left.StartTargetUnselectedExpected != "" && left.StartTargetUnselectedObserved != "unselected" {
		return "target was selected at reset"
	}
	if left.AssertionKind != right.AssertionKind || left.AssertionExpected == "" || left.AssertionExpected != right.AssertionExpected ||
		left.AssertionObserved != left.AssertionExpected || right.AssertionObserved != right.AssertionExpected || !left.Success || !right.Success {
		return "independent terminal assertion mismatch or failed route"
	}
	if !((left.SemanticSource == "uiautomator_dump" && right.SemanticSource == "uiautomator_dump_compressed") ||
		(left.SemanticSource == "uiautomator_dump_compressed" && right.SemanticSource == "uiautomator_dump")) {
		return "not a standard/compressed source pair"
	}
	return ""
}

func readComparisonRows(path string) ([]row, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	records, err := csv.NewReader(file).ReadAll()
	if err != nil {
		return nil, err
	}
	if len(records) < 2 {
		return nil, errors.New("comparison CSV has no result rows")
	}
	columns := make(map[string]int, len(records[0]))
	for i, name := range records[0] {
		name = strings.TrimSpace(name)
		if _, exists := columns[name]; exists {
			return nil, fmt.Errorf("comparison CSV has duplicate column %q", name)
		}
		columns[name] = i
	}
	required := []string{"suite_version", "task_id", "target", "route", "success", "assertion_kind", "assertion_expected", "assertion_observed", "wall_ms", "observation_ms", "decision_ms", "action_ms", "verification_ms", "semantic_source", "semantic_observation_calls", "semantic_event_channel_calls", "semantic_dump_fallback_calls", "semantic_uiautomator_standard_calls", "semantic_uiautomator_compressed_calls", "semantic_other_source_calls", "semantic_event_channel_observe_us", "semantic_uiautomator_standard_observe_us", "semantic_uiautomator_compressed_observe_us", "semantic_other_source_observe_us", "start_state_match_fingerprint", "end_state_match_fingerprint", "anchor_hash_key_id", "start_match_anchor_count", "start_match_resource_id_anchor_count", "start_match_text_anchor_count", "start_match_description_anchor_count", "start_match_actionable_anchor_count", "start_match_selected_known_count", "start_match_checked_known_count", "start_match_anchor_hmacs", "end_match_anchor_count", "end_match_resource_id_anchor_count", "end_match_text_anchor_count", "end_match_description_anchor_count", "end_match_actionable_anchor_count", "end_match_selected_known_count", "end_match_checked_known_count", "end_match_anchor_hmacs", "start_assertion_kind", "start_assertion_expected", "start_assertion_observed"}
	required = append(required, "serving_build_identity", "serving_start_operation_id")
	for _, name := range required {
		if _, ok := columns[name]; !ok {
			return nil, fmt.Errorf("comparison CSV is missing required column %q", name)
		}
	}
	value := func(record []string, name string) (string, error) {
		index := columns[name]
		if len(record) != len(records[0]) {
			return "", fmt.Errorf("comparison CSV row has %d fields, expected %d", len(record), len(records[0]))
		}
		return record[index], nil
	}
	parseInt := func(record []string, name string) (int64, error) {
		text, err := value(record, name)
		if err != nil {
			return 0, err
		}
		if strings.TrimSpace(text) == "" {
			return 0, nil
		}
		return strconv.ParseInt(text, 10, 64)
	}
	rows := make([]row, 0, len(records)-1)
	for line, record := range records[1:] {
		get := func(name string) string {
			index, ok := columns[name]
			if !ok || index >= len(record) {
				return ""
			}
			return record[index]
		}
		result := row{SuiteVersion: get("suite_version"), TaskID: get("task_id"), Target: get("target"), Route: get("route"), AssertionKind: get("assertion_kind"), AssertionExpected: get("assertion_expected"), AssertionObserved: get("assertion_observed"), SemanticSource: get("semantic_source"), StartStateMatchFingerprint: get("start_state_match_fingerprint"), EndStateMatchFingerprint: get("end_state_match_fingerprint"), AnchorHashKeyID: get("anchor_hash_key_id"), ServingBuildIdentity: get("serving_build_identity"), ServingStartOperationID: get("serving_start_operation_id"), StartAssertionKind: get("start_assertion_kind"), StartAssertionExpected: get("start_assertion_expected"), StartAssertionObserved: get("start_assertion_observed"), StartSelectedControlExpected: get("start_selected_control_expected"), StartSelectedControlObserved: get("start_selected_control_observed"), StartTargetUnselectedExpected: get("start_target_unselected_expected"), StartTargetUnselectedObserved: get("start_target_unselected_observed"), SemanticResidencyLeaseEvents: get("semantic_residency_lease_events"), SemanticResidencyModels: get("semantic_residency_models"), SemanticResidencyDigests: get("semantic_residency_digests"), SemanticResidencyDeclaredVRAMBytes: get("semantic_residency_declared_vram_bytes"), SemanticResidencyDecisionClasses: get("semantic_residency_decision_classes"), SemanticResidencyResidentBeforeAcquire: get("semantic_residency_resident_before_acquire"), SemanticResidencyMemoryObserved: get("semantic_residency_memory_observed"), SemanticResidencyEnsureMS: get("semantic_residency_ensure_ms"), SemanticResidencyObservedVRAMBytes: get("semantic_residency_observed_vram_bytes")}
		result.SemanticCandidateConfidences = get("semantic_candidate_confidences")
		result.SemanticAcceptanceThresholds = get("semantic_acceptance_thresholds")
		result.SemanticResidencyLeaseKnown = hasCSVColumn(columns, "semantic_residency_lease_ms") && get("semantic_residency_lease_ms") != ""
		result.SemanticGatewayDecideKnown = hasCSVColumn(columns, "semantic_gateway_decide_ms") && get("semantic_gateway_decide_ms") != ""
		result.SemanticGatewayCallAttemptsKnown = hasCSVColumn(columns, "semantic_gateway_call_attempts") && get("semantic_gateway_call_attempts") != ""
		for name, destination := range map[string]*int{"semantic_observation_calls": &result.SemanticObservationCalls, "semantic_event_channel_calls": &result.SemanticEventChannelCalls, "semantic_dump_fallback_calls": &result.SemanticDumpFallbackCalls, "semantic_uiautomator_standard_calls": &result.SemanticUIAutomatorStandardCalls, "semantic_uiautomator_compressed_calls": &result.SemanticUIAutomatorCompressedCalls, "semantic_other_source_calls": &result.SemanticOtherSourceCalls} {
			parsed, err := strconv.Atoi(get(name))
			if err != nil || parsed < 0 {
				return nil, fmt.Errorf("comparison CSV line %d %s: expected nonnegative integer", line+2, name)
			}
			*destination = parsed
		}
		for name, destination := range map[string]*int{
			"start_match_anchor_count": &result.StartAnchorCounts.Total, "start_match_resource_id_anchor_count": &result.StartAnchorCounts.ResourceID, "start_match_text_anchor_count": &result.StartAnchorCounts.Text, "start_match_description_anchor_count": &result.StartAnchorCounts.Description, "start_match_actionable_anchor_count": &result.StartAnchorCounts.Actionable, "start_match_selected_known_count": &result.StartAnchorCounts.SelectedKnown, "start_match_checked_known_count": &result.StartAnchorCounts.CheckedKnown,
			"end_match_anchor_count": &result.EndAnchorCounts.Total, "end_match_resource_id_anchor_count": &result.EndAnchorCounts.ResourceID, "end_match_text_anchor_count": &result.EndAnchorCounts.Text, "end_match_description_anchor_count": &result.EndAnchorCounts.Description, "end_match_actionable_anchor_count": &result.EndAnchorCounts.Actionable, "end_match_selected_known_count": &result.EndAnchorCounts.SelectedKnown, "end_match_checked_known_count": &result.EndAnchorCounts.CheckedKnown,
		} {
			parsed, err := strconv.Atoi(get(name))
			if err != nil || parsed < 0 {
				return nil, fmt.Errorf("comparison CSV line %d %s: expected nonnegative integer", line+2, name)
			}
			*destination = parsed
		}
		if err := json.Unmarshal([]byte(get("start_match_anchor_hmacs")), &result.StartAnchorHashes); err != nil {
			return nil, fmt.Errorf("comparison CSV line %d start anchor HMACs: %w", line+2, err)
		}
		if err := json.Unmarshal([]byte(get("end_match_anchor_hmacs")), &result.EndAnchorHashes); err != nil {
			return nil, fmt.Errorf("comparison CSV line %d end anchor HMACs: %w", line+2, err)
		}
		if result.Success, err = strconv.ParseBool(get("success")); err != nil {
			return nil, fmt.Errorf("comparison CSV line %d success: %w", line+2, err)
		}
		for name, destination := range map[string]*int64{"wall_ms": &result.WallMS, "observation_ms": &result.ObservationMS, "decision_ms": &result.DecisionMS, "action_ms": &result.ActionMS, "verification_ms": &result.VerificationMS, "semantic_event_channel_observe_us": &result.SemanticEventChannelObserveUS, "semantic_uiautomator_standard_observe_us": &result.SemanticUIAutomatorStandardObserveUS, "semantic_uiautomator_compressed_observe_us": &result.SemanticUIAutomatorCompressedObserveUS, "semantic_other_source_observe_us": &result.SemanticOtherSourceObserveUS, "semantic_residency_lease_ms": &result.SemanticResidencyLeaseMS, "semantic_gateway_decide_ms": &result.SemanticGatewayDecideMS} {
			parsed, err := parseInt(record, name)
			if err != nil {
				return nil, fmt.Errorf("comparison CSV line %d %s: %w", line+2, name, err)
			}
			*destination = parsed
		}
		if hasCSVColumn(columns, "navigation_memory_us") && get("navigation_memory_us") != "" {
			parsed, err := strconv.ParseInt(get("navigation_memory_us"), 10, 64)
			if err != nil || parsed < 0 {
				return nil, fmt.Errorf("comparison CSV line %d navigation_memory_us: expected nonnegative integer", line+2)
			}
			result.NavigationMemoryUS = parsed
		}
		if hasCSVColumn(columns, "semantic_gateway_call_attempts") && get("semantic_gateway_call_attempts") != "" {
			parsed, err := strconv.Atoi(get("semantic_gateway_call_attempts"))
			if err != nil || parsed < 0 {
				return nil, fmt.Errorf("comparison CSV line %d semantic_gateway_call_attempts: expected nonnegative integer", line+2)
			}
			result.SemanticGatewayCallAttempts = parsed
		}
		rows = append(rows, result)
	}
	return rows, nil
}

func readAnchorDiagnosticKey(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("key file must be regular and private (mode 0600 or stricter)")
	}
	key, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(key) < 32 {
		return nil, errors.New("key file must contain at least 32 random bytes")
	}
	return key, nil
}

func validateComparisonRows(rows []row, manifest suite, diagnosticKey []byte) error {
	keyID := navigationmemory.ComparisonAnchorDiagnosticKeyID(diagnosticKey)
	if keyID == "" {
		return errors.New("private anchor diagnostic key is unavailable")
	}
	tasks := make(map[string]task, len(manifest.Tasks))
	for _, current := range manifest.Tasks {
		tasks[current.ID] = current
	}
	routes := make(map[string]bool, len(manifest.Routes))
	for _, route := range manifest.Routes {
		routes[route] = true
	}
	for index, result := range rows {
		line := index + 2
		if result.SuiteVersion != manifest.Version {
			return fmt.Errorf("comparison CSV line %d suite version %q does not match frozen %q", line, result.SuiteVersion, manifest.Version)
		}
		frozenTask, ok := tasks[result.TaskID]
		if !ok || result.Target != frozenTask.Target {
			return fmt.Errorf("comparison CSV line %d task/target is outside the frozen manifest", line)
		}
		if !routes[result.Route] {
			return fmt.Errorf("comparison CSV line %d route %q is outside the frozen manifest", line, result.Route)
		}
		if result.AssertionKind != frozenTask.Assertion || result.AssertionExpected != frozenTask.Expected {
			return fmt.Errorf("comparison CSV line %d terminal assertion differs from the frozen manifest", line)
		}
		if result.Success && result.AssertionObserved != result.AssertionExpected {
			return fmt.Errorf("comparison CSV line %d marks a route successful without the exact terminal assertion", line)
		}
		if result.SemanticSource == "" {
			if result.Success {
				return fmt.Errorf("comparison CSV line %d successful row has no semantic source", line)
			}
		} else if !knownSemanticSource(result.SemanticSource) {
			return fmt.Errorf("comparison CSV line %d has unknown semantic source %q", line, result.SemanticSource)
		}
		if result.AnchorHashKeyID != keyID {
			return fmt.Errorf("comparison CSV line %d anchor HMAC key id does not match this run", line)
		}
		if result.StartAnchorCounts.Total != len(result.StartAnchorHashes) {
			return fmt.Errorf("comparison CSV line %d start anchor count does not match redacted HMAC count", line)
		}
		if result.EndAnchorCounts.Total != len(result.EndAnchorHashes) {
			return fmt.Errorf("comparison CSV line %d end anchor count does not match redacted HMAC count", line)
		}
		for _, counts := range []navigationmemory.ComparisonAnchorCounts{result.StartAnchorCounts, result.EndAnchorCounts} {
			if counts.ResourceID > counts.Total || counts.Text > counts.Total || counts.Description > counts.Total || counts.Actionable > counts.Total || counts.SelectedKnown > counts.Total || counts.CheckedKnown > counts.Total {
				return fmt.Errorf("comparison CSV line %d has anchor category count greater than total", line)
			}
		}
		sourceTotal := result.SemanticEventChannelCalls + result.SemanticUIAutomatorStandardCalls + result.SemanticUIAutomatorCompressedCalls + result.SemanticOtherSourceCalls
		if sourceTotal != result.SemanticObservationCalls || result.SemanticDumpFallbackCalls != result.SemanticUIAutomatorStandardCalls+result.SemanticUIAutomatorCompressedCalls {
			return fmt.Errorf("comparison CSV line %d semantic source call counts are inconsistent", line)
		}
		for _, metric := range []struct {
			calls     int
			elapsedUS int64
		}{
			{result.SemanticEventChannelCalls, result.SemanticEventChannelObserveUS},
			{result.SemanticUIAutomatorStandardCalls, result.SemanticUIAutomatorStandardObserveUS},
			{result.SemanticUIAutomatorCompressedCalls, result.SemanticUIAutomatorCompressedObserveUS},
			{result.SemanticOtherSourceCalls, result.SemanticOtherSourceObserveUS},
		} {
			if metric.elapsedUS < 0 || (metric.calls == 0 && metric.elapsedUS != 0) {
				return fmt.Errorf("comparison CSV line %d semantic source latency is invalid", line)
			}
		}
		for index, fingerprint := range []string{result.StartStateMatchFingerprint, result.EndStateMatchFingerprint} {
			if fingerprint != "" && !validSHA256Hex(fingerprint) {
				return fmt.Errorf("comparison CSV line %d has an invalid semantic fingerprint", line)
			}
			anchorMACs := result.StartAnchorHashes
			if index == 1 {
				anchorMACs = result.EndAnchorHashes
			}
			if fingerprint != "" && fingerprint != navigationmemory.ComparisonAnchorFingerprintFromMACs(diagnosticKey, anchorMACs) {
				return fmt.Errorf("comparison CSV line %d semantic fingerprint does not match its redacted anchor HMACs", line)
			}
		}
		if result.Success && (result.StartStateMatchFingerprint == "" || result.EndStateMatchFingerprint == "") {
			return fmt.Errorf("comparison CSV line %d successful row is missing start/end semantic keys", line)
		}
		for _, digest := range append(append([]string{}, result.StartAnchorHashes...), result.EndAnchorHashes...) {
			if !validSHA256Hex(digest) {
				return fmt.Errorf("comparison CSV line %d contains an invalid redacted anchor HMAC", line)
			}
		}
	}
	return nil
}

func validateComparisonServingIdentity(rows []row, expected servingIdentity) error {
	if len(rows) == 0 {
		return errors.New("comparison CSV has no rows to bind to a serving identity")
	}
	for index, result := range rows {
		line := index + 2
		if result.ServingBuildIdentity == "" || result.ServingStartOperationID == "" {
			return fmt.Errorf("comparison CSV line %d has no retained serving identity; rerun the comparison with the current suite runner", line)
		}
		if result.ServingBuildIdentity != expected.BuildIdentity || result.ServingStartOperationID != expected.StartOperationID {
			return fmt.Errorf("comparison CSV line %d serving identity differs from the lifecycle-selected candidate", line)
		}
	}
	return nil
}

func knownSemanticSource(source string) bool {
	switch source {
	case "uiautomator_dump", "uiautomator_dump_compressed", "accessibility_event_channel":
		return true
	default:
		return false
	}
}

func validSHA256Hex(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// readCoverageEvidenceCSV tolerates older retained cohorts. Missing columns
// remain unknown in the matrix rather than being filled with zero values.
func readCoverageEvidenceCSV(path string) ([]row, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	records, err := csv.NewReader(file).ReadAll()
	if err != nil {
		return nil, err
	}
	if len(records) < 1 {
		return nil, errors.New("coverage CSV has no header")
	}
	columns := make(map[string]int, len(records[0]))
	for i, name := range records[0] {
		columns[strings.TrimSpace(name)] = i
	}
	for _, name := range []string{"task_id", "target", "route", "success"} {
		if _, ok := columns[name]; !ok {
			return nil, fmt.Errorf("coverage CSV is missing required column %q", name)
		}
	}
	rows := make([]row, 0, len(records)-1)
	for line, record := range records[1:] {
		if len(record) != len(records[0]) {
			return nil, fmt.Errorf("coverage CSV line %d has %d fields, expected %d", line+2, len(record), len(records[0]))
		}
		get := func(name string) string {
			index, ok := columns[name]
			if !ok || index >= len(record) {
				return ""
			}
			return strings.TrimSpace(record[index])
		}
		parseInt := func(name string) (int64, error) {
			value := get(name)
			if value == "" {
				return 0, nil
			}
			parsed, parseErr := strconv.ParseInt(value, 10, 64)
			if parseErr != nil {
				return 0, fmt.Errorf("coverage CSV line %d %s: %w", line+2, name, parseErr)
			}
			return parsed, nil
		}
		result := row{
			RunID: get("run_id"), SuiteVersion: get("suite_version"), TaskID: get("task_id"), Target: get("target"), Route: get("route"),
			ServingBuildIdentity: get("serving_build_identity"), ServingStartOperationID: get("serving_start_operation_id"),
			AssertionKind: get("assertion_kind"), AssertionExpected: get("assertion_expected"), AssertionObserved: get("assertion_observed"),
			StartFingerprint: get("start_state_fingerprint"), EndFingerprint: get("end_state_fingerprint"),
			StartStateMatchFingerprint: get("start_state_match_fingerprint"), EndStateMatchFingerprint: get("end_state_match_fingerprint"),
			StartAssertionKind: get("start_assertion_kind"), StartAssertionExpected: get("start_assertion_expected"), StartAssertionObserved: get("start_assertion_observed"),
			StartSelectedControlExpected: get("start_selected_control_expected"), StartSelectedControlObserved: get("start_selected_control_observed"),
			StartTargetUnselectedExpected: get("start_target_unselected_expected"), StartTargetUnselectedObserved: get("start_target_unselected_observed"),
			FailureCode: get("failure_code"), EvidenceRef: get("evidence_ref"), CaptureReports: get("capture_reports"), CaptureImpact: get("capture_impact"), SemanticSource: get("semantic_source"),
			ModelRoute: get("model_route"), ModelCalls: get("model_calls"), DecisionOutcome: get("decision_outcome"),
			InputTokens: get("input_tokens"), InputTokenProvenance: get("input_tokens_provenance"),
			OutputTokens: get("output_tokens"), OutputTokenProvenance: get("output_tokens_provenance"),
			CostUSD: get("cost_usd"), CostProvenance: get("cost_provenance"), CostBasis: get("cost_basis"),
			SemanticDecisionDeadlines: get("semantic_decision_deadlines"), FallbackOutcome: get("fallback_outcome"),
			SemanticResidencyLeaseEvents: get("semantic_residency_lease_events"), SemanticResidencyModels: get("semantic_residency_models"),
			SemanticResidencyDigests: get("semantic_residency_digests"), SemanticResidencyDeclaredVRAMBytes: get("semantic_residency_declared_vram_bytes"),
			SemanticResidencyDecisionClasses:       get("semantic_residency_decision_classes"),
			SemanticResidencyResidentBeforeAcquire: get("semantic_residency_resident_before_acquire"), SemanticResidencyMemoryObserved: get("semantic_residency_memory_observed"),
			SemanticResidencyEnsureMS: get("semantic_residency_ensure_ms"), SemanticResidencyObservedVRAMBytes: get("semantic_residency_observed_vram_bytes"),
			SemanticOptionIDs: get("semantic_option_ids"), CandidateOptionIDs: get("candidate_option_ids"), SelectedOptionIDs: get("selected_option_ids"),
			SemanticCandidateConfidences: get("semantic_candidate_confidences"), SemanticAcceptanceThresholds: get("semantic_acceptance_thresholds"),
			SemanticOptionDecisionCountsKnown: hasCSVColumn(columns, "semantic_option_decisions") && hasCSVColumn(columns, "semantic_option_gateway_attempts") && hasCSVColumn(columns, "semantic_option_selected") && hasCSVColumn(columns, "semantic_option_not_selected") && get("semantic_option_decisions") != "" && get("semantic_option_gateway_attempts") != "" && get("semantic_option_selected") != "" && get("semantic_option_not_selected") != "",
			RouteAttributionKnown:             hasCSVColumn(columns, "direct_typed_route_attempts") && hasCSVColumn(columns, "direct_home_navigation_attempts") && hasCSVColumn(columns, "direct_semantic_label_matches") && hasCSVColumn(columns, "navigation_memory_replay_attempts") && get("direct_typed_route_attempts") != "" && get("direct_home_navigation_attempts") != "" && get("direct_semantic_label_matches") != "" && get("navigation_memory_replay_attempts") != "",
			StateObservationSource:            get("state_observation_source"), StateObservationPath: get("state_observation_path"),
			StateObservationStatus:           get("state_observation_status"),
			SemanticResidencyLeaseKnown:      hasCSVColumn(columns, "semantic_residency_lease_ms") && get("semantic_residency_lease_ms") != "",
			SemanticGatewayDecideKnown:       hasCSVColumn(columns, "semantic_gateway_decide_ms") && get("semantic_gateway_decide_ms") != "",
			SemanticGatewayCallAttemptsKnown: hasCSVColumn(columns, "semantic_gateway_call_attempts") && get("semantic_gateway_call_attempts") != "",
			DirectRouteStepsKnown:            hasCSVColumn(columns, "direct_route_steps") && get("direct_route_steps") != "",
			InferenceAttemptsKnown:           hasCSVColumn(columns, "inference_attempts") && get("inference_attempts") != "",
		}
		if result.Success, err = strconv.ParseBool(get("success")); err != nil {
			return nil, fmt.Errorf("coverage CSV line %d success: %w", line+2, err)
		}
		for name, destination := range map[string]*int64{
			"steps": &result.Steps, "wall_ms": &result.WallMS, "observation_ms": &result.ObservationMS,
			"observation_freshness_ms": &result.ObservationFreshnessMS, "decision_ms": &result.DecisionMS,
			"semantic_decision_ms": &result.SemanticDecisionMS, "fallback_planner_ms": &result.FallbackPlannerMS,
			"state_observation_ms":        &result.StateObservationMS,
			"semantic_residency_lease_ms": &result.SemanticResidencyLeaseMS, "semantic_gateway_decide_ms": &result.SemanticGatewayDecideMS,
			"fallback_deadline_ms": &result.FallbackDeadlineMS, "action_ms": &result.ActionMS, "verification_ms": &result.VerificationMS,
			"navigation_memory_us": &result.NavigationMemoryUS,
		} {
			parsed, parseErr := parseInt(name)
			if parseErr != nil {
				return nil, parseErr
			}
			*destination = parsed
		}
		for name, destination := range map[string]*int{
			"semantic_option_decisions": &result.SemanticOptionDecisionCalls, "semantic_option_gateway_attempts": &result.SemanticOptionGatewayAttempts,
			"semantic_option_selected": &result.SemanticOptionSelections, "semantic_option_not_selected": &result.SemanticOptionNonSelections,
			"direct_typed_route_attempts": &result.DirectTypedRouteAttempts, "direct_home_navigation_attempts": &result.DirectHomeNavigationAttempts,
			"direct_semantic_label_matches": &result.DirectSemanticLabelMatches, "navigation_memory_replay_attempts": &result.NavigationMemoryReplayAttempts,
		} {
			parsed, parseErr := parseInt(name)
			if parseErr != nil {
				return nil, parseErr
			}
			if parsed < 0 {
				return nil, fmt.Errorf("coverage CSV line %d %s: expected a nonnegative integer", line+2, name)
			}
			*destination = int(parsed)
		}
		if value := get("direct_route_steps"); value != "" {
			parsed, parseErr := strconv.Atoi(value)
			if parseErr != nil {
				return nil, fmt.Errorf("coverage CSV line %d direct_route_steps: %w", line+2, parseErr)
			}
			result.DirectRouteSteps = parsed
		}
		if value := get("inference_attempts"); value != "" {
			parsed, parseErr := strconv.Atoi(value)
			if parseErr != nil {
				return nil, fmt.Errorf("coverage CSV line %d inference_attempts: %w", line+2, parseErr)
			}
			result.InferenceAttempts = parsed
		}
		if value := get("semantic_gateway_call_attempts"); value != "" {
			parsed, parseErr := strconv.Atoi(value)
			if parseErr != nil || parsed < 0 {
				return nil, fmt.Errorf("coverage CSV line %d semantic_gateway_call_attempts: invalid non-negative integer %q", line+2, value)
			}
			result.SemanticGatewayCallAttempts = parsed
		}
		if value := get("state_observation_reads"); value != "" {
			parsed, parseErr := strconv.Atoi(value)
			if parseErr != nil || parsed < 0 {
				return nil, fmt.Errorf("coverage CSV line %d state_observation_reads: invalid non-negative integer %q", line+2, value)
			}
			result.StateObservationReads = parsed
		}
		if value := get("state_observation_fields"); value != "" {
			if err := json.Unmarshal([]byte(value), &result.StateObservationFields); err != nil {
				return nil, fmt.Errorf("coverage CSV line %d state_observation_fields: %w", line+2, err)
			}
		}
		rows = append(rows, result)
	}
	return rows, nil
}

func hasCSVColumn(columns map[string]int, name string) bool {
	_, ok := columns[name]
	return ok
}

type coverageCell struct {
	Task      task
	Route     string
	Status    string
	Attempted string
	Reason    string
	Result    *row
}

func coverageEvidenceKey(taskID, target, route string) string {
	return taskID + "\x00" + target + "\x00" + route
}

func makeCoverageCell(t task, route, missingReason string, matches []row) coverageCell {
	cell := coverageCell{Task: t, Route: route}
	switch len(matches) {
	case 0:
		cell.Status, cell.Attempted, cell.Reason = "unrun/unsupported", "no", strings.TrimSpace(missingReason)
		if cell.Reason == "" {
			cell.Reason = "no retained result row for this task/device/route"
		}
		return cell
	case 1:
		cell.Result = &matches[0]
	default:
		cell.Status, cell.Attempted = "unrun/unsupported", "unknown"
		cell.Reason = fmt.Sprintf("ambiguous evidence: %d retained rows share this task/device/route key", len(matches))
		return cell
	}
	evidence := matches[0]
	if evidence.FailureCode == "operator_authorization_required" || evidence.FailureCode == "unsupported_route" {
		cell.Status, cell.Attempted = "unrun/unsupported", "no"
		cell.Reason = strings.TrimSpace(evidence.EvidenceRef)
		if cell.Reason == "" {
			cell.Reason = evidence.FailureCode
		}
		return cell
	}
	cell.Attempted = "yes"
	if evidence.Success {
		if evidence.AssertionKind != t.Assertion || evidence.AssertionExpected != t.Expected || evidence.AssertionObserved != t.Expected {
			cell.Status = "failed"
			cell.Reason = fmt.Sprintf("success flag conflicts with manifest typed terminal: expected %s=%q, recorded %s=%q", t.Assertion, t.Expected, evidence.AssertionKind, evidence.AssertionObserved)
			return cell
		}
		cell.Status, cell.Reason = "passed", "typed terminal exactly matched manifest"
		return cell
	}
	cell.Status = "failed"
	cell.Reason = strings.TrimSpace(evidence.FailureCode)
	if cell.Reason == "" {
		cell.Reason = "retained route row failed without a failure code"
	}
	if evidence.AssertionObserved != "" && evidence.AssertionObserved != t.Expected {
		cell.Reason += fmt.Sprintf("; observed terminal %q did not match %q", evidence.AssertionObserved, t.Expected)
	}
	return cell
}

func comparableAgentRoutePair(left, right row) (bool, string) {
	var reasons []string
	if left.TaskID == "" || left.TaskID != right.TaskID || left.Target != right.Target {
		reasons = append(reasons, "task/device identity mismatch")
	}
	if left.Route == "" || right.Route == "" || left.Route == right.Route {
		reasons = append(reasons, "route identity mismatch")
	}
	if left.StartStateMatchFingerprint == "" || right.StartStateMatchFingerprint == "" {
		reasons = append(reasons, "source-independent reset key missing")
	} else if left.StartStateMatchFingerprint != right.StartStateMatchFingerprint {
		reasons = append(reasons, "reset key mismatch")
	}
	if left.StartAssertionKind != "foreground_package" || right.StartAssertionKind != "foreground_package" ||
		left.StartAssertionExpected == "" || left.StartAssertionExpected != right.StartAssertionExpected ||
		left.StartAssertionObserved != left.StartAssertionExpected || right.StartAssertionObserved != right.StartAssertionExpected {
		reasons = append(reasons, "exact reset-package assertion missing or mismatched")
	}
	if left.StartSelectedControlExpected != right.StartSelectedControlExpected || left.StartSelectedControlObserved != right.StartSelectedControlObserved ||
		left.StartSelectedControlExpected != "" && left.StartSelectedControlObserved != left.StartSelectedControlExpected {
		reasons = append(reasons, "selected-control reset assertion mismatch")
	}
	if left.StartTargetUnselectedExpected != right.StartTargetUnselectedExpected || left.StartTargetUnselectedObserved != right.StartTargetUnselectedObserved ||
		left.StartTargetUnselectedExpected != "" && left.StartTargetUnselectedObserved != "unselected" {
		reasons = append(reasons, "target-unselected reset assertion mismatch")
	}
	if left.SemanticSource == "" || right.SemanticSource == "" {
		reasons = append(reasons, "semantic source missing")
	} else if left.SemanticSource != right.SemanticSource {
		reasons = append(reasons, "semantic source mismatch")
	}
	if left.AssertionKind == "" || left.AssertionKind != right.AssertionKind || left.AssertionExpected == "" || left.AssertionExpected != right.AssertionExpected ||
		left.AssertionObserved != left.AssertionExpected || right.AssertionObserved != right.AssertionExpected || !left.Success || !right.Success {
		reasons = append(reasons, "typed terminal mismatch or failed outcome")
	}
	if len(reasons) > 0 {
		return false, "excluded: " + strings.Join(reasons, "; ")
	}
	return true, "eligible: exact task, reset, semantic source and typed terminal match"
}

func comparableAgentTaskPair(left, right row, frozen task) (bool, string) {
	eligible, reason := comparableAgentRoutePair(left, right)
	if !eligible {
		return false, reason
	}
	if left.AssertionKind != frozen.Assertion || right.AssertionKind != frozen.Assertion ||
		left.AssertionExpected != frozen.Expected || right.AssertionExpected != frozen.Expected ||
		left.AssertionObserved != frozen.Expected || right.AssertionObserved != frozen.Expected {
		return false, "excluded: terminal does not match frozen manifest assertion"
	}
	return true, "eligible: exact task, reset, semantic source and frozen typed terminal match"
}

func writeCoverageMatrix(w io.Writer, manifest suite, evidenceRows []row, evidencePath, missingReason string) error {
	index := map[string][]row{}
	for _, result := range evidenceRows {
		index[coverageEvidenceKey(result.TaskID, result.Target, result.Route)] = append(index[coverageEvidenceKey(result.TaskID, result.Target, result.Route)], result)
	}
	cells := make([]coverageCell, 0, len(manifest.Tasks)*len(manifest.Routes))
	for _, t := range manifest.Tasks {
		for _, route := range manifest.Routes {
			cell := makeCoverageCell(t, route, missingReason, index[coverageEvidenceKey(t.ID, t.Target, route)])
			cells = append(cells, cell)
		}
	}
	if _, err := fmt.Fprintf(w, "# DC7 frozen-suite coverage and route comparison\n\nSuite version `%s`; frozen primary tasks: %d; declared routes: %s; matrix rows: %d. Source evidence: `%s`. This is an offline reduction of retained rows; no device, model, lifecycle, or hosted call was made. Missing rows remain unrun and do not enter the attempted denominator. `passed` requires the recorded typed terminal to exactly match the frozen manifest. Cost covers provider inference only; local compute energy is excluded. The manifest's galaxy-a03s and Cast entries are secondary targets without task assignments, so they do not add rows to the 30-task primary denominator.\n\n", manifest.Version, len(manifest.Tasks), strings.Join(manifest.Routes, ", "), len(cells), evidencePath); err != nil {
		return err
	}
	if len(manifest.Substitutions) > 0 {
		if _, err := fmt.Fprintln(w, "## Versioned task substitutions\n\n| Legacy task | Candidate task | Prior goal/assertion | Candidate goal/assertion | Validation reference | Reason |\n|---|---|---|---|---|---|"); err != nil {
			return err
		}
		for _, substitution := range manifest.Substitutions {
			if _, err := fmt.Fprintf(w, "| %s | %s | %s / %s | %s / %s | suite %s task %s | %s |\n", substitution.OldTaskID, substitution.NewTaskID, markdownCell(substitution.OldGoal), markdownCell(substitution.OldAssertion), markdownCell(substitution.NewGoal), markdownCell(substitution.NewAssertion), substitution.ValidatedIn, substitution.ValidatedTaskID, markdownCell(substitution.Reason)); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintln(w, "\nHistorical validation references are task-profile evidence only; rows from different suite versions are never merged into one cohort score."); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintln(w, "## Coverage summary by device and route\n\n| Target | Route | Frozen tasks | Passed | Failed | Unrun/unsupported | Passed / attempted | Median wall ms | Median observe / decide / act / verify ms | Median graph lookup µs | Direct-route steps | Attribution typed / home / label / memory | Inference attempts | Semantic-option decisions / Gateway attempts / selected / not selected | Models | Provider cost / provenance |\n|---|---|---:|---:|---:|---:|---:|---:|---|---:|---|---|---:|---|---|---|"); err != nil {
		return err
	}
	targets := manifest.Targets
	if len(targets) == 0 {
		seen := map[string]bool{}
		for _, t := range manifest.Tasks {
			if !seen[t.Target] {
				targets = append(targets, suiteTarget{ID: t.Target})
				seen[t.Target] = true
			}
		}
	}
	for _, target := range targets {
		for _, route := range manifest.Routes {
			passed, failed, unrun, attempted, inferenceAttempts := 0, 0, 0, 0, 0
			semanticOptionDecisions, semanticGatewayAttempts, semanticSelections, semanticNonSelections := 0, 0, 0, 0
			wall, observe, decide, act, verify, graphLookup := []int64{}, []int64{}, []int64{}, []int64{}, []int64{}, []int64{}
			directSteps, directKnown, costKnown := 0, true, true
			directTyped, directHome, semanticLabels, memoryReplays, attributionKnown := 0, 0, 0, 0, true
			semanticOptionsKnown := true
			costTotal := 0.0
			models, provenance := map[string]bool{}, map[string]bool{}
			modelKnown := true
			for _, cell := range cells {
				if cell.Task.Target != target.ID || cell.Route != route {
					continue
				}
				switch cell.Status {
				case "passed":
					passed++
				case "failed":
					failed++
				case "unrun/unsupported":
					unrun++
				}
				if cell.Attempted != "yes" {
					continue
				}
				attempted++
				result := cell.Result
				if result == nil {
					directKnown, costKnown, modelKnown, semanticOptionsKnown, attributionKnown = false, false, false, false, false
					continue
				}
				if result.RouteAttributionKnown {
					directTyped += result.DirectTypedRouteAttempts
					directHome += result.DirectHomeNavigationAttempts
					semanticLabels += result.DirectSemanticLabelMatches
					memoryReplays += result.NavigationMemoryReplayAttempts
				} else {
					attributionKnown = false
				}
				if result.SemanticOptionDecisionCountsKnown {
					semanticOptionDecisions += result.SemanticOptionDecisionCalls
					semanticGatewayAttempts += result.SemanticOptionGatewayAttempts
					semanticSelections += result.SemanticOptionSelections
					semanticNonSelections += result.SemanticOptionNonSelections
				} else {
					semanticOptionsKnown = false
				}
				if result.WallMS > 0 {
					wall = append(wall, result.WallMS)
				}
				if result.ObservationMS > 0 {
					observe = append(observe, result.ObservationMS)
				}
				if result.DecisionMS > 0 {
					decide = append(decide, result.DecisionMS)
				}
				if result.NavigationMemoryUS > 0 {
					graphLookup = append(graphLookup, result.NavigationMemoryUS)
				}
				if result.ActionMS > 0 {
					act = append(act, result.ActionMS)
				}
				if result.VerificationMS > 0 {
					verify = append(verify, result.VerificationMS)
				}
				if result.DirectRouteStepsKnown {
					directSteps += result.DirectRouteSteps
				} else {
					directKnown = false
				}
				if result.InferenceAttemptsKnown {
					inferenceAttempts += result.InferenceAttempts
				} else {
					modelKnown = false
				}
				if result.ModelRoute != "" {
					models[result.ModelRoute] = true
				}
				if result.InferenceAttemptsKnown && result.InferenceAttempts == 0 && result.ModelRoute == "" {
					models["none (0 inference attempts)"] = true
				} else if result.ModelRoute == "" {
					modelKnown = false
				}
				if result.CostProvenance != "" {
					provenance[result.CostProvenance] = true
				}
				if strings.TrimSpace(result.CostUSD) == "" || strings.Contains(strings.ToUpper(result.CostProvenance), "UNKNOWN") {
					costKnown = false
				} else if value, parseErr := strconv.ParseFloat(result.CostUSD, 64); parseErr != nil {
					costKnown = false
				} else {
					costTotal += value
				}
			}
			modelLabel := strings.Join(sortedMapKeys(models), ", ")
			if !modelKnown {
				modelLabel = "not fully recorded"
			} else if modelLabel == "" {
				modelLabel = "—"
			}
			costLabel := "not fully recorded"
			if attempted == 0 {
				costLabel = "—"
			} else if costKnown {
				costLabel = fmt.Sprintf("$%.6f (%s)", costTotal, strings.Join(sortedMapKeys(provenance), ", "))
			}
			directLabel := "not recorded"
			if attempted == 0 {
				directLabel = "—"
			} else if directKnown {
				directLabel = fmt.Sprint(directSteps)
			}
			inferenceLabel := "not recorded"
			if attempted == 0 {
				inferenceLabel = "—"
			} else if modelKnown {
				inferenceLabel = fmt.Sprint(inferenceAttempts)
			}
			semanticOptionLabel := "not recorded"
			if attempted == 0 {
				semanticOptionLabel = "—"
			} else if semanticOptionsKnown {
				semanticOptionLabel = fmt.Sprintf("%d / %d / %d / %d", semanticOptionDecisions, semanticGatewayAttempts, semanticSelections, semanticNonSelections)
			}
			attributionLabel := "not recorded"
			if attempted == 0 {
				attributionLabel = "—"
			} else if attributionKnown {
				attributionLabel = fmt.Sprintf("%d / %d / %d / %d", directTyped, directHome, semanticLabels, memoryReplays)
			}
			stages := strings.Join([]string{medianLabel(observe), medianLabel(decide), medianLabel(act), medianLabel(verify)}, " / ")
			if _, err := fmt.Fprintf(w, "| %s | %s | %d | %d | %d | %d | %d/%d | %s | %s | %s | %s | %s | %s | %s | %s | %s |\n", target.ID, route, countManifestTasks(manifest.Tasks, target.ID), passed, failed, unrun, passed, attempted, medianLabel(wall), stages, medianLabel(graphLookup), directLabel, attributionLabel, inferenceLabel, semanticOptionLabel, modelLabel, costLabel); err != nil {
				return err
			}
		}
	}
	if _, err := fmt.Fprint(w, "\n## Task/device/route evidence\n\n| Task | Device | Route | Status | Attempted | Reason | Start/reset proof | Typed terminal | Direct-route steps | Steps | Wall ms | Observe ms | Decide ms | Semantic decide ms | Fallback ms / outcome | Act ms | Verify ms | Inference attempts | Model route / calls | Token provenance | Cost / provenance |\n|---|---|---|---|---|---|---|---|---:|---:|---:|---:|---:|---:|---|---:|---:|---:|---|---|---|\n"); err != nil {
		return err
	}
	for _, cell := range cells {
		reason := cell.Reason
		start, terminal := "not recorded", fmt.Sprintf("%s expected %q; observed —", cell.Task.Assertion, cell.Task.Expected)
		directSteps, steps, wall, observe, decide, semantic, fallback, action, verification := "—", "—", "—", "—", "—", "—", "— / —", "—", "—"
		inference, model, tokenProv, cost := "—", "—", "—", "—"
		if result := cell.Result; result != nil {
			if result.StartAssertionKind != "" {
				start = fmt.Sprintf("%s %q→%q", result.StartAssertionKind, result.StartAssertionExpected, result.StartAssertionObserved)
			} else if result.StartFingerprint != "" {
				start = "fingerprint " + result.StartFingerprint + "; typed reset assertion not recorded"
			}
			terminal = fmt.Sprintf("%s expected %q; observed %q", result.AssertionKind, result.AssertionExpected, result.AssertionObserved)
			if result.DirectRouteStepsKnown {
				directSteps = fmt.Sprint(result.DirectRouteSteps)
			}
			steps, wall, observe, decide, semantic = intLabel(result.Steps), intLabel(result.WallMS), intLabel(result.ObservationMS), intLabel(result.DecisionMS), intLabel(result.SemanticDecisionMS)
			fallback = fmt.Sprintf("%s / %s", intLabel(result.FallbackPlannerMS), valueOrDash(result.FallbackOutcome))
			action, verification = intLabel(result.ActionMS), intLabel(result.VerificationMS)
			if result.InferenceAttemptsKnown {
				inference = fmt.Sprint(result.InferenceAttempts)
			}
			model = strings.TrimSpace(result.ModelRoute)
			if result.ModelCalls != "" {
				model += " / " + result.ModelCalls + " calls"
			}
			if model == "" && result.InferenceAttemptsKnown && result.InferenceAttempts == 0 {
				model = "none (0 calls)"
			}
			tokenProv = fmt.Sprintf("in %s; out %s", valueOrDash(result.InputTokenProvenance), valueOrDash(result.OutputTokenProvenance))
			cost = fmt.Sprintf("%s / %s", valueOrDash(result.CostUSD), valueOrDash(result.CostProvenance))
		}
		if _, err := fmt.Fprintf(w, "| %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s |\n", cell.Task.ID, cell.Task.Target, cell.Route, cell.Status, cell.Attempted, markdownCell(reason), markdownCell(start), markdownCell(terminal), directSteps, steps, wall, observe, decide, semantic, fallback, action, verification, inference, markdownCell(valueOrDash(model)), markdownCell(tokenProv), markdownCell(cost)); err != nil {
			return err
		}
	}
	if err := writeCaptureImpactTable(w, evidenceRows); err != nil {
		return err
	}
	if _, err := fmt.Fprint(w, "\n## Equal-task route-pair eligibility\n\nA pair is eligible only when task/device identity, source-independent reset key, exact reset assertions, semantic source, and the successful typed terminal all match. Excluded pairs remain visible with reasons.\n\n| Task | Device | Route pair | Eligibility / exclusion |\n|---|---|---|---|\n"); err != nil {
		return err
	}
	pairs := [][2]string{{"direct", "direct_agent_baseline"}, {"direct_agent_baseline", "decide_accurate_controller"}, {"direct", "decide_accurate_controller"}}
	for _, t := range manifest.Tasks {
		for _, pair := range pairs {
			leftCells := index[coverageEvidenceKey(t.ID, t.Target, pair[0])]
			rightCells := index[coverageEvidenceKey(t.ID, t.Target, pair[1])]
			status := "excluded: missing route row"
			if len(leftCells) == 1 && len(rightCells) == 1 {
				_, status = comparableAgentTaskPair(leftCells[0], rightCells[0], t)
			} else if len(leftCells) > 1 || len(rightCells) > 1 {
				status = "excluded: ambiguous duplicate route rows"
			}
			if _, err := fmt.Fprintf(w, "| %s | %s | %s ↔ %s | %s |\n", t.ID, t.Target, pair[0], pair[1], markdownCell(status)); err != nil {
				return err
			}
		}
	}
	return nil
}

func parseCaptureImpactRecords(raw string) []captureImpactRecord {
	var records []captureImpactRecord
	if err := json.Unmarshal([]byte(raw), &records); err != nil {
		return nil
	}
	return records
}

func optionalIntLabel(value *int64) string {
	if value == nil {
		return "unknown"
	}
	return fmt.Sprint(*value)
}

func writeCaptureImpactTable(w io.Writer, rows []row) error {
	hasCaptureImpact := false
	for _, result := range rows {
		if strings.TrimSpace(result.CaptureImpact) != "" && result.CaptureImpact != "[]" {
			hasCaptureImpact = true
			break
		}
	}
	if !hasCaptureImpact {
		return nil
	}
	if _, err := fmt.Fprint(w, "\n## Capture/action impact\n\nCapture requests use Device Control's existing capture owner. Timing relates capture requests and persisted artifacts to the independently reported AgentRun terminal. Encoded timeline gaps and A/V offset describe container presentation timestamps only; source-frame drop values stay unknown unless a primary video-encoder counter measured them.\n\n| Task | Target | Route | Phase | Agent action verified | Capture disposition | Action-to-capture request ms | Capture request-to-persist ms | Frame | FPS | Audio | Encoded gap intervals | Timeline accounting | Encoded A/V offset ms | A/V offset accounting | Source frames | Dropped frames | Drop counter source | Counter scope | Source drop accounting |\n|---|---|---|---|---|---|---:|---:|---|---:|---:|---|---|---:|---|---:|---:|---|---|---|\n"); err != nil {
		return err
	}
	for _, result := range rows {
		for _, impact := range parseCaptureImpactRecords(result.CaptureImpact) {
			frame, fps, audio, encodedGaps, timelineAccounting, avOffset, avOffsetAccounting, sourceFrames, droppedFrames, counterSource, counterScope, sourceDropAccounting := "unknown", "unknown", "unknown", "unknown", "unknown", "unknown", "unknown", "unknown", "unknown", "unknown", "unknown", "unknown"
			if report := impact.Report; report != nil {
				if report.Width > 0 && report.Height > 0 {
					frame = fmt.Sprintf("%dx%d", report.Width, report.Height)
				}
				if report.EffectiveFPS != nil {
					fps = fmt.Sprintf("%.3f", *report.EffectiveFPS)
				}
				if report.AudioMetricsStatus != "" {
					audio = report.AudioMetricsStatus
				}
				if report.EncodedTimeline != nil {
					timelineAccounting = report.EncodedTimeline.Accounting
					if report.EncodedTimeline.Accounting == "measured" {
						encodedGaps = fmt.Sprint(report.EncodedTimeline.EncodedGapIntervals)
					}
					avOffsetAccounting = report.EncodedTimeline.AudioVideoOffsetAccounting
					if avOffsetAccounting == "measured" && report.EncodedTimeline.AudioVideoOffsetMS != nil {
						avOffset = fmt.Sprintf("%.3f", *report.EncodedTimeline.AudioVideoOffsetMS)
					} else if avOffsetAccounting == "not_applicable" {
						avOffset = "n/a"
					} else if avOffsetAccounting == "" {
						avOffsetAccounting = "unknown"
					}
				}
				if report.DropAccounting != "" {
					sourceDropAccounting = report.DropAccounting
				}
				if report.DropCounterSource != "" {
					counterSource = report.DropCounterSource
				}
				if report.DropCounterScope != "" {
					counterScope = report.DropCounterScope
				}
				if report.SourceFrames != nil {
					sourceFrames = fmt.Sprint(*report.SourceFrames)
				}
				if report.DroppedFrames != nil {
					droppedFrames = fmt.Sprint(*report.DroppedFrames)
				}
			}
			if _, err := fmt.Fprintf(w, "| %s | %s | %s | %s | %t | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s |\n", impact.TaskID, impact.Target, impact.Route, impact.Phase, impact.ActionVerified, impact.CaptureDisposition, optionalIntLabel(impact.ActionToCaptureRequestMS), optionalIntLabel(impact.CaptureRequestToPersistMS), frame, fps, audio, encodedGaps, timelineAccounting, avOffset, avOffsetAccounting, sourceFrames, droppedFrames, counterSource, counterScope, sourceDropAccounting); err != nil {
				return err
			}
		}
	}
	return nil
}

func countManifestTasks(tasks []task, targetID string) int {
	count := 0
	for _, t := range tasks {
		if t.Target == targetID {
			count++
		}
	}
	return count
}

func sortedMapKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func intLabel(value int64) string {
	if value <= 0 {
		return "—"
	}
	return fmt.Sprint(value)
}

func valueOrDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return "—"
	}
	return strings.TrimSpace(value)
}

func markdownCell(value string) string {
	value = strings.ReplaceAll(value, "|", "\\|")
	value = strings.ReplaceAll(value, "\n", " ")
	value = strings.ReplaceAll(value, "\r", " ")
	return value
}

type observationComparisonPair struct {
	standard   row
	compressed row
}

func writeObservationPairSummary(w io.Writer, referencePath string, referenceRows, currentRows []row) error {
	refIndex := map[string][]row{}
	for _, result := range referenceRows {
		refIndex[comparisonRowKey(result)] = append(refIndex[comparisonRowKey(result)], result)
	}
	currentCounts := map[string]int{}
	for _, result := range currentRows {
		currentCounts[comparisonRowKey(result)]++
	}
	pairs := make([]observationComparisonPair, 0, len(currentRows))
	missing, ambiguous, rejected := 0, 0, 0
	ambiguousKeys := map[string]bool{}
	for _, current := range currentRows {
		key := comparisonRowKey(current)
		if currentCounts[key] > 1 {
			if !ambiguousKeys[key] {
				ambiguous++
				ambiguousKeys[key] = true
			}
			continue
		}
		references := refIndex[key]
		switch len(references) {
		case 0:
			missing++
			continue
		case 1:
		default:
			if !ambiguousKeys[key] {
				ambiguous++
				ambiguousKeys[key] = true
			}
			continue
		}
		reference := references[0]
		if !comparableObservationPair(reference, current) {
			rejected++
			continue
		}
		pair := observationComparisonPair{}
		if reference.SemanticSource == "uiautomator_dump" {
			pair.standard, pair.compressed = reference, current
		} else {
			pair.standard, pair.compressed = current, reference
		}
		pairs = append(pairs, pair)
	}
	for key, results := range refIndex {
		if currentCounts[key] == 0 {
			missing += len(results)
		}
	}
	if _, err := fmt.Fprintf(w, "\n## Matched standard/compressed observation comparison\n\nReference CSV: `%s`. Candidate rows: %d; eligible exact pairs: %d; missing counterparts: %d; ambiguous keys: %d; excluded semantic/reset/source/terminal mismatches: %d. Only eligible pairs contribute timing. Negative delta means compressed was faster.\n\n| Route | Stage | Pairs | Standard median ms | Compressed median ms | Median paired delta ms |\n|---|---|---:|---:|---:|---:|\n", referencePath, len(currentRows), len(pairs), missing, ambiguous, rejected); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "\n### Redacted anchor diagnostics\n\nFingerprints are source-independent. Anchor HMACs use a local private key; this table emits counts and set overlap only, never labels or raw UI text. Source mix is standard/compressed/event/other; each cell shows calls/aggregate microseconds. Cache and semantic-flow reuses are not transport observations. `start_key_equal` is required for pairing; end differences remain visible even when the independent terminal assertion passes.\n\n| Task | Route | Start key equal | End key equal | Start shared/left-only/right-only | End shared/left-only/right-only | Reference calls/us S/C/E/O | Candidate calls/us S/C/E/O | Eligibility |\n|---|---|---:|---:|---:|---:|---:|---:|---|"); err != nil {
		return err
	}
	for _, current := range currentRows {
		key := comparisonRowKey(current)
		refs := refIndex[key]
		if len(refs) != 1 || currentCounts[key] != 1 {
			continue
		}
		reference := refs[0]
		startLeft, startRight, startShared := navigationmemory.ComparisonAnchorHashDelta(reference.StartAnchorHashes, current.StartAnchorHashes)
		endLeft, endRight, endShared := navigationmemory.ComparisonAnchorHashDelta(reference.EndAnchorHashes, current.EndAnchorHashes)
		reason := observationPairRejectReason(reference, current)
		if reason == "" {
			reason = "eligible"
		}
		_, _ = fmt.Fprintf(w, "| %s | %s | %t | %t | %d/%d/%d | %d/%d/%d | %s | %s | %s |\n", current.TaskID, current.Route,
			reference.StartStateMatchFingerprint == current.StartStateMatchFingerprint,
			reference.EndStateMatchFingerprint == current.EndStateMatchFingerprint,
			startShared, startLeft, startRight, endShared, endLeft, endRight,
			semanticSourceUsage(reference), semanticSourceUsage(current), reason)
	}
	if err := writeSemanticSourceLatencySummary(w, pairs); err != nil {
		return err
	}
	routes := map[string]bool{}
	for _, pair := range pairs {
		routes[pair.standard.Route] = true
	}
	orderedRoutes := make([]string, 0, len(routes))
	for route := range routes {
		orderedRoutes = append(orderedRoutes, route)
	}
	sort.Strings(orderedRoutes)
	for _, route := range orderedRoutes {
		stage := func(name string, get func(row) int64) error {
			standard, compressed, delta := []int64{}, []int64{}, []int64{}
			for _, pair := range pairs {
				if pair.standard.Route != route {
					continue
				}
				s, c := get(pair.standard), get(pair.compressed)
				standard = append(standard, s)
				compressed = append(compressed, c)
				delta = append(delta, c-s)
			}
			_, err := fmt.Fprintf(w, "| %s | %s | %d | %s | %s | %s |\n", route, name, len(standard), medianLabel(standard), medianLabel(compressed), medianLabel(delta))
			return err
		}
		for _, item := range []struct {
			name string
			get  func(row) int64
		}{
			{"observe", func(r row) int64 { return r.ObservationMS }},
			{"decide", func(r row) int64 { return r.DecisionMS }},
			{"act", func(r row) int64 { return r.ActionMS }},
			{"verify", func(r row) int64 { return r.VerificationMS }},
			{"wall", func(r row) int64 { return r.WallMS }},
		} {
			if err := stage(item.name, item.get); err != nil {
				return err
			}
		}
	}
	if len(pairs) == 0 {
		_, err := fmt.Fprintln(w, "\nNo cross-source latency result is admissible. Keep both source rows and their assertion outcomes; repair task/source matching before interpreting timing.")
		return err
	}
	return nil
}

func comparisonRowKey(result row) string {
	return result.TaskID + "\x00" + result.Target + "\x00" + result.Route
}

func semanticSourceUsage(result row) string {
	return fmt.Sprintf("%d/%d;%d/%d;%d/%d;%d/%d",
		result.SemanticUIAutomatorStandardCalls, result.SemanticUIAutomatorStandardObserveUS,
		result.SemanticUIAutomatorCompressedCalls, result.SemanticUIAutomatorCompressedObserveUS,
		result.SemanticEventChannelCalls, result.SemanticEventChannelObserveUS,
		result.SemanticOtherSourceCalls, result.SemanticOtherSourceObserveUS)
}

type semanticSourceLatency struct {
	name      string
	calls     int
	elapsedUS int64
}

func semanticSourceLatencies(result row) []semanticSourceLatency {
	return []semanticSourceLatency{
		{name: "uiautomator_dump", calls: result.SemanticUIAutomatorStandardCalls, elapsedUS: result.SemanticUIAutomatorStandardObserveUS},
		{name: "uiautomator_dump_compressed", calls: result.SemanticUIAutomatorCompressedCalls, elapsedUS: result.SemanticUIAutomatorCompressedObserveUS},
		{name: "accessibility_event_channel", calls: result.SemanticEventChannelCalls, elapsedUS: result.SemanticEventChannelObserveUS},
		{name: "other", calls: result.SemanticOtherSourceCalls, elapsedUS: result.SemanticOtherSourceObserveUS},
	}
}

func writeSemanticSourceLatencySummary(w io.Writer, pairs []observationComparisonPair) error {
	routes := map[string]bool{}
	for _, pair := range pairs {
		routes[pair.standard.Route] = true
	}
	orderedRoutes := make([]string, 0, len(routes))
	for route := range routes {
		orderedRoutes = append(orderedRoutes, route)
	}
	sort.Strings(orderedRoutes)
	if _, err := fmt.Fprintln(w, "\n### Per-source observation latency\n\nEach condition shows total actual calls and median per-row mean microseconds per call. Paired deltas compare per-row means only when the same source was observed in both conditions. Source times can overlap the verify stage and are not additive with stage wall time.\n\n| Route | Source | Standard calls | Standard median µs/call | Compressed calls | Compressed median µs/call | Median paired delta µs/call |\n|---|---|---:|---:|---:|---:|---:|"); err != nil {
		return err
	}
	for _, route := range orderedRoutes {
		for _, source := range []string{"uiautomator_dump", "uiautomator_dump_compressed", "accessibility_event_channel", "other"} {
			standardCalls, compressedCalls := 0, 0
			standardMeans, compressedMeans, pairedDeltas := []int64{}, []int64{}, []int64{}
			for _, pair := range pairs {
				if pair.standard.Route != route {
					continue
				}
				var standardUsage, compressedUsage semanticSourceLatency
				for _, usage := range semanticSourceLatencies(pair.standard) {
					if usage.name == source {
						standardUsage = usage
						break
					}
				}
				for _, usage := range semanticSourceLatencies(pair.compressed) {
					if usage.name == source {
						compressedUsage = usage
						break
					}
				}
				standardCalls += standardUsage.calls
				compressedCalls += compressedUsage.calls
				if standardUsage.calls > 0 {
					standardMeans = append(standardMeans, standardUsage.elapsedUS/int64(standardUsage.calls))
				}
				if compressedUsage.calls > 0 {
					compressedMeans = append(compressedMeans, compressedUsage.elapsedUS/int64(compressedUsage.calls))
				}
				if standardUsage.calls > 0 && compressedUsage.calls > 0 {
					pairedDeltas = append(pairedDeltas, compressedUsage.elapsedUS/int64(compressedUsage.calls)-standardUsage.elapsedUS/int64(standardUsage.calls))
				}
			}
			if standardCalls+compressedCalls == 0 {
				continue
			}
			_, err := fmt.Fprintf(w, "| %s | %s | %d | %s | %d | %s | %s |\n", route, source, standardCalls, medianLabel(standardMeans), compressedCalls, medianLabel(compressedMeans), medianLabel(pairedDeltas))
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func writeScorecardSummary(w io.Writer, version, target string, seed int64, taskCount int, routes []string, rows []row) error {
	if _, err := fmt.Fprintf(w, "# DC7 scorecard comparison\n\nSuite `%s`; target filter `%s`; seed `%d`; tasks selected %d. Provider cost includes gateway-reported inference only; local compute energy is excluded. `semantic_decision_ms` remains end-to-end semantic decision time; residency lease wait and Gateway Decide are broken out below. Navigation-memory lookup time is reported separately in microseconds and is nested within `decision_ms`. Semantic-option decisions are counted separately from direct-route steps and generative-planner calls. Attribution fields distinguish typed direct routes, direct Home steps, semantic-label matches, memory replay attempts, and actual semantic-option controller invocations.\n\n| Route | Verified | Attempted | Authorization skips | Median wall ms | Median observe ms | Median decide ms | Median graph lookup µs | Median semantic E2E ms | Median lease ms | Median Gateway Decide ms | Median fallback planner ms | Median act ms | Median verify ms | Inference attempts | Attribution typed / home / label / memory | Semantic decisions / Gateway attempts / selected / not selected | Provider cost |\n|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---|---|---:|\n", version, target, seed, taskCount); err != nil {
		return err
	}
	buildIdentity, startOperation := uniqueServingIdentityValue(rows, true), uniqueServingIdentityValue(rows, false)
	if _, err := fmt.Fprintf(w, "Serving identity: build `%s`; start operation `%s`.\n\n", buildIdentity, startOperation); err != nil {
		return err
	}
	ordered := append([]string{"direct"}, routes...)
	seen := map[string]bool{}
	for _, route := range ordered {
		if seen[route] {
			continue
		}
		seen[route] = true
		var selected []row
		for _, result := range rows {
			if result.Route == route {
				selected = append(selected, result)
			}
		}
		if len(selected) == 0 {
			continue
		}
		attempted, success, skipped, inferenceAttempts := 0, 0, 0, 0
		inferenceCoverageKnown := true
		semanticOptionDecisions, semanticGatewayAttempts, semanticSelections, semanticNonSelections := 0, 0, 0, 0
		semanticOptionsKnown := true
		directTyped, directHome, semanticLabels, memoryReplays := 0, 0, 0, 0
		routeAttributionKnown := true
		wall, observe, decide, semanticDecision, leaseWait, navigationMemory, gatewayDecide, fallbackPlanner, act, verify := []int64{}, []int64{}, []int64{}, []int64{}, []int64{}, []int64{}, []int64{}, []int64{}, []int64{}, []int64{}
		costTotal := 0.0
		costKnown := true
		for _, result := range selected {
			if result.FailureCode == "operator_authorization_required" {
				skipped++
				continue
			}
			attempted++
			if result.Success {
				success++
			}
			if result.RouteAttributionKnown {
				directTyped += result.DirectTypedRouteAttempts
				directHome += result.DirectHomeNavigationAttempts
				semanticLabels += result.DirectSemanticLabelMatches
				memoryReplays += result.NavigationMemoryReplayAttempts
			} else {
				routeAttributionKnown = false
			}
			if result.SemanticOptionDecisionCountsKnown {
				semanticOptionDecisions += result.SemanticOptionDecisionCalls
				semanticGatewayAttempts += result.SemanticOptionGatewayAttempts
				semanticSelections += result.SemanticOptionSelections
				semanticNonSelections += result.SemanticOptionNonSelections
			} else {
				semanticOptionsKnown = false
			}
			if result.WallMS > 0 {
				wall = append(wall, result.WallMS)
			}
			if result.ObservationMS > 0 {
				observe = append(observe, result.ObservationMS)
			}
			if result.DecisionMS > 0 {
				decide = append(decide, result.DecisionMS)
			}
			if result.SemanticDecisionMS > 0 {
				semanticDecision = append(semanticDecision, result.SemanticDecisionMS)
			}
			if result.SemanticResidencyLeaseKnown {
				leaseWait = append(leaseWait, result.SemanticResidencyLeaseMS)
			}
			if result.NavigationMemoryUS > 0 {
				navigationMemory = append(navigationMemory, result.NavigationMemoryUS)
			}
			if result.SemanticGatewayDecideKnown {
				gatewayDecide = append(gatewayDecide, result.SemanticGatewayDecideMS)
			}
			if result.FallbackPlannerMS > 0 {
				fallbackPlanner = append(fallbackPlanner, result.FallbackPlannerMS)
			}
			if result.ActionMS > 0 {
				act = append(act, result.ActionMS)
			}
			if result.VerificationMS > 0 {
				verify = append(verify, result.VerificationMS)
			}
			inferenceAttempts += result.InferenceAttempts
			if !result.InferenceAttemptsKnown {
				inferenceCoverageKnown = false
			}
			if strings.TrimSpace(result.CostUSD) == "" {
				costKnown = false
			} else if value, err := strconv.ParseFloat(result.CostUSD, 64); err != nil {
				costKnown = false
			} else {
				costTotal += value
			}
		}
		costLabel := "unknown"
		if costKnown {
			costLabel = fmt.Sprintf("$%.6f", costTotal)
		}
		semanticOptionLabel := "not recorded"
		if attempted == 0 {
			semanticOptionLabel = "—"
		} else if semanticOptionsKnown {
			semanticOptionLabel = fmt.Sprintf("%d / %d / %d / %d", semanticOptionDecisions, semanticGatewayAttempts, semanticSelections, semanticNonSelections)
		}
		attributionLabel := "not recorded"
		if attempted == 0 {
			attributionLabel = "—"
		} else if routeAttributionKnown {
			attributionLabel = fmt.Sprintf("%d / %d / %d / %d", directTyped, directHome, semanticLabels, memoryReplays)
		}
		if _, err := fmt.Fprintf(w, "| %s | %d | %d | %d | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %d | %s | %s | %s |\n", route, success, attempted, skipped, medianLabel(wall), medianLabel(observe), medianLabel(decide), medianLabel(navigationMemory), medianLabel(semanticDecision), medianLabel(leaseWait), medianLabel(gatewayDecide), medianLabel(fallbackPlanner), medianLabel(act), medianLabel(verify), inferenceAttempts, attributionLabel, semanticOptionLabel, costLabel); err != nil {
			return err
		}
		routeCoverageNote := ""
		if attempted > 0 && inferenceCoverageKnown && inferenceAttempts == 0 {
			switch route {
			case "direct_agent_baseline":
				routeCoverageNote = "This cohort recorded zero inference attempts for `direct_agent_baseline`. Its verified outcomes remain valid, but they do not measure the model-planner baseline; treat them as direct-route capability evidence. Include tasks that require baseline planning before making baseline accuracy or latency claims."
			case "decide_accurate_controller":
				if semanticOptionsKnown && semanticOptionDecisions == 0 {
					routeCoverageNote = "This cohort recorded zero inference attempts and zero semantic-option decisions for `decide_accurate_controller`. Its verified outcomes remain valid, but they do not measure controller behavior; treat them as direct-route capability evidence. Include tasks that require controller planning before making controller accuracy or latency claims."
				}
			}
		}
		if routeCoverageNote != "" {
			if _, err := fmt.Fprintf(w, "\nRoute coverage note: %s\n\n", routeCoverageNote); err != nil {
				return err
			}
		}
	}
	if err := writePairedControllerComparison(w, rows); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "\n## Navigation-memory graph lookup\n\n`navigation_memory_us` measures the eligible graph load/search portion of planning and is nested within `decision_ms`; do not add the two. A zero value means the graph planner was not consulted, usually because a typed direct route took precedence.\n\n| Route | Graph lookup rows | Memory-hit rows | Median lookup µs | Max replay path length |\n|---|---:|---:|---:|---:|"); err != nil {
		return err
	}
	seen = map[string]bool{}
	for _, route := range ordered {
		if seen[route] {
			continue
		}
		seen[route] = true
		var lookup []int64
		hits, maxPath := 0, 0
		for _, result := range rows {
			if result.Route != route {
				continue
			}
			if result.NavigationMemoryUS > 0 {
				lookup = append(lookup, result.NavigationMemoryUS)
			}
			if result.NavigationMemoryHit {
				hits++
			}
			if result.NavigationPathLength > maxPath {
				maxPath = result.NavigationPathLength
			}
		}
		if len(lookup) == 0 && hits == 0 && maxPath == 0 {
			continue
		}
		if _, err := fmt.Fprintf(w, "| %s | %d | %d | %s | %d |\n", route, len(lookup), hits, medianLabel(lookup), maxPath); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprint(w, "\n## Local model residency accounting\n\nLease wait (`semantic_residency_lease_ms`) includes queue, broker admission and EnsureResident work; ensure-resident duration is a nested diagnostic, not an additive stage. Gateway Decide and end-to-end semantic decision remain separately measured. Cold/warm class uses the owner’s exact pre-acquire resident observation. Declared VRAM is the policy/broker budget; observed VRAM comes from the owner’s post-acquire resident inventory. These are model-level GPU bytes, not total process RSS or whole-GPU utilization.\n\n| Route | Lease events | Model digests | Declared VRAM bytes | Pre-acquire resident | Ensure ms | Observed VRAM bytes | Decision classes |\n|---|---|---|---|---|---|---|---|---|\n"); err != nil {
		return err
	}
	seen = map[string]bool{}
	for _, route := range ordered {
		if seen[route] {
			continue
		}
		seen[route] = true
		events, models, budgets, classes := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
		residentBefore, ensureTimes, observedBudgets := map[string]bool{}, map[string]bool{}, map[string]bool{}
		for _, result := range rows {
			if result.Route != route {
				continue
			}
			addSemicolonValues(events, result.SemanticResidencyLeaseEvents)
			addSemicolonValues(classes, result.SemanticResidencyDecisionClasses)
			addSemicolonValues(residentBefore, result.SemanticResidencyResidentBeforeAcquire)
			addSemicolonValues(ensureTimes, result.SemanticResidencyEnsureMS)
			addSemicolonValues(observedBudgets, result.SemanticResidencyObservedVRAMBytes)
			modelParts := strings.Split(result.SemanticResidencyModels, ";")
			digestParts := strings.Split(result.SemanticResidencyDigests, ";")
			for i, model := range modelParts {
				if model == "" {
					continue
				}
				digest := "unknown-digest"
				if i < len(digestParts) && digestParts[i] != "" {
					digest = digestParts[i]
				}
				models[model+"@"+digest] = true
			}
			addSemicolonValues(budgets, result.SemanticResidencyDeclaredVRAMBytes)
		}
		if len(events)+len(models)+len(budgets)+len(classes)+len(residentBefore)+len(ensureTimes)+len(observedBudgets) == 0 {
			continue
		}
		if _, err := fmt.Fprintf(w, "| %s | %s | %s | %s | %s | %s | %s | %s |\n", route, strings.Join(sortedKeys(events), ", "), strings.Join(sortedKeys(models), ", "), strings.Join(sortedKeys(budgets), ", "), strings.Join(sortedKeys(residentBefore), ", "), strings.Join(sortedKeys(ensureTimes), ", "), strings.Join(sortedKeys(observedBudgets), ", "), strings.Join(sortedKeys(classes), ", ")); err != nil {
			return err
		}
	}
	if err := writeCaptureImpactTable(w, rows); err != nil {
		return err
	}
	return nil
}

func uniqueServingIdentityValue(rows []row, build bool) string {
	values := map[string]struct{}{}
	for _, result := range rows {
		value := result.ServingStartOperationID
		if build {
			value = result.ServingBuildIdentity
		}
		if value != "" {
			values[value] = struct{}{}
		}
	}
	if len(values) == 0 {
		return "unknown"
	}
	if len(values) != 1 {
		return "mixed"
	}
	for value := range values {
		return value
	}
	return "unknown"
}

// writePairedControllerComparison reports paired task outcomes for the two
// decision routes. A pair is comparable only when both routes began from the
// same independently fingerprinted semantic state and matched start assertion.
// Latency deltas include only pairs where both routes reached the exact typed
// terminal; failures remain visible in the outcome counts.
func writePairedControllerComparison(w io.Writer, rows []row) error {
	type byRoute struct{ baseline, controller []row }
	groups := map[string]*byRoute{}
	for _, result := range rows {
		if result.Route != "direct_agent_baseline" && result.Route != "decide_accurate_controller" {
			continue
		}
		key := result.Target + "\x00" + result.TaskID
		if groups[key] == nil {
			groups[key] = &byRoute{}
		}
		if result.Route == "direct_agent_baseline" {
			groups[key].baseline = append(groups[key].baseline, result)
		} else {
			groups[key].controller = append(groups[key].controller, result)
		}
	}
	paired, bothPassed, baselineOnly, controllerOnly, neither, excluded, ambiguous := 0, 0, 0, 0, 0, 0, 0
	deltas := []int64{}
	for _, group := range groups {
		if len(group.baseline) != 1 || len(group.controller) != 1 {
			if len(group.baseline) > 1 || len(group.controller) > 1 {
				ambiguous++
			} else {
				excluded++
			}
			continue
		}
		baseline, controller := group.baseline[0], group.controller[0]
		if baseline.StartStateMatchFingerprint == "" || baseline.StartStateMatchFingerprint != controller.StartStateMatchFingerprint ||
			baseline.StartAssertionKind == "" || baseline.StartAssertionExpected == "" || baseline.StartAssertionObserved == "" ||
			baseline.StartAssertionKind != controller.StartAssertionKind || baseline.StartAssertionExpected != controller.StartAssertionExpected ||
			baseline.StartAssertionObserved != controller.StartAssertionObserved {
			excluded++
			continue
		}
		paired++
		baseOK := baseline.Success && baseline.AssertionKind != "" && baseline.AssertionExpected != "" && baseline.AssertionObserved == baseline.AssertionExpected
		controllerOK := controller.Success && controller.AssertionKind != "" && controller.AssertionExpected != "" && controller.AssertionObserved == controller.AssertionExpected
		switch {
		case baseOK && controllerOK:
			bothPassed++
			if baseline.WallMS > 0 && controller.WallMS > 0 {
				deltas = append(deltas, controller.WallMS-baseline.WallMS)
			}
		case baseOK:
			baselineOnly++
		case controllerOK:
			controllerOnly++
		default:
			neither++
		}
	}
	if _, err := fmt.Fprintln(w, "\n## Paired baseline/controller outcomes\n\nPairs require exactly one row per route for the same task/target, equal nonempty start-state match fingerprints, and equal start assertions. Success requires the independently observed terminal to exactly match its typed assertion. Median wall delta is controller minus baseline and includes only pairs where both routes passed; negative means the controller was faster. Missing, mismatched-start, and duplicate rows are excluded and counted separately. This avoids interpreting route-level medians as paired task evidence.\n\n| Eligible paired tasks | Both passed | Baseline only | Controller only | Neither | Excluded/missing | Ambiguous duplicates | Median wall delta ms (both passed) |\n|---:|---:|---:|---:|---:|---:|---:|---:|"); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "| %d | %d | %d | %d | %d | %d | %d | %s |\n", paired, bothPassed, baselineOnly, controllerOnly, neither, excluded, ambiguous, medianLabel(deltas))
	return err
}

func addSemicolonValues(dst map[string]bool, values string) {
	for _, value := range strings.Split(values, ";") {
		if value = strings.TrimSpace(value); value != "" {
			dst[value] = true
		}
	}
}

func medianLabel(values []int64) string {
	if len(values) == 0 {
		return "—"
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	middle := len(values) / 2
	if len(values)%2 == 1 {
		return fmt.Sprint(values[middle])
	}
	return fmt.Sprint((values[middle-1] + values[middle]) / 2)
}

func validateSuite(s suite) error {
	if strings.TrimSpace(s.Version) == "" || len(s.Tasks) == 0 {
		return errors.New("version and at least one task are required")
	}
	seen := map[string]bool{}
	targetHomePackages := map[string]struct{ taskID, packageName string }{}
	hasDirect, hasBaseline, hasController := false, false, false
	for _, route := range s.Routes {
		if _, ok := routeMode(route); !ok {
			return fmt.Errorf("unsupported route %q", route)
		}
		switch route {
		case "direct":
			hasDirect = true
		case "direct_agent_baseline":
			hasBaseline = true
		case "decide_accurate_controller":
			hasController = true
		}
	}
	if !hasDirect || !hasBaseline || !hasController {
		return errors.New("suite must include direct, direct_agent_baseline and decide_accurate_controller routes")
	}
	for _, t := range s.Tasks {
		dynamicHomeExpected := t.ExpectedFrom == "target_home_package"
		if t.ID == "" || t.Target == "" || t.Start == "" || t.Goal == "" || (t.Expected == "" && !dynamicHomeExpected) {
			return fmt.Errorf("task has missing required field: %+v", t)
		}
		if seen[t.ID] {
			return fmt.Errorf("duplicate task ID %q", t.ID)
		}
		seen[t.ID] = true
		if t.Assertion != "foreground_package" && t.Assertion != "selected_control" && t.Assertion != "screen_state" {
			return fmt.Errorf("task %s has unsupported assertion %q", t.ID, t.Assertion)
		}
		if strings.EqualFold(strings.TrimSpace(t.Goal), "return_home") && t.Assertion == "foreground_package" && !dynamicHomeExpected {
			if prior, exists := targetHomePackages[t.Target]; exists && prior.packageName != t.Expected {
				return fmt.Errorf("target %q has conflicting return_home packages in tasks %q (%q) and %q (%q); confirm one target Home package before scoring", t.Target, prior.taskID, prior.packageName, t.ID, t.Expected)
			}
			targetHomePackages[t.Target] = struct{ taskID, packageName string }{taskID: t.ID, packageName: t.Expected}
		}
		if t.ExpectedFrom != "" && !dynamicHomeExpected {
			return fmt.Errorf("task %s has unresolved expected_from %q", t.ID, t.ExpectedFrom)
		}
		if dynamicHomeExpected && (!strings.EqualFold(strings.TrimSpace(t.Goal), "return_home") || t.Assertion != "foreground_package") {
			return fmt.Errorf("task %s may resolve target_home_package only for a return_home foreground_package assertion", t.ID)
		}
		switch t.Start {
		case "launcher", "settings", "youtube":
			if t.StartPackage != "" {
				return fmt.Errorf("task %s may only set start_package with start=application", t.ID)
			}
		case "application":
			if !suiteAndroidPackageName.MatchString(t.StartPackage) {
				return fmt.Errorf("task %s requires a valid Android start_package", t.ID)
			}
			if t.ResetControl != "" && t.StartSelectedControl == "" {
				return fmt.Errorf("task %s reset_control requires start_selected_control", t.ID)
			}
		default:
			return fmt.Errorf("task %s has unsupported start profile %q", t.ID, t.Start)
		}
		if t.StartMatch != "" && t.StartMatch != "actionable_controls" {
			return fmt.Errorf("task %s has unsupported start_match %q", t.ID, t.StartMatch)
		}
		if t.StartExpectedPackage != "" && !suiteAndroidPackageName.MatchString(t.StartExpectedPackage) {
			return fmt.Errorf("task %s has invalid start_expected_package", t.ID)
		}
		if t.StartMatch == "actionable_controls" && (t.ResetControl == "" || t.StartSelectedControl == "") {
			return fmt.Errorf("task %s actionable_controls start_match requires reset_control and start_selected_control", t.ID)
		}
	}
	return nil
}

// resolveManifestExpectations binds target-specific terminal packages to the
// exact launcher package supplied from the current target inventory. The
// resulting manifest is used for execution and comparison validation, so CSV
// rows retain a concrete expected package rather than a wildcard.
func resolveManifestExpectations(manifest *suite, homePackage string) error {
	return resolveManifestExpectationsByTarget(manifest, nil, homePackage)
}

func resolveManifestExpectationsByTarget(manifest *suite, homePackages targetMapFlag, fallback string) error {
	needsHome := false
	for _, t := range manifest.Tasks {
		if t.ExpectedFrom == "target_home_package" {
			if !strings.EqualFold(strings.TrimSpace(t.Goal), "return_home") || t.Assertion != "foreground_package" {
				return fmt.Errorf("task %s may resolve target_home_package only for a return_home foreground_package assertion", t.ID)
			}
			needsHome = true
		} else if t.ExpectedFrom != "" {
			return fmt.Errorf("task %s uses unsupported expected_from %q", t.ID, t.ExpectedFrom)
		}
	}
	if !needsHome {
		return nil
	}
	for i := range manifest.Tasks {
		current := &manifest.Tasks[i]
		if current.ExpectedFrom == "target_home_package" {
			homePackage := homePackages[current.Target]
			if homePackage == "" {
				homePackage = fallback
			}
			if !suiteAndroidPackageName.MatchString(homePackage) {
				return fmt.Errorf("this suite revision requires a fresh Home package for target %q via --target-home-package %s=... or --home-package", current.Target, current.Target)
			}
			current.Expected = homePackage
			current.ExpectedFrom = ""
		}
	}
	return nil
}

func manifestHasTarget(manifest suite, target string) bool {
	for _, candidate := range manifest.Targets {
		if candidate.ID == target {
			return true
		}
	}
	for _, current := range manifest.Tasks {
		if current.Target == target {
			return true
		}
	}
	return false
}

func valueOrAllTargets(target string) string {
	if target == "" {
		return "all-mapped-targets"
	}
	return target
}

func buildTargetBindings(manifest suite, selected []task, devices, homes, settings, youtube targetMapFlag, deviceID, homePackage, settingsPackage, youtubePackage string) (map[string]targetBinding, error) {
	for name, bindings := range map[string]targetMapFlag{
		"--target-device":           devices,
		"--target-home-package":     homes,
		"--target-settings-package": settings,
		"--target-youtube-package":  youtube,
	} {
		for target := range bindings {
			if !manifestHasTarget(manifest, target) {
				return nil, fmt.Errorf("%s references unknown suite target %q", name, target)
			}
		}
	}
	targetTasks := make(map[string][]task)
	for _, current := range selected {
		if !manifestHasTarget(manifest, current.Target) {
			return nil, fmt.Errorf("task %q references undeclared target %q", current.ID, current.Target)
		}
		targetTasks[current.Target] = append(targetTasks[current.Target], current)
	}
	if len(targetTasks) == 0 {
		return nil, errors.New("no selected targets")
	}
	bindings := make(map[string]targetBinding, len(targetTasks))
	if len(devices) == 0 {
		if deviceID == "" {
			return nil, errors.New("--device is required for a single-target run")
		}
		if len(targetTasks) != 1 {
			return nil, errors.New("one --device cannot represent multiple suite targets; pass --target for a single target or provide repeated --target-device TARGET=DEVICE_ID bindings")
		}
		for target, tasks := range targetTasks {
			binding := targetBinding{DeviceID: deviceID, HomePackage: homePackage, SettingsPackage: settingsPackage, YouTubePackage: youtubePackage}
			if err := validateTargetBindingPackages(target, tasks, binding); err != nil {
				return nil, err
			}
			bindings[target] = binding
		}
		return bindings, nil
	}
	if deviceID != "" {
		return nil, errors.New("use either --device for one target or --target-device bindings, not both")
	}
	deviceOwners := make(map[string]string, len(targetTasks))
	for target, tasks := range targetTasks {
		binding := targetBinding{
			DeviceID: devices[target], HomePackage: homes[target], SettingsPackage: settings[target], YouTubePackage: youtube[target],
		}
		if len(targetTasks) == 1 {
			if binding.HomePackage == "" {
				binding.HomePackage = homePackage
			}
			if binding.SettingsPackage == "" {
				binding.SettingsPackage = settingsPackage
			}
			if binding.YouTubePackage == "" {
				binding.YouTubePackage = youtubePackage
			}
		}
		if binding.DeviceID == "" {
			return nil, fmt.Errorf("selected target %q requires --target-device %s=EXACT_DEVICE_ID", target, target)
		}
		if prior, exists := deviceOwners[binding.DeviceID]; exists {
			return nil, fmt.Errorf("targets %q and %q cannot share Device Control device ID %q", prior, target, binding.DeviceID)
		}
		deviceOwners[binding.DeviceID] = target
		if binding.HomePackage == "" {
			return nil, fmt.Errorf("selected target %q requires --target-home-package %s=EXACT_HOME_PACKAGE from a fresh inventory", target, target)
		}
		if err := validateTargetBindingPackages(target, tasks, binding); err != nil {
			return nil, err
		}
		bindings[target] = binding
	}
	return bindings, nil
}

func validateTargetBindingPackages(target string, tasks []task, binding targetBinding) error {
	if !suiteAndroidPackageName.MatchString(binding.HomePackage) {
		return fmt.Errorf("target %q requires an exact Home package from fresh inventory", target)
	}
	if needsStart(tasks, "settings") && !suiteAndroidPackageName.MatchString(binding.SettingsPackage) {
		return fmt.Errorf("target %q requires an exact Settings package for its selected start screens", target)
	}
	if needsStart(tasks, "youtube") && !suiteAndroidPackageName.MatchString(binding.YouTubePackage) {
		return fmt.Errorf("target %q requires a verified YouTube package for its selected start screens", target)
	}
	return nil
}

func runnerForTarget(base runner, binding targetBinding) runner {
	base.deviceID = binding.DeviceID
	base.homePackage = binding.HomePackage
	base.settingsPackage = binding.SettingsPackage
	base.youtubePackage = binding.YouTubePackage
	return base
}

func filterTasks(tasks []task, target, id string) []task {
	out := make([]task, 0, len(tasks))
	for _, t := range tasks {
		if (target == "" || t.Target == target) && (id == "" || t.ID == id) {
			out = append(out, t)
		}
	}
	return out
}

// resolveSelectedTasks binds inventory-dependent expectations only for tasks
// that this invocation can execute. The full manifest is structurally
// validated separately, so a single-target diagnostic does not require fresh
// inventory for unrelated targets.
func resolveSelectedTasks(manifest suite, target, id string, homePackages targetMapFlag, fallback string) ([]task, error) {
	selected := filterTasks(manifest.Tasks, target, id)
	if len(selected) == 0 {
		return nil, fmt.Errorf("no suite tasks match target %q", target)
	}
	selectedManifest := manifest
	selectedManifest.Tasks = selected
	if err := resolveManifestExpectationsByTarget(&selectedManifest, homePackages, fallback); err != nil {
		return nil, err
	}
	if err := validateSuite(selectedManifest); err != nil {
		return nil, err
	}
	return selectedManifest.Tasks, nil
}

func needsStart(tasks []task, start string) bool {
	for _, t := range tasks {
		if t.Start == start {
			return true
		}
	}
	return false
}

func pairedRoutes(routes []string, rng *rand.Rand) []string {
	paired := make([]string, 0, len(routes))
	for _, route := range routes {
		if route != "direct" {
			paired = append(paired, route)
		}
	}
	rng.Shuffle(len(paired), func(i, j int) { paired[i], paired[j] = paired[j], paired[i] })
	return paired
}

func routeMode(route string) (control.AgentPlanningMode, bool) {
	switch route {
	case "direct":
		return control.AgentPlanningDirect, true
	case "direct_agent_baseline":
		return control.AgentPlanningBaseline, true
	case "decide_accurate_controller":
		return control.AgentPlanningDecision, true
	default:
		return "", false
	}
}

func (r runner) runTask(ctx context.Context, version string, t task, route, frozenStart string) row {
	out := row{SuiteVersion: version, TaskID: t.ID, Target: t.Target, Route: route, AssertionKind: t.Assertion, AssertionExpected: t.Expected, ServingBuildIdentity: r.servingBuildIdentity, ServingStartOperationID: r.servingStartOperationID, CostBasis: "provider inference usage only; local energy excluded", DirectRouteStepsKnown: true, InferenceAttemptsKnown: true, AnchorHashKeyID: r.anchorHashKeyID}
	if strings.Contains(strings.ToLower(t.Goal), "accessibility") {
		out.FailureCode = "operator_authorization_required"
		out.EvidenceRef = "skipped before reset or device call; accessibility settings require separate operator authorization"
		return out
	}
	if err := r.refreshTarget(ctx); err != nil {
		out.FailureCode = "device_refresh_failed"
		out.EvidenceRef = safeError(err)
		return out
	}
	mode, ok := routeMode(route)
	if !ok {
		out.FailureCode = "unsupported_route"
		return out
	}
	resetResult, err := r.reset(ctx, t.Start, t.StartPackage, t.ResetControl)
	if err != nil {
		out.FailureCode = "reset_failed"
		out.EvidenceRef = safeError(err)
		return out
	}
	out.EvidenceRef = "reset=" + resetResult.RunID
	out.StartAssertionKind = "foreground_package"
	out.StartAssertionExpected = r.expectedStartForegroundPackage(t)
	if out.StartAssertionExpected == "" {
		out.FailureCode = "start_assertion_unavailable"
		out.EvidenceRef += "; reset route did not declare an exact start package"
		return out
	}
	if !matchesFrozenStartPackage(t, out.StartAssertionExpected) {
		out.FailureCode = "start_assertion_mismatch"
		out.EvidenceRef += "; reset package did not match the frozen start_expected_package"
		return out
	}
	// reset() returns only after its exact assert-foreground step passes.
	out.StartAssertionObserved = out.StartAssertionExpected
	startSnapshot, err := r.readStableSemantics(ctx)
	if err != nil {
		out.FailureCode = "start_observation_failed"
		out.EvidenceRef += "; " + safeError(err)
		return out
	}
	if t.StartSelectedControl != "" {
		out.StartSelectedControlExpected = t.StartSelectedControl
		if !semanticControlSelected(startSnapshot, t.StartSelectedControl, true) {
			out.FailureCode = "start_selected_control_mismatch"
			out.EvidenceRef += "; reset did not leave the declared tab selected"
			return out
		}
		out.StartSelectedControlObserved = t.StartSelectedControl
		out.StartTargetUnselectedExpected = t.Expected
		if !semanticControlSelected(startSnapshot, t.Expected, false) {
			out.FailureCode = "target_selected_at_start"
			out.EvidenceRef += "; task target was already selected before the action"
			return out
		}
		out.StartTargetUnselectedObserved = "unselected"
	}
	out.StartFingerprint = navigationmemory.Fingerprint(startSnapshot)
	startAnchorSummary := taskStartMatchSummary(t, startSnapshot, r.anchorDiagnosticKey)
	out.StartStateMatchFingerprint = startAnchorSummary.Fingerprint
	out.StartAnchorCounts = startAnchorSummary.Counts
	out.StartAnchorHashes = startAnchorSummary.AnchorMACs
	out.SemanticSource = startSnapshot.Source
	if out.StartFingerprint == "" {
		out.FailureCode = "start_fingerprint_unavailable"
		return out
	}
	if out.StartStateMatchFingerprint == "" {
		out.FailureCode = "start_state_match_fingerprint_unavailable"
		return out
	}
	startRouteKey := out.StartFingerprint
	if t.StartMatch == "actionable_controls" {
		startRouteKey = out.StartStateMatchFingerprint
	}
	if frozenStart != "" && startRouteKey != frozenStart {
		out.FailureCode = "start_state_mismatch"
		out.EvidenceRef += "; paired route skipped because its source-independent start-state key differed"
		return out
	}
	body := map[string]any{"goal": t.Goal, "device_id": r.deviceID, "actor": r.actor, "skill_available": true, "dry_run": false, "planning_mode": mode}
	if r.captureSemanticCalibration && route == "decide_accurate_controller" {
		body["semantic_calibration"] = map[string]string{
			"suite_version": version, "task_id": t.ID, "target": t.Target, "representation": flows.CalibrationGoalOnly,
		}
	}
	switch t.Assertion {
	case "foreground_package":
		body["expect_foreground_package"] = t.Expected
	case "selected_control":
		body["expect_selected"] = t.Expected
	case "screen_state":
		body["expect_screen_state"] = t.Expected
	}
	var captureImpacts []captureImpactRecord
	var captureRefs []evidence.Reference
	if r.captureImpact && launcherChangeTask(t) {
		before, refs := r.captureImpactEvidence(ctx, t, route, "before_action", "", false, "", time.Time{})
		captureImpacts = append(captureImpacts, before...)
		captureRefs = append(captureRefs, refs...)
	}
	started := time.Now()
	var response agentResponse
	if err := r.postJSON(ctx, "/api/v1/agents/start", body, &response); err != nil {
		out.FailureCode = "agent_request_failed"
		out.EvidenceRef += "; " + safeError(err)
		out.CaptureReports = captureReportsJSON(captureRefs)
		out.CaptureImpact = captureImpactsJSON(captureImpacts)
		return out
	}
	run := response.Agent
	// AgentRun carries the complete inference-evidence list, so zero semantic
	// decision calls are known here rather than missing telemetry.
	out.SemanticOptionDecisionCountsKnown = true
	actionCompletedAt := time.Now()
	out.WallMS = run.DurationMS
	if out.WallMS <= 0 {
		out.WallMS = time.Since(started).Milliseconds()
	}
	// A returned AgentRun is complete evidence for the recorded inference list;
	// an empty list therefore means zero semantic Gateway attempts, while
	// lease/decision durations remain unknown when no semantic decision ran.
	out.SemanticGatewayCallAttemptsKnown = true
	out.RunID = run.ID
	captureRefs = append(captureRefs, run.Result.Evidence...)
	for i := range captureImpacts {
		captureImpacts[i].AgentRunID = run.ID
		captureImpacts[i].ActionVerified = run.GoalVerified && run.Result.Disposition == "passed"
		captureImpacts[i].ActionDisposition = run.Result.Disposition
		if captureImpacts[i].Phase == "before_action" {
			ms := started.Sub(captureImpacts[i].captureCompletedAt).Milliseconds()
			if ms >= 0 {
				captureImpacts[i].CaptureToActionStartMS = &ms
			}
			captureImpacts[i].captureCompletedAt = time.Time{}
		}
	}
	out.SemanticCalibrationCaptureStatus = run.SemanticCalibrationCaptureStatus
	out.SemanticCalibrationRecordsWritten = run.SemanticCalibrationRecordsWritten
	out.SemanticCalibrationRecordsWrittenKnown = run.SemanticCalibrationCaptureStatus != ""
	out.Success = run.GoalVerified && run.Result.Disposition == "passed"
	out.FailureCode = ""
	if !out.Success {
		out.FailureCode = run.Result.Disposition
		if out.FailureCode == "passed" {
			out.FailureCode = "unverified_terminal_assertion"
		}
	}
	out.Steps = int64(run.ActionAttempts)
	out.ObservationMS = run.StageMetrics.ObservationMS
	out.ObservationFreshnessMS = run.StageMetrics.ObservationFreshnessMS
	out.StateObservationMS = run.StageMetrics.StateObservationMS
	out.StateObservationReads = run.StageMetrics.StateObservationReads
	out.StateObservationSource = run.StageMetrics.StateObservationSource
	out.StateObservationPath = run.StageMetrics.StateObservationPath
	out.StateObservationStatus = run.StageMetrics.StateObservationStatus
	out.StateObservationFields = append([]string(nil), run.StageMetrics.StateObservationFields...)
	out.DecisionMS = run.StageMetrics.DecisionMS
	out.SemanticDecisionMS = run.StageMetrics.SemanticDecisionMS
	out.FallbackPlannerMS = run.StageMetrics.FallbackPlannerMS
	out.FallbackDeadlineMS = run.StageMetrics.FallbackDeadlineMS
	out.FallbackOutcome = run.StageMetrics.FallbackOutcome
	out.ActionMS = run.StageMetrics.ActionMS
	out.VerificationMS = run.StageMetrics.VerificationMS
	if run.StageMetrics.SemanticSource != "" {
		out.SemanticSource = run.StageMetrics.SemanticSource
	}
	out.SemanticObservationCalls = run.StageMetrics.SemanticObservationCalls
	out.SemanticEventChannelCalls = run.StageMetrics.SemanticEventChannelCalls
	out.SemanticDumpFallbackCalls = run.StageMetrics.SemanticDumpFallbackCalls
	out.SemanticUIAutomatorStandardCalls = run.StageMetrics.SemanticUIAutomatorStandardCalls
	out.SemanticUIAutomatorCompressedCalls = run.StageMetrics.SemanticUIAutomatorCompressedCalls
	out.SemanticOtherSourceCalls = run.StageMetrics.SemanticOtherSourceCalls
	out.SemanticEventChannelObserveUS = run.StageMetrics.SemanticEventChannelObserveUS
	out.SemanticUIAutomatorStandardObserveUS = run.StageMetrics.SemanticUIAutomatorStandardObserveUS
	out.SemanticUIAutomatorCompressedObserveUS = run.StageMetrics.SemanticUIAutomatorCompressedObserveUS
	out.SemanticOtherSourceObserveUS = run.StageMetrics.SemanticOtherSourceObserveUS
	out.NavigationMemoryHit = run.StageMetrics.NavigationMemoryHit
	out.NavigationPathLength = run.StageMetrics.NavigationPathLength
	out.NavigationMemoryUS = run.StageMetrics.NavigationMemoryUS
	out.DirectRouteSteps = run.StageMetrics.DirectRouteSteps
	out.DirectTypedRouteAttempts = run.StageMetrics.DirectTypedRouteAttempts
	out.DirectHomeNavigationAttempts = run.StageMetrics.DirectHomeNavigationAttempts
	out.DirectSemanticLabelMatches = run.StageMetrics.DirectSemanticLabelMatches
	out.NavigationMemoryReplayAttempts = run.StageMetrics.NavigationMemoryReplayAttempts
	out.RouteAttributionKnown = true
	out.InferenceAttempts = run.PlannerCalls + run.StageMetrics.DecisionCalls
	out.AssertionObserved = observedAssertion(t.Assertion, t.Expected, run)
	out.EvidenceRef += "; agent=" + run.Result.RunID
	out.collectInference(run.InferenceCalls)
	out.setSemanticOptionDecisionCalls(run.StageMetrics.DecisionCalls)
	endSnapshot, err := r.readSemantics(ctx)
	if err == nil {
		out.EndFingerprint = navigationmemory.Fingerprint(endSnapshot)
		endAnchorSummary := navigationmemory.SummarizeComparisonAnchors(endSnapshot, r.anchorDiagnosticKey)
		out.EndStateMatchFingerprint = endAnchorSummary.Fingerprint
		out.EndAnchorCounts = endAnchorSummary.Counts
		out.EndAnchorHashes = endAnchorSummary.AnchorMACs
	} else if out.Success {
		out.Success = false
		out.FailureCode = "end_observation_failed"
		out.EvidenceRef += "; " + safeError(err)
	}
	if r.captureImpact && launcherChangeTask(t) {
		after, refs := r.captureImpactEvidence(ctx, t, route, "after_action", run.ID, run.GoalVerified && run.Result.Disposition == "passed", run.Result.Disposition, actionCompletedAt)
		captureImpacts = append(captureImpacts, after...)
		captureRefs = append(captureRefs, refs...)
	}
	if r.recordingSeconds > 0 {
		recording, refs := r.captureRequestedRecording(ctx, t, route, run.ID, run.GoalVerified && run.Result.Disposition == "passed", run.Result.Disposition, actionCompletedAt)
		captureImpacts = append(captureImpacts, recording...)
		captureRefs = append(captureRefs, refs...)
	}
	out.CaptureReports = captureReportsJSON(captureRefs)
	out.CaptureImpact = captureImpactsJSON(captureImpacts)
	return out
}

func observedAssertion(kind, expected string, run control.AgentRun) string {
	switch kind {
	case "foreground_package", "selected_control", "screen_state":
		if run.GoalVerified {
			return expected
		}
	}
	return ""
}

func (r runner) reset(ctx context.Context, start, startPackage, resetControl string) (control.RunResult, error) {
	steps := []map[string]any{
		{"id": "reset-home", "kind": "key", "target": "KEYCODE_HOME", "required_capabilities": []string{"input"}},
		{"id": "verify-home", "kind": "assert-foreground", "target": r.homePackage},
	}
	if start != "launcher" {
		pkg := ""
		switch start {
		case "settings":
			pkg = r.settingsPackage
		case "youtube":
			pkg = r.youtubePackage
		case "application":
			pkg = startPackage
		default:
			return control.RunResult{}, fmt.Errorf("unsupported reset start profile %q", start)
		}
		steps = append(steps,
			map[string]any{"id": "reset-app", "kind": "launch", "target": pkg},
			map[string]any{"id": "verify-app", "kind": "assert-foreground", "target": pkg},
		)
	}
	if resetControl != "" {
		steps = append(steps, map[string]any{"id": "reset-selected-control", "kind": "semantic-target", "target": resetControl, "required_capabilities": []string{"semantic-tree"}})
	}
	flowID := fmt.Sprintf("dc7-reset-%s-%d", start, time.Now().UnixNano())
	flow := map[string]any{"flow": map[string]any{"id": flowID, "name": "DC7 safe start reset", "steps": steps, "max_duration_ms": 20000}, "device_id": r.deviceID, "actor": r.actor}
	var result control.RunResult
	if err := r.postJSON(ctx, "/api/v1/flows/run", flow, &result); err != nil {
		return control.RunResult{}, err
	}
	if result.Disposition != "passed" {
		return result, fmt.Errorf("reset flow disposition=%s", result.Disposition)
	}
	return result, nil
}

func (r runner) expectedStartForegroundPackage(t task) string {
	switch t.Start {
	case "launcher":
		return r.homePackage
	case "settings":
		return r.settingsPackage
	case "youtube":
		return r.youtubePackage
	case "application":
		return t.StartPackage
	default:
		return ""
	}
}

func matchesFrozenStartPackage(t task, observedPackage string) bool {
	return t.StartExpectedPackage == "" || t.StartExpectedPackage == observedPackage
}

func semanticControlSelected(snapshot strategy.SemanticSnapshot, label string, want bool) bool {
	label = strings.TrimSpace(label)
	if label == "" {
		return false
	}
	matched := 0
	for _, element := range snapshot.Elements {
		if element.Text != label && element.Description != label {
			continue
		}
		matched++
		if element.Selected == nil || *element.Selected != want {
			return false
		}
	}
	return matched == 1
}

func taskStartMatchFingerprint(t task, snapshot strategy.SemanticSnapshot) string {
	return taskStartMatchSummary(t, snapshot, nil).Fingerprint
}

func taskStartMatchSummary(t task, snapshot strategy.SemanticSnapshot, diagnosticKey []byte) navigationmemory.ComparisonAnchorSummary {
	if t.StartMatch != "actionable_controls" {
		return navigationmemory.SummarizeComparisonAnchors(snapshot, diagnosticKey)
	}
	filtered := snapshot
	filtered.Elements = make([]strategy.SemanticElement, 0, len(snapshot.Elements))
	for _, element := range snapshot.Elements {
		if element.Editable || element.TextRedacted {
			continue
		}
		if element.Clickable || element.Focusable || element.Selected != nil || element.Checked != nil {
			filtered.Elements = append(filtered.Elements, element)
		}
	}
	return navigationmemory.SummarizeComparisonAnchors(filtered, diagnosticKey)
}

func (r runner) readSemantics(ctx context.Context) (strategy.SemanticSnapshot, error) {
	path := "/api/v1/devices/" + url.PathEscape(r.deviceID) + "/semantics"
	var raw json.RawMessage
	if err := r.postJSON(ctx, path, map[string]any{"actor": r.actor}, &raw); err != nil {
		return strategy.SemanticSnapshot{}, err
	}
	var envelope struct {
		Snapshot strategy.SemanticSnapshot `json:"snapshot"`
	}
	_ = json.Unmarshal(raw, &envelope)
	if len(envelope.Snapshot.Elements) > 0 && !envelope.Snapshot.Truncated {
		return envelope.Snapshot, nil
	}
	var snapshot strategy.SemanticSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return strategy.SemanticSnapshot{}, err
	}
	if len(snapshot.Elements) == 0 || snapshot.Truncated {
		return strategy.SemanticSnapshot{}, errors.New("semantic start snapshot is empty or truncated")
	}
	return snapshot, nil
}

func (r runner) readStableSemantics(ctx context.Context) (strategy.SemanticSnapshot, error) {
	var previous string
	for attempt := 0; attempt < 8; attempt++ {
		snapshot, err := r.readSemantics(ctx)
		if err != nil {
			return strategy.SemanticSnapshot{}, err
		}
		fingerprint := navigationmemory.Fingerprint(snapshot)
		if fingerprint != "" && fingerprint == previous {
			return snapshot, nil
		}
		previous = fingerprint
		select {
		case <-ctx.Done():
			return strategy.SemanticSnapshot{}, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return strategy.SemanticSnapshot{}, errors.New("semantic start state did not stabilize across consecutive observations")
}

func (r runner) captureImpactEvidence(ctx context.Context, t task, route, phase, runID string, actionVerified bool, actionDisposition string, actionCompletedAt time.Time) ([]captureImpactRecord, []evidence.Reference) {
	record := captureImpactRecord{Phase: phase, Target: t.Target, TaskID: t.ID, Route: route, AgentRunID: runID, ActionVerified: actionVerified, ActionDisposition: actionDisposition, CaptureDisposition: "unknown"}
	result, requestStartedAt, err := r.postCapture(ctx, map[string]any{"kind": "screenshot", "actor": r.actor})
	if !actionCompletedAt.IsZero() && !requestStartedAt.IsZero() {
		delta := requestStartedAt.Sub(actionCompletedAt).Milliseconds()
		if delta >= 0 {
			record.ActionToCaptureRequestMS = &delta
		}
	}
	record.captureCompletedAt = time.Now()
	refs := result.Evidence
	record.ArtifactPersisted = capturePersisted(refs)
	record.CaptureRequestToPersistMS = captureRequestToVerified(refs)
	record.Report = captureReportForReference(refs)
	switch {
	case err == nil && record.ArtifactPersisted:
		record.CaptureDisposition = "persisted"
	case err != nil && record.ArtifactPersisted:
		record.CaptureDisposition = "failed_with_persisted_artifact"
	case err != nil:
		record.CaptureDisposition = "failed"
	default:
		record.CaptureDisposition = "unverified"
		record.Reason = "capture response did not verify persisted evidence"
	}
	if err != nil {
		record.Reason = safeError(err)
	}
	return []captureImpactRecord{record}, refs
}

func (r runner) captureRequestedRecording(ctx context.Context, t task, route, runID string, actionVerified bool, actionDisposition string, actionCompletedAt time.Time) ([]captureImpactRecord, []evidence.Reference) {
	record := captureImpactRecord{Phase: "requested_recording_after_action", Target: t.Target, TaskID: t.ID, Route: route, AgentRunID: runID, ActionVerified: actionVerified, ActionDisposition: actionDisposition, CaptureDisposition: "unknown"}
	result, requestStartedAt, err := r.postCapture(ctx, map[string]any{"kind": "recording", "seconds": r.recordingSeconds, "require_audio": r.recordingRequireAudio, "actor": r.actor})
	if !actionCompletedAt.IsZero() && !requestStartedAt.IsZero() {
		delta := requestStartedAt.Sub(actionCompletedAt).Milliseconds()
		if delta >= 0 {
			record.ActionToCaptureRequestMS = &delta
		}
	}
	refs := result.Evidence
	record.ArtifactPersisted = capturePersisted(refs)
	record.CaptureRequestToPersistMS = captureRequestToVerified(refs)
	record.Report = captureReportForReference(refs)
	switch {
	case err == nil && record.ArtifactPersisted:
		record.CaptureDisposition = "persisted"
	case err != nil && record.ArtifactPersisted:
		record.CaptureDisposition = "failed_with_persisted_artifact"
	case err != nil:
		record.CaptureDisposition = "failed"
	default:
		record.CaptureDisposition = "unverified"
		record.Reason = "capture response did not verify persisted evidence"
	}
	if err != nil {
		record.Reason = safeError(err)
	}
	return []captureImpactRecord{record}, refs
}

func captureRequestToVerified(refs []evidence.Reference) *int64 {
	for _, ref := range refs {
		if ref.Capture != nil && ref.Capture.RequestToVerifiedMS != nil {
			value := *ref.Capture.RequestToVerifiedMS
			return &value
		}
	}
	return nil
}

func (r runner) postCapture(ctx context.Context, body map[string]any) (control.RunResult, time.Time, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return control.RunResult{}, time.Time{}, err
	}
	endpoint := r.baseURL + "/api/v1/devices/" + url.PathEscape(r.deviceID) + "/capture"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return control.RunResult{}, time.Time{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	requestStartedAt := time.Now()
	resp, err := r.client.Do(req)
	if err != nil {
		return control.RunResult{}, requestStartedAt, err
	}
	defer resp.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return control.RunResult{}, requestStartedAt, err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		var result control.RunResult
		if err := json.Unmarshal(responseBody, &result); err != nil {
			return result, requestStartedAt, fmt.Errorf("decode capture response: %w", err)
		}
		return result, requestStartedAt, nil
	}
	var failure struct {
		Result control.RunResult `json:"result"`
		Error  struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(responseBody, &failure)
	message := strings.TrimSpace(failure.Error.Message)
	if message == "" {
		message = trimMessage(responseBody)
	}
	return failure.Result, requestStartedAt, fmt.Errorf("capture endpoint returned HTTP %d: %s", resp.StatusCode, message)
}

func (r runner) postJSON(ctx context.Context, path string, input, output any) error {
	data, err := json.Marshal(input)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.baseURL+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Device Control returned HTTP %d: %s", resp.StatusCode, trimMessage(body))
	}
	if err := json.Unmarshal(body, output); err != nil {
		return fmt.Errorf("decode Device Control response: %w", err)
	}
	return nil
}

func verifyServingIdentity(ctx context.Context, client *http.Client, baseURL string, expected servingIdentity) (servingIdentity, error) {
	if client == nil || strings.TrimSpace(baseURL) == "" {
		return servingIdentity{}, errors.New("Device Control health client and base URL are required")
	}
	if strings.TrimSpace(expected.BuildIdentity) == "" || strings.TrimSpace(expected.StartOperationID) == "" {
		return servingIdentity{}, errors.New("expected build identity and start operation ID are required")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/health", nil)
	if err != nil {
		return servingIdentity{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return servingIdentity{}, fmt.Errorf("read Device Control health identity: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return servingIdentity{}, fmt.Errorf("read Device Control health response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return servingIdentity{}, fmt.Errorf("Device Control health returned HTTP %d", resp.StatusCode)
	}
	var actual servingIdentity
	if err := json.Unmarshal(body, &actual); err != nil {
		return servingIdentity{}, fmt.Errorf("decode Device Control health identity: %w", err)
	}
	if !actual.Readiness {
		return actual, errors.New("Device Control health is not ready")
	}
	if actual.BuildIdentity == "" || actual.StartOperationID == "" {
		return actual, errors.New("Device Control health omits build_identity or start_operation_id")
	}
	if actual.BuildIdentity != expected.BuildIdentity || actual.StartOperationID != expected.StartOperationID {
		return actual, fmt.Errorf("Device Control serves build %q under start operation %q; expected lifecycle-selected build %q under operation %q", actual.BuildIdentity, actual.StartOperationID, expected.BuildIdentity, expected.StartOperationID)
	}
	return actual, nil
}

func (r runner) refreshTarget(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.baseURL+"/api/v1/devices", nil)
	if err != nil {
		return err
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("device inventory returned HTTP %d: %s", resp.StatusCode, trimMessage(body))
	}
	var envelope struct {
		Devices []struct {
			ID string `json:"id"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return err
	}
	for _, device := range envelope.Devices {
		if device.ID == r.deviceID {
			return nil
		}
	}
	return fmt.Errorf("exact target %q was not found in refreshed Device Control inventory", r.deviceID)
}

func (r *row) collectInference(calls []flows.AgentInferenceEvidence) {
	// The AgentRun response owns the complete call list, including an empty
	// list, so semantic-option zeroes are known rather than omitted telemetry.
	r.SemanticOptionDecisionCountsKnown = true
	modelCalls, input, output, cost := 0, int64(0), int64(0), int64(0)
	inputKnown, outputKnown, costKnown := true, true, true
	models := map[string]bool{}
	outcomes := map[string]bool{}
	inputSources, outputSources, costSources := map[string]bool{}, map[string]bool{}, map[string]bool{}
	optionSets, candidates, selections, semanticDeadlines, confidences, thresholds := []string{}, []string{}, []string{}, []string{}, []string{}, []string{}
	leaseEvents, residencyModels, residencyDigests, declaredVRAM, residencyClasses := []string{}, []string{}, []string{}, []string{}, []string{}
	residentBeforeAcquire, memoryObserved, ensureDuration, observedVRAM := []string{}, []string{}, []string{}, []string{}
	for _, call := range calls {
		modelCalls += int(call.ProviderCallsMade)
		model := strings.TrimSpace(call.Model)
		if model == "" {
			model = "unreported"
		}
		provider := strings.TrimSpace(call.Provider)
		if provider == "" {
			provider = "unreported"
		}
		role := strings.TrimSpace(call.Role)
		if role == "" {
			role = "unreported-role"
		}
		models[role+":"+provider+"/"+model] = true
		if outcome := strings.TrimSpace(call.Outcome); outcome != "" {
			outcomes[outcome] = true
		}
		if call.Role == flows.SemanticOptionRole {
			r.SemanticOptionDecisionCalls++
			if call.Outcome == "selected" {
				r.SemanticOptionSelections++
			}
			if call.GatewayCallAttempted {
				r.SemanticOptionGatewayAttempts++
			}
			r.SemanticResidencyLeaseKnown = true
			r.SemanticGatewayCallAttemptsKnown = true
			r.SemanticResidencyLeaseMS += call.ResidencyLeaseMS
			leaseEvents = append(leaseEvents, call.ResidencyLeaseEvent)
			residencyModels = append(residencyModels, call.ResidencyModel)
			residencyDigests = append(residencyDigests, call.ResidencyDigest)
			if call.ResidencyDeclaredVRAMBytes > 0 {
				declaredVRAM = append(declaredVRAM, strconv.FormatInt(call.ResidencyDeclaredVRAMBytes, 10))
			} else {
				declaredVRAM = append(declaredVRAM, "")
			}
			residencyClasses = append(residencyClasses, call.ResidencyDecisionClass)
			if call.ResidencyMemoryObserved {
				residentBeforeAcquire = append(residentBeforeAcquire, strconv.FormatBool(call.ResidencyResidentBeforeAcquire))
				memoryObserved = append(memoryObserved, "true")
				ensureDuration = append(ensureDuration, strconv.FormatInt(call.ResidencyEnsureMS, 10))
				observedVRAM = append(observedVRAM, strconv.FormatInt(call.ResidencyObservedVRAMBytes, 10))
			} else {
				residentBeforeAcquire = append(residentBeforeAcquire, "")
				memoryObserved = append(memoryObserved, "unknown")
				ensureDuration = append(ensureDuration, "")
				observedVRAM = append(observedVRAM, "")
			}
			if call.GatewayCallAttempted {
				r.SemanticGatewayCallAttempts++
				r.SemanticGatewayDecideKnown = true
				r.SemanticGatewayDecideMS += call.GatewayDecideMS
			}
			confidence := ""
			if call.CandidateConfidence != nil {
				confidence = strconv.FormatFloat(*call.CandidateConfidence, 'f', -1, 64)
			}
			confidences = append(confidences, confidence)
			threshold := ""
			if call.AcceptanceThreshold > 0 {
				threshold = strconv.FormatFloat(call.AcceptanceThreshold, 'f', -1, 64)
			}
			thresholds = append(thresholds, threshold)
			if call.DeadlineClass != "" || call.DeadlineMS > 0 {
				semanticDeadlines = append(semanticDeadlines, fmt.Sprintf("%s:%dms", call.DeadlineClass, call.DeadlineMS))
			}
			if len(call.OptionIDs) > 0 {
				optionSets = append(optionSets, strings.Join(call.OptionIDs, ","))
			}
			if call.CandidateOptionID != "" {
				candidates = append(candidates, call.CandidateOptionID)
			}
			if call.SelectedOptionID != "" {
				selections = append(selections, call.SelectedOptionID)
			}
		}
		if call.InputTokens == nil {
			inputKnown = false
		} else {
			input += *call.InputTokens
		}
		if call.OutputTokens == nil {
			outputKnown = false
		} else {
			output += *call.OutputTokens
		}
		if call.CostMicros == nil || call.CostProvenance == "" || strings.Contains(strings.ToUpper(call.CostProvenance), "UNKNOWN") {
			costKnown = false
		} else {
			cost += *call.CostMicros
		}
		if call.InputProvenance != "" {
			inputSources[call.InputProvenance] = true
		}
		if call.OutputProvenance != "" {
			outputSources[call.OutputProvenance] = true
		}
		if call.CostProvenance != "" {
			costSources[call.CostProvenance] = true
		}
	}
	r.setSemanticOptionDecisionCalls(r.SemanticOptionDecisionCalls)
	if modelCalls > 0 {
		r.ModelCalls = fmt.Sprint(modelCalls)
	} else if r.InferenceAttempts == 0 {
		r.ModelCalls = "0"
	} else {
		r.ModelCalls = ""
	}
	r.ModelRoute = strings.Join(sortedKeys(models), ";")
	r.DecisionOutcome = strings.Join(sortedKeys(outcomes), ";")
	r.SemanticOptionIDs = strings.Join(optionSets, "|")
	r.SemanticDecisionDeadlines = strings.Join(semanticDeadlines, ";")
	r.SemanticResidencyLeaseEvents = strings.Join(leaseEvents, ";")
	r.SemanticResidencyModels = strings.Join(residencyModels, ";")
	r.SemanticResidencyDigests = strings.Join(residencyDigests, ";")
	r.SemanticResidencyDeclaredVRAMBytes = strings.Join(declaredVRAM, ";")
	r.SemanticResidencyDecisionClasses = strings.Join(residencyClasses, ";")
	r.SemanticResidencyResidentBeforeAcquire = strings.Join(residentBeforeAcquire, ";")
	r.SemanticResidencyMemoryObserved = strings.Join(memoryObserved, ";")
	r.SemanticResidencyEnsureMS = strings.Join(ensureDuration, ";")
	r.SemanticResidencyObservedVRAMBytes = strings.Join(observedVRAM, ";")
	r.SemanticCandidateConfidences = strings.Join(confidences, ";")
	r.SemanticAcceptanceThresholds = strings.Join(thresholds, ";")
	r.CandidateOptionIDs = strings.Join(candidates, "|")
	r.SelectedOptionIDs = strings.Join(selections, "|")
	if r.InferenceAttempts > 0 && r.ModelRoute == "" {
		r.ModelRoute = "unreported"
	}
	if inputKnown {
		r.InputTokens = fmt.Sprint(input)
	}
	if outputKnown {
		r.OutputTokens = fmt.Sprint(output)
	}
	r.InputTokenProvenance = strings.Join(sortedKeys(inputSources), ";")
	r.OutputTokenProvenance = strings.Join(sortedKeys(outputSources), ";")
	r.CostProvenance = strings.Join(sortedKeys(costSources), ";")
	if len(calls) == 0 && r.InferenceAttempts == 0 {
		r.CostUSD = "0"
		r.CostProvenance = "no inference calls; energy excluded"
	} else if len(calls) == 0 {
		r.CostProvenance = "inference attempted; provider calls and cost not reported"
	} else if costKnown {
		r.CostUSD = fmt.Sprintf("%.6f", float64(cost)/1_000_000)
	} else if r.CostProvenance == "" {
		r.CostProvenance = "inference attempted; cost unknown"
	}
}

func (r *row) setSemanticOptionDecisionCalls(calls int) {
	if calls < 0 {
		calls = 0
	}
	r.SemanticOptionDecisionCountsKnown = true
	r.SemanticOptionDecisionCalls = calls
	r.SemanticOptionNonSelections = calls - r.SemanticOptionSelections
	if r.SemanticOptionNonSelections < 0 {
		r.SemanticOptionNonSelections = 0
	}
}

func (r *row) csvRecord(attempt int) []string {
	boolString := func(value bool) string {
		if value {
			return "true"
		}
		return "false"
	}
	knownInt64 := func(value int64, known bool) string {
		if !known {
			return ""
		}
		return fmt.Sprint(value)
	}
	knownInt := func(value int, known bool) string {
		if !known {
			return ""
		}
		return fmt.Sprint(value)
	}
	return []string{r.RunID, r.SuiteVersion, r.TaskID, r.Target, r.Route, fmt.Sprint(attempt), boolString(r.Success), r.AssertionKind, r.AssertionExpected, r.AssertionObserved,
		fmt.Sprint(r.Steps), fmt.Sprint(r.WallMS), fmt.Sprint(r.ObservationMS), fmt.Sprint(r.ObservationFreshnessMS), fmt.Sprint(r.StateObservationMS), fmt.Sprint(r.StateObservationReads), r.StateObservationSource, r.StateObservationPath, r.StateObservationStatus, jsonString(r.StateObservationFields), fmt.Sprint(r.DecisionMS), fmt.Sprint(r.SemanticDecisionMS), knownInt64(r.SemanticResidencyLeaseMS, r.SemanticResidencyLeaseKnown), r.SemanticResidencyLeaseEvents, r.SemanticResidencyModels, r.SemanticResidencyDigests, r.SemanticResidencyDeclaredVRAMBytes, r.SemanticResidencyDecisionClasses, r.SemanticResidencyResidentBeforeAcquire, r.SemanticResidencyMemoryObserved, r.SemanticResidencyEnsureMS, r.SemanticResidencyObservedVRAMBytes, knownInt64(r.SemanticGatewayDecideMS, r.SemanticGatewayDecideKnown), knownInt(r.SemanticGatewayCallAttempts, r.SemanticGatewayCallAttemptsKnown), r.SemanticCandidateConfidences, r.SemanticAcceptanceThresholds, r.SemanticDecisionDeadlines, fmt.Sprint(r.FallbackPlannerMS), fmt.Sprint(r.FallbackDeadlineMS), r.FallbackOutcome, fmt.Sprint(r.ActionMS), fmt.Sprint(r.VerificationMS), r.SemanticSource, fmt.Sprint(r.SemanticObservationCalls), fmt.Sprint(r.SemanticEventChannelCalls), fmt.Sprint(r.SemanticDumpFallbackCalls), fmt.Sprint(r.SemanticUIAutomatorStandardCalls), fmt.Sprint(r.SemanticUIAutomatorCompressedCalls), fmt.Sprint(r.SemanticOtherSourceCalls), fmt.Sprint(r.SemanticEventChannelObserveUS), fmt.Sprint(r.SemanticUIAutomatorStandardObserveUS), fmt.Sprint(r.SemanticUIAutomatorCompressedObserveUS), fmt.Sprint(r.SemanticOtherSourceObserveUS), fmt.Sprint(r.DirectRouteSteps), knownInt(r.DirectTypedRouteAttempts, r.RouteAttributionKnown), knownInt(r.DirectHomeNavigationAttempts, r.RouteAttributionKnown), knownInt(r.DirectSemanticLabelMatches, r.RouteAttributionKnown), knownInt(r.NavigationMemoryReplayAttempts, r.RouteAttributionKnown), boolString(r.NavigationMemoryHit), fmt.Sprint(r.NavigationPathLength), fmt.Sprint(r.NavigationMemoryUS), r.ModelCalls, fmt.Sprint(r.InferenceAttempts), r.ModelRoute, r.DecisionOutcome, r.SemanticCalibrationCaptureStatus, knownInt(r.SemanticCalibrationRecordsWritten, r.SemanticCalibrationRecordsWrittenKnown), r.InputTokens, r.InputTokenProvenance, r.OutputTokens, r.OutputTokenProvenance, r.CostUSD, r.CostProvenance, r.CostBasis,
		knownInt(r.SemanticOptionDecisionCalls, r.SemanticOptionDecisionCountsKnown), knownInt(r.SemanticOptionGatewayAttempts, r.SemanticOptionDecisionCountsKnown), knownInt(r.SemanticOptionSelections, r.SemanticOptionDecisionCountsKnown), knownInt(r.SemanticOptionNonSelections, r.SemanticOptionDecisionCountsKnown),
		r.SemanticOptionIDs, r.CandidateOptionIDs, r.SelectedOptionIDs,
		r.StartFingerprint, r.EndFingerprint, r.StartStateMatchFingerprint, r.EndStateMatchFingerprint,
		r.AnchorHashKeyID,
		fmt.Sprint(r.StartAnchorCounts.Total), fmt.Sprint(r.StartAnchorCounts.ResourceID), fmt.Sprint(r.StartAnchorCounts.Text), fmt.Sprint(r.StartAnchorCounts.Description), fmt.Sprint(r.StartAnchorCounts.Actionable), fmt.Sprint(r.StartAnchorCounts.SelectedKnown), fmt.Sprint(r.StartAnchorCounts.CheckedKnown), jsonString(r.StartAnchorHashes),
		fmt.Sprint(r.EndAnchorCounts.Total), fmt.Sprint(r.EndAnchorCounts.ResourceID), fmt.Sprint(r.EndAnchorCounts.Text), fmt.Sprint(r.EndAnchorCounts.Description), fmt.Sprint(r.EndAnchorCounts.Actionable), fmt.Sprint(r.EndAnchorCounts.SelectedKnown), fmt.Sprint(r.EndAnchorCounts.CheckedKnown), jsonString(r.EndAnchorHashes),
		r.StartAssertionKind, r.StartAssertionExpected, r.StartAssertionObserved, r.StartSelectedControlExpected, r.StartSelectedControlObserved, r.StartTargetUnselectedExpected, r.StartTargetUnselectedObserved, r.FailureCode, r.EvidenceRef, r.CaptureReports, r.CaptureImpact,
		r.ServingBuildIdentity, r.ServingStartOperationID}
}

func jsonString(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "null"
	}
	return string(encoded)
}

func trimMessage(body []byte) string {
	var data map[string]any
	if json.Unmarshal(body, &data) == nil {
		if msg, ok := data["message"].(string); ok {
			return msg
		}
		if msg, ok := data["error"].(string); ok {
			return msg
		}
	}
	if len(body) > 200 {
		body = body[:200]
	}
	return strings.TrimSpace(string(body))
}

func safeError(err error) string {
	if err == nil {
		return ""
	}
	return strings.ReplaceAll(strings.ReplaceAll(err.Error(), "\n", " "), ";", ",")
}

func sortedKeys(values map[string]bool) []string {
	out := make([]string, 0, len(values))
	for key := range values {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(2)
}
