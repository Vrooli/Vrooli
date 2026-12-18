package hygiene

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
)

const pathAuthorityProviderID = "runtime-path-authority"

// handBuiltRuntimeHomeJoin matches a home directory joined inline with the
// ".vrooli" runtime-home name.
var handBuiltRuntimeHomeJoin = regexp.MustCompile(`(?i)(filepath\.Join\([^\n)]*(home|userHome)[^\n)]*"\.vrooli"|filepath\.Join\([^\n)]*"\.vrooli"[^\n)]*(home|userHome)|\b(home|userHome)\s*\+\s*["\x60]\.?/?\.vrooli)`)

// runtimeHomeRelLiteral matches a named constant or variable holding a
// runtime-home-relative path (".vrooli/..."). Joined to a home directory it is
// the same bypass as an inline join, one declaration removed.
var runtimeHomeRelLiteral = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*)\s*=\s*["\x60]\.vrooli/`)

var homeJoin = regexp.MustCompile(`(?i)filepath\.Join\([^\n]*\b(home|userHome)\b`)

// The search argument in strings.ReplaceAll(text, home+"/.vrooli/", ...)
// recognizes existing text for redaction. It does not select a storage path.
var runtimeHomeSearchText = regexp.MustCompile(`\bstrings\.ReplaceAll\(\s*\w+\s*,\s*(?:home|userHome)\s*\+\s*"/\.vrooli/"\s*,`)

var runtimeHomeMarker = []byte(".vrooli")

// pathAuthorityProvider scans every source root the repo contract declares.
// debt is the per-file ratchet of known sites (nil means pathAuthorityDebt).
type pathAuthorityProvider struct {
	root string
	debt map[string]int
}

// runtimeHomeBypassLines returns the 1-based lines of source that build a
// runtime-home path from a home directory by hand: an inline home/.vrooli
// join, or a home join with a declared ".vrooli/..." relative path.
func runtimeHomeBypassLines(source string) []int {
	// Both forms name ".vrooli" somewhere in the file; most source never does.
	if !strings.Contains(source, ".vrooli") {
		return nil
	}
	lines := strings.Split(source, "\n")
	relUse := runtimeHomeRelativeUse(lines)
	var hits []int
	for index, line := range lines {
		if isRuntimeHomeBypassLine(line, relUse) {
			hits = append(hits, index+1)
		}
	}
	return hits
}

func runtimeHomeRelativeUse(lines []string) *regexp.Regexp {
	var relNames []string
	for _, line := range lines {
		if !strings.Contains(line, ".vrooli/") {
			continue
		}
		if match := runtimeHomeRelLiteral.FindStringSubmatch(line); match != nil {
			relNames = append(relNames, regexp.QuoteMeta(match[1]))
		}
	}
	if len(relNames) > 0 {
		return regexp.MustCompile("\\b(" + strings.Join(relNames, "|") + ")\\b")
	}
	return nil
}

func isRuntimeHomeBypassLine(line string, relUse *regexp.Regexp) bool {
	inline := strings.Contains(line, ".vrooli") && handBuiltRuntimeHomeJoin.MatchString(line)
	if inline && strings.Contains(line, "strings.ReplaceAll(") {
		inline = handBuiltRuntimeHomeJoin.MatchString(runtimeHomeSearchText.ReplaceAllString(line, ""))
	}
	return inline || relUse != nil && relUse.MatchString(line) && homeJoin.MatchString(line)
}

func (p pathAuthorityProvider) ID() string { return pathAuthorityProviderID }

// A cold scan opens every non-test Go file across the repository while
// other providers are walking the same checkout. Allow for filesystem I/O.
func (p pathAuthorityProvider) Budget() time.Duration { return 30 * time.Second }
func (p pathAuthorityProvider) Run(ctx context.Context, _ Request, report *Report) error {
	root, err := filepath.Abs(p.root)
	if err != nil {
		return err
	}
	contract, err := repocontract.LoadDefault(root)
	if err != nil {
		return fmt.Errorf("load repo contract: %w", err)
	}
	hits, err := scanRuntimePathBypasses(ctx, contract, root)
	if err != nil {
		return err
	}
	debt := p.debt
	if debt == nil {
		debt = pathAuthorityDebt
	}
	violations, ledgered, stale := classifyRuntimePathDebt(hits, debt)
	addRuntimePathDebtFindings(report, ledgered, stale)
	if len(violations) == 0 {
		report.addCheck(pathAuthorityProviderID, true, SeverityInfo, "runtime paths use the storage/contract authority")
		return nil
	}
	report.addCheck(pathAuthorityProviderID, false, SeverityError, "runtime path joins bypass the storage authority")
	report.addFinding(Finding{
		Severity:   SeverityError,
		Code:       "runtime_path_authority_bypass",
		Locations:  violations,
		Message:    "runtime paths must be resolved through api-core/storage (scenario storage classes) or the repo contract's runtime_home entries; hand-built home/.vrooli paths are not portable",
		Why:        "A custom VROOLI_STORAGE_ROOT must move scenario runtime state without source changes, and runtime-home entries must follow the contract that declares them.",
		Fixability: FixabilityManual,
	})
	return nil
}

func scanRuntimePathBypasses(ctx context.Context, contract *repocontract.Contract, root string) (map[string][]int, error) {
	hits := map[string][]int{}
	// WalkSource invokes callbacks serially. Reuse the file buffer so a full
	// scan does not allocate the size of the entire Go source tree.
	var data bytes.Buffer
	err := contract.WalkSource(root, func(path string, entry os.DirEntry, walkErr error) error {
		return scanRuntimePathSource(ctx, root, path, entry, walkErr, &data, hits)
	})
	if err != nil {
		return nil, err
	}
	return hits, nil
}

func scanRuntimePathSource(ctx context.Context, root, path string, entry os.DirEntry, walkErr error, data *bytes.Buffer, hits map[string][]int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if walkErr != nil {
		return skipUnreadable(walkErr, entry)
	}
	if entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
		return nil
	}
	read, err := readRuntimePathSource(path, data)
	if err != nil {
		return err
	}
	if !read {
		return nil
	}
	if !bytes.Contains(data.Bytes(), runtimeHomeMarker) {
		return nil
	}
	if lines := runtimeHomeBypassLines(data.String()); len(lines) > 0 {
		location, _ := filepath.Rel(root, path)
		hits[filepath.ToSlash(location)] = lines
	}
	return nil
}

func readRuntimePathSource(path string, data *bytes.Buffer) (bool, error) {
	data.Reset()
	file, err := os.Open(path)
	if err == nil {
		_, err = data.ReadFrom(file)
		_ = file.Close()
	}
	if err != nil && isUnreadable(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func classifyRuntimePathDebt(hits map[string][]int, debt map[string]int) (violations, ledgered, stale []string) {
	for _, file := range sortedKeys(hits) {
		target := &violations
		if len(hits[file]) <= debt[file] {
			target = &ledgered
		}
		for _, line := range hits[file] {
			*target = append(*target, fmt.Sprintf("%s:%d", file, line))
		}
	}
	for _, file := range sortedKeys(debt) {
		if found := len(hits[file]); found < debt[file] {
			stale = append(stale, fmt.Sprintf("%s (ledger %d, found %d)", file, debt[file], found))
		}
	}
	return violations, ledgered, stale
}

func addRuntimePathDebtFindings(report *Report, ledgered, stale []string) {
	if len(ledgered) > 0 {
		report.addFinding(Finding{
			Severity:   SeverityWarning,
			Code:       "runtime_path_authority_debt",
			Locations:  ledgered,
			Message:    "known hand-built runtime-home paths remain; each owner should resolve them through api-core/storage or the repo contract's runtime_home entries",
			Why:        "The ledger in path_authority_debt.go may only shrink.",
			Fixability: FixabilityManual,
		})
	}
	if len(stale) > 0 {
		report.addFinding(Finding{
			Severity:   SeverityWarning,
			Code:       "runtime_path_authority_debt_stale",
			Locations:  stale,
			Message:    "the path authority ledger allows more sites than these files hold; lower or delete their entries in path_authority_debt.go",
			Why:        "A ledger that outlives its debt would let new bypasses back in silently.",
			Fixability: FixabilityManual,
		})
	}
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
