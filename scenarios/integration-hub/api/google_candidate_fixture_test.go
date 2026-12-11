package main

import (
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
)

func newCandidateStager(t *testing.T, credentials CredentialStore) googleCandidateStager {
	t.Helper()
	store, err := NewStore(filepath.Join(t.TempDir(), "connections.json"))
	if err != nil {
		t.Fatal(err)
	}
	return googleCandidateStager{store: store, credentials: credentials}
}

// stageReadOnlyCandidate arranges verified read-only consent for downstream tests.
func stageReadOnlyCandidate(t *testing.T, stager googleCandidateStager, owner, id string, account googleauth.GoogleIdentity, refresh string) {
	t.Helper()
	scopes := []string{"openid", "https://www.googleapis.com/auth/gmail.readonly"}
	if _, err := stager.StageVerified(t.Context(), owner, id, "profile", account, refresh, scopes); err != nil {
		t.Fatalf("stage read-only candidate %q: %v", id, err)
	}
}

func selectFixtureCandidate(t *testing.T, stager googleCandidateStager, owner, id string) ConnectionRecord {
	t.Helper()
	record, err := stager.selectCandidate(t.Context(), owner, id)
	if err != nil {
		t.Fatalf("select fixture candidate %q: %v", id, err)
	}
	return record
}
