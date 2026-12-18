package contractscan

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	pythonFunctionStart = regexp.MustCompile(`^(\s*)(?:async\s+)?def\s+([A-Za-z_]\w*)\s*\((.*)\)(?:\s*->\s*[^:]*)?\s*:`)
	pythonAssignment    = regexp.MustCompile(`^\s*([A-Za-z_]\w*)\s*=\s*(.+)$`)
	pythonRequestAssign = regexp.MustCompile(`^\s*([A-Za-z_]\w*)\s*=\s*(?:urllib\.request\.)?Request\s*\(`)
	pythonCallName      = regexp.MustCompile(`\b([A-Za-z_]\w*)\s*\(`)
	pythonIdentifier    = regexp.MustCompile(`^[A-Za-z_]\w*$`)
	pythonIdentifiers   = regexp.MustCompile(`[A-Za-z_]\w*`)
	pythonEnvName       = regexp.MustCompile(`(?:os\.)?environ(?:\.get\s*\(|\s*\[)\s*[rRuU]{0,2}['"]([A-Za-z_][A-Za-z0-9_]*)['"]`)
)

type pythonSourceLine struct {
	number int
	text   string
}

type pythonFunctionBlock struct {
	name       string
	parameters []string
	startLine  int
	indent     int
	lines      []pythonSourceLine
}

// ExtractPythonConfiguredBoundaryEdges traces a deliberately bounded Python
// pattern: a helper obtains a scenario API base from either a canonical
// <SCENARIO>_API_BASE/<SCENARIO>_API_URL setting or `vrooli scenario port`,
// passes it through local function arguments, builds urllib.request.Request,
// then opens that request. Unresolved or ambiguous values are left to the
// explicit Python/static-address coverage gap rather than guessed here.
func ExtractPythonConfiguredBoundaryEdges(root string) ([]Edge, error) {
	base := filepath.Join(root, "scenarios")
	var edges []Edge
	err := filepath.WalkDir(base, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if entry.IsDir() {
			if skipBoundaryDir(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".py" || strings.HasSuffix(path, "_test.py") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		caller := scenarioForPath(rel)
		if caller == "" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		found, err := extractPythonConfiguredHTTP(root, rel, caller, string(data))
		if err != nil {
			return err
		}
		edges = append(edges, found...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(edges, func(i, j int) bool { return edges[i].ID < edges[j].ID })
	return edges, nil
}

func extractPythonConfiguredHTTP(root, rel, caller, source string) ([]Edge, error) {
	functions := parsePythonFunctionBlocks(source)
	if len(functions) == 0 {
		return nil, nil
	}
	known := map[string]bool{}
	for _, slug := range scenarioNames(root) {
		known[slug] = true
	}
	functionTargets := map[string]map[string]bool{}
	for _, function := range functions {
		for _, line := range function.lines {
			for _, match := range pythonEnvName.FindAllStringSubmatch(line.text, -1) {
				if target := pythonScenarioFromAPIEnv(match[1], known); target != "" {
					addPythonTarget(functionTargets, function.name, target)
				}
			}
			for _, location := range pythonURLCall.FindAllStringIndex(line.text, -1) {
				chunk := line.text[location[0]:]
				args := pythonCallArguments(chunk)
				if target, kind, ok := pythonScenarioCommandTarget(args); ok && kind == "scenario" {
					addPythonTarget(functionTargets, function.name, target)
				}
			}
		}
	}

	functionIndex := map[string]pythonFunctionBlock{}
	for _, function := range functions {
		functionIndex[function.name] = function
	}
	variableTargets := make(map[string]map[string]map[string]bool, len(functions))
	parameterTargets := make(map[string]map[string]map[string]bool, len(functions))
	for _, function := range functions {
		variableTargets[function.name] = map[string]map[string]bool{}
		parameterTargets[function.name] = map[string]map[string]bool{}
	}
	variableTargets["__module__"] = map[string]map[string]bool{}
	for _, line := range strings.Split(source, "\n") {
		if line == "" || strings.TrimLeft(line, " \t") != line || strings.HasPrefix(line, "def ") || strings.HasPrefix(line, "class ") {
			continue
		}
		if assignment := pythonAssignment.FindStringSubmatch(line); len(assignment) == 3 {
			for _, match := range pythonEnvName.FindAllStringSubmatch(assignment[2], -1) {
				if target := pythonScenarioFromAPIEnv(match[1], known); target != "" {
					addPythonTarget(variableTargets["__module__"], assignment[1], target)
				}
			}
		}
	}
	// Propagate local helper results into variables and arguments to wrappers.
	// A fixed point supports small local call chains while conflicting targets
	// become ambiguous and are deliberately not emitted.
	for pass := 0; pass < len(functions)+1; pass++ {
		changed := false
		for _, function := range functions {
			for _, line := range function.lines {
				assignment := pythonAssignment.FindStringSubmatch(line.text)
				if len(assignment) == 3 {
					for _, match := range pythonEnvName.FindAllStringSubmatch(assignment[2], -1) {
						if target := pythonScenarioFromAPIEnv(match[1], known); target != "" {
							changed = addPythonTarget(variableTargets[function.name], assignment[1], target) || changed
						}
					}
					for _, call := range pythonCallName.FindAllStringSubmatch(assignment[2], -1) {
						if target, ok := singlePythonTarget(functionTargets[call[1]]); ok {
							changed = addPythonTarget(variableTargets[function.name], assignment[1], target) || changed
						}
					}
				}
				if strings.HasPrefix(strings.TrimSpace(line.text), "def ") {
					continue
				}
				for _, match := range pythonCallName.FindAllStringSubmatchIndex(line.text, -1) {
					callee := line.text[match[2]:match[3]]
					called, ok := functionIndex[callee]
					if !ok || called.name == function.name {
						continue
					}
					args := pythonCallArguments(line.text[match[0]:])
					for index, parameter := range called.parameters {
						if index >= len(args) {
							break
						}
						for _, target := range pythonTargetsForExpression(args[index], function, functionTargets, variableTargets, parameterTargets) {
							changed = addPythonTarget(parameterTargets[called.name], parameter, target) || changed
						}
					}
				}
			}
		}
		if !changed {
			break
		}
	}

	var edges []Edge
	for _, function := range functions {
		requestTargets := map[string]map[string]bool{}
		for lineIndex, line := range function.lines {
			match := pythonRequestAssign.FindStringSubmatchIndex(line.text)
			if len(match) == 0 {
				continue
			}
			requestName := line.text[match[2]:match[3]]
			chunk, complete := pythonRequestCallChunk(function.lines, lineIndex, line.text[match[0]:])
			if !complete {
				continue
			}
			args := pythonCallArguments(chunk)
			if len(args) == 0 {
				continue
			}
			for _, target := range pythonTargetsForExpression(args[0], function, functionTargets, variableTargets, parameterTargets) {
				addPythonTarget(requestTargets, requestName, target)
			}
		}
		for _, line := range function.lines {
			for _, location := range pythonURLCall.FindAllStringIndex(line.text, -1) {
				call := line.text[location[0]:]
				args := pythonCallArguments(call)
				if len(args) == 0 {
					continue
				}
				arg := strings.TrimSpace(args[0])
				if target, ok := singlePythonTarget(requestTargets[arg]); ok {
					if target == caller {
						continue
					}
					dep := "declared"
					if !manifestDeclares(root, caller, target) {
						dep = "missing"
					}
					mode := manifestDependencyMode(root, caller, target)
					edges = append(edges, Edge{
						ID: boundaryID(rel, line.number, location[0]+1), Caller: caller, Target: target,
						TargetKind: "scenario", AddressingMode: "configured-wrapper", Contract: "unknown",
						Schema: "unknown", Transport: "http", Authentication: "unknown", Dependency: dep,
						DependencyMode: mode, ManifestDependencyMode: mode, RecoveryPolicy: "unknown", Disposition: "unreviewed",
					})
				}
			}
		}
	}
	return edges, nil
}

// pythonRequestCallChunk joins a possibly multiline Request expression and
// stops at its matching close parenthesis. It ignores delimiters inside
// strings and comments so a URL/comment containing parentheses cannot truncate
// the call or absorb following code into its argument list.
func pythonRequestCallChunk(lines []pythonSourceLine, start int, first string) (string, bool) {
	chunk := first
	depth, quote, triple, escaped, comment := 0, byte(0), false, false, false
	consume := func(fragment string) bool {
		for index := 0; index < len(fragment); index++ {
			current := fragment[index]
			if comment {
				if current == '\n' {
					comment = false
				}
				continue
			}
			if quote != 0 {
				if triple {
					if escaped {
						escaped = false
						continue
					}
					if current == '\\' {
						escaped = true
						continue
					}
					if index+2 < len(fragment) && fragment[index] == quote && fragment[index+1] == quote && fragment[index+2] == quote {
						quote, triple = 0, false
						index += 2
					}
					continue
				}
				if escaped {
					escaped = false
					continue
				}
				if current == '\\' {
					escaped = true
					continue
				}
				if current == quote {
					quote = 0
				}
				continue
			}
			switch current {
			case '#':
				comment = true
			case '\'', '"':
				quote = current
				if index+2 < len(fragment) && fragment[index+1] == current && fragment[index+2] == current {
					triple = true
					index += 2
				}
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					return true
				}
			}
		}
		return false
	}
	if consume(first) {
		return chunk, true
	}
	for next := start + 1; next < len(lines); next++ {
		chunk += "\n" + lines[next].text
		if consume("\n" + lines[next].text) {
			return chunk, true
		}
	}
	return chunk, false
}

func parsePythonFunctionBlocks(source string) []pythonFunctionBlock {
	lines := strings.Split(source, "\n")
	var functions []pythonFunctionBlock
	for index, line := range lines {
		match := pythonFunctionStart.FindStringSubmatch(line)
		if len(match) != 4 {
			continue
		}
		indent := len(match[1])
		function := pythonFunctionBlock{name: match[2], parameters: pythonParameters(match[3]), startLine: index + 1, indent: indent}
		for bodyIndex := index + 1; bodyIndex < len(lines); bodyIndex++ {
			bodyLine := lines[bodyIndex]
			trimmed := strings.TrimSpace(bodyLine)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				function.lines = append(function.lines, pythonSourceLine{number: bodyIndex + 1, text: bodyLine})
				continue
			}
			indentation := len(bodyLine) - len(strings.TrimLeft(bodyLine, " \t"))
			if indentation <= indent {
				break
			}
			function.lines = append(function.lines, pythonSourceLine{number: bodyIndex + 1, text: bodyLine})
		}
		functions = append(functions, function)
	}
	return functions
}

func pythonParameters(raw string) []string {
	var parameters []string
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(strings.TrimLeft(part, "*"))
		if name, _, ok := strings.Cut(part, ":"); ok {
			part = strings.TrimSpace(name)
		}
		if name, _, ok := strings.Cut(part, "="); ok {
			part = strings.TrimSpace(name)
		}
		if part != "" && pythonIdentifier.MatchString(part) {
			parameters = append(parameters, part)
		}
	}
	return parameters
}

func pythonScenarioFromAPIEnv(name string, known map[string]bool) string {
	name = strings.ToUpper(name)
	for scenario := range known {
		prefix := strings.ToUpper(strings.ReplaceAll(scenario, "-", "_")) + "_"
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		if strings.HasSuffix(name, "_API_BASE") || strings.HasSuffix(name, "_API_URL") || strings.HasSuffix(name, "_BASE_URL") {
			return scenario
		}
	}
	return ""
}

func pythonTargetsForExpression(expression string, function pythonFunctionBlock, functionTargets map[string]map[string]bool, variables, parameters map[string]map[string]map[string]bool) []string {
	var result []string
	code := pythonCodeOnly(expression)
	identifiers := pythonIdentifiers.FindAllString(code, -1)
	for _, identifier := range identifiers {
		if target, ok := singlePythonTarget(variables[function.name][identifier]); ok {
			result = append(result, target)
		}
		if target, ok := singlePythonTarget(variables["__module__"][identifier]); ok {
			result = append(result, target)
		}
		if target, ok := singlePythonTarget(parameters[function.name][identifier]); ok {
			result = append(result, target)
		}
	}
	for _, call := range pythonCallName.FindAllStringSubmatch(code, -1) {
		if target, ok := singlePythonTarget(functionTargets[call[1]]); ok {
			result = append(result, target)
		}
	}
	return uniqueStrings(result)
}

// pythonCodeOnly removes comments and quoted literal contents before the
// lexical target lookup. Otherwise an unrelated URL such as
// `vendor_url + "# PEER_API_BASE"` can appear to reference a configured peer.
// F-string bodies remain opaque here; that flow stays unresolved unless its
// peer variable is also referenced outside the literal.
func pythonCodeOnly(source string) string {
	characters := []byte(source)
	var quote byte
	triple, escaped, comment := false, false, false
	var fstringIdentifiers []string
	for index := 0; index < len(characters); index++ {
		current := characters[index]
		if comment {
			if current == '\n' {
				comment = false
			} else {
				characters[index] = ' '
			}
			continue
		}
		if quote != 0 {
			if current != '\n' {
				characters[index] = ' '
			}
			if triple {
				if escaped {
					escaped = false
					continue
				}
				if current == '\\' {
					escaped = true
					continue
				}
				if index+2 < len(characters) && current == quote && characters[index+1] == quote && characters[index+2] == quote {
					characters[index], characters[index+1], characters[index+2] = ' ', ' ', ' '
					quote, triple = 0, false
					index += 2
				}
				continue
			}
			if escaped {
				escaped = false
				continue
			}
			if current == '\\' {
				escaped = true
				continue
			}
			if current == quote {
				quote = 0
			}
			continue
		}
		switch current {
		case '#':
			characters[index] = ' '
			comment = true
		case '\'', '"':
			if pythonFStringPrefix(source, index) {
				fstringIdentifiers = append(fstringIdentifiers, pythonFStringSimpleIdentifiers(source, index)...)
			}
			quote = current
			characters[index] = ' '
			if index+2 < len(characters) && characters[index+1] == current && characters[index+2] == current {
				triple = true
				characters[index+1], characters[index+2] = ' ', ' '
				index += 2
			}
		}
	}
	return string(characters) + " " + strings.Join(fstringIdentifiers, " ")
}

func pythonFStringPrefix(source string, quoteIndex int) bool {
	start := quoteIndex
	for start > 0 && ((source[start-1] >= 'a' && source[start-1] <= 'z') || (source[start-1] >= 'A' && source[start-1] <= 'Z')) {
		start--
	}
	if start > 0 && (source[start-1] == '_' || source[start-1] >= '0' && source[start-1] <= '9' || source[start-1] >= 'a' && source[start-1] <= 'z' || source[start-1] >= 'A' && source[start-1] <= 'Z') {
		return false
	}
	prefix := strings.ToLower(source[start:quoteIndex])
	return prefix == "f" || prefix == "fr" || prefix == "rf"
}

// pythonFStringSimpleIdentifiers recognizes only the unambiguous
// `{identifier}` interpolation subset. Calls, format specs, conversions and
// nested expressions stay unresolved rather than being name-matched broadly.
func pythonFStringSimpleIdentifiers(source string, quoteIndex int) []string {
	quote := source[quoteIndex]
	delimiter := 1
	if quoteIndex+2 < len(source) && source[quoteIndex+1] == quote && source[quoteIndex+2] == quote {
		delimiter = 3
	}
	contentStart := quoteIndex + delimiter
	contentEnd := len(source)
	for index := contentStart; index < len(source); index++ {
		if source[index] == '\\' {
			index++
			continue
		}
		if delimiter == 1 && source[index] == quote {
			contentEnd = index
			break
		}
		if delimiter == 3 && index+2 < len(source) && source[index] == quote && source[index+1] == quote && source[index+2] == quote {
			contentEnd = index
			break
		}
	}
	content := source[contentStart:contentEnd]
	var identifiers []string
	for index := 0; index < len(content); index++ {
		if content[index] != '{' || index+1 >= len(content) || content[index+1] == '{' {
			if content[index] == '{' && index+1 < len(content) && content[index+1] == '{' {
				index++
			}
			continue
		}
		end := strings.IndexByte(content[index+1:], '}')
		if end < 0 {
			break
		}
		end += index + 1
		expression := strings.TrimSpace(content[index+1 : end])
		if pythonIdentifier.MatchString(expression) {
			identifiers = append(identifiers, expression)
		}
		index = end
	}
	return identifiers
}

func addPythonTarget(targets map[string]map[string]bool, key, target string) bool {
	if target == "" {
		return false
	}
	if targets[key] == nil {
		targets[key] = map[string]bool{}
	}
	if targets[key][target] {
		return false
	}
	targets[key][target] = true
	return true
}

func singlePythonTarget(targets map[string]bool) (string, bool) {
	if len(targets) != 1 {
		return "", false
	}
	for target := range targets {
		return target, true
	}
	return "", false
}

func uniqueStrings(values []string) []string {
	seen := map[string]bool{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value != "" && !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	return result
}
