package artifactreader

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func fixtureIdentity() QualificationIdentity {
	return QualificationIdentity{Scenario: "desktop-app", ProfileID: "stable", CandidateCommit: "abc123", ArtifactManifestDigest: "sha256:manifest", Target: "linux-x64", Channel: "stable", PolicyVersion: 1, CandidateID: "candidate-1", DestinationRevisionID: "revision-1", AuthorizationEpoch: 4}
}

func serveArtifact(t *testing.T, body []byte, identity QualificationIdentity, digest string, status int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/release-artifacts/object-1" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer fixture" {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		encoded, _ := json.Marshal(identity)
		w.Header().Set("X-Vrooli-Artifact-SHA256", digest)
		w.Header().Set("X-Vrooli-Artifact-Qualification", base64.RawURLEncoding.EncodeToString(encoded))
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}))
}

func TestReadStreamsAndValidatesArtifact(t *testing.T) {
	body := []byte("appimage fixture bytes")
	sum := sha256.Sum256(body)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	server := serveArtifact(t, body, fixtureIdentity(), digest, http.StatusOK)
	defer server.Close()
	client := &Client{BaseURL: server.URL, Authorization: func(context.Context) (string, error) { return "Bearer fixture", nil }}
	var got bytes.Buffer
	if err := client.Read(context.Background(), "object-1", digest, fixtureIdentity(), &got); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), body) {
		t.Fatalf("body = %q", got.Bytes())
	}
}

func TestReadRejectsQualificationBeforeStreaming(t *testing.T) {
	body := []byte("bytes must not be emitted")
	sum := sha256.Sum256(body)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	id := fixtureIdentity()
	id.CandidateID = "other-candidate"
	server := serveArtifact(t, body, id, digest, http.StatusOK)
	defer server.Close()
	client := &Client{BaseURL: server.URL, Authorization: func(context.Context) (string, error) { return "Bearer fixture", nil }}
	var got bytes.Buffer
	if err := client.Read(context.Background(), "object-1", digest, fixtureIdentity(), &got); err == nil {
		t.Fatal("expected identity mismatch")
	}
	if got.Len() != 0 {
		t.Fatalf("wrote %d bytes before identity validation", got.Len())
	}
}

func TestReadRejectsBodyDigestMismatch(t *testing.T) {
	body := []byte("wrong bytes")
	claimed := sha256.Sum256([]byte("expected bytes"))
	digest := "sha256:" + hex.EncodeToString(claimed[:])
	server := serveArtifact(t, body, fixtureIdentity(), digest, http.StatusOK)
	defer server.Close()
	client := &Client{BaseURL: server.URL, Authorization: func(context.Context) (string, error) { return "Bearer fixture", nil }}
	var got bytes.Buffer
	if err := client.Read(context.Background(), "object-1", digest, fixtureIdentity(), &got); err == nil {
		t.Fatal("expected body digest mismatch")
	}
	if !bytes.Equal(got.Bytes(), body) {
		t.Fatalf("streamed bytes = %q", got.Bytes())
	}
}

func TestReadRejectsUnexpectedStatus(t *testing.T) {
	server := serveArtifact(t, nil, fixtureIdentity(), "", http.StatusForbidden)
	defer server.Close()
	client := &Client{BaseURL: server.URL, Authorization: func(context.Context) (string, error) { return "Bearer fixture", nil }}
	if err := client.Read(context.Background(), "object-1", "sha256:"+string(bytes.Repeat([]byte("0"), 64)), fixtureIdentity(), io.Discard); err == nil {
		t.Fatal("expected HTTP status error")
	}
}
