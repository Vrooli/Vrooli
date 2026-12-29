package resources

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	rd "github.com/vrooli/vrooli/packages/resource-deployment"
)

func TestConnectorChild(t *testing.T) {
	if os.Getenv("VROOLI_BUNDLED_SERVICE_FIXTURE") != "1" {
		return
	}
	path := strings.TrimPrefix(os.Args[len(os.Args)-1], "--token-file=")
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "scoped-fixture" {
		t.Fatal("missing child credential")
	}
	for _, v := range append(os.Environ(), os.Args...) {
		if strings.Contains(v, "scoped-fixture") {
			t.Fatal("credential exposed")
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/ready", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "ready") })
	mux.HandleFunc("/check", func(w http.ResponseWriter, _ *http.Request) {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			w.WriteHeader(500)
		}
	})
	if err := http.ListenAndServe("127.0.0.1:"+os.Getenv("RESOURCE_PORT_HTTP"), mux); err != nil {
		t.Fatal(err)
	}
}

func TestBundledConnectorStartsOnlyOnDemand(t *testing.T) {
	if runtime.GOOS == "windows" || testing.Short() {
		t.Skip("fixture uses POSIX exec")
	}
	root := t.TempDir()
	data := filepath.Join(root, "app-data")
	authority, err := credentialauthority.OpenEncryptedFile(filepath.Join(root, "store.enc"), "test passphrase")
	if err != nil {
		t.Fatal(err)
	}
	id, err := credentialauthority.DesktopIdentity("vrooli/tunnel-manager", data)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "resources", "cloudflared")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	script := []byte(fmt.Sprintf("#!/bin/sh\nexec %q -test.run=^TestConnectorChild$ -- \"$@\"\n", os.Args[0]))
	if err := os.WriteFile(filepath.Join(dir, "fixture"), script, 0700); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(script)
	digest := hex.EncodeToString(sum[:])
	policy := rd.ProviderPolicy{TargetDefaults: map[rd.ProviderTarget]rd.ProviderMode{rd.ProviderTargetControlPlane: rd.ProviderManagedPrivate, rd.ProviderTargetDesktopBundle: rd.ProviderManagedPrivate}, AllowedModes: []rd.ProviderMode{rd.ProviderManagedPrivate}, SharedReuseRequiresConsent: true, ExternalManagement: "forbidden"}
	item := Item{Resource: "cloudflared", OS: runtimeOS(), Architecture: runtime.GOARCH, Mode: "bundled-service", Service: &Service{
		ProviderPolicy: policy, Artifact: "fixture", Version: "1", SHA256: digest, Files: []Artifact{{Name: "fixture", SHA256: digest}},
		Arguments:    []string{"--no-autoupdate", "--metrics=127.0.0.1:${RESOURCE_PORT_HTTP}", "tunnel", "run", "--token-file=${RESOURCE_STATE_DIR}/cloudflare-connector-token"},
		HealthChecks: []HealthCheck{{Type: "http", Target: "http://127.0.0.1:${RESOURCE_PORT_HTTP}/ready"}},
		Ports:        []ServicePort{{Name: "http", Host: 20242}}, Environment: map[string]string{"VROOLI_BUNDLED_SERVICE_FIXTURE": "1"},
	}}
	plan := &Plan{Resources: []Item{item}}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	s := NewServiceSupervisor(root, data)
	s.connector.authority = func() (*credentialauthority.Authority, error) { return authority, nil }
	if err := s.Start(ctx, plan); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConnectorPort(true); err == nil {
		t.Fatal("untrusted plan activated")
	}
	plan.Promotable = true
	plan.ArtifactTrustMode = "production"
	if err := s.Start(ctx, plan); err != nil {
		t.Fatal(err)
	}
	if port, err := s.ConnectorPort(false); port != 0 || err != nil {
		t.Fatal("reading status launched a connector")
	}
	if _, err := s.ConnectorPort(true); err == nil {
		t.Fatal("missing account activated")
	}
	if err := authority.Put(id, "cloudflare-connector-token", "scoped-fixture"); err != nil {
		t.Fatal(err)
	}
	port, err := s.ConnectorPort(true)
	if err != nil {
		t.Fatal(err)
	}
	if next, err := s.ConnectorPort(true); err != nil || next != port {
		t.Fatal("second grant did not reuse connector")
	}
	res, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/check", port))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatal("credential file retained after readiness")
	}
	if err := s.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConnectorPort(true); err == nil {
		t.Fatal("connector restarted during shutdown")
	}
}
