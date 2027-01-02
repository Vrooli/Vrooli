package runtimehandlers

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/buildinfo"
)

// These helpers qualify source/checkouts for admission. They do not define or
// interpret persisted recovery records and stay outside the state contract.

// driftNote is called when the live checkout no longer fingerprints to the
// candidate's build identity. That is information, not a refusal: the bundle is
// an immutable compiler-input snapshot, and this architecture deliberately does
// not treat later edits — often another agent's, unrelated to the transition —
// as a reason to discard a coherent bundle. Provenance is decided by the
// snapshot path being inside this checkout, which no concurrent edit changes.
type driftNote func(message string)

// pinnedRuntimeSnapshotSource binds a prepared bundle to the checkout that
// produced it.
func pinnedRuntimeSnapshotSource(home, candidate string, resolve func() (string, error), note driftNote) (string, func(string) error, error) {
	state, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyState)
	if err != nil {
		return "", nil, err
	}
	base := canonicalPath(filepath.Join(state, "root-rebaseline", "snapshots"))
	clean := canonicalPath(candidate)
	rel, err := filepath.Rel(base, clean)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", nil, nil
	}
	parts := strings.Split(rel, string(os.PathSeparator))
	if len(parts) != 2 || parts[1] != "vrooli" || !(strings.HasPrefix(parts[0], "rebaseline-bundle.") || strings.HasPrefix(parts[0], "rebaseline-hub.")) {
		return "", nil, fmt.Errorf("invalid runtime rebaseline snapshot path")
	}
	source, err := pinnedCheckout(resolve)
	if err != nil {
		return "", nil, err
	}
	// Only the runtime probes the private, manifest-verified image. Never
	// execute the replaceable snapshot to collect an advisory drift note.
	check := func(build string) error {
		fp, err := buildinfo.ComputeSourceFingerprintForPaths(source, buildinfo.FingerprintTargetsForExecutable("vrooli")...)
		if err != nil {
			return err
		}
		if build != fp && note != nil {
			note(fmt.Sprintf("the checkout changed since this bundle was built; using the bundle as built (%s)", shortDigest(build)))
		}
		return nil
	}
	return source, check, nil
}

func pinnedCheckout(resolveSourceRoot func() (string, error)) (string, error) {
	cwdRoot, err := repoRootFromWorkingDirectory()
	if err != nil {
		return "", fmt.Errorf("run root rebaseline from the source checkout that built the candidate: %w", err)
	}
	cwdRoot = canonicalPath(cwdRoot)
	if resolved, err := resolveSourceRoot(); err == nil && canonicalPath(resolved) != cwdRoot {
		return "", fmt.Errorf("the source root override (VROOLI_SOURCE_ROOT or VROOLI_ROOT) names %s, but this command runs from %s; unset it or run from that checkout", resolved, cwdRoot)
	}
	return cwdRoot, nil
}

func pinnedRebaselineSource(resolveSourceRoot func() (string, error), candidate string) (string, error) {
	cwdRoot, err := pinnedCheckout(resolveSourceRoot)
	if err != nil {
		return "", err
	}
	if rel, err := filepath.Rel(cwdRoot, canonicalPath(candidate)); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("the candidate %s was not built in the checkout this command runs from (%s)", candidate, cwdRoot)
	}
	return cwdRoot, nil
}

var repoRootFromWorkingDirectory = repocontract.FindRepoRootFromCWD

// shortDigest keeps a drift note readable.
func shortDigest(digest string) string {
	if len(digest) > 12 {
		return digest[:12]
	}
	return digest
}

func canonicalPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(path)
}
