package skillsetvalidation

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	maturityassessment "github.com/vrooli/maturity-go/assessment"
	repocontract "github.com/vrooli/repo-contract-go"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	runspb "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs"
	runsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs/runs_v1connect"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const lv3MediaPhase = "launch-video-media"
const scoreAMasterSHA256 = "8c851ccf2398d158da819cbc37780bc5a27c0e539e244bb4525fc1b7676c12c5"
const expectedLV3TemporalFPS = 30.0

type lv3TemporalInterval struct {
	StartSeconds float64 `json:"start_seconds"`
	EndSeconds   float64 `json:"end_seconds"`
	FirstFrame   int     `json:"first_frame"`
	LastFrame    int     `json:"last_frame"`
	WindowCount  int     `json:"window_count"`
}

type lv3TemporalWindow struct {
	FirstFrame             int     `json:"first_frame"`
	LastFrame              int     `json:"last_frame"`
	StartSeconds           float64 `json:"start_seconds"`
	EndSeconds             float64 `json:"end_seconds"`
	MaxTransitionsInWindow int     `json:"max_transitions_in_window"`
	FlickerPixels          int     `json:"flicker_pixels"`
	FrameFraction          float64 `json:"frame_fraction"`
	Components             int     `json:"components"`
}

type lv3Report struct {
	Schema               string            `json:"schema"`
	Execution            string            `json:"execution"`
	ImplementationSHA256 map[string]string `json:"implementation_sha256"`
	RunnerScript         string            `json:"runner_script"`
	RunnerScriptSHA256   string            `json:"runner_script_sha256"`
	Summary              struct {
		SyntheticCaseCount      int      `json:"synthetic_case_count"`
		SyntheticCasesPassed    int      `json:"synthetic_cases_passed"`
		SyntheticCasesFailed    int      `json:"synthetic_cases_failed"`
		DecodedAudioCaseCount   int      `json:"decoded_audio_case_count"`
		DecodedAudioCasesPassed int      `json:"decoded_audio_cases_passed"`
		ScoreARan               bool     `json:"score_a_ran"`
		Failures                []string `json:"failures"`
		Verdict                 string   `json:"verdict"`
	} `json:"summary"`
	SyntheticCases []struct {
		Case                string            `json:"case"`
		Status              string            `json:"status"`
		ExitCode            int               `json:"exit_code"`
		ExpectedExitCode    int               `json:"expected_exit_code"`
		ExpectedFailedGates []string          `json:"expected_failed_gates"`
		Results             map[string]string `json:"results"`
		Receipt             string            `json:"receipt"`
		ReceiptSHA256       string            `json:"receipt_sha256"`
		Stdout              string            `json:"stdout"`
		StdoutSHA256        string            `json:"stdout_sha256"`
		Stderr              string            `json:"stderr"`
		StderrSHA256        string            `json:"stderr_sha256"`
	} `json:"synthetic_cases"`
	DecodedAudioCases []struct {
		Case             string `json:"case"`
		Status           string `json:"status"`
		ExitCode         int    `json:"exit_code"`
		ExpectedExitCode int    `json:"expected_exit_code"`
		Receipt          string `json:"receipt"`
		ReceiptSHA256    string `json:"receipt_sha256"`
		Stdout           string `json:"stdout"`
		StdoutSHA256     string `json:"stdout_sha256"`
		Stderr           string `json:"stderr"`
		StderrSHA256     string `json:"stderr_sha256"`
		Findings         []struct {
			Gate   string `json:"gate"`
			Status string `json:"status"`
		} `json:"findings"`
	} `json:"decoded_audio_cases"`
	ScoreA struct {
		Master                string            `json:"master"`
		MasterSHA256          string            `json:"master_sha256"`
		ExitCode              int               `json:"exit_code"`
		Results               map[string]string `json:"results"`
		TemporalEventCount    int               `json:"temporal_event_count"`
		TemporalWindowCount   int               `json:"temporal_window_count"`
		TemporalReceiptSHA256 string            `json:"temporal_receipt_sha256"`
		TransientDetections   []struct {
			Frame            int     `json:"frame"`
			TimestampSeconds float64 `json:"timestamp_seconds"`
		} `json:"transient_detections"`
		TemporalEvents    []lv3TemporalInterval `json:"temporal_events"`
		TemporalWindows   []lv3TemporalWindow   `json:"temporal_windows"`
		AudioPlanFindings []struct {
			Gate   string `json:"gate"`
			Status string `json:"status"`
		} `json:"audio_plan_findings"`
		Receipt       string `json:"receipt"`
		ReceiptSHA256 string `json:"receipt_sha256"`
		Stdout        string `json:"stdout"`
		StdoutSHA256  string `json:"stdout_sha256"`
		Stderr        string `json:"stderr"`
		StderrSHA256  string `json:"stderr_sha256"`
	} `json:"score_a"`
}

var expectedLV3Composed = map[string][]string{
	"full-matrix-index-clean":                                   {},
	"full-matrix-index-temporal-flicker":                        {"temporal-flicker"},
	"full-matrix-index-text-entrance":                           {"text-entrance"},
	"full-matrix-index-qr-missing":                              {"qr"},
	"cut-rate-composed-gate-index-cut-rate-clean":               {},
	"cut-rate-composed-gate-index-cut-rate-planted":             {"cut-rate"},
	"channel-contract-extension-index-channel-contract-clean":   {},
	"channel-contract-extension-index-channel-contract-planted": {"channel-cut"},
	"corpus-index-clean":                                        {},
	"corpus-index-planted":                                      {"transient-frame", "seam-jump-db"},
}

var expectedLV3Audio = map[string][]string{
	"clean-control":           {},
	"planted-seam-jump":       {"seam-jump-db"},
	"planted-loop":            {"loop-similarity"},
	"planted-channel-dropout": {"channel-cut"},
	"planted-low-loudness":    {"lufs"},
	"planted-true-peak":       {"true-peak-dbtp"},
}

var expectedLV3ScoreA = map[string]string{
	"transient-frame": "fail", "temporal-flicker": "fail", "text-entrance": "fail",
	"audio-and-plan-quality": "fail", "qr": "pass", "source-stability": "pass",
}

var expectedLV3TemporalIntervals = []lv3TemporalInterval{
	{StartSeconds: 5.933333, EndSeconds: 7.100000, FirstFrame: 178, LastFrame: 213, WindowCount: 6},
	{StartSeconds: 9.933333, EndSeconds: 11.100000, FirstFrame: 298, LastFrame: 333, WindowCount: 6},
	{StartSeconds: 18.133333, EndSeconds: 19.233333, FirstFrame: 544, LastFrame: 577, WindowCount: 4},
	{StartSeconds: 28.000000, EndSeconds: 29.966667, FirstFrame: 840, LastFrame: 899, WindowCount: 8},
	{StartSeconds: 30.166667, EndSeconds: 31.466667, FirstFrame: 905, LastFrame: 944, WindowCount: 10},
	{StartSeconds: 36.033333, EndSeconds: 37.133333, FirstFrame: 1081, LastFrame: 1114, WindowCount: 4},
	{StartSeconds: 41.933333, EndSeconds: 42.966667, FirstFrame: 1258, LastFrame: 1289, WindowCount: 2},
	{StartSeconds: 45.366667, EndSeconds: 47.333333, FirstFrame: 1361, LastFrame: 1420, WindowCount: 18},
	{StartSeconds: 48.933333, EndSeconds: 50.033333, FirstFrame: 1468, LastFrame: 1501, WindowCount: 4},
	{StartSeconds: 56.066667, EndSeconds: 57.166667, FirstFrame: 1682, LastFrame: 1715, WindowCount: 4},
	{StartSeconds: 64.066667, EndSeconds: 65.233333, FirstFrame: 1922, LastFrame: 1957, WindowCount: 6},
	{StartSeconds: 76.066667, EndSeconds: 77.166667, FirstFrame: 2282, LastFrame: 2315, WindowCount: 4},
	{StartSeconds: 88.333333, EndSeconds: 89.366667, FirstFrame: 2650, LastFrame: 2681, WindowCount: 2},
	{StartSeconds: 98.233333, EndSeconds: 99.233333, FirstFrame: 2947, LastFrame: 2977, WindowCount: 1},
}

const expectedLV3TemporalWindowCount = 79

func (h *handler) validateLV3Media(ctx context.Context, req *connect.Request[scenariovalidationv1.ValidateScenarioRequest]) (*connect.Response[scenariovalidationv1.ValidateScenarioResponse], error) {
	if req.Msg.GetScenario() != "prompt-manager" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("launch-video-media target must be prompt-manager"))
	}
	if !req.Msg.GetIncludeExecution() {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("launch-video-media requires include_execution=true"))
	}
	sets := req.Msg.GetRetainedEvidenceSets()
	if len(sets) != 1 || sets[0] == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("launch-video-media requires exactly one retained producer evidence set"))
	}
	set := sets[0]
	if err := validateLV3EvidenceSetIdentity(set); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	if err := lv3TrustedProducerBindingUnavailable(); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}

	baseURL, err := discovery.ResolveScenarioURLDefault(ctx, "test-genie")
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("resolve Test Genie artifact service: %w", err))
	}
	baseURL = strings.TrimRight(baseURL, "/")
	client := runsconnect.NewRunsServiceClient(&http.Client{Timeout: 30 * time.Second}, baseURL)
	catalogResponse, err := client.ListRunArtifacts(ctx, connect.NewRequest(&runspb.ListRunArtifactsRequest{Target: set.GetTarget(), RunId: set.GetRunId()}))
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("read retained artifact catalog: %w", err))
	}
	catalog := catalogResponse.Msg
	if err := validateLV3ArtifactCatalog(set, catalog); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	byID := make(map[string]*runspb.ArtifactRef, len(catalog.GetArtifacts()))
	for _, ref := range catalog.GetArtifacts() {
		if ref != nil {
			byID[ref.GetId()] = ref
		}
	}
	var reportBytes []byte
	var bundleBytes []byte
	var reportSHA string
	var retainedBytes int64
	for _, ref := range set.GetArtifacts() {
		if err := validateLV3ArtifactReference(ref); err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
		listed := byID[ref.GetArtifactId()]
		if err := validateLV3CatalogArtifact(ref, listed); err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
		metadata, err := client.GetRunArtifact(ctx, connect.NewRequest(&runspb.GetRunArtifactRequest{Target: set.GetTarget(), RunId: set.GetRunId(), ArtifactId: ref.GetArtifactId()}))
		if err != nil || metadata.Msg.GetLegacyDiscovered() || metadata.Msg.GetArtifact() == nil || metadata.Msg.GetArtifact().GetAccessPath() == "" {
			return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("retained artifact %s has no authoritative byte route", ref.GetArtifactId()))
		}
		artifactBytes, err := fetchArtifact(ctx, baseURL, metadata.Msg.GetArtifact().GetAccessPath(), ref.GetSizeBytes())
		if err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("read retained artifact %s: %w", ref.GetArtifactId(), err))
		}
		if err := validateLV3ArtifactBytes(ref, artifactBytes); err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
		digest := sha256.Sum256(artifactBytes)
		actualSHA := hex.EncodeToString(digest[:])
		retainedBytes += int64(len(artifactBytes))
		if retainedBytes > 16<<20 {
			return nil, connect.NewError(connect.CodeResourceExhausted, fmt.Errorf("retained evidence exceeds 16 MiB contract"))
		}
		if path.Base(listed.GetLabel()) == "production-gate-test-report.json" {
			reportBytes, reportSHA = artifactBytes, actualSHA
		} else if path.Base(listed.GetLabel()) == "production-gate-retained-bundle.tar.gz" {
			bundleBytes = artifactBytes
		}
	}
	if len(reportBytes) == 0 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("retained producer set lacks production-gate-test-report.json"))
	}
	var report lv3Report
	if err := json.Unmarshal(reportBytes, &report); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("decode retained media report: %w", err))
	}
	if len(bundleBytes) == 0 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("retained producer set lacks the compact gate receipt bundle"))
	}
	bundledFiles, err := unpackLV3Bundle(bundleBytes)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("decode retained receipt bundle: %w", err))
	}
	if err := h.verifyLV3ImplementationAndMaster(report); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	if err := validateLV3Report(report); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	if err := validateLV3BundleReferences(report, bundledFiles); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return lv3MediaResponse(req.Msg.GetScenario(), report, set, reportSHA), nil
}

// LV3 deliberately remains non-admissible until the provider request carries
// an independently verifiable producer receipt/candidate binding. The
// retained-set proto has those IDs, but no trusted expected values or proof;
// accepting any nonempty pair here would turn caller-supplied identity into
// its own authority. Test Genie's internal broker verifies the binding during
// phase admission, but that verification result is not part of this provider
// contract, so the PM handler cannot attest it independently.
func lv3TrustedProducerBindingUnavailable() error {
	return fmt.Errorf("launch-video-media cannot admit retained evidence: provider request has no independently verifiable producer receipt and candidate identity binding")
}

func validateLV3EvidenceSetIdentity(set *scenariovalidationv1.RetainedEvidenceSet) error {
	if set == nil {
		return fmt.Errorf("retained evidence set is missing")
	}
	if set.GetProducer() != "launch-video-production-gate-corpus" {
		return fmt.Errorf("retained evidence producer %q does not match launch-video corpus producer", set.GetProducer())
	}
	if set.GetTarget() != "prompt-manager" {
		return fmt.Errorf("retained evidence target %q does not match prompt-manager", set.GetTarget())
	}
	if strings.TrimSpace(set.GetProducerReceiptId()) == "" {
		return fmt.Errorf("retained evidence producer receipt ID is required")
	}
	if strings.TrimSpace(set.GetRunId()) == "" {
		return fmt.Errorf("retained evidence run ID is required")
	}
	if strings.TrimSpace(set.GetCandidateIdentity()) == "" {
		return fmt.Errorf("retained evidence candidate identity is required")
	}
	if strings.TrimSpace(set.GetCatalogDigest()) == "" {
		return fmt.Errorf("retained evidence catalog digest is required")
	}
	return nil
}

func validateLV3ArtifactCatalog(set *scenariovalidationv1.RetainedEvidenceSet, catalog *runspb.ListRunArtifactsResponse) error {
	if catalog == nil {
		return fmt.Errorf("retained artifact catalog response is missing")
	}
	if catalog.GetLegacyDiscovered() {
		return fmt.Errorf("retained artifact catalog is legacy-discovered")
	}
	if catalog.GetDigest() != set.GetCatalogDigest() {
		return fmt.Errorf("retained artifact catalog digest mismatch")
	}
	if len(set.GetArtifacts()) == 0 {
		return fmt.Errorf("retained evidence artifact references are empty")
	}
	return nil
}

func validateLV3ArtifactReference(ref *commonv1.EvidenceRef) error {
	if ref == nil {
		return fmt.Errorf("retained artifact reference is missing")
	}
	if ref.GetProducer() != "prompt-manager" {
		return fmt.Errorf("retained artifact %q producer %q is not prompt-manager", ref.GetArtifactId(), ref.GetProducer())
	}
	if strings.TrimSpace(ref.GetArtifactId()) == "" {
		return fmt.Errorf("retained artifact ID is required")
	}
	if strings.TrimSpace(ref.GetChecksum()) == "" {
		return fmt.Errorf("retained artifact %s digest is required", ref.GetArtifactId())
	}
	if ref.GetSizeBytes() < 0 || ref.GetSizeBytes() > 16<<20 {
		return fmt.Errorf("retained artifact %s byte count %d is outside contract", ref.GetArtifactId(), ref.GetSizeBytes())
	}
	return nil
}

func validateLV3CatalogArtifact(ref *commonv1.EvidenceRef, listed *runspb.ArtifactRef) error {
	if listed == nil {
		return fmt.Errorf("retained artifact %s is absent from catalog", ref.GetArtifactId())
	}
	if listed.GetSizeBytes() != ref.GetSizeBytes() {
		return fmt.Errorf("retained artifact %s byte count differs from catalog", ref.GetArtifactId())
	}
	return nil
}

func validateLV3ArtifactBytes(ref *commonv1.EvidenceRef, data []byte) error {
	if int64(len(data)) != ref.GetSizeBytes() {
		return fmt.Errorf("retained artifact %s byte count %d does not match reference %d", ref.GetArtifactId(), len(data), ref.GetSizeBytes())
	}
	digest := sha256.Sum256(data)
	if hex.EncodeToString(digest[:]) != ref.GetChecksum() {
		return fmt.Errorf("retained artifact %s digest mismatch", ref.GetArtifactId())
	}
	return nil
}

func (h *handler) verifyLV3ImplementationAndMaster(report lv3Report) error {
	const scriptRoot = "scenarios/prompt-manager/store/skills/packs/core/launch-video/scripts"
	wanted := []string{"production.py", "export_gates.py", "frame_flicker.py", "quality_gates.py", "text_entrance.py", "verify_qr.py"}
	if len(report.ImplementationSHA256) != len(wanted) {
		return fmt.Errorf("retained report implementation inventory changed")
	}
	for _, name := range wanted {
		actual, err := fileSHA256(filepath.Join(h.repoRoot, scriptRoot, name))
		if err != nil {
			return fmt.Errorf("hash current production gate %s: %w", name, err)
		}
		if report.ImplementationSHA256[name] != actual {
			return fmt.Errorf("retained production gate source hash drift for %s", name)
		}
	}
	runnerRelative := filepath.Join(scriptRoot, "test_production_gate_corpus.py")
	runner, err := filepath.Abs(filepath.Join(h.repoRoot, runnerRelative))
	if err != nil {
		return err
	}
	if filepath.Clean(report.RunnerScript) != filepath.Clean(runner) {
		return fmt.Errorf("retained producer runner path differs from the owned LV3 adapter")
	}
	runnerSHA, err := fileSHA256(runner)
	if err != nil {
		return fmt.Errorf("hash current LV3 producer runner: %w", err)
	}
	if runnerSHA != report.RunnerScriptSHA256 {
		return fmt.Errorf("retained LV3 producer runner source hash drift")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolve score-A owner home: %w", err)
	}
	researchRoot, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyResearch)
	if err != nil {
		return fmt.Errorf("resolve score-A research runtime-home entry: %w", err)
	}
	expectedMaster := filepath.Join(researchRoot, "topics", "launch-video", "runs", "20261029-ending-concepts", "score-a", "aquila-prismatic-final.mp4")
	if filepath.Clean(report.ScoreA.Master) != filepath.Clean(expectedMaster) {
		return fmt.Errorf("retained score-A path differs from the canonical immutable master")
	}
	masterSHA, err := fileSHA256(expectedMaster)
	if err != nil {
		return fmt.Errorf("read canonical score-A master hash: %w", err)
	}
	if masterSHA != scoreAMasterSHA256 || report.ScoreA.MasterSHA256 != masterSHA {
		return fmt.Errorf("canonical score-A master bytes no longer match the retained immutable hash")
	}
	return nil
}

func fileSHA256(filename string) (string, error) {
	file, err := os.Open(filename)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func fetchArtifact(ctx context.Context, baseURL, accessPath string, expectedSize int64) ([]byte, error) {
	parsed, err := url.Parse(accessPath)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || !strings.HasPrefix(parsed.Path, "/api/v1/scenarios/") {
		return nil, fmt.Errorf("artifact access path is not a same-service API path")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+parsed.RequestURI(), nil)
	if err != nil {
		return nil, err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("artifact byte stream returned HTTP %d", response.StatusCode)
	}
	if expectedSize < 0 || expectedSize > 16<<20 {
		return nil, fmt.Errorf("artifact byte size %d is outside contract", expectedSize)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, expectedSize+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != expectedSize {
		return nil, fmt.Errorf("artifact byte count %d does not match retained size %d", len(data), expectedSize)
	}
	return data, nil
}

func validateLV3Report(report lv3Report) error {
	if report.Schema != "launch-video/test-genie-production-gate-underlying-path/v1" || report.Execution != "launch-video production-gate adapter invoking the exact production.py gate CLI" || report.Summary.Verdict != "pass" || len(report.Summary.Failures) != 0 || report.Summary.SyntheticCaseCount != 10 || report.Summary.SyntheticCasesPassed != 10 || report.Summary.SyntheticCasesFailed != 0 || report.Summary.DecodedAudioCaseCount != 6 || report.Summary.DecodedAudioCasesPassed != 6 || !report.Summary.ScoreARan {
		return fmt.Errorf("retained report does not show the exact clean synthetic matrix and separate score-A replay")
	}
	if len(report.SyntheticCases) != len(expectedLV3Composed) {
		return fmt.Errorf("retained report composed case count %d != %d", len(report.SyntheticCases), len(expectedLV3Composed))
	}
	seen := make(map[string]bool, len(report.SyntheticCases))
	for _, item := range report.SyntheticCases {
		expected, ok := expectedLV3Composed[item.Case]
		if !ok || seen[item.Case] || item.Status != "pass" || len(item.ExpectedFailedGates) != len(expected) {
			return fmt.Errorf("composed gate case %q is missing, duplicated, or failed contract", item.Case)
		}
		seen[item.Case] = true
		for i, gate := range expected {
			if item.ExpectedFailedGates[i] != gate {
				return fmt.Errorf("composed case %q expected defect %q mismatch", item.Case, gate)
			}
		}
		expectedExit := 0
		if len(expected) > 0 {
			expectedExit = 2
		}
		if item.ExitCode != expectedExit || item.ExpectedExitCode != expectedExit {
			return fmt.Errorf("composed case %q exit code mismatch", item.Case)
		}
		if err := validateLV3ComposedResults(item.Case, item.Results, expected); err != nil {
			return err
		}
	}
	if len(report.DecodedAudioCases) != len(expectedLV3Audio) {
		return fmt.Errorf("retained report audio case count %d != %d", len(report.DecodedAudioCases), len(expectedLV3Audio))
	}
	seen = make(map[string]bool, len(report.DecodedAudioCases))
	for _, item := range report.DecodedAudioCases {
		expected, ok := expectedLV3Audio[item.Case]
		if !ok || seen[item.Case] || item.Status != "pass" {
			return fmt.Errorf("decoded audio case %q is missing, duplicated, or failed contract", item.Case)
		}
		seen[item.Case] = true
		var actual []string
		for _, finding := range item.Findings {
			if finding.Status == "fail" {
				actual = append(actual, finding.Gate)
			}
		}
		if !equalStrings(actual, expected) {
			return fmt.Errorf("decoded audio case %q findings %v != %v", item.Case, actual, expected)
		}
		expectedExit := 0
		if len(expected) > 0 {
			expectedExit = 2
		}
		if item.ExitCode != expectedExit || item.ExpectedExitCode != expectedExit {
			return fmt.Errorf("decoded audio case %q exit code mismatch", item.Case)
		}
	}
	if report.ScoreA.MasterSHA256 != scoreAMasterSHA256 || report.ScoreA.ExitCode != 2 {
		return fmt.Errorf("exact score-A master identity or expected failing exit changed")
	}
	if len(report.ScoreA.Results) != len(expectedLV3ScoreA) {
		return fmt.Errorf("score-A gate status inventory changed")
	}
	for gate, expected := range expectedLV3ScoreA {
		if actual := report.ScoreA.Results[gate]; actual != expected {
			return fmt.Errorf("score-A gate %q status changed: got %q, want %q", gate, actual, expected)
		}
	}
	if report.ScoreA.TemporalEventCount != len(expectedLV3TemporalIntervals) || len(report.ScoreA.TemporalEvents) != len(expectedLV3TemporalIntervals) {
		return fmt.Errorf("score-A temporal event count changed")
	}
	if report.ScoreA.TemporalWindowCount != expectedLV3TemporalWindowCount || len(report.ScoreA.TemporalWindows) != expectedLV3TemporalWindowCount {
		return fmt.Errorf("score-A early-flicker window inventory count changed: reported=%d entries=%d want=%d", report.ScoreA.TemporalWindowCount, len(report.ScoreA.TemporalWindows), expectedLV3TemporalWindowCount)
	}
	if err := validateLV3TemporalInventory(report.ScoreA.TemporalEvents, report.ScoreA.TemporalWindows); err != nil {
		return err
	}
	if report.ScoreA.TemporalReceiptSHA256 == "" {
		return fmt.Errorf("score-A temporal receipt hash is missing")
	}
	failedAudioFindings := make(map[string]bool)
	for _, finding := range report.ScoreA.AudioPlanFindings {
		if finding.Status == "fail" {
			failedAudioFindings[finding.Gate] = true
		}
	}
	for _, gate := range []string{"lufs", "seam-jump-db"} {
		if !failedAudioFindings[gate] {
			return fmt.Errorf("score-A audio/plan finding %q is missing or not failed", gate)
		}
	}
	if len(failedAudioFindings) != 2 {
		return fmt.Errorf("score-A audio/plan failure finding inventory changed")
	}
	foundTransient := false
	for _, detection := range report.ScoreA.TransientDetections {
		if detection.Frame == 1641 && detection.TimestampSeconds == 54.7 {
			foundTransient = true
		}
	}
	if !foundTransient {
		return fmt.Errorf("score-A transient frame 1641 at 54.700 seconds is missing")
	}
	return nil
}

func unpackLV3Bundle(data []byte) (map[string][]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	reader := tar.NewReader(gz)
	files := make(map[string][]byte)
	var total int64
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		name := path.Clean(header.Name)
		if name == "." || name == ".." || strings.HasPrefix(name, "../") || strings.HasPrefix(name, "/") {
			return nil, fmt.Errorf("unsafe archive path %q", header.Name)
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
			return nil, fmt.Errorf("unsupported archive entry type at %q", header.Name)
		}
		if header.Size < 0 || header.Size > 16<<20 {
			return nil, fmt.Errorf("archive entry %q exceeds byte bounds", header.Name)
		}
		if _, duplicate := files[name]; duplicate {
			return nil, fmt.Errorf("duplicate archive path %q", name)
		}
		contents, err := io.ReadAll(io.LimitReader(reader, header.Size+1))
		if err != nil || int64(len(contents)) != header.Size {
			return nil, fmt.Errorf("read archive entry %q: invalid byte count", name)
		}
		total += int64(len(contents))
		if total > 16<<20 {
			return nil, fmt.Errorf("unpacked archive exceeds 16 MiB")
		}
		files[name] = contents
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("archive contains no receipt files")
	}
	return files, nil
}

func validateLV3BundleReferences(report lv3Report, files map[string][]byte) error {
	lookup := func(label, pathText, expectedSHA string) ([]byte, error) {
		clean := path.Clean(filepathSlash(pathText))
		marker := "/.lv3-work/"
		index := strings.LastIndex(clean, marker)
		if index < 0 {
			return nil, fmt.Errorf("%s path is not a compact retained receipt", label)
		}
		relative := path.Clean(clean[index+len(marker):])
		if relative == "." || relative == ".." || strings.HasPrefix(relative, "../") || strings.HasPrefix(relative, "/") {
			return nil, fmt.Errorf("%s resolves to unsafe retained path", label)
		}
		contents := files[relative]
		if contents == nil {
			return nil, fmt.Errorf("%s missing from retained receipt bundle: %s", label, relative)
		}
		if strings.TrimSpace(expectedSHA) != "" {
			digest := sha256.Sum256(contents)
			if hex.EncodeToString(digest[:]) != expectedSHA {
				return nil, fmt.Errorf("%s bundle SHA-256 mismatch", label)
			}
		}
		return contents, nil
	}
	check := func(label, pathText, expectedSHA string) error {
		_, err := lookup(label, pathText, expectedSHA)
		return err
	}
	for _, item := range report.SyntheticCases {
		if err := check(item.Case+" receipt", item.Receipt, item.ReceiptSHA256); err != nil {
			return err
		}
		if err := check(item.Case+" stdout", item.Stdout, item.StdoutSHA256); err != nil {
			return err
		}
		if err := check(item.Case+" stderr", item.Stderr, item.StderrSHA256); err != nil {
			return err
		}
		receiptBytes, err := lookup(item.Case+" receipt", item.Receipt, item.ReceiptSHA256)
		if err != nil {
			return err
		}
		var receipt struct {
			Results map[string]string `json:"results"`
		}
		if err := json.Unmarshal(receiptBytes, &receipt); err != nil || !equalStringMap(receipt.Results, item.Results) {
			return fmt.Errorf("%s retained gate receipt differs from report", item.Case)
		}
		var expectedSubfindings []string
		for _, gate := range expectedLV3Composed[item.Case] {
			if _, direct := item.Results[gate]; !direct {
				expectedSubfindings = append(expectedSubfindings, gate)
			}
		}
		if len(expectedSubfindings) > 0 {
			subreceiptPath := path.Join(path.Dir(filepathSlash(item.Receipt)), "audio-and-plan-quality.json")
			subreceiptBytes, err := lookup(item.Case+" audio/plan subreceipt", subreceiptPath, "")
			if err != nil {
				return err
			}
			var subreceipt struct {
				Findings []struct {
					Gate   string `json:"gate"`
					Status string `json:"status"`
				} `json:"findings"`
			}
			if err := json.Unmarshal(subreceiptBytes, &subreceipt); err != nil {
				return fmt.Errorf("%s audio/plan subreceipt is invalid", item.Case)
			}
			var actual []string
			for _, finding := range subreceipt.Findings {
				if finding.Status == "fail" {
					actual = append(actual, finding.Gate)
				}
			}
			if !equalStrings(actual, expectedSubfindings) {
				return fmt.Errorf("%s audio/plan subreceipt findings differ from planted defect", item.Case)
			}
		}
	}
	for _, item := range report.DecodedAudioCases {
		if err := check(item.Case+" audio receipt", item.Receipt, item.ReceiptSHA256); err != nil {
			return err
		}
		if err := check(item.Case+" audio stdout", item.Stdout, item.StdoutSHA256); err != nil {
			return err
		}
		if err := check(item.Case+" audio stderr", item.Stderr, item.StderrSHA256); err != nil {
			return err
		}
		receiptBytes, err := lookup(item.Case+" audio receipt", item.Receipt, item.ReceiptSHA256)
		if err != nil {
			return err
		}
		var receipt struct {
			Findings []struct {
				Gate   string `json:"gate"`
				Status string `json:"status"`
			} `json:"findings"`
		}
		if err := json.Unmarshal(receiptBytes, &receipt); err != nil {
			return fmt.Errorf("%s audio receipt cannot be parsed", item.Case)
		}
		var actual []string
		for _, finding := range receipt.Findings {
			if finding.Status == "fail" {
				actual = append(actual, finding.Gate)
			}
		}
		if !equalStrings(actual, expectedLV3Audio[item.Case]) {
			return fmt.Errorf("%s audio receipt findings differ from exact expected gates", item.Case)
		}
	}
	if err := check("score-A receipt", report.ScoreA.Receipt, report.ScoreA.ReceiptSHA256); err != nil {
		return err
	}
	if err := check("score-A stdout", report.ScoreA.Stdout, report.ScoreA.StdoutSHA256); err != nil {
		return err
	}
	if err := check("score-A stderr", report.ScoreA.Stderr, report.ScoreA.StderrSHA256); err != nil {
		return err
	}
	receiptDir := path.Dir(filepathSlash(report.ScoreA.Receipt))
	temporalReceipt := path.Join(receiptDir, "temporal-flicker.json")
	if err := check("score-A temporal receipt", temporalReceipt, report.ScoreA.TemporalReceiptSHA256); err != nil {
		return err
	}
	temporalBytes, err := lookup("score-A temporal receipt", temporalReceipt, report.ScoreA.TemporalReceiptSHA256)
	if err != nil {
		return err
	}
	var temporalReceiptData struct {
		Windows []lv3TemporalWindow   `json:"windows"`
		Events  []lv3TemporalInterval `json:"events"`
	}
	if err := json.Unmarshal(temporalBytes, &temporalReceiptData); err != nil {
		return fmt.Errorf("decode exact score-A temporal receipt: %w", err)
	}
	if len(temporalReceiptData.Windows) != expectedLV3TemporalWindowCount || len(temporalReceiptData.Windows) != len(report.ScoreA.TemporalWindows) {
		return fmt.Errorf("score-A temporal receipt window inventory is incomplete")
	}
	for i, window := range temporalReceiptData.Windows {
		if window != report.ScoreA.TemporalWindows[i] {
			return fmt.Errorf("score-A temporal window %d differs from its retained receipt", i+1)
		}
	}
	if len(temporalReceiptData.Events) != len(report.ScoreA.TemporalEvents) {
		return fmt.Errorf("score-A temporal event inventory differs from retained receipt")
	}
	for i, event := range temporalReceiptData.Events {
		if event != report.ScoreA.TemporalEvents[i] {
			return fmt.Errorf("score-A temporal event %d differs from its retained receipt", i+1)
		}
	}
	scoreReceiptBytes, err := lookup("score-A receipt", report.ScoreA.Receipt, report.ScoreA.ReceiptSHA256)
	if err != nil {
		return err
	}
	var scoreReceipt struct {
		Results map[string]string `json:"results"`
	}
	if err := json.Unmarshal(scoreReceiptBytes, &scoreReceipt); err != nil || !equalStringMap(scoreReceipt.Results, expectedLV3ScoreA) {
		return fmt.Errorf("score-A retained main receipt differs from expected status inventory")
	}
	return nil
}

func validateLV3ComposedResults(caseName string, actual map[string]string, planted []string) error {
	expected := map[string]string{
		"transient-frame": "pass", "temporal-flicker": "pass", "text-entrance": "pass",
		"audio-and-plan-quality": "pass", "qr": "pass", "source-stability": "pass",
	}
	if strings.HasPrefix(caseName, "corpus-index-") {
		expected["qr"] = "not-applicable"
	}
	for _, defect := range planted {
		gate := defect
		if _, direct := expected[gate]; !direct {
			gate = "audio-and-plan-quality"
		}
		expected[gate] = "fail"
	}
	if len(actual) != len(expected) {
		return fmt.Errorf("composed case %q gate-result inventory changed: got %d entries, want %d", caseName, len(actual), len(expected))
	}
	for gate, want := range expected {
		got, ok := actual[gate]
		if !ok || got != want {
			return fmt.Errorf("composed case %q gate %q result changed: got %q, want %q", caseName, gate, got, want)
		}
	}
	return nil
}

func validateLV3TemporalInventory(events []lv3TemporalInterval, windows []lv3TemporalWindow) error {
	if len(events) != len(expectedLV3TemporalIntervals) || len(windows) != expectedLV3TemporalWindowCount {
		return fmt.Errorf("score-A temporal inventory size changed: %d events / %d windows", len(events), len(windows))
	}
	computed := make([]lv3TemporalInterval, 0, len(events))
	for i, window := range windows {
		if window.FirstFrame < 0 || window.LastFrame < window.FirstFrame {
			return fmt.Errorf("score-A temporal window %d has invalid frame bounds", i+1)
		}
		start := math.Round(float64(window.FirstFrame)/expectedLV3TemporalFPS*1e6) / 1e6
		end := math.Round(float64(window.LastFrame)/expectedLV3TemporalFPS*1e6) / 1e6
		if window.StartSeconds != start || window.EndSeconds != end {
			return fmt.Errorf("score-A temporal window %d timestamps do not match frame bounds", i+1)
		}
		if i > 0 && (window.FirstFrame < windows[i-1].FirstFrame || window.StartSeconds < windows[i-1].StartSeconds) {
			return fmt.Errorf("score-A temporal windows are not ordered")
		}
		if len(computed) > 0 && window.StartSeconds <= computed[len(computed)-1].EndSeconds+1/expectedLV3TemporalFPS {
			group := &computed[len(computed)-1]
			group.EndSeconds = window.EndSeconds
			group.LastFrame = window.LastFrame
			group.WindowCount++
			continue
		}
		computed = append(computed, lv3TemporalInterval{
			StartSeconds: window.StartSeconds, EndSeconds: window.EndSeconds,
			FirstFrame: window.FirstFrame, LastFrame: window.LastFrame, WindowCount: 1,
		})
	}
	if len(computed) != len(events) {
		return fmt.Errorf("score-A grouped intervals do not cover the retained temporal windows")
	}
	for i, want := range expectedLV3TemporalIntervals {
		if computed[i] != events[i] {
			return fmt.Errorf("score-A temporal event %d frame/time bounds or window count disagree with its retained windows", i+1)
		}
		if events[i] != want {
			return fmt.Errorf("score-A temporal event %d differs from the frozen frame/time inventory", i+1)
		}
	}
	return nil
}

func filepathSlash(pathText string) string { return strings.ReplaceAll(pathText, "\\", "/") }

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func equalStringMap(left, right map[string]string) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range right {
		if left[key] != value {
			return false
		}
	}
	return true
}

func lv3MediaResponse(scenario string, report lv3Report, set *scenariovalidationv1.RetainedEvidenceSet, reportSHA string) *connect.Response[scenariovalidationv1.ValidateScenarioResponse] {
	now := time.Now()
	levels := []*commonv1.LocalMaturityLevel{
		{Id: "L0", Name: "Retained media evidence unavailable", StatusLabel: "Unavailable", NextUnlock: "A catalog-published production-gate report."},
		{Id: "L1", Name: "Media matrix inspectable", StatusLabel: "Foundation", NextUnlock: "Exact planted-defect expectations and score-A status."},
		{Id: "L2", Name: "Media gate matrix verified", StatusLabel: "Complete", CapabilitySummary: "Every retained synthetic case matches its planted expectation and the exact score-A status inventory is unchanged."},
	}
	local := &commonv1.LocalMaturityAssessment{CurrentLevel: "L2", Clean: true, Levels: levels}
	assessment := &commonv1.MaturityAssessment{Scenario: scenario, Provider: "prompt-manager", Phase: lv3MediaPhase, Version: "1.0.0", Local: local}
	assessment.Presentation = maturityassessment.BuildPhasePresentation(assessment)
	detail, _ := structpb.NewStruct(map[string]any{
		"fixture_separation": "synthetic media is separate from immutable exact score-A master",
		"producer":           set.GetProducer(), "producer_receipt_id": set.GetProducerReceiptId(),
		"producer_run_id": set.GetRunId(), "candidate_identity": set.GetCandidateIdentity(),
		"catalog_digest": set.GetCatalogDigest(), "retained_artifact_count": len(set.GetArtifacts()),
		"report_sha256": reportSHA, "synthetic_composed_cases": report.Summary.SyntheticCasesPassed,
		"decoded_audio_cases":            report.Summary.DecodedAudioCasesPassed,
		"score_a_master_sha256":          report.ScoreA.MasterSHA256,
		"score_a_temporal_flicker_count": report.ScoreA.TemporalEventCount,
		"score_a_transient_frame":        1641, "score_a_transient_timestamp_seconds": 54.7,
		"score_a_statuses":                             report.ScoreA.Results,
		"corrected_lv1_export_verified":                false,
		"authored_cut_and_audio_join_inputs_available": false,
	})
	native, _ := anypb.New(detail)
	return connect.NewResponse(&scenariovalidationv1.ValidateScenarioResponse{
		Scenario: scenario, Status: scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_PASSED,
		Assessment: assessment, NativeDetail: native,
		Metrics: &commonv1.ExecutionMetrics{StartedAt: timestamppb.New(now), CompletedAt: timestamppb.Now()},
	})
}
