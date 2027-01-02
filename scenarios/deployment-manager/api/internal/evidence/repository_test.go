package evidence

import (
	"context"
	"errors"
	"google.golang.org/protobuf/proto"
	"strings"
	"testing"
	"time"

	"deployment-manager/internal/testutil"

	"github.com/vrooli/api-core/database"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func evidenceVerdict() *commonv1.TargetVerdict {
	return &commonv1.TargetVerdict{
		Target: &commonv1.EvidenceTarget{
			Ramp: "scenario-to-desktop", Platform: "desktop", Os: "linux",
			DeviceKind: commonv1.DeviceKind_DEVICE_KIND_HOST,
		},
		Disposition: commonv1.Disposition_DISPOSITION_PASSED, EvidenceClass: "release-grade",
		RunId:  "run-1",
		Detail: "journey completed",
		Refs: []*commonv1.EvidenceRef{{
			Producer: "scenario-to-desktop", ArtifactId: "capture-1", Kind: "recording",
			Checksum: "sha256:abc", SizeBytes: 12, CreatedAt: timestamppb.New(time.Unix(10, 0)),
		}},
	}
}

func TestSQLRepositorySaveAndListRoundTrip(t *testing.T) {
	db := testutil.OpenSQLite(t)
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	repo := NewSQLRepository(db, "sqlite")
	ctx := context.Background()
	if err := repo.Save(ctx, "profile-1", "commit-1", evidenceVerdict()); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, err := repo.List(ctx, "profile-1", "commit-1", 10)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 1 || len(got[0].Refs) != 1 || got[0].Refs[0].ArtifactId != "capture-1" || got[0].EvidenceClass != "release-grade" {
		t.Fatalf("unexpected round trip: %+v", got)
	}
	if got[0].Target.BridgeNodeId != nil {
		t.Fatal("unexpected bridge node")
	}
}

func TestEvidenceClassIsReconciledForAnExistingLedger(t *testing.T) {
	db := testutil.OpenSQLite(t)
	legacy := `CREATE TABLE deployment_evidence_verdicts (
		id TEXT PRIMARY KEY, profile_id TEXT NOT NULL, git_commit_hash TEXT NOT NULL,
		target_ramp TEXT NOT NULL, target_platform TEXT NOT NULL, target_os TEXT NOT NULL,
		device_kind INTEGER NOT NULL, bridge_node_id TEXT, bridge_job_id TEXT,
		disposition INTEGER NOT NULL, run_id TEXT NOT NULL, detail TEXT NOT NULL,
		created_at TIMESTAMP NOT NULL
	);`
	if _, err := db.Exec(legacy); err != nil {
		t.Fatal(err)
	}
	if err := database.EnsureSchemas(context.Background(), db, database.SchemaProviderFunc(Schema)); err != nil {
		t.Fatalf("reconcile evidence schema: %v", err)
	}
	repo := NewSQLRepository(db, "sqlite")
	if err := repo.Save(context.Background(), "profile-1", "commit-1", evidenceVerdict()); err != nil {
		t.Fatalf("save after schema reconciliation: %v", err)
	}
	got, err := repo.List(context.Background(), "profile-1", "commit-1", 10)
	if err != nil || len(got) != 1 || got[0].EvidenceClass != "release-grade" {
		t.Fatalf("reconciled evidence round trip = %+v, err=%v", got, err)
	}
}

func TestSQLRepositoryRejectsInvalidInput(t *testing.T) {
	db := testutil.OpenSQLite(t)
	repo := NewSQLRepository(db, "sqlite")
	cases := []struct {
		name    string
		profile string
		commit  string
		verdict *commonv1.TargetVerdict
	}{
		{"nil repository value", "p", "c", nil},
		{"missing profile", "", "c", evidenceVerdict()},
		{"missing commit", "p", "", evidenceVerdict()},
		{"missing run", "p", "c", func() *commonv1.TargetVerdict { v := evidenceVerdict(); v.RunId = ""; return v }()},
		{"missing target", "p", "c", func() *commonv1.TargetVerdict { v := evidenceVerdict(); v.Target = nil; return v }()},
		{"nil ref", "p", "c", func() *commonv1.TargetVerdict {
			v := evidenceVerdict()
			v.Refs = []*commonv1.EvidenceRef{nil}
			return v
		}()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := repo.Save(context.Background(), tc.profile, tc.commit, tc.verdict); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
	if _, err := repo.List(context.Background(), "p", "c", 0); err == nil {
		// The schema is intentionally absent, so this exercises the repository
		// error boundary rather than silently treating an unconfigured store as empty.
		t.Fatal("expected list error for uninitialized store")
	}
	var nilRepo *SQLRepository
	if err := nilRepo.Save(context.Background(), "p", "c", evidenceVerdict()); err == nil {
		t.Fatal("expected nil repository error")
	}
}

func TestOptionalString(t *testing.T) {
	if optionalString(nil) != nil {
		t.Fatal("nil pointer should remain SQL NULL")
	}
	value := "node-1"
	if got := optionalString(&value); got != value {
		t.Fatalf("got %v, want %q", got, value)
	}
}

func TestEvidenceLimitIncludesAllReferencesOnOneConnection(t *testing.T) {
	db := testutil.OpenSQLite(t)
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	repo := NewSQLRepository(db, "sqlite")
	for _, id := range []string{"prior", "latest"} {
		v := evidenceVerdict()
		v.RunId = id
		v.Refs = append(v.Refs, &commonv1.EvidenceRef{Producer: "scenario-to-desktop", ArtifactId: "capture-2", Kind: "recording", Checksum: "sha256:def", SizeBytes: 14, CreatedAt: timestamppb.New(time.Unix(11, 0))})
		if err := repo.Save(ctx, "profile", "commit", v); err != nil {
			t.Fatal(err)
		}
	}
	got, err := repo.List(ctx, "profile", "commit", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].RunId != "latest" || len(got[0].Refs) != 2 || got[0].Refs[1].ArtifactId != "capture-2" {
		t.Fatalf("latest verdict or its references truncated: %v", got)
	}
}

func TestObservationRetryCannotReplaceNewerFailure(t *testing.T) {
	db := testutil.OpenSQLite(t)
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLRepository(db, "sqlite")
	// Exercise insertion after a newer failed observation and the exact
	// same completion time. A pass never wins either ordering.
	for _, name := range []string{"late", "tie"} {
		t.Run(name, func(t *testing.T) {
			pass := evidenceVerdict()
			pass.Target.Os = "windows"
			pass.Target.Architecture = "amd64"
			pass.Target.DeliveryTargetId = "win-x64"
			pass.Target.Format = "nsis"
			pass.Target.InstallationScope = "current-user"
			pass.CandidateId = "candidate-" + strings.Repeat("a", 64)
			pass.ArtifactManifestDigest = "artifact-manifest-" + strings.Repeat("b", 64)
			pass.CompletedAt = timestamppb.New(time.Unix(1720000500, 123456700))
			pass.Refs = nil
			for _, kind := range []string{"nsis", "KIND_TARGET", "KIND_MACHINE_ASSERTION", "KIND_BAS_WORKFLOW", "KIND_DESKTOP_RUNTIME"} {
				pass.Refs = append(pass.Refs, &commonv1.EvidenceRef{Producer: pass.Target.Ramp, Kind: kind, ArtifactId: "evidence-" + kind, Checksum: "sha256:" + strings.Repeat("c", 64), SizeBytes: 123, CreatedAt: pass.CompletedAt})
			}
			failed := proto.Clone(pass).(*commonv1.TargetVerdict)
			failed.RunId = "newer"
			failed.Disposition = commonv1.Disposition_DISPOSITION_FAILED
			if name == "late" {
				failed.CompletedAt = timestamppb.New(pass.CompletedAt.AsTime().Add(time.Second))
			}
			for _, row := range []*commonv1.TargetVerdict{failed, pass, pass} {
				if err := repo.Save(t.Context(), name, "commit", row); err != nil {
					t.Fatal(err)
				}
			}
			changed := proto.Clone(pass).(*commonv1.TargetVerdict)
			changed.Target.InstallationScope = "all-users"
			if err := repo.Save(t.Context(), name, "commit", changed); !errors.Is(err, ErrRunConflict) {
				t.Fatalf("changed receipt returned %v", err)
			}
			rows, err := repo.List(t.Context(), name, "commit", 20)
			if err != nil || len(rows) != 2 || !proto.Equal(rows[0], failed) || !proto.Equal(rows[1], pass) {
				t.Fatalf("ordered immutable evidence lost in readback, rows=%d err=%v", len(rows), err)
			}
			first, err := repo.List(t.Context(), name, "commit", 1)
			if err != nil || len(first) != 1 || !proto.Equal(first[0], failed) {
				t.Fatal("limiting by verdict hid the newer failure")
			}
		})
	}
}
