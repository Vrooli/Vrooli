package validation

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"google.golang.org/protobuf/types/known/timestamppb"

	experimentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment"
	experimentconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment/experiment_v1connect"
)

const (
	acceptanceTargetRevision = "portable-voice-v2"
	acceptanceMethod         = "audio-tools-acceptance-v2"
	acceptanceCohort         = "voice-pilot-en-v1"
	acceptancePolicy         = "policy-v1"
	compositeEvidenceMaxAge  = 24 * time.Hour
)

var compositeRequiredRows = []string{
	"dictation-trust", "provider-parity", "speaker-policy", "provider-evidence",
	"mobile-recovery", "interactive-latency", "corpus-quality", "owned-settlement",
	"explicit-routing", "host-portability", "private-lifecycle", "acceptance-integrity",
	"desktop-dictation-parity", "adapter-maintainability", "efficient-model-selection",
	"advanced-voice-workflows", "standalone-offer-upgrade", "offline-install-lifecycle",
}

type providerCell struct {
	Engine   string `json:"engine_id"`
	Model    string `json:"model_id"`
	Strategy string `json:"strategy"`
	Device   string `json:"device_profile"`
}

type sourceAttempt struct {
	ArtifactRef string       `json:"artifact_ref"`
	ObservedAt  time.Time    `json:"observed_at"`
	Lane        string       `json:"execution_lane"`
	Cell        providerCell `json:"provider_cell"`
	Result      string       `json:"result"`
}

// Keep the original observations even when a later attempt succeeded. The
// report has no raw machine payload, transcript or recording.
type acceptanceReport struct {
	Build    string                     `json:"build"`
	Rows     map[string][]sourceAttempt `json:"observations"`
	Missing  []string                   `json:"missing_rows"`
	Excluded map[string]int             `json:"excluded"`
	Mixed    bool                       `json:"mixed_provider_cells"`
	cell     providerCell
}

func (r acceptanceReport) complete() bool {
	return len(r.Rows) == len(compositeRequiredRows) && len(r.Missing) == 0 && !r.Mixed
}

func (h *handlers) runAcceptanceJoin(ctx cliapp.RunContext) error {
	if h.core == nil {
		return errors.New("validation run-acceptance-join requires the scenario CLI core")
	}
	httpClient, baseURL := cliapp.NewConnectHTTPClient(h.core)
	client := experimentconnect.NewExperimentServiceClient(httpClient, baseURL)
	var data *experimentv1.ListQualificationEvidenceResponse
	path := ctx.Flag("receipt-path")
	if path != "" {
		var err error
		data, err = readReceiptArchive(path)
		if err != nil {
			return err
		}
	} else {
		// The list itself is the preflight. Never promote a client-supplied
		// archive into the lab or the serving evidence store.
		resp, err := client.ListQualificationEvidence(context.Background(), connect.NewRequest(&experimentv1.ListQualificationEvidenceRequest{}))
		if err != nil {
			return fmt.Errorf("%w (use --receipt-path to inspect a local archive)", qualificationEvidenceError(err, "validation run-acceptance-join"))
		}
		data = resp.Msg
	}
	build, err := audioToolsBuildIdentity(httpClient, baseURL)
	if err != nil {
		return err
	}
	now := h.Now().UTC()
	report := assessReceipts(data.GetEvidence(), build, now)
	complete := path == "" && report.complete()
	artifact := ""
	if path == "" {
		machine, err := report.machineJSON()
		if err != nil {
			return err
		}
		digest := sha256.Sum256(machine)
		artifact = fmt.Sprintf("audio-tools:acceptance-join:%s:%x", now.Format("20060102T150405.000000000Z"), digest[:8])
		_, err = client.RecordQualificationEvidence(context.Background(), connect.NewRequest(&experimentv1.RecordQualificationEvidenceRequest{Evidence: &experimentv1.QualificationEvidence{
			EngineId: "acceptance-join", ModelId: acceptanceTargetRevision, Strategy: "composite", PolicyProfile: acceptancePolicy,
			Kind: experimentv1.QualificationEvidenceKind_QUALIFICATION_EVIDENCE_KIND_ACCEPTANCE_COMPOSITE, Passed: complete,
			ArtifactRef: artifact, MachineJson: string(machine), ObservedAt: timestamppb.New(now),
		}}))
		if err != nil {
			return cliapp.WrapAPIError("record acceptance join", err, nil)
		}
	}
	if ctx.JSON() {
		if err := json.NewEncoder(ctx.Stdout()).Encode(map[string]any{
			"passed": complete, "acceptance_complete": complete, "inspection_only": path != "", "artifact_ref": artifact,
			"source_count": len(data.GetEvidence()), "build": build, "missing_rows": report.Missing,
			"observations": report.Rows, "excluded": report.Excluded, "mixed_provider_cells": report.Mixed,
		}); err != nil {
			return err
		}
	} else {
		if path != "" {
			fmt.Fprintln(ctx.Stdout(), "Local inspection only. This archive cannot qualify product outcomes.")
		}
		fmt.Fprintf(ctx.Stdout(), "Assessed %d records for %s. %d of %d required rows unproven.\n", len(data.GetEvidence()), build, len(report.Missing), len(compositeRequiredRows))
	}
	if path != "" {
		return nil
	}
	if !complete {
		return fmt.Errorf("acceptance join incomplete: %d of %d required rows unproven", len(report.Missing), len(compositeRequiredRows))
	}
	return nil
}

func (r acceptanceReport) machineJSON() ([]byte, error) {
	device := r.cell.Device
	if r.Mixed {
		device = "mixed"
	} else if device == "" {
		device = "unobserved"
	}
	claims := map[string]any{}
	for row, attempts := range r.Rows {
		if !slices.Contains(r.Missing, row) {
			claims[row] = map[string]any{"target_id": row, "in_band": true, "negative_controls_passed": true, "sources": attempts}
		}
	}
	return json.Marshal(map[string]any{
		"target_revision": acceptanceTargetRevision, "method": acceptanceMethod, "cohort": acceptanceCohort, "build": r.Build,
		"policy_revision": acceptancePolicy, "corpus_revision": acceptanceCohort, "execution_lane": "composite", "simulated_as_native": false,
		"device_profile": device, "provider_cell": providerCell{"acceptance-join", acceptanceTargetRevision, "composite", device},
		"acceptance": claims, "acceptance_complete": r.complete(), "details": r,
	})
}

func assessReceipts(items []*experimentv1.QualificationEvidence, build string, now time.Time) acceptanceReport {
	r := acceptanceReport{Build: build, Rows: make(map[string][]sourceAttempt), Missing: []string{}, Excluded: map[string]int{}}

	for _, item := range items {
		if item == nil || item.EngineId == "acceptance-join" || item.Strategy == "composite" {
			r.Excluded["composite_or_missing"]++
			continue
		}
		if item.Kind == experimentv1.QualificationEvidenceKind_QUALIFICATION_EVIDENCE_KIND_MODEL_MEMORY {
			r.Excluded["model_memory_only"]++
			continue
		}
		var env map[string]any
		if json.Unmarshal([]byte(item.MachineJson), &env) != nil || env["target_revision"] != acceptanceTargetRevision ||
			env["method"] != acceptanceMethod || env["cohort"] != acceptanceCohort || env["policy_revision"] != acceptancePolicy || env["corpus_revision"] != acceptanceCohort {
			r.Excluded["unrelated_or_invalid"]++
			continue
		}
		if !concreteMatrixIdentity(build) || env["build"] != build {
			r.Excluded["different_build"]++
			continue
		}
		if !item.ObservedAt.IsValid() || item.ObservedAt.AsTime().After(now) || now.Sub(item.ObservedAt.AsTime()) > compositeEvidenceMaxAge {
			r.Excluded["outside_time_window"]++
			continue
		}
		lane, _ := env["execution_lane"].(string)
		if lane == "composite" {
			r.Excluded["composite_or_missing"]++
			continue
		}
		device, _ := env["device_profile"].(string)
		scope := providerCell{safeIdentifier(item.EngineId), safeIdentifier(item.ModelId), safeIdentifier(item.Strategy), safeIdentifier(device)}
		fields, _ := env["provider_cell"].(map[string]any)
		ref := safeIdentifier(item.ArtifactRef)
		if lane != "native" && lane != "simulated" {
			lane = "invalid"
		}

		valid := ref != "" && scope.Engine != "" && scope.Model != "" && scope.Strategy != "" && scope.Device != "" &&
			fields["engine_id"] == scope.Engine && fields["model_id"] == scope.Model && fields["strategy"] == scope.Strategy &&
			fields["device_profile"] == scope.Device && item.PolicyProfile == acceptancePolicy
		if observed, exists := env["observed_at"]; exists {
			stamp, _ := observed.(string)
			parsed, err := time.Parse(time.RFC3339Nano, stamp)
			valid = valid && err == nil && parsed.Equal(item.ObservedAt.AsTime())
		}
		claims, _ := env["acceptance"].(map[string]any)
		for _, row := range compositeRequiredRows {
			raw, found := claims[row]
			if !found {
				continue
			}
			claim, _ := raw.(map[string]any)
			result := "invalid"
			if valid {
				result = assessClaim(item, env, row, claim)
			}
			if valid && lane == "native" {
				if r.cell == (providerCell{}) {
					r.cell = scope
				}
				r.Mixed = r.Mixed || r.cell != scope
			}
			attempt := sourceAttempt{ref, item.ObservedAt.AsTime(), lane, scope, result}
			r.Rows[row] = append(r.Rows[row], attempt)
		}
	}
	for _, row := range compositeRequiredRows {
		attempts := r.Rows[row]
		if len(attempts) == 0 || r.Mixed || slices.ContainsFunc(attempts, func(s sourceAttempt) bool { return s.Result != "passed" }) {
			r.Missing = append(r.Missing, row)
		}
	}
	return r
}

// Only expose bounded metadata tokens in reports, even for malformed imports.
var receiptIdentifier = regexp.MustCompile(`^[a-zA-Z0-9_.:+/@-]{1,384}$`)

func safeIdentifier(value string) string {
	if !concreteMatrixIdentity(value) || !receiptIdentifier.MatchString(value) {
		return ""
	}
	return value
}

func assessClaim(item *experimentv1.QualificationEvidence, env map[string]any, row string, claim map[string]any) string {
	lane, _ := env["execution_lane"].(string)
	if env["simulated_as_native"] != false || claim["target_id"] != row ||
		claim["target_revision"] != acceptanceTargetRevision || claim["method"] != acceptanceMethod ||
		claim["execution_lane"] != lane || claim["receipt_reference"] != item.ArtifactRef || claim["simulated_as_native"] != false {
		return "invalid"
	}
	if !item.Passed || claim["in_band"] != true || claim["negative_controls_passed"] != true {
		return "failed"
	}
	if lane == "simulated" && item.EngineId == "simulated-policy" && item.ModelId == "simulation-v1" && item.Strategy == "simulation" &&
		item.Kind == experimentv1.QualificationEvidenceKind_QUALIFICATION_EVIDENCE_KIND_ACCEPTANCE_COMPOSITE && simulatedClaimChecksMatch(row, claim["checks"]) {
		return "simulation_only"
	}
	if lane != "native" || item.EngineId == "simulated-policy" || item.ModelId == "simulation-v1" || item.Strategy == "simulation" {
		return "invalid"
	}
	switch item.Kind {
	case experimentv1.QualificationEvidenceKind_QUALIFICATION_EVIDENCE_KIND_CORPUS_QUALITY:
		if row != "corpus-quality" || !corpusQualityReportMatches(item, env) {
			return "invalid"
		}
	case experimentv1.QualificationEvidenceKind_QUALIFICATION_EVIDENCE_KIND_DEVICE:
		if row != "host-portability" || !hostPortabilityMatrixComplete(env) {
			return "invalid"
		}
	case experimentv1.QualificationEvidenceKind_QUALIFICATION_EVIDENCE_KIND_BROWSER_PRODUCT_PATH:
		if row == "corpus-quality" || (row == "host-portability" && !hostPortabilityMatrixComplete(env)) {
			return "invalid"
		}
	default:
		return "invalid"
	}
	return "passed"
}

func corpusQualityReportMatches(item *experimentv1.QualificationEvidence, envelope map[string]any) bool {
	if item.GetKind() != experimentv1.QualificationEvidenceKind_QUALIFICATION_EVIDENCE_KIND_CORPUS_QUALITY {
		return false
	}
	measurement, _ := envelope["quality_measurement"].(map[string]any)
	cohort, _ := measurement["corpus"].(map[string]any)
	cell, _ := measurement["provider_cell"].(map[string]any)
	return measurement["schema_version"] == "corpus-quality-subgroups-v3" && measurement["passed"] == true &&
		cohort["eligible"] == true && cohort["revision"] == envelope["corpus_revision"] &&
		cell["engine_id"] == item.GetEngineId() && cell["model_id"] == item.GetModelId() &&
		cell["strategy"] == item.GetStrategy() && cell["capability"] == "stt" && cell["policy_profile"] == item.GetPolicyProfile()
}

func simulatedClaimChecksMatch(row string, raw any) bool {
	want := simulatedChecks[row]
	gotRaw, ok := raw.([]any)
	if !ok || len(want) == 0 || len(gotRaw) != len(want) {
		return false
	}
	for i, value := range gotRaw {
		if value != want[i] {
			return false
		}
	}
	return true
}

// hostPortabilityMatrixComplete prevents a scalar acceptance claim from
// hiding an omitted or under-evidenced required host cell. D3-D6 are
// explicitly outside the required matrix and must remain unclaimed.
func hostPortabilityMatrixComplete(envelope map[string]any) bool {
	details, ok := envelope["details"].(map[string]any)
	if !ok {
		return false
	}
	cpu, ok := details["d1_cpu"].(map[string]any)
	if !ok || !hostCellEvidenceComplete(cpu, hostCellExpectation{
		profile: "D1-linux-amd64-cpu", state: "available", inference: "passed",
		engineID: "whisper-local", modelID: "whisper-small", route: "whisper.cpp-cpu",
		accelerator: "none",
	}) {
		return false
	}
	if !d1AcceleratorCellComplete(details) {
		return false
	}
	d2, ok := details["d2"].(map[string]any)
	return ok && hostCellEvidenceComplete(d2, hostCellExpectation{
		profile: "D2-linux-amd64-constrained", state: "available", inference: "passed",
		engineID: "sherpa-streaming", modelID: "sherpa-onnx-streaming-zipformer-en-2023-06-26",
		route: "sherpa-streaming-zipformer-en-2023-06-26", accelerator: "none",
		resourceCPUs: 2, resourceMemory: 4 * 1024 * 1024 * 1024,
	})
}

type hostCellExpectation struct {
	profile, state, inference, engineID, modelID, route, accelerator string
	resourceCPUs, resourceMemory                                     int64
}

// hostCellEvidenceComplete validates the host/browser observation and its
// matching product-path receipt as one cell. A passing inference smoke alone
// cannot qualify a cell because it does not prove the user-facing route.
func hostCellEvidenceComplete(cell map[string]any, want hostCellExpectation) bool {
	if cell["profile_id"] != want.profile || cell["state"] != want.state || cell["inference"] != want.inference ||
		cell["engine_id"] != want.engineID || cell["model_id"] != want.modelID || cell["selected_route"] != want.route ||
		cell["os"] != "linux" || !nonblankEvidence(cell["os_version"]) || cell["architecture"] != "amd64" ||
		cell["browser"] != "Chromium" || !nonblankEvidence(cell["browser_version"]) ||
		!concreteEvidenceText(cell["device_identity"]) ||
		!nonblankEvidence(cell["engine_version"]) || !nonblankEvidence(cell["model_revision"]) ||
		positiveEvidenceNumber(cell["cpu_count"]) == 0 ||
		positiveEvidenceNumber(cell["memory_total_bytes"]) == 0 {
		return false
	}
	accelerator := cell["accelerator_identity"]
	if want.accelerator == "assigned" {
		if !concreteEvidenceText(accelerator) || accelerator == "none" || accelerator == "cpu-only" {
			return false
		}
	} else if accelerator != want.accelerator {
		return false
	}
	if want.resourceCPUs > 0 && positiveEvidenceNumber(cell["resource_cpu_limit"]) != want.resourceCPUs {
		return false
	}
	if want.resourceMemory > 0 && positiveEvidenceNumber(cell["resource_memory_limit_bytes"]) != want.resourceMemory {
		return false
	}
	artifact, _ := cell["artifact_ref"].(string)
	artifactHash, _ := cell["artifact_sha256"].(string)
	if strings.TrimSpace(artifact) == "" || !matrixSHA256Pattern.MatchString(artifactHash) ||
		!nonblankEvidence(cell["product_path"]) || cell["product_path_status"] != "passed" {
		return false
	}
	product, ok := cell["product_path_receipt"].(map[string]any)
	if !ok || product["outcome"] != "passed" || product["engine_id"] != want.engineID ||
		product["model_id"] != want.modelID || product["selected_route"] != want.route ||
		product["artifact_ref"] != artifact || product["artifact_sha256"] != artifactHash ||
		!concreteEvidenceText(product["visible_transcript_ref"]) {
		return false
	}
	return true
}

// d1AcceleratorCellComplete accepts either a qualified Kyutai inference or a
// properly evidenced explicit-unavailable cell. The fallback must have run
// through the product path and be tied to the same host/browser artifact;
// inventory availability by itself is never evidence of a usable fallback.
func d1AcceleratorCellComplete(details map[string]any) bool {
	cell, ok := details["d1_accelerator"].(map[string]any)
	if !ok {
		return false
	}
	if cell["engine_id"] == "kyutai" && cell["model_id"] == "kyutai/stt-1b-en_fr" && cell["state"] == "available" && cell["inference"] == "passed" {
		return hostCellEvidenceComplete(cell, hostCellExpectation{
			profile: "D1-linux-amd64-accelerator", state: "available", inference: "passed",
			engineID: "kyutai", modelID: "kyutai/stt-1b-en_fr", route: "kyutai", accelerator: "assigned",
		})
	}
	if cell["engine_id"] != "kyutai" || cell["model_id"] != "kyutai/stt-1b-en_fr" || cell["state"] != "unavailable" || cell["inference"] != "not_run" || !nonblankEvidence(cell["reason"]) {
		return false
	}
	if !concreteEvidenceText(cell["engine_version"]) || !concreteEvidenceText(cell["model_revision"]) {
		return false
	}
	path, ok := cell["fallback_product_path"].(map[string]any)
	if !ok || path["outcome"] != "passed" || path["engine_id"] != "sherpa-streaming" || path["model_id"] != "sherpa-onnx-streaming-zipformer-en-2023-06-26" || path["selected_route"] != "sherpa-streaming-zipformer-en-2023-06-26" || path["visible_fallback"] != true || !nonblankEvidence(path["visible_transcript_ref"]) {
		return false
	}
	if cell["artifact_ref"] != path["artifact_ref"] || cell["artifact_sha256"] != path["artifact_sha256"] ||
		cell["accelerator_identity"] != "none" {
		return false
	}
	fallbackCell := make(map[string]any, len(cell)+5)
	for key, value := range cell {
		fallbackCell[key] = value
	}
	fallbackCell["engine_id"] = "sherpa-streaming"
	fallbackCell["model_id"] = "sherpa-onnx-streaming-zipformer-en-2023-06-26"
	fallbackCell["selected_route"] = "sherpa-streaming-zipformer-en-2023-06-26"
	fallbackCell["state"] = "available"
	fallbackCell["inference"] = "passed"
	fallbackCell["product_path_receipt"] = path
	fallbackCell["product_path"] = "visible Sherpa fallback in Dictation Studio"
	fallbackCell["product_path_status"] = "passed"
	fallbackCell["model_revision"] = path["model_revision"]
	fallbackCell["engine_version"] = path["engine_version"]
	return hostCellEvidenceComplete(fallbackCell, hostCellExpectation{
		profile: "D1-linux-amd64-accelerator", state: "available", inference: "passed",
		engineID: "sherpa-streaming", modelID: "sherpa-onnx-streaming-zipformer-en-2023-06-26",
		route: "sherpa-streaming-zipformer-en-2023-06-26", accelerator: "none",
	})
}

func positiveEvidenceNumber(value any) int64 {
	switch number := value.(type) {
	case float64:
		if number > 0 {
			return int64(number)
		}
	case int:
		if number > 0 {
			return int64(number)
		}
	case int64:
		if number > 0 {
			return number
		}
	case uint64:
		if number > 0 && number <= uint64(^uint64(0)>>1) {
			return int64(number)
		}
	}
	return 0
}

func nonblankEvidence(value any) bool {
	s, ok := value.(string)
	return ok && strings.TrimSpace(s) != ""
}

func concreteEvidenceText(value any) bool {
	s, ok := value.(string)
	if !ok {
		return false
	}
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "", "unknown", "unavailable", "none", "unassigned", "placeholder":
		return false
	default:
		return true
	}
}
