// Package sourcecontract freezes the stored contract of an owner whose
// compatibility promise lives in code rather than in typed records.
//
// Most persistence owners can describe their stored format with a compiled
// shape: the fields of their envelopes, their schema versions, their stored
// values. A few cannot. The resource storage root decides *where* every
// resource's state lives; the acquisition vocabulary decides which manifest
// values an older image still accepts; the harness descriptor asset decides the
// isolated-home layout of a coding agent. None of those is a record, so a type
// digest would be empty and an opaque identity would force a transition for
// every unrelated edit.
//
// The contract here is the owner's source, canonicalised: comments, layout and
// formatting do not participate, every declaration and function body does. The
// digest is frozen beside the store and re-derived by a test, so an edit to the
// owner fails the test until the author decides whether it is a compatible
// change (re-pin the same version) or a breaking one (bump the write version).
// That is the same review the compiled descriptors get, expressed in the only
// vocabulary these owners have.
package sourcecontract

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
)

const (
	maxFiles      = 2048
	maxFileBytes  = 1 << 20
	digestPattern = 64
)

var errNoSources = errors.New("no Go sources")

// Contract is one owner's frozen source inventory.
type Contract struct {
	// Owner is the persistence owner the digest belongs to.
	Owner string
	// Patterns select repository-relative sources. A pattern is a directory
	// (every non-test .go file in it), a directory plus a name prefix
	// ("dir/prefix*"), or an exclusion ("!path/to/file.go") applied to a
	// broader selection.
	Patterns []string
	// Digest is the reviewed digest of that source. It is a store schema
	// digest: changing it without a version bump is a compatibility break.
	Digest string
}

// Valid reports whether the contract's frozen digest has the right shape.
func (c Contract) Valid() bool {
	return c.Owner != "" && isDigest(c.Digest) && len(c.Patterns) > 0
}

// Digest recomputes a source inventory's canonical digest.
func Digest(root string, patterns []string) (string, error) {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return "", fmt.Errorf("source contract requires an explicit canonical source root")
	}
	excluded := map[string]bool{}
	selected := map[string]bool{}
	type entry struct {
		path      string
		canonical string
	}
	var entries []entry
	for _, pattern := range patterns {
		if strings.HasPrefix(pattern, "!") {
			relative := filepath.Clean(filepath.FromSlash(strings.TrimPrefix(pattern, "!")))
			if filepath.IsAbs(relative) || relative == "." || relative == ".." ||
				strings.HasPrefix(relative, ".."+string(filepath.Separator)) || strings.Contains(relative, "*") {
				return "", fmt.Errorf("invalid source exclusion %q", pattern)
			}
			excluded[filepath.ToSlash(relative)] = true
			continue
		}
		dir, prefix := pattern, ""
		if strings.HasSuffix(pattern, "*") {
			dir, prefix = filepath.Dir(pattern), strings.TrimSuffix(filepath.Base(pattern), "*")
		}
		// Every build configuration participates: the digest must not depend on
		// the machine that computes it.
		loaded, err := load(filepath.Join(root, filepath.FromSlash(dir)), prefix)
		if err != nil {
			return "", err
		}
		for _, source := range loaded {
			rel, err := filepath.Rel(root, source.path)
			if err != nil {
				return "", err
			}
			rel = filepath.ToSlash(rel)
			if selected[rel] {
				// Two patterns selecting one file would hash it twice and make
				// the inventory's meaning depend on pattern order.
				return "", fmt.Errorf("source %s is selected by more than one pattern", rel)
			}
			selected[rel] = true
			entries = append(entries, entry{path: rel, canonical: source.canonical})
		}
	}
	for path := range excluded {
		if !selected[path] {
			return "", fmt.Errorf("source exclusion %q did not match a selected source", path)
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].path < entries[j].path })
	hash := sha256.New()
	kept := 0
	for _, e := range entries {
		if excluded[e.path] {
			continue
		}
		kept++
		fmt.Fprintf(hash, "file %s\n%s\n", e.path, e.canonical)
	}
	if kept == 0 {
		return "", fmt.Errorf("source inventory excludes every selected source")
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

type source struct {
	path      string
	canonical string
}

// load parses the non-test Go files of dir whose names start with prefix.
func load(dir, prefix string) ([]source, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	if len(entries) > maxFiles {
		return nil, fmt.Errorf("source directory %s exceeds its inventory bound", dir)
	}
	var sources []source
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || !strings.HasPrefix(name, prefix) {
			continue
		}
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() > maxFileBytes {
			return nil, fmt.Errorf("source %s is not a bounded regular file", name)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		constraints, ignored, err := buildConstraints(data)
		if err != nil {
			return nil, fmt.Errorf("source %s: %w", path, err)
		}
		if ignored {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, data, 0)
		if err != nil {
			return nil, err
		}
		sources = append(sources, source{path: path, canonical: canonical(fset, data, file, constraints)})
	}
	if len(sources) == 0 {
		return nil, fmt.Errorf("%w match %s", errNoSources, filepath.Join(dir, prefix+"*"))
	}
	return sources, nil
}

// canonical renders a parsed file as its token stream. Comments and layout are
// discarded, so documenting or reformatting an owner never moves its contract;
// any change to a declaration, literal or body does.
func canonical(fset *token.FileSet, data []byte, file *ast.File, constraints string) string {
	start, stop := fset.Position(file.FileStart).Offset, fset.Position(file.FileEnd).Offset
	if start < 0 || stop > len(data) || start > stop {
		return ""
	}
	fragment := data[start:stop]
	scanned := token.NewFileSet().AddFile("", -1, len(fragment))
	var lexer scanner.Scanner
	lexer.Init(scanned, fragment, nil, 0)
	var tokens []string
	for {
		_, tok, lit := lexer.Scan()
		if tok == token.EOF {
			break
		}
		if tok == token.SEMICOLON && lit == "\n" {
			continue
		}
		text := tok.String()
		if lit != "" {
			text = lit
		}
		if (tok == token.RPAREN || tok == token.RBRACK || tok == token.RBRACE) && len(tokens) > 0 && tokens[len(tokens)-1] == "," {
			tokens = tokens[:len(tokens)-1]
		}
		tokens = append(tokens, text)
	}
	// The same token stream can be selected on different targets after a
	// build-tag or filename change. Bind both, even for a selected file.
	return "constraints=" + constraints + " " + strings.Join(tokens, " ")
}

// buildConstraints returns the directives before the package clause and
// whether the file is unconditionally ignored. Only the conventional
// unconditional `ignore` tag is skipped; expressions such as !ignore and
// linux || ignore can compile under a normal configuration and are retained.
func buildConstraints(data []byte) (string, bool, error) {
	var directives []string
	var modern, legacy []constraint.Expr
	file := token.NewFileSet().AddFile("", -1, len(data))
	var lexer scanner.Scanner
	lexer.Init(file, data, nil, scanner.ScanComments)
	for {
		_, tok, text := lexer.Scan()
		if tok == token.PACKAGE || tok == token.EOF {
			break
		}
		if tok != token.COMMENT || (!constraint.IsGoBuild(text) && !constraint.IsPlusBuild(text)) {
			continue
		}
		expr, err := constraint.Parse(text)
		if err != nil {
			return "", false, fmt.Errorf("invalid build constraint %q: %w", text, err)
		}
		if constraint.IsGoBuild(text) {
			modern = append(modern, expr)
			directives = append(directives, "go:"+expr.String())
		} else {
			legacy = append(legacy, expr)
			directives = append(directives, "legacy:"+expr.String())
		}
	}
	if len(modern) > 1 {
		return "", false, fmt.Errorf("multiple go:build constraints")
	}
	onlyIgnore := func(expr constraint.Expr) bool {
		tag, ok := expr.(*constraint.TagExpr)
		return ok && tag.Tag == "ignore"
	}
	ignored := len(modern) == 1 && onlyIgnore(modern[0])
	if len(modern) == 1 && len(legacy) > 0 {
		ignored = ignored && len(legacy) == 1 && onlyIgnore(legacy[0])
	}
	return strings.Join(directives, ";"), ignored, nil
}

func isDigest(value string) bool {
	if len(value) != digestPattern {
		return false
	}
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// Incomplete reports a contract that has no frozen digest or selects no source.
func Incomplete(contract Contract) error {
	return fmt.Errorf("source contract for %q is incomplete: it needs an owner, at least one source pattern and a frozen digest", contract.Owner)
}

// Root resolves the repository root of the calling checkout. Tests use it to
// recompute a contract from the source they are compiled with.
func Root() (string, error) {
	root, err := repocontract.FindRepoRootFromCWD()
	if err != nil {
		return "", fmt.Errorf("resolve the repository root: %w", err)
	}
	return root, nil
}

// Verify recomputes the contract from the calling checkout and reports how the
// frozen digest differs.
func Verify(contract Contract) error {
	root, err := Root()
	if err != nil {
		return err
	}
	return VerifyAt(root, contract)
}

// VerifyAt is Verify against an explicit canonical source root. The message
// names the owner and both digests so a failing test is actionable without
// reading this package.
func VerifyAt(root string, contract Contract) error {
	if !contract.Valid() {
		return Incomplete(contract)
	}
	digest, err := Digest(root, contract.Patterns)
	if err != nil {
		return fmt.Errorf("source contract for %q: %w", contract.Owner, err)
	}
	if digest == contract.Digest {
		return nil
	}
	return fmt.Errorf("owner %s source changed: frozen %s, current %s; decide whether the change is compatible (re-pin the digest at the same write version) or breaking (bump the store's write version)", contract.Owner, contract.Digest, digest)
}
