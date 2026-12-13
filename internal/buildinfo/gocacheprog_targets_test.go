package buildinfo

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The build-cache helper serves every go command once activated, so a stale
// helper must be detected. Its fingerprint must cover every repository package
// it links; the narrow target list is only correct while that holds.
func TestGoCacheProgramFingerprintCoversEveryLinkedRepositoryPackage(t *testing.T) {
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain not on PATH")
	}
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	list := exec.Command(goBin, "list", "-deps", "-json", "./cmd/vrooli-gocacheprog")
	list.Dir = root
	output, err := list.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	targets := FingerprintTargetsForExecutable("vrooli-gocacheprog")
	goSum, err := os.ReadFile(filepath.Join(root, "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	type module struct {
		Path    string  `json:"Path"`
		Version string  `json:"Version"`
		Dir     string  `json:"Dir"`
		Replace *module `json:"Replace"`
	}
	decoder := json.NewDecoder(bytes.NewReader(output))
	for {
		var pkg struct {
			Dir        string  `json:"Dir"`
			Standard   bool    `json:"Standard"`
			Incomplete bool    `json:"Incomplete"`
			Module     *module `json:"Module"`
			Error      *struct {
				Err string
			} `json:"Error"`
			DepsErrors []struct {
				Err string
			} `json:"DepsErrors"`
		}
		if err := decoder.Decode(&pkg); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			t.Fatalf("decode go list package: %v", err)
		}
		if pkg.Error != nil || pkg.Incomplete || len(pkg.DepsErrors) > 0 {
			t.Fatalf("go list returned incomplete package metadata: %+v", pkg)
		}
		if pkg.Standard {
			continue
		}
		dir := pkg.Dir
		rel, err := filepath.Rel(root, dir)
		if err != nil {
			t.Errorf("resolve helper dependency %s: %v", dir, err)
			continue
		}
		if strings.HasPrefix(rel, "..") {
			if pkg.Module == nil || pkg.Module.Path == "" || pkg.Module.Version == "" {
				t.Errorf("helper links unversioned external package directory %s with no module authority", dir)
				continue
			}
			if pkg.Module.Replace != nil && pkg.Module.Replace.Version == "" {
				t.Errorf("helper links local replacement module %s from %s outside the repository; its files are not covered by the helper receipt", pkg.Module.Path, pkg.Module.Replace.Path)
				continue
			}
			moduleSum := []byte(pkg.Module.Path + " " + pkg.Module.Version + " ")
			moduleGoModSum := []byte(pkg.Module.Path + " " + pkg.Module.Version + "/go.mod ")
			if !bytes.Contains(goSum, moduleSum) && !bytes.Contains(goSum, moduleGoModSum) {
				t.Errorf("external helper module %s@%s is absent from go.sum authority", pkg.Module.Path, pkg.Module.Version)
			}
			continue
		}
		covered := false
		for _, target := range targets {
			if rel == target || strings.HasPrefix(rel, target+string(filepath.Separator)) {
				covered = true
			}
		}
		if !covered {
			t.Errorf("helper links %s, which its fingerprint targets %v do not cover", rel, targets)
		}
	}
}
