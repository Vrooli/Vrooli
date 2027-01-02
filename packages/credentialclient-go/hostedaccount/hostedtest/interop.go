// Package hostedtest exercises a fixed-workspace client against the LPBS TLS fixture.
package hostedtest

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/lpbsidentity"
	authority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentials "github.com/vrooli/vrooli/packages/credentialclient-go"
	"github.com/vrooli/vrooli/packages/credentialclient-go/hostedaccount"
)

func CheckInstallation(t *testing.T, installation hostedaccount.Installation, human identity.Principal, machine string) {
	t.Helper()
	issuer := os.Getenv("TEST_HOSTED_URL")
	if issuer == "" {
		t.Skip("launched by LPBS TestHostedWebConsoleInterop")
	}
	if !hostedaccount.IsHTTPSOrigin(issuer) || !strings.HasPrefix(issuer, "https://localhost:") {
		t.Fatal("expected loopback authority")
	}
	der, err := base64.StdEncoding.DecodeString(os.Getenv("TEST_HOSTED_CERT"))
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: "127.0.0.1"}}
	defer transport.CloseIdleConnections()
	browser := http.Client{Transport: transport, Timeout: 10 * time.Second}
	path := filepath.Join(t.TempDir(), "vault")
	call := func(action, want string) hostedaccount.View {
		t.Helper()
		vault, err := authority.OpenEncryptedFile(path, "fixture only")
		if err != nil {
			t.Fatal(err)
		}
		client, err := credentials.NewInProcess(credentials.InProcessOptions{Authority: vault})
		if err != nil {
			t.Fatal(err)
		}
		installation.Issuer = issuer
		flow, err := installation.Open(client)
		if err != nil {
			t.Fatal(err)
		}
		flow.Transport = transport
		flow.Token = func(context.Context) (string, error) { return os.Getenv("TEST_HOSTED_TOKEN"), nil }
		payload, _ := json.Marshal(map[string]string{"workspace": installation.Workspace, "action": action})
		req := httptest.NewRequest("POST", installation.Origin+"/api/v1/auth/hosted/account", bytes.NewReader(payload))
		req.Header.Set("Origin", installation.Origin)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		rec := httptest.NewRecorder()
		flow.ServeHTTP(rec, req.WithContext(identity.WithPrincipal(req.Context(), human)))
		var result hostedaccount.View
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &result) != nil || result.Status != want || strings.Contains(rec.Body.String(), "secret") || strings.Contains(rec.Body.String(), "verifier") {
			t.Fatalf("%s returned %d %q want %s", action, rec.Code, result.Status, want)
		}
		return result
	}
	call("resume", "disconnected")
	pending := call("begin", "pending")
	id, ok := strings.CutPrefix(pending.ApprovalURL, issuer+"/auth/hosted#")
	if !ok || len(id) != 43 {
		t.Fatal("bad approval destination")
	}
	var review struct{ Client, Scope, Workspace, Installation, Revision string }
	for _, action := range []string{"review", "approve"} {
		data, _ := json.Marshal(map[string]string{"request_id": id, "action": action, "revision": review.Revision})
		resp, err := browser.Post(issuer+"/fixture/consent", "application/json", bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if action == "review" {
			if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&review) != nil || review.Client != installation.Product || review.Scope != lpbsidentity.HostedScopeRead || review.Installation != machine || review.Workspace != installation.Workspace || review.Revision == "" {
				t.Fatal("wrong destination")
			}
		} else if resp.StatusCode != 204 {
			t.Fatalf("approve status %d", resp.StatusCode)
		}
		resp.Body.Close()
	}
	for range 2 {
		summary := call("resume", "connected").Summary
		if summary == nil || summary.PlanTier != "pro" || summary.BalanceCredits != 9007199254740993 {
			t.Fatal("wrong plan or balance")
		}
	}
	call("disconnect", "disconnected")
	call("resume", "disconnected")
}
