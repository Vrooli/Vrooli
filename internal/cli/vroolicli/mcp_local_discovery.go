package vroolicli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/vrooli/cli-core/mcpcatalog"
)

const maxHarnessMCPConfigBytes = 1 << 20

// harnessMCPDiscoveryEntry contains inventory metadata only. A nil status means
// the config does not provide enough information to determine that status.
// Config values are used only in-process for comparison and are never retained.
type harnessMCPDiscoveryEntry struct {
	Harness         string `json:"harness"`
	ID              string `json:"id"`
	Enabled         *bool  `json:"enabled"`
	CatalogMatch    *bool  `json:"catalog_match"`
	CatalogEligible *bool  `json:"catalog_eligible"`
	Drift           *bool  `json:"drift"`
}

type harnessMCPDiscovery struct {
	Entries  []harnessMCPDiscoveryEntry
	Warnings []string
}

// discoverClaudeMCP reads Claude Code's user config and the current directory's
// project config. Claude Code's per-project enablement lists describe approval
// and explicit disable choices; absence from those lists does not prove that a
// server is active, so enabled remains unknown in that case.
func discoverClaudeMCP(home, cwd string, catalog mcpcatalog.Catalog) harnessMCPDiscovery {
	var report harnessMCPDiscovery
	byID := map[string]harnessMCPDiscoveryEntry{}
	userPath := filepath.Join(home, ".claude.json")
	userRoot, err := readMCPConfigObject(userPath, false)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		report.Warnings = append(report.Warnings, "Claude Code user MCP config unavailable or invalid")
	}
	if servers, ok := userRoot["mcpServers"]; err == nil && ok {
		// User scope is the lowest-precedence Claude Code config source.
		addClaudeServers(byID, servers, catalog, nil)
	}

	projectPath := filepath.Join(cwd, ".mcp.json")
	projectRoot, err := readMCPConfigObject(projectPath, false)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		report.Warnings = append(report.Warnings, "Claude Code project MCP config unavailable or invalid")
	}
	project := claudeProject(userRoot, cwd)
	if servers, ok := projectRoot["mcpServers"]; err == nil && ok {
		// Project-scope server approval/disable lists live in the user's
		// project record. Unlisted servers remain unknown (often pending trust).
		addClaudeServers(byID, servers, catalog, claudeEnabledLookup(project, "disabledMcpjsonServers", "enabledMcpjsonServers"))
	}

	// Local scope is project-specific user state and has the highest precedence.
	if servers, ok := project["mcpServers"]; ok {
		addClaudeServers(byID, servers, catalog, claudeEnabledLookup(project, "disabledMcpServers", "enabledMcpServers"))
	}
	report.Entries = sortedClaudeEntries(byID)
	return report
}

func claudeProject(userRoot map[string]any, cwd string) map[string]any {
	projects, _ := userRoot["projects"].(map[string]any)
	project, _ := projects[cwd].(map[string]any)
	return project
}

func claudeEnabledLookup(project map[string]any, disabledKey, enabledKey string) func(string) *bool {
	disabled := stringSet(project[disabledKey])
	enabled := stringSet(project[enabledKey])
	return func(id string) *bool {
		if disabled[id] == enabled[id] { // both selected or neither selected
			return nil
		}
		return boolPointer(enabled[id])
	}
}

func sortedClaudeEntries(byID map[string]harnessMCPDiscoveryEntry) []harnessMCPDiscoveryEntry {
	entries := make([]harnessMCPDiscoveryEntry, 0, len(byID))
	for _, entry := range byID {
		entries = append(entries, entry)
	}
	slices.SortFunc(entries, compareHarnessMCPEntries)
	return entries
}

// discoverOpenCodeMCP reads the documented JSON/JSONC config layers for the
// current directory. Unknown managed preferences and unsupported file formats
// are intentionally not guessed or evaluated.
func discoverOpenCodeMCP(home, xdgConfigHome, cwd string, catalog mcpcatalog.Catalog) harnessMCPDiscovery {
	var report harnessMCPDiscovery
	paths, ambiguousPaths := openCodeConfigPaths(home, xdgConfigHome, cwd)
	byID, uncertain, warnings := readOpenCodeServers(paths, ambiguousPaths)
	report.Warnings = append(report.Warnings, warnings...)
	report.Entries = buildOpenCodeEntries(byID, uncertain, catalog)
	slices.SortFunc(report.Entries, compareHarnessMCPEntries)
	return report
}

func openCodeConfigPaths(home, xdgConfigHome, cwd string) ([]string, map[string]bool) {
	if xdgConfigHome == "" {
		xdgConfigHome = filepath.Join(home, ".config")
	}
	paths, ambiguous := []string{}, map[string]bool{}
	paths = appendOpenCodeConfigPair(paths, ambiguous, filepath.Join(xdgConfigHome, "opencode"))
	ancestors := directoryAncestors(cwd)
	// OpenCode merges direct configs, then .opencode configs, farthest first.
	for i := len(ancestors) - 1; i >= 0; i-- {
		paths = appendOpenCodeConfigPair(paths, ambiguous, ancestors[i])
	}
	for i := len(ancestors) - 1; i >= 0; i-- {
		paths = appendOpenCodeConfigPair(paths, ambiguous, filepath.Join(ancestors[i], ".opencode"))
	}
	if systemDir := openCodeSystemConfigDir(); systemDir != "" {
		paths = appendOpenCodeConfigPair(paths, ambiguous, systemDir)
	}
	return paths, ambiguous
}

func directoryAncestors(dir string) []string {
	var ancestors []string
	for {
		ancestors = append(ancestors, dir)
		parent := filepath.Dir(dir)
		if parent == dir {
			return ancestors
		}
		dir = parent
	}
}

func readOpenCodeServers(paths []string, ambiguous map[string]bool) (map[string]opencodeRawServer, bool, []string) {
	byID := map[string]opencodeRawServer{}
	uncertain := false
	warnings := []string{}
	for _, path := range paths {
		root, err := readMCPConfigObject(path, true)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				warnings = append(warnings, "OpenCode MCP config unavailable or invalid")
				uncertain = true
			}
			continue
		}
		servers, recognized := openCodeServers(root)
		if !recognized {
			if mcp, ok := root["mcp"].(map[string]any); ok && len(mcp) > 0 {
				warnings = append(warnings, "OpenCode MCP config uses an unsupported legacy shape")
				uncertain = true
			}
			continue
		}
		for id, value := range servers {
			server, ok := value.(map[string]any)
			if !ok {
				server = map[string]any{}
			}
			byID[id] = opencodeRawServer{raw: server, unknown: ambiguous[path]}
		}
	}
	return byID, uncertain, warnings
}

func openCodeServers(root map[string]any) (map[string]any, bool) {
	mcp, ok := root["mcp"].(map[string]any)
	if !ok {
		return nil, false
	}
	servers, ok := mcp["servers"].(map[string]any)
	return servers, ok
}

func buildOpenCodeEntries(byID map[string]opencodeRawServer, uncertain bool, catalog mcpcatalog.Catalog) []harnessMCPDiscoveryEntry {
	entries := make([]harnessMCPDiscoveryEntry, 0, len(byID))
	for id, raw := range byID {
		entry := harnessMCPDiscoveryEntry{Harness: "opencode", ID: id}
		if !uncertain {
			entry.Enabled = openCodeEnabled(raw.raw)
		}
		server, managed := catalog.Lookup(id)
		entry.CatalogMatch = boolPointer(managed)
		if managed {
			entry.CatalogEligible = boolPointer(server.Enabled)
			if !uncertain && !raw.unknown {
				if drift, known := compareOpenCodeServer(raw.raw, server); known {
					entry.Drift = boolPointer(drift)
				}
			}
		}
		entries = append(entries, entry)
	}
	return entries
}

func openCodeEnabled(fields map[string]any) *bool {
	if disabled, ok := fields["disabled"].(bool); ok {
		return boolPointer(!disabled)
	}
	if _, exists := fields["disabled"]; !exists && len(fields) > 0 {
		return boolPointer(true)
	}
	return nil
}

type opencodeRawServer struct {
	raw     map[string]any
	unknown bool
}

func appendOpenCodeConfigPair(paths []string, ambiguous map[string]bool, directory string) []string {
	jsonPath := filepath.Join(directory, "opencode.json")
	jsoncPath := filepath.Join(directory, "opencode.jsonc")
	_, jsonErr := os.Stat(jsonPath)
	_, jsoncErr := os.Stat(jsoncPath)
	if jsonErr == nil && jsoncErr == nil {
		// The docs support either extension but do not define a precedence when
		// both exist at one layer. Parse for names and leave comparison unknown.
		ambiguous[jsonPath] = true
		ambiguous[jsoncPath] = true
	}
	return append(paths, jsonPath, jsoncPath)
}

func addClaudeServers(dst map[string]harnessMCPDiscoveryEntry, value any, catalog mcpcatalog.Catalog, enabled func(string) *bool) {
	servers, ok := value.(map[string]any)
	if !ok {
		return
	}
	for id, raw := range servers {
		entry := harnessMCPDiscoveryEntry{Harness: "claude", ID: id}
		if enabled != nil {
			entry.Enabled = enabled(id)
		}
		server, managed := catalog.Lookup(id)
		entry.CatalogMatch = boolPointer(managed)
		if managed {
			entry.CatalogEligible = boolPointer(server.Enabled)
			if fields, ok := raw.(map[string]any); ok {
				if drift, known := compareClaudeServer(fields, server); known {
					entry.Drift = boolPointer(drift)
				}
			}
		}
		dst[id] = entry
	}
}

func compareClaudeServer(fields map[string]any, server mcpcatalog.Server) (bool, bool) {
	if !onlyKnownFields(fields, "type", "command", "args", "env", "url", "headers") || !optionalStringField(fields, "type") {
		return false, false
	}
	if server.Transport == "stdio" {
		return compareClaudeStdio(fields, server)
	}
	if server.Transport == "http" {
		return compareClaudeHTTP(fields, server)
	}
	return false, false
}

func compareClaudeStdio(fields map[string]any, server mcpcatalog.Server) (bool, bool) {
	typ, _ := fields["type"].(string)
	if typ != "" && typ != "stdio" {
		return true, true
	}
	command, commandOK := fields["command"].(string)
	args, argsOK := stringSlice(fields["args"])
	env, envOK := stringMap(fields["env"])
	if !commandOK || !argsOK || !envOK {
		return false, false
	}
	return command != server.Command || !slices.Equal(args, server.Args) || !equalStringMaps(env, server.Env), true
}

func compareClaudeHTTP(fields map[string]any, server mcpcatalog.Server) (bool, bool) {
	typ, _ := fields["type"].(string)
	url, urlOK := fields["url"].(string)
	headers, headersOK := stringMap(fields["headers"])
	if (typ != "http" && typ != "streamable-http" && typ != "") || !urlOK || !headersOK {
		return false, false
	}
	return url != server.URL || !equalStringMaps(headers, server.Headers), true
}

func compareOpenCodeServer(fields map[string]any, server mcpcatalog.Server) (bool, bool) {
	if !onlyKnownFields(fields, "type", "command", "environment", "url", "headers", "disabled") || !optionalBoolField(fields, "disabled") {
		return false, false
	}
	typ, _ := fields["type"].(string)
	if server.Transport == "stdio" {
		return compareOpenCodeStdio(fields, typ, server)
	}
	if server.Transport == "http" {
		return compareOpenCodeHTTP(fields, typ, server)
	}
	return false, false
}

func compareOpenCodeStdio(fields map[string]any, typ string, server mcpcatalog.Server) (bool, bool) {
	command, ok := stringSlice(fields["command"])
	env, envOK := stringMap(fields["environment"])
	if typ != "local" || !ok || !envOK || len(command) == 0 {
		return false, false
	}
	return command[0] != server.Command || !slices.Equal(command[1:], server.Args) || !equalStringMaps(env, server.Env), true
}

func compareOpenCodeHTTP(fields map[string]any, typ string, server mcpcatalog.Server) (bool, bool) {
	url, ok := fields["url"].(string)
	headers, headersOK := stringMap(fields["headers"])
	if typ != "remote" || !ok || !headersOK {
		return false, false
	}
	return url != server.URL || !equalStringMaps(headers, server.Headers), true
}

func onlyKnownFields(fields map[string]any, allowed ...string) bool {
	known := make(map[string]struct{}, len(allowed))
	for _, key := range allowed {
		known[key] = struct{}{}
	}
	for key := range fields {
		if _, ok := known[key]; !ok {
			return false
		}
	}
	return true
}

func optionalStringField(fields map[string]any, key string) bool {
	value, exists := fields[key]
	if !exists {
		return true
	}
	_, ok := value.(string)
	return ok
}

func optionalBoolField(fields map[string]any, key string) bool {
	value, exists := fields[key]
	if !exists {
		return true
	}
	_, ok := value.(bool)
	return ok
}

func readMCPConfigObject(path string, jsonc bool) (map[string]any, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > maxHarnessMCPConfigBytes {
		return nil, errors.New("config exceeds size limit")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxHarnessMCPConfigBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxHarnessMCPConfigBytes {
		return nil, errors.New("config exceeds size limit")
	}
	if jsonc {
		data, err = normalizeJSONC(data)
		if err != nil {
			return nil, err
		}
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil || root == nil {
		return nil, errors.New("invalid config format")
	}
	return root, nil
}

// normalizeJSONC removes comments and trailing commas without changing quoted
// strings. It supports the JSONC features documented by OpenCode, not JSON5.
func normalizeJSONC(input []byte) ([]byte, error) {
	var out bytes.Buffer
	out.Grow(len(input))
	state := jsoncScanState{}
	for index := 0; index < len(input); index++ {
		c := input[index]
		next, err := scanJSONCByte(input, index, c, &state, &out)
		if err != nil {
			return nil, err
		}
		index = next
	}
	if state.inString {
		return nil, errors.New("unterminated JSONC string")
	}
	return out.Bytes(), nil
}

func scanJSONCByte(input []byte, index int, c byte, state *jsoncScanState, out *bytes.Buffer) (int, error) {
	if state.inString {
		out.WriteByte(c)
		state.consumeStringByte(c)
		return index, nil
	}
	if c == '"' {
		state.inString = true
		out.WriteByte(c)
		return index, nil
	}
	if c == '/' && index+1 < len(input) {
		next, consumed, err := consumeJSONCComment(input, index+1)
		if err != nil {
			return index, err
		}
		if consumed {
			return next, nil
		}
	}
	if c == ',' && isJSONCTrailingComma(input, index) {
		return index, nil
	}
	out.WriteByte(c)
	return index, nil
}

type jsoncScanState struct {
	inString bool
	escaped  bool
}

func (state *jsoncScanState) consumeStringByte(c byte) {
	if state.escaped {
		state.escaped = false
	} else if c == '\\' {
		state.escaped = true
	} else if c == '"' {
		state.inString = false
	}
}

func consumeJSONCComment(input []byte, markerIndex int) (int, bool, error) {
	switch input[markerIndex] {
	case '/':
		index := markerIndex + 1
		for index < len(input) && input[index] != '\n' && input[index] != '\r' {
			index++
		}
		return index - 1, true, nil
	case '*':
		for index := markerIndex + 1; index+1 < len(input); index++ {
			if input[index] == '*' && input[index+1] == '/' {
				return index + 1, true, nil
			}
		}
		return 0, false, errors.New("unterminated JSONC comment")
	default:
		return 0, false, nil
	}
}

func isJSONCTrailingComma(input []byte, commaIndex int) bool {
	index := commaIndex + 1
	for index < len(input) {
		if isJSONCWhitespace(input[index]) {
			index++
			continue
		}
		if input[index] == '/' && index+1 < len(input) {
			next, consumed, err := consumeJSONCComment(input, index+1)
			if err == nil && consumed {
				index = next + 1
				continue
			}
		}
		break
	}
	return index < len(input) && (input[index] == '}' || input[index] == ']')
}

func isJSONCWhitespace(c byte) bool {
	return c == ' ' || c == '\n' || c == '\r' || c == '\t'
}

func stringSet(value any) map[string]bool {
	result := map[string]bool{}
	values, _ := value.([]any)
	for _, item := range values {
		if name, ok := item.(string); ok {
			result[name] = true
		}
	}
	return result
}

func stringSlice(value any) ([]string, bool) {
	if value == nil {
		return nil, true
	}
	values, ok := value.([]any)
	if !ok {
		return nil, false
	}
	result := make([]string, 0, len(values))
	for _, value := range values {
		item, ok := value.(string)
		if !ok {
			return nil, false
		}
		result = append(result, item)
	}
	return result, true
}

func stringMap(value any) (map[string]string, bool) {
	if value == nil {
		return map[string]string{}, true
	}
	values, ok := value.(map[string]any)
	if !ok {
		return nil, false
	}
	result := make(map[string]string, len(values))
	for key, value := range values {
		item, ok := value.(string)
		if !ok {
			return nil, false
		}
		result[key] = item
	}
	return result, true
}

func equalStringMaps(left, right map[string]string) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		if right[key] != value {
			return false
		}
	}
	return true
}

func boolPointer(value bool) *bool { return &value }

func compareHarnessMCPEntries(left, right harnessMCPDiscoveryEntry) int {
	if left.Harness != right.Harness {
		return strings.Compare(left.Harness, right.Harness)
	}
	return strings.Compare(left.ID, right.ID)
}

func openCodeSystemConfigDir() string {
	switch runtime.GOOS {
	case "linux":
		return "/etc/opencode"
	case "darwin":
		return filepath.Join(string(filepath.Separator), "Library", "Application Support", "opencode")
	case "windows":
		if programData := os.Getenv("ProgramData"); programData != "" {
			return filepath.Join(programData, "opencode")
		}
	}
	return ""
}
