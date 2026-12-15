// Package childresult owns Research Desk's interpretation of managed child
// result reports. Agent Manager remains the source of run identity and results.
package childresult

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"
)

const (
	ContractSchema    = "research-desk.result-contract/v1"
	ReportSchemaV1    = "research-desk.child-result/v1"
	ReportSchema      = "research-desk.child-result/v2"
	ChildResultSchema = "research-desk.child-result-schema/v1"
	ArtifactRefPrefix = "agent-manager-artifact:"
	MaxReportBytes    = 64 * 1024
	MaxPairs          = 32
	MaxArtifacts      = 64
	MaxReceipts       = 32
	MaxRefBytes       = 1024
)

type contractSnapshot struct {
	Schema         string `json:"schema"`
	Topic          string `json:"topic"`
	Workstream     string `json:"workstream"`
	RevisionSHA256 string `json:"revision_sha256"`
	SnapshotSHA256 string `json:"snapshot_sha256"`
	SourceModel    struct {
		Path   string `json:"path"`
		SHA256 string `json:"sha256"`
	} `json:"source_model"`
	RequiredResult struct {
		State      string `json:"state"`
		Dimensions []struct {
			ID           string                 `json:"id"`
			Target       string                 `json:"target"`
			EvidenceRule *DimensionEvidenceRule `json:"evidence_rule,omitempty"`
		} `json:"dimensions"`
	} `json:"required_result"`
	QualityGates struct {
		State  string `json:"state"`
		Checks []struct {
			ID      string   `json:"id"`
			Targets []string `json:"targets"`
			Method  struct {
				Kind string `json:"kind"`
			} `json:"method"`
		} `json:"checks"`
	} `json:"quality_gates"`
	NeededBy struct {
		State string `json:"state"`
	} `json:"needed_by"`
	EvidenceRefs []struct {
		Kind   string `json:"kind"`
		Ref    string `json:"ref"`
		SHA256 string `json:"sha256"`
	} `json:"evidence_refs"`
	ChildResultSchema *childResultSchemaBinding `json:"child_result_schema,omitempty"`
}

// DimensionEvidenceRule is an immutable selector into one Research Desk-owned
// landing contract. The child report supplies only an opaque run artifact ID.
type DimensionEvidenceRule struct {
	Schema         string `json:"schema"`
	Owner          string `json:"owner"`
	Version        string `json:"version"`
	Topic          string `json:"topic"`
	Workstream     string `json:"workstream"`
	Role           string `json:"role"`
	Path           string `json:"path"`
	VerifierPath   string `json:"verifier_path"`
	VerifierSHA256 string `json:"verifier_sha256"`
	RuleSHA256     string `json:"rule_sha256"`
}

func validDimensionEvidenceRule(rule *DimensionEvidenceRule, topic, workstream string) bool {
	if rule == nil || rule.Schema != "research-desk.dimension-owner-rule/v1" || rule.Owner != "research-desk.landing" || rule.Version != "v1" ||
		rule.Topic != topic || rule.Workstream != workstream || !validName(rule.Topic) || !validName(rule.Workstream) || !validName(rule.Role) ||
		!validDigest(rule.VerifierSHA256) || !validDigest(rule.RuleSHA256) {
		return false
	}
	if rule.VerifierPath != "topics/"+topic+"/work/"+workstream+"/verify_landing.py" {
		return false
	}
	if rule.Path == "" || path.IsAbs(rule.Path) || strings.Contains(rule.Path, "\\") || strings.ContainsRune(rule.Path, 0) || path.Clean(rule.Path) != rule.Path {
		return false
	}
	for _, part := range strings.Split(rule.Path, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func validName(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for index, char := range value {
		ok := char >= 'A' && char <= 'Z' || char >= 'a' && char <= 'z' || char >= '0' && char <= '9'
		if index > 0 {
			ok = ok || char == '.' || char == '_' || char == '-'
		}
		if !ok {
			return false
		}
	}
	return true
}

type childResultSchemaBinding struct {
	Schema     string          `json:"schema"`
	Path       string          `json:"path"`
	SHA256     string          `json:"sha256"`
	JSONSchema json.RawMessage `json:"json_schema"`
}

type GateTarget struct {
	CheckID string `json:"check_id"`
	Target  string `json:"target"`
}

type ArtifactRef struct {
	Ref    string `json:"ref"`
	SHA256 string `json:"sha256"`
}

type DimensionArtifactRef struct {
	DimensionID string `json:"dimension_id"`
	Ref         string `json:"ref"`
	SHA256      string `json:"sha256"`
}

type GateReceiptRef struct {
	CheckID string `json:"check_id"`
	Target  string `json:"target"`
	Ref     string `json:"ref"`
	SHA256  string `json:"sha256"`
}

// Report is a bounded source-owned envelope. It binds submitted artifacts and
// receipt references to exact contract gates without asserting their truth.
type Report struct {
	Schema                 string                 `json:"schema"`
	ContractRevisionSHA256 string                 `json:"contract_revision_sha256"`
	Workstream             string                 `json:"workstream"`
	Partition              []GateTarget           `json:"partition"`
	DimensionArtifacts     []DimensionArtifactRef `json:"dimension_artifacts"`
	Artifacts              []ArtifactRef          `json:"artifacts"`
	GateReceipts           []GateReceiptRef       `json:"gate_receipts"`
}

func ParseContract(raw []byte, expectedSHA256 string) (*contractSnapshot, error) {
	if len(raw) == 0 || len(raw) > MaxReportBytes {
		return nil, errors.New("contract snapshot is empty or exceeds the bounded size")
	}
	digest := sha256.Sum256(raw)
	if !validDigest(expectedSHA256) || hex.EncodeToString(digest[:]) != expectedSHA256 {
		return nil, errors.New("contract snapshot SHA-256 does not match its exact bytes")
	}
	if err := rejectDuplicateJSONKeys(raw); err != nil {
		return nil, fmt.Errorf("contract snapshot is ambiguous JSON: %w", err)
	}
	var snapshot contractSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return nil, fmt.Errorf("decode contract snapshot: %w", err)
	}
	if snapshot.Schema != ContractSchema || strings.TrimSpace(snapshot.Topic) == "" || strings.TrimSpace(snapshot.Workstream) == "" || !validDigest(snapshot.RevisionSHA256) || !validDigest(snapshot.SnapshotSHA256) {
		return nil, errors.New("contract snapshot identity or hashes are missing")
	}
	var content map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&content); err != nil {
		return nil, fmt.Errorf("decode contract snapshot content: %w", err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("contract snapshot contains trailing JSON")
	}
	if err := validateDimensionEvidenceRuleShape(content); err != nil {
		return nil, err
	}
	revision := map[string]any{}
	for _, key := range []string{"schema", "topic", "workstream", "source_model", "required_result", "quality_gates", "needed_by"} {
		value, ok := content[key]
		if !ok {
			return nil, fmt.Errorf("contract snapshot is missing %s", key)
		}
		revision[key] = value
	}
	if got := canonicalDigest(revision); got != snapshot.RevisionSHA256 {
		return nil, errors.New("contract revision SHA-256 does not match its content")
	}
	delete(content, "snapshot_sha256")
	if got := canonicalDigest(content); got != snapshot.SnapshotSHA256 {
		return nil, errors.New("contract snapshot SHA-256 does not match its content")
	}
	if declared, exists := content["child_result_schema"]; exists && declared == nil {
		return nil, errors.New("contract child-result schema declaration must not be null")
	}
	if binding := snapshot.ChildResultSchema; binding != nil {
		expectedPath := "result-schemas/" + snapshot.Topic + "--" + snapshot.Workstream + ".schema.json"
		if binding.Schema != ChildResultSchema || binding.Path != expectedPath || !validDigest(binding.SHA256) || len(binding.JSONSchema) == 0 {
			return nil, errors.New("contract child-result schema binding is missing, unsupported or unsafe")
		}
		var schema any
		decoder := json.NewDecoder(bytes.NewReader(binding.JSONSchema))
		decoder.UseNumber()
		if err := decoder.Decode(&schema); err != nil {
			return nil, fmt.Errorf("decode frozen child-result schema: %w", err)
		}
		if structuredSchemaDigest(schema) != binding.SHA256 {
			return nil, errors.New("frozen child-result schema digest does not match its canonical JSON Schema")
		}
	}
	if snapshot.QualityGates.State != "known" && snapshot.QualityGates.State != "unknown" {
		return nil, errors.New("contract quality-gates state is unsupported")
	}
	if snapshot.SourceModel.Path == "" || !validDigest(snapshot.SourceModel.SHA256) {
		return nil, errors.New("contract source model binding is missing or malformed")
	}
	if snapshot.NeededBy.State != "known" && snapshot.NeededBy.State != "unknown" {
		return nil, errors.New("contract needed-by state is unsupported")
	}
	for _, evidence := range snapshot.EvidenceRefs {
		if evidence.Kind == "" || !validRef(evidence.Ref) || !validDigest(evidence.SHA256) {
			return nil, errors.New("contract evidence reference is incomplete or malformed")
		}
	}
	seenChecks := map[string]struct{}{}
	gateCount := 0
	for _, check := range snapshot.QualityGates.Checks {
		if check.ID == "" {
			return nil, errors.New("contract quality-gate check identity is missing")
		}
		if _, duplicate := seenChecks[check.ID]; duplicate {
			return nil, errors.New("contract repeats a quality-gate check")
		}
		seenChecks[check.ID] = struct{}{}
		seenTargets := map[string]struct{}{}
		for _, target := range check.Targets {
			if target == "" {
				return nil, errors.New("contract gate target is missing")
			}
			if _, duplicate := seenTargets[target]; duplicate {
				return nil, errors.New("contract repeats a target for one gate")
			}
			seenTargets[target] = struct{}{}
			gateCount++
		}
	}
	if snapshot.QualityGates.State == "known" && gateCount == 0 {
		return nil, errors.New("known quality-gate contract has no gate targets")
	}
	if snapshot.RequiredResult.State != "known" && snapshot.RequiredResult.State != "unknown" {
		return nil, errors.New("contract required-result state is unsupported")
	}
	seenDimensions := map[string]struct{}{}
	for _, dimension := range snapshot.RequiredResult.Dimensions {
		if dimension.ID == "" || strings.TrimSpace(dimension.Target) == "" {
			return nil, errors.New("contract required-result dimension identity or target is missing")
		}
		if dimension.EvidenceRule != nil && !validDimensionEvidenceRule(dimension.EvidenceRule, snapshot.Topic, snapshot.Workstream) {
			return nil, errors.New("contract required-result dimension evidence owner binding is malformed or out of scope")
		}
		if _, exists := seenDimensions[dimension.ID]; exists {
			return nil, errors.New("contract repeats a required-result dimension")
		}
		seenDimensions[dimension.ID] = struct{}{}
	}
	if snapshot.RequiredResult.State == "known" && len(snapshot.RequiredResult.Dimensions) == 0 {
		return nil, errors.New("known required-result contract has no dimensions")
	}
	return &snapshot, nil
}

func validateDimensionEvidenceRuleShape(content map[string]any) error {
	required, ok := content["required_result"].(map[string]any)
	if !ok {
		return nil
	}
	dimensions, ok := required["dimensions"].([]any)
	if !ok {
		return nil
	}
	want := map[string]struct{}{"schema": {}, "owner": {}, "version": {}, "topic": {}, "workstream": {}, "role": {},
		"path": {}, "verifier_path": {}, "verifier_sha256": {}, "rule_sha256": {}}
	for _, value := range dimensions {
		row, ok := value.(map[string]any)
		if !ok {
			continue
		}
		raw, exists := row["evidence_rule"]
		if !exists {
			continue
		}
		rule, ok := raw.(map[string]any)
		if !ok {
			return errors.New("contract dimension evidence owner binding must be an exact object")
		}
		for key := range rule {
			if _, ok := want[key]; !ok {
				return errors.New("contract dimension evidence owner binding has an unsupported field")
			}
		}
		if len(rule) != len(want) {
			return errors.New("contract dimension evidence owner binding omits a required field")
		}
	}
	return nil
}

func ParseReport(raw []byte, snapshot *contractSnapshot) (*Report, error) {
	if snapshot == nil || len(raw) == 0 || len(raw) > MaxReportBytes {
		return nil, errors.New("report or contract is unavailable or exceeds the bounded size")
	}
	if err := rejectDuplicateJSONKeys(raw); err != nil {
		return nil, fmt.Errorf("child result report is ambiguous JSON: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var shape map[string]json.RawMessage
	if err := json.Unmarshal(raw, &shape); err != nil || shape == nil {
		return nil, errors.New("child result report must be one JSON object")
	}
	for _, key := range []string{"schema", "contract_revision_sha256", "workstream", "partition", "dimension_artifacts", "artifacts", "gate_receipts"} {
		value, ok := shape[key]
		if !ok {
			return nil, fmt.Errorf("child result report is missing %s", key)
		}
		if key == "partition" || key == "dimension_artifacts" || key == "artifacts" || key == "gate_receipts" {
			trimmed := bytes.TrimSpace(value)
			if len(trimmed) == 0 || trimmed[0] != '[' {
				return nil, fmt.Errorf("child result report %s must be an array", key)
			}
		}
	}
	var report Report
	if err := decoder.Decode(&report); err != nil {
		return nil, fmt.Errorf("decode child result report: %w", err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("child result report contains trailing JSON")
	}
	if (report.Schema != ReportSchemaV1 && report.Schema != ReportSchema) || report.ContractRevisionSHA256 != snapshot.RevisionSHA256 || report.Workstream != snapshot.Workstream {
		return nil, errors.New("child result report does not bind to this contract revision and workstream")
	}
	artifactRefValid := validRef
	if report.Schema == ReportSchema {
		artifactRefValid = validArtifactRef
	}
	if len(report.Partition) > MaxPairs || (snapshot.QualityGates.State == "known" && len(report.Partition) == 0) {
		return nil, errors.New("child result partition is empty for known gates or exceeds the bounded size")
	}
	allowed := map[GateTarget]struct{}{}
	for _, check := range snapshot.QualityGates.Checks {
		for _, target := range check.Targets {
			allowed[GateTarget{CheckID: check.ID, Target: target}] = struct{}{}
		}
	}
	seen := map[GateTarget]struct{}{}
	for _, pair := range report.Partition {
		if pair.CheckID == "" || pair.Target == "" {
			return nil, errors.New("child result partition requires exact check and target names")
		}
		if _, ok := allowed[pair]; !ok {
			return nil, fmt.Errorf("child result partition contains a gate/target outside the contract: %s/%s", pair.CheckID, pair.Target)
		}
		if _, exists := seen[pair]; exists {
			return nil, fmt.Errorf("child result partition repeats gate/target %s/%s", pair.CheckID, pair.Target)
		}
		seen[pair] = struct{}{}
	}
	if len(report.Artifacts) == 0 || len(report.Artifacts) > MaxArtifacts {
		return nil, errors.New("child result artifacts are empty or exceed the bounded size")
	}
	for _, artifact := range report.Artifacts {
		if !artifactRefValid(artifact.Ref) || !validDigest(artifact.SHA256) {
			return nil, errors.New("child result artifact reference or SHA-256 is invalid")
		}
	}
	if len(report.DimensionArtifacts) > MaxPairs {
		return nil, errors.New("child result dimension artifacts exceed the bounded size")
	}
	knownDimensions := map[string]struct{}{}
	for _, dimension := range snapshot.RequiredResult.Dimensions {
		knownDimensions[dimension.ID] = struct{}{}
	}
	artifactRefs := map[ArtifactRef]struct{}{}
	seenArtifacts := map[ArtifactRef]struct{}{}
	for _, artifact := range report.Artifacts {
		if _, exists := seenArtifacts[artifact]; exists {
			return nil, errors.New("child result repeats an output artifact reference")
		}
		seenArtifacts[artifact] = struct{}{}
		artifactRefs[artifact] = struct{}{}
	}
	seenDimensionArtifacts := map[string]struct{}{}
	for _, dimension := range report.DimensionArtifacts {
		if _, ok := knownDimensions[dimension.DimensionID]; !ok {
			return nil, errors.New("dimension artifact names a dimension outside the frozen contract")
		}
		if _, duplicate := seenDimensionArtifacts[dimension.DimensionID]; duplicate {
			return nil, errors.New("child result repeats a dimension artifact binding")
		}
		seenDimensionArtifacts[dimension.DimensionID] = struct{}{}
		if !artifactRefValid(dimension.Ref) || !validDigest(dimension.SHA256) {
			return nil, errors.New("dimension artifact reference or SHA-256 is invalid")
		}
		if _, ok := artifactRefs[ArtifactRef{Ref: dimension.Ref, SHA256: dimension.SHA256}]; !ok {
			return nil, errors.New("dimension artifact must reference one declared output artifact by exact ref and hash")
		}
	}
	if snapshot.RequiredResult.State == "known" && len(seenDimensionArtifacts) != len(knownDimensions) {
		return nil, errors.New("child result must bind each known required-result dimension to an output artifact")
	}
	if len(report.GateReceipts) > MaxReceipts {
		return nil, errors.New("child result gate receipts exceed the bounded size")
	}
	seenReceipts := map[GateTarget]struct{}{}
	for _, receipt := range report.GateReceipts {
		pair := GateTarget{CheckID: receipt.CheckID, Target: receipt.Target}
		if _, ok := seen[pair]; !ok {
			return nil, errors.New("gate receipt reference is not for a pair in the declared partition")
		}
		if _, duplicate := seenReceipts[pair]; duplicate {
			return nil, errors.New("child result repeats a gate receipt for one check/target pair")
		}
		seenReceipts[pair] = struct{}{}
		if !validRef(receipt.Ref) || !validDigest(receipt.SHA256) {
			return nil, errors.New("gate receipt reference or SHA-256 is invalid")
		}
	}
	return &report, nil
}

func rejectDuplicateJSONKeys(raw []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := scanJSONValue(decoder); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return errors.New("trailing JSON value")
	}
	return nil
}

func scanJSONValue(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delim, compound := token.(json.Delim)
	if !compound {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]struct{}{}
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return errors.New("object key is not a string")
			}
			if _, exists := seen[key]; exists {
				return fmt.Errorf("duplicate object key %q", key)
			}
			seen[key] = struct{}{}
			if err := scanJSONValue(decoder); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim('}') {
			return errors.New("unterminated JSON object")
		}
	case '[':
		for decoder.More() {
			if err := scanJSONValue(decoder); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim(']') {
			return errors.New("unterminated JSON array")
		}
	default:
		return errors.New("unexpected JSON delimiter")
	}
	return nil
}

func validRef(ref string) bool {
	return len(ref) > 0 && len(ref) <= MaxRefBytes && strings.TrimSpace(ref) == ref && !strings.ContainsAny(ref, "\r\n\x00")
}

func validArtifactRef(ref string) bool {
	if !strings.HasPrefix(ref, ArtifactRefPrefix) {
		return false
	}
	value := strings.TrimPrefix(ref, ArtifactRefPrefix)
	if len(value) != 36 || strings.ToLower(value) != value {
		return false
	}
	for index, char := range value {
		if index == 8 || index == 13 || index == 18 || index == 23 {
			if char != '-' {
				return false
			}
			continue
		}
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f')) {
			return false
		}
	}
	return value != "00000000-0000-0000-0000-000000000000"
}

// AgentManagerArtifactID returns the canonical owner ID from a report-v2
// artifact reference. Other schemes and legacy path references are rejected.
func AgentManagerArtifactID(ref string) (string, bool) {
	if !validArtifactRef(ref) {
		return "", false
	}
	return strings.TrimPrefix(ref, ArtifactRefPrefix), true
}

func validDigest(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func canonicalDigest(value any) string {
	raw := canonicalJSON(nil, value)
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

// structuredSchemaDigest mirrors Agent Manager's NormalizeSpec: encoding/json
// marshaling of the decoded schema, including its HTML and U+2028 escaping.
func structuredSchemaDigest(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

func canonicalJSON(dst []byte, value any) []byte {
	switch value := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(value))
		for key := range value {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		dst = append(dst, '{')
		for i, key := range keys {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = appendJSONString(dst, key)
			dst = append(dst, ':')
			dst = canonicalJSON(dst, value[key])
		}
		return append(dst, '}')
	case []any:
		dst = append(dst, '[')
		for i, item := range value {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = canonicalJSON(dst, item)
		}
		return append(dst, ']')
	case string:
		return appendJSONString(dst, value)
	case json.Number:
		return append(dst, value.String()...)
	case bool:
		return strconv.AppendBool(dst, value)
	case nil:
		return append(dst, "null"...)
	default:
		// The snapshot generator emits only JSON values; unknown Go values are
		// encoded through encoding/json so a future field fails closed on hashes.
		encoded, _ := json.Marshal(value)
		return append(dst, encoded...)
	}
}

func appendJSONString(dst []byte, value string) []byte {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(value)
	encoded := bytes.TrimSuffix(buffer.Bytes(), []byte("\n"))
	encoded = bytes.ReplaceAll(encoded, []byte(`\u2028`), []byte("\u2028"))
	encoded = bytes.ReplaceAll(encoded, []byte(`\u2029`), []byte("\u2029"))
	return append(dst, encoded...)
}
