package checks

import (
	"bufio"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/net/html"

	"ui-health/internal/uiinterop"
)

func provenanceField(source, key string) string {
	re := regexp.MustCompile(regexp.QuoteMeta(key) + `\s+([^\n\r*]+)`)
	match := re.FindStringSubmatch(source)
	if len(match) < 2 {
		return ""
	}
	return strings.TrimSpace(match[1])
}

func findRepoRoot(start string) string {
	for dir := start; ; dir = filepath.Dir(dir) {
		for _, marker := range []string{"go.work", ".git"} {
			if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
				return dir
			}
		}
		next := filepath.Dir(dir)
		if next == dir {
			return ""
		}
	}
}

func serviceDeclaresDesignStyle(scenarioRoot string) bool {
	data, err := os.ReadFile(filepath.Join(scenarioRoot, ".vrooli", "service.json"))
	if err != nil {
		return false
	}
	var service struct {
		Generation struct {
			Design struct {
				ID      string `json:"id"`
				Adapter string `json:"adapter"`
			} `json:"design"`
		} `json:"generation"`
	}
	return json.Unmarshal(data, &service) == nil &&
		(strings.TrimSpace(service.Generation.Design.ID) != "" || strings.TrimSpace(service.Generation.Design.Adapter) != "")
}

// mainEntryNames lists possible UI entry file names in priority order.
var mainEntryNames = []string{"main.tsx", "main.ts", "main.jsx", "main.js", "index.tsx", "index.ts"}

// serverFileNames lists possible UI server file names.
var serverFileNames = []string{"server.js", "server.ts", "server.mjs", "server.cjs"}

// findMainEntry locates the UI main entry file and returns its content,
// relative path from scenarioRoot, and the absolute path.
// Returns ("", "", nil, error) if not found.
func findMainEntry(scenarioRoot string) (content string, relPath string, data []byte, err error) {
	for _, name := range mainEntryNames {
		p := filepath.Join(scenarioRoot, "ui", "src", name)
		d, readErr := os.ReadFile(p)
		if readErr != nil {
			continue
		}
		return string(d), "ui/src/" + name, d, nil
	}
	return "", "", nil, os.ErrNotExist
}

// findUIEntry resolves the browser module entry declared by ui/index.html.
// Interop checks use this path because the bridge may be initialized by a
// wrapper before it dynamically imports the React entrypoint.
func findUIEntry(scenarioRoot string) (content string, relPath string, data []byte, err error) {
	if p, d, readErr := findHTMLModuleEntry(scenarioRoot); readErr == nil {
		return string(d), p, d, nil
	}
	return findMainEntry(scenarioRoot)
}

func findHTMLModuleEntry(scenarioRoot string) (string, []byte, error) {
	uiRoot := filepath.Join(scenarioRoot, "ui")
	file, err := os.Open(filepath.Join(uiRoot, "index.html"))
	if err != nil {
		return "", nil, err
	}
	defer file.Close()
	doc, err := html.Parse(file)
	if err != nil {
		return "", nil, err
	}

	var entries []string
	var visit func(*html.Node)
	visit = func(node *html.Node) {
		if node.Type == html.ElementNode && node.Data == "script" {
			var module bool
			var src string
			for _, attr := range node.Attr {
				switch strings.ToLower(attr.Key) {
				case "type":
					module = strings.EqualFold(strings.TrimSpace(attr.Val), "module")
				case "src":
					src = strings.TrimSpace(attr.Val)
				}
			}
			if module && src != "" {
				entries = append(entries, src)
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(doc)

	for _, src := range entries {
		parsed, parseErr := url.Parse(src)
		if parseErr != nil || parsed.IsAbs() || parsed.Host != "" || parsed.Path == "" {
			continue
		}
		candidatePath := strings.TrimPrefix(parsed.Path, "/")
		candidate := filepath.Clean(filepath.Join(uiRoot, filepath.FromSlash(candidatePath)))
		rel, relErr := filepath.Rel(uiRoot, candidate)
		if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		data, readErr := os.ReadFile(candidate)
		if readErr == nil {
			return filepath.ToSlash(filepath.Join("ui", rel)), data, nil
		}
	}
	return "", nil, os.ErrNotExist
}

// lineOf returns the 1-based line number of needle in content, or 0 if not found.
func lineOf(content, needle string) int {
	scanner := bufio.NewScanner(strings.NewReader(content))
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		if strings.Contains(scanner.Text(), needle) {
			return lineNum
		}
	}
	return 0
}

// checkPackageJSONDependency verifies that depName is declared in the scenario's
// ui/package.json (dependencies or devDependencies). It backs the per-dependency
// interop rules (interop_api_base_dep, interop_iframe_bridge_dep), which differ
// only by rule id and package name, so the read/parse/lookup body lives here once.
func checkPackageJSONDependency(ctx uiinterop.CheckContext, ruleID, depName string) uiinterop.RuleResult {
	pkgPath := filepath.Join(ctx.ScenarioRoot, "ui", "package.json")

	data, err := os.ReadFile(pkgPath)
	if err != nil {
		return uiinterop.RuleResult{
			RuleID:     ruleID,
			Skipped:    true,
			SkipReason: "ui/package.json not found",
			Message:    "ui/package.json not found; skipping dependency check",
		}
	}

	var pkg struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return uiinterop.RuleResult{
			RuleID:  ruleID,
			Passed:  false,
			Message: "failed to parse ui/package.json: " + err.Error(),
			Violations: []uiinterop.Violation{{
				RuleID:         ruleID,
				Severity:       "critical",
				Title:          "Unparseable package.json",
				Description:    "ui/package.json could not be parsed as JSON",
				FilePath:       "ui/package.json",
				Recommendation: "Fix JSON syntax in ui/package.json",
			}},
		}
	}

	if _, ok := pkg.Dependencies[depName]; ok {
		return uiinterop.RuleResult{RuleID: ruleID, Passed: true, Message: depName + " found in dependencies"}
	}
	if _, ok := pkg.DevDependencies[depName]; ok {
		return uiinterop.RuleResult{RuleID: ruleID, Passed: true, Message: depName + " found in devDependencies"}
	}

	return uiinterop.RuleResult{
		RuleID:  ruleID,
		Passed:  false,
		Message: depName + " not found in ui/package.json",
		Violations: []uiinterop.Violation{{
			RuleID:         ruleID,
			Severity:       "critical",
			Title:          "Missing " + depName,
			Description:    depName + " not found in dependencies or devDependencies",
			FilePath:       "ui/package.json",
			Recommendation: "Run `pnpm add " + depName + "` in the ui/ directory",
		}},
	}
}
