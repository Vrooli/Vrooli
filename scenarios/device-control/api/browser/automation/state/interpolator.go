package state

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"

	"github.com/vrooli/api-core/uiselectors"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Interpolator handles variable substitution in workflow instructions.
// It supports both ${var} and {{var}} syntax with namespace and fallback support.
type Interpolator struct {
	state *ExecutionState
}

// NewInterpolator creates a new Interpolator for the given state.
func NewInterpolator(state *ExecutionState) *Interpolator {
	return &Interpolator{state: state}
}

// ResolveInstruction binds one invocation. Walk a private copy of the typed
// action once so parallel visits and retries cannot mutate the saved plan.
func (i *Interpolator) ResolveInstruction(instr contracts.CompiledInstruction) (contracts.CompiledInstruction, error) {
	hasValues := i.state.HasInterpolatableValues()
	if hasValues && instr.Context != nil {
		instr.Context = i.interpolateValue(instr.Context).(map[string]any)
	}
	if instr.Action != nil {
		instr.Action = proto.CloneOf(instr.Action)
		if err := i.resolveMessage(instr.Action.ProtoReflect(), hasValues); err != nil {
			return contracts.CompiledInstruction{}, fmt.Errorf("resolve workflow action %q: %w", instr.NodeID, err)
		}
	}
	return instr, nil
}

// JSON-valued arguments can carry numbers, booleans and nested objects.
// Ordinary string fields (for example input text) always remain strings.
func (i *Interpolator) resolveMessage(m protoreflect.Message, hasValues bool) error {
	if !m.IsValid() {
		return nil
	}
	if j, ok := m.Interface().(*commonv1.JsonValue); ok && hasValues && isSingleInterpolation(j.GetStringValue()) {
		value, err := contracts.EncodeJsonValue(i.interpolateStringTyped(j.GetStringValue()))
		if err != nil {
			return fmt.Errorf("invalid workflow argument: %w", err)
		}
		j.Kind = value.Kind
		return nil
	}
	var err error
	m.Range(func(f protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case f.IsMap():
			kind := f.MapValue().Kind()
			v.Map().Range(func(key protoreflect.MapKey, entry protoreflect.Value) bool {
				if kind == protoreflect.MessageKind {
					err = i.resolveMessage(entry.Message(), hasValues)
				} else if kind == protoreflect.StringKind && hasValues {
					v.Map().Set(key, protoreflect.ValueOfString(i.InterpolateString(entry.String())))
				}
				return err == nil
			})
		case f.IsList():
			list := v.List()
			for pos := 0; pos < list.Len() && err == nil; pos++ {
				item := list.Get(pos)
				if f.Kind() == protoreflect.MessageKind {
					err = i.resolveMessage(item.Message(), hasValues)
				} else if f.Kind() == protoreflect.StringKind && hasValues {
					list.Set(pos, protoreflect.ValueOfString(i.InterpolateString(item.String())))
				}
			}
		case f.Kind() == protoreflect.MessageKind:
			err = i.resolveMessage(v.Message(), hasValues)
		case f.Kind() == protoreflect.StringKind:
			var text string
			text, err = uiselectors.ResolveDeferred(v.String(), i.InterpolateStringStrict)
			if err == nil {
				// A selector's arguments have already been bound and CSS-escaped.
				// Re-reading those values as tokens could change the selected element.
				if hasValues && text == v.String() {
					text = i.InterpolateString(text)
				}
				if text != v.String() {
					m.Set(f, protoreflect.ValueOfString(text))
				}
			}
		}
		return err == nil
	})
	return err
}

// InterpolateString performs string interpolation, always returning a string.
// Supports both ${...} and {{...}} template syntax with namespace and fallback support.
//
// SECURITY: This function uses a single-pass approach to prevent injection attacks.
// Resolved values are never re-scanned, so a variable containing "${...}" in its
// value will not be interpreted as a new variable reference.
func (i *Interpolator) InterpolateString(s string) string {
	value, _ := i.interpolateString(s, false)
	return value
}

// InterpolateStringStrict rejects absent parameters instead of treating them as
// empty strings. Selector argument validation must distinguish these cases.
func (i *Interpolator) InterpolateStringStrict(s string) (string, error) {
	return i.interpolateString(s, true)
}

func (i *Interpolator) interpolateString(s string, strict bool) (string, error) {
	if i.state == nil {
		if strict {
			return "", fmt.Errorf("execution state required for selector parameters")
		}
		return s, nil
	}
	// Support both ${var} and {{var}} template syntax
	if !strings.Contains(s, "${") && !strings.Contains(s, "{{") {
		return s, nil
	}

	// Single-pass interpolation: build result progressively without re-scanning resolved values
	var result strings.Builder
	result.Grow(len(s)) // Pre-allocate for efficiency
	remaining := s

	for len(remaining) > 0 {
		// Look for both ${...} and {{...}} patterns
		dollarStart := strings.Index(remaining, "${")
		braceStart := strings.Index(remaining, "{{")

		var start int
		var prefix string
		var suffix string

		// Pick whichever comes first (or -1 if neither exists)
		if dollarStart != -1 && (braceStart == -1 || dollarStart < braceStart) {
			start = dollarStart
			prefix = "${"
			suffix = "}"
		} else if braceStart != -1 {
			start = braceStart
			prefix = "{{"
			suffix = "}}"
		} else {
			// No more interpolation tokens - append remaining and exit
			result.WriteString(remaining)
			break
		}

		// Append literal content before the token
		result.WriteString(remaining[:start])

		// Find matching closing bracket, handling nested brackets
		afterPrefix := remaining[start+len(prefix):]
		end := findMatchingClose(afterPrefix, suffix)
		if end == -1 {
			// Unclosed bracket - append rest of string as literal and exit
			result.WriteString(remaining[start:])
			break
		}

		token := afterPrefix[:end]

		// Resolve the token and append the result (without re-scanning)
		if resolved, ok := i.resolveTokenWithFallback(token); ok {
			result.WriteString(stringify(resolved))
		} else if strict {
			return "", fmt.Errorf("unresolved workflow parameter %q", token)
		}
		// If unresolved, we simply don't append anything (token is dropped)

		// Move past the closing bracket - resolved value is NOT re-scanned
		remaining = afterPrefix[end+len(suffix):]
	}

	return result.String(), nil
}

func (i *Interpolator) interpolateValue(v any) any {
	switch typed := v.(type) {
	case string:
		return i.interpolateStringTyped(typed)
	case map[string]any:
		clone := make(map[string]any, len(typed))
		for key, val := range typed {
			clone[key] = i.interpolateValue(val)
		}
		return clone
	case []any:
		out := make([]any, len(typed))
		for idx, val := range typed {
			out[idx] = i.interpolateValue(val)
		}
		return out
	default:
		return v
	}
}

// interpolateStringTyped performs interpolation with type preservation.
// If the string is a single interpolation (e.g., "${@store/count}"), the original
// type is preserved. If it contains mixed content, the result is always a string.
func (i *Interpolator) interpolateStringTyped(s string) any {
	// Check if this is a single interpolation that should preserve type
	if isSingleInterpolation(s) {
		token := extractSingleToken(s)
		if resolved, ok := i.resolveTokenWithFallback(token); ok {
			return resolved
		}
		return "" // Return empty string for unresolved single interpolation
	}

	// For mixed content or no interpolation, return string
	return i.InterpolateString(s)
}

// ResolveReference reads a variable without stringifying it. A reference can
// be a bare store key, a namespace path or one complete interpolation token.
func (i *Interpolator) ResolveReference(reference string) (any, bool) {
	reference = strings.TrimSpace(reference)
	if isSingleInterpolation(reference) {
		return i.resolveTokenWithFallback(extractSingleToken(reference))
	}
	if strings.HasPrefix(reference, "@") {
		return i.resolveNamespacedToken(reference)
	}
	return i.state.Resolve(reference)
}

// resolveTokenWithFallback resolves a token that may contain fallback chains.
// Syntax: @namespace/path|@namespace/path2|"default"
// Returns the first defined value or (nil, false) if all are undefined.
func (i *Interpolator) resolveTokenWithFallback(token string) (any, bool) {
	alternatives := parseFallbackChain(token)
	for _, alt := range alternatives {
		if val, ok := i.resolveAlternative(alt); ok {
			return val, true
		}
	}
	return nil, false
}

// resolveAlternative resolves a single alternative (namespace reference or literal).
func (i *Interpolator) resolveAlternative(alt string) (any, bool) {
	alt = strings.TrimSpace(alt)
	if alt == "" {
		return nil, false
	}

	if literal, ok := unquote(alt); ok {
		return literal, true
	}

	// Check for literal boolean
	if alt == "true" {
		return true, true
	}
	if alt == "false" {
		return false, true
	}

	// Check for literal number
	if num, err := strconv.Atoi(alt); err == nil {
		return num, true
	}
	if f, err := strconv.ParseFloat(alt, 64); err == nil {
		return f, true
	}

	// Check for namespace reference (@namespace/path)
	if strings.HasPrefix(alt, "@") {
		return i.resolveNamespacedToken(alt)
	}

	// Unqualified names address the execution store.
	return i.state.Resolve(alt)
}

// resolveNamespacedToken resolves a @namespace/path reference.
func (i *Interpolator) resolveNamespacedToken(token string) (any, bool) {
	if i.state == nil {
		return nil, false
	}

	// Strip leading @
	token = strings.TrimPrefix(token, "@")

	// Split into namespace and path
	slashIdx := strings.Index(token, "/")
	if slashIdx == -1 {
		// No path, just namespace - return entire namespace map
		if ns := i.state.GetNamespace(token); ns != nil {
			return ns, true
		}
		return nil, false
	}

	namespace := token[:slashIdx]
	path := token[slashIdx+1:]

	return i.state.ResolveNamespaced(namespace, path)
}

// isSingleInterpolation returns true if the string contains exactly one interpolation
// that spans the entire value (after trimming).
func isSingleInterpolation(s string) bool {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "${") && strings.HasSuffix(s, "}") {
		// Check there's no nested ${
		inner := s[2 : len(s)-1]
		return !strings.Contains(inner, "${") && !strings.Contains(inner, "{{")
	}
	if strings.HasPrefix(s, "{{") && strings.HasSuffix(s, "}}") {
		inner := s[2 : len(s)-2]
		return !strings.Contains(inner, "${") && !strings.Contains(inner, "{{")
	}
	return false
}

// extractSingleToken extracts the token from a single interpolation string.
func extractSingleToken(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "${") && strings.HasSuffix(s, "}") {
		return s[2 : len(s)-1]
	}
	if strings.HasPrefix(s, "{{") && strings.HasSuffix(s, "}}") {
		return s[2 : len(s)-2]
	}
	return s
}

// parseFallbackChain splits a token by | into alternatives, respecting quoted strings.
func parseFallbackChain(token string) []string {
	var alternatives []string
	var current strings.Builder
	inQuote := rune(0)
	escaped := false

	for _, r := range token {
		if escaped {
			current.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' {
			escaped = true
			continue
		}
		if inQuote != 0 {
			current.WriteRune(r)
			if r == inQuote {
				inQuote = 0
			}
			continue
		}
		if r == '"' || r == '\'' {
			inQuote = r
			current.WriteRune(r)
			continue
		}
		if r == '|' {
			alternatives = append(alternatives, strings.TrimSpace(current.String()))
			current.Reset()
			continue
		}
		current.WriteRune(r)
	}
	if current.Len() > 0 {
		alternatives = append(alternatives, strings.TrimSpace(current.String()))
	}
	return alternatives
}

// findMatchingClose finds the closing bracket, handling nested brackets.
func findMatchingClose(s, suffix string) int {
	depth := 0
	for idx := 0; idx < len(s); idx++ {
		if strings.HasPrefix(s[idx:], "${") || strings.HasPrefix(s[idx:], "{{") {
			depth++
		}
		if strings.HasPrefix(s[idx:], suffix) {
			if depth == 0 {
				return idx
			}
			depth--
		}
	}
	return -1
}

func stringify(val any) string {
	switch t := val.(type) {
	case string:
		return t
	case []byte:
		return string(t)
	case fmt.Stringer:
		return t.String()
	case map[string]any:
		// Special handling for extracted_data artifacts: {"value": actualValue}
		// Unwrap the value to avoid injecting JSON objects into templates
		if len(t) == 1 {
			if innerVal, ok := t["value"]; ok {
				return stringify(innerVal) // Recursively stringify the inner value
			}
		}
		// JSON marshal for other maps
		if b, err := json.Marshal(t); err == nil {
			return string(b)
		}
		return fmt.Sprint(t)
	default:
		if b, err := json.Marshal(t); err == nil {
			return string(b)
		}
		return fmt.Sprint(t)
	}
}

// EvaluateLoopCondition reads current bindings. Its second result separates
// a false predicate (normal exit) from a malformed or unresolved condition.
func (i *Interpolator) EvaluateLoopCondition(condition *basactions.LoopCondition) (bool, bool) {
	switch condition.GetType() {
	case basactions.LoopConditionType_LOOP_CONDITION_TYPE_EXPRESSION:
		return i.EvaluateExpression(condition.GetExpression())
	case basactions.LoopConditionType_LOOP_CONDITION_TYPE_VARIABLE:
		current, ok := i.ResolveReference(condition.GetVariable())
		if !ok {
			return false, false
		}
		op := condition.GetOperator()
		if condition.Operator == nil {
			op = basactions.LoopConditionOperator_LOOP_CONDITION_OPERATOR_TRUTHY
		}
		if op < basactions.LoopConditionOperator_LOOP_CONDITION_OPERATOR_TRUTHY || op > basactions.LoopConditionOperator_LOOP_CONDITION_OPERATOR_LTE {
			return false, false
		}
		expected := contracts.JsonValueToAny(condition.GetValue())
		if s, ok := expected.(string); ok && isSingleInterpolation(s) {
			expected, ok = i.ResolveReference(s)
			if !ok {
				return false, false
			}
		} else {
			expected = i.interpolateValue(expected)
		}
		return CompareValues(current, expected, strings.ToLower(strings.TrimPrefix(op.String(), "LOOP_CONDITION_OPERATOR_"))), true
	}
	return false, false
}

// EvaluateExpression supports simple boolean expressions such as:
// - true/false literals
// - ${var} == 3
// - ${var} != "ok"
// - ${count} > 1
// Whitespace around tokens is allowed. Only a single binary comparison is supported today.
func (i *Interpolator) EvaluateExpression(expr string) (bool, bool) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return false, false
	}

	// Literal booleans
	if strings.EqualFold(expr, "true") {
		return true, true
	}
	if strings.EqualFold(expr, "false") {
		return false, true
	}

	if isSingleInterpolation(expr) {
		v, found := i.ResolveReference(expr)
		if !found {
			return false, false
		}
		return parseBoolValue(v)
	}
	tokens := tokenizeExpression(expr)
	if len(tokens) != 3 {
		return false, false
	}

	left := i.resolveOperand(tokens[0])
	right := i.resolveOperand(tokens[2])
	if left == nil || right == nil {
		return false, false
	}
	switch tokens[1] {
	case "==", "!=", "<", "<=", ">", ">=", "eq", "ne", "equals", "not_equals", "contains", "starts_with", "ends_with", "gt", "gte", "lt", "lte":
		return CompareValues(left, right, tokens[1]), true
	}
	return false, false
}

func (i *Interpolator) resolveOperand(token string) any {
	token = strings.TrimSpace(token)
	if isSingleInterpolation(token) || strings.HasPrefix(token, "@") {
		v, _ := i.ResolveReference(token)
		return v
	}
	if unquoted, ok := unquote(token); ok {
		return unquoted
	}
	if num, err := strconv.Atoi(token); err == nil {
		return num
	}
	if f, err := strconv.ParseFloat(token, 64); err == nil {
		return f
	}
	if b, err := strconv.ParseBool(token); err == nil {
		return b
	}
	return token
}

func unquote(v string) (string, bool) {
	if len(v) < 2 {
		return v, false
	}
	start, end := v[0], v[len(v)-1]
	if (start == '"' && end == '"') || (start == '\'' && end == '\'') {
		return v[1 : len(v)-1], true
	}
	return v, false
}

// tokenizeExpression splits a simple binary expression into [lhs, op, rhs].
func tokenizeExpression(expr string) []string {
	var tokens []string
	var current strings.Builder
	inQuote := rune(0)

	flush := func() {
		if current.Len() > 0 {
			tokens = append(tokens, current.String())
			current.Reset()
		}
	}

	for _, r := range expr {
		switch {
		case inQuote != 0:
			current.WriteRune(r)
			if r == inQuote {
				inQuote = 0
			}
		case r == '"' || r == '\'':
			inQuote = r
			current.WriteRune(r)
		case unicode.IsSpace(r):
			flush()
		case strings.ContainsRune("=<>!", r):
			flush()
			current.WriteRune(r)
			flush()
		default:
			current.WriteRune(r)
		}
	}
	flush()

	// Rejoin multi-char operators if they were split.
	if len(tokens) >= 3 {
		reconstructed := make([]string, 0, len(tokens))
		for idx := 0; idx < len(tokens); idx++ {
			switch tokens[idx] {
			case "=", "!", ">", "<":
				if idx+1 < len(tokens) && tokens[idx+1] == "=" {
					reconstructed = append(reconstructed, tokens[idx]+"=")
					idx++
					continue
				}
			}
			reconstructed = append(reconstructed, tokens[idx])
		}
		tokens = reconstructed
	}

	return tokens
}

// CompareValues compares two values using the specified operator.
func CompareValues(current any, expected any, op string) bool {
	switch op {
	case "truthy":
		switch v := current.(type) {
		case nil:
			return false
		case bool:
			return v
		case string:
			return v != ""
		}
		if n, ok := ToFloat(current); ok {
			return n != 0 && !math.IsNaN(n)
		}
		return true
	case "", "eq", "equals", "==":
		return fmt.Sprint(current) == fmt.Sprint(expected)
	case "ne", "not_equals", "!=":
		return fmt.Sprint(current) != fmt.Sprint(expected)
	case "contains":
		return strings.Contains(fmt.Sprint(current), fmt.Sprint(expected))
	case "starts_with":
		return strings.HasPrefix(fmt.Sprint(current), fmt.Sprint(expected))
	case "ends_with":
		return strings.HasSuffix(fmt.Sprint(current), fmt.Sprint(expected))
	}

	// Numeric comparisons
	curFloat, curOK := ToFloat(current)
	expFloat, expOK := ToFloat(expected)
	if curOK && expOK {
		switch op {
		case "gt", ">":
			return curFloat > expFloat
		case "gte", ">=":
			return curFloat >= expFloat
		case "lt", "<":
			return curFloat < expFloat
		case "lte", "<=":
			return curFloat <= expFloat
		}
	}
	return false
}

// ToFloat converts a value to float64 if possible.
func ToFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case string:
		number, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return number, err == nil && !math.IsNaN(number) && !math.IsInf(number, 0)
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case float64:
		return t, !math.IsNaN(t) && !math.IsInf(t, 0)
	case float32:
		return ToFloat(float64(t))
	}
	return 0, false
}
