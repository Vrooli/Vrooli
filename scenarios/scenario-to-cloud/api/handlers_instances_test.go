package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"scenario-to-cloud/credentials"
	"scenario-to-cloud/instance"
)

// TestInstanceReadinessReportsUnavailableWithSetupNextAction [REQ:STC-P0-041]
// GET /instances/readiness answers 200 with a typed unavailable report naming
// vrooli setup when the declared host tools are absent (EXT-06).
func TestInstanceReadinessReportsUnavailableWithSetupNextAction(t *testing.T) {
	srv := newTestServer()
	srv.qemuReadiness = instance.ReadinessOptions{
		LookPath:          func(string) (string, error) { return "", errors.New("not installed") },
		ImageManifestPath: filepath.Join(t.TempDir(), "absent.json"),
	}
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/instances/readiness", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	var report instance.LaneReadiness
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if report.Ready || report.State != instance.ReadinessUnavailable {
		t.Fatalf("report = %+v, want unavailable", report)
	}
	if report.NextAction.Kind != "setup_closure" || !strings.Contains(report.NextAction.Reference, "qemu-qualification") ||
		!strings.Contains(report.NextAction.Label, "vrooli setup") {
		t.Fatalf("next action = %+v, want the normal QEMU setup path", report.NextAction)
	}
	if report.Architectures["arm64"] != instance.ArchStateUnavailable {
		t.Fatalf("arm64 = %s, want unavailable", report.Architectures["arm64"])
	}
}

func TestInstanceReadinessExposesOnlyCredentialAuthorityPublicKeyStatus(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "operator-identity")
	publicKey := fixtureCredentialAuthorityPublicKey()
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

	srv := newTestServer()
	srv.qemuReadiness = instance.ReadinessOptions{LookPath: func(string) (string, error) { return "", errors.New("not installed") }, ImageManifestPath: filepath.Join(t.TempDir(), "none.json")}
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/instances/readiness", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var report map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	key, ok := report["ssh_public_key"].(map[string]any)
	if !ok || key["state"] != "ready" || key["next_action"] != "none" {
		t.Fatalf("ssh_public_key readiness = %#v", report["ssh_public_key"])
	}
	if strings.Contains(rec.Body.String(), publicKey) || strings.Contains(rec.Body.String(), keyPath) {
		t.Fatal("readiness response exposed public key content or credential path")
	}
}

func TestInstanceReadinessNamesCredentialAuthorityActionWhenKeyMissing(t *testing.T) {
	authority, err := credentialauthority.NewAuthority(&qemuKeyAuthorityStore{values: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	previous := operatorCredentialAuthority
	operatorCredentialAuthority = func() (*credentialauthority.Authority, error) { return authority, nil }
	t.Cleanup(func() { operatorCredentialAuthority = previous })

	srv := newTestServer()
	srv.qemuReadiness = instance.ReadinessOptions{LookPath: func(string) (string, error) { return "", errors.New("not installed") }, ImageManifestPath: filepath.Join(t.TempDir(), "none.json")}
	rec := httptest.NewRecorder()
	srv.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/instances/readiness", nil))
	var report map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	key, ok := report["ssh_public_key"].(map[string]any)
	if !ok || key["state"] != "missing_or_invalid" || !strings.Contains(key["next_action"].(string), "Credential Authority owner") {
		t.Fatalf("ssh_public_key readiness = %#v", report["ssh_public_key"])
	}
}
