package sourcecontract

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// A contract binds behaviour, not prose. Documenting or reformatting an owner
// must not force a transition; that is the whole reason this kind exists.
func TestDigestIgnoresCommentsAndLayout(t *testing.T) {
	plain := fixture(t, map[string]string{"pkg/a.go": "package pkg\n\nfunc Where() string {\n\treturn \"state/data\"\n}\n"})
	documented := fixture(t, map[string]string{"pkg/a.go": "// Package pkg decides where state lives.\npackage pkg\n\n// Where returns the state root.\nfunc Where() string {\n\n\treturn   \"state/data\"\n}\n"})
	first, err := Digest(plain, []string{"pkg"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := Digest(documented, []string{"pkg"})
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("a comment or layout change moved the contract")
	}
}

func TestDigestBindsAStoredValue(t *testing.T) {
	before := fixture(t, map[string]string{"pkg/a.go": "package pkg\n\nconst Root = \"state/data\"\n"})
	after := fixture(t, map[string]string{"pkg/a.go": "package pkg\n\nconst Root = \"state/records\"\n"})
	first, err := Digest(before, []string{"pkg"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := Digest(after, []string{"pkg"})
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("a changed stored value did not move the contract")
	}
}

func TestDigestBindsABuildConstraint(t *testing.T) {
	linux := fixture(t, map[string]string{"pkg/a_linux.go": "//go:build linux\n\npackage pkg\n\nconst Root = \"state\"\n"})
	darwin := fixture(t, map[string]string{"pkg/a_linux.go": "//go:build darwin\n\npackage pkg\n\nconst Root = \"state\"\n"})
	first, err := Digest(linux, []string{"pkg"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := Digest(darwin, []string{"pkg"})
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("selecting a different target did not move the contract")
	}
}

func TestDigestRetainsEveryBuildConfiguration(t *testing.T) {
	root := fixture(t, map[string]string{
		"pkg/a_linux.go":  "package pkg\n\nconst Root = \"state\"\n",
		"pkg/a_darwin.go": "package pkg\n\nconst Root = \"other\"\n",
		"pkg/a_test.go":   "package pkg\n\nconst Root = \"test-only\"\n",
		"pkg/ignored.go":  "//go:build ignore\n\npackage pkg\n\nconst Root = \"never compiled\"\n",
	})
	with, err := Digest(root, []string{"pkg"})
	if err != nil {
		t.Fatal(err)
	}
	// The darwin file is part of the contract even when this machine is linux.
	if err := os.Remove(filepath.Join(root, "pkg", "a_darwin.go")); err != nil {
		t.Fatal(err)
	}
	without, err := Digest(root, []string{"pkg"})
	if err != nil {
		t.Fatal(err)
	}
	if with == without {
		t.Fatal("a platform-only source was not part of the inventory")
	}
	// A test file is not stored behaviour, and an unconditional ignore file is
	// never compiled, so editing them does not move the contract.
	for name, body := range map[string]string{
		"pkg/a_test.go":  "package pkg\n\nconst Root = \"different test\"\n",
		"pkg/ignored.go": "//go:build ignore\n\npackage pkg\n\nconst Root = \"still never compiled\"\n",
	} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	edited, err := Digest(root, []string{"pkg"})
	if err != nil {
		t.Fatal(err)
	}
	if edited != without {
		t.Fatal("a test or unconditionally-ignored file moved the contract")
	}
}

func TestDigestRejectsAnUnmatchedExclusion(t *testing.T) {
	root := fixture(t, map[string]string{"pkg/a.go": "package pkg\n"})
	if _, err := Digest(root, []string{"pkg", "!pkg/missing.go"}); err == nil {
		t.Fatal("accepted an exclusion that matched nothing")
	}
}

func TestDigestRejectsAnEmptyInventory(t *testing.T) {
	root := fixture(t, map[string]string{"pkg/a.go": "package pkg\n"})
	if _, err := Digest(root, []string{"pkg", "!pkg/a.go"}); err == nil {
		t.Fatal("accepted an inventory that excluded every source")
	}
}

func TestVerifyReportsTheFrozenAndCurrentDigests(t *testing.T) {
	root := fixture(t, map[string]string{"pkg/a.go": "package pkg\n\nconst Root = \"state\"\n"})
	digest, err := Digest(root, []string{"pkg"})
	if err != nil {
		t.Fatal(err)
	}
	contract := Contract{Owner: "fixture", Patterns: []string{"pkg"}, Digest: digest}
	if !contract.Valid() {
		t.Fatal("a complete contract was rejected")
	}
	contract.Digest = strings.Repeat("0", 64)
	err = VerifyAt(root, contract)
	if err == nil || !strings.Contains(err.Error(), "owner fixture source changed") {
		t.Fatalf("Verify = %v, want an actionable drift message", err)
	}
}

func TestDigestRejectsOverlappingPatterns(t *testing.T) {
	root := fixture(t, map[string]string{"pkg/a.go": "package pkg\n", "pkg/b.go": "package pkg\n"})
	if _, err := Digest(root, []string{"pkg", "pkg/a.go*"}); err == nil {
		t.Fatal("accepted one file selected by two patterns")
	}
}
