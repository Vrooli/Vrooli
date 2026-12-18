package targetmodel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEveryReadinessIdentityHasAnEmitter(t *testing.T) {
	workingDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("resolve package working directory: %v", err)
	}
	root := filepath.Clean(filepath.Join(workingDir, "../../.."))
	identities := map[string]string{
		"ReadinessRegistry": ReadinessRegistry, "ReadinessHeartbeat": ReadinessHeartbeat,
		"ReadinessChannel": ReadinessChannel, "ReadinessProtocol": ReadinessProtocol,
		"ReadinessDispatch": ReadinessDispatch, "ReadinessBridgeScope": ReadinessBridgeScope,
		"ReadinessSessionSupport": ReadinessSessionSupport,
	}
	seen := make(map[string]bool, len(identities))
	// Emitters live in scenario consumers. Restrict the walk to Go source under
	// scenarios so this check stays fast and does not parse unrelated generated
	// or vendored modules in the repository.
	err = filepath.WalkDir(filepath.Join(root, "scenarios"), func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			name := entry.Name()
			if strings.HasPrefix(name, ".") || name == "vendor" || name == "node_modules" || name == "build" || name == "dist" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "model.go") || strings.HasSuffix(entry.Name(), "emitter_conformance_test.go") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		for name := range identities {
			if strings.Contains(string(raw), "targetmodel."+name) {
				seen[name] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, identity := range identities {
		if !seen[name] {
			t.Errorf("readiness identity %q (%s) has no emitter", name, identity)
		}
	}
}
