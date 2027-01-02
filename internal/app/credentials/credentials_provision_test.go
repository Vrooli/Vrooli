package credentials

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/credentialauthority"
	"github.com/vrooli/vrooli/internal/securestore"
)

type provisionTestStore struct{ values map[string]string }

func (s *provisionTestStore) Put(service, key, value string) error {
	if s.values == nil {
		s.values = map[string]string{}
	}
	s.values[service+"/"+key] = value
	return nil
}
func (s *provisionTestStore) Get(service, key string) (string, error) {
	value, ok := s.values[service+"/"+key]
	if !ok {
		return "", securestore.ErrNotFound
	}
	return value, nil
}
func (s *provisionTestStore) Delete(service, key string) error {
	if strings.HasPrefix(key, "candidate/") {
		return securestore.ErrUnavailable
	}
	if _, ok := s.values[service+"/"+key]; !ok {
		return securestore.ErrNotFound
	}
	delete(s.values, service+"/"+key)
	return nil
}

func TestProvisionReceiptReportsCleanupPendingWithoutSecret(t *testing.T) {
	store := &provisionTestStore{}
	authority, err := credentialauthority.NewAuthority(store)
	if err != nil {
		t.Fatal(err)
	}
	previous := credentialauthority.DefaultAuthority
	credentialauthority.DefaultAuthority = func() (*credentialauthority.Authority, error) { return authority, nil }
	t.Cleanup(func() { credentialauthority.DefaultAuthority = previous })
	const secret = "synthetic-provision-secret-never-output"
	var stdout, stderr bytes.Buffer
	err = (&Service{}).Provision(context.Background(), &stdout, &stderr, CredentialSelectorOptions{Identity: "vrooli/provision-test", Field: "api-key"}, strings.NewReader(secret))
	if err != nil {
		t.Fatalf("committed provision was reported as failure: %v", err)
	}
	if !strings.Contains(stderr.String(), "active; staged duplicate cleanup is pending") {
		t.Fatalf("missing cleanup receipt: %q", stderr.String())
	}
	if strings.Contains(stdout.String()+stderr.String(), secret) {
		t.Fatal("CLI output echoed credential")
	}
	if strings.Contains(stdout.String()+stderr.String(), "synthetic-provision-secret") {
		t.Fatal("CLI output leaked credential fragment")
	}
	status := authority.Status(credentialauthority.Identity("vrooli/provision-test"), "api-key")
	if !status.Configured || status.Version == "" {
		t.Fatalf("receipt did not correspond to committed active value: %+v", status)
	}
}
