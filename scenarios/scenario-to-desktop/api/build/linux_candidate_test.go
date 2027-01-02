package build

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCandidateBuildRefusesDependencyRepairs(t *testing.T) {
	const command = "npm ci --no-audit --no-fund"
	runner := &mockCommandRunner{runs: []scriptedRun{{
		command: command, err: errors.New("exit status 1"),
		output: "npm error code EUSAGE\nnpm error npm ci package.json and package-lock.json are not in sync.\nnpm error Missing: example@1.0.0 from lock file",
	}}}
	store := NewStore()
	status := NewBuildStatus("id", "sample", t.TempDir(), []string{"linux-x64"}, time.Now())
	status.TemplateType = "candidate-source"
	store.Save(status)
	svc := NewService(WithStore(store), WithCommandRunner(runner))
	_, err := svc.runBuildStep(t.Context(), status.BuildID, "sample", status.OutputPath, "install", command)
	if err == nil || !strings.Contains(err.Error(), "pinned Electron lockfile") || len(runner.calls) != 1 {
		t.Fatalf("candidate attempted dependency repair: %v %v", runner.calls, err)
	}
}

func TestCandidateSignatureRequiresOneVerifiedManagedFingerprint(t *testing.T) {
	const line = "[GNUPG:] VALIDSIG SUBKEY 2026-12-26 1798322250 0 4 0 1 8 00 PRIMARY\n"
	if !verifiedLinuxSigner(line, "primary") || !verifiedLinuxSigner(line, "SUBKEY") {
		t.Fatal("refused the verified primary or signing key")
	}
	for _, status := range []string{line + line, "[GNUPG:] GOODSIG PRIMARY", strings.ReplaceAll(line, "PRIMARY", "OTHER"), "[GNUPG:] VALIDSIG PRIMARY"} {
		if verifiedLinuxSigner(status, "PRIMARY") {
			t.Fatalf("accepted %q", status)
		}
	}
}
