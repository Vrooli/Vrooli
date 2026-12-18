package modelstray

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	"image-tools/internal/disktest"
)

type deniedCopyDisk struct{}

func (deniedCopyDisk) ReserveDiskJob(context.Context, sharedcapacity.DiskJobRequest) (sharedcapacity.DiskJobLease, error) {
	return nil, errors.New("disk busy")
}

func TestCrossFilesystemCopyRequiresAdmissionAndRetainsSource(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "source")
	dst := filepath.Join(root, "managed", "copy")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "weights"), []byte("verified weights"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := copyAcrossFilesystems(context.Background(), src, dst, nil); err == nil {
		t.Fatal("copy started without disk admission")
	}
	if _, err := os.Lstat(dst); !os.IsNotExist(err) {
		t.Fatalf("unadmitted copy created destination: %v", err)
	}
	if err := copyAcrossFilesystems(context.Background(), src, dst, deniedCopyDisk{}); err == nil || !strings.Contains(err.Error(), "disk busy") {
		t.Fatalf("denied disk admission: %v", err)
	}
	if _, err := os.Lstat(dst); !os.IsNotExist(err) {
		t.Fatalf("denied copy created destination: %v", err)
	}
	ledger := &disktest.Ledger{}
	if err := copyAcrossFilesystems(context.Background(), src, dst, ledger); err != nil {
		t.Fatal(err)
	}
	if err := verifyTreeSubset(context.Background(), src, dst); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(src, "weights")); err != nil {
		t.Fatalf("original was removed: %v", err)
	}
	receipts, err := ledger.ListDiskJobs(context.Background(), "image-tools:stray-adopt", false)
	if err != nil || len(receipts) != 1 || receipts[0].Status != "completed" {
		t.Fatalf("receipts=%+v err=%v", receipts, err)
	}
	if entries, err := os.ReadDir(filepath.Dir(dst)); err != nil || len(entries) != 1 {
		t.Fatalf("scratch left behind: %v %v", entries, err)
	}
}

func TestCrossFilesystemCopyKeepsRelativeCacheLinksValid(t *testing.T) {
	root := t.TempDir()
	src, dst := filepath.Join(root, "source"), filepath.Join(root, "managed", "copy")
	if err := os.MkdirAll(filepath.Join(src, "blobs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, "snapshots", "rev"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "blobs", "abc"), []byte("weights"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "..", "blobs", "abc"), filepath.Join(src, "snapshots", "rev", "weight")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := copyAcrossFilesystems(context.Background(), src, dst, &disktest.Ledger{}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dst, "snapshots", "rev", "weight"))
	if err != nil || string(data) != "weights" {
		t.Fatalf("managed link = %q, %v", data, err)
	}
}

func TestCrossFilesystemCopyDoesNotOverwriteOrExceedBound(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "source")
	dst := filepath.Join(root, "destination")
	if err := os.WriteFile(src, []byte("source data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := copyAcrossFilesystems(context.Background(), src, dst, &disktest.Ledger{}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("existing destination: %v", err)
	}
	data, err := os.ReadFile(dst)
	if err != nil || string(data) != "existing" {
		t.Fatalf("destination changed: %q %v", data, err)
	}
	if err := copyTreeBounded(context.Background(), src, filepath.Join(root, "bounded"), 3, 1); err == nil || !strings.Contains(err.Error(), "reserved copy size") {
		t.Fatalf("growing copy: %v", err)
	}
	if err := copyTreeBounded(context.Background(), src, filepath.Join(root, "no-entry"), 100, 0); err == nil || !strings.Contains(err.Error(), "reserved entry count") {
		t.Fatalf("growing entry count: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := copyAcrossFilesystems(ctx, src, filepath.Join(root, "canceled"), &disktest.Ledger{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled copy: %v", err)
	}
}

func TestRenameNoReplacePreservesExistingDestination(t *testing.T) {
	root := t.TempDir()
	src, dst := filepath.Join(root, "source"), filepath.Join(root, "target")
	if err := os.WriteFile(src, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := renameNoReplace(src, dst); err == nil {
		t.Fatal("overwrote destination")
	}
	for path, want := range map[string]string{src: "original", dst: "existing"} {
		b, err := os.ReadFile(path)
		if err != nil || string(b) != want {
			t.Fatalf("%s = %q, %v", path, b, err)
		}
	}
}

func TestVerifyTreeSubsetRefusesSameDirectoryAlias(t *testing.T) {
	root := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := verifyTreeSubset(context.Background(), alias, root); err == nil || !strings.Contains(err.Error(), "same filesystem object") {
		t.Fatalf("same-directory alias was accepted: %v", err)
	}
}

func TestVerifyTreeSubsetRejectsManagedLinkIntoSource(t *testing.T) {
	root := t.TempDir()
	src, dst := filepath.Join(root, "source"), filepath.Join(root, "managed")
	for _, dir := range []string{src, dst} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{src, dst} {
		if err := os.WriteFile(filepath.Join(dir, "weights"), []byte("weights"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{src, dst} {
		if err := os.Symlink(filepath.Join(src, "weights"), filepath.Join(dir, "link")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
	}
	if err := verifyTreeSubset(context.Background(), src, dst); err == nil || !strings.Contains(err.Error(), "points into the source tree") {
		t.Fatalf("managed link into source was accepted: %v", err)
	}
}

func TestVerifyTreeSubsetRejectsNestedManagedDirectory(t *testing.T) {
	src := t.TempDir()
	dst := filepath.Join(src, "managed")
	if err := os.Mkdir(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := verifyTreeSubset(context.Background(), src, dst); err == nil || !strings.Contains(err.Error(), "inside the source tree") {
		t.Fatalf("nested managed directory was accepted: %v", err)
	}
}
