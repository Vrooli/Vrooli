// Package assets embeds the JavaScript and CSS the preview harness runs in the
// browser. It also fingerprints everything that decides how a story is
// rendered and measured, so a stored component test report is never reused as
// evidence once that code changed.
package assets

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"os"
	"path/filepath"
	"sync"
)

//go:embed harness.js harness.css story-evaluator.js fixture-checks.js relative-luminance.js story-sheet.css story-sheet.js axe-evidence.js owned-jsx-runtime.js owned-react.js
var files embed.FS

// measuringAssets are the files whose behavior decides a fixture's verdicts:
// the harness that renders and reports, the chrome it renders inside (layout
// and the specimen well change what is measured), the story sheet BAS reads,
// the evaluator that runs expectations, the rules that measure, the
// accessibility runner, and the runtime that marks the component's own
// elements so the rules can find the subject. Order is part of the fingerprint. The axe-core engine
// is loaded from the repository's dependencies and joins the fingerprint
// through MeasurementDigest.
var measuringAssets = []string{
	"harness.js", "harness.css", "story-sheet.js", "story-sheet.css",
	"story-evaluator.js", "fixture-checks.js", "relative-luminance.js", "axe-evidence.js", "owned-jsx-runtime.js", "owned-react.js",
}

// Must returns an embedded asset's text. An asset missing from the binary is a
// build defect, so it panics at start-up rather than serving a broken harness.
func Must(name string) string {
	data, err := files.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return string(data)
}

// AxeCore returns the axe-core engine the harness embeds for accessibility
// evidence, or "" when the dependency is not installed (the harness then
// reports no axe evidence).
func AxeCore(repoRoot string) string {
	path := filepath.Join(repoRoot, "scenarios", "react-component-library", "ui", "node_modules", "axe-core", "axe.min.js")
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 || len(data) > 1024*1024 {
		return ""
	}
	return string(data)
}

var embeddedDigest = sync.OnceValue(func() []byte {
	sum := sha256.New()
	for _, name := range measuringAssets {
		sum.Write([]byte(name))
		sum.Write([]byte{0})
		sum.Write([]byte(Must(name)))
		sum.Write([]byte{0})
	}
	return sum.Sum(nil)
})

var axeDigests sync.Map

// MeasurementDigest is the hex SHA-256 of the measuring assets and of the
// axe-core engine installed under repoRoot (an empty root, or no engine,
// contributes nothing). The engine is read once per root: it changes only with
// a dependency install, which restarts the service.
func MeasurementDigest(repoRoot string) string {
	axe, ok := axeDigests.Load(repoRoot)
	if !ok {
		sum := sha256.Sum256([]byte(AxeCore(repoRoot)))
		axe, _ = axeDigests.LoadOrStore(repoRoot, sum[:])
	}
	sum := sha256.New()
	sum.Write(embeddedDigest())
	sum.Write(axe.([]byte))
	return hex.EncodeToString(sum.Sum(nil))
}
