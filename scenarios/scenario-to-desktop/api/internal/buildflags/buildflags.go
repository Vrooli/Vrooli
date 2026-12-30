// Package buildflags owns the Go linker options shared by Scenario to Desktop
// production builds. It combines options instead of replacing caller flags and
// binds the canonical runtime-home authority for scenarios that retain one.
package buildflags

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
)

// runtimeReleaseDeclaration is the same declaration the lifecycle build owner
// reads before pinning the runtime-home authority into a native binary.
var runtimeReleaseDeclaration = filepath.Join(".vrooli", "runtime-release.json")

// Declared reports whether the scenario owns a retained runtime release.
func Declared(scenarioRoot string) (bool, error) {
	_, err := os.Stat(filepath.Join(scenarioRoot, runtimeReleaseDeclaration))
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, fmt.Errorf("inspect runtime release declaration: %w", err)
}

// RuntimeHomeFlag returns the canonical linker assignment for a scenario that
// declares a retained runtime release. It returns an empty string for scenarios
// without that declaration.
func RuntimeHomeFlag(scenarioRoot string) (string, error) {
	declared, err := Declared(scenarioRoot)
	if err != nil || !declared {
		return "", err
	}
	root, err := filepath.Abs(scenarioRoot)
	if err != nil {
		return "", fmt.Errorf("resolve scenario source root: %w", err)
	}
	repoRoot, err := resolveRepoRoot(root)
	if err != nil {
		return "", fmt.Errorf("prepare runtime home for %s: %w", root, err)
	}
	flag, err := repocontract.RuntimeHomeBuildFlag(repoRoot)
	if err != nil {
		return "", fmt.Errorf("prepare runtime home for %s: %w", root, err)
	}
	return flag, nil
}

// resolveRepoRoot prefers the nearest canonical contract root. A packaged
// scenario otherwise lives at <repo>/scenarios/<name>, so its own parent root
// remains the authority even when an exported tree omits unrelated markers.
func resolveRepoRoot(scenarioRoot string) (string, error) {
	root, err := repocontract.FindRepoRoot(scenarioRoot)
	if err == nil {
		return root, nil
	}
	var contractErr *repocontract.Error
	if errors.As(err, &contractErr) && contractErr.Kind == repocontract.ErrNotFound {
		scenariosRoot := filepath.Dir(filepath.Clean(scenarioRoot))
		if filepath.Base(scenariosRoot) == "scenarios" {
			candidate := filepath.Dir(scenariosRoot)
			if _, loadErr := repocontract.LoadDefault(candidate); loadErr == nil {
				return candidate, nil
			}
		}
	}
	return "", err
}

// HasLDFlags reports whether linker options already exist in a build argument
// list. Both the separated and inline forms are recognized.
func HasLDFlags(args []string) bool {
	for _, arg := range args {
		if arg == "-ldflags" || arg == "--ldflags" || strings.HasPrefix(arg, "-ldflags=") || strings.HasPrefix(arg, "--ldflags=") {
			return true
		}
	}
	return false
}

// EnsureArgvRuntimeHome adds the governed runtime layout to the single
// linker option for the main package. Conflicting or ambiguous linker
// arguments cannot override the build owner's assignment.
func EnsureArgvRuntimeHome(scenarioRoot string, argv []string) ([]string, error) {
	flag, err := RuntimeHomeFlag(scenarioRoot)
	if err != nil || flag == "" {
		return argv, err
	}
	out := slices.Clone(argv)
	binding := strings.SplitN(flag, "=", 2)[0]
	key := strings.TrimPrefix(binding, "-X ")
	index := -1
	for i, arg := range out {
		if !HasLDFlags([]string{arg}) {
			continue
		}
		if index != -1 {
			return nil, errors.New("multiple linker options for a retained runtime")
		}
		index = i
		if !strings.Contains(arg, "=") {
			index++
		}
		if index >= len(out)-1 {
			return nil, errors.New("missing linker flags or Go package")
		}
	}
	if index >= 0 {
		value := out[index]
		if strings.Contains(value, key) {
			if strings.Count(value, key) != 1 || !strings.HasSuffix(value, flag) {
				return nil, errors.New("runtime home does not match the build contract")
			}
			return out, nil
		}
		out[index] += " " + flag
		return out, nil
	}
	if len(out) == 0 || strings.HasPrefix(out[len(out)-1], "-") {
		return nil, errors.New("missing Go package")
	}
	return slices.Insert(out, len(out)-1, "-ldflags", flag), nil
}
