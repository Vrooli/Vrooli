package fetch

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPinnedAssetResumesAfterProducerCrash(t *testing.T) {
	const childEnv = "VROOLI_FETCH_CRASH_TEST_CHILD"
	if os.Getenv(childEnv) == "1" {
		root := os.Getenv("VROOLI_FETCH_TEST_ROOT")
		url := os.Getenv("VROOLI_FETCH_TEST_URL")
		digest := os.Getenv("VROOLI_FETCH_TEST_SHA")
		acquirer := Acquirer{Root: root, Download: HTTPDownloader{}}
		_, err := acquirer.Acquire(context.Background(), Source{Assets: []Asset{{URL: url, Filename: "model.bin", SHA256: digest}}}, filepath.Join(root, "models", "model"), "", 1, nil)
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	body := bytes.Repeat([]byte("test-model-weights"), 131072)
	const prefix = 128 << 10
	firstWritten := make(chan struct{})
	release := make(chan struct{})
	var requests atomic.Int32
	var resumedAt atomic.Int64
	server := httptest.NewServer(interruptedServer(body, prefix, &requests, &resumedAt, firstWritten, release))
	defer server.Close()
	root := t.TempDir()
	source := Source{Assets: []Asset{{URL: server.URL, Filename: "model.bin", SHA256: hashBytes(body)}}}
	dest := filepath.Join(root, "models", "model")
	stageFile := filepath.Join(StageDir(root, dest, source), "model.bin")
	cmd := exec.Command(os.Args[0], "-test.run=^TestPinnedAssetResumesAfterProducerCrash$")
	cmd.Env = append(os.Environ(), childEnv+"=1", "VROOLI_FETCH_TEST_ROOT="+root, "VROOLI_FETCH_TEST_URL="+server.URL, "VROOLI_FETCH_TEST_SHA="+hashBytes(body))
	require.NoError(t, cmd.Start())
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	select {
	case <-firstWritten:
	case <-time.After(10 * time.Second):
		t.Fatal("producer did not receive first chunk")
	}
	require.Eventually(t, func() bool {
		info, err := os.Stat(stageFile)
		return err == nil && info.Size() > 0
	}, 10*time.Second, 10*time.Millisecond, "producer did not persist a partial file")
	// A second process may request a different revision for the same
	// destination. It must not start its download while the first owns it.
	secondSource := Source{Assets: []Asset{{URL: server.URL, Filename: "model.bin", SHA256: hashBytes([]byte("different revision"))}}}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	second := Acquirer{Root: root, Download: HTTPDownloader{Client: server.Client()}}
	_, secondErr := second.Acquire(ctx, secondSource, dest, "", 1, nil)
	cancel()
	require.ErrorIs(t, secondErr, ErrStageBusy)
	require.EqualValues(t, 1, requests.Load())
	require.NoError(t, cmd.Process.Kill())
	_ = cmd.Wait()
	close(release)
	info, err := os.Stat(stageFile)
	require.NoError(t, err)
	require.Positive(t, info.Size())
	require.Less(t, info.Size(), int64(len(body)))
	result, err := second.Acquire(t.Context(), source, dest, "", 1, nil)
	require.NoError(t, err)
	require.Equal(t, hashBytes(body), result.Checksum)
	require.Equal(t, info.Size(), resumedAt.Load())
	require.EqualValues(t, 2, requests.Load())
	got, err := os.ReadFile(filepath.Join(dest, "model.bin"))
	require.NoError(t, err)
	require.True(t, bytes.Equal(body, got), "published bytes differ")
}

func interruptedServer(body []byte, prefix int, requests *atomic.Int32, resumedAt *atomic.Int64, firstWritten chan struct{}, release chan struct{}) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if header := r.Header.Get("Range"); header != "" {
			start, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(header, "bytes="), "-"))
			if err != nil || start <= 0 || start >= len(body) {
				http.Error(w, "invalid range", 400)
				return
			}
			resumedAt.Store(int64(start))
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(body)-1, len(body)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(body[start:])
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		_, _ = w.Write(body[:prefix])
		w.(http.Flusher).Flush()
		close(firstWritten)
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}
}
