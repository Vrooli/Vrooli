package fetch

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestHTTPDownloaderStreamsAndReportsProgress(t *testing.T) {
	body := []byte("download-body")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "13")
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)

	var calls int
	var finalDone, finalTotal int64
	dest := filepath.Join(t.TempDir(), "model.bin")
	err := HTTPDownloader{Client: srv.Client()}.Download(context.Background(), srv.URL+"/model.bin", dest, func(done, total int64) {
		calls++
		finalDone = done
		finalTotal = total
	})
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read downloaded file: %v", err)
	}
	info, err := os.Stat(dest)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("downloaded file mode = %v, %v; want 0600", info, err)
	}
	if !bytes.Equal(got, body) {
		t.Fatalf("downloaded body = %q, want %q", got, body)
	}
	if calls == 0 || finalDone != int64(len(body)) || finalTotal != int64(len(body)) {
		t.Fatalf("progress calls=%d done=%d total=%d", calls, finalDone, finalTotal)
	}
}

func TestAcquirerChecksStreamingDownloadDigestBeforePublishing(t *testing.T) {
	body := bytes.Repeat([]byte{0x33}, 65536)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(body)
	}))
	t.Cleanup(server.Close)
	root := t.TempDir()
	destination := filepath.Join(root, "model")
	acquirer := Acquirer{Root: root, Download: HTTPDownloader{Client: server.Client()}}
	asset := Asset{URL: server.URL + "/model.bin", Filename: "model.bin", SHA256: hashBytes(body)}
	result, err := acquirer.Acquire(t.Context(), Source{Assets: []Asset{asset}}, destination, "", 1, nil)
	if err != nil || result.Checksum != asset.SHA256 || result.SizeBytes != int64(len(body)) {
		t.Fatalf("acquire streamed model: %+v, %v", result, err)
	}
	asset.SHA256 = hashBytes([]byte("different model"))
	_, err = acquirer.Acquire(t.Context(), Source{Assets: []Asset{asset}}, destination, "", 1, nil)
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("replace with wrong digest: %v", err)
	}
	if sum, _, err := HashFile(filepath.Join(destination, "model.bin")); err != nil || sum != result.Checksum {
		t.Fatalf("previous verified download changed after rejected replacement: %s, %v", sum, err)
	}
}

func TestHTTPDownloaderRejectsBadRequestAndStatus(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "model.bin")
	if err := (HTTPDownloader{}).Download(context.Background(), "://bad-url", dest, nil); err == nil {
		t.Fatal("expected invalid URL error")
	}

	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	if err := (HTTPDownloader{Client: srv.Client()}).Download(context.Background(), srv.URL, dest, nil); err == nil {
		t.Fatal("expected non-200 status error")
	}
}
