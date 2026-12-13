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
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			report.Warnings = append(report.Warnings, "Claude Code user MCP config unavailable or invalid")
		}
	} else if servers, ok := userRoot["mcpServers"]; ok {
		// User scope is the lowest-precedence Claude Code config source.
		addClaudeServers(byID, servers, catalog, nil)
	}

	projectPath := filepath.Join(cwd, ".mcp.json")
	projectRoot, err := readMCPConfigObject(projectPath, false)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			report.Warnings = append(report.Warnings, "Claude Code project MCP config unavailable or invalid")
		}
	} else if servers, ok := projectRoot["mcpServers"]; ok {
		// Project-scope server approval/disable lists live in the user's
		// project record. Unlisted servers remain unknown (often pending trust).
		projects, _ := userRoot["projects"].(map[string]any)
		project, _ := projects[cwd].(map[string]any)
		disabled := stringSet(project["disabledMcpjsonServers"])
		enabled := stringSet(project["enabledMcpjsonServers"])
		addClaudeServers(byID, servers, catalog, func(id string) *bool {
			if disabled[id] && enabled[id] {
				return nil
			}
			if disabled[id] {
				return boolPointer(false)
			}
			if enabled[id] {
				return boolPointer(true)
			}
			return nil
		})
	}

	// Local scope is project-specific user state and has the highest precedence.
	projects, _ := userRoot["projects"].(map[string]any)
	project, _ := projects[cwd].(map[string]any)
	if servers, ok := project["mcpServers"]; ok {
		disabled := stringSet(project["disabledMcpServers"])
		enabled := stringSet(project["enabledMcpServers"])
		addClaudeServers(byID, servers, catalog, func(id string) *bool {
			if disabled[id] && enabled[id] {
				return nil
			}
			if disabled[id] {
				return boolPointer(false)
			}
			if enabled[id] {
				return boolPointer(true)
			}
			return nil
		})
	}
	for _, entry := range byID {
		report.Entries = append(report.Entries, entry)
	}
	slices.SortFunc(report.Entries, compareHarnessMCPEntries)
	return report
}

// discoverOpenCodeMCP reads the documented JSON/JSONC config layers for the
// current directory. Unknown managed preferences and unsupported file formats
// are intentionally not guessed or evaluated.
func discoverOpenCodeMCP(home, xdgConfigHome, cwd string, catalog mcpcatalog.Catalog) harnessMCPDiscovery {
	var report harnessMCPDiscovery
	paths := []string{}
	ambiguousPaths := map[string]bool{}
	if xdgConfigHome == "" {
		xdgConfigHome = filepath.Join(home, ".config")
	}
	paths = appendOpenCodeConfigPair(paths, ambiguousPaths, filepath.Join(xdgConfigHome, "opencode"))
	var ancestors []string
	for dir := cwd; ; dir = filepath.Dir(dir) {
		ancestors = append(ancestors, dir)
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
	}
	// OpenCode merges every direct config from farthest to nearest, then the
	// .opencode configs in that same order.
	for i := len(ancestors) - 1; i >= 0; i-- {
		paths = appendOpenCodeConfigPair(paths, ambiguousPaths, ancestors[i])
	}
	for i := len(ancestors) - 1; i >= 0; i-- {
		paths = appendOpenCodeConfigPair(paths, ambiguousPaths, filepath.Join(ancestors[i], ".opencode"))
	}
	if systemDir := openCodeSystemConfigDir(); systemDir != "" {
		paths = appendOpenCodeConfigPair(paths, ambiguousPaths, systemDir)
	}

	byID := map[string]opencodeRawServer{}
	configUncertain := false
	for _, path := range paths {
		root, err := readMCPConfigObject(path, true)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				report.Warnings = append(report.Warnings, "OpenCode MCP config unavailable or invalid")
				configUncertain = true
			}
			continue
		}
		mcp, ok := root["mcp"].(map[string]any)
		if !ok {
			continue
		}
		servers, ok := mcp["servers"].(map[string]any)
		if !ok {
			// V1 placed named server entries directly under mcp. The current
			// documented V2 schema uses mcp.servers; don't infer old formats.
			if len(mcp) > 0 {
				report.Warnings = append(report.Warnings, "OpenCode MCP config uses an unsupported legacy shape")
				configUncertain = true
			}
			continue
		}
		for id, value := range servers {
			server, ok := value.(map[string]any)
			if !ok {
				byID[id] = opencodeRawServer{raw: map[string]any{}, unknown: ambiguousPaths[path]}
				continue
			}
			byID[id] = opencodeRawServer{raw: server, unknown: ambiguousPaths[path]}
		}
	}

	for id, raw := range byID {
		entry := harnessMCPDiscoveryEntry{Harness: "opencode", ID: id}
		if !configUncertain {
			if disabled, ok := raw.raw["disabled"].(bool); ok {
				entry.Enabled = boolPointer(!disabled)
			} else if _, exists := raw.raw["disabled"]; !exists && len(raw.raw) > 0 {
				entry.Enabled = boolPointer(true) // OpenCode documents false as the default for disabled.
			}
		}
		server, managed := catalog.Lookup(id)
		entry.CatalogMatch = boolPointer(managed)
		if managed {
			entry.CatalogEligible = boolPointer(server.Enabled)
			if !configUncertain {
				if drift, known := compareOpenCodeServer(raw.raw, server); known && !raw.unknown {
					entry.Drift = boolPointer(drift)
				}
			}
		}
		report.Entries = append(report.Entries, entry)
	}
	slices.SortFunc(report.Entries, compareHarnessMCPEntries)
	return report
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
	for key := range fields {
		switch key {
		case "type", "command", "args", "env", "url", "headers":
		default:
			return false, false
		}
	}
	if configuredType, exists := fields["type"]; exists {
		if _, ok := configuredType.(string); !ok {
			return false, false
		}
	}
	if server.Transport == "stdio" {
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
	if server.Transport == "http" {
		typ, _ := fields["type"].(string)
		url, urlOK := fields["url"].(string)
		headers, headersOK := stringMap(fields["headers"])
		if (typ != "http" && typ != "streamable-http" && typ != "") || !urlOK || !headersOK {
			return false, false
		}
		return url != server.URL || !equalStringMaps(headers, server.Headers), true
	}
	return false, false
}

func compareOpenCodeServer(fields map[string]any, server mcpcatalog.Server) (bool, bool) {
	for key := range fields {
		switch key {
		case "type", "command", "environment", "url", "headers", "disabled":
		default:
			return false, false
		}
	}
	if disabled, exists := fields["disabled"]; exists {
		if _, ok := disabled.(bool); !ok {
			return false, false
		}
	}
	typ, _ := fields["type"].(string)
	if server.Transport == "stdio" {
		command, ok := stringSlice(fields["command"])
		env, envOK := stringMap(fields["environment"])
		if typ != "local" || !ok || !envOK || len(command) == 0 {
			return false, false
		}
		return command[0] != server.Command || !slices.Equal(command[1:], server.Args) || !equalStringMaps(env, server.Env), true
	}
	if server.Transport == "http" {
		url, ok := fields["url"].(string)
		headers, headersOK := stringMap(fields["headers"])
		if typ != "remote" || !ok || !headersOK {
			return false, false
		}
		return url != server.URL || !equalStringMaps(headers, server.Headers), true
	}
	return false, false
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
	inString, escaped := false, false
	for i := 0; i < len(input); i++ {
		c := input[i]
		if inString {
			out.WriteByte(c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			out.WriteByte(c)
			continue
		}
		if c == '/' && i+1 < len(input) {
			switch input[i+1] {
			case '/':
				i += 2
				for i < len(input) && input[i] != '\n' && input[i] != '\r' {
					i++
				}
				i--
				continue
			case '*':
				i += 2
				closed := false
				for i+1 < len(input) {
					if input[i] == '*' && input[i+1] == '/' {
						i++
						closed = true
						break
					}
					i++
				}
				if !closed {
					return nil, errors.New("unterminated JSONC comment")
				}
				continue
			}
		}
		if c == ',' {
			j := i + 1
			for j < len(input) && (input[j] == ' ' || input[j] == '\n' || input[j] == '\r' || input[j] == '\t') {
				j++
			}
			if j < len(input) && (input[j] == '}' || input[j] == ']') {
				continue
			}
		}
		out.WriteByte(c)
	}
	if inString {
		return nil, errors.New("unterminated JSONC string")
	}
	return removeJSONCTrailingCommas(out.Bytes()), nil
}

func removeJSONCTrailingCommas(input []byte) []byte {
	var out bytes.Buffer
	out.Grow(len(input))
	inString, escaped := false, false
	for i := 0; i < len(input); i++ {
		c := input[i]
		if inString {
			out.WriteByte(c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			out.WriteByte(c)
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(input) && (input[j] == ' ' || input[j] == '\n' || input[j] == '\r' || input[j] == '\t') {
				j++
			}
			if j < len(input) && (input[j] == '}' || input[j] == ']') {
				continue
			}
		}
		out.WriteByte(c)
	}
	return out.Bytes()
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
