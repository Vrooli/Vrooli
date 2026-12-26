package resources

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestManagedUpdatePreservationRecoveryResumesOriginalProofAndCleanup(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", filepath.Join(root, "storage"))
	t.Setenv("VROOLI_RESOURCE_ARTIFACT_DIR", filepath.Join(root, "artifacts"))

	u, _ := managedUpdatePreservationRecoveryFixture(t, root)

	originalDigest, originalVersion := u.Rollback.Artifact.SHA256, u.Rollback.Artifact.Version
	var proofCalls, cleanupCalls int
	effects := managedUpdateEffects{
		original: func(_ context.Context, got ManagedServiceUpdate) (*ManagedUpdateProof, error) {
			proofCalls++
			return updateTestProof(got.Original, time.Now().UTC()), nil
		},
		cleanup: func(context.Context, ManagedServiceUpdate, ManagedUpdateProcess) error {
			cleanupCalls++
			return nil
		},
		release: func(context.Context, ManagedServiceUpdate) error { return nil },
	}
	controller := NewController(projectRoot(t), root)
	controller.updateEffects = &effects
	result, err := controller.AdvanceManagedServiceUpdate(context.Background(), u.Resource, u.RequestID, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Phase != UpdateFailedPreserved || result.RecoveryFrom != "" || !result.CandidateQuiescent {
		t.Fatalf("resumed preservation did not close safely: phase=%s from=%s candidate_quiescent=%t", result.Phase, result.RecoveryFrom, result.CandidateQuiescent)
	}
	if result.Rollback.Artifact.SHA256 != originalDigest || result.Rollback.Artifact.Version != originalVersion {
		t.Fatal("recovery changed the retained previous generation")
	}
	if proofCalls < 2 || cleanupCalls != 2 {
		t.Fatalf("preservation resumed without re-proving original/cleaning exact roles: proofs=%d cleanups=%d", proofCalls, cleanupCalls)
	}
}

func TestManagedUpdatePreservationRecoveryFailureRemainsRetryable(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", filepath.Join(root, "storage"))
	u, _ := managedUpdatePreservationRecoveryFixture(t, root)
	denied := errors.New("original health proof unavailable")
	effects := managedUpdateEffects{
		original: func(context.Context, ManagedServiceUpdate) (*ManagedUpdateProof, error) { return nil, denied },
		cleanup:  func(context.Context, ManagedServiceUpdate, ManagedUpdateProcess) error { return nil },
		release:  func(context.Context, ManagedServiceUpdate) error { return nil },
	}
	controller := NewController(projectRoot(t), root)
	controller.updateEffects = &effects
	result, err := controller.AdvanceManagedServiceUpdate(context.Background(), u.Resource, u.RequestID, false)
	if err == nil || result.Phase != UpdateRecoveryNeeded || result.RecoveryFrom != UpdatePreserving {
		t.Fatalf("failed original proof was acknowledged or lost continuation: phase=%s from=%s err=%v", result.Phase, result.RecoveryFrom, err)
	}
}

func managedUpdatePreservationRecoveryFixture(t *testing.T, root string) (ManagedServiceUpdate, *managedUpdateStore) {
	t.Helper()
	u := updateTestInitial(t)
	store, err := newManagedUpdateStore(u.Resource)
	if err != nil {
		t.Fatal(err)
	}
	u, _, err = store.Create(context.Background(), u, false)
	if err != nil {
		t.Fatal(err)
	}
	u.Error = "candidate failed before any serving switch"
	u, err = store.Commit(context.Background(), u, UpdateFailure)
	if err != nil || u.Phase != UpdatePreserving {
		t.Fatalf("preservation fixture phase=%s err=%v", u.Phase, err)
	}
	u, err = store.Commit(context.Background(), u, UpdateRecoveryFailed)
	if err != nil || u.Phase != UpdateRecoveryNeeded || u.RecoveryFrom != UpdatePreserving {
		t.Fatalf("preservation recovery fixture phase=%s from=%s err=%v", u.Phase, u.RecoveryFrom, err)
	}
	return u, store
}
