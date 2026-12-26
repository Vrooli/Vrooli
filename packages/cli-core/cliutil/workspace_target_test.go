package cliutil

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

const testNativeDevice = "android-0123456789abcdef"
const testNativeToken = workspaceTargetCredentialPrefix + "test-token"

func TestWorkspaceTargetSocketIgnoresProcessTemporaryDirectories(t *testing.T) {
	t.Setenv(EnvInstanceVariant, "default")
	if WorkspaceTargetCredentialSocket() == AgentCredentialSocket() {
		t.Fatal("native lookup would depend on the installed ordinary broker")
	}
	t.Setenv(EnvInstanceVariant, "workspace-fixture")
	path := WorkspaceTargetCredentialSocket()
	t.Setenv("TMPDIR", t.TempDir())
	if WorkspaceTargetCredentialSocket() != path {
		t.Fatal("isolated provider and client would use different sockets")
	}
	t.Setenv(EnvInstanceVariant, "workspace-other")
	if WorkspaceTargetCredentialSocket() == path {
		t.Fatal("test variant could intercept another variant's socket")
	}
}

func TestWorkspaceTargetCredentialUsesExactSocketAndStatus(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "aquila-socket-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "peer.sock")
	if _, err := resolveWorkspaceTargetCredential(t.Context(), path, "device", testNativeDevice); !errors.Is(err, ErrWorkspaceTargetCredentialMissing) {
		t.Fatal("an uninstalled native listener prevented existing ordinary target access")
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Skipf("unix transport unavailable: %v", err)
	}
	reply := make(chan int, 1)
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/native-target-credential" || r.URL.Query().Get("kind") != "device" ||
			r.URL.Query().Get("target") != testNativeDevice || r.Header.Get(HeaderAgentIdentityToken) != "" {
			t.Error("broker did not receive the exact target-only selector")
		}
		status := <-reply
		w.WriteHeader(status)
		if status == http.StatusOK {
			_, _ = w.Write([]byte(`{"token":"` + testNativeToken + `","grant_receipt":"` + workspaceTargetGrantPrefix + `test-receipt"}`))
		} else if status == http.StatusNotFound {
			_, _ = w.Write([]byte(`{"code":"native_target_not_enrolled"}`))
		}
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })

	reply <- http.StatusOK
	credential, err := resolveWorkspaceTargetCredential(context.Background(), path, "device", testNativeDevice)
	if err != nil || credential.Token != testNativeToken || credential.GrantReceipt != workspaceTargetGrantPrefix+"test-receipt" {
		t.Fatal("authority's exact target credential was not accepted")
	}
	reply <- http.StatusNotFound
	if _, err = resolveWorkspaceTargetCredential(t.Context(), path, "device", testNativeDevice); !errors.Is(err, ErrWorkspaceTargetCredentialMissing) {
		t.Fatal("explicit absent enrollment did not allow ordinary credential fallback")
	}
	reply <- http.StatusForbidden
	if _, err = resolveWorkspaceTargetCredential(t.Context(), path, "device", testNativeDevice); err == nil || errors.Is(err, ErrWorkspaceTargetCredentialMissing) {
		t.Fatal("denied enrollment allowed fallback")
	}
}

func TestWorkspaceTargetRequestFencesRedirectsAndAmbientIdentity(t *testing.T) {
	const route = "/api/v1/device/targets/" + testNativeDevice + "/agent/attach"
	t.Setenv(EnvIdentityToken, "unrelated-ordinary-token")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != route {
			t.Error("protected request followed a redirect")
		}
		if r.Header.Get(HeaderWorkspaceTargetCredential) != testNativeToken ||
			r.Header.Get(HeaderAgentIdentityToken) != "" || r.Header.Get("Authorization") != "" {
			t.Error("native request mixed ordinary credentials")
		}
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client := NewHTTPClient(HTTPClientOptions{BaseOptions: APIBaseOptions{DefaultBase: server.URL}, Token: "unrelated-human"})
	if _, err := client.DoWithHeaders(t.Context(), http.MethodPost, route, nil, nil,
		map[string]string{HeaderWorkspaceTargetCredential: testNativeToken}); err == nil {
		t.Fatal("protected request accepted redirect")
	}
	for _, dest := range []string{"https://remote.example" + route, server.URL + "/api/v1/runs", server.URL + route + "?selector=other"} {
		req, err := http.NewRequest(http.MethodPost, dest, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(HeaderWorkspaceTargetCredential, testNativeToken)
		if err := ValidateWorkspaceTargetRequest(req); err == nil {
			t.Fatal("credential allowed outside its native transport boundary")
		}
	}
}
