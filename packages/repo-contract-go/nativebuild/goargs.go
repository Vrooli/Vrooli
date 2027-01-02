// Package nativebuild prepares desktop Go release commands for standalone
// programs and services compiled from a Vrooli checkout.
package nativebuild

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
)

// GoArgs prepares a desktop release. Repository builds omit the debugger
// tables by default. Explicit linker options take precedence so a diagnostic
// build can retain symbols. External sources keep their own build policy.
func GoArgs(srcDir, outPath, entryPoint string, flags []string) ([]string, error) {
	if entryPoint == "" {
		entryPoint = "."
	}
	distribution := []string{"-trimpath", "-buildvcs=false"}
	root, err := repocontract.FindRepoRoot(srcDir)
	var lookup *repocontract.Error
	switch {
	case err == nil:
		contract, err := repocontract.LoadDefault(root)
		if err != nil {
			return nil, err
		}
		policy := contract.BuildGoFlags()["distribution"]
		if len(policy) != len(distribution) || !slices.Contains(policy, "-trimpath") || !slices.Contains(policy, "-buildvcs=false") {
			return nil, errors.New("desktop distribution requires -trimpath and -buildvcs=false")
		}
		distribution = policy
		flag, err := repocontract.RuntimeHomeBuildFlag(root)
		if err != nil {
			return nil, fmt.Errorf("prepare native runtime home: %w", err)
		}
		flags = withRuntimeHome(flags, flag)
	case !errors.As(err, &lookup) || lookup.Kind != repocontract.ErrNotFound:
		return nil, err
	}
	args := append([]string{"build"}, flags...)
	args = append(args, distribution...)
	return append(args, "-o", outPath, entryPoint), nil
}

func withRuntimeHome(args []string, flag string) []string {
	args = slices.Clone(args)
	for i := len(args) - 1; i >= 0; i-- {
		if strings.HasPrefix(args[i], "-ldflags=") {
			args[i] += " " + flag
			return args
		}
		if args[i] == "-ldflags" && i+1 < len(args) {
			args[i+1] += " " + flag
			return args
		}
	}
	return append(args, "-ldflags", "-s -w "+flag)
}
