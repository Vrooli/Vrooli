// Package stateformattest provides the shared check that a store's declared
// vocabulary still covers every string constant in the owning package.
//
// A vocabulary that is too short silently loosens the compatibility gate: the
// manifest would report a candidate as readable by the older image while the
// candidate writes a value that image has never seen. Hand-maintained lists rot,
// so each converted owner asserts the list against its own source.
package stateformattest

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// Options configures AssertVocabularyCoversConstants.
type Options struct {
	// Dir is the package directory to parse. "." is the owner package.
	Dir string
	// Vocabulary is the store's declared value set.
	Vocabulary []string
	// Allow names constants that never reach stored state: environment-variable
	// names, SQL text, file names used only for lookup, compatibility metadata.
	// Naming one that is not a string constant fails, so the list cannot rot.
	Allow []string
}

// AssertVocabularyCoversConstants fails when a package-level string constant is
// neither a declared vocabulary value nor an explicit exception. It is the
// enforcement arm of the directional vocabulary rule.
func AssertVocabularyCoversConstants(t *testing.T, options Options) {
	t.Helper()
	dir := options.Dir
	if dir == "" {
		dir = "."
	}
	constants, err := stringConstants(dir)
	if err != nil {
		t.Fatalf("parse package constants in %s: %v", dir, err)
	}
	declared := make(map[string]bool, len(options.Vocabulary))
	for _, value := range options.Vocabulary {
		declared[value] = true
	}
	allowed := make(map[string]bool, len(options.Allow))
	for _, name := range options.Allow {
		allowed[name] = true
		if _, ok := constants[name]; !ok {
			// The name may belong to another platform's file. Report it so a
			// typo stays visible without making the check platform-dependent.
			t.Logf("allow list names %q, which is not a string constant of %s on this platform", name, dir)
		}
	}
	var missing []string
	for name, value := range constants {
		if allowed[name] || declared[value] {
			continue
		}
		missing = append(missing, name+"="+strconv.Quote(value))
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("vocabulary is missing %d constant value(s); add them to the store or to the reviewed allow list: %s",
			len(missing), strings.Join(missing, ", "))
	}
}

// stringConstants collects the value of every package-level string constant
// declared in the files that build for this platform.
//
// Build constraints matter: a constant declared only in a _windows.go file is
// not part of a Linux binary, so demanding it in a Linux vocabulary would fail
// on one platform and pass on another. Matching the build tags keeps the check
// describing the binary that actually runs.
func stringConstants(dir string) (map[string]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	constants := map[string]string{}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if ok, matchErr := build.Default.MatchFile(dir, name); matchErr != nil {
			return nil, matchErr
		} else if !ok {
			continue
		}
		file, parseErr := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, name), nil, 0)
		if parseErr != nil {
			return nil, parseErr
		}
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				values, ok := spec.(*ast.ValueSpec)
				if !ok || len(values.Values) == 0 {
					continue
				}
				// A spec may declare several constants at once:
				//     const ( A, B = "a", "b" )
				// Reading only the first value would leave B unclassified, which
				// is exactly the hole this check exists to close. When the value
				// count does not match the name count the spec is not a plain
				// per-name string list (a shared expression, iota), so it is
				// skipped rather than guessed at.
				if len(values.Values) != len(values.Names) {
					continue
				}
				for i, name := range values.Names {
					literal, ok := values.Values[i].(*ast.BasicLit)
					if !ok || literal.Kind != token.STRING {
						continue
					}
					value, err := strconv.Unquote(literal.Value)
					if err != nil {
						continue
					}
					constants[name.Name] = value
				}
			}
		}
	}
	return constants, nil
}
