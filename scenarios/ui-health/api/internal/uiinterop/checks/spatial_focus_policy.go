package checks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	spatialOptOutPattern = regexp.MustCompile(`(?m)^\s*//\s*spatial-nav:\s*disabled\s*$`)
)

// activeSpatialNavEntry returns whether the selected UI main entry imports and
// invokes iframe-bridge spatial navigation. It deliberately does not count
// comments, strings, similarly named local helpers, or imports without a call.
func activeSpatialNavEntry(scenarioRoot string) (bool, string) {
	content, relPath, _, err := findMainEntry(scenarioRoot)
	if err != nil {
		return false, ""
	}
	code := stripJSCommentsAndStrings(content)
	cleanImports := stripJSComments(content)
	aliases := spatialNavImportAliases(cleanImports)
	if len(aliases) == 0 || !packageDeclaresIframeBridge(scenarioRoot) {
		return false, relPath
	}
	for _, alias := range aliases {
		call := regexp.MustCompile(`\b` + regexp.QuoteMeta(alias) + `\s*\(`)
		if call.MatchString(code) {
			return true, relPath
		}
	}
	return false, relPath
}

func spatialNavImportAliases(source string) []string {
	staticImport := regexp.MustCompile(`(?m)import\s*\{([^}]*)\}\s*from\s*['"]@vrooli/iframe-bridge(?:/spatial)?['"]`)
	dynamicImport := regexp.MustCompile(`(?s)import\s*\(\s*['"]@vrooli/iframe-bridge(?:/spatial)?['"]\s*\)\s*\.then\s*\(\s*\(\s*\{([^}]*)\}\s*\)\s*=>`)
	var aliases []string
	for _, match := range staticImport.FindAllStringSubmatch(source, -1) {
		aliases = append(aliases, namedExportAliases(match[1])...)
	}
	for _, match := range dynamicImport.FindAllStringSubmatch(source, -1) {
		aliases = append(aliases, namedExportAliases(match[1])...)
	}
	return aliases
}

func namedExportAliases(list string) []string {
	var aliases []string
	for _, item := range strings.Split(list, ",") {
		fields := strings.Fields(strings.TrimSpace(item))
		if len(fields) == 0 || fields[0] != "initSpatialNav" {
			continue
		}
		alias := fields[0]
		if len(fields) == 3 && fields[1] == "as" {
			alias = fields[2]
		}
		aliases = append(aliases, alias)
	}
	return aliases
}

func activeSpatialFocusPolicy(scenarioRoot string) bool {
	active, relPath := activeSpatialNavEntry(scenarioRoot)
	if !active {
		return false
	}
	content, err := os.ReadFile(filepath.Join(scenarioRoot, filepath.FromSlash(relPath)))
	if err != nil {
		return false
	}
	code := stripJSCommentsAndStrings(string(content))
	styleOverride := regexp.MustCompile(`\binjectDefaultFocusStyle\s*:\s*false\b`)
	return !styleOverride.MatchString(code)
}

func hasSpatialNavOptOut(content string) bool {
	return spatialOptOutPattern.MatchString(content)
}

func packageDeclaresIframeBridge(scenarioRoot string) bool {
	data, err := os.ReadFile(filepath.Join(scenarioRoot, "ui", "package.json"))
	if err != nil {
		return false
	}
	var pkg struct {
		Dependencies    map[string]json.RawMessage `json:"dependencies"`
		DevDependencies map[string]json.RawMessage `json:"devDependencies"`
	}
	if json.Unmarshal(data, &pkg) != nil {
		return false
	}
	_, dependency := pkg.Dependencies["@vrooli/iframe-bridge"]
	_, devDependency := pkg.DevDependencies["@vrooli/iframe-bridge"]
	return dependency || devDependency
}

// stripJSComments preserves string literals so import parsing can still read
// the module path. It handles quoted strings and template literals so URL
// slashes inside strings are not mistaken for comments.
func stripJSComments(source string) string {
	var out strings.Builder
	out.Grow(len(source))
	var quote byte
	escaped := false
	for i := 0; i < len(source); i++ {
		ch := source[i]
		if quote != 0 {
			out.WriteByte(ch)
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			quote = ch
			out.WriteByte(ch)
			continue
		}
		if ch == '/' && i+1 < len(source) && source[i+1] == '/' {
			for i < len(source) && source[i] != '\n' {
				i++
			}
			if i < len(source) {
				out.WriteByte('\n')
			}
			continue
		}
		if ch == '/' && i+1 < len(source) && source[i+1] == '*' {
			i += 2
			for i+1 < len(source) && !(source[i] == '*' && source[i+1] == '/') {
				if source[i] == '\n' {
					out.WriteByte('\n')
				}
				i++
			}
			i++
			continue
		}
		out.WriteByte(ch)
	}
	return out.String()
}

func stripJSCommentsAndStrings(source string) string {
	withoutComments := stripJSComments(source)
	var out strings.Builder
	out.Grow(len(withoutComments))
	var quote byte
	escaped := false
	for i := 0; i < len(withoutComments); i++ {
		ch := withoutComments[i]
		if quote != 0 {
			if ch == '\n' {
				out.WriteByte('\n')
			} else {
				out.WriteByte(' ')
			}
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			quote = ch
			out.WriteByte(' ')
			continue
		}
		out.WriteByte(ch)
	}
	return out.String()
}
