package main

import (
	"context"
	"testing"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

type credentialAuthorityFixture struct {
	checks     int
	identity   credentialauthority.Identity
	field      string
	value      string
	status     credentialauthority.Status
	activated  int
	deleted    int
	deletedVer string
}

func (a *credentialAuthorityFixture) ActiveReferenceVersion(credentialauthority.Identity, string) (string, error) {
	return a.status.Version, nil
}

func (a *credentialAuthorityFixture) Recheck() { a.checks++ }
func (a *credentialAuthorityFixture) PutCandidate(id credentialauthority.Identity, field, value string) (credentialauthority.CandidateRef, error) {
	a.identity, a.field, a.value = id, field, value
	return credentialauthority.CandidateRef{Identity: id, Field: field, Version: "candidate-version"}, nil
}

func (a *credentialAuthorityFixture) ActivateCandidate(credentialauthority.CandidateRef) error {
	a.activated++
	return nil
}

func (a *credentialAuthorityFixture) Status(credentialauthority.Identity, string) credentialauthority.Status {
	return a.status
}

func (a *credentialAuthorityFixture) Delete(credentialauthority.Identity, string) error {
	a.deleted++
	return nil
}

func (a *credentialAuthorityFixture) DeleteExpected(_ credentialauthority.Identity, _ string, version string) error {
	a.deletedVer = version
	return nil
}
func (*credentialAuthorityFixture) Availability() error { return nil }

func TestAuthorityCredentialStoreUsesVersionedAuthorityOperations(t *testing.T) {
	// [REQ:INTEGRATION-HUB-P0-001]
	authority := &credentialAuthorityFixture{status: credentialauthority.Status{
		Configured: true, Version: "active-version", ProviderState: "available",
	}}
	store := authorityCredentialStore{authority: func() (credentialAuthority, error) { return authority, nil }}
	if err := store.Provision(context.Background(), CredentialProvisionRequest{Identity: "hub/connection", Field: "api-key", Value: " secret-value \n"}); err != nil {
		t.Fatal(err)
	}
	if authority.value != "secret-value" || authority.activated != 1 {
		t.Fatalf("provision did not stage and activate the trimmed value: %+v", authority)
	}
	status, err := store.Status(context.Background(), "hub/connection", "api-key")
	if err != nil || !status.Configured || status.ProviderState != "available" || status.Version != "active-version" {
		t.Fatalf("status = %+v, %v", status, err)
	}
	if err = store.DeleteExpected(context.Background(), "hub/connection", "api-key", "active-version"); err != nil || authority.deletedVer != "active-version" {
		t.Fatalf("version-bound delete = %q, %v", authority.deletedVer, err)
	}
	if err = store.Delete(context.Background(), "hub/connection", "api-key"); err != nil || authority.deleted != 1 {
		t.Fatalf("delete count = %d, %v", authority.deleted, err)
	}
	if authority.checks != 4 {
		t.Fatalf("authority rechecked %d times; want once per operation", authority.checks)
	}
}

func TestAuthorityCredentialStoreHonorsCanceledContext(t *testing.T) {
	called := false
	store := authorityCredentialStore{authority: func() (credentialAuthority, error) {
		called = true
		return nil, nil
	}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := store.Status(ctx, "hub/connection", "api-key"); err != context.Canceled {
		t.Fatalf("status error = %v; want context cancellation", err)
	}
	if called {
		t.Fatal("authority was opened after the request was canceled")
	}
}

func (a *credentialAuthorityFixture) ReadActiveExpected(id credentialauthority.Identity, field, version string) (string, string, error) {
	if field != credentialField || version != a.status.Version {
		return "", "", errNotFound
	}
	return a.value, version, nil
}

func TestProviderReadRequiresExactVersion(t *testing.T) {
	a := &credentialAuthorityFixture{status: credentialauthority.Status{Version: "current"}, value: "fixture"}
	store := authorityCredentialStore{authority: func() (credentialAuthority, error) { return a, nil }}
	for _, version := range []string{"", "stale", "current"} {
		key, err := store.readKey(t.Context(), "hub/connection", version)
		if (err == nil) != (version == "current") || (key == "fixture") != (version == "current") {
			t.Fatal("version check failed")
		}
	}
}
