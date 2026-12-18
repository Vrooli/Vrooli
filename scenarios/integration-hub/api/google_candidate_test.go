package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
)

type candidateCredentials struct {
	value     string
	identity  string
	calls     int
	uncertain bool
}

func (c *candidateCredentials) Provision(_ context.Context, r CredentialProvisionRequest) error {
	c.calls++
	c.value = r.Value
	c.identity = r.Identity
	if c.uncertain {
		return errors.New("response lost")
	}
	return nil
}

func (c *candidateCredentials) Status(_ context.Context, identity, field string) (CredentialStatus, error) {
	if identity != c.identity || field != googleRefreshField || c.value == "" {
		return CredentialStatus{}, nil
	}
	return CredentialStatus{Configured: true, Version: "version-1", ProviderState: "available"}, nil
}
func (*candidateCredentials) Delete(context.Context, string, string) error { return nil }
func TestGoogleCandidateStagesMetadataWithoutSecretsAndReconcilesLostResponse(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "connections.json")
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	creds := &candidateCredentials{uncertain: true}
	stage := googleCandidateStager{store: store, credentials: creds}
	id := strings.Repeat("a", 43)
	identity := googleauth.GoogleIdentity{Subject: "google-subject", Email: "person@example.test"}
	scopes := []string{"openid", "https://www.googleapis.com/auth/gmail.readonly"}
	secret := "synthetic-refresh-secret"
	if _, err = stage.StageVerified(ctx, "owner", id, "profile", identity, secret, scopes); !errors.Is(err, errGoogleCandidate) {
		t.Fatalf("lost response: %v", err)
	}
	if _, err = stage.StageVerified(ctx, "owner", id, "profile", identity, secret, scopes); !errors.Is(err, errGoogleCandidate) || creds.calls != 1 {
		t.Fatalf("duplicate provision err=%v calls=%d", err, creds.calls)
	}
	bytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(bytes), secret) {
		t.Fatal("secret written to metadata")
	}
	reopened, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	stage = googleCandidateStager{store: reopened, credentials: creds}
	if _, err = stage.reconcile(ctx, "other", id); !errors.Is(err, errGoogleCandidate) {
		t.Fatalf("cross owner: %v", err)
	}
	candidate, err := stage.reconcile(ctx, "owner", id)
	if err != nil || candidate != id || creds.calls != 1 {
		t.Fatalf("reconcile %q calls=%d err=%v", candidate, creds.calls, err)
	}
	record := reopened.data.GoogleCandidates[googleCandidateKey("owner", id)]
	if record.Status != "pending_selection" || record.CredentialVersion != "version-1" || record.ProviderSubject != "google-subject" {
		t.Fatalf("candidate %+v", record)
	}
	bytes, err = os.ReadFile(path)
	if err != nil || strings.Contains(string(bytes), secret) {
		t.Fatalf("secret in persisted metadata or read error: %v", err)
	}
	if len(reopened.data.Connections) != 0 {
		t.Fatal("candidate silently became a connection")
	}
}

func TestGoogleCandidateRefusesMissingRefreshAndScopes(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "connections.json"))
	if err != nil {
		t.Fatal(err)
	}
	creds := &candidateCredentials{}
	s := googleCandidateStager{store: store, credentials: creds}
	id := strings.Repeat("a", 43)
	account := googleauth.GoogleIdentity{Subject: "subject", Email: "a@example.test"}
	for _, tc := range []struct {
		refresh string
		scopes  []string
	}{{"", []string{"openid", "https://www.googleapis.com/auth/gmail.readonly"}}, {"token", []string{"openid"}}} {
		if _, err = s.StageVerified(context.Background(), "owner", id, "profile", account, tc.refresh, tc.scopes); !errors.Is(err, errGoogleCandidate) {
			t.Fatalf("unexpected result %v", err)
		}
	}
	if creds.calls != 0 || len(store.data.GoogleCandidates) != 0 {
		t.Fatal("invalid candidate mutated state")
	}
}
