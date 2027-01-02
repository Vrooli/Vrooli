package mcpcatalog

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

func TestCheckUpdateReadsOnlyDeclaredOfficialPackageMetadata(t *testing.T) {
	server := Server{ID: "gsc", Version: "1.4.0", Package: "open-gsc-mcp", PackageURL: "https://pypi.org/pypi/open-gsc-mcp/json", UpdateSource: "pypi"}
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodGet || request.URL.Host != "pypi.org" || request.URL.Path != "/pypi/open-gsc-mcp/json" {
			t.Fatalf("unexpected package metadata request: %s %s", request.Method, request.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"info":{"name":"open-gsc-mcp","version":"1.4.0"}}`)), Header: make(http.Header), Request: request}, nil
	})}
	result := CheckUpdate(context.Background(), server, client)
	if result.State != "current" || result.Latest != "1.4.0" {
		t.Fatalf("metadata result = %+v", result)
	}
}

func TestCheckUpdateRejectsUntrustedMetadataEndpoint(t *testing.T) {
	server := Server{ID: "fixture", Version: "1.0.0", Package: "fixture", PackageURL: "https://example.invalid/pypi/fixture/json", UpdateSource: "pypi"}
	called := false
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		called = true
		return nil, nil
	})}
	result := CheckUpdate(context.Background(), server, client)
	if called || result.State != "unknown" {
		t.Fatalf("untrusted metadata URL was contacted: called=%v result=%+v", called, result)
	}
}

func TestCheckUpdateReadsNPMMetadataForScopedPackage(t *testing.T) {
	server := Server{ID: "fixture", Version: "1.0.0", Package: "@scope/fixture", PackageURL: "https://registry.npmjs.org/@scope%2Ffixture/latest", UpdateSource: "npm"}
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodGet || request.URL.Host != "registry.npmjs.org" || request.URL.EscapedPath() != "/@scope%2Ffixture/latest" {
			t.Fatalf("unexpected npm metadata request: %s %s", request.Method, request.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"name":"@scope/fixture","version":"2.1.0"}`)), Header: make(http.Header), Request: request}, nil
	})}
	result := CheckUpdate(context.Background(), server, client)
	if result.State != "version_differs" || result.Latest != "2.1.0" {
		t.Fatalf("npm metadata result = %+v", result)
	}
}

func TestCheckUpdateRejectsInvalidNPMPackageAndEndpoint(t *testing.T) {
	for _, server := range []Server{
		{ID: "fixture", Version: "1.0.0", Package: "../fixture", PackageURL: "https://registry.npmjs.org/..%2Ffixture/latest", UpdateSource: "npm"},
		{ID: "fixture", Version: "1.0.0", Package: "@scope/fixture", PackageURL: "https://example.invalid/@scope%2Ffixture/latest", UpdateSource: "npm"},
	} {
		called := false
		client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			called = true
			return nil, nil
		})}
		result := CheckUpdate(context.Background(), server, client)
		if called || result.State != "unknown" {
			t.Fatalf("untrusted npm metadata URL was contacted: called=%v result=%+v", called, result)
		}
	}
}

func TestCheckUpdateBlocksMetadataRedirectsToOtherHosts(t *testing.T) {
	server := Server{ID: "fixture", Version: "1.0.0", Package: "fixture", PackageURL: "https://registry.npmjs.org/fixture/latest", UpdateSource: "npm"}
	requests := 0
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		requests++
		return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": []string{"https://example.invalid/metadata"}}, Body: io.NopCloser(strings.NewReader("")), Request: request}, nil
	})}
	result := CheckUpdate(context.Background(), server, client)
	if requests != 1 || result.State != "unknown" {
		t.Fatalf("metadata redirect was not blocked: requests=%d result=%+v", requests, result)
	}
}
