package components

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type versionShapePolicy struct {
	Enforcement string    `json:"enforcement"`
	Cutoff      time.Time `json:"cutoff"`
}

// ValidateVersionShape is the shared policy used by the authoring check and
// the catalog gate. It deliberately reports paths relative to the version
// directory so an author can fix the exact missing or forbidden artifact.
func ValidateVersionShape(root, versionDir, assetName string, newOnly bool) ([]string, error) {
	policyBytes, err := os.ReadFile(filepath.Join(root, "scenarios", "react-component-library", "catalog", "version-shape.json"))
	if err != nil {
		// Authoring tests and embedded consumers can provide a deliberately
		// minimal source root. The catalog gate owns enforcement when the
		// repository policy is present; an absent policy is not a malformed
		// version directory.
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var policy versionShapePolicy
	if err := json.Unmarshal(policyBytes, &policy); err != nil {
		return nil, fmt.Errorf("parse version shape policy: %w", err)
	}
	if newOnly {
		info, statErr := os.Stat(versionDir)
		if statErr != nil {
			return nil, statErr
		}
		if !policy.Cutoff.IsZero() && info.ModTime().Before(policy.Cutoff) {
			return nil, nil
		}
	}
	entries, err := os.ReadDir(versionDir)
	if err != nil {
		return nil, err
	}
	var problems []string
	hasEntry := false
	hasStorySource, hasStoryContract, hasLock := false, false, false
	for _, entry := range entries {
		if entry.IsDir() {
			problems = append(problems, "./"+entry.Name()+": subdirectories are forbidden")
			continue
		}
		name := entry.Name()
		if !canonicalVersionFile(name, assetName) {
			problems = append(problems, "./"+name+": file is not part of the canonical version shape")
			continue
		}
		switch name {
		case "story.tsx":
			hasStorySource = true
		case "story.json":
			hasStoryContract = true
		case "dependencies.json":
			hasLock = true
		default:
			if name == assetName+".ts" || name == assetName+".tsx" {
				hasEntry = true
			}
		}
	}
	if !hasEntry {
		problems = append(problems, "./"+assetName+".tsx: required entry file is missing")
	}
	if !hasStorySource {
		problems = append(problems, "./story.tsx: required authored story source is missing")
	}
	if !hasStoryContract {
		problems = append(problems, "./story.json: required generated story contract is missing")
	}
	if !hasLock {
		problems = append(problems, "./dependencies.json: required generated dependency lock is missing")
	}
	sort.Strings(problems)
	return problems, nil
}

// canonicalVersionFile is the one definition of the files a new version may
// carry. The shape check rejects the rest; draft-begin leaves them behind.
func canonicalVersionFile(name, assetName string) bool {
	switch name {
	case "story.tsx", "story.json", "dependencies.json", "experience-contract.json", "usage-contract.json", "preview.png",
		assetName + ".ts", assetName + ".tsx", assetName + ".css", assetName + ".strings.ts":
		return true
	}
	return false
}

var relativeImport = regexp.MustCompile(`(?:from|import)\s*\(?\s*["']\./([^"'/]+)["']`)

// ValidateLibraryVersionShape applies the repository's version-shape policy to a
// version directory of the library at libraryRoot (versionDir may be relative to
// it). The policy lives under the repository root, not the library, so the
// root is derived from the library; a library outside a repository that carries
// the policy is not governed and reports nothing.
func ValidateLibraryVersionShape(libraryRoot, versionDir, assetName string) ([]string, error) {
	if !versionShapeInForce(libraryRoot) {
		return nil, nil
	}
	if !filepath.IsAbs(versionDir) {
		versionDir = filepath.Join(libraryRoot, versionDir)
	}
	return ValidateVersionShape(RepositoryRootFromLibrary(libraryRoot), versionDir, assetName, false)
}

// versionShapeInForce reports whether the repository's version-shape policy
// governs this library. An isolated fixture library carries none, so nothing
// is rejected there and a draft inherits everything its release had.
func versionShapeInForce(libraryRoot string) bool {
	repoRoot := RepositoryRootFromLibrary(libraryRoot)
	if repoRoot == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(repoRoot, "scenarios", "react-component-library", "catalog", "version-shape.json"))
	return err == nil
}

// dropUnshapedFiles removes from a draft's inherited files the legacy artifacts
// the version-shape rule rejects (selectors.json, vitest *.test.ts) so the new
// draft starts valid, but keeps any such file the version still imports: a
// helper module that source depends on is a separate question the shape finding
// then raises on its own. Imports are followed transitively from the canonical
// files, so a helper imported only by another kept helper stays too.
func dropUnshapedFiles(files []ComponentVersionFile, assetName string) []ComponentVersionFile {
	keep := make(map[string]bool, len(files))
	var pending []ComponentVersionFile
	for _, file := range files {
		if file.IsEntry || canonicalVersionFile(file.Path, assetName) {
			keep[file.Path] = true
			pending = append(pending, file)
		}
	}
	byPath := make(map[string]ComponentVersionFile, len(files))
	for _, file := range files {
		byPath[file.Path] = file
	}
	for len(pending) > 0 {
		file := pending[0]
		pending = pending[1:]
		if !isSourceFile(file.Path) {
			continue
		}
		for _, match := range relativeImport.FindAllStringSubmatch(file.Content, -1) {
			for _, candidate := range []string{match[1], match[1] + ".ts", match[1] + ".tsx", match[1] + ".js", match[1] + ".json", match[1] + ".css"} {
				if imported, ok := byPath[candidate]; ok && !keep[candidate] {
					keep[candidate] = true
					pending = append(pending, imported)
				}
			}
		}
	}
	kept := files[:0:0]
	for _, file := range files {
		if keep[file.Path] {
			kept = append(kept, file)
		}
	}
	return kept
}

func FormatVersionShapeFindings(problems []string) string { return strings.Join(problems, "; ") }
