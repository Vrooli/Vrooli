//go:build linux

package activityedge

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/packages/capacity/companion/companiontest"
)

func TestWhisperFenceDiscardsBufferedOldWorkerBodyAndReplacesPool(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "wf-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	unixPath := filepath.Join(dir, "private.sock")
	ownerPath := filepath.Join(dir, "owner.json")
	tcp, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcp.Close()
	binding, err := cliutil.ObserveProcessBinding(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	owner := WhisperInferenceOwner{
		Owner: binding, Bridge: binding, Worker: binding, Port: tcp.Addr().(*net.TCPAddr).Port,
		Generation: strings.Repeat("a", 64), ModelSHA256: strings.Repeat("b", 64), RuntimeSHA256: strings.Repeat("c", 64),
	}
	if err := WriteWhisperInferenceOwner(ownerPath, owner); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", unixPath)
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	firstByte := make(chan struct{})
	var calls, connections atomic.Int32
	type connectionKey struct{}
	used := make(chan int32, 4)
	backend := http.Server{
		ConnContext: func(ctx context.Context, _ net.Conn) context.Context {
			return context.WithValue(ctx, connectionKey{}, connections.Add(1))
		},
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get(WhisperGenerationHeader) != "" {
				t.Error("untrusted caller identity reached native backend")
			}
			w.Header().Set(WhisperGenerationHeader, "untrusted-upstream")
			w.Header().Set(WhisperModelDigestHeader, "untrusted-upstream")
			used <- r.Context().Value(connectionKey{}).(int32)
			index := calls.Add(1)
			if index == 2 {
				_, _ = io.WriteString(w, "old partial")
				w.(http.Flusher).Flush()
				close(firstByte)
				<-release
				_, _ = io.WriteString(w, " old tail")
				return
			}
			_, _ = io.WriteString(w, "current")
		}),
	}
	go func() { _ = backend.Serve(ln) }()
	defer backend.Close()
	defer close(release)
	h, err := ForResource("whisper")
	if err != nil {
		t.Fatal(err)
	}
	h.Ledger = companiontest.NewHost(t).Ledger
	h.GetEnv = func(key string) string {
		if key == WhisperInferenceOwnerEnv {
			return ownerPath
		}
		return ""
	}
	edge, err := h.server("127.0.0.1:0", "unix://"+unixPath, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	request := func() *httptest.ResponseRecorder {
		out := httptest.NewRecorder()
		in := httptest.NewRequest(http.MethodPost, "/inference", strings.NewReader("fixture"))
		in.Header.Set(WhisperGenerationHeader, "injected-caller")
		edge.Handler.ServeHTTP(out, in)
		return out
	}
	first := request()
	if first.Code != 200 || first.Header().Get(WhisperGenerationHeader) != owner.Generation ||
		first.Header().Get(WhisperModelDigestHeader) != owner.ModelSHA256 ||
		first.Header().Get(WhisperRuntimeDigestHeader) != owner.RuntimeSHA256 {
		t.Fatalf("first response lacked owner proof: status=%d headers=%v", first.Code, first.Header())
	}
	firstConnection := <-used
	result := make(chan *httptest.ResponseRecorder, 1)
	go func() { result <- request() }()
	select {
	case <-firstByte:
	case <-time.After(time.Second):
		t.Fatal("second request did not reach original Unix transport")
	}
	if second := <-used; second != firstConnection {
		t.Fatalf("control did not reuse the actual HTTP connection: first=%d next=%d", firstConnection, second)
	}
	replacement := owner
	replacement.Generation = strings.Repeat("d", 64)
	if err := WriteWhisperInferenceOwner(ownerPath, replacement); err != nil {
		t.Fatal(err)
	}
	release <- struct{}{}
	stale := <-result
	if stale.Code != http.StatusServiceUnavailable || strings.Contains(stale.Body.String(), "old partial") ||
		stale.Header().Get(WhisperGenerationHeader) != "" {
		t.Fatalf("stale worker bytes escaped: %+v %q", stale.Header(), stale.Body.String())
	}
	next := request()
	if next.Code != 200 || next.Header().Get(WhisperGenerationHeader) != replacement.Generation || len(used) != 1 {
		t.Fatalf("fresh owner did not get an independent pool: status=%d headers=%v connections=%d", next.Code, next.Header(), connections.Load())
	}
	if nextConnection := <-used; nextConnection == firstConnection {
		t.Fatal("fresh generation reused the previous generation's HTTP connection")
	}
}

func TestWhisperFenceKeepsLegacyCompatibilityAndRejectsDisappearingOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owner.json")
	fence := whisperInferenceFence{path: path}
	if owner, err := fence.currentOwner(); owner != (WhisperInferenceOwner{}) || err != nil {
		t.Fatalf("legacy edge unexpectedly required an owner: owner=%+v err=%v", owner, err)
	}
	pending := WhisperInferenceOwner{Generation: strings.Repeat("a", 64), Pending: true}
	if err := WriteWhisperInferenceOwner(path, pending); err != nil {
		t.Fatal(err)
	}
	if owner, err := fence.currentOwner(); owner != pending || err != nil {
		t.Fatalf("edge missed enrollment: owner=%+v err=%v", owner, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := fence.currentOwner(); err != errWhisperWorkerChanged {
		t.Fatalf("missing enrolled owner downgraded the route: %v", err)
	}
	if err := WriteWhisperInferenceOwner(path, WhisperInferenceOwner{}); err != nil {
		t.Fatal(err)
	}
	if owner, err := fence.currentOwner(); owner != (WhisperInferenceOwner{}) || err != nil {
		t.Fatalf("edge missed explicit lifecycle decision: owner=%+v err=%v", owner, err)
	}
}
