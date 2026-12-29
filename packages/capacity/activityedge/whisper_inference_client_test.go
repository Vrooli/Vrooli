//go:build linux

package activityedge

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/vrooli/cli-core/cliutil"
)

func TestWhisperInferenceClientTrustsOnlyBoundResponse(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "wic-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	binding, err := cliutil.ObserveProcessBinding(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	owner := WhisperInferenceOwner{
		Generation: strings.Repeat("a", 64), ModelSHA256: strings.Repeat("b", 64), RuntimeSHA256: strings.Repeat("c", 64),
		ModelArtifact: "small-model", Owner: binding, Edge: binding, Bridge: binding, Worker: binding, Port: 18090,
	}
	listener, err := net.Listen("unix", filepath.Join(dir, "activity-edge.control.sock"))
	if err != nil {
		t.Fatal(err)
	}
	write := func(w http.ResponseWriter, r *http.Request) {
		if code := r.URL.Query().Get("retry"); code != "" {
			if code != "none" {
				w.Header().Add("Retry-After", code)
			}
			http.Error(w, "service unavailable", http.StatusServiceUnavailable)
			return
		}
		generation := owner.Generation
		if r.URL.Query().Get("stale") == "true" {
			generation = strings.Repeat("d", 64)
		}
		w.Header().Set(WhisperGenerationHeader, generation)
		w.Header().Set(WhisperModelDigestHeader, owner.ModelSHA256)
		w.Header().Set(WhisperRuntimeDigestHeader, owner.RuntimeSHA256)
		w.Header().Set(WhisperSequenceHeader, "8")
		_, _ = io.WriteString(w, "expected transcript")
	}
	unix := &http.Server{Handler: http.HandlerFunc(write)}
	go func() { _ = unix.Serve(listener) }()
	defer unix.Close()
	direct := httptest.NewServer(http.HandlerFunc(write))
	defer direct.Close()

	client := NewWhisperInferenceClient(dir)
	infer := func(stale bool) (*http.Response, *WhisperInferenceIdentity, error) {
		request := httptest.NewRequest(http.MethodPost, direct.URL+"/asr", strings.NewReader("audio"))
		// This client forwards an ordinary outbound request, not a server request.
		request.RequestURI = ""
		if stale {
			request.URL.RawQuery = "stale=true"
		}
		return client.Do(request, direct.Client())
	}
	response, identity, err := infer(false)
	if err != nil || identity != nil || response.Header.Get(WhisperGenerationHeader) == "" {
		t.Fatalf("legacy raw headers gave product identity: identity=%+v err=%v", identity, err)
	}
	_ = response.Body.Close()

	path := filepath.Join(dir, WhisperInferenceOwnerFile)
	previous := owner
	previous.Edge = cliutil.ProcessBinding{}
	if err := WriteWhisperInferenceOwner(path, previous); err != nil {
		t.Fatal(err)
	}
	response, identity, err = infer(false)
	if err != nil || identity != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("earlier owner record lost fresh direct inference: identity=%+v err=%v", identity, err)
	}
	_ = response.Body.Close()

	if err := WriteWhisperInferenceOwner(path, owner); err != nil {
		t.Fatal(err)
	}
	response, identity, err = infer(false)
	if err != nil || identity == nil || identity.Generation != owner.Generation || identity.SelectedModelArtifact != "small-model" || identity.OwnerPID != binding.PID || !identity.SameLaunch(owner.Identity()) || identity.Sequence != 8 {
		t.Fatalf("bound response: identity=%+v err=%v", identity, err)
	}
	_ = response.Body.Close()
	for _, tc := range []struct {
		value string
		retry bool
	}{{"2", true}, {"none", false}, {"invalid", false}, {"0", false}} {
		request, _ := http.NewRequest(http.MethodPost, direct.URL+"/asr?retry="+tc.value, strings.NewReader("audio"))
		resp, id, err := client.Do(request, direct.Client())
		if resp != nil || id != nil || errors.Is(err, ErrWhisperRetryLater) != tc.retry || errors.Is(err, ErrWhisperInferenceIdentity) == tc.retry {
			t.Fatalf("Retry-After %q: resp=%v identity=%v err=%v", tc.value, resp, id, err)
		}
	}
	response, identity, err = infer(true)
	if response != nil || identity != nil || !errors.Is(err, ErrWhisperInferenceIdentity) {
		t.Fatalf("stale response escaped: response=%v identity=%+v err=%v", response, identity, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	response, identity, err = infer(false)
	if response != nil || identity != nil || !errors.Is(err, ErrWhisperInferenceIdentity) {
		t.Fatalf("owner record disappearance downgraded route: response=%v identity=%+v err=%v", response, identity, err)
	}
}

func TestWhisperDispatchRequiresExactAdmittedOwner(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, WhisperInferenceOwnerFile)
	client := NewWhisperInferenceClient(dir)
	binding, err := cliutil.ObserveProcessBinding(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	owner := WhisperInferenceOwner{
		Generation: strings.Repeat("a", 64), ModelSHA256: strings.Repeat("b", 64), RuntimeSHA256: strings.Repeat("c", 64),
		ModelArtifact: "small-model", Owner: binding, Edge: binding, Bridge: binding, Worker: binding, Port: 18090,
	}
	write := func(current WhisperInferenceOwner) {
		t.Helper()
		if err := WriteWhisperInferenceOwner(path, current); err != nil {
			t.Fatal(err)
		}
	}
	assertBlocked := func(ctx context.Context, client *WhisperInferenceClient, want error) {
		t.Helper()
		audio := strings.NewReader("speech")
		req, err := http.NewRequestWithContext(WithWhisperLaunch(ctx, owner.Identity()), http.MethodPost, "http://localhost/asr", audio)
		if err != nil {
			t.Fatal(err)
		}
		resp, id, err := client.Do(req, nil)
		if resp != nil || id != nil || !errors.Is(err, want) || audio.Len() != len("speech") {
			t.Fatalf("failed dispatch consumed speech or changed route: %v %v %v remaining=%d", resp, id, err, audio.Len())
		}
	}
	assertBlocked(t.Context(), nil, ErrWhisperLaunchMismatch)
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		assertBlocked(t.Context(), client, ErrWhisperOwnerAbsent)
		if elapsed := time.Since(start); elapsed != 150*time.Millisecond {
			t.Fatalf("absence wait %v", elapsed)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Millisecond)
		defer cancel()
		assertBlocked(ctx, client, context.DeadlineExceeded)
		start = time.Now()
		go func() {
			time.Sleep(60 * time.Millisecond)
			if err := WriteWhisperInferenceOwner(path, owner); err != nil {
				t.Error(err)
			}
		}()
		got, err := client.dispatchOwner(t.Context(), owner.Identity())
		if err != nil || got != owner || time.Since(start) != 100*time.Millisecond {
			t.Fatalf("same launch did not recover: %v %v", got, err)
		}
	})
	for _, change := range []func(*WhisperInferenceOwner){
		func(o *WhisperInferenceOwner) { o.Generation = strings.Repeat("f", 64) },
		func(o *WhisperInferenceOwner) { o.Owner.PID++ },
		func(o *WhisperInferenceOwner) { o.ModelArtifact = "alternate" },
		func(o *WhisperInferenceOwner) { o.ModelSHA256 = strings.Repeat("e", 64) },
		func(o *WhisperInferenceOwner) { o.RuntimeSHA256 = strings.Repeat("e", 64) },
		func(o *WhisperInferenceOwner) { o.Pending = true },
		func(o *WhisperInferenceOwner) { o.Edge = cliutil.ProcessBinding{} },
		func(o *WhisperInferenceOwner) { *o = WhisperInferenceOwner{} },
	} {
		current := owner
		change(&current)
		write(current)
		assertBlocked(t.Context(), client, ErrWhisperLaunchMismatch)
	}
}
