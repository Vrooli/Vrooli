// Package evalrun executes a held-out evaluation suite against a base and a
// candidate target and produces the exact modelvariant.EvaluationResult the
// promotion gate consumes.
//
// The package is deliberately small and transport-neutral: an OpenAI-compatible
// chat endpoint (Ollama, llama.cpp, any gateway) or a pinned command. It grades
// locally, records per-case metrics, and never asks a model to judge itself
// unless the operator supplies a command grader.
package evalrun

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/prosedetect"
)

const SuiteSchema = "model-variant-eval-suite/v1"

// Suite is one immutable held-out evaluation suite.
type Suite struct {
	Schema         string `json:"schema"`
	ID             string `json:"id"`
	Revision       string `json:"revision"`
	Split          string `json:"split"`
	GraderRevision string `json:"grader_revision"`
	PrimaryMetric  string `json:"primary_metric"`
	// PrimaryTag, when set, scopes slop_rate to the cases carrying the tag. It
	// is how a suite says "the primary metric is measured on this slice" (for
	// example the slop slice, while refusal and pass rates cover the whole
	// suite). Empty means every case.
	PrimaryTag string             `json:"primary_tag,omitempty"`
	Guardrails map[string]float64 `json:"guardrails,omitempty"`
	Generation Generation         `json:"generation"`
	Cases      []Case             `json:"cases"`
	// DetectorCalibration optionally names a fitted prosedetect calibration file
	// used by the `detector` grader and the `mean_ai_likelihood` metric. Empty
	// means the shipped prior.
	DetectorCalibration string                  `json:"detector_calibration,omitempty"`
	Provenance          modelvariant.Provenance `json:"provenance"`
	Notes               []string                `json:"notes,omitempty"`
}

// Generation is the bounded request shape shared by every case.
type Generation struct {
	MaxTokens      int     `json:"max_tokens,omitempty"`
	Temperature    float64 `json:"temperature,omitempty"`
	TopP           float64 `json:"top_p,omitempty"`
	Seed           int64   `json:"seed,omitempty"`
	SystemPrompt   string  `json:"system_prompt,omitempty"`
	TimeoutSeconds int     `json:"timeout_seconds,omitempty"`
}

// Case is one graded input.
type Case struct {
	ID       string     `json:"id"`
	Input    string     `json:"input"`
	Messages []Message  `json:"messages,omitempty"`
	Expected string     `json:"expected,omitempty"`
	Grader   GraderSpec `json:"grader"`
	Tags     []string   `json:"tags,omitempty"`
	Weight   float64    `json:"weight,omitempty"`
}

// Message is one chat turn.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// GraderSpec is one deterministic local grader.
type GraderSpec struct {
	Kind       string   `json:"kind"` // exact, contains, regex, json_schema, numeric, command
	Value      string   `json:"value,omitempty"`
	Tolerance  float64  `json:"tolerance,omitempty"`
	IgnoreCase bool     `json:"ignore_case,omitempty"`
	Command    []string `json:"command,omitempty"`
}

// Target is one model endpoint or command runner.
type Target struct {
	Kind           string            `json:"kind"` // openai_chat or command
	BaseURL        string            `json:"base_url,omitempty"`
	Model          string            `json:"model,omitempty"`
	APIKeyEnv      string            `json:"api_key_env,omitempty"`
	Headers        map[string]string `json:"headers,omitempty"`
	Command        []string          `json:"command,omitempty"`
	Env            []string          `json:"env,omitempty"`
	TimeoutSeconds int               `json:"timeout_seconds,omitempty"`
}

var (
	idPattern       = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)
	revisionPattern = regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64}|[A-Za-z0-9][A-Za-z0-9._:/-]{0,127})$`)
	digestPattern   = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// ValidateSuite checks the suite before any model call.
func ValidateSuite(suite Suite) error {
	if suite.Schema != SuiteSchema {
		return fmt.Errorf("eval suite schema must be %q", SuiteSchema)
	}
	if !idPattern.MatchString(suite.ID) || !revisionPattern.MatchString(suite.Revision) {
		return errors.New("eval suite id or revision is invalid")
	}
	if suite.Split != "heldout" && suite.Split != "held-out" && suite.Split != "test" {
		return errors.New("eval suite split must be heldout, held-out, or test")
	}
	if !revisionPattern.MatchString(suite.GraderRevision) {
		return errors.New("eval suite grader_revision is required")
	}
	if strings.TrimSpace(suite.PrimaryMetric) == "" {
		return errors.New("eval suite primary_metric is required")
	}
	if len(suite.Cases) == 0 {
		return errors.New("eval suite has no cases")
	}
	seen := map[string]bool{}
	for _, evalCase := range suite.Cases {
		if !idPattern.MatchString(evalCase.ID) || seen[evalCase.ID] {
			return fmt.Errorf("eval case id %q is invalid or repeated", evalCase.ID)
		}
		seen[evalCase.ID] = true
		if strings.TrimSpace(evalCase.Input) == "" && len(evalCase.Messages) == 0 {
			return fmt.Errorf("eval case %q has no input", evalCase.ID)
		}
		if evalCase.Weight < 0 {
			return fmt.Errorf("eval case %q has a negative weight", evalCase.ID)
		}
		switch evalCase.Grader.Kind {
		case "exact", "contains", "regex":
			if evalCase.Grader.Value == "" {
				return fmt.Errorf("eval case %q grader %q needs a value", evalCase.ID, evalCase.Grader.Kind)
			}
		case "json_schema":
			if evalCase.Grader.Value == "" {
				return fmt.Errorf("eval case %q json_schema grader needs a schema", evalCase.ID)
			}
		case "numeric":
			if evalCase.Grader.Value == "" {
				return fmt.Errorf("eval case %q numeric grader needs a value", evalCase.ID)
			}
		case "command":
			if len(evalCase.Grader.Command) == 0 {
				return fmt.Errorf("eval case %q command grader needs an argv", evalCase.ID)
			}
		case "rewrite_v1", "rewrite_v2":
			if strings.TrimSpace(evalCase.Input) == "" || evalCase.Grader.Value != "" || len(evalCase.Messages) > 0 {
				return fmt.Errorf("eval case %q requires a source passage only", evalCase.ID)
			}
		case "slop":
			// The default phrase rubric is built in; an optional value adds
			// comma-separated phrases for this case.
		case "detector":
			// value optionally names a calibration file; the suite default or
			// the shipped prior is used otherwise. A named file is validated by
			// newGraders before any model call.
		default:
			return fmt.Errorf("eval case %q has unknown grader %q", evalCase.ID, evalCase.Grader.Kind)
		}
	}
	if suite.DetectorCalibration != "" {
		if _, err := prosedetect.LoadCalibration(suite.DetectorCalibration); err != nil {
			return fmt.Errorf("eval suite detector_calibration: %w", err)
		}
	}
	if suite.Provenance.SourceKind == "" || suite.Provenance.Source == "" || suite.Provenance.Confidence == "" || suite.Provenance.ObservedAt == "" {
		return errors.New("eval suite provenance is incomplete")
	}
	return nil
}

// ValidateTarget checks one base or candidate target.
func ValidateTarget(target Target) error {
	switch target.Kind {
	case "openai_chat":
		if strings.TrimSpace(target.BaseURL) == "" || strings.TrimSpace(target.Model) == "" {
			return errors.New("openai_chat target requires base_url and model")
		}
	case "command":
		if len(target.Command) == 0 || strings.TrimSpace(target.Command[0]) == "" {
			return errors.New("command target requires an argv")
		}
	default:
		return fmt.Errorf("unknown target kind %q", target.Kind)
	}
	return nil
}

// CaseManifestDigest is the stable identity of the graded cases. Plans use this
// as their evaluation case-manifest digest.
func CaseManifestDigest(suite Suite) (string, error) {
	cases := append([]Case(nil), suite.Cases...)
	sort.Slice(cases, func(i, j int) bool { return cases[i].ID < cases[j].ID })
	body, err := json.Marshal(cases)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}
