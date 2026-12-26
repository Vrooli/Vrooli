// Package testutil owns isolated, test-scoped Hub servers.
package testutil

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func Server(t testing.TB, handler http.Handler) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}
