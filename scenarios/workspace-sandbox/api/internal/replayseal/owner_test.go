package replayseal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
)

func TestOwnerCreatesIdempotentOwnerResolvedSealAndDetectsTamper(t *testing.T) {
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "fix.go"), []byte("package sample\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sealRoot := filepath.Join(t.TempDir(), "seals")
	owner, err := NewOwner(sealRoot, func(_ context.Context, sandboxID string) (string, error) {
		if sandboxID != "sandbox-1" {
			t.Fatalf("unexpected sandbox id: %s", sandboxID)
		}
		return workspace, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = removeSealedTree(sealRoot) })
	first, err := owner.Create(context.Background(), "sandbox-1", "case-1", RoleCandidate)
	if err != nil {
		t.Fatal(err)
	}
	second, err := owner.Create(context.Background(), "sandbox-1", "case-1", RoleCandidate)
	if err != nil {
		t.Fatalf("idempotent retry failed: %v", err)
	}
	if first.Digest == "" || first.Digest != second.Digest || first.Files != 1 || first.Bytes == 0 {
		t.Fatalf("unexpected seal identities: first=%+v second=%+v", first, second)
	}
	if err := os.WriteFile(filepath.Join(workspace, "fix.go"), []byte("package changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	retried, err := owner.Create(context.Background(), "sandbox-1", "case-1", RoleCandidate)
	if err != nil || retried.Digest != first.Digest {
		t.Fatalf("changed candidate retry = %+v err=%v; want original immutable seal %s", retried, err, first.Digest)
	}
	if _, err := owner.Create(context.Background(), "sandbox-2", "case-1", RoleCandidate); !errors.Is(err, ErrAlreadySealed) {
		t.Fatalf("different source sandbox retry error = %v, want ErrAlreadySealed", err)
	}
	root, err := owner.Resolve("case-1", RoleCandidate, first.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.Verify("case-1", RoleCandidate, first.Digest); err != nil {
		t.Fatalf("fresh seal did not verify: %v", err)
	}
	file := filepath.Join(root, "fix.go")
	if err := os.Chmod(file, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("package tampered\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := owner.Verify("case-1", RoleCandidate, first.Digest); !errors.Is(err, ErrTampered) {
		t.Fatalf("tamper verification error = %v, want ErrTampered", err)
	}
}

func TestOwnerReadsOnlyBoundedCleanCandidateFiles(t *testing.T) {
	workspace := t.TempDir()
	want := []byte("package sample\n")
	if err := os.WriteFile(filepath.Join(workspace, "fix.go"), want, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "second.go"), []byte("package sample\n// second file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sealRoot := filepath.Join(t.TempDir(), "seals")
	owner, err := NewOwner(sealRoot, func(_ context.Context, sandboxID string) (string, error) {
		return workspace, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = removeSealedTree(sealRoot) })
	candidate, err := owner.Create(context.Background(), "sandbox-candidate", "case-read", RoleCandidate)
	if err != nil {
		t.Fatal(err)
	}
	body, digest, err := owner.ReadCandidateFile("case-read", candidate.Digest, "fix.go")
	wantHash := sha256.Sum256(want)
	if err != nil || string(body) != string(want) || digest != hex.EncodeToString(wantHash[:]) {
		t.Fatalf("candidate file = %q digest=%q err=%v", body, digest, err)
	}
	page, err := owner.ReadCandidateFiles("case-read", candidate.Digest, []string{"fix.go", "second.go"})
	if err != nil || len(page) != 2 || page[0].SHA256 != digest || page[1].Path != "second.go" {
		t.Fatalf("candidate page = %+v err=%v", page, err)
	}
	if _, err := owner.ReadCandidateFiles("case-read", candidate.Digest, []string{"fix.go", "fix.go"}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("duplicate page path error = %v, want ErrInvalidInput", err)
	}
	tooMany := make([]string, maxReviewPageFiles+1)
	for i := range tooMany {
		tooMany[i] = "fix.go"
	}
	if _, err := owner.ReadCandidateFiles("case-read", candidate.Digest, tooMany); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("oversized file page error = %v, want ErrInvalidInput", err)
	}
	for _, path := range []string{"../fix.go", "sub/../fix.go", "/etc/passwd", "."} {
		if _, _, err := owner.ReadCandidateFile("case-read", candidate.Digest, path); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("path %q error = %v, want ErrInvalidInput", path, err)
		}
	}
	if _, _, err := owner.ReadCandidateFile("case-read", "not-a-digest", "fix.go"); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("invalid digest error = %v, want ErrInvalidInput", err)
	}
	if _, _, err := owner.ReadCandidateFile("../case-read", candidate.Digest, "fix.go"); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("invalid case error = %v, want ErrInvalidInput", err)
	}
	if _, _, err := owner.ReadCandidateFile("case-read", candidate.Digest, ".vrooli-replay-seal.json"); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("manifest access error = %v, want ErrInvalidInput", err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "large.bin"), make([]byte, (2<<20)+1), 0o600); err != nil {
		t.Fatal(err)
	}
	large, err := owner.Create(context.Background(), "sandbox-large", "case-large", RoleCandidate)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := owner.ReadCandidateFile("case-large", large.Digest, "large.bin"); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("oversized candidate file error = %v, want ErrInvalidInput", err)
	}
	sealedRoot, err := owner.Resolve("case-read", RoleCandidate, candidate.Digest)
	if err != nil {
		t.Fatal(err)
	}
	sealedFile := filepath.Join(sealedRoot, "fix.go")
	if err := os.Chmod(sealedFile, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sealedFile, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := owner.ReadCandidateFile("case-read", candidate.Digest, "fix.go"); !errors.Is(err, ErrTampered) {
		t.Errorf("tampered candidate read error = %v, want ErrTampered", err)
	}
}

func TestOwnerReadsCandidatePagesConcurrently(t *testing.T) {
	workspace := t.TempDir()
	for i := 0; i < 8; i++ {
		path := filepath.Join(workspace, fmt.Sprintf("page-%d.go", i))
		if err := os.WriteFile(path, []byte(fmt.Sprintf("package page\n// %d\n", i)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sealRoot := filepath.Join(t.TempDir(), "seals")
	owner, err := NewOwner(sealRoot, func(_ context.Context, _ string) (string, error) { return workspace, nil })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = removeSealedTree(sealRoot) })
	sealed, err := owner.Create(context.Background(), "sandbox-reader-concurrency", "case-reader-concurrency", RoleCandidate)
	if err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	errCh := make(chan error, 8)
	for i := 0; i < 8; i++ {
		group.Add(1)
		go func(i int) {
			defer group.Done()
			path := fmt.Sprintf("page-%d.go", i)
			files, err := owner.ReadCandidateFiles("case-reader-concurrency", sealed.Digest, []string{path})
			if err != nil {
				errCh <- err
				return
			}
			want := fmt.Sprintf("package page\n// %d\n", i)
			if len(files) != 1 || files[0].Path != path || string(files[0].Bytes) != want {
				errCh <- fmt.Errorf("read %s returned unexpected content", path)
			}
		}(i)
	}
	group.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}
}

func TestOwnerRejectsCandidatePageOverAggregateByteBound(t *testing.T) {
	workspace := t.TempDir()
	paths := make([]string, 5)
	for i := range paths {
		paths[i] = fmt.Sprintf("large-%d.bin", i)
		if err := os.WriteFile(filepath.Join(workspace, paths[i]), make([]byte, 1700<<10), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sealRoot := filepath.Join(t.TempDir(), "seals")
	owner, err := NewOwner(sealRoot, func(_ context.Context, _ string) (string, error) { return workspace, nil })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = removeSealedTree(sealRoot) })
	sealed, err := owner.Create(context.Background(), "sandbox-reader-page-bound", "case-reader-page-bound", RoleCandidate)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.ReadCandidateFiles("case-reader-page-bound", sealed.Digest, paths); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("aggregate page byte error = %v, want ErrInvalidInput", err)
	}
}

func BenchmarkOwnerReadCandidateFile(b *testing.B) {
	for _, fileCount := range []int{16, 128, 512} {
		b.Run(strconv.Itoa(fileCount)+"_sealed_files", func(b *testing.B) {
			workspace := b.TempDir()
			for i := 0; i < fileCount; i++ {
				name := filepath.Join(workspace, fmt.Sprintf("file-%06d.dat", i))
				if err := os.WriteFile(name, make([]byte, 256), 0o600); err != nil {
					b.Fatal(err)
				}
			}
			sealRoot := filepath.Join(b.TempDir(), "seals")
			owner, err := NewOwner(sealRoot, func(_ context.Context, _ string) (string, error) { return workspace, nil })
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() { _ = removeSealedTree(sealRoot) })
			sealed, err := owner.Create(context.Background(), "sandbox-benchmark", "case-benchmark", RoleCandidate)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportMetric(float64(fileCount), "sealed-files/read")
			b.ReportMetric(float64(sealed.Bytes), "sealed-bytes")
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, _, err := owner.ReadCandidateFile("case-benchmark", sealed.Digest, "file-000000.dat"); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkOwnerReadCandidateFilesBatch(b *testing.B) {
	workspace := b.TempDir()
	for i := 0; i < 512; i++ {
		name := filepath.Join(workspace, fmt.Sprintf("file-%06d.dat", i))
		if err := os.WriteFile(name, make([]byte, 256), 0o600); err != nil {
			b.Fatal(err)
		}
	}
	sealRoot := filepath.Join(b.TempDir(), "seals")
	owner, err := NewOwner(sealRoot, func(_ context.Context, _ string) (string, error) { return workspace, nil })
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = removeSealedTree(sealRoot) })
	sealed, err := owner.Create(context.Background(), "sandbox-benchmark-batch", "case-benchmark-batch", RoleCandidate)
	if err != nil {
		b.Fatal(err)
	}
	paths := make([]string, 16)
	for i := range paths {
		paths[i] = fmt.Sprintf("file-%06d.dat", i)
	}
	b.ReportMetric(512, "sealed-files/read")
	b.ReportMetric(float64(len(paths)), "files/page")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := owner.ReadCandidateFiles("case-benchmark-batch", sealed.Digest, paths); err != nil {
			b.Fatal(err)
		}
	}
}
