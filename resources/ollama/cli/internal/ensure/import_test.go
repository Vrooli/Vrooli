package ensure

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUploadGGUFBlobUsesExactDigestAndBytes(t *testing.T) {
	const digest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/blobs/sha256:"+digest {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.ContentLength != int64(len("GGUF fixture")) || r.Header.Get("Content-Type") != "application/octet-stream" {
			t.Errorf("content length/type = %d/%q", r.ContentLength, r.Header.Get("Content-Type"))
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != "GGUF fixture" {
			t.Errorf("blob body = %q", body)
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()
	client := &Client{BaseURL: server.URL, HTTP: server.Client()}
	if err := client.UploadGGUFBlob(context.Background(), digest, strings.NewReader("GGUF fixture"), int64(len("GGUF fixture"))); err != nil {
		t.Fatal(err)
	}
}

func TestCreateGGUFModelUsesDigestBoundFileAndRequiresSuccess(t *testing.T) {
	const digest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/create" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		var got struct {
			Model   string            `json:"model"`
			Stream  *bool             `json:"stream"`
			Files   map[string]string `json:"files"`
			License []string          `json:"license"`
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode create request: %v", err)
		}
		if got.Model != "sense-loop:q4" || got.Stream == nil || *got.Stream || got.Files["model.gguf"] != "sha256:"+digest || len(got.License) != 1 || got.License[0] != "Apache-2.0" {
			t.Errorf("create request = %+v", got)
		}
		_, _ = io.WriteString(w, `{"status":"success"}`)
	}))
	defer server.Close()
	client := &Client{BaseURL: server.URL, HTTP: server.Client()}
	if err := client.CreateGGUFModel(context.Background(), "sense-loop:q4", "model.gguf", digest, []string{"Apache-2.0"}); err != nil {
		t.Fatal(err)
	}
}

func TestCreateGGUFModelRejectsNonSuccessAndInvalidDigest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"status":"writing manifest"}`)
	}))
	defer server.Close()
	client := &Client{BaseURL: server.URL, HTTP: server.Client()}
	const digest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if err := client.CreateGGUFModel(context.Background(), "sense-loop:q4", "model.gguf", digest, []string{"Apache-2.0"}); err == nil {
		t.Fatal("accepted a create response that did not confirm success")
	}
	if err := client.UploadGGUFBlob(context.Background(), "bad", strings.NewReader("GGUF"), 4); err == nil {
		t.Fatal("accepted an invalid artifact digest")
	}
}
