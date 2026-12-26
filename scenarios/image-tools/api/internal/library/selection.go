package library

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// selection compiles the manifest snapshot once. Every restarted worker must
// select the same files even if the source folder has since been reconfigured.
type selection struct {
	settings         FolderSettings
	include, exclude *regexp.Regexp
}

func (s FolderSettings) acceptsFormat(format string) bool {
	return len(s.AcceptedFormats) == 0 || slices.Contains(s.AcceptedFormats, format)
}

func selectFiles(settings FolderSettings) (selection, error) {
	files := selection{settings: settings}
	var err error
	if files.include, err = compileGlobs(settings.IncludePatterns); err != nil {
		return selection{}, err
	}
	files.exclude, err = compileGlobs(settings.ExcludePatterns)
	return files, err
}

// The same slash-separated glob syntax is accepted by the folder CLI.
func compileGlobs(patterns []string) (*regexp.Regexp, error) {
	if len(patterns) == 0 {
		return nil, nil
	}
	rewrite := strings.NewReplacer(`\*\*/`, "(?:.*/)?", `\*\*`, ".*", `\*`, "[^/]*", `\?`, "[^/]")
	expressions := make([]string, 0, len(patterns))
	for _, pattern := range patterns {
		expressions = append(expressions, rewrite.Replace(regexp.QuoteMeta(strings.TrimSpace(pattern))))
	}
	return regexp.Compile("^(?:" + strings.Join(expressions, "|") + ")$")
}

func (s selection) acceptsPath(name string) bool {
	depth := strings.Count(name, "/") + 1
	if !s.settings.Recursive && depth > 1 || s.settings.MaxDepth > 0 && depth > s.settings.MaxDepth {
		return false
	}
	return (s.include == nil || s.include.MatchString(name)) && (s.exclude == nil || !s.exclude.MatchString(name))
}

func (s selection) catalogPath(relative string) (string, bool) {
	name, err := NormalizeRelativePath(relative)
	if err != nil || !s.acceptsPath(name) {
		return "", false
	}
	if s.settings.PreserveHierarchy {
		return name, true
	}
	// Appending a short digest distinguishes two folders with the same
	// basename without disclosing a host path or changing the linked source.
	stem, ext := path.Base(name), ""
	if i := strings.LastIndexByte(stem, '.'); i > 0 {
		stem, ext = stem[:i], stem[i:]
	}
	if dir := path.Dir(name); dir != "." {
		stem = strings.ReplaceAll(dir, "/", "_") + "__" + stem
	}
	return stem + "~" + digestOf([]byte(name))[:12] + ext, true
}
