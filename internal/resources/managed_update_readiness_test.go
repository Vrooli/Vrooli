package resources

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"

	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
)

func TestGenericManagedUpdateUsesHTTPReadiness(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	port := listener.Addr().(*net.TCPAddr).Port
	contract := ManagedUpdateContract{Manifest: ResourceManifest{
		Name:         "exclusive-http-fixture",
		HealthChecks: []ResourceHealthCheck{{Kind: manifestpkg.HealthCheckReadiness, Type: "http", Target: "http://127.0.0.1:" + strconv.Itoa(port) + "/ready"}},
	}}
	client, err := observeManagedUpdateReadiness(context.Background(), contract, port, nil, nil)
	if err != nil {
		t.Fatalf("generic exclusive service readiness failed: %v", err)
	}
	client.CloseIdleConnections()
}

func TestManagedUpdateReadinessRequiresOpenRGBSDKCheckKind(t *testing.T) {
	contract := ManagedUpdateContract{Manifest: ResourceManifest{
		Name:         openRGBResourceName,
		HealthChecks: []ResourceHealthCheck{{Kind: manifestpkg.HealthCheckReadiness, Type: "http", Target: "http://127.0.0.1:6742/ready"}},
	}}
	if _, err := observeManagedUpdateReadiness(context.Background(), contract, 6742, nil, nil); err == nil {
		t.Fatal("OpenRGB readiness accepted an ordinary HTTP check in place of SDK v6")
	}
}

func TestManagedUpdateReadinessRejectsEscapedEndpoint(t *testing.T) {
	contract := ManagedUpdateContract{Manifest: ResourceManifest{
		Name: "exclusive-http-fixture",
		HealthChecks: []ResourceHealthCheck{{
			Kind:   manifestpkg.HealthCheckReadiness,
			Type:   "http",
			Target: "http://127.0.0.2:12345/ready",
		}},
	}}
	_, err := observeManagedUpdateReadiness(context.Background(), contract, 12345, nil, nil)
	if err == nil || err.Error() != "readiness escaped the exact role loopback endpoint" {
		t.Fatalf("escaped endpoint error=%v, want exact confinement error", err)
	}
}

func TestManagedUpdateReadinessRejectsRedirect(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var finalCount atomic.Int32
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ready":
			http.Redirect(w, r, "/final", http.StatusFound)
		case "/final":
			finalCount.Add(1)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })

	port := listener.Addr().(*net.TCPAddr).Port
	contract := ManagedUpdateContract{Manifest: ResourceManifest{
		Name:         "exclusive-http-fixture",
		HealthChecks: []ResourceHealthCheck{{Kind: manifestpkg.HealthCheckReadiness, Type: "http", Target: "http://127.0.0.1:" + strconv.Itoa(port) + "/ready"}},
	}}
	_, err = observeManagedUpdateReadiness(context.Background(), contract, port, nil, nil)
	if err == nil || err.Error() != "role readiness returned HTTP 302" {
		t.Fatalf("redirect readiness error=%v, want HTTP 302 rejection", err)
	}
	if got := finalCount.Load(); got != 0 {
		t.Fatalf("redirect followed unexpectedly; /final was called %d times", got)
	}
}
