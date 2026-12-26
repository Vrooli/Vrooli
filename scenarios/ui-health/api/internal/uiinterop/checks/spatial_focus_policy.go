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
	content, _, _, err := findMainEntry(scenarioRoot)
	if err != nil {
		return false, ""
	}
	return spatialNavCall(scenarioRoot, content)
}

func spatialNavCall(scenarioRoot, content string) (bool, string) {
	imports, code := jsEntryViews(content)
	aliases := importAliases(imports, code, "initSpatialNav", spatialStatic, spatialDeferred)
	if len(aliases) == 0 || !packageDeclaresIframeBridge(scenarioRoot) {
		return false, ""
	}
	for _, alias := range aliases {
		call := regexp.MustCompile(`\b` + regexp.QuoteMeta(alias) + `\s*\(`)
		if call.MatchString(code) {
			return true, code
		}
	}
	return false, ""
}

var (
	spatialStatic   = regexp.MustCompile(`(?m)\bimport\s*\{([^}]*)\}\s*from\s*['"]@vrooli/iframe-bridge(?:/spatial)?['"]`)
	spatialDeferred = regexp.MustCompile(`(?s)\bimport\s*\(\s*['"]@vrooli/iframe-bridge(?:/spatial)?['"]\s*\)\s*\.then\s*\(\s*\(\s*\{([^}]*)\}\s*\)\s*=>`)
)

// Match module paths in the source but require the import keyword to be code.
// Both views preserve byte offsets, including across non-ASCII literals.
func importAliases(imports, code, name string, patterns ...*regexp.Regexp) []string {
	var aliases []string
	for _, pattern := range patterns {
		for _, match := range pattern.FindAllStringSubmatchIndex(imports, -1) {
			if !strings.HasPrefix(code[match[0]:], "import") {
				continue
			}
			for _, item := range strings.Split(imports[match[2]:match[3]], ",") {
				fields := strings.Fields(item)
				if len(fields) == 1 && fields[0] == name {
					aliases = append(aliases, name)
				} else if len(fields) == 3 && fields[0] == name && fields[1] == "as" {
					aliases = append(aliases, fields[2])
				}
			}
		}
	}
	return aliases
}

func activeSpatialFocusPolicy(scenarioRoot string) bool {
	active, code := activeSpatialNavEntry(scenarioRoot)
	if !active {
		return false
	}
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

// jsEntryViews hides comments in both views and literals only in the code view.
func jsEntryViews(source string) (string, string) {
	imports, code := []byte(source), []byte(source)
	for i := 0; i < len(source); {
		start := i
		comment := false
		switch ch := source[i]; {
		case ch == '\'' || ch == '"' || ch == '`':
			i++
			for i < len(source) {
				i++
				if source[i-1] == ch {
					break
				}
				if source[i-1] == '\\' && i < len(source) {
					i++
				}
			}
		case strings.HasPrefix(source[i:], "//"):
			comment = true
			for i < len(source) && source[i] != '\n' {
				i++
			}
		case strings.HasPrefix(source[i:], "/*"):
			comment = true
			end := strings.Index(source[i+2:], "*/")
			if end < 0 {
				i = len(source)
			} else {
				i += end + 4
			}
		default:
			i++
			continue
		}
		for j := start; j < i; j++ {
			if source[j] != '\n' {
				code[j] = ' '
				if comment {
					imports[j] = ' '
				}
			}
		}
	}
	return string(imports), string(code)
}
