// Package ingest turns real operator-owned sources into canonical dataset rows.
//
// Ingestion is deliberately separate from dataset building. Adapters read a
// source and emit JSON objects with the same keys the builder already
// understands (`messages`, `text`, `prompt`, `response`, plus grouping fields).
// The builder then owns deduplication, scrubbing, and deterministic splits.
//
// Every adapter is pinned by the spec: a source kind, a canonical absolute
// path, and an explicit license/rights receipt. A source that cannot prove its
// identity is skipped, not silently coerced.
package ingest

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

// SpecSchema is the ingest-specification version.
const SpecSchema = "model-variant-ingest-spec/v1"

var (
	idPattern       = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)
	revisionPattern = regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64}|[A-Za-z0-9][A-Za-z0-9._:/-]{0,127})$`)
	digestPattern   = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// Spec is one operator-authored ingestion request.
type Spec struct {
	Schema      string                 `json:"schema"`
	ID          string                 `json:"id"`
	Revision    string                 `json:"revision"`
	Source      string                 `json:"source"`
	License     string                 `json:"license"`
	Rights      modelvariant.RightsPin `json:"rights"`
	OutputDir   string                 `json:"output_dir"`
	Sources     []Source               `json:"sources"`
	MaxRows     int                    `json:"max_rows,omitempty"`
	MaxRowBytes int                    `json:"max_row_bytes,omitempty"`
	// AllowEmpty makes a run with zero new rows a success. Incremental event
	// ingestion and an explicit after_sequence set this automatically.
	AllowEmpty bool                    `json:"allow_empty,omitempty"`
	Provenance modelvariant.Provenance `json:"provenance"`
	Notes      []string                `json:"notes,omitempty"`
	Build      *BuildRequest           `json:"build,omitempty"`
}

// Source is one typed input. Only the fields for its Kind are read.
type Source struct {
	Kind string `json:"kind"` // git | agent_manager | text | command
	Path string `json:"path"`

	Include []string `json:"include,omitempty"`
	Exclude []string `json:"exclude,omitempty"`

	// git
	Since         string `json:"since,omitempty"`
	MaxCommits    int    `json:"max_commits,omitempty"`
	IncludeMerges bool   `json:"include_merges,omitempty"`
	// IncludeAuthor records the commit author name as metadata. Author email is
	// never recorded: training does not need it and it is avoidable PII.
	IncludeAuthor bool   `json:"include_author,omitempty"`
	Mode          string `json:"mode,omitempty"` // commit_message (default) | diff
	MaxDiffBytes  int    `json:"max_diff_bytes,omitempty"`

	// agent_manager
	RunnerTypes        []string `json:"runner_types,omitempty"`
	SplitTurns         *bool    `json:"split_turns,omitempty"`
	RequireUser        *bool    `json:"require_user,omitempty"`
	MaxTranscriptBytes int64    `json:"max_transcript_bytes,omitempty"`

	// agent_manager_events
	MaxRuns int      `json:"max_runs,omitempty"`
	RunIDs  []string `json:"run_ids,omitempty"`
	// PageLimit is the events page size. When zero it is read from the
	// command's --limit, and pagination continues while a page is full.
	PageLimit int `json:"page_limit,omitempty"`
	// MaxPages bounds pagination per run. The default is 20.
	MaxPages int `json:"max_pages,omitempty"`
	// AfterSequence starts a fresh read after a known sequence.
	AfterSequence int64 `json:"after_sequence,omitempty"`
	// Resume continues from the cursor file written by the previous run.
	Resume bool `json:"resume,omitempty"`

	// text
	Extensions   []string `json:"extensions,omitempty"`
	MaxFileBytes int64    `json:"max_file_bytes,omitempty"`

	// prompt_manager
	IncludeDrafts bool     `json:"include_drafts,omitempty"`
	Folders       []string `json:"folders,omitempty"`
	Tags          []string `json:"tags,omitempty"`
	MaxSkills     int      `json:"max_skills,omitempty"`

	// command
	Command        []string `json:"command,omitempty"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`

	// grouping
	GroupFields []string `json:"group_fields,omitempty"`
}

// BuildRequest describes the optional dataset build that follows ingestion.
// It is not used by the ingest package itself; the CLI uses it so one command
// can produce both canonical rows and an immutable dataset manifest.
type BuildRequest struct {
	OutputDir        string             `json:"output_dir,omitempty"`
	Split            map[string]float64 `json:"split,omitempty"`
	ScrubMode        string             `json:"scrub_mode,omitempty"`
	ScrubReplacement string             `json:"scrub_replacement,omitempty"`
	LicenseReviewed  bool               `json:"license_reviewed"`
	Reviewer         string             `json:"reviewer,omitempty"`
}

// Report is the durable ingestion receipt.
type Report struct {
	Schema     string `json:"schema"`
	ID         string `json:"id"`
	Revision   string `json:"revision"`
	Source     string `json:"source"`
	License    string `json:"license"`
	OutputDir  string `json:"output_dir"`
	RowsPath   string `json:"rows_path"`
	RowsSHA256 string `json:"rows_sha256"`
	Rows       int    `json:"rows"`
	// RowsAdded is the number of new canonical rows this run contributed.
	RowsAdded int `json:"rows_added,omitempty"`
	// RowsRetained is the number of pre-existing canonical rows kept by an
	// incremental run.
	RowsRetained int            `json:"rows_retained,omitempty"`
	Bytes        int64          `json:"bytes"`
	Duplicates   int            `json:"duplicates_removed"`
	Skipped      int            `json:"rows_skipped"`
	Sources      []SourceReport `json:"sources"`
	Warnings     []string       `json:"warnings,omitempty"`
	CreatedAt    time.Time      `json:"created_at"`
}

// SourceReport describes one adapter run.
type SourceReport struct {
	Kind    string `json:"kind"`
	Path    string `json:"path"`
	Rows    int    `json:"rows"`
	Skipped int    `json:"rows_skipped"`
	Pages   int    `json:"pages,omitempty"`
	Events  int    `json:"events,omitempty"`
	// LastSequence is the highest event sequence consumed for this source.
	LastSequence int64    `json:"last_sequence,omitempty"`
	Warnings     []string `json:"warnings,omitempty"`
}

// Row is one canonical JSON object.
type Row = map[string]any

// Message is one chat turn in a canonical row.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func validateSpec(spec Spec) error {
	if spec.Schema != SpecSchema {
		return fmt.Errorf("ingest spec schema must be %q", SpecSchema)
	}
	if !idPattern.MatchString(spec.ID) {
		return errors.New("ingest id must be a lowercase identifier")
	}
	if !revisionPattern.MatchString(spec.Revision) {
		return errors.New("ingest revision must be immutable-looking")
	}
	if strings.TrimSpace(spec.Source) == "" || strings.TrimSpace(spec.License) == "" {
		return errors.New("ingest source and license are required")
	}
	if spec.Rights.Ref == "" || !digestPattern.MatchString(spec.Rights.SHA256) || spec.Rights.License == "" {
		return errors.New("ingest rights need a canonical ref, digest, and license")
	}
	if !filepath.IsAbs(spec.Rights.Ref) || filepath.Clean(spec.Rights.Ref) != spec.Rights.Ref {
		return errors.New("ingest rights ref must be a canonical absolute path")
	}
	if !filepath.IsAbs(spec.OutputDir) || filepath.Clean(spec.OutputDir) != spec.OutputDir {
		return errors.New("ingest output_dir must be a canonical absolute path")
	}
	if len(spec.Sources) == 0 {
		return errors.New("ingest spec needs at least one source")
	}
	if spec.MaxRows < 0 || spec.MaxRowBytes < 0 {
		return errors.New("ingest row limits cannot be negative")
	}
	if spec.Provenance.SourceKind == "" || spec.Provenance.Source == "" || spec.Provenance.Confidence == "" || spec.Provenance.ObservedAt == "" {
		return errors.New("ingest provenance is incomplete")
	}
	for index, source := range spec.Sources {
		if err := validateSource(source); err != nil {
			return fmt.Errorf("source %d: %w", index, err)
		}
	}
	if spec.Build != nil {
		if spec.Build.OutputDir != "" && (!filepath.IsAbs(spec.Build.OutputDir) || filepath.Clean(spec.Build.OutputDir) != spec.Build.OutputDir) {
			return errors.New("build.output_dir must be a canonical absolute path")
		}
		if len(spec.Build.Split) > 0 {
			total := 0.0
			for name, ratio := range spec.Build.Split {
				if name != "train" && name != "dev" && name != "heldout" {
					return fmt.Errorf("unknown build split %q", name)
				}
				if ratio < 0 {
					return fmt.Errorf("build split %q ratio cannot be negative", name)
				}
				total += ratio
			}
			if math.Abs(total-1) > 0.001 {
				return fmt.Errorf("build split ratios must sum to 1 (got %.6f)", total)
			}
		}
	}
	return nil
}

func validateSource(source Source) error {
	if !filepath.IsAbs(source.Path) || filepath.Clean(source.Path) != source.Path {
		return errors.New("source path must be a canonical absolute path")
	}
	switch source.Kind {
	case "git":
		if source.Mode != "" && source.Mode != "commit_message" && source.Mode != "diff" {
			return errors.New("git mode must be commit_message or diff")
		}
	case "agent_manager", "text", "prompt_manager":
	case "agent_manager_events":
		if len(source.Command) > 0 && strings.TrimSpace(source.Command[0]) == "" {
			return errors.New("agent_manager_events command template has an empty argv element")
		}
	case "command":
		if len(source.Command) == 0 || strings.TrimSpace(source.Command[0]) == "" {
			return errors.New("command source needs an argv")
		}
	default:
		return fmt.Errorf("unknown source kind %q", source.Kind)
	}
	return nil
}

func (s Spec) allowEmpty() bool {
	if s.AllowEmpty {
		return true
	}
	for _, source := range s.Sources {
		if source.Resume || source.AfterSequence > 0 {
			return true
		}
	}
	return false
}

func (s Spec) maxRows() int {
	if s.MaxRows > 0 {
		return s.MaxRows
	}
	return 100_000
}

func (s Spec) maxRowBytes() int {
	if s.MaxRowBytes > 0 {
		return s.MaxRowBytes
	}
	return 4 << 20
}

func canonicalContent(row Row) []byte {
	if messages, ok := row["messages"]; ok && messages != nil {
		if body, err := jsonMarshal(messages); err == nil {
			return body
		}
	}
	if text, ok := row["text"].(string); ok && strings.TrimSpace(text) != "" {
		return []byte(text)
	}
	prompt, _ := row["prompt"].(string)
	response, _ := row["response"].(string)
	return []byte(prompt + "\x00" + response)
}

func rowHasContent(row Row) bool {
	for _, key := range []string{"messages", "text", "prompt", "response"} {
		value, ok := row[key]
		if !ok || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				return true
			}
		case []Message:
			if len(typed) > 0 {
				return true
			}
		case []map[string]any:
			if len(typed) > 0 {
				return true
			}
		default:
			if body, err := jsonMarshal(value); err == nil && string(body) != "[]" && string(body) != "{}" && string(body) != "null" {
				return true
			}
		}
	}
	return false
}

func rowID(row Row) string {
	id, _ := row["id"].(string)
	return id
}

func setDefault(row Row, key, value string) {
	if current, ok := row[key].(string); !ok || strings.TrimSpace(current) == "" {
		row[key] = value
	}
}

func shortHash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

func sourceRepo(path string) string {
	base := filepath.Base(filepath.Clean(path))
	if base == "." || base == string(filepath.Separator) || base == "" {
		return "root"
	}
	return base
}

func groupFields(source Source) []string {
	if len(source.GroupFields) > 0 {
		return source.GroupFields
	}
	return nil
}

func rowField(row Row, path string) (any, bool) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, false
	}
	var current any = row
	for _, part := range strings.Split(path, ".") {
		next, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = next[part]
		if !ok || current == nil {
			return nil, false
		}
	}
	return current, true
}

func applyGroup(row Row, source Source) {
	fields := groupFields(source)
	if len(fields) == 0 {
		if _, ok := row["group"]; !ok {
			setDefault(row, "group", rowID(row))
		}
		return
	}
	parts := make([]string, 0, 4)
	for _, field := range fields {
		value, ok := rowField(row, field)
		if !ok || value == nil {
			continue
		}
		text := strings.TrimSpace(fmt.Sprint(value))
		if text == "" {
			continue
		}
		parts = append(parts, field+"="+text)
	}
	if len(parts) > 0 {
		row["group"] = strings.Join(parts, "|")
	}
}
