package main

import (
	"context"
	"crypto/ed25519"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"golang.org/x/crypto/ssh"
	"scenario-to-cloud/credentials"
)

func fixtureCredentialAuthorityPublicKey() string {
	public := make(ed25519.PublicKey, ed25519.PublicKeySize)
	for i := range public {
		public[i] = byte(i + 1)
	}
	key, err := ssh.NewPublicKey(public)
	if err != nil {
		panic(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
}

type qemuKeyAuthorityStore struct{ values map[string]string }

func (s *qemuKeyAuthorityStore) Put(service, key, value string) error {
	s.values[service+"/"+key] = value
	return nil
}

func (s *qemuKeyAuthorityStore) Get(service, key string) (string, error) {
	value, ok := s.values[service+"/"+key]
	if !ok {
		return "", credentialauthority.ErrNotFound
	}
	return value, nil
}

func (s *qemuKeyAuthorityStore) Delete(service, key string) error {
	delete(s.values, service+"/"+key)
	return nil
}

func TestResolveOperatorQEMUPublicKeyReadsOnlyCredentialAuthorityPublicSidecar(t *testing.T) {
	publicKey := fixtureCredentialAuthorityPublicKey()
	keyPath := filepath.Join(t.TempDir(), "managed-identity")
	if err := os.WriteFile(keyPath+".pub", []byte(publicKey+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := &qemuKeyAuthorityStore{values: map[string]string{}}
	authority, err := credentialauthority.NewAuthority(store)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := credentialauthority.ParseIdentity(credentials.SSHKeyDescriptor.LogicalID)
	if err != nil {
		t.Fatal(err)
	}
	if err := authority.Put(identity, credentials.SSHKeyDescriptor.Field, keyPath); err != nil {
		t.Fatal(err)
	}
	previous := operatorCredentialAuthority
	operatorCredentialAuthority = func() (*credentialauthority.Authority, error) { return authority, nil }
	t.Cleanup(func() { operatorCredentialAuthority = previous })

	got, err := (&Server{}).resolveOperatorQEMUPublicKey(context.Background())
	if err != nil || got != publicKey {
		t.Fatalf("resolved public key = %q, err=%v; want only the configured .pub contents", got, err)
	}
}

func TestResolveOperatorQEMUPublicKeyFailsClosedWithoutConfiguredAuthorityKey(t *testing.T) {
	authority, err := credentialauthority.NewAuthority(&qemuKeyAuthorityStore{values: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	previous := operatorCredentialAuthority
	operatorCredentialAuthority = func() (*credentialauthority.Authority, error) { return authority, nil }
	t.Cleanup(func() { operatorCredentialAuthority = previous })

	got, err := (&Server{}).resolveOperatorQEMUPublicKey(context.Background())
	if err == nil || got != "" {
		t.Fatalf("unconfigured source returned key=%q err=%v; want empty key and fail-closed error", got, err)
	}
}

func TestResolveOperatorQEMUPublicKeyRejectsPrivateMaterialInPublicSidecar(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "managed-identity")
	privateMaterial := "-----BEGIN OPENSSH PRIVATE KEY-----\nfixture-private-material\n-----END OPENSSH PRIVATE KEY-----\n"
	if err := os.WriteFile(keyPath+".pub", []byte(privateMaterial), 0o600); err != nil {
		t.Fatal(err)
	}
	store := &qemuKeyAuthorityStore{values: map[string]string{}}
	authority, err := credentialauthority.NewAuthority(store)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := credentialauthority.ParseIdentity(credentials.SSHKeyDescriptor.LogicalID)
	if err != nil {
		t.Fatal(err)
	}
	if err := authority.Put(identity, credentials.SSHKeyDescriptor.Field, keyPath); err != nil {
		t.Fatal(err)
	}
	previous := operatorCredentialAuthority
	operatorCredentialAuthority = func() (*credentialauthority.Authority, error) { return authority, nil }
	t.Cleanup(func() { operatorCredentialAuthority = previous })

	got, err := (&Server{}).resolveOperatorQEMUPublicKey(context.Background())
	if err == nil || got != "" {
		t.Fatalf("private sidecar returned key=%q err=%v; it must be rejected before Compute Manager sees it", got, err)
	}
}

func TestResolveOperatorQEMUPublicKeyFailsClosedWhenCredentialAuthorityUnavailable(t *testing.T) {
	previous := operatorCredentialAuthority
	operatorCredentialAuthority = func() (*credentialauthority.Authority, error) { return nil, errors.New("fixture unavailable") }
	t.Cleanup(func() { operatorCredentialAuthority = previous })

	got, err := (&Server{}).resolveOperatorQEMUPublicKey(context.Background())
	if err == nil || got != "" {
		t.Fatalf("unavailable source returned key=%q err=%v; want empty key and fail-closed error", got, err)
	}
}
