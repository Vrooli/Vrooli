// Package enums provides proto enum conversion utilities.
//
// This package contains ONLY string <-> proto enum conversions with no other dependencies.
// It exists to avoid import cycles - packages like automation/events, automation/compiler,
// and services/workflow all need enum conversions but would create cycles if importing protoconv.
package enums

import (
	"strings"

	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
)

// Build the recorded action vocabulary from the generated enum once. Input
// aliases are only accepted at ingestion. Evidence always uses the canonical
// action name, including cookieStorage for reads, writes and deletes.
var actionNames, actionKinds = func() (map[basactions.ActionType]string, map[string]basactions.ActionType) {
	names := make(map[basactions.ActionType]string, len(basactions.ActionType_name))
	kinds := map[string]basactions.ActionType{
		"goto":         basactions.ActionType_ACTION_TYPE_NAVIGATE,
		"type":         basactions.ActionType_ACTION_TYPE_INPUT,
		"fill":         basactions.ActionType_ACTION_TYPE_INPUT,
		"eval":         basactions.ActionType_ACTION_TYPE_EVALUATE,
		"keypress":     basactions.ActionType_ACTION_TYPE_KEYBOARD,
		"press":        basactions.ActionType_ACTION_TYPE_KEYBOARD,
		"selectoption": basactions.ActionType_ACTION_TYPE_SELECT,
		"setcookie":    basactions.ActionType_ACTION_TYPE_COOKIE_STORAGE,
		"swipe":        basactions.ActionType_ACTION_TYPE_GESTURE,
		"pinch":        basactions.ActionType_ACTION_TYPE_GESTURE,
		"zoom":         basactions.ActionType_ACTION_TYPE_GESTURE,
	}
	for number, enumName := range basactions.ActionType_name {
		kind := basactions.ActionType(number)
		if kind == basactions.ActionType_ACTION_TYPE_UNSPECIFIED {
			continue
		}
		parts := strings.Split(strings.ToLower(strings.TrimPrefix(enumName, "ACTION_TYPE_")), "_")
		for i := 1; i < len(parts); i++ {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
		name := strings.Join(parts, "")
		names[kind] = name
		kinds[name] = kind
		kinds[strings.ToLower(name)] = kind
	}
	return names, kinds
}()

func StringToActionType(name string) basactions.ActionType {
	if kind, ok := actionKinds[name]; ok {
		return kind
	}
	return actionKinds[strings.ReplaceAll(strings.ToLower(strings.TrimSpace(name)), "_", "")]
}

func ActionTypeToString(kind basactions.ActionType) string {
	if name, ok := actionNames[kind]; ok {
		return name
	}
	return "unknown"
}

// StringToSelectorType converts a selector type string to the proto SelectorType enum.
func StringToSelectorType(selectorType string) basbase.SelectorType {
	switch strings.ToLower(strings.TrimSpace(selectorType)) {
	case "css":
		return basbase.SelectorType_SELECTOR_TYPE_CSS
	case "xpath":
		return basbase.SelectorType_SELECTOR_TYPE_XPATH
	case "id":
		return basbase.SelectorType_SELECTOR_TYPE_ID
	case "data-testid", "datatestid", "testid":
		return basbase.SelectorType_SELECTOR_TYPE_DATA_TESTID
	case "aria", "aria-label":
		return basbase.SelectorType_SELECTOR_TYPE_ARIA
	case "text":
		return basbase.SelectorType_SELECTOR_TYPE_TEXT
	case "role":
		return basbase.SelectorType_SELECTOR_TYPE_ROLE
	case "placeholder":
		return basbase.SelectorType_SELECTOR_TYPE_PLACEHOLDER
	case "alt", "alt-text", "alttext":
		return basbase.SelectorType_SELECTOR_TYPE_ALT_TEXT
	case "title":
		return basbase.SelectorType_SELECTOR_TYPE_TITLE
	default:
		return basbase.SelectorType_SELECTOR_TYPE_UNSPECIFIED
	}
}

// StringToExecutionStatus converts an execution status string to the proto ExecutionStatus enum.
func StringToExecutionStatus(s string) basbase.ExecutionStatus {
	normalized := strings.ToUpper(strings.TrimSpace(s))
	switch normalized {
	case "PENDING", "EXECUTION_STATUS_PENDING":
		return basbase.ExecutionStatus_EXECUTION_STATUS_PENDING
	case "RUNNING", "EXECUTION_STATUS_RUNNING":
		return basbase.ExecutionStatus_EXECUTION_STATUS_RUNNING
	case "COMPLETED", "EXECUTION_STATUS_COMPLETED":
		return basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED
	case "FAILED", "EXECUTION_STATUS_FAILED":
		return basbase.ExecutionStatus_EXECUTION_STATUS_FAILED
	case "CANCELLED", "CANCELED", "EXECUTION_STATUS_CANCELLED":
		return basbase.ExecutionStatus_EXECUTION_STATUS_CANCELLED
	default:
		return basbase.ExecutionStatus_EXECUTION_STATUS_UNSPECIFIED
	}
}

// ExecutionStatusToString converts an ExecutionStatus enum to its canonical string representation.
func ExecutionStatusToString(status basbase.ExecutionStatus) string {
	switch status {
	case basbase.ExecutionStatus_EXECUTION_STATUS_PENDING:
		return "pending"
	case basbase.ExecutionStatus_EXECUTION_STATUS_RUNNING:
		return "running"
	case basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED:
		return "completed"
	case basbase.ExecutionStatus_EXECUTION_STATUS_FAILED:
		return "failed"
	case basbase.ExecutionStatus_EXECUTION_STATUS_CANCELLED:
		return "cancelled"
	default:
		return "unknown"
	}
}

// StringToAssertionMode converts an assertion mode string to the proto AssertionMode enum.
func StringToAssertionMode(s string) basbase.AssertionMode {
	normalized := strings.ToLower(strings.TrimSpace(s))
	normalized = strings.TrimPrefix(normalized, "assertion_mode_")
	switch normalized {
	case "exists":
		return basbase.AssertionMode_ASSERTION_MODE_EXISTS
	case "not_exists":
		return basbase.AssertionMode_ASSERTION_MODE_NOT_EXISTS
	case "visible":
		return basbase.AssertionMode_ASSERTION_MODE_VISIBLE
	case "hidden":
		return basbase.AssertionMode_ASSERTION_MODE_HIDDEN
	case "text_equals":
		return basbase.AssertionMode_ASSERTION_MODE_TEXT_EQUALS
	case "text_contains":
		return basbase.AssertionMode_ASSERTION_MODE_TEXT_CONTAINS
	case "attribute_equals":
		return basbase.AssertionMode_ASSERTION_MODE_ATTRIBUTE_EQUALS
	case "attribute_contains":
		return basbase.AssertionMode_ASSERTION_MODE_ATTRIBUTE_CONTAINS
	default:
		return basbase.AssertionMode_ASSERTION_MODE_UNSPECIFIED
	}
}

// AssertionModeToString converts an AssertionMode enum to its canonical string representation.
func AssertionModeToString(mode basbase.AssertionMode) string {
	switch mode {
	case basbase.AssertionMode_ASSERTION_MODE_EXISTS:
		return "exists"
	case basbase.AssertionMode_ASSERTION_MODE_NOT_EXISTS:
		return "not_exists"
	case basbase.AssertionMode_ASSERTION_MODE_VISIBLE:
		return "visible"
	case basbase.AssertionMode_ASSERTION_MODE_HIDDEN:
		return "hidden"
	case basbase.AssertionMode_ASSERTION_MODE_TEXT_EQUALS:
		return "text_equals"
	case basbase.AssertionMode_ASSERTION_MODE_TEXT_CONTAINS:
		return "text_contains"
	case basbase.AssertionMode_ASSERTION_MODE_ATTRIBUTE_EQUALS:
		return "attribute_equals"
	case basbase.AssertionMode_ASSERTION_MODE_ATTRIBUTE_CONTAINS:
		return "attribute_contains"
	default:
		return "unknown"
	}
}

// LogLevelToString converts a LogLevel enum to its canonical string representation.
func LogLevelToString(level basbase.LogLevel) string {
	switch level {
	case basbase.LogLevel_LOG_LEVEL_DEBUG:
		return "debug"
	case basbase.LogLevel_LOG_LEVEL_INFO:
		return "info"
	case basbase.LogLevel_LOG_LEVEL_WARN:
		return "warn"
	case basbase.LogLevel_LOG_LEVEL_ERROR:
		return "error"
	default:
		return "unknown"
	}
}

// StringToMouseButton converts a mouse button string to the proto MouseButton enum.
func StringToMouseButton(s string) basactions.MouseButton {
	normalized := strings.ToLower(strings.TrimSpace(s))
	switch normalized {
	case "left":
		return basactions.MouseButton_MOUSE_BUTTON_LEFT
	case "right":
		return basactions.MouseButton_MOUSE_BUTTON_RIGHT
	case "middle":
		return basactions.MouseButton_MOUSE_BUTTON_MIDDLE
	default:
		return basactions.MouseButton_MOUSE_BUTTON_UNSPECIFIED
	}
}

// StringToKeyboardModifier converts a keyboard modifier string to the proto KeyboardModifier enum.
func StringToKeyboardModifier(s string) basactions.KeyboardModifier {
	normalized := strings.ToLower(strings.TrimSpace(s))
	switch normalized {
	case "ctrl", "control":
		return basactions.KeyboardModifier_KEYBOARD_MODIFIER_CTRL
	case "shift":
		return basactions.KeyboardModifier_KEYBOARD_MODIFIER_SHIFT
	case "alt":
		return basactions.KeyboardModifier_KEYBOARD_MODIFIER_ALT
	case "meta", "cmd", "command", "win", "windows":
		return basactions.KeyboardModifier_KEYBOARD_MODIFIER_META
	default:
		return basactions.KeyboardModifier_KEYBOARD_MODIFIER_UNSPECIFIED
	}
}

// StepStatusToString converts a StepStatus enum to its canonical string representation.
func StepStatusToString(status basbase.StepStatus) string {
	switch status {
	case basbase.StepStatus_STEP_STATUS_PENDING:
		return "pending"
	case basbase.StepStatus_STEP_STATUS_RUNNING:
		return "running"
	case basbase.StepStatus_STEP_STATUS_COMPLETED:
		return "completed"
	case basbase.StepStatus_STEP_STATUS_FAILED:
		return "failed"
	case basbase.StepStatus_STEP_STATUS_CANCELLED:
		return "cancelled"
	case basbase.StepStatus_STEP_STATUS_SKIPPED:
		return "skipped"
	case basbase.StepStatus_STEP_STATUS_RETRYING:
		return "retrying"
	default:
		return "unknown"
	}
}

// StringToValidationSeverity converts a validation severity string to the proto ValidationSeverity enum.
func StringToValidationSeverity(s string) basbase.ValidationSeverity {
	normalized := strings.ToLower(strings.TrimSpace(s))
	switch normalized {
	case "error":
		return basbase.ValidationSeverity_VALIDATION_SEVERITY_ERROR
	case "warning", "warn":
		return basbase.ValidationSeverity_VALIDATION_SEVERITY_WARNING
	case "info":
		return basbase.ValidationSeverity_VALIDATION_SEVERITY_INFO
	default:
		return basbase.ValidationSeverity_VALIDATION_SEVERITY_UNSPECIFIED
	}
}
