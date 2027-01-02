package fetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

type retryFixture struct {
	calls int
	run   func(int) error
}

func (f *retryFixture) downloadResumableWithDigest(_ context.Context, _, _, _ string, _ func(int64, int64) error) (string, int64, error) {
	f.calls++
	return "", 0, f.run(f.calls)
}

func TestPinnedRetryStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	f := &retryFixture{run: func(int) error { cancel(); return io.ErrUnexpectedEOF }}
	_, _, err := retryPinnedDownload(ctx, f, "unused", "unused", hashBytes([]byte("fixture")), nil)
	if !errors.Is(err, io.ErrUnexpectedEOF) || f.calls != 1 {
		t.Fatalf("calls=%d err=%v", f.calls, err)
	}
}

func TestPinnedAcquisitionRetriesShortReadWithRange(t *testing.T) {
	body := bytes.Repeat([]byte("model-weights-"), 8192)
	const prefix = 8192
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			_, _ = w.Write(body[:prefix])
			return
		}
		if r.Header.Get("Range") != fmt.Sprintf("bytes=%d-", prefix) {
			t.Errorf("range = %q", r.Header.Get("Range"))
			http.Error(w, "bad range", 400)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", prefix, len(body)-1, len(body)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(body[prefix:])
	}))
	defer server.Close()
	root := t.TempDir()
	source := Source{Assets: []Asset{{URL: server.URL, Filename: "model.bin", SHA256: hashBytes(body)}}}
	a := Acquirer{Root: root, Download: HTTPDownloader{Client: server.Client()}}
	got, err := a.Acquire(context.Background(), source, filepath.Join(root, "models", "fixture"), "", 1, nil)
	if err != nil || got.Checksum != hashBytes(body) || requests.Load() != 2 {
		t.Fatalf("acquire=%+v requests=%d err=%v", got, requests.Load(), err)
	}
}

func TestPinnedAcquisitionDoesNotRetryObserverFailure(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = io.WriteString(w, strings.Repeat("x", 8192))
	}))
	defer server.Close()
	root := t.TempDir()
	source := Source{Assets: []Asset{{URL: server.URL, Filename: "model.bin", SHA256: hashBytes([]byte(strings.Repeat("x", 8192)))}}}
	a := Acquirer{Root: root, Download: HTTPDownloader{Client: server.Client()}, DiskProgressObserver: func(context.Context, string, int64, int64) error { return io.ErrUnexpectedEOF }}
	_, err := a.Acquire(context.Background(), source, filepath.Join(root, "models", "fixture"), "", 1, nil)
	if !errors.Is(err, io.ErrUnexpectedEOF) || requests.Load() != 1 {
		t.Fatalf("requests=%d err=%v", requests.Load(), err)
	}
}

func TestPinnedDownloadResumesAndPreservesAdmission(t *testing.T) {
	body := bytes.Repeat([]byte("model-weights-"), 8192)
	prefix := 10000
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != fmt.Sprintf("bytes=%d-", prefix) {
			t.Errorf("range %q", r.Header.Get("Range"))
			http.Error(w, "wrong range", 400)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", prefix, len(body)-1, len(body)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(body[prefix:])
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "model")
	if err := os.WriteFile(path, body[:prefix], 0o600); err != nil {
		t.Fatal(err)
	}
	var seen []int64
	sum, size, err := (HTTPDownloader{Client: server.Client()}).downloadResumableWithDigest(context.Background(), server.URL, path, hashBytes(body), func(done, _ int64) error { seen = append(seen, done); return nil })
	if err != nil || sum != hashBytes(body) || size != int64(len(body)) || len(seen) < 2 || seen[0] != int64(prefix) {
		t.Fatalf("sum=%s size=%d seen=%v err=%v", sum, size, seen, err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("resumed content mismatch: %v", err)
	}
}

func TestPinnedResumeRejectsMalformedRangeAndDeniedGrowth(t *testing.T) {
	body := bytes.Repeat([]byte("a"), 65536)
	prefix := 100
	for _, badRange := range []bool{false, true} {
		t.Run(fmt.Sprint("badRange=", badRange), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				start := prefix
				if badRange {
					start++
				}
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(body)-1, len(body)))
				w.WriteHeader(206)
				_, _ = w.Write(body[prefix:])
			}))
			defer server.Close()
			path := filepath.Join(t.TempDir(), "model")
			if err := os.WriteFile(path, body[:prefix], 0o600); err != nil {
				t.Fatal(err)
			}
			denied := errors.New("denied")
			_, _, err := (HTTPDownloader{Client: server.Client()}).downloadResumableWithDigest(context.Background(), server.URL, path, hashBytes(body), func(done, _ int64) error {
				if done > int64(prefix) {
					return denied
				}
				return nil
			})
			if err == nil || (!badRange && !errors.Is(err, denied)) {
				t.Fatalf("error=%v", err)
			}
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, body[:prefix]) {
				t.Fatalf("prefix changed: %v", err)
			}
		})
	}
}

func TestPinnedResumeUsesFullResponseWhenRangeIgnored(t *testing.T) {
	body := bytes.Repeat([]byte("b"), 65536)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Range") != "bytes=10-" {
			t.Errorf("missing prefix request: %v", r.Header)
		}
		_, _ = w.Write(body)
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "model")
	if err := os.WriteFile(path, []byte("old-prefix"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum, size, err := (HTTPDownloader{Client: server.Client()}).downloadResumableWithDigest(context.Background(), server.URL, path, hashBytes(body), nil)
	if err != nil || size != int64(len(body)) || sum != hashBytes(body) || calls != 1 {
		t.Fatalf("size=%d calls=%d err=%v", size, calls, err)
	}
}

func TestAcquirerResumesCrashLeftPinnedAsset(t *testing.T) {
	body := bytes.Repeat([]byte{0x31}, 100000)
	prefix := 10000
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Header.Get("Range") != fmt.Sprintf("bytes=%d-", prefix) {
			t.Errorf("unexpected range %q", r.Header.Get("Range"))
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", prefix, len(body)-1, len(body)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(body[prefix:])
	}))
	defer server.Close()
	root := t.TempDir()
	dest := filepath.Join(root, "models", "example")
	source := Source{Assets: []Asset{{URL: server.URL, Filename: "model.bin", SHA256: hashBytes(body)}}}
	stage := StageDir(root, dest, source)
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "model.bin"), body[:prefix], 0o600); err != nil {
		t.Fatal(err)
	}
	acquirer := Acquirer{Root: root, Download: HTTPDownloader{Client: server.Client()}}
	got, err := acquirer.Acquire(context.Background(), source, dest, "", 1, nil)
	if err != nil || got.Checksum != hashBytes(body) || requests != 1 {
		t.Fatalf("receipt=%+v requests=%d err=%v", got, requests, err)
	}
	actual, err := os.ReadFile(filepath.Join(dest, "model.bin"))
	if err != nil || !bytes.Equal(actual, body) {
		t.Fatalf("published data mismatch: %v", err)
	}
}

func TestAcquirerRejectsCorruptResumedPrefix(t *testing.T) {
	body := bytes.Repeat([]byte{0x31}, 100000)
	prefix := 10000
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", prefix, len(body)-1, len(body)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(body[prefix:])
	}))
	defer server.Close()
	root := t.TempDir()
	dest := filepath.Join(root, "models", "example")
	source := Source{Assets: []Asset{{URL: server.URL, Filename: "model.bin", SHA256: hashBytes(body)}}}
	stage := StageDir(root, dest, source)
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "model.bin"), bytes.Repeat([]byte{0x32}, prefix), 0o600); err != nil {
		t.Fatal(err)
	}
	acquirer := Acquirer{Root: root, Download: HTTPDownloader{Client: server.Client()}}
	if _, err := acquirer.Acquire(context.Background(), source, dest, "", 1, nil); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("corrupt prefix accepted: %v", err)
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("corrupt asset was published: %v", err)
	}
}

func TestResumingACompleteFileNeedsOnlyDiskAdmission(t *testing.T) {
	body := []byte("already complete")
	path := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(path, body, 0o600))
	d := HTTPDownloader{Client: &http.Client{Transport: metadataTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("resuming a complete file must not issue another request")
		return nil, nil
	})}}
	var accounted int64
	digest, n, err := d.downloadResumableWithDigest(t.Context(), "unused", path, hashBytes(body), func(done, _ int64) error { accounted = done; return nil })
	require.NoError(t, err)
	require.EqualValues(t, len(body), n)
	require.Equal(t, n, accounted)
	require.Equal(t, hashBytes(body), digest)
	_, _, err = d.downloadResumableWithDigest(t.Context(), "unused", path, "unverified", nil)
	require.Error(t, err)
	_, _, err = retryPinnedDownload(t.Context(), d, "unused", path, hashBytes(body), func(int64, int64) error { return io.ErrUnexpectedEOF })
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	require.ErrorContains(t, err, io.ErrUnexpectedEOF.Error())
}

func TestResumedRangeCannotWriteBeyondItsDeclaredLength(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(path, []byte("abc"), 0o600))
	d := HTTPDownloader{Client: &http.Client{Transport: metadataTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 206, Header: http.Header{"Content-Range": {"bytes 3-4/5"}}, ContentLength: -1, Body: io.NopCloser(strings.NewReader("defg"))}, nil
	})}}
	_, _, err := d.downloadResumableWithDigest(t.Context(), "https://models.example/test", path, hashBytes([]byte("abcde")), nil)
	require.Error(t, err)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "abc", string(data))
}
