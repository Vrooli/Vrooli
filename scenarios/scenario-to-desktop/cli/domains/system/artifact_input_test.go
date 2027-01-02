package system

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
)

func TestValidationRefusesLinkedCandidateBeforeEvidence(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "inert")
	data := []byte("inert")
	if err := os.WriteFile(target, data, 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "candidate.unsupported")
	if err := os.Symlink(target, path); err != nil {
		if errors.Is(err, os.ErrPermission) {
			t.Skip("symbolic links unavailable")
		}
		t.Fatal(err)
	}
	out := filepath.Join(dir, "evidence.tar.gz")
	err := validateArtifact(path, fmt.Sprintf("sha256:%x", sha256.Sum256(data)), &domainv1.DesktopLaunchTrace{Profile: "normal"}, out, time.Now)
	if err == nil || !strings.Contains(err.Error(), "artifact_read_failed") {
		t.Fatalf("linked input reached validation: %v", err)
	}
	if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("evidence created for a linked input")
	}
}

func TestValidationBoundsInputBeforeHashing(t *testing.T) {
	for size, want := range map[int64]bool{0: false, 1: true, maxValidationArtifactBytes: true, maxValidationArtifactBytes + 1: false} {
		if validationSizeOK(size) != want {
			t.Fatalf("incorrect candidate size decision for %d", size)
		}
	}
}

func TestValidationDrainsButRefusesTruncatedSmokeLog(t *testing.T) {
	var log smokeLog
	log.Write([]byte("SMOKE_TEST_RESULT=passed"))
	if !log.passed() {
		t.Fatal("missing smoke confirmation")
	}
	p := make([]byte, maxSmokeLogBytes)
	for i := 0; i < 2; i++ {
		n, err := log.Write(p)
		if err != nil || n != len(p) || len(log.data) != maxSmokeLogBytes || log.passed() {
			t.Fatalf("truncation not enforced: wrote %d bytes, retained %d, err %v", n, len(log.data), err)
		}
	}
}
