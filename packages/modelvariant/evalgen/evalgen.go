// Package evalgen turns a dataset split into a held-out evaluation suite.
//
// It is a bridge, not a judge: the generated cases use deterministic local
// graders that evalrun already understands. Generation records the exact
// dataset manifest digest and a derived suite/grader revision, so a suite can
// never silently drift from the split it was built from.
package evalgen

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/modelvariant/evalrun"
)

// Spec controls suite generation.
type Spec struct {
	ID               string                  `json:"id,omitempty"`
	Revision         string                  `json:"revision,omitempty"`
	Split            string                  `json:"split"`
	Grader           string                  `json:"grader,omitempty"` // exact | contains | regex | numeric | json_schema | command | slop | rewrite_v1 | rewrite_v2 | detector
	GraderValue      string                  `json:"grader_value,omitempty"`
	Schema           string                  `json:"schema,omitempty"`
	Tolerance        float64                 `json:"tolerance,omitempty"`
	IgnoreCase       bool                    `json:"ignore_case,omitempty"`
	Command          []string                `json:"command,omitempty"`
	InputField       string                  `json:"input_field,omitempty"`
	ExpectedField    string                  `json:"expected_field,omitempty"`
	MaxCases         int                     `json:"max_cases,omitempty"`
	MaxInputChars    int                     `json:"max_input_chars,omitempty"`
	MaxExpectedChars int                     `json:"max_expected_chars,omitempty"`
	SystemPrompt     string                  `json:"system_prompt,omitempty"`
	MaxTokens        int                     `json:"max_tokens,omitempty"`
	Temperature      *float64                `json:"temperature,omitempty"`
	Tags             []string                `json:"tags,omitempty"`
	Provenance       modelvariant.Provenance `json:"provenance,omitempty"`
	Notes            []string                `json:"notes,omitempty"`
}

// Report is the durable generation receipt.
type Report struct {
	Schema        string    `json:"schema"`
	DatasetID     string    `json:"dataset_id"`
	DatasetRev    string    `json:"dataset_revision"`
	DatasetSHA256 string    `json:"dataset_manifest_sha256"`
	Split         string    `json:"split"`
	SuiteID       string    `json:"suite_id"`
	SuiteRev      string    `json:"suite_revision"`
	Cases         int       `json:"cases"`
	RowsRead      int       `json:"rows_read"`
	Skipped       int       `json:"rows_skipped"`
	Duplicates    int       `json:"duplicates_removed"`
	Truncated     int       `json:"rows_truncated"`
	CreatedAt     time.Time `json:"created_at"`
}

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)
var invalidID = regexp.MustCompile(`[^a-z0-9._-]+`)

// Build reads the exact pinned split, maps rows into cases, and returns a
// valid suite plus its receipt.
func Build(manifest modelvariant.DatasetManifest, spec Spec, now time.Time) (evalrun.Suite, Report, error) {
	if err := modelvariant.ValidateDataset(manifest); err != nil {
		return evalrun.Suite{}, Report{}, err
	}
	splitName := strings.TrimSpace(spec.Split)
	if splitName == "" {
		return evalrun.Suite{}, Report{}, errors.New("evalgen split is required")
	}
	split, ok := manifest.Splits[splitName]
	if !ok {
		return evalrun.Suite{}, Report{}, fmt.Errorf("dataset %q has no split %q", manifest.ID, splitName)
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	datasetDigest, err := modelvariant.DatasetDigest(manifest)
	if err != nil {
		return evalrun.Suite{}, Report{}, err
	}
	rows, err := readSplitRows(split)
	if err != nil {
		return evalrun.Suite{}, Report{}, err
	}
	graderKind := strings.TrimSpace(spec.Grader)
	if graderKind == "" {
		graderKind = "contains"
	}
	maxCases := spec.MaxCases
	if maxCases <= 0 {
		maxCases = 200
	}
	maxInput := spec.MaxInputChars
	if maxInput <= 0 {
		maxInput = 8000
	}
	maxExpected := spec.MaxExpectedChars
	if maxExpected <= 0 {
		maxExpected = 4000
	}
	suiteID := strings.TrimSpace(spec.ID)
	if suiteID == "" {
		suiteID = slug(manifest.ID + "-" + splitName)
	}
	if !idPattern.MatchString(suiteID) {
		return evalrun.Suite{}, Report{}, fmt.Errorf("generated suite id %q is invalid; pass --id", suiteID)
	}
	suiteRev := strings.TrimSpace(spec.Revision)
	if suiteRev == "" {
		suiteRev = deriveRevision(datasetDigest, splitName, graderKind, spec.GraderValue, spec.Schema)
	}
	graderRev := deriveRevision("grader", datasetDigest, splitName, graderKind, spec.GraderValue, spec.Schema, fmt.Sprint(spec.Tolerance), fmt.Sprint(spec.IgnoreCase))
	provenance := spec.Provenance
	if provenance.SourceKind == "" {
		provenance = manifest.Provenance
	}
	if provenance.SourceKind == "" || provenance.Source == "" || provenance.Confidence == "" || provenance.ObservedAt == "" {
		return evalrun.Suite{}, Report{}, errors.New("generated suite provenance is incomplete; set spec.provenance or dataset provenance")
	}
	suite := evalrun.Suite{
		Schema: evalrun.SuiteSchema, ID: suiteID, Revision: suiteRev, Split: splitName,
		GraderRevision: graderRev, PrimaryMetric: "pass_rate",
		Generation: evalrun.Generation{
			MaxTokens: spec.MaxTokens, SystemPrompt: spec.SystemPrompt,
		},
		Provenance: provenance,
		Notes: append([]string{
			fmt.Sprintf("generated from dataset %s@%s split %s; manifest sha256 %s", manifest.ID, manifest.Revision, splitName, datasetDigest),
		}, spec.Notes...),
	}
	if spec.Temperature != nil {
		suite.Generation.Temperature = *spec.Temperature
	}
	report := Report{
		Schema: "model-variant-evalgen-report/v1", DatasetID: manifest.ID, DatasetRev: manifest.Revision,
		DatasetSHA256: datasetDigest, Split: splitName, SuiteID: suiteID, SuiteRev: suiteRev, RowsRead: len(rows), CreatedAt: now.UTC(),
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if len(suite.Cases) >= maxCases {
			break
		}
		input, expected := mapRow(row, spec)
		if strings.TrimSpace(input) == "" {
			report.Skipped++
			continue
		}
		if !inputOnlyGrader(graderKind) && strings.TrimSpace(expected) == "" {
			report.Skipped++
			continue
		}
		if len(input) > maxInput || len(expected) > maxExpected {
			report.Truncated++
		}
		input = truncate(input, maxInput)
		expected = truncate(expected, maxExpected)
		key := input + "\x00" + expected
		if seen[key] {
			report.Duplicates++
			continue
		}
		seen[key] = true
		value := strings.TrimSpace(spec.GraderValue)
		if value == "" && !inputOnlyGrader(graderKind) {
			value = expected
		}
		grader := evalrun.GraderSpec{
			Kind: graderKind, Value: value, Tolerance: spec.Tolerance, IgnoreCase: spec.IgnoreCase, Command: spec.Command,
		}
		if graderKind == "json_schema" {
			if strings.TrimSpace(spec.Schema) == "" {
				return evalrun.Suite{}, report, errors.New("json_schema grader requires spec.schema")
			}
			grader.Value = spec.Schema
		}
		if graderKind == "command" && len(grader.Command) == 0 {
			return evalrun.Suite{}, report, errors.New("command grader requires spec.command")
		}
		caseID := caseIDFor(row, len(suite.Cases)+1)
		for suffix := 2; suiteHasCase(suite.Cases, caseID); suffix++ {
			tail := fmt.Sprintf("-%d", suffix)
			caseID = truncateString(caseIDFor(row, len(suite.Cases)+1), 120-len(tail)) + tail
		}
		weight := 1.0
		if raw, ok := row["weight"]; ok {
			if parsed, err := strconv.ParseFloat(strings.TrimSpace(fmt.Sprint(raw)), 64); err == nil && parsed > 0 {
				weight = parsed
			}
		}
		suite.Cases = append(suite.Cases, evalrun.Case{
			ID: caseID, Input: input, Expected: expected, Grader: grader,
			Tags: caseTags(row, spec.Tags), Weight: weight,
		})
	}
	if len(suite.Cases) == 0 {
		return evalrun.Suite{}, report, errors.New("evalgen produced no cases; check the split, input/expected fields, and grader")
	}
	if err := evalrun.ValidateSuite(suite); err != nil {
		return evalrun.Suite{}, report, err
	}
	if _, err := evalrun.CaseManifestDigest(suite); err != nil {
		return evalrun.Suite{}, report, err
	}
	report.Cases = len(suite.Cases)
	return suite, report, nil
}

// inputOnlyGrader reports whether the grader judges an output without an
// expected answer or fixed value. Keeping this list in one place prevents
// generators from drifting when new graders are added.
func inputOnlyGrader(kind string) bool {
	switch kind {
	case "command", "slop", "rewrite_v1", "rewrite_v2", "detector":
		return true
	}
	return false
}

func readSplitRows(split modelvariant.Split) ([]map[string]any, error) {
	if len(split.Files) == 0 {
		return nil, errors.New("evalgen split has no pinned files")
	}
	rows := make([]map[string]any, 0)
	for _, pin := range split.Files {
		info, err := os.Lstat(pin.Path)
		if err != nil {
			return nil, fmt.Errorf("pinned split file %s is unavailable: %w", pin.Path, err)
		}
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("pinned split file %s must be a regular non-symlink file", pin.Path)
		}
		if info.Size() != pin.Bytes {
			return nil, fmt.Errorf("pinned split file %s is %d bytes, expected %d", pin.Path, info.Size(), pin.Bytes)
		}
		file, err := os.Open(pin.Path)
		if err != nil {
			return nil, err
		}
		hasher := sha256.New()
		written, err := io.Copy(hasher, file)
		if err != nil {
			_ = file.Close()
			return nil, err
		}
		if written != pin.Bytes || hex.EncodeToString(hasher.Sum(nil)) != pin.SHA256 {
			_ = file.Close()
			return nil, fmt.Errorf("pinned split file %s does not match its manifest pin", pin.Path)
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			_ = file.Close()
			return nil, err
		}
		scanner := bufio.NewScanner(file)
		scanner.Buffer(make([]byte, 64*1024), 16<<20)
		line := 0
		for scanner.Scan() {
			line++
			text := strings.TrimSpace(scanner.Text())
			if text == "" {
				continue
			}
			var row map[string]any
			if err := json.Unmarshal([]byte(text), &row); err != nil {
				_ = file.Close()
				return nil, fmt.Errorf("%s:%d: %w", filepath.Base(pin.Path), line, err)
			}
			if row == nil {
				continue
			}
			rows = append(rows, row)
		}
		if err := scanner.Err(); err != nil {
			_ = file.Close()
			return nil, err
		}
		if err := file.Close(); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

func mapRow(row map[string]any, spec Spec) (string, string) {
	input := field(row, spec.InputField)
	expected := field(row, spec.ExpectedField)
	if strings.TrimSpace(input) == "" {
		input = messagesPair(row, true)
	}
	if strings.TrimSpace(expected) == "" {
		expected = messagesPair(row, false)
	}
	if strings.TrimSpace(input) == "" {
		input, _ = row["prompt"].(string)
	}
	if strings.TrimSpace(expected) == "" {
		expected, _ = row["response"].(string)
	}
	if strings.TrimSpace(input) == "" {
		input, _ = row["text"].(string)
	}
	return strings.TrimSpace(input), strings.TrimSpace(expected)
}

func messagesPair(row map[string]any, wantUser bool) string {
	raw, ok := row["messages"]
	if !ok {
		return ""
	}
	items, ok := raw.([]any)
	if !ok {
		// Rows decoded from JSON use []any; rows built in-process may use
		// []Message, which marshals to the same shape. Fall through after a
		// JSON round-trip for that case.
		if body, err := json.Marshal(raw); err == nil {
			_ = json.Unmarshal(body, &items)
		}
	}
	role := "assistant"
	index := len(items) - 1
	if wantUser {
		role = "user"
		index = -1
	}
	if wantUser {
		for i := len(items) - 1; i >= 0; i-- {
			if messageRole(items[i]) == "user" {
				index = i
				break
			}
		}
	} else {
		for i := len(items) - 1; i >= 0; i-- {
			if messageRole(items[i]) == role {
				index = i
				break
			}
		}
	}
	if index < 0 || index >= len(items) {
		return ""
	}
	return messageContent(items[index])
}

func messageRole(value any) string {
	message, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	role, _ := message["role"].(string)
	return role
}

func messageContent(value any) string {
	message, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	content, _ := message["content"].(string)
	return strings.TrimSpace(content)
}

func field(row map[string]any, path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	var current any = row
	for _, part := range strings.Split(path, ".") {
		next, ok := current.(map[string]any)
		if !ok {
			return ""
		}
		current, ok = next[part]
		if !ok || current == nil {
			return ""
		}
	}
	return strings.TrimSpace(fmt.Sprint(current))
}

func caseIDFor(row map[string]any, index int) string {
	if id, ok := row["id"].(string); ok && strings.TrimSpace(id) != "" {
		candidate := slug(id)
		if idPattern.MatchString(candidate) {
			return candidate
		}
	}
	return fmt.Sprintf("case-%04d", index)
}

func suiteHasCase(cases []evalrun.Case, id string) bool {
	for _, evalCase := range cases {
		if evalCase.ID == id {
			return true
		}
	}
	return false
}

func caseTags(row map[string]any, extra []string) []string {
	seen := map[string]bool{}
	tags := make([]string, 0)
	add := func(value string) {
		value = strings.ToLower(strings.TrimSpace(value))
		if value == "" || seen[value] {
			return
		}
		seen[value] = true
		tags = append(tags, value)
	}
	for _, key := range []string{"source", "repo", "task_family"} {
		if value, ok := row[key].(string); ok {
			add(value)
		}
	}
	for _, tag := range extra {
		add(tag)
	}
	sort.Strings(tags)
	return tags
}

func truncate(value string, limit int) string {
	if limit <= 0 || len(value) <= limit {
		return value
	}
	return strings.TrimSpace(strings.ToValidUTF8(value[:limit], ""))
}

func truncateString(value string, limit int) string {
	return truncate(value, limit)
}

func slug(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = invalidID.ReplaceAllString(value, "-")
	value = strings.Trim(value, "-._")
	if value == "" {
		value = "case"
	}
	if !idPattern.MatchString(value) {
		value = "case-" + value
	}
	if len(value) > 128 {
		value = strings.Trim(value[:128], "-._")
	}
	return value
}

func deriveRevision(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])[:40]
}
