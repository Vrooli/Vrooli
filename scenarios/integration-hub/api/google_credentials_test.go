package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
)

func TestGoogleCredentialsUseVersionBoundAuthority(t *testing.T) {
	authority, err := credentialauthority.OpenEncryptedFile(filepath.Join(t.TempDir(), "test.keyring"), "a synthetic sufficiently long passphrase")
	if err != nil {
		t.Fatal(err)
	}
	vault := googleCredentials{authority: authority}
	ctx := context.Background()
	id := strings.Repeat("a", 43)
	verifier := strings.Repeat("v", 43)
	ref, err := vault.Store(ctx, id, verifier)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ref, verifier) {
		t.Fatal("reference contains verifier")
	}
	got, err := vault.Verifier(ctx, ref)
	if err != nil || got != verifier {
		t.Fatalf("verifier access: %v", err)
	}
	if _, err = vault.Store(ctx, id, verifier); err == nil {
		t.Fatal("attempt overwritten")
	}
	identity, _, err := verifierAddress(ref)
	if err != nil {
		t.Fatal(err)
	}
	if err = authority.Put(identity, oauthVerifierField, strings.Repeat("x", 43)); err != nil {
		t.Fatal(err)
	}
	if _, err = vault.Verifier(ctx, ref); err == nil {
		t.Fatal("rotated verifier accepted")
	}
	if err = vault.Delete(ctx, ref); err == nil {
		t.Fatal("stale cleanup deleted a rotated verifier")
	}
	secretID, err := credentialauthority.ParseIdentity("vrooli/integration-hub/test-client")
	if err != nil {
		t.Fatal(err)
	}
	if err = authority.Put(secretID, googleClientSecretField, "synthetic-client-secret"); err != nil {
		t.Fatal(err)
	}
	status := authority.Status(secretID, googleClientSecretField)
	profile := googleauth.Profile{Kind: googleauth.WebClient, ClientID: "client", ClientSecretRef: string(secretID), ClientSecretVersion: status.Version, RedirectURI: "https://example.test/callback"}
	secret, err := vault.ClientSecret(ctx, profile)
	if err != nil || secret != "synthetic-client-secret" {
		t.Fatalf("client secret: %v", err)
	}
	if err = authority.Put(secretID, googleClientSecretField, "rotated-client-secret"); err != nil {
		t.Fatal(err)
	}
	if _, err = vault.ClientSecret(ctx, profile); err == nil {
		t.Fatal("rotated client secret accepted")
	}
}

func TestGoogleRefreshCredentialRequiresOwnerCandidateAndCurrentVersion(t *testing.T) {
	authority, err := credentialauthority.OpenEncryptedFile(filepath.Join(t.TempDir(), "test.keyring"), "a synthetic sufficiently long passphrase")
	if err != nil {
		t.Fatal(err)
	}
	owner, id := "owner", strings.Repeat("b", 43)
	ref := googleCandidateCredential(owner, id)
	identity, err := credentialauthority.ParseIdentity(ref)
	if err != nil {
		t.Fatal(err)
	}
	if err = authority.Put(identity, googleRefreshField, "synthetic-refresh"); err != nil {
		t.Fatal(err)
	}
	version := authority.Status(identity, googleRefreshField).Version
	vault := googleCredentials{authority: authority}
	value, err := vault.RefreshToken(context.Background(), owner, id, ref, version)
	if err != nil || value != "synthetic-refresh" {
		t.Fatalf("valid credential: %v", err)
	}
	if _, err = vault.RefreshToken(context.Background(), "other", id, ref, version); err == nil {
		t.Fatal("other owner accepted")
	}
	if _, err = vault.RefreshToken(context.Background(), owner, strings.Repeat("c", 43), ref, version); err == nil {
		t.Fatal("other candidate accepted")
	}
	if err = authority.Put(identity, googleRefreshField, "rotated"); err != nil {
		t.Fatal(err)
	}
	if _, err = vault.RefreshToken(context.Background(), owner, id, ref, version); err == nil {
		t.Fatal("stale version accepted")
	}
}
