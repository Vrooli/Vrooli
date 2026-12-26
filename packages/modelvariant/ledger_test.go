package modelvariant

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestListForInspectionReturnsOnlyStrictlyValidRecords(t *testing.T) {
	ctx := context.Background()
	store, err := NewFileStore(filepath.Join(t.TempDir(), "ledger"))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := BuildPlan(testBuildInput(t, KindLoRASFT, time.Now().UTC()))
	if err != nil {
		t.Fatal(err)
	}
	valid, err := NewRecord(plan, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, valid); err != nil {
		t.Fatal(err)
	}

	badDigest := valid
	badDigest.JobID = "job-bad-digest"
	badDigest.Plan.JobID = badDigest.JobID
	// Keep the original plan digest to model the observed corruption.
	badDigestPath := filepath.Join(store.jobsDir(), badDigest.JobID+".json")
	writeLedgerFixture(t, badDigestPath, badDigest)
	if err := os.WriteFile(filepath.Join(store.jobsDir(), "job-malformed.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}

	jobs, issues, err := store.ListForInspection(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].JobID != valid.JobID {
		t.Fatalf("trusted jobs = %#v", jobs)
	}
	if len(issues) != 2 {
		t.Fatalf("issues = %#v", issues)
	}
	joined := issues[0].File + " " + issues[0].Error + " " + issues[1].File + " " + issues[1].Error
	if !strings.Contains(joined, "job-bad-digest.json") || !strings.Contains(joined, "plan digest") || !strings.Contains(joined, "job-malformed.json") {
		t.Fatalf("issues do not identify invalid entries: %q", joined)
	}

	if _, err := store.List(ctx); err == nil {
		t.Fatal("strict List accepted an invalid ledger file")
	}
}

func writeLedgerFixture(t *testing.T, path string, record JobRecord) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
}
