package presentationpackage

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchVerifiedBytesChecksOwnerHashesAndRouteHeaders(t *testing.T) {
	body := []byte("\x89PNG\r\n\x1a\nsmall fixture")
	hash := Digest(body)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/presentation-assets/"+hash+".png" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		w.Header().Set("ETag", `"`+hash+`"`)
		w.Header().Set("X-Content-SHA256", hash)
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		_, _ = w.Write(body)
	}))
	defer server.Close()
	data, err := fetchVerifiedBytes(context.Background(), server.Client(), server.URL, "/api/v1/presentation-assets/"+hash+".png", hash, "image/png", 1024)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(body) {
		t.Fatalf("downloaded bytes mismatch")
	}
	if _, err := fetchVerifiedBytes(context.Background(), server.Client(), server.URL, "/api/v1/presentation-assets/"+hash+".png", strings.Repeat("0", 64), "image/png", 1024); err == nil {
		t.Fatal("expected hash mismatch")
	}
}

func TestRestoreLocalMediaUploadsExactBundledMP4(t *testing.T) {
	body := []byte("0000ftypisom\x00\x00\x02\x00")
	hash := Digest(body)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/admin/presentation-media" {
			t.Fatalf("unexpected upload route: %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Content-Type") != "video/mp4" {
			t.Fatalf("unexpected media type %q", r.Header.Get("Content-Type"))
		}
		got, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(body) {
			t.Fatal("upload bytes differ from the package asset")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"sha256":%q,"bytes":%d,"mime":"video/mp4"}`, hash, len(body))
	}))
	defer server.Close()

	pkg := Package{
		Manifest: Manifest{Assets: []AssetReference{{ID: "blocks/0/media_ref", Disposition: "bundled", ContentSHA256: hash, MediaType: "video/mp4", BytesFile: "assets/" + hash + ".mp4"}}},
		Blobs:    map[string][]byte{"assets/" + hash + ".mp4": body},
	}
	if err := restoreLocalMedia(context.Background(), server.Client(), server.URL, pkg); err != nil {
		t.Fatal(err)
	}
}
