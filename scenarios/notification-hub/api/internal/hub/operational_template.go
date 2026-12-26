package hub

import (
	"fmt"
	"strings"
)

const operationalDecisionTemplate = "operational-decision"

func validateOperationalTemplateCover(spec AskSpec) error {
	data := spec.TemplateData
	options, _ := data["options"].([]any)
	if spec.Kind != "decision" || spec.Packet == "" ||
		data["question"] != spec.Question || data["recommended"] != spec.Recommended ||
		data["recommendationReason"] != strings.TrimSpace(spec.RecommendationReason) ||
		len(options) != len(spec.Options) {
		return fmt.Errorf("%w: the operational decision page needs a packet and the same question, recommendation and options as its cover", ErrInvalidArgument)
	}
	for i, option := range spec.Options {
		value, _ := options[i].(map[string]any)
		if value["key"] != option.Key || value["label"] != option.Label {
			return fmt.Errorf("%w: operational decision option %d differs from its cover", ErrInvalidArgument, i+1)
		}
	}
	return nil
}

// The kit inserts these strings into visible text nodes after load. Include
// them in the static packet check, omitting the collapsed packet fingerprint.
func operationalTemplateVisibleText(spec AskSpec) []string {
	if spec.TemplateName != operationalDecisionTemplate {
		return nil
	}
	text := []string{}
	appendField := func(object map[string]any, key string) {
		if value, ok := object[key].(string); ok {
			text = append(text, value)
		}
	}
	data := spec.TemplateData
	appendField(data, "question")
	appendField(data, "recommendationReason")
	appendField(data, "ifNoAnswer")
	evidence, _ := data["evidence"].(map[string]any)
	appendField(evidence, "situation")
	appendField(evidence, "limit")
	facts, _ := evidence["facts"].([]any)
	for _, fact := range facts {
		row, _ := fact.(map[string]any)
		appendField(row, "label")
		appendField(row, "value")
	}
	options, _ := data["options"].([]any)
	for _, option := range options {
		row, _ := option.(map[string]any)
		appendField(row, "label")
		appendField(row, "effect")
		if key, _ := row["key"].(string); key == data["recommended"] {
			appendField(row, "label")
		}
	}
	return text
}
