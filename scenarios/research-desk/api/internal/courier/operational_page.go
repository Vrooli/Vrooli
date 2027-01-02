package courier

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"research-desk/internal/home"
)

const operationalTemplate = "operational-decision"
const maxOperationalPageBytes = 32 << 10

type operationalEvidence struct {
	Situation string            `json:"situation"`
	Facts     []operationalFact `json:"facts"`
	Limit     string            `json:"limit"`
}

type operationalFact struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type operationalPage struct {
	evidence  map[string]any
	packetSHA string
}

func readOperationalPage(content, brief []byte) (*operationalPage, error) {
	var input operationalEvidence
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return nil, fmt.Errorf("%s: %w", home.OperationalPageFile, err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: expected one JSON object", home.OperationalPageFile)
	}
	if strings.TrimSpace(input.Situation) == "" || len(input.Facts) < 1 || len(input.Facts) > 6 {
		return nil, fmt.Errorf("%s: provide the situation and one to six evidence facts", home.OperationalPageFile)
	}
	facts := make([]any, 0, len(input.Facts))
	for _, fact := range input.Facts {
		if strings.TrimSpace(fact.Label) == "" || strings.TrimSpace(fact.Value) == "" {
			return nil, fmt.Errorf("%s: every evidence fact needs a label and value", home.OperationalPageFile)
		}
		facts = append(facts, map[string]any{"label": fact.Label, "value": fact.Value})
	}
	evidence := map[string]any{"situation": input.Situation, "facts": facts}
	if strings.TrimSpace(input.Limit) != "" {
		evidence["limit"] = input.Limit
	}
	digest := sha256.Sum256(brief)
	return &operationalPage{evidence: evidence, packetSHA: hex.EncodeToString(digest[:])}, nil
}

func (p *operationalPage) apply(spec *AskSpec, effects map[string]string, prior *Ask) {
	options := make([]any, 0, len(spec.Options))
	for _, o := range spec.Options {
		if o.Key != home.ReservedOption {
			options = append(options, map[string]any{"key": o.Key, "label": o.Label, "effect": effects[o.Key]})
		}
	}
	silenceKey, deadline := spec.Default, spec.Deadline
	if spec.RetainDefault {
		silenceKey, deadline = prior.DefaultAnswer, prior.Deadline
	}
	withoutAnswer := noAnswer
	if silenceKey != "" && !deadline.IsZero() {
		withoutAnswer = describeDefault(spec.Options, silenceKey, deadline)
	}
	spec.Explainer = ""
	spec.TemplateName = operationalTemplate
	spec.TemplateData = map[string]any{
		"question":             spec.Question,
		"evidence":             p.evidence,
		"recommended":          spec.Recommended,
		"recommendationReason": spec.Reason,
		"options":              options,
		"ifNoAnswer":           withoutAnswer,
		"packetSha256":         p.packetSHA,
	}
}

func describeDefault(options []home.Option, key string, deadline time.Time) string {
	for _, option := range options {
		if option.Key == key {
			return "Without an answer, the Hub can apply “" + option.Label + "” from " +
				deadline.UTC().Format("2 January 2006 at 15:04:05 UTC") + ", once its minimum delivery window has passed."
		}
	}
	return noAnswer
}

func sameTemplateData(a, b map[string]any) bool {
	// The producer and Protobuf use different concrete JSON types for values.
	// The canonical JSON representation is the same across both.
	before, err := json.Marshal(a)
	after, errAfter := json.Marshal(b)
	return err == nil && errAfter == nil && bytes.Equal(before, after)
}

func operationalAnswerProof(ask *Ask) string {
	if ask.TemplateName != operationalTemplate {
		return ""
	}
	digest, _ := ask.TemplateData["packetSha256"].(string)
	decoded, err := hex.DecodeString(digest)
	if err != nil || len(decoded) != sha256.Size {
		digest = "unavailable"
	}
	return fmt.Sprintf("\nHub decision revision: %d\nReviewed packet SHA-256: %s", ask.Revision, digest)
}
