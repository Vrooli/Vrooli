// Package uisubstrate exposes bounded source anatomy for shared UI building
// blocks. It reports source-level imports/exports, never runtime reachability.
package uisubstrate

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	slugPattern          = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	exportPattern        = regexp.MustCompile(`(?m)^\s*export\s+(?:default\s+)?(?:async\s+)?(?:function|const|class|type|interface|enum)\s+([A-Za-z_$][\w$]*)`)
	importPattern        = regexp.MustCompile(`(?m)\bfrom\s*["']([^"']+)["']|\bimport\s*["']([^"']+)["']|\bimport\s*\(\s*["']([^"']+)["']`)
	contextPattern       = regexp.MustCompile(`\b(createContext|useContext|Provider)\b`)
	termPattern          = regexp.MustCompile(`[A-Za-z_$][\w$]*`)
	stringLiteralPattern = regexp.MustCompile(`(?s)//[^\n]*|/\*.*?\*/|"(?:\\.|[^"\\])*"|'(?:(?:\\.)|[^'\\])*'|` + "`[^`]*`")
	signalPattern        = regexp.MustCompile(`\b(createClient|createScenarioConnectTransport|resolveApiBase|useQuery|useMutation|createContext|useContext|Provider|useEffect|useState|useMemo)\b`)
)

const maxFiles = 160
const maxFileBytes = 128 << 10
const maxTotalBytes = 3 << 20

type Evidence struct {
	Path   string `json:"path"`
	Line   int    `json:"line"`
	SHA256 string `json:"sha256"`
	Role   string `json:"role"`
}
type Result struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Text        string     `json:"text"`
	Path        string     `json:"path"`
	Category    string     `json:"category"`
	Score       float64    `json:"score"`
	Attestation string     `json:"attestation"`
	Evidence    []Evidence `json:"evidence"`
}
type Degradation struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
type Response struct {
	Results      []Result      `json:"results"`
	Degradations []Degradation `json:"degradations"`
	Scope        string        `json:"scope"`
}
type sourceFile struct {
	rel  string
	body []byte
}

// Search inventories shared components, hooks, contexts/providers and API
// clients beneath one scenario's ui/src, then ranks source-level relationships.
func Search(repoRoot, scenario, query string, limit int) Response {
	out := Response{Results: []Result{}, Degradations: []Degradation{}, Scope: "one scenario ui/src; shared components, hooks, contexts/providers and API clients; max 160 files, 128 KiB/file and 3 MiB total; static source relationships only"}
	scenario, query = strings.TrimSpace(scenario), strings.TrimSpace(query)
	if !slugPattern.MatchString(scenario) || query == "" {
		degrade(&out, "invalid_scope_or_query", "A scenario slug and non-empty query are required.")
		return out
	}
	out.Scope = fmt.Sprintf("scenario:%s ui/src; shared components, hooks, contexts/providers and API clients; max 160 files, 128 KiB/file and 3 MiB total; static source relationships only", scenario)
	if limit <= 0 {
		limit = 5
	}
	if limit > 10 {
		limit = 10
	}
	scenariosRoot := filepath.Join(repoRoot, "scenarios")
	realScenarios, err := filepath.EvalSymlinks(scenariosRoot)
	if err != nil {
		degrade(&out, "source_unavailable", "Repository scenario source root is unavailable.")
		return out
	}
	scenarioRoot, err := filepath.EvalSymlinks(filepath.Join(scenariosRoot, scenario))
	if err != nil {
		degrade(&out, "source_unavailable", "Scenario source directory is unavailable.")
		return out
	}
	rel, err := filepath.Rel(realScenarios, scenarioRoot)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		degrade(&out, "invalid_scope_or_query", "Scenario source resolves outside the repository scenarios directory.")
		return out
	}
	uiRoot, err := filepath.EvalSymlinks(filepath.Join(scenarioRoot, "ui", "src"))
	if err != nil {
		degrade(&out, "ui_source_unavailable", "Scenario ui/src directory is unavailable.")
		return out
	}
	relUI, err := filepath.Rel(scenarioRoot, uiRoot)
	if err != nil || relUI == ".." || strings.HasPrefix(relUI, ".."+string(filepath.Separator)) {
		degrade(&out, "invalid_scope_or_query", "Scenario ui/src resolves outside the selected scenario.")
		return out
	}
	files, partial := collect(uiRoot)
	if partial {
		degrade(&out, "source_scan_bounded", "Source inventory reached a file or byte bound; result set may be incomplete.")
	}
	if len(files) == 0 {
		degrade(&out, "no_ui_source", "No supported UI source files were available in the bounded scope.")
		return out
	}
	consumers := importConsumers(files)
	categories := map[string]int{}
	results := make([]Result, 0, len(files))
	for _, file := range files {
		category, signals := classify(file.rel, file.body)
		if category == "" {
			continue
		}
		categories[category]++
		name, exports := exportNames(file.body)
		if name == "" {
			name = filepath.Base(file.rel)
		}
		consumerEvidence := consumers[file.rel]
		sort.Slice(consumerEvidence, func(i, j int) bool { return consumerEvidence[i].Path < consumerEvidence[j].Path })
		usedBy := make([]string, 0, len(consumerEvidence))
		for _, ref := range consumerEvidence {
			usedBy = append(usedBy, filepath.ToSlash(filepath.Join("ui/src", ref.Path)))
		}
		if len(usedBy) > 5 {
			usedBy = usedBy[:5]
			degrade(&out, "consumer_evidence_bounded", "Static consumer evidence is limited to five import sites per source; additional consumers may be omitted.")
		}
		signals = append(signals, importPaths(file.body)...)
		signals = append(signals, signalNames(file.body)...)
		signals = append(signals, sourceTerms(file.body)...)
		text := fmt.Sprintf("%s is a %s source in %s. Exported symbols: %s. Static local import references: %s. Source signals: %s. Import-pattern matches are source references only; they do not establish runtime reachability or user-visible behavior.", name, category, scenario, joinOrUnknown(exports), joinOrUnknown(usedBy), joinOrUnknown(signals))
		score := lexicalScore(query, name+" "+category+" "+text)
		if score <= 0 {
			continue
		}
		attestation := "PARTIAL"
		if len(exports) > 0 && len(usedBy) > 0 {
			attestation = "DERIVED"
		}
		publicPath := filepath.ToSlash(filepath.Join("ui/src", file.rel))
		line := exportLine(file.body)
		if line == 0 {
			line = 1
		}
		evidence := []Evidence{{Path: publicPath, Line: line, SHA256: digest(file.body), Role: "source"}}
		for _, ref := range consumerEvidence {
			if len(evidence) >= 6 {
				break
			}
			ref.Path = filepath.ToSlash(filepath.Join("ui/src", ref.Path))
			evidence = append(evidence, ref)
		}
		results = append(results, Result{ID: scenario + ":substrate:" + publicPath, Title: name + " · " + category, Text: text, Path: publicPath, Category: category, Score: score, Attestation: attestation, Evidence: evidence})
	}
	for _, category := range []string{"shared_component", "hook", "context_provider", "api_client"} {
		if categories[category] == 0 {
			degrade(&out, "category_unavailable", fmt.Sprintf("No %s sources were found in this scenario's bounded ui/src inventory.", category))
		}
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].Score == results[j].Score {
			return results[i].Path < results[j].Path
		}
		return results[i].Score > results[j].Score
	})
	if len(results) > limit {
		results = results[:limit]
	}
	if len(results) == 0 {
		degrade(&out, "no_matching_substrate", "No source anatomy item matched the query in the declared scope.")
	}
	out.Results = results
	return out
}

func collect(root string) ([]sourceFile, bool) {
	files := make([]sourceFile, 0, 48)
	total := int64(0)
	partial := false
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			partial = true
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			if path != root && (entry.Name() == "node_modules" || entry.Name() == "dist" || entry.Name() == "build" || strings.HasPrefix(entry.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if !supportedSource(rel) || strings.Contains(rel, ".test.") || strings.Contains(rel, ".spec.") || strings.Contains(rel, ".stories.") || strings.HasSuffix(rel, ".d.ts") {
			return nil
		}
		if len(files) >= maxFiles {
			partial = true
			return fs.SkipAll
		}
		info, err := entry.Info()
		if err != nil || info.Size() > maxFileBytes {
			partial = true
			return nil
		}
		if total+info.Size() > maxTotalBytes {
			partial = true
			return fs.SkipAll
		}
		body, err := os.ReadFile(path)
		if err != nil {
			partial = true
			return nil
		}
		total += int64(len(body))
		files = append(files, sourceFile{rel: rel, body: body})
		return nil
	})
	sort.Slice(files, func(i, j int) bool { return files[i].rel < files[j].rel })
	return files, partial
}
func supportedSource(path string) bool {
	ext := filepath.Ext(path)
	if ext != ".ts" && ext != ".tsx" && ext != ".js" && ext != ".jsx" {
		return false
	}
	base := strings.ToLower(filepath.Base(path))
	if path == "App.tsx" || path == "main.tsx" || strings.Contains(base, "provider") || strings.Contains(base, "context") {
		return true
	}
	for _, part := range strings.Split(path, "/") {
		switch part {
		case "components", "hooks", "contexts", "context", "providers", "api", "features", "pages", "layout", "routes", "theme":
			return true
		}
	}
	return false
}
func classify(path string, body []byte) (string, []string) {
	signals := []string{}
	for _, part := range strings.Split(strings.ToLower(path), "/") {
		switch part {
		case "hooks":
			return "hook", []string{"hook directory"}
		case "api":
			return "api_client", []string{"API client directory"}
		case "contexts", "context", "providers":
			signals = append(signals, "context/provider source path")
		}
	}
	if contextPattern.Match(body) {
		signals = append(signals, "context/provider symbols")
	}
	if len(signals) > 0 {
		return "context_provider", signals
	}
	if strings.Contains(path, "components/") {
		return "shared_component", []string{"component directory"}
	}
	if path == "App.tsx" || path == "main.tsx" {
		return "composition_root", []string{"application composition root"}
	}
	return "", nil
}
func importConsumers(files []sourceFile) map[string][]Evidence {
	known := map[string]string{}
	for _, f := range files {
		base := strings.TrimSuffix(f.rel, filepath.Ext(f.rel))
		for _, ext := range []string{".ts", ".tsx", ".js", ".jsx"} {
			known[filepath.ToSlash(base+ext)] = f.rel
		}
	}
	out := map[string][]Evidence{}
	for _, consumer := range files {
		for _, indexes := range importPattern.FindAllSubmatchIndex(consumer.body, -1) {
			match := importPattern.FindSubmatch(consumer.body[indexes[0]:indexes[1]])
			raw := string(match[1])
			if raw == "" {
				raw = string(match[2])
			}
			if raw == "" {
				raw = string(match[3])
			}
			if !strings.HasPrefix(raw, ".") {
				continue
			}
			candidate := filepath.ToSlash(filepath.Clean(filepath.Join(filepath.Dir(consumer.rel), raw)))
			resolved := known[candidate]
			if resolved == "" {
				for _, ext := range []string{".ts", ".tsx", ".js", ".jsx"} {
					resolved = known[candidate+ext]
					if resolved != "" {
						break
					}
				}
			}
			if resolved != "" && resolved != consumer.rel {
				line := 1 + strings.Count(string(consumer.body[:indexes[0]]), "\n")
				out[resolved] = append(out[resolved], Evidence{Path: consumer.rel, Line: line, SHA256: digest(consumer.body), Role: "static_import_reference"})
			}
		}
	}
	return out
}
func importPaths(body []byte) []string {
	matches := importPattern.FindAllSubmatch(body, 9)
	out := make([]string, 0, len(matches))
	seen := map[string]bool{}
	for _, match := range matches {
		value := string(match[1])
		if value == "" {
			value = string(match[2])
		}
		if value == "" {
			value = string(match[3])
		}
		if value != "" && !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}
func signalNames(body []byte) []string {
	matches := signalPattern.FindAllSubmatch(body, 13)
	out := make([]string, 0, len(matches))
	seen := map[string]bool{}
	for _, match := range matches {
		value := string(match[1])
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}
func sourceTerms(body []byte) []string {
	// Return identifiers only; string literals and comments may contain user,
	// provider, or example text that is outside this anatomy contract.
	stripped := stringLiteralPattern.ReplaceAll(body, []byte(" "))
	stop := map[string]bool{"export": true, "default": true, "function": true, "const": true, "return": true, "import": true, "from": true, "true": true, "false": true, "null": true, "undefined": true, "string": true, "number": true, "boolean": true, "className": true, "children": true}
	seen := map[string]bool{}
	out := []string{}
	for _, match := range termPattern.FindAll(stripped, -1) {
		word := string(match)
		lower := strings.ToLower(word)
		if stop[lower] || seen[lower] {
			continue
		}
		seen[lower] = true
		out = append(out, word)
		if len(out) >= 24 {
			break
		}
	}
	return out
}

func exportNames(body []byte) (string, []string) {
	matches := exportPattern.FindAllSubmatch(body, 9)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		out = append(out, string(m[1]))
	}
	name := ""
	if len(out) > 0 {
		name = out[0]
	}
	return name, out
}
func exportLine(body []byte) int {
	loc := exportPattern.FindIndex(body)
	if loc == nil {
		return 1
	}
	return 1 + strings.Count(string(body[:loc[0]]), "\n")
}
func digest(body []byte) string { sum := sha256.Sum256(body); return hex.EncodeToString(sum[:]) }
func lexicalScore(query, text string) float64 {
	tokens := strings.Fields(strings.ToLower(query))
	seen := map[string]bool{}
	hits := 0
	text = strings.ToLower(text)
	for _, token := range tokens {
		token = strings.Trim(token, ".,:;()[]{}\"'`/")
		if len(token) < 3 || seen[token] {
			continue
		}
		seen[token] = true
		if strings.Contains(text, token) {
			hits++
		}
	}
	if len(seen) == 0 {
		return 0
	}
	return float64(hits) / float64(len(seen))
}
func joinOrUnknown(values []string) string {
	if len(values) == 0 {
		return "unknown"
	}
	return strings.Join(values, ", ")
}
func degrade(out *Response, code, message string) {
	out.Degradations = append(out.Degradations, Degradation{Code: code, Message: message})
}
