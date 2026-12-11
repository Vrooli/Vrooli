package ingest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

var skippedTextDirs = map[string]bool{
	"node_modules": true,
	"__pycache__":  true,
	".venv":        true,
	"venv":         true,
	".git":         true,
	"dist":         true,
	"build":        true,
}

func ingestText(ctx context.Context, source Source) ([]Row, int, []string, error) {
	info, err := os.Lstat(source.Path)
	if err != nil {
		return nil, 0, nil, fmt.Errorf("inspect text source: %w", err)
	}
	maxFile := source.MaxFileBytes
	if maxFile <= 0 {
		maxFile = 1 << 20
	}
	extensions := normalizeExtensions(source.Extensions)
	if len(extensions) == 0 && len(source.Include) == 0 {
		extensions = map[string]bool{".md": true, ".mdx": true, ".txt": true, ".rst": true, ".adoc": true}
	}
	paths := make([]string, 0)
	root := source.Path
	if info.Mode().IsRegular() {
		paths = append(paths, source.Path)
		root = filepath.Dir(source.Path)
	} else if info.IsDir() {
		err := filepath.WalkDir(source.Path, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if entry.IsDir() {
				if path != source.Path && (strings.HasPrefix(entry.Name(), ".") || skippedTextDirs[entry.Name()]) {
					return filepath.SkipDir
				}
				return nil
			}
			if !entry.Type().IsRegular() {
				return nil
			}
			relative, err := filepath.Rel(source.Path, path)
			if err != nil {
				return err
			}
			slash := filepath.ToSlash(relative)
			if len(source.Include) > 0 && !matchesPatterns(source.Include, slash, entry.Name()) {
				return nil
			}
			if matchesPatterns(source.Exclude, slash, entry.Name()) {
				return nil
			}
			if len(extensions) > 0 && !extensions[strings.ToLower(filepath.Ext(entry.Name()))] {
				return nil
			}
			paths = append(paths, path)
			return nil
		})
		if err != nil {
			return nil, 0, nil, err
		}
	} else {
		return nil, 0, nil, errors.New("text source must be a regular file or directory")
	}
	sort.Strings(paths)
	repo := sourceRepo(root)
	rows := make([]Row, 0, len(paths))
	skipped := 0
	warnings := make([]string, 0)
	for _, path := range paths {
		fileInfo, err := os.Lstat(path)
		if err != nil || !fileInfo.Mode().IsRegular() || fileInfo.Size() > maxFile {
			skipped++
			continue
		}
		body, err := os.ReadFile(path)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: %v", path, err))
			skipped++
			continue
		}
		if !utf8.Valid(body) || strings.ContainsRune(string(body), '\x00') {
			skipped++
			continue
		}
		text := strings.TrimSpace(string(body))
		if text == "" {
			skipped++
			continue
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			relative = filepath.Base(path)
		}
		relative = filepath.ToSlash(relative)
		row := Row{
			"id":          "text:" + shortHash(relative, text)[:32],
			"source":      "text",
			"repo":        repo,
			"task_family": "document",
			"group":       "text-dir:" + filepath.ToSlash(filepath.Dir(relative)),
			"text":        text,
			"metadata": map[string]any{
				"path":  relative,
				"bytes": len(body),
				"ext":   strings.ToLower(filepath.Ext(path)),
			},
		}
		applyGroup(row, source)
		rows = append(rows, row)
	}
	return rows, skipped, warnings, nil
}

func normalizeExtensions(values []string) map[string]bool {
	out := map[string]bool{}
	for _, value := range values {
		value = strings.ToLower(strings.TrimSpace(value))
		if value == "" {
			continue
		}
		if !strings.HasPrefix(value, ".") {
			value = "." + value
		}
		out[value] = true
	}
	return out
}

func matchesPatterns(patterns []string, relative, base string) bool {
	for _, pattern := range patterns {
		if MatchGlob(pattern, relative) || MatchGlob(pattern, base) {
			return true
		}
	}
	return false
}
