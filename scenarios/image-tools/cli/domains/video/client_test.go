package video

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
)

type requestClient func(*http.Request) (*http.Response, error)

func (f requestClient) Do(r *http.Request) (*http.Response, error) { return f(r) }

func TestReferenceCommandsReadBooleanConsent(t *testing.T) {
	for _, operation := range []string{"face-swap", "appearance"} {
		t.Run(operation, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("..", "..", "manifest.json"))
			if err != nil {
				t.Fatal(err)
			}
			group, err := Register(nil, raw)
			if err != nil {
				t.Fatal(err)
			}
			var cmd cliapp.Command
			for _, c := range group.Subcommands {
				if c.Name == operation {
					cmd = c
				}
			}
			if cmd.RunCtx == nil {
				t.Fatal("missing video action")
			}
			args := []string{"portrait.mp4", "--reference", "reference.png", "--fps", "0"}
			if operation == "appearance" {
				args = append(args, "--parts", "hair")
			}
			for _, test := range []struct {
				flags []string
				want  string
			}{
				{args, "require --consent-affirmed"},
				{append(args, "--consent-affirmed"), "invalid --fps"},
			} {
				ctx, err := cliapp.NewTestRunContextFromArgs(cmd.Args, test.flags, nil, io.Discard, io.Discard)
				if err != nil {
					t.Fatal(err)
				}
				if err := cmd.RunCtx(ctx); err == nil || !strings.Contains(err.Error(), test.want) {
					t.Fatalf("consent for %v: got %v, want %q", test.flags, err, test.want)
				}
			}
		})
	}
}

func TestSubmitStreamsOrderedParts(t *testing.T) {
	for _, route := range []struct{ operation, field string }{{"face-swap", "reference"}, {"edit", "overlay"}, {"segment", "background"}, {"analyze", "next"}} {
		t.Run(route.operation, func(t *testing.T) { testOrderedParts(t, route.operation, route.field) })
	}
}

func testOrderedParts(t *testing.T, operation, attachment string) {
	t.Helper()
	dir := t.TempDir()
	input, reference := filepath.Join(dir, "input.mp4"), filepath.Join(dir, "portrait.png")
	for path, data := range map[string]string{input: "clip payload", reference: "reference payload"} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	params := `{"fps":24,"consent_affirmed":true}`
	if operation == "analyze" {
		params = `{"all_frames":true,"compare_reference":true}`
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/video/"+operation || r.Header.Get("Idempotency-Key") != "same-op" || r.ContentLength <= 0 {
			t.Errorf("unexpected request: %s %v (%d)", r.URL.Path, r.Header, r.ContentLength)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		reader, err := r.MultipartReader()
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		for _, want := range []struct{ name, value string }{
			{"params", params}, {"file", "clip payload"}, {attachment, "reference payload"},
		} {
			part, err := reader.NextPart()
			if err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			value, err := io.ReadAll(part)
			if err != nil || part.FormName() != want.name || string(value) != want.value {
				t.Errorf("unexpected part: %q = %q, %v", part.FormName(), value, err)
			}
		}
		if _, err := reader.NextPart(); err != io.EOF {
			t.Errorf("unexpected request tail: %v", err)
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"jobId":"job-123"}`)
	})
	client := requestClient(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Result(), nil
	})
	job, err := submit(context.Background(), client, "http://video.test", operation, "same-op", []byte(params), input, attachment, reference)
	if err != nil || job.GetJobId() != "job-123" {
		t.Fatalf("job=%v err=%v", job, err)
	}
}
