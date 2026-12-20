package analysis

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// SourceLocator resolves each component reference using declarations in the
// selected scenario. Only locally declared names can replace opaque references.
type SourceLocator struct {
	// RepoRoot is the Vrooli repository root; scenarios live under
	// <RepoRoot>/scenarios/<scenario>/ui/src.
	RepoRoot string
	// ScenarioRoot, when set, overrides RepoRoot+scenario resolution (used by
	// tests and when the analysis runs against an explicit path).
	ScenarioRoot string
}

// Device Control's performance.trace.v1 names a React component by the first
// 128 bits of SHA-256 of its identifier. A single source walk resolves both
// native names in historical traces and opaque references in new captures.
func (l SourceLocator) Resolve(scenario string, components []ComponentTiming) {
	pending := make(map[string]int, len(components))
	for i, c := range components {
		if c.Definition == "" && c.Component != "" {
			pending[c.Component] = i
		}
	}
	if len(pending) == 0 {
		return
	}
	root := l.ScenarioRoot
	if root == "" {
		if l.RepoRoot == "" || !filepath.IsLocal(scenario) || filepath.Base(scenario) != scenario || strings.HasPrefix(scenario, ".") {
			return
		}
		root = filepath.Join(l.RepoRoot, "scenarios", scenario)
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return
	}
	defer dir.Close()
	files := dir.FS()
	_ = fs.WalkDir(files, "ui/src", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if skipDir(d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if !isTSX(path) || !d.Type().IsRegular() {
			return nil
		}
		f, err := files.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
		for line := 1; sc.Scan(); line++ {
			for _, match := range declaration.FindAllStringSubmatch(sc.Text(), -1) {
				name := match[1] + match[2] + match[3]
				hash := sha256.Sum256([]byte(name))
				for _, key := range []string{name, "component-" + hex.EncodeToString(hash[:16])} {
					if i, ok := pending[key]; ok {
						components[i].Component = name
						components[i].Definition = path + ":" + strconv.Itoa(line)
						delete(pending, key)
					}
				}
				if len(pending) == 0 {
					return fs.SkipAll
				}
			}
		}
		return nil
	})
}

const identifier = "([A-Za-z_$][A-Za-z0-9_$]*)"

var declaration = regexp.MustCompile(
	"(?:^|\\b)(?:export\\s+)?(?:default\\s+)?" +
		"(?:function\\s+" + identifier +
		"|(?:const|let|var)\\s+" + identifier + "\\s*(?::[^=]+)?=\\s*(?:\\(|[A-Za-z_$]+\\s*=>|React\\.|memo\\(|forwardRef\\()" +
		"|class\\s+" + identifier + ")",
)

func isTSX(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".tsx", ".jsx", ".ts", ".js":
		return true
	}
	return false
}

func skipDir(name string) bool {
	switch name {
	case "node_modules", "dist", "build", ".vite", "coverage", "__tests__":
		return true
	}
	return false
}
