package actions

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	a "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"

	workflow "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
)

// The label travels with the versioned definition. It imposes stricter
// retention and admission rules and grants no additional authority.
var ErrRecordedInputs = errors.New("recorded input review required")

const inputPolicy = "recorded_inputs"
const ephemeral = "ephemeral"

var recordingPlaceholder = regexp.MustCompile(`^\{\{(value_[1-9][0-9]{0,8})\}\}$`)

func MarkRecordedInputs(def *workflow.WorkflowDefinitionV2) {
	if def.Metadata == nil {
		def.Metadata = &workflow.WorkflowMetadataV2{}
	}
	if def.Metadata.Labels == nil {
		def.Metadata.Labels = map[string]string{}
	}
	def.Metadata.Labels[inputPolicy] = ephemeral
}

func HasRecordedInputs(def *workflow.WorkflowDefinitionV2) bool {
	_, present := def.GetMetadata().GetLabels()[inputPolicy]
	return present
}

// RecordedInputs returns the required store keys in workflow order. Names are
// positional and non-personal. A reviewed manual clear has no run-time value.
func RecordedInputs(def *workflow.WorkflowDefinitionV2) ([]string, error) {
	if !HasRecordedInputs(def) {
		return nil, nil
	}
	if def.Metadata.Labels[inputPolicy] != ephemeral {
		return nil, fmt.Errorf("%w: unknown input policy", ErrRecordedInputs)
	}
	var keys []string
	seen := make(map[string]bool)
	for i, node := range def.Nodes {
		input := node.GetAction().GetInput()
		if input == nil {
			continue
		}
		if input.GetIsSensitive() || PrivateRecordedInput(node.GetAction()) {
			return nil, fmt.Errorf("%w: step %d requires a human-controlled field", ErrRecordedInputs, i+1)
		}
		if input.Value == "" && input.GetClearFirst() {
			continue
		}
		match := recordingPlaceholder.FindStringSubmatch(input.Value)
		if len(match) != 2 || seen[match[1]] {
			return nil, fmt.Errorf("%w: step %d needs a distinct placeholder such as {{value_1}}", ErrRecordedInputs, i+1)
		}
		key := match[1]
		seen[key] = true
		keys = append(keys, key)
	}
	return keys, nil
}

var privateField = regexp.MustCompile(`(?i)password|passwd|passcode|one[-_ ]?time|(?:^|[^a-z])(?:otp|pin|cvv|cvc)(?:$|[^a-z])|security[-_ ]?code|verification[-_ ]?code|cc-|card[-_ ]?number|api[-_ ]?key|access[-_ ]?token|secret`)

// PrivateRecordedInput guards both a stale capture and a later selector
// edit. Classify the field before discarding page attributes.
func PrivateRecordedInput(action *a.ActionDefinition) bool {
	e := action.GetMetadata().GetElementSnapshot()
	if privateField.MatchString(action.GetInput().GetSelector()) || privateField.MatchString(e.GetId()) || privateField.MatchString(e.GetAriaLabel()) {
		return true
	}
	for k, v := range e.GetAttributes() {
		switch strings.ToLower(k) {
		case "data-private", "data-sensitive":
			return true
		case "data-capture":
			if v == "redact" {
				return true
			}
		case "data-redact":
			if v == "true" {
				return true
			}
		case "type":
			switch strings.ToLower(v) {
			case "password", "hidden", "file":
				return true
			}
		case "autocomplete", "name", "id", "placeholder", "aria-label":
			if privateField.MatchString(v) {
				return true
			}
		}
	}
	return false
}
