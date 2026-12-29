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
			if r.Header.Get(WhisperExpectedOwnerHeader) != "" || r.Header.Get(WhisperGenerationHeader) != "" || r.Header.Get(WhisperSequenceHeader) != "" {
				t.Error("untrusted caller identity reached native backend")
			}
			w.Header().Set(WhisperGenerationHeader, "untrusted-upstream")
			w.Header().Set(WhisperSequenceHeader, "9000")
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
	h := fixtureHandlers(t, "whisper")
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
	request := func(expected ...string) *httptest.ResponseRecorder {
		out := httptest.NewRecorder()
		in := httptest.NewRequest(http.MethodPost, "/inference", strings.NewReader("fixture"))
		in.Header.Set(WhisperGenerationHeader, "injected-caller")
		in.Header.Set(WhisperSequenceHeader, "999")
		for _, value := range expected {
			in.Header.Add(WhisperExpectedOwnerHeader, value)
		}
		edge.Handler.ServeHTTP(out, in)
		return out
	}
	first := request()
	if first.Code != 200 || first.Header().Get(WhisperSequenceHeader) != "1" || first.Header().Get(WhisperGenerationHeader) != owner.Generation ||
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
	// The edge outlived the launch. No speech pinned by the client before
	// the replacement can be forwarded to the new private bridge.
	for _, pins := range [][]string{{owner.dispatchToken()}, {replacement.dispatchToken(), owner.dispatchToken()}} {
		if rejected := request(pins...); rejected.Code != http.StatusServiceUnavailable || calls.Load() != 2 {
			t.Fatalf("stale or ambiguous owner reached worker: status=%d calls=%d", rejected.Code, calls.Load())
		}
	}
	next := request(replacement.dispatchToken())
	if next.Code != 200 || next.Header().Get(WhisperSequenceHeader) != "1" || next.Header().Get(WhisperGenerationHeader) != replacement.Generation || len(used) != 1 {
		t.Fatalf("fresh owner did not get an independent pool: status=%d headers=%v connections=%d", next.Code, next.Header(), connections.Load())
	}
	if nextConnection := <-used; nextConnection == firstConnection {
		t.Fatal("fresh generation reused the previous generation's HTTP connection")
	}
}

func TestWhisperSequenceRequiresProvenWorkerHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owner.json")
	owner := WhisperInferenceOwner{Generation: strings.Repeat("a", 64)}
	f := whisperInferenceFence{path: path, bound: owner}
	if n := f.verifiedSequence(owner, f.reserveSequence(owner)); n != 1 {
		t.Fatalf("first inference sequence = %d", n)
	}
	restarted := whisperInferenceFence{path: path, bound: owner}
	if n := restarted.verifiedSequence(owner, restarted.reserveSequence(owner)); n != 2 {
		t.Fatalf("edge restart lost verified history, got %d", n)
	}
	owner.Generation = strings.Repeat("b", 64)
	restarted.bound = owner
	first, second := restarted.reserveSequence(owner), restarted.reserveSequence(owner)
	if restarted.verifiedSequence(owner, second) != 0 || restarted.verifiedSequence(owner, first) != 0 {
		t.Fatal("overlapping initial requests claimed a phase")
	}
	if n := restarted.verifiedSequence(owner, restarted.reserveSequence(owner)); n != 3 {
		t.Fatalf("request after verified success = %d", n)
	}
	owner.Generation = strings.Repeat("c", 64)
	restarted.bound = owner
	restarted.reserveSequence(owner) // No successful response.
	if n := restarted.verifiedSequence(owner, restarted.reserveSequence(owner)); n != 0 {
		t.Fatalf("abandoned first request proved a phase, got %d", n)
	}
	if err := os.WriteFile(path+".sequence", []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	broken := whisperInferenceFence{path: path, bound: owner}
	if n := broken.verifiedSequence(owner, broken.reserveSequence(owner)); n != 0 {
		t.Fatalf("corrupt counter claimed a phase, got %d", n)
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
