package contractscan

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	pythonURLCall  = regexp.MustCompile(`(?i)\b(?:requests\.(?:get|post|put|patch|delete|head|request)|httpx\.(?:get|post|put|patch|delete|head|request)|urllib\.request\.urlopen|urlopen|subprocess\.(?:run|Popen|call|check_call|check_output)|os\.system|run_process|run_command)\s*\(`)
	pythonString   = regexp.MustCompile(`(?:[rRuUbBfF]{0,2})'([^']*)'|(?:[rRuUbBfF]{0,2})"([^"]*)"`)
	pythonResolver = regexp.MustCompile(`(?i)\b(?:resolve_scenario_url|get_scenario_url|scenario_url|scenario_api_url)\s*\(`)
)

// ExtractPythonBoundaryEdges finds Python production HTTP and runner calls only
// when their literal URL points at another scenario's declared API port. It
// also preserves explicit dynamic scenario resolver calls as unknown targets.
func ExtractPythonBoundaryEdges(root string) ([]Edge, error) {
	if _, err := os.Stat(filepath.Join(root, "scenarios")); os.IsNotExist(err) {
		return nil, nil
	}
	ports, err := declaredAPIPorts(root)
	if err != nil {
		return nil, err
	}
	var edges []Edge
	err = filepath.WalkDir(filepath.Join(root, "scenarios"), func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if d.IsDir() {
			if skipBoundaryDir(d.Name()) || d.Name() == ".venv" || d.Name() == "venv" {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".py" || strings.HasSuffix(path, "_test.py") || strings.Contains(filepath.ToSlash(path), "/test/") || strings.Contains(filepath.ToSlash(path), "/tests/") {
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
			if os.IsNotExist(err) {
				return nil
			}
			return nil
		}
		lines := strings.Split(string(data), "\n")
		for lineNo, line := range lines {
			line = stripLineComment(line, "#")
			trim := strings.TrimSpace(line)
			if strings.HasPrefix(trim, "#") {
				continue
			}
			for _, loc := range pythonResolver.FindAllStringIndex(line, -1) {
				chunk := line[loc[0]:]
				for j := lineNo; j+1 < len(lines) && j < lineNo+5 && strings.Count(chunk, "(") > strings.Count(chunk, ")"); j++ {
					chunk += " " + strings.TrimSpace(stripLineComment(lines[j+1], "#"))
				}
				target, known := pythonResolverTarget(root, chunk)
				if known && target == caller {
					continue
				}
				dep, kind := "unknown", "dynamic"
				if known {
					kind = "scenario"
					dep = "declared"
					if !manifestDeclares(root, caller, target) {
						dep = "missing"
					}
				}
				depMode := manifestDependencyMode(root, caller, target)
				edges = append(edges, Edge{ID: boundaryID(rel, lineNo+1, loc[0]+1), Caller: caller, Target: target, TargetKind: kind, AddressingMode: "resolver", Contract: "unknown", Schema: "unknown", Transport: "unknown", Authentication: "unknown", Dependency: dep, DependencyMode: depMode, ManifestDependencyMode: depMode, RecoveryPolicy: "unknown", Disposition: "unreviewed"})
			}
			for _, loc := range pythonURLCall.FindAllStringIndex(line, -1) {
				chunk := line[loc[0]:]
				for j := lineNo; j+1 < len(lines) && j < lineNo+5 && strings.Count(chunk, "(") > strings.Count(chunk, ")"); j++ {
					chunk += " " + strings.TrimSpace(stripLineComment(lines[j+1], "#"))
				}
				isRunner := strings.Contains(strings.ToLower(chunk[:min(len(chunk), 32)]), "subprocess.") || strings.Contains(chunk, "os.system") || strings.Contains(chunk, "run_process") || strings.Contains(chunk, "run_command")
				args := pythonCallArguments(chunk)
				if isRunner {
					if target, kind, ok := pythonScenarioCommandTarget(args); ok {
						if kind == "scenario" && target == caller {
							continue
						}
						dep, mode := "unknown", "unknown"
						if kind == "scenario" {
							dep = "declared"
							if !manifestDeclares(root, caller, target) {
								dep = "missing"
							}
							mode = manifestDependencyMode(root, caller, target)
						}
						edges = append(edges, Edge{ID: boundaryID(rel, lineNo+1, loc[0]+1), Caller: caller, Target: target, TargetKind: kind, AddressingMode: "scenario-runner", Contract: "unknown", Schema: "unknown", Transport: "subprocess", Authentication: "unknown", Dependency: dep, DependencyMode: mode, ManifestDependencyMode: mode, RecoveryPolicy: "unknown", Disposition: "unreviewed"})
						continue
					}
				}
				urlArgs := args
				if !isRunner {
					name := strings.ToLower(strings.TrimSpace(line[loc[0]:loc[1]]))
					index := 0
					if strings.HasSuffix(name, ".request") && len(args) > 1 {
						index = 1
					}
					if len(args) <= index {
						continue
					}
					urlArgs = args[index : index+1]
				}
				foundTarget := false
				for _, arg := range urlArgs {
					matches := pythonString.FindAllStringSubmatch(arg, -1)
					for _, match := range matches {
						v := pythonStringValue(match)
						if !strings.Contains(v, "://") {
							continue
						}
						u, parseErr := url.Parse(v)
						if parseErr != nil {
							continue
						}
						p, convErr := strconv.Atoi(u.Port())
						if convErr != nil {
							continue
						}
						target, ok := ports[p]
						if !ok || target == caller {
							continue
						}
						transport := "http"
						if isRunner {
							transport = "subprocess"
						}
						dep := "declared"
						if !manifestDeclares(root, caller, target) {
							dep = "missing"
						}
						mode := "static-address"
						if transport == "subprocess" {
							mode = "scenario-runner"
						}
						depMode := manifestDependencyMode(root, caller, target)
						edges = append(edges, Edge{ID: boundaryID(rel, lineNo+1, loc[0]+1), Caller: caller, Target: target, TargetKind: "scenario", AddressingMode: mode, Contract: "unknown", Schema: "unknown", Transport: transport, Authentication: "unknown", Dependency: dep, DependencyMode: depMode, ManifestDependencyMode: depMode, RecoveryPolicy: "unknown", Disposition: "unreviewed"})
						foundTarget = true
						break
					}
					if foundTarget {
						break
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(edges, func(i, j int) bool { return edges[i].ID < edges[j].ID })
	return edges, nil
}

func pythonScenarioCommandTarget(args []string) (target, kind string, ok bool) {
	if len(args) == 0 {
		return "", "", false
	}
	values := pythonString.FindAllStringSubmatch(args[0], -1)
	if len(values) < 3 || !oneOf(pythonStringValue(values[0]), "vrooli", "vrooli.exe") || pythonStringValue(values[1]) != "scenario" || !oneOf(pythonStringValue(values[2]), "run", "start", "invoke", "call", "port") {
		return "", "", false
	}
	if len(values) < 4 {
		return "unknown", "dynamic", true
	}
	target = pythonStringValue(values[3])
	if !validScenarioSlug(target) {
		return "unknown", "dynamic", true
	}
	return target, "scenario", true
}

func pythonResolverTarget(root, call string) (string, bool) {
	known := map[string]bool{}
	for _, slug := range scenarioNames(root) {
		known[slug] = true
	}
	args := pythonCallArguments(call)
	for _, arg := range args {
		name, value, hasName := strings.Cut(arg, "=")
		if !hasName {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "scenario", "scenario_slug", "target", "target_scenario", "slug":
			if m := pythonString.FindStringSubmatch(strings.TrimSpace(value)); len(m) > 0 {
				candidate := pythonStringValue(m)
				if known[candidate] {
					return candidate, true
				}
			}
		}
	}
	for _, arg := range args {
		if strings.Contains(arg, "=") {
			continue
		}
		if m := pythonString.FindStringSubmatch(strings.TrimSpace(arg)); len(m) > 0 {
			candidate := pythonStringValue(m)
			if known[candidate] {
				return candidate, true
			}
		}
	}
	return "unknown", false
}

func pythonCallArguments(call string) []string {
	call = pythonWithoutComments(call)
	open := strings.IndexByte(call, '(')
	if open < 0 {
		return nil
	}
	start, depth := open+1, 0
	var quote byte
	triple, escaped := false, false
	var args []string
	for at := open + 1; at < len(call); at++ {
		r := call[at]
		if escaped {
			escaped = false
			continue
		}
		if quote != 0 {
			if triple {
				if r == '\\' {
					escaped = true
					continue
				}
				if at+2 < len(call) && r == quote && call[at+1] == quote && call[at+2] == quote {
					quote, triple = 0, false
					at += 2
				}
				continue
			}
			if r == '\\' {
				escaped = true
			} else if r == quote {
				quote = 0
			}
			continue
		}
		if r == '\'' || r == '"' {
			quote = r
			if at+2 < len(call) && call[at+1] == r && call[at+2] == r {
				triple = true
				at += 2
			}
			continue
		}
		switch r {
		case '(', '[', '{':
			depth++
		case ')':
			if depth == 0 {
				if strings.TrimSpace(call[start:at]) != "" {
					args = append(args, strings.TrimSpace(call[start:at]))
				}
				return args
			}
			depth--
		case ']', '}':
			depth--
		case ',':
			if depth == 0 {
				args = append(args, strings.TrimSpace(call[start:at]))
				start = at + 1
			}
		}
	}
	return args
}

func pythonWithoutComments(source string) string {
	characters := []byte(source)
	var quote byte
	triple, escaped, comment := false, false, false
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
			if triple {
				if escaped {
					escaped = false
					continue
				}
				if current == '\\' {
					escaped = true
					continue
				}
				if index+2 < len(characters) && characters[index] == quote && characters[index+1] == quote && characters[index+2] == quote {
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
			quote = current
			if index+2 < len(characters) && characters[index+1] == current && characters[index+2] == current {
				triple = true
				index += 2
			}
		}
	}
	return string(characters)
}

func pythonStringValue(groups []string) string {
	if len(groups) > 1 && groups[1] != "" {
		return groups[1]
	}
	if len(groups) > 2 {
		return groups[2]
	}
	return ""
}
