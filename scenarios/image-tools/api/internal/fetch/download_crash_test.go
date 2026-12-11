package fetch

import (
	"bytes"
	"context"
	"errors"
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
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	}))
	defer server.Close()
	root := t.TempDir()
	source := Source{Assets: []Asset{{URL: server.URL, Filename: "model.bin", SHA256: hashBytes(body)}}}
	dest := filepath.Join(root, "models", "model")
	stageFile := filepath.Join(StageDir(root, dest, source), "model.bin")
	cmd := exec.Command(os.Args[0], "-test.run=^TestPinnedAssetResumesAfterProducerCrash$")
	cmd.Env = append(os.Environ(), childEnv+"=1", "VROOLI_FETCH_TEST_ROOT="+root, "VROOLI_FETCH_TEST_URL="+server.URL, "VROOLI_FETCH_TEST_SHA="+hashBytes(body))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	select {
	case <-firstWritten:
	case <-time.After(10 * time.Second):
		t.Fatal("producer did not receive first chunk")
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		info, err := os.Stat(stageFile)
		if err == nil && info.Size() > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("producer did not persist a partial file")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// A second process may request a different revision for the same
	// destination. It must not start its download while the first owns it.
	secondSource := Source{Assets: []Asset{{URL: server.URL, Filename: "model.bin", SHA256: hashBytes([]byte("different revision"))}}}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	second := Acquirer{Root: root, Download: HTTPDownloader{Client: server.Client()}}
	_, secondErr := second.Acquire(ctx, secondSource, dest, "", 1, nil)
	cancel()
	if !errors.Is(secondErr, ErrStageBusy) || requests.Load() != 1 {
		t.Fatalf("concurrent revision not serialized: requests=%d err=%v", requests.Load(), secondErr)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	close(release)
	info, err := os.Stat(stageFile)
	if err != nil || info.Size() <= 0 || info.Size() >= int64(len(body)) {
		t.Fatalf("partial file: %+v %v", info, err)
	}
	acquirer := Acquirer{Root: root, Download: HTTPDownloader{Client: server.Client()}}
	result, err := acquirer.Acquire(context.Background(), source, dest, "", 1, nil)
	if err != nil || result.Checksum != hashBytes(body) || resumedAt.Load() != info.Size() || requests.Load() != 2 {
		t.Fatalf("result=%+v resume=%d partial=%d requests=%d err=%v", result, resumedAt.Load(), info.Size(), requests.Load(), err)
	}
	got, err := os.ReadFile(filepath.Join(dest, "model.bin"))
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("published result differs: %v", err)
	}
}
