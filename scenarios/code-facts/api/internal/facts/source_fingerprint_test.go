package facts

import (
	"os"
	"path/filepath"
	"testing"

	factsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
)

func TestSourceFingerprintForUnitUsesScopedGoPatterns(t *testing.T) {
	root := t.TempDir()
	writeFingerprintFixture(t, root, "go.mod", "module example.test/project\n")
	writeFingerprintFixture(t, root, "internal/owned/a.go", "package owned\nfunc A() {}\n")
	writeFingerprintFixture(t, root, "cmd/other/main.go", "package main\nfunc main() {}\n")
	unit := &factsv1.ParseUnit{
		RootPath: root, Language: "go", PackagePatterns: []string{"./internal/..."},
		Status: factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN,
	}

	before, _ := sourceFingerprintForUnit(unit)
	writeFingerprintFixture(t, root, "cmd/other/main.go", "package main\nfunc main() { println(1) }\n")
	afterOutsideChange, _ := sourceFingerprintForUnit(unit)
	if before != afterOutsideChange {
		t.Fatal("unrelated source change invalidated a scoped Go source fingerprint")
	}
	writeFingerprintFixture(t, root, "internal/owned/a.go", "package owned\nfunc A() { println(1) }\n")
	afterInsideChange, _ := sourceFingerprintForUnit(unit)
	if before == afterInsideChange {
		t.Fatal("source change inside the selected Go package pattern did not invalidate fingerprint")
	}
}

func TestSourceFingerprintUsesScopedGoPatterns(t *testing.T) {
	root := t.TempDir()
	writeFingerprintFixture(t, root, "go.mod", "module example.test/project\n")
	writeFingerprintFixture(t, root, "internal/owned/a.go", "package owned\nfunc A() {}\n")
	writeFingerprintFixture(t, root, "cmd/other/main.go", "package main\nfunc main() {}\n")
	target := &factsv1.TargetContext{RootPath: root}
	unit := &factsv1.ParseUnit{
		RootPath: root, Language: "go", PackagePatterns: []string{"./internal/..."},
		Status: factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN,
	}

	before, _ := sourceFingerprint(target, []*factsv1.ParseUnit{unit})
	writeFingerprintFixture(t, root, "cmd/other/main.go", "package main\nfunc main() { println(1) }\n")
	afterOutsideChange, _ := sourceFingerprint(target, []*factsv1.ParseUnit{unit})
	if before != afterOutsideChange {
		t.Fatal("unrelated source change invalidated target fingerprint")
	}
	writeFingerprintFixture(t, root, "internal/owned/a.go", "package owned\nfunc A() { println(1) }\n")
	afterInsideChange, _ := sourceFingerprint(target, []*factsv1.ParseUnit{unit})
	if before == afterInsideChange {
		t.Fatal("source change inside the selected Go package pattern did not invalidate target fingerprint")
	}
}

func TestReusableTargetFingerprintMatchesSingleUnitScope(t *testing.T) {
	root := t.TempDir()
	writeFingerprintFixture(t, root, "go.mod", "module example.test/project\n")
	writeFingerprintFixture(t, root, "internal/owned/a.go", "package owned\nfunc A() {}\n")
	writeFingerprintFixture(t, root, "docs/concepts/DOMAINS.md", "# Domains\n")
	unit := &factsv1.ParseUnit{
		RootPath: root, ConfigPath: filepath.Join(root, "go.mod"), Language: "go",
		PackagePatterns: []string{"./..."}, Status: factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN,
	}
	target := &factsv1.TargetContext{RootPath: root}
	if got := reusableSourceFingerprintUnit(target, []*factsv1.ParseUnit{unit}); got != unit {
		t.Fatalf("reusable unit = %p, want %p", got, unit)
	}
	targetHash, targetConfigHash := sourceFingerprint(target, []*factsv1.ParseUnit{unit})
	unitHash, unitConfigHash := sourceFingerprintForUnit(unit)
	if targetHash != unitHash || targetConfigHash == unitConfigHash {
		t.Fatalf("expected reusable source hash with target-wide config scope: target=(%s,%s), unit=(%s,%s)", targetHash, targetConfigHash, unitHash, unitConfigHash)
	}
	if got := sourceConfigFingerprintForUnit(unit); got != unitConfigHash {
		t.Fatalf("unit config hash = %s, sourceFingerprintForUnit config hash = %s", got, unitConfigHash)
	}
	writeFingerprintFixture(t, root, "internal/owned/a.go", "package owned\nfunc A() { println(1) }\n")
	changedTargetHash, _ := sourceFingerprint(target, []*factsv1.ParseUnit{unit})
	if changedTargetHash == targetHash {
		t.Fatal("target source hash did not remain fresh after source content changed")
	}
}

func TestReusableTargetFingerprintRequiresOneSameRootProvenUnit(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir()
	target := &factsv1.TargetContext{RootPath: root}
	unit := &factsv1.ParseUnit{RootPath: root, Status: factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN}
	trailingSeparatorTarget := &factsv1.TargetContext{RootPath: root + string(os.PathSeparator)}
	if got := reusableSourceFingerprintUnit(trailingSeparatorTarget, []*factsv1.ParseUnit{unit}); got != nil {
		t.Fatalf("trailing-separator target returned reusable unit %p", got)
	}
	if got := reusableSourceFingerprintUnit(target, []*factsv1.ParseUnit{unit, {RootPath: other, Status: factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN}}); got != nil {
		t.Fatalf("multiple units returned reusable unit %p", got)
	}
	unit.RootPath = other
	if got := reusableSourceFingerprintUnit(target, []*factsv1.ParseUnit{unit}); got != nil {
		t.Fatalf("different-root unit returned reusable unit %p", got)
	}
	unit.RootPath = root
	unit.Status = factsv1.EvidenceStatus_EVIDENCE_STATUS_UNSUPPORTED
	if got := reusableSourceFingerprintUnit(target, []*factsv1.ParseUnit{unit}); got != nil {
		t.Fatalf("unsupported unit returned reusable unit %p", got)
	}
}

func TestExactGoPackagePatternDoesNotFingerprintChildPackages(t *testing.T) {
	root := t.TempDir()
	writeFingerprintFixture(t, root, "go.mod", "module example.test/project\n")
	writeFingerprintFixture(t, root, "internal/owned/a.go", "package owned\nfunc A() {}\n")
	writeFingerprintFixture(t, root, "internal/owned/child/b.go", "package child\nfunc B() {}\n")
	unit := &factsv1.ParseUnit{
		RootPath: root, Language: "go", PackagePatterns: []string{"./internal/owned"},
		Status: factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN,
	}

	before, _ := sourceFingerprintForUnit(unit)
	writeFingerprintFixture(t, root, "internal/owned/child/b.go", "package child\nfunc B() { println(1) }\n")
	afterChildChange, _ := sourceFingerprintForUnit(unit)
	if before != afterChildChange {
		t.Fatal("child package change invalidated an exact Go package fingerprint")
	}
	writeFingerprintFixture(t, root, "internal/owned/a.go", "package owned\nfunc A() { println(1) }\n")
	afterPackageChange, _ := sourceFingerprintForUnit(unit)
	if before == afterPackageChange {
		t.Fatal("source change in the exact Go package did not invalidate fingerprint")
	}
}

func TestSourceRootsForUnitFallsBackForUnsupportedPatterns(t *testing.T) {
	root := t.TempDir()
	writeFingerprintFixture(t, root, "internal/a.go", "package internal\n")
	for _, pattern := range []string{"./...", "example.test/project/internal/...", "./internal/*"} {
		unit := &factsv1.ParseUnit{RootPath: root, Language: "go", PackagePatterns: []string{pattern}}
		roots := sourceRootsForUnit(unit)
		if !roots[filepath.Clean(root)] {
			t.Errorf("pattern %q should conservatively fingerprint module root, got %#v", pattern, roots)
		}
	}
}

func writeFingerprintFixture(t *testing.T, root, relative, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
