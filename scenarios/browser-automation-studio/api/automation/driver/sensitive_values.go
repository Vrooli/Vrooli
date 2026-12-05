package driver

import (
	"strings"

	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
)

// RedactSensitiveValues strips typed field values before an action is persisted.
// Field classification is not a reliable way to distinguish secrets from
// ordinary text, so all input and textarea values are omitted. The action,
// selector, and field classification metadata remain available for structure.
func RedactSensitiveValues(action *RecordedAction) bool {
	if action == nil || action.ElementMeta == nil {
		return false
	}
	meta := action.ElementMeta
	return RedactSensitiveFields(meta.TagName, &meta.InnerText, meta.Attributes, action.Payload)
}

// RedactSensitiveFields clears typed input values from metadata and payload
// maps while retaining field classification and other action semantics.
func RedactSensitiveFields(tagName string, innerText *string, attributes map[string]string, payload map[string]interface{}) bool {
	tagName = strings.ToLower(tagName)
	if tagName != "input" && tagName != "textarea" {
		return false
	}
	// Text entry can carry a credential even when the field is classified as
	// an ordinary text input. Remove its value material irrespective of type.
	if innerText != nil {
		*innerText = ""
	}
	for name := range attributes {
		lower := strings.ToLower(name)
		if lower == "value" || strings.HasPrefix(lower, "data-") {
			delete(attributes, name)
		}
	}
	for name := range payload {
		if lower := strings.ToLower(name); lower == "text" || lower == "value" {
			payload[name] = ""
		}
	}
	return true
}

// RedactSensitiveTimelineEntry applies the same boundary to typed entries
// received from the driver, including entries buffered before a deployment.
func RedactSensitiveTimelineEntry(entry *bastimeline.TimelineEntry) bool {
	if entry == nil || entry.GetAction() == nil {
		return false
	}
	action := entry.GetAction()
	changed := false
	if input := action.GetInput(); input != nil {
		input.Value = ""
		changed = true
	}
	meta := action.GetMetadata().GetElementSnapshot()
	if meta != nil {
		changed = RedactSensitiveFields(meta.GetTagName(), &meta.InnerText, meta.GetAttributes(), nil) || changed
	}
	return changed
}
