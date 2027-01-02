package media

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapptest"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func TestUploadContentLengthTypedParamsAndFiles(t *testing.T) {
	dir := t.TempDir()
	form := Upload{ID: "retry-id", MaxFileBytes: 64, MaxResponseBytes: 512}
	for _, key := range []string{"file", "mask", "reference"} {
		p := filepath.Join(dir, key+".png")
		if err := os.WriteFile(p, []byte("contents:"+key), 0600); err != nil {
			t.Fatal(err)
		}
		form.Files = append(form.Files, File{Field: key, Path: p})
	}
	params := &shared.AIParams{Prompt: "sky", Seed: proto.Int64(0)}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /submit", func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil || int64(len(raw)) != r.ContentLength || r.Header.Get("Idempotency-Key") != "retry-id" {
			t.Errorf("upload size %d header %d, error %v", len(raw), r.ContentLength, err)
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		if err := r.ParseMultipartForm(4096); err != nil {
			t.Error(err)
			return
		}
		decoded := &shared.AIParams{}
		if err := protojson.Unmarshal([]byte(r.FormValue("params")), decoded); err != nil || !proto.Equal(params, decoded) {
			t.Errorf("lost setting or explicit zero %v %v", decoded, err)
		}
		for _, part := range form.Files {
			f, h, err := r.FormFile(part.Field)
			if err != nil {
				t.Error(err)
				return
			}
			b, err := io.ReadAll(f)
			f.Close()
			if err != nil || string(b) != "contents:"+part.Field || h.Filename != filepath.Base(part.Path) {
				t.Errorf("%s was %q %v", part.Field, b, err)
			}
		}
		w.WriteHeader(http.StatusAccepted)
		fmt.Fprint(w, `{"jobId":"sample"}`)
	})
	var result shared.SubmitAIResponse
	if err := form.Call(context.Background(), cliapptest.NewTestApp(t, mux), "/submit", params, &result, http.StatusAccepted); err != nil || result.JobId != "sample" {
		t.Fatalf("submit %v %v", &result, err)
	}
}

func TestUploadRejectsInvalidInputAndServerFailures(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "input")
	if err := os.WriteFile(p, []byte("sample"), 0600); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /bad", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "invalid") })
	core := cliapptest.NewTestApp(t, mux)
	for _, tc := range []struct {
		path, endpoint, want     string
		fileLimit, responseLimit int64
	}{
		{dir, "/bad", "regular file", 0, 0},
		{p + "-missing", "/bad", "read file", 0, 0},
		{p, "/bad", "exceeds", 1, 0},
		{p, "/bad", "exceeds", 0, 1},
		{p, "/bad", "decode", 0, 0},
		{p, "/denied", "404", 0, 0},
	} {
		form := Upload{Files: []File{{Field: "file", Path: tc.path}}, MaxFileBytes: tc.fileLimit, MaxResponseBytes: tc.responseLimit}
		err := form.Call(context.Background(), core, tc.endpoint, nil, &shared.SubmitAIResponse{}, http.StatusOK)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s returned %v, want %s", tc.path, err, tc.want)
		}
	}
}

func TestManagedBlobPreservesExistingOutputOnFailure(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/blobs/key/item", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "result") })
	mux.HandleFunc("GET /api/v1/blobs/empty", func(http.ResponseWriter, *http.Request) {})
	core := cliapptest.NewTestApp(t, mux)
	file := filepath.Join(t.TempDir(), "out")
	if err := Save(core, "key/item", file); err != nil {
		t.Fatal(err)
	}
	if b, err := Blob(context.Background(), core, "key/item", 6); err != nil || string(b) != "result" {
		t.Errorf("read bounded blob %q %v", b, err)
	}
	if _, err := Blob(context.Background(), core, "key/item", 5); err == nil {
		t.Error("oversized blob accepted")
	}
	for _, ref := range []string{"", "empty", "missing"} {
		if err := Save(core, ref, file); err == nil {
			t.Errorf("%q accepted", ref)
		}
		if b, err := os.ReadFile(file); err != nil || string(b) != "result" {
			t.Errorf("overwrote result: %q %v", b, err)
		}
	}
	if err := Save(core, "key/item", file+"/bad"); err == nil {
		t.Error("unwritable output accepted")
	}
}

func TestNormalizedCoordinates(t *testing.T) {
	if v, err := Fractions("point", "0, 1", 2); err != nil || v[0] != 0 || v[1] != 1 {
		t.Fatal(v, err)
	}
	if _, err := Fractions("box", "0,1", 4); err == nil {
		t.Error("truncated box accepted")
	}
	for _, raw := range []string{"NaN", "+Inf", "-0.1", "2", "2,0", "bad"} {
		if _, err := Tolerance(raw); err == nil {
			t.Errorf("%q accepted", raw)
		}
	}
	if v, err := Tolerance(""); v != 0 || err != nil {
		t.Fatal(v, err)
	}
	if v, err := Tolerance(".5"); v != .5 || err != nil {
		t.Fatal(v, err)
	}
	if got := Warnings([]string{"sample"}); len(got) != 1 || got[0] != "warning: sample" {
		t.Fatal(got)
	}
}
