package consumercontract

import (
	"os"
	"path/filepath"
	"strings"
)

type CheckContext struct {
	ScenarioRoot string
	ScenarioName string
	TechStack    []string
	Sources      []SourceFile
	TestSources  []SourceFile
}

type SourceFile struct {
	RelPath string
	AbsPath string
	Content string
}

type Violation struct {
	RuleID         string `json:"rule_id"`
	Severity       string `json:"severity"`
	Title          string `json:"title"`
	Description    string `json:"description"`
	FilePath       string `json:"file_path,omitempty"`
	Line           int    `json:"line,omitempty"`
	CodeSnippet    string `json:"code_snippet,omitempty"`
	Recommendation string `json:"recommendation"`
}

type RuleResult struct {
	RuleID     string      `json:"rule_id"`
	Passed     bool        `json:"passed"`
	Skipped    bool        `json:"skipped,omitempty"`
	SkipReason string      `json:"skip_reason,omitempty"`
	Violations []Violation `json:"violations,omitempty"`
	Message    string      `json:"message"`
}

func sourceFiles(ctx CheckContext, subdir string) []SourceFile {
	if ctx.Sources == nil {
		return walkSources(ctx.ScenarioRoot, subdir)
	}
	prefix := filepath.ToSlash(filepath.Clean(filepath.FromSlash(subdir)))
	if prefix == "." {
		return ctx.Sources
	}
	var files []SourceFile
	for _, file := range ctx.Sources {
		if file.RelPath == prefix || strings.HasPrefix(file.RelPath, prefix+"/") {
			files = append(files, file)
		}
	}
	return files
}

func walkSources(root, subdir string) []SourceFile {
	return walkSourceKind(root, subdir, false)
}

func walkSourceKind(root, subdir string, tests bool) []SourceFile {
	base := filepath.Join(root, filepath.FromSlash(subdir))
	var files []SourceFile
	_ = filepath.WalkDir(base, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if path != base && (entry.Name() == "node_modules" || entry.Name() == "dist" || entry.Name() == "build" || strings.HasPrefix(entry.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		lower := strings.ToLower(entry.Name())
		isTest := isTestSource(lower) || strings.Contains(filepath.ToSlash(path[len(base):]), "/__tests__/")
		if !isSource(lower) || isTest != tests {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr == nil {
			rel, _ := filepath.Rel(root, path)
			files = append(files, SourceFile{RelPath: filepath.ToSlash(rel), AbsPath: path, Content: string(data)})
		}
		return nil
	})
	return files
}

func isTestSource(name string) bool {
	for _, suffix := range []string{`.test.tsx`, `.test.ts`, `.test.jsx`, `.test.js`, `.spec.tsx`, `.spec.ts`, `.spec.jsx`, `.spec.js`} {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

func isSource(name string) bool {
	for _, ext := range []string{".tsx", ".ts", ".jsx", ".js", ".css", ".scss", ".less"} {
		if strings.HasSuffix(name, ext) {
			return true
		}
	}
	return false
}

func lineOf(content, needle string) int {
	index := strings.Index(content, needle)
	if index < 0 {
		return 0
	}
	return strings.Count(content[:index], "\n") + 1
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func trimRegexMatches(matches []string) []string {
	result := make([]string, 0, len(matches))
	for _, match := range matches {
		result = append(result, strings.Trim(match, " \t\r\n\"'`<{(["))
	}
	return result
}
