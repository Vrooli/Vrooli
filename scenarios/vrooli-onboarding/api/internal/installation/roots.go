// Package installation is the Vrooli on this computer as its own files describe it:
// where it is, what a person chose, which apps there are, and what those need.
package installation

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/envx"
)

// onboardingScenarioName is this API's own scenario. The apply executor needs
// it to recognise itself in a plan: starting this scenario from inside a
// request it is serving stops the process mid-run.
const ScenarioName = "vrooli-onboarding"

// Roots is the single environment-to-storage mapping used by the onboarding
// API. RepoRoot is the source tree, CatalogRoot is the immutable manifest
// catalog, and StateRoot is this scenario's contract-routed writable state
// directory. Repository metadata and runtime state are deliberately separate.
type Roots struct {
	RepoRoot    string
	StateRoot   string
	CatalogRoot string
	Source      string
}

var Environment envx.Reader = envx.OS{}

// Packaged reports whether this process runs from a source-free packaged
// desktop bundle rather than a source checkout. It mirrors the root-resolution
// and leaving rule: a compiled desktop pin or a bundle without a source root is
// packaged. A packaged process must not fall back to an operator-supplied
// source root.
func Packaged() bool {
	return appinstall.DesktopPin() != "" || (strings.TrimSpace(Environment.Getenv("VROOLI_ROOT")) == "" && strings.TrimSpace(Environment.Getenv("BUNDLE_ROOT")) != "")
}

func ResolveRoots() (Roots, error) {
	repo := strings.TrimSpace(Environment.Getenv("VROOLI_ROOT"))
	storageRoot := strings.TrimSpace(Environment.Getenv("VROOLI_STORAGE_ROOT"))
	bundle := strings.TrimSpace(Environment.Getenv("BUNDLE_ROOT"))
	// A packaged executable must never discover a developer checkout or
	// write beside machine-wide program files via inherited variables.
	pinned := appinstall.DesktopPin() != ""
	if pinned {
		if !filepath.IsAbs(bundle) || !filepath.IsAbs(storageRoot) {
			return Roots{}, fmt.Errorf("desktop setup requires its installed bundle and per-user storage")
		}
		repo = ""
	}
	roots := Roots{RepoRoot: repo}
	switch {
	case repo != "":
		roots.Source = "VROOLI_ROOT"
		roots.CatalogRoot = repo
	case storageRoot != "":
		roots.Source = "VROOLI_STORAGE_ROOT"
		if bundle != "" {
			roots.Source = "VROOLI_STORAGE_ROOT+BUNDLE_ROOT"
			roots.CatalogRoot = filepath.Join(bundle, "catalog")
		}
	case bundle != "":
		roots.Source = "BUNDLE_ROOT"
		roots.CatalogRoot = filepath.Join(bundle, "catalog")
	default:
		return Roots{}, fmt.Errorf("VROOLI_ROOT, VROOLI_STORAGE_ROOT, or BUNDLE_ROOT is required")
	}

	resolver, err := storage.NewResolver(storage.ResolverConfig{
		AppID:   "vrooli",
		Profile: storage.ProfileAuto,
		EnvGet:  Environment.Getenv,
	})
	if err != nil {
		return Roots{}, fmt.Errorf("create storage resolver: %w", err)
	}
	options := storage.Options{ScenarioID: ScenarioName}
	if pinned {
		options.RootOverride = storageRoot
	} else if storageRoot == "" && bundle != "" {
		options.RootOverride = filepath.Join(bundle, "app-data")
	}
	paths, err := resolver.Resolve(options)
	if err != nil {
		return Roots{}, fmt.Errorf("resolve onboarding state root: %w", err)
	}
	roots.StateRoot = paths.StateDir
	return roots, nil
}
