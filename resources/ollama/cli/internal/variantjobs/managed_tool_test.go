package variantjobs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestVerifyManagedToolPinRequiresExactOwnerReceiptAndFile(t *testing.T) {
	fixture := newManagedToolFixture(t)
	if err := VerifyManagedToolPin(fixture.pin, fixture.root); err != nil {
		t.Fatalf("valid managed quantizer pin rejected: %v", err)
	}

	t.Run("stale receipt digest", func(t *testing.T) {
		pin := fixture.pin
		pin.BuildReceiptSHA = digestOther
		if err := VerifyManagedToolPin(pin, fixture.root); err == nil {
			t.Fatal("stale active-build receipt digest accepted")
		}
	})
	t.Run("wrong source commit", func(t *testing.T) {
		f := newManagedToolFixture(t)
		bad := f.receipt
		bad.SourceCommit = "1111111111111111111111111111111111111111"
		writeManagedBuildReceipt(t, f.receiptPath, bad)
		pin := pinForManagedReceipt(t, f.root, bad, f.toolPath, f.toolBytes)
		pin.Revision = f.pin.Revision
		if err := VerifyManagedToolPin(pin, f.root); err == nil {
			t.Fatal("build receipt with a different source commit accepted")
		}
	})
	t.Run("wrong build options", func(t *testing.T) {
		f := newManagedToolFixture(t)
		bad := f.receipt
		bad.BuildOptions += ";GGML_CUDA=ON"
		writeManagedBuildReceipt(t, f.receiptPath, bad)
		pin := pinForManagedReceipt(t, f.root, bad, f.toolPath, f.toolBytes)
		if err := VerifyManagedToolPin(pin, f.root); err == nil {
			t.Fatal("build receipt with different build options accepted")
		}
	})
	t.Run("duplicate quantizer entries", func(t *testing.T) {
		f := newManagedToolFixture(t)
		bad := f.receipt
		bad.Tools = append(bad.Tools, bad.Tools[0])
		writeManagedBuildReceipt(t, f.receiptPath, bad)
		pin := pinForManagedReceipt(t, f.root, bad, f.toolPath, f.toolBytes)
		if err := VerifyManagedToolPin(pin, f.root); err == nil {
			t.Fatal("duplicate quantizer tool entries accepted")
		}
	})
	t.Run("incomplete owner build receipt", func(t *testing.T) {
		f := newManagedToolFixture(t)
		bad := f.receipt
		bad.DiskJob.Status = "active"
		writeManagedBuildReceipt(t, f.receiptPath, bad)
		pin := pinForManagedReceipt(t, f.root, bad, f.toolPath, f.toolBytes)
		if err := VerifyManagedToolPin(pin, f.root); err == nil {
			t.Fatal("build receipt with an unsettled DiskJob accepted")
		}
	})
	t.Run("ambient path", func(t *testing.T) {
		f := newManagedToolFixture(t)
		pin := f.pin
		pin.BinaryPath = filepath.Join(t.TempDir(), "llama-quantize")
		if err := VerifyManagedToolPin(pin, f.root); err == nil {
			t.Fatal("ambient quantizer path accepted")
		}
	})
	t.Run("server binary path", func(t *testing.T) {
		f := newManagedToolFixture(t)
		serverPath := filepath.Join(filepath.Dir(f.toolPath), "llama-server")
		if err := os.WriteFile(serverPath, f.toolBytes, 0o700); err != nil {
			t.Fatal(err)
		}
		bad := f.receipt
		bad.BinaryPath = serverPath
		bad.Tools[0].Path = serverPath
		writeManagedBuildReceipt(t, f.receiptPath, bad)
		pin := pinForManagedReceipt(t, f.root, bad, serverPath, f.toolBytes)
		if err := VerifyManagedToolPin(pin, f.root); err == nil {
			t.Fatal("llama-server path accepted as the quantizer")
		}
	})
	t.Run("changed binary bytes", func(t *testing.T) {
		f := newManagedToolFixture(t)
		if err := os.WriteFile(f.toolPath, []byte("changed quantizer"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := VerifyManagedToolPin(f.pin, f.root); err == nil {
			t.Fatal("changed quantizer bytes accepted")
		}
	})
}

func TestVerifyPlanToolBuildReceiptsFailsClosedWithoutManagedRoot(t *testing.T) {
	plan := Plan{Steps: []Step{{ID: "q4", Operation: "quantize", Tool: ToolPin{Name: "llama-quantize"}}}}
	if err := VerifyPlanToolBuildReceipts(plan, ""); err == nil {
		t.Fatal("quantizer plan without managed resource data directory accepted")
	}
	plan.Steps[0].Tool.Name = "ambient-quantizer"
	if err := VerifyPlanToolBuildReceipts(plan, t.TempDir()); err == nil {
		t.Fatal("quantizer plan with an unowned executable accepted")
	}
}

type managedToolFixture struct {
	root        string
	receiptPath string
	toolPath    string
	toolBytes   []byte
	receipt     managedBuildReceipt
	pin         ToolPin
}

func newManagedToolFixture(t *testing.T) managedToolFixture {
	t.Helper()
	root := t.TempDir()
	toolPath := filepath.Join(root, "runtime", "builds", "fixture", "build", "bin", "llama-quantize")
	if err := os.MkdirAll(filepath.Dir(toolPath), 0o700); err != nil {
		t.Fatal(err)
	}
	toolBytes := []byte("fixture quantizer bytes")
	if err := os.WriteFile(toolPath, toolBytes, 0o700); err != nil {
		t.Fatal(err)
	}
	toolSHA := sha256.Sum256(toolBytes)
	receiptPath := filepath.Join(root, "runtime", "active-build.json")
	receipt := managedBuildReceipt{
		Schema: "llama-cpp-server.runtime-build/v1", Status: "ready", SourceRepo: llamaCPPSourceRepo, SourceCommit: commitBase,
		SourceTree: commitBase, SourceClean: true, BuildOptions: llamaCPPBuildOptions, BinaryPath: filepath.Join(root, "runtime", "builds", "fixture", "build", "bin", "llama-server"), DiskJob: managedDiskJobRef{ID: "disk-1", Status: "completed"},
		Tools: []managedBuildToolRef{{Name: "llama-quantize", Path: toolPath, SHA256: hex.EncodeToString(toolSHA[:]), Bytes: int64(len(toolBytes)), SourceRepo: llamaCPPSourceRepo, SourceCommit: commitBase, BuildOptions: llamaCPPBuildOptions}},
	}
	writeManagedBuildReceipt(t, receiptPath, receipt)
	return managedToolFixture{root: root, receiptPath: receiptPath, toolPath: toolPath, toolBytes: toolBytes, receipt: receipt, pin: pinForManagedReceipt(t, root, receipt, toolPath, toolBytes)}
}

func pinForManagedReceipt(t *testing.T, root string, receipt managedBuildReceipt, toolPath string, toolBytes []byte) ToolPin {
	t.Helper()
	data, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	receiptSHA := sha256.Sum256(data)
	toolSHA := sha256.Sum256(toolBytes)
	return ToolPin{
		Name: "llama-quantize", Revision: receipt.SourceCommit, BinarySHA256: hex.EncodeToString(toolSHA[:]), BinaryBytes: int64(len(toolBytes)), BinaryPath: toolPath,
		SourceRepo: receipt.SourceRepo, BuildOptions: receipt.BuildOptions, BuildReceiptRef: filepath.Join(root, "runtime", "active-build.json"), BuildReceiptSHA: hex.EncodeToString(receiptSHA[:]),
	}
}

func writeManagedBuildReceipt(t *testing.T, path string, receipt managedBuildReceipt) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}
