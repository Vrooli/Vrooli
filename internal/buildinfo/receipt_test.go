package buildinfo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExecutableFingerprintReceiptPreservesCanonicalRootCLIFingerprint(t *testing.T) {
	root := t.TempDir()
	write := func(name, contents string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("cmd/vrooli/main.go", "package main\n")
	write("internal/cli.go", "package internal\n")
	write("go.mod", "module example.test/vrooli\n")

	want, err := ComputeSourceFingerprintForPaths(root, FingerprintTargetsForExecutable("vrooli")...)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := ComputeExecutableFingerprintReceipt(root, "vrooli")
	if err != nil {
		t.Fatal(err)
	}
	if !receipt.Valid() || !receipt.MatchesExecutable("vrooli") {
		t.Fatalf("receipt does not identify vrooli: %#v", receipt)
	}
	if got := receipt.Fingerprint(); got != want {
		t.Fatalf("receipt fingerprint = %q, want legacy fingerprint %q", got, want)
	}
	if receipt.MatchesExecutable("vrooli-api") {
		t.Fatal("root CLI receipt matched a different executable policy")
	}

	write("internal/cli.go", "package internal\n// changed\n")
	changed, err := ComputeExecutableFingerprintReceipt(root, "vrooli")
	if err != nil {
		t.Fatal(err)
	}
	if changed.Fingerprint() == receipt.Fingerprint() {
		t.Fatal("receipt did not change when a canonical source input changed")
	}
}

func TestSidecarReceiptRetainsLegacyDigestFormatAndChecksArtifactName(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vrooli")
	if err := os.WriteFile(path, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	receipt, err := NewExecutableFingerprintReceipt("vrooli", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteSidecarReceipt(path, receipt); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(path + ".fp")
	if err != nil {
		t.Fatal(err)
	}
	if string(contents) != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n" {
		t.Fatalf("sidecar = %q, want legacy digest line", contents)
	}
	if !SidecarMatchesReceipt(path, receipt) {
		t.Fatal("matching receipt did not verify the sidecar")
	}
	apiReceipt, err := NewExecutableFingerprintReceipt("vrooli-api", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	if err != nil {
		t.Fatal(err)
	}
	if SidecarMatchesReceipt(path, apiReceipt) {
		t.Fatal("sidecar verification accepted a receipt for another executable")
	}
	if err := WriteSidecarReceipt(path, apiReceipt); err == nil {
		t.Fatal("sidecar writer accepted a receipt for another executable")
	}
}
