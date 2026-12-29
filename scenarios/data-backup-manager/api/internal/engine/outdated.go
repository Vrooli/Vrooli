package engine

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliutil"
)

// Outdated is a source file of the installed resource-kopia that changed after
// it was built.
type Outdated struct {
	File string
	// Changed is zero when the file is gone.
	Changed time.Time
}

// FindOutdated compares the installed resource-kopia with its source. Commands
// run with the installed one as it is, and it is rebuilt beside them when the
// host has room for a build, so nothing else shows that this keeps failing. It
// returns nil when they agree, and where there is no source to compare with.
func FindOutdated() (*Outdated, error) {
	binary, err := exec.LookPath(kopiaBinary)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(binary + ".build.meta")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var built struct {
		ModulePath string `json:"module_path"`
	}
	if err := json.Unmarshal(raw, &built); err != nil {
		return nil, err
	}
	if _, err := os.Stat(built.ModulePath); built.ModulePath == "" || errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	manifest, found, err := cliutil.ReadFreshnessManifest(cliutil.FreshnessManifestPath(binary))
	if err != nil || !found {
		return nil, err
	}
	// A changed test is a reason to build again, but the program is the same.
	const test = "_test.go"
	manifest.Files = slices.DeleteFunc(manifest.Files, func(e cliutil.FileManifestEntry) bool { return strings.HasSuffix(e.Rel, test) })
	resource := filepath.Dir(built.ModulePath)
	verdict, err := cliutil.EvaluateFreshness(cliutil.FreshnessSpec{
		SourceRoot:   built.ModulePath,
		ContextRoot:  resource,
		Inputs:       manifest.Inputs,
		SkipFiles:    []string{cliutil.InstalledExecutableName(kopiaBinary)},
		SkipSuffixes: []string{test},
	}, manifest, manifest.KeyInputs)
	if err != nil || !verdict.Stale {
		return nil, err
	}
	changed := filepath.Join(resource, filepath.FromSlash(verdict.File))
	out := &Outdated{File: filepath.Base(changed)}
	if info, err := os.Stat(changed); err == nil {
		out.Changed = info.ModTime()
	}
	return out, nil
}
