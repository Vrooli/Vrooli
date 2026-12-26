//go:build linux

package activityedge

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
		generation := owner.Generation
		if r.URL.Query().Get("stale") == "true" {
			generation = strings.Repeat("d", 64)
		}
		w.Header().Set(WhisperGenerationHeader, generation)
		w.Header().Set(WhisperModelDigestHeader, owner.ModelSHA256)
		w.Header().Set(WhisperRuntimeDigestHeader, owner.RuntimeSHA256)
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
	if err != nil || identity == nil || identity.Generation != owner.Generation || identity.SelectedModelArtifact != "small-model" {
		t.Fatalf("bound response: identity=%+v err=%v", identity, err)
	}
	_ = response.Body.Close()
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
